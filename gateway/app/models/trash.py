"""The trash: what a deleted object leaves behind for the days it can still be restored
(docs/specs/trash-core.md). Only the Go gateway reads and writes these tables; the models
are here for the migrated schema.
"""
from datetime import datetime, timezone
from typing import Optional

from sqlalchemy import BigInteger, Column, ForeignKey, Index, Integer, Text, UniqueConstraint
from sqlmodel import Field, SQLModel


def _now() -> datetime:
    return datetime.now(timezone.utc)


class TrashItem(SQLModel, table=True):
    """A deleted object. Its rows are no longer in their tables: they are in `trash_rows`,
    and a restore puts them back with their ids.

    `project_id` and `deleted_by` are not keys: the folder and the user may be deleted while
    the object is in the trash, and the item must outlive them to say why it cannot go back.
    """

    __tablename__ = "trash_items"
    __table_args__ = (UniqueConstraint("kind", "object_id", name="uq_trash_item_object"),)

    id: Optional[int] = Field(default=None, primary_key=True)
    kind: str = Field(max_length=32)  # flow, datasource, report, folder, …
    object_id: int
    name: str
    project_id: Optional[int] = Field(default=None, index=True)  # the folder it was in (a folder's parent)
    deleted_by: Optional[int] = None
    deleted_by_label: str = Field(default="", max_length=320, sa_column_kwargs={"server_default": ""})
    deleted_at: datetime = Field(default_factory=_now)
    purge_at: datetime = Field(index=True)  # when it is gone for good
    revision: str = Field(default="", max_length=32, sa_column_kwargs={"server_default": ""})  # the schema's, then
    kept_rows: int = Field(default=0, sa_column_kwargs={"server_default": "0"})
    kept_bytes: int = Field(default=0, sa_column=Column(BigInteger, nullable=False, server_default="0"))


class TrashRow(SQLModel, table=True):
    """What is kept for an item, in the order it was removed: a row that was deleted (its
    columns by name, as JSON) or a column that was emptied (`{"id": …, "was": …}`).

    `row_id` is the id of the row that was removed, or of the row whose column was emptied
    (empty for a table with no whole-number id): by it and the table's name a restore finds,
    without reading the JSON, whether something another object pointed at is in the trash."""

    __tablename__ = "trash_rows"
    __table_args__ = (Index("ix_trash_rows_table_row", "table_name", "row_id"),)

    id: Optional[int] = Field(default=None, sa_column=Column(BigInteger, primary_key=True, autoincrement=True))
    item_id: int = Field(sa_column=Column(Integer, ForeignKey("trash_items.id", ondelete="CASCADE"), nullable=False, index=True))
    table_name: str = Field(max_length=63)
    op: str = Field(max_length=8)  # row | link
    column_name: Optional[str] = Field(default=None, max_length=63)
    row_id: Optional[int] = Field(default=None, sa_column=Column(BigInteger, nullable=True))
    data: str = Field(sa_column=Column(Text, nullable=False))
