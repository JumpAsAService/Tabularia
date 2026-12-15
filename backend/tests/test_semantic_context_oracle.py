"""TOTAL, PERCENT and UNFILTERED against a hand-made oracle (docs/specs/semantic-measures-context.md, «Tests»).

The facts are the eight rows of the spec's table, small enough to check by eye; every expected value is written here as a
literal, worked out by hand (not computed by the test). The same questions are asked of DuckDB, chDB and, with
CLICKHOUSE_TEST_HOST, an external ClickHouse server; BigQuery is tested as text (its chain compiles and its texts parse).

    #  date        region customer amount
    1  2024-02-29  Nord   c1       30
    2  2025-01-10  Nord   c1      100
    3  2025-02-15  Nord   c2       50
    4  2025-01-05  Sud    c4       40
    5  2026-01-20  Nord   c1      120
    6  2026-02-10  Nord   c3       80
    7  2026-02-25  Sud    c4       60
    8  2026-03-02  Sud    c1      100

Nord 380 (customers c1 c2 c3: 3), Sud 200 (c4 c1: 2), everything 580 (4 distinct customers, not 3 + 2).
Years: 2024 Nord 30; 2025 Nord 150 Sud 40 (190); 2026 Nord 200 Sud 160 (360).
"""
from __future__ import annotations

import datetime as dt
import importlib.util
import math
import os

import polars as pl
import pytest
import sqlglot

from app.reports import expressions as rex
from app.semantic import check as semcheck
from app.semantic import model as semmodel
from app.semantic.model import ModelError, Schema
from tests import semantic_fixtures as F

ENGINES = [
    "duckdb",
    pytest.param("chdb", marks=pytest.mark.skipif(importlib.util.find_spec("chdb") is None, reason="chdb assente")),
    pytest.param("clickhouse", marks=pytest.mark.skipif(not os.getenv("CLICKHOUSE_TEST_HOST"), reason="serve CLICKHOUSE_TEST_HOST")),
]
N = None
D = dt.date
SALES = pl.DataFrame({
    "id": [1, 2, 3, 4, 5, 6, 7, 8],
    "date": [D(2024, 2, 29), D(2025, 1, 10), D(2025, 2, 15), D(2025, 1, 5), D(2026, 1, 20), D(2026, 2, 10), D(2026, 2, 25), D(2026, 3, 2)],
    "region": ["Nord", "Nord", "Nord", "Sud", "Nord", "Nord", "Sud", "Sud"],
    "customer": ["c1", "c1", "c2", "c4", "c1", "c3", "c4", "c1"],
    "amount": [30.0, 100.0, 50.0, 40.0, 120.0, 80.0, 60.0, 100.0],
})
Y, M = "Data.year", "Data.month"
MEASURES = {
    "Ricavi": "SUM([sales.amount])", "Clienti": "COUNTDISTINCT([sales.customer])",
    "Totale": "TOTAL([Ricavi])", "Totale clienti": "TOTAL([Clienti])",
    "Quota": "PERCENT([Ricavi])", "Quota clienti": "PERCENT([Clienti])", "Quota storia": 'PERCENT([Ricavi], "Regione")',
    "Totale anno": 'TOTAL([Ricavi], "Data.year")', "Totale regione": 'TOTAL([Ricavi], "Regione")',
    "Senza filtri": "UNFILTERED([Ricavi])", "Senza filtri regione": 'UNFILTERED([Ricavi], "Regione")',
    "Senza filtro anno": 'UNFILTERED([Ricavi], "Data.year")', "Senza filtro data": 'UNFILTERED([Ricavi], "Data")',
    "Media": "AVG([sales.amount])", "Totale media": "TOTAL([Media])", "Minimo": "MIN([sales.amount])", "Totale minimo": "TOTAL([Minimo])",
    "Importi grandi": "SUMIF([sales.amount] > 50, [sales.amount])", "Totale grandi": "TOTAL([Importi grandi])",
    "Righe": "COUNT()", "Totale righe": "TOTAL([Righe])",
    "Per cliente": "[Ricavi] / [Clienti]", "Totale per cliente": "TOTAL([Per cliente])",
    "Peso": "[Ricavi] / TOTAL([Ricavi])",  # a measure that mixes the cell's value and a total
}


def model(**changes) -> dict:
    base = {"tables": [], "hierarchies": [], "measures": [{"name": k, "expression": v} for k, v in MEASURES.items()], "attributes": [
        {"name": "Regione", "table": "sales", "column": "region"}, {"name": "Cliente", "table": "sales", "column": "customer"},
        {"name": "Data", "table": "sales", "column": "date", "dates": True}]}
    return F.model(**{**base, **changes})


def world(storage, engine="duckdb", sales=SALES, **changes) -> F.World:
    return F.World(storage, engine=engine, model_json=model(**changes), sales=sales)


def close(a, b) -> bool:
    if a is None or b is None:
        return a is None and b is None
    return math.isclose(a, b, rel_tol=1e-9, abs_tol=1e-9)


def cells(rows: list[dict], keys: list[str], measure: str) -> dict:
    return {tuple(r[k] for k in keys): r[measure] for r in rows}


def check(rows: list[dict], keys: list[str], measure: str, want: dict) -> None:
    got = cells(rows, keys, measure)
    assert got.keys() == want.keys(), (measure, got)
    assert all(close(got[k], want[k]) for k in want), (measure, got, want)


