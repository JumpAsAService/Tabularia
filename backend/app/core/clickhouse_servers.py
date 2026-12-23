"""The additional external ClickHouse servers (docs/specs/clickhouse-servers.md).

The one every installation may have is `settings.clickhouse_external`, engine `clickhouse`. The others are
defined in the panel only, and reach the processes with its other values (core/panel_settings.py): one entry
per server, key `clickhouse_server.<name>`, value the connection and the limits as an object, passwords as the
gateway's encrypted tokens. Nothing is inherited from the default server: a field that is missing has the
settings class's own default, never the environment's (which speaks of another machine).

The connection is the one the process started with, as the default server's: a process keeps one connection
for its life, and a server changed half way would leave the copies on one and the reads on the other. The
limits apply live.
"""
from __future__ import annotations

from typing import Any

from app.core import panel_settings
from app.core.engine_names import CLICKHOUSE, SERVER_NAME

PREFIX = "clickhouse_server."
MAX_SERVERS = 7  # and the default one
LABEL_MAX = 60
_SECTION = "clickhouse_external."

# read when the process starts
CONNECTION = {i.field: i for i in panel_settings.CLICKHOUSE_CONNECTION}
# read at every use. The last three have no entry of their own in the panel for the default server, whose
# environment sets them; an additional server has no environment
LIMITS = {i.field: i for i in panel_settings.ITEMS if i.key.startswith(_SECTION) and not i.rollout}
LIMITS.update({i.field: i for i in (
    panel_settings.Item(_SECTION + "max_memory_usage", "clickhouse", "bytes", 0, 2 ** 44),
    panel_settings.Item(_SECTION + "max_memory_usage_for_user", "clickhouse", "bytes", 0, 2 ** 44),
    panel_settings.Item(_SECTION + "query_cache_seconds", "clickhouse", "seconds", 0, 86_400),
)})
FIELDS = {**CONNECTION, **LIMITS}


def is_server_key(key: str) -> bool:
    return key.startswith(PREFIX)


def engine_id(name: str) -> str:
    return f"{CLICKHOUSE}:{name}"


def _label_problem(v: Any) -> str:
    if v is None:
        return "required"
    if not isinstance(v, str):
        return "text"
    if not v.strip():
        return "required"
    if len(v.strip()) > LABEL_MAX:
        return "too_long"
    return "" if v.isprintable() else "text"


def problems(key: str, row: Any) -> list[dict]:
    """What is wrong with one server, a code per field as `panel_settings.validate`'s. A server with a problem is
    not there at all: half a connection is not one."""
    if not SERVER_NAME.fullmatch(key[len(PREFIX):]):
        return [{"key": key, "code": "name"}]
    if not isinstance(row, dict):
        return [{"key": key, "code": "object"}]
    errors: list[dict] = []
    code = _label_problem(row.get("label"))
    if code:
        errors.append({"key": key, "field": "label", "code": code})
    if not row.get("host"):
        errors.append({"key": key, "field": "host", "code": "required"})
    for field, v in row.items():
        if field == "label" or (field == "host" and not v):
            continue
        item = FIELDS.get(field)
        error = {"code": "unknown"} if item is None else panel_settings.problem(item, v)
        if error:
            errors.append({**error, "key": key, "field": field})
    return errors


def shown(row: Any) -> Any:
    """A server as it may be shown or logged: a password is only «set» or not."""
    if not isinstance(row, dict):
        return type(row).__name__
    return {f: bool(v) if f in FIELDS and FIELDS[f].kind == "secret" else v for f, v in row.items()}


def _names() -> list[str]:
    return sorted(k[len(PREFIX):] for k in panel_settings.start_values() if is_server_key(k))


def _row(name: str) -> dict[str, Any] | None:
    """The connection this process started with, and the limits (and the label) as they are now."""
    key = PREFIX + name
    started = panel_settings.start_values().get(key)
    if started is None:
        return None
    now = panel_settings.live_value(key)
    if now is None:  # removed since: it is there until this process starts again
        return started
    return {**{f: v for f, v in started.items() if f in CONNECTION}, **{f: v for f, v in now.items() if f not in CONNECTION}}


def settings_of(row: dict[str, Any]) -> Any:
    """An accepted row as the settings the engine reads, its passwords opened."""
    from app.core.config import ClickHouseExternalSettings

    return ClickHouseExternalSettings(**{
        f: panel_settings.typed(FIELDS[f], v.strip() if FIELDS[f].kind == "str" else v) for f, v in row.items() if f in FIELDS})


def described() -> dict[str, Any]:
    """What the gateway and the panel need to know of an additional server: its fields with their limits, which of
    them wait for a restart and of what, how many servers there may be."""
    from app.core.config import ClickHouseExternalSettings

    own = {f: i.get_default(call_default_factory=True) for f, i in ClickHouseExternalSettings.model_fields.items()}
    return {
        "max": MAX_SERVERS,
        "label_max": LABEL_MAX,
        "rollout": sorted({c for i in CONNECTION.values() for c in i.rollout}),
        "fields": [{"field": f, "unit": i.unit, "kind": i.kind, "min": i.minimum, "max": i.maximum,
                    "choices": list(i.choices), "optional": i.optional, "format": i.format,
                    "connection": f in CONNECTION, "default": panel_settings.shown(i.key, own[f])}
                   for f, i in FIELDS.items()],
    }


_made: dict[str, tuple[dict, Any]] = {}  # name → (the row, its settings): made again only when the row changes


def config(name: str) -> Any:
    """A server's settings, the same class as the default's; None when this process does not know it."""
    row = _row(name)
    if row is None:
        return None
    found = _made.get(name)
    if found is not None and found[0] == row:
        return found[1]
    made = settings_of(row)
    _made[name] = (row, made)
    return made


def configs() -> dict[str, Any]:
    """Every additional server this process knows: {name: settings}."""
    return {name: cfg for name in _names() if (cfg := config(name)) is not None}


def label(name: str) -> str:
    return str((_row(name) or {}).get("label") or name).strip()
