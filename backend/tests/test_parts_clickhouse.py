"""A datasource in parts on chDB and on the external ClickHouse
(docs/specs/incremental-parts-format.md, piece 3).

Both read a list of files as one table through a list in braces, `s3()` in place and `file()`
downloaded; the external server's push transport loads every part into its staging table.
The server reads a list in braces as a pattern, so a part that is gone would not be an error
for it but a table with fewer rows: every part is asked for first.

The tests against a server need CLICKHOUSE_TEST_HOST (see tests/test_clickhouse_engine.py,
whose transport they follow); those in place need a throwaway S3 (tests/test_storage_direct.py).
"""
from __future__ import annotations

import json
import os
import tempfile
import uuid
from types import SimpleNamespace

import polars as pl
import pytest

from app.core.config import ClickHouseExternalSettings
from app.engine import parts, storage_direct
from app.engine.base import DataSource
from app.engine.cache import StepCache
from app.engine.clickhouse_engine import ClickHouseContext, s3_table_function
from tests.conftest import BUCKET, upload_df
from tests.fakes import FakeRedis, FakeStorage
from tests.test_parts_read import CUTS, NAMES, TABLE, chain, in_parts, manifest_of, shape
from tests.test_storage_direct import s3  # noqa: F401 — fixture

KEY = "datasets/77/20261130T020000Z-0000000a.parts.json"
PARTS = [f"datasets/77/run-{i}/000000.parquet" for i in range(3)]


@pytest.fixture(autouse=True)
def nothing_remembered():
    parts.forget()
    yield
    parts.forget()


def by_id(rows: list[dict]) -> list[dict]:
    return sorted(rows, key=lambda r: r["id"])


# ── the address of a list ───────────────────────────────────────────────────────────────────
def test_several_names_are_one_pattern_in_braces_and_one_name_is_itself():
    assert storage_direct.braces(["datasets/7.parquet"]) == "datasets/7.parquet"
    assert storage_direct.braces(PARTS[:2]) == "{datasets/77/run-0/000000.parquet,datasets/77/run-1/000000.parquet}"


def test_the_servers_s3_reads_the_parts_through_one_address():
    cfg = ClickHouseExternalSettings(host="clickhouse.example", transport="s3", s3_endpoint="https://s3.example",
                                     s3_named_collection="keys")
    source = DataSource(bucket="data", key=KEY)
    assert s3_table_function(cfg, source, PARTS) == (
        "s3(`keys`, url = 'https://s3.example/data/{" + ",".join(PARTS) + "}', format = 'Parquet')")
    # a datasource of one file: the address of today, untouched
    one = DataSource(bucket="data", key="datasets/7/x.parquet")
    assert s3_table_function(cfg, one) == "s3(`keys`, url = 'https://s3.example/data/datasets/7/x.parquet', format = 'Parquet')"


def test_chdb_addresses_the_parts_through_one_url(monkeypatch):
    settings = SimpleNamespace(storage=SimpleNamespace(endpoint="http://minio:9000", access_key="AKIA", region="eu-west-1",
                                                       secret_key=SimpleNamespace(get_secret_value=lambda: "s3cret"), direct_read=True))
    monkeypatch.setattr(storage_direct, "get_settings", lambda: settings)
    assert storage_direct.chdb_url_of("data", PARTS[:2]) == "http://minio:9000/data/{" + ",".join(PARTS[:2]) + "}"
    assert storage_direct.chdb_url_of("data", ["datasets/7.parquet"]) == "http://minio:9000/data/datasets/7.parquet"
    assert storage_direct.chdb_url_of("data", PARTS[:1] + ["datasets/77/c*.parquet"]) is None  # downloaded instead


# ── the external server, without a server ───────────────────────────────────────────────────
class _Listed:
    """A storage that holds a manifest and says which parts are there."""

    def __init__(self, there: list[str]):
        pieces = [(key, TABLE.slice(a, b - a)) for key, (a, b) in zip(PARTS, CUTS)]
        self.manifest = manifest_of(pieces)
        self.there = set(there) | {KEY}
        self.asked: list[str] = []

    def read_tail(self, bucket, key, length):
        return self.manifest, len(self.manifest)

    def exists(self, bucket, key):
        self.asked.append(key)
        return key in self.there


def _context(storage, transport="s3"):
    cfg = ClickHouseExternalSettings(host="clickhouse.example", transport=transport, s3_endpoint="https://s3.example",
                                     s3_named_collection="keys")
    return ClickHouseContext(client=SimpleNamespace(), storage=storage, cfg=cfg, tmp=[], cache=SimpleNamespace(bucket="data"))


