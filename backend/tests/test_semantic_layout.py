"""The wide table's order and indexes (app/semantic/layout.py): the rules that choose them, the chains that carry
them (the wide table sorted, an aggregate sorted) and what a question over the written table asks the engine for."""
from __future__ import annotations

import polars as pl

from app.engine.base import DataSource
from app.semantic import layout as semlayout
from app.semantic import model as semmodel
from tests import semantic_fixtures as F
from tests.test_semantic_aggregates import agg, modelled, written
from tests.test_semantic_compile import ruled


def cols(**kinds: str) -> list[dict]:
    return [{"name": n.replace("__", "."), "kind": k} for n, k in kinds.items()]


def parsed(**changes) -> semmodel.Model:
    return semmodel.parse(F.model(**changes))


# ── the rules ─────────────────────────────────────────────────────────────────
def test_the_rules_come_first_then_the_main_date():
    m = F.model()
    m["row_rules"] = [{"attribute": "Regione", "permissions": {"who": "u", "value": "r", "datasource_id": 1}},
                      {"attribute": "Fascia", "permissions": {"who": "u", "value": "f", "datasource_id": 2}},
                      {"attribute": "Regione", "permissions": {"who": "u", "value": "r2", "datasource_id": 3}}]
    out = semlayout.layout(semmodel.parse(m), cols(Regione="text", Fascia="text", Cliente="text"))
    assert out["order_by"] == ["Regione", "Fascia"]  # no doubles, and no date: it is not a column of this table
    out = semlayout.layout(semmodel.parse(m), [*cols(Regione="text", Fascia="text", Cliente="text"), {"name": "Data ordine", "kind": "date"}])
    assert out["order_by"] == ["Regione", "Fascia", "Data ordine"]


def test_with_no_rules_the_main_date_is_the_order():
    out = semlayout.layout(parsed(), [*cols(Regione="text", Cliente="text", Fascia="text"), {"name": "Data ordine", "kind": "date"},
                                      *({"name": f"Data ordine.{lv}", "kind": "int"} for lv in semmodel.DATE_LEVELS)])
    assert out["order_by"] == ["Data ordine"]
    # the primary index is not repeated as a min/max; the levels and the text attributes have theirs
    assert out["minmax"] == [f"Data ordine.{lv}" for lv in semmodel.DATE_LEVELS]
    assert out["bloom"] == ["Cliente", "Regione", "Fascia"]


def test_a_hierarchy_that_opens_with_a_date_level_names_the_date():
    m = F.model(hierarchies=[{"name": "Tempo", "levels": ["Data ordine.year", "Data ordine.month"]}])
    m["attributes"].append({"name": "Spedizione", "table": "sales", "column": "ship_date", "dates": True})
    m["hierarchies"].insert(0, {"name": "Consegna", "levels": ["Spedizione.year"]})
    kinds = [{"name": "Data ordine", "kind": "date"}, {"name": "Spedizione", "kind": "datetime"}]
    assert semlayout.layout(semmodel.parse(m), kinds)["order_by"] == ["Spedizione"]
    # a date attribute with no date levels: the first one of the model that is a date
    m["attributes"] = [dict(a, dates=False) for a in m["attributes"]]
    m["hierarchies"] = []
    assert semlayout.layout(semmodel.parse(m), kinds)["order_by"] == ["Data ordine"]


def test_with_neither_rules_nor_dates_the_first_hierarchy_is_the_order():
    m = F.model()
    m["attributes"] = [a for a in m["attributes"] if a["name"] != "Data ordine"]
    out = semlayout.layout(semmodel.parse(m), cols(Regione="text", Cliente="text", Fascia="text"))
    assert out["order_by"] == ["Regione", "Cliente"]
    assert out["bloom"] == ["Fascia"]  # the text columns not in the order


