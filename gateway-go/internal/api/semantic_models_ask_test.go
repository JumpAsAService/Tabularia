package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/engine"
)

// A semantic model asked and checked (docs/specs/semantic-models.md, piece 4a) on a PostgreSQL the
// Python migrations made, with a stand-in for the engine's /semantic/check and /semantic/query:
// who may ask what, with whose authority the tables are read, what reaches the engine, what is
// said of a table the asker may not read, how the engine's refusals are told, what is audited,
// and what publishing and checking keep of the keys.

// semanticAsked is a request the stand-in engine got.
type semanticAsked struct {
	Method string
	Path   string
	Body   map[string]any
}

// semanticEngine is the stand-in: it records what it is asked and answers by `reply` (the defaults
// of a model with no problem when it is nil, or answers with nothing for a path it has no default for).
type semanticEngine struct {
	mu    sync.Mutex
	asked []semanticAsked
	reply func(a semanticAsked) (int, string)
	srv   *httptest.Server
	// what a task of the engine says (GET /tasks/{id}): STARTED until a test says SUCCESS or FAILURE
	taskStatus string
}

func newSemanticEngine(t *testing.T, d *Deps) *semanticEngine {
	e := &semanticEngine{}
	e.srv = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		a := semanticAsked{Method: r.Method, Path: r.URL.Path}
		_ = json.NewDecoder(r.Body).Decode(&a.Body)
		e.mu.Lock()
		e.asked = append(e.asked, a)
		reply := e.reply
		e.mu.Unlock()
		status, body := e.defaults(a)
		if reply != nil {
			status, body = reply(a)
		}
		rw.Header().Set("Content-Type", "application/json")
		rw.WriteHeader(status)
		_, _ = rw.Write([]byte(body))
	}))
	t.Cleanup(e.srv.Close)
	c, err := engine.New(e.srv.URL, "a test fernet key, not of anything")
	if err != nil {
		t.Fatal(err)
	}
	d.Engine = c
	return e
}

func (e *semanticEngine) defaults(a semanticAsked) (int, string) {
	switch a.Path {
	case "/semantic/check":
		// as the engine's: the keys are null unless they were asked for
		if a.Body["keys"] == true {
			return 200, `{"problems": [], "keys": [], "warnings": []}`
		}
		return 200, `{"problems": [], "keys": null, "warnings": []}`
	case "/semantic/describe":
		// the columns of a question, as the engine's describe says them: attributes are text, measures decimals that add up
		q, _ := a.Body["question"].(map[string]any)
		cols := []map[string]any{}
		for _, n := range q["attributes"].([]any) {
			cols = append(cols, map[string]any{"name": n, "kind": "text", "format": "", "role": "attribute", "reagg": nil, "many": false})
		}
		for _, n := range q["measures"].([]any) {
			cols = append(cols, map[string]any{"name": n, "kind": "float", "format": "", "role": "measure", "reagg": "sum", "many": false})
		}
		b, _ := json.Marshal(map[string]any{"columns": cols, "warnings": []any{}})
		return 200, string(b)
	case "/semantic/query":
		chain := ""
		if a.Body["explain"] == true {
			chain = `, "chain": [{"type": "join"}]`
		}
		return 200, `{"columns": [{"name": "Ricavi", "kind": "number", "format": null}], "rows": [{"Ricavi": 10}],
			"truncated": false, "warnings": [], "tables": []` + chain + `}`
	}
	// piece 6: the wide table's chain, the readers of a folder and the engine's tasks
	switch {
	case a.Path == "/semantic/compile" && a.Body["form"] == "aggregate":
		// an aggregate is worked out from the wide table the same task writes
		wide, _ := a.Body["wide"].(map[string]any)
		return 200, fmt.Sprintf(`{"empty": false, "plan": {"bucket": %q, "input_key": %q, "operations": [{"type": "group_by", "params": {}}],
			"columns": [], "tables": [], "warnings": [], "aggregate": %q, "parts": "sig-1", "layout": {"order_by": ["Cliente"], "minmax": [], "bloom": []}}}`, wide["bucket"], wide["key"], a.Body["aggregate"])
	case a.Path == "/semantic/compile" && a.Body["form"] == "flatten":
		// the wide table also says how it is sorted and indexed
		return 200, `{"empty": false, "plan": {"bucket": "data-prep", "input_key": "datasets/sales.parquet",
			"operations": [{"type": "select", "params": {"columns": ["Cliente"]}}], "columns": [{"name": "Cliente", "kind": "text", "format": ""}],
			"tables": ["sales", "customer"], "warnings": [],
			"layout": {"order_by": ["Regione", "Data ordine"], "minmax": ["Data ordine.year"], "bloom": ["Cliente"]}}}`
	case a.Path == "/semantic/compile":
		return 200, `{"empty": false, "plan": {"bucket": "data-prep", "input_key": "datasets/sales.parquet",
			"operations": [{"type": "select", "params": {"columns": ["Cliente"]}}], "columns": [{"name": "Cliente", "kind": "text", "format": ""}],
			"tables": ["sales", "customer"], "warnings": []}}`
	case a.Path == "/tasks/preview/cancel":
		return 200, `{"cancelled": true}`
	case a.Path == "/semantic/readers":
		return 200, `{"rules": 1, "readers": 1, "lacking_count": 0, "lacking": []}`
	case a.Path == "/tasks/transform-data":
		e.mu.Lock()
		n := len(e.asked)
		e.mu.Unlock()
		return 200, fmt.Sprintf(`{"task_id": "task-%d"}`, n)
	case strings.HasPrefix(a.Path, "/tasks/"):
		e.mu.Lock()
		status := e.taskStatus
		e.mu.Unlock()
		switch status {
		case "SUCCESS":
			return 200, `{"status": "SUCCESS", "result": {"rows_written": 3, "columns": [{"name": "Cliente", "dtype": "String"}]}}`
		case "FAILURE":
			return 200, `{"status": "FAILURE", "error": "the engine failed", "result": {}}`
		}
		return 200, `{"status": "STARTED"}`
	}
	return 404, `{"detail": "no such route"}`
}

// tasksAre says what the engine answers of every task from now on.
func (e *semanticEngine) tasksAre(status string) {
	e.mu.Lock()
	e.taskStatus = status
	e.mu.Unlock()
}

// on answers the paths of the engine's `semantic` routes the way `f` says, from now on.
func (e *semanticEngine) on(f func(a semanticAsked) (int, string)) {
	e.mu.Lock()
	e.reply = f
	e.mu.Unlock()
}

// calls are the requests to one path.
func (e *semanticEngine) calls(path string) []semanticAsked {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []semanticAsked
	for _, a := range e.asked {
		if a.Path == path {
			out = append(out, a)
		}
	}
	return out
}

func (e *semanticEngine) last(t *testing.T, path string) semanticAsked {
	t.Helper()
	c := e.calls(path)
	if len(c) == 0 {
		t.Fatalf("the engine was not asked %s", path)
	}
	return c[len(c)-1]
}

type semanticAnswer2 struct {
	Columns     []map[string]any `json:"columns"`
	Rows        []map[string]any `json:"rows"`
	Truncated   bool             `json:"truncated"`
	Warnings    []map[string]any `json:"warnings"`
	Datasources []struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	} `json:"datasources"`
	Version *int64          `json:"version"`
	Engine  string          `json:"engine"`
	Chain   json.RawMessage `json:"chain"`
	Detail  string          `json:"detail"`
}

func (w *semanticWorld) ask(u *auth.User, id int64, body map[string]any) (*httptest.ResponseRecorder, semanticAnswer2) {
	w.t.Helper()
	rec := w.call(u, http.MethodPost, w.path(id, "/query"), body)
	var a semanticAnswer2
	_ = json.Unmarshal(rec.Body.Bytes(), &a)
	return rec, a
}

func (w *semanticWorld) publish(u *auth.User, id int64) {
	w.t.Helper()
	if rec := w.call(u, http.MethodPost, w.path(id, "/publish"), nil); rec.Code != http.StatusOK {
		w.t.Fatalf("publish: %d %s", rec.Code, rec.Body)
	}
}

// folderOf makes a folder that `who` may view (and nobody else but the administrators).
func (w *semanticWorld) folderOf(name string, who ...*auth.User) int64 {
	id := w.mk("projects", row{"name": name})
	for _, u := range who {
		w.mk("permissions", row{"project_id": id, "user_id": u.ID, "capability": "view"})
	}
	return id
}

// ds is a datasource with data, its key named after it.
func (w *semanticWorld) ds(name string, folder int64) (int64, string) {
	key := "datasets/" + name + ".parquet"
	return w.mk("datasources", row{"name": name, "project_id": folder, "bucket": "data-prep", "key": key}), key
}

func (w *semanticWorld) audited(action string) []map[string]any {
	w.t.Helper()
	rows, err := w.db.Query(w.ctx, `SELECT outcome, actor_label, target_label, detail FROM audit_logs WHERE action = $1 ORDER BY id`, action)
	if err != nil {
		w.t.Fatal(err)
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var outcome, actor, target string
		var detail *string
		if err := rows.Scan(&outcome, &actor, &target, &detail); err != nil {
			w.t.Fatal(err)
		}
		e := map[string]any{"outcome": outcome, "actor": actor, "target": target}
		if detail != nil {
			var d map[string]any
			if err := json.Unmarshal([]byte(*detail), &d); err != nil {
				w.t.Fatalf("an audit detail: %v: %s", err, *detail)
			}
			e["detail"] = d
		}
		out = append(out, e)
	}
	return out
}

