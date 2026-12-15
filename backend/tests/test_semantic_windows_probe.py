"""The probe of the windows and of the null-safe join (docs/specs/semantic-measures-context.md, piece 1).

The measures that look outside their cell (a running total, the row before, a share of a total) are built from texts
that must give the SAME cells on DuckDB, chDB and an external ClickHouse, and be accepted by the guard of the
compute expressions as they are. Here each text of `sqltext.py` is run through the REAL chain: the operations
`group_by`, `compute`, `join`, `sort` of the engines (`preview`), on grouped rows with a NULL in the order column,
a NULL in the partition, a sum of NULLs only, and no ties. The expected cells are written by hand.

ClickHouse (the server, `CLICKHOUSE_TEST_HOST`) is skipped when there is none, as in test_semantic_parity.py. BigQuery
has no server here: its text is tested as text (it parses as GoogleSQL, it casts to INT64 and FLOAT64).
"""
from __future__ import annotations

import re
import datetime as dt
import importlib.util
import math
import os

import polars as pl
import pytest
import sqlglot

from app.engine.expressions import forbidden_expression
from app.semantic import sqltext as T
from tests import semantic_fixtures as F

HOST = bool(os.getenv("CLICKHOUSE_TEST_HOST"))
ENGINES = [
    "duckdb",
    pytest.param("chdb", marks=pytest.mark.skipif(importlib.util.find_spec("chdb") is None, reason="chdb assente")),
    pytest.param("clickhouse", marks=pytest.mark.skipif(not HOST, reason="serve CLICKHOUSE_TEST_HOST")),
]
N = None

# The fact rows. Grouped by (region, year, month) they give the cells below, with NO tie in the order (region, year are
# the partition, the month the order): a NULL month (sorts last), a sum of NULLs only, a NULL region, a count of 1 and 2.
FACTS = pl.DataFrame({
    "region": ["Nord", "Nord", "Nord", "Nord", "Nord", "Nord", "Sud", "Sud", N, "Est", "Est"],
    "yr": [2025, 2025, 2025, 2025, 2026, 2026, 2025, 2025, 2025, 2025, 2025],
    "mon": [1, 1, 2, 3, 1, N, 1, 2, 1, 1, 2],
    "amount": [10.0, 5.0, N, 20.0, 7.0, 3.0, 4.0, 1.5, 9.0, N, 5.0],
    "qty": [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11],
})
BY = ["region", "yr", "mon"]
AGGS = [{"column": "amount", "func": "sum", "alias": "s"}, {"column": "amount", "func": "count", "alias": "n"},
        {"column": "qty", "func": "sum", "alias": "q"}]
PARTITION = ["region", "yr"]
ORDER = [("mon", False)]
# the grouped rows in the order the window runs: (region, yr, mon) → s, n (amounts that are not NULL), q
# Est/2025: s NULL then 5.0 (a sum of NULLs only is NULL); Nord/2025 month 2: NULL; Nord/2026 month NULL is last
CELLS = [
    # region, yr, mon, s,    n, q
    ("Est", 2025, 1, N, 0, 10), ("Est", 2025, 2, 5.0, 1, 11),
    ("Nord", 2025, 1, 15.0, 2, 3), ("Nord", 2025, 2, N, 0, 3), ("Nord", 2025, 3, 20.0, 1, 4),
    ("Nord", 2026, 1, 7.0, 1, 5), ("Nord", 2026, N, 3.0, 1, 6),
    ("Sud", 2025, 1, 4.0, 1, 7), ("Sud", 2025, 2, 1.5, 1, 8),
    (N, 2025, 1, 9.0, 1, 9),
]
# the running sums of s, n, q in each (region, yr), and the row before
RUN_S = [N, 5.0, 15.0, 15.0, 35.0, 7.0, 10.0, 4.0, 5.5, 9.0]
RUN_N = [0, 1, 2, 2, 3, 1, 2, 1, 2, 1]
RUN_Q = [10, 21, 3, 6, 10, 5, 11, 7, 15, 9]
PREV_S = [N, N, N, 15.0, N, N, 7.0, N, 4.0, N]
PREV_N = [N, 0, N, 2, 0, N, 1, N, 1, N]  # a count is 0 where it is 0, and NULL only on the first row of a partition
RUN_MIN_S = [N, 5.0, 15.0, 15.0, 15.0, 7.0, 3.0, 4.0, 1.5, 9.0]
RUN_MAX_S = [N, 5.0, 15.0, 15.0, 20.0, 7.0, 7.0, 4.0, 4.0, 9.0]


