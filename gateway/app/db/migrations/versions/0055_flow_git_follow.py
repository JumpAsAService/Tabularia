"""An installation follows a branch (docs/specs/flow-git-follow.md, «The migration», decided by
the owner on 2026-12-07).

Only additions:
· `git_settings`: the mode (write | follow), the webhook's secret (encrypted) and the state of
  following;
· `flows.git_managed`: the flow comes from the branch followed (read-only);
· `flow_versions.git_commit`: the commit a version came from;
· `git_follow_files`: the flows' files at the branch's tip, applied or waiting;
· `git_reference_map`: which object of this installation stands for one the files name.

Revision 0055, after 0054 — 2026-12-07.
Forward only, and compatible with the code of the previous version (expand/contract):
see docs/database-migrations.md.
"""
from alembic import op
import sqlalchemy as sa
import sqlmodel  # noqa: F401 — SQLModel's types (AutoString) in the generated columns


revision = '0055'
down_revision = '0054'
branch_labels = None
depends_on = None


def upgrade() -> None:
    op.add_column('git_settings', sa.Column('mode', sqlmodel.sql.sqltypes.AutoString(), server_default='write', nullable=False))
    op.add_column('git_settings', sa.Column('webhook_secret_encrypted', sa.Text(), nullable=True))
    op.add_column('git_settings', sa.Column('follow_commit', sqlmodel.sql.sqltypes.AutoString(), nullable=True))
    op.add_column('git_settings', sa.Column('follow_read_at', sa.DateTime(), nullable=True))
    op.add_column('git_settings', sa.Column('follow_checked_at', sa.DateTime(), nullable=True))
    op.add_column('git_settings', sa.Column('follow_wake_at', sa.DateTime(), nullable=True))
    op.add_column('flows', sa.Column('git_managed', sa.Boolean(), server_default='false', nullable=False))
    op.add_column('flow_versions', sa.Column('git_commit', sqlmodel.sql.sqltypes.AutoString(), nullable=True))
    op.create_table(
        'git_follow_files',
        sa.Column('id', sa.Integer(), nullable=False),
        sa.Column('path', sa.Text(), nullable=False),
        sa.Column('blob', sqlmodel.sql.sqltypes.AutoString(), nullable=False),
        sa.Column('content', sa.Text(), nullable=False),
        sa.Column('flow_id', sa.Integer(), nullable=True),
        sa.Column('commit', sqlmodel.sql.sqltypes.AutoString(), nullable=True),
        sa.Column('subject', sa.Text(), nullable=True),
        sa.Column('applied_blob', sqlmodel.sql.sqltypes.AutoString(), nullable=True),
        sa.Column('error', sa.Text(), nullable=True),
        sa.Column('missing', sa.Text(), nullable=True),
        sa.Column('updated_at', sa.DateTime(), nullable=False),
        sa.Column('applied_at', sa.DateTime(), nullable=True),
        sa.PrimaryKeyConstraint('id'),
        sa.UniqueConstraint('path'),
    )
    op.create_index(op.f('ix_git_follow_files_flow_id'), 'git_follow_files', ['flow_id'], unique=False)
    op.create_table(
        'git_reference_map',
        sa.Column('id', sa.Integer(), nullable=False),
        sa.Column('kind', sqlmodel.sql.sqltypes.AutoString(), nullable=False),
        sa.Column('name', sqlmodel.sql.sqltypes.AutoString(), nullable=False),
        sa.Column('folder', sa.Text(), server_default='[]', nullable=False),
        sa.Column('target_id', sa.Integer(), nullable=False),
        sa.Column('updated_at', sa.DateTime(), nullable=False),
        sa.Column('updated_by', sa.Integer(), nullable=True),
        sa.ForeignKeyConstraint(['updated_by'], ['users.id']),
        sa.PrimaryKeyConstraint('id'),
        sa.UniqueConstraint('kind', 'name', 'folder', name='uq_git_reference_map'),
    )


def downgrade() -> None:
    # forward only (the project's choice): a mistake is fixed by a new revision
    raise NotImplementedError("gateway migrations only go forward")