func TestAPublishedModelIsAskedByWhoeverViewsItAndTheDraftByWhoeverEditsIt(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.create(w.editor, w.folder, "Sales", w.model(nil))
	question := map[string]any{"measures": []string{"Ricavi"}, "attributes": []string{"Cliente"},
		"filters": []any{map[string]any{"attribute": "Cliente", "op": "in", "values": []string{"a", "b"}}},
		"sort":    []any{map[string]any{"by": "Ricavi", "direction": "desc"}}, "limit": 50}

	// never published: asked without `draft`, it says so (whoever asks), and the engine is not asked
	for _, u := range []*auth.User{w.viewer, w.editor, w.admin} {
		rec, a := w.ask(u, m.ID, question)
		if rec.Code != http.StatusConflict || !strings.Contains(a.Detail, "not published yet") {
			t.Fatalf("a model never published, asked by %s: %d %s", u.FullName, rec.Code, rec.Body)
		}
	}
	if n := len(w.eng.calls("/semantic/query")); n != 0 {
		t.Fatalf("the engine was asked %d times of a model not published", n)
	}
	// someone who does not see the model gets the 404 of a model that is not there, whatever they ask
	for _, body := range []map[string]any{question, {"version": "draft"}, {"explain": true}} {
		if rec, _ := w.ask(w.stranger, m.ID, body); rec.Code != http.StatusNotFound {
			t.Fatalf("a stranger: %d %s", rec.Code, rec.Body)
		}
	}
	// the draft is for whoever edits: the editor and the administrator, not a reader
	draft := map[string]any{"measures": []string{"Ricavi"}, "version": "draft"}
	for _, u := range []*auth.User{w.editor, w.admin} {
		rec, a := w.ask(u, m.ID, draft)
		if rec.Code != http.StatusOK || a.Version != nil || len(a.Rows) != 1 {
			t.Fatalf("the draft asked by %s: %d %s", u.FullName, rec.Code, rec.Body)
		}
	}
	if rec, _ := w.ask(w.viewer, m.ID, draft); rec.Code != http.StatusForbidden {
		t.Fatalf("the draft asked by a viewer: %d %s", rec.Code, rec.Body)
	}

	w.publish(w.editor, m.ID)
	for _, u := range []*auth.User{w.viewer, w.editor, w.admin} {
		rec, a := w.ask(u, m.ID, question)
		if rec.Code != http.StatusOK || a.Version == nil || *a.Version != 1 || len(a.Rows) != 1 || a.Engine == "" || len(a.Chain) != 0 {
			t.Fatalf("the published version asked by %s: %d %s", u.FullName, rec.Code, rec.Body)
		}
		// an answer is one person's: no cache holds it for another
		if cc := rec.Header().Get("Cache-Control"); !strings.Contains(cc, "no-store") || !strings.Contains(cc, "private") {
			t.Errorf("Cache-Control of an answer: %q", cc)
		}
		if len(a.Datasources) != 1 || a.Datasources[0].ID != w.facts || a.Datasources[0].Name != "sales" {
			t.Errorf("the datasources read: %+v", a.Datasources)
		}
	}
	if rec, _ := w.ask(w.stranger, m.ID, question); rec.Code != http.StatusNotFound {
		t.Fatalf("a stranger asking the published version: %d %s", rec.Code, rec.Body)
	}

	// the chain is the author's: asked with `explain`, a reader is refused and the editor gets it
	explain := map[string]any{"measures": []string{"Ricavi"}, "explain": true}
	if rec, _ := w.ask(w.viewer, m.ID, explain); rec.Code != http.StatusForbidden {
		t.Fatalf("explain by a viewer: %d %s", rec.Code, rec.Body)
	}
	before := len(w.eng.calls("/semantic/query"))
	rec, a := w.ask(w.editor, m.ID, explain)
	if rec.Code != http.StatusOK || !strings.Contains(string(a.Chain), `"join"`) {
		t.Fatalf("explain by an editor: %d %s", rec.Code, rec.Body)
	}
	if got := w.eng.last(t, "/semantic/query").Body["explain"]; got != true || len(w.eng.calls("/semantic/query")) != before+1 {
		t.Errorf("the engine was asked to explain: %v", got)
	}
	// and what a reader asks never asks the engine for the chain, even where the engine would say it
	w.ask(w.viewer, m.ID, map[string]any{"measures": []string{"Ricavi"}})
	if got := w.eng.last(t, "/semantic/query").Body["explain"]; got != false {
		t.Errorf("a reader's question asked for the chain: %v", got)
	}

	// what reached the engine: the version published (not the draft edited since), the question as
	// it was, the tables by alias with the datasource's current version, the asker, the slot
	edited := w.model(map[string]any{"measures": []any{map[string]any{"name": "Ricavi", "expression": "SUM([sales.cost])"}}})
	rec = w.call(w.editor, http.MethodPatch, w.path(m.ID, ""), map[string]any{"model": edited,
		"base_hash": w.read(w.call(w.editor, http.MethodGet, w.path(m.ID, ""), nil).Body).DraftHash})
	w.status(rec.Body, http.StatusOK, rec.Code)
	if rec, _ := w.ask(w.viewer, m.ID, question); rec.Code != http.StatusOK {
		t.Fatalf("asked after an edit: %d %s", rec.Code, rec.Body)
	}
	got := w.eng.last(t, "/semantic/query").Body
	if model, _ := json.Marshal(got["model"]); !strings.Contains(string(model), "SUM([sales.amount])") || strings.Contains(string(model), "sales.cost") {
		t.Errorf("the engine was given the draft, not the published version: %s", model)
	}
	q := got["question"].(map[string]any)
	if fmt.Sprint(q["measures"]) != "[Ricavi]" || fmt.Sprint(q["limit"]) != "50" || len(q["filters"].([]any)) != 1 || len(q["sort"].([]any)) != 1 {
		t.Errorf("the question: %v", q)
	}
	tables := got["tables"].(map[string]any)
	sales := tables["sales"].(map[string]any)["source"].(map[string]any)
	if len(tables) != 2 || sales["bucket"] == "" || sales["key"] == "" || got["slot"] == "" || got["engine"] == "" {
		t.Errorf("the tables and the rest: %v", got)
	}
	// the draft asked now is the edited one
	if rec, a := w.ask(w.editor, m.ID, draft); rec.Code != http.StatusOK || a.Version != nil {
		t.Fatalf("the draft after an edit: %d %s", rec.Code, rec.Body)
	}
	if model, _ := json.Marshal(w.eng.last(t, "/semantic/query").Body["model"]); !strings.Contains(string(model), "sales.cost") {
		t.Errorf("the draft was not sent: %s", model)
	}

	// the body: a limit out of its bounds, a version that is neither, a key that is not read
	for _, bad := range []map[string]any{{"limit": 10001}, {"limit": 0}, {"version": "v1"}, {"measures": "Ricavi"}, {"nope": 1}} {
		if rec, _ := w.ask(w.viewer, m.ID, bad); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%v: %d %s", bad, rec.Code, rec.Body)
		}
	}
}

func TestAModelIsAskedOnItsOwnEngineWhileTheAdministratorAllowsIt(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.create(w.editor, w.folder, "Sales", w.model(map[string]any{"engine": "chdb"}))
	draft := map[string]any{"measures": []string{"Ricavi"}, "version": "draft"}
	if rec, _ := w.ask(w.editor, m.ID, draft); rec.Code != http.StatusOK {
		t.Fatalf("asked: %d %s", rec.Code, rec.Body)
	}
	if got := w.eng.last(t, "/semantic/query").Body["engine"]; got != "chdb" {
		t.Errorf("the engine asked on: %v", got)
	}
	// an engine the administrator turned off is refused with the engines that can be used, not swapped
	if _, err := w.db.Exec(w.ctx, `INSERT INTO disabled_engines (engine_id, disabled_at) VALUES ('chdb', now())`); err != nil {
		t.Fatal(err)
	}
	before := len(w.eng.calls("/semantic/query"))
	if rec, a := w.ask(w.editor, m.ID, draft); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(a.Detail, "cannot be used: chdb") {
		t.Fatalf("on an engine turned off: %d %s", rec.Code, rec.Body)
	}
	if n := len(w.eng.calls("/semantic/query")); n != before {
		t.Errorf("the engine was asked on an engine turned off")
	}
}

func TestAPublishedModelReadsWithThePublishersAuthorityAndTheDraftWithTheAskers(t *testing.T) {
	w := newSemanticWorld(t)
	secret := w.folderOf("Secret", w.editor)
	hiddenID, hiddenKey := w.ds("payroll_secret", secret)
	// the editor edits the model and reads the table; the other editor may edit the model and not read it
	editor2 := w.user("editor2", false)
	w.mk("permissions", row{"project_id": w.folder, "user_id": editor2.ID, "capability": "edit"})

	m := w.create(w.editor, w.folder, "Pay", w.model(map[string]any{
		"facts": map[string]any{"alias": "sales", "datasource_id": hiddenID}}))
	w.publish(w.editor, m.ID)
	question := map[string]any{"measures": []string{"Ricavi"}}

	// a reader of the model who reads none of its tables asks the published version, which reads with the publisher's rights
	rec, a := w.ask(w.viewer, m.ID, question)
	if rec.Code != http.StatusOK {
		t.Fatalf("the reader: %d %s", rec.Code, rec.Body)
	}
	if src := w.eng.last(t, "/semantic/query").Body["tables"].(map[string]any)["sales"].(map[string]any)["source"].(map[string]any); src["key"] != hiddenKey {
		t.Errorf("the table read: %v", src)
	}
	// and is told of the datasources it may read only: the secret one is not named
	if len(a.Datasources) != 1 || a.Datasources[0].ID != w.facts {
		t.Errorf("the datasources the reader may see: %+v", a.Datasources)
	}
	for _, d := range a.Datasources {
		if d.ID == hiddenID || d.Name == "payroll_secret" {
			t.Errorf("a datasource the reader cannot read is named: %+v", a.Datasources)
		}
	}
	if strings.Contains(rec.Body.String(), "payroll_secret") {
		t.Errorf("the answer names the datasource: %s", rec.Body)
	}
	// ... but not the draft, which reads with one's own rights (and needs EDIT first)
	if rec, _ := w.ask(w.viewer, m.ID, map[string]any{"version": "draft"}); rec.Code != http.StatusForbidden {
		t.Fatalf("the draft by a reader: %d %s", rec.Code, rec.Body)
	}
	rec, a = w.ask(editor2, m.ID, map[string]any{"version": "draft"})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("the draft by an editor who cannot read its table: %d %s", rec.Code, rec.Body)
	}
	var refused struct {
		Problems []struct{ Path, Message string }
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &refused)
	unreadable := ""
	if len(refused.Problems) == 0 || refused.Problems[0].Path != "facts.datasource_id" {
		t.Fatalf("the problems: %s", rec.Body)
	}
	unreadable = refused.Problems[0].Message
	if strings.Contains(rec.Body.String(), "payroll_secret") {
		t.Errorf("the refusal names the table: %s", rec.Body)
	}
	// and the published version, which the same editor asks as a reader, answers
	if rec, _ := w.ask(editor2, m.ID, question); rec.Code != http.StatusOK {
		t.Fatalf("the published version by the second editor: %d %s", rec.Code, rec.Body)
	}
	before := len(w.eng.calls("/semantic/query"))

	// a table that does not exist is said as one that cannot be read
	gone, _ := w.ds("gone", secret)
	other := w.create(w.editor, w.folder, "Gone", w.model(map[string]any{"facts": map[string]any{"alias": "sales", "datasource_id": gone}}))
	if _, err := w.db.Exec(w.ctx, `DELETE FROM datasources WHERE id = $1`, gone); err != nil {
		t.Fatal(err)
	}
	rec, _ = w.ask(w.editor, other.ID, map[string]any{"version": "draft"})
	_ = json.Unmarshal(rec.Body.Bytes(), &refused)
	missing := ""
	if len(refused.Problems) > 0 {
		missing = refused.Problems[0].Message
	}
	if rec.Code != http.StatusUnprocessableEntity || missing != strings.Replace(unreadable, fmt.Sprint(hiddenID), fmt.Sprint(gone), 1) {
		t.Fatalf("a table that is gone, said %q (want the words of %q): %d %s", missing, unreadable, rec.Code, rec.Body)
	}

	// the publisher stops reading the table: the model says to publish it again, to anyone, and names nothing
	if _, err := w.db.Exec(w.ctx, `DELETE FROM permissions WHERE project_id = $1 AND user_id = $2`, secret, w.editor.ID); err != nil {
		t.Fatal(err)
	}
	for _, u := range []*auth.User{w.viewer, w.admin, w.editor} {
		rec, _ := w.ask(u, m.ID, question)
		var body struct{ Detail string }
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		if rec.Code != http.StatusUnprocessableEntity || body.Detail != smRepublish {
			t.Fatalf("a publisher who lost the table, asked by %s: %d %s", u.FullName, rec.Code, rec.Body)
		}
		for _, leak := range []string{"payroll_secret", fmt.Sprint(hiddenID), hiddenKey, "sales"} {
			if strings.Contains(rec.Body.String(), leak) {
				t.Errorf("the refusal names %q: %s", leak, rec.Body)
			}
		}
	}
	if len(w.eng.calls("/semantic/query")) != before {
		t.Errorf("the engine was asked of a model whose publisher cannot read its tables")
	}
	// a publisher who is gone or deactivated: the same, in other words
	w.mk("permissions", row{"project_id": secret, "user_id": w.editor.ID, "capability": "view"})
	if rec, _ := w.ask(w.viewer, m.ID, question); rec.Code != http.StatusOK {
		t.Fatalf("the publisher reads it again: %d %s", rec.Code, rec.Body)
	}
	if _, err := w.db.Exec(w.ctx, `UPDATE users SET is_active = false WHERE id = $1`, w.editor.ID); err != nil {
		t.Fatal(err)
	}
	rec, _ = w.ask(w.viewer, m.ID, question)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "no longer there") {
		t.Fatalf("a publisher who is deactivated: %d %s", rec.Code, rec.Body)
	}
	if _, err := w.db.Exec(w.ctx, `UPDATE semantic_models SET published_by = NULL WHERE id = $1`, m.ID); err != nil {
		t.Fatal(err)
	}
	rec, _ = w.ask(w.viewer, m.ID, question)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "no longer there") {
		t.Fatalf("a publisher who is gone: %d %s", rec.Code, rec.Body)
	}
}

