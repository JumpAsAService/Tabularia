"""The additive rules in the report language (docs/specs/semantic-model-consumers.md, «Additive measures», «Where it
is enforced»): what a report or a dashboard may re-aggregate of a dataset made from a model.

The static refusal is `definition.check` (and POST /reports/check, which the designer calls live); the run's backstop is
the engine counting the rows of each group (`not_additive`). The oracles ask a small model for the answer at a coarser grain and
compare it with what the report computes over the dataset at a finer one.
"""
from __future__ import annotations

from zoneinfo import ZoneInfo

import pytest

from app.api.routes import reports as route
from app.reports import data as rdata
from app.reports import definition as rd
from app.reports import tiles
from app.semantic import additive, service
from app.semantic import model as semmodel
from tests import semantic_fixtures as F

EXTRA = [
    {"name": "Ricavi grandi", "expression": "SUMIF([sales.qty] > 1, [sales.amount])"},
    {"name": "Righe grandi", "expression": "COUNTIF([sales.qty] > 1)"},
    {"name": "Righe id", "expression": "COUNT([sales.id])"},
    {"name": "Margine lordo", "expression": "SUM([sales.amount]) - SUM([sales.cost])"},
    {"name": "Doppio", "expression": "2 * SUM([sales.amount])"},
    {"name": "Negativo", "expression": "-SUM([sales.amount])"},
    {"name": "Centesimi", "expression": "SUM([sales.amount]) / 100"},
    {"name": "Ricavi netti", "expression": "[Ricavi] - [Costi]"},
    {"name": "Righe nette", "expression": "COUNT() - COUNTIF([sales.qty] > 1)"},
    {"name": "Ricavi alias", "expression": "[Ricavi]"},
    {"name": "Minimo", "expression": "MIN([sales.amount])"},
    {"name": "Massimo", "expression": "MAX([sales.amount])"},
]
ROLLUP = {"sum": "SUM", "min": "MIN", "max": "MAX"}
ATTRIBUTES = ["Regione", "Data ordine.year"]


@pytest.fixture
def world(storage, monkeypatch):
    raw = F.model()
    raw["measures"] = [*raw["measures"], *EXTRA]
    w = F.World(storage, model_json=raw)
    monkeypatch.setattr(service, "default_engines", w.engines)
    w.parsed = semmodel.parse(raw)
    return w


def kind_of(w, name: str) -> str:
    return "int" if name in ("Righe", "Righe grandi", "Righe id", "Clienti") else "float"


def dataset(w, name: str, attributes: list[str], measures: list[str]) -> dict:
    """A dataset of the model as the gateway writes it: the source, and every column with what it is."""
    fields = [{"name": a, "type": "int" if a.endswith(".year") else "string", "model": {"role": "attribute"}} for a in attributes]
    fields += [{"name": m, "type": kind_of(w, m),
                "model": {"role": "measure", "reagg": additive.classify(w.parsed, m)}} for m in measures]
    return {"name": name, "source": {"kind": "semantic_model", "model_id": 1, "attributes": attributes, "measures": measures},
            "fields": fields, "calculated": []}


def report(datasets: list[dict], items: list[dict]) -> dict:
    return {"v": 1, "datasets": datasets, "sections": {"body": {"items": items}}}


def kpi(id_: str, value: str, ds: str = "m") -> dict:
    return {"id": id_, "type": "kpi", "dataset": ds, "value": value}


def table(id_: str, groups: list[str], columns: list[dict], ds: str = "m", **kw) -> dict:
    return {"id": id_, "type": "table", "dataset": ds, "groups": [{"by": g} for g in groups], "columns": columns, **kw}


def question(attributes: list[str], measures: list[str]) -> dict:
    return {"measures": measures, "attributes": attributes}


def run(w, defn: dict, asked: dict[str, tuple[list[str], list[str]]]) -> dict:
    specs = {name: {"semantic": w.payload(question(a, m))} for name, (a, m) in asked.items()}
    return tiles.compute(defn, specs)["tiles"]


def messages(defn: dict) -> list[str]:
    return [p.message for p in rd.check(defn)]


def close(a, b) -> bool:
    return a == b if isinstance(a, int) and isinstance(b, int) else a == pytest.approx(b, rel=1e-9)


# ── a re-aggregated total equals the model at the coarser grain ──────────────
ADDITIVE_MEASURES = ["Ricavi", "Costi", "Righe", "Ricavi grandi", "Righe grandi", "Righe id", "Righe nette", "Doppio",
                     "Negativo", "Centesimi", "Ricavi alias", "Minimo", "Massimo"]


def test_the_total_of_every_additive_shape_is_the_model_s_at_no_attributes(world):
    classes = {m: additive.classify(world.parsed, m) for m in ADDITIVE_MEASURES}
    assert all(classes.values()) and {classes[m] for m in ("Minimo", "Massimo", "Ricavi")} == {"min", "max", "sum"}
    items = [kpi(f"k{i}", f"{ROLLUP[classes[m]]}([{m}])") for i, m in enumerate(ADDITIVE_MEASURES)]
    defn = report([dataset(world, "m", ATTRIBUTES, ADDITIVE_MEASURES)], items)
    assert rd.check(defn) == []
    got = run(world, defn, {"m": (ATTRIBUTES, ADDITIVE_MEASURES)})
    whole = world.rows(question([], ADDITIVE_MEASURES))
    assert len(whole) == 1
    for i, m in enumerate(ADDITIVE_MEASURES):
        assert "error" not in got[f"k{i}"], (m, got[f"k{i}"])
        assert close(got[f"k{i}"]["value"], whole[0][m]), m


