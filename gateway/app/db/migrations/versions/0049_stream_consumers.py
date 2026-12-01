"""Consumers of a stream: a topic read by a pod of its own and added, a batch at a time, to a
datasource (docs/specs/stream-consumers.md, «The migration», approved in advance by the owner
on 2026-12-01).

Only additions: three empty tables, which only the Go gateway reads and writes, so the code
of the previous version neither meets nor misses them:
· `stream_consumers`: the object of a folder (the connection and the topic, the format and
  the declared columns, its settings and its pod's runtime, its state, the datasource it
  feeds, the hash of its pod's token);
· `stream_offsets`: where a consumer has read up to, one row a partition, moved in the
  transaction that moves the datasource;
· `stream_status`: the totals, the last batch, what the pod last reported and what the
  orchestrator last saw of it.

Revision 0049, after 0048 — 2026-12-01.
Forward only, and compatible with the code of the previous version (expand/contract):
see docs/database-migrations.md.
"""
from alembic import op
import sqlalchemy as sa
import sqlmodel  # noqa: F401 — SQLModel's types (AutoString) in the generated columns


revision = '0049'
down_revision = '0048'
branch_labels = None
depends_on = None


def upgrade() -> None:
    op.create_table('stream_consumers',
    sa.Column('id', sa.Integer(), nullable=False),
    sa.Column('name', sqlmodel.sql.sqltypes.AutoString(length=200), nullable=False),
    sa.Column('description', sqlmodel.sql.sqltypes.AutoString(), server_default='', nullable=False),
    sa.Column('project_id', sa.Integer(), nullable=False),
    sa.Column('creator_id', sa.Integer(), nullable=False),
    sa.Column('connection_id', sa.Integer(), nullable=False),
    sa.Column('topic', sqlmodel.sql.sqltypes.AutoString(length=249), nullable=False),
    sa.Column('format', sqlmodel.sql.sqltypes.AutoString(length=16), server_default='json', nullable=False),
    sa.Column('columns', sa.Text(), server_default='[]', nullable=False),
    sa.Column('settings', sa.Text(), server_default='{}', nullable=False),
    sa.Column('runtime', sa.Text(), server_default='{}', nullable=False),
    sa.Column('state', sqlmodel.sql.sqltypes.AutoString(length=16), server_default='draft', nullable=False),
    sa.Column('datasource_id', sa.Integer(), nullable=True),
    sa.Column('pod_token_hash', sqlmodel.sql.sqltypes.AutoString(length=64), nullable=True),
    sa.Column('created_at', sa.DateTime(), nullable=False),
    sa.Column('updated_at', sa.DateTime(), nullable=False),
    sa.ForeignKeyConstraint(['connection_id'], ['connections.id'], ondelete='RESTRICT'),
    sa.ForeignKeyConstraint(['creator_id'], ['users.id'], ondelete='CASCADE'),
    sa.ForeignKeyConstraint(['datasource_id'], ['datasources.id'], ondelete='RESTRICT'),
    sa.ForeignKeyConstraint(['project_id'], ['projects.id'], ),
    sa.PrimaryKeyConstraint('id'),
    sa.UniqueConstraint('project_id', 'name', name='uq_stream_consumer_project_name')
    )
    op.create_index(op.f('ix_stream_consumers_connection_id'), 'stream_consumers', ['connection_id'], unique=False)
    op.create_index(op.f('ix_stream_consumers_creator_id'), 'stream_consumers', ['creator_id'], unique=False)
    op.create_index(op.f('ix_stream_consumers_datasource_id'), 'stream_consumers', ['datasource_id'], unique=False)
    op.create_index(op.f('ix_stream_consumers_project_id'), 'stream_consumers', ['project_id'], unique=False)
    op.create_table('stream_offsets',
    sa.Column('consumer_id', sa.Integer(), nullable=False),
    sa.Column('partition', sa.Integer(), nullable=False),
    sa.Column('next_offset', sa.BigInteger(), nullable=False),
    sa.Column('updated_at', sa.DateTime(), nullable=False),
    sa.ForeignKeyConstraint(['consumer_id'], ['stream_consumers.id'], ondelete='CASCADE'),
    sa.PrimaryKeyConstraint('consumer_id', 'partition')
    )
    op.create_table('stream_status',
    sa.Column('consumer_id', sa.Integer(), nullable=False),
    sa.Column('batches', sa.BigInteger(), server_default='0', nullable=False),
    sa.Column('rows', sa.BigInteger(), server_default='0', nullable=False),
    sa.Column('last_batch_at', sa.DateTime(), nullable=True),
    sa.Column('last_batch', sa.Text(), server_default='{}', nullable=False),
    sa.Column('report', sa.Text(), server_default='{}', nullable=False),
    sa.Column('reported_at', sa.DateTime(), nullable=True),
    sa.Column('cluster', sa.Text(), server_default='{}', nullable=False),
    sa.Column('checked_at', sa.DateTime(), nullable=True),
    sa.ForeignKeyConstraint(['consumer_id'], ['stream_consumers.id'], ondelete='CASCADE'),
    sa.PrimaryKeyConstraint('consumer_id')
    )


def downgrade() -> None:
    # forward only (the project's choice): a mistake is fixed by a new revision
    raise NotImplementedError("gateway migrations only go forward")
