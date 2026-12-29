from pydantic import BaseModel, Field, field_validator
from typing import Annotated, Any, Literal, Optional



# ─────────────────────────────────────────────────────────────────────────────
# Request/Response Models
# ─────────────────────────────────────────────────────────────────────────────
class TransformOperation(BaseModel):
    type: str = Field(..., description="The operation's type (filter, aggregate, join…)")
    params: dict[str, Any] = Field(default_factory=dict, description="The operation's parameters")


class TransformDataRequest(BaseModel):
    bucket: str = Field(..., description="The S3 bucket's name")
    input_key: str = Field(..., description="Key of the input file")
    output_key: str = Field(..., description="Key of the output file")
    operations: list[TransformOperation] = Field(..., description="The operations to apply")
    # an optional destination (Output node): {"type": "database"|"s3",
    # "connection": …, "target": …}; the secret in the connection is Fernet-encrypted,
    # as for the ingest
    destination: Optional[dict[str, Any]] = Field(
        default=None, description="An optional destination (database or S3)"
    )
    # a BEST-EFFORT copy to an external S3, in addition to the output: the same shape as
    # `destination` ({"connection": …, "target": …}) but its error does NOT fail the
    # task — output and datasource stay the primary result
    mirror: Optional[dict[str, Any]] = Field(
        default=None, description="A best-effort copy to an external S3 (in addition to the output)"
    )
    # emailing the output as an attachment: the same shape as `destination`
    # ({"connection": …, "target": …}) plus `stop_on_failure`. The secret in the
    # connection is Fernet-encrypted, and the gateway has validated the recipients
    # against the connection's allowed domains already.
    email: Optional[dict[str, Any]] = Field(
        default=None, description="Sending the output as an email attachment"
    )
    engine: Optional[str] = Field(default=None, description="The engine to use (e.g. polars); None = the default")
    # the data contract of the datasource the output will be published to: evaluated on
    # the parquet just written, the report comes back with the task's result
    contract: Optional[dict[str, Any]] = Field(default=None, description="The data contract to evaluate on the output")
    # the Output publishes into its datasource by append or delete_insert: `output_key` is the
    # new part of `manifest_key` (docs/specs/delete-insert.md)
    publish_parts: Optional["PublishParts"] = Field(default=None, description="Publishing into the datasource's parts")
    # more files the same run writes, each from its own chain (a semantic model's aggregates): they are not
    # published as datasources, the gateway records where they are. All or none: one that fails fails the task.
    side_outputs: Optional[list["SideOutput"]] = Field(default=None, max_length=50, description="More parquet files this run writes")
    # a semantic model's wide table: how its copy on the server is sorted and indexed, and which model's it is
    # (named apart because `copy` is a method of every model)
    table_copy: Optional["TableCopy"] = Field(default=None, alias="copy", description="The sort order and indexes of the server's copy of the output")
    # a semantic model's wide table: the run chooses and writes more aggregates, by what the model is asked
    auto_aggregates: Optional["AutoAggregates"] = Field(default=None, description="The aggregates the run may choose by itself")
    # a semantic model's run on DuckDB: the preview worker downloads its tables ahead of the first question
    warm: bool = Field(default=False, description="Warm the preview worker's parquet cache with the output and its side files")
    # the flow's «Save memory» option (docs/specs/save-memory.md)
    save_memory: bool = Field(default=False, description="Prefer finishing with little memory to being fast")


class TableCopy(BaseModel):
    """The copy of the output a server engine keeps, as the model's layout asks (semantic/layout.py)."""
    order_by: list[Annotated[str, Field(min_length=1, max_length=300)]] = Field(default_factory=list, max_length=8)
    minmax: list[Annotated[str, Field(min_length=1, max_length=300)]] = Field(default_factory=list, max_length=64)
    bloom: list[Annotated[str, Field(min_length=1, max_length=300)]] = Field(default_factory=list, max_length=64)
    group: str = Field(min_length=1, max_length=100)


