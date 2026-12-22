"""What the tests of a dashboard over a model share: its datasets and tiles, a click, and the person who asks."""
from __future__ import annotations

MEASURES = ["Ricavi", "Righe"]


def dataset(name: str, attributes: list[str], measures: list[str], model_id: int = 1) -> dict:
    fields = [{"name": a, "type": "string", "model": {"role": "attribute"}} for a in attributes]
    fields += [{"name": m, "type": "float", "model": {"role": "measure", "reagg": None}} for m in measures]
    return {"name": name, "source": {"kind": "semantic_model", "model_id": model_id, "attributes": attributes, "measures": measures},
            "fields": fields, "calculated": []}


def spec(w, attributes: list[str], measures: list[str], filters=()) -> dict:
    return {"semantic": w.payload({"measures": measures, "attributes": attributes, "filters": list(filters),
                                   "sort": [{"by": a, "direction": "asc"} for a in attributes]})}


def kpi(id_: str, value: str, ds: str) -> dict:
    return {"id": id_, "type": "kpi", "dataset": ds, "value": value}


def bars(id_: str, ds: str, category: str = "[Regione]", value: str = "SUM([Ricavi])") -> dict:
    return {"id": id_, "type": "chart", "dataset": ds, "kind": "bar", "category": category, "series": [{"value": value}]}


def report(datasets: list[dict], items: list[dict]) -> dict:
    return {"v": 1, "datasets": datasets, "sections": {"body": {"items": items}}}


def click(tile: str, *values, base: str | None = None) -> dict:
    return {"tile": tile, "values": list(values), **({"base": base} if base else {})}


def asked_as(w, login: str, question: dict) -> dict:
    return {"semantic": w.payload(question, asker={"login": login, "email": login, "groups": []}, permissions=w.permissions)}
