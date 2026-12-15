"""RUNNING and PREVIOUS against a hand-made oracle (docs/specs/semantic-measures-context.md, «Tests»).

The facts are the eight rows of the spec's table (the same as test_semantic_context_oracle.py); every expected value is
written here as a literal, worked out by hand. By year and month, with the filter `Anno in (2025, 2026)`:

    cell        rows  Ricavi  customers   (the amounts)
    2025-01     2     140     c1 c4       100 40
    2025-02     1     50      c2          50
    2026-01     1     120     c1          120
    2026-02     2     140     c3 c4       80 60
    2026-03     1     100     c1          100

The same questions are asked of DuckDB, chDB and, with CLICKHOUSE_TEST_HOST, an external ClickHouse server; BigQuery is
tested as text (its chain compiles and its texts parse).
"""
from __future__ import annotations

import importlib.util

import polars as pl
import pytest
import sqlglot

from app.semantic import check as semcheck
from app.semantic import model as semmodel
from app.semantic.model import ModelError
from tests import semantic_fixtures as F
from tests.test_semantic_context_oracle import (ENGINES, NULLS, SALES, SCHEMA, Y, M, N, cells, check, close, joins, ruled, ask,
                                                 model as base_model)

MEASURES = {
    "Ricavi": "SUM([sales.amount])", "Clienti": "COUNTDISTINCT([sales.customer])", "Media": "AVG([sales.amount])",
    "Righe": "COUNT()", "Minimo": "MIN([sales.amount])", "Massimo": "MAX([sales.amount])",
    "Grandi": "SUMIF([sales.amount] > 50, [sales.amount])", "Per riga": "[Ricavi] / [Righe]",
    "Cumulato": "RUNNING([Ricavi])", "Cumulato media": "RUNNING([Media])", "Cumulato righe": "RUNNING([Righe])",
    "Cumulato minimo": "RUNNING([Minimo])", "Cumulato massimo": "RUNNING([Massimo])", "Cumulato grandi": "RUNNING([Grandi])",
    "Cumulato per riga": "RUNNING([Per riga])", "Cumulato clienti": "RUNNING([Clienti])",
    "Cumulato mese": 'RUNNING([Ricavi], "Data.month")', "Cumulato anno": 'RUNNING([Ricavi], "Data.year")',
    "Precedente": "PREVIOUS([Ricavi])", "Precedente clienti": "PREVIOUS([Clienti])", "Precedente media": "PREVIOUS([Media])",
    "Precedente mese": 'PREVIOUS([Ricavi], "Data.month")', "Variazione": "[Ricavi] - PREVIOUS([Ricavi])",
    "Totale": "TOTAL([Ricavi])", "Quota": "PERCENT([Ricavi])", "Totale anno": 'TOTAL([Ricavi], "Data.year")',
    "Cumulato su anno": 'RUNNING([Ricavi]) / TOTAL([Ricavi], "Data.year")', "Cumulato su totale": "RUNNING([Ricavi]) / TOTAL([Ricavi])",
    "Cumulato e quota": "RUNNING([Ricavi]) + PERCENT([Ricavi])",
}
BOTH_YEARS = [{"attribute": Y, "op": "in", "values": [2025, 2026]}]
YM = [Y, M]
CELLS = [(2025, 1), (2025, 2), (2026, 1), (2026, 2), (2026, 3)]


def model(**changes) -> dict:
    return base_model(**{"measures": [{"name": k, "expression": v} for k, v in MEASURES.items()], **changes})


def world(storage, engine="duckdb", sales=SALES, **changes) -> F.World:
    return F.World(storage, engine=engine, model_json=model(**changes), sales=sales)


def by_month(w: F.World, *measures: str, **q) -> list[dict]:
    return w.rows({"measures": list(measures), "attributes": YM, "filters": BOTH_YEARS, **q})


def column(rows: list[dict], name: str) -> list:
    return [r[name] for r in rows]


