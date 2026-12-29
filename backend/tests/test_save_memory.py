"""A flow that saves memory (docs/specs/save-memory.md) gives the rows it gives without, on every engine: its steps
one at a time, and in pieces where the engine cannot spill. The ClickHouse half needs a server that reads the storage
(CLICKHOUSE_TEST_TRANSPORT=s3)."""
import io
import os
import uuid

import polars as pl
import pytest
from polars.testing import assert_frame_equal

from app.engine import clickhouse_engine, polars_pieces
from app.engine.base import DataSource
from app.engine.duckdb_engine import DuckContext, DuckDBEngine
from app.engine.exceptions import EngineError
from app.engine.pieces import MAX_PIECES, forgets_order, order_after, pieces_for, stops_early
from app.engine.polars_engine import PolarsEngine
from tests.conftest import BUCKET, upload_df
from tests.fakes import FakeStorage

LIVE = bool(os.environ.get("CLICKHOUSE_TEST_HOST")) and os.environ.get("CLICKHOUSE_TEST_TRANSPORT") == "s3"

LEFT = pl.DataFrame({
    "k": [1, 2, 2, 3, None, 5, 6, 7, None, 9], "s": ["a", "b", "b", None, "e", "è", "", "h", "e", "a"],
    "f": [0.0, -0.0, 1.5, None, 2.0, 0.0, -0.0, 3.0, 2.0, 1.5], "v": list(range(10)),
}, schema_overrides={"k": pl.Int64, "v": pl.Int64})
RIGHT = pl.DataFrame({
    "k": [2, 3, 3, None, 6, 11, 1], "s": ["b", None, "c", "e", "", "z", "a"],
    "f": [0.0, 1.5, None, 2.0, -0.0, 9.0, -0.0], "w": list(range(100, 107)),
}, schema_overrides={"k": pl.Int64, "w": pl.Int64})


def op(type_, **params):
    return {"type": type_, "params": params}


def join(right, how, *keys, operations=()):
    return op("join", right={"source": right.model_dump(), "operations": list(operations)}, how=how, on=list(keys))


def group(*by):
    return op("group_by", by=list(by), aggregations=[
        {"column": "v", "func": "sum", "alias": "t"}, {"column": "v", "func": "count", "alias": "n"},
        {"column": "v", "func": "median", "alias": "m"}])


SUM_W = op("group_by", by=["s"], aggregations=[{"column": "w", "func": "sum", "alias": "tw"}])
SORTED = op("sort", by=["v"], descending=True)

CHAINS = {
    **{f"join {how} on {'+'.join(keys)}": lambda r, how=how, keys=keys: [join(r, how, *keys), op("filter", column="v", operator="ge", value=0)]
       if how in ("inner", "left", "semi", "anti") else [join(r, how, *keys)]
       for how in ("inner", "left", "right", "full", "semi", "anti") for keys in (("k",), ("s",), ("f",), ("k", "s"))},
    "a join, a group, a join": lambda r: [join(r, "left", "k"), SUM_W, join(r, "inner", "s"), SORTED | {"params": {"by": ["w"]}}],
    "the right side has steps of its own": lambda r: [join(r, "inner", "s", operations=[op("unique"), SUM_W]), group("s")],
    "duplicates": lambda r: [op("select", columns=["k", "s"]), op("unique"), op("compute", columns=[{"name": "u", "expr": "k + 1"}])],
    "duplicates on a column, the first by an order": lambda r: [SORTED, op("unique", subset=["f"]), group("s")],
    "groups": lambda r: [group("s"), op("filter", column="n", operator="gt", value=0)],
    "groups of two columns": lambda r: [group("f", "k"), op("filter", column="n", operator="ge", value=0)],
    "a sort before a join": lambda r: [SORTED, join(r, "inner", "k")],
    "no row left": lambda r: [op("filter", column="v", operator="gt", value=100), join(r, "inner", "k"), group("s")],
    "only the last step is heavy": lambda r: [group("s")],
}


