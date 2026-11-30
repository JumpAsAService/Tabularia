"""A datasource in parts: its rows, its footer statistics, its contract and the refusals of
whoever reads exactly one file (docs/specs/incremental-parts-format.md, pieces 5 and 6)."""
from __future__ import annotations

import json
from types import SimpleNamespace

import pytest
from fastapi import HTTPException

from app.engine import parts, profile, rowcount
from tests.conftest import BUCKET, upload_df
from tests.test_parts_read import TABLE, in_parts


@pytest.fixture(autouse=True)
def nothing_remembered():
    parts.forget()
    yield
    parts.forget()


# ── rows ──────────────────────────────────────────────────────────────────────────────
def test_the_rows_come_from_the_manifest_and_no_part_is_opened(storage):
    several = in_parts(storage)
    for key in [k for (_, k) in storage.blobs if k.endswith(".parquet")]:
        del storage.blobs[(BUCKET, key)]  # the parts are not even there
    assert rowcount.parquet_rows(storage, several.bucket, several.key) == 12
    assert storage.tail_reads == 1  # the manifest, once
    assert rowcount.known("duckdb", several.bucket, several.key, [], 10_000, storage, None) == (12, False, "metadata")


def test_a_manifest_that_cannot_be_read_is_not_a_count(storage):
    several = in_parts(storage)
    storage.blobs[(BUCKET, several.key)] = b"not a list"
    assert rowcount.parquet_rows(storage, several.bucket, several.key) is None  # the query that follows says why


# ── footer statistics ───────────────────────────────────────────────────────────────────────
def test_the_statistics_of_the_parts_put_together_are_those_of_the_file(storage):
    one = upload_df(storage, TABLE, "datasets/77.parquet")
    several = in_parts(storage)
    whole = profile.footer_stats(storage, one.bucket, one.key)
    together = profile.footer_stats(storage, several.bucket, several.key)
    assert together == whole
    assert together["rows"] == 12
    assert together["columns"]["amount"]["nulls"] == 2 and together["columns"]["note"]["nulls"] == 1
    assert (together["columns"]["id"]["min"], together["columns"]["id"]["max"]) == (1, 12)
    # the least and the greatest are in different parts
    assert (together["columns"]["amount"]["min"], together["columns"]["amount"]["max"]) == (5.0, 400.0)


def test_parts_that_do_not_have_the_same_columns_give_no_statistics(storage):
    several = in_parts(storage)
    upload_df(storage, TABLE.slice(7, 1).drop("note"), "datasets/77/run-1/000000.parquet")
    assert profile.footer_stats(storage, several.bucket, several.key) is None  # a query answers instead


def test_a_part_whose_footer_cannot_be_read_gives_no_statistics(storage):
    several = in_parts(storage)
    storage.blobs[(BUCKET, "datasets/77/run-2/000000.parquet")] = b"PAR1 nothing"
    assert profile.footer_stats(storage, several.bucket, several.key) is None


# ── the contract ──────────────────────────────────────────────────────────────────────────
def test_a_contract_judges_the_parts_as_it_judges_the_file(storage, monkeypatch):
    from app.contracts import service

    monkeypatch.setattr(service, "get_storage_service", lambda: storage)
    one = upload_df(storage, TABLE, "datasets/77.parquet")
    several = in_parts(storage)
    assert service.profile_key(several.bucket, several.key) == service.profile_key(one.bucket, one.key)


# ── the readers of one file ───────────────────────────────────────────────────────────────────
MANIFEST = "datasets/77/20261130T020000Z-0000000a.parts.json"


def said(what: str) -> str:
    return f"This datasource is kept in parts: {what} cannot read it yet. Compact it first."


def test_a_copy_refuses_a_datasource_in_parts(monkeypatch):
    import app.utils
    from app.api.routes import files

    monkeypatch.setattr(app.utils, "get_storage_service", lambda: pytest.fail("nothing is copied"))
    with pytest.raises(HTTPException) as refused:
        files.copy_object(BUCKET, MANIFEST, "datasets/78/20261130T030000Z-0000000b.parquet")
    assert (refused.value.status_code, refused.value.detail) == (409, said("a copy"))


def test_a_link_refuses_a_datasource_in_parts(monkeypatch):
    import app.utils
    from app.api.routes import files
    from app.core.config import get_settings

    monkeypatch.setattr(app.utils, "get_storage_service", lambda: pytest.fail("no link is made"))
    with pytest.raises(HTTPException) as refused:
        files.presigned_link(get_settings().storage.bucket, MANIFEST, expires=600)
    assert (refused.value.status_code, refused.value.detail) == (409, said("a link to its file (a notebook, a data API)"))


def test_a_scripts_input_refuses_a_datasource_in_parts(monkeypatch):
    import app.utils
    from app.api.routes import scripts

    monkeypatch.setattr(app.utils, "get_storage_service", lambda: pytest.fail("nothing is downloaded"))
    request = SimpleNamespace(bucket=BUCKET, key=MANIFEST, target_key="in/x.parquet", connection=None)
    with pytest.raises(HTTPException) as refused:
        scripts.input_export(request)
    assert (refused.value.status_code, refused.value.detail) == (409, said("a script's input"))


def test_the_append_by_key_refuses_a_previous_snapshot_in_parts(tmp_path):
    from app.ingest import file_templates, http_api
    from app.ingest.converters import IngestError

    previous = {"bucket": BUCKET, "key": MANIFEST}
    with pytest.raises(IngestError, match="the append by key cannot read it yet"):
        file_templates.read_previous(None, previous, str(tmp_path), IngestError)
    with pytest.raises(http_api.ApiError, match="the append by key cannot read it yet"):
        http_api._read_previous(None, previous, str(tmp_path))


def test_the_refusal_is_one_sentence_and_only_for_a_manifest():
    assert parts.refusal(MANIFEST, "a dbt seed") == said("a dbt seed")
    assert parts.refusal("datasets/77/20261130T020000Z-0000000a.parquet", "a dbt seed") is None
    assert json.dumps(said("a copy"))  # plain text, as the routes send it
