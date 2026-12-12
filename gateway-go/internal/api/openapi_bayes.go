package api

import (
	"encoding/json"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/apidocs"
)

// The reference of the saved Bayesian models and the runs their assistant reads (see
// openapi_registry.go).

// bayesCheckOut is the answer of a check: the program is there only when the graph is valid.
type bayesCheckOut struct {
	OK               bool            `json:"ok"`
	Findings         json.RawMessage `json:"findings"`
	Program          string          `json:"program,omitempty"`
	ProgramSHA256    string          `json:"program_sha256,omitempty"`
	Mapping          json.RawMessage `json:"mapping,omitempty"`
	DataManifest     json.RawMessage `json:"data_manifest,omitempty"`
	QuantityManifest json.RawMessage `json:"quantity_manifest,omitempty"`
	CodegenVersion   int             `json:"codegen_version,omitempty"`
	Family           string          `json:"family,omitempty"`
	SemanticHash     string          `json:"semantic_hash,omitempty"`
}

// bayesRefusedOut is the 422 of a graph with errors.
type bayesRefusedOut struct {
	Detail   string          `json:"detail"`
	Findings json.RawMessage `json:"findings"`
}

// bayesCheckIn is the body of a check: the graph, and nothing else (bayesCheckFields).
type bayesCheckIn struct {
	Graph json.RawMessage `json:"graph"`
}

// bayesCreateIn is the body of a creation (bayesCreateFields).
type bayesCreateIn struct {
	Name            *string         `json:"name"`
	Description     *string         `json:"description"`
	Graph           json.RawMessage `json:"graph"`
	TemplateID      *string         `json:"template_id"`
	TemplateVersion *int64          `json:"template_version"`
}

// bayesUpdateIn is the body of a change (bayesUpdateFields): what is sent changes, the rest stays.
type bayesUpdateIn struct {
	Name        *string         `json:"name"`
	Description *string         `json:"description"`
	ProjectID   *int64          `json:"project_id"`
	Graph       json.RawMessage `json:"graph"`
	BaseVersion *int64          `json:"base_version"`
}

// bayesStaleOut is the 409 of a save made from a version that is not the current one.
type bayesStaleOut struct {
	Detail         string `json:"detail"`
	CurrentVersion int64  `json:"current_version"`
}

// bayesInUseOut is the 409 of a deletion of a model some flows pin.
type bayesInUseOut struct {
	Detail string   `json:"detail"`
	Flows  []string `json:"flows"`
	More   int      `json:"more"`
}

// bayesUsesOut is the flows that pin a model; `hidden` counts those the caller may not open.
type bayesUsesOut struct {
	Flows  []bayesUseOut `json:"flows"`
	Hidden int           `json:"hidden"`
}

// bayesRunsOut is the latest sampling run of each node that pins a model.
type bayesRunsOut struct {
	Runs   []bayesRunListed `json:"runs"`
	Hidden int              `json:"hidden"`
}