class AutoAggregates(BaseModel):
    """What the run chooses a model's automatic aggregates from (semantic/suggest.py)."""
    model: dict[str, Any]
    tables: dict[str, Any]  # alias → {source, columns}, as the compile's
    # what the model was asked, by the names alone: [{measures, attributes, columns, filters, count}]
    shapes: list[dict[str, Any]] = Field(default_factory=list, max_length=100)
    slots: list[Annotated[str, Field(min_length=1, max_length=500)]] = Field(min_length=1, max_length=8)  # the keys it may write


class SideOutput(BaseModel):
    """A file written by the same task as the output, from its own chain of operations."""
    name: str = Field(default="", max_length=300)
    input_key: str
    output_key: str
    operations: list[TransformOperation]
    # how the file is sorted: its copy on a server that keeps one is sorted the same (semantic/layout.aggregate_order)
    order_by: list[Annotated[str, Field(min_length=1, max_length=300)]] = Field(default_factory=list, max_length=64)


class PublishParts(BaseModel):
    """How a flow's output goes into its datasource when it is not written whole."""
    key: str = ""  # the version the datasource points at ("" = none yet)
    manifest_key: str
    mode: Literal["append", "delete_insert"]
    keys: list[str] = Field(default_factory=list, max_length=20)
    compact_to: str = ""  # set = compacted after the run into this one file
    sort_keys: list[str] = Field(default_factory=list)


class TaskResponse(BaseModel):
    task_id: str
    status: str
    message: str


class TaskStatusResponse(BaseModel):
    task_id: str
    status: str
    result: Optional[dict[str, Any]] = None
    error: Optional[str] = None
    error_detail: Optional[str] = None  # the whole traceback on FAILURE (for debugging)
    message: Optional[str] = None
    # STARTED: how far an import is (phase, rows, file) — see jobs._Avanzamento
    progress: Optional[dict[str, Any]] = None


class PreviewRequest(BaseModel):
    bucket: str = Field(..., description="The S3 bucket's name")
    input_key: str = Field(..., description="Key of the input parquet")
    operations: list[TransformOperation] = Field(
        default_factory=list, description="The flow to apply (declarative IR)"
    )
    limit: int = Field(default=100, ge=1, le=1000, description="The most rows in the sample")
    engine: Optional[str] = Field(default=None, description="The engine to use (e.g. polars); None = the default")
    no_cache: bool = Field(default=False, description="Neither write nor read the step cache (the Viewer's exploratory queries)")
    # The preview's slot: in every slot only the LAST request counts — a new one knocks
    # down the previous (see api/preview_slots.py). Absent = as before.
    # On whose behalf it runs: "ai" = the assistant's query → the dedicated ClickHouse
    # user, when configured (engine/principal.py). Only a DOWNGRADE: declaring it gives
    # nothing more, so it needs no protection.
    principal: Optional[str] = Field(default=None, pattern=r"^ai$", description="The query's identity: 'ai' = the assistant")
    slot: Optional[str] = Field(default=None, max_length=96, pattern=r"^[A-Za-z0-9:_-]+$",
                                description="Slot: a new preview on the same slot cancels the previous one")
    # The keys are part of the materialized copy's IDENTITY: varying them makes distinct
    # copies of the same data. Without a cap, a request repeated with ever different
    # keys would fill the shared server's disk.
    sort_keys: list[str] = Field(
        default_factory=list, max_length=8,
        description="ORDER BY columns the materialized copy (ClickHouse) must inherit",
    )

    @field_validator("sort_keys")
    @classmethod
    def _clean_sort_keys(cls, v: list[str]) -> list[str]:
        out, seen = [], set()
        for k in v:
            k = (k or "").strip()
            if not k or k in seen or len(k) > 128:
                continue
            seen.add(k)
            out.append(k)
        return out


class ExportRequest(BaseModel):
    """Downloading a chain's result directly (partial too, up to an intermediate node):
    csv streamed, xlsx with the format's row cap."""
    bucket: str = Field(..., description="The S3 bucket's name")
    input_key: str = Field(..., description="Key of the input parquet")
    operations: list[TransformOperation] = Field(
        default_factory=list, description="The chain up to the node to export"
    )
    format: Literal["csv", "xlsx"] = Field(default="csv", description="The file's format")
    limit: Optional[int] = Field(default=None, ge=1, description="The most rows (optional)")
    filename: Optional[str] = Field(default=None, description="The file name suggested to the browser")
    engine: Optional[str] = Field(default=None, description="The engine that computes the snapshot (compute dialect); Polars then writes the file")
    owner: Optional[str] = Field(default=None, description="Who asked, as the gateway names them: counted against EXPORT__MAX_RUNNING_PER_PERSON")


