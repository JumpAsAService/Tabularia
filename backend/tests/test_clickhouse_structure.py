"""The explicit structure of `s3()` (engine/clickhouse_structure.py): the mapping is the one a server infers.

The unit tests need nothing; the live one turns on with CLICKHOUSE_TEST_HOST + CLICKHOUSE_TEST_S3_ENDPOINT (as
test_clickhouse_engine.py) and compares each mapped type with the server's own DESCRIBE.
"""
import datetime as dt
import io
import os
import re
import uuid

import pyarrow as pa
import pyarrow.parquet as pq
import pytest

from app.engine.clickhouse_engine import s3_table_function
from app.engine.clickhouse_structure import structure_of_object, structure_of_schema
from app.core.config import ClickHouseExternalSettings
from app.engine.base import DataSource


def test_the_scalar_types_are_all_nullable_and_the_unsure_ones_get_no_structure():
    schema = pa.schema([("a", pa.int64()), pa.field("b", pa.string(), nullable=False), ("c", pa.timestamp("us")),
                        ("d", pa.date32()), ("e", pa.float64()), ("f", pa.bool_()), ("g", pa.timestamp("us", tz="UTC")), ("h", pa.timestamp("ms", tz="Europe/Rome"))])
    assert structure_of_schema(schema) == ("`a` Nullable(Int64), `b` Nullable(String), `c` Nullable(DateTime64(6)), "
                                           "`d` Nullable(Date32), `e` Nullable(Float64), `f` Nullable(Bool), "
                                           "`g` Nullable(DateTime64(6, 'UTC')), `h` Nullable(DateTime64(3, 'UTC'))")
    for odd in (pa.timestamp("s"), pa.timestamp("s", tz="UTC"), pa.decimal128(10, 2), pa.list_(pa.int32()), pa.binary(),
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


def _every_type(zones=("UTC", "Europe/Rome", "+05:30")) -> pa.Table:
    when = dt.datetime(2024, 3, 31, 1, 30, 5, 123456)
    column = {"i8": (pa.int8(), 1), "i16": (pa.int16(), 1), "i32": (pa.int32(), 1), "i64": (pa.int64(), 1), "u8": (pa.uint8(), 1),
              "u16": (pa.uint16(), 1), "u32": (pa.uint32(), 1), "u64": (pa.uint64(), 1), "f32": (pa.float32(), 0.5),
              "f64": (pa.float64(), 0.5), "b": (pa.bool_(), True), "s": (pa.string(), "x"), "d": (pa.date32(), when.date())}
    for unit in ("ms", "us", "ns"):
        value = when.replace(microsecond=123000) if unit == "ms" else when
        column[f"t_{unit}"] = (pa.timestamp(unit), value)
        for zone in zones:
            column[f"t_{unit}_{zone}"] = (pa.timestamp(unit, tz=zone), value.replace(tzinfo=dt.timezone.utc))
    return pa.table({name: pa.array([value, None], t) for name, (t, value) in column.items()})


def _spoken(types) -> list[str]:
    return [f"`{name}` {kind}" for name, kind in types]


def test_every_mapping_is_what_chdb_infers(tmp_path):
    """chDB carries a server far newer than the one of the live test below."""
    chdb = pytest.importorskip("chdb")
    import json

    path = tmp_path / "every.parquet"
    pq.write_table(_every_type(), path)
    said = json.loads(str(chdb.query(f"DESCRIBE file('{path}', 'Parquet')", "JSON")))["data"]
    schema = pq.read_schema(path)
    ours = structure_of_schema(schema)
    # the newest servers say UTC of a naive date-time as well: in a session in UTC, the engine's, it is the same value
    naive = {f.name for f in schema if pa.types.is_timestamp(f.type) and not f.type.tz}
    spoken = _spoken((r["name"], r["type"].replace(", 'UTC'", "") if r["name"] in naive else r["type"]) for r in said)
    assert spoken == _cut(ours)
    read = [str(chdb.query(f"SELECT * FROM file('{path}', 'Parquet'{s}) SETTINGS session_timezone = 'UTC'", "JSONEachRow"))
            for s in ("", ", '" + ours.replace("'", "\\'") + "'")]
    assert read[0] == read[1] and read[0].count("2024-03-31 01:30:05") == 12


def _cut(structure: str) -> list[str]:
    return re.split(r", (?=`)", structure)


@pytest.mark.skipif(not os.getenv("CLICKHOUSE_TEST_HOST") or os.getenv("CLICKHOUSE_TEST_TRANSPORT") != "s3",
                    reason="needs a ClickHouse that reads the storage (CLICKHOUSE_TEST_TRANSPORT=s3, CLICKHOUSE_TEST_S3_ENDPOINT)")
def test_every_mapping_is_what_a_server_infers_and_gives_the_same_values(tmp_path):
    from tests.conftest import BUCKET
    from tests.test_clickhouse_engine import _cfg, _engine, _RealStorage

    path, key = tmp_path / "every.parquet", f"datasets/zz-every-{uuid.uuid4().hex[:8]}.parquet"
    pq.write_table(_every_type(("UTC", "Europe/Rome")), path)  # 24.8 cannot read an offset, with a structure or without
    storage = _RealStorage()
    storage.create_bucket(BUCKET)
    storage.upload_file(str(path), BUCKET, key)
    client = _engine(storage)._client()
    source, ours = DataSource(bucket=BUCKET, key=key), structure_of_schema(pq.read_schema(path))
    said = client.query(f"DESCRIBE {s3_table_function(_cfg(), source)}").result_rows
    assert _spoken((r[0], r[1]) for r in said) == _cut(ours)
    read = [client.query(f"SELECT * FROM {s3_table_function(_cfg(), source, None, s)}").result_rows for s in (None, ours)]
    assert read[0] == read[1] and len(read[0]) == 2
