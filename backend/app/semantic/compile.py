"""A question to a model, compiled into a chain of the flows' own operations.

The chain is what `/tasks/preview` runs and what the engines already agree on: `select` and
`rename` (the tables' columns as `alias.column`), `join` (left, from the facts outwards),
`compute` (calculated attributes, date levels, the arguments of the aggregates), `filter`,
`group_by`, `compute` again (the arithmetic around the aggregates, AFTER the grouping: a ratio
of sums, not an average of ratios), `select`, `sort`, `limit`. Only the text of `compute` is
new: the report language written in the engine's SQL (sqltext.py).

The aggregates are the group_by operation's, which is the engines' cross-engine standard
and the reports' interpreter alike: NULLs are skipped, a sum of NULLs only is NULL, COUNT([x])
counts the values that are not NULL, COUNT() counts the rows, COUNTDISTINCT does not count NULL,
SUMIF(c, x) is the sum of `IF(c, x)` (NULL where c is not true), COUNTIF(c) the count of `IF(c, 1)`.

The measures that look outside their cell (`TOTAL`, `PERCENT`, `UNFILTERED`, `PREVIOUSYEAR`, `YTD`; docs/specs/semantic-measures-context.md) are
computed by BRANCHES of the chain. `formulas.cut_context` takes each call out of the measure, `context.resolve` says for
which grain and which filters it is to be computed (its context), and each distinct context (not the cell's own: that
one is no branch) is the same chain read again: `_aggregate` at the context's grain, with the question's filters less
those the function takes off (the row rules never), the measure's arithmetic computed
on the grouped rows, joined back to the cells by their keys. A group may have NULL for an attribute and a SQL join
never matches NULLs: on both sides each kept key has two helper columns, a flag for NULL and the key with NULL replaced
by a typed constant, and the join is on the pairs (sqltext.key_is_null, key_or_constant); a branch with no kept key is
joined on a constant. A branch never sees `limit` (a share over a truncated answer is a share of the real total), and
at most `context.MAX_CONTEXTS` are made. An aggregate table answers the question only when it covers the main chain and
every branch (aggregates.covers). The columns the arguments of the aggregates are computed into are named by what they
compute (`_arg_column`), so a branch with other aggregates, or the same in another order, never meets a column of the
main with another meaning.

`PREVIOUSYEAR` is a branch too, with the date moved (`_branch`): the filters on the date go back a year as constants, the rows with no
date are left out, the branch is grouped by the question's grain unshifted and its date keys are moved FORWARD a year on the grouped
rows (year + 1, a day a year later with 29 February dropped, a week 364 days), then joined on the null-safe keys; it is never the cell's
own context and `context.resolve` refuses the questions it has no meaning in (no date, two dates, months of every year together).

`YTD` is a branch with no move and a window in it (`_branch`, `_ytd_windows`): the question's filters on the date finer than the year are
widened to the year level or left out (`context.widen_filter`), the rows with no date are left out, the branch is grouped by the question's
own grain and the PARTS of the measure (an average as its sum and its count) are accumulated by windows over the grouped rows, partitioned by
the cell's other keys and the year (the grain's year, `YEAR(…)` of its day or date, or none when the filters fix one year) in the order of the
date's levels; the measure's arithmetic then runs over the accumulated parts and the result is joined on the null-safe keys. A distinct count and
a semi-additive aggregate are refused as for `RUNNING`; `context.resolve` refuses the questions it has no meaning in (the years alone, a week, no
year to start from, no date, two dates).

`PREVIOUSYEAR(YTD(m))` (`_branch_ytd_before`) is the year to date's branch over the filters moved back a year and then widened, joined IN FULL to the
grid of the question's own cells (their date keys written a year back, the null-safe key pairs named alike on both sides), accumulated over that grid, and
kept only where a cell is: a period with no rows a year ago still carries the year's accumulation, and one only the year before had is no cell.

`RUNNING` and `PREVIOUS` make no branch and read nothing more: they are WINDOW COLUMNS, `compute`s over the grouped rows (after the
`group_by` and the branches' joins, before `sort` and `limit`) in the order of the answer: the question's sort, then its
attributes ascending, NULLs last, an order that is unique (`_windows`). A window restarts at the group the call names, or at the
parent of the cell (`context.partition`), and always at each combination of a pivot's columns. `RUNNING(m)` accumulates the PARTS
of `m` (an average is its sum and its count, as `_from_parts` has it for an aggregate table), each by one window, and the
arithmetic of `m` is computed over the accumulated parts; `PREVIOUS(m)` is the first value of the frame of the one row before,
over the finished value of `m`. A distinct count and a semi-additive measure cannot be accumulated and are refused, naming the
measure; a question cannot sort by a measure that uses a window (the window runs in the sort's order); at most
`context.MAX_WINDOWS` window columns are made. The measures that use no window are computed first (they are the sort keys),
then the windows, then the measures that use one. A `limit` cuts the end of the order, so every row shown has its complete value.

A live chain also NARROWS THE FACTS before the joins (`_Build.prefilters`, with the filters it was given, so a branch has its own): a filter or a
row rule on a plain column of a dimension (or on a date level of it) that drops the NULLs makes a SEMI-JOIN to it on ClickHouse, and a filter on the facts' own date's year, day, or month or quarter of a year `=` adds a RANGE of dates. They only add what the filters,
which stay in the chain as they were, imply: a filter that lets a NULL through (`is_null`), one on a calculated attribute, one beyond a bridge,
is left alone.

The seam for the measures that look outside their cell (docs/specs/semantic-measures-context.md): the question's own
chain is `_aggregate(b, grain, filters, aggregates)`, which takes the grain (the columns grouped by), the filters (pairs
of the filter's operation and the bridge it lives beyond, `_Build.make_filter`) and the aggregates, and gives back the
operations from the source to the grouped rows (the semi-additive branches and their union included). The main
question calls it with the grain and the filters it holds; a branch (a grain or filters of its own, over the same
tables) will call it again with others, and `_Build` keeps the lists of the main as they are. The texts of the windows
and of the null-safe join keys that the branches use are those of sqltext.py.
"""
from __future__ import annotations

from dataclasses import dataclass, field
import copy
import json
import math
import re
from datetime import date, datetime, timedelta
from decimal import Decimal
from typing import Any

from app.reports import expressions as ex
from app.reports import sql as rsql
from app.semantic import aggregates as semagg
from app.semantic import check as semcheck
from app.semantic import context as semcontext
from app.semantic import formulas, sqltext
from app.semantic.layout import layout as wide_layout
from app.semantic.model import DATE_LEVELS, TAKES, Model, ModelError, NameGone, NoRowsVisible, Schema

MAX_LIMIT = 10_000
DEFAULT_LIMIT = 1000
MAX_FILTER_VALUES = 1000
ENGINES = ("duckdb", "chdb", "clickhouse", "bigquery")
ONE, ALL, NOTHING = "__tab_one", "__tab_all", "__tab_n"
HIT, ANY, OK, HKEY = "__tab_hit_", "__tab_any_", "__tab_ok_", "__tab_hk_"  # per bridge: see `_Build.bridge_join`
NF, NV, NJ = "__tab_nf", "__tab_nv", "__tab_nj"  # the main's null-safe join keys: the flag, the key or a constant, the constant
NK = "__tab_sk"  # the smallest key of the group an attribute is ordered by (`sort_by`), one column for each key
# A live chain narrows the facts BEFORE the joins (`_Build.prefilters`): a semi-join for each dimension a filter drops the NULLs of,
# and a range on the facts' own date for a filter on one of its levels. Both only ever add a condition the filters already imply
# (they stay in the chain as they were), so an answer is the same with it off; off is for the tests that compare the two.
PREFILTER = True
# the operators of a filter that are never true of a NULL (`is_null` is the one that is; everything the filter keeps of a NULL is left alone)
SEMI_ENGINES = ("chdb", "clickhouse")  # the engines that get the semi-joins (`_Build.prefilters`)
_DROPS_NULL = frozenset({"eq", "ne", "lt", "le", "gt", "ge", "in", "not_in", "between", "is_not_null"})
# A filter copied into a semi-join is written twice in the query's text, and a row rule may hold up to 10,000 values: past this
# many characters of values the filter is left out of the semi-join, so the text never doubles towards the server's
# `max_query_size` (256 KiB by default) for a question that fit before.
SEMI_MAX_VALUES_TEXT = 4000
# The most bytes of SQL a question may be on ClickHouse and chDB: it is what `max_query_size` is raised to for a question's read
# (the server's own default is 256 KiB, and the row rules' values, up to 10,000 of them, are written in every branch of the
# chain). The chain's text (the filters, the rules' values and what is built from them) may take half of it: a question past
# that is refused here, with its own message, instead of a syntax error from the server.
MAX_QUERY_SIZE = 8 * 1024 * 1024
MAX_FILTER_TEXT = MAX_QUERY_SIZE // 2

OPERATORS = {"=": "eq", "!=": "ne", "<": "lt", "<=": "le", ">": "gt", ">=": "ge", "in": "in", "not_in": "not_in",
             "between": "between", "is_null": "is_null", "not_null": "is_not_null"}
_NO_VALUE = ("is_null", "not_null")
_LIST = ("in", "not_in")
_KIND_NAME = {rsql.INT: "int", rsql.FLOAT: "float", rsql.NUM: "float", rsql.TEXT: "text", rsql.BOOL: "bool",
              rsql.DATE: "date", rsql.DATETIME: "datetime"}


def check_engine(engine: str | None) -> str:
    name = (engine or "duckdb").lower()
    if name == "polars":
        raise ModelError("A semantic model needs another engine than Polars: choose DuckDB, ClickHouse (chDB or a server) or BigQuery")
    if name not in ENGINES:
        raise ModelError(f"A semantic model cannot run on «{name}»: choose DuckDB, ClickHouse (chDB or a server) or BigQuery")
    return name


def kind_name(kind: str) -> str:
    return _KIND_NAME.get(kind, "text")


@dataclass
class RuleValues:
    """What a row rule lets the asker see: every value (`star`), or these values. No value at all is
    not a case of a chain: the question has no rows to read (service.py)."""

    star: bool = False
    values: list[Any] = field(default_factory=list)


@dataclass
class Column:
    name: str
    kind: str
    format: str = ""

    def to_json(self) -> dict:
        return {"name": self.name, "kind": self.kind, "format": self.format}


@dataclass
class Plan:
    bucket: str
    input_key: str
    operations: list[dict]
    columns: list[Column]
    tables: list[str]  # the aliases read, the facts first
    limit: int | None = None  # the groups asked for (the chain asks one more)
    warnings: list[dict] = field(default_factory=list)
    aggregate: str | None = None  # the aggregate the chain reads, when it does not read the tables
    parts: str | None = None  # of an aggregate's writing: the signature of the parts it holds (aggregates.parts_signature)
    layout: dict | None = None  # of the wide table's writing: its sort order and indexes (layout.py)

    def to_json(self) -> dict:
        return {"bucket": self.bucket, "input_key": self.input_key, "operations": self.operations,
                "columns": [c.to_json() for c in self.columns], "tables": self.tables, "warnings": self.warnings,
                "aggregate": self.aggregate, "parts": self.parts, "layout": self.layout}


@dataclass
class Question:
    measures: list[str]
    attributes: list[str]
    filters: list[dict]
    sort: list[dict]
    limit: int
    # the attributes spread into columns (the pivot is made by the service, from the answer at the grain of
    # the attributes and the columns together)
    columns: list[str] = field(default_factory=list)
    # in the long form (below), which of the attributes are the pivot's columns: a share is over the group above the cell
    # in the rows, the columns kept, and a running value runs down the rows once for each column
    across: list[str] = field(default_factory=list)

    def long_form(self, limit: int) -> "Question":
        """The same question with its columns as attributes after the others: the grain the pivot is made from."""
        return Question(self.measures, [*self.attributes, *self.columns], self.filters, self.sort, limit, [], list(self.columns))


def read_question(raw: Any) -> Question:
    if not isinstance(raw, dict):
        raise ModelError("the question must be an object")
    known = {"measures", "attributes", "filters", "sort", "limit", "version", "columns"}
    extra = sorted(set(raw) - known)
    if extra:
        raise ModelError(f"«{extra[0]}» is not a part of a question")

    def names(key: str) -> list[str]:
        v = raw.get(key) or []
        if not isinstance(v, list) or not all(isinstance(x, str) and x for x in v):
            raise ModelError(f"«{key}» is a list of names")
        if len(set(v)) != len(v):
            raise ModelError(f"«{key}» names the same thing twice")
        return v

    measures, attributes, columns = names("measures"), names("attributes"), names("columns")
    if not measures and not attributes and not columns:
        raise ModelError("Ask for at least one measure or one attribute")
    if columns and not measures:
        raise ModelError("Columns spread the values of a measure: ask for at least one measure")
    for c in columns:
        if c in attributes:
            raise ModelError(f"«{c}» cannot be in the rows and in the columns")
    filters = raw.get("filters") or []
    sort = raw.get("sort") or []
    if not isinstance(filters, list) or not all(isinstance(f, dict) for f in filters):
        raise ModelError("«filters» is a list of filters")
    if not isinstance(sort, list) or not all(isinstance(s, dict) for s in sort):
        raise ModelError("«sort» is a list of {by, direction}")
    limit = raw.get("limit", DEFAULT_LIMIT)
    if limit is None:
        limit = DEFAULT_LIMIT
    if isinstance(limit, bool) or not isinstance(limit, int) or not 1 <= limit <= MAX_LIMIT:
        raise ModelError(f"«limit» is a whole number from 1 to {MAX_LIMIT}")
    if columns:
        for srt in sort:
            if srt.get("by") not in attributes:
                raise ModelError(f"with columns the answer is sorted by the attributes of the rows only, not by «{srt.get('by')}»")
    return Question(measures, attributes, filters, sort, limit, columns)


# ── a measure: its aggregates and what is around them ────────────────────────
@dataclass
class MeasurePlan:
    aggregates: list[formulas.Aggregate]
    outer: ex.Node  # the arithmetic, over the aggregates' columns
    outer_sql: rsql.Sql


def _columns_for(fields: dict[str, str]) -> dict[str, rsql.Col]:
    out = {}
    for name, dtype in fields.items():
        kind = sqltext.kind_of_dtype(dtype)
        if kind is not None:
            out[name] = rsql.Col(rsql.quote(name), kind)
    return out


def _agg_kind(func: str, arg_kind: str | None) -> str:
    if func in ("count", "n_unique"):
        return rsql.INT
    if func == "mean":
        return rsql.FLOAT
    arg_kind = rsql.FLOAT if arg_kind == rsql.NUM else arg_kind or rsql.TEXT
    if func == "sum":
        return rsql.INT if arg_kind == rsql.INT else rsql.FLOAT
    return arg_kind


