"""`sort_by` on an attribute against a hand-made oracle (docs/specs/semantic-measures-context.md, «Format: sort_by»).

The facts are the eight rows of the spec's table (those of test_semantic_context_oracle.py):

    #  date        region amount        month  Nord  Sud
    1  2024-02-29  Nord   30            1      220   40   (2025-01-10 100, 2026-01-20 120 | 2025-01-05 40)
    2  2025-01-10  Nord   100           2      160   60   (2024-02-29 30, 2025-02-15 50, 2026-02-10 80 | 2026-02-25 60)
    3  2025-02-15  Nord   50            3      0     100  (2026-03-02)
    4  2025-01-05  Sud    40
    5  2026-01-20  Nord   120           the month's name is NOT in the order of its number (Febbraio < Gennaio < Marzo)
    6  2026-02-10  Nord   80            and «Nome mese» is ordered by «Data.month»: Gennaio 260, Febbraio 220, Marzo 100
    7  2026-02-25  Sud    60
    8  2026-03-02  Sud    100

«Gruppo» is a name with two keys: Zeta is months 1 and 3 (its smallest key is 1, 360), Alfa is month 2 (220).
Every expected value is a literal worked out by hand. DuckDB, chDB and (CLICKHOUSE_TEST_HOST) a ClickHouse server.
"""
from __future__ import annotations

import pytest
import sqlglot

from app.semantic import check as semcheck
from app.semantic import model as semmodel
import datetime as dt

import polars as pl

from app.semantic.model import Schema
from tests import semantic_fixtures as F
from tests.test_semantic_aggregates import both, written
from tests.test_semantic_context_oracle import ENGINES, SALES, SCHEMA, Y, M

Q = "Data.quarter"
Y26 = [{"attribute": Y, "op": "=", "value": 2026}]

MONTH = ('IF(MONTH([sales.date]) = 1, "Gennaio", IF(MONTH([sales.date]) = 2, "Febbraio", "Marzo"))')
ATTRIBUTES = [
    {"name": "Regione", "table": "sales", "column": "region"},
    {"name": "Data", "table": "sales", "column": "date", "dates": True},
    {"name": "Nome mese", "table": "sales", "expression": MONTH, "sort_by": M},
    {"name": "Gruppo", "table": "sales", "expression": 'IF(MONTH([sales.date]) = 2, "Alfa", "Zeta")', "sort_by": M},
    {"name": "Nome mese libero", "table": "sales", "expression": MONTH},
]
MEASURES = [{"name": "Ricavi", "expression": "SUM([sales.amount])"}, {"name": "Righe", "expression": "COUNT()"},
            {"name": "Cumulato", "expression": "RUNNING([Ricavi])"}, {"name": "Anno a oggi", "expression": "YTD([Ricavi])"},
            {"name": "Anno prima a oggi", "expression": "PREVIOUSYEAR(YTD([Ricavi]))"}, {"name": "Anno prima", "expression": "PREVIOUSYEAR([Ricavi])"},
            {"name": "Totale", "expression": "TOTAL([Ricavi])"}, {"name": "Quota", "expression": "PERCENT([Ricavi])"},
            {"name": "Senza filtri", "expression": "UNFILTERED([Ricavi])"}, {"name": "Precedente", "expression": "PREVIOUS([Ricavi])"}]
MONTHS = ["Gennaio", "Febbraio", "Marzo"]


def model(**changes) -> dict:
    return F.model(**{"tables": [], "hierarchies": [], "attributes": ATTRIBUTES, "measures": MEASURES, **changes})


def world(storage, engine="duckdb", **changes) -> F.World:
    return F.World(storage, engine=engine, model_json=model(**changes), sales=SALES)


def column(rows: list[dict], name: str) -> list:
    return [r[name] for r in rows]


# ── the oracle ───────────────────────────────────────────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_the_names_of_the_months_come_in_the_order_of_their_numbers(storage, engine):
    answer = world(storage, engine).query({"measures": ["Ricavi"], "attributes": ["Nome mese"]})
    assert column(answer["rows"], "Nome mese") == MONTHS
    assert column(answer["rows"], "Ricavi") == [260.0, 220.0, 100.0]
    # the key is held for the order and dropped: the answer has the columns that were asked
    assert [c["name"] for c in answer["columns"]] == ["Nome mese", "Ricavi"]
    assert all(set(r) == {"Nome mese", "Ricavi"} for r in answer["rows"])


