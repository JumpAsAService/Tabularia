"""A datasource in parts is read as the table it is (docs/specs/incremental-parts-format.md,
piece 2: DuckDB and Polars).

The proof is a parity: one small table written as one file and as three parts of unequal
size gives the same rows, columns and types through a preview, a count, a chain with a join,
a run and an export, downloaded (the tests' storage) and in place (a throwaway S3, as in
tests/test_storage_direct.py).
"""
from __future__ import annotations

import datetime as dt
import json
import os
import tempfile
import uuid

import polars as pl
import pytest
from botocore.exceptions import ClientError

from app.engine import parts, storage_direct
from app.engine.base import DataSource
from app.engine.cache import StepCache
from app.engine.duckdb_engine import DuckDBEngine
from app.engine.polars_engine import PolarsEngine
from tests.conftest import BUCKET, upload_df
from tests.fakes import FakeRedis
from tests.test_storage_direct import direct_engine, direct_polars, live, s3  # noqa: F401 — fixtures

TABLE = pl.DataFrame({
    "id": list(range(1, 13)),
    "country": ["IT", "IT", "FR", "DE", "FR", "IT", "DE", "DE", "FR", "IT", "ES", "ES"],
    "amount": [100.0, 300.5, 50.0, None, 400.0, 20.0, 250.0, 75.25, None, 10.0, 5.0, 60.0],
    "qty": [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12],
    "day": [dt.date(2026, 1, d) for d in range(1, 13)],
    "seen": [dt.datetime(2026, 1, d, 8, 30, d) for d in range(1, 13)],
    "note": ["a", "b", None, "d", "è", "f", "g", "", "i", "j", "k", "l"],
    "flag": [True, False] * 6,
})
# unequal on purpose: a part of one row, and the largest first
CUTS = [(0, 7), (7, 8), (8, 12)]
NAMES = pl.DataFrame({"country": ["IT", "FR", "DE"], "name": ["Italia", "Francia", "Germania"]})
CHAIN = [
    {"type": "filter", "params": {"column": "qty", "operator": "gt", "value": 2}},
    {"type": "join", "params": {"how": "inner", "on": ["country"], "right": None}},  # the right side is put in by `chain`
    {"type": "group_by", "params": {"by": ["name"], "aggregations": [
        {"column": "amount", "func": "sum", "alias": "total"}, {"column": "id", "func": "count", "alias": "n"}]}},
]


def chain(right: DataSource) -> list[dict]:
    ops = json.loads(json.dumps(CHAIN))
    ops[1]["params"]["right"] = {"bucket": right.bucket, "key": right.key}
    return ops


def manifest_of(pieces: list[tuple[str, pl.DataFrame]]) -> bytes:
    return json.dumps({
        "format": "tabularia.parts", "version": 1,
        "rows": sum(df.height for _, df in pieces),
        "columns": [{"name": n, "dtype": str(t)} for n, t in pieces[0][1].schema.items()],
        "parts": [{"key": key, "rows": df.height, "bytes": 1} for key, df in pieces],
    }).encode()


def in_parts(storage, table: pl.DataFrame = TABLE, folder: str = "77") -> DataSource:
    """`table` in the tests' storage as three parts and their manifest."""
    pieces = [(f"datasets/{folder}/run-{i}/000000.parquet", table.slice(a, b - a)) for i, (a, b) in enumerate(CUTS)]
    for key, df in pieces:
        upload_df(storage, df, key)
    key = f"datasets/{folder}/20261130T020000Z-0000000a.parts.json"
    storage.blobs[(BUCKET, key)] = manifest_of(pieces)
    return DataSource(bucket=BUCKET, key=key)


@pytest.fixture(autouse=True)
def nothing_remembered():
    parts.forget()
    yield
    parts.forget()


@pytest.fixture(params=["polars", "duckdb"])
def any_engine(request, storage, fredis):
    cache = StepCache(storage, redis_client=fredis)
    return PolarsEngine(storage=storage, cache=cache) if request.param == "polars" else DuckDBEngine(storage=storage, cache=cache)


def shape(result) -> tuple[list[tuple[str, str]], list[dict]]:
    return [(c.name, c.dtype) for c in result.columns], result.rows