def same(got: list, want: list, what: str) -> None:
    assert len(got) == len(want), (what, got)
    assert all(close(g, w) for g, w in zip(got, want)), (what, got, want)


# ── the oracle: year and month ───────────────────────────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_a_running_total_restarts_at_each_year_and_the_row_above_is_null_on_the_first(storage, engine):
    rows = by_month(world(storage, engine), "Ricavi", "Cumulato", "Precedente", "Variazione")
    assert [(r[Y], r[M]) for r in rows] == CELLS
    same(column(rows, "Ricavi"), [140, 50, 120, 140, 100], "Ricavi")
    same(column(rows, "Cumulato"), [140, 190, 120, 260, 360], "RUNNING")
    same(column(rows, "Precedente"), [None, 140, None, 120, 140], "PREVIOUS")
    same(column(rows, "Variazione"), [None, -90, None, 20, -40], "the change on the row above")


@pytest.mark.parametrize("engine", ENGINES)
def test_a_running_average_is_the_running_sum_over_the_running_count_not_an_average_of_averages(storage, engine):
    rows = by_month(world(storage, engine), "Media", "Cumulato media", "Per riga", "Cumulato per riga", "Cumulato righe")
    same(column(rows, "Media"), [70, 50, 120, 70, 100], "Media")
    # 140/2, 190/3 | 120/1, 260/3, 360/4: the average of the averages would be 60 and 86.67, 96.67
    same(column(rows, "Cumulato media"), [70, 190 / 3, 120, 260 / 3, 90], "running AVG")
    same(column(rows, "Cumulato per riga"), [70, 190 / 3, 120, 260 / 3, 90], "running ratio of sums")
    same(column(rows, "Cumulato righe"), [2, 3, 1, 3, 4], "running COUNT")


@pytest.mark.parametrize("engine", ENGINES)
def test_a_running_minimum_maximum_and_sumif(storage, engine):
    rows = by_month(world(storage, engine), "Cumulato minimo", "Cumulato massimo", "Grandi", "Cumulato grandi")
    same(column(rows, "Cumulato minimo"), [40, 40, 120, 60, 60], "running MIN")
    same(column(rows, "Cumulato massimo"), [100, 100, 120, 120, 120], "running MAX")
    # 2025-02 has one row of 50, which is not above 50: its SUMIF is NULL, and the running sum goes on from the month before
    same(column(rows, "Grandi"), [100, None, 120, 140, 100], "SUMIF")
    same(column(rows, "Cumulato grandi"), [100, 100, 120, 260, 360], "running SUMIF")


@pytest.mark.parametrize("engine", ENGINES)
def test_previous_takes_every_kind_of_measure_a_distinct_count_included(storage, engine):
    rows = by_month(world(storage, engine), "Clienti", "Precedente clienti", "Precedente media")
    same(column(rows, "Clienti"), [2, 1, 1, 2, 1], "Clienti")
    same(column(rows, "Precedente clienti"), [None, 2, None, 1, 2], "PREVIOUS of a distinct count")
    same(column(rows, "Precedente media"), [None, 70, None, 120, 70], "PREVIOUS of an average")


@pytest.mark.parametrize("engine", ENGINES)
def test_the_names_say_where_a_window_restarts(storage, engine):
    rows = by_month(world(storage, engine), "Cumulato", "Cumulato anno", "Cumulato mese", "Precedente mese")
    same(column(rows, "Cumulato anno"), [140, 190, 120, 260, 360], "the parent named")
    # restarting at each month: January runs through 2025 and 2026, February too, March alone (the order is year, month)
    same(column(rows, "Cumulato mese"), [140, 50, 260, 190, 100], "RUNNING by month")
    same(column(rows, "Precedente mese"), [None, None, 140, 50, None], "PREVIOUS by month")