@pytest.mark.parametrize("engine", ENGINES)
def test_an_attribute_without_sort_by_keeps_its_own_order(storage, engine):
    rows = world(storage, engine).rows({"measures": ["Ricavi"], "attributes": ["Nome mese libero"]})
    assert column(rows, "Nome mese libero") == ["Febbraio", "Gennaio", "Marzo"]


@pytest.mark.parametrize("engine", ENGINES)
def test_a_name_with_two_keys_is_one_group_ordered_by_its_smallest(storage, engine):
    rows = world(storage, engine).rows({"measures": ["Ricavi", "Righe"], "attributes": ["Gruppo"]})
    # Zeta is months 1 and 3: one row (the key is not in the grouping), before Alfa (month 2) though «Alfa» < «Zeta»
    assert column(rows, "Gruppo") == ["Zeta", "Alfa"]
    assert column(rows, "Ricavi") == [360.0, 220.0] and column(rows, "Righe") == [4, 4]


@pytest.mark.parametrize("engine", ENGINES)
def test_the_sort_of_the_question_by_the_attribute_uses_the_key_in_either_direction(storage, engine):
    w = world(storage, engine)
    q = {"measures": ["Ricavi"], "attributes": ["Nome mese"]}
    assert column(w.rows({**q, "sort": [{"by": "Nome mese", "direction": "desc"}]}), "Nome mese") == MONTHS[::-1]
    assert column(w.rows({**q, "sort": [{"by": "Nome mese", "direction": "asc"}]}), "Nome mese") == MONTHS
    # by a measure it is the measure that orders (the key is only the tie-break after the sort)
    assert column(w.rows({**q, "sort": [{"by": "Ricavi", "direction": "asc"}]}), "Nome mese") == ["Marzo", "Febbraio", "Gennaio"]


@pytest.mark.parametrize("engine", ENGINES)
def test_a_limit_cuts_the_end_of_the_order_of_the_keys(storage, engine):
    w = world(storage, engine)
    rows = w.rows({"measures": ["Ricavi"], "attributes": ["Nome mese"], "limit": 2})
    assert column(rows, "Nome mese") == ["Gennaio", "Febbraio"]
    rows = w.rows({"measures": ["Ricavi"], "attributes": ["Nome mese"], "limit": 1, "sort": [{"by": "Nome mese", "direction": "desc"}]})
    assert column(rows, "Nome mese") == ["Marzo"]


@pytest.mark.parametrize("engine", ENGINES)
def test_a_running_value_runs_in_the_order_of_the_keys(storage, engine):
    w = world(storage, engine)
    rows = w.rows({"measures": ["Ricavi", "Cumulato"], "attributes": ["Nome mese"]})
    # Gennaio 260, Febbraio 220, Marzo 100 (the alphabetical order would give 220, 480, 580 for the running sum of another order)
    assert column(rows, "Cumulato") == [260.0, 480.0, 580.0]
    rows = w.rows({"measures": ["Ricavi", "Cumulato"], "attributes": ["Nome mese"], "sort": [{"by": "Nome mese", "direction": "desc"}]})
    assert column(rows, "Nome mese") == MONTHS[::-1] and column(rows, "Cumulato") == [100.0, 320.0, 580.0]


@pytest.mark.parametrize("engine", ENGINES)
def test_a_drill_keeps_the_order_of_the_keys(storage, engine):
    """The drill of the designer is a question with a filter on the cell: the same order, the rows of the region only."""
    rows = world(storage, engine).rows({"measures": ["Ricavi"], "attributes": ["Nome mese"],
                                        "filters": [{"attribute": "Regione", "op": "=", "value": "Nord"}]})
    assert column(rows, "Nome mese") == ["Gennaio", "Febbraio"] and column(rows, "Ricavi") == [220.0, 160.0]


@pytest.mark.parametrize("engine", ENGINES)
def test_with_another_attribute_the_key_orders_its_own_attribute_only(storage, engine):
    rows = world(storage, engine).rows({"measures": ["Ricavi"], "attributes": ["Regione", "Nome mese"]})
    assert [(r["Regione"], r["Nome mese"]) for r in rows] == [("Nord", "Gennaio"), ("Nord", "Febbraio"), ("Sud", "Gennaio"),
                                                              ("Sud", "Febbraio"), ("Sud", "Marzo")]
    assert column(rows, "Ricavi") == [220.0, 160.0, 40.0, 60.0, 100.0]


