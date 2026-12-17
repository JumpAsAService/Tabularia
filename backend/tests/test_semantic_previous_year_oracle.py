"""PREVIOUSYEAR against a hand-made oracle (docs/specs/semantic-measures-context.md, «Tests»).

The facts are the eight rows of the spec's table (the same as test_semantic_context_oracle.py), and a second small table for
the days around 29 February; every expected value is written here as a literal, worked out by hand. The same questions are
asked of DuckDB, chDB and, with CLICKHOUSE_TEST_HOST, an external ClickHouse server; BigQuery is tested as text.

    #  date        region customer amount        by year   2024 30   2025 190 (Nord 150, Sud 40)   2026 360 (Nord 200, Sud 160)
    1  2024-02-29  Nord   c1       30
    2  2025-01-10  Nord   c1      100            DAYS (days around the 29th)
    3  2025-02-15  Nord   c2       50            2023-02-28 3   2024-02-28 4   2024-02-29 7   2024-03-01 10
    4  2025-01-05  Sud    c4       40            2025-02-28 5   2025-03-01 20  2026-03-01 40
    5  2026-01-20  Nord   c1      120
    6  2026-02-10  Nord   c3       80
    7  2026-02-25  Sud    c4       60
    8  2026-03-02  Sud    c1      100
"""
from __future__ import annotations

import datetime as dt
import importlib.util

import polars as pl
import pytest
import sqlglot

from app.reports import expressions as rex
from app.semantic import check as semcheck
from app.semantic import model as semmodel
from app.semantic.model import ModelError
from tests import semantic_fixtures as F
from tests.test_semantic_context_oracle import (ENGINES, NULLS, SALES, SCHEMA, Y, M, N, ask, cells, check, close, joins, ruled)
from tests.test_semantic_context_oracle import model as base_model

D = dt.date
DAY, QUARTER, WEEK = "Data.day", "Data.quarter", "Data.week"
MEASURES = {
    "Ricavi": "SUM([sales.amount])", "Clienti": "COUNTDISTINCT([sales.customer])", "Media": "AVG([sales.amount])",
    "Righe": "COUNT()", "Minimo": "MIN([sales.amount])", "Massimo": "MAX([sales.amount])",
    "Grandi": "SUMIF([sales.amount] > 50, [sales.amount])", "Per riga": "[Ricavi] / [Righe]",
    "Prima": "PREVIOUSYEAR([Ricavi])", "Prima clienti": "PREVIOUSYEAR([Clienti])", "Prima media": "PREVIOUSYEAR([Media])",
    "Prima righe": "PREVIOUSYEAR([Righe])", "Prima minimo": "PREVIOUSYEAR([Minimo])", "Prima massimo": "PREVIOUSYEAR([Massimo])",
    "Prima grandi": "PREVIOUSYEAR([Grandi])", "Prima per riga": "PREVIOUSYEAR([Per riga])",
    "Prima nominata": 'PREVIOUSYEAR([Ricavi], "Data")', "Prima diretta": "PREVIOUSYEAR(SUM([sales.amount]))",
    "Variazione": "[Ricavi] - PREVIOUSYEAR([Ricavi])", "Crescita": "[Ricavi] / PREVIOUSYEAR([Ricavi]) - 1",
    "Totale": "TOTAL([Ricavi])", "Quota": "PERCENT([Ricavi])", "Cumulato": "RUNNING([Ricavi])", "Precedente": "PREVIOUS([Ricavi])",
    "Prima su totale": "PREVIOUSYEAR([Ricavi]) / TOTAL([Ricavi])", "Prima e quota": "PREVIOUSYEAR([Ricavi]) + PERCENT([Ricavi])",
    "Prima e cumulato": "PREVIOUSYEAR([Ricavi]) - RUNNING([Ricavi])",
    "Quota della variazione": "PERCENT([Variazione])", "Prima della quota": "PREVIOUSYEAR([Quota])",
}
LIVE = [k for k in MEASURES if k not in ("Quota della variazione", "Prima della quota")]


def model(**changes) -> dict:
    return base_model(**{"measures": [{"name": k, "expression": v} for k, v in MEASURES.items()], **changes})


def world(storage, engine="duckdb", sales=SALES, **changes) -> F.World:
    return F.World(storage, engine=engine, model_json=model(**changes), sales=sales)


def rows_of(w: F.World, keys: list[str], measures: list[str], **q) -> list[dict]:
    return w.rows({"measures": measures, "attributes": keys, **q})


def year_is(*values, op="in") -> dict:
    return {"attribute": Y, "op": op, "values": list(values)}


# ── the oracle: the years ────────────────────────────────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_by_year_the_year_before_is_null_where_there_is_none_and_a_change_is_a_division(storage, engine):
    rows = rows_of(world(storage, engine), [Y], ["Ricavi", "Prima", "Variazione", "Crescita", "Prima nominata", "Prima diretta"])
    check(rows, [Y], "Ricavi", {(2024,): 30.0, (2025,): 190.0, (2026,): 360.0})
    for name in ("Prima", "Prima nominata", "Prima diretta"):
        check(rows, [Y], name, {(2024,): N, (2025,): 30.0, (2026,): 190.0})  # 2023 has no rows: NULL, not 0
    check(rows, [Y], "Variazione", {(2024,): N, (2025,): 160.0, (2026,): 170.0})
    check(rows, [Y], "Crescita", {(2024,): N, (2025,): 160 / 30, (2026,): 170 / 190})
    assert cells(rows, [Y], "Crescita")[(2025,)] == pytest.approx(5.333333333333333)
    assert cells(rows, [Y], "Crescita")[(2026,)] == pytest.approx(0.8947368421052632)


@pytest.mark.parametrize("engine", ENGINES)
def test_every_kind_of_measure_has_the_right_year_before(storage, engine):
    rows = rows_of(world(storage, engine), [Y], ["Prima clienti", "Prima media", "Prima righe", "Prima minimo", "Prima massimo", "Prima grandi",
                                                 "Prima per riga"])
    check(rows, [Y], "Prima clienti", {(2024,): N, (2025,): 1, (2026,): 3})  # 2025: c1, c2, c4
    check(rows, [Y], "Prima media", {(2024,): N, (2025,): 30.0, (2026,): 190 / 3})
    check(rows, [Y], "Prima righe", {(2024,): N, (2025,): 1, (2026,): 3})
    check(rows, [Y], "Prima minimo", {(2024,): N, (2025,): 30.0, (2026,): 40.0})
    check(rows, [Y], "Prima massimo", {(2024,): N, (2025,): 30.0, (2026,): 100.0})
    check(rows, [Y], "Prima grandi", {(2024,): N, (2025,): N, (2026,): 100.0})  # 2024: no amount over 50, a SUMIF of nothing is NULL
    check(rows, [Y], "Prima per riga", {(2024,): N, (2025,): 30.0, (2026,): 190 / 3})


@pytest.mark.parametrize("engine", ENGINES)
def test_a_year_with_no_rows_is_no_cell_and_a_cell_only_the_year_before_had_stays_out(storage, engine):
    w = world(storage, engine)
    assert rows_of(w, [Y], ["Prima"], filters=[year_is(1999, op="=")]) == []
    # c2 buys in 2025 (Nord), c4 in 2025 and 2026 (Sud): the cell (2026, Nord) is nobody's, though Nord had a year before
    rows = rows_of(w, [Y, "Regione"], ["Ricavi", "Prima"], filters=[{"attribute": "Cliente", "op": "in", "values": ["c2", "c4"]}])
    k = [Y, "Regione"]
    check(rows, k, "Ricavi", {(2025, "Nord"): 50.0, (2025, "Sud"): 40.0, (2026, "Sud"): 60.0})
    check(rows, k, "Prima", {(2025, "Nord"): N, (2025, "Sud"): N, (2026, "Sud"): 40.0})


@pytest.mark.parametrize("engine", ENGINES)
def test_by_year_and_region_the_other_keys_are_plain(storage, engine):
    rows = rows_of(world(storage, engine), [Y, "Regione"], ["Ricavi", "Prima"])
    check(rows, [Y, "Regione"], "Prima", {(2024, "Nord"): N, (2025, "Nord"): 30.0, (2025, "Sud"): N, (2026, "Nord"): 150.0, (2026, "Sud"): 40.0})


# ── the oracle: months, quarters, and the filter that tells the year ─────────
@pytest.mark.parametrize("engine", ENGINES)
def test_by_year_and_month_filtered_on_the_year_the_filter_moves_back(storage, engine):
    w = world(storage, engine)
    rows = rows_of(w, [Y, M], ["Ricavi", "Prima"], filters=[year_is(2026, op="=")])
    check(rows, [Y, M], "Ricavi", {(2026, 1): 120.0, (2026, 2): 140.0, (2026, 3): 100.0})
    check(rows, [Y, M], "Prima", {(2026, 1): 140.0, (2026, 2): 50.0, (2026, 3): N})  # March 2025 has no row
    # a filter on another attribute stays in the branch
    rows = rows_of(w, [Y, M], ["Ricavi", "Prima"], filters=[year_is(2026, op="="), {"attribute": "Regione", "op": "=", "value": "Sud"}])
    check(rows, [Y, M], "Prima", {(2026, 2): N, (2026, 3): N})  # Sud sold nothing in February or March 2025
    rows = rows_of(w, [Y, M], ["Ricavi", "Prima"], filters=[year_is(2026, op="="), {"attribute": "Cliente", "op": "=", "value": "c1"}])
    check(rows, [Y, M], "Ricavi", {(2026, 1): 120.0, (2026, 3): 100.0})
    check(rows, [Y, M], "Prima", {(2026, 1): 100.0, (2026, 3): N})


