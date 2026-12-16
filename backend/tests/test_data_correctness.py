"""The core's DATA CORRECTNESS, with an ORACLE COMPUTED BY HAND, on every engine.

Unlike the parity tests (which compare the engines with each other) here every case
states the EXPECTED result, computed by hand on a small but "nasty" dataset: NULLs
everywhere, strings with apostrophes/quotes/accents/spaces, the empty string other than
NULL, column names with spaces and capitals, decimals (Postgres numeric), integers beyond
2^53, dates and booleans with NULLs.

The reference semantics (= SQL, which is what runs in production):
- comparisons with NULL are false (ne/not_in do NOT keep the NULLs);
- the aggregates ignore NULLs; count/n_unique do not count NULLs; sum/mean/min/max of a
  group all NULL → NULL; sample std/var (n-1), NULL with fewer than 2 values; median =
  linear interpolation (R7);
- sorting: NULL ALWAYS last (asc and desc): a "top N" does not take the NULLs;
- failed casts → NULL (never an error); numbers → integers by truncation; numeric
  strings with spaces around → trimmed;
- join: a NULL key never matches; the missing side → NULL (never a default); a non-key
  column with the same name on the right → suffix `_right`.

DuckDB/chDB run when the packages are installed (they are in the container); the
external ClickHouse when `CLICKHOUSE_TEST_HOST` is set (see test_clickhouse_engine.py).
"""
from __future__ import annotations

import datetime as dt
import decimal
import importlib.util
import math
import os
import statistics

import polars as pl
import pytest

from app.engine.base import DataSource
from app.engine.cache import StepCache
from app.engine.exceptions import EngineError
from app.engine.polars_engine import PolarsEngine
from tests.conftest import BUCKET, upload_df
from tests.fakes import FakeRedis


def _engine(name: str, storage):
    cache = StepCache(storage, redis_client=FakeRedis())
    if name == "polars":
        return PolarsEngine(storage=storage, cache=cache)
    if name == "duckdb":
        from app.engine.duckdb_engine import DuckDBEngine

        return DuckDBEngine(storage=storage, cache=cache)
    if name == "chdb":
        from app.engine.chdb_engine import ChdbEngine

        return ChdbEngine(storage=storage, cache=cache)
    if name == "bigquery":
        # the REAL storage (GCS): BigQuery reads the parquet from the bucket, not from a fake
        from app.engine.bigquery_engine import BigQueryEngine

        return BigQueryEngine(storage=storage)
    if name == "clickhouse":
        from app.core.config import ClickHouseExternalSettings
        from app.engine.clickhouse_engine import ClickHouseEngine

        cfg = ClickHouseExternalSettings(
            host=os.getenv("CLICKHOUSE_TEST_HOST", ""),
            port=int(os.getenv("CLICKHOUSE_TEST_PORT", "8123")),
            username=os.getenv("CLICKHOUSE_TEST_USER", "default"),
            password=os.getenv("CLICKHOUSE_TEST_PASSWORD", ""),
            database=os.getenv("CLICKHOUSE_TEST_DB", "default"),
            transport="push",
        )
        return ClickHouseEngine(storage=storage, cache=cache, cfg=cfg)
    raise AssertionError(name)


ENGINES = [
    "polars",
    pytest.param("duckdb", marks=pytest.mark.skipif(importlib.util.find_spec("duckdb") is None, reason="duckdb assente")),
    pytest.param("chdb", marks=pytest.mark.skipif(importlib.util.find_spec("chdb") is None, reason="chdb assente")),
    pytest.param("clickhouse", marks=pytest.mark.skipif(not os.getenv("CLICKHOUSE_TEST_HOST"), reason="serve CLICKHOUSE_TEST_HOST")),
    # LIVE: BIGQUERY_LIVE=1 with BIGQUERY__* and STORAGE__* (GCS) in the environment and
    # TEST_BUCKET = the real bucket. Cost: a few MB billed per test.
    pytest.param("bigquery", marks=pytest.mark.skipif(not os.getenv("BIGQUERY_LIVE"), reason="serve BIGQUERY_LIVE=1 (credenziali GCP)")),
]

if os.getenv("BIGQUERY_LIVE"):
    # In live mode ALL the engines of this module read from the real storage: the test
    # parquet files are uploaded to the bucket under datasets/ and removed at the end of
    # the session. Run with `-k bigquery` not to pay for the others.
    @pytest.fixture
    def storage():
        from app.utils import StorageService

        svc = StorageService()
        uploaded: list[tuple[str, str]] = []
        real_upload = svc.upload_file

        def tracking_upload(path, bucket, key):
            uploaded.append((bucket, key))
            return real_upload(path, bucket, key)

        svc.upload_file = tracking_upload  # type: ignore[method-assign]
        yield svc
        for bucket, key in uploaded:  # nothing left on the real bucket
            try:
                svc.delete_object(bucket, key)
            except Exception:  # noqa: BLE001
                pass

D = dt.date
BIG = 9007199254740993  # 2^53 + 1: not representable as float64


# ── The "ordini" dataset: 8 rows, 15 columns ──────────────────────────────────────
ORDERS = pl.DataFrame({
    "id": [1, 2, 3, 4, 5, 6, 7, 8],
    "cliente": ["Rossi", "Bianchi", "O'Neil", 'Ac "me"', "Rossi", "Città Srl", "Bianchi", None],
    "Ragione Sociale": ["Rossi S.p.A.", "Bianchi & C.", "O'Neil Ltd", "Acme", "Rossi S.p.A.", "Città Srl", "Bianchi & C.", "Sconosciuto"],
    "canale": ["Negozi", "Online", "Negozi", None, "Ingrosso", "Negozi", "Online", "Negozi"],
    "importo": [100.5, 200.0, None, 50.25, 100.5, -30.0, 0.1, 0.2],
    "qta": [10, 5, 3, None, 10, 1, 2, 4],
    "data": [D(2024, 1, 5), D(2024, 1, 15), D(2024, 2, 1), D(2024, 2, 29), D(2024, 3, 10), None, D(2024, 12, 31), D(2025, 1, 1)],
    "attivo": [True, False, None, True, True, False, True, None],
    "big": [BIG, 1, 2, 3, 4, 5, 6, 7],
    "prezzo": pl.Series(
        [decimal.Decimal(x) if x else None for x in ["12.5000", "3.3333", None, "0.0001", "12.5000", "99999.9999", "1.0000", "2.0000"]],
        dtype=pl.Decimal(10, 4),
    ),
    "note": ["", None, "x", "  spazi  ", "", "y", "z", "w"],
    "num_txt": ["1", "2", "x", "2.7", " 4 ", "", "-5", None],
    "data_txt": ["2024-01-05", "2024-02-30", "x", None, "2025-12-31", "", "05/01/2024", "1999-09-09"],
    "ts": [dt.datetime(2024, 1, 5, 10, 30), dt.datetime(2024, 1, 15, 8, 0), dt.datetime(2024, 2, 1, 23, 59, 59), dt.datetime(2024, 2, 29, 12, 0),
           dt.datetime(2024, 3, 10, 0, 0), None, dt.datetime(2024, 12, 31, 18, 45), dt.datetime(2025, 1, 1, 0, 0, 1)],
    "ts_txt": ["2024-01-05T10:30:00", "2024-01-05 10:30:00", "x", None, "2025-12-31T23:59:59", "", "1999-09-09T00:00:00", "2024-06-30T12:00:00"],
}, schema_overrides={"id": pl.Int64, "qta": pl.Int64, "big": pl.Int64})

COLS = ORDERS.columns

CUSTOMERS = pl.DataFrame({
    "cliente": ["Rossi", "Bianchi", "O'Neil", "Verdi", None],
    "regione": ["Lazio", "Lombardia", "Irlanda", "Veneto", "Nessuna"],
    "canale": ["c1", "c2", "c3", "c4", "c5"],  # same name, NOT a key → `canale_right`
})


@pytest.fixture
def orders(storage):
    return upload_df(storage, ORDERS, "datasets/ordini_corr.parquet")


@pytest.fixture
def customers(storage):
    upload_df(storage, CUSTOMERS, "datasets/clienti_corr.parquet")
    upload_df(storage, CUSTOMERS.rename({"cliente": "nome"}), "datasets/clienti_nome_corr.parquet")
    return {"bucket": BUCKET, "key": "datasets/clienti_corr.parquet"}


# ── Normalizing the results ─────────────────────────────────────────────
def _family(dtype: str) -> str:
    d = dtype.lower()
    if d.startswith(("int", "uint")):
        return "int"
    if d.startswith(("float", "decimal", "double")):
        return "float"
    if d.startswith("datetime"):
        return "datetime"
    if d.startswith("date"):
        return "date"
    if d in ("string", "utf8", "str", "large_string"):
        return "str"
    if d in ("boolean", "bool"):
        return "bool"
    return d


def _norm(v):
    if v is None or isinstance(v, bool):
        return v
    if isinstance(v, float) and math.isnan(v):
        return None
    if isinstance(v, decimal.Decimal):
        return round(float(v), 9)
    if isinstance(v, float):
        return round(v, 9)
    if isinstance(v, int):
        return v
    if isinstance(v, (dt.date, dt.datetime)):
        return v.isoformat()
    return v


def _rows(res, cols=None):
    cols = cols or [c.name for c in res.columns]
    return [{c: _norm(r.get(c)) for c in cols} for r in res.rows]


