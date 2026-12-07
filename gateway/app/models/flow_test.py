from datetime import datetime, timezone
from typing import Optional

from sqlalchemy import Column, ForeignKey, Integer, Text
from sqlmodel import Field, SQLModel


def _now() -> datetime:
    return datetime.now(timezone.utc)


class FlowTest(SQLModel, table=True):
    """A test of a flow (docs/specs/flow-tests.md): test rows standing in for its sources, the
    node checked and what its result must be. Run on the draft from the editor and before every
    publication. Made by the Go gateway; mirrored here for the schema's migrations."""

    __tablename__ = "flow_tests"

    id: Optional[int] = Field(default=None, primary_key=True)
    flow_id: int = Field(sa_column=Column(Integer, ForeignKey("flows.id", ondelete="CASCADE"), nullable=False, index=True))
    name: str
    node_id: str
    # node id → {bucket, key, rows, columns} of its test rows (JSON)
    sources: str = Field(default="{}", sa_column=Column(Text, nullable=False, server_default="{}"))
    expectations: str = Field(default="[]", sa_column=Column(Text, nullable=False, server_default="[]"))
    expected: Optional[str] = Field(default=None, sa_column=Column(Text, nullable=True))
    last_outcome: Optional[str] = Field(default=None, sa_column=Column(Text, nullable=True))
    last_run_at: Optional[datetime] = None
    created_by: Optional[int] = Field(default=None, foreign_key="users.id")
    created_at: datetime = Field(default_factory=_now)
    updated_at: datetime = Field(default_factory=_now)
