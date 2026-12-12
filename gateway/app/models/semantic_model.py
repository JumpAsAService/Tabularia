"""Semantic models: what the data means, kept as an object of a folder with its versions
(docs/specs/semantic-models.md). Only the Go gateway reads and writes these tables
(gateway-go/internal/semanticmodels); the classes are here so that the migrated database and the
models stay one and the same. Times are naive UTC, as in the other tables of the gateway.

- `SemanticModel`: the object — name (unique in its folder), description, folder, owner, the
  `draft` being edited (JSON), the version consumers use and whose authority it reads with
  (`published_version`, `published_by`; NULL: never published), the datasource a run of a
  materialized model wrote, its own schedule (as a SQL script's), the result of the last check
  of its keys and `deleted_at`. Who sees it: VIEW on its folder.
- `SemanticModelVersion`: every publish writes one, never changed after; an older one can be
  restored into the draft. `content` is the model's JSON.
"""
from datetime import datetime, timezone
from typing import Optional

from sqlalchemy import Column, Text, UniqueConstraint
from sqlmodel import Field, SQLModel


def _now() -> datetime:
    return datetime.now(timezone.utc).replace(tzinfo=None)


class SemanticModel(SQLModel, table=True):
    __tablename__ = "semantic_models"
    __table_args__ = (UniqueConstraint("project_id", "name", name="uq_semantic_model_project_name"),)

    id: Optional[int] = Field(default=None, primary_key=True)
    name: str
    description: str = Field(default="", sa_column=Column(Text, nullable=False, server_default=""))
    project_id: int = Field(foreign_key="projects.id", index=True)
    owner_id: Optional[int] = Field(default=None, foreign_key="users.id")
    draft: str = Field(sa_column=Column(Text, nullable=False))  # the model JSON being edited
    published_version: Optional[int] = None  # NULL: never published
    published_by: Optional[int] = Field(default=None, foreign_key="users.id")  # whose authority a question reads with
    # the datasource the last run of a materialized model wrote (no key: the datasource is the
    # person's to delete, and the next run makes it again)
    materialized_datasource_id: Optional[int] = None
    run_schedule: Optional[str] = None  # 5-field cron, as a SQL script's
    run_scheduled_by: Optional[int] = Field(default=None, foreign_key="users.id")
    next_run_at: Optional[datetime] = Field(default=None, index=True)
    last_check: Optional[str] = Field(default=None, sa_column=Column(Text, nullable=True))  # JSON: when the keys were checked, what repeated
    created_at: datetime = Field(default_factory=_now)
    updated_at: datetime = Field(default_factory=_now)
    deleted_at: Optional[datetime] = None  # unused by the trash (it keeps rows apart); kept for the spec's column


class SemanticModelVersion(SQLModel, table=True):
    __tablename__ = "semantic_model_versions"
    __table_args__ = (UniqueConstraint("model_id", "version", name="uq_semantic_model_version"),)

    id: Optional[int] = Field(default=None, primary_key=True)
    model_id: int = Field(foreign_key="semantic_models.id", index=True)
    version: int  # 1, 2, 3… per model, one per publish
    content: str = Field(sa_column=Column(Text, nullable=False))  # the model JSON as published
    note: str = ""  # a stable English code the interface translates: "published", "restored from v2"
    created_at: datetime = Field(default_factory=_now)
    created_by: Optional[int] = Field(default=None, foreign_key="users.id")
