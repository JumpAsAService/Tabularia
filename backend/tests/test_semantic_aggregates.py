"""The aggregates of a model (docs/specs/semantic-models.md, «Aggregates»): the model summed at a grain, written
once and read in place of the tables. The one thing that matters is that the answer is THE SAME either way, so
nearly every test asks a question twice, over the written aggregates and over the tables, and compares the two on
every engine of the tests; the rest says when an aggregate cannot answer and the tables are read.
"""
from __future__ import annotations

import importlib.util
import math

import polars as pl
import pytest

from app.engine.base import DataSource
from app.semantic import check as semcheck
from app.semantic import model as semmodel
from app.semantic.model import ModelError, Schema
from tests import semantic_fixtures as F
from tests.test_semantic_compile import ask, ruled
from tests.test_semantic_semi_additive import STOCK, stock_model

ENGINES = ["duckdb", pytest.param("chdb", marks=pytest.mark.skipif(importlib.util.find_spec("chdb") is None, reason="chdb assente"))]
Y = "Data ordine.year"
MEDIO = {"name": "Medio", "expression": "AVG([sales.amount])"}
CARO = {"name": "Importo massimo", "expression": "MAX([sales.amount])"}
PRIMO = {"name": "Prima data", "expression": "MIN([sales.order_date])"}
SE = {"name": "Ricavi se", "expression": "SUMIF([sales.qty] > 1, [sales.amount])"}
MEASURES = ["Ricavi", "Costi", "Margine %", "Righe", "Clienti", "Medio", "Importo massimo", "Prima data", "Ricavi se"]


def modelled(*aggregates: dict, **changes) -> dict:
    m = F.model(aggregates=list(aggregates), **changes)
    m["measures"] = [*m["measures"], MEDIO, CARO, PRIMO, SE]
    return m


def agg(name: str, *grain: str) -> dict:
    return {"name": name, "grain": list(grain)}


def written(w: F.World, **extra) -> list[dict]:
    """Write the model as a run does: the wide table first (the engine's chain of `form: flatten`, kept as `w.flat`, what a
    question over a materialized model reads), then every aggregate of the model WORKED OUT FROM THAT TABLE."""
    plan = w.compile(form="flatten", **extra)["plan"]
    wide = "semantic/wide.parquet"
    done = w.engine.run(source=DataSource(bucket=plan["bucket"], key=plan["input_key"]), operations=plan["operations"],
                        destination=DataSource(bucket=plan["bucket"], key=wide))
    w.flat = {"bucket": plan["bucket"], "key": wide, "columns": [{"name": c.name, "dtype": c.dtype} for c in done.columns]}
    out = []
    for a in w.model.get("aggregates", []):
        plan = w.compile(form="aggregate", aggregate=a["name"], wide={"bucket": plan["bucket"], "key": wide}, **extra)["plan"]
        assert plan["input_key"] == wide, "an aggregate is read from the wide table, not from the facts"
        key = f"semantic/aggregates/{a['name']}.parquet"
        done = w.engine.run(source=DataSource(bucket=plan["bucket"], key=plan["input_key"]), operations=plan["operations"],
                            destination=DataSource(bucket=plan["bucket"], key=key))
        out.append({"name": a["name"], "bucket": plan["bucket"], "key": key, "rows": done.rows_written, "parts": plan["parts"]})
    return out


def same(a, b) -> bool:
    if isinstance(a, float) or isinstance(b, float):
        return a is not None and b is not None and math.isclose(a, b, rel_tol=1e-9, abs_tol=1e-9)
    return a == b


