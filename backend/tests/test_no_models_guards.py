"""What a dashboard or a report over plain datasets never does because of the models: a dataset that is not a model's is not
checked for additivity whatever a `model` on its fields says, and the clicks between tiles of different datasets ask what they
asked in release 1.5.3 (a dataset per tile, the clicked tile's own dataset judging its values)."""
from __future__ import annotations

from datetime import datetime, timezone

import pytest

from app.reports import definition as rd
from app.reports import frames, tiles
from tests import report_samples as samples
from tests.golden_no_models import TARGET_COLUMNS, TARGETS, dashboard_definition

NOW = datetime(2026, 10, 31, 12, 0, tzinfo=timezone.utc)


def injected(kind: str) -> dict:
    """A dataset of `kind` with fields that carry a `model` as the gateway writes it for a model's dataset."""
    return {"name": "orders", "source": {"kind": kind, "sql": "SELECT 1", "datasource_id": 1},
            "fields": [{"name": "region", "type": "String", "model": {"role": "attribute", "many": True}},
                       {"name": "amount", "type": "Float64", "model": {"role": "measure", "reagg": None}},
                       {"name": "qty", "type": "Int64", "model": {"role": "measure", "reagg": "sum"}}]}


def report(kind: str) -> dict:
    items = [{"id": "k", "type": "kpi", "dataset": "orders", "x": 0, "y": 0, "w": 100, "h": 10, "value": "SUM([amount])"},
             {"id": "avg", "type": "kpi", "dataset": "orders", "x": 0, "y": 11, "w": 100, "h": 10, "value": "AVG([amount]) / SUM([qty])"},
             {"id": "t", "type": "table", "dataset": "orders", "x": 0, "y": 22, "w": 100, "h": 10, "groups": [{"by": "[region]"}],
              "columns": [{"header": "a", "value": "[amount]", "total": "AVG([amount])"}], "grand_total": True}]
    return {"v": 1, "datasets": [injected(kind)], "sections": {"body": {"items": items}}}


@pytest.mark.parametrize("kind", ["datasource", "sql", "flow", "query"])
def test_a_dataset_that_is_not_a_models_is_never_not_additive_whatever_its_fields_say(kind):
    d = report(kind)
    assert [p for p in rd.check(d) if p.code == "not_additive"] == []
    loaded = rd.load(d)
    assert rd.not_additive_columns(loaded) == {} and rd.many_columns(loaded) == {} and rd.measure_columns(loaded) == {}
    assert rd.model_guards(loaded) == {}
    # even when the engine is told what a model says of the columns now
    live = {"orders": {"amount": {"role": "measure", "reagg": None}, "region": {"role": "attribute", "many": True}}}
    assert rd.not_additive_columns(loaded, live) == {} and rd.model_guards(loaded, live) == {}


def test_the_same_dataset_of_a_model_is_what_the_check_stops():
    """The control of the test above: the same fields on a dataset of a model are stopped."""
    d = report("semantic_model")
    d["datasets"][0]["source"] = {"kind": "semantic_model", "model_id": 1, "attributes": ["region"], "measures": ["amount", "qty"]}
    assert [p for p in rd.check(d) if p.code == "not_additive"]


@pytest.mark.parametrize("columns", [False, None], ids=["interpreter", "columns"])
def test_the_numbers_of_a_plain_dataset_do_not_change_with_a_model_on_its_fields(monkeypatch, columns):
    monkeypatch.setattr(frames, "COLUMNS", columns)
    rows = samples.orders(60)
    plain = {"v": 1, "locale": "en", "timezone": "UTC", "page": {"size": {"w": 2000, "h": 2000}, "margins": [0, 0, 0, 0]},
             "datasets": [{"name": "orders", "source": {"kind": "sql", "sql": "SELECT 1"}}],
             "sections": {"body": {"items": [
                 {"id": "k", "type": "kpi", "dataset": "orders", "x": 0, "y": 0, "w": 100, "h": 10, "value": "AVG([amount])"},
                 {"id": "t", "type": "table", "dataset": "orders", "x": 0, "y": 11, "w": 100, "h": 10, "groups": [{"by": "[region]"}],
                  "columns": [{"header": "a", "value": "[amount]", "total": "AVG([amount])"}], "grand_total": True}]}}}
    marked = {**plain, "datasets": [{"name": "orders", "source": {"kind": "sql", "sql": "SELECT 1"}, "fields": [
        {"name": "region", "type": "String", "model": {"role": "attribute", "many": True}},
        {"name": "amount", "type": "Float64", "model": {"role": "measure", "reagg": None}}]}]}
    data = {"orders": {"rows": rows, "columns": samples.COLUMNS}}
    a = tiles.compute(plain, data, now=NOW)["tiles"]
    b = tiles.compute(marked, data, now=NOW)["tiles"]
    assert a == b and a["k"]["value"] == pytest.approx(sum(r["amount"] for r in rows) / len(rows))