def _key(row: dict):
    return tuple(("~" if row[c] is None else "", str(row[c])) for c in sorted(row))


def run(name, storage, src, ops, limit=1000):
    return _engine(name, storage).preview(src, ops, limit=limit, use_cache=False)


def check(name, storage, src, ops, expected: list[dict], *, ordered=False, columns=None, limit=1000):
    """Compares the result with the expected rows (a subset of the columns is fine)."""
    res = run(name, storage, src, ops, limit)
    if columns is not None:
        assert [c.name for c in res.columns] == columns, f"[{name}] colonne {[c.name for c in res.columns]}"
    want_cols = list(expected[0].keys()) if expected else [c.name for c in res.columns]
    got = _rows(res, want_cols)
    want = [{c: _norm(r[c]) for c in want_cols} for r in expected]
    if not ordered:
        got, want = sorted(got, key=_key), sorted(want, key=_key)
    assert got == want, f"[{name}]\n got: {got}\nwant: {want}"
    return res


def ids(res) -> list[int]:
    return sorted(r["id"] for r in res.rows)


def filt(column, operator, value=None):
    p = {"column": column, "operator": operator}
    if value is not None:
        p["value"] = value
    return {"type": "filter", "params": p}


# ══════════════════════════════════════════════════════════════════════════════
# Selecting / renaming / "difficult" names
# ══════════════════════════════════════════════════════════════════════════════
@pytest.mark.parametrize("name", ENGINES)
def test_select_reorder_drop_rename_with_hard_names(storage, orders, name):
    res = run(name, storage, orders, [{"type": "select", "params": {"columns": ["Ragione Sociale", "id"]}}])
    assert [c.name for c in res.columns] == ["Ragione Sociale", "id"] and res.row_count == 8
    res = run(name, storage, orders, [{"type": "reorder", "params": {"columns": ["note", "id", "cliente"]}}])
    assert [c.name for c in res.columns][:3] == ["note", "id", "cliente"] and len(res.columns) == 15
    res = run(name, storage, orders, [{"type": "drop", "params": {"columns": ["Ragione Sociale", "prezzo"]}}])
    assert [c.name for c in res.columns] == [c for c in COLS if c not in ("Ragione Sociale", "prezzo")]
    # renamed to a name with spaces, parentheses and a symbol, then a filter on it
    res = check(name, storage, orders, [
        {"type": "rename", "params": {"mapping": {"importo": "Importo (€)"}}},
        filt("Importo (€)", "gt", 100),
    ], [{"id": 1, "Importo (€)": 100.5}, {"id": 2, "Importo (€)": 200.0}, {"id": 5, "Importo (€)": 100.5}])
    assert "importo" not in [c.name for c in res.columns]


@pytest.mark.parametrize("name", ENGINES)
def test_values_survive_untouched(storage, orders, name):
    """No operations: the values come back EXACT (spaces, empty ≠ NULL, big ints, decimals)."""
    res = run(name, storage, orders, [])
    by = {r["id"]: r for r in res.rows}
    assert by[4]["note"] == "  spazi  "
    assert by[1]["note"] == "" and by[2]["note"] is None
    assert by[3]["cliente"] == "O'Neil" and by[4]["cliente"] == 'Ac "me"' and by[6]["cliente"] == "Città Srl"
    assert by[1]["big"] == BIG and isinstance(by[1]["big"], int)
    assert _norm(by[6]["prezzo"]) == 99999.9999 and _norm(by[4]["prezzo"]) == 0.0001
    assert _norm(by[1]["data"]) == "2024-01-05" and by[6]["data"] is None
    # NAIVE datetimes (UTC instants, without a zone): no "+00:00", no epoch
    assert _norm(by[1]["ts"]) == "2024-01-05T10:30:00" and _norm(by[8]["ts"]) == "2025-01-01T00:00:01" and by[6]["ts"] is None
    assert by[1]["attivo"] is True and by[2]["attivo"] is False and by[3]["attivo"] is None
    fam = {c.name: _family(c.dtype) for c in res.columns}
    assert fam["id"] == "int" and fam["importo"] == "float" and fam["data"] == "date"
    assert fam["attivo"] == "bool" and fam["cliente"] == "str" and fam["prezzo"] == "float"
    assert fam["ts"] == "datetime"


# ══════════════════════════════════════════════════════════════════════════════
# Filters
# ══════════════════════════════════════════════════════════════════════════════
FILTER_CASES = {
    "gt_float": (filt("importo", "gt", 100), [1, 2, 5]),
    "ge_float": (filt("importo", "ge", 100.5), [1, 2, 5]),
    "lt_float_negative": (filt("importo", "lt", 0.15), [6, 7]),
    "le_int": (filt("qta", "le", 3), [3, 6, 7]),
    "eq_apostrophe": (filt("cliente", "eq", "O'Neil"), [3]),
    "eq_double_quote": (filt("cliente", "eq", 'Ac "me"'), [4]),
    "eq_accent": (filt("cliente", "eq", "Città Srl"), [6]),
    "eq_empty_string_is_not_null": (filt("note", "eq", ""), [1, 5]),
    "eq_preserves_spaces": (filt("note", "eq", "  spazi  "), [4]),
    "ne_excludes_null": (filt("cliente", "ne", "Rossi"), [2, 3, 4, 6, 7]),
    "in_strings": (filt("canale", "in", ["Negozi", "Online"]), [1, 2, 3, 6, 7, 8]),
    "in_ints": (filt("qta", "in", [10, 2]), [1, 5, 7]),
    "not_in_excludes_null": (filt("canale", "not_in", ["Negozi"]), [2, 5, 7]),
    "between_inclusive": (filt("importo", "between", [0.2, 100.5]), [1, 4, 5, 8]),
    "contains": (filt("cliente", "contains", "os"), [1, 5]),
    "starts_with": (filt("cliente", "starts_with", "Bi"), [2, 7]),
    "ends_with": (filt("cliente", "ends_with", "Srl"), [6]),
    "is_null": (filt("canale", "is_null"), [4]),
    "is_null_not_empty_string": (filt("note", "is_null"), [2]),
    "is_not_null": (filt("importo", "is_not_null"), [1, 2, 4, 5, 6, 7, 8]),
    "date_gt_iso": (filt("data", "gt", "2024-02-29"), [5, 7, 8]),
    "date_between_iso": (filt("data", "between", ["2024-01-15", "2024-03-10"]), [2, 3, 4, 5]),
    "date_eq_iso": (filt("data", "eq", "2024-02-29"), [4]),
    "datetime_gt_iso": (filt("ts", "gt", "2024-02-29T12:00:00"), [5, 7, 8]),
    "datetime_ge_iso_equal_bound": (filt("ts", "ge", "2024-02-29T12:00:00"), [4, 5, 7, 8]),
    "datetime_between_iso": (filt("ts", "between", ["2024-01-15T08:00:00", "2024-03-10T00:00:00"]), [2, 3, 4, 5]),
    "bool_eq_true": (filt("attivo", "eq", True), [1, 4, 5, 7]),
    "bool_eq_false": (filt("attivo", "eq", False), [2, 6]),
    "decimal_gt": (filt("prezzo", "gt", 12), [1, 5, 6]),
    "decimal_eq": (filt("prezzo", "eq", 12.5), [1, 5]),
    "bigint_exact": (filt("big", "eq", BIG), [1]),
    "bigint_exact_neighbour_no_match": (filt("big", "eq", BIG - 1), []),
    "text_on_id_column_with_space": (filt("Ragione Sociale", "starts_with", "Rossi"), [1, 5]),
    # digits on a text column are a code, compared as text (the form sent a number until 2026-10-14)
    "eq_digits_on_text_column": (filt("num_txt", "eq", "2"), [2]),
    "in_digits_on_text_column": (filt("num_txt", "in", ["1", "-5"]), [1, 7]),
}


@pytest.mark.parametrize("case", list(FILTER_CASES))
@pytest.mark.parametrize("name", ENGINES)
def test_filter(storage, orders, name, case):
    op, want = FILTER_CASES[case]
    res = run(name, storage, orders, [op])
    assert ids(res) == want, f"[{name}] {case}"
    assert [c.name for c in res.columns] == COLS  # the filter does not touch the schema


@pytest.mark.parametrize("op", [
    {"type": "filter", "params": {"column": "cliente", "operator": "eq"}},
    {"type": "filter", "params": {"column": "cliente", "operator": "eq", "value": None}},
    {"type": "filter", "params": {"column": "canale", "operator": "in", "value": []}},
    {"type": "filter", "params": {"column": "importo", "operator": "between", "value": [1]}},
], ids=["eq_without_value", "eq_null", "in_empty", "between_one_bound"])
@pytest.mark.parametrize("name", ENGINES)
def test_a_filter_left_without_a_value_is_refused(storage, orders, name, op):
    """Compared with NULL it kept zero rows without a word, and a run published an
    empty datasource: now every engine says what is missing."""
    with pytest.raises(EngineError, match="filter: "):
        run(name, storage, orders, [op])


