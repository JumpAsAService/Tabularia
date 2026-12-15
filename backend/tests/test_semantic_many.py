"""A table in several roles, and many-to-many joins through a bridge (docs/specs/semantic-models.md, «Roles and
many-to-many: what was decided»). The tables are a few rows each and every expected number is worked out by hand;
each case runs on DuckDB and chDB, and on the ClickHouse server when CLICKHOUSE_TEST_HOST names one.

    sales      the facts of the fixtures: 1..8, amounts 100 50 200 80 40 NULL 10 20, customers c1 c1 c2 c3 c9 c2 NULL c3
    sale_promo the bridge (sale, promotion):  1 A, 1 B, 2 A, 3 B, 4 A, 4 B, 4 C       (sales 5..8 have no promotion)
    promo      A Spring (seasonal), B Loyalty (member), C Clearance (seasonal)
"""
from __future__ import annotations

import datetime as dt
import importlib.util
import os

import polars as pl
import pytest

from app.semantic import check as semcheck
from app.semantic import model as semmodel
from app.semantic.model import ModelError, Schema
from tests import semantic_fixtures as F

ENGINES = [
    "duckdb",
    pytest.param("chdb", marks=pytest.mark.skipif(importlib.util.find_spec("chdb") is None, reason="chdb assente")),
    pytest.param("clickhouse", marks=pytest.mark.skipif(not os.getenv("CLICKHOUSE_TEST_HOST"), reason="serve CLICKHOUSE_TEST_HOST")),
]
BRIDGE = pl.DataFrame({"sale_id": [1, 1, 2, 3, 4, 4, 4], "promo_id": ["A", "B", "A", "B", "A", "B", "C"], "weight": [1.0] * 7})
PROMO = pl.DataFrame({"id": ["A", "B", "C"], "name": ["Spring", "Loyalty", "Clearance"], "kind": ["seasonal", "member", "seasonal"]})
D = dt.date


def many_model(**changes) -> dict:
    m = F.model()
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


def world(storage, engine="duckdb", model_json=None, **frames) -> F.World:
    return F.World(storage, engine=engine, model_json=model_json or many_model(), sale_promo=BRIDGE, promo=PROMO, **frames)


def by(rows: list[dict], key: str) -> dict:
    return {r[key]: r for r in rows}


# ── many-to-many: grouping ───────────────────────────────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_grouping_counts_each_fact_row_once_in_each_group_it_belongs_to(storage, engine):
    w = world(storage, engine)
    rows = by(w.rows({"measures": ["Ricavi", "Righe"], "attributes": ["Promozione"]}), "Promozione")
    assert rows["Spring"] == {"Promozione": "Spring", "Ricavi": 230.0, "Righe": 3}  # sales 1, 2, 4
    assert rows["Loyalty"] == {"Promozione": "Loyalty", "Ricavi": 380.0, "Righe": 3}  # sales 1, 3, 4
    assert rows["Clearance"] == {"Promozione": "Clearance", "Ricavi": 80.0, "Righe": 1}  # sale 4
    assert rows[None] == {"Promozione": None, "Ricavi": 70.0, "Righe": 4}  # sales 5..8 have none: LEFT JOIN keeps them
    # the groups do not add up to the total: sales 1 and 4 are in several
    assert sum(r["Ricavi"] for r in rows.values()) == 760.0 != 500.0
    assert sum(r["Righe"] for r in rows.values()) == 11


@pytest.mark.parametrize("engine", ENGINES)
def test_two_bridge_rows_in_one_group_count_the_fact_row_once(storage, engine):
    """Sale 4 has two seasonal promotions: it is ONE row of the seasonal group."""
    w = world(storage, engine)
    rows = by(w.rows({"measures": ["Ricavi", "Righe", "Clienti"], "attributes": ["Tipo promo"]}), "Tipo promo")
    assert rows["seasonal"] == {"Tipo promo": "seasonal", "Ricavi": 230.0, "Righe": 3, "Clienti": 2}  # sales 1, 2, 4: c1, c1, c3
    assert rows["member"] == {"Tipo promo": "member", "Ricavi": 380.0, "Righe": 3, "Clienti": 3}  # sales 1, 3, 4: c1, c2, c3