# ── the oracle ───────────────────────────────────────────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_rows_by_region_the_whole_and_the_share(storage, engine):
    rows = world(storage, engine).rows({"measures": ["Ricavi", "Clienti", "Totale", "Totale clienti", "Quota", "Quota clienti", "Peso"],
                                        "attributes": ["Regione"]})
    check(rows, ["Regione"], "Ricavi", {("Nord",): 380.0, ("Sud",): 200.0})
    check(rows, ["Regione"], "Clienti", {("Nord",): 3, ("Sud",): 2})
    check(rows, ["Regione"], "Totale", {("Nord",): 580.0, ("Sud",): 580.0})
    # the distinct customers of ALL the rows: c1, c2, c3, c4 are 4, and not 3 + 2
    check(rows, ["Regione"], "Totale clienti", {("Nord",): 4, ("Sud",): 4})
    check(rows, ["Regione"], "Quota", {("Nord",): 380 / 580, ("Sud",): 200 / 580})
    assert cells(rows, ["Regione"], "Quota")[("Nord",)] == pytest.approx(0.6551724137931034)
    check(rows, ["Regione"], "Quota clienti", {("Nord",): 0.75, ("Sud",): 0.5})
    check(rows, ["Regione"], "Peso", {("Nord",): 380 / 580, ("Sud",): 200 / 580})


@pytest.mark.parametrize("engine", ENGINES)
def test_rows_by_year_and_region_the_share_of_the_year_and_of_the_regions_history(storage, engine):
    rows = world(storage, engine).rows({"measures": ["Ricavi", "Quota", "Quota storia", "Totale anno", "Totale regione"], "attributes": [Y, "Regione"]})
    k = [Y, "Regione"]
    check(rows, k, "Quota", {(2024, "Nord"): 1.0, (2025, "Nord"): 150 / 190, (2025, "Sud"): 40 / 190,
                             (2026, "Nord"): 200 / 360, (2026, "Sud"): 160 / 360})
    check(rows, k, "Quota storia", {(2024, "Nord"): 30 / 380, (2025, "Nord"): 150 / 380, (2026, "Nord"): 200 / 380,
                                    (2025, "Sud"): 40 / 200, (2026, "Sud"): 160 / 200})
    check(rows, k, "Totale anno", {(2024, "Nord"): 30.0, (2025, "Nord"): 190.0, (2025, "Sud"): 190.0, (2026, "Nord"): 360.0, (2026, "Sud"): 360.0})
    check(rows, k, "Totale regione", {(2024, "Nord"): 380.0, (2025, "Nord"): 380.0, (2026, "Nord"): 380.0, (2025, "Sud"): 200.0, (2026, "Sud"): 200.0})


@pytest.mark.parametrize("engine", ENGINES)
def test_unfiltered_takes_the_questions_filters_off(storage, engine):
    w = world(storage, engine)
    rows = w.rows({"measures": ["Ricavi", "Senza filtri", "Senza filtri regione", "Senza filtro anno", "Senza filtro data", "Totale"],
                   "attributes": ["Regione"], "filters": [{"attribute": Y, "op": "=", "value": 2026}]})
    check(rows, ["Regione"], "Ricavi", {("Nord",): 200.0, ("Sud",): 160.0})
    check(rows, ["Regione"], "Senza filtri", {("Nord",): 380.0, ("Sud",): 200.0})
    check(rows, ["Regione"], "Senza filtri regione", {("Nord",): 200.0, ("Sud",): 160.0})  # no filter on Regione to take off
    check(rows, ["Regione"], "Senza filtro anno", {("Nord",): 380.0, ("Sud",): 200.0})  # the filter is on this level
    check(rows, ["Regione"], "Senza filtro data", {("Nord",): 380.0, ("Sud",): 200.0})  # a date attribute's name: its levels too
    # TOTAL respects the filters: the whole of the filtered answer
    check(rows, ["Regione"], "Totale", {("Nord",): 360.0, ("Sud",): 360.0})


@pytest.mark.parametrize("engine", ENGINES)
def test_a_filter_on_an_attribute_of_the_grain_stays_in_the_branch(storage, engine):
    rows = world(storage, engine).rows({"measures": ["Ricavi", "Senza filtri"], "attributes": ["Regione"],
                                        "filters": [{"attribute": "Regione", "op": "=", "value": "Nord"}]})
    assert rows == [{"Regione": "Nord", "Ricavi": 380.0, "Senza filtri": 380.0}]


@pytest.mark.parametrize("engine", ENGINES)
def test_every_kind_of_measure_has_the_right_total(storage, engine):
    rows = world(storage, engine).rows({"measures": ["Totale media", "Totale minimo", "Totale grandi", "Totale righe", "Totale per cliente"],
                                        "attributes": ["Regione"]})
    for r in rows:  # the same value on every row: the whole of the data
        assert close(r["Totale media"], 580 / 8) and close(r["Totale minimo"], 30.0) and close(r["Totale grandi"], 100 + 120 + 80 + 60 + 100.0)
        assert r["Totale righe"] == 8 and close(r["Totale per cliente"], 580 / 4)


@pytest.mark.parametrize("engine", ENGINES)
def test_no_attribute_at_all_is_one_row_and_the_share_is_one(storage, engine):
    [row] = world(storage, engine).rows({"measures": ["Ricavi", "Totale", "Quota", "Senza filtri"]})
    assert row == {"Ricavi": 580.0, "Totale": 580.0, "Quota": 1.0, "Senza filtri": 580.0}


