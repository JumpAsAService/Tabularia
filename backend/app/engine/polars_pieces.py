"""A flow that saves memory on Polars (docs/specs/save-memory.md).

A join, a group by and a «remove duplicates» are divided by the hash of their keys and computed a piece at a time,
each written to a temporary file; every other heavy step is written before the next one reads it. Measured in 1 GB
on 42 million rows: all three were killed whole, all three ended in eight pieces."""
from __future__ import annotations

from typing import Any, Callable

import numpy as np
import polars as pl

from app.engine import duckdb_budget
from app.engine.dtypes import without_128_bits
from app.engine.pieces import HEAVY, pieces_for

# what a piece may weigh of the process's memory: the hash table is a few times its rows
_SHARE = 0.15
_SAMPLE_ROWS = 20_000
# `one_of_each`: a row's place, whether it stays, and how many rows are marked at once (a byte each)
_PLACE, _STAYS = "__tabularia_place", "__tabularia_stays"
_MARKED_AT_ONCE = 2**26


def _kept(lf: pl.LazyFrame, ctx) -> str:
    path = ctx.tempfile(".parquet")
    ctx.sink(without_128_bits(lf), path)
    return path


def _read(paths: str | list[str], schema: pl.Schema) -> pl.LazyFrame:
    """The files with the types the rows had: a file has no 128-bit integer."""
    lf = pl.scan_parquet(paths)
    now = lf.collect_schema()
    other = [pl.col(c).cast(t) for c, t in schema.items() if now[c] != t]
    return lf.with_columns(other) if other else lf


def computed(lf: pl.LazyFrame, ctx) -> pl.LazyFrame:
    return _read(_kept(lf, ctx), lf.collect_schema())


def step(lf: pl.LazyFrame, op_type: str, params: dict[str, Any], ctx, fn: Callable, last: bool) -> pl.LazyFrame:
    """`fn` on `lf`, its result kept in a file when it is heavy and something else follows it. A sort is kept only
    before the next heavy step: with a limit after it, it holds the first rows alone."""
    if op_type not in HEAVY:
        return fn(lf, params, ctx)
    if ctx.sorting:
        lf, ctx.sorting = computed(lf, ctx), False
    out = fn(lf, params, ctx)
    if op_type == "sort":
        ctx.sorting = True
        return out
    return out if last or ctx.in_pieces(out) else computed(out, ctx)


def _hashable(dtype: Any) -> bool:
    """Whether equal values of two frames have equal hashes: not so for a category, numbered by its own frame."""
    return dtype.is_numeric() or dtype.is_temporal() or dtype in (pl.String, pl.Boolean, pl.Binary)


def _share_of(columns: list[str], n: int, i: int) -> pl.Expr:
    """The rows of piece `i` of `n`. A float is hashed as the keys compare: -0.0 with 0.0."""
    hashed = [(pl.col(c)).hash(seed=k).fill_null(0) for k, c in enumerate(columns)]
    whole = hashed[0]
    for h in hashed[1:]:
        whole = whole.xor(h)
    return whole % n == i


def _pieces(lf: pl.LazyFrame) -> tuple[int, int]:
    """In how many pieces, and how many rows."""
    rows = lf.select(pl.len()).collect(engine="streaming").item()
    if not rows:
        return 1, 0
    sample = lf.head(_SAMPLE_ROWS).collect(engine="streaming")
    memory_mb, _ = duckdb_budget.budget()
    return pieces_for(rows * sample.estimated_size() / max(1, sample.height), memory_mb * 2**20, _SHARE), rows


def _zero_signless(lf: pl.LazyFrame, columns: list[str], schema) -> pl.LazyFrame:
    floats = [c for c in columns if schema[c].is_float()]
    return lf.with_columns(pl.col(floats) + 0.0) if floats else lf


def divided(ctx, frames: list[tuple[pl.LazyFrame, list[str]]], weighed: pl.LazyFrame, work: Callable) -> pl.LazyFrame | None:
    """`work` on each piece of `frames` (each with its keys, in the same order), read back together; None when
    the step is to be computed whole: it fits, or its keys cannot be compared by their hash."""
    schemas = [f.collect_schema() for f, _ in frames]
    kinds = [[s.get(k) for k in keys] for s, (_, keys) in zip(schemas, frames)]
    if not kinds[0] or any(k != kinds[0] for k in kinds) or not all(t is not None and _hashable(t) for t in kinds[0]):
        return None
    n, _ = _pieces(weighed)
    if n == 1:
        return None
    pieces = [work(*(_zero_signless(f, keys, s).filter(_share_of(keys, n, i)) for (f, keys), s in zip(frames, schemas)))
              for i in range(n)]
    schema = pieces[0].collect_schema()
    paths = [_kept(piece, ctx) for piece in pieces]
    out = _read(paths, schema)
    ctx.remember_pieces(out)
    return out


def one_of_each(ctx, lf: pl.LazyFrame, keys: list[str], keep: str) -> pl.LazyFrame | None:
    """The rows of `lf` without those that repeat `keys`, in their order; None when the step is to be computed whole.

    A piece holds the keys and gives the places of the rows that stay; the rows are then read once more and those taken.
    Reading back pieces of whole rows in their order took more memory than the step itself."""
    schema = lf.collect_schema()
    if not all(_hashable(schema[k]) for k in keys):
        return None
    of_keys = lf.select(keys)
    n, rows = _pieces(of_keys)
    if n == 1:
        return None
    placed = _zero_signless(of_keys, keys, schema).with_row_index(_PLACE)
    places = [_kept(placed.filter(_share_of(keys, n, i)).unique(subset=keys, keep=keep).select(_PLACE), ctx) for i in range(n)]
    marks = []
    for start in range(0, max(1, rows), _MARKED_AT_ONCE):
        stays = np.zeros(min(_MARKED_AT_ONCE, rows - start), dtype=bool)
        for path in places:
            here = pl.scan_parquet(path).filter(pl.col(_PLACE).is_between(start, start + len(stays) - 1))
            stays[here.collect(engine="streaming")[_PLACE].to_numpy() - start] = True
        marks.append(_kept(pl.LazyFrame({_STAYS: stays}), ctx))
    out = pl.concat([lf, pl.scan_parquet(marks)], how="horizontal").filter(pl.col(_STAYS)).drop(_STAYS)
    ctx.remember_pieces(out)
    return out