func init() {
	const tag = "bayes-models"
	// a model that does not exist and one the caller may not see answer alike: the group's
	// «not available» is a 403 only where the route is not about one model (bayesVisible)
	notFound := apidocs.Err(404, "No such Bayesian model, or one the caller may not see")
	noFolderEdit := apidocs.Err(403, "No EDIT on the model's folder")
	unreadable := apidocs.Err(400, "The request could not be read")
	tooBig := apidocs.Err(413, "The request is larger than the graph limit plus 16 KiB")
	shape := apidocs.Err(422, "The body is not valid JSON, or has a field the route does not read")
	refused := apidocs.Resp{Code: 422, Description: "The graph has errors and cannot be saved: `findings` says which", Body: bayesRefusedOut{}}
	taken := apidocs.Err(409, "A Bayesian model of that name is already in the folder")
	docRoutes(
		apidocs.Op{
			Method: "POST", Path: "/bayes-models/check", Tag: tag, Summary: "Check Bayesian Graph",
			Description: "Checks a graph and, when it has no error, returns the Stan program it makes. Nothing is saved. " +
				"Only the body's `graph` is read; any other field is refused.",
			Body: bayesCheckIn{}, BodyRequired: []string{"graph"},
			Responses: []apidocs.Resp{apidocs.OK(bayesCheckOut{}), apidocs.Err(403, "The caller may not use the Bayesian models"),
				unreadable, tooBig, shape, apidocs.Err(422, "The request needs a graph")},
		},
		apidocs.Op{
			Method: "GET", Path: "/bayes-models", Tag: tag, Summary: "List Bayesian Models",
			Description: "Every Bayesian model in the folders the caller may view, with its compile state and how many flows pin it. " +
				"Someone who may not use the Bayesian models gets an empty list.",
			Responses: []apidocs.Resp{apidocs.OK([]bayesListedOut{})},
		},
		apidocs.Op{
			Method: "GET", Path: "/projects/{project_id}/bayes-models", Tag: tag, Summary: "List Folder Bayesian Models",
			Description: "The Bayesian models of one folder. Needs VIEW on it. Someone who may not use the Bayesian models gets an empty list.",
			Responses:   []apidocs.Resp{apidocs.OK([]bayesListedOut{}), apidocs.Err(403, "No VIEW on the folder"), apidocs.Err(404, "Folder not found")},
		},
		apidocs.Op{
			Method: "POST", Path: "/projects/{project_id}/bayes-models", Tag: tag, Summary: "Create Bayesian Model",
			Description: "Saves a graph as a new model in a folder. Needs EDIT on it. `name` and `graph` are needed; " +
				"`description`, `template_id` and `template_version` are read, any other field (`project_id` too: the folder is the path's) is refused. " +
				"A name taken in the folder is refused.",
			Body: bayesCreateIn{}, BodyRequired: []string{"name", "graph"},
			Responses: []apidocs.Resp{{Code: 201, Description: "Successful Response", Body: bayesModelDetail{}},
				apidocs.Err(403, "The caller may not use the Bayesian models, or has no EDIT on the folder"),
				apidocs.Err(404, "Folder not found"), taken, unreadable, tooBig, shape,
				apidocs.Err(422, "The request needs a name and a graph, or the template is unknown"), refused},
		},
		apidocs.Op{
			Method: "GET", Path: "/bayes-models/{model_id}", Tag: tag, Summary: "Get Bayesian Model",
			Description: "A model with its current version: graph, findings, program and manifests.",
			Responses:   []apidocs.Resp{apidocs.OK(bayesModelDetail{}), notFound},
		},
		apidocs.Op{
			Method: "PATCH", Path: "/bayes-models/{model_id}", Tag: tag, Summary: "Update Bayesian Model",
			Description: "Renames or moves the model (`project_id`: needs EDIT on the destination too), changes its description, " +
				"or saves a new version of its graph. Needs EDIT. A graph is sent with the `base_version` it was opened from: " +
				"if the model has moved on, the answer is a 409 with `current_version`. `template_id` and `template_version` are refused here.",
			Body: bayesUpdateIn{},
			Responses: []apidocs.Resp{apidocs.OK(bayesModelDetail{}), noFolderEdit,
				apidocs.Err(404, "No such Bayesian model, or one the caller may not see, or the destination folder was not found"),
				taken, {Code: 409, Description: "The model has a newer version than `base_version`", Body: bayesStaleOut{}},
				unreadable, tooBig, shape, apidocs.Err(422, "A graph is sent without its `base_version`"), refused},
		},
		apidocs.Op{
			Method: "DELETE", Path: "/bayes-models/{model_id}", Tag: tag, Summary: "Delete Bayesian Model",
			Description: "Moves the model to the trash. Needs EDIT. A model some flow pins is not deleted.",
			Responses: []apidocs.Resp{{Code: 204, Description: "Deleted"}, noFolderEdit, notFound,
				{Code: 409, Description: "A flow pins the model: the flows of folders the caller may read are named, the others counted in `more`", Body: bayesInUseOut{}}},
		},
		apidocs.Op{
			Method: "POST", Path: "/bayes-models/{model_id}/duplicate", Tag: tag, Summary: "Duplicate Bayesian Model",
			Description: "A copy of the model's current version, in the same folder, under a free name. Needs EDIT.",
			Responses: []apidocs.Resp{{Code: 201, Description: "Successful Response", Body: bayesModelDetail{}},
				noFolderEdit, notFound, apidocs.Err(409, "Another copy took the name at the same moment: try again"),
				apidocs.Err(422, "The current version's program does not pass today's checks of a program (an older generator wrote it)")},
		},
		apidocs.Op{
			Method: "GET", Path: "/bayes-models/{model_id}/versions", Tag: tag, Summary: "List Bayesian Model Versions",
			Description: "The model's versions, newest first, without their graphs.",
			Responses:   []apidocs.Resp{apidocs.OK([]bayesVersionListed{}), notFound},
		},
		apidocs.Op{
			Method: "GET", Path: "/bayes-models/{model_id}/versions/{version}", Tag: tag, Summary: "Get Bayesian Model Version",
			Description: "One version, with its graph and program. Version 0 is the current one.",
			Responses:   []apidocs.Resp{apidocs.OK(bayesVersionOut{}), apidocs.Err(404, "No such model, or one the caller may not see, or no such version")},
		},
		apidocs.Op{
			Method: "POST", Path: "/bayes-models/{model_id}/versions/{version}/restore", Tag: tag, Summary: "Restore Bayesian Model Version",
			Description: "Saves an older version as a new current one. Restoring the current version changes nothing. Needs EDIT. " +
				"Version 0 is not a version to restore.",
			Responses: []apidocs.Resp{apidocs.OK(bayesModelDetail{}), noFolderEdit,
				apidocs.Err(404, "No such model, or one the caller may not see, or no such version"),
				apidocs.Err(422, "The version's program does not pass today's checks of a program (an older generator wrote it)")},
		},
		apidocs.Op{
			Method: "POST", Path: "/bayes-models/{model_id}/versions/{version}/compile", Tag: tag, Summary: "Compile Bayesian Model Version",
			Description: "Asks for the compile of a version's program, again even when it was compiled. Needs RUN on the folder. " +
				"Version 0 is not a version to compile.",
			Responses: []apidocs.Resp{{Code: 202, Description: "The compile is queued or running", Body: bayesCompileOut{}},
				apidocs.Err(403, "No RUN on the model's folder"),
				apidocs.Err(404, "No such model, or one the caller may not see, or no such version"),
				apidocs.Err(409, "The program is already being compiled, or the compile failed or timed out (the detail says why)")},
		},
		apidocs.Op{
			Method: "GET", Path: "/bayes-models/{model_id}/uses", Tag: tag, Summary: "List Bayesian Model Uses",
			Description: "The flows and nodes that pin the model, and how many more flows the caller may not open.",
			Responses:   []apidocs.Resp{apidocs.OK(bayesUsesOut{}), notFound},
		},
		apidocs.Op{
			Method: "GET", Path: "/bayes-models/{model_id}/runs", Tag: tag, Summary: "List Bayesian Model Runs",
			Description: "For each node that pins the model, its latest successful sampling run: what the model's assistant may read.",
			Responses:   []apidocs.Resp{apidocs.OK(bayesRunsOut{}), notFound},
		},
		apidocs.Op{
			Method: "GET", Path: "/bayes-models/{model_id}/runs/{run_id}/facts", Tag: tag, Summary: "Get Bayesian Run Facts",
			Description: "The sampler's diagnostics of a run and, for each node, the worst R-hat and the least effective sample sizes.",
			Responses: []apidocs.Resp{apidocs.OK(bayesRunFacts{}),
				apidocs.Err(404, "No such model, or no such run of it that the caller may read, or its results are gone")},
		},
	)
}