@pytest.mark.parametrize("engine", ENGINES)
def test_a_context_equal_to_the_cells_is_no_branch_and_gives_the_cells_value(storage, engine):
    w = world(storage, engine, measures=[{"name": "Ricavi", "expression": "SUM([sales.amount])"},
                                         {"name": "Stesso", "expression": 'TOTAL([Ricavi], "Regione", "Data.year")'}])
    q = {"measures": ["Ricavi", "Stesso"], "attributes": ["Regione", Y]}
    plan = w.compile(q)["plan"]
    assert [o["type"] for o in plan["operations"] if o["type"] == "join"] == []
    assert all(r["Ricavi"] == r["Stesso"] for r in w.rows(q))


# ── NULL keys, zero and empty denominators ──────────────────────────────────
NULLS = pl.DataFrame({
    "id": [1, 2, 3, 4, 5], "date": [D(2025, 1, 1), D(2025, 2, 1), N, D(2025, 3, 1), N],
    "region": ["Nord", N, "Nord", N, "Sud"], "customer": ["c1", "c2", "c3", "c4", "c5"], "amount": [10.0, 20.0, 40.0, -20.0, 0.0],
})


@pytest.mark.parametrize("engine", ENGINES)
def test_a_null_group_gets_its_own_total(storage, engine):
    """A SQL join never matches NULLs; the keys have a flag and a constant, so the NULL region finds the NULL region's own total."""
    rows = world(storage, engine, sales=NULLS).rows({"measures": ["Ricavi", "Totale regione", "Quota storia", "Totale"], "attributes": ["Regione", Y]})
    k = ["Regione", Y]
    check(rows, k, "Ricavi", {("Nord", 2025): 10.0, ("Nord", N): 40.0, (N, 2025): 0.0, ("Sud", N): 0.0})
    check(rows, k, "Totale regione", {("Nord", 2025): 50.0, ("Nord", N): 50.0, (N, 2025): 0.0, ("Sud", N): 0.0})
    check(rows, k, "Totale", {("Nord", 2025): 50.0, ("Nord", N): 50.0, (N, 2025): 50.0, ("Sud", N): 50.0})
    # the NULL region's total is 20 - 20 = 0: a zero denominator is NULL (as in the whole language), not an error or an infinity
    got = cells(rows, k, "Quota storia")
    assert got[("Nord", 2025)] == pytest.approx(0.2) and got[("Nord", N)] == pytest.approx(0.8)
    assert got[(N, 2025)] is None and got[("Sud", N)] is None


EMPTY = pl.DataFrame({"id": [1, 2, 3], "date": [D(2025, 1, 1)] * 3, "region": ["A", "B", "A"], "customer": ["c1", "c2", "c3"],
                      "amount": pl.Series([N, 5.0, N], dtype=pl.Float64)})


@pytest.mark.parametrize("engine", ENGINES)
def test_a_total_that_is_null_gives_a_null_share_and_a_null_total(storage, engine):
    """A has rows and no amount: its cell is NULL and so is the total of a question that only lets A through; with B in the
    answer the denominator is B's 5 and A's share is NULL (NULL over 5), B's is 1."""
    w = world(storage, engine, sales=EMPTY)
    rows = w.rows({"measures": ["Ricavi", "Totale", "Quota"], "attributes": ["Regione"]})
    check(rows, ["Regione"], "Ricavi", {("A",): N, ("B",): 5.0})
    check(rows, ["Regione"], "Totale", {("A",): 5.0, ("B",): 5.0})
    check(rows, ["Regione"], "Quota", {("A",): N, ("B",): 1.0})
    rows = w.rows({"measures": ["Ricavi", "Totale", "Quota", "Totale clienti"], "attributes": ["Regione"],
                   "filters": [{"attribute": "Regione", "op": "=", "value": "A"}]})
    assert rows == [{"Regione": "A", "Ricavi": N, "Totale": N, "Quota": N, "Totale clienti": 2}]


@pytest.mark.parametrize("engine", ENGINES)
def test_the_total_of_no_row_is_no_row(storage, engine):
    rows = world(storage, engine).rows({"measures": ["Quota"], "attributes": ["Regione"], "filters": [{"attribute": Y, "op": "=", "value": 1999}]})
    assert rows == []


# ── truncation ───────────────────────────────────────────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_limit_does_not_change_a_share(storage, engine):
    w = world(storage, engine)
    answer = w.query({"measures": ["Ricavi", "Quota", "Totale", "Senza filtri"], "attributes": ["Regione"], "limit": 1})
    assert answer["truncated"] is True and len(answer["rows"]) == 1
    [row] = answer["rows"]
    assert row["Regione"] == "Nord" and close(row["Quota"], 380 / 580) and row["Totale"] == 580.0 and row["Senza filtri"] == 380.0
    two = w.query({"measures": ["Quota"], "attributes": [Y, "Regione"], "limit": 2})
    assert two["truncated"] is True
    assert [(r[Y], r["Regione"]) for r in two["rows"]] == [(2024, "Nord"), (2025, "Nord")]
    assert close(two["rows"][1]["Quota"], 150 / 190)  # the year's 190 includes the Sud row the limit cut