def both(w: F.World, offered: list[dict], question: dict, used: str | None, **extra) -> dict:
    """The answer from the aggregates and from the wide table (what a materialized model answers without them): the same,
    and read from `used` (None: the table)."""
    from_agg = w.query(question, aggregates=offered, flat=w.flat, **extra)
    from_tables = w.query(question, flat=w.flat, **extra)
    assert from_agg.get("aggregate") == used, from_agg.get("aggregate")
    assert "aggregate" not in from_tables
    assert [(c["name"], c["kind"], c["format"]) for c in from_agg["columns"]] == [(c["name"], c["kind"], c["format"]) for c in from_tables["columns"]]
    assert len(from_agg["rows"]) == len(from_tables["rows"]) and from_agg["truncated"] == from_tables["truncated"]
    for x, y in zip(from_agg["rows"], from_tables["rows"]):
        assert x.keys() == y.keys() and all(same(x[k], y[k]) for k in x), (x, y)
    return from_agg


# ── the answer is the same ───────────────────────────────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_every_kind_of_measure_is_rebuilt_from_the_parts_and_gives_the_tables_answer(storage, engine):
    w = F.World(storage, engine=engine, model_json=modelled(agg("per regione", "Regione", Y, "Fascia", "Cliente")))
    offered = written(w)
    q = {"measures": [m for m in MEASURES if m != "Clienti"], "attributes": ["Regione"]}  # COUNTDISTINCT: the exact grain only
    answer = both(w, offered, q, "per regione")
    assert {r["Regione"] for r in answer["rows"]} == {"Italia", "Francia", None}
    # no attribute at all: the one row of totals
    both(w, offered, {"measures": q["measures"]}, "per regione")
    # the attributes only (the groups that exist)
    both(w, offered, {"attributes": ["Regione", Y]}, "per regione")


@pytest.mark.parametrize("engine", ENGINES)
def test_the_average_is_the_sum_over_the_count_and_a_null_is_not_counted(storage, engine):
    w = F.World(storage, engine=engine, model_json=modelled(agg("a", "Regione", Y)))
    answer = both(w, written(w), {"measures": ["Medio"], "attributes": ["Regione"]}, "a")
    by = {r["Regione"]: r["Medio"] for r in answer["rows"]}
    assert by["Italia"] == pytest.approx((100 + 50 + 80 + 20) / 4)
    assert by["Francia"] == pytest.approx(200.0)  # Francia has two rows, one with no amount: it is no value, and not counted


@pytest.mark.parametrize("engine", ENGINES)
def test_filters_columns_and_sorts_are_answered_from_the_grain_alike(storage, engine):
    w = F.World(storage, engine=engine, model_json=modelled(agg("a", "Regione", Y, "Fascia")))
    offered = written(w)
    both(w, offered, {"measures": ["Ricavi", "Margine %"], "attributes": ["Regione"],
                      "filters": [{"attribute": Y, "op": "in", "values": [2024, 2025]}, {"attribute": "Fascia", "op": "!=", "value": "Giovani"}],
                      "sort": [{"by": "Ricavi", "direction": "desc"}]}, "a")
    both(w, offered, {"measures": ["Ricavi"], "attributes": ["Regione"], "columns": [Y]}, "a")
    both(w, offered, {"measures": ["Ricavi", "Righe"], "columns": ["Regione", "Fascia"], "attributes": [Y], "limit": 2}, "a")
    both(w, offered, {"measures": ["Ricavi"], "attributes": ["Regione"], "filters": [{"attribute": "Regione", "op": "is_null"}]}, "a")
    both(w, offered, {"measures": ["Ricavi"], "attributes": [Y], "limit": 1, "sort": [{"by": Y, "direction": "desc"}]}, "a")


@pytest.mark.parametrize("engine", ENGINES)
def test_the_levels_of_a_date_are_computed_from_the_date_the_aggregate_holds(storage, engine):
    w = F.World(storage, engine=engine, model_json=modelled(agg("per giorno", "Data ordine", "Regione")))
    offered = written(w)
    both(w, offered, {"measures": ["Ricavi", "Righe"], "attributes": [Y, "Data ordine.quarter"]}, "per giorno")
    both(w, offered, {"measures": ["Ricavi"], "attributes": ["Data ordine.week"]}, "per giorno")
    both(w, offered, {"measures": ["Ricavi"], "attributes": ["Regione"], "filters": [{"attribute": "Data ordine.month", "op": "=", "value": 2}]}, "per giorno")


