package enginepolicy

import (
	"context"
	"sort"
	"strings"
)

// ServerPrefix begins the key of an additional ClickHouse server in engine_settings: one row per server, its
// connection as JSON (docs/specs/clickhouse-servers.md).
const ServerPrefix = "clickhouse_server."

// ServerName says whether a name can be a server's.
func ServerName(name string) bool { return serverName.MatchString(name) }

// ServerID is the engine's id of a server.
func ServerID(name string) string { return "clickhouse:" + name }

// Servers are the ids of the additional servers the administrator defined, in order.
func Servers(ctx context.Context, q Querier) ([]string, error) {
	rows, err := q.Query(ctx, `SELECT key FROM engine_settings WHERE starts_with(key, $1) ORDER BY key`, ServerPrefix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, err
		}
		out = append(out, ServerID(strings.TrimPrefix(key, ServerPrefix)))
	}
	return out, rows.Err()
}

// All is every engine there is here: the known ones, then the additional servers.
func All(ctx context.Context, q Querier) ([]string, error) {
	servers, err := Servers(ctx, q)
	if err != nil {
		return nil, err
	}
	return append(append([]string{}, Known...), servers...), nil
}

// CanBe says whether an id is one an engine may have: a known one, or an additional server's, defined here or not.
// What is saved is held to this alone: whether the server is here is said when it is used, as for an engine the
// administrator stopped since.
func CanBe(id string) bool { return IsKnown(Family(id)) }

// Sorted is `ids` in alphabetical order, less the ones given.
func Sorted(ids []string, except map[string]bool) []string {
	var out []string
	for _, id := range ids {
		if !except[id] {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}
