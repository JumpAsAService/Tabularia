"""The viewer's materialization policy (app.engine.matview.MatViewStore).

The real SQL operations are on the ClickHouseContext and need a server; here the POLICY
is tested with a fake context keeping the "tables" in memory: threshold, reuse without
making again, negative cache, TTL, orphans, the name's HMAC and the golden rule — every
snag falls back on s3() (None), never an exception.
"""
import time

import pytest

from app.core.config import ClickHouseExternalSettings
from app.engine.base import DataSource
from app.engine.matview import ATIME_ZSET, TABLE_PREFIX, MatViewStore
from tests.fakes import FakeRedis


def _cfg(**kw) -> ClickHouseExternalSettings:
    base = dict(host="ch.example", transport="s3", materialize_min_rows=1_000_000,
                materialize_database="mv", materialize_ttl_seconds=1800)
    base.update(kw)
    return ClickHouseExternalSettings(**base)


class FakeCtx:
    """A fake context: 'server' = a dict name→modification instant. It records what it is
    asked, so the tests can count CREATE and DROP."""

    def __init__(self, rows: int, existing=()):
        self.rows = rows
        self.tables: dict[str, float] = {name: time.time() for name in existing}
        self.built: list[str] = []
        self.dropped: list[str] = []
        self.counts = 0

    def matview_count(self, source) -> int:
        self.counts += 1
        return self.rows

    def matview_exists(self, db: str, table: str) -> bool:
        return table in self.tables

    def matview_build(self, db: str, table: str, source, sort_keys=None, indexes=None) -> None:
        self.built.append(table)
        self.built_keys = list(sort_keys or [])
        self.built_indexes = indexes
        self.tables[table] = time.time()

    def matview_drop(self, db: str, table: str) -> None:
        self.dropped.append(table)
        self.tables.pop(table, None)

    def matview_list(self, db: str, prefix: str):
        return [(n, m) for n, m in self.tables.items() if n.startswith(prefix)]


def _store(cfg=None):
    return MatViewStore(FakeRedis(), cfg or _cfg())


SRC = DataSource(bucket="data-prep", key="datasets/7/big.parquet")


# ── threshold ────────────────────────────────────────────────────────────────────
def test_above_the_threshold_it_materializes_and_reads_from_the_table():
    store = _store()
    ctx = FakeCtx(rows=5_000_000)
    ref = store.resolve(ctx, SRC)
    assert ref is not None and store.table_name(store._sid(SRC)) in ref
    assert len(ctx.built) == 1


def test_below_the_threshold_it_stays_on_s3():
    store = _store()
    ctx = FakeCtx(rows=10_000)
    assert store.resolve(ctx, SRC) is None
    assert ctx.built == []


def test_a_threshold_of_zero_disables_the_feature():
    store = _store(_cfg(materialize_min_rows=0))
    ctx = FakeCtx(rows=99_000_000)
    assert store.resolve(ctx, SRC) is None
    assert ctx.counts == 0, "spenta: non deve nemmeno contare"


def test_push_transport_never_materializes():
    # with push the source is a staging MergeTree already: here it would be wasted
    store = _store(_cfg(transport="push"))
    assert store.resolve(FakeCtx(rows=99_000_000), SRC) is None


# ── not doing the work twice ──────────────────────────────────────────────
def test_the_second_time_it_reuses_the_table_without_rebuilding():
    store = _store()
    first = FakeCtx(rows=5_000_000)
    store.resolve(first, SRC)
    second = FakeCtx(rows=5_000_000, existing=[store.table_name(store._sid(SRC))])
    ref = store.resolve(second, SRC)
    assert ref is not None
    assert second.built == [], "già materializzata: non ricostruire"
    assert second.counts == 0, "già nota: non ricontare"


def test_a_small_dataset_is_not_recounted_every_time():
    store = _store()
    ctx = FakeCtx(rows=10_000)
    store.resolve(ctx, SRC)
    store.resolve(ctx, SRC)
    store.resolve(ctx, SRC)
    assert ctx.counts == 1, "cache negativa: un solo conteggio"


def test_if_the_table_vanished_it_is_rebuilt():
    store = _store()
    # registered, but gone from the server (drop, TTL): made again
    store._mark(store._sid(SRC))
    ctx = FakeCtx(rows=5_000_000)  # tables empty → matview_exists False
    ref = store.resolve(ctx, SRC)
    assert ref is not None and len(ctx.built) == 1


