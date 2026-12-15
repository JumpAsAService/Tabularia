package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/dashboards"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
)

// A click on a tile of a dashboard that asks a model is a filter of the model's question, added to every other tile that reads the
// same model (docs/specs/semantic-model-consumers.md, «Filters, parameters and clicks», piece 7). The preparation stops at the payload,
// as the other tests of the consumers do; what the rows are is the Python tests'.

// modelFields is a dataset of a model with its columns, as the gateway writes them at the save.
func modelFields(d map[string]any, attributes []string, measures []string) map[string]any {
	var fields []any
	for _, a := range attributes {
		fields = append(fields, map[string]any{"name": a, "type": "string", "model": map[string]any{"role": "attribute"}})
	}
	for _, m := range measures {
		fields = append(fields, map[string]any{"name": m, "type": "float", "model": map[string]any{"role": "measure", "reagg": nil}})
	}
	d["fields"] = fields
	d["calculated"] = []any{}
	return d
}

var boardRow int

func boardTile(id, typ, dataset string, extra map[string]any) map[string]any {
	boardRow += 4
	t := map[string]any{"id": id, "type": typ, "dataset": dataset, "grid": map[string]any{"x": 0, "y": boardRow, "w": 4, "h": 4}}
	for k, v := range extra {
		t[k] = v
	}
	return t
}

