"""What keeps a model's work inside its limits: the time it is given, on the engines whose thread cannot be interrupted while
it waits; the one chDB session a process may hold; the length of the text; and the event loop, which none of it may stop."""
from __future__ import annotations

import asyncio
import importlib.util
import os
import threading
import time

import polars as pl
import pytest

from app.engine.query_tag import current_query_time, query_cache, query_tag, query_time
from app.reports import tile_cache
from app.semantic import service
from app.semantic.deadline import Overrun, deadline
from tests import semantic_fixtures as F
from tests.conftest import upload_df
from tests.test_semantic_compile import ruled

HAS_CHDB = importlib.util.find_spec("chdb") is not None
chdb_only = pytest.mark.skipif(not HAS_CHDB, reason="chdb assente")
server_only = pytest.mark.skipif(not os.getenv("CLICKHOUSE_TEST_HOST"), reason="serve un ClickHouse (CLICKHOUSE_TEST_HOST)")
QUESTION = {"measures": ["Righe"], "attributes": ["Regione"]}


def on(storage, engine: str):
    w = ruled(storage, "Regione")
    w.engine_name, w.engine = engine, F.engine_named(engine, storage)
    return w


def asked_by(w, login: str) -> dict:
    return {"semantic": w.payload(QUESTION, asker={"login": login}, permissions=w.permissions)}


# ── the time ─────────────────────────────────────────────────────────────────
def test_the_time_left_shrinks_the_whole_does_not_and_an_inner_block_never_gets_more():
    assert current_query_time() is None and current_query_time(whole=True) is None
    with query_time(100):
        assert current_query_time() == 101 and current_query_time(whole=True) == 101
        with query_time(1000):
            assert current_query_time() == 101
        with query_time(5):
            assert current_query_time() == 6
        assert current_query_time() == 101
    with query_time(0.01):
        time.sleep(0.05)
        assert current_query_time() == 1  # over: never 0, which is «no limit» for the engines
    assert current_query_time() is None


def test_the_time_is_undone_after_a_deadline_that_fired():
    with pytest.raises(Overrun):
        with deadline(0.05):
            while True:
                time.sleep(0.01)
    assert current_query_time() is None


def test_a_statement_of_clickhouse_has_the_time_left_and_never_more_than_it_had():
    from app.core.config import ClickHouseExternalSettings
    from app.engine.clickhouse_engine import _QUERY_CACHE_SETTINGS, ClickHouseContext
    from tests.test_clickhouse_tuning import _Client

    def limit(client, extra=None, **cfg):
        context = ClickHouseContext(client=client, storage=None, cfg=ClickHouseExternalSettings(host="h", **cfg), tmp=[])
        return context._sent(extra).get("max_execution_time")

    known = _Client(["max_execution_time"])
    assert limit(known) is None  # no deadline: the server's own limit
    with query_time(50):
        assert limit(known) == 51
        assert limit(known, max_execution_time=20) == 20 and limit(known, max_execution_time=900) == 51
        assert limit(known, {"max_execution_time": 8}) == 8 and limit(known, {"max_execution_time": 600}) == 51
        assert limit(_Client(["max_execution_time"], readonly=["max_execution_time"])) is None
        assert limit(None) is None
    # with the query cache on, the settings are in its key: the number is the same whenever the statement is sent
    with query_time(1), query_cache(60):
        time.sleep(1.1)
        assert limit(_Client(["max_execution_time", *_QUERY_CACHE_SETTINGS])) == 2
        assert limit(known) == 1


HEAVY = "SELECT count() AS n FROM self AS x JOIN self AS y ON x.k = y.k JOIN self AS z ON y.k = z.k WHERE cityHash64(x.a, y.a, z.a) % 7 = 1"


@pytest.mark.parametrize("engine", [pytest.param("chdb", marks=chdb_only), pytest.param("clickhouse", marks=server_only)])
def test_a_query_that_never_ends_is_stopped_when_the_time_is_over(storage, engine):
    eng = F.engine_named(engine, storage)
    source = upload_df(storage, pl.DataFrame({"a": list(range(6000)), "k": [1] * 6000}), "datasets/heavy.parquet")  # 216 billion combinations
    started = time.monotonic()
    with pytest.raises(Overrun):
        with query_tag("tab-model:heavy"), deadline(2):
            eng.preview(source, [{"type": "sql", "params": {"query": HEAVY}}], limit=5, use_cache=False)
    assert time.monotonic() - started < 15
    assert eng.preview(source, [], limit=2, use_cache=False).row_count == 2  # and the engine answers who comes next


