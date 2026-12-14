"""A question with columns (docs/specs/semantic-models.md, «Columns»): the values of some attributes become
columns, with the limits and the labels of the flows' pivot. The measures are computed at the grain of rows ×
columns, so everything the plain question does (semi-additive measures, row rules, the materialized table) is
what a cell holds: every test that can compares the cells with the plain question at that grain.

    sales × Regione × year   Italia 2024 230, 2025 20     Francia 2024 200, 2025 NULL (its row has no amount)
                             no region (c9 and the NULL key): 2025 50, and no 2024 at all
"""
from __future__ import annotations

import importlib.util

import polars as pl
import pytest

from app.engine.operations import pivot_label
from app.semantic import service
from app.semantic.model import ModelError
from tests import semantic_fixtures as F
from tests.test_semantic_compile import ask, ruled
from tests.test_semantic_semi_additive import STOCK, world as stock_world

ENGINES = ["duckdb", pytest.param("chdb", marks=pytest.mark.skipif(importlib.util.find_spec("chdb") is None, reason="chdb assente"))]
Y = "Data ordine.year"


def cells_of(answer: dict, rows: list[str]) -> dict:
    """{(row key, combination labels, measure): value} of a wide answer."""
    out = {}
    for row in answer["rows"]:
        key = tuple(row[a] for a in rows)
        for c in answer["columns"]:
            if "pivot" in c:
                out[(key, tuple(c["pivot"]["values"]), c["pivot"]["measure"])] = row[c["name"]]
    return out


def plain_cells(w: F.World, q: dict, **extra) -> dict:
    """The same cells from the plain question over rows + columns (the oracle)."""
    rows, cols = q.get("attributes", []), q["columns"]
    plain = {k: v for k, v in q.items() if k not in ("columns", "limit", "sort")}
    plain["attributes"] = [*rows, *cols]
    out = {}
    for r in w.rows({**plain, "limit": 10000}, **extra):
        for m in q["measures"]:
            out[(tuple(r[a] for a in rows), tuple(pivot_label(r[c]) for c in cols), m)] = r[m]
    return out


def same_as_plain(w: F.World, q: dict, **extra) -> dict:
    answer = w.query(q, **extra)
    got, want = cells_of(answer, q.get("attributes", [])), plain_cells(w, q, **extra)
    assert {k: v for k, v in got.items() if v is not None} == {k: v for k, v in want.items() if v is not None}
    assert all(k in want or v is None for k, v in got.items())  # a combination a group has no row for is NULL
    return answer


@pytest.fixture
def w(storage) -> F.World:
    return F.World(storage)


# ── the shape of the answer ──────────────────────────────────────────────────
@pytest.mark.parametrize("engine", ENGINES)
def test_one_measure_gives_a_column_for_each_combination_and_null_where_the_group_has_no_row(storage, engine):
    w = F.World(storage, engine=engine)
    answer = w.query({"measures": ["Ricavi"], "attributes": ["Regione"], "columns": [Y]})
    assert [c["name"] for c in answer["columns"]] == ["Regione", "2024", "2025"]
    assert answer["rows"] == [{"Regione": "Francia", "2024": 200.0, "2025": None},   # 2025: a row with no amount
                              {"Regione": "Italia", "2024": 230.0, "2025": 20.0},
                              {"Regione": None, "2024": None, "2025": 50.0}]        # 2024: no row at all
    assert answer["truncated"] is False and set(answer) == {"columns", "rows", "truncated", "warnings", "tables"}


def test_the_columns_say_their_combination_their_measure_and_the_measures_format(w):
    answer = w.query({"measures": ["Ricavi", "Righe"], "attributes": ["Regione"], "columns": [Y]})
    assert [c["name"] for c in answer["columns"]] == ["Regione", "2024_Ricavi", "2024_Righe", "2025_Ricavi", "2025_Righe"]
    plain, pivoted = answer["columns"][0], answer["columns"][1:]
    assert "pivot" not in plain and plain == {"name": "Regione", "kind": "text", "format": ""}
    assert pivoted[0] == {"name": "2024_Ricavi", "kind": "float", "format": "#,##0.00",
                          "pivot": {"attributes": [Y], "values": ["2024"], "measure": "Ricavi"}}
    assert pivoted[3]["pivot"] == {"attributes": [Y], "values": ["2025"], "measure": "Righe"} and pivoted[3]["kind"] == "int"
    italia = next(r for r in answer["rows"] if r["Regione"] == "Italia")
    assert (italia["2024_Ricavi"], italia["2024_Righe"], italia["2025_Righe"]) == (230.0, 3, 1)