@pytest.mark.parametrize("engine", ENGINES)
def test_the_29th_of_february_is_in_its_month_and_its_year(storage, engine):
    """The revenue of 29 February 2024 is in February, the first quarter and the year of 2024, which 2025 compares with."""
    w = world(storage, engine)
    rows = rows_of(w, [Y, M], ["Ricavi", "Prima"], filters=[year_is(2025, op="=")])
    check(rows, [Y, M], "Ricavi", {(2025, 1): 140.0, (2025, 2): 50.0})
    check(rows, [Y, M], "Prima", {(2025, 1): N, (2025, 2): 30.0})
    rows = rows_of(w, [Y, QUARTER], ["Ricavi", "Prima"])
    check(rows, [Y, QUARTER], "Prima", {(2024, 1): N, (2025, 1): 30.0, (2026, 1): 190.0})


@pytest.mark.parametrize("engine", ENGINES)
def test_the_months_of_two_years_together_are_compared_with_the_two_years_before(storage, engine):
    """No year in the rows, but the filter says which: the month cells pool 2025 and 2026, the branch 2024 and 2025."""
    rows = rows_of(world(storage, engine), [M], ["Ricavi", "Prima"], filters=[year_is(2025, 2026)])
    check(rows, [M], "Ricavi", {(1,): 260.0, (2,): 190.0, (3,): 100.0})
    check(rows, [M], "Prima", {(1,): 140.0, (2,): 80.0, (3,): N})  # 2024 + 2025: January 140, February 30 + 50


@pytest.mark.parametrize("engine", ENGINES)
def test_the_filters_of_every_form_on_the_year_move_back(storage, engine):
    w = world(storage, engine)
    for flt, want in [(year_is(2025, op=">="), {(2025,): 30.0, (2026,): 190.0}), (year_is(2026, op="<"), {(2024,): N, (2025,): 30.0}),
                      (year_is(2025, 2026, op="between"), {(2025,): 30.0, (2026,): 190.0}), (year_is(2026, op="="), {(2026,): 190.0}),
                      (year_is(2024, 2026), {(2024,): N, (2026,): 190.0}), (year_is(2025, op=">"), {(2026,): 190.0}),
                      (year_is(2026, op="<="), {(2024,): N, (2025,): 30.0, (2026,): 190.0})]:
        rows = rows_of(w, [Y], ["Prima"], filters=[flt])
        check(rows, [Y], "Prima", want)


# ── the oracle: days, weeks and the 29th as a day ────────────────────────────
DAYS = pl.DataFrame({
    "id": [1, 2, 3, 4, 5, 6, 7],
    "date": [D(2023, 2, 28), D(2024, 2, 28), D(2024, 2, 29), D(2024, 3, 1), D(2025, 2, 28), D(2025, 3, 1), D(2026, 3, 1)],
    "region": ["Nord"] * 7, "customer": ["c1"] * 7, "amount": [3.0, 4.0, 7.0, 10.0, 5.0, 20.0, 40.0],
})
FILTER_DATA = "Data"


def on_date(op, *v) -> dict:
    return {"attribute": FILTER_DATA, "op": op, **({"values": list(v)} if op in ("in", "between") else {"value": v[0]})}


@pytest.mark.parametrize("engine", ENGINES)
def test_by_day_the_same_day_a_year_before_and_the_29th_has_no_year_after(storage, engine):
    w = world(storage, engine, sales=DAYS)
    for key in (DAY, FILTER_DATA):  # the day level and the date itself are one thing
        rows = rows_of(w, [key], ["Ricavi", "Prima"])
        check(rows, [key], "Prima", {(D(2023, 2, 28),): N, (D(2024, 2, 28),): 3.0, (D(2024, 2, 29),): N, (D(2024, 3, 1),): N,
                                     (D(2025, 2, 28),): 4.0,  # the 29th of 2024 is not 28 February's year before
                                     (D(2025, 3, 1),): 10.0, (D(2026, 3, 1),): 20.0})


@pytest.mark.parametrize("engine", ENGINES)
def test_a_filter_on_the_date_moves_back_a_year_and_the_28th_leaves_the_29th_out(storage, engine):
    w = world(storage, engine, sales=DAYS)
    rows = rows_of(w, [Y], ["Ricavi", "Prima"], filters=[on_date("<=", "2025-02-28")])
    check(rows, [Y], "Ricavi", {(2023,): 3.0, (2024,): 21.0, (2025,): 5.0})
    check(rows, [Y], "Prima", {(2023,): N, (2024,): 3.0, (2025,): 4.0})  # <= 2024-02-28: the 29th is out
    # a filter whose value is the 29th: 29 February 2024 compared with 28 February 2023
    rows = rows_of(w, [Y], ["Ricavi", "Prima"], filters=[on_date("<=", "2024-02-29")])
    check(rows, [Y], "Ricavi", {(2023,): 3.0, (2024,): 11.0})
    check(rows, [Y], "Prima", {(2023,): N, (2024,): 3.0})
    rows = rows_of(w, [DAY], ["Ricavi", "Prima"], filters=[on_date("between", "2025-02-28", "2025-03-01")])
    check(rows, [DAY], "Ricavi", {(D(2025, 2, 28),): 5.0, (D(2025, 3, 1),): 20.0})
    check(rows, [DAY], "Prima", {(D(2025, 2, 28),): 4.0, (D(2025, 3, 1),): 10.0})  # the 29th found no day to land on


@pytest.mark.parametrize("engine", ENGINES)
def test_the_filters_of_every_form_on_the_date(storage, engine):
    w = world(storage, engine, sales=DAYS)
    rows = rows_of(w, [DAY], ["Prima"], filters=[on_date("=", "2025-03-01")])
    check(rows, [DAY], "Prima", {(D(2025, 3, 1),): 10.0})
    rows = rows_of(w, [DAY], ["Prima"], filters=[on_date("in", "2025-02-28", "2025-03-01")])
    check(rows, [DAY], "Prima", {(D(2025, 2, 28),): 4.0, (D(2025, 3, 1),): 10.0})
    rows = rows_of(w, [Y], ["Ricavi", "Prima"], filters=[on_date(">=", "2025-03-01")])
    check(rows, [Y], "Ricavi", {(2025,): 20.0, (2026,): 40.0})
    check(rows, [Y], "Prima", {(2025,): 10.0, (2026,): 25.0})  # >= 2024-03-01: 2025 had 5 + 20 from the 28th of February on
    rows = rows_of(w, [Y], ["Ricavi", "Prima"], filters=[on_date("<", "2025-01-01")])
    check(rows, [Y], "Prima", {(2023,): N, (2024,): 3.0})
    rows = rows_of(w, [DAY], ["Prima"], filters=[{"attribute": DAY, "op": "=", "value": "2025-03-01"}])  # the day level
    check(rows, [DAY], "Prima", {(D(2025, 3, 1),): 10.0})


@pytest.mark.parametrize("engine", ENGINES)
def test_a_filter_on_the_month_or_the_quarter_stays_and_says_nothing_of_the_year(storage, engine):
    w = world(storage, engine, sales=DAYS)
    rows = rows_of(w, [Y], ["Ricavi", "Prima"], filters=[{"attribute": M, "op": "=", "value": 2}])
    check(rows, [Y], "Ricavi", {(2023,): 3.0, (2024,): 11.0, (2025,): 5.0})
    check(rows, [Y], "Prima", {(2023,): N, (2024,): 3.0, (2025,): 11.0})
    rows = rows_of(w, [Y], ["Ricavi", "Prima"], filters=[{"attribute": QUARTER, "op": "=", "value": 1}])
    check(rows, [Y], "Prima", {(2023,): N, (2024,): 3.0, (2025,): 21.0, (2026,): 25.0})


@pytest.mark.parametrize("engine", ENGINES)
def test_a_week_goes_back_by_364_days_the_same_weekday(storage, engine):
    """2026-02-09 (Monday) minus 364 days is 2025-02-10, the week of 2025-02-15 (50); the other three weeks of 2026 have no row then."""
    w = world(storage, engine)
    rows = rows_of(w, [WEEK], ["Ricavi", "Prima"], filters=[year_is(2026, op="=")])
    check(rows, [WEEK], "Ricavi", {(D(2026, 1, 19),): 120.0, (D(2026, 2, 9),): 80.0, (D(2026, 2, 23),): 60.0, (D(2026, 3, 2),): 100.0})
    check(rows, [WEEK], "Prima", {(D(2026, 1, 19),): N, (D(2026, 2, 9),): 50.0, (D(2026, 2, 23),): N, (D(2026, 3, 2),): N})
    rows = rows_of(w, [Y], ["Ricavi", "Prima"], filters=[{"attribute": WEEK, "op": "=", "value": "2026-02-09"}])  # a filter on the week level
    check(rows, [Y], "Ricavi", {(2026,): 80.0})
    check(rows, [Y], "Prima", {(2026,): 50.0})


# ── NULLs ────────────────────────────────────────────────────────────────────
NULLS_PY = pl.DataFrame({
    "id": [1, 2, 3, 4, 5, 6], "date": [D(2024, 1, 1), D(2025, 1, 1), None, None, D(2025, 2, 1), D(2024, 3, 1)],
    "region": ["Nord", "Nord", "Nord", None, None, None], "customer": ["c1", "c2", "c3", "c4", "c5", "c6"],
    "amount": [5.0, 7.0, 40.0, 9.0, 1.0, 3.0],
})


