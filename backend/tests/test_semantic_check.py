"""The check of a semantic model's expressions against the schemas of its tables
(app/semantic/check.py, docs/specs/semantic-models.md, «The model» and «Compiling»)."""
from __future__ import annotations

import copy

import pytest

from app.semantic import check as semcheck
from app.semantic import model as semmodel
from app.semantic.model import Schema
from tests import semantic_fixtures as F

SCHEMAS = {
    "sales": Schema({"id": "Int64", "customer_id": "String", "order_date": "Date", "amount": "Float64", "cost": "Float64", "qty": "Int64"}),
    "customer": Schema({"id": "String", "name": "String", "region_code": "String", "age": "Int64"}),
    "region": Schema({"code": "String", "name": "String"}),
}


def problems(model: dict, schemas=None, permissions=None) -> list[semcheck.Problem]:
    return semcheck.check_model(semmodel.parse(model), schemas or SCHEMAS, permissions)


def one(model: dict, **kw) -> semcheck.Problem:
    found = problems(model, **kw)
    assert len(found) == 1, [p.to_json() for p in found]
    return found[0]


def with_measure(expression: str, name: str = "M", extra=()) -> dict:
    m = F.model()
    m["measures"] = [*m["measures"], *extra, {"name": name, "expression": expression}]
    return m


def test_the_model_of_the_tests_has_no_problem():
    assert problems(F.model()) == []


def test_a_problem_names_its_element_by_the_path_of_the_json():
    m = F.model()
    m["measures"][3]["expression"] = "SUM([sales.nope])"
    p = one(m)
    assert p.path == "measures[3].expression"
    assert p.item == "measure «Righe»"
    assert "no column «nope» in table «sales»" in p.message


def test_a_close_column_is_offered():
    p = one(with_measure("SUM([sales.Amount])"))
    assert "did you mean [sales.amount]" in p.message


def test_a_formula_error_says_where_in_the_text():
    p = one(with_measure("SUM([sales.amount]) + "))
    assert p.pos is not None and p.pos > 0
    assert p.to_json()["pos"] == p.pos


def test_a_table_that_is_not_in_the_model():
    assert "there is no table «ghost»" in one(with_measure("SUM([ghost.x])")).message


# ── measures are aggregates ──────────────────────────────────────────────────
@pytest.mark.parametrize("formula", [
    "SUM([sales.amount])", "AVG([sales.amount])", "MIN([sales.order_date])", "MAX([customer.name])", "COUNT()",
    "COUNT([sales.amount])", "COUNTDISTINCT([sales.customer_id])", "SUMIF([sales.qty] > 1, [sales.amount])",
    "COUNTIF([customer.age] > 30)", "SUM([sales.amount]) - SUM([sales.cost])",
    "ROUND(100 * SUM([sales.cost]) / SUM([sales.amount]), 1)", "IF(COUNT() > 0, SUM([sales.amount]) / COUNT(), 0)",
    "SUM([sales.qty] * [sales.amount])", "[Ricavi] - [Costi]", "COALESCE(SUM([sales.amount]), 0) * 2",
])
def test_the_forms_of_an_aggregate_a_model_accepts(formula):
    assert problems(with_measure(formula)) == []


@pytest.mark.parametrize("formula, words", [
    ("[sales.amount]", "must be inside an aggregate"),
    ("SUM([sales.amount]) + [sales.cost]", "must be inside an aggregate"),
    ("1 + 1", "needs SUM, AVG"),
    ('SUM([sales.amount], "orders")', "form with a dataset or a group named"),
    ('COUNT([sales.id], "orders")', "form with a dataset or a group named"),
    ('SUMIF([sales.qty] > 1, [sales.amount], "orders")', "SUMIF takes 2 arguments, 3 given"),
    ('COUNTIF([sales.qty] > 1, "orders")', "COUNTIF takes 1 argument, 2 given"),
    ("SUM()", "SUM takes 1 argument, 0 given"),
    ("SUM(SUM([sales.amount]))", "inside SUM"),
    ("SUM([sales.id] + COUNT())", "inside SUM"),
    ("SUM([Ricavi])", "names no column"),
    ("[Ricavo] + 1", "there is no measure [Ricavo]"),
    ("[Regione]", "it is an attribute"),
    ("SUM([sales.amount]) > 1 AND 5", "AND joins conditions"),
    ("SUM([sales.order_date])", "SUM adds numbers"),
])
def test_what_a_measure_may_not_be(formula, words):
    assert words in one(with_measure(formula)).message


