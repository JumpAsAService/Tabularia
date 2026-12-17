"""PREVIOUSYEAR(YTD(m)), the year to date of a year ago, against a hand-made oracle (docs/specs/semantic-measures-context.md).

The facts are the eight rows of the spec's table (as test_semantic_ytd_oracle.py); every expected value is a literal worked out by hand.

    by month (all regions)   2024 Feb 30   2025 Jan 140 Feb 50   2026 Jan 120 Feb 140 Mar 100
    the year to date a year ago, shown on the cells of 2026: Jan 140, Feb 190, Mar 190 (March 2025 has no row: the year had 190)
"""
from __future__ import annotations

import datetime as dt
import random

import polars as pl
import pytest
import sqlglot

from app.semantic import check as semcheck
from app.semantic import model as semmodel
from app.semantic.model import ModelError
from tests import semantic_fixtures as F
from tests.test_semantic_context_oracle import ENGINES, SALES, SCHEMA, Y, M, N, ask, check, close, joins, ruled
from tests.test_semantic_context_oracle import model as base_model
from tests.test_semantic_ytd_oracle import DAY, QUARTER, WEEK, YM, Y26, on_date, year_is

D = dt.date
PY = "Da inizio anno prima"
MEASURES = {
    "Ricavi": "SUM([sales.amount])", "Clienti": "COUNTDISTINCT([sales.customer])", "Media": "AVG([sales.amount])", "Righe": "COUNT()",
    "Minimo": "MIN([sales.amount])", "Massimo": "MAX([sales.amount])", "Grandi": "SUMIF([sales.amount] > 90, [sales.amount])",
    "Per riga": "[Ricavi] / [Righe]",
    "Da inizio anno": "YTD([Ricavi])", PY: "PREVIOUSYEAR(YTD([Ricavi]))", "Prima da inizio anno": "PREVIOUSYEAR([Da inizio anno])",
    "Diretta": "PREVIOUSYEAR(YTD(SUM([sales.amount])))", "Nominata": 'PREVIOUSYEAR(YTD([Ricavi], "Data"), "Data")',
    "Nominata dentro": 'PREVIOUSYEAR(YTD([Ricavi], "Data"))', "Nominata fuori": 'PREVIOUSYEAR(YTD([Ricavi]), "Data")',
    "PY media": "PREVIOUSYEAR(YTD([Media]))", "PY righe": "PREVIOUSYEAR(YTD([Righe]))", "PY minimo": "PREVIOUSYEAR(YTD([Minimo]))",
    "PY massimo": "PREVIOUSYEAR(YTD([Massimo]))", "PY grandi": "PREVIOUSYEAR(YTD([Grandi]))", "PY per riga": "PREVIOUSYEAR(YTD([Per riga]))",
    "Crescita": "[Da inizio anno] / PREVIOUSYEAR(YTD([Ricavi])) - 1", "PY clienti": "PREVIOUSYEAR(YTD([Clienti]))",
    "Prima": "PREVIOUSYEAR([Ricavi])", "Totale": "TOTAL([Ricavi])", "Cumulato": "RUNNING([Ricavi])",
}


def model(**changes) -> dict:
    return base_model(**{"measures": [{"name": k, "expression": v} for k, v in MEASURES.items()], **changes})


def world(storage, engine="duckdb", sales=SALES, **changes) -> F.World:
    return F.World(storage, engine=engine, model_json=model(**changes), sales=sales)


def rows_of(w: F.World, keys: list[str], measures: list[str], **q) -> list[dict]:
    return w.rows({"measures": measures, "attributes": keys, **q})


# ── the oracle ───────────────────────────────────────────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_the_year_to_date_of_a_year_ago_has_the_accumulation_of_a_period_with_no_rows(storage, engine):
    w = world(storage, engine)
    rows = rows_of(w, YM, ["Ricavi", "Da inizio anno", PY], filters=[Y26])
    check(rows, YM, "Da inizio anno", {(2026, 1): 120.0, (2026, 2): 260.0, (2026, 3): 360.0})
    # March 2025 has no row, and its year to date is the year's so far, February's
    check(rows, YM, PY, {(2026, 1): 140.0, (2026, 2): 190.0, (2026, 3): 190.0})
    # the filter on the month is not applied to the accumulation, nor to the year before's
    rows = rows_of(w, YM, [PY], filters=[Y26, {"attribute": M, "op": "=", "value": 3}])
    check(rows, YM, PY, {(2026, 3): 190.0})
    rows = rows_of(w, YM, [PY], filters=[Y26, {"attribute": M, "op": "in", "values": [2, 3]}])
    check(rows, YM, PY, {(2026, 2): 190.0, (2026, 3): 190.0})
    # every way of writing it is the same measure
    rows = rows_of(w, YM, [PY, "Prima da inizio anno", "Diretta", "Nominata", "Nominata dentro", "Nominata fuori"], filters=[Y26])
    for name in ("Prima da inizio anno", "Diretta", "Nominata", "Nominata dentro", "Nominata fuori"):
        check(rows, YM, name, {(2026, 1): 140.0, (2026, 2): 190.0, (2026, 3): 190.0})


@pytest.mark.parametrize("engine", ENGINES)
def test_a_year_with_no_rows_a_year_ago_is_null_and_a_period_only_the_year_before_had_is_not_a_cell(storage, engine):
    w = world(storage, engine)
    rows = rows_of(w, YM, ["Ricavi", PY])
    check(rows, YM, PY, {(2024, 2): N, (2025, 1): N, (2025, 2): 30.0, (2026, 1): 140.0, (2026, 2): 190.0, (2026, 3): 190.0})  # 2024: no 2023
    assert rows_of(w, YM, [PY], filters=[year_is(1999, op="=")]) == []
    # Sud sold in January 2025 only: the cells of 2026 are February and March, January is not added though the year before had it
    k = [Y, M, "Regione"]
    rows = rows_of(w, k, ["Ricavi", PY], filters=[Y26, {"attribute": "Regione", "op": "=", "value": "Sud"}])
    check(rows, k, "Ricavi", {(2026, 2, "Sud"): 60.0, (2026, 3, "Sud"): 100.0})
    check(rows, k, PY, {(2026, 2, "Sud"): 40.0, (2026, 3, "Sud"): 40.0})
    rows = rows_of(w, k, [PY], filters=[Y26])
    check(rows, k, PY, {(2026, 1, "Nord"): 100.0, (2026, 2, "Nord"): 150.0, (2026, 2, "Sud"): 40.0, (2026, 3, "Sud"): 40.0})


@pytest.mark.parametrize("engine", ENGINES)
def test_the_29th_of_february_stays_in_the_accumulation_of_its_year(storage, engine):
    w = world(storage, engine)
    rows = rows_of(w, YM, ["Ricavi", PY], filters=[year_is(2025, op="=")])
    check(rows, YM, PY, {(2025, 1): N, (2025, 2): 30.0})  # February 2024's 30 is the 29th


