"""The parquet cache on the pod's disk (engine/parquet_cache.py) and the engine's parquet output."""
import os
import threading
import time

import polars as pl
import pyarrow.parquet as pq
import pytest

from app.core import config
from app.engine import parquet_cache
from app.engine.base import DataSource, Operation
from app.engine.cache import StepCache
from app.engine.duckdb_engine import DuckDBEngine
from app.engine.parquet_cache import ParquetCache
from tests.conftest import BUCKET, upload_df
from tests.fakes import FakeRedis, FakeStorage


class HeadStorage(FakeStorage):
    """The in-memory storage with what the cache needs of the real one: a HEAD with an ETag."""

    def __init__(self):
        super().__init__()
        self.downloads = 0
        self.heads = 0

    def _etag(self, bucket, key):
        import hashlib

        return f'"{hashlib.md5(self.blobs[(bucket, key)]).hexdigest()}"'

    def head_object(self, bucket, key):
        self.heads += 1
        data = self.blobs.get((bucket, key))
        if data is None:
            raise FileNotFoundError(key)
        return {"content_length": len(data), "etag": self._etag(bucket, key), "last_modified": None}

    def download_file(self, bucket, key, local_path, etag=None):
        self.downloads += 1
        self.asked_etag = etag
        if etag and etag != self._etag(bucket, key):
            raise OSError("412 Precondition Failed")  # the object is no longer the one the HEAD saw
        super().download_file(bucket, key, local_path)


def _put(storage, key, size, fill=b"x"):
    storage.blobs[(BUCKET, key)] = fill * size


@pytest.fixture
def cache(tmp_path):
    return ParquetCache(str(tmp_path / "pc"), max_bytes=1000)


def test_a_miss_downloads_and_a_hit_reads_the_disk(cache):
    st = HeadStorage()
    _put(st, "a.parquet", 100)
    path = cache.fetch(st, BUCKET, "a.parquet")
    assert path and open(path, "rb").read() == b"x" * 100
    assert cache.fetch(st, BUCKET, "a.parquet") == path
    assert st.downloads == 1 and st.heads == 2  # the HEAD is asked at every read
    assert (cache.hits, cache.misses) == (1, 1) and cache.bytes_downloaded == 100 and cache.bytes_served == 100


def test_a_file_rewritten_is_downloaded_again_and_the_old_copy_goes(cache):
    st = HeadStorage()
    _put(st, "a.parquet", 100, b"x")
    old = cache.fetch(st, BUCKET, "a.parquet")
    _put(st, "a.parquet", 100, b"y")  # same size, other content: only the ETag tells
    new = cache.fetch(st, BUCKET, "a.parquet")
    assert new != old and open(new, "rb").read() == b"y" * 100
    assert st.downloads == 2 and not os.path.exists(old)


def test_without_an_etag_the_size_and_the_date_name_the_version(cache):
    st = HeadStorage()
    _put(st, "a.parquet", 10)
    stamps = iter(["t1", "t1", "t2"])
    st.head_object = lambda b, k: {"content_length": 10, "etag": None, "last_modified": next(stamps)}
    first = cache.fetch(st, BUCKET, "a.parquet")
    assert cache.fetch(st, BUCKET, "a.parquet") == first
    assert cache.fetch(st, BUCKET, "a.parquet") != first


def test_the_least_recently_used_goes_first_when_the_cap_is_passed(cache, monkeypatch):
    monkeypatch.setattr(parquet_cache, "GRACE_SECONDS", 0.0)
    st = HeadStorage()
    for name in "abc":
        _put(st, f"{name}.parquet", 400)
    pa = cache.fetch(st, BUCKET, "a.parquet")
    pb = cache.fetch(st, BUCKET, "b.parquet")
    os.utime(pa, (time.time() - 100, time.time() - 100))  # a used long ago, b more recently
    os.utime(pb, (time.time() - 50, time.time() - 50))
    pc = cache.fetch(st, BUCKET, "c.parquet")  # 1200 > 1000: room is made for it
    assert not os.path.exists(pa) and os.path.exists(pb) and os.path.exists(pc)


def test_the_cap_holds_when_what_is_there_cannot_go(cache):
    """A file just used is not evicted, so there is no room: the newcomer is read in place, the disk stays
    under the cap (a volume past its limit gets the pod evicted)."""
    st = HeadStorage()
    for name in "ab":
        _put(st, f"{name}.parquet", 600)
    pa = cache.fetch(st, BUCKET, "a.parquet")
    assert cache.fetch(st, BUCKET, "b.parquet") is None
    assert os.path.exists(pa) and st.downloads == 1
    assert _disk(cache) <= cache.max_bytes


