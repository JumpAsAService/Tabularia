package api

import "github.com/JumpAsAService/Tabularia/gateway-go/internal/apidocs"

// The additional ClickHouse servers in the API reference (clickhouse_servers.go).

func init() {
	errs := func(rs ...apidocs.Resp) []apidocs.Resp { return rs }
	scalar := apidocs.Raw{"anyOf": []any{apidocs.Raw{"type": "string"}, apidocs.Raw{"type": "number"}, apidocs.Raw{"type": "boolean"}, apidocs.Raw{"type": "null"}}}
	form := apidocs.Raw{
		"type": "object", "required": []any{"values"},
		"properties": apidocs.Raw{"values": apidocs.Raw{"type": "object", "maxProperties": 60, "additionalProperties": scalar,
			"description": "The server's settings, by the names `fields` lists. A password left out keeps the saved one, an empty one means none."}},
	}
	name := map[string]string{"name": "string"}
	envOnly := apidocs.Err(403, "Not an administrator, or the settings of this installation come from the environment only")
	silent := apidocs.Err(503, "The engine is not answering, or is too old to have several servers: nothing changed")
	wrong := apidocs.Resp{Code: 422, Description: "The name or a value is not valid: `detail.errors` says which field and why, with a code", Body: apidocs.Raw{
		"type": "object", "required": []any{"detail"},
		"properties": apidocs.Raw{"detail": apidocs.Raw{"anyOf": []any{
			apidocs.Raw{"type": "object", "required": []any{"errors"}, "properties": apidocs.Raw{"errors": apidocs.Raw{"type": "array", "items": apidocs.Raw{
				"type": "object", "required": []any{"key", "code"},
				"properties": apidocs.Raw{"key": apidocs.Raw{"type": "string"}, "field": apidocs.Raw{"type": "string"}, "code": apidocs.Raw{"type": "string"}, "limit": apidocs.Raw{"type": "number"}},
			}}}},
			apidocs.Raw{"type": "array", "items": apidocs.Raw{"type": "object"}, "description": "The body does not have the form asked for"},
		}}},
	}}

	docPatch(apidocs.Patch{
		Method: "GET", Path: "/admin/performance/warehouse",
		Query: []apidocs.Param{{Name: "engine", Description: "The ClickHouse server to read: `clickhouse` (the default one) or `clickhouse:<name>`"}},
	})
	docRoutes(
		apidocs.Op{
			Method: "GET", Path: "/admin/clickhouse-servers", Tag: "settings", Summary: "List ClickHouse Servers",
			Description: "The ClickHouse servers added next to the default one, each an engine of its own (`clickhouse:<name>`), with what uses each. " +
				"A password is never sent, only whether one is kept. `fields` says what a server is made of. Administrators and observers.",
			Responses: errs(apidocs.OK(ClickHouseServersOut{}), apidocs.Err(403, "Not an administrator or an observer"), silent),
		},
		apidocs.Op{
			Method: "PUT", Path: "/admin/clickhouse-servers/{name}", Tag: "settings", Summary: "Save ClickHouse Server", Auth: apidocs.AuthAdmin,
			Description: "Adds a server, or changes one. The name is 2 to 24 lowercase letters, digits and hyphens, starts with a letter and never changes; `label` is what people read. " +
				"A new server, or another connection, restarts the engine's processes. The tables of a server that now points elsewhere stay where they are.",
			PathTypes: name, Body: form,
			Responses: errs(apidocs.OK(ClickHouseServersOut{}), envOnly, apidocs.Err(409, "The default ClickHouse is not set yet, or another change to the settings is in progress"), wrong, silent),
		},
		apidocs.Op{
			Method: "DELETE", Path: "/admin/clickhouse-servers/{name}", Tag: "settings", Summary: "Remove ClickHouse Server", Auth: apidocs.AuthAdmin,
			Description: "Removes a server nothing uses, after dropping the copies Tabularia keeps there.",
			PathTypes:   name,
			Query:       []apidocs.Param{{Name: "leave_copies", Type: "boolean", Description: "`true`: remove it without reaching it, and leave its copies there"}},
			Responses: errs(apidocs.OK(ClickHouseServersOut{}), envOnly, apidocs.Err(404, "No such server"),
				apidocs.Resp{Code: 409, Description: "`in_use`: something still runs on it (`uses`). `copies_left`: the server did not let its copies be dropped (`error`, `database`, `prefix`)", Body: ServerInUse{}},
				silent),
		},
		apidocs.Op{
			Method: "POST", Path: "/admin/clickhouse-servers/{name}/check", Tag: "settings", Summary: "Check ClickHouse Server", Auth: apidocs.AuthAdmin,
			Description: "Tries the server with the form's values, saved or not, step by step. Nothing is written, and a failed step is still a 200.",
			PathTypes:   name, Body: form,
			Responses: errs(apidocs.OK(apidocs.Raw{"type": "object"}), wrong, silent),
		},
	)
}
