from datetime import datetime, timezone
from typing import Optional

from sqlalchemy import Column, Text
from sqlmodel import Field, SQLModel


def _now() -> datetime:
    return datetime.now(timezone.utc)


class GitSettings(SQLModel, table=True):
    """The installation's Git repository (docs/specs/flow-git.md): one row, id 1, written by an
    administrator. Off until it is configured. The token is encrypted as the connections'
    passwords are. Made by the Go gateway; mirrored here for the schema's migrations."""

    __tablename__ = "git_settings"

    id: Optional[int] = Field(default=None, primary_key=True)
    enabled: bool = Field(default=False, sa_column_kwargs={"server_default": "false"})
    url: str = Field(default="", sa_column_kwargs={"server_default": ""})
    branch: str = Field(default="main", sa_column_kwargs={"server_default": "main"})
    username: str = Field(default="git", sa_column_kwargs={"server_default": "git"})
    token_encrypted: Optional[str] = Field(default=None, sa_column=Column(Text, nullable=True))
    folder: str = Field(default="tabularia", sa_column_kwargs={"server_default": "tabularia"})
    updated_at: datetime = Field(default_factory=_now)
    updated_by: Optional[int] = Field(default=None, foreign_key="users.id")
    # the latest outcome of the writing loop
    last_commit: Optional[str] = None
    last_commit_at: Optional[datetime] = None
    last_error: Optional[str] = Field(default=None, sa_column=Column(Text, nullable=True))
    last_error_at: Optional[datetime] = None


class GitOutbox(SQLModel, table=True):
    """A commit waiting to be written (docs/specs/flow-git.md): queued in the same transaction
    as the publication (or the trash's move) it records, written in order by the orchestrator.
    kind: write | remove | all (every published flow: content is a JSON object path → file)."""

    __tablename__ = "git_outbox"

    id: Optional[int] = Field(default=None, primary_key=True)
    kind: str
    # no foreign key: a flow deleted for good keeps its entry
    flow_id: Optional[int] = Field(default=None, index=True)
    path: Optional[str] = None
    old_path: Optional[str] = None
    content: Optional[str] = Field(default=None, sa_column=Column(Text, nullable=True))
    message: str = Field(default="", sa_column=Column(Text, nullable=False, server_default=""))
    author_name: Optional[str] = None
    author_email: Optional[str] = None
    created_at: datetime = Field(default_factory=_now)
    done_at: Optional[datetime] = Field(default=None, index=True)
    commit_sha: Optional[str] = None
    attempts: int = Field(default=0, sa_column_kwargs={"server_default": "0"})
    next_try_at: Optional[datetime] = None
    last_error: Optional[str] = Field(default=None, sa_column=Column(Text, nullable=True))
