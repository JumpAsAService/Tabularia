"""Reading a report's datasets and its parameters, as the gateway resolved them.

The gateway checks rights dataset by dataset and sends what to read (docs/specs/reports.md,
«Rendering (engine)»), one of:

  {"bucket", "input_key", "operations", "engine"}   a chain on the catalog, as a SQL script's
                                                     or a view's (read as a preview is, without
                                                     the step cache)
  {"connection", "sql"}                              a query on a database connection, the
                                                     password still encrypted
  {"rows": [...], "columns": [{"name", "type"}]}     rows given as they are (fixed data, tests)
  {"semantic": {...}}                                a question to a semantic model, as the gateway
                                                     prepared it (the body of POST /semantic/query,
                                                     with the asker's identity): its answer is the
                                                     dataset (docs/specs/semantic-model-consumers.md)

At most REPORTS__MAX_ROWS rows per dataset are read, and one more to know when there are
more: then the render stops and names the dataset. The values are made plain for the
expressions — decimals as floats, date-times in the report's time zone and without it (one
without a zone is a UTC instant, the engines' standard: app/engine/temporal.py) — and the
report's calculated fields are added to every row.

A query's and a chain's rows are read as columns and stay so (app/reports/frames.py): the
dataset's `table`. Its `rows`, Python's dicts, are made only when the interpreter asks for
them (an item DuckDB leaves to it, the choices of a parameter).
"""
from __future__ import annotations

import math
from dataclasses import dataclass, field
from datetime import date, datetime
from typing import Any
from zoneinfo import ZoneInfo

from app.core import placeholders as ph
from app.reports import definition as rd
from app.reports import expressions as ex
from app.reports import frames
from app.reports.errors import ModelUnavailable, OverCap, ReportError


class DataSet:
    """A dataset read: its columns (name → type, as the engine names it), and its rows as
    Python's dicts, or in columns (`table`, whose rows are made when asked for). `read_at`: when
    a cache read them from their source (None: just now), `from_cache`: this time it did not."""

    def __init__(self, name: str, columns: dict[str, str], rows: list[dict[str, Any]] | None = None,
                 table: frames.Table | None = None):
        self.name = name
        self.columns = columns
        self._rows = rows
        self.table = table
        self.read_at: datetime | None = None
        self.from_cache = False
        # of a dataset that asks a semantic model: the answer's warnings, and `notice` ("no_rows_visible")
        self.warnings: list[dict] = []
        self.notice: str | None = None
        # of a dataset that asks a semantic model: what the model says NOW of each column of the answer ({"reagg", "many"},
        # `live_classes`), against what the definition kept of it when it was saved
        self.model_classes: dict[str, dict] = {}

    @property
    def rows(self) -> list[dict[str, Any]]:
        if self._rows is None:
            self._rows = self.table.rows() if self.table is not None else []
        return self._rows

    @rows.setter
    def rows(self, rows: list[dict[str, Any]]) -> None:
        self._rows = rows

    def __repr__(self) -> str:
        return f"DataSet({self.name!r}, {len(self.columns)} columns, {'columns' if self.table else 'rows'})"


def used_datasets(report: rd.Report, items: list[Any] | None = None) -> list[str]:
    """The datasets a render reads: the items' (`items`: these only), and those named inside
    aggregates and LOOKUPs."""
    names = {d.name for d in report.datasets}
    used: list[str] = []

    def add(name: str | None) -> None:
        if name and name in names and name not in used:
            used.append(name)

    def walk(text: str | None) -> None:
        if not text:
            return
        try:
            node = rd.parse(text)
        except ex.ExpressionError:
            return
        stack = [node]
        while stack:
            n = stack.pop()
            if isinstance(n, ex.Call):
                if n.name in ex.AGGREGATES:
                    add(ex.scope_name(n, names))
                elif n.name == "LOOKUP" and len(n.args) == 4 and isinstance(n.args[3], ex.Lit):
                    add(n.args[3].value)
                stack.extend(n.args)
            elif isinstance(n, ex.Unary):
                stack.append(n.arg)
            elif isinstance(n, ex.Binary):
                stack.extend((n.left, n.right))

    only = report.datasets[0].name if len(report.datasets) == 1 else None
    for it in [it for _, it in report.items()] if items is None else items:
        add(getattr(it, "dataset", None))
        if it.visible and getattr(it, "dataset", None) is None:
            add(only)  # its condition reads the report's one dataset
        if it.type == "text":
            text, is_expr = ex.text_value(it.value)
            if is_expr:
                if it.dataset is None and len(report.datasets) == 1:
                    add(report.datasets[0].name)
                walk(text)
        walk(it.visible)
        for value in _expressions_of(it):
            walk(value)
    done: set[str] = set()
    while set(used) - done:  # a field may name a dataset whose fields name another
        for d in report.datasets:
            if d.name in used and d.name not in done:
                done.add(d.name)
                for c in d.calculated:
                    walk(c.expr)
    return used


