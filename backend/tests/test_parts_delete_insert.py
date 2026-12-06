"""Delete and insert on a datasource in parts (docs/specs/delete-insert.md, `parts-delete-insert`).

What is defended: every row held whose key is among the new rows' keys leaves the datasource
and every new row comes in, NULL meeting NULL; only the parts holding such a key are written
again, the others stay the very objects they were; a part left with no rows leaves the list;
repeated keys are all kept and counted; the types of the rows are kept; nothing is uploaded
that cannot be right, the manifest is written last, and what is no longer needed is said.
"""
from __future__ import annotations

import datetime as dt

import polars as pl
import pytest

from app.engine import parts, parts_write
from tests.conftest import BUCKET, upload_df

ONE = "datasets/77/20261201T010000Z-00000001.parquet"
SCHEMA = {"id": pl.Int64, "region": pl.String, "amount": pl.Float64, "at": pl.Datetime("ms")}
T0 = dt.datetime(2026, 12, 1, 8, 0)


def frame(rows: list[tuple]) -> pl.DataFrame:
    return pl.DataFrame([(i, r, a, T0 + dt.timedelta(minutes=a)) for i, r, a in rows], schema=SCHEMA, orient="row")


def run_key(n: int) -> str:
    return f"datasets/77/202612{n:02d}T020000Z-000000{n:02x}.parts.json"


def rows_file(tmp_path, df: pl.DataFrame, name: str = "new.parquet") -> str:
    path = tmp_path / name
    df.write_parquet(path)
    return str(path)


@pytest.fixture(autouse=True)
def nothing_remembered():
    parts.forget()
    yield
    parts.forget()


def held(storage, key: str, tmp_path) -> list[tuple]:
    """Every row of the datasource at `key`, sorted (the order of a delete and insert is the parts')."""
    frames = []
    for i, part_key in enumerate(parts.load(storage, BUCKET, key).keys if parts.is_manifest(key) else [key]):
        local = tmp_path / f"held-{i}.parquet"
        storage.download_file(BUCKET, part_key, str(local))
        frames.append(pl.read_parquet(local))
    df = pl.concat(frames)
    assert df.schema == pl.Schema(SCHEMA)  # the types are the datasource's own, the ms included
    return sorted(df.select("id", "region", "amount").rows(), key=lambda r: (r[0], r[1] or "", r[2]))


def three_parts(storage, tmp_path) -> str:
    """A datasource of three parts: (1 n, 2 s, 2 s) · (3 NULL, 4 e) · (5 w)."""
    upload_df(storage, frame([(1, "n", 1.0), (2, "s", 2.0), (2, "s", 3.0)]), ONE)
    key = parts_write.append(storage, BUCKET, ONE, rows_file(tmp_path, frame([(3, None, 4.0), (4, "e", 5.0)]), "a1.parquet"), run_key(1))["key"]
    return parts_write.append(storage, BUCKET, key, rows_file(tmp_path, frame([(5, "w", 6.0)]), "a2.parquet"), run_key(2))["key"]


def test_the_rows_of_the_keys_that_arrive_are_replaced_and_only_their_parts_are_written_again(storage, tmp_path):
    key = three_parts(storage, tmp_path)
    before = parts.load(storage, BUCKET, key)
    result = parts_write.delete_insert(storage, BUCKET, key, rows_file(tmp_path, frame([(2, "s", 20.0), (6, "x", 7.0)])),
                                       run_key(3), ["id", "region"])

    assert result["appended"] is True and result["key"] == run_key(3)
    assert (result["rows_added"], result["rows_deleted"], result["parts_rewritten"], result["duplicate_keys"]) == (2, 2, 1, 0)
    assert result["rows"] == 6 and result["parts"] == 4
    assert held(storage, result["key"], tmp_path) == [
        (1, "n", 1.0), (2, "s", 20.0), (3, None, 4.0), (4, "e", 5.0), (5, "w", 6.0), (6, "x", 7.0)]
    after = parts.load(storage, BUCKET, result["key"])
    # the first part (the one file) is written again, the other two are the very same objects
    assert after.keys[0] == run_key(3)[: -len(parts.MANIFEST_SUFFIX)] + "/rewritten-000000.parquet"
    assert after.keys[1:3] == before.keys[1:3]
    assert after.keys[3] == parts_write.part_key_of(run_key(3))
    # dropped: the list before and the object the first part was rewritten from
    assert result["dropped"] == [key, ONE]


