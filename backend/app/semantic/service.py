"""What the routes and the worker's task do: read the tables' schemas, check, compile, ask.

The data stay on the engine: the chain is run as a preview is (`Engine.preview`), and what comes
to Python is the groups of the answer (at most `limit`), the few rows of the permissions of ONE
asker (at most MAX_PERMISSION_VALUES distinct values) and, for the key check, one row of counts
per table.

`engines` is a function from a name to the engine that runs the chain (the tests give their own).
"""
from __future__ import annotations

import logging
from dataclasses import dataclass, field
from datetime import datetime
from typing import Any, Callable

from app.engine.base import DataSource
from app.engine.operations import MAX_PIVOT_COLUMNS, PIVOT_LABEL_SEP, pivot_label
from app.reports import formats as report_formats
from app.semantic import additive as semadd
from app.semantic import aggregates as semagg
from app.semantic import check as semcheck
from app.semantic import compile as semcompile
from app.semantic import model as semmodel
from app.semantic import sqltext
from app.semantic.compile import RuleValues
from app.semantic import paths as sempaths
from app.semantic.layout import aggregate_order, layout as wide_layout
from app.semantic.model import Model, ModelError, NoRowsVisible, Schema

logger = logging.getLogger(__name__)

MAX_PERMISSION_VALUES = 10_000
# the most rows of the answer at the grain of rows × columns that a pivot is made from
MAX_PIVOT_LONG_ROWS = 200_000
# the cells of an answer with columns once spread (groups × combinations × measures): a bound on what is built in
# memory and sent, below the gateway's own bound on an answer's size
MAX_PIVOT_CELLS = 1_000_000
NO_ROWS = "No rows are visible to you in this model"

Engines = Callable[[str], Any]


def default_engines(name: str):
    from app.engine import get_engine

    return get_engine(name)


# ── the tables ───────────────────────────────────────────────────────────────
def _source(entry: Any, what: str) -> dict:
    src = (entry or {}).get("source") if isinstance(entry, dict) else None
    if not isinstance(src, dict) or not src.get("bucket") or not src.get("key"):
        raise ModelError(f"{what} has no source to read")
    return {"bucket": src["bucket"], "key": src["key"]}


def read_schema(engine_impl: Any, source: dict) -> Schema:
    """The columns of a table, from the engine: a preview of one row of the table itself."""
    result = engine_impl.preview(DataSource(**source), [], limit=1, use_cache=False)
    return Schema({c.name: c.dtype for c in result.columns})


_AGG_SCHEMAS: dict[tuple[str, str, str], tuple[float, Schema]] = {}
_AGG_SCHEMAS_SECONDS = 600.0


def _aggregate_schema(engine_impl: Any, engine: str, source: dict) -> Schema:
    """The columns of an aggregate file, read once per process for a few minutes: the file is written once under a
    key of its own (a new run writes new ones), and every question that could use it asked the engine for them
    again, a read of one row each. An aggregate that cannot be read is not remembered."""
    import time

    key = (engine, str(source.get("bucket")), str(source.get("key")))
    now = time.monotonic()
    hit = _AGG_SCHEMAS.get(key)
    if hit is not None and hit[0] > now:
        return hit[1]
    schema = read_schema(engine_impl, source)
    if len(_AGG_SCHEMAS) >= 512:
        _AGG_SCHEMAS.clear()
    _AGG_SCHEMAS[key] = (now + _AGG_SCHEMAS_SECONDS, schema)
    return schema


def resolve_schemas(tables: dict, engine_impl: Any) -> dict[str, Schema | None]:
    """alias → Schema: as the caller sent it (`columns`), or read from the table."""
    out = semmodel.schemas_from(tables)
    for alias, schema in list(out.items()):
        if schema is None:
            out[alias] = read_schema(engine_impl, _source(tables[alias], f"table «{alias}»"))
    return out


def _tables(payload: dict, model: Model) -> dict:
    tables = payload.get("tables")
    if not isinstance(tables, dict):
        raise ModelError("«tables» says, for each alias of the model, the source it is read from")
    missing = [t.alias for t in model.all_tables() if t.alias not in tables]
    if missing:
        raise ModelError(f"the table «{missing[0]}» of the model has no source in «tables»")
    return tables


def sources_of(tables: dict) -> dict[str, dict]:
    return {alias: _source(t, f"table «{alias}»") for alias, t in tables.items() if isinstance(t, dict) and t.get("source")}


# ── the asker and the row rules ──────────────────────────────────────────────
def identities(asker: Any) -> list[str]:
    """The names the permissions' `who` column can say the asker by: their login, their e-mail and each
    of their groups, compared without case and without the spaces around them. A login and a group
    of one name are one name here: the permissions are for whoever bears it."""
    if not isinstance(asker, dict):
        raise ModelError("A model with row rules is asked by someone: say who, as {login, email, groups}")
    out: list[str] = []
    for v in [asker.get("login"), asker.get("email"), *(asker.get("groups") or [])]:
        if isinstance(v, str) and v.strip() and v.strip().lower() not in out:
            out.append(v.strip().lower())
    if not out:
        raise ModelError("A model with row rules is asked by someone: the asker has no login, e-mail or group")
    return out


def read_rule(engine_impl: Any, engine: str, rule: semmodel.RowRule, source: dict, who: list[str]) -> RuleValues:
    """The values of the rule that this asker's names are given, from the permissions datasource: the
    rows of the asker only, their distinct values (as text). `*` among them is every value."""
    if rule.who == rule.value:
        raise ModelError("The permissions' «who» and «value» are one column")
    ops = [
        {"type": "select", "params": {"columns": [rule.who, rule.value]}},
        {"type": "rename", "params": {"mapping": {rule.who: "__tab_who", rule.value: "__tab_val"}}},
        {"type": "cast", "params": {"columns": {"__tab_who": "str", "__tab_val": "str"}}},
        {"type": "compute", "params": {"columns": [
            {"name": "__tab_key", "expr": sqltext.for_engine('lower(trim("__tab_who"))', engine)}]}},
        {"type": "filter", "params": {"column": "__tab_key", "operator": "in", "value": who}},
        {"type": "drop_nulls", "params": {"subset": ["__tab_val"]}},
        {"type": "group_by", "params": {"by": ["__tab_val"], "aggregations": [
            {"column": "__tab_val", "func": "count", "alias": "__tab_n"}]}},
        {"type": "limit", "params": {"n": MAX_PERMISSION_VALUES + 1}},
    ]
    result = engine_impl.preview(DataSource(**source), ops, limit=MAX_PERMISSION_VALUES, use_cache=False)
    if result.truncated:
        raise ModelError(f"The permissions give you more than {MAX_PERMISSION_VALUES} values for «{rule.value}»: "
                         "they are meant to be few; give a group instead of each value")
    values = [r["__tab_val"] for r in result.rows]
    if any(str(v).strip() == "*" for v in values):
        return RuleValues(star=True)
    return RuleValues(values=sorted({v for v in values}, key=str))