func TestTheAskerAndTheRowRulesPermissionsReachTheEngineAndNoNameIsLeaked(t *testing.T) {
	w := newSemanticWorld(t)
	hr := w.folderOf("HR", w.editor)
	permsID, permsKey := w.ds("who_sees_what", hr)
	g := w.mk("groups", row{"name": "analisti"})
	w.mk("groups", row{"name": "altri"})
	w.mk("user_groups", row{"user_id": w.viewer.ID, "group_id": g})
	// a group named like an e-mail (single sign-on makes them from whatever the provider says) would be
	// taken for the person it names in a rule's `who`: it is not sent
	ceo := w.mk("groups", row{"name": "ceo@azienda.it"})
	w.mk("user_groups", row{"user_id": w.viewer.ID, "group_id": ceo})
	m := w.create(w.editor, w.folder, "Ruled", w.model(map[string]any{"row_rules": []any{map[string]any{
		"attribute": "Cliente", "permissions": map[string]any{"datasource_id": permsID, "who": "utente", "value": "cliente"}}}}))
	w.publish(w.editor, m.ID)

	rec, a := w.ask(w.viewer, m.ID, map[string]any{"measures": []string{"Ricavi"}})
	if rec.Code != http.StatusOK {
		t.Fatalf("ask: %d %s", rec.Code, rec.Body)
	}
	got := w.eng.last(t, "/semantic/query").Body
	asker := got["asker"].(map[string]any)
	if asker["email"] != w.viewer.Email || asker["login"] != w.viewer.Email || fmt.Sprint(asker["groups"]) != "[analisti]" {
		t.Errorf("the asker: %v", asker)
	}
	perms := got["permissions"].([]any)
	if len(perms) != 1 || perms[0].(map[string]any)["source"].(map[string]any)["key"] != permsKey {
		t.Errorf("the permissions: %v", perms)
	}
	// the permissions datasource is read with the model's authority and never named to a reader who cannot read it
	if len(a.Datasources) != 1 || a.Datasources[0].ID != w.facts {
		t.Errorf("the datasources the reader may see: %+v", a.Datasources)
	}
	for _, d := range a.Datasources {
		if d.ID == permsID {
			t.Errorf("the permissions datasource is named to a reader: %+v", a.Datasources)
		}
	}
	if strings.Contains(rec.Body.String(), "who_sees_what") {
		t.Errorf("the answer names it: %s", rec.Body)
	}
	// whoever may read it sees it named
	if _, a := w.ask(w.editor, m.ID, map[string]any{"measures": []string{"Ricavi"}}); len(a.Datasources) != 2 {
		t.Errorf("the editor's datasources: %+v", a.Datasources)
	}
	// the audit, which the administrators read, holds everything that was read
	var seen bool
	for _, e := range w.audited("semantic_model.query") {
		det := e["detail"].(map[string]any)
		if strings.Contains(fmt.Sprint(det["datasources"]), "who_sees_what") {
			seen = true
		}
	}
	if !seen {
		t.Errorf("the audit does not hold the permissions datasource: %v", w.audited("semantic_model.query"))
	}
	// the asker of the editor is the editor's own, whatever the model's publisher is
	w.ask(w.admin, m.ID, map[string]any{"measures": []string{"Ricavi"}})
	if got := w.eng.last(t, "/semantic/query").Body["asker"].(map[string]any); got["email"] != w.admin.Email || fmt.Sprint(got["groups"]) != "[]" {
		t.Errorf("the administrator's asker: %v", got)
	}
}

func TestTheEnginesRefusalsAreToldInTheGatewaysWords(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.create(w.editor, w.folder, "Sales", w.model(nil))
	w.publish(w.editor, m.ID)
	question := map[string]any{"measures": []string{"Nope"}}
	for _, c := range []struct {
		name   string
		status int
		body   string
		want   int
		says   string
		never  string
	}{
		{"a question the model cannot answer", 422, `{"detail": "There is no measure «Nope» in the model"}`, 422, "There is no measure «Nope»", ""},
		{"a table whose data is gone", 404, `{"detail": "datasets/secret/x.parquet: no such key"}`, 422, smTableGone, "datasets/secret"},
		{"the engine's own error", 400, `{"detail": "Polars needs another engine"}`, 422, "Polars needs another engine", ""},
		{"a request knocked down", 409, `{"detail": "superseded"}`, 409, smSuperseded, ""},
		{"too slow", 504, `{"detail": "timeout"}`, 504, smTooLong, ""},
		{"busy", 429, `{"detail": "too many"}`, 429, "The engine is busy", ""},
		{"broken", 500, `{"detail": "boom"}`, 502, "The engine failed: boom", ""},
		{"a refusal that is the gateway's fault", 401, `{"detail": "no token"}`, 502, smEngineRefused, "no token"},
		{"a text that is no JSON", 502, `upstream sad`, 502, "upstream sad", ""},
	} {
		c := c
		w.eng.on(func(a semanticAsked) (int, string) {
			if a.Path == "/semantic/query" {
				return c.status, c.body
			}
			return 404, `{}`
		})
		rec, a := w.ask(w.viewer, m.ID, question)
		if rec.Code != c.want || !strings.Contains(a.Detail, c.says) || (c.never != "" && strings.Contains(rec.Body.String(), c.never)) {
			t.Errorf("%s: %d %s", c.name, rec.Code, rec.Body)
		}
	}
	// the engine not there at all
	w.eng.srv.Close()
	rec, a := w.ask(w.viewer, m.ID, question)
	if rec.Code != http.StatusServiceUnavailable || a.Detail != smEngineGone {
		t.Errorf("the engine down: %d %s", rec.Code, rec.Body)
	}
	// every question is audited, the failed ones too
	var failures int
	for _, e := range w.audited("semantic_model.query") {
		if e["outcome"] == "failure" {
			failures++
		}
	}
	if failures != 10 {
		t.Errorf("%d failures audited, want 10: %v", failures, w.audited("semantic_model.query"))
	}
}