def test_null_meets_null_in_a_key(storage, tmp_path):
    key = three_parts(storage, tmp_path)
    result = parts_write.delete_insert(storage, BUCKET, key, rows_file(tmp_path, frame([(3, None, 40.0)])), run_key(3),
                                       ["id", "region"])
    assert result["rows_deleted"] == 1
    assert (3, None, 40.0) in held(storage, result["key"], tmp_path)
    assert (3, None, 4.0) not in held(storage, result["key"], tmp_path)


def test_a_part_left_with_no_rows_leaves_the_list(storage, tmp_path):
    key = three_parts(storage, tmp_path)
    result = parts_write.delete_insert(storage, BUCKET, key, rows_file(tmp_path, frame([(5, "w", 60.0)])), run_key(3), ["id"])
    after = parts.load(storage, BUCKET, result["key"])
    assert result["parts"] == 3 and len(after.keys) == 3
    assert parts_write.part_key_of(run_key(2)) not in after.keys
    assert parts_write.part_key_of(run_key(2)) in result["dropped"]
    assert not any("rewritten" in k for k in after.keys)  # nothing to write: the part simply left


def test_keys_that_are_not_held_rewrite_nothing(storage, tmp_path):
    key = three_parts(storage, tmp_path)
    before = parts.load(storage, BUCKET, key).keys
    result = parts_write.delete_insert(storage, BUCKET, key, rows_file(tmp_path, frame([(9, "z", 9.0)])), run_key(3), ["id"])
    assert (result["rows_deleted"], result["parts_rewritten"]) == (0, 0)
    assert parts.load(storage, BUCKET, result["key"]).keys == [*before, parts_write.part_key_of(run_key(3))]
    assert result["dropped"] == [key]


def test_repeated_keys_are_all_kept_and_counted(storage, tmp_path):
    key = three_parts(storage, tmp_path)
    new = frame([(2, "s", 21.0), (2, "s", 22.0), (7, "q", 8.0), (7, "q", 9.0), (8, "r", 1.0)])
    result = parts_write.delete_insert(storage, BUCKET, key, rows_file(tmp_path, new), run_key(3), ["id", "region"])
    assert result["duplicate_keys"] == 2 and result["rows_deleted"] == 2
    rows = held(storage, result["key"], tmp_path)
    assert [r for r in rows if r[0] in (2, 7)] == [(2, "s", 21.0), (2, "s", 22.0), (7, "q", 8.0), (7, "q", 9.0)]


def test_a_datasource_that_is_one_file_becomes_parts(storage, tmp_path):
    upload_df(storage, frame([(1, "n", 1.0), (2, "s", 2.0)]), ONE)
    result = parts_write.delete_insert(storage, BUCKET, ONE, rows_file(tmp_path, frame([(1, "n", 10.0)])), run_key(1), ["id"])
    assert held(storage, result["key"], tmp_path) == [(1, "n", 10.0), (2, "s", 2.0)]
    assert result["dropped"] == [ONE]  # the one file was written again without the key


def test_twice_the_same_rows_leave_the_same_datasource(storage, tmp_path):
    key = three_parts(storage, tmp_path)
    new = rows_file(tmp_path, frame([(2, "s", 20.0), (3, None, 40.0)]))
    once = parts_write.delete_insert(storage, BUCKET, key, new, run_key(3), ["id", "region"])
    twice = parts_write.delete_insert(storage, BUCKET, once["key"], new, run_key(4), ["id", "region"])
    assert held(storage, twice["key"], tmp_path) == held(storage, once["key"], tmp_path)
    assert twice["rows"] == once["rows"] == 5  # two (2, s) and one (3, NULL) out, two rows in