def resolve_rules(payload: dict, model: Model, engine_impl: Any, engine: str) -> list[RuleValues] | None:
    if not model.row_rules:
        return None
    who = identities(payload.get("asker"))
    permissions = payload.get("permissions") or []
    out = []
    for i, rule in enumerate(model.row_rules):
        if i >= len(permissions) or not permissions[i]:
            raise ModelError(f"The row rule on «{rule.attribute}» has no permissions source to read")
        out.append(read_rule(engine_impl, engine, rule, _source(permissions[i], f"the permissions of the rule on «{rule.attribute}»"), who))
    return out


# ── compile / query / check ──────────────────────────────────────────────────
def _read(payload: dict) -> tuple[Model, str]:
    if not isinstance(payload, dict):
        raise ModelError("the request must be an object")
    return semmodel.parse(payload.get("model")), semcompile.check_engine(payload.get("engine"))


def _flat(payload: dict) -> dict | None:
    flat = payload.get("flat")
    if flat is None:
        return None
    if not (isinstance(flat, dict) and flat.get("bucket") and flat.get("key") and isinstance(flat.get("columns"), list)):
        raise ModelError("«flat» is the materialized table: {bucket, key, columns: [{name, dtype}]}")
    return {"bucket": flat["bucket"], "key": flat["key"], "layout": _recorded_layout(flat.get("layout")),
            "rows": flat.get("rows") if isinstance(flat.get("rows"), int) and not isinstance(flat.get("rows"), bool) else None,
            "columns": {c["name"]: str(c.get("dtype") or "") for c in flat["columns"] if isinstance(c, dict) and "name" in c}}


def _recorded_layout(raw: Any) -> dict | None:
    """The layout the run recorded for the table (`flat.layout`), when it reads as one: three lists of names."""
    if not isinstance(raw, dict):
        return None
    out = {}
    for kind in ("order_by", "minmax", "bloom"):
        names = raw.get(kind)
        if not (isinstance(names, list) and all(isinstance(n, str) and n.strip() for n in names)):
            return None
        out[kind] = [n.strip() for n in names]
    return out


def _now(payload: dict) -> datetime:
    v = payload.get("now")
    if v is None:
        return datetime.now()
    try:
        if not isinstance(v, str):
            raise ValueError(v)
        return datetime.fromisoformat(v)
    except ValueError:
        raise ModelError("«now» is a date-time, as 2025-01-31T10:30:00") from None


def compile_payload(payload: dict, engines: Engines = default_engines, question: semcompile.Question | None = None) -> dict:
    """POST /semantic/compile: the chain of a question, or of the `flatten` form, or of an `aggregate`'s writing.
    A question with columns compiles at the grain the pivot is made from: its columns are attributes, the limit
    is the most cells a pivot may be made of (`question`: the one already read, or made by the caller).
    A question is asked of an aggregate when `aggregates` offers one that covers it (aggregates.py)."""
    model, engine = _read(payload)
    engine_impl = engines(engine)
    flat = _flat(payload)
    form = payload.get("form")
    if form not in ("question", "flatten", "aggregate"):
        raise ModelError("«form» is question, flatten or aggregate")
    tables = _tables(payload, model) if not flat and form != "question" else payload.get("tables") or {}
    now = _now(payload)
    if form in ("flatten", "aggregate"):
        if flat:
            raise ModelError("The wide table and the aggregates are made from the model's own tables")
        if payload.get("asker") is not None:
            # they are the model's own, for its run; they have no row rules, and what they hold is never shown
            # to a person: a question is what a person is shown, and a question has the rules
            raise ModelError("The wide table and the aggregates are for the model's run: a person is shown the answer to a question")
        schemas = resolve_schemas(tables, engine_impl)
        if form == "aggregate":
            plan = semcompile.compile_aggregate(model, schemas, sources_of(tables), str(payload.get("aggregate") or ""),
                                                payload.get("wide"), engine=engine, now=now)
        else:
            plan = semcompile.compile_flatten(model, schemas, sources_of(tables), engine=engine, now=now)
        return {"empty": False, "plan": plan.to_json()}
    if question is None:
        question = semcompile.read_question(payload.get("question"))
        if question.columns:
            question = question.long_form(min(question.limit * MAX_PIVOT_COLUMNS, MAX_PIVOT_LONG_ROWS))
    try:
        rules = resolve_rules(payload, model, engine_impl, engine)
        chosen, hints, path = _choose_path(payload, model, question, rules, engine_impl, engine, flat, now)
        if chosen is None and not flat:
            tables = _tables(payload, model)
        schemas = {} if flat or chosen else resolve_schemas(tables, engine_impl)
        sources = {} if flat or chosen else sources_of(tables)
        plan = semcompile.compile_question(model, schemas, sources, question, engine=engine, now=now, rules=rules, flat=flat, agg=chosen)
    except NoRowsVisible:
        return {"empty": True, "plan": None, "columns": _typed_empty_columns(payload, model, question, engine_impl, engine, flat, now),
                "warnings": [_no_rows()]}
    return {"empty": False, "plan": plan.to_json(), "hints": hints, "path": path}


def _choose_path(payload: dict, model: Model, question: semcompile.Question, rules: list[RuleValues] | None, engine_impl: Any,
                 engine: str, flat: dict | None, now: datetime) -> tuple[semagg.AggInput | None, dict, list[dict]]:
    """The table of the materialized model that answers the question for the least (paths.py): the aggregate, or None for the
    wide table; what the engine is told to find its copy; and the tables weighed, for `explain`."""
    order = _flat_layout(model, flat)["order_by"] if flat else []
    # an engine that keeps no copies is told nothing about an aggregate
    copies = hasattr(engine_impl, "has_copy")
    small = None
    for found in semagg.covering(model, payload.get("aggregates"), question, rules):
        agg = semagg.opened(model, found, question, rules, lambda src: _aggregate_schema(engine_impl, engine, src))
        if agg is not None:
            small = sempaths.Path(agg, found.rows, DataSource(bucket=agg.bucket, key=agg.key),
                                  {"sort_keys": aggregate_order(agg.grain, order), "indexes": {"minmax": [], "bloom": []}} if copies else {})
            break
    wide = sempaths.Path(None, flat["rows"], DataSource(bucket=flat["bucket"], key=flat["key"]), _wide_hints(model, flat)) if flat else None

    def chain(path: sempaths.Path) -> dict:
        return semcompile.compile_question(model, {}, {}, question, engine=engine, now=now, rules=rules, flat=flat, agg=path.agg).to_json()

    selective = bool(question.filters) or any(not r.star for r in rules or [])
    if small is None or (wide is not None and not sempaths.aggregate_answers(engine_impl, small, wide, selective, chain)):
        taken = wide
    else:
        taken = small
    if taken is None:
        return None, {}, []
    if small is None and copies and payload.get("explain"):
        wide.on_server = bool(engine_impl.has_copy(wide.source, **wide.hints))  # nothing was weighed: only to be said
    return taken.agg, taken.hints, [p.to_json(p is taken) for p in (small, wide) if p is not None]