func TestAQuestionIsAuditedWithWhatWasAskedAndWhatWasRead(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.create(w.editor, w.folder, "Sales", w.model(nil))
	w.publish(w.editor, m.ID)
	filters := []any{map[string]any{"attribute": "Cliente", "op": "=", "value": "Acme"}}
	if rec, _ := w.ask(w.viewer, m.ID, map[string]any{"measures": []string{"Ricavi"}, "attributes": []string{"Cliente"}, "filters": filters}); rec.Code != http.StatusOK {
		t.Fatalf("ask: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := w.ask(w.editor, m.ID, map[string]any{"measures": []string{"Ricavi"}, "version": "draft"}); rec.Code != http.StatusOK {
		t.Fatalf("ask: %d %s", rec.Code, rec.Body)
	}
	// a question refused before it is asked is not a run: nothing is written for it
	w.ask(w.viewer, m.ID, map[string]any{"version": "draft"})
	events := w.audited("semantic_model.query")
	if len(events) != 2 {
		t.Fatalf("%d events: %v", len(events), events)
	}
	first, second := events[0], events[1]
	det := first["detail"].(map[string]any)
	if first["outcome"] != "success" || first["actor"] != w.viewer.Email || first["target"] != "Sales" ||
		fmt.Sprint(det["measures"]) != "[Ricavi]" || fmt.Sprint(det["attributes"]) != "[Cliente]" || det["version"] != float64(1) ||
		det["rows"] != float64(1) || !strings.Contains(fmt.Sprint(det["filters"]), "Acme") || !strings.Contains(fmt.Sprint(det["datasources"]), "sales") {
		t.Errorf("the first event: %v", first)
	}
	if got := second["detail"].(map[string]any)["version"]; got != "draft" {
		t.Errorf("the draft's event: %v", second)
	}
}

func TestAModelIsCheckedBeforeItIsPublishedAndRepeatedKeysOnlyWarn(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.create(w.editor, w.folder, "Sales", w.model(nil))
	problem := `{"problems": [{"path": "measures[0].expression", "item": "The measure «Ricavi»", "message": "There is no column «amount» in «sales»", "pos": 4, "length": 6}],
		"keys": null, "warnings": []}`
	w.eng.on(func(a semanticAsked) (int, string) {
		if a.Path == "/semantic/check" {
			return 200, problem
		}
		return 404, `{}`
	})
	// a formula that does not read: nothing is published, and the 422 says which element
	rec := w.call(w.editor, http.MethodPost, w.path(m.ID, "/publish"), nil)
	a := w.read(rec.Body)
	w.status(rec.Body, http.StatusUnprocessableEntity, rec.Code)
	if len(a.Problems) != 1 || a.Problems[0].Path != "measures[0].expression" || a.Problems[0].Item != "The measure «Ricavi»" {
		t.Fatalf("the problems: %s", rec.Body)
	}
	if n := w.count(`SELECT count(*) FROM semantic_model_versions WHERE model_id = $1`, m.ID); n != 0 {
		t.Fatalf("%d versions after a refused publication", n)
	}
	if got := w.eng.last(t, "/semantic/check").Body; got["keys"] != true || got["model"] == nil || got["tables"] == nil {
		t.Errorf("the check asked: %v", got)
	}

	// a key that repeats: published all the same, with the warning kept on the model
	warning := `{"code": "key_repeats", "table": "customer", "repeated_keys": 2, "message": "In table «customer» the key «id» is not unique: 2 key(s) repeat"}`
	w.eng.on(func(a semanticAsked) (int, string) {
		switch a.Path {
		case "/semantic/check":
			return 200, `{"problems": [], "keys": [{"table": "customer", "on": [["customer_id", "id"]], "repeated_keys": 2, "max_repeat": 3, "rows": 5}],
				"warnings": [` + warning + `]}`
		case "/semantic/query":
			return 200, `{"columns": [], "rows": [], "truncated": false, "warnings": [{"code": "no_rows_visible", "message": "none"}], "tables": []}`
		}
		return 404, `{}`
	})
	rec = w.call(w.editor, http.MethodPost, w.path(m.ID, "/publish"), nil)
	w.status(rec.Body, http.StatusOK, rec.Code)
	var pub struct {
		PublishedVersion *int64 `json:"published_version"`
		LastCheck        *struct {
			Published *struct {
				CheckedAt string           `json:"checked_at"`
				Version   *int64           `json:"version"`
				DraftHash string           `json:"draft_hash"`
				Checked   int              `json:"checked"`
				Tables    []map[string]any `json:"tables"`
				Warnings  []map[string]any `json:"warnings"`
			} `json:"published"`
			Draft json.RawMessage `json:"draft"`
		} `json:"last_check"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &pub)
	if pub.LastCheck == nil || string(pub.LastCheck.Draft) != "null" {
		t.Fatalf("the draft's part after a publication: %s", rec.Body)
	}
	lc := pub.LastCheck.Published
	if pub.PublishedVersion == nil || lc == nil || lc.Version == nil || *lc.Version != 1 || lc.DraftHash != "" || lc.CheckedAt == "" || lc.Checked != 1 ||
		len(lc.Tables) != 1 || lc.Tables[0]["table"] != "customer" || len(lc.Warnings) != 1 || lc.Warnings[0]["code"] != "key_repeats" {
		t.Fatalf("the publication: %s", rec.Body)
	}
	if got := w.audited("semantic_model.publish"); len(got) != 1 || got[0]["detail"].(map[string]any)["key_warnings"] != float64(1) {
		t.Errorf("the audit: %v", got)
	}
	// every answer of that version carries the warning, after the engine's own
	rec, ans := w.ask(w.viewer, m.ID, map[string]any{"measures": []string{"Ricavi"}})
	if rec.Code != http.StatusOK || len(ans.Warnings) != 2 || ans.Warnings[0]["code"] != "no_rows_visible" || ans.Warnings[1]["code"] != "key_repeats" {
		t.Fatalf("the warnings: %s", rec.Body)
	}
	// a draft that is not what was checked does not carry what was found for the version
	cur := w.read(w.call(w.editor, http.MethodGet, w.path(m.ID, ""), nil).Body)
	rec = w.call(w.editor, http.MethodPatch, w.path(m.ID, ""), map[string]any{"base_hash": cur.DraftHash,
		"model": w.model(map[string]any{"mode": "live", "hierarchies": []any{}})})
	w.status(rec.Body, http.StatusOK, rec.Code)
	if _, ans := w.ask(w.editor, m.ID, map[string]any{"measures": []string{"Ricavi"}, "version": "draft"}); len(ans.Warnings) != 1 {
		t.Errorf("a draft with the warnings of a version: %+v", ans.Warnings)
	}

	// the engine not answering: a model that was not verified is not published
	cur = w.read(w.call(w.editor, http.MethodGet, w.path(m.ID, ""), nil).Body)
	w.eng.srv.Close()
	rec = w.call(w.editor, http.MethodPost, w.path(m.ID, "/publish"), nil)
	w.status(rec.Body, http.StatusServiceUnavailable, rec.Code)
	if !strings.Contains(rec.Body.String(), "was not published") {
		t.Errorf("the 503 says: %s", rec.Body)
	}
	if n := w.count(`SELECT published_version FROM semantic_models WHERE id = $1`, m.ID); n != 1 {
		t.Errorf("published_version: %d", n)
	}
	if n := w.count(`SELECT count(*) FROM semantic_model_versions WHERE model_id = $1`, m.ID); n != 1 {
		t.Errorf("%d versions after a publication with no engine", n)
	}
	if got := w.read(w.call(w.editor, http.MethodGet, w.path(m.ID, ""), nil).Body); got.State != "modified" || got.DraftHash != cur.DraftHash {
		t.Errorf("the model: %+v", got)
	}
}

func TestACheckAnswersTheProblemsAndKeepsTheKeysOfWhatItLookedAt(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.create(w.editor, w.folder, "Sales", w.model(nil))
	repeats := func(a semanticAsked) (int, string) {
		if a.Path == "/semantic/check" && a.Body["keys"] != true {
			return 200, `{"problems": [], "keys": null, "warnings": []}`
		}
		if a.Path == "/semantic/check" {
			return 200, `{"problems": [], "keys": [{"table": "customer", "on": [["customer_id", "id"]], "repeated_keys": 1, "max_repeat": 2, "rows": 2},
				{"table": "region", "on": [["a", "b"]], "repeated_keys": 0, "max_repeat": 0, "rows": 0}],
				"warnings": [{"code": "key_repeats", "table": "customer", "message": "m"}]}`
		}
		return 404, `{}`
	}
	w.eng.on(repeats)
	type checked struct {
		Problems  []map[string]any `json:"problems"`
		Keys      []map[string]any `json:"keys"`
		Warnings  []map[string]any `json:"warnings"`
		LastCheck map[string]any   `json:"last_check"`
		Detail    string           `json:"detail"`
	}
	check := func(u *auth.User, body map[string]any) (*httptest.ResponseRecorder, checked) {
		rec := w.call(u, http.MethodPost, w.path(m.ID, "/check"), body)
		var c checked
		_ = json.Unmarshal(rec.Body.Bytes(), &c)
		return rec, c
	}

	// EDIT: a reader is refused, a stranger sees nothing
	if rec, _ := check(w.viewer, map[string]any{}); rec.Code != http.StatusForbidden {
		t.Fatalf("a reader: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := check(w.stranger, map[string]any{}); rec.Code != http.StatusNotFound {
		t.Fatalf("a stranger: %d %s", rec.Code, rec.Body)
	}
	// without keys nothing is kept
	rec, c := check(w.editor, map[string]any{})
	if rec.Code != http.StatusOK || c.LastCheck != nil || c.Keys != nil || len(c.Problems) != 0 {
		t.Fatalf("a check: %d %s", rec.Code, rec.Body)
	}
	if got := w.eng.last(t, "/semantic/check").Body; got["keys"] != false {
		t.Errorf("keys asked: %v", got["keys"])
	}
	if det := w.read(w.call(w.editor, http.MethodGet, w.path(m.ID, ""), nil).Body); det.ID == 0 {
		t.Fatal("no detail")
	}
	var raw struct {
		LastCheck json.RawMessage `json:"last_check"`
	}
	rec = w.call(w.editor, http.MethodGet, w.path(m.ID, ""), nil)
	_ = json.Unmarshal(rec.Body.Bytes(), &raw)
	if string(raw.LastCheck) != "null" {
		t.Errorf("last_check after a check without keys: %s", raw.LastCheck)
	}
	// with keys, on the draft: kept as the draft's (its hash), only the dimensions that repeat
	rec, c = check(w.editor, map[string]any{"version": "draft", "keys": true})
	draftPart, _ := c.LastCheck["draft"].(map[string]any)
	if rec.Code != http.StatusOK || draftPart == nil || draftPart["version"] != nil || draftPart["draft_hash"] == "" || len(c.Keys) != 2 || len(c.Warnings) != 1 ||
		c.LastCheck["published"] != nil {
		t.Fatalf("a check of the draft with keys: %d %s", rec.Code, rec.Body)
	}
	if tabs := draftPart["tables"].([]any); len(tabs) != 1 || tabs[0].(map[string]any)["table"] != "customer" || draftPart["checked"] != float64(2) {
		t.Errorf("last_check: %v", c.LastCheck)
	}
	rec = w.call(w.editor, http.MethodGet, w.path(m.ID, ""), nil)
	var det struct {
		LastCheck map[string]any `json:"last_check"`
		DraftHash string         `json:"draft_hash"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &det)
	if dp, _ := det.LastCheck["draft"].(map[string]any); dp == nil || dp["draft_hash"] == "" || dp["checked_at"] == "" {
		t.Errorf("the detail's last_check: %s", rec.Body)
	}
	// the draft's check is the draft's: asked of it, the answer carries it; the published one has none yet
	w.eng.on(nil)
	if _, a := w.ask(w.editor, m.ID, map[string]any{"version": "draft"}); len(a.Warnings) != 1 || a.Warnings[0]["code"] != "key_repeats" {
		t.Errorf("a draft question after its check: %+v", a.Warnings)
	}
	w.eng.on(repeats)
	// a version: asked by its number, kept as that version's
	w.publish(w.editor, m.ID)
	rec, c = check(w.editor, map[string]any{"version": 1, "keys": true})
	pp, _ := c.LastCheck["published"].(map[string]any)
	if rec.Code != http.StatusOK || pp == nil || pp["version"] != float64(1) || pp["draft_hash"] != nil || c.LastCheck["draft"] == nil {
		t.Fatalf("a check of version 1: %d %s", rec.Code, rec.Body)
	}
	// a version that is not there, a version that is neither
	if rec, _ := check(w.editor, map[string]any{"version": 9}); rec.Code != http.StatusNotFound {
		t.Errorf("a version that is not there: %d %s", rec.Code, rec.Body)
	}
	for _, v := range []any{"published", 0, -1, 1.5, true} {
		if rec, _ := check(w.editor, map[string]any{"version": v}); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("version %v: %d %s", v, rec.Code, rec.Body)
		}
	}

	// problems come back as they are (a 200: a check is for finding them), and nothing is kept
	w.eng.on(func(a semanticAsked) (int, string) {
		return 200, `{"problems": [{"path": "measures[0].expression", "item": "The measure «Ricavi»", "message": "bad", "pos": 1, "length": 2}], "keys": null, "warnings": []}`
	})
	before := w.call(w.editor, http.MethodGet, w.path(m.ID, ""), nil).Body.String()
	rec, c = check(w.editor, map[string]any{"keys": true})
	if rec.Code != http.StatusOK || len(c.Problems) != 1 || c.Problems[0]["pos"] != float64(1) || c.LastCheck != nil {
		t.Fatalf("a check with a problem: %d %s", rec.Code, rec.Body)
	}
	if after := w.call(w.editor, http.MethodGet, w.path(m.ID, ""), nil).Body.String(); after != before {
		t.Errorf("a check with problems changed the model:\n%s\n%s", before, after)
	}

	// the shape and the datasources are told without the engine
	calls := len(w.eng.calls("/semantic/check"))
	empty := w.create(w.editor, w.folder, "Empty", nil)
	rec = w.call(w.editor, http.MethodPost, w.path(empty.ID, "/check"), map[string]any{"keys": true})
	_ = json.Unmarshal(rec.Body.Bytes(), &c)
	if rec.Code != http.StatusOK || len(c.Problems) == 0 || len(w.eng.calls("/semantic/check")) != calls {
		t.Errorf("an empty model: %d %s", rec.Code, rec.Body)
	}
	// a datasource the editor cannot read is the problem of the element that names it, as a save says
	secret := w.folderOf("Secret")
	hidden, _ := w.ds("hidden", secret)
	_, err := w.db.Exec(w.ctx, `UPDATE semantic_models SET draft = replace(draft, $2, $3) WHERE id = $1`, m.ID,
		fmt.Sprintf(`"datasource_id":%d`, w.facts), fmt.Sprintf(`"datasource_id":%d`, hidden))
	if err != nil {
		t.Fatal(err)
	}
	rec = w.call(w.editor, http.MethodPost, w.path(m.ID, "/check"), map[string]any{})
	_ = json.Unmarshal(rec.Body.Bytes(), &c)
	if rec.Code != http.StatusOK || len(c.Problems) < 1 || c.Problems[0]["path"] != "facts.datasource_id" || strings.Contains(rec.Body.String(), "hidden") ||
		len(w.eng.calls("/semantic/check")) != calls {
		t.Errorf("an unreadable datasource: %d %s", rec.Code, rec.Body)
	}
	// the engine's failures are told as a question's
	good := w.create(w.editor, w.folder, "Good", w.model(nil))
	w.eng.on(func(a semanticAsked) (int, string) { return 500, `{"detail": "boom"}` })
	rec = w.call(w.editor, http.MethodPost, w.path(good.ID, "/check"), nil)
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "The engine failed: boom") {
		t.Errorf("the engine failing: %d %s", rec.Code, rec.Body)
	}
	w.eng.srv.Close()
	rec = w.call(w.editor, http.MethodPost, w.path(good.ID, "/check"), nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("the engine down: %d %s", rec.Code, rec.Body)
	}
}

