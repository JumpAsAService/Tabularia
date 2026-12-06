"""The incremental refresh of a datasource read from a database
(docs/specs/incremental-db-incremental.md).

A refresh by append reads from the source only the rows whose cursor is past the highest one
the datasource holds, and adds them to it as one more part (engine/parts_write.py). The whole
refresh (ingest/db_source.py) is left as it is: this module is only called when the gateway
asks for an append.
"""
from __future__ import annotations

import logging
from typing import Any, Callable

from app.engine import parts_write, rowcount
from app.ingest.db_source import DbConnectionSpec, DbSourceError, DbSourceSpec, ingest_db_to_parquet

logger = logging.getLogger(__name__)

# a database orders text by its collation and the files by bytes: the two disagree
CURSOR_KINDS = ("integer", "decimal", "date", "timestamp")


def append_db_to_parts(
    conn: DbConnectionSpec,
    source: DbSourceSpec,
    bucket: str,
    key: str,
    manifest_key: str,
    cursor_column: str,
    storage=None,
    progress: Callable[..., None] | None = None,
    keys: list[str] | None = None,
) -> dict[str, Any]:
    """Adds to the datasource at `bucket/key` the rows of the source whose `cursor_column` is
    past the highest one it holds. The next version is the manifest at `manifest_key`; with no
    new rows nothing is written. The answer is `parts_write.append`'s.

    With `keys` (a refresh by delete and insert, docs/specs/delete-insert.md) the rows held
    whose key is among the new rows' keys are taken out first: `parts_write.delete_insert`'s
    answer. `keys` set and empty is refused: never an append in its place.

    A datasource that holds rows and no value of the cursor is refused: there is nothing to
    read past, and reading everything would add every row a second time."""
    if storage is None:
        from app.utils import get_storage_service

        storage = get_storage_service()
    cursor_column = (cursor_column or "").strip()
    if not cursor_column:
        raise DbSourceError("The incremental refresh has no cursor column")
    if keys is not None and not [k for k in keys if k and str(k).strip()]:
        raise DbSourceError("The refresh by delete and insert has no key: choose the key's columns on the datasource.")

    held = parts_write.highest(storage, bucket, key, cursor_column)
    if held is None:
        # an empty datasource is read whole; one that holds rows has only NULLs in the cursor
        rows = rowcount.parquet_rows(storage, bucket, key)
        if rows is None:
            raise DbSourceError("This datasource's file could not be read from the storage, so its rows could not be counted: "
                                "nothing was added. Run the refresh again.")
        if rows != 0:
            raise DbSourceError(
                f"The cursor column {cursor_column} holds no value in this datasource, so an incremental "
                "refresh has nothing to read past. Choose another cursor, or run a sync."
            )
    elif held["kind"] not in CURSOR_KINDS:
        raise DbSourceError(
            f"The column {cursor_column} cannot be the cursor of an incremental refresh: it holds {held['kind']}. "
            "Choose a number, a date or a timestamp."
        )
    logger.info("db-append %s@%s → %s past %s", conn.db_type, conn.host, manifest_key, held and held["max"])

    return ingest_db_to_parquet(
        conn=conn,
        source=source,
        bucket=bucket,
        key=manifest_key,
        storage=storage,
        progress=progress,
        past=held,
        held_types=parts_write.arrow_schema_of(storage, bucket, key),
        deliver=(lambda path, _rows: parts_write.append(storage, bucket, key, path, manifest_key, cursor_column))
        if keys is None else
        (lambda path, _rows: parts_write.delete_insert(storage, bucket, key, path, manifest_key, keys, cursor_column)),
    )