def test_a_groups_footer_and_the_grand_total_are_the_model_at_that_grain(world):
    measures = ["Ricavi", "Righe", "Righe nette", "Minimo", "Massimo"]
    defn = report([dataset(world, "m", ATTRIBUTES, measures)], [table(
        "t", ["[Regione]"], [{"header": m, "value": f"[{m}]", "total": f"{ROLLUP[additive.classify(world.parsed, m)]}([{m}])"}
                             for m in measures], grand_total=True)])
    assert rd.check(defn) == []
    shown = run(world, defn, {"m": (ATTRIBUTES, measures)})["t"]
    assert "error" not in shown
    footers = {r["label"][len("Total "):]: r["cells"] for r in shown["rows"] if r["kind"] == "f"}
    grand = next(r["cells"] for r in shown["rows"] if r["kind"] == "t")
    model = {r["Regione"]: r for r in world.rows(question(["Regione"], measures))}
    assert len(model) == 3
    for region, cells in footers.items():
        row = model[None if region == "(blank)" else region]
        for cell, m in zip(cells, measures):
            assert close(cell["value"], row[m]), (region, m)
    whole = world.rows(question([], measures))[0]
    for cell, m in zip(grand, measures):
        assert close(cell["value"], whole[m]), m


# ── a distinct count is never summed ─────────────────────────────────────────
def test_a_distinct_count_is_refused_at_save_naming_the_measure_and_the_way_out(world):
    defn = report([dataset(world, "m", ATTRIBUTES, ["Clienti"])], [kpi("k", "SUM([Clienti])")])
    [problem] = rd.check(defn)
    assert problem.code == "not_additive" and problem.item == "k" and problem.field == "value"
    assert "«Clienti»" in problem.message and "add a dataset of the model at the grain of this element" in problem.message
    assert (problem.pos, problem.length) == (0, len("SUM([Clienti])"))
    # the route the designer calls says it too, with the code
    sent = route.check(route.ReportCheck(definition=defn))["problems"]
    assert len(sent) == 1 and sent[0]["code"] == "not_additive" and sent[0]["item"] == "k"
    # ... and the ones that are not about this have no code
    plain = route.check(route.ReportCheck(definition=report([dataset(world, "m", ATTRIBUTES, ["Ricavi"])],
                                                           [kpi("k", "SUM([Nope])")])))["problems"]
    assert plain and "code" not in plain[0]


def test_a_difference_of_two_sums_is_not_additive_because_a_cell_may_be_null(world):
    # a cell where every cost is NULL is a NULL margin: the sum of the cells loses that cell's revenue
    for m in ("Margine lordo", "Ricavi netti"):
        assert additive.classify(world.parsed, m) is None, m
    cells = world.rows(question(ATTRIBUTES, ["Margine lordo"]))
    total = world.rows(question([], ["Margine lordo"]))[0]["Margine lordo"]
    assert any(r["Margine lordo"] is None for r in cells)
    assert not close(sum(r["Margine lordo"] for r in cells if r["Margine lordo"] is not None), total)
    defn = report([dataset(world, "m", ATTRIBUTES, ["Margine lordo"])], [kpi("k", "SUM([Margine lordo])")])
    assert [p.code for p in rd.check(defn)] == ["not_additive"]


def test_the_sum_of_the_cells_of_a_distinct_count_differs_from_the_model_s_total(world):
    cells = world.rows(question(ATTRIBUTES, ["Clienti"]))
    total = world.rows(question([], ["Clienti"]))[0]["Clienti"]
    assert sum(r["Clienti"] for r in cells) != total  # the reason the refusal matters


def test_a_stale_definition_that_reaches_a_run_is_stopped_with_not_additive(world):
    # fields that say the measure adds up, and a source that lists no attributes: the check passes, the data has many rows
    stale = dataset(world, "m", [], ["Clienti"])
    defn = report([stale], [kpi("k", "SUM([Clienti])"), kpi("ok", "COUNT()")])
    assert rd.check(defn) == []  # one row by what it says
    got = run(world, defn, {"m": (ATTRIBUTES, ["Clienti"])})
    # the model says what its columns are as it answers: the check at the run knows the attributes the definition forgot
    assert got["k"]["code"] == "not_additive" and "«Clienti»" in got["k"]["error"]
    assert "error" not in got["ok"]  # the other tile is untouched
    # where nothing says it (rows given as they are), the engine counts the rows of each group
    rows = world.rows(question(ATTRIBUTES, ["Clienti"]))
    specs = {"m": {"rows": rows, "columns": [{"name": n, "type": ""} for n in rows[0]]}}
    got = tiles.compute(defn, specs)["tiles"]
    assert got["k"]["code"] == "not_additive" and "«Clienti»" in got["k"]["error"] and "more than one row" in got["k"]["error"]
    # and a definition the check refuses says the same at run, without waiting for a group to be counted
    refused = report([dataset(world, "m", ATTRIBUTES, ["Clienti"])], [kpi("k", "SUM([Clienti])")])
    assert run(world, refused, {"m": (ATTRIBUTES, ["Clienti"])})["k"]["code"] == "not_additive"