@pytest.mark.parametrize("engine", ENGINES)
def test_rows_with_no_date_have_no_year_before_and_a_null_region_finds_its_own(storage, engine):
    w = world(storage, engine, sales=NULLS_PY)
    rows = rows_of(w, [Y], ["Ricavi", "Prima"])
    check(rows, [Y], "Ricavi", {(2024,): 8.0, (2025,): 8.0, (N,): 49.0})
    check(rows, [Y], "Prima", {(2024,): N, (2025,): 8.0, (N,): N})  # the cell with no date is no year's next year
    k = ["Regione", Y]
    rows = rows_of(w, k, ["Ricavi", "Prima"])
    check(rows, k, "Ricavi", {("Nord", 2024): 5.0, ("Nord", 2025): 7.0, ("Nord", N): 40.0, (N, N): 9.0, (N, 2025): 1.0, (N, 2024): 3.0})
    check(rows, k, "Prima", {("Nord", 2024): N, ("Nord", 2025): 5.0, ("Nord", N): N, (N, N): N, (N, 2025): 3.0, (N, 2024): N})


@pytest.mark.parametrize("engine", ENGINES)
def test_a_cell_with_no_date_never_meets_the_29th_of_february(storage, engine):
    """The 29th has no day a year later: its rows are dropped, and must not land on the key that stands for NULL."""
    frame = pl.DataFrame({"id": [1, 2, 3], "date": [D(2024, 2, 29), D(2025, 2, 28), None], "region": ["Nord"] * 3,
                          "customer": ["c1", "c2", "c3"], "amount": [30.0, 5.0, 100.0]})
    w = world(storage, engine, sales=frame)
    rows = rows_of(w, [DAY], ["Ricavi", "Prima"])
    check(rows, [DAY], "Ricavi", {(D(2024, 2, 29),): 30.0, (D(2025, 2, 28),): 5.0, (N,): 100.0})
    check(rows, [DAY], "Prima", {(D(2024, 2, 29),): N, (D(2025, 2, 28),): N, (N,): N})


# ── truncation, row rules, the asker ─────────────────────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_limit_does_not_change_the_year_before(storage, engine):
    w = world(storage, engine)
    answer = w.query({"measures": ["Ricavi", "Prima"], "attributes": [Y], "limit": 2})
    assert answer["truncated"] is True
    assert [(r[Y], r["Prima"]) for r in answer["rows"]] == [(2024, None), (2025, 30.0)]
    answer = w.query({"measures": ["Prima"], "attributes": [Y], "sort": [{"by": Y, "direction": "desc"}], "limit": 1})
    assert [(r[Y], r["Prima"]) for r in answer["rows"]] == [(2026, 190.0)] and answer["truncated"] is True


@pytest.mark.parametrize("engine", ENGINES)
def test_an_asker_who_sees_nord_gets_nords_year_before_never_the_whole(storage, engine):
    w = ruled(storage, engine)
    w.model["measures"] = model()["measures"]
    rows = ask(w, "nordista", ["Ricavi", "Prima", "Prima clienti"], [Y])
    check(rows, [Y], "Ricavi", {(2024,): 30.0, (2025,): 150.0, (2026,): 200.0})
    check(rows, [Y], "Prima", {(2024,): N, (2025,): 30.0, (2026,): 150.0})  # not 190: Sud's 40 is not the asker's
    check(rows, [Y], "Prima clienti", {(2024,): N, (2025,): 1, (2026,): 2})
    boss = ask(w, "boss", ["Prima"], [Y])
    check(boss, [Y], "Prima", {(2024,): N, (2025,): 30.0, (2026,): 190.0})


# ── many-to-many ─────────────────────────────────────────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_a_year_before_over_a_bridge_counts_each_fact_row_once_in_each_group(storage, engine):
    """Sale 2 (2025-01-10, 100) has two tags, x and y; the cells of a tag are its sales, the year before the same."""
    tags = pl.DataFrame({"sid": [2, 2, 3, 5, 6], "tag": ["x", "y", "x", "y", "y"]})
    m = model(tables=[{"alias": "tags", "datasource_id": 6, "join": {"from": "sales", "on": [["id", "sid"]], "many": True}}])
    m["attributes"].append({"name": "Tag", "table": "tags", "column": "tag"})
    w = F.World(storage, engine=engine, model_json=m, sales=SALES, tags=tags)
    rows = w.rows({"measures": ["Ricavi", "Prima"], "attributes": ["Tag", Y]})
    check(rows, ["Tag", Y], "Ricavi", {("x", 2025): 150.0, ("y", 2025): 100.0, ("y", 2026): 200.0, (N, 2024): 30.0, (N, 2025): 40.0, (N, 2026): 160.0})
    check(rows, ["Tag", Y], "Prima", {("x", 2025): N, ("y", 2025): N, ("y", 2026): 100.0, (N, 2024): N, (N, 2025): 30.0, (N, 2026): 40.0})
    # a filter beyond the bridge stays in the branch
    rows = w.rows({"measures": ["Prima"], "attributes": [Y], "filters": [{"attribute": "Tag", "op": "=", "value": "y"}]})
    check(rows, [Y], "Prima", {(2025,): N, (2026,): 100.0})


# ── pivots ───────────────────────────────────────────────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_a_pivot_with_the_year_in_the_columns(storage, engine):
    answer = world(storage, engine).query({"measures": ["Prima"], "attributes": ["Regione"], "columns": [Y]})
    rows = {r["Regione"]: r for r in answer["rows"]}
    names = [c["name"] for c in answer["columns"] if c["name"] != "Regione"]
    assert len(names) == 3
    assert [rows["Nord"][n] for n in names] == [None, 30.0, 150.0]
    assert [rows["Sud"][n] for n in names] == [None, None, 40.0]


# ── together with the other functions ────────────────────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_with_total_percent_running_and_previous_in_the_same_question_and_in_the_same_measure(storage, engine):
    rows = rows_of(world(storage, engine), [Y], ["Ricavi", "Prima", "Totale", "Quota", "Cumulato", "Precedente", "Prima su totale", "Prima e quota",
                                                 "Prima e cumulato"])
    check(rows, [Y], "Prima", {(2024,): N, (2025,): 30.0, (2026,): 190.0})
    check(rows, [Y], "Totale", {(2024,): 580.0, (2025,): 580.0, (2026,): 580.0})
    check(rows, [Y], "Cumulato", {(2024,): 30.0, (2025,): 220.0, (2026,): 580.0})
    check(rows, [Y], "Precedente", {(2024,): N, (2025,): 30.0, (2026,): 190.0})  # the row above is the year before here, by chance
    check(rows, [Y], "Prima su totale", {(2024,): N, (2025,): 30 / 580, (2026,): 190 / 580})
    check(rows, [Y], "Prima e quota", {(2024,): N, (2025,): 30 + 190 / 580, (2026,): 190 + 360 / 580})
    check(rows, [Y], "Prima e cumulato", {(2024,): N, (2025,): 30 - 220.0, (2026,): 190 - 580.0})
    rows = rows_of(world(storage, engine), [Y, "Regione"], ["Prima", "Cumulato", "Quota"])
    check(rows, [Y, "Regione"], "Prima", {(2024, "Nord"): N, (2025, "Nord"): 30.0, (2025, "Sud"): N, (2026, "Nord"): 150.0, (2026, "Sud"): 40.0})


@pytest.mark.parametrize("engine", ENGINES)
def test_it_is_sorted_by_when_it_is_no_window(storage, engine):
    rows = rows_of(world(storage, engine), [Y], ["Ricavi", "Prima"], sort=[{"by": "Prima", "direction": "desc"}])
    assert [r[Y] for r in rows] == [2026, 2025, 2024]  # NULLs last in a descending sort as in an ascending one


# ── semi-additive ────────────────────────────────────────────────────────────
STOCK2 = pl.DataFrame({
    "warehouse": ["A", "B", "A", "B", "B"],
    "day": [D(2023, 12, 31), D(2023, 6, 30), D(2024, 6, 30), D(2024, 3, 31), D(2024, 6, 30)],
    "qty": [4, 6, 12, 5, 7],
})


@pytest.mark.parametrize("engine", ENGINES)
def test_the_year_before_of_a_stock_is_the_stock_of_that_years_last_day_not_the_sum_of_its_days(storage, engine):
    from tests.test_semantic_semi_additive import world as stock_world

    w = stock_world(storage, STOCK2, {"name": "Giacenza prima", "expression": "PREVIOUSYEAR([Giacenza])"},
                    {"name": "Movimenti prima", "expression": "PREVIOUSYEAR([Movimenti])"}, engine=engine)
    rows = w.rows({"measures": ["Giacenza", "Giacenza prima", "Movimenti prima"], "attributes": ["Data.year"]})
    # 2023: the last day with data is 12-31 (A 4); 2024: 06-30 (A 12 + B 7)
    check(rows, ["Data.year"], "Giacenza", {(2023,): 4, (2024,): 19})
    check(rows, ["Data.year"], "Giacenza prima", {(2023,): N, (2024,): 4})
    check(rows, ["Data.year"], "Movimenti prima", {(2023,): N, (2024,): 10})
    rows = w.rows({"measures": ["Giacenza prima"], "attributes": ["Magazzino", "Data.year"]})
    check(rows, ["Magazzino", "Data.year"], "Giacenza prima", {("A", 2023): N, ("B", 2023): N, ("A", 2024): 4, ("B", 2024): 6})


