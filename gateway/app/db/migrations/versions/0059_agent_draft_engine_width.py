"""The engine of an assistant's draft may name a ClickHouse server
(docs/specs/clickhouse-servers.md, «A server has a name that never changes»).

`agent_drafts.engine` goes from 20 to 40 characters: «clickhouse:<name>» takes up to 35, and a
draft on a server with a name longer than 9 failed. Every other column that holds an engine has
no width. PostgreSQL only changes the catalog: no row is rewritten, and the lock is brief.

Revision 0059, after 0058 — 2026-12-23.
Forward only, and compatible with the code of the previous version (expand/contract):
see docs/database-migrations.md.
"""
from alembic import op
import sqlalchemy as sa


revision = '0059'
down_revision = '0058'
branch_labels = None
depends_on = None


def upgrade() -> None:
    op.alter_column('agent_drafts', 'engine', existing_type=sa.String(length=20), type_=sa.String(length=40), existing_nullable=False)


def downgrade() -> None:
    # forward only (the project's choice): a mistake is fixed by a new revision
    raise NotImplementedError("gateway migrations only go forward")
