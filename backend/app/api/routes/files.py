"""
Uploading and ingesting files.

`POST /files` takes a file (CSV/TSV/JSON/NDJSON/Excel/parquet), saves it as raw and
converts it to parquet. Under 50 MB the conversion is synchronous and the answer holds
the schema and the row count already; beyond, it returns a `task_id` to poll on
`GET /tasks/{task_id}`.
"""
import json
import logging
import os
import re
import shutil
import tempfile
from typing import Optional

from fastapi import APIRouter, File, Form, HTTPException, Query, UploadFile
from pydantic import BaseModel, Field

from app.api.models import TaskResponse
from app.engine import EngineError
from app.ingest import (
    CsvOptions,
    FileFormat,
    IngestError,
    IngestOptions,
    IngestResult,
    UnsupportedFormatError,
    get_ingest_service,
)

logger = logging.getLogger(__name__)

router = APIRouter(prefix="/files", tags=["files"])


def _parse_dtype_overrides(raw: Optional[str]) -> dict[str, str]:
    if not raw:
        return {}
    try:
        parsed = json.loads(raw)
    except json.JSONDecodeError as e:
        raise HTTPException(422, f"dtype_overrides is not valid JSON: {e}")
    if not isinstance(parsed, dict):
        raise HTTPException(422, "dtype_overrides must be a JSON object {column: dtype}")
    return parsed


@router.post("", response_model=IngestResult)
def upload_file(
    file: UploadFile = File(..., description="The file to ingest"),
    format: Optional[FileFormat] = Form(None, description="Forces the format (default: from the extension)"),
    separator: Optional[str] = Form(None, description="CSV separator (absent = read from the file)"),
    has_header: bool = Form(True, description="Does the CSV have a header?"),
    sheet: Optional[str] = Form(None, description="Excel sheet (default: the first)"),
    dtype_overrides: Optional[str] = Form(None, description='JSON {column: dtype}, e.g. {"id":"int"}'),
):
    options = IngestOptions(
        format=format,
        dtype_overrides=_parse_dtype_overrides(dtype_overrides),
        # the editor sends the file alone: separator, decimal comma and encoding read from it
        csv=CsvOptions(separator=separator or ",", has_header=has_header, sniff=separator is None),
        sheet=sheet,
    )

    # the upload streamed to a temporary file (nothing loaded in RAM). Starlette's
    # spool is an unnamed file (O_TMPFILE with O_EXCL: it cannot be linked to a name), so
    # the upload stands twice in /tmp while it is converted: the chart's tmpSizeLimit says so
    fd, tmp_path = tempfile.mkstemp(prefix="upload_")
    os.close(fd)
    try:
        with open(tmp_path, "wb") as out:
            shutil.copyfileobj(file.file, out)

        service = get_ingest_service()
        try:
            return service.ingest_local(tmp_path, file.filename or "upload", options)
        except UnsupportedFormatError as e:
            raise HTTPException(422, str(e))
        except (IngestError, EngineError) as e:
            raise HTTPException(422, str(e))
    finally:
        try:
            os.remove(tmp_path)
        except OSError:
            pass


def _plain_key(key: str) -> str:
    """A key that stays where its prefix says: no `..` segment, not absolute."""
    if key.startswith("/") or ".." in key.split("/") or "\\" in key:
        raise HTTPException(422, "keys outside the managed data prefixes")
    return key


@router.post("/copy", status_code=204)
def copy_object(bucket: str, source_key: str, target_key: str):
    """Copies a data file to a new key, on the storage itself (a duplicated
    datasource gets its own file: two datasources sharing one would lose it when
    either is refreshed or deleted). INTERNAL, for the gateway; limited to the
    managed data prefixes, and the copy always goes under datasets/."""
    if not source_key.startswith(("datasets/", "out/")) or not target_key.startswith("datasets/"):
        raise HTTPException(422, "keys outside the managed data prefixes")
    _plain_key(source_key), _plain_key(target_key)
    # any bucket: an administrator's datasource may live in another one
    from app.engine import parts

    # a datasource kept in parts is not one object: copying its manifest alone would make two
    # datasources share their parts (docs/specs/incremental-parts-format.md)
    refused = parts.refusal(source_key, "a copy")
    if refused:
        raise HTTPException(409, refused)
    from botocore.exceptions import ClientError

    from app.utils import get_storage_service

    try:
        get_storage_service().copy_object(bucket, source_key, target_key)
    except ClientError as e:
        if str(e.response.get("Error", {}).get("Code", "")) in ("404", "NoSuchKey"):
            raise HTTPException(404, f"no data file at {source_key}") from e
        raise


