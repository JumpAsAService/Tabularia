"""The automatic aggregates of a materialized model (docs/specs/semantic-model-paths.md, «Automatic aggregates»): which
tables, summed at which grain, would save the most rows over the questions the model is really asked.

The gateway says what was asked, by the names alone (`shapes`), and which files may be written (`slots`). Once the wide
table and the author's aggregates are written, the candidates are the smallest grains that cover each shape and the unions
of the most asked, their rows are counted approximately in one read of the wide table, and they are taken one at a time,
each one the table that saves the most given those already there. They are written like the author's, and a question finds
them by their grain (aggregates.covering).

They are an extra: whatever goes wrong here, the run has its wide table and the author's aggregates.
"""
from __future__ import annotations

import logging
import time
from dataclasses import dataclass, replace
from itertools import combinations
from typing import Any

from app.engine.base import DataSource
from app.engine.query_tag import was_interrupted
from app.semantic import aggregates as semagg
from app.semantic import compile as semcompile
from app.semantic import formulas
from app.semantic import layout as semlayout
from app.semantic import model as semmodel
from app.semantic.compile import RuleValues
from app.semantic.model import DATE_LEVELS, MAX_GRAIN, Aggregate, Model, ModelError

logger = logging.getLogger(__name__)

MAX_TABLES = 8
MAX_SHAPES = 100
MAX_CANDIDATES = 40  # each one is a count over the whole wide table, all of them in one read
UNIONS_OF = 6  # the most asked shapes whose unions are candidates too
MIN_WIDE_ROWS = 100_000  # a table this small answers at once: nothing is worth writing
MAX_SHARE = 0.1  # of the wide table's rows, in one automatic aggregate
MAX_TOTAL_SHARE = 0.5  # in all of them together
MIN_SAVING = 0.01  # of the rows the questions read
MAX_DEFAULTS = 20
DEFAULT_WEIGHT = 0.1  # of a shape nobody asked: a question that was asked weighs 1 each time


@dataclass(frozen=True)
class Shape:
    question: semcompile.Question
    weight: float


Grain = tuple[str, ...]


# ── what is asked ────────────────────────────────────────────────────────────
def _filter(name: str) -> dict:
    """A filter on `name` when nobody says which: one value. `YTD` and `PREVIOUSYEAR` want to know that the question stays in
    one year, and a question that leaves it is told apart when it is really asked (aggregates.covers)."""
    level = name.rpartition(".")[2]
    return {"attribute": name, "op": "=", "value": 2025 if level == "year" else 1 if level in ("quarter", "month", "week") else "2025-01-15"}


def _question(measures: list[str], attributes: list[str], columns: list[str] | None = None,
              filtered: list[str] | None = None) -> semcompile.Question:
    """A question as it is computed: its columns are attributes too, the grain a pivot is made from."""
    asked = semcompile.Question(measures, attributes, [_filter(f) for f in filtered or []], [], 1, columns or [])
    return asked.long_form(1) if columns else asked


def _known(model: Model, name: str) -> bool:
    try:
        model.level(name)
        return True
    except ModelError:
        return False


def shapes_asked(model: Model, raw: Any) -> list[Shape]:
    """The shapes the gateway counted (`[{measures, attributes, columns, filters, count}]`, `filters` being names), the most
    asked first. One that names what the model no longer has is left out: it is not asked any more."""
    out = []
    for s in raw if isinstance(raw, list) else []:
        if not isinstance(s, dict):
            continue
        lists = [s.get(k) or [] for k in ("measures", "attributes", "columns", "filters")]
        if not all(isinstance(names, list) and all(isinstance(n, str) for n in names) for names in lists):
            continue
        measures, attributes, columns, filtered = lists
        count = s.get("count")
        if isinstance(count, bool) or not isinstance(count, (int, float)) or count <= 0:
            continue
        if any(model.measure(m) is None for m in measures) or not all(_known(model, n) for n in [*attributes, *columns, *filtered]):
            continue
        out.append(Shape(_question(measures, attributes, columns, filtered), float(count)))
    out.sort(key=lambda s: -s.weight)
    return out[:MAX_SHAPES]