@pytest.mark.parametrize("engine", ENGINES)
def test_when_the_key_is_asked_too_it_is_the_group_value_itself(storage, engine):
    rows = world(storage, engine).rows({"measures": ["Ricavi"], "attributes": ["Nome mese", M]})
    assert [(r["Nome mese"], r[M]) for r in rows] == [("Gennaio", 1), ("Febbraio", 2), ("Marzo", 3)]


# ── pivot ────────────────────────────────────────────────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_a_pivot_orders_its_rows_by_the_key_and_keeps_its_columns_in_the_order_of_their_values(storage, engine):
    w = world(storage, engine)
    answer = w.query({"measures": ["Ricavi"], "attributes": ["Nome mese"], "columns": ["Regione"]})
    assert column(answer["rows"], "Nome mese") == MONTHS
    assert [c["name"] for c in answer["columns"]] == ["Nome mese", "Nord", "Sud"]
    assert [(r["Nord"], r["Sud"]) for r in answer["rows"]] == [(220.0, 40.0), (160.0, 60.0), (None, 100.0)]
    # the months as columns: in the order of their values, not of their numbers (the pivot's own standard)
    answer = w.query({"measures": ["Ricavi"], "attributes": ["Regione"], "columns": ["Nome mese"]})
    assert [c["name"] for c in answer["columns"]] == ["Regione", "Febbraio", "Gennaio", "Marzo"]
    assert [r["Regione"] for r in answer["rows"]] == ["Nord", "Sud"]


# ── the aggregates and the wide table ────────────────────────────────────────
def aggregated(storage, *grain: str, engine="duckdb") -> tuple[F.World, list[dict]]:
    w = world(storage, engine, aggregates=[{"name": "a", "grain": list(grain)}])
    return w, written(w)


@pytest.mark.parametrize("engine", ENGINES)
def test_an_aggregate_with_the_key_in_its_grain_answers_as_the_tables_do(storage, engine):
    w, offered = aggregated(storage, "Nome mese", M, engine=engine)
    answer = both(w, offered, {"measures": ["Ricavi", "Righe", "Cumulato"], "attributes": ["Nome mese"]}, "a")
    assert column(answer["rows"], "Nome mese") == MONTHS and column(answer["rows"], "Cumulato") == [260.0, 480.0, 580.0]


@pytest.mark.parametrize("engine", ENGINES)
def test_an_aggregate_without_the_key_in_its_grain_does_not_answer_and_the_tables_do(storage, engine):
    w, offered = aggregated(storage, "Nome mese", engine=engine)
    answer = both(w, offered, {"measures": ["Ricavi"], "attributes": ["Nome mese"]}, None)
    assert column(answer["rows"], "Nome mese") == MONTHS
    # an attribute that has no sort_by is answered from the same aggregate
    both(w, offered, {"measures": ["Ricavi"], "attributes": ["Nome mese libero"]}, None)


@pytest.mark.parametrize("engine", ENGINES)
def test_a_name_with_two_keys_in_an_aggregate_and_the_wide_table(storage, engine):
    w, offered = aggregated(storage, "Gruppo", M, engine=engine)
    answer = both(w, offered, {"measures": ["Ricavi"], "attributes": ["Gruppo"]}, "a")
    assert column(answer["rows"], "Gruppo") == ["Zeta", "Alfa"] and column(answer["rows"], "Ricavi") == [360.0, 220.0]
    wide = w.query({"measures": ["Ricavi"], "attributes": ["Gruppo"]}, flat=w.flat)
    assert column(wide["rows"], "Gruppo") == ["Zeta", "Alfa"]


# ── the check ────────────────────────────────────────────────────────────────
def problems(*attributes: dict, tables=None, extra=None) -> dict[str, str]:
    m = model(attributes=[*ATTRIBUTES[:2], *attributes])
    if tables:
        m["tables"] = tables
    schemas = {**SCHEMA, **(extra or {})}
    return {p.path: p.message for p in semcheck.check_model(semmodel.parse(m), schemas) if p.path.endswith(".sort_by")}


def test_a_model_with_good_sort_by_has_no_problem():
    assert problems(ATTRIBUTES[2], ATTRIBUTES[3], {"name": "Per cliente", "table": "sales", "column": "customer", "sort_by": "Regione"},
                    {"name": "Mese data", "table": "sales", "column": "region", "sort_by": "Data"}) == {}