class CompactRequest(BaseModel):
    key: str  # what the datasource points at: a manifest, or one parquet (nothing to do)
    output_key: str  # the gateway's key for the one file
    bucket: Optional[str] = None  # default: the engine's configured bucket
    sort_keys: list[str] = []  # the datasource's own: the engine has no database


@router.post("/compact", response_model=TaskResponse)
def compact(request: CompactRequest):
    """Queues the compaction of a datasource kept in parts: its parts written into ONE parquet
    at `output_key` (docs/specs/incremental-parts-write.md). INTERNAL, for the gateway, which
    moves the datasource onto the file when the task has succeeded and queues what the
    task's result names as no longer needed. Limited to the datasets' folder."""
    from app.engine import parts

    if not request.output_key.startswith("datasets/") or not request.output_key.endswith(".parquet") \
            or parts.is_manifest(request.output_key):
        raise HTTPException(422, "the output key is not a parquet file of the datasets")
    if not request.key.startswith(("datasets/", "out/")):
        raise HTTPException(422, "keys outside the managed data prefixes")
    from app.core.config import get_settings
    from app.tasks.jobs import compact_task

    bucket = get_settings().storage.bucket
    if request.bucket and request.bucket != bucket:
        raise HTTPException(422, "not the engine's bucket")
    task = compact_task.delay(
        bucket=bucket,
        key=request.key,
        output_key=request.output_key,
        sort_keys=request.sort_keys,
    )
    logger.info("📩 Submitting compact_task: %s → %s", request.key, request.output_key)
    return TaskResponse(task_id=task.id, status="submitted", message=f"Compacting {request.key} → {request.output_key}")


@router.get("/presigned")
def presigned_link(bucket: str, key: str, expires: int = Query(600, ge=60, le=3600)):
    """A link to download a datasource's data file, valid for `expires` seconds, and the
    file's size: a notebook's pod reads it straight from the storage (docs/specs/notebooks.md,
    «Data»), so does a data API's (docs/specs/data-apis.md, whose pods get a disk sized from
    it). INTERNAL, for the gateway, which asks for it only after checking that the person
    may read that datasource; limited to the managed data prefixes and to the storage's own
    bucket."""
    from app.core.config import get_settings
    from app.utils import get_storage_service

    if not key.startswith(("datasets/", "out/")) or ".." in key.split("/"):
        raise HTTPException(422, "key outside the managed data prefixes")
    if bucket != get_settings().storage.bucket:
        raise HTTPException(422, "bucket outside the storage's own")
    from app.engine import parts

    # a link to a manifest would be a link to a list, not to the data
    refused = parts.refusal(key, "a link to its file (a notebook, a data API)")
    if refused:
        raise HTTPException(409, refused)
    storage = get_storage_service()
    size = storage.object_size(bucket, key)
    if size is None:
        raise HTTPException(404, "it has no data yet: refresh it first")
    return {"url": storage.get_presigned_url(bucket, key, expiration=expires), "size": size}


class UploadLinkRequest(BaseModel):
    key: str
    bucket: Optional[str] = None  # default: the engine's configured bucket
    expires: int = Field(600, ge=60, le=3600)


_PART_OF_A_LIST = re.compile(r"datasets/[A-Za-z0-9._-]+/[A-Za-z0-9._-]+/000000\.parquet")


def _own_bucket(bucket: Optional[str]) -> str:
    """The engine's bucket, which is the only one these routes write in."""
    from app.core.config import get_settings

    own = get_settings().storage.bucket
    if (bucket or own) != own:
        raise HTTPException(422, "The datasource is not in the engine's bucket")
    return own


