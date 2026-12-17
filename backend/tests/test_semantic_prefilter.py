"""What a live chain narrows before the joins (compile.py `_Build.prefilters`): a semi-join to a dimension a filter drops the NULLs of,
and a range on the facts' date for a filter on one of its levels. Both are implied by the filters that stay in the chain, so an
answer must be the very same with `compile.PREFILTER` on and off: the tests ask the same questions both ways, on DuckDB and chDB
(and the server with CLICKHOUSE_TEST_HOST), over the rows of tests/semantic_fixtures.py made harder (a key that repeats, a NULL
key, a NULL attribute, two roles of one table, a many-to-many bridge)."""
from __future__ import annotations

import datetime as dt
import importlib.util
import os

import polars as pl
import pytest

from app.semantic import compile as semcompile
from app.semantic.model import ModelError
from tests import semantic_fixtures as F

ENGINES = [
    "duckdb",
    pytest.param("chdb", marks=pytest.mark.skipif(importlib.util.find_spec("chdb") is None, reason="chdb assente")),
    pytest.param("clickhouse", marks=pytest.mark.skipif(not os.getenv("CLICKHOUSE_TEST_HOST"), reason="serve CLICKHOUSE_TEST_HOST")),
]

# the customers: c1 twice (a key that repeats, with another region), a NULL name, a NULL region code, a code with no region
CUSTOMER = pl.DataFrame({
    "id": ["c1", "c1", "c2", "c3", "c4", None],
    "name": ["Alice", "Alice B", "Bob", None, "Zoë", "Nobody"],
    "region_code": ["IT", "FR", "FR", "IT", None, "IT"],
    "age": [25, 26, 40, 33, 50, 20],
})
REGION = pl.DataFrame({"code": ["IT", "FR", "DE", "XX"], "name": ["Italia", "Francia", "Germania", None]})
SALES = F.SALES.with_columns(pl.Series("partner_id", ["c2", "c1", None, "c3", "c9", "c4", "c2", "c1"], dtype=pl.Utf8))
TAGS = pl.DataFrame({"sid": [1, 1, 2, 3, 3, 3, 8], "tag": ["x", "y", "x", None, "y", "z", "x"]})


def model(**changes) -> dict:
    m = F.model(tables=[
        {"alias": "customer", "datasource_id": 2, "join": {"from": "sales", "on": [["customer_id", "id"]]}},
        {"alias": "region", "datasource_id": 3, "join": {"from": "customer", "on": [["region_code", "code"]]}},
        {"alias": "partner", "datasource_id": 2, "join": {"from": "sales", "on": [["partner_id", "id"]]}},
        {"alias": "partner_region", "datasource_id": 3, "join": {"from": "partner", "on": [["region_code", "code"]]}},
        {"alias": "tags", "datasource_id": 6, "join": {"from": "sales", "on": [["id", "sid"]], "many": True}},
    ], attributes=[
        {"name": "Cliente", "table": "customer", "column": "name"},
        {"name": "Regione", "table": "region", "column": "name"},
        {"name": "Fascia", "table": "customer", "expression": 'IF([customer.age] < 30, "Giovani", "Adulti")'},
        {"name": "Socio", "table": "partner", "column": "name"},
        {"name": "Regione socio", "table": "partner_region", "column": "name"},
        {"name": "Tag", "table": "tags", "column": "tag"},
        {"name": "Data ordine", "table": "sales", "column": "order_date", "dates": True},
    ], hierarchies=[])
    m["measures"] += [
        {"name": "Totale", "expression": "TOTAL([Ricavi])"}, {"name": "Quota", "expression": "PERCENT([Ricavi])"},
        {"name": "Senza filtri", "expression": "UNFILTERED([Ricavi])"}, {"name": "Senza regione", "expression": 'UNFILTERED([Ricavi], "Regione")'},
        {"name": "Anno prima", "expression": "PREVIOUSYEAR([Ricavi])"}, {"name": "Cumulato", "expression": "RUNNING([Ricavi])"},
        {"name": "Da inizio anno", "expression": "YTD([Ricavi])"}, {"name": "Da inizio anno media", "expression": "YTD(AVG([sales.amount]))"},
        {"name": "Da inizio anno prima", "expression": "PREVIOUSYEAR(YTD([Ricavi]))"},
        {"name": "Da inizio anno prima media", "expression": "PREVIOUSYEAR(YTD(AVG([sales.amount])))"},
    ]
    m.update(changes)
    return m


