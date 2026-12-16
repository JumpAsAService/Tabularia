"""What the Python services say of semantic models, for the Go gateway's sake (docs/specs/semantic-model-consumers.md):

· a dataset that asks a model is prepared by the Go gateway, so the AI comment of a document that reads one is refused in
  words (it was a KeyError, a 500);
· the datasource a model with row rules wrote is read by nobody directly through the assistant (it cannot ask for the star
  of the person): not listed, not described, not queried."""
import json
from datetime import datetime

import pytest
from pydantic_ai import ModelRetry

from app.models import SemanticModel, SemanticModelVersion
from sqlalchemy import text

from app.models import TrashItem, TrashRow
from app.services import ai_agent, objects, reports, sql_scripts
from app.services.protected import protected_datasource_ids as protected_ids
from tests.conftest import make_datasource, make_permission, make_project, make_run, make_user


@pytest.mark.anyio
async def test_the_ai_comment_of_a_document_that_reads_a_model_is_refused_in_words(session):
    user = make_user(session, email="a@x.local")
    definition = {"v": 1, "datasets": [{"name": "d", "source": {"kind": "semantic_model", "model_id": 3, "attributes": ["A"], "measures": ["M"]}}]}
    with pytest.raises(reports.HTTPException) as refused:
        await reports.resolve_datasets(session, user, definition, {})
    assert refused.value.status_code == 422
    assert "AI comments are not available for dashboards that read a semantic model" in refused.value.detail


def _model(session, project, datasource, content: dict):
    m = SemanticModel(name="Ruled", project_id=project.id, draft="{}", published_version=1,
                      materialized_datasource_id=datasource.id, created_at=datetime(2026, 1, 1), updated_at=datetime(2026, 1, 1))
    session.add(m)
    session.commit()
    session.refresh(m)
    session.add(SemanticModelVersion(model_id=m.id, version=1, content=json.dumps(content), note="published", created_at=datetime(2026, 1, 1)))
    session.commit()
    return m


def test_the_table_of_a_model_with_row_rules_is_not_read_by_the_assistant(session):
    user = make_user(session, email="a@x.local")
    project = make_project(session, name="Sales")
    make_permission(session, user_id=user.id, project_id=project.id)
    wide = make_datasource(session, name="Wide", project_id=project.id)
    plain = make_datasource(session, name="Plain", project_id=project.id, key="datasets/plain.parquet")
    _model(session, project, wide, {"row_rules": [{"attribute": "Cliente"}]})
    assert ai_agent.protected_datasource_ids(session) == {wide.id}
    with pytest.raises(ModelRetry, match="semantic model whose rows depend on who looks"):
        ai_agent._readable_datasource(session, user, wide.id)
    assert ai_agent._readable_datasource(session, user, plain.id).id == plain.id
    assert [d["id"] for d in ai_agent.readable_focus(session, user, [wide.id, plain.id])] == [plain.id]


def test_a_model_with_no_rules_protects_nothing(session):
    project = make_project(session, name="Sales")
    wide = make_datasource(session, name="Wide", project_id=project.id)
    _model(session, project, wide, {"row_rules": []})
    assert ai_agent.protected_datasource_ids(session) == set()


def _world(session):
    user = make_user(session, email="a@x.local")
    admin = make_user(session, email="boss@x.local", is_superuser=True)
    project = make_project(session, name="Sales")
    make_permission(session, user_id=user.id, project_id=project.id)
    wide = make_datasource(session, name="Wide", project_id=project.id, key="datasets/wide.parquet")
    plain = make_datasource(session, name="Plain", project_id=project.id, key="datasets/plain.parquet")
    model = _model(session, project, wide, {"row_rules": [{"attribute": "Cliente"}]})
    return user, admin, project, wide, plain, model


@pytest.mark.anyio
async def test_a_report_with_an_ai_comment_cannot_read_the_table_through_a_datasource_or_a_sql(session):
    """A1: the Go gateway hands a document with an AI comment to this service whole."""
    user, admin, project, wide, plain, _ = _world(session)
    for who in (user, admin):
        definition = {"v": 1, "datasets": [{"name": "d", "source": {"kind": "datasource", "datasource_id": wide.id}}]}
        with pytest.raises(reports.HTTPException) as refused:
            await reports.resolve_datasets(session, who, definition, {})
        assert "the table of a semantic model" in refused.value.detail
    # the catalog of a SQL has no such table, for anybody
    assert [d.name for d in sql_scripts.readable_datasources(session, user)] == ["Plain"]
    assert [d.name for d in sql_scripts.readable_datasources(session, admin)] == ["Plain"]
    with pytest.raises(Exception):
        sql_scripts.resolve(session, user, 'SELECT * FROM "Wide"', None)


def test_the_preview_of_the_sql_tools_names_no_protected_table(session):
    """A2: run_sql_preview and the plan of a SQL script read the catalog through sql_scripts.resolve."""
    user, *_ = _world(session)
    assert sql_scripts.resolve(session, user, 'SELECT * FROM "Plain"', None) is not None
    with pytest.raises(Exception) as e:
        sql_scripts.resolve(session, user, 'SELECT * FROM "Wide"', None)
    assert "Wide" in str(getattr(e.value, "detail", e.value))


