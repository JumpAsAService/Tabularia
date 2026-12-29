"""The rule tuning the threads of the ClickHouse engine's Parquet reads.

The when (which queries) and the how much (how many threads) are two pure functions,
tested here without a server. The real gain was measured end to end on Scaleway.
"""
import os

import pytest

from app.engine.base import Operation
from app.engine.clickhouse_engine import _effective_scan_threads, _needs_scan_tuning


def _ops(*types):
    return [Operation(type=t, params={}) for t in types]


# ── when: only the chains that make a full scan ────────────────────────
def test_a_plain_projection_with_limit_is_not_tuned():
    # the viewer's table view: with too many threads it SLOWS DOWN, it is left alone
    assert _needs_scan_tuning(_ops("filter", "select", "compute")) is False


def test_an_aggregation_is_tuned():
    assert _needs_scan_tuning(_ops("filter", "group_by")) is True


def test_pivot_sort_join_are_tuned():
    for t in ("pivot", "unpivot", "sort", "join", "union", "unique", "sql"):
        assert _needs_scan_tuning(_ops(t)) is True, t


def test_it_reads_the_type_from_plain_dicts_too():
    assert _needs_scan_tuning([{"type": "group_by", "params": {}}]) is True
    assert _needs_scan_tuning([{"type": "filter", "params": {}}]) is False


def test_an_empty_chain_is_not_tuned():
    assert _needs_scan_tuning([]) is False


# ── how much: raises, never lowers; can be switched off ───────────────────────────────────
def test_it_raises_threads_on_a_small_server():
    # 2 cores: 8 threads hide the network wait on S3
    assert _effective_scan_threads(8, server_threads=2) == 8


def test_it_leaves_a_big_server_alone():
    # 16 cores: imposing 8 would be a REGRESSION → leave it alone
    assert _effective_scan_threads(8, server_threads=16) == 0


def test_equal_to_the_server_default_is_a_noop():
    assert _effective_scan_threads(8, server_threads=8) == 0


def test_zero_disables_it():
    assert _effective_scan_threads(0, server_threads=2) == 0


def test_unknown_server_threads_still_applies_the_target():
    # the server's cores unreadable (0): the requested target applies anyway
    assert _effective_scan_threads(8, server_threads=0) == 8


# ── memory: a limit per query, and the spilling that lets a query finish inside it ─────────
def test_no_limit_sends_nothing_about_memory():
    from app.engine.clickhouse_engine import memory_guard

    # the server's own settings stay: an installation that never set a limit behaves as before
    assert memory_guard(0) == {}
    assert memory_guard(0, 0) == {}


def test_a_limit_comes_with_the_thresholds_that_spill_before_it():
    from app.engine.clickhouse_engine import memory_guard

    g = memory_guard(10_000_000_000)
    assert g["max_memory_usage"] == 10_000_000_000
    # in bytes: the server's ratio defaults are of ITS memory, and never spilled under a query's limit
    assert g["max_bytes_before_external_group_by"] == 4_500_000_000
    assert g["max_bytes_before_external_sort"] == 4_500_000_000
    assert g["max_bytes_in_join"] == 1_000_000_000
    # the one join algorithm that spills for every kind of join
    assert g["join_algorithm"] == "grace_hash"
    # two joins of a chain, at 1.6 times their cap each, stay under the threshold of the group by
    # after them: above it the aggregation would spill for the joins' memory, not for its own
    assert 2 * 1.6 * g["max_bytes_in_join"] < g["max_bytes_before_external_group_by"]
    # and a group by at 1.35 times its threshold, with those joins, is inside the limit
    assert 1.35 * g["max_bytes_before_external_group_by"] + 2 * 1.6 * g["max_bytes_in_join"] < g["max_memory_usage"]
    # a DISTINCT cannot spill: it fails by name under the limit instead of reaching it
    assert g["distinct_overflow_mode"] == "throw"
    assert g["max_bytes_in_distinct"] * 2 < g["max_memory_usage"]
    assert "max_memory_usage_for_user" not in g


