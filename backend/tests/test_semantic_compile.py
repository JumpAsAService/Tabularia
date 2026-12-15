"""A question to a model, compiled and run (app/semantic/compile.py, docs/specs/semantic-models.md,
«Asking a question» and «Compiling»). The tables are the few rows of tests/semantic_fixtures.py, and every
expected number is worked out by hand from them; the same questions are asked of DuckDB, chDB and ClickHouse in
test_semantic_parity.py."""
from __future__ import annotations

import datetime as dt

import polars as pl
import pytest

from app.semantic.model import ModelError
from tests import semantic_fixtures as F


@pytest.fixture
def world(storage) -> F.World:
    return F.World(storage)


def by(rows: list[dict], key: str) -> dict:
    return {r[key]: r for r in rows}


# ── a star and a snowflake ───────────────────────────────────────────────────
def test_a_snowflake_gives_the_measures_by_a_region_two_joins_away(world):
    rows = by(world.rows({"measures": ["Ricavi", "Costi", "Margine %", "Righe", "Clienti"], "attributes": ["Regione"]}), "Regione")
    assert rows["Italia"] == {"Regione": "Italia", "Ricavi": 250.0, "Costi": 110.0, "Margine %": 56.0, "Righe": 4, "Clienti": 2}
    assert rows["Francia"] == {"Regione": "Francia", "Ricavi": 200.0, "Costi": 125.0, "Margine %": 37.5, "Righe": 2, "Clienti": 1}
    # Germania has a customer and no sale: it is not a group (the facts decide the rows)
    assert set(rows) == {"Italia", "Francia", None}


def test_a_key_that_finds_nothing_keeps_its_measures(world):
    """c9 is in no customer and one sale has no customer at all: LEFT JOIN, the measures stay with empty attributes."""
    rows = by(world.rows({"measures": ["Ricavi", "Righe"], "attributes": ["Regione"]}), "Regione")
    assert rows[None] == {"Regione": None, "Ricavi": 50.0, "Righe": 2}
    assert sum(r["Righe"] for r in rows.values()) == 8
    assert sum(r["Ricavi"] for r in rows.values()) == 500.0


def test_a_ratio_is_the_ratio_of_the_sums_never_the_mean_of_the_ratios(world):
    total = world.rows({"measures": ["Margine %"]})
    assert total == [{"Margine %": 50.0}]  # 100 * (500 - 250) / 500
    per_region = [r["Margine %"] for r in world.rows({"measures": ["Margine %"], "attributes": ["Regione"]})]
    assert sum(per_region) / len(per_region) != total[0]["Margine %"]  # 54.5: the mean of ratios is another number


def test_a_question_without_attributes_is_one_row_and_without_measures_the_distinct_values(world):
    assert world.rows({"measures": ["Righe"]}) == [{"Righe": 8}]
    rows = world.rows({"attributes": ["Fascia"]})
    assert [r["Fascia"] for r in rows] == ["Adulti", "Giovani"]
    assert world.rows({"attributes": ["Regione"]}) == [{"Regione": "Francia"}, {"Regione": "Italia"}, {"Regione": None}]


def test_the_semantic_of_every_aggregate(world):
    m = F.model()
    m["measures"] = [
        {"name": "Somma", "expression": "SUM([sales.amount])"}, {"name": "Media", "expression": "AVG([sales.amount])"},
        {"name": "Minima", "expression": "MIN([sales.order_date])"}, {"name": "Massimo", "expression": "MAX([customer.name])"},
        {"name": "Righe", "expression": "COUNT()"}, {"name": "ConImporto", "expression": "COUNT([sales.amount])"},
        {"name": "Distinti", "expression": "COUNTDISTINCT([sales.customer_id])"},
        {"name": "Grandi", "expression": "SUMIF([sales.qty] > 1, [sales.amount])"},
        {"name": "NGrandi", "expression": "COUNTIF([sales.qty] > 1)"},
        {"name": "Costo", "expression": "SUM([sales.cost])"}, {"name": "Prodotto", "expression": "SUM([sales.qty] * [sales.amount])"},
    ]
    w = F.World(world.storage, model_json=m)
    names = [x["name"] for x in m["measures"]]
    [row] = w.rows({"measures": names})
    assert row["Somma"] == 500.0  # the NULL amount is skipped
    assert row["Media"] == pytest.approx(500 / 7)  # and not counted
    assert row["Minima"] == dt.date(2024, 1, 15)
    assert row["Massimo"] == "O'Brien \\ \"Q\" ü"
    assert row["Righe"] == 8 and row["ConImporto"] == 7  # COUNT() is the rows, COUNT([x]) the values that are not NULL
    assert row["Distinti"] == 4  # c1, c2, c3, c9: the NULL is not a value
    assert row["Grandi"] == 400.0 and row["NGrandi"] == 4  # qty > 1: sales 1, 3, 4, 8
    assert row["Prodotto"] == 2 * 100 + 1 * 50 + 4 * 200 + 3 * 80 + 1 * 40 + 2 * 20 + 1 * 10  # the row with no amount adds nothing


def test_the_sum_of_nothing_but_nulls_is_null_and_a_count_of_nothing_is_zero(world):
    """Sale 4 is c3's of 2024-03-31 with no cost; SUMIF over no true condition is NULL, COUNTIF is 0."""
    m = F.model()
    m["measures"] += [{"name": "Nessuna", "expression": "SUMIF([sales.amount] > 1000, [sales.amount])"},
                      {"name": "NNessuna", "expression": "COUNTIF([sales.amount] > 1000)"},
                      {"name": "NCosti", "expression": "COUNT([sales.cost])"}]
    w = F.World(world.storage, model_json=m)
    [row] = w.rows({"measures": ["Costi", "Nessuna", "NNessuna", "NCosti", "Righe"],
                    "filters": [{"attribute": "Data ordine", "op": "=", "value": "2024-03-31"}]})
    assert row == {"Costi": None, "Nessuna": None, "NNessuna": 0, "NCosti": 0, "Righe": 1}


def test_measures_over_measures_are_expanded(world):
    m = F.model()
    m["measures"] += [{"name": "Margine", "expression": "[Ricavi] - [Costi]"},
                      {"name": "Doppio", "expression": "[Margine] * 2 + COUNT()"}]
    w = F.World(world.storage, model_json=m)
    [row] = w.rows({"measures": ["Doppio", "Margine"]})
    assert row == {"Doppio": 2 * 250.0 + 8, "Margine": 250.0}


