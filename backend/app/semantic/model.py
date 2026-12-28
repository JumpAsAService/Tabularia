"""A semantic model as the engine reads it: the JSON of docs/specs/semantic-models.md, in
dataclasses, and the schemas of its tables.

The gateway has checked the SHAPE of the JSON (aliases, joins forming a tree, unique names);
the engine is reached through an internal route that anyone behind the gateway could call
with anything, so what it needs is read here again, kindly: a model that is not a model is
a `ModelError` with the reason, never a stack trace.
"""
from __future__ import annotations

import re
from dataclasses import dataclass, field
from typing import Any

from app.semantic import sqltext

DATE_LEVELS = ("year", "quarter", "month", "day", "week")
_ALIAS = re.compile(r"^[A-Za-z0-9_]+$")
MAX_TABLES = 64
MAX_ITEMS = 500
MAX_SORT_BY = 300  # characters of an attribute's `sort_by` (the gateway's limit)
MAX_SEMI = 8  # attributes a measure may be non-additive along
TAKES = ("last", "first", "min", "max", "avg", "sum")
MAX_AGGREGATES = 20  # aggregate tables a model may have (each one is a file written at every run)
MAX_GRAIN = 16  # attributes (or date levels) in one aggregate's grain
MAX_MANY = 4  # joins that may be `many` (a bridge): each one is a way a fact row is counted in several groups


class ModelError(ValueError):
    """The model or the question cannot be read or compiled; the message says why, in words."""


class NameGone(ModelError):
    """A question names an attribute or a measure the model does not have (`kind`: "attribute" or "measure"): renamed or
    removed since the question was written."""

    def __init__(self, message: str, kind: str, name: str):
        super().__init__(message)
        self.kind = kind
        self.name = name


class NoRowsVisible(ModelError):
    """A row rule lets the asker see nothing of the model: the answer is empty, not an error."""


@dataclass(frozen=True)
class Join:
    from_: str
    on: tuple[tuple[str, str], ...]  # (column of `from_`, column of this table)
    # the table has MANY rows for one key of `from_` (a bridge): what is beyond it counts a fact row once in each group
    many: bool = False


@dataclass(frozen=True)
class Table:
    alias: str
    datasource_id: int | None = None
    join: Join | None = None


@dataclass(frozen=True)
class Attribute:
    name: str
    table: str
    column: str = ""
    expression: str = ""
    dates: bool = False
    hidden: bool = False
    # ordered by another attribute of the same table (or a date level of one): `Data.month` for the month's name
    sort_by: str = ""


@dataclass(frozen=True)
class Measure:
    name: str
    expression: str
    format: str = ""
    hidden: bool = False
    # semi-additive: (attribute, take) in the author's order, which is part of the meaning (see compile.py)
    semi_additive: tuple[tuple[str, str], ...] = ()


@dataclass(frozen=True)
class RowRule:
    attribute: str
    who: str
    value: str
    datasource_id: int | None = None


@dataclass(frozen=True)
class Aggregate:
    """The model summed at a grain the author chose: `grain` is attributes and date levels (`Attr.year`)."""

    name: str
    grain: tuple[str, ...]


