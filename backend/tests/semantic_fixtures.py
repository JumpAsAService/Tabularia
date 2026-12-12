"""The small tables of the semantic models' tests: a few rows each, made so that every case of
the spec has its row (a missing key, a NULL key, a name with an apostrophe, a NULL amount).

    sales(id, customer_id, order_date, amount, cost, qty)      the facts, 8 rows
    customer(id, name, region_code, age)                        4 customers: c9 is not there, c4 has no sale
    region(code, name)                                          IT, FR, DE
"""
from __future__ import annotations

import datetime as dt
import os

import polars as pl

from app.engine.cache import StepCache
from app.engine.base import DataSource
from tests.conftest import upload_df
from tests.fakes import FakeRedis

SALES = pl.DataFrame({
    "id": [1, 2, 3, 4, 5, 6, 7, 8],
    "customer_id": ["c1", "c1", "c2", "c3", "c9", "c2", None, "c3"],  # c9 is in no customer, one key is NULL
    "order_date": [dt.date(2024, 1, 15), dt.date(2024, 2, 10), dt.date(2024, 2, 29), dt.date(2024, 3, 31),
                   dt.date(2025, 1, 1), dt.date(2025, 1, 5), dt.date(2025, 2, 14), dt.date(2025, 3, 2)],
    "amount": [100.0, 50.0, 200.0, 80.0, 40.0, None, 10.0, 20.0],
    "cost": [60.0, 30.0, 120.0, None, 10.0, 5.0, 5.0, 20.0],
    "qty": [2, 1, 4, 3, 1, 1, 1, 2],
})
CUSTOMER = pl.DataFrame({
    "id": ["c1", "c2", "c3", "c4"],
    "name": ["Alice", "Bob", "O'Brien \\ \"Q\" ü", "Zoë"],
    "region_code": ["IT", "FR", "IT", "DE"],
    "age": [25, 40, 33, 50],
})
REGION = pl.DataFrame({"code": ["IT", "FR", "DE"], "name": ["Italia", "Francia", "Germania"]})

BUCKET = os.getenv("TEST_BUCKET") or "data-prep"


def model(**changes) -> dict:
    """The model of the tests: a star with a snowflake (sales → customer → region)."""
    base = {
        "format": 1,
        "facts": {"alias": "sales", "datasource_id": 1},
        "tables": [
            {"alias": "customer", "datasource_id": 2, "join": {"from": "sales", "on": [["customer_id", "id"]]}},
            {"alias": "region", "datasource_id": 3, "join": {"from": "customer", "on": [["region_code", "code"]]}},
        ],
        "attributes": [
            {"name": "Cliente", "table": "customer", "column": "name"},
            {"name": "Regione", "table": "region", "column": "name"},
            {"name": "Fascia", "table": "customer", "expression": 'IF([customer.age] < 30, "Giovani", "Adulti")'},
            {"name": "Data ordine", "table": "sales", "column": "order_date", "dates": True},
        ],
        "hierarchies": [{"name": "Geografia", "levels": ["Regione", "Cliente"]}],
        "measures": [
            {"name": "Ricavi", "expression": "SUM([sales.amount])", "format": "#,##0.00"},
            {"name": "Costi", "expression": "SUM([sales.cost])"},
            {"name": "Margine %", "expression": "ROUND(100 * ([Ricavi] - [Costi]) / [Ricavi], 1)"},
            {"name": "Righe", "expression": "COUNT()"},
            {"name": "Clienti", "expression": "COUNTDISTINCT([sales.customer_id])"},
        ],
        "mode": "live",
    }
    base.update(changes)
    return base


def engine_named(name: str, storage):
    """An engine of the tests, over the fake storage; `clickhouse` needs CLICKHOUSE_TEST_HOST."""
    cache = StepCache(storage, redis_client=FakeRedis())
    if name == "duckdb":
        from app.engine.duckdb_engine import DuckDBEngine

        return DuckDBEngine(storage=storage, cache=cache)
    if name == "chdb":
        from app.engine.chdb_engine import ChdbEngine

        return ChdbEngine(storage=storage, cache=cache)
    if name == "clickhouse":
        from app.core.config import ClickHouseExternalSettings
        from app.engine.clickhouse_engine import ClickHouseEngine

        cfg = ClickHouseExternalSettings(
            host=os.getenv("CLICKHOUSE_TEST_HOST", ""), port=int(os.getenv("CLICKHOUSE_TEST_PORT", "8123")),
            username=os.getenv("CLICKHOUSE_TEST_USER", "default"), password=os.getenv("CLICKHOUSE_TEST_PASSWORD", ""),
            database=os.getenv("CLICKHOUSE_TEST_DB", "default"), transport="push")
        return ClickHouseEngine(storage=storage, cache=cache, cfg=cfg)
    raise AssertionError(name)


def upload_all(storage, **frames: pl.DataFrame) -> dict[str, DataSource]:
    return {alias: upload_df(storage, df, f"datasets/semantic_{alias}.parquet") for alias, df in frames.items()}


def tables_payload(sources: dict[str, DataSource]) -> dict:
    return {alias: {"source": {"bucket": s.bucket, "key": s.key}} for alias, s in sources.items()}


PERMISSIONS = pl.DataFrame({
    "utente": ["alice", "alice", "boss", "eu", "eu", "carol", "dan", "bob@x.com", "pat", "pat", "ned", "ned", "ned"],
    "regione": ["Italia", "Francia", "*", "Francia", "Germania", "Italia", "Italia", "*", "O'Brien \\ \"Q\" ü",
                "x' OR '1'='1", "2", "4", "abc"],
})
PERMISSIONS_FASCIA = pl.DataFrame({"utente": ["carol", "dan", "boss"], "fascia": ["Giovani", "Adulti", "*"]})


class World:
    """A model, its tables on a fake storage, and an engine that answers: what a test asks questions of."""

    def __init__(self, storage, engine: str = "duckdb", model_json: dict | None = None, **frames: pl.DataFrame):
        self.storage = storage
        self.engine_name = engine
        self.engine = engine_named(engine, storage)
        self.model = model_json if model_json is not None else model()
        defaults = {"sales": SALES, "customer": CUSTOMER, "region": REGION}
        self.frames = {**defaults, **frames}
        self.sources = upload_all(storage, **self.frames)
        self.tables = tables_payload(self.sources)

    def payload(self, question=None, **extra) -> dict:
        out = {"model": self.model, "tables": self.tables, "engine": self.engine_name}
        if question is not None:
            out["question"] = question
        out.update(extra)
        return out

    def engines(self, name):
        return self.engine

    def query(self, question, **extra) -> dict:
        from app.semantic import service

        return service.query_payload(self.payload(question, **extra), self.engines)

    def rows(self, question, **extra) -> list[dict]:
        return self.query(question, **extra)["rows"]

    def compile(self, question=None, **extra) -> dict:
        from app.semantic import service

        if question is not None:
            extra.setdefault("form", "question")
        return service.compile_payload(self.payload(question, **extra), self.engines)

    def check(self, **extra) -> dict:
        from app.semantic import service

        return service.check_payload(self.payload(**extra), self.engines)
