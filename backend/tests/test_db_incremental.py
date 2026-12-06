"""The incremental refresh of a datasource read from a database
(docs/specs/incremental-db-incremental.md, docs/specs/incremental-parts-lifecycle.md).

What is defended: the condition on the cursor is written as each database reads it and holds
nothing that was not checked against its form; a refresh by append reads only the rows past
the highest cursor held and adds them as a part, and refuses when it cannot be right; the
whole import of today is asked exactly what it was asked before; a version deleted with its
parts leaves none behind, and a list deleted alone leaves them all.
"""
from __future__ import annotations

import sqlite3

import polars as pl
import pyarrow as pa
import pytest

from app.core import config
from app.engine import parts, parts_write
from app.ingest import db_source
from app.ingest.db_incremental import append_db_to_parts
from app.ingest.db_source import (
    DbConnectionSpec,
    DbSourceError,
    DbSourceSpec,
    _dbapi_batches,
    build_query,
    cursor_literal,
    ingest_db_to_parquet,
)
from tests.conftest import BUCKET, upload_df
from tests.test_parts_read import TABLE, in_parts

ONE = "datasets/31/20261130T020000Z-0000000a.parquet"


def conn(db_type: str = "postgresql") -> DbConnectionSpec:
    return DbConnectionSpec(db_type=db_type, host="h", database="d")


def run_key(n: int) -> str:
    return f"datasets/31/202612{n:02d}T020000Z-000000{n:02x}.parts.json"


@pytest.fixture(autouse=True)
def nothing_remembered():
    parts.forget()
    yield
    parts.forget()


# ── the condition, database by database ───────────────────────────────────────────────────
WHOLE = {"column": "id", "kind": "integer", "max": 8000000}
DECIMAL = {"column": "id", "kind": "decimal", "max": "12.20"}
DAY = {"column": "id", "kind": "date", "max": "2026-02-01"}
MICROS = {"column": "id", "kind": "timestamp", "max": "2026-02-01 08:30:01.000005", "unit": "us"}
MILLIS = {"column": "id", "kind": "timestamp", "max": "2026-02-01 08:30:01.003000", "unit": "us"}
SECOND = {"column": "id", "kind": "timestamp", "max": "2026-02-01 08:30:01.000000", "unit": "us"}
NANOS = {"column": "id", "kind": "timestamp", "max": "2026-02-01 08:30:01.123456700", "unit": "ns"}


@pytest.mark.parametrize("db, cursor, wanted", [
    ("postgresql", WHOLE, "8000000"),
    ("postgresql", DECIMAL, "12.20"),
    ("postgresql", DAY, "'2026-02-01'"),
    # untyped: the column's own type reads it, and one with no zone ignores the zone
    ("postgresql", MICROS, "'2026-02-01 08:30:01.000005+00'"),
    ("mysql", WHOLE, "8000000"),
    ("mysql", DAY, "'2026-02-01'"),
    ("mariadb", MICROS, "'2026-02-01 08:30:01.000005'"),
    ("clickhouse", WHOLE, "8000000"),
    ("clickhouse", DECIMAL, "CAST('12.20' AS Decimal(38, 2))"),
    ("clickhouse", DAY, "toDate('2026-02-01')"),
    ("clickhouse", MICROS, "toDateTime64('2026-02-01 08:30:01.000005', 6, 'UTC')"),
    ("clickhouse", NANOS, "toDateTime64('2026-02-01 08:30:01.123456700', 9, 'UTC')"),
    ("sqlserver", WHOLE, "8000000"),
    ("sqlserver", DAY, "'2026-02-01'"),
    # a `datetime` takes three digits, and three is all a value of one has
    ("sqlserver", MILLIS, "'2026-02-01T08:30:01.003'"),
    ("sqlserver", SECOND, "'2026-02-01T08:30:01.000'"),
    ("sqlserver", MICROS, "'2026-02-01T08:30:01.0000050'"),
    ("sqlserver", NANOS, "'2026-02-01T08:30:01.1234567'"),
    ("oracle", WHOLE, "8000000"),
    ("oracle", DECIMAL, "12.20"),
    ("oracle", DAY, "DATE '2026-02-01'"),
    ("oracle", MICROS, "TIMESTAMP '2026-02-01 08:30:01.000005'"),
    # a whole second, as every value of a DATE column: a DATE, so that an index on it serves
    ("oracle", SECOND, "TO_DATE('2026-02-01 08:30:01', 'YYYY-MM-DD HH24:MI:SS')"),
    ("trino", DAY, "DATE '2026-02-01'"),
    ("trino", MICROS, "TIMESTAMP '2026-02-01 08:30:01.000005'"),
])
def test_the_cursors_value_is_written_as_each_database_reads_it(db, cursor, wanted):
    assert cursor_literal(conn(db), cursor) == wanted