def test_the_limit_of_all_the_queries_together_is_its_own_setting():
    from app.engine.clickhouse_engine import memory_guard

    assert memory_guard(0, 10_000_000_000) == {"max_memory_usage_for_user": 10_000_000_000}
    assert memory_guard(5_000_000_000, 10_000_000_000)["max_memory_usage_for_user"] == 10_000_000_000


def test_every_query_of_a_chain_carries_the_limits():
    from app.core.config import ClickHouseExternalSettings
    from app.engine.clickhouse_engine import ClickHouseContext

    cfg = ClickHouseExternalSettings(host="clickhouse.example", max_memory_usage=6_000_000_000,
                                     max_memory_usage_for_user=10_000_000_000)
    ctx = ClickHouseContext(client=None, storage=None, cfg=cfg, tmp=[])
    assert ctx.settings["max_memory_usage"] == 6_000_000_000
    assert ctx.settings["max_memory_usage_for_user"] == 10_000_000_000
    assert ctx.settings["join_algorithm"] == "grace_hash"
    assert ctx.settings["join_use_nulls"] == 1  # what was there stays

    plain = ClickHouseContext(client=None, storage=None, cfg=ClickHouseExternalSettings(host="clickhouse.example"), tmp=[])
    assert "max_memory_usage" not in plain.settings and "join_algorithm" not in plain.settings


# ── an aggregated preview brings its own total ────────────────────────────────────────────
def test_the_total_comes_with_the_rows_only_after_an_aggregation():
    from app.engine.clickhouse_engine import _ends_in_aggregation

    # the Viewer's grouped table and its crosstab: an aggregation, then steps that keep its rows
    assert _ends_in_aggregation(_ops("filter", "group_by", "sort")) is True
    assert _ends_in_aggregation(_ops("pivot")) is True
    assert _ends_in_aggregation(_ops("group_by", "compute", "select", "rename")) is True
    # a table of rows stops at its LIMIT: counting it there would read every row
    assert _ends_in_aggregation(_ops("filter", "select")) is False
    assert _ends_in_aggregation(_ops("group_by", "filter")) is False
    assert _ends_in_aggregation(_ops("group_by", "join")) is False
    assert _ends_in_aggregation([]) is False
    # the count's own chain (a limit and a sql step after the user's) is left as it is
    assert _ends_in_aggregation(_ops("group_by", "limit", "sql")) is False


def test_the_rows_and_the_total_are_one_statement():
    from app.engine.clickhouse_engine import _TOTAL_COLUMN, rows_with_total_sql

    q = rows_with_total_sql("SELECT a, sum(b) AS `tot b` FROM t GROUP BY a ORDER BY a", ["a", "tot b"], 501)
    # the chain appears once: it is run once
    assert q.count("GROUP BY a") == 1
    assert "count() AS __n" in q and "groupArray(501)(tuple(`a`, `tot b`))" in q
    # the columns come back under their names, in their order, with the total beside them
    assert "tupleElement(__r, 1) AS `a`, tupleElement(__r, 2) AS `tot b`" in q
    assert f"__n AS `{_TOTAL_COLUMN}`" in q


# ── an interactive query is stopped by the server when nobody waits for it any more ───────
def test_a_preview_is_on_a_leash_as_long_as_the_api_waits():
    from app.core.config import ClickHouseExternalSettings
    from app.engine.clickhouse_engine import ClickHouseContext, interactive_leash
    from app.engine.query_tag import query_tag

    assert interactive_leash(None) == 0 and interactive_leash("run-12") == 0
    leash = interactive_leash("tab-prev:abc")
    assert leash > 60  # the API's preview timeout and a few seconds
    cfg = ClickHouseExternalSettings(host="clickhouse.example")
    with query_tag("tab-prev:abc"):
        assert ClickHouseContext(client=None, storage=None, cfg=cfg, tmp=[]).settings["max_execution_time"] == leash
        # a shorter limit of the installation's own stays; a longer one gives way to the leash
        short = ClickHouseExternalSettings(host="clickhouse.example", max_execution_time=30)
        assert ClickHouseContext(client=None, storage=None, cfg=short, tmp=[]).settings["max_execution_time"] == 30
        long = ClickHouseExternalSettings(host="clickhouse.example", max_execution_time=3600)
        assert ClickHouseContext(client=None, storage=None, cfg=long, tmp=[]).settings["max_execution_time"] == leash
    # a run is nobody's wait at the screen: no leash of this kind
    assert "max_execution_time" not in ClickHouseContext(client=None, storage=None, cfg=cfg, tmp=[]).settings


