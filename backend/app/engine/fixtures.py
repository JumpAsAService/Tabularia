"""The test rows of a flow (docs/specs/flow-tests.md): a few rows, as a preview hands them over
(JSON values, the columns' types as Polars says them), written as one Parquet file with those
types, so that the flow's steps meet them as they meet the source.

The types are read from their text by a small parser, never evaluated: the text comes from a
preview, through the gateway, and is not trusted as code."""
from __future__ import annotations

import datetime
import decimal
import json
import re
from typing import Any

import polars as pl
from zoneinfo import ZoneInfo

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


_NAME = re.compile(r"[A-Za-z][A-Za-z0-9]*")
_SHAPE = re.compile(r"\s*,\s*shape=\((\d+)(?:\s*,\s*(\d+))*\s*,?\s*\)")
_QUOTED = re.compile(r"'((?:[^'\\]|\\.)*)'|\"((?:[^\"\\]|\\.)*)\"")
_MAX_DEPTH = 16


class _Unknown(Exception):
    """A type's text this parser does not read."""


def _parse(text: str, pos: int, depth: int) -> tuple[pl.DataType, int]:
    """The type that starts at `pos`, and where its text ends."""
    if depth > _MAX_DEPTH:
        raise _Unknown
    for pattern, make in (
        (_DATETIME, lambda m: pl.Datetime(m.group(1), m.group(3) if m.group(2) != "None" else None)),
        (_DECIMAL, lambda m: pl.Decimal(None if m.group(1) == "None" else int(m.group(1)), int(m.group(2)))),
        (_DURATION, lambda m: pl.Duration(m.group(1))),
    ):
        if m := pattern.match(text, pos):
            return make(m), m.end()
    m = _NAME.match(text, pos)
    if not m:
        raise _Unknown
    name, pos = m.group(0), m.end()
    if name in ("List", "Array") and text.startswith("(", pos):
        inner, pos = _parse(text, pos + 1, depth + 1)
        if name == "Array":
            shape = _SHAPE.match(text, pos)
            if not shape:
                raise _Unknown
            sizes = [int(x) for x in re.findall(r"\d+", shape.group(0))]
            pos = shape.end()
            dtype: pl.DataType = pl.Array(inner, tuple(sizes) if len(sizes) > 1 else sizes[0])
        else:
            dtype = pl.List(inner)
        if not text.startswith(")", pos):
            raise _Unknown
        return dtype, pos + 1
    if name == "Struct" and text.startswith("({", pos):
        pos += 2
        fields: dict[str, pl.DataType] = {}
        while True:
            pos = _skip(text, pos)
            if text.startswith("})", pos):
                return pl.Struct(fields), pos + 2
            if fields:
                if not text.startswith(",", pos):
                    raise _Unknown
                pos = _skip(text, pos + 1)
            q = _QUOTED.match(text, pos)
            if not q:
                raise _Unknown
            field = q.group(1) if q.group(1) is not None else q.group(2)
            field = re.sub(r"\\(.)", r"\1", field)
            pos = _skip(text, q.end())
            if not text.startswith(":", pos):
                raise _Unknown
            fields[field], pos = _parse(text, _skip(text, pos + 1), depth + 1)
    if name in _SIMPLE:
        return _SIMPLE[name], pos
    raise _Unknown


def _skip(text: str, pos: int) -> int:
    while pos < len(text) and text[pos] == " ":
        pos += 1
    return pos


def dtype_of(text: str) -> pl.DataType:
    """The Polars type a preview's text names, nested ones too (a list, an array, a struct of
    them); text for a type this parser does not know (a category, an object): the test rows
    then hold its text."""
    text = (text or "").strip()
    try:
        dtype, end = _parse(text, 0, 0)
    except _Unknown:
        return pl.String
    return dtype if end == len(text) else pl.String


def _nested(dtype: pl.DataType) -> bool:
    return isinstance(dtype, (pl.List, pl.Array, pl.Struct))


def _value(v: Any, dtype: pl.DataType) -> Any:
    """A value of a nested column, as JSON gave it, made the Python value of its type: a list's
    items and a struct's fields of theirs, dates and times from their ISO texts (as `_column`
    reads them), decimals from their digits. A value that is not of its type is refused."""
    if v is None:
        return None
    if _nested(dtype) and isinstance(v, str):
        v = json.loads(v)  # a nested value written as its JSON text
    if isinstance(dtype, (pl.List, pl.Array)):
        if not isinstance(v, list):
            raise ValueError(f"{v!r} is not a list")
        return [_value(x, dtype.inner) for x in v]
    if isinstance(dtype, pl.Struct):
        if not isinstance(v, dict):
            raise ValueError(f"{v!r} is not an object")
        return {f.name: _value(v.get(f.name), f.dtype) for f in dtype.fields}
    if dtype == pl.Date:
        return datetime.date.fromisoformat(str(v))
    if dtype == pl.Time:
        return datetime.time.fromisoformat(str(v))
    if isinstance(dtype, pl.Datetime):
        at = datetime.datetime.fromisoformat(str(v))
        if dtype.time_zone:
            # an instant is shown in the column's zone; a wall time is one of that zone
            zone = ZoneInfo(dtype.time_zone)
            return at.astimezone(zone) if at.tzinfo else at.replace(tzinfo=zone)
        return at.astimezone(datetime.timezone.utc).replace(tzinfo=None) if at.tzinfo else at
    if isinstance(dtype, pl.Decimal):
        return decimal.Decimal(str(v))
    if dtype == pl.String:
        return v if isinstance(v, str) else json.dumps(v) if isinstance(v, (list, dict)) else str(v)
    return v


def _column(name: str, values: list[Any], dtype: pl.DataType) -> pl.Series:
    """One column of the rows, of its type: the values as the preview wrote them (numbers,
    texts, ISO dates and times), converted strictly: a value that is not of its column is
    refused, never turned into an empty one."""
    try:
        if _nested(dtype):
            # a preview hands a nested value over as JSON (a list, an object, their dates as ISO
            # texts): each one read back with the column's type, never kept as its Python text
            return pl.Series(name, [_value(v, dtype) for v in values], dtype=dtype, strict=True)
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