@pytest.mark.parametrize("name", ENGINES)
def test_a_preview_cuts_only_what_nobody_reads_after_it(storage, orders, name):
    """An sql node may stop at the preview's first rows only as the last operation:
    duckdb cut it anywhere, so what followed (a filter, a group_by) worked on a sample
    and the preview showed wrong totals (found on the Sample RFM flow, 2026-10-14)."""
    sql = {"type": "sql", "params": {"query": "SELECT * FROM self"}}
    assert ids(run(name, storage, orders, [sql, filt("id", "eq", 8)], limit=1)) == [8]
    counted = run(name, storage, orders, [sql, {"type": "group_by", "params": {
        "by": ["attivo"], "aggregations": [{"column": "id", "func": "count", "alias": "n"}]}}], limit=5)
    assert sum(r["n"] for r in counted.rows) == 8
    last = run(name, storage, orders, [filt("id", "gt", 0), sql], limit=2)
    assert last.row_count == 2 and last.truncated


@pytest.mark.parametrize("name", ENGINES)
def test_filter_chain_is_and(storage, orders, name):
    res = run(name, storage, orders, [filt("canale", "eq", "Negozi"), filt("importo", "is_not_null"), filt("qta", "gt", 1)])
    assert ids(res) == [1, 8]


# ══════════════════════════════════════════════════════════════════════════════
# Sorting, limit, top-N: NULLs ALWAYS go last
# ══════════════════════════════════════════════════════════════════════════════
@pytest.mark.parametrize("name", ENGINES)
def test_sort_desc_nulls_last_top_n(storage, orders, name):
    res = run(name, storage, orders, [
        {"type": "sort", "params": {"by": ["importo", "id"], "descending": True}},
        {"type": "limit", "params": {"n": 3}},
    ])
    assert [r["id"] for r in res.rows] == [2, 5, 1]


@pytest.mark.parametrize("name", ENGINES)
def test_sort_asc_nulls_last_bottom_n(storage, orders, name):
    res = run(name, storage, orders, [
        {"type": "sort", "params": {"by": "importo", "descending": False}},
        {"type": "limit", "params": {"n": 2}},
    ])
    assert [r["id"] for r in res.rows] == [6, 7]


@pytest.mark.parametrize("name", ENGINES)
def test_sort_full_order_with_nulls_and_strings(storage, orders, name):
    res = run(name, storage, orders, [{"type": "sort", "params": {"by": "importo", "descending": False}}])
    assert [r["id"] for r in res.rows][-1] == 3  # the NULL closes
    assert [r["id"] for r in res.rows][:3] == [6, 7, 8]
    res = run(name, storage, orders, [{"type": "sort", "params": {"by": "importo", "descending": True}}])
    assert [r["id"] for r in res.rows][-1] == 3 and [r["id"] for r in res.rows][0] == 2
    res = run(name, storage, orders, [{"type": "sort", "params": {"by": "data", "descending": True}}])
    assert [r["id"] for r in res.rows][:2] == [8, 7] and [r["id"] for r in res.rows][-1] == 6


@pytest.mark.parametrize("name", ENGINES)
def test_limit(storage, orders, name):
    assert run(name, storage, orders, [{"type": "limit", "params": {"n": 3}}]).row_count == 3
    assert run(name, storage, orders, [{"type": "limit", "params": {"n": 100}}]).row_count == 8


# ══════════════════════════════════════════════════════════════════════════════
# Unique / null handling
# ══════════════════════════════════════════════════════════════════════════════
@pytest.mark.parametrize("name", ENGINES)
def test_unique_subset_keeps_null_group(storage, orders, name):
    res = run(name, storage, orders, [{"type": "unique", "params": {"subset": ["cliente"]}}])
    assert sorted((r["cliente"] or "") for r in res.rows) == sorted(["Rossi", "Bianchi", "O'Neil", 'Ac "me"', "Città Srl", ""])
    assert [c.name for c in res.columns] == COLS


@pytest.mark.parametrize("name", ENGINES)
def test_unique_full_rows(storage, orders, name):
    res = run(name, storage, orders, [
        {"type": "select", "params": {"columns": ["cliente", "canale"]}},
        {"type": "unique", "params": {}},
    ])
    assert res.row_count == 7  # (Bianchi, Online) appears twice


@pytest.mark.parametrize("name", ENGINES)
def test_fill_null_and_drop_nulls(storage, orders, name):
    res = run(name, storage, orders, [{"type": "fill_null", "params": {"columns": {"importo": 0, "canale": "n/d"}}}])
    by = {r["id"]: r for r in res.rows}
    assert _norm(by[3]["importo"]) == 0.0 and by[4]["canale"] == "n/d"
    assert by[1]["canale"] == "Negozi" and _norm(by[1]["importo"]) == 100.5
    fam = {c.name: _family(c.dtype) for c in res.columns}
    assert fam["importo"] == "float" and fam["canale"] == "str"

    res = run(name, storage, orders, [{"type": "drop_nulls", "params": {"subset": ["importo", "qta"]}}])
    assert ids(res) == [1, 2, 5, 6, 7, 8]
    res = run(name, storage, orders, [{"type": "drop_nulls", "params": {}}])
    assert ids(res) == [1, 5, 7]


# ══════════════════════════════════════════════════════════════════════════════
# Aggregazione
# ══════════════════════════════════════════════════════════════════════════════
def _agg(col, func, alias):
    return {"column": col, "func": func, "alias": alias}


@pytest.mark.parametrize("name", ENGINES)
def test_group_by_basic_aggregates(storage, orders, name):
    ops = [{"type": "group_by", "params": {"by": ["canale"], "aggregations": [
        _agg("importo", "sum", "somma"), _agg("importo", "count", "n_importi"), _agg("importo", "mean", "media"),
        _agg("qta", "min", "qmin"), _agg("qta", "max", "qmax"), _agg("cliente", "n_unique", "n_clienti"),
        _agg("id", "count", "n"),
    ]}}]
    res = check(name, storage, orders, ops, [
        {"canale": "Negozi", "somma": 70.7, "n_importi": 3, "media": 70.7 / 3, "qmin": 1, "qmax": 10, "n_clienti": 3, "n": 4},
        {"canale": "Online", "somma": 200.1, "n_importi": 2, "media": 100.05, "qmin": 2, "qmax": 5, "n_clienti": 1, "n": 2},
        {"canale": "Ingrosso", "somma": 100.5, "n_importi": 1, "media": 100.5, "qmin": 10, "qmax": 10, "n_clienti": 1, "n": 1},
        {"canale": None, "somma": 50.25, "n_importi": 1, "media": 50.25, "qmin": None, "qmax": None, "n_clienti": 1, "n": 1},
    ], columns=["canale", "somma", "n_importi", "media", "qmin", "qmax", "n_clienti", "n"])
    fam = {c.name: _family(c.dtype) for c in res.columns}
    assert fam["somma"] == "float" and fam["n_importi"] == "int" and fam["n"] == "int" and fam["n_clienti"] == "int"
    assert fam["qmin"] == "int" and fam["qmax"] == "int"


@pytest.mark.parametrize("name", ENGINES)
def test_group_by_datetime_min_max(storage, orders, name):
    T = dt.datetime
    ops = [{"type": "group_by", "params": {"by": ["canale"], "aggregations": [_agg("ts", "min", "primo"), _agg("ts", "max", "ultimo"), _agg("data", "max", "gg")]}}]
    res = check(name, storage, orders, ops, [
        {"canale": "Negozi", "primo": T(2024, 1, 5, 10, 30), "ultimo": T(2025, 1, 1, 0, 0, 1), "gg": D(2025, 1, 1)},
        {"canale": "Online", "primo": T(2024, 1, 15, 8, 0), "ultimo": T(2024, 12, 31, 18, 45), "gg": D(2024, 12, 31)},
        {"canale": "Ingrosso", "primo": T(2024, 3, 10), "ultimo": T(2024, 3, 10), "gg": D(2024, 3, 10)},
        {"canale": None, "primo": T(2024, 2, 29, 12), "ultimo": T(2024, 2, 29, 12), "gg": D(2024, 2, 29)},
    ])
    fam = {c.name: _family(c.dtype) for c in res.columns}
    assert fam["primo"] == "datetime" and fam["gg"] == "date"


# ── Sums of integers at the edge of 64 bits ─────────────────────────────────────
# Every engine refuses a sum of integers that goes beyond a 64-bit integer, naming the column:
# DuckDB always did, ClickHouse and Polars wrapped round to the other sign in silence
# (2^63 - 1 + 1 gave -2^63, a total of sales turned negative).
I64_MAX = 2**63 - 1
EDGE = pl.DataFrame({
    "k": ["a", "a", "b", "b", "c", "d"],
    "v": [I64_MAX - 10, 10, -I64_MAX, -1, None, 7],
    "u": [2**62, 2**62 - 1, 1, 2, None, 3],
}, schema_overrides={"v": pl.Int64, "u": pl.UInt64})


@pytest.fixture
def edge(storage):
    return upload_df(storage, EDGE, "datasets/edge_sums.parquet")


def _overflow(name, storage, src, ops, column):
    # BigQuery refuses with its own words («Integer overflow»): what matters is the refusal
    match = None if name == "bigquery" else f"the sum of «{column}» goes beyond what a 64-bit integer holds"
    with pytest.raises(EngineError, match=match):
        run(name, storage, src, ops)


