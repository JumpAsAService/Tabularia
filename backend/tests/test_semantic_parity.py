"""CROSS-ENGINE parity of the semantic models (DuckDB, chDB, external ClickHouse) and the BigQuery text.

The same question to the same model must give THE SAME answer on every engine; ClickHouse (the external server,
`CLICKHOUSE_TEST_HOST`) is THE reference: without it the tests that compare with it are skipped (never chDB against
itself), and with `TABULARIA_TEST_REQUIRE=clickhouse` a missing server fails the run (as in test_dbt_export.py), the
CI script's unexpected-skip check too. The function cases have their expected values written by hand, so DuckDB
and chDB are checked against the truth even without the server. Every function of the closed list of
«Compiling» has its case, with the edges where the engines part ways: a division by zero, a NULL, an integer
division, the halves of a rounding, UTF-8 text, the end of a month. The BigQuery text has no server here: it is
tested as text (it parses as BigQuery, it has no function only another dialect has).
"""
from __future__ import annotations

import datetime as dt
import importlib.util
import math
import os
import re

import polars as pl
import pytest
import sqlglot

from app.semantic import sqltext
from tests import semantic_fixtures as F

HOST = bool(os.getenv("CLICKHOUSE_TEST_HOST"))
REFERENCE = "clickhouse"
NEEDS_REFERENCE = pytest.mark.skipif(not HOST, reason="serve CLICKHOUSE_TEST_HOST: the reference is the ClickHouse server")
# the engines a function case is run on: all three, the server's only when there is one (a skip, which CI refuses)
ALL_ENGINES = [
    "duckdb",
    pytest.param("chdb", marks=pytest.mark.skipif(importlib.util.find_spec("chdb") is None, reason="chdb assente")),
    pytest.param("clickhouse", marks=NEEDS_REFERENCE),
]
# the engines compared with the reference
COMPARED = ["duckdb", pytest.param("chdb", marks=pytest.mark.skipif(importlib.util.find_spec("chdb") is None, reason="chdb assente"))]


def test_a_run_that_requires_the_clickhouse_server_has_it():
    required = {s.strip() for s in os.getenv("TABULARIA_TEST_REQUIRE", "").split(",")}
    if "clickhouse" in required and not HOST:
        pytest.fail("CLICKHOUSE_TEST_HOST is not set, and this run requires clickhouse (TABULARIA_TEST_REQUIRE)")
NOW = dt.datetime(2024, 6, 15, 12, 0)

# The rows of the function cases: a NULL row, negatives, halves, the end of a leap February, text with accents.
T = pl.DataFrame({
    "id": [1, 2, 3, 4, 5],
    "i": [7, 0, None, -3, 10],
    "f": [2.5, 0.285, None, -2.5, 1.005],
    "s": ["Città ünï", "  ab  ", None, "abc", "x,y"],
    "d": [dt.date(2024, 1, 31), dt.date(2024, 2, 29), None, dt.date(2023, 12, 31), dt.date(2024, 3, 31)],
    "ts": [dt.datetime(2024, 1, 31, 10, 30), dt.datetime(2024, 2, 29, 23, 59, 59), None, dt.datetime(2023, 12, 31), dt.datetime(2024, 3, 31, 12)],
    "b": [True, False, None, True, None],
})


def single(formula: str) -> dict:
    formula = re.sub(r"\[(i|f|s|d|ts|b)\]", r"[t.\1]", formula)  # the cases say [i]; the model says [t.i]
    return {"format": 1, "facts": {"alias": "t", "datasource_id": 1}, "tables": [],
            "attributes": [{"name": "Id", "table": "t", "column": "id"}, {"name": "V", "table": "t", "expression": formula}],
            "measures": [{"name": "N", "expression": "COUNT()"}], "mode": "live"}


def values(storage, engine: str, formula: str) -> list:
    w = F.World(storage, engine=engine, model_json=single(formula), t=T)
    rows = w.rows({"attributes": ["Id", "V"], "sort": [{"by": "Id"}]}, now=NOW.isoformat())
    return [r["V"] for r in rows]


