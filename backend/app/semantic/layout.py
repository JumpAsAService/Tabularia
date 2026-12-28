"""How the wide table of a materialized model is laid out: its sort order and the indexes a server may keep.

A question over a materialized model filters the wide table, and the filters it is asked most are the
same few: the row rules of whoever asks (each one is an `IN` over an attribute) and a range of dates. Written
in the order of the tables' rows, every such filter reads the whole file. Written SORTED by those columns, the
row groups of the file (and, on a ClickHouse server, the granules of the primary key) hold narrow ranges, so
the engines skip what the filter cannot match.

The layout is a function of the model and of the wide table's columns ONLY, so the run that writes the table
and the question that reads it work out the same one without having to agree on anything: the run sorts the
table by `order_by` and, on a server, builds the copy with these indexes; a question asks for the copy with
the same `order_by` and indexes, which is how it finds the one the run built (matview.py).
"""
from __future__ import annotations

from typing import Any, Iterable

from app.semantic.model import DATE_LEVELS, Model

MAX_ORDER_BY = 4
MAX_INDEXES = 32  # minmax and bloom filter together: every one costs space and time to write
_DATES = ("date", "datetime")
_NUMBERS = ("int", "float")


def _kinds(columns: Iterable[Any]) -> dict[str, str]:
    """name → kind of the wide table's columns, from `Column`s or from {name, kind} dicts (the plan's JSON)."""
    out: dict[str, str] = {}
    for c in columns:
        name, kind = (c.get("name"), c.get("kind")) if isinstance(c, dict) else (c.name, c.kind)
        if isinstance(name, str):
            out[name] = str(kind or "text")
    return out


def _main_date(model: Model, kinds: dict[str, str]) -> str | None:
    """The date the model is most likely filtered by: the one that opens its first hierarchy by a date (or by a level
    of one), else the first attribute that has date levels, else the first attribute that is a date."""
    attributes = {a.name: a for a in model.attributes}
    for _, levels in model.hierarchies:
        if not levels:
            continue
        first = levels[0]
        base, _, level = first.rpartition(".")
        if base in attributes and attributes[base].dates and level in DATE_LEVELS and base in kinds:
            return base
        if first in attributes and kinds.get(first) in _DATES:
            return first
    for a in model.attributes:
        if a.dates and a.name in kinds:
            return a.name
    for a in model.attributes:
        if kinds.get(a.name) in _DATES:
            return a.name
    return None


def layout(model: Model, columns: Iterable[Any]) -> dict[str, list[str]]:
    """{"order_by", "minmax", "bloom"}: the names of columns of the wide table. Any of them may be empty. The same
    model and columns always give the same layout."""
    kinds = _kinds(columns)
    order: list[str] = []

    def add(col: str) -> None:
        if col in kinds and col not in order and len(order) < MAX_ORDER_BY:
            order.append(col)

    # the rules first: whoever has them filters by them in every question
    for rule in model.row_rules:
        add(rule.attribute)
    date = _main_date(model, kinds)
    if date is not None:
        add(date)
    if not order:
        for _, levels in model.hierarchies[:1]:
            for lv in levels:
                add(lv)

    # the first column of the order is the primary index already: a min/max over it would say nothing more
    primary = order[0] if order else None
    indexes: list[tuple[str, str]] = []
    for a in model.attributes:
        if a.name not in kinds:
            continue
        kind = kinds[a.name]
        if a.name != primary:
            if kind in _DATES or kind in _NUMBERS:
                indexes.append((a.name, "minmax"))
            elif kind == "text" and a.name not in order:
                indexes.append((a.name, "bloom"))
        if a.dates:
            for lv in DATE_LEVELS:
                col = f"{a.name}.{lv}"
                if col in kinds and col != primary:
                    indexes.append((col, "minmax"))
    indexes = indexes[:MAX_INDEXES]
    return {"order_by": order,
            "minmax": [c for c, t in indexes if t == "minmax"],
            "bloom": [c for c, t in indexes if t == "bloom"]}


def aggregate_order(grain: Iterable[str], wide_order: Iterable[str]) -> list[str]:
    """The sort order of an aggregate: the columns of its grain the wide table is sorted by, in that order, then the others.
    The run that writes it and the question that looks for its copy work it out alike."""
    by = list(grain)
    first = [c for c in wide_order if c in by]
    return [*first, *(c for c in by if c not in first)]