def default_shapes(model: Model, kinds: dict[str, str], rules: list[RuleValues]) -> list[Shape]:
    """What a model is likely to be asked before anybody has: its measures by year and month of the main date, alone and
    with each level of its hierarchies and each of its texts."""
    hidden = {a.name for a in model.attributes if a.hidden}
    date = semlayout._main_date(model, kinds)
    period = [f"{date}.{lv}" for lv in ("year", "month") if f"{date}.{lv}" in kinds] if date else []
    others: list[str] = []
    for name in [*(lv for _, levels in model.hierarchies for lv in levels), *(a.name for a in model.attributes if kinds.get(a.name) == "text")]:
        if name in kinds and name not in hidden and name not in others and name != date and not name.startswith(f"{date}."):
            others.append(name)
    out = []
    for by in [period, *([*period, o] for o in others)]:
        if not by or len(out) == MAX_DEFAULTS:
            continue
        grain = _grain(model, [*by, *(r.attribute for r in model.row_rules)])
        # the measures such a table can give: a distinct count needs a grain of its own, and waits for its question
        measures = [m.name for m in model.measures if not m.hidden and _covers(model, grain, _question([m.name], by), rules)]
        if measures:
            out.append(Shape(_question(measures, by), DEFAULT_WEIGHT))
    return out


# ── the candidates ───────────────────────────────────────────────────────────
def _grain(model: Model, names: list[str]) -> Grain:
    """The names once each, without the levels of a date that is there whole, in the model's order: one grain is one
    candidate however it was asked."""
    at = {a.name: i for i, a in enumerate(model.attributes)}
    wanted = set(names)

    def place(name: str) -> tuple[int, int]:
        a, level = model.level(name)
        return at[a.name], DATE_LEVELS.index(level) + 1 if level else 0

    kept = [n for n in wanted if (lv := model.level(n))[1] is None or lv[0].name not in wanted]
    return tuple(sorted(kept, key=place))


def _covers(model: Model, grain: Grain, question: semcompile.Question, rules: list[RuleValues]) -> bool:
    return bool(grain) and semagg.covers(model, Aggregate("", grain), question, rules)


def _grains_for(model: Model, question: semcompile.Question) -> list[Grain]:
    """The grains made for one question: with all it needs, and exactly its groups (the only one a distinct count can use)."""
    asked = question.attributes
    needed = [*asked, *(f["attribute"] for f in question.filters), *model.sort_keys(question.attributes).values(),
              *(r.attribute for r in model.row_rules)]
    for name in question.measures:
        try:
            needed += [attr for a in semagg.measure_aggregates(model, name) for attr, _ in a.semi or ()]
            needed += [f"{d}.year" for d in semagg._ytd_dates(model, question, name)]
        except (ModelError, formulas.FormulaError):
            return []
    return list(dict.fromkeys([_grain(model, needed), _grain(model, asked)]))


def candidates(model: Model, shapes: list[Shape], columns: set[str], rules: list[RuleValues]) -> dict[Grain, frozenset[int]]:
    """The grains worth counting, with the shapes (by their place) each one covers: those made for a shape, the most asked
    first, then the unions of the most asked."""
    found: list[Grain] = []

    def add(grain: Grain) -> None:
        if grain and len(grain) <= MAX_GRAIN and grain not in found and all(c in columns for c in grain):
            found.append(grain)

    made = []
    for s in shapes:
        try:
            made.append(_grains_for(model, s.question))
        except ModelError:
            made.append([])
    # room is left for the unions: they are what lets a few tables serve many questions
    unions = [_grain(model, [*a[0], *b[0]]) for a, b in combinations([m for m in made if m][:UNIONS_OF], 2)]
    for grains in made:
        for g in grains:
            if len(found) < MAX_CANDIDATES - len(set(unions)):
                add(g)
    for g in unions:
        add(g)
    out = {}
    for g in found:
        covered = frozenset(i for i, s in enumerate(shapes) if _covers(model, g, s.question, rules))
        if covered:
            out[g] = covered
    return out


# ── the choice ───────────────────────────────────────────────────────────────
def choose(shapes: list[Shape], covered: dict[Grain, frozenset[int]], rows: dict[Grain, int], wide_rows: int,
           given: list[tuple[frozenset[int], int]], at_most: int = MAX_TABLES) -> list[Grain]:
    """The grains to write, the one that saves the most first. `given`: the tables already there (the author's), as the
    shapes each one covers and its rows. A question costs the rows of the smallest table that covers it."""
    cost = [float(min([wide_rows, *(n for cov, n in given if i in cov)])) for i in range(len(shapes))]
    enough = MIN_SAVING * sum(c * s.weight for c, s in zip(cost, shapes))
    room = wide_rows * MAX_TOTAL_SHARE
    left = {g: n for g, n in rows.items() if g in covered and n <= wide_rows * MAX_SHARE}
    chosen: list[Grain] = []
    while left and len(chosen) < at_most:
        saved = {g: sum((cost[i] - n) * shapes[i].weight for i in covered[g] if cost[i] > n) for g, n in left.items() if n <= room}
        if not saved:
            break
        best = max(saved, key=lambda g: (saved[g], -left[g], g))
        if saved[best] <= 0 or saved[best] < enough:
            break
        n = left.pop(best)
        room -= n
        chosen.append(best)
        for i in covered[best]:
            cost[i] = min(cost[i], n)
    return chosen