def test_no_rows_write_nothing(storage, tmp_path):
    key = three_parts(storage, tmp_path)
    result = parts_write.delete_insert(storage, BUCKET, key, rows_file(tmp_path, frame([]).clear()), run_key(3), ["id"])
    assert result == {"appended": False, "key": key, "rows_added": 0, "rows_deleted": 0, "parts_rewritten": 0,
                      "duplicate_keys": 0, "dropped": []}
    assert (BUCKET, run_key(3)) not in storage.blobs


def test_the_first_rows_make_a_datasource(storage, tmp_path):
    result = parts_write.delete_insert(storage, BUCKET, "", rows_file(tmp_path, frame([(1, "n", 1.0)])), run_key(1), ["id"])
    assert result["parts"] == 1 and result["dropped"] == []
    assert held(storage, result["key"], tmp_path) == [(1, "n", 1.0)]


@pytest.mark.parametrize("keys, said", [
    ([], "needs the key's columns"),
    (["id", "id"], "names id more than once"),
    (["nope"], "nope are not columns of the new rows"),
    (["amount"], "amount cannot be part of a key"),
])
def test_a_key_that_cannot_be_is_refused_and_nothing_is_written(storage, tmp_path, keys, said):
    key = three_parts(storage, tmp_path)
    blobs = dict(storage.blobs)
    with pytest.raises(parts_write.DeleteInsertError, match=said):
        parts_write.delete_insert(storage, BUCKET, key, rows_file(tmp_path, frame([(1, "n", 1.0)])), run_key(3), keys)
    assert storage.blobs == blobs


def test_rows_with_other_columns_are_refused_as_for_an_append(storage, tmp_path):
    key = three_parts(storage, tmp_path)
    other = frame([(1, "n", 1.0)]).rename({"amount": "total"})
    with pytest.raises(parts_write.AppendError, match="added: total; removed: amount"):
        parts_write.delete_insert(storage, BUCKET, key, rows_file(tmp_path, other), run_key(3), ["id"])


def test_past_the_ceiling_it_asks_for_a_compaction_and_uploads_nothing(storage, tmp_path, monkeypatch):
    key = three_parts(storage, tmp_path)
    monkeypatch.setattr(parts, "max_parts", lambda: 3)
    blobs = dict(storage.blobs)
    with pytest.raises(parts.TooManyPartsError):
        parts_write.delete_insert(storage, BUCKET, key, rows_file(tmp_path, frame([(9, "z", 1.0)])), run_key(3), ["id"])
    assert storage.blobs == blobs


def test_the_cursor_is_the_greater_of_the_one_held_and_the_new_rows(storage, tmp_path):
    key = three_parts(storage, tmp_path)
    result = parts_write.delete_insert(storage, BUCKET, key, rows_file(tmp_path, frame([(2, "s", 99.0)])), run_key(3),
                                       ["id"], cursor_column="at")
    assert result["cursor"] == {"column": "at", "kind": "timestamp", "max": "2026-12-01 09:39:00.000", "unit": "ms"}


# ── a flow's output published into its datasource (`flow-output-modes`) ─────────────────────
def as_part(storage, df: pl.DataFrame, manifest_key: str) -> str:
    """The flow's output, written by its run where the new list's part goes."""
    part_key = parts_write.part_key_of(manifest_key)
    upload_df(storage, df, part_key)
    return part_key


def test_an_output_appended_is_one_more_part(storage, tmp_path):
    key = three_parts(storage, tmp_path)
    part = as_part(storage, frame([(9, "z", 9.0)]), run_key(3))
    result = parts_write.publish_part(storage, BUCKET, key, part, run_key(3), "append")
    assert (result["mode"], result["appended"], result["base_key"], result["key"]) == ("append", True, key, run_key(3))
    assert (result["rows"], result["rows_added"], result["parts"], result["compacted"]) == (7, 1, 4, False)
    assert result["dropped"] == [key]