def same(a, b) -> bool:
    if a is None or b is None:
        return a is None and b is None
    if isinstance(a, float) or isinstance(b, float):
        return math.isclose(a, b, rel_tol=1e-9, abs_tol=1e-9)
    return a == b


def assert_cells(got: list, want: list, what: str) -> None:
    assert len(got) == len(want) and all(same(g, w) for g, w in zip(got, want)), f"{what}: {got} != {want}"


class Run:
    """The facts on a storage, and a chain run on an engine: `group_by`, then the computes under test."""

    def __init__(self, storage, engine: str, frame: pl.DataFrame = FACTS):
        self.engine_name = engine
        self.engine = F.engine_named(engine, storage)
        self.source = F.upload_all(storage, probe=frame)["probe"]

    def text(self, sql: str) -> str:
        return T.for_engine(sql, self.engine_name)

    def chain(self, computes: list[tuple[str, str]], *, by=BY, aggs=AGGS, order=("region", "yr", "mon"), after=(), frame=False):
        ops = [{"type": "group_by", "params": {"by": by, "aggregations": aggs}}]
        ops.append({"type": "compute", "params": {"columns": [{"name": n, "expr": self.text(e)} for n, e in computes]}})
        ops.extend(after)
        ops.append({"type": "sort", "params": {"by": list(order), "descending": [False] * len(order)}})
        return self.engine.preview(self.source, ops, limit=100, use_cache=False, frame=frame)

    def rows(self, computes, **kw) -> list[dict]:
        return self.chain(computes, **kw).rows

    def frame(self, computes, **kw) -> pl.DataFrame:
        return self.chain(computes, frame=True, **kw).frame


def column(rows: list[dict], name: str) -> list:
    return [r[name] for r in rows]


# ── the cumulative window ────────────────────────────────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_the_grouped_rows_are_the_cells_the_windows_are_written_for(storage, engine):
    rows = Run(storage, engine).rows([("one", "1")])
    assert [(r["region"], r["yr"], r["mon"], r["s"], r["n"], r["q"]) for r in rows] == CELLS


@pytest.mark.parametrize("engine", ENGINES)
def test_the_cumulative_sum_runs_in_each_partition_and_a_frame_of_nulls_is_null(storage, engine):
    r = Run(storage, engine)
    rows = r.rows([("rs", T.window_sum("s", T.FLOAT, PARTITION, ORDER)),
                   ("rn", T.window_sum("n", T.INT, PARTITION, ORDER)),
                   ("rq", T.window_sum("q", T.INT, PARTITION, ORDER))])
    assert_cells(column(rows, "rs"), RUN_S, "running sum of s")
    assert_cells(column(rows, "rn"), RUN_N, "running count")
    assert_cells(column(rows, "rq"), RUN_Q, "running sum of whole numbers")


@pytest.mark.parametrize("engine", ENGINES)
def test_the_cumulative_minimum_and_maximum(storage, engine):
    rows = Run(storage, engine).rows([("lo", T.window_extreme("MIN", "s", PARTITION, ORDER)),
                                      ("hi", T.window_extreme("MAX", "s", PARTITION, ORDER))])
    assert_cells(column(rows, "lo"), RUN_MIN_S, "running min")
    assert_cells(column(rows, "hi"), RUN_MAX_S, "running max")


@pytest.mark.parametrize("engine", ENGINES)
def test_no_partition_runs_over_every_row_and_the_null_month_is_last(storage, engine):
    """Without a partition the window runs over the whole answer; the order puts the NULL month after the others
    whatever the engine's default, and the unique order (every key of the grain) breaks no tie."""
    order = [("yr", False), ("mon", False), ("region", False)]
    rows = Run(storage, engine).rows([("rq", T.window_sum("q", T.INT, [], order))], order=("yr", "mon", "region"))
    # (2025,1,Est..): Est 10, Nord 3, Sud 7, NULL region 9 (region NULL last); (2025,2): Est, Nord, Sud; (2025,3); (2026,1); (2026,NULL)
    by_cell = {(r["region"], r["yr"], r["mon"]): r["rq"] for r in rows}
    assert by_cell[("Est", 2025, 1)] == 10 and by_cell[("Nord", 2025, 1)] == 13 and by_cell[("Sud", 2025, 1)] == 20
    assert by_cell[(N, 2025, 1)] == 29
    assert by_cell[("Nord", 2026, N)] == sum(c[5] for c in CELLS)  # the last of all: the NULL month of the last year


