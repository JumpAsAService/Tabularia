"""Reports and dashboards that use no semantic model are exactly what release 1.5.3 gave: the document of
tests/golden_no_models.py, written from the code of 6a32e79b, is compared with what this code gives.

A failure here is a change of what people who do not use the models see. Look at the first difference; the file is NOT to be
updated to make the test pass, unless the change is wanted and said in the release notes."""
from __future__ import annotations

import json
import shutil
from pathlib import Path

import pytest

from tests import golden_no_models as g

GOLDEN = Path(__file__).parent / "fixtures" / "no_models_golden.json"


@pytest.fixture(scope="module")
def now_and_then():
    return json.loads(GOLDEN.read_text(encoding="utf-8")), json.loads(json.dumps(g.generate(), sort_keys=True))


def _drop(node, key):
    if isinstance(node, dict):
        node.pop(key, None)
        for v in node.values():
            _drop(v, key)


def _same(a, b, path="") -> list[str]:
    if isinstance(a, dict) and isinstance(b, dict):
        return [d for k in sorted(set(a) | set(b)) for d in _same(a.get(k, "<missing>"), b.get(k, "<missing>"), f"{path}/{k}")]
    if isinstance(a, list) and isinstance(b, list) and len(a) == len(b):
        return [d for i, (x, y) in enumerate(zip(a, b)) for d in _same(x, y, f"{path}[{i}]")]
    return [] if a == b else [f"{path}: 1.5.3 {str(a)[:120]!r} now {str(b)[:120]!r}"]


@pytest.mark.parametrize("part", ["dashboard", "dashboard_read", "choices", "reports", "pushmail", "pushmail_dashboard"])
def test_what_nobody_asked_to_change_is_the_same_as_in_1_5_3(now_and_then, part):
    golden, now = now_and_then
    if shutil.which("pdftotext") is None:  # the words of a PDF are compared where there is a reader of them
        for doc in (golden, now):
            _drop(doc, "pdf_text")
    assert _same(golden[part], now[part], part) == []


def test_the_golden_covers_what_it_says(now_and_then):
    golden, _ = now_and_then
    tiles = golden["dashboard"]["columns/plain"]["tiles"]
    assert {"kpi", "bars", "grouped", "matrix", "plain", "targets"} <= set(tiles)
    kinds = {r["kind"] for scenario in golden["dashboard"].values() for it in ("grouped", "plain") for r in scenario["tiles"][it]["rows"]}
    assert tiles["matrix"]["matrix"] is True and {"g", "f", "t"} <= kinds  # group headers, group footers, the grand total
    assert golden["dashboard"]["columns/click_on_a_chart"]["tiles"]["kpi"]["value"] != tiles["kpi"]["value"]  # a click filters
    for name, entry in golden["reports"].items():
        assert entry["pdf_sha256"] and any(f.startswith("SUBTOTAL(9,") for f in entry["xlsx"]["formulas"]["xl/worksheets/sheet1.xml"]), name
    assert "Totale Regione: Centro" in golden["pushmail"]["html"]


def test_the_golden_also_holds_what_the_first_one_did_not(now_and_then):
    golden, _ = now_and_then
    # datasets that were read, a tile that failed, the choices of a parameter, the screen's model, a dashboard sent by email
    assert golden["dashboard_read"]["duckdb/plain"]["tiles"]["kpi"]["value"] > 0
    assert golden["dashboard"]["columns/plain"]["tiles"]["broken"]["code"] == "error"
    assert golden["dashboard_read"]["over_the_cap"]["tiles"]["kpi"]["code"]
    assert golden["choices"]["values"]["choices"] and golden["choices"]["a_broken_value"]["error"]
    assert all(e["model_on_screen"] != e["model"] for e in golden["reports"].values())
    assert golden["pushmail_dashboard"]["attachments"] == ["board.pdf"] and golden["pushmail_dashboard"]["sent_after_the_failure"] == 0