def _read(storage, source) -> pl.DataFrame:
    from tests.test_clickhouse_engine import _read_blob

    return pl.read_parquet(io.BytesIO(_read_blob(storage, source.bucket, source.key)))


def _run(engine, source, ops, **kwargs) -> pl.DataFrame:
    dest = DataSource(bucket=BUCKET, key=f"out/{uuid.uuid4().hex}.parquet")
    written = engine.run(source, ops, dest, use_cache=False, **kwargs)
    out = _read(engine.storage, dest)
    assert written.rows_written == out.height
    return out


def _plain(df: pl.DataFrame) -> pl.DataFrame:
    """Without the sign of a zero: which of -0.0 and 0.0 stands for a group is the engine's choice."""
    return df.with_columns(pl.col(pl.Float64, pl.Float32) + 0.0)


class _Pieces:
    """Forces the number of pieces and remembers that it was asked."""

    def __init__(self, n):
        self.n, self.asked = n, 0

    def __call__(self, *_):
        self.asked += 1
        return self.n


@pytest.fixture
def pieces(monkeypatch):
    forced = _Pieces(3)
    monkeypatch.setattr(polars_pieces, "pieces_for", forced)
    monkeypatch.setattr(clickhouse_engine, "pieces_for", forced)
    return forced


@pytest.fixture(params=["polars", "duckdb", pytest.param("clickhouse", marks=pytest.mark.skipif(not LIVE, reason="needs a ClickHouse that reads the storage (CLICKHOUSE_TEST_TRANSPORT=s3, CLICKHOUSE_TEST_S3_ENDPOINT)"))])
def saver(request, cache, storage):
    if request.param == "clickhouse":
        from tests.test_clickhouse_engine import _engine, _RealStorage

        real = _RealStorage()
        real.create_bucket(BUCKET)
        return _engine(real)
    return {"polars": PolarsEngine, "duckdb": DuckDBEngine}[request.param](storage=storage, cache=cache)


def _sources(engine):
    name = uuid.uuid4().hex
    return upload_df(engine.storage, LEFT, f"datasets/{name}-l.parquet"), upload_df(engine.storage, RIGHT, f"datasets/{name}-r.parquet")


@pytest.mark.parametrize("name", CHAINS)
def test_the_rows_are_the_same(saver, pieces, name):
    left, right = _sources(saver)
    ops = CHAINS[name](right)
    whole, saved = _run(saver, left, ops), _run(saver, left, ops, save_memory=True)
    assert saved.schema == whole.schema
    assert_frame_equal(_plain(saved), _plain(whole), check_row_order=False)


def test_a_sort_at_the_end_still_orders_the_result(saver, pieces):
    left, right = _sources(saver)
    out = _run(saver, left, [join(right, "left", "k"), SORTED], save_memory=True)
    assert out["v"].to_list() == sorted(out["v"].to_list(), reverse=True)


def test_an_engine_that_cannot_spill_a_join_divides_it_and_one_that_can_does_not(saver, pieces):
    left, right = _sources(saver)
    _run(saver, left, [join(right, "inner", "k")], save_memory=True)
    assert pieces.asked == (0 if isinstance(saver, DuckDBEngine) else 1)
    _run(saver, left, [join(right, "inner", "k")])
    assert pieces.asked == (0 if isinstance(saver, DuckDBEngine) else 1)  # without the option: never


def test_keys_of_two_types_are_joined_whole(saver, pieces):
    """5 as an integer and 5 as a float have different hashes: in pieces the rows would not meet."""
    left, _ = _sources(saver)
    right = upload_df(saver.storage, RIGHT.with_columns(pl.col("k").cast(pl.Int32)), f"datasets/{uuid.uuid4().hex}.parquet")
    whole = _run(saver, left, [join(right, "inner", "k")])
    assert_frame_equal(_plain(_run(saver, left, [join(right, "inner", "k")], save_memory=True)), _plain(whole), check_row_order=False)
    assert pieces.asked == 0 and whole.height