def measure_plan(expanded: ex.Node, fields: dict[str, str], now: datetime | None = None,
                 aggregates: list[formulas.Aggregate] | None = None, index: dict[str, str] | None = None) -> MeasurePlan:
    """An expanded measure split in its aggregates and the formula around them, both written once to
    find what cannot be written for the engines (sqltext.Untranslatable). `aggregates`/`index`: those
    of the question so far, to which this measure's are added."""
    now = now or datetime.now()
    aggs = aggregates if aggregates is not None else []
    first = len(aggs)
    outer = formulas.split(expanded, aggs, index if index is not None else {})
    cols = _columns_for(fields)
    kinds: dict[str, str] = {}
    for a in aggs[first:]:
        arg_kind = None
        if a.arg is not None:
            arg_kind = sqltext.translator(cols, now)(a.arg).kind
        kinds[a.column] = _agg_kind(a.func, arg_kind)
    for a in aggs[:first]:
        kinds.setdefault(a.column, rsql.FLOAT)
    group_cols = {a.column: rsql.Col(rsql.quote(a.column), kinds.get(a.column, rsql.FLOAT)) for a in aggs}
    return MeasurePlan(aggs, outer, sqltext.translator(group_cols, now)(outer))


# ── the builder ──────────────────────────────────────────────────────────────
def _values_text(params: dict) -> int:
    """How many characters the values of a filter take in the query's text, about."""
    return sum(len(str(v)) + 4 for key in ("value", "values") for v in (params.get(key) if isinstance(params.get(key), list)
                                                                      else [params.get(key)]))


