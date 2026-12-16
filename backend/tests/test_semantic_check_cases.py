"""The cases the gateway's check and the engine's check must agree on (tests/fixtures/semantic_check_cases.json, read also by
gateway-go/internal/semanticmodels/check_cases_test.go). The gateway checks the shape of a model when it is saved; the engine
reads it again, kindly, and checks its formulas against the columns: a rule written in one is a rule of the other, unless
the case says `gateway_only` (a limit of what is stored, a field the engine does not read) and gives the reason."""
from __future__ import annotations

import copy
import json
from pathlib import Path

import pytest

from app.semantic import check as semcheck
from app.semantic import model as semmodel
from app.semantic.model import ModelError, Schema

SHARED = json.loads((Path(__file__).parent / "fixtures" / "semantic_check_cases.json").read_text(encoding="utf-8"))
CASES = SHARED["cases"]
SCHEMAS = {
    "sales": Schema({"id": "Int64", "customer_id": "String", "order_date": "Date", "amount": "Float64", "cost": "Float64", "qty": "Int64",
                     "k": "Int64", "a0": "Int64", "Importo ": "Float64"}),
    "customer": Schema({"id": "String", "name": "String", "region_code": "String", "age": "Int64"}),
    "region": Schema({"code": "String", "name": "String"}),
}


def patched(case: dict) -> dict:
    """The base model with the case's changes: `set` and `unset` by paths as `tables.0.join.on`; a position one past the end appends."""
    m = copy.deepcopy(SHARED["base"])

    def parent(path: str):
        *head, last = path.split(".")
        cur = m
        for p in head:
            cur = cur[int(p)] if isinstance(cur, list) else cur[p]
        return cur, last

    for path, value in case.get("set", {}).items():
        cur, last = parent(path)
        if isinstance(cur, list):
            i = int(last)
            cur.append(value) if i == len(cur) else cur.__setitem__(i, value)
        else:
            cur[last] = value
    for path in case.get("unset", []):
        cur, last = parent(path)
        del cur[int(last) if isinstance(cur, list) else last]
    return m


def verdict(model: dict) -> tuple[str, str | None]:
    """ok or error, and where the first problem is (None when the model could not even be read: the reading says why, with no path)."""
    try:
        parsed = semmodel.parse(model)
        schemas = {t.alias: SCHEMAS.get(t.alias, Schema({"k": "Int64"})) for t in parsed.all_tables()}  # a table the cases add has a key
        found = semcheck.check_model(parsed, schemas, None)
        return ("error", found[0].path) if found else ("ok", None)
    except ModelError:
        return "error", None


@pytest.mark.parametrize("case", [c for c in CASES if not c.get("gateway_only")], ids=lambda c: c["name"])
def test_the_engine_says_what_the_gateway_says(case):
    got, path = verdict(patched(case))
    assert got == case["verdict"]
    if path is not None:  # the paths are those of the gateway's check unless the case says otherwise, with the reason
        assert path == case.get("python_path", case["path"]), case.get("path_note")


@pytest.mark.parametrize("case", [c for c in CASES if c.get("gateway_only")], ids=lambda c: c["name"])
def test_what_only_the_gateway_checks_never_breaks_the_engine(case):
    """The engine may read what the gateway refuses (it is never asked it), but with a verdict and not a stack trace."""
    assert verdict(patched(case))[0] in ("ok", "error")


def test_the_cases_cover_what_there_is_to_cover():
    assert len(CASES) >= 100 and {c["verdict"] for c in CASES} == {"ok", "error"}
    assert all(c["gateway_only"] for c in CASES if "gateway_only" in c and c["gateway_only"] is not None)


def test_a_column_with_a_space_at_its_end_is_kept_as_it_is():
    """A real column of a database may be named «Importo »: the engine keeps the text of a column and an expression, and only reads a
    text of spaces as none."""
    case = next(c for c in CASES if c["name"] == "a column with a space at its end is that column")
    model = patched(case)
    assert semmodel.parse(model).attributes[4].column == "Importo "
    assert verdict(model)[0] == "ok"
    model["attributes"][4]["column"] = "Importo"
    assert verdict(model)[0] == "error"  # the column of the table is «Importo », not «Importo»
    model["attributes"][4]["column"] = "  "
    assert semmodel.parse(model).attributes[4].column == ""
