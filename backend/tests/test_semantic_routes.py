"""POST /semantic/check, /semantic/compile and /semantic/query: the contract of the three internal routes. The hop to
the preview worker is replaced by a call of the same job in this process; what is tested is what the gateway sees:
the shape of the answers, and the statuses of the errors."""
from __future__ import annotations

import pytest
from fastapi import HTTPException

from app.api.main import app
from app.api.routes import semantic as route
from app.api.routes import tasks as tasks_route
from app.tasks import semantic_jobs
from tests import semantic_fixtures as F


@pytest.fixture
def worker(storage, monkeypatch):
    world = F.World(storage)
    seen = []

    def on_worker(task_name, kwargs, slot, *a, **k):
        seen.append((task_name, slot))
        return semantic_jobs.run(kwargs["action"], kwargs["payload"], world.engines)

    monkeypatch.setattr(tasks_route, "on_preview_worker", on_worker)
    world.seen = seen
    return world


def body(world, cls, **extra):
    if cls is route.SemanticCompile:
        extra.setdefault("form", "question")
    return cls(model=world.model, tables=world.tables, engine="duckdb", **extra)


def test_the_routes_are_mounted_and_behind_the_gateway_guard():
    paths = set(app.openapi()["paths"])
    assert {"/semantic/check", "/semantic/compile", "/semantic/query"} <= paths
    from app.api.gateway_only import GatewayOnly
    assert any(m.cls is GatewayOnly for m in app.user_middleware)


def test_query_answers_columns_rows_truncated_and_warnings(worker):
    out = route.query(body(worker, route.SemanticQuery, question={"measures": ["Ricavi", "Margine %"], "attributes": ["Regione"], "limit": 2}))
    assert set(out) == {"columns", "rows", "truncated", "warnings", "tables"}  # no chain unless asked
    assert out["columns"] == [{"name": "Regione", "kind": "text", "format": ""},
                              {"name": "Ricavi", "kind": "float", "format": "#,##0.00"},
                              {"name": "Margine %", "kind": "float", "format": ""}]
    assert out["truncated"] is True and len(out["rows"]) == 2 and out["rows"][0]["Regione"] == "Francia"
    assert worker.seen == [("app.tasks.semantic_jobs.semantic_task", None)]


def test_compile_gives_the_chain_of_a_question_and_of_the_wide_table(worker):
    q = route.compile_(body(worker, route.SemanticCompile, question={"measures": ["Righe"], "attributes": ["Cliente"]}))
    assert q["empty"] is False and q["plan"]["tables"] == ["sales", "customer"]
    assert {"bucket", "input_key", "operations", "columns", "tables", "warnings"} <= set(q["plan"])
    flat = route.compile_(body(worker, route.SemanticCompile, form="flatten"))
    assert flat["plan"]["columns"][0]["name"] == "Cliente"


def test_check_gives_problems_item_by_item_and_the_keys(worker):
    ok = route.check(body(worker, route.SemanticCheck, keys=True))
    assert ok["problems"] == [] and [k["table"] for k in ok["keys"]] == ["customer", "region"] and ok["warnings"] == []
    worker.model["measures"][1]["expression"] = "SUM([sales.ghost])"
    bad = route.check(body(worker, route.SemanticCheck, keys=True))
    assert [p["path"] for p in bad["problems"]] == ["measures[1].expression", "measures[2].expression"]  # and Margine %, which uses the broken Costi
    assert bad["keys"] is None  # the keys are read when the model has no problem


@pytest.mark.parametrize("question, status", [
    ({"measures": ["Ghost"]}, 422),
    ({"measures": ["Righe"], "limit": 99999}, 422),
    ({}, 422),
])
def test_a_question_that_cannot_be_asked_is_a_422_with_the_reason(worker, question, status):
    with pytest.raises(HTTPException) as e:
        route.query(body(worker, route.SemanticQuery, question=question))
    assert e.value.status_code == status and e.value.detail


