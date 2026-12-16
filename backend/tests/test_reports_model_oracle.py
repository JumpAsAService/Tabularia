"""The engine's check of what a tile adds up, on the cases the designer's mirror judges too
(frontend/composables/semanticAdditive.ts, frontend/tests/semantic-additive.test.mjs): the same table, read by both, and the
measures each refuses compared. The designer offers its way out where the engine would refuse, and only there."""
from __future__ import annotations

import json
import re
from pathlib import Path

import pytest

from app.reports import definition as rd

ORACLE = json.loads((Path(__file__).parent / "fixtures" / "model_additive_oracle.json").read_text())
SIZE = {"x": 0, "y": 0, "w": 120, "h": 60}


def refused(case: dict) -> list[list[str]]:
    tile = {**case["tile"], **SIZE}
    defn = {"v": 1, "datasets": ORACLE["datasets"], "sections": {"body": {"items": [tile]}}}
    out = set()
    for p in rd.check(defn):
        if p.code != "not_additive":
            continue
        grain = re.match(r"«(.+?)» cannot be summed", p.message)
        many = re.search(r"and «(.+?)» cannot be added across them", p.message)
        assert grain or many, p.message
        out.add(((grain or many).group(1), "grain" if grain else "many", p.field))
    return sorted([list(x) for x in out])


@pytest.mark.parametrize("case", ORACLE["cases"], ids=[c["name"] for c in ORACLE["cases"]])
def test_the_check_refuses_what_the_oracle_says(case):
    assert refused(case) == case["refused"], case["name"]
