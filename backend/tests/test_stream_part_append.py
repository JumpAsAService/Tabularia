"""The two routes a consumer of a stream adds a batch with (docs/specs/stream-part-append.md):
a link to upload one part, and the append of a part that is already in the storage.

What is defended: a link is handed out only for the part of a list of parts, in the engine's own
bucket; the append answers with the next version, and its refusals are sentences with the right
status, never a 500.
"""
from __future__ import annotations

import pytest
from fastapi import HTTPException

from app.api.routes import files
from app.core import config
from app.engine import parts, parts_write
from tests.conftest import BUCKET, upload_df
from tests.test_parts_read import TABLE

LIST = "datasets/41/20261201T020000Z-0000000a.parts.json"
PART = "datasets/41/20261201T020000Z-0000000a/000000.parquet"


@pytest.fixture
def engine_storage(storage, monkeypatch):
    """The tests' storage as the engine's own, in the engine's bucket, able to sign a link."""
    import app.utils

    signed = []

    def link(bucket, key, expiration=3600, operation="get_object"):
        signed.append((bucket, key, expiration, operation))
        return f"https://storage.test/{bucket}/{key}?signed"

    monkeypatch.setattr(storage, "get_presigned_url", link, raising=False)
    monkeypatch.setattr(app.utils, "get_storage_service", lambda: storage)
    parts.forget()
    yield storage, signed
    parts.forget()


def own() -> str:
    return config.get_settings().storage.bucket


def put(storage, df, key: str) -> None:
    """`df` as a Parquet object in the engine's bucket, as a consumer's upload leaves it."""
    upload_df(storage, df, key)
    if own() != BUCKET:
        storage.blobs[(own(), key)] = storage.blobs.pop((BUCKET, key))


def test_a_link_is_given_to_put_the_part_of_a_list_and_nothing_else(engine_storage):
    _, signed = engine_storage
    answer = files.upload_link(files.UploadLinkRequest(key=PART, expires=120))
    assert answer == {"url": f"https://storage.test/{own()}/{PART}?signed", "key": PART, "expires": 120}
    assert signed == [(own(), PART, 120, "put_object")]
    for wrong in (LIST, "datasets/41/data.parquet", "datasets/41/a/b/000000.parquet", "out/41/a/000000.parquet",
                  "datasets/41/../42/000000.parquet", "datasets/41/a/000001.parquet", "cache/41/a/000000.parquet"):
        with pytest.raises(HTTPException) as refused:
            files.upload_link(files.UploadLinkRequest(key=wrong))
        assert refused.value.status_code == 422, wrong
    with pytest.raises(HTTPException) as refused:
        files.upload_link(files.UploadLinkRequest(key=PART, bucket="someone-elses"))
    assert refused.value.status_code == 422 and len(signed) == 1


def test_the_first_part_makes_the_datasource_and_the_next_grows_it(engine_storage):
    storage, _ = engine_storage
    put(storage, TABLE.slice(0, 5), PART)
    first = files.append_part(files.AppendPartRequest(part_key=PART, manifest_key=LIST))
    assert (first["key"], first["rows"], first["rows_added"], first["parts"], first["dropped"]) == (LIST, 5, 5, 1, [])
    second_list = LIST.replace("0000000a", "0000000b")
    second_part = parts_write.part_key_of(second_list)
    put(storage, TABLE.slice(5, 7), second_part)
    second = files.append_part(files.AppendPartRequest(key=LIST, part_key=second_part, manifest_key=second_list, bucket=own()))
    assert (second["rows"], second["rows_added"], second["parts"], second["dropped"]) == (12, 7, 2, [LIST])


def test_the_appends_refusals_are_sentences_with_their_status(engine_storage):
    storage, _ = engine_storage
    put(storage, TABLE.slice(0, 5), PART)
    files.append_part(files.AppendPartRequest(part_key=PART, manifest_key=LIST))
    other_list = LIST.replace("0000000a", "0000000b")
    other_part = parts_write.part_key_of(other_list)
    put(storage, TABLE.slice(5, 2).drop("note"), other_part)
    cases = [
        (dict(key=LIST, part_key=other_part, manifest_key=other_list), 422, "removed: note"),          # other columns
        (dict(key=LIST, part_key=other_part.replace("0b", "0c"), manifest_key=other_list.replace("0b", "0c")), 422, "is not in the storage"),
        (dict(key="datasets/41/gone.parts.json", part_key=other_part, manifest_key=other_list), 404, "Source not found"),
        (dict(key="cache/ab12.parquet", part_key=other_part, manifest_key=other_list), 422, "Only a datasource"),
        (dict(key=LIST, part_key=other_part, manifest_key="datasets/41/x.parquet"), 422, "not a list of parts and its part"),
        (dict(key=LIST, part_key=other_part, manifest_key=LIST), 422, ""),                               # over itself, or not its part
        (dict(key=LIST, part_key=other_part, manifest_key=other_list, bucket="someone-elses"), 422, "not in the engine's bucket"),
    ]
    before = dict(storage.blobs)
    for body, status, said in cases:
        with pytest.raises(HTTPException) as refused:
            files.append_part(files.AppendPartRequest(**body))
        assert refused.value.status_code == status and said in str(refused.value.detail), body
    assert storage.blobs == before
