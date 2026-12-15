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
- a function outside `sqltext.FUNCTIONS` is refused, naming it;
- a CONTEXT function (`TOTAL`, `PERCENT`, `UNFILTERED`, `RUNNING`, `PREVIOUS`, `PREVIOUSYEAR`, `YTD`, `sqltext.CONTEXT_FUNCTIONS`) is for a
  measure only: its first argument is a measure (an aggregate with arithmetic around it, or the name of another), the others
  are quoted names of attributes. `cut_context` takes each one out of the measure, as `split` takes the aggregates, and
  leaves the field of the column that will hold its value; the argument is a measure of its own, computed over other rows
  (a branch of the chain, compile.py; `YTD` is a branch with a window over its parts in it) or, for the two WINDOW functions
  (`RUNNING`, `PREVIOUS`), over the rows of the answer in their order (a window column, compile.py). One level only: a context function inside an aggregate or another one is
  refused. `running_parts` writes an average as the sum over the count (a running average is the running sum over the
  running count) and `check_accumulable` refuses what cannot be accumulated.
"""
from __future__ import annotations

from dataclasses import dataclass

from app.reports import expressions as ex
from app.semantic import sqltext
from app.semantic.model import DATE_LEVELS, Model, ModelError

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
class NamedCall(ex.Call):
    """A call of a context function whose measure was written as the NAME of another one (`RUNNING([Clienti])`): the name,
    kept when the measure is written out, so that a sentence about it says «Clienti» and not the text it stands for."""

    label: str = ""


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
            if name in sqltext.CONTEXT_FUNCTIONS:
                _scan_context(n, aggregates)
                stack.extend(_children(n))
                continue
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
                        if is_context_call(inner):
                            raise FormulaError(f"{inner.name} inside {name}: a function that looks outside the cell takes "  # type: ignore[union-attr]
                                               "the aggregate, not the other way round", *_at(inner))
        stack.extend(_children(n))


def is_context_call(n: ex.Node) -> bool:
    return isinstance(n, ex.Call) and n.name in sqltext.CONTEXT_FUNCTIONS


def nested_ytd(n: ex.Node) -> ex.Call | None:
    """The `YTD` call of `PREVIOUSYEAR(YTD(m))`, the one nesting of context functions that is allowed (the year to date of a year ago):
    the argument of a `PREVIOUSYEAR` that is a `YTD` call itself, not arithmetic around one."""
    if isinstance(n, ex.Call) and n.name == "PREVIOUSYEAR" and n.args and isinstance(n.args[0], ex.Call) and n.args[0].name == "YTD":
        return n.args[0]
    return None


def _date_names(outer: ex.Call, inner: ex.Call) -> tuple[str, ...]:
    """The date attribute of `PREVIOUSYEAR(YTD(m))`: named by either call or by both, and then it must be the same."""
    a = tuple(x.value for x in outer.args[1:] if isinstance(x, ex.Lit))
    b = tuple(x.value for x in inner.args[1:] if isinstance(x, ex.Lit))
    if a and b and a != b:
        raise FormulaError(f"PREVIOUSYEAR(YTD(…)) names two dates, «{a[0]}» and «{b[0]}»: name the same one in both, or in one of them only",
                           *_at(inner))
    return a or b


def _scan_context(n: ex.Call, aggregates: bool) -> None:
    """A call of a context function as it is written: in a measure only, the right number of arguments, the names in
    quotes, and no other context function in its measure (one level)."""
    name = n.name
    if not aggregates:
        raise FormulaError(f"{name}: a function that looks outside the cell cannot be written in a calculated attribute, "
                           "which works on one row", n.pos, len(name))
    lo, hi = sqltext.CONTEXT_FUNCTIONS[name]
    if len(n.args) < lo or (hi is not None and len(n.args) > hi):
        raise FormulaError(f"{name} takes a measure and then the names of attributes in quotes, as "
                           f'{name}([Ricavi], "Regione"); {len(n.args)} arguments given', n.pos, len(name))
    for a in n.args[1:]:
        if not (isinstance(a, ex.Lit) and isinstance(a.value, str)):
            raise FormulaError(f'{name}: after the measure come the names of attributes in quotes, as {name}([Ricavi], "Regione")', *_at(a))
    target = n.args[0]
    held = nested_ytd(n)
    if held is not None and held.args:
        target = held.args[0]  # the one nesting: the year to date of a year ago
    for inner in _walk(target):
        if is_context_call(inner):
            raise FormulaError(f"{inner.name} inside {name}: a function that looks outside the cell takes a measure that does not "  # type: ignore[union-attr]
                               "use one; write the inner one as a measure of its own and use it in a formula around", *_at(inner))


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
            if n.name in sqltext.CONTEXT_FUNCTIONS and n.args and isinstance(n.args[0], ex.Field) and model.measure(n.args[0].name) is not None:
                return NamedCall(n.pos, n.end, n.name, args, n.args[0].name)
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


def split(node: ex.Node, aggregates: list[Aggregate], index: dict[str, str], prefix: str = "__tab_g") -> ex.Node:
    """`node` with every aggregate call replaced by the field of the column that holds it after
    the grouping. The aggregates are added to `aggregates` once each, by what they compute
    (`index`: canonical text → column), so two measures that sum the same thing share a column.
    `prefix`: the start of the columns' names (a branch of the chain has its own, so that its columns and the main's
    never meet). A context function is cut out first (`cut_context`): here it is a mistake."""
    if is_context_call(node):
        raise FormulaError(f"{node.name} must be cut out of the measure before its aggregates are split", *_at(node))  # type: ignore[union-attr]
    if is_aggregate_call(node):
        name, arg = ex.measure(node, False)  # type: ignore[arg-type]
        semi = getattr(node, "semi", ())
        key = f"{name}:{ex.canon(arg) if arg is not None else ''}" + (f":{semi!r}" if semi else "")
        if key not in index:
            index[key] = f"{prefix}{len(aggregates)}"
            aggregates.append(Aggregate(index[key], GROUP_FUNC[name], arg, semi))
        return ex.Field(node.pos, node.end, index[key])
    if isinstance(node, ex.Call):
        return ex.Call(node.pos, node.end, node.name, tuple(split(a, aggregates, index, prefix) for a in node.args))
    if isinstance(node, ex.Unary):
        return ex.Unary(node.pos, node.end, node.op, split(node.arg, aggregates, index, prefix))
    if isinstance(node, ex.Binary):
        return ex.Binary(node.pos, node.end, node.op, split(node.left, aggregates, index, prefix),
                         split(node.right, aggregates, index, prefix))
    return node


# ── the context functions of a measure ───────────────────────────────────────
CONTEXT_COLUMN = "__tab_c"


@dataclass
class ContextCall:
    """A call of a context function cut out of a measure: the column that holds its value once it is joined back to the
    cells, what it asks (`func`, the quoted `names`) and the measure it evaluates (`arg`, expanded: aggregates and
    arithmetic). `node`: the call as written, for the positions of the sentences."""

    column: str
    func: str
    names: tuple[str, ...]
    arg: ex.Node
    node: ex.Call
    nested: bool = False  # `PREVIOUSYEAR(YTD(m))`: func is PREVIOUSYEAR, `arg` is `m`, and the names are those of either call

    @property
    def is_window(self) -> bool:
        """`RUNNING` and `PREVIOUS`: worked out over the rows of the answer in their order, not by a branch."""
        return self.func in sqltext.WINDOW_FUNCTIONS

    @property
    def label(self) -> str:
        """The name of the measure the call was written with (`RUNNING([Clienti])`), empty when it holds the aggregates itself."""
        held = nested_ytd(self.node) if self.nested else None
        return getattr(held, "label", "") or getattr(self.node, "label", "")


def canon(node: ex.Node) -> str:
    """`ex.canon` that tells a semi-additive aggregate from a plain one: the same text, `SUM([stock.qty])`, in a stock's measure
    and in a movements' measure computes two different things, and must not be taken for one."""
    if isinstance(node, SemiCall):
        return f"S{node.semi!r}" + ex.canon(node)
    if isinstance(node, ex.Call):
        return f"C{node.name}(" + ",".join(canon(a) for a in node.args) + ")"
    if isinstance(node, ex.Unary):
        return f"U{node.op}({canon(node.arg)})"
    if isinstance(node, ex.Binary):
        return f"B{node.op}({canon(node.left)},{canon(node.right)})"
    return ex.canon(node)