def test_every_statement_goes_under_an_id_of_its_own():
    from app.core.config import ClickHouseExternalSettings
    from app.engine.clickhouse_engine import ClickHouseContext

    sent = []

    class _Client:
        def query(self, sql, settings=None):
            sent.append(dict(settings))
            return type("R", (), {"result_rows": [[1]]})()

        def command(self, sql, settings=None):
            sent.append(dict(settings))

    ctx = ClickHouseContext(client=_Client(), storage=None, cfg=ClickHouseExternalSettings(host="clickhouse.example"), tmp=[])
    ctx.scalar("SELECT 1")
    first = ctx.statement_id
    ctx.command("SELECT 2", settings={"s3_truncate_on_insert": 1})
    # the id sent is the one remembered, new at each statement: it is what stop_statement replaces
    assert sent[0]["query_id"] == first and sent[1]["query_id"] == ctx.statement_id != first
    assert sent[1]["s3_truncate_on_insert"] == 1 and sent[1]["join_use_nulls"] == 1
    # and the context's own settings never carry an id: two statements must not share one
    assert "query_id" not in ctx.settings


# ── a crosstab from cells aggregated once ─────────────────────────────────────────────────
class _PivotCtx:
    """The least of a context a pivot asks: the columns' kinds, the combinations, a place to keep."""

    def __init__(self, combos, keep=True):
        self.combos, self.keep, self.asked, self.stashed = combos, keep, [], []

    def schema_of(self, sql):
        return [("area", "String"), ("tipo", "String"), ("n", "Int64")]

    def columns_of(self, sql):
        return ["area", "tipo", "n"]

    def stash(self, sql):
        self.stashed.append(sql)
        return "(SELECT * FROM kept)" if self.keep else None

    def distinct_rows(self, base, cols):
        self.asked.append(base)
        return self.combos

    def scalar(self, sql):
        if "__pivot_cell_ok" in sql:  # how many cells hold two combinations
            return self.merged
        return len(self.combos)

    merged = 0


def _pivot_sql(ctx, func="sum"):
    from app.engine.chdb_ops import get_chdb_operation

    return get_chdb_operation("pivot")("SELECT * FROM src", {"index": ["area"], "on": ["tipo"], "values": "n", "func": func}, ctx)


def test_a_crosstab_reads_upstream_once_where_it_can_keep_its_cells():
    ctx = _PivotCtx([["email"], ["visita"]])
    sql = _pivot_sql(ctx)
    # one aggregation of what is upstream, by the row field and the column field together
    assert len(ctx.stashed) == 1 and "FROM (SELECT" in ctx.stashed[0]
    # grouped by the row field and by a number made of the column field (a text among the keys of
    # millions of groups cost more than the two passes it replaces); NULL is told from empty
    cells = ctx.stashed[0]
    assert "cityHash64(tuple(isNull(`tipo`), `tipo`)) AS `__pivot_k`" in cells and "GROUP BY `area`, `__pivot_k`)" in cells
    # `n` is an Int64: its sum is made on 128 bits and refused beyond 64 (see chdb_ops._aggregate)
    assert "toInt64(sum(toInt128(`n`)) + throwIf(" in cells and "AS `__pivot_cell`" in cells
    # the field's value is kept under a name of its own and given its name back outside: an alias
    # that is also a column of what is upstream would be read as the aggregate, among the keys too
    assert "any(`tipo`) AS `__pivot_on0`" in cells and "`__pivot_on0` AS `tipo`" in cells
    assert "any(`tipo`) AS `tipo`" not in cells
    # and a second number says whether a cell holds one combination only
    assert "farmHash64(tuple(isNull(`tipo`), `tipo`)) AS `__pivot_g`" in cells
    assert "min(`__pivot_g`) = max(`__pivot_g`) AS `__pivot_cell_ok`" in cells
    # the columns are found in the kept cells, and the table is spread from them: `src` is not read again
    assert all("kept" in a and "src" not in a for a in ctx.asked)
    assert "src" not in sql and sql.endswith("FROM (SELECT * FROM kept) GROUP BY `area`")
    assert "sumIf(`__pivot_cell`, `tipo` = 'email') AS `email`" in sql and "AS `visita`" in sql