def test_a_flow_preview_cannot_read_the_table_by_its_key(session):
    """A3: preview_node asks ensure_can_read_keys, which the administrator does not skip for a protected table."""
    user, admin, project, wide, plain, _ = _world(session)
    for who in (user, admin):
        with pytest.raises(reports.HTTPException) as refused:
            objects.ensure_can_read_keys(session, who, {"datasets/wide.parquet"})
        assert refused.value.status_code == 403 and "Wide" in refused.value.detail
        with pytest.raises(reports.HTTPException):
            objects.ensure_can_read_keys(session, who, {f"datasets/{wide.id}/part-0.parquet"})
        with pytest.raises(reports.HTTPException):
            objects.ensure_can_run_keys(session, who, {"datasets/wide.parquet"})
    objects.ensure_can_read_keys(session, user, {"datasets/plain.parquet"})
    objects.ensure_can_read_keys(session, admin, {"datasets/plain.parquet"})


def test_the_tables_of_earlier_runs_and_of_a_model_in_the_trash_stay_protected(session):
    user, admin, project, wide, plain, model = _world(session)
    # a new version named the table otherwise: the old table was written by a run of the model
    old = make_datasource(session, name="Old wide", project_id=project.id, key="datasets/old.parquet")
    make_run(session, kind="semantic", semantic_model_id=model.id, datasource_id=old.id)
    assert ai_agent.protected_datasource_ids(session) == {wide.id, old.id}
    # the model is deleted into the trash: its row and its versions are kept there
    item = TrashItem(kind="semantic_model", object_id=model.id, name="Ruled", purge_at=datetime(2027, 1, 1))
    session.add(item)
    session.commit()
    session.refresh(item)
    session.add(TrashRow(id=1, item_id=item.id, table_name="semantic_models", op="row", row_id=model.id, data=json.dumps(
        {"id": model.id, "materialized_datasource_id": plain.id, "published_version": 1})))
    session.add(TrashRow(id=2, item_id=item.id, table_name="semantic_model_versions", op="row", data=json.dumps(
        {"model_id": model.id, "version": 1, "content": json.dumps({"row_rules": [{"attribute": "Cliente"}]})})))
    session.commit()
    session.exec(text("DELETE FROM semantic_models"))
    session.exec(text("DELETE FROM semantic_model_versions"))
    session.commit()
    assert protected_ids(session) == {plain.id}


def test_the_tables_of_the_runs_of_a_model_in_the_trash_stay_protected(session):
    """v1 wrote in ds 10, v2 in ds 11, the model is deleted: the trash takes its id off the runs and remembers which were its."""
    user, admin, project, wide, plain, model = _world(session)
    old = make_datasource(session, name="Old wide", project_id=project.id, key="datasets/old.parquet")
    r1 = make_run(session, kind="semantic", semantic_model_id=model.id, datasource_id=old.id, output_key="out/v1.parquet")
    r2 = make_run(session, kind="semantic", semantic_model_id=model.id, datasource_id=wide.id, output_key="out/v2.parquet")
    item = TrashItem(kind="semantic_model", object_id=model.id, name="Ruled", purge_at=datetime(2027, 1, 1))
    session.add(item)
    session.commit()
    session.refresh(item)
    session.add(TrashRow(id=1, item_id=item.id, table_name="semantic_models", op="row", row_id=model.id, data=json.dumps(
        {"id": model.id, "materialized_datasource_id": wide.id, "published_version": 1})))
    session.add(TrashRow(id=2, item_id=item.id, table_name="semantic_model_versions", op="row", data=json.dumps(
        {"model_id": model.id, "version": 1, "content": json.dumps({"row_rules": [{"attribute": "Cliente"}]})})))
    for n, run in enumerate((r1, r2), start=3):
        session.add(TrashRow(id=n, item_id=item.id, table_name="runs", op="link", column_name="semantic_model_id", row_id=run.id,
                             data=json.dumps({"id": run.id, "was": model.id})))
    session.commit()
    session.exec(text("DELETE FROM semantic_models"))
    session.exec(text("DELETE FROM semantic_model_versions"))
    session.exec(text("UPDATE runs SET semantic_model_id = NULL"))
    session.commit()
    assert protected_ids(session) == {wide.id, old.id}
    for key in ("datasets/old.parquet", "out/v1.parquet", "out/v2.parquet"):
        with pytest.raises(reports.HTTPException):
            objects.ensure_can_read_keys(session, admin, {key})
    objects.ensure_can_read_keys(session, user, {"datasets/plain.parquet"})


def test_many_runs_of_a_model_are_read_as_a_few_rows_and_the_keys_share_one_reading(session, monkeypatch):
    user, admin, project, wide, plain, model = _world(session)
    for i in range(300):
        make_run(session, kind="semantic", semantic_model_id=model.id, datasource_id=wide.id, output_key=f"out/r{i}.parquet", task_id=f"t{i}")
    from app.services import protected as module

    seen = {"queries": 0, "rows": 0}
    original = module._rows

    def counting(session_, sql, **params):
        out = original(session_, sql, **params)
        seen["queries"] += 1
        seen["rows"] += len(out)
        return out

    monkeypatch.setattr(module, "_rows", counting)
    module.ensure_keys_not_protected(session, {f"datasets/plain-{i}.parquet" for i in range(20)})
    # one reading of the set for the twenty keys, and one query per key for what a run wrote
    assert seen["queries"] <= 4 + 20
    assert seen["rows"] <= 10


def test_a_query_that_fails_for_another_reason_than_a_missing_table_refuses(session, monkeypatch):
    user, *_ = _world(session)
    from sqlalchemy.exc import OperationalError

    def broken(*a, **k):
        raise OperationalError("SELECT", {}, Exception("the database is gone"))

    monkeypatch.setattr(session, "exec", broken)
    with pytest.raises(OperationalError):
        protected_ids(session)
