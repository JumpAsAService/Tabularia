"""The small tables of the semantic models' tests: a few rows each, made so that every case of
the spec has its row (a missing key, a NULL key, a name with an apostrophe, a NULL amount).

    sales(id, customer_id, order_date, amount, cost, qty)      the facts, 8 rows
    customer(id, name, region_code, age)                        4 customers: c9 is not there, c4 has no sale
    region(code, name)                                          IT, FR, DE
"""
from __future__ import annotations

import datetime as dt
import importlib.util
import math
import os

import polars as pl
import pytest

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
        self.sends_columns = True
        self._columns: dict[tuple[str, str], list[dict]] = {}

    def tables_sent(self) -> dict:
        """The tables with their columns, as the gateway sends them: without, the engine reads the schema of every
        table again for every question (`sends_columns = False` asks it to). A table that cannot be read is sent as it is."""
        return {alias: self._with_columns(t) for alias, t in self.tables.items()} if self.sends_columns else self.tables

    def _with_columns(self, table: dict) -> dict:
        from app.semantic import service

        source = table.get("source") if isinstance(table, dict) else None
        if not source or "columns" in table:
            return table
        key = (source.get("bucket"), source.get("key"))
        if key not in self._columns:
            try:
                schema = service.read_schema(self.engine, source)
            except Exception:  # noqa: BLE001 — the question itself says what is wrong with it
                return table
            self._columns[key] = [{"name": n, "dtype": d} for n, d in schema.columns.items()]
        return {**table, "columns": self._columns[key]}

    def payload(self, question=None, **extra) -> dict:
        out = {"model": self.model, "tables": self.tables_sent(), "engine": self.engine_name}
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


# ── shared by the tests of the models ────────────────────────────────────────
ENGINES = ["duckdb", pytest.param("chdb", marks=pytest.mark.skipif(importlib.util.find_spec("chdb") is None, reason="chdb assente"))]


def ruled(storage, *attributes: str, mode_extra=None) -> World:
    """The model with a rule on each named attribute, and the permissions of the fixtures as their datasources."""
    m = model()
    m["attributes"].append({"name": "Eta", "table": "customer", "column": "age"})
    columns = {"Regione": ("utente", "regione"), "Fascia": ("utente", "fascia"), "Eta": ("utente", "regione")}
    frames = {"Regione": PERMISSIONS, "Fascia": PERMISSIONS_FASCIA, "Eta": PERMISSIONS}
    m["row_rules"] = [{"attribute": a, "permissions": {"datasource_id": 90 + i, "who": columns[a][0], "value": columns[a][1]}}
                      for i, a in enumerate(attributes)]
    w = World(storage, model_json=m)
    w.permissions = [{"source": {"bucket": s.bucket, "key": s.key}} for s in
                     upload_all(storage, **{f"perm{i}": frames[a] for i, a in enumerate(attributes)}).values()]
    return w


def ask(w: World, who, question=None, **extra) -> dict:
    return w.query(question or {"measures": ["Righe"], "attributes": ["Regione"]}, asker=who, permissions=w.permissions, **extra)


def settings(monkeypatch, **semantic):
    from app.core import config

    s = config.get_settings().model_copy(deep=True)
    for k, v in semantic.items():
        setattr(s.semantic, k, v)
    monkeypatch.setattr(config, "get_settings", lambda: s)


def many_model(**changes) -> dict:
    m = model()
    m["tables"] = [*m["tables"],
                   {"alias": "sale_promo", "datasource_id": 4, "join": {"from": "sales", "on": [["id", "sale_id"]], "many": True}},
                   {"alias": "promo", "datasource_id": 5, "join": {"from": "sale_promo", "on": [["promo_id", "id"]]}}]
    m["attributes"] = [*m["attributes"],
                       {"name": "Promozione", "table": "promo", "column": "name"},
                       {"name": "Tipo promo", "table": "promo", "column": "kind"}]
    m["measures"] = [*m["measures"],
                     {"name": "Con piu pezzi", "expression": "SUMIF([sales.qty] > 1, [sales.amount])"},
                     {"name": "Righe con piu pezzi", "expression": "COUNTIF([sales.qty] > 1)"},
                     {"name": "Importo medio per giorno", "expression": "SUM([sales.amount])",
                      "semi_additive": [{"attribute": "Data ordine", "take": "avg"}]}]
    m.update(changes)
    return m


# ── semi-additive measures: a few rows of stock (test_semantic_semi_additive.py) ──
STOCK = pl.DataFrame({
    "warehouse": ["A", "A", "A", "A", "B", "B", "B", "B"],
    "day": [dt.date(2024, 1, 30), dt.date(2024, 1, 31), dt.date(2024, 2, 10), dt.date(2024, 2, 20),
            dt.date(2024, 1, 31), dt.date(2024, 2, 15), dt.date(2024, 2, 28), dt.date(2024, 2, 28)],
    "qty": [10, 12, 20, 25, 5, 8, 4, 3],
})