MAX_REPORT_FORMAT = 64  # a report's format (app/reports/definition.py): the model's own may be longer


def report_format(pattern: str | None) -> str | None:
    """The model's format for a column as a report may write it (at most 64 characters and a pattern the reports read), else
    None: a dataset's fields carry it only then, so that a tile made from it is never refused nor fails at the render."""
    if not pattern or len(pattern) > MAX_REPORT_FORMAT:
        return None
    try:
        report_formats.check_pattern(pattern)
    except report_formats.FormatError:
        return None
    return pattern


def describe_payload(payload: dict, engines: Engines = default_engines) -> dict:
    """POST /semantic/describe: the columns a question would answer, WITHOUT reading any data: for each one
    {name, kind, format, role: "attribute" | "measure", reagg: "sum" | "min" | "max" | null, many}, in the order
    attributes then measures, and the `warnings` of compiling it. `reagg` is how a consumer may roll a measure up
    (additive.py: null is never re-aggregated); `many` is an attribute beyond a many-to-many join (its cells overlap).
    The question is compiled as for every asker (row rules let every value through: they change which rows come
    back, never the columns) and only the tables' schemas are needed: those sent in `columns`, else read as a
    compile reads them. A question with `columns` (a pivot) is not a dataset and is refused."""
    if not isinstance(payload, dict) or payload.get("question") is None:
        raise ModelError("Describe a question: {measures, attributes, filters, sort}")
    model, engine = _read(payload)
    question = semcompile.read_question(payload["question"])
    if question.columns:
        raise ModelError("A dataset of a model has no columns to spread: ask the attributes and the measures only")
    tables = _tables(payload, model)
    schemas = resolve_schemas(tables, engines(engine))
    rules = [RuleValues(star=True) for _ in model.row_rules] or None
    plan = semcompile.compile_question(model, schemas, sources_of(tables), question, engine=engine, now=_now(payload), rules=rules)
    kinds = {c.name: c for c in plan.columns}
    columns = []
    for name in question.attributes:
        c = kinds[name]
        columns.append({"name": name, "kind": c.kind, "format": c.format, "report_format": report_format(c.format), "role": "attribute", "reagg": None,
                        "many": semadd.crosses_many(model, name)})
    for name in question.measures:
        c = kinds[name]
        columns.append({"name": name, "kind": c.kind, "format": c.format, "report_format": report_format(c.format), "role": "measure", "reagg": semadd.classify(model, name),
                        "many": False})
    return {"columns": columns, "warnings": plan.warnings}


def _flat_layout(model: Model, flat: dict) -> dict:
    """The layout the run used for the wide table, as it recorded it; only a run from before it was recorded has it worked
    out again, from the columns."""
    if flat.get("layout") is not None:
        return flat["layout"]
    columns = []
    for name, dtype in flat["columns"].items():
        kind = sqltext.kind_of_dtype(dtype)
        if kind is not None:
            columns.append({"name": name, "kind": semcompile.kind_name(kind)})
    return wide_layout(model, columns)


def _wide_hints(model: Model, flat: dict) -> dict:
    """What an engine is told about a question that reads the wide table the run wrote: the order it was written in
    and the indexes the server's copy of it has (layout.py). The same layout the run worked out from the same model, so
    the copy a question asks for is the one the run built."""
    wide = _flat_layout(model, flat)
    if not wide["order_by"] and not wide["minmax"] and not wide["bloom"]:
        return {}
    return {"sort_keys": wide["order_by"], "indexes": {"minmax": wide["minmax"], "bloom": wide["bloom"]}}


def _ask(engine_impl: Any, plan: dict, **args: Any) -> Any:
    """The read of a question's own chain: as a preview, and with the server's query cache on for a few seconds when
    the engine has one (ClickHouse, `CLICKHOUSE_EXTERNAL__QUERY_CACHE_SECONDS`) and the server's `max_query_size` raised (ClickHouse and chDB: the
    row rules' values make a long text). Only this read: the permissions' and
    the schemas' are never kept, a changed permission is seen at once. The key of that cache is the text of the
    query, which holds the values the row rules gave the asker: another person's values are another text."""
    from app.core.config import get_settings
    from app.engine.query_tag import query_cache, query_size

    # the server the question goes to decides (an additional one has a value of its own)
    cfg = engine_impl.cfg if getattr(engine_impl, "server", None) else get_settings().clickhouse_external
    with query_cache(cfg.query_cache_seconds), query_size(semcompile.MAX_QUERY_SIZE):
        return engine_impl.preview(DataSource(bucket=plan["bucket"], key=plan["input_key"]), plan["operations"], **args)


def _no_rows() -> dict:
    return {"code": "no_rows_visible", "message": NO_ROWS}


def _empty_columns(model: Model, question: semcompile.Question) -> list[dict]:
    """The columns of an answer that has no rows to give: the names, and the formats; the kinds are not known
    without reading the tables."""
    cols = [{"name": n, "kind": "text", "format": ""} for n in question.attributes]
    cols += [{"name": n, "kind": "float", "format": (model.measure(n).format if model.measure(n) else "")} for n in question.measures]
    return cols


def _typed_empty_columns(payload: dict, model: Model, question: semcompile.Question, engine_impl: Any, engine: str,
                         flat: dict | None, now: Any) -> list[dict]:
    """`_empty_columns` with the kinds the model says (a date is a date, a count an int), as `describe_payload` compiles them:
    the row rules let every value through, they change the rows and never the columns. An answer with no rows typed as text
    would make `[Data.year] >= 2024` a text against a number, an error where the person has only to be told they see nothing.
    Whatever stops the compile (a table's schema that cannot be read now) leaves the plain columns."""
    from app.engine.query_tag import was_interrupted

    try:
        if flat:
            schemas, sources = {}, {}
        else:
            tables = _tables(payload, model)
            schemas, sources = resolve_schemas(tables, engine_impl), sources_of(tables)
        rules = [RuleValues(star=True) for _ in model.row_rules] or None
        plan = semcompile.compile_question(model, schemas, sources, question, engine=engine, now=now, rules=rules, flat=flat)
        kinds = {c.name: c for c in plan.columns}
        return [{"name": n, "kind": kinds[n].kind, "format": kinds[n].format} for n in [*question.attributes, *question.measures]]
    except Exception as e:  # noqa: BLE001 — the plain columns are what it was before
        if was_interrupted(e):
            raise
        return _empty_columns(model, question)


