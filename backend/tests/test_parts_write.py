"""Writing a datasource in parts (docs/specs/incremental-parts-write.md): the manifest written
by its one writer, and the compaction.

What is defended: a manifest a writer leaves is one every reader takes; a compaction gives one
file with exactly the rows the parts hold, sorted by the datasource's sort keys when it has
them and in the parts' order otherwise; it uploads nothing when it cannot be right; it never
deletes, it says what is no longer needed.
"""
from __future__ import annotations

import polars as pl
import pytest

from app.core import config
from app.engine import duckdb_budget, parts, parts_write
from app.engine.base import DataSource
from app.engine.duckdb_engine import DuckDBEngine
from app.engine.polars_engine import PolarsEngine
from tests.conftest import BUCKET, upload_df
from tests.test_parts_read import CUTS, TABLE, in_parts

FILE = "datasets/77/20261201T030000Z-0000000b.parquet"


@pytest.fixture(autouse=True)
def nothing_remembered():
    parts.forget()
    yield
    parts.forget()


def read(storage, key: str, tmp_path) -> pl.DataFrame:
    local = tmp_path / "read.parquet"
    storage.download_file(BUCKET, key, str(local))
    return pl.read_parquet(local)


# ── the manifest's one writer ─────────────────────────────────────────────────────────────
def listed(n: int = 2) -> list[parts.Part]:
    return [parts.Part(f"datasets/12/run-{i}/000000.parquet", rows=10 + i, bytes=1000 + i) for i in range(n)]


COLUMNS = [{"name": "id", "dtype": "Int64"}, {"name": "amount", "dtype": "Float64"}]
KEY = "datasets/12/20261201T020000Z-5e6f7a8b.parts.json"


def test_what_the_writer_leaves_is_what_the_reader_reads(storage):
    written = parts.write(storage, BUCKET, KEY, listed(3), COLUMNS, cursor={"column": "id", "max": 33})
    parts.forget()
    back = parts.load(storage, BUCKET, KEY)
    assert back == written
    assert back.rows == 10 + 11 + 12 and back.keys == [p.key for p in listed(3)]
    assert list(back.columns) == COLUMNS and back.cursor == {"column": "id", "max": 33}


def test_a_manifest_with_no_cursor_carries_none(storage):
    parts.write(storage, BUCKET, KEY, listed(), COLUMNS)
    parts.forget()
    assert parts.load(storage, BUCKET, KEY).cursor is None


def test_the_writer_refuses_what_a_reader_would_refuse_and_writes_nothing(storage):
    twice = [listed()[0], listed()[0]]
    with pytest.raises(parts.ManifestError, match="is listed twice"):
        parts.write(storage, BUCKET, KEY, twice, COLUMNS)
    with pytest.raises(parts.ManifestError, match="it names no columns"):
        parts.write(storage, BUCKET, KEY, listed(), [])
    with pytest.raises(ValueError, match="not a manifest's key"):
        parts.write(storage, BUCKET, "datasets/12/x.parquet", listed(), COLUMNS)
    assert not storage.blobs


def test_a_list_longer_than_the_installations_ceiling_is_refused_asking_for_a_compaction(storage, monkeypatch):
    monkeypatch.setattr(config.get_settings().ingest, "max_parts", 3)
    parts.write(storage, BUCKET, KEY, listed(3), COLUMNS)  # at the ceiling: taken
    other = KEY.replace("5e6f7a8b", "00000001")
    with pytest.raises(parts.TooManyPartsError) as refused:
        parts.write(storage, BUCKET, other, listed(4), COLUMNS)
    assert "4 parts, more than the 3 allowed" in str(refused.value) and "Compact it first" in str(refused.value)
    assert not storage.exists(BUCKET, other)


# ── compaction ────────────────────────────────────────────────────────────────────────────
def test_with_no_sort_keys_the_file_is_the_parts_in_the_order_they_were_added(storage, tmp_path):
    several = in_parts(storage)
    result = parts_write.compact(storage, BUCKET, several.key, FILE)
    assert result["compacted"] is True and result["key"] == FILE
    assert result["rows"] == TABLE.height and result["parts"] == len(CUTS) and result["sorted_by"] == []
    assert result["columns"] == [{"name": n, "dtype": str(t)} for n, t in TABLE.schema.items()]
    assert read(storage, FILE, tmp_path).equals(TABLE)  # row for row, column for column, type for type