def test_downloads_in_flight_of_other_processes_count_against_the_cap(cache):
    st = HeadStorage()
    with open(os.path.join(cache.directory, "x.parquet.part-1-abc"), "wb") if os.makedirs(cache.directory, exist_ok=True) is None else None as f:
        f.truncate(800)  # another process's reservation
    _put(st, "a.parquet", 400)
    assert cache.fetch(st, BUCKET, "a.parquet") is None and st.downloads == 0


def _disk(cache):
    return sum(os.path.getsize(os.path.join(cache.directory, n)) for n in os.listdir(cache.directory)
               if ".ref-" not in n and not n.endswith(".lock"))


def test_a_linked_file_is_not_evicted_while_a_reader_has_it(cache, monkeypatch):
    monkeypatch.setattr(parquet_cache, "GRACE_SECONDS", 0.0)
    st = HeadStorage()
    for name in "ab":
        _put(st, f"{name}.parquet", 600)
    pa = cache.fetch(st, BUCKET, "a.parquet")
    ref = cache.link(pa)
    assert cache.fetch(st, BUCKET, "b.parquet") is None  # a is held: no room
    assert os.path.exists(ref) and open(ref, "rb").read() == b"x" * 600
    os.remove(ref)
    assert cache.fetch(st, BUCKET, "b.parquet") is not None and not os.path.exists(pa)


def test_a_version_replaced_while_a_reader_holds_it_stays_for_the_reader(cache):
    st = HeadStorage()
    _put(st, "a.parquet", 100, b"x")
    old = cache.fetch(st, BUCKET, "a.parquet")
    ref = cache.link(old)
    _put(st, "a.parquet", 100, b"y")
    cache.fetch(st, BUCKET, "a.parquet")
    assert os.path.exists(old) and open(ref, "rb").read() == b"x" * 100  # not removed under it


def test_a_file_larger_than_the_cap_is_not_kept(cache):
    st = HeadStorage()
    _put(st, "big.parquet", 1001)
    assert cache.fetch(st, BUCKET, "big.parquet") is None
    assert st.downloads == 0


def test_a_missing_object_or_a_storage_that_fails_is_a_miss(cache):
    st = HeadStorage()
    assert cache.fetch(st, BUCKET, "nope.parquet") is None
    _put(st, "a.parquet", 10)
    st.download_file = lambda b, k, p, etag=None: (_ for _ in ()).throw(OSError("network"))
    assert cache.fetch(st, BUCKET, "a.parquet") is None
    assert not [n for n in os.listdir(cache.directory) if ".part-" in n]  # no half file left


def test_a_file_that_changed_while_downloading_is_not_kept(cache):
    st = HeadStorage()
    _put(st, "a.parquet", 100)
    real = st.head_object
    st.head_object = lambda b, k: {**real(b, k), "content_length": 90}  # the HEAD saw another version
    assert cache.fetch(st, BUCKET, "a.parquet") is None
    assert not [n for n in os.listdir(cache.directory) if n.endswith(".parquet")]


def test_threads_asking_for_the_same_file_download_it_once(cache):
    st = HeadStorage()
    _put(st, "a.parquet", 200)
    slow = st.download_file

    def download(b, k, p, etag=None):
        time.sleep(0.2)
        slow(b, k, p, etag)

    st.download_file = download
    paths = []
    threads = [threading.Thread(target=lambda: paths.append(cache.fetch(st, BUCKET, "a.parquet"))) for _ in range(6)]
    [t.start() for t in threads]
    [t.join() for t in threads]
    assert len(set(paths)) == 1 and paths[0] and st.downloads == 1
    assert open(paths[0], "rb").read() == b"x" * 200


def test_the_cache_is_off_without_a_directory_or_a_cap(tmp_path, monkeypatch):
    st = HeadStorage()
    _put(st, "a.parquet", 10)
    for directory, cap in (("", 1000), (str(tmp_path / "x"), 0)):
        monkeypatch.setattr(parquet_cache, "get_settings", lambda d=directory, c=cap: config.Settings(
            engine=config.EngineSettings(parquet_cache_dir=d, parquet_cache_max_bytes=c)))
        assert parquet_cache.get_cache() is None
        assert parquet_cache.local_paths(st, BUCKET, ["a.parquet"], []) is None
    assert st.downloads == 0 and not (tmp_path / "x").exists()


def _on(monkeypatch, tmp_path, cap=10_000_000):
    monkeypatch.setattr(parquet_cache, "get_settings", lambda: config.Settings(
        engine=config.EngineSettings(parquet_cache_dir=str(tmp_path / "pc"), parquet_cache_max_bytes=cap)))


def _engine(storage):
    return DuckDBEngine(storage=storage, cache=StepCache(storage, redis_client=FakeRedis()))


