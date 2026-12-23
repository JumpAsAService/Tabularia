"""Writing a datasource in parts (docs/specs/incremental-parts-write.md): the manifest written
by its one writer, the append, the cursor's highest value and the compaction.

What is defended: a manifest a writer leaves is one every reader takes; an append adds the new
rows after the ones held without reading or writing an old file, and refuses rows that are not
the datasource's, naming what changed; the cursor's value is the same whether the manifest,
the footers or a query says it, and loses nothing on its way to JSON; a compaction gives one
file with exactly the rows the parts hold, of the types they have, sorted by the datasource's
sort keys when it has them and in the parts' order otherwise; nothing is uploaded that cannot
be right; nothing is ever deleted, what is no longer needed is said.
"""
from __future__ import annotations

import datetime as dt
import decimal

import polars as pl
import pyarrow.parquet as pq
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


# ── append ────────────────────────────────────────────────────────────────────────────────
ONE = "datasets/77/20261130T020000Z-0000000a.parquet"


def run_key(n: int) -> str:
    return f"datasets/77/202612{n:02d}T020000Z-000000{n:02x}.parts.json"


def rows_file(tmp_path, df: pl.DataFrame, name: str = "new.parquet") -> str:
    path = tmp_path / name
    df.write_parquet(path)
    return str(path)


def watched(storage, monkeypatch) -> dict[str, list[str]]:
    """What is uploaded, downloaded and read by its end from here on, by key."""
    seen: dict[str, list[str]] = {"uploaded": [], "downloaded": [], "tails": []}
    upload, download, tail = storage.upload_file, storage.download_file, storage.read_tail
    monkeypatch.setattr(storage, "upload_file", lambda path, bucket, key: (seen["uploaded"].append(key), upload(path, bucket, key))[1])
    monkeypatch.setattr(storage, "download_file", lambda bucket, key, path: (seen["downloaded"].append(key), download(bucket, key, path))[1])
    monkeypatch.setattr(storage, "read_tail", lambda bucket, key, n: (seen["tails"].append(key), tail(bucket, key, n))[1])
    return seen


def test_three_appends_to_a_file_are_its_rows_and_then_theirs_and_no_old_file_is_touched(storage, fredis, tmp_path, monkeypatch):
    from app.engine.cache import StepCache

    upload_df(storage, TABLE.slice(0, 6), ONE)
    seen = watched(storage, monkeypatch)
    key, dropped = ONE, []
    for n, (a, b) in enumerate([(6, 7), (7, 10), (10, 12)], start=1):
        result = parts_write.append(storage, BUCKET, key, rows_file(tmp_path, TABLE.slice(a, b - a)), run_key(n))
        assert result["appended"] is True and result["key"] == run_key(n)
        assert (result["rows"], result["rows_added"], result["parts"]) == (b, b - a, n + 1)
        assert result["columns"] == [{"name": name, "dtype": str(t)} for name, t in TABLE.schema.items()]
        assert result["cursor"] is None
        dropped.append(result["dropped"])
        key = result["key"]
    # the first append drops nothing (the file is its first part), the others the list before
    assert dropped == [[], [run_key(1)], [run_key(2)]]
    # each run uploaded its part and then its list, and nothing else; no object was downloaded
    assert seen["uploaded"] == [k for n in (1, 2, 3) for k in (parts_write.part_key_of(run_key(n)), run_key(n))]
    assert seen["downloaded"] == []
    # of the old files only one footer was read, the one file's when it became the first part
    assert [k for k in seen["tails"] if k.endswith(".parquet")] == [ONE]

    parts.forget()
    manifest = parts.load(storage, BUCKET, key)
    assert manifest.keys == [ONE, *(parts_write.part_key_of(run_key(n)) for n in (1, 2, 3))]
    assert [p.rows for p in manifest.parts] == [6, 1, 3, 2] and manifest.rows == 12
    assert manifest.parts[0].bytes == len(storage.blobs[(BUCKET, ONE)])
    for engine in (PolarsEngine, DuckDBEngine):
        reader = engine(storage=storage, cache=StepCache(storage, redis_client=fredis))
        preview = reader.preview(DataSource(bucket=BUCKET, key=key), [], limit=100, use_cache=False)
        assert [r["id"] for r in preview.rows] == list(range(1, 13))  # the order they came in
    # and compacted it is the table again, row for row and type for type
    parts_write.compact(storage, BUCKET, key, FILE)
    assert read(storage, FILE, tmp_path).equals(TABLE)


