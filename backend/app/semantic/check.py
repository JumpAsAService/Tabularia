"""The check of a model against the schemas of its tables: what the gateway cannot see.

The gateway has checked the shape (aliases, joins forming a tree, unique names); here every
column a join, an attribute or a formula names is looked for in the schema of its table,
and every formula is read and checked (formulas.py). The answer is a list of problems, each
with the path of the element in the model's JSON (`measures[2].expression`), the element in
words and the message; a formula's problem says where in the text it is when it can.
"""
from __future__ import annotations

import unicodedata
from dataclasses import dataclass, field

from app.reports import expressions as ex
from app.semantic import formulas, sqltext
from app.semantic.model import MAX_MANY, MAX_SORT_BY, TAKES, Model, ModelError, Schema

_FAMILY = {sqltext.INT: "number", sqltext.FLOAT: "number", sqltext.TEXT: "text", sqltext.DATE: "date",
           sqltext.DATETIME: "date", sqltext.BOOL: "condition"}


@dataclass
class Problem:
    path: str
    item: str
    message: str
    pos: int | None = None
    length: int | None = None

    def to_json(self) -> dict:
        out = {"path": self.path, "item": self.item, "message": self.message}
        if self.pos is not None:
            out["pos"], out["length"] = self.pos, self.length or 0
        return out


@dataclass
class Checked:
    problems: list[Problem] = field(default_factory=list)

    def add(self, path: str, item: str, message: str, pos: int | None = None, length: int | None = None) -> None:
        self.problems.append(Problem(path, item, message, pos, length))


def fields_of_tables(model: Model, schemas: dict[str, Schema | None], aliases: list[str]) -> dict[str, str]:
    """`alias.column` → type name, for the tables `aliases`."""
    out: dict[str, str] = {}
    for alias in aliases:
        s = schemas.get(alias)
        if s is not None:
            out.update({f"{alias}.{c}": t for c, t in s.columns.items()})
    return out


def split_field(name: str) -> tuple[str, str] | None:
    alias, dot, column = name.partition(".")
    return (alias, column) if dot and alias and column else None


def check_fields(model: Model, schemas: dict[str, Schema | None], names: set[str], allowed: list[str] | None) -> str | None:
    """The first field of `names` that is not a column of the tables `allowed` (None: any table of
    the model), as the sentence that says why; None when they all are."""
    for name in sorted(names):
        parts = split_field(name)
        if parts is None:
            return f"[{name}] names no column: write a column as [table.column]"
        alias, column = parts
        if model.table(alias) is None:
            return f"there is no table «{alias}» in the model, for [{name}]"
        if allowed is not None and alias not in allowed:
            return (f"[{name}]: the table «{alias}» is not on the join path of this attribute's table "
                    f"({' → '.join(reversed(allowed))}): a calculated attribute reads its own table and those it joins from")
        s = schemas.get(alias)
        if s is None:
            return f"the columns of table «{alias}» are not known"
        if column not in s.columns:
            close = [c for c in s.columns if c.lower() == column.lower()]
            hint = f": did you mean [{alias}.{close[0]}]?" if close else ""
            return f"there is no column «{column}» in table «{alias}»{hint}"
        if s.kind(column) is None:
            return f"[{name}] is of type {s.columns[column]}, which a model cannot use"
    return None


def beyond_many_field(model: Model, names: set[str]) -> str | None:
    """The first field of `names` (a measure's aggregated columns) that is on a table reached through a `many` join."""
    for name in sorted(names):
        parts = split_field(name)
        if parts is not None and model.table(parts[0]) is not None:
            try:
                if model.crosses_many(parts[0]):
                    return name
            except ModelError:
                continue
    return None


def beyond_many_message(measure: str, field: str) -> str:
    return (f"measure «{measure}» reads [{field}], which is beyond a many-to-many join: a measure reads the facts and the tables "
            "reached without crossing one, because a fact row would be counted once for each of its rows there. "
            "Use that column as an attribute or a filter instead")


ROW_RULE_SAME_COLUMN = "«who» and «value» are the same column: the permissions need one column for the user and another for the value"