@pytest.mark.parametrize("engine", ENGINES)
def test_a_distinct_count_only_at_the_exact_grain(storage, engine):
    w = F.World(storage, engine=engine, model_json=modelled(agg("a", "Regione", Y)))
    offered = written(w)
    both(w, offered, {"measures": ["Clienti"], "attributes": ["Regione", Y]}, "a")  # the grain itself
    both(w, offered, {"measures": ["Clienti"], "attributes": ["Regione"]}, None)  # a coarser one: the distinct counts cannot be added
    both(w, offered, {"measures": ["Clienti", "Ricavi"], "attributes": ["Regione", Y], "filters": [{"attribute": "Regione", "op": "=", "value": "Italia"}]}, "a")


def test_the_smallest_aggregate_that_covers_the_question_is_the_one_read(storage):
    w = F.World(storage, model_json=modelled(agg("fine", "Regione", Y, "Fascia", "Cliente"), agg("coarse", "Regione"), agg("year", Y)))
    offered = written(w)
    assert {o["name"]: o["rows"] for o in offered}["coarse"] <= {o["name"]: o["rows"] for o in offered}["fine"]
    both(w, offered, {"measures": ["Ricavi"], "attributes": ["Regione"]}, "coarse")
    both(w, offered, {"measures": ["Ricavi"], "attributes": [Y]}, "year")
    both(w, offered, {"measures": ["Ricavi"], "attributes": ["Regione", Y]}, "fine")
    both(w, offered, {"measures": ["Ricavi"], "attributes": ["Cliente"]}, "fine")


# ── when the tables are read ────────────────────────────────────────────────
def test_what_an_aggregate_cannot_answer_is_read_from_the_tables(storage):
    w = F.World(storage, model_json=modelled(agg("a", "Regione")))
    offered = written(w)
    both(w, offered, {"measures": ["Ricavi"], "attributes": ["Cliente"]}, None)  # an attribute not in the grain
    both(w, offered, {"measures": ["Ricavi"], "attributes": ["Regione"], "filters": [{"attribute": Y, "op": "=", "value": 2024}]}, None)
    both(w, offered, {"measures": ["Ricavi"], "columns": [Y]}, None)
    both(w, offered, {"measures": ["Ricavi"], "attributes": ["Regione"]}, "a")
    assert w.query({"measures": ["Ricavi"], "attributes": ["Regione"]}).get("aggregate") is None  # none offered: the tables


def test_an_aggregate_that_is_gone_or_unknown_is_not_an_error(storage):
    w = F.World(storage, model_json=modelled(agg("a", "Regione")))
    q = {"measures": ["Ricavi"], "attributes": ["Regione"]}
    gone = [{"name": "a", "bucket": F.BUCKET, "key": "semantic/aggregates/nothing.parquet", "rows": 3}]
    assert w.query(q, aggregates=gone).get("aggregate") is None
    unknown = [{"name": "other", "bucket": F.BUCKET, "key": "x", "rows": 1}]
    assert w.query(q, aggregates=unknown).get("aggregate") is None and w.query(q, aggregates=[{"junk": 1}, "x"]).get("aggregate") is None


def test_a_file_that_lacks_a_column_is_not_read(storage):
    w = F.World(storage, model_json=modelled(agg("a", "Regione")))
    offered = written(w)
    other = F.upload_all(storage, wrong=pl.DataFrame({"Regione": ["Italia"], "x": [1]}))["wrong"]
    offered[0].update(bucket=other.bucket, key=other.key)
    assert w.query({"measures": ["Ricavi"], "attributes": ["Regione"]}, aggregates=offered).get("aggregate") is None


