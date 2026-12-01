"""The trash: a deleted object's rows kept aside for the days it can still be restored
(docs/specs/trash-core.md, «The migration», approved by the owner on 2026-12-01).

Only additions: two empty tables, which only the Go gateway reads and writes, so the code
of the previous version neither meets nor misses them:
· `trash_items`: a deleted object (its kind, id, name and folder, who deleted it and when,
  when it is gone for good, how much is kept for it);
· `trash_rows`: what is kept for an item, in the order it was removed: each row deleted, as
  JSON by column name, and each column emptied, with what it was; the row's id beside it,
  indexed with its table's name.

Revision 0050, after 0049 — 2026-12-01.
Forward only, and compatible with the code of the previous version (expand/contract):
see docs/database-migrations.md.
"""
from alembic import op
import sqlalchemy as sa
import sqlmodel  # noqa: F401 — SQLModel's types (AutoString) in the generated columns


revision = '0050'
down_revision = '0049'
branch_labels = None
depends_on = None


def upgrade() -> None:
    op.create_table('trash_items',
    sa.Column('id', sa.Integer(), nullable=False),
    sa.Column('kind', sqlmodel.sql.sqltypes.AutoString(length=32), nullable=False),
    sa.Column('object_id', sa.Integer(), nullable=False),
    sa.Column('name', sqlmodel.sql.sqltypes.AutoString(), nullable=False),
    sa.Column('project_id', sa.Integer(), nullable=True),
    sa.Column('deleted_by', sa.Integer(), nullable=True),
    sa.Column('deleted_by_label', sqlmodel.sql.sqltypes.AutoString(length=320), server_default='', nullable=False),
    sa.Column('deleted_at', sa.DateTime(), nullable=False),
    sa.Column('purge_at', sa.DateTime(), nullable=False),
    sa.Column('revision', sqlmodel.sql.sqltypes.AutoString(length=32), server_default='', nullable=False),
    sa.Column('kept_rows', sa.Integer(), server_default='0', nullable=False),
    sa.Column('kept_bytes', sa.BigInteger(), server_default='0', nullable=False),
    sa.PrimaryKeyConstraint('id'),
    sa.UniqueConstraint('kind', 'object_id', name='uq_trash_item_object')
    )
    op.create_index(op.f('ix_trash_items_project_id'), 'trash_items', ['project_id'], unique=False)
    op.create_index(op.f('ix_trash_items_purge_at'), 'trash_items', ['purge_at'], unique=False)
    op.create_table('trash_rows',
    sa.Column('id', sa.BigInteger(), autoincrement=True, nullable=False),
    sa.Column('item_id', sa.Integer(), nullable=False),
    sa.Column('table_name', sqlmodel.sql.sqltypes.AutoString(length=63), nullable=False),
    sa.Column('op', sqlmodel.sql.sqltypes.AutoString(length=8), nullable=False),
    sa.Column('column_name', sqlmodel.sql.sqltypes.AutoString(length=63), nullable=True),
    sa.Column('row_id', sa.BigInteger(), nullable=True),
    sa.Column('data', sa.Text(), nullable=False),
    sa.ForeignKeyConstraint(['item_id'], ['trash_items.id'], ondelete='CASCADE'),
    sa.PrimaryKeyConstraint('id')
    )
    op.create_index(op.f('ix_trash_rows_item_id'), 'trash_rows', ['item_id'], unique=False)
    op.create_index('ix_trash_rows_table_row', 'trash_rows', ['table_name', 'row_id'], unique=False)


def downgrade() -> None:
    # forward only (the project's choice): a mistake is fixed by a new revision
    raise NotImplementedError("gateway migrations only go forward")
