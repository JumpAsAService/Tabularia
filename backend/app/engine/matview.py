"""Materializing large datasets on the ClickHouse server, for the viewer.

The viewer always queries WITHOUT a cache (filters, charts and pivots change all the
time): with the external ClickHouse engine every query reads the parquet again from the
storage with the `s3()` table function. On a full scan (a chart, a pivot, a sort) that
costs: reading and parsing the parquet every time. Copying the dataset ONCE into a
`MergeTree` table on the server and pointing the next queries there is 2–6× faster, and
the gain grows with the size.

This module is the POLICY: when it pays, how not to do it twice, how not to leave
orphaned copies. The five concrete SQL operations (count, check, build, drop, list) are
on `ClickHouseContext`, the only one that can talk to the server — so there is no SQL
here and the policy is tested with a fake context.

Security boundary. These tables copy a whole dataset into a database SHARED by every
run. The `sql` node forbids the table functions of external access but not a
`FROM <table>`: if the name could be derived from the S3 key, whoever knew it could join
the copy of a dataset the gateway would not let them see. So the name is an HMAC with
the deployment's Fernet key (secret, stable across workers and restarts): deterministic
so it can be reused, but not computable from outside. The table holds only the same data
as the parquet the user is looking at already: not a new way in, a faster copy of the
same.

Best effort as the step cache: any error (permissions, a missing database, Valkey down)
falls back on the usual `s3()` path, never an error for the user.
"""
from __future__ import annotations

import hashlib
import hmac
import json
import logging
import re
import time
from dataclasses import dataclass

import redis

from app.core.config import get_settings
from app.engine.chdb_ops import _qi

logger = logging.getLogger(__name__)

# the table name's prefix: recognizable by the sweep of the orphans
TABLE_PREFIX = "_mv_"
# an additional server's: `_mvs_<name>_`, which does not start with the one above
SERVER_TABLE_PREFIX = "_mvs_"
INDEX_SET = "dataprep:matview"  # SET Valkey: source id materializzati
ATIME_ZSET = "dataprep:matview:atime"  # ZSET: source id -> last access (unix ts)
# ZSET: source id below the threshold -> when it was counted (negative cache). A
# sorted set, so the TTL sweep can prune it: every refresh is a new source id.
SMALL_ZSET = "dataprep:matview:small:z"
SMALL_SET = "dataprep:matview:small"  # the unpruned SET of earlier releases: deleted by the sweep
# HASH: group → the source id of the copy pinned for it. A pinned copy is one a run has built for a model
# (semantic/layout.py): it does not expire by inactivity, as it would be built again by the first question; it lives
# until the group pins another one.
PINNED_HASH = "dataprep:matview:pinned"
FAILED_ZSET = "dataprep:matview:failed"  # ZSET: source id -> when it last failed
MODELS_SET = "dataprep:matview:models"  # SET: of the source ids with a table, those that are copies of a model's tables
# After a failure, a wait before trying again: without it EVERY preview starts the
# copy of the whole dataset again (a missing grant, a full disk, a worker killed by
# the timeout) and the viewer stays SLOWER for ever than before the feature existed.
FAILURE_BACKOFF_SECONDS = 600
# A cap on the live copies: `sort_keys` is part of the identity, so whoever varies
# the keys makes distinct copies of the same data. The TTL alone is not enough to
# protect the shared server's disk.
MAX_TABLES = 32
# The models' copies (a wide table and its aggregates each) are counted apart: twenty tiles' worth of a model must not
# take the viewer's places, nor the other way round.
MAX_MODEL_TABLES = 256
# The last places are for the wide tables: without its own a model is read from the files, aggregates and all.
MAX_MODEL_AGGREGATES = 200
# A pinned copy that nobody has read for this long is let go: the model it belonged to may be deleted, be live again
# or run on another engine, and nothing else would ever say so. It goes back to the normal cycle of the TTL.
PINNED_MAX_IDLE_SECONDS = 7 * 24 * 3600


def clean_keys(sort_keys) -> list[str]:
    """The ORDER BY columns, as written once for the pin, the question and the build (names are stripped)."""
    return [k.strip() for k in (sort_keys or []) if isinstance(k, str) and k.strip()]


