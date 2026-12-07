package api

import (
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/apidocs"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/dataapis"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/dataapiwire"
)

// The reference of the data APIs (see openapi_registry.go). These types describe what the
// handlers write as maps; the shapes that are structs there are drawn from those.

type dataAPIRuntimeLimits struct {
	MinCPU      string `json:"min_cpu"`
	MaxCPU      string `json:"max_cpu"`
	MinMemory   string `json:"min_memory"`
	MaxMemory   string `json:"max_memory"`
	MaxReplicas int    `json:"max_replicas"`
}

// dataAPIXmlaLimits is what the pages learn of the XMLA interface: the caps only when it is on.
type dataAPIXmlaLimits struct {
	Enabled       bool `json:"enabled"`
	MaxCells      int  `json:"max_cells,omitempty"`
	MaxTuples     int  `json:"max_tuples,omitempty"`
	MaxMembers    int  `json:"max_members,omitempty"`
	KeepRefused   bool `json:"keep_refused,omitempty"`
	InsecureBasic bool `json:"insecure_basic,omitempty"`
}

// dataAPILimitsOut is GET /data-apis/limits. Where the data APIs are not offered only `enabled`
// and `reason` are there.
type dataAPILimitsOut struct {
	Enabled bool `json:"enabled"`
	// "kubernetes" (no scripting environments), "disabled" (DATA_API__ENABLED is off), or ""
	Reason           string                `json:"reason"`
	Count            int                   `json:"count,omitempty"`
	MaxAPIs          int                   `json:"max_apis,omitempty"`
	MaxTotalReplicas int                   `json:"max_total_replicas,omitempty"`
	RuntimeLimits    *dataAPIRuntimeLimits `json:"runtime_limits,omitempty"`
	KeyMaxDays       int                   `json:"key_max_days,omitempty"`
	KeyDefaultRate   int                   `json:"key_default_rate,omitempty"`
	KeyMaxRate       int                   `json:"key_max_rate,omitempty"`
	MaxGraceDays     int                   `json:"max_grace_days,omitempty"`
	DefaultPage      int                   `json:"default_page,omitempty"`
	MaxPage          int                   `json:"max_page,omitempty"`
	Operators        []string              `json:"operators,omitempty"`
	DefaultRuntime   *dataapis.Runtime     `json:"default_runtime,omitempty"`
	// where the other systems call: the public address, or the host the data APIs are published on
	BaseURL string             `json:"base_url,omitempty"`
	Host    string             `json:"host,omitempty"`
	Xmla    *dataAPIXmlaLimits `json:"xmla,omitempty"`
}

// dataAPIKeyCreatedOut is the 201 of POST …/keys: the secret is shown once.
type dataAPIKeyCreatedOut struct {
	Key    dataAPIKeyOut `json:"key"`
	Secret string        `json:"secret"`
}

// dataAPIKeyRenewedOut is the 201 of POST …/renew: the new key, and the old one as it is now.
type dataAPIKeyRenewedOut struct {
	Key      dataAPIKeyOut `json:"key"`
	Secret   string        `json:"secret"`
	Replaced dataAPIKeyOut `json:"replaced"`
}

// dataAPIAdminListOut is GET /admin/data-apis.
type dataAPIAdminListOut struct {
	Enabled          bool                 `json:"enabled"`
	Reason           string               `json:"reason"`
	MaxAPIs          int                  `json:"max_apis"`
	MaxTotalReplicas int                  `json:"max_total_replicas"`
	RuntimeLimits    dataAPIRuntimeLimits `json:"runtime_limits"`
	DefaultRuntime   dataapis.Runtime     `json:"default_runtime"`
	BaseURL          string               `json:"base_url"`
	Host             string               `json:"host"`
	Xmla             dataAPIXmlaLimits    `json:"xmla"`
	APIs             []dataAPIAdminOut    `json:"apis"`
}

// dataAPIUsageKept is what the usage route answers: the minutes kept, and those left out.
type dataAPIUsageKept struct {
	Kept    int `json:"kept"`
	LeftOut int `json:"left_out"`
}

// dataAPICodedRefusal is the refusal of a save: `detail` always, and `code` only where the page
// tells it apart: «runtime_admin_only», «xmla_off». The other 403 and 409 of these routes have none.
// It is what the handlers write.
type dataAPICodedRefusal struct {
	Code   string `json:"code,omitempty"`
	Detail string `json:"detail"`
}