def world(storage, engine: str = "duckdb", **changes) -> F.World:
    return F.World(storage, engine=engine, model_json=model(**changes), sales=SALES, customer=CUSTOMER, region=REGION,
                   partner=CUSTOMER, partner_region=REGION, tags=TAGS)


def rows_of(w: F.World, question: dict, on: bool, **extra):
    """The rows of the answer, in an order that is no part of it; a question the model refuses is refused the same with and without."""
    semcompile.PREFILTER = on
    try:
        return sorted(([(k, v) for k, v in sorted(r.items())] for r in w.rows(question, **extra)), key=repr)
    except ModelError as e:
        return f"refused: {e}"
    finally:
        semcompile.PREFILTER = True


def asked(engine: str, cases, step: int) -> list:
    """The cases a test asks of an engine: DuckDB every one; chDB and ClickHouse, where one question with several
    branches costs seconds (each step of the chain asks the server for its columns), a fixed one in `step`, chosen so
    that every kind of case is still among them. DuckDB still answers all of them, with and without the semi-joins."""
    cases = list(cases)
    return cases if engine == "duckdb" else cases[::step]


def same(w: F.World, question: dict, **extra) -> list:
    off, on = rows_of(w, question, False, **extra), rows_of(w, question, True, **extra)
    assert on == off, question
    return on


def ops_of(w: F.World, question: dict, engine: str = "chdb", **extra) -> list[dict]:
    """The chain of a question compiled for an engine: ClickHouse (chDB here) gets the semi-joins, DuckDB INNER joins."""
    return w.compile(question, engine=engine, **extra)["plan"]["operations"]


def semis(ops: list[dict]) -> list[dict]:
    return [o for o in ops if o["type"] == "join" and o["params"]["how"] == "semi"]


def where(ops: list[dict]) -> list[tuple]:
    return [(o["params"]["column"], o["params"]["operator"], o["params"].get("value")) for o in ops if o["type"] == "filter"]


# ── the plan: what is narrowed, and what is left alone ─────────────────────────
def test_a_filter_on_a_dimension_is_a_semi_join_on_clickhouse_only_and_the_filter_stays(storage):
    w = world(storage)
    q = {"measures": ["Ricavi"], "attributes": ["Cliente"], "filters": [{"attribute": "Regione", "op": "=", "value": "Italia"}]}
    ops = ops_of(w, q)
    [semi] = semis(ops)
    assert ops.index(semi) == 2  # right after the facts' select and rename, before every join
    assert semi["params"]["left_on"] == ["sales.customer_id"] and semi["params"]["right_on"] == ["customer.id"]
    # the snowflake: the customers, INNER to the regions that pass the filter
    inner = semi["params"]["right"]["operations"][-1]
    assert inner["params"]["how"] == "inner" and inner["params"]["right"]["operations"][-1]["params"]["value"] == "Italia"
    # the filter itself stays after the joins, which stay LEFT (ClickHouse answers a grouping by a constant over no rows with a row
    # when they are INNER)
    assert ("Regione", "eq", "Italia") in where(ops)
    assert [o["params"]["how"] for o in ops if o["type"] == "join" and o is not semi] == ["left", "left"]
    # DuckDB and BigQuery: the chain is what it was
    for engine in ("duckdb", "bigquery"):
        other = ops_of(w, q, engine=engine)
        assert other == semcompile_off(w, q, engine=engine), engine
    assert not semis(semcompile_off(w, q))