def clean_indexes(indexes) -> dict[str, list[str]]:
    """{"minmax": [...], "bloom": [...]} with only the non-empty names, whatever came in."""
    out: dict[str, list[str]] = {}
    for kind in ("minmax", "bloom"):
        names = (indexes or {}).get(kind) if isinstance(indexes, dict) else None
        out[kind] = [n.strip() for n in (names or []) if isinstance(n, str) and n.strip()]
    return out


def is_model_copy(indexes) -> bool:
    """A copy asked for with a layout (even an empty one) is a table of a semantic model: it follows its own
    setting (`materialize_model_min_rows`), not the viewer's. The viewer never has a layout."""
    return isinstance(indexes, dict)


@dataclass(frozen=True)
class RegistryKeys:
    """The keys on Valkey of one server's registry: the ones above for the default server, with its name after
    them for an additional one."""

    index_set: str
    atime_zset: str
    small_zset: str
    small_set: str
    pinned_hash: str
    failed_zset: str
    models_set: str

    @classmethod
    def of(cls, server: str | None) -> "RegistryKeys":
        end = f"@{server}" if server else ""
        return cls(*(key + end for key in (INDEX_SET, ATIME_ZSET, SMALL_ZSET, SMALL_SET, PINNED_HASH, FAILED_ZSET,
                                                 MODELS_SET)))


