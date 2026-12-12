package api

import (
	"encoding/json"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/apidocs"
)

// The reference of the semantic models (see openapi_registry.go).

// semanticCreateIn is the body of a creation (semanticCreateFields).
type semanticCreateIn struct {
	Name        *string         `json:"name"`
	Description *string         `json:"description"`
	Model       json.RawMessage `json:"model"`
}

// semanticUpdateIn is the body of a change (semanticUpdateFields): what is sent changes, the rest stays.
type semanticUpdateIn struct {
	Name        *string         `json:"name"`
	Description *string         `json:"description"`
	ProjectID   *int64          `json:"project_id"`
	Model       json.RawMessage `json:"model"`
	BaseHash    *string         `json:"base_hash"`
}

func init() {
	const tag = "semantic-models"
	// a model that does not exist and one the caller may not see answer alike
	notFound := apidocs.Err(404, "No such semantic model, or one the caller may not see")
	noFolderEdit := apidocs.Err(403, "No EDIT on the model's folder")
	unreadable := apidocs.Err(400, "The request could not be read")
	tooBig := apidocs.Err(413, "The request is larger than the model's limit (1 MiB) plus 16 KiB")
	shape := apidocs.Err(422, "The body is not valid JSON, or has a field the route does not read")
	refused := apidocs.Resp{Code: 422, Description: "The model has errors and cannot be saved: `problems` says which, one per element, with its path in the model", Body: semanticModelRefusedOut{}}
	taken := apidocs.Err(409, "A semantic model of that name is already in the folder")
	moved := apidocs.Err(409, "The model was moved to another folder meanwhile: try again")
	stale := apidocs.Resp{Code: 409, Description: "The draft was saved by someone else since the `base_hash` it was opened from", Body: semanticModelStaleOut{}}
	docRoutes(
		apidocs.Op{
			Method: "GET", Path: "/semantic-models", Tag: tag, Summary: "List Semantic Models",
			Description: "Every semantic model in the folders the caller may view, by name, without its draft.",
			Responses:   []apidocs.Resp{apidocs.OK([]semanticModelOut{})},
		},
		apidocs.Op{
			Method: "GET", Path: "/projects/{project_id}/semantic-models", Tag: tag, Summary: "List Folder Semantic Models",
			Description: "The semantic models of one folder. Needs VIEW on it.",
			Responses:   []apidocs.Resp{apidocs.OK([]semanticModelOut{}), apidocs.Err(403, "No VIEW on the folder"), apidocs.Err(404, "Folder not found")},
		},
		apidocs.Op{
			Method: "POST", Path: "/projects/{project_id}/semantic-models", Tag: tag, Summary: "Create Semantic Model",
			Description: "Makes a semantic model in a folder, not yet published. Needs EDIT on it. `name` is needed; `description` and " +
				"`model` (the first draft: without it the draft is empty, with no table) are read, any other field (`project_id` too: " +
				"the folder is the path's) is refused. A name taken in the folder is refused.",
			Body: semanticCreateIn{}, BodyRequired: []string{"name"},
			Responses: []apidocs.Resp{{Code: 201, Description: "Successful Response", Body: semanticModelDetail{}},
				noFolderEdit, apidocs.Err(404, "Folder not found"), taken, unreadable, tooBig, shape,
				apidocs.Err(422, "The request needs a name"), refused},
		},
		apidocs.Op{
			Method: "GET", Path: "/semantic-models/{model_id}", Tag: tag, Summary: "Get Semantic Model",
			Description: "A model with its draft (`model`) and the `draft_hash` a save of the draft sends back as `base_hash`. " +
				"`state` is `draft` (never published), `published` or `modified` (the draft differs from the published version).",
			Responses: []apidocs.Resp{apidocs.OK(semanticModelDetail{}), notFound},
		},
		apidocs.Op{
			Method: "PATCH", Path: "/semantic-models/{model_id}", Tag: tag, Summary: "Update Semantic Model",
			Description: "Renames or moves the model (`project_id`: needs EDIT on the destination too, and reading every datasource its draft and its published version read), changes its description, " +
				"or saves its draft (`model`, with the `base_hash` it was opened from: if someone saved another draft since, the answer is a 409). " +
				"Needs EDIT. A draft is checked in its shape, and every datasource it names must exist and be readable by the caller; " +
				"the expressions are not read here.",
			Body: semanticUpdateIn{},
			Responses: []apidocs.Resp{apidocs.OK(semanticModelDetail{}), noFolderEdit,
				apidocs.Err(404, "No such semantic model, or one the caller may not see, or the destination folder was not found"),
				taken, stale, moved, unreadable, tooBig, shape, apidocs.Err(422, "A draft is sent without its `base_hash`"), refused},
		},
		apidocs.Op{
			Method: "DELETE", Path: "/semantic-models/{model_id}", Tag: tag, Summary: "Delete Semantic Model",
			Description: "Moves the model, with its versions, to the trash. Needs EDIT. Its runs stay in the history.",
			Responses:   []apidocs.Resp{{Code: 204, Description: "Deleted"}, noFolderEdit, notFound, moved},
		},
		apidocs.Op{
			Method: "POST", Path: "/semantic-models/{model_id}/publish", Tag: tag, Summary: "Publish Semantic Model",
			Description: "Freezes the draft as the next version and makes it the one consumers use, with the caller as the authority it reads with. " +
				"Needs EDIT. The draft must have its facts, and every datasource it names must be readable by the caller. " +
				"A draft equal to the version already published by the caller makes no new version.",
			Responses: []apidocs.Resp{apidocs.OK(semanticModelDetail{}), noFolderEdit, notFound,
				apidocs.Resp{Code: 409, Description: "The draft was saved by someone else while it was being published: reload and try again",
					Body: semanticModelStaleOut{}}, moved, refused},
		},
		apidocs.Op{
			Method: "POST", Path: "/semantic-models/{model_id}/duplicate", Tag: tag, Summary: "Duplicate Semantic Model",
			Description: "A copy of the model's draft, in the same folder, under a free name. The copy is not published. Needs EDIT.",
			Responses: []apidocs.Resp{{Code: 201, Description: "Successful Response", Body: semanticModelDetail{}},
				noFolderEdit, notFound, apidocs.Err(409, "Another copy took the name at the same moment: try again")},
		},
		apidocs.Op{
			Method: "GET", Path: "/semantic-models/{model_id}/versions", Tag: tag, Summary: "List Semantic Model Versions",
			Description: "The published versions, newest first, without their models.",
			Responses:   []apidocs.Resp{apidocs.OK([]semanticVersionListed{}), notFound},
		},
		apidocs.Op{
			Method: "GET", Path: "/semantic-models/{model_id}/versions/{version}", Tag: tag, Summary: "Get Semantic Model Version",
			Description: "One published version, with its model.",
			Responses:   []apidocs.Resp{apidocs.OK(semanticVersionOut{}), apidocs.Err(404, "No such model, or one the caller may not see, or no such version")},
		},
		apidocs.Op{
			Method: "POST", Path: "/semantic-models/{model_id}/versions/{version}/restore", Tag: tag, Summary: "Restore Semantic Model Version",
			Description: "Puts an older version's model into the draft, as it was published. What is published stays as it was until " +
				"the draft is published. Needs EDIT.",
			Responses: []apidocs.Resp{apidocs.OK(semanticModelDetail{}), noFolderEdit,
				apidocs.Err(404, "No such model, or one the caller may not see, or no such version"), moved},
		},
	)
}
