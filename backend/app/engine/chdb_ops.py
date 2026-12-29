"""
The registry of the chDB engine's operations (embedded ClickHouse), parallel to
`duckdb_ops.py`. Unlike DuckDB (lazy relation objects) chDB is PURE SQL: every operation
receives the previous step's SELECT and returns a new one that wraps it in a subquery —
`SELECT … FROM (prev)`. The chain stays one plan that ClickHouse optimizes and runs
streaming (spilling to disk).

Signature: `(sql, params, ctx)`. `ctx` serves the column introspection
(`ctx.columns_of`) and the MULTI-INPUT operations (join/union) that read the right side
(`ctx.build_right`).

Security: the structural operations use only column names / operators / values (no free
SQL). `compute` takes scalar expressions but FORBIDS subqueries and reading table
functions (file/url/s3/…) → no filesystem, no network. `sql` (a whole query) and
`foreach` are not supported on chDB yet; `foreach` runs where the context can keep each
iteration's result apart (`can_loop`: the external ClickHouse on the s3 transport).
"""
from __future__ import annotations

import re
from typing import Any, Callable

from app.engine.context import MAX_CROSS_JOIN_ROWS
from app.engine.expressions import forbidden_expression
from app.engine.exceptions import EngineError
from app.engine.operations import (
    as_list as _as_list, require_filled as _require,
    ARG_FUNCS, MAX_FOREACH_ITERATIONS, MAX_FOREACH_TOTAL, _reject_dynamic_source_keys, _substitute_checked, arg_by,
    MAX_PIVOT_COLUMNS, PIVOT_LABEL_SEP, PIVOT_VALUES_COLUMN, SAMPLE_BUCKETS, check_filter_value, check_pivot_labels,
    pivot_measure_label, pivot_params, check_strict_union, non_iso_values, pivot_label, sample_threshold, sort_keys,
    temporal_value_error, TEXT_TRUE, TEXT_FALSE, INT64_MAX, INT64_MIN, sum_overflow_message,
)
from app.engine.pieces import whole_steps
from app.engine.sql_guard import ensure_reads_only_input, rename_tables, table_names
from app.engine.stats.aggregates import SqlStatSource
from app.engine.stats.catalog import stat_operations
from app.engine.stats.compute import run_hypothesis_test
from app.engine.stats.output import values_sql

ChdbOpFn = Callable[..., str]

_REGISTRY: dict[str, ChdbOpFn] = {}


def _register(name: str) -> Callable[[ChdbOpFn], ChdbOpFn]:
    def deco(fn: ChdbOpFn) -> ChdbOpFn:
        _REGISTRY[name] = fn
        return fn

    return deco


def _not_supported(name: str) -> EngineError:
    return EngineError(
        f"operation '{name}' is not supported by the chDB engine yet. "
        "Use the Polars or DuckDB engine for this flow (or this node)."
    )


def get_chdb_operation(name: str) -> ChdbOpFn:
    fn = _REGISTRY.get(name)
    if fn is None:
        raise _not_supported(name)
    return fn


# ── SQL helpers (ClickHouse dialect) ─────────────────────────────────────────
def _qi(name: str) -> str:
    """Quotes a ClickHouse identifier with backticks."""
    return "`" + str(name).replace("\\", "\\\\").replace("`", "\\`") + "`"


def _lit(v: Any) -> str:
    """A SQL literal from a Python value (parsed by the frontend already)."""
    if v is None:
        return "NULL"
    if isinstance(v, bool):
        return "1" if v else "0"
    if isinstance(v, (int, float)):
        return repr(v)
    return "'" + str(v).replace("\\", "\\\\").replace("'", "\\'") + "'"


def _sub(sql: str) -> str:
    """Wraps a SELECT as a subquery source."""
    return f"({sql})"


def _zero_signless(sql: str, cols, ctx) -> str:
    """`sql` with -0.0 made 0.0 in its float columns among `cols` (None: all of them), for
    the operations that compare values by their bits. ClickHouse groups, deduplicates and
    hash-joins a float by its bits, so -0.0 and 0.0 are two keys there (`0.0 = -0.0` is true
    all the same), where DuckDB and Polars hold them one: a group_by gave an extra group, a
    join on a float key missed its rows. Adding 0.0 turns -0.0 into 0.0 and leaves every
    other value, NaN and NULL as they are; Float32 stays Float32."""
    want = None if cols is None else set(cols)
    repl = []
    for name, t in ctx.schema_of(sql):
        if want is not None and name not in want:
            continue
        bare = _bare_type(t)
        if bare == "Float64":
            repl.append(f"({_qi(name)} + 0.) AS {_qi(name)}")
        elif bare == "Float32":
            repl.append(f"toFloat32({_qi(name)} + 0.) AS {_qi(name)}")
    if not repl:
        return sql
    return f"SELECT * REPLACE ({', '.join(repl)}) FROM {_sub(sql)}"


# a "try" cast: ClickHouse's *OrNull functions (NULL instead of an error)
_CH_CAST = {
    "int": "toInt64OrNull(toString({c}))",
    "float": "toFloat64({c})",
    "str": "CAST({c} AS Nullable(String))",
    "bool": "toUInt8OrNull(toString({c}))",
    "date": "toDate32OrNull(toString({c}))",
    "datetime": "parseDateTime64BestEffortOrNull(toString({c}), 6)",
}


# ── columns ───────────────────────────────────────────────────────────────────
@_register("select")
def op_select(sql, params, ctx):
    cols = ", ".join(_qi(c) for c in _require(params, "columns"))
    return f"SELECT {cols} FROM {_sub(sql)}"


@_register("reorder")
def op_reorder(sql, params, ctx):
    # the listed columns first (in order), then the others (EXCEPT the listed ones)
    order = _require(params, "columns")
    cols = ", ".join(_qi(c) for c in order)
    return f"SELECT {cols}, * EXCEPT ({cols}) FROM {_sub(sql)}"


@_register("drop")
def op_drop(sql, params, ctx):
    cols = ", ".join(_qi(c) for c in _require(params, "columns"))
    return f"SELECT * EXCEPT ({cols}) FROM {_sub(sql)}"


@_register("rename")
def op_rename(sql, params, ctx):
    mapping = _require(params, "mapping")
    # ClickHouse has no `* RENAME`: the list is rebuilt keeping the order
    cols = ctx.columns_of(sql)
    parts = [
        f"{_qi(c)} AS {_qi(mapping[c])}" if c in mapping else _qi(c) for c in cols
    ]
    return f"SELECT {', '.join(parts)} FROM {_sub(sql)}"