def test_with_sort_keys_the_same_rows_come_out_in_the_keys_order_nulls_last(storage, tmp_path):
    several = in_parts(storage)
    result = parts_write.compact(storage, BUCKET, several.key, FILE, sort_keys=["country", "amount"])
    assert result["sorted_by"] == ["country", "amount"]
    written = read(storage, FILE, tmp_path)
    wanted = TABLE.sort(["country", "amount"], nulls_last=True)
    assert written.select("country", "amount").equals(wanted.select("country", "amount"))
    # the same rows, whatever their order
    assert written.sort("id").equals(TABLE.sort("id"))
    assert written.schema == TABLE.schema


def test_a_sort_key_repeated_or_blank_counts_once(storage, tmp_path):
    several = in_parts(storage)
    result = parts_write.compact(storage, BUCKET, several.key, FILE, sort_keys=[" qty ", "", "qty"])
    assert result["sorted_by"] == ["qty"]


def test_a_sort_key_that_is_no_column_is_refused_and_nothing_is_written(storage):
    several = in_parts(storage)
    with pytest.raises(parts_write.CompactionError) as refused:
        parts_write.compact(storage, BUCKET, several.key, FILE, sort_keys=["country", "region"])
    assert str(refused.value) == "This datasource cannot be compacted: its sort key region is not one of its columns."
    assert not storage.exists(BUCKET, FILE)


def test_what_it_drops_is_the_manifest_and_every_part_and_it_deletes_none(storage):
    several = in_parts(storage)
    before = set(storage.blobs)
    result = parts_write.compact(storage, BUCKET, several.key, FILE)
    manifest = parts.load(storage, BUCKET, several.key)
    assert result["dropped"] == [several.key, *manifest.keys]
    assert set(storage.blobs) == before | {(BUCKET, FILE)}  # the deletions are the gateway's


def test_a_datasource_of_one_file_is_left_as_it_is(storage):
    class OnlyAsked:
        def __getattr__(self, name):
            raise AssertionError(f"a datasource of one file asked the storage for {name}")

    one = "datasets/77/20261130T020000Z-0000000a.parquet"
    assert parts_write.compact(OnlyAsked(), BUCKET, one, FILE) == {"compacted": False, "key": one, "parts": 1, "dropped": []}


def test_a_part_that_is_gone_fails_naming_it_and_uploads_nothing(storage):
    several = in_parts(storage)
    gone = parts.load(storage, BUCKET, several.key).keys[1]
    storage.delete_object(BUCKET, gone)
    with pytest.raises(parts.PartMissingError) as broken:
        parts_write.compact(storage, BUCKET, several.key, FILE)
    assert broken.value.part == gone and "Run a sync" in str(broken.value)
    assert not storage.exists(BUCKET, FILE)


def test_a_manifest_that_counts_rows_its_parts_do_not_hold_fails_and_uploads_nothing(storage):
    pieces = [(f"datasets/77/run-{i}/000000.parquet", TABLE.slice(a, b - a)) for i, (a, b) in enumerate(CUTS)]
    for key, df in pieces:
        upload_df(storage, df, key)
    key = "datasets/77/20261130T020000Z-0000000a.parts.json"
    # the list says one row more than the first part holds
    wrong = [parts.Part(k, rows=df.height + (1 if i == 0 else 0), bytes=1) for i, (k, df) in enumerate(pieces)]
    parts.write(storage, BUCKET, key, wrong, [{"name": n, "dtype": str(t)} for n, t in TABLE.schema.items()])
    with pytest.raises(parts_write.CompactionError, match="wrote 12 rows and this datasource holds 13"):
        parts_write.compact(storage, BUCKET, key, FILE)
    assert not storage.exists(BUCKET, FILE)


def test_the_file_is_not_written_over_a_manifests_key_or_a_key_that_is_no_parquet(storage):
    several = in_parts(storage)
    for wrong in ("datasets/77/x.parts.json", "datasets/77/x.csv"):
        with pytest.raises(ValueError):
            parts_write.compact(storage, BUCKET, several.key, wrong)


def test_the_file_is_never_written_over_a_part(storage):
    several = in_parts(storage)
    part = parts.load(storage, BUCKET, several.key).keys[0]
    before = dict(storage.blobs)
    with pytest.raises(ValueError, match="one of the parts"):
        parts_write.compact(storage, BUCKET, several.key, part)
    assert storage.blobs == before


