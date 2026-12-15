"""Which rows a context function looks at, for a question (docs/specs/semantic-measures-context.md).

`TOTAL(m)`, `PERCENT(m)` and `UNFILTERED(m)` evaluate the measure `m` over other rows than the cell's: the same chain
grouped at another grain (`kept`: the question's attributes it keeps) and, for `UNFILTERED`, without some of the
question's filters (`removed`). That pair is a **context**: two calls with the same context share one branch of the
chain, whatever function asked for it. A context equal to the cell's own (every attribute kept, no filter left out) is no
branch: the value is the cell's.

`RUNNING(m)` and `PREVIOUS(m)` make no branch: they are windows over the already grouped rows, in the order of the answer,
and what `partition` says is the group they restart in.

The grain of a question is its attributes in the rows plus its columns (a pivot's compiled form lists the columns after
the rows, `Question.across` says which are which). The sentences here are the ones a person is shown when a question
cannot be answered because of a name or because there are too many views of the measures.
"""
from __future__ import annotations

from dataclasses import dataclass

from app.semantic.formulas import ContextCall
from app.semantic.model import Model, ModelError

MAX_CONTEXTS = 6  # the most branches one question may make
MAX_WINDOWS = 8  # the most window columns (running parts and previous values) one question may have


@dataclass(frozen=True)
class Context:
    kept: tuple[str, ...]  # the question's attributes the branch groups by, in the order of the question's grain
    removed: tuple[int, ...]  # the positions in the question's filters of those the branch leaves out

    def is_own(self, grain: list[str]) -> bool:
        return not self.removed and set(self.kept) == set(grain)


def _attribute_of(model: Model, name: object) -> str | None:
    """The attribute a filter's or a name's text is about (its date level's too), None for what is no attribute."""
    if not isinstance(name, str):
        return None
    try:
        return model.level(name)[0].name
    except ModelError:
        return None


def _goes(model: Model, filter_: object, names: tuple[str, ...], grain: list[str]) -> bool:
    """Whether `UNFILTERED(m, names)` takes this filter off: with no names every filter does, with names those on a named
    attribute or on one of its date levels (a level named takes off only the filters on that level); a filter on an
    attribute of the grain stays in the branch anyway (it cannot change the cell's value, and keeps the branch small)."""
    if not isinstance(filter_, dict):
        return False
    attr = filter_.get("attribute")
    if attr in grain:
        return False
    if not names:
        return True
    return any(attr == n or (_attribute_of(model, attr) == n) for n in names)


def resolve(model: Model, question, call: ContextCall, measure: str) -> Context:
    """The context of a call, for this question. ModelError, naming the measure, for an attribute the question does not
    group by (`TOTAL`, `PERCENT`: the cell has no value of it to keep)."""
    grain = list(question.attributes)
    across = [a for a in grain if a in set(getattr(question, "across", []))]
    rows = [a for a in grain if a not in across]
    if call.func == "UNFILTERED":
        removed = tuple(i for i, f in enumerate(question.filters) if _goes(model, f, call.names, grain))
        return Context(tuple(grain), removed)
    if call.names:
        for n in call.names:
            if n not in grain:
                raise ModelError(f"«{n}» is named by {call.func} in «{measure}» but the question does not group by it: ask for {n} "
                                 "in the rows or the columns, or take the name out of the measure")
        return Context(tuple(a for a in grain if a in call.names), ())
    if call.func == "TOTAL":
        return Context((), ())
    # PERCENT with no name: the parent, the group without the last attribute of the rows, the columns kept
    return Context(tuple(a for a in grain if a in across or a in rows[:-1]), ())


def partition(model: Model, question, call: ContextCall, measure: str) -> tuple[str, ...]:
    """The attributes a window function restarts at (`RUNNING`, `PREVIOUS`): with no name the parent, the group of the cell
    without the last attribute of the rows; with names those, and in both cases the columns of a pivot, so that each
    combination of columns runs down the rows by itself. In the order of the question's grain. ModelError, naming the
    measure, for an attribute the question does not group by."""
    grain = list(question.attributes)
    across = [a for a in grain if a in set(getattr(question, "across", []))]
    rows = [a for a in grain if a not in across]
    if call.names:
        for n in call.names:
            if n not in grain:
                raise ModelError(f"«{n}» is named by {call.func} in «{measure}» but the question does not group by it: ask for {n} "
                                 "in the rows or the columns, or take the name out of the measure")
        return tuple(a for a in grain if a in call.names or a in across)
    return tuple(a for a in grain if a in across or a in rows[:-1])


def check_windows(n: int) -> None:
    if n > MAX_WINDOWS:
        raise ModelError(f"the question asks for {n} window columns (running totals and values of the row above); the limit is "
                         f"{MAX_WINDOWS}: ask fewer measures or split it")


def check_count(contexts: list[Context]) -> None:
    if len(contexts) > MAX_CONTEXTS:
        raise ModelError(f"the question asks for {len(contexts)} different views of the measures (the whole, the group above, the "
                         f"unfiltered, …); the limit is {MAX_CONTEXTS}: ask fewer measures or split it")
