"""What the hand-made oracles of the models' measures share: the eight rows of the spec's table
(docs/specs/semantic-measures-context.md, «Tests»; drawn in test_semantic_context_oracle.py), a model over them, and
the ways of asking and comparing. Each oracle brings its own measures with `Oracle`."""
from __future__ import annotations

import datetime as dt
import importlib.util
import math
import os

import polars as pl
import pytest

from app.semantic import check as semcheck
from app.semantic import model as semmodel
from app.semantic.model import Schema
from tests import semantic_fixtures as F

ENGINES = [
    "duckdb",
    pytest.param("chdb", marks=pytest.mark.skipif(importlib.util.find_spec("chdb") is None, reason="chdb assente")),
    pytest.param("clickhouse", marks=pytest.mark.skipif(not os.getenv("CLICKHOUSE_TEST_HOST"), reason="serve CLICKHOUSE_TEST_HOST")),
]
N = None
D = dt.date
SALES = pl.DataFrame({
    "id": [1, 2, 3, 4, 5, 6, 7, 8],
    "date": [D(2024, 2, 29), D(2025, 1, 10), D(2025, 2, 15), D(2025, 1, 5), D(2026, 1, 20), D(2026, 2, 10), D(2026, 2, 25), D(2026, 3, 2)],
    "region": ["Nord", "Nord", "Nord", "Sud", "Nord", "Nord", "Sud", "Sud"],
    "customer": ["c1", "c1", "c2", "c4", "c1", "c3", "c4", "c1"],
    "amount": [30.0, 100.0, 50.0, 40.0, 120.0, 80.0, 60.0, 100.0],
})
Y, M = "Data.year", "Data.month"
DAY, QUARTER, WEEK = "Data.day", "Data.quarter", "Data.week"
YM = [Y, M]
Y26 = {"attribute": Y, "op": "=", "value": 2026}
SCHEMA = {"sales": Schema({"id": "Int64", "date": "Date", "region": "String", "customer": "String", "amount": "Float64"})}
NULLS = pl.DataFrame({
    "id": [1, 2, 3, 4, 5], "date": [D(2025, 1, 1), D(2025, 2, 1), N, D(2025, 3, 1), N],
    "region": ["Nord", N, "Nord", N, "Sud"], "customer": ["c1", "c2", "c3", "c4", "c5"], "amount": [10.0, 20.0, 40.0, -20.0, 0.0],
})
MEASURES = {
    "Ricavi": "SUM([sales.amount])", "Clienti": "COUNTDISTINCT([sales.customer])",
    "Totale": "TOTAL([Ricavi])", "Totale clienti": "TOTAL([Clienti])",
    "Quota": "PERCENT([Ricavi])", "Quota clienti": "PERCENT([Clienti])", "Quota storia": 'PERCENT([Ricavi], "Regione")',
    "Totale anno": 'TOTAL([Ricavi], "Data.year")', "Totale regione": 'TOTAL([Ricavi], "Regione")',
    "Senza filtri": "UNFILTERED([Ricavi])", "Senza filtri regione": 'UNFILTERED([Ricavi], "Regione")',
    "Senza filtro anno": 'UNFILTERED([Ricavi], "Data.year")', "Senza filtro data": 'UNFILTERED([Ricavi], "Data")',
    "Media": "AVG([sales.amount])", "Totale media": "TOTAL([Media])", "Minimo": "MIN([sales.amount])", "Totale minimo": "TOTAL([Minimo])",
    "Importi grandi": "SUMIF([sales.amount] > 50, [sales.amount])", "Totale grandi": "TOTAL([Importi grandi])",
    "Righe": "COUNT()", "Totale righe": "TOTAL([Righe])",
    "Per cliente": "[Ricavi] / [Clienti]", "Totale per cliente": "TOTAL([Per cliente])",
    "Peso": "[Ricavi] / TOTAL([Ricavi])",  # a measure that mixes the cell's value and a total
}


class Oracle:
    """A model over the table with `measures`, the world that answers it, and what the check says of one more."""

    def __init__(self, measures: dict[str, str]):
        self.measures = measures

    def model(self, **changes) -> dict:
        base = {"tables": [], "hierarchies": [], "measures": [{"name": k, "expression": v} for k, v in self.measures.items()], "attributes": [
            {"name": "Regione", "table": "sales", "column": "region"}, {"name": "Cliente", "table": "sales", "column": "customer"},
            {"name": "Data", "table": "sales", "column": "date", "dates": True}]}
        return F.model(**{**base, **changes})

    def world(self, storage, engine="duckdb", sales=SALES, **changes) -> F.World:
        return F.World(storage, engine=engine, model_json=self.model(**changes), sales=sales)

    def problems(self, expression: str, **extra) -> list[semcheck.Problem]:
        m = self.model()
        m["measures"] = [*m["measures"], {"name": "X", "expression": expression}]
        m.update(extra)
        return [p for p in semcheck.check_model(semmodel.parse(m), SCHEMA) if p.path == f"measures[{len(m['measures']) - 1}].expression"]

    def message(self, expression: str, **extra) -> str:
        found = self.problems(expression, **extra)
        assert len(found) == 1, [p.to_json() for p in found]
        return found[0].message


BASE = Oracle(MEASURES)
model, world, problems, message = BASE.model, BASE.world, BASE.problems, BASE.message


def close(a, b) -> bool:
    if a is None or b is None:
        return a is None and b is None
    return math.isclose(a, b, rel_tol=1e-9, abs_tol=1e-9)


def cells(rows: list[dict], keys: list[str], measure: str) -> dict:
    return {tuple(r[k] for k in keys): r[measure] for r in rows}


def check(rows: list[dict], keys: list[str], measure: str, want: dict) -> None:
    got = cells(rows, keys, measure)
    assert got.keys() == want.keys(), (measure, got)
    assert all(close(got[k], want[k]) for k in want), (measure, got, want)


def rows_of(w: F.World, keys: list[str], measures: list[str], **q) -> list[dict]:
    return w.rows({"measures": measures, "attributes": keys, **q})


def year_is(*values, op="in") -> dict:
    return {"attribute": Y, "op": op, "values": list(values)}


def on_date(op, *v, attribute="Data") -> dict:
    return {"attribute": attribute, "op": op, **({"values": list(v)} if op in ("in", "between") else {"value": v[0]})}


PERMISSIONS = pl.DataFrame({"utente": ["nordista", "boss"], "regione": ["Nord", "*"]})


def ruled(storage, engine="duckdb") -> F.World:
    m = model()
    m["row_rules"] = [{"attribute": "Regione", "permissions": {"datasource_id": 90, "who": "utente", "value": "regione"}}]
    w = F.World(storage, engine=engine, model_json=m, sales=SALES)
    w.permissions = [{"source": {"bucket": s.bucket, "key": s.key}} for s in F.upload_all(storage, perm0=PERMISSIONS).values()]
    return w


def ask(w: F.World, who: str, measures: list[str], attributes: list[str], **q) -> list[dict]:
    return w.query({"measures": measures, "attributes": attributes, **q}, asker={"login": who}, permissions=w.permissions)["rows"]


def joins(plan: dict) -> list[dict]:
    return [o for o in plan["operations"] if o["type"] == "join"]


def modelled_aggregates(*grains: list[str]) -> dict:
    return model(aggregates=[{"name": f"g{i}", "grain": g} for i, g in enumerate(grains)])