def test_the_totals_dataset_gives_the_model_s_own_number(world):
    defn = report([dataset(world, "m", ATTRIBUTES, ["Clienti", "Ricavi"]), dataset(world, "totals", [], ["Clienti"])],
                  [kpi("k", 'MAX([Clienti], "totals")')])
    assert rd.check(defn) == []
    got = run(world, defn, {"m": (ATTRIBUTES, ["Clienti", "Ricavi"]), "totals": ([], ["Clienti"])})
    assert got["k"]["value"] == world.rows(question([], ["Clienti"]))[0]["Clienti"]


# ── statistics are allowed ───────────────────────────────────────────────────
def test_a_statistic_over_additive_cells_is_the_average_of_the_cells(world):
    defn = report([dataset(world, "m", ATTRIBUTES, ["Ricavi", "Margine %"])],
                  [kpi("a", "AVG([Ricavi])"), kpi("n", "COUNT([Ricavi])"), kpi("lo", "MIN([Ricavi])")])
    assert rd.check(defn) == []
    got = run(world, defn, {"m": (ATTRIBUTES, ["Ricavi", "Margine %"])})
    cells = [r["Ricavi"] for r in world.rows(question(ATTRIBUTES, ["Ricavi"])) if r["Ricavi"] is not None]
    assert close(got["a"]["value"], sum(cells) / len(cells)) and got["n"]["value"] == len(cells)
    assert close(got["lo"]["value"], min(cells))


def test_a_statistic_over_a_ratio_is_refused(world):
    defn = report([dataset(world, "m", ATTRIBUTES, ["Ricavi", "Margine %"])], [kpi("a", "AVG([Margine %])")])
    assert any("«Margine %»" in m for m in messages(defn))
    got = run(world, defn, {"m": (ATTRIBUTES, ["Ricavi", "Margine %"])})
    assert got["a"]["code"] == "not_additive"


# ── when every group is one row ──────────────────────────────────────────────
def ratio_table(groups: list[str], **kw) -> dict:
    return table("t", groups, [{"header": "r", "value": "[Margine %]", "total": "MAX([Margine %])"}], **kw)


def test_a_group_that_is_one_row_may_read_a_ratio_one_that_is_coarser_may_not(world):
    d = dataset(world, "m", ATTRIBUTES, ["Margine %"])
    # the groups cover every attribute: each is one row
    inner = table("t", ["[Regione]", "[Data ordine.year]"], [{"header": "r", "value": "[Margine %]", "total": "MAX([Margine %])"}])
    inner["groups"][0]["footer"] = False  # the footer of the outer group is a total of Region alone
    assert messages(report([d], [inner])) == []
    # a group by Region over Region x Year is coarser, whether the aggregate is in a total, a column or a label
    for defn in (report([d], [ratio_table(["[Regione]"])]),
                 report([d], [table("t", ["[Regione]"], [{"header": "r", "value": "AVG([Margine %])"}])]),
                 report([d], [table("t", [], [{"header": "r", "value": "[Regione]", "total": "SUM([Margine %])"}], grand_total=True)])):
        assert any("«Margine %»" in m for m in messages(defn)), defn
    # a grand total is outside every group
    assert messages(report([d], [table("t", ["[Regione]", "[Data ordine.year]"],
                                       [{"header": "r", "value": "[Margine %]", "total": "MAX([Margine %])"}], grand_total=True)]))


def test_a_label_a_detail_row_and_a_calculation_per_row_read_a_ratio_freely(world):
    d = dataset(world, "m", ATTRIBUTES, ["Ricavi", "Margine %"])
    d["calculated"] = [{"name": "Alto", "expr": "[Margine %] > 20"}, {"name": "Lordo", "expr": "[Ricavi] * [Margine %]"}]
    defn = report([d], [table("t", ["[Regione]"], [
        {"header": "m", "value": "[Margine %]", "rules": [{"when": "[Margine %] > 10"}]},
        {"header": "x", "value": "FORMAT([Margine %], \"0.0\") & [Alto]"}])])
    assert rd.check(defn) == []
    # a group's label is read where the rows of the group are reduced to one: a ratio written bare there is the first row's
    defn["sections"]["body"]["items"][0]["groups"][0]["label"] = "[Regione] & FORMAT([Margine %], \"0\")"
    [problem] = rd.check(defn)
    assert problem.code == "not_additive" and problem.field == "groups[0].label"
    # but a KPI reads the rows of its dataset reduced to one: a ratio written bare there is the first row's, said as an aggregate is
    assert any("«Margine %»" in m for m in messages(report([d], [kpi("k", "[Margine %]")])))


def test_a_dataset_with_no_attributes_is_one_row_whatever_the_aggregate(world):
    d = dataset(world, "m", [], ["Margine %", "Clienti"])
    assert messages(report([d], [kpi("a", "AVG([Margine %])"), kpi("b", "SUM([Clienti])")])) == []


