"""The duckdb and chdb engines read the object storage in place, without downloading,
and so does Polars for what is read while someone waits (previews, counts, profiles).

A parquet on S3 is read by ranges: its footer, then only the columns and row groups
the query needs. The engines used to download every source (and every cached step)
in full before reading it: 6-14 s per preview on a 2.4 GB dataset, even for 100
rows of five columns (review of 2026-10-14).

With `STORAGE__DIRECT_READ=false`, with an endpoint the engines cannot address (one
with a path), with a key they would read as a pattern, or with a storage that is not
the real one (tests use an in-memory one), the file is downloaded as before.

DuckDB reads through its `httpfs` extension, installed in the image at build time
(backend/Dockerfile) and only loaded here, so a worker never downloads code; the
credentials are a temporary secret of each connection. chDB is ClickHouse: its
`s3()` takes the credentials from the process environment, so they never appear in
a query or in the error messages that quote one. Polars reads through its own object
store client, with the keys as options of the scan; a flow's run and an export, which
read their source whole, still download it first (a file on disk is read at the
disk's pace, and no connection is held for the minutes a run may last).

What a person waits for (previews, counts, profiles) may be read from the pod's own disk instead,
when `ENGINE__PARQUET_CACHE_DIR` is set: engine/parquet_cache.py keeps the whole files there.

Neither the Execute-SQL node nor a computed column can reach the storage: their
checks refuse table functions (app/engine/sql_guard.py, app/engine/expressions.py),
and DuckDB's SQL sandbox has no network at all.
"""
from __future__ import annotations

import logging
import os
import re
from functools import lru_cache
from urllib.parse import urlparse

import duckdb

from app.core.config import get_settings

logger = logging.getLogger(__name__)

# where the image keeps DuckDB's extensions (empty: DuckDB's default, ~/.duckdb)
EXTENSION_DIRECTORY = os.getenv("DUCKDB_EXTENSION_DIRECTORY", "")
# glob characters: in a path both engines would expand them
_GLOB = re.compile(r"[*?\[\]{}]")


def _lit(value: str) -> str:
    return "'" + str(value).replace("'", "''") + "'"


def configured() -> bool:
    """The setting allows it and the endpoint is one the engines can address."""
    settings = get_settings()
    if not settings.storage.direct_read:
        return False
    endpoint = urlparse(settings.storage.endpoint or "")
    if endpoint.path not in ("", "/"):
        logger.warning("engines download their sources: the storage endpoint has a path (%s)", endpoint.path)
        return False
    return True


def _addressable(bucket: str, key: str) -> bool:
    return not (_GLOB.search(bucket) or _GLOB.search(key))


# ── DuckDB ────────────────────────────────────────────────────────────────────
def _load_httpfs(con: duckdb.DuckDBPyConnection) -> None:
    con.execute("SET autoinstall_known_extensions = false")  # nothing downloaded at run time
    if EXTENSION_DIRECTORY:
        con.execute(f"SET extension_directory = {_lit(EXTENSION_DIRECTORY)}")
    con.execute("LOAD httpfs")


@lru_cache(maxsize=1)
def duckdb_available() -> bool:
    """Whether DuckDB reads the storage in place in this process (decided once)."""
    if not configured():
        return False
    try:
        con = duckdb.connect(":memory:")
        try:
            _load_httpfs(con)
        finally:
            con.close()
    except Exception as e:  # noqa: BLE001 — no extension: the download still works
        logger.warning("DuckDB downloads its sources: the httpfs extension does not load (%s)", e)
        return False
    return True


def duckdb_secret_sql() -> str:
    """The backend's storage credentials as a DuckDB secret for one connection."""
    st = get_settings().storage
    endpoint = urlparse(st.endpoint or "")
    parts = [
        "TYPE s3",
        f"KEY_ID {_lit(st.access_key)}",
        f"SECRET {_lit(st.secret_key.get_secret_value())}",
        f"REGION {_lit(st.region or 'us-east-1')}",
        "URL_STYLE 'path'",  # as the storage service addresses buckets
    ]
    if endpoint.netloc:  # no endpoint: AWS itself
        parts += [f"ENDPOINT {_lit(endpoint.netloc)}", f"USE_SSL {'true' if endpoint.scheme == 'https' else 'false'}"]
    return f"CREATE OR REPLACE TEMPORARY SECRET tabularia_storage ({', '.join(parts)})"


def duckdb_enable(con: duckdb.DuckDBPyConnection) -> None:
    """Lets `con` read the object storage with the backend's credentials.

    And remembers what the storage says of each file (its size, when it changed) for as long as
    the connection lives, which is one request. A chain is planned step upon step, and every
    step's planning asked about every file under it again: a chain of twenty light steps over
    two tables made 46 such requests and took 5.1 s before reading a row; remembered, 2 requests
    and 0.7 s (measured from a worker to a storage some 30 ms away). The objects the engines
    read are never rewritten in place (a dataset's key carries its version, a cached step's its
    fingerprint), and within one request one answer is the one wanted anyway."""
    _load_httpfs(con)
    con.execute(duckdb_secret_sql())
    try:
        con.execute("SET enable_http_metadata_cache = true")
    except duckdb.Error:  # a DuckDB without the setting: each planning asks, as before
        pass


