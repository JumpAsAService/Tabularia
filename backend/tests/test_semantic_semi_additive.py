"""The semi-additive measures (docs/specs/semantic-models.md, «Semi-additive measures» and «piece 7: what was
decided»): a stock adds up across warehouses but not across time. The tables are a few rows of stock, and every
expected number is worked out by hand from them.

    stock(warehouse, day, qty)       A: 01-30 10, 01-31 12, 02-10 20, 02-20 25     B: 01-31 5, 02-15 8, 02-28 4+3
    the sum of each day               01-30 10, 01-31 17, 02-10 20, 02-15 8, 02-20 25, 02-28 7
    (February 2024 has a 29th and nobody has a row on it: the month's last day WITH DATA is the 28th)
"""
from __future__ import annotations

import datetime as dt
import importlib.util
import math

import polars as pl
import pytest

from app.semantic import check as semcheck
from app.semantic import model as semmodel
from app.semantic.model import ModelError, Schema
from tests import semantic_fixtures as F

D = dt.date
STOCK = pl.DataFrame({
    "warehouse": ["A", "A", "A", "A", "B", "B", "B", "B"],
    "day": [D(2024, 1, 30), D(2024, 1, 31), D(2024, 2, 10), D(2024, 2, 20), D(2024, 1, 31), D(2024, 2, 15), D(2024, 2, 28), D(2024, 2, 28)],
    "qty": [10, 12, 20, 25, 5, 8, 4, 3],
})
ENGINES = ["duckdb", pytest.param("chdb", marks=pytest.mark.skipif(importlib.util.find_spec("chdb") is None, reason="chdb assente"))]


def stock_model(*measures: dict, **changes) -> dict:
    m = {
        "format": 1, "facts": {"alias": "stock", "datasource_id": 1}, "tables": [],
        "attributes": [{"name": "Magazzino", "table": "stock", "column": "warehouse"},
                       {"name": "Data", "table": "stock", "column": "day", "dates": True},
                       {"name": "Scenario", "table": "stock", "column": "scenario"}],
        "measures": [
            {"name": "Giacenza", "expression": "SUM([stock.qty])", "semi_additive": [{"attribute": "Data", "take": "last"}]},
            {"name": "Movimenti", "expression": "SUM([stock.qty])"},
            {"name": "Righe", "expression": "COUNT()"},
            *measures,
        ],
        "mode": "live",
    }
    m.update(changes)
    return m


def world(storage, frame=STOCK, *measures, engine="duckdb", model_json=None, **changes) -> F.World:
    if "scenario" not in frame.columns:
        m = model_json or stock_model(*measures, **changes)
        m["attributes"] = [a for a in m["attributes"] if a["name"] != "Scenario"]
    else:
        m = model_json or stock_model(*measures, **changes)
    return F.World(storage, engine=engine, model_json=m, stock=frame)


def semi(*items) -> list[dict]:
    return [{"attribute": a, "take": t} for a, t in items]


def one(w: F.World, measure: str, attributes=(), **q):
    rows = w.rows({"measures": [measure], "attributes": list(attributes), **q})
    return rows[0][measure] if not attributes else {tuple(r[a] for a in attributes): r[measure] for r in rows}


# ── last: the value of the last day WITH DATA ────────────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_not_asked_the_stock_is_the_one_of_the_last_day_with_data_of_the_whole_range(storage, engine):
    w = world(storage, engine=engine)
    assert one(w, "Giacenza") == 7  # 02-28: only warehouse B has a row that day
    assert one(w, "Movimenti") == 87  # the plain measure still adds every day
    # the filters bound the range the day is looked for in
    assert one(w, "Giacenza", filters=[{"attribute": "Data", "op": "<=", "value": "2024-01-31"}]) == 17
    assert one(w, "Giacenza", filters=[{"attribute": "Magazzino", "op": "=", "value": "A"}]) == 25


@pytest.mark.parametrize("engine", ENGINES)
def test_asked_at_its_own_grain_each_day_shows_its_own_stock(storage, engine):
    got = one(world(storage, engine=engine), "Giacenza", ["Data"])
    assert {k[0]: v for k, v in got.items()} == {D(2024, 1, 30): 10, D(2024, 1, 31): 17, D(2024, 2, 10): 20, D(2024, 2, 15): 8,
                                                 D(2024, 2, 20): 25, D(2024, 2, 28): 7}
    # `Data.day` is the same grain
    assert one(world(storage, engine=engine), "Giacenza", ["Data.day"])[(D(2024, 2, 20),)] == 25