_EMPTY_DTYPES = {"int": "Int64", "float": "Float64", "bool": "Boolean", "date": "Date", "datetime": "Datetime"}


def _empty_frame(cols: list[dict]) -> Any:
    """The frame of an answer with no rows: a column of each kind the model says."""
    import polars as pl

    return pl.DataFrame({c["name"]: pl.Series(c["name"], [], dtype=getattr(pl, _EMPTY_DTYPES.get(c["kind"], "String"))) for c in cols})


def query_payload(payload: dict, engines: Engines = default_engines) -> dict:
    """POST /semantic/query: compiles the question and runs it as a preview is run. The answer:
    {columns: [{name, kind, format}], rows, truncated, warnings, tables} and, only when the request has
    `explain: true`, `path` (the tables a materialized model could be read from, weighed: paths.py) and `chain` (the operations, with the tables' sources and the rules' values in them: for
    whoever may see the model's own tables, never for the person the rows are shown to)."""
    if not isinstance(payload, dict) or payload.get("question") is None:
        raise ModelError("A query is a question: {measures, attributes, filters, sort, limit}")
    if payload.get("form") not in (None, "question"):
        raise ModelError("A query answers a question; the wide table is compiled, not queried")
    question = semcompile.read_question(payload["question"])
    if question.columns:
        return _query_pivot(payload, question, engines)
    compiled = compile_payload({**payload, "form": "question"}, engines, question)
    explain = payload.get("explain") is True
    if compiled["empty"]:
        out = {"columns": compiled["columns"], "rows": [], "truncated": False, "warnings": compiled["warnings"], "tables": []}
        if explain:
            out["chain"] = None
        return out
    plan = compiled["plan"]
    engine = semcompile.check_engine(payload.get("engine"))
    result = _ask(engines(engine), plan, limit=question.limit, use_cache=False, **compiled["hints"])
    out = {"columns": plan["columns"], "rows": result.rows, "truncated": bool(result.truncated),
           "warnings": plan["warnings"], "tables": plan["tables"]}
    if plan.get("aggregate"):
        out["aggregate"] = plan["aggregate"]  # said only when an aggregate was read, as `chain` is only with `explain`
    if explain:
        out["chain"] = plan["operations"]
        if compiled["path"]:
            out["path"] = compiled["path"]
    return out


def _values_order(combo: tuple) -> tuple:
    """Sorts combinations by their values, each attribute in turn, a NULL after every value."""
    return tuple((v is None, v if v is not None else 0) for v in combo)