def _cast_expr(c: str, base: str, dt: str) -> str:
    """The same STANDARD as Polars'/DuckDB's cast (see operations.op_cast): failed → NULL;
    text with its spaces trimmed; text → integer only for an integer literal; number →
    integer by truncation; float → text with ".0" on whole values (ClickHouse would print
    200.0 as "200")."""
    is_text = base == "String" or base.startswith("FixedString")
    is_num = base in _CH_FLOATS or base.startswith("Decimal")
    if dt == "int":
        if is_text:
            return f"toInt64OrNull(trimBoth({c}))"
        if is_num:
            return f"toInt64OrNull(toString(trunc({c})))"
        return f"accurateCastOrNull({c}, 'Int64')"
    if dt == "float":
        if is_text:
            return f"toFloat64OrNull(trimBoth({c}))"
        if is_num or base in _CH_INTS:
            # the nearest double, as Polars and DuckDB: accurateCastOrNull gave NULL for an integer
            # a double cannot hold exactly (2^53 + 1)
            return f"toFloat64({c})"
        return f"accurateCastOrNull({c}, 'Float64')"
    if dt == "str":
        if base in _CH_FLOATS:
            return (f"if({c} = trunc({c}) AND abs({c}) < 1e15, "
                    f"concat(toString(toInt64({c})), '.0'), toString({c}))")
        return f"CAST({c} AS Nullable(String))"
    if dt == "date":
        if is_text:
            # ClickHouse is lenient ("2024-02-30" → 1 March): valid only when the date
            # read back matches the text, as Polars/DuckDB
            return f"if(toString(toDate32OrNull(trimBoth({c}))) = trimBoth({c}), toDate32OrNull(trimBoth({c})), NULL)"
        return f"toDate32OrNull(toString({c}))"
    if dt == "datetime":
        # a DateTime64(6): parseDateTimeBestEffort's 32-bit DateTime made 1955 1970-01-01, 2150 2106,
        # and dropped the microseconds. A year a DateTime64 cannot hold (before 1900, after 2299)
        # is NULL: ClickHouse would move it to the edge, a made-up value
        t = f"trimBoth(toString({c}))"
        return (f"if(match({t}, '^[0-9]{{4}}-') AND toUInt16(substring({t}, 1, 4)) NOT BETWEEN 1900 AND 2299, NULL, "
                f"parseDateTime64BestEffortOrNull({t}, 6))")
    if dt == "bool":
        if is_text:  # the words DuckDB takes («true» was NULL, «2» was 2)
            w = f"lower(trimBoth({c}))"
            yes = ", ".join(f"'{x}'" for x in TEXT_TRUE)
            no = ", ".join(f"'{x}'" for x in TEXT_FALSE)
            return f"CAST(multiIf({w} IN ({yes}), 1, {w} IN ({no}), 0, NULL) AS Nullable(Bool))"
        return f"CAST(if(isNull({c}), NULL, {c} != 0) AS Nullable(Bool))"
    raise EngineError(f"cast: unsupported type '{dt}'")


@_register("cast")
def op_cast(sql, params, ctx):
    cols = _require(params, "columns")
    schema = dict(ctx.schema_of(sql))
    repls = []
    for col, dt in cols.items():
        if str(dt) not in _CH_CAST:
            raise EngineError(f"cast: unsupported type '{dt}'")
        base = _ch_base_type(schema.get(col, ""))
        repls.append(f"{_cast_expr(_qi(col), base, str(dt))} AS {_qi(col)}")
    return f"SELECT * REPLACE ({', '.join(repls)}) FROM {_sub(sql)}"


# ── filters ────────────────────────────────────────────────────────────────────
def _predicate(column: str, operator: str, value: Any) -> str:
    c = _qi(column)
    if operator == "is_null":
        return f"{c} IS NULL"
    if operator == "is_not_null":
        return f"{c} IS NOT NULL"
    if operator in ("in", "not_in"):
        joined = ", ".join(_lit(v) for v in _as_list(value))
        return f"{c} {'NOT IN' if operator == 'not_in' else 'IN'} ({joined})"
    if operator == "between":
        lo, hi = (_as_list(value) + [None, None])[:2]
        return f"{c} BETWEEN {_lit(lo)} AND {_lit(hi)}"
    if operator == "contains":
        return f"position(toString({c}), {_lit(value)}) > 0"
    if operator == "starts_with":
        return f"startsWith(toString({c}), {_lit(value)})"
    if operator == "ends_with":
        return f"endsWith(toString({c}), {_lit(value)})"
    ops = {"eq": "=", "ne": "!=", "gt": ">", "ge": ">=", "lt": "<", "le": "<="}
    if operator not in ops:
        raise EngineError(f"filter: unsupported operator '{operator}'")
    return f"{c} {ops[operator]} {_lit(value)}"


@_register("filter")
def op_filter(sql, params, ctx):
    column = _require(params, "column")
    operator = params.get("operator", "eq")
    value = params.get("value")
    check_filter_value(operator, value)
    bad = non_iso_values(operator, value)
    timed = operator not in ("contains", "starts_with", "ends_with") and any(map(_iso_datetime, _as_list(value)))
    if bad or timed:  # only then the column's type matters: one DESCRIBE
        ctype = dict(ctx.schema_of(sql)).get(column, "")
        if bad and re.search(r"\bDate(Time)?(32|64)?\b", ctype):
            raise temporal_value_error(bad[0])
        if timed and "DateTime" in ctype:
            norm = [_datetime_literal(v) if _iso_datetime(v) else v for v in _as_list(value)]
            value = norm if isinstance(value, list) else norm[0]
    return _filtered(sql, _predicate(column, operator, value), ctx)


def _filtered(sql: str, pred: str, ctx) -> str:
    """`sql` filtered by `pred`. A filter right after another is ONE `WHERE a AND b` over the first one's
    input, not a subquery over a subquery: the same rows, and the server's skipping indexes and its
    primary key work only on the outermost WHERE (a question of a model over a sorted copy read 540k
    rows with them nested, 131k fused). The filters made so far are kept on the context, by the text they
    produced: nothing is recognised by looking inside a text."""
    made = ctx.__dict__.setdefault("_filter_chain", {}) if hasattr(ctx, "__dict__") else {}
    prev = made.get(sql)
    if prev is None:
        inner, preds = _sub(sql), [pred]
    else:
        inner, preds = prev[0], [*prev[1], pred]
    out = f"SELECT * FROM {inner} WHERE " + (preds[0] if len(preds) == 1 else " AND ".join(f"({p})" for p in preds))
    made[out] = (inner, preds)
    return out