def semcompile_off(w: F.World, q: dict, **extra) -> list[dict]:
    semcompile.PREFILTER = False
    try:
        return ops_of(w, q, **extra)
    finally:
        semcompile.PREFILTER = True


def test_the_filters_that_let_a_null_through_and_those_beyond_a_bridge_are_not_moved(storage):
    w = world(storage)
    for f in ({"attribute": "Regione", "op": "is_null"},   # a fact row with no region passes
              {"attribute": "Fascia", "op": "=", "value": "Giovani"},   # an expression: IF(NULL, ..) is not NULL
              {"attribute": "Tag", "op": "=", "value": "x"},   # beyond a bridge: its own semi/inner join
              {"attribute": "Data ordine", "op": ">=", "value": "2025-01-01"}):   # the facts' own
        for engine in ("chdb", "duckdb"):
            q = {"measures": ["Ricavi"], "filters": [f]}
            assert ops_of(w, q, engine=engine) == semcompile_off(w, q, engine=engine), (f, engine)  # the very same chain


def test_a_filter_on_each_role_of_a_table_and_on_each_table_is_a_semi_join_of_its_own(storage):
    w = world(storage)
    ops = ops_of(w, {"measures": ["Ricavi"], "filters": [
        {"attribute": "Regione", "op": "in", "values": ["Italia", "Francia"]}, {"attribute": "Cliente", "op": "!=", "value": "Bob"},
        {"attribute": "Regione socio", "op": "=", "value": "Italia"}]})
    found = semis(ops)
    # Regione (the regions, through the customers), Cliente (the customers) and Regione socio (the other role: the partners)
    assert [s["params"]["right_on"] for s in found] == [["customer.id"], ["customer.id"], ["partner.id"]]
    assert [s["params"]["left_on"] for s in found] == [["sales.customer_id"], ["sales.customer_id"], ["sales.partner_id"]]


def test_a_row_rule_is_a_semi_join_too_and_the_chain_stays_closed(storage):
    m = model()
    m["row_rules"] = [{"attribute": "Regione", "permissions": {"datasource_id": 90, "who": "utente", "value": "regione"}}]
    w = world(storage, row_rules=m["row_rules"])
    perms = F.upload_all(storage, perm0=F.PERMISSIONS)
    extra = {"asker": {"login": "alice"}, "permissions": [{"source": {"bucket": s.bucket, "key": s.key}} for s in perms.values()]}
    q = {"measures": ["Ricavi"], "attributes": ["Cliente"]}
    ops = ops_of(w, q, **extra)
    assert len(semis(ops)) == 1 and ("Regione", "in", ["Francia", "Italia"]) in where(ops)
    same(w, q, **extra)
    # a person who is nowhere in the permissions still sees nothing
    nobody = {**extra, "asker": {"login": "ghost"}}
    assert w.rows(q, **nobody) == []


def test_the_branches_of_the_context_functions_have_the_filters_they_have(storage):
    w = world(storage)
    f = {"attribute": "Regione", "op": "=", "value": "Italia"}
    q = {"measures": ["Ricavi", "Senza regione"], "attributes": ["Cliente"], "filters": [f]}
    ops = ops_of(w, q)
    # the main chain and the branch of UNFILTERED: the first is narrowed, the second is not (it takes that filter off)
    assert len(semis(ops)) == 1
    branch = next(o for o in ops if o["type"] == "join" and o["params"]["how"] == "left" and "__tab_x0_" in str(o["params"]["left_on"] + o["params"]["right_on"]))
    assert not semis(branch["params"]["right"]["operations"])
    q2 = {"measures": ["Totale", "Quota"], "attributes": ["Cliente"], "filters": [f]}
    branches = [o for o in ops_of(w, q2) if o["type"] == "join" and o["params"]["how"] == "left"
                and "__tab_x0_" in str(o["params"]["right_on"])]
    assert branches and all(len(semis(b["params"]["right"]["operations"])) == 1 for b in branches)