# ── the columns of a pivot ───────────────────────────────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_a_pivots_share_adds_to_one_in_each_column(storage, engine):
    w = world(storage, engine)
    answer = w.query({"measures": ["Quota"], "attributes": ["Regione"], "columns": [Y]})
    rows = {r["Regione"]: r for r in answer["rows"]}
    names = [c["name"] for c in answer["columns"] if c["name"] != "Regione"]
    assert len(names) == 3 and set(rows) == {"Nord", "Sud"}
    by_year = {y: [rows[g][n] for g in rows if rows[g][n] is not None] for y, n in zip((2024, 2025, 2026), names)}
    assert all(close(sum(v), 1.0) for v in by_year.values()), by_year
    assert close(rows["Nord"][names[1]], 150 / 190) and close(rows["Sud"][names[2]], 160 / 360) and rows["Sud"][names[0]] is None
    # TOTAL with no name is the whole of the answer, every column together
    t = w.query({"measures": ["Totale"], "attributes": ["Regione"], "columns": [Y]})
    assert {v for r in t["rows"] for k, v in r.items() if k != "Regione" and v is not None} == {580.0}


@pytest.mark.parametrize("engine", ENGINES)
def test_in_a_pivot_with_two_row_attributes_the_parent_keeps_the_columns(storage, engine):
    """Rows Regione, Cliente and columns Year: the parent of a cell is its region in its year."""
    w = world(storage, engine, measures=[{"name": "Ricavi", "expression": "SUM([sales.amount])"}, {"name": "Quota", "expression": "PERCENT([Ricavi])"}])
    long = w.rows({"measures": ["Ricavi", "Quota"], "attributes": ["Regione", "Cliente", Y]})
    assert len(long) == 8
    one = [r for r in long if (r["Regione"], r["Cliente"], r[Y]) == ("Nord", "c1", 2025)][0]
    assert close(one["Quota"], 100 / 250)  # no pivot: the parent of the cell is the customer's years (30 + 100 + 120 = 250)
    # the same cell by the pivot's own route: the year is a column, so the parent is the region in that year (the service builds the long form with `across`)
    pv = w.query({"measures": ["Quota"], "attributes": ["Regione", "Cliente"], "columns": [Y]})
    nord_c1 = [r for r in pv["rows"] if (r["Regione"], r["Cliente"]) == ("Nord", "c1")][0]
    assert close(nord_c1["2025"], 100 / 150) and close(nord_c1["2026"], 120 / 200) and close(nord_c1["2024"], 1.0)


# ── row rules: in every branch, always ───────────────────────────────────────
PERMISSIONS = pl.DataFrame({"utente": ["nordista", "boss"], "regione": ["Nord", "*"]})


def ruled(storage, engine="duckdb") -> F.World:
    m = model()
    m["row_rules"] = [{"attribute": "Regione", "permissions": {"datasource_id": 90, "who": "utente", "value": "regione"}}]
    w = F.World(storage, engine=engine, model_json=m, sales=SALES)
    w.permissions = [{"source": {"bucket": s.bucket, "key": s.key}} for s in F.upload_all(storage, perm0=PERMISSIONS).values()]
    return w


def ask(w: F.World, who: str, measures: list[str], attributes: list[str], **q) -> list[dict]:
    return w.query({"measures": measures, "attributes": attributes, **q}, asker={"login": who}, permissions=w.permissions)["rows"]


@pytest.mark.parametrize("engine", ENGINES)
def test_an_asker_who_sees_nord_gets_nords_total_never_the_whole(storage, engine):
    w = ruled(storage, engine)
    rows = ask(w, "nordista", ["Ricavi", "Totale", "Quota", "Senza filtri", "Senza filtro anno", "Totale clienti"], ["Regione"],
               filters=[{"attribute": Y, "op": "=", "value": 2026}])
    # Nord in 2026 is 200 (c1, c3); the whole of the unfiltered is Nord's 380, never the 580 of Nord and Sud
    assert rows == [{"Regione": "Nord", "Ricavi": 200.0, "Totale": 200.0, "Quota": 1.0, "Senza filtri": 380.0, "Senza filtro anno": 380.0,
                     "Totale clienti": 2}]
    boss = ask(w, "boss", ["Totale", "Totale clienti"], ["Regione"])
    assert all(r["Totale"] == 580.0 and r["Totale clienti"] == 4 for r in boss)


@pytest.mark.parametrize("engine", ENGINES)
def test_unfiltered_never_takes_a_row_rule_off_even_when_it_is_named(storage, engine):
    w = ruled(storage, engine)
    rows = ask(w, "nordista", ["Senza filtri regione", "Senza filtri"], ["Regione"])
    assert rows == [{"Regione": "Nord", "Senza filtri regione": 380.0, "Senza filtri": 380.0}]


# ── branches are shared and capped ───────────────────────────────────────────
def joins(plan: dict) -> list[dict]:
    return [o for o in plan["operations"] if o["type"] == "join"]


def test_two_measures_with_the_same_context_share_one_branch(storage):
    w = world(storage)
    plan = w.compile({"measures": ["Totale", "Quota", "Totale clienti", "Totale media", "Totale minimo"], "attributes": ["Regione"]})["plan"]
    assert len(joins(plan)) == 1  # the whole: TOTAL() and PERCENT() with one attribute in the rows, in one branch
    [j] = joins(plan)
    group = [o for o in j["params"]["right"]["operations"] if o["type"] == "group_by"][0]
    assert {a["func"] for a in group["params"]["aggregations"]} >= {"sum", "n_unique", "mean", "min"}
    # the main chain of the same question has one read of the facts and the branch another: nothing else
    assert sum(1 for o in plan["operations"] if o["type"] == "group_by") == 1


def test_percent_and_total_with_the_same_kept_keys_are_one_branch(storage):
    w = world(storage)
    plan = w.compile({"measures": ["Quota", "Totale anno"], "attributes": [Y, "Regione"]})["plan"]
    assert len(joins(plan)) == 1