def test_counts_spread_from_cells_are_zero_where_there_is_no_cell():
    sql = _pivot_sql(_PivotCtx([["email"]]), func="count")
    assert "count(`n`) AS `__pivot_cell`" not in sql  # the cells' own statement is the stash's, not this one
    assert "toInt64(coalesce(sumIf(`__pivot_cell`, `tipo` = 'email'), 0)) AS `email`" in sql


def test_a_deviation_spread_from_cells_keeps_its_rule_of_two_values():
    ctx = _PivotCtx([["email"]])
    sql = _pivot_sql(ctx, func="std")
    assert "stddevSamp(`n`) AS `__pivot_cell`" in ctx.stashed[0] and "count(`n`) AS `__pivot_cell_n`" in ctx.stashed[0]
    assert "if(sumIf(`__pivot_cell_n`, `tipo` = 'email') > 1, anyIf(`__pivot_cell`, `tipo` = 'email'), NULL) AS `email`" in sql


def test_where_nothing_can_be_kept_the_crosstab_is_the_conditional_columns_as_before():
    ctx = _PivotCtx([["email"], ["visita"]], keep=False)
    sql = _pivot_sql(ctx)
    assert "toInt64(sumIf(toInt128(`n`), `tipo` = 'email') + throwIf(" in sql and "__pivot_cell" not in sql
    assert "kept" not in sql


def test_cells_that_merged_two_combinations_are_not_used():
    ctx = _PivotCtx([["email"], ["visita"]])
    ctx.merged = 1
    sql = _pivot_sql(ctx)
    # the ordinary way, over the rows themselves
    assert "toInt64(sumIf(toInt128(`n`), `tipo` = 'email') + throwIf(" in sql and "__pivot_cell" not in sql and "kept" not in sql


# ── a step's copy runs its chain once ─────────────────────────────────────────────────────
class _CopyCache:
    bucket = "b"

    def __init__(self):
        self.marked, self.skipped = [], []

    def has(self, h):
        return False

    def object_key(self, h):
        return f"cache/{h}.parquet"

    def mark(self, h):
        self.marked.append(h)

    def mark_skipped(self, h):
        self.skipped.append(h)


def _copy_engine(monkeypatch, rows_written, transport="s3", cap=1000):
    from types import SimpleNamespace

    from app.engine import clickhouse_engine as ce

    eng = object.__new__(ce.ClickHouseEngine)
    eng.cache, eng.written, eng.deleted, eng.counted_first = _CopyCache(), [], [], []
    eng.storage = SimpleNamespace(delete_object=lambda b, k: eng.deleted.append(k))
    eng._source_id = lambda source: "src"
    eng._sql_from_cache = lambda *a, **k: "SELECT * FROM chain"
    eng._write = lambda ctx, sql, dest: eng.written.append(sql)
    eng._bounded_rows = lambda ctx, sql, n: eng.counted_first.append(sql) or rows_written
    monkeypatch.setattr(ce, "max_step_rows", lambda: cap)
    monkeypatch.setattr("app.engine.stepcache_defer.max_step_rows", lambda: cap)
    ctx = SimpleNamespace(cfg=SimpleNamespace(transport=transport), matview_count=lambda dest: rows_written)
    return eng, ctx


