"""The SQL expressions a person writes for Polars, with the meaning they had before Polars 2.

`1.22` is a floating-point number. From Polars 2 a number with a point is an exact DECIMAL
in SQL. A calculated column `amount * 1.22` over integers became a DECIMAL whose digits add
up at every step (an error past 38), and `amount / 1.22` was rounded to six digits. The same
number with an exponent (`1.22e0`) is a double: every such number is given one, so the
columns keep the type and the digits they had. A decimal is asked for by name,
CAST(1.22 AS DECIMAL(10, 2)).

`CAST(text AS DATE)` works. From Polars 2 a text is not cast to a date: a query knows its
columns and parses the text instead, an expression alone (`pl.sql_expr`) does not and fails
when it runs. The text under such a cast is made a date in a column of its own first
(dtypes.text_to_temporal), which the expression then names."""
from __future__ import annotations

import re
from itertools import count

import polars as pl

from app.engine.dtypes import text_to_temporal, text_to_temporal_or_error

# what is stepped over whole (texts, quoted names, comments, words), then a number with a point
_WHOLE = r"""'(?:[^']|'')*'|"(?:[^"]|"")*"|`[^`]*`|--[^\n]*|/\*.*?\*/|[^\W\d]\w*"""
_NUMBERS = re.compile(rf"({_WHOLE})|((?:\d+\.\d*|\.\d+)(?![\w.]))", re.DOTALL)
_TOKENS = re.compile(rf"{_WHOLE}|\d[\w.]*|::|\S", re.DOTALL)
_WORD = re.compile(r"[^\W\d]\w*$")
_TEMPORAL = {"date": pl.Date, "timestamp": pl.Datetime("us"), "datetime": pl.Datetime("us")}
_UNITS = {"3": "ms", "6": "us", "9": "ns"}
_MAY_CAST = re.compile(r"(?:::|\bas)\s*(?:date|timestamp|datetime)\b", re.IGNORECASE)


def floating_literals(sql: str) -> str:
    return _NUMBERS.sub(lambda m: m.group(1) or f"{m.group(2)}e0", sql)


def _type_at(tokens: list[re.Match], i: int):
    """(the date type written from token `i` on, the token after it), or None."""
    target = _TEMPORAL.get(tokens[i].group().lower()) if i < len(tokens) else None
    if target is None:
        return None
    if [t.group() for t in tokens[i + 1:i + 4:2]] == ["(", ")"]:
        unit = _UNITS.get(tokens[i + 2].group())
        return (pl.Datetime(unit), i + 4) if unit and target != pl.Date else None
    # TIMESTAMP WITH TIME ZONE and TIME ZONE's like are Polars' own business
    if i + 1 < len(tokens) and tokens[i + 1].group().lower() in ("with", "without"):
        return None
    return target, i + 1


def _operand_before(tokens: list[re.Match], i: int) -> int | None:
    """Where the operand of a `::` at token `i` starts: a name (`a.b`), a value, or what is in
    brackets, with the function's name before them; None for anything else."""
    j = i - 1
    if j < 0:
        return None
    if tokens[j].group() == ")":
        depth = 0
        while j >= 0:
            depth += {")": 1, "(": -1}.get(tokens[j].group(), 0)
            if depth == 0:
                break
            j -= 1
        if j < 0:
            return None
        if j and _WORD.match(tokens[j - 1].group()) and tokens[j - 1].group().lower() not in (
                "and", "or", "not", "in", "when", "then", "else", "between", "like", "over"):
            j -= 1
    elif not re.match(r"""['"`\w]""", tokens[j].group()) or tokens[j].group().lower() == "end":
        return None
    while j >= 2 and tokens[j - 1].group() == ".":
        j -= 2
    # `a::varchar::date`: the operand is all of `a::varchar`
    return j if j == 0 or tokens[j - 1].group() != "::" else _operand_before(tokens, j - 1)


def _casts(sql: str):
    """The casts to a date or a datetime, the inner ones first: (start and end of what is
    cast, the type, whether it is a TRY_CAST)."""
    tokens = [t for t in _TOKENS.finditer(sql) if not t.group().startswith(("--", "/*"))]
    opened: list[int] = []
    for i, token in enumerate(tokens):
        word = token.group()
        if word == "(":
            opened.append(i)
        elif word == ")" and opened:
            start = opened.pop()
            function = tokens[start - 1].group().lower() if start else ""
            if function not in ("cast", "try_cast"):
                continue
            depth, last = 0, None
            for k in range(start + 1, i):
                depth += {"(": 1, ")": -1}.get(tokens[k].group(), 0)
                if depth == 0 and tokens[k].group().lower() == "as":
                    last = k
            said = _type_at(tokens, last + 1) if last and last > start + 1 else None
            if said and said[1] == i:
                yield tokens[start + 1].start(), tokens[last - 1].end(), said[0], function == "try_cast"
        elif word == "::":
            said, start = _type_at(tokens, i + 1), _operand_before(tokens, i)
            if said and start is not None:
                yield tokens[start].start(), tokens[i - 1].end(), said[0], False


def expression(lf: pl.LazyFrame, sql: str) -> tuple[pl.LazyFrame, pl.Expr, list[str]]:
    """The SQL expression as Polars', with the frame it is to be used on and the columns that
    frame has more than `lf`: the texts the expression casts to a date, already dates. What
    does not parse is raised as Polars raises it."""
    sql = floating_literals(sql)
    parsed = pl.sql_expr(sql)
    if not _MAY_CAST.search(sql):
        return lf, parsed, []
    added: list[str] = []
    names = (f"__cast_{n}__" for n in count() if f"__cast_{n}__" not in lf.collect_schema())
    while True:
        for start, end, target, lenient in _casts(sql):
            shown = sql[start:end]
            try:
                inner = pl.sql_expr(shown)
                if lf.select(inner.alias("v")).collect_schema()["v"] != pl.String:
                    continue
            except Exception:  # noqa: BLE001 — a column that is not there, say: the whole expression says it
                continue
            name = next(names)
            made = text_to_temporal(inner, target) if lenient else text_to_temporal_or_error(inner, target, shown)
            # the cast itself stays: by it Polars knows that a text compared with it is a date
            lf, sql = lf.with_columns(made.alias(name)), f'{sql[:start]}"{name}"{sql[end:]}'
            added.append(name)
            break
        else:
            return lf, pl.sql_expr(sql), added
