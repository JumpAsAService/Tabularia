"""A flow's draft and its published version (docs/specs/flow-publish.md, «The migration»,
approved by the owner on 2026-12-07).

Only additions, and one backfill that changes no draft: every flow there is gets its current
definition as its published version, so nothing changes in what runs.
· `flows.published_definition`, `published_version`, `published_at`, `published_by`: what the
  schedule, the flow groups and «Run now» run (null: never published);
· `flow_versions.published_at`, `published_by`, `publish_message`: on the versions published.

A gateway of the previous version ignores them and runs the draft, as it always did.

Revision 0052, after 0051 — 2026-12-07.
Forward only, and compatible with the code of the previous version (expand/contract):
see docs/database-migrations.md.
"""
from alembic import op
import sqlalchemy as sa


revision = '0052'
down_revision = '0051'
branch_labels = None
depends_on = None


def upgrade() -> None:
    op.add_column('flows', sa.Column('published_definition', sa.Text(), nullable=True))
    op.add_column('flows', sa.Column('published_version', sa.Integer(), nullable=True))
    op.add_column('flows', sa.Column('published_at', sa.DateTime(), nullable=True))
    op.add_column('flows', sa.Column('published_by', sa.Integer(), sa.ForeignKey('users.id'), nullable=True))
    op.add_column('flow_versions', sa.Column('published_at', sa.DateTime(), nullable=True))
    op.add_column('flow_versions', sa.Column('published_by', sa.Integer(), sa.ForeignKey('users.id'), nullable=True))
    op.add_column('flow_versions', sa.Column('publish_message', sa.Text(), nullable=True))
    # a flow whose definition is not its latest version (none at all, or saved without one) gets
    # it as a version first: the published version always has a number
    op.execute("""
        INSERT INTO flow_versions (flow_id, version, definition, note, created_at, created_by)
        SELECT f.id, coalesce((SELECT max(v.version) FROM flow_versions v WHERE v.flow_id = f.id), 0) + 1, f.definition,
            'edited', now() AT TIME ZONE 'utc', NULL
        FROM flows f
        WHERE f.definition IS DISTINCT FROM (SELECT v.definition FROM flow_versions v WHERE v.flow_id = f.id
            ORDER BY v.version DESC LIMIT 1)
    """)
    # every flow there is: what runs today is its published version
    op.execute("""
        UPDATE flows SET published_definition = definition, published_at = now() AT TIME ZONE 'utc',
            published_version = (SELECT max(v.version) FROM flow_versions v WHERE v.flow_id = flows.id)
    """)
    op.execute("""
        UPDATE flow_versions v SET published_at = f.published_at, publish_message = 'published at the upgrade'
        FROM flows f WHERE f.id = v.flow_id AND f.published_version = v.version
    """)


def downgrade() -> None:
    # forward only (the project's choice): a mistake is fixed by a new revision
    raise NotImplementedError("gateway migrations only go forward")