def test_a_step_copy_on_the_bucket_runs_its_chain_once(monkeypatch):
    from app.engine.base import DataSource

    eng, ctx = _copy_engine(monkeypatch, rows_written=40)
    eng._materialize(ctx, DataSource(bucket="b", key="k"), _ops("group_by"))
    # written up to a row past the cap, counted from what was written: no count before it
    assert eng.written == ["SELECT * FROM (SELECT * FROM chain) LIMIT 1001"] and eng.counted_first == []
    assert len(eng.cache.marked) == 1 and not eng.cache.skipped and not eng.deleted


def test_a_step_copy_over_the_cap_is_removed_and_remembered_as_too_large(monkeypatch):
    from app.engine.base import DataSource

    eng, ctx = _copy_engine(monkeypatch, rows_written=1001)
    eng._materialize(ctx, DataSource(bucket="b", key="k"), _ops("group_by"))
    assert len(eng.deleted) == 1 and eng.deleted[0].startswith("cache/") and len(eng.cache.skipped) == 1
    assert not eng.cache.marked  # nothing reads a copy that is not the whole step


def test_a_step_copy_through_the_worker_still_counts_before_it_downloads(monkeypatch):
    from app.engine.base import DataSource

    # push: the result would travel to the worker, so its size is known first, as before
    eng, ctx = _copy_engine(monkeypatch, rows_written=40, transport="push")
    eng._materialize(ctx, DataSource(bucket="b", key="k"), _ops("group_by"))
    assert eng.counted_first == ["SELECT * FROM chain"] and eng.written == ["SELECT * FROM chain"]
    assert len(eng.cache.marked) == 1


# ── the cross-engine standard is UTC instants: the session is in UTC where the server can be told so ─────
class _Known(dict):
    pass


class _Setting:
    def __init__(self, readonly=0):
        self.readonly = readonly


class _Client:
    def __init__(self, names, readonly=()):
        self.server_settings = _Known({n: _Setting(1 if n in readonly else 0) for n in names})


def test_a_server_that_knows_session_timezone_is_asked_in_utc():
    from app.core.config import ClickHouseExternalSettings
    from app.engine.clickhouse_engine import ClickHouseContext

    cfg = ClickHouseExternalSettings(host="clickhouse.example")
    ctx = ClickHouseContext(client=_Client(["session_timezone"]), storage=None, cfg=cfg, tmp=[])
    assert ctx.settings["session_timezone"] == "UTC"
    assert ctx.settings["join_use_nulls"] == 1  # what was there stays
    assert ctx._sent()["session_timezone"] == "UTC"


def test_an_old_server_or_a_read_only_one_is_not_asked_for_it():
    from app.core.config import ClickHouseExternalSettings
    from app.engine.clickhouse_engine import ClickHouseContext

    cfg = ClickHouseExternalSettings(host="clickhouse.example")
    for client in (_Client(["max_threads"]), _Client(["session_timezone"], readonly=["session_timezone"]), None, object()):
        ctx = ClickHouseContext(client=client, storage=None, cfg=cfg, tmp=[])
        assert "session_timezone" not in ctx.settings


@pytest.mark.parametrize("asked, server, encoder", [
    (1, "4", 0), (None, "1", 0), (None, "'auto(1)'", 0),  # one thread, asked for or the server's own
    (None, "4", None), (None, "'auto(16)'", None), (8, "1", None),  # more than one: the server's fast writer stays
])
def test_on_one_thread_the_parquet_is_written_in_the_rows_order(asked, server, encoder):
    from app.core.config import ClickHouseExternalSettings
    from app.engine.clickhouse_engine import ClickHouseContext

    client = _Client(["output_format_parquet_use_custom_encoder", "max_threads"])
    client.server_settings["max_threads"].value = server
    ctx = ClickHouseContext(client=client, storage=None, cfg=ClickHouseExternalSettings(host="clickhouse.example"), tmp=[])
    if asked:
        ctx.settings["max_threads"] = asked
    assert ctx._sent().get("output_format_parquet_use_custom_encoder") == encoder