@pytest.mark.parametrize("name", ENGINES)
def test_a_sum_up_to_the_edge_of_64_bits_is_exact(storage, edge, name):
    """Right at the edge, both ways, the sum is exact and an Int64; a group of only NULLs is
    NULL; a UInt64 column sums to an Int64 as on DuckDB (ClickHouse kept UInt64)."""
    ops = [{"type": "group_by", "params": {"by": ["k"], "aggregations": [_agg("v", "sum", "sv"), _agg("u", "sum", "su")]}}]
    res = check(name, storage, edge, ops, [
        {"k": "a", "sv": I64_MAX, "su": I64_MAX},
        {"k": "b", "sv": -I64_MAX - 1, "su": 3},
        {"k": "c", "sv": None, "su": None},
        {"k": "d", "sv": 7, "su": 3},
    ])
    fam = {c.name: _family(c.dtype) for c in res.columns}
    assert fam["sv"] == "int" and fam["su"] == "int"
    assert {c.name: c.dtype.lower() for c in res.columns}["su"] in ("int64", "bigint", "integer"), res.columns


@pytest.mark.parametrize("name", ENGINES)
@pytest.mark.parametrize("extra", [1, -2], ids=["above", "below"])
def test_a_sum_beyond_64_bits_is_refused_naming_the_column(storage, storage_edge_rows, name, extra):
    src = storage_edge_rows(extra)
    ops = [{"type": "group_by", "params": {"by": ["k"], "aggregations": [_agg("v", "sum", "total")]}}]
    _overflow(name, storage, src, ops, "v")


@pytest.mark.parametrize("name", ENGINES)
@pytest.mark.parametrize("on", [None, ["k"]], ids=["rows-only", "with-columns"])
def test_a_pivot_sum_beyond_64_bits_is_refused_naming_the_column(storage, storage_edge_rows, name, on):
    src = storage_edge_rows(1)
    params = {"index": ["g"], "values": "v", "func": "sum"}
    if on:
        params["on"] = on
    _overflow(name, storage, src, [{"type": "pivot", "params": params}], "v")


@pytest.fixture
def storage_edge_rows(storage):
    """A table whose group «a» sums to 2^63 - 1 plus `extra`: beyond the edge when extra is 1
    (above) or when the base is negative and extra -2 (below)."""
    def make(extra: int):
        base = I64_MAX if extra > 0 else -I64_MAX
        df = pl.DataFrame({"g": ["x", "x", "y"], "k": ["a", "a", "b"], "v": [base, extra, 1]},
                          schema_overrides={"v": pl.Int64})
        return upload_df(storage, df, f"datasets/edge_rows_{'up' if extra > 0 else 'down'}.parquet")
    return make


def _arg(col, func, by, alias):
    return {"column": col, "func": func, "by": by, "alias": alias}


@pytest.mark.parametrize("name", ENGINES)
def test_group_by_value_at_the_largest_or_smallest(storage, orders, name):
    """arg_max/arg_min: the value of the column on the row where `by` is the largest/smallest. A row whose
    value or whose `by` is NULL is not a candidate; a group with no candidate gives NULL; the type is the column's."""
    ops = [{"type": "group_by", "params": {"by": ["canale"], "aggregations": [
        _arg("importo", "arg_max", "data", "ultimo"), _arg("importo", "arg_min", "data", "primo"),
        _arg("cliente", "arg_max", "id", "chi"), _arg("data", "arg_max", "qta", "d_qta"),
    ]}}]
    # Negozi: ids 1,3,6,8 -> importo 100.5@5 jan 2024, NULL@1 feb (no candidate), -30@NULL date (no candidate), 0.2@1 jan 2025;
    # the last client of Negozi with a value is id 6's (id 8 has none)
    # Online: 200.0@15 gen 2024, 0.1@31 dic 2024. Ingrosso: 100.5@10 mar. NULL: 50.25@29 feb
    res = check(name, storage, orders, ops, [
        {"canale": "Negozi", "ultimo": 0.2, "primo": 100.5, "chi": "Città Srl", "d_qta": D(2024, 1, 5)},
        {"canale": "Online", "ultimo": 0.1, "primo": 200.0, "chi": "Bianchi", "d_qta": D(2024, 1, 15)},
        {"canale": "Ingrosso", "ultimo": 100.5, "primo": 100.5, "chi": "Rossi", "d_qta": D(2024, 3, 10)},
        {"canale": None, "ultimo": 50.25, "primo": 50.25, "chi": 'Ac "me"', "d_qta": None},
    ])
    fam = {c.name: _family(c.dtype) for c in res.columns}
    assert fam["ultimo"] == "float" and fam["chi"] == "str" and fam["d_qta"] == "date"


@pytest.mark.parametrize("name", ENGINES)
def test_group_by_value_at_the_largest_on_an_empty_input_and_a_missing_by(storage, orders, name):
    ops = [{"type": "filter", "params": {"column": "id", "operator": "gt", "value": 100}},
           {"type": "group_by", "params": {"by": ["canale"], "aggregations": [_arg("importo", "arg_max", "data", "u")]}}]
    check(name, storage, orders, ops, [], columns=["canale", "u"])
    bad = [{"type": "group_by", "params": {"by": ["canale"], "aggregations": [{"column": "importo", "func": "arg_max", "alias": "u"}]}}]
    with pytest.raises(EngineError, match="needs"):
        run(name, storage, orders, bad)


@pytest.mark.parametrize("name", ENGINES)
def test_group_by_all_null_group_is_null(storage, orders, name):
    ops = [{"type": "group_by", "params": {"by": ["cliente"], "aggregations": [
        _agg("importo", "sum", "somma"), _agg("importo", "mean", "media"), _agg("importo", "max", "mx"), _agg("importo", "count", "n"),
    ]}}]
    check(name, storage, orders, ops, [
        {"cliente": "Rossi", "somma": 201.0, "media": 100.5, "mx": 100.5, "n": 2},
        {"cliente": "Bianchi", "somma": 200.1, "media": 100.05, "mx": 200.0, "n": 2},
        {"cliente": "O'Neil", "somma": None, "media": None, "mx": None, "n": 0},
        {"cliente": 'Ac "me"', "somma": 50.25, "media": 50.25, "mx": 50.25, "n": 1},
        {"cliente": "Città Srl", "somma": -30.0, "media": -30.0, "mx": -30.0, "n": 1},
        {"cliente": None, "somma": 0.2, "media": 0.2, "mx": 0.2, "n": 1},
    ])


@pytest.mark.parametrize("name", ENGINES)
def test_group_by_std_var_median(storage, orders, name):
    ops = [{"type": "group_by", "params": {"by": ["canale"], "aggregations": [
        _agg("importo", "std", "sd"), _agg("importo", "var", "vr"), _agg("importo", "median", "med"),
    ]}}]
    negozi = [100.5, -30.0, 0.2]
    online = [200.0, 0.1]
    check(name, storage, orders, ops, [
        {"canale": "Negozi", "sd": statistics.stdev(negozi), "vr": statistics.variance(negozi), "med": 0.2},
        {"canale": "Online", "sd": statistics.stdev(online), "vr": statistics.variance(online), "med": 100.05},
        {"canale": "Ingrosso", "sd": None, "vr": None, "med": 100.5},  # one value only: sample std/var undefined
        {"canale": None, "sd": None, "vr": None, "med": 50.25},
    ])


@pytest.mark.parametrize("name", ENGINES)
def test_std_var_of_one_value_are_null_not_nan(storage, orders, name):
    """Sample std/var of a single value: NULL on ALL the engines. ClickHouse gave NaN
    (`stddevSamp` of one value), which «fill the NULLs» downstream does not replace; `check`
    normalizes NaN to None, so here the RAW value is looked at (the user's decision,
    2026-10-10: «just make it null»). In the pivot too."""
    ops = [{"type": "group_by", "params": {"by": ["canale"], "aggregations": [_agg("importo", "std", "sd"), _agg("importo", "var", "vr")]}}]
    res = run(name, storage, orders, ops)
    detail = next(r for r in res.rows if r.get("canale") == "Ingrosso")
    assert detail["sd"] is None and detail["vr"] is None, f"[{name}] {detail}"
    piv = [{"type": "pivot", "params": {"index": ["canale"], "on": ["attivo"], "values": "importo", "func": "std"}}]
    res = run(name, storage, orders, piv)
    raw_values = [v for r in res.rows for k, v in r.items() if k != "canale"]
    assert not any(isinstance(v, float) and math.isnan(v) for v in raw_values), f"[{name}] {res.rows}"


@pytest.mark.parametrize("name", ENGINES)
def test_group_by_multiple_keys_with_nulls(storage, orders, name):
    ops = [{"type": "group_by", "params": {"by": ["canale", "attivo"], "aggregations": [_agg("id", "count", "n")]}}]
    check(name, storage, orders, ops, [
        {"canale": "Negozi", "attivo": True, "n": 1},
        {"canale": "Negozi", "attivo": None, "n": 2},
        {"canale": "Negozi", "attivo": False, "n": 1},
        {"canale": "Online", "attivo": False, "n": 1},
        {"canale": "Online", "attivo": True, "n": 1},
        {"canale": None, "attivo": True, "n": 1},
        {"canale": "Ingrosso", "attivo": True, "n": 1},
    ])


@pytest.mark.parametrize("name", ENGINES)
def test_group_by_decimal_and_bigint(storage, orders, name):
    ops = [{"type": "group_by", "params": {"by": ["canale"], "aggregations": [
        _agg("prezzo", "sum", "p"), _agg("big", "sum", "b"), _agg("big", "max", "bm"),
    ]}}]
    res = check(name, storage, orders, ops, [
        {"canale": "Negozi", "p": 100014.4999, "b": BIG + 2 + 5 + 7, "bm": BIG},
        {"canale": "Online", "p": 4.3333, "b": 1 + 6, "bm": 6},
        {"canale": "Ingrosso", "p": 12.5, "b": 4, "bm": 4},
        {"canale": None, "p": 0.0001, "b": 3, "bm": 3},
    ])
    by = {r["canale"]: r for r in res.rows}
    assert isinstance(by["Negozi"]["b"], int) and by["Negozi"]["b"] == BIG + 14  # exact, not float