def test_with_no_attribute_in_the_rows_the_answer_is_one_row(w):
    answer = w.query({"measures": ["Ricavi"], "columns": ["Regione"]})
    assert answer["rows"] == [{"Francia": 200.0, "Italia": 250.0, "null": 50.0}] and answer["truncated"] is False
    assert [c["name"] for c in answer["columns"]] == ["Francia", "Italia", "null"]


def test_the_labels_are_the_pivots_a_null_is_null_several_attributes_are_joined_and_only_the_present_ones_are_there(w):
    answer = w.query({"measures": ["Righe"], "attributes": [Y], "columns": ["Regione", "Fascia"]})
    names = [c["name"] for c in answer["columns"]]
    assert names[0] == Y and len(names) == len(set(names))
    assert "Francia_Giovani" not in names and "Italia_Giovani" in names  # France's young: no one
    assert any(n.startswith("null_") for n in names)
    assert [c["pivot"]["values"] for c in answer["columns"][1:]] == sorted(c["pivot"]["values"] for c in answer["columns"][1:])
    same_as_plain(w, {"measures": ["Righe"], "attributes": [Y], "columns": ["Regione", "Fascia"]})


def test_the_labels_of_dates_and_conditions_are_the_flows(storage):
    m = F.model()
    m["attributes"].append({"name": "Maggiorenne", "table": "customer", "expression": "[customer.age] >= 30"})
    w = F.World(storage, model_json=m)
    answer = w.query({"measures": ["Righe"], "columns": ["Maggiorenne"]})
    assert [c["name"] for c in answer["columns"]] in (["false", "true"], ["false", "true", "null"])  # by value, NULL last
    answer = w.query({"measures": ["Righe"], "columns": ["Data ordine"]})
    assert answer["columns"][0]["name"] == "2024-01-15" and len(answer["columns"]) == 8


def test_the_name_of_a_column_that_two_columns_would_share_is_refused(storage):
    m = F.model()
    m["attributes"].append({"name": "2024", "table": "customer", "column": "name"})
    w = F.World(storage, model_json=m)
    with pytest.raises(ModelError, match="would be named «2024»"):
        w.query({"measures": ["Ricavi"], "attributes": ["2024"], "columns": [Y]})


# ── the limits ───────────────────────────────────────────────────────────────
def big(storage, n: int) -> F.World:
    m = {"format": 1, "facts": {"alias": "t", "datasource_id": 1}, "tables": [],
         "attributes": [{"name": "Id", "table": "t", "column": "id"}, {"name": "Grp", "table": "t", "column": "grp"}],
         "measures": [{"name": "Total", "expression": "SUM([t.v])"}], "mode": "live"}
    return F.World(storage, model_json=m, t=pl.DataFrame({"id": list(range(n)), "grp": [i % 3 for i in range(n)], "v": [1.0] * n}))


def test_500_combinations_are_the_most_and_501_are_refused_as_the_flows_pivot_does(storage):
    answer = big(storage, 500).query({"measures": ["Total"], "attributes": ["Grp"], "columns": ["Id"]})
    assert len(answer["columns"]) == 501 and len(answer["rows"]) == 3
    with pytest.raises(ModelError, match=r"more than 500 distinct combinations.*maximum 500"):
        big(storage, 501).query({"measures": ["Total"], "attributes": ["Grp"], "columns": ["Id"]})


def test_the_combinations_counted_are_those_the_filters_and_the_rules_leave(storage):
    w = big(storage, 501)
    answer = w.query({"measures": ["Total"], "columns": ["Id"], "filters": [{"attribute": "Id", "op": "<", "value": 10}]})
    assert len(answer["columns"]) == 10


def test_the_limit_counts_the_groups_of_the_rows_and_truncated_says_there_are_more(w):
    q = {"measures": ["Ricavi"], "attributes": ["Regione"], "columns": [Y]}
    for limit, n, cut in [(1, 1, True), (2, 2, True), (3, 3, False), (10, 3, False)]:
        answer = w.query({**q, "limit": limit})
        assert (len(answer["rows"]), answer["truncated"]) == (n, cut), limit
    assert [r["Regione"] for r in w.rows({**q, "limit": 2})] == ["Francia", "Italia"]  # the same first groups as a plain question
    assert w.query({**q, "limit": 2})["rows"][1] == {"Regione": "Italia", "2024": 230.0, "2025": 20.0}  # whole, not cut


