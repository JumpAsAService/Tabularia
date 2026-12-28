"""A materialized model on a real ClickHouse (docs/specs/semantic-model-paths.md): the run's own task writes the wide table
and the aggregates with a copy of each, and every question gives the same answer whichever of them it is read from.

Turned on as tests/test_semantic_wide_copy_live.py is.
"""
from __future__ import annotations

import datetime as dt
import os
import uuid

import polars as pl
import pytest

from app.core.config import ClickHouseExternalSettings
from app.engine.base import DataSource
from app.engine.cache import StepCache
from app.semantic import paths
from tests import semantic_fixtures as F
from tests.fakes import FakeRedis
from tests.semantic_fixtures import agg, modelled, same

pytestmark = pytest.mark.skipif(
    not (os.getenv("CLICKHOUSE_TEST_HOST") and os.getenv("CLICKHOUSE_TEST_S3_ENDPOINT")),
    reason="serve un ClickHouse con lo storage (CLICKHOUSE_TEST_HOST, CLICKHOUSE_TEST_S3_ENDPOINT)")

Y, M = "Data ordine.year", "Data ordine.month"
ROWS = 200_000
GROUP = "semantic-model:77"


def sales(rows: int = ROWS) -> pl.DataFrame:
    i = pl.int_range(0, rows)
    return pl.select(
        i.alias("id"), pl.format("c{}", i * 7 % 5 + 1).alias("customer_id"),  # c5 is in no customer
        (pl.lit(dt.date(2023, 1, 1)) + pl.duration(days=i * 13 % 1000)).alias("order_date"),
        pl.when(i % 11 != 0).then((i % 500).cast(pl.Float64)).alias("amount"),
        (i % 90).cast(pl.Float64).alias("cost"), (i % 7).alias("qty"))


class Live(F.World):
    """The model of the tests on the server, written by the task as the gateway asks it to."""

    def __init__(self, engine, storage, monkeypatch, model_json: dict, rows: int = ROWS):
        import app.tasks.jobs as jobs

        self.storage, self.engine_name, self.engine, self.model = storage, "clickhouse", engine, model_json
        self.frames = {"sales": sales(rows), "customer": F.CUSTOMER, "region": F.REGION}
        self.sources = F.upload_all(storage, **self.frames)
        self.tables, self.sends_columns, self._columns = F.tables_payload(self.sources), True, {}
        self.jobs, self.n = jobs, 0
        self.stamp = uuid.uuid4().hex[:8]  # a file is never written twice under one key: what was read of it is remembered
        monkeypatch.setattr(jobs, "get_engine", lambda name=None: engine)
        monkeypatch.setattr(jobs, "get_storage_service", lambda: storage)

    def run(self, **task) -> dict:
        self.n += 1
        plan = self.compile(form="flatten")["plan"]
        wide, side, offered = f"semantic/live_paths_{self.stamp}_{self.n}.parquet", [], []
        for i, a in enumerate(self.model["aggregates"]):
            p = self.compile(form="aggregate", aggregate=a["name"], wide={"bucket": plan["bucket"], "key": wide})["plan"]
            key = f"semantic/live_paths_{self.stamp}_{self.n}-{i}.parquet"
            side.append({"name": a["name"], "input_key": wide, "output_key": key, "operations": p["operations"], "order_by": p["layout"]["order_by"]})
            offered.append({"name": a["name"], "bucket": plan["bucket"], "key": key, "parts": p["parts"]})
        out = self.jobs.transform_data_task(plan["bucket"], plan["input_key"], plan["operations"], wide, side_outputs=side,
                                            copy={**plan["layout"], "group": GROUP}, **task)
        if out.get("contract", {}).get("outcome") != "failed":
            for o, s in zip(offered, out["side_outputs"]):
                o["rows"] = s["rows"]
            self.offered = offered
            self.flat = {"bucket": plan["bucket"], "key": wide, "columns": out["columns"], "layout": plan["layout"], "rows": out["rows_written"]}
        return out

    def asked(self, question: dict, **extra) -> dict:
        return self.query(question, flat=self.flat, aggregates=self.offered, explain=True, **extra)


