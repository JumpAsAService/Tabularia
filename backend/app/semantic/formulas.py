"""The formulas of a model: read with the report language's parser, checked with its checker.

There is one parser and one checker (`app/reports/expressions.py`); what a model adds is
which of its functions are allowed, and where a field may stand:

- a MEASURE is an aggregate (`SUM([sales.amount])`) with arithmetic and functions around it,
  and every field sits inside an aggregate; another measure is named without a table,
  `[Ricavi]`, and is expanded before anything else (no cycles);
- a calculated ATTRIBUTE is an expression of one row, with no aggregate, over the fields of
  its own table and of the tables on its join path to the facts;
- an aggregate has ONE argument of data (`SUM([sales.amount])`, `COUNT()`, `SUMIF(cond, x)`,
  `COUNTIF(cond)`): the form of the reports with a dataset or a group named after it
  (`SUM([amount], "orders")`) is refused;
- a function outside `sqltext.FUNCTIONS` is refused, naming it.
"""
from __future__ import annotations

from dataclasses import dataclass

from app.reports import expressions as ex
from app.semantic import sqltext
from app.semantic.model import Model

# the aggregate of the group_by operation each one is
GROUP_FUNC = {"SUM": "sum", "AVG": "mean", "MIN": "min", "MAX": "max", "COUNT": "count", "COUNTDISTINCT": "n_unique"}
# the arguments each aggregate takes: (fewest, most)
_ARGS = {"SUM": (1, 1), "AVG": (1, 1), "MIN": (1, 1), "MAX": (1, 1), "COUNTDISTINCT": (1, 1), "COUNT": (0, 1),
         "SUMIF": (2, 2), "COUNTIF": (1, 1)}


class FormulaError(ValueError):
    """A mistake in a formula; `pos` and `length` locate it in the text when they are known."""

    def __init__(self, message: str, pos: int | None = None, length: int | None = None):
        super().__init__(message)
        self.message, self.pos, self.length = message, pos, length


@dataclass(frozen=True, slots=True, eq=False)
class SemiCall(ex.Call):
    """An aggregate call of a semi-additive measure: the call, and the measure's `semi_additive` list
    ((attribute, take), in the author's order) it is collapsed with."""

    semi: tuple = ()


def parse(text: str) -> ex.Node:
    try:
        return ex.parse(text)
    except ex.ExpressionError as e:
        raise FormulaError(e.message, e.pos, e.length) from None


def bracket(name: str) -> str:
    """A field written as the language reads it: `[name]`, a closing bracket doubled."""
    return "[" + name.replace("]", "]]") + "]"


def _children(node: ex.Node) -> tuple[ex.Node, ...]:
    if isinstance(node, ex.Call):
        return node.args
    if isinstance(node, ex.Unary):
        return (node.arg,)
    if isinstance(node, ex.Binary):
        return (node.left, node.right)
    return ()


def _at(node: ex.Node) -> tuple[int, int]:
    return node.pos, max(node.end - node.pos, 0)


def scan(node: ex.Node, aggregates: bool) -> None:
    """The closed list: what a model's formula may call, and how an aggregate is written."""
    stack = [node]
    while stack:
        n = stack.pop()
        if isinstance(n, ex.Placeholder):
            raise FormulaError("placeholders such as {today} are not part of a model's formulas: use TODAY()", *_at(n))
        if isinstance(n, ex.Call):
            name = n.name
            if name in sqltext.REFUSED:
                raise FormulaError(f"{name} is not available in a model: {sqltext.REFUSED[name]}", n.pos, len(name))
            if name not in sqltext.FUNCTIONS:
                raise FormulaError(f"{name} is not a function a model can use", n.pos, len(name))
            if name in sqltext.AGGREGATE_FUNCTIONS:
                if not aggregates:
                    raise FormulaError(f"{name}: an aggregate cannot be written in a calculated attribute, "
                                       "which works on one row", n.pos, len(name))
                lo, hi = _ARGS[name]
                if not lo <= len(n.args) <= hi:
                    extra = " (the form with a dataset or a group named, as in the reports, is not available)" \
                        if len(n.args) > hi else ""
                    raise FormulaError(f"{name} takes {lo if lo == hi else f'{lo} to {hi}'} argument"
                                       f"{'' if hi == 1 else 's'}, {len(n.args)} given{extra}", n.pos, len(name))
                for a in n.args:
                    for inner in _walk(a):
                        if isinstance(inner, ex.Call) and inner.name in sqltext.AGGREGATE_FUNCTIONS:
                            raise FormulaError(f"{inner.name} inside {name}: write one aggregate at a time", *_at(inner))
        stack.extend(_children(n))