@pytest.mark.parametrize("engine", ENGINES)
def test_asked_at_a_coarser_level_it_is_the_last_day_with_data_of_each_period(storage, engine):
    w = world(storage, engine=engine)
    assert one(w, "Giacenza", ["Data.month"]) == {(1,): 17, (2,): 7}  # February: the 28th, not the (empty) 29th
    assert one(w, "Giacenza", ["Data.year"]) == {(2024,): 7}
    assert one(w, "Giacenza", ["Data.year", "Data.month"]) == {(2024, 1): 17, (2024, 2): 7}


@pytest.mark.parametrize("engine", ENGINES)
def test_another_attribute_asked_keeps_the_groups_and_the_day_is_collapsed_inside_each(storage, engine):
    w = world(storage, engine=engine)
    assert one(w, "Giacenza", ["Magazzino"]) == {("A",): 25, ("B",): 7}
    assert one(w, "Giacenza", ["Magazzino", "Data.month"]) == {("A", 1): 12, ("A", 2): 25, ("B", 1): 5, ("B", 2): 7}


def test_the_plain_measures_next_to_it_are_unchanged_and_the_groups_are_the_same(storage):
    w = world(storage)
    rows = {r["Magazzino"]: r for r in w.rows({"measures": ["Giacenza", "Movimenti", "Righe"], "attributes": ["Magazzino"]})}
    assert rows == {"A": {"Magazzino": "A", "Giacenza": 25, "Movimenti": 67, "Righe": 4},
                    "B": {"Magazzino": "B", "Giacenza": 7, "Movimenti": 20, "Righe": 4}}
    assert w.rows({"measures": ["Giacenza", "Movimenti"]}) == [{"Giacenza": 7, "Movimenti": 87}]


def test_sorting_and_limit_work_on_a_semi_additive_measure(storage):
    w = world(storage)
    rows = w.rows({"measures": ["Giacenza"], "attributes": ["Data.month"], "sort": [{"by": "Giacenza", "direction": "desc"}], "limit": 1})
    assert rows == [{"Data.month": 1, "Giacenza": 17}]


# ── first, min, max, avg ─────────────────────────────────────────────────────
def test_first_takes_the_first_day_with_data(storage):
    w = world(storage, STOCK, {"name": "Inizio", "expression": "SUM([stock.qty])", "semi_additive": semi(("Data", "first"))})
    assert one(w, "Inizio") == 10  # 01-30
    assert one(w, "Inizio", ["Data.month"]) == {(1,): 10, (2,): 20}
    assert one(w, "Inizio", ["Magazzino"]) == {("A",): 10, ("B",): 5}


@pytest.mark.parametrize("take,total,per_month,per_wh", [
    ("max", 25, {(1,): 17, (2,): 25}, {("A",): 25, ("B",): 8}),
    ("min", 7, {(1,): 10, (2,): 7}, {("A",): 10, ("B",): 5}),  # B's days: 5, 8, 7
    ("avg", 87 / 6, {(1,): 27 / 2, (2,): 60 / 4}, {("A",): 67 / 4, ("B",): 20 / 3}),
])
def test_min_max_and_avg_of_the_values_of_the_days(storage, take, total, per_month, per_wh):
    w = world(storage, STOCK, {"name": "X", "expression": "SUM([stock.qty])", "semi_additive": semi(("Data", take))})

    def close(got, want):
        assert got.keys() == want.keys() and all(math.isclose(got[k], want[k]) for k in want), (got, want)

    assert math.isclose(one(w, "X"), total)
    close(one(w, "X", ["Data.month"]), per_month)
    close(one(w, "X", ["Magazzino"]), per_wh)


def test_avg_gives_a_decimal_even_of_whole_numbers(storage):
    w = world(storage, STOCK, {"name": "X", "expression": "SUM([stock.qty])", "semi_additive": semi(("Data", "avg"))})
    cols = {c["name"]: c["kind"] for c in w.query({"measures": ["X"]})["columns"]}
    assert cols["X"] == "float"