class _Build:
    def __init__(self, model: Model, schemas: dict[str, Schema | None], sources: dict[str, dict], engine: str,
                 now: datetime, flat: dict | None):
        self.model, self.schemas, self.sources, self.engine, self.now = model, schemas, sources, engine, now
        self.flat = flat  # the materialized table, if asked: {"bucket", "key", "columns": {name: dtype}}
        self.kinds: dict[str, str] = {}  # the columns the chain has by now → their kind
        self.deps: dict[str, set[str]] = {}  # a computed column → the columns its formula reads (for `scope`)
        self.arg_names: dict[str, str] = {}  # the canonical text of an aggregate's argument → the column that holds it
        self.needs: dict[str, list[str]] = {}  # alias → the columns of its table the chain reads, in order
        self.computes: list[dict] = []  # the first `compute`: attributes, levels, the aggregates' arguments
        self.filters: list[dict] = []
        self.warnings: list[dict] = []
        # the bridge (a `many` join) each computed column and each filter lives beyond, None for the others: what is beyond a
        # bridge is worked out ON ITS SIDE and reduced to distinct rows before the facts are joined to it (`bridge_join`)
        self.col_bridge: dict[str, str | None] = {}
        self.filter_bridge: list[str | None] = []
        # the columns that are NULL wherever one column of a table is: an attribute that is a plain column (name → (alias, column)),
        # and its date levels; and each date level → (the date's column, the level). What `prefilters` may narrow the facts by.
        self.strict: dict[str, tuple[str, str]] = {}
        self.levels: dict[str, tuple[str, str]] = {}
        # the attributes that depend on the moment (`TODAY()`) are worked out for each question, from the columns they read: a table
        # written before this (or by a run of another day) may hold their value of the day it was written, which is never read
        self.volatile = semagg.volatile_attributes(model)
        self.stale: dict[str, dict[str, str]] = {}  # a volatile attribute → its columns of a table written before (name → kind)
        self.frozen: set[str] = set()  # the volatile attributes read from such columns: the table has no column they are worked out from
        if flat is not None:
            for name, dtype in flat["columns"].items():
                k = sqltext.kind_of_dtype(dtype)
                base = name.partition(".")[0]
                # a volatile attribute, or a date level of one that has dates (`Recente.year`); never a column `alias.column` of a
                # table named like it, a column called `day` or `year` included
                va = model.attribute(base) if base in self.volatile else None
                if name in self.volatile or (va is not None and va.dates and name.partition(".")[2] in DATE_LEVELS):
                    if k is not None:
                        self.stale.setdefault(base, {})[name] = k
                    continue
                if k is not None:
                    self.kinds[name] = k

    # the columns of the tables
    def use(self, alias: str, column: str) -> str:
        name = f"{alias}.{column}"
        if self.flat is not None:
            if name not in self.kinds:
                raise ModelError(f"The materialized table has no column «{name}»: run the model again")
            return name
        s = self.schemas.get(alias)
        if s is None or column not in s.columns:
            raise ModelError(f"There is no column «{column}» in table «{alias}»")
        kind = s.kind(column)
        if kind is None:
            raise ModelError(f"The column «{column}» of table «{alias}» is of type {s.columns[column]}, which a model cannot use")
        if column not in self.needs.setdefault(alias, []):
            self.needs[alias].append(column)
        self.kinds[name] = kind
        return name

    def require(self, node: ex.Node) -> None:
        """Every field of the formula is a column the chain has (or can read from a table)."""
        for name in ex.fields_of(node):
            if name in self.kinds:
                continue
            parts = semcheck.split_field(name)
            if parts is None or self.model.table(parts[0]) is None:
                raise ModelError(f"[{name}] is no column of any table of the model")
            self.use(*parts)

    def translate(self, node: ex.Node) -> rsql.Sql:
        self.require(node)
        cols = {n: rsql.Col(rsql.quote(n), k) for n, k in self.kinds.items()}
        try:
            return sqltext.translator(cols, self.now)(node)
        except sqltext.Untranslatable as e:
            raise ModelError(f"A formula cannot be written for {self.engine}: {e}") from None
        except ex.EvalError as e:
            raise ModelError(str(e)) from None

    def compute(self, name: str, node: ex.Node) -> str:
        """A column of the first `compute`; its kind is returned."""
        if name in self.kinds:
            return self.kinds[name]
        bridge = self._bridge_of(name, node)
        s = self.translate(node)
        kind = rsql.FLOAT if s.kind == rsql.NUM else s.kind
        if kind in (rsql.NULL, rsql.LIST) or kind not in _KIND_NAME:
            raise ModelError(f"The formula of «{name}» gives no value (it is always empty)")
        self.computes.append({"name": name, "expr": sqltext.for_engine(s.text, self.engine)})
        self.deps[name] = set(ex.fields_of(node))
        self.kinds[name] = kind
        self.col_bridge[name] = bridge
        return kind

    def _bridge_of(self, name: str, node: ex.Node) -> str | None:
        """The bridge a computed column is beyond: that of the columns its formula reads, which must be all beyond the same
        bridge (it is worked out on the bridge's side) or none of them is."""
        seen: set[str | None] = set()
        for f in ex.fields_of(node):
            if f in self.col_bridge:
                seen.add(self.col_bridge[f])
                continue
            parts = semcheck.split_field(f)
            seen.add(self.model.bridge_of(parts[0]) if parts is not None else None)
        if len(seen) > 1:
            raise ModelError(f"«{name}» reads columns beyond a many-to-many join together with others that are not beyond that same join: "
                             "it is worked out on the side of the bridge, where the facts are not")
        return next(iter(seen)) if seen else None

    # attributes and their date levels
    def attribute(self, name: str) -> str:
        """The name of the column that holds the attribute (or its date level) in the chain."""
        a, level = self.model.level(name)
        if self.flat is not None and a.name in self.volatile and a.name in self.stale and a.name not in self.frozen:
            # a table written before holds the column and not what it is worked out from: the value of the day of the run, until the
            # model is run again
            if not all(f in self.flat["columns"] for f in ex.fields_of(formulas.parse(a.expression))):
                self.kinds.update(self.stale[a.name])
                self.frozen.add(a.name)
        if self.flat is not None and (a.name not in self.volatile or a.name in self.frozen):
            if name in self.kinds:
                return name
            # an aggregate holds a date and not each of its levels: the level is computed from the date
            if level is None or a.name not in self.kinds or self.kinds[a.name] not in (rsql.DATE, rsql.DATETIME):
                if self.model.crosses_many(a.table):
                    raise ModelError(f"«{a.name}» is beyond a many-to-many join, which the materialized table does not hold: "
                                     "a question that uses it reads the model's own tables")
                raise ModelError(f"The materialized table has no column «{name}»: run the model again")
            self.compute(name, formulas.parse(formulas.level_formula(level, a.name, self.kinds[a.name])))
            return name
        if a.name not in self.kinds:
            if a.column:
                node: ex.Node = ex.Field(0, 0, self.use(a.table, a.column))
            else:
                try:
                    node = formulas.parse(a.expression)
                    formulas.scan(node, aggregates=False)
                except formulas.FormulaError as e:
                    raise ModelError(f"attribute «{a.name}»: {e.message}") from None
                route = self.model.path(a.table)
                problem = None if self.flat is not None else semcheck.check_fields(self.model, self.schemas, ex.fields_of(node), route)
                if problem:
                    raise ModelError(f"attribute «{a.name}»: {problem}")
            self.compute(a.name, node)
            if a.column:
                self.strict[a.name] = (a.table, a.column)
        if level is None:
            return a.name
        base_kind = self.kinds[a.name]
        if base_kind not in (rsql.DATE, rsql.DATETIME):
            raise ModelError(f"«{a.name}» is not a date: it has no date levels")
        col = f"{a.name}.{level}"
        if col not in self.kinds:
            self.compute(col, formulas.parse(formulas.level_formula(level, a.name, base_kind)))
            self.levels[col] = (a.name, level)
            if a.name in self.strict:
                self.strict[col] = self.strict[a.name]
        return col

    # the pieces of a question
    def filter(self, f: dict) -> None:
        """A filter of the question, held by the main chain."""
        op, bridge = self.make_filter(f)
        self.filters.append(op)
        self.filter_bridge.append(bridge)

    def make_filter(self, f: dict) -> tuple[dict, str | None]:
        """The operation of a filter and the bridge its attribute lives beyond (None for the others), held by nobody: the
        main question keeps them in `filters`, a branch passes its own list to `chain`."""
        attr = f.get("attribute")
        if not isinstance(attr, str) or not attr:
            raise ModelError("a filter names an attribute")
        op = f.get("op")
        if op not in OPERATORS:
            raise ModelError(f"the filter on «{attr}»: «{op}» is not an operator; use {', '.join(OPERATORS)}")
        col = self.attribute(attr)
        kind = self.kinds[col]
        extra = sorted(set(f) - {"attribute", "op", "value", "values"})
        if extra:
            raise ModelError(f"the filter on «{attr}»: «{extra[0]}» is not a part of a filter")
        values = f.get("values")
        value = f.get("value")
        if op in _NO_VALUE:
            if values or value is not None:
                raise ModelError(f"the filter on «{attr}»: «{op}» takes no value")
            params: dict[str, Any] = {"column": col, "operator": OPERATORS[op]}
        elif op in _LIST or op == "between":
            vals = values if values is not None else value
            if not isinstance(vals, list):
                raise ModelError(f"the filter on «{attr}»: «{op}» takes a list of values")
            if op == "between" and len(vals) != 2:
                raise ModelError(f"the filter on «{attr}»: «between» takes two values, from and to")
            if op != "between" and not 1 <= len(vals) <= MAX_FILTER_VALUES:
                raise ModelError(f"the filter on «{attr}»: «{op}» takes from 1 to {MAX_FILTER_VALUES} values")
            for v in vals:
                self._fit(attr, kind, v)
            params = {"column": col, "operator": OPERATORS[op], "value": list(vals)}
        else:
            if value is None and isinstance(values, list) and len(values) == 1:
                value = values[0]
            elif values not in (None, []):
                raise ModelError(f"the filter on «{attr}»: «{op}» takes one value")
            self._fit(attr, kind, value)
            params = {"column": col, "operator": OPERATORS[op], "value": value}
        return {"type": "filter", "params": params}, self.col_bridge.get(col)

    @staticmethod
    def _fit(attr: str, kind: str, v: Any) -> None:
        """A value of a filter is a number, a text or a condition, the kind of what it is compared with.
        It is written into the query by the engine as a literal, quoted; this is only its type."""
        ok = {rsql.INT: lambda x: isinstance(x, (int, float)) and not isinstance(x, bool),
              rsql.FLOAT: lambda x: isinstance(x, (int, float)) and not isinstance(x, bool),
              rsql.TEXT: lambda x: isinstance(x, str), rsql.DATE: lambda x: _iso(rsql.DATE, x),
              rsql.DATETIME: lambda x: _iso(rsql.DATETIME, x), rsql.BOOL: lambda x: isinstance(x, bool)}[kind]
        if not ok(v) or (isinstance(v, str) and "\x00" in v) or (isinstance(v, float) and v != v):
            what = {rsql.INT: "a number", rsql.FLOAT: "a number", rsql.TEXT: "a text", rsql.BOOL: "true or false",
                    rsql.DATE: "a date, as 2025-01-31", rsql.DATETIME: "a date-time, as 2025-01-31T10:30:00"}[kind]
            raise ModelError(f"the filter on «{attr}» compares it with {v!r}, and it wants {what}")

    def rule(self, i: int, values: RuleValues) -> None:
        made = self.make_rule(i, values)
        if made is not None:
            self.filters.append(made[0])
            self.filter_bridge.append(made[1])

    def make_rule(self, i: int, values: RuleValues) -> tuple[dict, str | None] | None:
        """The filter a row rule makes (as `make_filter`); None for a rule that lets every value through."""
        if values.star:
            return None
        attr = self.model.row_rules[i].attribute
        col = self.attribute(attr)
        kind = self.kinds[col]
        vals, ignored = [], 0
        for v in values.values:
            v = _coerce(kind, v)
            if v is None:
                ignored += 1
                continue
            self._fit(attr, kind, v)
            vals.append(v)
        if ignored:
            self.warnings.append({"code": "permission_values_ignored", "message":
                                  f"{ignored} value(s) of the permissions for «{attr}» are not {kind_name(kind)} values and were left out"})
        if not vals:
            raise NoRowsVisible("no rows visible")
        return {"type": "filter", "params": {"column": col, "operator": "in", "value": vals}}, self.col_bridge.get(col)

    def held_filters(self) -> list[tuple[dict, str | None]]:
        """The filters the main question holds (its own and the row rules'), each with the bridge it lives beyond."""
        return list(zip(self.filters, self.filter_bridge))

    # assembling the chain
    def tables_needed(self) -> list[str]:
        """The tables the chain reads, parents before children: those with a column in `needs` and every
        table on their way to the facts."""
        assert self.model.facts is not None
        wanted = {self.model.facts.alias}
        for alias in self.needs:
            wanted.update(self.model.path(alias))
        order = [self.model.facts.alias]
        remaining = [t for t in self.model.tables if t.alias in wanted]
        while remaining:
            placed = [t for t in remaining if t.join and t.join.from_ in order]
            if not placed:
                raise ModelError("A table of the model does not join from the facts")
            for t in placed:
                order.append(t.alias)
            remaining = [t for t in remaining if t.alias not in order]
        return order

    def source_ops(self, alias: str) -> list[dict]:
        cols = self.needs.get(alias) or []
        s = self.schemas.get(alias)
        if not cols:
            if s is None or not s.columns:
                raise ModelError(f"table «{alias}» has no columns")
            cols = [next(iter(s.columns))]  # the facts' rows are counted by any column
        return [{"type": "select", "params": {"columns": list(cols)}},
                {"type": "rename", "params": {"mapping": {c: f"{alias}.{c}" for c in cols}}}]

    def source_of(self, alias: str) -> dict:
        src = self.sources.get(alias)
        if not isinstance(src, dict) or not src.get("bucket") or not src.get("key"):
            raise ModelError(f"table «{alias}» has no source to read")
        return {"bucket": src["bucket"], "key": src["key"]}

    def scope(self, roots: set[str]) -> tuple[dict[str, list[str]], list[dict]]:
        """What the chain needs to give the columns `roots`: the columns of the tables they come from (through the columns
        that are computed from others) and the computes in between, in the order they were made."""
        seen: set[str] = set()
        stack = list(roots)
        while stack:
            c = stack.pop()
            if c not in seen:
                seen.add(c)
                stack.extend(self.deps.get(c, ()))
        needs = {a: [c for c in cols if f"{a}.{c}" in seen] for a, cols in self.needs.items()}
        return {a: cols for a, cols in needs.items() if cols}, [c for c in self.computes if c["name"] in seen]

    def chain(self, by: list[str] | None = None, filters: list[tuple[dict, str | None]] | None = None,
              roots: set[str] | None = None) -> tuple[str, str, list[dict], list[str]]:
        """`roots`: the columns the chain is wanted for (a branch of the chain, compile.py `_branch`): only the tables they
        come from, the joins on the way to the facts and the computes they need are read. None: all the chain has (the main's)."""
        if roots is None:
            return self._chain(by, filters)
        needs, computes = self.needs, self.computes
        self.needs, self.computes = self.scope(roots)
        try:
            return self._chain(by, filters)
        finally:
            self.needs, self.computes = needs, computes

    def _chain(self, by: list[str] | None = None, filters: list[tuple[dict, str | None]] | None = None) -> tuple[str, str, list[dict], list[str]]:
        """The chain up to the first compute and the filters: the facts, the joins, what is calculated, what is filtered.
        `by`: the columns the question groups by, of which those beyond a bridge are brought by its join.
        `filters`: the filters to apply, each with the bridge it lives beyond; those the main question holds when not
        given. A chain for another grain or other filters is built with the same method and changes nothing the main
        holds (the columns it computes are shared: a column computed once is one column)."""
        assert self.model.facts is not None
        filters = self.held_filters() if filters is None else filters
        if self.flat is not None:
            # one table, no joins: every attribute is a column already; only the aggregates' arguments are computed
            flat_ops = [{"type": "compute", "params": {"columns": self.computes}}] if self.computes else []
            return self.flat["bucket"], self.flat["key"], [*flat_ops, *(f for f, _ in filters)], []
        facts = self.model.facts.alias
        # the key columns of the joins that are made
        for alias in list(self.tables_needed()):
            t = self.model.table(alias)
            if t is not None and t.join is not None:
                for left, right in t.join.on:
                    self.use(t.join.from_, left)
                    self.use(alias, right)
        order = self.tables_needed()
        src = self.source_of(facts)
        ops = self.source_ops(facts)
        if PREFILTER:
            ops.extend(self.prefilters(order, filters))
        for alias in order[1:]:
            t = self.model.table(alias)
            assert t is not None and t.join is not None
            if t.join.many:
                ops.extend(self.bridge_join(alias, order, by or [], filters))
            elif self.model.bridge_of(alias) is None:  # a table beyond a bridge is joined on the bridge's side
                ops.append(self.join_op(alias))
        here = [c for c in self.computes if self.col_bridge.get(c["name"]) is None]
        if here:
            ops.append({"type": "compute", "params": {"columns": here}})
        ops.extend(f for f, b in filters if b is None)
        return src["bucket"], src["key"], ops, order

    def prefilters(self, order: list[str], filters: list[tuple[dict, str | None]]) -> list[dict]:
        """What narrows the facts before they are joined: the operations to put right after the facts. Every part of it is implied
        by a filter that stays in the chain after the joins (which stay LEFT joins), so none of it changes an answer; it only lets
        the engine read and join fewer rows.

        - A SEMI-JOIN, on ClickHouse (the server and chDB) only, for each dimension (a table reached without crossing a `many`
          join) that a filter or a row rule on one of its plain columns, or a date level of it, drops the NULLs of: a fact row
          can pass only if a row of the dimension (through the snowflake's tables, each joined INNER) has a key it matches and
          passes the filter. The filters on the same table are one semi-join. Measured over 5 M facts, cold: 6.9 s to 2.7 s for 2
          regions of 20, 8.2 s to 5.3 s for 11 of 20, 4.1 s to 2.5 s for one segment of 3. Not on DuckDB, where it pays only for a
          filter that keeps one row in ten (-28 %) and costs a third more for one that keeps a third (it joins twice what passes),
          and where INNER joins in place of the LEFT ones change nothing; not on BigQuery (not measured). The joins stay LEFT
          ones everywhere: ClickHouse 24.8 answers a grouping by a constant over no rows with one row when the rows come through
          an INNER join.
        - A RANGE on the facts' own date, on every engine, for a filter on its year, quarter, month or day (`_ranges`)."""
        assert self.model.facts is not None
        facts = self.model.facts.alias
        out: list[dict] = []
        if self.engine in SEMI_ENGINES:
            groups: dict[str, list[dict]] = {}
            for f, bridge in filters:
                p = f["params"]
                owner = self.strict.get(p["column"])
                if bridge is None and owner is not None and owner[0] != facts and p["operator"] in _DROPS_NULL \
                        and _values_text(p) <= SEMI_MAX_VALUES_TEXT:
                    groups.setdefault(owner[0], []).append(f)
            for alias, fops in groups.items():
                way = self._way(alias, order)
                if way is not None:
                    out.append(self._semi_join(way, fops))
        out.extend(self._ranges(facts, filters))
        return out

    def _way(self, alias: str, order: list[str]) -> list[str] | None:
        """The tables from the one the facts join to `alias`, when it is a plain way (no `many` join, every table read)."""
        assert self.model.facts is not None
        route = self.model.path(alias)  # alias first, the facts last
        if route[-1] != self.model.facts.alias or len(route) < 2 or any(a not in order for a in route):
            return None
        way = route[-2::-1]
        if any((t := self.model.table(a)) is None or t.join is None or t.join.many for a in way):
            return None
        return way

    def _semi_join(self, way: list[str], fops: list[dict]) -> dict:
        """The semi-join of the facts to the last table of `way` read with the filters `fops`, through the tables before it."""
        _, computes = self.scope({f["params"]["column"] for f in fops})
        side = [*self.source_ops(way[-1]), *([{"type": "compute", "params": {"columns": computes}}] if computes else []),
                *copy.deepcopy(fops)]
        right = {"source": self.source_of(way[-1]), "operations": side}
        for i in range(len(way) - 2, -1, -1):  # from the table next to the last one back to the first
            right = {"source": self.source_of(way[i]), "operations": [*self.source_ops(way[i]), self.join_op(way[i + 1], "inner", right)]}
        first = self.model.table(way[0])
        assert first is not None and first.join is not None
        return {"type": "join", "params": {
            "how": "semi", "left_on": [f"{first.join.from_}.{left}" for left, _ in first.join.on],
            "right_on": [f"{way[0]}.{r}" for _, r in first.join.on], "right": right}}

    def _ranges(self, facts: str, filters: list[tuple[dict, str | None]]) -> list[dict]:
        """For each filter on a date level (year, quarter, month, day) of a plain column of the facts, the dates it keeps as a range
        `date >= from` and `date < to` on that column: the filter implies it, a year is a range of dates, and a column in order
        (or with the statistics of its blocks) is read only where the range is. A quarter or a month alone is no range (it says
        nothing of the year); with the year `=` of the same date it is."""
        by_date: dict[str, list[dict]] = {}
        for f, bridge in filters:
            p = f["params"]
            level = self.levels.get(p["column"])
            owner = self.strict.get(p["column"])
            if bridge is None and level is not None and owner is not None and owner[0] == facts and p["operator"] in _DROPS_NULL:
                by_date.setdefault(level[0], []).append(p)
        out: list[dict] = []
        for date_name, params in by_date.items():
            table, column = self.strict[date_name]
            name = f"{table}.{column}"
            kind = self.kinds.get(name)
            if kind not in (rsql.DATE, rsql.DATETIME):
                continue
            years = [p for p in params if self.levels[p["column"]][1] == "year"]
            ranges = [r for p in params if (r := _range_of(self.levels[p["column"]][1], p)) is not None]
            if len(years) == 1 and years[0]["operator"] == "eq":
                for p in params:
                    sub = _year_part(years[0]["value"], self.levels[p["column"]][1], p)
                    if sub is not None:
                        ranges.append(sub)
            for lo, hi in ranges:
                for op, v in (("ge", lo), ("lt", hi)):
                    if v is not None and (f := {"type": "filter", "params": {"column": name, "operator": op, "value": v.isoformat()}}) not in out:
                        out.append(f)
        return out

    def join_op(self, alias: str, how: str = "left", right: dict | None = None) -> dict:
        t = self.model.table(alias)
        assert t is not None and t.join is not None
        return {"type": "join", "params": {
            "how": how,
            "left_on": [f"{t.join.from_}.{left}" for left, _ in t.join.on],
            "right_on": [f"{alias}.{r}" for _, r in t.join.on],
            "right": right or {"source": self.source_of(alias), "operations": self.source_ops(alias)},
        }}

    def bridge_join(self, bridge: str, order: list[str], by: list[str], held: list[tuple[dict, str | None]]) -> list[dict]:
        """The join of a bridge (a `many` join) and of the tables beyond it. A bridge has several rows for one key of the
        table it joins from, so joining it plainly would copy the fact rows. Instead the bridge is joined to the tables beyond
        it ON ITS OWN SIDE, the filters and row rules that are beyond it are applied there, and what is left is reduced to the
        distinct rows of (its key, the columns the question groups by that are beyond it): a fact row then meets one row for
        each group it belongs to, and counts once in each, however many bridge rows give it that group. No fact row is
        numbered or compared with another.

        - groups and no filter beyond it: a LEFT join (a fact row with no bridge row is in the group of NULL);
        - a filter beyond it: an INNER join, that keeps a fact row when AT LEAST ONE bridge row passes (with no group, the
          distinct keys alone: a semi-join);
        - every filter beyond it is `is_null`: a fact row with no bridge row at all passes too (the NULL row of the left
          join is null). That is a LEFT join to the rows that pass (marked `HIT`) and to the keys the bridge has (`ANY`), and
          a fact row stays when it has a hit or has no key at all."""
        t = self.model.table(bridge)
        assert t is not None and t.join is not None
        inside = [a for a in order if a != bridge and self.model.bridge_of(a) == bridge]
        keys = [f"{bridge}.{r}" for _, r in t.join.on]
        right = self.source_ops(bridge)
        for alias in inside:
            right.append(self.join_op(alias))
        mine = [c for c in self.computes if self.col_bridge.get(c["name"]) == bridge]
        if mine:
            right.append({"type": "compute", "params": {"columns": mine}})
        filters = [f for f, b in held if b == bridge]
        right.extend(filters)
        groups = [c for c in dict.fromkeys(by) if self.col_bridge.get(c) == bridge]
        null_passes = bool(filters) and all(f["params"]["operator"] == "is_null" for f in filters)
        columns = [*keys, *groups]
        one = sqltext.for_engine("1", self.engine)
        if null_passes:
            right.append({"type": "compute", "params": {"columns": [{"name": HIT + bridge, "expr": one}]}})
            columns.append(HIT + bridge)
        right.extend([{"type": "select", "params": {"columns": columns}}, {"type": "unique", "params": {}}])
        how = "inner" if filters and not null_passes else "left"
        out = [self.join_op(bridge, how, {"source": self.source_of(bridge), "operations": right})]
        if null_passes:
            held = [f"{HKEY}{bridge}.{r}" for _, r in t.join.on]
            every = [{"type": "select", "params": {"columns": [r for _, r in t.join.on]}},
                     {"type": "rename", "params": {"mapping": {r: f"{HKEY}{bridge}.{r}" for _, r in t.join.on}}},
                     {"type": "compute", "params": {"columns": [{"name": ANY + bridge, "expr": one}]}},
                     {"type": "select", "params": {"columns": [*held, ANY + bridge]}}, {"type": "unique", "params": {}}]
            out.append({"type": "join", "params": {
                "how": "left", "left_on": [f"{t.join.from_}.{left}" for left, _ in t.join.on], "right_on": held,
                "right": {"source": self.source_of(bridge), "operations": every}}})
            passes = sqltext.for_engine(f'CASE WHEN "{HIT}{bridge}" IS NOT NULL OR "{ANY}{bridge}" IS NULL THEN 1 ELSE 0 END', self.engine)
            out.append({"type": "compute", "params": {"columns": [{"name": OK + bridge, "expr": passes}]}})
            out.append({"type": "filter", "params": {"column": OK + bridge, "operator": "eq", "value": 1}})
        return out


_WHOLE = re.compile(r"^[+-]?\d+$")
_INT64 = (-(2**63), 2**63 - 1)
_ISO_DATE = re.compile(r"^\d{4}-\d{2}-\d{2}$")
_ISO_DATETIME = re.compile(r"^\d{4}-\d{2}-\d{2}([T ]\d{2}:\d{2}(:\d{2}(\.\d{1,6})?)?)?$")


def _iso(kind: str, v: Any) -> bool:
    """A date as 2025-01-31 (for a date), or that or a date-time as 2025-01-31T10:30:00 (for a date-time), and
    nothing else: Python reads more forms (20250131, 2025-W05-1, a zone) than the engines, which then fail on
    the value, or one of them compares a date with a time of day where another refuses it."""
    if not isinstance(v, str) or not (_ISO_DATE if kind == rsql.DATE else _ISO_DATETIME).match(v):
        return False
    try:
        (date.fromisoformat if kind == rsql.DATE else datetime.fromisoformat)(v)
    except ValueError:
        return False
    return True