def test_an_engine_that_cannot_hold_models_is_a_422(worker):
    with pytest.raises(HTTPException) as e:
        route.query(route.SemanticQuery(model=worker.model, tables=worker.tables, engine="polars", question={"measures": ["Righe"]}))
    assert e.value.status_code == 422 and "another engine" in e.value.detail


@pytest.mark.parametrize("exc, tag", [("SourceNotFoundError", "not_found"), ("OperationError", "unprocessable"), ("EngineError", "bad_request")])
def test_the_errors_of_the_engine_keep_their_tags(exc, tag):
    from app.engine import exceptions

    class Broken:
        def preview(self, *a, **k):
            raise {"SourceNotFoundError": lambda: exceptions.SourceNotFoundError("b", "it said so"),
                   "OperationError": lambda: exceptions.OperationError("join", 1, "it said so"),
                   "EngineError": lambda: exceptions.EngineError("it said so")}[exc]()

    payload = {"model": F.model(), "engine": "duckdb", "question": {"measures": ["Righe"]},
               "tables": {"sales": {"source": {"bucket": "b", "key": "k"}}, "customer": {"source": {"bucket": "b", "key": "k"}},
                          "region": {"source": {"bucket": "b", "key": "k"}}}}
    out = semantic_jobs.run("query", payload, lambda name: Broken())
    assert out["ok"] is False and out["error"] == tag and "it said so" in out["detail"]
    assert semantic_jobs.run("nope", payload)["error"] == "bad_request"


def test_row_rules_through_the_route(storage, monkeypatch):
    from tests.test_semantic_compile import ruled

    w = ruled(storage, "Regione")
    monkeypatch.setattr(tasks_route, "on_preview_worker",
                        lambda t, kw, slot, *a, **k: semantic_jobs.run(kw["action"], kw["payload"], w.engines))
    req = lambda who: route.SemanticQuery(model=w.model, tables=w.tables, engine="duckdb", permissions=w.permissions,  # noqa: E731
                                            asker={"login": who}, question={"measures": ["Righe"], "attributes": ["Regione"]})
    assert [r["Regione"] for r in route.query(req("carol"))["rows"]] == ["Italia"]
    nobody = route.query(req("stranger"))
    assert nobody["rows"] == [] and nobody["warnings"][0]["code"] == "no_rows_visible"
    as_compile = route.SemanticCompile(**{**req("stranger").model_dump(exclude={"explain"}), "form": "question"})
    assert route.compile_(as_compile)["empty"] is True


# ── the forms, and what a person is never shown ──────────────────────────────
def test_a_query_has_no_form_and_a_compile_must_have_one():
    from pydantic import ValidationError

    assert "form" not in route.SemanticQuery.model_fields
    with pytest.raises(ValidationError):
        route.SemanticCompile(model={}, tables={}, question={"measures": ["x"]})  # a missing form is not «flatten»
    with pytest.raises(ValidationError):
        route.SemanticQuery(model={}, tables={})  # a query without a question


def test_the_service_refuses_what_is_not_a_question_with_a_message_not_a_500(worker):
    from app.semantic import service
    from app.semantic.model import ModelError

    p = worker.payload({"measures": ["Righe"]})
    with pytest.raises(ModelError, match="wide table is compiled, not queried"):
        service.query_payload({**p, "form": "flatten"}, worker.engines)
    with pytest.raises(ModelError, match="A query is a question"):
        service.query_payload(worker.payload(), worker.engines)
    with pytest.raises(ModelError, match="«form» is question, flatten or aggregate"):
        service.compile_payload({k: v for k, v in p.items() if k != "form"}, worker.engines)
    with pytest.raises(ModelError, match="for the model's run"):
        service.compile_payload(worker.payload(form="flatten", asker={"login": "x"}), worker.engines)
    # through the task: a message with its status, never an exception
    out = semantic_jobs.run("query", worker.payload(), worker.engines)
    assert out["ok"] is False and out["error"] == "unprocessable"