@pytest.mark.parametrize("name", ["FIRST", "LAST", "RUNNING", "PREVIOUS", "ROWNUMBER", "LOOKUP", "PAGE", "PAGES",
                                  "REPORT", "PARAM", "NOW", "FORMAT"])
def test_the_functions_a_model_refuses_are_named(name):
    arg = {"ROWNUMBER": "", "PAGE": "", "PAGES": "", "REPORT": "", "NOW": "", "PARAM": '"x"', "LOOKUP": '[sales.id], [sales.id], [sales.id]',
           "FORMAT": '1, "0"'}.get(name, "SUM([sales.amount])")
    p = one(with_measure(f"{name}({arg})"))
    assert p.message.startswith(f"{name} is not available in a model")


def test_a_function_outside_the_list_is_refused_by_name():
    assert "XYZ is not a function a model can use" in one(with_measure("XYZ(SUM([sales.amount]))")).message


def test_placeholders_are_not_a_model_thing():
    assert "placeholders such as {today}" in one(with_measure("SUM([sales.amount]) * {today}")).message


def test_what_the_translator_cannot_write_is_said_when_the_model_is_checked():
    m = F.model()
    m["attributes"].append({"name": "Importo testo", "table": "sales", "expression": "[sales.amount] & \"€\""})
    p = one(m)
    assert p.path == "attributes[4].expression"
    assert "decimal number, a date or a date-time is written as text" in p.message


# ── measures over measures ───────────────────────────────────────────────────
def test_measures_use_each_other_by_name_and_deeply():
    m = with_measure("[Margine] * 2", extra=[{"name": "Margine", "expression": "[Ricavi] - [Costi]"}])
    assert problems(m) == []


def test_a_cycle_between_measures_is_named():
    m = F.model()
    m["measures"] = [{"name": "A", "expression": "[B] + 1"}, {"name": "B", "expression": "[C] + 1"},
                     {"name": "C", "expression": "[A] + 1"}]
    found = problems(m)
    assert [p.path for p in found] == ["measures[0].expression", "measures[1].expression", "measures[2].expression"]
    assert "in a circle: A → B → C → A" in found[0].message


def test_measures_that_double_at_every_step_are_refused_before_they_are_written_out():
    """Each use of a measure is a copy of it: 40 measures that each use the one before twice would be 2^40 parts, and
    the check (and every question) would never end. A bound stops it early, at the measures it is reached in."""
    import time

    from app.semantic import formulas

    m = F.model()
    m["measures"] = [{"name": "M0", "expression": "SUM([sales.amount])"}] + [
        {"name": f"M{i}", "expression": f"[M{i - 1}] + [M{i - 1}]"} for i in range(1, 41)]
    started = time.monotonic()
    found = problems(m)
    assert time.monotonic() - started < 30
    paths = {p.path for p in found}
    assert "measures[40].expression" in paths and "measures[3].expression" not in paths  # M3 is 15 parts: fine
    assert all(str(formulas.MAX_EXPANDED_NODES) in p.message for p in found)


def test_a_measure_that_uses_itself():
    m = F.model()
    m["measures"] = [{"name": "A", "expression": "SUM([sales.amount]) + [A]"}]
    assert "in a circle: A → A" in one(m).message


def test_an_error_in_a_measure_used_by_another_is_said_where_it_is_used():
    m = with_measure("[Broken] + 1", extra=[{"name": "Broken", "expression": "FIRST([sales.amount])"}])
    found = problems(m)
    paths = {p.path: p for p in found}
    assert "in [Broken]: FIRST is not available" in paths["measures[6].expression"].message
    assert paths["measures[5].expression"].message.startswith("FIRST is not available")
    assert paths["measures[6].expression"].pos == 0  # where [Broken] stands in this measure's text