def _coerce(kind: str, v: Any) -> Any:
    """A value of the permissions (read as text, as a person types them in a sheet) as the kind of the
    attribute it is compared with; None when it is not one. A whole number stays whole whatever its size
    (a float would turn 9007199254740993 into another key); a date that is not ISO is not one."""
    if v is None:
        return None
    if kind == rsql.INT:
        t = str(v).strip()
        try:
            if _WHOLE.match(t):
                n = int(t)
            else:
                d = Decimal(t)
                if not d.is_finite() or d != d.to_integral_value():
                    return None
                n = int(d)
        except (ValueError, ArithmeticError):
            return None
        return n if _INT64[0] <= n <= _INT64[1] else None
    if kind == rsql.FLOAT:
        try:
            x = float(str(v).strip())
        except (ValueError, OverflowError):
            return None
        return x if math.isfinite(x) else None
    if kind == rsql.BOOL:
        t = str(v).strip().lower()
        return True if t in ("true", "1", "yes", "y") else False if t in ("false", "0", "no", "n") else None
    if kind in (rsql.DATE, rsql.DATETIME):
        t = str(v).strip()
        return t if _iso(kind, t) else None
    t = str(v).strip() if isinstance(v, str) else v
    return None if isinstance(t, str) and "\x00" in t else t


_FIRST_DAY, _LAST_DAY = date(1900, 1, 1), date(2299, 12, 31)  # the dates every engine holds (sqltext.FIRST_YEAR, LAST_YEAR)


def _whole(v: Any) -> int | None:
    if isinstance(v, bool) or not isinstance(v, (int, float)) or v != v or v in (math.inf, -math.inf) or v != int(v):
        return None
    return int(v)


def _in_reach(d: date | None) -> date | None:
    return d if d is not None and _FIRST_DAY <= d <= _LAST_DAY else None


def _day(v: Any) -> date | None:
    try:
        return _in_reach(date.fromisoformat(v[:10])) if isinstance(v, str) else None
    except ValueError:
        return None


def _range_of(level: str | None, p: dict) -> tuple[date | None, date | None] | None:
    """The dates `[from, to)` (either end open: None) a filter on the `year` or the `day` level keeps, as the facts' date column
    holds them; None for what says nothing about a range (another level, `!=`, `not_in`, a value out of what the engines hold)."""
    op, value = p["operator"], p.get("value")
    if level not in ("year", "day") or op in ("ne", "not_in", "is_not_null"):
        return None
    vals = value if isinstance(value, list) else [value]
    if level == "year":
        nums = [_whole(v) for v in vals]
        if any(n is None or not _FIRST_DAY.year <= n < _LAST_DAY.year for n in nums):
            return None
        first, last = (lambda n: date(n, 1, 1)), (lambda n: date(n + 1, 1, 1))
    else:
        days = [_day(v) for v in vals]
        if any(d is None or d >= _LAST_DAY for d in days):
            return None
        nums = days
        first, last = (lambda d: d), (lambda d: d + timedelta(days=1))
    if op in ("eq", "in"):
        return first(min(nums)), last(max(nums))
    if op == "between":
        return (first(nums[0]), last(nums[1])) if len(nums) == 2 else None
    if op in ("ge", "gt", "le", "lt") and len(nums) == 1:
        n = nums[0]
        return {"ge": (first(n), None), "gt": (last(n), None), "le": (None, last(n)), "lt": (None, first(n))}[op]
    return None


def _year_part(year: Any, level: str | None, p: dict) -> tuple[date, date] | None:
    """With the year `=` Y: the dates of a filter `=` on the `month` (1 to 12) or the `quarter` (1 to 4) of that year."""
    y, m = _whole(year), _whole(p.get("value"))
    if y is None or m is None or p["operator"] != "eq" or not _FIRST_DAY.year <= y < _LAST_DAY.year:
        return None
    if level == "month" and 1 <= m <= 12:
        first, n = m, 1
    elif level == "quarter" and 1 <= m <= 4:
        first, n = 3 * m - 2, 3
    else:
        return None
    last = first + n
    return date(y, first, 1), (date(y, last, 1) if last <= 12 else date(y + 1, 1, 1))


def _expanded(model: Model, name: str) -> ex.Node:
    m = model.measure(name)
    if m is None:
        raise NameGone(f"there is no measure «{name}» in the model", "measure", name)
    try:
        node = formulas.parse(m.expression)
        formulas.scan(node, aggregates=True)
        tree, _ = formulas.expand(node, model, (m.name,))
        if not formulas.has_aggregate(tree):
            raise formulas.FormulaError("it holds no aggregate")
    except formulas.FormulaError as e:
        raise ModelError(f"measure «{name}»: {e.message}") from None
    return tree


def _refuse_beyond_many(model: Model, name: str, tree: ex.Node) -> None:
    """A measure reads the facts and the tables reached without crossing a `many` join: across one a fact row has several rows, and
    a sum of them would count it once for each."""
    from app.semantic.check import beyond_many_field, beyond_many_message

    field_ = beyond_many_field(model, formulas.aggregate_fields(tree))
    if field_ is not None:
        raise ModelError(beyond_many_message(name, field_))


def _arg_column(b: "_Build", arg: ex.Node | None, n: int) -> tuple[str, str]:
    """The column an aggregate reads: the rows' constant, a field of the chain, or a computed column named by what it
    computes. `n`: the aggregate's place among those of its grouping, the name a new argument prefers (`__tab_a<n>`);
    when another argument already has it (a branch's aggregates are others, or the same in another order) the next free
    number is taken, and an argument that is already a column is that column. Returns the column and its kind."""
    if arg is None:
        b.compute(ONE, ex.Lit(0, 0, 1))
        return ONE, rsql.INT
    if isinstance(arg, ex.Field):
        b.require(arg)
        return arg.name, b.kinds[arg.name]
    key = ex.canon(arg)
    col = b.arg_names.get(key)
    if col is None:
        taken = set(b.arg_names.values())
        k = n
        while f"__tab_a{k}" in taken or f"__tab_a{k}" in b.kinds:
            k += 1
        col = b.arg_names[key] = f"__tab_a{k}"
    return col, b.compute(col, arg)


def _setup(model: Model, schemas: dict[str, Schema | None], sources: dict[str, dict], engine: str | None,
           now: datetime | None, flat: dict | None) -> _Build:
    if model.facts is None:
        raise ModelError("The model has no facts: nothing can be asked of it")
    return _Build(model, schemas, sources, check_engine(engine), now or datetime.now(), flat)


def _check_text_size(ops: list[dict], engine: str | None) -> None:
    """A question whose chain is longer than the server reads is refused with a message of its own. Only on the engines
    that send the chain as one text (ClickHouse and chDB); the chain's JSON is as long as the SQL made from it."""
    if engine not in SEMI_ENGINES:
        return
    size = len(json.dumps(ops, default=str, ensure_ascii=False).encode("utf-8"))
    if size > MAX_FILTER_TEXT:
        raise ModelError(f"The question is too long for the engine: its filters and the values of the row rules make {size:,} bytes, "
                         f"at most {MAX_FILTER_TEXT:,} are allowed. Narrow the filters or the lists of values.")


def compile_question(model: Model, schemas: dict[str, Schema | None], sources: dict[str, dict], question: Question, *,
                     engine: str | None = None, now: datetime | None = None, rules: list[RuleValues] | None = None,
                     flat: dict | None = None, agg: "semagg.AggInput | None" = None) -> Plan:
    """The chain of a question. `sources`: alias → {bucket, key}. `rules`: for each row rule of the
    model, what the asker may see of it (a rule with no value is for the caller to answer: no rows).
    `flat`: ask the materialized table {bucket, key, columns} instead of the model's tables.
    `agg`: ask an aggregate instead (aggregates.py: the caller has found that it covers the question).

    An attribute with a `sort_by` is ordered by its key: the key is NOT in the grouping (a name with two keys would split in
    two) but the smallest of it in each group, one more aggregation of the same `group_by` held in a hidden column
    (`__tab_sk<n>`, none when the key is itself in the grouping). A `select` before the sort keeps it, the `sort` goes by it
    before the attribute (the question's own sort by the attribute too, in its direction), the windows run in the same order,
    and a last `select` drops it. The pivot's columns are not ordered by it; an aggregate that has no key in its grain does not
    cover the question (aggregates.covers)."""
    if agg is not None:
        flat = agg.as_flat()
    for name in [*question.attributes, *question.measures]:
        if "\\" in name:
            raise ModelError(f"«{name}» has a backslash: a name cannot hold one (the engines do not write it alike)")
    b = _setup(model, schemas, sources, engine, now, flat)
    if model.row_rules and (rules is None or len(rules) != len(model.row_rules)):
        raise ModelError("The model has row rules: say what the asker may see of each (a question never goes without them)")
    for r in rules or []:
        if not r.star and not r.values:
            raise NoRowsVisible("no rows visible")

    attrs = [(name, b.attribute(name)) for name in question.attributes]
    # the attributes ordered by another (`sort_by`): the column of each one's key, and for a key that is not in the grouping the
    # column that holds its smallest value in each group (`__tab_sk<n>`; a name with two keys is not split in two by it)
    key_of: dict[str, str] = {}  # attribute → the column that holds its key in each cell (the grouping's own, or the held minimum)
    held_keys: dict[str, str] = {}
    for n, k in model.sort_keys(question.attributes, question.across).items():
        if model.crosses_many(model.attribute(n).table):  # type: ignore[union-attr]
            raise ModelError(f"«{n}» is beyond a many-to-many join and is ordered by «{k}»: a fact row has several values of both")
        col = b.attribute(k)
        key_of[n] = col if col in dict(attrs).values() else held_keys.setdefault(col, f"{NK}{len(held_keys)}")
    for i, r in enumerate(rules or []):
        b.rule(i, r)
    for f in question.filters:
        b.filter(f)

    # the measures: each one cut at its context calls (they are the branches'), the aggregates and the formulas around them
    calls: list[formulas.ContextCall] = []
    seen: dict[str, str] = {}
    owner: dict[str, str] = {}  # the column of a context call → the first measure that has it
    cut: list[tuple[str, ex.Node]] = []
    for name in question.measures:
        tree = _expanded(model, name)
        _refuse_beyond_many(model, name, tree)
        for f in formulas.aggregate_fields(tree):
            parts = semcheck.split_field(f)
            if parts is None or model.table(parts[0]) is None:
                raise ModelError(f"measure «{name}»: [{f}] is no column of any table of the model")
        first = len(calls)
        try:
            cut.append((name, formulas.cut_context(tree, calls, seen)))
        except formulas.FormulaError as e:
            raise ModelError(f"measure «{name}»: {e.message}") from None
        owner.update({c.column: name for c in calls[first:]})
    # which rows each call looks at: the cell's own (no branch), or a context shared by the calls that have it. The calls of
    # RUNNING and PREVIOUS (`is_window`) have no rows of their own: they are windows over the answer's rows, in its order
    ctx_calls = [c for c in calls if not c.is_window]
    win_calls = [c for c in calls if c.is_window]
    grain_names = [n for n, _ in attrs]
    kinds_of_grain = {n: b.kinds[col] for n, col in attrs}
    for c in ctx_calls:
        if c.func == "YTD" or c.nested:
            try:
                formulas.check_accumulable(c, owner[c.column])
            except formulas.FormulaError as e:
                raise ModelError(e.message) from None
    resolved = {c.column: semcontext.resolve(model, question, c, owner[c.column], kinds_of_grain) for c in ctx_calls}
    own = {c.column: c.arg for c in ctx_calls if resolved[c.column].is_own(grain_names)}
    # the calls of one context that evaluate the same measure are ONE column of that branch, whichever function asked
    # (`PERCENT([R])` and `TOTAL([R], "Anno")` at the same grain): the others are renamed to the first
    contexts: dict[semcontext.Context, list[formulas.ContextCall]] = {}
    first_of: dict[tuple, str] = {}
    same: dict[str, ex.Node] = {}
    for c in ctx_calls:
        if c.column in own:
            continue
        k = (resolved[c.column], formulas.canon(c.arg))
        if k in first_of:
            same[c.column] = ex.Field(0, 0, first_of[k])
        else:
            first_of[k] = c.column
            contexts.setdefault(resolved[c.column], []).append(c)
    semcontext.check_count(list(contexts))
    own = {**own, **same}
    measures = [(name, _substitute(tree, own)) for name, tree in cut]

    # the windows: where each restarts, and the measure each one is worked out from (a running value accumulates the parts)
    win_part: dict[str, tuple[str, ...]] = {}
    win_arg: dict[str, ex.Node] = {}
    for c in win_calls:
        win_part[c.column] = semcontext.partition(model, question, c, owner[c.column])
        try:
            formulas.check_accumulable(c, owner[c.column])
        except formulas.FormulaError as e:
            raise ModelError(e.message) from None
        win_arg[c.column] = formulas.running_parts(c.arg) if c.func == "RUNNING" else c.arg
    windowed = {name for name, tree in measures if set(win_arg) & ex.fields_of(tree)}
    for srt in question.sort:
        if srt.get("by") in windowed:
            raise ModelError(f"the answer cannot be sorted by «{srt.get('by')}»: it runs over the order of the sort")

    aggregates: list[formulas.Aggregate] = []
    index: dict[str, str] = {}
    measures = [(name, formulas.split(tree, aggregates, index)) for name, tree in measures]
    win_outer = {col: formulas.split(arg, aggregates, index) for col, arg in win_arg.items()}
    if agg is None:
        for name, tree in cut:
            for f in formulas.aggregate_fields(_substitute(tree, own)):
                b.use(*semcheck.split_field(f))  # type: ignore[misc]
        for c in win_calls:
            for f in formulas.aggregate_fields(c.arg):
                b.use(*semcheck.split_field(f))  # type: ignore[misc]

    if agg is not None:
        aggregates, merged = _from_parts(agg, aggregates, [*measures, *win_outer.items()])
        measures, win_outer = merged[:len(measures)], dict(merged[len(measures):])
    held = b.held_filters()
    grouped = _aggregate(b, [col for _, col in attrs], held, aggregates, agg, order_keys=list(held_keys.items()))
    bucket, key, ops, tables, by, agg_kinds = grouped.bucket, grouped.key, grouped.ops, grouped.tables, grouped.by, grouped.kinds
    order_of = _name_keys(b, ops, dict(attrs), [n for n, _ in attrs if n not in question.across], key_of)

    # the branches: each context's measures, grouped at its own grain over its own rows, joined back to the cells
    ctx_kinds: dict[str, str] = {}
    ytd_windows: list[int] = []  # the window columns the year to date branches made: they count toward the cap with the main's
    if contexts:
        rules_n = len(held) - len(question.filters)  # the row rules come first in the filters the main holds
        joins = []
        for ci, (ctx, in_ctx) in enumerate(contexts.items()):
            joins.append(_branch(b, ci, ctx, in_ctx, attrs, question, held, rules_n, agg, ctx_kinds, ytd_windows))
        keys_used = sorted({attrs_pos for ctx in contexts for attrs_pos in _positions(ctx, grain_names)})
        helpers = []
        for j in keys_used:
            col = attrs[j][1]
            helpers.append({"name": f"{NF}{j}", "expr": sqltext.for_engine(sqltext.key_is_null(col), b.engine)})
            helpers.append({"name": f"{NV}{j}", "expr": sqltext.for_engine(sqltext.key_or_constant(col, b.kinds[col]), b.engine)})
        if any(not ctx.kept for ctx in contexts):
            helpers.append({"name": NJ, "expr": sqltext.for_engine("1", b.engine)})
        if helpers:
            ops.append({"type": "compute", "params": {"columns": helpers}})
        ops.extend(joins)

    # the arithmetic around the aggregates, after the grouping and the joins
    group_cols = {n: rsql.Col(rsql.quote(n), b.kinds[n]) for n in by}
    group_cols.update({a: rsql.Col(rsql.quote(a), k) for a, k in agg_kinds.items()})
    group_cols.update({c: rsql.Col(rsql.quote(c), k) for c, k in ctx_kinds.items()})
    columns = [Column(name, kind_name(b.kinds[col])) for name, col in attrs]
    # an attribute's column is named as the question names it (`Regione`, `Data ordine.year`)
    names = [n for n, _ in attrs] + [n for n, _ in measures]
    keys = _sort_keys(question, names, [n for n, _ in attrs])
    # an attribute is ordered by its key first, and by itself after it (a unique order): the window columns run in the same order
    keys = [x for k, d in keys for x in (((order_of[k], d),) if k in order_of else ()) + ((k, d),)]

    def write(name: str, outer: ex.Node) -> rsql.Sql:
        try:
            return sqltext.translator(group_cols, b.now)(outer)
        except sqltext.Untranslatable as e:
            raise ModelError(f"measure «{name}» cannot be written for {b.engine}: {e}") from None

    # The measures in two or three computes: those that use no window (they are also the sort keys the windows run in the
    # order of), with the values the row above is taken from; the windows; and the measures that use a window.
    inline: dict[str, ex.Node] = {}
    ahead: list[dict] = []
    window_ops: list[dict] = []
    if win_outer:
        inline, ahead, window_ops = _windows(b, win_calls, owner, win_part, win_outer, aggregates, agg_kinds, dict(attrs), keys, by,
                                             group_cols, write, sum(ytd_windows))
    else:
        semcontext.check_windows(sum(ytd_windows))
    computed: list[dict] = []
    later: list[tuple[str, ex.Node]] = []
    kinds_of: dict[str, tuple[str, str]] = {}
    for name, outer in measures:
        if name in windowed:
            later.append((name, semagg.substitute(outer, inline)))
            continue
        s = write(name, outer)
        computed.append({"name": name, "expr": sqltext.for_engine(s.text, b.engine)})
        kinds_of[name] = (kind_name(s.kind), model.measure(name).format)  # type: ignore[union-attr]
    if computed or ahead:
        ops.append({"type": "compute", "params": {"columns": [*computed, *ahead]}})
    if window_ops:
        ops.append({"type": "compute", "params": {"columns": window_ops}})
    if later:
        after = []
        for name, outer in later:
            s = write(name, outer)
            after.append({"name": name, "expr": sqltext.for_engine(s.text, b.engine)})
            kinds_of[name] = (kind_name(s.kind), model.measure(name).format)  # type: ignore[union-attr]
        ops.append({"type": "compute", "params": {"columns": after}})
    columns += [Column(name, *kinds_of[name]) for name, _ in measures]
    # the keys held for the order stay until the sort, and a last `select` drops them
    carried = list(dict.fromkeys(c for c in order_of.values() if c not in names))
    ops.append({"type": "select", "params": {"columns": [*names, *carried]}})

    if keys:
        ops.append({"type": "sort", "params": {"by": [k for k, _ in keys], "descending": [d for _, d in keys]}})
    if carried:
        ops.append({"type": "select", "params": {"columns": names}})
    ops.append({"type": "limit", "params": {"n": question.limit + 1}})
    _check_text_size(ops, b.engine)
    return Plan(bucket, key, ops, columns, tables, question.limit, b.warnings, agg.name if agg is not None else None)


