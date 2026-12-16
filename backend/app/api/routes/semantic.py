"""Semantic models (INTERNAL endpoints, reached by the gateway only; docs/specs/semantic-models.md).

The gateway has resolved the tables of the model with the rights of whoever asks (or of whoever
published the model): it names, for each alias of the model, the source to read; only those can be read.
The engine compiles the model's formulas and the question into a chain of the flows' operations and runs
it on the preview worker, as `/tasks/preview` runs a chain. See app/semantic/__init__.py for the JSON.

- POST /semantic/check: the problems of a model, item by item, and with `keys` the keys that repeat.
- POST /semantic/compile: the chain of a question, or of the `flatten` form (the wide table), or of an `aggregate`.
- POST /semantic/query: compiles and runs a question: columns, rows, truncated, warnings (`chain` with `explain`).
- POST /semantic/describe: the columns of a question (kind, format, role, how a measure may be re-aggregated), reading no data.
- POST /semantic/readers: of the people who may read a folder, those who would not see every row of the written table.
- POST /semantic/covers: of the recipients of a scheduled send, those who would not see every row the scheduler is shown.
"""
from typing import Any, Literal, Optional

from fastapi import APIRouter, HTTPException
from pydantic import BaseModel, Field

router = APIRouter(prefix="/semantic", tags=["semantic"])

_TASK = "app.tasks.semantic_jobs.semantic_task"
_STATUS = {"not_found": 404, "unprocessable": 422, "bad_request": 400, "superseded": 409}


class SemanticRequest(BaseModel):
    model: dict = Field(..., description="The model's JSON (docs/specs/semantic-models.md, «The model»)")
    tables: dict[str, dict] = Field(default_factory=dict, description="alias → {source: {bucket, key}, columns?: [{name, dtype}]}")
    permissions: list[Optional[dict]] = Field(default_factory=list,
                                              description="For each row rule, in order: {source: {bucket, key}, columns?}")
    engine: Optional[str] = Field(default=None, max_length=64, description="duckdb, chdb, clickhouse or bigquery; None = the default")
    slot: Optional[str] = Field(default=None, max_length=96, pattern=r"^[A-Za-z0-9:_-]+$")


class SemanticCheck(SemanticRequest):
    keys: bool = Field(default=False, description="Also count the keys that repeat in each dimension (reads the tables)")


class SemanticCompile(SemanticRequest):
    form: Literal["question", "flatten", "aggregate"] = Field(
        ..., description="question, flatten (the wide table, for the model's run) or aggregate (one aggregate's writing)")
    question: Optional[dict] = None
    aggregate: Optional[str] = Field(default=None, max_length=300, description="With form=aggregate: the aggregate's name")
    wide: Optional[dict] = Field(default=None, description="With form=aggregate: where the wide table the aggregate is worked out from is written, {bucket, key}")
    aggregates: Optional[list[dict]] = Field(default=None, max_length=100, description="A question may be asked of one of these written aggregates: [{name, bucket, key, rows?, parts}]")
    asker: Optional[dict[str, Any]] = Field(default=None, description="Who asks, for the row rules: {login, email, groups}")
    now: Optional[str] = Field(default=None, max_length=40, description="ISO date-time TODAY() reads (default: the engine's clock)")
    flat: Optional[dict] = Field(default=None, description="Ask the materialized table: {bucket, key, columns: [{name, dtype}]}")


class SemanticQuery(SemanticRequest):
    """A query is always a question: there is no `form` to choose (the wide table is compiled, never queried)."""
    question: dict = Field(..., description="{measures, attributes, filters, sort, limit}")
    asker: Optional[dict[str, Any]] = Field(default=None, description="Who asks, for the row rules: {login, email, groups}")
    now: Optional[str] = Field(default=None, max_length=40, description="ISO date-time TODAY() reads (default: the engine's clock)")
    flat: Optional[dict] = Field(default=None, description="Ask the materialized table: {bucket, key, columns: [{name, dtype}]}")
    aggregates: Optional[list[dict]] = Field(default=None, max_length=100, description="A question may be asked of one of these written aggregates: [{name, bucket, key, rows?}]")
    explain: bool = Field(default=False, description="Also answer `chain`: the operations, with sources and the rules' values")
    deadline_seconds: Optional[float] = Field(default=None, gt=0, le=600, description="The time the engine has to answer: past it the query is stopped on the server (the gateway's check of what a click chose)")