def same(a, b) -> bool:
    if isinstance(a, float) and isinstance(b, (int, float)):
        return math.isclose(a, b, rel_tol=1e-9, abs_tol=1e-9) or (math.isnan(a) and math.isnan(b))
    return a == b


def assert_same(got: list, want: list, what: str) -> None:
    assert len(got) == len(want) and all(same(g, w) for g, w in zip(got, want)), f"{what}: {got} != {want}"


D = dt.date
N = None
# formula -> what every engine must give for the ids 1..5 (T above)
CASES = {
    # arithmetic: / is never an integer division, and a division by zero is NULL, never an error or an infinity
    "[i] / 2": [3.5, 0.0, N, -1.5, 5.0],
    "[i] / [i]": [1.0, N, N, 1.0, 1.0],
    "[f] / 0": [N, N, N, N, N],
    "[i] + 1": [8, 1, N, -2, 11],
    "-[i]": [-7, 0, N, 3, -10],
    "[i] > 3": [True, False, N, False, True],
    "IF([i] > 3, \"a\", \"b\")": ["a", "b", "b", "b", "a"],  # a NULL condition is false
    "IFS([i] > 5, \"big\", [i] > -5, \"mid\", \"other\")": ["big", "mid", "other", "mid", "big"],
    "ISNULL([i])": [False, False, True, False, False],
    "COALESCE([i], 99)": [7, 0, 99, -3, 10],
    "COALESCE([f], [i], 0)": [2.5, 0.285, 0.0, -2.5, 1.005],
    # rounding: halves away from zero, on the decimal as written
    "ROUND([f])": [3, 0, N, -3, 1],
    "ROUND([f], 2)": [2.5, 0.29, N, -2.5, 1.01],
    "ROUND(2.675, 2)": [2.68] * 5,
    "ROUND(-0.5)": [-1] * 5,
    "ROUND(0.5)": [1] * 5,
    "ROUND(1.5)": [2] * 5,
    "ABS([i])": [7, 0, N, 3, 10],
    "ABS([f])": [2.5, 0.285, N, 2.5, 1.005],
    "FLOOR([f])": [2, 0, N, -3, 1],
    "CEILING([f])": [3, 1, N, -2, 2],
    "POWER([i], 2)": [49, 0, N, 9, 100],
    "POWER([i], 0.5)": [math.sqrt(7), 0.0, N, N, math.sqrt(10)],  # a root of a negative is NULL
    "POWER(2, -1)": [0.5] * 5,
    "POWER([f], [f])": [2.5 ** 2.5, 0.285 ** 0.285, N, N, 1.005 ** 1.005],  # a negative base to a fraction: NULL
    "POWER([f] * 0, -1)": [N, N, N, N, N],  # 0 to a negative power
    "POWER([f] * 0, 0)": [1.0, 1.0, N, 1.0, 1.0],
    "POWER([f] * 0, 2)": [0.0, 0.0, N, 0.0, 0.0],
    "POWER(-[f] / [f] * 2, 3)": [-8.0, -8.0, N, -8.0, -8.0],
    "POWER([f] * 1e200, 2)": [N, N, N, N, N],  # overflow
    "POWER([f], 4000)": [N, 0.0, N, N, 1.005 ** 4000],  # not a finite number: NULL
    # text, UTF-8: lengths in characters; a NULL is an empty text in a concatenation, as in the reports
    "UPPER([s])": ["CITTÀ ÜNÏ", "  AB  ", N, "ABC", "X,Y"],
    "LOWER([s])": ["città ünï", "  ab  ", N, "abc", "x,y"],
    "LEFT([s], 3)": ["Cit", "  a", N, "abc", "x,y"],
    "RIGHT([s], 3)": ["ünï", "b  ", N, "abc", "x,y"],
    "MID([s], 2, 4)": ["ittà", " ab ", N, "bc", ",y"],
    "LEN([s])": [9, 6, N, 3, 3],
    "TRIM([s])": ["Città ünï", "ab", N, "abc", "x,y"],
    "REPLACE([s], \"ü\", \"u\")": ["Città unï", "  ab  ", N, "abc", "x,y"],
    "CONTAINS([s], \"ï\")": [True, False, N, False, False],
    "STARTSWITH([s], \"Cit\")": [True, False, N, False, False],
    "CONCAT([s], \"-\", [s])": ["Città ünï-Città ünï", "  ab  -  ab  ", "-", "abc-abc", "x,y-x,y"],
    "[s] & \"!\"": ["Città ünï!", "  ab  !", "!", "abc!", "x,y!"],
    "TEXT([i])": ["7", "0", "", "-3", "10"],
    "[s] & [i]": ["Città ünï7", "  ab  0", "", "abc-3", "x,y10"],
    "LEN(\"\")": [0] * 5,
    # a `;` in a text is only text (the guard of the compute expressions reads tokens, not characters)
    '[s] & "; " & [s]': ["Città ünï; Città ünï", "  ab  ;   ab  ", "; ", "abc; abc", "x,y; x,y"],
    'REPLACE([s], ",", ";")': ["Città ünï", "  ab  ", N, "abc", "x;y"],
    'CONTAINS([s], ";")': [False, False, N, False, False],
    # dates: the end of a month stays the end of a month
    "DATE(2024, 2, 29)": [D(2024, 2, 29)] * 5,
    "DATE(2023, 2, [i] + 22)": [N, D(2023, 2, 22), N, D(2023, 2, 19), N],  # the 29th and the 32nd of February: NULL
    "YEAR([d])": [2024, 2024, N, 2023, 2024],
    "MONTH([d])": [1, 2, N, 12, 3],
    "DAY([d])": [31, 29, N, 31, 31],
    "WEEKDAY([d])": [3, 4, N, 7, 7],  # the 1st of the week is a Monday: 2024-01-31 is a Wednesday
    "DATEADD(\"d\", 1, [d])": [D(2024, 2, 1), D(2024, 3, 1), N, D(2024, 1, 1), D(2024, 4, 1)],
    "DATEADD(\"m\", 1, [d])": [D(2024, 2, 29), D(2024, 3, 29), N, D(2024, 1, 31), D(2024, 4, 30)],
    "DATEADD(\"y\", 1, [d])": [D(2025, 1, 31), D(2025, 2, 28), N, D(2024, 12, 31), D(2025, 3, 31)],
    "DATEADD(\"w\", 2, [d])": [D(2024, 2, 14), D(2024, 3, 14), N, D(2024, 1, 14), D(2024, 4, 14)],
    "DATEDIFF(\"d\", [d], DATE(2024, 3, 31))": [60, 31, N, 91, 0],
    "DATEDIFF(\"m\", [d], DATE(2024, 3, 31))": [2, 1, N, 3, 0],
    "DATEDIFF(\"y\", [d], DATE(2025, 1, 30))": [0, 0, N, 1, 0],  # whole years elapsed
    "DATEDIFF(\"w\", [d], DATE(2024, 3, 31))": [8, 4, N, 13, 0],
    "[d] + 1": [D(2024, 2, 1), D(2024, 3, 1), N, D(2024, 1, 1), D(2024, 4, 1)],
    "[d] - 3": [D(2024, 1, 28), D(2024, 2, 26), N, D(2023, 12, 28), D(2024, 3, 28)],
    "[d] - DATE(2024, 1, 1)": [30, 59, N, -1, 90],
    "[d] > DATE(2024, 1, 31)": [False, True, N, False, True],
    "YEAR([ts])": [2024, 2024, N, 2023, 2024],
    "DATEADD(\"m\", 1, [ts])": [dt.datetime(2024, 2, 29, 10, 30), dt.datetime(2024, 3, 29, 23, 59, 59), N, dt.datetime(2024, 1, 31), dt.datetime(2024, 4, 30, 12)],
    "DATEDIFF(\"m\", [ts], DATE(2024, 3, 31))": [2, 1, N, 3, 0],
    "TODAY()": [D(2024, 6, 15)] * 5,
}


