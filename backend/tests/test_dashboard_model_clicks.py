"""A click and a list on a dashboard of a semantic model (docs/specs/semantic-model-consumers.md, «Filters, parameters and
clicks»): the click is a filter of the model's question, not a cut of rows. The gateway turns it into a dataset of its own for each
tile it touches (the same question with `attribute in values` added) and says which dataset the click was judged on (`base`);
the engine reads those datasets as any other. Here the datasets are made as the gateway makes them, and the oracle is the model
asked with the same filter: a KPI of another grain is exactly that, and `PERCENT` follows the click.
"""
from __future__ import annotations

import pytest

from app.reports import render, tile_cache, tiles
from app.semantic import service
from tests import semantic_fixtures as F

MEASURES = ["Ricavi", "Righe"]


@pytest.fixture
def world(storage, monkeypatch):
    raw = F.model()
    raw["measures"] = [*raw["measures"], {"name": "Quota", "expression": 'PERCENT([Ricavi], "Regione")'}]
    w = F.World(storage, model_json=raw)
    monkeypatch.setattr(service, "default_engines", w.engines)
    return w


def dataset(name: str, attributes: list[str], measures: list[str], model_id: int = 1) -> dict:
    fields = [{"name": a, "type": "string", "model": {"role": "attribute"}} for a in attributes]
    fields += [{"name": m, "type": "float", "model": {"role": "measure", "reagg": None}} for m in measures]
    return {"name": name, "source": {"kind": "semantic_model", "model_id": model_id, "attributes": attributes, "measures": measures},
            "fields": fields, "calculated": []}


def spec(w, attributes: list[str], measures: list[str], filters=()) -> dict:
    return {"semantic": w.payload({"measures": measures, "attributes": attributes, "filters": list(filters),
                                   "sort": [{"by": a, "direction": "asc"} for a in attributes]})}


def kpi(id_: str, value: str, ds: str) -> dict:
    return {"id": id_, "type": "kpi", "dataset": ds, "value": value}


def bars(id_: str, ds: str, category: str = "[Regione]", value: str = "SUM([Ricavi])") -> dict:
    return {"id": id_, "type": "chart", "dataset": ds, "kind": "bar", "category": category, "series": [{"value": value}]}


def report(datasets: list[dict], items: list[dict]) -> dict:
    return {"v": 1, "datasets": datasets, "sections": {"body": {"items": items}}}


NORD = {"attribute": "Regione", "op": "in", "value": ["Italia"]}


def click(tile: str, *values, base: str | None = None) -> dict:
    return {"tile": tile, "values": list(values), **({"base": base} if base else {})}


def test_a_click_on_a_bar_filters_a_kpi_of_another_grain_exactly_as_the_model_asked_with_the_filter(world):
    # the bars at the grain of the region; the KPI at no grain at all; the gateway gave the KPI a dataset of its own
    defn = report([dataset("by_region", ["Regione"], MEASURES), dataset("company", [], MEASURES),
                   dataset("company_click", [], MEASURES)],
                  [bars("bars", "by_region"), kpi("revenue", "MAX([Ricavi])", "company_click"), kpi("rows", "MAX([Righe])", "company_click")])
    datasets = {"by_region": spec(world, ["Regione"], MEASURES), "company": spec(world, [], MEASURES),
                "company_click": spec(world, [], MEASURES, [NORD])}
    got = tiles.compute(defn, datasets, clicks=[click("bars", "Italia", base="by_region")])["tiles"]
    whole = world.rows({"measures": MEASURES, "attributes": [], "filters": [NORD]})[0]
    unfiltered = world.rows({"measures": MEASURES, "attributes": []})[0]
    assert whole["Ricavi"] != unfiltered["Ricavi"]
    assert got["revenue"]["value"] == pytest.approx(whole["Ricavi"]) and got["rows"]["value"] == whole["Righe"]
    # the tile clicked keeps its bars (all the regions) and says what is chosen
    assert len(got["bars"]["data"]["cats"]) == len(world.rows({"measures": MEASURES, "attributes": ["Regione"]}))
    assert got["bars"]["chosen"] == {"rows": ["Italia"]}