@pytest.mark.parametrize("change, said", [
    (lambda df: df.with_columns(region=pl.lit("EU")), "added: region"),
    (lambda df: df.drop("note"), "removed: note"),
    (lambda df: df.rename({"qty": "quantity"}), "added: quantity; removed: qty"),
    (lambda df: df.select("country", "id", *df.columns[2:]), "in another order: country, id, amount, qty, day, seen, note, flag"),
    (lambda df: df.with_columns(pl.col("qty").cast(pl.String)), "changed type: qty (Int64 → String)"),
    (lambda df: df.with_columns(pl.col("seen").cast(pl.Datetime("ms"))),
     "changed type: seen (Datetime(time_unit='us', time_zone=None) → Datetime(time_unit='ms', time_zone=None))"),
])
@pytest.mark.parametrize("in_parts_already", [False, True])
def test_rows_that_are_not_the_datasources_are_refused_naming_what_changed(storage, tmp_path, change, said, in_parts_already):
    key = in_parts(storage).key if in_parts_already else upload_df(storage, TABLE, ONE).key
    before = dict(storage.blobs)
    with pytest.raises(parts_write.AppendError) as refused:
        parts_write.append(storage, BUCKET, key, rows_file(tmp_path, change(TABLE.slice(0, 2))), run_key(1))
    assert str(refused.value) == (
        f"The new rows do not have this datasource's columns ({said}): nothing was added. "
        "Run a sync to read the source again with the columns it has now."
    )
    assert storage.blobs == before


def test_a_list_whose_types_are_written_another_way_is_judged_by_its_files(storage, tmp_path):
    """The list keeps the types as text, written when it was made: a later version that writes
    a type another way must not refuse every refresh, so before a refusal the newest part's
    footer is asked. A type that really changed is still refused."""
    several = in_parts(storage)
    manifest = parts.load(storage, BUCKET, several.key)
    older = [{"name": c["name"], "dtype": c["dtype"].replace("Int64", "i64")} for c in manifest.columns]
    old_key = "datasets/77/20261130T030000Z-0000000b.parts.json"
    parts.write(storage, BUCKET, old_key, list(manifest.parts), older)
    result = parts_write.append(storage, BUCKET, old_key, rows_file(tmp_path, TABLE.slice(0, 2)), run_key(1))
    assert result["rows"] == 14 and result["columns"] == [{"name": n, "dtype": str(t)} for n, t in TABLE.schema.items()]
    with pytest.raises(parts_write.AppendError, match=r"changed type: qty \(Int64 → String\)"):
        parts_write.append(storage, BUCKET, old_key, rows_file(tmp_path, TABLE.slice(0, 2).with_columns(pl.col("qty").cast(pl.String))), run_key(2))


def test_no_new_rows_write_nothing_and_ask_the_storage_nothing(tmp_path):
    class NeverAsked:
        def __getattr__(self, name):
            raise AssertionError(f"an append of no rows asked the storage for {name}")

    result = parts_write.append(NeverAsked(), BUCKET, ONE, rows_file(tmp_path, TABLE.clear()), run_key(1), cursor_column="id")
    assert result == {"appended": False, "key": ONE, "rows_added": 0, "dropped": []}


def test_an_append_past_the_ceiling_is_refused_asking_for_a_compaction_and_uploads_nothing(storage, tmp_path, monkeypatch):
    several = in_parts(storage)  # three parts
    monkeypatch.setattr(config.get_settings().ingest, "max_parts", 3)
    before = dict(storage.blobs)
    with pytest.raises(parts.TooManyPartsError) as refused:
        parts_write.append(storage, BUCKET, several.key, rows_file(tmp_path, TABLE.slice(0, 2)), run_key(1))
    assert "4 parts, more than the 3 allowed" in str(refused.value) and "Compact it first" in str(refused.value)
    assert storage.blobs == before
    monkeypatch.setattr(config.get_settings().ingest, "max_parts", 4)
    assert parts_write.append(storage, BUCKET, several.key, rows_file(tmp_path, TABLE.slice(0, 2)), run_key(1))["parts"] == 4


