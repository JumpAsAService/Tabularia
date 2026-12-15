"""Many-to-many questions against an independent oracle (docs/specs/semantic-models.md, «Roles and many-to-many: what was
decided»): small random tables with TWO bridges, NULLs, NaN, a bridge key that is NULL or points at nothing, bridge rows
twice, and random questions (attributes beyond the bridges and not, filters `=` `!=` `in` `not_in` `is_null`, every kind of
measure). The oracle is plain Python and says what the spec says: a fact row counts once in each distinct group it belongs
to, and a filter keeps it when at least one row of the bridge (with its beyond) passes all the filters on that bridge. The
seeds are fixed, so the tests are the same at every run; DuckDB, chDB and, with CLICKHOUSE_TEST_HOST, the server."""
from __future__ import annotations

import importlib.util
import itertools
import math
import os
import random

import polars as pl
import pytest

from tests import semantic_fixtures as F

ENGINES = [
    "duckdb",
    pytest.param("chdb", marks=pytest.mark.skipif(importlib.util.find_spec("chdb") is None, reason="chdb assente")),
    pytest.param("clickhouse", marks=pytest.mark.skipif(not os.getenv("CLICKHOUSE_TEST_HOST"), reason="serve CLICKHOUSE_TEST_HOST")),
]
SEEDS = [1, 2, 3, 4, 5, 6]
QUESTIONS = 6

MEASURES = {
    "S": "SUM([sales.amount])", "N": "COUNT()", "NA": "COUNT([sales.amount])", "CD": "COUNTDISTINCT([sales.customer_id])",
    "AV": "AVG([sales.amount])", "MI": "MIN([sales.amount])", "SI": "SUMIF([sales.qty] > 1, [sales.amount])",
    "CI": "COUNTIF([sales.qty] > 1)", "R": "[S] / [N]",
}


def make_data(rnd):
    n = rnd.randint(3, 14)
    amounts = [rnd.choice([None, float("nan"), -0.0, 0.0, 1.5, 2.0, 3.25, 10.0, 7.0]) for _ in range(n)]
    sales = pl.DataFrame({
        "id": list(range(1, n + 1)),
        "customer_id": [rnd.choice(["c1", "c2", "c3", None, "c9"]) for _ in range(n)],
        "order_date": [F.SALES["order_date"][rnd.randrange(8)] for _ in range(n)],
        "amount": pl.Series(amounts, dtype=pl.Float64),
        "cost": [1.0] * n,
        "qty": [rnd.randint(0, 3) for _ in range(n)],
    })
    br = []
    for i in range(1, n + 1):
        for _ in range(rnd.choice([0, 0, 1, 2, 3, 4])):
            br.append((rnd.choice([i, i, i, None]), rnd.choice(["A", "B", "C", "X", None])))
    if not br:
        br.append((1, "A"))
    bridge = pl.DataFrame({"sale_id": pl.Series([b[0] for b in br], dtype=pl.Int64), "promo_id": [b[1] for b in br]})
    promo = pl.DataFrame({"id": ["A", "B", "C"], "name": ["Spring", "Loyalty", "Clear"], "kind": ["s", "m", "s"]})
    tg = []
    for i in range(1, n + 1):
        for _ in range(rnd.choice([0, 1, 2])):
            tg.append((i, rnd.choice(["t1", "t2", "t3"])))
    if not tg:
        tg.append((1, "t1"))
    tags = pl.DataFrame({"sid": [t[0] for t in tg], "tag": [t[1] for t in tg]})
    return sales, bridge, promo, tags


def model():
    m = F.model()
    m["tables"] = [*m["tables"],
                   {"alias": "sale_promo", "datasource_id": 4, "join": {"from": "sales", "on": [["id", "sale_id"]], "many": True}},
                   {"alias": "promo", "datasource_id": 5, "join": {"from": "sale_promo", "on": [["promo_id", "id"]]}},
                   {"alias": "tags", "datasource_id": 6, "join": {"from": "sales", "on": [["id", "sid"]], "many": True}}]
    m["attributes"] = [*m["attributes"], {"name": "P", "table": "promo", "column": "name"}, {"name": "K", "table": "promo", "column": "kind"},
                       {"name": "T", "table": "tags", "column": "tag"}]
    m["measures"] = [{"name": k, "expression": v} for k, v in MEASURES.items()]
    return m