@pytest.mark.parametrize("cursor", [
    {"kind": "integer", "max": "1; DROP TABLE t"},
    {"kind": "integer", "max": "12"},            # a whole number is a JSON number, never a text
    {"kind": "integer", "max": True},
    {"kind": "decimal", "max": "1.5 OR 1=1"},
    {"kind": "decimal", "max": 1.5},
    {"kind": "date", "max": "2026-02-01' OR '1'='1"},
    {"kind": "timestamp", "max": "2026-02-01 08:30:01'; --"},
    {"kind": "timestamp", "max": "2026-02-01T08:30:01"},
    {"kind": "text", "max": "abc"},              # a database orders text by its collation
    {"kind": "anything", "max": 1},
])
@pytest.mark.parametrize("db", ["postgresql", "mysql", "clickhouse", "sqlserver", "oracle", "trino"])
def test_a_value_that_is_not_of_its_form_never_reaches_the_query(db, cursor):
    with pytest.raises(DbSourceError):
        cursor_literal(conn(db), {"column": "id", **cursor})


@pytest.mark.parametrize("db, source, wanted", [
    ("postgresql", DbSourceSpec(mode="table", ref="orders"), 'SELECT * FROM "orders" WHERE "id" > 8000000'),
    ("postgresql", DbSourceSpec(mode="table", ref="orders", sort_keys=["day"]), 'SELECT * FROM "orders" WHERE "id" > 8000000 ORDER BY "day"'),
    ("postgresql", DbSourceSpec(mode="sql", ref="SELECT * FROM v"), 'SELECT * FROM (SELECT * FROM v) AS _q WHERE "id" > 8000000'),
    ("mysql", DbSourceSpec(mode="table", ref="orders"), "SELECT * FROM `orders` WHERE `id` > 8000000"),
    ("clickhouse", DbSourceSpec(mode="sql", ref="SELECT * FROM v", sort_keys=["id"]),
     "SELECT * FROM (SELECT * FROM v) AS _q WHERE `id` > 8000000 ORDER BY `id`"),
    # the cursor's name is the column's own, as Oracle handed it over: quoted as it is, never
    # put in uppercase as a name someone typed (the table's) is
    ("oracle", DbSourceSpec(mode="table", ref="hr.orders"), 'SELECT * FROM "HR"."ORDERS" WHERE "id" > 8000000'),
    ("oracle", DbSourceSpec(mode="sql", ref="SELECT * FROM v"), 'SELECT * FROM (SELECT * FROM v) q WHERE "id" > 8000000'),
    ("sqlserver", DbSourceSpec(mode="table", ref="dbo.orders"), "SELECT * FROM [dbo].[orders] WHERE [id] > 8000000"),
    # sent as it is by a whole import, wrapped by an incremental one: the condition goes around it
    ("sqlserver", DbSourceSpec(mode="sql", ref="SELECT * FROM v"), "SELECT * FROM (SELECT * FROM v) AS _q WHERE [id] > 8000000"),
    ("sqlserver", DbSourceSpec(mode="sql", ref="SELECT * FROM v", sort_keys=["day"]),
     "SELECT * FROM (SELECT * FROM v) AS _q WHERE [id] > 8000000 ORDER BY [day]"),
])
def test_an_incremental_refresh_asks_the_source_only_for_the_rows_past_the_cursor(db, source, wanted):
    assert build_query(conn(db), source, past=WHOLE) == wanted


