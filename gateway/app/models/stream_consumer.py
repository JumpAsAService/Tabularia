"""Consumers of a stream: a topic of a Kafka connection read by a pod of its own and added,
a batch at a time, to a datasource (docs/specs/stream-consumers.md).

Only the Go gateway reads and writes these tables; the models are here so that the migrated
database and the models stay one and the same. The times are naive UTC, as the rest.

- `StreamConsumer`: the object of a folder: the connection and the topic, how a message
  becomes a row (`format`, `columns`), the batch and the rest of its settings (JSON), the
  runtime of its pod (JSON), its state (draft, active, paused), the datasource it feeds. A
  deleted creator takes their consumers with them; the connection and the datasource
  cannot be deleted while a consumer uses them (RESTRICT).
- `StreamOffset`: where a consumer has read up to, one row a partition: the first offset
  that is not in the datasource yet. Moved in the very transaction that moves the
  datasource onto the list with a batch's part, never apart from it.
- `StreamStatus`: what is known of a consumer now: the totals, the last batch, what its pod
  last reported of itself (its lag, its last error) and what the orchestrator last saw of
  the pod in the cluster.
- `StreamEvent`: what happened to a consumer, for the Runs page: started and stopped (by whom),
  failed and recovered (the pod's report or its pod in the cluster). Not its batches.
"""
from datetime import datetime, timezone
from typing import Optional

from sqlalchemy import BigInteger, Column, Index, Text, UniqueConstraint
from sqlmodel import Field, SQLModel


def _now() -> datetime:
    return datetime.now(timezone.utc)


class StreamConsumer(SQLModel, table=True):
    __tablename__ = "stream_consumers"
    __table_args__ = (UniqueConstraint("project_id", "name", name="uq_stream_consumer_project_name"),)

    id: Optional[int] = Field(default=None, primary_key=True)
    name: str = Field(max_length=200)
    description: str = Field(default="", sa_column_kwargs={"server_default": ""})
    project_id: int = Field(foreign_key="projects.id", index=True)
    # a deleted creator takes their consumers with them
    creator_id: int = Field(foreign_key="users.id", index=True, ondelete="CASCADE")
    connection_id: int = Field(foreign_key="connections.id", index=True, ondelete="RESTRICT")
    topic: str = Field(max_length=249)
    format: str = Field(default="json", max_length=16, sa_column_kwargs={"server_default": "json"})  # json | avro
    # the declared columns, JSON [{name, type, path}]
    columns: str = Field(default="[]", sa_column=Column(Text, nullable=False, server_default="[]"))
    # the batch (seconds, rows), where a new consumer starts, when its newest parts are merged (JSON)
    settings: str = Field(default="{}", sa_column=Column(Text, nullable=False, server_default="{}"))
    runtime: str = Field(default="{}", sa_column=Column(Text, nullable=False, server_default="{}"))  # JSON
    state: str = Field(default="draft", max_length=16, sa_column_kwargs={"server_default": "draft"})  # draft | active | paused
    # the datasource it feeds, made with it; it cannot be deleted while the consumer exists
    datasource_id: Optional[int] = Field(default=None, foreign_key="datasources.id", index=True, ondelete="RESTRICT")
    # the datasource of the messages it set aside (docs/specs/stream-rejects.md), made with it;
    # it cannot be deleted while the consumer exists
    rejects_datasource_id: Optional[int] = Field(default=None, foreign_key="datasources.id", index=True, ondelete="RESTRICT")
    # sha-256 of the pod's token, set when the consumer is turned on
    pod_token_hash: Optional[str] = Field(default=None, max_length=64)
    created_at: datetime = Field(default_factory=_now)
    updated_at: datetime = Field(default_factory=_now)


class StreamOffset(SQLModel, table=True):
    __tablename__ = "stream_offsets"

    consumer_id: int = Field(foreign_key="stream_consumers.id", primary_key=True, ondelete="CASCADE")
    partition: int = Field(primary_key=True)
    # the first offset that is not in the datasource yet
    next_offset: int = Field(sa_column=Column(BigInteger, nullable=False))
    updated_at: datetime = Field(default_factory=_now)


class StreamStatus(SQLModel, table=True):
    __tablename__ = "stream_status"

    consumer_id: int = Field(foreign_key="stream_consumers.id", primary_key=True, ondelete="CASCADE")
    batches: int = Field(default=0, sa_column=Column(BigInteger, nullable=False, server_default="0"))
    rows: int = Field(default=0, sa_column=Column(BigInteger, nullable=False, server_default="0"))
    # the messages set aside, in all (docs/specs/stream-rejects.md)
    rejected: int = Field(default=0, sa_column=Column(BigInteger, nullable=False, server_default="0"))
    last_batch_at: Optional[datetime] = None
    last_batch: str = Field(default="{}", sa_column=Column(Text, nullable=False, server_default="{}"))  # JSON
    report: str = Field(default="{}", sa_column=Column(Text, nullable=False, server_default="{}"))  # JSON, the pod's
    reported_at: Optional[datetime] = None
    cluster: str = Field(default="{}", sa_column=Column(Text, nullable=False, server_default="{}"))  # JSON, the orchestrator's
    checked_at: Optional[datetime] = None


class StreamEvent(SQLModel, table=True):
    __tablename__ = "stream_events"
    __table_args__ = (Index("ix_stream_events_consumer_at", "consumer_id", "at"),)
    id: Optional[int] = Field(default=None, primary_key=True)
    consumer_id: int = Field(foreign_key="stream_consumers.id", ondelete="CASCADE")
    kind: str = Field(max_length=16)  # start | stop | failure | recovery
    # where a failure or a recovery was seen: pod (its report) | cluster (the orchestrator's look)
    source: str = Field(default="", max_length=16, sa_column_kwargs={"server_default": ""})
    # who started or stopped it; null for what the pod or the cluster said
    actor_id: Optional[int] = Field(default=None, foreign_key="users.id", ondelete="SET NULL")
    detail: str = Field(default="", sa_column=Column(Text, nullable=False, server_default=""))
    at: datetime = Field(default_factory=_now, index=True)