def test_a_pivot_too_wide_for_the_limit_gives_the_whole_groups_that_fit_and_says_there_are_more(w, monkeypatch):
    q = {"measures": ["Ricavi"], "attributes": ["Regione"], "columns": ["Fascia"], "limit": 3}
    full = w.query(q)
    monkeypatch.setattr(service, "MAX_PIVOT_LONG_ROWS", 2)
    cut = w.query(q)
    assert cut["truncated"] is True and 1 <= len(cut["rows"]) < len(full["rows"])
    assert cut["rows"] == full["rows"][: len(cut["rows"])]  # whole groups, the first ones


def test_the_cells_once_spread_are_bounded_too(w, monkeypatch):
    q = {"measures": ["Ricavi"], "attributes": ["Regione"], "columns": ["Fascia"], "limit": 3}
    full = w.query(q)
    combos = len(full["columns"]) - 1
    monkeypatch.setattr(service, "MAX_PIVOT_CELLS", combos)  # room for one row
    cut = w.query(q)
    assert (len(cut["rows"]), cut["truncated"]) == (1, True) and cut["rows"][0] == full["rows"][0]


def test_the_columns_follow_their_values_not_their_labels(w):
    import datetime as dt
    assert sorted([(dt.date(2025, 10, 1),), (dt.date(2025, 2, 1),)], key=service._values_order)[0] == (dt.date(2025, 2, 1),)
    assert sorted([(None,), (10,), (2,)], key=service._values_order) == [(2,), (10,), (None,)]



def test_the_sort_of_the_rows_is_kept_and_a_sort_on_anything_else_is_refused(w):
    q = {"measures": ["Ricavi"], "attributes": ["Regione"], "columns": [Y]}
    assert [r["Regione"] for r in w.rows({**q, "sort": [{"by": "Regione", "direction": "desc"}]})] == [None, "Italia", "Francia"] or \
        [r["Regione"] for r in w.rows({**q, "sort": [{"by": "Regione", "direction": "desc"}]})] == ["Italia", "Francia", None]
    for by in ("Ricavi", Y, "Ghost"):
        with pytest.raises(ModelError, match="sorted by the attributes of the rows only"):
            w.query({**q, "sort": [{"by": by}]})


def test_what_cannot_be_asked_is_refused_with_the_reason(w):
    with pytest.raises(ModelError, match="cannot be in the rows and in the columns"):
        w.query({"measures": ["Ricavi"], "attributes": ["Regione"], "columns": ["Regione"]})
    with pytest.raises(ModelError, match="ask for at least one measure"):
        w.query({"attributes": ["Regione"], "columns": [Y]})
    with pytest.raises(ModelError, match="names the same thing twice"):
        w.query({"measures": ["Ricavi"], "columns": [Y, Y]})
    with pytest.raises(ModelError, match="there is no attribute"):
        w.query({"measures": ["Ricavi"], "columns": ["Ghost"]})


# ── it is the plain question, spread ─────────────────────────────────────────
def test_filters_are_applied_before_the_columns_are_found(w):
    q = {"measures": ["Ricavi", "Righe"], "attributes": ["Regione"], "columns": [Y],
         "filters": [{"attribute": "Regione", "op": "in", "values": ["Italia"]}]}
    answer = same_as_plain(w, q)
    assert [r["Regione"] for r in answer["rows"]] == ["Italia"]
    answer = w.query({**q, "filters": [{"attribute": Y, "op": "=", "value": 2025}]})
    assert [c["name"] for c in answer["columns"]][:2] == ["Regione", "2025_Ricavi"] and len(answer["columns"]) == 3


@pytest.mark.parametrize("engine", ENGINES)
def test_the_arithmetic_of_the_measures_is_computed_in_each_cell_not_across_them(storage, engine):
    w = F.World(storage, engine=engine)
    same_as_plain(w, {"measures": ["Margine %", "Clienti", "Ricavi"], "attributes": ["Regione"], "columns": [Y]})
    answer = w.query({"measures": ["Margine %"], "attributes": ["Regione"], "columns": [Y]})
    italia = next(r for r in answer["rows"] if r["Regione"] == "Italia")
    assert italia["2024"] == pytest.approx(100 * (230 - 90) / 230, abs=0.1)


