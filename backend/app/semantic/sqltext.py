"""The text of a model's formulas, in the SQL of each engine.

A model's formulas are the report language (`app/reports/expressions.py`). The report
translator (`app/reports/sql.py`, `Translator`) writes them as DuckDB's SQL, with the
interpreter's semantics to the letter; here it is used again for the arithmetic, the
comparisons, IF/IFS/COALESCE, the casts, NULLs and the division by zero (NULL, never an
infinity), and a few functions are written again in the ways every engine reads the same:

- what the report translator leaves to Python (UPPER, LOWER, a number or a date shown as
  text) is either written in SQL (UPPER, LOWER) or left out of a model (a decimal number, a
  date or a date-time joined to a text: `TEXT`, `&`, `CONCAT` take texts, whole numbers and
  conditions);
- what only DuckDB has (`signbit`, `isfinite`, `to_months`, `isodow`, `error`, `contains`) is
  written with what every engine has (an interval, a comparison, a subtraction of dates).

ClickHouse (and chDB) read the DuckDB text through sqlglot; BigQuery's engine does the same
itself when it runs a `compute` (`bigquery_ops.to_bigquery_expr`), so for it the text is
DuckDB's too. The closed list of functions a model may use is `FUNCTIONS`: each one has a
test that gives the same value on DuckDB, chDB and ClickHouse (tests/test_semantic_parity.py).

What differs from a report on purpose:

- `ROUND(x, n)` rounds half away from zero the decimal that is written (the shortest one
  that reads back as the double: 0.285 is 0.29 at two places), after reading it at 9 decimal
  places, the scale BigQuery's NUMERIC has; so does a report, which does not stop at 9.
  `n` is a constant from 0 to 9.
- `TRIM` removes the spaces at both ends (a spreadsheet's TRIM), not tabs or line breaks.
- `UPPER` and `LOWER` are the engine's own case mapping (ß stays ß), not Python's.
- `TODAY()` is the day the question was compiled, written as a constant.

`CONTEXT_FUNCTIONS` (`TOTAL`, `PERCENT`, `UNFILTERED`, `RUNNING`, `PREVIOUS`, `PREVIOUSYEAR`, `YTD`) are the closed list of what a measure may call
that looks outside its cell: they are not SQL of a row and are not in `FUNCTIONS`; the compiler cuts them out of the measure
and computes each with a branch of the chain (compile.py) or, for the two `WINDOW_FUNCTIONS`, with a window over the grouped
rows. `PERCENT`, `RUNNING` and `PREVIOUS` are no longer in `REFUSED`: they mean in a model what they mean in a report, over
the cells of the answer in their order.

The second half of the module (`window_sum`, `previous_value`, `key_is_null`, `key_or_constant`) is the fixed text of
the pieces the measures that look outside their cell are built from (docs/specs/semantic-measures-context.md): a window
over the already grouped rows, and the helper columns that make a join of grouped rows null-safe. Each text is
DuckDB's, goes through `for_engine` like every formula, passes the guard of the compute expressions (a window over the
row's own frame reads no table), and has a test that gives the same cells on DuckDB, chDB and ClickHouse
(tests/test_semantic_windows_probe.py) and parses as BigQuery's SQL.
"""
from __future__ import annotations

from datetime import date, datetime
from functools import lru_cache
from typing import Any

from app.core.engine_names import engine_family
from app.reports import expressions as ex
from app.reports import formats
from app.reports import sql as rsql
from app.reports.sql import BOOL, DATE, DATETIME, FLOAT, INT, NULL, TEXT, Sql, Untranslatable, lit