def test_nothing_is_left_behind(saver, pieces, monkeypatch, tmp_path):
    import tempfile

    monkeypatch.setattr(tempfile, "tempdir", str(tmp_path))
    left, right = _sources(saver)
    good = [join(right, "inner", "k"), op("unique"), group("s")]
    _run(saver, left, good, save_memory=True)
    with pytest.raises(EngineError):
        _run(saver, left, [*good, op("filter", column="not there", operator="eq", value=1)], save_memory=True)
    assert [p for p in tmp_path.rglob("*") if p.is_file()] == []
    if not isinstance(saver.storage, FakeStorage):
        from app.engine.clickhouse_engine import LOOP_PREFIX

        assert not saver.storage.client.list_objects_v2(Bucket=BUCKET, Prefix=f"{LOOP_PREFIX}/").get("Contents")


def test_a_run_that_is_interrupted_leaves_nothing_behind(storage, cache, monkeypatch, tmp_path):
    import tempfile

    from celery.exceptions import SoftTimeLimitExceeded

    monkeypatch.setattr(tempfile, "tempdir", str(tmp_path))
    engine = DuckDBEngine(storage=storage, cache=cache)
    left, right = _sources(engine)
    hold = DuckContext._hold_step

    def held_then_stopped(self, rel, before):
        hold(self, rel, before)
        raise SoftTimeLimitExceeded()

    monkeypatch.setattr(DuckContext, "_hold_step", held_then_stopped)
    with pytest.raises(BaseException):
        _run(engine, left, [join(right, "inner", "k"), group("s")], save_memory=True)
    assert [p for p in tmp_path.rglob("*") if p.is_file()] == []


def test_duckdb_holds_one_step_at_a_time(storage, cache, monkeypatch):
    held = []
    hold = DuckContext._hold_step

    def counted(self, rel, before):
        out = hold(self, rel, before)
        held.append(self.con.execute("SELECT count(*) FROM duckdb_tables() WHERE temporary").fetchone()[0])
        return out

    monkeypatch.setattr(DuckContext, "_hold_step", counted)
    engine = DuckDBEngine(storage=storage, cache=cache)
    left, right = _sources(engine)
    _run(engine, left, [join(right, "left", "k"), op("unique"), SUM_W], save_memory=True)
    assert held == [1, 1]  # the last step is written to its destination, not held


def test_as_many_pieces_as_the_memory_asks():
    assert pieces_for(0, 1000, 0.3) == 1 and pieces_for(300, 1000, 0.3) == 1
    assert pieces_for(301, 1000, 0.3) == 2 and pieces_for(10**12, 1000, 0.3) == MAX_PIECES


@pytest.mark.parametrize("step, forgets, after", [
    (op("unique"), False, True), (op("unique", subset=["a"]), False, True), (group("s"), True, False),
    (op("group_by", by=["s"], aggregations=[{"column": "v", "func": "first"}]), False, False), (op("join"), True, False),
    (op("pivot", func="last"), False, False), (op("pivot", func="sum"), True, False), (op("sql", query="SELECT 1"), False, True),
])
def test_what_a_step_does_with_the_order_of_its_rows(step, forgets, after):
    assert forgets_order(step["type"], step["params"]) is forgets
    assert order_after(step["type"], step["params"], True) is after and not order_after(step["type"], step["params"], False)


def test_a_sort_and_a_query_that_sorts_give_an_order():
    assert order_after("sort", {}, False) and order_after("sql", {"query": "SELECT * FROM self\norder  BY a"}, False)


def test_the_first_rows_are_enough_when_nothing_before_them_reads_all():
    assert stops_early([("filter", {}), ("limit", {})])
    assert not stops_early([("sort", {}), ("limit", {})]) and not stops_early([("filter", {})])


