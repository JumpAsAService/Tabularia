"""Which rows a context function looks at, for a question (docs/specs/semantic-measures-context.md).

`TOTAL(m)`, `PERCENT(m)` and `UNFILTERED(m)` evaluate the measure `m` over other rows than the cell's: the same chain
grouped at another grain (`kept`: the question's attributes it keeps) and, for `UNFILTERED`, without some of the
question's filters (`removed`). That pair is a **context**: two calls with the same context share one branch of the
chain, whatever function asked for it. A context equal to the cell's own (every attribute kept, no filter left out) is no
branch: the value is the cell's.

`PREVIOUSYEAR(m)` is a branch whose context also moves a date (`shift`: the date attribute): the filters on that date go back
one year as constants, the branch groups by the question's own grain, and its date keys are moved FORWARD one year after the
grouping (`key_moves`), so that the previous year's value lands on the cell of the year it is compared with. Moving the
rows' levels after the grouping and not the rows' dates before is what keeps 29 February in its year.

`YTD(m)` is a branch whose context accumulates a date (`ytd`: the date attribute): the filters on that date finer than the year
are not applied (`widen_filter`: a filter on the date or the day becomes one on the year that keeps the rows it could reach, one
on a quarter, a month or a week goes, one on the year stays), the rows with no date are left out, the branch groups by the
question's own grain and runs a window over the grouped parts of `m`, per year and per the other keys, in the order of the date's
levels (compile.py, `_branch`).

`PREVIOUSYEAR(YTD(m))` has both (`shift` and `ytd`, the same date): the year to date of the year before (`ContextCall.nested`).

`RUNNING(m)` and `PREVIOUS(m)` make no branch: they are windows over the already grouped rows, in the order of the answer,
and what `partition` says is the group they restart in.

The grain of a question is its attributes in the rows plus its columns (a pivot's compiled form lists the columns after
the rows, `Question.across` says which are which). The sentences here are the ones a person is shown when a question
cannot be answered because of a name or because there are too many views of the measures.
"""
from __future__ import annotations

import calendar
import re
from dataclasses import dataclass
from datetime import date, timedelta

from app.semantic import sqltext
from app.semantic.formulas import ContextCall
from app.semantic.model import Model, ModelError

MAX_CONTEXTS = 6  # the most branches one question may make
MAX_WINDOWS = 8  # the most window columns (running parts and previous values) one question may have


@dataclass(frozen=True)
class Context:
    kept: tuple[str, ...]  # the question's attributes the branch groups by, in the order of the question's grain
    removed: tuple[int, ...]  # the positions in the question's filters of those the branch leaves out
    shift: str | None = None  # the date attribute moved back one year (PREVIOUSYEAR): its filters, and its keys forward
    ytd: str | None = None  # the date attribute accumulated from 1 January (YTD): its finer filters widened to the year

    def is_own(self, grain: list[str]) -> bool:
        return not self.removed and self.shift is None and self.ytd is None and set(self.kept) == set(grain)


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


# the operators of a filter that say which year(s) a question is about (a bound on at least one side)
_PINNING = ("=", "in", "between", "<", "<=", ">", ">=")


def _date_levels(model: Model, name: object) -> tuple[str, str | None] | None:
    """(the date attribute, the level) a name or a filter's attribute is about, None for what is no date attribute."""
    if not isinstance(name, str):
        return None
    try:
        a, level = model.level(name)
    except ModelError:
        return None
    return (a.name, level) if a.dates else None


def key_moves(model: Model, grain: list[str], date_attr: str) -> dict[int, str]:
    """How each key of the grain that belongs to the date moves FORWARD one year after the grouping: `year` + 1, `same` for
    a quarter or a month, `day` the same day a year later (the date itself or its day level), `week` 364 days later.
    The position in the grain → the move; the keys of other attributes are not in it."""
    out: dict[int, str] = {}
    for i, n in enumerate(grain):
        found = _date_levels(model, n)
        if found is None or found[0] != date_attr:
            continue
        out[i] = {"year": "year", "quarter": "same", "month": "same", "day": "day", "week": "week", None: "day"}[found[1]]
    return out


def has_day_level(model: Model, grain: list[str], date_attr: str) -> bool:
    """Whether the grain has the day of the date, or the date itself: only then does a day tell the period exactly, and an attribute
    calculated from the date (a weekday) adds nothing to it. With a month or a week the attribute may still split the period (the
    mondays of a month), and a week keeps the weekday anyway (364 days)."""
    for n in grain:
        found = _date_levels(model, n)
        if found is not None and found[0] == date_attr and found[1] in ("day", None):
            return True
    return False