# the closed list of functions of a model's formulas (docs/specs/semantic-models.md, «Compiling»),
# the aggregates apart (they are compiled by the model, not written as SQL of a row)
SCALAR_FUNCTIONS = frozenset({
    "IF", "IFS", "ISNULL", "COALESCE", "ROUND", "ABS", "FLOOR", "CEILING", "POWER",
    "UPPER", "LOWER", "LEFT", "RIGHT", "MID", "LEN", "TRIM", "REPLACE", "CONTAINS", "STARTSWITH", "TEXT",
    "CONCAT", "DATE", "YEAR", "MONTH", "DAY", "WEEKDAY", "DATEADD", "DATEDIFF", "TODAY",
})
AGGREGATE_FUNCTIONS = frozenset({"SUM", "AVG", "MIN", "MAX", "COUNT", "COUNTDISTINCT", "SUMIF", "COUNTIF"})
FUNCTIONS = SCALAR_FUNCTIONS | AGGREGATE_FUNCTIONS
# The «context functions»: measures that look outside their cell (docs/specs/semantic-measures-context.md). They are
# neither scalar nor aggregate and are not written as SQL of a row: `formulas.cut_context` cuts them out of a measure, the
# question's compiler computes each one with a branch of the chain. name → (fewest, most arguments): the first is a
# measure, the others the quoted names of attributes of the model (PREVIOUSYEAR and YTD: at most one, a date attribute). PERCENT,
# RUNNING and PREVIOUS have the reports' names and meanings; TOTAL, UNFILTERED, PREVIOUSYEAR and YTD are the model's own (a report
# refuses them: `expressions.MODEL_ONLY`).
CONTEXT_FUNCTIONS: dict[str, tuple[int, int | None]] = {"TOTAL": (1, None), "PERCENT": (1, None), "UNFILTERED": (1, None),
                                                          "RUNNING": (1, None), "PREVIOUS": (1, None),
                                                          "PREVIOUSYEAR": (1, 2), "YTD": (1, 2)}
# of them, those that are worked out over the rows of the answer in their order (a window over the grouped rows) and not
# by a branch of the chain: `RUNNING` accumulates the parts of its measure, `PREVIOUS` is its value on the row above
WINDOW_FUNCTIONS = frozenset({"RUNNING", "PREVIOUS"})
# what the report language has and a model refuses, each with the reason a person is told
REFUSED = {
    "FIRST": "a model has no row order", "LAST": "a model has no row order",
    "ROWNUMBER": "a model has no rows to number", "LOOKUP": "join the table in the model instead",
    "PAGE": "a model has no pages", "PAGES": "a model has no pages", "REPORT": "a model is no report",
    "PARAM": "a model has no parameters", "NOW": "use TODAY()", "FORMAT": "a model gives numbers: format them in the measure's format",
}

SCALE = 9  # the decimal places ROUND reads a number at (BigQuery's NUMERIC)
_MAX_ROUND = SCALE
_EPOCH_MONDAY = "DATE '1970-01-05'"  # a Monday


def _unsupported(what: str) -> Untranslatable:
    return Untranslatable(what)


# the dialect each engine's guard of compute expressions reads the text in (bigquery's is DuckDB's text)
_GUARD_DIALECT = {"duckdb": "duckdb", "bigquery": "duckdb", "clickhouse": "clickhouse", "chdb": "clickhouse"}


@lru_cache(maxsize=4096)  # pure on two strings: the same formulas are checked at every question
def refused_by_the_guard(text: str) -> str | None:
    """The engine whose guard of compute expressions (app/engine/expressions.py) would refuse this text, as that
    engine receives it; None when all four take it. The check and the question say the same thing as the engine."""
    from app.engine.expressions import forbidden_expression

    for engine, dialect in _GUARD_DIALECT.items():
        if forbidden_expression(for_engine(text, engine), dialect):
            return engine
    return None


def refuse_backslash(name: str) -> None:
    """A name with a backslash is written by sqlglot into ClickHouse's text without doubling it, and ClickHouse reads
    `\\"` as an escaped quote: the name is refused, in the check and in the question, instead of failing there."""
    if "\\" in name:
        raise Untranslatable(f"the name «{name}» has a backslash, which a model cannot use in a name (rename the column)")