def test_the_server_is_given_the_parts_only_after_each_one_was_found(monkeypatch):
    from app.engine import clickhouse_engine

    monkeypatch.setattr(clickhouse_engine, "_EXISTS", {})
    storage = _Listed(there=PARTS)
    sql = _context(storage).scan(DataSource(bucket="data", key=KEY))
    assert sql == "SELECT * FROM s3(`keys`, url = 'https://s3.example/data/{" + ",".join(PARTS) + "}', format = 'Parquet')"
    assert storage.asked == [KEY] + PARTS


def test_a_part_the_server_would_silently_skip_is_a_broken_datasource(monkeypatch):
    """The server reads the braces as a pattern: a file that is not there is no error for it,
    the table has fewer rows. It must never get that far."""
    from app.engine import clickhouse_engine

    monkeypatch.setattr(clickhouse_engine, "_EXISTS", {})
    with pytest.raises(parts.PartMissingError) as broken:
        _context(_Listed(there=[PARTS[0], PARTS[2]])).scan(DataSource(bucket="data", key=KEY))
    assert (broken.value.key, broken.value.part) == (KEY, PARTS[1])


def test_the_viewers_copy_counts_from_the_manifest_and_opens_no_part():
    context = _context(_Listed(there=[]))  # no part is even asked for
    assert context.matview_count(DataSource(bucket="data", key=KEY)) == TABLE.height


# ── chDB ────────────────────────────────────────────────────────────────────────────────
@pytest.fixture
def chdb_engine(storage, fredis):
    pytest.importorskip("chdb")
    from app.engine.chdb_engine import ChdbEngine

    return ChdbEngine(storage=storage, cache=StepCache(storage, redis_client=fredis))


def test_chdb_reads_the_parts_downloaded_as_it_reads_the_file(chdb_engine, storage):
    one = upload_df(storage, TABLE, "datasets/77.parquet")
    several = in_parts(storage)
    ops = chain(upload_df(storage, NAMES, "datasets/names.parquet"))
    whole = chdb_engine.preview(one, [], limit=100, use_cache=False)
    got = chdb_engine.preview(several, [], limit=100, use_cache=False)
    assert [(c.name, c.dtype) for c in got.columns] == [(c.name, c.dtype) for c in whole.columns]
    assert by_id(got.rows) == by_id(whole.rows) and got.row_count == 12
    by_name = lambda rs: sorted(rs, key=lambda r: r["name"])  # noqa: E731
    assert by_name(chdb_engine.preview(several, ops, limit=100, use_cache=False).rows) == by_name(chdb_engine.preview(one, ops, limit=100, use_cache=False).rows)
    assert chdb_engine.count_rows(several, [], at_most=100) == 12
    destination = DataSource(bucket=BUCKET, key="out/chdb-whole.parquet")
    assert chdb_engine.run(several, [], destination, use_cache=False).rows_written == 12


def test_chdbs_first_rows_are_the_first_parts_at_every_request(chdb_engine, storage):
    """As on the server (below): the first rows are the first part's, at every request."""
    rows = 150_000
    pieces = []
    for i in range(4):
        df = pl.select(id=pl.int_range(i * rows, (i + 1) * rows)).with_columns(text=pl.format("row-{}", pl.col("id")))
        pieces.append((f"datasets/88/run-{i}/000000.parquet", df))
        upload_df(storage, df, pieces[-1][0])
    key = "datasets/88/20261130T020000Z-0000000a.parts.json"
    storage.blobs[(BUCKET, key)] = manifest_of(pieces)
    several = DataSource(bucket=BUCKET, key=key)
    for _ in range(6):
        got = chdb_engine.preview(several, [], limit=50, use_cache=False)
        assert [r["id"] for r in got.rows] == list(range(50))


chdb_live = pytest.mark.skipif(not os.getenv("S3_TEST_BUCKET") or __import__("importlib").util.find_spec("chdb") is None,
                               reason="needs chDB and a throwaway S3 (S3_TEST_BUCKET, STORAGE__*)")