def stock_model(*measures: dict, **changes) -> dict:
    m = {
        "format": 1, "facts": {"alias": "stock", "datasource_id": 1}, "tables": [],
        "attributes": [{"name": "Magazzino", "table": "stock", "column": "warehouse"},
                       {"name": "Data", "table": "stock", "column": "day", "dates": True},
                       {"name": "Scenario", "table": "stock", "column": "scenario"}],
        "measures": [
            {"name": "Giacenza", "expression": "SUM([stock.qty])", "semi_additive": [{"attribute": "Data", "take": "last"}]},
            {"name": "Movimenti", "expression": "SUM([stock.qty])"},
            {"name": "Righe", "expression": "COUNT()"},
            *measures,
        ],
        "mode": "live",
    }
    m.update(changes)
    return m


def stock_world(storage, frame=STOCK, *measures, engine="duckdb", model_json=None, **changes) -> World:
    if "scenario" not in frame.columns:
        m = model_json or stock_model(*measures, **changes)
        m["attributes"] = [a for a in m["attributes"] if a["name"] != "Scenario"]
    else:
        m = model_json or stock_model(*measures, **changes)
    return World(storage, engine=engine, model_json=m, stock=frame)


# ── aggregates: the same answer from them and from the tables ────────────────
MEDIO = {"name": "Medio", "expression": "AVG([sales.amount])"}
CARO = {"name": "Importo massimo", "expression": "MAX([sales.amount])"}
PRIMO = {"name": "Prima data", "expression": "MIN([sales.order_date])"}
SE = {"name": "Ricavi se", "expression": "SUMIF([sales.qty] > 1, [sales.amount])"}


def modelled(*aggregates: dict, **changes) -> dict:
    m = model(aggregates=list(aggregates), **changes)
    m["measures"] = [*m["measures"], MEDIO, CARO, PRIMO, SE]
    return m


def agg(name: str, *grain: str) -> dict:
    return {"name": name, "grain": list(grain)}


def written(w: World, **extra) -> list[dict]:
    """Write the model as a run does: the wide table first (the engine's chain of `form: flatten`, kept as `w.flat`, what a
    question over a materialized model reads), then every aggregate of the model WORKED OUT FROM THAT TABLE."""
    plan = w.compile(form="flatten", **extra)["plan"]
    wide = "semantic/wide.parquet"
    done = w.engine.run(source=DataSource(bucket=plan["bucket"], key=plan["input_key"]), operations=plan["operations"],
                        destination=DataSource(bucket=plan["bucket"], key=wide))
    w.flat = {"bucket": plan["bucket"], "key": wide, "columns": [{"name": c.name, "dtype": c.dtype} for c in done.columns]}
    out = []
    for a in w.model.get("aggregates", []):
        plan = w.compile(form="aggregate", aggregate=a["name"], wide={"bucket": plan["bucket"], "key": wide}, **extra)["plan"]
        assert plan["input_key"] == wide, "an aggregate is read from the wide table, not from the facts"
        key = f"semantic/aggregates/{a['name']}.parquet"
        done = w.engine.run(source=DataSource(bucket=plan["bucket"], key=plan["input_key"]), operations=plan["operations"],
                            destination=DataSource(bucket=plan["bucket"], key=key))
        out.append({"name": a["name"], "bucket": plan["bucket"], "key": key, "rows": done.rows_written, "parts": plan["parts"]})
    return out


def same(a, b) -> bool:
    if isinstance(a, float) or isinstance(b, float):
        return a is not None and b is not None and math.isclose(a, b, rel_tol=1e-9, abs_tol=1e-9)
    return a == b


def both(w: World, offered: list[dict], question: dict, used: str | None, **extra) -> dict:
    """The answer from the aggregates and from the wide table (what a materialized model answers without them): the same,
    and read from `used` (None: the table)."""
    from_agg = w.query(question, aggregates=offered, flat=w.flat, **extra)
    from_tables = w.query(question, flat=w.flat, **extra)
    assert from_agg.get("aggregate") == used, from_agg.get("aggregate")
    assert "aggregate" not in from_tables
    assert [(c["name"], c["kind"], c["format"]) for c in from_agg["columns"]] == [(c["name"], c["kind"], c["format"]) for c in from_tables["columns"]]
    assert len(from_agg["rows"]) == len(from_tables["rows"]) and from_agg["truncated"] == from_tables["truncated"]
    for x, y in zip(from_agg["rows"], from_tables["rows"]):
        assert x.keys() == y.keys() and all(same(x[k], y[k]) for k in x), (x, y)
    return from_agg


class _Writer:
    """An engine that writes a file for each chain it is given, and fails on the one named."""

    def __init__(self, storage, fail_on: str = ""):
        self.storage, self.fail_on, self.done = storage, fail_on, []

    def run(self, source, operations, destination):
        from app.engine.base import RunResult

        if destination.key == self.fail_on:
            raise RuntimeError("the engine failed")
        self.storage.blobs[(destination.bucket, destination.key)] = b"x"
        self.done.append(destination.key)
        return RunResult(destination=destination, rows_written=3, columns=[])
