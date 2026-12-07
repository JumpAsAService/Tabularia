"""What happens to a consumer of a stream, and the messages it sets aside
(docs/specs/stream-consumers.md «Piece 6», docs/specs/stream-rejects.md; approved by the owner on
2026-12-07).

Only additions:
· `stream_events`: a consumer's starts and stops (with who), its failures and recoveries (seen in
  its pod's report or in the cluster), for the Runs page. Not its batches: a batch is not a run;
· `stream_consumers.rejects_datasource_id`: the datasource of the messages it set aside, made
  with it (or at its next start, for a consumer made before); it cannot be deleted under it;
· `stream_status.rejected`: how many messages it has set aside.

Revision 0056, after 0055 — 2026-12-07.
Forward only, and compatible with the code of the previous version (expand/contract):
see docs/database-migrations.md.
"""
from alembic import op
import sqlalchemy as sa
import sqlmodel  # noqa: F401 — SQLModel's types (AutoString) in the generated columns


revision = '0056'
down_revision = '0055'
branch_labels = None
depends_on = None


def upgrade() -> None:
    op.create_table('stream_events',
    sa.Column('id', sa.Integer(), nullable=False),
    sa.Column('consumer_id', sa.Integer(), nullable=False),
    sa.Column('kind', sqlmodel.sql.sqltypes.AutoString(length=16), nullable=False),
    sa.Column('source', sqlmodel.sql.sqltypes.AutoString(length=16), server_default='', nullable=False),
    sa.Column('actor_id', sa.Integer(), nullable=True),
    sa.Column('detail', sa.Text(), server_default='', nullable=False),
    sa.Column('at', sa.DateTime(), nullable=False),
    sa.ForeignKeyConstraint(['actor_id'], ['users.id'], ondelete='SET NULL'),
    sa.ForeignKeyConstraint(['consumer_id'], ['stream_consumers.id'], ondelete='CASCADE'),
    sa.PrimaryKeyConstraint('id')
    )
    op.create_index(op.f('ix_stream_events_at'), 'stream_events', ['at'], unique=False)
    op.create_index('ix_stream_events_consumer_at', 'stream_events', ['consumer_id', 'at'], unique=False)
    op.add_column('stream_consumers', sa.Column('rejects_datasource_id', sa.Integer(), nullable=True))
    op.create_index(op.f('ix_stream_consumers_rejects_datasource_id'), 'stream_consumers', ['rejects_datasource_id'], unique=False)
    op.create_foreign_key(None, 'stream_consumers', 'datasources', ['rejects_datasource_id'], ['id'], ondelete='RESTRICT')
    op.add_column('stream_status', sa.Column('rejected', sa.BigInteger(), server_default='0', nullable=False))


def downgrade() -> None:
    # forward only (the project's choice): corrected with a new revision
    raise NotImplementedError("the gateway's migrations go forward only")