@dataclass
class Model:
    facts: Table | None
    tables: list[Table]  # the dimensions
    attributes: list[Attribute]
    measures: list[Measure]
    hierarchies: list[tuple[str, tuple[str, ...]]] = field(default_factory=list)
    row_rules: list[RowRule] = field(default_factory=list)
    aggregates: list[Aggregate] = field(default_factory=list)
    auto_aggregates: bool = False  # the run chooses and writes more aggregates by itself (suggest.py)
    # what aggregates.stored_parts found, kept with the model, which nothing changes once it is read
    parts: list | None = field(default=None, init=False, repr=False, compare=False)

    def all_tables(self) -> list[Table]:
        return ([self.facts] if self.facts else []) + self.tables

    def table(self, alias: str) -> Table | None:
        return next((t for t in self.all_tables() if t.alias == alias), None)

    def attribute(self, name: str) -> Attribute | None:
        return next((a for a in self.attributes if a.name == name), None)

    def measure(self, name: str) -> Measure | None:
        return next((m for m in self.measures if m.name == name), None)

    def aggregate(self, name: str) -> Aggregate | None:
        return next((a for a in self.aggregates if a.name == name), None)

    def sort_keys(self, names: list[str], across: list[str] | tuple[str, ...] = ()) -> dict[str, str]:
        """The attributes among `names` that are ordered by another (`sort_by`) → the name of the key. `across`: the pivot's
        columns, which keep the order of their values and are left out. A name the model does not know has none (the question
        says so itself)."""
        out: dict[str, str] = {}
        for n in names:
            a = self.attribute(n)
            if a is not None and a.sort_by and n not in across:
                out[n] = a.sort_by
        return out

    def path(self, alias: str) -> list[str]:
        """The tables from `alias` up to the facts, `alias` first and the facts last."""
        out, seen = [alias], {alias}
        while True:
            t = self.table(out[-1])
            if t is None or t.join is None:
                return out
            if t.join.from_ in seen:  # a circle: the gateway refuses it, the engine does not loop on it
                raise ModelError(f"the joins of table «{alias}» go round in a circle")
            out.append(t.join.from_)
            seen.add(t.join.from_)

    def crosses_many(self, alias: str) -> bool:
        """Whether the table is reached through a `many` join: its own, or one of the tables on its way to the facts.
        What is across one gives a fact row in several rows of its own (a bridge), so a measure cannot read it."""
        seen: set[str] = set()
        cur = self.table(alias)
        while cur is not None and cur.join is not None and cur.alias not in seen:
            if cur.join.many:
                return True
            seen.add(cur.alias)
            cur = self.table(cur.join.from_)
        return False

    def bridge_of(self, alias: str) -> str | None:
        """The table that is the `many` join a table is reached through: itself, or the nearest of the tables on its
        way to the facts; None when it is reached without crossing one (one bridge on a path: the check says so)."""
        seen: set[str] = set()
        cur = self.table(alias)
        while cur is not None and cur.join is not None and cur.alias not in seen:
            if cur.join.many:
                return cur.alias
            seen.add(cur.alias)
            cur = self.table(cur.join.from_)
        return None

    def level(self, name: str) -> tuple[Attribute, str | None]:
        """An attribute, or one of its date levels written `<attribute>.<level>`."""
        a = self.attribute(name)
        if a is not None:
            return a, None
        base, _, lvl = name.rpartition(".")
        a = self.attribute(base) if base else None
        if a is None or not a.dates or lvl not in DATE_LEVELS:
            raise NameGone(f"there is no attribute «{name}» in the model"
                           + (f", nor a date level of one that has dates: <attribute>.<{'|'.join(DATE_LEVELS)}>" if "." in name else ""),
                           "attribute", name)
        return a, lvl


def _obj(v: Any, what: str) -> dict:
    if not isinstance(v, dict):
        raise ModelError(f"{what} must be an object")
    return v


def _str(o: dict, key: str, what: str, required: bool = True) -> str:
    v = o.get(key)
    if v is None or v == "":
        if required:
            raise ModelError(f"{what}: «{key}» is needed")
        return ""
    if not isinstance(v, str):
        raise ModelError(f"{what}: «{key}» must be a text")
    if not v.strip():  # a text of spaces is none (as the gateway reads it); any other text is kept as it is: a column may end with a space
        if required:
            raise ModelError(f"{what}: «{key}» must not be empty")
        return ""
    return v


def _int_or_none(v: Any) -> int | None:
    return v if isinstance(v, int) and not isinstance(v, bool) else None


def _list(o: dict, key: str, limit: int) -> list:
    v = o.get(key) or []
    if not isinstance(v, list):
        raise ModelError(f"«{key}» must be a list")
    if len(v) > limit:
        raise ModelError(f"«{key}» has more than {limit} elements")
    return v


def _table(v: Any, what: str, dimension: bool) -> Table:
    o = _obj(v, what)
    alias = _str(o, "alias", what)
    if not _ALIAS.match(alias):
        raise ModelError(f"{what}: the alias «{alias}» may hold only letters, digits and «_»")
    join = None
    if dimension:
        j = _obj(o.get("join"), f"{what}: «join»")
        pairs = []
        for p in _list(j, "on", 8):
            if not (isinstance(p, list) and len(p) == 2 and all(isinstance(c, str) and c for c in p)):
                raise ModelError(f"{what}: a key is a pair [column of «{j.get('from')}», column of «{alias}»]")
            pairs.append((p[0], p[1]))
        if not pairs:
            raise ModelError(f"{what}: a join needs at least one pair of key columns")
        many = j.get("many")
        if many is not None and not isinstance(many, bool):
            raise ModelError(f"{what}: «many» is true or false")
        join = Join(_str(j, "from", what), tuple(pairs), many is True)
    return Table(alias, _int_or_none(o.get("datasource_id")), join)