def test_a_chart_and_a_sparkline_group_by_what_they_draw(world):
    d = dataset(world, "m", ATTRIBUTES, ["Margine %"])

    def chart(category, split=None):
        return {"id": "c", "type": "chart", "dataset": "m", "kind": "bar", "category": category, "split_by": split,
                "series": [{"value": "MAX([Margine %])"}]}

    assert messages(report([d], [chart("[Regione]", "[Data ordine.year]")])) == []
    assert any("«Margine %»" in m for m in messages(report([d], [chart("[Regione]")])))
    assert any("«Margine %»" in m for m in messages(report([d], [chart("UPPER([Regione])", "[Data ordine.year]")])))  # not a plain field
    spark = {"id": "k", "type": "kpi", "dataset": "m", "value": "[Margine %]",
             "sparkline": {"category": "[Regione]", "value": "MAX([Margine %])"}}
    assert any("«Margine %»" in m for m in messages(report([d], [spark])))
    one = dataset(world, "m", ["Regione"], ["Margine %"])
    assert messages(report([one], [{**spark, "value": "0"}])) == []


def test_a_matrix_is_computed_over_its_rows_and_columns(world):
    d = dataset(world, "m", ATTRIBUTES, ["Margine %"])
    matrix = {"id": "x", "type": "table", "dataset": "m", "groups": [{"by": "[Regione]"}], "columns": [{"header": "R"}],
              "matrix": {"columns_by": "[Data ordine.year]", "value": "MAX([Margine %])", "total": False}}
    assert messages(report([d], [matrix])) == []  # a cell is one row
    totals = {**matrix, "matrix": {**matrix["matrix"], "total": True}}
    assert any("«Margine %»" in m for m in messages(report([d], [totals])))  # a row's total is not


def test_an_aggregate_naming_its_group_reads_that_group(world):
    d = dataset(world, "m", ATTRIBUTES, ["Margine %"])
    named = table("t", ["[Regione]", "[Data ordine.year]"], [{"header": "r", "value": 'MAX([Margine %], "Regione")'}])
    assert any("«Margine %»" in m for m in messages(report([d], [named])))  # the group Regione is coarser


# ── the calculated fields of a model's dataset ───────────────────────────────
def test_a_calculated_field_adds_up_only_when_it_is_a_linear_combination_of_columns_that_do(world):
    d = dataset(world, "m", ATTRIBUTES, ["Ricavi", "Costi", "Margine %"])
    d["calculated"] = [
        {"name": "Netto", "expr": "[Ricavi] - [Costi]"},
        {"name": "Mezzo", "expr": "[Netto] / 2 + 3 * [Costi]"},
        {"name": "Scalato", "expr": "[Ricavi] / 2 * 3"},
        {"name": "Meno", "expr": "-[Costi]"},
        {"name": "Piu uno", "expr": "[Ricavi] + 1"},
        {"name": "Rapporto", "expr": "[Ricavi] / [Costi]"},
        {"name": "Prodotto", "expr": "[Ricavi] * [Costi]"},
        {"name": "Etichetta", "expr": '[Regione] & "!"'},
        {"name": "Alias", "expr": "[Margine %]"}]
    cols = rd.model_columns(rd.load(report([d], [])).datasets[0])
    assert {n: cols[n].reagg for n in ("Netto", "Mezzo", "Scalato", "Meno", "Piu uno", "Rapporto", "Prodotto", "Alias")} == {
        "Netto": None, "Mezzo": None, "Scalato": "sum", "Meno": "sum", "Piu uno": None, "Rapporto": None, "Prodotto": None,
        "Alias": None}  # two columns: a row where one is NULL would lose the other
    assert cols["Etichetta"].role == "attribute"  # reads no measure: a label
    defn = lambda e: report([d], [table("t", ["[Regione]"], [{"header": "x", "value": "[Regione]", "total": e}])])
    for ok in ("SUM([Scalato])", "SUM([Meno])", "AVG([Scalato])", "COUNTDISTINCT([Etichetta])"):
        assert messages(defn(ok)) == [], ok
    for bad in ("SUM([Netto])", "SUM([Mezzo])", "SUM([Piu uno])", "SUM([Rapporto])", "AVG([Prodotto])", "SUM([Alias])"):
        assert messages(defn(bad)), bad


def test_an_aggregate_inside_a_calculated_field_is_checked_where_it_is_written(world):
    d = dataset(world, "m", ATTRIBUTES, ["Margine %"])
    d["calculated"] = [{"name": "Media", "expr": "AVG([Margine %])"}]
    problems = rd.check(report([d], []))
    assert [p.code for p in problems] == ["not_additive"] and problems[0].item is None
    assert "calculated[0]" in problems[0].field


# ── the attributes beyond a many-to-many join ────────────────────────────────
def many_dataset() -> dict:
    return {"name": "m", "source": {"kind": "semantic_model", "attributes": ["Regione", "Promozione"], "measures": ["Ricavi"]},
            "fields": [{"name": "Regione", "type": "string", "model": {"role": "attribute"}},
                       {"name": "Promozione", "type": "string", "model": {"role": "attribute", "many": True}},
                       {"name": "Ricavi", "type": "float", "model": {"role": "measure", "reagg": "sum"}}]}