FEB = pl.DataFrame({"id": [1, 2, 3], "date": [D(2024, 2, 29), D(2025, 2, 28), D(2025, 3, 1)], "region": ["Nord"] * 3, "customer": ["c1"] * 3,
                    "amount": [10.0, 2.0, 5.0]})


@pytest.mark.parametrize("engine", ENGINES)
def test_by_day_the_cells_go_back_a_day_and_the_29th_is_in_the_year_before_s_accumulation(storage, engine):
    w = world(storage, engine, sales=FEB)
    for key in (DAY, "Data"):
        rows = rows_of(w, [key], ["Ricavi", PY])
        # 2025-02-28 compares with 2024-02-28 (nothing yet), 2025-03-01 with 2024-03-01, which has 29 February's 10; the 29th has no day
        check(rows, [key], PY, {(D(2024, 2, 29),): N, (D(2025, 2, 28),): N, (D(2025, 3, 1),): 10.0})
    rows = rows_of(w, [DAY], [PY], filters=[year_is(2025, op="=")])
    check(rows, [DAY], PY, {(D(2025, 2, 28),): N, (D(2025, 3, 1),): 10.0})


@pytest.mark.parametrize("engine", ENGINES)
def test_by_day_with_the_year_to_date_of_the_days_of_a_year_ago(storage, engine):
    rows = rows_of(world(storage, engine), [DAY], ["Ricavi", PY], filters=[Y26])
    # 2025: the 5th of January 40, the 10th 100, the 15th of February 50
    check(rows, [DAY], PY, {(D(2026, 1, 20),): 140.0, (D(2026, 2, 10),): 140.0, (D(2026, 2, 25),): 190.0, (D(2026, 3, 2),): 190.0})
    # a filter on the days of the question does not cut the year before's accumulation
    rows = rows_of(world(storage, engine), [DAY], [PY], filters=[on_date("between", "2026-02-10", "2026-02-25")])
    check(rows, [DAY], PY, {(D(2026, 2, 10),): 140.0, (D(2026, 2, 25),): 190.0})


@pytest.mark.parametrize("engine", ENGINES)
def test_the_year_is_pinned_by_a_filter_and_the_months_of_other_years_are_not_added(storage, engine):
    w = world(storage, engine)
    for flt in ([Y26], [year_is(2026)], [on_date("between", "2026-02-01", "2026-03-31")]):
        rows = rows_of(w, [M], [PY], filters=flt)
        assert {k: v for k, v in cells(rows, [M], PY).items() if k in ((2,), (3,))} == {(2,): 190.0, (3,): 190.0}
    rows = rows_of(w, [M, "Regione"], [PY], filters=[Y26])
    check(rows, [M, "Regione"], PY, {(1, "Nord"): 100.0, (2, "Nord"): 150.0, (2, "Sud"): 40.0, (3, "Sud"): 40.0})


def cells(rows, keys, measure):
    return {tuple(r[k] for k in keys): r[measure] for r in rows}


QUARTERS = pl.DataFrame({"id": [1, 2, 3, 4], "date": [D(2025, 1, 15), D(2025, 4, 15), D(2025, 8, 1), D(2026, 4, 20)], "region": ["Nord"] * 4,
                         "customer": ["c1"] * 4, "amount": [10.0, 20.0, 40.0, 1.0]})


@pytest.mark.parametrize("engine", ENGINES)
def test_by_quarter(storage, engine):
    rows = rows_of(world(storage, engine, sales=QUARTERS), [Y, QUARTER], ["Ricavi", PY])
    # 2026 Q2 compares with the year to date of 2025 at the end of Q2: 10 + 20; 2025's quarters have no 2024
    check(rows, [Y, QUARTER], PY, {(2025, 1): N, (2025, 2): N, (2025, 3): N, (2026, 2): 30.0})


# ── every kind of measure ────────────────────────────────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_every_kind_of_measure_accumulates_its_parts_a_year_ago(storage, engine):
    f = [Y26]
    rows = rows_of(world(storage, engine), YM, ["PY media", "PY righe", "PY minimo", "PY massimo", "PY grandi", "PY per riga"], filters=f)
    # 2025: January 100 and 40, February 50 (50 + 100 + 40 = 190 in three rows); no March
    check(rows, YM, "PY media", {(2026, 1): 70.0, (2026, 2): 190 / 3, (2026, 3): 190 / 3})
    check(rows, YM, "PY righe", {(2026, 1): 2, (2026, 2): 3, (2026, 3): 3})
    check(rows, YM, "PY minimo", {(2026, 1): 40.0, (2026, 2): 40.0, (2026, 3): 40.0})
    check(rows, YM, "PY massimo", {(2026, 1): 100.0, (2026, 2): 100.0, (2026, 3): 100.0})
    check(rows, YM, "PY grandi", {(2026, 1): 100.0, (2026, 2): 100.0, (2026, 3): 100.0})  # one amount over 90
    check(rows, YM, "PY per riga", {(2026, 1): 70.0, (2026, 2): 190 / 3, (2026, 3): 190 / 3})
    rows = rows_of(world(storage, engine), YM, ["Crescita"], filters=f)
    check(rows, YM, "Crescita", {(2026, 1): 120 / 140 - 1, (2026, 2): 260 / 190 - 1, (2026, 3): 360 / 190 - 1})


# ── truncation, row rules, the asker, pivots ─────────────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_limit_cuts_neither_the_branch_nor_the_grid(storage, engine):
    w = world(storage, engine)
    answer = w.query({"measures": ["Ricavi", PY], "attributes": YM, "filters": [Y26], "limit": 1})
    assert answer["truncated"] is True and [(r[M], r[PY]) for r in answer["rows"]] == [(1, 140.0)]
    answer = w.query({"measures": [PY], "attributes": YM, "filters": [Y26], "sort": [{"by": M, "direction": "desc"}], "limit": 1})
    assert answer["truncated"] is True and [(r[M], r[PY]) for r in answer["rows"]] == [(3, 190.0)]  # the cell of March, with January's and February's rows
    answer = w.query({"measures": [PY], "attributes": YM, "limit": 2})
    assert [(r[Y], r[M], r[PY]) for r in answer["rows"]] == [(2024, 2, None), (2025, 1, None)]


@pytest.mark.parametrize("engine", ENGINES)
def test_an_asker_who_sees_nord_gets_nords_year_to_date_a_year_ago_never_the_whole(storage, engine):
    w = ruled(storage, engine)
    w.model["measures"] = model()["measures"]
    rows = ask(w, "nordista", ["Ricavi", PY], YM, filters=[Y26])
    check(rows, YM, PY, {(2026, 1): 100.0, (2026, 2): 150.0})  # not 140 / 190: Sud's January 2025 is not the asker's
    boss = ask(w, "boss", [PY], YM, filters=[Y26])
    check(boss, YM, PY, {(2026, 1): 140.0, (2026, 2): 190.0, (2026, 3): 190.0})
    got = w.query({"measures": [PY], "attributes": YM, "filters": [Y26]}, asker={"login": "", "email": "", "groups": ["nordista"]},
                  permissions=w.permissions)["rows"]
    check(got, YM, PY, {(2026, 1): 100.0, (2026, 2): 150.0})


