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