def test_nothing_to_sort_by_is_an_empty_layout():
    m = F.model(hierarchies=[])
    m["attributes"] = [{"name": "Cliente", "table": "customer", "column": "name"}]
    assert semlayout.layout(semmodel.parse(m), cols(Cliente="text")) == {"order_by": [], "minmax": [], "bloom": ["Cliente"]}


def test_the_order_has_four_columns_at_most_and_the_indexes_thirty_two():
    m = F.model()
    names = [f"A{i}" for i in range(40)]
    m["attributes"] = [{"name": n, "table": "sales", "column": "qty"} for n in names]
    m["row_rules"] = [{"attribute": n, "permissions": {"who": "u", "value": "v", "datasource_id": 1}} for n in names[:6]]
    out = semlayout.layout(semmodel.parse(m), [{"name": n, "kind": "int"} for n in names])
    assert out["order_by"] == names[:4]
    assert len(out["minmax"]) + len(out["bloom"]) == semlayout.MAX_INDEXES
    assert out["minmax"] == names[1:33]  # the model's order, the first column of the order left out


def test_the_layout_is_deterministic_and_takes_only_the_columns_there_are():
    kinds = [*cols(Regione="text"), {"name": "Data ordine", "kind": "date"}]
    assert semlayout.layout(parsed(), kinds) == semlayout.layout(parsed(), list(reversed(kinds)))
    assert "Cliente" not in str(semlayout.layout(parsed(), kinds))


# ── the chains ────────────────────────────────────────────────────────────────
def test_the_wide_table_is_written_sorted_and_says_its_layout(storage):
    w = F.World(storage, model_json=modelled(agg("Per cliente", "Cliente")))
    plan = w.compile(form="flatten")["plan"]
    assert plan["layout"]["order_by"] == ["Data ordine"]
    ops = plan["operations"]
    assert ops[-2] == {"type": "sort", "params": {"by": ["Data ordine"], "descending": [False]}} and ops[-1]["type"] == "select"
    written(w)
    wide = pl.read_parquet(__import__("io").BytesIO(w.storage.blobs[(w.flat["bucket"], w.flat["key"])]))
    dates = wide["Data ordine"].to_list()
    assert dates == sorted(dates, key=lambda d: (d is None, d))


def test_an_aggregate_is_sorted_by_the_wide_tables_columns_first(storage):
    w = F.World(storage, model_json=modelled(agg("A", "Regione", "Data ordine")))
    plan = w.compile(form="flatten")["plan"]
    wide = "semantic/wide.parquet"
    plan = w.compile(form="aggregate", aggregate="A", wide={"bucket": plan["bucket"], "key": wide})["plan"]
    assert plan["layout"] is None  # an aggregate is small: it has an order, no copy
    assert plan["operations"][-1] == {"type": "sort", "params": {"by": ["Data ordine", "Regione"], "descending": [False, False]}}


# ── what a question over the written table asks of the engine ────────────────
class Spy:
    """The engine of the tests, noting what `preview` was called with."""

    def __init__(self, engine):
        self.engine, self.calls = engine, []

    def preview(self, *args, **kwargs):
        self.calls.append(kwargs)
        return self.engine.preview(*args, **{k: v for k, v in kwargs.items() if k != "indexes"})

    def __getattr__(self, name):
        return getattr(self.engine, name)


def test_a_question_over_the_wide_table_passes_its_order_and_indexes(storage):
    from app.semantic import service

    w = F.World(storage, model_json=modelled(agg("Per regione", "Regione")))
    written(w)
    spy = Spy(w.engine)
    question = {"measures": ["Righe"], "attributes": ["Cliente"]}
    service.query_payload(w.payload(question, flat=w.flat), lambda name: spy)
    hint = spy.calls[-1]
    assert hint["sort_keys"] == ["Data ordine"]
    assert hint["indexes"]["bloom"] == ["Cliente", "Regione", "Fascia"] and "Data ordine.year" in hint["indexes"]["minmax"]
    # the run's own layout is the same one: the copy a question asks for is the copy the run built
    run = w.compile(form="flatten")["plan"]["layout"]
    assert hint["sort_keys"] == run["order_by"] and hint["indexes"] == {"minmax": run["minmax"], "bloom": run["bloom"]}