def test_the_chain_is_answered_only_when_it_is_asked_for(worker):
    q = {"measures": ["Righe"], "attributes": ["Regione"]}
    assert "chain" not in route.query(body(worker, route.SemanticQuery, question=q))
    with_chain = route.query(body(worker, route.SemanticQuery, question=q, explain=True))
    assert with_chain["chain"][0]["type"] == "select"


def test_the_row_rules_hold_in_every_form_that_can_be_asked_with_an_asker(storage):
    """The question (live, and over the materialized table) has the rules; the wide table refuses an asker."""
    from tests.test_semantic_compile import ruled

    w = ruled(storage, "Regione")
    q = {"measures": ["Righe"], "attributes": ["Regione"]}
    live = w.query(q, asker={"login": "carol"}, permissions=w.permissions)
    assert [r["Regione"] for r in live["rows"]] == ["Italia"]
    plan = w.compile(form="flatten")["plan"]  # the wide table of the model's run: all the rows, no asker
    from app.engine.base import DataSource

    dest = DataSource(bucket=plan["bucket"], key="datasets/semantic_ruled_wide.parquet")
    w.engine.run(DataSource(bucket=plan["bucket"], key=plan["input_key"]), plan["operations"], dest, use_cache=False)
    cols = w.engine.preview(dest, [], limit=1, use_cache=False).columns
    flat = {"bucket": dest.bucket, "key": dest.key, "columns": [{"name": c.name, "dtype": c.dtype} for c in cols]}
    over_flat = w.query(q, asker={"login": "carol"}, permissions=w.permissions, flat=flat)
    assert [r["Regione"] for r in over_flat["rows"]] == ["Italia"]  # the same rule over the written table
    assert w.query(q, asker={"login": "stranger"}, permissions=w.permissions, flat=flat)["rows"] == []


# ── who would see every row of the written table ─────────────────────────────
def test_readers_who_lack_the_star_on_a_rule_are_named(storage, monkeypatch):
    from tests.test_semantic_compile import ruled

    w = ruled(storage, "Regione", "Fascia")  # `*`: boss on both, bob@x.com on Regione only
    monkeypatch.setattr(tasks_route, "on_preview_worker",
                        lambda t, kw, slot, *a, **k: semantic_jobs.run(kw["action"], kw["payload"], w.engines))
    req = lambda readers: route.SemanticReaders(model=w.model, engine="duckdb", permissions=w.permissions,  # noqa: E731
                                                  readers=readers)
    out = route.readers(req([{"login": "boss", "email": "boss"}, {"login": "carol"}, {"login": "bob@x.com", "email": "bob@x.com"},
                             {"login": "someone", "groups": ["Boss "]}, {"login": ""}]))
    assert out["rules"] == 2 and out["readers"] == 5
    by = {x["login"]: x["rules"] for x in out["lacking"]}
    assert by == {"carol": ["Regione", "Fascia"], "bob@x.com": ["Fascia"], "": ["Regione", "Fascia"]}
    # boss, and whoever is in a group called «Boss », have the star on both rules: only those who do not are named
    assert out["lacking_count"] == 3
    assert route.readers(req([{"login": "boss"}]))["lacking_count"] == 0


def test_readers_of_a_model_without_rules_lack_nothing(worker):
    out = route.readers(route.SemanticReaders(model=worker.model, engine="duckdb", readers=[{"login": "anyone"}]))
    assert out == {"rules": 0, "readers": 1, "lacking_count": 0, "lacking": []}


def test_readers_asks_for_a_list_and_the_permissions_of_each_rule(storage):
    from tests.test_semantic_compile import ruled

    w = ruled(storage, "Regione")
    from app.semantic import service
    from app.semantic.model import ModelError

    with pytest.raises(ModelError):
        service.readers_payload({"model": w.model, "engine": "duckdb", "readers": "boss", "permissions": w.permissions}, w.engines)
    with pytest.raises(ModelError):
        service.readers_payload({"model": w.model, "engine": "duckdb", "readers": [{"login": "boss"}]}, w.engines)