def check_model(model: Model, schemas: dict[str, Schema | None], permissions: list[Schema | None] | None = None) -> list[Problem]:
    """Every problem of the model, sorted by path."""
    c = Checked()
    tables = model.all_tables()
    if model.facts is None:
        c.add("facts", "The model", "A model needs its facts to be asked: the table that holds what is measured")
    for t in tables:
        if schemas.get(t.alias) is None:
            path = "facts" if model.facts is not None and t is model.facts else f"tables[{model.tables.index(t)}]"
            c.add(path, f"table «{t.alias}»", "The columns of this table are not known: is its datasource readable?")

    # a name with a backslash cannot be written for every engine (sqlglot does not double it for ClickHouse)
    named = [("table", model.facts.alias, "facts.alias")] if model.facts is not None else []
    named += [("table", t.alias, f"tables[{i}].alias") for i, t in enumerate(model.tables)]
    named += [("attribute", a.name, f"attributes[{i}].name") for i, a in enumerate(model.attributes)]
    named += [("measure", m.name, f"measures[{i}].name") for i, m in enumerate(model.measures)]
    for kind, name, path in named:
        if kind in ("attribute", "measure") and name.startswith("__tab_"):
            c.add(path, f"{kind} «{name}»", "A name cannot start with «__tab_»: the engine names its own columns that way")
        if "\\" in name:
            c.add(path, f"{kind} «{name}»", "A name cannot hold a backslash (\\): the engines do not write it alike")
        if kind in ("attribute", "measure"):
            if name != name.strip():
                c.add(path, f"{kind} «{name}»", "The name must not start or end with a space")
            if any(ch in name for ch in ".[]"):
                c.add(path, f"{kind} «{name}»", "The name must not contain «.», «[» or «]»: formulas and date levels use them")
            if any(unicodedata.category(ch) == "Cc" for ch in name):
                c.add(path, f"{kind} «{name}»", "The name must not contain control characters")

    # joins: the key columns are there and of one kind
    for i, t in enumerate(model.tables):
        if t.join is None:
            continue
        item = f"table «{t.alias}»"
        src, dst = schemas.get(t.join.from_), schemas.get(t.alias)
        if model.table(t.join.from_) is None:
            c.add(f"tables[{i}].join.from", item, f"There is no table «{t.join.from_}» in the model to join from")
            continue
        for j, (left, right) in enumerate(t.join.on):
            path = f"tables[{i}].join.on[{j}]"
            kinds = []
            for table, col, schema in ((t.join.from_, left, src), (t.alias, right, dst)):
                if schema is None:
                    break
                if col not in schema.columns:
                    c.add(path, item, f"There is no column «{col}» in table «{table}»")
                    break
                if schema.kind(col) is None:
                    c.add(path, item, f"The column «{col}» of table «{table}» is of type {schema.columns[col]}, which a key cannot be")
                    break
                kinds.append(_FAMILY[schema.kind(col)])
            if len(kinds) == 2 and kinds[0] != kinds[1]:
                c.add(path, item, f"The key «{left}» of «{t.join.from_}» is a {kinds[0]} and «{right}» of «{t.alias}» is a "
                                  f"{kinds[1]}: they would never be equal; convert one of them first")

    _check_many(c, model)

    # attributes
    attribute_kinds: dict[str, str] = {}
    for i, a in enumerate(model.attributes):
        path, item = f"attributes[{i}]", f"attribute «{a.name}»"
        if model.table(a.table) is None:
            c.add(f"{path}.table", item, f"There is no table «{a.table}» in the model")
            continue
        schema = schemas.get(a.table)
        kind = None
        if bool(a.column) == bool(a.expression):
            c.add(path, item, "An attribute has a column or an expression, and only one of them"
                  if a.column else "An attribute needs a column or an expression")
            continue
        if a.column:
            if schema is not None:
                if a.column not in schema.columns:
                    c.add(f"{path}.column", item, f"There is no column «{a.column}» in table «{a.table}»")
                elif schema.kind(a.column) is None:
                    c.add(f"{path}.column", item, f"The column «{a.column}» is of type {schema.columns[a.column]}, which a model cannot use")
                else:
                    kind = schema.kind(a.column)
        elif a.expression:
            kind = _check_attribute_expression(c, model, schemas, a, path, item)
        if kind is not None:
            attribute_kinds[a.name] = kind
        if a.dates:
            if kind is not None and kind not in (sqltext.DATE, sqltext.DATETIME):
                c.add(f"{path}.dates", item, "Date levels need a date or a date-time attribute")
            if model.table(a.name) is not None:
                c.add(f"{path}.name", item, f"The name «{a.name}» is also a table's alias, and its date levels would be named "
                                            f"like the columns of that table")
        try:
            model.path(a.table)
        except ModelError as e:
            c.add(f"{path}.table", item, str(e))

    _check_sort_by(c, model)

    # measures
    all_fields = fields_of_tables(model, schemas, [t.alias for t in tables])
    for i, m in enumerate(model.measures):
        path, item = f"measures[{i}].expression", f"measure «{m.name}»"
        try:
            _check_measure(model, schemas, all_fields, m)
        except formulas.FormulaError as e:
            c.add(path, item, e.message, e.pos, e.length)
        _check_semi_additive(c, model, m, i, attribute_kinds)

    # hierarchies
    for i, (hname, levels) in enumerate(model.hierarchies):
        if not levels:
            c.add(f"hierarchies[{i}].levels", f"hierarchy «{hname}»", "A hierarchy needs at least one level")
        for j, lv in enumerate(levels):
            if lv in levels[:j]:
                c.add(f"hierarchies[{i}].levels[{j}]", f"hierarchy «{hname}»", f"The level «{lv}» is there twice")
            try:
                model.level(lv)
            except ModelError as e:
                c.add(f"hierarchies[{i}].levels[{j}]", f"hierarchy «{hname}»", str(e))

    # row rules: the attribute, and the permissions' two columns
    for i, r in enumerate(model.row_rules):
        item = f"row rule on «{r.attribute}»"
        if model.attribute(r.attribute) is None:
            c.add(f"row_rules[{i}].attribute", item, f"There is no attribute «{r.attribute}» in the model")
        if r.who and r.who == r.value:
            c.add(f"row_rules[{i}].permissions.value", item, ROW_RULE_SAME_COLUMN)
        perm = permissions[i] if permissions and i < len(permissions) else None
        if perm is not None:
            for key, col in (("who", r.who), ("value", r.value)):
                if col not in perm.columns:
                    c.add(f"row_rules[{i}].permissions.{key}", item, f"There is no column «{col}» in the permissions datasource")
    _check_aggregates(c, model)
    return sorted(c.problems, key=lambda p: p.path)


