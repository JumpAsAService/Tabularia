package api

import "github.com/JumpAsAService/Tabularia/gateway-go/internal/apidocs"

// The reference of a flow's publication, tests, JSON file and Git, and of the engine's step
// routes that only this gateway has (see openapi_registry.go).

// stepColumnIn is a column of a step's preview, as the profile is asked about it.
type stepColumnIn struct {
	Name  string `json:"name"`
	Dtype string `json:"dtype,omitempty"`
}

// stepHistogramIn asks for a number's values spread over equal intervals.
type stepHistogramIn struct {
	Lo   float64 `json:"lo"`
	Hi   float64 `json:"hi"`
	Bins int     `json:"bins,omitempty"`
}

// countIn is the body of POST /tasks/count: the preview's chain, counted up to a cap. Its fields
// are those of the engine's CountRequest (a test keeps them together).
type countIn struct {
	Bucket     string           `json:"bucket"`
	InputKey   string           `json:"input_key"`
	Operations []map[string]any `json:"operations,omitempty"`
	Engine     string           `json:"engine,omitempty"`
	NoCache    bool             `json:"no_cache,omitempty"`
	AtMost     int64            `json:"at_most,omitempty"`
	Slot       string           `json:"slot,omitempty"`
}

// profileIn is the body of POST /tasks/profile: the engine's ProfileRequest.
type profileIn struct {
	Bucket     string           `json:"bucket"`
	InputKey   string           `json:"input_key"`
	Operations []map[string]any `json:"operations,omitempty"`
	Engine     string           `json:"engine,omitempty"`
	NoCache    bool             `json:"no_cache,omitempty"`
	Columns    []stepColumnIn   `json:"columns,omitempty"`
	Column     string           `json:"column,omitempty"`
	Histogram  *stepHistogramIn `json:"histogram,omitempty"`
	FooterOnly bool             `json:"footer_only,omitempty"`
	Slot       string           `json:"slot,omitempty"`
}

// countOut is what the engine answers a count.
type countOut struct {
	Rows   int64  `json:"rows"`
	Over   bool   `json:"over"`
	AtMost int64  `json:"at_most"`
	How    string `json:"how"`
}

// cancelledOut is what the engine answers a cancel: whether something was stopped.
type cancelledOut struct {
	Cancelled bool `json:"cancelled"`
}

// runNowOut is the answer of a queued run.
type runNowOut struct {
	Status string `json:"status"`
	FlowID int64  `json:"flow_id"`
	RunID  int64  `json:"run_id"`
}

// slotIn names the preview «Cancel» stops.
type slotIn struct {
	Slot string `json:"slot"`
}

// statReportIn asks the report of a statistics step. Its fields are the keys the gateway forwards
// (statReportKeys): nothing else of the request reaches the engine.
type statReportIn struct {
	Engine     string           `json:"engine,omitempty"`
	Bucket     string           `json:"bucket,omitempty"`
	InputKey   string           `json:"input_key,omitempty"`
	Operations []map[string]any `json:"operations,omitempty"`
	Format     string           `json:"format,omitempty"`
	Locale     string           `json:"locale,omitempty"`
	Filename   string           `json:"filename,omitempty"`
	Step       string           `json:"step,omitempty"`
}

// modelReportIn asks the report of a model step's run.
type modelReportIn struct {
	FlowID int64  `json:"flow_id"`
	NodeID any    `json:"node_id"`
	RunID  int64  `json:"run_id"`
	Format string `json:"format,omitempty"`
	Locale string `json:"locale,omitempty"`
}

// renderStartedOut is the engine's answer to a report: the task to follow as an export.
type renderStartedOut struct {
	TaskID   string `json:"task_id"`
	Filename string `json:"filename,omitempty"`
}

// engineErrs are the answers a step route that waits for the engine can have besides its own.
func engineErrs(rs ...apidocs.Resp) []apidocs.Resp {
	return append(rs,
		apidocs.Err(403, "The chain reads a source the person may not read, or one outside the engine's bucket"),
		apidocs.Err(409, "A newer request on the same `slot` took its place"),
		apidocs.Err(413, "The body is larger than 8 MB"),
		apidocs.Err(422, "The body is not valid JSON"),
		apidocs.Err(504, "The engine did not answer in time"))
}

