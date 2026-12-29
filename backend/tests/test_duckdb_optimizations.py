"""Optimisations of the DuckDB questions (docs/specs/semantic-models.md, "Performance"): none changes a result."""
from __future__ import annotations

import io

import polars as pl
import pytest

from app.engine import expressions, parquet_cache, storage_direct
from app.engine.base import DataSource
from app.engine.cache import StepCache
from app.engine.duckdb_engine import DuckContext, DuckDBEngine
from app.semantic import sqltext
from app.tasks import jobs, semantic_jobs
from tests.conftest import BUCKET, upload_df
from tests.fakes import FakeRedis
from tests.test_parquet_cache import HeadStorage, _on


def test_every_connection_remembers_the_parquet_footers():
    tmp: list[str] = []
    con = DuckDBEngine(storage=HeadStorage(), cache=StepCache(HeadStorage(), redis_client=FakeRedis()))._connection(tmp)
    assert str(con.execute("SELECT current_setting('parquet_metadata_cache')").fetchone()[0]).lower() == "true"


def test_the_guards_are_remembered_and_say_the_same():
    texts = ["a + 1", "upper(x) || 'y'", "(select 1)", "a; drop table t", "date_trunc('month', d)"]
    for fn, args in ((expressions.forbidden_expression, [(t, d) for t in texts for d in ("duckdb", "clickhouse")]),
                     (sqltext.refused_by_the_guard, [(t,) for t in texts]),
                     (sqltext.for_engine, [(t, e) for t in texts for e in ("duckdb", "clickhouse", "chdb", "bigquery")])):
        first = [fn(*a) for a in args]
        before = fn.cache_info().hits
        assert [fn(*a) for a in args] == first  # the same answers
        assert fn.cache_info().hits - before == len(args)  # all from memory


def test_httpfs_is_loaded_at_the_first_read_in_place_only(tmp_path, monkeypatch):
    calls: list[int] = []
    monkeypatch.setattr(storage_direct, "duckdb_enable", lambda con: calls.append(1))
    monkeypatch.setattr(storage_direct, "duckdb_urls", lambda bucket, keys: [str(tmp_path / "x.parquet")])
    pl.DataFrame({"a": [1, 2]}).write_parquet(tmp_path / "x.parquet")
    engine = DuckDBEngine(storage=HeadStorage(), cache=StepCache(HeadStorage(), redis_client=FakeRedis()))
    tmp: list[str] = []
    con = engine._connection(tmp)
    assert calls == []  # opening a connection loads nothing
    ctx = DuckContext(con, HeadStorage(), tmp, direct=True)
    ctx.scan(DataSource(bucket=BUCKET, key="x.parquet"))
    ctx.scan(DataSource(bucket=BUCKET, key="x.parquet"))
    assert calls == [1]  # once, at the first read


def test_a_read_from_the_local_cache_never_loads_httpfs(tmp_path, monkeypatch):
    _on(monkeypatch, tmp_path)
    calls: list[int] = []
    monkeypatch.setattr(storage_direct, "duckdb_enable", lambda con: calls.append(1))
    st = HeadStorage()
    src = upload_df(st, pl.DataFrame({"a": [1, 2, 3]}), "datasets/c.parquet")
    engine = DuckDBEngine(storage=st, cache=StepCache(st, redis_client=FakeRedis()))
    engine.direct = True
    assert engine.preview(src, [], limit=10, use_cache=False).rows == [{"a": 1}, {"a": 2}, {"a": 3}]
    assert calls == []


def test_warming_brings_the_files_in_and_the_first_question_does_not_download(tmp_path, monkeypatch):
    _on(monkeypatch, tmp_path)
    st = HeadStorage()
    wide = upload_df(st, pl.DataFrame({"a": [1, 2, 3]}), "out/wide.parquet")
    agg = upload_df(st, pl.DataFrame({"a": [6]}), "out/agg.parquet")
    assert parquet_cache.warm(st, BUCKET, [agg.key, wide.key]) == {"kept": 2, "present": 0, "skipped": 0}
    downloads = st.downloads
    assert parquet_cache.warm(st, BUCKET, [agg.key, wide.key]) == {"kept": 0, "present": 2, "skipped": 0}
    engine = DuckDBEngine(storage=st, cache=StepCache(st, redis_client=FakeRedis()))
    assert engine.preview(wide, [], limit=10, use_cache=False).rows == [{"a": 1}, {"a": 2}, {"a": 3}]
    assert st.downloads == downloads  # the question read the disk