# ── downloaded ────────────────────────────────────────────────────────────────────────
def test_a_preview_of_the_parts_is_the_preview_of_the_file_in_the_same_order(any_engine, storage):
    one = upload_df(storage, TABLE, "datasets/77.parquet")
    several = in_parts(storage)
    whole = any_engine.preview(one, [], limit=100, use_cache=False)
    assert shape(any_engine.preview(several, [], limit=100, use_cache=False)) == shape(whole)
    assert [r["id"] for r in whole.rows] == list(range(1, 13))  # the order the parts were added
    # a cut inside the second part
    assert shape(any_engine.preview(several, [], limit=8, use_cache=False)) == shape(any_engine.preview(one, [], limit=8, use_cache=False))


def test_a_chain_with_a_join_gives_the_same_on_parts_and_on_one_file(any_engine, storage):
    one = upload_df(storage, TABLE, "datasets/77.parquet")
    several = in_parts(storage)
    ops = chain(upload_df(storage, NAMES, "datasets/names.parquet"))
    columns, rows = shape(any_engine.preview(several, ops, limit=100, use_cache=False))
    wanted_columns, wanted = shape(any_engine.preview(one, ops, limit=100, use_cache=False))
    by_name = lambda rs: sorted(rs, key=lambda r: r["name"])  # noqa: E731
    assert columns == wanted_columns and by_name(rows) == by_name(wanted)
    assert {r["name"]: r["n"] for r in rows} == {"Italia": 2, "Francia": 3, "Germania": 3}


def test_the_parts_themselves_may_be_the_right_side_of_a_join(any_engine, storage):
    left = upload_df(storage, NAMES, "datasets/names.parquet")
    several = in_parts(storage)
    ops = [{"type": "join", "params": {"how": "inner", "on": ["country"], "right": {"bucket": several.bucket, "key": several.key}}}]
    assert any_engine.count_rows(left, ops, at_most=100) == 10  # every row but the two of ES


def test_counts_and_runs_are_the_same(any_engine, storage, tmp_path):
    one = upload_df(storage, TABLE, "datasets/77.parquet")
    several = in_parts(storage)
    ops = [{"type": "filter", "params": {"column": "country", "operator": "eq", "value": "IT"}}]
    assert any_engine.count_rows(several, [], at_most=100) == any_engine.count_rows(one, [], at_most=100) == 12
    assert any_engine.count_rows(several, ops, at_most=100) == 4

    written = {}
    for name, source in (("one", one), ("several", several)):
        destination = DataSource(bucket=BUCKET, key=f"out/{name}.parquet")
        result = any_engine.run(source, ops, destination, use_cache=False)
        local = tmp_path / f"{name}.parquet"
        storage.download_file(BUCKET, destination.key, str(local))
        written[name] = (result.rows_written, [(c.name, c.dtype) for c in result.columns], pl.read_parquet(local))
    assert written["several"][:2] == written["one"][:2] == (4, written["one"][1])
    assert written["several"][2].equals(written["one"][2])


def test_an_export_of_the_parts_is_the_export_of_the_file(engine, storage, tmp_path):
    """The export is Polars' whatever engine the flow uses (the other engines have none)."""
    exported = {}
    for name, source in (("one", upload_df(storage, TABLE, "datasets/77.parquet")), ("several", in_parts(storage))):
        out = tmp_path / f"{name}.csv"
        engine.export(source, [], "csv", str(out))
        exported[name] = out.read_text()
    assert exported["several"] == exported["one"] and exported["one"].count("\n") >= 13


def test_a_run_of_the_parts_writes_one_file(any_engine, storage):
    """What a flow publishes is one Parquet, whatever it read: the parts are an input's shape."""
    destination = DataSource(bucket=BUCKET, key="out/whole.parquet")
    assert any_engine.run(in_parts(storage), [], destination, use_cache=False).rows_written == 12
    assert not parts.is_manifest(destination.key) and storage.exists(BUCKET, destination.key)


def test_the_step_cache_knows_a_datasource_in_parts_by_its_manifests_key(any_engine, storage):
    several = in_parts(storage)
    again = DataSource(bucket=BUCKET, key=several.key.replace("0000000a", "0000000b"))
    assert several.key in any_engine._source_id(several)
    assert any_engine._source_id(again) != any_engine._source_id(several)  # a new version, a new identity