# ── attributes ───────────────────────────────────────────────────────────────
def test_a_calculated_attribute_reads_its_table_and_those_it_joins_from():
    m = F.model()
    m["attributes"].append({"name": "Chi", "table": "region", "expression": "[region.name] & [customer.name] & [sales.id]"})
    assert problems(m) == []


def test_a_calculated_attribute_may_not_read_a_table_off_its_path():
    m = F.model()
    m["attributes"].append({"name": "Chi", "table": "customer", "expression": "[region.name]"})
    p = one(m)
    assert "table «region» is not on the join path" in p.message and "sales → customer" in p.message


def test_a_calculated_attribute_has_no_aggregate():
    m = F.model()
    m["attributes"].append({"name": "Tot", "table": "sales", "expression": "SUM([sales.amount])"})
    assert "an aggregate cannot be written in a calculated attribute" in one(m).message


def test_an_attribute_field_must_name_its_table():
    m = F.model()
    m["attributes"].append({"name": "Tot", "table": "sales", "expression": "[amount] * 2"})
    assert "write a column as [table.column]" in one(m).message


def test_an_attribute_column_that_is_not_there():
    m = F.model()
    m["attributes"][0]["column"] = "nome"
    p = one(m)
    assert p.path == "attributes[0].column" and "no column «nome» in table «customer»" in p.message


def test_date_levels_need_a_date():
    m = F.model()
    m["attributes"][0]["dates"] = True  # Cliente is a text
    assert "need a date or a date-time attribute" in one(m).message


def test_date_levels_of_a_calculated_date():
    m = F.model()
    m["attributes"].append({"name": "Consegna", "table": "sales", "expression": 'DATEADD("d", 3, [sales.order_date])', "dates": True})
    assert problems(m) == []


def test_a_dated_attribute_named_like_a_table_would_name_its_levels_like_its_columns():
    m = F.model()
    m["attributes"].append({"name": "sales", "table": "sales", "column": "order_date", "dates": True})
    assert "also a table's alias" in one(m).message


# ── joins, hierarchies, rules ────────────────────────────────────────────────
def test_join_keys_must_exist_and_be_of_one_kind():
    m = F.model()
    m["tables"][0]["join"]["on"] = [["customer_id", "ghost"]]
    assert "no column «ghost» in table «customer»" in one(m).message
    m = F.model()
    m["tables"][0]["join"]["on"] = [["qty", "id"]]
    p = one(m)
    assert p.path == "tables[0].join.on[0]" and "a number and «id» of «customer» is a text" in p.message


def test_a_table_whose_columns_are_not_known():
    schemas = {k: v for k, v in SCHEMAS.items() if k != "region"}
    found = problems(F.model(), schemas=schemas)
    assert any(p.path == "tables[1]" and "columns of this table are not known" in p.message for p in found)


def test_a_hierarchy_level_that_is_no_attribute():
    m = F.model()
    m["hierarchies"][0]["levels"] = ["Regione", "Mese"]
    assert one(m).path == "hierarchies[0].levels[1]"


def test_date_levels_in_a_hierarchy_are_found():
    m = F.model()
    m["hierarchies"].append({"name": "Calendario", "levels": ["Data ordine.year", "Data ordine.quarter", "Data ordine.month"]})
    assert problems(m) == []


def test_row_rules_name_an_attribute_and_the_columns_of_the_permissions():
    m = F.model()
    m["row_rules"] = [{"attribute": "Regione", "permissions": {"datasource_id": 9, "who": "utente", "value": "regione"}}]
    perms = [Schema({"utente": "String", "regione": "String"})]
    assert problems(m, permissions=perms) == []
    found = problems(m, permissions=[Schema({"utente": "String"})])
    assert [p.path for p in found] == ["row_rules[0].permissions.value"]
    m2 = copy.deepcopy(m)
    m2["row_rules"][0]["attribute"] = "Ghost"
    assert any(p.path == "row_rules[0].attribute" for p in problems(m2, permissions=perms))


def test_a_model_that_cannot_be_read_is_a_model_error():
    with pytest.raises(semmodel.ModelError, match="must be an object"):
        semmodel.parse([])
    with pytest.raises(semmodel.ModelError, match="same alias"):
        semmodel.parse(F.model(tables=[{"alias": "sales", "join": {"from": "sales", "on": [["a", "b"]]}}]))
    with pytest.raises(semmodel.ModelError, match="same name"):
        m = F.model()
        m["measures"].append({"name": "Cliente", "expression": "COUNT()"})
        semmodel.parse(m)