def test_the_check_refuses_a_sort_by_that_is_not_an_attribute_of_the_same_table():
    found = problems({"name": "A", "table": "sales", "column": "region", "sort_by": "Nope"},
                     {"name": "B", "table": "sales", "column": "region", "sort_by": "Regione.month"},
                     {"name": "C", "table": "sales", "column": "region", "sort_by": "Data.hour"},
                     {"name": "D", "table": "other", "column": "x", "sort_by": "Regione"},
                     tables=[{"alias": "other", "datasource_id": 2, "join": {"from": "sales", "on": [["id", "id"]]}}],
                     extra={"other": Schema({"id": "Int64", "x": "String"})})
    assert set(found) == {"attributes[2].sort_by", "attributes[3].sort_by", "attributes[4].sort_by", "attributes[5].sort_by"}
    assert "Nope" in found["attributes[2].sort_by"] and "table" in found["attributes[5].sort_by"]


def test_the_check_refuses_an_attribute_ordered_by_itself_or_by_a_level_of_itself():
    found = problems({"name": "A", "table": "sales", "column": "region", "sort_by": "A"},
                     {"name": "B", "table": "sales", "column": "date", "dates": True, "sort_by": "B.month"})
    assert "itself" in found["attributes[2].sort_by"] and "itself" in found["attributes[3].sort_by"]


def test_the_check_refuses_a_chain_of_orders():
    found = problems({"name": "A", "table": "sales", "column": "region", "sort_by": "Regione"},
                     {"name": "B", "table": "sales", "column": "customer", "sort_by": "A"})
    assert list(found) == ["attributes[3].sort_by"] and "chain" in found["attributes[3].sort_by"] and "«A»" in found["attributes[3].sort_by"]
    # an attribute that is the target of two others is no chain
    assert problems({"name": "A", "table": "sales", "column": "region", "sort_by": "Regione"},
                    {"name": "B", "table": "sales", "column": "customer", "sort_by": "Regione"}) == {}


def test_a_removed_target_leaves_the_reference_and_the_check_refuses(storage):
    m = model(attributes=[a for a in ATTRIBUTES if a["name"] != "Data"])
    found = {p.path: p.message for p in semcheck.check_model(semmodel.parse(m), SCHEMA) if p.path.endswith(".sort_by")}
    assert set(found) == {"attributes[1].sort_by", "attributes[2].sort_by"} and "Data.month" in found["attributes[1].sort_by"]


def test_a_question_cannot_use_an_attribute_ordered_beyond_a_bridge(storage):
    from app.semantic.model import ModelError

    m = model(attributes=[ATTRIBUTES[1], {"name": "Etichetta", "table": "tag", "column": "label", "sort_by": "Posto"},
                          {"name": "Posto", "table": "tag", "column": "pos"}],
              tables=[{"alias": "tag", "datasource_id": 4, "join": {"from": "sales", "on": [["id", "sale"], ], "many": True}}])
    import polars as pl
    w = F.World(storage, model_json=m, sales=SALES, tag=pl.DataFrame({"sale": [1, 2], "label": ["x", "y"], "pos": [2, 1]}))
    with pytest.raises(ModelError, match="many-to-many"):
        w.query({"measures": ["Ricavi"], "attributes": ["Etichetta"]})
    found = semcheck.check_model(semmodel.parse(m), {**SCHEMA, "tag": Schema({"sale": "Int64", "label": "String", "pos": "Int64"})})
    assert [p.path for p in found if p.path.endswith(".sort_by")] == ["attributes[1].sort_by"]


# ── the key is the name's, not the cell's ────────────────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_a_name_with_two_keys_is_in_one_place_of_the_order_with_another_attribute_after_it(storage, engine):
    """2026: Zeta/Nord 120 (January), Alfa/Nord 80 (February), Alfa/Sud 60 (February), Zeta/Sud 100 (March). The smallest key of the
    CELL Zeta/Sud is March's 3, of the name Zeta January's 1: all of Zeta comes before Alfa, never Zeta, Alfa, Alfa, Zeta."""
    rows = world(storage, engine).rows({"measures": ["Ricavi"], "attributes": ["Gruppo", "Regione"], "filters": Y26})
    assert [(r["Gruppo"], r["Regione"], r["Ricavi"]) for r in rows] == [("Zeta", "Nord", 120.0), ("Zeta", "Sud", 100.0),
                                                                           ("Alfa", "Nord", 80.0), ("Alfa", "Sud", 60.0)]