def test_readers_is_mounted_behind_the_gateway_guard():
    assert "/semantic/readers" in set(app.openapi()["paths"])


def test_the_lacking_list_is_cut_but_counted(storage):
    from tests.test_semantic_compile import ruled
    from app.semantic import service

    w = ruled(storage, "Regione")
    many = [{"login": f"user{i}@x.com"} for i in range(service.MAX_LACKING_LISTED + 7)]
    out = service.readers_payload({"model": w.model, "engine": "duckdb", "readers": many, "permissions": w.permissions}, w.engines)
    assert out["lacking_count"] == len(many) and len(out["lacking"]) == service.MAX_LACKING_LISTED


# ── who would see the rows of whoever sends ──────────────────────────────────
def _covers(w, owner, recipients):
    from app.semantic import service

    out = service.covers_payload({"model": w.model, "engine": "duckdb", "permissions": w.permissions, "owner": owner,
                                  "recipients": recipients}, w.engines)
    return {r["recipient"]: r for r in out["recipients"]}


def test_covers_follows_the_rules_of_the_spec_and_never_says_a_value(storage):
    from tests.test_semantic_compile import ruled

    w = ruled(storage, "Regione")  # alice: Italia+Francia, carol: Italia, boss: *, eu: Francia+Germania, nobody: nothing
    r = _covers(w, {"login": "alice", "email": "alice"}, [
        {"login": "carol", "email": "carol"},  # narrower
        {"login": "boss", "email": "boss"},  # `*` covers
        {"login": "alice2", "email": "alice2", "groups": ["alice"]},  # the same rows by a group: covers
        {"login": "eu", "email": "eu"},  # a part of the rows only
        {"login": "stranger", "email": "stranger"},  # no row at all
    ])
    assert {k: v["covers"] for k, v in r.items()} == {"carol": False, "boss": True, "alice2": True, "eu": False, "stranger": False}
    assert r["carol"] == {"recipient": "carol", "covers": False, "rule": "Regione", "missing": 1}
    assert r["eu"]["missing"] == 1 and r["stranger"]["missing"] == 2
    text = repr(r)
    assert all(v not in text for v in ("Italia", "Francia", "Germania"))  # no value leaves the engine


def test_covers_with_a_star_scheduler_and_with_a_scheduler_who_sees_nothing(storage):
    from tests.test_semantic_compile import ruled

    w = ruled(storage, "Regione")
    r = _covers(w, {"login": "boss"}, [{"login": "alice"}, {"login": "bob@x.com", "email": "bob@x.com"}])
    assert r["alice"] == {"recipient": "alice", "covers": False, "rule": "Regione", "missing": None}
    assert r["bob@x.com"]["covers"] is True  # a recipient with `*` covers a scheduler with `*`
    # a scheduler with no row sees nothing: nothing leaks, whoever the recipient is
    assert _covers(w, {"login": "stranger"}, [{"login": "carol"}, {"login": "nobody"}])["nobody"]["covers"] is True


def test_covers_is_ands_the_rules_and_names_the_one_that_fails(storage):
    from tests.test_semantic_compile import ruled

    w = ruled(storage, "Regione", "Fascia")  # Fascia: carol Giovani, dan Adulti, boss *
    r = _covers(w, {"login": "carol"}, [{"login": "dan"}, {"login": "boss"}, {"login": "carol"}])
    assert r["dan"]["covers"] is False and r["dan"]["rule"] == "Fascia"  # dan covers Regione (Italia), not Fascia
    assert r["boss"]["covers"] is True and r["carol"]["covers"] is True


def test_covers_of_a_model_without_rules_covers_everyone(worker):
    from app.semantic import service

    out = service.covers_payload({"model": worker.model, "engine": "duckdb", "owner": {"login": "a"}, "recipients": [{"login": "x"}]},
                                 worker.engines)
    assert out["rules"] == 0 and out["recipients"][0]["covers"] is True