class ModelTranslator(rsql.Translator):
    """The report translator with the functions of the closed list written for every engine."""

    def translate(self, node: ex.Node) -> Sql:
        if isinstance(node, ex.Field):
            refuse_backslash(node.name)
        return super().translate(node)

    _depth = 0

    def __call__(self, node: ex.Node) -> Sql:
        # the translator calls itself for every part of the formula: the guard reads the whole text once, at the
        # outermost call (it holds every part's text), not again at every level, which grew as the square of the formula
        self._depth += 1
        try:
            out = super().__call__(node)
        finally:
            self._depth -= 1
        if self._depth:
            return out
        engine = refused_by_the_guard(out.text)
        if engine:
            raise _unsupported(f"the {engine} engine would refuse its text (no subqueries, tables or functions that read "
                               "outside the row, and no «;» outside a text)")
        return out

    def call(self, node: ex.Call) -> Sql:
        handler = _HANDLERS.get(node.name)
        return handler(self, node) if handler else super().call(node)

    # ── texts ──
    def _case(self, node: ex.Call) -> Sql:
        t = self(node.args[0])
        if t.kind == NULL:
            return lit(None)
        return Sql(f"{node.name.lower()}({self.texts(t).text})", TEXT)

    def _date(self, node: ex.Call) -> Sql:
        """DATE(y, m, d) as the first of the month moved by the days: make_date is DuckDB's only, and the days
        are validated (a 30th of February is NULL) before the move, so no month ever clamps a day."""
        y, m, d = (self.whole(self(a)) for a in node.args)
        leap = f"({y} % 4 = 0 AND ({y} % 100 <> 0 OR {y} % 400 = 0))"
        last = (f"(CASE WHEN {m} = 2 THEN (CASE WHEN {leap} THEN 29 ELSE 28 END) "
                f"WHEN {m} IN (4, 6, 9, 11) THEN 30 ELSE 31 END)")
        valid = f"({y} BETWEEN {FIRST_YEAR} AND {LAST_YEAR} AND {m} BETWEEN 1 AND 12 AND {d} >= 1 AND {d} <= {last})"
        first = self._interval(Sql("DATE '2000-01-01'", DATE), f"(({y}) - 2000) * 12 + (({m}) - 1)", "MONTH")
        moved = self._interval(first, f"({d}) - 1", "DAY")
        return Sql(f"(CASE WHEN {valid} THEN {moved.text} END)", DATE)

    def _left(self, node: ex.Call) -> Sql:
        t, n = self(node.args[0]), self(node.args[1])
        if NULL in (t.kind, n.kind):
            return lit(None)
        return Sql(f"substring({self.texts(t).text}, 1, {rsql._at_least(self.whole(n), 0)})", TEXT)

    def _right(self, node: ex.Call) -> Sql:
        t, n = self(node.args[0]), self(node.args[1])
        if NULL in (t.kind, n.kind):
            return lit(None)
        x, k = self.texts(t).text, rsql._at_least(self.whole(n), 0)
        start = f"(length({x}) - {k} + 1)"
        return Sql(f"substring({x}, (CASE WHEN {start} < 1 THEN 1 ELSE {start} END))", TEXT)

    def _contains(self, node: ex.Call) -> Sql:
        t, part = self(node.args[0]), self(node.args[1])
        if NULL in (t.kind, part.kind):
            return lit(None)
        return Sql(f"(strpos({self.texts(t).text}, {self.texts(part).text}) > 0)", BOOL)

    def _trim(self, node: ex.Call) -> Sql:
        t = self(node.args[0])
        return lit(None) if t.kind == NULL else Sql(f"trim({self.texts(t).text})", TEXT)

    def shown(self, s: Sql, pattern: str | None) -> str:
        raise _unsupported("a decimal number, a date or a date-time is written as text by the report's formats, "
                           "which a model does not have: join texts, whole numbers and conditions")

    # ── numbers ──
    def round(self, node: ex.Call, args: list[Sql]) -> Sql:
        x = self.number(args[0])
        try:
            n = int(self.constant_of(node.args[1])) if len(args) > 1 else 0
        except (TypeError, ValueError, OverflowError):
            raise _unsupported("ROUND to a number of decimals that is not a number") from None
        if not 0 <= n <= _MAX_ROUND:
            raise _unsupported(f"ROUND to {n} decimals: a model rounds to 0 up to {_MAX_ROUND}")
        if x.kind == INT:
            return x if n == 0 else Sql(f"CAST({x.text} AS DOUBLE)", FLOAT)
        v = f"CAST({x.text} AS DOUBLE)"
        # the decimal that is written, half away from zero: past 1e15 a double is a whole number already
        rounded = f"round(CAST(CAST({v} AS VARCHAR) AS DECIMAL(38, {SCALE})), {n})"
        if n == 0:
            return Sql(f"(CASE WHEN abs({v}) < 1e15 THEN CAST({rounded} AS BIGINT) ELSE CAST({v} AS BIGINT) END)", INT)
        return Sql(f"(CASE WHEN abs({v}) < 1e15 THEN CAST({rounded} AS DOUBLE) ELSE {v} END)", FLOAT)

    def power(self, node: ex.Call, args: list[Sql]) -> Sql:
        a, b = self.number(args[0]), self.number(args[1])
        if a.kind == INT and b.kind == INT:
            return super().power(node, args)
        x, y = f"CAST({a.text} AS DOUBLE)", f"CAST({b.text} AS DOUBLE)"
        # NULL where the result is not a finite number (overflow, 0 to a negative power, a negative number to a
        # fraction). BigQuery's POW RAISES an error on those instead of giving NULL, so the arguments are guarded
        # BEFORE it is called, with arithmetic every engine writes alike: ln(DBL_MAX) is 709.78.
        return Sql(f"(CASE WHEN {x} = 0 THEN (CASE WHEN {y} > 0 THEN 0.0 WHEN {y} = 0 THEN 1.0 END) "
                   f"WHEN {x} < 0 AND {y} <> floor({y}) THEN NULL "
                   f"WHEN {y} * ln(abs({x})) > 709.78 THEN NULL "
                   f"ELSE pow({x}, {y}) END)", FLOAT)

    # ── dates ──
    def _weekday(self, node: ex.Call) -> Sql:
        d = self(node.args[0])
        if d.kind == NULL:
            return lit(None)
        if d.kind not in rsql.DATES:
            raise _unsupported(f"WEEKDAY of a {d.kind}")
        days = f"datediff('day', {_EPOCH_MONDAY}, CAST({d.text} AS DATE))"  # days since a Monday
        return Sql(f"CAST((({days} % 7) + 7) % 7 + 1 AS BIGINT)", INT)

    def dates(self, op: str, a: Sql, b: Sql) -> Sql:
        if op == "-" and a.kind in rsql.DATES and b.kind in rsql.DATES:
            if DATETIME in (a.kind, b.kind):
                raise _unsupported("the difference of two date-times: take their dates first, DATE(YEAR(x), MONTH(x), DAY(x))")
            # a subtraction of dates is an interval on BigQuery: the days between them are asked for as such
            return Sql(f"datediff('day', {b.text}, {a.text})", INT)
        return super().dates(op, a, b)

    def move_days(self, d: Sql, n: Sql, negate: bool) -> Sql:
        if n.kind == INT:
            days = n.text
        elif n.kind == FLOAT and d.kind == DATE:
            days = f"CAST(floor({n.text}) AS BIGINT)"
        else:
            raise _unsupported("a date-time moved by a fraction of a day")
        if negate:
            days = f"(-{days})"
        return self._interval(d, days, "DAY")

    @staticmethod
    def _interval(d: Sql, n: str, unit: str) -> Sql:
        moved = f"{d.text} + INTERVAL ({n}) {unit}"
        return Sql(f"CAST({moved} AS DATE)", DATE) if d.kind == DATE else Sql(f"({moved})", DATETIME)

    def date_function(self, name: str, node: ex.Call, args: list[Sql]) -> Sql:
        if name != "DATEADD":
            unit = self.constant_of(node.args[0])
            if unit in ("d", "w") and DATETIME in (args[1].kind, args[2].kind):
                # the days between two instants are microseconds over a day's, which no two engines count alike
                raise _unsupported("DATEDIFF in days or weeks of date-times: take their dates first, "
                                   "DATE(YEAR(x), MONTH(x), DAY(x))")
            a, b = args[1], args[2]
            if unit in ("d", "w") and a.kind == DATE and b.kind == DATE:
                days = f"datediff('day', {a.text}, {b.text})"
                return Sql(days, INT) if unit == "d" else Sql(f"CAST(trunc({days} / 7.0) AS BIGINT)", INT)
            return super().date_function(name, node, args)
        unit = self.constant_of(node.args[0])
        if unit not in ("d", "w", "m", "y"):
            raise _unsupported("a unit of dates that is not d, w, m or y")
        if any(a.kind == NULL for a in args[1:]):
            return lit(None)
        n, d = self.whole(args[1]), args[2]
        if d.kind not in rsql.DATES:
            raise _unsupported("DATEADD of a value that is not a date")
        count, sql_unit = {"d": (n, "DAY"), "w": (f"({n}) * 7", "DAY"), "m": (n, "MONTH"), "y": (f"({n}) * 12", "MONTH")}[unit]
        return self._interval(d, count, sql_unit)