def shifted(model: Model, f: dict, date_attr: str) -> bool:
    """Whether a filter of the question is on the date PREVIOUSYEAR follows (any level of it, or the date)."""
    found = _date_levels(model, f.get("attribute"))
    return found is not None and found[0] == date_attr


def _year_back(text: str, feb29: str = "28") -> str:
    """An ISO date (or date-time) one year earlier; what is no date is left as it is. The 29th of February has no day a year
    before (when that year has no 29th): `feb29` says where it goes, the 28th of February or the 1st of March (`move_filter`)."""
    m = re.match(r"^(\d{4})-(\d{2})-(\d{2})(.*)$", text, re.S)
    if m is None:
        return text
    y, mo, d = int(m.group(1)) - 1, int(m.group(2)), int(m.group(3))
    if y < 1:
        return text
    if mo == 2 and d == 29 and not calendar.isleap(y):
        mo, d = (3, 1) if feb29 == "march" else (2, 28)
    return f"{y:04d}-{mo:02d}-{d:02d}{m.group(4)}"


def _is_feb29(text: object) -> bool:
    return isinstance(text, str) and re.match(r"^\d{4}-02-29", text) is not None and not calendar.isleap(int(text[:4]) - 1)


def _weeks_back(text: str) -> str:
    try:
        return (date.fromisoformat(text[:10]) - timedelta(days=364)).isoformat() + text[10:]
    except ValueError:
        return text


def move_filter(model: Model, f: dict) -> dict | None:
    """A filter on a date attribute written one year earlier, its values being constants: the year level minus one, a day or
    a date the same day a year before, a week 364 days before; a quarter or a month says nothing of the year and stays. The
    operator and everything else are the filter's own.

    A 29th of February has no same day a year before (the year before has none): the value goes where the operator keeps its
    meaning. `<`, `>=` and the first end of `between` go to the 1st of March (`< 29 Feb` is «until 28 Feb», `>= 29 Feb` is
    «from 1 Mar»), `=`, `in`, `<=`, `>` and the second end of `between` to the 28th, `!=` and `not_in` have no day to leave
    out and lose the value (None: the filter goes altogether when nothing is left of it)."""
    found = _date_levels(model, f.get("attribute"))
    level = found[1] if found else None
    if level in ("quarter", "month"):
        return dict(f)
    op = f.get("op")

    def back(v, feb29="28"):
        if level == "year":
            return v - 1 if isinstance(v, (int, float)) and not isinstance(v, bool) else v
        if not isinstance(v, str):
            return v
        return _weeks_back(v) if level == "week" else _year_back(v, feb29)

    out = dict(f)
    if level != "week" and op in ("!=", "not_in"):
        for key in ("value", "values"):
            v = f.get(key)
            if isinstance(v, list):
                out[key] = [back(x) for x in v if not _is_feb29(x)]
            elif v is not None:
                if _is_feb29(v):
                    return None
                out[key] = back(v)
        return out if out.get("value") is not None or out.get("values") else None
    first = "march" if op in ("<", ">=") else "28"
    for key in ("value", "values"):
        v = f.get(key)
        if isinstance(v, list):
            out[key] = [back(x, "march" if (op == "between" and i == 0) else "28") for i, x in enumerate(v)] if op == "between" \
                else [back(x) for x in v]
        elif v is not None:
            out[key] = back(v, first)
    return out


def _pins(model: Model, f: dict) -> bool:
    """A filter that bounds a date on the year, the day, the week or the date itself, on one side at least (not a month or a
    quarter, nor «not empty», nor «other than»)."""
    found = _date_levels(model, f.get("attribute"))
    return found is not None and f.get("op") in _PINNING and found[1] in ("year", "day", "week", None)


def ytd_levels(model: Model, grain: list[str], date_attr: str) -> dict[int, str | None]:
    """The keys of the grain that belong to the date `YTD` follows: the position → its level (`year`, `quarter`, `month`, `day`,
    `week`, None for the date itself)."""
    out: dict[int, str | None] = {}
    for i, n in enumerate(grain):
        found = _date_levels(model, n)
        if found is not None and found[0] == date_attr:
            out[i] = found[1]
    return out


def _year_of(v: object) -> int | None:
    m = re.match(r"^(\d{4})-\d{2}-\d{2}", v) if isinstance(v, str) else None
    return int(m.group(1)) if m else None