@pytest.mark.parametrize("engine", ENGINES)
def test_a_running_value_over_the_rows_of_a_single_attribute_runs_over_all_of_them(storage, engine):
    """With one attribute in the rows the parent is the whole: a Pareto, in the order of the sort."""
    w = world(storage, engine)
    rows = w.rows({"measures": ["Ricavi", "Cumulato", "Cumulato su totale", "Precedente"], "attributes": ["Cliente"],
                   "sort": [{"by": "Ricavi", "direction": "desc"}]})
    assert [r["Cliente"] for r in rows] == ["c1", "c4", "c3", "c2"]
    same(column(rows, "Ricavi"), [350, 100, 80, 50], "Ricavi")
    same(column(rows, "Cumulato"), [350, 450, 530, 580], "the cumulative of a Pareto")
    same(column(rows, "Cumulato su totale"), [350 / 580, 450 / 580, 530 / 580, 1.0], "the cumulative share")
    same(column(rows, "Precedente"), [None, 350, 100, 80], "the row above in that order")
    # ascending, and the default order (the attributes ascending)
    asc = w.rows({"measures": ["Ricavi", "Cumulato"], "attributes": ["Cliente"], "sort": [{"by": "Ricavi"}]})
    same(column(asc, "Cumulato"), [50, 130, 230, 580], "ascending")
    plain = w.rows({"measures": ["Cumulato"], "attributes": ["Cliente"]})
    same(column(plain, "Cumulato"), [350, 400, 480, 580], "by the attribute: c1 350, c2 50, c3 80, c4 100")


@pytest.mark.parametrize("engine", ENGINES)
def test_sorted_by_a_measure_descending_the_window_runs_in_that_order_inside_each_group(storage, engine):
    rows = by_month(world(storage, engine), "Ricavi", "Cumulato", "Precedente", sort=[{"by": "Ricavi", "direction": "desc"}])
    # the rows come out as (2025, 1) 140, (2026, 2) 140 (tie: the attributes), (2026, 1) 120, (2026, 3) 100, (2025, 2) 50
    assert [(r[Y], r[M]) for r in rows] == [(2025, 1), (2026, 2), (2026, 1), (2026, 3), (2025, 2)]
    # inside 2025: 140, 50; inside 2026, by Ricavi descending: 140, 120, 100
    same(column(rows, "Cumulato"), [140, 140, 260, 360, 190], "running in the order of the sort")
    same(column(rows, "Precedente"), [None, None, 140, 120, 140], "the row above in the order of the sort")


@pytest.mark.parametrize("engine", ENGINES)
def test_a_limit_cuts_the_end_and_every_row_shown_has_its_complete_value(storage, engine):
    w = world(storage, engine)
    answer = w.query({"measures": ["Ricavi", "Cumulato", "Precedente"], "attributes": ["Cliente"], "sort": [{"by": "Ricavi", "direction": "desc"}],
                      "limit": 2})
    assert answer["truncated"] is True
    same(column(answer["rows"], "Cumulato"), [350, 450], "running")
    same(column(answer["rows"], "Precedente"), [None, 350], "previous")
    answer = w.query({"measures": ["Cumulato", "Precedente"], "attributes": YM, "filters": BOTH_YEARS, "limit": 4})
    assert answer["truncated"] is True and len(answer["rows"]) == 4
    same(column(answer["rows"], "Cumulato"), [140, 190, 120, 260], "running, truncated")


# ── together with the functions that look at other rows ─────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_a_window_with_total_and_percent_in_the_same_question(storage, engine):
    rows = by_month(world(storage, engine), "Cumulato", "Totale", "Totale anno", "Quota", "Cumulato su anno", "Cumulato su totale", "Cumulato e quota")
    same(column(rows, "Totale"), [550] * 5, "TOTAL")
    same(column(rows, "Totale anno"), [190, 190, 360, 360, 360], "TOTAL by year")
    same(column(rows, "Quota"), [140 / 190, 50 / 190, 120 / 360, 140 / 360, 100 / 360], "PERCENT")
    same(column(rows, "Cumulato su anno"), [140 / 190, 1.0, 120 / 360, 260 / 360, 1.0], "running over the year's total")
    same(column(rows, "Cumulato su totale"), [140 / 550, 190 / 550, 120 / 550, 260 / 550, 360 / 550], "running over the whole")
    same(column(rows, "Cumulato e quota"), [140 + 140 / 190, 190 + 50 / 190, 120 + 120 / 360, 260 + 140 / 360, 360 + 100 / 360], "a sum of the two")