def test_an_output_by_delete_and_insert_replaces_the_rows_of_its_keys_and_is_not_uploaded_again(storage, tmp_path, monkeypatch):
    key = three_parts(storage, tmp_path)
    part = as_part(storage, frame([(2, "s", 20.0)]), run_key(3))
    uploaded = []
    upload = storage.upload_file
    monkeypatch.setattr(storage, "upload_file", lambda path, bucket, k: (uploaded.append(k), upload(path, bucket, k))[1])
    result = parts_write.publish_part(storage, BUCKET, key, part, run_key(3), "delete_insert", keys=["id"])
    assert (result["rows_added"], result["rows_deleted"], result["rows"]) == (1, 2, 5)
    assert part not in uploaded and uploaded[-1] == run_key(3)  # the run's part is used where it is
    assert held(storage, result["key"], tmp_path) == [
        (1, "n", 1.0), (2, "s", 20.0), (3, None, 4.0), (4, "e", 5.0), (5, "w", 6.0)]


def test_an_output_compacted_after_the_run_is_one_file_and_everything_else_is_dropped(storage, tmp_path):
    key = three_parts(storage, tmp_path)
    before = parts.load(storage, BUCKET, key).keys
    part = as_part(storage, frame([(2, "s", 20.0)]), run_key(3))
    file_key = "datasets/77/20261203T030000Z-0000000c.parquet"
    result = parts_write.publish_part(storage, BUCKET, key, part, run_key(3), "delete_insert", keys=["id"],
                                      compact_to=file_key, sort_keys=["id"])
    assert (result["key"], result["parts"], result["compacted"], result["rows"]) == (file_key, 1, True, 5)
    assert held(storage, file_key, tmp_path) == [(1, "n", 1.0), (2, "s", 20.0), (3, None, 4.0), (4, "e", 5.0), (5, "w", 6.0)]
    # the old list, the new list, and every part of both: nothing the file needs
    assert set(result["dropped"]) == {key, run_key(3), part, ONE, *before[1:],
                                      run_key(3)[: -len(parts.MANIFEST_SUFFIX)] + "/rewritten-000000.parquet"}
    assert file_key not in result["dropped"]


def test_an_output_of_no_rows_changes_nothing(storage, tmp_path):
    key = three_parts(storage, tmp_path)
    part = as_part(storage, frame([]).clear(), run_key(3))
    result = parts_write.publish_part(storage, BUCKET, key, part, run_key(3), "append", compact_to="datasets/77/x.parquet")
    assert (result["appended"], result["key"], result["rows_added"], result["dropped"]) == (False, key, 0, [])
    assert (BUCKET, run_key(3)) not in storage.blobs


def test_the_first_output_makes_the_datasource(storage, tmp_path):
    part = as_part(storage, frame([(1, "n", 1.0)]), run_key(1))
    result = parts_write.publish_part(storage, BUCKET, "", part, run_key(1), "delete_insert", keys=["id"])
    assert (result["appended"], result["parts"], result["dropped"]) == (True, 1, [])


# ── the flow task and its route ───────────────────────────────────────────────────────────────
class _Engine:
    """Writes the given rows where the task says the output goes."""

    def __init__(self, storage, df):
        self.storage, self.df = storage, df

    def run(self, source, operations, destination):
        from app.engine.base import ColumnInfo, RunResult

        upload_df(self.storage, self.df, destination.key)
        return RunResult(destination=destination, rows_written=self.df.height,
                         columns=[ColumnInfo(name=n, dtype=str(t)) for n, t in self.df.schema.items()])


def test_the_flow_task_publishes_its_output_into_the_datasource_and_says_it(storage, tmp_path, monkeypatch):
    import app.tasks.jobs as jobs

    key = three_parts(storage, tmp_path)
    monkeypatch.setattr(jobs, "get_engine", lambda name=None: _Engine(storage, frame([(2, "s", 20.0), (2, "s", 21.0)])))
    monkeypatch.setattr(jobs, "get_storage_service", lambda: storage)
    out = jobs.transform_data_task(BUCKET, "in.parquet", [], parts_write.part_key_of(run_key(3)),
                                   publish_parts={"key": key, "manifest_key": run_key(3), "mode": "delete_insert",
                                                  "keys": ["id"], "compact_to": "", "sort_keys": []})
    assert out["publish"]["key"] == run_key(3) and out["publish"]["base_key"] == key
    # the notes of the run, as a refresh's
    assert (out["mode"], out["rows_written"], out["rows_deleted"], out["duplicate_keys"], out["parts"]) == ("delete_insert", 2, 2, 1, 4)