class SemanticDescribe(SemanticRequest):
    question: dict = Field(..., description="{measures, attributes, filters, sort}: what a dataset of the model would ask")
    now: Optional[str] = Field(default=None, max_length=40, description="ISO date-time TODAY() reads (default: the engine's clock)")


class SemanticReaders(SemanticRequest):
    readers: list[dict[str, Any]] = Field(..., max_length=100_000,
                                          description="The people who may read the folder: [{login, email, groups}]")


class SemanticCovers(SemanticRequest):
    owner: dict[str, Any] = Field(..., description="Who schedules the send: {login, email, groups}")
    recipients: list[dict[str, Any]] = Field(..., max_length=200, description="The people it is sent to: [{login, email, groups}]")


def _on_worker(action: str, request: SemanticRequest) -> dict:
    from app.api.routes.tasks import PREVIEW_OUT_OF_MEMORY, on_preview_worker, said_by_preview_worker

    payload = request.model_dump(exclude={"slot"}, exclude_none=True)
    answer = said_by_preview_worker(
        lambda: on_preview_worker(_TASK, {"action": action, "payload": payload}, request.slot), PREVIEW_OUT_OF_MEMORY)
    if not answer.get("ok"):
        raise HTTPException(status_code=_STATUS.get(answer.get("error"), 400), detail=answer.get("detail", "The model could not be read"))
    return answer["result"]


@router.post("/check")
def check(request: SemanticCheck) -> dict:
    """{problems: [{path, item, message, pos?, length?}], keys, warnings}: the model's mistakes, each with the
    path of its element in the JSON; `keys` (asked for, and read only when there is no problem): for each
    dimension {table, on, repeated_keys, max_repeat, rows}; `warnings` the keys that repeat, in words."""
    return _on_worker("check", request)


@router.post("/compile")
def compile_(request: SemanticCompile) -> dict:
    """{empty, plan: {bucket, input_key, operations, columns, tables, warnings}}: the chain a preview runs.
    With row rules, `asker` and `permissions` are read and the chain carries the rules' filters; when they let
    the asker see nothing, `empty` is true and there is no plan. `form` is required. The `flatten` form is the wide
    table of the model's run (materialization): it has NO row rules and takes no `asker`; the gateway must never use it
    to show rows to a person: what a person is shown is the answer to a question, which has the rules."""
    return _on_worker("compile", request)


@router.post("/query")
def query(request: SemanticQuery) -> dict:
    """{columns: [{name, kind, format}], rows, truncated, warnings, tables}: the question compiled and run, with the
    row rules of `asker`. `chain` (the operations, which hold the tables' sources and the values the rules let the asker
    see) is answered only with `explain: true`: for the designer's «Mostra SQL», never for the person the rows are shown to."""
    return _on_worker("query", request)


@router.post("/describe")
def describe(request: SemanticDescribe) -> dict:
    """{columns: [{name, kind, format, role, reagg, many}], warnings}: what a question would answer, reading no data.
    `role` is attribute or measure; `reagg` how a measure may be rolled up by a consumer (`sum`, `min`, `max`, or null:
    never re-aggregated, docs/specs/semantic-model-consumers.md); `many`: an attribute beyond a many-to-many join."""
    return _on_worker("describe", request)


@router.post("/readers")
def readers(request: SemanticReaders) -> dict:
    """{rules, readers, lacking_count, lacking: [{login, rules}]}: of `readers`, who has NOT `*` on every row rule of the
    model, by the permissions datasources (`permissions`, one per rule). Used before the model's run writes its wide
    table: read directly, the table has no rules, so only a folder whose readers see every row may hold it."""
    return _on_worker("readers", request)


@router.post("/covers")
def covers(request: SemanticCovers) -> dict:
    """{rules, recipients: [{recipient, covers, rule, missing}]}: whether each recipient is entitled to every row `owner` would
    be shown (by the permissions datasources, one per rule). Never a value, the owner's or anyone's: only the verdict, the
    attribute of the first rule that does not cover and how many values are missing."""
    return _on_worker("covers", request)
