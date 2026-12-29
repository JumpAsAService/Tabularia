"""
The "external ClickHouse" engine: the transformations run on a REMOTE ClickHouse
server (managed cloud such as Scaleway or ClickHouse Cloud, or self-hosted) instead
of in the worker process. Optional: on when `CLICKHOUSE_EXTERNAL__HOST` is set.

It reuses chDB's SQL builders ENTIRELY (`chdb_ops`: the same dialect, the same 16+
operations): the chain of steps is one nested SELECT the server optimizes and runs.
Only the TRANSPORT of the data changes, chosen in the configuration:

- `s3` (production): the server reads the sources and writes the results DIRECTLY on
  the object storage with the `s3()` table function → no data goes through the
  worker, which sends only SQL. The storage must be reachable from the server
  (typically ClickHouse and object storage of the same cloud, or an exposed MinIO).
  The S3 credentials travel in the query, unless `s3_named_collection`.
- `push` (the universal fallback): the worker loads the source into a staging table
  (`MergeTree`, by Arrow row group) and streams the result back (`FORMAT Parquet`
  over HTTP). Works with any ClickHouse, even one that cannot see the storage, but
  the data goes through the worker.

Preview = `LIMIT n` as Parquet (small, in RAM). Run = materialized on the server
(s3) or streamed to a file (push). An incremental step cache like chDB's, DuckDB's
and Polars', namespaced with the tag `clickhouse`.

Fork-safe: clickhouse-connect is pure HTTP (no native threads), so it can be
registered eagerly in Celery's parent — unlike chDB.
"""
from __future__ import annotations

import io
import threading
import time
import logging
import os
import re
import tempfile
import uuid
from typing import Any

import polars as pl
import pyarrow as pa
import pyarrow.parquet as pq
from botocore.exceptions import ClientError

from app.core import clickhouse_servers, panel_settings
from app.core.config import ClickHouseExternalSettings, get_settings
from app.engine import parts, storage_direct
from app.engine.base import DataSource, Engine, Operation, PreviewResult, RunResult, preview_rows
from app.engine.cache import StepCache, plan_hashes, source_fingerprint
from app.engine.ch_schema import DescribedChain
from app.engine.matview import MatViewStore, clean_indexes, clean_keys
from app.engine.chdb_ops import _bare_type, _lit, _qi, _zero_signless, get_chdb_operation, op_sort, temporal_safe_sql
from app.engine.pieces import HEAVY, forgets_order, order_after, pieces_for, stops_early
from app.engine.principal import AI, current_principal
from app.engine.exceptions import EngineError, OperationError, SourceNotFoundError
from app.engine.polars_engine import _coerce_ops, _columns_of
from app.engine.stats.catalog import is_stat_operation
from app.engine.temporal import naive_utc, rewrite_parquet_naive_utc
from app.engine.query_tag import current_query_cache, current_query_size, current_query_tag, current_query_time, is_safe_tag, was_interrupted
from app.engine.stepcache_defer import max_step_rows
from app.observability import preview_stats

logger = logging.getLogger(__name__)

_NOT_FOUND_CODES = {"404", "NoSuchKey", "NoSuchBucket"}

# settings of the queries that PRODUCE parquet (previews and materializations):
# without `string_as_string` ClickHouse writes strings as BYTE_ARRAY without a
# logical type → Polars would read them as Binary.
_PARQUET_OUT = {"output_format_parquet_string_as_string": 1,
                # writing to the storage: parts double in size every 100 (ClickHouse's
                # default is every 500, which stops at ~24 GB on a storage that takes at
                # most 1,000 parts, as Scaleway's does)
                "s3_upload_part_size_multiply_parts_count_threshold": 100}

# the server's own Parquet writer (0 = the Arrow library's)
_PARQUET_ENCODER = "output_format_parquet_use_custom_encoder"

# operations that force a full SCAN (ClickHouse reads many or all of the rows):
# there oversubscribing the threads pays. The others (filter, projection with a
# LIMIT) stop early and would slow down with too many threads: they keep the default.
_SCAN_HEAVY = frozenset({"group_by", "pivot", "unpivot", "sort", "join", "union", "unique", "sql"})

# The copy runs WITHIN the preview request, which the API abandons after 120 s
# (PREVIEW_TIMEOUT_SECONDS), revoking the task: the worker is ended with a signal,
# the `except` that drops the temporary table does NOT run and an orphan stays. With
# a lower cap the copy fails by itself, cleanly: cleanup done, backoff recorded,
# preview served from s3().
_MATERIALIZE_MAX_SECONDS = 60
# a text column with at most this many distinct values gets a `set` index, any other a bloom filter
_SET_MAX = 256
# the cardinality is measured on this many rows, in this many seconds at most
_DISTINCT_SAMPLE_ROWS = 1_000_000
_DISTINCT_MAX_SECONDS = 20

# one ClickHouse client per thread (see _client): the handshake costs more than the query
_CLIENTS_PER_THREAD = threading.local()
# set while the column profile's queries run in this thread (ClickHouseEngine._through_sql)
_SAMPLING = threading.local()
# how long a client may stay idle before it is validated again (seconds)
_VALIDATE_CLIENT_AFTER = 30.0


def _needs_scan_tuning(ops) -> bool:
    # a statistics operation aggregates every row it is given: a scan as a group_by's
    types = [o.type if hasattr(o, "type") else o.get("type") for o in ops]
    return any(t in _SCAN_HEAVY or is_stat_operation(t) for t in types)


# the steps that reduce the rows to groups: after them the whole result is computed before its first
# row comes out, whatever LIMIT follows
_AGGREGATING = frozenset({"group_by", "pivot"})
# the column the total travels in, next to a preview's rows (see rows_with_total_sql)
_TOTAL_COLUMN = "__tab_total"


def _ends_in_aggregation(ops) -> bool:
    """See rowcount.ends_in_aggregation (shared with the DuckDB engine)."""
    from app.engine.rowcount import ends_in_aggregation

    return ends_in_aggregation(ops)


def rows_with_total_sql(sql: str, columns: list[str], n: int) -> str:
    """The first `n` rows of `sql` and, in `_TOTAL_COLUMN` of each, how many rows `sql` has.

    One pass, constant memory: the rows go by through a count that keeps the first `n`. After an
    aggregation everything is computed before the LIMIT anyway, so the count is free, while asking
    it apart (the Viewer does, when a table is cut at 500 rows) runs the aggregation again: measured
    on a billion rows grouped by 1,000 agents, 17.8 s for the rows and 9.3 s more for the count,
    against 19.7 s for both. The rows are those of `LIMIT n` in the same order, checked with 8 and
    with 16 threads: after a sort the result is one stream, and one stream is aggregated by one
    thread. No rows at all gives no row, and so no total: the caller knows it is zero.
    """
    names = ", ".join(_qi(c) for c in columns)
    elems = ", ".join(f"tupleElement(__r, {i}) AS {_qi(c)}" for i, c in enumerate(columns, 1))
    return (f"SELECT {elems}, __n AS {_qi(_TOTAL_COLUMN)} FROM (SELECT __n, arrayJoin(__rs) AS __r FROM "
            f"(SELECT count() AS __n, groupArray({n})(tuple({names})) AS __rs FROM ({sql})))")


def _effective_scan_threads(target: int, server_threads: int) -> int:
    """Threads to impose on a scan: `target`, but only when it RAISES the server's default
    (= its cores). 0 = leave it alone (off, or a server large enough already)."""
    if target <= 0:
        return 0
    if server_threads and target <= server_threads:
        return 0
    return target


# where a loop keeps its iterations' results while its chain runs (ClickHouseContext.loop_parts)
LOOP_PREFIX = "cache/loop"
# a part older than this, and than the longest a run may last, belongs to a chain that is over, whatever became of
# its worker
LOOP_PARTS_MAX_AGE_SECONDS = 6 * 3600


def sweep_loop_parts(storage, bucket: str, now: float | None = None) -> int:
    """Removes the loops' parts a chain did not remove itself (its worker died): those older than
    LOOP_PARTS_MAX_AGE_SECONDS, and than a run may last with an hour more. Returns how many. Called by the cache's
    periodic sweep."""
    age = max(LOOP_PARTS_MAX_AGE_SECONDS, get_settings().celery.task_time_limit + 3600)
    cutoff = (now if now is not None else time.time()) - age
    old = []
    paginator = storage.client.get_paginator("list_objects_v2")
    for page in paginator.paginate(Bucket=bucket, Prefix=LOOP_PREFIX + "/"):
        for obj in page.get("Contents", []):
            modified = obj.get("LastModified")
            if modified is not None and modified.timestamp() < cutoff:
                old.append(obj["Key"])
    for i in range(0, len(old), 1000):
        storage.delete_objects(bucket, old[i:i + 1000])
    return len(old)


# the tag of the queries someone is waiting for at the screen (app/tasks/jobs.py: previews, counts, profiles)
_INTERACTIVE_TAG = "tab-prev:"


def interactive_leash(tag: str | None) -> int:
    """Seconds after which the server itself stops a query tagged as interactive: the engine API's
    preview timeout and a few more, so the API's own answer comes first. 0 = not interactive."""
    if not tag or not tag.startswith(_INTERACTIVE_TAG):
        return 0
    try:
        from app.core.panel_settings import value_at_start

        return int(float(value_at_start("PREVIEW_TIMEOUT_SECONDS"))) + 5
    except Exception:  # noqa: BLE001 — a setting that cannot be read: the default's leash
        return 125


def memory_guard(limit: int, user_limit: int = 0) -> dict[str, Any]:
    """The settings that keep a query inside `limit` bytes of the server's memory (0 = none).

    A limit alone makes a large query FAIL; what lets it finish is spilling to disk, and the server
    does that only at thresholds given in bytes. Measured on ClickHouse 25.3, with synthetic data
    and with the sample flows on 42 million rows read from S3:
    - the server's defaults (`max_bytes_ratio_before_external_*` = 0.5) never spilled under a
      query's limit: the ratio is of the server's memory. A group by, a sort and a join each ended
      at the limit;
    - join: `grace_hash` is the one algorithm that spills for every kind of join (inner, left, semi
      and full were tried; `auto` leaves a full join in memory, `full_sorting_merge` refuses the
      joins the engine writes). Its memory is about 1.6 times `max_bytes_in_join` for each join of
      the chain, and a chain often has two: a tenth of the limit each. On a large table joined to
      a small one it costs 15% more time than the server's default (`parallel_hash`), which on two
      joins of 42 and 12 million rows took 7.7 GB, and over 10 GB with two threads;
    - group by and sort: the server compares their threshold with the memory of the WHOLE query,
      the joins' hash tables included. At a third of the limit, a query whose joins held 6 GB wrote
      2,650 parts of an aggregation of a few groups to disk and read them back: 12 of its 31
      seconds. At 45% of the limit they spill for their own size and not for two joins' (a group
      by peaks at 1.35 times its threshold, a sort at its threshold), and the three together still
      fit the limit;
    - DISTINCT cannot spill: past its own cap it fails by name instead of taking the query to the
      limit. It peaks at twice the cap, so a quarter. A run does not use it to remove duplicate rows:
      it groups them (`ClickHouseContext.spills_distinct`).
    """
    out: dict[str, Any] = {}
    if limit > 0:
        out.update({
            "max_memory_usage": limit,
            "max_bytes_before_external_group_by": limit * 9 // 20,
            "max_bytes_before_external_sort": limit * 9 // 20,
            "join_algorithm": "grace_hash",
            "max_bytes_in_join": limit // 10,
            "max_bytes_in_distinct": limit // 4,
            "distinct_overflow_mode": "throw",
        })
    if user_limit > 0:
        out["max_memory_usage_for_user"] = user_limit
    return out