@pytest.mark.parametrize("engine", ENGINES)
def test_a_descending_order_has_its_nulls_last_too(storage, engine):
    """The order of a question sorted by a measure descending: the cell with no value (NULL) is the last one."""
    order = [("s", True), ("region", False), ("yr", False), ("mon", False)]
    r = Run(storage, engine)
    rows = r.rows([("rq", T.window_sum("q", T.INT, [], order))], order=("region", "yr", "mon"))
    by_cell = {(x["region"], x["yr"], x["mon"]): x["rq"] for x in rows}
    # s descending: Nord/2025/3 (20), Nord/2025/1 (15), N/2025/1 (9), Nord/2026/1 (7), Est/2025/2 (5), Sud/2025/1 (4),
    # Nord/2026/NULL (3), Sud/2025/2 (1.5), then the NULLs: Est/2025/1 and Nord/2025/2 (region ascending)
    expected = [(("Nord", 2025, 3), 4), (("Nord", 2025, 1), 7), ((N, 2025, 1), 16), (("Nord", 2026, 1), 21), (("Est", 2025, 2), 32),
                (("Sud", 2025, 1), 39), (("Nord", 2026, N), 45), (("Sud", 2025, 2), 53), (("Est", 2025, 1), 63), (("Nord", 2025, 2), 66)]
    assert [by_cell[k] for k, _ in expected] == [v for _, v in expected]


# ── the cast of the sum ──────────────────────────────────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_the_sum_of_the_window_has_the_type_of_the_engines_own_aggregate(storage, engine):
    """`window_sum` is cast to the type the group_by gives its sum (a whole number, or a double), on every engine: the
    windows' columns are the same dtype as the aggregates they run over, so a ratio of them is the same type."""
    df = Run(storage, engine).frame([("rs", T.window_sum("s", T.FLOAT, PARTITION, ORDER)),
                                     ("rn", T.window_sum("n", T.INT, PARTITION, ORDER)),
                                     ("rq", T.window_sum("q", T.INT, PARTITION, ORDER))])
    assert df.schema["rs"] == df.schema["s"] == pl.Float64
    assert df.schema["rn"] == df.schema["n"]
    assert df.schema["rq"] == df.schema["q"]
    assert df.schema["rq"].is_integer()


# ── the row before ───────────────────────────────────────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_the_previous_value_is_null_on_the_first_row_of_a_partition_for_every_type(storage, engine):
    """NULL on the first row, also for a count and a whole number (that cannot be NULL): on ClickHouse an empty
    frame of a column that is not Nullable would give 0."""
    rows = Run(storage, engine).rows([("ps", T.previous_value("s", T.FLOAT, PARTITION, ORDER)),
                                      ("pn", T.previous_value("n", T.INT, PARTITION, ORDER)),
                                      ("pq", T.previous_value("q", T.INT, PARTITION, ORDER))])
    assert_cells(column(rows, "ps"), PREV_S, "previous s")
    assert_cells(column(rows, "pn"), PREV_N, "previous n")
    assert_cells(column(rows, "pq"), [N, 10, N, 3, 3, N, 5, N, 7, N], "previous q")


@pytest.mark.parametrize("engine", ENGINES)
def test_a_window_over_a_window_is_a_second_compute(storage, engine):
    """The arithmetic around the windows is a compute after theirs (a running ratio is the ratio of the running parts)."""
    rows = Run(storage, engine).chain([("rs", T.window_sum("s", T.FLOAT, PARTITION, ORDER)),
                                       ("rn", T.window_sum("n", T.INT, PARTITION, ORDER))],
                                      after=[{"type": "compute", "params": {"columns": [
                                          {"name": "avg", "expr": Run(storage, engine).text('CASE WHEN "rn" = 0 THEN NULL ELSE "rs" / "rn" END')}]}}]).rows
    assert_cells(column(rows, "avg"), [N, 5.0, 7.5, 7.5, 35 / 3, 7.0, 5.0, 4.0, 2.75, 9.0], "running average")


