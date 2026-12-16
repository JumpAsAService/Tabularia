"""A question with a long list of values (a row rule may hold 10,000) is written in every branch of the chain: its text goes
past ClickHouse's default `max_query_size` (256 KiB). The question's own read raises it, and a text past what that is raised
to is refused with a message of its own. Small data; the lists are long, the tables are not."""
from __future__ import annotations

import importlib.util
import json
import os

import polars as pl
import pytest

from app.engine.query_tag import current_query_size, query_size
from app.semantic import compile as semcompile
from app.semantic.model import ModelError
from tests import semantic_fixtures as F
from tests import test_semantic_prefilter as P

ENGINES = P.ENGINES
HAS_CHDB = importlib.util.find_spec("chdb") is not None


RULE = [{"attribute": "Regione", "permissions": {"datasource_id": 90, "who": "utente", "value": "regione"}}]


def ruled(storage, engine: str, n: int, width: int = 40):
    """A model with a row rule and a person whose permissions hold `n` long values (a rule may hold 10,000): the world, and what
    a question as that person needs. The values are written in every branch of the chain."""
    values = ["Italia", "Francia", *(f"region number {i:05d} " + "x" * (width - 22) for i in range(n - 2))]
    perms = pl.DataFrame({"utente": ["big"] * len(values) + ["small"], "regione": [*values, "Italia"]})
    w = P.world(storage, engine, row_rules=RULE)
    sources = F.upload_all(storage, perm0=perms)
    return w, {"asker": {"login": "big"}, "permissions": [{"source": {"bucket": s.bucket, "key": s.key}} for s in sources.values()]}


QUESTION = {"measures": ["Ricavi", "Quota", "Totale", "Senza filtri"], "attributes": ["Regione"]}


@pytest.mark.skipif(not HAS_CHDB, reason="chdb assente")
def test_ten_thousand_long_values_with_a_percent_give_the_answer_duckdb_gives(storage):
    w, extra = ruled(storage, "chdb", 10_000)
    ops = w.compile(QUESTION, engine="chdb", **extra)["plan"]["operations"]
    assert len(json.dumps(ops)) > 256 * 1024 * 2  # the text the server must read is well past its default limit
    got = P.same(w, QUESTION, **extra)
    dw, dextra = ruled(storage, "duckdb", 10_000)
    assert got == P.same(dw, QUESTION, **dextra)
    assert got and "refused" not in str(got)  # and it is an answer, of the rows of Italia and Francia


def test_the_limit_is_raised_only_for_a_question_of_a_model():
    assert current_query_size() == 0
    with query_size(semcompile.MAX_QUERY_SIZE):
        assert current_query_size() == 8 * 1024 * 1024
    assert current_query_size() == 0


@pytest.mark.skipif(not HAS_CHDB, reason="chdb assente")
def test_the_chdb_session_of_a_question_has_the_raised_limit_and_the_others_do_not():
    def limit() -> str:
        sess, state = _session()
        try:
            return str(sess.query("SELECT getSetting('max_query_size')", "CSV")).strip()
        finally:
            import shutil
            shutil.rmtree(state, ignore_errors=True)

    with query_size(semcompile.MAX_QUERY_SIZE):
        assert limit() == str(semcompile.MAX_QUERY_SIZE)
    assert limit() == str(262144)


def _session():
    from app.engine.chdb_engine import ChdbEngine

    eng = ChdbEngine.__new__(ChdbEngine)
    return ChdbEngine._new_session(eng)


@pytest.mark.parametrize("engine", P.ENGINES[1:])
def test_a_question_whose_text_is_past_the_cap_is_refused_with_a_clear_message(storage, engine, monkeypatch):
    w, extra = ruled(storage, engine, 1000)
    monkeypatch.setattr(semcompile, "MAX_FILTER_TEXT", 20_000)
    with pytest.raises(ModelError, match="too long for the engine.*at most 20,000 are allowed"):
        w.compile(QUESTION, engine=engine, **extra)


def test_duckdb_has_no_cap_on_the_text(storage, monkeypatch):
    w, extra = ruled(storage, "duckdb", 1000)
    monkeypatch.setattr(semcompile, "MAX_FILTER_TEXT", 20_000)
    w.compile(QUESTION, engine="duckdb", **extra)


def test_a_clickhouse_server_gets_the_raised_limit_only_for_a_long_statement_inside_a_question():
    from app.core.config import ClickHouseExternalSettings
    from app.engine.clickhouse_engine import ClickHouseContext
    from tests.test_clickhouse_tuning import _Client

    cfg = ClickHouseExternalSettings(host="h")
    long, short = "SELECT '" + "x" * 300_000 + "'", "SELECT 1"
    known = _Client(["max_query_size"])

    def sent(client, sql):
        return ClickHouseContext(client=client, storage=None, cfg=cfg, tmp=[])._sent(sql=sql)

    assert "max_query_size" not in sent(known, long)  # outside a question: the server's own limit
    with query_size(semcompile.MAX_QUERY_SIZE):
        assert sent(known, long)["max_query_size"] == semcompile.MAX_QUERY_SIZE
        assert "max_query_size" not in sent(known, short)  # a short statement is sent as it was
        # a server that does not let this user change it, or does not say, is not asked
        assert "max_query_size" not in sent(_Client(["max_query_size"], readonly=["max_query_size"]), long)
        assert "max_query_size" not in sent(_Client(["max_threads"]), long)
        assert "max_query_size" not in sent(None, long)