func TestAMaterializedModelIsNotAskedOverItsTableUntilARunRecordsTheVersionItWrote(t *testing.T) {
	w := newSemanticWorld(t)
	flat := w.mk("datasources", row{"name": "wide", "project_id": w.folder, "bucket": "data-prep", "key": "datasets/wide.parquet",
		"columns": `[{"name": "Cliente", "dtype": "Utf8"}, {"name": "sales.amount", "dtype": "Float64"}]`})
	m := w.create(w.editor, w.folder, "Wide", w.model(map[string]any{"mode": "materialized",
		"materialized": map[string]any{"name": "wide", "project_id": w.folder}}))
	w.publish(w.editor, m.ID)
	if _, err := w.db.Exec(w.ctx, `UPDATE semantic_models SET materialized_datasource_id = $2 WHERE id = $1`, m.ID, flat); err != nil {
		t.Fatal(err)
	}
	// the table exists, with data and columns, but no run of this model wrote it from this version (the datasource
	// names no run): the model is asked over its own tables (spec «Materializing (piece 6)»)
	for _, body := range []map[string]any{{"measures": []string{"Ricavi"}}, {"measures": []string{"Ricavi"}, "version": "draft"}} {
		rec, a := w.ask(w.editor, m.ID, body)
		if rec.Code != http.StatusOK {
			t.Fatalf("ask: %d %s", rec.Code, rec.Body)
		}
		got := w.eng.last(t, "/semantic/query").Body
		if got["flat"] != nil || len(got["tables"].(map[string]any)) != 2 {
			t.Errorf("the table of a run was used: %v", got)
		}
		for _, d := range a.Datasources {
			if d.ID == flat {
				t.Errorf("the wide table is named as read: %+v", a.Datasources)
			}
		}
	}
}

// hiddenModel is a model published by the editor over a table in a folder only the editor reads: a reader of the
// model reads none of its tables.
func (w *semanticWorld) hiddenModel() (m semanticAnswer, hiddenID int64, secret int64) {
	secret = w.folderOf("Secret", w.editor)
	hiddenID, _ = w.ds("payroll_secret", secret)
	m = w.create(w.editor, w.folder, "Pay", w.model(map[string]any{"facts": map[string]any{"alias": "sales", "datasource_id": hiddenID}}))
	w.publish(w.editor, m.ID)
	return m, hiddenID, secret
}

func TestTheChainOfAPublishedModelIsForWhoReadsEveryTableItReads(t *testing.T) {
	w := newSemanticWorld(t)
	m, _, _ := w.hiddenModel()
	// may edit the model, reads none of its tables
	editor2 := w.user("editor2", false)
	w.mk("permissions", row{"project_id": w.folder, "user_id": editor2.ID, "capability": "edit"})
	before := len(w.eng.calls("/semantic/query"))
	rec, a := w.ask(editor2, m.ID, map[string]any{"measures": []string{"Ricavi"}, "explain": true})
	if rec.Code != http.StatusForbidden || a.Detail != smExplainReads || strings.Contains(rec.Body.String(), "payroll_secret") {
		t.Fatalf("the chain asked by an editor who reads no table: %d %s", rec.Body.Len(), rec.Body)
	}
	if len(w.eng.calls("/semantic/query")) != before {
		t.Errorf("the engine was asked for a chain that was refused")
	}
	// the answer without the chain is theirs, and so is the chain for whoever reads the tables
	if rec, _ := w.ask(editor2, m.ID, map[string]any{"measures": []string{"Ricavi"}}); rec.Code != http.StatusOK {
		t.Fatalf("the answer without the chain: %d %s", rec.Code, rec.Body)
	}
	if rec, a := w.ask(w.editor, m.ID, map[string]any{"measures": []string{"Ricavi"}, "explain": true}); rec.Code != http.StatusOK || len(a.Chain) == 0 {
		t.Fatalf("the chain for the editor who reads them: %d %s", rec.Code, rec.Body)
	}
	if rec, a := w.ask(w.admin, m.ID, map[string]any{"measures": []string{"Ricavi"}, "explain": true}); rec.Code != http.StatusOK || len(a.Chain) == 0 {
		t.Fatalf("the chain for an administrator: %d %s", rec.Code, rec.Body)
	}
}

func TestTheEnginesOwnWordsAreNotToldToWhoDoesNotReadTheTables(t *testing.T) {
	w := newSemanticWorld(t)
	m, _, _ := w.hiddenModel()
	question := map[string]any{"measures": []string{"Ricavi"}}
	for _, c := range []struct {
		name   string
		status int
		body   string
		want   int
		says   string
	}{
		{"the model's own words pass", 422, `{"detail": "There is no measure «Nope» in the model"}`, 422, "There is no measure «Nope»"},
		{"the engine's error does not", 400, `{"detail": "file datasets/payroll_secret.parquet is not readable"}`, 422, smEngineGeneric},
		{"nor a failure", 500, `{"detail": "boom in datasets/payroll_secret.parquet"}`, 502, smEngineGeneric},
		{"nor a refusal that is not the asker's", 403, `{"detail": "forbidden for payroll_secret"}`, 502, smEngineRefused},
	} {
		c := c
		w.eng.on(func(a semanticAsked) (int, string) { return c.status, c.body })
		rec, a := w.ask(w.viewer, m.ID, question)
		if rec.Code != c.want || a.Detail != c.says && !strings.Contains(a.Detail, c.says) || (c.status != 422 && strings.Contains(rec.Body.String(), "payroll_secret")) {
			t.Errorf("%s: %d %s", c.name, rec.Code, rec.Body)
		}
	}
	// the same 400 is told in full to someone who reads every table (the draft's, or a model over their own)
	w.eng.on(nil)
	own := w.create(w.editor, w.folder, "Own", w.model(nil))
	w.publish(w.editor, own.ID)
	w.eng.on(func(a semanticAsked) (int, string) { return 400, `{"detail": "Polars needs another engine"}` })
	if rec, a := w.ask(w.viewer, own.ID, question); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(a.Detail, "Polars needs another engine") {
		t.Errorf("a reader of every table: %d %s", rec.Code, rec.Body)
	}
}

func TestTheColumnsOfAQuestionReachTheEngineAndAreAudited(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.create(w.editor, w.folder, "Sales", w.model(nil))
	w.publish(w.editor, m.ID)
	if rec, _ := w.ask(w.viewer, m.ID, map[string]any{"measures": []string{"Ricavi"}, "attributes": []string{"Cliente"}, "columns": []string{"Regione"}}); rec.Code != http.StatusOK {
		t.Fatalf("ask: %d %s", rec.Code, rec.Body)
	}
	q := w.eng.last(t, "/semantic/query").Body["question"].(map[string]any)
	if fmt.Sprint(q["columns"]) != "[Regione]" || fmt.Sprint(q["attributes"]) != "[Cliente]" {
		t.Errorf("the question the engine got: %v", q)
	}
	// a question without columns says so: an empty list, as the other parts
	if rec, _ := w.ask(w.viewer, m.ID, map[string]any{"measures": []string{"Ricavi"}}); rec.Code != http.StatusOK {
		t.Fatalf("ask: %d %s", rec.Code, rec.Body)
	}
	if q := w.eng.last(t, "/semantic/query").Body["question"].(map[string]any); fmt.Sprint(q["columns"]) != "[]" {
		t.Errorf("no columns: %v", q["columns"])
	}
	det := w.audited("semantic_model.query")[0]["detail"].(map[string]any)
	if fmt.Sprint(det["columns"]) != "[Regione]" {
		t.Errorf("the audit: %v", det)
	}
}

func TestAQuestionsNamesAreBoundedAndTheAuditIsShort(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.create(w.editor, w.folder, "Sales", w.model(nil))
	w.publish(w.editor, m.ID)
	many := func(n int, size int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = fmt.Sprintf("%0*d", size, i)
		}
		return out
	}
	for _, bad := range []map[string]any{{"measures": many(201, 5)}, {"attributes": many(201, 5)}, {"measures": many(1, 301)}, {"attributes": []string{strings.Repeat("è", 301)}}, {"columns": many(201, 5)}, {"columns": many(1, 301)}} {
		if rec, _ := w.ask(w.viewer, m.ID, bad); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%d names: %d %s", len(bad), rec.Code, rec.Body)
		}
	}
	if n := len(w.audited("semantic_model.query")); n != 0 {
		t.Errorf("%d questions audited that were refused at the door", n)
	}
	// the most it takes is asked, and the audit keeps it short
	if rec, _ := w.ask(w.viewer, m.ID, map[string]any{"measures": many(200, 300), "attributes": many(200, 100)}); rec.Code != http.StatusOK {
		t.Fatalf("200 names: %d %s", rec.Code, rec.Body)
	}
	det := w.audited("semantic_model.query")[0]["detail"].(map[string]any)
	for _, k := range []string{"measures", "attributes"} {
		list := det[k].([]any)
		if len(list) != 1 || len(list[0].(string)) > smAuditText {
			t.Errorf("the audit of %s: %d entries", k, len(list))
		}
	}
}