# ── a list of two: the order is the meaning ──────────────────────────────────
SCENARIOS = pl.DataFrame({
    "warehouse": ["A", "A", "A", "A"],
    "scenario": ["base", "base", "alt", "alt"],
    "day": [D(2024, 1, 31), D(2024, 2, 20), D(2024, 1, 31), D(2024, 2, 10)],
    "qty": [10, 20, 15, 30],
})


def two(storage, *items, engine="duckdb", extra=()) -> F.World:
    return world(storage, SCENARIOS, {"name": "X", "expression": "SUM([stock.qty])", "semi_additive": semi(*items)}, *extra, engine=engine)


@pytest.mark.parametrize("engine", ENGINES)
def test_the_list_is_collapsed_from_the_last_item_to_the_first(storage, engine):
    # [Data last, Scenario max]: the scenario goes first (the largest of each day: 15, 30, 20), then the last day: 20
    assert one(two(storage, ("Data", "last"), ("Scenario", "max"), engine=engine), "X") == 20
    # [Scenario max, Data last]: the day goes first (each scenario's last day: base 20, alt 30), then the largest: 30
    assert one(two(storage, ("Scenario", "max"), ("Data", "last"), engine=engine), "X") == 30


def test_the_two_orders_give_different_averages_too(storage):
    # [Data last, Scenario avg]: the mean of each day's scenarios (12.5, 30, 20), the last day: 20
    assert one(two(storage, ("Data", "last"), ("Scenario", "avg")), "X") == 20
    # [Scenario avg, Data last]: each scenario's last day (20, 30), their mean: 25
    assert one(two(storage, ("Scenario", "avg"), ("Data", "last")), "X") == 25


def test_a_snapshot_per_entity_is_the_last_day_of_each_warehouse_then_their_sum(storage):
    # [Magazzino sum, Data last]: the day goes first (A's last day 25, B's 7), then the warehouses add up: 32
    w = world(storage, STOCK, {"name": "X", "expression": "SUM([stock.qty])", "semi_additive": semi(("Magazzino", "sum"), ("Data", "last"))},
              {"name": "Y", "expression": "SUM([stock.qty])", "semi_additive": semi(("Data", "last"), ("Magazzino", "sum"))})
    assert one(w, "X") == 32
    # [Data last, Magazzino sum]: the warehouses add up each day, then the last day of all together: B only, 7
    assert one(w, "Y") == 7
    assert one(w, "X", ["Data.month"]) == {(1,): 17, (2,): 32}  # January: 12 + 5; February: 25 + 7
    assert one(w, "Y", ["Data.month"]) == {(1,): 17, (2,): 7}


def test_an_attribute_of_the_list_that_is_asked_is_not_collapsed(storage):
    # asked Scenario: only the day is collapsed, inside each scenario
    w = two(storage, ("Data", "last"), ("Scenario", "max"))
    assert one(w, "X", ["Scenario"]) == {("alt",): 30, ("base",): 20}
    # asked Data: only the scenario is collapsed, inside each day (the largest of the day)
    assert one(w, "X", ["Data"]) == {(D(2024, 1, 31),): 15, (D(2024, 2, 10),): 30, (D(2024, 2, 20),): 20}
    # asked both: nothing to collapse, the plain sums
    assert one(w, "X", ["Data", "Scenario"]) == {(D(2024, 1, 31), "base"): 10, (D(2024, 1, 31), "alt"): 15,
                                                 (D(2024, 2, 20), "base"): 20, (D(2024, 2, 10), "alt"): 30}
    # and at a coarser level of the date: the day is collapsed within the month (the scenario of the order)
    assert one(w, "X", ["Data.month"]) == {(1,): 15, (2,): 20}  # Feb: scenario max of the last day (02-20, only base): 20
    assert one(two(storage, ("Scenario", "max"), ("Data", "last")), "X", ["Data.month"]) == {(1,): 15, (2,): 30}


# ── around the semi-additive measure ─────────────────────────────────────────
def test_an_arithmetic_measure_over_a_semi_additive_one_takes_its_operands_as_computed(storage):
    w = world(storage, STOCK, {"name": "Rotazione", "expression": "ROUND([Movimenti] / [Giacenza], 2)"},
              {"name": "Doppio", "expression": "[Giacenza] * 2"})
    assert one(w, "Rotazione") == 12.43  # 87 / 7
    assert one(w, "Doppio") == 14
    assert one(w, "Rotazione", ["Data.month"]) == {(1,): 1.59, (2,): 8.57}  # 27 / 17, 60 / 7