def test_different_contexts_are_different_branches(storage):
    w = world(storage)
    plan = w.compile({"measures": ["Quota", "Totale anno", "Totale regione", "Totale"], "attributes": [Y, "Regione"]})["plan"]
    assert len(joins(plan)) == 3  # the year (PERCENT and TOTAL by year), the region, the whole


def test_at_most_six_contexts_in_a_question(storage):
    attrs = [{"name": f"A{i}", "table": "sales", "column": "customer"} for i in range(7)]
    ms = [{"name": "R", "expression": "SUM([sales.amount])"}]
    for i in range(7):
        ms.append({"name": f"T{i}", "expression": f'TOTAL([R], "A{i}")'})
    m = F.model(tables=[], hierarchies=[], attributes=attrs, measures=ms)
    w = F.World(storage, model_json=m, sales=SALES)
    grain = [f"A{i}" for i in range(7)]
    ok = w.compile({"measures": ["T0", "T1", "T2", "T3", "T4", "T5"], "attributes": grain})
    assert len(joins(ok["plan"])) == 6
    with pytest.raises(ModelError) as e:
        w.compile({"measures": [f"T{i}" for i in range(7)], "attributes": grain})
    assert "7 different views of the measures" in str(e.value) and "the limit is 6" in str(e.value)


def test_the_argument_columns_of_two_branches_never_collide(storage):
    """The main sums an expression, a branch sums another one, in another position: both have their own column."""
    ms = [{"name": "Doppio", "expression": "SUM([sales.amount] * 2)"}, {"name": "Piu uno", "expression": "SUM([sales.amount] + 1)"},
          {"name": "Totale piu uno", "expression": "TOTAL([Piu uno])"}, {"name": "Totale doppio", "expression": "TOTAL([Doppio])"}]
    w = F.World(storage, model_json=F.model(tables=[], hierarchies=[], measures=ms, attributes=model()["attributes"]), sales=SALES)
    [row] = [r for r in w.rows({"measures": ["Doppio", "Totale piu uno", "Totale doppio"], "attributes": ["Regione"]}) if r["Regione"] == "Nord"]
    assert row["Doppio"] == 760.0 and row["Totale piu uno"] == 580.0 + 8 and row["Totale doppio"] == 1160.0


# ── an aggregate table and the wide table ────────────────────────────────────
def modelled_aggregates(*grains: list[str]) -> dict:
    return model(aggregates=[{"name": f"g{i}", "grain": g} for i, g in enumerate(grains)])


@pytest.mark.parametrize("engine", ["duckdb", pytest.param("chdb", marks=pytest.mark.skipif(importlib.util.find_spec("chdb") is None, reason="chdb"))])
def test_an_aggregate_answers_a_share_when_it_covers_the_main_and_the_branch(storage, engine):
    from tests.test_semantic_aggregates import both, written

    w = F.World(storage, engine=engine, model_json=modelled_aggregates(["Regione", Y, "Cliente"]), sales=SALES)
    offered = written(w)
    q = {"measures": ["Ricavi", "Totale", "Quota", "Totale anno", "Peso", "Totale media", "Totale grandi", "Senza filtri"], "attributes": [Y, "Regione"]}
    both(w, offered, q, "g0")
    # filters: UNFILTERED has none to take off here, and with a filter the branch is read from the same aggregate
    both(w, offered, {**q, "filters": [{"attribute": "Regione", "op": "=", "value": "Nord"}]}, "g0")
    both(w, offered, {**q, "filters": [{"attribute": Y, "op": "in", "values": [2025, 2026]}]}, "g0")


@pytest.mark.parametrize("engine", ["duckdb"])
def test_a_distinct_count_total_is_read_from_the_tables_not_from_an_aggregate(storage, engine):
    from tests.test_semantic_aggregates import both, written

    w = F.World(storage, engine=engine, model_json=modelled_aggregates(["Regione", Y, "Cliente"]), sales=SALES)
    offered = written(w)
    # Clienti by region is the aggregate's own grain? No: the grain has the year and the customer too, so the distinct count
    # of any coarser group is read from the table (rule 4), and a TOTAL of it, whose group is not the grain, the same
    both(w, offered, {"measures": ["Totale clienti"], "attributes": ["Regione", Y, "Cliente"]}, None)
    both(w, offered, {"measures": ["Ricavi", "Quota"], "attributes": ["Regione", Y, "Cliente"]}, "g0")
    answer = w.query({"measures": ["Clienti", "Totale"], "attributes": ["Regione", Y, "Cliente"]}, aggregates=offered, flat=w.flat)
    assert answer["aggregate"] == "g0"  # the grain's exact groups: the distinct count of a cell is the aggregate's, the total is a sum


@pytest.mark.parametrize("engine", ["duckdb"])
def test_the_wide_table_gives_the_same_cells(storage, engine):
    from tests.test_semantic_aggregates import written

    w = F.World(storage, engine=engine, model_json=model(), sales=SALES)
    written(w)
    q = {"measures": ["Ricavi", "Totale", "Quota", "Quota storia", "Senza filtri", "Totale clienti", "Peso"], "attributes": [Y, "Regione"],
         "filters": [{"attribute": Y, "op": ">=", "value": 2025}]}
    live, flat = w.query(q), w.query(q, flat=w.flat)
    assert live["rows"] == flat["rows"] or all(
        all(close(a[k], b[k]) if isinstance(a[k], float) else a[k] == b[k] for k in a) for a, b in zip(live["rows"], flat["rows"]))
    assert len(live["rows"]) == len(flat["rows"]) == 4