# ── the guard of the compute expressions, the same in the check and in the question ──────────────────
def test_a_semicolon_in_a_text_passes_the_check_and_the_guard_refuses_a_separator():
    from app.semantic import sqltext

    m = F.model()
    m["attributes"].append({"name": "Con punto e virgola", "table": "customer", "expression": '[customer.name] & "; " & [customer.id]'})
    m["attributes"].append({"name": "Sostituito", "table": "customer", "expression": 'REPLACE([customer.name], ";", ",")'})
    assert problems(m) == []
    assert sqltext.refused_by_the_guard("concat(\"a\", '; ')") is None
    assert sqltext.refused_by_the_guard("1; SELECT 1") in ("duckdb", "chdb", "clickhouse", "bigquery")
    assert sqltext.refused_by_the_guard("(SELECT 1)") is not None
    assert sqltext.refused_by_the_guard("'abc; DROP") is not None  # what cannot be split is not allowed


def test_the_check_and_the_question_say_the_same_of_a_text_the_guard_would_refuse(monkeypatch):
    """The check runs the engines' guard on the text of each formula, as the engines will: when the guard refuses, the
    check says so on the formula, and does not leave it for the first question."""
    from app.semantic import sqltext

    monkeypatch.setattr(sqltext, "refused_by_the_guard", lambda text: "clickhouse" if "UPPER" in text.upper() else None)
    m = F.model()
    m["attributes"].append({"name": "Maiuscolo", "table": "customer", "expression": "UPPER([customer.name])"})
    found = problems(m)
    assert [p.path for p in found] == ["attributes[4].expression"] and "clickhouse engine would refuse" in found[0].message


# ── a name with a backslash ──────────────────────────────────────────────────
def test_a_name_with_a_backslash_is_refused_with_a_message():
    m = F.model()
    m["attributes"][0]["name"] = "Cliente\\"
    m["measures"][0]["name"] = "Ricavi\\"
    paths = sorted(p.path for p in problems(m) if "backslash" in p.message)
    assert paths == ["attributes[0].name", "measures[0].name"]  # an alias cannot have one: the model's reading refuses it


def test_a_name_that_starts_like_the_engines_columns_is_refused_and_an_alias_may_do_it():
    m = F.model()
    m["attributes"][0]["name"] = "__tab_x"
    m["measures"][0]["name"] = "__tab_p0"
    found = [p for p in problems(m) if "__tab_" in p.message]
    assert sorted(p.path for p in found) == ["attributes[0].name", "measures[0].name"]
    assert all(p.message == "A name cannot start with «__tab_»: the engine names its own columns that way" for p in found)


def test_a_column_with_a_trailing_backslash_is_refused_where_a_formula_reads_it():
    cols = {"sales": {"id": "Int64", "weird\\": "String", "amount": "Float64"}}
    m = {"format": 1, "facts": {"alias": "sales", "datasource_id": 1}, "tables": [], "mode": "live",
         "attributes": [{"name": "Strano", "table": "sales", "expression": '[sales.weird\\] & "x"'}],
         "measures": [{"name": "Tot", "expression": "SUM([sales.amount])"}]}
    from app.semantic.check import check_model
    from app.semantic.model import Schema, parse

    found = check_model(parse(m), {"sales": Schema(cols["sales"])})
    assert any("backslash" in p.message for p in found), [p.message for p in found]


# ── an attribute is a column or an expression ────────────────────────────────
@pytest.mark.parametrize("change, words", [({"column": "name", "expression": '"x"'}, "a column or an expression, and only one"),
                                           ({"column": "", "expression": ""}, "needs a column or an expression")])
def test_an_attribute_has_a_column_or_an_expression(change, words):
    m = F.model()
    m["attributes"][0] = {"name": "Cliente", "table": "customer", **change}
    found = [p for p in problems(m) if p.path == "attributes[0]"]
    assert len(found) == 1 and words in found[0].message