def _expressions_of(it: Any) -> list[str | None]:
    if it.type == "table":
        out = [it.filter] + [c.value for c in it.columns] + [c.total for c in it.columns]
        out += [g.label for g in it.groups] + [r.when for c in it.columns for r in c.rules]
        out += [g.by for g in it.groups] + [s.by for s in it.sort]
        if it.matrix:
            out += [it.matrix.value, *it.matrix.levels]
        return out
    if it.type == "chart":
        return [s.value for s in it.series] + [it.options.target if isinstance(it.options.target, str) else None,
                                               it.options.sort_by, it.category, it.split_by]
    if it.type == "kpi":
        return [it.value, it.compare, it.sparkline.value if it.sparkline else None,
                it.sparkline.category if it.sparkline else None]
    return []


_plain = frames.plain


def _non_finite(columns: dict[str, str], rows: list[dict]) -> None:
    """The preview writes NaN and infinity as text (JSON has neither): in a column of
    floats they are no number at all."""
    floats = [c for c, t in columns.items() if t.lower().startswith("float")]
    for row in rows:
        for c in floats:
            if isinstance(row.get(c), str):
                row[c] = None


def _preview(engine: Any, source: Any, operations: list, max_rows: int) -> Any:
    """The chain read as a preview without the cache, as a DataFrame when the engine gives
    one (preview(frame=True))."""
    import inspect

    if "frame" in inspect.signature(engine.preview).parameters:
        return engine.preview(source, operations, limit=max_rows, use_cache=False, frame=True)
    return engine.preview(source, operations, limit=max_rows, use_cache=False)


def _read_one(name: str, spec: dict, max_rows: int) -> tuple[dict[str, str], Any, bool]:
    """(columns, rows or a DataFrame, over the cap)."""
    from app.engine.exceptions import EngineError, SourceNotFoundError
    from app.ingest.converters import IngestError

    try:
        if "semantic" in spec:
            got = read_semantic(name, spec["semantic"], max_rows, bool(spec.get("restricted")), spec.get("model_ref"))
            return got.columns, got.frame, got.over
        if "rows" in spec:
            rows = [dict(r) for r in spec.get("rows") or []]
            cols = spec.get("columns") or []
            columns = ({c["name"]: c.get("type", "") for c in cols} if isinstance(cols, list) else dict(cols))
            if not columns and rows:
                columns = {k: "" for k in rows[0]}
            return columns, rows[:max_rows], len(rows) > max_rows
        if "connection" in spec:
            from app.ingest.db_source import DbConnectionSpec, query_rows

            df, truncated = query_rows(DbConnectionSpec(**spec["connection"]), spec.get("sql") or "", max_rows)
            return {n: str(t) for n, t in df.schema.items()}, df, truncated
        if "input_key" in spec:
            from app.engine import DEFAULT_ENGINE, DataSource, get_engine

            engine = get_engine((spec.get("engine") or DEFAULT_ENGINE).lower())
            source = DataSource(bucket=spec["bucket"], key=spec["input_key"])
            operations = spec.get("operations") or []
            # a datasource read as it is: counting it costs a scan that stops at the cap, while
            # reading cap+1 rows to find it too big cost 10-17 s and 1.5 GB at 3 million (bug hunt
            # 2026-11-03). With steps the count would compute them twice: they are read at once
            if not operations and engine.count_rows(source, [], max_rows) > max_rows:
                return {}, [], True
            result = _preview(engine, source, operations, max_rows)
            columns = {c.name: c.dtype for c in result.columns}
            if result.frame is not None:
                return columns, result.frame, result.truncated
            _non_finite(columns, result.rows)
            return columns, result.rows, result.truncated
    except SourceNotFoundError as e:
        raise ReportError(f"dataset «{name}»: {e}", "not_found") from None
    except (EngineError, IngestError) as e:
        raise ReportError(f"dataset «{name}»: {e}") from None
    raise ReportError(f"dataset «{name}»: the gateway sent nothing the engine knows how to read")