# ── many-to-many ─────────────────────────────────────────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_a_total_over_a_bridge_counts_each_fact_row_once(storage, engine):
    """Two tags on a sale put it in two groups; the whole of the question counts it once."""
    tags = pl.DataFrame({"sid": [2, 2, 3, 5, 6], "tag": ["x", "y", "x", "y", "y"]})
    m = model(tables=[{"alias": "tags", "datasource_id": 6, "join": {"from": "sales", "on": [["id", "sid"]], "many": True}}])
    m["attributes"].append({"name": "Tag", "table": "tags", "column": "tag"})
    w = F.World(storage, engine=engine, model_json=m, sales=SALES, tags=tags)
    rows = w.rows({"measures": ["Ricavi", "Totale", "Quota", "Righe", "Totale righe"], "attributes": ["Tag"]})
    # x: sales 2, 3 (150); y: sales 2, 5, 6 (300); no tag: 1, 4, 7, 8 (230); sale 2 is in x and y
    check(rows, ["Tag"], "Ricavi", {("x",): 150.0, ("y",): 300.0, (N,): 230.0})
    assert all(r["Totale"] == 580.0 and r["Totale righe"] == 8 for r in rows)  # not 150 + 300 + 230 = 680
    assert sum(r["Ricavi"] for r in rows) == 680.0
    check(rows, ["Tag"], "Quota", {("x",): 150 / 580, ("y",): 300 / 580, (N,): 230 / 580})
    # a total that keeps the bridge's attribute is by group
    rows = w.rows({"measures": ["Totale regione"], "attributes": ["Regione", "Tag"]})
    assert {(r["Regione"], r["Tag"]): r["Totale regione"] for r in rows}[("Nord", "x")] == 380.0


def test_a_context_function_in_a_measure_beyond_a_bridge_follows_the_existing_rule(storage):
    tags = pl.DataFrame({"sid": [2], "tag": ["x"], "weight": [1.0]})
    m = model(tables=[{"alias": "tags", "datasource_id": 6, "join": {"from": "sales", "on": [["id", "sid"]], "many": True}}])
    m["measures"].append({"name": "Peso tag", "expression": "TOTAL(SUM([tags.weight]))"})
    schemas = {"sales": Schema({"id": "Int64", "date": "Date", "region": "String", "customer": "String", "amount": "Float64"}),
               "tags": Schema({"sid": "Int64", "tag": "String", "weight": "Float64"})}
    found = semcheck.check_model(semmodel.parse(m), schemas)
    assert [p.path for p in found] == ["measures[%d].expression" % (len(m["measures"]) - 1)]
    assert "beyond a many-to-many join" in found[0].message
    w = F.World(storage, model_json=m, sales=SALES, tags=tags)
    with pytest.raises(ModelError, match="beyond a many-to-many join"):
        w.compile({"measures": ["Peso tag"], "attributes": ["Regione"]})


# ── the refusals, with their sentences ───────────────────────────────────────
SCHEMA = {"sales": Schema({"id": "Int64", "date": "Date", "region": "String", "customer": "String", "amount": "Float64"})}


def problems(expression: str, **extra) -> list[semcheck.Problem]:
    m = model()
    m["measures"] = [*m["measures"], {"name": "X", "expression": expression}]
    m.update(extra)
    return [p for p in semcheck.check_model(semmodel.parse(m), SCHEMA) if p.path == f"measures[{len(m['measures']) - 1}].expression"]


def message(expression: str) -> str:
    found = problems(expression)
    assert len(found) == 1, [p.to_json() for p in found]
    return found[0].message


def test_the_model_of_the_oracle_has_no_problem():
    assert semcheck.check_model(semmodel.parse(model()), SCHEMA) == []


def test_a_name_that_is_no_attribute_is_refused_with_the_closest_name_at_its_position():
    text = 'TOTAL(SUM([sales.amount]), "Regon")'
    [p] = problems(text)
    assert p.message == "there is no attribute «Regon» in the model (did you mean «Regione»?)"
    assert (p.pos, p.length) == (text.index('"Regon"'), len('"Regon"'))
    assert "did you mean «Data.year»?" in message('PERCENT([Ricavi], "Data.yaer")')
    assert "there is no attribute «Zzz» in the model" in message('UNFILTERED([Ricavi], "Zzz")')
    assert problems('TOTAL([Ricavi], "Data.year", "Data")') == []
    # a measure named as the argument (its text is expanded) still says where the wrong name is
    text = 'TOTAL([Ricavi], "Regon")'
    [q] = problems(text)
    assert (q.pos, q.length) == (text.index('"Regon"'), len('"Regon"'))


def test_the_argument_must_be_a_measure_and_a_percent_of_a_number():
    assert "TOTAL takes a measure" in message("SUM([sales.amount]) + TOTAL(1 + 2)")
    assert "PERCENT takes a measure that gives a number" in message("PERCENT(MIN([sales.date]))")
    assert problems("TOTAL(MIN([sales.date]))") == []  # a total of a date is a date, and fine


def test_names_are_quoted_texts():
    assert message("SUM([sales.amount]) + TOTAL(SUM([sales.amount]), [Regione])") == \
        'TOTAL: after the measure come the names of attributes in quotes, as TOTAL([Ricavi], "Regione")'