# ── aggregates and the wide table ────────────────────────────────────────────
@pytest.mark.parametrize("engine", ["duckdb", pytest.param("chdb", marks=pytest.mark.skipif(importlib.util.find_spec("chdb") is None, reason="chdb"))])
def test_an_aggregate_answers_the_year_before_when_it_covers_the_main_and_the_moved_branch(storage, engine):
    from tests.test_semantic_aggregates import both, written
    from tests.test_semantic_context_oracle import modelled_aggregates

    w = F.World(storage, engine=engine, model_json={**modelled_aggregates(["Regione", Y, M, "Cliente"]), "measures": model()["measures"]}, sales=SALES)
    offered = written(w)
    q = {"measures": ["Ricavi", "Prima", "Prima media", "Prima per riga", "Prima minimo", "Variazione", "Crescita", "Prima grandi"], "attributes": [Y, M]}
    answer = both(w, offered, q, "g0")
    assert {(r[Y], r[M]): r["Prima"] for r in answer["rows"]} == {(2024, 2): None, (2025, 1): None, (2025, 2): 30.0, (2026, 1): 140.0, (2026, 2): 50.0, (2026, 3): None}
    both(w, offered, {**q, "filters": [year_is(2026, op="=")]}, "g0")
    both(w, offered, {**q, "attributes": [Y, "Regione"], "filters": [year_is(2025, 2026)]}, "g0")
    # a distinct count of the year before is the aggregate's only at its exact grain: the tables answer a coarser one
    both(w, offered, {"measures": ["Prima clienti"], "attributes": [Y]}, None)
    both(w, offered, {"measures": ["Prima clienti"], "attributes": ["Regione", Y, M, "Cliente"]}, "g0")
    # a filter on an attribute the aggregate does not hold: the tables are read
    both(w, offered, {"measures": ["Prima"], "attributes": [Y], "filters": [on_date(">=", "2025-01-01")]}, None)


@pytest.mark.parametrize("engine", ["duckdb"])
def test_an_aggregate_with_the_date_itself_answers_every_level_of_the_year_before(storage, engine):
    from tests.test_semantic_aggregates import both, written
    from tests.test_semantic_context_oracle import modelled_aggregates

    w = F.World(storage, engine=engine, model_json={**modelled_aggregates(["Regione", "Data"]), "measures": model()["measures"]}, sales=SALES)
    offered = written(w)
    for keys in ([Y], [Y, M], [DAY], [WEEK], [Y, QUARTER], ["Data"]):
        both(w, offered, {"measures": ["Ricavi", "Prima", "Variazione"], "attributes": keys}, "g0")
    both(w, offered, {"measures": ["Ricavi", "Prima"], "attributes": [Y], "filters": [on_date("<=", "2026-02-28")]}, "g0")


@pytest.mark.parametrize("engine", ["duckdb"])
def test_the_wide_table_gives_the_same_cells(storage, engine):
    from tests.test_semantic_aggregates import written

    w = F.World(storage, engine=engine, model_json=model(), sales=SALES)
    written(w)
    for q in ({"measures": ["Ricavi", "Prima", "Variazione", "Prima clienti"], "attributes": [Y, "Regione"]},
              {"measures": ["Prima", "Crescita", "Prima e cumulato"], "attributes": [Y, M], "filters": [year_is(2026, op="=")]},
              {"measures": ["Prima"], "attributes": [DAY], "filters": [on_date("<=", "2026-01-31")]}):
        live, flat = w.query(q), w.query(q, flat=w.flat)
        assert len(live["rows"]) == len(flat["rows"]) > 0
        for a, b in zip(live["rows"], flat["rows"]):
            assert a.keys() == b.keys() and all(close(a[k], b[k]) if isinstance(a[k], float) or isinstance(b[k], float) else a[k] == b[k] for k in a), (a, b)


# ── branches: shared, never the cell's own, and reading only what they need ──
def test_every_measure_with_the_year_before_is_one_branch_and_it_is_never_the_cells_own(storage):
    w = world(storage)
    plan = w.compile({"measures": ["Prima", "Prima clienti", "Crescita", "Prima nominata", "Prima diretta", "Prima media"], "attributes": [Y]})["plan"]
    assert len(joins(plan)) == 1  # the year before, however it is asked, is one read
    [j] = joins(plan)
    group = [o for o in j["params"]["right"]["operations"] if o["type"] == "group_by"][0]
    assert {a["func"] for a in group["params"]["aggregations"]} >= {"sum", "n_unique", "mean"}
    plan = w.compile({"measures": ["Prima", "Totale", "Quota"], "attributes": [Y]})["plan"]
    assert len(joins(plan)) == 2  # the year before and the whole


def test_the_year_before_reads_only_the_tables_it_needs(storage):
    m = F.model(measures=[*F.model()["measures"], {"name": "Ricavi prima", "expression": "PREVIOUSYEAR([Ricavi])"}])
    w = F.World(storage, model_json=m)
    q = {"measures": ["Ricavi", "Ricavi prima"], "attributes": ["Data ordine.year"]}
    plan = w.compile(q)["plan"]
    branches = [j for j in joins(plan) if any(o["type"] == "group_by" for o in j["params"]["right"]["operations"])]
    assert len(branches) == 1
    assert [o for o in branches[0]["params"]["right"]["operations"] if o["type"] == "join"] == []  # the date is the facts' own
    rows = w.rows(q)
    assert {r["Data ordine.year"]: r["Ricavi prima"] for r in rows} == {2024: None, 2025: 430.0}  # 2024: 100 + 50 + 200 + 80
    rows = w.rows({"measures": ["Ricavi", "Ricavi prima"], "attributes": ["Regione", "Data ordine.year"]})
    got = {(r["Regione"], r["Data ordine.year"]): (r["Ricavi"], r["Ricavi prima"]) for r in rows}
    assert got == {("Italia", 2024): (230.0, None), ("Francia", 2024): (200.0, None), ("Italia", 2025): (20.0, 230.0),
                   ("Francia", 2025): (None, 200.0), (None, 2025): (50.0, None)}
    plan = w.compile({"measures": ["Ricavi prima"], "attributes": ["Regione", "Data ordine.year"]})["plan"]
    branch = [j for j in joins(plan) if any(o["type"] == "group_by" for o in j["params"]["right"]["operations"])][0]
    assert [o["params"]["right_on"][0].split(".")[0] for o in branch["params"]["right"]["operations"] if o["type"] == "join"] == ["customer", "region"]


def test_a_branch_of_the_year_before_counts_among_the_six_contexts(storage):
    attrs = [{"name": f"A{i}", "table": "sales", "column": "customer"} for i in range(6)]
    attrs.append({"name": "Data", "table": "sales", "column": "date", "dates": True})
    ms = [{"name": "R", "expression": "SUM([sales.amount])"}, {"name": "P", "expression": "PREVIOUSYEAR([R])"}]
    ms += [{"name": f"T{i}", "expression": f'TOTAL([R], "A{i}")'} for i in range(6)]
    m = F.model(tables=[], hierarchies=[], attributes=attrs, measures=ms)
    w = F.World(storage, model_json=m, sales=SALES)
    grain = [*(f"A{i}" for i in range(6)), "Data.year"]
    assert len(joins(w.compile({"measures": ["P", "T0", "T1", "T2", "T3", "T4"], "attributes": grain})["plan"])) == 6
    with pytest.raises(ModelError, match="7 different views of the measures"):
        w.compile({"measures": ["P", *(f"T{i}" for i in range(6))], "attributes": grain})


# ── the refusals, with their sentences ───────────────────────────────────────
def test_a_question_with_no_date_is_refused(storage):
    w = world(storage)
    with pytest.raises(ModelError) as e:
        w.rows({"measures": ["Prima"], "attributes": ["Regione"]})
    assert str(e.value) == ("PREVIOUSYEAR in «Prima» needs a date: group by a level of «Data» (Data.year, Data.month, …) or filter on it; "
                            "this question does neither")
    with pytest.raises(ModelError, match="needs a date"):
        w.rows({"measures": ["Crescita"], "attributes": []})


def test_months_and_quarters_of_every_year_together_are_refused(storage):
    w = world(storage)
    with pytest.raises(ModelError) as e:
        w.rows({"measures": ["Prima"], "attributes": [M]})
    assert str(e.value) == ("PREVIOUSYEAR in «Prima»: this question shows the months of every year together, so there is no year before: "
                            "add «Data.year» to the rows or filter the year")
    with pytest.raises(ModelError, match="shows the quarters of every year together"):
        w.rows({"measures": ["Prima"], "attributes": [QUARTER, "Regione"]})
    # a filter on a month does not tell the year either
    with pytest.raises(ModelError, match="filters the months of every year together"):
        w.rows({"measures": ["Prima"], "attributes": ["Regione"], "filters": [{"attribute": M, "op": "=", "value": 2}]})
    # a filter that does not bound the year does not either
    with pytest.raises(ModelError, match="no year before"):
        w.rows({"measures": ["Prima"], "attributes": [M], "filters": [year_is(2026, op="!=")]})