func TestWhatStopsAQuestionOnceItIsAllowedIsAudited(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.create(w.editor, w.folder, "Sales", w.model(nil))
	w.publish(w.editor, m.ID)
	// the draft reads a datasource that is gone: a 422 with its problems
	if _, err := w.db.Exec(w.ctx, `UPDATE semantic_models SET draft = replace(draft, $2, '"datasource_id":999999') WHERE id = $1`, m.ID,
		fmt.Sprintf(`"datasource_id":%d`, w.facts)); err != nil {
		t.Fatal(err)
	}
	if rec, _ := w.ask(w.editor, m.ID, map[string]any{"version": "draft"}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("the draft: %d %s", rec.Code, rec.Body)
	}
	// an answer the gateway cannot read is an internal failure
	w.eng.on(func(a semanticAsked) (int, string) {
		if a.Path != "/semantic/query" {
			return w.eng.defaults(a)
		}
		return 200, `not json`
	})
	if rec, _ := w.ask(w.viewer, m.ID, map[string]any{"measures": []string{"Ricavi"}}); rec.Code != http.StatusInternalServerError {
		t.Fatalf("an unreadable answer: %d %s", rec.Code, rec.Body)
	}
	events := w.audited("semantic_model.query")
	if len(events) != 2 || events[0]["outcome"] != "failure" || events[1]["outcome"] != "failure" {
		t.Fatalf("the audit: %v", events)
	}
}

func TestTheEnginesTimeAndSizeAreBounded(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.create(w.editor, w.folder, "Sales", w.model(nil))
	w.publish(w.editor, m.ID)
	question := map[string]any{"measures": []string{"Ricavi"}}

	// too slow is a 504, not an engine that is down
	was := smEngineWait
	smEngineWait = 100 * time.Millisecond
	w.eng.on(func(a semanticAsked) (int, string) {
		if a.Path != "/semantic/query" {
			return w.eng.defaults(a)
		}
		time.Sleep(600 * time.Millisecond)
		return 200, `{}`
	})
	rec, a := w.ask(w.viewer, m.ID, question)
	smEngineWait = was
	if rec.Code != http.StatusGatewayTimeout || a.Detail != smTooLong {
		t.Errorf("a slow engine: %d %s", rec.Code, rec.Body)
	}
	// a person who leaves is not an engine that is down
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := w.d.semanticEngineCall(ctx, "/semantic/query", map[string]any{}, false); !errors.Is(err, context.Canceled) {
		t.Errorf("a request cancelled: %v", err)
	}
	// an answer larger than what is read is a 502
	w.eng.on(nil)
	big := smAnswerMax
	smAnswerMax = 40
	rec, a = w.ask(w.viewer, m.ID, question)
	smAnswerMax = big
	if rec.Code != http.StatusBadGateway || a.Detail != smTooBig {
		t.Errorf("an answer too large: %d %s", rec.Code, rec.Body)
	}
	if rec, a := w.ask(w.viewer, m.ID, question); rec.Code != http.StatusOK || len(a.Rows) != 1 {
		t.Errorf("the answer within the bound: %d %s", rec.Code, rec.Body)
	}
}

func TestTheRowsOfAnAnswerAreCountedInOnePass(t *testing.T) {
	for in, want := range map[string]int{`[]`: 0, ` [ ] `: 0, `[{"a":1}]`: 1, `[{"a":[1,2,3],"b":"x,y]"},{"a":"\\\",\""}]`: 2, `[1,2,3]`: 3,
		`[[1,2],[3]]`: 2, `[ "a,b" , null ]`: 2} {
		if got := countElements([]byte(in)); got != want {
			t.Errorf("%s: %d, want %d", in, got, want)
		}
	}
}

func TestTheSlotsOfAQuestionAPublicationAndACheckAreTheirOwn(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.create(w.editor, w.folder, "Sales", w.model(nil))
	w.publish(w.editor, m.ID)
	slotOf := func(path string) string { return fmt.Sprint(w.eng.last(t, path).Body["slot"]) }
	if got := slotOf("/semantic/check"); got != fmt.Sprintf("u%d:semp:%d", w.editor.ID, m.ID) {
		t.Errorf("the publication's slot: %s", got)
	}
	w.call(w.editor, http.MethodPost, w.path(m.ID, "/check"), map[string]any{})
	if got := slotOf("/semantic/check"); got != fmt.Sprintf("u%d:semc:%d", w.editor.ID, m.ID) {
		t.Errorf("the check's slot: %s", got)
	}
	w.ask(w.editor, m.ID, map[string]any{"measures": []string{"Ricavi"}})
	w.ask(w.editor, m.ID, map[string]any{"measures": []string{"Ricavi"}, "version": "draft"})
	qs := w.eng.calls("/semantic/query")
	if a, b := fmt.Sprint(qs[0].Body["slot"]), fmt.Sprint(qs[1].Body["slot"]); a == b || !strings.HasPrefix(b, a) {
		t.Errorf("the slots of a question and of the draft's: %s %s", a, b)
	}
}

func TestTheColumnsOfTheCatalogGoToTheEngineWhenTheyReadAsTheEnginesDo(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.create(w.editor, w.folder, "Sales", w.model(nil))
	w.publish(w.editor, m.ID)
	tablesOf := func() map[string]any {
		w.ask(w.viewer, m.ID, map[string]any{"measures": []string{"Ricavi"}})
		return w.eng.last(t, "/semantic/query").Body["tables"].(map[string]any)
	}
	// the catalog's text of the test world is not columns: none is sent, and the engine reads the table
	if _, has := tablesOf()["sales"].(map[string]any)["columns"]; has {
		t.Errorf("columns sent that do not read")
	}
	if _, err := w.db.Exec(w.ctx, `UPDATE datasources SET columns = $2 WHERE id = $1`, w.facts,
		`[{"name": "id", "dtype": "Int64"}, {"name": "amount", "dtype": "Float64"}]`); err != nil {
		t.Fatal(err)
	}
	cols, _ := tablesOf()["sales"].(map[string]any)["columns"].([]any)
	if len(cols) != 2 || cols[1].(map[string]any)["dtype"] != "Float64" {
		t.Errorf("the columns sent: %v", cols)
	}
}

func TestAReadOnlyTokenMayAskAModelButNotCheckIt(t *testing.T) {
	if !auth.ReadingPost("/semantic-models/{model_id}/query") || auth.ReadingPost("/semantic-models/{model_id}/check") ||
		auth.ReadingPost("/semantic-models/{model_id}/publish") {
		t.Errorf("the reading POSTs")
	}
}

func TestACheckOfTheDraftOrOfAnOldVersionNeverWipesOutWhatIsKnownOfThePublishedOne(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.create(w.editor, w.folder, "Sales", w.model(nil))
	warning := `{"code": "key_repeats", "table": "customer", "message": "key repeats"}`
	repeating := true
	w.eng.on(func(a semanticAsked) (int, string) {
		if a.Path != "/semantic/check" {
			return w.eng.defaults(a)
		}
		if a.Body["keys"] != true {
			return 200, `{"problems": [], "keys": null, "warnings": []}`
		}
		if repeating {
			return 200, `{"problems": [], "keys": [{"table": "customer", "on": [["customer_id", "id"]], "repeated_keys": 1, "max_repeat": 2, "rows": 2}], "warnings": [` + warning + `]}`
		}
		return 200, `{"problems": [], "keys": [{"table": "customer", "on": [["customer_id", "id"]], "repeated_keys": 0, "max_repeat": 0, "rows": 0}], "warnings": []}`
	})
	w.publish(w.editor, m.ID)
	published := func() []map[string]any {
		_, a := w.ask(w.viewer, m.ID, map[string]any{"measures": []string{"Ricavi"}})
		return a.Warnings
	}
	if got := published(); len(got) != 1 {
		t.Fatalf("the published version's warnings: %v", got)
	}
	// the draft is checked, and the keys no longer repeat there: the published version's warnings stay
	repeating = false
	rec := w.call(w.editor, http.MethodPost, w.path(m.ID, "/check"), map[string]any{"keys": true})
	w.status(rec.Body, http.StatusOK, rec.Code)
	if got := published(); len(got) != 1 {
		t.Fatalf("after a check of the draft: %v", got)
	}
	if _, a := w.ask(w.editor, m.ID, map[string]any{"version": "draft"}); len(a.Warnings) != 0 {
		t.Errorf("the draft's own warnings: %v", a.Warnings)
	}
	var det struct {
		LastCheck struct {
			Published map[string]any `json:"published"`
			Draft     map[string]any `json:"draft"`
		} `json:"last_check"`
	}
	_ = json.Unmarshal(w.call(w.editor, http.MethodGet, w.path(m.ID, ""), nil).Body.Bytes(), &det)
	if det.LastCheck.Published["version"] != float64(1) || det.LastCheck.Draft["draft_hash"] == nil || len(det.LastCheck.Published["warnings"].([]any)) != 1 {
		t.Fatalf("last_check: %+v", det.LastCheck)
	}
	// the draft is saved: what was found of the other draft does not apply to it
	cur := w.read(w.call(w.editor, http.MethodGet, w.path(m.ID, ""), nil).Body)
	rec = w.call(w.editor, http.MethodPatch, w.path(m.ID, ""), map[string]any{"base_hash": cur.DraftHash,
		"model": w.model(map[string]any{"hierarchies": []any{}})})
	w.status(rec.Body, http.StatusOK, rec.Code)
	// a second version is published (the keys repeat again), and a check of version 1 writes nothing
	repeating = true
	w.publish(w.editor, m.ID)
	w.publish(w.admin, m.ID)
	repeating = false
	before := w.call(w.editor, http.MethodGet, w.path(m.ID, ""), nil).Body.String()
	rec = w.call(w.editor, http.MethodPost, w.path(m.ID, "/check"), map[string]any{"version": 1, "keys": true})
	if !strings.Contains(rec.Body.String(), `"last_check":null`) || rec.Code != http.StatusOK {
		t.Fatalf("a check of an old version: %d %s", rec.Code, rec.Body)
	}
	if after := w.call(w.editor, http.MethodGet, w.path(m.ID, ""), nil).Body.String(); after != before {
		t.Errorf("a check of an old version changed the model:\n%s\n%s", before, after)
	}
	if got := published(); len(got) != 1 {
		t.Errorf("the published version's warnings after a check of version 1: %v", got)
	}
	// a check of the published version with keys is its own
	rec = w.call(w.editor, http.MethodPost, w.path(m.ID, "/check"), map[string]any{"version": 3, "keys": true})
	w.status(rec.Body, http.StatusOK, rec.Code)
	if got := published(); len(got) != 0 {
		t.Errorf("the published version's warnings after its own check: %v", got)
	}
}