class ExportStart(ExportRequest):
    """An export the requester follows and then downloads: the gateway names who
    asked, and only that name may see its state and take its file."""
    owner: str = Field(..., min_length=1, description="Who asked for the export, as the gateway names them")
    # code waits for a place past the person's cap, for up to this many seconds; the
    # interface does not (0: refused at once). core/export_slots.py
    wait_seconds: float = Field(default=0, ge=0, le=3600)

class CacheChain(BaseModel):
    """One node of an editor's flow: the chain a preview of it would send."""
    node_id: str = Field(..., max_length=200)
    bucket: str
    input_key: str
    operations: list[TransformOperation] = Field(default_factory=list)


# The editor's and the Viewer's «First 100 of N rows»: counting goes as far as this and
# says «more than» past it (app/engine/rowcount.py)
COUNT_AT_MOST = 10_000_000


class CountRequest(BaseModel):
    """How many rows a step gives (POST /tasks/count): the preview's chain, counted up to a cap."""
    bucket: str = Field(..., description="The S3 bucket's name")
    input_key: str = Field(..., description="Key of the input parquet")
    operations: list[TransformOperation] = Field(default_factory=list, description="The chain to count")
    engine: Optional[str] = Field(default=None, description="The engine to use; None = the default")
    no_cache: bool = Field(default=False, description="Do not start from the step cache (the Viewer)")
    at_most: int = Field(default=COUNT_AT_MOST, ge=1, le=100_000_000,
                         description="Count up to here; past it the answer is «more than at_most»")
    slot: Optional[str] = Field(default=None, max_length=96, pattern=r"^[A-Za-z0-9:_-]+$",
                                description="Slot: a newer request on the same slot cancels this one")


class ProfileColumn(BaseModel):
    name: str = Field(..., max_length=1000)
    dtype: str = Field(default="", max_length=500)


class ProfileHistogram(BaseModel):
    """A number's histogram (POST /tasks/profile with `column`): `bins` equal intervals
    between `lo` and `hi`, the profile's min and max."""
    lo: float
    hi: float
    bins: int = Field(default=20, ge=1, le=50)


class ProfileRequest(BaseModel):
    """A step's column profile (POST /tasks/profile): the preview's chain, and the columns
    its preview gave; or, with `column`, that column's most frequent values."""
    bucket: str = Field(..., description="The S3 bucket's name")
    input_key: str = Field(..., description="Key of the input parquet")
    operations: list[TransformOperation] = Field(default_factory=list, description="The chain to profile")
    engine: Optional[str] = Field(default=None, description="The engine to use; None = the default")
    no_cache: bool = Field(default=False, description="Do not start from the step cache (the Viewer)")
    columns: list[ProfileColumn] = Field(default_factory=list, max_length=2000,
                                         description="The step's columns, as its preview gave them")
    column: Optional[str] = Field(default=None, max_length=1000,
                                  description="One column's most frequent values instead of the profile")
    histogram: Optional[ProfileHistogram] = Field(
        default=None, description="With `column`: how the number's values spread over equal intervals instead")
    footer_only: bool = Field(default=False,
                              description="Never a query: only what the parquet footer says (`partial`), "
                                          "or a whole profile remembered for the step")
    slot: Optional[str] = Field(default=None, max_length=96, pattern=r"^[A-Za-z0-9:_-]+$",
                                description="Slot: a newer request on the same slot cancels this one")


class CancelSlotRequest(BaseModel):
    """Stops what holds a slot (a preview or a count): «Cancel» on a slow preview."""
    slot: str = Field(..., max_length=96, pattern=r"^[A-Za-z0-9:_-]+$")


class CacheStatusRequest(BaseModel):
    """The nodes whose result the editor asks about, for its engine."""
    engine: Optional[str] = None
    chains: list[CacheChain] = Field(default_factory=list, max_length=2000)


TransformDataRequest.model_rebuild()
