"""Which table answers a question over a materialized model (docs/specs/semantic-model-paths.md).

The wide table and every aggregate that covers the question give the same answer; they differ in what they cost. On an
engine that keeps copies on its server (an external ClickHouse) the cost is weighed: the rows the server would read, by its
own estimate, after the sort order and the indexes have been used. A filter on the wide table's first sort columns
reads fewer rows of it than the whole of a smaller aggregate. Every other engine reads files, and the smallest covering
aggregate is the rule, as it was.
"""
from __future__ import annotations

import hashlib
import json
import logging
import time
from dataclasses import dataclass
from typing import Any, Callable

from app.engine.base import DataSource
from app.semantic import aggregates as semagg

logger = logging.getLogger(__name__)

# An aggregate on the server with no more rows than this is taken as it is: whatever is saved by another table is less
# than the round trips spent to find it
SMALL_ROWS = 1_000_000
# A file against a copy, as measured: a row of a parquet costs about five times a row of a MergeTree table, and the
# storage's round trips about what 200,000 rows do
FILE_FACTOR = 5
FILE_FIXED = 200_000


@dataclass
class Path:
    """One table the question could be read from."""

    agg: semagg.AggInput | None  # None: the wide table
    rows: int | None
    source: DataSource
    hints: dict  # what the engine is told to find its copy: {sort_keys, indexes}
    on_server: bool = False
    weight: float | None = None  # None: not weighed, the choice did not need it

    def to_json(self, chosen: bool) -> dict:
        return {"aggregate": self.agg.name if self.agg else None, "rows": self.rows, "on_server": self.on_server,
                "weight": int(self.weight) if self.weight not in (None, float("inf")) else None, "chosen": chosen}


_ESTIMATES: dict[str, tuple[float, int | None]] = {}
_ESTIMATES_SECONDS = 600.0
_FAILED_SECONDS = 60.0  # a server too busy to say is not asked again at every question


def _remember(key: str, rows: int | None, seconds: float) -> None:
    if len(_ESTIMATES) >= 4096:
        _ESTIMATES.clear()
    _ESTIMATES[key] = (time.monotonic() + seconds, rows)


def _estimate(engine_impl: Any, path: Path, chain: Callable[[Path], dict]) -> int | None:
    """The rows the server says the question would read of the path's copy. Remembered by the text of the chain for some
    minutes: a copy never changes once made. None when it cannot say."""
    from app.engine.query_tag import was_interrupted

    key = ""
    try:
        plan = chain(path)
        text = json.dumps([getattr(engine_impl, "engine_name", ""), plan["bucket"], plan["input_key"], plan["operations"]],
                          sort_keys=True, default=str)
        key = hashlib.sha256(text.encode()).hexdigest()
        hit = _ESTIMATES.get(key)
        if hit is not None and hit[0] > time.monotonic():
            return hit[1]
        rows = engine_impl.estimate_rows(path.source, plan["operations"], **path.hints)
        if rows is None:
            return None
        _remember(key, rows, _ESTIMATES_SECONDS)
        return rows
    except Exception as e:  # noqa: BLE001 — only a choice between tables that give the same answer
        if was_interrupted(e):
            raise
        logger.info("semantic path: no estimate for %s: %s", path.source.key, e)
        if key:
            _remember(key, None, _FAILED_SECONDS)
        return None


def aggregate_answers(engine_impl: Any, agg: Path, wide: Path, selective: bool, chain: Callable[[Path], dict]) -> bool:
    """Whether `agg`, the smallest aggregate that covers the question, answers it, or the wide table does. `selective`: the
    question filters rows, so a table may be read in part. `chain` compiles the question over a path. The larger aggregates
    are not weighed: they are sorted alike, and what a filter spares of one it spares of the smallest."""
    has_copy = getattr(engine_impl, "has_copy", None)
    if has_copy is None:
        return True
    for p in (agg, wide):
        p.on_server = bool(has_copy(p.source, **p.hints))
    if not agg.on_server and not wide.on_server:
        return True
    if agg.on_server and (not selective or (agg.rows is not None and agg.rows <= SMALL_ROWS)):
        return True
    for p in (agg, wide):
        rows = float("inf") if p.rows is None else float(p.rows)
        p.weight = rows if p.on_server else rows * FILE_FACTOR + FILE_FIXED
    if not selective:
        return agg.weight <= wide.weight
    # an estimate is never more than the whole: the second is asked for only when the first leaves a doubt
    for p, other in ((wide, agg), (agg, wide)):
        if p.on_server and (estimated := _estimate(engine_impl, p, chain)) is not None:
            p.weight = float(estimated)
        if p is wide and p.weight >= other.weight:
            break
    return agg.weight <= wide.weight