def _check_sort_by(c: Checked, model: Model) -> None:
    """`sort_by` of the attributes, once every attribute is known: it names an attribute (or a date level of a date attribute)
    of the same table, which is not the attribute itself and has no `sort_by` of its own (no chain)."""
    for i, a in enumerate(model.attributes):
        if not a.sort_by:
            continue
        path, item = f"attributes[{i}].sort_by", f"attribute «{a.name}»"
        if len(a.sort_by) > MAX_SORT_BY:  # the gateway's own limit
            c.add(path, item, f"«sort_by» is at most {MAX_SORT_BY} characters")
            continue
        try:
            target, _ = model.level(a.sort_by)
        except ModelError as e:
            c.add(path, item, str(e))
            continue
        if target.name == a.name:
            c.add(path, item, "An attribute cannot be ordered by itself" if a.sort_by == a.name
                  else f"An attribute cannot be ordered by a date level of itself: «{a.sort_by}»")
        elif target.table != a.table:
            c.add(path, item, f"«{a.sort_by}» is of table «{target.table}» and this attribute of «{a.table}»: "
                              "an attribute is ordered by one of its own table")
        elif target.sort_by:
            c.add(path, item, f"«{target.name}» is itself ordered by «{target.sort_by}»: an order does not follow a chain, "
                              "name the last attribute")
        elif model.table(a.table) is not None and model.crosses_many(a.table):
            c.add(path, item, "An attribute beyond a many-to-many join cannot be ordered by another: a fact row has several "
                              "values of both, and which key goes with which name is not told")


def _check_many(c: Checked, model: Model) -> None:
    """The `many` joins (a bridge): at most MAX_MANY, and none from a table that is itself beyond one. One bridge on a
    path keeps the meaning simple (a fact row is in the groups of one bridge's rows, not of their product)."""
    count = 0
    for i, t in enumerate(model.tables):
        if t.join is None or not t.join.many:
            continue
        count += 1
        path, item = f"tables[{i}].join.many", f"table «{t.alias}»"
        if count > MAX_MANY:
            c.add(path, item, f"A model has at most {MAX_MANY} many-to-many joins")
        try:
            beyond = model.crosses_many(t.join.from_)
        except ModelError:
            continue  # a circle of joins: said at its own table
        if beyond:
            c.add(path, item, f"«{t.join.from_}» is already beyond a many-to-many join: there is one bridge on a path, "
                              "so a many-to-many join cannot start from it")


