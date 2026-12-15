package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Piece 11 of docs/specs/semantic-model-consumers.md, the gateway's part: the counts of the lists, «Used by», and what
// publishing the draft would change for the dashboards and reports that read the model.

type listedCounts struct {
	ID              int64  `json:"id"`
	Name            string `json:"name"`
	Measures        *int64 `json:"measures"`
	Attributes      *int64 `json:"attributes"`
	RowRules        *int64 `json:"row_rules"`
	RulesApplyToYou *bool  `json:"rules_apply_to_you"`
}

func TestTheListSaysHowManyMeasuresAndAttributesAPublishedModelOffersWithoutAskingTheEngine(t *testing.T) {
	w := newSemanticWorld(t)
	perms, _ := w.ds("permissions", w.folder)
	// the published content has a hidden measure and a hidden attribute (not counted) and one row rule
	m := w.create(w.editor, w.folder, "Sales", w.model(map[string]any{
		"attributes": []any{map[string]any{"name": "Cliente", "table": "customer", "column": "name"},
			map[string]any{"name": "Regione", "table": "customer", "column": "region"},
			map[string]any{"name": "Chiave", "table": "customer", "column": "id", "hidden": true}},
		"measures": []any{map[string]any{"name": "Ricavi", "expression": "SUM([sales.amount])"},
			map[string]any{"name": "Righe", "expression": "COUNT()"},
			map[string]any{"name": "Interna", "expression": "SUM([sales.margin])", "hidden": true}},
		"row_rules": []any{map[string]any{"attribute": "Cliente", "permissions": map[string]any{"datasource_id": perms, "who": "utente", "value": "cliente"}}}}))
	w.publish(w.editor, m.ID)
	plain := w.create(w.editor, w.folder, "Plain", w.model(nil))
	w.publish(w.editor, plain.ID)
	draft := w.create(w.editor, w.folder, "Never published", nil)

	before := len(w.eng.asked)
	for _, path := range []string{"/semantic-models", fmt.Sprintf("/projects/%d/semantic-models", w.folder)} {
		rec := w.call(w.viewer, http.MethodGet, path, nil)
		var got []listedCounts
		if err := json.Unmarshal(rec.Body.Bytes(), &got); rec.Code != http.StatusOK || err != nil {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
		by := map[string]listedCounts{}
		for _, l := range got {
			by[l.Name] = l
		}
		s := by["Sales"]
		if s.Measures == nil || *s.Measures != 2 || *s.Attributes != 2 || *s.RowRules != 1 || s.RulesApplyToYou == nil || !*s.RulesApplyToYou {
			t.Errorf("%s: Sales %+v", path, s)
		}
		p := by["Plain"]
		if p.Measures == nil || *p.Measures != 1 || *p.Attributes != 1 || *p.RowRules != 0 || *p.RulesApplyToYou {
			t.Errorf("%s: Plain %+v", path, p)
		}
		// a model never published offers nothing yet: null, not zero
		if n := by["Never published"]; n.ID != draft.ID || n.Measures != nil || n.Attributes != nil || n.RowRules != nil || n.RulesApplyToYou != nil {
			t.Errorf("%s: never published %+v", path, n)
		}
	}
	if len(w.eng.asked) != before {
		t.Errorf("the list called the engine: %v", w.eng.asked[before:])
	}
}

type usedByAnswer struct {
	Dashboards      []semanticConsumer `json:"dashboards"`
	Reports         []semanticConsumer `json:"reports"`
	Groups          []semanticConsumer `json:"groups"`
	OtherDashboards int                `json:"other_dashboards"`
	OtherReports    int                `json:"other_reports"`
	OtherGroups     int                `json:"other_groups"`
}

func consumerNames(l []semanticConsumer) string {
	out := make([]string, len(l))
	for i, c := range l {
		out[i] = c.Name
	}
	return strings.Join(out, ",")
}

func TestUsedByNamesOnlyWhatThePersonMaySeeAndCountsTheRest(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.published("Sales")
	other := w.published("Other")
	secret := w.folderOf("Secret") // nobody but the administrators
	report := w.reads("reports", "report_versions", "report_id", "Sales report", w.folder, m.ID)
	hiddenReport := w.reads("reports", "report_versions", "report_id", "Board report", secret, m.ID)
	board := w.reads("dashboards", "dashboard_versions", "dashboard_id", "Wall", w.folder, m.ID)
	w.reads("dashboards", "dashboard_versions", "dashboard_id", "Hidden wall", secret, m.ID)
	w.reads("dashboards", "dashboard_versions", "dashboard_id", "Not this", w.folder, other.ID)
	send := func(name string, folder int64, kind string, id int64) {
		w.mk("flow_groups", row{"name": name, "project_id": folder, "definition": fmt.Sprintf(
			`{"steps": [[{"kind": "pushmail", "id": 1, "pushmail": {"to": ["a@x.test"], "reports": [%s], "dashboards": [%s]}}]]}`,
			map[bool]string{true: fmt.Sprintf(`{"reportId": %d}`, id)}[kind == "report"],
			map[bool]string{true: fmt.Sprintf(`{"dashboardId": %d}`, id)}[kind == "dashboard"])})
	}
	send("Monday", w.folder, "report", report)
	send("Friday", w.folder, "dashboard", board)
	send("Secret send", secret, "report", hiddenReport)

	// the viewer sees the folder's objects by name and counts the others
	rec := w.call(w.viewer, http.MethodGet, w.path(m.ID, "/used-by"), nil)
	var a usedByAnswer
	if err := json.Unmarshal(rec.Body.Bytes(), &a); rec.Code != http.StatusOK || err != nil {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if consumerNames(a.Dashboards) != "Wall" || consumerNames(a.Reports) != "Sales report" || consumerNames(a.Groups) != "Friday,Monday" ||
		a.OtherDashboards != 1 || a.OtherReports != 1 || a.OtherGroups != 1 {
		t.Errorf("the viewer's answer: %s", rec.Body)
	}
	for _, hidden := range []string{"Hidden wall", "Board report", "Secret send"} {
		if strings.Contains(rec.Body.String(), hidden) {
			t.Errorf("the answer names %q, which the viewer does not see: %s", hidden, rec.Body)
		}
	}
	// an administrator sees everything by name
	rec = w.call(w.admin, http.MethodGet, w.path(m.ID, "/used-by"), nil)
	a = usedByAnswer{}
	if err := json.Unmarshal(rec.Body.Bytes(), &a); rec.Code != http.StatusOK || err != nil {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if consumerNames(a.Dashboards) != "Hidden wall,Wall" || consumerNames(a.Reports) != "Board report,Sales report" || consumerNames(a.Groups) != "Friday,Monday,Secret send" ||
		a.OtherDashboards+a.OtherReports+a.OtherGroups != 0 {
		t.Errorf("the administrator's answer: %s", rec.Body)
	}
	// a model nobody reads says so, with lists and not nulls; one the person does not see is a 404
	rec = w.call(w.viewer, http.MethodGet, w.path(other.ID, "/used-by"), nil)
	if !strings.Contains(rec.Body.String(), `"reports":[]`) || !strings.Contains(rec.Body.String(), `"Not this"`) {
		t.Errorf("the other model: %d %s", rec.Code, rec.Body)
	}
	if rec = w.call(w.stranger, http.MethodGet, w.path(m.ID, "/used-by"), nil); rec.Code != http.StatusNotFound {
		t.Errorf("a stranger: %d %s", rec.Code, rec.Body)
	}
}

// ── what publishing would change ──────────────────────────────────────────────

type impactAnswer struct {
	PublishedVersion  *int64 `json:"published_version"`
	AdditivityChecked bool   `json:"additivity_checked"`
	OtherDashboards   int    `json:"other_dashboards"`
	OtherReports      int    `json:"other_reports"`
	Consumers         []struct {
		Kind     string `json:"kind"`
		Name     string `json:"name"`
		Datasets []struct {
			Name    string                 `json:"name"`
			Changes []semanticImpactChange `json:"changes"`
		} `json:"datasets"`
	} `json:"consumers"`
}

// impactWorld is a published model, "Sales" (measures Ricavi, a sum; Margine %, a ratio; attribute Cliente, Regione and a
// date), and a report with a dataset on it that asks Cliente, Ricavi and Margine % and rolls Ricavi up.
func (w *semanticWorld) impactWorld(folder int64, name string, model int64) int64 {
	content := fmt.Sprintf(`{"v": 1, "elements": [{"type": "kpi", "value": "SUM([Ricavi])"}], "datasets": [{"name": "d",
		"source": {"kind": "semantic_model", "model_id": %d, "attributes": ["Cliente"], "measures": ["Ricavi", "Margine %%"],
		"filters": [{"attribute": "Regione", "op": "=", "value": "Nord"}]},
		"fields": [{"name": "Cliente", "type": "string", "model": {"role": "attribute"}},
			{"name": "Ricavi", "type": "float", "model": {"role": "measure", "reagg": "sum"}},
			{"name": "Margine %%", "type": "float", "model": {"role": "measure", "reagg": "sum"}}]}]}`, model)
	id := w.mk("reports", row{"name": name, "project_id": folder, "current_version": 1})
	w.mk("report_versions", row{"report_id": id, "version": 1, "content": content})
	return id
}

// impactModel is a published model with a region, a date, a sum and a ratio.
func (w *semanticWorld) impactModel(name string) semanticAnswer {
	w.t.Helper()
	m := w.create(w.editor, w.folder, name, w.model(map[string]any{
		"attributes": []any{map[string]any{"name": "Cliente", "table": "customer", "column": "name"},
			map[string]any{"name": "Regione", "table": "customer", "column": "region"},
			map[string]any{"name": "Data ordine", "table": "sales", "column": "ordered", "dates": true}},
		"measures": []any{map[string]any{"name": "Ricavi", "expression": "SUM([sales.amount])"},
			map[string]any{"name": "Margine %", "expression": "100 * SUM([sales.margin]) / SUM([sales.amount])"}}}))
	w.publish(w.editor, m.ID)
	return m
}

func (w *semanticWorld) impactOf(id int64, edit func(m map[string]any)) (impactAnswer, string) {
	w.t.Helper()
	got := w.call(w.editor, http.MethodGet, w.path(id, ""), nil)
	var cur struct {
		Model     map[string]any `json:"model"`
		DraftHash string         `json:"draft_hash"`
	}
	if err := json.Unmarshal(got.Body.Bytes(), &cur); err != nil {
		w.t.Fatal(err)
	}
	if edit != nil {
		edit(cur.Model)
		if rec := w.call(w.editor, http.MethodPatch, w.path(id, ""), map[string]any{"model": cur.Model, "base_hash": cur.DraftHash}); rec.Code != http.StatusOK {
			w.t.Fatalf("saving the draft: %d %s", rec.Code, rec.Body)
		}
	}
	rec := w.call(w.editor, http.MethodGet, w.path(id, "/publish-impact"), nil)
	var a impactAnswer
	if err := json.Unmarshal(rec.Body.Bytes(), &a); rec.Code != http.StatusOK || err != nil {
		w.t.Fatalf("the impact: %d %s", rec.Code, rec.Body)
	}
	return a, rec.Body.String()
}

// changesOf is "dataset: name role change[→renamed]" of every change of every consumer, sorted as the answer gives them.
func changesOf(a impactAnswer) string {
	var out []string
	for _, c := range a.Consumers {
		for _, d := range c.Datasets {
			for _, ch := range d.Changes {
				s := fmt.Sprintf("%s %s/%s: %s %s", c.Kind, c.Name, d.Name, ch.Name, ch.Change)
				if ch.RenamedTo != "" {
					s += " → " + ch.RenamedTo
				}
				out = append(out, s)
			}
		}
	}
	return strings.Join(out, " | ")
}

func TestPublishingAVersionThatChangesNothingTheConsumersUseHasNoImpact(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.impactModel("Sales")
	w.impactWorld(w.folder, "Sales report", m.ID)
	a, raw := w.impactOf(m.ID, nil)
	if len(a.Consumers) != 0 || a.OtherReports != 0 || !strings.Contains(raw, `"consumers":[]`) {
		t.Errorf("an unchanged draft: %s", raw)
	}
	// measures written as they were cannot add up differently: the engine is not asked
	if n := len(w.eng.calls("/semantic/describe")); n != 0 {
		t.Errorf("the engine described %d times for a draft with the measures it had", n)
	}
	// a change to a name nobody uses (a new measure, a removed attribute that no dataset asks) is no impact either
	a, raw = w.impactOf(m.ID, func(model map[string]any) {
		model["measures"] = append(model["measures"].([]any), map[string]any{"name": "Righe", "expression": "COUNT()"})
		model["attributes"] = model["attributes"].([]any)[:2] // "Data ordine" goes: no dataset asks it
	})
	if len(a.Consumers) != 0 {
		t.Errorf("a change nobody uses: %s", raw)
	}
	// a model never published has nobody to tell
	draft := w.create(w.editor, w.folder, "Draft", w.model(nil))
	if a, _ = w.impactOf(draft.ID, nil); a.PublishedVersion != nil || len(a.Consumers) != 0 {
		t.Errorf("never published: %+v", a)
	}
}

func TestPublishingAVersionThatRemovesOrRenamesWhatADatasetUsesListsTheConsumers(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.impactModel("Sales")
	w.impactWorld(w.folder, "Sales report", m.ID)
	secret := w.folderOf("Secret")
	w.impactWorld(secret, "Board report", m.ID)

	// a measure removed: Margine % is gone
	a, raw := w.impactOf(m.ID, func(model map[string]any) {
		model["measures"] = model["measures"].([]any)[:1]
	})
	if got, want := changesOf(a), "report Sales report/d: Margine % removed"; got != want {
		t.Errorf("a measure removed: %q, want %q (%s)", got, want, raw)
	}
	// the report in the folder the editor does not see is counted, not named
	if a.OtherReports != 1 || strings.Contains(raw, "Board report") {
		t.Errorf("the consumers the person does not see: %s", raw)
	}

	// a measure renamed: the same formula under another name is said to be the rename of it
	a, raw = w.impactOf(m.ID, func(model map[string]any) {
		model["measures"] = []any{map[string]any{"name": "Fatturato", "expression": "SUM([sales.amount])"},
			map[string]any{"name": "Margine %", "expression": "100 * SUM([sales.margin]) / SUM([sales.amount])"}}
	})
	if got, want := changesOf(a), "report Sales report/d: Ricavi removed → Fatturato"; got != want {
		t.Errorf("a measure renamed: %q, want %q (%s)", got, want, raw)
	}

	// an attribute renamed: a filter's attribute counts as used
	a, raw = w.impactOf(m.ID, func(model map[string]any) {
		model["measures"] = []any{map[string]any{"name": "Ricavi", "expression": "SUM([sales.amount])"},
			map[string]any{"name": "Margine %", "expression": "100 * SUM([sales.margin]) / SUM([sales.amount])"}}
		model["attributes"] = []any{map[string]any{"name": "Cliente", "table": "customer", "column": "name"},
			map[string]any{"name": "Data ordine", "table": "sales", "column": "ordered", "dates": true},
			map[string]any{"name": "Area", "table": "customer", "column": "region"}}
	})
	if got, want := changesOf(a), "report Sales report/d: Regione removed → Area"; got != want {
		t.Errorf("an attribute renamed: %q, want %q (%s)", got, want, raw)
	}
}

func TestPublishingAMeasureThatNoLongerAddsUpListsTheConsumersThatRollItUp(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.impactModel("Sales")
	w.impactWorld(w.folder, "Sales report", m.ID)
	secret := w.folderOf("Secret")
	w.impactWorld(secret, "Board report", m.ID)
	// the engine says, of the draft, that neither measure adds up now
	describes := 0
	w.eng.on(func(a semanticAsked) (int, string) {
		if a.Path != "/semantic/describe" {
			return w.eng.defaults(a)
		}
		describes++
		q, _ := a.Body["question"].(map[string]any)
		cols := []map[string]any{}
		for _, n := range q["measures"].([]any) {
			cols = append(cols, map[string]any{"name": n, "kind": "float", "format": "", "role": "measure", "reagg": nil, "many": false})
		}
		b, _ := json.Marshal(map[string]any{"columns": cols, "warnings": []any{}})
		return 200, string(b)
	})
	a, raw := w.impactOf(m.ID, func(model map[string]any) {
		model["measures"].([]any)[0].(map[string]any)["expression"] = "AVG([sales.amount])"
	})
	// Ricavi is rolled up by the report (SUM([Ricavi])); Margine % is asked but never rolled up, so it is not listed
	if got, want := changesOf(a), "report Sales report/d: Ricavi not_additive"; got != want {
		t.Errorf("not additive: %q, want %q (%s)", got, want, raw)
	}
	if !a.AdditivityChecked || a.OtherReports != 1 || strings.Contains(raw, "Board report") || describes != 1 {
		t.Errorf("%s (describes %d)", raw, describes)
	}
	// the question the engine was asked is the draft's, of the measure that is rolled up, with no data read
	asked := w.eng.last(t, "/semantic/describe").Body
	if q := asked["question"].(map[string]any); fmt.Sprint(q["measures"]) != "[Ricavi]" || !strings.Contains(fmt.Sprint(asked["model"]), "AVG") {
		t.Errorf("the describe asked: %v", asked)
	}
	// a measure that still adds up is no impact
	w.eng.on(nil)
	a, raw = w.impactOf(m.ID, func(model map[string]any) {
		model["measures"].([]any)[0].(map[string]any)["expression"] = "SUM([sales.amount]) / 100"
	})
	if len(a.Consumers) != 0 || !a.AdditivityChecked {
		t.Errorf("still additive: %s", raw)
	}
	// an engine that does not answer: what is gone is listed all the same, and the answer says additivity was not checked
	w.eng.on(func(a semanticAsked) (int, string) {
		if a.Path == "/semantic/describe" {
			return 503, `{"detail": "down"}`
		}
		return w.eng.defaults(a)
	})
	a, raw = w.impactOf(m.ID, func(model map[string]any) {
		model["measures"].([]any)[1].(map[string]any)["name"] = "Margine"
	})
	if got, want := changesOf(a), "report Sales report/d: Margine % removed → Margine"; got != want || a.AdditivityChecked {
		t.Errorf("the engine down: %q, want %q (%s)", got, want, raw)
	}
}

func TestThePublishImpactIsForWhoEditsTheModelAndPublishingIsNotStoppedByIt(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.impactModel("Sales")
	w.impactWorld(w.folder, "Sales report", m.ID)
	a, _ := w.impactOf(m.ID, func(model map[string]any) { model["measures"] = model["measures"].([]any)[:1] })
	if len(a.Consumers) != 1 {
		t.Fatalf("%+v", a)
	}
	// a reader of the folder cannot ask what a publication would do; a stranger sees no model at all
	if rec := w.call(w.viewer, http.MethodGet, w.path(m.ID, "/publish-impact"), nil); rec.Code != http.StatusForbidden {
		t.Errorf("a viewer: %d %s", rec.Code, rec.Body)
	}
	if rec := w.call(w.stranger, http.MethodGet, w.path(m.ID, "/publish-impact"), nil); rec.Code != http.StatusNotFound {
		t.Errorf("a stranger: %d %s", rec.Code, rec.Body)
	}
	// the publication goes ahead with the consumer in trouble; the preview then has nothing left to say (the name is gone
	// from the published version too: this publication changes nothing more for it)
	w.publish(w.editor, m.ID)
	rec := w.call(w.editor, http.MethodGet, w.path(m.ID, "/publish-impact"), nil)
	if !strings.Contains(rec.Body.String(), `"consumers":[]`) {
		t.Errorf("after publishing: %s", rec.Body)
	}
}

// ── the finer reading of «rolls up» ───────────────────────────────────────────

func TestARollUpIsReadAtEveryOccurrenceInEveryAggregateAndThroughCalculatedFields(t *testing.T) {
	use := semanticDatasetUse{calculated: map[string]string{"Ricavi2": "[Ricavi] * 2", "Ricavi3": "[Ricavi2] + 1", "Altro": "[Costi] * 2"}}
	cases := []struct {
		expr string
		want bool
	}{
		{"SUM([Ricavi])", true},
		{"ROUND([Ricavi] / SUM([Ricavi]) * 100, 1)", true}, // the first occurrence is outside, the second inside
		{"IF([Ricavi] > 0, SUM([Ricavi]), 0)", true},
		{"SUMIF([Ricavi], [Regione] = \"Nord\")", true},
		{"COUNTIF([Regione] = \"Nord\") + AVG([Ricavi])", true},
		{"PERCENT([Ricavi])", true},
		{"RUNNING([Ricavi])", true},
		{"[Ricavi] * 2", false},
		{"IF([Ricavi] > 0, [Ricavi], 0)", false},
		{"SUM([Costi]) + [Ricavi]", false},
		{"SUM([Ricavi2])", true},   // a calculated field made of it
		{"AVG([Ricavi3])", true},   // a calculated field made of one made of it, in turn
		{"SUM([Altro])", false},    // made of something else
		{"SUM([Ric]]avi])", false}, // a name with a ] is another name
	}
	for _, c := range cases {
		got := rollsUp(map[string]any{"elements": []any{map[string]any{"value": c.expr}}}, "d", use.reachers("Ricavi"))
		if got != c.want {
			t.Errorf("%s: %v, want %v", c.expr, got, c.want)
		}
	}
	// an element of another dataset is not read for this one
	def := map[string]any{"elements": []any{map[string]any{"dataset": "other", "value": "SUM([Ricavi])"},
		map[string]any{"dataset": "d", "value": "[Ricavi]"}}}
	if rollsUp(def, "d", []string{"Ricavi"}) || !rollsUp(def, "other", []string{"Ricavi"}) {
		t.Error("the elements of another dataset")
	}
}

// consumer makes a report or a dashboard whose current version is `content`.
func (w *semanticWorld) consumer(table, versions, fk, name string, folder int64, content string) int64 {
	id := w.mk(table, row{"name": name, "project_id": folder, "current_version": 1})
	w.mk(versions, row{fk: id, "version": 1, "content": content})
	return id
}

func modelDatasetJSON(name string, model int64, calculated string) string {
	return fmt.Sprintf(`{"name": %q, "source": {"kind": "semantic_model", "model_id": %d, "attributes": ["Cliente"], "measures": ["Ricavi"]},
		"fields": [{"name": "Ricavi", "type": "float", "model": {"role": "measure", "reagg": "sum"}}], "calculated": [%s]}`, name, model, calculated)
}

// notAdditive makes the engine say that no measure adds up now.
func (w *semanticWorld) notAdditive() {
	w.eng.on(func(a semanticAsked) (int, string) {
		if a.Path != "/semantic/describe" {
			return w.eng.defaults(a)
		}
		q, _ := a.Body["question"].(map[string]any)
		cols := []map[string]any{}
		for _, n := range q["measures"].([]any) {
			cols = append(cols, map[string]any{"name": n, "kind": "float", "format": "", "role": "measure", "reagg": nil, "many": false})
		}
		b, _ := json.Marshal(map[string]any{"columns": cols, "warnings": []any{}})
		return 200, string(b)
	})
}

func (w *semanticWorld) avgRicavi(model map[string]any) {
	model["measures"].([]any)[0].(map[string]any)["expression"] = "AVG([sales.amount])"
}

func TestOnlyTheConsumersThatRollTheMeasureUpAreToldItIsNoLongerAdditiveDashboardsIncluded(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.impactModel("Sales")
	w.notAdditive()
	secret := w.folderOf("Secret")
	ds := modelDatasetJSON("d", m.ID, `{"name": "Ricavi2", "expr": "[Ricavi] * 2"}`)
	content := func(elements string) string {
		return fmt.Sprintf(`{"v": 1, "elements": %s, "datasets": [%s]}`, elements, ds)
	}
	w.consumer("reports", "report_versions", "report_id", "Totals", w.folder, content(`[{"value": "ROUND([Ricavi] / SUM([Ricavi]) * 100, 1)"}]`))
	w.consumer("reports", "report_versions", "report_id", "Through a field", w.folder, content(`[{"value": "SUMIF([Ricavi2], [Cliente] = \"A\")"}]`))
	w.consumer("dashboards", "dashboard_versions", "dashboard_id", "Rows only", w.folder, content(`[{"value": "[Ricavi]"}]`))
	w.consumer("dashboards", "dashboard_versions", "dashboard_id", "Rolled up", w.folder, content(`[{"value": "AVG([Ricavi])"}]`))
	w.consumer("dashboards", "dashboard_versions", "dashboard_id", "Secret wall", secret, content(`[{"value": "SUM([Ricavi])"}]`))

	a, raw := w.impactOf(m.ID, w.avgRicavi)
	var got []string
	for _, c := range a.Consumers {
		got = append(got, c.Kind+" "+c.Name)
	}
	if want := "dashboard Rolled up,report Through a field,report Totals"; strings.Join(got, ",") != want {
		t.Errorf("the consumers: %v, want %s (%s)", got, want, raw)
	}
	if a.OtherDashboards != 1 || a.OtherReports != 0 || strings.Contains(raw, "Secret wall") || strings.Contains(raw, "Rows only") {
		t.Errorf("%s", raw)
	}
}

func TestADatasetOfAnotherModelWithTheSameMeasureNameIsNotTheOneThatRollsUp(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.impactModel("Sales")
	other := w.impactModel("Other")
	w.notAdditive()
	// two datasets of one report: d1 asks Sales and shows Ricavi per row, d2 asks Other and rolls its own Ricavi up
	content := fmt.Sprintf(`{"v": 1, "elements": [{"dataset": "d1", "value": "[Ricavi]"}, {"dataset": "d2", "value": "SUM([Ricavi])"}],
		"datasets": [%s, %s]}`, modelDatasetJSON("d1", m.ID, ""), modelDatasetJSON("d2", other.ID, ""))
	w.consumer("reports", "report_versions", "report_id", "Both", w.folder, content)
	if a, raw := w.impactOf(m.ID, w.avgRicavi); len(a.Consumers) != 0 {
		t.Errorf("Sales: %s", raw)
	}
	a, raw := w.impactOf(other.ID, w.avgRicavi)
	if got, want := changesOf(a), "report Both/d2: Ricavi not_additive"; got != want {
		t.Errorf("Other: %q, want %q (%s)", got, want, raw)
	}
}

func TestADraftWithErrorsListsWhatIsGoneAndSaysAdditivityWasNotChecked(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.impactModel("Sales")
	content := fmt.Sprintf(`{"v": 1, "elements": [{"value": "SUM([Ricavi])"}], "datasets": [%s]}`, modelDatasetJSON("d", m.ID, ""))
	w.consumer("reports", "report_versions", "report_id", "Totals", w.folder, content)
	a, raw := w.impactOf(m.ID, func(model map[string]any) {
		delete(model, "facts") // a draft with no facts cannot be asked
		model["hierarchies"] = []any{}
		model["tables"] = []any{}
		model["attributes"] = []any{}
		w.avgRicavi(model)
	})
	if a.AdditivityChecked || changesOf(a) != "report Totals/d: Cliente removed" {
		t.Errorf("%q, checked %v (%s)", changesOf(a), a.AdditivityChecked, raw)
	}
	if n := len(w.eng.calls("/semantic/describe")); n != 0 {
		t.Errorf("the engine described %d times a draft that cannot be asked", n)
	}
}

func TestTheEngineIsNotAskedWhenOnlyAMeasureIsAdded(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.impactModel("Sales")
	content := fmt.Sprintf(`{"v": 1, "elements": [{"value": "SUM([Ricavi])"}], "datasets": [%s]}`, modelDatasetJSON("d", m.ID, ""))
	w.consumer("reports", "report_versions", "report_id", "Totals", w.folder, content)
	a, raw := w.impactOf(m.ID, func(model map[string]any) {
		model["measures"] = append(model["measures"].([]any), map[string]any{"name": "Righe", "expression": "COUNT()"})
	})
	if len(a.Consumers) != 0 || !a.AdditivityChecked || len(w.eng.calls("/semantic/describe")) != 0 {
		t.Errorf("%s (describes %d)", raw, len(w.eng.calls("/semantic/describe")))
	}
}

func TestADateLevelThatGoesIsToldAndRenamedOnlyToAnAttributeWithDates(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.impactModel("Sales")
	content := fmt.Sprintf(`{"v": 1, "datasets": [{"name": "d", "source": {"kind": "semantic_model", "model_id": %d,
		"attributes": ["Data ordine.year"], "measures": ["Ricavi"]}}]}`, m.ID)
	w.consumer("reports", "report_versions", "report_id", "By year", w.folder, content)
	withDates := func(name string, dates bool) func(map[string]any) {
		return func(model map[string]any) {
			model["attributes"] = []any{map[string]any{"name": "Cliente", "table": "customer", "column": "name"},
				map[string]any{"name": name, "table": "sales", "column": "ordered", "dates": dates}}
		}
	}
	// the dates of the attribute are taken away: the level is gone, and nothing is its new name
	a, raw := w.impactOf(m.ID, withDates("Data ordine", false))
	if got, want := changesOf(a), "report By year/d: Data ordine.year removed"; got != want {
		t.Errorf("dates taken away: %q, want %q (%s)", got, want, raw)
	}
	// the attribute is renamed and keeps its dates: the level goes with it
	a, raw = w.impactOf(m.ID, withDates("Data", true))
	if got, want := changesOf(a), "report By year/d: Data ordine.year removed → Data.year"; got != want {
		t.Errorf("renamed: %q, want %q (%s)", got, want, raw)
	}
	// renamed with no dates: the column is the same but the level cannot follow it
	a, raw = w.impactOf(m.ID, withDates("Data", false))
	if got, want := changesOf(a), "report By year/d: Data ordine.year removed"; got != want {
		t.Errorf("renamed without dates: %q, want %q (%s)", got, want, raw)
	}
}

func TestUsedByNamesAGroupOnlyWhenItIsSeenAndSendsSomethingSeenAndCountsItOnce(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.published("Sales")
	secret := w.folderOf("Secret")
	report := w.reads("reports", "report_versions", "report_id", "Visible report", w.folder, m.ID)
	board := w.reads("dashboards", "dashboard_versions", "dashboard_id", "Visible wall", w.folder, m.ID)
	hiddenBoard := w.reads("dashboards", "dashboard_versions", "dashboard_id", "Hidden wall", secret, m.ID)
	cell := func(reportID, boardID int64) string {
		var r, b []string
		if reportID != 0 {
			r = append(r, fmt.Sprintf(`{"reportId": %d}`, reportID))
		}
		if boardID != 0 {
			b = append(b, fmt.Sprintf(`{"dashboardId": %d}`, boardID))
		}
		return fmt.Sprintf(`{"steps": [[{"kind": "pushmail", "id": 1, "pushmail": {"to": ["a@x.test"], "reports": [%s], "dashboards": [%s]}}]]}`,
			strings.Join(r, ","), strings.Join(b, ","))
	}
	w.mk("flow_groups", row{"name": "Hidden folder sends a visible report", "project_id": secret, "definition": cell(report, 0)})
	w.mk("flow_groups", row{"name": "Visible group sends only a hidden wall", "project_id": w.folder, "definition": cell(0, hiddenBoard)})
	w.mk("flow_groups", row{"name": "Both", "project_id": w.folder, "definition": cell(report, board)})

	rec := w.call(w.viewer, http.MethodGet, w.path(m.ID, "/used-by"), nil)
	var a usedByAnswer
	if err := json.Unmarshal(rec.Body.Bytes(), &a); rec.Code != http.StatusOK || err != nil {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if consumerNames(a.Groups) != "Both" || a.OtherGroups != 2 {
		t.Errorf("the groups: %s", rec.Body)
	}
	for _, hidden := range []string{"Hidden folder", "only a hidden wall"} {
		if strings.Contains(rec.Body.String(), hidden) {
			t.Errorf("names %q: %s", hidden, rec.Body)
		}
	}
}
