"""Writing a datasource kept in parts (docs/specs/incremental-parts-write.md).

On files only: no database, no gateway. The keys are the gateway's, given by the caller; this
module never chooses one and never deletes an object. It says which objects the version it
wrote no longer needs, and the gateway queues them for deletion after its grace period.

APPEND adds a file of new rows to a datasource as one more part: the rows go in union with the
ones held, no old part is read or written, and the new manifest is written last.

DELETE AND INSERT adds a file of new rows the way the append does, after taking out of the
datasource every row whose KEY is among the new rows' keys (docs/specs/delete-insert.md): only
the parts that hold such a key are written again, each without those rows, by DuckDB on disk.

HIGHEST is the greatest value of a column among the rows a datasource holds: the cursor an
incremental refresh reads its source past. It is answered from the manifest, or from the
files' footers, and only when neither says it by a query on that one column.

COMPACT writes the parts of a datasource into the one Parquet file that holds the same rows.
DuckDB does it on disk: one statement, within the worker's memory budget, spilling to its
temporary directory past it, so the size of the table is never the size of the memory.
"""
from __future__ import annotations

import datetime as dt
import io
import logging
import math
import os
import shutil
import tempfile
from contextlib import contextmanager
from dataclasses import dataclass
from decimal import Decimal, localcontext
from typing import Any, Callable

import duckdb
import polars as pl
import pyarrow as pa
import pyarrow.parquet as pq

from app.core.config import get_settings
from app.engine import duckdb_budget, parts, rowcount, storage_direct
from app.engine.exceptions import EngineError, SourceNotFoundError

logger = logging.getLogger(__name__)


# DuckDB's own row group, the one a flow's output written by it has. DuckDB holds a row group
# in memory while it writes it, outside what it can spill: with the import's million rows a
# table of 85 MB could not be written within 64 MiB (measured), with this size it is.
ROW_GROUP_ROWS = 122_880
# the one part a run adds, inside the run's own folder
PART_NAME = "000000.parquet"


class CompactionError(EngineError):
    """A compaction that cannot be done, or whose file is not the datasource's rows."""


class AppendError(EngineError):
    """New rows that cannot be added: they are not the datasource's."""


class CursorError(EngineError):
    """A column that cannot be a cursor, or whose highest value cannot be said exactly."""


class DeleteInsertError(EngineError):
    """A key that cannot be one, or a part rewritten that is not the rows it should hold."""


def _qi(name: str) -> str:
    return '"' + str(name).replace('"', '""') + '"'


def _lit(value: str) -> str:
    return "'" + str(value).replace("'", "''") + "'"


# ── the files, their footers and DuckDB over them ─────────────────────────────────────────
def _columns(schema) -> list[dict[str, str]]:
    """dtypes as Polars strings, as an import says them (ingest/db_source.py)."""
    return [{"name": name, "dtype": str(dtype)} for name, dtype in schema.items()]


def _footer(storage, bucket: str, key: str, manifest_key: str | None = None):
    """A Parquet object's footer, with one request and no data: pyarrow's metadata (rows,
    statistics), the columns as Polars reads them, and the object's size. `manifest_key` is
    the list `key` is a part of, when it is one: a part that is gone is a broken datasource."""
    try:
        raw, size = rowcount.parquet_footer(storage, bucket, key)
    except ValueError as e:
        raise EngineError(f"This datasource's file ({key}) is not a Parquet file.") from e
    except Exception as e:  # noqa: BLE001 — told apart just below
        if parts.not_found(e):
            if manifest_key:
                raise parts.PartMissingError(manifest_key, key) from e
            raise SourceNotFoundError(bucket, key) from e
        raise
    # the footer is a Parquet file of its own to a reader that asks only for the schema
    return pq.read_metadata(pa.BufferReader(raw)), pl.scan_parquet(io.BytesIO(raw)).collect_schema(), size


def _local_parts(storage, bucket: str, keys: list[str], folder: str, manifest_key: str | None) -> list[str]:
    """The files downloaded, one each, for a storage DuckDB cannot read in place."""
    paths = []
    for i, key in enumerate(keys):
        path = os.path.join(folder, f"part-{i:06d}.parquet")
        try:
            storage.download_file(bucket, key, path)
        except Exception as e:  # noqa: BLE001 — told apart just below
            if parts.not_found(e):
                if manifest_key:
                    raise parts.PartMissingError(manifest_key, key) from e
                raise SourceNotFoundError(bucket, key) from e
            raise
        paths.append(path)
    return paths


@contextmanager
def _duckdb_over(storage, bucket: str, keys: list[str], folder: str, manifest_key: str | None = None):
    """A DuckDB connection with the engine's budget and its own spill directory in `folder`,
    and `keys` as the list a `read_parquet` takes: read in place on the real object storage,
    downloaded into `folder` otherwise (the tests use an in-memory storage)."""
    with _duckdb_sources(storage, bucket, keys, folder, manifest_key) as (con, sources):
        yield con, "[" + ", ".join(_lit(source) for source in sources) + "]"


@contextmanager
def _duckdb_sources(storage, bucket: str, keys: list[str], folder: str, manifest_key: str | None = None):
    """`_duckdb_over`, with each of `keys` as the one source DuckDB reads it from, in their order."""
    from app.utils import StorageService

    direct = isinstance(storage, StorageService) and storage_direct.duckdb_available()
    sources = storage_direct.duckdb_urls(bucket, keys) if direct else None
    if sources is None:
        direct = False
        sources = _local_parts(storage, bucket, keys, folder, manifest_key)
    spill = os.path.join(folder, "spill")
    os.makedirs(spill, exist_ok=True)
    con = duckdb.connect(":memory:")
    try:
        # one directory per connection, as every connection of the engine (duckdb_engine)
        con.execute(f"SET temp_directory = {_lit(spill)}")
        duckdb_budget.apply(con, remote=direct)
        if direct:
            storage_direct.duckdb_enable(con)
        try:
            con.execute("SET TimeZone = 'UTC'")
        except duckdb.Error:  # without the ICU extension DuckDB is in UTC anyway
            pass
        yield con, list(sources)
    finally:
        con.close()