# ── the same answers ─────────────────────────────────────────────────────────
FILTERS = [
    {"attribute": "Regione", "op": "=", "value": "Italia"}, {"attribute": "Regione", "op": "!=", "value": "Italia"},
    {"attribute": "Regione", "op": "in", "values": ["Italia", "Germania"]}, {"attribute": "Regione", "op": "not_in", "values": ["Francia"]},
    {"attribute": "Regione", "op": "is_null"}, {"attribute": "Regione", "op": "not_null"},
    {"attribute": "Cliente", "op": "=", "value": "Alice"}, {"attribute": "Cliente", "op": "!=", "value": "Alice"},
    {"attribute": "Cliente", "op": "is_null"}, {"attribute": "Fascia", "op": "=", "value": "Adulti"},
    {"attribute": "Regione socio", "op": "=", "value": "Francia"}, {"attribute": "Socio", "op": "not_null"},
    {"attribute": "Tag", "op": "=", "value": "x"}, {"attribute": "Tag", "op": "is_null"},
]
MEASURES = ["Ricavi", "Righe", "Clienti", "Totale", "Quota", "Senza filtri", "Senza regione", "Anno prima", "Cumulato"]
GRAINS = [["Regione"], ["Cliente", "Regione socio"], ["Tag", "Data ordine.year"]]


def test_a_filter_with_a_long_list_of_values_is_not_copied_into_a_semi_join(storage):
    # a row rule may hold thousands of values: in a semi-join they would be written twice, towards the server's max_query_size
    w = world(storage)
    many = ["Italia", *(f"region number {i:05d}" for i in range(400))]
    q = {"measures": ["Ricavi"], "attributes": ["Cliente"], "filters": [{"attribute": "Regione", "op": "in", "values": many},
                                                                        {"attribute": "Socio", "op": "=", "value": "Bob"}]}
    ops = ops_of(w, q)
    [semi] = semis(ops)  # the partner's short filter still narrows; the regions' long list only filters after the joins
    assert "region number 00001" not in str(semi) and ("Socio", "eq", "Bob") in where(semi["params"]["right"]["operations"])
    assert any(c == "Regione" and o == "in" for c, o, _ in where(ops))  # the filter itself stays
    assert semcompile.SEMI_MAX_VALUES_TEXT < len(str(many))


@pytest.mark.parametrize("engine", ENGINES)
def test_measures_only_over_a_filter_that_keeps_nothing_give_the_same_answer(storage, engine):
    # ClickHouse answers a grouping by a constant over no rows with one row when they come through an INNER join: the semi-join
    # must not do the same (Germania has no customer, and no region at all matches the last filter)
    w = world(storage, engine)
    for f in ({"attribute": "Regione", "op": "=", "value": "Germania"}, {"attribute": "Cliente", "op": "=", "value": "Nessuno"}):
        same(w, {"measures": ["Ricavi", "Righe", "Totale"], "filters": [f]})


@pytest.mark.parametrize("engine", ENGINES)
def test_every_filter_gives_the_same_rows_with_the_semi_join_and_without(storage, engine):
    w = world(storage, engine)
    for f, grain in asked(engine, ((f, g) for f in FILTERS for g in GRAINS), 3):
        measures = ["Ricavi", "Quota", "Senza filtri"] + (["Anno prima"] if any(g.startswith("Data") for g in grain) else [])
        same(w, {"measures": measures, "attributes": grain, "filters": [f]})


