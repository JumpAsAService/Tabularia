package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/semanticmodels"
)

// A semantic model written as a table (docs/specs/semantic-models.md, piece 6) on a PostgreSQL the Python
// migrations made, with the stand-in for the engine of semantic_models_ask_test.go: who may run it and with
// whose rights, what is refused and why, what reaches the engine, what the run records, how its datasource is
// published and remembered, when a question reads the written table, the check of the folder's readers, the
// schedule and the cell of a group.

// materialized is a model that writes its table as «Wide» in `folder`.
func (w *semanticWorld) materialized(folder int64, extra map[string]any) map[string]any {
	m := w.model(map[string]any{"mode": "materialized", "materialized": map[string]any{"name": "Wide", "project_id": folder}})
	for k, v := range extra {
		m[k] = v
	}
	return m
}

type semanticRunAnswer struct {
	RunID        int64             `json:"run_id"`
	Status       string            `json:"status"`
	TriggerType  string            `json:"trigger_type"`
	Error        *string           `json:"error"`
	LaunchedBy   *string           `json:"launched_by"`
	Rows         *int64            `json:"rows"`
	DatasourceID *int64            `json:"datasource_id"`
	Version      *int64            `json:"version"`
	Warnings     []json.RawMessage `json:"warnings"`
	Detail       string            `json:"detail"`
}

func (w *semanticWorld) run(u *auth.User, id int64) (*semanticRunAnswer, int, string) {
	w.t.Helper()
	rec := w.call(u, http.MethodPost, w.path(id, "/run"), nil)
	var a semanticRunAnswer
	_ = json.Unmarshal(rec.Body.Bytes(), &a)
	return &a, rec.Code, rec.Body.String()
}

// finish makes the engine say the run's task succeeded and follows it, as a person's page does.
func (w *semanticWorld) finish(u *auth.User, runID int64) {
	w.t.Helper()
	w.eng.tasksAre("SUCCESS")
	rec := w.call(u, http.MethodGet, fmt.Sprintf("/runs/%d", runID), nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"SUCCESS"`) {
		w.t.Fatalf("following run %d: %d %s", runID, rec.Code, rec.Body)
	}
	w.eng.tasksAre("STARTED")
}

func (w *semanticWorld) text(sql string, args ...any) string {
	w.t.Helper()
	var s *string
	if err := w.db.QueryRow(w.ctx, sql, args...).Scan(&s); err != nil {
		w.t.Fatalf("%s: %v", sql, err)
	}
	if s == nil {
		return ""
	}
	return *s
}

func TestAMaterializedModelWritesItsTableAsASQLScriptDoes(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.create(w.editor, w.folder, "Sales", w.materialized(w.folder, nil))

	// never published: there is nothing to write, whoever runs it
	if _, code, body := w.run(w.editor, m.ID); code != http.StatusConflict || !strings.Contains(body, "not published yet") {
		t.Fatalf("a run of a model never published: %d %s", code, body)
	}
	w.publish(w.editor, m.ID)

	// who: VIEW is not enough (RUN on the folder), and whoever does not see the model gets its 404
	if _, code, body := w.run(w.viewer, m.ID); code != http.StatusForbidden {
		t.Fatalf("a run by a viewer: %d %s", code, body)
	}
	if _, code, body := w.run(w.stranger, m.ID); code != http.StatusNotFound {
		t.Fatalf("a run by a stranger: %d %s", code, body)
	}
	if n := len(w.eng.calls("/tasks/transform-data")); n != 0 {
		t.Fatalf("the engine was given %d writes before anyone could run", n)
	}

	run, code, body := w.run(w.editor, m.ID)
	if code != http.StatusAccepted || run.RunID == 0 || run.Status != "PENDING" || run.TriggerType != "manual" || run.Version == nil || *run.Version != 1 ||
		run.LaunchedBy == nil || *run.LaunchedBy != w.editor.Email {
		t.Fatalf("a run: %d %s", code, body)
	}
	// what reached the engine: the keys of the published version, then its wide table, written with no asker and no rules
	check := w.eng.last(t, "/semantic/check").Body
	if check["keys"] != true {
		t.Errorf("the keys were not checked before the write: %v", check["keys"])
	}
	flat := w.eng.last(t, "/semantic/compile").Body
	if flat["form"] != "flatten" || flat["asker"] != nil || flat["question"] != nil {
		t.Errorf("the wide table's compilation: %v", flat)
	}
	write := w.eng.last(t, "/tasks/transform-data").Body
	if write["bucket"] != "data-prep" || write["input_key"] != "datasets/sales.parquet" || write["engine"] == "" || write["output_key"] == nil ||
		!strings.HasPrefix(fmt.Sprint(write["output_key"]), "datasets/new/") || write["operations"] == nil {
		t.Errorf("the write given to the engine: %v", write)
	}
	// only a ClickHouse run is given the copy to keep: no other engine has one, and a worker not yet upgraded would
	// refuse an argument it does not know
	if write["copy"] != nil {
		t.Errorf("a copy asked of the engine %v: %v", write["engine"], write["copy"])
	}
	// the warm-up of the preview worker's parquet cache is asked only of a DuckDB run, the engine that reads through it
	if (write["warm"] == true) != (write["engine"] == "duckdb") {
		t.Errorf("the warm-up asked of the engine %v: %v", write["engine"], write["warm"])
	}
	// the chain is a list of operations, not its JSON text (the engine refuses a string)
	if ops, isList := write["operations"].([]any); !isList || len(ops) == 0 {
		t.Errorf("the operations given to the engine are %T, not a list: %v", write["operations"], write["operations"])
	}
	// the run: a run like a SQL script's, with the model, the version it wrote and what it read
	var kind, status, name, publishDescription, trigger string
	var modelID, launched, folder int64
	if err := w.db.QueryRow(w.ctx, `SELECT kind, status, publish_name, publish_description, trigger_type, semantic_model_id, launched_by, publish_project_id
		FROM runs WHERE id = $1`, run.RunID).Scan(&kind, &status, &name, &publishDescription, &trigger, &modelID, &launched, &folder); err != nil {
		t.Fatal(err)
	}
	if kind != "semantic" || status != "PENDING" || name != "Wide" || modelID != m.ID || launched != w.editor.ID || folder != w.folder ||
		publishDescription != "Written by the semantic model «Sales»" || trigger != "manual" {
		t.Errorf("the run's row: %s %s %s %q %d %d %d", kind, status, name, publishDescription, modelID, launched, folder)
	}
	var record struct {
		Version     int64             `json:"version"`
		Datasources []int64           `json:"datasources"`
		Warnings    []json.RawMessage `json:"warnings"`
		Layout      struct {
			OrderBy []string `json:"order_by"`
		} `json:"layout"`
	}
	if err := json.Unmarshal([]byte(w.text(`SELECT script FROM runs WHERE id = $1`, run.RunID)), &record); err != nil ||
		record.Version != 1 || len(record.Datasources) != 1 || record.Datasources[0] != w.facts || record.Warnings == nil {
		t.Errorf("the run's record: %+v %v", record, err)
	}
	// the layout the engine worked out is kept in the record, whatever the engine
	if len(record.Layout.OrderBy) != 2 || record.Layout.OrderBy[0] != "Regione" {
		t.Errorf("the layout in the run's record: %+v", record.Layout)
	}
	// audited as a script's write is
	if a := w.audited("semantic_model.run"); len(a) != 1 || a[0]["outcome"] != "success" || a[0]["target"] != "Sales" ||
		fmt.Sprint(a[0]["detail"].(map[string]any)["version"]) != "1" || a[0]["detail"].(map[string]any)["trigger"] != "manual" {
		t.Errorf("the audit: %v", a)
	}

	// one run at a time
	if _, code, body := w.run(w.editor, m.ID); code != http.StatusConflict || !strings.Contains(body, "already writing") {
		t.Fatalf("a second run while one goes on: %d %s", code, body)
	}
	if n := len(w.eng.calls("/tasks/transform-data")); n != 1 {
		t.Fatalf("the engine was given %d writes", n)
	}

	// the run ends: the datasource is published as a SQL script's is, and the model remembers it
	w.finish(w.editor, run.RunID)
	var ds, snapshot int64
	var desc string
	if err := w.db.QueryRow(w.ctx, `SELECT d.id, d.description, d.snapshot_run_id FROM datasources d WHERE d.project_id = $1 AND d.name = 'Wide'`,
		w.folder).Scan(&ds, &desc, &snapshot); err != nil {
		t.Fatalf("the datasource was not published: %v", err)
	}
	if desc != "Written by the semantic model «Sales»" || snapshot != run.RunID {
		t.Errorf("the datasource: %q written by run %d", desc, snapshot)
	}
	if n := w.count(`SELECT count(*) FROM semantic_models WHERE id = $1 AND materialized_datasource_id = $2`, m.ID, ds); n != 1 {
		t.Errorf("the model does not remember the datasource it wrote")
	}
	// the runs of the model, with the version each wrote
	rec := w.call(w.editor, http.MethodGet, w.path(m.ID, "/runs"), nil)
	var runs []semanticRunAnswer
	if err := json.Unmarshal(rec.Body.Bytes(), &runs); err != nil || rec.Code != http.StatusOK || len(runs) != 1 || runs[0].Status != "SUCCESS" ||
		runs[0].DatasourceID == nil || *runs[0].DatasourceID != ds || runs[0].Rows == nil || *runs[0].Rows != 3 || runs[0].Version == nil || *runs[0].Version != 1 {
		t.Fatalf("the runs: %d %s", rec.Code, rec.Body)
	}
	if rec := w.call(w.stranger, http.MethodGet, w.path(m.ID, "/runs"), nil); rec.Code != http.StatusNotFound {
		t.Errorf("the runs seen by a stranger: %d", rec.Code)
	}
	// the second run adds a version to the same datasource
	again, code, body := w.run(w.editor, m.ID)
	if code != http.StatusAccepted {
		t.Fatalf("the second run: %d %s", code, body)
	}
	w.finish(w.editor, again.RunID)
	if n := w.count(`SELECT count(*) FROM datasources WHERE project_id = $1 AND name = 'Wide'`, w.folder); n != 1 {
		t.Errorf("%d datasources named Wide", n)
	}
	if n := w.count(`SELECT count(*) FROM datasources WHERE id = $1 AND snapshot_run_id = $2`, ds, again.RunID); n != 1 {
		t.Errorf("the datasource does not follow the second run")
	}
	// the run is seen in the runs of the folders the person reads, and in search by the model's name
	rec = w.call(w.editor, http.MethodGet, "/runs?q=Sales", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"kind":"semantic"`) {
		t.Errorf("the runs of the platform: %d %s", rec.Code, rec.Body)
	}
}