def test_a_division_by_zero_is_null(world):
    m = F.model()
    m["measures"] += [{"name": "Rapporto", "expression": "SUM([sales.amount]) / SUM([sales.qty] - [sales.qty])"}]
    [row] = F.World(world.storage, model_json=m).rows({"measures": ["Rapporto"]})
    assert row == {"Rapporto": None}


def test_a_cycle_or_a_refused_function_is_an_error_naming_it(world):
    m = F.model()
    m["measures"] += [{"name": "A", "expression": "[B] + 1"}, {"name": "B", "expression": "[A] + 1"},
                      {"name": "Primo", "expression": "FIRST([sales.amount])"}]
    w = F.World(world.storage, model_json=m)
    with pytest.raises(ModelError, match="in a circle"):
        w.rows({"measures": ["A"]})
    with pytest.raises(ModelError, match="FIRST is not available in a model"):
        w.rows({"measures": ["Primo"]})
    with pytest.raises(ModelError, match="there is no measure «Nope»"):
        w.rows({"measures": ["Nope"]})
    with pytest.raises(ModelError, match="there is no attribute «Nope»"):
        w.rows({"attributes": ["Nope"]})


# ── a repeated key ───────────────────────────────────────────────────────────
def test_a_key_that_repeats_inflates_the_sums_and_the_check_says_so(storage):
    """The documented consequence of a dimension whose key is not unique: every fact row that finds the key is
    counted once for each of its rows. The model still answers; the check names the table and the key."""
    dup = pl.concat([F.CUSTOMER, pl.DataFrame({"id": ["c1"], "name": ["Alice bis"], "region_code": ["IT"], "age": [26]})])
    w = F.World(storage, customer=dup)
    rows = by(w.rows({"measures": ["Ricavi"], "attributes": ["Cliente"]}), "Cliente")
    assert rows["Alice"]["Ricavi"] == 150.0 and rows["Alice bis"]["Ricavi"] == 150.0  # c1's two sales, once per row of c1
    assert sum(r["Ricavi"] for r in rows.values()) == 500.0 + 150.0  # the inflation: c1's 150 counted twice
    # a question that does not need the customers does not meet the repetition
    assert w.rows({"measures": ["Ricavi"]}) == [{"Ricavi": 500.0}]
    checked = w.check(keys=True)
    assert checked["problems"] == []
    assert checked["keys"] == [
        {"table": "customer", "on": [["customer_id", "id"]], "repeated_keys": 1, "max_repeat": 2, "rows": 2},
        {"table": "region", "on": [["region_code", "code"]], "repeated_keys": 0, "max_repeat": 0, "rows": 0}]
    [warning] = checked["warnings"]
    assert warning["code"] == "key_repeats" and warning["table"] == "customer"
    assert "«id»" in warning["message"] and "1 key(s) repeat, up to 2 times" in warning["message"]


def test_keys_that_are_unique_give_no_warning(world):
    checked = world.check(keys=True)
    assert checked["warnings"] == []
    assert all(k["repeated_keys"] == 0 for k in checked["keys"])


def test_a_compound_key_joins_on_both_columns_and_is_checked_as_one(storage):
    facts = pl.DataFrame({"a": [1, 1, 2, 3], "b": ["x", "y", "x", "z"], "amount": [10.0, 20.0, 30.0, 40.0]})
    dim = pl.DataFrame({"a": [1, 1, 2], "b": ["x", "y", "x"], "label": ["L1x", "L1y", "L2x"]})
    m = {"format": 1, "facts": {"alias": "f", "datasource_id": 1},
         "tables": [{"alias": "d", "datasource_id": 2, "join": {"from": "f", "on": [["a", "a"], ["b", "b"]]}}],
         "attributes": [{"name": "Etichetta", "table": "d", "column": "label"}],
         "measures": [{"name": "Tot", "expression": "SUM([f.amount])"}], "mode": "live"}
    w = F.World(storage, model_json=m, f=facts, d=dim)
    rows = by(w.rows({"measures": ["Tot"], "attributes": ["Etichetta"]}), "Etichetta")
    assert {k: r["Tot"] for k, r in rows.items()} == {"L1x": 10.0, "L1y": 20.0, "L2x": 30.0, None: 40.0}
    assert w.check(keys=True)["keys"][0]["repeated_keys"] == 0
    twice = pl.concat([dim, dim.head(1)])  # (1, x) twice: the pair repeats, while a alone and b alone repeat anyway
    w2 = F.World(storage, model_json=m, f=facts, d=twice)
    assert w2.check(keys=True)["keys"][0] == {"table": "d", "on": [["a", "a"], ["b", "b"]], "repeated_keys": 1, "max_repeat": 2, "rows": 2}


# ── filters ──────────────────────────────────────────────────────────────────
def count(world, *filters) -> int:
    rows = world.rows({"measures": ["Righe"], "filters": list(filters)})
    return rows[0]["Righe"] if rows else 0  # a grouping of no rows has no group, not even a total of zero


@pytest.mark.parametrize("flt, expected", [
    ({"attribute": "Cliente", "op": "=", "value": "Alice"}, 2),
    ({"attribute": "Cliente", "op": "!=", "value": "Alice"}, 4),  # SQL: a sale with no customer is neither
    ({"attribute": "Cliente", "op": "in", "values": ["Alice", "Bob"]}, 4),
    ({"attribute": "Cliente", "op": "not_in", "values": ["Alice"]}, 4),
    ({"attribute": "Data ordine.year", "op": ">=", "value": 2025}, 4),
    ({"attribute": "Data ordine.year", "op": ">", "value": 2024}, 4),
    ({"attribute": "Data ordine.year", "op": "<", "value": 2025}, 4),
    ({"attribute": "Data ordine.year", "op": "<=", "value": 2024}, 4),
    ({"attribute": "Data ordine.year", "op": "in", "values": [2025, 2030]}, 4),
    ({"attribute": "Data ordine", "op": "between", "values": ["2024-02-01", "2024-02-29"]}, 2),
    ({"attribute": "Data ordine", "op": "<", "values": ["2024-02-01"]}, 1),
    ({"attribute": "Cliente", "op": "is_null"}, 2),
    ({"attribute": "Cliente", "op": "not_null"}, 6),
    ({"attribute": "Regione", "op": "=", "value": "Italia"}, 4),
])
def test_the_operators_of_a_filter(world, flt, expected):
    assert count(world, flt) == expected