# ── best effort: never an error for the user ───────────────────────────────────────
def test_a_build_failure_falls_back_to_s3():
    store = _store()

    class Boom(FakeCtx):
        def matview_build(self, db, table, source, sort_keys=None, indexes=None):
            raise RuntimeError("permesso negato sul database")

    assert store.resolve(Boom(rows=5_000_000), SRC) is None


def test_a_count_failure_falls_back_to_s3():
    store = _store()

    class Boom(FakeCtx):
        def matview_count(self, source):
            raise RuntimeError("s3 irraggiungibile")

    assert store.resolve(Boom(rows=0), SRC) is None


# ── table name: deterministic but not derivable ──────────────────────────────
def test_the_table_name_is_stable_and_prefixed():
    store = _store()
    sid = store._sid(SRC)
    assert store.table_name(sid) == store.table_name(sid)
    assert store.table_name(sid).startswith(TABLE_PREFIX)


def test_the_table_name_depends_on_the_secret():
    """Whoever knows the S3 key but not the deployment's secret cannot compute the name, so
    cannot read the copy in a join from the SQL node."""
    import app.engine.matview as m

    sid = _store()._sid(SRC)
    a = MatViewStore(FakeRedis(), _cfg())
    b = MatViewStore(FakeRedis(), _cfg())
    orig = m.get_settings
    try:
        m.get_settings = lambda: type("S", (), {"security": type("Sec", (), {"fernet_key": "key-A"})()})()
        na = a.table_name(sid)
        m.get_settings = lambda: type("S", (), {"security": type("Sec", (), {"fernet_key": "key-B"})()})()
        nb = b.table_name(sid)
    finally:
        m.get_settings = orig
    assert na != nb


# ── TTL and orphans ────────────────────────────────────────────────────────────────
def test_evict_drops_tables_idle_beyond_the_ttl():
    store = _store(_cfg(materialize_ttl_seconds=100))
    sid = store._sid(SRC)
    table = store.table_name(sid)
    store._mark(sid)
    store.redis.zadd("dataprep:matview:atime", {sid: time.time() - 500})  # old
    ctx = FakeCtx(rows=0, existing=[table])
    assert store.evict(ctx, 100) == 1
    assert table in ctx.dropped
    assert not store._is_known(sid), "tolta anche dal registro"


def test_evict_keeps_tables_still_in_use():
    store = _store(_cfg(materialize_ttl_seconds=100))
    sid = store._sid(SRC)
    store._mark(sid)  # atime = now
    ctx = FakeCtx(rows=0, existing=[store.table_name(sid)])
    assert store.evict(ctx, 100) == 0
    assert ctx.dropped == []


OLD, FRESH = "0" * 32, "f" * 32  # as table_name makes them


def test_evict_drops_old_orphans_but_spares_fresh_ones():
    store = _store(_cfg(materialize_ttl_seconds=100))
    ctx = FakeCtx(rows=0)
    # two _mv_ tables the registry does not know (Valkey emptied, or a crash)
    ctx.tables[f"{TABLE_PREFIX}{OLD}"] = time.time() - 500
    ctx.tables[f"{TABLE_PREFIX}{FRESH}"] = time.time()  # perhaps being made now
    removed = store.evict(ctx, 100)
    assert f"{TABLE_PREFIX}{OLD}" in ctx.dropped
    assert f"{TABLE_PREFIX}{FRESH}" not in ctx.dropped
    assert removed == 1


def test_a_table_of_the_administrator_is_never_an_orphan():
    """The database is theirs, often `default`: a name that begins as ours do is not enough to drop a table for ever."""
    theirs = [f"{TABLE_PREFIX}{end}" for end in ("sales", OLD[1:], OLD + "0", OLD + "_backup", OLD + "_tmp_1", OLD.replace("0", "G"))]
    ctx = FakeCtx(rows=0, existing=theirs)
    ctx.tables = {name: time.time() - 5000 for name in [*theirs, f"{TABLE_PREFIX}{OLD}_tmp_0123abcd"]}
    assert _store(_cfg(materialize_ttl_seconds=100)).evict(ctx, 100) == 1
    assert ctx.dropped == [f"{TABLE_PREFIX}{OLD}_tmp_0123abcd"]