def _iso_datetime(v: Any) -> bool:
    """An ISO date-time with its time (not a bare date)."""
    if not isinstance(v, str) or len(v) <= 10:
        return False
    from datetime import datetime

    try:
        datetime.fromisoformat(v)
    except ValueError:
        return False
    return True


def _datetime_literal(v: str) -> str:
    """The editor's calendar sends 2024-01-15T05:30, without seconds: ClickHouse reads a
    DateTime only with them («Cannot parse time component»), so every filter on a date-time
    failed on chDB and on an external ClickHouse. The full form, in UTC as the columns are."""
    from datetime import datetime, timezone

    d = datetime.fromisoformat(v)
    if d.tzinfo is not None:
        d = d.astimezone(timezone.utc).replace(tzinfo=None)
    return d.strftime("%Y-%m-%d %H:%M:%S") + (f".{d.microsecond:06d}" if d.microsecond else "")


# ── ordering / rows ──────────────────────────────────────────────────────────
@_register("sort")
def op_sort(sql, params, ctx):
    # the keys and a direction each (operations.sort_keys: `ignore_missing` too)
    keys = sort_keys(params, ctx.columns_of(sql) if params.get("ignore_missing") else None)
    if not keys:
        return sql
    # cross-engine standard: NULL always last (see operations.op_sort)
    order = ", ".join(f"{_qi(c)} {'DESC' if d else 'ASC'} NULLS LAST" for c, d in keys)
    return f"SELECT * FROM {_sub(sql)} ORDER BY {order}"


@_register("limit")
def op_limit(sql, params, ctx):
    return f"SELECT * FROM {_sub(sql)} LIMIT {int(_require(params, 'n'))}"


@_register("sample")
def op_sample(sql, params, ctx):
    # a deterministic random sample: hash of the row's content (+ seed)
    threshold, seed = sample_threshold(params)
    return f"SELECT * FROM {_sub(sql)} WHERE cityHash64({seed}, *) % {SAMPLE_BUCKETS} < {threshold}"


# a row of the keys that LIMIT 1 BY has seen: their hash, in a set
SEEN_KEY_BYTES = 48


@_register("unique")
def op_unique(sql, params, ctx):
    subset = params.get("subset")
    if subset:
        part = ", ".join(_qi(c) for c in subset)

        def one_each(rows: str) -> str:
            return f"SELECT * FROM {_sub(rows)} LIMIT 1 BY {part}"

        divide = getattr(ctx, "divide", None)
        return (divide and divide([(sql, _as_list(subset))], sql, one_each, row_bytes=SEEN_KEY_BYTES)) or one_each(
            _zero_signless(sql, subset, ctx))
    grouped = getattr(ctx, "grouped_rows", None)
    return (grouped and grouped(sql)) or f"SELECT DISTINCT * FROM {_sub(_zero_signless(sql, None, ctx))}"


@_register("fill_null")
def op_fill_null(sql, params, ctx):
    cols = _require(params, "columns")
    repls = ", ".join(f"coalesce({_qi(c)}, {_lit(v)}) AS {_qi(c)}" for c, v in cols.items())
    return f"SELECT * REPLACE ({repls}) FROM {_sub(sql)}"


@_register("drop_nulls")
def op_drop_nulls(sql, params, ctx):
    subset = params.get("subset") or ctx.columns_of(sql)
    cond = " AND ".join(f"{_qi(c)} IS NOT NULL" for c in subset)
    return f"SELECT * FROM {_sub(sql)} WHERE {cond}"


# ── aggregazione ──────────────────────────────────────────────────────────────
_AGG = {
    "sum": "sum", "mean": "avg", "min": "min", "max": "max", "count": "count",
    "median": "median", "std": "stddevSamp", "var": "varSamp",
    "first": "any", "last": "anyLast", "n_unique": "uniqExact",
}


# the integers whose sum can go beyond 64 bits in a table that fits a machine
_WIDE_INTS = {"Int64", "UInt64"}


def _wide_sums(sql: str, funcs_cols, ctx) -> dict[str, str]:
    """{column: column} for the 64-bit integer columns of `sql` that a sum reads (see _aggregate);
    the schema is asked only when there is a sum."""
    wanted = {c for f, c in funcs_cols if f == "sum"}
    if not wanted:
        return {}
    return {n: n for n, t in ctx.schema_of(sql) if n in wanted and _bare_type(t) in _WIDE_INTS}


def _aggregate(func: str, col_sql: str, cond: str | None = None, overflow: str | None = None) -> str:
    """The aggregation in ClickHouse SQL (with the -If combinator when there is a condition).
    Sample std/var: NULL with fewer than two values, as Polars, DuckDB and BigQuery
    (ClickHouse gives NaN, which «fill the NULLs» downstream does not replace).
    `overflow`: the column's name when it holds 64-bit integers. Their sum is then made on 128
    bits and refused beyond 64, as DuckDB does: ClickHouse would wrap round in silence
    (2^63 - 1 + 1 gave -2^63, and a UInt64 sum stayed UInt64 where the other engines give Int64)."""
    suff, extra = ("If", f", {cond}") if cond else ("", "")
    if func == "sum" and overflow is not None:
        wide = f"sum{suff}(toInt128({col_sql}){extra})"
        beyond = f"ifNull({wide} NOT BETWEEN {INT64_MIN} AND {INT64_MAX}, 0)"
        return f"toInt64({wide} + throwIf({beyond}, {_lit(sum_overflow_message(overflow))}))"
    expr_ = f"{_AGG[func]}{suff}({col_sql}{extra})"
    if func in ("std", "var"):
        return f"if(count{suff}({col_sql}{extra}) > 1, {expr_}, NULL)"
    return expr_


@_register("group_by")
def op_group_by(sql, params, ctx):
    by = _as_list(_require(params, "by"))
    aggs = _require(params, "aggregations")
    by_sql = ", ".join(_qi(c) for c in by)
    parts = [by_sql]
    wide = _wide_sums(sql, [(g.get("func", "sum"), g["column"]) for g in aggs], ctx)
    for agg in aggs:
        col, func = agg["column"], agg.get("func", "sum")
        alias = agg.get("alias") or f"{col}_{func}"
        if func in ARG_FUNCS:  # argMax/argMin skip the rows whose value or order is NULL, as the standard says
            parts.append(f"{'argMax' if func == 'arg_max' else 'argMin'}({_qi(col)}, {_qi(arg_by(agg))}) AS {_qi(alias)}")
            continue
        if func not in _AGG:
            raise EngineError(f"group_by: unsupported aggregation function '{func}'")
        expr = f"uniqExact({_qi(col)})" if func == "n_unique" else _aggregate(func, _qi(col), overflow=wide.get(col))
        if func in ("count", "n_unique"):
            # Int64, as DuckDB's and BigQuery's, and as the pivot's: ClickHouse's own UInt64
            # gave a flow made on DuckDB another column type when it ran on ClickHouse
            expr = f"toInt64({expr})"
        parts.append(f"{expr} AS {_qi(alias)}")
    return f"SELECT {', '.join(parts)} FROM {_sub(_zero_signless(sql, by, ctx))} GROUP BY {by_sql}"