@pytest.mark.parametrize("engine", ALL_ENGINES)
@pytest.mark.parametrize("formula", list(CASES))
def test_every_function_of_the_closed_list_gives_the_same_value_on_every_engine(storage, engine, formula):
    assert_same(values(storage, engine, formula), CASES[formula], f"{formula} on {engine}")


def test_every_function_of_the_list_has_a_case():
    text = " ".join(CASES)
    for name in sorted(sqltext.SCALAR_FUNCTIONS):
        assert f"{name}(" in text or name in ("CONCAT",) and "&" in text, f"no case for {name}"


# ── the aggregates and the questions ─────────────────────────────────────────
QUESTIONS = [
    {"measures": ["Ricavi", "Costi", "Margine %", "Righe", "Clienti"], "attributes": ["Regione"]},
    {"measures": ["Ricavi"], "attributes": ["Data ordine.year", "Fascia"], "sort": [{"by": "Ricavi", "direction": "desc"}]},
    {"measures": ["Righe"], "attributes": ["Data ordine.quarter", "Data ordine.month"]},
    {"measures": ["Righe", "Ricavi"], "attributes": ["Data ordine.week"], "limit": 3},
    {"measures": ["Ricavi", "Margine %"]},
    {"attributes": ["Cliente"], "filters": [{"attribute": "Data ordine.year", "op": ">=", "value": 2025}]},
    {"measures": ["Righe"], "attributes": ["Cliente"],
     "filters": [{"attribute": "Cliente", "op": "in", "values": ["O'Brien \\ \"Q\" ü", "Alice", "x' OR '1'='1"]}]},
    {"measures": ["Righe"], "filters": [{"attribute": "Cliente", "op": "not_in", "values": ["Alice"]},
                                         {"attribute": "Data ordine", "op": "between", "values": ["2024-02-01", "2025-01-31"]}]},
    {"measures": ["Righe"], "attributes": ["Regione"], "filters": [{"attribute": "Cliente", "op": "is_null"}]},
    {"measures": ["Righe"], "attributes": ["Regione"], "filters": [{"attribute": "Regione", "op": "not_null"}]},
]