# ── the copy inherits the sort keys ─────────────────────────
def test_sort_keys_reach_the_build():
    store = _store()
    ctx = FakeCtx(rows=5_000_000)
    store.resolve(ctx, SRC, ["id", "data"])
    assert ctx.built_keys == ["id", "data"]


def test_different_sort_keys_are_different_tables():
    # changing the keys must give a new table (another ORDER BY), not reuse the old one
    store = _store()
    t_none = store.table_name(store._sid(SRC))
    t_id = store.table_name(store._sid(SRC, ["id"]))
    t_data = store.table_name(store._sid(SRC, ["data"]))
    assert len({t_none, t_id, t_data}) == 3


def test_same_sort_keys_are_the_same_table():
    store = _store()
    assert store._sid(SRC, ["id", "data"]) == store._sid(SRC, ["id", "data"])


# ── pinned copies of a model's wide table ─────────────────────────────────────────
INDEXES = {"minmax": ["Date"], "bloom": ["Region"]}


def test_the_indexes_are_part_of_the_identity():
    store = _store()
    plain = store._sid(SRC, ["Region"])
    assert store._sid(SRC, ["Region"], {"minmax": [], "bloom": []}) == plain
    indexed = store._sid(SRC, ["Region"], INDEXES)
    assert indexed != plain and "|ix=" in indexed
    assert store._sid(SRC, ["Region"], {"minmax": ["Date"], "bloom": []}) != indexed
    assert store.table_name(indexed) != store.table_name(plain)


def test_a_question_with_the_same_layout_finds_the_pinned_copy():
    store = _store()
    ctx = FakeCtx(rows=5_000_000)
    store.pin(ctx, SRC, ["Region"], INDEXES, "semantic-model:7")
    assert len(ctx.built) == 1 and ctx.built_indexes == INDEXES and ctx.built_keys == ["Region"]
    assert store.resolve(ctx, SRC, ["Region"], INDEXES) is not None
    assert len(ctx.built) == 1  # not made again
    # the viewer's own copy (no indexes) is another one
    store.resolve(ctx, SRC, ["Region"])
    assert len(ctx.built) == 2


def test_a_pinned_copy_does_not_expire_but_an_unpinned_one_does():
    store = _store()
    ctx = FakeCtx(rows=5_000_000)
    store.pin(ctx, SRC, ["Region"], INDEXES, "g")
    sid = store._sid(SRC, ["Region"], INDEXES)
    store.redis.zadd(ATIME_ZSET, {sid: time.time() - 100_000})
    assert store.evict(ctx, 1800) == 0 and ctx.dropped == []
    # the group pins a newer table: the old one goes back to the normal cycle, with its inactivity starting now
    new = DataSource(bucket="data-prep", key="datasets/7/big2.parquet")
    store.pin(ctx, new, ["Region"], INDEXES, "g")
    assert store.evict(ctx, 1800) == 0 and ctx.dropped == []
    assert store.redis.zscore(ATIME_ZSET, sid) > time.time() - 60
    store.redis.zadd(ATIME_ZSET, {sid: time.time() - 100_000})
    assert store.evict(ctx, 1800) == 1 and ctx.dropped == [store.table_name(sid)]
    assert store._pinned() == {store._sid(new, ["Region"], INDEXES)}


def test_pinning_follows_the_threshold_and_the_switch():
    store = _store()
    small = FakeCtx(rows=10)
    store.pin(small, SRC, ["Region"], INDEXES, "g")
    assert small.built == []
    off = _store(_cfg(materialize_model_min_rows=0))
    big = FakeCtx(rows=5_000_000)
    off.pin(big, SRC, ["Region"], INDEXES, "g")
    assert big.built == []