def read_dataset(name: str, spec: Any, max_rows: int, tz: ZoneInfo) -> DataSet:
    """One dataset, read: ReportError naming it when it is missing or over the cap."""
    if not isinstance(spec, dict):
        raise ReportError(f"the dataset «{name}» was not sent with the report: it cannot be read")
    if "semantic" in spec:
        got = read_semantic(name, spec["semantic"], max_rows, bool(spec.get("restricted")), spec.get("model_ref"))
        if got.over:
            raise over_cap(name, got.cap, model=True)
        ds = dataset_from(name, got.columns, got.frame, tz)
        ds.warnings, ds.notice, ds.model_classes = got.warnings, got.notice, got.classes
        return ds
    columns, rows, truncated = _read_one(name, spec, max_rows)
    if truncated:
        raise over_cap(name, max_rows)
    return dataset_from(name, columns, rows, tz)


# ── a question to a semantic model ───────────────────────────────────────────
NO_ROWS_VISIBLE = "no_rows_visible"


def semantic_cap(max_rows: int) -> int:
    """The rows a dataset that asks a model may have: the least of the report's or dashboard's cap and
    SEMANTIC__DATASET_MAX_ROWS."""
    from app.core.config import get_settings

    return min(max_rows, get_settings().semantic.dataset_max_rows)


@dataclass
class SemanticRead:
    columns: dict[str, str]
    frame: Any  # polars.DataFrame, `cap` rows at most
    over: bool  # the model has more rows than `cap`
    cap: int
    warnings: list[dict] = field(default_factory=list)  # of the answer: for the designer's dataset panel, never the viewer's
    notice: str | None = None  # `no_rows_visible`: the row rules let this reader see nothing
    classes: dict[str, dict] = field(default_factory=dict)  # `live_classes` of the question

    def extra(self) -> dict:
        """What is kept beside the rows in the cache."""
        return {k: v for k, v in (("warnings", self.warnings), ("notice", self.notice), ("classes", self.classes)) if v}


# what the engine says of itself, for a reader who does not read every table of the model: nothing of tables, columns or SQL
# (the same words as the gateway's route, gateway-go/internal/api/semantic_models_ask.go)
ENGINE_GENERIC = "The engine could not answer this question: try again later, or tell whoever edits the model"


def live_classes(payload: Any) -> dict[str, dict]:
    """What the model says now of each column its question asks: {name: {"reagg": "sum" | "min" | "max" | None, "many": bool}}
    (app/semantic/additive.py, as `service.describe_payload` says it). A column the model cannot classify is one that does
    not add up (a measure) or that overlaps (an attribute)."""
    from app.semantic import additive as semadd
    from app.semantic import model as semmodel

    question = payload.get("question") if isinstance(payload, dict) else None
    if not isinstance(question, dict):
        return {}
    try:
        model = semmodel.parse(payload.get("model"))
    except Exception:  # noqa: BLE001 — a model that does not read classifies nothing: every column is the worst case
        model = None
    out: dict[str, dict] = {}
    for name in question.get("attributes") or []:
        if isinstance(name, str):
            try:
                many = bool(semadd.crosses_many(model, name))
            except Exception:  # noqa: BLE001
                many = True
            out[name] = {"reagg": None, "many": many, "role": "attribute"}
    for name in question.get("measures") or []:
        if isinstance(name, str):
            try:
                reagg = semadd.classify(model, name)
            except Exception:  # noqa: BLE001
                reagg = None
            out[name] = {"reagg": reagg, "many": False, "role": "measure"}
    return out


def _model_of(ref: Any) -> str:
    """Which model and which version a dataset read, appended to what stopped it."""
    if not isinstance(ref, dict) or not ref.get("name"):
        return ""
    version = f", version {ref['version']}" if ref.get("version") is not None else ""
    return f" (the model «{ref['name']}»{version})"


def _name_gone(name: str, e: Any, spec: Any, ref: Any) -> str:
    """The sentence of a name the model no longer has (docs/specs/semantic-model-consumers.md, «The answer, tile by tile»):
    the model, the name with the closest that exists, the version, the dataset to edit."""
    import difflib

    from app.semantic import model as semmodel

    try:
        parsed = semmodel.parse(spec.get("model"))
        known = [a.name for a in parsed.attributes] if e.kind == "attribute" else [m.name for m in parsed.measures]
    except Exception:  # noqa: BLE001 — a model that does not read has no names to offer
        known = []
    close = difflib.get_close_matches(e.name, known, n=1, cutoff=0.6)
    model = f"«{ref['name']}»" if isinstance(ref, dict) and ref.get("name") else ""
    since = f" in version {ref['version']}" if isinstance(ref, dict) and ref.get("version") is not None else ""
    return (f"The model {model} no longer has the {e.kind} «{e.name}» (it was renamed or removed{since})."
            + (f" The closest name is «{close[0]}»." if close else "") + f" Edit the dataset «{name}».").replace("model  ", "model ")


