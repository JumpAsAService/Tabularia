"""Bug hunt 2026-12-11, the engines' side: placeholders that cannot make a source, a SQL node
with a ceiling, ClickHouse's SETTINGS/FORMAT, formulas in an export, an exact median."""
from __future__ import annotations

import polars as pl
import pytest

from app.engine import duckdb_ops as engine_context
from app.engine.base import DataSource
from app.engine.cache import StepCache
from app.engine.duckdb_engine import DuckDBEngine
from app.engine.exceptions import EngineError
from app.engine.operations import _substitute
from app.engine.polars_engine import neutralize_formulas
from tests.conftest import BUCKET, upload_df
from tests.fakes import FakeRedis


def _duck(storage):
    return DuckDBEngine(storage=storage, cache=StepCache(storage, redis_client=FakeRedis()))


@pytest.fixture
def sales_src(storage):
    return upload_df(storage, pl.DataFrame({"k": [1, 2, 3], "v": [10, 20, 30]}), "datasets/hunt_sales.parquet")


# ── 1) a placeholder never makes or moves a source ────────────────────────────
from app.engine.operations import _reject_dynamic_source_keys, _substitute_checked  # noqa: E402

REF = {"bucket": "b", "key": "datasets/1/a.parquet"}


@pytest.mark.parametrize("body, item", [
    # the source itself comes from a placeholder
    ([{"type": "join", "params": {"right": "{{ref}}"}}], {"ref": "x"}),
    ([{"type": "join", "params": {"right": {"source": {"bucket": "b", "key": "{{k}}"}}}}], {"k": "datasets/2/x.parquet"}),
    ([{"type": "sql", "params": {"tables": {"ds_1": "{{ref}}"}}}], {"ref": "x"}),
    # the keys of the dicts make the source
    ([{"type": "join", "params": {"{{f}}": {"{{b}}": "{{bv}}", "{{k}}": "{{kv}}"}}}],
     {"f": "right", "b": "bucket", "k": "key", "bv": "other", "kv": "datasets/9/x.parquet"}),
    ([{"type": "join", "params": {"right": {"{{b}}": "other", "key": "datasets/9/x.parquet"}}}], {"b": "bucket"}),
    # the value is broken up and put together again
    ([{"type": "join", "params": {"right": {"source": {"bucket": "b", "key": "{{a}}{{c}}"}}}}], {"a": "datasets/", "c": "9/x.parquet"}),
    ([{"type": "join", "params": {"right": {"{{a}}{{c}}": REF}}}], {"a": "sou", "c": "rce"}),
])
def test_a_placeholder_cannot_make_or_move_a_source(body, item):
    with pytest.raises(EngineError):
        _substitute_checked(body, item)


def test_the_refusal_names_the_source_paths():
    with pytest.raises(EngineError, match="source paths"):
        _substitute_checked([{"type": "join", "params": {"right": "{{ref}}"}}], {"ref": "x"})


def test_a_placeholder_inside_the_operations_of_a_source_is_fine():
    body = [{"type": "join", "params": {"right": {"source": dict(REF), "operations": [
        {"type": "filter", "params": {"column": "p", "op": "eq", "value": "{{paese}}"}}]}}}]
    out = _substitute_checked(body, {"paese": "IT"})
    assert out[0]["params"]["right"]["operations"][0]["params"]["value"] == "IT"
    assert out[0]["params"]["right"]["source"] == REF
    driver = [{"type": "foreach", "params": {"driver": {"source": dict(REF), "operations": [
        {"type": "filter", "params": {"column": "p", "value": "{{paese}}"}}]}, "body": []}}]
    assert _substitute_checked(driver, {"paese": "IT"})[0]["params"]["driver"]["operations"][0]["params"]["value"] == "IT"


def test_a_placeholder_key_that_is_a_column_still_works():
    assert _substitute_checked([{"type": "rename", "params": {"mapping": {"{{c}}": "v"}}}], {"c": "col"}) == \
        [{"type": "rename", "params": {"mapping": {"col": "v"}}}]