def test_a_question_over_an_aggregate_or_the_tables_asks_for_no_copy(storage):
    from app.semantic import service

    w = F.World(storage, model_json=modelled(agg("Per regione", "Regione")))
    offered = written(w)
    spy = Spy(w.engine)
    service.query_payload(w.payload({"measures": ["Righe"], "attributes": ["Regione"]}, flat=w.flat, aggregates=offered), lambda name: spy)
    assert "sort_keys" not in spy.calls[-1] and "indexes" not in spy.calls[-1]
    live = Spy(w.engine)
    service.query_payload(w.payload({"measures": ["Righe"], "attributes": ["Regione"]}), lambda name: live)
    assert "sort_keys" not in live.calls[-1]


def test_a_pivot_over_the_wide_table_passes_them_too(storage):
    from app.semantic import service

    w = F.World(storage, model_json=modelled())
    written(w)
    spy = Spy(w.engine)
    service.query_payload(w.payload({"measures": ["Righe"], "attributes": ["Regione"], "columns": ["Fascia"]}, flat=w.flat), lambda name: spy)
    assert len(spy.calls) == 2 and all(c["sort_keys"] == ["Data ordine"] for c in spy.calls)


def test_a_rule_makes_the_wide_table_sorted_by_it(storage):
    w = ruled(storage, "Regione")
    plan = w.compile(form="flatten")["plan"]
    assert plan["layout"]["order_by"][0] == "Regione"


# ── the run's task and the route ─────────────────────────────────────────────
COPY = {"order_by": ["Data ordine"], "minmax": ["Data ordine.year"], "bloom": ["Cliente"], "group": "semantic-model:7"}


def test_the_task_asks_the_engine_to_pin_the_copy_and_survives_its_failure(storage, monkeypatch):
    import app.tasks.jobs as jobs
    from tests.test_semantic_aggregates import _Writer

    class Pinning(_Writer):
        def __init__(self, storage, fail=False):
            super().__init__(storage)
            self.fail, self.pinned = fail, []

        def pin_copy(self, destination, copy):
            self.pinned.append((destination.key, copy))
            if self.fail:
                raise RuntimeError("the server is down")

    monkeypatch.setattr(jobs, "get_storage_service", lambda: storage)
    engine = Pinning(storage)
    monkeypatch.setattr(jobs, "get_engine", lambda name=None: engine)
    jobs.transform_data_task("b", "in", [], "datasets/new/main.parquet", copy=COPY)
    assert engine.pinned == [("datasets/new/main.parquet", COPY)]
    jobs.transform_data_task("b", "in", [], "datasets/new/main.parquet")
    assert len(engine.pinned) == 1  # no copy asked, none pinned
    broken = Pinning(storage, fail=True)
    monkeypatch.setattr(jobs, "get_engine", lambda name=None: broken)
    assert jobs.transform_data_task("b", "in", [], "datasets/new/main.parquet", copy=COPY)["status"] == "success"
    # an engine that keeps no copies is not asked for one
    monkeypatch.setattr(jobs, "get_engine", lambda name=None: _Writer(storage))
    assert jobs.transform_data_task("b", "in", [], "datasets/new/main.parquet", copy=COPY)["status"] == "success"


def test_the_route_sends_the_copy_only_when_there_is_one_and_bounds_it(monkeypatch):
    import pytest
    from pydantic import ValidationError

    from app.api import models
    from app.api.routes import tasks as route

    sent = {}
    monkeypatch.setattr(route, "transform_data_task", type("T", (), {"delay": staticmethod(lambda **kw: sent.update(kw) or type("R", (), {"id": "t"})())}))
    base = {"bucket": "b", "input_key": "in", "output_key": "out", "operations": []}
    route.submit_transform_data_task(models.TransformDataRequest(**base))
    assert "copy" not in sent
    route.submit_transform_data_task(models.TransformDataRequest(**base, copy=COPY))
    assert sent["copy"] == COPY
    for bad in ({**COPY, "order_by": [f"c{i}" for i in range(9)]}, {**COPY, "bloom": [""]}, {**COPY, "minmax": ["x"] * 65},
                {**COPY, "group": "g" * 101}, {**COPY, "group": ""}):
        with pytest.raises(ValidationError):
            models.TransformDataRequest(**base, copy=bad)