def test_two_dates_in_one_question_must_be_told_apart(storage):
    attrs = [*model()["attributes"], {"name": "Spedizione", "table": "sales", "column": "date", "dates": True}]
    w = world(storage, attributes=attrs)
    with pytest.raises(ModelError) as e:
        w.rows({"measures": ["Prima"], "attributes": [Y, "Spedizione.year"]})
    assert str(e.value) == ("this question uses «Data» and «Spedizione»: say which one PREVIOUSYEAR follows, as "
                            "PREVIOUSYEAR([Ricavi], \"Data\")")
    # a filter on the other date counts as a use of it
    with pytest.raises(ModelError, match="this question uses «Data» and «Spedizione»"):
        w.rows({"measures": ["Prima"], "attributes": [Y], "filters": [{"attribute": "Spedizione.year", "op": "=", "value": 2026}]})
    # the measure that names the date follows it and is moved by it only
    ms = [*model()["measures"], {"name": "Prima spedita", "expression": 'PREVIOUSYEAR([Ricavi], "Spedizione")'}]
    w = world(storage, attributes=attrs, measures=ms)
    rows = w.rows({"measures": ["Ricavi", "Prima spedita"], "attributes": ["Spedizione.year"]})
    check(rows, ["Spedizione.year"], "Prima spedita", {(2024,): N, (2025,): 30.0, (2026,): 190.0})
    rows = w.rows({"measures": ["Ricavi", "Prima spedita"], "attributes": ["Spedizione.year"], "filters": [{"attribute": "Data.year", "op": "=", "value": 2026}]})
    check(rows, ["Spedizione.year"], "Prima spedita", {(2026,): N})  # the question's filter on «Data» stays: no Spedizione 2025 is in 2026


def test_a_date_time_grouped_by_itself_is_refused(storage):
    frame = SALES.with_columns(pl.col("date").cast(pl.Datetime("us")).alias("ts"))
    attrs = [*model()["attributes"], {"name": "Quando", "table": "sales", "column": "ts", "dates": True}]
    ms = [*model()["measures"], {"name": "Prima quando", "expression": "PREVIOUSYEAR([Ricavi])"}]
    w = F.World(storage, model_json=model(attributes=attrs, measures=ms), sales=frame)
    with pytest.raises(ModelError, match="a date-time grouped by itself: ask its day level"):
        w.rows({"measures": ["Prima quando"], "attributes": ["Quando"]})
    rows = w.rows({"measures": ["Prima quando"], "attributes": ["Quando.day"], "filters": [{"attribute": "Quando.year", "op": "=", "value": 2025}]})
    check(rows, ["Quando.day"], "Prima quando", {(D(2025, 1, 5),): N, (D(2025, 1, 10),): N, (D(2025, 2, 15),): N})


def test_the_year_before_of_a_date_time_filter_moves_the_year_back(storage):
    frame = SALES.with_columns(pl.col("date").cast(pl.Datetime("us")).alias("ts"))
    attrs = [{"name": "Regione", "table": "sales", "column": "region"}, {"name": "Quando", "table": "sales", "column": "ts", "dates": True}]
    ms = [{"name": "Ricavi", "expression": "SUM([sales.amount])"}, {"name": "Prima", "expression": "PREVIOUSYEAR([Ricavi])"}]
    w = F.World(storage, model_json=F.model(tables=[], hierarchies=[], attributes=attrs, measures=ms), sales=frame)
    rows = w.rows({"measures": ["Ricavi", "Prima"], "attributes": ["Quando.year"], "filters": [{"attribute": "Quando", "op": "<=", "value": "2026-01-31T00:00:00"}]})
    check(rows, ["Quando.year"], "Ricavi", {(2024,): 30.0, (2025,): 190.0, (2026,): 120.0})
    check(rows, ["Quando.year"], "Prima", {(2024,): N, (2025,): 30.0, (2026,): 140.0})  # <= 2025-01-31: 100 + 40


def problems(expression: str, **extra) -> list[semcheck.Problem]:
    m = model()
    m["measures"] = [*m["measures"], {"name": "X", "expression": expression}]
    m.update(extra)
    return [p for p in semcheck.check_model(semmodel.parse(m), SCHEMA) if p.path == f"measures[{len(m['measures']) - 1}].expression"]


def message(expression: str, **extra) -> str:
    found = problems(expression, **extra)
    assert len(found) == 1, [p.to_json() for p in found]
    return found[0].message


def test_the_check_of_the_measure():
    assert problems("PREVIOUSYEAR([Ricavi])") == [] and problems('PREVIOUSYEAR([Ricavi], "Data")') == []
    assert problems("[Ricavi] / PREVIOUSYEAR([Ricavi]) - 1") == []
    assert "takes a measure and then the names" in message("PREVIOUSYEAR()")
    assert "takes a measure and then the names" in message('PREVIOUSYEAR([Ricavi], "Data", "Regione")')
    assert "PREVIOUSYEAR takes a measure" in message("PREVIOUSYEAR(1 + 2) + SUM([sales.amount])")
    assert "there is no attribute «Dato» in the model (did you mean «Data»?)" in message('PREVIOUSYEAR([Ricavi], "Dato")')


def test_the_second_argument_is_a_date_attribute_without_a_level():
    assert message('PREVIOUSYEAR([Ricavi], "Data.year")') == \
        'PREVIOUSYEAR follows a date attribute, named without its level: «Data.year» is a level, name «Data»'
    assert "«Regione» is not one: turn «dates» on for it in the model, or name another" in message('PREVIOUSYEAR([Ricavi], "Regione")')
    text = 'PREVIOUSYEAR([Ricavi], "Regione")'
    [p] = problems(text)
    assert (p.pos, p.length) == (text.index('"Regione"'), len('"Regione"'))


def test_a_model_with_no_date_attribute_cannot_use_it():
    no_dates = [{"name": "Regione", "table": "sales", "column": "region"}, {"name": "Data", "table": "sales", "column": "date"}]
    assert message("PREVIOUSYEAR([Ricavi])", attributes=no_dates) == \
        "PREVIOUSYEAR needs a date attribute in the model (an attribute with «dates» on)"


def test_it_is_for_a_measure_one_level_deep_and_never_inside_an_aggregate():
    assert "inside SUM" in message("SUM(PREVIOUSYEAR([Ricavi]))")
    assert "inside PREVIOUSYEAR" in message("PREVIOUSYEAR(TOTAL([Ricavi]))")
    assert "inside TOTAL" in message("TOTAL(PREVIOUSYEAR([Ricavi]))")
    # through a measure's name, after the measures are written out: the share of a change is written with arithmetic around
    assert "only one level is allowed" in message("PERCENT([Variazione])")
    assert "only one level is allowed" in message("PREVIOUSYEAR([Quota])")
    assert problems("[Variazione] / TOTAL([Ricavi])") == []


def test_it_is_not_for_a_calculated_attribute():
    m = model()
    m["attributes"].append({"name": "Cattivo", "table": "sales", "expression": "PREVIOUSYEAR([Ricavi])"})
    found = [p for p in semcheck.check_model(semmodel.parse(m), SCHEMA) if p.path.startswith("attributes[")]
    assert len(found) == 1 and "cannot be written in a calculated attribute, which works on one row" in found[0].message


def test_a_report_refuses_it_in_words():
    with pytest.raises(rex.ExpressionError, match="^PREVIOUSYEAR is only available in a semantic model$"):
        rex.check(rex.parse("PREVIOUSYEAR(SUM([amount]))"), rex.Env(fields={"amount": "Float64"}, aggregates=True))


def test_a_nested_context_function_is_refused_when_the_question_is_asked(storage):
    w = world(storage, measures=[*model()["measures"]])
    with pytest.raises(ModelError, match="only one level is allowed"):
        w.rows({"measures": ["Prima della quota"], "attributes": [Y]})


# ── BigQuery: the text only ──────────────────────────────────────────────────
def test_the_bigquery_chain_compiles_and_its_texts_parse(storage):
    from app.engine.bigquery_ops import to_bigquery_expr

    w = world(storage)
    plan = w.compile({"measures": ["Ricavi", "Prima", "Crescita", "Prima clienti"], "attributes": [Y, DAY], "filters": [
        {"attribute": "Data", "op": "between", "values": ["2025-01-01", "2025-12-31"]}]}, engine="bigquery")["plan"]

    def texts(ops):
        for o in ops:
            if o["type"] == "compute":
                yield from (c["expr"] for c in o["params"]["columns"])
            if o["type"] == "join":
                yield from texts(o["params"]["right"]["operations"])

    found = list(texts(plan["operations"]))
    assert found and len(joins(plan)) == 1
    for t in found:
        sqlglot.parse_one(f"SELECT {to_bigquery_expr(t)} FROM t", read="bigquery")
    # the filter's values moved back are in the branch, as constants
    [j] = joins(plan)
    moved = [o["params"]["value"] for o in j["params"]["right"]["operations"] if o["type"] == "filter" and o["params"].get("operator") == "between"]
    assert moved == [["2024-01-01", "2024-12-31"]]


# ── the decisions of the review: open filters, weeks and days, the 29th by operator, derived years, two dates ────
def one_per_year(storage, engine="duckdb"):
    frame = pl.DataFrame({"id": [1, 2, 3], "date": [D(2024, 1, 10), D(2025, 1, 10), D(2026, 1, 10)], "region": ["Nord"] * 3,
                          "customer": ["c1"] * 3, "amount": [100.0, 10.0, 1.0]})
    return world(storage, engine, sales=frame)