def test_an_oracle_column_keeps_its_exact_name_in_the_condition():
    source = DbSourceSpec(mode="table", ref="orders")
    for name in ("ID", "created_at", "Totale 2026"):
        assert build_query(conn("oracle"), source, past={**WHOLE, "column": name}) == f'SELECT * FROM "ORDERS" WHERE "{name}" > 8000000'
    with pytest.raises(DbSourceError):
        build_query(conn("oracle"), source, past={**WHOLE, "column": 'ID" OR "1"="1'})


def test_on_clickhouse_a_timestamp_is_compared_cut_to_the_precision_the_datasource_holds():
    """A DateTime64 of 7 or 8 digits reaches the datasource cut to the microsecond: its highest
    row would be past its own cut value, and be added again at every refresh."""
    source = DbSourceSpec(mode="table", ref="events")
    assert build_query(conn("clickhouse"), source, past=MICROS) == (
        "SELECT * FROM `events` WHERE `id` > toDateTime64('2026-02-01 08:30:01.000005', 6, 'UTC') "
        "AND toDateTime64(`id`, 6, 'UTC') > toDateTime64('2026-02-01 08:30:01.000005', 6, 'UTC')")
    # a date and a number are compared as they are
    assert build_query(conn("clickhouse"), source, past=DAY) == "SELECT * FROM `events` WHERE `id` > toDate('2026-02-01')"


def test_without_a_cursor_the_query_is_the_one_of_a_whole_import():
    for db in ("postgresql", "mysql", "clickhouse", "oracle", "sqlserver", "trino"):
        for source in (DbSourceSpec(mode="table", ref="orders", sort_keys=["id"]), DbSourceSpec(mode="sql", ref="SELECT * FROM v")):
            assert build_query(conn(db), source, past=None) == build_query(conn(db), source)
            assert "WHERE" not in build_query(conn(db), source)


def test_a_sql_server_query_that_begins_with_with_cannot_be_refreshed_incrementally():
    source = DbSourceSpec(mode="sql", ref="WITH a AS (SELECT 1 AS id) SELECT * FROM a")
    assert build_query(conn("sqlserver"), source) == source.ref  # a whole import sends it as it is
    with pytest.raises(DbSourceError, match="begins with WITH cannot be refreshed incrementally"):
        build_query(conn("sqlserver"), source, past=WHOLE)


def test_a_sql_server_query_that_ends_with_order_by_is_refused_with_a_sentence_not_by_the_server():
    source = DbSourceSpec(mode="sql", ref="SELECT * FROM orders ORDER BY id")
    assert build_query(conn("sqlserver"), source) == source.ref  # a whole import sends it as it is
    with pytest.raises(DbSourceError, match="ends with ORDER BY cannot be refreshed incrementally"):
        build_query(conn("sqlserver"), source, past=WHOLE)
    # with TOP the server takes an ORDER BY inside: it is part of what the query selects
    top = DbSourceSpec(mode="sql", ref="SELECT TOP 100 * FROM orders ORDER BY id")
    assert build_query(conn("sqlserver"), top, past=WHOLE) == "SELECT * FROM (SELECT TOP 100 * FROM orders ORDER BY id) AS _q WHERE [id] > 8000000"


def test_a_cursor_column_with_the_quoting_character_is_refused():
    with pytest.raises(DbSourceError):
        build_query(conn(), DbSourceSpec(mode="table", ref="orders"), past={**WHOLE, "column": 'id" OR "1"="1'})
    with pytest.raises(DbSourceError):
        build_query(conn(), DbSourceSpec(mode="table", ref="orders"), past={**WHOLE, "column": " "})


# ── a refresh by append, on a database that answers the query it is sent ──────────────────
@pytest.fixture
def orders(monkeypatch):
    """A table in SQLite, read by the generic driver's path as PostgreSQL would be: the query
    the import builds is the query that runs."""
    db = sqlite3.connect(":memory:")
    db.execute("CREATE TABLE orders (id INTEGER, name TEXT, amount REAL)")
    asked: list[str] = []

    def driver(_conn, query):
        asked.append(query)
        cur = db.cursor()
        cur.execute(query)
        yield from _dbapi_batches(cur, batch_rows=4)

    monkeypatch.setitem(db_source._DRIVERS, "postgresql", driver)

    def add(rows):
        db.executemany("INSERT INTO orders VALUES (?, ?, ?)", rows)

    add([(i, f"n{i}", i * 1.5) for i in range(1, 7)])
    return add, asked


