"""What follows the write of a run's output on an external ClickHouse: its rows and columns read from the footer, and
its copy in the step cache made by the storage. Each has the server's own way behind it."""
import datetime as dt
import io
import os
import uuid
from decimal import Decimal

import polars as pl
import pyarrow.parquet as pq
import pytest

from app.engine.base import DataSource
from app.engine.clickhouse_engine import ClickHouseEngine
from tests.conftest import BUCKET, upload_df
from tests.test_clickhouse_engine import _engine, _RealStorage

SRC, DEST = DataSource(bucket="b", key="out/x.parquet"), DataSource(bucket="b", key="cache/y.parquet")


class _Server:
    """What the engine asks of the server: a context's methods."""

    def __init__(self, df=None):
        self.df, self.asked = df, []

    def s3_fn(self, source):
        return f"s3({source.bucket}/{source.key})"

    def command(self, sql, settings=None):
        self.asked.append(sql)

    def scalar(self, sql):
        self.asked.append(sql)
        return 7

    def parquet_bytes(self, sql):
        self.asked.append(sql)
        buf = io.BytesIO()
        self.df.write_parquet(buf)
        return buf.getvalue()


class _Copies:
    def __init__(self, error=None):
        self.error, self.copied = error, []

    def copy_object(self, bucket, source, target):
        if self.error:
            raise self.error
        self.copied.append((bucket, source, target))


def _bare(storage) -> ClickHouseEngine:
    engine = ClickHouseEngine.__new__(ClickHouseEngine)
    engine.storage = storage
    return engine


def test_within_a_bucket_the_storage_makes_the_copy_and_the_server_is_not_asked():
    storage, server = _Copies(), _Server()
    _bare(storage)._copy(server, SRC, DEST)
    assert storage.copied == [("b", SRC.key, DEST.key)] and server.asked == []


@pytest.mark.parametrize("storage, dest", [
    (_Copies(PermissionError("AccessDenied")), DEST), (_Copies(), DataSource(bucket="another", key=DEST.key)), (object(), DEST),
], ids=["credentials that may not", "another bucket", "a storage without it"])
def test_otherwise_the_server_makes_it_with_its_own_credentials(storage, dest):
    server = _Server()
    _bare(storage)._copy(server, SRC, dest)
    assert getattr(storage, "copied", []) == [] and len(server.asked) == 1 and server.asked[0].startswith("INSERT INTO FUNCTION s3(")


def test_an_interruption_is_not_a_storage_that_cannot_copy():
    from celery.exceptions import SoftTimeLimitExceeded

    server = _Server()
    with pytest.raises(SoftTimeLimitExceeded):
        _bare(_Copies(SoftTimeLimitExceeded()))._copy(server, SRC, DEST)
    assert server.asked == []


def test_the_rows_and_columns_come_from_the_footer_and_from_the_server_when_it_cannot_be_read():
    df = pl.DataFrame({"a": [1, 2], "s": ["x", None], "t": [dt.datetime(2024, 1, 1)] * 2})
    buf = io.BytesIO()
    df.write_parquet(buf)

    class Tail:
        def read_tail(self, bucket, key, n):
            return buf.getvalue()[-n:], len(buf.getvalue())

    server = _Server(df)
    rows, columns = _bare(Tail())._describe_object(server, SRC, None)
    assert rows == 2 and server.asked == []
    again = _bare(object())._describe_object(server, SRC, None)
    assert again == (7, columns) and len(server.asked) == 2


live = pytest.mark.skipif(not os.getenv("CLICKHOUSE_TEST_HOST"), reason="needs a ClickHouse (CLICKHOUSE_TEST_HOST)")
s3 = pytest.mark.skipif(os.getenv("CLICKHOUSE_TEST_TRANSPORT") != "s3", reason="needs a ClickHouse that reads the storage (CLICKHOUSE_TEST_TRANSPORT=s3, CLICKHOUSE_TEST_S3_ENDPOINT)")


