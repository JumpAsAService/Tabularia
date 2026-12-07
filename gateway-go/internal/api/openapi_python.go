package api

import "github.com/JumpAsAService/Tabularia/gateway-go/internal/apidocs"

// Python routes the Go gateway answers in ways the FastAPI schema does not say (see
// openapi_registry.go: a Patch changes them, an Op may not).

// conflictOut is a 409 whose `detail` is a text, or an object that names what holds the way
// (a datasource's readers).
var conflictOut = apidocs.Raw{
	"type": "object", "required": []any{"detail"},
	"properties": apidocs.Raw{"detail": apidocs.Raw{"anyOf": []any{apidocs.Raw{"type": "string"}, apidocs.Raw{"type": "object"}}}},
}

func init() {
	held := func(path, what string) apidocs.Patch {
		return apidocs.Patch{Method: "DELETE", Path: path, Responses: []apidocs.Resp{
			{Code: 409, Description: what, Body: conflictOut}}}
	}
	docPatch(
		held("/connections/{conn_id}", "Something still uses the connection: datasources, consumers of a stream, flow notices, data contracts"),
		held("/datasources/{ds_id}", "Something still reads or uses the datasource: flows, groups, reports, dashboards, a consumer of a stream, data APIs, saved views"),
		held("/flow-groups/{group_id}", "The flow group is queued or running"),
		held("/flows/{flow_id}", "The flow comes from Git: it is deleted in the repository"),
		held("/projects/{project_id}", "The folder still contains objects: move or delete them first"),
	)
}
