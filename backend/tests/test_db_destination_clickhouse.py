"""Writing into a customer's ClickHouse table, against a real server.

The contract of the Output node is the same for every database: columns are matched
by NAME, and "replace" changes the data, never the table's definition. ClickHouse
used to insert by position (`INSERT … SELECT *`), so a table whose columns were in
another order got values in the wrong columns, and "replace" swapped in a new plain
MergeTree built from the flow's schema, losing the customer's engine, ORDER BY,
partitions, TTL and DEFAULT columns.

Run with CLICKHOUSE_TEST_HOST (and _PORT, _USER, _PASSWORD, _DB) pointing at a
throwaway server.
"""
import os
import tempfile
import uuid

import pyarrow as pa
import pyarrow.parquet as pq
import pytest

from app.ingest.db_destination import DbDestinationError, DbDestinationSpec, write_parquet_to_db
from app.ingest.db_source import DbConnectionSpec

live = pytest.mark.skipif(not os.getenv("CLICKHOUSE_TEST_HOST"), reason="needs a ClickHouse (CLICKHOUSE_TEST_HOST)")
pytestmark = live


def _conn() -> DbConnectionSpec:
    return DbConnectionSpec(
        db_type="clickhouse", host=os.environ["CLICKHOUSE_TEST_HOST"], port=int(os.getenv("CLICKHOUSE_TEST_PORT", "8123")),
        username=os.getenv("CLICKHOUSE_TEST_USER", "default"), password=os.getenv("CLICKHOUSE_TEST_PASSWORD", ""),
        database=os.getenv("CLICKHOUSE_TEST_DB", "default"),
    )


@pytest.fixture
def ch():
    import clickhouse_connect

    c = _conn()
    client = clickhouse_connect.get_client(host=c.host, port=c.port_or_default, username=c.username,
                                           password=c.resolve_password(), database=c.database)
    yield client
    client.close()


@pytest.fixture
def table(ch):
    name = f"zz_dest_{uuid.uuid4().hex[:8]}"
    yield name
    ch.command(f"DROP TABLE IF EXISTS {name}")


def _write(storage, table, mode, data: dict):
    fd, path = tempfile.mkstemp(suffix=".parquet")
    os.close(fd)
    pq.write_table(pa.table(data), path)
    storage.upload_file(path, "b", "k.parquet")
    os.remove(path)
    return write_parquet_to_db(_conn(), DbDestinationSpec(table=table, mode=mode), "b", "k.parquet", storage=storage)


def _rows(ch, table, order_by="customer"):
    return [tuple(r) for r in ch.query(f"SELECT * FROM {table} ORDER BY {order_by}").result_rows]


def test_append_matches_columns_by_name_not_position(ch, table, storage):
    # the customer's own table, columns in its own order
    ch.command(f"CREATE TABLE {table} (customer String, region String, amount Float64, qty Int64) "
               "ENGINE = MergeTree ORDER BY customer")
    # the flow produces the same columns in another order
    _write(storage, table, "append", {"region": ["north"], "qty": [3], "customer": ["acme"], "amount": [9.5]})
    assert _rows(ch, table) == [("acme", "north", 9.5, 3)]


def test_append_leaves_columns_the_flow_lacks_to_their_default(ch, table, storage):
    ch.command(f"CREATE TABLE {table} (customer String, amount Float64, loaded_by String DEFAULT 'tabularia') "
               "ENGINE = MergeTree ORDER BY customer")
    _write(storage, table, "append", {"amount": [1.0], "customer": ["acme"]})
    assert _rows(ch, table) == [("acme", 1.0, "tabularia")]


def test_a_column_the_table_does_not_have_stops_the_write_with_a_clear_message(ch, table, storage):
    ch.command(f"CREATE TABLE {table} (customer String, amount Float64) ENGINE = MergeTree ORDER BY customer")
    ch.command(f"INSERT INTO {table} VALUES ('kept', 1)")
    with pytest.raises(DbDestinationError, match=r"discount.*not in the table"):
        _write(storage, table, "replace", {"customer": ["acme"], "amount": [2.0], "discount": [0.1]})
    assert _rows(ch, table) == [("kept", 1.0)]  # untouched