@live
@s3
@pytest.mark.parametrize("rows", [3, 0])
def test_what_the_footer_says_is_what_the_server_said(rows):
    from app.engine.clickhouse_engine import ClickHouseContext

    storage = _RealStorage()
    storage.create_bucket(BUCKET)
    engine = _engine(storage)
    ctx = ClickHouseContext(engine._client(), storage, engine.cfg, [], cache=engine._step_cache())
    out = DataSource(bucket=BUCKET, key=f"out/zz-{uuid.uuid4().hex}.parquet")
    engine._write(ctx, f"""SELECT number AS n, toInt8(number) AS i8, toUInt64(number) AS u64, toString(number) AS s, number > 1 AS b,
        toFloat32(number) AS f, toDecimal64(number, 4) AS d, toDecimal128(number, 10) AS dd, today() AS day, now() AS at, now64(6) AS at6,
        toNullable('x') AS ns, toLowCardinality('x') AS lc, [number] AS arr, CAST('a' AS Enum8('a' = 1)) AS en, toIPv4('10.0.0.1') AS ip,
        tuple(1, 'a') AS tup, map('k', 1) AS m, toFixedString('ab', 4) AS fs, toDateTime('2024-01-01 00:00:00', 'Europe/Rome') AS rome
        FROM numbers({rows})""", out)
    said = engine._describe_object(ctx, out, None)
    engine.storage = object()  # no footer to be read: the server's way
    assert said == engine._describe_object(ctx, out, None) and said[0] == rows and len(said[1]) == 20


@live
def test_a_run_leaves_its_output_and_a_cache_copy_that_is_the_same_file():
    from tests.fakes import FakeStorage

    here = os.getenv("CLICKHOUSE_TEST_TRANSPORT") == "s3"
    storage = _RealStorage() if here else FakeStorage()
    if here:
        storage.create_bucket(BUCKET)
    engine = _engine(storage)
    key = f"datasets/zz-{uuid.uuid4().hex}.parquet"
    df = pl.DataFrame({"id": range(5000), "at": [dt.datetime(2024, 1, 1, 10)] * 5000, "price": [Decimal("1.50")] * 5000})
    source, out = upload_df(storage, df, key), DataSource(bucket=BUCKET, key=f"out/zz-{uuid.uuid4().hex}.parquet")
    ops = [{"type": "filter", "params": {"column": "id", "operator": "lt", "value": 4000}}]
    result = engine.run(source, ops, out)
    assert result.rows_written == 4000 and [c.name for c in result.columns] == ["id", "at", "price"]
    from app.engine.base import Operation
    from app.engine.cache import plan_hashes

    final = plan_hashes(engine._source_id(source), [Operation(**o).model_dump() for o in ops])[-1]
    assert engine.cache.has(final)
    read = lambda b, k: storage.read(b, k) if here else storage.blobs[(b, k)]  # noqa: E731
    kept, written = read(engine.cache.bucket, engine.cache.object_key(final)), read(out.bucket, out.key)
    assert (kept == written) if here else (pq.read_table(io.BytesIO(kept)) == pq.read_table(io.BytesIO(written)))
    assert engine.preview(source, ops, limit=10).rows == engine.preview(source, ops, limit=10, use_cache=False).rows


@live
@pytest.mark.skipif(os.getenv("CLICKHOUSE_TEST_TRANSPORT") == "s3", reason="the staging table of the push transport")
def test_pushed_to_the_server_the_first_rows_are_the_first():
    """Four threads read the table's pieces together: a preview began at a row of the middle."""
    from tests.fakes import FakeStorage

    storage = FakeStorage()
    engine = _engine(storage)
    n = 1_200_000
    source = upload_df(storage, pl.DataFrame({"id": range(n), "w": [i % 5 for i in range(n)]}), "datasets/pushed.parquet")
    for _ in range(3):
        assert [r["id"] for r in engine.preview(source, [], limit=2000, use_cache=False).rows] == list(range(2000))
    keep = [{"type": "filter", "params": {"column": "w", "operator": "eq", "value": 3}}]
    assert [r["id"] for r in engine.preview(source, keep, limit=500, use_cache=False).rows] == list(range(3, 2500, 5))


