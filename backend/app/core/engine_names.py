"""What an engine's id says (docs/specs/clickhouse-servers.md).

`clickhouse` is the external ClickHouse every installation may have; an additional server is
`clickhouse:<name>`. The dialect and what the engine can do depend on the FAMILY; the cache, the
copies and the connection on the whole id. Every comparison about the former asks `engine_family`.

Here and not in `app.engine`, so that the compiler of the semantic models can read it without
loading the engines. The gateway's copy: gateway-go/internal/enginepolicy/family.go.
"""
from __future__ import annotations

import re

CLICKHOUSE = "clickhouse"
# no underscore: it separates the name in the tables of a server, so no server's prefix can be the
# beginning of another's
SERVER_NAME = re.compile(r"[a-z][a-z0-9-]{1,23}")


def server_name(engine: str | None) -> str | None:
    """The name of an additional ClickHouse server; None for every other id, a malformed one included."""
    family, colon, name = (engine or "").partition(":")
    return name if family == CLICKHOUSE and colon and SERVER_NAME.fullmatch(name) else None


def engine_family(engine: str) -> str:
    """`clickhouse` for an additional server, the id itself for everything else (so an unknown or
    malformed id stays unknown to whoever checks it next)."""
    return CLICKHOUSE if server_name(engine) else engine