def test_an_additive_measure_cannot_leave_an_attribute_beyond_a_bridge(world):
    d = many_dataset()
    [problem] = rd.check(report([d], [kpi("k", "SUM([Ricavi])")]))
    assert problem.code == "not_additive" and "«Promozione»" in problem.message
    assert "keep" in problem.message and "ask the model without" in problem.message
    assert messages(report([d], [table("t", ["[Regione]"], [{"header": "r", "value": "[Regione]", "total": "SUM([Ricavi])"}])]))
    ok = table("t", ["[Regione]", "[Promozione]"], [{"header": "r", "value": "SUM([Ricavi])"}], detail=False)
    assert messages(report([d], [ok])) == []
    # grouped by the many attribute alone is enough for an additive measure
    assert messages(report([d], [table("t", ["[Promozione]"], [{"header": "r", "value": "[Regione]", "total": "SUM([Ricavi])"}])])) == []
    # a plain read of the cell is always allowed
    assert messages(report([d], [kpi("k", "[Ricavi]")])) == []


def test_a_dataset_that_is_not_a_model_s_is_never_judged(world):
    plain = {"name": "m", "source": {"kind": "query"},
             "fields": [{"name": "x", "type": "float", "model": {"role": "measure", "reagg": None}}]}
    assert messages(report([plain], [kpi("k", "SUM([x])")])) == []
    old = {"name": "m", "source": {"kind": "semantic_model", "attributes": ["a"]}, "fields": [{"name": "x", "type": "float"}]}
    assert messages(report([old], [kpi("k", "SUM([x])")])) == []  # fields written before the rules: nothing is known


# ── the rows of a model are read as before ───────────────────────────────────
def test_the_rows_of_the_oracle_are_what_the_dataset_reads(world):
    ds = rdata.read_dataset("m", {"semantic": world.payload(question(ATTRIBUTES, ["Ricavi"]))}, 1000, ZoneInfo("UTC"))
    assert ds.rows == world.rows(question(ATTRIBUTES, ["Ricavi"]))


# ── review of the net and of the checks (2026-12-15) ─────────────────────────
from app.reports import frames  # noqa: E402
from app.reports.errors import ReportError  # noqa: E402

ROWS = [
    {"Regione": "N", "Anno": 2024, "Clienti": 10, "Ricavi": 100.0},
    {"Regione": "N", "Anno": 2025, "Clienti": 12, "Ricavi": 120.0},
    {"Regione": "S", "Anno": 2024, "Clienti": 5, "Ricavi": 50.0},
    {"Regione": "S", "Anno": 2025, "Clienti": 7, "Ricavi": 70.0},
]
COLS = [{"name": "Regione", "type": "string"}, {"name": "Anno", "type": "int"}, {"name": "Clienti", "type": "int"},
        {"name": "Ricavi", "type": "float"}]


@pytest.fixture(params=[None, False], ids=["columns", "interpreter"])
def engine(request, monkeypatch):
    """The report engine in DuckDB, and the interpreter's way."""
    monkeypatch.setattr(frames, "COLUMNS", request.param)
    return request.param


def small(attrs=("Regione", "Anno"), many=(), name="m") -> dict:
    """A dataset of a model with rows of its own: Clienti is a distinct count (never added), Ricavi adds up."""
    fields = [{"name": a, "type": "int" if a == "Anno" else "string",
               "model": {"role": "attribute", **({"many": True} if a in many else {})}} for a in attrs]
    fields += [{"name": "Clienti", "type": "int", "model": {"role": "measure", "reagg": None}},
               {"name": "Ricavi", "type": "float", "model": {"role": "measure", "reagg": "sum"}}]
    return {"name": name, "source": {"kind": "semantic_model", "model_id": 1, "attributes": list(attrs),
                                     "measures": ["Clienti", "Ricavi"]}, "fields": fields, "calculated": []}


def go(defn: dict, rows=ROWS) -> dict:
    specs = {d["name"]: {"rows": rows, "columns": COLS} for d in defn["datasets"]}
    return tiles.compute(defn, specs)["tiles"]


def chart(kind="bar", category="[Regione]", split="[Anno]", value="MAX([Clienti])", **opts) -> dict:
    return {"id": "c", "type": "chart", "dataset": "m", "kind": kind, "category": category, "split_by": split,
            "series": [{"value": value}], "options": opts}


def stops(defn: dict, rows=ROWS) -> bool:
    """The run stops the tile `t`/`c`/`k` with not_additive."""
    return all(t.get("code") == "not_additive" for t in go(defn, rows).values())


# 1. the net reads what the model says now, not what the definition kept
def test_a_measure_the_model_now_computes_as_a_ratio_is_stopped_whatever_the_definition_says(world):
    ask = question(ATTRIBUTES, ["Ricavi"])
    payload = world.payload(ask)
    payload["model"] = {**payload["model"], "measures": [
        {**m, "expression": "SUM([sales.amount]) / SUM([sales.qty])"} if m["name"] == "Ricavi" else m
        for m in payload["model"]["measures"]]}
    from app.reports import data as rdata
    assert rdata.live_classes(payload)["Ricavi"]["reagg"] is None
    assert rdata.live_classes(world.payload(ask))["Ricavi"]["reagg"] == "sum"
    # the definition was saved when it was a sum
    defn = report([dataset(world, "m", ATTRIBUTES, ["Ricavi"])], [kpi("k", "SUM([Ricavi])")])
    assert rd.check(defn) == []
    assert run(world, defn, {"m": (ATTRIBUTES, ["Ricavi"])})["k"].get("value") is not None
    got = tiles.compute(defn, {"m": {"semantic": payload}})["tiles"]["k"]
    assert got["code"] == "not_additive" and "«Ricavi»" in got["error"]