@pytest.mark.parametrize("engine", ENGINES)
def test_a_question_with_no_attribute_beyond_the_bridge_does_not_join_it_and_the_total_is_exact(storage, engine):
    w = world(storage, engine)
    q = {"measures": ["Ricavi", "Righe", "Clienti"], "attributes": ["Regione"]}
    plan = w.compile(q)["plan"]
    assert "sale_promo" not in plan["tables"] and "promo" not in plan["tables"]
    assert "unique" not in [o["type"] for o in plan["operations"]]
    assert w.rows({"measures": ["Ricavi", "Righe"]}) == [{"Ricavi": 500.0, "Righe": 8}]
    assert sum(r["Righe"] for r in w.rows(q)) == 8  # every fact row once, whatever the bridge has


@pytest.mark.parametrize("engine", ENGINES)
def test_a_total_with_a_filter_beyond_the_bridge_counts_a_row_with_two_matches_once(storage, engine):
    w = world(storage, engine)
    # at least one bridge row matches: sales 1, 2, 3, 4 (1 and 4 match twice), each once
    only = w.rows({"measures": ["Ricavi", "Righe"], "filters": [{"attribute": "Promozione", "op": "in", "values": ["Spring", "Loyalty"]}]})
    assert only == [{"Ricavi": 430.0, "Righe": 4}]
    seasonal = w.rows({"measures": ["Ricavi", "Righe"], "filters": [{"attribute": "Tipo promo", "op": "=", "value": "seasonal"}]})
    assert seasonal == [{"Ricavi": 230.0, "Righe": 3}]  # sale 4 matches with A and with C
    # a filter that is NOT one value: «not Spring» keeps the sales that have a promotion other than Spring (1, 3, 4)
    other = w.rows({"measures": ["Righe"], "filters": [{"attribute": "Promozione", "op": "!=", "value": "Spring"}]})
    assert other == [{"Righe": 3}]


@pytest.mark.parametrize("engine", ENGINES)
def test_a_filter_beyond_the_bridge_and_a_group_on_the_facts_side(storage, engine):
    w = world(storage, engine)
    rows = by(w.rows({"measures": ["Ricavi", "Righe"], "attributes": ["Cliente"],
                      "filters": [{"attribute": "Promozione", "op": "=", "value": "Spring"}]}), "Cliente")
    assert rows["Alice"] == {"Cliente": "Alice", "Ricavi": 150.0, "Righe": 2}  # drill: Alice's sales 1 and 2
    assert rows["O'Brien \\ \"Q\" ü"]["Ricavi"] == 80.0 and set(rows) == {"Alice", "O'Brien \\ \"Q\" ü"}


# ── measures of every kind ───────────────────────────────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_sumif_and_countif_give_the_deduplicated_answer(storage, engine):
    w = world(storage, engine)
    rows = by(w.rows({"measures": ["Con piu pezzi", "Righe con piu pezzi"], "attributes": ["Promozione"]}), "Promozione")
    # the sales with more than one piece: 1 (100), 3 (200), 4 (80), 8 (20)
    assert (rows["Spring"]["Con piu pezzi"], rows["Spring"]["Righe con piu pezzi"]) == (180.0, 2)
    assert (rows["Loyalty"]["Con piu pezzi"], rows["Loyalty"]["Righe con piu pezzi"]) == (380.0, 3)
    assert (rows["Clearance"]["Con piu pezzi"], rows["Clearance"]["Righe con piu pezzi"]) == (80.0, 1)
    assert (rows[None]["Con piu pezzi"], rows[None]["Righe con piu pezzi"]) == (20.0, 1)
    seasonal = by(w.rows({"measures": ["Con piu pezzi", "Righe con piu pezzi"], "attributes": ["Tipo promo"]}), "Tipo promo")["seasonal"]
    assert (seasonal["Con piu pezzi"], seasonal["Righe con piu pezzi"]) == (180.0, 2)


@pytest.mark.parametrize("engine", ENGINES)
def test_countdistinct_does_not_count_a_value_twice_through_the_bridge(storage, engine):
    w = world(storage, engine)
    rows = by(w.rows({"measures": ["Clienti"], "attributes": ["Promozione"]}), "Promozione")
    assert (rows["Spring"]["Clienti"], rows["Loyalty"]["Clienti"], rows["Clearance"]["Clienti"]) == (2, 3, 1)
    assert rows[None]["Clienti"] == 3  # sales 5..8: c9, c2, NULL, c3 (a NULL is not counted)
    # a total with a filter: the distinct customers of sales 1..4 (c1, c2, c3), not of their seven bridge rows
    assert w.rows({"measures": ["Clienti", "Righe"], "filters": [{"attribute": "Tipo promo", "op": "in", "values": ["seasonal", "member"]}]}) \
        == [{"Clienti": 3, "Righe": 4}]