@pytest.mark.parametrize("engine", ENGINES)
def test_filters_together_the_roles_the_snowflake_the_nulls_and_the_context_functions(storage, engine):
    w = world(storage, engine)
    sets = ([FILTERS[0], FILTERS[10]], [FILTERS[2], FILTERS[6]], [FILTERS[4], FILTERS[5]], [FILTERS[7], FILTERS[12]],
            [FILTERS[1], FILTERS[3], FILTERS[11]], [FILTERS[0], {"attribute": "Data ordine.year", "op": "=", "value": 2025}])
    # every measure together is the heaviest question: chDB and ClickHouse ask it once, with the last set (a year filter too)
    for fs in sets if engine == "duckdb" else sets[-1:]:
        same(w, {"measures": MEASURES, "attributes": ["Cliente", "Data ordine.year"], "filters": fs})
    for fs, m in asked(engine, ((fs, m) for fs in sets for m in ("Totale", "Senza regione", "Cumulato")), 2):
        same(w, {"measures": [m, "Ricavi"], "attributes": ["Cliente", "Data ordine.year"], "filters": fs})


@pytest.mark.parametrize("engine", ENGINES)
def test_the_year_to_date_gives_the_same_rows_with_the_semi_join_and_without(storage, engine):
    """The year to date widens the date's filters to the year in its branch; the semi-joins and the range of dates it gets must agree."""
    w = world(storage, engine)
    d = "Data ordine"
    filters = [
        [{"attribute": f"{d}.year", "op": "=", "value": 2025}, {"attribute": f"{d}.month", "op": "=", "value": 3}],
        [{"attribute": f"{d}.year", "op": "=", "value": 2024}, {"attribute": f"{d}.quarter", "op": "=", "value": 1}],
        [{"attribute": d, "op": "between", "values": ["2024-02-01", "2024-03-31"]}],
        [{"attribute": f"{d}.day", "op": ">=", "value": "2025-01-05"}],
        [{"attribute": d, "op": "<", "value": "2024-03-01"}, {"attribute": "Regione", "op": "=", "value": "Italia"}],
        [{"attribute": "Regione", "op": "in", "values": ["Italia", "Francia"]}, {"attribute": f"{d}.month", "op": "in", "values": [2, 3]},
         {"attribute": f"{d}.year", "op": "=", "value": 2024}],
    ]
    grains = ([f"{d}.year", f"{d}.month"], [f"{d}.month"], [f"{d}.day"], ["Regione", f"{d}.year", f"{d}.month"])
    for grain, f in asked(engine, ((g, f) for g in grains for f in filters), 4):
        same(w, {"measures": ["Ricavi", "Da inizio anno", "Da inizio anno media", "Da inizio anno prima", "Da inizio anno prima media"],
                  "attributes": grain, "filters": f})


@pytest.mark.parametrize("engine", ENGINES)
def test_a_row_rule_gives_the_same_rows(storage, engine):
    m = model()
    m["row_rules"] = [{"attribute": "Regione", "permissions": {"datasource_id": 90, "who": "utente", "value": "regione"}}]
    w = world(storage, engine, row_rules=m["row_rules"])
    perms = F.upload_all(storage, perm0=F.PERMISSIONS)
    for who in ("alice", "eu", "boss", "carol"):
        extra = {"asker": {"login": who}, "permissions": [{"source": {"bucket": s.bucket, "key": s.key}} for s in perms.values()]}
        for q in ({"measures": ["Ricavi", "Quota", "Totale"], "attributes": ["Cliente"]},
                  {"measures": ["Ricavi", "Senza filtri"], "attributes": ["Regione"], "filters": [FILTERS[6]]},
                  {"measures": ["Ricavi"], "attributes": ["Data ordine.year"], "filters": [FILTERS[10]]}):
            same(w, q, **extra)