def _handler(fn: str):
    return lambda self, node: getattr(self, fn)(node)


_HANDLERS = {
    "UPPER": _handler("_case"), "LOWER": _handler("_case"), "LEFT": _handler("_left"), "RIGHT": _handler("_right"),
    "CONTAINS": _handler("_contains"), "DATE": _handler("_date"), "TRIM": _handler("_trim"), "WEEKDAY": _handler("_weekday"),
}


def kind_of_dtype(dtype: str | None) -> str | None:
    """The translator's kind of a column from the engine's name of its type; None when a model
    cannot use it (a list, a struct, a binary)."""
    d = (dtype or "").lower()
    t = ex.field_type(d)
    if t == ex.NUM:
        return INT if d.startswith(("int", "uint", "bigint", "smallint", "tinyint", "hugeint")) else FLOAT
    return {ex.TEXT: TEXT, ex.DATE: DATE, ex.DATETIME: DATETIME, ex.BOOL: BOOL}.get(t)


def translator(cols: dict[str, rsql.Col], now: datetime) -> ModelTranslator:
    """A translator over the columns `cols` (formula name → column); the parts that do not
    change from row to row (a number, a text, TODAY()) are worked out by the interpreter."""
    loc = formats.locale("en")
    evaluate = ex.Evaluator()
    ctx = ex.Context(loc=loc, now=now)

    def constant(node: ex.Node) -> Any:
        value = evaluate(node, ctx)
        # a date the engines do not all hold is NULL here as DATE(y, m, d) is NULL for it, whatever worked it out
        if isinstance(value, date) and not FIRST_YEAR <= value.year <= LAST_YEAR:
            return None
        return value

    return ModelTranslator(cols, loc, constant, None)