def cut_context(node: ex.Node, calls: list[ContextCall], seen: dict[str, str] | None = None) -> ex.Node:
    """`node` with every context call replaced by the field of the column that will hold its value, the call added to
    `calls` (the same call, written twice, once: `seen`, canonical text → column). `PERCENT(m, …)` is `m / TOTAL(m, …)`:
    it is replaced by that division, with the language's own NULL on a zero or empty denominator, and the call is the
    denominator's. FormulaError for one inside another (a measure used by name can bring one in)."""
    seen = {} if seen is None else seen

    def walk(n: ex.Node, inside: bool) -> ex.Node:
        if is_context_call(n):
            call: ex.Call = n  # type: ignore[assignment]
            if inside:
                raise FormulaError(f"{call.name} inside another function that looks outside the cell: only one level is allowed; "
                                   "write the inner one as a measure of its own and use it in a formula around", *_at(call))
            arg = call.args[0]
            names = tuple(a.value for a in call.args[1:])  # type: ignore[union-attr]
            held = nested_ytd(call)
            if held is not None:
                arg = held.args[0]
                names = _date_names(call, held)
            key = f"{call.name}{'(YTD)' if held is not None else ''}:{names!r}:{canon(arg)}"
            if key not in seen:
                seen[key] = f"{CONTEXT_COLUMN}{len(calls)}"
                walk(arg, True)
                calls.append(ContextCall(seen[key], call.name, names, arg, call, held is not None))
            field_ = ex.Field(call.pos, call.end, seen[key])
            if call.name == "PERCENT":
                return ex.Binary(call.pos, call.end, "/", arg, field_)
            return field_
        if is_aggregate_call(n):
            return n  # a leaf here (and a SemiCall stays one)
        if isinstance(n, ex.Call):
            return ex.Call(n.pos, n.end, n.name, tuple(walk(a, inside) for a in n.args))
        if isinstance(n, ex.Unary):
            return ex.Unary(n.pos, n.end, n.op, walk(n.arg, inside))
        if isinstance(n, ex.Binary):
            return ex.Binary(n.pos, n.end, n.op, walk(n.left, inside), walk(n.right, inside))
        return n

    return walk(node, False)


