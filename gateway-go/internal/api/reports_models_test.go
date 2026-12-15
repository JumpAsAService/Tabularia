package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/apidocs"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/dashboards"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/reports"
)

// A dataset of a report or a dashboard that reads a semantic model (docs/specs/semantic-model-consumers.md, piece 3): the
// save-time checks one by one, the fields the engine's describe writes, what reads a model and the 409 that names it, and
// the reference. Nothing here reads a row: that is the next piece.

// object makes an empty report or dashboard and says its id, its content and its version.
func (w *semanticWorld) object(u *auth.User, kind string, folder int64, name string) (int64, map[string]any, int64) {
	w.t.Helper()
	rec := w.call(u, http.MethodPost, fmt.Sprintf("/projects/%d/%s", folder, kind), map[string]any{"name": name})
	if rec.Code != http.StatusCreated {
		w.t.Fatalf("making %s %q: %d %s", kind, name, rec.Code, rec.Body)
	}
	var raw map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		w.t.Fatal(err)
	}
	return int64(raw["id"].(float64)), raw["content"].(map[string]any), int64(raw["current_version"].(float64))
}

// current is an object as it is kept now: its content and its version.
func (w *semanticWorld) current(u *auth.User, kind string, id int64) (map[string]any, int64) {
	w.t.Helper()
	rec := w.call(u, http.MethodGet, fmt.Sprintf("/%s/%d", kind, id), nil)
	var raw map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); rec.Code != http.StatusOK || err != nil {
		w.t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	return raw["content"].(map[string]any), int64(raw["current_version"].(float64))
}

// save is the editor's PATCH of the object with `datasets` in its content.
func (w *semanticWorld) save(u *auth.User, kind string, id int64, content map[string]any, version int64, datasets []any) *httptest.ResponseRecorder {
	w.t.Helper()
	content["datasets"] = datasets
	return w.call(u, http.MethodPatch, fmt.Sprintf("/%s/%d", kind, id), map[string]any{"content": content, "base_version": version})
}

// modelDataset is a dataset that asks the model; `source` adds to or replaces the keys of its source.
func modelDataset(name string, modelID int64, source map[string]any) map[string]any {
	src := map[string]any{"kind": "semantic_model", "model_id": modelID, "attributes": []any{"Cliente"}, "measures": []any{"Ricavi"}}
	for k, v := range source {
		if v == nil {
			delete(src, k)
		} else {
			src[k] = v
		}
	}
	return map[string]any{"name": name, "source": src}
}

