"""The branches the additive rules added to code reports and dashboards share (definition.py, expressions.py, frames.py,
count.py): a dataset that is not from a model gives what it gave before (docs/specs/semantic-model-consumers.md, consolidation).
A column read outside an aggregate is the first row's and nothing says otherwise; no problem is found; a count is what it was."""
from __future__ import annotations

from datetime import datetime, timezone

import pytest

from app.reports import count as rcount
from app.reports import definition as rd
from app.reports import frames, tiles
from tests import report_samples as samples
from tests.test_dashboard_tiles import chart, definition, kpi, spec, table

NOW = datetime(2026, 10, 31, 12, 0, tzinfo=timezone.utc)


@pytest.fixture(params=[False, None], ids=["interpreter", "columns"])
def way(request, monkeypatch):
    monkeypatch.setattr(frames, "COLUMNS", request.param)
    return request.param


@pytest.fixture
def rows() -> list[dict]:
    return samples.orders(60)


def items(group_label: bool = False) -> list[dict]:
    t = table("t", columns=[{"header": "Region", "value": "[region]"}, {"header": "Amount", "value": "[amount]", "total": "[amount]"}],
              groups=[{"by": "[region]", "footer": True}], grand_total=True)
    if group_label:
        t["groups"][0]["label"] = "[amount]"
    return [kpi("k", "[amount]", compare="[amount]"), chart("c", series=[{"value": "[amount]"}], kind="pie"),
            kpi("m", "ROUND([amount], 2)"), t]


def test_a_bare_column_in_a_kpi_a_chart_a_total_or_a_label_is_no_problem_for_a_dataset_that_is_not_a_model():
    # the check's new branch is for the datasets of a model only: whatever a dataset of any other kind is called its columns
    d = definition(*items(group_label=True))
    assert rd.check(d, any_field=True) == []
    d["datasets"][0]["fields"] = [{"name": "amount", "type": "float", "model": {"role": "measure"}}]  # a field that says nothing of a source
    assert [p for p in rd.check(d, any_field=True) if p.code] == []


def test_a_bare_column_is_the_first_row_s_in_a_dataset_that_is_not_a_model(way, rows):
    d = definition(*items())
    got = tiles.compute(d, spec(rows), now=NOW)["tiles"]
    assert "error" not in got["k"] and "error" not in got["m"] and "error" not in got["t"] and "error" not in got["c"]
    assert got["m"]["value"] == pytest.approx(round(rows[0]["amount"], 2))


def test_a_count_of_a_dataset_that_is_not_a_model_is_what_it_was():
    assert rcount.count({"rows": [{"a": 1}, {"a": 2}]}, 5) == {"rows": 2, "over": False, "max_rows": 5}
    assert rcount.count({"rows": [{"a": i} for i in range(9)]}, 5) == {"rows": 5, "over": True, "max_rows": 5}
    # a dashboard's cap is its own only when it says so; a report's is REPORTS__MAX_ROWS
    from app.core.config import get_settings

    assert rcount.max_rows() == get_settings().reports.max_rows
    assert rcount.max_rows("report") == get_settings().reports.max_rows
    assert rcount.max_rows("dashboard") == (get_settings().dashboards.max_rows or get_settings().reports.max_rows)


def test_nothing_is_added_to_the_answer_of_a_count_that_is_not_a_model_s():
    assert set(rcount.count({"rows": [{"a": 1}]}, 5)) == {"rows", "over", "max_rows"}
