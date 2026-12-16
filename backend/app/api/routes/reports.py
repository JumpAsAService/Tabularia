"""Reports (INTERNAL endpoints, reached by the gateway only; docs/specs/reports.md).

- POST /reports/render: starts the render of a report whose datasets the gateway has
  resolved with the reader's rights; the file is followed and taken, once, as the Viewer's
  exports (GET /tasks/exports/{id}, …/file), by its owner.
- POST /reports/dashboard-render: the same for a dashboard, as a PDF or an image
  (app/reports/dashboard_layout.py), with what this reader may read and the clicks of the moment.
- POST /reports/stat: the report of the hypothesis test a flow's chain ends with (docs/specs/
  statistics.md, «The report»): no definition comes with it, the layout is the engine's own for
  that test; followed and taken as a report's render.
- POST /reports/model: the report of a model step's run (docs/specs/statistical-models.md,
  «Report»): the results its run kept, drawn with the engine's layout for that model; no
  query reaches the data, no Job starts. Followed and taken as a report's render.
- POST /reports/model/rows: some sections of a model step's results (the sampler's facts and each node's
  extremes, nothing else), read back from the copy the run kept; the gateway asks it for the Bayesian
  editor's assistant, under the report's rights.
- POST /reports/check: the mistakes of a definition, each with its item, its property and
  the position inside the expression — what the editor shows when a report is saved.
- POST /reports/choices: the choices of a parameter taken from a dataset, for the form; on
  the preview worker, waited for as a preview (a saved dashboard's: `cache`, as for its tiles).
- POST /reports/count: how many rows a dataset gives, up to REPORTS__MAX_ROWS (the
  designer's hint next to the dataset); on the preview worker, waited for `seconds` at most.
- POST /reports/tiles: a dashboard's numbers, tile by tile (app/reports/tiles.py); on the
  preview worker, waited for as a preview. With `cache`, a saved dashboard's: shared by whoever
  reads the same thing, and worked out once (app/reports/tile_cache.py).
- POST /reports/tiles/refresh: a saved dashboard's refresh by hand, at most one every 10 seconds
  for everyone: the token that makes its numbers be read again, or none.
"""
import uuid
from typing import Any, Callable, Literal, Optional

from celery.exceptions import WorkerLostError
from fastapi import APIRouter, HTTPException
from pydantic import BaseModel, Field
from starlette.concurrency import run_in_threadpool

from app.api import exports
from app.api.models import TaskResponse, TransformOperation
from app.reports import definition as rd
from app.reports import errors, formats, tile_cache
from app.reports import tiles as rtiles
from app.reports.render import filename as file_name
from app.tasks.celery_app import celery_app

router = APIRouter(prefix="/reports", tags=["reports"])


class ReportRender(BaseModel):
    definition: dict
    # dataset name → what to read: a catalog chain {bucket, input_key, operations, engine},
    # a query {connection, sql}, or rows given as they are {rows, columns}
    datasets: dict[str, dict] = Field(default_factory=dict)
    params: dict[str, Any] = Field(default_factory=dict)
    format: Literal["pdf", "xlsx", "html", "svg"] = "pdf"
    filename: Optional[str] = Field(default=None, max_length=255)
    owner: str = Field(..., min_length=1, description="Who asked for the render, as the gateway names them")
    # code waits for a place past the person's cap, for up to this many seconds; the
    # interface does not (0: refused at once). core/export_slots.py
    wait_seconds: float = Field(default=0, ge=0, le=3600)
    locale: Optional[Literal[formats.LOCALES]] = None  # type: ignore[valid-type]
    state: Optional[dict] = None  # the screen's sort and open/closed groups
    title: Optional[str] = Field(default=None, max_length=300)  # REPORT(), the PDF's title
    # what the gateway wrote for its AI comments, by item: {text, model, numbers_at} or {message}
    comments: Optional[dict[str, dict]] = None
    reading: Optional[str] = Field(default=None, max_length=64)  # the rows those were written on (tile_cache.reader_of)


