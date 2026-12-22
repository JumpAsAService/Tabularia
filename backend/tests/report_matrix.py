"""Which cells of a «every report in every language» matrix are laid out by Typst.

A render builds the page's model (every text, the width of every value, the characters the
font has: the render's warnings) and then Typst lays it out. Every cell of a matrix builds the
model; only some are laid out, which is what says how many pages there are and that the
template accepts the page: every report in the language with the longest words, and in one
more, taken in turn so that the reports together are laid out in every language. The choice
is fixed: the same cells at every run.
"""
from __future__ import annotations

from app.engine.stats.layouts import LOCALES
from app.reports import pdf


def laid_out(reports: list[str], report: str, locale: str, longest: str) -> bool:
    others = [code for code in LOCALES if code != longest]
    return locale in (longest, others[sorted(reports).index(report) % len(others)])


def skip_typst(monkeypatch) -> None:
    """The render stops before Typst: the model is built and its warnings are returned, the
    template is handed the page as usual (a spy on `pdf.run` still sees it), no file is
    written and there is no page count."""
    monkeypatch.setattr(pdf, "run", lambda job, *args, **kwargs: {"pages": None})