def test_filters_are_anded(world):
    assert count(world, {"attribute": "Regione", "op": "=", "value": "Italia"},
                 {"attribute": "Data ordine.year", "op": "=", "value": 2025}) == 1


@pytest.mark.parametrize("value, expected", [
    ("O'Brien \\ \"Q\" ü", 2),  # an apostrophe, a backslash, quotes, UTF-8: found
    ("x' OR '1'='1", 0),  # a text, not SQL
    ("Alice'; DROP TABLE customer; --", 0),
    ("%", 0), ("_lice", 0), ("Ali*", 0),  # no wildcards
    ("alice", 0),  # case matters
])
def test_the_values_of_a_filter_are_literals_never_pasted_text(world, value, expected):
    assert count(world, {"attribute": "Cliente", "op": "=", "value": value}) == expected
    assert count(world, {"attribute": "Cliente", "op": "in", "values": [value, "Alice"]}) == expected + 2
    assert world.rows({"measures": ["Righe"]}) == [{"Righe": 8}]  # nothing was dropped


@pytest.mark.parametrize("flt, words", [
    ({"attribute": "Cliente", "op": "=", "value": 5}, "wants a text"),
    ({"attribute": "Data ordine.year", "op": "=", "value": "2025"}, "wants a number"),
    ({"attribute": "Data ordine.year", "op": "=", "value": True}, "wants a number"),
    ({"attribute": "Cliente", "op": "in", "values": []}, "takes from 1 to 1000 values"),
    ({"attribute": "Cliente", "op": "in", "values": [None]}, "wants a text"),
    ({"attribute": "Cliente", "op": "between", "values": ["a"]}, "two values"),
    ({"attribute": "Cliente", "op": "like", "value": "A%"}, "is not an operator"),
    ({"attribute": "Cliente", "op": "is_null", "value": "x"}, "takes no value"),
    ({"attribute": "Cliente", "op": "=", "values": ["a", "b"]}, "takes one value"),
    ({"attribute": "Cliente", "op": "=", "value": "a", "sql": "1=1"}, "is not a part of a filter"),
    ({"attribute": "Ghost", "op": "=", "value": "a"}, "there is no attribute «Ghost»"),
    ({"attribute": "Data ordine", "op": "=", "value": "15/01/2024"}, "wants a date, as 2025-01-31"),
    ({"op": "="}, "names an attribute"),
])
def test_a_filter_that_cannot_be_applied_is_refused_with_its_reason(world, flt, words):
    with pytest.raises(Exception, match=words):
        count(world, flt)


@pytest.mark.parametrize("engine", ["duckdb", "chdb"])
@pytest.mark.parametrize("value", ["abc", "20240115", "2024-W03-1", "2024-01-15T00:00:00", "2024-02-30"])
def test_a_date_filter_takes_an_iso_date_only_as_a_mistake_of_the_question(storage, engine, value):
    """Not the engine's error, which a person who reads the model through its publisher is told only in general (a
    400), and not two answers: DuckDB compared a date with «2024-01-15T00:00:00» where chDB refused it."""
    from app.tasks import semantic_jobs

    w = F.World(storage, engine=engine)
    q = {"measures": ["Righe"], "filters": [{"attribute": "Data ordine", "op": ">=", "value": value}]}
    out = semantic_jobs.run("query", w.payload(q), w.engines)
    assert out["ok"] is False and out["error"] == "unprocessable" and "wants a date, as 2025-01-31" in out["detail"], out
    assert w.rows({**q, "filters": [{**q["filters"][0], "value": "2025-01-01"}]}) == [{"Righe": 4}]


def test_a_date_time_filter_takes_a_date_or_an_iso_date_time(world):
    m = F.model()
    m["attributes"].append({"name": "Quando", "table": "sales", "column": "ts"})
    ts = F.SALES.with_columns(pl.col("order_date").cast(pl.Datetime).alias("ts"))
    w = F.World(world.storage, model_json=m, sales=ts)
    for value, n in (("2025-01-01", 4), ("2025-01-01T00:00:00", 4), ("2025-01-01 00:00:01", 3)):
        assert w.rows({"measures": ["Righe"], "filters": [{"attribute": "Quando", "op": ">=", "value": value}]}) == [{"Righe": n}]
    with pytest.raises(ModelError, match="wants a date-time"):
        w.rows({"measures": ["Righe"], "filters": [{"attribute": "Quando", "op": ">=", "value": "2025-01-01T00:00:00Z"}]})


# ── sorting, the limit, truncation ───────────────────────────────────────────
def test_sorted_by_a_measure_and_by_an_attribute(world):
    q = {"measures": ["Ricavi"], "attributes": ["Regione"]}
    assert [r["Regione"] for r in world.rows({**q, "sort": [{"by": "Ricavi", "direction": "desc"}]})] == ["Italia", "Francia", None]
    assert [r["Regione"] for r in world.rows({**q, "sort": [{"by": "Ricavi", "direction": "asc"}]})] == [None, "Francia", "Italia"]
    # NULLs last, whichever the direction (the engines' standard)
    assert [r["Regione"] for r in world.rows({**q, "sort": [{"by": "Regione", "direction": "desc"}]})] == ["Italia", "Francia", None]
    assert [r["Regione"] for r in world.rows(q)] == ["Francia", "Italia", None]  # by default: by the attributes


def test_the_limit_asks_one_more_to_know_whether_there_were_more_groups(world):
    q = {"measures": ["Righe"], "attributes": ["Regione"], "sort": [{"by": "Righe", "direction": "desc"}]}
    two = world.query({**q, "limit": 2})
    assert len(two["rows"]) == 2 and two["truncated"] is True
    three = world.query({**q, "limit": 3})
    assert len(three["rows"]) == 3 and three["truncated"] is False
    last = world.compile({**q, "limit": 2})["plan"]["operations"][-1]
    assert last == {"type": "limit", "params": {"n": 3}}