# what a query takes whatever its threads (a join's buckets, the upload of its output), and what each thread adds
_MEMORY_OF_A_QUERY = 640 * 1024**2
_MEMORY_OF_A_THREAD = 96 * 1024**2


def threads_within(limit: int) -> int:
    """The most threads a query limited to `limit` bytes is given. 0 = no limit, so none of ours.

    Each thread holds its own row group while it reads, and its own while it writes: the server's default, one a
    core, made a query fail for the number of cores of its machine. Measured on 24.8 with a limit of 1.43 GB: 42
    million rows joined to 12 million and written to S3 peaked at 852 MB with 4 threads, 997 with 8, 1,326 with 16,
    and failed with 24. Under a limit of 768 MiB four threads were too many."""
    return max(1, (limit - _MEMORY_OF_A_QUERY) // _MEMORY_OF_A_THREAD) if limit > 0 else 0


# A run that saves memory (ClickHouseContext.divide): what a piece may weigh of a query's limit, and the limit assumed
# where there is none. 42 million rows joined to 12 million ended under 768 MB in 4 pieces, whole they did not
_PIECE_SHARE = 0.3
_ASSUMED_LIMIT = 2 * 1024**3
# the types a parquet file has no form for that this server reads back: kept as text
_NOT_IN_A_FILE = ("Int128", "Int256", "UInt128", "UInt256", "IPv4", "IPv6", "UUID", "Enum")
_NO_FILE = re.compile(r"\b(Variant|Dynamic|JSON|Object|Interval\w*|Time|Time64|Nothing|AggregateFunction)\b")


def _in_no_file(schema: list[tuple[str, str]]) -> bool:
    """Whether a column has a type that is not written to a parquet file at all (a union of a text and a number is a
    Variant from 26.1)."""
    return any(_NO_FILE.search(typ) for _, typ in schema)


def _sorts_by_stream(client) -> bool:
    """Whether the server compares `max_bytes_before_external_sort` with what EACH thread of a sort holds, as it did
    before 25.1, and not with the memory of the whole query. Unknown = no."""
    try:
        major, minor = (int(n) for n in str(client.server_version).split(".")[:2])
        return (major, minor) < (25, 1)
    except Exception:  # noqa: BLE001 - a double, or a version that does not read as one
        return False


def _clean_error(e: Exception, host: str | None = None, port: int | None = None) -> str:
    """The ClickHouse server's message (see app.ingest.db_errors): the text of
    `DB::Exception` without the HTTP noise, even when the stream breaks half way.
    Labelled «ClickHouse: …» already: not to be set into another sentence that
    repeats the database's name. For the memory it says where the limit is changed: it is often Tabularia's
    own (`memory_guard`), not the server's."""
    from app.ingest.db_errors import describe_db_error

    text = describe_db_error(e, "clickhouse", host, port)
    return f"{text} {_MEMORY_WHERE}" if "code 241" in text or "out of memory" in text.lower() else text


_MEMORY_WHERE = ("The steps of a flow run as one query: the one that took the memory may come before the one that fails. "
                 "Tabularia's own limits for this engine are in Administration → Settings → ClickHouse.")


_MAX_STRUCTURE_TEXT = 8000  # characters of an explicit s3() structure, past which the server infers it instead

_QUERY_CACHE_SETTINGS = ("use_query_cache", "query_cache_ttl", "query_cache_nondeterministic_function_handling",
                         "query_cache_system_table_handling")


_DEFAULT_QUERY_SIZE = 256 * 1024  # ClickHouse's own max_query_size


def _server_has_setting(client, name: str) -> bool:
    """Whether the server knows the setting `name` (read from `server_settings`, as the driver does to refuse an
    unknown one) and lets this user change it: unknown or unreadable = no, so an old server is never asked for it."""
    try:
        known = client.server_settings
        return name in known and not getattr(known[name], "readonly", 0)
    except Exception:  # noqa: BLE001 - a double, or a client that did not read the server's settings
        return False


def _default_threads(client) -> int:
    """The `max_threads` a query of this user has when none is asked: the server's cores, or its profile's. 0 = unknown."""
    try:
        said = re.search(r"\d+", str(client.server_settings["max_threads"].value))  # «4», or «'auto(4)'»
        return int(said.group()) if said else 0
    except Exception:  # noqa: BLE001 - a double, or a client that did not read the server's settings
        return 0


def _server_has_query_cache(client) -> bool:
    """Whether the server knows every setting of its query cache and lets this user change them. The driver refuses a
    setting the server does not know (`query_cache_system_table_handling` came with 24.4) or a read-only one, and the
    question would fail with it: unknown = no."""
    try:
        known = client.server_settings
        return all(name in known and not getattr(known[name], "readonly", 0) for name in _QUERY_CACHE_SETTINGS)
    except Exception:  # noqa: BLE001 - a double, or a client that did not read the server's settings
        return False


def s3_table_function(cfg: ClickHouseExternalSettings, source: DataSource, keys: list[str] | None = None,
                      structure: str | None = None) -> str:
    """`s3(...)` pointing at the object `source`, as the server `cfg` reaches the storage.
    `keys`: the files that ARE the source when it is kept in parts (engine/parts.py), read as
    one table through a list in braces. `structure`: the columns written out (engine/clickhouse_structure.py), so
    the server does not read the footer and ask the storage again at every statement."""
    endpoint = (cfg.s3_endpoint or get_settings().storage.endpoint).rstrip("/")
    url = f"{endpoint}/{source.bucket}/{storage_direct.braces(keys or [source.key])}"
    if cfg.s3_named_collection:
        extra = f", structure = {_lit(structure)}" if structure else ""
        return f"s3({_qi(cfg.s3_named_collection)}, url = {_lit(url)}, format = 'Parquet'{extra})"
    st = get_settings().storage
    extra = f", {_lit(structure)}" if structure else ""
    return f"s3({_lit(url)}, {_lit(st.access_key)}, {_lit(st.secret_key.get_secret_value())}, 'Parquet'{extra})"


# POSITIVE outcomes of the existence check, per process: (bucket, key) -> expiry.
# A HEAD to the object storage costs ~11 ms — a sixth of a fast preview — paid for
# EVERY source of EVERY preview (the join sides too), always on the same key. Keys
# are immutable (every refresh makes a new one), so a file that exists does not
# change under us. ONLY the positive is cached: a missing file may appear at any
# moment, and remembering it missing would fail a source just loaded.
_EXISTS_TTL = 60.0
_EXISTS: dict[tuple[str, str], float] = {}


def _source_exists(storage, source: DataSource) -> bool:
    """Whether the object exists, without downloading it (HEAD); the test doubles have
    `exists`. A positive outcome stays valid for some tens of seconds."""
    key = (source.bucket, source.key)
    expiry = _EXISTS.get(key)
    now = time.monotonic()
    if expiry is not None and expiry > now:
        return True
    if expiry is not None:
        _EXISTS.pop(key, None)
        if len(_EXISTS) > 4096:  # pruning: it must not grow for ever
            for k, v in list(_EXISTS.items()):
                if v <= now:
                    _EXISTS.pop(k, None)

    def _remember(outcome: bool) -> bool:
        if outcome:
            _EXISTS[key] = time.monotonic() + _EXISTS_TTL
        return outcome

    head = getattr(storage, "head_object", None)
    if head is None:
        exists = getattr(storage, "exists", None)
        return True if exists is None else _remember(bool(exists(source.bucket, source.key)))
    try:
        head(source.bucket, source.key)
        return _remember(True)
    except ClientError as e:
        code = str(e.response.get("Error", {}).get("Code", ""))
        if code in _NOT_FOUND_CODES:
            return False
        raise


# ── Arrow types → ClickHouse (for the staging tables of the push mode) ───────
def _ch_type(t: pa.DataType) -> str:
    if pa.types.is_boolean(t):
        return "Bool"
    if pa.types.is_signed_integer(t):
        return f"Int{t.bit_width}"
    if pa.types.is_unsigned_integer(t):
        return f"UInt{t.bit_width}"
    if pa.types.is_float16(t) or pa.types.is_float32(t):
        return "Float32"
    if pa.types.is_float64(t):
        return "Float64"
    if pa.types.is_decimal(t):
        return f"Decimal({t.precision}, {t.scale})"
    if pa.types.is_string(t) or pa.types.is_large_string(t) or pa.types.is_binary(t) or pa.types.is_large_binary(t):
        return "String"
    if pa.types.is_date(t):
        return "Date32"
    if pa.types.is_timestamp(t):
        scale = {"s": 0, "ms": 3, "us": 6, "ns": 9}[t.unit]
        return f"DateTime64({scale}, '{t.tz}')" if t.tz else f"DateTime64({scale})"
    if pa.types.is_null(t):
        return "String"
    raise EngineError(
        f"column type not supported by the external ClickHouse engine: {t}. "
        "Convert the column (cast) or use Polars/DuckDB for this flow."
    )


def _staging_ddl(schema: pa.Schema) -> str:
    return ", ".join(f"{_qi(f.name)} Nullable({_ch_type(f.type)})" for f in schema)



def _is_unknown_table(e: BaseException) -> bool:
    """True when ClickHouse answered that a table does not exist (code 60). The
    engine wraps the driver's error, so the cause chain is read too."""
    seen: BaseException | None = e
    while seen is not None:
        text = str(seen)
        if "UNKNOWN_TABLE" in text or "Code: 60." in text:
            return True
        seen = seen.__cause__
    return False

def _is_text_type(typ: str) -> bool:
    """Whether a column's server type holds text (the one a bloom filter index takes)."""
    t = str(typ)
    while t.startswith(("Nullable(", "LowCardinality(")):  # in any nesting: LowCardinality(Nullable(String))
        t = t[t.index("(") + 1:-1]
    return t.startswith(("String", "FixedString"))


class ClickHouseContext(DescribedChain):
    """The state of a chain running on the server: client, storage, transport, staging
    tables and temporary files to clean up. It has the same interface as `ChdbContext`
    (columns_of/scalar/distinct_*/build_right), so `chdb_ops` works unchanged."""

    engine_name = "clickhouse"

    def __init__(self, client, storage, cfg: ClickHouseExternalSettings, tmp: list[str],
                 preview_limit: int | None = None, matviews=None, allow_matview: bool = False,
                 sort_keys=None, cache=None, indexes=None):
        self.client = client
        self.storage = storage
        self.cfg = cfg
        self.tmp = tmp
        self.staging: list[str] = []  # staging tables (push) to drop
        self._n = 0
        self.preview_limit = preview_limit
        # materializing the root source: on in the viewer only (previews)
        self.matviews = matviews
        self.allow_matview = allow_matview
        # the ORDER BY columns the materialized copy must inherit
        self.sort_keys = clean_keys(sort_keys)
        # and the data skipping indexes it is given ({"minmax": [...], "bloom": [...]}, see semantic/layout.py)
        # None for the viewer, which has no layout: a dict, even an empty one, marks the copy of a model's table
        # (matview.is_model_copy), which follows the models' own setting and is never built by a question
        self.indexes = clean_indexes(indexes) if indexes is not None else None
        # the root source and the copy it is read from, once known: a chain that reads the same table again (a share
        # of a total, a year to date) reads the copy again
        self._root: DataSource | None = None
        self._root_table: str | None = None
        # where the ROOT source was read from: the MergeTree copy covers a narrow
        # case (the viewer's root, above the threshold, use_cache=False, transport
        # s3), so the NORMAL case stays s3(). Without this, a `query=5000ms` in the
        # logs could be a scan of the parquet or a read of the copy: opposite
        # diagnoses.
        self.root_source = "?"
        # the missing side of an outer join is NULL, as in every engine (a column that is
        # not Nullable, e.g. computed on the right, would otherwise be 0 / '')
        self.settings: dict[str, Any] = {"join_use_nulls": 1}
        # the id of the last statement sent (see _sent)
        self.statement_id: str | None = None
        # the engine's step cache, where a chain may keep an intermediate result of its own (stash)
        self.cache = cache
        # the loops of this chain: (bucket, prefix, how many parts), removed when the chain is done
        self.loops: list[tuple[str, str, int]] = []
        # a run computes the whole result: «remove duplicates» may group, which spills where DISTINCT cannot. A
        # preview keeps DISTINCT, which gives its first rows without reading the rest (see chdb_ops.op_unique)
        self.spills_distinct = False
        # a run of a flow that saves memory (`save_memory`): the statements that read a step computed already, and
        # those that read a source
        self.saves_memory = False
        self._kept: set[str] = set()
        self._scans: set[str] = set()
        # where `apply` is in its chain: whether the rows have an order, the sort just added (its input, its params, the
        # statement), and whether the steps that follow stop at the first rows
        self._in_order = False
        self._sorted: tuple[str, dict, str] | None = None
        self._stops_early = False
        self._ended_in_order = self._body_in_order = False  # of the last chain, of the last loop's iteration
        # the cumulative budget of a loop's iterations over the whole chain (see chdb_ops.op_foreach)
        self.foreach_iterations = 0
        # the server's memory is every user's: a limit per query, and spilling before it
        self.settings.update(memory_guard(cfg.max_memory_usage, cfg.max_memory_usage_for_user))
        # the label of the work in progress (see query_tag.py): lets the queries of
        # an interrupted preview be killed on the server. It travels in the QUERY ID of every
        # statement (see _sent) and not in `log_comment`: the log comment is part of the key of
        # ClickHouse's query cache, and a label that differs at every job would keep every
        # query out of it
        _tag = current_query_tag()
        self.tag = _tag
        if cfg.max_execution_time > 0:
            self.settings["max_execution_time"] = cfg.max_execution_time
        # An interactive query (a preview, a count, a profile) has nobody waiting for it past the
        # API's own timeout: the server is told to stop it there by itself. The engine also kills
        # it by its tag when it is interrupted, but that needs the worker alive to do it; this
        # needs nothing.
        # the server's query cache, when a question of a model asked for it (query_tag.query_cache): the
        # server must know all its settings (24.4 on) and let them be changed, and a text with `now()` is not kept
        _cache = current_query_cache()
        # the cross-engine standard is UTC instants (DuckDB fixes TimeZone='UTC'): the naive DateTime64 the
        # staging and the parquet reads give are instants in UTC, and toYear/toMonth/toDate of them must not follow
        # the server's own zone. `session_timezone` came with 23.6: an older server keeps its zone, as before
        if _server_has_setting(client, "session_timezone"):
            self.settings["session_timezone"] = "UTC"
        # On ONE thread the server's own Parquet writer puts the blocks of a result in another order: `numbers(300000)`
        # ORDER BY its number came back from 261,636 (seen on 24.8; two threads, or the Arrow writer, keep it). One
        # thread is what the first rows of a datasource in parts are read on (read_fn): with parts smaller than the
        # rows asked, a preview showed a later part's rows. See `_sent`
        self._can_pick_encoder = _server_has_setting(client, _PARQUET_ENCODER)
        self._default_threads = _default_threads(client)
        # a query with a limit is not given more threads than fit in it (threads_within)
        self.most_threads = threads_within(min((n for n in (cfg.max_memory_usage, cfg.max_memory_usage_for_user) if n > 0),
                                               default=0))
        self._can_bound_threads = _server_has_setting(client, "max_threads")
        self.own_threads()
        self._sorts_by_stream = _sorts_by_stream(client)
        # a model's question may be a long text (row rules of thousands of values): a statement past the server's 256 KiB
        # raises that limit (`_sent`), where the server knows the setting and lets this user change it
        self._can_time = _server_has_setting(client, "max_execution_time")
        self.query_size = current_query_size() if _server_has_setting(client, "max_query_size") else 0
        if _cache > 0 and _server_has_query_cache(client):
            self.settings.update({"use_query_cache": 1, "query_cache_ttl": _cache,
                                  "query_cache_nondeterministic_function_handling": "ignore",
                                  "query_cache_system_table_handling": "ignore"})
        leash = interactive_leash(_tag)
        if leash and not 0 < cfg.max_execution_time <= leash:
            self.settings["max_execution_time"] = leash

    def uid(self, prefix: str) -> str:
        self._n += 1
        return f"_{prefix}{self._n}"

    def tempfile(self) -> str:
        path = tempfile.mkstemp(suffix=".parquet", prefix="chext_")[1]
        self.tmp.append(path)
        return path

    def scan_threads(self, threads: int) -> None:
        """Asks for `threads` in the statements that follow, within the query's memory; 0 = as they are."""
        if threads:
            self.settings["max_threads"] = min(threads, self.most_threads) if self.most_threads else threads

    def own_threads(self) -> None:
        """Back to the server's own threads, within the query's memory: what is read is not in the storage."""
        self.settings.pop("max_threads", None)
        if self._can_bound_threads and 0 < self.most_threads < self._default_threads:
            self.settings["max_threads"] = self.most_threads

    # ── service queries ────────────────────────────────────────────────────
    def _sent(self, extra: dict[str, Any] | None = None, sql: str = "") -> dict[str, Any]:
        """The settings of the statement about to be sent, under an id of its own: with it the
        engine can stop this statement on the server (ClickHouseEngine.stop_statement) whatever
        the grants of its user."""
        self.statement_id = (f"{self.tag}." if self.tag else "") + uuid.uuid4().hex
        raised = {"max_query_size": self.query_size} if self.query_size > _DEFAULT_QUERY_SIZE and len(sql.encode("utf-8")) > _DEFAULT_QUERY_SIZE else {}
        sent = {**self.settings, **raised, **(extra or {}), "query_id": self.statement_id}
        threads = sent.get("max_threads") or self._default_threads
        if self._can_pick_encoder and threads == 1:
            sent[_PARQUET_ENCODER] = 0  # the rows in their order (see __init__)
        if self._sorts_by_stream and threads > 1 and "max_bytes_before_external_sort" in sent:
            sent["max_bytes_before_external_sort"] //= threads  # the threshold is each thread's there
        # work with a deadline (query_tag.query_time): this thread waits for the server's answer and cannot be interrupted
        # before it, so the server stops the query itself. The settings are part of the query cache's key: with the cache
        # on, the limit is one that does not change from a request to the next
        leash = current_query_time(whole=bool(sent.get("use_query_cache"))) if self._can_time else None
        if leash and not 0 < sent.get("max_execution_time", 0) <= leash:
            sent["max_execution_time"] = leash
        return sent

    def _rows(self, sql: str) -> list[list]:
        try:
            return [list(r) for r in self.client.query(sql, settings=self._sent(sql=sql)).result_rows]
        except EngineError:
            raise
        except Exception as e:
            raise EngineError(_clean_error(e)) from e

    def rows(self, sql: str) -> list[list]:
        """A query's rows, values typed (the driver's own types): see `ChdbContext.rows`."""
        return self._rows(sql)

    def command(self, sql: str, settings: dict[str, Any] | None = None) -> None:
        try:
            self.client.command(sql, settings=self._sent(settings, sql))
        except Exception as e:
            raise EngineError(_clean_error(e)) from e

    def parquet_safe(self, sql: str) -> str:
        """Date/DateTime → Date32/DateTime64 before any Parquet output (they come out as
        integers otherwise): see `chdb_ops.temporal_safe_sql`."""
        return temporal_safe_sql(self, sql)

    def parquet_bytes(self, sql: str) -> bytes:
        """Runs `sql` and returns the result as parquet (in RAM: for small results only,
        such as previews)."""
        try:
            safe = self.parquet_safe(sql)  # asks the columns first: the id is of the statement that follows
            return self.client.raw_query(safe, fmt="Parquet", settings=self._sent(_PARQUET_OUT, safe))
        except Exception as e:
            raise EngineError(_clean_error(e)) from e

    def parquet_to_file(self, sql: str, path: str) -> None:
        """Runs `sql` and writes the parquet to a file, STREAMING (HTTP chunked)."""
        try:
            safe = self.parquet_safe(sql)
            with self.client.raw_stream(safe, fmt="Parquet", settings=self._sent(_PARQUET_OUT, safe)) as stream, \
                    open(path, "wb") as fh:
                for chunk in stream:
                    fh.write(chunk)
        except Exception as e:
            raise EngineError(_clean_error(e)) from e

    def _describe(self, sql: str) -> list[tuple[str, str]]:
        return [(row[0], row[1]) for row in self._rows(f"DESCRIBE ({sql})")]

    def scalar(self, sql: str) -> int:
        rows = self._rows(sql)
        return int(rows[0][0]) if rows and rows[0] else 0

    def distinct_rows(self, base_sql: str, cols: list[str]) -> list[list]:
        sel = ", ".join(_qi(c) for c in cols)
        return self._rows(f"SELECT DISTINCT {sel} FROM {base_sql} ORDER BY {sel}")

    def stash(self, sql: str) -> str | None:
        """Computes `sql` once, keeps its result as a parquet object of the step cache and returns
        what reads it (to put after FROM), or None where it does not pay.

        For a step that must look at what is upstream twice (a crosstab: once to find its
        columns, once to fill them). On the s3 transport every look is a scan of the files in
        the bucket; a small aggregate kept beside them is read back in a moment. Its name is the
        fingerprint of the statement, which names immutable objects: the same question asked
        again (the count after the preview, the next Apply) finds it, and the cache's own expiry
        removes it. With `push` the data are already in a table on the server: nothing to gain."""
        if self.cfg.transport != "s3" or self.cache is None:
            return None
        import hashlib

        from app.core import release

        h = hashlib.sha256(f"stash@{release.current()}\n{sql}".encode()).hexdigest()
        kept = DataSource(bucket=self.cache.bucket, key=self.cache.object_key(h))
        if self.cache.has(h) and self.cache.blob_exists(h):
            self.cache.touch(h)
        else:
            try:
                self.command(
                    f"INSERT INTO FUNCTION {self.s3_fn(kept)} SELECT * FROM ({self.parquet_safe(sql)})",
                    settings={**_PARQUET_OUT, "s3_truncate_on_insert": 1, "s3_create_new_file_on_insert": 0},
                )
            except EngineError as e:
                if was_interrupted(e):
                    raise
                # a user that may not write to the bucket (the assistant's read-only one), or a
                # result that did not fit: the step goes its ordinary way and says what is wrong
                logger.info("stash: not kept (%s)", str(e)[:200])
                return None
            self.cache.mark(h)
        return f"(SELECT * FROM {self.s3_fn(kept)})"

    @property
    def can_loop(self) -> bool:
        """A loop keeps each iteration's result as an object the server writes and reads: the s3
        transport, with a storage to remove them from afterwards."""
        return self.cfg.transport == "s3" and self.cache is not None and self.storage is not None

    def save_memory(self) -> None:
        """The run saves memory (docs/specs/save-memory.md): one heavy step at a time, spilling even where the server's
        administrator set no limit to a query."""
        self.saves_memory = self.spills_distinct = True
        if self.cfg.max_memory_usage <= 0:
            guard = memory_guard(min(self.cfg.max_memory_usage_for_user or _ASSUMED_LIMIT, _ASSUMED_LIMIT))
            # a cap to DISTINCT is an error past it, and not a threshold to spill at
            self.settings.update({k: v for k, v in guard.items() if k != "max_memory_usage" and "distinct" not in k})

    def keep(self, sql: str) -> str:
        """Computes `sql` now, in a query of its own, and returns the statement that reads its result. `sql` itself when
        it was computed already, or has a column no file can hold."""
        return sql if sql in self._kept or _in_no_file(self.schema_of(sql)) else self._kept_in([sql])

    def _kept_in(self, parts: list[str], what: str = "") -> str:
        """`parts`, which have the same columns, computed one after the other; the statement that reads them together
        with the types they had: a file has no 128-bit integer, no address, no zone but UTC."""
        schema = self.schema_of(parts[0])
        texts = [name for name, typ in schema if _bare_type(typ).startswith(_NOT_IN_A_FILE)]
        if texts:
            as_text = ", ".join(f"toString({_qi(c)}) AS {_qi(c)}" for c in texts)
            parts = [f"SELECT * REPLACE ({as_text}) FROM ({part})" for part in parts]
        read = self.loop_parts(parts, what)
        # the whole type: what is missing from a column that takes no NULL is 0, and the server reads a file's columns
        # as ones that do (lagInFrame, sumIf, the max of no rows)
        now = dict(self.schema_of(read))
        back = [f"CAST({_qi(name)} AS {typ}) AS {_qi(name)}" for name, typ in schema if now[name] != typ]
        if back:
            read = f"SELECT * REPLACE ({', '.join(back)}) FROM ({read})"
        self._kept.add(read)
        return read

    def grouped_rows(self, sql: str) -> str | None:
        """The rows of `sql` without repeats, by a group by: DISTINCT keeps every row it has seen in memory and stops at
        its cap (memory_guard), the groups go to the disk past their threshold. None where DISTINCT is to stay: it
        hands the rows on in their order, and as it finds them to a step that wants only the first."""
        if not self.spills_distinct:
            return None
        rows, by, _ = self._sorted if self._sorted and self._sorted[2] == sql else (sql, None, sql)
        if by is None and (self._in_order or self._stops_early and not self.saves_memory):
            return None
        schema = self.schema_of(rows)
        if _in_no_file(schema):  # nor in the key of a group
            return None
        cols = ", ".join(_qi(c) for c, _ in schema)
        grouped = f"SELECT {cols} FROM ({_zero_signless(rows, None, self)}) GROUP BY {cols}"
        return op_sort(grouped, by, self) if by else grouped

    def divide(self, sides: list[tuple[str, list[str]]], weighed: str, work, row_bytes: int = 0) -> str | None:
        """`work` on each piece of `sides` (statements with their keys, in the same order), divided by the hash of the
        keys and computed one after the other; the statement that reads them together. None when the step is to be
        computed whole: it fits, or the keys of the two sides are of different types, whose hashes differ. `weighed`:
        what the step holds in memory, `row_bytes` a row of it (0 = as large as it is)."""
        if not self.saves_memory:
            return None
        by = None
        if self._in_order:
            # the pieces are read back in no order: a step right after a sort sorts each of its pieces, and the rows
            # left again; anywhere else after one, it is computed whole
            if not self._sorted or [s for s, _ in sides] != [self._sorted[2]]:
                return None
            rows, by, _ = self._sorted
            sides, weighed = [(rows, sides[0][1])], rows
        if any(_in_no_file(self.schema_of(sql)) for sql, _ in sides):
            return None
        kinds = []
        for sql, keys in sides:
            # a zone is how a moment is shown: the moments and their hashes are the same
            types = {name: re.sub(r"^(DateTime(?:64)?)\((\d*)(?:, )?'.*'\)$", r"\1(\2)", _bare_type(typ)).replace("()", "")
                     for name, typ in self.schema_of(sql)}
            kinds.append([types.get(k) for k in keys])
        if not kinds[0] or None in kinds[0] or any(k != kinds[0] for k in kinds):
            return None
        rows = self.scalar(f"SELECT count() FROM ({weighed})")
        if rows and not row_bytes:
            row_bytes = self.scalar(f"SELECT toUInt64(ceil(avg(byteSize(*)))) FROM (SELECT * FROM ({weighed}) LIMIT 65536)")
        limits = [n for n in (self.cfg.max_memory_usage, self.cfg.max_memory_usage_for_user) if n > 0]
        n = pieces_for(rows * row_bytes, min(limits, default=_ASSUMED_LIMIT), _PIECE_SHARE)
        if n == 1:
            return None

        # what is upstream is computed once: every piece reads all of it, and the first rows of something that has no
        # order are other rows at every reading
        inputs = [(_zero_signless(sql if sql in self._scans else self.keep(sql), keys, self), keys) for sql, keys in sides]

        def piece(sql: str, keys: list[str], i: int) -> str:
            # the hash of a NULL is NULL, which is in no piece: those rows are in the first
            key = ", ".join(_qi(k) for k in keys)
            rows = f"SELECT * FROM ({sql}) WHERE ifNull(cityHash64({key}), 0) % {n} = {i}"
            return op_sort(rows, by, self) if by else rows

        out = self._kept_in([work(*(piece(sql, keys, i) for sql, keys in inputs)) for i in range(n)], what="piece")
        return op_sort(out, by, self) if by else out

    def loop_parts(self, parts: list[str], what: str = "iteration") -> str:
        """Runs each of `parts` as a statement of its own, into one parquet each under a prefix of
        this chain's, and returns the statement that reads them all together.

        They are read with a glob and `schema_inference_mode = 'union'`: the columns of every
        part by name, NULL where a part lacks one, the wider type where two differ (checked on
        25.3: an Int32 and a Float64 read as Float64). Without that setting the server takes
        the first file's columns for all of them: a column only later parts have is dropped
        and a 0.5 is read as 0, without a word. The parts are removed when the chain is done
        (cleanup); what a worker that died left behind is swept by age (sweep_loop_parts)."""
        prefix = f"{LOOP_PREFIX}/{uuid.uuid4().hex}"
        bucket = self.cache.bucket
        self.loops.append((bucket, prefix, len(parts)))
        for i, part in enumerate(parts):
            dest = DataSource(bucket=bucket, key=f"{prefix}/{i:06d}.parquet")
            try:
                self.command(
                    f"INSERT INTO FUNCTION {self.s3_fn(dest)} SELECT * FROM ({self.parquet_safe(part)})",
                    settings={**_PARQUET_OUT, "s3_truncate_on_insert": 1, "s3_create_new_file_on_insert": 0},
                )
            except EngineError as e:
                raise EngineError(f"{what} {i + 1}/{len(parts)}: {e}" if what else str(e)) from e
        self.settings["schema_inference_mode"] = "union"
        read = f"SELECT * FROM {self.s3_fn(DataSource(bucket=bucket, key=f'{prefix}/*.parquet'))}"
        self._kept.add(read)
        return read

    # ── transport s3: table function on the storage ──────────────────────
    def s3_fn(self, source: DataSource) -> str:
        """`s3(...)` pointing at the object `source` (read AND write)."""
        return s3_table_function(self.cfg, source)

    def read_fn(self, source: DataSource) -> str:
        """`s3(...)` to READ `source`: the object, or the parts of a datasource kept in parts.

        The server reads a list in braces as a pattern: a file of the list that is not there
        is not an error for it, the table simply has fewer rows (seen on 24.8: three parts
        listed, one deleted, the count of two). So every part is asked for here first, and a
        missing one is the broken datasource it is. The answers are remembered as a source's
        own (`_source_exists`): parts never change."""
        keys = parts.keys_of(self.storage, source)
        if parts.is_manifest(source.key):
            for key in keys:
                if not _source_exists(self.storage, DataSource(bucket=source.bucket, key=key)):
                    raise parts.PartMissingError(source.key, key)
            if len(keys) > 1 and getattr(self, "first_rows_in_order", False):
                # the server reads the files of a list on parallel streams: the first rows
                # were whichever part answered first, other rows at every request (seen on
                # 24.8: four parts, the first fifty rows from the fourth). On one stream the
                # files are read one after the other, in the order of the list
                self.settings["max_threads"] = 1
        structure = None
        if len(keys) == 1:
            from app.engine.clickhouse_structure import structure_of_object

            structure = structure_of_object(self.storage, source.bucket, keys[0])
            # it lists every column of the file, read or not, at every reference: a very wide file is left to the server's
            # inference rather than growing the text towards max_query_size
            if structure is not None and len(structure) > _MAX_STRUCTURE_TEXT:
                structure = None
        return s3_table_function(self.cfg, source, keys, structure)

    # ── transport push: staging table ──────────────────────────────────────
    def _push(self, source: DataSource) -> str:
        # one file, or the parts of a datasource kept in parts: all into the one staging table,
        # in the order they were added (they have the same columns by rule)
        keys = parts.keys_of(self.storage, source)
        files = []
        for key in keys:
            path = self.tempfile()
            try:
                self.storage.download_file(source.bucket, key, path)
            except ClientError as e:
                code = str(e.response.get("Error", {}).get("Code", ""))
                if code in _NOT_FOUND_CODES:
                    raise parts.missing(source, keys, part=key) from e
                raise
            except FileNotFoundError as e:
                raise parts.missing(source, keys, part=key) from e
            files.append(pq.ParquetFile(path))
        if getattr(self, "first_rows_in_order", False):
            # the table's pieces are read on parallel streams too (see read_fn): the first rows of five million
            # were the ones from 2,002,944 on
            self.settings["max_threads"] = 1
        table = f"_tabularia_{uuid.uuid4().hex[:16]}"
        qualified = f"{_qi(self.cfg.database)}.{_qi(table)}"
        self.command(
            f"CREATE TABLE {qualified} ({_staging_ddl(files[0].schema_arrow)}) ENGINE = MergeTree ORDER BY tuple()"
        )
        self.staging.append(qualified)
        try:
            for pf in files:
                for i in range(pf.num_row_groups):
                    self.client.insert_arrow(table, pf.read_row_group(i), database=self.cfg.database)
        except Exception as e:
            raise EngineError(
                "Loading the source onto the server failed. "
                + _clean_error(e, self.cfg.host, self.cfg.port)
            ) from e
        return f"SELECT * FROM {qualified}"

    # ── sources and chain ────────────────────────────────────────────────
    def scan(self, source: DataSource, root: bool = False) -> str:
        if self.cfg.transport == "push":
            return self._push(source)
        # a model's table with a copy: the storage is not even asked whether the file is there
        if self.allow_matview and self._root_table and source == self._root:
            return f"SELECT * FROM {self._root_table}"
        copied = root and self.allow_matview and self.matviews is not None
        if copied and self.indexes is not None:
            table = self.matviews.resolve(self, source, self.sort_keys, self.indexes)
            if table:
                self.root_source = "matview"
                self._root, self._root_table = source, table
                return f"SELECT * FROM {table}"
        if not _source_exists(self.storage, source):
            raise SourceNotFoundError(source.bucket, source.key)
        # only the viewer's root SOURCE (not the cache blobs, not the join sides):
        # when it is large, it is read from the MergeTree copy instead of s3()
        if copied and self.indexes is None:
            table = self.matviews.resolve(self, source, self.sort_keys, self.indexes)
            if table:
                self.root_source = "matview"
                return f"SELECT * FROM {table}"
        if root:
            self.root_source = "s3" if self.cfg.transport != "push" else "push"
        sql = f"SELECT * FROM {self.read_fn(source)}"
        self._scans.add(sql)
        return sql

    def apply(self, sql: str, ops, index_offset: int = 0, top: bool = False, in_order: bool = False) -> str:
        """`top`: the run's own chain, whose last step is written to its destination and not kept apart. `in_order`:
        the rows of `sql` have an order already."""
        steps = [(op.type, op.params) if isinstance(op, Operation) else (op["type"], op.get("params") or {}) for op in ops]
        outer = self._in_order, self._sorted, self._stops_early
        self._in_order, self._sorted = in_order, None
        try:
            for i, (op_type, params) in enumerate(steps):
                fn = get_chdb_operation(op_type)
                heavy = self.saves_memory and op_type in HEAVY
                self._stops_early = stops_early(steps[i + 1:])
                try:
                    if heavy and self._in_order and forgets_order(op_type, params):
                        sql, self._in_order, self._sorted = self.keep(sql), False, None
                    before, sql = sql, fn(sql, params, self)
                    if sql == before:
                        continue
                    self._sorted = (before, params, sql) if op_type == "sort" else None
                    # a file is read back on several threads, in no order: rows in order are computed with what follows
                    ordered = self._body_in_order if op_type == "foreach" else order_after(op_type, params, self._in_order)
                    self._in_order = ordered and sql not in self._kept
                    if heavy and not self._in_order and not (top and i == len(steps) - 1):
                        sql = self.keep(sql)
                except EngineError:
                    raise
                except Exception as e:
                    raise OperationError(op_type, i + index_offset, str(e)) from e
        finally:
            self._ended_in_order = self._in_order
            self._in_order, self._sorted, self._stops_early = outer
        return sql

    def apply_body(self, sql: str, ops) -> str:
        """An iteration of a loop: it goes on from the rows the loop is given, in the order they have."""
        out = self.apply(sql, ops, in_order=self._in_order)
        self._body_in_order = self._ended_in_order  # a loop of one iteration is that iteration
        return out

    def build_right(self, ref: dict) -> str:
        if "source" in ref:
            sql = self.scan(DataSource(**ref["source"]))
            return self.apply(sql, ref.get("operations") or [])
        return self.scan(DataSource(**ref))

    # ── operations of the materialization (the policy is in matview.py) ───────
    def matview_count(self, source: DataSource) -> int:
        """The source's rows without reading its data: ClickHouse counts from the parquet's
        metadata (footer), it does not scan."""
        if parts.is_manifest(source.key):  # the manifest holds it: no part is opened
            return parts.load(self.storage, source.bucket, source.key).rows
        return self.scalar(f"SELECT count() FROM {self.s3_fn(source)}")

    def matview_exists(self, db: str, table: str) -> bool:
        return self.scalar(
            f"SELECT count() FROM system.tables WHERE database = {_lit(db)} AND name = {_lit(table)}"
        ) > 0

    def matview_build(self, db: str, table: str, source: DataSource, sort_keys=None, indexes=None) -> None:
        """CREATE + INSERT + RENAME. Scaleway's managed database is `Replicated` and refuses
        `CREATE AS SELECT`, hence explicit DDL (from DESCRIBE) and a separate INSERT. The
        RENAME makes the table visible only once the INSERT is COMPLETE: whoever looks at
        `matview_exists` never sees a copy half made. If another worker made it
        meanwhile, theirs is as good as this one."""
        s3 = self.read_fn(source)
        cols = self.schema_of(f"SELECT * FROM {s3}")
        if not cols:
            raise EngineError("materialization: the source schema is empty")
        ddl = ", ".join(f"{_qi(name)} {typ}" for name, typ in cols)
        # ORDER BY only on the keys that really exist in the schema (a wrong key must
        # not fail the copy); none → tuple() as before
        present = {name for name, _ in cols}
        keys = [k for k in clean_keys(sort_keys) if k in present]
        order = f"({', '.join(_qi(k) for k in keys)})" if keys else "tuple()"
        # the parquet's columns are Nullable: a nullable sorting key is refused
        # (code 44) without this setting → without it the ORDER BY would NEVER work.
        # Irrelevant with tuple().
        opts = " SETTINGS allow_nullable_key = 1" if keys else ""
        # data skipping indexes, over the columns the schema has (a wrong name must not fail the copy). The
        # names are made here, never from a column's text; a column is quoted as everywhere
        # (is it a text index, its definition): the text ones are the first to go when the server refuses the indexes
        skips: list[tuple[bool, str]] = []
        types = dict(cols)
        for col in (indexes or {}).get("minmax") or []:
            if col in present:
                skips.append((False, f"{_qi(col)} TYPE minmax GRANULARITY 4"))
        # A bloom filter refuses most types (a Date32, seen on 24.8): only text gets one. And a text column with
        # few distinct values is better served by a `set`: exact, and a bloom filter would answer «maybe» to a few
        # percent of the granules for nothing. The kind is chosen by measuring the cardinality of those columns
        texts = [c for c in (indexes or {}).get("bloom") or [] if c in present and _is_text_type(types[c])]
        distinct = self._distinct_counts(s3, texts)
        for col in texts:
            kind = f"set({_SET_MAX})" if distinct.get(col, _SET_MAX + 1) <= _SET_MAX else "bloom_filter(0.01)"
            skips.append((True, f"{_qi(col)} TYPE {kind} GRANULARITY 4"))
        final = f"{_qi(db)}.{_qi(table)}"
        cap = {"max_execution_time": _MATERIALIZE_MAX_SECONDS}

        # The copy is made with the indexes; when the server refuses them, without the text ones, then without any. Each
        # try has a table name of its own: on a replicated server a CREATE that went through but timed out for us would
        # fail the next with «already exists»
        tries = [skips, [x for x in skips if not x[0]], []]
        tries = [t for n, t in enumerate(tries) if n == 0 or t != tries[n - 1]]
        tmp = ""
        for n, chosen in enumerate(tries):
            tmp = f"{_qi(db)}.{_qi(table + '_tmp_' + uuid.uuid4().hex[:8])}"
            extra = "".join(f", INDEX ix_{k} {d}" for k, (_, d) in enumerate(chosen))
            try:
                self.command(f"CREATE TABLE {tmp} ({ddl}{extra}) ENGINE = MergeTree ORDER BY {order}{opts}", settings=cap)
                break
            except Exception as e:
                if was_interrupted(e):
                    raise
                try:
                    self.command(f"DROP TABLE IF EXISTS {tmp} SYNC")
                except Exception:  # noqa: BLE001 - it may not exist: nothing to clean
                    pass
                if n == len(tries) - 1:
                    raise
                logger.warning("materialization: the server refused the indexes (%s), making the copy with fewer", e)
        try:
            self.command(f"INSERT INTO {tmp} SELECT * FROM {s3}", settings=cap)
            try:
                self.command(f"RENAME TABLE {tmp} TO {final}")
            except Exception:
                if self.matview_exists(db, table):
                    self.command(f"DROP TABLE IF EXISTS {tmp} SYNC")
                else:
                    raise
        except Exception:
            self.command(f"DROP TABLE IF EXISTS {tmp} SYNC")
            raise

    def _distinct_counts(self, s3: str, columns: list[str]) -> dict[str, int]:
        """The approximate number of distinct values of each column over the first rows of the source, in ONE pass
        reading only those columns, with a short time limit. Empty when it cannot be measured (an error, the time
        limit): the caller then chooses as for a column of many values, and the copy is made all the same. A column
        that has few values in the sample and more beyond only makes its `set` index useless where it overflows."""
        if not columns:
            return {}
        try:
            picked = ", ".join(_qi(c) for c in columns)
            sql = (f"SELECT {', '.join(f'uniqCombined({_qi(c)})' for c in columns)} "
                   f"FROM (SELECT {picked} FROM {s3} LIMIT {_DISTINCT_SAMPLE_ROWS})")
            row = self.client.query(sql, settings=self._sent({"max_execution_time": _DISTINCT_MAX_SECONDS}, sql)).result_rows[0]
            return {c: int(n) for c, n in zip(columns, row)}
        except Exception as e:  # noqa: BLE001 - only a choice between two kinds of index
            logger.warning("materialization: the distinct values could not be counted (%s), using bloom filters", e)
            return {}

    def matview_drop(self, db: str, table: str) -> None:
        self.command(f"DROP TABLE IF EXISTS {_qi(db)}.{_qi(table)} SYNC")

    def matview_list(self, db: str, prefix: str) -> list[tuple[str, float]]:
        rows = self._rows(
            "SELECT name, toUnixTimestamp(metadata_modification_time) FROM system.tables "
            f"WHERE database = {_lit(db)} AND startsWith(name, {_lit(prefix)})"
        )
        return [(r[0], float(r[1])) for r in rows]

    def cleanup(self) -> None:
        for bucket, prefix, n in self.loops:
            try:
                self.storage.delete_objects(bucket, [f"{prefix}/{i:06d}.parquet" for i in range(n)])
            except Exception:  # best effort: the sweep by age removes what is left
                logger.warning("cannot remove the loop's parts under %s", prefix)
        self.loops.clear()
        for table in self.staging:
            try:
                self.client.command(f"DROP TABLE IF EXISTS {table}")
            except Exception:  # best effort: the server may be unreachable already
                logger.warning("cannot drop the staging table %s", table)
        self.staging.clear()
        for p in self.tmp:
            try:
                os.remove(p)
            except OSError:
                pass
        self.tmp.clear()


_was_interrupted = was_interrupted  # defined in query_tag: the task uses it too


_ESTIMATE_MAX_SECONDS = 1  # a choice between two tables is not worth more


def _copy_layout(copy: dict | None) -> tuple[list[str] | None, dict | None]:
    """The sort order and the indexes of a model's copy, from the run's `copy` argument."""
    if copy is None:
        return None, None
    return copy.get("order_by"), {"minmax": copy.get("minmax"), "bloom": copy.get("bloom")}


from contextlib import contextmanager

from app.engine.stepcache_defer import DeferredStepCache


class ClickHouseEngine(DeferredStepCache, Engine):
    engine_name = "clickhouse"  # an additional server's is «clickhouse:<name>», see __init__
    server: str | None = None  # an additional server's name

    @property
    def saves_memory(self) -> bool:
        return self.cfg.transport == "s3"  # the pieces are files of the storage

    def __init__(self, storage=None, cache=None, cfg: ClickHouseExternalSettings | None = None,
                 server: str | None = None):
        """`server`: the name of an additional server (core/clickhouse_servers.py); None = the default one."""
        if storage is None:
            from app.utils import get_storage_service

            storage = get_storage_service()
        self.storage = storage
        self.cache = cache or StepCache(storage)
        self.server = server
        if server:
            self.engine_name = clickhouse_servers.engine_id(server)
        self.cfg = cfg or (clickhouse_servers.config(server) if server else get_settings().clickhouse_external)
        if self._cfg is None:
            raise EngineError(f"the ClickHouse server «{server}» is not one this process knows.")
        if not self.cfg.enabled:
            raise EngineError(
                "external ClickHouse engine not configured: set CLICKHOUSE_EXTERNAL__HOST (and the credentials)."
            )
        self.matviews = MatViewStore(self.cache.redis, self._cfg, server)
        self._server_threads: int | None = None  # the server's cores (read once)

    # the engine lives as long as the process: its section of the settings is read at
    # every use with the panel's values (scan threads, execution cap,
    # materialization), which so apply without making it again
    @property
    def cfg(self) -> ClickHouseExternalSettings:
        if self.server:
            return clickhouse_servers.config(self.server) or self._cfg
        return panel_settings.overlapping(self._cfg, "clickhouse_external")

    @cfg.setter
    def cfg(self, value: ClickHouseExternalSettings) -> None:
        self._cfg = value

    def _credentials(self) -> tuple[str, str]:
        """The AI assistant's queries run with the dedicated user, when there is one (see
        engine/principal.py). The client is cached PER USER (the key holds it): the two
        identities never swap connections."""
        if self._as_ai():
            return self.cfg.ai_username, self.cfg.ai_password.get_secret_value()
        return self.cfg.username or "default", self.cfg.password.get_secret_value()

    def _as_ai(self) -> bool:
        """True when THIS query runs with the assistant's user. With the `s3` transport only:
        with `push` the preview creates staging tables on the server, which a read-only
        user cannot — there the main user stays."""
        return bool(
            current_principal() == AI
            and self.cfg.transport == "s3"
            and self.cfg.ai_username
            and self.cfg.ai_password.get_secret_value()
        )

    def _client(self):
        """A client REUSED per thread. Making one costs three round trips (version and
        time zone, the whole system.settings ~424 KiB, a ping): in the logs 113-130 ms,
        MORE than the query itself. On a remote network it is a preview's largest fixed
        cost, paid at every request.

        Per thread and not global: the Celery workers are separate processes (nothing
        shared), but the FastAPI API is multi-threaded, and two threads on one client
        would trip over each other.

        Before being reused it is validated with a `SELECT 1` (~10 ms): without it, a
        dead connection — server restarted, network down, idle closed by the load
        balancer — would stay cached and fail EVERY following preview. Ten
        milliseconds so as not to trade speed for fragility.
        """
        import clickhouse_connect

        user, password = self._credentials()
        # the connect timeout too: it changes from the panel, and a client keeps the one it
        # was made with
        # and the server: two of them may be one address and one user, with two passwords, one of them wrong
        key = (self.server, self.cfg.host, self.cfg.port, self.cfg.database or "default",
                  user, bool(self.cfg.secure), self.cfg.connect_timeout)
        cache = getattr(_CLIENTS_PER_THREAD, "by_key", None)
        if cache is None:
            cache = _CLIENTS_PER_THREAD.by_key = {}

        existing, last_use = cache.get(key, (None, 0.0))
        if existing is not None:
            # Validating costs a round trip (~11 ms): on consecutive previews it would
            # be the largest item after the query, spent asking "are you alive?" of a
            # connection used two seconds ago. It is validated only after a pause,
            # when a load balancer or the server may really have closed it underneath.
            if time.monotonic() - last_use < _VALIDATE_CLIENT_AFTER:
                cache[key] = (existing, time.monotonic())
                return existing
            try:
                existing.command("SELECT 1")
                cache[key] = (existing, time.monotonic())
                return existing
            except Exception as e:
                cache.pop(key, None)
                if was_interrupted(e):  # preview superseded during the validation
                    try:
                        existing.close()
                    except Exception:
                        pass
                    raise
                try:
                    existing.close()
                except Exception:
                    pass  # dead already: just drop it

        try:
            c = clickhouse_connect.get_client(
                host=self.cfg.host,
                port=self.cfg.port,
                username=user,
                password=password,
                database=self.cfg.database or "default",
                secure=self.cfg.secure,
                connect_timeout=self.cfg.connect_timeout,
                # NO session: the engine uses neither temporary tables nor SET, and a
                # session is a lock — while an interrupted query still runs on the
                # server, every other query of the same client fails with "Session …
                # is locked by a concurrent client". With the client reused per
                # thread, a cancelled preview poisoned the process.
                autogenerate_session_id=False,
            )
        except Exception as e:
            raise EngineError(_clean_error(e, self.cfg.host, self.cfg.port)) from e
        cache[key] = (c, time.monotonic())
        return c

    def _forget_client(self) -> None:
        """Drops this thread's cached client. After an interruption half way through an
        answer the connection is in an unknown state: better to pay a handshake than
        serve the next preview with a socket half read."""
        cache = getattr(_CLIENTS_PER_THREAD, "by_key", None) or {}
        for key, (c, _) in list(cache.items()):
            cache.pop(key, None)
            try:
                c.close()
            except Exception:
                pass

    def kill_tagged(self, tag: str) -> None:
        """Kills the queries with this label on the server. Best effort, with a NEW client
        (the interrupted work's one is not reliable). ASYNC: the end is not awaited, it
        is enough that the server stops working on them."""
        if not is_safe_tag(tag):
            return
        try:
            import clickhouse_connect  # a local import, as in _client(): an optional dependency

            c = clickhouse_connect.get_client(
                host=self.cfg.host, port=self.cfg.port, username=self.cfg.username or "default",
                password=self.cfg.password.get_secret_value(), database=self.cfg.database or "default",
                secure=self.cfg.secure, connect_timeout=self.cfg.connect_timeout,
                autogenerate_session_id=False,
            )
            try:
                # the label is the start of the query id of each of the job's statements: `.` closes it, and the
                # label has none (is_safe_tag), so «tab-prev:a» never catches «tab-prev:ab»
                c.command(f"KILL QUERY WHERE startsWith(query_id, '{tag}.') ASYNC")
            finally:
                c.close()
        except Exception as e:  # must never fail whoever is cleaning up
            logger.warning("KILL QUERY for %s failed: %s", tag, _clean_error(e))

    def _step_cache(self):
        """The step cache a chain may keep its own intermediate results in (ClickHouseContext.stash),
        or None for an engine built without one."""
        return getattr(self, "cache", None)

    def stop_statement(self, statement_id: str | None) -> None:
        """Stops one statement of ours on the server, with no grant at all: a statement sent under
        the same id with `replace_running_query` takes the place of the running one, which ends as
        cancelled at once. `KILL QUERY` (kill_tagged) needs SELECT on system.processes, which a
        managed service does not give by default: there a superseded preview went on to its end
        on the server, a minute and more of a billion-row scan with nobody waiting. Best effort,
        with a new client, as kill_tagged."""
        if not statement_id or not re.fullmatch(r"(?:[A-Za-z0-9:_-]{1,96}\.)?[0-9a-f]{32}", statement_id):
            return
        try:
            import clickhouse_connect  # a local import, as in _client(): an optional dependency

            c = clickhouse_connect.get_client(
                host=self.cfg.host, port=self.cfg.port, username=self.cfg.username or "default",
                password=self.cfg.password.get_secret_value(), database=self.cfg.database or "default",
                secure=self.cfg.secure, connect_timeout=self.cfg.connect_timeout,
                autogenerate_session_id=False,
            )
            try:
                c.command("SELECT 1", settings={"query_id": statement_id, "replace_running_query": 1})
            finally:
                c.close()
        except Exception as e:  # must never fail whoever is cleaning up
            logger.warning("stopping statement %s failed: %s", statement_id, _clean_error(e))

    def _source_id(self, source: DataSource) -> str:
        return source_fingerprint(self.engine_name, source.bucket, source.key)

    def _scan_max_threads(self, ctx) -> int:
        """max_threads to impose on a scan, or 0 to leave it alone. Reads the server's cores
        once per process; on an error it gives up."""
        # with transport s3 only: with push the server does not touch the object
        # storage, there is no network latency to hide, and oversubscribing hurts
        if self.cfg.transport != "s3" or self.cfg.parquet_scan_max_threads <= 0:
            return 0
        # not the question below when the client says it: the question carries the context's own settings, and with a
        # limit of memory it would be answered with OUR threads, remembered as the server's for the process's life
        if self._server_threads is None:
            self._server_threads = getattr(ctx, "_default_threads", 0) or None
        if self._server_threads is None:
            try:
                # the value may be "8" or "auto(8)": int() alone would fail, voiding
                # the «do not lower a large server» guard
                raw = str(ctx._rows("SELECT value FROM system.settings WHERE name = 'max_threads'")[0][0])
                digits = re.search(r"\d+", raw)
                self._server_threads = int(digits.group()) if digits else 0
            except Exception as e:
                if was_interrupted(e):  # not the server: the superseded preview
                    raise
                self._server_threads = 0
        return _effective_scan_threads(self.cfg.parquet_scan_max_threads, self._server_threads)

    # ── Incremental cache (chDB's mirror) ────────────────────────────────
    def _sql_from_cache(self, ctx, source, operations, hashes, record=False, use_cache=True) -> str:
        start = self.cache.nearest(hashes) if use_cache else 0
        if record and operations and use_cache:
            (self.cache.record_hit if start > 0 else self.cache.record_miss)()
        if start == 0:
            sql = ctx.scan(source, root=True)
        else:
            self.cache.touch(hashes[start - 1])
            cached = DataSource(bucket=self.cache.bucket, key=self.cache.object_key(hashes[start - 1]))
            sql = ctx.scan(cached)
            logger.info("cache hit: starting again from step %d/%d", start, len(operations))
        in_order = False
        for op in operations[:start]:
            in_order = order_after(op.type, op.params, in_order)
        return ctx.apply(sql, operations[start:], index_offset=start, top=True, in_order=in_order)

    def _materialize(self, ctx, source, operations) -> None:
        if not operations:
            return
        hashes = plan_hashes(self._source_id(source), [op.model_dump() for op in operations])
        final = hashes[-1]
        if self.cache.has(final):
            return
        sql = self._sql_from_cache(ctx, source, operations, hashes)
        dest = DataSource(bucket=self.cache.bucket, key=self.cache.object_key(final))
        cap = max_step_rows()
        if ctx.cfg.transport == "s3" and cap > 0:
            # ONE execution of the chain: written up to one row past the cap, and counted from
            # what was written (the parquet's footer, no scan). Counting first and writing after
            # ran the chain twice: after an aggregation over a billion rows, two more scans in
            # the background for every node looked at. A step over the cap costs the write of
            # a file that is then removed, once: it is remembered as too large.
            self._write(ctx, f"SELECT * FROM ({sql}) LIMIT {cap + 1}", dest)
            if ctx.matview_count(dest) > cap:
                try:
                    self.storage.delete_object(dest.bucket, dest.key)
                except Exception:  # noqa: BLE001 — the copy is unindexed either way: nothing reads it
                    logger.warning("step %s: the oversized copy could not be removed", final[:12])
                self.cache.mark_skipped(final)
                logger.info("step %s: over %d rows, not cached (computed again from the source)", final[:12], cap)
                return
        else:
            if self._too_big(ctx, sql, final):
                return
            self._write(ctx, sql, dest)
        self.cache.mark(final)
        logger.info("materialized step %d in cache", len(operations))

    @contextmanager
    def _materialize_session(self, source: DataSource):
        client = self._client()
        ctx = ClickHouseContext(client, self.storage, self.cfg, [], cache=self._step_cache())
        ctx.scan_threads(self._scan_max_threads(ctx))
        try:
            yield ctx
        finally:
            ctx.cleanup()

    def _bounded_rows(self, ctx, sql: str, n: int) -> int:
        return ctx.scalar(f"SELECT count() FROM (SELECT 1 FROM ({sql}) LIMIT {n + 1})")

    # ── writing the results ──────────────────────────────────────────────
    def _write(self, ctx: ClickHouseContext, sql: str, dest: DataSource) -> str | None:
        """Materializes `sql` into the object `dest`. With s3 the server writes it (returns
        None); with push it is downloaded to a local file, uploaded, and its path returned."""
        if ctx.cfg.transport == "s3":
            ctx.command(
                f"INSERT INTO FUNCTION {ctx.s3_fn(dest)} SELECT * FROM ({ctx.parquet_safe(sql)})",
                settings={**_PARQUET_OUT, "s3_truncate_on_insert": 1, "s3_create_new_file_on_insert": 0},
            )
            return None
        path = ctx.tempfile()
        ctx.parquet_to_file(f"SELECT * FROM ({sql})", path)
        # the cross-engine standard: NAIVE datetimes (UTC instants). With s3 the server
        # writes the file (timestamps with the UTC zone): every engine's readers
        # normalize them at the scan (see app.engine.temporal).
        rewrite_parquet_naive_utc(path)
        self.storage.upload_file(path, dest.bucket, dest.key)
        return path

    def _copy(self, ctx: ClickHouseContext, src: DataSource, dest: DataSource) -> None:
        """A copy of the parquet just written, instead of running the chain again (s3 only). The storage
        makes it, byte by byte, within a bucket; where it cannot (another bucket, a storage without
        CopyObject, credentials of ours that may not), the ClickHouse server reads it and writes it again,
        with the credentials it has."""
        copy = getattr(self.storage, "copy_object", None) if src.bucket == dest.bucket else None
        if copy is not None:
            try:
                copy(src.bucket, src.key, dest.key)
                return
            except Exception as e:  # noqa: BLE001 — the server's way is always there
                if _was_interrupted(e):
                    raise
                logger.info("the storage did not copy %s, the server does (%s)", src.key, str(e)[:200])
        ctx.command(
            f"INSERT INTO FUNCTION {ctx.s3_fn(dest)} SELECT * FROM {ctx.s3_fn(src)}",
            settings={**_PARQUET_OUT, "s3_truncate_on_insert": 1, "s3_create_new_file_on_insert": 0},
        )

    def _describe_object(self, ctx: ClickHouseContext, obj: DataSource, local_path: str | None) -> tuple[int, list]:
        """(rows, columns) of a written parquet: from the local file when there is one, otherwise from the
        footer of the object, and from the server where the footer cannot be read here. The server took whole
        row groups, one a thread, to answer the `LIMIT 1` its schema was read from: on a wide table, as long
        as the run itself."""
        if local_path is not None:
            lf = pl.scan_parquet(local_path)
            n = lf.select(pl.len()).collect(engine="streaming").item()
            return int(n), _columns_of(lf.collect_schema())
        from app.engine.rowcount import parquet_metadata

        meta = parquet_metadata(self.storage, obj.bucket, obj.key)
        if meta is not None:
            try:
                return int(meta.num_rows), _columns_of(pl.from_arrow(meta.schema.to_arrow_schema().empty_table()).schema)
            except Exception as e:  # noqa: BLE001 — a type only the server's own answer can say
                if _was_interrupted(e):
                    raise
                logger.info("the columns of %s are asked to the server (%s)", obj.key, str(e)[:200])
        fn = ctx.s3_fn(obj)
        n = ctx.scalar(f"SELECT count() FROM {fn}")
        df = pl.read_parquet(io.BytesIO(ctx.parquet_bytes(f"SELECT * FROM {fn} LIMIT 1")))
        return n, _columns_of(df.schema)

    # ── Preview ───────────────────────────────────────────────────────────
    def _remember_total(self, source: DataSource, ops: list[Operation], total: int) -> None:
        """Keeps the chain's row count where a count request looks first (rowcount.known, read by
        POST /tasks/count before any worker is asked): exact, so it answers whatever cap is asked."""
        from app.engine import rowcount

        key = rowcount.count_key(self.engine_name, source.bucket, source.key, [op.model_dump() for op in ops])
        rowcount.remember(key, total, False, total)

    def preview(
        self,
        source: DataSource,
        operations: list[Operation] | list[dict[str, Any]],
        limit: int = 100,
        use_cache: bool = True,
        sort_keys: list[str] | None = None,
        frame: bool = False,
        indexes: dict[str, list[str]] | None = None,
    ) -> PreviewResult:
        # A stopwatch by PHASE: when a preview "takes too long" one needs to know WHICH
        # part, not the total. The phases are disjoint; what is missing from the time
        # the caller sees is queue or transport.
        _t0 = time.perf_counter()
        _phases: dict[str, float] = {}

        def _phase(name, since):
            now = time.perf_counter()
            _phases[name] = (now - since) * 1000
            return now

        ops = _coerce_ops(operations)
        _t = _t0
        client = self._client()
        _t = _phase("client", _t)
        # `allow_matview` ONLY for the viewer's exploratory queries (use_cache=False).
        # The editor uses the step cache: there the copy (a) is synchronous within the
        # request and makes the preview "hang", (b) would be made with another identity
        # (without sort_keys), duplicating the whole dataset, and (c) the step-cache
        # blobs written READING from the copy would land in the same hash namespace the
        # runs use, which do not have the copy.
        sampling = getattr(_SAMPLING, "on", False)
        ctx = ClickHouseContext(client, self.storage, self.cfg, [], preview_limit=limit + 1,
                                matviews=self.matviews,
                                # the materialized copy is CREATED on the server: the
                                # `ai` user is read-only, so it reads the parquet. A
                                # profile's sample neither: see _through_sql
                                allow_matview=not use_cache and not self._as_ai() and not sampling,
                                sort_keys=sort_keys, cache=self._step_cache(), indexes=indexes)
        # a preview's rows, and a profile's sample, are the FIRST ones, in the file's order,
        # as on the other engines: without it the server reads the row groups in parallel
        # and a LIMIT keeps whichever came first, other rows at every request (measured on
        # 12 million rows: ids from 1,000,001 one time, from 1 the next). Free on a LIMIT,
        # and not measurable on a GROUP BY over 42 million rows.
        ctx.settings["input_format_parquet_preserve_order"] = 1
        # and of a datasource in parts, the first part's (read_fn): only where the first rows
        # are what is asked, never for a scan of everything, which wants its threads
        ctx.first_rows_in_order = not _needs_scan_tuning(ops)
        if _needs_scan_tuning(ops):
            ctx.scan_threads(self._scan_max_threads(ctx))
        try:
            if use_cache:
                self._defer_materialization(source, ops[:-1])  # AFTER the answer, in a task of its own
                _t = _phase("stepcache", _t)
            hashes = plan_hashes(self._source_id(source), [op.model_dump() for op in ops])
            # The editor on files in a bucket: an aggregation is computed ONCE, into its own
            # copy in the step cache, and its rows are read from there. Reading the rows first
            # left the copy to a task afterwards, which ran the aggregation again, and the next
            # node downstream ran it once more while that copy was not there yet.
            if (use_cache and self.cfg.transport == "s3" and not sampling and _ends_in_aggregation(ops)
                    and not self.cache.has(hashes[-1]) and not self.cache.is_skipped(hashes[-1])):
                self._materialize(ctx, source, ops)
            # includes resolving the materialized copy: when this time is high, the
            # copy is being CREATED now (the first time, or after a drop)
            # an aggregated result is counted while its rows go by (rows_with_total_sql): the
            # count the Viewer and the editor ask next is then remembered, not computed again.
            # Not for a profile's sample, which is not the chain's own result.
            with_total = not sampling and _ends_in_aggregation(ops)

            def _answer() -> bytes:
                nonlocal _t
                chain = self._sql_from_cache(ctx, source, ops, hashes, record=True, use_cache=use_cache)
                if ctx.root_source == "matview" and indexes is not None:
                    ctx.own_threads()  # raised to hide the storage's latency: a model's copy has none
                _t = _phase("sql", _t)
                if with_total:
                    return ctx.parquet_bytes(rows_with_total_sql(chain, ctx.columns_of(chain), limit + 1))
                return ctx.parquet_bytes(f"SELECT * FROM ({chain}) LIMIT {limit + 1}")

            try:
                raw = _answer()
            except EngineError as e:
                if ctx.root_source != "matview" or not _is_unknown_table(e):
                    raise
                # the copy went away under the query (dropped by its TTL, or by
                # hand): read the parquet as if it had never been made
                logger.warning("preview: the materialized copy of %s vanished, reading the parquet", source.key)
                self.matviews.discard(source, sort_keys, indexes)
                ctx.allow_matview = False
                raw = _answer()
            _t = _phase("query", _t)
            # cross-engine standard: NAIVE datetime (a UTC instant), not "+00:00"
            df = naive_utc(pl.read_parquet(io.BytesIO(raw))) if raw else pl.DataFrame()
            if with_total and (_TOTAL_COLUMN in df.columns or df.width == 0):
                total = int(df[_TOTAL_COLUMN][0]) if df.height else 0
                if df.width:
                    df = df.drop(_TOTAL_COLUMN)
                self._remember_total(source, ops, total)
            truncated = df.height > limit
            if truncated:
                df = df.head(limit)
            cstate, ccap = self._cache_state(source, ops[:-1], use_cache)
            res = PreviewResult(
                cache_state=cstate, cache_cap_rows=ccap,
                columns=_columns_of(df.schema),
                **preview_rows(df, frame),
                row_count=df.height,
                truncated=truncated,
            )
            _phase("decode", _t)
            preview_stats.set_phases(_phases, ctx.root_source)  # preview_task collects them
            logger.info(
                "preview clickhouse %.0f ms | %s | rows=%d columns=%d limit=%d ops=%d cache=%s downloaded=%.0fKB source=%s",
                (time.perf_counter() - _t0) * 1000,
                " ".join("%s=%.0fms" % kv for kv in _phases.items()),
                res.row_count, len(res.columns), limit, len(ops),
                "on" if use_cache else "off",
                (len(raw) / 1024) if raw else 0,
                ctx.root_source,
            )
            return res
        except BaseException as e:
            # An INTERRUPTED preview (superseded by a newer one: the worker gets
            # SIGUSR1 and SoftTimeLimitExceeded arrives here, usually wrapped in an
            # EngineError by _rows). Two cleanups nobody else can do: the server is
            # STILL running the query, and the connection stayed half way through an
            # answer. Measured: without them the server worked for nothing and the
            # next previews of this process failed.
            if _was_interrupted(e):
                self._forget_client()
                # the statement that was running, by its id (needs no grant), then whatever
                # else carries the task's tag (needs SELECT on system.processes)
                self.stop_statement(ctx.statement_id)
                tag = ctx.tag
                if tag:
                    self.kill_tagged(tag)
            raise
        finally:
            ctx.cleanup()
            # NO client.close(): it is shared with this thread's next task. It dies
            # with the process (the Celery children are recycled), and if the
            # connection drops the validation in _client() replaces it.

    def _through_sql(self, *args, **kwargs):
        """The column profile's queries (profile, most frequent values, histogram) read the
        chain's first rows from the parquet, never from the Viewer's materialized copy: its
        rows are in no order, so the profile, then the histogram drawn between the profile's
        min and max, would each take ANOTHER sample of a large dataset (an histogram of
        zeros, measured on kind). The sample is small: the copy brings no speed."""
        _SAMPLING.on = True
        try:
            return super()._through_sql(*args, **kwargs)
        finally:
            _SAMPLING.on = False

    # ── Run ───────────────────────────────────────────────────────────────
    def run(
        self,
        source: DataSource,
        operations: list[Operation] | list[dict[str, Any]],
        destination: DataSource,
        use_cache: bool = True,
        copy: dict | None = None,
        save_memory: bool = False,
    ) -> RunResult:
        """`copy`: the source is a model's table with a copy on the server, kept as it says (see `keep_copy`): it is read
        in place of the file, and the file is when it is gone."""
        ops = _coerce_ops(operations)
        client = self._client()
        order, indexes = _copy_layout(copy)
        ctx = ClickHouseContext(client, self.storage, self.cfg, [], cache=self._step_cache(), matviews=self.matviews,
                                allow_matview=copy is not None, sort_keys=order, indexes=indexes)
        ctx.spills_distinct = "max_bytes_in_distinct" in ctx.settings
        if save_memory and ctx.can_loop:
            ctx.save_memory()
        ctx.scan_threads(self._scan_max_threads(ctx))
        try:
            hashes = plan_hashes(self._source_id(source), [op.model_dump() for op in ops])
            cache_dest = None
            if use_cache and ops and not self.cache.has(hashes[-1]):
                cache_dest = DataSource(bucket=self.cache.bucket, key=self.cache.object_key(hashes[-1]))

            # the chain runs once, on the destination; the cache copy comes AFTER, and
            # only if the output fits under the cap (a gigabyte output is not worth a
            # second write)
            def _written() -> str | None:
                sql = self._sql_from_cache(ctx, source, ops, hashes, record=True, use_cache=use_cache)
                if ctx.root_source == "matview":
                    ctx.own_threads()  # raised to hide the storage's latency: there is none
                return self._write(ctx, sql, destination)

            try:
                local = _written()
            except EngineError as e:
                if ctx.root_source != "matview" or not _is_unknown_table(e):
                    raise
                logger.warning("run: the copy of %s vanished, reading the parquet", source.key)
                self.matviews.discard(source, order, indexes)
                ctx.allow_matview = False
                local = _written()
            rows_written, columns = self._describe_object(ctx, destination, local)
            if cache_dest is not None and self._cache_output_allowed(rows_written):
                if local is None:
                    self._copy(ctx, destination, cache_dest)  # s3: a server-side copy
                else:
                    self.storage.upload_file(local, cache_dest.bucket, cache_dest.key)
                self.cache.mark(hashes[-1])
            return RunResult(destination=destination, rows_written=rows_written, columns=columns)
        finally:
            ctx.cleanup()
            # NO client.close(): it is shared with this thread's next task. It dies
            # with the process (the Celery children are recycled), and if the
            # connection drops the validation in _client() replaces it.

    # ── Upkeep of the viewer's copies (called by the beat task) ───────────────
    def keep_copy(self, source: DataSource, copy: dict) -> bool:
        """Builds the server's copy of a model's wide table a run has just written, sorted and indexed as `copy` says
        ({"order_by", "minmax", "bloom", "group"}), so that the run computes the model's aggregates from it. It is not
        pinned: the output is not delivered yet (`pin_copy` does it at the end). Whether there is one. Best effort."""
        order, indexes = _copy_layout(copy)
        return bool(self._with_copies(source, lambda ctx: self.matviews.keep(ctx, source, order, indexes)))

    def pin_copy(self, destination: DataSource, copy: dict, others: list[tuple[DataSource, list[str]]] | None = None) -> None:
        """Pins the copy of a model's wide table (built now, if it is not there), so the first question finds it ready
        and it lives until the group's next run replaces it (matview.py), and with it those of the run's `others` (its
        aggregates, each with its order), whatever their size. A wide table too small for a copy leaves them all on
        their files. Best effort: a run is never failed by it."""
        order, indexes = _copy_layout(copy)
        group = str(copy.get("group") or "")

        def pin(ctx):
            made = []
            if self.matviews.pin(ctx, destination, order, indexes, group) is not None:
                made = [self.matviews.keep(ctx, src, by, clean_indexes(None), min_rows=0) for src, by in others or []]
            if group:
                self.matviews.pin_members(group, [sid for sid in made if sid is not None])

        self._with_copies(destination, pin)

    def has_copy(self, source: DataSource, sort_keys: list[str] | None = None, indexes: dict | None = None) -> bool:
        """Whether a copy of a model's table is registered: a word from the registry, the server is not asked."""
        return self.cfg.materialize_models_enabled and not self._as_ai() and self.matviews.has(source, sort_keys, indexes)

    def estimate_rows(self, source: DataSource, operations: list, sort_keys: list[str] | None = None,
                      indexes: dict | None = None) -> int | None:
        """The rows the server would read to answer the chain from the copy of `source`, after its primary key and its
        indexes: `EXPLAIN ESTIMATE`, which reads no data. None when the copy is not there."""
        ctx = ClickHouseContext(self._client(), self.storage, self.cfg, [], matviews=self.matviews,
                                allow_matview=not self._as_ai(), sort_keys=sort_keys, cache=self._step_cache(), indexes=indexes)
        ctx.settings["max_execution_time"] = _ESTIMATE_MAX_SECONDS
        try:
            sql = self._sql_from_cache(ctx, source, _coerce_ops(operations), [], use_cache=False)
            if ctx.root_source != "matview":
                return None
            return int(ctx.scalar(f"SELECT sum(rows) FROM (EXPLAIN ESTIMATE {sql})") or 0)
        finally:
            ctx.cleanup()

    def distinct_counts(self, source: DataSource, groups: list[list[str]], copy: dict | None = None) -> list[int]:
        """As the base's, from the server's copy of the table when `copy` says how it is kept."""
        order, indexes = _copy_layout(copy)
        ctx = ClickHouseContext(self._client(), self.storage, self.cfg, [], cache=self._step_cache(), matviews=self.matviews,
                                allow_matview=copy is not None, sort_keys=order, indexes=indexes)
        select = ", ".join(f"uniqCombined(tuple({', '.join(map(_qi, g))}))" for g in groups)
        try:
            return [int(n) for n in ctx._rows(f"SELECT {select} FROM ({self._sql_from_cache(ctx, source, [], [], use_cache=False)})")[0]]
        finally:
            ctx.cleanup()

    def _with_copies(self, source: DataSource, work):
        try:
            if self.cfg.transport != "s3" or self._as_ai():
                return None
            ctx = ClickHouseContext(self._client(), self.storage, self.cfg, [], cache=self._step_cache())
            try:
                return work(ctx)
            finally:
                ctx.cleanup()  # the client stays with the thread (see _client)
        except Exception as e:  # noqa: BLE001 - the copy is an extra: the run has written its table already
            if _was_interrupted(e):
                raise
            logger.warning("the copy of %s could not be made: %s", source.key, e)
            return None

    def evict_matviews(self) -> int:
        """Drops the expired and orphaned materialized tables. A no-op only when ClickHouse
        is not configured (or the transport is push): with the materialization OFF the
        sweep must run all the same, to remove what is left from when it was on."""
        if not self.cfg.matview_sweep_enabled:
            return 0
        client = self._client()
        ctx = ClickHouseContext(client, self.storage, self.cfg, [], cache=self._step_cache())
        try:
            return self.matviews.evict(ctx, self.cfg.materialize_ttl_seconds)
        finally:
            ctx.cleanup()  # the client stays with the thread (see _client)

    def drop_copies(self) -> int:
        """Every copy on an additional server, before it is removed (MatViewStore.drop_all)."""
        ctx = ClickHouseContext(self._client(), self.storage, self.cfg, [], cache=self._step_cache())
        try:
            return self.matviews.drop_all(ctx)
        finally:
            ctx.cleanup()