def test_covers_asks_for_an_owner_a_list_and_at_most_200(storage):
    from tests.test_semantic_compile import ruled
    from app.semantic import service
    from app.semantic.model import ModelError

    w = ruled(storage, "Regione")
    base = {"model": w.model, "engine": "duckdb", "permissions": w.permissions}
    with pytest.raises(ModelError):
        service.covers_payload({**base, "recipients": [{"login": "a"}]}, w.engines)  # no owner
    with pytest.raises(ModelError):
        service.covers_payload({**base, "owner": {"login": "a"}, "recipients": "x"}, w.engines)
    with pytest.raises(ModelError):
        service.covers_payload({**base, "owner": {"login": "a"}, "recipients": [{"login": str(i)} for i in range(201)]}, w.engines)


def test_covers_is_mounted_and_runs_through_the_route(storage, monkeypatch):
    from tests.test_semantic_compile import ruled

    w = ruled(storage, "Regione")
    monkeypatch.setattr(tasks_route, "on_preview_worker",
                        lambda t, kw, slot, *a, **k: semantic_jobs.run(kw["action"], kw["payload"], w.engines))
    assert "/semantic/covers" in set(app.openapi()["paths"])
    out = route.covers(route.SemanticCovers(model=w.model, engine="duckdb", permissions=w.permissions, owner={"login": "alice"},
                                            recipients=[{"login": "carol"}]))
    assert out["recipients"][0]["covers"] is False


def test_covers_is_by_values_exactly_and_a_strict_superset_covers(storage):
    import polars as pl
    from tests.test_semantic_compile import ruled

    w = ruled(storage, "Regione")
    frame = pl.DataFrame({"utente": ["own"] * 3 + ["big"] * 4 + ["same"] * 3 + ["low"] * 3 + ["pad"] * 3 + ["part"] * 2,
                          "regione": ["Nord", "Centro", "Sud", "Nord", "Centro", "Sud", "Est", "Nord", "Centro", "Sud",
                                      "nord", "Centro", "Sud", "Nord ", "Centro", "Sud", "Nord", "Centro"]})
    w.permissions = [{"source": {"bucket": s.bucket, "key": s.key}} for s in F.upload_all(storage, p0=frame).values()]
    r = _covers(w, {"login": "own"}, [{"login": n} for n in ("big", "same", "low", "pad", "part", "own")])
    assert {k: v["covers"] for k, v in r.items()} == {"big": True, "same": True, "low": False, "pad": True, "part": False, "own": True}
    # the values are compared as the rule reads them (the cast to text takes the spaces around a value off, as the question's
    # own read does), and exactly otherwise: a difference of case is a value the recipient lacks
    assert r["low"]["missing"] == 1 and r["part"]["missing"] == 1


def test_covers_names_of_one_person_are_a_union(storage):
    import polars as pl
    from tests.test_semantic_compile import ruled

    w = ruled(storage, "Regione")
    frame = pl.DataFrame({"utente": ["own", "own", "ann", "team"], "regione": ["Nord", "Sud", "Nord", "Sud"]})
    w.permissions = [{"source": {"bucket": s.bucket, "key": s.key}} for s in F.upload_all(storage, p0=frame).values()]
    r = _covers(w, {"login": "own"}, [{"login": "ann", "email": "ann", "groups": ["Team"]}])
    assert r["ann"]["covers"] is True  # Nord by the login, Sud by the group: the union covers
    assert _covers(w, {"login": "own"}, [{"login": "ann"}])["ann"]["covers"] is False


def test_covers_a_name_with_too_many_values_is_a_mistake_said_without_a_column(storage, monkeypatch):
    from tests.test_semantic_compile import ruled
    from app.semantic import service
    from app.semantic.model import ModelError

    w = ruled(storage, "Regione")
    monkeypatch.setattr(service, "MAX_PERMISSION_VALUES", 1)  # alice has two regions
    with pytest.raises(ModelError) as e:
        _covers(w, {"login": "carol"}, [{"login": "alice"}])
    assert "regione" not in str(e.value).lower() and "utente" not in str(e.value).lower() and "more than 1 values" in str(e.value)