# ── the cursor ────────────────────────────────────────────────────────────────────────────
_DIGITS = {"s": 0, "ms": 3, "us": 6, "ns": 9}
_EPOCH = dt.datetime(1970, 1, 1)
_UNSAID = object()  # a footer that does not say the greatest value of a row group


@dataclass(frozen=True)
class _Kind:
    """What a cursor column holds, and the form its value has in the manifest.

    integer: a JSON number. decimal: text, plain, with the digits of its scale ("12.50").
    date: "2026-01-31". timestamp: "2026-01-31 08:30:01.123456", with the digits of its unit
    (3, 6 or 9); `zone` says the column carries a time zone, and the value is then in UTC.
    text: itself.

    `whole` says the column is a floating-point one, taken as a cursor only while its highest
    value is a whole number a double holds exactly (some databases hand over an identifier
    with no declared precision as a double)."""
    name: str
    unit: str = ""
    scale: int = 0
    zone: bool = False
    whole: bool = False


def _kind(column: str, schema: pa.Schema) -> _Kind:
    if column not in schema.names:
        raise CursorError(f"The cursor column {column} is not one of this datasource's columns.")
    t = schema.field(column).type
    if pa.types.is_integer(t):
        return _Kind("integer")
    if pa.types.is_floating(t):
        return _Kind("integer", whole=True)
    if pa.types.is_decimal(t):
        return _Kind("decimal", scale=t.scale)
    if pa.types.is_date32(t):
        return _Kind("date")
    if pa.types.is_timestamp(t):
        return _Kind("timestamp", unit=t.unit, zone=t.tz is not None)
    if pa.types.is_string(t) or pa.types.is_large_string(t) or pa.types.is_string_view(t):
        return _Kind("text")
    raise CursorError(
        f"The column {column} cannot be a cursor: its type is {t}. A cursor is a number, a date, "
        "a timestamp or text."
    )


def _said(column: str, kind: _Kind, value) -> dict[str, Any]:
    """The cursor as the manifest keeps it. Nothing is lost between the files, the manifest
    and the query a refresh sends to the database: a number is a number, the rest is text in
    its plain form."""
    if kind.name == "integer":
        if kind.whole and not (math.isfinite(value) and value == int(value) and abs(value) < 2 ** 53):
            raise CursorError(
                f"The column {column} cannot be a cursor: it is a floating-point column and its highest value "
                f"({value}) is not a whole number it holds exactly."
            )
        said: Any = int(value)
    elif kind.name == "decimal":
        with localcontext() as exact:  # the default context rounds past 28 digits; a decimal holds up to 76
            exact.prec = 100
            said = format(Decimal(value).quantize(Decimal(1).scaleb(-kind.scale)), "f")
    elif kind.name == "date":
        said = (_EPOCH + dt.timedelta(days=int(value))).date().isoformat()
    elif kind.name == "timestamp":
        digits = _DIGITS[kind.unit]
        seconds, fraction = divmod(int(value), 10 ** digits)
        said = (_EPOCH + dt.timedelta(seconds=seconds)).strftime("%Y-%m-%d %H:%M:%S")
        if digits:
            said += f".{fraction:0{digits}d}"
    else:
        said = str(value)
    cursor = {"column": column, "kind": kind.name, "max": said}
    if kind.name == "timestamp":
        cursor["unit"] = kind.unit
        if kind.zone:
            cursor["zone"] = "UTC"
    return cursor


def _order(cursor: dict[str, Any]):
    """What two cursors of one column and kind are compared by. The text forms of a date and
    of a timestamp have a fixed width, so they order as the moments they say."""
    return Decimal(cursor["max"]) if cursor["kind"] == "decimal" else cursor["max"]


def _later(held: dict[str, Any] | None, new: dict[str, Any] | None) -> dict[str, Any] | None:
    if held is None or new is None:
        return new if held is None else held
    comparable = all(held.get(member) == new.get(member) for member in ("kind", "unit", "zone"))
    if not comparable:  # the columns were found equal: this is this module's fault, never a refresh's
        raise CursorError(f"The cursor column {new['column']} does not hold the same kind of value in the new rows.")
    return new if _order(new) > _order(held) else held


def _from_statistics(meta, column: str, kind: _Kind):
    """The greatest value of `column` as the footer's row groups say it, None when every value
    is NULL, `_UNSAID` when a row group does not say it (then it is asked with a query)."""
    if kind.name == "text":
        return _UNSAID  # a writer may cut a long text short in the statistics
    if kind.whole:
        return _UNSAID  # a footer leaves the NaN values out, and a column that holds one is no cursor
    index = next((i for i in range(meta.num_columns) if meta.schema.column(i).path == column), None)
    if index is None:
        return _UNSAID
    best = None
    for group in range(meta.num_row_groups):
        chunk = meta.row_group(group).column(index)
        if not chunk.num_values:
            continue
        stats = chunk.statistics
        if stats is None or not stats.has_min_max:
            if stats is not None and stats.has_null_count and stats.null_count == chunk.num_values:
                continue  # every value of the row group is NULL
            return _UNSAID
        # a date and a timestamp as the file stores them (days, or the unit's count since
        # 1970): no value passes through a type that would round it
        value = stats.max if kind.name in ("integer", "decimal") else stats.max_raw
        wanted = Decimal if kind.name == "decimal" else int
        if not isinstance(value, wanted) or isinstance(value, bool):
            return _UNSAID
        best = value if best is None or value > best else best
    return best


