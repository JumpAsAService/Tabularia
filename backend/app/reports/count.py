"""How many rows a report's dataset gives, counted up to the cap and no further: the
designer says it next to the dataset («Refresh fields»), so that a `SELECT *` without a
GROUP BY shows before the first preview reads it (docs/specs/reports.md, «Datasets»).

The dataset as the gateway resolved it, the same three shapes a render reads
(app/reports/data.py): a chain on the catalog, counted by its engine; a query on a
connection, counted by the database; rows given as they are. No row is read into memory,
but on BigQuery for a dataset that asks a semantic model (`_count_semantic`).
"""
from __future__ import annotations

from typing import Any

from app.reports.errors import ReportError


def max_rows(of: str | None = None) -> int:
    """REPORTS__MAX_ROWS: the most rows a render reads from one dataset; `of` "dashboard": DASHBOARDS__MAX_ROWS, which a
    dashboard reads under, by default the same."""
    from app.core.config import get_settings

    settings = get_settings()
    if of == "dashboard":
        return settings.dashboards.max_rows or settings.reports.max_rows
    return settings.reports.max_rows


PREVIEW_ROWS = 20


def _jsonable(v: Any) -> Any:
    """A value of an answer as a preview shows it: dates in ISO, decimals as floats, nothing JSON cannot hold."""
    import math
    from datetime import date, datetime, time
    from decimal import Decimal

    if v is None or isinstance(v, (bool, int, str)):
        return v
    if isinstance(v, float):
        return v if math.isfinite(v) else None
    if isinstance(v, Decimal):
        return float(v) if v.is_finite() else None
    if isinstance(v, (datetime, date, time)):
        return v.isoformat()
    return str(v)


def _count_semantic(spec: dict, cap: int) -> dict:
    """A dataset that asks a semantic model (docs/specs/semantic-model-consumers.md, «The designers»): the question is asked and
    its rows counted up to the cap a dataset reads under, the least of this one and the model's own
    (`SEMANTIC__DATASET_MAX_ROWS`). `preview` holds the first rows. The count is the engine's (it stops at the cap and sends no
    row); on BigQuery the one query reads up to `cap` rows, as the render would, rather than scanning twice. What the model says of itself in words (a name that is gone, the
    time it took) is the ReportError; for a reader who does not read every table, in general words."""
    from app.core.config import get_settings
    from app.reports import data as rdata
    from app.semantic import service

    cap = rdata.semantic_cap(cap)
    if not isinstance(spec["semantic"], dict):
        raise ReportError("dataset: the question to the model was not sent")
    got = rdata.guarded_semantic("dataset", spec["semantic"], bool(spec.get("restricted")), spec.get("model_ref"),
                                 lambda: service.count_frame(spec["semantic"], cap, get_settings().semantic.dataset_seconds, PREVIEW_ROWS))
    head = [{k: _jsonable(v) for k, v in row.items()} for row in got.head.head(PREVIEW_ROWS).to_dicts()]
    out: dict = {"rows": got.rows, "over": got.over, "max_rows": cap, "preview": head}
    if got.no_rows_visible:
        out["notice"] = rdata.NO_ROWS_VISIBLE
    return out


def count(spec: Any, cap: int) -> dict:
    """{"rows", "over", "max_rows"}: `rows` at most `cap`, `over` when the dataset has
    more (a render would stop on it). A dataset from a model also says `preview`."""
    from app.engine.exceptions import EngineError, SourceNotFoundError
    from app.ingest.converters import IngestError

    if not isinstance(spec, dict):
        raise ReportError("the dataset was not sent: it cannot be counted", "bad_request")
    if "semantic" in spec:
        return _count_semantic(spec, cap)
    try:
        if "rows" in spec:
            n = len(spec.get("rows") or [])
        elif "connection" in spec:
            from app.ingest.db_source import DbConnectionSpec, count_rows

            n = count_rows(DbConnectionSpec(**spec["connection"]), spec.get("sql") or "", cap)
        elif "input_key" in spec:
            from app.engine import DEFAULT_ENGINE, DataSource, get_engine

            engine = get_engine((spec.get("engine") or DEFAULT_ENGINE).lower())
            n = engine.count_rows(DataSource(bucket=spec["bucket"], key=spec["input_key"]),
                                  spec.get("operations") or [], cap)
        else:
            raise ReportError("the gateway sent nothing the engine knows how to count", "bad_request")
    except SourceNotFoundError as e:
        raise ReportError(str(e), "not_found") from None
    except (EngineError, IngestError) as e:
        raise ReportError(str(e)) from None
    return {"rows": min(n, cap), "over": n > cap, "max_rows": cap}