def check_context(node: ex.Node, model: Model, names_only: bool = False) -> None:
    """The context calls of an (expanded) measure, against the model: each one evaluates a measure (an aggregate is in it),
    its names are attributes of the model or their date levels (with the closest name when there is a typo), and none sits
    in another. What depends on the question (a name it does not group by) is said when it is compiled."""
    for n in _walk(node):
        if not is_context_call(n):
            continue
        call: ex.Call = n  # type: ignore[assignment]
        if names_only:
            _check_names(call, model)
            continue
        held = nested_ytd(call)
        measure = held.args[0] if held is not None and held.args else call.args[0]
        if held is not None:
            _date_names(call, held)
        if not has_aggregate(measure):
            raise FormulaError(f"{call.name} takes a measure: an aggregate with arithmetic around it, or the name of "
                               "another measure", *_at(measure))
        for inner in _walk(measure):
            if is_context_call(inner):
                raise FormulaError(f"{inner.name} inside {call.name}: only one level is allowed; write the inner one as a "  # type: ignore[union-attr]
                                   "measure of its own and use it in a formula around", *_at(inner))
        _check_names(call, model)


DATE_FUNCTIONS = ("PREVIOUSYEAR", "YTD")  # the context functions that follow a date attribute (their second argument)


def _check_names(call: ex.Call, model: Model) -> None:
    if call.name in DATE_FUNCTIONS and not any(x.dates for x in model.attributes):
        raise FormulaError(f"{call.name} needs a date attribute in the model (an attribute with «dates» on)", *_at(call))
    for a in call.args[1:]:
        name = a.value  # type: ignore[union-attr]
        try:
            model.level(name)
        except ModelError:
            import difflib

            known = [x.name for x in model.attributes]
            known += [f"{x.name}.{lv}" for x in model.attributes if x.dates for lv in DATE_LEVELS]
            close = difflib.get_close_matches(name, known, n=1)
            hint = f" (did you mean «{close[0]}»?)" if close else ""
            raise FormulaError(f"there is no attribute «{name}» in the model{hint}", *_at(a)) from None
        if call.name in DATE_FUNCTIONS:
            found = model.attribute(name)
            if found is None:
                raise FormulaError(f"{call.name} follows a date attribute, named without its level: «{name}» is a level, "
                                   f"name «{name.rpartition('.')[0]}»", *_at(a))
            if not found.dates:
                raise FormulaError(f"{call.name} follows a date attribute and «{name}» is not one: turn «dates» on for it in the model, "
                                   "or name another", *_at(a))