@pytest.mark.parametrize("engine", ENGINES)
def test_a_semi_additive_measure_collapses_the_rows_that_are_left(storage, engine):
    w = world(storage, engine)
    rows = by(w.rows({"measures": ["Importo medio per giorno"], "attributes": ["Tipo promo"]}), "Tipo promo")
    # seasonal: sales 1, 2, 4 on three days (100, 50, 80): the mean of the days' sums; sale 4 is ONE row in the group
    assert rows["seasonal"]["Importo medio per giorno"] == pytest.approx((100 + 50 + 80) / 3)
    assert rows["member"]["Importo medio per giorno"] == pytest.approx((100 + 200 + 80) / 3)  # sales 1, 3, 4


# ── columns (a pivot) and a drill ────────────────────────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_columns_with_an_attribute_beyond_the_bridge(storage, engine):
    w = world(storage, engine)
    answer = w.query({"measures": ["Ricavi"], "attributes": ["Cliente"], "columns": ["Tipo promo"],
                      "filters": [{"attribute": "Tipo promo", "op": "in", "values": ["seasonal", "member"]}]})
    rows = by(answer["rows"], "Cliente")
    # Alice: sales 1 (A, B) and 2 (A): seasonal 100 + 50, member 100. Bob: sale 3 (B): member 200. O'Brien: sale 4 (A, B, C)
    assert (rows["Alice"]["seasonal"], rows["Alice"]["member"]) == (150.0, 100.0)
    assert rows["Bob"]["seasonal"] is None and rows["Bob"]["member"] == 200.0
    obrien = rows["O'Brien \\ \"Q\" ü"]
    assert (obrien["seasonal"], obrien["member"]) == (80.0, 80.0)  # once in each column, once within seasonal though it has two


# ── what a measure may read, and the rules ───────────────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_a_measure_that_reads_beyond_the_bridge_is_refused_naming_it(storage, engine):
    m = many_model()
    m["measures"].append({"name": "Peso", "expression": "SUM([sale_promo.weight])"})
    m["measures"].append({"name": "Peso del nome", "expression": "COUNT([promo.name])"})
    w = world(storage, engine, model_json=m)
    with pytest.raises(ModelError, match=r"measure «Peso» reads \[sale_promo.weight\].*many-to-many"):
        w.rows({"measures": ["Peso"]})
    with pytest.raises(ModelError, match=r"«Peso del nome» reads \[promo.name\]"):
        w.rows({"measures": ["Peso del nome"], "attributes": ["Promozione"]})
    with pytest.raises(ModelError, match="Peso"):
        w.compile(form="flatten")  # the written table would hold it


def test_the_check_refuses_a_measure_beyond_the_bridge_with_its_name_and_path():
    m = many_model()
    m["measures"].append({"name": "Peso", "expression": "SUM([sale_promo.weight]) * 2"})
    found = semcheck.check_model(semmodel.parse(m), SCHEMAS)
    assert [(p.path, p.item) for p in found] == [("measures[%d].expression" % (len(m["measures"]) - 1), "measure «Peso»")]
    assert "[sale_promo.weight]" in found[0].message and "many-to-many" in found[0].message


SCHEMAS = {
    "sales": Schema({"id": "Int64", "customer_id": "String", "order_date": "Date", "amount": "Float64", "cost": "Float64", "qty": "Int64"}),
    "customer": Schema({"id": "String", "name": "String", "region_code": "String", "age": "Int64"}),
    "region": Schema({"code": "String", "name": "String"}),
    "sale_promo": Schema({"sale_id": "Int64", "promo_id": "String", "weight": "Float64"}),
    "promo": Schema({"id": "String", "name": "String", "kind": "String"}),
}


def test_the_model_of_the_tests_has_no_problem():
    assert semcheck.check_model(semmodel.parse(many_model()), SCHEMAS) == []