def _by_query(storage, bucket: str, keys: list[str], manifest_key: str | None, column: str, kind: _Kind):
    """The greatest value of `column` read from the files: that one column, by DuckDB."""
    if kind.name == "timestamp" and kind.zone and kind.unit == "ns":
        # DuckDB keeps a timestamp with a time zone to the microsecond: the value would be cut
        raise CursorError(f"The highest value of the cursor column {column} cannot be read exactly from this datasource's files.")
    folder = tempfile.mkdtemp(prefix="cursor-")
    try:
        with _duckdb_over(storage, bucket, keys, folder, manifest_key) as (con, files):
            result = con.sql(f"SELECT max({_qi(column)}) AS m FROM read_parquet({files})").to_arrow_table()
    finally:
        shutil.rmtree(folder, ignore_errors=True)
    scalar = result.column(0)[0]
    if not scalar.is_valid:
        return None
    if kind.name in ("date", "timestamp"):
        value = scalar.value
        if kind.name == "timestamp":
            # DuckDB reads milliseconds as microseconds: back to the column's own unit, exactly
            read_in = _DIGITS[result.schema.field(0).type.unit]
            if read_in > _DIGITS[kind.unit]:
                value //= 10 ** (read_in - _DIGITS[kind.unit])
            elif read_in < _DIGITS[kind.unit]:
                value *= 10 ** (_DIGITS[kind.unit] - read_in)
        return value
    return scalar.as_py()


def _highest_of(storage, bucket: str, keys: list[str], manifest_key: str | None, column: str) -> dict[str, Any] | None:
    best, kind = None, None
    for key in keys:
        meta, _, _ = _footer(storage, bucket, key, manifest_key)
        kind = _kind(column, meta.schema.to_arrow_schema())
        value = _from_statistics(meta, column, kind)
        if value is _UNSAID:
            best = _by_query(storage, bucket, keys, manifest_key, column, kind)
            break
        best = value if best is None or (value is not None and value > best) else best
    return None if best is None or kind is None else _said(column, kind, best)


def _highest_of_file(path: str, column: str) -> dict[str, Any] | None:
    """`highest` of a file on the worker's disk (the new rows of a refresh)."""
    meta = pq.read_metadata(path)
    kind = _kind(column, meta.schema.to_arrow_schema())
    value = _from_statistics(meta, column, kind)
    if value is _UNSAID:
        greatest = pl.col(column).nan_max() if kind.whole else pl.col(column).max()  # NaN the greatest, as DuckDB
        result = pl.scan_parquet(path).select(greatest).collect(engine="streaming").to_arrow()
        scalar = result.column(0)[0]
        if not scalar.is_valid:
            return None
        value = scalar.value if kind.name in ("date", "timestamp") else scalar.as_py()
    return None if value is None else _said(column, kind, value)


@parts.said_when_a_part_is_gone
def highest(storage, bucket: str, key: str, column: str) -> dict[str, Any] | None:
    """The cursor of the datasource at `bucket/key`: the greatest value of `column` among the
    rows it holds, as the manifest keeps it (`column`, `kind`, `max`); None when it holds no
    row or every value of the column is NULL.

    From the manifest when it keeps the cursor of that column; otherwise from the files'
    footers, one request a file; otherwise, when a footer does not say it, by a query that
    reads that one column. A column that is not a whole number, a decimal, a date, a timestamp
    or text is refused."""
    if not parts.is_manifest(key):
        return _highest_of(storage, bucket, [key], None, column)
    manifest = parts.load(storage, bucket, key)
    kept = manifest.cursor
    if kept and kept.get("column") == column and "kind" in kept and "max" in kept:
        return dict(kept)
    return _highest_of(storage, bucket, manifest.keys, key, column)


def arrow_schema_of(storage, bucket: str, key: str) -> pa.Schema:
    """The columns of the datasource at `bucket/key` as its files hold them (Arrow's types),
    from one footer: the one file's, or the newest part's."""
    if not parts.is_manifest(key):
        return _footer(storage, bucket, key)[0].schema.to_arrow_schema()
    newest = parts.load(storage, bucket, key).keys[-1]
    return _footer(storage, bucket, newest, key)[0].schema.to_arrow_schema()


# ── append ────────────────────────────────────────────────────────────────────────────────
def _differences(held: list[dict[str, Any]], new: list[dict[str, Any]]) -> list[str]:
    """How the columns of the new rows are not the datasource's, said by name."""
    had = {column["name"]: str(column.get("dtype")) for column in held}
    has = {column["name"]: str(column.get("dtype")) for column in new}
    added = [name for name in has if name not in had]
    removed = [name for name in had if name not in has]
    changed = [f"{name} ({had[name]} → {has[name]})" for name in had if name in has and had[name] != has[name]]
    said = []
    if added:
        said.append("added: " + ", ".join(added))
    if removed:
        said.append("removed: " + ", ".join(removed))
    if changed:
        said.append("changed type: " + ", ".join(changed))
    if not said and list(had) != list(has):
        said.append("in another order: " + ", ".join(has))
    return said


def part_key_of(manifest_key: str) -> str:
    """Where the part a run adds goes: in the folder named after the run's manifest."""
    return manifest_key[: -len(parts.MANIFEST_SUFFIX)] + "/" + PART_NAME