class ReportStarted(TaskResponse):
    filename: str  # with the extension of what the file holds (.mhtml, .json for svg)


class StatReport(BaseModel):
    """The report of a statistics step: the chain a preview of the step would send, as it is.
    Rights were checked before this, with the person's: the chain is theirs to read."""
    bucket: str = Field(..., min_length=1)
    input_key: str = Field(..., min_length=1)
    operations: list[TransformOperation] = Field(..., min_length=1)  # ending with the stat_* step
    engine: Optional[str] = Field(default=None, max_length=64)
    format: Literal["svg", "pdf", "xlsx"] = "svg"
    locale: Optional[Literal[formats.LOCALES]] = None  # type: ignore[valid-type]
    filename: Optional[str] = Field(default=None, max_length=255)  # none: the test and its columns
    step: Optional[str] = Field(default=None, max_length=200)  # the step's name, for the page's header
    owner: str = Field(..., min_length=1, description="Who asked for the report, as the gateway names them")
    wait_seconds: float = Field(default=0, ge=0, le=3600)  # as a render's


class ModelReport(BaseModel):
    """The report of a model step's run: where its results are, the model and the parameters
    it ran with. Rights were checked before this, with the person's: the run is one of a node
    of a flow they may open (the gateway's /tasks/model-report)."""
    bucket: str = Field(..., min_length=1)
    results_key: str = Field(..., min_length=1)  # runs.model_results_key
    model: str = Field(..., min_length=1, max_length=64)
    params: dict[str, Any] = Field(default_factory=dict)
    format: Literal["svg", "pdf", "xlsx"] = "svg"
    locale: Optional[Literal[formats.LOCALES]] = None  # type: ignore[valid-type]
    filename: Optional[str] = Field(default=None, max_length=255)  # none: the model and its columns
    step: Optional[str] = Field(default=None, max_length=200)  # the node's name, for the page's header
    # the development samples of the chain the run read (stats.layouts.samples_of): the page says so
    sample: Optional[list[dict[str, Any]]] = Field(default=None, max_length=20)
    owner: str = Field(..., min_length=1, description="Who asked for the report, as the gateway names them")
    wait_seconds: float = Field(default=0, ge=0, le=3600)  # as a render's


class DashboardCache(BaseModel):
    """A saved dashboard's: what the gateway knows that the cache needs. Rights were checked
    before this, with the reader's: what is asked here is theirs to read."""
    refresh_seconds: int = Field(default=0, ge=0)
    fresh: Optional[str] = Field(default=None, max_length=64)  # the token of a refresh claimed


class ReportChoices(BaseModel):
    definition: dict
    dataset: str
    datasets: dict[str, dict] = Field(default_factory=dict)
    params: dict[str, Any] = Field(default_factory=dict)
    value: str = Field(..., min_length=1, max_length=4000)  # expressions, as a parameter's `choices`
    label: Optional[str] = Field(default=None, max_length=4000)
    limit: int = Field(default=500, ge=1, le=5000)
    locale: Optional[Literal[formats.LOCALES]] = None  # type: ignore[valid-type]
    cache: Optional[DashboardCache] = None
    of_dashboard: bool = False  # a dashboard's list, being edited (with `cache`, a saved one's): how a failure says it


class ReportCheck(BaseModel):
    definition: dict
    # the columns of the datasets as the gateway knows them, name → {column: type}; without
    # them the `fields` listed in the definition are used
    columns: Optional[dict[str, dict[str, str]]] = None


class ReportCount(BaseModel):
    # what to count, as one of a render's `datasets`
    dataset: dict
    slot: Optional[str] = Field(default=None, max_length=200)  # a newer count on the same slot knocks this one down
    seconds: float = Field(default=20, gt=0, le=300)  # past it the count is stopped (504): it is only a hint
    of: Optional[Literal["report", "dashboard"]] = None  # a dashboard counts under its own cap (DASHBOARDS__MAX_ROWS)


