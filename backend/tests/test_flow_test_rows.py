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
    assert fixtures.dtype_of("List(Categorical)") == pl.String  # a type it does not read: text
    assert fixtures.dtype_of("List(Int64") == pl.String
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


def test_nested_types_are_read_from_their_text():
    df = pl.DataFrame(
        {"l": [[1]], "s": [{"a": 1, "b": "x", "d": dt.date(2024, 1, 2)}], "ar": [[1, 2]],
         "ld": [[dt.datetime(2024, 1, 1, 10)]], "q": [{"it's": [Decimal("1.50")]}]},
        schema_overrides={"ar": pl.Array(pl.Int64, 2), "q": pl.Struct({"it's": pl.List(pl.Decimal(10, 2))})})
    for dtype in df.schema.values():
        assert fixtures.dtype_of(str(dtype)) == dtype, str(dtype)
    assert fixtures.dtype_of("Array(Float64, shape=(2, 3))") == pl.Array(pl.Float64, (2, 3))
    # deeper than any preview: text, and no recursion without end
    assert fixtures.dtype_of("List(" * 40 + "Int64" + ")" * 40) == pl.String


def test_nested_values_come_back_of_their_types_not_as_text():
    columns = [{"name": "tags", "dtype": "List(String)"},
               {"name": "at", "dtype": "List(Datetime(time_unit='us', time_zone='Europe/Rome'))"},
               {"name": "price", "dtype": "Struct({'amount': Decimal(precision=10, scale=2), 'on': Date})"},
               {"name": "pair", "dtype": "Array(Int64, shape=(2,))"}]
    rows = [[["a", "b"], ["2024-01-01T10:00:00+01:00"], {"amount": 12.34, "on": "2024-01-02"}, [1, 2]],
            [[], ["2024-06-01T10:00:00"], {"amount": "5.10"}, None],
            [None, None, None, None]]
    df = fixtures.frame(columns, rows)
    assert df.schema["tags"] == pl.List(pl.String)
    assert df.schema["pair"] == pl.Array(pl.Int64, 2)
    assert df.schema["at"] == pl.List(pl.Datetime("us", "Europe/Rome"))
    got = df.to_dicts()
    assert got[0]["tags"] == ["a", "b"] and got[1]["tags"] == [] and got[2]["tags"] is None
    assert got[0]["at"][0].isoformat() == "2024-01-01T10:00:00+01:00"
    assert got[1]["at"][0].isoformat() == "2024-06-01T10:00:00+02:00"  # a wall time of the zone
    assert got[0]["price"] == {"amount": Decimal("12.34"), "on": dt.date(2024, 1, 2)}
    assert got[1]["price"] == {"amount": Decimal("5.10"), "on": None}
    assert got[0]["pair"] == [1, 2] and got[1]["pair"] is None


@pytest.mark.parametrize("value", [["x"], [1.5], "not a list", {"a": 1}])
def test_a_nested_value_not_of_its_type_is_refused(value):
    with pytest.raises(fixtures.FixtureError, match="column l"):
        fixtures.frame([{"name": "l", "dtype": "List(Int64)"}], [[value]])