@pytest.mark.parametrize("engine", ENGINES)
def test_a_filter_open_at_the_top_does_not_tell_the_year_when_the_rows_do_not_either(storage, engine):
    """`Data >= 2026-01-01` moved back is `>= 2025-01-01`, whose end is open: 2026 would come in as the year before. Refused."""
    w = one_per_year(storage, engine)
    for attrs, flt in [([M], on_date(">=", "2026-01-01")), ([M], {"attribute": Y, "op": ">=", "value": 2025}), ([], {"attribute": Y, "op": ">=", "value": 2026}),
                       (["Regione"], on_date(">=", "2026-01-01")), ([M], on_date(">", "2025-12-31")), ([M], {"attribute": Y, "op": "<=", "value": 2025}),
                       (["Regione"], {"attribute": DAY, "op": ">=", "value": "2026-01-01"}), (["Regione"], {"attribute": WEEK, "op": "<", "value": "2026-01-01"})]:
        with pytest.raises(ModelError) as e:
            w.rows({"measures": ["Prima"], "attributes": attrs, "filters": [flt]})
        assert str(e.value) == (f"PREVIOUSYEAR in «Prima»: this question filters «Data» with a start or an end only, and shows no year, day or week: "
                                "close the period (a start and an end, or =, in, between) or add «Data.year» to the rows"), (attrs, flt)


@pytest.mark.parametrize("engine", ENGINES)
def test_a_closed_filter_tells_the_year_and_with_the_year_in_the_rows_an_open_one_is_right(storage, engine):
    w = one_per_year(storage, engine)
    # between, or a start AND an end (even on two levels), with the months only in the rows
    for flts, want in [([on_date("between", "2026-01-01", "2026-12-31")], {(1,): 10.0}),
                       ([on_date(">=", "2025-01-01"), on_date("<=", "2026-12-31")], {(1,): 110.0}),
                       ([on_date(">", "2024-12-31"), {"attribute": Y, "op": "<", "value": 2027}], {(1,): 110.0})]:
        rows = w.rows({"measures": ["Prima"], "attributes": [M], "filters": flts})
        check(rows, [M], "Prima", want)
    rows = w.rows({"measures": ["Ricavi", "Prima"], "attributes": [M], "filters": [on_date("between", "2026-01-01", "2026-12-31")]})
    check(rows, [M], "Ricavi", {(1,): 1.0})
    rows = w.rows({"measures": ["Ricavi", "Prima"], "attributes": [Y], "filters": [{"attribute": Y, "op": ">=", "value": 2025}]})
    check(rows, [Y], "Prima", {(2025,): 100.0, (2026,): 10.0})  # the year is in the rows: the open end is the cell's own
    rows = w.rows({"measures": ["Prima"], "attributes": [DAY], "filters": [on_date(">=", "2026-01-01")]})
    check(rows, [DAY], "Prima", {(D(2026, 1, 10),): 10.0})  # the day itself is in the rows: >= 2025-01-01 reaches 2025-01-10


WEEKS = pl.DataFrame({
    "id": [1, 2, 3, 4, 5, 6, 7], "date": [D(2025, 1, 5), D(2025, 1, 6), D(2025, 3, 1), D(2025, 3, 2), D(2026, 1, 5), D(2026, 2, 28), D(2026, 3, 1)],
    "region": ["Nord"] * 7, "customer": ["c1"] * 7, "amount": [10.0, 20.0, 30.0, 40.0, 1.0, 2.0, 3.0],
})


@pytest.mark.parametrize("engine", ENGINES)
def test_a_week_with_a_day_or_the_date_is_refused_and_with_a_year_it_is_right(storage, engine):
    w = world(storage, engine, sales=WEEKS)
    want = ("PREVIOUSYEAR in «Prima»: this question uses the week of «Data» together with its days or its date: a week goes back 364 days "
            "and a day to the same day a year before, so the two would not agree: ask by week only, or by day only")
    for attrs, flt in [([DAY], {"attribute": WEEK, "op": "=", "value": "2026-01-05"}), ([WEEK], on_date("between", "2026-01-05", "2026-03-01")),
                       ([WEEK, DAY], year_is(2026, op="=")), (["Data", WEEK], year_is(2026, op="=")),
                       ([Y], {"attribute": WEEK, "op": "=", "value": "2026-01-05"})]:
        flts = [flt] if attrs != [Y] else [flt, on_date("=", "2026-01-05")]
        with pytest.raises(ModelError) as e:
            w.rows({"measures": ["Prima"], "attributes": attrs, "filters": flts})
        assert str(e.value) == want, (attrs, flt)
    # a week with the year in the rows or filtered: week 2026-01-05 goes back to 2025-01-06 (20), 2026-02-23 to 2025-02-24 (30 + 40)
    rows = rows_of(w, [WEEK], ["Ricavi", "Prima"], filters=[year_is(2026, op="=")])
    check(rows, [WEEK], "Ricavi", {(D(2026, 1, 5),): 1.0, (D(2026, 2, 23),): 5.0})
    check(rows, [WEEK], "Prima", {(D(2026, 1, 5),): 20.0, (D(2026, 2, 23),): 70.0})
    rows = rows_of(w, [Y, WEEK], ["Prima"])
    check(rows, [Y, WEEK], "Prima", {(2025, D(2024, 12, 30)): N, (2025, D(2025, 1, 6)): N, (2025, D(2025, 2, 24)): N, (2026, D(2026, 1, 5)): 20.0,
                                     (2026, D(2026, 2, 23)): 70.0})
    rows = rows_of(w, [WEEK, M], ["Prima"], filters=[year_is(2026, op="=")])
    check(rows, [WEEK, M], "Prima", {(D(2026, 1, 5), 1): 20.0, (D(2026, 2, 23), 2): N, (D(2026, 2, 23), 3): 70.0})


FEB = pl.DataFrame({
    "id": [1, 2, 3, 4], "date": [D(2023, 2, 28), D(2023, 3, 1), D(2024, 2, 29), D(2024, 3, 1)], "region": ["Nord"] * 4,
    "customer": ["c1"] * 4, "amount": [10.0, 20.0, 1.0, 2.0],
})


@pytest.mark.parametrize("engine", ENGINES)
def test_the_29th_of_february_goes_where_each_operator_keeps_its_meaning(storage, engine):
    """2023 has no 29th: `< 29 Feb` is «until 28 Feb» (< 1 March), `>= 29 Feb` is «from 1 March», `<=`, `=`, `in`, `>` and the end of a
    `between` go to the 28th, `!=` and `not_in` have no day to leave out."""
    w = world(storage, engine, sales=FEB)
    rows = rows_of(w, [Y], ["Ricavi", "Prima"], filters=[on_date("<", "2024-02-29")])
    check(rows, [Y], "Ricavi", {(2023,): 30.0})
    check(rows, [Y], "Prima", {(2023,): N})  # no row of 2022: the year before of 2023 is empty
    rows = rows_of(w, [Y], ["Ricavi", "Prima"], filters=[on_date(">=", "2024-02-29")])
    check(rows, [Y], "Ricavi", {(2024,): 3.0})
    check(rows, [Y], "Prima", {(2024,): 20.0})  # >= 2023-03-01: the 28th of February 2023 stays out
    rows = rows_of(w, [Y], ["Ricavi", "Prima"], filters=[on_date("<=", "2024-02-29")])
    check(rows, [Y], "Ricavi", {(2023,): 30.0, (2024,): 1.0})
    check(rows, [Y], "Prima", {(2023,): N, (2024,): 10.0})  # <= 2023-02-28
    rows = rows_of(w, [Y], ["Ricavi", "Prima"], filters=[on_date(">", "2024-02-29")])
    check(rows, [Y], "Prima", {(2024,): 20.0})  # > 2023-02-28
    rows = rows_of(w, [Y], ["Ricavi", "Prima"], filters=[on_date("=", "2024-02-29")])
    check(rows, [Y], "Ricavi", {(2024,): 1.0})
    check(rows, [Y], "Prima", {(2024,): 10.0})  # = 2023-02-28
    rows = rows_of(w, [Y], ["Ricavi", "Prima"], filters=[on_date("in", "2024-02-29", "2024-03-01")])
    check(rows, [Y], "Prima", {(2024,): 30.0})
    rows = rows_of(w, [Y], ["Ricavi", "Prima"], filters=[on_date("between", "2024-02-01", "2024-02-29")])
    check(rows, [Y], "Prima", {(2024,): 10.0})  # [2023-02-01, 2023-02-28]
    rows = rows_of(w, [Y], ["Ricavi", "Prima"], filters=[on_date("between", "2024-02-29", "2024-03-01")])
    check(rows, [Y], "Ricavi", {(2024,): 3.0})
    check(rows, [Y], "Prima", {(2024,): 20.0})  # [2023-03-01, 2023-03-01]
    for flt in (on_date("!=", "2024-02-29"), {"attribute": "Data", "op": "not_in", "values": ["2024-02-29"]}):
        rows = rows_of(w, [Y], ["Ricavi", "Prima"], filters=[flt])
        check(rows, [Y], "Ricavi", {(2023,): 30.0, (2024,): 2.0})
        check(rows, [Y], "Prima", {(2023,): N, (2024,): 30.0})  # nothing to leave out a year before: the filter goes
    rows = rows_of(w, [Y], ["Ricavi", "Prima"], filters=[{"attribute": "Data", "op": "not_in", "values": ["2024-02-29", "2025-03-01"]}])
    check(rows, [Y], "Prima", {(2023,): N, (2024,): 30.0})  # not in (2024-03-01): the 29th is not turned into the 28th


@pytest.mark.parametrize("engine", ENGINES)
def test_a_filter_on_the_months_of_the_29th_with_the_year_in_the_rows(storage, engine):
    rows = rows_of(world(storage, engine, sales=FEB), [Y, M], ["Ricavi", "Prima"], filters=[on_date("<", "2024-02-29"), year_is(2024, op="=")])
    assert rows == []  # 2024 has no row before the 29th; nothing is invented from the year before
    rows = rows_of(world(storage, engine, sales=FEB), [Y, M], ["Ricavi", "Prima"], filters=[on_date(">=", "2024-02-29"), year_is(2024, op="=")])
    check(rows, [Y, M], "Prima", {(2024, 2): N, (2024, 3): 20.0})