func TestARunIsRefusedWhereTheModelCannotWriteItsTable(t *testing.T) {
	w := newSemanticWorld(t)

	// a version that is live has no table
	live := w.create(w.editor, w.folder, "Live", w.model(nil))
	w.publish(w.editor, live.ID)
	if _, code, body := w.run(w.editor, live.ID); code != http.StatusUnprocessableEntity || !strings.Contains(body, "not materialized") {
		t.Fatalf("a live version: %d %s", code, body)
	}
	// the draft is never written: a model published live, then edited to be materialized, still has no table to write
	body := w.read(w.call(w.editor, http.MethodGet, w.path(live.ID, ""), nil).Body)
	rec := w.call(w.editor, http.MethodPatch, w.path(live.ID, ""), map[string]any{"model": w.materialized(w.folder, nil), "base_hash": body.DraftHash})
	w.status(rec.Body, http.StatusOK, rec.Code)
	if _, code, b := w.run(w.editor, live.ID); code != http.StatusUnprocessableEntity {
		t.Fatalf("a draft that is materialized, a version that is not: %d %s", code, b)
	}

	// the folder of the output: without EDIT on it, the person cannot write there
	closed := w.mk("projects", row{"name": "Closed"})
	w.mk("permissions", row{"project_id": closed, "user_id": w.viewer.ID, "capability": "edit"})
	w.mk("permissions", row{"project_id": closed, "user_id": w.editor.ID, "capability": "view"})
	m := w.create(w.admin, w.folder, "ToClosed", w.materialized(w.folder, map[string]any{"materialized": map[string]any{"name": "Wide", "project_id": closed}}))
	w.publish(w.admin, m.ID)
	if _, code, b := w.run(w.editor, m.ID); code != http.StatusForbidden || !strings.Contains(b, "cannot write in the folder") {
		t.Fatalf("a run where the person cannot write: %d %s", code, b)
	}

	// a name that is another's: a datasource of a database is not overwritten
	w.mk("datasources", row{"name": "Wide", "project_id": w.folder, "kind": "database"})
	taken := w.create(w.editor, w.folder, "Taken", w.materialized(w.folder, nil))
	w.publish(w.editor, taken.ID)
	if _, code, b := w.run(w.editor, taken.ID); code != http.StatusConflict || !strings.Contains(b, "kind «database»") {
		t.Fatalf("a name that is a database's: %d %s", code, b)
	}
	if n := len(w.eng.calls("/tasks/transform-data")); n != 0 {
		t.Fatalf("the engine was given %d writes of what was refused", n)
	}

	// the person who runs reads every table with their own rights: not the publisher's
	other := w.folderOf("Other")
	hidden, _ := w.ds("hidden", other)
	w.mk("permissions", row{"project_id": other, "user_id": w.admin.ID, "capability": "view"})
	w.mk("permissions", row{"project_id": w.folder, "user_id": w.viewer.ID, "capability": "run"})
	w.mk("permissions", row{"project_id": w.folder, "user_id": w.viewer.ID, "capability": "edit"})
	reads := w.create(w.admin, w.folder, "Reads", w.materialized(w.folder, map[string]any{
		"materialized": map[string]any{"name": "Reads wide", "project_id": w.folder},
		"tables": []any{map[string]any{"alias": "customer", "datasource_id": hidden,
			"join": map[string]any{"from": "sales", "on": []any{[]any{"customer_id", "id"}}}}}}))
	w.publish(w.admin, reads.ID)
	if _, code, b := w.run(w.viewer, reads.ID); code != http.StatusUnprocessableEntity || !strings.Contains(b, "cannot read") || strings.Contains(b, "hidden") {
		t.Fatalf("a run by someone who cannot read a table: %d %s", code, b)
	}
}

func TestTheKeysThatRepeatAreWarningsOfTheRunAndTheRunWritesAnyway(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.create(w.editor, w.folder, "Sales", w.materialized(w.folder, nil))
	w.publish(w.editor, m.ID)
	warning := `{"code": "key_repeats", "table": "customer", "repeated_keys": 2, "message": "In table «customer» the key is not unique"}`
	w.eng.on(func(a semanticAsked) (int, string) {
		if a.Path == "/semantic/check" {
			return 200, `{"problems": [], "keys": [{"table": "customer", "on": [["customer_id", "id"]], "repeated_keys": 2, "max_repeat": 3, "rows": 5}],
				"warnings": [` + warning + `]}`
		}
		return w.eng.defaults(a)
	})
	run, code, body := w.run(w.editor, m.ID)
	if code != http.StatusAccepted || len(run.Warnings) != 1 || !strings.Contains(string(run.Warnings[0]), "key_repeats") {
		t.Fatalf("a run over a key that repeats: %d %s", code, body)
	}
	if n := len(w.eng.calls("/tasks/transform-data")); n != 1 {
		t.Fatalf("the run did not write: %d writes", n)
	}
	// kept in the run, as listed
	rec := w.call(w.editor, http.MethodGet, w.path(m.ID, "/runs"), nil)
	var runs []semanticRunAnswer
	_ = json.Unmarshal(rec.Body.Bytes(), &runs)
	if len(runs) != 1 || len(runs[0].Warnings) != 1 {
		t.Errorf("the warnings of the run: %s", rec.Body)
	}
	// and on the model: the published part of its last check
	var last struct {
		Published struct {
			Version  int64             `json:"version"`
			Warnings []json.RawMessage `json:"warnings"`
		} `json:"published"`
	}
	if err := json.Unmarshal([]byte(w.text(`SELECT last_check FROM semantic_models WHERE id = $1`, m.ID)), &last); err != nil ||
		last.Published.Version != 1 || len(last.Published.Warnings) != 1 {
		t.Errorf("last_check after the run: %+v %v", last, err)
	}
	// a problem in the published version stops the write
	w.eng.on(func(a semanticAsked) (int, string) {
		if a.Path == "/semantic/check" {
			return 200, `{"problems": [{"path": "measures[0].expression", "item": "x", "message": "no such column"}], "keys": null, "warnings": []}`
		}
		return w.eng.defaults(a)
	})
	w.eng.tasksAre("SUCCESS")
	w.call(w.editor, http.MethodGet, fmt.Sprintf("/runs/%d", run.RunID), nil) // the first run is over
	if _, code, b := w.run(w.editor, m.ID); code != http.StatusUnprocessableEntity || !strings.Contains(b, "has errors") {
		t.Fatalf("a run of a model with a problem: %d %s", code, b)
	}
}