@pytest.mark.parametrize("limit", [0, -1, 10_001, "5", True, 1.5])
def test_the_limit_is_a_whole_number_up_to_ten_thousand(world, limit):
    with pytest.raises(ModelError, match="«limit» is a whole number from 1 to 10000"):
        world.query({"measures": ["Righe"], "limit": limit})


def test_a_sort_by_what_is_not_in_the_answer_is_refused(world):
    with pytest.raises(ModelError, match="ask for it too"):
        world.query({"measures": ["Righe"], "attributes": ["Regione"], "sort": [{"by": "Ricavi"}]})


@pytest.mark.parametrize("q, words", [
    ({}, "at least one measure or one attribute"),
    ({"measures": ["Righe", "Righe"]}, "names the same thing twice"),
    ({"measures": ["Righe"], "extra": 1}, "is not a part of a question"),
    ({"measures": "Righe"}, "is a list of names"),
    ({"measures": ["Righe"], "filters": ["x"]}, "list of filters"),
])
def test_a_question_that_is_not_one(world, q, words):
    with pytest.raises(ModelError, match=words):
        world.query(q)


# ── the date levels ──────────────────────────────────────────────────────────
def test_the_date_levels_are_numbers_the_day_and_the_monday_of_the_week(world):
    rows = world.rows({"attributes": ["Data ordine.year", "Data ordine.quarter", "Data ordine.month", "Data ordine.day", "Data ordine.week"],
                       "measures": ["Righe"], "limit": 100})
    dates = F.SALES["order_date"].to_list()
    assert sorted(r["Data ordine.day"] for r in rows) == sorted(dates)
    for r in rows:
        d = r["Data ordine.day"]
        assert r["Data ordine.year"] == d.year and r["Data ordine.month"] == d.month
        assert r["Data ordine.quarter"] == (d.month - 1) // 3 + 1
        assert r["Data ordine.week"] == d - dt.timedelta(days=d.weekday()) and r["Data ordine.week"].weekday() == 0


def test_the_levels_of_a_date_time_and_of_a_calculated_date(storage):
    frame = pl.DataFrame({"t": [dt.datetime(2024, 12, 30, 23, 59), dt.datetime(2025, 1, 5, 0, 0)], "amount": [1.0, 2.0]})
    m = {"format": 1, "facts": {"alias": "f", "datasource_id": 1}, "tables": [],
         "attributes": [{"name": "Quando", "table": "f", "column": "t", "dates": True},
                        {"name": "Dopo", "table": "f", "expression": 'DATEADD("m", 2, [f.t])', "dates": True}],
         "measures": [{"name": "Tot", "expression": "SUM([f.amount])"}], "mode": "live"}
    w = F.World(storage, model_json=m, f=frame)
    rows = w.rows({"attributes": ["Quando.day", "Quando.week", "Quando.quarter", "Dopo.month"], "measures": ["Tot"]})
    assert rows[0] == {"Quando.day": dt.date(2024, 12, 30), "Quando.week": dt.date(2024, 12, 30), "Quando.quarter": 4,
                       "Dopo.month": 2, "Tot": 1.0}
    assert rows[1]["Quando.week"] == dt.date(2024, 12, 30)  # Sunday 2025-01-05 belongs to the week of Monday 2024-12-30
    with pytest.raises(ModelError, match="no attribute «Quando.hour»"):
        w.rows({"attributes": ["Quando.hour"]})


# ── only the tables a question needs ─────────────────────────────────────────
def chain_tables(plan):
    return plan["tables"], [op["params"]["how"] for op in plan["operations"] if op["type"] == "join"]


def test_only_the_tables_a_question_needs_and_the_way_to_them_are_read(world):
    p = lambda q: world.compile(q)["plan"]  # noqa: E731
    assert chain_tables(p({"measures": ["Ricavi"], "attributes": ["Data ordine.year"]})) == (["sales"], [])
    assert chain_tables(p({"measures": ["Righe"], "attributes": ["Cliente"]})) == (["sales", "customer"], ["left"])
    # the region is two joins away: the customer is on the way
    assert chain_tables(p({"measures": ["Righe"], "attributes": ["Regione"]})) == (["sales", "customer", "region"], ["left", "left"])
    # a filter needs its table as an attribute does
    assert chain_tables(p({"measures": ["Righe"], "filters": [{"attribute": "Cliente", "op": "is_null"}]}))[0] == ["sales", "customer"]
    # a measure over a dimension's column
    m = F.model()
    m["measures"].append({"name": "Eta media", "expression": "AVG([customer.age])"})
    plan = F.World(world.storage, model_json=m).compile({"measures": ["Eta media"]})["plan"]
    assert plan["tables"] == ["sales", "customer"]


def test_the_chain_is_made_of_the_flows_own_operations(world):
    plan = world.compile({"measures": ["Margine %"], "attributes": ["Regione"], "sort": [{"by": "Margine %"}]})["plan"]
    assert [op["type"] for op in plan["operations"]] == ["select", "rename", "join", "join", "compute", "group_by", "compute",
                                                          "select", "sort", "limit"]
    assert plan["bucket"] == F.BUCKET and plan["input_key"].endswith("semantic_sales.parquet")
    join = plan["operations"][2]["params"]
    assert join["how"] == "left" and join["left_on"] == ["sales.customer_id"] and join["right_on"] == ["customer.id"]
    assert join["right"]["operations"][1] == {"type": "rename", "params": {"mapping": {"id": "customer.id", "region_code": "customer.region_code"}}}
    # the aggregates are group_by's, the arithmetic around them is computed after the grouping
    group = plan["operations"][5]["params"]
    assert group["by"] == ["Regione"]
    assert {(a["column"], a["func"]) for a in group["aggregations"]} == {("sales.amount", "sum"), ("sales.cost", "sum")}
    assert plan["operations"][6]["params"]["columns"][0]["name"] == "Margine %"
    assert [c["name"] for c in plan["columns"]] == ["Regione", "Margine %"]


def test_the_sum_over_the_same_column_is_computed_once(world):
    plan = world.compile({"measures": ["Ricavi", "Margine %"]})["plan"]
    group = next(op for op in plan["operations"] if op["type"] == "group_by")["params"]
    assert len(group["aggregations"]) == 2  # sum(amount), sum(cost), though Ricavi is in two measures