func init() {
	errs := func(rs ...apidocs.Resp) []apidocs.Resp { return rs }
	const cantOpen = "The flow reads what the person may not (a datasource, a script, a Bayesian model)"
	docPatch(apidocs.Patch{
		Method: "POST", Path: "/flows/{flow_id}/run-now",
		Description: "Runs the flow's **published** version, never the draft: a flow nobody published answers 409. " +
			"`draft=1` is the editor's Run of a flow with control nodes: it runs the saved draft, and needs EDIT on the folder, as saving does. " +
			"Without EDIT it runs only if the draft is what is published, and answers 403 otherwise.",
		Query: []apidocs.Param{{Name: "draft", Description: "`1` or `true`: run the saved draft (the editor's Run)"}},
		Responses: []apidocs.Resp{
			{Code: 202, Description: "The orchestration is queued: poll `GET /runs/{run_id}`", Body: runNowOut{}},
			apidocs.Err(403, "No RUN on the folder; with `draft=1`, the draft has changes not published and the person has no EDIT; or the flow reads what the person may not"),
			apidocs.Err(404, "No such flow"),
			apidocs.Err(409, "The flow was never published, or it is already queued or running"),
		},
	})
	for _, path := range []string{"/flows/{flow_id}/runs", "/flows/{flow_id}/email-test"} {
		docPatch(apidocs.Patch{Method: "POST", Path: path,
			Description: "`save_memory` (boolean, optional) in the body wins over the flow's «Save memory» option; left out, the saved draft's is used."})
	}
	docRoutes(
		apidocs.Op{
			Method: "GET", Path: "/flows/{flow_id}/export", Tag: "flows", Summary: "Export Flow",
			Description: "The flow as a JSON file (`tabularia.flow`, format version 1) that names every object its definition holds by " +
				"kind, name and folder, so another installation can match them. Needs VIEW on the flow's folder. " +
				"Sent as an attachment named after the flow (`….tabularia-flow.json`).",
			Responses: errs(apidocs.OK(flowFile{}), apidocs.Err(403, "No VIEW on the flow's folder, or "+cantOpen), apidocs.Err(404, "No such flow")),
		},
		apidocs.Op{
			Method: "POST", Path: "/projects/{project_id}/flows/import/plan", Tag: "flows", Summary: "Plan Flow Import",
			Description: "Reads an exported flow's file and says what it would be matched to here: each object it names is looked up " +
				"by kind, name and folder, with the candidates the person may use. Writes nothing. Needs EDIT on the folder. " +
				"Only `file` is read; the other fields are those of the import.",
			Body: importRequest{}, BodyRequired: []string{"file"},
			Responses: errs(apidocs.OK(importPlan{}), apidocs.Err(403, "No EDIT on the folder"), apidocs.Err(404, "No such folder"),
				apidocs.Err(413, "The file is larger than 5 MB"), apidocs.Err(422, "The body is not JSON, or the file is not a flow's file (or is of a later format)")),
		},
		apidocs.Op{
			Method: "POST", Path: "/projects/{project_id}/flows/import", Tag: "flows", Summary: "Import Flow",
			Description: "Writes an exported flow's file into the folder, through the checks of a save. `mode` is `new` (a flow of its own, " +
				"renamed if the name is taken: 201) or `version` (a new draft of the flow `flow_id`, which must be in this folder: 200). " +
				"`matches` maps a reference of the plan to the object chosen for it (null: left to fix); a reference it does not mention keeps the plan's match. " +
				"Needs EDIT on the folder.",
			Body: importRequest{}, BodyRequired: []string{"file", "mode"},
			Responses: errs(
				apidocs.Resp{Code: 201, Description: "A new flow, mode `new`", Body: FlowDetail{}},
				apidocs.Resp{Code: 200, Description: "The flow that took a new draft, mode `version`", Body: FlowDetail{}},
				apidocs.Err(403, "No EDIT on the folder (or on the flow, mode `version`), or the file reads what the person may not"),
				apidocs.Err(404, "No such folder or flow"),
				apidocs.Err(409, "The flow comes from Git: it is changed in the repository"),
				apidocs.Err(413, "The file is larger than 5 MB"),
				apidocs.Err(422, "The body is not JSON, a wrong file, mode or choice, `flow_id` is missing or the flow is not in this folder, or a check of a save failed")),
		},
		apidocs.Op{
			Method: "POST", Path: "/flows/{flow_id}/publish", Tag: "flows", Summary: "Publish Flow",
			Description: "Makes the draft the published version: what the schedule, the flow groups and «Run now» run. " +
				"Needs EDIT on the flow's folder. The draft goes through the checks of a save, and the flow's tests run on it: " +
				"a failing test stops the publication (409, with the outcomes) unless an administrator gives `force_reason`. " +
				"A draft equal to the published version is not published again; the flow is answered as it is.",
			Body: publishBody{}, BodyOptional: true,
			Responses: errs(
				apidocs.OK(FlowDetail{}),
				apidocs.Err(403, "No EDIT on the flow's folder, the flow reads what the person may not, or a script or Bayesian model the draft pins is not the person's to use"),
				apidocs.Err(404, "No such flow"),
				apidocs.Resp{Code: 409, Description: "A test failed: `tests` has the outcomes and `can_force` says whether the person may publish all the same", Body: publishRefused{}},
				apidocs.Err(409, "The flow comes from Git, or someone else published it meanwhile"),
				apidocs.Err(422, "The body is not JSON, a text is longer than 500 characters, or a check of a save failed")),
		},
		apidocs.Op{
			Method: "GET", Path: "/flows/{flow_id}/tests", Tag: "flow-tests", Summary: "List Flow Tests",
			Description: "The flow's tests: rows standing in for its sources, the node checked, and what its result must be. Needs VIEW on the flow's folder.",
			Responses:   errs(apidocs.OK([]FlowTestOut{}), apidocs.Err(403, "No VIEW on the flow's folder"), apidocs.Err(404, "No such flow")),
		},
		apidocs.Op{
			Method: "POST", Path: "/flows/{flow_id}/tests", Tag: "flow-tests", Summary: "Create Flow Test",
			Description: "Adds a test: `name` and `node_id` are needed. `sources` gives test rows by source node (at most 200 rows each), " +
				"`expectations` the rules on the checked node's result (at most 100), `expected` the whole result it must have. Needs EDIT on the flow's folder.",
			Body: testBody{}, BodyRequired: []string{"name", "node_id"},
			Responses: errs(apidocs.Resp{Code: 201, Description: "Successful Response", Body: FlowTestOut{}},
				apidocs.Err(403, "No EDIT on the flow's folder"), apidocs.Err(404, "No such flow"),
				apidocs.Err(422, "No name or node, a wrong rule, the flow has no source node of a name given in `sources`, or the body is not JSON or is larger than 4 MB")),
		},
		apidocs.Op{
			Method: "POST", Path: "/flows/{flow_id}/tests/run", Tag: "flow-tests", Summary: "Run Flow Tests",
			Description: "Runs the flow's tests on its draft (one, when `test_id` is given) and records each outcome. Needs VIEW on the flow's folder. " +
				"It writes the outcomes, so a read-only token is refused.",
			Body: runTestsBody{}, BodyOptional: true,
			Responses: errs(apidocs.OK([]TestOutcome{}), apidocs.Err(403, "No VIEW on the flow's folder"),
				apidocs.Err(404, "No such flow, or the test is not this flow's"), apidocs.Err(422, "The body is not JSON")),
		},
		apidocs.Op{
			Method: "PATCH", Path: "/flow-tests/{test_id}", Tag: "flow-tests", Summary: "Update Flow Test",
			Description: "Changes what the body gives: the name, the node, the rules, the test rows of the sources it names, the expected result " +
				"(`clear_expected` drops it). A field left out is kept. Needs EDIT on the flow's folder.",
			Body: testBody{},
			Responses: errs(apidocs.OK(FlowTestOut{}), apidocs.Err(403, "No EDIT on the flow's folder"), apidocs.Err(404, "Test not found"),
				apidocs.Err(422, "A wrong rule, or the body is not JSON or is larger than 4 MB")),
		},
		apidocs.Op{
			Method: "DELETE", Path: "/flow-tests/{test_id}", Tag: "flow-tests", Summary: "Delete Flow Test",
			Description: "Deletes the test and its test rows. Needs EDIT on the flow's folder.",
			Responses:   errs(apidocs.NoContent(), apidocs.Err(403, "No EDIT on the flow's folder"), apidocs.Err(404, "Test not found")),
		},

		apidocs.Op{
			Method: "GET", Path: "/admin/git", Tag: "flow-git", Summary: "Get Git Settings",
			Description: "Where the flows are written to (or followed from) in Git, and how the queue of commits is. The token is never sent, only whether one is kept. " +
				"Administrators and observers.",
			Responses: errs(apidocs.OK(GitSettingsOut{}), apidocs.Err(403, "Not an administrator or an observer")),
		},
		apidocs.Op{
			Method: "PUT", Path: "/admin/git", Tag: "flow-git", Summary: "Update Git Settings", Auth: apidocs.AuthAdmin,
			Description: "Saves the repository's settings. `mode` is `write` (the published flows are written to the branch) or `follow` (the branch's flows are published here). " +
				"A `token` left out or empty keeps the one kept, but only for the same server. Moving to another repository, branch, folder or mode drops what waited to be written. " +
				"Every field is optional: what is left out takes its default (`main`, `git`, `tabularia`, `write`), and `url` is needed only to switch Git on.",
			Body:      gitSettingsIn{},
			Responses: errs(apidocs.OK(GitSettingsOut{}), apidocs.Err(422, "The body is not JSON, or a value is not valid")),
		},
		apidocs.Op{
			Method: "POST", Path: "/admin/git/check", Tag: "flow-git", Summary: "Check Git Connection", Auth: apidocs.AuthAdmin,
			Description: "Connects to the repository with the form's values (an empty token: the kept one) and reads the branch. Writes nothing. " +
				"A failed connection is still a 200 with `ok` false.",
			Body:      gitSettingsIn{},
			Responses: errs(apidocs.OK(gitCheckOut{}), apidocs.Err(422, "The body is not JSON, or a value is not valid")),
		},
		apidocs.Op{
			Method: "POST", Path: "/admin/git/write-all", Tag: "flow-git", Summary: "Write All Flows To Git", Auth: apidocs.AuthAdmin,
			Description: "Queues one commit that makes the folder hold exactly the published flows and the published semantic models (`.tabularia-flow.json` and `.tabularia-semantic-model.json` files).",
			Responses:   errs(apidocs.OK(GitSettingsOut{}), apidocs.Err(409, "Git is off, or this installation follows a branch")),
		},
		apidocs.Op{
			Method: "POST", Path: "/admin/git/retry", Tag: "flow-git", Summary: "Retry Git Queue", Auth: apidocs.AuthAdmin,
			Description: "What waits in the queue is tried at the next round, without the wait a failure earned.",
			Responses:   errs(apidocs.OK(GitSettingsOut{})),
		},
		apidocs.Op{
			Method: "POST", Path: "/admin/git/skip", Tag: "flow-git", Summary: "Skip Git Commit", Auth: apidocs.AuthAdmin,
			Description: "The first commit waiting is not written (the server refuses it for good: a hook, a protected branch); the ones behind it go on.",
			Responses:   errs(apidocs.OK(GitSettingsOut{}), apidocs.Err(409, "No commit is waiting")),
		},
		apidocs.Op{
			Method: "GET", Path: "/admin/git/follow", Tag: "flow-git", Summary: "Get Followed Files",
			Description: "When an installation follows a branch: its files, which are applied, waiting or in error, the objects they name that are missing here, and the map that says which object stands for each. " +
				"Administrators and observers.",
			Responses: errs(apidocs.OK(FollowOut{}), apidocs.Err(403, "Not an administrator or an observer")),
		},
		apidocs.Op{
			Method: "PUT", Path: "/admin/git/map", Tag: "flow-git", Summary: "Map Git Reference", Auth: apidocs.AuthAdmin,
			Description: "Says which object of this installation stands for one a followed file names (by kind, name and folder). A null or missing `target_id` removes the entry. " +
				"The files that name it are applied again.",
			Body: gitMapIn{}, BodyRequired: []string{"kind", "name"},
			Responses: errs(apidocs.NoContent(),
				apidocs.Err(422, "The body is not JSON, no such kind, the name is missing or too long, or the object is not in this installation")),
		},
		apidocs.Op{
			Method: "POST", Path: "/admin/git/sync", Tag: "flow-git", Summary: "Sync Followed Branch", Auth: apidocs.AuthAdmin,
			Description: "The branch is read at the next round (within seconds).",
			Responses:   errs(apidocs.OK(GitSettingsOut{}), apidocs.Err(409, "This installation follows no branch")),
		},
		apidocs.Op{
			Method: "POST", Path: "/admin/git/webhook-secret", Tag: "flow-git", Summary: "Make Git Webhook Secret", Auth: apidocs.AuthAdmin,
			Description: "Makes a new secret for `POST /git/webhook`, replacing the old one. It is answered this once and kept only encrypted.",
			Responses:   errs(apidocs.OK(gitWebhookSecretOut{})),
		},
		apidocs.Op{
			Method: "POST", Path: "/git/webhook", Tag: "flow-git", Summary: "Git Webhook", Auth: apidocs.AuthNone,
			Description: "The Git server says the followed branch moved: the branch is read at the next round. It takes no session and no API token. " +
				"The request is signed with the secret of `POST /admin/git/webhook-secret`: an HMAC-SHA256 of the body, in hex, in `X-Hub-Signature-256` " +
				"(`sha256=…`), `X-Hub-Signature` (`sha256=…`) or `X-Gitea-Signature`; or the secret itself in `X-Gitlab-Token`. " +
				"The body is read only to check the signature (at most 25 MB). An installation that follows no branch answers as to an unsigned request. " +
				"A burst of calls reads the branch once: a call wakes the next round, but the branch is not read again sooner than 10 seconds after the last reading. " +
				"At most 4 calls are checked at once; the others are answered 429 with `Retry-After`, and lose nothing, since the branch is read every minute anyway.",
			Body: apidocs.Raw{"type": "object", "description": "The Git server's own payload: not read, only signed."}, BodyOptional: true,
			Responses: errs(apidocs.NoContent(), apidocs.Err(400, "The body could not be read"),
				apidocs.Err(401, "The request is not signed with this installation's secret"), apidocs.Err(413, "The request is larger than 25 MB"),
				apidocs.Err(429, "Too many requests at once; `Retry-After` says when to try again")),
		},

		apidocs.Op{
			Method: "POST", Path: "/tasks/count", Tag: "engine", Summary: "Count Rows",
			Description: "How many rows a step gives, up to `at_most` (10 million by default): the editor's «First 100 of N rows». " +
				"The body is the chain a preview sends; it is checked as one, and its `slot` is made the person's. The answer is the engine's.",
			Body: countIn{}, BodyRequired: []string{"bucket", "input_key"},
			Responses: engineErrs(apidocs.OK(countOut{})),
		},
		apidocs.Op{
			Method: "POST", Path: "/tasks/preview/cancel", Tag: "engine", Summary: "Cancel Preview",
			Description: "«Cancel» on a slow preview or count. The slot is made the person's, so nobody stops another's.",
			Body:        slotIn{}, BodyRequired: []string{"slot"},
			Responses: errs(apidocs.OK(cancelledOut{}), apidocs.Err(413, "The body is larger than 8 MB"), apidocs.Err(422, "No slot, or the body is not valid JSON")),
		},
		apidocs.Op{
			Method: "POST", Path: "/tasks/profile", Tag: "engine", Summary: "Profile Step Columns",
			Description: "A step's column profile (nulls, distinct values, minimum and maximum) for the `columns` its preview gave, or, with `column`, " +
				"that column's most frequent values (or, with `histogram`, how its numbers spread). One of `columns` and `column` is needed. " +
				"The body is the chain a preview sends; it is checked as a preview. The answer is the engine's.",
			Body: profileIn{}, BodyRequired: []string{"bucket", "input_key"},
			Responses: engineErrs(apidocs.OK(map[string]any{})),
		},
		apidocs.Op{
			Method: "POST", Path: "/tasks/stat-report", Tag: "engine", Summary: "Start Statistics Report",
			Description: "The report of the hypothesis test a chain ends with, drawn from the rows the test writes: `svg` (the pages on screen), `pdf` or `xlsx`. " +
				"Whoever may download the step's rows may draw its report. The answer is a task to follow like an export: `GET /tasks/exports/{task_id}` and its `file`.",
			Body: statReportIn{}, BodyRequired: []string{"operations"},
			Responses: errs(apidocs.OK(renderStartedOut{}), apidocs.Err(403, "The chain reads what the person may not"),
				apidocs.Err(413, "The body is larger than 8 MB"),
				apidocs.Err(422, "No chain, the chain does not end with a statistical test, or the format is not svg, pdf or xlsx")),
		},
		apidocs.Op{
			Method: "POST", Path: "/tasks/model-report", Tag: "engine", Summary: "Start Model Report",
			Description: "The report of a model node's finished run: its results, the model and the parameters it ran with. Needs VIEW on the flow's folder. " +
				"The answer is a task to follow like an export: `GET /tasks/exports/{task_id}` and its `file`.",
			Body: modelReportIn{}, BodyRequired: []string{"flow_id", "node_id", "run_id"},
			Responses: errs(apidocs.OK(renderStartedOut{}), apidocs.Err(403, "No VIEW on the flow's folder, or "+cantOpen),
				apidocs.Err(404, "No such flow, node or run, or the run has no results to draw"),
				apidocs.Err(413, "The body is larger than 8 MB"),
				apidocs.Err(422, "flow_id, node_id or run_id is missing, or the format is not svg, pdf or xlsx")),
		},
		apidocs.Op{
			Method: "POST", Path: "/tasks/exports/{task_id}/cancel", Tag: "engine", Summary: "Cancel Export",
			Description: "A render nobody waits for any more: the engine stops the task and gives its place back. A task of another person is answered as if it did not exist.",
			PathTypes:   map[string]string{"task_id": "string"},
			Responses:   errs(apidocs.OK(cancelledOut{}), apidocs.Err(404, "Export not found")),
		},
	)
}