@pytest.mark.parametrize("engine", ENGINES)
def test_a_pivot_cut_by_its_limit_keeps_the_whole_first_group(storage, engine):
    answer = world(storage, engine).query({"measures": ["Ricavi"], "attributes": ["Gruppo"], "columns": ["Regione"], "filters": Y26, "limit": 1})
    assert [(r["Gruppo"], r["Nord"], r["Sud"]) for r in answer["rows"]] == [("Zeta", 120.0, 100.0)] and answer["truncated"] is True


@pytest.mark.parametrize("engine", ENGINES)
def test_a_running_value_in_a_pivots_column_runs_in_the_order_of_the_names_keys(storage, engine):
    answer = world(storage, engine).query({"measures": ["Cumulato"], "attributes": ["Gruppo"], "columns": ["Regione"], "filters": Y26})
    assert [(r["Gruppo"], r["Nord"], r["Sud"]) for r in answer["rows"]] == [("Zeta", 120.0, 100.0), ("Alfa", 200.0, 160.0)]


# ── a year to date goes along the keys ───────────────────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_a_year_to_date_accumulates_the_months_names_in_the_order_of_their_numbers(storage, engine):
    answer = world(storage, engine).query({"measures": ["Ricavi", "Anno a oggi"], "attributes": [Y, Q, "Nome mese"]})
    got = [(r[Y], r["Nome mese"], r["Ricavi"], r["Anno a oggi"]) for r in answer["rows"]]
    # the alphabetical order would give February before January: 2026 140, then 260 for January
    assert got == [(2024, "Febbraio", 30.0, 30.0), (2025, "Gennaio", 100.0 + 40.0, 140.0), (2025, "Febbraio", 50.0, 190.0),
                   (2026, "Gennaio", 120.0, 120.0), (2026, "Febbraio", 140.0, 260.0), (2026, "Marzo", 100.0, 360.0)]
    assert [w["code"] for w in answer["warnings"]] == ["ytd_period_is_the_level"]
    assert "Data.quarter" in answer["warnings"][0]["message"] and "Data.month" in answer["warnings"][0]["message"]


@pytest.mark.parametrize("engine", ENGINES)
def test_with_the_month_in_the_rows_there_is_no_period_warning(storage, engine):
    answer = world(storage, engine).query({"measures": ["Anno a oggi"], "attributes": [Y, M, "Nome mese"]})
    assert answer["warnings"] == []
    assert [r["Anno a oggi"] for r in answer["rows"] if r[Y] == 2026] == [120.0, 260.0, 360.0]


@pytest.mark.parametrize("engine", ENGINES)
def test_the_year_to_date_a_year_ago_gives_every_month_of_a_period_the_whole_period(storage, engine):
    answer = world(storage, engine).query({"measures": ["Anno prima a oggi"], "attributes": [Y, Q, "Nome mese"], "filters": Y26})
    assert [r["Anno prima a oggi"] for r in answer["rows"]] == [190.0, 190.0, 190.0]  # the first quarter of 2025: 140 + 50
    assert [w["code"] for w in answer["warnings"]] == ["ytd_period_is_the_level"]


# ── the other functions that look outside the cell ───────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_total_percent_unfiltered_and_previous_go_with_the_keys(storage, engine):
    rows = world(storage, engine).rows({"measures": ["Ricavi", "Totale", "Quota", "Senza filtri", "Precedente"], "attributes": ["Nome mese"],
                                        "filters": [{"attribute": Y, "op": "in", "values": [2025, 2026]}]})
    assert column(rows, "Nome mese") == MONTHS
    assert column(rows, "Ricavi") == [260.0, 190.0, 100.0] and column(rows, "Totale") == [550.0] * 3
    assert column(rows, "Quota") == pytest.approx([260 / 550, 190 / 550, 100 / 550]) and column(rows, "Senza filtri") == [260.0, 220.0, 100.0]  # the cell, filters off
    assert column(rows, "Precedente") == [None, 260.0, 190.0]


@pytest.mark.parametrize("engine", ENGINES)
def test_the_same_period_a_year_ago_goes_with_the_keys(storage, engine):
    rows = world(storage, engine).rows({"measures": ["Ricavi", "Anno prima"], "attributes": [Y, "Nome mese"]})
    assert [(r[Y], r["Nome mese"], r["Ricavi"], r["Anno prima"]) for r in rows] == [
        (2024, "Febbraio", 30.0, None), (2025, "Gennaio", 140.0, None), (2025, "Febbraio", 50.0, 30.0),
        (2026, "Gennaio", 120.0, 140.0), (2026, "Febbraio", 140.0, 50.0), (2026, "Marzo", 100.0, None)]


