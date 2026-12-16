"""What a dashboard or a report says of a semantic model's dataset when the model cannot give it rows, or gives it as
someone else's, or twice (docs/specs/semantic-model-consumers.md, «The answer, tile by tile»): the corrections of the
consolidation. Datasets that do not ask a model are not here: a test that proves they stay as they were is in each one's own file.
"""
from __future__ import annotations

from datetime import datetime, timezone

import pytest

from app.reports import dashboard_layout as dl
from app.reports import data as rdata
from app.reports import model as rmodel
from app.reports import tile_cache, tiles
from app.semantic import service
from tests import semantic_fixtures as F
from tests.test_dashboard_model_clicks import MEASURES, asked_as, bars, click, kpi, report, spec
from tests.test_dashboard_model_clicks import dataset as _dataset
from tests.test_semantic_compile import ruled


@pytest.fixture
def stranger_world(storage, monkeypatch):
    w = ruled(storage, "Regione")
    monkeypatch.setattr(service, "default_engines", w.engines)
    return w


def dataset(name: str, attributes: list[str], measures: list[str]) -> dict:
    """A dataset of the model whose measures add up (what a rule of the model that says so lets a report sum)."""
    d = _dataset(name, attributes, measures)
    for f in d["fields"]:
        if f["model"]["role"] == "measure":
            f["model"]["reagg"] = "sum"
    return d


def stranger_datasets(w) -> dict:
    return {"by_region": asked_as(w, "stranger", {"measures": MEASURES, "attributes": ["Regione"]}),
            "by_year": asked_as(w, "stranger", {"measures": MEASURES, "attributes": ["Data ordine.year"]}),
            "company": asked_as(w, "stranger", {"measures": MEASURES, "attributes": []})}


def year_dataset() -> dict:
    d = dataset("by_year", ["Data ordine.year"], MEASURES)
    d["fields"][0]["type"] = "int"
    return d


def dashboard() -> dict:
    items = [kpi("total", "SUM([Ricavi])", "company"), bars("bars", "by_region"),
             {"id": "recent", "type": "kpi", "dataset": "by_year", "value": "SUMIF([Data ordine.year] >= 2024, [Ricavi])"},
             {"id": "rows", "type": "table", "dataset": "by_region", "columns": [{"header": "Regione", "value": "[Regione]"}]}]
    return report([dataset("by_region", ["Regione"], MEASURES), year_dataset(), dataset("company", [], MEASURES)], items)


def test_whoever_sees_nothing_gets_a_notice_in_every_tile_and_no_error(stranger_world):
    got = tiles.compute(dashboard(), stranger_datasets(stranger_world))["tiles"]
    assert set(got) == {"total", "bars", "recent", "rows"}
    for tile_id, answer in got.items():
        assert "error" not in answer, (tile_id, answer)
        assert answer["notice"] == "no_rows_visible", (tile_id, answer)


def test_a_reader_who_sees_rows_gets_no_notice(stranger_world):
    datasets = {"by_region": asked_as(stranger_world, "alice", {"measures": MEASURES, "attributes": ["Regione"]}),
                "by_year": asked_as(stranger_world, "alice", {"measures": MEASURES, "attributes": ["Data ordine.year"]}),
                "company": asked_as(stranger_world, "alice", {"measures": MEASURES, "attributes": []})}
    got = tiles.compute(dashboard(), datasets)["tiles"]
    assert all("error" not in t and "notice" not in t for t in got.values()), got


def test_the_empty_answer_has_the_kinds_the_model_says(stranger_world):
    answer = service.query_frame(stranger_datasets(stranger_world)["by_year"]["semantic"], 100, 60)
    assert answer.no_rows_visible
    assert answer.frame.schema["Data ordine.year"].is_integer() and answer.frame.schema["Righe"].is_integer()
    assert [c["kind"] for c in answer.columns] == ["int", "float", "int"]


def said(m: rmodel.Model) -> list[str]:
    out: list[str] = []

    def walk(node):
        if isinstance(node, str):
            out.append(node)
        elif isinstance(node, dict):
            for k, v in node.items():
                if k not in ("st", "k"):
                    walk(v)
        elif isinstance(node, list):
            for v in node:
                walk(v)

    walk(m.doc["body"])
    return out