def test_one_level_only_and_never_inside_an_aggregate():
    assert "inside TOTAL" in message("TOTAL(PERCENT([Ricavi]))")
    assert "inside SUM" in message("SUM(TOTAL([Ricavi]))")
    # through a measure's name, after the measures are written out
    found = problems("TOTAL([Quota])")
    assert len(found) == 1 and "only one level" in found[0].message and "Quota" not in found[0].message[:5]
    assert problems("[Quota] * 2") == []  # a measure that uses a context function can be used around


def test_a_context_function_is_not_for_a_calculated_attribute():
    m = model()
    m["attributes"].append({"name": "Cattivo", "table": "sales", "expression": "TOTAL([Ricavi])"})
    found = [p for p in semcheck.check_model(semmodel.parse(m), SCHEMA) if p.path.startswith("attributes[")]
    assert len(found) == 1 and "cannot be written in a calculated attribute, which works on one row" in found[0].message


def test_the_arity():
    assert "takes a measure and then the names" in message("TOTAL()")


def test_a_name_the_question_does_not_group_by_is_refused_when_it_is_asked(storage):
    w = world(storage)
    with pytest.raises(ModelError) as e:
        w.rows({"measures": ["Totale regione"], "attributes": [Y]})
    assert str(e.value) == ("«Regione» is named by TOTAL in «Totale regione» but the question does not group by it: ask for Regione "
                            "in the rows or the columns, or take the name out of the measure")
    with pytest.raises(ModelError, match="named by PERCENT in «Quota storia»"):
        w.rows({"measures": ["Quota storia"], "attributes": [Y]})


def test_the_names_of_unfiltered_need_not_be_in_the_grain(storage):
    rows = world(storage).rows({"measures": ["Senza filtri regione"], "attributes": [Y]})
    assert len(rows) == 3


def test_a_report_refuses_the_models_functions_in_words():
    for name in ("TOTAL", "UNFILTERED"):
        with pytest.raises(rex.ExpressionError, match=f"^{name} is only available in a semantic model$"):
            rex.check(rex.parse(f"{name}(SUM([amount]))"), rex.Env(fields={"amount": "Float64"}, aggregates=True))
    # PERCENT keeps its meaning in a report
    assert rex.check(rex.parse("PERCENT(SUM([amount]))"), rex.Env(fields={"amount": "Float64"}, aggregates=True)) == rex.NUM


def test_the_model_does_not_take_what_a_report_has_and_a_model_has_not():
    for name in ("FIRST", "LAST", "ROWNUMBER"):
        assert f"{name} is not available in a model" in message(f"{name}(SUM([sales.amount]))")


# ── BigQuery: the text only ──────────────────────────────────────────────────
def test_the_bigquery_chain_compiles_and_its_texts_parse(storage):
    from app.engine.bigquery_ops import to_bigquery_expr

    w = world(storage)
    plan = w.compile({"measures": ["Ricavi", "Totale", "Quota", "Totale anno", "Senza filtri", "Totale clienti"], "attributes": [Y, "Regione"],
                      "filters": [{"attribute": "Cliente", "op": "in", "values": ["c1", "c2"]}]}, engine="bigquery")["plan"]

    def texts(ops):
        for o in ops:
            if o["type"] == "compute":
                yield from (c["expr"] for c in o["params"]["columns"])
            if o["type"] == "join":
                yield from texts(o["params"]["right"]["operations"])

    found = list(texts(plan["operations"]))
    assert found and len(joins(plan)) == 3
    for t in found:
        sqlglot.parse_one(f"SELECT {to_bigquery_expr(t)} FROM t", read="bigquery")


# ── a semi-additive measure ──────────────────────────────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_the_total_of_a_stock_is_the_stock_of_the_last_day_not_the_sum_of_the_cells(storage, engine):
    from tests.test_semantic_semi_additive import STOCK, stock_model

    m = stock_model({"name": "Totale giacenza", "expression": "TOTAL([Giacenza])"},
                    {"name": "Per magazzino", "expression": 'TOTAL([Giacenza], "Magazzino")'})
    m["attributes"] = [a for a in m["attributes"] if a["name"] != "Scenario"]
    w = F.World(storage, engine=engine, model_json=m, stock=STOCK)
    rows = w.rows({"measures": ["Giacenza", "Totale giacenza", "Per magazzino"], "attributes": ["Magazzino"]})
    # A's last day with data is 02-20 (25), B's 02-28 (4 + 3); the whole's last day is 02-28, when only B has rows: 7, not 32
    check(rows, ["Magazzino"], "Giacenza", {("A",): 25, ("B",): 7})
    check(rows, ["Magazzino"], "Totale giacenza", {("A",): 7, ("B",): 7})
    check(rows, ["Magazzino"], "Per magazzino", {("A",): 25, ("B",): 7})


# ── a semi-additive and a plain measure with the same text are two things ────
SEMI_ASKS = [["TG"], ["TM"], ["TG", "TM"], ["TM", "TG"], ["PG", "PM"], ["PM", "PG"], ["Diff"]]