SOURCE = DbSourceSpec(mode="table", ref="orders", sort_keys=["id"])


def whole(storage, key: str = ONE) -> dict:
    return ingest_db_to_parquet(conn(), SOURCE, BUCKET, key, storage=storage)


def test_each_refresh_reads_and_adds_only_the_rows_past_the_highest_cursor_held(storage, orders, fredis):
    from app.engine.base import DataSource
    from app.engine.cache import StepCache
    from app.engine.duckdb_engine import DuckDBEngine

    add, asked = orders
    assert whole(storage)["rows_written"] == 6

    add([(7, "n7", 10.5), (8, "n8", 12.0)])
    first = append_db_to_parts(conn(), SOURCE, BUCKET, ONE, run_key(1), "id", storage=storage)
    assert asked[-1] == 'SELECT * FROM "orders" WHERE "id" > 6 ORDER BY "id"'
    assert (first["appended"], first["key"], first["rows"], first["rows_added"], first["parts"]) == (True, run_key(1), 8, 2, 2)
    assert first["cursor"] == {"column": "id", "kind": "integer", "max": 8} and first["dropped"] == []

    add([(9, "n9", 13.5)])
    second = append_db_to_parts(conn(), SOURCE, BUCKET, run_key(1), run_key(2), "id", storage=storage)
    assert asked[-1] == 'SELECT * FROM "orders" WHERE "id" > 8 ORDER BY "id"'
    assert (second["rows"], second["rows_added"], second["parts"], second["dropped"]) == (9, 1, 3, [run_key(1)])

    reader = DuckDBEngine(storage=storage, cache=StepCache(storage, redis_client=fredis))
    rows = reader.preview(DataSource(bucket=BUCKET, key=run_key(2)), [], limit=100, use_cache=False).rows
    assert [r["id"] for r in rows] == list(range(1, 10))


def test_with_nothing_new_nothing_is_written(storage, orders):
    _, asked = orders
    whole(storage)
    before = dict(storage.blobs)
    result = append_db_to_parts(conn(), SOURCE, BUCKET, ONE, run_key(1), "id", storage=storage)
    assert result == {"appended": False, "key": ONE, "rows_added": 0, "dropped": []}
    assert storage.blobs == before and asked[-1].endswith('WHERE "id" > 6 ORDER BY "id"')


def test_a_column_the_driver_cannot_type_takes_the_type_it_has_in_the_datasource(storage, orders):
    """The generic driver types a column from its first rows: one that is all NULL in the new
    rows would come out as text, and the rows would be refused as «not the datasource's»."""
    add, _ = orders
    whole(storage)
    add([(7, "n7", None), (8, "n8", None)])
    result = append_db_to_parts(conn(), SOURCE, BUCKET, ONE, run_key(1), "id", storage=storage)
    assert result["rows"] == 8
    assert {c["name"]: c["dtype"] for c in result["columns"]} == {"id": "Int64", "name": "String", "amount": "Float64"}


def test_a_whole_import_still_types_an_all_null_column_as_text(storage, orders, monkeypatch):
    import sqlite3 as lite

    db = lite.connect(":memory:")
    db.execute("CREATE TABLE orders (id INTEGER, name TEXT, amount REAL)")
    db.executemany("INSERT INTO orders VALUES (?, ?, ?)", [(1, "a", None), (2, "b", None)])

    def driver(_conn, query):
        cur = db.cursor()
        cur.execute(query)
        yield from _dbapi_batches(cur, batch_rows=4)

    monkeypatch.setitem(db_source._DRIVERS, "postgresql", driver)
    assert {c["name"]: c["dtype"] for c in whole(storage)["columns"]}["amount"] == "String"