def test_a_preview_reads_through_the_cache_and_a_run_does_not(tmp_path, monkeypatch):
    _on(monkeypatch, tmp_path)
    st = HeadStorage()
    src = upload_df(st, pl.DataFrame({"a": [1, 2, 3]}), "datasets/c.parquet")
    engine = _engine(st)
    assert engine.preview(src, [], limit=10, use_cache=False).rows == [{"a": 1}, {"a": 2}, {"a": 3}]
    engine.preview(src, [], limit=10, use_cache=False)
    assert st.downloads == 1  # the second preview came from the disk
    # the source rewritten: the next preview sees it
    upload_df(st, pl.DataFrame({"a": [9]}), "datasets/c.parquet")
    assert engine.preview(src, [], limit=10, use_cache=False).rows == [{"a": 9}]
    other = upload_df(st, pl.DataFrame({"a": [5]}), "datasets/d.parquet")
    kept = sorted(os.listdir(tmp_path / "pc"))
    res = engine.run(other, [], DataSource(bucket=BUCKET, key="out/c.parquet"), use_cache=False)
    assert res.rows_written == 1
    assert sorted(os.listdir(tmp_path / "pc")) == kept  # a run reads its source once: nothing of it is kept


def test_the_parts_of_a_datasource_are_kept_one_by_one_and_linked(tmp_path, monkeypatch):
    _on(monkeypatch, tmp_path)
    st = HeadStorage()
    _put(st, "p1.parquet", 10)
    _put(st, "p2.parquet", 10)
    tmp: list[str] = []
    paths = parquet_cache.local_paths(st, BUCKET, ["p1.parquet", "p2.parquet"], tmp)
    assert len(paths) == 2 and st.downloads == 2 and tmp == paths
    assert all(".ref-" in os.path.basename(p) for p in paths)
    again = parquet_cache.local_paths(st, BUCKET, ["p1.parquet", "p2.parquet"], tmp)
    assert st.downloads == 2 and len(again) == 2


def test_a_source_over_half_the_cap_is_read_in_place_before_anything_is_downloaded(tmp_path, monkeypatch):
    _on(monkeypatch, tmp_path, cap=1000)
    st = HeadStorage()
    for i in (1, 2):
        _put(st, f"p{i}.parquet", 300)  # 600 > 500
    tmp: list[str] = []
    assert parquet_cache.local_paths(st, BUCKET, ["p1.parquet", "p2.parquet"], tmp) is None
    assert st.downloads == 0 and tmp == []
    assert parquet_cache.local_paths(st, BUCKET, ["p1.parquet"], tmp) is not None  # alone, it fits


def test_a_part_that_cannot_be_kept_leaves_no_link_behind(tmp_path, monkeypatch):
    _on(monkeypatch, tmp_path, cap=1000)
    st = HeadStorage()
    _put(st, "p1.parquet", 200)
    _put(st, "p2.parquet", 200)
    cache = parquet_cache.get_cache()
    os.makedirs(cache.directory, exist_ok=True)
    with open(os.path.join(cache.directory, "z.parquet.part-1-abc"), "wb") as f:
        f.truncate(700)  # room for the first part only
    tmp: list[str] = []
    assert parquet_cache.local_paths(st, BUCKET, ["p1.parquet", "p2.parquet"], tmp) is None
    assert tmp == [] and not [n for n in os.listdir(cache.directory) if ".ref-" in n]


class SoftTimeLimitExceeded(Exception):
    """Celery's, by name: the engine does not import Celery."""


def test_an_interruption_is_not_a_miss(cache):
    st = HeadStorage()
    _put(st, "a.parquet", 10)

    def interrupted(*a, **k):
        raise SoftTimeLimitExceeded()

    st.head_object = interrupted
    with pytest.raises(SoftTimeLimitExceeded):
        cache.fetch(st, BUCKET, "a.parquet")
    st = HeadStorage()
    _put(st, "a.parquet", 10)
    st.download_file = interrupted
    with pytest.raises(SoftTimeLimitExceeded):
        cache.fetch(st, BUCKET, "a.parquet")
    assert not [n for n in os.listdir(cache.directory) if ".part-" in n]


def test_the_download_is_conditional_on_the_etag_the_head_saw(cache):
    st = HeadStorage()
    _put(st, "a.parquet", 100)
    assert cache.fetch(st, BUCKET, "a.parquet") and st.asked_etag == st._etag(BUCKET, "a.parquet")
    # rewritten between the HEAD and the download: the precondition fails and it is a miss
    _put(st, "b.parquet", 100)
    head = st.head_object(BUCKET, "b.parquet")
    _put(st, "b.parquet", 100, b"z")
    assert cache.fetch(st, BUCKET, "b.parquet", head) is None
    assert not [n for n in os.listdir(cache.directory) if n.endswith(".parquet") and n.startswith(cache._stem_of(BUCKET, "b.parquet"))]