@pytest.fixture
def engine():
    from app.engine.clickhouse_engine import ClickHouseEngine
    from app.utils import get_storage_service

    storage = get_storage_service()
    cfg = ClickHouseExternalSettings(
        host=os.environ["CLICKHOUSE_TEST_HOST"], port=int(os.getenv("CLICKHOUSE_TEST_PORT", "8123")),
        username=os.getenv("CLICKHOUSE_TEST_USER", "default"), password=os.getenv("CLICKHOUSE_TEST_PASSWORD", ""),
        database=os.getenv("CLICKHOUSE_TEST_DB", "default"), transport="s3",
        s3_endpoint=os.environ["CLICKHOUSE_TEST_S3_ENDPOINT"], materialize_min_rows=1, materialize_model_min_rows=1000)
    made = ClickHouseEngine(storage=storage, cache=StepCache(storage, redis_client=FakeRedis()), cfg=cfg)
    paths._ESTIMATES.clear()
    yield made
    client, db = made._client(), cfg.matview_database
    for (name,) in client.query(f"SELECT name FROM system.tables WHERE database = '{db}' AND startsWith(name, '_mv_')").result_rows:
        client.command(f"DROP TABLE IF EXISTS `{db}`.`{name}` SYNC")


def statements(engine, monkeypatch) -> list[str]:
    """The text of every answer's query from here on."""
    from app.engine.clickhouse_engine import ClickHouseContext

    seen: list[str] = []
    real = ClickHouseContext.parquet_bytes
    monkeypatch.setattr(ClickHouseContext, "parquet_bytes", lambda self, sql, *a, **k: seen.append(sql) or real(self, sql, *a, **k))
    return seen


def alike(a: dict, b: dict) -> None:
    assert [c["name"] for c in a["columns"]] == [c["name"] for c in b["columns"]] and len(a["rows"]) == len(b["rows"]) and a["rows"]
    for x, y in zip(a["rows"], b["rows"]):
        assert all(same(x[k], y[k]) for k in x), (x, y)


CONTEXT = [{"name": "Quota", "expression": "[Ricavi] / TOTAL([Ricavi])"}, {"name": "Prima", "expression": "PREVIOUSYEAR([Ricavi])"},
           {"name": "Finora", "expression": "YTD([Ricavi])"},
           {"name": "Ultimo", "expression": "SUM([sales.qty])", "semi_additive": [{"attribute": "Data ordine", "take": "last"}]}]
QUESTIONS = [
    {"measures": ["Ricavi", "Costi", "Margine %", "Righe", "Medio"], "attributes": ["Regione"]},
    {"measures": ["Ricavi"], "attributes": [Y, M], "sort": [{"by": Y, "direction": "desc"}]},
    {"measures": ["Ricavi", "Righe"], "attributes": ["Regione"], "columns": [Y]},
    {"measures": ["Quota"], "attributes": ["Regione", Y]},
    {"measures": ["Ricavi"], "attributes": ["Regione"], "filters": [{"attribute": "Data ordine", "op": "between", "values": ["2024-02-01", "2024-02-20"]}]},
    {"measures": ["Clienti", "Ricavi"], "attributes": ["Regione", Y]},
    {"measures": ["Righe"], "attributes": ["Cliente"], "filters": [{"attribute": "Cliente", "op": "in", "values": ["Alice", "Bob"]}]},
    {"measures": ["Prima", "Ricavi"], "attributes": ["Regione"], "filters": [{"attribute": Y, "op": "=", "value": 2024}]},
    {"measures": ["Finora"], "attributes": [M], "filters": [{"attribute": Y, "op": "=", "value": 2024}]},
    {"measures": ["Prima"], "attributes": ["Regione"], "columns": [Y]},
    {"measures": ["Ultimo"], "attributes": ["Regione", Y]},
]