@pytest.mark.parametrize("name", ENGINES)
def test_group_by_on_empty_input(storage, orders, name):
    res = run(name, storage, orders, [
        filt("id", "eq", 999),
        {"type": "group_by", "params": {"by": ["canale"], "aggregations": [_agg("importo", "sum", "s")]}},
    ])
    assert res.row_count == 0 and [c.name for c in res.columns] == ["canale", "s"]


# ══════════════════════════════════════════════════════════════════════════════
# Join / union
# ══════════════════════════════════════════════════════════════════════════════
def _join(how, customers, **kw):
    params = {"right": {"source": customers}, "how": how}
    params.update(kw or {"on": ["cliente"]})
    return {"type": "join", "params": params}


@pytest.mark.parametrize("name", ENGINES)
def test_sql_reads_the_tables_it_brings(storage, orders, customers, name):
    """A SQL script on the catalog: the operation brings each datasource as a named table,
    the source among them, and the query joins them by name."""
    tables = {"ds_1": {"source": {"bucket": orders.bucket, "key": orders.key}}, "ds_2": {"source": customers}}
    query = ("SELECT o.id, c.regione FROM ds_1 AS o JOIN ds_2 AS c ON o.cliente = c.cliente "
             "WHERE o.importo > 50")
    check(name, storage, orders, [{"type": "sql", "params": {"query": query, "tables": tables}}],
          [{"id": 1, "regione": "Lazio"}, {"id": 2, "regione": "Lombardia"}, {"id": 5, "regione": "Lazio"}])


@pytest.mark.parametrize("name", ENGINES)
def test_sql_cannot_read_a_table_it_was_not_given(storage, orders, customers, name):
    tables = {"ds_2": {"source": customers}}
    with pytest.raises(Exception):
        run(name, storage, orders, [{"type": "sql", "params": {"query": "SELECT * FROM ds_3", "tables": tables}}])


@pytest.mark.parametrize("name", ENGINES)
def test_join_inner_null_key_never_matches_and_collision_suffix(storage, orders, customers, name):
    res = check(name, storage, orders, [_join("inner", customers)], [
        {"id": 1, "cliente": "Rossi", "regione": "Lazio", "canale": "Negozi", "canale_right": "c1"},
        {"id": 2, "cliente": "Bianchi", "regione": "Lombardia", "canale": "Online", "canale_right": "c2"},
        {"id": 3, "cliente": "O'Neil", "regione": "Irlanda", "canale": "Negozi", "canale_right": "c3"},
        {"id": 5, "cliente": "Rossi", "regione": "Lazio", "canale": "Ingrosso", "canale_right": "c1"},
        {"id": 7, "cliente": "Bianchi", "regione": "Lombardia", "canale": "Online", "canale_right": "c2"},
    ])
    assert [c.name for c in res.columns] == COLS + ["regione", "canale_right"]


@pytest.mark.parametrize("name", ENGINES)
def test_join_left_missing_side_is_null(storage, orders, customers, name):
    res = check(name, storage, orders, [_join("left", customers)], [
        {"id": 1, "regione": "Lazio", "canale_right": "c1"},
        {"id": 2, "regione": "Lombardia", "canale_right": "c2"},
        {"id": 3, "regione": "Irlanda", "canale_right": "c3"},
        {"id": 4, "regione": None, "canale_right": None},
        {"id": 5, "regione": "Lazio", "canale_right": "c1"},
        {"id": 6, "regione": None, "canale_right": None},
        {"id": 7, "regione": "Lombardia", "canale_right": "c2"},
        {"id": 8, "regione": None, "canale_right": None},
    ])
    assert [c.name for c in res.columns] == COLS + ["regione", "canale_right"]
    by = {r["id"]: r for r in res.rows}
    assert by[8]["cliente"] is None and by[4]["importo"] == 50.25  # the left's columns stay untouched


@pytest.mark.parametrize("name", ENGINES)
def test_join_semi_anti_keep_only_left_columns(storage, orders, customers, name):
    res = run(name, storage, orders, [_join("semi", customers)])
    assert ids(res) == [1, 2, 3, 5, 7] and [c.name for c in res.columns] == COLS
    res = run(name, storage, orders, [_join("anti", customers)])
    assert ids(res) == [4, 6, 8] and [c.name for c in res.columns] == COLS


@pytest.mark.parametrize("name", ENGINES)
def test_join_full_and_right(storage, orders, customers, name):
    res = run(name, storage, orders, [_join("full", customers)])
    assert res.row_count == 10
    regions = sorted((r["regione"] or "") for r in res.rows)
    assert regions == sorted(["Lazio", "Lazio", "Lombardia", "Lombardia", "Irlanda", "Veneto", "Nessuna", "", "", ""])
    # right-only rows: the left's columns are NULL, the key is ONE column, filled
    only_right = [r for r in res.rows if r.get("id") is None]
    assert len(only_right) == 2
    assert sorted((r["cliente"] or "") for r in only_right) == ["", "Verdi"]
    assert "cliente_right" not in [c.name for c in res.columns]

    res = run(name, storage, orders, [_join("right", customers)])
    assert res.row_count == 7 and [c.name for c in res.columns] == COLS + ["regione", "canale_right"]
    assert sorted((r["regione"] or "") for r in res.rows) == sorted(["Lazio", "Lazio", "Lombardia", "Lombardia", "Irlanda", "Veneto", "Nessuna"])
    assert sorted(r["id"] for r in res.rows if r["id"] is not None) == [1, 2, 3, 5, 7]
    # the key is filled in the right-only rows too (Verdi); the right's NULL stays NULL
    assert sorted((r["cliente"] or "") for r in res.rows if r["id"] is None) == ["", "Verdi"]


@pytest.mark.parametrize("name", ENGINES)
def test_join_different_key_names(storage, orders, customers, name):
    right = {"bucket": BUCKET, "key": "datasets/clienti_nome_corr.parquet"}
    res = check(name, storage, orders, [_join("inner", right, left_on=["cliente"], right_on=["nome"])], [
        {"id": 1, "regione": "Lazio"}, {"id": 2, "regione": "Lombardia"}, {"id": 3, "regione": "Irlanda"},
        {"id": 5, "regione": "Lazio"}, {"id": 7, "regione": "Lombardia"},
    ])
    cols = [c.name for c in res.columns]
    # different names: BOTH keys stay (as SQL ON), plus the right's others
    assert cols == COLS + ["nome", "regione", "canale_right"]
    res = run(name, storage, orders, [_join("left", right, left_on=["cliente"], right_on=["nome"])])
    assert res.row_count == 8 and sum(1 for r in res.rows if r["regione"] is None) == 3


@pytest.mark.parametrize("name", ENGINES)
def test_join_duplicates_multiply_rows(storage, orders, customers, name):
    # the right with a duplicate key (Rossi ×2) → every Rossi on the left comes out twice
    dup = pl.DataFrame({"cliente": ["Rossi", "Rossi", "Bianchi"], "tag": ["a", "b", "c"]})
    upload_df(storage, dup, "datasets/dup_corr.parquet")
    right = {"bucket": BUCKET, "key": "datasets/dup_corr.parquet"}
    res = run(name, storage, orders, [_join("inner", right)])
    assert sorted((r["id"], r["tag"]) for r in res.rows) == [(1, "a"), (1, "b"), (2, "c"), (5, "a"), (5, "b"), (7, "c")]
    res = run(name, storage, orders, [_join("left", right)])
    assert res.row_count == 8 + 2  # 1 and 5 double


# The same key, two integer types (an Int32 from one database, a UInt32 from another): the
# server casts both sides to a common type, and ClickHouse before 25.3 then names the column
# `l.k` instead of `k`. Whatever came after could not find it, or wrote it under that name.
_TWO_INTEGER_TYPES = [(pl.Int32, pl.UInt32), (pl.UInt32, pl.Int32), (pl.Int32, pl.Int64), (pl.UInt8, pl.Int32)]


def _two_typed_sides(storage, left_type, right_type):
    left = upload_df(storage, pl.DataFrame({"k": pl.Series([1, 2, 3, None], dtype=left_type), "v": [10, 20, 30, 40]}),
                     "datasets/typed_left_corr.parquet")
    upload_df(storage, pl.DataFrame({"k": pl.Series([1, 2, 4], dtype=right_type), "n": ["a", "b", "d"]}),
              "datasets/typed_right_corr.parquet")
    return left, {"bucket": BUCKET, "key": "datasets/typed_right_corr.parquet"}


@pytest.mark.parametrize("types", _TWO_INTEGER_TYPES, ids=lambda t: f"{t[0]}-{t[1]}")
@pytest.mark.parametrize("how,expected", [
    ("inner", [(1, 10, "a"), (2, 20, "b")]),
    ("left", [(1, 10, "a"), (2, 20, "b"), (3, 30, None), (None, 40, None)]),
    ("right", [(1, 10, "a"), (2, 20, "b"), (4, None, "d")]),
    ("full", [(1, 10, "a"), (2, 20, "b"), (3, 30, None), (4, None, "d"), (None, 40, None)]),
], ids=lambda v: v if isinstance(v, str) else "")
@pytest.mark.parametrize("name", ENGINES)
def test_a_join_key_of_two_integer_types_keeps_its_name(storage, name, how, expected, types):
    left, right = _two_typed_sides(storage, *types)
    check(name, storage, left, [_join(how, right, on=["k"])],
          [dict(zip(("k", "v", "n"), row)) for row in expected], columns=["k", "v", "n"])


