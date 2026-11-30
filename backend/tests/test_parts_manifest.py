"""A datasource in parts: the manifest, its rules and the one place that reads it
(docs/specs/incremental-parts-format.md, piece 1).

What is defended: a manifest is told by its key alone; each rule that is broken is refused
with a sentence naming it; a reader of one file never opens a manifest as Parquet; a
datasource of one file never passes through any of this.
"""
from __future__ import annotations

import json

import pytest

from app.core import panel_settings
from app.core.config import IngestSettings
from app.engine import parts
from app.engine.base import DataSource
from app.engine.exceptions import SourceNotFoundError
from tests.fakes import FakeStorage

BUCKET = "data-prep"
KEY = "datasets/12/20261130T020000Z-5e6f7a8b.parts.json"


def document(**changes) -> dict:
    doc = {
        "format": "tabularia.parts",
        "version": 1,
        "rows": 8_000_000,
        "columns": [{"name": "id", "dtype": "Int64"}, {"name": "amount", "dtype": "Float64"}],
        "parts": [
            {"key": "datasets/12/20261129T020000Z-1a2b3c4d.parquet", "rows": 7_900_000, "bytes": 210_012_345},
            {"key": "datasets/12/20261130T020000Z-5e6f7a8b/000000.parquet", "rows": 100_000, "bytes": 2_700_123},
        ],
        "cursor": {"column": "id", "max": 8_000_000},
    }
    doc.update(changes)
    return doc


def stored(doc, key: str = KEY) -> FakeStorage:
    storage = FakeStorage()
    storage.blobs[(BUCKET, key)] = doc if isinstance(doc, bytes) else json.dumps(doc).encode()
    return storage


@pytest.fixture(autouse=True)
def nothing_remembered():
    parts.forget()
    yield
    parts.forget()


# ── told by the key ───────────────────────────────────────────────────────────────────────
@pytest.mark.parametrize("key, is_one", [
    (KEY, True),
    ("datasets/new/20261130T020000Z-5e6f7a8b.parts.json", True),
    ("datasets/12/20261130T020000Z-5e6f7a8b.parquet", False),
    ("datasets/12.parquet", False),
    ("out/3f2a.parts.json", False),        # only the datasets' folder holds manifests
    ("cache/ab12.parts.json", False),
    ("datasets/12/x.parts.json.parquet", False),
])
def test_a_manifest_is_told_by_its_key_alone(key, is_one):
    assert parts.is_manifest(key) is is_one


# ── a good one ────────────────────────────────────────────────────────────────────────
def test_a_manifest_gives_its_parts_in_the_order_they_were_added():
    manifest = parts.load(stored(document()), BUCKET, KEY)
    assert manifest.rows == 8_000_000
    assert manifest.keys == [
        "datasets/12/20261129T020000Z-1a2b3c4d.parquet",
        "datasets/12/20261130T020000Z-5e6f7a8b/000000.parquet",
    ]
    assert [c["name"] for c in manifest.columns] == ["id", "amount"]
    assert manifest.cursor == {"column": "id", "max": 8_000_000}
    assert manifest.parts[1].rows == 100_000 and manifest.parts[1].bytes == 2_700_123


def test_the_first_part_may_be_the_file_a_script_left_under_out():
    doc = document(parts=[{"key": "out/3f2a9c.parquet", "rows": 5, "bytes": 900},
                          {"key": "datasets/12/r2/000000.parquet", "rows": 2, "bytes": 400}], rows=7)
    assert parts.load(stored(doc), BUCKET, KEY).keys[0] == "out/3f2a9c.parquet"


def test_members_a_reader_does_not_know_are_ignored_and_a_missing_cursor_is_none():
    doc = document(written_by="1.6.0", something={"new": True})
    del doc["cursor"]
    manifest = parts.load(stored(doc), BUCKET, KEY)
    assert manifest.cursor is None and manifest.rows == 8_000_000


