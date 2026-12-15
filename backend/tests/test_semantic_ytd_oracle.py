"""YTD against a hand-made oracle (docs/specs/semantic-measures-context.md, «Tests»).

The facts are the eight rows of the spec's table (the same as test_semantic_context_oracle.py), and a few small tables for the
quarters, the days, the NULLs; every expected value is written here as a literal, worked out by hand. The same questions are asked of
DuckDB, chDB and, with CLICKHOUSE_TEST_HOST, an external ClickHouse server; BigQuery is tested as text.

    #  date        region customer amount        by month (all regions)
    1  2024-02-29  Nord   c1       30            2024  Feb 30
    2  2025-01-10  Nord   c1      100            2025  Jan 140 (100 + 40)  Feb 50
    3  2025-02-15  Nord   c2       50            2026  Jan 120  Feb 140 (80 + 60)  Mar 100
    4  2025-01-05  Sud    c4       40
    5  2026-01-20  Nord   c1      120            the year to date: 2024 Feb 30   2025 Jan 140 Feb 190   2026 Jan 120 Feb 260 Mar 360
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
from tests.test_semantic_context_oracle import (ENGINES, SALES, SCHEMA, Y, M, N, ask, cells, check, close, joins, ruled)
from tests.test_semantic_context_oracle import model as base_model

D = dt.date
DAY, QUARTER, WEEK = "Data.day", "Data.quarter", "Data.week"
MEASURES = {
    "Ricavi": "SUM([sales.amount])", "Clienti": "COUNTDISTINCT([sales.customer])", "Media": "AVG([sales.amount])",
    "Righe": "COUNT()", "Minimo": "MIN([sales.amount])", "Massimo": "MAX([sales.amount])",
    "Grandi": "SUMIF([sales.amount] > 90, [sales.amount])", "Per riga": "[Ricavi] / [Righe]",
    "Da inizio anno": "YTD([Ricavi])", "Da inizio anno clienti": "YTD([Clienti])", "Da inizio anno media": "YTD([Media])",
    "Da inizio anno righe": "YTD([Righe])", "Da inizio anno minimo": "YTD([Minimo])", "Da inizio anno massimo": "YTD([Massimo])",
    "Da inizio anno grandi": "YTD([Grandi])", "Da inizio anno per riga": "YTD([Per riga])",
    "Da inizio anno nominata": 'YTD([Ricavi], "Data")', "Da inizio anno diretta": "YTD(SUM([sales.amount]))",
    "Da inizio anno quota": "YTD([Ricavi]) / [Ricavi]", "Totale": "TOTAL([Ricavi])", "Quota": "PERCENT([Ricavi])",
    "Cumulato": "RUNNING([Ricavi])", "Prima": "PREVIOUSYEAR([Ricavi])", "Da inizio anno e totale": "YTD([Ricavi]) / TOTAL([Ricavi])",
    "Da inizio anno e prima": "YTD([Ricavi]) - PREVIOUSYEAR([Ricavi])",
    "Quota dell'accumulo": "PERCENT([Da inizio anno quota])", "Prima dell'accumulo": "PREVIOUSYEAR([Da inizio anno])",
}
LIVE = [k for k in MEASURES if k not in ("Quota dell'accumulo", "Prima dell'accumulo")]
YTD_NAMES = [k for k in MEASURES if k.startswith("Da inizio anno") and k not in ("Da inizio anno quota",)]


def model(**changes) -> dict:
    return base_model(**{"measures": [{"name": k, "expression": v} for k, v in MEASURES.items()], **changes})


def world(storage, engine="duckdb", sales=SALES, **changes) -> F.World:
    return F.World(storage, engine=engine, model_json=model(**changes), sales=sales)


def rows_of(w: F.World, keys: list[str], measures: list[str], **q) -> list[dict]:
    return w.rows({"measures": measures, "attributes": keys, **q})


def year_is(*values, op="in") -> dict:
    return {"attribute": Y, "op": op, "values": list(values)}


def on_date(op, *v, attribute="Data") -> dict:
    return {"attribute": attribute, "op": op, **({"values": list(v)} if op in ("in", "between") else {"value": v[0]})}


YM = [Y, M]
YTD = "Da inizio anno"


# ── the oracle: the spec's example ───────────────────────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_by_year_and_month_the_year_to_date_adds_up_from_january(storage, engine):
    w = world(storage, engine)
    rows = rows_of(w, YM, ["Ricavi", YTD], filters=[year_is(2026, op="=")])
    check(rows, YM, "Ricavi", {(2026, 1): 120.0, (2026, 2): 140.0, (2026, 3): 100.0})
    check(rows, YM, YTD, {(2026, 1): 120.0, (2026, 2): 260.0, (2026, 3): 360.0})
    # the filter on the month is not applied to the accumulation: March's year to date still starts in January
    rows = rows_of(w, YM, ["Ricavi", YTD], filters=[year_is(2026, op="="), {"attribute": M, "op": "=", "value": 3}])
    check(rows, YM, "Ricavi", {(2026, 3): 100.0})
    check(rows, YM, YTD, {(2026, 3): 360.0})
    rows = rows_of(w, YM, [YTD], filters=[year_is(2026, op="="), {"attribute": M, "op": "in", "values": [2, 3]}])
    check(rows, YM, YTD, {(2026, 2): 260.0, (2026, 3): 360.0})


@pytest.mark.parametrize("engine", ENGINES)
def test_the_year_restarts_the_accumulation_and_a_month_with_no_rows_adds_nothing(storage, engine):
    rows = rows_of(world(storage, engine), YM, ["Ricavi", YTD, "Da inizio anno nominata", "Da inizio anno diretta"])
    want = {(2024, 2): 30.0, (2025, 1): 140.0, (2025, 2): 190.0, (2026, 1): 120.0, (2026, 2): 260.0, (2026, 3): 360.0}
    for name in (YTD, "Da inizio anno nominata", "Da inizio anno diretta"):
        check(rows, YM, name, want)
    # March 2025 has no row: it is no cell, and 2025's total stays at February's
    assert (2025, 3) not in cells(rows, YM, YTD)


@pytest.mark.parametrize("engine", ENGINES)
def test_every_kind_of_measure_accumulates_its_parts(storage, engine):
    f = [year_is(2026, op="=")]
    rows = rows_of(world(storage, engine), YM, ["Da inizio anno media", "Da inizio anno righe", "Da inizio anno minimo", "Da inizio anno massimo",
                                                "Da inizio anno grandi", "Da inizio anno per riga"], filters=f)
    # the average is the sum over the count of the parts, not an average of averages: 120 / 1, 260 / 3, 360 / 4
    check(rows, YM, "Da inizio anno media", {(2026, 1): 120.0, (2026, 2): 260 / 3, (2026, 3): 90.0})
    check(rows, YM, "Da inizio anno righe", {(2026, 1): 1, (2026, 2): 3, (2026, 3): 4})
    check(rows, YM, "Da inizio anno minimo", {(2026, 1): 120.0, (2026, 2): 60.0, (2026, 3): 60.0})
    check(rows, YM, "Da inizio anno massimo", {(2026, 1): 120.0, (2026, 2): 120.0, (2026, 3): 120.0})
    # February has no amount over 90 (its own cell is NULL), and the year to date still has January's 120
    check(rows, YM, "Da inizio anno grandi", {(2026, 1): 120.0, (2026, 2): 120.0, (2026, 3): 220.0})
    check(rows, YM, "Da inizio anno per riga", {(2026, 1): 120.0, (2026, 2): 260 / 3, (2026, 3): 90.0})  # the ratio of the running sums
    assert cells(rows, YM, "Da inizio anno media")[(2026, 2)] == pytest.approx(86.66666666666667)


@pytest.mark.parametrize("engine", ENGINES)
def test_a_measure_may_mix_the_cell_and_its_year_to_date(storage, engine):
    rows = rows_of(world(storage, engine), YM, ["Da inizio anno quota", "Da inizio anno e totale", "Da inizio anno e prima"],
                   filters=[year_is(2025, 2026)])
    check(rows, YM, "Da inizio anno quota", {(2025, 1): 1.0, (2025, 2): 190 / 50, (2026, 1): 1.0, (2026, 2): 260 / 140, (2026, 3): 3.6})
    check(rows, YM, "Da inizio anno e totale", {(2025, 1): 140 / 550, (2025, 2): 190 / 550, (2026, 1): 120 / 550, (2026, 2): 260 / 550, (2026, 3): 360 / 550})
    # the year to date less the revenue of the same month a year before (29 February 2024 is in the February that 2025 compares with)
    check(rows, YM, "Da inizio anno e prima", {(2025, 1): N, (2025, 2): 190.0 - 30.0, (2026, 1): 120.0 - 140.0, (2026, 2): 260.0 - 50.0, (2026, 3): N})


@pytest.mark.parametrize("engine", ENGINES)
def test_the_other_keys_of_the_cell_partition_the_accumulation(storage, engine):
    k = [Y, M, "Regione"]
    rows = rows_of(world(storage, engine), k, ["Ricavi", YTD])
    check(rows, k, "Ricavi", {(2024, 2, "Nord"): 30.0, (2025, 1, "Nord"): 100.0, (2025, 1, "Sud"): 40.0, (2025, 2, "Nord"): 50.0,
                              (2026, 1, "Nord"): 120.0, (2026, 2, "Nord"): 80.0, (2026, 2, "Sud"): 60.0, (2026, 3, "Sud"): 100.0})
    check(rows, k, YTD, {(2024, 2, "Nord"): 30.0, (2025, 1, "Nord"): 100.0, (2025, 1, "Sud"): 40.0, (2025, 2, "Nord"): 150.0,
                         (2026, 1, "Nord"): 120.0, (2026, 2, "Nord"): 200.0, (2026, 2, "Sud"): 60.0, (2026, 3, "Sud"): 160.0})
    # the region first in the rows changes nothing
    rows = rows_of(world(storage, engine), ["Regione", Y, M], [YTD])
    check(rows, ["Regione", Y, M], YTD, {("Nord", 2024, 2): 30.0, ("Nord", 2025, 1): 100.0, ("Sud", 2025, 1): 40.0, ("Nord", 2025, 2): 150.0,
                                         ("Nord", 2026, 1): 120.0, ("Nord", 2026, 2): 200.0, ("Sud", 2026, 2): 60.0, ("Sud", 2026, 3): 160.0})


# ── the year when it is not in the rows ──────────────────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_the_year_filtered_with_one_value_is_the_year_of_the_cells(storage, engine):
    w = world(storage, engine)
    for flt in (year_is(2026, op="="), year_is(2026), year_is(2026, 2026, op="between")):
        rows = rows_of(w, [M], ["Ricavi", YTD], filters=[flt])
        check(rows, [M], YTD, {(1,): 120.0, (2,): 260.0, (3,): 360.0})
    rows = rows_of(w, [M, "Regione"], [YTD], filters=[year_is(2026, op="=")])
    check(rows, [M, "Regione"], YTD, {(1, "Nord"): 120.0, (2, "Nord"): 200.0, (2, "Sud"): 60.0, (3, "Sud"): 160.0})
    # a date or a day filter that reaches one year only fixes the year too, and January is in its accumulation
    rows = rows_of(w, [M], ["Ricavi", YTD], filters=[on_date("between", "2026-02-01", "2026-03-31")])
    check(rows, [M], "Ricavi", {(2,): 140.0, (3,): 100.0})
    check(rows, [M], YTD, {(2,): 260.0, (3,): 360.0})
    rows = rows_of(w, [M], [YTD], filters=[on_date("=", "2026-03-02", attribute=DAY)])
    check(rows, [M], YTD, {(3,): 360.0})


@pytest.mark.parametrize("engine", ENGINES)
def test_the_filters_on_the_date_are_widened_to_the_year_not_applied_to_the_accumulation(storage, engine):
    w = world(storage, engine)
    # up to the 10th of February: the cell of February holds the 10th only (80), its year to date the whole month and January
    rows = rows_of(w, YM, ["Ricavi", YTD], filters=[on_date("<=", "2026-02-10")])
    check(rows, YM, "Ricavi", {(2024, 2): 30.0, (2025, 1): 140.0, (2025, 2): 50.0, (2026, 1): 120.0, (2026, 2): 80.0})
    check(rows, YM, YTD, {(2024, 2): 30.0, (2025, 1): 140.0, (2025, 2): 190.0, (2026, 1): 120.0, (2026, 2): 260.0})
    rows = rows_of(w, [DAY], ["Ricavi", YTD], filters=[on_date("between", "2026-02-10", "2026-02-25", attribute=DAY)])
    check(rows, [DAY], "Ricavi", {(D(2026, 2, 10),): 80.0, (D(2026, 2, 25),): 60.0})
    check(rows, [DAY], YTD, {(D(2026, 2, 10),): 200.0, (D(2026, 2, 25),): 260.0})
    rows = rows_of(w, YM, [YTD], filters=[on_date(">", "2025-12-31")])
    check(rows, YM, YTD, {(2026, 1): 120.0, (2026, 2): 260.0, (2026, 3): 360.0})
    rows = rows_of(w, YM, [YTD], filters=[on_date("in", "2025-02-15", "2026-03-02")])
    check(rows, YM, YTD, {(2025, 2): 190.0, (2026, 3): 360.0})
    # a filter that reaches no year in particular goes, and the others stay: `!=` the 10th leaves the day out of the cell, not of the year
    rows = rows_of(w, YM, ["Ricavi", YTD], filters=[on_date("!=", "2026-02-10"), year_is(2026, op="=")])
    check(rows, YM, "Ricavi", {(2026, 1): 120.0, (2026, 2): 60.0, (2026, 3): 100.0})
    check(rows, YM, YTD, {(2026, 1): 120.0, (2026, 2): 260.0, (2026, 3): 360.0})
    # a filter on the year stays as it is
    rows = rows_of(w, YM, [YTD], filters=[{"attribute": Y, "op": ">=", "value": 2026}])
    check(rows, YM, YTD, {(2026, 1): 120.0, (2026, 2): 260.0, (2026, 3): 360.0})
    # a filter on the quarter or the week goes like the month's
    rows = rows_of(w, YM, [YTD], filters=[year_is(2026, op="="), {"attribute": WEEK, "op": "=", "value": "2026-03-02"}])
    check(rows, YM, YTD, {(2026, 3): 360.0})
    rows = rows_of(w, YM, [YTD], filters=[year_is(2026, op="="), {"attribute": QUARTER, "op": "=", "value": 1}])
    check(rows, YM, YTD, {(2026, 1): 120.0, (2026, 2): 260.0, (2026, 3): 360.0})


@pytest.mark.parametrize("engine", ENGINES)
def test_filters_on_other_attributes_stay_in_the_accumulation(storage, engine):
    w = world(storage, engine)
    rows = rows_of(w, YM, ["Ricavi", YTD], filters=[year_is(2026, op="="), {"attribute": "Regione", "op": "=", "value": "Sud"}])
    check(rows, YM, YTD, {(2026, 2): 60.0, (2026, 3): 160.0})
    rows = rows_of(w, YM, [YTD], filters=[year_is(2026, op="="), {"attribute": "Cliente", "op": "=", "value": "c1"}])
    check(rows, YM, YTD, {(2026, 1): 120.0, (2026, 3): 220.0})


# ── days, the date itself, quarters ──────────────────────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_by_day_or_by_the_date_the_year_is_taken_from_the_day(storage, engine):
    w = world(storage, engine)
    want = {(D(2026, 1, 20),): 120.0, (D(2026, 2, 10),): 200.0, (D(2026, 2, 25),): 260.0, (D(2026, 3, 2),): 360.0}
    for key in (DAY, "Data"):
        rows = rows_of(w, [key], ["Ricavi", YTD], filters=[year_is(2026, op="=")])
        check(rows, [key], YTD, want)
    # with no filter the years restart it: 2025's January is the 5th (40) and the 10th (100), then the 15th of February (50)
    rows = rows_of(w, [DAY], [YTD])
    check(rows, [DAY], YTD, {(D(2024, 2, 29),): 30.0, (D(2025, 1, 5),): 40.0, (D(2025, 1, 10),): 140.0, (D(2025, 2, 15),): 190.0, **want})
    # the year and the day together, the year of the rows used as it is
    rows = rows_of(w, [Y, DAY], [YTD], filters=[year_is(2025, op="=")])
    check(rows, [Y, DAY], YTD, {(2025, D(2025, 1, 5)): 40.0, (2025, D(2025, 1, 10)): 140.0, (2025, D(2025, 2, 15)): 190.0})
    # the day and its month: ordered by month and then by day
    rows = rows_of(w, [M, DAY], [YTD], filters=[year_is(2026, op="=")])
    check(rows, [M, DAY], YTD, {(1, D(2026, 1, 20)): 120.0, (2, D(2026, 2, 10)): 200.0, (2, D(2026, 2, 25)): 260.0, (3, D(2026, 3, 2)): 360.0})


QUARTERS = pl.DataFrame({
    "id": [1, 2, 3, 4, 5], "date": [D(2025, 11, 1), D(2026, 1, 15), D(2026, 4, 15), D(2026, 5, 15), D(2026, 8, 1)],
    "region": ["Nord"] * 5, "customer": ["c1"] * 5, "amount": [5.0, 10.0, 20.0, 30.0, 40.0],
})


@pytest.mark.parametrize("engine", ENGINES)
def test_by_quarter_the_quarters_accumulate_and_the_year_restarts(storage, engine):
    w = world(storage, engine, sales=QUARTERS)
    rows = rows_of(w, [Y, QUARTER], ["Ricavi", YTD])
    check(rows, [Y, QUARTER], "Ricavi", {(2025, 4): 5.0, (2026, 1): 10.0, (2026, 2): 50.0, (2026, 3): 40.0})
    check(rows, [Y, QUARTER], YTD, {(2025, 4): 5.0, (2026, 1): 10.0, (2026, 2): 60.0, (2026, 3): 100.0})
    rows = rows_of(w, [QUARTER], [YTD], filters=[year_is(2026, op="=")])
    check(rows, [QUARTER], YTD, {(1,): 10.0, (2,): 60.0, (3,): 100.0})
    # the quarter and the month together
    rows = rows_of(w, [QUARTER, M], [YTD], filters=[year_is(2026, op="=")])
    check(rows, [QUARTER, M], YTD, {(1, 1): 10.0, (2, 4): 30.0, (2, 5): 60.0, (3, 8): 100.0})


# ── NULLs ────────────────────────────────────────────────────────────────────
NULLS_PY = pl.DataFrame({
    "id": [1, 2, 3, 4, 5, 6], "date": [D(2025, 1, 10), D(2025, 2, 10), None, D(2025, 1, 20), D(2025, 3, 1), None],
    "region": ["Nord", "Nord", "Nord", None, None, None], "customer": ["c1", "c2", "c3", "c4", "c5", "c6"],
    "amount": [5.0, 7.0, 40.0, 9.0, 1.0, 3.0],
})


@pytest.mark.parametrize("engine", ENGINES)
def test_rows_with_no_date_are_out_of_the_accumulation_and_a_null_region_has_its_own(storage, engine):
    w = world(storage, engine, sales=NULLS_PY)
    rows = rows_of(w, YM, ["Ricavi", YTD])
    check(rows, YM, "Ricavi", {(2025, 1): 14.0, (2025, 2): 7.0, (2025, 3): 1.0, (N, N): 43.0})
    check(rows, YM, YTD, {(2025, 1): 14.0, (2025, 2): 21.0, (2025, 3): 22.0, (N, N): N})  # the cell with no date has no year to date
    k = ["Regione", Y, M]
    rows = rows_of(w, k, ["Ricavi", YTD])
    check(rows, k, "Ricavi", {("Nord", 2025, 1): 5.0, ("Nord", 2025, 2): 7.0, ("Nord", N, N): 40.0, (N, 2025, 1): 9.0, (N, 2025, 3): 1.0, (N, N, N): 3.0})
    check(rows, k, YTD, {("Nord", 2025, 1): 5.0, ("Nord", 2025, 2): 12.0, ("Nord", N, N): N, (N, 2025, 1): 9.0, (N, 2025, 3): 10.0, (N, N, N): N})


@pytest.mark.parametrize("engine", ENGINES)
def test_a_null_date_never_meets_a_null_key_of_another_cell(storage, engine):
    """A day with no date, and the year taken from the day: the cell of NULL has NULL, a real day has its sum."""
    rows = rows_of(world(storage, engine, sales=NULLS_PY), [DAY], ["Ricavi", YTD])
    check(rows, [DAY], YTD, {(D(2025, 1, 10),): 5.0, (D(2025, 1, 20),): 14.0, (D(2025, 2, 10),): 21.0, (D(2025, 3, 1),): 22.0, (N,): N})


# ── truncation, row rules, the asker ─────────────────────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_limit_does_not_change_the_year_to_date(storage, engine):
    w = world(storage, engine)
    answer = w.query({"measures": ["Ricavi", YTD], "attributes": YM, "limit": 2})
    assert answer["truncated"] is True
    assert [(r[Y], r[M], r[YTD]) for r in answer["rows"]] == [(2024, 2, 30.0), (2025, 1, 140.0)]
    # the rows shown are the last of the year: their year to date holds the rows the limit cut off
    answer = w.query({"measures": [YTD], "attributes": YM, "sort": [{"by": Y, "direction": "desc"}, {"by": M, "direction": "desc"}], "limit": 2})
    assert [(r[Y], r[M], r[YTD]) for r in answer["rows"]] == [(2026, 3, 360.0), (2026, 2, 260.0)] and answer["truncated"] is True


@pytest.mark.parametrize("engine", ENGINES)
def test_an_asker_who_sees_nord_gets_nords_year_to_date_never_the_whole(storage, engine):
    w = ruled(storage, engine)
    w.model["measures"] = model()["measures"]
    rows = ask(w, "nordista", ["Ricavi", YTD, "Da inizio anno righe"], YM, filters=[year_is(2025, 2026)])
    check(rows, YM, YTD, {(2025, 1): 100.0, (2025, 2): 150.0, (2026, 1): 120.0, (2026, 2): 200.0})  # not 140 / 190 / 260: Sud's rows are not the asker's
    check(rows, YM, "Da inizio anno righe", {(2025, 1): 1, (2025, 2): 2, (2026, 1): 1, (2026, 2): 2})
    boss = ask(w, "boss", [YTD], YM, filters=[year_is(2025, 2026)])
    check(boss, YM, YTD, {(2025, 1): 140.0, (2025, 2): 190.0, (2026, 1): 120.0, (2026, 2): 260.0, (2026, 3): 360.0})


# ── pivots ───────────────────────────────────────────────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_a_pivot_with_the_region_in_the_columns_accumulates_each_column_by_itself(storage, engine):
    answer = world(storage, engine).query({"measures": [YTD], "attributes": [M], "columns": ["Regione"], "filters": [year_is(2026, op="=")]})
    names = [c["name"] for c in answer["columns"] if c["name"] != M]
    rows = {r[M]: r for r in answer["rows"]}
    nord, sud = (sorted(n for n in names if x in n)[0] for x in ("Nord", "Sud"))
    assert [rows[m][nord] for m in (1, 2, 3)] == [120.0, 200.0, None]
    assert [rows[m][sud] for m in (1, 2, 3)] == [None, 60.0, 160.0]


@pytest.mark.parametrize("engine", ENGINES)
def test_a_pivot_with_the_year_in_the_columns_runs_down_the_months_in_each_year(storage, engine):
    answer = world(storage, engine).query({"measures": [YTD], "attributes": [M], "columns": [Y]})
    names = [c["name"] for c in answer["columns"] if c["name"] != M]
    rows = {r[M]: r for r in answer["rows"]}
    y24, y25, y26 = (sorted(n for n in names if str(y) in n)[0] for y in (2024, 2025, 2026))
    assert [rows[m][y25] for m in (1, 2, 3)] == [140.0, 190.0, None]
    assert [rows[m][y26] for m in (1, 2, 3)] == [120.0, 260.0, 360.0]
    assert [rows[m][y24] for m in (1, 2, 3)] == [None, 30.0, None]


# ── together with the other functions ────────────────────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_with_total_percent_running_and_previousyear_in_the_same_question(storage, engine):
    rows = rows_of(world(storage, engine), YM, [YTD, "Totale", "Quota", "Cumulato", "Prima"], filters=[year_is(2025, 2026)])
    check(rows, YM, YTD, {(2025, 1): 140.0, (2025, 2): 190.0, (2026, 1): 120.0, (2026, 2): 260.0, (2026, 3): 360.0})
    check(rows, YM, "Totale", {k: 550.0 for k in [(2025, 1), (2025, 2), (2026, 1), (2026, 2), (2026, 3)]})
    check(rows, YM, "Cumulato", {(2025, 1): 140.0, (2025, 2): 190.0, (2026, 1): 120.0, (2026, 2): 260.0, (2026, 3): 360.0})
    check(rows, YM, "Prima", {(2025, 1): N, (2025, 2): 30.0, (2026, 1): 140.0, (2026, 2): 50.0, (2026, 3): N})


@pytest.mark.parametrize("engine", ENGINES)
def test_it_is_sorted_by_when_it_is_no_window(storage, engine):
    rows = rows_of(world(storage, engine), YM, [YTD], filters=[year_is(2026, op="=")], sort=[{"by": YTD, "direction": "desc"}])
    assert [r[M] for r in rows] == [3, 2, 1]


# ── many-to-many ─────────────────────────────────────────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_a_year_to_date_over_a_bridge_counts_each_fact_row_once_in_each_group(storage, engine):
    """Sale 2 (2025-01-10, 100) has two tags, x and y; the cells of a tag are its sales."""
    tags = pl.DataFrame({"sid": [2, 2, 3, 5, 6], "tag": ["x", "y", "x", "y", "y"]})
    m = model(tables=[{"alias": "tags", "datasource_id": 6, "join": {"from": "sales", "on": [["id", "sid"]], "many": True}}])
    m["attributes"].append({"name": "Tag", "table": "tags", "column": "tag"})
    w = F.World(storage, engine=engine, model_json=m, sales=SALES, tags=tags)
    rows = w.rows({"measures": ["Ricavi", YTD], "attributes": ["Tag", Y, M]})
    k = ["Tag", Y, M]
    check(rows, k, "Ricavi", {("x", 2025, 1): 100.0, ("x", 2025, 2): 50.0, ("y", 2025, 1): 100.0, ("y", 2026, 1): 120.0, ("y", 2026, 2): 80.0,
                              (N, 2024, 2): 30.0, (N, 2025, 1): 40.0, (N, 2026, 2): 60.0, (N, 2026, 3): 100.0})
    check(rows, k, YTD, {("x", 2025, 1): 100.0, ("x", 2025, 2): 150.0, ("y", 2025, 1): 100.0, ("y", 2026, 1): 120.0, ("y", 2026, 2): 200.0,
                         (N, 2024, 2): 30.0, (N, 2025, 1): 40.0, (N, 2026, 2): 60.0, (N, 2026, 3): 160.0})
    # a filter beyond the bridge stays in the branch
    rows = w.rows({"measures": [YTD], "attributes": YM, "filters": [{"attribute": "Tag", "op": "=", "value": "y"}]})
    check(rows, YM, YTD, {(2025, 1): 100.0, (2026, 1): 120.0, (2026, 2): 200.0})


# ── semi-additive ────────────────────────────────────────────────────────────
def test_a_stock_and_a_distinct_count_cannot_be_accumulated(storage):
    from tests.test_semantic_semi_additive import world as stock_world

    w = stock_world(storage, pl.DataFrame({"warehouse": ["A"], "day": [D(2024, 6, 30)], "qty": [12]}), {"name": "Giacenza da inizio anno", "expression": "YTD([Giacenza])"},
                    {"name": "Movimenti da inizio anno", "expression": "YTD([Movimenti])"})
    with pytest.raises(ModelError) as e:
        w.rows({"measures": ["Giacenza da inizio anno"], "attributes": ["Data.year", "Data.month"]})
    assert str(e.value).startswith("YTD cannot run over «Giacenza»: it is semi-additive")
    # a flow over the same table is a sum: it accumulates
    rows = w.rows({"measures": ["Movimenti da inizio anno"], "attributes": ["Data.year", "Data.month"]})
    assert len(rows) == 1
    with pytest.raises(ModelError) as e:
        world(storage).rows({"measures": ["Da inizio anno clienti"], "attributes": YM})
    assert str(e.value).startswith("YTD cannot add up «Clienti»: it counts distinct values")


# ── aggregates and the wide table ────────────────────────────────────────────
@pytest.mark.parametrize("engine", ["duckdb", pytest.param("chdb", marks=pytest.mark.skipif(importlib.util.find_spec("chdb") is None, reason="chdb"))])
def test_an_aggregate_answers_the_year_to_date_when_it_has_the_year_and_gives_the_tables_cells(storage, engine):
    from tests.test_semantic_aggregates import both, written
    from tests.test_semantic_context_oracle import modelled_aggregates

    w = F.World(storage, engine=engine, model_json={**modelled_aggregates(["Regione", Y, M, "Cliente"]), "measures": model()["measures"]}, sales=SALES)
    offered = written(w)
    q = {"measures": ["Ricavi", YTD, "Da inizio anno media", "Da inizio anno per riga", "Da inizio anno minimo", "Da inizio anno grandi", "Da inizio anno quota"],
         "attributes": YM}
    answer = both(w, offered, q, "g0")
    assert {(r[Y], r[M]): r[YTD] for r in answer["rows"]} == {(2024, 2): 30.0, (2025, 1): 140.0, (2025, 2): 190.0, (2026, 1): 120.0, (2026, 2): 260.0, (2026, 3): 360.0}
    both(w, offered, {**q, "filters": [year_is(2026, op="="), {"attribute": M, "op": "=", "value": 3}]}, "g0")
    both(w, offered, {**q, "attributes": [Y, M, "Regione"], "filters": [year_is(2025, 2026)]}, "g0")
    both(w, offered, {**q, "attributes": [M], "filters": [year_is(2026, op="=")]}, "g0")
    # a distinct count cannot be accumulated, at any grain
    with pytest.raises(ModelError, match="YTD cannot add up"):
        w.query({"measures": ["Da inizio anno clienti"], "attributes": YM}, aggregates=offered, flat=w.flat)


@pytest.mark.parametrize("engine", ["duckdb"])
def test_an_aggregate_with_the_date_itself_answers_every_level_of_the_year_to_date(storage, engine):
    from tests.test_semantic_aggregates import both, written
    from tests.test_semantic_context_oracle import modelled_aggregates

    w = F.World(storage, engine=engine, model_json={**modelled_aggregates(["Regione", "Data"]), "measures": model()["measures"]}, sales=SALES)
    offered = written(w)
    for keys in ([Y, M], [DAY], [Y, QUARTER], ["Data"], [Y, DAY]):
        both(w, offered, {"measures": ["Ricavi", YTD, "Da inizio anno media"], "attributes": keys}, "g0")
    both(w, offered, {"measures": ["Ricavi", YTD], "attributes": YM, "filters": [on_date("<=", "2026-02-10")]}, "g0")
    both(w, offered, {"measures": [YTD], "attributes": [M], "filters": [on_date("between", "2026-02-01", "2026-03-31")]}, "g0")


@pytest.mark.parametrize("engine", ["duckdb"])
def test_an_aggregate_without_the_year_leaves_the_year_to_date_to_the_tables(storage, engine):
    """The widened filter is on the year level: an aggregate at the day level (not the date) has no year to filter by."""
    from tests.test_semantic_aggregates import both, written
    from tests.test_semantic_context_oracle import modelled_aggregates

    w = F.World(storage, engine=engine, model_json={**modelled_aggregates(["Regione", DAY, M]), "measures": model()["measures"]}, sales=SALES)
    offered = written(w)
    both(w, offered, {"measures": [YTD], "attributes": [M], "filters": [on_date("between", "2026-02-01", "2026-03-31", attribute=DAY)]}, None)


@pytest.mark.parametrize("engine", ["duckdb"])
def test_the_wide_table_gives_the_same_cells(storage, engine):
    from tests.test_semantic_aggregates import written

    w = F.World(storage, engine=engine, model_json=model(), sales=SALES)
    written(w)
    for q in ({"measures": ["Ricavi", YTD, "Da inizio anno media", "Da inizio anno per riga"], "attributes": [Y, M, "Regione"]},
              {"measures": [YTD, "Da inizio anno e prima"], "attributes": YM, "filters": [year_is(2026, op="=")]},
              {"measures": [YTD], "attributes": [DAY], "filters": [on_date("<=", "2026-01-31")]},
              {"measures": [YTD], "attributes": [M], "filters": [year_is(2026, op="=")]}):
        live, flat = w.query(q), w.query(q, flat=w.flat)
        assert len(live["rows"]) == len(flat["rows"]) > 0
        for a, b in zip(live["rows"], flat["rows"]):
            assert a.keys() == b.keys() and all(close(a[k], b[k]) if isinstance(a[k], float) or isinstance(b[k], float) else a[k] == b[k] for k in a), (a, b)


# ── branches: shared, never the cell's own ───────────────────────────────────
def test_every_year_to_date_is_one_branch_whatever_the_measure_and_it_is_never_the_cells_own(storage):
    w = world(storage)
    plan = w.compile({"measures": [YTD, "Da inizio anno media", "Da inizio anno per riga", "Da inizio anno nominata", "Da inizio anno diretta"],
                      "attributes": YM})["plan"]
    assert len(joins(plan)) == 1  # the year to date, however it is asked, is one read
    [j] = joins(plan)
    group = [o for o in j["params"]["right"]["operations"] if o["type"] == "group_by"][0]
    # an average is its sum and its count: no `mean` is accumulated
    assert {a["func"] for a in group["params"]["aggregations"]} <= {"sum", "count"}
    windows = [c["name"] for o in j["params"]["right"]["operations"] if o["type"] == "compute" for c in o["params"]["columns"] if "OVER" in c["expr"]]
    assert len(windows) == len(set(windows)) == len(group["params"]["aggregations"])  # one window for each part, shared
    # the year to date and the year before are two contexts
    assert len(joins(w.compile({"measures": [YTD, "Prima", "Totale"], "attributes": YM, "filters": [year_is(2026, op="=")]})["plan"])) == 3
    # a branch and a window of the main (RUNNING) are not the same thing
    assert len(joins(w.compile({"measures": [YTD, "Cumulato"], "attributes": YM})["plan"])) == 1


def test_the_year_to_date_reads_only_the_tables_it_needs(storage):
    m = F.model(measures=[*F.model()["measures"], {"name": "Ricavi da inizio anno", "expression": "YTD([Ricavi])"}])
    w = F.World(storage, model_json=m)
    q = {"measures": ["Ricavi", "Ricavi da inizio anno"], "attributes": ["Data ordine.year", "Data ordine.month"]}
    plan = w.compile(q)["plan"]
    branches = [j for j in joins(plan) if any(o["type"] == "group_by" for o in j["params"]["right"]["operations"])]
    assert len(branches) == 1
    assert [o for o in branches[0]["params"]["right"]["operations"] if o["type"] == "join"] == []  # the date is the facts' own
    rows = w.rows(q)
    rows = w.rows({"measures": ["Ricavi", "Ricavi da inizio anno"], "attributes": ["Regione", "Data ordine.year", "Data ordine.month"]})
    plan = w.compile({"measures": ["Ricavi da inizio anno"], "attributes": ["Regione", "Data ordine.year", "Data ordine.month"]})["plan"]
    branch = [j for j in joins(plan) if any(o["type"] == "group_by" for o in j["params"]["right"]["operations"])][0]
    assert [o["params"]["right_on"][0].split(".")[0] for o in branch["params"]["right"]["operations"] if o["type"] == "join"] == ["customer", "region"]
    # the cumulative sum of each region's months is its own
    by_region: dict = {}
    for r in sorted((r for r in rows if r["Regione"] is not None and r["Data ordine.year"] is not None), key=lambda r: (r["Regione"], r["Data ordine.year"], r["Data ordine.month"])):
        key = (r["Regione"], r["Data ordine.year"])
        if r["Ricavi"] is not None:  # a sum of nothing is NULL, and is no part of the accumulation
            by_region[key] = by_region.get(key, 0.0) + r["Ricavi"]
        if key in by_region:
            assert r["Ricavi da inizio anno"] == pytest.approx(by_region[key])
        else:
            assert r["Ricavi da inizio anno"] is None


def test_a_year_to_date_counts_among_the_six_contexts(storage):
    attrs = [{"name": f"A{i}", "table": "sales", "column": "customer"} for i in range(6)]
    attrs.append({"name": "Data", "table": "sales", "column": "date", "dates": True})
    ms = [{"name": "R", "expression": "SUM([sales.amount])"}, {"name": "P", "expression": "YTD([R])"}]
    ms += [{"name": f"T{i}", "expression": f'TOTAL([R], "A{i}")'} for i in range(6)]
    m = F.model(tables=[], hierarchies=[], attributes=attrs, measures=ms)
    w = F.World(storage, model_json=m, sales=SALES)
    grain = [*(f"A{i}" for i in range(6)), "Data.year", "Data.month"]
    assert len(joins(w.compile({"measures": ["P", "T0", "T1", "T2", "T3", "T4"], "attributes": grain})["plan"])) == 6
    with pytest.raises(ModelError, match="7 different views of the measures"):
        w.compile({"measures": ["P", *(f"T{i}" for i in range(6))], "attributes": grain})


# ── the refusals, with their sentences ───────────────────────────────────────
def test_a_question_with_no_date_is_refused(storage):
    w = world(storage)
    with pytest.raises(ModelError) as e:
        w.rows({"measures": [YTD], "attributes": ["Regione"]})
    assert str(e.value) == ("YTD in «Da inizio anno» needs a date: group by a level of «Data» (Data.year, Data.month, …) or filter on it; "
                            "this question does neither")
    with pytest.raises(ModelError, match="needs a date"):
        w.rows({"measures": ["Da inizio anno quota"], "attributes": []})


def test_the_years_alone_have_no_year_to_date(storage):
    w = world(storage)
    want = ("YTD in «Da inizio anno» needs a month, a quarter or a day in the question: with the years alone the year to date is the year itself")
    for attrs, flts in [([Y], []), ([Y, "Regione"], []), (["Regione"], [year_is(2026, op="=")]), ([], [year_is(2026, op="=")])]:
        with pytest.raises(ModelError) as e:
            w.rows({"measures": [YTD], "attributes": attrs, "filters": flts})
        assert str(e.value) == want, (attrs, flts)


def test_months_and_quarters_of_every_year_together_have_no_year_to_start_from(storage):
    w = world(storage)
    with pytest.raises(ModelError) as e:
        w.rows({"measures": [YTD], "attributes": [M]})
    assert str(e.value) == ("YTD in «Da inizio anno»: this question shows the months of every year together, so there is no year to start from: "
                            "filter one year («Data.year» = 2026, or an «in» with one value) or add «Data.year» to the rows")
    with pytest.raises(ModelError, match="shows the quarters of every year together"):
        w.rows({"measures": [YTD], "attributes": [QUARTER, "Regione"]})
    # two years, a year that is not one, a start only, a date that reaches two years: none fixes the year
    for flt in (year_is(2025, 2026), year_is(2026, op="!="), year_is(2026, op=">="), year_is(2025, 2026, op="between"),
                on_date("between", "2025-06-01", "2026-06-01"), on_date(">=", "2026-01-01")):
        with pytest.raises(ModelError, match="so there is no year to start from"):
            w.rows({"measures": [YTD], "attributes": [M], "filters": [flt]})


def test_a_week_is_refused_because_it_can_belong_to_two_years(storage):
    w = world(storage)
    want = "YTD in «Da inizio anno» does not go by week: a week can belong to two years; ask the month or the day"
    for attrs in ([Y, WEEK], [WEEK], [M, WEEK]):
        with pytest.raises(ModelError) as e:
            w.rows({"measures": [YTD], "attributes": attrs, "filters": [year_is(2026, op="=")]})
        assert str(e.value) == want, attrs


def test_two_dates_in_one_question_must_be_told_apart(storage):
    attrs = [*model()["attributes"], {"name": "Spedizione", "table": "sales", "column": "date", "dates": True}]
    w = world(storage, attributes=attrs)
    with pytest.raises(ModelError) as e:
        w.rows({"measures": [YTD], "attributes": [Y, M, "Spedizione.month"]})
    assert str(e.value) == ("this question uses «Data» and «Spedizione»: say which one YTD follows, as YTD([Ricavi], \"Data\")")
    # the measure that names the date follows it and is moved by it only
    ms = [*model()["measures"], {"name": "Da inizio anno spedito", "expression": 'YTD([Ricavi], "Spedizione")'}]
    w = world(storage, attributes=attrs, measures=ms)
    rows = w.rows({"measures": ["Ricavi", "Da inizio anno spedito"], "attributes": ["Spedizione.year", "Spedizione.month"], "filters": [year_is(2026, op="=")]})
    # the question's filter on «Data» stays in the branch (the year is 2026); the accumulation follows «Spedizione»
    check(rows, ["Spedizione.year", "Spedizione.month"], "Da inizio anno spedito", {(2026, 1): 120.0, (2026, 2): 260.0, (2026, 3): 360.0})
    rows = w.rows({"measures": ["Ricavi", "Da inizio anno spedito"], "attributes": ["Spedizione.year", "Spedizione.month"]})
    check(rows, ["Spedizione.year", "Spedizione.month"], "Da inizio anno spedito", {(2024, 2): 30.0, (2025, 1): 140.0, (2025, 2): 190.0, (2026, 1): 120.0, (2026, 2): 260.0, (2026, 3): 360.0})


def test_a_date_time_is_accumulated_by_its_year(storage):
    frame = SALES.with_columns(pl.col("date").cast(pl.Datetime("us")).alias("ts"))
    attrs = [{"name": "Quando", "table": "sales", "column": "ts", "dates": True}]
    ms = [{"name": "Ricavi", "expression": "SUM([sales.amount])"}, {"name": "Da inizio anno", "expression": "YTD([Ricavi])"}]
    w = F.World(storage, model_json=F.model(tables=[], hierarchies=[], attributes=attrs, measures=ms), sales=frame)
    rows = w.rows({"measures": ["Da inizio anno"], "attributes": ["Quando"], "filters": [{"attribute": "Quando.year", "op": "=", "value": 2026}]})
    assert [r["Da inizio anno"] for r in sorted(rows, key=lambda r: r["Quando"])] == [120.0, 200.0, 260.0, 360.0]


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
    assert problems("YTD([Ricavi])") == [] and problems('YTD([Ricavi], "Data")') == []
    assert problems("[Ricavi] / YTD([Ricavi])") == [] and problems("YTD([Media])") == [] and problems("YTD([Per riga])") == []
    assert "takes a measure and then the names" in message("YTD()")
    assert "takes a measure and then the names" in message('YTD([Ricavi], "Data", "Regione")')
    assert "YTD takes a measure" in message("YTD(1 + 2) + SUM([sales.amount])")
    assert "there is no attribute «Dato» in the model (did you mean «Data»?)" in message('YTD([Ricavi], "Dato")')


def test_it_cannot_be_written_over_a_distinct_count_or_a_stock():
    assert message("YTD([Clienti])").startswith("YTD cannot add up «Clienti»: it counts distinct values")
    assert message("YTD(COUNTDISTINCT([sales.customer]))").startswith("YTD cannot add up «X»: it counts distinct values")


def test_the_second_argument_is_a_date_attribute_without_a_level():
    assert message('YTD([Ricavi], "Data.year")') == 'YTD follows a date attribute, named without its level: «Data.year» is a level, name «Data»'
    assert "«Regione» is not one: turn «dates» on for it in the model, or name another" in message('YTD([Ricavi], "Regione")')
    text = 'YTD([Ricavi], "Regione")'
    [p] = problems(text)
    assert (p.pos, p.length) == (text.index('"Regione"'), len('"Regione"'))


def test_a_model_with_no_date_attribute_cannot_use_it():
    no_dates = [{"name": "Regione", "table": "sales", "column": "region"}, {"name": "Data", "table": "sales", "column": "date"}]
    assert message("YTD([Ricavi])", attributes=no_dates) == "YTD needs a date attribute in the model (an attribute with «dates» on)"


def test_it_is_for_a_measure_one_level_deep_and_never_inside_an_aggregate():
    assert "inside SUM" in message("SUM(YTD([Ricavi]))")
    assert "inside YTD" in message("YTD(TOTAL([Ricavi]))")
    assert "inside TOTAL" in message("TOTAL(YTD([Ricavi]))")
    assert "only one level is allowed" in message("PERCENT([Da inizio anno quota])")
    # the one nesting, the year to date of a year ago, is allowed (test_semantic_previous_ytd_oracle.py); any other is refused
    assert problems("PREVIOUSYEAR([Da inizio anno])") == [] and problems("PREVIOUSYEAR(YTD([Ricavi]))") == []
    assert "inside PREVIOUSYEAR" in message("PREVIOUSYEAR(YTD([Ricavi]) + 1)")
    assert "inside YTD" in message("YTD(PREVIOUSYEAR([Ricavi]))")
    assert problems("[Da inizio anno] / TOTAL([Ricavi])") == []


def test_it_is_not_for_a_calculated_attribute():
    m = model()
    m["attributes"].append({"name": "Cattivo", "table": "sales", "expression": "YTD([Ricavi])"})
    found = [p for p in semcheck.check_model(semmodel.parse(m), SCHEMA) if p.path.startswith("attributes[")]
    assert len(found) == 1 and "cannot be written in a calculated attribute, which works on one row" in found[0].message


def test_a_report_refuses_it_in_words():
    with pytest.raises(rex.ExpressionError, match="^YTD is only available in a semantic model$"):
        rex.check(rex.parse("YTD(SUM([amount]))"), rex.Env(fields={"amount": "Float64"}, aggregates=True))


def test_a_nested_context_function_is_refused_when_the_question_is_asked(storage):
    w = world(storage)
    with pytest.raises(ModelError, match="only one level is allowed"):
        w.rows({"measures": ["Quota dell'accumulo"], "attributes": YM, "filters": [year_is(2026, op="=")]})


# ── BigQuery: the text only ──────────────────────────────────────────────────
def test_the_bigquery_chain_compiles_and_its_texts_parse(storage):
    from app.engine.bigquery_ops import to_bigquery_expr

    w = world(storage)
    for attrs in (YM, [DAY], [M, "Regione"]):
        plan = w.compile({"measures": ["Ricavi", YTD, "Da inizio anno media", "Da inizio anno minimo", "Da inizio anno per riga"], "attributes": attrs,
                          "filters": [{"attribute": "Data", "op": "between", "values": ["2026-01-01", "2026-12-31"]}]}, engine="bigquery")["plan"]

        def texts(ops):
            for o in ops:
                if o["type"] == "compute":
                    yield from (c["expr"] for c in o["params"]["columns"])
                if o["type"] == "join":
                    yield from texts(o["params"]["right"]["operations"])

        found = list(texts(plan["operations"]))
        assert found and len(joins(plan)) == 1
        assert any("OVER" in t for t in found)
        for t in found:
            sqlglot.parse_one(f"SELECT {to_bigquery_expr(t)} FROM t", read="bigquery")
        # the date filter is widened to the year in the branch: no filter on the day itself is left there
        [j] = joins(plan)
        flt = [o["params"] for o in j["params"]["right"]["operations"] if o["type"] == "filter"]
        assert any(p.get("operator") == "between" and p["value"] == [2026, 2026] for p in flt), flt
        assert not any(p.get("value") == ["2026-01-01", "2026-12-31"] for p in flt), flt


@pytest.mark.parametrize("engine", ENGINES)
def test_a_float_key_is_partitioned_as_it_is_off_bigquery(storage, engine):
    frame = pl.DataFrame({"id": [1, 2, 3], "date": [D(2025, 1, 1), D(2025, 2, 1), D(2025, 2, 2)], "region": ["Nord"] * 3, "customer": ["c"] * 3,
                          "price": [0.0, -0.0, 5.0], "amount": [5.0, 6.0, 7.0]})
    ms = [{"name": "S", "expression": "SUM([sales.amount])"}, {"name": "C", "expression": "YTD([S])"}]
    m = F.model(tables=[], hierarchies=[], attributes=[{"name": "Prezzo", "table": "sales", "column": "price"},
                                                       {"name": "Data", "table": "sales", "column": "date", "dates": True}], measures=ms)
    w = F.World(storage, engine=engine, model_json=m, sales=frame)
    rows = w.rows({"measures": ["S", "C"], "attributes": ["Prezzo", "Data.year", "Data.month"]})
    got = {r["Data.month"]: r["C"] for r in rows if r["Prezzo"] == 0}
    assert got == {1: 5.0, 2: 11.0}  # 0.0 and -0.0 are one partition: January 5, then February 5 + 6

    def texts(target):
        plan = w.compile({"measures": ["C"], "attributes": ["Prezzo", "Data.year", "Data.month"]}, engine=target)["plan"]
        out = []
        for j in joins(plan):
            out += [c["expr"] for o in j["params"]["right"]["operations"] if o["type"] == "compute" for c in o["params"]["columns"]]
        return " ".join(out)
    assert "AS VARCHAR" not in texts(engine) and "AS VARCHAR" in texts("bigquery")


# ── attributes made from the date: in the grain they do not break the accumulation, as a filter they cut it and the answer says so ──
CAL_SALES = pl.DataFrame({"id": [1, 2, 3, 4, 5], "dk": [D(2025, 12, 5), D(2026, 1, 20), D(2026, 2, 10), D(2026, 3, 2), D(2026, 3, 20)],
                          "amount": [7.0, 120.0, 140.0, 60.0, 40.0]})
CAL = pl.DataFrame({"d": [D(2025, 12, 5), D(2026, 1, 20), D(2026, 2, 10), D(2026, 3, 2), D(2026, 3, 20)], "mname": ["Dic", "Gen", "Feb", "Mar", "Mar"]})
Y26 = {"attribute": Y, "op": "=", "value": 2026}


def calendar_world(storage, engine) -> F.World:
    m = F.model(tables=[{"alias": "cal", "datasource_id": 2, "join": {"from": "sales", "on": [["dk", "d"]]}}], hierarchies=[],
                attributes=[{"name": "Data", "table": "cal", "column": "d", "dates": True}, {"name": "Nome mese", "table": "cal", "column": "mname"}],
                measures=[{"name": "Ricavi", "expression": "SUM([sales.amount])"}, {"name": YTD, "expression": "YTD([Ricavi])"}])
    return F.World(storage, engine=engine, model_json=m, sales=CAL_SALES, cal=CAL)


def calc_world(storage, engine) -> F.World:
    return world(storage, engine, attributes=[*model()["attributes"], {"name": "Mese num", "table": "sales", "expression": "MONTH([sales.date])"}])


@pytest.mark.parametrize("engine", ENGINES)
def test_an_attribute_calculated_from_the_date_in_the_grain_does_not_break_the_accumulation(storage, engine):
    rows = rows_of(calc_world(storage, engine), [Y, M, "Mese num"], ["Ricavi", YTD], filters=[Y26])
    check(rows, [Y, M, "Mese num"], YTD, {(2026, 1, 1): 120.0, (2026, 2, 2): 260.0, (2026, 3, 3): 360.0})
    rows = rows_of(calc_world(storage, engine), ["Mese num", Y, M, "Regione"], [YTD], filters=[Y26])
    check(rows, ["Mese num", Y, M, "Regione"], YTD, {(1, 2026, 1, "Nord"): 120.0, (2, 2026, 2, "Nord"): 200.0, (2, 2026, 2, "Sud"): 60.0, (3, 2026, 3, "Sud"): 160.0})


@pytest.mark.parametrize("engine", ENGINES)
def test_a_column_of_the_calendar_table_in_the_grain_does_not_break_it_either(storage, engine):
    w = calendar_world(storage, engine)
    rows = rows_of(w, [Y, M, "Nome mese"], ["Ricavi", YTD], filters=[Y26])
    check(rows, [Y, M, "Nome mese"], "Ricavi", {(2026, 1, "Gen"): 120.0, (2026, 2, "Feb"): 140.0, (2026, 3, "Mar"): 100.0})
    check(rows, [Y, M, "Nome mese"], YTD, {(2026, 1, "Gen"): 120.0, (2026, 2, "Feb"): 260.0, (2026, 3, "Mar"): 360.0})
    # the December before: its own year
    rows = rows_of(w, [Y, M, "Nome mese"], [YTD])
    check(rows, [Y, M, "Nome mese"], YTD, {(2025, 12, "Dic"): 7.0, (2026, 1, "Gen"): 120.0, (2026, 2, "Feb"): 260.0, (2026, 3, "Mar"): 360.0})


@pytest.mark.parametrize("engine", ENGINES)
def test_a_filter_on_an_attribute_made_from_the_date_stays_in_the_accumulation_and_the_answer_says_so(storage, engine):
    for make, attr, value in ((calendar_world, "Nome mese", "Mar"), (calc_world, "Mese num", 3)):
        w = make(storage, engine)
        answer = w.query({"measures": ["Ricavi", YTD], "attributes": [Y, M], "filters": [Y26, {"attribute": attr, "op": "=", "value": value}]})
        check(answer["rows"], [Y, M], YTD, {(2026, 3): 100.0})  # March's rows only: the filter is not widened
        [warn] = [x for x in answer["warnings"] if x["code"] == "ytd_filter_kept"]
        assert f"«{attr}»" in warn["message"] and "Filter on «Data.month»" in warn["message"]
        # the filter on the month is widened, and says nothing
        answer = w.query({"measures": [YTD], "attributes": [Y, M], "filters": [Y26, {"attribute": M, "op": "=", "value": 3}]})
        check(answer["rows"], [Y, M], YTD, {(2026, 3): 360.0})
        assert not [x for x in answer["warnings"] if x["code"] == "ytd_filter_kept"]
        # no warning when the measure has no YTD
        answer = w.query({"measures": ["Ricavi"], "attributes": [Y, M], "filters": [Y26, {"attribute": attr, "op": "=", "value": value}]})
        assert not [x for x in answer["warnings"] if x["code"] == "ytd_filter_kept"]


# ── the cap of window columns counts the year to date's ──────────────────────
def many(n: int) -> str:
    return " + ".join(f"SUM([sales.amount] * {i})" for i in range(1, n + 1))


def test_the_window_columns_of_the_year_to_date_count_toward_the_cap_of_eight(storage):
    ms = [{"name": "Ricavi", "expression": "SUM([sales.amount])"}, {"name": "Y8", "expression": f"YTD({many(8)})"}, {"name": "Y9", "expression": f"YTD({many(9)})"},
          {"name": "Y5", "expression": f"YTD({many(5)})"}, {"name": "R4", "expression": f"RUNNING({many(4)})"}]
    w = F.World(storage, model_json=base_model(measures=ms), sales=SALES)
    q = {"attributes": YM}
    assert w.compile({**q, "measures": ["Y8"]})["plan"]
    with pytest.raises(ModelError, match="^the question asks for 9 window columns .* the limit is 8"):
        w.compile({**q, "measures": ["Y9"]})
    with pytest.raises(ModelError, match="^the question asks for 9 window columns"):
        w.compile({**q, "measures": ["Y5", "R4"]})  # 5 in the branch and 4 in the answer
    assert w.compile({**q, "measures": ["Y5"]})["plan"]


# ── «ask as» ─────────────────────────────────────────────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_asking_as_the_nordista_gives_nords_year_to_date(storage, engine):
    w = ruled(storage, engine)
    w.model["measures"] = model()["measures"]
    q = {"measures": [YTD, "Da inizio anno media"], "attributes": YM, "filters": [year_is(2025, 2026)]}
    got = w.query(q, asker={"login": "", "email": "", "groups": ["nordista"]}, permissions=w.permissions)["rows"]
    check(got, YM, YTD, {(2025, 1): 100.0, (2025, 2): 150.0, (2026, 1): 120.0, (2026, 2): 200.0})
    check(got, YM, "Da inizio anno media", {(2025, 1): 100.0, (2025, 2): 75.0, (2026, 1): 120.0, (2026, 2): 100.0})