def test_a_models_copy_is_on_by_default_and_does_not_depend_on_the_viewers_setting():
    default = ClickHouseExternalSettings(host="ch.example", transport="s3", materialize_database="mv")
    assert default.materialize_min_rows == 0 and not default.materialize_enabled  # the viewer's copies: off
    assert default.materialize_models_enabled and default.materialize_model_min_rows > 0
    store = _store(default)
    ctx = FakeCtx(rows=5_000_000)
    store.pin(ctx, SRC, ["Region"], INDEXES, "g")
    assert len(ctx.built) == 1
    # a question with the layout finds it; the viewer (no layout) stays on s3()
    assert store.resolve(ctx, SRC, ["Region"], INDEXES) is not None
    assert store.resolve(ctx, SRC, ["Region"]) is None and len(ctx.built) == 1
    # the table of a model under ITS threshold is read as it is
    small = FakeCtx(rows=1_000)
    store.pin(small, DataSource(bucket="b", key="datasets/1/t.parquet"), ["Region"], INDEXES, "h")
    assert small.built == []


def test_a_question_never_builds_the_copy_of_a_models_table():
    store = _store()
    ctx = FakeCtx(rows=5_000_000)
    assert store.resolve(ctx, SRC, ["Region"], INDEXES) is None  # the run did not pin: no copy, and none made now
    assert ctx.built == [] and ctx.counts == 0


def test_a_group_that_gets_small_unpins_its_last_copy():
    store = _store()
    ctx = FakeCtx(rows=5_000_000)
    store.pin(ctx, SRC, ["Region"], INDEXES, "g")
    ctx.rows = 5
    store.pin(ctx, DataSource(bucket="data-prep", key="datasets/7/tiny.parquet"), ["Region"], INDEXES, "g")
    assert store._pinned() == set()


def test_a_failure_of_the_build_never_raises_when_pinning_and_lets_the_old_copy_go():
    store = _store()
    ctx = FakeCtx(rows=5_000_000)
    store.pin(ctx, SRC, ["Region"], INDEXES, "g")
    old = store._sid(SRC, ["Region"], INDEXES)
    assert store._pinned() == {old}

    class Boom(FakeCtx):
        def matview_build(self, *a, **k):
            raise RuntimeError("no grant")

    boom = Boom(rows=5_000_000, existing=ctx.tables)
    boom.tables = ctx.tables
    new = DataSource(bucket="data-prep", key="datasets/7/big2.parquet")
    store.pin(boom, new, ["Region"], INDEXES, "g")  # nothing raised
    assert store._pinned() == set()  # the copy of data that is gone is not kept for ever
    store.redis.zadd(ATIME_ZSET, {old: time.time() - 100_000})
    assert store.evict(ctx, 1800) == 1 and ctx.dropped == [store.table_name(old)]


def test_a_cap_full_of_pins_is_freed_by_the_run_that_cannot_pin():
    from app.engine.matview import MAX_MODEL_TABLES as MAX_TABLES

    store = _store()
    ctx = FakeCtx(rows=5_000_000)
    for g in range(MAX_TABLES):
        store.pin(ctx, DataSource(bucket="b", key=f"datasets/{g}/r1.parquet"), ["Region"], INDEXES, f"semantic-model:{g}")
    old = store._sid(DataSource(bucket="b", key="datasets/0/r1.parquet"), ["Region"], INDEXES)
    store.pin(ctx, DataSource(bucket="b", key="datasets/0/r2.parquet"), ["Region"], INDEXES, "semantic-model:0")
    assert old not in store._pinned() and len(store._pinned()) == MAX_TABLES - 1
    store.redis.zadd(ATIME_ZSET, {old: time.time() - 100_000})
    assert store.evict(ctx, 1800) == 1  # and the cap has a place again


def test_the_pins_are_let_go_when_the_copies_are_switched_off():
    store = _store()
    ctx = FakeCtx(rows=5_000_000)
    store.pin(ctx, SRC, ["Region"], INDEXES, "g")
    sid = store._sid(SRC, ["Region"], INDEXES)
    store.redis.zadd(ATIME_ZSET, {sid: time.time() - 100_000})
    store.cfg = _cfg(materialize_model_min_rows=0)
    assert store.evict(ctx, 1800) == 1 and store._pinned() == set()


def test_a_pin_nobody_reads_for_a_week_is_let_go():
    from app.engine.matview import PINNED_MAX_IDLE_SECONDS

    store = _store()
    ctx = FakeCtx(rows=5_000_000)
    store.pin(ctx, SRC, ["Region"], INDEXES, "g")
    sid = store._sid(SRC, ["Region"], INDEXES)
    store.redis.zadd(ATIME_ZSET, {sid: time.time() - PINNED_MAX_IDLE_SECONDS + 3600})
    assert store.evict(ctx, 1800) == 0 and store._pinned() == {sid}  # a week not yet
    store.redis.zadd(ATIME_ZSET, {sid: time.time() - PINNED_MAX_IDLE_SECONDS - 3600})
    assert store.evict(ctx, 1800) == 1 and store._pinned() == set()