@pytest.mark.parametrize("how,keys", [("semi", [1, 2]), ("anti", [3, None])])
@pytest.mark.parametrize("name", ENGINES)
def test_a_semi_or_anti_join_on_two_integer_types_keeps_the_left_columns(storage, name, how, keys):
    left, right = _two_typed_sides(storage, pl.Int32, pl.UInt32)
    res = run(name, storage, left, [_join(how, right, on=["k"])])
    assert [c.name for c in res.columns] == ["k", "v"]
    assert sorted((r["k"] for r in res.rows), key=str) == sorted(keys, key=str)


@pytest.mark.parametrize("after", [
    {"type": "select", "params": {"columns": ["k", "v"]}},
    {"type": "sort", "params": {"by": "k"}},
    {"type": "rename", "params": {"mapping": {"k": "chiave"}}},
    {"type": "sql", "params": {"query": "SELECT *, v * 2 AS doppio FROM self"}},
    {"type": "group_by", "params": {"by": ["k"], "aggregations": [{"column": "v", "func": "sum", "alias": "v"}]}},
], ids=lambda op: op["type"])
@pytest.mark.parametrize("name", ENGINES)
def test_what_follows_a_join_on_two_integer_types_finds_the_key(storage, name, after):
    left, right = _two_typed_sides(storage, pl.Int32, pl.UInt32)
    res = run(name, storage, left, [_join("inner", right, on=["k"]), after])
    key = "chiave" if after["type"] == "rename" else "k"
    assert sorted(_norm(r[key]) for r in res.rows) == [1, 2]
    assert "l.k" not in [c.name for c in res.columns]


@pytest.mark.parametrize("name", ENGINES)
def test_what_follows_a_full_join_on_two_integer_types_reads_the_right_values(storage, name):
    """Polars said the key of such a join was still the left's type while its column was a
    wider one: a sort or a group_by failed, and a pivot gave back made up rows and columns."""
    left, right = _two_typed_sides(storage, pl.Int32, pl.UInt32)
    join = _join("full", right, on=["k"])
    every_key = [1, 2, 3, 4, None]
    assert [r["k"] for r in run(name, storage, left, [join, {"type": "sort", "params": {"by": "k"}}]).rows] == every_key
    grouped = run(name, storage, left, [join, {"type": "group_by", "params": {"by": ["k"], "aggregations": [{"column": "v", "func": "sum", "alias": "v"}]}}])
    assert sorted(((r["k"], r["v"]) for r in grouped.rows), key=str) == [(1, 10), (2, 20), (3, 30), (4, None), (None, 40)]
    pivoted = run(name, storage, left, [join, {"type": "filter", "params": {"column": "k", "operator": "le", "value": 2}},
                                        {"type": "pivot", "params": {"index": ["k"], "on": ["n"], "values": "v", "func": "sum"}}])
    assert [c.name for c in pivoted.columns] == ["k", "a", "b"]
    assert sorted((r["k"], r["a"], r["b"]) for r in pivoted.rows) == [(1, 10, None), (2, None, 20)]
    full_pivot = run(name, storage, left, [join, {"type": "pivot", "params": {"index": ["k"], "on": ["n"], "values": "v", "func": "sum"}}])
    assert [c.name for c in full_pivot.columns] == ["k", "a", "b", "d", "null"]


@pytest.mark.parametrize("name", ENGINES[:2])  # ClickHouse refuses a USING key of Int64 and UInt64
def test_a_full_join_keeps_a_key_too_wide_for_a_signed_integer(storage, name):
    big = 2**63 + 5
    left = upload_df(storage, pl.DataFrame({"k": pl.Series([1, -1], dtype=pl.Int64), "v": [10, 20]}), "datasets/wide_left_corr.parquet")
    upload_df(storage, pl.DataFrame({"k": pl.Series([1, big], dtype=pl.UInt64), "n": ["a", "b"]}), "datasets/wide_right_corr.parquet")
    res = run(name, storage, left, [_join("full", {"bucket": BUCKET, "key": "datasets/wide_right_corr.parquet"}, on=["k"])])
    assert sorted((int(r["k"]), r["v"], r["n"]) for r in res.rows) == [(-1, 20, None), (1, 10, "a"), (big, None, "b")]
    written = _engine(name, storage).run(left, [_join("full", {"bucket": BUCKET, "key": "datasets/wide_right_corr.parquet"}, on=["k"])],
                                         DataSource(bucket=BUCKET, key="out/wide_corr.parquet"))
    assert written.rows_written == 3


@pytest.mark.parametrize("name", ENGINES)
def test_customer_segments_on_a_key_of_two_integer_types(storage, name):
    """The «Customer Segments by Region» flow of the sample data, in small: an aggregate by
    customer, joined to a registry whose `id` becomes the key, a segment written in SQL with
    `SELECT *`, an aggregate counting the customers, a pivot. On ClickHouse 24.8 the count
    failed with «Unknown expression identifier cliente_id»."""
    lines = upload_df(storage, pl.DataFrame({"cliente_id": pl.Series([1, 1, 1, 2, 3], dtype=pl.Int32), "importo": [10.0, 20.0, 5.0, 40.0, 7.5]}),
                      "datasets/rfm_lines_corr.parquet")
    upload_df(storage, pl.DataFrame({"id": pl.Series([1, 2, 3], dtype=pl.UInt32), "regione": ["Nord", "Nord", "Sud"]}),
              "datasets/rfm_customers_corr.parquet")
    registry = {"source": {"bucket": BUCKET, "key": "datasets/rfm_customers_corr.parquet"},
                "operations": [{"type": "rename", "params": {"mapping": {"id": "cliente_id"}}}]}
    res = run(name, storage, lines, [
        {"type": "group_by", "params": {"by": ["cliente_id"], "aggregations": [
            {"column": "importo", "func": "sum", "alias": "valore"}, {"column": "importo", "func": "count", "alias": "ordini"}]}},
        {"type": "join", "params": {"how": "inner", "on": ["cliente_id"], "right": registry}},
        {"type": "sql", "params": {"query": "SELECT *, CASE WHEN ordini >= 2 THEN 'Loyal' ELSE 'At risk' END AS segmento FROM self"}},
        {"type": "group_by", "params": {"by": ["regione", "segmento"], "aggregations": [
            {"column": "valore", "func": "sum", "alias": "valore"}, {"column": "cliente_id", "func": "n_unique", "alias": "clienti"}]}},
    ])
    assert sorted((r["regione"], r["segmento"], _norm(r["valore"]), r["clienti"]) for r in res.rows) == [
        ("Nord", "At risk", 40.0, 1), ("Nord", "Loyal", 35.0, 1), ("Sud", "At risk", 7.5, 1)]


@pytest.mark.parametrize("name", ENGINES)
def test_union_relaxed_and_strict(storage, orders, customers, name):
    res = run(name, storage, orders, [{"type": "union", "params": {"right": {"source": customers}, "strategy": "relaxed"}}])
    assert [c.name for c in res.columns] == COLS + ["regione"]
    assert res.row_count == 13
    assert sum(1 for r in res.rows if r["id"] is None) == 5 and sum(1 for r in res.rows if r["regione"] is None) == 8
    assert sorted((r["canale"] or "") for r in res.rows if r["id"] is None) == ["c1", "c2", "c3", "c4", "c5"]
    # strict: the same schema (the source with itself, filtered on the right)
    res = run(name, storage, orders, [{"type": "union", "params": {
        "right": {"source": {"bucket": BUCKET, "key": "datasets/ordini_corr.parquet"}, "operations": [filt("id", "le", 2)]},
        "strategy": "strict",
    }}])
    assert [c.name for c in res.columns] == COLS and res.row_count == 10
    assert sorted(r["id"] for r in res.rows) == [1, 1, 2, 2, 3, 4, 5, 6, 7, 8]