def test_a_file_with_other_columns_than_the_datasources_is_not_uploaded(storage):
    pieces = [(f"datasets/77/run-{i}/000000.parquet", TABLE.slice(a, b - a)) for i, (a, b) in enumerate(CUTS)]
    for key, df in pieces:
        upload_df(storage, df, key)
    key = "datasets/77/20261130T020000Z-0000000a.parts.json"
    # the list names a column the files do not have, and misses one they have
    columns = [{"name": n, "dtype": str(t)} for n, t in TABLE.schema.items() if n != "note"] + [{"name": "region", "dtype": "String"}]
    parts.write(storage, BUCKET, key, [parts.Part(k, df.height, 1) for k, df in pieces], columns)
    with pytest.raises(parts_write.CompactionError, match="other columns than this datasource has"):
        parts_write.compact(storage, BUCKET, key, FILE)
    assert not storage.exists(BUCKET, FILE)


def test_the_progress_says_reading_and_then_saving(storage):
    several = in_parts(storage)
    seen = []
    parts_write.compact(storage, BUCKET, several.key, FILE, progress=lambda phase, **counts: seen.append((phase, counts)))
    assert seen == [("reading", {"rows": 12}), ("saving", {"rows": 12})]


@pytest.mark.parametrize("engine", [PolarsEngine, DuckDBEngine])
def test_the_engines_read_the_compacted_file_as_they_read_the_parts(storage, fredis, engine):
    from app.engine.cache import StepCache

    several = in_parts(storage)
    reader = engine(storage=storage, cache=StepCache(storage, redis_client=fredis))
    before = reader.preview(several, [], limit=100, use_cache=False)
    parts_write.compact(storage, BUCKET, several.key, FILE)
    after = reader.preview(DataSource(bucket=BUCKET, key=FILE), [], limit=100, use_cache=False)
    assert [(c.name, c.dtype) for c in after.columns] == [(c.name, c.dtype) for c in before.columns]
    assert after.rows == before.rows


def test_the_row_groups_are_no_larger_than_the_installations_setting(storage, tmp_path, monkeypatch):
    import pyarrow.parquet as pq

    monkeypatch.setattr(config.get_settings().ingest, "parquet_row_group_rows", 2048)
    table = pl.DataFrame({"id": list(range(10_000)), "k": [i % 7 for i in range(10_000)]})
    pieces = [("datasets/78/run-0/000000.parquet", table.slice(0, 6_000)), ("datasets/78/run-1/000000.parquet", table.slice(6_000))]
    for key, df in pieces:
        upload_df(storage, df, key)
    key = "datasets/78/20261130T020000Z-0000000a.parts.json"
    parts.write(storage, BUCKET, key, [parts.Part(k, df.height, 1) for k, df in pieces],
                [{"name": n, "dtype": str(t)} for n, t in table.schema.items()])
    parts_write.compact(storage, BUCKET, key, "datasets/78/one.parquet")
    local = tmp_path / "one.parquet"
    storage.download_file(BUCKET, "datasets/78/one.parquet", str(local))
    meta = pq.read_metadata(local)
    sizes = [meta.row_group(i).num_rows for i in range(meta.num_row_groups)]
    # DuckDB closes a row group once it holds that many rows: about the size, never one group
    assert sum(sizes) == 10_000 and meta.num_row_groups >= 3 and max(sizes) < 2 * 2048
    assert pl.read_parquet(local).equals(table)


