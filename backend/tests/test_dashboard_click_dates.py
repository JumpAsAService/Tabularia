"""The chip of a click on a date in a dashboard's PDF: the screen says «24 Dec 2025»; for a dataset of a semantic model the
document says it so too, and every other dataset prints what it always printed."""
from __future__ import annotations

from app.reports import dashboard_layout as dl
from app.reports import formats


class _Names:
    loc = formats.locale("en")

    def name(self, v):
        return self.loc.texts["blank"] if v is None else formats.display(v, None, self.loc)


def test_a_click_on_a_date_of_a_model_is_said_as_the_screen_says_it():
    assert dl._click_values(_Names(), ["2025-12-24"], True) == formats.display(__import__("datetime").date(2025, 12, 24), None, _Names.loc)
    assert "2025" in dl._click_values(_Names(), ["2025-12-24"], True)
    assert "-12-" not in dl._click_values(_Names(), ["2025-12-24"], True)


def test_the_other_datasets_keep_the_iso_text_they_always_printed():
    assert dl._click_values(_Names(), ["2025-12-24"]) == "2025-12-24"
    assert dl._click_values(_Names(), [["2025-12-24", "Nord"]], False) == "2025-12-24 · Nord"


def test_a_text_of_a_model_that_is_no_date_is_left_as_it_is():
    assert dl._click_values(_Names(), ["Nord", "2025-13-45", "2025-12-24 extra", None], True) == "Nord, 2025-13-45, 2025-12-24 extra, (blank)"