def test_other_engines_take_the_option_and_run_as_before(storage, cache, sales):
    from app.engine.chdb_engine import ChdbEngine

    out = _run(ChdbEngine(storage=storage, cache=cache), sales, [], save_memory=True)
    assert out.height




@pytest.mark.parametrize("engine_saves, asked, said, hinted", [
    (True, False, "Out of Memory Error: failed to allocate", True), (True, False, "ClickHouse: … (code 241)", True),
    (True, True, "Out of Memory Error: failed to allocate", False), (False, False, "Out of Memory Error", False),
    (True, False, "column «x» not found", False),
])
def test_an_error_of_memory_says_that_the_option_exists(monkeypatch, engine_saves, asked, said, hinted):
    from app.engine.pieces import SAVE_MEMORY_HINT
    from app.tasks import jobs

    class Engine:
        saves_memory = engine_saves

        def run(self, **_):
            raise EngineError(said)

    monkeypatch.setattr(jobs, "get_engine", lambda _: Engine())
    with pytest.raises(EngineError) as e:
        jobs.transform_data_task("b", "in", [], "out", save_memory=asked)
    assert str(e.value) == (f"{said} {SAVE_MEMORY_HINT}" if hinted else said)


def test_a_run_whose_worker_was_killed_says_it_in_words(monkeypatch):
    from celery.exceptions import WorkerLostError

    from app.api.routes import tasks

    class Killed:
        status, info, traceback = "FAILURE", WorkerLostError("Worker exited prematurely: signal 9 (SIGKILL) Job: 1."), None

    monkeypatch.setattr(tasks, "AsyncResult", lambda *_a, **_k: Killed())
    assert "ran out of memory" in tasks.get_task_status("x").error


def _polars_or_duckdb(name, storage, cache):
    return {"polars": PolarsEngine, "duckdb": DuckDBEngine}[name](storage=storage, cache=cache)


@pytest.mark.parametrize("name", ["polars", "duckdb"])
def test_a_sort_with_a_limit_is_not_computed_whole(name, storage, cache, pieces, monkeypatch):
    """The first rows of a sort are held alone; a step of its own for the sort would write every row."""
    kept = []
    hold, write = DuckContext._hold_step, polars_pieces._kept
    monkeypatch.setattr(DuckContext, "_hold_step", lambda self, rel, before: kept.append(rel.shape[0]) or hold(self, rel, before))
    monkeypatch.setattr(polars_pieces, "_kept", lambda lf, ctx: kept.append(lf.collect().height) or write(lf, ctx))
    engine = _polars_or_duckdb(name, storage, cache)
    left, right = _sources(engine)
    ops = [SORTED, op("limit", n=3), join(right, "left", "k"), SORTED, op("limit", n=2)]
    out = _run(engine, left, ops, save_memory=True)
    assert out["v"].to_list() == [9, 8] and kept[0] == 3 and max(kept) <= 3


@pytest.mark.parametrize("name", ["polars", "duckdb"])
def test_a_loop_keeps_what_it_reads_and_not_every_iteration(name, storage, cache, pieces, monkeypatch):
    kept = []
    hold, write = DuckContext._hold_step, polars_pieces._kept
    monkeypatch.setattr(DuckContext, "_hold_step", lambda self, rel, before: kept.append(1) or hold(self, rel, before))
    monkeypatch.setattr(polars_pieces, "_kept", lambda lf, ctx: kept.append(1) or write(lf, ctx))
    engine = _polars_or_duckdb(name, storage, cache)
    left, _ = _sources(engine)
    body = [op("filter", column="v", operator="ge", value="{{n}}"), group("s"), op("sort", by=["s"])]
    ops = [op("sort", by=["v"]), op("foreach", items=[{"n": n % 10} for n in range(300)], body=body), op("sort", by=["t"])]
    out = _run(engine, left, ops, save_memory=True)
    assert len(kept) <= 2
    assert_frame_equal(out, _run(engine, left, ops), check_row_order=False)