def test_a_part_that_is_gone_is_a_broken_datasource_and_names_the_part(any_engine, storage, monkeypatch):
    several = in_parts(storage)
    gone = "datasets/77/run-1/000000.parquet"
    real = storage.download_file

    def download(bucket, key, path):
        if key == gone:
            raise ClientError({"Error": {"Code": "NoSuchKey", "Message": "not there"}}, "GetObject")
        return real(bucket, key, path)

    monkeypatch.setattr(storage, "download_file", download)
    with pytest.raises(parts.PartMissingError) as broken:
        any_engine.preview(several, [], limit=5, use_cache=False)
    assert broken.value.key == several.key and broken.value.part == gone
    assert "Run a sync" in str(broken.value)


def test_a_broken_manifest_is_said_and_nothing_is_read(any_engine, storage):
    several = in_parts(storage)
    doc = json.loads(storage.blobs[(BUCKET, several.key)])
    doc["rows"] = 999
    storage.blobs[(BUCKET, several.key)] = json.dumps(doc).encode()
    with pytest.raises(parts.ManifestError, match="its rows are not the sum of its parts' rows"):
        any_engine.preview(several, [], limit=5, use_cache=False)


def test_the_addresses_of_a_list_are_all_or_none():
    keys = ["datasets/77/a.parquet", "datasets/77/b.parquet"]
    assert storage_direct.duckdb_urls("b", keys) == ["s3://b/datasets/77/a.parquet", "s3://b/datasets/77/b.parquet"]
    assert storage_direct.polars_urls("b", keys) == ["s3://b/datasets/77/a.parquet", "s3://b/datasets/77/b.parquet"]
    # one name an engine would read as a pattern: the whole source is downloaded
    assert storage_direct.duckdb_urls("b", keys + ["datasets/77/c*.parquet"]) is None
    assert storage_direct.polars_urls("b", keys + ["datasets/77/c*.parquet"]) is None


# ── in place, against a real S3 ───────────────────────────────────────────────────────────
@pytest.fixture
def s3_parts(s3):
    """`TABLE` on the throwaway S3 as one file and as three parts with their manifest."""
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


@live
def test_duckdb_reads_the_parts_in_place(direct_engine, s3, s3_parts):
    one, several, _ = s3_parts
    ops = chain(s3.put(NAMES))
    assert shape(direct_engine.preview(several, [], limit=100, use_cache=False)) == shape(direct_engine.preview(one, [], limit=100, use_cache=False))
    got = sorted(direct_engine.preview(several, ops, limit=100, use_cache=False).rows, key=lambda r: r["name"])
    assert got == sorted(direct_engine.preview(one, ops, limit=100, use_cache=False).rows, key=lambda r: r["name"])
    assert direct_engine.count_rows(several, [], at_most=100) == 12
    # `direct_engine` fails the test at the first download: every part was read where it is


@live
def test_duckdb_in_place_meets_a_part_that_is_gone_when_a_query_reaches_it(direct_engine, s3, s3_parts):
    """The files of a list are opened as the query reaches them, and five rows are all in the first part: the
    first rows ask for every part all the same (parts.require_all), as a count, which needs them, says it."""
    _, several, keys = s3_parts
    s3.delete_object(several.bucket, keys[1])
    for limit, ask in ((5, []), (100, []), (5, [{"type": "limit", "params": {"n": 3}}])):
        with pytest.raises(parts.PartMissingError) as broken:
            direct_engine.preview(several, ask, limit=limit, use_cache=False)
        assert (broken.value.key, broken.value.part) == (several.key, keys[1])
    with pytest.raises(parts.PartMissingError) as broken:
        direct_engine.count_rows(several, [], at_most=100)
    assert (broken.value.key, broken.value.part) == (several.key, keys[1])
    assert several.bucket not in str(broken.value)  # the storage's own address stays out of the sentence