def _parts_held(storage, bucket: str, key: str, new: list[dict[str, Any]], part_key: str, remedy: str) -> list[parts.Part]:
    """The parts the datasource at `bucket/key` is made of now (one, when it is one file; none,
    when there is no datasource yet and `key` is empty), once the new rows' columns are found
    to be its own and one more part is found to fit. Nothing is written.

    Of an old file only a footer is read: the one file's, when it becomes the first part."""
    in_parts = parts.is_manifest(key)
    if not key:
        return []
    if in_parts:
        manifest = parts.load(storage, bucket, key)
        listed = list(manifest.parts)
        held = [{"name": column["name"], "dtype": column.get("dtype")} for column in manifest.columns]
    else:
        meta, schema, size = _footer(storage, bucket, key)
        listed = [parts.Part(key, meta.num_rows, size)]
        held = _columns(schema)
    said = _differences(held, new)
    if said and in_parts:
        # the list keeps the types as they were written when it was made: the newest part's
        # own footer is what the files hold (one request, only on the way to a refusal)
        _, schema, _ = _footer(storage, bucket, listed[-1].key, key)
        said = _differences(_columns(schema), new)
    if said:
        raise AppendError(f"The new rows do not have this datasource's columns ({'; '.join(said)}): nothing was added. {remedy}")
    if part_key in (part.key for part in listed):
        raise ValueError(f"the new part's key is one of the parts: {part_key}")
    ceiling = parts.max_parts()
    if len(listed) + 1 > ceiling:
        raise parts.TooManyPartsError(len(listed) + 1, ceiling)
    return listed


@parts.said_when_a_part_is_gone
def append(storage, bucket: str, key: str, rows_path: str, manifest_key: str,
           cursor_column: str | None = None) -> dict[str, Any]:
    """The rows of the Parquet file at `rows_path` added to the datasource at `bucket/key`, as
    one more part. The next version is the manifest written at `bucket/manifest_key`.

    The rows go in union with the ones held: no key, no row replaced, no old file read or
    written (a datasource that is one file becomes the first part as it is). The new file must
    have the datasource's columns, the same names in the same order with the same types;
    otherwise nothing is added and the sentence names what changed. With no rows nothing is
    written at all (`appended` is False and the key is the one given). The manifest is written
    last: a run that dies before leaves the datasource exactly as it was.

    The answer: `appended`, the `key` the datasource is at now, the `rows` it holds and the
    `rows_added`, its `columns`, the number of `parts`, the `cursor` (the highest value of
    `cursor_column` among all the rows, when one is asked for) and `dropped`, the objects
    nobody needs once the datasource points at the manifest (the previous manifest)."""
    if not parts.is_manifest(manifest_key):
        raise ValueError(f"not a manifest's key: {manifest_key}")
    if manifest_key == key:
        raise ValueError(f"the new manifest's key is the datasource's own: {key}")
    added = pq.read_metadata(rows_path).num_rows
    if not added:
        return {"appended": False, "key": key, "rows_added": 0, "dropped": []}
    new = _columns(pl.scan_parquet(rows_path).collect_schema())
    part_key = part_key_of(manifest_key)
    listed = _parts_held(storage, bucket, key, new, part_key,
                         "Run a sync to read the source again with the columns it has now.")
    in_parts = parts.is_manifest(key)
    cursor = None
    if cursor_column:
        cursor = _later(highest(storage, bucket, key, cursor_column), _highest_of_file(rows_path, cursor_column))
    listed.append(parts.Part(part_key, added, os.path.getsize(rows_path)))
    # a list a reader would refuse is refused here, before the part is uploaded
    parts.document(manifest_key, listed, new, cursor)

    storage.create_bucket(bucket)
    storage.upload_file(rows_path, bucket, part_key)
    manifest = parts.write(storage, bucket, manifest_key, listed, new, cursor)
    logger.info("appended %d rows to %s: %d parts → %s", added, key, len(listed), manifest_key)
    return {
        "appended": True,
        "key": manifest_key,
        "rows": manifest.rows,
        "rows_added": added,
        "columns": new,
        "parts": len(listed),
        "cursor": cursor,
        "dropped": [key] if in_parts else [],
    }


@parts.said_when_a_part_is_gone
def append_part(storage, bucket: str, key: str, part_key: str, manifest_key: str) -> dict[str, Any]:
    """The Parquet file ALREADY IN THE STORAGE at `bucket/part_key` added to the datasource at
    `bucket/key`, as one more part: `append`'s twin for a file somebody else uploaded (a
    consumer of a stream, which holds no credential of the storage and puts its batch there
    with a link; docs/specs/stream-part-append.md). The next version is the list written at
    `bucket/manifest_key`, whose part `part_key` must be.

    `key` may be empty: there is no datasource yet, and the part makes it (a list of one part).
    Of the part only the footer is read, whatever its size: its rows, its columns, its bytes.
    A part of no rows is refused. The answer is `append`'s, without a cursor."""
    if not parts.is_manifest(manifest_key):
        raise ValueError(f"not a manifest's key: {manifest_key}")
    if manifest_key == key:
        raise ValueError(f"the new manifest's key is the datasource's own: {key}")
    if part_key != part_key_of(manifest_key):
        raise ValueError(f"not the part of {manifest_key}: {part_key}")
    try:
        meta, schema, size = _footer(storage, bucket, part_key)
    except SourceNotFoundError as e:
        raise AppendError(f"The part to add ({part_key}) is not in the storage: nothing was added.") from e
    if not meta.num_rows:
        raise AppendError(f"The part to add ({part_key}) holds no rows: nothing was added.")
    new = _columns(schema)
    listed = _parts_held(storage, bucket, key, new, part_key,
                         "The rows a consumer writes must have the columns its datasource has.")
    listed.append(parts.Part(part_key, meta.num_rows, size))
    manifest = parts.write(storage, bucket, manifest_key, listed, new)
    logger.info("added the part %s to %s: %d parts → %s", part_key, key or "a new datasource", len(listed), manifest_key)
    return {
        "appended": True,
        "key": manifest_key,
        "rows": manifest.rows,
        "rows_added": meta.num_rows,
        "columns": new,
        "parts": len(listed),
        "cursor": None,
        "dropped": [key] if parts.is_manifest(key) else [],
    }


# ── delete and insert ─────────────────────────────────────────────────────────────────────
MAX_KEYS = 20  # as a database Output's and the files' «append by key»
REWRITTEN_NAME = "rewritten-{:06d}.parquet"  # a part written again, inside the run's own folder