# What ClickHouse can hold of a date: Date32 is 1900-01-01 to 2299-12-31 (its plain Date is 1970 to 2149, and
# wraps in silence outside). DATE(y, m, d) is NULL outside the years every engine holds, the same on all of them.
FIRST_YEAR, LAST_YEAR = 1900, 2299


def _wide_dates(tree):
    """The types of a CAST written for ClickHouse: DATE as Date32 and a timestamp as DateTime64(6), as sqlglot
    writes the narrow Date and DateTime, which give a wrong value (no error) for a date out of their range."""
    from sqlglot import exp

    T = exp.DataType.Type
    for node in list(tree.find_all(exp.DataType)):
        if node.this == T.DATE:
            node.set("this", T.DATE32)
        elif node.this in (T.TIMESTAMP, T.TIMESTAMPNTZ, T.DATETIME, T.TIMESTAMPTZ):
            node.set("this", T.DATETIME64)
            node.set("expressions", [exp.DataTypeParam(this=exp.Literal.number(6))])
    return tree


@lru_cache(maxsize=4096)  # pure on two strings (the text is a str: an immutable key)
def for_engine(text: str, engine: str) -> str:
    """DuckDB's text for the engine that runs it: ClickHouse (and chDB) read it through
    sqlglot, with the wide date types; DuckDB and BigQuery take it as it is (BigQuery's engine
    transports it itself)."""
    if engine_family(engine) in ("clickhouse", "chdb"):
        import sqlglot

        tree = _wide_dates(sqlglot.parse_one(f"SELECT {text}", read="duckdb"))
        return tree.sql(dialect="clickhouse")[len("SELECT "):]
    return text