# ── row rules ────────────────────────────────────────────────────────────────
def ruled_with(storage, grain: list[str], *rules: str) -> tuple[F.World, list[dict]]:
    w = ruled(storage, *rules)
    w.model["aggregates"] = [agg("a", *grain)]
    return w, written(w)


def test_a_row_rule_is_applied_to_the_aggregate_when_its_attribute_is_in_the_grain(storage):
    w, offered = ruled_with(storage, ["Regione", Y], "Regione")
    q = {"measures": ["Ricavi", "Righe"], "attributes": [Y]}
    for who in ({"login": "alice"}, {"login": "carol"}, {"login": "boss"}):
        both(w, offered, q, "a", asker=who, permissions=w.permissions)
    assert w.query(q, aggregates=offered, asker={"login": "stranger"}, permissions=w.permissions)["rows"] == []


def test_a_rule_on_an_attribute_outside_the_grain_sends_the_question_to_the_tables_unless_the_asker_has_every_value(storage):
    w, offered = ruled_with(storage, [Y], "Regione")
    q = {"measures": ["Ricavi"], "attributes": [Y]}
    both(w, offered, q, None, asker={"login": "alice"}, permissions=w.permissions)  # alice sees two regions: the rule filters rows
    both(w, offered, q, "a", asker={"login": "boss"}, permissions=w.permissions)  # «*»: no filter, the aggregate answers
    # the same through «ask as»: the gateway sends the identity of the person tried
    both(w, offered, q, None, asker={"login": "", "email": "", "groups": ["alice"]}, permissions=w.permissions)


def test_two_rules_need_both_attributes_in_the_grain(storage):
    w, offered = ruled_with(storage, ["Regione"], "Regione", "Fascia")
    both(w, offered, {"measures": ["Righe"], "attributes": ["Regione"]}, None, asker={"login": "carol"}, permissions=w.permissions)
    w, offered = ruled_with(storage, ["Regione", "Fascia"], "Regione", "Fascia")
    both(w, offered, {"measures": ["Righe"], "attributes": ["Regione"]}, "a", asker={"login": "carol"}, permissions=w.permissions)


# ── semi-additive ────────────────────────────────────────────────────────────
def stock_world(storage, grain: list[str], engine="duckdb") -> tuple[F.World, list[dict]]:
    m = stock_model({"name": "Media", "expression": "AVG([stock.qty])", "semi_additive": [{"attribute": "Data", "take": "last"}]},
                    {"name": "Massimo", "expression": "MAX([stock.qty])", "semi_additive": [{"attribute": "Data", "take": "last"}]},
                    aggregates=[agg("s", *grain)])
    m["attributes"] = [a for a in m["attributes"] if a["name"] != "Scenario"]
    w = F.World(storage, engine=engine, model_json=m, stock=STOCK)
    return w, written(w)


@pytest.mark.parametrize("engine", ENGINES)
def test_a_semi_additive_measure_is_collapsed_again_over_the_grain_that_holds_its_attribute(storage, engine):
    w, offered = stock_world(storage, ["Magazzino", "Data"], engine)
    for q in ({"measures": ["Giacenza"]}, {"measures": ["Giacenza", "Movimenti", "Righe"], "attributes": ["Data.month"]},
              {"measures": ["Giacenza"], "attributes": ["Magazzino", "Data.month"]}, {"measures": ["Giacenza"], "attributes": ["Data"]},
              {"measures": ["Giacenza"], "attributes": ["Magazzino"], "filters": [{"attribute": "Data", "op": "<=", "value": "2024-01-31"}]},
              {"measures": ["Massimo"], "attributes": ["Data.year"]}):
        both(w, offered, q, "s")