class DashboardTiles(BaseModel):
    definition: dict  # a dashboard's, written as a report's, without its images
    datasets: dict[str, dict] = Field(default_factory=dict)  # those the reader may read, as a render's
    # those not resolved: dataset name → what its tiles say, {"error", "code"}
    refused: dict[str, dict] = Field(default_factory=dict)
    params: dict[str, Any] = Field(default_factory=dict)
    tiles: Optional[list[str]] = Field(default=None, max_length=500)  # none: every one
    pages: dict[str, int] = Field(default_factory=dict)  # a table's page, by tile, from 0
    state: Optional[dict] = None  # the screen's sort and open/closed groups, as a render's
    clicks: list[dict] = Field(default_factory=list, max_length=500)  # {"tile", "on", "values"}: the expressions are the definition's
    locale: Optional[Literal[formats.LOCALES]] = None  # type: ignore[valid-type]
    title: Optional[str] = Field(default=None, max_length=300)  # REPORT()
    slot: Optional[str] = Field(default=None, max_length=200)  # a newer request on the same slot knocks this one down
    cache: Optional[DashboardCache] = None  # then no slot: others may be waiting for this computation
    reading: Optional[str] = Field(default=None, max_length=64)  # for an AI comment in a document: the rows its pages will read
    of_report: bool = False  # a report's definition: a report's cap on the rows


class DashboardRender(BaseModel):
    definition: dict  # a dashboard's, written as a report's, with its images
    tiles: list[dict] = Field(default_factory=list, max_length=500)  # {"id", "title", "grid"} of each
    datasets: dict[str, dict] = Field(default_factory=dict)  # those the reader may read, as a render's
    refused: dict[str, dict] = Field(default_factory=dict)  # those not resolved: what their tiles say
    params: dict[str, Any] = Field(default_factory=dict)
    clicks: list[dict] = Field(default_factory=list, max_length=500)  # as a dashboard's numbers
    state: Optional[dict] = None
    format: Literal["pdf", "png"] = "pdf"
    filename: Optional[str] = Field(default=None, max_length=255)
    owner: str = Field(..., min_length=1, description="Who asked for the render, as the gateway names them")
    # code waits for a place past the person's cap, for up to this many seconds; the
    # interface does not (0: refused at once). core/export_slots.py
    wait_seconds: float = Field(default=0, ge=0, le=3600)
    locale: Optional[Literal[formats.LOCALES]] = None  # type: ignore[valid-type]
    title: Optional[str] = Field(default=None, max_length=300)
    page: Optional[dict] = None  # the one chosen: A4 across otherwise
    cache: Optional[DashboardCache] = None  # a saved dashboard's: the rows are those its screen reads
    comments: Optional[dict[str, dict]] = None  # what the gateway wrote for its AI comments, by tile


class TilesRefresh(BaseModel):
    dashboard: int


@router.post("/check")
def check(request: ReportCheck) -> dict:
    return {"problems": [p.as_dict() for p in rd.check(request.definition, request.columns)]}


def _worker_said(payload: dict, otherwise: str) -> dict:
    """A task's tagged answer: its result, or its failure as the HTTP status."""
    from app.api.routes.tasks import _PREVIEW_ERROR_STATUS

    if not payload.get("ok"):
        status = {**_PREVIEW_ERROR_STATUS, "unavailable": 503}.get(payload.get("error"), 400)
        raise HTTPException(status_code=status, detail=payload.get("detail", otherwise))
    return payload["result"]