def test_the_reconcile_leaves_a_pin_written_since_its_snapshot():
    store = _store()
    ctx = FakeCtx(rows=5_000_000)
    store.pin(ctx, SRC, ["Region"], INDEXES, "g")
    sid = store._sid(SRC, ["Region"], INDEXES)
    store.redis.srem("dataprep:matview", sid)  # the registry lost it: its pin is stale...
    other = DataSource(bucket="data-prep", key="datasets/7/other.parquet")
    real_hgetall = store.redis.hgetall

    def racing(key):
        snapshot = real_hgetall(key)
        store.pin(ctx, other, ["Region"], INDEXES, "g")  # ...but the group pins another copy meanwhile
        return snapshot

    store.redis.hgetall = racing
    store._reconcile()
    assert store._pinned() == {store._sid(other, ["Region"], INDEXES)}


def test_when_the_registry_does_not_answer_nothing_is_built_and_s3_is_read():
    from tests.fakes import BrokenRedis

    store = MatViewStore(BrokenRedis(), _cfg())
    ctx = FakeCtx(rows=5_000_000)
    assert store.resolve(ctx, SRC, ["Region"], INDEXES) is None
    store.pin(ctx, SRC, ["Region"], INDEXES, "g")
    assert ctx.built == []


def test_the_names_of_the_keys_and_indexes_are_stripped_in_the_identity():
    store = _store()
    assert store._sid(SRC, [" Region "], {"minmax": ["Date "], "bloom": []}) == store._sid(SRC, ["Region"], {"minmax": ["Date"], "bloom": []})


def test_a_pin_survives_when_the_pins_cannot_be_read():
    from tests.fakes import FakeRedis

    store = _store()
    ctx = FakeCtx(rows=5_000_000)
    store.pin(ctx, SRC, ["Region"], INDEXES, "g")
    sid = store._sid(SRC, ["Region"], INDEXES)
    store.redis.zadd(ATIME_ZSET, {sid: time.time() - 100_000})

    class NoHashes(FakeRedis):
        def hvals(self, key):
            import redis
            raise redis.RedisError("down")

    broken = NoHashes()
    broken.sets, broken.zsets, broken.hashes = store.redis.sets, store.redis.zsets, store.redis.hashes
    store.redis = broken
    assert store.evict(ctx, 1800) == 0 and ctx.dropped == []


def test_the_pins_stay_when_only_the_viewers_copies_are_off():
    store = _store(_cfg(materialize_min_rows=0))
    ctx = FakeCtx(rows=5_000_000)
    store.pin(ctx, SRC, ["Region"], INDEXES, "g")
    store.evict(ctx, 1800)
    assert store._pinned() == {store._sid(SRC, ["Region"], INDEXES)}


# ── the context's layout: the viewer's reads are not a model's copy ─────────────────
def test_the_viewers_context_has_no_layout_so_its_copy_follows_the_viewers_setting():
    from app.engine.clickhouse_engine import ClickHouseContext
    from app.engine.matview import is_model_copy

    cfg = _cfg(materialize_min_rows=1_000_000)
    viewer = ClickHouseContext(object(), None, cfg, [])
    model = ClickHouseContext(object(), None, cfg, [], indexes={})
    assert viewer.indexes is None and not is_model_copy(viewer.indexes)
    assert model.indexes == {"minmax": [], "bloom": []} and is_model_copy(model.indexes)
    # a report's or a dashboard's read of a large datasource builds the viewer's copy, as before the models
    store = _store(cfg)
    ctx = FakeCtx(rows=5_000_000)
    assert store.resolve(ctx, SRC, viewer.sort_keys, viewer.indexes) is not None and len(ctx.built) == 1
    # and with the viewer's copies switched off it does not even ask the registry
    off = _store(_cfg(materialize_min_rows=0))
    quiet = FakeCtx(rows=5_000_000)
    assert off.resolve(quiet, SRC, viewer.sort_keys, viewer.indexes) is None
    assert quiet.counts == 0 and quiet.built == []