# ── compute (scalar expressions, WITHOUT subqueries or file/network reads) ────
# the check is in app/engine/expressions.py (it parses the expression, it does not match words)


@_register("compute")
def op_compute(sql, params, ctx):
    columns = _require(params, "columns")  # [{name, expr}]
    if not isinstance(columns, list):
        raise EngineError("compute: define at least one calculated column")
    existing = set(ctx.columns_of(sql))
    together: list[tuple[str, str]] = []  # new columns that can be computed in one SELECT (see _apart)
    for c in columns:
        name = str(c.get("name") or "").strip()
        expr = str(c.get("expr") or "").strip()
        if not name or not expr:
            raise EngineError("compute: name and expression are required")
        if forbidden_expression(expr, "clickhouse"):
            raise EngineError(
                f"compute: the expression of '{name}' is not allowed, or cannot be read (no "
                "subqueries, tables, table functions or functions that read data outside the "
                "row — scalar expressions only)."
            )
        expr = _utf8_functions(expr)
        if name in existing:
            # an existing column: overwritten IN ITS PLACE (as Polars/DuckDB)
            sql = f"SELECT * REPLACE (({expr}) AS {_qi(name)}) FROM {_sub(_with_columns(sql, together))}"
            together = []
        else:
            if not _apart(name, expr, together):
                sql, together = _with_columns(sql, together), []
            together.append((name, expr))
        existing.add(name)
    return _with_columns(sql, together)


def _with_columns(sql: str, new: list[tuple[str, str]]) -> str:
    """`sql` with the columns `new` [(name, expression)] after its own."""
    if not new:
        return sql
    return f"SELECT *, {', '.join(f'({expr}) AS {_qi(name)}' for name, expr in new)} FROM {_sub(sql)}"


# what an expression may call, or put before a parenthesis, to share a SELECT with others: functions of the row's values
# (or a window's) alone. Not `rand()` or `arrayJoin()`, which twice in one SELECT are one, nor whatever is not known here
_PLAIN_CALLS = frozenset("""
    abs and as between by case cast ceil coalesce concat count date date_add date_diff dateadd datediff day dayofweek decimal else exp
    first_value floor from greatest if ifnull in interval isnotnull isnull last_value least left length lengthutf8 like ln log
    lower lowerutf8 max min mod month not nullable nullif on or over partition power quarter replace right round
    sign sqrt substring substringutf8 sum then todate todate32 todatetime64 tofloat64 toint64 tostring trim
    upper upperutf8 when year
""".split())
_CALL_RE = re.compile(r"([\w.]+)[`\"]?\s*\(")


def _apart(name: str, expr: str, others: list[tuple[str, str]]) -> bool:
    """Whether the column `name` can be computed in the same SELECT as `others`, with the result it has in a SELECT
    of its own around theirs. The levels are what the server's analysis costs: it grows far more than in proportion to
    how deep a chain is (a question of a model computes tens of columns, and most of its time went there).

    In one SELECT a name is also the alias of its expression for all the others, so none may be mentioned
    in any of them, wherever and however: found by the text alone, a doubt is a level of its own as before."""
    if any(ch in name for ch in "\\`\"'"):
        return False
    for other, text in [*others, (name, expr)]:
        if name in text or other in expr or "\\" in text:
            return False
        if any(call.lower() not in _PLAIN_CALLS for call in _CALL_RE.findall(text)):
            return False
    return True


# In ClickHouse upper/lower/length/substring/reverse work on BYTES: "Città" →
# "CITTà", length = 6. The *UTF8 variants give the same result as Polars/DuckDB
# (characters): the same compute expression holds everywhere.
_CH_UTF8_FUNCS = {
    "upper": "upperUTF8", "ucase": "upperUTF8", "lower": "lowerUTF8", "lcase": "lowerUTF8",
    "length": "lengthUTF8", "char_length": "lengthUTF8", "character_length": "lengthUTF8",
    "substring": "substringUTF8", "substr": "substringUTF8", "mid": "substringUTF8",
    "reverse": "reverseUTF8",
}
_CH_UTF8_RE = re.compile(r"\b(" + "|".join(_CH_UTF8_FUNCS) + r")\s*\(", re.IGNORECASE)


def _utf8_functions(expr: str) -> str:
    return _CH_UTF8_RE.sub(lambda m: _CH_UTF8_FUNCS[m.group(1).lower()] + "(", expr)


# ── Execute SQL (a free query on the input, ClickHouse dialect) ───────────────
# Table functions of EXTERNAL ACCESS / EXECUTION: forbidden. They do not limit the
# analytical SQL (SELECT/JOIN/GROUP BY/window/subquery/CTE stay free) — they only block
# file reads / SSRF / RCE on the server, which would break the RBAC for everyone.
_SQL_FORBIDDEN_FUNCS = re.compile(
    r"\b(?:file|url|s3|s3Cluster|fileCluster|urlCluster|hdfs|hdfsCluster|"
    r"remote|remoteSecure|cluster|clusterAllReplicas|"
    r"mysql|postgresql|jdbc|odbc|mongodb|redis|sqlite|"
    r"azureBlobStorage|gcs|deltaLake|iceberg|hudi|executable|dictionary)\s*\(",
    re.IGNORECASE,
)
# dangerous statements and keywords (DDL/DML, file writes, settings changes, system)
_SQL_FORBIDDEN_KW = re.compile(
    r"\b(?:insert|attach|detach|create|alter|drop|truncate|optimize|rename|"
    r"grant|revoke|system|use|kill|set|into\s+outfile|into\s+dumpfile)\b",
    re.IGNORECASE,
)


