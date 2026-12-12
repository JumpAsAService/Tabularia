package trash

import "sort"

// Schedule is a kind's schedule: the column of its cron and the one of its next time.
type Schedule struct{ Spec, Next string }

// Kind is a kind of object the trash keeps, with what its deletion does to every table that
// refers to its own. The handler's statements are the truth; these lists are what a test
// compares with the schema, so that a table added later that refers to one of these fails
// until somebody decides what a deletion does with it (TestNothingRefersToAKeptTableUnsaid).
type Kind struct {
	// Name is trash_items.kind and the audit's target type
	Name string
	// Audit is the prefix of its audit actions: «script» in script.delete
	Audit string
	// Label is the kind in a sentence
	Label string
	// Table is the object's own; Folder the column that holds its folder
	Table, Folder string
	// Kept are the tables whose rows leave with the object and come back with it, its own first
	Kept []string
	// Cut are the «table.column» emptied by its deletion and tied again by its restore
	Cut []string
	// Moment are the tables whose rows leave with it for good: they are of the moment
	Moment []string
	// Refuses are the «table.column» a row of which refuses its deletion
	Refuses []string
	// Restricted are the «table.column» the database itself holds the object by, with no row
	// possible yet (nothing in the product makes one)
	Restricted []string
	// Left are the «table.column» that name the object with no key and that its deletion
	// leaves as they are, today as before the trash: they name it again when it is restored
	Left []string
	// Suffix is how a column that names an object of this kind ends («connection_id»), and
	// NotMine the «table.column» that end so and name something else
	Suffix  string
	NotMine []string

	Schedules []Schedule
	// Taken are the sentences of what cannot be had twice beside the name in the folder: a
	// part of the constraint's name, and what to say when the restore meets it
	Taken map[string]string
	// Follows are the «table.column» of rows that leave with the row they name though no key
	// says «deleted with it»: the handler deletes both. One whose target does not come back
	// does not either.
	Follows []string
	// Tidy are statements run after a restore, with the object's id as $1: what the catalog
	// would not hold had the object never left
	Tidy []string
	// Runs is the column of `runs` that names an object of this kind when its runs leave with
	// it: one still open then comes back closed
	Runs string
}

var kinds = map[string]*Kind{}

func register(k *Kind) {
	if k.Audit == "" {
		k.Audit = k.Name
	}
	if k.Folder == "" {
		k.Folder = "project_id"
	}
	if len(k.Kept) == 0 || k.Kept[0] != k.Table {
		panic("trash: the kind's own table is the first it keeps: " + k.Name)
	}
	kinds[k.Name] = k
}

// KindOf is a kind by its name; nil: not one the trash keeps.
func KindOf(name string) *Kind { return kinds[name] }

