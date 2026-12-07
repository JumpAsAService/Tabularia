"""The test rows of a flow (docs/specs/flow-tests.md): a preview's rows written back as Parquet
with their columns' types, read from their text, never evaluated."""
import datetime as dt
from decimal import Decimal

import polars as pl
import pytest

from app.engine import fixtures


def test_the_types_are_read_from_their_text():
    assert fixtures.dtype_of("Int64") == pl.Int64 and fixtures.dtype_of("String") == pl.String
    assert fixtures.dtype_of("Datetime(time_unit='us', time_zone=None)") == pl.Datetime("us")
    assert fixtures.dtype_of("Datetime(time_unit='ms', time_zone='Europe/Rome')") == pl.Datetime("ms", "Europe/Rome")
    assert fixtures.dtype_of("Decimal(precision=10, scale=2)") == pl.Decimal(10, 2)
    # what it does not know is text, and nothing is evaluated
    assert fixtures.dtype_of("List(String)") == pl.String
    assert fixtures.dtype_of("__import__('os').system('true')") == pl.String


def test_a_preview_s_rows_come_back_of_their_types():
    columns = [{"name": "id", "dtype": "Int32"}, {"name": "at", "dtype": "Datetime(time_unit='us', time_zone=None)"},
               {"name": "day", "dtype": "Date"}, {"name": "amount", "dtype": "Decimal(precision=10, scale=2)"},
               {"name": "ok", "dtype": "Boolean"}, {"name": "name", "dtype": "String"}, {"name": "ratio", "dtype": "Float64"}]
    rows = [[1, "2026-12-01T08:00:00", "2026-12-01", "12.50", True, "a", 0.5],
            [None, None, None, None, None, None, None]]
    df = fixtures.frame(columns, rows)
    assert df.schema == pl.Schema({"id": pl.Int32, "at": pl.Datetime("us"), "day": pl.Date, "amount": pl.Decimal(10, 2),
                                   "ok": pl.Boolean, "name": pl.String, "ratio": pl.Float64})
    assert df.row(0) == (1, dt.datetime(2026, 12, 1, 8), dt.date(2026, 12, 1), Decimal("12.50"), True, "a", 0.5)
    assert df.row(1) == (None,) * 7


@pytest.mark.parametrize("columns, rows, said", [
    ([{"name": "a", "dtype": "Int64"}], [[1]] * 201, "at most 200"),
    ([{"name": "a", "dtype": "Int64"}, {"name": "a", "dtype": "Int64"}], [[1, 2]], "named once each"),
    ([{"name": "a", "dtype": "Int64"}], [[1, 2]], "not one value per column"),
    ([], [], "no column"),
    ([{"name": "n", "dtype": "Int64"}], [["abc"]], "column n holds a value that is not"),
    ([{"name": "d", "dtype": "Date"}], [["tomorrow"]], "column d holds a value that is not"),
    ([{"name": "b", "dtype": "Boolean"}], [["false"]], "not true or false"),
    ([{"name": "t", "dtype": "String"}], [["x" * 6000]] * 200, "at most 1 MB"),
])
def test_rows_that_cannot_be_are_refused(columns, rows, said):
    with pytest.raises(fixtures.FixtureError, match=said):
        fixtures.frame(columns, rows)


def test_the_route_writes_only_test_rows_in_the_engine_s_bucket(storage, monkeypatch):
    import app.utils
    from fastapi import HTTPException

    from app.api.routes import files

    monkeypatch.setattr(app.utils, "get_storage_service", lambda: storage)
    out = files.rows_to_parquet(files.RowsToParquetRequest(key="out/flow-tests/f1-t1-s.parquet",
                                                          columns=[{"name": "id", "dtype": "Int64"}], rows=[[1], [2]]))
    assert out["rows"] == 2 and out["columns"] == [{"name": "id", "dtype": "Int64"}]
    with pytest.raises(HTTPException):
        files.rows_to_parquet(files.RowsToParquetRequest(key="datasets/1/x.parquet", columns=[{"name": "id", "dtype": "Int64"}],
                                                         rows=[[1]]))


def test_a_zoned_time_keeps_its_instant():
    """A text with its offset is an instant, shown in the column's zone; one without is a wall
    time of that zone."""
    zoned = "Datetime(time_unit='us', time_zone='Europe/Rome')"
    columns = [{"name": "instant", "dtype": zoned}, {"name": "wall", "dtype": zoned}]
    df = fixtures.frame(columns, [["2026-12-07T08:00:00+00:00", "2026-12-07T08:00:00"]])
    instant, wall = df.row(0)
    assert instant.hour == 9 and wall.hour == 8
    assert str(instant.tzinfo) == "Europe/Rome" and str(wall.tzinfo) == "Europe/Rome"
