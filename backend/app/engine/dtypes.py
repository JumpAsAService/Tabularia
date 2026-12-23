"""The dtype mapping (string -> Polars type), shared by the engines and the ingest."""
from __future__ import annotations

from typing import Any

import polars as pl

from app.engine.exceptions import EngineError

DTYPES: dict[str, Any] = {
    "int": pl.Int64, "int64": pl.Int64, "int32": pl.Int32,
    "float": pl.Float64, "float64": pl.Float64, "float32": pl.Float32,
    "str": pl.String, "string": pl.String, "utf8": pl.String,
    "bool": pl.Boolean, "boolean": pl.Boolean,
    "date": pl.Date, "datetime": pl.Datetime,
}

def resolve_dtype(name: str) -> Any:
    try:
        return DTYPES[name.lower()]
    except KeyError:
        raise EngineError(f"unsupported dtype: '{name}'") from None


def without_128_bits(frame: pl.LazyFrame | pl.DataFrame) -> Any:
    """The frame with its 128-bit integers as DECIMAL(38, 0), exact as DuckDB writes its own:
    a signed 64-bit integer put together with an unsigned one becomes an Int128 (it was a
    double before Polars 2), and no other reader of a parquet file takes one."""
    wide = [name for name, dtype in frame.collect_schema().items() if dtype in (pl.Int128, pl.UInt128)]
    return frame.with_columns(pl.col(wide).cast(pl.Decimal(38, 0))) if wide else frame


# a moment written in text, up to its seconds and their fraction: what follows them (a «Z», an
# offset, « UTC») is dropped and the clock time kept
_MOMENT = r"^([^T]+T\d{1,2}:\d{1,2}(?::\d{1,2}(?:\.\d{1,9})?)?)"


def is_datetime(dtype: Any) -> bool:
    return isinstance(dtype, pl.Datetime) or dtype == pl.Datetime


def text_to_temporal(text: pl.Expr, target: Any) -> pl.Expr:
    """An ISO text as a date or a datetime, NULL when it is not one (from Polars 2 a cast no
    longer takes a text to them). The forms are given one by one: Polars' own parser without
    a format guesses it from the first values of a column, so the same text would be a date
    or a NULL depending on its neighbours."""
    if target == pl.Date:
        return text.str.to_date("%Y-%m-%d", strict=False)
    unit = getattr(target, "time_unit", None) or "us"
    # "2024-01-05 10:30:00" (a space) is as good as "2024-01-05T10:30:00"
    moment = text.str.replace(r"^(\S+-\d{1,2})\s+", "${1}T").str.extract(_MOMENT)
    return pl.coalesce(
        moment.str.to_datetime("%Y-%m-%dT%H:%M:%S%.f", time_unit=unit, strict=False),
        moment.str.to_datetime("%Y-%m-%dT%H:%M", time_unit=unit, strict=False),
        text.str.to_date("%Y-%m-%d", strict=False).cast(pl.Datetime(unit)),  # a day alone: its midnight
    )


def text_to_temporal_or_error(text: pl.Expr, target: Any, shown: str) -> pl.Expr:
    """`text_to_temporal`, refused when a text is not a date: what a strict cast of a text did
    before Polars 2. `shown` is what the message calls the text (its column)."""
    def check(series: list[pl.Series]) -> pl.Series:
        text, made = series
        lost = text.filter(made.is_null() & text.is_not_null())
        if len(lost):
            raise pl.exceptions.InvalidOperationError(
                f"conversion from text to {'date' if target == pl.Date else 'datetime'} failed in "
                f"'{shown}' for {len(lost)} out of {len(text)} values: {lost.head(5).to_list()}")
        return made

    made = pl.Date if target == pl.Date else pl.Datetime(getattr(target, "time_unit", None) or "us")
    return pl.map_batches([text, text_to_temporal(text, target)], check, return_dtype=made, is_elementwise=True)