@pytest.mark.parametrize("engine", ENGINES)
def test_a_pivot_accumulates_each_column_by_itself(storage, engine):
    w = world(storage, engine)
    answer = w.query({"measures": [PY], "attributes": [M], "columns": ["Regione"], "filters": [Y26]})
    names = [c["name"] for c in answer["columns"] if c["name"] != M]
    rows = {r[M]: r for r in answer["rows"]}
    nord, sud = (sorted(n for n in names if x in n)[0] for x in ("Nord", "Sud"))
    assert [rows[m][nord] for m in (1, 2, 3)] == [100.0, 150.0, None]
    assert [rows[m][sud] for m in (1, 2, 3)] == [None, 40.0, 40.0]
    answer = w.query({"measures": [PY], "attributes": [M], "columns": [Y]})
    names = [c["name"] for c in answer["columns"] if c["name"] != M]
    rows = {r[M]: r for r in answer["rows"]}
    y25, y26 = (sorted(n for n in names if str(y) in n)[0] for y in (2025, 2026))
    assert [rows[m][y26] for m in (1, 2, 3)] == [140.0, 190.0, 190.0]
    assert [rows[m][y25] for m in (1, 2)] == [None, 30.0]


NULLS_PY = pl.DataFrame({
    "id": [1, 2, 3, 4, 5, 6, 7], "date": [D(2024, 1, 10), D(2024, 2, 10), D(2025, 1, 10), D(2025, 2, 10), None, D(2024, 1, 20), D(2025, 3, 1)],
    "region": ["Nord", "Nord", "Nord", "Nord", "Nord", None, None], "customer": ["c"] * 7, "amount": [5.0, 7.0, 1.0, 2.0, 40.0, 9.0, 3.0],
})


@pytest.mark.parametrize("engine", ENGINES)
def test_rows_with_no_date_are_out_and_a_null_region_has_its_own_accumulation(storage, engine):
    k = ["Regione", Y, M]
    rows = rows_of(world(storage, engine, sales=NULLS_PY), k, ["Ricavi", PY])
    check(rows, k, PY, {("Nord", 2024, 1): N, ("Nord", 2024, 2): N, ("Nord", 2025, 1): 5.0, ("Nord", 2025, 2): 12.0, ("Nord", N, N): N,
                        (N, 2024, 1): N, (N, 2025, 3): 9.0})


# ── aggregates, the wide table, the prefilters ───────────────────────────────
@pytest.mark.parametrize("engine", ["duckdb", "chdb"])
def test_an_aggregate_answers_it_when_it_has_the_year_and_gives_the_tables_cells(storage, engine):
    from tests.test_semantic_aggregates import both, written
    from tests.test_semantic_context_oracle import modelled_aggregates

    w = F.World(storage, engine=engine, model_json={**modelled_aggregates(["Regione", Y, M, "Cliente"]), "measures": model()["measures"]}, sales=SALES)
    offered = written(w)
    q = {"measures": ["Ricavi", PY, "PY media", "PY per riga", "PY minimo", "PY grandi", "Crescita"], "attributes": YM}
    answer = both(w, offered, q, "g0")
    assert {(r[Y], r[M]): r[PY] for r in answer["rows"]} == {(2024, 2): None, (2025, 1): None, (2025, 2): 30.0, (2026, 1): 140.0, (2026, 2): 190.0, (2026, 3): 190.0}
    both(w, offered, {**q, "filters": [Y26, {"attribute": M, "op": "=", "value": 3}]}, "g0")
    both(w, offered, {**q, "attributes": [Y, M, "Regione"], "filters": [year_is(2025, 2026)]}, "g0")
    both(w, offered, {**q, "attributes": [M], "filters": [Y26]}, "g0")
    with pytest.raises(ModelError, match="YTD cannot add up"):
        w.query({"measures": ["PY clienti"], "attributes": YM}, aggregates=offered, flat=w.flat)


def test_an_aggregate_without_the_year_leaves_it_to_the_tables(storage):
    from tests.test_semantic_aggregates import both, written
    from tests.test_semantic_context_oracle import modelled_aggregates

    w = F.World(storage, model_json={**modelled_aggregates(["Regione", DAY, M]), "measures": model()["measures"]}, sales=SALES)
    both(w, written(w), {"measures": [PY], "attributes": [M], "filters": [on_date("between", "2026-02-01", "2026-03-31", attribute=DAY)]}, None)


def test_the_wide_table_gives_the_same_cells(storage):
    from tests.test_semantic_aggregates import written

    w = F.World(storage, model_json=model(), sales=SALES)
    written(w)
    for q in ({"measures": ["Ricavi", PY, "PY media", "Crescita"], "attributes": [Y, M, "Regione"]},
              {"measures": [PY, "Prima da inizio anno"], "attributes": YM, "filters": [Y26]},
              {"measures": [PY], "attributes": [DAY], "filters": [on_date("<=", "2026-01-31")]}):
        live, flat = w.query(q), w.query(q, flat=w.flat)
        assert len(live["rows"]) == len(flat["rows"]) > 0
        for a, b in zip(live["rows"], flat["rows"]):
            assert a.keys() == b.keys() and all(close(a[k], b[k]) if isinstance(a[k], float) or isinstance(b[k], float) else a[k] == b[k] for k in a), (a, b)


# ── branches: shared, counted ────────────────────────────────────────────────
def test_every_year_to_date_of_a_year_ago_is_one_branch_and_the_others_have_theirs(storage):
    w = world(storage)
    plan = w.compile({"measures": [PY, "Prima da inizio anno", "Diretta", "PY media", "PY per riga"], "attributes": YM})["plan"]
    assert len(joins(plan)) == 1
    [j] = joins(plan)
    ops = j["params"]["right"]["operations"]
    [full] = [o for o in ops if o["type"] == "join"]
    assert full["params"]["how"] == "full" and full["params"]["right"]["operations"]  # the grid: the branch in full with the cells
    # the year to date, the year before and the year to date a year ago are three
    assert len(joins(w.compile({"measures": [PY, "Da inizio anno", "Prima"], "attributes": YM, "filters": [Y26]})["plan"])) == 3