# ── the writing ──────────────────────────────────────────────────────────────
def write(engine_impl: Any, engine: str | None, spec: dict, wide: DataSource, wide_rows: int, authors: list[dict],
          copy: dict | None, until: float, limit: float) -> list[dict]:
    """Chooses and writes the automatic aggregates of the run that has just written `wide`: `[{name, key, grain, rows, parts,
    order_by}]`. `spec` is `{model, tables, shapes, slots}`, `authors` the aggregates the run wrote (`[{name, rows}]`), `copy`
    the server's copy of the wide table when there is one, `until` the moment (time.monotonic) after which nothing more
    is started, `limit` the one the task is told to stop at. It raises only when the run is stopped by somebody: when it is
    the time that is over, what is written is kept and the run ends well with it."""

    def stopped(e: Exception) -> bool:
        return was_interrupted(e) and time.monotonic() < limit

    out: list[dict] = []
    try:
        slots = [k for k in spec.get("slots") or [] if isinstance(k, str) and k][:MAX_TABLES]
        if not slots or wide_rows < MIN_WIDE_ROWS or time.monotonic() > until:
            return out
        model = semmodel.parse(spec["model"])
        from app.semantic.service import resolve_schemas, sources_of

        tables = spec["tables"]
        schemas, sources = resolve_schemas(tables, engine_impl), sources_of(tables)
        flat = semcompile.compile_flatten(model, schemas, sources, engine=engine)
        kinds = {c.name: c.kind for c in flat.columns}
        rules = [RuleValues() for _ in model.row_rules]  # nobody has «*»: a table without a rule's attribute is of use to few
        shapes = [*shapes_asked(model, spec.get("shapes")), *default_shapes(model, kinds, rules)]
        covered = candidates(model, shapes, set(kinds), rules)
        if not covered:
            return out
        grains = list(covered)
        counts = engine_impl.distinct_counts(wide, [list(g) for g in grains], **({"copy": copy} if copy else {}))
        given = []
        for a in authors:
            ag = model.aggregate(a.get("name") or "")
            if ag is not None and isinstance(a.get("rows"), int):
                given.append((frozenset(i for i, s in enumerate(shapes) if _covers(model, ag.grain, s.question, rules)), a["rows"]))
        chosen = choose(shapes, covered, dict(zip(grains, counts)), wide_rows, given, len(slots))
        logger.info("automatic aggregates: %d shapes, %d candidates, %d chosen", len(shapes), len(grains), len(chosen))
    except Exception as e:  # noqa: BLE001 — an extra: the run has what it was asked for
        if stopped(e):
            raise
        logger.warning("the automatic aggregates were not chosen: %s", e)
        return out

    from_copy: dict[str, Any] = {"copy": copy, "use_cache": False} if copy else {}
    for grain, key in zip(chosen, slots):
        if time.monotonic() > until:
            logger.info("automatic aggregates: out of time after %d of %d", len(out), len(chosen))
            break
        name = " · ".join(grain)
        try:
            one = replace(model, aggregates=[Aggregate(name, grain)])
            plan = semcompile.compile_aggregate(one, schemas, sources, name, {"bucket": wide.bucket, "key": wide.key}, engine=engine).to_json()
            result = engine_impl.run(source=wide, operations=plan["operations"], destination=DataSource(bucket=wide.bucket, key=key), **from_copy)
            out.append({"name": name, "key": key, "grain": list(grain), "rows": result.rows_written, "parts": plan["parts"],
                        "order_by": plan["layout"]["order_by"]})
        except Exception as e:  # noqa: BLE001
            if stopped(e):
                raise
            logger.warning("the automatic aggregate %s was not written: %s", name, e)
            _forget(wide.bucket, key)
    return out


def _forget(bucket: str, key: str) -> None:
    from app.utils import get_storage_service

    try:
        get_storage_service().delete_object(bucket, key)
    except Exception:  # noqa: BLE001 — not there, or a storage that is down
        pass