def test_warming_does_nothing_without_the_cache_and_never_fails(tmp_path, monkeypatch):
    st = HeadStorage()
    src = upload_df(st, pl.DataFrame({"a": [1]}), "out/w.parquet")
    assert parquet_cache.warm(st, BUCKET, [src.key]) == {"kept": 0, "present": 0, "skipped": 1}  # off by default
    assert st.downloads == 0
    _on(monkeypatch, tmp_path)
    assert parquet_cache.warm(st, BUCKET, ["not/there.parquet"])["skipped"] == 1  # a missing file is skipped
    monkeypatch.setattr(st, "head_object", lambda b, k: (_ for _ in ()).throw(RuntimeError("storage down")))
    assert parquet_cache.warm(st, BUCKET, [src.key])["skipped"] == 1


def test_the_task_warms_through_the_storage_service_and_swallows_errors(tmp_path, monkeypatch):
    _on(monkeypatch, tmp_path)
    st = HeadStorage()
    src = upload_df(st, pl.DataFrame({"a": [1]}), "out/w.parquet")
    monkeypatch.setattr("app.utils.get_storage_service", lambda: st)
    assert semantic_jobs.warm_cache_task.run(BUCKET, [src.key])["kept"] == 1
    monkeypatch.setattr("app.utils.get_storage_service", lambda: (_ for _ in ()).throw(RuntimeError("no storage")))
    assert semantic_jobs.warm_cache_task.run(BUCKET, [src.key])["skipped"] == 1


def test_the_run_asks_for_the_warm_up_on_the_preview_queue_and_a_broker_down_does_not_fail_it(monkeypatch):
    sent: list[dict] = []
    monkeypatch.setattr(jobs.celery_app, "send_task", lambda name, kwargs=None, queue=None, **kw: sent.append(
        {"name": name, "kwargs": kwargs, "queue": queue}))
    jobs._warm_preview_cache("b", "out/wide.parquet", [{"name": "m", "key": "out/agg.parquet", "rows": 1}])
    assert sent == [{"name": "app.tasks.semantic_jobs.warm_cache_task", "queue": "preview",
                     "kwargs": {"bucket": "b", "keys": ["out/agg.parquet", "out/wide.parquet"]}}]

    def down(*a, **k):
        raise ConnectionError("broker down")

    monkeypatch.setattr(jobs.celery_app, "send_task", down)
    jobs._warm_preview_cache("b", "out/wide.parquet", [])  # only logged


def test_the_route_gives_the_task_the_warm_up_only_when_asked(monkeypatch):
    from app.api.models import TransformDataRequest
    from app.api.routes import tasks as routes

    seen: list[dict] = []

    class Done:
        id = "t1"

    monkeypatch.setattr(routes.transform_data_task, "delay", lambda **kw: seen.append(kw) or Done())
    body = {"bucket": "b", "input_key": "in.parquet", "output_key": "out.parquet", "operations": []}
    routes.submit_transform_data_task(TransformDataRequest.model_validate({**body, "warm": True}))
    routes.submit_transform_data_task(TransformDataRequest.model_validate(body))
    assert seen[0].get("warm") is True and "warm" not in seen[1]  # an old worker is never given an argument it lacks


