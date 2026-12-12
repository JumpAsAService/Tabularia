"""The check of the compute's expressions (ClickHouse/chDB engines): it accepts the scalar
expressions, those with the word FROM inside too, and refuses whatever reads data
outside the row. It used to refuse EXTRACT(YEAR FROM date) and a column named `url`
(2026-10-10)."""
import pytest

from app.engine.expressions import forbidden_expression

GOOD = [
    "EXTRACT(YEAR FROM data)", "EXTRACT(MONTH FROM data) * 100", "TRIM(BOTH ' ' FROM nome)", "substring(nome FROM 1 FOR 3)",
    "lower(url)", "file || '.csv'", "vendite * 2", "CASE WHEN a > 0 THEN 'pos' ELSE 'neg' END", "toYear(data)",
    "ROUND(margine / NULLIF(ricavo, 0) * 100, 2)", "concat(upper(categoria), '-', \"città\")", "date_diff('day', a, b)",
    "coalesce(x, 0)", "if(isNull(x), 0, x)", "toStartOfMonth(data)", "x IN (1, 2, 3)", "\"from\" + 1",
]
BAD = [
    "(SELECT 1)", "(SELECT 1 FROM file('/etc/passwd'))", "x IN (SELECT a FROM t)", "EXISTS (SELECT 1)",
    "(SELECT count() FROM s3('http://x/y.parquet'))", "x + (SELECT max(y) FROM system.users)",
    "dictGet('d', 'v', toUInt64(id))", "dictGetString('d', 'v', 1)", "joinGet('j', 'v', id)", "catboostEvaluate('/m.bin', a)",
    "hasColumnInTable('system', 'users', 'name')", "getSetting('max_threads')", "1; DROP TABLE t",
]


@pytest.mark.parametrize("expr", GOOD)
def test_scalar_expressions_pass(expr):
    assert not forbidden_expression(expr, "clickhouse"), expr


@pytest.mark.parametrize("expr", BAD)
def test_what_reads_outside_the_row_is_refused(expr):
    assert forbidden_expression(expr, "clickhouse"), expr


def test_what_cannot_be_read_is_refused():
    """Not checkable, so not allowed: the earlier fallback by words let a PIVOT over
    read_parquet through on DuckDB, reading objects outside the VIEW (audit 2026-11-02)."""
    assert forbidden_expression("select ((( from", "clickhouse")
    assert forbidden_expression("a +", "clickhouse")
    for dialect in ("duckdb", "clickhouse"):
        for expr in ("(PIVOT read_parquet('s3a://b/datasets/1/x.parquet') ON (concat(a) IS NOT NULL) "
                     "IN (true) USING count(*))",
                     "(PIVOT read_csv('/etc/hostname') ON (1) IN (1) USING count(*))",
                     "(UNPIVOT read_parquet('s3a://b/x.parquet') ON a INTO NAME k VALUE v)"):
            assert forbidden_expression(expr, dialect), (dialect, expr)


# DuckDB (and BigQuery, whose expressions are written in the same dialect) use the
# same check since 2026-10-14: before, a word search refused EXTRACT(YEAR FROM d),
# and 4 of the 11 Sample flows could not run on duckdb.
DUCKDB_BAD = [
    "(SELECT 1)", "x IN (SELECT a FROM t)", "read_csv('/etc/passwd')", "read_parquet('s3://b/x.parquet')",
    "parquet_scan('x.parquet')", "query('SELECT 1')", "getenv('HOME')", "1; ATTACH 'x.db'",
]


@pytest.mark.parametrize("expr", [e for e in GOOD if not e.startswith(("toYear", "toStartOf", "if("))])
def test_scalar_expressions_pass_on_duckdb(expr):
    assert not forbidden_expression(expr, "duckdb"), expr


@pytest.mark.parametrize("expr", DUCKDB_BAD)
def test_what_reads_outside_the_row_is_refused_on_duckdb(expr):
    assert forbidden_expression(expr, "duckdb"), expr


# ── a `;` is a statement separator only outside a quoted text ────────────────
SEMICOLON_IN_TEXT = ["concat(a, '; ', b)", "replace(s, ';', ',')", "a || ';'", "x = 'a;b;c'", "concat('a''b;', s)"]
SEMICOLON_SEPARATOR = [
    "1; SELECT 1", "1;", "1;2", "(1); DROP TABLE t", "1 -- x\n; SELECT 1", "1; /* c */ SELECT 1", "'x'; DROP TABLE t; --",
    "'abc; DROP TABLE t", "1 /* ;", "concat(a, '; ') ; SELECT 1", "1;\nSELECT 2",
]


@pytest.mark.parametrize("dialect", ["clickhouse", "duckdb"])
@pytest.mark.parametrize("expr", SEMICOLON_IN_TEXT)
def test_a_semicolon_inside_a_text_literal_is_only_text(expr, dialect):
    assert not forbidden_expression(expr, dialect), (dialect, expr)


@pytest.mark.parametrize("dialect", ["clickhouse", "duckdb"])
@pytest.mark.parametrize("expr", SEMICOLON_SEPARATOR)
def test_a_semicolon_outside_a_text_is_refused_and_so_is_what_cannot_be_split(expr, dialect):
    assert forbidden_expression(expr, dialect), (dialect, expr)


def test_a_backslash_is_read_as_the_engines_dialect_reads_it():
    """ClickHouse escapes a quote with a backslash, DuckDB does not: `'a\\'; DROP TABLE t; --'` is one text on the first
    and a text, a `;` and more on the second. The guard splits it as the engine that will run it does."""
    expr = "'a\\'; DROP TABLE t; --'"
    assert not forbidden_expression(expr, "clickhouse")
    assert forbidden_expression(expr, "duckdb")