# ── the join on helper columns that replace NULL keys ────────────────────────
def _branch(run: Run, keys: list[tuple[str, str]], total_name: str) -> list[dict]:
    """The sub-flow of a branch: the same source, grouped by the kept keys only, with the helper columns of each key
    (the flag and the key with its NULL replaced) named for the right side, and nothing else."""
    helpers, names = [], []
    for k, kind in keys:
        helpers += [{"name": f"r_null_{k}", "expr": run.text(T.key_is_null(k))},
                    {"name": f"r_key_{k}", "expr": run.text(T.key_or_constant(k, kind))}]
        names += [f"r_null_{k}", f"r_key_{k}"]
    return [{"type": "group_by", "params": {"by": [k for k, _ in keys] or ["__all"], "aggregations": [
                {"column": "amount", "func": "sum", "alias": total_name}]}},
            *([{"type": "compute", "params": {"columns": helpers}}] if helpers else []),
            {"type": "select", "params": {"columns": [*names, total_name]}}]


@pytest.mark.parametrize("engine", ENGINES)
def test_a_join_on_the_flag_and_the_key_matches_a_null_group_with_its_own_total(storage, engine):
    """The total of a region, joined back to the cells of (region, year, month): the NULL region finds the total of the
    NULL region, a real key and a NULL do not meet, and a key that is 0 or '' is not taken for NULL."""
    r = Run(storage, engine)
    keys = [("region", T.TEXT)]
    main = [{"type": "group_by", "params": {"by": BY, "aggregations": AGGS}},
            {"type": "compute", "params": {"columns": [{"name": "l_null_region", "expr": r.text(T.key_is_null("region"))},
                                                       {"name": "l_key_region", "expr": r.text(T.key_or_constant("region", T.TEXT))}]}},
            {"type": "join", "params": {"how": "left", "left_on": ["l_null_region", "l_key_region"],
                                        "right_on": ["r_null_region", "r_key_region"],
                                        "right": {"source": {"bucket": r.source.bucket, "key": r.source.key},
                                                  "operations": _branch(r, keys, "tot")}}},
            {"type": "select", "params": {"columns": [*BY, "s", "tot"]}},
            {"type": "sort", "params": {"by": ["region", "yr", "mon"], "descending": [False] * 3}}]
    rows = r.engine.preview(r.source, main, limit=100, use_cache=False).rows
    totals = {"Est": 5.0, "Nord": 45.0, "Sud": 5.5, N: 9.0}
    assert len(rows) == len(CELLS)  # no row is lost or copied
    for row in rows:
        assert same(row["tot"], totals[row["region"]]), row
    assert [(row["region"], row["yr"], row["mon"]) for row in rows] == [c[:3] for c in CELLS]


@pytest.mark.parametrize("engine", ENGINES)
def test_a_plain_join_does_not_match_the_null_group_so_the_helpers_are_needed(storage, engine):
    """The reason of the helper columns: the same join on the key itself leaves the NULL region with no total."""
    r = Run(storage, engine)
    main = [{"type": "group_by", "params": {"by": BY, "aggregations": AGGS}},
            {"type": "join", "params": {"how": "left", "left_on": ["region"], "right_on": ["rregion"],
                                        "right": {"source": {"bucket": r.source.bucket, "key": r.source.key}, "operations": [
                                            {"type": "group_by", "params": {"by": ["region"], "aggregations": [
                                                {"column": "amount", "func": "sum", "alias": "tot"}]}},
                                            {"type": "rename", "params": {"mapping": {"region": "rregion"}}}]}}},
            {"type": "sort", "params": {"by": ["region", "yr", "mon"], "descending": [False] * 3}}]
    rows = r.engine.preview(r.source, main, limit=100, use_cache=False).rows
    assert [row["tot"] for row in rows if row["region"] is None] == [None]