@live
def test_the_first_rows_of_many_parts_are_in_order_and_open_the_first_part_only(direct_engine, s3, monkeypatch):
    bucket, folder = os.environ["S3_TEST_BUCKET"], f"zz-{uuid.uuid4().hex[:8]}"
    table = pl.DataFrame({"id": range(12_000), "word": [f"w{i % 7}" for i in range(12_000)]})
    pieces = [(f"datasets/{folder}/run-{i}/000000.parquet", table.slice(i * 1000, 1000)) for i in range(12)]
    for key, df in pieces:
        s3.put(df, key)
    path = tempfile.mkstemp(suffix=".json")[1]
    with open(path, "wb") as f:
        f.write(manifest_of(pieces))
    several = DataSource(bucket=bucket, key=f"datasets/{folder}/20261130T020000Z-0000000b.parts.json")
    s3.upload_file(path, bucket, several.key)
    os.remove(path)
    heads = []
    asks = s3.object_exists
    monkeypatch.setattr(s3, "object_exists", lambda bucket, key: heads.append(key) or asks(bucket, key))
    parts.require_all(s3, several, [key for key, _ in pieces])
    assert heads == [], "one listing says it for all the parts"
    keep = [{"type": "filter", "params": {"column": "word", "operator": "eq", "value": "w3"}}]
    for limit in (10, 101, 501, 2500):
        assert [r["id"] for r in direct_engine.preview(several, [], limit=limit, use_cache=False).rows] == list(range(limit))
        got = [r["id"] for r in direct_engine.preview(several, keep, limit=limit, use_cache=False).rows]
        assert got == list(range(3, 12_000, 7))[:limit]
    sort = [{"type": "sort", "params": {"by": ["id"], "descending": True}}]
    assert [r["id"] for r in direct_engine.preview(several, sort, limit=101, use_cache=False).rows] == list(range(11_999, 11_898, -1))


def test_every_part_is_asked_once_a_minute_and_a_doubt_is_no_absence():
    class Asked:
        def __init__(self, answers):
            self.answers, self.asked = answers, []

        def object_exists(self, bucket, key):
            self.asked.append(key)
            answer = self.answers.get(key, True)
            if isinstance(answer, Exception):
                raise answer
            return answer

    source, keys = DataSource(bucket="b", key="datasets/77/x.parts.json"), [f"datasets/77/{i}.parquet" for i in range(20)]
    fine = Asked({keys[3]: ConnectionError("down")})
    parts.require_all(fine, source, keys)
    parts.require_all(fine, source, keys)
    assert sorted(fine.asked) == sorted(keys)
    parts.forget()
    gone = Asked({keys[7]: False, keys[9]: False})
    for _ in range(2):  # an absence is never remembered
        with pytest.raises(parts.PartMissingError) as broken:
            parts.require_all(gone, source, keys)
        assert broken.value.part == keys[7]
    assert len(gone.asked) == 40

    class Lists(Asked):
        """A storage that lists: what it shows is there, what it does not is asked for."""
        folders: list = []
        shows = keys[:12] + ["datasets/77/an-older-one.parquet"]

        def list_objects(self, bucket, prefix=""):
            self.folders = [*self.folders, prefix]
            return [{"Key": k} for k in self.shows]

    parts.forget()
    lists = Lists({})
    parts.require_all(lists, source, keys)
    assert lists.folders == ["datasets/77/"] and sorted(lists.asked) == sorted(keys[12:])
    parts.forget()
    with pytest.raises(parts.PartMissingError) as broken:
        parts.require_all(Lists({keys[15]: False}), source, keys)
    assert broken.value.part == keys[15]
    parts.forget()
    apart = Lists({})  # parts with no folder in common: the whole bucket is never listed
    parts.require_all(apart, source, ["a/1.parquet", "b/2.parquet"])
    assert apart.folders == [] and sorted(apart.asked) == ["a/1.parquet", "b/2.parquet"]
    parts.forget()
    parts.require_all(Asked({}), DataSource(bucket="b", key="datasets/77/one.parquet"), ["datasets/77/one.parquet"])
    parts.require_all(object(), source, keys)


@live
def test_polars_reads_the_parts_in_place(direct_polars, s3, s3_parts):
    one, several, _ = s3_parts
    assert shape(direct_polars.preview(several, [], limit=100, use_cache=False)) == shape(direct_polars.preview(one, [], limit=100, use_cache=False))
    assert direct_polars.count(several) == 12
    assert direct_polars.count_rows(several, [{"type": "filter", "params": {"column": "country", "operator": "eq", "value": "IT"}}], at_most=100) == 4
    assert direct_polars.downloads == [], "read while someone waits: nothing is downloaded"


@live
def test_polars_in_place_says_which_part_is_gone(direct_polars, s3, s3_parts):
    _, several, keys = s3_parts
    s3.delete_object(several.bucket, keys[2])
    with pytest.raises(parts.PartMissingError) as broken:
        direct_polars.count(several)
    assert (broken.value.key, broken.value.part) == (several.key, keys[2])
