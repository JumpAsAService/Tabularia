"""The columns of a parquet file as ClickHouse's `s3()` would infer them, worked out here from the file's footer.

`s3(url, …, 'Parquet')` with no structure makes the server read the file's footer, and ask the storage
whether the file changed, at EVERY statement that mentions it (every DESCRIBE of a question, one per operation).
With the structure written in the call (`s3(url, …, 'Parquet', 'a Nullable(Int64), …')`) it does neither. The
footer is read ONCE per process here: the keys of the sources are immutable (every refresh makes a new one).

Only the types whose inferred form is certain are written; a file with any other (a list, a struct, a decimal,
a time of day, …) gets no structure and the server infers it as it always did. The
live test (tests/test_clickhouse_structure.py) compares every mapping here with what a server infers.
"""
from __future__ import annotations

import logging
import threading
import time

logger = logging.getLogger(__name__)

_MEMO: dict[tuple[str, str], tuple[float, str | None]] = {}
_MEMO_LOCK = threading.Lock()
_TTL = 3600.0
_MAX = 2048


def _scalar(t) -> str | None:
    import pyarrow as pa

    ints = {pa.int8(): "Int8", pa.int16(): "Int16", pa.int32(): "Int32", pa.int64(): "Int64",
            pa.uint8(): "UInt8", pa.uint16(): "UInt16", pa.uint32(): "UInt32", pa.uint64(): "UInt64",
            pa.float32(): "Float32", pa.float64(): "Float64", pa.bool_(): "Bool",
            pa.string(): "String", pa.large_string(): "String", pa.date32(): "Date32"}
    if t in ints:
        return ints[t]
    if pa.types.is_timestamp(t) and t.unit in ("ms", "us", "ns"):
        # with a zone the file holds the UTC instant, and the server reads every zone as UTC: so are all the
        # date-times it writes itself, that is, every output of a run
        zone = ", 'UTC'" if t.tz else ""
        return f"DateTime64({ {'ms': 3, 'us': 6, 'ns': 9}[t.unit] }{zone})"
    return None


def structure_of_schema(schema) -> str | None:
    """«`a` Nullable(Int64), …» for an Arrow schema, or None when any column is of a type not mapped with certainty."""
    parts: list[str] = []
    for field in schema:
        ch = _scalar(field.type)
        if ch is None or "`" in field.name or "\\" in field.name or "'" in field.name:
            return None
        # every column is Nullable, a required one too (checked on 24.8: `schema_inference_make_columns_nullable`)
        parts.append(f"`{field.name}` Nullable({ch})")
    return ", ".join(parts) or None


def structure_of_object(storage, bucket: str, key: str) -> str | None:
    """The structure of one parquet object, from its footer (a ranged read of its last bytes), remembered. None for
    whatever cannot be told with certainty: the server then infers it."""
    now = time.monotonic()
    with _MEMO_LOCK:
        hit = _MEMO.get((bucket, key))
        if hit is not None and hit[0] > now:
            return hit[1]
    out: str | None = None
    try:
        from app.engine.rowcount import parquet_metadata

        meta = parquet_metadata(storage, bucket, key)
        if meta is not None:
            out = structure_of_schema(meta.schema.to_arrow_schema())
    except Exception as e:  # noqa: BLE001 - an optimisation: any doubt, the server infers
        logger.debug("no explicit structure for %s/%s: %s", bucket, key, e)
        return None
    with _MEMO_LOCK:
        if len(_MEMO) >= _MAX:
            _MEMO.clear()
        _MEMO[(bucket, key)] = (now + _TTL, out)
    return out