def test_a_run_that_dies_before_its_list_leaves_the_datasource_as_it_was(storage, tmp_path, monkeypatch):
    several = in_parts(storage)
    before = dict(storage.blobs)
    upload = storage.upload_file

    def dies_on_the_list(path, bucket, key):
        if key.endswith(".parts.json"):
            raise RuntimeError("the worker was killed")
        upload(path, bucket, key)

    monkeypatch.setattr(storage, "upload_file", dies_on_the_list)
    with pytest.raises(RuntimeError):
        parts_write.append(storage, BUCKET, several.key, rows_file(tmp_path, TABLE.slice(0, 2)), run_key(1))
    # the part is there, in the run's own folder, and nothing lists it
    assert set(storage.blobs) - set(before) == {(BUCKET, parts_write.part_key_of(run_key(1)))}
    assert not storage.exists(BUCKET, run_key(1))
    parts.forget()
    assert parts.load(storage, BUCKET, several.key).rows == 12


def test_a_first_part_no_list_can_name_is_refused_before_anything_is_uploaded(storage, tmp_path):
    odd = upload_df(storage, TABLE, "uploads/my file.parquet")
    before = dict(storage.blobs)
    with pytest.raises(parts.ManifestError, match="part 1"):
        parts_write.append(storage, BUCKET, odd.key, rows_file(tmp_path, TABLE.slice(0, 2)), run_key(1))
    assert storage.blobs == before


def test_the_new_list_is_never_written_over_the_datasource_or_at_a_key_that_is_no_list(storage, tmp_path):
    several = in_parts(storage)
    rows = rows_file(tmp_path, TABLE.slice(0, 2))
    for wrong in (several.key, "datasets/77/x.parquet"):
        with pytest.raises(ValueError):
            parts_write.append(storage, BUCKET, several.key, rows, wrong)


def test_a_datasource_that_is_not_there_is_said_as_that(storage, tmp_path):
    from app.engine.exceptions import SourceNotFoundError

    with pytest.raises(SourceNotFoundError):
        parts_write.append(storage, BUCKET, ONE, rows_file(tmp_path, TABLE.slice(0, 2)), run_key(1))


# ── a part that is already in the storage (docs/specs/stream-part-append.md) ──────────────────
def uploaded(storage, df: pl.DataFrame, n: int, folder: str = "77") -> tuple[str, str]:
    """`df` in the storage as the part of the list a batch will write: (part key, list's key)."""
    manifest_key = f"datasets/{folder}/202612{n:02d}T020000Z-000000{n:02x}.parts.json"
    part_key = parts_write.part_key_of(manifest_key)
    upload_df(storage, df, part_key)
    return part_key, manifest_key


def test_parts_put_in_the_storage_by_someone_else_make_a_datasource_and_then_grow_it(storage, fredis, monkeypatch):
    from app.engine.cache import StepCache

    seen = watched(storage, monkeypatch)
    key = ""  # no datasource yet: the first part makes it
    added_keys = []
    for n, (a, b) in enumerate([(0, 5), (5, 6), (6, 12)], start=1):
        part_key, manifest_key = uploaded(storage, TABLE.slice(a, b - a), n)
        added_keys.append(part_key)
        seen["uploaded"].clear()
        result = parts_write.append_part(storage, BUCKET, key, part_key, manifest_key)
        assert (result["appended"], result["key"], result["rows"], result["rows_added"], result["parts"]) == (True, manifest_key, b, b - a, n)
        assert result["columns"] == [{"name": name, "dtype": str(t)} for name, t in TABLE.schema.items()]
        assert result["dropped"] == ([key] if key else []) and result["cursor"] is None
        assert seen["uploaded"] == [manifest_key]  # the list, and nothing else: the part was there
        key = result["key"]
    # of each part only its footer was read, once, when it was added; nothing was downloaded
    assert seen["downloaded"] == [] and [k for k in seen["tails"] if k.endswith(".parquet")] == added_keys
    parts.forget()
    assert parts.load(storage, BUCKET, key).keys == added_keys
    for engine in (PolarsEngine, DuckDBEngine):
        reader = engine(storage=storage, cache=StepCache(storage, redis_client=fredis))
        preview = reader.preview(DataSource(bucket=BUCKET, key=key), [], limit=100, use_cache=False)
        assert [r["id"] for r in preview.rows] == list(range(1, 13))