def test_a_semi_additive_measure_needs_its_attribute_in_the_grain_and_is_not_an_average(storage):
    w, offered = stock_world(storage, ["Magazzino"])
    both(w, offered, {"measures": ["Giacenza"], "attributes": ["Magazzino"]}, None)  # the days are gone from the aggregate
    both(w, offered, {"measures": ["Movimenti"], "attributes": ["Magazzino"]}, "s")  # a plain measure is fine
    w, offered = stock_world(storage, ["Magazzino", "Data"])
    both(w, offered, {"measures": ["Media"], "attributes": ["Data.month"]}, None)  # an average along time: the tables


# ── the model ────────────────────────────────────────────────────────────────
def test_the_model_reads_its_aggregates():
    m = semmodel.parse(F.model(aggregates=[agg("a", "Regione", Y)]))
    assert [(a.name, a.grain) for a in m.aggregates] == [("a", ("Regione", Y))] and m.aggregate("a") is m.aggregates[0]
    assert semmodel.parse(F.model()).aggregates == []
    with pytest.raises(ModelError, match="grain"):
        semmodel.parse(F.model(aggregates=[{"name": "a", "grain": "Regione"}]))
    with pytest.raises(ModelError, match="more than"):
        semmodel.parse(F.model(aggregates=[agg(f"a{i}", "Regione") for i in range(21)]))


def schemas_of(w: F.World) -> dict:
    from app.semantic import service

    return service.resolve_schemas(w.tables, w.engine)


def test_the_check_names_an_aggregate_with_no_grain_a_twice_used_name_and_a_grain_that_is_not_one(storage):
    w = F.World(storage, model_json=F.model(aggregates=[agg("a"), agg("a", "Regione", "Regione"), agg("b", "Nope", "Cliente.year", Y)]))
    problems = {p.path: p.message for p in semcheck.check_model(semmodel.parse(w.model), schemas_of(w))}
    assert "grain" in problems["aggregates[0].grain"] and "another aggregate" in problems["aggregates[1].name"]
    assert "twice" in problems["aggregates[1].grain[1]"] and "Nope" in problems["aggregates[2].grain[0]"]
    assert "Cliente.year" in problems["aggregates[2].grain[1]"] and "aggregates[2].grain[2]" not in problems


def test_a_model_without_problems_has_none_for_its_aggregates(storage):
    w = F.World(storage, model_json=modelled(agg("a", "Regione", Y), agg("b", "Data ordine")))
    assert semcheck.check_model(semmodel.parse(w.model), schemas_of(w)) == []


def test_the_compile_of_an_aggregate_is_for_the_run_only(storage):
    w = F.World(storage, model_json=modelled(agg("a", "Regione")))
    wide = {"bucket": F.BUCKET, "key": "semantic/wide.parquet"}
    plan = w.compile(form="aggregate", aggregate="a", wide=wide)["plan"]
    assert [c["name"] for c in plan["columns"]][0] == "Regione" and plan["aggregate"] == "a" and plan["input_key"] == wide["key"]
    with pytest.raises(ModelError, match="no aggregate"):
        w.compile(form="aggregate", aggregate="zzz", wide=wide)
    with pytest.raises(ModelError, match="from the wide table"):
        w.compile(form="aggregate", aggregate="a")
    with pytest.raises(ModelError, match="for the model's run"):
        w.compile(form="aggregate", aggregate="a", wide=wide, asker={"login": "x"})


def test_explain_tells_the_aggregate_and_a_question_over_the_wide_table_can_use_it_too(storage):
    w = F.World(storage, model_json=modelled(agg("a", "Regione")))
    offered = written(w)
    answer = w.query({"measures": ["Ricavi"], "attributes": ["Regione"]}, aggregates=offered, explain=True)
    assert answer.get("aggregate") == "a" and answer["chain"] and answer["tables"] == []