@pytest.mark.parametrize("column", ["key", "bucket", "source", "right", "tables", "driver", "operations"])
def test_a_column_named_as_a_source_field_is_only_a_column(column):
    # outside a source reference these are names of columns: renamed, filled, cast as any other
    body = [{"type": "rename", "params": {"mapping": {"{{c}}": "{{c}}_x"}}},
            {"type": "fill_null", "params": {"columns": {"key": "{{d}}"}}},
            {"type": "cast", "params": {"columns": {"bucket": "{{t}}"}}}]
    out = _substitute_checked(body, {"c": column, "d": 0, "t": "Int64"})
    assert out[0]["params"]["mapping"] == {column: f"{column}_x"}
    _reject_dynamic_source_keys(body)  # nothing to refuse: no reference is addressed


def test_a_table_named_operations_is_compared_as_any_table():
    # the nested chain of a reference is not its address, but a TABLE named «operations» is one
    with pytest.raises(EngineError, match="source paths"):
        _substitute_checked([{"type": "sql", "params": {"tables": {"operations": {"{{k}}": "datasets/9/x.parquet"}}}}], {"k": "key"})
    with pytest.raises(EngineError, match="source paths"):
        _substitute_checked([{"type": "sql", "params": {"tables": {"{{t}}": dict(REF)}}}], {"t": "ds_2"})


def test_a_struct_cell_cannot_stand_in_for_a_text():
    with pytest.raises(EngineError):
        _substitute({"right": "{{ref}}"}, {"ref": {"bucket": "other", "key": "datasets/9/x.parquet"}})
    assert _substitute({"n": "{{n}}", "t": "a_{{n}}"}, {"n": 3}) == {"n": 3, "t": "a_3"}


def test_foreach_with_a_filtered_right_branch_runs(engine, storage, sales_src):
    ops = [{"type": "foreach", "params": {
        "items": [{"lim": 20}, {"lim": 30}],
        "body": [{"type": "join", "params": {"right": {"source": {"bucket": sales_src.bucket, "key": sales_src.key}, "operations": [
            {"type": "filter", "params": {"column": "v", "operator": "ge", "value": "{{lim}}"}}]}, "on": "k", "how": "inner"}}],
    }}]
    rows = engine.preview(sales_src, ops, limit=20).rows
    assert len(rows) == 2 + 1


def test_foreach_with_a_struct_driver_cannot_join_any_object(engine, storage, sales_src):
    driver = upload_df(
        storage, pl.DataFrame({"ref": [{"bucket": BUCKET, "key": sales_src.key}]}), "datasets/hunt_driver.parquet")
    ops = [{"type": "foreach", "params": {
        "driver": {"bucket": driver.bucket, "key": driver.key},
        "body": [{"type": "join", "params": {"right": "{{ref}}", "on": "k", "how": "inner"}}],
    }}]
    with pytest.raises(EngineError):
        engine.preview(sales_src, ops, limit=10)


def test_foreach_with_a_struct_driver_cannot_name_the_tables_of_a_sql_node(storage, sales_src):
    driver = upload_df(
        storage, pl.DataFrame({"ref": [{"bucket": BUCKET, "key": sales_src.key}]}), "datasets/hunt_driver2.parquet")
    ops = [{"type": "foreach", "params": {
        "driver": {"bucket": driver.bucket, "key": driver.key},
        "body": [{"type": "sql", "params": {"query": "SELECT * FROM self", "tables": {"ds_1": "{{ref}}"}}}],
    }}]
    with pytest.raises(EngineError):
        _duck(storage).preview(sales_src, ops, limit=10)


# ── 2) the sql node's intermediate result has a ceiling ───────────────────────
def test_a_sql_result_over_the_ceiling_is_refused_not_written(storage, sales_src, monkeypatch):
    monkeypatch.setattr(engine_context, "MAX_CROSS_JOIN_ROWS", 50)
    ops = [
        {"type": "sql", "params": {"query": "SELECT * FROM range(1000) AS t(i), self"}},
        {"type": "sort", "params": {"by": "k"}},
    ]
    with pytest.raises(EngineError, match="more than 50 rows"):
        _duck(storage).preview(sales_src, ops, limit=10)