@pytest.mark.parametrize("engine", ENGINES)
def test_a_row_rule_on_an_attribute_beyond_the_bridge_shows_a_row_when_one_of_its_promotions_is_allowed(storage, engine):
    m = many_model()
    m["row_rules"] = [{"attribute": "Promozione", "permissions": {"datasource_id": 90, "who": "utente", "value": "promo"}}]
    w = world(storage, engine, model_json=m)
    perms = pl.DataFrame({"utente": ["ann", "ann", "boss"], "promo": ["Spring", "Clearance", "*"]})
    permissions = [{"source": {"bucket": s.bucket, "key": s.key}} for s in F.upload_all(storage, perm0=perms).values()]
    ann = w.query({"measures": ["Righe", "Ricavi"]}, asker={"login": "ann"}, permissions=permissions)
    assert ann["rows"] == [{"Righe": 3, "Ricavi": 230.0}]  # sales 1, 2, 4: each once, sale 4 matches twice
    by_promo = by(w.query({"measures": ["Righe"], "attributes": ["Promozione"]}, asker={"login": "ann"}, permissions=permissions)["rows"], "Promozione")
    assert set(by_promo) == {"Spring", "Clearance"}
    boss = w.query({"measures": ["Righe"]}, asker={"login": "boss"}, permissions=permissions)
    assert boss["rows"] == [{"Righe": 8}]  # a star: no filter, the bridge is not even joined


# ── materialized models and aggregates ───────────────────────────────────────
def wide_of(w: F.World, name: str = "wide_many") -> dict:
    plan = w.compile(form="flatten")["plan"]
    src = w.sources["sales"].__class__
    dest = src(bucket=plan["bucket"], key=f"datasets/semantic_{name}.parquet")
    w.engine.run(src(bucket=plan["bucket"], key=plan["input_key"]), plan["operations"], dest, use_cache=False)
    cols = w.engine.preview(dest, [], limit=1, use_cache=False).columns
    return {"bucket": dest.bucket, "key": dest.key, "columns": [{"name": c.name, "dtype": c.dtype} for c in cols]}


@pytest.mark.parametrize("engine", ENGINES[:2])
def test_the_wide_table_holds_no_attribute_beyond_the_bridge_and_a_question_that_uses_one_reads_the_tables(storage, engine):
    w = world(storage, engine)
    plan = w.compile(form="flatten")["plan"]
    names = [c["name"] for c in plan["columns"]]
    assert "Promozione" not in names and "Tipo promo" not in names and "Regione" in names
    assert "sale_promo" not in plan["tables"] and "promo" not in plan["tables"]
    flat = wide_of(w)
    # a question that does not use them reads the wide table and agrees with the tables
    q = {"measures": ["Ricavi", "Righe"], "attributes": ["Regione"]}
    assert w.rows(q) == w.rows(q, flat=flat)
    # one that uses one is refused over the wide table, with the reason, and answered over the tables (the gateway chooses)
    q2 = {"measures": ["Ricavi"], "attributes": ["Promozione"]}
    with pytest.raises(ModelError, match="beyond a many-to-many join"):
        w.rows(q2, flat=flat)
    with pytest.raises(ModelError, match="beyond a many-to-many join"):
        w.rows({"measures": ["Ricavi"], "filters": [{"attribute": "Tipo promo", "op": "=", "value": "member"}]}, flat=flat)
    assert by(w.rows(q2), "Promozione")["Spring"]["Ricavi"] == 230.0


def test_an_aggregate_whose_grain_names_an_attribute_beyond_the_bridge_is_refused():
    m = many_model(aggregates=[{"name": "A", "grain": ["Promozione"]}, {"name": "B", "grain": ["Regione", "Tipo promo"]},
                               {"name": "C", "grain": ["Regione"]}])
    found = semcheck.check_model(semmodel.parse(m), SCHEMAS)
    assert [p.path for p in found] == ["aggregates[0].grain[0]", "aggregates[1].grain[1]"]
    assert all("many-to-many" in p.message for p in found)