def test_replace_keeps_the_customers_table_definition(ch, table, storage):
    ch.command(
        f"CREATE TABLE {table} (customer String, region LowCardinality(String), amount Decimal(12, 2), "
        "day Date DEFAULT today(), version UInt32 DEFAULT 1) "
        "ENGINE = ReplacingMergeTree(version) PARTITION BY toYYYYMM(day) ORDER BY (region, customer) "
        "TTL day + INTERVAL 10 YEAR COMMENT 'sales by customer'"
    )
    ch.command(f"INSERT INTO {table} (customer, region, amount) VALUES ('old', 'south', 1)")
    before = ch.command(f"SHOW CREATE TABLE {table}")

    _write(storage, table, "replace", {"amount": [7.25], "region": ["north"], "customer": ["acme"]})

    assert ch.command(f"SHOW CREATE TABLE {table}") == before  # engine, keys, partitions, TTL, defaults, comment
    rows = ch.query(f"SELECT customer, region, amount, version FROM {table}").result_rows
    assert [(r[0], r[1], float(r[2]), r[3]) for r in rows] == [("acme", "north", 7.25, 1)]


def test_the_first_write_creates_the_table_from_the_flow_and_later_ones_append(ch, table, storage):
    _write(storage, table, "append", {"customer": ["a"], "amount": [1.0]})
    _write(storage, table, "append", {"amount": [2.0], "customer": ["b"]})
    assert _rows(ch, table) == [("a", 1.0), ("b", 2.0)]
    _write(storage, table, "replace", {"customer": ["c"], "amount": [3.0]})
    assert _rows(ch, table) == [("c", 3.0)]


def test_no_staging_table_is_left_behind(ch, table, storage):
    ch.command(f"CREATE TABLE {table} (customer String, amount Float64) ENGINE = MergeTree ORDER BY customer")
    _write(storage, table, "replace", {"customer": ["a"], "amount": [1.0]})
    with pytest.raises(DbDestinationError):
        _write(storage, table, "append", {"customer": ["a"], "nope": [1]})
    left = ch.query(f"SELECT name FROM system.tables WHERE database = currentDatabase() AND name LIKE '{table}__tab_stg_%'")
    assert left.result_rows == []


def test_a_new_table_keeps_timestamps_in_utc(ch, table, storage):
    """Naive timestamps are UTC: a column created without a zone showed and parsed
    them in the server's own zone, so a filter with the value Tabularia shows found
    nothing on a server set to Europe/Rome."""
    import datetime as dt

    _write(storage, table, "replace", {"customer": ["acme"], "at": [dt.datetime(2024, 7, 1, 0, 0)]})
    assert ch.query(f"SELECT toTypeName(at) FROM {table}").result_rows[0][0] == "Nullable(DateTime64(6, 'UTC'))"
    rome = {"session_timezone": "Europe/Rome"}  # a server in another zone
    assert ch.query(f"SELECT toString(at) FROM {table}", settings=rome).result_rows[0][0] == "2024-07-01 00:00:00.000000"
    assert ch.query(f"SELECT count() FROM {table} WHERE at = '2024-07-01 00:00:00'", settings=rome).result_rows[0][0] == 1


@pytest.mark.parametrize("mode, advice", [("append", "Do not run the flow again"), ("replace", "safe once the post-SQL is fixed")])
def test_a_failing_post_sql_says_the_data_is_already_written(ch, table, storage, mode, advice):
    """ClickHouse cannot undo the load when the post-SQL fails after it: the run said
    only "failed", and running it again appended every row a second time."""
    ch.command(f"CREATE TABLE {table} (customer String) ENGINE = MergeTree ORDER BY customer")
    fd, path = tempfile.mkstemp(suffix=".parquet")
    os.close(fd)
    pq.write_table(pa.table({"customer": ["alice", "bob"]}), path)
    storage.upload_file(path, "b", "k.parquet")
    os.remove(path)
    dest = DbDestinationSpec(table=table, mode=mode, post_sql="SELECT throwIf(1, 'post-SQL broken')")
    with pytest.raises(DbDestinationError) as e:
        write_parquet_to_db(_conn(), dest, "b", "k.parquet", storage=storage)
    message = str(e.value)
    assert message.startswith("The data was written: 2 rows are in") and "post-SQL broken" in message and advice in message
    assert _rows(ch, table) == [("alice",), ("bob",)]


def test_a_table_name_that_needs_quotes(ch, storage):
    """insert_arrow puts the table's name in its INSERT as it gets it: the staging's
    name went unquoted, so a table with a space or a dash in its name failed to load."""
    name = f"zz dest-{uuid.uuid4().hex[:6]}"
    try:
        _write(storage, name, "append", {"customer": ["acme"]})
        _write(storage, name, "replace", {"customer": ["bob"]})
        assert _rows(ch, f"`{name}`") == [("bob",)]
    finally:
        ch.command(f"DROP TABLE IF EXISTS `{name}`")