def test_a_run_has_no_ceiling_in_rows(storage, sales_src, monkeypatch):
    monkeypatch.setattr(engine_context, "MAX_CROSS_JOIN_ROWS", 50)
    ops = [{"type": "sql", "params": {"query": "SELECT * FROM range(1000) AS t(i), self"}}]
    dest = DataSource(bucket=BUCKET, key="datasets/hunt_run_out.parquet")
    assert _duck(storage).run(sales_src, ops, dest).rows_written == 3000


def test_a_sql_result_under_the_ceiling_is_unchanged(storage, sales_src, monkeypatch):
    monkeypatch.setattr(engine_context, "MAX_CROSS_JOIN_ROWS", 50)
    ops = [
        {"type": "sql", "params": {"query": "SELECT k, v * 2 AS w FROM self"}},
        {"type": "sort", "params": {"by": "k"}},
    ]
    assert [r["w"] for r in _duck(storage).preview(sales_src, ops, limit=10).rows] == [20, 40, 60]


# ── 3) ClickHouse: FORMAT / INTO OUTFILE are refused; SETTINGS is allowed again (as in 1.5.3) ──
@pytest.mark.parametrize("query", [
    "SELECT a FROM self FORMAT CSV",
    "SELECT a FROM self INTO OUTFILE '/tmp/x'",
])
def test_format_and_outfile_are_refused_by_the_clickhouse_sql_node(query):
    from app.engine import chdb_ops

    class Ctx:
        def build_right(self, ref):  # pragma: no cover
            raise AssertionError

    with pytest.raises(EngineError):
        chdb_ops.op_sql("SELECT a FROM t", {"query": query}, Ctx())


@pytest.mark.parametrize("query, dialect", [
    ("SELECT formatDateTime(d, '%Y-%m') AS m FROM self", "clickhouse"),
    ("SELECT parseDateTime(d, '%Y') AS m FROM self", "clickhouse"),
    ("SELECT strftime(d, '%Y') AS m FROM self", "duckdb"),
    ("SELECT strptime(d, '%Y') AS m FROM self", "duckdb"),
    ("SELECT FORMAT_DATE('%Y', d) AS m FROM self", "bigquery"),
    ("SELECT PARSE_DATE('%Y', d) AS m FROM self", "bigquery"),
])
def test_a_date_format_argument_is_not_a_format_clause(query, dialect):
    from app.engine.sql_guard import ensure_reads_only_input

    ensure_reads_only_input(query, dialect)


def test_a_format_clause_is_refused():
    from app.engine.sql_guard import ensure_reads_only_input

    with pytest.raises(EngineError, match="FORMAT"):
        ensure_reads_only_input("SELECT a FROM self FORMAT JSON", "clickhouse")


@pytest.mark.parametrize("query", [
    "SELECT a FROM self SETTINGS max_memory_usage=0, max_execution_time=0",
    "SELECT * FROM (SELECT a FROM self SETTINGS max_execution_time=0) AS q",
    "SELECT l.a FROM self AS l LEFT JOIN self AS r ON l.a = r.a SETTINGS join_use_nulls = 1",
])
def test_a_settings_clause_passes_the_guard_as_in_1_5_3(query):
    from app.engine.sql_guard import ensure_reads_only_input

    ensure_reads_only_input(query, "clickhouse")


@pytest.mark.parametrize("name", ["format_schema", "FORMAT_TEMPLATE_ROW", "format_template_resultset", "allow_introspection_functions"])
@pytest.mark.parametrize("shape", ["SELECT a FROM self SETTINGS join_use_nulls = 1, {n} = '/etc/passwd'",
                                   "SELECT * FROM (SELECT a FROM self SETTINGS {n} = 1) AS q",
                                   "SELECT a FROM self UNION ALL SELECT a FROM self SETTINGS {n} = 1"])
def test_the_settings_that_name_a_file_of_the_server_stay_refused(name, shape):
    from app.engine.sql_guard import ensure_reads_only_input

    with pytest.raises(EngineError, match=f"`{name.lower()}`"):
        ensure_reads_only_input(shape.format(n=name), "clickhouse")


