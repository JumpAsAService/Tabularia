"""What Polars 2 changed under the app, and what the app keeps the same (or takes on purpose)."""
import datetime as dt
import os
import tempfile
from decimal import Decimal as D

import polars as pl
import pyarrow.parquet as pq
import pytest

from app.contracts.evaluator import evaluate
from app.engine import duckdb_budget, polars_budget, polars_sql
from app.engine.base import DataSource, Operation
from app.engine.cache import StepCache
from app.engine.context import OperationContext
from app.engine.dtypes import without_128_bits
from app.engine.exceptions import EngineError
from app.engine.operations import get_operation
from app.engine.polars_engine import PolarsEngine
from app.ingest.converters import convert_to_parquet
from app.ingest.formats import FileFormat
from app.ingest.models import IngestOptions
from tests.conftest import BUCKET, upload_df
from tests.fakes import FakeRedis


def compute(df: pl.DataFrame, *exprs: str) -> pl.DataFrame:
    columns = [{"name": f"r{i}", "expr": e} for i, e in enumerate(exprs)]
    return get_operation("compute")(df.lazy(), {"columns": columns}, OperationContext(None)).collect()


# ── the numbers written in SQL ──────────────────────────────────────────────
@pytest.mark.parametrize("sql, wanted", [
    ("a * 1.22", "a * 1.22e0"), (".5 + 1.", ".5e0 + 1.e0"), ("a * 1.5e3 + 7", "a * 1.5e3 + 7"),
    ("'1.5' || \"x 1.5\" || `y 1.5`", "'1.5' || \"x 1.5\" || `y 1.5`"), ("'it''s 1.5' || 2.5", "'it''s 1.5' || 2.5e0"),
    ("a -- 1.5\n + 2.5", "a -- 1.5\n + 2.5e0"), ("/* 1.5 */ a", "/* 1.5 */ a"), ("t1.c2 + à*2.5", "t1.c2 + à*2.5e0"), ("round(a,2)", "round(a,2)"),
])
def test_a_number_with_a_point_is_given_an_exponent_and_nothing_else_is_touched(sql, wanted):
    assert polars_sql.floating_literals(sql) == wanted


def test_a_calculated_column_with_a_number_with_a_point_is_a_double():
    out = compute(pl.DataFrame({"a": [7, 100]}), "a * 1.22", "a / 1.22", "r0 * 0.1 * 0.1 * 0.1", "1.5", "round(a * 1.225, 2)", "CAST(a AS DECIMAL(10, 2))")
    assert out.dtypes[1:6] == [pl.Float64] * 5 and out.dtypes[6] == pl.Decimal(10, 2)
    assert out["r1"][0] == 7 / 1.22  # all its digits: as a DECIMAL it stopped at six


def test_a_sql_node_with_a_number_with_a_point_gives_a_double():
    out = get_operation("sql")(pl.LazyFrame({"a": [7]}), {"query": "SELECT a * 1.5 AS x, sum(a / 1.22) OVER () AS y FROM self WHERE a > 0.5"}, OperationContext(None)).collect()
    assert out.dtypes == [pl.Float64, pl.Float64] and out.row(0) == (10.5, 7 / 1.22)


# ── text to a date ──────────────────────────────────────────────────────────
TEXTS = {
    "2024-01-05": (dt.date(2024, 1, 5), dt.datetime(2024, 1, 5)), " 2024-1-5 ": (dt.date(2024, 1, 5), dt.datetime(2024, 1, 5)),
    "2024-02-30": (None, None), "x": (None, None), "": (None, None), "05/01/2024": (None, None), "20240105": (None, None),
    "2024-01-05 10:30:00": (None, dt.datetime(2024, 1, 5, 10, 30)), "2024-01-05T10:30": (None, dt.datetime(2024, 1, 5, 10, 30)),
    "2024-01-05T10:30:00.123456": (None, dt.datetime(2024, 1, 5, 10, 30, 0, 123456)),
    # the clock time is kept, what follows it is not
    "2024-01-05T10:30:00Z": (None, dt.datetime(2024, 1, 5, 10, 30)), "2024-01-05 10:30:00+02:00": (None, dt.datetime(2024, 1, 5, 10, 30)),
    "2024-01-05 10:30:00 UTC": (None, dt.datetime(2024, 1, 5, 10, 30)), "2024-01-05T25:00:00": (None, None),
}


