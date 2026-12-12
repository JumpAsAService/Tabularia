"""Semantic models: the saved models of what the data means, and their versions
(docs/specs/semantic-models.md, «The object»).

Only additions, which only the Go gateway reads and writes, so the code of the previous
version neither meets nor misses them:
· `semantic_models`: a model as an object of a folder — name (unique in its folder),
  description, folder, owner, the draft being edited, the published version and whose
  authority it reads with, the datasource a run of a materialized model wrote, its own
  schedule, the result of the last check of its keys and the moment it was deleted (the
  columns the later pieces use are here so that no other migration is needed);
· `semantic_model_versions`: each published version, written once, that can be restored into
  the draft;
· `runs.semantic_model_id`: the model a run belongs to, emptied when the model is deleted.

Revision 0057, after 0056 — 2026-12-12.
Forward only, and compatible with the code of the previous version (expand/contract):
see docs/database-migrations.md.
"""
from alembic import op
import sqlalchemy as sa
import sqlmodel  # noqa: F401 — SQLModel's types (AutoString) in the generated columns


revision = '0057'
down_revision = '0056'
branch_labels = None
depends_on = None


def upgrade() -> None:
    op.create_table('semantic_models',
    sa.Column('id', sa.Integer(), nullable=False),
    sa.Column('name', sqlmodel.sql.sqltypes.AutoString(), nullable=False),
    sa.Column('description', sa.Text(), server_default='', nullable=False),
    sa.Column('project_id', sa.Integer(), nullable=False),
    sa.Column('owner_id', sa.Integer(), nullable=True),
    sa.Column('draft', sa.Text(), nullable=False),
    sa.Column('published_version', sa.Integer(), nullable=True),
    sa.Column('published_by', sa.Integer(), nullable=True),
    sa.Column('materialized_datasource_id', sa.Integer(), nullable=True),
    sa.Column('run_schedule', sqlmodel.sql.sqltypes.AutoString(), nullable=True),
    sa.Column('run_scheduled_by', sa.Integer(), nullable=True),
    sa.Column('next_run_at', sa.DateTime(), nullable=True),
    sa.Column('last_check', sa.Text(), nullable=True),
    sa.Column('created_at', sa.DateTime(), nullable=False),
    sa.Column('updated_at', sa.DateTime(), nullable=False),
    sa.Column('deleted_at', sa.DateTime(), nullable=True),
    sa.ForeignKeyConstraint(['owner_id'], ['users.id'], ),
    sa.ForeignKeyConstraint(['project_id'], ['projects.id'], ),
    sa.ForeignKeyConstraint(['published_by'], ['users.id'], ),
    sa.ForeignKeyConstraint(['run_scheduled_by'], ['users.id'], ),
    sa.PrimaryKeyConstraint('id'),
    sa.UniqueConstraint('project_id', 'name', name='uq_semantic_model_project_name')
    )
    op.create_index(op.f('ix_semantic_models_project_id'), 'semantic_models', ['project_id'], unique=False)
    op.create_index(op.f('ix_semantic_models_next_run_at'), 'semantic_models', ['next_run_at'], unique=False)
    op.create_table('semantic_model_versions',
    sa.Column('id', sa.Integer(), nullable=False),
    sa.Column('model_id', sa.Integer(), nullable=False),
    sa.Column('version', sa.Integer(), nullable=False),
    sa.Column('content', sa.Text(), nullable=False),
    sa.Column('note', sqlmodel.sql.sqltypes.AutoString(), nullable=False),
    sa.Column('created_at', sa.DateTime(), nullable=False),
    sa.Column('created_by', sa.Integer(), nullable=True),
    sa.ForeignKeyConstraint(['created_by'], ['users.id'], ),
    sa.ForeignKeyConstraint(['model_id'], ['semantic_models.id'], ),
    sa.PrimaryKeyConstraint('id'),
    sa.UniqueConstraint('model_id', 'version', name='uq_semantic_model_version')
    )
    op.create_index(op.f('ix_semantic_model_versions_model_id'), 'semantic_model_versions', ['model_id'], unique=False)
    op.add_column('runs', sa.Column('semantic_model_id', sa.Integer(), nullable=True))
    op.create_index(op.f('ix_runs_semantic_model_id'), 'runs', ['semantic_model_id'], unique=False)
    op.create_foreign_key(None, 'runs', 'semantic_models', ['semantic_model_id'], ['id'], ondelete='SET NULL')


def downgrade() -> None:
    # forward only (the project's choice): a mistake is fixed by a new revision
    raise NotImplementedError("gateway migrations only go forward")
