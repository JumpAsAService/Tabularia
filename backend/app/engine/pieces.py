"""What the engines share when a flow «saves memory» (docs/specs/save-memory.md): which steps are computed
apart, and in how many pieces a step that cannot spill is divided."""
from __future__ import annotations

import math
import re
from collections.abc import Iterator
from contextlib import contextmanager

# The steps that hold their input: each is computed alone, its result kept until the next has read it. The others
# hand the rows on as they come and are computed with what follows them.
# A loop's iterations are computed as they are without the option (a table each would fill the memory they save)
HEAVY = frozenset({"join", "unique", "group_by", "pivot", "sort", "sql", "foreach"})

# the steps whose result has no order, whatever their input's
_UNORDERED = frozenset({"join", "group_by", "pivot"})

# the steps that hand each row on for what it is, wherever it comes. Not «compute»: a window looks at the others
_ROW_BY_ROW = frozenset({"select", "reorder", "drop", "rename", "cast", "filter", "fill_null", "drop_nulls", "unpivot"})

# past this the pieces only read the same files again
MAX_PIECES = 64


# said after an error of memory, when the option is off
SAVE_MEMORY_HINT = "«Save memory», in the flow's options, makes a run finish with less memory, in more time."


@contextmanager
def whole_steps(ctx) -> Iterator[None]:
    """The steps of a loop's iteration are computed as they are without the option: hundreds of iterations, each with
    a result of its own kept, take more memory than they save. What the loop reads is kept already."""
    saves, on = getattr(ctx, "saves_memory", False), ctx is not None
    if on:
        ctx.saves_memory = False
    try:
        yield
    finally:
        if on:
            ctx.saves_memory = saves


def is_memory_error(text: str) -> bool:
    """Whether an engine's message says that a run asked for more memory than it may have."""
    return "code 241" in text or "code 191" in text or "out of memory" in text.lower()


def pieces_for(size: float, memory: float, share: float) -> int:
    """How many pieces keep `size` bytes within `share` of `memory`: 1 when they fit whole."""
    room = max(1.0, memory * share)
    return min(MAX_PIECES, max(1, math.ceil(size / room)))


def forgets_order(op_type: str, params: dict) -> bool:
    """Whether the step neither looks at the order of the rows it is given nor hands it on."""
    if op_type == "group_by":
        return not any((a or {}).get("func") in ("first", "last") for a in params.get("aggregations") or [])
    if op_type == "pivot":
        return (params.get("func") or params.get("aggregate_function")) not in ("first", "last")
    return op_type == "join"


def order_after(op_type: str, params: dict, before: bool) -> bool:
    """Whether the rows have an order after the step; `before`: whether they had one."""
    if op_type == "sort":
        return True
    if op_type == "foreach":
        for op in params.get("body") or []:  # an iteration goes on from the order the loop is given
            before = order_after(op.get("type"), op.get("params") or {}, before)
        return before
    if op_type == "sql" and re.search(r"\border\s+by\b", str(params.get("query") or ""), re.IGNORECASE):
        return True
    return before and op_type not in _UNORDERED


def order_matters(later: list[tuple[str, dict]]) -> bool:
    """Whether the order the rows have now reaches the end of the chain, or a step that looks at it."""
    for op_type, params in later:
        if op_type == "sort" or forgets_order(op_type, params):
            return False
        # past any other step the order has been looked at: which rows a limit takes, a window, a query
        if op_type not in _ROW_BY_ROW and not (op_type == "unique" and not params.get("subset")):
            return True
    return True


def stops_early(later: list[tuple[str, dict]]) -> bool:
    """Whether the steps that follow ask for the first rows only, with none before that reads them all."""
    for op_type, _ in later:
        if op_type == "limit" or op_type in HEAVY:
            return op_type == "limit"
    return False