def test_the_arithmetic_of_a_measure_with_a_list_is_computed_after_the_collapse(storage):
    w = world(storage, STOCK, {"name": "Valore", "expression": "SUM([stock.qty]) * 2 + 1",
                               "semi_additive": semi(("Data", "last"))})
    assert one(w, "Valore") == 15  # (7) * 2 + 1, not the last day of (sum * 2 + 1) with another meaning
    assert one(w, "Valore", ["Magazzino"]) == {("A",): 51, ("B",): 15}


def test_two_measures_with_different_lists_and_a_plain_one_in_one_question(storage):
    w = world(storage, STOCK, {"name": "Picco", "expression": "SUM([stock.qty])", "semi_additive": semi(("Data", "max"))})
    rows = {r["Magazzino"]: r for r in w.rows({"measures": ["Giacenza", "Picco", "Movimenti"], "attributes": ["Magazzino"]})}
    assert rows == {"A": {"Magazzino": "A", "Giacenza": 25, "Picco": 25, "Movimenti": 67},
                    "B": {"Magazzino": "B", "Giacenza": 7, "Picco": 8, "Movimenti": 20}}


def test_a_question_of_semi_additive_measures_only(storage):
    w = world(storage, STOCK, {"name": "Picco", "expression": "SUM([stock.qty])", "semi_additive": semi(("Data", "max"))})
    assert w.rows({"measures": ["Giacenza", "Picco"]}) == [{"Giacenza": 7, "Picco": 25}]


def test_a_measure_that_uses_a_semi_additive_one_keeps_its_own_list_for_it(storage):
    """`Mix` has a list of its own for its own aggregate and uses Giacenza (last) as it is: the list of a
    measure applies to the aggregates written in ITS text only."""
    w = world(storage, STOCK, {"name": "Mix", "expression": "SUM([stock.qty]) - [Giacenza]", "semi_additive": semi(("Data", "first"))})
    assert one(w, "Mix") == 10 - 7  # first day's 10, last day's 7


def test_a_distinct_count_and_a_count_can_be_semi_additive(storage):
    w = world(storage, STOCK, {"name": "Mag", "expression": "COUNTDISTINCT([stock.warehouse])", "semi_additive": semi(("Data", "last"))},
              {"name": "Nr", "expression": "COUNT()", "semi_additive": semi(("Data", "last"))})
    assert one(w, "Mag", ["Data.month"]) == {(1,): 2, (2,): 1}  # the last day of each month: 01-31 (A, B), 02-28 (B only)
    assert one(w, "Nr", ["Data.month"]) == {(1,): 2, (2,): 2}  # the rows of the last day: B's two rows of 02-28


# ── no value, no day ─────────────────────────────────────────────────────────
def test_a_day_with_no_value_is_not_the_last_day_with_data(storage):
    frame = pl.DataFrame({"warehouse": ["A", "A", "A"], "day": [D(2024, 1, 31), D(2024, 2, 10), D(2024, 2, 11)], "qty": [12, None, None]})
    w = world(storage, frame)
    assert one(w, "Giacenza") == 12  # the 11th and the 10th hold no stock figure: the last day that has one is the 31st
    assert one(w, "Giacenza", ["Data.month"]) == {(1,): 12, (2,): None}  # February has rows and no figure: no value, not a zero
    assert one(w, "Movimenti") == 12


def test_a_row_without_a_date_is_not_part_of_the_semi_additive_measure_only(storage):
    frame = pl.DataFrame({"warehouse": ["A", "A", "B"], "day": [D(2024, 1, 31), None, None], "qty": [12, 100, 5]})
    w = world(storage, frame)
    rows = {r["Magazzino"]: r for r in w.rows({"measures": ["Giacenza", "Movimenti"], "attributes": ["Magazzino"]})}
    assert rows == {"A": {"Magazzino": "A", "Giacenza": 12, "Movimenti": 112}, "B": {"Magazzino": "B", "Giacenza": None, "Movimenti": 5}}


