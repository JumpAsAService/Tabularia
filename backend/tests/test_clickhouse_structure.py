"""The explicit structure of `s3()` (engine/clickhouse_structure.py): the mapping is the one a server infers.

The unit tests need nothing; the live one turns on with CLICKHOUSE_TEST_HOST + CLICKHOUSE_TEST_S3_ENDPOINT (as
test_clickhouse_engine.py) and compares each mapped type with the server's own DESCRIBE.
"""
import datetime as dt
import io

import pyarrow as pa
import pyarrow.parquet as pq

from app.engine.clickhouse_engine import s3_table_function
from app.engine.clickhouse_structure import structure_of_object, structure_of_schema
from app.core.config import ClickHouseExternalSettings
from app.engine.base import DataSource


def test_the_scalar_types_are_all_nullable_and_the_unsure_ones_get_no_structure():
    schema = pa.schema([("a", pa.int64()), pa.field("b", pa.string(), nullable=False), ("c", pa.timestamp("us")),
                        ("d", pa.date32()), ("e", pa.float64()), ("f", pa.bool_())])
    assert structure_of_schema(schema) == ("`a` Nullable(Int64), `b` Nullable(String), `c` Nullable(DateTime64(6)), "
                                           "`d` Nullable(Date32), `e` Nullable(Float64), `f` Nullable(Bool)")
    for odd in (pa.timestamp("us", tz="UTC"), pa.timestamp("s"), pa.decimal128(10, 2), pa.list_(pa.int32()), pa.binary(),
                pa.struct([("x", pa.int8())])):
        assert structure_of_schema(pa.schema([("a", pa.int64()), ("z", odd)])) is None
    assert structure_of_schema(pa.schema([("we`ird", pa.int64())])) is None


def test_the_structure_goes_into_the_call_both_ways():
    cfg = ClickHouseExternalSettings(host="h", transport="s3", s3_endpoint="https://s3.example")
    src = DataSource(bucket="b", key="k.parquet")
    assert s3_table_function(cfg, src).endswith("'Parquet')")
    assert s3_table_function(cfg, src, None, "`a` Nullable(Int64)").endswith("'Parquet', '`a` Nullable(Int64)')")
    named = ClickHouseExternalSettings(host="h", transport="s3", s3_endpoint="https://s3.example", s3_named_collection="kc")
    assert s3_table_function(named, src, None, "`a` Nullable(Int64)").endswith("format = 'Parquet', structure = '`a` Nullable(Int64)')")


class _Storage:
    def __init__(self, raw: bytes):
        self.raw = raw
        self.reads = 0

    def read_tail(self, bucket, key, n):
        self.reads += 1
        return self.raw[-n:], len(self.raw)


def test_the_footer_is_read_once_per_object():
    buf = io.BytesIO()
    pq.write_table(pa.table({"a": pa.array([1, 2], pa.int64()), "d": pa.array([dt.date(2020, 1, 1)] * 2)}), buf)
    st = _Storage(buf.getvalue())
    for _ in range(3):
        assert structure_of_object(st, "bk-once", "x.parquet") == "`a` Nullable(Int64), `d` Nullable(Date32)"
    assert st.reads == 1
    junk = _Storage(b"not a parquet file at all")
    assert structure_of_object(junk, "bk-once", "junk.parquet") is None


def test_the_query_cache_settings_follow_what_the_server_knows():
    from app.engine import clickhouse_engine as ce
    from app.engine.query_tag import query_cache
    from clickhouse_connect.driver.models import SettingDef

    class Client:
        def __init__(self, names, readonly=()):
            self.server_settings = {n: SettingDef(n, "0", int(n in readonly)) for n in names}

    every = ce._QUERY_CACHE_SETTINGS
    cfg = ClickHouseExternalSettings(host="h", transport="s3")
    with query_cache(30):
        new = ce.ClickHouseContext(Client(every), None, cfg, [])
        old = ce.ClickHouseContext(Client(every[:3]), None, cfg, [])  # 24.1–24.3: no query_cache_system_table_handling
        locked = ce.ClickHouseContext(Client(every, readonly=("use_query_cache",)), None, cfg, [])
        double = ce.ClickHouseContext(object(), None, cfg, [])
    assert new.settings["use_query_cache"] == 1 and new.settings["query_cache_ttl"] == 30
    assert new.settings["query_cache_nondeterministic_function_handling"] == "ignore"
    assert all("use_query_cache" not in c.settings and "query_cache_ttl" not in c.settings for c in (old, locked, double))
    assert "use_query_cache" not in ce.ClickHouseContext(Client(every), None, cfg, []).settings  # not asked for
