"""The copy of a materialized model's wide table on a ClickHouse server, sorted and indexed (docs/specs/semantic-models.md,
«The wide table's order and indexes»), against a real server.

Turned on by CLICKHOUSE_TEST_HOST, CLICKHOUSE_TEST_S3_ENDPOINT (the storage as THE SERVER sees it) and a storage the tests
reach (STORAGE__ENDPOINT and its keys): the copy is made with `s3()`, so the server must read the files from somewhere.
"""
from __future__ import annotations

import datetime as dt
import os

import polars as pl
import pytest

from app.core.config import ClickHouseExternalSettings
from app.engine.base import DataSource
from app.engine.cache import StepCache
from app.semantic import layout as semlayout
from app.semantic import model as semmodel
from app.semantic import service
from tests import semantic_fixtures as F
from tests.fakes import FakeRedis

pytestmark = pytest.mark.skipif(
    not (os.getenv("CLICKHOUSE_TEST_HOST") and os.getenv("CLICKHOUSE_TEST_S3_ENDPOINT")),
    reason="serve un ClickHouse con lo storage (CLICKHOUSE_TEST_HOST, CLICKHOUSE_TEST_S3_ENDPOINT)")

ROWS = 3000


@pytest.fixture
def world():
    from app.utils import get_storage_service

    storage = get_storage_service()
    cfg = ClickHouseExternalSettings(
        host=os.environ["CLICKHOUSE_TEST_HOST"], port=int(os.getenv("CLICKHOUSE_TEST_PORT", "8123")),
        username=os.getenv("CLICKHOUSE_TEST_USER", "default"), password=os.getenv("CLICKHOUSE_TEST_PASSWORD", ""),
        database=os.getenv("CLICKHOUSE_TEST_DB", "default"), transport="s3",
        s3_endpoint=os.environ["CLICKHOUSE_TEST_S3_ENDPOINT"], materialize_min_rows=1, materialize_model_min_rows=1)
    from app.engine.clickhouse_engine import ClickHouseEngine

    engine = ClickHouseEngine(storage=storage, cache=StepCache(storage, redis_client=FakeRedis()), cfg=cfg)
    ctx = engine._client()
    db = cfg.matview_database
    yield engine, storage, ctx, cfg
    for (name,) in ctx.query(f"SELECT name FROM system.tables WHERE database = '{db}' AND startsWith(name, '_mv_')").result_rows:
        ctx.command(f"DROP TABLE IF EXISTS `{db}`.`{name}` SYNC")