// datasetsOf is the datasets a saved answer holds.
func datasetsOf(t *testing.T, rec *httptest.ResponseRecorder) []map[string]any {
	t.Helper()
	var out struct {
		Content struct {
			Datasets []map[string]any `json:"datasets"`
		} `json:"content"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%v: %s", err, rec.Body)
	}
	return out.Content.Datasets
}

// published is a model of the world's shape, with a date attribute and a second measure, published by the editor.
func (w *semanticWorld) published(name string) semanticAnswer {
	w.t.Helper()
	m := w.create(w.editor, w.folder, name, w.model(map[string]any{
		"attributes": []any{map[string]any{"name": "Cliente", "table": "customer", "column": "name"},
			map[string]any{"name": "Data ordine", "table": "sales", "column": "ordered", "dates": true}},
		"measures": []any{map[string]any{"name": "Ricavi", "expression": "SUM([sales.amount])"},
			map[string]any{"name": "Margine %", "expression": "100 * SUM([sales.margin]) / SUM([sales.amount])"}}}))
	w.publish(w.editor, m.ID)
	return m
}

func TestAModelDatasetIsSavedWithTheFieldsTheEngineDescribes(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.published("Sales")
	for _, kind := range []string{"reports", "dashboards"} {
		t.Run(kind, func(t *testing.T) {
			id, content, version := w.object(w.editor, kind, w.folder, "Revenue "+kind)
			ds := modelDataset("revenue", m.ID, map[string]any{
				"attributes": []any{"Cliente", "Data ordine.year"}, "measures": []any{"Ricavi", "Margine %"},
				"filters": []any{
					map[string]any{"attribute": "Cliente", "op": "in", "value": []any{}},  // blank: dropped
					map[string]any{"attribute": "Cliente", "op": "!=", "value": "Alice"}}, // kept
				"sort": []any{map[string]any{"by": "Ricavi", "direction": "desc"}}})
			// what the client says of the fields is never trusted
			ds["fields"] = []any{map[string]any{"name": "Ricavi", "type": "string", "model": map[string]any{"role": "measure", "reagg": "min"}}}
			rec := w.save(w.editor, kind, id, content, version, []any{ds})
			if rec.Code != http.StatusOK {
				t.Fatalf("%d %s", rec.Code, rec.Body)
			}
			got, _ := json.Marshal(datasetsOf(t, rec)[0])
			want := `{"fields":[` +
				`{"model":{"role":"attribute"},"name":"Cliente","type":"string"},` +
				`{"model":{"role":"attribute"},"name":"Data ordine.year","type":"string"},` +
				`{"model":{"reagg":"sum","role":"measure"},"name":"Ricavi","type":"float"},` +
				`{"model":{"reagg":"sum","role":"measure"},"name":"Margine %","type":"float"}],` +
				`"name":"revenue","source":{"attributes":["Cliente","Data ordine.year"],"filters":[{"attribute":"Cliente","op":"!=","value":"Alice"}],` +
				fmt.Sprintf(`"kind":"semantic_model","measures":["Ricavi","Margine %%"],"model_id":%d,"sort":[{"by":"Ricavi","direction":"desc"}]}}`, m.ID)
			if string(got) != want {
				t.Fatalf("the dataset saved\n%s\nwant\n%s", got, want)
			}
			// and it is what a read of the object gives back
			read := w.call(w.editor, http.MethodGet, fmt.Sprintf("/%s/%d", kind, id), nil)
			if back, _ := json.Marshal(datasetsOf(t, read)[0]); string(back) != want {
				t.Fatalf("what is kept\n%s", back)
			}
			// the engine was asked for the columns of the question, with the model's tables, and no data: no filters, no
			// identity, no wide table
			asked := w.eng.last(t, "/semantic/describe").Body
			q := asked["question"].(map[string]any)
			if fmt.Sprint(q["attributes"]) != "[Cliente Data ordine.year]" || fmt.Sprint(q["measures"]) != "[Ricavi Margine %]" || len(q["filters"].([]any)) != 0 {
				t.Errorf("the question described: %v", q)
			}
			if tables, _ := asked["tables"].(map[string]any); len(tables) == 0 || asked["flat"] != nil {
				t.Errorf("the tables: %v, flat %v", asked["tables"], asked["flat"])
			}
			if a, _ := asked["asker"].(map[string]any); a["email"] != "" || a["login"] != "" {
				t.Errorf("the describe carries an identity: %v", a)
			}
		})
	}
}

func TestTheFieldsOfAMaterializedModelAreDescribedOverItsTablesNotItsWideTable(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.create(w.editor, w.folder, "Wide", w.materialized(w.folder, nil))
	w.publish(w.editor, m.ID)
	run, code, body := w.run(w.editor, m.ID)
	if code != http.StatusAccepted {
		t.Fatalf("%d %s", code, body)
	}
	w.finish(w.editor, run.RunID)
	id, content, version := w.object(w.editor, "reports", w.folder, "On the wide table")
	if rec := w.save(w.editor, "reports", id, content, version, []any{modelDataset("d", m.ID, map[string]any{"attributes": nil})}); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if asked := w.eng.last(t, "/semantic/describe").Body; asked["flat"] != nil || len(asked["tables"].(map[string]any)) == 0 {
		t.Fatalf("the describe was sent the wide table: %v", asked)
	}
}

func TestTheSaveChecksOfAModelDatasetOneByOne(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.published("Sales")
	draft := w.create(w.editor, w.folder, "Draft only", w.model(nil))
	secret := w.folderOf("Secret")
	hidden := w.create(w.admin, secret, "Hidden model", w.model(nil))
	w.publish(w.admin, hidden.ID)
	id, content, version := w.object(w.editor, "reports", w.folder, "Checked")
	hasDescribes := func() int { return len(w.eng.calls("/semantic/describe")) }

	for _, c := range []struct {
		name   string
		source map[string]any
		model  int64
		want   string
		not    string
	}{
		{"no VIEW on the model's folder, and it names nothing of the model", nil, hidden.ID,
			"The dataset «d»: a semantic model (%d) that does not exist or that you cannot read", "Hidden"},
		{"a model that does not exist is said the same", nil, 999999, "that does not exist or that you cannot read", ""},
		{"a model that is not published", nil, draft.ID, "The dataset «d»: the model is not published yet", ""},
		{"an attribute that is gone, with the closest", map[string]any{"attributes": []any{"Clinte"}}, m.ID,
			"the model has no attribute «Clinte» (the closest is «Cliente»)", ""},
		{"a measure that is gone, with the closest", map[string]any{"measures": []any{"Ricavo"}}, m.ID,
			"the model has no measure «Ricavo» (the closest is «Ricavi»)", ""},
		{"a date level that is gone", map[string]any{"attributes": []any{"Data ordine.yeer"}}, m.ID,
			"«Data ordine.yeer» (the closest is «Data ordine.year»)", ""},
		{"a level of an attribute with no dates", map[string]any{"attributes": []any{"Cliente.year"}}, m.ID,
			"the attribute «Cliente» has no date levels", ""},
		{"a measure where an attribute goes", map[string]any{"attributes": []any{"Ricavi"}}, m.ID,
			"«Ricavi» is a measure of the model, not an attribute", ""},
		{"a name twice", map[string]any{"measures": []any{"Ricavi", "Ricavi"}}, m.ID, "it names «Ricavi» twice", ""},
		{"a filter on a measure", map[string]any{"filters": []any{map[string]any{"attribute": "Ricavi", "op": ">", "value": 1}}}, m.ID,
			"a filter: «Ricavi» is a measure of the model, not an attribute", ""},
		{"a filter on an attribute that is gone", map[string]any{"filters": []any{map[string]any{"attribute": "Cliete", "op": "=", "value": "a"}}}, m.ID,
			"a filter: the model has no attribute «Cliete» (the closest is «Cliente»)", ""},
		{"a sort by what it does not ask", map[string]any{"sort": []any{map[string]any{"by": "Margine %"}}}, m.ID,
			"it sorts by «Margine %», which it does not ask", ""},
		{"nothing asked", map[string]any{"attributes": nil, "measures": nil}, m.ID, "asks its model for nothing", ""},
		{"between of one value", map[string]any{"filters": []any{map[string]any{"attribute": "Cliente", "op": "between", "value": []any{"a"}}}}, m.ID,
			"between takes two values", ""},
		{"a parameter the definition has not", map[string]any{"filters": []any{map[string]any{"attribute": "Cliente", "op": "=", "value": "{nowhere}"}}}, m.ID,
			"the report has no parameter «nowhere»", ""},
		{"a limit of its own", map[string]any{"limit": 10}, m.ID, "unknown key «limit»", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			before := hasDescribes()
			rec := w.save(w.editor, "reports", id, content, version, []any{modelDataset("d", c.model, c.source)})
			want := c.want
			if strings.Contains(want, "%d") {
				want = fmt.Sprintf(want, c.model)
			}
			if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), want) {
				t.Fatalf("%d %s, want a 422 with %q", rec.Code, rec.Body, want)
			}
			if c.not != "" && strings.Contains(rec.Body.String(), c.not) {
				t.Errorf("the refusal names %q: %s", c.not, rec.Body)
			}
			if !strings.Contains(rec.Body.String(), "datasets[0].source") {
				t.Errorf("not said as a problem of the dataset's source: %s", rec.Body)
			}
			// every one of them is found by the gateway, before the engine is asked anything
			if hasDescribes() != before {
				t.Errorf("the engine was asked to describe a question the gateway had already refused")
			}
		})
	}
	// nothing was saved by any of them
	if n := w.count(`SELECT count(*) FROM report_versions WHERE report_id = $1`, id); n != 1 {
		t.Errorf("%d versions: a refused save kept one", n)
	}
}

func TestTheEnginesOwnRefusalOfAQuestionIsAProblemOfTheDataset(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.published("Sales")
	id, content, version := w.object(w.editor, "reports", w.folder, "Refused by the engine")
	w.eng.on(func(a semanticAsked) (int, string) {
		if a.Path == "/semantic/describe" {
			return 422, `{"detail": "the measure «Ricavi» reads a table that has no column «amount»"}`
		}
		return 200, `{"problems": [], "keys": null, "warnings": []}`
	})
	rec := w.save(w.editor, "reports", id, content, version, []any{modelDataset("d", m.ID, nil)})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "The dataset «d»: the measure «Ricavi» reads a table that has no column «amount»") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	// an engine that does not answer stops the save in words too, and is nobody's 500
	w.eng.on(func(a semanticAsked) (int, string) { return 503, `{"detail": "busy"}` })
	rec = w.save(w.editor, "reports", id, content, version, []any{modelDataset("d", m.ID, nil)})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "The dataset «d»: the engine failed") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

func TestADatasetWhoseSourceDidNotChangeIsNotJudgedAgainAtTheNextSave(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.published("Sales")
	id, content, version := w.object(w.editor, "reports", w.folder, "Old")
	rec := w.save(w.editor, "reports", id, content, version, []any{modelDataset("d", m.ID, nil)})
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	saved := datasetsOf(t, rec)
	// the model is changed under it: «Ricavi» is renamed and published again
	renamed := w.model(map[string]any{"measures": []any{map[string]any{"name": "Fatturato", "expression": "SUM([sales.amount])"}}})
	if rec := w.call(w.editor, http.MethodPatch, w.path(m.ID, ""), map[string]any{"model": renamed, "base_hash": m.DraftHash}); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	w.publish(w.editor, m.ID)
	again, at := w.current(w.editor, "reports", id)
	// saved again as it is (an element moved, say): it is not refused, and the fields it had are kept
	rec = w.save(w.editor, "reports", id, again, at, saved2any(saved))
	if rec.Code != http.StatusOK {
		t.Fatalf("an old dataset is judged again: %d %s", rec.Code, rec.Body)
	}
	if got, want := fmt.Sprint(datasetsOf(t, rec)[0]["fields"]), fmt.Sprint(saved[0]["fields"]); got != want {
		t.Errorf("fields %s, want the ones kept %s", got, want)
	}
	// but a source that is changed is: the author must say the new name
	again, at = w.current(w.editor, "reports", id)
	rec = w.save(w.editor, "reports", id, again, at, []any{modelDataset("d", m.ID, map[string]any{"measures": []any{"Ricavi", "Fatturato"}})})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "the model has no measure «Ricavi»") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

func saved2any(in []map[string]any) []any {
	out := make([]any, len(in))
	for i, d := range in {
		out[i] = d
	}
	return out
}

// ── what reads a model ────────────────────────────────────────────────────────

// modelContent is the content of a report or dashboard with a dataset that reads the model.
func modelContent(model int64) string {
	return fmt.Sprintf(`{"v": 1, "datasets": [{"name": "d", "source": {"kind": "semantic_model", "model_id": %d, "measures": ["Ricavi"]}}]}`, model)
}

func (w *semanticWorld) reads(table, versions, fk, name string, folder, model int64) int64 {
	id := w.mk(table, row{"name": name, "project_id": folder, "current_version": 1})
	w.mk(versions, row{fk: id, "version": 1, "content": modelContent(model)})
	return id
}

func TestAModelThatIsReadIsNotDeletedNorMovedAndTheRefusalNamesOnlyWhatIsVisible(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.published("Sales")
	secret := w.folderOf("Secret")
	// the reader of the model that the editor may see, and ones in a folder the editor does not
	w.reads("reports", "report_versions", "report_id", "Sales report", w.folder, m.ID)
	w.reads("reports", "report_versions", "report_id", "Board report", secret, m.ID)
	moveTo := w.folderOf("New home", w.editor)
	w.mk("permissions", row{"project_id": moveTo, "user_id": w.editor.ID, "capability": "edit"})

	rec, got := w.doing(w.editor, http.MethodDelete, w.path(m.ID, ""), nil)
	w.refused(rec, got, http.StatusConflict, "The semantic model is read by the reports «Sales report» and 1 you cannot see: change them first")
	if strings.Contains(rec.Body.String(), "Board") {
		t.Errorf("the refusal names what the person does not see: %s", rec.Body)
	}
	rec, got = w.doing(w.editor, http.MethodPatch, w.path(m.ID, ""), map[string]any{"project_id": moveTo})
	w.refused(rec, got, http.StatusConflict, "The semantic model is read by the reports «Sales report» and 1 you cannot see")

	// a rename moves nothing from under anyone: it is not refused
	if rec := w.call(w.editor, http.MethodPatch, w.path(m.ID, ""), map[string]any{"name": "Sales, renamed"}); rec.Code != http.StatusOK {
		t.Fatalf("a rename: %d %s", rec.Code, rec.Body)
	}

	// only ones the person does not see are counted
	w.exec(`DELETE FROM report_versions WHERE report_id IN (SELECT id FROM reports WHERE name = 'Sales report')`)
	w.exec(`DELETE FROM reports WHERE name = 'Sales report'`)
	rec, got = w.doing(w.editor, http.MethodDelete, w.path(m.ID, ""), nil)
	w.refused(rec, got, http.StatusConflict, "The semantic model is read by 1 report you cannot see: change them first")

	// the dashboards that read it are named the same way
	w.exec(`DELETE FROM report_versions`)
	w.exec(`DELETE FROM reports`)
	w.reads("dashboards", "dashboard_versions", "dashboard_id", "Wall", w.folder, m.ID)
	w.reads("dashboards", "dashboard_versions", "dashboard_id", "Hidden wall", secret, m.ID)
	rec, got = w.doing(w.editor, http.MethodDelete, w.path(m.ID, ""), nil)
	w.refused(rec, got, http.StatusConflict, "The semantic model is read by the dashboards «Wall» and 1 you cannot see")

	// nothing reads it any more: it goes, and comes back from the trash
	w.exec(`DELETE FROM dashboard_versions`)
	w.exec(`DELETE FROM dashboards`)
	if rec := w.call(w.editor, http.MethodDelete, w.path(m.ID, ""), nil); rec.Code != http.StatusNoContent {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

func TestAReportRestoredFromTheTrashNamesTheModelItReadsThatIsThere(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.published("Sales")
	report := w.reads("reports", "report_versions", "report_id", "Sales report", w.folder, m.ID)
	// the report goes first, then the model it read: nothing holds the model any more
	w.deleted(w.editor, fmt.Sprintf("/reports/%d", report))
	w.deleted(w.editor, w.path(m.ID, ""))
	if !w.on() {
		t.Skip("with the trash off nothing is restored")
	}
	status, body := w.restore(w.item("report", report), nil)
	want := fmt.Sprintf(`"missing":[{"kind":"semantic_model","object_id":%d,"name":"Sales"}]`, m.ID)
	if status != http.StatusOK || !strings.Contains(body, want) {
		t.Fatalf("the restore: %d %s, want %s", status, body, want)
	}
}

func TestTheGroupsThatSendWhatReadsAModelAreFound(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.published("Sales")
	other := w.published("Other")
	report := w.reads("reports", "report_versions", "report_id", "Sales report", w.folder, m.ID)
	board := w.reads("dashboards", "dashboard_versions", "dashboard_id", "Wall", w.folder, m.ID)
	w.reads("reports", "report_versions", "report_id", "Not this", w.folder, other.ID)
	cell := func(kind string, key string, id int64) string {
		return fmt.Sprintf(`{"kind": "pushmail", "id": 1, "pushmail": {"to": ["a@x.test"], "reports": [%s], "dashboards": [%s]}}`,
			map[bool]string{true: fmt.Sprintf(`{"reportId": %d}`, id), false: ""}[kind == "report"],
			map[bool]string{true: fmt.Sprintf(`{"dashboardId": %d}`, id), false: ""}[kind == "dashboard"])
	}
	w.mk("flow_groups", row{"name": "Monday", "project_id": w.folder, "definition": fmt.Sprintf(`{"steps": [[%s]]}`, cell("report", "reportId", report))})
	w.mk("flow_groups", row{"name": "Friday", "project_id": w.folder, "definition": fmt.Sprintf(`{"steps": [[%s]]}`, cell("dashboard", "dashboardId", board))})

	found, err := reports.ReportsReading(w.ctx, w.db, "semantic_model", m.ID)
	if err != nil || len(found) != 1 || found[0].Name != "Sales report" {
		t.Fatalf("the reports that read it: %+v %v", found, err)
	}
	byReports, err := reports.GroupsReading(w.ctx, w.db, "semantic_model", m.ID)
	if err != nil || len(byReports) != 1 || byReports[0].Group.Name != "Monday" || byReports[0].Report.Name != "Sales report" {
		t.Fatalf("the groups that send reports reading it: %+v %v", byReports, err)
	}
	byBoards, err := dashboards.GroupsReading(w.ctx, w.db, "semantic_model", m.ID)
	if err != nil || len(byBoards) != 1 || byBoards[0].Group.Name != "Friday" || byBoards[0].Dashboard.Name != "Wall" {
		t.Fatalf("the groups that send dashboards reading it: %+v %v", byBoards, err)
	}
	if none, err := reports.GroupsReading(w.ctx, w.db, "semantic_model", 999999); err != nil || len(none) != 0 {
		t.Errorf("%v %v", none, err)
	}
}

func TestWhoMayReadAModelDatasetIsWhoSeesTheModelsFolderAndThePublishedVersion(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.published("Sales")
	draft := w.create(w.editor, w.folder, "Draft", w.model(nil))
	def := func(id int64) pyjson.Object {
		v, err := pyjson.Loads(modelContent(id))
		if err != nil {
			t.Fatal(err)
		}
		return v.(pyjson.Object)
	}
	for _, c := range []struct {
		who   *auth.User
		model int64
		want  string
	}{
		{w.viewer, m.ID, ""},
		{w.stranger, m.ID, "The dataset «d»: a semantic model (%d) that does not exist or that you cannot read"},
		{w.viewer, draft.ID, "The dataset «d»: the model is not published yet"},
	} {
		got, err := reports.ReadingProblem(w.ctx, w.db, perm.For(w.db, c.who), nil, def(c.model))
		want := c.want
		if strings.Contains(want, "%d") {
			want = fmt.Sprintf(want, c.model)
		}
		if err != nil || got != want {
			t.Errorf("%s reading %d: %q %v, want %q", c.who.FullName, c.model, got, err, want)
		}
	}
}

func TestTheReferenceSaysWhatAModelDatasetIsAndWhatKeepsAModel(t *testing.T) {
	text, _, err := apidocs.BuildForTest(OpenAPIExtra())
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]struct {
			Description string `json:"description"`
			Responses   map[string]struct {
				Description string `json:"description"`
			} `json:"responses"`
		} `json:"paths"`
	}
	if err := json.Unmarshal([]byte(text), &doc); err != nil {
		t.Fatal(err)
	}
	for _, r := range [][2]string{{"patch", "/reports/{report_id}"}, {"patch", "/dashboards/{dashboard_id}"}, {"post", "/projects/{project_id}/dashboards"},
		{"post", "/reports/check"}, {"post", "/dashboards/check"}} {
		d := doc.Paths[r[1]][r[0]].Description
		for _, need := range []string{`"kind": "semantic_model"`, "model_id", "VIEW on the model's folder", "closest", "`reagg`", "`many`", "dropped"} {
			if !strings.Contains(d, need) {
				t.Errorf("%s %s does not say %q", r[0], r[1], need)
			}
		}
	}
	del := doc.Paths["/semantic-models/{model_id}"]["delete"]
	if !strings.Contains(del.Responses["409"].Description, "Reports or dashboards still read the model") || !strings.Contains(del.Description, "Refused (409)") {
		t.Errorf("the delete of a model: %+v", del)
	}
	upd := doc.Paths["/semantic-models/{model_id}"]["patch"]
	if !strings.Contains(upd.Description, "reports or dashboards read is not moved") {
		t.Errorf("the move of a model: %s", upd.Description)
	}
}