def test_a_part_is_added_to_a_datasource_of_one_file_as_a_refresh_adds_one(storage):
    upload_df(storage, TABLE.slice(0, 6), ONE)
    part_key, manifest_key = uploaded(storage, TABLE.slice(6, 6), 1)
    result = parts_write.append_part(storage, BUCKET, ONE, part_key, manifest_key)
    assert (result["rows"], result["parts"], result["dropped"]) == (12, 2, [])
    parts.forget()
    assert parts.load(storage, BUCKET, manifest_key).keys == [ONE, part_key]


def test_a_part_with_other_columns_is_refused_and_no_list_is_written(storage):
    several = in_parts(storage)
    part_key, manifest_key = uploaded(storage, TABLE.slice(0, 2).with_columns(pl.col("qty").cast(pl.String)), 1)
    before = dict(storage.blobs)
    with pytest.raises(parts_write.AppendError) as refused:
        parts_write.append_part(storage, BUCKET, several.key, part_key, manifest_key)
    assert str(refused.value) == (
        "The new rows do not have this datasource's columns (changed type: qty (Int64 → String)): nothing was added. "
        "The rows a consumer writes must have the columns its datasource has."
    )
    assert storage.blobs == before


def test_a_part_of_no_rows_or_that_is_not_there_is_refused(storage):
    several = in_parts(storage)
    part_key, manifest_key = uploaded(storage, TABLE.clear(), 1)
    with pytest.raises(parts_write.AppendError, match="holds no rows: nothing was added"):
        parts_write.append_part(storage, BUCKET, several.key, part_key, manifest_key)
    storage.delete_object(BUCKET, part_key)
    with pytest.raises(parts_write.AppendError, match="is not in the storage: nothing was added"):
        parts_write.append_part(storage, BUCKET, several.key, part_key, manifest_key)
    assert not storage.exists(BUCKET, manifest_key)


def test_a_part_is_added_only_as_the_part_of_its_own_list(storage):
    several = in_parts(storage)
    part_key, manifest_key = uploaded(storage, TABLE.slice(0, 2), 1)
    other = upload_df(storage, TABLE.slice(0, 2), "datasets/77/elsewhere/000000.parquet").key
    for wrong in ((other, manifest_key), (part_key, several.key), (part_key, "datasets/77/x.parquet")):
        with pytest.raises(ValueError):
            parts_write.append_part(storage, BUCKET, several.key, *wrong)
    # a part of the list it is added to is not added twice
    first = parts_write.append_part(storage, BUCKET, several.key, part_key, manifest_key)
    again = "datasets/77/20261202T020000Z-00000002.parts.json"
    with pytest.raises(ValueError):
        parts_write.append_part(storage, BUCKET, first["key"], part_key, again)


def test_a_part_past_the_ceiling_is_refused_asking_for_a_compaction(storage, monkeypatch):
    several = in_parts(storage)  # three parts
    monkeypatch.setattr(config.get_settings().ingest, "max_parts", 3)
    part_key, manifest_key = uploaded(storage, TABLE.slice(0, 2), 1)
    with pytest.raises(parts.TooManyPartsError, match="Compact it first"):
        parts_write.append_part(storage, BUCKET, several.key, part_key, manifest_key)
    assert not storage.exists(BUCKET, manifest_key)


def test_a_datasource_that_is_not_there_is_said_as_that_when_a_part_is_added(storage):
    from app.engine.exceptions import SourceNotFoundError

    part_key, manifest_key = uploaded(storage, TABLE.slice(0, 2), 1)
    with pytest.raises(SourceNotFoundError):
        parts_write.append_part(storage, BUCKET, "datasets/77/gone.parts.json", part_key, manifest_key)


