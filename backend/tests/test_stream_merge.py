"""A consumer's small parts merged (docs/specs/stream-compaction.md): the engine's two steps.

What is defended: the run a merge takes (the trailing small parts, enough of them; near the
ceiling the last ones whatever their size); the merged file holds the rows of its parts, in
their order, with their types, and the datasource is not touched; the swap puts it in their
place keeping the parts before and after it (a batch committed between the two steps); a list
that moved (a compaction, another merge) refuses the swap and writes nothing; the append at the
ceiling is a 409 the pod waits on, not a refusal for good.
"""
from __future__ import annotations

import polars as pl
import pyarrow.parquet as pq
import pytest
from fastapi import HTTPException

from app.api.routes import files
from app.core import config
from app.engine import parts, parts_write
from tests.test_parts_read import TABLE
from tests.test_stream_part_append import engine_storage, own, put  # noqa: F401 — the fixture

DS = "datasets/41"


def name(n: int) -> str:
    return f"{DS}/20261207T0200{n:02d}Z-000000{n:02x}.parts.json"


def grow(storage, n: int, size: int = 2) -> str:
    """A datasource of `n` batches of `size` rows each, as a consumer leaves it: its list's key."""
    key = ""
    for i in range(n):
        manifest = name(i)
        put(storage, TABLE.slice(i * size, size), parts_write.part_key_of(manifest))
        key = files.append_part(files.AppendPartRequest(key=key, part_key=parts_write.part_key_of(manifest),
                                                        manifest_key=manifest))["key"]
    return key


def rows_of(storage, key: str, tmp_path) -> pl.DataFrame:
    manifest = parts.load(storage, own(), key)
    frames = []
    for i, k in enumerate(manifest.keys):
        path = tmp_path / f"p{i}.parquet"
        storage.download_file(own(), k, str(path))
        frames.append(pl.read_parquet(path))
    return pl.concat(frames)


def test_the_run_is_the_trailing_small_parts_and_near_the_ceiling_the_last_ones():
    def m(*sizes):
        return parts.Manifest("k.parts.json", 0, (), tuple(parts.Part(f"p{i}", 1, s) for i, s in enumerate(sizes)))

    keys = lambda chosen: [p.key for p in chosen]  # noqa: E731
    assert keys(parts_write.tail_to_merge(m(500, 10, 10, 10), 100, 3, 64)) == ["p1", "p2", "p3"]
    assert keys(parts_write.tail_to_merge(m(500, 10, 10), 100, 3, 64)) == []  # not enough yet
    assert keys(parts_write.tail_to_merge(m(10, 500, 10, 10, 10), 100, 3, 64)) == ["p2", "p3", "p4"]
    # near the ceiling: the last ones, large or not
    assert keys(parts_write.tail_to_merge(m(500, 500, 500, 10), 100, 3, 5)) == ["p1", "p2", "p3"]
    assert keys(parts_write.tail_to_merge(m(500, 500, 500, 10), 100, 3, 64)) == []
    # a ceiling under `at_least`: the last ones all the same, never nothing at the ceiling
    assert keys(parts_write.tail_to_merge(m(500, 500, 500, 500), 100, 12, 4)) == ["p0", "p1", "p2", "p3"]


def test_the_merge_keeps_rows_order_and_types_and_the_swap_keeps_a_batch_committed_meanwhile(engine_storage, tmp_path):
    storage, _ = engine_storage
    key = grow(storage, 5)
    before = rows_of(storage, key, tmp_path)
    merged_list = name(50)
    merged_part = parts_write.part_key_of(merged_list)
    got = files.merge_tail(files.MergeTailRequest(key=key, part_key=merged_part, below_bytes=1 << 30, at_least=4))
    assert got["merged"] and len(got["replaced"]) == 5 and got["part"]["rows"] == 10
    assert parts.load(storage, own(), key).keys == got["replaced"]  # the datasource is not touched
    # a batch committed between the two steps
    later = name(6)
    put(storage, TABLE.slice(10, 2), parts_write.part_key_of(later))
    key = files.append_part(files.AppendPartRequest(key=key, part_key=parts_write.part_key_of(later), manifest_key=later))["key"]
    swapped = files.replace_parts(files.ReplacePartsRequest(key=key, replaced=got["replaced"], part=got["part"],
                                                            manifest_key=merged_list))
    assert (swapped["key"], swapped["rows"], swapped["parts"]) == (merged_list, 12, 2)
    after = rows_of(storage, merged_list, tmp_path)
    assert after.schema == before.schema
    assert after.head(10).equals(before) and after.tail(2).equals(TABLE.slice(10, 2))


def test_nothing_to_merge_writes_nothing(engine_storage):
    storage, _ = engine_storage
    key = grow(storage, 2)
    part = parts_write.part_key_of(name(51))
    assert files.merge_tail(files.MergeTailRequest(key=key, part_key=part, below_bytes=1 << 30, at_least=4)) == {"merged": False}
    assert not storage.exists(own(), part)


def test_a_list_that_moved_refuses_the_swap_and_writes_nothing(engine_storage):
    storage, _ = engine_storage
    key = grow(storage, 4)
    merged_list = name(52)
    got = files.merge_tail(files.MergeTailRequest(key=key, part_key=parts_write.part_key_of(merged_list),
                                                  below_bytes=1 << 30, at_least=2))
    # another list now: the parts are not a run of it (as after a compaction or another merge)
    other = name(53)
    parts.write(storage, own(), other, list(parts.load(storage, own(), key).parts)[1:], list(parts.load(storage, own(), key).columns))
    with pytest.raises(HTTPException) as refused:
        files.replace_parts(files.ReplacePartsRequest(key=other, replaced=got["replaced"], part=got["part"], manifest_key=merged_list))
    assert refused.value.status_code == 409 and not storage.exists(own(), merged_list)


def test_the_merged_part_stays_in_the_datasources_folder(engine_storage):
    storage, _ = engine_storage
    key = grow(storage, 2)
    with pytest.raises(HTTPException) as refused:
        files.merge_tail(files.MergeTailRequest(key=key, part_key="datasets/42/20261207T020000Z-00000001/000000.parquet",
                                                below_bytes=1 << 30, at_least=2))
    assert refused.value.status_code == 422


def test_an_append_at_the_ceiling_is_a_409_to_wait_on(engine_storage, monkeypatch):
    storage, _ = engine_storage
    monkeypatch.setattr(config.get_settings().ingest, "max_parts", 2)
    key = grow(storage, 2)
    third = name(9)
    put(storage, TABLE.slice(0, 1), parts_write.part_key_of(third))
    with pytest.raises(HTTPException) as refused:
        files.append_part(files.AppendPartRequest(key=key, part_key=parts_write.part_key_of(third), manifest_key=third))
    assert refused.value.status_code == 409 and "more than the 2 allowed" in refused.value.detail