func TestAPublishedMaterializedModelIsAskedOverItsTableOnlyWhileTheTableIsFromThatVersion(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.create(w.editor, w.folder, "Sales", w.materialized(w.folder, nil))
	question := map[string]any{"measures": []string{"Ricavi"}}
	asked := func() map[string]any { return w.eng.last(t, "/semantic/query").Body }

	// published, not yet written: live
	w.publish(w.editor, m.ID)
	if rec, _ := w.ask(w.viewer, m.ID, question); rec.Code != http.StatusOK || asked()["flat"] != nil {
		t.Fatalf("before the first run: %d %v", rec.Code, asked()["flat"])
	}
	run, code, body := w.run(w.editor, m.ID)
	if code != http.StatusAccepted {
		t.Fatalf("%d %s", code, body)
	}
	// the run goes on: the table is not there yet
	w.ask(w.viewer, m.ID, question)
	if asked()["flat"] != nil {
		t.Errorf("asked over a table not written yet")
	}
	w.finish(w.editor, run.RunID)

	// written from the version published now: asked over the table
	rec, a := w.ask(w.viewer, m.ID, question)
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	got := asked()
	flat, _ := got["flat"].(map[string]any)
	if flat == nil || flat["bucket"] == "" || flat["key"] == "" || fmt.Sprint(flat["columns"]) != "[map[dtype:String name:Cliente]]" {
		t.Fatalf("the question was not asked over the table: %v", got["flat"])
	}
	if len(got["tables"].(map[string]any)) != 0 {
		t.Errorf("a question over the table is given the model's tables too: %v", got["tables"])
	}
	// the datasources it read: the table, not the model's tables
	if len(a.Datasources) != 1 || a.Datasources[0].Name != "Wide" {
		t.Errorf("the datasources read: %+v", a.Datasources)
	}
	// the draft is asked live, as ever
	w.ask(w.editor, m.ID, map[string]any{"measures": []string{"Ricavi"}, "version": "draft"})
	if asked()["flat"] != nil {
		t.Errorf("the draft was asked over the written table")
	}

	// published again (a new version): the table is of the version before, so it is asked live until the next run
	body2 := w.read(w.call(w.editor, http.MethodGet, w.path(m.ID, ""), nil).Body)
	edited := w.materialized(w.folder, map[string]any{"measures": []any{map[string]any{"name": "Costi", "expression": "SUM([sales.cost])"}}})
	if rec := w.call(w.editor, http.MethodPatch, w.path(m.ID, ""), map[string]any{"model": edited, "base_hash": body2.DraftHash}); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	w.publish(w.editor, m.ID)
	if rec, _ := w.ask(w.viewer, m.ID, map[string]any{"measures": []string{"Costi"}}); rec.Code != http.StatusOK || asked()["flat"] != nil {
		t.Fatalf("a version published after the run: %d %v", rec.Code, asked()["flat"])
	}
	// the next run writes version 2 and the questions read the table again
	run2, code, body := w.run(w.editor, m.ID)
	if code != http.StatusAccepted || run2.Version == nil || *run2.Version != 2 {
		t.Fatalf("%d %s", code, body)
	}
	w.finish(w.editor, run2.RunID)
	w.ask(w.viewer, m.ID, map[string]any{"measures": []string{"Costi"}})
	if asked()["flat"] == nil {
		t.Errorf("not asked over the table of its own version")
	}

	// a model that went back to live is asked live, whatever table it wrote
	live := w.read(w.call(w.editor, http.MethodGet, w.path(m.ID, ""), nil).Body)
	if rec := w.call(w.editor, http.MethodPatch, w.path(m.ID, ""), map[string]any{"model": w.model(nil), "base_hash": live.DraftHash}); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	w.publish(w.editor, m.ID)
	w.ask(w.viewer, m.ID, question)
	if asked()["flat"] != nil {
		t.Errorf("a live version asked over a table")
	}
	// the table gone, or with no data: live again (version 2 is the published one again, as it was when the table was written)
	if _, err := w.db.Exec(w.ctx, `UPDATE semantic_models SET published_version = 2 WHERE id = $1`, m.ID); err != nil {
		t.Fatal(err)
	}
	w.ask(w.viewer, m.ID, question)
	if asked()["flat"] == nil {
		t.Fatalf("version 2 is materialized and its table is there")
	}
	if _, err := w.db.Exec(w.ctx, `UPDATE datasources SET key = '' WHERE project_id = $1 AND name = 'Wide'`, w.folder); err != nil {
		t.Fatal(err)
	}
	w.ask(w.viewer, m.ID, question)
	if asked()["flat"] != nil {
		t.Errorf("asked over a table with no data")
	}
}

func TestAQuestionBeyondAManyJoinIsNeverAskedOverTheTable(t *testing.T) {
	w := newSemanticWorld(t)
	bridge := []any{map[string]any{"alias": "customer", "datasource_id": w.facts,
		"join": map[string]any{"from": "sales", "on": []any{[]any{"customer_id", "id"}}, "many": true}}}
	m := w.create(w.editor, w.folder, "Sales", w.materialized(w.folder, map[string]any{"tables": bridge}))
	w.publish(w.editor, m.ID)
	run, code, body := w.run(w.editor, m.ID)
	if code != http.StatusAccepted {
		t.Fatalf("%d %s", code, body)
	}
	w.finish(w.editor, run.RunID)
	asked := func(q map[string]any) map[string]any {
		t.Helper()
		if rec, _ := w.ask(w.viewer, m.ID, q); rec.Code != http.StatusOK {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		return w.eng.last(t, "/semantic/query").Body
	}
	// the facts' own columns: the table answers
	if got := asked(map[string]any{"measures": []string{"Ricavi"}}); got["flat"] == nil {
		t.Errorf("a question with no attribute beyond the bridge was not asked over the table")
	}
	// an attribute, a column or a filter beyond the bridge: the model's own tables
	for name, q := range map[string]map[string]any{
		"attribute": {"measures": []string{"Ricavi"}, "attributes": []string{"Cliente"}},
		"column":    {"measures": []string{"Ricavi"}, "columns": []string{"Cliente"}},
		"filter":    {"measures": []string{"Ricavi"}, "filters": []any{map[string]any{"attribute": "Cliente", "op": "=", "value": "x"}}},
	} {
		got := asked(q)
		if got["flat"] != nil || len(got["tables"].(map[string]any)) != 2 {
			t.Errorf("a %s beyond the bridge was asked over the table: flat=%v tables=%v", name, got["flat"], got["tables"])
		}
	}
}

func TestAModelWithRowRulesWritesOnlyWhereEveryReaderSeesEveryRow(t *testing.T) {
	w := newSemanticWorld(t)
	perms, _ := w.ds("permissions", w.folder)
	rules := []any{map[string]any{"attribute": "Cliente", "permissions": map[string]any{"datasource_id": perms, "who": "utente", "value": "cliente"}}}
	// a folder the editor writes in, which the viewer and a group named like an e-mail read
	out := w.mk("projects", row{"name": "Out"})
	w.mk("permissions", row{"project_id": out, "user_id": w.editor.ID, "capability": "edit"})
	w.mk("permissions", row{"project_id": out, "user_id": w.viewer.ID, "capability": "view"})
	grp := w.mk("groups", row{"name": "boss@x.test"})
	member := w.mk("groups", row{"name": "analysts"})
	w.mk("user_groups", row{"user_id": w.viewer.ID, "group_id": member})
	w.mk("user_groups", row{"user_id": w.viewer.ID, "group_id": grp})
	w.mk("permissions", row{"project_id": out, "group_id": member, "capability": "view"})
	model := w.materialized(out, map[string]any{"row_rules": rules})
	m := w.create(w.editor, w.folder, "Ruled", model)

	tooMuch := func(a semanticAsked) (int, string) {
		if a.Path == "/semantic/readers" {
			return 200, `{"rules": 1, "readers": 3, "lacking_count": 7, "lacking": [
				{"login": "viewer@x.test", "rules": ["Cliente"]}, {"login": "a@x.test", "rules": ["Cliente"]}, {"login": "b@x.test", "rules": ["Cliente"]},
				{"login": "c@x.test", "rules": ["Cliente"]}, {"login": "d@x.test", "rules": ["Cliente"]}, {"login": "e@x.test", "rules": ["Cliente"]}]}`
		}
		return w.eng.defaults(a)
	}
	// publishing is refused where the table could not be written, naming a handful and counting the rest
	w.eng.on(tooMuch)
	rec := w.call(w.editor, http.MethodPost, w.path(m.ID, "/publish"), nil)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "viewer@x.test") || !strings.Contains(rec.Body.String(), "and 2 more") ||
		strings.Contains(rec.Body.String(), "e@x.test") || !strings.Contains(rec.Body.String(), "materialized.project_id") {
		t.Fatalf("publishing where the readers would see too much: %d %s", rec.Code, rec.Body)
	}
	if n := w.count(`SELECT count(*) FROM semantic_model_versions WHERE model_id = $1`, m.ID); n != 0 {
		t.Fatalf("a version was written")
	}
	// what the engine was asked: every active reader of the folder, administrators too, groups without «@», no one else
	asked := w.eng.last(t, "/semantic/readers").Body
	readers := map[string][]any{}
	for _, r := range asked["readers"].([]any) {
		o := r.(map[string]any)
		readers[o["login"].(string)] = o["groups"].([]any)
	}
	if _, ok := readers["admin@x.test"]; !ok {
		t.Errorf("the administrator is a reader: %v", readers)
	}
	if _, ok := readers["editor@x.test"]; !ok {
		t.Errorf("the editor is a reader: %v", readers)
	}
	if _, ok := readers["stranger@x.test"]; ok {
		t.Errorf("a stranger is no reader: %v", readers)
	}
	if g := fmt.Sprint(readers["viewer@x.test"]); g != "[analysts]" {
		t.Errorf("the viewer's groups: %s", g)
	}
	if len(asked["permissions"].([]any)) != 1 {
		t.Errorf("the permissions sent: %v", asked["permissions"])
	}
	// with the star given, it publishes
	w.eng.on(nil)
	w.publish(w.editor, m.ID)
	// and a run checks again: permissions change
	w.eng.on(tooMuch)
	if _, code, b := w.run(w.editor, m.ID); code != http.StatusUnprocessableEntity || !strings.Contains(b, "viewer@x.test") {
		t.Fatalf("a run where the readers would see too much: %d %s", code, b)
	}
	if n := len(w.eng.calls("/tasks/transform-data")); n != 0 {
		t.Fatalf("a write was given to the engine: %d", n)
	}
	w.eng.on(nil)
	if _, code, b := w.run(w.editor, m.ID); code != http.StatusAccepted {
		t.Fatalf("a run where every reader has the star: %d %s", code, b)
	}
	// a model with no rules never asks
	before := len(w.eng.calls("/semantic/readers"))
	plain := w.create(w.editor, w.folder, "Plain", w.materialized(w.folder, map[string]any{"materialized": map[string]any{"name": "Plain wide", "project_id": w.folder}}))
	w.publish(w.editor, plain.ID)
	w.run(w.editor, plain.ID)
	if len(w.eng.calls("/semantic/readers")) != before {
		t.Errorf("the readers of a model with no rules were asked")
	}
}