class MatViewStore:
    """The registry of the materializations on Valkey + the decision whether and when.

    Three sets, kept aligned with each other and with the server:
    - INDEX_SET   the source ids with a live table;
    - ATIME_ZSET  their last access, for the TTL drop;
    - SMALL_ZSET  the ids seen below the threshold already, not to count them again at
                  every preview (the datasets' keys are immutable: below the threshold
                  today, below it tomorrow → no invalidation). Pruned after the TTL with
                  FAILED_ZSET: a source counted again after that costs one count.
    """

    server: str | None = None  # an additional server's name; None = the default one

    def __init__(self, redis_client, cfg, server: str | None = None):
        self.redis = redis_client
        self.server = server
        self.keys = RegistryKeys.of(server)
        # apart from the default server's, and from every other's: two servers may be one address and one
        # database (two users of it), and each sweep drops the copies with its prefix that it does not know
        self.prefix = f"{SERVER_TABLE_PREFIX}{server}_" if server else TABLE_PREFIX
        self.cfg = cfg

    # the copies' threshold and lifetime are set from the panel (core/panel_settings.py)
    @property
    def cfg(self):
        from app.core import clickhouse_servers, panel_settings

        if self.server:
            return clickhouse_servers.config(self.server) or self._cfg
        return panel_settings.overlapping(self._cfg, "clickhouse_external")

    @cfg.setter
    def cfg(self, value) -> None:
        self._cfg = value

    # ── identity ────────────────────────────────────────────────────────────
    @staticmethod
    def _sid(source, sort_keys=None, indexes=None) -> str:
        # the keys are part of the IDENTITY: changing them must give a new table (with
        # another ORDER BY), not reuse the old one. So are the indexes, marked, so that a
        # copy with them is never taken for the one the viewer made with the same keys
        base = f"{source.bucket}/{source.key}"
        keys = clean_keys(sort_keys)
        sid = f"{base}|sk={','.join(keys)}" if keys else base
        ix = clean_indexes(indexes)
        if ix["minmax"] or ix["bloom"]:
            digest = hashlib.sha256(json.dumps(ix, separators=(",", ":")).encode()).hexdigest()[:12]
            sid += f"|ix={digest}"
        return sid

    def _secret(self) -> bytes:
        # the Fernet key is required (check_required_secrets): the fallback only keeps
        # a test that does not set it from raising
        return (get_settings().security.fernet_key or "tabularia-matview").encode()

    def table_name(self, sid: str) -> str:
        digest = hmac.new(self._secret(), sid.encode(), hashlib.sha256).hexdigest()
        return f"{self.prefix}{digest[:32]}"

    def _on_server(self, ctx, db: str) -> list[tuple[str, float]]:
        """The copies there are in the database, with those left half made: (name, time of the DDL). The names are
        matched whole. The database is the administrator's, and a table of theirs may begin as ours do: it must
        never be taken for an orphan and dropped."""
        ours = re.compile(re.escape(self.prefix) + r"[0-9a-f]{32}(_tmp_[0-9a-f]{8})?")
        return [(name, mtime) for name, mtime in ctx.matview_list(db, self.prefix) if ours.fullmatch(name)]

    def _qualified(self, table: str) -> str:
        return f"{_qi(self.cfg.matview_database)}.{_qi(table)}"

    # ── decision (called by ClickHouseContext.scan on the root source) ──
    def resolve(self, ctx, source, sort_keys=None, indexes=None) -> str | None:
        """The qualified name of the table to read instead of `s3()`, or None to stay on
        `s3()`. Materializes lazily at the first request for a dataset above the
        threshold; for the others a no-op after the first time. The copy inherits
        `sort_keys` as its ORDER BY and `indexes` as its skipping indexes (see ctx.matview_build)."""
        cfg = self.cfg
        model = is_model_copy(indexes)
        if not (cfg.materialize_models_enabled if model else cfg.materialize_enabled):
            return None
        sid = self._sid(source, sort_keys, indexes)
        db = cfg.matview_database
        table = self.table_name(sid)
        try:
            if self._is_small(sid) or self._failed_recently(sid):
                return None
            known = self._known(sid)
            if known is None:
                return None  # the registry does not answer: a copy made now could not be recorded, s3() it is
            if known:
                if ctx.matview_exists(db, table):
                    self._touch(sid)
                    return self._qualified(table)
                self._forget(sid)  # gone underneath (drop, TTL): made again
            if model:
                # A question never builds the copy of a model's table: it would pay for it, up to the
                # cap, with someone waiting. The run that wrote the table did (`pin`); no copy → s3()
                return None
            rows = ctx.matview_count(source)
            if rows < cfg.materialize_min_rows:
                self._mark_small(sid)
                return None
            # cap on the live copies: beyond it, s3() stays (no error)
            try:
                live = len(self._on_server(ctx, db)) - self._model_copies()
            except Exception:
                live = 0
            if live >= MAX_TABLES:
                logger.warning(
                    "matview: %d copies there already (cap %d), staying on s3() for %s",
                    live, MAX_TABLES, sid,
                )
                return None
            ctx.matview_build(db, table, source, sort_keys, indexes)
            self._mark(sid)
            logger.info("materialized the source %s in %s (%d rows)", sid, table, rows)
            return self._qualified(table)
        except Exception as e:  # best effort: always down to s3(), never an error
            from app.engine.query_tag import was_interrupted

            if was_interrupted(e):  # a superseded preview: not a failure of the copy
                raise
            # records the failure: without it, the whole copy is tried again at EVERY preview
            self._mark_failed(sid)
            logger.warning("materialization failed for %s, staying on s3(): %s", sid, e)
            return None

    def discard(self, source, sort_keys=None, indexes=None) -> None:
        """Forgets the copy of a source whose table went away under a query, so the
        next preview reads the parquet or builds it again instead of failing."""
        self._forget(self._sid(source, sort_keys, indexes))

    def keep(self, ctx, source, sort_keys, indexes, min_rows: int | None = None) -> str | None:
        """Builds and registers the copy of a model's table now, without pinning it: `pin` does that once the run is
        delivered, and one never pinned expires as any copy does. The answer is its source id, or None when there is
        none: switched off, below `min_rows` (the setting's when not given; 0 = any size, a model's aggregate), over the models' cap, or
        failed. Best effort: nothing is raised, but an interruption."""
        cfg = self.cfg
        if not cfg.materialize_models_enabled:
            return None
        min_rows = cfg.materialize_model_min_rows if min_rows is None else min_rows
        sid = self._sid(source, sort_keys, indexes)
        db = cfg.matview_database
        table = self.table_name(sid)
        try:
            known = self._known(sid)
            if known is None:
                return None  # the registry does not answer: nothing could be recorded
            if known and ctx.matview_exists(db, table):
                self._touch(sid)
                return sid
            if self._failed_recently(sid):
                return None  # the same run tried a moment ago (it asks before its aggregates, and again at its end)
            self._forget(sid)
            if min_rows > 0 and ctx.matview_count(source) < min_rows:
                self._mark_small(sid)
                return None
            places = MAX_MODEL_TABLES if min_rows > 0 else MAX_MODEL_AGGREGATES
            if self._model_copies() >= places:
                logger.warning("matview: %d copies of models there already, not making one of %s", places, sid)
                return None
            ctx.matview_build(db, table, source, sort_keys, indexes)
            self._mark(sid, model=True)
            logger.info("materialized the model's table %s in %s", sid, table)
            return sid
        except Exception as e:  # best effort, as resolve: the questions read the parquet
            from app.engine.query_tag import was_interrupted

            if was_interrupted(e):
                raise
            self._mark_failed(sid)
            logger.warning("the copy of %s failed: %s", sid, e)
            return None

    def pin(self, ctx, source, sort_keys, indexes, group: str) -> str | None:
        """Builds the copy of `source` (`keep`) and pins it to `group`: it is exempt from the TTL until the group pins
        another one (a model's next run). The copy it replaces is not dropped (a question may be reading it this moment): it
        goes back to the normal cycle and expires after the TTL of inactivity. With no copy the group is let go: the
        last one is of data that is gone, and would hold a place of the cap for ever."""
        if not self.cfg.materialize_models_enabled or not group:
            return None
        sid = self.keep(ctx, source, sort_keys, indexes)
        if sid is None:
            self._unpin(group)
        else:
            self._pin(group, sid)
        return sid

    def pin_members(self, group: str, sids: list[str]) -> None:
        """Pins the copies of the other tables of the group's run (a model's aggregates), and lets go of the ones the run
        before had and this one has not."""
        members = {f"{group}#{i}": sid for i, sid in enumerate(sids)}
        for member, sid in members.items():
            self._pin(member, sid)
        try:
            held = list(self.redis.hgetall(self.keys.pinned_hash))
        except redis.RedisError:
            return
        for member in held:
            if member.startswith(f"{group}#") and member not in members:
                self._unpin(member)

    def has(self, source, sort_keys=None, indexes=None) -> bool:
        """Whether a copy is registered: the registry's word alone, the server is not asked."""
        return self._is_known(self._sid(source, sort_keys, indexes))

    def drop_all(self, ctx) -> int:
        """Every copy of an additional server that is being removed, and its registry. It raises when the server does
        not answer: the administrator is told what is left there."""
        if not self.server:
            raise ValueError("the default server's copies are dropped by its sweep only")
        db = self.cfg.matview_database
        tables = [name for name, _ in self._on_server(ctx, db)]
        for name in tables:
            ctx.matview_drop(db, name)
        try:
            self.redis.delete(*vars(self.keys).values())
        except redis.RedisError:
            pass  # a copy that is not there is forgotten when it is looked for (see resolve)
        return len(tables)

    # ── periodic drop (called by the beat task) ───────────────────────────────
    def evict(self, ctx, ttl_seconds: int) -> int:
        """Drops the tables not accessed for more than `ttl_seconds` and the orphans (in the
        database but not in the registry, and older than the TTL: left by a worker that
        died between CREATE and RENAME, or by an emptied Valkey)."""
        db = self.cfg.matview_database
        cutoff = time.time() - ttl_seconds
        removed = 0
        self._reconcile()
        self._prune(cutoff)

        # A pinned copy does not expire. When the pins cannot be read, none is dropped by the TTL: this fails
        # CLOSED, as the sweep of the orphans below
        self._expire_pins()
        pinned = self._pinned(strict=True)
        expired = self._expired(cutoff) if pinned is not None else []
        if pinned is None:
            logger.warning("matview: pins unreadable, skipping the TTL drop")
        for sid in expired:
            if sid in pinned:
                continue
            # read again right before the drop: a preview may have used the copy
            # since the list above was taken, and is reading it now
            if self._accessed_since(sid, cutoff):
                continue
            try:
                ctx.matview_drop(db, self.table_name(sid))
            except Exception:
                logger.warning("drop of the expired matview %s failed", sid)
                continue
            self._forget(sid)
            removed += 1

        # The registry MUST be readable to sweep the orphans: if Valkey does not answer,
        # `_all_known` would come back empty and every live table would look ORPHANED,
        # all dropped (even under running queries, since metadata_modification_time is
        # the DDL's instant and does not move with use). As the step cache, this fails
        # CLOSED: no sweep.
        known_raw = self._all_known(strict=True)
        if known_raw is None:
            logger.warning("matview: registry unreadable, skipping the sweep of the orphans")
            return removed
        known = {self.table_name(s) for s in known_raw}
        try:
            server = self._on_server(ctx, db)
        except Exception:
            server = []
        for name, mtime in server:
            if name in known or mtime > cutoff:
                continue  # registered, or too recent (perhaps being made)
            try:
                ctx.matview_drop(db, name)
                removed += 1
            except Exception:
                pass

        if removed:
            logger.info("matview eviction: removed %d tables (ttl=%ds)", removed, ttl_seconds)
        return removed

    # ── Valkey registry (best effort: when it is down, the feature simply does nothing) ──
    def _is_known(self, sid: str) -> bool:
        return bool(self._known(sid))

    def _known(self, sid: str) -> bool | None:
        """Whether the copy is registered; None when Valkey does not answer."""
        try:
            return bool(self.redis.sismember(self.keys.index_set, sid))
        except redis.RedisError:
            return None

    def _all_known(self, strict: bool = False) -> set | None:
        """The registered ids. `strict=True` returns None when Valkey does not answer, to tell
        «no entries» from «I don't know» (see evict)."""
        try:
            return set(self.redis.smembers(self.keys.index_set))
        except redis.RedisError:
            return None if strict else set()

    def _expire_pins(self) -> None:
        """Lets go of the pins that must not outlive their reason: all of them when the models' copies are switched off (the
        administrator turned them off: they expire as any copy does), and those not read for PINNED_MAX_IDLE_SECONDS."""
        try:
            if not self.cfg.materialize_models_enabled:
                self.redis.delete(self.keys.pinned_hash)
                return
            cutoff = time.time() - PINNED_MAX_IDLE_SECONDS
            pins = self.redis.hgetall(self.keys.pinned_hash)
            # a model's tables live together: the wide one stays while only its aggregates are read
            read: dict[str, float] = {}
            for group, sid in pins.items():
                model = group.split("#", 1)[0]
                read[model] = max(read.get(model, 0.0), self.redis.zscore(self.keys.atime_zset, sid) or 0.0)
            for group in pins:
                if read[group.split("#", 1)[0]] < cutoff:
                    self.redis.hdel(self.keys.pinned_hash, group)
        except redis.RedisError:
            pass

    def _pinned(self, strict: bool = False) -> set | None:
        """The source ids pinned. `strict=True` returns None when Valkey does not answer (see evict)."""
        try:
            return set(self.redis.hvals(self.keys.pinned_hash))
        except redis.RedisError:
            return None if strict else set()

    def _pin(self, group: str, sid: str) -> None:
        try:
            before = self.redis.hget(self.keys.pinned_hash, group)
            self.redis.hset(self.keys.pinned_hash, group, sid)
            if before is not None and before != sid:
                self._release(before)
        except redis.RedisError:
            pass

    def _unpin(self, group: str) -> None:
        try:
            before = self.redis.hget(self.keys.pinned_hash, group)
            if before is not None:
                self.redis.hdel(self.keys.pinned_hash, group)
                self._release(before)
        except redis.RedisError:
            pass

    def _release(self, sid: str) -> None:
        """A copy no longer pinned: its time of inactivity starts now, so a question that is reading it is not cut."""
        if sid in (self._pinned() or ()):
            return  # another group holds it too
        self._touch(sid)

    def _model_copies(self) -> int:
        try:
            return int(self.redis.scard(self.keys.models_set))
        except redis.RedisError:
            return 0

    def _mark(self, sid: str, model: bool = False) -> None:
        try:
            if model:
                self.redis.sadd(self.keys.models_set, sid)
            self.redis.sadd(self.keys.index_set, sid)
            self.redis.zadd(self.keys.atime_zset, {sid: time.time()})
            self.redis.zrem(self.keys.small_zset, sid)
            self.redis.zrem(self.keys.failed_zset, sid)
        except redis.RedisError:
            pass

    def _touch(self, sid: str) -> None:
        try:
            self.redis.zadd(self.keys.atime_zset, {sid: time.time()})
        except redis.RedisError:
            pass

    def _forget(self, sid: str) -> None:
        try:
            self.redis.srem(self.keys.index_set, sid)
            self.redis.zrem(self.keys.atime_zset, sid)
            self.redis.srem(self.keys.models_set, sid)
        except redis.RedisError:
            pass

    def _reconcile(self) -> None:
        """Restores the invariant SET == ZSET (as StepCache._reconcile). An entry in the SET
        without an `atime` — two non-atomic commands interrupted half way — would be
        INVISIBLE to the TTL and at the same time protected from the sweep of the
        orphans: a copy of several GB would stay on the server for ever."""
        try:
            in_set = set(self.redis.smembers(self.keys.index_set))
            in_zset = set(self.redis.zrange(self.keys.atime_zset, 0, -1))
            now = time.time()
            for sid in in_set - in_zset:
                self.redis.zadd(self.keys.atime_zset, {sid: now})  # adopted into the TTL cycle
            for sid in in_zset - in_set:
                self.redis.zrem(self.keys.atime_zset, sid)
            for sid in set(self.redis.smembers(self.keys.models_set)) - in_set:
                if not self.redis.sismember(self.keys.index_set, sid):  # read again: one just made has both
                    self.redis.srem(self.keys.models_set, sid)
            # a pin of a copy that is not in the registry any more (dropped, or forgotten after a failure)
            for group, sid in self.redis.hgetall(self.keys.pinned_hash).items():
                # read again: a pin written since the snapshot is another one, and stays
                if sid not in in_set and self.redis.hget(self.keys.pinned_hash, group) == sid:
                    self.redis.hdel(self.keys.pinned_hash, group)
        except redis.RedisError:
            pass

    def _failed_recently(self, sid: str) -> bool:
        try:
            failed_at = self.redis.zscore(self.keys.failed_zset, sid)
        except redis.RedisError:
            return False
        return failed_at is not None and failed_at >= time.time() - FAILURE_BACKOFF_SECONDS

    def _accessed_since(self, sid: str, cutoff: float) -> bool:
        try:
            atime = self.redis.zscore(self.keys.atime_zset, sid)
        except redis.RedisError:
            return True  # unknown: keep the table, the next sweep decides
        return atime is not None and atime > cutoff

    def _prune(self, cutoff: float) -> None:
        """Keeps the negative caches from growing forever: failures older than the
        back-off decide nothing any more, and "below the threshold" is counted again
        after the TTL."""
        try:
            self.redis.zremrangebyscore(self.keys.failed_zset, "-inf", time.time() - FAILURE_BACKOFF_SECONDS)
            self.redis.zremrangebyscore(self.keys.small_zset, "-inf", cutoff)
            self.redis.delete(self.keys.small_set)
        except redis.RedisError:
            pass

    def _mark_failed(self, sid: str) -> None:
        try:
            self.redis.zadd(self.keys.failed_zset, {sid: time.time()})
        except redis.RedisError:
            pass

    def _is_small(self, sid: str) -> bool:
        try:
            return self.redis.zscore(self.keys.small_zset, sid) is not None
        except redis.RedisError:
            return False

    def _mark_small(self, sid: str) -> None:
        try:
            self.redis.zadd(self.keys.small_zset, {sid: time.time()})
        except redis.RedisError:
            pass

    def _expired(self, cutoff: float) -> list:
        try:
            return list(self.redis.zrangebyscore(self.keys.atime_zset, "-inf", cutoff))
        except redis.RedisError:
            return []