def _walk(node: ex.Node):
    stack = [node]
    while stack:
        n = stack.pop()
        yield n
        stack.extend(_children(n))


def is_aggregate_call(n: ex.Node) -> bool:
    return isinstance(n, ex.Call) and n.name in sqltext.AGGREGATE_FUNCTIONS


# The most nodes a measure may have once the measures it uses are written out. Each use is a copy, so a chain of
# measures that each use the one before twice doubles at every step: 30 of them would be a thousand million nodes,
# and the worker would never finish writing them. A measure a person writes is far from it.
MAX_EXPANDED_NODES = 5_000


def expand(node: ex.Node, model: Model, stack: tuple[str, ...] = (), top: bool = True,
           semi: tuple | None = None, budget: list[int] | None = None) -> tuple[ex.Node, bool]:
    """A measure's tree with every `[Name]` outside an aggregate replaced by that measure's own tree.
    Returns it and whether anything was replaced. FormulaError for a field outside an aggregate
    that names no measure, a cycle, or an unknown measure. `stack`: the measures being expanded, the one
    whose text this is first; `top`: the positions of the errors are those of this text (not of a measure's it uses).
    The aggregates written in the text of a semi-additive measure come out as `SemiCall`s with its list (`semi`:
    the list of the measure whose text this is, the first of `stack` when not given); those of a measure it
    uses keep that measure's own list."""
    changed = False
    if budget is None:
        budget = [MAX_EXPANDED_NODES]
    if semi is None:
        own = model.measure(stack[0]) if stack else None
        semi = own.semi_additive if own is not None else ()

    def where(n: ex.Node) -> tuple[int | None, int | None]:
        return _at(n) if top else (None, None)

    def walk(n: ex.Node, inside: bool) -> ex.Node:
        nonlocal changed
        budget[0] -= 1
        if budget[0] < 0:
            raise FormulaError(f"the measure is too large once the measures it uses are written out (more than "
                               f"{MAX_EXPANDED_NODES} parts): use fewer measures inside one another", *where(node))
        if isinstance(n, ex.Field):
            if inside:
                return n
            m = model.measure(n.name)
            if m is None:
                if "." in n.name:
                    raise FormulaError(f"{bracket(n.name)} must be inside an aggregate, as SUM({bracket(n.name)})", *where(n))
                known = model.attribute(n.name)
                why = " (it is an attribute: a measure cannot use one)" if known else ""
                raise FormulaError(f"there is no measure {bracket(n.name)}{why}", *where(n))
            if m.name in stack:
                chain = " → ".join([*stack[stack.index(m.name):], m.name])
                raise FormulaError(f"the measures use each other in a circle: {chain}", *where(n))
            try:
                sub = parse(m.expression)
                scan(sub, True)
            except FormulaError as e:  # said where it is used, naming the measure it is in
                raise FormulaError(f"in {bracket(m.name)}: {e.message}", *where(n)) from None
            tree, _ = expand(sub, model, (*stack, m.name), top=False, semi=m.semi_additive, budget=budget)
            changed = True
            return tree
        if isinstance(n, ex.Call):
            inner = inside or n.name in sqltext.AGGREGATE_FUNCTIONS
            args = tuple(walk(a, inner) for a in n.args)
            if semi and n.name in sqltext.AGGREGATE_FUNCTIONS:
                return SemiCall(n.pos, n.end, n.name, args, semi)
            return ex.Call(n.pos, n.end, n.name, args)
        if isinstance(n, ex.Unary):
            return ex.Unary(n.pos, n.end, n.op, walk(n.arg, inside))
        if isinstance(n, ex.Binary):
            return ex.Binary(n.pos, n.end, n.op, walk(n.left, inside), walk(n.right, inside))
        return n

    out = walk(node, False)
    return out, changed