# ── the cursor ────────────────────────────────────────────────────────────────────────────
D = decimal.Decimal
CURSORS = pl.DataFrame({
    "n": [3, 9, None, 5],
    "big": pl.Series([1, 2**63 + 5, 7, 8], dtype=pl.UInt64),
    "price": pl.Series([D("1.50"), D("12.20"), None, D("3.00")], dtype=pl.Decimal(18, 2)),
    "day": [dt.date(2026, 1, 3), dt.date(2026, 2, 1), None, dt.date(1969, 12, 30)],
    "at": [dt.datetime(2026, 1, 3, 8, 30, 1, 123456), dt.datetime(2026, 2, 1, 0, 0, 0, 5), None, dt.datetime(1969, 12, 31, 23, 59, 59, 999999)],
    "name": ["b", "è", None, "zz"],
    "ratio": [1.0, 2.0, None, 4.0],
    "empty": pl.Series([None] * 4, dtype=pl.Int64),
}).with_columns(
    at_ms=pl.col("at").cast(pl.Datetime("ms")),
    at_ns=pl.col("at").cast(pl.Datetime("ns")) + pl.duration(nanoseconds=7),
    at_utc=pl.col("at").dt.replace_time_zone("UTC"),
    before_1970=pl.when(pl.col("at") < dt.datetime(1970, 1, 1)).then(pl.col("at")),
)
WANTED = {
    "n": {"column": "n", "kind": "integer", "max": 9},
    "ratio": {"column": "ratio", "kind": "integer", "max": 4},
    "big": {"column": "big", "kind": "integer", "max": 2**63 + 5},
    "price": {"column": "price", "kind": "decimal", "max": "12.20"},
    "day": {"column": "day", "kind": "date", "max": "2026-02-01"},
    "at": {"column": "at", "kind": "timestamp", "max": "2026-02-01 00:00:00.000005", "unit": "us"},
    "at_ms": {"column": "at_ms", "kind": "timestamp", "max": "2026-02-01 00:00:00.000", "unit": "ms"},
    "at_ns": {"column": "at_ns", "kind": "timestamp", "max": "2026-02-01 00:00:00.000005007", "unit": "ns"},
    "at_utc": {"column": "at_utc", "kind": "timestamp", "max": "2026-02-01 00:00:00.000005", "unit": "us", "zone": "UTC"},
    "before_1970": {"column": "before_1970", "kind": "timestamp", "max": "1969-12-31 23:59:59.999999", "unit": "us"},
    "name": {"column": "name", "kind": "text", "max": "è"},
    "empty": None,
}
CUR = "datasets/80/20261130T020000Z-0000000a.parquet"


def without_statistics(storage, df: pl.DataFrame, key: str, tmp_path) -> None:
    path = tmp_path / "plain.parquet"
    pq.write_table(df.to_arrow(), path, write_statistics=False)
    storage.upload_file(str(path), BUCKET, key)


@pytest.mark.parametrize("column", list(WANTED))
def test_the_highest_value_is_the_same_from_the_footer_from_a_query_and_from_the_list(storage, tmp_path, monkeypatch, column):
    import json

    upload_df(storage, CURSORS, CUR)
    seen = watched(storage, monkeypatch)
    from_footer = parts_write.highest(storage, BUCKET, CUR, column)
    assert from_footer == WANTED[column]
    # never from the footer: a text may be cut short there, and a NaN of a floating-point column is not said
    assert seen["downloaded"] == ([CUR] if column in ("name", "ratio") else [])

    plain = CUR.replace("0000000a", "0000000b")
    without_statistics(storage, CURSORS, plain, tmp_path)
    assert parts_write.highest(storage, BUCKET, plain, column) == WANTED[column]

    # the list an append leaves keeps it, as JSON: read back it is the same, and asks no file
    result = parts_write.append(storage, BUCKET, CUR, rows_file(tmp_path, CURSORS.slice(0, 1)), "datasets/80/20261201T020000Z-00000001.parts.json",
                                cursor_column=column)
    assert result["cursor"] == WANTED[column]
    parts.forget()
    seen["tails"].clear(), seen["downloaded"].clear()
    if WANTED[column] is not None:
        assert json.loads(json.dumps(parts_write.highest(storage, BUCKET, result["key"], column))) == WANTED[column]
        assert seen["downloaded"] == [] and [k for k in seen["tails"] if k.endswith(".parquet")] == []