def test_the_branch_counts_among_the_six_contexts_and_its_windows_among_the_eight(storage):
    attrs = [{"name": f"A{i}", "table": "sales", "column": "customer"} for i in range(6)]
    attrs.append({"name": "Data", "table": "sales", "column": "date", "dates": True})
    ms = [{"name": "R", "expression": "SUM([sales.amount])"}, {"name": "P", "expression": "PREVIOUSYEAR(YTD([R]))"}]
    ms += [{"name": f"T{i}", "expression": f'TOTAL([R], "A{i}")'} for i in range(6)]
    many = lambda n: " + ".join(f"SUM([sales.amount] * {i})" for i in range(1, n + 1))  # noqa: E731
    ms += [{"name": "P9", "expression": f"PREVIOUSYEAR(YTD({many(9)}))"}, {"name": "P5", "expression": f"PREVIOUSYEAR(YTD({many(5)}))"},
           {"name": "R4", "expression": f"RUNNING({many(4)})"}]
    w = F.World(storage, model_json=F.model(tables=[], hierarchies=[], attributes=attrs, measures=ms), sales=SALES)
    grain = [*(f"A{i}" for i in range(6)), "Data.year", "Data.month"]
    assert len(joins(w.compile({"measures": ["P", "T0", "T1", "T2", "T3", "T4"], "attributes": grain})["plan"])) == 6
    with pytest.raises(ModelError, match="7 different views of the measures"):
        w.compile({"measures": ["P", *(f"T{i}" for i in range(6))], "attributes": grain})
    with pytest.raises(ModelError, match="^the question asks for 9 window columns .* the limit is 8"):
        w.compile({"measures": ["P9"], "attributes": YM})
    with pytest.raises(ModelError, match="^the question asks for 9 window columns"):
        w.compile({"measures": ["P5", "R4"], "attributes": YM})
    assert w.compile({"measures": ["P5"], "attributes": YM})["plan"]


# ── attributes made from the date ────────────────────────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_an_attribute_made_from_the_date_does_not_break_it_and_its_filter_warns_once(storage, engine):
    attrs = [*model()["attributes"], {"name": "Mese num", "table": "sales", "expression": "MONTH([sales.date])"}]
    w = world(storage, engine, attributes=attrs)
    rows = rows_of(w, [Y, M, "Mese num"], [PY], filters=[Y26])
    check(rows, [Y, M, "Mese num"], PY, {(2026, 1, 1): 140.0, (2026, 2, 2): 190.0, (2026, 3, 3): 190.0})
    answer = w.query({"measures": [PY], "attributes": YM, "filters": [Y26, {"attribute": "Mese num", "op": "=", "value": 3}]})
    [warn] = [x for x in answer["warnings"] if x["code"].endswith("filter_kept") or x["code"] == "previous_year_filter_not_moved"]
    assert warn["code"] == "previous_ytd_filter_kept"
    assert warn["message"] == ("The filter on «Mese num» is applied as it is to the year before and to its accumulation (it is no level of «Data»): "
                               "the year to date a year ago sees only its rows, and may be empty. Filter on «Data.month» or another level of «Data» instead.")
    assert not [x for x in w.query({"measures": [PY], "attributes": YM, "filters": [Y26, {"attribute": M, "op": "=", "value": 3}]})["warnings"]
                if x["code"] in ("previous_year_filter_not_moved", "ytd_filter_kept", "previous_ytd_filter_kept")]


# a weekday: the same day a year before is another one, so an attribute made from the date next to the day must not split the period
WEEKDAYS = pl.DataFrame({"id": [1, 2, 3, 4], "date": [D(2025, 1, 10), D(2025, 3, 2), D(2026, 3, 2), D(2026, 3, 3)], "region": ["Nord"] * 4,
                         "customer": ["c"] * 4, "amount": [5.0, 100.0, 1.0, 2.0]})
WEEKDAY = {"name": "Giorno sett", "table": "sales", "expression": "WEEKDAY([sales.date])"}


@pytest.mark.parametrize("engine", ENGINES)
def test_an_attribute_whose_value_changes_between_the_years_is_no_key_of_the_grid(storage, engine):
    w = world(storage, engine, sales=WEEKDAYS, attributes=[*model()["attributes"], WEEKDAY])
    only_day = cells(rows_of(w, [DAY], [PY], filters=[Y26]), [DAY], PY)
    assert only_day == {(D(2026, 3, 2),): 105.0, (D(2026, 3, 3),): 105.0}
    # next to the day: every cell has the accumulation of its own day of the year before, whatever its weekday says
    rows = rows_of(w, [DAY, "Giorno sett"], ["Ricavi", PY], filters=[Y26])
    assert len(rows) == 2 and {r[DAY]: r[PY] for r in rows} == {D(2026, 3, 2): 105.0, D(2026, 3, 3): 105.0}
    rows = rows_of(w, ["Giorno sett", Y, M], [PY], filters=[Y26])
    assert len(rows) == 2 and all(r[PY] == 105.0 for r in rows)  # the two days of March have two weekdays, one month
    rows = rows_of(w, [Y, M], [PY], filters=[Y26])
    check(rows, YM, PY, {(2026, 3): 105.0})


@pytest.mark.parametrize("engine", ENGINES)
def test_a_column_of_a_calendar_table_next_to_the_date_does_not_either(storage, engine):
    cal = pl.DataFrame({"d": [D(2025, 1, 15), D(2025, 2, 10), D(2026, 1, 20), D(2026, 3, 2)], "mname": ["Gen", "Feb", "Gen", "Mar"],
                        "dow": ["mer", "lun", "mar", "lun"]})
    frame = pl.DataFrame({"id": [1, 2, 3, 4], "dk": cal["d"], "amount": [10.0, 20.0, 120.0, 60.0]})
    m = F.model(tables=[{"alias": "cal", "datasource_id": 2, "join": {"from": "sales", "on": [["dk", "d"]]}}], hierarchies=[],
                attributes=[{"name": "Data", "table": "cal", "column": "d", "dates": True}, {"name": "Nome mese", "table": "cal", "column": "mname"},
                            {"name": "Giorno", "table": "cal", "column": "dow"}],
                measures=[{"name": "Ricavi", "expression": "SUM([sales.amount])"}, {"name": PY, "expression": "PREVIOUSYEAR(YTD([Ricavi]))"}])
    w = F.World(storage, engine=engine, model_json=m, sales=frame, cal=cal)
    rows = rows_of(w, [Y, M, "Nome mese"], [PY], filters=[Y26])
    check(rows, [Y, M, "Nome mese"], PY, {(2026, 1, "Gen"): 10.0, (2026, 3, "Mar"): 30.0})
    rows = rows_of(w, [DAY, "Giorno"], [PY], filters=[Y26])  # 2026-01-20 is a Tuesday, 2025-01-20 a Monday: no matter
    assert {r[DAY]: r[PY] for r in rows} == {D(2026, 1, 20): 10.0, D(2026, 3, 2): 30.0} and len(rows) == 2