def _query_pivot(payload: dict, question: semcompile.Question, engines: Engines) -> dict:
    """A question with columns. The measures are computed at the grain of rows × columns, as any question is (the
    semi-additive ones, the row rules, the materialized table, all as they are), and the answer is spread in
    width here. First the distinct combinations of the columns that exist (as many as the pivot of the flows
    allows: MAX_PIVOT_COLUMNS), then the answer «long» (one row for each group of rows × combination) cut at
    the groups asked, then each group is one row, a column for each (combination, measure). A combination
    the group has no row for is NULL, whatever the measure."""
    explain = payload.get("explain") is True
    base = {**payload, "form": "question"}
    engine_impl = engines(semcompile.check_engine(payload.get("engine")))

    def no_rows(compiled: dict) -> dict:
        model = semmodel.parse(payload.get("model"))
        cols = _empty_columns(model, semcompile.Question([], question.attributes, [], [], 1))
        out = {"columns": cols, "rows": [], "truncated": False, "warnings": compiled["warnings"], "tables": []}
        if explain:
            out["chain"] = None
        return out

    # 1. which combinations of the columns exist (with the filters and the rules of the question)
    found = compile_payload(base, engines, semcompile.Question([], question.columns, question.filters, [], MAX_PIVOT_COLUMNS + 1, [], list(question.columns)))
    if found["empty"]:
        return no_rows(found)
    plan = found["plan"]
    seen = _ask(engine_impl, plan, limit=MAX_PIVOT_COLUMNS + 1, use_cache=False, **found["hints"])
    if len(seen.rows) > MAX_PIVOT_COLUMNS:
        raise ModelError(f"The columns «{'», «'.join(question.columns)}» have more than {MAX_PIVOT_COLUMNS} distinct combinations, "
                         f"that is more than {MAX_PIVOT_COLUMNS} new columns (maximum {MAX_PIVOT_COLUMNS}). Are these the right columns?")
    # in the order of their values (a month 2 before a month 10), NULL last; a label stands for one combination
    raw = sorted({tuple(r[c] for c in question.columns) for r in seen.rows}, key=_values_order)
    labelled = [tuple(pivot_label(v) for v in combo) for combo in raw]
    joined = [PIVOT_LABEL_SEP.join(lab) for lab in labelled]
    if len(set(joined)) != len(joined):
        raise ModelError("Two combinations of the columns have the same label: choose other columns, or one column of them")

    # 2. the answer at the grain of rows × columns, as many rows as the groups asked need (and as fit once spread)
    wanted = question.limit if question.attributes else 1
    wanted = max(1, min(wanted, MAX_PIVOT_CELLS // max(len(labelled) * len(question.measures), 1)))
    cells = wanted * max(len(labelled), 1)
    long_limit = min(cells, MAX_PIVOT_LONG_ROWS)
    compiled = compile_payload(base, engines, question.long_form(long_limit))
    if compiled["empty"]:
        return no_rows(compiled)
    plan = compiled["plan"]
    long = _ask(engine_impl, plan, limit=long_limit, use_cache=False, **compiled["hints"])

    # 3. one row for each group (they come together: the rows are sorted by the rows' attributes first)
    groups: dict[tuple, list[dict]] = {}
    for r in long.rows:
        groups.setdefault(tuple(r[a] for a in question.attributes), []).append(r)
    keys = list(groups)
    truncated = bool(long.truncated)
    if len(keys) > wanted:
        keys, truncated = keys[:wanted], True
    elif long.truncated and long_limit < cells and len(keys) > 1:
        # the last group may have been cut in the middle: the whole ones are the answer, and there are more
        keys, truncated = keys[:-1], True
    index = {combo: i for i, combo in enumerate(raw)}
    meta = {c["name"]: c for c in plan["columns"]}
    cols = [meta[a] for a in question.attributes]
    named: list[tuple[str, str, int]] = []  # (name, measure, combination)
    for i, lab in enumerate(labelled):
        for m in question.measures:
            name = joined[i] if len(question.measures) == 1 else f"{joined[i]}{PIVOT_LABEL_SEP}{m}"
            named.append((name, m, i))
            cols.append({"name": name, "kind": meta[m]["kind"], "format": meta[m]["format"],
                         "pivot": {"attributes": question.columns, "values": list(lab), "measure": m}})
    names = [c["name"] for c in cols]
    if len(set(names)) != len(names):
        dup = next(n for n in names if names.count(n) > 1)
        raise ModelError(f"Two columns of the answer would be named «{dup}»: choose other attributes or measures")
    rows = []
    for key in keys:
        row: dict[str, Any] = dict(zip(question.attributes, key))
        row.update({name: None for name, _, _ in named})
        for r in groups[key]:
            i = index.get(tuple(r[c] for c in question.columns))
            if i is None:
                continue  # a combination that was not there a moment ago: the data moved between the two readings
            for m in question.measures:
                row[(joined[i] if len(question.measures) == 1 else f"{joined[i]}{PIVOT_LABEL_SEP}{m}")] = r[m]
        rows.append(row)
    out = {"columns": cols, "rows": rows, "truncated": truncated, "warnings": plan["warnings"], "tables": plan["tables"]}
    if plan.get("aggregate"):
        out["aggregate"] = plan["aggregate"]
    if explain:
        out["chain"] = plan["operations"]
        if compiled["path"]:
            out["path"] = compiled["path"]
    return out


# ── the keys ─────────────────────────────────────────────────────────────────
def key_check(model: Model, sources: dict[str, dict], engine_impl: Any, engine: str) -> list[dict]:
    """For each dimension: how many keys repeat in it (compound keys too). A key that repeats multiplies
    the facts' rows in the join and inflates the sums: it is a warning, never a stop. One row of counts
    comes back per table, whatever its size. A `many` join (a bridge) is left out: its key repeats by design."""
    out = []
    for t in model.tables:
        if t.join is None or t.join.many:  # that the key of a bridge repeats is what it says: no warning
            continue
        if t.alias not in sources:
            raise ModelError(f"The table «{t.alias}» has no source to read its keys from")
        cols = [right for _, right in t.join.on]
        ops = [
            {"type": "drop_nulls", "params": {"subset": cols}},
            {"type": "group_by", "params": {"by": cols, "aggregations": [{"column": cols[0], "func": "count", "alias": "__tab_n"}]}},
            {"type": "filter", "params": {"column": "__tab_n", "operator": "gt", "value": 1}},
            {"type": "compute", "params": {"columns": [{"name": "__tab_all", "expr": sqltext.for_engine("1", engine)}]}},
            {"type": "group_by", "params": {"by": ["__tab_all"], "aggregations": [
                {"column": "__tab_n", "func": "count", "alias": "keys"},
                {"column": "__tab_n", "func": "max", "alias": "max_repeat"},
                {"column": "__tab_n", "func": "sum", "alias": "rows"}]}},
        ]
        result = engine_impl.preview(DataSource(**sources[t.alias]), ops, limit=1, use_cache=False)
        row = result.rows[0] if result.rows else {"keys": 0, "max_repeat": 0, "rows": 0}
        out.append({"table": t.alias, "on": [list(p) for p in t.join.on], "repeated_keys": int(row["keys"]),
                    "max_repeat": int(row["max_repeat"]), "rows": int(row["rows"]),
                    **({"beyond_many": True} if model.bridge_of(t.alias) is not None else {})})
    return out


def key_warnings(keys: list[dict]) -> list[dict]:
    out = []
    for k in keys:
        if k["repeated_keys"]:
            cols = ", ".join(f"«{right}»" for _, right in k["on"])
            effect = ("Beyond a many-to-many join a fact row is counted once in each distinct group, so rows that repeat with the same "
                      "values change nothing, and repeated keys with different values put the fact row in each of their groups."
                      if k.get("beyond_many") else
                      "Every fact row that finds one of them is counted once for each, and the sums are inflated.")
            out.append({"code": "key_repeats", "table": k["table"], "repeated_keys": k["repeated_keys"], "message":
                        f"In table «{k['table']}» the key {cols} is not unique: {k['repeated_keys']} key(s) repeat, up to "
                        f"{k['max_repeat']} times. {effect}"})
    return out


def _not_the_interruption(exc: BaseException) -> None:
    """A request knocked down (superseded, timed out) is no problem of the model's: it goes on up, as it does in
    the rest of the engine, to be answered as a request superseded."""
    from app.engine.query_tag import was_interrupted

    if was_interrupted(exc):
        raise exc


def check_payload(payload: dict, engines: Engines = default_engines) -> dict:
    """POST /semantic/check: {problems: [{path, item, message, pos?, length?}], keys, warnings}. `keys` is
    asked for with `keys: true` and read only when the model has no problem."""
    try:
        model, engine = _read(payload)
    except ModelError as e:
        return {"problems": [{"path": "", "item": "The model", "message": str(e)}], "keys": None, "warnings": []}
    engine_impl = engines(engine)
    tables = payload.get("tables") if isinstance(payload.get("tables"), dict) else {}
    schemas: dict[str, Schema | None] = {}
    for t in model.all_tables():
        entry = tables.get(t.alias)
        schemas[t.alias] = None
        if not entry:
            continue
        try:
            schemas.update(resolve_schemas({t.alias: entry}, engine_impl))
        except Exception as e:  # noqa: BLE001 — a table that cannot be read is a problem of the model's, said in its place
            _not_the_interruption(e)
            logger.info("semantic check: table %s not read: %s", t.alias, e)
    perm_schemas: list[Schema | None] = []
    for i, entry in enumerate(payload.get("permissions") or []):
        try:
            perm_schemas.append(resolve_schemas({"p": entry}, engine_impl)["p"] if entry else None)
        except Exception as e:  # noqa: BLE001
            _not_the_interruption(e)
            logger.info("semantic check: permissions %d not read: %s", i, e)
            perm_schemas.append(None)
    problems = semcheck.check_model(model, schemas, perm_schemas)
    keys = None
    warnings: list[dict] = []
    if payload.get("keys") and not problems:
        keys = key_check(model, sources_of(tables), engine_impl, engine)
        warnings = key_warnings(keys)
    return {"problems": [p.to_json() for p in problems], "keys": keys, "warnings": warnings}


# ── who would see every row ──────────────────────────────────────────────────
MAX_STAR_NAMES = 100_000
MAX_LACKING_LISTED = 50


def read_star_names(engine_impl: Any, engine: str, rule: semmodel.RowRule, source: dict) -> set[str]:
    """Every name (trimmed, lower case) the permissions give `*` to for this rule: one pass over the permissions,
    one distinct name per row of the answer, whoever it is. The permissions themselves stay on the engine."""
    if rule.who == rule.value:
        raise ModelError("The permissions' «who» and «value» are one column")
    ops = [
        {"type": "select", "params": {"columns": [rule.who, rule.value]}},
        {"type": "rename", "params": {"mapping": {rule.who: "__tab_who", rule.value: "__tab_val"}}},
        {"type": "cast", "params": {"columns": {"__tab_who": "str", "__tab_val": "str"}}},
        {"type": "compute", "params": {"columns": [
            {"name": "__tab_key", "expr": sqltext.for_engine('lower(trim("__tab_who"))', engine)},
            {"name": "__tab_v", "expr": sqltext.for_engine('trim("__tab_val")', engine)}]}},
        {"type": "filter", "params": {"column": "__tab_v", "operator": "in", "value": ["*"]}},
        {"type": "drop_nulls", "params": {"subset": ["__tab_key"]}},
        {"type": "group_by", "params": {"by": ["__tab_key"], "aggregations": [
            {"column": "__tab_v", "func": "count", "alias": "__tab_n"}]}},
        {"type": "limit", "params": {"n": MAX_STAR_NAMES + 1}},
    ]
    result = engine_impl.preview(DataSource(**source), ops, limit=MAX_STAR_NAMES, use_cache=False)
    if result.truncated:
        raise ModelError(f"The permissions give «*» to more than {MAX_STAR_NAMES} names for «{rule.value}»: "
                         "they are meant to be few; give it to a group")
    return {str(r["__tab_key"]) for r in result.rows}


def readers_payload(payload: dict, engines: Engines = default_engines) -> dict:
    """POST /semantic/readers: of the people the gateway says may read a folder (`readers`, each
    {login, email, groups}), those who do NOT have `*` on every row rule of the model: they would see
    only part of the rows when reading the written table directly (docs/specs/semantic-models.md, «Row rules»).
    The permissions are read once per rule, whoever the readers are. The answer:
    {rules, readers, lacking_count, lacking: [{login, rules: [attribute]}]} (the first MAX_LACKING_LISTED)."""
    model, engine = _read(payload)
    readers = payload.get("readers")
    if not isinstance(readers, list) or not all(isinstance(r, dict) for r in readers):
        raise ModelError("«readers» is a list of {login, email, groups}")
    if not model.row_rules:
        return {"rules": 0, "readers": len(readers), "lacking_count": 0, "lacking": []}
    permissions = payload.get("permissions") or []
    engine_impl = engines(engine)
    stars: list[set[str]] = []
    for i, rule in enumerate(model.row_rules):
        if i >= len(permissions) or not permissions[i]:
            raise ModelError(f"The row rule on «{rule.attribute}» has no permissions source to read")
        stars.append(read_star_names(engine_impl, engine, rule,
                                     _source(permissions[i], f"the permissions of the rule on «{rule.attribute}»")))
    lacking: list[dict] = []
    count = 0
    for reader in readers:
        try:
            names = set(identities(reader))
        except ModelError:
            names = set()  # nobody can be said: the permissions cannot give them anything
        missing = [rule.attribute for rule, star in zip(model.row_rules, stars) if not (names & star)]
        if missing:
            count += 1
            if len(lacking) < MAX_LACKING_LISTED:
                login = reader.get("login") or reader.get("email") or ""
                lacking.append({"login": str(login), "rules": missing})
    return {"rules": len(model.row_rules), "readers": len(readers), "lacking_count": count, "lacking": lacking}


# ── who would see the rows of whoever sends ──────────────────────────────────
MAX_COVERS_RECIPIENTS = 200
MAX_COVERS_ROWS = 500_000
TOO_MANY_VALUES = "The permissions give someone more than {n} values for a rule of this model: they are meant to be few; give a group instead of each value"


def _permission_aggregate(engine_impl: Any, engine: str, rule: semmodel.RowRule, source: dict, names: list[str],
                          tail: list[dict], limit: int, *, values: list[str] | None = None, star: bool = False) -> list[dict]:
    """One small read of a rule's permissions, aggregated in the engine: the rows of `names` (lower case, trimmed), those whose
    value is one of `values` (exactly), or whose trimmed value is `*` (`star`), then `tail`. Nothing is loaded that is
    not asked for, and nothing of it leaves the engine but the aggregate."""
    from app.engine.query_tag import query_size

    if rule.who == rule.value:
        raise ModelError("The permissions' «who» and «value» are one column")
    ops: list[dict] = [
        {"type": "select", "params": {"columns": [rule.who, rule.value]}},
        {"type": "rename", "params": {"mapping": {rule.who: "__tab_who", rule.value: "__tab_val"}}},
        {"type": "cast", "params": {"columns": {"__tab_who": "str", "__tab_val": "str"}}},
        {"type": "compute", "params": {"columns": [
            {"name": "__tab_key", "expr": sqltext.for_engine('lower(trim("__tab_who"))', engine)},
            {"name": "__tab_t", "expr": sqltext.for_engine('trim("__tab_val")', engine)}]}},
        {"type": "filter", "params": {"column": "__tab_key", "operator": "in", "value": names}},
        {"type": "drop_nulls", "params": {"subset": ["__tab_val"]}},
    ]
    if star:
        ops.append({"type": "filter", "params": {"column": "__tab_t", "operator": "in", "value": ["*"]}})
    elif values is not None:
        ops.append({"type": "filter", "params": {"column": "__tab_val", "operator": "in", "value": values}})
    ops += tail
    ops.append({"type": "limit", "params": {"n": limit + 1}})
    with query_size(semcompile.MAX_QUERY_SIZE):  # `values` may be the thousands a rule allows: as long a text as the question's own
        result = engine_impl.preview(DataSource(**source), ops, limit=limit, use_cache=False)
    if result.truncated:
        raise ModelError(TOO_MANY_VALUES.format(n=MAX_PERMISSION_VALUES))
    return result.rows


def _distinct(by: list[str]) -> dict:
    return {"type": "group_by", "params": {"by": by, "aggregations": [{"column": "__tab_val", "func": "count", "alias": "__tab_n"}]}}


def covers_payload(payload: dict, engines: Engines = default_engines) -> dict:
    """POST /semantic/covers: for each of `recipients` (each {login, email, groups}), whether they are entitled to every
    value of every rule that `owner` (who schedules the send) is given (docs/specs/semantic-model-consumers.md, «The check of
    a scheduled send»). It is by VALUES, not by rows: a value of the owner's that has no row in the data still has to be the
    recipient's (prudent). Per rule: the recipient's `*` covers; else the owner's `*` does not; else the owner's values must be
    a subset of theirs (none: nothing could leak); a recipient covers iff every rule covers. The permissions are aggregated
    in the engine (the owner's values, who has `*`, how many values each name has, and which of the owner's values each name
    has): no table of them is loaded. The answer is `{rules, recipients: [{recipient, covers, rule, missing}]}` and holds NEVER
    a value: `rule` the attribute of the first rule that does not cover, `missing` how many of the owner's values the
    recipient lacks (null when the owner has every value)."""
    model, engine = _read(payload)
    recipients = payload.get("recipients")
    if not isinstance(recipients, list) or not all(isinstance(r, dict) for r in recipients):
        raise ModelError("«recipients» is a list of {login, email, groups}")
    if len(recipients) > MAX_COVERS_RECIPIENTS:
        raise ModelError(f"At most {MAX_COVERS_RECIPIENTS} recipients are checked at once")
    owner = identities(payload.get("owner"))

    def label(r: dict) -> str:
        return str(r.get("email") or r.get("login") or "")

    if not model.row_rules:
        return {"rules": 0, "recipients": [{"recipient": label(r), "covers": True, "rule": None, "missing": 0} for r in recipients]}
    names: list[list[str]] = []
    for r in recipients:
        try:
            names.append(identities(r))
        except ModelError:
            names.append([])  # nobody can be said: the permissions give them nothing
    everyone = sorted({n for ns in [owner, *names] for n in ns})
    permissions = payload.get("permissions") or []
    engine_impl = engines(engine)
    verdicts: list[dict] = [{"recipient": label(r), "covers": True, "rule": None, "missing": 0} for r in recipients]
    for i, rule in enumerate(model.row_rules):
        if i >= len(permissions) or not permissions[i]:
            raise ModelError(f"The row rule on «{rule.attribute}» has no permissions source to read")
        source = _source(permissions[i], f"the permissions of the rule on «{rule.attribute}»")
        read = lambda *a, **k: _permission_aggregate(engine_impl, engine, rule, source, *a, **k)  # noqa: E731
        # how many distinct values each name is given: a name with more than the bound is a mistake of the permissions
        for row in read(everyone, [_distinct(["__tab_key", "__tab_val"]), {"type": "group_by", "params": {
                "by": ["__tab_key"], "aggregations": [{"column": "__tab_val", "func": "count", "alias": "__tab_names"}]}}],
                len(everyone)):
            if int(row["__tab_names"]) > MAX_PERMISSION_VALUES:
                raise ModelError(TOO_MANY_VALUES.format(n=MAX_PERMISSION_VALUES))
        stars = {str(r["__tab_key"]) for r in read(everyone, [_distinct(["__tab_key"])], len(everyone), star=True)}
        owner_star = bool(set(owner) & stars)
        owner_values: list[str] = []
        if not owner_star:
            owner_values = sorted({str(r["__tab_val"]) for r in read(owner, [_distinct(["__tab_val"])], MAX_PERMISSION_VALUES)}, key=str)
        held: dict[str, set[str]] = {}
        if owner_values and any(not (set(ns) & stars) for ns in names):
            # which of the owner's values each name has: only the pairs that matter to the owner, never the table
            for row in read(everyone, [_distinct(["__tab_key", "__tab_val"])], MAX_COVERS_ROWS, values=owner_values):
                held.setdefault(str(row["__tab_key"]), set()).add(str(row["__tab_val"]))
        for verdict, who in zip(verdicts, names):
            if not verdict["covers"] or set(who) & stars:
                continue
            if owner_star:
                verdict.update(covers=False, rule=rule.attribute, missing=None)
                continue
            mine = set(owner_values)
            lacking = mine - set().union(*(held.get(n, set()) for n in who)) if who else mine
            if lacking:
                verdict.update(covers=False, rule=rule.attribute, missing=len(lacking))
    return {"rules": len(model.row_rules), "recipients": verdicts}


# ── a question as a dataset of a dashboard or a report ───────────────────────
# (docs/specs/semantic-model-consumers.md, «Reading a model dataset» and «The cache»)
TOO_LONG = "The model took too long: ask at a coarser grain or filter more"


class ModelTimeout(ModelError):
    """The model did not answer in the seconds a dataset gives it; its query was stopped on the engine's server."""


@dataclass
class FrameAnswer:
    """A dataset's answer: the rows as a frame (never Python's dicts), and what a consumer is told about it."""

    columns: list[dict]  # [{name, kind, format}], the model's own words for each
    dtypes: dict[str, str]  # name → the engine's dtype, as a chain read by a report gives it
    frame: Any  # polars.DataFrame
    truncated: bool  # more rows than `cap`
    warnings: list[dict] = field(default_factory=list)
    no_rows_visible: bool = False  # the row rules let this asker see nothing: the frame is empty, with its columns
    tables: list[str] = field(default_factory=list)
    aggregate: str | None = None


@dataclass
class CountAnswer:
    """What a dataset's question gives, counted and not read: the first rows as a frame, and how many there are up to the cap."""

    columns: list[dict]
    dtypes: dict[str, str]
    head: Any  # polars.DataFrame, the first rows
    rows: int  # at most `cap`
    over: bool  # more rows than `cap`
    warnings: list[dict] = field(default_factory=list)
    no_rows_visible: bool = False


def count_frame(payload: dict, cap: int, seconds: float, head: int = 20, engines: Engines | None = None) -> CountAnswer:
    """A dataset's question counted, for the designer's dialog: the same compile as `query_frame` (the chain ends with the cap's
    own limit, so that the count sees `cap` + 1 rows at most), then the first `head` rows and, apart, the rows counted up to
    `cap` by the engine (`count_rows`: it stops at the cap and sends no row), so that `cap` + 1 rows are never held in memory
    to be counted. Both reads are told what the table's copy is (`hints`), as a question's are. On BigQuery, which
    charges for the bytes a query scans, the question is asked once, up to the cap, and counted on what came back."""
    import inspect
    import uuid

    import polars as pl

    from app.engine.query_tag import query_tag
    from app.semantic.deadline import Overrun, deadline

    engines = engines or default_engines
    question = _dataset_question(payload, cap)  # the chain is the dataset's, whole: it is the count that is capped, not the question
    head = min(head, cap)  # never more rows shown than the count says there are
    try:
        with query_tag(f"tab-model:{uuid.uuid4().hex}"), deadline(seconds):
            compiled = compile_payload({**payload, "form": "question"}, engines, question)
            if compiled["empty"]:
                cols = compiled["columns"]
                frame = _empty_frame(cols)
                return CountAnswer(cols, {n: str(t) for n, t in frame.schema.items()}, frame, 0, False, compiled["warnings"],
                                   no_rows_visible=True)
            plan = compiled["plan"]
            name = semcompile.check_engine(payload.get("engine"))
            engine = engines(name)
            hints = compiled["hints"]
            framed = "frame" in inspect.signature(engine.preview).parameters
            extra: dict[str, Any] = {"frame": True} if framed else {}
            if name == "bigquery":
                result = _ask(engine, plan, limit=cap, use_cache=False, **hints, **extra)
                got = result.frame if framed and result.frame is not None else pl.DataFrame(result.rows)
                return CountAnswer(plan["columns"], {c.name: c.dtype for c in result.columns}, got.head(head), min(got.height, cap),
                                   bool(result.truncated), plan["warnings"])
            result = _ask(engine, plan, limit=head, use_cache=False, **hints, **extra)
            counted = engine.count_rows(DataSource(bucket=plan["bucket"], key=plan["input_key"]), plan["operations"], cap, **hints)
    except Overrun:
        raise ModelTimeout(TOO_LONG) from None
    frame = result.frame if framed and result.frame is not None else pl.DataFrame(result.rows)
    return CountAnswer(plan["columns"], {c.name: c.dtype for c in result.columns}, frame, min(counted, cap), counted > cap,
                       plan["warnings"])


def _dataset_question(payload: dict, cap: int) -> semcompile.Question:
    """The question as a dataset asks it: the ceiling of rows is the dataset's (`cap`, not the route's MAX_LIMIT) and
    a pivot is not a dataset."""
    if not isinstance(payload, dict) or not isinstance(payload.get("question"), dict):
        raise ModelError("A model dataset is a question: {measures, attributes, filters, sort}")
    if payload.get("form") not in (None, "question"):
        raise ModelError("A dataset asks a question; the wide table is compiled, not asked")
    raw = {k: v for k, v in payload["question"].items() if k != "limit"}  # a dataset has no limit of its own: the cap
    question = semcompile.read_question(raw)
    if question.columns:
        raise ModelError("A dataset of a model has no columns to spread: ask the attributes and the measures only")
    question.limit = cap
    return question


def chain_key(payload: dict, cap: int, engines: Engines | None = None) -> str:
    """What a model dataset's rows are named by in the cache: a digest of the **compiled chain**, and not of the
    question as it was sent (which holds who asks). The rule values of the asker are read first, as a compile does
    (one small read of each permissions table, never kept), and the chain holds their resolved values, the tables'
    sources (their data versions), the aggregate or the wide table chosen, the date literals; with the engine and
    the cap. So two askers with the same effective rows share one key, two with other values never do, and
    whoever sees nothing shares the key of everyone who sees nothing. The asker's name is not in it.

    A question that cannot be compiled (a measure gone, a table gone, a moment's failure reading a permissions table)
    has a key of its own, unique to the request: it holds nothing of the asker, so whatever the read that follows gets
    is never served to anyone else."""
    import hashlib
    import json
    import uuid

    from app.core.config import get_settings
    from app.engine.query_tag import query_tag, was_interrupted
    from app.semantic.deadline import Overrun, deadline

    engines = engines or default_engines
    try:
        question = _dataset_question(payload, cap)
        engine = semcompile.check_engine(payload.get("engine"))
        # the compile reads the permissions' table and the tables' schemas: it has the time of a read, and its queries carry
        # a label, so that the engine can stop them on the server (an `Overrun` is a key of its own, as any compile that fails)
        with query_tag(f"tab-model:{uuid.uuid4().hex}"), deadline(get_settings().semantic.dataset_seconds):
            compiled = compile_payload({**payload, "form": "question"}, engines, question)
        if compiled["empty"]:
            # the model and its version are in it: the entry keeps what the model says of each column (`classes`), and two
            # models can be asked the same names and see nothing
            what: Any = {"empty": True, "columns": compiled["columns"],
                         "model": hashlib.sha256(json.dumps(payload.get("model"), sort_keys=True, default=str).encode()).hexdigest()}
        else:
            plan = compiled["plan"]
            what = {"bucket": plan["bucket"], "key": plan["input_key"], "operations": plan["operations"]}
    except Exception as e:  # noqa: BLE001 — a key is still needed for whatever the read will say
        # an `Overrun` comes from the interruption the deadline raised, which stays in its `__context__`: it is this key's own
        # failure, not a request knocked down (the tiles that read no model must not be told «superseded»)
        if not isinstance(e, Overrun) and was_interrupted(e):
            raise
        if not isinstance(e, ModelError):  # a question the model refuses is told to who asks; this one nobody would see
            logger.warning("no key for a model's question, its answer is not kept: %s: %.300s", type(e).__name__, e)
        # unique to this request: the key holds nothing of the asker, so the rows a read under it gets (the read that
        # follows may succeed where the compile failed, e.g. a moment's timeout of the permissions table) must never
        # be served to anyone else
        what = {"cannot": f"{type(e).__name__}: {e}", "once": uuid.uuid4().hex}
        engine = str(payload.get("engine") if isinstance(payload, dict) else "")
    text = json.dumps({"chain": what, "engine": engine, "cap": cap}, sort_keys=True, separators=(",", ":"), default=str)
    return hashlib.sha256(text.encode()).hexdigest()


def query_frame(payload: dict, cap: int, seconds: float, engines: Engines | None = None) -> FrameAnswer:
    """A question as a dataset of a dashboard or a report reads it: the same compile and the same chain as
    `query_payload`, run as a preview is, with the rows as a frame and the ceiling `cap` (one more row is looked at,
    so that «more than the cap» is known: `truncated`). `seconds`: past them the work is interrupted and the engine
    stops its query on the server; `ModelTimeout` says so. A question the row rules answer with nothing is not an
    error: an empty frame with its columns, `no_rows_visible`."""
    import inspect
    import uuid

    import polars as pl

    from app.engine.query_tag import query_tag
    from app.semantic.deadline import Overrun, deadline

    engines = engines or default_engines
    question = _dataset_question(payload, cap)
    try:
        # the label every query of this read carries: what the engine kills on the server when the time is over
        with query_tag(f"tab-model:{uuid.uuid4().hex}"), deadline(seconds):
            compiled = compile_payload({**payload, "form": "question"}, engines, question)
            if compiled["empty"]:
                cols = compiled["columns"]
                frame = _empty_frame(cols)
                return FrameAnswer(cols, {n: str(t) for n, t in frame.schema.items()}, frame, False, compiled["warnings"],
                                   no_rows_visible=True)
            plan = compiled["plan"]
            engine = engines(semcompile.check_engine(payload.get("engine")))
            args: dict[str, Any] = {"limit": question.limit, "use_cache": False, **compiled["hints"]}
            framed = "frame" in inspect.signature(engine.preview).parameters
            if framed:
                args["frame"] = True
            result = _ask(engine, plan, **args)
    except Overrun:
        raise ModelTimeout(TOO_LONG) from None
    frame = result.frame if framed and result.frame is not None else pl.DataFrame(result.rows)
    return FrameAnswer(plan["columns"], {c.name: c.dtype for c in result.columns}, frame, bool(result.truncated),
                       plan["warnings"], tables=plan["tables"], aggregate=plan.get("aggregate"))