@pytest.mark.parametrize("texts", [list(TEXTS), list(reversed(TEXTS))])
def test_the_cast_of_a_text_does_not_depend_on_its_neighbours(texts):
    df = pl.DataFrame({"day": [*texts, None], "at": [*texts, None]})
    out = get_operation("cast")(df.lazy(), {"columns": {"day": "date", "at": "datetime"}}, OperationContext(None)).collect()
    assert out.schema == {"day": pl.Date, "at": pl.Datetime("us")}
    assert dict(zip(texts, out.rows())) == {t: TEXTS[t] for t in texts} and out.row(-1) == (None, None)


DAYS = pl.DataFrame({"ds": ["2024-01-05", "2024-03-01", None], "ts": ["2024-01-05T10:30:00Z", "2024-01-06 08:00:00", None],
                     "day": [dt.date(2024, 1, 5), dt.date(2023, 12, 31), None], "y": [2024, 2023, 2022], "bad": ["2024-01-05", "x", None]})
FIRST = dt.date(2024, 1, 5)


@pytest.mark.parametrize("sql, first", [
    ("CAST(ds AS DATE)", FIRST), ("ds::date", FIRST), ("try_cast(bad as date)", FIRST), ("cast(ts as timestamp)", dt.datetime(2024, 1, 5, 10, 30)),
    ("ts::TIMESTAMP(3)", dt.datetime(2024, 1, 5, 10, 30)), ("(y || '-02-01')::date", dt.date(2024, 2, 1)),
    ("cast(substr(ds, 1, 7) || '-01' as date)", dt.date(2024, 1, 1)), ("substr(ts, 1, 10)::date", FIRST),
    ("y::varchar || ds::date::varchar", "20242024-01-05"), ("extract(year from ds::date) + 1", 2025), ("max(ds::date)", dt.date(2024, 3, 1)),
    ("case when y > 2023 then cast(ds as date) else day end", FIRST), ("ds::date > '2024-01-01'", True), ("'2024-01-05'::date", FIRST),
    ("cast(cast(ds as date) as timestamp)", dt.datetime(2024, 1, 5)), ("cast(ts::timestamp as date)", FIRST),
    # not a text: Polars' own cast
    ("cast(day as timestamp)", dt.datetime(2024, 1, 5)), ("day::date", FIRST), ("'a::date'", "a::date"), ("'as date'", "as date"),
])
def test_a_calculated_column_still_casts_a_text_to_a_date(sql, first):
    out = compute(DAYS, sql)
    assert out["r0"][0] == first and out.columns == [*DAYS.columns, "r0"]


def test_a_text_that_is_no_date_stops_a_cast_and_not_a_try_cast():
    with pytest.raises(pl.exceptions.InvalidOperationError, match="conversion from text to date failed in 'bad' for 1 out of"):
        compute(DAYS, "bad::date")
    assert compute(DAYS, "try_cast(bad as date)")["r0"].to_list() == [FIRST, None, None]


def test_a_calculated_column_may_take_the_name_of_the_text_it_casts():
    out = get_operation("compute")(DAYS.lazy(), {"columns": [{"name": "ds", "expr": "ds::date"}, {"name": "m", "expr": "extract(month from ds)"}]},
                                   OperationContext(None)).collect()
    assert out["ds"].dtype == pl.Date and out["m"].to_list() == [1, 3, None] and out.columns == [*DAYS.columns, "m"]


def test_a_contract_rule_still_casts_a_text_to_a_date():
    rules = [{"id": "1", "kind": "expression", "severity": "error", "sql": "ds::date >= '2024-02-01' or ds is null"},
             {"id": "2", "kind": "expression", "severity": "error", "sql": "y * 1.5 > 0.5"}]
    report = evaluate(DAYS.lazy(), {"rules": rules})
    assert [(r["passed"], r["violations"]) for r in report["rules"]] == [(False, 1), (True, 0)]