def _name_keys(b: "_Build", ops: list[dict], cols: dict[str, str], rows: list[str], key_of: dict[str, str]) -> dict[str, str]:
    """The key each ordered attribute is sorted by, at the level of its NAME: the smallest key among the cells that have the same
    values of the rows' attributes up to it (the pivot's columns left out). A cell of the grouping has the minimum of its own cell
    only, and a name that has two keys would then be in two places of the order (a name in the first and last row, a pivot cut by its
    `limit` finding the rows of a name apart). It is a window with no order, over the whole partition, written to `ops`:
    `MIN(key) OVER (PARTITION BY the rows' attributes up to this one)`. A key that is one of those attributes needs none.
    BigQuery does not partition by a FLOAT64: there a float is partitioned by its text."""
    out: dict[str, str] = {}
    ahead: list[dict] = []
    window: list[dict] = []
    safe: dict[str, str] = {}

    def part(col: str) -> str:
        if b.kinds[col] != rsql.FLOAT or b.engine != "bigquery":
            return col
        if col not in safe:
            safe[col] = f"__tab_so_k{len(safe)}"
            ahead.append({"name": safe[col], "expr": sqltext.for_engine(f"CAST({rsql.quote(col)} AS VARCHAR)", b.engine)})
        return safe[col]

    for i, n in enumerate(rows):
        if n not in key_of:
            continue
        upto = [cols[m] for m in rows[:i + 1]]
        if key_of[n] in upto:
            out[n] = key_of[n]
            continue
        out[n] = f"__tab_so{i}"
        window.append({"name": out[n], "expr": sqltext.for_engine(
            f"MIN({rsql.quote(key_of[n])}) OVER (PARTITION BY {', '.join(rsql.quote(part(c)) for c in upto)})", b.engine)})
    for into in (ahead, window):
        if into:
            ops.append({"type": "compute", "params": {"columns": into}})
    return out


def _windows(b: "_Build", calls: list[formulas.ContextCall], owner: dict[str, str], parts: dict[str, tuple[str, ...]],
             outers: dict[str, ex.Node], aggregates: list[formulas.Aggregate], agg_kinds: dict[str, str], cols: dict[str, str],
             keys: list[tuple[str, bool]], by: list[str], group_cols: dict[str, rsql.Col], write, extra: int = 0) -> tuple[dict[str, ex.Node], list[dict], list[dict]]:
    """The window columns of RUNNING and PREVIOUS, over the grouped rows in the order of the answer (the question's `sort`, then
    its attributes ascending, NULLs last: a unique order, so no tie is broken by the engine), each one restarting at its
    `parts` (the group, the pivot's columns kept).

    - `RUNNING(m)`: each aggregate of `m` (a sum, a count, a minimum or a maximum: an average was written as its sum over its
      count, formulas.running_parts) accumulated by a window, and the arithmetic of `m` over the accumulated parts: a running
      ratio is the ratio of the running sums, a running average the running sum over the running count.
    - `PREVIOUS(m)`: the finished value of `m` on the row above (a column worked out first, then the first value of the frame
      of the one row before).

    Returns what stands for each call's column in the measures that use it, the columns to compute before the windows (the
    values the row above is taken from) and the window columns themselves; the kinds of the new columns go into `group_cols`.
    A window column is shared by the calls that need the same one, and there are at most `context.MAX_WINDOWS`."""
    order = list(keys) or [(by[0], False)]  # no attribute at all: one row, the constant column `__tab_all`
    func_of = {a.column: a.func for a in aggregates}
    made: dict[tuple, str] = {}
    values: dict[str, str] = {}
    ahead: list[dict] = []
    window: list[dict] = []
    inline: dict[str, ex.Node] = {}

    def put(into: list[dict], name: str, text: str, kind: str) -> None:
        group_cols[name] = rsql.Col(rsql.quote(name), kind)
        into.append({"name": name, "expr": sqltext.for_engine(text, b.engine)})

    safe: dict[str, str] = {}

    def key(col: str) -> str:
        """A column to partition by: BigQuery does not partition by a FLOAT64, so there (only there) a float key goes by its text
        (the same value, the same text; NULL stays NULL, as a group of its own)."""
        if b.kinds[col] != rsql.FLOAT or b.engine != "bigquery":  # the others partition by a double (DuckDB tells 0.0 from -0.0 by text)
            return col
        if col not in safe:
            safe[col] = f"__tab_k{len(safe)}"
            put(ahead, safe[col], f"CAST({rsql.quote(col)} AS VARCHAR)", rsql.TEXT)
        return safe[col]

    for c in calls:
        part = [key(cols[a]) for a in parts[c.column]]
        outer = outers[c.column]
        if c.func == "RUNNING":
            mapping: dict[str, ex.Node] = {}
            for f in sorted(ex.fields_of(outer)):
                fn = func_of[f]
                mk = ("R", tuple(part), f)
                if mk not in made:
                    made[mk] = f"__tab_r{len(made)}"
                    text = sqltext.window_sum(f, agg_kinds[f], part, order) if fn in ("sum", "count") \
                        else sqltext.window_extreme(fn.upper(), f, part, order)
                    put(window, made[mk], text, agg_kinds[f])
                mapping[f] = ex.Field(0, 0, made[mk])
            inline[c.column] = semagg.substitute(outer, mapping)
            continue
        vk = ex.canon(outer)
        if vk not in values:
            s = write(c.label or owner[c.column], outer)
            kind = rsql.FLOAT if s.kind == rsql.NUM else s.kind
            if kind not in sqltext.CAST_TYPE:
                raise ModelError(f"PREVIOUS in «{owner[c.column]}» gives no value (its measure is always empty)")
            values[vk] = f"__tab_v{len(values)}"
            put(ahead, values[vk], s.text, kind)
        mk = ("P", tuple(part), values[vk])
        if mk not in made:
            made[mk] = f"__tab_w{len(made)}"
            kind = group_cols[values[vk]].kind
            put(window, made[mk], sqltext.previous_value(values[vk], kind, part, order), kind)
        inline[c.column] = ex.Field(0, 0, made[mk])
    semcontext.check_windows(len(made) + extra)
    return inline, ahead, window


def _substitute(tree: ex.Node, mapping: dict[str, ex.Node]) -> ex.Node:
    return semagg.substitute(tree, mapping) if mapping else tree


def _positions(ctx: "semcontext.Context", grain: list[str]) -> list[int]:
    """The places in the question's grain of the attributes a context keeps."""
    return [grain.index(k) for k in ctx.kept]