def test_the_real_storage_may_send_if_match():
    from app.utils import S3Transfer

    assert "IfMatch" in S3Transfer.ALLOWED_DOWNLOAD_ARGS


def test_the_row_groups_of_a_wide_table_are_cut_by_cells(monkeypatch):
    from app.engine import duckdb_engine

    monkeypatch.setattr(duckdb_engine, "get_settings", lambda: config.Settings())
    assert duckdb_engine.row_group_rows(5) == 1_000_000  # the ceiling
    assert duckdb_engine.row_group_rows(20) == 500_000
    assert duckdb_engine.row_group_rows(100) == 122_880  # DuckDB's own, as before
    assert duckdb_engine.row_group_rows(2000) == 122_880
    # every thread holds a group: with little memory for each, the groups are smaller
    assert duckdb_engine.row_group_rows(5, 8192, 4) == 1_000_000
    assert duckdb_engine.row_group_rows(10, 1964, 4) == 643_563
    assert duckdb_engine.row_group_rows(10, 1964, 16) == 160_890
    assert duckdb_engine.row_group_rows(10, 604, 8) == 122_880
    monkeypatch.setattr(duckdb_engine, "get_settings", lambda: config.Settings(
        engine=config.EngineSettings(output_row_group_rows=50_000)))
    assert duckdb_engine.row_group_rows(100) == 50_000  # a ceiling below DuckDB's own is the ceiling


def test_the_chart_refuses_a_quantity_and_accepts_a_number():
    import shutil
    import subprocess

    if not shutil.which("helm"):
        pytest.skip("helm is not installed")
    chart = os.path.join(os.path.dirname(__file__), "..", "..", "infrastructure", "helm", "tabularia")
    base = ["helm", "template", "t", chart, "--set", "externalServices.redis.host=r", "--set", "externalServices.storage.endpoint=http://s",
            "--set", "externalServices.postgres.host=p", "--set", "secrets.fernetKey=dGVzdA==", "--set", "secrets.jwtSecret=abc",
            "--set", "secrets.dbPassword=x", "--set", "secrets.storageAccessKey=a", "--set", "secrets.storageSecretKey=b",
            "--set", "secrets.adminPassword=Abcdefgh1234"]

    def render(value):
        return subprocess.run(base + ["--set", f"previewWorker.parquetCache.maxBytes={value}"], capture_output=True, text=True)

    bad = render("4Gi")
    assert bad.returncode != 0 and "must be a number of bytes" in bad.stderr
    ok = render("4294967296")
    assert ok.returncode == 0 and 'value: "4294967296"' in ok.stdout and "sizeLimit: 5368709120" in ok.stdout
    off = render("0")
    assert off.returncode == 0 and "ENGINE__PARQUET_CACHE_DIR" not in off.stdout


def test_a_run_writes_zstd_in_row_groups_of_the_configured_size(tmp_path, monkeypatch):
    from app.engine import duckdb_engine

    monkeypatch.setattr(duckdb_engine, "get_settings", lambda: config.Settings(
        engine=config.EngineSettings(output_row_group_rows=2048)))
    st = HeadStorage()
    src = upload_df(st, pl.DataFrame({"a": list(range(10_000)), "b": ["x"] * 10_000}), "datasets/z.parquet")
    dest = DataSource(bucket=BUCKET, key="out/z.parquet")
    _engine(st).run(src, [], dest, use_cache=False)
    out = tmp_path / "out.parquet"
    out.write_bytes(st.blobs[(BUCKET, "out/z.parquet")])
    meta = pq.read_metadata(out)
    # DuckDB cuts at multiples of its vector (2048 rows): the setting is the size asked, give or take one
    assert meta.num_rows == 10_000 and meta.num_row_groups > 1
    assert max(meta.row_group(i).num_rows for i in range(meta.num_row_groups)) <= 2048 * 2
    assert {meta.row_group(0).column(i).compression for i in range(meta.num_columns)} == {"ZSTD"}


def test_the_step_cache_copy_is_zstd_too(tmp_path):
    st = HeadStorage()
    src = upload_df(st, pl.DataFrame({"a": list(range(50))}), "datasets/s.parquet")
    engine = _engine(st)
    ops = [Operation(type="filter", params={"column": "a", "operator": "gt", "value": 5})]
    with engine._materialize_session(src) as ctx:
        engine._materialize(ctx, src, ops)
    keys = [k for (b, k) in st.blobs if b == engine.cache.bucket and k != "datasets/s.parquet"]
    assert keys
    f = tmp_path / "c.parquet"
    f.write_bytes(st.blobs[(engine.cache.bucket, keys[0])])
    assert pq.read_metadata(f).row_group(0).column(0).compression == "ZSTD"
