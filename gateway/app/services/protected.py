"""The datasources a semantic model with row rules wrote (docs/specs/semantic-models.md, «The materialized table and the
rules»): read directly, their rows are not the person's to see. The Go gateway lets in whoever has «*» in every rule; this
service has nobody to ask, so it refuses them to everybody, administrators included.

A datasource is protected when it is, or ever was, the table a run of a model whose published version has row rules wrote
(the model's current table, the tables of its earlier runs, and the same for a model that is in the trash, whose runs the
trash remembers). It is derived from the rows that exist, never stored. A table a run of the model wrote once stays protected
even if a flow of its own rewrites it later: the rule errs by closing too much."""
import json
from dataclasses import dataclass, field
from typing import Iterable

from sqlalchemy import bindparam, text
from sqlalchemy.exc import DBAPIError
from sqlmodel import Session, select

from app.models import Datasource

REFUSAL = (
    "The datasource «{name}» is the table of a semantic model whose rows depend on who looks: it is not read directly "
    "here, ask the semantic model instead."
)


@dataclass
class Snapshot:
    ids: set[int] = field(default_factory=set)  # the protected datasources
    models: set[int] = field(default_factory=set)  # the models with rules, in the catalog
    items: set[int] = field(default_factory=set)  # the trash items of the models with rules


def _has_rules(content) -> bool:
    try:
        return bool(json.loads(content or "{}").get("row_rules"))
    except (ValueError, AttributeError):
        return False


def _missing_table(error: DBAPIError) -> bool:
    original = error.orig
    return getattr(original, "sqlstate", None) == "42P01" or "no such table" in str(original).lower()


def _rows(session: Session, sql: str, **params) -> list:
    """The rows of a query; none when a table is missing (a database that has no models). Any other failure is the caller's:
    what cannot be told is not let through."""
    statement = text(sql)
    for name, value in params.items():
        statement = statement.bindparams(bindparam(name, expanding=True)) if isinstance(value, (list, set, tuple)) else statement
    try:
        with session.begin_nested():
            return list(session.exec(statement, params={k: list(v) if isinstance(v, (set, tuple)) else v for k, v in params.items()}).all())
    except DBAPIError as e:
        if _missing_table(e):
            return []
        raise


def snapshot(session: Session) -> Snapshot:
    """Who protects what, read once: a handful of rows however many runs the models have."""
    sn = Snapshot()
    live: dict[int, bool] = {}
    for model_id, ds_id, content in _rows(
        session,
        "SELECT m.id, m.materialized_datasource_id, v.content FROM semantic_models m "
        "JOIN semantic_model_versions v ON v.model_id = m.id AND v.version = m.published_version",
    ):
        live[model_id] = _has_rules(content)
        if live[model_id]:
            sn.models.add(model_id)
            if ds_id is not None:
                sn.ids.add(int(ds_id))
    # the tables of the earlier runs: the pairs, not the runs
    for model_id, ds_id in _rows(
        session,
        "SELECT DISTINCT semantic_model_id, datasource_id FROM runs WHERE kind = 'semantic' AND datasource_id IS NOT NULL "
        "AND semantic_model_id IS NOT NULL",
    ):
        if live.get(model_id):
            sn.ids.add(int(ds_id))
    # a model in the trash keeps protecting its table, and the tables its runs wrote, until it is back (or gone for good)
    kept: dict[int, dict] = {}
    for item_id, table, data in _rows(
        session,
        "SELECT r.item_id, r.table_name, r.data FROM trash_rows r JOIN trash_items i ON i.id = r.item_id "
        "WHERE i.kind = 'semantic_model' AND r.op = 'row' AND r.table_name IN ('semantic_models', 'semantic_model_versions')",
    ):
        try:
            row = json.loads(data)
        except ValueError:
            continue
        slot = kept.setdefault(item_id, {"versions": {}})
        if table == "semantic_models":
            slot["model"] = row
        else:
            slot["versions"][row.get("version")] = row.get("content")
    for item_id, slot in kept.items():
        model = slot.get("model") or {}
        if _has_rules(slot["versions"].get(model.get("published_version"))):
            sn.items.add(item_id)
            if model.get("materialized_datasource_id"):
                sn.ids.add(int(model["materialized_datasource_id"]))
    if sn.items:
        for ds_id in _rows(
            session,
            "SELECT DISTINCT r.datasource_id FROM trash_rows l JOIN runs r ON r.id = l.row_id WHERE l.item_id IN :items "
            "AND l.op = 'link' AND l.table_name = 'runs' AND l.column_name = 'semantic_model_id' "
            "AND r.kind = 'semantic' AND r.datasource_id IS NOT NULL",
            items=sn.items,
        ):
            sn.ids.add(int(ds_id[0]))
    return sn


def protected_datasource_ids(session: Session) -> set[int]:
    return snapshot(session).ids


def protected_name_of_key(session: Session, key: str, sn: Snapshot | None = None) -> str | None:
    """The name of the protected datasource this storage key belongs to (its file, anything under `datasets/<id>/`, or what a
    run of the model wrote), or None."""
    sn = sn or snapshot(session)
    if not sn.ids and not sn.models and not sn.items:
        return None
    if sn.ids:
        for ds in session.exec(select(Datasource).where(Datasource.id.in_(sn.ids))).all():  # type: ignore[attr-defined]
            if (ds.key and ds.key == key) or key.startswith(f"datasets/{ds.id}/"):
                return ds.name
    if _rows(
        session,
        "SELECT 1 FROM runs r WHERE r.kind = 'semantic' AND r.output_key IN :keys AND (r.semantic_model_id IN :models "
        "OR r.id IN (SELECT l.row_id FROM trash_rows l WHERE l.item_id IN :items AND l.op = 'link' AND l.table_name = 'runs' "
        "AND l.column_name = 'semantic_model_id')) LIMIT 1",
        keys=[key], models=sn.models or {-1}, items=sn.items or {-1},
    ):
        return "the table of a model"
    return None


def refusal_text(name: str) -> str:
    return REFUSAL.format(name=name)


def ensure_not_protected(session: Session, datasource: Datasource) -> None:
    """Raises (403) when the datasource is protected."""
    from fastapi import HTTPException

    if datasource.id in protected_datasource_ids(session):
        raise HTTPException(status_code=403, detail=refusal_text(datasource.name))


def ensure_keys_not_protected(session: Session, keys: Iterable[str]) -> None:
    from fastapi import HTTPException

    sn = snapshot(session)  # once for all the keys
    for key in sorted(set(keys)):
        name = protected_name_of_key(session, key, sn)
        if name is not None:
            raise HTTPException(status_code=403, detail=refusal_text(name))