def wide_table(storage, key: str) -> DataSource:
    """A wide table as the fixture model's flatten gives it: a text column of 3 values, one of 600, a date and its levels."""
    days = [dt.date(2024, 1, 1) + dt.timedelta(days=i % 700) for i in range(ROWS)]
    df = pl.DataFrame({
        "Regione": [("Nord", "Centro", "Sud")[i % 3] for i in range(ROWS)],
        "Cliente": [f"cliente {i % 600}" for i in range(ROWS)],
        "Fascia": [("Giovani", "Adulti")[i % 2] for i in range(ROWS)],
        "Data ordine": days,
        "Data ordine.year": [d.year for d in days], "Data ordine.quarter": [(d.month - 1) // 3 + 1 for d in days],
        "Data ordine.month": [d.month for d in days], "Data ordine.day": [d.day for d in days],
        "Data ordine.week": [d.isocalendar()[1] for d in days],
        "sales.amount": [float(i) for i in range(ROWS)],
    })
    path = f"/tmp/{key.replace('/', '_')}"
    df.write_parquet(path)
    try:
        storage.upload_file(path, F.BUCKET, key)
    finally:
        os.unlink(path)
    return DataSource(bucket=F.BUCKET, key=key)


def layout_of(df_columns: list[str]) -> dict:
    kinds = {"Regione": "text", "Cliente": "text", "Fascia": "text", "Data ordine": "date"}
    return semlayout.layout(semmodel.parse(F.model()), [{"name": c, "kind": kinds.get(c, "int")} for c in df_columns])


def copies(ctx, db: str) -> list[dict]:
    rows = ctx.query(f"SELECT name, sorting_key FROM system.tables WHERE database = '{db}' AND startsWith(name, '_mv_')").result_rows
    out = []
    for name, sorting in rows:
        ix = ctx.query(f"SELECT expr, type FROM system.data_skipping_indices WHERE database = '{db}' AND table = '{name}'").result_rows
        out.append({"name": name, "sorting_key": sorting, "indexes": {e.strip("`"): t for e, t in ix}})
    return out


def test_pinned_copy_is_sorted_indexed_and_found_by_the_question(world):
    engine, storage, ctx, cfg = world
    src = wide_table(storage, "semantic/live_wide_1.parquet")
    columns = ["Regione", "Cliente", "Fascia", "Data ordine", *(f"Data ordine.{lv}" for lv in semmodel.DATE_LEVELS), "sales.amount"]
    wide = layout_of(columns)
    engine.pin_copy(src, {**wide, "group": "semantic-model:1"})

    made = copies(ctx, cfg.matview_database)
    assert len(made) == 1
    assert made[0]["sorting_key"] == "`Data ordine`"
    ix = made[0]["indexes"]
    assert ix["Regione"] == "set" and ix["Fascia"] == "set"  # a few values: exact
    assert ix["Cliente"] == "bloom_filter"  # many values
    assert ix["Data ordine.year"] == "minmax" and "Data ordine" not in ix  # the primary key's column has no index of its own

    # a question over the wide table asks for the very same copy: no second one is made, and it answers from it
    reads = []
    real = engine.matviews.resolve
    engine.matviews.resolve = lambda *a, **k: reads.append(real(*a, **k)) or reads[-1]
    columns_json = [{"name": c, "dtype": "Float64" if c == "sales.amount" else "String" if c in ("Regione", "Cliente", "Fascia")
                     else "Date" if c == "Data ordine" else "Int64"} for c in columns]
    flat = {"bucket": src.bucket, "key": src.key, "columns": columns_json}
    model = F.model()
    model["measures"] = [{"name": "Totale", "expression": "SUM([sales.amount])"}]
    answer = service.query_payload({"model": model, "engine": "clickhouse", "flat": flat,
                                    "question": {"measures": ["Totale"], "attributes": ["Regione"],
                                                 "filters": [{"attribute": "Regione", "op": "in", "value": ["Nord"]}]}},
                                   lambda name: engine)
    assert [r["Regione"] for r in answer["rows"]] == ["Nord"]
    assert reads and reads[-1] and "_mv_" in reads[-1]
    assert len(copies(ctx, cfg.matview_database)) == 1

    # the next run of the model pins its new table: the old copy is not dropped (a question may read it), it is let go
    src2 = wide_table(storage, "semantic/live_wide_2.parquet")
    engine.pin_copy(src2, {**wide, "group": "semantic-model:1"})
    assert len(copies(ctx, cfg.matview_database)) == 2
    assert engine.matviews._pinned() == {engine.matviews._sid(src2, wide["order_by"], {"minmax": wide["minmax"], "bloom": wide["bloom"]})}


def test_a_column_that_is_not_there_and_a_bloom_filter_on_a_date_are_left_out_of_the_indexes(world):
    engine, storage, ctx, cfg = world
    src = wide_table(storage, "semantic/live_wide_3.parquet")
    # a column that is not there, and a date asked a bloom filter (a Date32 refuses it): both left out. The fall-back
    # of a server that refuses the indexes is tested in test_matview_build.py
    engine.pin_copy(src, {"order_by": ["Data ordine", "nowhere"], "minmax": ["nowhere", "Cliente"], "bloom": ["Data ordine", "Fascia"],
                          "group": "semantic-model:2"})
    made = copies(ctx, cfg.matview_database)
    assert len(made) == 1 and made[0]["sorting_key"] == "`Data ordine`"
    assert made[0]["indexes"] == {"Cliente": "minmax", "Fascia": "set"}