# ── NULL keys, and a semi-additive measure alone ─────────────────────────────
def regions(storage, engine="duckdb", **changes) -> F.World:
    """A: March, B: January, C: February, D: no date at all (its key is NULL)."""
    frame = pl.DataFrame({"id": [1, 2, 3, 4], "date": [dt.date(2026, 3, 1), dt.date(2026, 1, 1), dt.date(2026, 2, 1), None],
                          "region": ["A", "B", "C", "D"], "customer": ["c1"] * 4, "amount": [10.0, 20.0, 30.0, 40.0]})
    attrs = [{"name": "Regione", "table": "sales", "column": "region", "sort_by": M}, ATTRIBUTES[1]]
    measures = [*MEASURES, {"name": "Ultimo", "expression": "SUM([sales.amount])", "semi_additive": [{"attribute": "Data", "take": "last"}]}]
    return F.World(storage, engine=engine, model_json=model(attributes=attrs, measures=measures, **changes), sales=frame)


@pytest.mark.parametrize("engine", ENGINES)
def test_a_null_key_is_last_in_both_directions(storage, engine):
    w = regions(storage, engine)
    q = {"measures": ["Ricavi"], "attributes": ["Regione"]}
    assert column(w.rows(q), "Regione") == ["B", "C", "A", "D"]
    assert column(w.rows({**q, "sort": [{"by": "Regione", "direction": "desc"}]}), "Regione") == ["A", "C", "B", "D"]


@pytest.mark.parametrize("engine", ENGINES)
def test_a_semi_additive_measure_alone_reads_no_group_the_plain_question_does_not(storage, engine):
    """D has no date: the semi-additive measure, which takes the last by the date, has no row of it. The key must not bring D back."""
    w = regions(storage, engine)
    with_key = w.rows({"measures": ["Ultimo"], "attributes": ["Regione"]})
    plain = F.World(storage, engine=engine, model_json=model(attributes=[{**ATTRIBUTES[0]}, ATTRIBUTES[1]], measures=w.model["measures"]),
                    sales=w.frames["sales"]).rows({"measures": ["Ultimo"], "attributes": ["Regione"]})
    assert {r["Regione"]: r["Ultimo"] for r in with_key} == {r["Regione"]: r["Ultimo"] for r in plain}
    assert column(with_key, "Regione") == ["B", "C", "A"] and column(with_key, "Ultimo") == [20.0, 30.0, 10.0]


# ── the text and the chain ───────────────────────────────────────────────────
def test_the_bigquery_text_of_the_name_keys_parses_and_the_chain_says_it(storage):
    from app.engine.bigquery_ops import to_bigquery_expr

    w = world(storage)
    plan = w.compile({"measures": ["Ricavi"], "attributes": ["Gruppo", "Regione"]}, engine="bigquery")["plan"]
    texts = [c["expr"] for o in plan["operations"] if o["type"] == "compute" for c in o["params"]["columns"] if "OVER" in c["expr"]]
    assert len(texts) == 1 and "PARTITION BY" in texts[0]
    for t in texts:
        sqlglot.parse_one(f"SELECT {to_bigquery_expr(t)} FROM t", read="bigquery")
    answer = w.query({"measures": ["Ricavi"], "attributes": ["Gruppo"]}, explain=True)
    types = [o["type"] for o in answer["chain"]]
    assert types[-4:] == ["select", "sort", "select", "limit"]  # the select that keeps the key, the sort, the select that drops it
    assert [o for o in answer["chain"] if o["type"] == "sort"][0]["params"]["by"] == ["__tab_so0", "Gruppo"]
    group = [o for o in answer["chain"] if o["type"] == "group_by"][0]["params"]["aggregations"]
    assert {"column": "Data.month", "func": "min", "alias": "__tab_sk0"} in group
    assert all(set(r) == {"Gruppo", "Ricavi"} for r in answer["rows"])


def test_a_sort_by_longer_than_the_gateways_limit_is_a_problem_of_its_own():
    found = problems({"name": "A", "table": "sales", "column": "region", "sort_by": "x" * 301},
                     {"name": "B", "table": "sales", "column": "region", "sort_by": "Regione"})
    assert list(found) == ["attributes[2].sort_by"] and "300" in found["attributes[2].sort_by"]
