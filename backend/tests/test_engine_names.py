"""The family of an engine's id (docs/specs/clickhouse-servers.md): an additional ClickHouse server is a
ClickHouse for the dialect and for what it can do, and itself for the cache. The gateway's cases:
gateway-go/internal/enginepolicy/family_test.go."""
import json
import re

import pytest

from app.core import release
from app.core.engine_names import engine_family, server_name
from app.engine import EngineError, get_engine
from app.engine.cache import plan_hashes, source_fingerprint
from app.semantic import compile as semcompile
from app.semantic import sqltext
from app.semantic.model import ModelError

ENGINES = ("polars", "duckdb", "chdb", "clickhouse", "bigquery")
NOT_SERVERS = ("", "clickhouse:", "clickhouse:a", "clickhouse:Night", "clickhouse:a_b", "clickhouse:1a",
               "clickhouse:abcdefghijklmnopqrstuvwxy", "clickhouse:ab\n", "clickhouse:ab:cd", "duckdb:nightly",
               "clickhousex", " clickhouse:ab")


@pytest.mark.parametrize("engine", ["clickhouse:nightly", "clickhouse:a1", "clickhouse:night-2", "clickhouse:abcdefghijklmnopqrstuvwx"])
def test_an_additional_server_is_a_clickhouse(engine):
    assert engine_family(engine) == "clickhouse"
    assert server_name(engine) == engine.split(":")[1]


@pytest.mark.parametrize("engine", [*ENGINES, *NOT_SERVERS])
def test_every_other_id_stays_itself(engine):
    assert engine_family(engine) == engine
    assert server_name(engine) is None


def test_the_fingerprints_of_today_do_not_move(monkeypatch):
    """Written out: an upgrade that moved them would empty everybody's cache without saying it."""
    monkeypatch.setattr(release, "current", lambda: "9.9.9")
    said = {e: source_fingerprint(e, "b", "k.parquet") for e in ENGINES}
    assert said == {"polars": "polars@9.9.9:b/k.parquet", "duckdb": "duckdb@9.9.9:b/k.parquet", "chdb": "chdb@9.9.9:b/k.parquet",
                    "clickhouse": "clickhouse.2@9.9.9:b/k.parquet", "bigquery": "bigquery@9.9.9:b/k.parquet"}


def test_two_servers_share_no_cached_step(monkeypatch):
    monkeypatch.setattr(release, "current", lambda: "9.9.9")
    ids = ("clickhouse", "clickhouse:nightly", "clickhouse:people")
    assert source_fingerprint("clickhouse:nightly", "b", "k") == "clickhouse.2:nightly@9.9.9:b/k"
    steps = [plan_hashes(source_fingerprint(e, "b", "k"), [{"type": "limit", "params": {"n": 5}}])[-1] for e in ids]
    assert len(set(steps)) == len(ids)


def test_a_model_is_written_for_the_dialect_and_keeps_its_server():
    assert semcompile.check_engine("clickhouse:nightly") == "clickhouse:nightly"
    text = 'CAST("d" AS TIMESTAMP)'
    assert sqltext.for_engine(text, "clickhouse:nightly") == sqltext.for_engine(text, "clickhouse") != text
    for bad in ("clickhouse:", "clickhouse:A", "duckdb:nightly"):
        with pytest.raises(ModelError, match="cannot run on"):
            semcompile.check_engine(bad)


def test_a_long_question_is_refused_on_an_additional_server_too():
    ops = [{"type": "filter", "params": {"values": "x" * (semcompile.MAX_FILTER_TEXT + 1)}}]
    assert len(json.dumps(ops)) > semcompile.MAX_FILTER_TEXT
    for engine in ("clickhouse", "clickhouse:nightly", "chdb"):
        with pytest.raises(ModelError, match="too long"):
            semcompile._check_text_size(ops, engine)
    for engine in ("duckdb", "bigquery", None):
        semcompile._check_text_size(ops, engine)


def test_a_server_nobody_defined_is_not_an_engine():
    with pytest.raises(EngineError, match=re.escape("clickhouse:nightly")):
        get_engine("clickhouse:nightly")