@pytest.mark.parametrize("q", range(len(QUESTIONS)))
@pytest.mark.parametrize("engine", COMPARED)
@NEEDS_REFERENCE
def test_a_question_gives_the_same_answer_on_every_engine(storage, engine, q):
    question = QUESTIONS[q]
    want = F.World(storage, engine=REFERENCE).query(question)
    got = F.World(storage, engine=engine).query(question)
    assert [c["name"] for c in got["columns"]] == [c["name"] for c in want["columns"]]
    assert got["truncated"] == want["truncated"] and len(got["rows"]) == len(want["rows"])
    for a, b in zip(got["rows"], want["rows"]):
        assert a.keys() == b.keys() and all(same(a[k], b[k]) for k in a), (question, a, b)


@NEEDS_REFERENCE
def test_the_aggregates_are_the_same_on_every_engine_with_nulls_and_strings(storage):
    m = F.model()
    m["measures"] = [
        {"name": "Somma", "expression": "SUM([sales.amount])"}, {"name": "Media", "expression": "AVG([sales.amount])"},
        {"name": "Minima", "expression": "MIN([sales.order_date])"}, {"name": "Massimo", "expression": "MAX([customer.name])"},
        {"name": "Righe", "expression": "COUNT()"}, {"name": "ConImporto", "expression": "COUNT([sales.amount])"},
        {"name": "Distinti", "expression": "COUNTDISTINCT([sales.customer_id])"},
        {"name": "Grandi", "expression": "SUMIF([sales.qty] > 1, [sales.amount])"}, {"name": "NGrandi", "expression": "COUNTIF([sales.qty] > 1)"},
        {"name": "Nessuna", "expression": "SUMIF([sales.qty] > 100, [sales.amount])"},
        {"name": "Rapporto", "expression": "SUM([sales.amount]) / SUM([sales.qty] - [sales.qty])"},
    ]
    q = {"measures": [x["name"] for x in m["measures"]], "attributes": ["Regione"]}
    want = F.World(storage, engine=REFERENCE, model_json=m).rows(q)
    for engine in ("duckdb", "chdb"):
        got = F.World(storage, engine=engine, model_json=m).rows(q)
        assert len(got) == len(want) and all(all(same(a[k], b[k]) for k in a) for a, b in zip(got, want)), engine


