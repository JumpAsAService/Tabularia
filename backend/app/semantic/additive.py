"""Which measures of a model may be re-aggregated (docs/specs/semantic-model-consumers.md, «Additive measures»).

A dataset made from a model's answer is at a grain; a consumer that groups it more coarsely is re-aggregating each
measure column. That is exact only for a measure that is ADDITIVE, and how to roll it up is fixed by its class. The
classification is made here, once, on the measure as expanded (the names of other measures replaced by their
expressions, as the compiler does), and is the same everywhere.

    "sum"   a linear combination of SUM / COUNT / COUNT() / SUMIF / COUNTIF: a sum of terms `k × A` with `k` a numeric
            literal (negative, a fraction, 1) and NO constant term (`SUM(x) + 1` would add the 1 once per group).
            Around the terms: `+`, `-`, unary `-`, multiplication by a literal, division by a literal. With MORE than
            one term every term must be a COUNT or a COUNTIF: a SUM or a SUMIF of a cell with no value to add is NULL,
            and a NULL term makes the whole cell NULL, so the other terms of that cell would be lost when the cells
            are added up (`SUM(a) - SUM(b)` over a cell where every `b` is NULL). One SUM alone is exact: a NULL
            cell is a cell with nothing to add.
    "min"   exactly one `MIN(x)` and nothing around it.
    "max"   exactly one `MAX(x)` and nothing around it.
    None    everything else, never re-aggregated: AVG, COUNTDISTINCT, any other aggregate, non-linear arithmetic,
            ratios, ROUND / IF / COALESCE, a semi-additive measure, and any measure that uses a context function
            (TOTAL, PERCENT, UNFILTERED, RUNNING, PREVIOUS, PREVIOUSYEAR, YTD), however deep after the expansion and
            also by the name of another measure. A text the parser or the model's closed language refuses is None too.

The names PREVIOUSYEAR and YTD are context functions by name here, though the model's language does not have them
yet: the day it does, the measures that use them are already not additive.

An attribute beyond a many-to-many join (a bridge) is a property of the dataset, not of a measure: its cells overlap
(a fact row is counted once in each of its tags), so the dataset cannot be re-aggregated away from it
(`crosses_many`).
"""
from __future__ import annotations

from app.reports import expressions as ex
from app.semantic import check as semcheck
from app.semantic import formulas
from app.semantic.model import Model, ModelError

SUM, MIN, MAX = "sum", "min", "max"

# every function that looks outside its cell, by name: the ones the model's language has, and the ones it will have
CONTEXT_NAMES = frozenset({"TOTAL", "PERCENT", "UNFILTERED", "RUNNING", "PREVIOUS", "PREVIOUSYEAR", "YTD"})
# the aggregates a linear combination is made of
_LINEAR_AGGREGATES = frozenset({"SUM", "COUNT", "SUMIF", "COUNTIF"})
# the ones that are never NULL (0 over a cell with nothing to count): the only ones a combination of terms may hold
_NEVER_NULL = frozenset({"COUNT", "COUNTIF"})


def _number(node: ex.Node) -> float | None:
    """The value of a constant made of numeric literals and the arithmetic of `+ - * /` (None when it is not one, or
    when it divides by zero): the `k` of a term."""
    if isinstance(node, ex.Lit):
        v = node.value
        return None if isinstance(v, bool) or not isinstance(v, (int, float)) else float(v)
    if isinstance(node, ex.Unary) and node.op == "-":
        v = _number(node.arg)
        return None if v is None else -v
    if isinstance(node, ex.Binary) and node.op in ("+", "-", "*", "/"):
        a, b = _number(node.left), _number(node.right)
        if a is None or b is None:
            return None
        if node.op == "+":
            return a + b
        if node.op == "-":
            return a - b
        if node.op == "*":
            return a * b
        return None if b == 0 else a / b
    return None


def _linear(node: ex.Node) -> bool:
    """Whether `node` is a linear combination of aggregates with literal coefficients and no constant term."""
    if isinstance(node, formulas.SemiCall):
        return False
    if isinstance(node, ex.Call):
        return node.name in _LINEAR_AGGREGATES
    if isinstance(node, ex.Unary):
        return node.op == "-" and _linear(node.arg)
    if isinstance(node, ex.Binary):
        if node.op in ("+", "-"):
            return _linear(node.left) and _linear(node.right)
        if node.op == "*":
            return (_number(node.left) is not None and _linear(node.right)) or (_number(node.right) is not None and _linear(node.left))
        if node.op == "/":
            divisor = _number(node.right)
            return divisor is not None and divisor != 0 and _linear(node.left)
    return False


def _uses_context(node: ex.Node) -> bool:
    return any(isinstance(n, ex.Call) and n.name in CONTEXT_NAMES for n in formulas._walk(node))


def classify_text(model: Model, name: str, text: str, semi: tuple = ()) -> str | None:
    """The class of a measure written `text` (its own name is `name`, for the cycles of the measures that use each other)."""
    if semi:
        return None
    try:
        node = formulas.parse(text)
        if _uses_context(node):
            return None
        formulas.scan(node, aggregates=True)
        tree, _ = formulas.expand(node, model, (name,))
    except (formulas.FormulaError, ModelError):
        return None
    if _uses_context(tree) or any(isinstance(n, formulas.SemiCall) for n in formulas._walk(tree)):
        return None
    for f in formulas.aggregate_fields(tree):  # a column of a table of the model, as the compiler reads it
        parts = semcheck.split_field(f)
        if parts is None or model.table(parts[0]) is None:
            return None
    if isinstance(tree, ex.Call) and tree.name in ("MIN", "MAX"):
        return MIN if tree.name == "MIN" else MAX
    if not _linear(tree):
        return None
    terms = [n.name for n in formulas._walk(tree) if isinstance(n, ex.Call) and n.name in _LINEAR_AGGREGATES]
    if len(terms) > 1 and any(t not in _NEVER_NULL for t in terms):
        return None  # a NULL term would drop the others of its cell (module docstring)
    return SUM


def classify(model: Model, name: str) -> str | None:
    """The class ("sum", "min", "max") of the model's measure `name`, or None when it is not additive."""
    m = model.measure(name)
    if m is None:
        raise ModelError(f"there is no measure «{name}» in the model")
    return classify_text(model, m.name, m.expression, m.semi_additive)


def crosses_many(model: Model, name: str) -> bool:
    """Whether the attribute `name` (or a date level of one) is beyond a many-to-many join."""
    attribute, _ = model.level(name)
    return model.crosses_many(attribute.table)