func TestAModelHasItsOwnScheduleAndTheSchedulerRunsIt(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.create(w.editor, w.folder, "Sales", w.materialized(w.folder, nil))
	put := func(u *auth.User, body any) (int, string) {
		rec := w.call(u, http.MethodPut, w.path(m.ID, "/schedule"), body)
		return rec.Code, rec.Body.String()
	}
	// nothing is published: a schedule would not write
	if code, b := put(w.editor, map[string]any{"cron": "0 3 * * *"}); code != http.StatusUnprocessableEntity || !strings.Contains(b, "would not write") {
		t.Fatalf("a schedule of a model never published: %d %s", code, b)
	}
	w.publish(w.editor, m.ID)
	if code, b := put(w.viewer, map[string]any{"cron": "0 3 * * *"}); code != http.StatusForbidden {
		t.Fatalf("a schedule by a viewer: %d %s", code, b)
	}
	if code, b := put(w.stranger, map[string]any{"cron": "0 3 * * *"}); code != http.StatusNotFound {
		t.Fatalf("a schedule by a stranger: %d %s", code, b)
	}
	if code, b := put(w.editor, map[string]any{"cron": "not a cron"}); code != http.StatusUnprocessableEntity {
		t.Fatalf("a bad cron: %d %s", code, b)
	}
	if code, b := put(w.editor, map[string]any{"cron": "0 3 * * *", "nope": 1}); code != http.StatusUnprocessableEntity {
		t.Fatalf("a field the route does not read: %d %s", code, b)
	}
	code, b := put(w.editor, map[string]any{"cron": "0 3 * * *"})
	if code != http.StatusOK || !strings.Contains(b, `"run_schedule":"0 3 * * *"`) || !strings.Contains(b, fmt.Sprintf(`"run_scheduled_by":%d`, w.editor.ID)) ||
		strings.Contains(b, `"next_run_at":null`) {
		t.Fatalf("a schedule: %d %s", code, b)
	}
	if a := w.audited("semantic_model.schedule"); len(a) != 1 || a[0]["detail"].(map[string]any)["cron"] != "0 3 * * *" {
		t.Errorf("the audit of the schedule: %v", a)
	}

	// the scheduler takes the slot and writes with the author's authority
	if _, err := w.db.Exec(w.ctx, `UPDATE semantic_models SET next_run_at = $2 WHERE id = $1`, m.ID, time.Now().UTC().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	s := &scheduler{d: w.d}
	var seen time.Time
	if err := w.db.QueryRow(w.ctx, `SELECT next_run_at FROM semantic_models WHERE id = $1`, m.ID).Scan(&seen); err != nil {
		t.Fatal(err)
	}
	if err := s.fireSemanticModel(w.ctx, m.ID, time.Now().UTC(), seen); err != nil {
		t.Fatal(err)
	}
	var trigger string
	var by int64
	if err := w.db.QueryRow(w.ctx, `SELECT trigger_type, launched_by FROM runs WHERE semantic_model_id = $1 AND kind = 'semantic'`, m.ID).Scan(&trigger, &by); err != nil ||
		trigger != "schedule" || by != w.editor.ID {
		t.Fatalf("the scheduled run: %q %d %v", trigger, by, err)
	}
	var next *time.Time
	if err := w.db.QueryRow(w.ctx, `SELECT next_run_at FROM semantic_models WHERE id = $1`, m.ID).Scan(&next); err != nil || next == nil || !next.After(time.Now().UTC()) {
		t.Errorf("the slot was not moved on: %v %v", next, err)
	}
	// still writing at the next tick: the slot is skipped, not recorded as a failure
	if _, err := w.db.Exec(w.ctx, `UPDATE semantic_models SET next_run_at = $2 WHERE id = $1`, m.ID, seen); err != nil {
		t.Fatal(err)
	}
	if err := s.fireSemanticModel(w.ctx, m.ID, time.Now().UTC(), seen); err != nil {
		t.Fatal(err)
	}
	if n := w.count(`SELECT count(*) FROM runs WHERE semantic_model_id = $1`, m.ID); n != 1 {
		t.Errorf("%d runs after a slot skipped", n)
	}
	// and a write that cannot start is a failed run with its reason (the person lost their right)
	if _, err := w.db.Exec(w.ctx, `UPDATE runs SET status = 'SUCCESS' WHERE semantic_model_id = $1`, m.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := w.db.Exec(w.ctx, `UPDATE semantic_models SET next_run_at = $2 WHERE id = $1`, m.ID, seen); err != nil {
		t.Fatal(err)
	}
	if _, err := w.db.Exec(w.ctx, `UPDATE semantic_models SET published_version = NULL WHERE id = $1`, m.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.fireSemanticModel(w.ctx, m.ID, time.Now().UTC(), seen); err != nil {
		t.Fatal(err)
	}
	if e := w.text(`SELECT error FROM runs WHERE semantic_model_id = $1 AND status = 'FAILURE'`, m.ID); !strings.Contains(e, "not published yet") ||
		!strings.Contains(e, w.editor.Email) {
		t.Errorf("the failed run's reason: %q", e)
	}
	// someone who can no longer run it: the schedule is turned off
	if _, err := w.db.Exec(w.ctx, `UPDATE semantic_models SET next_run_at = $2, published_version = 1 WHERE id = $1`, m.ID, seen); err != nil {
		t.Fatal(err)
	}
	if _, err := w.db.Exec(w.ctx, `UPDATE users SET is_active = false WHERE id = $1`, w.editor.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.fireSemanticModel(w.ctx, m.ID, time.Now().UTC(), seen); err != nil {
		t.Fatal(err)
	}
	if n := w.count(`SELECT count(*) FROM semantic_models WHERE id = $1 AND run_schedule IS NULL AND run_scheduled_by IS NULL AND next_run_at IS NULL`, m.ID); n != 1 {
		t.Errorf("the schedule of a deactivated author was not turned off")
	}
	if _, err := w.db.Exec(w.ctx, `UPDATE users SET is_active = true WHERE id = $1`, w.editor.ID); err != nil {
		t.Fatal(err)
	}

	// the home lists it among the schedules
	if code, b := put(w.editor, map[string]any{"cron": "0 4 * * *"}); code != http.StatusOK {
		t.Fatalf("%d %s", code, b)
	}
	rec := w.call(w.editor, http.MethodGet, "/home/next-runs?hours=48", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"kind":"semantic"`) {
		t.Errorf("the next runs of the home: %s", rec.Body)
	}

	// a version that is not materialized has no table to write: publishing it clears the schedule (the datasource stays)
	cur := w.read(w.call(w.editor, http.MethodGet, w.path(m.ID, ""), nil).Body)
	if rec := w.call(w.editor, http.MethodPatch, w.path(m.ID, ""), map[string]any{"model": w.model(nil), "base_hash": cur.DraftHash}); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	w.publish(w.editor, m.ID)
	if n := w.count(`SELECT count(*) FROM semantic_models WHERE id = $1 AND run_schedule IS NULL AND run_scheduled_by IS NULL AND next_run_at IS NULL`, m.ID); n != 1 {
		t.Errorf("publishing a live version left the schedule")
	}
	if code, b := put(w.editor, map[string]any{"cron": "0 4 * * *"}); code != http.StatusUnprocessableEntity {
		t.Errorf("a schedule of a live version: %d %s", code, b)
	}
	// cleared by an empty cron too
	if code, b := put(w.editor, map[string]any{"cron": ""}); code != http.StatusOK || !strings.Contains(b, `"run_schedule":null`) {
		t.Errorf("clearing: %d %s", code, b)
	}
}

func TestAFlowGroupCellWritesTheModelAndWaitsForIt(t *testing.T) {
	w := newSemanticWorld(t)
	live := w.create(w.editor, w.folder, "Live", w.model(nil))
	w.publish(w.editor, live.ID)
	m := w.create(w.editor, w.folder, "Sales", w.materialized(w.folder, nil))
	group := func(id int64) (int, string) {
		rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/projects/%d/flow-groups", w.folder), map[string]any{
			"name": fmt.Sprintf("G%d-%d", id, time.Now().UnixNano()), "definition": map[string]any{"steps": []any{[]any{map[string]any{"kind": "semantic_model", "id": id}}}}})
		return rec.Code, rec.Body.String()
	}
	// a cell names a model that writes a table: published, and materialized
	if code, b := group(m.ID); code != http.StatusUnprocessableEntity || !strings.Contains(b, "not published as a materialized model") {
		t.Fatalf("a cell of a model never published: %d %s", code, b)
	}
	if code, b := group(live.ID); code != http.StatusUnprocessableEntity || !strings.Contains(b, "not published as a materialized model") {
		t.Fatalf("a cell of a live model: %d %s", code, b)
	}
	if code, b := group(987654); code != http.StatusUnprocessableEntity || !strings.Contains(b, "semantic model 987654 not found") {
		t.Fatalf("a cell of no model: %d %s", code, b)
	}
	w.publish(w.editor, m.ID)
	code, b := group(m.ID)
	if code != http.StatusCreated || !strings.Contains(b, `"kind":"semantic_model"`) || !strings.Contains(b, `"name":"Sales"`) {
		t.Fatalf("a cell of a materialized model: %d %s", code, b)
	}

	// the cell, run by the group's queue: it launches the run and waits for it
	parent := w.mk("runs", row{"kind": "orchestration", "status": "STARTED", "trigger_type": "manual", "launched_by": w.editor.ID,
		"task_id": "", "input_key": "", "output_bucket": "", "output_key": "", "publish_overwrite": false, "publish_description": "", "publish_sort_keys": "[]"})
	q := &queue{d: w.d, alive: map[int64]bool{parent: true}}
	cells := newGroupCells(w.d, parent, [][]*groupCell{{{kind: "semantic_model", id: m.ID}}})
	w.eng.tasksAre("SUCCESS")
	ctx, cancel := context.WithTimeout(w.ctx, 30*time.Second)
	defer cancel()
	why, err := q.semanticCell(ctx, parent, w.editor.ID, "manual", m.ID, cells, 0, 0, nil)
	if err != nil || why != "" {
		t.Fatalf("the cell: %q %v", why, err)
	}
	var runStatus, runTrigger string
	var parentRun *int64
	if err := w.db.QueryRow(w.ctx, `SELECT status, trigger_type, parent_run_id FROM runs WHERE semantic_model_id = $1`, m.ID).Scan(&runStatus, &runTrigger, &parentRun); err != nil ||
		runStatus != "SUCCESS" || parentRun == nil || *parentRun != parent {
		t.Fatalf("the cell's run: %s %s %v %v", runStatus, runTrigger, parentRun, err)
	}
	if n := w.count(`SELECT count(*) FROM datasources WHERE project_id = $1 AND name = 'Wide'`, w.folder); n != 1 {
		t.Errorf("the cell did not publish the table")
	}
	// a cell that cannot write says why, in the group's words
	if _, err := w.db.Exec(w.ctx, `UPDATE semantic_models SET published_version = NULL WHERE id = $1`, m.ID); err != nil {
		t.Fatal(err)
	}
	why, err = q.semanticCell(ctx, parent, w.editor.ID, "manual", m.ID, cells, 0, 0, nil)
	if err != nil || !strings.Contains(why, "'Sales': ") || !strings.Contains(why, "not published yet") {
		t.Fatalf("a cell of a model unpublished since: %q %v", why, err)
	}
	why, err = q.semanticCell(ctx, parent, w.editor.ID, "manual", 987654, cells, 0, 0, nil)
	if err != nil || !strings.Contains(why, "no longer exists") {
		t.Fatalf("a cell of no model: %q %v", why, err)
	}
	// the group's own check of what a user lacks to run it
	gaps, err := w.d.semanticRunGaps(ctx, w.viewer, mustModel(t, w, m.ID))
	if err != nil || len(gaps) != 1 {
		t.Fatalf("the gaps of a person with no RUN: %v %v", gaps, err)
	}
}

func mustModel(t *testing.T, w *semanticWorld, id int64) *semanticmodels.Model {
	t.Helper()
	m, err := semanticmodels.Get(w.ctx, w.db, id)
	if err != nil || m == nil {
		t.Fatalf("the model %d: %v", id, err)
	}
	return m
}

// The readers of the folder the table is written in: whoever may read it, by a grant on it or on a folder above, directly
// or by a group, and the administrators (by the flag or by a group); not whoever reads only a folder below, nor a
// deactivated person, nor a grant that does not read (CONNECT).
func TestTheReadersOfAFolderAreEveryActivePersonWhoMayReadIt(t *testing.T) {
	w := newSemanticWorld(t)
	parent := w.mk("projects", row{"name": "Parent"})
	child := w.mk("projects", row{"name": "Child", "parent_id": parent})
	below := w.mk("projects", row{"name": "Below", "parent_id": child})
	inherits, under, gone, connects := w.user("inherits", false), w.user("under", false), w.user("gone", false), w.user("connects", false)
	byAdminGroup, byGroup := w.user("byadmingroup", false), w.user("bygroup", false)
	w.mk("permissions", row{"project_id": parent, "user_id": inherits.ID, "capability": "view"})
	w.mk("permissions", row{"project_id": below, "user_id": under.ID, "capability": "manage"})
	w.mk("permissions", row{"project_id": child, "user_id": gone.ID, "capability": "edit"})
	w.mk("permissions", row{"project_id": child, "user_id": connects.ID, "capability": "connect"})
	if _, err := w.db.Exec(w.ctx, `UPDATE users SET is_active = false WHERE id = $1`, gone.ID); err != nil {
		t.Fatal(err)
	}
	admins := w.mk("groups", row{"name": "Admins", "is_admin": true})
	w.mk("user_groups", row{"user_id": byAdminGroup.ID, "group_id": admins})
	team := w.mk("groups", row{"name": "team"})
	mail := w.mk("groups", row{"name": "ceo@x.test"})
	w.mk("user_groups", row{"user_id": byGroup.ID, "group_id": team})
	w.mk("user_groups", row{"user_id": byGroup.ID, "group_id": mail})
	w.mk("permissions", row{"project_id": parent, "group_id": team, "capability": "run"})

	readers, tooMany, err := semanticmodels.Readers(w.ctx, perm.For(w.db, w.admin), w.db, child)
	if err != nil || tooMany {
		t.Fatalf("the readers: %v %v", tooMany, err)
	}
	got := map[string]string{}
	for _, r := range readers {
		got[r.Login] = strings.Join(r.Groups, ",")
	}
	for _, want := range []string{inherits.Email, byAdminGroup.Email, byGroup.Email, w.admin.Email} {
		if _, ok := got[want]; !ok {
			t.Errorf("%s reads the folder and is not a reader: %v", want, got)
		}
	}
	for _, not := range []string{under.Email, gone.Email, connects.Email, w.stranger.Email} {
		if _, ok := got[not]; ok {
			t.Errorf("%s does not read the folder and is a reader: %v", not, got)
		}
	}
	// a group named like an e-mail is no name of theirs (spec «Row rules»)
	if got[byGroup.Email] != "team" {
		t.Errorf("the groups of a reader: %q", got[byGroup.Email])
	}
	// a folder nobody reads (everybody deactivated) still answers a list: never null, the engine reads one
	if _, err := w.db.Exec(w.ctx, `UPDATE users SET is_active = false`); err != nil {
		t.Fatal(err)
	}
	none, _, err := semanticmodels.Readers(w.ctx, perm.For(w.db, w.admin), w.db, child)
	if raw, _ := json.Marshal(none); err != nil || string(raw) != "[]" {
		t.Errorf("no readers: %s %v", raw, err)
	}
}

// A refusal of the folder check names who lacks the star only to the person who asked for the write; a run of the
// schedule (whose reason whoever sees the model reads) counts them.
func TestAScheduledRunRefusedByTheReadersDoesNotNameThem(t *testing.T) {
	w := newSemanticWorld(t)
	perms, _ := w.ds("permissions", w.folder)
	rules := []any{map[string]any{"attribute": "Cliente", "permissions": map[string]any{"datasource_id": perms, "who": "utente", "value": "cliente"}}}
	m := w.create(w.editor, w.folder, "Ruled", w.materialized(w.folder, map[string]any{"row_rules": rules}))
	w.publish(w.editor, m.ID)
	if rec := w.call(w.editor, http.MethodPut, w.path(m.ID, "/schedule"), map[string]any{"cron": "0 3 * * *"}); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	w.eng.on(func(a semanticAsked) (int, string) {
		if a.Path == "/semantic/readers" {
			return 200, `{"rules": 1, "readers": 3, "lacking_count": 2, "lacking": [{"login": "viewer@x.test", "rules": ["Cliente"]},
				{"login": "secret@x.test", "rules": ["Cliente"]}]}`
		}
		return w.eng.defaults(a)
	})
	// the person who runs it is told who
	if _, code, b := w.run(w.editor, m.ID); code != http.StatusUnprocessableEntity || !strings.Contains(b, "viewer@x.test") {
		t.Fatalf("a run by hand: %d %s", code, b)
	}
	seen := time.Now().UTC().Add(-time.Minute)
	if _, err := w.db.Exec(w.ctx, `UPDATE semantic_models SET next_run_at = $2 WHERE id = $1`, m.ID, seen); err != nil {
		t.Fatal(err)
	}
	if err := (&scheduler{d: w.d}).fireSemanticModel(w.ctx, m.ID, time.Now().UTC(), seen); err != nil {
		t.Fatal(err)
	}
	e := w.text(`SELECT error FROM runs WHERE semantic_model_id = $1 AND status = 'FAILURE'`, m.ID)
	if !strings.Contains(e, "2 of them") || strings.Contains(e, "viewer@x.test") || strings.Contains(e, "secret@x.test") {
		t.Errorf("the reason of the scheduled run: %q", e)
	}
	// and the model's runs, which whoever sees the model reads, do not name them either
	if rec := w.call(w.viewer, http.MethodGet, w.path(m.ID, "/runs"), nil); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "secret@x.test") {
		t.Errorf("the runs seen by a viewer: %d %s", rec.Code, rec.Body)
	}
}

// A schedule that finds the published version live (set while a live version was being published) is turned off,
// not kept failing at every slot.
func TestAScheduleOfALiveVersionIsTurnedOff(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.create(w.editor, w.folder, "Live", w.model(nil))
	w.publish(w.editor, m.ID)
	seen := time.Now().UTC().Add(-time.Minute)
	if _, err := w.db.Exec(w.ctx, `UPDATE semantic_models SET run_schedule = '0 3 * * *', run_scheduled_by = $2, next_run_at = $3 WHERE id = $1`,
		m.ID, w.editor.ID, seen); err != nil {
		t.Fatal(err)
	}
	if err := (&scheduler{d: w.d}).fireSemanticModel(w.ctx, m.ID, time.Now().UTC(), seen); err != nil {
		t.Fatal(err)
	}
	if n := w.count(`SELECT count(*) FROM semantic_models WHERE id = $1 AND run_schedule IS NULL AND run_scheduled_by IS NULL AND next_run_at IS NULL`, m.ID); n != 1 {
		t.Errorf("the schedule of a live version was kept")
	}
	if n := w.count(`SELECT count(*) FROM runs WHERE semantic_model_id = $1`, m.ID); n != 0 {
		t.Errorf("%d runs of a live version", n)
	}
	// the publication of a live version clears the schedule in its own transaction, even when that version is the one
	// published already
	if _, err := w.db.Exec(w.ctx, `UPDATE semantic_models SET run_schedule = '0 3 * * *', run_scheduled_by = $2, next_run_at = $3 WHERE id = $1`,
		m.ID, w.editor.ID, seen); err != nil {
		t.Fatal(err)
	}
	w.publish(w.editor, m.ID)
	if n := w.count(`SELECT count(*) FROM semantic_models WHERE id = $1 AND run_schedule IS NULL`, m.ID); n != 1 {
		t.Errorf("publishing the live version again left the schedule")
	}
	// the runs' limit is a whole number of 1 to 100
	for _, bad := range []string{"0", "101", "5x", "x"} {
		if rec := w.call(w.viewer, http.MethodGet, w.path(m.ID, "/runs?limit="+bad), nil); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("limit=%s: %d", bad, rec.Code)
		}
	}
}

// The output is never one of the tables the model reads: written over, the facts (or the permissions of a rule) would
// become the wide table.
func TestARunDoesNotWriteOverATableTheModelReads(t *testing.T) {
	w := newSemanticWorld(t)
	// «sales», the facts, is a datasource a flow wrote (kind flow): a name the model could otherwise write over
	if _, err := w.db.Exec(w.ctx, `UPDATE datasources SET kind = 'flow' WHERE id = $1`, w.facts); err != nil {
		t.Fatal(err)
	}
	m := w.create(w.editor, w.folder, "Self", w.materialized(w.folder, map[string]any{"materialized": map[string]any{"name": "sales", "project_id": w.folder}}))
	w.publish(w.editor, m.ID)
	if _, code, b := w.run(w.editor, m.ID); code != http.StatusConflict || !strings.Contains(b, "a table the semantic model «Self» reads") {
		t.Fatalf("a run over its own facts: %d %s", code, b)
	}
	if n := len(w.eng.calls("/tasks/transform-data")); n != 0 {
		t.Fatalf("the engine was given %d writes", n)
	}
}

// ── the aggregates (docs/specs/semantic-models.md, «Aggregates») ────────────────────────────────────────────

// withSideOutputs makes the engine answer a finished task with the files of the side outputs it was given, each with
// `rows` rows, as the worker does.
func (w *semanticWorld) withSideOutputs(rows int) {
	w.eng.on(func(a semanticAsked) (int, string) {
		if !strings.HasPrefix(a.Path, "/tasks/task-") {
			return w.eng.defaults(a)
		}
		w.eng.mu.Lock()
		status := w.eng.taskStatus
		w.eng.mu.Unlock()
		if status != "SUCCESS" {
			return w.eng.defaults(a)
		}
		var out []string
		for _, call := range w.eng.calls("/tasks/transform-data") {
			if side, ok := call.Body["side_outputs"].([]any); ok {
				out = nil
				for _, s := range side {
					o := s.(map[string]any)
					out = append(out, fmt.Sprintf(`{"name": %q, "key": %q, "rows": %d}`, o["name"], o["output_key"], rows))
				}
			}
		}
		return 200, `{"status": "SUCCESS", "result": {"rows_written": 3, "columns": [{"name": "Cliente", "dtype": "String"}], "side_outputs": [` +
			strings.Join(out, ",") + `]}}`
	})
}

func aggregatesOf(w *semanticWorld, runID int64) []semanticmodels.RunAggregate {
	w.t.Helper()
	rec := semanticmodels.ParseRunRecord(&[]string{w.text(`SELECT script FROM runs WHERE id = $1`, runID)}[0])
	if rec == nil {
		w.t.Fatalf("run %d has no record", runID)
	}
	return rec.Aggregates
}

func TestAModelWritesItsAggregatesBesideTheTableAndAsksThemWhileTheyAreFromTheVersion(t *testing.T) {
	w := newSemanticWorld(t)
	two := []any{map[string]any{"name": "per cliente", "grain": []any{"Cliente"}}, map[string]any{"name": "totale", "grain": []any{"Cliente", "Cliente"}}}
	// the second is a mistake the model is refused for
	rec := w.call(w.editor, http.MethodPost, "/projects/"+fmt.Sprint(w.folder)+"/semantic-models", map[string]any{"name": "Bad", "model": w.materialized(w.folder, map[string]any{"aggregates": two})})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "aggregates[1].grain[1]") {
		t.Fatalf("a grain with an attribute twice: %d %s", rec.Code, rec.Body)
	}
	// published live, aggregates have nothing to write them
	live := w.create(w.editor, w.folder, "Live", w.model(map[string]any{"aggregates": two[:1]}))
	if rec := w.call(w.editor, http.MethodPost, w.path(live.ID, "/publish"), nil); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "materialized") {
		t.Fatalf("publishing aggregates of a live model: %d %s", rec.Code, rec.Body)
	}

	m := w.create(w.editor, w.folder, "Sales", w.materialized(w.folder, map[string]any{"aggregates": two[:1]}))
	w.publish(w.editor, m.ID)
	w.withSideOutputs(42)
	run, code, body := w.run(w.editor, m.ID)
	if code != http.StatusAccepted {
		t.Fatalf("%d %s", code, body)
	}
	// the aggregate compiled for the run, and written by the same task as the table
	var compiled []string
	for _, c := range w.eng.calls("/semantic/compile") {
		compiled = append(compiled, fmt.Sprint(c.Body["form"], ":", c.Body["aggregate"]))
	}
	if strings.Join(compiled, ",") != "flatten:<nil>,aggregate:per cliente" {
		t.Errorf("the compilations: %v", compiled)
	}
	write := w.eng.last(t, "/tasks/transform-data").Body
	side, _ := write["side_outputs"].([]any)
	if len(side) != 1 {
		t.Fatalf("the side outputs of the write: %v", write["side_outputs"])
	}
	one := side[0].(map[string]any)
	if one["name"] != "per cliente" || one["input_key"] != write["output_key"] || !strings.HasPrefix(fmt.Sprint(one["output_key"]), fmt.Sprintf("semantic/%d/", m.ID)) {
		t.Errorf("the side output: %v", one)
	}
	if ops, isList := one["operations"].([]any); !isList || len(ops) == 0 {
		t.Errorf("the chain of an aggregate is %T, not a list", one["operations"])
	}
	if fmt.Sprint(one["order_by"]) != "[Cliente]" {
		t.Errorf("how the aggregate's copy is to be sorted: %v", one["order_by"])
	}
	// until the run closes the files are not offered
	w.ask(w.viewer, m.ID, map[string]any{"measures": []string{"Ricavi"}})
	if w.eng.last(t, "/semantic/query").Body["aggregates"] != nil {
		t.Errorf("aggregates offered before the run closed")
	}
	// the run's record: where each one is; once closed, its rows
	if got := aggregatesOf(w, run.RunID); len(got) != 1 || got[0].Name != "per cliente" || got[0].Rows != nil || strings.Join(got[0].Grain, "|") != "Cliente" || got[0].Parts != "sig-1" {
		t.Errorf("the record at launch: %+v", got)
	}
	w.finish(w.editor, run.RunID)
	first := aggregatesOf(w, run.RunID)
	if len(first) != 1 || first[0].Rows == nil || *first[0].Rows != 42 || first[0].Key != one["output_key"] {
		t.Fatalf("the record once closed: %+v", first)
	}
	// the runs list says what each run wrote
	rec = w.call(w.editor, http.MethodGet, w.path(m.ID, "/runs"), nil)
	if !strings.Contains(rec.Body.String(), `"aggregates":[{"name":"per cliente","rows":42}]`) {
		t.Errorf("the runs: %s", rec.Body)
	}

	// asked: the engine is offered the files of the run the table comes from
	w.ask(w.viewer, m.ID, map[string]any{"measures": []string{"Ricavi"}})
	offered, _ := w.eng.last(t, "/semantic/query").Body["aggregates"].([]any)
	if len(offered) != 1 {
		t.Fatalf("aggregates offered: %v", offered)
	}
	// the table is asked with the layout its run recorded, to be used as it is
	flat, _ := w.eng.last(t, "/semantic/query").Body["flat"].(map[string]any)
	if lay, _ := flat["layout"].(map[string]any); lay == nil || fmt.Sprint(lay["order_by"]) != "[Regione Data ordine]" {
		t.Errorf("the layout given with the table: %v", flat["layout"])
	}
	if fmt.Sprint(flat["rows"]) != "3" {
		t.Errorf("the rows of the table: %v", flat["rows"])
	}
	o := offered[0].(map[string]any)
	if o["name"] != "per cliente" || o["parts"] != "sig-1" || o["key"] != first[0].Key || o["bucket"] == "" || fmt.Sprint(o["rows"]) != "42" {
		t.Errorf("the aggregate offered: %v", o)
	}
	// the draft is never answered from them
	w.ask(w.editor, m.ID, map[string]any{"measures": []string{"Ricavi"}, "version": "draft"})
	if w.eng.last(t, "/semantic/query").Body["aggregates"] != nil {
		t.Errorf("the draft was offered aggregates")
	}
	// the audit says which aggregate answered
	w.eng.on(func(a semanticAsked) (int, string) {
		if a.Path == "/semantic/query" {
			return 200, `{"columns": [], "rows": [], "truncated": false, "warnings": [], "tables": [], "aggregate": "per cliente"}`
		}
		return w.eng.defaults(a)
	})
	w.ask(w.viewer, m.ID, map[string]any{"measures": []string{"Ricavi"}})
	if got := w.audited("semantic_model.query"); len(got) == 0 || got[len(got)-1]["detail"].(map[string]any)["aggregate"] != "per cliente" {
		t.Errorf("the audit does not say the aggregate: %v", got)
	}
	// explain says which was read, and the answer without it does not
	w.eng.on(func(a semanticAsked) (int, string) {
		if a.Path == "/semantic/query" {
			return 200, `{"columns": [], "rows": [], "truncated": false, "warnings": [], "tables": [], "aggregate": "per cliente", "chain": [{"type": "group_by"}], "path": [{"aggregate": "per cliente", "rows": 42, "on_server": true, "weight": null, "chosen": true}]}`
		}
		return w.eng.defaults(a)
	})
	explained := w.call(w.editor, http.MethodPost, w.path(m.ID, "/query"), map[string]any{"measures": []string{"Ricavi"}, "explain": true})
	if !strings.Contains(explained.Body.String(), `"aggregate":"per cliente"`) || !strings.Contains(explained.Body.String(), `"path":[{`) {
		t.Errorf("explain: %s", explained.Body)
	}
	if plain := w.call(w.viewer, http.MethodPost, w.path(m.ID, "/query"), map[string]any{"measures": []string{"Ricavi"}}); strings.Contains(plain.Body.String(), "aggregate") {
		t.Errorf("an answer without explain names the aggregate: %s", plain.Body)
	}

	// the next run replaces the files: the old ones are queued for deletion, and a new publication makes them stale
	w.withSideOutputs(50)
	again, code, body := w.run(w.editor, m.ID)
	if code != http.StatusAccepted {
		t.Fatalf("%d %s", code, body)
	}
	w.finish(w.editor, again.RunID)
	if n := w.count(`SELECT count(*) FROM pending_blob_deletions WHERE key = $1`, first[0].Key); n != 1 {
		t.Errorf("the files of the run before are not queued for deletion: %d", n)
	}
	body2 := w.read(w.call(w.editor, http.MethodGet, w.path(m.ID, ""), nil).Body)
	if rec := w.call(w.editor, http.MethodPatch, w.path(m.ID, ""), map[string]any{"model": w.materialized(w.folder, map[string]any{
		"aggregates": []any{map[string]any{"name": "per cliente", "grain": []any{"Cliente"}}},
		"measures":   []any{map[string]any{"name": "Costi", "expression": "SUM([sales.cost])"}}}), "base_hash": body2.DraftHash}); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	w.publish(w.editor, m.ID)
	w.ask(w.viewer, m.ID, map[string]any{"measures": []string{"Costi"}})
	if got := w.eng.last(t, "/semantic/query").Body; got["aggregates"] != nil || got["flat"] != nil {
		t.Errorf("a new publication is asked from the files of the version before: %v", got)
	}
}

func TestTheAggregatesOfARunThatFailedAreQueuedForDeletion(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.create(w.editor, w.folder, "Sales", w.materialized(w.folder, map[string]any{"aggregates": []any{map[string]any{"name": "a", "grain": []any{"Cliente"}}}}))
	w.publish(w.editor, m.ID)
	run, code, body := w.run(w.editor, m.ID)
	if code != http.StatusAccepted {
		t.Fatalf("%d %s", code, body)
	}
	key := aggregatesOf(w, run.RunID)[0].Key
	w.eng.tasksAre("FAILURE")
	if rec := w.call(w.editor, http.MethodGet, fmt.Sprintf("/runs/%d", run.RunID), nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "FAILURE") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if n := w.count(`SELECT count(*) FROM pending_blob_deletions WHERE key = $1`, key); n != 1 {
		t.Errorf("the file of a failed run is not queued for deletion: %d", n)
	}
	// and nothing is offered from it
	w.ask(w.viewer, m.ID, map[string]any{"measures": []string{"Ricavi"}})
	if w.eng.last(t, "/semantic/query").Body["aggregates"] != nil {
		t.Errorf("offered the aggregates of a failed run")
	}
}

func TestAnAggregateFilesFollowTheModelIntoTheTrashAndOut(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.create(w.editor, w.folder, "Sales", w.materialized(w.folder, map[string]any{"aggregates": []any{map[string]any{"name": "a", "grain": []any{"Cliente"}}}}))
	w.publish(w.editor, m.ID)
	w.withSideOutputs(7)
	run, code, body := w.run(w.editor, m.ID)
	if code != http.StatusAccepted {
		t.Fatalf("%d %s", code, body)
	}
	w.finish(w.editor, run.RunID)
	key := aggregatesOf(w, run.RunID)[0].Key
	// a person who cannot see the table does not read the rows of its aggregate (they count the model's groups over every row)
	if _, err := w.db.Exec(w.ctx, `UPDATE datasources SET project_id = $1 WHERE project_id = $2 AND name = 'Wide'`, w.folderOf("Elsewhere"), w.folder); err != nil {
		t.Fatal(err)
	}
	rec := w.call(w.viewer, http.MethodGet, w.path(m.ID, "/runs"), nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"aggregates":[{"name":"a","rows":null}]`) {
		t.Errorf("the rows of an aggregate to someone who does not see the table: %d %s", rec.Code, rec.Body)
	}
	// deleted: its files are queued for as long as the trash keeps it, and a restore takes them out of the queue
	if rec := w.call(w.editor, http.MethodDelete, w.path(m.ID, ""), nil); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if n := w.count(`SELECT count(*) FROM pending_blob_deletions WHERE key = $1 AND reason = $2`, key, semanticFilesReason(m.ID)); n != 1 {
		t.Fatalf("the files of a deleted model are not queued: %d", n)
	}
}

func TestAClickHouseRunIsGivenTheCopyOfItsTableToKeep(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.create(w.editor, w.folder, "Sales", w.materialized(w.folder, map[string]any{"engine": "clickhouse"}))
	w.publish(w.editor, m.ID)
	if _, code, body := w.run(w.editor, m.ID); code != http.StatusAccepted {
		t.Fatalf("a run: %d %s", code, body)
	}
	write := w.eng.last(t, "/tasks/transform-data").Body
	copied, _ := write["copy"].(map[string]any)
	if order, _ := copied["order_by"].([]any); write["engine"] != "clickhouse" || len(order) != 2 || order[0] != "Regione" ||
		copied["group"] != fmt.Sprintf("semantic-model:%d", m.ID) || fmt.Sprint(copied["bloom"]) != "[Cliente]" {
		t.Errorf("the copy given to the engine: %v (engine %v)", write["copy"], write["engine"])
	}
	if write["warm"] != nil {
		t.Errorf("a ClickHouse run asked to warm the preview cache: %v", write["warm"])
	}
}

// ── the automatic aggregates (docs/specs/semantic-model-paths.md) ───────────────────────────────────────────

// withAutomatic makes the engine answer a finished task as the worker does when it chose one automatic aggregate, at the
// first of the places it was given.
func (w *semanticWorld) withAutomatic() {
	w.eng.on(func(a semanticAsked) (int, string) {
		w.eng.mu.Lock()
		status := w.eng.taskStatus
		w.eng.mu.Unlock()
		if !strings.HasPrefix(a.Path, "/tasks/task-") || status != "SUCCESS" {
			return w.eng.defaults(a)
		}
		calls := w.eng.calls("/tasks/transform-data")
		spec, _ := calls[len(calls)-1].Body["auto_aggregates"].(map[string]any)
		slots, _ := spec["slots"].([]any)
		if len(slots) == 0 {
			return w.eng.defaults(a)
		}
		return 200, fmt.Sprintf(`{"status": "SUCCESS", "result": {"rows_written": 3, "columns": [{"name": "Cliente", "dtype": "String"}],
			"auto_aggregates": [{"name": "Regione · Cliente", "key": %q, "grain": ["Regione", "Cliente"], "rows": 7, "parts": "sig-1"}]}}`, slots[0])
	})
}

func TestARunIsToldWhatTheModelWasAskedAndKeepsTheAggregatesItChose(t *testing.T) {
	w := newSemanticWorld(t)
	live := w.create(w.editor, w.folder, "Live", w.model(map[string]any{"auto_aggregates": true}))
	if rec := w.call(w.editor, http.MethodPost, w.path(live.ID, "/publish"), nil); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "auto_aggregates") {
		t.Fatalf("publishing a live model with automatic aggregates: %d %s", rec.Code, rec.Body)
	}
	m := w.create(w.editor, w.folder, "Sales", w.materialized(w.folder, map[string]any{"auto_aggregates": true}))
	other := w.create(w.editor, w.folder, "Other", w.materialized(w.folder, map[string]any{"materialized": map[string]any{"name": "Wide2", "project_id": w.folder}}))
	w.publish(w.editor, m.ID)
	w.publish(w.editor, other.ID)
	question := map[string]any{"measures": []string{"Ricavi"}, "attributes": []string{"Cliente"},
		"filters": []any{map[string]any{"attribute": "Cliente", "op": "=", "value": "a-secret-name"}}}
	w.ask(w.viewer, m.ID, map[string]any{"measures": []string{"Ricavi"}})
	w.ask(w.viewer, m.ID, question)
	w.ask(w.editor, m.ID, question)
	w.ask(w.editor, other.ID, map[string]any{"attributes": []string{"Cliente"}})
	w.exec(`UPDATE audit_logs SET ts = ts - interval '31 days' WHERE action = 'semantic_model.query' AND detail LIKE '%"attributes": []%'`)
	w.withAutomatic()
	run, code, body := w.run(w.editor, m.ID)
	if code != http.StatusAccepted {
		t.Fatalf("%d %s", code, body)
	}
	spec, _ := w.eng.last(t, "/tasks/transform-data").Body["auto_aggregates"].(map[string]any)
	shapes, _ := json.Marshal(spec["shapes"])
	if string(shapes) != `[{"attributes":["Cliente"],"columns":[],"count":2,"filters":["Cliente"],"measures":["Ricavi"]}]` {
		t.Errorf("what the model was asked: %s", shapes)
	}
	whole, _ := json.Marshal(spec)
	if strings.Contains(string(whole), "a-secret-name") || strings.Contains(string(whole), w.viewer.Email) {
		t.Errorf("a value or a person among what the run is told: %s", whole)
	}
	tables, _ := spec["tables"].(map[string]any)
	if slots, _ := spec["slots"].([]any); len(slots) != 8 || tables["sales"] == nil || spec["model"] == nil {
		t.Fatalf("what the run is told: %s", whole)
	}
	if got := aggregatesOf(w, run.RunID); len(got) != 8 || !got[0].Auto || got[0].Name != "" {
		t.Errorf("the places of a run still going: %+v", got)
	}
	w.finish(w.editor, run.RunID)
	kept := aggregatesOf(w, run.RunID)
	if len(kept) != 1 || kept[0].Name != "Regione · Cliente" || *kept[0].Rows != 7 || !kept[0].Auto || strings.Join(kept[0].Grain, "|") != "Regione|Cliente" {
		t.Fatalf("the record once closed: %+v", kept)
	}
	if rec := w.call(w.editor, http.MethodGet, w.path(m.ID, "/runs"), nil); !strings.Contains(rec.Body.String(), `"aggregates":[{"name":"Regione · Cliente","rows":7,"auto":true}]`) {
		t.Errorf("the runs: %s", rec.Body)
	}
	w.ask(w.viewer, m.ID, map[string]any{"measures": []string{"Ricavi"}})
	offered, _ := w.eng.last(t, "/semantic/query").Body["aggregates"].([]any)
	if len(offered) != 1 || fmt.Sprint(offered[0].(map[string]any)["grain"]) != "[Regione Cliente]" || offered[0].(map[string]any)["parts"] != "sig-1" {
		t.Fatalf("aggregates offered: %v", offered)
	}
	// the next run replaces it
	again, _, _ := w.run(w.editor, m.ID)
	w.finish(w.editor, again.RunID)
	if n := w.count(`SELECT count(*) FROM pending_blob_deletions WHERE key LIKE 'semantic/%'`); n != 1 {
		t.Errorf("%d files queued for deletion, want the replaced one", n)
	}
	// a version without them lets go of the files the last run wrote
	w.withAutomatic()
	last, _, _ := w.run(w.editor, m.ID)
	w.finish(w.editor, last.RunID)
	files := aggregatesOf(w, last.RunID)
	off := w.materialized(w.folder, map[string]any{"auto_aggregates": false})
	if rec := w.call(w.editor, http.MethodPatch, w.path(m.ID, ""), map[string]any{"model": off, "base_hash": w.read(w.call(w.editor, http.MethodGet, w.path(m.ID, ""), nil).Body).DraftHash}); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	w.publish(w.editor, m.ID)
	bare, _, _ := w.run(w.editor, m.ID)
	w.finish(w.editor, bare.RunID)
	if len(files) != 1 || len(aggregatesOf(w, bare.RunID)) != 0 || w.count(`SELECT count(*) FROM pending_blob_deletions WHERE key = $1`, files[0].Key) != 1 {
		t.Errorf("switched off, the last files are left on the storage: %+v", files)
	}
	// a model that does not ask for them sends the engine nothing new
	if _, code, body := w.run(w.editor, other.ID); code != http.StatusAccepted {
		t.Fatalf("%d %s", code, body)
	}
	if got, there := w.eng.last(t, "/tasks/transform-data").Body["auto_aggregates"]; there {
		t.Errorf("a model without the switch was sent %v", got)
	}
}

func TestTheShapeOfAQuestionIsItsNames(t *testing.T) {
	for detail, want := range map[string]string{
		`{"measures": ["B", "A", "A"], "attributes": ["Y"], "filters": [{"attribute": "R", "op": "in", "values": [1]}, {"attribute": "D"}]}`: `{"measures":["A","B"],"attributes":["Y"],"columns":[],"filters":["D","R"],"count":0}`,
		`{"measures": ["A"], "attributes": [], "filters": ["[{\"attribute\": \"R\", …"]}`:                                                    "",
		`{"measures": [], "attributes": [], "filters": []}`:                                                                                  "",
		`{"measures": 3}`: "",
		`not json`:        "",
	} {
		s, ok := semanticShapeOf(detail)
		got, _ := json.Marshal(s)
		if ok != (want != "") || (ok && string(got) != want) {
			t.Errorf("%s: %v %s", detail, ok, got)
		}
	}
}
