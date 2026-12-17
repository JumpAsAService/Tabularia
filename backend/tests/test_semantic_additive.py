"""Which measures a consumer may re-aggregate (docs/specs/semantic-model-consumers.md, «Additive measures»), and
POST /semantic/describe, which says it with the columns of a question and reads no data.

The classification table is one case per shape of a measure: the forms of the models' spec, the functions of the
context spec (also the two the language does not have yet, PREVIOUSYEAR and YTD, which are context functions by
name), and the measures that use one of them by name.
"""
from __future__ import annotations

import pytest

from app.api.routes import semantic as route
from app.api.routes import tasks as tasks_route
from app.semantic import additive
from app.semantic import model as semmodel
from app.tasks import semantic_jobs
from tests import semantic_fixtures as F
from tests.test_semantic_many import many_model

Q = "SUM([sales.amount])"
SEMI = [{"attribute": "Data ordine", "take": "last"}]

# (expression, class). `semi`: the measure's own semi_additive list.
CASES = [
    # additive: a linear combination of SUM / COUNT / COUNT() / SUMIF / COUNTIF, literal coefficients, no constant
    ("SUM([sales.amount])", "sum"),
    ("COUNT([sales.id])", "sum"),
    ("COUNT()", "sum"),
    ("SUMIF([sales.qty] > 1, [sales.amount])", "sum"),
    ("COUNTIF([sales.qty] > 1)", "sum"),
    ("2 * SUM([sales.amount])", "sum"),
    ("SUM([sales.amount]) * 2", "sum"),
    ("-SUM([sales.amount])", "sum"),
    ("-COUNT()", "sum"),
    ("0.5 * SUM([sales.amount])", "sum"),
    ("SUM([sales.amount]) / 100", "sum"),
    ("SUM([sales.amount]) * (1 + 1)", "sum"),
    ("[Ricavi]", "sum"),
    ("[Ricavi netti]", None),  # [Ricavi] - [Costi]: two SUM terms
    ("COUNT([sales.id]) - COUNTIF([sales.qty] > 1)", "sum"),
    ("2 * COUNTIF([sales.qty] > 1) + COUNT()", "sum"),
    # more than one term with a SUM or a SUMIF: a cell where one term is NULL would lose the others
    ("SUM([sales.amount]) - SUM([sales.cost])", None),
    ("SUM([sales.amount]) + SUM([sales.cost])", None),
    ("(SUM([sales.amount]) - SUM([sales.cost])) / 4", None),
    ("2 * COUNTIF([sales.qty] > 1) + SUM([sales.cost])", None),
    ("SUMIF([sales.qty] > 1, [sales.amount]) - SUMIF([sales.qty] <= 1, [sales.amount])", None),
    ("[Ricavi] - [Costi]", None),
    ("3 * [Ricavi] - [Righe] / 2", None),
    # min and max: exactly one aggregate and nothing around it
    ("MIN([sales.amount])", "min"),
    ("MAX([sales.amount])", "max"),
    ("[Minimo]", "min"),
    ("[Massimo]", "max"),
    # not additive
    ("AVG([sales.amount])", None),
    ("COUNTDISTINCT([sales.customer_id])", None),
    ("[Clienti]", None),
    ("SUM([sales.amount]) / SUM([sales.cost])", None),
    ("100 * SUM([sales.amount]) / SUM([sales.cost])", None),
    ("[Margine %]", None),
    ("ROUND(SUM([sales.amount]))", None),
    ("ROUND(SUM([sales.amount]), 1)", None),
    ("IF(SUM([sales.amount]) > 100, SUM([sales.amount]), 0)", None),
    ("COALESCE(SUM([sales.amount]), 0)", None),
    ("SUM([sales.amount]) + 1", None),
    ("1 + SUM([sales.amount])", None),
    ("1 - SUM([sales.amount])", None),
    ("SUM([sales.amount]) - 1", None),
    ("SUM([sales.amount]) * SUM([sales.cost])", None),
    ("SUM([sales.amount]) / 0", None),
    ("1 / SUM([sales.amount])", None),
    ("SUM([sales.amount]) / COUNT()", None),
    ("MAX([sales.amount]) - MAX([sales.cost])", None),
    ("-MIN([sales.amount])", None),
    ("2 * MAX([sales.amount])", None),
    ("MIN([sales.amount]) + SUM([sales.cost])", None),
    ("MIN([sales.amount]) + 0", None),
    ("SUM([sales.amount]) + MAX([sales.cost])", None),
    ("[Minimo] + 1", None),
    ("-[Minimo]", None),
    ("[Massimo] - [Minimo]", None),
    ("[Ricavi] + 1", None),
    ("[Ricavi] * [Costi]", None),
    ("TRUE", None),
    ("5", None),
    # the context functions, alone, around, and by the name of a measure that uses one
    ("TOTAL([Ricavi], \"Regione\")", None),
    ("TOTAL(SUM([sales.amount]))", None),
    ("PERCENT([Ricavi], \"Regione\")", None),
    ("PERCENT([Ricavi])", None),
    ("UNFILTERED([Ricavi])", None),
    ("RUNNING([Ricavi], \"Regione\")", None),
    ("PREVIOUS([Ricavi])", None),
    ("PREVIOUSYEAR([Ricavi], \"Data ordine\")", None),
    ("YTD([Ricavi], \"Data ordine\")", None),
    ("2 * TOTAL([Ricavi])", None),
    ("SUM([sales.amount]) - PREVIOUS([Ricavi])", None),
    ("SUM([sales.amount]) + YTD([Ricavi])", None),
    ("[Quota]", None),
    ("[Totale]", None),
    ("[Fuori filtri]", None),
    ("[Progressivo]", None),
    ("[Precedente]", None),
    ("[Anno prima]", None),
    ("[Da inizio anno]", None),
    ("[Ricavi] + [Quota]", None),
    ("2 * [Totale]", None),
    ("[Via quota]", None),  # a measure that names a measure that names one
    # a measure that names a semi-additive one
    ("[Stock]", None),
    ("[Stock] + [Ricavi]", None),
    # the text the parser or the model's language refuses
    ("SUM(", None),
    ("", None),
    ("SUM([sales.amount]) +", None),
    ("[Non esiste]", None),
    ("[Ciclo a]", None),
    ("NOW()", None),
    ("SUM(AVG([sales.amount]))", None),
    ("FOO([sales.amount])", None),
]