# ── the task that writes them ────────────────────────────────────────────────
class _Writer:
    """An engine that writes a file for each chain it is given, and fails on the one named."""

    def __init__(self, storage, fail_on: str = ""):
        self.storage, self.fail_on, self.done = storage, fail_on, []

    def run(self, source, operations, destination):
        from app.engine.base import RunResult

        if destination.key == self.fail_on:
            raise RuntimeError("the engine failed")
        self.storage.blobs[(destination.bucket, destination.key)] = b"x"
        self.done.append(destination.key)
        return RunResult(destination=destination, rows_written=3, columns=[])


SIDE = [{"name": "a", "input_key": "in", "output_key": "semantic/a.parquet", "operations": []},
        {"name": "b", "input_key": "in", "output_key": "semantic/b.parquet", "operations": []}]


def test_the_task_writes_the_side_outputs_and_says_where_and_how_many_rows(storage, monkeypatch):
    import app.tasks.jobs as jobs

    engine = _Writer(storage)
    monkeypatch.setattr(jobs, "get_engine", lambda name=None: engine)
    monkeypatch.setattr(jobs, "get_storage_service", lambda: storage)
    out = jobs.transform_data_task("b", "in", [], "datasets/new/main.parquet", side_outputs=SIDE)
    assert out["side_outputs"] == [{"name": "a", "key": "semantic/a.parquet", "rows": 3}, {"name": "b", "key": "semantic/b.parquet", "rows": 3}]
    assert "side_outputs" not in jobs.transform_data_task("b", "in", [], "datasets/new/main.parquet")


def test_one_side_output_that_fails_fails_the_task_and_leaves_no_file(storage, monkeypatch):
    import app.tasks.jobs as jobs

    engine = _Writer(storage, fail_on="semantic/b.parquet")
    monkeypatch.setattr(jobs, "get_engine", lambda name=None: engine)
    monkeypatch.setattr(jobs, "get_storage_service", lambda: storage)
    storage.blobs[("b", "datasets/new/main.parquet")] = b"main"
    with pytest.raises(RuntimeError, match="the engine failed"):
        jobs.transform_data_task("b", "in", [], "datasets/new/main.parquet", side_outputs=SIDE)
    assert not [k for k in storage.blobs if k[1].startswith(("semantic/", "datasets/new/main"))]


def test_the_route_sends_the_side_outputs_only_when_there_are_some(monkeypatch):
    from app.api import models
    from app.api.routes import tasks as route

    sent = {}
    monkeypatch.setattr(route, "transform_data_task", type("T", (), {"delay": staticmethod(lambda **kw: sent.update(kw) or type("R", (), {"id": "t"})())}))
    base = {"bucket": "b", "input_key": "in", "output_key": "out", "operations": []}
    route.submit_transform_data_task(models.TransformDataRequest(**base))
    assert "side_outputs" not in sent
    route.submit_transform_data_task(models.TransformDataRequest(**base, side_outputs=[{**SIDE[0], "operations": [{"type": "limit", "params": {"n": 1}}]}]))
    assert sent["side_outputs"] == [{"name": "a", "input_key": "in", "output_key": "semantic/a.parquet",
                                     "operations": [{"type": "limit", "params": {"n": 1}}]}]


# ── the wide table is the truth ──────────────────────────────────────────────
def test_a_key_that_repeats_gives_the_aggregate_the_wide_tables_figures(storage):
    dup = pl.concat([F.CUSTOMER, pl.DataFrame({"id": ["c1"], "name": ["Alice"], "region_code": ["IT"], "age": [25]})])
    w = F.World(storage, model_json=modelled(agg("a", Y), agg("b", "Regione", Y)), customer=dup)
    offered = written(w)
    answer = both(w, offered, {"measures": ["Ricavi", "Righe", "Medio"], "attributes": [Y]}, "a")
    assert sum(r["Righe"] for r in answer["rows"]) == 10  # 8 facts, the two of c1 counted twice by the repeated key
    both(w, offered, {"measures": ["Ricavi"], "attributes": ["Regione"]}, "b")