def test_the_count_after_remove_duplicates_on_columns_is_the_rows_it_leaves(monkeypatch):
    st = HeadStorage()
    nan = float("nan")
    src = upload_df(st, pl.DataFrame({
        "k": ["a", "a", None, None, "b", "B", " a", ""] * 3, "x": [1.0, 1.0, nan, nan, 0.0, -0.0, None, None] * 3,
        "n": list(range(24)),
    }), "datasets/dup.parquet")
    engine = DuckDBEngine(storage=st, cache=StepCache(st, redis_client=FakeRedis()))
    unique = lambda *c: {"type": "unique", "params": {"subset": list(c)}}  # noqa: E731
    keep = {"type": "filter", "params": {"column": "n", "operator": "ge", "value": 3}}
    first = {"type": "limit", "params": {"n": 5}}
    chains = [[unique("k")], [unique("x")], [unique("k", "x")], [unique("k", "k")], [unique("n")], [keep, unique("k", "x")],
              [first, unique("k")], [unique("k"), unique("x")], [unique("k"), {"type": "sort", "params": {"by": ["n"]}}],
              [unique("k"), {"type": "filter", "params": {"column": "n", "operator": "lt", "value": 3}}], [{"type": "unique", "params": {}}]]
    for ops in chains:
        rows = engine.preview(src, ops, limit=100, use_cache=False).row_count
        assert engine.count_rows(src, ops, at_most=100) == rows, ops
        assert engine.count_rows(src, ops, at_most=2) == min(rows, 3), ops


def test_a_wrong_column_is_said_by_the_count_as_by_the_preview():
    import pytest

    st = HeadStorage()
    src = upload_df(st, pl.DataFrame({"a": [1]}), "datasets/one.parquet")
    engine = DuckDBEngine(storage=st, cache=StepCache(st, redis_client=FakeRedis()))
    said = []
    for ask in (lambda o: engine.preview(src, o, limit=5, use_cache=False), lambda o: engine.count_rows(src, o, at_most=5)):
        with pytest.raises(Exception) as e:
            ask([{"type": "unique", "params": {"subset": ["nope"]}}])
        said.append((type(e.value), "nope" in str(e.value), "unique" in str(e.value)))
    assert said[0] == said[1] and said[0][1]


def test_the_first_rows_alone_are_read_without_the_late_materialization():
    engine = DuckDBEngine(storage=HeadStorage(), cache=StepCache(HeadStorage(), redis_client=FakeRedis()))
    off = [engine._connection([], whole_scan=w).execute("SELECT current_setting('disabled_optimizers')").fetchone()[0] for w in (False, True)]
    assert off == ["late_materialization", ""]


_MEDIAN_VALUES = {
    "TINYINT": "(i * 37 % 100)::TINYINT", "BIGINT": "(9223372036854775807 - (i * 7919 % 5))::BIGINT",
    "FLOAT": "(i * 0.37)::FLOAT", "DECIMAL(9,2)": "(i * 1.37)::DECIMAL(9,2)", "DATE": "DATE '2020-01-01' + (i % 700)::INTEGER",
    "DOUBLE": "CASE WHEN i % 11 = 0 THEN 'nan'::DOUBLE WHEN i % 13 = 0 THEN 'inf'::DOUBLE ELSE i * 0.1 END",
    "TIMESTAMP": "TIMESTAMP '2020-01-01 00:00:00.123456' + INTERVAL (i * 7) SECOND", "VARCHAR": "'k' || (i * 7919 % 1000)",
    "TIMESTAMPTZ": "TIMESTAMPTZ '2020-01-01 00:00:00+00' + INTERVAL (i * 7) SECOND", "BOOLEAN": "(i % 3 = 0)",
}


@pytest.mark.parametrize("kind", _MEDIAN_VALUES)
def test_the_median_of_a_group_by_is_duckdbs_own_and_can_spill(kind):
    """median() keeps the values of every group in memory and cannot write them to disk: many groups were
    killed in 1 GB. The rewrite gives the same value and the same type, NULL keys, empty groups and all."""
    import duckdb

    from app.engine import duckdb_ops
    from app.engine.duckdb_engine import DuckContext

    con = duckdb.connect()
    con.execute(f"CREATE TABLE t AS SELECT CASE WHEN i % 17 = 0 THEN NULL ELSE i // (1 + i % 6) END k, i % 2 AS k2, "
                f"CASE WHEN i % 5 = 0 OR i % 97 < 3 THEN NULL ELSE {_MEDIAN_VALUES[kind]} END v, i AS w FROM range(3000) r(i)")
    ctx = DuckContext(con, None, [])
    aggs = [{"column": "v", "func": "median", "alias": "m"}, {"column": "w", "func": "median", "alias": "mw"},
            {"column": "w", "func": "sum", "alias": "s"}, {"column": "v", "func": "count", "alias": "n"},
            {"column": "w", "func": "first", "alias": "f"}]
    got = ctx.apply(con.table("t"), [{"type": "group_by", "params": {"by": ["k", "k2"], "aggregations": aggs}}])
    own = con.sql("SELECT k, k2, median(v) m, median(w) mw, sum(w)::BIGINT s, count(v) n, min(w) f FROM t GROUP BY k, k2")
    assert got.columns == own.columns and got.types == own.types
    assert sorted(map(repr, got.fetchall())) == sorted(map(repr, own.fetchall()))
    assert "median(" not in duckdb_ops._median_expr(0, "v")