def test_polars_has_no_models(world):
    with pytest.raises(ModelError, match="needs another engine than Polars"):
        world.compile({"measures": ["Righe"]}, engine="polars")
    with pytest.raises(ModelError, match="cannot run on «oracle»"):
        world.compile({"measures": ["Righe"]}, engine="oracle")


# ── the wide table ───────────────────────────────────────────────────────────
def test_flatten_is_the_facts_rows_with_every_attribute_and_the_columns_the_measures_read(world):
    plan = world.compile(form="flatten")["plan"]
    names = [c["name"] for c in plan["columns"]]
    assert names == ["Cliente", "Regione", "Fascia", "Data ordine", "Data ordine.year", "Data ordine.quarter", "Data ordine.month",
                     "Data ordine.day", "Data ordine.week", "sales.amount", "sales.cost", "sales.customer_id"]
    res = world.engine.preview(world.sources["sales"].__class__(bucket=plan["bucket"], key=plan["input_key"]), plan["operations"], limit=100)
    assert [c.name for c in res.columns] == names
    assert res.row_count == 8  # the grain is the facts'
    rows = {r["sales.customer_id"]: r for r in res.rows if r["sales.customer_id"] in ("c1", "c9")}
    assert rows["c1"]["Regione"] == "Italia" and rows["c1"]["Cliente"] == "Alice" and rows["c1"]["Fascia"] == "Giovani"
    assert rows["c9"]["Regione"] is None and rows["c9"]["sales.amount"] == 40.0


def test_flatten_writes_every_attribute_the_hidden_ones_too(world):
    m = F.model()
    m["attributes"][2]["hidden"] = True  # Fascia: hidden and in no hierarchy
    m["attributes"][0]["hidden"] = True  # Cliente: hidden, but a hierarchy drills down to it
    names = [c["name"] for c in F.World(world.storage, model_json=m).compile(form="flatten")["plan"]["columns"]]
    assert "Fascia" in names and "Cliente" in names


def test_a_filter_on_a_hidden_attribute_answers_alike_live_and_over_the_wide_table(storage):
    """A hidden attribute is still usable in a filter: the written table must have it, or a question over it fails."""
    m = F.model()
    m["attributes"][2]["hidden"] = True  # Fascia: hidden and in no hierarchy
    live = F.World(storage, model_json=m)
    plan = live.compile(form="flatten")["plan"]
    src = live.sources["sales"].__class__
    dest = src(bucket=plan["bucket"], key="datasets/semantic_wide_hidden.parquet")
    live.engine.run(src(bucket=plan["bucket"], key=plan["input_key"]), plan["operations"], dest, use_cache=False)
    cols = live.engine.preview(dest, [], limit=1, use_cache=False).columns
    flat = {"bucket": dest.bucket, "key": dest.key, "columns": [{"name": c.name, "dtype": c.dtype} for c in cols]}
    for q in [{"measures": ["Ricavi"], "attributes": ["Regione"], "filters": [{"attribute": "Fascia", "op": "in", "values": ["Giovani"]}]},
              {"measures": ["Ricavi", "Righe"], "filters": [{"attribute": "Fascia", "op": "!=", "value": "Giovani"}]}]:
        rows = live.rows(q)
        assert rows and rows == live.rows(q, flat=flat), q


def test_a_table_that_gives_no_column_is_not_joined_in_the_wide_table(world):
    m = F.model()
    m["attributes"] = [a for a in m["attributes"] if a["table"] == "sales"]
    m["hierarchies"] = []
    plan = F.World(world.storage, model_json=m).compile(form="flatten")["plan"]
    assert plan["tables"] == ["sales"]


def test_the_materialized_table_answers_what_the_live_model_does(storage):
    """«A model's figure is the same whether asked live or over the materialized table»: the wide table is written by
    the engine from the flatten chain, and asked with the same compiler over one table."""
    live = F.World(storage)
    plan = live.compile(form="flatten")["plan"]
    src = live.sources["sales"].__class__
    dest = src(bucket=plan["bucket"], key="datasets/semantic_wide.parquet")
    live.engine.run(src(bucket=plan["bucket"], key=plan["input_key"]), plan["operations"], dest, use_cache=False)
    cols = live.engine.preview(dest, [], limit=1, use_cache=False).columns
    flat = {"bucket": dest.bucket, "key": dest.key, "columns": [{"name": c.name, "dtype": c.dtype} for c in cols]}
    questions = [
        {"measures": ["Ricavi", "Costi", "Margine %", "Righe", "Clienti"], "attributes": ["Regione"]},
        {"measures": ["Ricavi"], "attributes": ["Data ordine.year", "Fascia"]},
        {"measures": ["Righe"], "attributes": ["Data ordine.week"], "filters": [{"attribute": "Regione", "op": "in", "values": ["Italia"]}]},
        {"measures": ["Ricavi", "Margine %"]},
        {"attributes": ["Cliente"], "filters": [{"attribute": "Data ordine.year", "op": ">=", "value": 2025}]},
    ]
    for q in questions:
        a, b = live.rows(q), live.rows(q, flat=flat)
        assert a == b, q
    tables = live.compile(questions[0], flat=flat)["plan"]
    assert tables["tables"] == [] and not any(op["type"] == "join" for op in tables["operations"])
    with pytest.raises(ModelError, match="has no column"):
        live.rows({"attributes": ["Data ordine.year"], "filters": [{"attribute": "Cliente", "op": "=", "value": "x"}]}, flat={**flat, "columns": []})


# ── row rules ────────────────────────────────────────────────────────────────
def ruled(storage, *attributes: str, mode_extra=None) -> F.World:
    """The model with a rule on each named attribute, and the permissions of the fixtures as their datasources."""
    m = F.model()
    m["attributes"].append({"name": "Eta", "table": "customer", "column": "age"})
    columns = {"Regione": ("utente", "regione"), "Fascia": ("utente", "fascia"), "Eta": ("utente", "regione")}
    frames = {"Regione": F.PERMISSIONS, "Fascia": F.PERMISSIONS_FASCIA, "Eta": F.PERMISSIONS}
    m["row_rules"] = [{"attribute": a, "permissions": {"datasource_id": 90 + i, "who": columns[a][0], "value": columns[a][1]}}
                      for i, a in enumerate(attributes)]
    w = F.World(storage, model_json=m)
    w.permissions = [{"source": {"bucket": s.bucket, "key": s.key}} for s in
                     F.upload_all(storage, **{f"perm{i}": frames[a] for i, a in enumerate(attributes)}).values()]
    return w