def test_a_measure_that_depends_on_the_day_is_not_stored_and_is_read_from_the_table(storage):
    m = modelled(agg("y", "Data ordine"))
    m["measures"].append({"name": "Recenti", "expression": "SUMIF([sales.order_date] >= TODAY(), [sales.amount])"})
    w = F.World(storage, model_json=m)
    offered = written(w)
    from app.semantic import aggregates
    assert all("TODAY" not in __import__("app.reports.expressions", fromlist=["canon"]).canon(p.arg) for p in aggregates.stored_parts(semmodel.parse(m)) if p.arg is not None)
    q = {"measures": ["Recenti"]}
    first = both(w, offered, q, None, now="2025-02-01T00:00:00")
    later = both(w, offered, q, None, now="2024-03-01T00:00:00")
    assert first["rows"] != later["rows"]  # the day is the day of the question
    both(w, offered, {"measures": ["Ricavi", "Recenti"], "attributes": ["Data ordine"]}, None)  # one such measure sends the question to the table
    both(w, offered, {"measures": ["Ricavi"], "attributes": ["Data ordine"]}, "y")


def test_an_aggregate_whose_parts_are_not_the_ones_the_model_would_write_now_is_not_read(storage):
    w = F.World(storage, model_json=modelled(agg("a", "Regione")))
    offered = written(w)
    q = {"measures": ["Ricavi"], "attributes": ["Regione"]}
    assert w.query(q, aggregates=offered, flat=w.flat).get("aggregate") == "a"
    assert w.query(q, aggregates=[{**offered[0], "parts": "0123456789abcdef"}], flat=w.flat).get("aggregate") is None
    assert w.query(q, aggregates=[{k: v for k, v in offered[0].items() if k != "parts"}], flat=w.flat).get("aggregate") is None
    # the signature follows the parts: another measure, another signature
    from app.semantic import aggregates
    other = modelled(agg("a", "Regione"))
    other["measures"] = other["measures"][:2]
    assert aggregates.parts_signature(semmodel.parse(other)) != aggregates.parts_signature(semmodel.parse(w.model))


# ── an attribute that depends on the day (TODAY()) is worked out for each question, never frozen by the run ──
RECENT = {"name": "Recente", "table": "sales", "expression": 'DATEADD("d", -30, TODAY()) <= [sales.order_date]'}


@pytest.mark.parametrize("engine", ENGINES)
def test_an_attribute_of_the_day_is_the_questions_day_over_the_tables_the_wide_table_and_an_aggregate(storage, engine):
    m = modelled(agg("per recente", "Recente", "Regione"), attributes=[*F.model()["attributes"], RECENT])
    w = F.World(storage, engine=engine, model_json=m)
    offered = written(w, now="2025-02-01T10:00:00")  # the run: 2025-01-02 and later are recent
    wide = w.compile(form="flatten", now="2025-02-01T10:00:00")["plan"]
    assert "Recente" not in [c["name"] for c in wide["columns"]] and "sales.order_date" in [c["name"] for c in wide["columns"]]
    asked = "2025-03-10T09:00:00"  # the question, 37 days later: 2025-02-08 and later are recent
    q = {"measures": ["Ricavi"], "attributes": ["Recente"]}
    by_tables = {bool(r["Recente"]): r["Ricavi"] for r in w.rows(q, now=asked)}
    assert by_tables == {False: 470.0, True: 30.0}  # recent: 2025-02-14 (10) and 2025-03-02 (20); a frozen column has 2025-01-05 recent too
    # the wide table and the aggregate agree with the tables, which a frozen column would not (it would say 2025-01-05 is recent)
    from_wide = w.query(q, flat=w.flat, now=asked)
    assert {bool(r["Recente"]): r["Ricavi"] for r in from_wide["rows"]} == by_tables
    both(w, offered, q, None, now=asked)
    both(w, offered, {"measures": ["Ricavi"], "attributes": ["Regione"], "filters": [{"attribute": "Recente", "op": "=", "value": True}]}, None, now=asked)
    # an aggregate that does not need the attribute is still read
    both(w, [{**o, "name": "per recente"} for o in offered], {"measures": ["Ricavi"], "attributes": ["Regione"]}, "per recente", now=asked)
    # a table written by an older run holds the column with the day of that run: it is not read
    old = {**w.flat, "columns": [*w.flat["columns"], {"name": "Recente", "dtype": "Boolean"}]}
    assert {bool(r["Recente"]): r["Ricavi"] for r in w.query(q, flat=old, now=asked)["rows"]} == by_tables