def test_every_path_gives_the_same_answer_and_none_reads_a_file(engine, monkeypatch):
    from app.utils import get_storage_service

    m = modelled(agg("fine", "Data ordine", "Regione", "Cliente"), agg("coarse", "Regione", Y))
    m["measures"] = [*m["measures"], *CONTEXT]
    w = Live(engine, get_storage_service(), monkeypatch, m)
    out = w.run()
    assert out["rows_written"] == ROWS and [s["rows"] for s in out["side_outputs"]][1] < 20
    assert len(engine.matviews._pinned()) == 3
    seen = statements(engine, monkeypatch)
    for q in QUESTIONS:
        seen.clear()
        chosen = w.asked(q)
        wide = w.query(q, flat=w.flat)
        assert seen and not [s for s in seen if "s3(" in s], q
        alike(chosen, wide)
        for only in w.offered:  # each aggregate that covers it, whichever would have been chosen
            alike(w.query(q, flat=w.flat, aggregates=[only]), wide)
        # and the files, as when the copies are gone
        monkeypatch.setattr(engine.matviews, "resolve", lambda *a, **k: None)
        seen.clear()
        alike(w.asked(q), wide)
        assert [s for s in seen if "s3(" in s]
        monkeypatch.undo()
        seen = statements(engine, monkeypatch)
    assert w.asked(QUESTIONS[0])["aggregate"] == "coarse"
    # with no aggregate to weigh against, the wide table is still said to be on the server
    alone = w.query(QUESTIONS[0], flat=w.flat, explain=True)["path"]
    assert [(p["aggregate"], p["on_server"], p["chosen"]) for p in alone] == [(None, True, True)]


def test_the_automatic_aggregates_are_written_from_the_copy_and_kept_with_it(engine, monkeypatch):
    from app.utils import get_storage_service

    w = Live(engine, get_storage_service(), monkeypatch, modelled(agg("year", Y), measures=[*F.model()["measures"], *CONTEXT]))
    slots = [f"semantic/live_paths_{w.stamp}-auto-{i}.parquet" for i in range(8)]
    shapes = [{"measures": q["measures"], "attributes": q["attributes"], "columns": q.get("columns", []), "count": 10,
               "filters": [f["attribute"] for f in q.get("filters", [])]} for q in QUESTIONS]
    commands = []
    from app.engine.clickhouse_engine import ClickHouseContext

    real = ClickHouseContext.command
    monkeypatch.setattr(ClickHouseContext, "command", lambda self, sql, *a, **k: commands.append(sql) or real(self, sql, *a, **k))
    out = w.run(engine="clickhouse", auto_aggregates={"model": w.model, "tables": w.tables_sent(), "shapes": shapes, "slots": slots})
    made = out["auto_aggregates"]
    assert made and all(a["rows"] <= ROWS / 10 for a in made)
    written = [c for c in commands if any(s in c for s in slots) and "INSERT INTO FUNCTION" in c]
    assert len(written) == len(made) and all("_mv_" in c for c in written)
    assert len(engine.matviews._pinned()) == 2 + len(made)
    w.offered += [{**a, "bucket": w.flat["bucket"]} for a in made]
    seen, used = statements(engine, monkeypatch), set()
    for q in QUESTIONS:
        seen.clear()
        chosen = w.asked(q)
        used.add(chosen.get("aggregate"))
        assert seen and not [s for s in seen if "s3(" in s], q
        alike(chosen, w.query(q, flat=w.flat))
    assert used & {a["name"] for a in made}


def test_a_row_rule_holds_on_every_path(engine, monkeypatch):
    from app.utils import get_storage_service

    storage = get_storage_service()
    rule = [{"attribute": "Regione", "permissions": {"datasource_id": 9, "who": "utente", "value": "regione"}}]
    w = Live(engine, storage, monkeypatch, modelled(agg("ruled", "Regione", Y), agg("open", Y), row_rules=rule))
    w.run()
    perms = F.upload_all(storage, permissions=F.PERMISSIONS)["permissions"]
    seen = statements(engine, monkeypatch)
    q = {"measures": ["Ricavi", "Righe"], "attributes": [Y]}
    said = {}
    for login, name in (("carol", "ruled"), ("boss", "open")):
        who = {"asker": {"login": login, "email": "", "groups": []}, "permissions": [{"source": {"bucket": perms.bucket, "key": perms.key}}]}
        seen.clear()
        said[login] = w.asked(q, **who)
        assert said[login]["aggregate"] == name and seen and not [s for s in seen if "s3(" in s]
        alike(said[login], w.query(q, flat=w.flat, **who))
    assert sum(r["Righe"] for r in said["carol"]["rows"]) < sum(r["Righe"] for r in said["boss"]["rows"]) == ROWS