def test_a_question_beyond_the_bridge_is_never_answered_from_an_aggregate():
    """The check refuses such a grain, but a grain that did name one would cover the question by its names alone: the
    aggregate holds one row of the facts in one group, and across a bridge a fact row is in several."""
    from app.semantic import aggregates as semagg
    from app.semantic.compile import read_question

    q = read_question({"measures": ["Ricavi"], "attributes": ["Promozione"]})
    grain = {"aggregates": [{"name": "Per promozione", "grain": ["Promozione"]}]}
    bridged = semmodel.parse(many_model(**grain))
    plain_tables = many_model(**grain)
    plain_tables["tables"][2]["join"]["many"] = False  # the same names, the same grain, the bridge is an ordinary join
    plain = semmodel.parse(plain_tables)
    assert semagg.covers(plain, plain.aggregates[0], q, None) is True
    assert semagg.covers(bridged, bridged.aggregates[0], q, None) is False


def test_the_layout_ignores_the_attributes_beyond_the_bridge(storage):
    from app.semantic.layout import layout

    w = world(storage)
    plan = w.compile(form="flatten")["plan"]
    names = [c["name"] for c in plan["columns"]]
    assert "Regione" in names and "Promozione" not in names  # the table the run writes has none of them
    lay = layout(semmodel.parse(many_model()), plan["columns"])
    assert "Promozione" not in lay["order_by"] + lay["minmax"] + lay["bloom"]
    # a layout asked for them anyway (a model whose row rule is beyond the bridge) leaves them out: they are no column
    m = many_model(row_rules=[{"attribute": "Promozione", "permissions": {"datasource_id": 90, "who": "u", "value": "p"}}])
    assert "Promozione" not in layout(semmodel.parse(m), plan["columns"])["order_by"]


@pytest.mark.parametrize("engine", ENGINES[:2])
def test_a_repeated_key_of_an_ordinary_dimension_gives_the_same_figure_with_and_without_a_filter_on_the_bridge(storage, engine):
    """The bridge's side is reduced to distinct rows; the copies a repeated key of an ordinary dimension makes are NOT taken
    away (the key check warns of them), whether or not the question reaches the bridge."""
    customers = pl.concat([F.CUSTOMER, F.CUSTOMER.filter(pl.col("id") == "c1")])  # c1 twice, the same row
    w = world(storage, engine, customer=customers)
    plain = by(w.rows({"measures": ["Ricavi"], "attributes": ["Cliente"]}), "Cliente")["Alice"]["Ricavi"]
    through = by(w.rows({"measures": ["Ricavi"], "attributes": ["Cliente"],
                         "filters": [{"attribute": "Tipo promo", "op": "in", "values": ["seasonal", "member"]}]}), "Cliente")["Alice"]["Ricavi"]
    assert plain == through == 300.0  # sales 1 and 2 (150), counted for each of the two rows of c1


def test_an_attribute_beyond_the_bridge_that_reads_the_facts_is_refused_naming_the_column():
    m = many_model()
    m["attributes"].append({"name": "Mix", "table": "promo", "expression": '[promo.name] & [sales.id]'})
    m["attributes"].append({"name": "Fine", "table": "promo", "expression": '[promo.name] & [sale_promo.promo_id]'})
    found = semcheck.check_model(semmodel.parse(m), SCHEMAS)
    assert len(found) == 1 and found[0].item == "attribute «Mix»" and "[sales.id]" in found[0].message


def test_the_bigquery_chain_has_no_window_function_over_the_facts():
    """BigQuery is not run here: the chain it would be given is read. A numbering of every fact row (`ROW_NUMBER() OVER ()`) runs on
    one worker there; the bridge's side is reduced with the distinct of the operation `unique`, and only inside the join's right side."""
    import json

    from tests.fakes import FakeStorage

    w = world(FakeStorage())
    plan = w.compile({"measures": ["Ricavi", "Clienti"], "attributes": ["Promozione", "Regione"],
                      "filters": [{"attribute": "Tipo promo", "op": "is_null"}]}, engine="bigquery")["plan"]
    text = json.dumps(plan["operations"]).lower()
    assert "over (" not in text and "over(" not in text and "row_number" not in text
    assert "unique" not in [o["type"] for o in plan["operations"]]  # not on the facts' side
    joins = [o for o in plan["operations"] if o["type"] == "join"]
    assert any(o["params"]["right"]["operations"][-1]["type"] == "unique" for o in joins)