# ── the range of dates ───────────────────────────────────────────────────────
def test_the_filters_on_the_levels_of_a_date_of_the_facts_add_a_range_before_the_joins(storage):
    w = world(storage)
    d = "Data ordine"

    def narrowed(*fs):
        ops = ops_of(w, {"measures": ["Ricavi"], "attributes": ["Regione"], "filters": [{"attribute": a, "op": o, **v} for a, o, v in fs]})
        first_join = next(i for i, o in enumerate(ops) if o["type"] == "join")
        return [(c, o, v) for c, o, v in where(ops[:first_join]) if c == "sales.order_date"]

    assert narrowed((f"{d}.year", "=", {"value": 2025})) == [("sales.order_date", "ge", "2025-01-01"), ("sales.order_date", "lt", "2026-01-01")]
    assert narrowed((f"{d}.year", "in", {"values": [2024, 2025]})) == [("sales.order_date", "ge", "2024-01-01"), ("sales.order_date", "lt", "2026-01-01")]
    assert narrowed((f"{d}.year", "between", {"values": [2024, 2025]})) == [("sales.order_date", "ge", "2024-01-01"), ("sales.order_date", "lt", "2026-01-01")]
    assert narrowed((f"{d}.year", ">", {"value": 2024})) == [("sales.order_date", "ge", "2025-01-01")]
    assert narrowed((f"{d}.year", "<=", {"value": 2024})) == [("sales.order_date", "lt", "2025-01-01")]
    assert narrowed((f"{d}.year", "=", {"value": 2025}), (f"{d}.month", "=", {"value": 2})) == [
        ("sales.order_date", "ge", "2025-01-01"), ("sales.order_date", "lt", "2026-01-01"),
        ("sales.order_date", "ge", "2025-02-01"), ("sales.order_date", "lt", "2025-03-01")]
    assert narrowed((f"{d}.year", "=", {"value": 2025}), (f"{d}.quarter", "=", {"value": 4}))[2:] == [
        ("sales.order_date", "ge", "2025-10-01")]  # its end is the year's: not said twice
    assert narrowed((f"{d}.day", "=", {"value": "2024-02-29"})) == [("sales.order_date", "ge", "2024-02-29"), ("sales.order_date", "lt", "2024-03-01")]
    # no range: a month alone says nothing of the year; what lets a NULL through, or leaves a value out, is no range; a year the engines do not hold
    for fs in (((f"{d}.month", "=", {"value": 2}),), ((f"{d}.year", "!=", {"value": 2025}),), ((f"{d}.year", "not_in", {"values": [2025]}),),
               ((f"{d}.year", "is_null", {}),), ((f"{d}.year", "=", {"value": 1800}),), ((f"{d}.year", "=", {"value": 2025.5}),),
               ((f"{d}.week", "=", {"value": "2025-01-06"}),)):
        assert narrowed(*fs) == [], fs


@pytest.mark.parametrize("engine", ENGINES)
def test_the_range_gives_the_same_rows_dates_and_date_times_too(storage, engine):
    stamped = SALES.with_columns(pl.col("order_date").cast(pl.Datetime) + pl.duration(hours=23, minutes=59, seconds=59))
    for sales in (SALES, stamped):
        w = F.World(storage, engine=engine, model_json=model(), sales=sales, customer=CUSTOMER, region=REGION, partner=CUSTOMER,
                    partner_region=REGION, tags=TAGS)
        d = "Data ordine"
        sets = ([{"attribute": f"{d}.year", "op": "=", "value": 2025}], [{"attribute": f"{d}.year", "op": "in", "values": [2024, 2026]}],
                [{"attribute": f"{d}.year", "op": ">=", "value": 2025}, {"attribute": f"{d}.month", "op": "=", "value": 1}],
                [{"attribute": f"{d}.year", "op": "=", "value": 2024}, {"attribute": f"{d}.quarter", "op": "=", "value": 1}],
                [{"attribute": f"{d}.year", "op": "=", "value": 2024}, {"attribute": f"{d}.month", "op": "=", "value": 2}],
                [{"attribute": f"{d}.day", "op": "between", "values": ["2024-02-10", "2024-03-31"]}],
                [{"attribute": f"{d}.day", "op": "<", "value": "2025-01-01"}], [{"attribute": f"{d}.year", "op": "<=", "value": 2024}],
                [{"attribute": f"{d}.year", "op": "=", "value": 2025}, {"attribute": "Regione", "op": "=", "value": "Italia"}])
        for fs, grain in asked(engine, ((fs, g) for fs in sets for g in (["Regione"], ["Data ordine.year", "Data ordine.month"])), 3):
            ms = ["Ricavi", "Quota", "Senza filtri"] + (["Anno prima", "Cumulato"] if len(grain) == 2 else [])
            same(w, {"measures": ms, "attributes": grain, "filters": fs})