@pytest.fixture
def s3_parts(s3):  # noqa: F811 — the fixture of tests/test_storage_direct.py
    bucket = os.environ["S3_TEST_BUCKET"]
    folder = f"zz-{uuid.uuid4().hex[:8]}"
    one = s3.put(TABLE, f"datasets/{folder}/one.parquet")
    pieces = [(f"datasets/{folder}/run-{i}/000000.parquet", TABLE.slice(a, b - a)) for i, (a, b) in enumerate(CUTS)]
    for key, df in pieces:
        s3.put(df, key)
    key = f"datasets/{folder}/20261130T020000Z-0000000a.parts.json"
    fd, path = tempfile.mkstemp(suffix=".json")
    os.write(fd, manifest_of(pieces))
    os.close(fd)
    s3.upload_file(path, bucket, key)
    os.remove(path)
    yield one, DataSource(bucket=bucket, key=key), [k for k, _ in pieces]
    s3.delete_object(bucket, key)


@chdb_live
def test_chdb_reads_the_parts_in_place_and_says_which_one_is_gone(s3, s3_parts, monkeypatch):  # noqa: F811
    from app.engine.chdb_engine import ChdbEngine

    storage_direct.chdb_available.cache_clear()
    engine = ChdbEngine(storage=s3, cache=StepCache(s3, redis_client=FakeRedis()))
    assert engine.direct
    s3.create_bucket(engine.cache.bucket)
    real = s3.download_file

    def no_download(*_args, **_kwargs):
        raise AssertionError("the file was downloaded instead of read in place")

    monkeypatch.setattr(s3, "download_file", no_download)
    one, several, keys = s3_parts
    assert by_id(engine.preview(several, [], limit=100, use_cache=False).rows) == by_id(engine.preview(one, [], limit=100, use_cache=False).rows)
    assert engine.count_rows(several, [], at_most=100) == 12
    s3.delete_object(several.bucket, keys[1])
    with pytest.raises(parts.PartMissingError) as broken:
        engine.count_rows(several, [], at_most=100)
    assert (broken.value.key, broken.value.part) == (several.key, keys[1])
    monkeypatch.setattr(s3, "download_file", real)


# ── the external server, for real ───────────────────────────────────────────────────────────
server = pytest.mark.skipif(not os.getenv("CLICKHOUSE_TEST_HOST"), reason="needs a ClickHouse (CLICKHOUSE_TEST_HOST)")


@pytest.fixture
def ch(monkeypatch):
    """The engine on the test server and its storage, by the transport the run asks for."""
    from app.engine import clickhouse_engine
    from tests import test_clickhouse_engine as live

    monkeypatch.setattr(clickhouse_engine, "_EXISTS", {})
    storage = live._RealStorage() if live.TRANSPORT == "s3" else FakeStorage()
    if live.TRANSPORT == "s3":
        storage.create_bucket(BUCKET)
    written: list[str] = []

    def put(data: bytes | pl.DataFrame, key: str) -> DataSource:
        fd, path = tempfile.mkstemp()
        os.close(fd)
        if isinstance(data, pl.DataFrame):
            data.write_parquet(path)
        else:
            with open(path, "wb") as f:
                f.write(data)
        storage.upload_file(path, BUCKET, key)
        os.remove(path)
        written.append(key)
        return DataSource(bucket=BUCKET, key=key)

    engine = live._engine(storage)
    yield engine, storage, put
    for key in written:
        storage.delete_object(BUCKET, key)


@server
def test_the_server_reads_the_parts_as_it_reads_the_file(ch):
    engine, storage, put = ch
    folder = f"zz-{uuid.uuid4().hex[:8]}"
    one = put(TABLE, f"datasets/{folder}/one.parquet")
    pieces = [(f"datasets/{folder}/run-{i}/000000.parquet", TABLE.slice(a, b - a)) for i, (a, b) in enumerate(CUTS)]
    for key, df in pieces:
        put(df, key)
    several = put(manifest_of(pieces), f"datasets/{folder}/20261130T020000Z-0000000a.parts.json")
    ops = chain(put(NAMES, f"datasets/{folder}/names.parquet"))

    whole = engine.preview(one, [], limit=100, use_cache=False)
    got = engine.preview(several, [], limit=100, use_cache=False)
    assert shape(got)[0] == shape(whole)[0]
    assert by_id(got.rows) == by_id(whole.rows) and got.row_count == 12
    by_name = lambda rs: sorted(rs, key=lambda r: r["name"])  # noqa: E731
    assert by_name(engine.preview(several, ops, limit=100, use_cache=False).rows) == by_name(engine.preview(one, ops, limit=100, use_cache=False).rows)
    assert engine.count_rows(several, [], at_most=100) == 12
    destination = DataSource(bucket=BUCKET, key=f"out/{folder}.parquet")
    try:
        assert engine.run(several, [], destination, use_cache=False).rows_written == 12
    finally:
        storage.delete_object(BUCKET, destination.key)

    # a part that is gone: never a table with fewer rows. (A part found is remembered as there
    # for some tens of seconds, as every source is: the test does not wait for that)
    from app.engine import clickhouse_engine

    storage.delete_object(BUCKET, pieces[1][0])
    clickhouse_engine._EXISTS.clear()
    parts.forget()
    with pytest.raises(parts.PartMissingError) as broken:
        engine.count_rows(several, [], at_most=100)
    assert (broken.value.key, broken.value.part) == (several.key, pieces[1][0])