def ask(w: F.World, who, question=None, **extra) -> dict:
    return w.query(question or {"measures": ["Righe"], "attributes": ["Regione"]}, asker=who, permissions=w.permissions, **extra)


def seen(answer: dict, key="Regione") -> set:
    return {r[key] for r in answer["rows"]}


def test_a_model_with_row_rules_is_closed_to_whoever_is_not_in_the_permissions(storage):
    w = ruled(storage, "Regione")
    answer = ask(w, {"login": "stranger", "groups": ["nobody"]})
    assert answer["rows"] == [] and answer["truncated"] is False and "chain" not in answer
    assert [x["code"] for x in answer["warnings"]] == ["no_rows_visible"]
    assert [c["name"] for c in answer["columns"]] == ["Regione", "Righe"]  # still an answer: not an error


def test_the_rule_gives_the_asker_the_regions_of_the_permissions_only(storage):
    w = ruled(storage, "Regione")
    answer = ask(w, {"login": "alice"})
    assert seen(answer) == {"Italia", "Francia"} and answer["warnings"] == []
    assert sum(r["Righe"] for r in answer["rows"]) == 6  # the sales with no region (c9, NULL key) are not alice's to see
    assert seen(ask(w, {"login": "carol"})) == {"Italia"}


def test_a_star_is_every_row_including_the_rows_with_no_region(storage):
    w = ruled(storage, "Regione")
    answer = ask(w, {"login": "boss"}, explain=True)
    assert seen(answer) == {"Italia", "Francia", None}
    assert not any(op["type"] == "filter" for op in answer["chain"])
    assert sum(r["Righe"] for r in answer["rows"]) == 8


def test_the_asker_is_known_by_login_email_and_groups_without_regard_to_case_or_spaces(storage):
    w = ruled(storage, "Regione")
    assert seen(ask(w, {"login": "  ALICE "})) == {"Italia", "Francia"}
    assert seen(ask(w, {"login": "zed", "email": "Bob@X.com"})) == {"Italia", "Francia", None}  # a row with who = bob@x.com and *
    # a group is a name like another: the permissions of the group and the person are added
    assert seen(ask(w, {"login": "zed", "groups": ["EU", "carol"]})) == {"Italia", "Francia"}  # Germania has no sales
    for bad in (None, "alice", {}, {"login": " ", "groups": []}):
        with pytest.raises(ModelError, match="asked by someone"):
            ask(w, bad)


def test_the_rule_holds_through_the_snowflake_even_when_the_question_does_not_ask_the_region(storage):
    """The rule is on the region, two joins away; a question about the customers must still be cut by it."""
    w = ruled(storage, "Regione")
    answer = ask(w, {"login": "carol"}, {"measures": ["Righe"], "attributes": ["Cliente"]})
    assert seen(answer, "Cliente") == {"Alice", "O'Brien \\ \"Q\" ü"}  # the Italian customers
    assert sum(r["Righe"] for r in answer["rows"]) == 4
    assert answer["tables"] == ["sales", "customer", "region"]
    assert ask(w, {"login": "carol"}, {"measures": ["Righe"]})["rows"] == [{"Righe": 4}]
    # and a filter of the asker cannot widen it: the two are ANDed
    both = ask(w, {"login": "carol"}, {"measures": ["Righe"], "filters": [{"attribute": "Regione", "op": "=", "value": "Francia"}]})
    assert both["rows"] == []


def test_several_rules_are_anded(storage):
    w = ruled(storage, "Regione", "Fascia")
    assert seen(ask(w, {"login": "carol"}, {"measures": ["Righe"], "attributes": ["Regione", "Fascia"]}), "Fascia") == {"Giovani"}
    # dan: Italy and adults only: O'Brien (33)
    rows = ask(w, {"login": "dan"}, {"measures": ["Righe"], "attributes": ["Regione", "Fascia"]})["rows"]
    assert rows == [{"Regione": "Italia", "Fascia": "Adulti", "Righe": 2}]
    # alice has a region and no age band: the second rule closes everything
    assert ask(w, {"login": "alice"})["rows"] == []
    # boss has a star in both: every row, the rows with no region included
    assert seen(ask(w, {"login": "boss"})) == {"Italia", "Francia", None}


def test_a_rule_without_its_permissions_source_is_an_error_not_an_open_door(storage):
    w = ruled(storage, "Regione")
    for given in (None, [], [None], [{"source": {}}]):
        with pytest.raises(ModelError, match="permissions"):
            w.query({"measures": ["Righe"]}, asker={"login": "alice"}, permissions=given)


def test_the_values_of_the_permissions_are_literals_too(storage):
    w = ruled(storage, "Regione")
    answer = ask(w, {"login": "pat"})
    assert answer["rows"] == [] and answer["warnings"] == []  # texts that are no region: nothing found, nothing broken
    assert ask(w, {"login": "boss"})["rows"] != []


def test_a_numeric_rule_keeps_the_values_that_are_numbers_and_says_what_it_left_out(storage):
    w = ruled(storage, "Eta")
    w.permissions = [{"source": {"bucket": F.BUCKET, "key": "datasets/semantic_ages.parquet"}}]
    F.upload_df(storage, pl.DataFrame({"utente": ["ned"] * 4, "regione": ["25", "40", "abc", "7.5"]}), "datasets/semantic_ages.parquet")
    answer = ask(w, {"login": "ned"}, {"measures": ["Righe"], "attributes": ["Eta"]})
    assert seen(answer, "Eta") == {25, 40}
    assert [x["code"] for x in answer["warnings"]] == ["permission_values_ignored"]
    assert "2 value(s)" in answer["warnings"][0]["message"] and "«Eta»" in answer["warnings"][0]["message"]


def test_the_permissions_have_a_cap_above_which_it_is_an_error(storage, monkeypatch):
    from app.semantic import service

    monkeypatch.setattr(service, "MAX_PERMISSION_VALUES", 1)
    w = ruled(storage, "Regione")
    with pytest.raises(ModelError, match="more than 1 values"):
        ask(w, {"login": "alice"})
    assert seen(ask(w, {"login": "carol"})) == {"Italia"}  # one value is within the cap