def test_columns_that_changed_at_the_source_fail_the_refresh_naming_them(storage, orders, monkeypatch):
    add, _ = orders
    whole(storage)
    add([(7, "n7", 1.0)])
    wider = DbSourceSpec(mode="sql", ref="SELECT id, name, amount, 'EU' AS region FROM orders")
    before = dict(storage.blobs)
    with pytest.raises(parts_write.AppendError, match=r"added: region\): nothing was added. Run a sync"):
        append_db_to_parts(conn(), wider, BUCKET, ONE, run_key(1), "id", storage=storage)
    assert storage.blobs == before


def test_a_datasource_that_holds_rows_and_no_cursor_value_is_refused_and_the_source_is_not_read(storage, orders):
    _, asked = orders
    upload_df(storage, pl.DataFrame({"id": pl.Series([None, None], dtype=pl.Int64), "name": ["a", "b"], "amount": [1.0, 2.0]}), ONE)
    asked.clear()
    with pytest.raises(DbSourceError, match="The cursor column id holds no value in this datasource"):
        append_db_to_parts(conn(), SOURCE, BUCKET, ONE, run_key(1), "id", storage=storage)
    assert asked == []


def test_a_datasource_whose_file_cannot_be_read_is_said_as_that_not_as_a_cursor_with_no_value(storage, orders, monkeypatch):
    from app.engine import rowcount

    _, asked = orders
    upload_df(storage, pl.DataFrame({"id": pl.Series([None, None], dtype=pl.Int64), "name": ["a", "b"], "amount": [1.0, 2.0]}), ONE)
    monkeypatch.setattr(rowcount, "parquet_rows", lambda *_: None)
    asked.clear()
    with pytest.raises(DbSourceError, match="could not be read from the storage"):
        append_db_to_parts(conn(), SOURCE, BUCKET, ONE, run_key(1), "id", storage=storage)
    assert asked == []


def test_every_read_of_an_incremental_refresh_is_in_a_session_of_the_same_zone(storage, monkeypatch):
    """Oracle and Trino compare a timestamp with its cursor in the session's zone, set to UTC:
    for the first read too, of a datasource still empty, which has nothing to read past."""
    db = sqlite3.connect(":memory:")
    db.execute("CREATE TABLE orders (id INTEGER, name TEXT, amount REAL)")
    db.executemany("INSERT INTO orders VALUES (?, ?, ?)", [(1, "a", 1.5), (2, "b", 2.5)])
    sessions: list[bool] = []

    def driver(_conn, query, utc_session=False):
        sessions.append(utc_session)
        cur = db.cursor()
        cur.execute(query)
        yield from _dbapi_batches(cur, batch_rows=4)

    monkeypatch.setitem(db_source._DRIVERS, "oracle", driver)
    source = DbSourceSpec(mode="table", ref="orders")
    upload_df(storage, pl.DataFrame(schema={"id": pl.Int64, "name": pl.String, "amount": pl.Float64}), ONE)
    first = append_db_to_parts(conn("oracle"), source, BUCKET, ONE, run_key(1), "id", storage=storage)
    append_db_to_parts(conn("oracle"), source, BUCKET, first["key"], run_key(2), "id", storage=storage)
    assert first["rows_added"] == 2 and sessions == [True, True]
    # a whole import is left in the session it always had
    ingest_db_to_parquet(conn("oracle"), source, BUCKET, ONE.replace("0a", "0b"), storage=storage)
    assert sessions == [True, True, False]


def test_an_empty_datasource_is_read_whole(storage, orders):
    _, asked = orders
    upload_df(storage, pl.DataFrame(schema={"id": pl.Int64, "name": pl.String, "amount": pl.Float64}), ONE)
    result = append_db_to_parts(conn(), SOURCE, BUCKET, ONE, run_key(1), "id", storage=storage)
    assert asked[-1] == 'SELECT * FROM "orders" ORDER BY "id"'
    assert (result["rows"], result["rows_added"], result["cursor"]["max"]) == (6, 6, 6)