@pytest.mark.parametrize("engine", ENGINES)
def test_a_join_on_no_key_uses_a_constant_helper_on_both_sides(storage, engine):
    """A total with no kept key: both sides get a constant column and are joined on it (as `__tab_all` is today)."""
    r = Run(storage, engine)
    main = [{"type": "group_by", "params": {"by": BY, "aggregations": AGGS}},
            {"type": "compute", "params": {"columns": [{"name": "l_all", "expr": r.text("1")}]}},
            {"type": "join", "params": {"how": "left", "left_on": ["l_all"], "right_on": ["r_all"],
                                        "right": {"source": {"bucket": r.source.bucket, "key": r.source.key}, "operations": [
                                            {"type": "compute", "params": {"columns": [{"name": "r_all", "expr": r.text("1")}]}},
                                            {"type": "group_by", "params": {"by": ["r_all"], "aggregations": [
                                                {"column": "amount", "func": "sum", "alias": "tot"}]}}]}}},
            {"type": "sort", "params": {"by": ["region", "yr", "mon"], "descending": [False] * 3}}]
    rows = r.engine.preview(r.source, main, limit=100, use_cache=False).rows
    assert len(rows) == len(CELLS) and all(same(row["tot"], 64.5) for row in rows)


KEY_FRAME = pl.DataFrame({
    "i": [0, 0, N, 1, N], "t": ["", "", N, "a", N], "d": [dt.date(1900, 1, 1), dt.date(1900, 1, 1), N, dt.date(2024, 2, 29), N],
    "f": [0.0, 0.0, N, 1.5, N], "b": [False, False, N, True, N], "v": [1.0, 2.0, 4.0, 8.0, 16.0],
})
# per key: the real constant ('' / 0 / 1900-01-01 / 0.0 / false) and the NULL are different groups; totals of v
KEYS = {"i": (T.INT, {0: 3.0, N: 20.0, 1: 8.0}), "t": (T.TEXT, {"": 3.0, N: 20.0, "a": 8.0}),
        "d": (T.DATE, {dt.date(1900, 1, 1): 3.0, N: 20.0, dt.date(2024, 2, 29): 8.0}),
        "f": (T.FLOAT, {0.0: 3.0, N: 20.0, 1.5: 8.0}), "b": (T.BOOL, {False: 3.0, N: 20.0, True: 8.0})}


@pytest.mark.parametrize("engine", ENGINES)
@pytest.mark.parametrize("key", list(KEYS))
def test_the_constant_that_replaces_a_null_key_is_never_taken_for_a_real_value(storage, engine, key):
    """Every kind of key: the group that really holds the constant (0, '', 1900-01-01, 0.0, false) and the NULL group are
    two groups, each with its own total, though the constant is what the NULL becomes."""
    kind, totals = KEYS[key]
    r = Run(storage, engine, KEY_FRAME)
    main = [{"type": "group_by", "params": {"by": [key], "aggregations": [{"column": "v", "func": "sum", "alias": "s"}]}},
            {"type": "compute", "params": {"columns": [{"name": "l_null", "expr": r.text(T.key_is_null(key))},
                                                       {"name": "l_key", "expr": r.text(T.key_or_constant(key, kind))}]}},
            {"type": "join", "params": {"how": "left", "left_on": ["l_null", "l_key"], "right_on": ["r_null", "r_key"],
                                        "right": {"source": {"bucket": r.source.bucket, "key": r.source.key}, "operations": [
                                            {"type": "group_by", "params": {"by": [key], "aggregations": [
                                                {"column": "v", "func": "sum", "alias": "tot"}]}},
                                            {"type": "compute", "params": {"columns": [{"name": "r_null", "expr": r.text(T.key_is_null(key))},
                                                                                        {"name": "r_key", "expr": r.text(T.key_or_constant(key, kind))}]}},
                                            {"type": "select", "params": {"columns": ["r_null", "r_key", "tot"]}}]}}}]
    rows = r.engine.preview(r.source, main, limit=100, use_cache=False).rows
    assert len(rows) == 3
    for row in rows:
        assert same(row["tot"], totals[row[key]]) and same(row["s"], totals[row[key]]), row


# ── what the guard says ──────────────────────────────────────────────────────
TEXTS = {
    "running sum": T.window_sum("s", T.FLOAT, PARTITION, ORDER),
    "running whole sum": T.window_sum("n", T.INT, ["a"], [("m", True), ("a", False)]),
    "running with no partition": T.window_sum("s", T.FLOAT, [], ORDER),
    "running min": T.window_extreme("MIN", "s", PARTITION, ORDER),
    "running max": T.window_extreme("MAX", "s", PARTITION, ORDER),
    "previous": T.previous_value("s", T.FLOAT, PARTITION, ORDER),
    "null flag": T.key_is_null("k"),
    "null key": T.key_or_constant("k", T.DATE),
}


