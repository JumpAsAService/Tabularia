"""Incremental datasources: a database datasource refreshed by append, and the deletion of a
datasource's version with the parts it lists (docs/specs/incremental-db-incremental.md, «The
migration», approved in advance by the owner on 2026-11-30; docs/specs/incremental-parts-lifecycle.md).

Only additions, each with a server default, so the code of the previous version neither
meets nor misses them and every row it inserts is complete:
· `datasources.refresh_mode`: `snapshot` (the whole refresh, as before: every datasource
  there is stays on it) or `append`;
· `datasources.cursor_column`: the cursor's column, in append mode;
· `pending_blob_deletions.with_parts`: the key queued is a VERSION of a datasource: when it
  is a list of parts, the parts go with it. False, the default, is one object, as before.

Revision 0048, after 0047 — 2026-11-30.
Forward only, and compatible with the code of the previous version (expand/contract):
see docs/database-migrations.md.
"""
from alembic import op
import sqlalchemy as sa
import sqlmodel  # noqa: F401 — SQLModel's types (AutoString) in the generated columns


revision = '0048'
down_revision = '0047'
branch_labels = None
depends_on = None


def upgrade() -> None:
    op.add_column('datasources', sa.Column('refresh_mode', sqlmodel.sql.sqltypes.AutoString(), server_default='snapshot', nullable=False))
    op.add_column('datasources', sa.Column('cursor_column', sqlmodel.sql.sqltypes.AutoString(), nullable=True))
    op.add_column('pending_blob_deletions', sa.Column('with_parts', sa.Boolean(), server_default='false', nullable=False))


def downgrade() -> None:
    # forward only (the project's choice): a mistake is fixed by a new revision
    raise NotImplementedError("gateway migrations only go forward")