def test_a_manifest_is_read_once_by_a_process():
    storage = stored(document())
    first = parts.load(storage, BUCKET, KEY)
    assert parts.load(storage, BUCKET, KEY) is first
    assert storage.tail_reads == 1  # a manifest never changes: a new version is a new key


# ── each rule, and its sentence ───────────────────────────────────────────────────────────────
def part(key="datasets/12/a.parquet", rows=1, size=10) -> dict:
    return {"key": key, "rows": rows, "bytes": size}


@pytest.mark.parametrize("doc, sentence", [
    (b"\xff\xfe not json", "it is not a JSON document"),
    (b"[1, 2]", "it is not a list of parts"),
    (document(format="parquet"), "its format is not 'tabularia.parts'"),
    (document(version=2), "written by a newer Tabularia (version 2, this one reads 1)"),
    (document(version="1"), "it carries no version"),
    (document(version=True), "it carries no version"),
    (document(columns=[]), "it names no columns"),
    (document(columns=["id"]), "it names no columns"),
    (document(parts=[]), "it lists no parts"),
    (document(parts="datasets/12/a.parquet"), "it lists no parts"),
    (document(parts=[part(f"datasets/12/{i}.parquet") for i in range(1025)], rows=1025), "it lists 1025 parts, more than the 1024"),
    (document(parts=[part("datasets/12/a b.parquet")], rows=1), "characters that are not allowed"),
    (document(parts=[part("datasets/12/{a,b}.parquet")], rows=1), "characters that are not allowed"),
    (document(parts=[part("datasets/12/*.parquet")], rows=1), "characters that are not allowed"),
    (document(parts=[part("datasets/12/a'.parquet")], rows=1), "characters that are not allowed"),
    (document(parts=[{"rows": 1, "bytes": 10}], rows=1), "part 1 has no key"),
    (document(parts=[part("cache/ab12.parquet")], rows=1), "is not a Parquet file of the datasets"),
    (document(parts=[part("raw/upload.parquet")], rows=1), "is not a Parquet file of the datasets"),
    (document(parts=[part("datasets/12/a.csv")], rows=1), "is not a Parquet file of the datasets"),
    (document(parts=[part("datasets/12/../13/a.parquet")], rows=1), "is not a Parquet file of the datasets"),
    (document(parts=[part(), part()], rows=2), "is listed twice"),
    (document(parts=[part(rows=-1)], rows=-1), "does not say its rows and its size"),
    (document(parts=[part(rows=1.5)], rows=1), "does not say its rows and its size"),
    (document(parts=[part(size=None)], rows=1), "does not say its rows and its size"),
    (document(parts=[part(rows=True)], rows=1), "does not say its rows and its size"),
    (document(rows=7), "its rows are not the sum of its parts' rows"),
    (document(rows=None), "its rows are not the sum of its parts' rows"),
])
def test_a_manifest_that_breaks_a_rule_is_refused_with_a_sentence_naming_it(doc, sentence):
    with pytest.raises(parts.ManifestError) as refused:
        parts.load(stored(doc), BUCKET, KEY)
    assert sentence in str(refused.value)
    assert KEY in str(refused.value)  # which datasource's list it is


def test_a_manifest_too_large_is_refused_without_being_parsed():
    storage = stored(b"{" + b" " * (parts.MAX_BYTES + 10) + b"}")
    with pytest.raises(parts.ManifestError, match="it is larger than 1024 KB"):
        parts.load(storage, BUCKET, KEY)


def test_a_refused_manifest_is_not_remembered():
    storage = stored(document(rows=7))
    for _ in range(2):
        with pytest.raises(parts.ManifestError):
            parts.load(storage, BUCKET, KEY)
    assert storage.tail_reads == 2


def test_a_manifest_that_is_not_there_is_the_source_that_is_not_there():
    with pytest.raises(SourceNotFoundError) as missing:
        parts.load(FakeStorage(), BUCKET, KEY)
    assert missing.value.key == KEY


