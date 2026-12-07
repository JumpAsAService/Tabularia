"""The tests of a flow (docs/specs/flow-tests.md, «The migration», approved by the owner on
2026-12-07).

Only additions:
· `flow_tests`: a flow's tests (their test rows' keys, the node checked, the expectations, the
  expected result, the latest outcome), deleted with the flow;
· `flow_versions.publish_forced_reason`: the reason an administrator gave to publish a version
  whose tests failed.

Revision 0053, after 0052 — 2026-12-07.
Forward only, and compatible with the code of the previous version (expand/contract):
see docs/database-migrations.md.
"""
from alembic import op
import sqlalchemy as sa
import sqlmodel  # noqa: F401 — SQLModel's types (AutoString) in the generated columns


revision = '0053'
down_revision = '0052'
branch_labels = None
depends_on = None


def upgrade() -> None:
    op.create_table(
        'flow_tests',
        sa.Column('id', sa.Integer(), nullable=False),
        sa.Column('flow_id', sa.Integer(), nullable=False),
        sa.Column('name', sqlmodel.sql.sqltypes.AutoString(), nullable=False),
        sa.Column('node_id', sqlmodel.sql.sqltypes.AutoString(), nullable=False),
        sa.Column('sources', sa.Text(), server_default='{}', nullable=False),
        sa.Column('expectations', sa.Text(), server_default='[]', nullable=False),
        sa.Column('expected', sa.Text(), nullable=True),
        sa.Column('last_outcome', sa.Text(), nullable=True),
        sa.Column('last_run_at', sa.DateTime(), nullable=True),
        sa.Column('created_by', sa.Integer(), nullable=True),
        sa.Column('created_at', sa.DateTime(), nullable=False),
        sa.Column('updated_at', sa.DateTime(), nullable=False),
        sa.ForeignKeyConstraint(['flow_id'], ['flows.id'], ondelete='CASCADE'),
        sa.ForeignKeyConstraint(['created_by'], ['users.id']),
        sa.PrimaryKeyConstraint('id'),
    )
    op.create_index(op.f('ix_flow_tests_flow_id'), 'flow_tests', ['flow_id'], unique=False)
    op.add_column('flow_versions', sa.Column('publish_forced_reason', sa.Text(), nullable=True))


def downgrade() -> None:
    # forward only (the project's choice): a mistake is fixed by a new revision
    raise NotImplementedError("gateway migrations only go forward")