# ── pivots ───────────────────────────────────────────────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_in_a_pivot_a_running_value_runs_down_the_rows_once_for_each_column(storage, engine):
    w = world(storage, engine)
    answer = w.query({"measures": ["Cumulato", "Precedente"], "attributes": [Y], "columns": ["Regione"]})
    names = {c["name"] for c in answer["columns"]}
    rows = {r[Y]: r for r in answer["rows"]}
    assert len([n for n in names if "Cumulato" in n]) == 2 and len([n for n in names if "Precedente" in n]) == 2, names
    n_run, s_run = (sorted(n for n in names if "Cumulato" in n and x in n)[0] for x in ("Nord", "Sud"))
    n_prev, s_prev = (sorted(n for n in names if "Precedente" in n and x in n)[0] for x in ("Nord", "Sud"))
    # Nord: 2024 30, 2025 150, 2026 200; Sud: 2025 40, 2026 160
    assert [rows[y][n_run] for y in (2024, 2025, 2026)] == [30, 180, 380]
    assert [rows[y][s_run] for y in (2024, 2025, 2026)] == [None, 40, 200]
    assert [rows[y][n_prev] for y in (2024, 2025, 2026)] == [None, 30, 150]
    assert [rows[y][s_prev] for y in (2024, 2025, 2026)] == [None, None, 40]


@pytest.mark.parametrize("engine", ENGINES)
def test_the_long_form_of_a_pivot_restarts_at_the_columns(storage, engine):
    """The service asks the long form (rows and columns as attributes) and says which are the columns: the window partitions by them."""
    from app.engine.base import DataSource
    from app.semantic import compile as semcompile
    from app.semantic import service

    w = world(storage, engine)
    q = semcompile.Question(["Cumulato", "Precedente"], ["Cliente", "Regione"], [], [], 100, [], ["Regione"])
    plan = service.compile_payload(w.payload({"measures": q.measures, "attributes": q.attributes, "limit": 100}, form="question"), w.engines, q)["plan"]
    rows = w.engine.preview(DataSource(bucket=plan["bucket"], key=plan["input_key"]), plan["operations"], limit=100, use_cache=False).rows
    got = {(r["Cliente"], r["Regione"]): (r["Cumulato"], r["Precedente"]) for r in rows}
    # Nord: c1 130+... c1 30+100+120 = 250, c2 50, c3 80; Sud: c1 100, c4 100. Down the customers, once for each region
    assert got == {("c1", "Nord"): (250.0, None), ("c2", "Nord"): (300.0, 250.0), ("c3", "Nord"): (380.0, 50.0),
                   ("c1", "Sud"): (100.0, None), ("c4", "Sud"): (200.0, 100.0)}


# ── NULLs, and the data that is not there ────────────────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_null_groups_have_their_own_partition_and_the_null_key_is_last(storage, engine):
    rows = world(storage, engine, sales=NULLS).rows({"measures": ["Ricavi", "Cumulato", "Precedente"], "attributes": ["Regione", M]})
    got = {(r["Regione"], r[M]): (r["Cumulato"], r["Precedente"]) for r in rows}
    # Nord: month 1 (10) then the NULL month (40): 10, 50; the NULL region has its own partition: month 2 (20), month 3 (-20): 20, 0
    assert got == {("Nord", 1): (10.0, None), ("Nord", None): (50.0, 10.0), (None, 2): (20.0, None), (None, 3): (0.0, 20.0), ("Sud", None): (0.0, None)}