// boardOf is a dashboard's definition as the resolver and the plan read it.
func boardOf(t *testing.T, params []any, datasets []map[string]any, tiles ...map[string]any) pyjson.Object {
	t.Helper()
	ds, ts := make([]any, 0, len(datasets)), make([]any, 0, len(tiles))
	for _, d := range datasets {
		ds = append(ds, d)
	}
	for _, x := range tiles {
		ts = append(ts, x)
	}
	raw, err := json.Marshal(map[string]any{"v": 1, "locale": "en", "parameters": params, "datasets": ds, "tiles": ts})
	if err != nil {
		t.Fatal(err)
	}
	v, err := pyjson.Loads(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	return v.(pyjson.Object)
}

func clicksOf(t *testing.T, text string) []any {
	t.Helper()
	v, err := pyjson.Loads(text)
	if err != nil {
		t.Fatal(err)
	}
	return v.([]any)
}

func questionFilters(t *testing.T, datasets pyjson.Object, name string) string {
	t.Helper()
	b, _ := json.Marshal(pyjson.Obj(semanticOf(t, datasets, name).Value("question")).Value("filters"))
	return string(b)
}

func TestAClickOnABarFiltersTheTilesOfEveryGrainOfTheSameModel(t *testing.T) {
	w := newSemanticWorld(t)
	m, other := w.published("Sales"), w.published("Costs")
	board := boardOf(t, []any{map[string]any{"name": "area", "type": "text", "multi": true}},
		[]map[string]any{
			modelFields(modelDataset("by_client", m.ID, map[string]any{"filters": []any{map[string]any{"attribute": "Cliente", "op": "in", "value": "{area}"}}}),
				[]string{"Cliente"}, []string{"Ricavi"}),
			modelFields(modelDataset("company", m.ID, map[string]any{"attributes": nil}), nil, []string{"Ricavi"}),
			modelFields(modelDataset("elsewhere", other.ID, map[string]any{"attributes": nil}), nil, []string{"Ricavi"})},
		boardTile("bars", "chart", "by_client", map[string]any{"kind": "bar", "category": "[Cliente]", "series": []any{map[string]any{"value": "SUM([Ricavi])"}}}),
		boardTile("kpi", "kpi", "company", map[string]any{"value": "MAX([Ricavi])"}),
		boardTile("other", "kpi", "elsewhere", map[string]any{"value": "MAX([Ricavi])"}))
	asked := &dashboards.Asked{Clicks: clicksOf(t, `[{"tile":"bars","values":["Alice","Bob"]}]`)}
	if err := dashboards.CheckAsked(board, asked); err != nil {
		t.Fatal(err)
	}
	plan, err := dashboards.PlanOf(w.ctx, w.resolverFor(w.viewer), board, asked, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Refused) != 0 {
		t.Fatalf("refused: %v", plan.Refused)
	}
	// the dataset of the KPI of the company is read again with the click; the bars keep theirs; another model's is not touched
	reads := map[string]string{}
	for _, it := range pyjson.Obj(plan.Shaped).Value("sections").(pyjson.Object).Value("body").(pyjson.Object).Value("items").([]any) {
		reads[fmt.Sprint(pyjson.Obj(it).Value("id"))] = fmt.Sprint(pyjson.Obj(it).Value("dataset"))
	}
	if reads["bars"] != "by_client" || reads["other"] != "elsewhere" || !strings.HasPrefix(reads["kpi"], "__click_") {
		t.Fatalf("what the tiles read: %v", reads)
	}
	if got := questionFilters(t, plan.Datasets, reads["kpi"]); got != `[{"attribute":"Cliente","op":"in","value":["Alice","Bob"]}]` {
		t.Errorf("the filters of the KPI's dataset: %s", got)
	}
	if got := questionFilters(t, plan.Datasets, "company"); got != `[]` {
		t.Errorf("the dataset of the company as it was: %s", got)
	}
	if got := questionFilters(t, plan.Datasets, "elsewhere"); got != `[]` {
		t.Errorf("another model: %s", got)
	}
	// and the engine is told the click was made on the dataset of the bars
	if b, _ := json.Marshal(plan.Clicks); string(b) != `[{"tile":"bars","on":"rows","values":["Alice","Bob"],"base":"by_client"}]` {
		t.Errorf("the clicks the engine takes: %s", b)
	}
	// nothing is added to the dataset's own filters for the tile clicked: the parameter still fills them
	if len(plan.Model.Variants) != 1 {
		t.Errorf("%d datasets made", len(plan.Model.Variants))
	}
}

func TestTheFiltersOfAClickAreTheQuestionsAndNeverAParameterOrAPlaceholder(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.published("Sales")
	board := boardOf(t, []any{map[string]any{"name": "area", "type": "text"}},
		[]map[string]any{modelFields(modelDataset("by_client", m.ID, map[string]any{"filters": []any{
			map[string]any{"attribute": "Cliente", "op": "=", "value": "{area}"}}}), []string{"Cliente"}, []string{"Ricavi"}),
			modelFields(modelDataset("company", m.ID, map[string]any{"attributes": nil, "filters": []any{
				map[string]any{"attribute": "Cliente", "op": "=", "value": "{area}"}}}), nil, []string{"Ricavi"})},
		boardTile("bars", "chart", "by_client", map[string]any{"kind": "bar", "category": "[Cliente]", "series": []any{map[string]any{"value": "SUM([Ricavi])"}}}),
		boardTile("kpi", "kpi", "company", map[string]any{"value": "MAX([Ricavi])"}))
	asked := &dashboards.Asked{Clicks: clicksOf(t, `[{"tile":"bars","values":["{area}"]}]`)}
	if err := dashboards.CheckAsked(board, asked); err != nil {
		t.Fatal(err)
	}
	plan, err := dashboards.PlanOf(w.ctx, w.resolverFor(w.viewer), board, asked, nil)
	if err != nil {
		t.Fatal(err)
	}
	name := ""
	for n := range plan.Model.TileDataset {
		name = plan.Model.TileDataset[n]
	}
	// the parameter's own filter has no value here and is gone; the click's text stays a text, never the parameter {area}
	if got := questionFilters(t, plan.Datasets, name); got != `[{"attribute":"Cliente","op":"in","value":["{area}"]}]` {
		t.Errorf("the filters of the dataset read again: %s", got)
	}
}

func TestAClickOnATileOfAModelIsRefusedWhenItNamesNoAttribute(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.published("Sales")
	board := boardOf(t, nil,
		[]map[string]any{modelFields(modelDataset("by_client", m.ID, nil), []string{"Cliente"}, []string{"Ricavi"})},
		boardTile("shouting", "chart", "by_client", map[string]any{"kind": "bar", "category": `UPPER([Cliente])`, "series": []any{map[string]any{"value": "SUM([Ricavi])"}}}),
		boardTile("bars", "chart", "by_client", map[string]any{"kind": "bar", "category": "[Cliente]", "series": []any{map[string]any{"value": "SUM([Ricavi])"}}}))
	for text, want := range map[string]string{
		`[{"tile":"shouting","values":["X"]}]`:       "not an attribute of its model",
		`[{"tile":"bars","values":[null,"Alice"]}]`:  "the empty group can be chosen only alone",
		`[{"tile":"bars","values":[null]}]`:          "",
		`[{"tile":"bars","values":["Alice","Bob"]}]`: "",
	} {
		err := dashboards.CheckAsked(board, &dashboards.Asked{Clicks: clicksOf(t, text)})
		if (want == "") != (err == nil) || (want != "" && !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: %v, want %q", text, err, want)
		}
	}
}

func TestAClickOnATileTheReaderMayNotReadFiltersNothing(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.published("Sales")
	hidden := w.folderOf("Secret", w.editor)
	secret := w.create(w.admin, hidden, "Hidden payroll", w.model(nil))
	w.publish(w.admin, secret.ID)
	board := boardOf(t, nil,
		[]map[string]any{modelFields(modelDataset("mine", m.ID, nil), []string{"Cliente"}, []string{"Ricavi"}),
			modelFields(modelDataset("theirs", secret.ID, nil), []string{"Cliente"}, []string{"Ricavi"}),
			modelFields(modelDataset("company", m.ID, map[string]any{"attributes": nil}), nil, []string{"Ricavi"})},
		boardTile("theirs", "chart", "theirs", map[string]any{"kind": "bar", "category": "[Cliente]", "series": []any{map[string]any{"value": "SUM([Ricavi])"}}}),
		boardTile("kpi", "kpi", "company", map[string]any{"value": "MAX([Ricavi])"}))
	asked := &dashboards.Asked{Clicks: clicksOf(t, `[{"tile":"theirs","values":["Alice"]}]`)}
	if err := dashboards.CheckAsked(board, asked); err != nil {
		t.Fatal(err)
	}
	plan, err := dashboards.PlanOf(w.ctx, w.resolverFor(w.viewer), board, asked, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Model.Variants) != 0 {
		t.Errorf("a click on a dataset the reader may not read filtered the others: %v", plan.Model.TileDataset)
	}
	if got := questionFilters(t, plan.Datasets, "company"); got != `[]` {
		t.Errorf("the KPI: %s", got)
	}
}

func TestTheDatasetOfAClickIsPreparedForWhoLooksAndNobodyElse(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.ruledModel("Ruled")
	board := boardOf(t, nil,
		[]map[string]any{modelFields(modelDataset("by_client", m.ID, nil), []string{"Cliente"}, []string{"Ricavi"}),
			modelFields(modelDataset("company", m.ID, map[string]any{"attributes": nil}), nil, []string{"Ricavi"})},
		boardTile("bars", "chart", "by_client", map[string]any{"kind": "bar", "category": "[Cliente]", "series": []any{map[string]any{"value": "SUM([Ricavi])"}}}),
		boardTile("kpi", "kpi", "company", map[string]any{"value": "MAX([Ricavi])"}))
	var emails []string
	for _, u := range []*auth.User{w.viewer, w.editor} {
		asked := &dashboards.Asked{Clicks: clicksOf(t, `[{"tile":"bars","values":["Alice"]}]`)}
		if err := dashboards.CheckAsked(board, asked); err != nil {
			t.Fatal(err)
		}
		plan, err := dashboards.PlanOf(w.ctx, w.resolverFor(u), board, asked, nil)
		if err != nil {
			t.Fatal(err)
		}
		name := plan.Model.TileDataset["kpi"]
		asker := pyjson.Obj(semanticOf(t, plan.Datasets, name).Value("asker"))
		if asker.Value("email") != u.Email {
			t.Errorf("%s: the dataset of the click is asked as %v", u.FullName, asker)
		}
		emails = append(emails, name)
		if strings.Contains(name, u.Email) || strings.Contains(name, "viewer") {
			t.Errorf("a name that holds who looks: %s", name)
		}
	}
	// the same click makes the same name for two readers: the cache key is the compiled question, never the name
	if emails[0] != emails[1] {
		t.Errorf("two readers, two names: %v", emails)
	}
}

func TestAClickGoesThroughTheRouteAndTheEngineIsToldWhatItReads(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.published("Sales")
	w.tilesEngine()
	id, content, version := w.object(w.editor, "dashboards", w.folder, "Clicks")
	content["tiles"] = []any{
		boardTile("bars", "chart", "by_client", map[string]any{"kind": "bar", "category": "[Cliente]", "series": []any{map[string]any{"value": "SUM([Ricavi])"}}}),
		boardTile("kpi", "kpi", "company", map[string]any{"value": "MAX([Ricavi])"})}
	rec := w.save(w.editor, "dashboards", id, content, version, []any{modelDataset("by_client", m.ID, nil), modelDataset("company", m.ID, map[string]any{"attributes": nil})})
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if rec := w.call(w.viewer, http.MethodPost, fmt.Sprintf("/dashboards/%d/data", id), map[string]any{"clicks": []any{map[string]any{"tile": "bars", "values": []any{"Alice"}}}}); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	body := w.eng.last(t, "/reports/tiles").Body
	clicks, _ := body["clicks"].([]any)
	if len(clicks) != 1 || clicks[0].(map[string]any)["base"] != "by_client" {
		t.Errorf("the clicks the engine was sent: %v", body["clicks"])
	}
	datasets, _ := body["datasets"].(map[string]any)
	if len(datasets) != 3 {
		t.Errorf("%d datasets sent, want the two and the one the KPI reads", len(datasets))
	}
	// an empty group with another value is the API's 422
	rec = w.call(w.viewer, http.MethodPost, fmt.Sprintf("/dashboards/%d/data", id), map[string]any{"clicks": []any{map[string]any{"tile": "bars", "values": []any{nil, "Alice"}}}})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "the empty group can be chosen only alone") {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}

func TestSeveralDatasetsMadeByClicksLeaveTheDashboardWhole(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.published("Sales")
	board := boardOf(t, nil,
		[]map[string]any{modelFields(modelDataset("by_client", m.ID, nil), []string{"Cliente"}, []string{"Ricavi"}),
			modelFields(modelDataset("company", m.ID, map[string]any{"attributes": nil}), nil, []string{"Ricavi"})},
		boardTile("bars", "chart", "by_client", map[string]any{"kind": "bar", "category": "[Cliente]", "series": []any{map[string]any{"value": "SUM([Ricavi])"}}}),
		boardTile("table", "table", "by_client", map[string]any{"groups": []any{map[string]any{"by": "[Cliente]"}}, "columns": []any{map[string]any{"value": "[Ricavi]"}}}),
		boardTile("kpi", "kpi", "company", map[string]any{"value": "MAX([Ricavi])"}))
	asked := &dashboards.Asked{Clicks: clicksOf(t, `[{"tile":"bars","values":["Alice"]},{"tile":"table","values":["Bob"]}]`)}
	if err := dashboards.CheckAsked(board, asked); err != nil {
		t.Fatal(err)
	}
	plan, err := dashboards.PlanOf(w.ctx, w.resolverFor(w.viewer), board, asked, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Model.Variants) != 3 {
		t.Fatalf("%d datasets made, want 3", len(plan.Model.Variants))
	}
	var shaped struct {
		Datasets []struct {
			Name   string
			Source map[string]any
			Fields []any
		}
	}
	text, _ := json.Marshal(plan.Shaped)
	if err := json.Unmarshal(text, &shaped); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, d := range shaped.Datasets {
		if seen[d.Name] {
			t.Errorf("two datasets are called %s", d.Name)
		}
		seen[d.Name] = true
		if d.Source == nil || len(d.Fields) == 0 {
			t.Errorf("%s has no source or fields", d.Name)
		}
	}
	if !seen["by_client"] || !seen["company"] || len(shaped.Datasets) != 5 {
		t.Errorf("the datasets: %v", seen)
	}
	for _, v := range plan.Model.Variants {
		semanticOf(t, plan.Datasets, v.Name) // each is read for the engine
	}
	// the one question each made is audited with the dataset it is of
	of := 0
	for _, e := range w.audited("semantic_model.query") {
		if via, _ := e["detail"].(map[string]any)["via"].(map[string]any); via != nil && via["of"] != nil {
			if !strings.HasPrefix(fmt.Sprint(via["dataset"]), "__click_") {
				t.Errorf("an audit that names %v", via)
			}
			of++
		}
	}
	if of != 3 {
		t.Errorf("%d reads audited with the dataset they are of, want 3", of)
	}
}

func TestAValueThatIsGoneIsDroppedByAQuestionToTheModelAsTheReader(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.published("Sales")
	board := boardOf(t, nil,
		[]map[string]any{modelFields(modelDataset("by_client", m.ID, nil), []string{"Cliente"}, []string{"Ricavi"}),
			modelFields(modelDataset("company", m.ID, map[string]any{"attributes": nil}), nil, []string{"Ricavi"})},
		boardTile("bars", "chart", "by_client", map[string]any{"kind": "bar", "category": "[Cliente]", "series": []any{map[string]any{"value": "SUM([Ricavi])"}}}),
		boardTile("kpi", "kpi", "company", map[string]any{"value": "MAX([Ricavi])"}))
	// the model has Alice and Bob; Atlantide is gone
	var asked []map[string]any
	w.eng.on(func(a semanticAsked) (int, string) {
		if a.Path == "/semantic/query" {
			q, _ := a.Body["question"].(map[string]any)
			if attrs, _ := q["attributes"].([]any); len(attrs) == 1 && attrs[0] == "Cliente" && len(q["measures"].([]any)) == 0 {
				asked = append(asked, a.Body)
				return 200, `{"columns": [{"name": "Cliente", "kind": "text", "format": null}], "rows": [{"Cliente": "Alice"}, {"Cliente": "Bob"}], "truncated": false, "warnings": [], "tables": []}`
			}
		}
		return w.eng.defaults(a)
	})
	plan := func(values string) *dashboards.Plan {
		a := &dashboards.Asked{Clicks: clicksOf(t, `[{"tile":"bars","values":`+values+`}]`)}
		if err := dashboards.CheckAsked(board, a); err != nil {
			t.Fatal(err)
		}
		p, err := dashboards.PlanOf(w.ctx, w.resolverFor(w.viewer), board, a, nil)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	p := plan(`["Alice","Atlantide"]`)
	if got := questionFilters(t, p.Datasets, p.Model.TileDataset["kpi"]); got != `[{"attribute":"Cliente","op":"in","value":["Alice"]}]` {
		t.Errorf("the filters read with a value that is gone: %s", got)
	}
	if len(asked) != 1 {
		t.Fatalf("%d questions to the model", len(asked))
	}
	// asked as the reader, the attribute alone, with the filter of the click
	asker, _ := asked[0]["asker"].(map[string]any)
	q, _ := asked[0]["question"].(map[string]any)
	if asker["email"] != w.viewer.Email || fmt.Sprint(q["filters"]) == "[]" {
		t.Errorf("asked as %v: %v", asker, q)
	}
	// none left: the click counts for nothing, and is still told to the engine as the click on a model it is
	none := plan(`["Atlantide"]`)
	if got := questionFilters(t, none.Datasets, "company"); len(none.Model.Variants) != 0 || got != `[]` {
		t.Errorf("a click with no value left: %v %s", none.Model.Variants, got)
	}
	if b, _ := json.Marshal(none.Clicks); string(b) != `[{"tile":"bars","on":"rows","values":["Atlantide"],"base":"by_client"}]` {
		t.Errorf("the clicks the engine is sent: %s", b)
	}
}