def _branch(b: "_Build", ci: int, ctx: "semcontext.Context", calls: list[formulas.ContextCall],
            attrs: list[tuple[str, str]], question: Question, held: list[tuple[dict, str | None]], rules_n: int,
            agg: "semagg.AggInput | None", ctx_kinds: dict[str, str], windows: list[int]) -> dict:
    """The join of one context's branch to the cells. The branch is the chain again, grouped by the attributes the context
    keeps, over the rows of the question less the filters it takes off (the row rules, the first `rules_n` of `held`, are
    never taken off), with the aggregates of every call that has the context, the arithmetic of each call computed on the
    grouped rows (its column goes into `ctx_kinds`), and the null-safe keys; it is joined to the main's grouped rows on those
    keys. A branch has no `limit`, and its columns are named with the context's number so that they never meet the main's.

    `PREVIOUSYEAR` (`ctx.shift`, the date attribute): the question's filters on that date are written one year earlier (constants,
    `context.move_filter`; the row rules never move), the rows with no date are left out (they have no year before: they must not
    meet the cell that has none), the branch is grouped by the question's own grain, UNSHIFTED, and after the grouping (cheap) the
    date's keys are moved FORWARD one year: `year` + 1, a day or a date the same day a year later (29 February has none, and the
    rows of that day, which have no day to be compared with, are dropped), a week 364 days later, a quarter or a month as they are.
    The branch's value of year Y - 1 is then on the key of year Y, where the join finds it."""
    pre = f"__tab_x{ci}_"
    grain_names = [n for n, _ in attrs]
    cols = dict(attrs)
    nested = ctx.shift is not None and ctx.ytd is not None
    keys_of = list(ctx.kept)
    if ctx.shift is not None and not nested:
        # an attribute CALCULATED from the date (a weekday, a «2026-3» label) has another value in the year before: next to the day (or the
        # date) it is no key of the branch, which is grouped and joined by the other keys (the date's levels move forward), so every cell
        # gets the value of its own day. Elsewhere it stays a key (the mondays of a month meet the mondays of the month a year before), and
        # when it may then be empty a warning says so. An attribute that is only of the date's table (a channel) is always a key.
        found = semcontext.key_moves(b.model, grain_names, ctx.shift)
        calculated = [k for k in keys_of if grain_names.index(k) not in found and _follows_date(b, k, ctx.shift)]
        if calculated and semcontext.has_day_level(b.model, grain_names, ctx.shift):
            keys_of = [k for k in keys_of if k not in calculated]
        elif calculated:
            _warn_calculated(b, calculated[0], ctx.shift)
    kept = [cols[k] for k in keys_of]
    # the filters: the rules always, the question's less those the context takes off (or moved back a year)
    filters = [*held[:rules_n], *(h for i, h in enumerate(held[rules_n:]) if i not in ctx.removed)]
    moves: dict[int, str] = {}
    if ctx.shift is not None:
        moves = semcontext.key_moves(b.model, grain_names, ctx.shift)
        filters = list(held[:rules_n])
        dated: str | None = grain_names[min(moves)] if moves else None
        for i, f in enumerate(question.filters):
            if semcontext.shifted(b.model, f, ctx.shift):
                dated = dated or f.get("attribute")
                moved_f = semcontext.move_filter(b.model, f)
                if moved_f is not None and ctx.ytd is not None:  # PREVIOUSYEAR(YTD(…)): moved back, then widened to the year
                    moved_f = semcontext.widen_filter(b.model, moved_f)
                if moved_f is not None:  # `!=` the 29th of February: no day to leave out a year before
                    filters.append(b.make_filter(moved_f))
            else:
                filters.append(held[rules_n + i])
        if not nested:
            _warn_unmoved(b, question, ctx.shift, "previous_year_filter_not_moved", _not_moved_text)
        # the rows with no date have no year before (a column of the date, whichever level the question has)
        filters.append(b.make_filter({"attribute": dated, "op": "not_null"}))
    ytd_levels: dict[int, str | None] = {}
    if ctx.ytd is not None:
        ytd_levels = semcontext.ytd_levels(b.model, grain_names, ctx.ytd)
        if ctx.shift is None:
            # the filters on the date finer than the year do not cut the accumulation: they are widened to the year (or go)
            filters = list(held[:rules_n])
            for i, f in enumerate(question.filters):
                if semcontext.shifted(b.model, f, ctx.ytd):
                    widened = semcontext.widen_filter(b.model, f)
                    if widened is not None:
                        filters.append(b.make_filter(widened))
                else:
                    filters.append(held[rules_n + i])
            filters.append(b.make_filter({"attribute": grain_names[min(ytd_levels)], "op": "not_null"}))  # no date, no year to date
        _warn_period(b, grain_names, ytd_levels, ctx.ytd)
        _warn_calendar(b, grain_names, ctx.ytd)
        if nested:  # one sentence for both: the filter stays as it is in the year before and in the accumulation
            _warn_unmoved(b, question, ctx.ytd, "previous_ytd_filter_kept", _both_text)
        else:
            _warn_unmoved(b, question, ctx.ytd, "ytd_filter_kept", _kept_text)
    aggs: list[formulas.Aggregate] = []
    index: dict[str, str] = {}
    # a year to date accumulates the PARTS of its measure (an average is its sum and its count), as RUNNING does
    outers = [(c.column, formulas.split(formulas.running_parts(c.arg) if ctx.ytd is not None else c.arg, aggs, index, prefix=f"{pre}g"))
              for c in calls]
    if agg is None:
        for c in calls:
            for f in formulas.aggregate_fields(c.arg):
                b.use(*semcheck.split_field(f))  # type: ignore[misc]
    else:
        aggs, outers = _from_parts(agg, aggs, outers)
    core = list(range(len(grain_names)))
    if nested:
        # the attributes made from the date are no key of the year before: its rows are grouped without them (the grid and the
        # join back to the cells go by the other keys, so every cell gets the accumulation of its own period a year before)
        core = [j for j in core if j in ytd_levels or not _made_from(b, grain_names[j], ctx.ytd)]
        kept = [cols[grain_names[j]] for j in core]
    # a year to date accumulates the attributes made from the date (a month's name) in the order of their keys (`sort_by`), not of their names
    ytd_keys: dict[int, str] = {}
    held_keys: list[tuple[str, str]] = []
    if ctx.ytd is not None and not nested:
        for j, n in enumerate(grain_names):
            a = b.model.attribute(n)
            if j in ytd_levels or a is None or not a.sort_by or not _made_from(b, n, ctx.ytd):
                continue
            col = b.attribute(a.sort_by)
            if col in kept:
                ytd_keys[j] = col
            else:
                held_keys.append((col, f"{pre}sk{j}"))
                ytd_keys[j] = f"{pre}sk{j}"
    grouped = _aggregate(b, kept, filters, aggs, agg, scoped=True, order_keys=held_keys)
    group_cols = {n: rsql.Col(rsql.quote(n), b.kinds[n]) for n in grouped.by}
    group_cols.update({a: rsql.Col(rsql.quote(a), k) for a, k in grouped.kinds.items()})
    if ctx.ytd is not None and ctx.shift is not None:
        return _branch_ytd_before(b, pre, ctx, held, agg, ctx_kinds, windows, grouped, group_cols, outers, aggs, ytd_levels, moves,
                                  grain_names, cols, kept, core)
    if ctx.ytd is not None:
        keys = [cols[n] for n in grain_names]
        outers, n_windows = _ytd_windows(b, pre, grouped, group_cols, outers, aggs, ytd_levels, grain_names, keys,
                                         [b.kinds[k] for k in keys], None, ctx.ytd, ytd_keys)
        windows.append(n_windows)
    helpers: list[dict] = []
    left_on: list[str] = []
    right_on: list[str] = []
    forward: list[dict] = []
    moved: dict[int, str] = {}
    for j, how in moves.items():  # the date's keys, one year ahead
        if how == "same":
            continue
        col = cols[grain_names[j]]
        moved[j] = f"{pre}m{j}"
        text = {"year": f"{formulas.bracket(col)} + 1",
                "day": f"DATE(YEAR({formulas.bracket(col)}) + 1, MONTH({formulas.bracket(col)}), DAY({formulas.bracket(col)}))",
                "week": f'DATEADD("d", 364, {formulas.bracket(col)})'}[how]
        s_ = sqltext.translator({col: rsql.Col(rsql.quote(col), b.kinds[col])}, b.now)(formulas.parse(text))
        forward.append({"name": moved[j], "expr": sqltext.for_engine(s_.text, b.engine)})
    if forward:
        grouped.ops.append({"type": "compute", "params": {"columns": forward}})
        # 29 February has no day a year later: its rows are nobody's year before
        grouped.ops.extend({"type": "filter", "params": {"column": moved[j], "operator": "is_not_null"}}
                           for j, how in moves.items() if how in ("day", "week"))
    for k, col in zip(keys_of, kept):
        j = grain_names.index(k)
        src = moved.get(j, col)
        helpers.append({"name": f"{pre}f{j}", "expr": sqltext.for_engine(sqltext.key_is_null(src), b.engine)})
        helpers.append({"name": f"{pre}v{j}", "expr": sqltext.for_engine(sqltext.key_or_constant(src, b.kinds[col]), b.engine)})
        left_on += [f"{NF}{j}", f"{NV}{j}"]
        right_on += [f"{pre}f{j}", f"{pre}v{j}"]
    if not kept:
        helpers.append({"name": f"{pre}j", "expr": sqltext.for_engine("1", b.engine)})
        left_on.append(NJ)
        right_on.append(f"{pre}j")
    values = []
    for column, outer in outers:
        try:
            s = sqltext.translator(group_cols, b.now)(outer)
        except sqltext.Untranslatable as e:
            raise ModelError(f"a measure cannot be written for {b.engine}: {e}") from None
        kind = rsql.FLOAT if s.kind == rsql.NUM else s.kind
        if kind not in _KIND_NAME:
            raise ModelError("a function that looks outside the cell gives no value (its measure is always empty)")
        ctx_kinds[column] = kind
        values.append({"name": column, "expr": sqltext.for_engine(s.text, b.engine)})
    ops = grouped.ops
    ops.append({"type": "compute", "params": {"columns": [*helpers, *values]}})
    ops.append({"type": "select", "params": {"columns": [h["name"] for h in helpers] + [v["name"] for v in values]}})
    return {"type": "join", "params": {"how": "left", "left_on": left_on, "right_on": right_on,
                                       "right": {"source": {"bucket": grouped.bucket, "key": grouped.key}, "operations": ops}}}


def _branch_ytd_before(b: "_Build", pre: str, ctx: "semcontext.Context", held: list[tuple[dict, str | None]],
                       agg: "semagg.AggInput | None", ctx_kinds: dict[str, str], windows: list[int], grouped: "_Grouped",
                       group_cols: dict[str, rsql.Col], outers: list[tuple[str, ex.Node]], aggs: list[formulas.Aggregate],
                       ytd_levels: dict[int, str | None], moves: dict[int, str], grain_names: list[str], cols: dict[str, str],
                       kept: list[str], core: list[int]) -> dict:
    """`PREVIOUSYEAR(YTD(m))`, the year to date as it was at the same point of the year before. The branch is the year to date's, over
    the question's filters moved back a year and then widened to the year (`grouped`: the year before's rows, at the question's grain,
    each part of `m` aggregated). A period with no rows a year ago must still carry the year's accumulation up to it (March 2025 has no
    row, and its year to date is February's), so the branch is not joined to the cells: it is joined IN FULL to the grid of the cells,
    in the coordinates of the year before.

    - the cells: the question's own chain (its filters and its row rules, no `limit`, the rows with no date out: they have no year to
      date) grouped at the grain; their date keys are written one year BACK (`year` - 1, a day the same day a year before: the cell of
      29 February has none and has no year to date a year before, so it is no cell of the grid), and kept as they are in `__o…` columns;
    - both sides carry the null-safe key pairs of those keys under the same names, so the full join (USING) fills them whichever side a
      period is on; the branch's rows are not moved forward but the cells moved back, so that 29 February stays in the accumulation
      of a year before;
    - on that grid the window accumulates the parts, per year and per the other keys, in the order of the date's levels (`_ytd_windows`),
      and only the rows that come from a cell (a flag column) are kept: a period that existed a year ago and not now is not added;
    - the arithmetic over the accumulated parts, then the left join to the main's cells on the cells' own keys.

    An attribute of the grain made from the date (`core` leaves it out) is no key of the grid: its value of a year before is another one
    (the weekday of the same day), so grouping or joining by it would split a period into two rows. The year before is grouped without
    it and every cell, whatever that attribute says, gets the accumulation of its own period."""
    names = [grain_names[j] for j in core]  # the keys of the grid: the attributes made from the date are none of them
    br = formulas.bracket

    def pair(col: str, f: str, v: str, kind: str) -> list[dict]:
        return [{"name": f, "expr": sqltext.for_engine(sqltext.key_is_null(col), b.engine)},
                {"name": v, "expr": sqltext.for_engine(sqltext.key_or_constant(col, kind), b.engine)}]

    kinds = [b.kinds[cols[name]] for name in names]
    ops = grouped.ops
    left_help: list[dict] = []
    for i, j in enumerate(core):
        left_help += pair(cols[names[i]], f"{pre}f{j}", f"{pre}v{j}", kinds[i])
    ops.append({"type": "compute", "params": {"columns": left_help}})
    ops.append({"type": "select", "params": {"columns": [h["name"] for h in left_help] + [a.column for a in aggs]}})

    # the grid's other side: the cells of the question, their date keys a year back
    cells = _aggregate(b, kept, [*held, b.make_filter({"attribute": grain_names[min(ytd_levels)], "op": "not_null"})], [], agg, scoped=True)
    cops = cells.ops
    back: dict[int, str] = {}
    shifted: list[dict] = []
    for j, how in moves.items():
        if how == "same":
            continue
        col = cols[grain_names[j]]
        back[j] = f"{pre}s{j}"
        text = {"year": f"{br(col)} - 1", "day": f"DATE(YEAR({br(col)}) - 1, MONTH({br(col)}), DAY({br(col)}))"}[how]
        s_ = sqltext.translator({col: rsql.Col(rsql.quote(col), b.kinds[col])}, b.now)(formulas.parse(text))
        shifted.append({"name": back[j], "expr": sqltext.for_engine(s_.text, b.engine)})
    if shifted:
        cops.append({"type": "compute", "params": {"columns": shifted}})
        cops.extend({"type": "filter", "params": {"column": back[j], "operator": "is_not_null"}} for j, how in moves.items() if how == "day")
    grid: list[dict] = []
    own: list[dict] = []
    for i, j in enumerate(core):
        col = cols[names[i]]
        grid += pair(back.get(j, col), f"{pre}f{j}", f"{pre}v{j}", kinds[i])
        own += pair(col, f"{pre}of{j}", f"{pre}ov{j}", kinds[i])
    flag = f"{pre}c"
    cops.append({"type": "compute", "params": {"columns": [*grid, *own, {"name": flag, "expr": sqltext.for_engine("1", b.engine)}]}})
    cops.append({"type": "select", "params": {"columns": [h["name"] for h in [*grid, *own]] + [flag]}})
    ops.append({"type": "join", "params": {"how": "full", "on": [h["name"] for h in left_help],
                                           "right": {"source": {"bucket": cells.bucket, "key": cells.key}, "operations": cops}}})

    levels = {i: ytd_levels[j] for i, j in enumerate(core) if j in ytd_levels}
    outers, n_windows = _ytd_windows(b, pre, grouped, group_cols, outers, aggs, levels, names, [f"{pre}v{j}" for j in core],
                                     kinds, [f"{pre}f{j}" for j in core], ctx.ytd)  # type: ignore[arg-type]
    windows.append(n_windows)
    ops.append({"type": "filter", "params": {"column": flag, "operator": "is_not_null"}})
    values = []
    for column, outer in outers:
        try:
            s = sqltext.translator(group_cols, b.now)(outer)
        except sqltext.Untranslatable as e:
            raise ModelError(f"a measure cannot be written for {b.engine}: {e}") from None
        kind = rsql.FLOAT if s.kind == rsql.NUM else s.kind
        if kind not in _KIND_NAME:
            raise ModelError("a function that looks outside the cell gives no value (its measure is always empty)")
        ctx_kinds[column] = kind
        values.append({"name": column, "expr": sqltext.for_engine(s.text, b.engine)})
    ops.append({"type": "compute", "params": {"columns": values}})
    ops.append({"type": "select", "params": {"columns": [h["name"] for h in own] + [v["name"] for v in values]}})
    return {"type": "join", "params": {"how": "left", "left_on": [c for j in core for c in (f"{NF}{j}", f"{NV}{j}")],
                                       "right_on": [c for j in core for c in (f"{pre}of{j}", f"{pre}ov{j}")],
                                       "right": {"source": {"bucket": grouped.bucket, "key": grouped.key}, "operations": ops}}}