const (
	dataAPIEverywhere = "Data APIs run on Kubernetes only: where they are not offered the lists are empty, and the routes that read or change one answer 409 " +
		"(not the keys' revocation, nor an administrator's pause and deletion). "
	dataAPISeen       = "Whoever has VIEW on the folder sees a data API (404 for the others, as if it did not exist). "
	dataAPIManage     = "Needs MANAGE on its folder (an observer alone may not), or an administrator. "
	dataAPINotOffered = "Data APIs are not offered on this installation (they need Kubernetes, and DATA_API__ENABLED)"
	dataAPIFolderless = "Data API not found, or this person may not see it"
	dataAPIInterface  = "The keys are made from the interface: an API token is refused. "
)

// dataAPIPodRefusal is what a pod with another data API's token, or none, is told.
var dataAPIPodRefusal = apidocs.Err(401, "Not the pod token of this data API")

func dataAPIErrNotOffered() apidocs.Resp { return apidocs.Err(409, dataAPINotOffered) }

func init() {
	docRoutes(
		apidocs.Op{
			Method: "GET", Path: "/data-apis/limits", Tag: "data-apis", Summary: "Get Data API Limits",
			Description: "Whether the data APIs are offered here (`enabled`, and `reason` when not; always a 200), and the caps the pages check " +
				"before the gateway does: how many, the runtime's bounds, the keys' rates and lives, the page sizes and the operators of a filter.",
			Responses: []apidocs.Resp{apidocs.OK(dataAPILimitsOut{})},
		},
		apidocs.Op{
			Method: "GET", Path: "/data-apis", Tag: "data-apis", Summary: "List Data APIs",
			Description: dataAPIEverywhere + "Every data API this person sees.",
			Responses:   []apidocs.Resp{apidocs.OK([]dataAPIOut{})},
		},
		apidocs.Op{
			Method: "GET", Path: "/projects/{project_id}/data-apis", Tag: "data-apis", Summary: "List Folder Data APIs",
			Description: dataAPIEverywhere + "The data APIs of a folder this person sees.",
			Responses:   []apidocs.Resp{apidocs.OK([]dataAPIOut{})},
		},
		apidocs.Op{
			Method: "POST", Path: "/projects/{project_id}/data-apis", Tag: "data-apis", Summary: "Create Data API",
			Description: "Makes a data API in the folder, as a draft: it answers nothing until it is activated. " + dataAPIManage +
				"Whoever makes it must be able to read the datasource of every resource. A new data API gets the default runtime: " +
				"a different one is the administrator's to set (PUT /admin/data-apis/{api_id}/runtime).",
			Body: dataAPICreateIn{}, BodyRequired: []string{"name", "slug"},
			Responses: []apidocs.Resp{
				{Code: 201, Description: "The data API", Body: dataAPIDetail{}},
				{Code: 403, Description: "No MANAGE on the folder, or a runtime that is not the default one (`code` «runtime_admin_only»)", Body: dataAPICodedRefusal{}},
				apidocs.Err(404, "No such folder"),
				{Code: 409, Description: "Data APIs are not offered here, the installation has its most data APIs, the name or address is taken, or XMLA is not offered (`code` «xmla_off»)", Body: dataAPICodedRefusal{}},
				apidocs.Err(422, "The body is not valid, or a name, address or resource is not (the detail says which)"),
			},
		},
		apidocs.Op{
			Method: "GET", Path: "/data-apis/{api_id}", Tag: "data-apis", Summary: "Get Data API",
			Description: dataAPISeen + "The data API with its resources, their datasources, its runtime and, if it would not answer now, `suspended`: why.",
			Responses:   []apidocs.Resp{apidocs.OK(dataAPIDetail{}), apidocs.Err(404, dataAPIFolderless), dataAPIErrNotOffered()},
		},
		apidocs.Op{
			Method: "PATCH", Path: "/data-apis/{api_id}", Tag: "data-apis", Summary: "Update Data API",
			Description: dataAPIManage + "Only what is sent changes. A change of what it publishes is a new version. The runtime may come " +
				"back as it is (the page sends the whole document); a different one is refused. The address of an active data API does not change: pause it first. " +
				"`project_id` moves it to another folder, where the person needs MANAGE too (404 when that folder does not exist).",
			Body: dataAPIUpdateIn{},
			Responses: []apidocs.Resp{
				apidocs.OK(dataAPIDetail{}),
				{Code: 403, Description: "No MANAGE on the folder, or a runtime that differs (`code` «runtime_admin_only»)", Body: dataAPICodedRefusal{}},
				apidocs.Err(404, dataAPIFolderless+", or the folder it is moved to does not exist"),
				{Code: 409, Description: "Not offered here, the name or address is taken, the address of an active data API, or XMLA is not offered (`code` «xmla_off»)", Body: dataAPICodedRefusal{}},
				apidocs.Err(422, "The body is not valid, or a name, address or resource is not"),
			},
		},
		apidocs.Op{
			Method: "DELETE", Path: "/data-apis/{api_id}", Tag: "data-apis", Summary: "Delete Data API",
			Description: dataAPIManage + "It goes to the trash with its versions, resources and keys (for good at once where the trash keeps nothing: 0 days); " +
				"its pods are removed within a round of the reconcile loop.",
			Responses: []apidocs.Resp{apidocs.NoContent(), apidocs.Err(403, "No MANAGE on the folder"), apidocs.Err(404, dataAPIFolderless), dataAPIErrNotOffered()},
		},
		apidocs.Op{
			Method: "POST", Path: "/data-apis/{api_id}/duplicate", Tag: "data-apis", Summary: "Duplicate Data API",
			Description: dataAPIManage + "A copy in the same folder: a draft with no keys and the default runtime, made by whoever copies it " +
				"(who must read every datasource it publishes).",
			Responses: []apidocs.Resp{
				{Code: 201, Description: "The copy", Body: dataAPIDetail{}},
				apidocs.Err(403, "No MANAGE on the folder"), apidocs.Err(404, dataAPIFolderless),
				apidocs.Err(409, "Not offered here, the installation has its most data APIs, or the name is taken"),
				apidocs.Err(422, "A datasource it publishes cannot be read by whoever copies it, or no longer fits the resources (a column is gone)"),
			},
		},
		apidocs.Op{
			Method: "POST", Path: "/data-apis/{api_id}/activate", Tag: "data-apis", Summary: "Activate Data API",
			Description: dataAPIManage + "Starts its pods (the reconcile loop makes them within a round). It needs a resource, a valid runtime within " +
				"the pods the administrator allows together, and a creator who still may manage the folder and read every datasource. " +
				"An active data API is answered as it is.",
			Responses: []apidocs.Resp{
				apidocs.OK(dataAPIDetail{}), apidocs.Err(403, "No MANAGE on the folder"), apidocs.Err(404, dataAPIFolderless),
				apidocs.Err(409, "Not offered here, no resource, an invalid runtime, too many pods together, or the creator's account or rights no longer allow it"),
			},
		},
		apidocs.Op{
			Method: "POST", Path: "/data-apis/{api_id}/pause", Tag: "data-apis", Summary: "Pause Data API",
			Description: dataAPIManage + "Its pods stop answering; its keys and versions stay.",
			Responses: []apidocs.Resp{
				apidocs.OK(dataAPIDetail{}), apidocs.Err(403, "No MANAGE on the folder"), apidocs.Err(404, dataAPIFolderless),
				apidocs.Err(409, "Not offered here, or it is not active"),
			},
		},
		apidocs.Op{
			Method: "GET", Path: "/data-apis/{api_id}/versions", Tag: "data-apis", Summary: "List Data API Versions",
			Description: dataAPISeen + "Its versions, newest first.",
			Responses:   []apidocs.Resp{apidocs.OK([]dataAPIVersionOut{}), apidocs.Err(404, dataAPIFolderless), dataAPIErrNotOffered()},
		},
		apidocs.Op{
			Method: "GET", Path: "/data-apis/{api_id}/versions/{version}", NoPathValidation: true, Tag: "data-apis", Summary: "Get Data API Version",
			Description: dataAPISeen + "What that version publishes: its resources, runtime and XMLA switch.",
			Responses:   []apidocs.Resp{apidocs.OK(dataapis.Definition{}), apidocs.Err(404, "Data API or version not found"), dataAPIErrNotOffered()},
		},
		apidocs.Op{
			Method: "POST", Path: "/data-apis/{api_id}/versions/{version}/restore", NoPathValidation: true, Tag: "data-apis", Summary: "Restore Data API Version",
			Description: dataAPIManage + "That version's resources become the newest version, checked as an edit (their columns must still be in " +
				"the datasources). The runtime stays the administrator's. Restoring the current version changes nothing.",
			Responses: []apidocs.Resp{
				apidocs.OK(dataAPIDetail{}), apidocs.Err(403, "No MANAGE on the folder"), apidocs.Err(404, "Data API or version not found"),
				apidocs.Err(409, "Not offered here, or the name or address is taken"),
				apidocs.Err(422, "The version no longer fits the datasources (a column is gone), or whoever restores it may not read one"),
			},
		},
		apidocs.Op{
			Method: "GET", Path: "/data-apis/{api_id}/keys", Tag: "data-apis", Summary: "List Data API Keys",
			Description: dataAPIManage + "Its keys with their state and their requests of the last 24 hours. A key's secret is never listed.",
			Responses:   []apidocs.Resp{apidocs.OK([]dataAPIKeyOut{}), apidocs.Err(403, "No MANAGE on the folder"), apidocs.Err(404, dataAPIFolderless), dataAPIErrNotOffered()},
		},
		apidocs.Op{
			Method: "POST", Path: "/data-apis/{api_id}/keys", Tag: "data-apis", Summary: "Create Data API Key",
			Description: dataAPIManage + dataAPIInterface + "The secret (`tdk_…`) is in the answer once and cannot be read again. " +
				"`resources` empty means every resource; `cidrs` empty means any address.",
			Body: dataAPIKeyIn{}, BodyRequired: []string{"name", "expires_at"},
			Responses: []apidocs.Resp{
				{Code: 201, Description: "The key and its secret", Body: dataAPIKeyCreatedOut{}},
				apidocs.Err(403, "Made with an API token, or no MANAGE on the folder"), apidocs.Err(404, dataAPIFolderless), dataAPIErrNotOffered(),
				apidocs.Err(422, "A name, expiry, rate, resource or address is not valid"),
			},
		},
		apidocs.Op{
			Method: "POST", Path: "/data-apis/{api_id}/keys/{key_id}/revoke", NoPathValidation: true, Tag: "data-apis", Summary: "Revoke Data API Key",
			Description: dataAPIManage + "Ends the key at once. Revoking a key that is revoked already changes nothing.",
			Responses:   []apidocs.Resp{apidocs.NoContent(), apidocs.Err(403, "No MANAGE on the folder"), apidocs.Err(404, "Data API or key not found")},
		},
		apidocs.Op{
			Method: "POST", Path: "/data-apis/{api_id}/keys/{key_id}/renew", NoPathValidation: true, Tag: "data-apis", Summary: "Renew Data API Key",
			Description: dataAPIManage + dataAPIInterface + "Makes a new key with the same name, rate, resources and addresses; the old one keeps " +
				"working for `grace_hours` (none: it stops now).",
			Body: dataAPIRenewIn{}, BodyRequired: []string{"expires_at"},
			Responses: []apidocs.Resp{
				{Code: 201, Description: "The new key, its secret, and the old key", Body: dataAPIKeyRenewedOut{}},
				apidocs.Err(403, "Made with an API token, or no MANAGE on the folder"), apidocs.Err(404, "Data API or key not found"),
				apidocs.Err(409, "Data APIs are not offered here, the key is revoked, was renewed already, or none of its resources is left"),
				apidocs.Err(422, "The expiry is missing or not valid, or the grace period is not from 0 to the most hours allowed"),
			},
		},

		// the pods
		apidocs.Op{
			Method: "GET", Path: "/internal/data-apis/{api_id}/manifest", NoPathValidation: true, Tag: "data-apis-internal", Summary: "Get Data API Manifest",
			Description: "For the pods of a data API, not for people. Every few seconds a pod asks what to serve: the definition, each " +
				"resource's data version with a short-lived link to its parquet file, the keys' hashes and the limits. A data API that is not active, " +
				"or whose creator may no longer manage it, is answered with its state only (`disabled` where the data APIs are off, `suspended` with the reason when the creator " +
				"is inactive or lacks the rights). The credential is the pod token of this very data API, " +
				"in `Authorization: Bearer`; it opens nothing else.",
			Auth:      apidocs.AuthPod,
			Responses: []apidocs.Resp{apidocs.OK(dataapiwire.Manifest{}), dataAPIPodRefusal},
		},
		apidocs.Op{
			Method: "POST", Path: "/internal/data-apis/{api_id}/usage", NoPathValidation: true, Tag: "data-apis-internal", Summary: "Report Data API Usage",
			Description: "For the pods of a data API, not for people. The counts per key and minute a pod sends with its poll (at most 4 MB), " +
				"and its own status, kept for the page. Authenticated by the pod token of this very data API.",
			Auth: apidocs.AuthPod, Body: dataapiwire.Usage{},
			Responses: []apidocs.Resp{
				apidocs.OK(dataAPIUsageKept{}), dataAPIPodRefusal, apidocs.Err(413, "A usage report is at most 4 MB"),
				apidocs.Err(422, "Not a usage report, or too many entries"),
			},
		},

		apidocs.Op{
			Method: "GET", Path: "/data-apis/{api_id}/status", Tag: "data-apis", Summary: "Get Data API Status",
			Description: dataAPISeen + "How its pods are (what the cluster says and what each pod says of itself), which version of each resource " +
				"they serve, and its traffic over the last hours.",
			Query: []apidocs.Param{{Name: "hours", Type: "integer", Enum: []any{1, 24, 168},
				Description: "The span of the traffic: 24 when missing or not one of these"}},
			Responses: []apidocs.Resp{apidocs.OK(dataAPIStatusOut{}), apidocs.Err(404, dataAPIFolderless), dataAPIErrNotOffered()},
		},
		apidocs.Op{
			Method: "GET", Path: "/data-apis/{api_id}/documentation", Tag: "data-apis", Summary: "Get Data API Documentation",
			Description: dataAPISeen + "The reference of the API as its callers see it: its address, resources, columns, filters, error codes, an " +
				"OpenAPI document of its own (`openapi`) and, when XMLA is on, its cubes. No key is needed to read it here.",
			Responses: []apidocs.Resp{apidocs.OK(dataAPIDocOut{}), apidocs.Err(404, dataAPIFolderless), dataAPIErrNotOffered()},
		},

		apidocs.Op{
			Method: "GET", Path: "/admin/data-apis", Tag: "data-apis", Summary: "List All Data APIs",
			Description: "Every data API of the installation, with its runtime, its pods, its keys and its traffic of the last 24 hours, " +
				"and the limits. For administrators, and observers (read only).",
			Responses: []apidocs.Resp{apidocs.OK(dataAPIAdminListOut{}), apidocs.Err(403, "Not an administrator or an observer")},
		},
		apidocs.Op{
			Method: "POST", Path: "/admin/data-apis/{api_id}/pause", Tag: "data-apis", Summary: "Pause Data API As Admin",
			Description: "Pauses an active data API whoever made it. It works where the data APIs are switched off too.",
			Auth:        apidocs.AuthAdmin,
			Responses:   []apidocs.Resp{apidocs.NoContent(), apidocs.Err(404, "No such data API"), apidocs.Err(409, "It is not active")},
		},
		apidocs.Op{
			Method: "DELETE", Path: "/admin/data-apis/{api_id}", Tag: "data-apis", Summary: "Delete Data API As Admin",
			Description: "Deletes a data API whoever made it; it goes to the trash (for good at once where the trash keeps nothing: 0 days). It works where the data APIs are switched off too.",
			Auth:        apidocs.AuthAdmin,
			Responses:   []apidocs.Resp{apidocs.NoContent(), apidocs.Err(404, "No such data API")},
		},
		apidocs.Op{
			Method: "PUT", Path: "/admin/data-apis/{api_id}/runtime", Tag: "data-apis", Summary: "Set Data API Runtime",
			Description: "Sets its replicas (or its autoscaling bounds), CPU and memory: the administrator's alone. A runtime that would take the " +
				"active data APIs past the pods allowed together is refused. Setting what it already is changes nothing.",
			Auth: apidocs.AuthAdmin, Body: dataapis.Runtime{}, BodyRequired: []string{"cpu", "memory"},
			Responses: []apidocs.Resp{
				apidocs.OK(dataapis.Runtime{}), apidocs.Err(404, "No such data API"),
				apidocs.Err(409, "Data APIs are not offered here, or too many pods together"),
				apidocs.Err(422, "The runtime is not valid, or the body is not JSON"),
			},
		},
	)
}