def test_a_model_without_rules_ignores_the_asker(storage):
    w = F.World(storage)
    assert w.rows({"measures": ["Righe"]}, asker={"login": "anyone"}) == [{"Righe": 8}]


def test_the_check_of_a_ruled_model_reads_the_permissions_columns(storage):
    w = ruled(storage, "Regione")
    assert w.check(permissions=w.permissions)["problems"] == []
    m = w.model
    m["row_rules"][0]["permissions"]["value"] = "ghost"
    found = w.check(permissions=w.permissions)["problems"]
    assert [p["path"] for p in found] == ["row_rules[0].permissions.value"]


# ── what the permissions' values become ──────────────────────────────────────
def test_a_whole_number_of_the_permissions_stays_that_number_at_any_size():
    from app.reports import sql as rsql
    from app.semantic.compile import _coerce

    assert _coerce(rsql.INT, "9007199254740993") == 9007199254740993  # a float would give ...992, another key
    assert _coerce(rsql.INT, " +12 ") == 12 and _coerce(rsql.INT, "-9223372036854775808") == -2**63
    assert _coerce(rsql.INT, "12.0") == 12 and _coerce(rsql.INT, "1e3") == 1000
    for bad in ("9223372036854775808", "12.5", "abc", "", "nan", "inf", "1e400"):
        assert _coerce(rsql.INT, bad) is None, bad
    assert _coerce(rsql.FLOAT, "nan") is None and _coerce(rsql.FLOAT, "1e400") is None and _coerce(rsql.FLOAT, "2.5") == 2.5


def test_a_big_id_in_the_permissions_selects_that_row_and_not_its_neighbour(storage):
    facts = pl.DataFrame({"id": [9007199254740992, 9007199254740993, 5], "amount": [1.0, 10.0, 100.0]})
    m = {"format": 1, "facts": {"alias": "f", "datasource_id": 1}, "tables": [],
         "attributes": [{"name": "Chiave", "table": "f", "column": "id"}],
         "measures": [{"name": "Tot", "expression": "SUM([f.amount])"}], "mode": "live",
         "row_rules": [{"attribute": "Chiave", "permissions": {"datasource_id": 9, "who": "u", "value": "v"}}]}
    w = F.World(storage, model_json=m, f=facts)
    src = F.upload_df(storage, pl.DataFrame({"u": ["ann"], "v": ["9007199254740993"]}), "datasets/semantic_big.parquet")
    perms = [{"source": {"bucket": src.bucket, "key": src.key}}]
    rows = w.rows({"measures": ["Tot"], "attributes": ["Chiave"]}, asker={"login": "ann"}, permissions=perms)
    assert rows == [{"Chiave": 9007199254740993, "Tot": 10.0}]


def test_a_date_of_the_permissions_that_is_not_ISO_is_left_out_with_a_warning_not_an_error(storage):
    m = F.model()
    m["row_rules"] = [{"attribute": "Data ordine", "permissions": {"datasource_id": 9, "who": "u", "value": "v"}}]
    w = F.World(storage, model_json=m)
    src = F.upload_df(storage, pl.DataFrame({"u": ["ann"] * 3, "v": ["15/01/2024", "2024-02-10", "2024-13-45"]}), "datasets/semantic_dates.parquet")
    perms = [{"source": {"bucket": src.bucket, "key": src.key}}]
    answer = w.query({"measures": ["Righe"], "attributes": ["Data ordine"]}, asker={"login": "ann"}, permissions=perms)
    assert [r["Data ordine"] for r in answer["rows"]] == [dt.date(2024, 2, 10)]
    assert [x["code"] for x in answer["warnings"]] == ["permission_values_ignored"] and "2 value(s)" in answer["warnings"][0]["message"]
    only_bad = F.upload_df(storage, pl.DataFrame({"u": ["bob"], "v": ["15/01/2024"]}), "datasets/semantic_dates2.parquet")
    nothing = w.query({"measures": ["Righe"]}, asker={"login": "bob"}, permissions=[{"source": {"bucket": only_bad.bucket, "key": only_bad.key}}])
    assert nothing["rows"] == [] and nothing["warnings"][0]["code"] == "no_rows_visible"


# ── what must be a 4xx and not a 500 ─────────────────────────────────────────
def test_a_broken_attribute_formula_is_a_model_error_not_an_exception_of_the_parser(world):
    from app.tasks import semantic_jobs

    m = F.model()
    m["attributes"].append({"name": "Rotto", "table": "customer", "expression": "[customer.age"})
    m["attributes"].append({"name": "Con aggregato", "table": "customer", "expression": "SUM([customer.age])"})
    m["attributes"].append({"name": "Vuoto", "table": "customer", "expression": ""})
    w = F.World(world.storage, model_json=m)
    for name in ("Rotto", "Con aggregato", "Vuoto"):
        with pytest.raises(ModelError, match=f"attribute «{name}»"):
            w.rows({"measures": ["Righe"], "attributes": [name]})
        out = semantic_jobs.run("query", w.payload({"measures": ["Righe"], "attributes": [name]}), w.engines)
        assert out["ok"] is False and out["error"] == "unprocessable", out


def test_an_attribute_that_is_not_a_column_and_not_a_formula_the_check_says_it(world):
    m = F.model()
    m["attributes"][0] = {"name": "Cliente", "table": "customer", "column": "name", "expression": '"x"'}
    found = F.World(world.storage, model_json=m).check()["problems"]
    assert [p["path"] for p in found] == ["attributes[0]"]


def test_requests_that_were_a_500_are_a_message(world):
    from app.semantic import service

    with pytest.raises(ModelError, match="asc or desc"):
        world.rows({"measures": ["Righe"], "attributes": ["Regione"], "sort": [{"by": "Righe", "direction": 5}]})
    with pytest.raises(ModelError, match="asc or desc"):
        world.rows({"measures": ["Righe"], "attributes": ["Regione"], "sort": [{"by": "Righe", "direction": ["asc"]}]})
    for now in ("yesterday", 12, "2025-13-45"):
        with pytest.raises(ModelError, match="«now» is a date-time"):
            world.rows({"measures": ["Righe"]}, now=now)
    # the keys of a table that has its columns and no source
    tables = {**world.tables, "customer": {"columns": [{"name": "id", "dtype": "String"}, {"name": "region_code", "dtype": "String"},
                                                        {"name": "name", "dtype": "String"}, {"name": "age", "dtype": "Int64"}]}}
    with pytest.raises(ModelError, match="«customer» has no source to read its keys from"):
        service.check_payload({"model": world.model, "tables": tables, "engine": "duckdb", "keys": True}, world.engines)