def test_a_group_of_rows_without_a_date_is_left_out_of_a_question_of_semi_additive_measures_only(storage):
    frame = pl.DataFrame({"warehouse": ["A", "B"], "day": [D(2024, 1, 31), None], "qty": [12, 5]})
    w = world(storage, frame)
    assert w.rows({"measures": ["Giacenza"], "attributes": ["Magazzino"]}) == [{"Magazzino": "A", "Giacenza": 12}]


def test_a_date_time_is_collapsed_at_its_day(storage):
    frame = pl.DataFrame({"warehouse": ["A"] * 3, "day": [dt.datetime(2024, 1, 31, 10), dt.datetime(2024, 1, 31, 18), dt.datetime(2024, 2, 1, 9)],
                          "qty": [5, 6, 4]})
    w = world(storage, frame)
    assert one(w, "Giacenza") == 4
    assert one(w, "Giacenza", ["Data.month"]) == {(1,): 11, (2,): 4}  # the day's rows add up: 5 + 6, then the last day
    assert one(w, "Giacenza", ["Data.day"]) == {(D(2024, 1, 31),): 11, (D(2024, 2, 1),): 4}


# ── with the other parts of a model ──────────────────────────────────────────
def test_a_semi_additive_measure_with_a_dimension_and_a_row_rule(storage):
    m = stock_model()
    m["tables"] = [{"alias": "wh", "datasource_id": 2, "join": {"from": "stock", "on": [["warehouse", "code"]]}}]
    m["attributes"] = [a for a in m["attributes"] if a["name"] != "Scenario"] + [{"name": "Zona", "table": "wh", "column": "zone"}]
    m["row_rules"] = [{"attribute": "Zona", "permissions": {"datasource_id": 90, "who": "utente", "value": "zona"}}]
    wh = pl.DataFrame({"code": ["A", "B"], "zone": ["nord", "sud"]})
    w = F.World(storage, model_json=m, stock=STOCK, wh=wh)
    w.permissions = [{"source": {"bucket": s.bucket, "key": s.key}} for s in
                     F.upload_all(storage, perm=pl.DataFrame({"utente": ["ann", "bob", "boss"], "zona": ["nord", "sud", "*"]})).values()]

    def giacenza(who, **q):
        return w.query({"measures": ["Giacenza"], "attributes": ["Data.month"], **q}, asker={"login": who}, permissions=w.permissions)["rows"]

    assert giacenza("ann") == [{"Data.month": 1, "Giacenza": 12}, {"Data.month": 2, "Giacenza": 25}]  # only warehouse A
    assert giacenza("bob") == [{"Data.month": 1, "Giacenza": 5}, {"Data.month": 2, "Giacenza": 7}]
    assert giacenza("boss") == [{"Data.month": 1, "Giacenza": 17}, {"Data.month": 2, "Giacenza": 7}]
    # with a plain measure and another list beside it the union reads the tables again, once per branch: the
    # rule holds on every branch (bob sees warehouse B only, in each of the three columns)
    m["measures"].append({"name": "Picco", "expression": "SUM([stock.qty])", "semi_additive": semi(("Data", "max"))})
    perms, w = w.permissions, F.World(storage, model_json=m, stock=STOCK, wh=wh)
    w.permissions = perms
    plan = w.compile({"measures": ["Giacenza", "Picco", "Movimenti"]}, asker={"login": "bob"}, permissions=w.permissions)["plan"]
    assert sum(1 for o in plan["operations"] if o["type"] == "union") == 2
    assert giacenza("bob", measures=["Giacenza", "Picco", "Movimenti"], attributes=[]) == [{"Giacenza": 7, "Picco": 8, "Movimenti": 20}]
    assert giacenza("ann", measures=["Giacenza", "Picco", "Movimenti"], attributes=[]) == [{"Giacenza": 25, "Picco": 25, "Movimenti": 67}]


