"""The count of a dataset from a semantic model (docs/specs/semantic-model-consumers.md, «The designers»): what the designer's
dialog shows beside the columns: the rows, counted up to the cap a dataset reads under, and the first of them."""
from __future__ import annotations

import json

import pytest

from app.reports import count as rcount
from app.reports.errors import ReportError
from app.semantic import service
from tests import semantic_fixtures as F
from tests.test_reports_model_additive import ATTRIBUTES, question


@pytest.fixture
def world(storage, monkeypatch):
    w = F.World(storage, model_json=F.model())
    monkeypatch.setattr(service, "default_engines", w.engines)
    return w


def spec(w, attributes, measures, **extra):
    return {"semantic": w.payload(question(attributes, measures)), **extra}


def test_the_rows_are_counted_and_the_first_of_them_shown(world):
    got = rcount.count(spec(world, ATTRIBUTES, ["Ricavi"]), 1000)
    rows = world.rows(question(ATTRIBUTES, ["Ricavi"]))
    assert got["rows"] == len(rows) and got["over"] is False and got["max_rows"] == 1000
    assert len(got["preview"]) == min(len(rows), rcount.PREVIEW_ROWS)
    assert set(got["preview"][0]) == {"Regione", "Data ordine.year", "Ricavi"}
    json.dumps(got)  # what goes back to the gateway holds nothing JSON cannot


def test_more_rows_than_the_cap_are_said_and_not_counted_past_it(world):
    rows = world.rows(question(ATTRIBUTES, ["Ricavi"]))
    assert len(rows) > 3
    got = rcount.count(spec(world, ATTRIBUTES, ["Ricavi"]), 3)
    assert got["rows"] == 3 and got["over"] is True and got["max_rows"] == 3 and len(got["preview"]) == 3


def test_a_name_that_is_gone_is_said_in_the_models_words(world):
    with pytest.raises(ReportError) as e:
        rcount.count(spec(world, ["Regione"], ["Ricavi netti"]), 1000)
    assert "Ricavi netti" in str(e.value)


def test_what_a_preview_shows_is_plain_values_a_decimal_a_date_a_missing_number():
    from datetime import date, datetime, time
    from decimal import Decimal

    j = rcount._jsonable
    assert j(Decimal("1.50")) == 1.5 and j(Decimal("NaN")) is None and j(Decimal("Infinity")) is None
    assert j(float("nan")) is None and j(float("inf")) is None and j(2.5) == 2.5
    assert j(date(2026, 12, 1)) == "2026-12-01" and j(datetime(2026, 12, 1, 8, 30)) == "2026-12-01T08:30:00" and j(time(8, 30)) == "08:30:00"
    assert j(None) is None and j(True) is True and j("x") == "x" and j(7) == 7
    assert j({"a": 1}) == "{'a': 1}"  # anything else is its text, never a value JSON cannot hold


def test_the_count_never_reads_a_frame_of_cap_plus_one_rows_to_count_them(world, monkeypatch):
    def forbidden(*a, **k):
        raise AssertionError("the count read the rows as a dataset reads them")

    monkeypatch.setattr(service, "query_frame", forbidden)
    got = rcount.count(spec(world, ATTRIBUTES, ["Ricavi"]), 3)
    assert got["rows"] == 3 and got["over"] is True and len(got["preview"]) == 3  # a preview is never longer than the count


def test_a_reader_who_does_not_read_every_table_is_told_nothing_of_the_engine(world, monkeypatch):
    from app.engine.exceptions import EngineError

    def failing(*a, **k):
        raise EngineError("table secret_hr.salaries is not readable")

    monkeypatch.setattr(service, "count_frame", failing)
    with pytest.raises(ReportError) as general:
        rcount.count(spec(world, ATTRIBUTES, ["Ricavi"], restricted=True), 100)
    assert "secret_hr" not in str(general.value) and "tell whoever edits the model" in str(general.value)
    with pytest.raises(ReportError) as plain:
        rcount.count(spec(world, ATTRIBUTES, ["Ricavi"]), 100)
    assert "secret_hr.salaries" in str(plain.value)


def test_a_count_over_more_than_a_preview_and_a_page_is_the_whole_of_it_up_to_a_cap_that_is_big(world):
    # the chain a count sees is the dataset's own, not the preview's: the rows are counted past the 21 a preview's chain would hold
    rows = world.rows(question(["Cliente", "Regione", "Data ordine.year"], ["Ricavi"]))
    attrs = ["Cliente", "Regione", "Data ordine.year"]
    got = rcount.count(spec(world, attrs, ["Ricavi"]), 100_000)
    assert got["rows"] == len(rows) and got["over"] is False and len(got["preview"]) == min(len(rows), rcount.PREVIEW_ROWS)
    assert got["max_rows"] == 100_000


def test_the_count_is_told_what_the_wide_table_s_copy_is_and_asks_bigquery_once(world, monkeypatch):
    seen = {"count": [], "ask": []}
    real_count = world.engine.count_rows
    real_preview = world.engine.preview

    def count_rows(source, operations, at_most, use_cache=False, **told):
        seen["count"].append(told)
        return real_count(source, operations, at_most, use_cache)

    def preview(*a, **k):
        seen["ask"].append(k.get("limit"))
        return real_preview(*a, **k)

    monkeypatch.setattr(world.engine, "count_rows", count_rows)
    monkeypatch.setattr(world.engine, "preview", preview)
    real_compile = service.compile_payload
    monkeypatch.setattr(service, "compile_payload", lambda *a, **k: {
        **real_compile(*a, **k), "hints": {"sort_keys": ["Regione"], "indexes": {"minmax": [], "bloom": []}}})
    rcount.count(spec(world, ATTRIBUTES, ["Ricavi"]), 1000)
    assert seen["count"] == [{"sort_keys": ["Regione"], "indexes": {"minmax": [], "bloom": []}}]  # the copy it was told of
    assert seen["ask"].count(rcount.PREVIEW_ROWS) == 1  # a short preview, apart from the count (whose own reads are of one row)
    # on an engine that charges for the bytes a query scans, one question: asked up to the cap, counted on what came back
    seen["count"].clear()
    seen["ask"].clear()
    monkeypatch.setattr(service.semcompile, "check_engine", lambda name: "bigquery")
    got = rcount.count(spec(world, ATTRIBUTES, ["Ricavi"]), 1000)
    assert seen["count"] == [] and seen["ask"].count(1000) == 1 and got["rows"] > 0  # the one-row reads are the compile's own