# ── limits, the keys ─────────────────────────────────────────────────────────
def test_at_most_four_many_joins_and_no_bridge_beyond_a_bridge():
    m = many_model()
    for i in range(4):  # the bridge of the model is the first: five in all
        m["tables"].append({"alias": f"b{i}", "datasource_id": 6 + i, "join": {"from": "sales", "on": [["id", "x"]], "many": True}})
    schemas = {**SCHEMAS, **{f"b{i}": Schema({"x": "Int64"}) for i in range(4)}}
    found = semcheck.check_model(semmodel.parse(m), schemas)
    assert [p.path for p in found] == ["tables[7].join.many"]
    assert "at most 4" in found[0].message

    nested = many_model()
    nested["tables"].append({"alias": "deeper", "datasource_id": 9, "join": {"from": "promo", "on": [["id", "x"]], "many": True}})
    found = semcheck.check_model(semmodel.parse(nested), {**SCHEMAS, "deeper": Schema({"x": "String"})})
    assert [p.path for p in found] == ["tables[4].join.many"]
    assert "one bridge on a path" in found[0].message


def test_many_must_be_true_or_false():
    m = many_model()
    m["tables"][2]["join"]["many"] = "yes"
    with pytest.raises(ModelError, match="«many» is true or false"):
        semmodel.parse(m)


def test_a_semi_additive_list_cannot_name_an_attribute_beyond_the_bridge():
    m = many_model()
    m["measures"].append({"name": "Ultimo", "expression": "SUM([sales.amount])", "semi_additive": [{"attribute": "Promozione", "take": "last"}]})
    found = semcheck.check_model(semmodel.parse(m), SCHEMAS)
    assert len(found) == 1 and found[0].path.endswith("semi_additive[0].attribute") and "many-to-many" in found[0].message


@pytest.mark.parametrize("engine", ENGINES[:2])
def test_the_key_check_gives_no_warning_for_the_key_of_a_bridge(storage, engine):
    w = world(storage, engine)
    keys = w.check(keys=True)
    assert keys["problems"] == []
    assert [k["table"] for k in keys["keys"]] == ["customer", "region", "promo"]  # sale_promo's key repeats by design: not listed
    assert keys["warnings"] == []
    # and the same bridge NOT marked many is the inflation the warning is for
    m = many_model()
    m["tables"][2]["join"]["many"] = False
    plain = world(storage, engine, model_json=m).check(keys=True)
    assert [k["table"] for k in plain["keys"]] == ["customer", "region", "sale_promo", "promo"]
    assert [x["table"] for x in plain["warnings"]] == ["sale_promo"]
    # a dimension beyond a bridge says what a repeated key does there
    from app.semantic.service import key_warnings

    said = key_warnings([{"table": "promo", "on": [["promo_id", "id"]], "repeated_keys": 1, "max_repeat": 2, "rows": 2, "beyond_many": True}])
    assert "distinct group" in said[0]["message"] and "inflated" not in said[0]["message"]


# ── a table in several roles ─────────────────────────────────────────────────
ROLE_SALES = F.SALES.with_columns(pl.Series("ship_date", [D(2024, 1, 20), D(2024, 2, 12), D(2024, 3, 5), D(2024, 4, 2),
                                                          D(2025, 1, 3), D(2025, 1, 9), D(2025, 2, 20), D(2025, 3, 10)]))
_DAYS = sorted({*ROLE_SALES["order_date"].to_list(), *ROLE_SALES["ship_date"].to_list()})
CALENDAR = pl.DataFrame({"day": _DAYS, "month": [f"{d.year}-{d.month:02d}" for d in _DAYS]})


def roles_model(**changes) -> dict:
    m = F.model()
    m["tables"] = [*m["tables"],
                   {"alias": "calendar", "datasource_id": 7, "join": {"from": "sales", "on": [["order_date", "day"]]}},
                   {"alias": "calendar_2", "datasource_id": 7, "join": {"from": "sales", "on": [["ship_date", "day"]]}}]
    m["attributes"] = [*m["attributes"],
                       {"name": "Mese ordine", "table": "calendar", "column": "month"},
                       {"name": "Mese spedizione", "table": "calendar_2", "column": "month"}]
    m.update(changes)
    return m


def roles(storage, engine="duckdb", model_json=None) -> F.World:
    return F.World(storage, engine=engine, model_json=model_json or roles_model(), sales=ROLE_SALES, calendar=CALENDAR, calendar_2=CALENDAR)