# ── one chDB session at a time ───────────────────────────────────────────────
@chdb_only
def test_the_key_of_a_question_is_the_same_from_threads_that_ask_together(storage, monkeypatch):
    w = on(storage, "chdb")
    monkeypatch.setattr(service, "default_engines", w.engines)
    spec = asked_by(w, "carol")
    alone = tile_cache.rows_hash(spec, 1000)
    keys: list[str] = []
    threads = [threading.Thread(target=lambda: keys.append(tile_cache.rows_hash(spec, 1000))) for _ in range(5)]
    for t in threads:
        t.start()
    for t in threads:
        t.join()
    assert keys == [alone] * 5  # a key that could not be computed is one of its own, and nothing is ever served from it


@chdb_only
def test_whoever_waits_for_the_session_can_run_out_of_time_and_the_turn_is_not_lost(storage):
    from app.engine import chdb_engine

    held, leave = threading.Event(), threading.Event()

    def hold():
        with chdb_engine._alone():
            held.set()
            leave.wait(20)

    other = threading.Thread(target=hold)
    other.start()
    held.wait(5)
    try:
        started = time.monotonic()
        with pytest.raises(Overrun):
            with deadline(0.3):
                with chdb_engine._alone():
                    pytest.fail("the session was given to two")
        assert time.monotonic() - started < 5
    finally:
        leave.set()
        other.join()
    taken: list[bool] = []
    t = threading.Thread(target=lambda: taken.append(chdb_engine._ONE_SESSION.acquire(timeout=5) and not chdb_engine._ONE_SESSION.release()))
    t.start()
    t.join()
    assert taken == [True]


# ── the text ─────────────────────────────────────────────────────────────────
@pytest.mark.parametrize("engine", ["duckdb", pytest.param("chdb", marks=chdb_only), pytest.param("clickhouse", marks=server_only)])
def test_who_covers_whom_is_answered_with_thousands_of_long_values(storage, engine):
    w = on(storage, engine)
    values = [f"cliente {i:06d} ".ljust(40, "x") for i in range(9000)]  # past the 256 KiB a server reads by default
    perms = upload_df(storage, pl.DataFrame({"utente": ["own"] * 9000 + ["same"] * 9000 + ["less"] * 8999,
                                             "regione": values * 2 + values[1:]}), "datasets/long_perms.parquet")
    out = service.covers_payload({"model": w.model, "engine": engine, "permissions": [{"source": {"bucket": perms.bucket, "key": perms.key}}],
                                  "owner": {"login": "own"}, "recipients": [{"login": "same"}, {"login": "less"}]}, w.engines)
    assert {r["recipient"]: (r["covers"], r.get("missing")) for r in out["recipients"]} == {"same": (True, 0), "less": (False, 1)}


# ── the event loop ───────────────────────────────────────────────────────────
def test_the_choices_of_a_parameter_read_no_engine_on_the_event_loop(storage, monkeypatch):
    w = on(storage, "duckdb")
    threads: list[threading.Thread] = []

    class Watched:
        def __getattr__(self, name):
            return getattr(w.engine, name)

        def preview(self, *a, **k):
            threads.append(threading.current_thread())
            return w.engine.preview(*a, **k)

    monkeypatch.setattr(service, "default_engines", lambda name: Watched())
    request = {"definition": {"v": 1, "datasets": [{"name": "m"}]}, "dataset": "m", "datasets": {"m": asked_by(w, "carol")}, "value": "[Regione]"}

    async def go():
        return threading.current_thread(), await tile_cache.choices(request, {"refresh_seconds": 60}, lambda task, left: {"choices": []})

    loop_thread, answer = asyncio.run(go())
    assert answer == {"choices": []}
    assert threads and loop_thread not in threads  # the permissions were read, by another thread