def test_percent_follows_the_click(world):
    # PERCENT is a cell's share of its region's total: asked again with the filter it is the share of what the click leaves,
    # which a cut of the rows the model had already answered could not say
    alice = [{"attribute": "Cliente", "op": "in", "value": ["Alice"]}]
    grain = ["Regione", "Cliente"]
    defn = report([dataset("by_client", grain, ["Ricavi", "Quota"]), dataset("by_client_click", grain, ["Ricavi", "Quota"])],
                  [bars("bars", "by_client", category="[Cliente]"),
                   # a ratio is read bare only where each group is one row of its dataset: by region and client
                   {**bars("share", "by_client_click", category="[Cliente]"), "split_by": "[Regione]", "series": [{"value": "[Quota]"}]}])
    datasets = {"by_client": spec(world, grain, ["Ricavi", "Quota"]), "by_client_click": spec(world, grain, ["Ricavi", "Quota"], alice)}
    got = tiles.compute(defn, datasets, clicks=[click("bars", "Alice", base="by_client")])["tiles"]
    asked = {"measures": ["Ricavi", "Quota"], "attributes": grain}
    with_the_filter = world.rows({**asked, "filters": alice})
    assert "error" not in got["share"], got["share"]
    shown = [v for s in got["share"]["data"]["series"] for v in s["values"] if v is not None]
    assert len(with_the_filter) == 1 and shown == [pytest.approx(with_the_filter[0]["Quota"])]
    before = next(r for r in world.rows(asked) if r["Cliente"] == "Alice")
    assert before["Quota"] != pytest.approx(shown[0])  # the click changed it


def test_a_click_is_judged_on_the_dataset_it_was_made_on_not_on_what_another_click_left(world):
    # two clicked tiles: each reads the other's dataset (the model asked with the other's filter), and what it says is chosen
    # is judged on its own, whole
    defn = report([dataset("by_region", ["Regione"], MEASURES), dataset("by_region_a", ["Regione"], MEASURES),
                   dataset("by_client", ["Cliente"], MEASURES), dataset("by_client_b", ["Cliente"], MEASURES)],
                  [bars("a", "by_region_a"), bars("b", "by_client_b", category="[Cliente]")])
    only_alice = [{"attribute": "Cliente", "op": "in", "value": ["Alice"]}]
    datasets = {"by_region": spec(world, ["Regione"], MEASURES), "by_region_a": spec(world, ["Regione"], MEASURES, only_alice),
                "by_client": spec(world, ["Cliente"], MEASURES), "by_client_b": spec(world, ["Cliente"], MEASURES, [NORD])}
    got = tiles.compute(defn, datasets, clicks=[click("a", "Francia", base="by_region"), click("b", "Alice", base="by_client")])["tiles"]
    # Francia is no region of Alice's rows, and the click on it is still chosen: it is judged on the whole dataset
    assert got["a"]["chosen"] == {"rows": ["Francia"]}
    assert got["b"]["chosen"] == {"rows": ["Alice"]}


def test_a_value_that_is_gone_is_dropped_from_what_is_chosen(world):
    defn = report([dataset("by_region", ["Regione"], MEASURES), dataset("company_click", [], MEASURES)],
                  [bars("bars", "by_region"), kpi("k", "MAX([Righe])", "company_click")])
    datasets = {"by_region": spec(world, ["Regione"], MEASURES), "company_click": spec(world, [], MEASURES, [NORD])}
    got = tiles.compute(defn, datasets, clicks=[click("bars", "Italia", "Atlantide", base="by_region")])["tiles"]
    assert got["bars"]["chosen"] == {"rows": ["Italia"]}


def test_a_tile_that_reads_the_base_of_a_click_needs_it_read(world):
    # the clicked tile reads a dataset of its own (another click narrows it) and is judged on the base: the base is read too
    defn = report([dataset("by_region", ["Regione"], MEASURES), dataset("by_region_x", ["Regione"], MEASURES)], [bars("a", "by_region_x")])
    asked = tiles.Asked.of(__import__("app.reports.definition", fromlist=["load"]).load(defn), None, [click("a", "Italia", base="by_region")], {})
    assert asked.needs["a"] == ["by_region_x", "by_region"]
    assert asked.usable[0].dataset == "by_region"
    # a base the definition does not have is nobody's word: the tile's own dataset is it
    odd = tiles.Asked.of(__import__("app.reports.definition", fromlist=["load"]).load(defn), None, [click("a", "Italia", base="nope")], {})
    assert odd.usable[0].dataset == "by_region_x"


# ── the list of a parameter, from an attribute of a model ─────────────────────
def test_the_choices_of_a_parameter_are_the_distinct_values_of_an_attribute_and_no_measure_is_asked(world, monkeypatch):
    asked: list[dict] = []
    real = service.query_frame

    def spy(payload, cap, seconds, engines=None):
        asked.append(payload["question"])
        return real(payload, cap, seconds, engines)

    monkeypatch.setattr(service, "query_frame", spy)
    defn = report([dataset("regions", ["Regione", "Cliente"], MEASURES)], [])
    out = render.choices(defn, "regions", {"regions": spec(world, ["Regione", "Cliente"], MEASURES)}, {}, "[Regione]")
    want = [r["Regione"] for r in world.rows({"measures": [], "attributes": ["Regione"], "sort": [{"by": "Regione", "direction": "asc"}]}) if r["Regione"]]
    assert [c["value"] for c in out["choices"]] == want and want
    assert len(asked) == 1 and asked[0]["measures"] == [] and asked[0]["attributes"] == ["Regione"]  # the list read nothing else