def test_previous_year_has_the_range_of_the_year_before_in_its_branch_and_unfiltered_has_none(storage):
    w = world(storage)
    q = {"measures": ["Ricavi", "Anno prima"], "attributes": ["Data ordine.year"], "filters": [{"attribute": "Data ordine.year", "op": "=", "value": 2025}]}
    ops = ops_of(w, q)
    main = [(c, o, v) for c, o, v in where(ops[:next(i for i, o in enumerate(ops) if o["type"] == "join")]) if c == "sales.order_date"]
    assert main == [("sales.order_date", "ge", "2025-01-01"), ("sales.order_date", "lt", "2026-01-01")]
    branch = next(o for o in ops if o["type"] == "join" and "__tab_x0_" in str(o["params"]["right_on"]))["params"]["right"]["operations"]
    assert [x for x in where(branch) if x[0] == "sales.order_date"] == [("sales.order_date", "ge", "2024-01-01"), ("sales.order_date", "lt", "2025-01-01")]
    q = {"measures": ["Senza filtri"], "attributes": ["Regione"], "filters": [{"attribute": "Data ordine.year", "op": "=", "value": 2025}]}
    branch = next(o for o in ops_of(w, q) if o["type"] == "join" and "__tab_x0_" in str(o["params"]["right_on"]))["params"]["right"]["operations"]
    assert not [x for x in where(branch) if x[0] == "sales.order_date"]  # UNFILTERED takes the filter off, and its range with it


def test_a_materialized_model_and_the_wide_table_are_not_narrowed(storage):
    w = world(storage)
    flat = semcompile.compile_flatten  # the wide table reads no filter at all: nothing to narrow
    assert flat is not None
    plan = w.compile(None, form="flatten")["plan"]
    assert not semis(plan["operations"]) and not [c for c, _, _ in where(plan["operations"]) if c == "sales.order_date"]


def test_the_ranges_of_dates():
    r = semcompile._range_of
    p = lambda op, value: {"operator": op, "value": value}  # noqa: E731
    assert r("year", p("eq", 2025)) == (dt.date(2025, 1, 1), dt.date(2026, 1, 1))
    assert r("year", p("eq", 2025.0)) == (dt.date(2025, 1, 1), dt.date(2026, 1, 1))
    assert r("year", p("between", [2020, 2022])) == (dt.date(2020, 1, 1), dt.date(2023, 1, 1))
    assert r("year", p("ge", 2299)) is None and r("year", p("lt", 1899)) is None  # out of what every engine holds
    assert r("year", p("ge", 2298)) == (dt.date(2298, 1, 1), None)
    assert r("year", p("eq", True)) is None and r("year", p("eq", "2025")) is None
    assert r("year", p("ne", 2025)) is None and r("month", p("eq", 2)) is None and r("week", p("eq", "2025-01-06")) is None
    assert r("day", p("gt", "2025-12-31")) == (dt.date(2026, 1, 1), None)
    assert r("day", p("eq", "2299-12-31")) is None and r("day", p("eq", "nope")) is None
    assert semcompile._year_part(2025, "month", p("eq", 12)) == (dt.date(2025, 12, 1), dt.date(2026, 1, 1))
    assert semcompile._year_part(2025, "quarter", p("eq", 4)) == (dt.date(2025, 10, 1), dt.date(2026, 1, 1))
    assert semcompile._year_part(2025, "month", p("eq", 13)) is None and semcompile._year_part(2025, "month", p("in", [1])) is None