def test_a_wide_table_answers_what_the_live_model_does(storage):
    live = world(storage, STOCK, {"name": "Rotazione", "expression": "ROUND([Movimenti] / [Giacenza], 2)"})
    plan = live.compile(form="flatten")["plan"]
    cls = live.sources["stock"].__class__
    dest = cls(bucket=plan["bucket"], key="datasets/semantic_wide_stock.parquet")
    live.engine.run(cls(bucket=plan["bucket"], key=plan["input_key"]), plan["operations"], dest, use_cache=False)
    cols = live.engine.preview(dest, [], limit=1, use_cache=False).columns
    flat = {"bucket": dest.bucket, "key": dest.key, "columns": [{"name": c.name, "dtype": c.dtype} for c in cols]}
    for q in [{"measures": ["Giacenza"]}, {"measures": ["Giacenza", "Movimenti"], "attributes": ["Data.month"]},
              {"measures": ["Rotazione"], "attributes": ["Magazzino"]}, {"measures": ["Giacenza"], "attributes": ["Magazzino", "Data"]}]:
        assert live.rows(q) == live.rows(q, flat=flat), q
    assert {r["Data.month"]: r["Giacenza"] for r in live.rows({"measures": ["Giacenza"], "attributes": ["Data.month"]}, flat=flat)} == {1: 17, 2: 7}


def test_a_list_attribute_that_is_hidden_is_in_the_wide_table(storage):
    m = stock_model()
    m["attributes"] = [a for a in m["attributes"] if a["name"] != "Scenario"]
    m["attributes"][1]["hidden"] = True
    w = F.World(storage, model_json=m, stock=STOCK)
    names = [c["name"] for c in w.compile(form="flatten")["plan"]["columns"]]
    assert "Data" in names and "Data.day" in names


# ── what is refused ──────────────────────────────────────────────────────────
SCHEMAS = {"stock": Schema({"warehouse": "String", "day": "Date", "qty": "Int64", "scenario": "String", "ok": "Boolean"})}


def problems(model_json: dict) -> list[tuple[str, str]]:
    return [(p.path, p.message) for p in semcheck.check_model(semmodel.parse(model_json), SCHEMAS)]


def with_list(items, expression="SUM([stock.qty])", extra_attributes=()) -> dict:
    m = stock_model()
    m["measures"][0] = {"name": "Giacenza", "expression": expression, "semi_additive": items}
    m["attributes"] = [*m["attributes"], *extra_attributes]
    return m


def test_a_correct_list_has_no_problem():
    assert problems(with_list(semi(("Data", "last"), ("Scenario", "max")))) == []


def test_the_check_names_the_item_that_is_wrong():
    found = problems(with_list(semi(("Data", "latest"), ("Nowhere", "last"), ("Scenario", "max"), ("Scenario", "min"))))
    assert [p for p, _ in found] == ["measures[0].semi_additive[0].take", "measures[0].semi_additive[1].attribute",
                                     "measures[0].semi_additive[3].attribute"]
    assert "last, first, min, max, avg" in found[0][1] and "no attribute" in found[1][1] and "already in the list" in found[2][1]


def test_a_date_level_is_not_an_attribute_of_the_list():
    found = problems(with_list(semi(("Data.month", "last"))))
    assert [p for p, _ in found] == ["measures[0].semi_additive[0].attribute"] and "date level" in found[0][1]


def test_an_attribute_that_cannot_be_ordered_is_refused():
    found = problems(with_list(semi(("Ok", "last")), extra_attributes=[{"name": "Ok", "table": "stock", "column": "ok"}]))
    assert [p for p, _ in found] == ["measures[0].semi_additive[0].attribute"] and "true or false" in found[0][1]


def test_a_measure_with_no_aggregate_of_its_own_cannot_have_a_list():
    found = problems(with_list(semi(("Data", "last")), expression="[Movimenti] * 2"))
    assert [p for p, _ in found] == ["measures[0].semi_additive"] and "aggregate of its own" in found[0][1]


def test_a_list_that_is_not_a_list_or_is_too_long_is_not_a_model():
    m = with_list("x")
    with pytest.raises(ModelError, match="must be a list"):
        semmodel.parse(m)
    with pytest.raises(ModelError, match="more than"):
        semmodel.parse(with_list(semi(*[("Data", "last")] * 9)))
    with pytest.raises(ModelError, match="«take» is needed"):
        semmodel.parse(with_list([{"attribute": "Data"}]))


def test_the_compiler_refuses_what_the_check_would_have(storage):
    for items, why in [(semi(("Nowhere", "last")), "no attribute"), (semi(("Data", "latest")), "latest"),
                       (semi(("Data", "last"), ("Data", "first")), "twice")]:
        w = world(storage, STOCK, model_json=with_list(items))
        with pytest.raises(ModelError, match=why):
            w.rows({"measures": ["Giacenza"]})
