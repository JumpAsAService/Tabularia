"""Writing a datasource kept in parts (docs/specs/incremental-parts-write.md).

On files only: no database, no gateway. The keys are the gateway's, given by the caller; this
module never chooses one and never deletes an object. It says which objects the version it
wrote no longer needs, and the gateway queues them for deletion after its grace period.

COMPACT writes the parts of a datasource into the one Parquet file that holds the same rows.
DuckDB does it on disk: one statement, within the worker's memory budget, spilling to its
temporary directory past it, so the size of the table is never the size of the memory.
"""
from __future__ import annotations

import logging
import os
import shutil
import tempfile
from typing import Any, Callable

import duckdb
import polars as pl
import pyarrow.parquet as pq

from app.core.config import get_settings
from app.engine import duckdb_budget, parts, storage_direct
from app.engine.exceptions import EngineError

logger = logging.getLogger(__name__)


# DuckDB's own row group, the one a flow's output written by it has. DuckDB holds a row group
# in memory while it writes it, outside what it can spill: with the import's million rows a
# table of 85 MB could not be written within 64 MiB (measured), with this size it is.
ROW_GROUP_ROWS = 122_880


class CompactionError(EngineError):
    """A compaction that cannot be done, or whose file is not the datasource's rows."""


def _qi(name: str) -> str:
    return '"' + str(name).replace('"', '""') + '"'


def _lit(value: str) -> str:
    return "'" + str(value).replace("'", "''") + "'"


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


def _local_parts(storage, bucket: str, manifest: parts.Manifest, folder: str) -> list[str]:
    """The parts downloaded, one file each, for a storage DuckDB cannot read in place."""
    paths = []
    for i, part in enumerate(manifest.parts):
        path = os.path.join(folder, f"part-{i:06d}.parquet")
        try:
            storage.download_file(bucket, part.key, path)
        except Exception as e:  # noqa: BLE001 — told apart just below
            if parts.not_found(e):
                raise parts.PartMissingError(manifest.key, part.key) from e
            raise
        paths.append(path)
    return paths


@parts.said_when_a_part_is_gone
def compact(storage, bucket: str, key: str, file_key: str, sort_keys=(),
            progress: Callable[..., None] | None = None) -> dict[str, Any]:
    """The datasource at `bucket/key` as ONE Parquet file at `bucket/file_key`.

    The rows are sorted by `sort_keys` (the datasource's own: ascending, NULLs last) when there
    are any; otherwise they keep the order of the parts and, inside a part, their own. A
    datasource that is one file already is left as it is (`compacted` is False and nothing is
    written). The file is uploaded only when it holds exactly the rows the manifest counts.

    The answer: `compacted`, the `key` the datasource is at now, its `rows` and `columns`, the
    number of `parts` it had, and `dropped`, the objects nobody needs once the datasource
    points at the file (the manifest and every part)."""
    from app.utils import StorageService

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

    folder = tempfile.mkdtemp(prefix="compact-")
    try:
        advances("reading", rows=manifest.rows)
        # only the real object storage can be read in place (the tests use an in-memory one)
        direct = isinstance(storage, StorageService) and storage_direct.duckdb_available()
        sources = storage_direct.duckdb_urls(bucket, manifest.keys) if direct else None
        if sources is None:
            direct = False
            sources = _local_parts(storage, bucket, manifest, folder)

        out = os.path.join(folder, "compacted.parquet")
        spill = os.path.join(folder, "spill")
        os.mkdir(spill)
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
            # with no sort keys the order of the rows is the order they are read in; with sort
            # keys the statement says the order, and DuckDB needs less memory when it need not
            # remember the one it read
            con.execute(f"SET preserve_insertion_order = {'false' if keys else 'true'}")
            files = "[" + ", ".join(_lit(source) for source in sources) + "]"
            order = " ORDER BY " + ", ".join(f"{_qi(k)} ASC NULLS LAST" for k in keys) if keys else ""
            con.execute(
                f"COPY (SELECT * FROM read_parquet({files}){order}) TO {_lit(out)} "
                f"(FORMAT parquet, COMPRESSION zstd, ROW_GROUP_SIZE {row_group})"
            )
        finally:
            con.close()

        written = pq.read_metadata(out).num_rows
        if written != manifest.rows:
            raise CompactionError(
                f"The compaction wrote {written} rows and this datasource holds {manifest.rows}: "
                "nothing was changed. Run a sync to build it again."
            )
        # dtypes as Polars strings, as an import says them (ingest/db_source.py)
        schema = pl.scan_parquet(out).collect_schema()
        columns = [{"name": name, "dtype": str(dtype)} for name, dtype in schema.items()]
        # DuckDB reads a list of files with the columns of the first: a part with other columns
        # would lose them without a word
        if list(schema.names()) != names:
            raise CompactionError(
                "The compaction wrote other columns than this datasource has "
                f"({', '.join(schema.names())} instead of {', '.join(names)}): nothing was changed. "
                "Run a sync to build it again."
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
