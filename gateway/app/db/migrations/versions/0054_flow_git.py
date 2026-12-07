"""Flows written to Git (docs/specs/flow-git.md, «The migration», approved by the owner on
2026-12-07).

Only additions:
· `git_settings`: the installation's Git repository (one row), off until an administrator
  configures it; the token encrypted;
· `git_outbox`: the commits waiting to be written, queued with the publication they record;
· `flows.git_path`: where the flow's file was last written in the repository.

Revision 0054, after 0053 — 2026-12-07.
Forward only, and compatible with the code of the previous version (expand/contract):
see docs/database-migrations.md.
"""
from alembic import op
import sqlalchemy as sa
import sqlmodel  # noqa: F401 — SQLModel's types (AutoString) in the generated columns


revision = '0054'
down_revision = '0053'
branch_labels = None
depends_on = None


def upgrade() -> None:
    op.create_table(
        'git_settings',
        sa.Column('id', sa.Integer(), nullable=False),
        sa.Column('enabled', sa.Boolean(), server_default='false', nullable=False),
        sa.Column('url', sqlmodel.sql.sqltypes.AutoString(), server_default='', nullable=False),
        sa.Column('branch', sqlmodel.sql.sqltypes.AutoString(), server_default='main', nullable=False),
        sa.Column('username', sqlmodel.sql.sqltypes.AutoString(), server_default='git', nullable=False),
        sa.Column('token_encrypted', sa.Text(), nullable=True),
        sa.Column('folder', sqlmodel.sql.sqltypes.AutoString(), server_default='tabularia', nullable=False),
        sa.Column('updated_at', sa.DateTime(), nullable=False),
        sa.Column('updated_by', sa.Integer(), nullable=True),
        sa.Column('last_commit', sqlmodel.sql.sqltypes.AutoString(), nullable=True),
        sa.Column('last_commit_at', sa.DateTime(), nullable=True),
        sa.Column('last_error', sa.Text(), nullable=True),
        sa.Column('last_error_at', sa.DateTime(), nullable=True),
        sa.ForeignKeyConstraint(['updated_by'], ['users.id']),
        sa.PrimaryKeyConstraint('id'),
    )
    op.create_table(
        'git_outbox',
        sa.Column('id', sa.Integer(), nullable=False),
        sa.Column('kind', sqlmodel.sql.sqltypes.AutoString(), nullable=False),
        sa.Column('flow_id', sa.Integer(), nullable=True),
        sa.Column('path', sqlmodel.sql.sqltypes.AutoString(), nullable=True),
        sa.Column('old_path', sqlmodel.sql.sqltypes.AutoString(), nullable=True),
        sa.Column('content', sa.Text(), nullable=True),
        sa.Column('message', sa.Text(), server_default='', nullable=False),
        sa.Column('author_name', sqlmodel.sql.sqltypes.AutoString(), nullable=True),
        sa.Column('author_email', sqlmodel.sql.sqltypes.AutoString(), nullable=True),
        sa.Column('created_at', sa.DateTime(), nullable=False),
        sa.Column('done_at', sa.DateTime(), nullable=True),
        sa.Column('commit_sha', sqlmodel.sql.sqltypes.AutoString(), nullable=True),
        sa.Column('attempts', sa.Integer(), server_default='0', nullable=False),
        sa.Column('next_try_at', sa.DateTime(), nullable=True),
        sa.Column('last_error', sa.Text(), nullable=True),
        sa.PrimaryKeyConstraint('id'),
    )
    op.create_index(op.f('ix_git_outbox_flow_id'), 'git_outbox', ['flow_id'], unique=False)
    op.create_index(op.f('ix_git_outbox_done_at'), 'git_outbox', ['done_at'], unique=False)
    op.add_column('flows', sa.Column('git_path', sqlmodel.sql.sqltypes.AutoString(), nullable=True))


def downgrade() -> None:
    # forward only (the project's choice): a mistake is fixed by a new revision
    raise NotImplementedError("gateway migrations only go forward")