def test_the_cursor_after_an_append_is_the_greater_of_the_one_held_and_the_new_rows(storage, tmp_path):
    upload_df(storage, CURSORS, CUR)
    first = "datasets/80/20261201T020000Z-00000001.parts.json"
    later = CURSORS.slice(0, 1).with_columns(n=pl.lit(40, dtype=pl.Int64), price=pl.lit(D("7.00"), dtype=pl.Decimal(18, 2)))
    assert parts_write.append(storage, BUCKET, CUR, rows_file(tmp_path, later), first, cursor_column="n")["cursor"]["max"] == 40
    # rows that arrive with a lower value do not take the cursor back
    second = "datasets/80/20261202T020000Z-00000002.parts.json"
    assert parts_write.append(storage, BUCKET, first, rows_file(tmp_path, CURSORS.slice(0, 1)), second, cursor_column="n")["cursor"]["max"] == 40
    # a decimal is compared as the number it is, not as its text ("7.00" is not past "12.20");
    # the list keeps the cursor of `n`, so the one of `price` is asked to the three footers
    third = "datasets/80/20261203T020000Z-00000003.parts.json"
    assert parts_write.append(storage, BUCKET, second, rows_file(tmp_path, later), third, cursor_column="price")["cursor"]["max"] == "12.20"
    # rows whose cursor is all NULL leave it where it was
    fourth = "datasets/80/20261204T020000Z-00000004.parts.json"
    nulls = CURSORS.slice(2, 1)
    assert parts_write.append(storage, BUCKET, third, rows_file(tmp_path, nulls), fourth, cursor_column="price")["cursor"]["max"] == "12.20"


def test_the_highest_value_of_parts_with_no_cursor_kept_is_asked_to_each_footer(storage, monkeypatch):
    several = in_parts(storage)  # a list made by hand: it keeps no cursor
    seen = watched(storage, monkeypatch)
    assert parts_write.highest(storage, BUCKET, several.key, "id") == {"column": "id", "kind": "integer", "max": 12}
    assert parts_write.highest(storage, BUCKET, several.key, "day")["max"] == "2026-01-12"
    assert parts_write.highest(storage, BUCKET, several.key, "seen")["max"] == "2026-01-12 08:30:12.000000"
    assert seen["downloaded"] == []
    assert parts_write.highest(storage, BUCKET, several.key, "note")["max"] == "è"  # by a query, on the three parts


@pytest.mark.parametrize("column, said", [
    ("flag", "The column flag cannot be a cursor: its type is bool."),
    ("region", "The cursor column region is not one of this datasource's columns."),
])
def test_a_column_that_cannot_be_a_cursor_is_refused(storage, tmp_path, column, said):
    several = in_parts(storage)
    with pytest.raises(parts_write.CursorError) as refused:
        parts_write.highest(storage, BUCKET, several.key, column)
    assert str(refused.value).startswith(said)
    before = dict(storage.blobs)
    with pytest.raises(parts_write.CursorError):
        parts_write.append(storage, BUCKET, several.key, rows_file(tmp_path, TABLE.slice(0, 2)), run_key(1), cursor_column=column)
    assert storage.blobs == before