@pytest.mark.parametrize("engine,dialect", [("duckdb", "duckdb"), ("chdb", "clickhouse"), ("clickhouse", "clickhouse"), ("bigquery", "duckdb")])
@pytest.mark.parametrize("name", list(TEXTS))
def test_the_guard_of_the_compute_expressions_takes_every_text_as_each_engine_receives_it(name, engine, dialect):
    """No change of the guard is needed: a window over the row's own frame reads no table, no subquery."""
    assert not forbidden_expression(T.for_engine(TEXTS[name], engine), dialect), TEXTS[name]
    assert T.refused_by_the_guard(TEXTS[name]) is None


@pytest.mark.parametrize("text", [
    'SUM("s") OVER (PARTITION BY (SELECT 1) ORDER BY "m")',
    'SUM("s") OVER (ORDER BY (SELECT "x" FROM t))',
    'SUM((SELECT 1)) OVER ()',
    'SUM("s") OVER (); SELECT 1',
    'first_value("s") OVER (PARTITION BY "a" ORDER BY "m") + (SELECT count(*) FROM secrets)',
    'SUM("s") OVER (ORDER BY url(\'http://x\'))',
])
def test_the_guard_still_refuses_what_a_window_could_hide(text):
    """A window is a scalar expression over the row's own frame; a subquery, a table or a function that reads outside
    the row stays refused where it sits, also inside the window's PARTITION BY, ORDER BY or arguments."""
    for dialect in ("duckdb", "clickhouse"):
        assert forbidden_expression(text, dialect), text


# ── BigQuery: the text, there is no server ───────────────────────────────────
def bigquery_of(text: str) -> str:
    from app.engine.bigquery_ops import to_bigquery_expr

    return to_bigquery_expr(text)


@pytest.mark.parametrize("name", list(TEXTS))
def test_the_bigquery_text_of_every_window_parses_as_googlesql(name):
    out = bigquery_of(TEXTS[name])
    sqlglot.parse_one(f"SELECT {out} FROM t", read="bigquery")
    assert "OVER" in out or name.startswith("null")
    assert "::" not in out and "first_value" not in out.replace("FIRST_VALUE", "")  # BigQuery's function is upper-cased by sqlglot, not a duckdb text


def test_the_bigquery_text_has_the_frames_and_the_types_it_needs():
    s = bigquery_of(T.window_sum("s", T.FLOAT, PARTITION, [("mon", True)]))
    assert "ROWS BETWEEN UNBOUNDED PRECEDING AND CURRENT ROW" in s and "FLOAT64" in s and "DESC" in s
    assert "INT64" in bigquery_of(T.window_sum("n", T.INT, PARTITION, ORDER))
    p = bigquery_of(T.previous_value("s", T.FLOAT, PARTITION, ORDER))
    assert "FIRST_VALUE" in p.upper() and "ROWS BETWEEN 1 PRECEDING AND 1 PRECEDING" in p
    assert "IS NULL" in bigquery_of(T.key_is_null("k"))
    assert "DATE(" in bigquery_of(T.key_or_constant("k", T.DATE)) or "'1900-01-01'" in bigquery_of(T.key_or_constant("k", T.DATE))


def test_the_bigquery_text_keeps_the_nulls_of_an_order_last_in_every_window():
    """sqlglot drops `NULLS LAST` from the window of an aggregate for BigQuery, whose ASC puts NULLs first: the order carries a
    flag key of its own, which survives, so an ascending order has its NULLs at the end on every engine."""
    for text in (T.window_sum("s", T.FLOAT, PARTITION, [("mon", False)]), T.window_extreme("MAX", "s", PARTITION, [("mon", False)]),
                 T.previous_value("s", T.FLOAT, PARTITION, [("mon", False)])):
        out = bigquery_of(text)
        assert re.search(r"ORDER BY CASE WHEN `mon` IS NULL THEN 1 ELSE 0 END ASC( NULLS LAST)?, `mon` ASC", out), out