def test_the_pdf_of_whoever_sees_nothing_says_so_in_each_tile(stranger_world):
    grid = [{"id": i, "title": i, "grid": {"x": (n % 2) * 6, "y": (n // 2) * 4, "w": 6, "h": 4}}
            for n, i in enumerate(["total", "bars", "recent", "rows"])]
    for strict in (False, True):  # a Pushmail cell (strict) is not stopped by it: nothing is wrong with a reader who sees nothing
        m = dl.build(dashboard(), grid, stranger_datasets(stranger_world), strict=strict)
        text = said(m)
        assert text.count(rdata_text("en")) == 4, text


def rdata_text(lang: str) -> str:
    from app.reports import formats

    return formats.locale(lang).texts["no_rows"]


def test_a_report_with_a_table_says_it_where_the_table_would_be(stranger_world):
    d = dashboard()
    d["sections"]["body"]["items"][-1].update({"x": 0, "y": 10, "w": 180, "h": 40})
    from app.reports import definition as rd
    from app.reports import expressions as ex
    from app.reports import formats

    r = rd.load(d)
    data = {n: rdata.read_dataset(n, s, 1000, __import__("zoneinfo").ZoneInfo("UTC")) for n, s in stranger_datasets(stranger_world).items()
            if n == "by_region"}
    ctx = ex.Context(loc=formats.locale("en"), now=datetime(2026, 1, 1, tzinfo=timezone.utc))
    r.datasets = [x for x in r.datasets if x.name == "by_region"]
    m = rmodel.build(r, data, {}, ctx, None, "t", 400, False, True)
    assert rdata_text("en") in said(m)


# ── the cache's keys ─────────────────────────────────────────────────────────
class TinyValkey:
    """What the keys of the cache need of a Valkey: get, set, mget, pipelines, counters. No expiry."""

    def __init__(self):
        self.kv: dict[str, str] = {}

    def get(self, k):
        return self.kv.get(k)

    def set(self, k, v, nx=False, ex=None):
        if nx and k in self.kv:
            return None
        self.kv[k] = v
        return True

    def mget(self, keys):
        return [self.kv.get(k) for k in keys]

    def delete(self, *keys):
        return sum(self.kv.pop(k, None) is not None for k in keys)

    def hincrby(self, *a):
        return 1

    def pipeline(self, transaction=False):
        outer = self

        class P:
            def __enter__(self):
                return self

            def __exit__(self, *e):
                return False

            def set(self, k, v, ex=None):
                outer.kv[k] = v

            def execute(self):
                return []

        return P()


@pytest.fixture
def valkey(monkeypatch):
    v = TinyValkey()
    monkeypatch.setattr(tile_cache, "_client", v)
    monkeypatch.setattr(tile_cache, "_down_until", 0.0)
    return v


def asked(w, login: str, question: dict) -> dict:
    return asked_as(w, login, question)


def test_forty_tiles_on_one_dataset_compile_the_question_once(world_for_keys, valkey, monkeypatch):
    w = world_for_keys
    calls = []
    real = service.compile_payload
    monkeypatch.setattr(service, "compile_payload", lambda *a, **k: (calls.append(1), real(*a, **k))[1])
    items = [kpi(f"k{i}", "SUM([Ricavi])", "company") for i in range(40)]
    d = report([dataset("company", [], MEASURES)], items)
    d.update({"locale": "en", "timezone": "UTC"})
    request = {"definition": d, "datasets": {"company": asked_as(w, "alice", {"measures": MEASURES, "attributes": []})}, "params": {}}
    got = tile_cache._asked(request, 60, None)
    assert len(got.hashes) == 40
    assert len(calls) == 1, f"{len(calls)} compilations"


@pytest.fixture
def world_for_keys(storage, monkeypatch):
    w = ruled(storage, "Regione")
    monkeypatch.setattr(service, "default_engines", w.engines)
    return w


def test_a_refresh_by_hand_moves_the_numbers_of_readers_who_have_other_values_of_the_rules(world_for_keys, valkey):
    w = world_for_keys
    d = report([dataset("company", [], MEASURES)], [kpi("k", "SUM([Ricavi])", "company")])
    d.update({"locale": "en", "timezone": "UTC"})

    def hash_of(login: str, fresh=None) -> str:
        request = {"definition": d, "datasets": {"company": asked_as(w, login, {"measures": MEASURES, "attributes": []})}, "params": {}}
        return tile_cache._asked(request, 60, fresh).hashes["k"]

    before = {who: hash_of(who) for who in ("alice", "carol")}
    assert before["alice"] != before["carol"]  # other values of the rule: other rows, other keys
    hash_of("alice", fresh="token-1")  # alice refreshes
    after = {who: hash_of(who) for who in ("alice", "carol")}
    assert after["alice"] != before["alice"]
    assert after["carol"] != before["carol"], "carol keeps the numbers that were there before the refresh"
    # and the rows' entry says the same of the generation: a reader who did not ask for it reads the dataset again
    spec = asked_as(w, "carol", {"measures": MEASURES, "attributes": []})
    assert tile_cache.versioned(tile_cache.rows_hash(spec, 1000), spec).endswith("|token-1")


def test_a_dataset_that_is_not_a_model_has_no_second_generation(valkey):
    spec = {"input_key": "a", "bucket": "b", "operations": []}
    assert tile_cache.identity_of(spec) is None
    assert tile_cache.versioned("abc", spec) == ""


def test_the_cache_does_not_hand_the_first_readers_warnings_to_the_next(world_for_keys, monkeypatch):
    w = world_for_keys
    spec = asked_as(w, "alice", {"measures": MEASURES, "attributes": ["Regione"]})
    got = rdata.SemanticRead({"Regione": "String"}, None, False, 10, [{"code": "values_dropped", "message": "2 values dropped"}], None, {})
    assert got.extra()["warnings"]
    from app.reports.errors import ReportError  # noqa: F401

    entry = {"columns": {"Regione": "String"}, **got.extra()}
    import polars as pl
    from zoneinfo import ZoneInfo

    monkeypatch.setattr(tile_cache, "_index", lambda: type("I", (), {"storage": type("S", (), {"download_file": lambda *a: None})(), "bucket": "b",
                                                                     "object_key": lambda self, h: "k"})())
    monkeypatch.setattr(pl, "read_parquet", lambda *a, **k: pl.DataFrame({"Regione": ["Italia"]}))
    ds = tile_cache._from_file("d", "h", entry, tile_cache._now(), ZoneInfo("UTC"))
    assert ds is not None and ds.warnings == [] and spec


def test_two_models_nobody_sees_anything_of_do_not_share_the_key_of_their_empty_answer(storage, monkeypatch):
    first, second = ruled(storage, "Regione"), None
    m = F.model()
    m["measures"] = [*m["measures"], {"name": "Altro", "expression": "SUM([sales.cost])"}]
    second = F.World(storage, model_json={**first.model, "measures": m["measures"]})
    second.permissions = first.permissions
    monkeypatch.setattr(service, "default_engines", lambda name: first.engine)

    def key(w):
        payload = w.payload({"measures": ["Righe"], "attributes": ["Regione"]}, asker={"login": "stranger", "email": "stranger", "groups": []},
                            permissions=w.permissions)
        return service.chain_key(payload, 100)

    assert key(first) != key(second)
    assert key(first) == key(first)


# ── what a tile says ─────────────────────────────────────────────────────────
@pytest.fixture
def plain_world(storage, monkeypatch):
    w = F.World(storage)
    monkeypatch.setattr(service, "default_engines", w.engines)
    return w


def test_a_model_dataset_over_its_cap_says_its_own_cap_and_how_to_ask_less(plain_world, monkeypatch):
    monkeypatch.setattr(rdata, "semantic_cap", lambda m: 3)
    d = report([dataset("by_client", ["Cliente"], MEASURES)], [kpi("k", "SUM([Ricavi])", "by_client")])
    got = tiles.compute(d, {"by_client": spec(plain_world, ["Cliente"], MEASURES)})["tiles"]["k"]
    assert got["code"] == "truncated"
    assert "more than 3 rows" in got["error"] and "ask a model" not in got["error"] or "one that asks a model" in got["error"]
    assert "coarser grain" in got["error"] and "a dashboard reads" not in got["error"]


def test_a_click_that_has_no_dataset_of_its_own_to_read_cuts_nothing_of_the_rows_of_the_others(plain_world):
    d = report([dataset("by_region", ["Regione"], MEASURES)], [bars("bars", "by_region"), kpi("k", "SUM([Ricavi])", "by_region")])
    datasets = {"by_region": spec(plain_world, ["Regione"], MEASURES)}
    whole = tiles.compute(d, datasets)["tiles"]["k"]["value"]
    # a click on a model with no variant (it counts for nothing): the KPI is what it was, and not the rows of «Italia» cut in DuckDB
    got = tiles.compute(d, datasets, clicks=[click("bars", "Italia", base="by_region")])["tiles"]
    assert got["k"]["value"] == pytest.approx(whole)
    assert got["bars"]["chosen"]["rows"] == ["Italia"]


def test_the_dataset_made_for_a_click_is_named_as_the_one_it_is_of(plain_world):
    broken = report([dataset("by_region", ["Regione"], ["Nope"]), dataset("__click_0123456789ab", ["Regione"], ["Nope"])],
                    [kpi("k", "MAX([Nope])", "__click_0123456789ab")])
    own = spec(plain_world, ["Regione"], ["Nope"])
    got = tiles.compute(broken, {"by_region": own, "__click_0123456789ab": {**own, "of": "by_region"}})["tiles"]["k"]
    assert "__click_" not in got["error"], got
    assert "«by_region»" in got["error"] and got["code"] == "model"


def test_a_tile_hidden_by_its_condition_says_nothing_in_the_pdf(stranger_world):
    d = dashboard()
    for it in d["sections"]["body"]["items"]:
        if it["id"] in ("total", "rows"):
            it["visible"] = "1 = 2"
    grid = [{"id": i, "title": i, "grid": {"x": (n % 2) * 6, "y": (n // 2) * 4, "w": 6, "h": 4}}
            for n, i in enumerate(["total", "bars", "recent", "rows"])]
    m = dl.build(d, grid, stranger_datasets(stranger_world))
    assert said(m).count(rdata_text("en")) == 2, said(m)


def asgi_post(app, path: str, payload: dict, headers: dict) -> tuple[int, str]:
    """One POST through the whole app, its middleware included (no HTTP client is needed to make one)."""
    import asyncio
    import json

    raw = json.dumps(payload).encode()
    scope = {"type": "http", "asgi": {"version": "3.0"}, "http_version": "1.1", "method": "POST", "path": path, "raw_path": path.encode(),
             "query_string": b"", "scheme": "http", "server": ("test", 80), "client": ("test", 1), "root_path": "",
             "headers": [(b"content-type", b"application/json"), (b"content-length", str(len(raw)).encode()),
                         *[(k.lower().encode(), v.encode()) for k, v in headers.items()]]}
    out: dict = {"body": b""}
    sent = False

    async def receive():
        nonlocal sent
        if not sent:
            sent = True
            return {"type": "http.request", "body": raw, "more_body": False}
        return {"type": "http.disconnect"}

    async def send(message):
        if message["type"] == "http.response.start":
            out["status"] = message["status"]
        elif message["type"] == "http.response.body":
            out["body"] += message.get("body", b"")

    asyncio.run(app(scope, receive, send))
    return out["status"], out["body"].decode()


# ── the deadline of a query, from the route ──────────────────────────────────
def test_the_deadline_of_a_query_reaches_the_worker_from_the_route_and_stops_a_slow_query(storage, monkeypatch):
    import time

    from app.api.main import app
    from app.api.routes import tasks as tasks_route
    from app.core.crypto import INTERNAL_HEADER, internal_token
    from app.tasks import semantic_jobs

    w = F.World(storage)
    seen = []

    def on_worker(task_name, kwargs, slot, *a, **k):
        seen.append(kwargs["payload"].get("deadline_seconds"))
        return semantic_jobs.run(kwargs["action"], kwargs["payload"], w.engines)

    monkeypatch.setattr(tasks_route, "on_preview_worker", on_worker)
    body = {"model": w.model, "tables": w.tables, "engine": "duckdb", "question": {"measures": ["Righe"], "attributes": ["Regione"]}}
    head = {INTERNAL_HEADER: internal_token()}

    def post(payload):
        return asgi_post(app, "/semantic/query", payload, head)

    assert post({**body, "deadline_seconds": 30})[0] == 200
    assert seen == [30.0]
    assert post({**body, "deadline_seconds": 0})[0] == 422  # a limit that is no time

    real = w.engine.preview

    def slow(*a, **k):
        for _ in range(500):  # a query the engine does not end: the deadline interrupts it between two steps
            time.sleep(0.01)
        return real(*a, **k)

    monkeypatch.setattr(w.engine, "preview", slow)
    status, text = post({**body, "deadline_seconds": 0.3})
    assert status == 422 and "too long" in text, text


def test_a_slow_compile_of_a_key_is_the_models_own_failure_and_the_other_tiles_come_out_as_usual(storage, valkey, monkeypatch):
    import time

    w = F.World(storage)
    monkeypatch.setattr(service, "default_engines", w.engines)
    from tests.test_semantic_dataset import settings

    settings(monkeypatch, dataset_seconds=0.3)
    real = service.compile_payload

    def slow(*a, **k):
        for _ in range(500):
            time.sleep(0.01)
        return real(*a, **k)

    monkeypatch.setattr(service, "compile_payload", slow)
    plain = {"bucket": "b", "input_key": "datasets/1/one.parquet", "operations": [], "engine": "duckdb"}
    d = report([dataset("company", [], MEASURES)], [kpi("k", "SUM([Ricavi])", "company")])
    d["datasets"].append({"name": "orders", "source": {"kind": "sql", "sql": "SELECT 1"}, "calculated": []})
    d["sections"]["body"]["items"].append({"id": "o", "type": "kpi", "dataset": "orders", "x": 0, "y": 0, "w": 10, "h": 10, "value": "COUNT()"})
    d.update({"locale": "en", "timezone": "UTC"})
    request = {"definition": d, "datasets": {"company": spec(w, [], MEASURES), "orders": plain}, "params": {}}
    got = tile_cache._asked(request, 60, None)  # does not raise: nothing is «superseded»
    assert set(got.hashes) == {"k", "o"}
    again = tile_cache._asked(request, 60, None)
    assert got.hashes["k"] != again.hashes["k"] and got.hashes["o"] == again.hashes["o"]  # the model's key is of its own, once