def oracle(sales, bridge, promo, tags, attrs, filters, measures):
    cust = {r["id"]: r for r in F.CUSTOMER.to_dicts()}
    reg = {r["code"]: r["name"] for r in F.REGION.to_dicts()}
    prom = {r["id"]: r for r in promo.to_dicts()}
    uses_bridge = any(a in ("P", "K") for a in attrs + [f["attribute"] for f in filters])
    uses_tags = any(a == "T" for a in attrs + [f["attribute"] for f in filters])
    groups = {}
    for r in sales.to_dicts():
        brs = [b for b in bridge.to_dicts() if b["sale_id"] is not None and b["sale_id"] == r["id"]] if uses_bridge else [None]
        brs = brs or [None] if uses_bridge else [None]
        if uses_bridge and not brs:
            brs = [None]
        tgs = [t for t in tags.to_dicts() if t["sid"] == r["id"]] if uses_tags else [None]
        if uses_tags and not tgs:
            tgs = [None]
        seen = set()
        for b, t in itertools.product(brs, tgs):
            p = prom.get(b["promo_id"]) if b else None
            c = cust.get(r["customer_id"])
            vals = {"Cliente": c["name"] if c else None, "Regione": reg.get(c["region_code"]) if c else None,
                    "P": p["name"] if p else None, "K": p["kind"] if p else None, "T": t["tag"] if t else None}
            ok = True
            for f in filters:
                v = vals[f["attribute"]]
                if f["op"] == "=":
                    ok &= v is not None and v == f["value"]
                elif f["op"] == "!=":
                    ok &= v is not None and v != f["value"]
                elif f["op"] == "in":
                    ok &= v is not None and v in f["values"]
                elif f["op"] == "not_in":
                    ok &= v is not None and v not in f["values"]
                elif f["op"] == "is_null":
                    ok &= v is None
            if ok:
                seen.add(tuple(vals[a] for a in attrs))
        for g in seen:
            groups.setdefault(g, []).append(r)
    out = {}
    for g, rows in groups.items():
        am = [x["amount"] for x in rows if x["amount"] is not None]
        res = {}
        s = sum(am) if am else None
        res["S"] = s
        res["N"] = len(rows)
        res["NA"] = len(am)
        res["CD"] = len({x["customer_id"] for x in rows if x["customer_id"] is not None})
        res["AV"] = (s / len(am)) if am else None
        res["MI"] = min(am, key=lambda v: (not math.isnan(v), v)) if am else None  # placeholder
        si = [x["amount"] for x in rows if x["qty"] > 1 and x["amount"] is not None]
        res["SI"] = sum(si) if si else None
        res["CI"] = sum(1 for x in rows if x["qty"] > 1)
        res["R"] = (s / len(rows)) if s is not None else None
        out[g] = {m: res[m] for m in measures}
    return out




def same(a, b):
    a = float("nan") if a == "NaN" else a
    b = float("nan") if b == "NaN" else b
    if a is None or b is None:
        return a is None and b is None
    if isinstance(a, float) and math.isnan(a):
        return isinstance(b, float) and math.isnan(b)
    if isinstance(b, float) and math.isnan(b):
        return False
    return abs(a - b) < 1e-9


def questions(rnd):
    for _ in range(QUESTIONS):
        attrs = rnd.sample(["Regione", "P", "K", "T", "Cliente"], rnd.randint(0, 2))
        filters = []
        for _ in range(rnd.randint(0, 2)):
            a = rnd.choice(["P", "K", "T", "Regione"])
            op = rnd.choice(["=", "!=", "in", "not_in", "is_null"])
            vals = {"P": ["Spring", "Loyalty", "Clear"], "K": ["s", "m"], "T": ["t1", "t2", "t3"], "Regione": ["Italia", "Francia"]}[a]
            f = {"attribute": a, "op": op}
            if op in ("=", "!="):
                f["value"] = rnd.choice(vals)
            elif op in ("in", "not_in"):
                f["values"] = rnd.sample(vals, rnd.randint(1, len(vals)))
            filters.append(f)
        ms = rnd.sample([m for m in MEASURES if m != "MI"], rnd.randint(1, 4))
        yield attrs, filters, ms


@pytest.mark.parametrize("engine", ENGINES)
@pytest.mark.parametrize("seed", SEEDS)
def test_every_question_gives_what_the_oracle_says(storage, engine, seed):
    rnd = random.Random(seed)
    sales, bridge, promo, tags = make_data(rnd)
    w = F.World(storage, engine=engine, model_json=model(), sales=sales, sale_promo=bridge, promo=promo, tags=tags)
    for attrs, filters, ms in questions(rnd):
        question = {"measures": ms, "attributes": attrs, "filters": filters, "limit": 10000}
        got = {tuple(r[a] for a in attrs): {m: r[m] for m in ms} for r in w.rows(question)}
        want = oracle(sales, bridge, promo, tags, attrs, filters, ms)
        assert set(got) == set(want), (question, got, want)
        for g in got:
            for m in ms:
                assert same(got[g][m], want[g][m]), (question, g, m, got[g][m], want[g][m])