# ══════════════════════════════════════════════════════════════════════════════
# Computed columns
# ══════════════════════════════════════════════════════════════════════════════
@pytest.mark.parametrize("name", ENGINES)
def test_compute_arithmetic_null_propagation_and_case(storage, orders, name):
    ops = [{"type": "compute", "params": {"columns": [
        {"name": "totale", "expr": "importo * qta"},
        {"name": "quarto", "expr": "importo / 4"},
        {"name": "fascia", "expr": "CASE WHEN importo > 100 THEN 'alto' ELSE 'basso' END"},
        {"name": "meta", "expr": "qta / 4"},
        {"name": "resto", "expr": "qta % 3"},
        {"name": "big1", "expr": "big + 1"},
        {"name": "doppio_totale", "expr": "totale * 2"},  # uses the column defined above
    ]}}]
    res = check(name, storage, orders, ops, [
        {"id": 1, "totale": 1005.0, "quarto": 25.125, "fascia": "alto", "meta": 2.5, "resto": 1, "big1": BIG + 1, "doppio_totale": 2010.0},
        {"id": 2, "totale": 1000.0, "quarto": 50.0, "fascia": "alto", "meta": 1.25, "resto": 2, "big1": 2, "doppio_totale": 2000.0},
        {"id": 3, "totale": None, "quarto": None, "fascia": "basso", "meta": 0.75, "resto": 0, "big1": 3, "doppio_totale": None},
        {"id": 4, "totale": None, "quarto": 12.5625, "fascia": "basso", "meta": None, "resto": None, "big1": 4, "doppio_totale": None},
        {"id": 5, "totale": 1005.0, "quarto": 25.125, "fascia": "alto", "meta": 2.5, "resto": 1, "big1": 5, "doppio_totale": 2010.0},
        {"id": 6, "totale": -30.0, "quarto": -7.5, "fascia": "basso", "meta": 0.25, "resto": 1, "big1": 6, "doppio_totale": -60.0},
        {"id": 7, "totale": 0.2, "quarto": 0.025, "fascia": "basso", "meta": 0.5, "resto": 2, "big1": 7, "doppio_totale": 0.4},
        {"id": 8, "totale": 0.8, "quarto": 0.05, "fascia": "basso", "meta": 1.0, "resto": 1, "big1": 8, "doppio_totale": 1.6},
    ])
    by = {r["id"]: r for r in res.rows}
    assert isinstance(by[1]["big1"], int) and by[1]["big1"] == BIG + 1
    fam = {c.name: _family(c.dtype) for c in res.columns}
    assert fam["totale"] == "float" and fam["big1"] == "int" and fam["fascia"] == "str" and fam["resto"] == "int"
    assert [c.name for c in res.columns] == COLS + ["totale", "quarto", "fascia", "meta", "resto", "big1", "doppio_totale"]


@pytest.mark.parametrize("name", ENGINES)
def test_compute_strings_and_decimal(storage, orders, name):
    ops = [{"type": "compute", "params": {"columns": [
        {"name": "etichetta", "expr": "cliente || '-' || canale"},
        {"name": "mai", "expr": "upper(cliente)"},
        {"name": "lung", "expr": "length(cliente)"},
        {"name": "valore", "expr": "prezzo * qta"},
        {"name": "importo", "expr": "importo * 2"},  # overwrites an existing column, in place
    ]}}]
    res = check(name, storage, orders, ops, [
        {"id": 1, "etichetta": "Rossi-Negozi", "mai": "ROSSI", "lung": 5, "valore": 125.0, "importo": 201.0},
        {"id": 2, "etichetta": "Bianchi-Online", "mai": "BIANCHI", "lung": 7, "valore": 16.6665, "importo": 400.0},
        {"id": 3, "etichetta": "O'Neil-Negozi", "mai": "O'NEIL", "lung": 6, "valore": None, "importo": None},
        {"id": 4, "etichetta": None, "mai": 'AC "ME"', "lung": 7, "valore": None, "importo": 100.5},
        {"id": 5, "etichetta": "Rossi-Ingrosso", "mai": "ROSSI", "lung": 5, "valore": 125.0, "importo": 201.0},
        {"id": 6, "etichetta": "Città Srl-Negozi", "mai": "CITTÀ SRL", "lung": 9, "valore": 99999.9999, "importo": -60.0},
        {"id": 7, "etichetta": "Bianchi-Online", "mai": "BIANCHI", "lung": 7, "valore": 2.0, "importo": 0.2},
        {"id": 8, "etichetta": None, "mai": None, "lung": None, "valore": 8.0, "importo": 0.4},
    ])
    assert [c.name for c in res.columns] == COLS + ["etichetta", "mai", "lung", "valore"]


@pytest.mark.parametrize("name", ENGINES)
def test_compute_with_from_inside_scalar_functions(storage, orders, name):
    """EXTRACT(… FROM …) and TRIM(… FROM …) are scalar: every engine accepts them
    (duckdb and BigQuery refused the word FROM until 2026-10-14)."""
    ops = [{"type": "compute", "params": {"columns": [
        {"name": "anno_mese", "expr": "EXTRACT(YEAR FROM data) * 100 + EXTRACT(MONTH FROM data)"},
        {"name": "pulito", "expr": "TRIM(BOTH ' ' FROM note)"},
    ]}}]
    check(name, storage, orders, ops, [
        {"id": 1, "anno_mese": 202401, "pulito": ""}, {"id": 2, "anno_mese": 202401, "pulito": None},
        {"id": 3, "anno_mese": 202402, "pulito": "x"}, {"id": 4, "anno_mese": 202402, "pulito": "spazi"},
        {"id": 5, "anno_mese": 202403, "pulito": ""}, {"id": 6, "anno_mese": None, "pulito": "y"},
        {"id": 7, "anno_mese": 202412, "pulito": "z"}, {"id": 8, "anno_mese": 202501, "pulito": "w"},
    ])


# ══════════════════════════════════════════════════════════════════════════════
# Cast
# ══════════════════════════════════════════════════════════════════════════════
@pytest.mark.parametrize("name", ENGINES)
def test_cast_text_to_int_float(storage, orders, name):
    # "x" → NULL (never an error); "2.7" is NOT an integer → NULL; " 4 " → 4 (spaces trimmed); "" → NULL
    res = check(name, storage, orders, [{"type": "cast", "params": {"columns": {"num_txt": "int"}}}], [
        {"id": 1, "num_txt": 1}, {"id": 2, "num_txt": 2}, {"id": 3, "num_txt": None}, {"id": 4, "num_txt": None},
        {"id": 5, "num_txt": 4}, {"id": 6, "num_txt": None}, {"id": 7, "num_txt": -5}, {"id": 8, "num_txt": None},
    ])
    assert _family(next(c.dtype for c in res.columns if c.name == "num_txt")) == "int"
    res = check(name, storage, orders, [{"type": "cast", "params": {"columns": {"num_txt": "float"}}}], [
        {"id": 1, "num_txt": 1.0}, {"id": 2, "num_txt": 2.0}, {"id": 3, "num_txt": None}, {"id": 4, "num_txt": 2.7},
        {"id": 5, "num_txt": 4.0}, {"id": 6, "num_txt": None}, {"id": 7, "num_txt": -5.0}, {"id": 8, "num_txt": None},
    ])
    assert _family(next(c.dtype for c in res.columns if c.name == "num_txt")) == "float"


@pytest.mark.parametrize("name", ENGINES)
def test_cast_float_to_int_truncates(storage, orders, name):
    res = check(name, storage, orders, [{"type": "cast", "params": {"columns": {"importo": "int", "prezzo": "int"}}}], [
        {"id": 1, "importo": 100, "prezzo": 12}, {"id": 2, "importo": 200, "prezzo": 3}, {"id": 3, "importo": None, "prezzo": None},
        {"id": 4, "importo": 50, "prezzo": 0}, {"id": 5, "importo": 100, "prezzo": 12}, {"id": 6, "importo": -30, "prezzo": 99999},
        {"id": 7, "importo": 0, "prezzo": 1}, {"id": 8, "importo": 0, "prezzo": 2},
    ])
    fam = {c.name: _family(c.dtype) for c in res.columns}
    assert fam["importo"] == "int" and fam["prezzo"] == "int"


@pytest.mark.parametrize("name", ENGINES)
def test_cast_to_text_and_date_and_bool(storage, orders, name):
    res = check(name, storage, orders, [{"type": "cast", "params": {"columns": {"qta": "str", "data": "str", "importo": "str"}}}], [
        {"id": 1, "qta": "10", "data": "2024-01-05", "importo": "100.5"},
        {"id": 4, "qta": None, "data": "2024-02-29", "importo": "50.25"},
        {"id": 6, "qta": "1", "data": None, "importo": "-30.0"},
        {"id": 7, "qta": "2", "data": "2024-12-31", "importo": "0.1"},
    ] + [{"id": i, "qta": q, "data": d, "importo": im} for i, q, d, im in [
        (2, "5", "2024-01-15", "200.0"), (3, "3", "2024-02-01", None), (5, "10", "2024-03-10", "100.5"), (8, "4", "2025-01-01", "0.2"),
    ]])
    fam = {c.name: _family(c.dtype) for c in res.columns}
    assert fam["qta"] == "str" and fam["data"] == "str" and fam["importo"] == "str"

    res = check(name, storage, orders, [{"type": "cast", "params": {"columns": {"data_txt": "date", "attivo": "int"}}}], [
        {"id": 1, "data_txt": D(2024, 1, 5), "attivo": 1}, {"id": 2, "data_txt": None, "attivo": 0},
        {"id": 3, "data_txt": None, "attivo": None}, {"id": 4, "data_txt": None, "attivo": 1},
        {"id": 5, "data_txt": D(2025, 12, 31), "attivo": 1}, {"id": 6, "data_txt": None, "attivo": 0},
        {"id": 7, "data_txt": None, "attivo": 1}, {"id": 8, "data_txt": D(1999, 9, 9), "attivo": None},
    ])
    fam = {c.name: _family(c.dtype) for c in res.columns}
    assert fam["data_txt"] == "date" and fam["attivo"] == "int"
    # date → a date filter right after the cast (the type is really temporal)
    res = run(name, storage, orders, [{"type": "cast", "params": {"columns": {"data_txt": "date"}}}, filt("data_txt", "gt", "2000-01-01")])
    assert ids(res) == [1, 5]


