"""How often, and with how long a text, a ClickHouse chain asks for its columns (engine/ch_schema.py), and how many levels its
calculated columns add: counts, not times.
Each DESCRIBE used to hold the whole chain so far, and a question of a model with many measures spent its time there."""
from __future__ import annotations

import importlib.util

import pytest

from app.engine.ch_schema import DescribedChain
from app.engine.exceptions import EngineError
from tests import test_semantic_previous_year_oracle as PY

needs_chdb = pytest.mark.skipif(importlib.util.find_spec("chdb") is None, reason="chdb assente")

QUESTION = {"measures": ["Ricavi", "Prima", "Totale", "Quota", "Cumulato", "Precedente", "Prima su totale", "Prima e quota",
                         "Prima e cumulato"], "attributes": [PY.Y]}


FILE = f"file('/tmp/{'x' * 200}.parquet', Parquet)"


class Chain(DescribedChain):
    """Answers every DESCRIBE with one column `a`, or with the error `refuse` says for a text."""

    def __init__(self, refuse=lambda sql: None):
        self.asked: list[str] = []
        self.refuse = refuse

    def _describe(self, sql):
        self.asked.append(sql)
        if error := self.refuse(sql):
            raise error
        return [("a", "Nullable(Int64)")]


@needs_chdb
def test_a_question_of_nine_measures_asks_each_schema_once_and_never_of_the_whole_chain(storage, monkeypatch):
    from app.engine.chdb_engine import ChdbContext

    asked: list[str] = []
    wanted: list[str] = []
    describe, schema_of = ChdbContext._describe, ChdbContext.schema_of
    monkeypatch.setattr(ChdbContext, "_describe", lambda self, sql: asked.append(sql) or describe(self, sql))
    monkeypatch.setattr(ChdbContext, "schema_of", lambda self, sql: wanted.append(sql) or schema_of(self, sql))
    assert len(PY.world(storage, "chdb").rows(QUESTION)) == 3
    assert len(asked) == len(set(wanted)) == 24  # a chain with other steps has another number: this one is what it is today
    assert max(map(len, asked)) < 2500 < max(map(len, wanted))  # the whole chain is 3,700 characters, and a table's columns are few


@needs_chdb
def test_a_step_described_over_a_stand_in_has_the_types_of_the_whole_chain(storage):
    """Nullable or not, low cardinality, decimals, time zones, a constant, a name with a dot and one with a quote."""
    from app.engine.chdb_engine import ChdbContext, ChdbEngine

    session, state = ChdbEngine(storage)._new_session()
    try:
        ctx = ChdbContext(session, storage, [])
        base = ("SELECT 1 AS k, toNullable(toInt64(2)) AS `sales.n`, toLowCardinality('x') AS `it's`, toDecimal64(1.5, 2) AS d, "
                "toDateTime64('2024-01-01 00:00:00', 6, 'UTC') AS t, NULL AS nothing, [toDate32('2024-01-01')] AS days, "
                "CAST('a', 'Enum8(\\'a\\' = 1)') AS e, toFloat32(1) AS f")
        ctx.schema_of(base)
        for ops in ([{"type": "compute", "params": {"columns": [{"name": "z", "expr": "if(k = 1, `sales.n`, d)"}, {"name": "u", "expr": "t"}]}}],
                    [{"type": "filter", "params": {"column": "k", "operator": "eq", "value": 1}},
                     {"type": "group_by", "params": {"by": ["it's", "f"], "aggregations": [
                         {"column": "sales.n", "func": "sum", "alias": "s"}, {"column": "d", "func": "mean", "alias": "m"},
                         {"column": "nothing", "func": "max", "alias": "x"}]}}],
                    [{"type": "rename", "params": {"mapping": {"sales.n": "n"}}}, {"type": "unique", "params": {}}]):
            sql = ctx.apply(base, ops)
            assert ctx.schema_of(sql) == ctx._describe(sql)
    finally:
        session.close()
        ChdbEngine._cleanup([], state)


def test_the_known_input_is_replaced_and_no_text_is_asked_twice():
    chain = Chain()
    for _ in range(2):
        assert chain.columns_of(f"SELECT * FROM {FILE}") == ["a"]
        assert chain.schema_of(f"SELECT a FROM (SELECT * FROM {FILE})") == [("a", "Nullable(Int64)")]
    first, second = chain.asked
    assert first == f"SELECT * FROM {FILE}"
    assert "file(" not in second and "Nullable(Int64)" in second


def test_an_error_is_the_one_of_the_whole_text():
    whole = f"SELECT b FROM (SELECT * FROM {FILE})"
    chain = Chain(lambda sql: EngineError(f"no column b in {sql}") if sql.startswith("SELECT b") else None)
    chain.schema_of(f"SELECT * FROM {FILE}")
    with pytest.raises(EngineError) as e:
        chain.schema_of(whole)
    assert str(e.value) == f"no column b in {whole}"


def test_a_free_query_is_described_whole():
    """A scalar subquery is run while the text is analysed: over an empty stand-in it would answer something else."""
    chain = Chain()
    chain.schema_of(f"SELECT * FROM {FILE}")
    free = f"WITH __tab_input_1 AS (SELECT * FROM {FILE}) SELECT (SELECT max(a) FROM __tab_input_1) AS a FROM __tab_input_1"
    chain.schema_of(free)
    assert chain.asked[-1] == free


def compute(*columns):
    from app.engine.chdb_ops import op_compute

    return op_compute("SELECT x", {"columns": [{"name": n, "expr": e} for n, e in columns]}, Chain())


def test_new_columns_that_do_not_mention_each_other_are_one_level():
    assert compute(("b", "a + 1"), ("c", "COALESCE(a, 0)")) == "SELECT *, (a + 1) AS `b`, (COALESCE(a, 0)) AS `c` FROM (SELECT x)"


@pytest.mark.parametrize("columns", [
    [("b", "a + 1"), ("c", "b * 2")],  # one is made from another
    [("b", "a + z"), ("z", "a * 2")],  # one names a column that comes after it: an error, as ever
    [("b", "rand()"), ("c", "rand()")],  # twice in one SELECT is the same number
    [("b", "arrayJoin([1, a])"), ("c", "arrayJoin([3, a])")],  # twice in one SELECT is one expansion
    [("b", "a + 1"), ("it's", "a + 2")],  # a name that an expression could write in another way
])
def test_the_others_have_a_level_each(columns):
    assert compute(*columns).count("SELECT *, ") == 2


def test_an_existing_column_is_replaced_over_the_new_ones_before_it():
    assert compute(("b", "a + 1"), ("a", "a * 2"), ("c", "a + 3")) == (
        "SELECT *, (a + 3) AS `c` FROM (SELECT * REPLACE ((a * 2) AS `a`) FROM (SELECT *, (a + 1) AS `b` FROM (SELECT x)))")