def test_a_server_without_a_parquet_writer_of_its_own_is_not_asked_for_another():
    from app.core.config import ClickHouseExternalSettings
    from app.engine.clickhouse_engine import ClickHouseContext

    name = "output_format_parquet_use_custom_encoder"
    for client in (_Client(["max_threads"]), _Client([name], readonly=[name]), None, object()):
        ctx = ClickHouseContext(client=client, storage=None, cfg=ClickHouseExternalSettings(host="clickhouse.example"), tmp=[])
        ctx.settings["max_threads"] = 1
        assert name not in ctx._sent()


def test_a_chdb_session_computes_in_utc_whatever_the_zone_of_the_process():
    """In a process of its own with TZ=Europe/Rome: chDB reads the zone once, at its start, so it cannot be changed here."""
    pytest.importorskip("chdb")
    import subprocess
    import sys
    import textwrap

    code = textwrap.dedent("""
        import chdb, shutil
        from app.engine.chdb_engine import ChdbEngine
        q = "SELECT timezone(), toYear(toDateTime64('2024-12-31 23:30:00', 3)), toUnixTimestamp(toDateTime64('2024-01-01 00:30:00', 3))"
        print("process:", str(chdb.query(q, "CSV")).strip())
        sess, state = ChdbEngine._new_session(ChdbEngine.__new__(ChdbEngine))
        print("session:", str(sess.query(q, "CSV")).strip())
        shutil.rmtree(state, ignore_errors=True)
    """)
    out = subprocess.run([sys.executable, "-c", code], env={**os.environ, "TZ": "Europe/Rome"}, capture_output=True, text=True, check=True).stdout
    # the control: without the setting the process is in Rome, and the same wall-clock text is another instant (an hour earlier)
    assert 'process: "Europe/Rome",2024,1704065400' in out and 'session: "UTC",2024,1704069000' in out, out


@pytest.mark.skipif(not os.getenv("CLICKHOUSE_TEST_HOST"), reason="serve un ClickHouse (CLICKHOUSE_TEST_HOST)")
def test_live_the_session_is_in_utc_on_a_server_that_is_not():
    """Where the server runs in another zone (start it with TZ=Europe/Rome) toYear/toDate of an instant at the turn of the year
    would follow that zone: the context's settings pin the session to UTC. It proves something only against a server in another
    zone: on a UTC server it passes whatever the setting."""
    import clickhouse_connect

    from app.core.config import ClickHouseExternalSettings
    from app.engine.clickhouse_engine import ClickHouseContext

    cli = clickhouse_connect.get_client(host=os.environ["CLICKHOUSE_TEST_HOST"], port=int(os.getenv("CLICKHOUSE_TEST_PORT", "8123")),
                                        username=os.getenv("CLICKHOUSE_TEST_USER", "default"),
                                        password=os.getenv("CLICKHOUSE_TEST_PASSWORD", ""))
    ctx = ClickHouseContext(client=cli, storage=None, cfg=ClickHouseExternalSettings(host="h"), tmp=[])
    if "session_timezone" not in cli.server_settings:
        pytest.skip("the server is older than 23.6: it keeps its own zone")
    tz, year, ts = ctx.rows("SELECT timezone(), toYear(toDateTime64('2024-12-31 23:30:00', 3)), "
                            "toUnixTimestamp(toDateTime64('2024-12-31 23:30:00', 3))")[0]
    assert (tz, year, ts) == ("UTC", 2024, 1735687800)


# ── the threads a query's memory has room for ──────────────────────────────────────────────
class _Sized:
    """A server of `cores` cores and of this version, that lets its settings be changed."""

    def __init__(self, cores=24, version="24.8.14.39", names=("max_threads",)):
        from types import SimpleNamespace

        self.server_version = version
        self.server_settings = {n: SimpleNamespace(value=f"auto({cores})", readonly=0) for n in names}