@_register("sql")
def op_sql(sql, params, ctx):
    """A free SQL query (ClickHouse dialect) on the node's input, exposed as the CTE `self`
    (alias `input`) — the same convention as Polars/DuckDB — and on the `tables` the
    operation brings (a SQL script on the catalog), each a CTE built as a join's right
    side. Composable as any other op (it stays a nestable SELECT).

    Security: the analytical SQL is free, but the table functions of external access or
    execution (file/url/s3/remote/executable/…), comments and multiple statements are
    forbidden — so it cannot turn into a file read, SSRF or RCE on the server.
    """
    query = str(_require(params, "query")).strip().rstrip(";").strip()
    if not query:
        raise EngineError("sql: the query is empty")
    tables = table_names(params)
    # the node TRANSFORMS its input: it must be referred to as `self` or `input` (or one of its tables)
    names = "|".join(["self", "input", *tables])
    if not re.search(rf"\bfrom\s+(?:{names})\b", query, re.IGNORECASE):
        raise EngineError("sql: the query must read from the node's input — use `FROM self` (or `FROM input`).")
    # no comments (they would hide from the checks) and no more than one statement
    if "--" in query or "/*" in query:
        raise EngineError("sql: comments (-- and /* */) are not allowed in the SQL node.")
    if ";" in query:
        raise EngineError("sql: only one SELECT statement is allowed (no ';').")
    if _SQL_FORBIDDEN_FUNCS.search(query) or _SQL_FORBIDDEN_KW.search(query):
        raise EngineError(
            "sql: the query may only read the input. Table functions with external "
            "access (file/url/s3/remote/…), execution (executable) and DDL/DML are not allowed."
        )
    # an ALLOWLIST of the tables: the denylist above stays as the first line, but alone
    # it was not enough (`merge()`, `information_schema`: see sql_guard)
    ensure_reads_only_input(query, "clickhouse", set(tables))
    # exposes the input as `self` (and the alias `input`); it stays a nestable SELECT.
    # Every level names its CTEs apart (__tab_input_2, __tab_self_2…) and the query's
    # references to self/input/its tables are renamed to them: a step below, nested in
    # ours, defines the same names, and ClickHouse's analyzer (24.8) then fails with
    # «Unknown table expression identifier» — two SQL nodes in a row did.
    # A query with ITS OWN `WITH` gets our CTEs at the head of its list: two WITHs in a
    # row are not valid SQL (found by the dbt export oracle, 2026-10-10: on ClickHouse a
    # sql node with WITH failed with SYNTAX_ERROR, on Polars it did not)
    level = 1 + max((int(n) for n in re.findall(r"\b__tab_self_(\d+)\b", sql)), default=0)
    names_at = {"input": f"__tab_input_{level}", "self": f"__tab_self_{level}",
                **{name: f"{name}__{level}" for name in tables}}
    query = rename_tables(query, "clickhouse", names_at)
    ours = f"{names_at['input']} AS ({sql}), {names_at['self']} AS (SELECT * FROM {names_at['input']})" + "".join(
        f", {names_at[name]} AS ({ctx.build_right(ref)})" for name, ref in tables.items())
    own = re.match(r"(?is)^\s*with\s+", query)
    if own:
        return f"WITH {ours}, {query[own.end():]}"
    return f"WITH {ours} {query}"


# ── join / union (they read the right side from the nested source) ─────────────
def _join_condition(params: dict) -> tuple[str, str]:
    """Returns (SQL clause, kind) where kind='using' or 'on'."""
    if "on" in params and params["on"]:
        keys = ", ".join(_qi(c) for c in _as_list(params["on"]))
        return f"USING ({keys})", "using"
    lo = _as_list(_require(params, "left_on"))
    ro = _as_list(_require(params, "right_on"))
    if len(lo) != len(ro):
        raise EngineError("join: left_on and right_on must have the same number of columns")
    cond = " AND ".join(f"l.{_qi(l)} = r.{_qi(r)}" for l, r in zip(lo, ro))
    return f"ON {cond}", "on"


def _join_select(lcols, rcols, skip_right: set, coalesce_keys: set = frozenset()) -> str:
    """The result's columns: all the left's + the right's (USING keys excluded), with the
    _right suffix on the same names — as Polars/DuckDB. In full/right joins the USING keys
    are coalesce(left, right): filled in the rows that exist only on the right too.

    Every column carries its name: a USING key of two types (Int32 and UInt32) is cast to
    a common one, and ClickHouse before 25.3 then names the column `l.k`, not `k`: what
    read `k` afterwards did not find it, and a run wrote it under that name."""
    lset = set(lcols)
    parts = [
        f"coalesce(l.{_qi(c)}, r.{_qi(c)}) AS {_qi(c)}" if c in coalesce_keys else f"l.{_qi(c)} AS {_qi(c)}"
        for c in lcols
    ]
    for c in rcols:
        if c in skip_right:
            continue
        parts.append(f"r.{_qi(c)} AS {_qi(c + '_right' if c in lset else c)}")
    return ", ".join(parts)


_JOIN_KW = {"inner": "INNER JOIN", "left": "LEFT JOIN", "right": "RIGHT JOIN", "full": "FULL OUTER JOIN"}


@_register("join")
def op_join(sql, params, ctx):
    right = ctx.build_right(_require(params, "right"))
    how = params.get("how", "inner")
    lcols, rcols = ctx.columns_of(sql), ctx.columns_of(right)
    L, R = _sub(sql), _sub(right)

    if how == "cross":
        ln = ctx.scalar(f"SELECT count() FROM {L}")
        rn = ctx.scalar(f"SELECT count() FROM {R}")
        if MAX_CROSS_JOIN_ROWS and ln * rn > MAX_CROSS_JOIN_ROWS:
            raise EngineError(
                f"The cross join would produce {ln * rn:,} rows ({ln:,} × {rn:,}), "
                f"over the limit of {MAX_CROSS_JOIN_ROWS:,}. Add a join condition "
                "or reduce the sources."
            )
        sel = _join_select(lcols, rcols, set())
        return f"SELECT {sel} FROM {L} AS l CROSS JOIN {R} AS r"

    clause, kind = _join_condition(params)
    if kind == "using":
        keys_l = keys_r = _as_list(params["on"])
    else:
        keys_l, keys_r = _as_list(params["left_on"]), _as_list(params["right_on"])
    divide = getattr(ctx, "divide", None)
    if how in ("semi", "anti"):
        kw, sel = "LEFT SEMI JOIN" if how == "semi" else "LEFT ANTI JOIN", "l.*"
    elif how in _JOIN_KW:
        skip_right = set(_as_list(params["on"])) if kind == "using" else set()
        kw, sel = _JOIN_KW[how], _join_select(lcols, rcols, skip_right, skip_right if how in ("full", "right") else set())
    else:
        raise EngineError(f"join: unsupported join type '{how}'")

    def joined(le: str, ri: str) -> str:
        return f"SELECT {sel} FROM {_sub(le)} AS l {kw} {_sub(ri)} AS r {clause}"

    # the right side is the one held in memory
    return (divide and divide([(sql, keys_l), (right, keys_r)], right, joined)) or joined(
        _zero_signless(sql, keys_l, ctx), _zero_signless(right, keys_r, ctx))