@pytest.mark.parametrize("engine", ENGINES)
def test_a_year_derived_from_the_date_is_not_moved_and_the_answer_says_so(storage, engine):
    frame = pl.DataFrame({"id": [1, 2], "date": [D(2025, 5, 1), D(2026, 5, 1)], "region": ["Nord"] * 2, "customer": ["c1"] * 2, "amount": [10.0, 1.0]})
    attrs = [*model()["attributes"], {"name": "Anno", "table": "sales", "expression": "YEAR([sales.date])"}]
    w = world(storage, engine, sales=frame, attributes=attrs)
    answer = w.query({"measures": ["Ricavi", "Prima"], "attributes": [Y], "filters": [{"attribute": "Anno", "op": "=", "value": 2026}]})
    check(answer["rows"], [Y], "Ricavi", {(2026,): 1.0})
    check(answer["rows"], [Y], "Prima", {(2026,): N})  # the filter stayed on 2026: nothing there a year before
    [warn] = [x for x in answer["warnings"] if x["code"] == "previous_year_filter_not_moved"]
    assert "«Anno»" in warn["message"] and "Filter on «Data.year»" in warn["message"]
    # no warning for a filter on another attribute of the table, for the date's own levels, or when the measure has no PREVIOUSYEAR
    for q in ({"measures": ["Prima"], "attributes": [Y], "filters": [{"attribute": "Regione", "op": "=", "value": "Nord"}]},
              {"measures": ["Prima"], "attributes": [Y], "filters": [year_is(2026, op="=")]},
              {"measures": ["Ricavi"], "attributes": [Y], "filters": [{"attribute": "Anno", "op": "=", "value": 2026}]}):
        assert not [x for x in w.query(q)["warnings"] if x["code"] == "previous_year_filter_not_moved"], q


def test_a_date_that_is_only_asked_not_empty_is_not_a_second_date(storage):
    o = [D(2024, 5, 1), D(2025, 5, 1), D(2025, 5, 2), D(2026, 5, 1)]
    frame = pl.DataFrame({"id": [1, 2, 3, 4], "date": o, "ship": [D(2024, 6, 1), D(2025, 6, 1), D(2026, 1, 2), D(2026, 6, 1)],
                          "region": ["N"] * 4, "customer": ["c"] * 4, "amount": [1.0, 10.0, 100.0, 1000.0]})
    attrs = [*model()["attributes"], {"name": "Sp", "table": "sales", "column": "ship", "dates": True}]
    w = world(storage, sales=frame, attributes=attrs)
    for flt in ({"attribute": "Sp", "op": "not_null"}, {"attribute": "Sp.month", "op": "=", "value": 6}, {"attribute": "Sp", "op": "!=", "value": "2026-01-02"}):
        rows = rows_of(w, [Y], ["Ricavi", "Prima"], filters=[flt])
        assert len(rows) >= 1
        if flt["op"] == "not_null":
            check(rows, [Y], "Prima", {(2024,): N, (2025,): 1.0, (2026,): 110.0})
    # a filter that fixes a year on the other date is a second date
    with pytest.raises(ModelError, match="this question uses «Data» and «Sp»"):
        w.rows({"measures": ["Prima"], "attributes": [Y], "filters": [{"attribute": "Sp.year", "op": "=", "value": 2026}]})


@pytest.mark.parametrize("engine", ENGINES)
def test_a_float_key_is_partitioned_as_it_is_off_bigquery(storage, engine):
    """DuckDB tells 0.0 from -0.0 by their text: a float key goes by its text on BigQuery only."""
    frame = pl.DataFrame({"id": [1, 2, 3], "date": [D(2025, 1, 1)] * 3, "region": ["Nord", "Sud", "Nord"], "customer": ["c"] * 3,
                          "price": [0.0, -0.0, 5.0], "amount": [5.0, 6.0, 7.0]})
    ms = [{"name": "S", "expression": "SUM([sales.amount])"}, {"name": "C", "expression": 'RUNNING([S], "Prezzo")'}]
    m = F.model(tables=[], hierarchies=[], attributes=[{"name": "Regione", "table": "sales", "column": "region"},
                                                       {"name": "Prezzo", "table": "sales", "column": "price"}], measures=ms)
    w = F.World(storage, engine=engine, model_json=m, sales=frame)
    rows = w.rows({"measures": ["S", "C"], "attributes": ["Prezzo", "Regione"]})
    got = {r["Regione"]: r["C"] for r in rows if r["Prezzo"] == 0}
    assert got == {"Nord": 5.0, "Sud": 11.0}  # 0.0 and -0.0 are one partition: Nord 5, then Sud 5 + 6
    def texts(target):
        plan = w.compile({"measures": ["C"], "attributes": ["Prezzo", "Regione"]}, engine=target)["plan"]
        return " ".join(c["expr"] for o in plan["operations"] if o["type"] == "compute" for c in o["params"]["columns"])
    assert "__tab_k" not in texts(engine) and "__tab_k" in texts("bigquery")


# ── an attribute made from the date next to the date's levels ────────────────
WEEKDAYS = pl.DataFrame({"id": [1, 2, 3, 4], "date": [D(2025, 1, 10), D(2025, 3, 2), D(2026, 3, 2), D(2026, 3, 3)], "region": ["Nord"] * 4,
                         "customer": ["c"] * 4, "amount": [5.0, 100.0, 1.0, 2.0]})
WEEKDAY = {"name": "Giorno sett", "table": "sales", "expression": "WEEKDAY([sales.date])"}
PERIOD = {"name": "Periodo", "table": "sales", "expression": 'TEXT(YEAR([sales.date])) & "-" & TEXT(MONTH([sales.date]))'}
Y26 = {"attribute": Y, "op": "=", "value": 2026}


@pytest.mark.parametrize("engine", ENGINES)
def test_an_attribute_whose_value_changes_between_the_years_is_no_key_of_the_year_before(storage, engine):
    """2026-03-02 and 2025-03-02 are not the same weekday: the cell has the revenue of its own day a year before, whatever the weekday says."""
    w = world(storage, engine, sales=WEEKDAYS, attributes=[*model()["attributes"], WEEKDAY, PERIOD])
    rows = rows_of(w, [DAY, "Giorno sett"], ["Ricavi", "Prima"], filters=[Y26])
    assert len(rows) == 2
    assert {r[DAY]: r["Prima"] for r in rows} == {D(2026, 3, 2): 100.0, D(2026, 3, 3): None}  # 2025-03-03 has no row
    assert {r[DAY]: r["Ricavi"] for r in rows} == {D(2026, 3, 2): 1.0, D(2026, 3, 3): 2.0}
    # the label of the period next to the day: 2026-3 against 2025-3 is the same month, whatever the text says
    rows = rows_of(w, [DAY, "Periodo"], ["Prima"], filters=[Y26])
    assert {r[DAY]: r["Prima"] for r in rows} == {D(2026, 3, 2): 100.0, D(2026, 3, 3): None}
    # with no day the label stays a key (the month's cell meets the label of the year before, which is another): empty, and said
    answer = w.query({"measures": ["Prima"], "attributes": [Y, M, "Periodo"], "filters": [Y26]})
    check(answer["rows"], [Y, M, "Periodo"], "Prima", {(2026, 3, "2026-3"): None})
    assert [x for x in answer["warnings"] if x["code"] == "previous_year_period_is_the_attribute"]
    answer = w.query({"measures": ["Prima"], "attributes": [Y, "Periodo"], "filters": [Y26]})
    assert [x for x in answer["warnings"] if x["code"] == "previous_year_period_is_the_attribute"]


WEEKDAYS2 = pl.DataFrame({"id": [1, 2, 3, 4, 5], "date": [D(2025, 3, 2), D(2025, 3, 3), D(2025, 3, 4), D(2026, 3, 2), D(2026, 3, 3)],
                          "region": ["Nord"] * 5, "customer": ["c"] * 5, "amount": [100.0, 7.0, 9.0, 1.0, 2.0]})  # Sun Mon Tue / Mon Tue


@pytest.mark.parametrize("engine", ENGINES)
def test_a_weekday_next_to_the_month_or_the_week_keeps_its_weekday_of_the_year_before(storage, engine):
    """«March 2026, Monday» is compared with the Mondays of March 2025 (7), not with the whole month; the same with the week, whose
    364 days keep the weekday."""
    w = world(storage, engine, sales=WEEKDAYS2, attributes=[*model()["attributes"], WEEKDAY])
    for keys in ([Y, M, "Giorno sett"], [Y, WEEK, "Giorno sett"]):
        rows = rows_of(w, keys, ["Ricavi", "Prima"], filters=[Y26])
        assert len(rows) == 2
        assert {r["Ricavi"]: r["Prima"] for r in rows} == {1.0: 7.0, 2.0: 9.0}, keys
    # next to the day itself the weekday is no key: each day has its own day of the year before
    rows = rows_of(w, [DAY, "Giorno sett"], ["Ricavi", "Prima"], filters=[Y26])
    assert {r["Ricavi"]: r["Prima"] for r in rows} == {1.0: 100.0, 2.0: 7.0}