def test_the_list_follows_the_rows_the_reader_may_see_and_not_the_filter_it_fills(world):
    # the gateway reads the list's dataset without the filter the parameter fills (the same rule as any dataset); the engine
    # answers with what the question it was given allows: a question with Italia only gives that list
    defn = report([dataset("regions", ["Regione"], MEASURES)], [])
    only = {"regions": spec(world, ["Regione"], MEASURES, [NORD])}
    assert [c["value"] for c in render.choices(defn, "regions", only, {}, "[Regione]")["choices"]] == ["Italia"]


def test_a_list_made_of_an_expression_reads_the_dataset_whole(world):
    defn = report([dataset("regions", ["Regione"], MEASURES)], [])
    out = render.choices(defn, "regions", {"regions": spec(world, ["Regione"], MEASURES)}, {}, 'UPPER([Regione])')
    assert [c["value"] for c in out["choices"]] == sorted({r["Regione"].upper() for r in world.rows({"measures": [], "attributes": ["Regione"]}) if r["Regione"]})


def test_the_cache_key_of_a_variant_holds_its_filter_and_nobody(world):
    base, filtered = spec(world, [], MEASURES), spec(world, [], MEASURES, [NORD])
    assert tile_cache.rows_hash(base, 1000) != tile_cache.rows_hash(filtered, 1000)
    assert tile_cache.rows_hash(filtered, 1000) == tile_cache.rows_hash(spec(world, [], MEASURES, [NORD]), 1000)


# ── from the gateway to the engine ───────────────────────────────────────────
def test_what_the_gateway_writes_of_a_click_is_loaded_and_computed_by_the_engine(world):
    """The definition and the clicks the gateway's plan writes (gateway-go/internal/dashboards/model_clicks_test.go keeps them in
    this fixture): the engine loads them, every dataset has its name once, and the tiles are those of the model asked with each
    click's filter."""
    import json
    from pathlib import Path

    from app.reports import definition as rd

    given = json.loads((Path(__file__).parent / "fixtures" / "dashboard_model_click.json").read_text())
    defn, clicks, variants = given["definition"], given["clicks"], given["variants"]
    names = [d["name"] for d in defn["datasets"]]
    assert len(names) == len(set(names)) and {"by_region", "company"} <= set(names) and len(variants) == 3
    rd.load(defn)  # loads: two datasets are never called alike, each has a source

    def spec_of(d: dict) -> dict:
        s = d["source"]
        filters = variants[d["name"]]["filters"] if d["name"] in variants else []
        return spec(world, s.get("attributes", []), s["measures"], filters)

    got = tiles.compute(defn, {d["name"]: spec_of(d) for d in defn["datasets"]}, clicks=clicks)["tiles"]
    assert all("error" not in t for t in got.values()), got
    italia = {"attribute": "Regione", "op": "in", "value": ["Italia"]}
    year = {"attribute": "Data ordine.year", "op": "in", "value": [2024]}
    francia = {"attribute": "Regione", "op": "in", "value": ["Francia"]}
    # the KPI of the company reads what both clicks leave: the model asked with both filters, and the grain is the company's
    both = world.rows({"measures": ["Ricavi"], "attributes": [], "filters": [italia, year, francia]})
    assert got["kpi"]["value"] == pytest.approx(both[0]["Ricavi"] or 0) if both else got["kpi"]["value"] in (None, 0)
    # each clicked tile says what it chose, judged on the dataset the click was made on
    assert got["bars"]["chosen"] == {"rows": [["Italia", 2024]]}
    assert got["table"]["chosen"] == {"rows": ["Francia"]}