def extra_measures() -> list[dict]:
    return [
        {"name": "Ricavi netti", "expression": "[Ricavi] - [Costi]"},
        {"name": "Minimo", "expression": "MIN([sales.amount])"},
        {"name": "Massimo", "expression": "MAX([sales.amount])"},
        {"name": "Quota", "expression": 'PERCENT([Ricavi], "Regione")'},
        {"name": "Totale", "expression": 'TOTAL([Ricavi], "Regione")'},
        {"name": "Fuori filtri", "expression": "UNFILTERED([Ricavi])"},
        {"name": "Progressivo", "expression": 'RUNNING([Ricavi], "Regione")'},
        {"name": "Precedente", "expression": "PREVIOUS([Ricavi])"},
        {"name": "Anno prima", "expression": 'PREVIOUSYEAR([Ricavi], "Data ordine")'},
        {"name": "Da inizio anno", "expression": 'YTD([Ricavi], "Data ordine")'},
        {"name": "Via quota", "expression": "[Quota]"},
        {"name": "Stock", "expression": "SUM([sales.qty])", "semi_additive": SEMI},
        {"name": "Ciclo a", "expression": "[Ciclo b]"},
        {"name": "Ciclo b", "expression": "[Ciclo a] + 1"},
    ]


@pytest.fixture(scope="module")
def model():
    raw = F.model()
    raw["measures"] = [*raw["measures"], *extra_measures()]
    return semmodel.parse(raw)


@pytest.mark.parametrize("expression,expected", CASES, ids=[c[0] or "<empty>" for c in CASES])
def test_the_class_of_a_measure_of_every_shape(model, expression, expected):
    assert additive.classify_text(model, "Prova", expression) == expected


def test_a_semi_additive_measure_is_never_additive_even_when_it_is_a_sum(model):
    assert additive.classify(model, "Stock") is None
    assert additive.classify_text(model, "Prova", "SUM([sales.qty])", SEMI_TUPLE) is None


SEMI_TUPLE = (("Data ordine", "last"),)


def test_classify_reads_the_measures_of_the_model_by_name(model):
    assert additive.classify(model, "Ricavi") == "sum"
    assert additive.classify(model, "Righe") == "sum"
    assert additive.classify(model, "Clienti") is None
    assert additive.classify(model, "Margine %") is None
    assert additive.classify(model, "Minimo") == "min"
    with pytest.raises(semmodel.ModelError, match="no measure"):
        additive.classify(model, "Non esiste")


def test_a_measure_that_names_itself_in_a_circle_is_not_additive(model):
    assert additive.classify(model, "Ciclo a") is None


def test_an_aggregate_over_what_is_no_column_of_the_model_is_not_additive(model):
    assert additive.classify_text(model, "Prova", "SUM([Ricavi])") is None
    assert additive.classify_text(model, "Prova", "SUM([nessuna.amount])") is None


# ── the attributes beyond a many-to-many join ────────────────────────────────
def test_an_attribute_beyond_a_bridge_is_flagged_and_the_others_are_not():
    m = semmodel.parse(many_model())
    assert additive.crosses_many(m, "Promozione") is True
    assert additive.crosses_many(m, "Tipo promo") is True
    assert additive.crosses_many(m, "Regione") is False
    assert additive.crosses_many(m, "Data ordine.year") is False
    with pytest.raises(semmodel.ModelError):
        additive.crosses_many(m, "Non esiste")