@pytest.mark.parametrize("engine", ENGINES)
def test_no_attribute_at_all_is_one_row(storage, engine):
    [row] = world(storage, engine).rows({"measures": ["Ricavi", "Cumulato", "Precedente", "Cumulato su totale"]})
    assert row == {"Ricavi": 580.0, "Cumulato": 580.0, "Precedente": None, "Cumulato su totale": 1.0}


@pytest.mark.parametrize("engine", ENGINES)
def test_no_rows_is_no_answer(storage, engine):
    rows = world(storage, engine).rows({"measures": ["Cumulato"], "attributes": [Y], "filters": [{"attribute": Y, "op": "=", "value": 1999}]})
    assert rows == []


# ── row rules ────────────────────────────────────────────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_a_running_value_only_runs_over_the_rows_the_asker_may_see(storage, engine):
    w = ruled(storage, engine)
    w.model["measures"] = [*w.model["measures"], *({"name": k, "expression": v} for k, v in MEASURES.items() if k not in {m["name"] for m in w.model["measures"]})]
    nord = ask(w, "nordista", ["Ricavi", "Cumulato", "Precedente"], [Y])
    assert [(r[Y], r["Ricavi"], r["Cumulato"], r["Precedente"]) for r in nord] == [(2024, 30.0, 30.0, None), (2025, 150.0, 180.0, 30.0), (2026, 200.0, 380.0, 150.0)]
    boss = ask(w, "boss", ["Ricavi", "Cumulato"], [Y])
    assert [(r["Ricavi"], r["Cumulato"]) for r in boss] == [(30.0, 30.0), (190.0, 220.0), (360.0, 580.0)]


# ── a semi-additive measure and a plain one with the same text ──────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_the_row_above_of_a_semi_additive_measure_and_of_a_plain_one_with_the_same_text_are_two_columns(storage, engine):
    from tests.test_semantic_semi_additive import STOCK, stock_model

    m = stock_model({"name": "PG", "expression": "PREVIOUS([Giacenza])"}, {"name": "PM", "expression": "PREVIOUS([Movimenti])"},
                    {"name": "RM", "expression": "RUNNING([Movimenti])"}, {"name": "RG", "expression": "RUNNING([Giacenza])"})
    m["attributes"] = [a for a in m["attributes"] if a["name"] != "Scenario"]
    w = F.World(storage, engine=engine, model_json=m, stock=STOCK)
    # Giacenza: the last day with data of the group (January 17 = 12 + 5, February 7); Movimenti: the sum (27, 60)
    for ask_ in (["PG", "PM"], ["PM", "PG"]):
        rows = w.rows({"measures": ask_, "attributes": ["Data.month"]})
        got = {r["Data.month"]: {k: r[k] for k in ask_} for r in rows}
        assert got == {1: {"PG": None, "PM": None}, 2: {"PG": 17, "PM": 27}}
    rows = w.rows({"measures": ["PG", "PM", "RM"], "attributes": ["Magazzino", "Data.month"]})
    got = {(r["Magazzino"], r["Data.month"]): (r["PG"], r["PM"], r["RM"]) for r in rows}
    # A: January 12 (22 moved), February 25 (45); B: January 5 (5), February 7 (15)
    assert got == {("A", 1): (None, None, 22), ("A", 2): (12, 22, 67), ("B", 1): (None, None, 5), ("B", 2): (5, 5, 20)}
    with pytest.raises(ModelError, match="^RUNNING cannot run over «Giacenza»: it is semi-additive, its value is the last"):
        w.rows({"measures": ["RG"], "attributes": ["Data.month"]})