# ── the context functions follow the click ───────────────────────────────────
def test_total_and_unfiltered_follow_the_click_as_the_model_asked_with_the_filter(storage, monkeypatch):
    raw = F.model()
    raw["measures"] = [*raw["measures"], {"name": "Totale", "expression": "TOTAL([Ricavi])"},
                       {"name": "Senza filtri", "expression": "UNFILTERED([Ricavi])"},
                       {"name": "Senza filtro regione", "expression": 'UNFILTERED([Ricavi], "Regione")'}]
    w = F.World(storage, model_json=raw)
    monkeypatch.setattr(service, "default_engines", w.engines)
    measures = ["Totale", "Senza filtri", "Senza filtro regione"]
    click_filter = [{"attribute": "Regione", "op": "in", "value": ["Italia"]}]
    defn = report([dataset("by_region", ["Regione"], ["Ricavi"]), dataset("company_click", [], measures)],
                  [bars("bars", "by_region"), kpi("total", "[Totale]", "company_click"), kpi("free", "[Senza filtri]", "company_click"),
                   kpi("free_region", "[Senza filtro regione]", "company_click")])
    datasets = {"by_region": spec(w, ["Regione"], ["Ricavi"]), "company_click": spec(w, [], measures, click_filter)}
    got = tiles.compute(defn, datasets, clicks=[click("bars", "Italia", base="by_region")])["tiles"]
    asked = {"attributes": [], "measures": measures}
    with_click = w.rows({**asked, "filters": click_filter})[0]
    whole = w.rows({"measures": ["Ricavi"], "attributes": []})[0]["Ricavi"]
    italy = next(r for r in w.rows({"measures": ["Ricavi"], "attributes": ["Regione"]}) if r["Regione"] == "Italia")["Ricavi"]
    assert all("error" not in t for t in got.values()), got
    # TOTAL is the total of what the click leaves; UNFILTERED takes the click off, as it takes every ordinary filter off,
    assert got["total"]["value"] == pytest.approx(with_click["Totale"]) == pytest.approx(italy)
    assert got["free"]["value"] == pytest.approx(with_click["Senza filtri"]) == pytest.approx(whole)
    # naming the attribute of the click takes that filter off: the whole, as the model's own answer says
    assert got["free_region"]["value"] == pytest.approx(with_click["Senza filtro regione"]) == pytest.approx(whole)
    assert whole != pytest.approx(italy)


# ── the rows of whoever looks ────────────────────────────────────────────────
def asked_as(w, login: str, question: dict) -> dict:
    return {"semantic": w.payload(question, asker={"login": login, "email": login, "groups": []}, permissions=w.permissions)}


def test_the_list_of_a_parameter_is_the_values_the_reader_may_see(storage, monkeypatch):
    from tests.test_semantic_compile import ruled

    w = ruled(storage, "Regione")
    monkeypatch.setattr(service, "default_engines", w.engines)
    defn = report([dataset("regions", ["Regione"], MEASURES)], [])
    question = {"measures": MEASURES, "attributes": ["Regione"], "filters": [], "sort": []}

    def listed(login):
        return [c["value"] for c in render.choices(defn, "regions", {"regions": asked_as(w, login, question)}, {}, "[Regione]")["choices"]]

    assert listed("alice") == ["Francia", "Italia"]
    assert listed("carol") == ["Italia"]
    assert listed("eu") == ["Francia"]  # Germania has no sales: a value is a row of the answer
    assert listed("boss") == ["Francia", "Italia"]
    assert listed("stranger") == []


def test_two_readers_with_other_rules_who_make_the_same_click_read_their_own_rows_and_share_nothing(storage, monkeypatch):
    from tests.test_semantic_compile import ruled

    w = ruled(storage, "Regione")
    monkeypatch.setattr(service, "default_engines", w.engines)
    italy = [{"attribute": "Regione", "op": "in", "value": ["Italia"]}]
    defn = report([dataset("by_region", ["Regione"], MEASURES), dataset("company_click", [], MEASURES)],
                  [bars("bars", "by_region"), kpi("rows", "MAX([Righe])", "company_click")])
    seen: dict[str, dict] = {}
    for login in ("alice", "carol", "eu", "alice_twin"):
        who = "alice" if login == "alice_twin" else login
        datasets = {"by_region": asked_as(w, who, {"measures": MEASURES, "attributes": ["Regione"]}),
                    "company_click": asked_as(w, who, {"measures": MEASURES, "attributes": [], "filters": italy})}
        got = tiles.compute(defn, datasets, clicks=[click("bars", "Italia", base="by_region")])["tiles"]
        want = w.rows({"measures": MEASURES, "attributes": [], "filters": italy}, asker={"login": who, "email": who, "groups": []},
                      permissions=w.permissions)
        # the rows of each, exactly as the model asked as that person with the click
        assert "error" not in got["rows"], got["rows"]
        assert got["rows"]["value"] == (want[0]["Righe"] if want else None) or (not want and got["rows"]["value"] in (None, 0))
        seen[login] = {"hash": tile_cache.rows_hash(datasets["company_click"], 1000), "value": got["rows"]["value"]}
    # whoever sees Italia sees Italia's rows; eu sees none of them, and says so rather than showing another's
    assert seen["alice"]["value"] == seen["carol"]["value"] and seen["alice"]["value"]
    assert not seen["eu"]["value"]
    # the rows are named by what is computed: alice's twin shares hers, carol's rules (another set of values) and eu's do not
    assert seen["alice"]["hash"] == seen["alice_twin"]["hash"]
    assert len({seen[k]["hash"] for k in ("alice", "carol", "eu")}) == 3