def test_the_storage_services_own_not_found_is_told_apart_from_its_other_errors():
    class Refusing:
        def __init__(self, code):
            self.code = code

        def read_tail(self, bucket, key, length):
            error = RuntimeError("the storage answered")
            error.response = {"Error": {"Code": self.code}}
            raise error

    with pytest.raises(SourceNotFoundError):
        parts.load(Refusing("NoSuchKey"), BUCKET, KEY)
    with pytest.raises(RuntimeError):  # an error of the storage is not «no such datasource»
        parts.load(Refusing("AccessDenied"), BUCKET, KEY)


# ── the readers ───────────────────────────────────────────────────────────────────────────
def test_a_datasource_of_one_file_is_its_own_key_and_the_storage_is_not_asked():
    class NeverAsked:
        def __getattr__(self, name):
            raise AssertionError(f"a datasource of one file asked the storage for {name}")

    source = DataSource(bucket=BUCKET, key="datasets/12/20261130T020000Z-5e6f7a8b.parquet")
    assert parts.keys_of(NeverAsked(), source) == [source.key]
    assert parts.one_file(source, "a notebook") == source.key


def test_a_datasource_in_parts_is_its_parts():
    source = DataSource(bucket=BUCKET, key=KEY)
    assert parts.keys_of(stored(document()), source) == [
        "datasets/12/20261129T020000Z-1a2b3c4d.parquet",
        "datasets/12/20261130T020000Z-5e6f7a8b/000000.parquet",
    ]


def test_a_reader_of_one_file_refuses_a_datasource_in_parts_and_says_what_to_do():
    with pytest.raises(parts.PartsNotSupportedError) as refused:
        parts.one_file(DataSource(bucket=BUCKET, key=KEY), "a notebook")
    assert str(refused.value) == "This datasource is kept in parts: a notebook cannot read it yet. Compact it first."


# ── a part that is gone, met while a query runs ──────────────────────────────────────────────
def test_an_engines_no_such_object_about_a_part_is_the_broken_datasource():
    parts.load(stored(document()), BUCKET, KEY)  # the process has read this list
    gone = "datasets/12/20261130T020000Z-5e6f7a8b/000000.parquet"
    for message in (
        f"HTTP Error: HTTP GET error reading 's3://bucket/{gone}' in region 'us-east-1' (HTTP 404 Not Found)",
        f"object-store error: Object at location {gone} not found: Server returned non-2xx status code: 404 Not Found",
    ):
        broken = parts.explain_missing(RuntimeError(message))
        assert (broken.key, broken.part) == (KEY, gone)
    # not about a part of a list this process knows, or not a «no such object» at all
    assert parts.explain_missing(RuntimeError("HTTP 404 Not Found reading 's3://bucket/datasets/9.parquet'")) is None
    assert parts.explain_missing(RuntimeError(f"permission denied on {gone}")) is None


def test_an_entry_point_says_the_broken_datasource_and_lets_every_other_error_pass():
    parts.load(stored(document()), BUCKET, KEY)

    @parts.said_when_a_part_is_gone
    def reads(message, kind=RuntimeError):
        raise kind(message)

    with pytest.raises(parts.PartMissingError):
        reads("404 Not Found: datasets/12/20261129T020000Z-1a2b3c4d.parquet")
    with pytest.raises(ValueError, match="a column that is not there"):
        reads("a column that is not there", ValueError)
    with pytest.raises(parts.ManifestError):  # what is already said is never read again
        reads("x", lambda _m: parts.ManifestError(KEY, "404 datasets/12/20261129T020000Z-1a2b3c4d.parquet"))
    # an engine's own wrapping of the storage's words is read through
    from app.engine.exceptions import EngineError
    with pytest.raises(parts.PartMissingError):
        reads("Error while running the flow: HTTP 404 Not Found reading 's3://b/datasets/12/20261129T020000Z-1a2b3c4d.parquet'", EngineError)
    with pytest.raises(EngineError, match="division by zero"):
        reads("Error while running the flow: division by zero", EngineError)