def _ytd_windows(b: "_Build", pre: str, grouped: "_Grouped", group_cols: dict[str, rsql.Col], outers: list[tuple[str, ex.Node]],
                 aggs: list[formulas.Aggregate], levels: dict[int, str | None], grain_names: list[str], keys: list[str],
                 kinds: list[str], flags: list[str] | None, date_attr: str,
                 sort_keys: dict[int, str] | None = None) -> tuple[list[tuple[str, ex.Node]], int]:
    """The year to date of a branch: over the grouped rows (one for each cell of the grain, the rows with no date already out) each
    aggregate of the measure is accumulated by a window that restarts at each year and at each combination of the other keys
    (a pivot's columns included) and runs in the order of the date's levels, quarter, month, day, the date, ascending. The
    year is the grain's `year` level; with a day or the date in the grain and no year, `YEAR(…)` of it, computed first; with
    neither, the year the question's filters fix (`context.pinned_year`), which every row of the branch is in, so no partition by
    it is needed. A month with no rows is no row: it adds nothing, which is exact. The arithmetic of the measure is then over the
    accumulated parts (a ratio is the ratio of the running sums). An attribute of the grain that is made from the date (calculated from
    its column, or another attribute of the calendar table it lives in: «month name») is no key of its own: it does not break the
    partition and is ordered after the levels. Returns the measures over the window columns and how many window columns it made;
    the kinds of the new columns go into `group_cols`.

    `keys[j]`, `kinds[j]`: the column and the kind of the grain's j-th key in the rows being accumulated; `flags[j]`: with them, the
    column that says that key is NULL (the grid of `PREVIOUSYEAR(YTD(…))`, whose keys are the null-safe values), partitioned by too.
    `sort_keys[j]`: the column that holds the key (`sort_by`) of the made-from-the-date attribute j: it is accumulated in the order of
    its key, and its own value after it, not in the order of its name."""
    kind_of = dict(zip(keys, kinds))
    year = next((keys[j] for j, lv in levels.items() if lv == "year"), None)
    ahead: list[dict] = []
    if year is None:
        source = next((keys[j] for j, lv in levels.items() if lv in ("day", None)), None)
        if source is not None:
            year = f"{pre}y"
            s_ = sqltext.translator({source: rsql.Col(rsql.quote(source), kind_of[source])}, b.now)(formulas.parse(f"YEAR({formulas.bracket(source)})"))
            ahead.append({"name": year, "expr": sqltext.for_engine(s_.text, b.engine)})

    def derived(n: str) -> bool:
        return _made_from(b, n, date_attr)

    others = [keys[j] for j, n in enumerate(grain_names) if j not in levels and not derived(n)]
    others += [flags[j] for j, n in enumerate(grain_names) if flags and j not in levels and not derived(n)]
    after = [(c, False) for j, n in enumerate(grain_names) if j not in levels and derived(n)
             for c in ([sort_keys[j]] if sort_keys and j in sort_keys else []) + [keys[j]]]
    partition: list[str] = []
    for col in [*others, *([year] if year else [])]:
        if kind_of.get(col) == rsql.FLOAT and b.engine == "bigquery":
            safe = f"{pre}k{len(partition)}"  # BigQuery does not partition by a FLOAT64: by its text, the same value the same text
            ahead.append({"name": safe, "expr": sqltext.for_engine(f"CAST({rsql.quote(col)} AS VARCHAR)", b.engine)})
            col = safe
        partition.append(col)
    order = [(keys[j], False) for lv in ("quarter", "month", "day", None) for j, l in levels.items() if l == lv] + after
    if ahead:
        grouped.ops.append({"type": "compute", "params": {"columns": ahead}})
    func_of = {a.column: a.func for a in aggs}
    made: dict[str, str] = {}
    window: list[dict] = []
    out: list[tuple[str, ex.Node]] = []
    for column, outer in outers:
        mapping: dict[str, ex.Node] = {}
        for f in sorted(ex.fields_of(outer)):
            if f not in made:
                made[f] = f"{pre}w{len(made)}"
                kind = grouped.kinds[f]
                fn = func_of[f]
                text = sqltext.window_sum(f, kind, partition, order) if fn in ("sum", "count") \
                    else sqltext.window_extreme(fn.upper(), f, partition, order)
                window.append({"name": made[f], "expr": sqltext.for_engine(text, b.engine)})
                group_cols[made[f]] = rsql.Col(rsql.quote(made[f]), kind)
            mapping[f] = ex.Field(0, 0, made[f])
        out.append((column, semagg.substitute(outer, mapping)))
    if window:
        grouped.ops.append({"type": "compute", "params": {"columns": window}})
    return out, len(made)


def _fields_of(a) -> set[str]:
    if a.column:
        return {f"{a.table}.{a.column}"}
    try:
        return ex.fields_of(formulas.parse(a.expression))
    except formulas.FormulaError:
        return set()


def _derived_from(model: Model, a, date) -> bool:
    """Whether an attribute is the date's own in another form: it reads the date's column (an attribute calculated from it), or
    it is an attribute of the date's table when that table is a dimension (a calendar's «Year»), not the facts."""
    if _fields_of(a) & _fields_of(date):
        return True
    return a.table == date.table and model.facts is not None and a.table != model.facts.alias


def _mixed(b: "_Build", a, date) -> bool:
    """Whether an attribute is an expression that reads a column the date does not decide: one of another table than the date's, or, when
    the date is a column of the facts, another column of the facts (the days of a delivery, an IF between the date and a region). Its
    value is no function of the date, so it is no part of the date's period: a partition of a year to date, a key of its year before."""
    if not a.expression:
        return False
    date_columns = _fields_of(date)
    facts = b.model.facts.alias if b.model.facts is not None else None
    for f in _fields_of(a):
        table = f.partition(".")[0]
        if table != date.table and not _joined_by_date(b, table, date) and not _joins_the_date(b, f, date):
            return True
        if table == date.table and date.table == facts and f not in date_columns:
            return True
    return False


def _joined_by_date(b: "_Build", alias: str, date) -> bool:
    """Whether a table is joined to the date's own table by the date's single column (a calendar for the facts' date), not many: each of its
    rows is the one of a date, so its columns are decided by the date."""
    t = b.model.table(alias)
    return bool(t is not None and t.join is not None and not t.join.many and t.join.from_ == date.table and len(t.join.on) == 1
                and date.column and t.join.on[0][0] == date.column)


def _joins_the_date(b: "_Build", field: str, date) -> bool:
    """Whether a column is the one the date's own table is joined by, from the column's table (the facts' `date` that joins a calendar
    whose day is the date), by that single column, not many: it equals the date on every row. That column alone, not the others of
    its table."""
    alias, _, column = field.partition(".")
    t = b.model.table(date.table)
    return bool(t is not None and t.join is not None and not t.join.many and t.join.from_ == alias and len(t.join.on) == 1
                and date.column and t.join.on[0][1] == date.column and t.join.on[0][0] == column)


def _made_from(b: "_Build", name: str, date_attr: str) -> bool:
    """Whether a grain attribute is made from the date (calculated from its column, or another attribute of the calendar table it
    lives in): no level of it, and no key of its own in a year to date. An expression that reads a column the date does not decide
    (`_mixed`) is not."""
    a, date = b.model.attribute(name), b.model.attribute(date_attr)
    return (a is not None and date is not None and a.name != date.name
            and (_derived_from(b.model, a, date) or _of_the_dates_calendar(b, a, date)) and not _mixed(b, a, date))


def _of_the_dates_calendar(b: "_Build", a, date) -> bool:
    """Whether an attribute is a column of a calendar joined from the date's table by the date's single column, not many (the facts'
    order date joins the calendar's day): one row for each date, so its weekday, month name or fiscal period is the date's own."""
    return not a.expression and a.table != date.table and _joined_by_date(b, a.table, date)


def _follows_date(b: "_Build", name: str, date_attr: str) -> bool:
    """Whether a grain attribute has the value of the date's own day, whatever the year: an expression over the date's one column and
    nothing else (a weekday, a label), or a column of a calendar that has one row for each date (it joins by that single column).
    Only these have another value for the same day a year before, and are no key of PREVIOUSYEAR next to the day."""
    a, date = b.model.attribute(name), b.model.attribute(date_attr)
    if a is None or date is None or a.name == date.name:
        return False
    if rsql.DATETIME in (b.kinds.get(name), b.kinds.get(date_attr)):
        return False  # finer than the day: the hour of the same day a year before is no day's value
    if a.expression:
        read = _fields_of(date)
        return len(read) == 1 and _fields_of(a) == read
    if _of_the_dates_calendar(b, a, date):
        return True  # the date on the facts, the calendar joined from them by it
    t = b.model.table(a.table)
    return bool(a.table == date.table and date.column and t is not None and t.join is not None and not t.join.many
                and len(t.join.on) == 1 and t.join.on[0][1] == date.column)


def _warn_calculated(b: "_Build", calculated: str, date_attr: str) -> None:
    """A PREVIOUSYEAR with an attribute calculated from the date that stays a key (no day or date level in the rows): its answer may
    be empty where the attribute changes between the years. Said once."""
    text = (f"PREVIOUSYEAR compares «{calculated}», calculated from «{date_attr}», with the same value a year before: the answer "
            f"may be empty if the attribute changes between the years (a label of the period, a weekday of a day). Add «{date_attr}.day» "
            f"to the rows to compare each day with its own day a year before.")
    if not any(w.get("code") == "previous_year_period_is_the_attribute" for w in b.warnings):
        b.warnings.append({"code": "previous_year_period_is_the_attribute", "message": text})


def _warn_calendar(b: "_Build", grain_names: list[str], date_attr: str) -> None:
    """A column of the date's table (not the facts), in the rows of a year to date with no day: the table is taken for a calendar (it is
    treated as the date's own), and if it is not (a channel on the order's header), the accumulation mixes its values. A table that joins by
    the date's single column is a calendar for sure, and says nothing. Said once."""
    date = b.model.attribute(date_attr)
    if date is None or b.model.facts is None or date.table == b.model.facts.alias or semcontext.has_day_level(b.model, grain_names, date_attr):
        return
    t = b.model.table(date.table)
    if t is not None and t.join is not None and not t.join.many and len(t.join.on) == 1 and date.column and t.join.on[0][1] == date.column:
        return
    for n in grain_names:
        a = b.model.attribute(n)
        if a is None or a.name == date.name or a.table != date.table:
            continue
        read = _fields_of(a)
        # a column of the table, or an expression over its columns that is no function of the date alone (UPPER([header.channel]))
        if not a.expression or (read and not read <= _fields_of(date) and all(f.partition(".")[0] == date.table for f in read)):
            text = (f"«{a.name}» is treated as part of the calendar «{date.name}» is in; if it is not (a channel on the order header, for "
                    f"instance), the accumulation mixes its values. Add «{date.name}.day» to the rows, or leave it out.")
            if not any(w.get("code") == "ytd_attribute_taken_for_calendar" for w in b.warnings):
                b.warnings.append({"code": "ytd_attribute_taken_for_calendar", "message": text})
            return


def _both_text(found, date) -> str:
    return (f"The filter on «{found.name}» is applied as it is to the year before and to its accumulation (it is no level of «{date.name}»): "
            f"the year to date a year ago sees only its rows, and may be empty. Filter on «{date.name}.month» or another level of «{date.name}» instead.")


def _not_moved_text(found, date) -> str:
    return (f"The filter on «{found.name}» is not moved back a year by PREVIOUSYEAR (it is no level of «{date.name}», it is another "
            f"attribute of the same table): the year before is read with it as it is, and may be empty. Filter on «{date.name}.year» "
            f"or another level of «{date.name}» instead.")


def _kept_text(found, date) -> str:
    return (f"The filter on «{found.name}» is applied to the year to date (it is no level of «{date.name}»): the accumulation sees only "
            f"its rows. Filter on «{date.name}.month» or another level of «{date.name}» instead.")


def _warn_period(b: "_Build", grain_names: list[str], levels: dict[int, str | None], date_attr: str) -> None:
    """An attribute of the grain made from the date (a month's name) with no month, day or date level of it: the period of a year to
    date is the date's finest level in the grain (the quarter), and the attribute only orders the rows inside it. Said once."""
    if not any(j not in levels and _made_from(b, n, date_attr) for j, n in enumerate(grain_names)):
        return
    order = ("year", "quarter", "month", "week", "day", None)
    present = [lv for lv in levels.values() if lv in order]
    if not present or any(lv in ("month", "week", "day", None) for lv in present):
        return
    finest = max(present, key=order.index)
    text = (f"The period of the year to date is the finest level of «{date_attr}» in the rows, «{date_attr}.{finest}»: the attributes made from "
            f"the date only order the rows inside it, and a year to date a year ago (PREVIOUSYEAR) gives each of them the whole period. "
            f"Add «{date_attr}.month» to the rows for a monthly accumulation.")
    if not any(w.get("code") == "ytd_period_is_the_level" for w in b.warnings):
        b.warnings.append({"code": "ytd_period_is_the_level", "message": text})


def _warn_unmoved(b: "_Build", question: Question, date_attr: str, code: str, text_of) -> None:
    """A filter on an attribute that is no level of the date but sits in the date's own table (a calendar's «Year», an attribute
    calculated from the date) does not know what the date does in a branch: in the year before (`PREVIOUSYEAR`) it stays as it is
    and may leave nothing there, in the year to date (`YTD`, which widens the date's own levels) it stays and cuts the accumulation.
    Said once for each such attribute, with the name of the attribute that does move (`text_of(attribute, date)`, under `code`)."""
    date = b.model.attribute(date_attr)
    for f in question.filters:
        name = f.get("attribute") if isinstance(f, dict) else None
        found = b.model.attribute(name) if isinstance(name, str) else None
        if found is None or date is None or found.name == date.name or not (_derived_from(b.model, found, date)
                                                                            or _of_the_dates_calendar(b, found, date)):
            continue
        text = text_of(found, date)
        if not any(w.get("code") == code and w["message"] == text for w in b.warnings):
            b.warnings.append({"code": code, "message": text})


@dataclass
class _Grouped:
    """The rows of a chain grouped at a grain: where they are read from, the operations that give them, the tables the
    chain reads, the columns grouped by (`__tab_all` when the grain has none) and the kind of each aggregate's column."""

    bucket: str
    key: str
    ops: list[dict]
    tables: list[str]
    by: list[str]
    kinds: dict[str, str]


