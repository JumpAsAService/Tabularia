"""The format of a model's column as a report may write it (app/semantic/service.py `report_format`): at most 64 characters and a
pattern the reports read; otherwise none, so that a tile made from the column is never refused nor fails at the render."""
from __future__ import annotations

import pytest

from app.semantic.service import report_format


@pytest.mark.parametrize("pattern", ["#,##0", "#,##0.00 €", '0.0"%"', "0%", "d MMM yyyy", "General", "0" * 64])
def test_a_pattern_the_reports_read_is_kept(pattern):
    assert report_format(pattern) == pattern


@pytest.mark.parametrize("pattern", [None, "", "0" * 65, "abc", "yyyy 'open", "0;0;0;0"])
def test_the_others_are_left_out(pattern):
    assert report_format(pattern) is None