def test_a_table_larger_than_the_memory_budget_is_still_compacted_and_sorted(storage, tmp_path, monkeypatch):
    """The sort is out of core: a table of some 85 MB in memory is sorted and written within a
    budget of 64 MiB, spilling to the connection's temporary directory (some 70 MB of it,
    measured). Below a few tens of megabytes DuckDB does not work at all, sort or no sort:
    the engine's budget never goes under 256 MiB."""
    rows = 1_200_000
    table = pl.select(id=pl.int_range(rows)).with_columns(
        k=(pl.col("id") * 7919) % rows,
        text=pl.format("row-{}-{}", pl.col("id"), pl.lit("x" * 48)),
    )
    half = rows // 2
    pieces = [("datasets/79/run-0/000000.parquet", table.slice(0, half)), ("datasets/79/run-1/000000.parquet", table.slice(half))]
    for key, df in pieces:
        upload_df(storage, df, key)
    key = "datasets/79/20261130T020000Z-0000000a.parts.json"
    parts.write(storage, BUCKET, key, [parts.Part(k, df.height, 1) for k, df in pieces],
                [{"name": n, "dtype": str(t)} for n, t in table.schema.items()])
    monkeypatch.setattr(duckdb_budget, "budget", lambda: (64, 1))  # 64 MiB, one thread
    result = parts_write.compact(storage, BUCKET, key, "datasets/79/one.parquet", sort_keys=["k"])
    assert result["rows"] == rows
    written = read(storage, "datasets/79/one.parquet", tmp_path)
    assert written["k"].is_sorted() and written["k"].n_unique() == table["k"].n_unique()
    assert written["id"].sum() == table["id"].sum()


# ── the task and its route ───────────────────────────────────────────────────────────────
def test_the_task_answers_with_the_file_and_with_what_is_no_longer_needed(storage, monkeypatch):
    import app.utils
    from app.tasks.jobs import compact_task

    monkeypatch.setattr(app.utils, "get_storage_service", lambda: storage)
    several = in_parts(storage)
    manifest = parts.load(storage, BUCKET, several.key)
    result = compact_task(BUCKET, several.key, FILE, ["id"])
    assert result["status"] == "success" and result["compacted"] is True
    assert (result["output_key"], result["rows_written"], result["parts"]) == (FILE, 12, 3)
    assert result["sorted_by"] == ["id"] and [c["name"] for c in result["columns"]] == TABLE.columns
    assert result["dropped"] == [several.key, *manifest.keys]


def test_the_task_on_a_datasource_of_one_file_writes_nothing_and_says_so(storage, monkeypatch):
    import app.utils
    from app.tasks.jobs import compact_task

    monkeypatch.setattr(app.utils, "get_storage_service", lambda: storage)
    one = upload_df(storage, TABLE, "datasets/77/20261130T020000Z-0000000a.parquet")
    result = compact_task(BUCKET, one.key, FILE)
    assert result["compacted"] is False and result["dropped"] == [] and "output_key" not in result
    assert not storage.exists(BUCKET, FILE)


@pytest.mark.parametrize("key, output_key", [
    ("datasets/77/a.parts.json", "out/x.parquet"),                 # the file goes under the datasets
    ("datasets/77/a.parts.json", "datasets/77/x.parts.json"),      # never over a manifest's key
    ("datasets/77/a.parts.json", "datasets/77/x.csv"),
    ("cache/ab12.parquet", "datasets/77/x.parquet"),               # only a datasource is compacted
])
def test_the_route_takes_only_keys_of_the_datasets(key, output_key, monkeypatch):
    from fastapi import HTTPException

    from app.api.routes import files
    from app.tasks import jobs

    monkeypatch.setattr(jobs.compact_task, "delay", lambda **_: pytest.fail("nothing is queued"))
    with pytest.raises(HTTPException) as refused:
        files.compact(files.CompactRequest(key=key, output_key=output_key))
    assert refused.value.status_code == 422


def test_the_route_queues_the_task_with_the_datasources_sort_keys(monkeypatch):
    from types import SimpleNamespace

    from app.api.routes import files
    from app.tasks import jobs

    queued = {}
    monkeypatch.setattr(jobs.compact_task, "delay", lambda **kwargs: queued.update(kwargs) or SimpleNamespace(id="t-1"))
    bucket = config.get_settings().storage.bucket
    answer = files.compact(files.CompactRequest(key="datasets/77/a.parts.json", output_key=FILE, bucket=bucket, sort_keys=["id"]))
    assert (answer.task_id, answer.status) == ("t-1", "submitted")
    assert queued == {"bucket": bucket, "key": "datasets/77/a.parts.json", "output_key": FILE, "sort_keys": ["id"]}
    # without a bucket it is the engine's own; another one is refused, as for a link
    queued.clear()
    files.compact(files.CompactRequest(key="datasets/77/a.parts.json", output_key=FILE))
    assert queued["bucket"] == bucket
    from fastapi import HTTPException

    with pytest.raises(HTTPException) as refused:
        files.compact(files.CompactRequest(key="datasets/77/a.parts.json", output_key=FILE, bucket="someone-elses"))
    assert refused.value.status_code == 422