def widen_filter(model: Model, f: dict) -> dict | None:
    """A filter of the question on the date `YTD` follows, as the year to date reads it: the accumulation starts on 1 January, so
    a filter on a level finer than the year (a quarter, a month, a week) says nothing of which rows are added up and goes (None); a
    filter on the day or the date becomes the filter on the YEAR level that keeps every row it could reach (`= 2026-03-05` is
    `year between 2026 and 2026`, `<= 2026-03-31` is `year <= 2026`); one that reaches no year in particular (`!=`, `not_in`,
    «empty», «not empty», a value that is no date) goes; a filter on the year stays as it is."""
    found = _date_levels(model, f.get("attribute"))
    if found is None:
        return None
    level = found[1]
    if level == "year":
        return dict(f)
    if level in ("quarter", "month", "week"):
        return None
    op = f.get("op")
    raw = f.get("values") if f.get("values") is not None else f.get("value")
    values = raw if isinstance(raw, list) else [raw]
    years = [_year_of(v) for v in values]
    if op not in _PINNING or not values or any(y is None for y in years):
        return None
    attr = f"{found[0]}.year"
    if op in ("=", "in", "between"):
        return {"attribute": attr, "op": "between", "values": [min(years), max(years)]}  # type: ignore[type-var]
    if op in ("<", "<="):
        return {"attribute": attr, "op": "<=", "value": max(years)}  # type: ignore[type-var]
    return {"attribute": attr, "op": ">=", "value": min(years)}  # type: ignore[type-var]


def pinned_year(model: Model, question, date_attr: str) -> bool:
    """Whether the question's filters on the date leave ONE year only (`year =`, a one-value `year in`, `year between` the same
    year twice, or a date or day filter that reaches one year): the year the cells are of when the rows do not show it."""
    for f in question.filters:
        if not (isinstance(f, dict) and shifted(model, f, date_attr)):
            continue
        w = widen_filter(model, f)
        if w is None:
            continue
        op = w.get("op")
        vals = w.get("values") if w.get("values") is not None else w.get("value")
        if op == "=" or (op == "in" and isinstance(vals, list) and len(vals) == 1) or \
                (op == "between" and isinstance(vals, list) and len(vals) == 2 and vals[0] == vals[1]):
            return True
    return False