# ── many-to-many: the existing rules ─────────────────────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_a_running_value_over_a_bridges_groups_adds_the_groups_cells(storage, engine):
    """A fact row in two groups is in both cells, and a running value adds up cells: it counts the row in each, as the sum of the
    groups does (the whole of the question, TOTAL, still counts it once)."""
    tags = pl.DataFrame({"sid": [2, 2, 3, 5, 6], "tag": ["x", "y", "x", "y", "y"]})
    m = model(tables=[{"alias": "tags", "datasource_id": 6, "join": {"from": "sales", "on": [["id", "sid"]], "many": True}}])
    m["attributes"].append({"name": "Tag", "table": "tags", "column": "tag"})
    w = F.World(storage, engine=engine, model_json=m, sales=SALES, tags=tags)
    rows = w.rows({"measures": ["Ricavi", "Cumulato", "Precedente", "Totale"], "attributes": ["Tag"]})
    check(rows, ["Tag"], "Ricavi", {("x",): 150.0, ("y",): 300.0, (N,): 230.0})
    check(rows, ["Tag"], "Cumulato", {("x",): 150.0, ("y",): 450.0, (N,): 680.0})
    check(rows, ["Tag"], "Precedente", {("x",): N, ("y",): 150.0, (N,): 300.0})
    assert all(r["Totale"] == 580.0 for r in rows)


# ── aggregates and the wide table ────────────────────────────────────────────
@pytest.mark.parametrize("engine", ["duckdb", pytest.param("chdb", marks=pytest.mark.skipif(importlib.util.find_spec("chdb") is None, reason="chdb"))])
def test_an_aggregate_answers_a_window_with_the_parts_it_holds(storage, engine):
    from tests.test_semantic_aggregates import both, written
    from tests.test_semantic_context_oracle import modelled_aggregates

    w = F.World(storage, engine=engine, model_json={**modelled_aggregates(["Regione", Y, M, "Cliente"]), "measures": model()["measures"]}, sales=SALES)
    offered = written(w)
    q = {"measures": ["Ricavi", "Cumulato", "Cumulato media", "Cumulato per riga", "Cumulato minimo", "Cumulato grandi", "Precedente", "Precedente media",
                      "Variazione", "Cumulato su anno"], "attributes": YM, "filters": BOTH_YEARS}
    answer = both(w, offered, q, "g0")
    same(column(answer["rows"], "Cumulato media"), [70, 190 / 3, 120, 260 / 3, 90], "from the aggregate")
    same(column(answer["rows"], "Precedente media"), [None, 70, None, 120, 70], "from the aggregate")
    both(w, offered, {**q, "sort": [{"by": "Ricavi", "direction": "desc"}], "limit": 3}, "g0")
    # a distinct count's PREVIOUS is the cell's own: the aggregate has it only at its exact grain
    both(w, offered, {"measures": ["Precedente clienti"], "attributes": ["Regione", Y, M, "Cliente"]}, "g0")
    both(w, offered, {"measures": ["Precedente clienti"], "attributes": YM}, None)


@pytest.mark.parametrize("engine", ["duckdb"])
def test_the_wide_table_gives_the_same_cells(storage, engine):
    from tests.test_semantic_aggregates import written

    w = F.World(storage, engine=engine, model_json=model(), sales=SALES)
    written(w)
    q = {"measures": ["Ricavi", "Cumulato", "Cumulato media", "Precedente", "Cumulato su anno"], "attributes": YM, "filters": BOTH_YEARS}
    live, flat = w.query(q), w.query(q, flat=w.flat)
    assert live["rows"] == flat["rows"] or all(all(close(a[k], b[k]) if isinstance(a[k], float) else a[k] == b[k] for k in a)
                                                for a, b in zip(live["rows"], flat["rows"]))
    assert len(live["rows"]) == len(flat["rows"]) == 5


