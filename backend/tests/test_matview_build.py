"""The CREATE of the server's copy with indexes (ClickHouseContext.matview_build), against a context that has no
server: what it asks, in which order, and how it falls back when the server refuses the indexes."""
from __future__ import annotations

import pytest

from app.engine.base import DataSource
from app.engine.clickhouse_engine import ClickHouseContext, _is_text_type
from app.engine.exceptions import EngineError

SRC = DataSource(bucket="b", key="datasets/wide.parquet")
COLS = [("Regione", "Nullable(String)"), ("Cliente", "Nullable(String)"), ("Giorno", "Nullable(Date32)"), ("Importo", "Nullable(Float64)")]
INDEXES = {"minmax": ["Giorno", "Importo", "nowhere"], "bloom": ["Regione", "Cliente", "Giorno"]}


class Recorded(ClickHouseContext):
    """A context with no client: it notes the statements and refuses the CREATEs `refuse` says."""

    def __init__(self, refuse=lambda sql, n: False, counts=None):
        self.statements: list[str] = []
        self.refuse, self.counts = refuse, counts
        self.creates = 0

    def read_fn(self, source):
        return "s3_src"

    def schema_of(self, sql):
        return COLS

    def _distinct_counts(self, s3, columns):
        return self.counts if self.counts is not None else {"Regione": 3, "Cliente": 5000}

    def matview_exists(self, db, table):
        return False

    def command(self, sql, settings=None):
        self.statements.append(sql)
        if sql.startswith("CREATE"):
            self.creates += 1
            if self.refuse(sql, self.creates):
                raise EngineError("Code: 44. the index is refused")


def creates(ctx):
    return [s for s in ctx.statements if s.startswith("CREATE")]


def test_the_indexes_are_made_with_names_of_their_own_and_the_text_kind_follows_the_values():
    ctx = Recorded()
    ctx.matview_build("db", "t", SRC, [" Giorno "], INDEXES)
    [create] = creates(ctx)
    assert "ORDER BY (`Giorno`)" in create
    assert "INDEX ix_0 `Giorno` TYPE minmax GRANULARITY 4" in create and "INDEX ix_1 `Importo` TYPE minmax" in create
    assert "INDEX ix_2 `Regione` TYPE set(256) GRANULARITY 4" in create  # 3 values
    assert "INDEX ix_3 `Cliente` TYPE bloom_filter(0.01) GRANULARITY 4" in create  # 5000
    assert "nowhere" not in create and create.count("INDEX") == 4  # no column that is not there, no bloom on a date


def test_when_the_values_cannot_be_counted_every_text_column_gets_a_bloom_filter():
    ctx = Recorded(counts={})
    ctx.matview_build("db", "t", SRC, None, {"minmax": [], "bloom": ["Regione"]})
    assert "TYPE bloom_filter(0.01)" in creates(ctx)[0] and "set(" not in creates(ctx)[0]


def test_a_refused_create_is_tried_without_the_text_indexes_then_without_any_each_in_a_table_of_its_own():
    ctx = Recorded(refuse=lambda sql, n: n < 3)
    ctx.matview_build("db", "t", SRC, ["Giorno"], INDEXES)
    first, second, third = creates(ctx)
    assert "set(256)" in first and "TYPE minmax" in first
    assert "set(256)" not in second and "bloom" not in second and "TYPE minmax" in second
    assert "INDEX" not in third
    names = [s.split()[2] for s in (first, second, third)]
    assert len(set(names)) == 3  # a name for each try
    assert any(s.startswith("INSERT INTO") and names[2] in s for s in ctx.statements)
    assert any(s.startswith("RENAME") for s in ctx.statements)


def test_a_server_that_refuses_even_the_plain_table_fails_the_build():
    ctx = Recorded(refuse=lambda sql, n: True)
    with pytest.raises(EngineError):
        ctx.matview_build("db", "t", SRC, ["Giorno"], INDEXES)
    assert len(creates(ctx)) == 3


def test_an_interruption_is_not_retried_without_indexes():
    from app.engine import clickhouse_engine as ce

    class Stopped(Exception):
        pass

    ctx = Recorded(refuse=lambda sql, n: (_ for _ in ()).throw(Stopped()))
    orig = ce.was_interrupted
    ce.was_interrupted = lambda e: isinstance(e, Stopped)
    try:
        with pytest.raises(Stopped):
            ctx.matview_build("db", "t", SRC, ["Giorno"], INDEXES)
    finally:
        ce.was_interrupted = orig
    assert len(creates(ctx)) == 1


@pytest.mark.parametrize("typ,text", [("String", True), ("Nullable(String)", True), ("LowCardinality(Nullable(String))", True),
                                      ("Nullable(LowCardinality(String))", True), ("FixedString(3)", True), ("Nullable(Date32)", False),
                                      ("LowCardinality(Nullable(Int64))", False)])
def test_what_is_text(typ, text):
    assert _is_text_type(typ) is text
