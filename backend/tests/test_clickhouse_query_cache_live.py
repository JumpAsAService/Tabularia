"""ClickHouse's query cache for the questions of a semantic model, and the tag that is in the query id, against a real server.

Turned on by CLICKHOUSE_TEST_HOST and CLICKHOUSE_TEST_S3_ENDPOINT (the storage as THE SERVER sees it), as
test_semantic_wide_copy_live.py: the questions read the storage with s3().
"""
from __future__ import annotations

import os
import threading
import time

import pytest

from app.core.config import ClickHouseExternalSettings, get_settings
from app.engine import clickhouse_engine as ce
from app.engine.query_tag import query_tag
from tests.test_semantic_context_oracle import ask, ruled

pytestmark = pytest.mark.skipif(
    not (os.getenv("CLICKHOUSE_TEST_HOST") and os.getenv("CLICKHOUSE_TEST_S3_ENDPOINT")),
    reason="serve un ClickHouse con lo storage (CLICKHOUSE_TEST_HOST, CLICKHOUSE_TEST_S3_ENDPOINT)")


def _cfg() -> ClickHouseExternalSettings:
    return ClickHouseExternalSettings(
        host=os.environ["CLICKHOUSE_TEST_HOST"], port=int(os.getenv("CLICKHOUSE_TEST_PORT", "8123")),
        username=os.getenv("CLICKHOUSE_TEST_USER", "default"), password=os.getenv("CLICKHOUSE_TEST_PASSWORD", ""),
        database=os.getenv("CLICKHOUSE_TEST_DB", "default"), transport="push")


def _world(monkeypatch, seconds: int):
    """The ruled model over the real storage, asked of a server reading it with s3(): with the push transport every question
    loads its own staging table, whose name is another text each time, and there is nothing to keep."""
    from app.engine.cache import StepCache
    from app.utils import get_storage_service
    from tests.fakes import FakeRedis

    monkeypatch.setattr(get_settings().clickhouse_external, "query_cache_seconds", seconds)
    storage = get_storage_service()
    w = ruled(storage, "duckdb")
    cfg = _cfg().model_copy(update={"transport": "s3", "s3_endpoint": os.environ["CLICKHOUSE_TEST_S3_ENDPOINT"]})
    w.engine = ce.ClickHouseEngine(storage=storage, cache=StepCache(storage, redis_client=FakeRedis()), cfg=cfg)
    w.engine_name = "clickhouse"
    return w


def _reads_since(client, since: float) -> int:
    client.command("SYSTEM FLUSH LOGS")
    return int(client.command(
        "SELECT count() FROM system.query_log WHERE type = 'QueryFinish' AND query_cache_usage = 'Read' "
        f"AND event_time_microseconds >= fromUnixTimestamp64Micro({int(since * 1e6)})"))


def test_the_same_question_is_served_again_and_two_people_never_share_an_answer(monkeypatch):
    w = _world(monkeypatch, 60)
    client = w.engine._client()
    q = (["Totale"], ["Regione"])
    t0 = time.time()  # the server runs on this machine: what an earlier test left in its log is before this
    first = ask(w, "nordista", *q)
    assert first == [{"Regione": "Nord", "Totale": 380.0}]
    boss = ask(w, "boss", *q)
    assert {r["Regione"]: r["Totale"] for r in boss} == {"Nord": 580.0, "Sud": 580.0}  # his own values, never the first one's
    reads_after_boss = _reads_since(client, t0)
    again = ask(w, "nordista", *q)
    assert again == first
    # the second ask of the same person was answered by the cache; another person's was not
    assert _reads_since(client, t0) > reads_after_boss
    assert reads_after_boss == 0


def test_without_the_setting_nothing_is_kept(monkeypatch):
    w = _world(monkeypatch, 0)
    client = w.engine._client()
    t0 = time.time()  # the server runs on this machine: what an earlier test left in its log is before this
    ask(w, "nordista", ["Totale"], ["Regione"])
    ask(w, "nordista", ["Totale"], ["Regione"])
    assert _reads_since(client, t0) == 0


def test_the_tag_in_the_query_id_still_lets_the_server_kill_the_work():
    ctx = ce.ClickHouseContext(ce.ClickHouseEngine(cfg=_cfg())._client(), None, _cfg(), [])
    with query_tag("tab-prev:live-kill"):
        slow = ce.ClickHouseContext(ctx.client, None, _cfg(), [])
    outcome: dict = {}

    def run():
        try:
            slow._rows("SELECT count() FROM numbers(100000000000) WHERE NOT ignore(sipHash64(number))")
            outcome["ended"] = "finished"
        except Exception as e:  # noqa: BLE001
            outcome["ended"] = str(e)[:200]

    th = threading.Thread(target=run)
    t0 = time.time()
    th.start()
    time.sleep(1.5)
    ce.ClickHouseEngine(cfg=_cfg()).kill_tagged("tab-prev:live-kill")
    th.join(20)
    assert not th.is_alive() and time.time() - t0 < 20
    assert "QUERY_WAS_CANCELLED" in outcome["ended"] or "cancel" in outcome["ended"].lower() or "Code: 394" in outcome["ended"]