def aggregate_fields(node: ex.Node) -> set[str]:
    """The fields that sit inside the aggregates of an (expanded) measure."""
    out: set[str] = set()
    for n in _walk(node):
        if is_aggregate_call(n):
            for a in n.args:  # type: ignore[union-attr]
                out |= ex.fields_of(a)
    return out


def has_aggregate(node: ex.Node) -> bool:
    return any(is_aggregate_call(n) for n in _walk(node))


def type_of(node: ex.Node, fields: dict[str, str], aggregates: bool) -> str:
    """The checker's type of the formula, over `fields` (name → the engine's type name)."""
    try:
        return ex.check(node, ex.Env(fields=fields, aggregates=aggregates))
    except ex.ExpressionError as e:
        raise FormulaError(e.message, e.pos, e.length) from None


# ── a measure split into its aggregates and the arithmetic around them ───────
@dataclass
class Aggregate:
    column: str  # the name of its column after the grouping
    func: str  # group_by's: sum mean min max count n_unique
    arg: ex.Node | None  # None: the rows themselves (COUNT())
    semi: tuple = ()  # the semi-additive list it is collapsed with, ((attribute, take), …); () = plain


def split(node: ex.Node, aggregates: list[Aggregate], index: dict[str, str]) -> ex.Node:
    """`node` with every aggregate call replaced by the field of the column that holds it after
    the grouping. The aggregates are added to `aggregates` once each, by what they compute
    (`index`: canonical text → column), so two measures that sum the same thing share a column."""
    if is_aggregate_call(node):
        name, arg = ex.measure(node, False)  # type: ignore[arg-type]
        semi = getattr(node, "semi", ())
        key = f"{name}:{ex.canon(arg) if arg is not None else ''}" + (f":{semi!r}" if semi else "")
        if key not in index:
            index[key] = f"__tab_g{len(aggregates)}"
            aggregates.append(Aggregate(index[key], GROUP_FUNC[name], arg, semi))
        return ex.Field(node.pos, node.end, index[key])
    if isinstance(node, ex.Call):
        return ex.Call(node.pos, node.end, node.name, tuple(split(a, aggregates, index) for a in node.args))
    if isinstance(node, ex.Unary):
        return ex.Unary(node.pos, node.end, node.op, split(node.arg, aggregates, index))
    if isinstance(node, ex.Binary):
        return ex.Binary(node.pos, node.end, node.op, split(node.left, aggregates, index), split(node.right, aggregates, index))
    return node


# ── the levels of a date ─────────────────────────────────────────────────────
def level_formula(level: str, base: str, kind: str) -> str:
    """A date level of the field named `base` (kind: date or date-time), in the report language.
    year, quarter and month are numbers; day is the date itself; week is the date of the Monday
    that starts the ISO week the day belongs to."""
    x = bracket(base)
    day = x if kind == sqltext.DATE else f"DATE(YEAR({x}), MONTH({x}), DAY({x}))"
    return {
        "year": f"YEAR({x})",
        "quarter": f"CEILING(MONTH({x}) / 3)",
        "month": f"MONTH({x})",
        "day": day,
        "week": f'DATEADD("d", 1 - WEEKDAY({x}), {day})',
    }[level]