@server
@pytest.mark.skipif(os.getenv("CLICKHOUSE_TEST_TRANSPORT") != "s3", reason="needs a ClickHouse that reads the storage (CLICKHOUSE_TEST_TRANSPORT=s3, CLICKHOUSE_TEST_S3_ENDPOINT)")
@pytest.mark.parametrize("limit", [100, 1000, 2500])
def test_the_first_rows_are_the_first_parts_when_the_parts_are_smaller_than_the_page(ch, limit):
    """One thread reads the parts in their order, and on one thread the server's own Parquet writer put the blocks
    of the answer in another: with parts of 1,000 rows, a page of 1,000 began at the second part."""
    engine, _, put = ch
    folder = f"zz-{uuid.uuid4().hex[:8]}"
    table = pl.DataFrame({"id": range(8000), "note": [f"n{i}" for i in range(8000)]})
    pieces = [(f"datasets/{folder}/run-{i}/000000.parquet", table.slice(i * 1000, 1000)) for i in range(8)]
    for key, df in pieces:
        put(df, key)
    several = put(manifest_of(pieces), f"datasets/{folder}/20261130T020000Z-0000000a.parts.json")
    got = engine.preview(several, [], limit=limit, use_cache=False)
    assert [r["id"] for r in got.rows] == list(range(limit)) and got.truncated


# ── BigQuery: never run against a project, built on its client's own types ─────────────────────
def test_bigquery_gives_the_parts_to_one_external_table_after_finding_each():
    pytest.importorskip("google.cloud.bigquery")
    from app.core.config import BigQuerySettings
    from app.engine.bigquery_engine import BigQueryContext

    class Storage(_Listed):
        def object_exists(self, bucket, key):
            return self.exists(bucket, key)

    storage = Storage(there=PARTS)
    context = BigQueryContext(client=SimpleNamespace(), storage=storage, cfg=BigQuerySettings(), location=None, tmp=[])
    sql = context.scan(DataSource(bucket="data", key=KEY))
    (alias, table), = context.tables.items()
    assert sql == f"SELECT * FROM `{alias}`"
    assert list(table.source_uris) == [f"gs://data/{key}" for key in PARTS]
    assert storage.asked == [KEY] + PARTS

    with pytest.raises(parts.PartMissingError) as broken:
        BigQueryContext(client=SimpleNamespace(), storage=Storage(there=PARTS[:2]), cfg=BigQuerySettings(), location=None, tmp=[]).scan(
            DataSource(bucket="data", key=KEY))
    assert broken.value.part == PARTS[2]


@server
def test_the_servers_first_rows_are_the_first_parts_at_every_request(ch):
    """The first rows of a datasource in parts are the first part's, in its order, as on the
    other engines and as for one file: a list of files read on parallel streams would give
    whichever part answered first, other rows at every request. Parts large enough for the
    streams to race (the small table's parts fit one block each)."""
    engine, storage, put = ch
    folder = f"zz-{uuid.uuid4().hex[:8]}"
    rows = 150_000
    pieces = []
    for i in range(4):
        df = pl.select(id=pl.int_range(i * rows, (i + 1) * rows)).with_columns(text=pl.format("row-{}", pl.col("id")))
        pieces.append((f"datasets/{folder}/run-{i}/000000.parquet", df))
        put(df, pieces[-1][0])
    several = put(manifest_of(pieces), f"datasets/{folder}/20261130T020000Z-0000000a.parts.json")
    from tests import test_clickhouse_engine as live

    for _ in range(6):
        got = engine.preview(several, [], limit=50, use_cache=False)
        ids = [r["id"] for r in got.rows]
        if live.TRANSPORT == "s3":
            assert ids == list(range(50))
        else:
            # the push transport reads a staging table, which has no order of its own: the first
            # rows of ONE file loaded into it are not the file's first either (seen on 24.8:
            # 600,000 rows, the first row 122,880 two times out of four). Here only that they
            # are fifty rows of the datasource
            assert len(set(ids)) == 50 and all(0 <= i < 4 * rows for i in ids)
