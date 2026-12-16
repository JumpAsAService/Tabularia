"""The semantic models' work on the preview worker (docs/specs/semantic-models.md): the check, the
compilation and the questions. Tagged as preview_task's answer: what is expected to go wrong (a model
that cannot be compiled, a table that is not there) is an answer with its reason, and the route maps
`error` to the HTTP status."""
from __future__ import annotations

import logging
from typing import Any

from app.tasks.celery_app import celery_app

logger = logging.getLogger(__name__)

ACTIONS = ("check", "compile", "query", "describe", "readers", "covers")


def _within(action: str, payload: dict[str, Any], work: Any) -> Any:
    """`work()`, and for a query that asks it (`deadline_seconds`: the gateway's check of what a click chose) with that long to
    answer: past it the work is interrupted and the engine stops its query on the server, as a dataset's read is stopped."""
    seconds = payload.get("deadline_seconds") if action == "query" else None
    if not isinstance(seconds, (int, float)) or isinstance(seconds, bool) or seconds <= 0:
        return work()
    from app.semantic import service
    from app.semantic.deadline import Overrun, deadline

    try:
        with deadline(float(seconds)):
            return work()
    except Overrun:
        raise service.ModelTimeout(service.TOO_LONG) from None


def run(action: str, payload: dict[str, Any], engines=None) -> dict:
    """The tagged answer of an action; `engines` is the engine factory (the tests give their own)."""
    from app.engine.exceptions import EngineError, OperationError, SourceNotFoundError, UnknownOperationError
    from app.semantic import service
    from app.semantic.formulas import FormulaError
    from app.semantic.model import ModelError

    work = {"check": service.check_payload, "compile": service.compile_payload, "query": service.query_payload,
            "describe": service.describe_payload, "readers": service.readers_payload,
            "covers": service.covers_payload}
    if action not in work:
        return {"ok": False, "error": "bad_request", "detail": f"unknown action: {action}"}
    try:
        return {"ok": True, "result": _within(action, payload, lambda: work[action](payload, engines or service.default_engines))}
    except (ModelError, FormulaError) as e:  # a formula that does not read is the model's, not a 500
        return {"ok": False, "error": "unprocessable", "detail": getattr(e, "message", None) or str(e)}
    except SourceNotFoundError as e:
        return {"ok": False, "error": "not_found", "detail": str(e)}
    except (UnknownOperationError, OperationError) as e:
        return {"ok": False, "error": "unprocessable", "detail": str(e)}
    except EngineError as e:
        return {"ok": False, "error": "bad_request", "detail": str(e)}


@celery_app.task(name="app.tasks.semantic_jobs.semantic_task")
def semantic_task(action: str, payload: dict[str, Any]) -> dict:
    """check / compile / query of a model, on the preview queue. Its queries carry the task's id, so
    that one knocked down (superseded, timed out) is stopped on the server too."""
    from celery import current_task

    from app.engine.query_tag import query_tag, was_interrupted

    task_id = getattr(getattr(current_task, "request", None), "id", None)
    try:
        with query_tag(f"tab-prev:{task_id}" if task_id else None):
            return run(action, payload)
    except Exception as e:
        if was_interrupted(e):
            return {"ok": False, "error": "superseded", "detail": "Superseded by a more recent request"}
        raise


@celery_app.task(name="app.tasks.semantic_jobs.warm_cache_task")
def warm_cache_task(bucket: str, keys: list[str]) -> dict:
    """Reads ahead, into the preview worker's local parquet cache, the files a semantic model's run has just
    written, so that the first question after the run does not pay their download. Without the cache
    (ENGINE__PARQUET_CACHE_DIR / _MAX_BYTES) it does nothing; it never fails: errors are only logged. With several
    preview replicas one of them (the one that takes the task) is warmed."""
    try:
        from app.engine import parquet_cache
        from app.utils import get_storage_service

        return parquet_cache.warm(get_storage_service(), bucket, list(keys))
    except Exception as e:  # noqa: BLE001
        logger.warning("cache warm-up of %s failed: %s", bucket, e)
        return {"kept": 0, "present": 0, "skipped": len(keys)}