SEMI_QUESTIONS = [
    {"measures": ["Giacenza", "Movimenti"]},
    {"measures": ["Giacenza"], "attributes": ["Data.month"]},
    {"measures": ["Giacenza", "Movimenti", "Righe"], "attributes": ["Magazzino", "Data.year"]},
    {"measures": ["Giacenza"], "attributes": ["Data"]},
    {"measures": ["Inizio", "Picco", "Media", "Bassa"], "attributes": ["Magazzino"]},
    {"measures": ["Rotazione"], "attributes": ["Data.month"]},
]


@pytest.mark.parametrize("q", range(len(SEMI_QUESTIONS)))
@pytest.mark.parametrize("engine", COMPARED)
@NEEDS_REFERENCE
def test_a_semi_additive_measure_gives_the_same_answer_on_every_engine(storage, engine, q):
    """The «value at the largest/smallest of» aggregate (arg_max/arg_min, argMax/argMin) in the two-step chain, the
    ClickHouse server the reference."""
    from tests.test_semantic_semi_additive import STOCK, stock_model

    extra = [{"name": n, "expression": "SUM([stock.qty])", "semi_additive": [{"attribute": "Data", "take": t}]}
             for n, t in (("Inizio", "first"), ("Picco", "max"), ("Media", "avg"), ("Bassa", "min"))]
    extra.append({"name": "Rotazione", "expression": "ROUND([Movimenti] / [Giacenza], 2)"})
    m = stock_model(*extra)
    m["attributes"] = [a for a in m["attributes"] if a["name"] != "Scenario"]
    question = SEMI_QUESTIONS[q]
    want = F.World(storage, engine=REFERENCE, model_json=m, stock=STOCK).query(question)
    got = F.World(storage, engine=engine, model_json=m, stock=STOCK).query(question)
    assert [c["name"] for c in got["columns"]] == [c["name"] for c in want["columns"]]
    assert len(got["rows"]) == len(want["rows"])
    for a, b in zip(got["rows"], want["rows"]):
        assert a.keys() == b.keys() and all(same(a[k], b[k]) for k in a), (question, a, b)


def test_polars_is_refused_with_a_clear_error(storage):
    from app.semantic.model import ModelError

    with pytest.raises(ModelError, match="another engine"):
        F.World(storage).compile({"measures": ["Righe"]}, engine="polars")


# ── BigQuery: the text, there is no server ───────────────────────────────────
# What a dialect that is not BigQuery's alone has: none of it may be in the text sent to BigQuery.
NOT_BIGQUERY = ("isodow", "signbit", "isfinite", "epoch_us", "to_days", "to_months", "make_date", "printf", "strftime",
                "regexp_replace(", "len(", "list_", "struct_pack", "::")


def bigquery_text(formula: str) -> str:
    cols = {"i": rsql_col("i", sqltext.INT), "f": rsql_col("f", sqltext.FLOAT), "s": rsql_col("s", sqltext.TEXT),
            "d": rsql_col("d", sqltext.DATE), "ts": rsql_col("ts", sqltext.DATETIME), "b": rsql_col("b", sqltext.BOOL)}
    from app.reports import expressions as ex

    tr = sqltext.translator(cols, NOW)
    return sqlglot.transpile(tr(ex.parse(formula)).text, read="duckdb", write="bigquery")[0]


def rsql_col(name: str, kind: str):
    from app.reports import sql as rsql

    return rsql.Col(f'"{name}"', kind)