# ── clicks between datasets ─────────────────────────────────────────────────────────────────────────
def asked(*clicks, only=None):
    report = tiles._load(dashboard_definition())
    return tiles.Asked.of(report, only, list(clicks), {})


def test_a_click_on_a_tile_filters_the_tiles_of_its_own_dataset_and_asks_nothing_more_of_the_others():
    a = asked({"tile": "bars", "values": ["Sud"]})
    assert a.needs["bars"] == ["orders"] and a.needs["kpi"] == ["orders"]
    assert a.needs["targets"] == ["targets"] and a.needs["target_kpi"] == ["targets"]
    assert [(c.tile, c.dataset, c.levels, c.reads) for c in a.usable] == [("bars", "orders", ["[region]"], ["orders"])]
    report = tiles._load(dashboard_definition())
    by_id = {it.id: it for _, it in report.items()}
    # the KPI on orders is filtered by the click, the tile on targets is not, and what each needs to read is its own
    assert [c.tile for c in tiles.touching("kpi", "orders", a.needs["kpi"], a.usable)] == ["bars"]
    assert tiles.touching("target_kpi", "targets", a.needs["target_kpi"], a.usable) == []
    assert tiles.needing(report, by_id["target_kpi"], a.needs["target_kpi"], a.usable) == ["targets"]
    assert tiles.needing(report, by_id["kpi"], a.needs["kpi"], a.usable) == ["orders"]
    assert a.to_read(report) == ["orders", "targets"]


def test_clicks_on_two_datasets_each_filter_only_their_own():
    a = asked({"tile": "bars", "values": ["Sud"]}, {"tile": "targets", "values": ["Centro"]})
    report = tiles._load(dashboard_definition())
    assert sorted((c.tile, c.dataset) for c in a.usable) == [("bars", "orders"), ("targets", "targets")]
    assert [c.tile for c in tiles.touching("kpi", "orders", ["orders"], a.usable)] == ["bars"]
    assert [c.tile for c in tiles.touching("target_kpi", "targets", ["targets"], a.usable)] == ["targets"]
    assert a.to_read(report) == ["orders", "targets"]
    data = {"orders": {"rows": samples.orders(100), "columns": samples.COLUMNS}, "targets": {"rows": TARGETS, "columns": TARGET_COLUMNS}}
    both = tiles.compute(dashboard_definition(), data, clicks=[{"tile": "bars", "values": ["Sud"]}, {"tile": "targets", "values": ["Centro"]}],
                         now=NOW)["tiles"]
    only_orders = tiles.compute(dashboard_definition(), data, clicks=[{"tile": "bars", "values": ["Sud"]}], now=NOW)["tiles"]
    # the second click moves the tiles of targets and leaves the ones of orders as the first made them
    assert both["kpi"] == only_orders["kpi"] and both["target_kpi"]["value"] == 3000.0 != only_orders["target_kpi"]["value"]


def test_a_click_with_a_base_is_judged_on_that_dataset_and_one_without_on_its_tiles_own():
    """`base` is the gateway's word for a model's click (the gateway refuses it from a browser, and test_no_models_regression_test.go
    holds that): the engine believes it only when it names a dataset of the definition. A click with none, the only way a click
    comes on a dashboard with no model, is judged on the dataset its tile reads."""
    assert [c.dataset for c in asked({"tile": "bars", "values": ["Sud"]}).usable] == ["orders"]
    assert [c.dataset for c in asked({"tile": "bars", "values": ["Sud"], "base": "targets"}).usable] == ["targets"]
    assert [c.dataset for c in asked({"tile": "bars", "values": ["Sud"], "base": "nowhere"}).usable] == ["orders"]