def _limited(limit, client):
    from app.core.config import ClickHouseExternalSettings
    from app.engine.clickhouse_engine import ClickHouseContext

    return ClickHouseContext(client, None, ClickHouseExternalSettings(host="h", max_memory_usage=limit), [])


def test_the_threads_follow_the_memory_of_a_query():
    from app.engine.clickhouse_engine import threads_within

    # 1.43 GB: a join of 42 million rows failed with 24 threads and ran with 8; 768 MiB: failed with 4
    assert threads_within(1_431_655_765) == 7 and threads_within(768 * 1024**2) == 1
    assert threads_within(1) == 1 and threads_within(0) == 0  # never none; no limit = nothing of ours


def test_a_limited_query_is_not_given_a_thread_a_core():
    limit = 1_431_655_765
    ctx = _limited(limit, _Sized())
    assert ctx._sent()["max_threads"] == 7
    ctx.scan_threads(8)  # the threads that hide the storage's latency fit in the memory too
    assert ctx._sent()["max_threads"] == 7
    ctx.own_threads()  # and going back to the server's own does not undo it
    assert ctx._sent()["max_threads"] == 7


def test_the_threads_are_left_alone_where_they_fit_or_nobody_set_a_limit():
    assert "max_threads" not in _limited(0, _Sized())._sent()
    assert "max_threads" not in _limited(1_431_655_765, _Sized(cores=4))._sent()
    assert "max_threads" not in _limited(20_000_000_000, _Sized())._sent()
    assert "max_threads" not in _limited(1_431_655_765, _Sized(names=()))._sent()  # a server that does not take it
    ctx = _limited(0, _Sized(cores=2))
    ctx.scan_threads(8)
    assert ctx._sent()["max_threads"] == 8


def test_before_25_1_the_threshold_of_a_sort_is_each_threads():
    limit = 1_431_655_765
    whole = limit * 9 // 20
    assert _limited(limit, _Sized())._sent()["max_bytes_before_external_sort"] == whole // 7
    assert _limited(limit, _Sized(cores=4))._sent()["max_bytes_before_external_sort"] == whole // 4
    # from 25.1 it is compared with the whole query's memory: divided, a sort after a join would spill at every block
    for version in ("25.1.1.1", "26.12.1", "?"):
        assert _limited(limit, _Sized(version=version))._sent()["max_bytes_before_external_sort"] == whole


def test_the_limit_of_all_the_queries_bounds_one_too():
    from app.core.config import ClickHouseExternalSettings
    from app.engine.clickhouse_engine import ClickHouseContext

    def threads(**limits):
        cfg = ClickHouseExternalSettings(host="h", **limits)
        return ClickHouseContext(_Sized(), None, cfg, [])._sent().get("max_threads")

    assert threads(max_memory_usage_for_user=1_431_655_765) == 7
    assert threads(max_memory_usage=20_000_000_000, max_memory_usage_for_user=1_431_655_765) == 7


def test_our_threads_are_not_taken_for_the_servers_cores():
    """The engine lives as long as its process, the limit is changed from the panel: once it is gone, so are its threads."""
    from app.core.config import ClickHouseExternalSettings
    from app.engine.clickhouse_engine import ClickHouseEngine

    class _Client(_Sized):
        def query(self, sql, settings):  # as the server: the value in force for THIS query
            from types import SimpleNamespace

            return SimpleNamespace(result_rows=[[str(settings.get("max_threads", 24))]])

    engine = ClickHouseEngine.__new__(ClickHouseEngine)
    engine._server_threads = None
    for limit, sent in ((1_431_655_765, 7), (0, None), (20_000_000_000, None)):
        engine.cfg = ClickHouseExternalSettings(host="h", transport="s3", max_memory_usage=limit, parquet_scan_max_threads=8)
        ctx = _limited(limit, _Client())
        ctx.scan_threads(engine._scan_max_threads(ctx))
        assert ctx._sent().get("max_threads") == sent