def _reads(asked: dict) -> list[str]:
    """The datasets a task reads, as `tiles.Reading` reads them, of those it was given: its items' (`tiles`:
    those only, without the refused), and what the clicks filtering them read. All those it was given when
    its definition cannot be read."""
    given = list(asked.get("datasets") or {})
    try:
        report = rd.load(asked["definition"])
        names = rtiles.Asked.of(report, asked.get("tiles"), asked.get("clicks") or [], asked.get("refused") or {}).to_read(report)
        return [n for n in names if n in given]
    except Exception:  # noqa: BLE001 — what says a failure must not fail
        return given


def _from_worker(send: Callable[[], dict], otherwise: str, what: str, reads: Callable[[], list[str]]) -> dict:
    """`send()`, a task on the preview worker, and its answer as `_worker_said` says it. Its process killed
    while it worked (errors.worker_killed) is said in words, as a 422: the rows `what` read were too many for
    the worker's memory, which aggregating them changes; it was a 500, «Internal Server Error». A worker gone
    whole (tasks.WORKER_LOST, how Kubernetes kills one at its memory limit) stays a 503, saying what is likely."""
    from app.api.routes.tasks import WORKER_LOST

    try:
        payload = send()
    except WorkerLostError as e:
        if not errors.worker_killed(e):
            raise
        raise HTTPException(status_code=422, detail=errors.out_of_memory(what, reads())) from None
    except HTTPException as e:
        if e.status_code != 503 or e.detail != WORKER_LOST:
            raise
        raise HTTPException(status_code=503, detail=errors.worker_lost(what, reads())) from None
    return _worker_said(payload, otherwise)


_CHOICES_TASK = "app.tasks.report_jobs.report_choices_task"
_TILES_TASK = "app.tasks.report_jobs.dashboard_tiles_task"


@router.post("/choices")
async def choices(request: ReportChoices) -> dict:
    from app.api.routes.tasks import on_preview_worker

    said, what = "The choices could not be read", "a dashboard" if request.of_dashboard or request.cache is not None else "a report"
    kwargs = request.model_dump(exclude={"cache", "of_dashboard"})  # what a worker of the version before knows
    reads = lambda: [request.dataset]  # noqa: E731
    if request.cache is None:
        return await run_in_threadpool(_from_worker, lambda: on_preview_worker(_CHOICES_TASK, kwargs, None), said, what, reads)
    return await tile_cache.choices(kwargs, request.cache.model_dump(), lambda task, left: _from_worker(
        lambda: tile_cache.on_worker(_CHOICES_TASK, task, left), said, what, reads))


@router.post("/count")
def count(request: ReportCount) -> dict:
    """{"rows", "over", "max_rows"}: the rows of the dataset counted up to the cap a render
    reads (`rows` at most `max_rows`, `over` when there are more), without reading them."""
    from app.api.routes.tasks import _PREVIEW_ERROR_STATUS, on_preview_worker

    payload = on_preview_worker("app.tasks.report_jobs.report_count_task", {"dataset": request.dataset, **({"of": request.of} if request.of else {})}, request.slot,
                                seconds=request.seconds)
    if not payload.get("ok"):
        raise HTTPException(status_code=_PREVIEW_ERROR_STATUS.get(payload.get("error"), 400),
                            detail=payload.get("detail", "The rows could not be counted"))
    return payload["result"]


@router.post("/tiles")
async def tiles(request: DashboardTiles) -> dict:
    from app.api.routes.tasks import on_preview_worker

    said, what = "The numbers could not be read", "a report" if request.of_report else "a dashboard"
    # what only a document's comment asks does not go otherwise: a worker of the version before is still a worker
    kwargs = request.model_dump(exclude={"slot", "cache", *(k for k in ("reading", "of_report") if not getattr(request, k))})
    if request.cache is None:
        return await run_in_threadpool(_from_worker, lambda: on_preview_worker(_TILES_TASK, kwargs, request.slot), said, what,
                                       lambda: _reads(kwargs))
    return await tile_cache.numbers(kwargs, request.cache.model_dump(), lambda task, left: _from_worker(
        lambda: tile_cache.on_worker(_TILES_TASK, task, left), said, what, lambda: _reads(task)))