@pytest.mark.parametrize("engine", ENGINES)
def test_a_semi_additive_measure_is_collapsed_inside_each_cell(storage, engine):
    w = stock_world(storage, STOCK, engine=engine)
    q = {"measures": ["Giacenza", "Movimenti"], "attributes": ["Magazzino"], "columns": ["Data.month"]}
    answer = same_as_plain(w, q)
    cells = cells_of(answer, ["Magazzino"])
    # A: January's last day with data is the 31st (12), February's the 20th (25); B: 31st (5), the 28th (4+3)
    assert cells[(("A",), ("1",), "Giacenza")] == 12 and cells[(("A",), ("2",), "Giacenza")] == 25
    assert cells[(("B",), ("2",), "Giacenza")] == 7 and cells[(("B",), ("1",), "Movimenti")] == 5
    # and the whole range for each column (the total of no attribute)
    assert w.rows({"measures": ["Giacenza"], "columns": ["Magazzino"]}) == [{"A": 25, "B": 7}]


@pytest.mark.parametrize("engine", ENGINES)
def test_the_rows_of_the_asker_only_make_the_rows_and_the_columns(storage, engine):
    w = ruled(storage, "Regione")
    if engine != "duckdb":
        w.engine_name, w.engine = engine, F.engine_named(engine, storage)
    # carol sees Italia only: her columns are Italia's; nobody's Francia or no-region column is there
    answer = ask(w, {"login": "carol"}, {"measures": ["Righe"], "attributes": [Y], "columns": ["Regione"]})
    assert [c["name"] for c in answer["columns"]] == [Y, "Italia"]
    assert sum(r["Italia"] for r in answer["rows"]) == 4
    alice = ask(w, {"login": "alice"}, {"measures": ["Righe"], "attributes": [Y], "columns": ["Regione"]})
    assert [c["name"] for c in alice["columns"]] == [Y, "Francia", "Italia"]
    boss = ask(w, {"login": "boss"}, {"measures": ["Righe"], "attributes": [Y], "columns": ["Regione"]})
    assert [c["name"] for c in boss["columns"]] == [Y, "Francia", "Italia", "null"]
    assert same_as_plain(w, {"measures": ["Righe", "Ricavi"], "attributes": ["Fascia"], "columns": ["Regione"]}, asker={"login": "boss"},
                         permissions=w.permissions)


def test_an_asker_who_sees_no_row_gets_the_rows_attributes_and_no_columns(storage):
    w = ruled(storage, "Regione")
    answer = ask(w, {"login": "nobody"}, {"measures": ["Righe"], "attributes": [Y], "columns": ["Regione"]})
    assert answer["rows"] == [] and [c["name"] for c in answer["columns"]] == [Y] and answer["warnings"][0]["code"] == "no_rows_visible"


def test_the_materialized_table_answers_the_same_cells(storage):
    live = F.World(storage)
    plan = live.compile(form="flatten")["plan"]
    src = live.sources["sales"].__class__
    dest = src(bucket=plan["bucket"], key="datasets/semantic_wide_columns.parquet")
    live.engine.run(src(bucket=plan["bucket"], key=plan["input_key"]), plan["operations"], dest, use_cache=False)
    cols = live.engine.preview(dest, [], limit=1, use_cache=False).columns
    flat = {"bucket": dest.bucket, "key": dest.key, "columns": [{"name": c.name, "dtype": c.dtype} for c in cols]}
    q = {"measures": ["Ricavi", "Righe"], "attributes": ["Regione"], "columns": [Y]}
    assert live.query(q)["rows"] == live.query(q, flat=flat)["rows"]


def test_a_hidden_attribute_can_be_a_row_a_column_and_a_level_of_a_hierarchy_asked_alone(storage):
    m = F.model()
    for a in m["attributes"]:
        if a["name"] in ("Regione", "Cliente"):
            a["hidden"] = True  # the levels of Geografia: not offered alone, still asked through the hierarchy
    w = F.World(storage, model_json=m)
    assert w.rows({"measures": ["Righe"], "attributes": ["Regione", "Cliente"], "limit": 1})
    answer = same_as_plain(w, {"measures": ["Righe"], "attributes": ["Cliente"], "columns": ["Regione"]})
    assert [c["name"] for c in answer["columns"]][:2] == ["Cliente", "Francia"]


def test_compile_of_a_question_with_columns_is_the_grain_the_pivot_is_made_from(w):
    plan = w.compile({"measures": ["Ricavi"], "attributes": ["Regione"], "columns": [Y]})["plan"]
    assert [c["name"] for c in plan["columns"]] == ["Regione", Y, "Ricavi"]


def test_explain_gives_the_chain_of_the_grain(w):
    answer = w.query({"measures": ["Ricavi"], "attributes": ["Regione"], "columns": [Y]}, explain=True)
    assert [op["type"] for op in answer["chain"]][-2:] == ["sort", "limit"]