def parse(raw: Any) -> Model:
    """The model from its JSON (a dict). `ModelError` for what cannot be read."""
    o = _obj(raw, "the model")
    facts = _table(o["facts"], "the facts", False) if o.get("facts") else None
    tables = [_table(t, f"tables[{i}]", True) for i, t in enumerate(_list(o, "tables", MAX_TABLES))]
    aliases = [t.alias for t in ([facts] if facts else []) + tables]
    if len(set(aliases)) != len(aliases):
        raise ModelError("two tables have the same alias")
    attributes = []
    for i, a in enumerate(_list(o, "attributes", MAX_ITEMS)):
        what = f"attributes[{i}]"
        ao = _obj(a, what)
        attributes.append(Attribute(_str(ao, "name", what), _str(ao, "table", what), _str(ao, "column", what, False),
                                    _str(ao, "expression", what, False), ao.get("dates") is True, ao.get("hidden") is True,
                                    _str(ao, "sort_by", what, False)))
    measures = []
    for i, m in enumerate(_list(o, "measures", MAX_ITEMS)):
        what = f"measures[{i}]"
        mo = _obj(m, what)
        semi = []
        for j, item in enumerate(_list(mo, "semi_additive", MAX_SEMI)):
            io = _obj(item, f"{what}.semi_additive[{j}]")
            semi.append((_str(io, "attribute", f"{what}.semi_additive[{j}]"), _str(io, "take", f"{what}.semi_additive[{j}]")))
        measures.append(Measure(_str(mo, "name", what), _str(mo, "expression", what), _str(mo, "format", what, False),
                                mo.get("hidden") is True, tuple(semi)))
    hierarchies = []
    for i, h in enumerate(_list(o, "hierarchies", 100)):
        what = f"hierarchies[{i}]"
        ho = _obj(h, what)
        levels = ho.get("levels") or []
        if not (isinstance(levels, list) and all(isinstance(x, str) for x in levels)):
            raise ModelError(f"{what}: «levels» is a list of attribute names")
        hierarchies.append((_str(ho, "name", what), tuple(levels)))
    rules = []
    for i, r in enumerate(_list(o, "row_rules", 20)):
        what = f"row_rules[{i}]"
        ro = _obj(r, what)
        po = _obj(ro.get("permissions"), f"{what}: «permissions»")
        rules.append(RowRule(_str(ro, "attribute", what), _str(po, "who", what), _str(po, "value", what),
                             _int_or_none(po.get("datasource_id"))))
    aggregates = []
    for i, g in enumerate(_list(o, "aggregates", MAX_AGGREGATES)):
        what = f"aggregates[{i}]"
        go = _obj(g, what)
        grain = go.get("grain") or []
        if not (isinstance(grain, list) and all(isinstance(x, str) and x for x in grain)):
            raise ModelError(f"{what}: «grain» is a list of attribute names")
        if len(grain) > MAX_GRAIN:
            raise ModelError(f"{what}: «grain» has more than {MAX_GRAIN} elements")
        aggregates.append(Aggregate(_str(go, "name", what), tuple(grain)))
    auto = o.get("auto_aggregates")
    if auto is not None and not isinstance(auto, bool):
        raise ModelError("«auto_aggregates» is true or false")
    names = [a.name for a in attributes] + [m.name for m in measures]
    if len(set(names)) != len(names):
        raise ModelError("an attribute and a measure, or two of either, have the same name")
    return Model(facts, tables, attributes, measures, hierarchies, rules, aggregates, auto is True)


# ── the schemas ──────────────────────────────────────────────────────────────
@dataclass
class Schema:
    """The columns of a table, in their order: name → the engine's name of the type."""

    columns: dict[str, str]

    def kind(self, column: str) -> str | None:
        """The translator's kind of a column; None when it is not there or a model cannot use its type."""
        return sqltext.kind_of_dtype(self.columns.get(column))


def schemas_from(tables: dict[str, Any]) -> dict[str, Schema | None]:
    """alias → Schema, from what the caller sent (`columns`: [{name, dtype}]); None where it sent none."""
    out: dict[str, Schema | None] = {}
    for alias, t in tables.items():
        cols = (t or {}).get("columns")
        if cols is None:
            out[alias] = None
            continue
        out[alias] = Schema({c["name"]: str(c.get("dtype") or "") for c in cols if isinstance(c, dict) and "name" in c})
    return out