@pytest.mark.parametrize("between", [[], [{"type": "filter", "params": {"column": "n", "operator": "ge", "value": 0}}]])
@pytest.mark.parametrize("subset", [None, ["g"]])
def test_rows_put_in_order_stay_so_when_the_repeated_are_removed(storage, cache, between, subset):
    """DISTINCT and a window give their rows in no order: a limit after them took any row."""
    n = 200_000
    source = upload_df(storage, pl.DataFrame({"n": [i // 2 for i in range(n)], "g": [i // 2 % 5000 for i in range(n)]})
                       .sample(fraction=1, shuffle=True, seed=1), "datasets/in-order.parquet")
    engine = DuckDBEngine(storage=storage, cache=cache)
    sort, unique = {"type": "sort", "params": {"by": ["n"], "descending": True}}, {"type": "unique", "params": {"subset": subset} if subset else {}}
    rows = n // 2 if subset is None else 5000
    best = list(range(n // 2 - 1, n // 2 - 1 - rows, -1))
    loop = {"type": "foreach", "params": {"items": [{"x": 1}], "body": [*between, unique]}}
    first = {"type": "limit", "params": {"n": 10}}
    dest = DataSource(bucket=BUCKET, key="out/in-order.parquet")
    # which rows are taken is seen under the step that puts them in another order, too
    engine.run(source, [sort, *between, unique, first, {"type": "sort", "params": {"by": ["n"]}}], dest, use_cache=False)
    assert pl.read_parquet(io.BytesIO(storage.blobs[(BUCKET, dest.key)]))["n"].to_list() == best[:10][::-1]
    for ops in ([sort, *between, unique], [sort, loop], [sort, unique, *between]):
        dest = DataSource(bucket=BUCKET, key="out/in-order.parquet")
        engine.run(source, ops, dest, use_cache=False)
        assert pl.read_parquet(io.BytesIO(storage.blobs[(BUCKET, dest.key)]))["n"].to_list() == best
        assert engine.preview(source, [*ops, {"type": "limit", "params": {"n": 5}}], limit=100).rows[0]["n"] == best[0]


def test_the_order_is_kept_only_for_a_step_that_wants_it():
    from app.engine.pieces import order_matters

    group = {"by": ["g"], "aggregations": [{"column": "n", "func": "sum"}]}
    first = {"by": ["g"], "aggregations": [{"column": "n", "func": "first"}]}
    assert order_matters([]) and order_matters([("filter", {}), ("limit", {})]) and order_matters([("group_by", first)])
    # what looks at the order before a step that forgets it
    for looks in (("limit", {}), ("sample", {}), ("unique", {"subset": ["g"]}), ("sql", {}), ("compute", {}), ("foreach", {})):
        assert order_matters([looks, ("sort", {})]) and order_matters([("unique", {}), looks, ("group_by", group)])
    assert not order_matters([("unique", {}), ("sort", {})])
    assert not order_matters([("filter", {}), ("group_by", group)]) and not order_matters([("sort", {})]) and not order_matters([("join", {})])


def test_the_order_is_known_when_the_chain_starts_again_from_the_cache():
    from app.engine.pieces import order_after

    loop = {"items": [{"x": 1}], "body": [{"type": "sort", "params": {"by": ["n"]}}, {"type": "filter", "params": {}}]}
    assert order_after("foreach", loop, False) and order_after("foreach", {"body": [{"type": "foreach", "params": loop}]}, False)
    assert not order_after("foreach", {"body": [{"type": "group_by", "params": {}}]}, True)