@pytest.mark.parametrize("column, said", [
    ("name", "The column name cannot be the cursor of an incremental refresh: it holds text."),
    ("region", "The cursor column region is not one of this datasource's columns."),
    ("", "The incremental refresh has no cursor column"),
])
def test_a_column_that_cannot_be_the_cursor_fails_the_refresh_before_the_source_is_read(storage, orders, column, said):
    _, asked = orders
    whole(storage)
    asked.clear()
    with pytest.raises((DbSourceError, parts_write.CursorError)) as refused:
        append_db_to_parts(conn(), SOURCE, BUCKET, ONE, run_key(1), column, storage=storage)
    assert str(refused.value).startswith(said) and asked == []


def test_a_refresh_past_the_ceiling_of_parts_fails_asking_for_a_compaction(storage, orders, monkeypatch):
    add, _ = orders
    whole(storage)
    monkeypatch.setattr(config.get_settings().ingest, "max_parts", 2)
    add([(7, "n7", 1.0)])
    append_db_to_parts(conn(), SOURCE, BUCKET, ONE, run_key(1), "id", storage=storage)
    add([(8, "n8", 1.0)])
    with pytest.raises(parts.TooManyPartsError, match="Compact it first"):
        append_db_to_parts(conn(), SOURCE, BUCKET, run_key(1), run_key(2), "id", storage=storage)


# ── the task and its route ────────────────────────────────────────────────────────────────
def task(storage, monkeypatch, **more):
    import app.utils
    from app.tasks.jobs import ingest_database_task

    monkeypatch.setattr(app.utils, "get_storage_service", lambda: storage)
    return ingest_database_task(conn().model_dump(), SOURCE.model_dump(), BUCKET, **more)


def test_the_task_answers_as_an_append_with_the_version_it_added_to(storage, orders, monkeypatch):
    add, _ = orders
    whole(storage)
    add([(7, "n7", 10.5), (8, "n8", 12.0)])
    result = task(storage, monkeypatch, output_key=run_key(1), append={"bucket": BUCKET, "key": ONE, "cursor_column": "id"})
    assert (result["status"], result["mode"], result["appended"]) == ("success", "append", True)
    assert (result["base_key"], result["output_key"]) == (ONE, run_key(1))
    # what the run wrote, and what the datasource holds now
    assert (result["rows_written"], result["rows"], result["parts"]) == (2, 8, 2)
    assert result["cursor"]["max"] == 8 and result["dropped"] == [] and [c["name"] for c in result["columns"]] == ["id", "name", "amount"]

    nothing = task(storage, monkeypatch, output_key=run_key(2), append={"bucket": BUCKET, "key": run_key(1), "cursor_column": "id"})
    assert (nothing["appended"], nothing["output_key"], nothing["rows_written"]) == (False, run_key(1), 0)
    assert "rows" not in nothing and "columns" not in nothing and not storage.exists(BUCKET, run_key(2))


def test_the_contract_of_an_append_is_judged_on_the_whole_new_version(storage, orders, monkeypatch):
    from app.contracts import service

    add, _ = orders
    whole(storage)
    add([(7, "n7", 10.5)])
    judged = []
    monkeypatch.setattr(service, "check_before_publish", lambda bucket, key, contract: judged.append(key) or {"outcome": "passed"})
    result = task(storage, monkeypatch, output_key=run_key(1), contract={"rules": [{"x": 1}]},
                  append={"bucket": BUCKET, "key": ONE, "cursor_column": "id"})
    assert judged == [run_key(1)] and result["contract"] == {"outcome": "passed"}


def test_the_task_without_append_is_the_whole_import_of_today(storage, orders, monkeypatch):
    _, asked = orders
    result = task(storage, monkeypatch, output_key=ONE)
    assert asked == ['SELECT * FROM "orders" ORDER BY "id"']
    assert set(result) == {"status", "bucket", "output_key", "rows_written", "columns", "processed_at"}
    assert result["rows_written"] == 6 and storage.exists(BUCKET, ONE)


def route_request(**more):
    from app.api.routes import db

    return db.DbIngestRequest(connection=conn(), source=SOURCE, bucket=config.get_settings().storage.bucket, **more)