def test_a_request_knocked_down_during_the_check_is_not_a_problem_of_the_model(world):
    """SoftTimeLimitExceeded is an ordinary Exception for Python: the check's «a table that cannot be read» must not
    swallow it; it goes up to be answered as a request superseded."""
    from app.semantic import service

    class SoftTimeLimitExceeded(Exception):
        pass

    class Knocked:
        def preview(self, *a, **k):
            raise SoftTimeLimitExceeded()

    tables = {a: {"source": s["source"]} for a, s in world.tables.items()}
    with pytest.raises(SoftTimeLimitExceeded):
        service.check_payload({"model": world.model, "tables": tables, "engine": "duckdb"}, lambda name: Knocked())
    with pytest.raises(SoftTimeLimitExceeded):
        service.check_payload({"model": world.model, "tables": world.tables, "permissions": [{"source": tables["sales"]["source"]}],
                               "engine": "duckdb", "keys": False}, lambda name: Knocked())
    # an ordinary failure to read a table stays what it was: a problem of the model's
    class Broken:
        def preview(self, *a, **k):
            raise RuntimeError("no such file")

    out = service.check_payload({"model": world.model, "tables": tables, "engine": "duckdb"}, lambda name: Broken())
    assert out["problems"] and all("not known" in p["message"] for p in out["problems"])


def test_a_name_with_a_backslash_in_a_question_is_a_message(world):
    m = F.model()
    m["attributes"].append({"name": "Cliente\\", "table": "customer", "column": "name"})
    with pytest.raises(ModelError, match="has a backslash"):
        F.World(world.storage, model_json=m).rows({"measures": ["Righe"], "attributes": ["Cliente\\"]})


def test_a_column_with_a_trailing_backslash_is_a_message_in_a_question_not_a_failure_in_the_engine(storage):
    facts = pl.DataFrame({"id": [1, 2], "weird\\": ["a", "b"], "amount": [1.0, 2.0]})
    m = {"format": 1, "facts": {"alias": "f", "datasource_id": 1}, "tables": [], "mode": "live",
         "attributes": [{"name": "Strano", "table": "f", "column": "weird\\"}],
         "measures": [{"name": "Tot", "expression": "SUM([f.amount])"}]}
    w = F.World(storage, model_json=m, f=facts)
    with pytest.raises(ModelError, match="has a backslash"):
        w.rows({"measures": ["Tot"], "attributes": ["Strano"]})
    assert w.rows({"measures": ["Tot"]}) == [{"Tot": 3.0}]  # the column it does not read does not matter


# ── the seam of the measures that look outside their cell (spec piece 1) ─────
def _builder(world: F.World):
    from app.semantic import compile as sc
    from app.semantic import model as semmodel
    from app.semantic import service

    schemas = service.resolve_schemas(world.tables, world.engine)
    return sc._setup(semmodel.parse(world.model), schemas, service.sources_of(world.tables), "duckdb", None, None)


def _grouped(world: F.World, b, attrs: list[str], filters: list[dict]) -> dict:
    """The seam's operations for a grain and filters, run on the engine: {group: the sum of `amount`}."""
    from app.engine.base import DataSource
    from app.semantic import compile as sc
    from app.semantic import formulas

    cols = [b.attribute(a) for a in attrs]
    held = [b.make_filter(f) for f in filters]
    tree = sc._expanded(b.model, "Ricavi")
    aggregates: list[formulas.Aggregate] = []
    formulas.split(tree, aggregates, {})
    for f in formulas.aggregate_fields(tree):
        b.use(*f.split(".", 1))
    g = sc._aggregate(b, cols, held, aggregates)
    rows = world.engine.preview(DataSource(bucket=g.bucket, key=g.key), g.ops, limit=100, use_cache=False).rows
    return {tuple(r[c] for c in g.by): r[aggregates[0].column] for r in rows}


def test_the_seam_builds_a_chain_for_a_grain_and_filters_it_is_given(world):
    """The same measure at the grain of the region under the filters given, under others, under none: each its own
    chain from the same builder."""
    b = _builder(world)
    adults = {"attribute": "Fascia", "op": "=", "value": "Adulti"}
    assert _grouped(world, b, ["Regione"], []) == {("Italia",): 250.0, ("Francia",): 200.0, (None,): 50.0}
    assert _grouped(world, b, ["Regione"], [adults]) == {("Italia",): 100.0, ("Francia",): 200.0, (None,): 50.0}  # no customer: a NULL age is not < 30
    young = _grouped(world, b, [], [{"attribute": "Fascia", "op": "=", "value": "Giovani"}])
    assert list(young.values()) == [150.0]  # no grain: one group


def test_a_chain_built_for_other_filters_leaves_the_lists_the_main_holds(world):
    b = _builder(world)
    b.filter({"attribute": "Fascia", "op": "=", "value": "Adulti"})
    held = (list(b.filters), list(b.filter_bridge))
    assert len(held[0]) == 1 and held[1] == [None]
    _grouped(world, b, ["Regione"], [{"attribute": "Regione", "op": "=", "value": "Italia"}])
    _grouped(world, b, [], [])
    assert (b.filters, b.filter_bridge) == held
    assert b.held_filters() == list(zip(*held))


def test_the_question_asked_through_the_seam_is_the_question_asked_before(world):
    """The main question calls the seam with the grain and the filters it holds: the filter comes before the group_by,
    the arithmetic after it, and the cells are the same."""
    q = {"measures": ["Ricavi", "Clienti"], "attributes": ["Regione"], "filters": [{"attribute": "Fascia", "op": "=", "value": "Adulti"}]}
    kinds = [o["type"] for o in world.compile(q)["plan"]["operations"]]
    assert kinds.index("filter") < kinds.index("group_by") < kinds.index("compute", kinds.index("group_by"))
    rows = by(world.rows(q), "Regione")
    assert rows["Italia"]["Ricavi"] == 100.0 and rows["Francia"]["Ricavi"] == 200.0 and rows[None]["Ricavi"] == 50.0 and len(rows) == 3