def checked_keys(keys, schema: pa.Schema) -> list[str]:
    """The key's columns, each once, in their order; refused with a sentence when they cannot be
    a key of rows of `schema`: none, more than 20, one that is no column, or a floating-point
    number, a list, a struct or a map, which are never compared exactly."""
    picked = [str(k).strip() for k in keys or () if k and str(k).strip()]
    if not picked:
        raise DeleteInsertError("«Delete and insert» needs the key's columns.")
    if len(picked) > MAX_KEYS:
        raise DeleteInsertError(f"A key has at most {MAX_KEYS} columns, this one has {len(picked)}.")
    repeated = sorted({k for k in picked if picked.count(k) > 1})
    if repeated:
        raise DeleteInsertError(f"The key names {', '.join(repeated)} more than once.")
    types = {f.name: (f.type.value_type if pa.types.is_dictionary(f.type) else f.type) for f in schema}
    missing = [k for k in picked if k not in types]
    if missing:
        raise DeleteInsertError(f"The key's column(s) {', '.join(missing)} are not columns of the new rows.")
    unfit = [k for k in picked if pa.types.is_floating(types[k]) or pa.types.is_nested(types[k])]
    if unfit:
        raise DeleteInsertError(
            f"{', '.join(unfit)} cannot be part of a key: a floating-point number, a list, a struct or a map "
            "is never compared exactly."
        )
    return picked


def _rewritten_key(manifest_key: str, i: int) -> str:
    return manifest_key[: -len(parts.MANIFEST_SUFFIX)] + "/" + REWRITTEN_NAME.format(i)


@parts.said_when_a_part_is_gone
def delete_insert(storage, bucket: str, key: str, rows_path: str, manifest_key: str, keys,
                  cursor_column: str | None = None) -> dict[str, Any]:
    return _delete_insert(storage, bucket, key, rows_path, manifest_key, keys, cursor_column, upload_rows=True)


@parts.said_when_a_part_is_gone
def delete_insert_part(storage, bucket: str, key: str, part_key: str, manifest_key: str, keys) -> dict[str, Any]:
    """`delete_insert`'s twin for new rows ALREADY IN THE STORAGE at `bucket/part_key`, the part
    of `manifest_key` (a flow's output, written there by the run: docs/specs/delete-insert.md,
    `flow-output-modes`). The part is downloaded to be read, and is not uploaded again."""
    if part_key != part_key_of(manifest_key):
        raise ValueError(f"not the part of {manifest_key}: {part_key}")
    folder = tempfile.mkdtemp(prefix="delete-insert-rows-")
    try:
        local = os.path.join(folder, "rows.parquet")
        try:
            storage.download_file(bucket, part_key, local)
        except Exception as e:  # noqa: BLE001 — told apart just below
            if parts.not_found(e):
                raise AppendError(f"The rows to add ({part_key}) are not in the storage: nothing was added.") from e
            raise
        return _delete_insert(storage, bucket, key, local, manifest_key, keys, None, upload_rows=False)
    finally:
        shutil.rmtree(folder, ignore_errors=True)