@router.post("/tiles/refresh")
def tiles_refresh(request: TilesRefresh) -> dict:
    return {"fresh": tile_cache.claim_refresh(request.dashboard)}


@router.post("/dashboard-render", response_model=ReportStarted)
def dashboard_render(request: DashboardRender):
    """Queues a dashboard's document on the export queue; followed and taken as a report's."""
    from app.reports.dashboard_layout import filename as dashboard_file

    task_id = str(uuid.uuid4())
    exports.start(task_id, request.owner, wait=request.wait_seconds)
    exports.remember_if_killed(task_id, errors.out_of_memory("a dashboard", _reads({
        "definition": request.definition, "datasets": request.datasets, "refused": request.refused, "clicks": request.clicks})))
    name = dashboard_file(request.filename, request.format)
    kwargs = request.model_dump(exclude={"owner", "wait_seconds", "cache", "filename", *(() if request.comments else ("comments",))})
    kwargs["filename"] = name
    if request.cache is not None:
        kwargs["cache_seconds"] = tile_cache.lifetime(request.cache.refresh_seconds)
    celery_app.send_task("app.tasks.report_jobs.render_dashboard_task", kwargs=kwargs, task_id=task_id)
    return ReportStarted(task_id=task_id, status="submitted", message=f"Rendering a dashboard as {request.format}", filename=name)


@router.post("/render", response_model=ReportStarted)
def render(request: ReportRender):
    """Checks the definition at once (a broken one is refused here, not by a worker later)
    and queues the render on the export queue."""
    # the fields are checked by the worker against the columns the data really has
    problems = rd.check(request.definition, any_field=True)
    if problems:
        raise HTTPException(status_code=422, detail=f"the report's definition: {problems[0]}")
    task_id = str(uuid.uuid4())
    exports.start(task_id, request.owner, wait=request.wait_seconds)
    exports.remember_if_killed(task_id, errors.out_of_memory("a report", _reads({"definition": request.definition, "datasets": request.datasets})))
    name = file_name(request.filename, request.format)
    kwargs: dict[str, Any] = {"definition": request.definition, "datasets": request.datasets, "params": request.params,
                              "format": request.format, "filename": name}
    kwargs.update({k: v for k, v in (("locale", request.locale), ("state", request.state), ("title", request.title),
                                     ("comments", request.comments), ("reading", request.reading)) if v is not None})
    celery_app.send_task("app.tasks.report_jobs.render_report_task", kwargs=kwargs, task_id=task_id)
    return ReportStarted(task_id=task_id, status="submitted", message=f"Rendering a report as {request.format}",
                         filename=name)


STAT_OUT_OF_MEMORY = ("The test needed more than the worker's memory and was stopped: give the source a development "
                      "sample, or filter before the test")


@router.post("/stat", response_model=ReportStarted)
def stat_report(request: StatReport):
    """Queues the report of the test the chain ends with, on the export queue with the cap
    every export has. A chain that does not end with a test that has a report is refused
    here; what the test itself refuses (three groups for two samples) is the task's answer."""
    from app.engine.stats import layouts
    from app.engine.stats.catalog import stat_operations

    last = request.operations[-1]
    test = stat_operations().get(last.type)
    if test is None:
        raise HTTPException(status_code=422, detail=f"The last step of the chain is not a statistical test (it is «{last.type}»)")
    if test not in layouts.LAYOUTS:
        raise HTTPException(status_code=422, detail=f"The test «{last.type}» has no report yet")
    task_id = str(uuid.uuid4())
    exports.start(task_id, request.owner, wait=request.wait_seconds)
    exports.remember_if_killed(task_id, STAT_OUT_OF_MEMORY)
    params = {k: v for k, v in last.params.items() if k != "detail"}
    name = file_name(request.filename or layouts.title(test, params, request.locale), request.format)
    kwargs: dict[str, Any] = {"bucket": request.bucket, "input_key": request.input_key,
                              "operations": [op.model_dump() for op in request.operations],
                              "format": request.format, "filename": name}
    kwargs.update({k: v for k, v in (("engine", request.engine), ("locale", request.locale), ("step", request.step))
                   if v is not None})
    celery_app.send_task("app.tasks.report_jobs.render_stat_report_task", kwargs=kwargs, task_id=task_id)
    return ReportStarted(task_id=task_id, status="submitted", message=f"Rendering the report of {last.type} as {request.format}",
                         filename=name)