def test_a_selective_filter_leaves_a_large_aggregate_for_the_sorted_wide_table(engine, monkeypatch):
    from app.utils import get_storage_service

    monkeypatch.setattr(paths, "SMALL_ROWS", 100)
    w = Live(engine, get_storage_service(), monkeypatch, modelled(agg("fine", "Cliente", "Regione", "Data ordine")))
    w.run()
    broad = w.asked({"measures": ["Ricavi"], "attributes": ["Regione"]})
    assert broad["aggregate"] == "fine" and [p["on_server"] for p in broad["path"]] == [True, True]
    q = {"measures": ["Ricavi"], "attributes": ["Regione"], "filters": [{"attribute": "Data ordine", "op": "=", "value": "2024-02-01"}]}
    # the aggregate is sorted by the date first too: the server is asked about both, and says it reads a part of each
    path = w.asked(q)["path"]
    assert [p["aggregate"] for p in path] == ["fine", None] and 0 < path[1]["weight"] < ROWS / 10
    alike(w.asked(q), w.query(q, flat=w.flat))
    # an aggregate that lost its copy leaves the question to the wide table's
    engine.matviews.discard(DataSource(bucket=w.offered[0]["bucket"], key=w.offered[0]["key"]), ["Data ordine", "Cliente", "Regione"], {})
    lost = w.asked(q)
    assert "aggregate" not in lost and [p["on_server"] for p in lost["path"]] == [False, True]
    alike(lost, w.query(q, flat=w.flat, aggregates=w.offered))


def test_the_tables_change_together_and_a_refused_run_changes_none(engine, monkeypatch):
    from app.contracts import service as contracts
    from app.utils import get_storage_service

    w = Live(engine, get_storage_service(), monkeypatch, modelled(agg("coarse", "Regione", Y), agg("year", Y)))
    w.run()
    first = engine.matviews._pinned()
    assert len(first) == 3
    monkeypatch.setattr(contracts, "check_before_publish", lambda *a: {"outcome": "failed"})
    w.run(contract={"rules": []})
    assert engine.matviews._pinned() == first
    monkeypatch.setattr(contracts, "check_before_publish", lambda *a: {"outcome": "passed"})
    w.run(contract={"rules": []})
    assert len(engine.matviews._pinned()) == 3 and not engine.matviews._pinned() & first


def test_a_copy_that_vanishes_under_a_question_or_a_run_leaves_the_file(engine, monkeypatch):
    from app.utils import get_storage_service

    w = Live(engine, get_storage_service(), monkeypatch, modelled(agg("coarse", "Regione", Y)), rows=5000)
    w.run()
    q = {"measures": ["Ricavi"], "attributes": ["Regione"]}
    before = w.asked(q)
    client, db = engine._client(), engine.cfg.matview_database
    names = [n for (n,) in client.query(f"SELECT name FROM system.tables WHERE database = '{db}' AND startsWith(name, '_mv_')").result_rows]
    # the registry still knows them, and the server says they are there until the query is sent
    from app.engine.clickhouse_engine import ClickHouseContext

    monkeypatch.setattr(ClickHouseContext, "matview_exists", lambda self, *a: True)
    for name in names:
        client.command(f"DROP TABLE `{db}`.`{name}` SYNC")
    alike(w.asked(q), before)
    done = engine.run(DataSource(bucket=w.flat["bucket"], key=w.flat["key"]), [{"type": "limit", "params": {"n": 5}}],
                      DataSource(bucket=w.flat["bucket"], key="semantic/live_paths_gone.parquet"), use_cache=False,
                      copy={**w.flat["layout"], "group": GROUP})
    assert done.rows_written == 5


def test_a_small_wide_table_leaves_everything_on_the_files(engine, monkeypatch):
    from app.utils import get_storage_service

    w = Live(engine, get_storage_service(), monkeypatch, modelled(agg("coarse", "Regione", Y)), rows=900)
    w.run()
    assert engine.matviews._pinned() == set() and engine.matviews._model_copies() == 0
    assert w.asked({"measures": ["Ricavi"], "attributes": ["Regione"]})["aggregate"] == "coarse"