# ── no branch, no read more ─────────────────────────────────────────────────
def test_a_window_makes_no_branch_and_reads_no_table_more(storage):
    w = world(storage)
    plan = w.compile({"measures": ["Ricavi", "Cumulato", "Cumulato media", "Precedente", "Variazione"], "attributes": YM})["plan"]
    assert joins(plan) == []
    ops = plan["operations"]
    assert [o["type"] for o in ops].count("group_by") == 1
    types = [o["type"] for o in ops]
    # the windows come after the grouping and before the sort and the limit
    last_compute = max(i for i, t in enumerate(types) if t == "compute")
    assert types.index("group_by") < last_compute < types.index("sort") < types.index("limit")
    assert any("OVER" in c["expr"] for o in ops if o["type"] == "compute" for c in o["params"]["columns"])


def test_the_columns_of_the_windows_are_shared_and_a_distinct_text_of_a_window_is_a_new_column(storage):
    w = world(storage)
    plan = w.compile({"measures": ["Cumulato", "Cumulato per riga", "Cumulato media", "Cumulato righe", "Cumulato anno"], "attributes": YM})["plan"]
    texts = [c["name"] for o in plan["operations"] if o["type"] == "compute" for c in o["params"]["columns"] if "OVER" in c["expr"]]
    # sum of amount, count of amount (for the average), COUNT(): three window columns however many measures use them
    assert len(texts) == 3 and len(set(texts)) == 3


@pytest.mark.parametrize("engine", ENGINES)
def test_at_most_eight_window_columns_in_a_question(storage, engine):
    ms = [{"name": f"S{i}", "expression": f"SUM([sales.amount] * {i + 1})"} for i in range(9)]
    ms += [{"name": f"C{i}", "expression": f"RUNNING([S{i}])"} for i in range(9)]
    w = F.World(storage, engine=engine, model_json=model(measures=ms), sales=SALES)
    w.rows({"measures": [f"C{i}" for i in range(8)], "attributes": YM})
    with pytest.raises(ModelError, match="^the question asks for 9 window columns .* the limit is 8"):
        w.rows({"measures": [f"C{i}" for i in range(9)], "attributes": YM})


# ── the refusals, with their sentences ───────────────────────────────────────
def test_a_distinct_count_cannot_be_run_over_and_the_sentence_names_the_measure(storage):
    w = world(storage)
    with pytest.raises(ModelError) as e:
        w.rows({"measures": ["Cumulato clienti"], "attributes": YM})
    assert str(e.value) == ("RUNNING cannot add up «Clienti»: it counts distinct values, and the values of two rows overlap, so the count up to here "
                            "is not the sum of the counts. Use a measure made of SUM, COUNT, AVG, MIN, MAX, SUMIF or COUNTIF")


def test_the_check_refuses_them_too_at_the_measure():
    m = model()
    found = [p for p in semcheck.check_model(semmodel.parse(m), SCHEMA) if p.path.startswith("measures[")]
    assert [p.path for p in found] == [f"measures[{[x['name'] for x in m['measures']].index('Cumulato clienti')}].expression"]
    assert found[0].message.startswith("RUNNING cannot add up «Clienti»")
    m["measures"] = [{"name": "Ricavi", "expression": "SUM([sales.amount])"}, {"name": "X", "expression": "RUNNING(COUNTDISTINCT([sales.customer]))"}]
    [p] = semcheck.check_model(semmodel.parse(m), SCHEMA)
    assert p.message.startswith("RUNNING cannot add up «X»") and p.pos is not None


def test_a_name_the_question_does_not_group_by(storage):
    w = world(storage)
    with pytest.raises(ModelError, match="^«Data.month» is named by RUNNING in «Cumulato mese» but the question does not group by it"):
        w.rows({"measures": ["Cumulato mese"], "attributes": [Y]})
    with pytest.raises(ModelError, match="named by PREVIOUS in «Precedente mese»"):
        w.rows({"measures": ["Precedente mese"], "attributes": ["Regione"]})


