"""The check of the compute node's expressions: SCALAR expressions only.

A compute expression runs inside the engine (ClickHouse, chDB…), with its permissions: it
must not be able to read other tables, files, URLs or the server's data. The check used
to look for WORDS (`from`, `file`, `url`, …) and so refused harmless expressions too:
`EXTRACT(YEAR FROM date)`, `TRIM(BOTH ' ' FROM x)`, or a column named `url` (found on
2026-10-10: on ClickHouse, the engine of nearly every customer, one could not extract
the year from a date).

Now the expression is PARSED (sqlglot, in the engine's dialect) and what is really
dangerous is refused:
  · a subquery, a FROM, a JOIN, a reference to a table — so every table function
    (`s3()`, `file()`, `url()`, `remote()`, `mysql()`, …);
  · the SCALAR functions that read data outside the row: dictionaries (`dictGet…`),
    `joinGet`, the models (`catboostEvaluate`, `evalMLMethod`), the server's metadata;
  · several expressions in one (a `;` outside a text literal: a `;` inside a quoted text, `REPLACE(s, ';', ',')`, is
    only text, and the parser below would not see it as another statement either).
When the expression cannot be read it is refused: what the parser does not understand
cannot be checked. The earlier fallback, a search for words, missed what it did not list:
`(PIVOT read_parquet('s3a://…') …)` is unreadable to sqlglot and read any object of the
bucket, and the worker's files, from a preview with VIEW alone (audit 2026-11-02).
"""
from __future__ import annotations

import re
from functools import lru_cache

# scalar functions that read data not in the row (or the server itself)
_FORBIDDEN_FUNCTIONS = re.compile(
    r"^(?:dictget\w*|dicthas|dictisin|dictgethierarchy|dictgetchildren|dictgetdescendants|"
    r"joinget\w*|catboostevaluate|evalmlmethod|modelevaluate|hascolumnintable|"
    r"getsetting|getserversetting|getclienthttpheader|getmacro|getserverport|getenv|filesystem\w*|"
    r"sleep|sleepeachrow|"
    r"file|url|s3|s3cluster|hdfs|remote|remotesecure|mysql|postgresql|jdbc|odbc|sqlite|mongodb|redis|"
    r"azureblobstorage|gcs|iceberg\w*|deltalake|hudi|input|executable|"
    r"clusterallreplicas|cluster|dictionary|merge|numbers|zeros|generaterandom|view|"
    r"read_\w+|parquet_scan|scan_\w+|query|query_table)$",
    re.IGNORECASE,
)


def _function_name(f) -> str:
    from sqlglot import exp

    if isinstance(f, exp.Anonymous):
        return str(f.this)
    return f.sql_name() if hasattr(f, "sql_name") else type(f).__name__


def has_statement_separator(expr: str, dialect: str = "clickhouse") -> bool:
    """True when the text has a `;` that is a token (outside every quoted text and comment), or when it cannot be
    split into tokens at all (an unbalanced quote or comment: what the tokenizer cannot read is not checkable).
    The tokens are the ENGINE's dialect's, so that a quote that one dialect escapes with a backslash and another does
    not is read as the engine reads it."""
    from sqlglot.dialects.dialect import Dialect
    from sqlglot.tokens import TokenType

    try:
        tokens = Dialect.get_or_raise(dialect).tokenize(expr)
    except Exception:  # noqa: BLE001 — unreadable: not checkable, so not allowed
        return True
    return any(t.token_type == TokenType.SEMICOLON for t in tokens)


_REMEMBERED_CHARS = 2000  # a longer expression (a flow's compute node has no cap) is checked again rather than kept in memory


def forbidden_expression(expr: str, dialect: str = "clickhouse") -> bool:
    """True when the compute expression is NOT a plain scalar expression. Remembered for the expressions of a usual length:
    the check is pure on its two strings, a parse of sqlglot costs milliseconds and a question asks again and again."""
    if len(expr) > _REMEMBERED_CHARS:
        return _forbidden_expression.__wrapped__(expr, dialect)
    return _forbidden_expression(expr, dialect)


@lru_cache(maxsize=4096)
def _forbidden_expression(expr: str, dialect: str) -> bool:
    import sqlglot
    from sqlglot import exp

    if has_statement_separator(expr, dialect):
        return True
    try:
        trees = sqlglot.parse(f"SELECT ({expr}) AS _x", read=dialect)
    except Exception:  # noqa: BLE001 — unreadable: not checkable, so not allowed
        return True
    if len(trees) != 1 or trees[0] is None:
        return True
    tree = trees[0]
    if not isinstance(tree, exp.Select) or tree.args.get("from") or tree.args.get("joins"):
        return True
    for node in tree.walk():
        if node is tree:
            continue
        if isinstance(node, (exp.Select, exp.Subquery, exp.From, exp.Join, exp.Table, exp.Union, exp.Insert, exp.Create, exp.Command)):
            return True
        if isinstance(node, exp.Func) and _FORBIDDEN_FUNCTIONS.match(_function_name(node) or ""):
            return True
    return False


forbidden_expression.cache_info = _forbidden_expression.cache_info  # type: ignore[attr-defined]