def read_semantic(name: str, spec: Any, max_rows: int, restricted: bool = False, ref: Any = None) -> SemanticRead:
    """A dataset that asks a semantic model: `spec` is what the gateway prepared (`semanticmodels.PrepareAsk`: the
    body of POST /semantic/query, with `asker`). The model's engine answers, the rows come as a frame, `cap` + 1
    are looked at so that more than the cap is said (`over`), and past SEMANTIC__DATASET_SECONDS the query is
    stopped on the engine's server. ReportError when it cannot: `ModelUnavailable` (tile code `model`) for what the
    model says (a name that is gone, a rule that cannot be read), a `timeout` for the time. `restricted`: the reader does not
    read every table of the model, so what the engine says of itself is said in general words. `ref`: what the gateway
    says the dataset reads (`{"name", "version"}`), for the sentence of a model that changed under the dataset."""
    from app.core.config import get_settings

    cap = semantic_cap(max_rows)
    if not isinstance(spec, dict):
        raise ReportError(f"dataset «{name}»: the question to the model was not sent")

    def read() -> SemanticRead:
        from app.semantic import service

        answer = service.query_frame(spec, cap, get_settings().semantic.dataset_seconds)
        return SemanticRead(answer.dtypes, answer.frame, answer.truncated, cap, answer.warnings,
                            NO_ROWS_VISIBLE if answer.no_rows_visible else None, live_classes(spec))

    return guarded_semantic(name, spec, restricted, ref, read)


def guarded_semantic(name: str, spec: Any, restricted: bool, ref: Any, work: Any) -> Any:
    """`work()` with what can go wrong with a question to a model said as a dataset says it: the model's own words
    (`ModelUnavailable`, tile code `model`), the time, the engine (in general words for a reader who does not read every table)."""
    from app.engine.exceptions import EngineError, SourceNotFoundError
    from app.ingest.converters import IngestError
    from app.semantic import service
    from app.semantic.formulas import FormulaError
    from app.semantic.model import ModelError, NameGone

    try:
        return work()
    except service.ModelTimeout as e:
        raise ReportError(str(e), "timeout") from None
    except NameGone as e:
        raise ModelUnavailable(_name_gone(name, e, spec, ref)) from None
    except (ModelError, FormulaError) as e:
        raise ModelUnavailable(f"dataset «{name}»: {getattr(e, 'message', None) or e}{_model_of(ref)}") from None
    except SourceNotFoundError as e:
        raise ReportError(f"dataset «{name}»: {ENGINE_GENERIC if restricted else e}", "not_found") from None
    except (EngineError, IngestError) as e:
        raise ReportError(f"dataset «{name}»: {ENGINE_GENERIC if restricted else e}") from None


def live_of(data: dict[str, Any]) -> dict[str, dict[str, dict]]:
    """What the model says now of the columns of each dataset read that asks one (`DataSet.model_classes`)."""
    return {name: ds.model_classes for name, ds in data.items() if getattr(ds, "model_classes", None)}


def over_cap(name: str, max_rows: int, model: bool = False) -> OverCap:
    if model:
        e = OverCap(f"the dataset «{name}» has more than {max_rows:,} rows, the most one that asks a model may have: "
                    "ask at a coarser grain or filter more")
        e.model, e.cap = True, max_rows
        return e
    return OverCap(f"the dataset «{name}» has more than {max_rows:,} rows, the most a report reads: "
                   "aggregate it — in its query or in a flow — or filter it")


def dataset_from(name: str, columns: dict[str, str], rows: Any, tz: ZoneInfo) -> DataSet:
    """A dataset of what `_read_one` gave, its values made plain."""
    if not isinstance(rows, list):  # a DataFrame: in columns, its values made plain column by column
        table = frames.from_frame(rows, tz)
        if table is not None:
            return DataSet(name, columns, table=table)
        rows = rows.to_dicts()
    return DataSet(name, columns, [{k: _plain(v, tz) for k, v in r.items()} for r in rows])


def read(report: rd.Report, resolved: dict[str, dict], max_rows: int, reader: Any = None) -> dict[str, DataSet]:
    """Every dataset the report uses, read; `reader`: where their rows come from, `read_dataset` otherwise."""
    tz = ZoneInfo(report.timezone or "UTC")
    return {name: (reader or read_dataset)(name, resolved.get(name), max_rows, tz) for name in used_datasets(report)}