def test_duckdb_keeps_the_type_of_a_column_of_nulls_alone(storage, cache):
    engine = DuckDBEngine(storage=storage, cache=cache)
    left, _ = _sources(engine)
    ops = [op("sql", query="SELECT s, v, NULL AS nothing FROM self"), op("unique"), op("sort", by=["v"])]
    whole, saved = _run(engine, left, ops), _run(engine, left, ops, save_memory=True)
    assert saved.schema == whole.schema and saved.equals(whole)


def test_polars_keeps_its_128_bit_integers(storage, cache, pieces):
    engine = PolarsEngine(storage=storage, cache=cache)
    left, _ = _sources(engine)
    right = upload_df(storage, RIGHT.select(pl.col("k").abs().cast(pl.UInt64), "w"), f"datasets/{uuid.uuid4().hex}.parquet")
    ops = [join(right, "full", "k"), op("compute", columns=[{"name": "half", "expr": "k / 2"}]), op("unique"), op("sort", by=["v", "w"])]
    whole, saved = _run(engine, left, ops), _run(engine, left, ops, save_memory=True)
    assert saved.schema == whole.schema and saved.equals(whole)


@pytest.mark.parametrize("dtype", [pl.Float32, pl.Float64])
@pytest.mark.parametrize("fits", [True, False])
def test_the_median_by_a_sort_is_the_median(storage, cache, monkeypatch, dtype, fits):
    from app.engine import duckdb_ops

    monkeypatch.setattr(duckdb_ops, "_medians_fit", lambda *_: fits)
    inf = float("inf")
    groups = {"odd": [1.0, inf, inf], "even": [1.0, 2.0], "low": [-inf, -inf, 3.0], "one": [inf], "none": [None], "some": [None, 4.0, 5.0, None]}
    rows = [(g, v) for g, values in groups.items() for v in values]
    source = upload_df(storage, pl.DataFrame(rows, schema={"g": pl.String, "x": dtype}, orient="row"), "datasets/medians.parquet")
    out = _run(DuckDBEngine(storage=storage, cache=cache), source, [
        op("group_by", by=["g"], aggregations=[{"column": "x", "func": "median", "alias": "m"}])])
    assert dict(out.rows()) == {"odd": inf, "even": 1.5, "low": -inf, "one": inf, "none": None, "some": 4.5}


def test_the_median_is_a_sort_only_when_its_values_may_not_fit():
    from types import SimpleNamespace

    import duckdb

    from app.engine import duckdb_ops

    con = duckdb.connect()
    con.execute("SET memory_limit = '512MiB'")
    ctx = SimpleNamespace(con=con)
    assert duckdb_ops._medians_fit(ctx, con.sql("SELECT range a FROM range(100000)"), 1)
    assert not duckdb_ops._medians_fit(ctx, con.sql("SELECT range a FROM range(20000000) WHERE range > 5"), 1)


# ── the external ClickHouse, with a server ─────────────────────────────────────
@pytest.fixture
def server(pieces):
    if not LIVE:
        pytest.skip("needs a ClickHouse that reads the storage (CLICKHOUSE_TEST_TRANSPORT=s3, CLICKHOUSE_TEST_S3_ENDPOINT)")
    from tests.test_clickhouse_engine import _engine, _RealStorage

    real = _RealStorage()
    real.create_bucket(BUCKET)
    return _engine(real)