@pytest.mark.parametrize("formula", list(CASES))
def test_the_bigquery_text_of_every_function_parses_and_has_no_other_dialects_function(formula):
    text = bigquery_text(formula)
    sqlglot.parse_one(text, read="bigquery")  # raises when it is not BigQuery's SQL
    low = text.lower()
    for bad in NOT_BIGQUERY:
        assert bad not in low, f"{bad!r} in the BigQuery text of {formula}: {text}"


def test_the_bigquery_text_of_the_dates_and_the_rounding_is_the_expected_one():
    assert "DATE_DIFF(" in bigquery_text('[d] - DATE(2024, 1, 1)')  # a subtraction of dates is days, not an INTERVAL
    assert "DATE_ADD(" in bigquery_text('DATEADD("m", 1, [d])') or "INTERVAL" in bigquery_text('DATEADD("m", 1, [d])')
    assert "NUMERIC" in bigquery_text("ROUND([f], 2)")  # read at the scale of NUMERIC
    assert "SAFE_DIVIDE" in bigquery_text("[i] / 2") or "NULLIF" in bigquery_text("[i] / 2") or "CASE" in bigquery_text("[i] / 2")


def test_the_clickhouse_text_has_no_duckdb_only_function():
    for formula in CASES:
        cols = {"i": rsql_col("i", sqltext.INT), "f": rsql_col("f", sqltext.FLOAT), "s": rsql_col("s", sqltext.TEXT),
                "d": rsql_col("d", sqltext.DATE), "ts": rsql_col("ts", sqltext.DATETIME), "b": rsql_col("b", sqltext.BOOL)}
        from app.reports import expressions as ex

        text = sqltext.for_engine(sqltext.translator(cols, NOW)(ex.parse(formula)).text, "clickhouse").lower()
        for bad in ("make_date", "isodow", "signbit", "date_from_parts", "isfinite("):
            assert bad not in text, (formula, text)


# ── dates outside 1970-2149 (the range of ClickHouse's narrow Date, which wraps in silence) ──────
DATES = [D(1965, 1, 31), D(1969, 12, 31), D(2200, 1, 31), D(2024, 2, 29)]
STAMPS = [dt.datetime(1965, 3, 10, 8, 30), dt.datetime(1969, 12, 31, 23, 59, 59), dt.datetime(2200, 1, 1), dt.datetime(2024, 5, 1, 12)]
T_DATES = pl.DataFrame({"id": [1, 2, 3, 4], "d": DATES, "ts": STAMPS})


def monday(d: dt.date) -> dt.date:
    return d - dt.timedelta(days=d.weekday())


DATE_CASES = {
    "WEEKDAY([d])": [x.isoweekday() for x in DATES],
    "WEEKDAY([ts])": [x.isoweekday() for x in STAMPS],
    'DATEADD("d", 1, [d])': [x + dt.timedelta(days=1) for x in DATES],
    'DATEADD("d", -40000, [d])': [x - dt.timedelta(days=40000) for x in DATES],
    'DATEADD("w", 1, [d])': [x + dt.timedelta(days=7) for x in DATES],
    'DATEADD("m", 1, [d])': [D(1965, 2, 28), D(1970, 1, 31), D(2200, 2, 28), D(2024, 3, 29)],
    'DATEADD("y", 1, [d])': [D(1966, 1, 31), D(1970, 12, 31), D(2201, 1, 31), D(2025, 2, 28)],
    'DATEADD("m", 1, [ts])': [dt.datetime(1965, 4, 10, 8, 30), dt.datetime(1970, 1, 31, 23, 59, 59), dt.datetime(2200, 2, 1), dt.datetime(2024, 6, 1, 12)],
    'DATEDIFF("d", [d], DATE(2200, 1, 1))': [(D(2200, 1, 1) - x).days for x in DATES],
    "[d] - DATE(1900, 1, 1)": [(x - D(1900, 1, 1)).days for x in DATES],
    "DATE(1965, 3, 1)": [D(1965, 3, 1)] * 4,
    "DATE(2200, 2, 28)": [D(2200, 2, 28)] * 4,
    "DATE(1900, 1, 1)": [D(1900, 1, 1)] * 4,
    "DATE(2299, 12, 31)": [D(2299, 12, 31)] * 4,
    "DATE(1899, 12, DAY([d]))": [N] * 4,  # outside what every engine holds: NULL, on all of them
    "DATE(2300, 1, DAY([d]))": [N] * 4,
    "DATE(1900, 1, DAY([d])) - [d]": [(D(1900, 1, x.day) - x).days for x in DATES],
    "DATE(YEAR([ts]), MONTH([ts]), DAY([ts]))": [x.date() for x in STAMPS],
    "[d] > DATE(1970, 1, 1)": [x > D(1970, 1, 1) for x in DATES],
}