# ── a model's aggregates ─────────────────────────────────────────────────────
NONE = {"minmax": [], "bloom": []}


def _src(name: str) -> DataSource:
    return DataSource(bucket="data-prep", key=f"semantic/7/{name}.parquet")


def test_the_copies_of_the_aggregates_are_pinned_with_the_wide_tables_and_replaced_with_it():
    store = _store()
    ctx = FakeCtx(rows=5_000_000)
    first = [store.keep(ctx, _src(n), ["Region"], NONE, min_rows=0) for n in ("r1-0", "r1-1", "r1-2")]
    store.pin(ctx, SRC, ["Region"], INDEXES, "g")
    store.pin_members("g", first)
    assert store._pinned() == {store._sid(SRC, ["Region"], INDEXES), *first}
    # the next run has one aggregate less: nothing of the first run stays pinned, and nothing is dropped under a question
    second = [store.keep(ctx, _src(n), ["Region"], NONE, min_rows=0) for n in ("r2-0", "r2-1")]
    store.pin_members("g", second)
    assert store._pinned() == {store._sid(SRC, ["Region"], INDEXES), *second} and ctx.dropped == []


def test_the_copy_of_an_aggregate_has_no_smallest_size_and_is_not_counted():
    store = _store()
    ctx = FakeCtx(rows=12)
    assert store.keep(ctx, _src("a"), ["Region"], NONE, min_rows=0) and ctx.counts == 0
    assert store.keep(ctx, _src("wide"), ["Region"], INDEXES) is None and ctx.counts == 1  # the wide table has its setting's


def test_a_copy_kept_and_never_pinned_expires():
    store = _store()
    ctx = FakeCtx(rows=5_000_000)
    sid = store.keep(ctx, SRC, ["Region"], INDEXES)
    assert store.has(SRC, ["Region"], INDEXES) and store._pinned() == set()
    store.redis.zadd(ATIME_ZSET, {sid: time.time() - 100_000})
    assert store.evict(ctx, 1800) == 1 and not store.has(SRC, ["Region"], INDEXES)


def test_the_models_copies_do_not_take_the_viewers_places():
    from app.engine.matview import MAX_TABLES

    store = _store()
    ctx = FakeCtx(rows=5_000_000)
    for i in range(MAX_TABLES):
        store.keep(ctx, _src(f"a{i}"), ["Region"], NONE, min_rows=0)
    assert store.resolve(ctx, DataSource(bucket="b", key="datasets/1/v.parquet")) is not None


def test_the_last_places_are_for_the_wide_tables():
    from app.engine.matview import MAX_MODEL_AGGREGATES

    store = _store()
    ctx = FakeCtx(rows=5_000_000)
    made = [store.keep(ctx, _src(f"a{i}"), ["Region"], NONE, min_rows=0) for i in range(MAX_MODEL_AGGREGATES + 1)]
    assert made[-1] is None and None not in made[:-1]
    assert store.pin(ctx, SRC, ["Region"], INDEXES, "g") is not None


def test_a_wide_table_nobody_reads_stays_while_its_aggregates_are_read():
    from app.engine.matview import PINNED_MAX_IDLE_SECONDS

    store = _store()
    ctx = FakeCtx(rows=5_000_000)
    wide = store.pin(ctx, SRC, ["Region"], INDEXES, "g")
    agg = store.keep(ctx, _src("a"), ["Region"], NONE, min_rows=0)
    store.pin_members("g", [agg])
    store.redis.zadd(ATIME_ZSET, {wide: time.time() - 2 * PINNED_MAX_IDLE_SECONDS})
    assert store.evict(ctx, 1800) == 0 and store._pinned() == {wide, agg}


def test_a_build_that_failed_is_not_tried_again_by_the_same_run():
    store = _store()

    class Boom(FakeCtx):
        def matview_build(self, *a, **k):
            self.built.append("tried")
            raise RuntimeError("no grant")

    ctx = Boom(rows=5_000_000)
    assert store.keep(ctx, SRC, ["Region"], INDEXES) is None
    assert store.pin(ctx, SRC, ["Region"], INDEXES, "g") is None and ctx.built == ["tried"]