@_register("union")
def op_union(sql, params, ctx):
    right = ctx.build_right(_require(params, "right"))
    if params.get("strategy") == "strict":
        # the same columns and types, in any order: joined by NAME (by position they
        # were swapped silently)
        left_s, right_s = ctx.schema_of(sql), ctx.schema_of(right)
        check_strict_union([(n, _bare_type(t)) for n, t in left_s], [(n, _bare_type(t)) for n, t in right_s])
        cols = ", ".join(_qi(n) for n, _ in left_s)
        return f"SELECT {cols} FROM {_sub(sql)} UNION ALL SELECT {cols} FROM {_sub(right)}"
    # relaxed: aligned by NAME (ClickHouse has no UNION ALL BY NAME) → for every column
    # of the union, each side selects it, or NULL when it lacks it
    lcols, rcols = ctx.columns_of(sql), ctx.columns_of(right)
    allcols = lcols + [c for c in rcols if c not in set(lcols)]
    lset, rset = set(lcols), set(rcols)
    lsel = ", ".join((_qi(c) if c in lset else "NULL") + f" AS {_qi(c)}" for c in allcols)
    rsel = ", ".join((_qi(c) if c in rset else "NULL") + f" AS {_qi(c)}" for c in allcols)
    return f"SELECT {lsel} FROM {_sub(sql)} UNION ALL SELECT {rsel} FROM {_sub(right)}"


def _bare_type(t: str) -> str:
    """The type without Nullable(…)/LowCardinality(…): a side with NULLs and one without
    hold the same type."""
    while True:
        m = re.fullmatch(r"(?:Nullable|LowCardinality)\((.*)\)", t.strip())
        if not m:
            return t.strip()
        t = m.group(1)


# ── pivot / unpivot (rows↔columns) ────────────────────────────────────────────
# The same cross-engine standard as operations.py (`pivot_label`): column names, NULL
# semantics and types match Polars/DuckDB, so a flow designed on one engine runs the
# same on ClickHouse in production.
@_register("pivot")
def op_pivot(sql, params, ctx):
    index, on, values, func = pivot_params(params)  # several `on` columns = combinations
    if func not in _AGG:
        raise EngineError(f"pivot: unsupported aggregation function '{func}'")
    base = _sub(_zero_signless(sql, [*index, *on], ctx))
    idx_sql = ", ".join(_qi(c) for c in index)
    overflow = _wide_sums(sql, [(func, values)], ctx).get(values)
    if not on:  # rows only: a group by with one measure, named `values`
        expr = _aggregate(func, _qi(values), overflow=overflow)
        if func in ("count", "n_unique"):
            expr = f"toInt64({expr})"
        return f"SELECT {idx_sql}, {expr} AS {_qi(PIVOT_VALUES_COLUMN)} FROM {base} GROUP BY {idx_sql}"
    on_sql = ", ".join(_qi(c) for c in on)
    # Where reading what is upstream is dear (an external server on files in a bucket), it is
    # read ONCE: aggregated by the row fields and the column fields together, kept, and the
    # columns are found and spread from that (see _pivot_from_cells)
    stash = getattr(ctx, "stash", None)
    cells = stash(_pivot_cells_sql(base, index, on, values, func, overflow)) if stash else None
    # two combinations merged in one cell (see _pivot_cells_sql): not seen once in practice, and
    # then the columns are found and filled the ordinary way
    if cells and ctx.scalar(f"SELECT count() FROM {cells} WHERE NOT {_qi(_PIVOT_CELL_OK)}") == 0:
        return _pivot_from_cells(cells, index, on, values, func, ctx)
    # ClickHouse has no PIVOT: conditional columns, so the combinations are read first. ONE
    # pass over what is upstream answers both «how many» and «which»: one more than the
    # maximum is enough to know there are too many. Counting them and then listing them
    # were two full executions of everything upstream: on a billion rows read from S3,
    # 32 s and 34 s before the pivot's own 36 s began.
    combos = ctx.distinct_rows(f"(SELECT DISTINCT {on_sql} FROM {base} LIMIT {MAX_PIVOT_COLUMNS + 1})", on)
    if len(combos) > MAX_PIVOT_COLUMNS:
        # the message says how many: counted only here, on the way to an error
        n_cols = ctx.scalar(f"SELECT count() FROM (SELECT DISTINCT {on_sql} FROM {base})")
        raise EngineError(
            f"pivot: the chosen columns have {n_cols} distinct combinations ({n_cols} new "
            f"columns, maximum {MAX_PIVOT_COLUMNS}). Are these the right columns?"
        )
    # the new columns' order = the labels' TEXT order (as Polars and DuckDB, which sort
    # the string key): "10" < "2", "null" between "false" and "true"
    combos = sorted(combos, key=lambda combo: tuple(pivot_label(v) for v in combo))
    labels = [PIVOT_LABEL_SEP.join(pivot_label(v) for v in combo) for combo in combos]
    # columns only: ONE row (no GROUP BY), led by the measure's label
    cols = [idx_sql] if index else [f"{_lit(pivot_measure_label(func, values))} AS {_qi(PIVOT_VALUES_COLUMN)}"]
    if not index:
        check_pivot_labels(labels)
        if not combos:  # no rows at all: the label alone
            return f"SELECT {cols[0]}"
    for combo, colname in zip(combos, labels):
        cond = " AND ".join(
            f"{_qi(c)} IS NULL" if v is None else f"{_qi(c)} = {_lit(v)}" for c, v in zip(on, combo)
        )
        # the -If combinator: aggregates only the combination's rows; no rows (or only
        # NULLs) → NULL, except count/n_unique → 0 (Int64 as elsewhere)
        expr = _aggregate(func, _qi(values), cond, overflow)
        if func in ("count", "n_unique"):
            expr = f"toInt64({expr})"
        cols.append(f"{expr} AS {_qi(colname)}")
    group = f" GROUP BY {idx_sql}" if index else ""
    return f"SELECT {', '.join(cols)} FROM {base}{group}"


