"""Aggregates (docs/specs/semantic-models.md, «Aggregates»): the model summed at a grain the author chose, a
table of thousands of rows that answers a question in place of the millions of the facts.

What is written. For an aggregate with grain G, one row for each combination of G's values, with the grain
columns (named as the attributes and the date levels are) and the PARTS every measure of the model is made
of, each one a plain aggregate of the facts' rows at that grain:

    SUM(x)  COUNT(x)  MIN(x)  MAX(x)  COUNTDISTINCT(x)      one column each, `__tab_p<i>`
    AVG(x)                                                  two: the SUM(x) and the COUNT(x)

A part is kept once however many measures use it (`SUM([sales.amount])` in three measures is one column).
The parts are found from the measures with the same expansion a question uses, so the file that was written
and the question that reads it agree on which column is which, by the model alone (the published version).

What is read. A question is asked of an aggregate that COVERS it (which one: paths.py), and is rebuilt from the parts:
sums and counts are added up, minima and maxima taken again, an average is the sum of the sums over the sum
of the counts, and the arithmetic around the aggregates is computed after, as always. The answer is the one
the tables give (the tests compare the two on every engine). What makes an aggregate unable to answer:

- an attribute of the rows, the columns or a filter that is not in the grain (a date level is also found
  when the grain holds its date: the level is computed from it);
- a row rule that is not `*` for the asker, on an attribute that is not in the grain: the rule filters rows,
  and the aggregate has no row of that attribute any more;
- COUNTDISTINCT unless the question's groups are exactly the grain (the distinct values of two groups
  cannot be added; there are no approximate counts); a measure that looks outside its cell (`TOTAL`, `PERCENT`,
  `UNFILTERED`, `PREVIOUSYEAR`, `YTD`, compile.py) reads the data once more for each context, and every one of those reads must be covered by
  these same rules, with the groups of its own: `TOTAL([Clienti])` is read from the tables, `[Ricavi] / TOTAL([Ricavi])`
  is answered from an aggregate that covers the question; `RUNNING` and `PREVIOUS` read no more data: they are windows
  over the grouped rows, and their parts (an average as its sum and its count) are those the aggregate holds;
- a semi-additive measure unless the grain holds every attribute of its list (the collapse needs the values
  of each of them), and then only over sums, counts, minima and maxima (an average of the values along an
  attribute would need its sum and count at each of them, and is read from the tables).

Anything else is read from the tables as before: an aggregate is only ever a faster way to the same answer.
"""
from __future__ import annotations

import logging
import hashlib
from dataclasses import dataclass
from typing import Any

from app.reports import expressions as ex
from app.semantic import formulas
from app.semantic.model import Aggregate, Model, ModelError

logger = logging.getLogger(__name__)

# the aggregate each stored function is read with, from the finer grain to the one asked
REAGGREGATE = {"sum": "sum", "count": "sum", "min": "min", "max": "max", "n_unique": "max"}
# a semi-additive measure can be rebuilt from these
SEMI_FUNCS = ("sum", "count", "min", "max")
ROWS = "count:"  # the key of COUNT(): the rows of each group, always stored


@dataclass(frozen=True)
class Part:
    key: str  # `func:canonical argument`: one column however many measures use it
    func: str  # the group_by function: sum count min max n_unique
    arg: ex.Node | None  # None: the rows themselves
    column: str  # the column of the written table


def part_key(func: str, arg: ex.Node | None) -> str:
    return f"{func}:{ex.canon(arg) if arg is not None else ''}"


def measure_aggregates(model: Model, name: str) -> list[formulas.Aggregate]:
    """The aggregates of a measure written out with the measures it uses (a ModelError when it does not read)."""
    from app.semantic.compile import _expanded

    return formulas.all_aggregates(_expanded(model, name))


def volatile(node: ex.Node | None) -> bool:
    """Whether a formula depends on the moment it is worked out (`TODAY()`): a part written once would freeze it,
    so such a part is never stored and the measures that use it are read from the table. (`NOW` is refused by a model.)"""
    return node is not None and any(isinstance(n, ex.Call) and n.name == "TODAY" for n in formulas._walk(node))


def volatile_attributes(model: Model) -> set[str]:
    """The calculated attributes that depend on the moment (`TODAY()`): their value is worked out for each question, so the
    wide table does not hold them (nor their date levels) and an aggregate never answers a question that needs one."""
    out: set[str] = set()
    for a in model.attributes:
        if a.expression:
            try:
                if volatile(formulas.parse(a.expression)):
                    out.add(a.name)
            except formulas.FormulaError:
                continue
    return out


def parts_signature(model: Model) -> str:
    """A short hash of the parts, in their order, with the column of each: what an aggregate file was written with.
    The run records it, and a question offered the file compares it with what the model would write now: after an
    upgrade changed the order or the canonical form of a part, the columns would be read by position, wrongly."""
    text = "\n".join(f"{p.column}={p.key}" for p in stored_parts(model))
    return hashlib.sha256(text.encode()).hexdigest()[:16]