def _delete_insert(storage, bucket: str, key: str, rows_path: str, manifest_key: str, keys,
                   cursor_column: str | None, upload_rows: bool) -> dict[str, Any]:
    """The rows of the Parquet file at `rows_path` put into the datasource at `bucket/key` by
    delete and insert on `keys`: every row held whose key is among the new rows' keys leaves the
    datasource, then the new rows are added as one more part. A NULL in a key matches a NULL;
    keys that come on more than one new row are all kept (`duplicate_keys` counts them). The
    next version is the manifest written at `bucket/manifest_key`, last.

    Only the parts holding such a key are written again, into the run's folder, each without
    those rows (a part left with no rows leaves the list); a part that holds none is not read
    past its key columns. The new rows must have the datasource's columns, as for `append`; with
    no rows nothing is written. `key` may be empty: there is no datasource yet, and the new rows
    make it (a list of one part).

    The answer is `append`'s, plus `rows_deleted`, `parts_rewritten` and `duplicate_keys`;
    `dropped` names the previous manifest and every object a part was rewritten from."""
    if not parts.is_manifest(manifest_key):
        raise ValueError(f"not a manifest's key: {manifest_key}")
    if manifest_key == key:
        raise ValueError(f"the new manifest's key is the datasource's own: {key}")
    meta = pq.read_metadata(rows_path)
    added = meta.num_rows
    if not added:
        return {"appended": False, "key": key, "rows_added": 0, "rows_deleted": 0, "parts_rewritten": 0,
                "duplicate_keys": 0, "dropped": []}
    picked = checked_keys(keys, meta.schema.to_arrow_schema())
    new = _columns(pl.scan_parquet(rows_path).collect_schema())
    part_key = part_key_of(manifest_key)
    listed = _parts_held(storage, bucket, key, new, part_key,
                         "Run a sync to read the source again with the columns it has now.")
    in_parts = parts.is_manifest(key)
    cursor = None
    if cursor_column:
        cursor = _later(highest(storage, bucket, key, cursor_column), _highest_of_file(rows_path, cursor_column))

    settings = get_settings()
    row_group = max(1, min(settings.ingest.parquet_row_group_rows, ROW_GROUP_ROWS))
    quoted = [_qi(k) for k in picked]
    match = " AND ".join(f"p.{k} IS NOT DISTINCT FROM n.{k}" for k in quoted)
    kept: list[parts.Part] = []
    rewritten: list[tuple[str, str]] = []  # (local file, its key)
    dropped: list[str] = [key] if in_parts else []
    deleted = 0
    folder = tempfile.mkdtemp(prefix="delete-insert-")
    try:
        with _duckdb_sources(storage, bucket, [part.key for part in listed], folder, key if in_parts else None) as (con, sources):
            # the new rows' keys, each once, held by DuckDB (spilled past its budget)
            con.execute(f"CREATE TEMP TABLE new_keys AS SELECT DISTINCT {', '.join(quoted)} FROM read_parquet({_lit(rows_path)})")
            repeated = con.execute(
                f"SELECT count(*) FROM (SELECT 1 FROM read_parquet({_lit(rows_path)}) GROUP BY {', '.join(quoted)} "
                "HAVING count(*) > 1)"
            ).fetchone()[0]
            for i, (part, source) in enumerate(zip(listed, sources)):
                hit = con.execute(
                    f"SELECT count(*) FROM read_parquet({_lit(source)}) p SEMI JOIN new_keys n ON {match}"
                ).fetchone()[0]
                if not hit:
                    kept.append(part)
                    continue
                deleted += hit
                dropped.append(part.key)
                if hit == part.rows:  # every row of the part goes: the part leaves the list
                    continue
                _, held, _ = _footer(storage, bucket, part.key, key if in_parts else None)
                out = os.path.join(folder, f"rewritten-{i:06d}.parquet")
                con.execute(
                    f"COPY (SELECT *{_kept_as_they_are(held)} FROM (SELECT p.* FROM read_parquet({_lit(source)}) p "
                    f"ANTI JOIN new_keys n ON {match})) TO {_lit(out)} "
                    f"(FORMAT parquet, COMPRESSION zstd, ROW_GROUP_SIZE {row_group})"
                )
                written = pq.read_metadata(out).num_rows
                if written != part.rows - hit:
                    raise DeleteInsertError(
                        f"A part rewritten without the keys that arrived holds {written} rows instead of "
                        f"{part.rows - hit}: nothing was changed. Run a sync to build the datasource again."
                    )
                schema = pl.scan_parquet(out).collect_schema()
                retyped = [f"{name} ({held[name]} would become {dtype})" for name, dtype in schema.items()
                           if name in held and held[name] != dtype]
                if list(schema.names()) != list(held.names()) or retyped:
                    raise DeleteInsertError(
                        "This datasource cannot take a delete and insert: a part written again would not keep "
                        f"{', '.join(retyped) or 'its columns'}. Nothing was changed. Cast the column to another type "
                        "in the source or the flow, or write this datasource with «Replace» or «Append»."
                    )
                rewritten_key = _rewritten_key(manifest_key, i)
                kept.append(parts.Part(rewritten_key, written, os.path.getsize(out)))
                rewritten.append((out, rewritten_key))

        kept.append(parts.Part(part_key, added, os.path.getsize(rows_path)))
        # a list a reader would refuse is refused here, before anything is uploaded
        parts.document(manifest_key, kept, new, cursor)
        storage.create_bucket(bucket)
        for path, rewritten_key in rewritten:
            storage.upload_file(path, bucket, rewritten_key)
        if upload_rows:
            storage.upload_file(rows_path, bucket, part_key)
        manifest = parts.write(storage, bucket, manifest_key, kept, new, cursor)
    finally:
        shutil.rmtree(folder, ignore_errors=True)

    touched = len(dropped) - (1 if in_parts else 0)  # rewritten, or left with no rows
    logger.info("delete and insert into %s on %s: %d rows deleted from %d parts, %d added → %s",
                key or "a new datasource", picked, deleted, touched, added, manifest_key)
    return {
        "appended": True,
        "key": manifest_key,
        "rows": manifest.rows,
        "rows_added": added,
        "rows_deleted": deleted,
        "parts_rewritten": touched,
        "duplicate_keys": int(repeated),
        "columns": new,
        "parts": len(kept),
        "cursor": cursor,
        "dropped": dropped,
        # what this call uploaded, for whoever must take it back when the version is not taken
        "written": [k for _, k in rewritten] + [part_key, manifest_key],
    }


# ── a flow's output published into its datasource ─────────────────────────────────────────
PUBLISH_MODES = ("append", "delete_insert")


def publish_part(storage, bucket: str, key: str, part_key: str, manifest_key: str, mode: str, keys=(),
                 compact_to: str | None = None, sort_keys=()) -> dict[str, Any]:
    """A flow's output, written by its run at `bucket/part_key` (the part of `manifest_key`),
    put into the datasource at `bucket/key` by `mode`: `append` (one more part) or
    `delete_insert` on `keys` (docs/specs/delete-insert.md, `flow-output-modes`). With
    `compact_to` the new version is then compacted into that one file, sorted by `sort_keys`.

    An output of no rows changes nothing (`appended` is False and the key is `key`). The answer:
    `mode`, `appended`, `base_key` (the version the rows went into: the gateway moves the
    datasource only if it still points there), the `key` the datasource is at now, its `rows`,
    `columns` and `parts`, the `rows_added` (and with delete_insert `rows_deleted` and
    `duplicate_keys`), `compacted`, and `dropped`: every object nobody needs once the datasource
    points at `key`, the new list itself when it was compacted."""
    if mode not in PUBLISH_MODES:
        raise ValueError(f"not a way of publishing into parts: {mode}")
    meta, _, _ = _footer(storage, bucket, part_key)
    said: dict[str, Any] = {"mode": mode, "base_key": key, "compacted": False}
    if not meta.num_rows:
        return {**said, "appended": False, "key": key, "rows_added": 0, "dropped": []}
    if mode == "append":
        result = append_part(storage, bucket, key, part_key, manifest_key)
        said["written"] = [part_key, manifest_key]
    else:
        result = delete_insert_part(storage, bucket, key, part_key, manifest_key, keys)
        said["written"] = list(result.get("written") or [])
    said.update({member: result[member] for member in ("appended", "key", "rows", "rows_added", "columns", "parts", "dropped")
                 if member in result})
    for member in ("rows_deleted", "parts_rewritten", "duplicate_keys"):
        if member in result:
            said[member] = result[member]
    if compact_to:
        compacted = compact(storage, bucket, result["key"], compact_to, sort_keys)
        said.update({"key": compacted["key"], "rows": compacted["rows"], "columns": compacted["columns"], "parts": 1,
                     "compacted": True})
        said["written"].append(compacted["key"])
        said["dropped"] = list(dict.fromkeys([*said["dropped"], *compacted["dropped"]]))
    return said


