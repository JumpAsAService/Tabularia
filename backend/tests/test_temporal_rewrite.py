"""The parquet a ClickHouse engine wrote with a zone, written again without it (engine/temporal.py)."""
import datetime as dt

import pyarrow as pa
import pyarrow.parquet as pq

from app.engine.temporal import rewrite_parquet_naive_utc


def test_the_zone_goes_the_instant_stays_and_the_file_is_as_small_as_every_output(tmp_path):
    path = str(tmp_path / "x.parquet")
    at = [dt.datetime(2024, 3, 31, 1, 30, tzinfo=dt.timezone.utc), None]
    pq.write_table(pa.table({"at": pa.array(at, pa.timestamp("us", tz="UTC")), "n": [1, 2]}), path, row_group_size=1)
    assert rewrite_parquet_naive_utc(path) and not rewrite_parquet_naive_utc(path)
    f = pq.ParquetFile(path)
    assert f.schema_arrow.field("at").type == pa.timestamp("us") and f.num_row_groups == 2
    assert f.read().column("at").to_pylist() == [at[0].replace(tzinfo=None), None]
    assert {f.metadata.row_group(g).column(c).compression for g in range(2) for c in range(2)} == {"ZSTD"}