def stored_parts(model: Model) -> list[Part]:
    """The parts of every measure of the model, in a fixed order: what an aggregate holds. A measure that does
    not read is left out (the check says why), and COUNT() is always there, so that an aggregate of a model
    with no measure still has a column to write."""
    if model.parts is not None:
        return model.parts
    parts: dict[str, Part] = {}

    def add(func: str, arg: ex.Node | None) -> None:
        key = part_key(func, arg)
        if key not in parts:
            parts[key] = Part(key, func, arg, f"__tab_p{len(parts)}")

    add("count", None)
    for m in model.measures:
        try:
            aggs = measure_aggregates(model, m.name)
        except (ModelError, formulas.FormulaError):
            continue
        for a in aggs:
            if volatile(a.arg):
                continue
            for func in (("sum", "count") if a.func == "mean" else (a.func,)):
                add(func, a.arg)
    model.parts = list(parts.values())
    return model.parts


@dataclass
class AggInput:
    """An aggregate chosen for a question: where it is, what it holds, and which column is which part."""

    name: str
    bucket: str
    key: str
    grain: tuple[str, ...]
    columns: dict[str, str]  # name → the engine's type name
    parts: dict[str, Part]  # part key → part

    def as_flat(self) -> dict:
        return {"bucket": self.bucket, "key": self.key, "columns": self.columns}

    def part(self, func: str, arg: ex.Node | None) -> Part:
        p = self.parts.get(part_key(func, arg))
        if p is None:
            raise ModelError(f"The aggregate «{self.name}» holds no «{func}» of that: write the aggregates again")
        return p


# ── which aggregate answers a question ───────────────────────────────────────
def _in_grain(model: Model, grain: set[str], name: str) -> bool:
    """The attribute (or date level) is a column of the grain, or a level of a date that is."""
    if name in grain:
        return True
    try:
        a, level = model.level(name)
    except ModelError:
        return False
    return level is not None and a.name in grain


def _groups(model: Model, question: Any, name: str) -> list[tuple[set[str], list[formulas.Aggregate]]]:
    """The aggregates of a measure for each read of the data it makes in THIS question: the main chain (grouped by the
    question's attributes and columns) and one for each context function it has (grouped by the attributes that context
    keeps, context.py): `[(the columns grouped by, the aggregates)]`."""
    from app.semantic import context as semcontext
    from app.semantic.compile import _expanded

    calls: list[formulas.ContextCall] = []
    cut = formulas.cut_context(_expanded(model, name), calls)
    main: list[formulas.Aggregate] = []
    index: dict[str, str] = {}
    formulas.split(cut, main, index)
    for c in calls:
        if c.is_window:  # a window runs over the main's rows: its measure's parts are the main's (an average as its sum and count)
            semcontext.partition(model, question, c, name)  # the names are the question's
            formulas.check_accumulable(c, name)
            formulas.split(formulas.running_parts(c.arg) if c.func == "RUNNING" else c.arg, main, index)
    out = [({*question.attributes, *question.columns}, main)]
    for c in calls:
        if c.is_window:
            continue
        aggs: list[formulas.Aggregate] = []
        if c.func == "YTD" or c.nested:  # a year to date accumulates the parts of its measure (an average as its sum and its count)
            formulas.check_accumulable(c, name)
            formulas.split(formulas.running_parts(c.arg), aggs, {})
        else:
            formulas.split(c.arg, aggs, {})
        out.append((set(semcontext.resolve(model, question, c, name).kept), aggs))
    return out


def _ytd_dates(model: Model, question: Any, name: str) -> list[str]:
    """The date attributes the `YTD` calls of a measure follow in this question."""
    from app.semantic import context as semcontext
    from app.semantic.compile import _expanded

    calls: list[formulas.ContextCall] = []
    formulas.cut_context(_expanded(model, name), calls)
    return [d for c in calls if (c.func == "YTD" or c.nested) and (d := semcontext.resolve(model, question, c, name).ytd) is not None]


def _base_name(model: Model, name: str) -> str:
    """The attribute a name is about (the date level `Data.month` is about `Data`)."""
    try:
        return model.level(name)[0].name
    except ModelError:
        return name


