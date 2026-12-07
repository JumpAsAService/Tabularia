"""The test rows of a flow (docs/specs/flow-tests.md): a few rows, as a preview hands them over
(JSON values, the columns' types as Polars says them), written as one Parquet file with those
types, so that the flow's steps meet them as they meet the source.

The types are read from their text by a small parser, never evaluated: the text comes from a
preview, through the gateway, and is not trusted as code."""
from __future__ import annotations

import re
from typing import Any

import polars as pl

MAX_ROWS = 200
MAX_COLUMNS = 500
MAX_BYTES = 1_000_000

_SIMPLE = {
    "Int8": pl.Int8, "Int16": pl.Int16, "Int32": pl.Int32, "Int64": pl.Int64,
    "UInt8": pl.UInt8, "UInt16": pl.UInt16, "UInt32": pl.UInt32, "UInt64": pl.UInt64,
    "Float32": pl.Float32, "Float64": pl.Float64, "Boolean": pl.Boolean,
    "String": pl.String, "Utf8": pl.String, "Date": pl.Date, "Time": pl.Time, "Null": pl.String,
}
_DATETIME = re.compile(r"Datetime\(time_unit='(ns|us|ms)', time_zone=(None|'([^']*)')\)")
_DECIMAL = re.compile(r"Decimal\(precision=(\d+|None), scale=(\d+)\)")
_DURATION = re.compile(r"Duration\(time_unit='(ns|us|ms)'\)")


class FixtureError(ValueError):
    """Test rows that cannot be written: too many, or not of their columns."""


def dtype_of(text: str) -> pl.DataType:
    """The Polars type a preview's text names; text for a type this parser does not know (a
    list, a struct): the test rows then hold its text."""
    text = (text or "").strip()
    if text in _SIMPLE:
        return _SIMPLE[text]
    if m := _DATETIME.fullmatch(text):
        return pl.Datetime(m.group(1), m.group(3) if m.group(2) != "None" else None)
    if m := _DECIMAL.fullmatch(text):
        return pl.Decimal(None if m.group(1) == "None" else int(m.group(1)), int(m.group(2)))
    if m := _DURATION.fullmatch(text):
        return pl.Duration(m.group(1))
    return pl.String


def _column(name: str, values: list[Any], dtype: pl.DataType) -> pl.Series:
    """One column of the rows, of its type: the values as the preview wrote them (numbers,
    texts, ISO dates and times), converted strictly: a value that is not of its column is
    refused, never turned into an empty one."""
    try:
        if dtype in (pl.Date, pl.Time) or isinstance(dtype, (pl.Datetime, pl.Duration)):
            as_text = pl.Series([None if v is None else str(v) for v in values], dtype=pl.String)
            if dtype == pl.Date:
                return as_text.str.to_date()
            if dtype == pl.Time:
                return as_text.str.to_time()
            if isinstance(dtype, pl.Datetime):
                parsed = as_text.str.to_datetime(time_unit=dtype.time_unit)
                if not dtype.time_zone:
                    return parsed.dt.replace_time_zone(None) if parsed.dtype.time_zone else parsed
                # a text with its offset is an instant: shown in the column's zone; one without
                # is a wall time of that zone
                if parsed.dtype.time_zone:
                    return parsed.dt.convert_time_zone(dtype.time_zone)
                return parsed.dt.replace_time_zone(dtype.time_zone)
            return pl.Series(values).cast(dtype)
        if isinstance(dtype, pl.Decimal) or dtype in (pl.Float32, pl.Float64) or dtype.is_integer():
            as_text = pl.Series([None if v is None else str(v) for v in values], dtype=pl.String)
            return as_text.cast(dtype)
        if dtype == pl.Boolean:
            if any(v is not None and not isinstance(v, bool) for v in values):
                raise FixtureError(f"The column {name} holds a value that is not true or false")
            return pl.Series(values, dtype=pl.Boolean)
    except FixtureError:
        raise
    except Exception as exc:  # a value Polars cannot read as the column's type
        raise FixtureError(f"The column {name} holds a value that is not a {dtype}: {exc}") from None
    return pl.Series([None if v is None else (v if isinstance(v, str) else str(v)) for v in values], dtype=pl.String)


def frame(columns: list[dict[str, str]], rows: list[list[Any]]) -> pl.DataFrame:
    """The test rows as a frame of their columns' types; refused when they are too many, or a
    row has not one value per column."""
    if len(rows) > MAX_ROWS:
        raise FixtureError(f"A test holds at most {MAX_ROWS} rows a source, these are {len(rows)}")
    if not columns or len(columns) > MAX_COLUMNS:
        raise FixtureError("The test rows name no column, or too many")
    names = [str(c.get("name", "")) for c in columns]
    if len(set(names)) != len(names) or "" in names:
        raise FixtureError("The test rows' columns are not named once each")
    for i, row in enumerate(rows):
        if not isinstance(row, list) or len(row) != len(names):
            raise FixtureError(f"Row {i + 1} of the test rows has not one value per column")
    series = [_column(names[j], [row[j] for row in rows], dtype_of(c.get("dtype", ""))).alias(names[j])
              for j, c in enumerate(columns)]
    df = pl.DataFrame(series)
    if df.estimated_size() > MAX_BYTES:
        raise FixtureError(f"A source's test rows hold at most {MAX_BYTES // 1_000_000} MB")
    return df