# ── the forms the random oracle covers ───────────────────────────────────────
def level(d, name):
    if d is None:
        return None
    return {Y: d.year, M: d.month, QUARTER: (d.month - 1) // 3 + 1, DAY: d, "Data": d, WEEK: d - dt.timedelta(days=d.weekday())}[name]


def passes(row, f):
    attr, op = f["attribute"], f["op"]
    v = row["region"] if attr == "Regione" else level(row["date"], attr)
    val, vals = f.get("value"), f.get("values")
    conv = lambda x: D.fromisoformat(x) if isinstance(x, str) and attr in (DAY, "Data", WEEK) else x  # noqa: E731
    if op == "not_null":
        return v is not None
    if v is None:
        return False
    if op == "=":
        return v == conv(val)
    if op == "!=":
        return v != conv(val)
    if op == "in":
        return v in [conv(x) for x in vals]
    if op == "between":
        return conv(vals[0]) <= v <= conv(vals[1])
    return {"<": v < conv(val), "<=": v <= conv(val), ">": v > conv(val), ">=": v >= conv(val)}[op]


def pinned(filters):
    for f in filters:
        if f["attribute"] == Y and f["op"] == "=":
            return f["value"]
        if f["attribute"] in ("Data", DAY) and f["op"] == "between" and f["values"][0][:4] == f["values"][1][:4]:
            return int(f["values"][0][:4])
    return None


def brute_force(rows, grain, filters):
    """The year to date of a year ago for every cell, by definition: the rows of the year before the cell's, up to its period (a day a
    year back, the 29th of February having none), of the same region when the region is in the grain, passing the filters that are not
    on the date (those on the date are the cell's own: they are moved back and widened, so they let through the year before)."""
    seen = [r for r in rows if all(passes(r, f) for f in filters)]
    cells = {tuple(level(r["date"], g) if g != "Regione" else r["region"] for g in grain) for r in seen}
    others = [f for f in filters if f["attribute"] == "Regione"]
    out = {}
    for c in cells:
        key = dict(zip(grain, c))
        if any(v is None for g, v in key.items() if g != "Regione"):
            out[c] = None
            continue
        if Y in key:
            year = key[Y]
        elif DAY in key or "Data" in key:
            year = (key.get(DAY) or key.get("Data")).year
        else:
            year = pinned(filters)
        if DAY in key or "Data" in key:
            day = key.get(DAY) or key.get("Data")
            try:
                end = D(day.year - 1, day.month, day.day)
            except ValueError:
                out[c] = None
                continue
            ok = lambda r: r["date"] <= end  # noqa: E731
        elif M in key:
            ok = lambda r, m=key[M]: r["date"].month <= m  # noqa: E731
        else:
            ok = lambda r, q=key[QUARTER]: (r["date"].month - 1) // 3 + 1 <= q  # noqa: E731
        total = None
        for r in rows:
            if r["date"] is None or r["date"].year != year - 1 or not ok(r):
                continue
            if "Regione" in key and r["region"] != key["Regione"]:
                continue
            if all(passes(r, f) for f in others):
                total = (total or 0.0) + r["amount"]
        out[c] = total
    return out


def random_sales(seed=7, n=90):
    rnd = random.Random(seed)
    dates, regions, amounts = [], [], []
    for _ in range(n):
        d = D(rnd.choice([2023, 2024, 2025, 2026]), 1, 1) + dt.timedelta(days=rnd.randrange(0, 365))
        dates.append(None if rnd.random() < 0.05 else d)
        regions.append(rnd.choice(["Nord", "Sud", None]))
        amounts.append(float(rnd.randrange(1, 100)))
    # 29 February 2024 and its neighbours
    dates += [D(2024, 2, 29), D(2024, 2, 28), D(2025, 2, 28), D(2025, 3, 1), D(2024, 3, 1), D(2026, 2, 28)]
    regions += ["Nord", "Sud", "Nord", "Nord", "Sud", "Nord"]
    amounts += [1000.0, 2000.0, 3000.0, 4000.0, 5000.0, 6000.0]
    return pl.DataFrame({"id": list(range(len(dates))), "date": dates, "region": regions, "customer": ["c"] * len(dates), "amount": amounts})


def f_(attr, op, *v):
    return {"attribute": attr, "op": op, **({"values": list(v)} if op in ("in", "between") else {"value": v[0]})}


QUESTIONS = [
    ([Y, M], []), ([Y, M], [f_(Y, "=", 2026)]),
    ([Y, M], [f_("Data", "between", "2025-03-01", "2026-02-28")]),  # across a year end
    ([Y, M], [f_("Data", "between", "2025-12-15", "2026-01-15")]),
    ([Y, M], [f_("Data", ">=", "2024-02-29")]), ([Y, M], [f_("Data", "<=", "2024-02-29")]), ([Y, M], [f_(Y, "!=", 2025)]),
    ([Y, M], [f_(M, "in", 2, 3), f_("Regione", "=", "Nord")]), ([Y, QUARTER], []), ([Y, QUARTER, M], [f_(Y, ">=", 2025)]),
    ([Y, QUARTER, M], []), ([QUARTER], [f_("Data", "between", "2026-01-01", "2026-12-31")]), ([QUARTER], [f_(Y, "=", 2026)]),
    ([DAY], [f_(Y, "in", 2025, 2026)]), (["Data"], [f_("Data", "between", "2025-02-20", "2025-03-05")]),
    ([Y, DAY], [f_("Data", "between", "2025-02-20", "2025-03-05")]), ([Y, DAY], [f_(Y, "between", 2025, 2026), f_("Regione", "in", "Nord")]),
    ([M], [f_(Y, "=", 2026)]), ([M, "Regione"], [f_(Y, "=", 2025)]), (["Regione", Y, M], []), ([Y, M, "Regione"], [f_("Regione", "!=", "Sud")]),
    ([M], [f_(Y, "=", 2025), f_(M, "=", 3)]), ([DAY], [f_("Data", ">", "2025-02-27"), f_("Data", "<", "2025-03-03")]),
    ([Y, M], [f_("Data", "<", "2026-01-01"), f_("Data", ">=", "2025-01-01")]), ([DAY, "Regione"], [f_(Y, "=", 2025)]),
    ([DAY], [f_(WEEK, "=", "2025-02-24")]), ([DAY], [f_(WEEK, "=", "2025-02-24"), f_(Y, "=", 2025)]),  # a week filter: the cells', not the accumulation's
    ([Y, M], [f_(WEEK, "in", "2026-01-19", "2025-02-24")]),
]


@pytest.mark.parametrize("engine", ENGINES)
def test_every_form_agrees_with_the_brute_force_definition(storage, engine):
    sales = random_sales()
    w = world(storage, engine, sales=sales)
    rows = sales.to_dicts()
    bad = []
    for grain, filters in QUESTIONS:
        got = {tuple(r[g] for g in grain): r[PY] for r in rows_of(w, grain, [PY], filters=filters)}
        want = brute_force(rows, grain, filters)
        if got.keys() != want.keys():
            bad.append((grain, filters, "keys", sorted(set(got) ^ set(want), key=str)[:5]))
        else:
            diff = [(k, got[k], want[k]) for k in want if not close(got[k], want[k])]
            if diff:
                bad.append((grain, filters, "values", diff[:5]))
    assert not bad, bad


@pytest.mark.parametrize("engine", ENGINES)
def test_a_date_time_is_accumulated_by_its_day_level(storage, engine):
    frame = SALES.with_columns((pl.col("date").cast(pl.Datetime("us")) + pl.duration(hours=13)).alias("date"))
    w = world(storage, engine, sales=frame)
    rows = rows_of(w, YM, [PY], filters=[Y26])
    check(rows, YM, PY, {(2026, 1): 140.0, (2026, 2): 190.0, (2026, 3): 190.0})
    rows = rows_of(w, [DAY], [PY], filters=[{"attribute": "Data", "op": "between", "values": ["2026-01-01T00:00:00", "2026-03-31T00:00:00"]}])
    check(rows, [DAY], PY, {(D(2026, 1, 20),): 140.0, (D(2026, 2, 10),): 140.0, (D(2026, 2, 25),): 190.0, (D(2026, 3, 2),): 190.0})
    with pytest.raises(ModelError, match="a date-time grouped by itself: ask its day level"):
        rows_of(w, ["Data"], [PY], filters=[Y26])


@pytest.mark.parametrize("engine", ENGINES)
def test_a_date_that_lives_in_a_calendar_table(storage, engine):
    cal = pl.DataFrame({"d": [D(2025, 1, 15), D(2025, 2, 10), D(2026, 1, 20), D(2026, 3, 2)]})
    frame = pl.DataFrame({"id": [1, 2, 3, 4], "dk": cal["d"], "amount": [10.0, 20.0, 120.0, 60.0]})
    m = F.model(tables=[{"alias": "cal", "datasource_id": 2, "join": {"from": "sales", "on": [["dk", "d"]]}}], hierarchies=[],
                attributes=[{"name": "Data", "table": "cal", "column": "d", "dates": True}],
                measures=[{"name": "Ricavi", "expression": "SUM([sales.amount])"}, {"name": PY, "expression": "PREVIOUSYEAR(YTD([Ricavi]))"}])
    w = F.World(storage, engine=engine, model_json=m, sales=frame, cal=cal)
    check(rows_of(w, YM, [PY], filters=[Y26]), YM, PY, {(2026, 1): 10.0, (2026, 3): 30.0})
    check(rows_of(w, [M], [PY], filters=[Y26]), [M], PY, {(1,): 10.0, (3,): 30.0})
    check(rows_of(w, [DAY], [PY], filters=[Y26]), [DAY], PY, {(D(2026, 1, 20),): 10.0, (D(2026, 3, 2),): 30.0})


@pytest.mark.parametrize("engine", ENGINES)
def test_an_attribute_beyond_a_bridge_in_the_grid_counts_each_fact_row_once_in_each_group(storage, engine):
    tags = pl.DataFrame({"sid": [2, 2, 3, 5, 6], "tag": ["x", "y", "x", "y", "y"]})
    m = model(tables=[{"alias": "tags", "datasource_id": 6, "join": {"from": "sales", "on": [["id", "sid"]], "many": True}}])
    m["attributes"].append({"name": "Tag", "table": "tags", "column": "tag"})
    w = F.World(storage, engine=engine, model_json=m, sales=SALES, tags=tags)
    k = ["Tag", Y, M]
    rows = w.rows({"measures": ["Ricavi", PY], "attributes": k, "filters": [Y26]})
    check(rows, k, "Ricavi", {("y", 2026, 1): 120.0, ("y", 2026, 2): 80.0, (N, 2026, 2): 60.0, (N, 2026, 3): 100.0})
    # y: sale 2 (January 2025, 100); untagged: sale 4 (January 2025, 40)
    check(rows, k, PY, {("y", 2026, 1): 100.0, ("y", 2026, 2): 100.0, (N, 2026, 2): 40.0, (N, 2026, 3): 40.0})
    rows = w.rows({"measures": [PY], "attributes": YM, "filters": [Y26, {"attribute": "Tag", "op": "=", "value": "x"}]})
    assert rows == []  # no sale of tag x in 2026


@pytest.mark.parametrize("engine", ["duckdb", "chdb"])
def test_an_aggregate_with_row_rules_and_ask_as(storage, engine):
    from tests.test_semantic_aggregates import both, written

    w = ruled(storage, engine)
    w.model["measures"] = model()["measures"]
    w.model["aggregates"] = [{"name": "a", "grain": ["Regione", Y, M]}]
    offered = written(w)
    q = {"measures": ["Ricavi", PY, "PY media", "Crescita"], "attributes": YM, "filters": [Y26]}
    nord = both(w, offered, q, "a", asker={"login": "nordista"}, permissions=w.permissions)
    check(nord["rows"], YM, PY, {(2026, 1): 100.0, (2026, 2): 150.0})
    boss = both(w, offered, q, "a", asker={"login": "boss"}, permissions=w.permissions)
    check(boss["rows"], YM, PY, {(2026, 1): 140.0, (2026, 2): 190.0, (2026, 3): 190.0})
    asked = both(w, offered, q, "a", asker={"login": "", "email": "", "groups": ["nordista"]}, permissions=w.permissions)
    check(asked["rows"], YM, PY, {(2026, 1): 100.0, (2026, 2): 150.0})


# ── the refusals ─────────────────────────────────────────────────────────────
def test_the_questions_it_has_no_meaning_in_are_refused_with_the_sentences_of_both(storage):
    w = world(storage)
    with pytest.raises(ModelError) as e:
        w.rows({"measures": [PY], "attributes": ["Regione"]})
    assert str(e.value) == ("PREVIOUSYEAR(YTD) in «Da inizio anno prima» needs a date: group by a level of «Data» (Data.year, Data.month, …) or filter "
                            "on it; this question does neither")
    with pytest.raises(ModelError) as e:
        w.rows({"measures": [PY], "attributes": [Y]})
    assert str(e.value) == ("PREVIOUSYEAR(YTD) in «Da inizio anno prima» needs a month, a quarter or a day in the question: with the years alone "
                            "the year to date is the year itself")
    with pytest.raises(ModelError, match="does not go by week: a week can belong to two years"):
        w.rows({"measures": [PY], "attributes": [Y, WEEK]})
    with pytest.raises(ModelError, match="shows the months of every year together, so there is no year to start from"):
        w.rows({"measures": [PY], "attributes": [M]})
    with pytest.raises(ModelError, match="so there is no year to start from"):
        w.rows({"measures": [PY], "attributes": [M], "filters": [year_is(2025, 2026)]})
    # a week only filtered is dropped, as in the year to date
    assert w.rows({"measures": [PY], "attributes": YM, "filters": [Y26, {"attribute": WEEK, "op": "=", "value": "2026-03-02"}]})


def test_a_distinct_count_and_a_stock_cannot_be_accumulated(storage):
    with pytest.raises(ModelError) as e:
        world(storage).rows({"measures": ["PY clienti"], "attributes": YM})
    assert str(e.value).startswith("YTD cannot add up «Clienti»: it counts distinct values")


def test_two_dates_must_be_told_apart_and_the_two_calls_must_name_the_same(storage):
    attrs = [*model()["attributes"], {"name": "Spedizione", "table": "sales", "column": "date", "dates": True}]
    w = world(storage, attributes=attrs)
    with pytest.raises(ModelError) as e:
        w.rows({"measures": [PY], "attributes": [Y, M, "Spedizione.month"]})
    assert str(e.value) == ("this question uses «Data» and «Spedizione»: say which one PREVIOUSYEAR(YTD) follows, as "
                            "PREVIOUSYEAR(YTD([Ricavi], \"Data\"))")
    with pytest.raises(ModelError) as e:  # written with the name of a measure: the date is named inside that measure
        w.rows({"measures": ["Prima da inizio anno"], "attributes": [Y, M, "Spedizione.month"]})
    assert str(e.value) == ("this question uses «Data» and «Spedizione»: say which one PREVIOUSYEAR(YTD) follows, name it inside the measure "
                            "«Da inizio anno», as YTD(…, \"Data\")")
    ms = [*model()["measures"], {"name": "Enviado", "expression": 'PREVIOUSYEAR(YTD([Ricavi], "Spedizione"))'}]
    w = world(storage, attributes=attrs, measures=ms)
    rows = w.rows({"measures": ["Enviado"], "attributes": ["Spedizione.year", "Spedizione.month"], "filters": [{"attribute": "Spedizione.year", "op": "=", "value": 2026}]})
    check(rows, ["Spedizione.year", "Spedizione.month"], "Enviado", {(2026, 1): 140.0, (2026, 2): 190.0, (2026, 3): 190.0})


def problems(expression: str, **extra) -> list[semcheck.Problem]:
    m = model()
    m["measures"] = [*m["measures"], {"name": "X", "expression": expression}]
    m.update(extra)
    return [p for p in semcheck.check_model(semmodel.parse(m), SCHEMA) if p.path == f"measures[{len(m['measures']) - 1}].expression"]


def message(expression: str) -> str:
    found = problems(expression)
    assert len(found) == 1, [p.to_json() for p in found]
    return found[0].message


def test_the_check_takes_the_one_nesting_and_refuses_every_other():
    assert problems("PREVIOUSYEAR(YTD([Ricavi]))") == [] and problems("[Da inizio anno] / PREVIOUSYEAR(YTD([Ricavi])) - 1") == []
    assert problems('PREVIOUSYEAR(YTD([Ricavi], "Data"), "Data")') == [] and problems('PREVIOUSYEAR(YTD([Ricavi]), "Data")') == []
    assert "inside PREVIOUSYEAR" in message("PREVIOUSYEAR(YTD([Ricavi]) + 1)")
    assert "inside PREVIOUSYEAR" in message("PREVIOUSYEAR(YTD(PREVIOUSYEAR([Ricavi])))")
    assert "inside YTD" in message("YTD(PREVIOUSYEAR([Ricavi]))")
    assert "inside YTD" in message("YTD(PREVIOUSYEAR(YTD([Ricavi])))")
    assert "inside TOTAL" in message("TOTAL(PREVIOUSYEAR(YTD([Ricavi])))")
    assert "inside PREVIOUSYEAR" in message("PREVIOUSYEAR(TOTAL([Ricavi]))")
    assert "inside SUM" in message("SUM(PREVIOUSYEAR(YTD([Ricavi])))")
    assert "only one level is allowed" in message("PERCENT([Prima da inizio anno])")
    assert message("PREVIOUSYEAR(YTD([Clienti]))").startswith("YTD cannot add up «Clienti»")


def test_two_dates_named_in_the_check_must_be_one():
    attrs = [*model()["attributes"], {"name": "Spedizione", "table": "sales", "column": "date", "dates": True}]
    found = problems('PREVIOUSYEAR(YTD([Ricavi], "Spedizione"), "Data")', attributes=attrs)
    assert len(found) == 1 and found[0].message == ("PREVIOUSYEAR(YTD(…)) names two dates, «Data» and «Spedizione»: name the same one in both, or in one of them only"), [p.message for p in found]


# ── BigQuery: the text only ──────────────────────────────────────────────────
def test_the_bigquery_chain_compiles_and_its_texts_parse(storage):
    from app.engine.bigquery_ops import to_bigquery_expr

    w = world(storage)
    for attrs in (YM, [DAY], [M, "Regione"]):
        plan = w.compile({"measures": ["Ricavi", PY, "PY media", "PY per riga"], "attributes": attrs,
                          "filters": [{"attribute": "Data", "op": "between", "values": ["2026-01-01", "2026-12-31"]}]}, engine="bigquery")["plan"]

        def texts(ops):
            for o in ops:
                if o["type"] == "compute":
                    yield from (c["expr"] for c in o["params"]["columns"])
                if o["type"] == "join":
                    yield from texts(o["params"]["right"]["operations"])

        found = list(texts(plan["operations"]))
        assert found and len(joins(plan)) == 1 and any("OVER" in t for t in found)
        for t in found:
            sqlglot.parse_one(f"SELECT {to_bigquery_expr(t)} FROM t", read="bigquery")
        [j] = joins(plan)
        [full] = [o for o in j["params"]["right"]["operations"] if o["type"] == "join"]
        assert full["params"]["how"] == "full" and all(k.startswith("__tab_x0_") for k in full["params"]["on"])
        # the branch's date filter is moved back and widened to the year: no filter on the date itself is left
        flt = [o["params"] for o in j["params"]["right"]["operations"] if o["type"] == "filter"]
        assert any(p.get("operator") == "between" and p["value"] == [2025, 2025] for p in flt), flt


# ── an attribute that is not made from the date alone is a key of its own ────
CHANNEL_MODEL = {
    "tables": [{"alias": "orders", "datasource_id": 2, "join": {"from": "sales", "on": [["order_id", "id"]]}}],
    "attributes": [{"name": "Data ordine", "table": "orders", "column": "day", "dates": True}, {"name": "Canale", "table": "orders", "column": "channel"}],
    "hierarchies": [], "measures": [{"name": "Ricavi", "expression": "SUM([sales.amount])"}, {"name": "Da inizio anno", "expression": "YTD([Ricavi])"},
                                    {"name": PY, "expression": "PREVIOUSYEAR(YTD([Ricavi]))"}, {"name": "Cumulato", "expression": "RUNNING([Ricavi])"}]}


@pytest.mark.parametrize("engine", ENGINES)
def test_a_column_of_the_header_table_is_taken_for_a_calendar_and_the_answer_says_it(storage, engine):
    """Known limit: from the schema alone a header table that carries the date and a channel cannot be told from a calendar, so the channel is
    treated as part of the date's period (as before); the answer carries a warning that says so, and the year before alone keeps it a key."""
    lines = pl.DataFrame({"id": list(range(1, 7)), "order_id": list(range(1, 7)), "amount": [10.0, 20.0, 5.0, 1.0, 2.0, 3.0]})
    orders = pl.DataFrame({"id": list(range(1, 7)), "channel": ["Web", "Shop", "Web", "Web", "Shop", "Web"],
                           "day": [D(2025, 1, 5), D(2025, 1, 20), D(2025, 2, 10), D(2026, 1, 7), D(2026, 1, 21), D(2026, 2, 11)]})
    w = F.World(storage, engine=engine, model_json=F.model(**CHANNEL_MODEL), sales=lines, orders=orders)
    keys = ["Data ordine.year", "Data ordine.month", "Canale"]
    flt = [{"attribute": "Data ordine.year", "op": "=", "value": 2026}]
    answer = w.query({"measures": ["Da inizio anno", PY], "attributes": keys, "filters": flt})
    assert [x for x in answer["warnings"] if x["code"] == "ytd_attribute_taken_for_calendar"]
    # with the day in the rows there is nothing to say
    answer = w.query({"measures": ["Da inizio anno"], "attributes": ["Data ordine.day", "Canale"], "filters": flt})
    assert not [x for x in answer["warnings"] if x["code"] == "ytd_attribute_taken_for_calendar"]


MIXED = pl.DataFrame({"id": [1, 2, 3, 4, 5], "date": [D(2025, 1, 10), D(2025, 1, 10), D(2025, 2, 10), D(2026, 1, 10), D(2026, 1, 10)],
                      "region": ["Nord", "Sud", "Nord", "Nord", "Sud"], "customer": ["c"] * 5, "amount": [10.0, 20.0, 5.0, 1.0, 2.0]})
MISTO = {"name": "Misto", "table": "sales", "expression": 'IF([sales.date] > DATE(2000, 1, 1), [sales.region], "x")'}


@pytest.mark.parametrize("engine", ENGINES)
def test_an_expression_that_reads_the_date_and_another_column_is_a_key_of_its_own(storage, engine):
    w = world(storage, engine, sales=MIXED, attributes=[*model()["attributes"], MISTO])
    for keys in ([Y, M, "Misto"], [DAY, "Misto"]):
        rows = rows_of(w, keys, ["Da inizio anno", PY], filters=[Y26])
        if len(keys) == 3:
            check(rows, keys, "Da inizio anno", {(2026, 1, "Nord"): 1.0, (2026, 1, "Sud"): 2.0})
            check(rows, keys, PY, {(2026, 1, "Nord"): 10.0, (2026, 1, "Sud"): 20.0})
        else:
            check(rows, keys, PY, {(D(2026, 1, 10), "Nord"): 10.0, (D(2026, 1, 10), "Sud"): 20.0})


@pytest.mark.parametrize("engine", ENGINES)
def test_an_expression_over_a_calendar_joined_by_the_date_is_made_from_the_date(storage, engine):
    """A calendar joined by the facts' date column (one row for each date) decides its columns: an expression over it and the date is no
    partition, the year to date accumulates across its values as it always did."""
    days = sorted({d for d in SALES["date"].to_list() if d is not None})
    cal = pl.DataFrame({"d": days, "mname": [f"m{d.month}" for d in days]})
    m = model(tables=[{"alias": "cal", "datasource_id": 2, "join": {"from": "sales", "on": [["date", "d"]]}}],
              attributes=[*model()["attributes"], {"name": "Mese cal", "table": "cal", "expression": '[cal.mname] & TEXT(YEAR([sales.date]))'}])
    w = F.World(storage, engine=engine, model_json=m, sales=SALES, cal=cal)
    rows = rows_of(w, [Y, M, "Mese cal"], ["Da inizio anno", PY], filters=[Y26])
    check(rows, [Y, M, "Mese cal"], "Da inizio anno", {(2026, 1, "m12026"): 120.0, (2026, 2, "m22026"): 260.0, (2026, 3, "m32026"): 360.0})
    check(rows, [Y, M, "Mese cal"], PY, {(2026, 1, "m12026"): 140.0, (2026, 2, "m22026"): 190.0, (2026, 3, "m32026"): 190.0})


@pytest.mark.parametrize("engine", ENGINES)
def test_the_facts_column_that_joins_the_calendar_of_the_date_is_made_from_the_date(storage, engine):
    """The other way round: the date is the calendar's day, joined from the facts by their `date`. That column of the facts equals the
    date on every row, so an expression over it and the calendar is no partition either (as before the year to date had partitions)."""
    days = sorted({d for d in SALES["date"].to_list() if d is not None})
    cal = pl.DataFrame({"d": days, "mname": [f"m{d.month}" for d in days]})
    attrs = [{"name": "Regione", "table": "sales", "column": "region"}, {"name": "Cliente", "table": "sales", "column": "customer"},
             {"name": "Data", "table": "cal", "column": "d", "dates": True},
             {"name": "Mese cal", "table": "cal", "expression": '[cal.mname] & TEXT(YEAR([sales.date]))'}]
    m = model(tables=[{"alias": "cal", "datasource_id": 2, "join": {"from": "sales", "on": [["date", "d"]]}}], attributes=attrs)
    w = F.World(storage, engine=engine, model_json=m, sales=SALES, cal=cal)
    rows = rows_of(w, [Y, M, "Mese cal"], ["Da inizio anno", PY], filters=[Y26])
    check(rows, [Y, M, "Mese cal"], "Da inizio anno", {(2026, 1, "m12026"): 120.0, (2026, 2, "m22026"): 260.0, (2026, 3, "m32026"): 360.0})
    check(rows, [Y, M, "Mese cal"], PY, {(2026, 1, "m12026"): 140.0, (2026, 2, "m22026"): 190.0, (2026, 3, "m32026"): 190.0})


@pytest.mark.parametrize("engine", ENGINES)
def test_a_column_of_the_calendar_the_facts_date_joins_is_made_from_the_date(storage, engine):
    """The date is the facts' own and a calendar is joined from them by it: its month name column is the date's own, no partition of the year
    to date (which would accumulate each name apart), and next to the day the year to date runs across the weekdays."""
    days = sorted({d for d in SALES["date"].to_list() if d is not None})
    cal = pl.DataFrame({"d": days, "mname": [f"m{d.month}" for d in days], "wd": [d.strftime("%a") for d in days]})
    m = model(tables=[{"alias": "cal", "datasource_id": 2, "join": {"from": "sales", "on": [["date", "d"]]}}],
              attributes=[*model()["attributes"], {"name": "Nome mese", "table": "cal", "column": "mname"},
                          {"name": "Giorno sett", "table": "cal", "column": "wd"}])
    w = F.World(storage, engine=engine, model_json=m, sales=SALES, cal=cal)
    rows = rows_of(w, [Y, M, "Nome mese"], ["Da inizio anno", PY], filters=[Y26])
    check(rows, [Y, M, "Nome mese"], "Da inizio anno", {(2026, 1, "m1"): 120.0, (2026, 2, "m2"): 260.0, (2026, 3, "m3"): 360.0})
    check(rows, [Y, M, "Nome mese"], PY, {(2026, 1, "m1"): 140.0, (2026, 2, "m2"): 190.0, (2026, 3, "m3"): 190.0})
    by_day = rows_of(w, [Y, "Data.day"], ["Da inizio anno"], filters=[Y26])
    with_weekday = rows_of(w, [Y, "Data.day", "Giorno sett"], ["Da inizio anno"], filters=[Y26])
    assert {r["Data.day"]: r["Da inizio anno"] for r in with_weekday} == {r["Data.day"]: r["Da inizio anno"] for r in by_day}