@router.post("/upload-link")
def upload_link(request: UploadLinkRequest):
    """A link to PUT one object, valid for `expires` seconds: the part a consumer of a stream
    adds to its datasource (docs/specs/stream-part-append.md). The consumer holds no credential
    of the storage: it uploads its batch with this, and the gateway, which chose the key, then
    asks for the part to be added. INTERNAL, for the gateway; only for the part of a list of
    parts (`datasets/<id>/<name>/000000.parquet`), only in the engine's bucket."""
    from app.utils import get_storage_service

    if not _PART_OF_A_LIST.fullmatch(request.key):
        raise HTTPException(422, "a link is given only to upload the part of a list of parts")
    bucket = _own_bucket(request.bucket)
    storage = get_storage_service()
    storage.create_bucket(bucket)
    url = storage.get_presigned_url(bucket, request.key, expiration=request.expires, operation="put_object")
    return {"url": url, "key": request.key, "expires": request.expires}


class AppendPartRequest(BaseModel):
    key: str = ""  # what the datasource points at: a file, a list of parts, or nothing yet
    part_key: str
    manifest_key: str
    bucket: Optional[str] = None  # default: the engine's configured bucket


@router.post("/append-part")
def append_part(request: AppendPartRequest):
    """Adds to a datasource a part that is already in the storage, and writes the next list of
    parts (parts_write.append_part). It reads a footer or two and writes a small object: it
    answers when it is done, it is no task. INTERNAL, for the gateway, which moves the
    datasource onto the list it gets back. A refusal (other columns, too many parts, a part
    with no rows or not there) is a 422 with its sentence; a datasource that is not there a
    404."""
    from app.engine import parts, parts_write
    from app.engine.exceptions import EngineError, SourceNotFoundError
    from app.utils import get_storage_service

    if request.key and not request.key.startswith(("datasets/", "out/")):
        raise HTTPException(422, "Only a datasource takes a part")
    if not parts.is_manifest(request.manifest_key) or not _PART_OF_A_LIST.fullmatch(request.part_key):
        raise HTTPException(422, "manifest_key and part_key are not a list of parts and its part")
    bucket = _own_bucket(request.bucket)
    try:
        return parts_write.append_part(get_storage_service(), bucket, request.key, request.part_key, request.manifest_key)
    except SourceNotFoundError as e:
        raise HTTPException(404, str(e)) from e
    except parts.TooManyPartsError as e:
        # not for good: the consumer waits while its small parts are merged
        # (docs/specs/stream-compaction.md)
        raise HTTPException(409, str(e)) from e
    except (EngineError, ValueError) as e:
        raise HTTPException(422, str(e)) from e


class MergeTailRequest(BaseModel):
    key: str
    part_key: str
    below_bytes: int = Field(gt=0)
    at_least: int = Field(ge=2, le=1024)
    bucket: Optional[str] = None


@router.post("/merge-tail")
def merge_tail(request: MergeTailRequest):
    """The newest small parts of a datasource merged into one file at `part_key`, the datasource
    left as it is (docs/specs/stream-compaction.md): `replace-parts` then puts the file in their
    place. Synchronous. INTERNAL, for the gateway, only in the engine's bucket."""
    from app.engine import parts_write
    from app.engine.exceptions import EngineError, SourceNotFoundError
    from app.utils import get_storage_service

    if not request.key.startswith("datasets/") or not _PART_OF_A_LIST.fullmatch(request.part_key):
        raise HTTPException(422, "key and part_key are not a datasource's list and the part of a list")
    bucket = _own_bucket(request.bucket)
    try:
        return parts_write.merge_tail(get_storage_service(), bucket, request.key, request.part_key,
                                      request.below_bytes, request.at_least)
    except SourceNotFoundError as e:
        raise HTTPException(404, str(e)) from e
    except (EngineError, ValueError) as e:
        raise HTTPException(422, str(e)) from e


class ReplacedPart(BaseModel):
    key: str
    rows: int = Field(ge=0)
    bytes: int = Field(ge=0)


class ReplacePartsRequest(BaseModel):
    key: str
    replaced: list[str] = Field(min_length=2)
    part: ReplacedPart
    manifest_key: str
    bucket: Optional[str] = None