// Kinds are the kinds the trash keeps, by name.
func Kinds() []*Kind {
	out := make([]*Kind, 0, len(kinds))
	for _, k := range kinds {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func init() {
	register(&Kind{Name: "saved_view", Label: "saved view", Table: "saved_views", Kept: []string{"saved_views"}, Suffix: "view_id"})
	register(&Kind{Name: "connection", Label: "connection", Table: "connections", Kept: []string{"connections"},
		Suffix: "connection_id",
		// (a contract's notices name their connection with no key: the handler holds it all the same)
		Refuses: []string{"datasources.connection_id", "flows.notify_connection_id", "data_contracts.notify_connection_id",
			"stream_consumers.connection_id"},
		// a run names the MLflow server it logged to, with no key: a record of what happened
		Left: []string{"runs.mlflow_connection_id"}})

	// docs/specs/trash-versioned.md
	for _, k := range []string{"report", "dashboard"} {
		register(&Kind{Name: k, Label: k, Table: k + "s", Suffix: k + "_id",
			// its share links leave and come back with it; their sessions are of the moment
			Kept: []string{k + "s", k + "_versions", k + "_views", "share_links"}, Moment: []string{"share_link_sessions"}})
	}
	register(&Kind{Name: "saved_script", Audit: "script", Label: "script", Table: "saved_scripts", Suffix: "script_id",
		Kept: []string{"saved_scripts", "saved_script_versions"}, Cut: []string{"runs.saved_script_id"},
		NotMine:   []string{"sql_script_versions.script_id", "runs.sql_script_id"},
		Schedules: []Schedule{{Spec: "run_schedule", Next: "next_run_at"}}})
	register(&Kind{Name: "sql_script", Label: "SQL script", Table: "sql_scripts", Suffix: "script_id",
		Kept: []string{"sql_scripts", "sql_script_versions"}, Cut: []string{"runs.sql_script_id"},
		NotMine:   []string{"saved_script_versions.script_id", "runs.saved_script_id"},
		Schedules: []Schedule{{Spec: "run_schedule", Next: "next_run_at"}}})
	register(&Kind{Name: "bayes_model", Label: "Bayesian model", Table: "bayes_models",
		Kept: []string{"bayes_models", "bayes_model_versions"},
		// a compiled binary is a cache by its program's hash; it names the model that asked for it
		Left: []string{"bayes_binaries.model_id"}})
	// docs/specs/semantic-models.md: its runs stay in the history, no longer attached to it; the
	// datasource a materialized model wrote is the person's own and stays
	register(&Kind{Name: "semantic_model", Label: "semantic model", Table: "semantic_models", Suffix: "semantic_model_id",
		Kept: []string{"semantic_models", "semantic_model_versions"}, Cut: []string{"runs.semantic_model_id"},
		Schedules: []Schedule{{Spec: "run_schedule", Next: "next_run_at"}}})
	// docs/specs/trash-datasources.md
	register(&Kind{Name: "datasource", Label: "datasource", Table: "datasources", Suffix: "datasource_id",
		// notebook_reads leaves by its key; the contract and its history by the handler
		Kept: []string{"datasources", "notebook_reads", "data_contracts", "data_contract_versions", "data_contract_results"},
		Cut:  []string{"runs.datasource_id"},
		Refuses: []string{"saved_views.datasource_id", "data_api_resources.datasource_id", "stream_consumers.datasource_id",
			"stream_consumers.rejects_datasource_id"},
		// a materialized semantic model names the datasource its last run wrote, with no key: the
		// next run makes it again if it is gone
		Left:      []string{"semantic_models.materialized_datasource_id"},
		Schedules: []Schedule{{Spec: "refresh_schedule", Next: "next_refresh_at"}}})

	// docs/specs/trash-folders.md
	folder := &Kind{Name: "folder", Label: "folder", Table: "projects", Folder: "parent_id", Suffix: "project_id",
		Kept: []string{"projects", "permissions"}, Cut: []string{"runs.publish_project_id"},
		// a subfolder, a webhook limited to it, an object of any kind: the folder must be empty
		Refuses: []string{"projects.parent_id", "webhooks.project_id"},
		// the assistant's work area names the folder of the flow it drafts; it goes by its age
		Left: []string{"agent_drafts.project_id"},
		// deleting a user or a group deletes their permissions: one whose subject went meanwhile
		// came back with neither
		Tidy: []string{`DELETE FROM permissions WHERE project_id = $1 AND user_id IS NULL AND group_id IS NULL`}}
	for _, table := range []string{"flows", "datasources", "connections", "saved_views", "flow_groups", "saved_scripts", "sql_scripts",
		"notebooks", "reports", "dashboards", "data_apis", "bayes_models", "stream_consumers", "semantic_models"} {
		folder.Refuses = append(folder.Refuses, table+".project_id")
	}
	register(folder)

	// docs/specs/trash-data-apis.md
	register(&Kind{Name: "data_api", Label: "data API", Table: "data_apis", Suffix: "data_api_id",
		Kept:   []string{"data_apis", "data_api_versions", "data_api_resources", "data_api_keys", "data_api_usage"},
		Moment: []string{"data_api_status", "data_api_pods"},
		Taken:  map[string]string{"slug": "Its address is another data API's now: it cannot be restored while that one has it"}})

	// docs/specs/stream-consumers.md, «Piece 4»: its offsets, its status and its events (piece 6) leave and come back
	// with it; its datasource stays. It comes back paused, with no pod token: the orchestrator
	// makes a token with a pod, when somebody starts it again
	register(&Kind{Name: "stream_consumer", Label: "consumer of a stream", Table: "stream_consumers", Suffix: "consumer_id",
		Kept: []string{"stream_consumers", "stream_offsets", "stream_status", "stream_events"},
		Tidy: []string{`UPDATE stream_consumers SET state = CASE WHEN state = 'active' THEN 'paused' ELSE state END,
			pod_token_hash = NULL WHERE id = $1`}})

	// docs/specs/trash-runs.md
	register(&Kind{Name: "flow", Label: "flow", Table: "flows", Suffix: "flow_id", Runs: "flow_id",
		Kept: []string{"flows", "flow_versions", "flow_tests", "runs", "dbt_ai_texts", "ai_chats", "ai_chat_turns"},
		Cut:  []string{"datasources.flow_id", "runs.parent_run_id"},
		// a chat's turns go with the chat (one whose person was deleted meanwhile does not come back)
		Follows: []string{"ai_chat_turns.chat_id"},
		// who is in its editor, and the assistant's work area on it: rows of the moment that go by
		// their age (the scheduler's round, the housekeeping after a day unused); and its commits
		// in Git, a record of what was written (its deletion queues one more: its file removed)
		Left:      []string{"flow_presence.flow_id", "agent_drafts.flow_id", "git_outbox.flow_id", "git_follow_files.flow_id"},
		Schedules: []Schedule{{Spec: "run_schedule", Next: "next_run_at"}}})
	register(&Kind{Name: "flow_group", Label: "flow group", Table: "flow_groups", Suffix: "flow_group_id", Runs: "flow_group_id",
		Kept: []string{"flow_groups", "runs"}, Cut: []string{"runs.parent_run_id"},
		Schedules: []Schedule{{Spec: "run_schedule", Next: "next_run_at"}}})
	register(&Kind{Name: "notebook", Label: "notebook", Table: "notebooks", Suffix: "notebook_id",
		Kept:   []string{"notebooks", "notebook_versions", "notebook_reads"},
		Moment: []string{"notebook_sessions", "notebook_visitors", "notebook_tickets"}})
}

// labels are the tables a restore may find something missing in, as a sentence names them.
var labels = map[string]string{
	"projects": "folder", "connections": "connection", "datasources": "datasource", "flows": "flow", "users": "user",
	"script_environments": "scripting environment", "saved_views": "saved view", "data_apis": "data API",
	"notebooks": "notebook", "reports": "report", "dashboards": "dashboard", "flow_groups": "flow group",
	"saved_scripts": "script", "sql_scripts": "SQL script", "bayes_models": "Bayesian model", "semantic_models": "semantic model",
	"stream_consumers": "consumer of a stream",
}

func labelOf(table string) string {
	if l, ok := labels[table]; ok {
		return l
	}
	return "row of " + table
}