def test_the_live_class_of_a_bridge_is_an_attribute_beyond_it():
    d = rd.load(report([small()], [])).datasets[0]
    cols = rd.model_columns(d, {"Anno": {"role": "attribute", "many": True, "reagg": None},
                                "Clienti": {"role": "measure", "reagg": "sum"},
                                "Ricavi": {"role": "measure", "reagg": "min"}})
    assert cols["Anno"].many and cols["Clienti"].reagg is None  # saved None stays, a different class is no class
    assert cols["Ricavi"].reagg is None


# 2. RUNNING in a group's total or label goes over the groups around it
def test_a_running_total_in_a_footer_is_across_sibling_groups(engine):
    t = {"id": "t", "type": "table", "dataset": "m", "groups": [{"by": "[Regione]", "footer": False}, {"by": "[Anno]"}],
         "columns": [{"header": "c", "value": "[Clienti]", "total": "RUNNING(SUM([Clienti]))"}], "detail": False}
    defn = report([small()], [t])
    [p] = rd.check(defn)
    assert p.code == "not_additive" and p.field == "columns[0].total"
    assert go(defn)["t"]["code"] == "not_additive"
    # the same over detail rows of a group that is one row is allowed
    ok = {**t, "columns": [{"header": "c", "value": "RUNNING(SUM([Clienti]))"}], "detail": True}
    assert rd.check(report([small()], [ok])) == []


def test_a_running_total_of_an_attribute_beyond_a_bridge_is_refused(engine):
    t = {"id": "t", "type": "table", "dataset": "m", "groups": [{"by": "[Anno]"}], "detail": False,
         "columns": [{"header": "x", "value": "[Regione]", "total": "RUNNING(SUM([Ricavi]))"}]}
    assert rd.check(report([small(many=("Anno",))], [t]))  # across the years
    assert go(report([small(many=("Anno",))], [t]))["t"]["code"] == "not_additive"


# 3. a waterfall's total, the shares of a pie
@pytest.mark.parametrize("kind", ["waterfall", "pie", "donut"])
def test_the_implicit_total_of_a_chart_is_a_total(kind, engine):
    one = small(attrs=("Regione",))
    rows = [{"Regione": "N", "Anno": 0, "Clienti": 10, "Ricavi": 1.0}, {"Regione": "S", "Anno": 0, "Clienti": 7, "Ricavi": 1.0}]
    bad = report([one], [chart(kind, split=None)])
    assert [p.code for p in rd.check(bad)] == ["not_additive"]
    assert go(bad, rows)["c"]["code"] == "not_additive"
    good = report([one], [chart(kind, split=None, value="MAX([Ricavi])")])
    assert rd.check(good) == []
    assert "code" not in go(good, rows)["c"]
    # the shares of the categories of an attribute beyond a bridge overlap
    bridge = report([small(attrs=("Regione",), many=("Regione",))], [chart(kind, split=None, value="SUM([Ricavi])")])
    assert [p.code for p in rd.check(bridge)] == ["not_additive"]


# 4. many-to-many: a PERCENT's denominator, the «Other» of top, a LOOKUP
def test_the_denominator_of_a_percent_is_checked(engine):
    bridge = small(many=("Anno",))
    c = chart(category="[Anno]", split="[Regione]", value="PERCENT(SUM([Ricavi]))")
    assert [p.code for p in rd.check(report([bridge], [c]))] == ["not_additive"]
    assert go(report([bridge], [c]))["c"]["code"] == "not_additive"
    # by every attribute: the numerator is a cell, the denominator is the dataset: the ratio of a measure that adds up
    flat = report([small()], [chart(value="PERCENT(SUM([Ricavi]))")])
    assert rd.check(flat) == []
    t = {"id": "t", "type": "table", "dataset": "m", "groups": [{"by": "[Regione]"}, {"by": "[Anno]"}],
         "columns": [{"header": "c", "value": "[Clienti]", "total": "PERCENT(MAX([Clienti]))"}]}
    assert rd.check(report([small()], [t]))  # a total of a level over its parent's rows


def test_the_other_of_top_unites_categories(engine):
    c = chart(category="[Anno]", split=None, value="SUM([Ricavi])", top=1)
    bridge = report([small(many=("Anno",))], [c])
    assert [p.code for p in rd.check(bridge)] == ["not_additive"]
    assert go(bridge)["c"]["code"] == "not_additive"
    ratio = report([small()], [chart(category="[Regione]", split="[Anno]", value="MAX([Clienti])", top=1)])
    assert [p.code for p in rd.check(ratio)] == ["not_additive"]  # at save, not only at run
    assert go(ratio)["c"]["code"] == "not_additive"