# ── foreach (a loop with placeholders) ────────────────────────────────────────
@_register("foreach")
def op_foreach(sql, params, ctx):
    """Runs the body once per iteration and APPENDS the results by column name, as Polars
    (`diagonal_relaxed`) and DuckDB (`UNION ALL BY NAME`) do. The iterations come from `items`
    (a static list of dicts) or from a `driver` (a sub-flow: every row an iteration, its columns
    the `{{key}}` placeholders); the substitution and its safety are Polars' own, shared.

    One statement holding every iteration (a UNION ALL of them) would run them all at once on
    the server: a thousand chains in one query's memory, and past the server's limits on a
    query's size. Each iteration is instead a statement of its own, whose result the context
    keeps apart (`loop_parts`: a parquet per iteration, read back together), so each stays
    inside the memory one query may take. Where the context cannot keep them the step is not
    supported, as before."""
    if not getattr(ctx, "can_loop", False):
        raise _not_supported("foreach")
    body = _require(params, "body")
    items = params.get("items")
    if not items and "driver" in params:
        driver = ctx.build_right(params["driver"])
        cols = ctx.columns_of(driver)
        rows = ctx.rows(f"SELECT * FROM {_sub(driver)} LIMIT {MAX_FOREACH_ITERATIONS + 1}")
        if len(rows) > MAX_FOREACH_ITERATIONS:
            raise EngineError(
                f"the driver has more than {MAX_FOREACH_ITERATIONS} rows: reduce the driver (unique/filter)."
            )
        items = [dict(zip(cols, r)) for r in rows]
    if not items:
        raise EngineError("foreach has no iterations: connect a driver (the top input) or define 'items'")
    if len(items) > MAX_FOREACH_ITERATIONS:
        raise EngineError(f"foreach: {len(items)} iterations, over the limit of {MAX_FOREACH_ITERATIONS}")
    if not body:
        raise EngineError("foreach has an empty body: drag some operations into the container")
    _reject_dynamic_source_keys(body)  # a source cannot take its path from the data

    ctx.foreach_iterations = getattr(ctx, "foreach_iterations", 0) + len(items)
    if ctx.foreach_iterations > MAX_FOREACH_TOTAL:
        raise EngineError(
            f"foreach: too many iterations in total ({ctx.foreach_iterations}) — the nesting is too deep"
        )

    add_keys = params.get("add_keys_as_columns", False)
    iteration = getattr(ctx, "apply_body", ctx.apply)
    parts = []
    for idx, item in enumerate(items):
        try:
            with whole_steps(ctx):
                part = iteration(sql, _substitute_checked(body, item))
        except EngineError as e:
            raise EngineError(f"iteration {idx + 1}/{len(items)}: {e}") from e
        if add_keys:
            lits = ", ".join(f"{_lit(v)} AS {_qi(str(k))}" for k, v in item.items())
            part = f"SELECT *, {lits} FROM {_sub(part)}"
        parts.append(part)
    if len(parts) == 1:
        return parts[0]
    return ctx.loop_parts(parts)


# A crosstab from its cells. One cell is one combination of the row fields and of the column
# fields: `_PIVOT_CELL` its value, `_PIVOT_CELL_N` how many values it was made of.
_PIVOT_CELL = "__pivot_cell"
_PIVOT_CELL_N = "__pivot_cell_n"
_PIVOT_CELL_OK = "__pivot_cell_ok"
# What gives a cell's value back when it is taken through the -If combinator from the ONE row
# of that cell: the same function for those that return their only value (so the types, and
# what no row at all gives, are the conditional column's own), a sum for the counts.
_FROM_CELL = {
    "sum": "sum", "mean": "avg", "min": "min", "max": "max", "median": "median",
    "first": "any", "last": "anyLast", "std": "any", "var": "any", "count": "sum", "n_unique": "sum",
}


def _pivot_cells_sql(base: str, index: list[str], on: list[str], values: str, func: str,
                     overflow: str | None = None) -> str:
    """The aggregation of a crosstab's cells: one pass over what is upstream.

    The cells are grouped by the row fields and by a NUMBER made of the column fields, not by the
    column fields themselves. Measured on a billion rows: with a text field among the keys, 500,000
    row values times 5 column values took 142 s, against 90 s for the two passes this replaces; with
    the number 91 s (and 35 s against 75 with 1,000 row values). Two different combinations that
    gave the same number would be merged, so a second, independent number is watched in every cell
    (`_PIVOT_CELL_OK`): if it is not one alone anywhere, the cells are not used."""
    idx_sql = ", ".join(_qi(c) for c in index)
    # a NULL and an empty text must not be one combination: whether each field is NULL goes in too
    combo = "tuple(" + ", ".join(f"isNull({_qi(c)}), {_qi(c)}" for c in on) + ")"
    # three levels, so that no name is at once a column of what is upstream and the alias of an
    # aggregate over it (ClickHouse reads the alias first, and refuses an aggregate among the keys):
    # the two numbers, then the cells under names of their own, then the fields' names back
    numbered = f"(SELECT *, cityHash64({combo}) AS `__pivot_k`, farmHash64({combo}) AS `__pivot_g` FROM {base})"
    keys = ", ".join(k for k in (idx_sql, "`__pivot_k`") if k)
    on_cells = ", ".join(f"any({_qi(c)}) AS {_qi(f'__pivot_on{i}')}" for i, c in enumerate(on))
    on_back = ", ".join(f"{_qi(f'__pivot_on{i}')} AS {_qi(c)}" for i, c in enumerate(on))
    # std and var give NULL under two values (see _aggregate): the count travels with the raw
    # figure, and the rule is applied when the cell is spread
    cell = f"{_AGG[func]}({_qi(values)})" if func in ("std", "var") else _aggregate(func, _qi(values), overflow=overflow)
    cells = (f"(SELECT {', '.join(k for k in (idx_sql, on_cells) if k)}, {cell} AS {_qi(_PIVOT_CELL)}, "
             f"count({_qi(values)}) AS {_qi(_PIVOT_CELL_N)}, min(`__pivot_g`) = max(`__pivot_g`) AS {_qi(_PIVOT_CELL_OK)} "
             f"FROM {numbered} GROUP BY {keys})")
    return (f"SELECT {', '.join(k for k in (idx_sql, on_back) if k)}, {_qi(_PIVOT_CELL)}, {_qi(_PIVOT_CELL_N)}, "
            f"{_qi(_PIVOT_CELL_OK)} FROM {cells}")