def _date_of(model: Model, question, call: ContextCall, measure: str, kinds: dict[str, str] | None) -> str:
    """The date attribute `PREVIOUSYEAR` follows for this question: the one it names, or the only one the question uses (its
    levels in the grain, or its filters). ModelError with the sentence of the spec when there is none, when there are two,
    when the year is not known (the months or quarters of every year together) or a date-time is grouped by itself."""
    grain = list(question.attributes)
    func = "PREVIOUSYEAR(YTD)" if call.nested else call.func
    where = f"{func} in «{measure}»"
    # the dates the question is about: those of its rows and of the filters that say which year (a filter that does not, such as
    # «not empty», says nothing and is not a second date); only when nothing else tells, any filter on a date
    strong: list[str] = []
    weak: list[str] = []
    for n, f in [*((n, None) for n in grain), *((f.get("attribute"), f) for f in question.filters if isinstance(f, dict))]:
        found = _date_levels(model, n)
        if found is None:
            continue
        if found[0] not in weak:
            weak.append(found[0])
        if (f is None or _pins(model, f)) and found[0] not in strong:
            strong.append(found[0])
    used = strong or weak
    if call.names:
        name = call.names[0]
        a = model.attribute(name)
        if a is None or not a.dates:
            raise ModelError(f"«{name}» is not a date attribute (an attribute with «dates» on): {func} follows a date")
        date_attr = a.name
    elif len(used) > 1:
        shown = " and ".join(f"«{u}»" for u in used) if len(used) == 2 else ", ".join(f"«{u}»" for u in used[:-1]) + f" and «{used[-1]}»"
        if call.nested:
            outer = getattr(call.node, "label", "")  # `PREVIOUSYEAR([Da inizio anno])`: the measure the call was written with
            if outer:
                how = f"name it inside the measure «{outer}», as YTD(…, \"{used[0]}\")"
            else:
                how = f"as PREVIOUSYEAR(YTD([{call.label or measure}], \"{used[0]}\"))"
            raise ModelError(f"this question uses {shown}: say which one {func} follows, {how}")
        written = call.label or measure
        raise ModelError(f"this question uses {shown}: say which one {func} follows, as {func}([{written}], \"{used[0]}\")")
    elif used:
        date_attr = used[0]
    else:
        date_attr = None
    mine = [n for n in grain if (_date_levels(model, n) or ("", None))[0] == date_attr] if date_attr else []
    own_filters = [f for f in question.filters if isinstance(f, dict) and date_attr and shifted(model, f, date_attr)]
    if date_attr is None or not (mine or own_filters):
        dates = [a.name for a in model.attributes if a.dates]
        first = date_attr or (dates[0] if dates else "date")
        if len(dates) > 1 and date_attr is None:
            names = " or ".join(f"«{d}»" for d in dates[:3])
            raise ModelError(f"{where} needs a date: group by a level of {names} ({first}.year, {first}.month, …) or filter on it; "
                             "this question does neither")
        raise ModelError(f"{where} needs a date: group by a level of «{first}» ({first}.year, {first}.month, …) or filter on it; "
                         "this question does neither")
    if func in ("YTD", "PREVIOUSYEAR(YTD)"):
        levels = {lv for lv in ytd_levels(model, grain, date_attr).values()}
        if "week" in levels:
            raise ModelError(f"{where} does not go by week: a week can belong to two years; ask the month or the day")
        if not levels - {"year"}:
            raise ModelError(f"{where} needs a month, a quarter or a day in the question: with the years alone the year to date "
                             "is the year itself")
        if not (levels & {"year", "day", None}) and not pinned_year(model, question, date_attr):
            what = "months" if "month" in levels else "quarters"
            raise ModelError(f"{where}: this question shows the {what} of every year together, so there is no year to start from: filter "
                             f"one year («{date_attr}.year» = 2026, or an «in» with one value) or add «{date_attr}.year» to the rows")
        if func == "YTD":
            return date_attr
        # PREVIOUSYEAR(YTD(…)): the year to date of a year ago is a year to date (the rules above) at a date moved back (the rules below)
    moves = key_moves(model, grain, date_attr)
    plain = [grain[i] for i, m in moves.items() if _date_levels(model, grain[i])[1] is None]  # type: ignore[index]
    if kinds is not None and any(kinds.get(n) == sqltext.DATETIME for n in plain):
        raise ModelError(f"{where}: «{plain[0]}» is a date-time grouped by itself: ask its day level («{plain[0]}.day»), "
                         "a year before is counted in days")
    levels = {(_date_levels(model, n) or ("", None))[1] for n in [*mine, *(f.get("attribute") for f in own_filters)]}
    if "week" in levels and (None in levels or "day" in levels) and not call.nested:
        raise ModelError(f"{where}: this question uses the week of «{date_attr}» together with its days or its date: a week goes back "
                         "364 days and a day to the same day a year before, so the two would not agree: ask by week only, or by day only")
    in_rows = any(m in ("year", "day", "week") for m in moves.values())
    # with no year, day, week or date in the rows only a CLOSED filter fixes the year: an open end (`>= 2026-01-01`) would let the
    # current year in at the top of the year before, whose own end is moved back and so is no end at all
    closed = [f for f in own_filters if _pins(model, f) and f.get("op") in ("=", "in", "between")]
    bounded = {"low": False, "high": False}
    for f in own_filters:
        if _pins(model, f):
            bounded["low"] |= f.get("op") in (">", ">=")
            bounded["high"] |= f.get("op") in ("<", "<=")
    if not (in_rows or closed or (bounded["low"] and bounded["high"])):
        months = [grain[i] for i, m in moves.items() if m == "same"]
        if any(_pins(model, f) for f in own_filters):
            raise ModelError(f"{where}: this question filters «{date_attr}» with a start or an end only, and shows no year, day or "
                             f"week: close the period (a start and an end, or =, in, between) or add «{date_attr}.year» to the rows")
        shows = "shows" if months else "filters"
        what = "months" if any(n.endswith(".month") for n in months or [str(f.get("attribute")) for f in own_filters]) else "quarters"
        raise ModelError(f"{where}: this question {shows} the {what} of every year together, so there is no year before: add "
                         f"«{date_attr}.year» to the rows or filter the year")
    return date_attr


def resolve(model: Model, question, call: ContextCall, measure: str, kinds: dict[str, str] | None = None) -> Context:
    """The context of a call, for this question. ModelError, naming the measure, for an attribute the question does not
    group by (`TOTAL`, `PERCENT`: the cell has no value of it to keep) and for the questions PREVIOUSYEAR and YTD have no meaning in.
    `kinds`: the kind of each attribute of the grain (compile.py knows them), to refuse a date-time grouped by itself."""
    grain = list(question.attributes)
    across = [a for a in grain if a in set(getattr(question, "across", []))]
    rows = [a for a in grain if a not in across]
    if call.func == "PREVIOUSYEAR":
        date_attr = _date_of(model, question, call, measure, kinds)
        return Context(tuple(grain), (), date_attr, date_attr if call.nested else None)
    if call.func == "YTD":
        return Context(tuple(grain), (), None, _date_of(model, question, call, measure, kinds))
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