def test_the_flow_other_types(ch, table, storage):
    """A real flow's parquet: categoricals, a column of nulls only, timestamps with the UTC
    zone (the ClickHouse engine with the s3 transport writes them so)."""
    import datetime as dt

    at = dt.datetime(2024, 3, 15, 12, 30, 15, 250000)
    data = pa.table({"customer": ["acme"], "kind": pa.array(["a"]).dictionary_encode(),
                     "nothing": pa.array([None], pa.null()), "at": pa.array([at], pa.timestamp("us", tz="UTC"))})
    fd, path = tempfile.mkstemp(suffix=".parquet")
    os.close(fd)
    pq.write_table(data, path)
    storage.upload_file(path, "b", "k.parquet")
    os.remove(path)
    write_parquet_to_db(_conn(), DbDestinationSpec(table=table, mode="replace"), "b", "k.parquet", storage=storage)
    assert ch.query(f"SELECT customer, kind, nothing, toString(at) FROM {table}").result_rows == [
        ("acme", "a", None, "2024-03-15 12:30:15.250000")]


# ── delete and insert (docs/specs/delete-insert.md) ─────────────────────────────────────────
def _write_di(storage, table, keys, data: dict):
    fd, path = tempfile.mkstemp(suffix=".parquet")
    os.close(fd)
    pq.write_table(pa.table(data), path)
    storage.upload_file(path, "b", "k.parquet")
    os.remove(path)
    return write_parquet_to_db(_conn(), DbDestinationSpec(table=table, mode="delete_insert", keys=keys), "b", "k.parquet",
                               storage=storage)


def test_delete_insert_replaces_the_rows_of_the_keys_that_arrive(ch, table, storage):
    ch.command(f"CREATE TABLE {table} (id Int32, region Nullable(String), amount Float64) ENGINE = MergeTree ORDER BY id")
    ch.command(f"INSERT INTO {table} VALUES (1, 'n', 1), (2, 's', 2), (2, 's', 3), (3, NULL, 4), (4, 'e', 5)")
    out = _write_di(storage, table, ["id", "region"], {
        "id": [2, 3, 5, 5], "region": ["s", None, "w", "w"], "amount": [20.0, 40.0, 50.0, 51.0]})
    assert out["rows_written"] == 4 and out["duplicate_keys"] == 1 and out["rows_deleted"] is None
    assert _rows(ch, table, "id, amount") == [
        (1, "n", 1.0), (2, "s", 20.0), (3, None, 40.0), (4, "e", 5.0), (5, "w", 50.0), (5, "w", 51.0)]


def test_delete_insert_run_twice_leaves_the_same_rows(ch, table, storage):
    data = {"id": [1, 2, None], "v": ["a", "b", "c"]}
    _write_di(storage, table, ["id"], data)
    _write_di(storage, table, ["id"], data)
    assert _rows(ch, table, "id") == [(1, "a"), (2, "b"), (None, "c")]
    assert not [r for r in ch.query("SHOW TABLES").result_rows if "__tab_stg_" in r[0]]


def test_delete_insert_refuses_a_table_that_is_no_merge_tree(ch, table, storage):
    ch.command(f"CREATE TABLE {table} (id Int64, v String) ENGINE = Log")
    with pytest.raises(DbDestinationError, match="MergeTree family"):
        _write_di(storage, table, ["id"], {"id": [1], "v": ["x"]})


def test_delete_insert_the_shared_scenario(ch, table, storage):
    from tests import delete_insert_live as live
    from app.ingest.db_destination import DbDestinationError  # noqa: F401

    # ClickHouse has no transaction: the scenario's last step (a failing post-SQL changes nothing)
    # does not hold there, so it is run to its third write only
    first = live.write(_conn(), storage, table, live.FIRST, ["id", "region"])
    assert first["rows_written"] == 5
    live.write(_conn(), storage, table, live.SECOND, ["id", "region"])
    read = lambda: [tuple(r) for r in ch.query(f"SELECT id, region, amount FROM {table}").result_rows]  # noqa: E731
    assert live.normal(read()) == live.AFTER
    live.write(_conn(), storage, table, live.SECOND, ["id", "region"])
    assert live.normal(read()) == live.AFTER


def test_delete_insert_on_a_date_key(ch, table, storage):
    from tests import delete_insert_live as live

    live.run_date_key(_conn(), storage, table,
                      lambda: [tuple(r) for r in ch.query(f"SELECT id, region, amount FROM {table}").result_rows])
