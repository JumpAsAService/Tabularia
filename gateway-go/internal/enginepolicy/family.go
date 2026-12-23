package enginepolicy

import (
	"regexp"
	"strings"
)

// serverName is the name of an additional ClickHouse server in its id, «clickhouse:<name>»
// (docs/specs/clickhouse-servers.md). No underscore: it separates the name in the server's tables.
var serverName = regexp.MustCompile(`^[a-z][a-z0-9-]{1,23}$`)

// Family is the kind of engine an id names: «clickhouse» for an additional server, the id itself for
// everything else, a malformed one included. The dialect and what the engine can do depend on it; the
// connection, the cache and the copies on the whole id. The engine's copy: backend/app/core/engine_names.py.
func Family(id string) string {
	if name, ok := strings.CutPrefix(id, "clickhouse:"); ok && serverName.MatchString(name) {
		return "clickhouse"
	}
	return id
}