def running_parts(node: ex.Node) -> ex.Node:
    """The measure with every `AVG(x)` written as `SUM(x) / COUNT(x)`: what is accumulated by a running value is the parts
    (a sum, a count, a minimum, a maximum), never a finished average, so a running average is the running sum over the
    running count. The division is the language's (NULL when there is no value)."""
    if isinstance(node, ex.Call) and node.name == "AVG":
        return ex.Binary(node.pos, node.end, "/", ex.Call(node.pos, node.end, "SUM", node.args),
                         ex.Call(node.pos, node.end, "COUNT", node.args))
    if is_aggregate_call(node):
        return node
    if isinstance(node, ex.Call):
        return ex.Call(node.pos, node.end, node.name, tuple(running_parts(a) for a in node.args))
    if isinstance(node, ex.Unary):
        return ex.Unary(node.pos, node.end, node.op, running_parts(node.arg))
    if isinstance(node, ex.Binary):
        return ex.Binary(node.pos, node.end, node.op, running_parts(node.left), running_parts(node.right))
    return node


def check_accumulable(call: ContextCall, measure: str) -> None:
    """A running value adds up the parts of the measure, which a distinct count and a semi-additive measure have not
    (the distinct customers of two months overlap; a stock is not added). FormulaError, naming the measure the call was
    written with (`measure`: the one whose text it is in, when the call names no measure)."""
    if call.func not in ("RUNNING", "YTD") and not call.nested:
        return
    func = "YTD" if call.nested else call.func
    name = call.label or measure
    for n in _walk(call.arg):
        if is_aggregate_call(n) and n.name == "COUNTDISTINCT":  # type: ignore[union-attr]
            raise FormulaError(f"{func} cannot add up «{name}»: it counts distinct values, and the values of two rows overlap, so the "
                               "count up to here is not the sum of the counts. Use a measure made of SUM, COUNT, AVG, MIN, MAX, "
                               "SUMIF or COUNTIF", *_at(call.arg))
        if isinstance(n, SemiCall):
            raise FormulaError(f"{func} cannot run over «{name}»: it is semi-additive, its value is the last (or first, …) of a "
                               "period and is not added up", *_at(call.arg))


def context_dtype(kind: str) -> str:
    """The type name the checker reads for a column that holds a context call's value (its kind is the measure's)."""
    return {sqltext.INT: "int64", sqltext.FLOAT: "double", sqltext.TEXT: "string", sqltext.DATE: "date",
            sqltext.DATETIME: "datetime", sqltext.BOOL: "bool"}.get(kind, "double")


def all_aggregates(node: ex.Node) -> list[Aggregate]:
    """Every aggregate of an (expanded) measure, the arguments of its context functions included, each once by what it
    computes: what an aggregate table has to hold for the measure (aggregates.py)."""
    calls: list[ContextCall] = []
    aggs: list[Aggregate] = []
    index: dict[str, str] = {}
    split(cut_context(node, calls), aggs, index)
    for c in calls:
        split(c.arg, aggs, index)
    return aggs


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