@pytest.mark.parametrize("engine", ENGINES)
def test_a_wide_table_written_before_with_no_raw_column_gives_the_value_it_holds(storage, engine, tmp_path):
    """A table of the version before holds the attribute's column and not the column it is worked out from: it is read as it is (the
    day of its run) until the model is run again, and no question fails."""
    m = modelled(attributes=[*F.model()["attributes"], RECENT])
    w = F.World(storage, engine=engine, model_json=m)
    path = str(tmp_path / "old_wide.parquet")
    pl.DataFrame({"Recente": [True, False], "sales.amount": [1.0, 2.0]}).write_parquet(path)
    storage.upload_file(path, F.BUCKET, "semantic/old_wide.parquet")
    flat = {"bucket": F.BUCKET, "key": "semantic/old_wide.parquet", "columns": [{"name": "Recente", "dtype": "Boolean"}, {"name": "sales.amount", "dtype": "Float64"}]}
    rows = w.query({"measures": ["Ricavi"], "attributes": ["Recente"]}, flat=flat, now="2025-03-10T09:00:00")["rows"]
    assert {bool(r["Recente"]): r["Ricavi"] for r in rows} == {True: 1.0, False: 2.0}


@pytest.mark.parametrize("engine", ENGINES)
def test_a_volatile_attribute_named_like_a_table_does_not_take_the_tables_columns_away(storage, engine):
    """The attribute «sales» (TODAY()) and the facts table «sales»: the wide table's columns `sales.amount` are the table's, not the attribute's."""
    same = {"name": "sales", "table": "sales", "expression": 'DATEADD("d", -30, TODAY()) <= [sales.order_date]'}
    w = F.World(storage, engine=engine, model_json=modelled(attributes=[*F.model()["attributes"], same]))
    written(w, now="2025-02-01T10:00:00")
    q = {"measures": ["Ricavi"], "attributes": ["Regione"]}
    by_tables = {r["Regione"]: r["Ricavi"] for r in w.rows(q, now="2025-03-10T09:00:00")}
    assert {r["Regione"]: r["Ricavi"] for r in w.query(q, flat=w.flat, now="2025-03-10T09:00:00")["rows"]} == by_tables


@pytest.mark.parametrize("engine", ENGINES)
def test_a_column_named_like_a_date_level_is_no_level_of_a_volatile_attribute_without_dates(storage, engine):
    """The attribute «sales» (TODAY(), no dates) and a column `day` of the facts: `sales.day` of the wide table is the column, no level."""
    same = {"name": "sales", "table": "sales", "expression": 'DATEADD("d", -30, TODAY()) <= [sales.order_date]'}
    m = modelled(attributes=[*F.model()["attributes"], same])
    m["measures"] = [*m["measures"], {"name": "Giorni", "expression": "SUM([sales.day])"}]
    w = F.World(storage, engine=engine, model_json=m, sales=F.SALES.with_columns(day=pl.lit(1)))
    written(w, now="2025-02-01T10:00:00")
    q = {"measures": ["Giorni"], "attributes": ["Regione"]}
    by_tables = {r["Regione"]: r["Giorni"] for r in w.rows(q, now="2025-03-10T09:00:00")}
    assert by_tables and {r["Regione"]: r["Giorni"] for r in w.query(q, flat=w.flat, now="2025-03-10T09:00:00")["rows"]} == by_tables