def duckdb_url(bucket: str, key: str) -> str | None:
    """`s3://bucket/key`, or None for a name DuckDB would read as a pattern."""
    return f"s3://{bucket}/{key}" if _addressable(bucket, key) else None


def duckdb_urls(bucket: str, keys: list[str]) -> list[str] | None:
    """The addresses of the files that are one source (a datasource in parts: engine/parts.py),
    or None when one of them cannot be addressed: the source is then downloaded whole."""
    urls = [duckdb_url(bucket, key) for key in keys]
    return None if any(url is None for url in urls) else urls


# ── chDB ──────────────────────────────────────────────────────────────────────
@lru_cache(maxsize=1)
def chdb_available() -> bool:
    """Whether chDB reads the storage in place in this process (decided once). Its
    `s3()` finds the credentials in the environment: they are put there now, the
    same keys the storage service uses, so no query ever carries them."""
    if not configured():
        return False
    st = get_settings().storage
    if st.access_key:
        os.environ["AWS_ACCESS_KEY_ID"] = st.access_key
        os.environ["AWS_SECRET_ACCESS_KEY"] = st.secret_key.get_secret_value()
    return True


def chdb_url(bucket: str, key: str) -> str | None:
    """The object's https/http URL for `s3()`, or None for a name chDB would read as
    a pattern."""
    if not _addressable(bucket, key):
        return None
    st = get_settings().storage
    endpoint = urlparse(st.endpoint or "")
    base = f"{endpoint.scheme}://{endpoint.netloc}" if endpoint.netloc else f"https://s3.{st.region or 'us-east-1'}.amazonaws.com"
    return f"{base}/{bucket}/{key}"


def braces(names: list[str]) -> str:
    """Several names as the one pattern ClickHouse's `s3()` and `file()` read as «each of
    these»: `{a,b,c}`. The names may hold `/` (verified on the server 24.8 and on chDB); one
    name is itself. Only for names with no pattern character of their own: a manifest's parts
    are such by rule (engine/parts.py)."""
    return names[0] if len(names) == 1 else "{" + ",".join(names) + "}"


def chdb_url_of(bucket: str, keys: list[str]) -> str | None:
    """The one address of the files that are a source, for `s3()`; None when one of them
    cannot be addressed (the source is then downloaded)."""
    if not all(_addressable(bucket, key) for key in keys):
        return None
    whole = chdb_url(bucket, "")
    return None if whole is None else whole + braces(keys)


def chdb_source_sql(url: str) -> str:
    # ClickHouse reads a backslash in a literal as an escape: doubled (DuckDB's `_lit` is not enough)
    return f"SELECT * FROM s3('{url.replace(chr(92), chr(92) * 2).replace(chr(39), chr(92) + chr(39))}', 'Parquet')"


# ── Polars ────────────────────────────────────────────────────────────────────
@lru_cache(maxsize=1)
def polars_available() -> bool:
    """Whether Polars reads the storage in place in this process (decided once)."""
    return configured()


def polars_options() -> dict[str, str]:
    """The backend's storage address and keys as the options of a Polars scan."""
    st = get_settings().storage
    endpoint = urlparse(st.endpoint or "")
    options = {
        "aws_access_key_id": st.access_key,
        "aws_secret_access_key": st.secret_key.get_secret_value(),
        "aws_region": st.region or "us-east-1",
    }
    if endpoint.netloc:  # no endpoint: AWS itself
        options["aws_endpoint_url"] = f"{endpoint.scheme}://{endpoint.netloc}"
        options["aws_allow_http"] = "false" if endpoint.scheme == "https" else "true"
        options["aws_virtual_hosted_style_request"] = "false"  # as the storage service addresses buckets
    return options


def polars_url(bucket: str, key: str) -> str | None:
    """`s3://bucket/key`, or None for a name Polars would read as a pattern."""
    return f"s3://{bucket}/{key}" if _addressable(bucket, key) else None


def polars_urls(bucket: str, keys: list[str]) -> list[str] | None:
    """As `duckdb_urls`, for a Polars scan."""
    urls = [polars_url(bucket, key) for key in keys]
    return None if any(url is None for url in urls) else urls


def not_found(error: Exception) -> bool:
    """An object store's answer «no such object» (or bucket), read from its message."""
    text = str(error)
    return "404" in text or "not found" in text.lower() or "NoSuchKey" in text or "NoSuchBucket" in text