def test_a_lookup_result_is_worked_out_on_the_rows_of_its_key(engine):
    t = {"id": "t", "type": "table", "dataset": "m", "groups": [{"by": "[Regione]"}, {"by": "[Anno]"}],
         "columns": [{"header": "x", "value": "LOOKUP([Regione], [Regione], SUM([Clienti]))"}]}
    defn = report([small()], [t])
    assert [p.code for p in rd.check(defn)] == ["not_additive"]
    assert go(defn)["t"]["code"] == "not_additive"
    # a key that is every attribute is one row
    one = {**t, "groups": [{"by": "[Anno]"}], "columns": [{"header": "x", "value": "LOOKUP([Anno], [Anno], SUM([Ricavi]))"}]}
    assert rd.check(report([small(attrs=("Anno",))], [one])) == []
    many = {**t, "columns": [{"header": "x", "value": "LOOKUP([Regione], [Regione], SUM([Ricavi]))"}]}
    assert rd.check(report([small(many=("Anno",))], [many]))  # the key leaves the bridge out of the rows


def test_a_group_that_holds_two_values_of_a_bridge_attribute_is_stopped_for_any_measure(engine):
    # the definition forgot what is beyond the bridge: the rows tell it
    d = small(many=())
    d["fields"][1]["model"]["many"] = False
    k = kpi("k", "SUM([Ricavi])")
    live = small(many=("Anno",))
    assert rd.check(report([d], [k])) == []
    from app.reports import data as rdata
    ds = rdata.dataset_from("m", {c["name"]: c["type"] for c in COLS}, [dict(r) for r in ROWS], ZoneInfo("UTC"))
    ds.model_classes = {"Anno": {"role": "attribute", "many": True, "reagg": None},
                        "Ricavi": {"role": "measure", "reagg": "sum", "many": False}}
    with pytest.raises(ReportError) as e:
        from app.reports import model as rmodel
        from app.reports import expressions as ex
        from app.reports import formats
        loc = formats.locale("en")
        ctx = ex.Context(loc=loc, now=__import__("datetime").datetime(2026, 1, 1))
        defn = rd.load(report([live], [kpi("k", "SUM([Ricavi])")]))
        defn.datasets[0].fields[1].model = {"role": "attribute"}  # what was saved
        rmodel.build(defn, {"m": ds}, {}, ctx)
    assert getattr(e.value, "code", "") == "not_additive"


# 5. refused at save, not only at run
def test_an_xy_chart_works_its_series_out_on_every_row():
    xy = {"id": "c", "type": "chart", "dataset": "m", "kind": "xy", "category": "[Anno]",
          "series": [{"value": "[Clienti] / MAX([Clienti])", "as": "line"}]}
    assert [p.code for p in rd.check(report([small(attrs=("Anno",))], [xy]))] == ["not_additive"]
    ok = {**xy, "series": [{"value": "[Ricavi] / SUM([Ricavi])", "as": "line"}]}
    assert rd.check(report([small(attrs=("Anno",))], [ok])) == []


# 6. the interpreter's way
def test_the_interpreter_has_the_net_too(monkeypatch):
    monkeypatch.setattr(frames, "COLUMNS", False)
    stale = small(attrs=())
    stale["fields"] = [{"name": "Regione", "type": "string"}, {"name": "Anno", "type": "int"}, *stale["fields"]]
    defn = report([stale], [kpi("k", "SUM([Clienti])"), kpi("ok", "COUNT()")])
    got = go(defn)
    assert got["k"]["code"] == "not_additive" and "error" not in got["ok"]
    for value in ("SUM(IF(ROWNUMBER() > 0, [Clienti], 0))",):  # an element only the interpreter works out
        assert go(report([stale], [kpi("k", value)]))["k"]["code"] == "not_additive"


# 7. what is not refused
def test_a_total_that_is_never_shown_is_not_checked():
    t = {"id": "t", "type": "table", "dataset": "m", "groups": [{"by": "[Regione]", "footer": False},
                                                                {"by": "[Anno]", "footer": False}],
         "columns": [{"header": "x", "value": "[Clienti]", "total": "MAX([Clienti])"}]}
    assert rd.check(report([small()], [t])) == []
    assert rd.check(report([small()], [{**t, "grand_total": True}]))  # a grand total is shown


def test_a_calculated_alias_of_an_attribute_keys_a_group_as_it_does():
    d = small()
    d["calculated"] = [{"name": "Anno2", "expr": "[Anno]"}]
    t = {"id": "t", "type": "table", "dataset": "m", "groups": [{"by": "[Regione]", "footer": False}, {"by": "[Anno2]"}],
         "columns": [{"header": "x", "value": "MAX([Clienti])"}]}
    assert rd.check(report([d], [t])) == []


def test_the_rest_stays_refused():
    assert rd.check(report([small()], [kpi("k", "SUMIF([Clienti] > 6, [Ricavi])")]))
    t = {"id": "t", "type": "table", "dataset": "m", "groups": [{"by": "[Regione]"}], "detail": False,
         "columns": [{"header": "x", "value": "[Regione]", "total": "MAX([Ricavi])"}]}
    assert rd.check(report([small(many=("Anno",))], [t]))


