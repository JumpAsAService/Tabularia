package api

import (
	"encoding/json"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/apidocs"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/semanticmodels"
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

// semanticPublishBody is the body of a publication.
type semanticPublishBody struct {
	BaseHash *string `json:"base_hash"`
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
	readBy := apidocs.Resp{Code: 409, Description: "Reports or dashboards still read the model (a dataset whose source is `semantic_model`): the answer names the ones the caller may see and counts the others",
		Body: conflictOut}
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
				"the expressions are not read here. An attribute may carry `sort_by` (a text of at most 300 characters): the name of another attribute of the SAME table, or a date level of one (`Data.month`), that is not the attribute itself and has no `sort_by` of its own; its groups then come out in the order of that key (a month's name in the order of its number), and a problem at `attributes[i].sort_by` says what is wrong. A model that reports or dashboards read is not moved to another folder (409): they read it by the VIEW of its folder. " +
				"With Git on, renaming or moving a published model, or changing its description, rewrites its file in the repository (a commit of its own).",
			Body: semanticUpdateIn{},
			Responses: []apidocs.Resp{apidocs.OK(semanticModelDetail{}), noFolderEdit,
				apidocs.Err(404, "No such semantic model, or one the caller may not see, or the destination folder was not found"),
				taken, stale, moved, readBy, unreadable, tooBig, shape, apidocs.Err(422, "A draft is sent without its `base_hash`"), refused},
		},
		apidocs.Op{
			Method: "DELETE", Path: "/semantic-models/{model_id}", Tag: tag, Summary: "Delete Semantic Model",
			Description: "Moves the model, with its versions, to the trash. Needs EDIT. Its runs stay in the history. With Git on, a published model's file is removed from the repository; a restore writes it again. " +
				"Refused (409) while a report or a dashboard has a dataset that reads it.",
			Responses: []apidocs.Resp{{Code: 204, Description: "Deleted"}, noFolderEdit, notFound, moved, readBy},
		},
		apidocs.Op{
			Method: "POST", Path: "/semantic-models/{model_id}/publish", Tag: tag, Summary: "Publish Semantic Model",
			Description: "Freezes the draft as the next version and makes it the one consumers use, with the caller as the authority it reads with. " +
				"Needs EDIT. The draft must have its facts, and every datasource it names must be readable by the caller. " +
				"A draft equal to the version already published by the caller makes no new version. Before the version is frozen the engine " +
				"checks the model, and scans the keys of its dimensions: a problem in a formula is a 422 (`problems`, one per element) and nothing is " +
				"published; keys that repeat do not stop it, they are saved as the model's `last_check` and every answer carries them as warnings; " +
				"an engine that does not answer stops it (503): a model that was not verified is not published. " +
				"The body is optional: with the `base_hash` of the draft the caller looked at (the `draft_hash` of the model), a draft saved " +
				"by someone else since is a 409 (as a save's) and nothing is published. With Git on (Administration → Git, writing mode), the published version's file is committed to the repository " +
				"in the same transaction (a publication that changes nothing in the file makes no commit); a repository that does not answer never makes the publication fail.",
			Body: semanticPublishBody{},
			Responses: []apidocs.Resp{apidocs.OK(semanticModelDetail{}), noFolderEdit, notFound,
				apidocs.Resp{Code: 409, Description: "The draft was saved by someone else while it was being published: reload and try again",
					Body: semanticModelStaleOut{}}, moved, refused,
				apidocs.Err(422, "The engine cannot check the model"), apidocs.Err(429, "The engine is busy"), apidocs.Err(502, "The engine failed"),
				apidocs.Err(503, "The engine is not answering: the model was not published"), apidocs.Err(504, "The check took too long and was stopped"),
				apidocs.Err(500, "Internal Server Error")},
		},
		apidocs.Op{
			Method: "POST", Path: "/semantic-models/{model_id}/query", Tag: tag, Summary: "Ask Semantic Model",
			Description: "Asks the model a question in its own terms: `measures` and `attributes` by name (a date level as `Attribute.year`), " +
				"`columns`, attributes whose values become columns (a pivot: at most 500 distinct combinations, labelled as the flows' pivot; they need a measure, an attribute is in the rows or in the columns, and the sort may name only attributes of the rows; the answer's `columns` then carry a `pivot` with the combination and the measure they hold), " +
				"`filters` (`attribute`, `op`, `value` or `values`), `sort` (an attribute that has a `sort_by` is ordered by its key, in either direction; the attributes of `columns` keep the order of their values), `limit` (1 to 10000, default 1000; with columns it counts the rows of the answer). " +
				"`version` is `published` (the default: needs VIEW, and a model published at least once) or `draft` (needs EDIT). " +
				"`as` (needs EDIT: `{\"user_id\": N}` or `{\"group_id\": N}`) asks as a person or a group of the catalog to try the row rules: the tables are read with the authority " +
				"they always are, only the identity the row rules see changes (a person's login, e-mail and groups, or that group alone); the answer says whose rules it applied (`as`), " +
				"and the audit records it. A model with no row rules ignores it. A person who is not active, a group that does not exist or whose name contains an @ are a 422. " +
				"`explain` (needs EDIT, and for a published version that the caller reads every table it reads) also answers the engine's `chain`. " +
				"`measures`, `attributes` and `columns` take at most 200 names of at most 300 characters each. A read-only token may ask. A published version reads its tables with the rights of whoever " +
				"published it, checked at every question: when they can no longer read one, the answer is a 422 that says to publish again " +
				"and names no table. The draft reads with the caller's own rights. The caller's login, e-mail and groups reach the engine for " +
				"the row rules (a group named like an e-mail is not sent). `warnings` carry those of the engine and the keys that repeat in the part of `last_check` that looked at what is asked (the published version's, or the very draft's). When the caller does not read every table of a published version only the engine's words about the model and the question are passed on. " +
				"A published version in `materialized` mode is asked over the table its last run wrote when that table was written from this very version (and the model's authority still reads it); otherwise over the model's own tables. " +
				"When the model has aggregates written by that same run, the engine answers from the table that costs least among the smallest one that covers the question and the wide table (the same figures, much faster): `explain` says which aggregate in `aggregate`, and in `path` what was weighed. " +
				"`datasources` lists those read that the caller may see. The answer is never cached (`Cache-Control: private, no-store`).",
			Body: semanticAskIn{},
			Responses: []apidocs.Resp{apidocs.OK(semanticAnswerOut{}),
				apidocs.Err(403, "`draft`, `explain` or `as` without EDIT on the model's folder, or `explain` of a published version by someone who cannot read every table it reads"), notFound,
				apidocs.Err(409, "The model is not published yet (ask `draft`), or a newer question took the place of this one"),
				apidocs.Err(400, "The request could not be read"), apidocs.Err(413, "The request is larger than 4 MiB"), shape,
				apidocs.Err(422, "The version or the limit is not valid; the model or the question is wrong (the engine says what); a table can no longer be read, or the model must be published again"),
				apidocs.Resp{Code: 422, Description: "The draft has errors, or reads a datasource the caller cannot have: `problems` says which", Body: semanticModelRefusedOut{}},
				apidocs.Err(429, "The engine is busy"), apidocs.Err(502, "The engine failed"),
				apidocs.Err(503, "The engine is not answering"), apidocs.Err(504, "The question took too long and was stopped"),
				apidocs.Err(500, "Internal Server Error")},
		},
		apidocs.Op{
			Method: "POST", Path: "/semantic-models/{model_id}/query/cancel", Tag: tag, Summary: "Stop Semantic Model Question",
			Description: "Stops the caller's own question to the model that is still running (`version`: `published`, the default, or `draft`): " +
				"the engine stops it too, and the question answers 409. Only the caller's question is reached; with none running nothing happens " +
				"(`cancelled` is false).",
			Body: semanticCancelIn{},
			Responses: []apidocs.Resp{apidocs.OK(cancelledOut{}), notFound,
				apidocs.Err(400, "The request could not be read"), apidocs.Err(422, "The version is not valid"),
				apidocs.Err(502, "The engine failed"), apidocs.Err(503, "The engine is not answering"), apidocs.Err(500, "Internal Server Error")},
		},
		apidocs.Op{
			Method: "POST", Path: "/semantic-models/{model_id}/check", Tag: tag, Summary: "Check Semantic Model",
			Description: "Checks the draft (`version`: `draft`, the default) or a version (its number): the problems of its formulas and its " +
				"attributes, one per element with its path in the model (the shape of a refused save's `problems`), or the datasources it " +
				"names that the caller cannot have. With `keys` the engine also scans every dimension for keys that repeat: `keys` lists them " +
				"and `warnings` says them in words, and what repeats is saved on the model's `last_check` (answered here, whole): the `draft` part for the draft, the `published` part for the published version; a check of an older version writes nothing (`last_check` null). " +
				"Reads with the rights of the caller. Needs EDIT. Answers 200 even when there are problems.",
			Body: semanticCheckIn{},
			Responses: []apidocs.Resp{apidocs.OK(semanticCheckOut{}), noFolderEdit,
				apidocs.Err(404, "No such semantic model, or one the caller may not see, or no such version"),
				apidocs.Err(409, "A newer check took the place of this one"), apidocs.Err(400, "The request could not be read"),
				apidocs.Err(413, "The request is larger than 4 KiB"), shape, apidocs.Err(422, "The version is not `draft` nor a number, or the engine cannot check the model"),
				apidocs.Err(429, "The engine is busy"), apidocs.Err(502, "The engine failed"),
				apidocs.Err(503, "The engine is not answering"), apidocs.Err(504, "The check took too long and was stopped")},
		},
		apidocs.Op{
			Method: "GET", Path: "/semantic-models/{model_id}/used-by", Tag: tag, Summary: "Who Uses A Semantic Model",
			Description: "The dashboards and reports with a dataset on the model, and the flow groups that send them (a Pushmail cell). Only what the caller may see " +
				"by name is named (VIEW on its folder, or an administrator); `other_dashboards`, `other_reports` and `other_groups` count the rest. Computed from the " +
				"current version of each object, no engine call. Needs VIEW on the model's folder.",
			Responses: []apidocs.Resp{apidocs.OK(semanticUsedByOut{}), notFound},
		},
		apidocs.Op{
			Method: "GET", Path: "/semantic-models/{model_id}/publish-impact", Tag: tag, Summary: "What Publishing Would Change For Consumers",
			Description: "Read-only preview for the publish dialog: the dashboards and reports whose model datasets ask an attribute or a measure the DRAFT no longer has " +
				"(`change: removed`, with `renamed_to` when the draft has the same column or formula under another name, and `closest` when a name is near), or a " +
				"measure the consumer rolls up that the draft no longer adds up (`change: not_additive`, found by the engine's describe of the draft with no data read; " +
				"`additivity_checked` is false when the engine could not say, and the removed names are listed all the same). The consumers the caller may see are named, " +
				"the others counted (`other_dashboards`, `other_reports`). A model never published has no consumers. Publishing does not depend on it: it goes on all the same. Needs EDIT on the model's folder.",
			Responses: []apidocs.Resp{apidocs.OK(semanticPublishImpactOut{}), noFolderEdit, notFound},
		},
		apidocs.Op{
			Method: "GET", Path: "/semantic-models/{model_id}/ask-as", Tag: tag, Summary: "Find Who To Ask As",
			Description: "The active people and the groups a question can be asked as (`as` of the query route), found by what they are called (`q`: a part of " +
				"the e-mail or the name; people from two characters on, at most 10 of each). A group whose name contains an @ is not offered. Needs EDIT on the model.",
			Responses: []apidocs.Resp{apidocs.OK(semanticAskAsOut{}), noFolderEdit, notFound, apidocs.Err(422, "The search is longer than 100 characters")},
		},
		apidocs.Op{
			Method: "GET", Path: "/semantic-models/{model_id}/rule-writers", Tag: tag, Summary: "Who Writes A Row Rule's Permissions",
			Description: "Who can write the datasource a row rule reads its permissions from (`datasource_id`, in the query): those with EDIT on its " +
				"folder, granted there or above, whose changes decide who sees which rows. Answers `open_wider` when someone who can write it has no EDIT on the model. " +
				"The names (`people`, `groups`, at most 8 of them, `more` counts the rest; `without_edit`; the `folder`) are told only to whoever may manage the " +
				"datasource's folder (`listed`); to anyone else only `open_wider`. Needs EDIT on the model and that the caller reads the datasource.",
			Responses: []apidocs.Resp{apidocs.OK(semanticWritersOut{}), noFolderEdit,
				apidocs.Err(404, "No such semantic model, or one the caller may not see, or no such datasource, or one the caller may not read"),
				apidocs.Err(422, "`datasource_id` is missing or not a number")},
		},
		apidocs.Op{
			Method: "POST", Path: "/semantic-models/{model_id}/run", Tag: tag, Summary: "Run Semantic Model",
			Description: "Writes the wide table of the model's published version (the facts' rows with every attribute, at the facts' grain) " +
				"as a datasource of the folder the version names: the first run creates it, the following ones add versions. Needs VIEW on the model and RUN on its folder, " +
				"and EDIT on the output's folder; the tables are read, and the table written, with the rights of the caller. Only the published version is written " +
				"(409 when there is none, 422 when it is not `materialized`). A model with row rules is written only in a folder whose readers all have «*» on every rule " +
				"(422 naming who would see too much). The keys of the dimensions are checked first: a key that repeats is a warning on the run, which still writes. " +
				"When the version has aggregates, the same run writes one file for each, beside the table, from the same engine (all or none), and records where they are; questions then read whichever costs least of those that cover them. With `auto_aggregates` in the version the run also chooses and writes up to 8 more by itself, from what the model was asked in the last 30 days (`auto` in the runs' `aggregates`). " +
				"One run at a time per model (409). Answers 202 with the run, which `GET /runs/{run_id}` and `.../runs` follow.",
			Responses: []apidocs.Resp{{Code: 202, Description: "The run was started", Body: semanticRunOut{}},
				apidocs.Err(403, "No RUN on the model's folder, or no EDIT on the output's folder"), notFound,
				apidocs.Err(409, "The model is not published yet, the model is already writing its table, or the output's name is taken by a datasource that is not a written table or that the model reads"),
				apidocs.Err(422, "The published version is not materialized, reads a table the caller cannot read, has errors, or its table would be readable by people who do not see every row"),
				apidocs.Err(429, "The engine is busy"), apidocs.Err(502, "The engine failed"), apidocs.Err(503, "The engine is not answering"),
				apidocs.Err(504, "The check took too long and was stopped")},
		},
		apidocs.Op{
			Method: "GET", Path: "/semantic-models/{model_id}/runs", Tag: tag, Summary: "List Semantic Model Runs",
			Description: "The model's latest runs, newest first (`limit`, 1 to 100, default 10): who launched them, the version each wrote, the warnings of its " +
				"check (keys that repeat), the aggregates a successful run wrote with their rows, and, for a caller who may read the datasource it wrote, its rows and id. A run still going is brought up to date first.",
			Responses: []apidocs.Resp{apidocs.OK([]semanticRunOut{}), notFound, apidocs.Err(422, "The limit is not between 1 and 100")},
		},
		apidocs.Op{
			Method: "PUT", Path: "/semantic-models/{model_id}/schedule", Tag: tag, Summary: "Set Semantic Model Schedule",
			Description: "Sets the model's own schedule, a 5-field cron in the panel's time zone (no `cron`, or an empty one, clears it). The scheduler writes the table " +
				"of the published version with the rights of whoever set it; a schedule that would not write (nothing published, not materialized, no RUN or EDIT) is refused. " +
				"Publishing a version that is not materialized clears the schedule (the datasource stays). Needs RUN on the model's folder.",
			Body: semanticScheduleIn{},
			Responses: []apidocs.Resp{apidocs.OK(semanticModelDetail{}), apidocs.Err(403, "No RUN on the model's folder"), notFound,
				apidocs.Err(400, "The request could not be read"), apidocs.Err(413, "The request is larger than 4 KiB"), shape,
				apidocs.Err(422, "The cron is not valid, or the schedule would not write")},
		},
		apidocs.Op{
			Method: "POST", Path: "/semantic-models/{model_id}/duplicate", Tag: tag, Summary: "Duplicate Semantic Model",
			Description: "A copy of the model's draft, in the same folder, under a free name. The copy is not published. Needs EDIT.",
			Responses: []apidocs.Resp{{Code: 201, Description: "Successful Response", Body: semanticModelDetail{}},
				noFolderEdit, notFound, apidocs.Err(409, "Another copy took the name at the same moment: try again")},
		},
		apidocs.Op{
			Method: "GET", Path: "/semantic-models/{model_id}/export", Tag: tag, Summary: "Export Semantic Model",
			Description: "The model as a JSON file (`tabularia.semantic-model`, format version 1): its name, description and definition as the designer shows " +
				"them (the draft, or the published version `version=N`), and a label for every datasource and folder it names (kind, name, folder and, for a " +
				"datasource, the columns the model reads from it), so another installation can match them. An object the caller cannot see is listed by kind " +
				"and id, with no name. Keys sorted, no time: two exports of the same version made by the same person are the same file. The file Tabularia writes to Git is the same without `app_version`, so it changes only when the model does. Needs VIEW on the model's folder. " +
				"Sent as an attachment named after the model (`….tabularia-semantic-model.json`).",
			Responses: []apidocs.Resp{apidocs.OK(semanticmodels.File{}), notFound, apidocs.Err(422, "`version` is not a number"),
				apidocs.Err(404, "No such version")},
		},
		apidocs.Op{
			Method: "POST", Path: "/projects/{project_id}/semantic-models/import/plan", Tag: tag, Summary: "Plan Semantic Model Import",
			Description: "Reads an exported model's file and says what it would be matched to here: each datasource and folder it names is looked up " +
				"by kind, name and folder (the same name in another folder only for a datasource that is not a row rule's permissions, which is " +
				"never matched to a lone namesake), with the candidates the caller may use, the columns of the matched datasource that the model reads " +
				"and it lacks, the model of that name already in the folder (with its draft's hash), the engine, and `materialized_clash` when the table the draft would write, in the folder it is matched to, is one another model writes (the window then proposes to leave the draft live). `matches` (a reference to the id chosen, " +
				"null for «none») is applied, so that a window asks again after each choice. Writes nothing. Needs EDIT on the folder.",
			Body: semanticImportIn{}, BodyRequired: []string{"file"},
			Responses: []apidocs.Resp{apidocs.OK(semanticImportPlan{}), noFolderEdit, apidocs.Err(404, "Folder not found"), unreadable,
				apidocs.Err(413, "The file is larger than 5 MB"), refused,
				apidocs.Err(422, "The body is not valid JSON, or the file is not a model's file, or is of a later format, or its model does not pass the checks of a model (`problems`), or a choice is not an object the caller may use")},
		},
		apidocs.Op{
			Method: "POST", Path: "/projects/{project_id}/semantic-models/import", Tag: tag, Summary: "Import Semantic Model",
			Description: "Writes an exported model's file into the folder as a draft (never published), through the checks of a save. `mode` is `new` " +
				"(a model of its own, named «name (1)» when the name is taken: 201) or `replace_draft` (the draft of the model `model_id`, in this folder, " +
				"is replaced by the file's definition; its name and description stay; `base_hash` is the draft's hash the plan showed, a draft saved by someone " +
				"else since is a 409; unpublished changes are lost: 200). `matches` maps a reference of the plan to the object chosen for it; a reference it " +
				"does not mention keeps the plan's match. Every datasource must be matched (422 naming each one); the materialized folder may be null, and the " +
				"draft is then live with no table to write. Needs EDIT on the folder.",
			Body: semanticImportIn{}, BodyRequired: []string{"file", "mode"},
			Responses: []apidocs.Resp{
				{Code: 201, Description: "A new model, mode `new`", Body: semanticModelDetail{}},
				{Code: 200, Description: "The model whose draft was replaced, mode `replace_draft`", Body: semanticModelDetail{}},
				noFolderEdit, apidocs.Err(404, "No such folder or model"), taken, stale, unreadable,
				apidocs.Err(413, "The file is larger than 5 MB"), refused,
				apidocs.Err(422, "The body is not valid JSON, the mode is wrong, `model_id` or `base_hash` is missing or the model is not in this folder, the file is not a model's, or a choice is not an object the caller may use")},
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