@pytest.mark.parametrize("engine", ENGINES)
def test_a_table_reached_by_two_columns_is_joined_twice(storage, engine):
    w = roles(storage, engine)
    plan = w.compile({"measures": ["Ricavi"], "attributes": ["Mese ordine", "Mese spedizione"]})["plan"]
    assert plan["tables"] == ["sales", "calendar", "calendar_2"]
    assert [o["type"] for o in plan["operations"]].count("join") == 2
    ordered = {r["Mese ordine"]: r["Ricavi"] for r in w.rows({"measures": ["Ricavi"], "attributes": ["Mese ordine"]})}
    assert ordered == {"2024-01": 100.0, "2024-02": 250.0, "2024-03": 80.0, "2025-01": 40.0, "2025-02": 10.0, "2025-03": 20.0}
    shipped = {r["Mese spedizione"]: r["Ricavi"] for r in w.rows({"measures": ["Ricavi"], "attributes": ["Mese spedizione"]})}
    assert shipped == {"2024-01": 100.0, "2024-02": 50.0, "2024-03": 200.0, "2024-04": 80.0, "2025-01": 40.0, "2025-02": 10.0, "2025-03": 20.0}
    # both roles in one answer: sale 3 was ordered in February and shipped in March
    both = {(r["Mese ordine"], r["Mese spedizione"]): r["Righe"] for r in w.rows({"measures": ["Righe"], "attributes": ["Mese ordine", "Mese spedizione"]})}
    assert both[("2024-02", "2024-03")] == 1 and both[("2024-02", "2024-02")] == 1 and sum(both.values()) == 8


@pytest.mark.parametrize("engine", ENGINES)
def test_a_filter_on_each_role_is_a_filter_on_that_role(storage, engine):
    w = roles(storage, engine)
    assert w.rows({"measures": ["Ricavi"], "filters": [{"attribute": "Mese ordine", "op": "=", "value": "2024-02"}]}) == [{"Ricavi": 250.0}]
    assert w.rows({"measures": ["Ricavi"], "filters": [{"attribute": "Mese spedizione", "op": "=", "value": "2024-02"}]}) == [{"Ricavi": 50.0}]
    # ordered in February AND shipped in March: sale 3 only
    both = w.rows({"measures": ["Ricavi", "Righe"], "filters": [{"attribute": "Mese ordine", "op": "=", "value": "2024-02"},
                                                               {"attribute": "Mese spedizione", "op": "=", "value": "2024-03"}]})
    assert both == [{"Ricavi": 200.0, "Righe": 1}]


@pytest.mark.parametrize("engine", ENGINES)
def test_a_row_rule_on_one_role_only_cuts_by_that_role(storage, engine):
    m = roles_model(row_rules=[{"attribute": "Mese spedizione", "permissions": {"datasource_id": 90, "who": "utente", "value": "mese"}}])
    w = roles(storage, engine, m)
    perms = pl.DataFrame({"utente": ["ann", "ann", "boss"], "mese": ["2024-01", "2024-02", "*"]})
    permissions = [{"source": {"bucket": s.bucket, "key": s.key}} for s in F.upload_all(storage, perm0=perms).values()]
    # ann sees what SHIPPED in January and February 2024 (sales 1, 2); the question asks the order's month only
    ann = w.query({"measures": ["Ricavi"], "attributes": ["Mese ordine"]}, asker={"login": "ann"}, permissions=permissions, explain=True)
    assert {r["Mese ordine"]: r["Ricavi"] for r in ann["rows"]} == {"2024-01": 100.0, "2024-02": 50.0}
    assert ann["tables"] == ["sales", "calendar", "calendar_2"]
    boss = w.query({"measures": ["Ricavi"], "attributes": ["Mese ordine"]}, asker={"login": "boss"}, permissions=permissions)
    assert sum(r["Ricavi"] for r in boss["rows"]) == 500.0 and boss["tables"] == ["sales", "calendar"]


def test_the_check_accepts_a_table_under_two_aliases():
    schemas = {**SCHEMAS, "calendar": Schema({"day": "Date", "month": "String"}), "calendar_2": Schema({"day": "Date", "month": "String"})}
    schemas["sales"] = Schema({**SCHEMAS["sales"].columns, "ship_date": "Date"})
    assert semcheck.check_model(semmodel.parse(roles_model()), schemas) == []