# the engine's failure for a reader who does not read every table
def test_an_engine_failure_is_said_in_general_words_to_a_restricted_reader(monkeypatch):
    from app.engine.exceptions import EngineError

    def boom(*a, **k):
        raise EngineError('column "secret_col" of table "hr.salaries" not found')

    monkeypatch.setattr(service, "query_frame", boom)
    with pytest.raises(ReportError) as plain:
        rdata.read_semantic("m", {"model": {}}, 100)
    assert "secret_col" in plain.value.message
    with pytest.raises(ReportError) as hidden:
        rdata.read_semantic("m", {"model": {}}, 100, restricted=True)
    assert "secret_col" not in hidden.value.message and "hr.salaries" not in hidden.value.message
    assert rdata.ENGINE_GENERIC in hidden.value.message
    with pytest.raises(ReportError) as via:
        rdata.read_dataset("m", {"semantic": {"model": {}}, "restricted": True}, 100, ZoneInfo("UTC"))
    assert "secret_col" not in via.value.message


# ── a measure that does not add up, written bare, is its first row's: the same refusal as for an aggregate ──
@pytest.fixture(params=[False, None], ids=["interpreter", "columns"])
def either(request, monkeypatch):
    monkeypatch.setattr(frames, "COLUMNS", request.param)
    return request.param


def test_a_bare_ratio_is_stopped_at_run_where_rows_are_reduced_to_one(world, either):
    stale = dataset(world, "m", [], ["Clienti"])  # says one row; the data has many
    stale["fields"] = [{"name": "Regione", "type": "string"}, *stale["fields"]]
    bar = {"id": "c", "type": "chart", "dataset": "m", "kind": "column", "category": "[Regione]", "series": [{"value": "[Clienti]"}]}
    text = {"id": "x", "type": "text", "dataset": "m", "value": "=[Clienti]"}
    defn = report([stale], [kpi("k", "[Clienti]"), bar, text, kpi("ok", "COUNT()")])
    assert rd.check(defn) == []
    got = run(world, defn, {"m": (ATTRIBUTES, ["Clienti"])})
    for tile in ("k", "c"):
        assert got[tile]["code"] == "not_additive" and "«Clienti»" in got[tile]["error"], tile
    assert "error" not in got["ok"]


def test_a_bare_ratio_that_is_one_row_of_its_dataset_is_the_models_own(world, either):
    defn = report([dataset(world, "m", [], ["Clienti"])], [kpi("k", "[Clienti]")])
    assert rd.check(defn) == []
    got = run(world, defn, {"m": ([], ["Clienti"])})
    assert got["k"]["value"] == world.rows(question([], ["Clienti"]))[0]["Clienti"]


def test_a_bare_ratio_is_refused_at_save_where_the_check_says_so(world):
    for item in (kpi("k", "[Clienti]"), {"id": "x", "type": "text", "dataset": "m", "value": "=[Clienti]"},
                 table("t", ["[Regione]"], [{"header": "h", "value": "[Regione]", "total": "[Clienti]"}], grand_total=True)):
        [problem] = rd.check(report([dataset(world, "m", ATTRIBUTES, ["Clienti"])], [item]))
        assert problem.code == "not_additive" and "«Clienti»" in problem.message
    # a LOOKUP of a key that is not the grain gives the first row of the many
    look = table("t", ["[Regione]"], [{"header": "h", "value": "LOOKUP([Regione], [Regione], [Clienti])"}])
    [problem] = rd.check(report([dataset(world, "m", ATTRIBUTES, ["Clienti"])], [look]))
    assert problem.code == "not_additive"


def test_the_run_stops_a_bare_ratio_in_a_label_a_visible_and_a_target_as_the_check_does(world, either):
    stale = dataset(world, "m", [], ["Clienti"])
    stale["fields"] = [{"name": "Regione", "type": "string"}, *stale["fields"]]
    label = table("t", ["[Regione]"], [{"header": "h", "value": "[Regione]"}])
    label["groups"][0]["label"] = "[Regione] & FORMAT([Clienti], \"0\")"
    hidden = {**kpi("v", "COUNT()"), "visible": "[Clienti] > 0"}
    target = {"id": "g", "type": "chart", "dataset": "m", "kind": "gauge", "series": [{"value": "COUNT()"}], "options": {"target": "[Clienti]"}}
    defn = report([stale], [label, hidden, target, kpi("ok", "COUNT()")])
    got = run(world, defn, {"m": (ATTRIBUTES, ["Clienti"])})
    for tile in ("t", "v", "g"):
        assert got[tile]["code"] == "not_additive" and "«Clienti»" in got[tile]["error"], (tile, got[tile])
    assert "error" not in got["ok"]
    # each says the same where the check does, at its own field
    fields = {p.item: p.field for p in rd.check(report([dataset(world, "m", ATTRIBUTES, ["Clienti"])], [label, hidden, target]))
              if p.code == "not_additive"}
    assert fields == {"t": "groups[0].label", "v": "visible", "g": "options.target"}


def test_a_scatter_reads_its_rows_one_by_one_and_is_not_refused_for_a_bare_series(world):
    scatter = {"id": "s", "type": "chart", "dataset": "m", "kind": "scatter", "category": "[Ricavi]", "series": [{"value": "[Clienti]"}]}
    assert rd.check(report([dataset(world, "m", ATTRIBUTES, ["Ricavi", "Clienti"])], [scatter])) == []
    column = {**scatter, "kind": "column", "category": "[Regione]"}
    assert [p.code for p in rd.check(report([dataset(world, "m", ATTRIBUTES, ["Ricavi", "Clienti"])], [column]))] == ["not_additive"]