def _check_aggregates(c: Checked, model: Model) -> None:
    """The aggregates: a name each, a grain that is not empty and names attributes (or their date levels) once."""
    seen: set[str] = set()
    for i, ag in enumerate(model.aggregates):
        item = f"aggregate «{ag.name}»"
        if ag.name in seen:
            c.add(f"aggregates[{i}].name", item, f"The name «{ag.name}» is used by another aggregate")
        seen.add(ag.name)
        if not ag.grain:
            c.add(f"aggregates[{i}].grain", item, "An aggregate needs at least one attribute in its grain")
        done: set[str] = set()
        for j, g in enumerate(ag.grain):
            try:
                a, _ = model.level(g)
                if model.crosses_many(a.table):
                    c.add(f"aggregates[{i}].grain[{j}]", item, f"«{g}» is beyond a many-to-many join: an aggregate holds one row of the facts "
                          "in one group, and an attribute across a bridge puts it in several; ask it from the model's own tables")
            except ModelError as e:
                c.add(f"aggregates[{i}].grain[{j}]", item, str(e))
            if g in done:
                c.add(f"aggregates[{i}].grain[{j}]", item, f"«{g}» is in the grain twice")
            done.add(g)


def _check_semi_additive(c: Checked, model: Model, m, i: int, kinds: dict[str, str]) -> None:
    """The `semi_additive` list of a measure: each item names an attribute of the model (not a date level)
    that can be ordered, once, with a take that exists; and the measure has an aggregate of its own, for
    the list to collapse (a measure that only does arithmetic over other measures has none)."""
    if not m.semi_additive:
        return
    item = f"measure «{m.name}»"
    own = False
    try:
        own = formulas.has_aggregate(formulas.parse(m.expression))
    except formulas.FormulaError:
        own = True  # the expression's own problem is said by its own path
    if not own:
        c.add(f"measures[{i}].semi_additive", item, "A semi-additive measure needs an aggregate of its own (SUM, AVG, MIN, MAX, …): "
                                                    "the list collapses it, and arithmetic over other measures has none; put the list on the measures it uses")
    seen: set[str] = set()
    for j, (attribute, take) in enumerate(m.semi_additive):
        path = f"measures[{i}].semi_additive[{j}]"
        if take not in TAKES:
            c.add(f"{path}.take", item, f"«{take}» is not a way to take a value: use {', '.join(TAKES)}")
        a = model.attribute(attribute)
        if a is None:
            hint = ""
            try:
                model.level(attribute)
                hint = " (a date level cannot be named here: name the date attribute itself)"
            except ModelError:
                pass
            c.add(f"{path}.attribute", item, f"There is no attribute «{attribute}» in the model{hint}")
            continue
        if model.crosses_many(a.table):
            c.add(f"{path}.attribute", item, f"The attribute «{attribute}» is beyond a many-to-many join: a fact row has several values of it, "
                                             "and a semi-additive measure needs one to take the first or the last by")
        if attribute in seen:
            c.add(f"{path}.attribute", item, f"The attribute «{attribute}» is already in the list: each one appears once")
        seen.add(attribute)
        if kinds.get(attribute) == sqltext.BOOL:
            c.add(f"{path}.attribute", item, f"The attribute «{attribute}» is a condition (true or false): it has no order to take the first or the last by")


def _check_attribute_expression(c: Checked, model: Model, schemas: dict[str, Schema | None], a, path: str, item: str) -> str | None:
    """A calculated attribute: one row, no aggregate, the fields of its table's join path.
    Returns the kind of what it gives (None when it could not be told)."""
    try:
        node = formulas.parse(a.expression)
        formulas.scan(node, aggregates=False)
        route = model.path(a.table)
        problem = check_fields(model, schemas, ex.fields_of(node), route)
        if problem:
            raise formulas.FormulaError(problem)
        bridge = model.bridge_of(a.table)
        if bridge is not None:
            # what is beyond a bridge is worked out on the bridge's side, where the facts and the tables before it are not
            outside = sorted(f for f in ex.fields_of(node) if model.bridge_of(f.partition(".")[0]) != bridge)
            if outside:
                raise formulas.FormulaError(f"[{outside[0]}] is not beyond the many-to-many join «{bridge}», as this attribute is: "
                                            "an attribute beyond a bridge reads only the bridge and the tables beyond it")
        fields = fields_of_tables(model, schemas, route)
        t = formulas.type_of(node, fields, aggregates=False)
        _translatable(node, fields)
    except formulas.FormulaError as e:
        c.add(f"{path}.expression", item, e.message, e.pos, e.length)
        return None
    except ModelError:
        return None  # a circle of joins: said at the attribute's table
    return {ex.NUM: sqltext.FLOAT, ex.TEXT: sqltext.TEXT, ex.DATE: sqltext.DATE, ex.DATETIME: sqltext.DATETIME,
            ex.BOOL: sqltext.BOOL}.get(t)


