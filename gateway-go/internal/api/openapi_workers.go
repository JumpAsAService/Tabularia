package api

import "github.com/JumpAsAService/Tabularia/gateway-go/internal/apidocs"

// What Administration → Workers has beyond the Python gateway's (workers_memory.go).

func init() {
	docAlias(workerGroupOut{}, "app__routes__workers__GroupOut")
	docAlias(workersOut{}, "WorkersOut")
	docPatch(apidocs.Patch{Method: "PUT", Path: "/admin/workers/{kind}/scaling",
		Description: "Without an autoscaler the two bounds are the one number of pods, and must be the same."})
	kind := map[string]string{"kind": "string"}
	workers := apidocs.Resp{Code: 200, Description: "Successful Response", Body: apidocs.Raw{"$ref": "#/components/schemas/WorkersOut"}}
	off := apidocs.Err(409, "The workers are not set from the panel here, the cluster is older than Kubernetes 1.34, or another change is in progress")
	docRoutes(
		apidocs.Op{
			Method: "PUT", Path: "/admin/workers/{kind}/memory", Tag: "workers", Summary: "Set Workers Memory", Auth: apidocs.AuthAdmin,
			Description: "Sets the memory of each pod of a kind of worker (`run`, `documents` or `preview`), in bytes. The running pods take it within " +
				"seconds, without a restart; the new ones too. Not with an API token.",
			PathTypes: kind, Body: workerMemoryIn{}, BodyRequired: []string{"memory_bytes"},
			Responses: []apidocs.Resp{workers, apidocs.Err(403, "Not an administrator, or an API token"), off,
				apidocs.Resp{Code: 422, Description: "Too little or too much: `detail.errors` has a `code` (`min`, `ceiling`) and its `limit` in bytes", Body: apidocs.Raw{"type": "object"}},
				apidocs.Err(502, "The cluster refused: nothing changed")},
		},
		apidocs.Op{
			Method: "DELETE", Path: "/admin/workers/{kind}/memory", Tag: "workers", Summary: "Reset Workers Memory", Auth: apidocs.AuthAdmin,
			Description: "The pods go back to the chart's memory, within seconds and without a restart.",
			PathTypes:   kind,
			Responses:   []apidocs.Resp{workers, apidocs.Err(403, "Not an administrator, or an API token"), off},
		},
	)
}