@router.post("/model", response_model=ReportStarted)
def model_report(request: ModelReport):
    """Queues the report of a model step's run on the export queue, with the cap every
    export has. A model without a report, or parameters the catalogue refuses, are refused
    here; results of another shape are the task's answer."""
    from app.engine.exceptions import EngineError
    from app.engine.models import catalog, layouts

    if request.model not in layouts.LAYOUTS:
        raise HTTPException(status_code=422, detail=f"The model «{request.model}» has no report")
    try:
        catalog.check_params(request.model, request.params)
    except EngineError as e:
        raise HTTPException(status_code=422, detail=str(e)) from None
    task_id = str(uuid.uuid4())
    exports.start(task_id, request.owner, wait=request.wait_seconds)
    name = file_name(request.filename or layouts.title(request.model, request.params, request.locale), request.format)
    kwargs: dict[str, Any] = {"bucket": request.bucket, "results_key": request.results_key, "model": request.model,
                              "params": request.params, "format": request.format, "filename": name}
    kwargs.update({k: v for k, v in (("locale", request.locale), ("step", request.step), ("sample", request.sample))
                   if v is not None})
    celery_app.send_task("app.tasks.report_jobs.render_model_report_task", kwargs=kwargs, task_id=task_id)
    return ReportStarted(task_id=task_id, status="submitted", message=f"Rendering the report of {request.model} as {request.format}",
                         filename=name)


# the sections of a model's results this route gives: the sampler's facts and each node's R-hat and ESS extremes; never a
# posterior summary, the data's bindings or a chart's rows (docs/specs/bayes-assistants.md, «Reading a run»)
MODEL_ROWS_SECTIONS = frozenset({"sampler", "quantity"})


class ModelRows(BaseModel):
    """Where a run's results are and what they are, as for the report; the sections wanted."""
    bucket: str = Field(..., min_length=1)
    results_key: str = Field(..., min_length=1)  # runs.model_results_key
    model: str = Field(..., min_length=1, max_length=64)
    params: dict[str, Any] = Field(default_factory=dict)
    sections: list[str] = Field(..., min_length=1, max_length=len(MODEL_ROWS_SECTIONS))


@router.post("/model/rows")
def model_rows_route(request: ModelRows):
    """{rows: [{section, level, level_2, stat, value, text, x0}]} of the sections asked, in their order. Only
    `sampler` and `quantity` are given; the results the run kept are checked as the report checks them."""
    from app.engine.exceptions import EngineError
    from app.engine.models import catalog
    from app.tasks import report_jobs

    if not set(request.sections) <= MODEL_ROWS_SECTIONS:
        raise HTTPException(status_code=422, detail="Only the sections «sampler» and «quantity» of a model's results are given")
    try:
        catalog.check_params(request.model, request.params)
    except EngineError as e:
        raise HTTPException(status_code=422, detail=str(e)) from None
    try:
        rows = report_jobs.model_rows(request.bucket, request.results_key, request.model, request.params)
    except report_jobs.ModelResultsGone as e:
        raise HTTPException(status_code=404, detail=str(e)) from None
    except EngineError as e:
        raise HTTPException(status_code=422, detail=str(e)) from None
    wanted = set(request.sections)
    return {"rows": [{k: r[k] for k in ("section", "level", "level_2", "stat", "value", "text", "x0")}
                     for r in rows if r["section"] in wanted]}