def test_the_route_hands_the_task_its_append_only_when_there_is_one(monkeypatch):
    from types import SimpleNamespace

    from app.api.routes import db
    from app.tasks import jobs

    queued = {}
    monkeypatch.setattr(jobs.ingest_database_task, "delay", lambda **kwargs: queued.update(kwargs) or SimpleNamespace(id="t-1"))
    bucket = config.get_settings().storage.bucket
    db.ingest(route_request(output_key=run_key(1), append={"key": ONE, "cursor_column": "id"}))
    assert queued["append"] == {"bucket": bucket, "key": ONE, "cursor_column": "id"} and queued["output_key"] == run_key(1)
    # a whole import is queued as before, with no argument a worker of the last version lacks
    queued.clear()
    db.ingest(route_request(output_key=ONE))
    assert set(queued) == {"connection", "source", "bucket", "output_key"}


@pytest.mark.parametrize("more", [
    {"output_key": ONE, "append": {"key": ONE.replace("0a", "0b"), "cursor_column": "id"}},      # an append writes a list of parts
    {"output_key": run_key(1), "append": {"key": "cache/ab12.parquet", "cursor_column": "id"}},  # only a datasource
    {"output_key": run_key(1), "append": {"key": run_key(1), "cursor_column": "id"}},            # never over itself
    {"output_key": run_key(1), "append": {"key": ONE, "cursor_column": "id", "bucket": "someone-elses"}},
    {"output_key": run_key(1)},                                                                  # a whole import is one file
])
def test_the_route_refuses_what_could_write_in_the_wrong_place(monkeypatch, more):
    from fastapi import HTTPException

    from app.api.routes import db
    from app.tasks import jobs

    monkeypatch.setattr(jobs.ingest_database_task, "delay", lambda **_: pytest.fail("nothing is queued"))
    with pytest.raises(HTTPException) as refused:
        db.ingest(route_request(**more))
    assert refused.value.status_code == 422


# ── deleting a version, deleting an object ────────────────────────────────────────────────
@pytest.fixture
def deleting(storage, monkeypatch):
    import app.utils
    from app.api.routes import files

    monkeypatch.setattr(app.utils, "get_storage_service", lambda: storage)
    return files.delete_object


def test_a_version_deleted_with_its_parts_leaves_none_of_them(storage, deleting):
    several = in_parts(storage)
    other = upload_df(storage, TABLE, "datasets/78/other.parquet")
    deleting(BUCKET, several.key, with_parts=True)
    assert set(storage.blobs) == {(BUCKET, other.key)}
    deleting(BUCKET, several.key, with_parts=True)  # gone already: a deletion done


def test_a_list_deleted_alone_leaves_every_part_for_the_list_after_it(storage, deleting, tmp_path):
    several = in_parts(storage)
    new = tmp_path / "new.parquet"
    TABLE.slice(0, 2).write_parquet(new)
    after = parts_write.append(storage, BUCKET, several.key, str(new), "datasets/77/20261201T020000Z-00000001.parts.json")
    deleting(BUCKET, several.key)  # what an append queues: the list before it, as an object
    assert not storage.exists(BUCKET, several.key)
    parts.forget()
    manifest = parts.load(storage, BUCKET, after["key"])
    assert all(storage.exists(BUCKET, key) for key in manifest.keys) and len(manifest.keys) == 4


def test_a_list_that_cannot_be_read_is_deleted_alone(storage, deleting):
    key = "datasets/77/20261130T020000Z-0000000a.parts.json"
    storage.blobs[(BUCKET, key)] = b"not a list"
    kept = upload_df(storage, TABLE, "datasets/77/run-0/000000.parquet")
    deleting(BUCKET, key, with_parts=True)
    assert set(storage.blobs) == {(BUCKET, kept.key)}


def test_a_single_file_is_deleted_the_same_with_or_without_parts(storage, deleting):
    one = upload_df(storage, TABLE, ONE)
    deleting(BUCKET, one.key, with_parts=True)
    assert not storage.blobs