func TestPublicationsAtOnceLeaveTheWarningsOfTheVersionThatWon(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.create(w.editor, w.folder, "Sales", w.model(nil))
	// each answer of the check says who asked (the slot's user), so that what is kept can be matched with who published
	w.eng.on(func(a semanticAsked) (int, string) {
		if a.Path != "/semantic/check" {
			return w.eng.defaults(a)
		}
		time.Sleep(time.Duration(len(fmt.Sprint(a.Body["slot"]))%3) * 5 * time.Millisecond)
		user := strings.Split(fmt.Sprint(a.Body["slot"]), ":")[0]
		return 200, `{"problems": [], "keys": [{"table": "customer", "on": [["customer_id", "id"]], "repeated_keys": 1, "max_repeat": 2, "rows": 2}],
			"warnings": [{"code": "key_repeats", "table": "customer", "message": "by ` + user + `"}]}`
	})
	for round := 0; round < 6; round++ {
		var wg sync.WaitGroup
		for _, u := range []*auth.User{w.editor, w.admin} {
			wg.Add(1)
			go func(u *auth.User) {
				defer wg.Done()
				if rec := w.call(u, http.MethodPost, w.path(m.ID, "/publish"), nil); rec.Code != http.StatusOK {
					t.Errorf("publish: %d %s", rec.Code, rec.Body)
				}
			}(u)
		}
		wg.Wait()
		var version, by int64
		var last string
		if err := w.db.QueryRow(w.ctx, `SELECT published_version, published_by, last_check FROM semantic_models WHERE id = $1`, m.ID).Scan(&version, &by, &last); err != nil {
			t.Fatal(err)
		}
		var lc semanticLastCheckJSON
		if err := json.Unmarshal([]byte(last), &lc); err != nil || lc.Published == nil || lc.Published.Version != version ||
			len(lc.Published.Warnings) != 1 || lc.Published.Warnings[0].Message != fmt.Sprintf("by u%d", by) {
			t.Fatalf("round %d: version %d by %d, last_check %s (%v)", round, version, by, last, err)
		}
	}
}

type semanticLastCheckJSON struct {
	Published *struct {
		Version  int64 `json:"version"`
		Warnings []struct {
			Message string `json:"message"`
		} `json:"warnings"`
	} `json:"published"`
}

func TestAPublicationIsRecordedWhateverFailsAfterIt(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.create(w.editor, w.folder, "Sales", w.model(nil))
	w.eng.on(func(a semanticAsked) (int, string) {
		if a.Path == "/semantic/check" {
			return 200, `{"problems": [], "keys": [{"table": "customer", "on": [["customer_id", "id"]], "repeated_keys": 1, "max_repeat": 2, "rows": 2}],
				"warnings": [{"code": "key_repeats", "table": "customer", "message": "m"}]}`
		}
		return 404, `{}`
	})
	semanticAfterPublish = func() error { return errors.New("a step after the commit fails") }
	defer func() { semanticAfterPublish = nil }()
	rec := w.call(w.editor, http.MethodPost, w.path(m.ID, "/publish"), nil)
	semanticAfterPublish = nil
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("the publication with a later failure: %d %s", rec.Code, rec.Body)
	}
	// the version is there, with what was found of its keys, and the audit says so
	if n := w.count(`SELECT count(*) FROM semantic_model_versions WHERE model_id = $1`, m.ID); n != 1 {
		t.Fatalf("%d versions", n)
	}
	if n := w.count(`SELECT count(*) FROM semantic_models WHERE id = $1 AND published_version = 1 AND last_check LIKE '%key_repeats%'`, m.ID); n != 1 {
		t.Errorf("the model after the commit")
	}
	if got := w.audited("semantic_model.publish"); len(got) != 1 {
		t.Errorf("the audit of the publication: %v", got)
	}
}

func TestAskingAsSomeoneChangesOnlyTheIdentityOfTheRowRules(t *testing.T) {
	w := newSemanticWorld(t)
	hr := w.folderOf("HR", w.editor)
	permsID, _ := w.ds("who_sees_what", hr)
	g := w.mk("groups", row{"name": "analisti"})
	w.mk("user_groups", row{"user_id": w.viewer.ID, "group_id": g})
	ceo := w.mk("groups", row{"name": "ceo@azienda.it"})
	gone := w.user("gone", false)
	if _, err := w.db.Exec(w.ctx, `UPDATE users SET is_active = false WHERE id = $1`, gone.ID); err != nil {
		t.Fatal(err)
	}
	ruled := w.create(w.editor, w.folder, "Ruled", w.model(map[string]any{"row_rules": []any{map[string]any{
		"attribute": "Cliente", "permissions": map[string]any{"datasource_id": permsID, "who": "utente", "value": "cliente"}}}}))
	w.publish(w.editor, ruled.ID)
	plain := w.create(w.editor, w.folder, "Plain", w.model(nil))
	w.publish(w.editor, plain.ID)
	q := func(as any) map[string]any {
		return map[string]any{"measures": []string{"Ricavi"}, "as": as}
	}

	// as a person: their login, e-mail and groups reach the engine; the tables are the same as ever
	before := len(w.eng.calls("/semantic/query"))
	rec, a := w.ask(w.editor, ruled.ID, q(map[string]any{"user_id": w.viewer.ID}))
	if rec.Code != http.StatusOK {
		t.Fatalf("as a person: %d %s", rec.Code, rec.Body)
	}
	got := w.eng.last(t, "/semantic/query").Body
	asker := got["asker"].(map[string]any)
	if asker["email"] != w.viewer.Email || asker["login"] != w.viewer.Email || fmt.Sprint(asker["groups"]) != "[analisti]" {
		t.Errorf("the asker as a person: %v", asker)
	}
	if len(w.eng.calls("/semantic/query")) != before+1 {
		t.Errorf("one question reached the engine")
	}
	var raw map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &raw)
	if as, _ := raw["as"].(map[string]any); as == nil || as["kind"] != "user" || as["label"] != w.viewer.Email {
		t.Errorf("the answer says who it was as: %v", raw["as"])
	}
	_ = a
	// as a group: that group alone, no login, no e-mail
	if rec, _ = w.ask(w.editor, ruled.ID, q(map[string]any{"group_id": g})); rec.Code != http.StatusOK {
		t.Fatalf("as a group: %d %s", rec.Code, rec.Body)
	}
	asker = w.eng.last(t, "/semantic/query").Body["asker"].(map[string]any)
	if asker["login"] != "" || asker["email"] != "" || fmt.Sprint(asker["groups"]) != "[analisti]" {
		t.Errorf("the asker as a group: %v", asker)
	}
	// the audit says who was impersonated
	var audited bool
	for _, e := range w.audited("semantic_model.query") {
		if as, ok := e["detail"].(map[string]any)["as"].(map[string]any); ok && as["kind"] == "group" && as["label"] == "analisti" {
			audited = true
		}
	}
	if !audited {
		t.Errorf("the audit does not say who the question was asked as: %v", w.audited("semantic_model.query"))
	}
	// it needs EDIT, even on the published version
	if rec, _ = w.ask(w.viewer, ruled.ID, q(map[string]any{"user_id": w.editor.ID})); rec.Code != http.StatusForbidden {
		t.Errorf("a viewer asking as: %d %s", rec.Code, rec.Body)
	}
	// a person who is gone, one who does not exist, a group that does not, one named like an e-mail, both, neither: 422
	for what, as := range map[string]any{
		"deactivated": map[string]any{"user_id": gone.ID}, "missing person": map[string]any{"user_id": 999999},
		"missing group": map[string]any{"group_id": 999999}, "e-mail group": map[string]any{"group_id": ceo},
		"both": map[string]any{"user_id": w.viewer.ID, "group_id": g}, "neither": map[string]any{},
	} {
		if rec, _ = w.ask(w.editor, ruled.ID, q(as)); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s", what, rec.Code, rec.Body)
		}
	}
	// a model with no row rules ignores it, with no error and no mention
	if rec, _ = w.ask(w.editor, plain.ID, q(map[string]any{"user_id": w.viewer.ID})); rec.Code != http.StatusOK {
		t.Fatalf("no row rules: %d %s", rec.Code, rec.Body)
	}
	if asker = w.eng.last(t, "/semantic/query").Body["asker"].(map[string]any); asker["email"] != w.editor.Email {
		t.Errorf("a model with no rules is asked as the asker: %v", asker)
	}
	if strings.Contains(rec.Body.String(), `"as"`) {
		t.Errorf("the answer mentions an ignored as: %s", rec.Body)
	}
}

type semanticWritersAnswer struct {
	Listed bool `json:"listed"`
	Folder *struct {
		Name string `json:"name"`
	} `json:"folder"`
	People []struct {
		Email string `json:"email"`
	} `json:"people"`
	Groups []struct {
		Name string `json:"name"`
	} `json:"groups"`
	More         int  `json:"more"`
	OpenWider    bool `json:"open_wider"`
	WithoutCount int  `json:"without_edit_count"`
	WithoutEdit  []struct {
		Email string `json:"email"`
	} `json:"without_edit"`
}