def level_values(storage, engine: str, attribute: str) -> list:
    m = single("1")
    m["attributes"] += [{"name": "D", "table": "t", "column": "d", "dates": True}, {"name": "TS", "table": "t", "column": "ts", "dates": True}]
    w = F.World(storage, engine=engine, model_json=m, t=T_DATES)
    return [r[attribute] for r in w.rows({"attributes": ["Id", attribute], "sort": [{"by": "Id"}]}, now=NOW.isoformat())]


@pytest.mark.parametrize("engine", ALL_ENGINES)
@pytest.mark.parametrize("formula", list(DATE_CASES))
def test_dates_before_1970_and_after_2149_are_right_on_every_engine(storage, engine, formula):
    w = F.World(storage, engine=engine, model_json=single(formula), t=T_DATES)
    got = [r["V"] for r in w.rows({"attributes": ["Id", "V"], "sort": [{"by": "Id"}]}, now=NOW.isoformat())]
    assert_same(got, DATE_CASES[formula], f"{formula} on {engine}")


@pytest.mark.parametrize("engine", ALL_ENGINES)
def test_the_date_levels_of_dates_before_1970_and_after_2149(storage, engine):
    assert level_values(storage, engine, "D.day") == DATES
    assert level_values(storage, engine, "D.week") == [monday(x) for x in DATES]
    assert level_values(storage, engine, "D.year") == [x.year for x in DATES]
    assert level_values(storage, engine, "TS.day") == [x.date() for x in STAMPS]
    assert level_values(storage, engine, "TS.week") == [monday(x.date()) for x in STAMPS]
    assert level_values(storage, engine, "TS.quarter") == [(x.month - 1) // 3 + 1 for x in STAMPS]


def test_the_text_for_clickhouse_casts_to_the_wide_date_types():
    text = sqltext.for_engine("CAST(d + INTERVAL (1) DAY AS DATE)", "clickhouse")
    assert "Date32" in text and "DATE)" not in text.replace("Date32)", "")
    text = sqltext.for_engine("CAST(x AS TIMESTAMP)", "chdb")
    assert "DateTime64(6)" in text
    assert sqltext.for_engine("DATE '2000-01-01'", "clickhouse").count("Date32") == 1
    for formula in ("DATE(2024, 1, 1)", "[d] - DATE(2024, 1, 1)", "WEEKDAY([d])", 'DATEADD("m", 1, [ts])'):
        cols = {"d": rsql_col("d", sqltext.DATE), "ts": rsql_col("ts", sqltext.DATETIME)}
        from app.reports import expressions as ex

        out = sqltext.for_engine(sqltext.translator(cols, NOW)(ex.parse(formula)).text, "clickhouse")
        assert "Date)" not in out and "DateTime)" not in out and "Nullable(DATE)" not in out, out


def test_the_bigquery_text_of_power_never_calls_pow_where_bigquery_would_raise():
    """BigQuery's POW raises on a negative base to a fraction, on 0 to a negative power and on overflow: it is not
    called for them, the guard is in the text, and every engine gives NULL there."""
    text = bigquery_text("POWER([f], [f])")
    sqlglot.parse_one(text, read="bigquery")
    low = text.lower()
    call_word = "power(" if "power(" in low else "pow("
    guard, call = low.index("case when"), low.index(call_word)
    assert guard < call and "floor(" in low and "ln(" in low and "709.78" in low, text
    assert f"else {call_word}" in low  # the call is the last branch, reached only by arguments that give a finite number