def covers(model: Model, ag: Aggregate, question: Any, rules: list | None, columns: dict[str, str] | None = None) -> bool:
    """Whether the aggregate can answer the question exactly (see the module's text). `columns`: what the
    written file holds, to verify; None skips that (the first, cheap pass)."""
    grain = set(ag.grain)
    asked = [*question.attributes, *question.columns]
    # an attribute ordered by another (`sort_by`) needs the key in the grain too (the pivot's columns keep the order of their values)
    keys = list(model.sort_keys(question.attributes, getattr(question, "across", None) or ()).values())
    needed = [*asked, *keys, *[f.get("attribute") for f in question.filters if isinstance(f, dict)]]
    if not all(isinstance(n, str) and _in_grain(model, grain, n) for n in needed):
        return False
    # across a bridge a fact row is in several groups: an aggregate (one row of the facts in one group) cannot answer
    if any(model.crosses_many(model.level(n)[0].table) for n in needed if isinstance(n, str)):
        return False
    moving = volatile_attributes(model)
    if moving:
        # an aggregate holds the value an attribute had on the day of the run: a question that needs one reads the wide table
        names = [*needed, *(r.attribute for r, v in zip(model.row_rules, rules or []) if not v.star)]
        if any(isinstance(n, str) and _base_name(model, n) in moving for n in names):
            return False
    for rule, values in zip(model.row_rules, rules or []):
        if not values.star and rule.attribute not in grain:
            return False
    parts = {p.key for p in stored_parts(model)}
    for name in question.measures:
        # a year to date reads the year of the cells (the grain's year, or the date): the widened filters are on the year level
        try:
            dates = _ytd_dates(model, question, name)
        except (ModelError, formulas.FormulaError):
            return False
        if any(not _in_grain(model, grain, f"{d}.year") for d in dates):
            return False
        try:
            groups = _groups(model, question, name)
        except (ModelError, formulas.FormulaError):
            return False
        # the main chain and every branch of the measure (a context function's): each one needs its parts, a distinct count
        # only at exactly the grain (the distinct values of two groups cannot be added), a semi-additive aggregate the
        # attributes of its list in the grain
        for groups_by, aggs in groups:
            for a in aggs:
                funcs = ("sum", "count") if a.func == "mean" else (a.func,)
                if any(part_key(f, a.arg) not in parts for f in funcs):
                    return False
                if a.func == "n_unique" and groups_by != grain:
                    return False
                if a.semi:
                    if a.func not in SEMI_FUNCS or any(attr not in grain for attr, _ in a.semi):
                        return False
    if columns is not None:
        wanted = [*ag.grain, *(p.column for p in stored_parts(model))]
        if any(c not in columns for c in wanted):
            return False
    return True


@dataclass(frozen=True)
class Offered:
    """An aggregate the gateway offers that covers the question: `rows` None when the run did not say."""

    aggregate: Aggregate
    bucket: str
    key: str
    rows: int | None


def covering(model: Model, offered: Any, question: Any, rules: list | None) -> list[Offered]:
    """The aggregates the gateway offers (`[{name, bucket, key, parts, grain?, rows?}]`, those written from the version
    being asked) that cover the question, from the smallest. `grain` is said of those the run worked out by itself
    (suggest.py); the author's are found in the model by name."""
    if not isinstance(offered, list) or not offered:
        return []
    out = []
    signature = parts_signature(model)
    for o in offered:
        if not (isinstance(o, dict) and o.get("bucket") and o.get("key")) or o.get("parts") != signature:
            continue
        name, grain = str(o.get("name")), o.get("grain")
        if isinstance(grain, list) and all(isinstance(g, str) for g in grain):
            ag: Aggregate | None = Aggregate(name, tuple(grain))
        else:
            ag = model.aggregate(name)
        if ag is None or not ag.grain or not covers(model, ag, question, rules):
            continue
        rows = o.get("rows")
        out.append(Offered(ag, o["bucket"], o["key"], rows if isinstance(rows, int) and not isinstance(rows, bool) else None))
    out.sort(key=lambda c: (float("inf") if c.rows is None else c.rows, len(c.aggregate.grain), c.aggregate.name))
    return out


def opened(model: Model, found: Offered, question: Any, rules: list | None, read_schema: Any) -> AggInput | None:
    """The aggregate with the columns its file really holds. `read_schema(source)` is the engine's read of them; a file that
    is gone, does not read or lacks a column is None (another table answers), never an error."""
    ag = found.aggregate
    try:
        columns = read_schema({"bucket": found.bucket, "key": found.key}).columns
    except Exception as e:  # noqa: BLE001 — a file that cannot be read is a reason to read another table, said in the log
        from app.semantic.service import _not_the_interruption

        _not_the_interruption(e)
        logger.info("semantic aggregate %s not read: %s", ag.name, e)
        return None
    if not covers(model, ag, question, rules, columns):
        return None
    return AggInput(ag.name, found.bucket, found.key, ag.grain, columns, {p.key: p for p in stored_parts(model)})


def substitute(node: ex.Node, mapping: dict[str, ex.Node]) -> ex.Node:
    """The formula with every field named in `mapping` replaced by the node it maps to."""
    if isinstance(node, ex.Field):
        return mapping.get(node.name, node)
    if formulas.is_aggregate_call(node):
        return node  # a leaf, and a SemiCall stays one
    if isinstance(node, ex.Call):
        return ex.Call(node.pos, node.end, node.name, tuple(substitute(a, mapping) for a in node.args))
    if isinstance(node, ex.Unary):
        return ex.Unary(node.pos, node.end, node.op, substitute(node.arg, mapping))
    if isinstance(node, ex.Binary):
        return ex.Binary(node.pos, node.end, node.op, substitute(node.left, mapping), substitute(node.right, mapping))
    return node


def mean_of(column: str) -> ex.Node:
    """An average rebuilt: the sum of the sums over the sum of the counts (a NULL where there is no value)."""
    return ex.Binary(0, 0, "/", ex.Field(0, 0, f"{column}__s"), ex.Field(0, 0, f"{column}__n"))