def test_with_a_contract_the_version_is_judged_before_it_is_compacted(storage, tmp_path, monkeypatch):
    import app.tasks.jobs as jobs
    from app.contracts import service

    key = three_parts(storage, tmp_path)
    monkeypatch.setattr(jobs, "get_engine", lambda name=None: _Engine(storage, frame([(9, "z", 9.0)])))
    monkeypatch.setattr(jobs, "get_storage_service", lambda: storage)
    judged = []
    monkeypatch.setattr(service, "check_before_publish", lambda bucket, k, contract: judged.append(k) or {"outcome": "failed"})
    out = jobs.transform_data_task(BUCKET, "in.parquet", [], parts_write.part_key_of(run_key(3)), contract={"rules": [1]},
                                   publish_parts={"key": key, "manifest_key": run_key(3), "mode": "append",
                                                  "compact_to": "datasets/77/c.parquet", "sort_keys": []})
    assert judged == [run_key(3)] and out["publish"]["compacted"] is False
    assert (BUCKET, "datasets/77/c.parquet") not in storage.blobs  # a refused version is not compacted


@pytest.mark.parametrize("publish, said", [
    ({"manifest_key": run_key(3), "mode": "append"}, None),
    ({"manifest_key": "datasets/77/x.parquet", "mode": "append"}, "new list's part"),
    ({"manifest_key": run_key(3), "mode": "delete_insert", "keys": [" "]}, "needs the key's columns"),
    ({"manifest_key": "cache/x.parts.json", "mode": "append"}, "new list.s part|Only a datasource"),
])
def test_the_route_sends_the_publish_as_a_keyword_of_its_own_and_refuses_what_could_write_elsewhere(monkeypatch, publish, said):
    from fastapi import HTTPException

    from app.api.models import TransformDataRequest
    from app.api.routes import tasks as route

    sent = {}
    monkeypatch.setattr(route, "transform_data_task",
                        type("T", (), {"delay": staticmethod(lambda **kw: sent.update(kw) or type("R", (), {"id": "t"})())}))
    manifest = publish["manifest_key"]
    output = parts_write.part_key_of(manifest) if parts.is_manifest(manifest) else "out/x.parquet"
    req = TransformDataRequest(bucket="b", input_key="in.parquet", output_key=output, operations=[], publish_parts=publish)
    if said is None:
        route.submit_transform_data_task(req)
        assert sent["publish_parts"]["mode"] == "append" and sent["output_key"] == output
    else:
        with pytest.raises(HTTPException, match=said):
            route.submit_transform_data_task(req)


def test_a_key_held_in_several_parts_leaves_every_one_of_them(storage, tmp_path):
    """A datasource never compacted, whose appends left the same key in several parts (a row
    changed at the source, read again by a modification time): every copy goes, in every part,
    and the parts that held nothing else leave the list."""
    upload_df(storage, frame([(1, "n", 1.0), (2, "s", 2.0)]), ONE)
    key = ONE
    for n, rows in enumerate([[(2, "s", 3.0)], [(2, "s", 4.0), (3, "e", 5.0)], [(2, "s", 6.0)]], start=1):
        key = parts_write.append(storage, BUCKET, key, rows_file(tmp_path, frame(rows), f"a{n}.parquet"), run_key(n))["key"]
    assert len(parts.load(storage, BUCKET, key).keys) == 4
    result = parts_write.delete_insert(storage, BUCKET, key, rows_file(tmp_path, frame([(2, "s", 9.0)])), run_key(9), ["id"])
    assert (result["rows_deleted"], result["parts_rewritten"]) == (4, 4)
    assert held(storage, result["key"], tmp_path) == [(1, "n", 1.0), (2, "s", 9.0), (3, "e", 5.0)]
    # left: the first file and the second append rewritten without id 2, and the new part
    assert result["parts"] == 3