# ── compact ───────────────────────────────────────────────────────────────────────────────
def _sort_keys(sort_keys, columns: list[str]) -> list[str]:
    """The datasource's sort keys, each once, in their order; refused when one is no column."""
    keys: list[str] = []
    for key in sort_keys or ():
        key = (key or "").strip()
        if key and key not in keys:
            keys.append(key)
    unknown = [key for key in keys if key not in columns]
    if unknown:
        named = ", ".join(unknown)
        raise CompactionError(
            f"This datasource cannot be compacted: its sort key {named} is not one of its columns."
            if len(unknown) == 1 else
            f"This datasource cannot be compacted: its sort keys {named} are not among its columns."
        )
    return keys


def _kept_as_they_are(held) -> str:
    """The columns DuckDB would not write back with the type the parts have, each cast to it
    where DuckDB has the type: a timestamp to the millisecond, which it reads (and would
    write) to the microsecond."""
    casts = [f"CAST({_qi(name)} AS TIMESTAMP_MS) AS {_qi(name)}" for name, dtype in held.items()
             if dtype == pl.Datetime("ms", None)]
    return f" REPLACE ({', '.join(casts)})" if casts else ""


@parts.said_when_a_part_is_gone
def compact(storage, bucket: str, key: str, file_key: str, sort_keys=(),
            progress: Callable[..., None] | None = None) -> dict[str, Any]:
    """The datasource at `bucket/key` as ONE Parquet file at `bucket/file_key`.

    The rows are sorted by `sort_keys` (the datasource's own: ascending, NULLs last) when there
    are any; otherwise they keep the order of the parts and, inside a part, their own. A
    datasource that is one file already is left as it is (`compacted` is False and nothing is
    written). The file is uploaded only when it holds exactly the rows the manifest counts, in
    the columns the parts have, each of the type it has in them.

    The answer: `compacted`, the `key` the datasource is at now, its `rows` and `columns`, the
    number of `parts` it had, and `dropped`, the objects nobody needs once the datasource
    points at the file (the manifest and every part)."""
    advances = progress or (lambda *a, **k: None)
    if not parts.is_manifest(key):
        return {"compacted": False, "key": key, "parts": 1, "dropped": []}
    if parts.is_manifest(file_key) or not file_key.endswith(".parquet"):
        raise ValueError(f"not a Parquet file's key: {file_key}")

    manifest = parts.load(storage, bucket, key)
    if file_key in manifest.keys:  # the file would be written over a part, and then dropped with it
        raise ValueError(f"the file's key is one of the parts: {file_key}")
    names = [column["name"] for column in manifest.columns]
    keys = _sort_keys(sort_keys, names)
    settings = get_settings()
    row_group = max(1, min(settings.ingest.parquet_row_group_rows, ROW_GROUP_ROWS))
    # the types the rows have are the files' own: the newest part's footer says them
    _, held, _ = _footer(storage, bucket, manifest.keys[-1], key)

    folder = tempfile.mkdtemp(prefix="compact-")
    try:
        advances("reading", rows=manifest.rows)
        out = os.path.join(folder, "compacted.parquet")
        with _duckdb_over(storage, bucket, manifest.keys, folder, key) as (con, files):
            # with no sort keys the order of the rows is the order they are read in; with sort
            # keys the statement says the order, and DuckDB needs less memory when it need not
            # remember the one it read
            con.execute(f"SET preserve_insertion_order = {'false' if keys else 'true'}")
            order = " ORDER BY " + ", ".join(f"{_qi(k)} ASC NULLS LAST" for k in keys) if keys else ""
            con.execute(
                f"COPY (SELECT *{_kept_as_they_are(held)} FROM read_parquet({files}){order}) TO {_lit(out)} "
                f"(FORMAT parquet, COMPRESSION zstd, ROW_GROUP_SIZE {row_group})"
            )

        written = pq.read_metadata(out).num_rows
        if written != manifest.rows:
            raise CompactionError(
                f"The compaction wrote {written} rows and this datasource holds {manifest.rows}: "
                "nothing was changed. Run a sync to build it again."
            )
        schema = pl.scan_parquet(out).collect_schema()
        columns = _columns(schema)
        # DuckDB reads a list of files with the columns of the first: a part with other columns
        # would lose them without a word
        if list(schema.names()) != names:
            raise CompactionError(
                "The compaction wrote other columns than this datasource has "
                f"({', '.join(schema.names())} instead of {', '.join(names)}): nothing was changed. "
                "Run a sync to build it again."
            )
        # a type DuckDB does not have comes back as another one (a categorical as text, a
        # duration as a number): the next rows added would no longer be the datasource's
        retyped = [f"{name} ({held[name]} would become {dtype})" for name, dtype in schema.items()
                   if name in held and held[name] != dtype]
        if retyped:
            raise CompactionError(
                "This datasource cannot be compacted: the compaction cannot keep the type of "
                f"{', '.join(retyped)}. Nothing was changed. A sync writes it as one file again."
            )

        advances("saving", rows=written)
        storage.create_bucket(bucket)
        storage.upload_file(out, bucket, file_key)
    finally:
        shutil.rmtree(folder, ignore_errors=True)

    logger.info("compacted %s: %d parts, %d rows → %s", key, len(manifest.parts), written, file_key)
    return {
        "compacted": True,
        "key": file_key,
        "rows": written,
        "columns": columns,
        "parts": len(manifest.parts),
        "sorted_by": keys,
        "dropped": [key, *manifest.keys],
    }


# ── a stream's small parts merged (docs/specs/stream-compaction.md) ───────────────────────
class PartsMovedError(EngineError):
    """The parts a merge replaces are no longer a run of the datasource's list."""