def test_a_floating_point_column_is_a_cursor_only_while_its_highest_value_is_a_whole_number(storage, tmp_path):
    """Some databases hand over an identifier with no declared precision as a double."""
    upload_df(storage, CURSORS, CUR)
    assert parts_write.highest(storage, BUCKET, CUR, "ratio") == {"column": "ratio", "kind": "integer", "max": 4}
    plain = CUR.replace("0000000a", "0000000b")
    without_statistics(storage, CURSORS, plain, tmp_path)
    assert parts_write.highest(storage, BUCKET, plain, "ratio")["max"] == 4
    for bad in (4.5, float(2 ** 53), float("nan"), float("inf")):
        key = CUR.replace("0000000a", "0000000c")
        upload_df(storage, CURSORS.with_columns(ratio=pl.when(pl.col("n") == 9).then(pl.lit(bad)).otherwise(pl.col("ratio"))), key)
        with pytest.raises(parts_write.CursorError, match="is not a whole number it holds exactly"):
            parts_write.highest(storage, BUCKET, key, "ratio")


def test_a_decimal_of_more_digits_than_the_default_context_keeps_them_all(storage):
    wide = D("1234567890123456789012345678.0123456789")  # 38 digits, a DECIMAL(38, 10) full: ten more than the context keeps
    key = "datasets/81/20261130T020000Z-0000000a.parquet"
    with decimal.localcontext() as exact:
        exact.prec = 60
        lower = wide - 1
    upload_df(storage, pl.DataFrame({"price": pl.Series([lower, wide, None], dtype=pl.Decimal(38, 10))}), key)
    assert parts_write.highest(storage, BUCKET, key, "price") == {"column": "price", "kind": "decimal", "max": str(wide)}


@pytest.mark.parametrize("error", [
    parts.TooManyPartsError(65, 64),
    parts.ManifestError("datasets/7/a.parts.json", "it lists no parts"),
    parts.PartMissingError("datasets/7/a.parts.json", "datasets/7/a/000000.parquet"),
    parts.PartsNotSupportedError("a notebook"),
])
def test_what_a_refresh_raises_is_said_the_same_after_the_tasks_backend_rebuilt_it(error):
    """A task's result backend keeps an exception as its class and its `args`, and rebuilds it
    as `cls(*args)`: one that cannot be rebuilt reaches the run as the class's name around
    its arguments, instead of its sentence."""
    from app.engine.exceptions import SourceNotFoundError

    rebuilt = type(error)(*error.args)
    assert str(rebuilt) == str(error) and "Error(" not in str(rebuilt)
    gone = SourceNotFoundError("data-prep", "datasets/7/x.parquet")
    assert str(SourceNotFoundError(*gone.args)) == str(gone) and str(gone).startswith("Source not found: data-prep/datasets/7/x.parquet")


def test_a_part_that_is_gone_is_said_when_the_cursor_is_asked(storage):
    several = in_parts(storage)
    gone = parts.load(storage, BUCKET, several.key).keys[1]
    storage.delete_object(BUCKET, gone)
    with pytest.raises(parts.PartMissingError) as broken:
        parts_write.highest(storage, BUCKET, several.key, "id")
    assert broken.value.part == gone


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


def test_a_timestamp_to_the_millisecond_is_still_one_after_the_compaction(storage, tmp_path):
    """DuckDB reads milliseconds as microseconds and would write them so: the next rows added,
    to the millisecond as the source gives them, would no longer be the datasource's."""
    table = TABLE.with_columns(pl.col("seen").cast(pl.Datetime("ms")))
    several = in_parts(storage, table)
    result = parts_write.compact(storage, BUCKET, several.key, FILE, sort_keys=["seen"])
    assert {c["name"]: c["dtype"] for c in result["columns"]}["seen"] == "Datetime(time_unit='ms', time_zone=None)"
    assert read(storage, FILE, tmp_path).equals(table)
    # and rows to the millisecond are added to the compacted file
    assert parts_write.append(storage, BUCKET, FILE, rows_file(tmp_path, table.slice(0, 2)), run_key(1))["rows"] == 14


def test_a_type_the_compaction_cannot_keep_refuses_it_and_nothing_is_uploaded(storage):
    table = TABLE.with_columns(pl.col("country").cast(pl.Categorical))
    several = in_parts(storage, table)
    with pytest.raises(parts_write.CompactionError) as refused:
        parts_write.compact(storage, BUCKET, several.key, FILE)
    assert str(refused.value) == (
        "This datasource cannot be compacted: the compaction cannot keep the type of country "
        "(Categorical would become String). Nothing was changed. A sync writes it as one file again."
    )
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