# ── the texts of the windows and of the null-safe keys (the probe of tests/test_semantic_windows_probe.py) ──
# A window runs on rows that are already grouped: its order is the question's own order, the attributes ascending
# after it, NULLs last (a flag key, see `_window`), which is what makes it unique (no tie is broken by the engine). The frame is always written.
def _window(partition: list[str], order: list[tuple[str, bool]], frame: str) -> str:
    parts = []
    if partition:
        parts.append("PARTITION BY " + ", ".join(rsql.quote(c) for c in partition))
    if order:
        # NULLs last, written as a key of its own: BigQuery's text (sqlglot) drops `NULLS LAST` from the window of an aggregate
        # and its ASC puts NULLs first; the flag says the same on the four engines
        parts.append("ORDER BY " + ", ".join(
            f"CASE WHEN {rsql.quote(c)} IS NULL THEN 1 ELSE 0 END ASC, {rsql.quote(c)} {'DESC' if desc else 'ASC'}" for c, desc in order))
    return f"OVER ({' '.join([*parts, frame])})"


CUMULATIVE_FRAME = "ROWS BETWEEN UNBOUNDED PRECEDING AND CURRENT ROW"
ROW_BEFORE_FRAME = "ROWS BETWEEN 1 PRECEDING AND 1 PRECEDING"
# the type an aggregate gives on every engine (compile.py `_agg_kind`): a sum of whole numbers is whole (the
# engines widen it: HUGEINT, Int128, a decimal), of anything else a double
_SUM_TYPE = {INT: "BIGINT", FLOAT: "DOUBLE"}


def window_sum(column: str, kind: str, partition: list[str], order: list[tuple[str, bool]]) -> str:
    """The cumulative sum of a column of the grouped rows, from the first of its partition to this row, cast to the
    type of the engines' own aggregate. A frame of NULLs only is NULL (never 0), as the sum of a group is."""
    over = _window(partition, order, CUMULATIVE_FRAME)
    return f"CAST(SUM({rsql.quote(column)}) {over} AS {_SUM_TYPE[kind]})"


def window_extreme(func: str, column: str, partition: list[str], order: list[tuple[str, bool]]) -> str:
    """The cumulative minimum or maximum (`func`: MIN or MAX); the column's own type, so no cast."""
    if func not in ("MIN", "MAX"):
        raise ValueError(func)
    return f"{func}({rsql.quote(column)}) {_window(partition, order, CUMULATIVE_FRAME)}"


CAST_TYPE = {INT: "BIGINT", FLOAT: "DOUBLE", TEXT: "VARCHAR", BOOL: "BOOLEAN", DATE: "DATE", DATETIME: "TIMESTAMP"}


def previous_value(column: str, kind: str, partition: list[str], order: list[tuple[str, bool]]) -> str:
    """The value of the column on the row before in the partition, NULL on the first. `first_value` over a frame of
    that one row: a SUM of it is 0 on ClickHouse for an empty frame, and `LAG` is not written alike by every engine.
    The column is cast to its own kind first: on ClickHouse an empty frame of a column that cannot be NULL (a count)
    gives 0 or '', and the cast makes it Nullable, so that the first row has NULL on every engine."""
    return f"first_value(CAST({rsql.quote(column)} AS {CAST_TYPE[kind]})) {_window(partition, order, ROW_BEFORE_FRAME)}"


# the constant that stands for a NULL key in a join, by the kind of the key (the flag next to it tells them apart)
_NULL_KEY = {INT: "0", FLOAT: "0.0", TEXT: "''", BOOL: "false", DATE: "DATE '1900-01-01'", DATETIME: "TIMESTAMP '1900-01-01 00:00:00'"}


def key_is_null(column: str) -> str:
    """1 when the key is NULL, else 0: a helper column of a join on keys that can be NULL (a SQL join never matches
    NULLs, a `GROUP BY` puts them in one group)."""
    return f"CASE WHEN {rsql.quote(column)} IS NULL THEN 1 ELSE 0 END"


def key_or_constant(column: str, kind: str) -> str:
    """The key with NULL replaced by a typed constant: joined on together with `key_is_null`, so that a real 0 or an
    empty text is not taken for a NULL."""
    if kind not in _NULL_KEY:
        raise ValueError(f"no constant for a key of kind {kind}")
    return f"COALESCE({rsql.quote(column)}, {_NULL_KEY[kind]})"