# ── the engines that get the sort, and the layout the run recorded ───────────
def test_the_wide_table_and_its_aggregates_are_not_sorted_for_bigquery(storage):
    w = F.World(storage, model_json=modelled(agg("A", "Regione")))
    from app.semantic import compile as semcompile
    from app.semantic import model as semmodel2

    model = semmodel2.parse(w.model)
    schemas = service_schemas(w)
    for engine, sorted_ in (("duckdb", True), ("chdb", True), ("clickhouse", True), ("bigquery", False)):
        plan = semcompile.compile_flatten(model, schemas, service.sources_of(w.tables), engine=engine)
        assert plan.layout["order_by"] == ["Data ordine"]  # the layout is there whatever the engine
        assert any(op["type"] == "sort" for op in plan.operations) is sorted_, engine
        agg_plan = semcompile.compile_aggregate(model, schemas, service.sources_of(w.tables), "A", {"bucket": "b", "key": "k"}, engine=engine)
        assert any(op["type"] == "sort" for op in agg_plan.operations) is sorted_, engine


def service_schemas(w):
    return service.resolve_schemas(w.tables, w.engine)


from app.semantic import service  # noqa: E402


def test_a_question_uses_the_layout_the_run_recorded_as_it_is(storage):
    w = F.World(storage, model_json=modelled())
    written(w)
    spy = Spy(w.engine)
    recorded = {"order_by": ["Regione ", "Data ordine"], "minmax": ["Data ordine.year"], "bloom": ["Cliente"]}
    flat = {**w.flat, "layout": recorded}
    service.query_payload(w.payload({"measures": ["Righe"], "attributes": ["Cliente"]}, flat=flat), lambda name: spy)
    assert spy.calls[-1]["sort_keys"] == ["Regione", "Data ordine"]  # stripped, not worked out again
    assert spy.calls[-1]["indexes"] == {"minmax": ["Data ordine.year"], "bloom": ["Cliente"]}
    # a record that does not read is not trusted: the layout is worked out as for a run from before it was recorded
    flat = {**w.flat, "layout": {"order_by": "Regione"}}
    service.query_payload(w.payload({"measures": ["Righe"], "attributes": ["Cliente"]}, flat=flat), lambda name: spy)
    assert spy.calls[-1]["sort_keys"] == ["Data ordine"]


def test_a_contract_that_refuses_the_output_keeps_the_task_from_pinning_the_copy(storage, monkeypatch):
    import app.tasks.jobs as jobs
    import app.contracts.service as contracts
    from tests.test_semantic_aggregates import _Writer

    class Pinning(_Writer):
        pinned = 0

        def pin_copy(self, destination, copy):
            Pinning.pinned += 1

    monkeypatch.setattr(jobs, "get_storage_service", lambda: storage)
    monkeypatch.setattr(jobs, "get_engine", lambda name=None: Pinning(storage))
    monkeypatch.setattr(contracts, "check_before_publish", lambda *a, **k: {"outcome": "failed"})
    jobs.transform_data_task("b", "in", [], "datasets/new/main.parquet", copy=COPY, contract={"rules": []})
    assert Pinning.pinned == 0
    monkeypatch.setattr(contracts, "check_before_publish", lambda *a, **k: {"outcome": "passed"})
    jobs.transform_data_task("b", "in", [], "datasets/new/main.parquet", copy=COPY, contract={"rules": []})
    assert Pinning.pinned == 1