# ── the ceiling ───────────────────────────────────────────────────────────────────────────
def test_the_ceiling_is_64_parts_and_an_administrator_changes_it_from_the_panel():
    assert IngestSettings().max_parts == 64
    assert parts.max_parts() == 64
    item = next(v for v in panel_settings.ITEMS if v.key == "ingest.max_parts")
    assert (item.category, item.unit, item.minimum, item.maximum, item.kind) == ("import", "files", 2, 256, "int")
    assert not getattr(item, "rollout", None)  # live: read each time it is used
    # what the panel allows is always something a reader takes
    assert item.maximum <= parts.READ_MAX_PARTS


# ── what the bug hunt of 2026-11-30 found ────────────────────────────────────────────────────
def test_a_result_backend_rebuilds_the_errors_with_the_same_sentence():
    """A failed task's exception is rebuilt by the API as `cls(*args)`: with the sentence as the
    only argument it came back inside itself («This datasource (This datasource (…) cannot be
    read…) cannot be read…»)."""
    gone = parts.PartMissingError(KEY, "datasets/12/run-1/000000.parquet")
    unnamed = parts.PartMissingError(KEY)
    refused = parts.PartsNotSupportedError("a notebook")
    for error in (gone, unnamed, refused):
        rebuilt = type(error)(*error.args)
        assert str(rebuilt) == str(error) and str(error).count("This datasource") == 1
    assert (gone.args, refused.args) == ((KEY, "datasets/12/run-1/000000.parquet"), ("a notebook",))
    assert json.dumps(gone.args)  # what the backend stores


class Asked:
    """A storage that can be asked whether an object is there."""

    def __init__(self, there: bool | Exception):
        self.there = there
        self.asked: list[tuple[str, str]] = []

    def object_exists(self, bucket, key):
        self.asked.append((bucket, key))
        if isinstance(self.there, Exception):
            raise self.there
        return self.there


def test_a_message_that_names_a_part_and_says_404_is_checked_with_the_storage():
    """An engine prints its plan in an error, with the sources and the values of the steps: a
    filter on the status 404 and a column that is not there read as «a part is gone»."""
    parts.load(stored(document()), BUCKET, KEY)
    part = "datasets/12/20261129T020000Z-1a2b3c4d.parquet"
    plan = RuntimeError(f"ColumnNotFound: x\nResolved plan until failure:\n FILTER [(col(\"status\")) == (404)] Parquet SCAN [s3://b/{part}]")
    there = Asked(True)
    assert parts.explain_missing(plan, there) is None and there.asked == [(BUCKET, part)]
    assert parts.explain_missing(plan, Asked(False)).part == part
    # the question could not be put: the engine's word stands
    assert parts.explain_missing(plan, Asked(ConnectionError("down"))).part == part

    class Engine:
        storage = there

        @parts.said_when_a_part_is_gone
        def preview(self):
            raise plan

    with pytest.raises(RuntimeError, match="ColumnNotFound"):
        Engine().preview()


def test_a_part_kept_by_two_lists_names_the_one_read_last():
    older = KEY
    newer = "datasets/12/20261201T020000Z-9a9b9c9d.parts.json"
    storage = stored(document())
    more = document()
    more["parts"].append({"key": "datasets/12/20261201T020000Z-9a9b9c9d/000000.parquet", "rows": 5, "bytes": 9})
    more["rows"] += 5
    storage.blobs[(BUCKET, newer)] = json.dumps(more).encode()
    parts.load(storage, BUCKET, older)
    parts.load(storage, BUCKET, newer)
    broken = parts.explain_missing(RuntimeError("404 Not Found: datasets/12/20261129T020000Z-1a2b3c4d.parquet"))
    assert broken.key == newer  # the one the datasource points at


def test_a_manifest_of_no_bytes_is_a_list_that_cannot_be_read():
    class Empty:
        def read_tail(self, bucket, key, length):
            error = RuntimeError("the requested range is not satisfiable")
            error.response = {"Error": {"Code": "InvalidRange"}}
            raise error

    with pytest.raises(parts.ManifestError, match="it is not a JSON document"):
        parts.load(Empty(), BUCKET, KEY)