def tail_to_merge(manifest: parts.Manifest, below_bytes: int, at_least: int, ceiling: int) -> list[parts.Part]:
    """The parts a merge takes: the trailing run of parts each under `below_bytes`, when there
    are at least `at_least` of them; near the ceiling (within `at_least` of it) the last
    `at_least` parts whatever their size, so that there is always a way on. [] when nothing."""
    listed = list(manifest.parts)
    at_least = max(2, at_least)
    run: list[parts.Part] = []
    for part in reversed(listed):
        if part.bytes >= below_bytes:
            break
        run.append(part)
    run.reverse()
    if len(run) >= at_least:
        return run
    # a ceiling lower than `at_least` (Administration → Settings) still leaves a way on
    last = max(2, min(at_least, ceiling))
    if len(listed) >= last and len(listed) > ceiling - at_least:
        return listed[-last:]
    return []


@parts.said_when_a_part_is_gone
def merge_tail(storage, bucket: str, key: str, part_key: str, below_bytes: int, at_least: int) -> dict[str, Any]:
    """The newest small parts of the datasource at `bucket/key` (a list of parts) merged into
    ONE file at `bucket/part_key`, in their order, with their rows and types; the datasource is
    not touched: `replace_parts` puts the file in their place, in the datasource's line. The
    answer: `merged` False when there is nothing to merge; otherwise the keys `replaced`, the
    new `part` ({key, rows, bytes}) and the `columns`."""
    if not parts.is_manifest(key):
        return {"merged": False}
    if parts.is_manifest(part_key) or not part_key.endswith(".parquet"):
        raise ValueError(f"not a part's key: {part_key}")
    if not part_key.startswith(key.rsplit("/", 1)[0] + "/"):
        raise ValueError(f"the merged part is not in the datasource's folder: {part_key}")
    manifest = parts.load(storage, bucket, key)
    chosen = tail_to_merge(manifest, below_bytes, at_least, parts.max_parts())
    if not chosen:
        return {"merged": False}
    keys = [part.key for part in chosen]
    if part_key in manifest.keys:
        raise ValueError(f"the merged part's key is one of the parts: {part_key}")
    expected = sum(part.rows for part in chosen)
    names = [column["name"] for column in manifest.columns]
    row_group = max(1, min(get_settings().ingest.parquet_row_group_rows, ROW_GROUP_ROWS))
    _, held, _ = _footer(storage, bucket, keys[-1], key)
    folder = tempfile.mkdtemp(prefix="merge-")
    try:
        out = os.path.join(folder, "merged.parquet")
        with _duckdb_over(storage, bucket, keys, folder, key) as (con, files):
            con.execute("SET preserve_insertion_order = true")
            con.execute(
                f"COPY (SELECT *{_kept_as_they_are(held)} FROM read_parquet({files})) TO {_lit(out)} "
                f"(FORMAT parquet, COMPRESSION zstd, ROW_GROUP_SIZE {row_group})"
            )
        written = pq.read_metadata(out).num_rows
        if written != expected:
            raise CompactionError(f"The merge wrote {written} rows and its parts hold {expected}: nothing was changed.")
        schema = pl.scan_parquet(out).collect_schema()
        if list(schema.names()) != names:
            raise CompactionError("The merge wrote other columns than this datasource has: nothing was changed.")
        retyped = [name for name, dtype in schema.items() if name in held and held[name] != dtype]
        if retyped:
            raise CompactionError(f"The merge cannot keep the type of {', '.join(retyped)}: nothing was changed.")
        size = os.path.getsize(out)
        storage.upload_file(out, bucket, part_key)
    finally:
        shutil.rmtree(folder, ignore_errors=True)
    logger.info("merged %d parts of %s (%d rows) → %s", len(keys), key, written, part_key)
    return {"merged": True, "replaced": keys, "part": {"key": part_key, "rows": written, "bytes": size},
            "columns": _columns(schema)}


def replace_parts(storage, bucket: str, key: str, replaced: list[str], part: dict[str, Any],
                  manifest_key: str) -> dict[str, Any]:
    """The list of the datasource at `bucket/key` written again at `bucket/manifest_key` with
    the run of parts `replaced` taken out and `part` in its place: only the list is read and
    written. PartsMovedError when `replaced` is not a run of the list now (a compaction, or
    another merge, changed it): nothing is written."""
    if not parts.is_manifest(manifest_key) or manifest_key == key:
        raise ValueError(f"not a new manifest's key: {manifest_key}")
    if part.get("key") != part_key_of(manifest_key):
        raise ValueError(f"not the part of {manifest_key}: {part.get('key')}")
    if not parts.is_manifest(key) or len(replaced) < 2:
        raise PartsMovedError("The datasource is no longer the list of parts the merge read: nothing was changed.")
    manifest = parts.load(storage, bucket, key)
    keys = manifest.keys
    try:
        at = keys.index(replaced[0])
    except ValueError:
        raise PartsMovedError("The parts merged are no longer the datasource's: nothing was changed.") from None
    if keys[at:at + len(replaced)] != list(replaced):
        raise PartsMovedError("The parts merged are no longer a run of the datasource's list: nothing was changed.")
    rows = sum(p.rows for p in manifest.parts[at:at + len(replaced)])
    if int(part.get("rows", -1)) != rows:
        raise PartsMovedError(f"The merged part holds {part.get('rows')} rows and the parts it replaces {rows}: nothing was changed.")
    listed = [*manifest.parts[:at], parts.Part(part["key"], rows, int(part["bytes"])), *manifest.parts[at + len(replaced):]]
    written = parts.write(storage, bucket, manifest_key, listed, list(manifest.columns), manifest.cursor)
    logger.info("replaced %d parts of %s by %s → %s", len(replaced), key, part["key"], manifest_key)
    return {"key": manifest_key, "rows": written.rows, "parts": len(listed)}