def _pivot_from_cells(cells: str, index: list[str], on: list[str], values: str, func: str, ctx) -> str:
    """The crosstab read from its kept cells (`cells`: what to put after FROM). The same columns,
    names, order, types and NULLs as the conditional columns over the rows themselves: a cell is
    one row here, and a function that returns its only value returns the cell's."""
    idx_sql = ", ".join(_qi(c) for c in index)
    on_sql = ", ".join(_qi(c) for c in on)
    combos = ctx.distinct_rows(f"(SELECT DISTINCT {on_sql} FROM {cells} LIMIT {MAX_PIVOT_COLUMNS + 1})", on)
    if len(combos) > MAX_PIVOT_COLUMNS:
        n_cols = ctx.scalar(f"SELECT count() FROM (SELECT DISTINCT {on_sql} FROM {cells})")
        raise EngineError(
            f"pivot: the chosen columns have {n_cols} distinct combinations ({n_cols} new "
            f"columns, maximum {MAX_PIVOT_COLUMNS}). Are these the right columns?"
        )
    combos = sorted(combos, key=lambda combo: tuple(pivot_label(v) for v in combo))
    labels = [PIVOT_LABEL_SEP.join(pivot_label(v) for v in combo) for combo in combos]
    cols = [idx_sql] if index else [f"{_lit(pivot_measure_label(func, values))} AS {_qi(PIVOT_VALUES_COLUMN)}"]
    if not index:
        check_pivot_labels(labels)
        if not combos:
            return f"SELECT {cols[0]}"
    cell, n = _qi(_PIVOT_CELL), _qi(_PIVOT_CELL_N)
    for combo, colname in zip(combos, labels):
        cond = " AND ".join(
            f"{_qi(c)} IS NULL" if v is None else f"{_qi(c)} = {_lit(v)}" for c, v in zip(on, combo)
        )
        expr = f"{_FROM_CELL[func]}If({cell}, {cond})"
        if func in ("std", "var"):
            expr = f"if(sumIf({n}, {cond}) > 1, {expr}, NULL)"
        elif func in ("count", "n_unique"):
            # the kept cells are read back as nullable: a combination with no cell is 0, not NULL
            expr = f"toInt64(coalesce({expr}, 0))"
        cols.append(f"{expr} AS {_qi(colname)}")
    group = f" GROUP BY {idx_sql}" if index else ""
    return f"SELECT {', '.join(cols)} FROM {cells}{group}"


# ClickHouse types → family, for the value's supertype in unpivot
_CH_INTS = {f"Int{b}" for b in (8, 16, 32, 64, 128, 256)} | {f"UInt{b}" for b in (8, 16, 32, 64, 128, 256)}
_CH_FLOATS = {"Float32", "Float64"}


def temporal_safe_sql(ctx, sql: str) -> str:
    """ClickHouse exports `Date` as UInt16 and `DateTime` (32 bit) as UInt32 — INTEGERS — to
    Arrow/Parquet (19727 instead of 2024-01-05, 1704450600 instead of 2024-01-05
    10:30:00): every column of those types, made by casts, computes or date functions, is
    promoted to Date32/DateTime64, which come out as true DATE/TIMESTAMP. To apply to every
    FINAL SQL (preview, run, cache): the sources read from parquet are Date32/DateTime64
    already."""
    repls = []
    for name, t in ctx.schema_of(sql):
        base = _ch_base_type(t)
        if base == "Date":
            repls.append(f"toDate32({_qi(name)}) AS {_qi(name)}")
        elif base == "DateTime" or base.startswith("DateTime("):
            repls.append(f"toDateTime64({_qi(name)}, 0) AS {_qi(name)}")
    if not repls:
        return sql
    return f"SELECT * REPLACE ({', '.join(repls)}) FROM {_sub(sql)}"


def _ch_base_type(t: str) -> str:
    """Removes the Nullable(...) / LowCardinality(...) wrappers."""
    t = t.strip()
    for w in ("Nullable(", "LowCardinality("):
        while t.startswith(w) and t.endswith(")"):
            t = t[len(w):-1].strip()
    return t


def unpivot_value_type(types: list[str]) -> str:
    """The unpivoted value's supertype (the same rule as Polars/DuckDB): all integers →
    Int64; all numeric → Float64; all of one type → that one; otherwise String."""
    bases = [_ch_base_type(t) for t in types]
    if all(b in _CH_INTS for b in bases):
        return "Int64"
    if all(b in _CH_INTS or b in _CH_FLOATS or b.startswith("Decimal") for b in bases):
        return "Float64"
    if len(set(bases)) == 1:
        return bases[0]
    return "String"


@_register("unpivot")
def op_unpivot(sql, params, ctx):
    on = params.get("on")
    index = params.get("index") or []
    var = params.get("variable_name") or "variable"
    val = params.get("value_name") or "value"
    schema = dict(ctx.schema_of(sql))  # name → ClickHouse type
    allcols = list(schema)
    melt = on if on else [c for c in allcols if c not in set(index)]
    if not melt:
        raise EngineError("unpivot: no columns to unpivot")
    missing = [c for c in melt if c not in schema]
    if missing:
        raise EngineError(f"unpivot: columns not found: {', '.join(missing)}")
    # as Polars: ONLY the index columns stay (the other columns not unpivoted are lost)
    keep = [c for c in allcols if c in set(index)]
    keep_sql = "".join(f"{_qi(c)}, " for c in keep)
    # arrayJoin over tuples (name, value at the common supertype): one row per column
    vtype = unpivot_value_type([schema[c] for c in melt])

    def _val(c: str) -> str:
        if vtype == "String" and _ch_base_type(schema[c]) in _CH_FLOATS:
            # ClickHouse prints 7.0 as "7": aligned to Polars/DuckDB ("7.0")
            q = _qi(c)
            return (f"if({q} = trunc({q}) AND abs({q}) < 1e15, "
                    f"concat(toString(toInt64({q})), '.0'), toString({q}))")
        return f"CAST({_qi(c)} AS Nullable({vtype}))"

    tuples = ", ".join(f"({_lit(c)}, {_val(c)})" for c in melt)
    base = _sub(sql)
    return (
        f"SELECT {keep_sql}tup.1 AS {_qi(var)}, tup.2 AS {_qi(val)} "
        f"FROM {base} ARRAY JOIN [{tuples}] AS tup"
    )


# ── statistics: one operation per hypothesis test (`stat_` + the test's id) ────
# The aggregates are queries ClickHouse runs on the chain so far (`ctx.rows`: at most a row
# per group comes back); the output is the small table of the results, written as a
# `values(…)` of literals, so the chain stays one SELECT. See app/engine/stats; the
# operations are those of its catalogue.
def _stat_operation(test: str) -> ChdbOpFn:
    def op(sql, params, ctx):
        # the grouping column without its -0.0, which ClickHouse would hold a group apart
        group = params.get("group")
        base = _zero_signless(sql, [group], ctx) if isinstance(group, str) and group else sql
        source = SqlStatSource("clickhouse", ctx.rows, _qi, _lit, base, ctx.schema_of(sql))
        return values_sql("clickhouse", run_hypothesis_test(source, test, params, ctx.engine_name), _lit)

    return op


for _name, _test in stat_operations().items():
    _register(_name)(_stat_operation(_test))