def test_the_answer_cannot_be_sorted_by_a_measure_that_runs_over_the_sort(storage):
    w = world(storage)
    for name in ("Cumulato", "Precedente", "Variazione", "Cumulato su totale"):
        with pytest.raises(ModelError) as e:
            w.rows({"measures": ["Ricavi", name], "attributes": YM, "sort": [{"by": name}]})
        assert str(e.value) == f"the answer cannot be sorted by «{name}»: it runs over the order of the sort"
    w.rows({"measures": ["Ricavi", "Cumulato"], "attributes": YM, "sort": [{"by": "Ricavi"}]})  # its own measure is fine


def test_a_window_is_for_a_measure_not_for_an_attribute():
    m = model()
    m["attributes"].append({"name": "Cattivo", "table": "sales", "expression": "RUNNING([Ricavi])"})
    found = [p for p in semcheck.check_model(semmodel.parse(m), SCHEMA) if p.path.startswith("attributes[")]
    assert len(found) == 1 and "cannot be written in a calculated attribute" in found[0].message


def test_a_window_inside_another_function_that_looks_outside_is_refused():
    from tests.test_semantic_context_oracle import message

    assert "inside RUNNING" in message("RUNNING(PERCENT([Ricavi]))")
    assert "inside TOTAL" in message("TOTAL(PREVIOUS([Ricavi]))")
    assert "inside SUM" in message("SUM(RUNNING([Ricavi]))")


# ── BigQuery: the text only ──────────────────────────────────────────────────
def test_the_bigquery_chain_compiles_and_its_window_texts_parse(storage):
    from app.engine.bigquery_ops import to_bigquery_expr

    plan = world(storage).compile({"measures": ["Ricavi", "Cumulato", "Cumulato media", "Cumulato minimo", "Cumulato massimo", "Precedente", "Cumulato su anno"],
                                   "attributes": YM, "sort": [{"by": "Ricavi", "direction": "desc"}]}, engine="bigquery")["plan"]

    def texts(ops):
        for o in ops:
            if o["type"] == "compute":
                yield from (c["expr"] for c in o["params"]["columns"])
            if o["type"] == "join":
                yield from texts(o["params"]["right"]["operations"])

    found = [t for t in texts(plan["operations"]) if "OVER" in t]
    assert len(found) == 5  # the sum, the count, the minimum, the maximum and the row above
    for t in found:
        sqlglot.parse_one(f"SELECT {to_bigquery_expr(t)} FROM t", read="bigquery")


def test_a_window_never_partitions_by_a_float_for_bigquery(storage):
    """BigQuery does not partition by a FLOAT64: a float key goes by its text, on every engine (the same value, the same text)."""
    from app.engine.bigquery_ops import to_bigquery_expr

    m = model(attributes=[*model()["attributes"], {"name": "Importo", "table": "sales", "column": "amount"}],
              measures=[{"name": "Ricavi", "expression": "SUM([sales.amount])"}, {"name": "Cumulato importo", "expression": 'RUNNING([Ricavi], "Importo")'},
                        {"name": "Precedente importo", "expression": 'PREVIOUS([Ricavi], "Importo")'}])
    w = F.World(storage, model_json=m, sales=SALES)
    rows = w.rows({"measures": ["Cumulato importo", "Precedente importo"], "attributes": ["Importo", "Regione"]})
    assert len(rows) == 8  # every (amount, region) is a group
    # each amount runs by itself: 100 is Nord (2025-01-10) and Sud (2026-03-02), 100 + 100 in the order of the regions
    assert [r["Cumulato importo"] for r in rows if r["Importo"] == 100.0] == [100.0, 200.0]
    plan = w.compile({"measures": ["Cumulato importo", "Precedente importo"], "attributes": ["Importo", "Regione"]}, engine="bigquery")["plan"]
    texts = [c["expr"] for o in plan["operations"] if o["type"] == "compute" for c in o["params"]["columns"] if "OVER" in c["expr"]]
    assert texts
    for t in texts:
        out = to_bigquery_expr(t)
        assert "PARTITION BY `__tab_k" in out and "PARTITION BY `Importo`" not in out, out
        sqlglot.parse_one(f"SELECT {out} FROM t", read="bigquery")