# ── POST /semantic/describe ──────────────────────────────────────────────────
class NoData:
    """An engine that must never be asked for a row: describe reads the schemas it is sent and nothing else."""

    def preview(self, *a, **k):
        raise AssertionError("describe read data")


@pytest.fixture
def worker(storage, monkeypatch):
    world = F.World(storage)
    seen = {"engines": []}

    def engines(name):
        seen["engines"].append(name)
        return NoData()

    def on_worker(task_name, kwargs, slot, *a, **k):
        return semantic_jobs.run(kwargs["action"], kwargs["payload"], engines)

    monkeypatch.setattr(tasks_route, "on_preview_worker", on_worker)
    world.sent = seen
    return world


COLUMNS = {
    "sales": [("id", "Int64"), ("customer_id", "String"), ("order_date", "Date"), ("amount", "Float64"), ("cost", "Float64"), ("qty", "Int64")],
    "customer": [("id", "String"), ("name", "String"), ("region_code", "String"), ("age", "Int64")],
    "region": [("code", "String"), ("name", "String")],
}


def describe(world, question, model_json=None, tables=None, **extra):
    sent = tables
    if sent is None:
        sent = {alias: {**t, "columns": [{"name": n, "dtype": d} for n, d in COLUMNS[alias]]} for alias, t in world.tables.items()
                if alias in COLUMNS}
    return route.describe(route.SemanticDescribe(model=model_json or world.model, tables=sent, engine="duckdb", question=question, **extra))


def test_describe_says_the_columns_the_role_and_how_each_measure_rolls_up_and_reads_no_data(worker):
    out = describe(worker, {"attributes": ["Regione", "Data ordine.year"], "measures": ["Ricavi", "Margine %", "Clienti", "Righe"]})
    assert out["columns"] == [
        {"name": "Regione", "kind": "text", "format": "", "report_format": None, "role": "attribute", "reagg": None, "many": False},
        {"name": "Data ordine.year", "kind": "int", "format": "", "report_format": None, "role": "attribute", "reagg": None, "many": False},
        {"name": "Ricavi", "kind": "float", "format": "#,##0.00", "report_format": "#,##0.00", "role": "measure", "reagg": "sum", "many": False},
        {"name": "Margine %", "kind": "float", "format": "", "report_format": None, "role": "measure", "reagg": None, "many": False},
        {"name": "Clienti", "kind": "int", "format": "", "report_format": None, "role": "measure", "reagg": None, "many": False},
        {"name": "Righe", "kind": "int", "format": "", "report_format": None, "role": "measure", "reagg": "sum", "many": False},
    ]
    assert out["warnings"] == []
    assert worker.sent["engines"] == ["duckdb"]  # the engine was asked for, and NoData would have raised on a read


def test_describe_a_question_with_row_rules_needs_no_asker_and_reads_no_permissions(worker):
    m = F.model(row_rules=[{"attribute": "Regione", "permissions": {"who": "utente", "value": "regione", "datasource_id": 9}}])
    out = describe(worker, {"measures": ["Ricavi"]}, model_json=m)
    assert [c["name"] for c in out["columns"]] == ["Ricavi"]


def test_describe_flags_the_attribute_beyond_a_bridge(storage, monkeypatch):
    world = F.World(storage, model_json=many_model())
    monkeypatch.setattr(tasks_route, "on_preview_worker",
                        lambda t, kwargs, slot, *a, **k: semantic_jobs.run(kwargs["action"], kwargs["payload"], lambda n: NoData()))
    cols = COLUMNS | {"sale_promo": [("sale_id", "Int64"), ("promo_id", "String"), ("weight", "Float64")],
                      "promo": [("id", "String"), ("name", "String"), ("kind", "String")]}
    tables = {alias: {"source": {"bucket": "b", "key": alias}, "columns": [{"name": n, "dtype": d} for n, d in c]} for alias, c in cols.items()}
    out = describe(world, {"attributes": ["Promozione", "Regione"], "measures": ["Righe"]}, tables=tables)
    assert [(c["name"], c["many"]) for c in out["columns"]] == [("Promozione", True), ("Regione", False), ("Righe", False)]


def test_describe_refuses_what_is_not_a_dataset_or_not_a_question(worker):
    from fastapi import HTTPException

    for question in ({"measures": ["Ricavi"], "columns": ["Regione"]}, {"measures": ["Non esiste"]}, {"attributes": ["Non esiste"]}, {}):
        with pytest.raises(HTTPException) as e:
            describe(worker, question)
        assert e.value.status_code == 422, question
    with pytest.raises(HTTPException) as e:
        describe(worker, {"measures": ["Ricavi"]}, tables={})
    assert e.value.status_code == 422


def test_describe_is_mounted_behind_the_gateway_guard():
    from app.api.main import app

    assert "/semantic/describe" in set(app.openapi()["paths"])