@pytest.mark.parametrize("fmt, text", [(FileFormat.json, '[{"d": "2024-01-05", "t": "2024-01-05T10:30:00Z", "n": "4"}]'),
                                       (FileFormat.csv, "d,t,n\n2024-01-05,2024-01-05T10:30:00,4\n")])
def test_an_upload_with_its_types_chosen_makes_dates_of_texts(tmp_path, fmt, text):
    src, dst = tmp_path / "in", tmp_path / "out.parquet"
    src.write_text(text)
    convert_to_parquet(str(src), str(dst), fmt, IngestOptions(dtype_overrides={"d": "date", "t": "datetime", "n": "int"}))
    assert pl.read_parquet(dst).row(0) == (FIRST, dt.datetime(2024, 1, 5, 10, 30), 4)
    if fmt is FileFormat.json:
        src.write_text('[{"d": "no"}]')
        with pytest.raises(pl.exceptions.InvalidOperationError, match="failed in 'd'"):
            convert_to_parquet(str(src), str(dst), fmt, IngestOptions(dtype_overrides={"d": "date"}))


# ── the values of an «in» ───────────────────────────────────────────────────
@pytest.mark.parametrize("column, values, wanted", [
    ("f", [1], [1]), ("f", [1, 2.5], [1, 2]), ("f", [1, None], [1]), ("i", [1.0], [1]), ("i", [1.5], []), ("i", [2, 2.5], [2]), ("i", [float("inf")], []),
    ("d", [1, 2.5], [1, 2]), ("d", [2.501], []), ("s", ["1"], [1]), ("b", [True], [1]),
])
def test_an_in_compares_numbers_whatever_their_kind(column, values, wanted):
    df = pl.DataFrame({"n": [1, 2, 3], "i": [1, 2, None], "f": [1.0, 2.5, None], "d": pl.Series([D("1.00"), D("2.50"), None], dtype=pl.Decimal(10, 2)),
                       "s": ["1", "b", None], "b": [True, False, None]})
    for operator, rows in (("in", wanted), ("not_in", [n for n in (1, 2) if n not in wanted])):
        out = get_operation("filter")(df.lazy(), {"column": column, "operator": operator, "value": values}, OperationContext(None)).collect()
        assert out["n"].to_list() == rows, operator


# ── the engine: 128 bits, the share of memory and of disk ───────────────────
@pytest.fixture
def engine(storage):
    return PolarsEngine(storage, StepCache(storage, redis_client=FakeRedis()))


def test_a_signed_and_an_unsigned_integer_together_are_written_as_every_engine_reads(storage, engine, tmp_path):
    big = 2**63 + 1
    upload_df(storage, pl.DataFrame({"k": [1, 2]}), "datasets/1.parquet")
    upload_df(storage, pl.DataFrame({"k": pl.Series([3, big], dtype=pl.UInt64)}), "datasets/2.parquet")
    ops = [Operation(type="union", params={"right": {"source": {"bucket": BUCKET, "key": "datasets/2.parquet"}}})]
    source = DataSource(bucket=BUCKET, key="datasets/1.parquet")
    engine.run(source, ops, DataSource(bucket=BUCKET, key="out/u.parquet"))
    path = tmp_path / "u.parquet"
    storage.download_file(BUCKET, "out/u.parquet", str(path))
    assert str(pq.read_schema(path).field("k").type) == "decimal128(38, 0)"
    assert sorted(pq.read_table(path)["k"].to_pylist()) == [1, 2, 3, big]
    again = engine.run(source, [*ops, Operation(type="filter", params={"column": "k", "operator": "gt", "value": 2})],
                       DataSource(bucket=BUCKET, key="out/v.parquet"))
    assert again.rows_written == 2  # from the cached step


def test_a_frame_without_128_bits_is_the_same_frame():
    lf = pl.LazyFrame({"a": [1]})
    assert without_128_bits(lf) is lf