@live
@pytest.mark.parametrize("limit", [600_000_000, 1_431_655_765], ids=["one thread", "several"])
def test_a_run_inside_a_limit_of_memory_writes_the_same_rows_in_order(limit):
    """The threads and the threshold of a sort follow the limit (threads_within): the rows do not."""
    from tests.fakes import FakeStorage
    from tests.test_clickhouse_engine import TRANSPORT, _read_blob

    storage = _RealStorage() if TRANSPORT == "s3" else FakeStorage()
    if TRANSPORT == "s3":
        storage.create_bucket(BUCKET)
    n = 300_000
    df = pl.DataFrame({"k": [(i * 7919) % n for i in range(n)], "t": [f"row {i}" for i in range(n)]})
    source = upload_df(storage, df, f"datasets/{uuid.uuid4().hex}.parquet")
    dest = DataSource(bucket=BUCKET, key=f"out/{uuid.uuid4().hex}.parquet")
    engine = _engine(storage)
    engine.cfg = engine.cfg.model_copy(update={"max_memory_usage": limit})
    result = engine.run(source, [{"type": "sort", "params": {"by": "k", "descending": False}}], dest, use_cache=False)
    assert result.rows_written == n
    assert pl.read_parquet(io.BytesIO(_read_blob(storage, dest.bucket, dest.key))).equals(df.sort("k"))


def test_a_run_groups_what_a_preview_reads_with_distinct(monkeypatch):
    """DISTINCT stops at its cap and cannot spill; it hands on its rows in their order, and before it has read all."""
    from app.engine.clickhouse_engine import ClickHouseContext
    from tests.test_clickhouse_loop import _ctx

    monkeypatch.setattr(ClickHouseContext, "schema_of", lambda self, sql: [("a", "Int64"), ("b", "Float64")])
    ctx, unique, sort = _ctx(), {"type": "unique"}, {"type": "sort", "params": {"by": ["a"]}}
    limit, some = {"type": "limit", "params": {"n": 5}}, {"type": "filter", "params": {"column": "a", "operator": "gt", "value": 1}}
    assert ctx.apply("SELECT 1", [unique]).startswith("SELECT DISTINCT * FROM ")
    ctx.spills_distinct = True
    grouped = ctx.apply("SELECT 1", [unique])
    assert "DISTINCT" not in grouped and grouped.endswith("GROUP BY `a`, `b`") and "(`b` + 0.) AS `b`" in grouped
    # right after a sort the groups are sorted again; further on, or when the first rows are enough, DISTINCT stays
    assert "GROUP BY" in (ordered := ctx.apply("SELECT 1", [sort, unique])) and ordered.endswith("ORDER BY `a` ASC NULLS LAST")
    assert "DISTINCT" in ctx.apply("SELECT 1", [sort, some, unique]) and "DISTINCT" in ctx.apply("SELECT 1", [unique, some, limit])


@live
def test_a_run_removes_more_duplicates_than_its_memory_holds():
    from tests.fakes import FakeStorage
    from tests.test_clickhouse_engine import TRANSPORT, _read_blob

    storage = _RealStorage() if TRANSPORT == "s3" else FakeStorage()
    if TRANSPORT == "s3":
        storage.create_bucket(BUCKET)
    n = 2_000_000
    ids = pl.select(pl.int_range(n).alias("i"))
    df = ids.select(k="i", t=pl.format("row {} of a table of many", "i"), z=pl.when(pl.col("i") % 7 == 0).then(None).otherwise(pl.col("i") * -0.0))
    source = upload_df(storage, pl.concat([df, df.head(1000)]), f"datasets/{uuid.uuid4().hex}.parquet")
    dest = DataSource(bucket=BUCKET, key=f"out/{uuid.uuid4().hex}.parquet")
    engine = _engine(storage)
    engine.cfg = engine.cfg.model_copy(update={"max_memory_usage": 600_000_000})
    assert engine.run(source, [{"type": "unique", "params": {}}], dest, use_cache=False).rows_written == n
    got = pl.read_parquet(io.BytesIO(_read_blob(storage, dest.bucket, dest.key))).sort("k")
    assert got["k"].to_list()[::50_000] == list(range(0, n, 50_000)) and got["z"].null_count() == df["z"].null_count()
