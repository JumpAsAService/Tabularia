"""The one scenario of «delete and insert» every dialect is run through against a real database
(docs/specs/delete-insert.md): the files of each dialect give the connection and a way to read
the table back, this module the rows and what must come of them."""
from __future__ import annotations

import datetime as dt
import os
import tempfile
from decimal import Decimal
from typing import Callable

import pyarrow as pa
import pyarrow.parquet as pq
import pytest

from app.ingest.db_destination import DbDestinationError, DbDestinationSpec, write_parquet_to_db

SCHEMA = pa.schema([("id", pa.int64()), ("region", pa.string()), ("amount", pa.decimal128(10, 2)),
                    ("day", pa.date32())])
D1, D2 = dt.date(2026, 12, 1), dt.date(2026, 12, 2)

FIRST = {"id": [1, 2, 2, 3, 4], "region": ["n", "s", "s", None, "e"],
         "amount": [Decimal("1.00"), Decimal("2.00"), Decimal("3.00"), Decimal("4.00"), Decimal("5.00")],
         "day": [D1, D1, D1, D1, D1]}
# (2, s) twice and (3, NULL) once go; (5, w) comes twice; (1, n) and (4, e) stay
SECOND = {"id": [2, 3, 5, 5], "region": ["s", None, "w", "w"],
          "amount": [Decimal("20.00"), Decimal("30.00"), Decimal("50.00"), Decimal("51.00")], "day": [D2, D2, D2, D2]}
AFTER = [(1, "n", 1.0), (2, "s", 20.0), (3, None, 30.0), (4, "e", 5.0), (5, "w", 50.0), (5, "w", 51.0)]


def write(conn, storage, table: str, data: dict, keys, mode: str = "delete_insert", post_sql: str = "") -> dict:
    fd, path = tempfile.mkstemp(suffix=".parquet")
    os.close(fd)
    pq.write_table(pa.table(data, schema=SCHEMA), path)
    storage.upload_file(path, "b", "k.parquet")
    os.remove(path)
    return write_parquet_to_db(conn, DbDestinationSpec(table=table, mode=mode, keys=keys, post_sql=post_sql), "b",
                               "k.parquet", storage=storage)


def normal(rows) -> list[tuple]:
    """(id, region, amount) as plain Python values, sorted: every driver hands them its own way."""
    return sorted(((int(i), r, float(a)) for i, r, a in rows), key=lambda x: (x[0], x[1] or "", x[2]))


def run(conn, storage, table: str, read: Callable[[], list[tuple]], says_deleted: bool = True, atomic: bool = True) -> None:
    """The scenario: a first write makes the table, a second replaces the rows of its keys NULL-safely
    and keeps its repeated keys, a third of the same rows leaves the same table, and a write whose
    post-SQL fails changes nothing (everywhere but ClickHouse)."""
    first = write(conn, storage, table, FIRST, ["id", "region"])
    assert first["rows_written"] == 5 and first["mode"] == "delete_insert"
    second = write(conn, storage, table, SECOND, ["id", "region"])
    assert normal(read()) == AFTER
    assert second["duplicate_keys"] == 1 and second["keys"] == ["id", "region"]
    if says_deleted:
        assert second["rows_deleted"] == 3
    write(conn, storage, table, SECOND, ["id", "region"])
    assert normal(read()) == AFTER  # run again: the same rows
    if not atomic:  # Trino writes in autocommit, ClickHouse has no transactions
        return
    with pytest.raises(DbDestinationError):
        write(conn, storage, table, {"id": [1], "region": ["n"], "amount": [Decimal("9.00")], "day": [D2]},
              ["id", "region"], post_sql="SELECT * FROM a_table_that_is_not_there_zz")
    assert normal(read()) == AFTER  # all or nothing


def run_date_key(conn, storage, table: str, read: Callable[[], list[tuple]]) -> None:
    """A date as the key: the rows of that day are replaced."""
    write(conn, storage, table, FIRST, ["day"])
    write(conn, storage, table, {"id": [9], "region": ["z"], "amount": [Decimal("9.00")], "day": [D1]}, ["day"])
    assert normal(read()) == [(9, "z", 9.0)]