# ── a refresh by delete and insert (docs/specs/delete-insert.md) ──────────────────────────────
@pytest.fixture
def changing(monkeypatch):
    """A table with a modification time: a row changed at the source gets a newer one."""
    db = sqlite3.connect(":memory:")
    db.execute("CREATE TABLE orders (id INTEGER, status TEXT, changed INTEGER)")
    asked: list[str] = []

    def driver(_conn, query):
        asked.append(query)
        cur = db.cursor()
        cur.execute(query)
        yield from _dbapi_batches(cur, batch_rows=4)

    monkeypatch.setitem(db_source._DRIVERS, "postgresql", driver)
    db.executemany("INSERT INTO orders VALUES (?, ?, ?)", [(1, "new", 1), (2, "new", 2), (3, "new", 3)])
    return db, asked


CHANGING = DbSourceSpec(mode="table", ref="orders", sort_keys=["id"])


def test_a_row_changed_at_the_source_replaces_its_old_self(storage, changing):
    db, asked = changing
    ingest_db_to_parquet(conn(), CHANGING, BUCKET, ONE, storage=storage)
    db.execute("UPDATE orders SET status = 'paid', changed = 4 WHERE id = 2")
    db.execute("INSERT INTO orders VALUES (4, 'new', 5)")
    result = append_db_to_parts(conn(), CHANGING, BUCKET, ONE, run_key(1), "changed", storage=storage, keys=["id"])
    assert asked[-1] == 'SELECT * FROM "orders" WHERE "changed" > 3 ORDER BY "id"'
    assert (result["rows"], result["rows_added"], result["rows_deleted"], result["parts_rewritten"]) == (4, 2, 1, 1)
    assert result["cursor"]["max"] == 5


def test_a_refresh_by_delete_and_insert_without_a_key_is_refused_never_an_append(storage, changing):
    ingest_db_to_parquet(conn(), CHANGING, BUCKET, ONE, storage=storage)
    with pytest.raises(db_source.DbSourceError, match="has no key"):
        append_db_to_parts(conn(), CHANGING, BUCKET, ONE, run_key(1), "changed", storage=storage, keys=[])


def test_the_task_answers_as_a_delete_and_insert(storage, changing, monkeypatch):
    import app.utils
    from app.tasks.jobs import ingest_database_task

    db, _ = changing
    ingest_db_to_parquet(conn(), CHANGING, BUCKET, ONE, storage=storage)
    db.execute("UPDATE orders SET status = 'paid', changed = 4 WHERE id IN (1, 2)")
    monkeypatch.setattr(app.utils, "get_storage_service", lambda: storage)
    result = ingest_database_task(conn().model_dump(), CHANGING.model_dump(), BUCKET, output_key=run_key(1),
                                  append={"bucket": BUCKET, "key": ONE, "cursor_column": "changed"},
                                  delete_insert={"keys": ["id"]})
    assert (result["mode"], result["appended"], result["base_key"]) == ("delete_insert", True, ONE)
    assert (result["rows_written"], result["rows_deleted"], result["rows"], result["duplicate_keys"]) == (2, 2, 3, 0)
    assert result["dropped"] == [ONE]  # the one file was written again without ids 1 and 2
    with pytest.raises(ValueError, match="comes with `append`"):
        ingest_database_task(conn().model_dump(), CHANGING.model_dump(), BUCKET, output_key=run_key(2),
                             delete_insert={"keys": ["id"]})


def test_the_route_hands_the_task_its_key_as_a_keyword_of_its_own(monkeypatch):
    from types import SimpleNamespace

    from fastapi import HTTPException

    from app.api.routes import db
    from app.tasks import jobs

    queued = {}
    monkeypatch.setattr(jobs.ingest_database_task, "delay", lambda **kwargs: queued.update(kwargs) or SimpleNamespace(id="t-1"))
    db.ingest(route_request(output_key=run_key(1), append={"key": ONE, "cursor_column": "id"}, delete_insert={"keys": ["id"]}))
    assert queued["delete_insert"] == {"keys": ["id"]} and "keys" not in queued["append"]
    with pytest.raises(HTTPException):
        db.ingest(route_request(output_key=ONE, delete_insert={"keys": ["id"]}))