@pytest.mark.parametrize("save", [False, True])
@pytest.mark.parametrize("limit", [0, 1_500_000_000])
def test_rows_put_in_order_stay_so_when_the_repeated_are_removed(server, monkeypatch, save, limit):
    """Whatever the option: a server whose queries are limited removes repeated rows by grouping them."""
    monkeypatch.setattr(server.cfg, "max_memory_usage", limit)
    many = upload_df(server.storage, pl.DataFrame({"n": [i // 2 for i in range(400_000)]}).sample(fraction=1, shuffle=True, seed=3),
                     f"datasets/{uuid.uuid4().hex}.parquet")
    for between in ([], [op("filter", column="n", operator="ge", value=10)]):
        out = _run(server, many, [op("sort", by=["n"]), *between, op("unique")], save_memory=save)
        first = 10 if between else 0
        assert out["n"].to_list() == list(range(first, 200_000))
        out = _run(server, many, [op("sort", by=["n"]), *between, op("unique"), op("limit", n=1000)], save_memory=save)
        assert out["n"].to_list() == list(range(first, first + 1000))


def test_what_is_upstream_of_the_pieces_is_computed_once(server):
    """The first rows of something without an order are others at every reading: read once per piece, some were lost."""
    many = upload_df(server.storage, pl.DataFrame({"n": range(300_000)}), f"datasets/{uuid.uuid4().hex}.parquet")
    side = many.model_dump()
    for ops in ([op("limit", n=5000), op("join", right={"source": side, "operations": []}, how="inner", on=["n"])],
                [op("join", right={"source": side, "operations": [op("limit", n=5000)]}, how="inner", on=["n"])],
                [op("limit", n=5000), op("unique", subset=["n"])]):
        assert _run(server, many, ops, save_memory=True).height == 5000


def _context(engine):
    from app.engine.clickhouse_engine import ClickHouseContext

    return ClickHouseContext(engine._client(), engine.storage, engine.cfg, [], cache=engine._step_cache())


def test_the_types_a_file_has_no_form_for_come_back(server):
    query = ("SELECT v, toInt128(v) AS big, toUInt256(v) AS bigger, toDateTime('2024-07-01 10:00:00', 'Europe/Rome') + v AS local, "
             "toDateTime64('2024-07-01 10:00:00.123', 3, 'Asia/Tokyo') AS there, toDate('2024-07-01') + v AS day, toIPv4('10.0.0.1') AS ip, "
             "toIPv6('::1') AS ip6, toUUID('61f0c404-5cb3-11e7-907b-a6006ad3dba0') AS id, CAST('b', 'Enum8(\\'a\\' = 1, \\'b\\' = 2)') AS e, "
             "toDecimal128(v, 5) AS dec, toFixedString('ab', 2) AS fixed, [v] AS list, toLowCardinality('x') AS low FROM self")
    ctx = _context(server)
    left, _ = _sources(server)
    try:
        sql = ctx.apply(ctx.scan(left), [op("sql", query=query)])
        ctx.save_memory()
        kept = ctx.keep(sql)
        assert ctx.schema_of(kept) == ctx.schema_of(sql)
        assert sorted(map(repr, ctx.rows(kept))) == sorted(map(repr, ctx.rows(sql)))
    finally:
        ctx.cleanup()


def test_moments_with_a_zone_and_without_are_joined_in_pieces(server, pieces):
    import datetime as dt

    moments = [dt.datetime(2024, 1, 1, h) for h in range(20)]
    naive = upload_df(server.storage, pl.DataFrame({"t": moments, "a": range(20)}), f"datasets/{uuid.uuid4().hex}.parquet")
    zoned = upload_df(server.storage, pl.DataFrame({"t": moments[5:], "b": range(15)}).with_columns(pl.col("t").dt.replace_time_zone("UTC")),
                      f"datasets/{uuid.uuid4().hex}.parquet")
    assert _run(server, naive, [join(zoned, "inner", "t")], save_memory=True).height == 15
    assert pieces.asked == 1


@pytest.mark.parametrize("save", [False, True])
@pytest.mark.parametrize("limit", [0, 1_500_000_000])
def test_a_loop_goes_on_from_the_order_of_its_rows(server, monkeypatch, save, limit):
    monkeypatch.setattr(server.cfg, "max_memory_usage", limit)
    n = 200_000
    many = upload_df(server.storage, pl.DataFrame({"n": range(n), "g": [i % 7 for i in range(n)], "m": [i // 7 % 2 for i in range(n)]})
                     .sample(fraction=1, shuffle=True, seed=5), f"datasets/{uuid.uuid4().hex}.parquet")
    down, of_m = op("sort", by=["n"], descending=True), op("filter", column="m", operator="eq", value="{{m}}")
    body = [of_m, op("unique"), op("filter", column="n", operator="ge", value=0), op("unique", subset=["g"])]
    out = _run(server, many, [down, op("foreach", items=[{"m": 0}, {"m": 1}], body=body)], save_memory=save)
    best = {}
    for i in range(n):
        best[(i % 7, i // 7 % 2)] = i
    assert {(g, m): v for v, g, m in out.rows()} == best
    # one iteration alone, which ends with a sort: what follows finds the rows in its order
    out = _run(server, many, [op("foreach", items=[{"m": 0}], body=[of_m, down]), op("limit", n=1000)], save_memory=save)
    assert out["n"].to_list() == sorted((i for i in range(n) if i // 7 % 2 == 0), reverse=True)[:1000]


def test_a_column_that_takes_no_null_stays_one(server):
    """What ClickHouse gives where there is no row is 0 for such a column and NULL for the others."""
    left, _ = _sources(server)
    count = op("group_by", by=["s"], aggregations=[{"column": "v", "func": "count", "alias": "n"}])
    ops = [op("filter", column="v", operator="gt", value=100), count, op("sql", query="SELECT max(n) AS a, sumIf(n, n > 100) AS b FROM self")]
    whole, saved = _run(server, left, ops), _run(server, left, ops, save_memory=True)
    assert saved.rows() == whole.rows() == [(0, 0)]


def test_a_column_no_file_can_hold_leaves_the_steps_together(server):
    left, right = _sources(server)
    ops = [op("sql", query="SELECT *, toIntervalDay(v) AS days, NULL AS nothing FROM self"), op("unique"), join(right, "left", "k"), op("drop", columns=["days", "nothing"])]
    whole, saved = _run(server, left, ops), _run(server, left, ops, save_memory=True)
    assert_frame_equal(_plain(saved), _plain(whole), check_row_order=False)


@pytest.mark.parametrize("how", ["join", "union"])
def test_the_first_rows_of_the_right_side_are_chosen_once(saver, pieces, how):
    """With ties at the cut any of them will do, but the same ones for every piece."""
    n, name = 60_000, uuid.uuid4().hex
    pieces.n = 5
    left = upload_df(saver.storage, pl.DataFrame({"c": range(n), "score": [0] * n}), f"datasets/{name}-l.parquet")
    right = upload_df(saver.storage, pl.DataFrame({"c": range(n) if how == "join" else range(n, 2 * n), "score": [i * 7919 % 50 for i in range(n)]}),
                      f"datasets/{name}-r.parquet")
    side = {"source": right.model_dump(), "operations": [op("sort", by=["score"], descending=True), op("limit", n=9_001)]}
    ops, expected = ([op("join", right=side, how="semi", on=["c"])], 9_001) if how == "join" else ([op("union", right=side), op("unique", subset=["c"])], n + 9_001)
    assert _run(saver, left, ops, save_memory=True).height == expected


@pytest.mark.parametrize("name", ["rowid", "ROWID"])
def test_a_column_called_rowid_is_not_taken_for_the_place_of_the_row(storage, cache, name):
    """DuckDB has a pseudo-column of that name: with one in the data, repeated keys stayed and nothing said so."""
    n = 20_000
    src = upload_df(storage, pl.DataFrame({name: [i % 3 for i in range(n)], "k": [i * 7 % 5000 for i in range(n)],
                                           "r": list(range(n))}), "datasets/rowid.parquet")
    ops = [{"type": "sort", "params": {"by": ["r"], "descending": [True]}}, {"type": "unique", "params": {"subset": ["k"]}}]
    out = _run(DuckDBEngine(storage=storage, cache=cache), src, ops, save_memory=True)
    assert out["r"].to_list() == list(range(n - 1, n - 5001, -1))