@pytest.fixture
def polars_share(monkeypatch, tmp_path):
    """This process's share as the test says it; Polars' settings put back at the end."""
    names = ("POLARS_OOC_SPILL_DIR", "POLARS_OOC_MEMORY_BUDGET_MB", "POLARS_OOC_DISK_BUDGET_MB")
    before = {n: os.environ.get(n) for n in names}
    monkeypatch.setattr(tempfile, "tempdir", str(tmp_path))
    said = {"memory": 400, "disk": None, "processes": 2}
    monkeypatch.setattr(duckdb_budget, "budget", lambda: (said["memory"], 1))
    monkeypatch.setattr(duckdb_budget, "processes", lambda: said["processes"])
    monkeypatch.setattr(duckdb_budget, "spill_mib", lambda: said["disk"])
    yield said
    for n, v in before.items():
        os.environ.pop(n, None) if v is None else os.environ.__setitem__(n, v)
    pl.Config.reload_env_vars()


def test_each_process_holds_its_share_and_spills_in_its_own_folder(polars_share, tmp_path):
    polars_share["disk"] = 512
    polars_budget.apply()
    assert os.environ["POLARS_OOC_MEMORY_BUDGET_MB"] == "300" and os.environ["POLARS_OOC_DISK_BUDGET_MB"] == "512"
    assert os.environ["POLARS_OOC_SPILL_DIR"] == str(tmp_path / "polars") and (tmp_path / "polars").is_dir()
    polars_share["memory"] = 1_000  # the pool made smaller from the panel
    polars_budget.apply()
    assert os.environ["POLARS_OOC_MEMORY_BUDGET_MB"] == "750"


def test_without_a_size_for_tmp_the_processes_share_the_free_space(polars_share, monkeypatch):
    from types import SimpleNamespace

    monkeypatch.setattr(polars_budget.shutil, "disk_usage", lambda _: SimpleNamespace(free=100 * 2**30))
    polars_budget.apply()
    assert int(os.environ["POLARS_OOC_DISK_BUDGET_MB"]) == int(100 * 1024 * 0.9 / 2)


def test_a_share_that_cannot_be_read_never_stops_a_query(polars_share, monkeypatch):
    monkeypatch.setattr(duckdb_budget, "budget", lambda: 1 / 0)
    polars_budget.apply()


def _wide(rows: int) -> pl.DataFrame:
    n = pl.int_range(0, rows, eager=True)
    return pl.DataFrame({"n": n, "a": n.hash(1), "b": n.hash(2), "c": n.hash(3), "d": n.hash(4)})


def test_a_sort_past_its_share_spills_and_gives_the_same_rows(storage, engine, polars_share, tmp_path, monkeypatch):
    seen = []
    real = engine._sink

    def sink(lf, path):
        real(lf, path)
        seen.extend(p for p in (tmp_path / "polars").rglob("*"))

    monkeypatch.setattr(engine, "_sink", sink)
    polars_share.update(memory=20, disk=2_000)
    rows = 1_500_000
    df = _wide(rows)
    upload_df(storage, df, "datasets/3.parquet")
    done = engine.run(DataSource(bucket=BUCKET, key="datasets/3.parquet"), [Operation(type="sort", params={"by": ["a"]})],
                      DataSource(bucket=BUCKET, key="out/s.parquet"))
    assert done.rows_written == rows and seen  # it went to this process's folder
    path = tmp_path / "s.parquet"
    storage.download_file(BUCKET, "out/s.parquet", str(path))
    assert pl.read_parquet(path).equals(df.sort("a"))


def test_a_disk_too_small_is_said_and_not_tried_again_in_memory(storage, engine, polars_share):
    polars_share.update(memory=20, disk=5)
    upload_df(storage, _wide(1_500_000), "datasets/4.parquet")
    with pytest.raises(EngineError, match="more disk space than this process may use"):
        engine.run(DataSource(bucket=BUCKET, key="datasets/4.parquet"), [Operation(type="sort", params={"by": ["a"]})],
                   DataSource(bucket=BUCKET, key="out/t.parquet"))