def test_a_hand_written_dataset_sql_with_settings_runs_on_chdb():
    """A dataset SQL `... LEFT JOIN ... SETTINGS join_use_nulls = 1` worked in 1.5.3: the
    sql node (the path chDB and external ClickHouse share) builds it and chDB runs it."""
    import chdb
    from app.engine import chdb_ops

    class Ctx:
        def build_right(self, ref):  # pragma: no cover
            raise AssertionError

    q = "SELECT l.a AS a, r.b AS b FROM self AS l LEFT JOIN (SELECT 2 AS a, 5 AS b) AS r ON l.a = r.a SETTINGS join_use_nulls = 1"
    sql = chdb_ops.op_sql("SELECT 1 AS a UNION ALL SELECT 2 AS a", {"query": q}, Ctx())
    out = chdb.query(f"SELECT a, b FROM ({sql}) ORDER BY a", "JSONCompact")
    import json
    assert json.loads(str(out))["data"] == [[1, None], [2, 5]]


def test_a_column_named_format_or_settings_still_passes():
    from app.engine.sql_guard import ensure_reads_only_input

    ensure_reads_only_input("SELECT format, settings FROM self", "clickhouse")


# ── 4) DuckDB: getenv ─────────────────────────────────────────────────────────
@pytest.mark.parametrize("fn", ["getenv('PATH')", "GETENV('AWS_SECRET_ACCESS_KEY')"])
def test_the_duckdb_sql_node_cannot_read_the_environment(storage, sales_src, fn):
    with pytest.raises(EngineError):
        _duck(storage).preview(sales_src, [{"type": "sql", "params": {"query": f"SELECT {fn} AS e FROM self"}}], limit=5)


# ── 5) a text that starts like a formula is neutralized in the CSV export ──────
def test_neutralize_prefixes_only_texts_that_start_like_a_formula():
    df = pl.DataFrame({"t": ["=1+1", "+x", "-x", "@s", "\tx", "\rx", "ok", "a=b", None, "-5", "+39 333 1234567", "(1,5)", "-1+1"],
                       "n": list(range(13)), "c": pl.Series(["=a"] * 13, dtype=pl.Categorical)})
    out = neutralize_formulas(df.lazy()).collect()
    assert out["t"].to_list() == ["'=1+1", "'+x", "'-x", "'@s", "'\tx", "'\rx", "ok", "a=b", None,
                                  "-5", "+39 333 1234567", "(1,5)", "'-1+1"]
    assert out["n"].to_list() == df["n"].to_list()
    assert set(out["c"].to_list()) == {"'=a"}


def test_the_csv_carries_no_formula_and_the_xlsx_is_left_alone(engine, storage, tmp_path):
    src = upload_df(storage, pl.DataFrame({"t": ["=HYPERLINK(\"http://x\")", "-5", "fine"], "n": [-5, 1, 2]}),
                    "datasets/hunt_formula.parquet")
    out = str(tmp_path / "o.csv")
    engine.export(src, [], "csv", out)
    got = pl.read_csv(out, schema_overrides={"t": pl.String})
    assert got["t"].to_list() == ["'=HYPERLINK(\"http://x\")", "-5", "fine"] and got["n"].to_list() == [-5, 1, 2]
    xl = str(tmp_path / "o.xlsx")
    engine.export(src, [], "xlsx", xl)
    import zipfile

    with zipfile.ZipFile(xl) as z:
        assert b"<f>" not in z.read("xl/worksheets/sheet1.xml")
    assert pl.read_excel(xl)["t"].to_list() == ["=HYPERLINK(\"http://x\")", "-5", "fine"]


# ── 8) the chDB source address escapes the backslash ──────────────────────────
def test_the_chdb_source_literal_escapes_backslash_and_quote():
    from app.engine.storage_direct import chdb_source_sql

    assert chdb_source_sql("http://h/b/a\\b'c.parquet") == "SELECT * FROM s3('http://h/b/a\\\\b\\'c.parquet', 'Parquet')"


# ── 9) the computed column's list of forbidden functions ──────────────────────
@pytest.mark.parametrize("fn", ["getServerSetting('x')", "getClientHTTPHeader('x')", "sleep(3)", "sleepEachRow(1)", "getenv('A')"])
def test_a_computed_column_cannot_call_those(fn):
    from app.engine.expressions import forbidden_expression

    assert forbidden_expression(fn)