@pytest.mark.parametrize("name", ENGINES)
def test_cast_to_datetime(storage, orders, name):
    T = dt.datetime
    res = check(name, storage, orders, [{"type": "cast", "params": {"columns": {"ts_txt": "datetime", "data": "datetime"}}}], [
        {"id": 1, "ts_txt": T(2024, 1, 5, 10, 30), "data": T(2024, 1, 5)},
        {"id": 2, "ts_txt": T(2024, 1, 5, 10, 30), "data": T(2024, 1, 15)},
        {"id": 3, "ts_txt": None, "data": T(2024, 2, 1)},
        {"id": 4, "ts_txt": None, "data": T(2024, 2, 29)},
        {"id": 5, "ts_txt": T(2025, 12, 31, 23, 59, 59), "data": T(2024, 3, 10)},
        {"id": 6, "ts_txt": None, "data": None},
        {"id": 7, "ts_txt": T(1999, 9, 9), "data": T(2024, 12, 31)},
        {"id": 8, "ts_txt": T(2024, 6, 30, 12), "data": T(2025, 1, 1)},
    ])
    fam = {c.name: _family(c.dtype) for c in res.columns}
    assert fam["ts_txt"] == "datetime" and fam["data"] == "datetime"
    # the type is really temporal: a filter with an ISO string right after
    res = run(name, storage, orders, [{"type": "cast", "params": {"columns": {"ts_txt": "datetime"}}}, filt("ts_txt", "gt", "2024-01-05T10:00:00")])
    assert ids(res) == [1, 2, 5, 8]


# ══════════════════════════════════════════════════════════════════════════════
# Realistic chains
# ══════════════════════════════════════════════════════════════════════════════
@pytest.mark.parametrize("name", ENGINES)
def test_chain_top_clients(storage, orders, name):
    ops = [
        filt("canale", "in", ["Negozi", "Online"]),
        {"type": "group_by", "params": {"by": ["cliente"], "aggregations": [_agg("importo", "sum", "fatturato")]}},
        {"type": "sort", "params": {"by": "fatturato", "descending": True}},
        {"type": "limit", "params": {"n": 2}},
    ]
    check(name, storage, orders, ops, [{"cliente": "Bianchi", "fatturato": 200.1}, {"cliente": "Rossi", "fatturato": 100.5}], ordered=True)


@pytest.mark.parametrize("name", ENGINES)
def test_chain_join_then_aggregate_then_pivot(storage, orders, customers, name):
    ops = [
        _join("left", customers),
        {"type": "fill_null", "params": {"columns": {"regione": "n/d"}}},
        {"type": "group_by", "params": {"by": ["regione", "canale"], "aggregations": [_agg("importo", "sum", "tot")]}},
        {"type": "pivot", "params": {"index": ["regione"], "on": "canale", "values": "tot", "func": "sum"}},
    ]
    res = check(name, storage, orders, ops, [
        {"regione": "Lazio", "Ingrosso": 100.5, "Negozi": 100.5, "Online": None, "null": None},
        {"regione": "Lombardia", "Ingrosso": None, "Negozi": None, "Online": 200.1, "null": None},
        {"regione": "Irlanda", "Ingrosso": None, "Negozi": None, "Online": None, "null": None},  # importo NULL → NULL, not 0
        {"regione": "n/d", "Ingrosso": None, "Negozi": -29.8, "Online": None, "null": 50.25},
    ], columns=["regione", "Ingrosso", "Negozi", "Online", "null"])


@pytest.mark.parametrize("name", ENGINES)
def test_chain_empty_intermediate_result_keeps_schema(storage, orders, customers, name):
    ops = [
        filt("id", "eq", 999),
        _join("left", customers),
        {"type": "compute", "params": {"columns": [{"name": "x", "expr": "importo * 2"}]}},
        {"type": "sort", "params": {"by": "x", "descending": True}},
        {"type": "limit", "params": {"n": 5}},
    ]
    res = run(name, storage, orders, ops)
    assert res.row_count == 0 and [c.name for c in res.columns] == COLS + ["regione", "canale_right", "x"]


# ══════════════════════════════════════════════════════════════════════════════
# Run (writing parquet): the file made has the same values and types as the preview
# ══════════════════════════════════════════════════════════════════════════════
@pytest.mark.parametrize("name", ENGINES)
def test_run_output_matches_preview_and_keeps_types(storage, orders, customers, name):
    from app.engine.base import DataSource

    ops = [
        _join("left", customers),
        {"type": "compute", "params": {"columns": [{"name": "valore", "expr": "prezzo * qta"}]}},
        filt("id", "ne", 3),
    ]
    eng = _engine(name, storage)
    dest = DataSource(bucket=BUCKET, key=f"out/corr_{name}.parquet")
    result = eng.run(orders, ops, dest, use_cache=False)
    assert result.rows_written == 7
    import os as _os
    import tempfile

    fd, path = tempfile.mkstemp(suffix=".parquet")
    _os.close(fd)
    try:
        storage.download_file(BUCKET, dest.key, path)
        out = pl.read_parquet(path)
    finally:
        _os.unlink(path)
    assert out.height == 7
    assert out.columns == COLS + ["regione", "canale_right", "valore"]
    assert out.schema["data"] == pl.Date and out.schema["attivo"] == pl.Boolean
    assert isinstance(out.schema["ts"], pl.Datetime) and out.schema["ts"].time_zone is None  # naive
    assert out.schema["id"] in (pl.Int64, pl.Int32) and out.schema["big"] == pl.Int64
    assert out.schema["importo"] == pl.Float64 and out.schema["cliente"] == pl.String
    prev = _rows(eng.preview(orders, ops, limit=100, use_cache=False))
    got = [{c: _norm(v) for c, v in r.items()} for r in out.to_dicts()]
    assert sorted(got, key=_key) == sorted(prev, key=_key)
    by = {r["id"]: r for r in got}
    assert by[1]["big"] == BIG and by[1]["regione"] == "Lazio" and by[8]["regione"] is None and by[4]["note"] == "  spazi  "


@pytest.mark.parametrize("name", ENGINES)
def test_join_left_missing_side_of_a_column_computed_on_the_right_is_null(storage, orders, customers, name):
    # a column born on the right (a constant) is not Nullable on ClickHouse: without
    # join_use_nulls the unmatched rows got '' instead of NULL
    right = {"source": customers, "operations": [{"type": "compute", "params": {"columns": [{"name": "etichetta", "expr": "'fissa'"}]}}]}
    res = run(name, storage, orders, [{"type": "join", "params": {"right": right, "how": "left", "on": ["cliente"]}}])
    by = {r["id"]: r for r in _rows(res)}
    assert by[1]["etichetta"] == "fissa"
    assert by[4]["etichetta"] is None and by[6]["etichetta"] is None and by[8]["etichetta"] is None


@pytest.mark.parametrize("name", ENGINES)
def test_cast_of_an_instant_before_1970_to_date_keeps_the_day(storage, name):
    src = upload_df(storage, pl.DataFrame({"id": [1, 2], "istante": [dt.datetime(1965, 6, 1, 10, 30), dt.datetime(2024, 2, 29, 12)]}),
                    "datasets/istanti_corr.parquet")
    res = run(name, storage, src, [{"type": "cast", "params": {"columns": {"istante": "date"}}}])
    assert [_norm(r["istante"]) for r in sorted(_rows(res), key=lambda r: r["id"])] == [_norm(D(1965, 6, 1)), _norm(D(2024, 2, 29))]


# ── Consecutive filters: the same rows as nested, written as one WHERE ───────────────────────────
# ClickHouse writes filters that follow each other as one WHERE (not one SELECT inside another): the rows must be the
# intersection of what each keeps, whatever NULLs and dates they meet. Each single filter's rows are the oracle above.
CHAINS = [
    ("ne_excludes_null", "is_not_null", "date_gt_iso"),
    ("not_in_excludes_null", "ne_excludes_null", "date_between_iso"),
    ("date_gt_iso", "datetime_ge_iso_equal_bound", "bool_eq_true"),
    ("datetime_between_iso", "date_between_iso", "in_ints"),
    ("is_null", "date_between_iso", "ne_excludes_null"),
    ("in_strings", "ge_float", "date_between_iso"),
    ("bool_eq_false", "date_between_iso", "ge_float"),
]


@pytest.mark.parametrize("name", ENGINES)
def test_consecutive_filters_keep_the_intersection_of_each(storage, orders, name):
    for chain in CHAINS:
        want = sorted(set.intersection(*(set(FILTER_CASES[c][1]) for c in chain)))
        assert want, chain  # a chain that keeps nothing proves nothing: every one leaves a row
        res = run(name, storage, orders, [FILTER_CASES[c][0] for c in chain])
        assert ids(res) == want, f"[{name}] {chain}"


@pytest.mark.parametrize("name", ENGINES)
def test_filters_with_a_step_between_them_keep_the_intersection_too(storage, orders, name):
    """A filter, a rename and a computed column, then more filters on the new names: the steps in between are not folded away."""
    ops = [FILTER_CASES["ne_excludes_null"][0],
           {"type": "rename", "params": {"mapping": {"data": "giorno"}}},
           filt("giorno", "gt", "2024-01-10"),
           {"type": "compute", "params": {"columns": [{"name": "doppio", "expr": "qta * 2"}]}},
           filt("doppio", "ge", 4),
           filt("importo", "is_not_null")]
    # ne «Rossi» and not NULL: 2,3,4,6,7; after 2024-01-10 (a NULL date never passes): 2,3,4,7; qta*2 >= 4 (NULL never passes): 2,7
    # (row 3 has qta 3 → 6, kept; row 4 has a NULL qta; row 3 has a NULL importo): 2,7
    assert ids(run(name, storage, orders, ops)) == [2, 7]