@pytest.mark.parametrize("engine", ENGINES)
def test_a_semi_additive_measure_and_a_plain_one_with_the_same_text_never_share_a_column(storage, engine):
    from tests.test_semantic_semi_additive import STOCK, stock_model

    m = stock_model({"name": "TG", "expression": "TOTAL([Giacenza])"}, {"name": "TM", "expression": "TOTAL([Movimenti])"},
                    {"name": "PG", "expression": "PERCENT([Giacenza])"}, {"name": "PM", "expression": "PERCENT([Movimenti])"},
                    {"name": "Diff", "expression": "TOTAL([Movimenti]) - TOTAL([Giacenza])"})
    m["attributes"] = [a for a in m["attributes"] if a["name"] != "Scenario"]
    w = F.World(storage, engine=engine, model_json=m, stock=STOCK)
    # Movimenti: 10+12+20+25+5+8+4+3 = 87; Giacenza of the whole: the last day with data (02-28), 4 + 3 = 7
    want = {"TG": {("A",): 7, ("B",): 7}, "TM": {("A",): 87, ("B",): 87}, "Diff": {("A",): 80, ("B",): 80},
            "PG": {("A",): 25 / 7, ("B",): 1.0}, "PM": {("A",): 67 / 87, ("B",): 20 / 87}}
    for ask_ in SEMI_ASKS:
        rows = w.rows({"measures": ask_, "attributes": ["Magazzino"]})
        for name in ask_:
            check(rows, ["Magazzino"], name, want[name])


# ── a branch reads only what it needs ────────────────────────────────────────
def branch_reads(plan: dict) -> list[list[str]]:
    """For each branch (a join with a sub-flow), the aliases of the tables it joins."""
    out = []
    for j in joins(plan):
        if not any(o["type"] == "group_by" for o in j["params"]["right"]["operations"]):
            continue  # a table of the chain, not a branch
        out.append([o["params"]["right_on"][0].split(".")[0] for o in j["params"]["right"]["operations"] if o["type"] == "join"])
    return out


def test_a_branch_joins_only_the_tables_of_its_keys_filters_and_aggregates(storage):
    m = F.model(measures=[*F.model()["measures"], {"name": "Tot", "expression": "TOTAL([Ricavi])"},
                          {"name": "Tot fascia", "expression": 'TOTAL([Ricavi], "Fascia")'},
                          {"name": "Tot regione", "expression": 'TOTAL([Ricavi], "Regione")'}])
    w = F.World(storage, model_json=m)
    q = {"measures": ["Ricavi", "Tot"], "attributes": ["Regione", "Fascia"]}
    plan = w.compile(q)["plan"]
    main_joins = [o for o in plan["operations"] if o["type"] == "join"]
    assert len(main_joins) == 3  # customer, region, and the branch
    assert branch_reads(plan) == [[]]  # the whole of the facts: no table at all
    assert branch_reads(w.compile({"measures": ["Tot fascia"], "attributes": ["Regione", "Fascia"]})["plan"]) == [["customer"]]
    assert branch_reads(w.compile({"measures": ["Tot regione"], "attributes": ["Regione", "Fascia"]})["plan"]) == [["customer", "region"]]
    # a filter on a table is a read of it, in the branch that keeps the filter
    f = {**q, "filters": [{"attribute": "Regione", "op": "=", "value": "Italia"}]}
    assert branch_reads(w.compile(f)["plan"]) == [["customer", "region"]]
    # the answers are the same as a full chain's would give (the keys are unique)
    assert sorted(r["Tot"] for r in w.rows(q)) == [500.0] * len(w.rows(q))


def test_a_branch_that_keeps_and_filters_nothing_beyond_a_bridge_does_not_read_the_bridge(storage):
    tags = pl.DataFrame({"sid": [2, 2, 3], "tag": ["x", "y", "x"]})
    m = model(tables=[{"alias": "tags", "datasource_id": 6, "join": {"from": "sales", "on": [["id", "sid"]], "many": True}}])
    m["attributes"].append({"name": "Tag", "table": "tags", "column": "tag"})
    m["measures"] += [{"name": "Totale tag", "expression": 'TOTAL([Ricavi], "Tag")'}]
    w = F.World(storage, model_json=m, sales=SALES, tags=tags)
    plan = w.compile({"measures": ["Totale", "Totale tag"], "attributes": ["Tag", "Regione"]})["plan"]
    reads = branch_reads(plan)
    assert sorted(reads, key=len) == [[], ["tags"]]
    rows = w.rows({"measures": ["Totale", "Totale tag"], "attributes": ["Tag", "Regione"]})
    assert all(r["Totale"] == 580.0 for r in rows)
    assert {(r["Tag"], r["Regione"]): r["Totale tag"] for r in rows}[("x", "Nord")] == 150.0


def test_percent_and_total_at_the_same_grain_are_one_value_column(storage):
    plan = world(storage).compile({"measures": ["Quota", "Totale anno"], "attributes": [Y, "Regione"]})["plan"]
    [j] = joins(plan)
    last = [o for o in j["params"]["right"]["operations"] if o["type"] == "compute"][-1]
    assert len([c for c in last["params"]["columns"] if c["name"].startswith("__tab_c")]) == 1
    rows = world(storage).rows({"measures": ["Quota", "Totale anno"], "attributes": [Y, "Regione"]})
    assert all(close(r["Quota"], r["Ricavi"] / r["Totale anno"]) for r in world(storage).rows(
        {"measures": ["Ricavi", "Quota", "Totale anno"], "attributes": [Y, "Regione"]})) and len(rows) == 5


def test_a_name_that_starts_with_the_engines_prefix_is_refused():
    m = model()
    m["attributes"].append({"name": "__tab_x", "table": "sales", "column": "region"})
    m["measures"].append({"name": "__tab_c0", "expression": "COUNT()"})
    found = [p.path for p in semcheck.check_model(semmodel.parse(m), SCHEMA) if "__tab_" in p.message]
    assert sorted(found) == [f"attributes[{len(m['attributes']) - 1}].name", f"measures[{len(m['measures']) - 1}].name"]