def _translatable(node: ex.Node, fields: dict[str, str], now=None) -> None:
    """The text of a row's formula can be written for the engines: what the report translator cannot
    write exactly (or a model does not have) is said here, with the reason, and not at the first question."""
    from datetime import datetime

    cols = {}
    for name, dtype in fields.items():
        kind = sqltext.kind_of_dtype(dtype)
        if kind is not None:
            cols[name] = sqltext.rsql.Col(sqltext.rsql.quote(name), kind)
    try:
        sqltext.translator(cols, now or datetime(2000, 1, 1))(node)
    except sqltext.Untranslatable as e:
        raise formulas.FormulaError(f"this formula cannot be written for the engines: {e}") from None
    except ex.EvalError as e:
        raise formulas.FormulaError(str(e)) from None


def _check_measure(model: Model, schemas: dict[str, Schema | None], all_fields: dict[str, str], measure) -> None:
    node = formulas.parse(measure.expression)
    formulas.scan(node, aggregates=True)
    # the names a context function of THIS text takes are checked here, in the text, so that the sentence says where
    # (the check below runs on the measure written out with the ones it uses, whose positions are another text's)
    formulas.check_context(node, model, names_only=True)
    expanded, changed = formulas.expand(node, model, (measure.name,))
    try:
        if not formulas.has_aggregate(expanded):
            raise formulas.FormulaError("A measure is an aggregate: it needs SUM, AVG, MIN, MAX, COUNT, COUNTDISTINCT, SUMIF or COUNTIF", *formulas._at(node))
        problem = check_fields(model, schemas, formulas.aggregate_fields(expanded), None)
        if problem:
            raise formulas.FormulaError(problem)
        beyond = beyond_many_field(model, formulas.aggregate_fields(expanded))
        if beyond:
            raise formulas.FormulaError(beyond_many_message(measure.name, beyond))
        formulas.check_context(expanded, model)
        calls: list[formulas.ContextCall] = []
        cut = formulas.cut_context(expanded, calls)
        fields = dict(all_fields)
        for c in calls:
            formulas.check_accumulable(c, measure.name)
            t = formulas.type_of(c.arg, all_fields, aggregates=True)
            if c.func == "PERCENT" and t != ex.NUM:
                raise formulas.FormulaError("PERCENT takes a measure that gives a number", *formulas._at(c.arg))
            fields[c.column] = {ex.NUM: "double", ex.TEXT: "string", ex.DATE: "date", ex.DATETIME: "datetime",
                                ex.BOOL: "bool"}.get(t, "double")
        formulas.type_of(cut, fields, aggregates=True)
        _translatable_measure(cut, calls, all_fields)
    except formulas.FormulaError as e:
        if changed:  # the positions belong to the text of another measure
            raise formulas.FormulaError(e.message) from None
        raise


def _translatable_measure(cut: ex.Node, calls: list[formulas.ContextCall], fields: dict[str, str]) -> None:
    """What a measure compiles to: the aggregates' arguments are rows' formulas, the arithmetic around
    them a formula of the groups' columns. Both are written once here, to find what cannot be. `cut`: the
    measure with its context calls taken out, `calls`: those, each a measure of its own (a branch's)."""
    from app.semantic import compile as semcompile

    fields = dict(fields)
    try:
        for c in calls:
            kind = semcompile.measure_plan(c.arg, fields).outer_sql.kind
            fields[c.column] = formulas.context_dtype(sqltext.FLOAT if kind == sqltext.rsql.NUM else kind)
        semcompile.measure_plan(cut, fields)
    except sqltext.Untranslatable as e:
        raise formulas.FormulaError(f"this formula cannot be written for the engines: {e}") from None