@router.post("/replace-parts")
def replace_parts(request: ReplacePartsRequest):
    """A datasource's list written again with a run of its parts replaced by the file
    `merge-tail` wrote (docs/specs/stream-compaction.md): only the list is read and written.
    409 when the parts are no longer a run of the list. INTERNAL, for the gateway."""
    from app.engine import parts, parts_write
    from app.engine.exceptions import EngineError, SourceNotFoundError
    from app.utils import get_storage_service

    if not parts.is_manifest(request.manifest_key) or not request.key.startswith("datasets/"):
        raise HTTPException(422, "key and manifest_key are not a datasource's list and the next one")
    bucket = _own_bucket(request.bucket)
    try:
        return parts_write.replace_parts(get_storage_service(), bucket, request.key, request.replaced,
                                         request.part.model_dump(), request.manifest_key)
    except parts_write.PartsMovedError as e:
        raise HTTPException(409, str(e)) from e
    except SourceNotFoundError as e:
        raise HTTPException(404, str(e)) from e
    except (EngineError, ValueError) as e:
        raise HTTPException(422, str(e)) from e


class RowsToParquetRequest(BaseModel):
    key: str
    bucket: Optional[str] = None  # default: the engine's configured bucket
    columns: list[dict[str, str]]
    rows: list[list]


_TEST_ROWS = re.compile(r"out/flow-tests/[A-Za-z0-9._-]+\.parquet")


@router.post("/rows-to-parquet")
def rows_to_parquet(request: RowsToParquetRequest):
    """A few rows written as one Parquet file of their columns' types: the test rows of a flow
    (docs/specs/flow-tests.md). INTERNAL, for the gateway; at most 200 rows, only under
    `out/flow-tests/`, only in the engine's bucket. Answers the rows and columns written."""
    from app.engine import fixtures
    from app.utils import get_storage_service

    if not _TEST_ROWS.fullmatch(request.key):
        raise HTTPException(422, "Test rows are written only under out/flow-tests/")
    bucket = _own_bucket(request.bucket)
    try:
        df = fixtures.frame(request.columns, request.rows)
    except fixtures.FixtureError as e:
        raise HTTPException(422, str(e)) from e
    fd, path = tempfile.mkstemp(suffix=".parquet")
    os.close(fd)
    try:
        df.write_parquet(path)
        storage = get_storage_service()
        storage.create_bucket(bucket)
        storage.upload_file(path, bucket, request.key)
    finally:
        os.remove(path)
    return {"bucket": bucket, "key": request.key, "rows": df.height,
            "columns": [{"name": n, "dtype": str(t)} for n, t in df.schema.items()]}


@router.delete("/object", status_code=204)
def delete_object(bucket: str, key: str, with_parts: bool = False):
    """Deletes an object from the storage (idempotent, as S3).

    An INTERNAL endpoint the gateway uses to clean up blobs (deleting a datasource): the
    S3 credentials live only in the engine, the control plane never touches the storage
    directly. Restricted, for safety, to the prefixes of the managed data.

    `with_parts`: the key is a VERSION of a datasource nobody points at any more. When it is
    a list of parts, the parts it lists are deleted with it (the gateway never reads the
    storage: the list is read here, when the deletion is carried out). Without it only the
    one object goes: the list an append left behind shares its parts with the list after it
    (docs/specs/incremental-parts-lifecycle.md).
    """
    # semantic/: the aggregates of the semantic models, replaced at every refresh
    allowed = ("datasets/", "out/", "raw/", "semantic/")
    if not key.startswith(allowed):
        raise HTTPException(422, f"key outside the managed prefixes {allowed}")
    _plain_key(key)
    # any bucket: the rows of the pending deletions carry the datasource's own
    from app.engine import parts
    from app.engine.exceptions import SourceNotFoundError
    from app.utils import get_storage_service

    storage = get_storage_service()
    if with_parts and parts.is_manifest(key):
        try:
            listed = parts.load(storage, bucket, key).keys
        except SourceNotFoundError:
            return  # gone already: a deletion done
        except parts.ManifestError as e:
            # a list that cannot be read names no part: it goes alone, and it is said
            logger.warning("the list of parts %s/%s is deleted without its parts: %s", bucket, key, e)
            listed = []
        for part in listed:
            if part.startswith(("datasets/", "out/")):
                storage.delete_object(bucket, part)
        parts.forget_one(bucket, key)
    storage.delete_object(bucket, key)