def add_calculated(report: rd.Report, data: dict[str, DataSet], ctx: ex.Context, evaluate: ex.Evaluator) -> None:
    """The report's own fields, row by row, in their order (each may use the ones before);
    an aggregate in one works on the whole dataset."""
    for d in report.datasets:
        ds = data.get(d.name)
        if ds is None or not d.calculated:
            continue
        c_ctx = ctx.at(scopes=[ds.rows], dataset=d.name)
        for c in d.calculated:
            node = rd.parse(c.expr)
            for i, row in enumerate(ds.rows):
                c_ctx.row = row
                c_ctx.rownumber = i + 1
                try:
                    row[c.name] = evaluate(node, c_ctx)
                except ex.EvalError as e:
                    raise ReportError(f"dataset «{d.name}», calculated field «{c.name}», row {i + 1}: {e}") from None
            ds.columns[c.name] = ""


# ── parameters ───────────────────────────────────────────────────────────────
_TRUE, _FALSE = {"true", "1", "yes", "y", "on", "t"}, {"false", "0", "no", "n", "off", "f"}


def _one(p: rd.Parameter, value: Any, pctx: ph.Context) -> Any:
    if value is None or value == "":
        return None
    if p.type == "text":
        return value if isinstance(value, str) else str(value)
    if p.type == "number":
        if isinstance(value, bool):
            raise ValueError("a number is wanted")
        if isinstance(value, (int, float)):
            return value
        text = str(value).strip().replace(" ", "")
        try:
            return int(text)  # as it is: through a float an id of 19 digits becomes another
        except ValueError:
            pass
        try:
            n = float(text)
        except ValueError:
            raise ValueError(f"«{value}» is not a number") from None
        if not math.isfinite(n):
            raise ValueError(f"«{value}» is not a number")
        return n
    if p.type == "boolean":
        if isinstance(value, bool):
            return value
        text = str(value).strip().lower()
        if text in _TRUE:
            return True
        if text in _FALSE:
            return False
        raise ValueError(f"«{value}» is not true or false")
    # date: a date, a datetime's date, an ISO text, or a placeholder of Tabularia's language
    if isinstance(value, datetime):
        return value.date()
    if isinstance(value, date):
        return value
    text = str(value).strip()
    if "{" in text or text in ph.BUILTINS:
        template = text if "{" in text else "{" + text + "}"
        try:
            parts = ph.parse(template)
            if len(parts) == 1 and isinstance(parts[0], ph.Placeholder):
                v = ph.evaluate(parts[0], pctx)
                return v.date() if isinstance(v, datetime) else v
            text = ph.render(template, pctx)
        except ph.PlaceholderError as e:
            raise ValueError(str(e)) from None
    try:
        return date.fromisoformat(text[:10])
    except ValueError:
        raise ValueError(f"«{value}» is not a date (yyyy-mm-dd)") from None


def parameters(report: rd.Report, given: dict[str, Any], pctx: ph.Context, strict: bool = True) -> dict[str, Any]:
    """The parameters' values, converted to their types: the value given (text from a
    query string or a form, or JSON already typed), else the default; ReportError naming
    the parameter when one does not fit or a required one is missing. The choices that
    come from a dataset are the gateway's to check, before any SQL runs. Not `strict`
    (a form still being filled in): a value that does not fit, or is missing, is NULL."""
    out: dict[str, Any] = {}
    for p in report.parameters:
        raw = given.get(p.name, p.default) if given else p.default
        try:
            if p.multi:
                values = raw if isinstance(raw, list) else ([] if raw in (None, "") else [raw])
                value: Any = [v for v in (_one(p, x, pctx) for x in values) if v is not None]
                missing = not value
            else:
                if isinstance(raw, list):
                    raise ValueError("one value is wanted, not a list")
                value = _one(p, raw, pctx)
                missing = value is None
            if p.choices and p.choices.values is not None and not missing:
                allowed = [_one(p, c, pctx) for c in p.choices.values]
                for v in (value if isinstance(value, list) else [value]):
                    if v not in allowed:
                        raise ValueError(f"«{v}» is not one of its choices")
        except ValueError as e:
            if strict:
                raise ReportError(f"parameter «{p.name}»: {e}") from None
            value, missing = None, True
        if missing and p.required and strict:
            raise ReportError(f"parameter «{p.name}» is required")
        out[p.name] = value if not missing else ([] if p.multi else None)
    return out
