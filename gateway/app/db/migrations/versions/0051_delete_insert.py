"""Delete and insert by key: the key of a datasource refreshed that way, and how a flow's Output
publishes its datasource (docs/specs/delete-insert.md, «The migration», approved by the owner on
2026-12-06).

Only additions, each with a server default, so the code of the previous version neither meets
nor misses them and every row it inserts is complete:
· `datasources.key_columns`: the key's columns, a JSON list, of a datasource whose
  `refresh_mode` is `delete_insert` (a third value of that text column, which has no CHECK);
· `runs.publish_mode`: how an Output publishes its datasource, `replace` (as before), `append`
  or `delete_insert`;
· `runs.publish_keys`: the key's columns of that publish, a JSON list;
· `runs.publish_compact`: the Output's «compact after the run».

Revision 0051, after 0050 — 2026-12-06.
Forward only, and compatible with the code of the previous version (expand/contract):
see docs/database-migrations.md.
"""
from alembic import op
import sqlalchemy as sa
import sqlmodel  # noqa: F401 — SQLModel's types (AutoString) in the generated columns


revision = '0051'
down_revision = '0050'
branch_labels = None
depends_on = None


def upgrade() -> None:
    op.add_column('datasources', sa.Column('key_columns', sa.Text(), server_default='[]', nullable=False))
    op.add_column('runs', sa.Column('publish_mode', sqlmodel.sql.sqltypes.AutoString(), server_default='replace', nullable=False))
    op.add_column('runs', sa.Column('publish_keys', sa.Text(), server_default='[]', nullable=False))
    op.add_column('runs', sa.Column('publish_compact', sa.Boolean(), server_default='false', nullable=False))


def downgrade() -> None:
    # forward only (the project's choice): a mistake is fixed by a new revision
    raise NotImplementedError("gateway migrations only go forward")