CHANNEL_MODEL = {
    "tables": [{"alias": "orders", "datasource_id": 2, "join": {"from": "sales", "on": [["order_id", "id"]]}}],
    "attributes": [{"name": "Data ordine", "table": "orders", "column": "day", "dates": True}, {"name": "Canale", "table": "orders", "column": "channel"}],
    "hierarchies": [], "measures": [{"name": "Ricavi", "expression": "SUM([sales.amount])"}, {"name": "Prima", "expression": "PREVIOUSYEAR([Ricavi])"}]}


@pytest.mark.parametrize("engine", ENGINES)
def test_an_attribute_of_the_dates_own_table_stays_a_key_of_the_year_before(storage, engine):
    """A header table carries the date and the channel: the channel is not made from the date, each channel has its own year before."""
    lines = pl.DataFrame({"id": [1, 2, 3, 4], "order_id": [1, 2, 3, 4], "amount": [10.0, 20.0, 1.0, 2.0]})
    orders = pl.DataFrame({"id": [1, 2, 3, 4], "day": [D(2025, 3, 5), D(2025, 3, 10), D(2026, 3, 2), D(2026, 3, 9)],
                           "channel": ["Web", "Shop", "Web", "Shop"]})
    w = F.World(storage, engine=engine, model_json=F.model(**CHANNEL_MODEL), sales=lines, orders=orders)
    for keys in (["Data ordine.year", "Data ordine.month", "Canale"], ["Data ordine.year", "Data ordine.month", "Data ordine.day", "Canale"]):
        rows = w.rows({"measures": ["Ricavi", "Prima"], "attributes": keys, "filters": [{"attribute": "Data ordine.year", "op": "=", "value": 2026}]})
        want = {"Web": 10.0, "Shop": 20.0} if len(keys) == 3 else {"Web": None, "Shop": None}  # a day has no day a year before here
        assert {r["Canale"]: r["Prima"] for r in rows} == want, keys


@pytest.mark.parametrize("engine", ENGINES)
def test_running_previous_and_ytd_with_an_attribute_made_from_the_date_in_the_rows(storage, engine):
    extra = {"Cumulato": "RUNNING([Ricavi])", "Precedente": "PREVIOUS([Ricavi])", "Anno a oggi": "YTD([Ricavi])"}
    attrs = [*model()["attributes"], WEEKDAY]
    ms = [{"name": k, "expression": v} for k, v in {**MEASURES, **extra}.items()]
    w = F.World(storage, engine=engine, model_json=base_model(attributes=attrs, measures=ms), sales=WEEKDAYS)
    rows = rows_of(w, [DAY, "Giorno sett"], ["Cumulato", "Precedente", "Anno a oggi"], filters=[Y26])
    by = {r[DAY]: r for r in rows}
    # RUNNING and PREVIOUS go by the other keys: an attribute next to the day (the weekday) is one of them by design, so each weekday
    # has a row of its own to accumulate; only the year to date follows the date's own period across the weekdays
    assert by[D(2026, 3, 2)]["Cumulato"] == 1.0 and by[D(2026, 3, 3)]["Cumulato"] == 2.0
    assert by[D(2026, 3, 2)]["Precedente"] is None and by[D(2026, 3, 3)]["Precedente"] is None
    assert by[D(2026, 3, 2)]["Anno a oggi"] == 1.0 and by[D(2026, 3, 3)]["Anno a oggi"] == 3.0


DELIVERY = pl.DataFrame({"id": [1, 2, 3, 4], "date": [D(2025, 3, 2), D(2025, 3, 2), D(2026, 3, 2), D(2026, 3, 2)], "region": ["Nord", "Sud", "Nord", "Sud"],
                         "customer": ["c"] * 4, "amount": [100.0, 40.0, 1.0, 2.0], "ship": [D(2025, 3, 5), D(2025, 3, 3), D(2026, 3, 5), D(2026, 3, 3)]})
DELIVERY_DAYS = {"name": "Giorni di consegna", "table": "sales", "expression": 'DATEDIFF("d", [sales.date], [sales.ship])'}
MISTO = {"name": "Misto", "table": "sales", "expression": 'IF([sales.date] > DATE(2000, 1, 1), [sales.region], "x")'}


@pytest.mark.parametrize("engine", ENGINES)
def test_an_expression_that_reads_more_than_the_date_is_a_key_next_to_the_day(storage, engine):
    """The days of delivery and the mixed IF read another column besides the date: each cell has its own value a year before."""
    w = world(storage, engine, sales=DELIVERY, attributes=[*model()["attributes"], DELIVERY_DAYS, MISTO])
    rows = rows_of(w, [DAY, "Giorni di consegna"], ["Ricavi", "Prima"], filters=[Y26])
    assert {r["Giorni di consegna"]: (r["Ricavi"], r["Prima"]) for r in rows} == {3: (1.0, 100.0), 1: (2.0, 40.0)}
    rows = rows_of(w, [DAY, "Misto"], ["Ricavi", "Prima"], filters=[Y26])
    assert {r["Misto"]: (r["Ricavi"], r["Prima"]) for r in rows} == {"Nord": (1.0, 100.0), "Sud": (2.0, 40.0)}


@pytest.mark.parametrize("engine", ENGINES)
def test_a_date_that_reads_two_columns_leaves_every_attribute_a_key(storage, engine):
    """When the date is itself an expression over two columns, an attribute that reads the same two columns (the days of a delivery) is no
    function of the date alone: it stays a key next to the day."""
    date = {"name": "Data", "table": "sales", "expression": "IF([sales.ship] > [sales.date], [sales.date], [sales.ship])", "dates": True}
    attrs = [*(a for a in model()["attributes"] if a["name"] != "Data"), date, DELIVERY_DAYS]
    w = world(storage, engine, sales=DELIVERY, attributes=attrs)
    rows = rows_of(w, [DAY, "Giorni di consegna"], ["Ricavi", "Prima"], filters=[Y26])
    assert {r["Giorni di consegna"]: (r["Ricavi"], r["Prima"]) for r in rows} == {3: (1.0, 100.0), 1: (2.0, 40.0)}


HOURS = pl.DataFrame({"id": [1, 2, 3, 4], "date": [dt.datetime(2025, 3, 2, 9), dt.datetime(2025, 3, 2, 15), dt.datetime(2026, 3, 2, 9), dt.datetime(2026, 3, 2, 15)],
                      "region": ["Nord"] * 4, "customer": ["c"] * 4, "amount": [100.0, 40.0, 1.0, 2.0]})


@pytest.mark.parametrize("engine", ENGINES)
def test_an_attribute_finer_than_the_day_is_a_key_next_to_the_day(storage, engine):
    """The date is a date-time and the attribute is its own value (the hour): the same day a year before has other hours, so the hour stays a
    key and is never answered with the whole day repeated."""
    w = world(storage, engine, sales=HOURS, attributes=[*model()["attributes"], {"name": "Istante", "table": "sales", "expression": "[sales.date]"}])
    rows = rows_of(w, [DAY, "Istante"], ["Ricavi", "Prima"], filters=[Y26])
    assert sorted((r["Ricavi"], r["Prima"]) for r in rows) == [(1.0, None), (2.0, None)]


@pytest.mark.parametrize("engine", ENGINES)
def test_a_calendar_that_is_a_bridge_is_no_calendar_of_the_day(storage, engine):
    """A table joined by the date's column that holds many rows for a date is a bridge, not a calendar: its label stays a key next to the day."""
    cal = pl.DataFrame({"d": [D(2025, 3, 2), D(2026, 3, 2), D(2026, 3, 3)], "label": ["2025", "2026", "2026"]})
    m = F.model(tables=[{"alias": "cal", "datasource_id": 2, "join": {"from": "sales", "on": [["date", "d"]], "many": True}}], hierarchies=[],
                measures=[{"name": "Ricavi", "expression": "SUM([sales.amount])"}, {"name": "Prima", "expression": "PREVIOUSYEAR([Ricavi])"}],
                attributes=[{"name": "Data", "table": "cal", "column": "d", "dates": True}, {"name": "Etichetta", "table": "cal", "column": "label"}])
    w = F.World(storage, engine=engine, model_json=m, sales=WEEKDAYS, cal=cal)
    rows = rows_of(w, [DAY, "Etichetta"], ["Ricavi", "Prima"], filters=[Y26])
    assert {r[DAY]: r["Prima"] for r in rows} == {D(2026, 3, 2): None, D(2026, 3, 3): None}  # the label of 2025 is not the label of 2026


@pytest.mark.parametrize("engine", ENGINES)
def test_a_column_of_the_calendar_the_facts_date_joins_follows_the_day(storage, engine):
    """The date is the facts' own and a calendar is joined from them by it (one row for each date): its weekday column is the date's, so next
    to the day each cell has the revenue of its own day a year before, whatever the weekday says (2026-03-02 is a Monday, 2025-03-02 a Sunday)."""
    cal = pl.DataFrame({"d": [D(2025, 1, 10), D(2025, 3, 2), D(2026, 3, 2), D(2026, 3, 3)], "wd": ["Fri", "Sun", "Mon", "Tue"]})
    m = model(tables=[{"alias": "cal", "datasource_id": 2, "join": {"from": "sales", "on": [["date", "d"]]}}],
              attributes=[*model()["attributes"], {"name": "Giorno cal", "table": "cal", "column": "wd"}])
    w = F.World(storage, engine=engine, model_json=m, sales=WEEKDAYS, cal=cal)
    rows = rows_of(w, [DAY, "Giorno cal"], ["Ricavi", "Prima"], filters=[Y26])
    assert {r[DAY]: (r["Ricavi"], r["Prima"]) for r in rows} == {D(2026, 3, 2): (1.0, 100.0), D(2026, 3, 3): (2.0, None)}