def _aggregate(b: "_Build", grain: list[str], filters: list[tuple[dict, str | None]], aggregates: list[formulas.Aggregate],
               agg: "semagg.AggInput | None" = None, scoped: bool = False, order_keys: list[tuple[str, str]] | None = None) -> _Grouped:
    """The aggregation of a chain, from the source to the grouped rows: the arguments of the aggregates become columns,
    the chain is cut at `filters`, and the aggregates are the `group_by`'s (the semi-additive ones in branches of the
    same chain, united). `grain`: the columns grouped by (an attribute's column, as `_Build.attribute` gives it);
    `filters`: the filters applied (`_Build.held_filters` for the question's own, others for a branch); `aggregates`:
    already split (and, for an aggregate table, already in its parts: `_from_parts`). `agg`: read an aggregate table.

    `order_keys`: [(column, alias)], the keys the attributes are ordered by (`sort_by`): the smallest of the column in each group,
    as the column `alias`. Not an aggregate of a measure (it is neither a part of an aggregate table nor semi-additive).

    It adds columns to `b` (the arguments, the grain's, `__tab_all`) but changes none of the lists the main question
    holds (`filters`, `filter_bridge`): the filters come in as an argument."""
    agg_out: list[dict] = []
    agg_kinds: dict[str, str] = {}
    for a in aggregates:
        if agg is not None:
            # the parts the aggregate holds, taken up again at the grain asked
            part = agg.part(a.func, a.arg)
            func = semagg.REAGGREGATE[a.func]
            agg_out.append({"column": part.column, "func": func, "alias": a.column})
            agg_kinds[a.column] = _agg_kind(func, b.kinds.get(part.column))
            continue
        col, arg_kind = _arg_column(b, a.arg, len(agg_out))
        agg_out.append({"column": col, "func": a.func, "alias": a.column})
        agg_kinds[a.column] = _agg_kind(a.func, arg_kind)
    by = list(grain)
    if not by:
        b.compute(ALL, ex.Lit(0, 0, 1))
        by = [ALL]
    if not agg_out:
        b.compute(ONE, ex.Lit(0, 0, 1))
        agg_out.append({"column": ONE, "func": "count", "alias": NOTHING})

    keys_out = [{"column": col, "func": "min", "alias": alias} for col, alias in order_keys or []]
    # the semi-additive aggregates: one plan for each distinct list (columns computed before the chain is cut)
    plain = [g for g, a in zip(agg_out, aggregates) if not a.semi] if aggregates else list(agg_out)
    semi_plans: list[_SemiPlan] = []
    for sig in dict.fromkeys(a.semi for a in aggregates if a.semi):
        mine = [g for g, a in zip(agg_out, aggregates) if a.semi == sig]
        plan = _semi_plan(b, sig, by, mine)
        if plan.steps:
            semi_plans.append(plan)
            if any(take == "avg" for _, take, _ in plan.steps):
                for g in mine:
                    agg_kinds[g["alias"]] = rsql.FLOAT
        else:  # every attribute of the list is asked at its own grain: nothing to collapse, a plain aggregate
            plain.extend(mine)
    # the keys of the order ride on a branch that has the groups anyway: the plain one, or (with semi-additive measures only: a
    # plain branch for them alone would read the groups with no date back in) the first semi-additive branch
    keys_in_plain = bool(plain) or not semi_plans
    if keys_in_plain:
        plain = [*plain, *keys_out]

    roots = None
    if scoped:
        roots = {*by, *(g["column"] for g in agg_out), *(g["column"] for g in keys_out), *(f["params"]["column"] for f, _ in filters),
                 *(fine for p in semi_plans for _, _, fine in p.steps)}
    bucket, key, ops, tables = b.chain(by, filters, roots)
    if not semi_plans:
        ops.append({"type": "group_by", "params": {"by": by, "aggregations": [*agg_out, *keys_out]}})
    else:
        base = ops
        branches = ([_plain_ops(by, plain)] if plain else []) + [
            _semi_ops(by, p, keys_out if not keys_in_plain and i == 0 else []) for i, p in enumerate(semi_plans)]
        ops = [*base, *branches[0]]
        for extra in branches[1:]:
            # the other branches read the same tables again, each from its own copy of the chain; the
            # groups are the same everywhere, so the union is folded on the attributes: one row each,
            # every column with its single value (a column no branch computes there is NULL)
            ops.append({"type": "union", "params": {"right": {"source": {"bucket": bucket, "key": key},
                                                             "operations": [*copy.deepcopy(base), *extra]}}})
        ops.append({"type": "group_by", "params": {"by": by, "aggregations": [
            {"column": g["alias"], "func": "max", "alias": g["alias"]} for g in [*agg_out, *keys_out]]}})
    return _Grouped(bucket, key, ops, tables, by, agg_kinds)


def _from_parts(agg: "semagg.AggInput", aggregates: list[formulas.Aggregate],
                measures: list[tuple[str, ex.Node]]) -> tuple[list[formulas.Aggregate], list[tuple[str, ex.Node]]]:
    """The aggregates of a question as an aggregate table gives them: an average is two (its sum and its
    count, `<column>__s` and `<column>__n`) and the formula around it divides them."""
    out: list[formulas.Aggregate] = []
    ratios: dict[str, ex.Node] = {}
    for a in aggregates:
        if a.func == "mean":
            out.append(formulas.Aggregate(f"{a.column}__s", "sum", a.arg, a.semi))
            out.append(formulas.Aggregate(f"{a.column}__n", "count", a.arg, a.semi))
            ratios[a.column] = semagg.mean_of(a.column)
        else:
            out.append(a)
    return out, [(name, semagg.substitute(node, ratios)) for name, node in measures]


@dataclass
class _SemiPlan:
    """The collapse of the aggregates that share a semi-additive list."""

    aggs: list[dict]  # the group_by's aggregations (column, func, alias), as the fine grouping runs them
    steps: list[tuple[str, str, str]]  # (attribute, take, fine column), in the list's order, those still to collapse


def _semi_plan(b: "_Build", sig: tuple, asked: list[str], aggs: list[dict]) -> _SemiPlan:
    """Which attributes of a measure's list are collapsed in THIS question, and at which column.
    An attribute asked at its own grain (the attribute, or its `day` level) is not collapsed: it is in the
    grouping already. One asked at a coarser level (`Data.month`), or not asked, is: its fine column is the
    attribute itself (a date at the day, a date-time at its `day` level), which the fine grouping adds."""
    steps: list[tuple[str, str, str]] = []
    for name, take in sig:
        if take not in TAKES:
            raise ModelError(f"the take «{take}» of «{name}» is not one of {', '.join(TAKES)}")
        a = b.model.attribute(name)
        if a is None:
            raise ModelError(f"there is no attribute «{name}» in the model (a semi-additive list names an attribute, not a date level)")
        if b.model.crosses_many(a.table):
            raise ModelError(f"the attribute «{name}» is beyond a many-to-many join: a semi-additive measure cannot take its first or last by it")
        base = b.attribute(name)
        kind = b.kinds[base]
        if kind == rsql.BOOL:
            raise ModelError(f"the attribute «{name}» is a condition: a semi-additive measure cannot take its first or last by it")
        own = [base]
        fine = base
        if a.dates and kind in (rsql.DATE, rsql.DATETIME):
            day = b.attribute(f"{name}.day")
            own.append(day)
            if kind == rsql.DATETIME:
                fine = day
        if any(c in asked for c in own):
            continue
        if any(fine == f for _, _, f in steps):
            raise ModelError(f"the attribute «{name}» is twice in a semi-additive list")
        steps.append((name, take, fine))
    return _SemiPlan(aggs, steps)


def _plain_ops(by: list[str], aggs: list[dict]) -> list[dict]:
    return [{"type": "group_by", "params": {"by": by, "aggregations": aggs}}]


_TAKE_FUNC = {"min": "min", "max": "max", "avg": "mean", "sum": "sum"}


def _semi_ops(by: list[str], plan: _SemiPlan, keys: list[dict] | None = None) -> list[dict]:
    """The two steps. First one grouping at the grain of the question plus every attribute still to collapse
    (rows with no value in one of them are not part of the measure). Then the collapse, one attribute at a
    time FROM THE LAST OF THE LIST TO THE FIRST, each with its take, within the groups of what remains. The
    names of what is carried change at every step (`__f`, `__s<n>`), the last step gives the aggregates' own. `keys`: the minimum of
    the keys of the order (`sort_by`), carried through every step as an aggregate that is taken the minimum of."""
    keys = keys or []
    fine = [f for _, _, f in plan.steps]
    ops: list[dict] = [{"type": "filter", "params": {"column": f, "operator": "is_not_null"}} for f in fine]
    ops.append({"type": "group_by", "params": {"by": [*by, *fine], "aggregations": [
        {"column": g["column"], "func": g["func"], "alias": f"{g['alias']}__f"} for g in plan.aggs
    ] + [{"column": k["column"], "func": "min", "alias": f"{k['alias']}__f"} for k in keys]}})
    for i in range(len(plan.steps) - 1, -1, -1):
        _, take, order = plan.steps[i]
        src = (lambda g: f"{g['alias']}__f") if i == len(plan.steps) - 1 else (lambda g, i=i: f"{g['alias']}__s{i + 1}")
        dst = (lambda g: g["alias"]) if i == 0 else (lambda g, i=i: f"{g['alias']}__s{i}")
        aggs = []
        for g in plan.aggs:
            if take in ("last", "first"):
                aggs.append({"column": src(g), "func": "arg_max" if take == "last" else "arg_min", "by": order, "alias": dst(g)})
            else:
                aggs.append({"column": src(g), "func": _TAKE_FUNC[take], "alias": dst(g)})
        for k in keys:
            aggs.append({"column": src(k), "func": "min", "alias": dst(k)})
        ops.append({"type": "group_by", "params": {"by": [*by, *fine[:i]], "aggregations": aggs}})
    return ops


def _sort_keys(question: Question, answer: list[str], attributes: list[str]) -> list[tuple[str, bool]]:
    """The sort of the answer: what was asked, then the attributes (so that two askings give the same
    rows, and the groups cut by the limit are the same)."""
    keys: list[tuple[str, bool]] = []
    for s in question.sort:
        by = s.get("by")
        direction = s.get("direction") or "asc"
        direction = direction.lower() if isinstance(direction, str) else direction
        if by not in answer:
            raise ModelError(f"the answer is sorted by «{by}»: ask for it too, as a measure or an attribute")
        if direction not in ("asc", "desc"):
            raise ModelError(f"the sort's direction is asc or desc, not «{direction}»")
        if all(k != by for k, _ in keys):
            keys.append((by, direction == "desc"))
    keys.extend((a, False) for a in attributes if all(k != a for k, _ in keys))
    return keys


def compile_flatten(model: Model, schemas: dict[str, Schema | None], sources: dict[str, dict], *,
                    engine: str | None = None, now: datetime | None = None) -> Plan:
    """The wide table of a materialized model: the facts' rows, every attribute as a column named
    after it (its date levels too), then the columns the measures read as `alias.column`.

    Which attributes: all of them, the hidden ones too. A hidden attribute is only not offered alone
    in the designer: a filter, a hierarchy, a row rule or a semi-additive list may still use it, and
    a question over the written table must answer as the live one does. Which tables: those that
    give a column (a table that gives none is not joined)."""
    b = _setup(model, schemas, sources, engine, now, None)
    wanted = {a.name for a in model.attributes}
    columns: list[Column] = []
    names: list[str] = []
    for a in model.attributes:
        if a.name not in wanted:
            continue
        if model.crosses_many(a.table):
            continue  # across a bridge a fact row has several values: a question that uses it reads the tables (see `bridge_join`)
        if a.name in b.volatile:
            # TODAY() is the day of the QUESTION, not of the run: the table holds the columns the attribute reads and every question works it out
            node = formulas.parse(a.expression)
            for f in sorted(ex.fields_of(node)):
                parts = semcheck.split_field(f)
                if parts is None or model.table(parts[0]) is None:
                    raise ModelError(f"attribute «{a.name}»: [{f}] is no column of any table of the model")
                col = b.use(*parts)
                if col not in names:
                    names.append(col)
                    columns.append(Column(col, kind_name(b.kinds[col])))
            continue
        col = b.attribute(a.name)
        names.append(col)
        columns.append(Column(col, kind_name(b.kinds[col])))
        if a.dates:
            for lv in DATE_LEVELS:
                col = b.attribute(f"{a.name}.{lv}")
                names.append(col)
                columns.append(Column(col, kind_name(b.kinds[col])))
    for m in model.measures:
        tree = _expanded(model, m.name)
        _refuse_beyond_many(model, m.name, tree)
        for f in sorted(formulas.aggregate_fields(tree)):
            parts = semcheck.split_field(f)
            if parts is None or model.table(parts[0]) is None:
                raise ModelError(f"measure «{m.name}»: [{f}] is no column of any table of the model")
            col = b.use(*parts)
            if col not in names:
                names.append(col)
                columns.append(Column(col, kind_name(b.kinds[col])))
    if len(set(names)) != len(names):
        dup = next(n for n in names if names.count(n) > 1)
        raise ModelError(f"Two columns of the table would be named «{dup}»: rename the attribute")
    bucket, key, ops, tables = b.chain()
    # Written in the order the questions filter by (layout.py): the rows that a rule or a range of dates lets
    # through sit together, so the engines read a few row groups and not the whole file. Before the `select`, so
    # the sort may use any column the chain has; ascending, NULLs last, on every engine (operations.sort_keys).
    wide = wide_layout(model, columns)
    # not on BigQuery: an ORDER BY without a LIMIT does not keep the order of what is downloaded, and costs
    # the «Resources exceeded» of a sort of everything
    if wide["order_by"] and b.engine != "bigquery":
        ops.append({"type": "sort", "params": {"by": wide["order_by"], "descending": [False] * len(wide["order_by"])}})
    ops.append({"type": "select", "params": {"columns": names}})
    return Plan(bucket, key, ops, columns, tables, layout=wide)


_KIND_OF_NAME = {v: k for k, v in _KIND_NAME.items() if k != rsql.NUM}


def compile_aggregate(model: Model, schemas: dict[str, Schema | None], sources: dict[str, dict], name: str, wide: dict, *,
                      engine: str | None = None, now: datetime | None = None) -> Plan:
    """The chain an aggregate of the model is written with. It is worked out FROM THE WIDE TABLE the same task has just
    written (`wide`: {bucket, key}), with the columns `compile_flatten` gives it: one grouping by the grain with every
    part of the measures (aggregates.py), the grain's columns named as the attributes and the date levels are, the
    parts `__tab_p<i>`. The wide table is what a question over a materialized model reads, so an aggregate agrees
    with it by construction (a key that repeats included), and the tables are read once for the run, not once more
    for each aggregate. No row rules and no filters: they are applied when it is read."""
    ag = model.aggregate(name)
    if ag is None:
        raise ModelError(f"there is no aggregate «{name}» in the model")
    if not ag.grain:
        raise ModelError(f"the aggregate «{name}» has no grain")
    if not (isinstance(wide, dict) and wide.get("bucket") and wide.get("key")):
        raise ModelError("An aggregate is written from the wide table: say where it is, as {bucket, key}")
    flat_plan = compile_flatten(model, schemas, sources, engine=engine, now=now)
    b = _setup(model, schemas, sources, engine, now, {"bucket": wide["bucket"], "key": wide["key"], "columns": {}})
    for c in flat_plan.columns:
        b.kinds[c.name] = _KIND_OF_NAME.get(c.kind, rsql.TEXT)
    by = [b.attribute(g) for g in ag.grain]
    if len(set(by)) != len(by):
        raise ModelError(f"the grain of «{name}» names the same column twice")
    parts = semagg.stored_parts(model)
    agg_out: list[dict] = []
    kinds: dict[str, str] = {}
    for p in parts:
        col, arg_kind = _arg_column(b, p.arg, len(agg_out))
        agg_out.append({"column": col, "func": p.func, "alias": p.column})
        kinds[p.column] = _agg_kind(p.func, arg_kind)
    bucket, key, ops, tables = b.chain()
    ops.append({"type": "group_by", "params": {"by": by, "aggregations": agg_out}})
    names = [*by, *(p.column for p in parts)]
    ops.append({"type": "select", "params": {"columns": names}})
    # sorted like the wide table is: the grain's columns the wide table is sorted by first, in its order, then
    # the others in the grain's order. An aggregate is small: only its order is kept, there is no copy of it.
    first = [c for c in (flat_plan.layout or {}).get("order_by", []) if c in by]
    ordered = [*first, *(c for c in by if c not in first)]
    if b.engine != "bigquery":  # as the wide table: see compile_flatten
        ops.append({"type": "sort", "params": {"by": ordered, "descending": [False] * len(ordered)}})
    columns = [Column(n, kind_name(b.kinds[n])) for n in by] + [Column(p.column, kind_name(kinds[p.column])) for p in parts]
    return Plan(bucket, key, ops, columns, tables, None, b.warnings, name, semagg.parts_signature(model))