func TestWhoWritesAPermissionsDatasourceIsToldToWhoManagesItsFolderAndTheWarningToWhoEditsTheModel(t *testing.T) {
	w := newSemanticWorld(t)
	hr := w.folderOf("HR", w.editor)
	permsID, _ := w.ds("who_sees_what", hr)
	m := w.create(w.editor, w.folder, "Ruled", w.model(nil))
	get := func(u *auth.User, ds any) (*httptest.ResponseRecorder, semanticWritersAnswer) {
		rec := w.call(u, http.MethodGet, w.path(m.ID, fmt.Sprintf("/rule-writers?datasource_id=%v", ds)), nil)
		var a semanticWritersAnswer
		_ = json.Unmarshal(rec.Body.Bytes(), &a)
		return rec, a
	}
	// nobody writes it but the administrators: nothing to warn of
	if rec, a := get(w.editor, permsID); rec.Code != http.StatusOK || a.OpenWider || a.Listed {
		t.Fatalf("an editor who only views the folder: %d %s", rec.Code, rec.Body)
	}
	// someone writes the permissions and does not edit the model: the warning, with no name for who only views the folder
	hrWriter := w.user("hrwriter", false)
	w.mk("permissions", row{"project_id": hr, "user_id": hrWriter.ID, "capability": "edit"})
	rec, a := get(w.editor, permsID)
	if rec.Code != http.StatusOK || !a.OpenWider || a.Listed || a.Folder != nil || len(a.People) != 0 || len(a.WithoutEdit) != 0 {
		t.Fatalf("who only views the folder is told the warning and no name: %s", rec.Body)
	}
	if strings.Contains(rec.Body.String(), "hrwriter") {
		t.Errorf("a name leaks: %s", rec.Body)
	}
	// whoever manages the folder is told who: a person, a group (and the people in it count too)
	w.mk("permissions", row{"project_id": hr, "user_id": w.editor.ID, "capability": "manage"})
	g := w.mk("groups", row{"name": "payroll"})
	member := w.user("member", false)
	w.mk("user_groups", row{"user_id": member.ID, "group_id": g})
	w.mk("permissions", row{"project_id": hr, "group_id": g, "capability": "edit"})
	_, a = get(w.editor, permsID)
	if !a.Listed || a.Folder == nil || a.Folder.Name != "HR" || !a.OpenWider {
		t.Fatalf("who manages the folder: %+v", a)
	}
	people := []string{}
	for _, p := range a.People {
		people = append(people, p.Email)
	}
	if fmt.Sprint(people) != "[editor@x.test hrwriter@x.test]" || len(a.Groups) != 1 || a.Groups[0].Name != "payroll" {
		t.Errorf("who can write: %v %+v", people, a.Groups)
	}
	// the people without EDIT on the model: the one and the member of the group (the editor has it)
	if a.WithoutCount != 2 || len(a.WithoutEdit) != 2 {
		t.Errorf("who lacks EDIT on the model: %+v", a)
	}
	// give them EDIT on the model's folder: no warning
	w.mk("permissions", row{"project_id": w.folder, "user_id": hrWriter.ID, "capability": "edit"})
	w.mk("permissions", row{"project_id": w.folder, "group_id": g, "capability": "edit"})
	if _, a = get(w.editor, permsID); a.OpenWider || a.WithoutCount != 0 {
		t.Errorf("everybody who writes edits the model: %+v", a)
	}
	// more than a handful: the rest are counted
	for i := 0; i < 10; i++ {
		u := w.user(fmt.Sprintf("extra%02d", i), false)
		w.mk("permissions", row{"project_id": hr, "user_id": u.ID, "capability": "edit"})
	}
	if _, a = get(w.editor, permsID); len(a.People)+len(a.Groups) != smWritersShown || a.More != 5 {
		t.Errorf("a handful and the rest: %d people, %d groups, %d more", len(a.People), len(a.Groups), a.More)
	}
	// who may not edit the model is refused; a datasource the caller cannot read is a 404, as one that is not there; no id is a 422
	if rec, _ := get(w.viewer, permsID); rec.Code != http.StatusForbidden {
		t.Errorf("a viewer: %d", rec.Code)
	}
	secret := w.folderOf("Secret")
	secretID, _ := w.ds("secret_perms", secret)
	for what, ds := range map[string]any{"unreadable": secretID, "missing": 999999} {
		if rec, _ := get(w.editor, ds); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d %s", what, rec.Code, rec.Body)
		}
	}
	if rec, _ := get(w.editor, "x"); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("no id: %d", rec.Code)
	}
}

func TestTheCandidatesToAskAsAreFoundByNameForWhoEditsTheModel(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.create(w.editor, w.folder, "Ruled", w.model(nil))
	w.user("maria", false)
	gone := w.user("marco", false)
	if _, err := w.db.Exec(w.ctx, `UPDATE users SET is_active = false WHERE id = $1`, gone.ID); err != nil {
		t.Fatal(err)
	}
	w.mk("groups", row{"name": "marketing"})
	w.mk("groups", row{"name": "mar@x.it"})
	w.mk("groups", row{"name": "sales"})
	find := func(u *auth.User, q string) (int, semanticAskAsOut) {
		rec := w.call(u, http.MethodGet, w.path(m.ID, "/ask-as?q="+q), nil)
		var out semanticAskAsOut
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	code, out := find(w.editor, "mar")
	if code != http.StatusOK || len(out.People) != 1 || out.People[0].Email != "maria@x.test" || len(out.Groups) != 1 || out.Groups[0].Name != "marketing" {
		t.Errorf("a search: %d %+v", code, out)
	}
	// one character lists no people, and a group named like an e-mail is never offered
	if _, out = find(w.editor, "m"); len(out.People) != 0 || len(out.Groups) != 1 {
		t.Errorf("a short search: %+v", out)
	}
	if code, _ = find(w.viewer, "mar"); code != http.StatusForbidden {
		t.Errorf("a viewer: %d", code)
	}
	if code, _ = find(w.editor, strings.Repeat("x", 101)); code != http.StatusUnprocessableEntity {
		t.Errorf("a long search: %d", code)
	}
}

// Asking as someone else on the published version is for whoever reads every table it reads: the
// publisher's authority reads them, and the rules of someone who sees more would hand an editor who
// cannot read the facts the rows the rules keep from them.
func TestAskingAsSomeoneOnThePublishedVersionIsForWhoReadsEveryTableItReads(t *testing.T) {
	w := newSemanticWorld(t)
	secret := w.folderOf("Secret", w.editor)
	hiddenID, _ := w.ds("payroll_secret", secret)
	permsID, _ := w.ds("who_sees_what", secret)
	m := w.create(w.editor, w.folder, "Pay", w.model(map[string]any{
		"facts": map[string]any{"alias": "sales", "datasource_id": hiddenID},
		"row_rules": []any{map[string]any{"attribute": "Cliente",
			"permissions": map[string]any{"datasource_id": permsID, "who": "utente", "value": "cliente"}}}}))
	w.publish(w.editor, m.ID)
	// may edit the model, reads none of its tables
	editor2 := w.user("editor2", false)
	w.mk("permissions", row{"project_id": w.folder, "user_id": editor2.ID, "capability": "edit"})
	q := func(as any) map[string]any {
		return map[string]any{"measures": []string{"Ricavi"}, "version": "published", "as": as}
	}
	before := len(w.eng.calls("/semantic/query"))
	rec, a := w.ask(editor2, m.ID, q(map[string]any{"user_id": w.editor.ID}))
	if rec.Code != http.StatusForbidden || a.Detail != smAsReads {
		t.Fatalf("an editor who reads no table asking as someone: %d %s", rec.Code, rec.Body)
	}
	if len(w.eng.calls("/semantic/query")) != before {
		t.Errorf("the engine was asked a question that was refused")
	}
	// their own question is still answered, with their own rules
	if rec, _ := w.ask(editor2, m.ID, q(nil)); rec.Code != http.StatusOK {
		t.Fatalf("their own question: %d %s", rec.Code, rec.Body)
	}
	if asker := w.eng.last(t, "/semantic/query").Body["asker"].(map[string]any); asker["email"] != editor2.Email {
		t.Errorf("their own question is asked as them: %v", asker)
	}
	// whoever reads every table may
	if rec, _ := w.ask(w.editor, m.ID, q(map[string]any{"user_id": editor2.ID})); rec.Code != http.StatusOK {
		t.Fatalf("an editor who reads the tables asking as someone: %d %s", rec.Code, rec.Body)
	}
}

// The person asked as is a person: a service account is refused as one that does not exist, and an
// observer reads the e-mail of who it was masked, as the search shows it.
func TestAskingAsAServiceAccountIsRefusedAndAnObserverReadsTheEmailMasked(t *testing.T) {
	w := newSemanticWorld(t)
	hr := w.folderOf("HR", w.editor)
	permsID, _ := w.ds("who_sees_what", hr)
	m := w.create(w.editor, w.folder, "Ruled", w.model(map[string]any{"row_rules": []any{map[string]any{
		"attribute": "Cliente", "permissions": map[string]any{"datasource_id": permsID, "who": "utente", "value": "cliente"}}}}))
	w.publish(w.editor, m.ID)
	bot := w.user("bot", false)
	if _, err := w.db.Exec(w.ctx, `UPDATE users SET is_service = true WHERE id = $1`, bot.ID); err != nil {
		t.Fatal(err)
	}
	rec, a := w.ask(w.editor, m.ID, map[string]any{"measures": []string{"Ricavi"}, "as": map[string]any{"user_id": bot.ID}})
	if rec.Code != http.StatusUnprocessableEntity || a.Detail != "There is no active person to ask as" {
		t.Errorf("a service account: %d %s", rec.Code, rec.Body)
	}
	watcher := w.user("watcher", false)
	if _, err := w.db.Exec(w.ctx, `UPDATE users SET is_observer = true WHERE id = $1`, watcher.ID); err != nil {
		t.Fatal(err)
	}
	w.mk("permissions", row{"project_id": w.folder, "user_id": watcher.ID, "capability": "edit"})
	w.mk("permissions", row{"project_id": hr, "user_id": watcher.ID, "capability": "view"})
	rec, _ = w.ask(watcher, m.ID, map[string]any{"measures": []string{"Ricavi"}, "as": map[string]any{"user_id": w.viewer.ID}})
	if rec.Code != http.StatusOK {
		t.Fatalf("an observer who edits the model: %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), w.viewer.Email) {
		t.Errorf("an observer reads the e-mail in clear: %s", rec.Body)
	}
}

func TestStopReachesTheEngineOnTheSlotOfTheCallersOwnQuestion(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.create(w.editor, w.folder, "Sales", w.model(nil))
	w.publish(w.editor, m.ID)
	cancel := func(u *auth.User, body map[string]any) *httptest.ResponseRecorder {
		return w.call(u, http.MethodPost, w.path(m.ID, "/query/cancel"), body)
	}
	// the place stopped is the very one the question took: the draft's, and the published version's
	for _, c := range []struct {
		body  map[string]any
		draft bool
	}{{map[string]any{"version": "draft"}, true}, {nil, false}, {map[string]any{"version": "published"}, false}} {
		ask := map[string]any{"measures": []string{"Ricavi"}}
		if c.draft {
			ask["version"] = "draft"
		}
		w.ask(w.editor, m.ID, ask)
		slot := fmt.Sprint(w.eng.last(t, "/semantic/query").Body["slot"])
		rec := cancel(w.editor, c.body)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"cancelled"`) {
			t.Fatalf("stop %v: %d %s", c.body, rec.Code, rec.Body)
		}
		if got := fmt.Sprint(w.eng.last(t, "/tasks/preview/cancel").Body["slot"]); got != slot {
			t.Fatalf("stop %v reached the slot %q, the question was on %q", c.body, got, slot)
		}
	}
	// a person stops only their own question: the viewer's place is not the editor's
	cancel(w.viewer, nil)
	if got := fmt.Sprint(w.eng.last(t, "/tasks/preview/cancel").Body["slot"]); !strings.HasPrefix(got, fmt.Sprintf("u%d:", w.viewer.ID)) {
		t.Fatalf("the viewer's stop reached %q", got)
	}
	// a version that is not one, and a model that is not seen, are refused before the engine
	before := len(w.eng.calls("/tasks/preview/cancel"))
	if rec := cancel(w.editor, map[string]any{"version": "3"}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("a wrong version: %d %s", rec.Code, rec.Body)
	}
	if rec := cancel(w.stranger, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("a stranger: %d %s", rec.Code, rec.Body)
	}
	if n := len(w.eng.calls("/tasks/preview/cancel")); n != before {
		t.Fatalf("the engine was asked to stop %d times more", n-before)
	}
}
