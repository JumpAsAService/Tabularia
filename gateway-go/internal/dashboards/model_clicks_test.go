package dashboards

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/reports"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/semanticmodels"
)

// A click on a tile of a model's dataset is a filter of the model's question (docs/specs/semantic-model-consumers.md, «Filters,
// parameters and clicks»): what the API refuses, which filters it makes, and which datasets the tiles it touches read.

func parse(t *testing.T, text string) pyjson.Object {
	t.Helper()
	v, err := pyjson.Loads(text)
	if err != nil {
		t.Fatal(err)
	}
	return v.(pyjson.Object)
}

func dump(v any) string {
	text, _ := pyjson.Dumps(v, pyjson.Options{Compact: true})
	return text
}

const modelDashboard = `{"v":1,
 "datasets":[
  {"name":"by_region","source":{"kind":"semantic_model","model_id":7,"attributes":["Regione","Data ordine.year"],"measures":["Ricavi"]},
   "fields":[{"name":"Regione","type":"string","model":{"role":"attribute"}},{"name":"Data ordine.year","type":"integer","model":{"role":"attribute"}},
             {"name":"Ricavi","type":"float","model":{"role":"measure","reagg":"sum"}}],"calculated":[{"name":"Doppio","expr":"[Ricavi]*2"}]},
  {"name":"company","source":{"kind":"semantic_model","model_id":7,"measures":["Ricavi"]},
   "fields":[{"name":"Ricavi","type":"float","model":{"role":"measure","reagg":"sum"}}],"calculated":[]},
  {"name":"other","source":{"kind":"semantic_model","model_id":8,"measures":["Costi"]},
   "fields":[{"name":"Costi","type":"float","model":{"role":"measure","reagg":"sum"}}],"calculated":[]},
  {"name":"plain","source":{"kind":"datasource","datasource_id":3},"fields":[{"name":"region","type":"string"}],"calculated":[]}],
 "tiles":[
  {"id":"bars","type":"chart","kind":"bar","dataset":"by_region","category":"[Regione]","split_by":"[Data ordine.year]","series":[{"value":"SUM([Ricavi])"}]},
  {"id":"kpi","type":"kpi","dataset":"company","value":"MAX([Ricavi])"},
  {"id":"table","type":"table","dataset":"by_region","groups":[{"by":"[Regione]"}],"columns":[{"value":"[Ricavi]"}]},
  {"id":"calc","type":"chart","kind":"bar","dataset":"by_region","category":"[Regione] & \"x\"","series":[{"value":"SUM([Ricavi])"}]},
  {"id":"off","type":"kpi","dataset":"other","value":"MAX([Costi])"},
  {"id":"rows","type":"chart","kind":"bar","dataset":"plain","category":"[region]","series":[{"value":"COUNT()"}]}]}`

func click(tile string, values ...any) any {
	return pyjson.Object{{Key: "tile", Value: tile}, {Key: "on", Value: "rows"}, {Key: "values", Value: values}}
}

func TestAClickOnAModelsTileMustNameAnAttribute(t *testing.T) {
	def := parse(t, modelDashboard)
	got, err := CheckedClicks(def, []any{click("bars", []any{"Nord", int64(2024)}), click("table", "Sud")})
	if err != nil || len(got) != 2 {
		t.Fatalf("a click on attributes: %v %v", got, err)
	}
	_, err = CheckedClicks(def, []any{click("calc", "Nord x")})
	if err == nil || !strings.Contains(err.Error(), "«calc» cannot filter the others") || !strings.Contains(err.Error(), "attribute of its model") {
		t.Errorf("a click on an expression: %v", err)
	}
	// a dataset that is not a model's is as it was: a click on an expression works there
	if _, err := CheckedClicks(def, []any{click("rows", "Nord")}); err != nil {
		t.Errorf("a plain dataset: %v", err)
	}
}

func TestTheEmptyGroupIsChosenAloneOnAModelAndTheValuesGoTogether(t *testing.T) {
	def := parse(t, modelDashboard)
	cases := map[string]struct {
		values []any
		want   string
	}{
		"the empty group alone":      {[]any{nil}, ""},
		"the empty group and others": {[]any{nil, "Nord"}, "the empty group can be chosen only alone"},
		"several values":             {[]any{"Nord", "Sud"}, ""},
		"a split with the empty group at the first level and a year": {[]any{[]any{nil, int64(2024)}}, ""},
		"a grid of two by two": {[]any{[]any{"Nord", int64(2024)}, []any{"Nord", int64(2025)}, []any{"Sud", int64(2024)}, []any{"Sud", int64(2025)}}, ""},
		"not a grid":           {[]any{[]any{"Nord", int64(2024)}, []any{"Sud", int64(2025)}}, "in every combination"},
		"levels of two sizes":  {[]any{[]any{"Nord", int64(2024)}, "Sud"}, "all of the same level"},
	}
	for name, c := range cases {
		_, err := CheckedClicks(def, []any{click("bars", c.values...)})
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: %v", name, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
	// the same click on a dataset that is not a model's is as before: the empty group goes with others there
	if _, err := CheckedClicks(def, []any{click("rows", nil, "Nord")}); err != nil {
		t.Errorf("a plain dataset: %v", err)
	}
	// everything else of a click stands: an unknown tile, a tile that cannot filter, too many values
	for _, bad := range []any{click("nope", "x"), click("kpi", "x")} {
		if _, err := CheckedClicks(def, []any{bad}); err == nil {
			t.Errorf("%v was let through", dump(bad))
		}
	}
	many := make([]any, 101)
	for i := range many {
		many[i] = int64(i)
	}
	if _, err := CheckedClicks(def, []any{click("table", many...)}); err == nil {
		t.Error("more than 100 values")
	}
}

func TestAClickIsAFilterOfTheQuestionWithTheValuesTheAttributeHolds(t *testing.T) {
	def := parse(t, modelDashboard)
	clicks := ModelClicks(def, []any{click("bars", []any{"Nord", "2024"}, []any{"Sud", "2024"}, []any{"Nord", "2025"}, []any{"Sud", "2025"})})
	if len(clicks) != 1 {
		t.Fatalf("%d clicks", len(clicks))
	}
	// a text from an address finds the number the attribute holds; each level is a filter of the question
	want := `[{"attribute":"Regione","op":"in","value":["Nord","Sud"]},{"attribute":"Data ordine.year","op":"in","value":[2024,2025]}]`
	if got := dump(clicks[0].Filters()); got != want {
		t.Errorf("the filters\n%s\nwant\n%s", got, want)
	}
	if clicks[0].Model != 7 || clicks[0].Dataset != "by_region" || strings.Join(clicks[0].Attributes(), ",") != "Regione,Data ordine.year" {
		t.Errorf("the click: %+v", clicks[0])
	}
	// the empty group is `is_null`; a value the attribute cannot hold names nothing and is left out, and a click with none left too
	empty := ModelClicks(def, []any{click("table", nil)})
	if got := dump(empty[0].Filters()); got != `[{"attribute":"Regione","op":"is_null"}]` {
		t.Errorf("the empty group: %s", got)
	}
	left := ModelClicks(def, []any{click("bars", []any{"Nord", "not a year"}, []any{"Nord", int64(2024)})})
	if got := dump(left[0].Filters()); got != `[{"attribute":"Regione","op":"in","value":["Nord"]},{"attribute":"Data ordine.year","op":"in","value":[2024]}]` {
		t.Errorf("a value the attribute cannot hold: %s", got)
	}
	// a click with no value the attribute can hold counts for nothing: no filter, and still a click on a model (it is told as one)
	none := ModelClicks(def, []any{click("bars", []any{"Nord", "not a year"})})
	if len(none) != 1 || !none[0].Nothing || len(none[0].Filters()) != 0 {
		t.Errorf("a click with no value left: %v", none)
	}
	all := []any{click("bars", []any{"Nord", "not a year"})}
	plan := planModelClicks(def, none, nil, resolvedOf("by_region", "company"), nil, false, all)
	if len(plan.Variants) != 0 || dump(plan.Clicks) != `[{"tile":"bars","on":"rows","values":[["Nord","not a year"]],"base":"by_region"}]` {
		t.Errorf("a click that counts for nothing: %v %s", plan.Variants, dump(plan.Clicks))
	}
	// a click on a tile of a dataset that is not a model's, or on an expression, is no filter of a question
	if got := ModelClicks(def, []any{click("rows", "Nord"), click("calc", "x")}); len(got) != 0 {
		t.Errorf("not a model's: %v", got)
	}
	// a value is never read as a parameter or a placeholder
	hostile := ModelClicks(def, []any{click("table", "{region}", "{today}")})
	if got := dump(hostile[0].Filters()); got != `[{"attribute":"Regione","op":"in","value":["{region}","{today}"]}]` {
		t.Errorf("a text that looks like a parameter: %s", got)
	}
}

func TestTheMomentsAnEngineWritesAreValuesOfADateAndADateTime(t *testing.T) {
	cases := []struct {
		typ  string
		in   any
		want any
		ok   bool
	}{
		{"datetime", "2024-01-15T10:30:00", "2024-01-15T10:30:00", true},
		{"datetime", "2024-01-15 10:30", "2024-01-15T10:30", true},
		{"datetime", "2024-01-15T10:30:00.123456", "2024-01-15T10:30:00.123456", true},
		{"datetime", "2024-01-15T10:30:00+00:00", "2024-01-15T10:30:00", true},
		{"datetime", "2024-01-15T10:30:00Z", "2024-01-15T10:30:00", true},
		{"datetime", "2024-01-15", "2024-01-15", true},
		{"datetime", "2024-13-15", nil, false},
		{"datetime", "15/01/2024", nil, false},
		{"date", "2024-01-15", "2024-01-15", true},
		{"date", "2024-01-15T00:00:00", "2024-01-15", true},
		{"date", "2024-01-15T10:00:00", nil, false},
		{"integer", "9223372036854775808", nil, false}, // past int64: nothing is that
		{"integer", "2024", int64(2024), true},
		{"integer", pyjson.Int("123456789012345678901234"), nil, false},
		{"boolean", "true", true, true},
		{"float", "1.5", 1.5, true},
	}
	for _, c := range cases {
		got, ok := coerce(c.typ, c.in)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("%s %v: %v %v, want %v %v", c.typ, c.in, got, ok, c.want, c.ok)
		}
	}
}

func resolvedOf(names ...string) pyjson.Object {
	out := pyjson.Object{}
	for _, n := range names {
		out = out.Set(n, pyjson.Object{{Key: "semantic", Value: pyjson.Object{}}})
	}
	return out
}

func TestAClickFiltersEveryOtherTileOfTheSameModelWhateverItsGrain(t *testing.T) {
	def := parse(t, modelDashboard)
	clicks := ModelClicks(def, []any{click("bars", []any{"Nord", int64(2024)})})
	all := []any{click("bars", []any{"Nord", int64(2024)})}
	plan := planModelClicks(def, clicks, clicks, resolvedOf("by_region", "company", "other", "plain"), nil, false, all)
	// the KPI on another grain and the table on the same dataset read the model asked again; the tile clicked keeps its own
	if _, has := plan.TileDataset["bars"]; has {
		t.Errorf("the tile clicked reads another dataset: %v", plan.TileDataset)
	}
	for _, id := range []string{"kpi", "table", "calc"} {
		if plan.TileDataset[id] == "" {
			t.Errorf("the tile %s is not filtered: %v", id, plan.TileDataset)
		}
	}
	// the datasets of other models and of other kinds are not filtered
	for _, id := range []string{"off", "rows"} {
		if v, has := plan.TileDataset[id]; has {
			t.Errorf("the tile %s reads %s", id, v)
		}
	}
	if plan.TileDataset["table"] != plan.TileDataset["calc"] || plan.TileDataset["table"] == plan.TileDataset["kpi"] {
		t.Errorf("tiles on one dataset share a read, tiles on two do not: %v", plan.TileDataset)
	}
	for _, v := range plan.Variants {
		if got := dump(v.Filters); got != `[{"attribute":"Regione","op":"in","value":["Nord"]},{"attribute":"Data ordine.year","op":"in","value":[2024]}]` {
			t.Errorf("the filters of %s of %s: %s", v.Name, v.Of, got)
		}
	}
	if len(plan.Variants) != 2 {
		t.Errorf("%d datasets made, want two (by_region and company)", len(plan.Variants))
	}
	// the engine judges the click on the dataset it was made on
	if got := dump(plan.Clicks); got != `[{"tile":"bars","on":"rows","values":[["Nord",2024]],"base":"by_region"}]` {
		t.Errorf("the clicks the engine is sent: %s", got)
	}
	// only the tiles asked are looked at
	asked := planModelClicks(def, clicks, clicks, resolvedOf("by_region", "company"), []any{"kpi"}, true, all)
	if len(asked.TileDataset) != 1 || asked.TileDataset["kpi"] == "" || len(asked.Variants) != 1 {
		t.Errorf("one tile asked: %v %v", asked.TileDataset, asked.Variants)
	}
	// the same click, whoever asks and in what order: the same name
	again := planModelClicks(def, ModelClicks(def, all), ModelClicks(def, all), resolvedOf("company", "by_region"), nil, false, all)
	if again.TileDataset["kpi"] != plan.TileDataset["kpi"] {
		t.Errorf("a name that changes: %s %s", again.TileDataset["kpi"], plan.TileDataset["kpi"])
	}
}

func TestTwoClickedTilesEachReadTheOthersFilterAndNotTheirOwn(t *testing.T) {
	def := parse(t, modelDashboard)
	all := []any{click("bars", []any{"Nord", int64(2024)}), click("table", "Sud")}
	plan := planModelClicks(def, ModelClicks(def, all), ModelClicks(def, all), resolvedOf("by_region", "company"), nil, false, all)
	byName := map[string]*Variant{}
	for _, v := range plan.Variants {
		byName[v.Name] = v
	}
	filtersOf := func(tile string) string { return dump(byName[plan.TileDataset[tile]].Filters) }
	if got := filtersOf("bars"); got != `[{"attribute":"Regione","op":"in","value":["Sud"]}]` {
		t.Errorf("the bars read what the table chose: %s", got)
	}
	if got := filtersOf("table"); got != `[{"attribute":"Regione","op":"in","value":["Nord"]},{"attribute":"Data ordine.year","op":"in","value":[2024]}]` {
		t.Errorf("the table reads what the bars chose: %s", got)
	}
	if got := filtersOf("kpi"); !strings.Contains(got, `["Sud"]`) || !strings.Contains(got, `["Nord"]`) || !strings.Contains(got, "2024") {
		t.Errorf("a tile of no click reads both: %s", got)
	}
	for _, c := range plan.Clicks {
		if base := get(c.(pyjson.Object), "base"); base != "by_region" {
			t.Errorf("click %v is judged on %v", dump(c), base)
		}
	}
}

func TestAClickOnATileThatReadsWhatTheReaderMayNotCountsForNothing(t *testing.T) {
	def := parse(t, modelDashboard)
	clicks := ModelClicks(def, []any{click("bars", "Nord"), click("kpi", "x")})
	// by_region was refused to this reader: its tiles are refused and a click on one filters nothing
	got := usableModelClicks(def, clicks, resolvedOf("company"), pyjson.Object{{Key: "by_region", Value: pyjson.Object{{Key: "code", Value: "no_access"}}}})
	if len(got) != 0 {
		t.Errorf("clicks kept: %v", got)
	}
	// a tile that names a refused dataset in an aggregate counts for nothing too
	withNamed := parse(t, strings.Replace(modelDashboard, `"series":[{"value":"SUM([Ricavi])"}]},
  {"id":"kpi"`, `"series":[{"value":"SUM([Ricavi]) / SUM([Costi], \"other\")"}]},
  {"id":"kpi"`, 1))
	again := usableModelClicks(withNamed, ModelClicks(withNamed, []any{click("bars", "Nord")}), resolvedOf("by_region", "company"),
		pyjson.Object{{Key: "other", Value: pyjson.Object{{Key: "code", Value: "no_access"}}}})
	if len(again) != 0 {
		t.Errorf("a tile naming a refused dataset: %v", again)
	}
	if kept := usableModelClicks(def, ModelClicks(def, []any{click("bars", "Nord")}), resolvedOf("by_region", "company"), pyjson.Object{}); len(kept) != 1 {
		t.Errorf("a click nobody refuses: %v", kept)
	}
}

func TestTheDashboardIsRewrittenWithTheDatasetsTheTouchedTilesRead(t *testing.T) {
	def := parse(t, modelDashboard)
	all := []any{click("bars", "Nord")}
	plan := planModelClicks(def, ModelClicks(def, all), ModelClicks(def, all), resolvedOf("by_region", "company"), nil, false, all)
	shaped := plan.Rewrite(AsReport(def))
	var out struct {
		Datasets []struct {
			Name   string
			Fields []any
		}
		Sections struct {
			Body struct {
				Items []struct{ ID, Dataset string }
			}
		}
	}
	if err := json.Unmarshal([]byte(dump(shaped)), &out); err != nil {
		t.Fatal(err)
	}
	names := map[string]int{}
	for _, d := range out.Datasets {
		names[d.Name] = len(d.Fields)
		if strings.HasPrefix(d.Name, "__click_") && len(d.Fields) == 0 {
			t.Errorf("%s has no fields", d.Name)
		}
	}
	if len(out.Datasets) != 4+2 {
		t.Errorf("%d datasets: %v", len(out.Datasets), names)
	}
	reads := map[string]string{}
	for _, it := range out.Sections.Body.Items {
		reads[it.ID] = it.Dataset
	}
	if reads["bars"] != "by_region" || reads["kpi"] != plan.TileDataset["kpi"] || reads["off"] != "other" || reads["rows"] != "plain" {
		t.Errorf("what the tiles read: %v", reads)
	}
	// nothing clicked, nothing changed
	if again := (&ModelPlan{}).Rewrite(AsReport(def)); dump(again) != dump(AsReport(def)) {
		t.Error("a plan with no variants changes the dashboard")
	}
}

func TestADashboardWithOneDatasetNamesItOnEveryItemOnceThereAreTwo(t *testing.T) {
	def := parse(t, `{"v":1,"datasets":[{"name":"m","source":{"kind":"semantic_model","model_id":1,"attributes":["R"],"measures":["Q"]},
	  "fields":[{"name":"R","type":"string","model":{"role":"attribute"}},{"name":"Q","type":"float","model":{"role":"measure","reagg":"sum"}}],"calculated":[]}],
	 "tiles":[{"id":"a","type":"chart","kind":"bar","category":"[R]","series":[{"value":"SUM([Q])"}]},
	          {"id":"b","type":"kpi","value":"SUM([Q])"},{"id":"c","type":"table","groups":[{"by":"[R]"}],"columns":[{"value":"[Q]"}]},
	          {"id":"t","type":"text","value":"Hello"},{"id":"x","type":"text","value":"=COUNT()"},{"id":"i","type":"image"}]}`)
	all := []any{click("a", "x")}
	plan := planModelClicks(def, ModelClicks(def, all), ModelClicks(def, all), resolvedOf("m"), nil, false, all)
	var out struct {
		Sections struct {
			Body struct {
				Items []struct{ ID, Dataset string }
			}
		}
	}
	if err := json.Unmarshal([]byte(dump(plan.Rewrite(AsReport(def)))), &out); err != nil {
		t.Fatal(err)
	}
	reads := map[string]string{}
	for _, it := range out.Sections.Body.Items {
		reads[it.ID] = it.Dataset
	}
	// a text that is an expression reads the data, one that is not and an image read nothing: they name no dataset
	if reads["a"] != "m" || reads["t"] != "" || reads["i"] != "" || reads["x"] != reads["b"] || !strings.HasPrefix(reads["b"], "__click_") || reads["b"] != reads["c"] {
		t.Errorf("what the items read: %v", reads)
	}
}

func TestRewritingTheDashboardLeavesWhatItIsGivenAsItWas(t *testing.T) {
	def := parse(t, modelDashboard)
	all := []any{click("bars", "Nord"), click("table", "Sud")}
	every := ModelClicks(def, all)
	plan := planModelClicks(def, every, every, resolvedOf("by_region", "company"), nil, false, all)
	if len(plan.Variants) < 2 {
		t.Fatalf("%d variants: the test needs two", len(plan.Variants))
	}
	shaped := AsReport(def)
	before := dump(shaped)
	out := plan.Rewrite(shaped)
	if dump(shaped) != before {
		t.Error("the dashboard written as a report was changed by the rewriting")
	}
	var got struct {
		Datasets []struct {
			Name   string
			Source map[string]any
			Fields []any
		}
	}
	if err := json.Unmarshal([]byte(dump(out)), &got); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, d := range got.Datasets {
		if seen[d.Name] {
			t.Errorf("two datasets are called %s", d.Name)
		}
		seen[d.Name] = true
		if d.Source == nil || len(d.Fields) == 0 && d.Name != "plain" {
			t.Errorf("%s has no source or fields", d.Name)
		}
	}
	for _, n := range []string{"by_region", "company", "other", "plain"} {
		if !seen[n] {
			t.Errorf("%s is gone", n)
		}
	}
	if len(got.Datasets) != 4+len(plan.Variants) {
		t.Errorf("%d datasets", len(got.Datasets))
	}
	// again, and again: the same
	if dump(plan.Rewrite(shaped)) != dump(out) {
		t.Error("a second rewriting differs")
	}
}

// ── the values a click chose that are not there ──────────────────────────────

type fakeRows struct {
	rows  []map[string]any
	err   error
	asked []pyjson.Object
}

func (f *fakeRows) Rows(_ context.Context, payload pyjson.Object, _ bool) ([]map[string]any, error) {
	f.asked = append(f.asked, payload)
	return f.rows, f.err
}
func (f *fakeRows) PrepareDataset(context.Context, *perm.Checker, *semanticmodels.Model, string, string, semanticmodels.Question,
	reports.RowRulesGate) (*reports.ModelRead, error) {
	return nil, nil
}

func resolvedWith(name string) pyjson.Object {
	return pyjson.Object{{Key: name, Value: pyjson.Object{{Key: "semantic", Value: pyjson.Object{
		{Key: "asker", Value: pyjson.Object{{Key: "login", Value: "ann"}}},
		{Key: "question", Value: pyjson.Object{{Key: "attributes", Value: []any{"Regione", "Data ordine.year"}}, {Key: "measures", Value: []any{"Ricavi"}},
			{Key: "filters", Value: []any{pyjson.Object{{Key: "attribute", Value: "Regione"}, {Key: "op", Value: "!="}, {Key: "value", Value: "Mare"}}}},
			{Key: "sort", Value: []any{}}}}}}}}}
}

func TestAValueThatIsNotThereAnyMoreIsDroppedAndAClickWithNoneLeftCountsForNothing(t *testing.T) {
	def := parse(t, modelDashboard)
	rows := &fakeRows{rows: []map[string]any{{"Regione": "Nord"}, {"Regione": "Sud"}}}
	rs := &reports.Resolver{Models: rows}
	clicks := ModelClicks(def, []any{click("table", "Nord", "Atlantide", "Sud")})
	verifyClicks(context.Background(), rs, resolvedWith("by_region"), clicks)
	if got := dump(clicks[0].Filters()); clicks[0].Nothing || got != `[{"attribute":"Regione","op":"in","value":["Nord","Sud"]}]` {
		t.Errorf("a value that is gone: %v %s", clicks[0].Nothing, got)
	}
	// the question asked: the attribute of the click, no measure, no sort, the dataset's own filters and the click's
	q := pyjson.Obj(rows.asked[0].Value("question"))
	if dump(q.Value("attributes")) != `["Regione"]` || dump(q.Value("measures")) != `[]` ||
		!strings.Contains(dump(q.Value("filters")), `"op":"!="`) || !strings.Contains(dump(q.Value("filters")), `"Atlantide"`) {
		t.Errorf("the question: %s", dump(q))
	}
	if dump(pyjson.Obj(rows.asked[0].Value("asker"))) != `{"login":"ann"}` {
		t.Error("the question is not asked as the reader")
	}
	gone := ModelClicks(def, []any{click("table", "Atlantide")})
	verifyClicks(context.Background(), rs, resolvedWith("by_region"), gone)
	if !gone[0].Nothing || len(gone[0].Filters()) != 0 {
		t.Errorf("a click with no value left: %v", gone[0])
	}
	// the empty group is there when a row has it
	none := ModelClicks(def, []any{click("table", nil)})
	verifyClicks(context.Background(), rs, resolvedWith("by_region"), none)
	if !none[0].Nothing {
		t.Error("an empty group that is not there")
	}
	withNull := &fakeRows{rows: []map[string]any{{"Regione": nil}}}
	again := ModelClicks(def, []any{click("table", nil)})
	verifyClicks(context.Background(), &reports.Resolver{Models: withNull}, resolvedWith("by_region"), again)
	if again[0].Nothing {
		t.Error("an empty group that is there")
	}
}

func TestAModelThatCannotAnswerLeavesTheClickAsItCame(t *testing.T) {
	def := parse(t, modelDashboard)
	for name, f := range map[string]*fakeRows{"an error": {err: errors.New("down")}, "rows with no such column": {rows: []map[string]any{{"Ricavi": 10}}}} {
		clicks := ModelClicks(def, []any{click("table", "Nord")})
		verifyClicks(context.Background(), &reports.Resolver{Models: f}, resolvedWith("by_region"), clicks)
		if clicks[0].Nothing || len(clicks[0].Levels[0].Values) != 1 {
			t.Errorf("%s: %v", name, clicks[0])
		}
	}
	// with no model to ask nothing is checked
	clicks := ModelClicks(def, []any{click("table", "Nord")})
	verifyClicks(context.Background(), &reports.Resolver{}, resolvedWith("by_region"), clicks)
	if clicks[0].Nothing {
		t.Error("no model to ask")
	}
}

func TestEachLevelOfAClickIsCheckedOnTheRowsOfTheModel(t *testing.T) {
	def := parse(t, modelDashboard)
	rows := &fakeRows{rows: []map[string]any{{"Regione": "Nord", "Data ordine.year": float64(2024)}, {"Regione": "Sud", "Data ordine.year": float64(2024)}}}
	clicks := ModelClicks(def, []any{click("bars", []any{"Nord", "2024"}, []any{"Nord", "2030"}, []any{"Sud", "2024"}, []any{"Sud", "2030"})})
	verifyClicks(context.Background(), &reports.Resolver{Models: rows}, resolvedWith("by_region"), clicks)
	if got := dump(clicks[0].Filters()); got != `[{"attribute":"Regione","op":"in","value":["Nord","Sud"]},{"attribute":"Data ordine.year","op":"in","value":[2024]}]` {
		t.Errorf("%s", got)
	}
}

// ── what the engine is given ─────────────────────────────────────────────────

const goldenDashboard = `{"v":1,"locale":"en","parameters":[],
 "datasets":[
  {"name":"by_region","source":{"kind":"semantic_model","model_id":7,"attributes":["Regione","Data ordine.year"],"measures":["Ricavi"]},
   "fields":[{"name":"Regione","type":"string","model":{"role":"attribute"}},{"name":"Data ordine.year","type":"integer","model":{"role":"attribute"}},
             {"name":"Ricavi","type":"float","model":{"role":"measure","reagg":"sum"}}],"calculated":[]},
  {"name":"company","source":{"kind":"semantic_model","model_id":7,"measures":["Ricavi"]},
   "fields":[{"name":"Ricavi","type":"float","model":{"role":"measure","reagg":"sum"}}],"calculated":[]}],
 "tiles":[
  {"id":"bars","type":"chart","kind":"bar","dataset":"by_region","category":"[Regione]","split_by":"[Data ordine.year]","series":[{"value":"SUM([Ricavi])"}]},
  {"id":"kpi","type":"kpi","dataset":"company","value":"MAX([Ricavi])"},
  {"id":"table","type":"table","dataset":"by_region","groups":[{"by":"[Regione]"}],"columns":[{"value":"SUM([Ricavi])"}]}]}`

// TestTheDefinitionTheEngineIsGivenIsTheOneItIsTested(With) is the passage from the gateway to the engine: what the plan writes of a
// dashboard and its clicks is kept in backend/tests/fixtures, and backend/tests/test_dashboard_model_clicks.py loads it, reads each
// dataset it names and computes the tiles. UPDATE_GOLDEN=1 writes it again.
func TestTheDefinitionTheEngineIsGivenIsTheOneItIsTestedWith(t *testing.T) {
	def := parse(t, goldenDashboard)
	all := []any{click("bars", []any{"Italia", int64(2024)}), click("table", "Francia")}
	every := ModelClicks(def, all)
	plan := planModelClicks(def, every, every, resolvedOf("by_region", "company"), nil, false, all)
	variants := pyjson.Object{}
	for _, v := range plan.Variants {
		variants = variants.Set(v.Name, pyjson.Object{{Key: "of", Value: v.Of}, {Key: "filters", Value: v.Filters}})
	}
	got, err := pyjson.Dumps(pyjson.Object{{Key: "definition", Value: plan.Rewrite(AsReport(def))}, {Key: "clicks", Value: plan.Clicks},
		{Key: "variants", Value: variants}}, pyjson.Options{SortKeys: true})
	if err != nil {
		t.Fatal(err)
	}
	const path = "../../../backend/tests/fixtures/dashboard_model_click.json"
	if os.Getenv("UPDATE_GOLDEN") != "" {
		if err := os.WriteFile(path, []byte(got+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("the engine's fixtures are not here: %v", err)
	}
	if strings.TrimSpace(string(want)) != got {
		t.Errorf("the definition changed: run with UPDATE_GOLDEN=1 and read the Python test again\nwant %s\ngot  %s", want, got)
	}
}

// a total a tile reads by name from another dataset of the model (`MAX([m], "company")`, what «Add the total» writes) is narrowed by
// the click as the tile's own dataset is: it does not stay on the whole company while the rest shows the region clicked
func TestADatasetOfTheModelATileNamesIsFilteredByTheClickToo(t *testing.T) {
	def := parse(t, strings.Replace(modelDashboard, `"tiles":[`, `"tiles":[
  {"id":"total","type":"kpi","dataset":"by_region","value":"MAX([Ricavi], \"company\")"},
  {"id":"far","type":"kpi","dataset":"by_region","value":"MAX([Costi], \"other\")"},
  {"id":"grand","type":"table","dataset":"by_region","grand_total":true,"columns":[{"value":"[Ricavi]","total":"MAX([Ricavi], \"company\")"}]},`, 1))
	all := []any{click("bars", "Nord")}
	plan := planModelClicks(def, ModelClicks(def, all), ModelClicks(def, all), resolvedOf("by_region", "company", "other", "plain"), nil, false, all)
	company := plan.Renames["total"]["company"]
	if company == "" || company != plan.Renames["grand"]["company"] || company != plan.TileDataset["kpi"] {
		t.Fatalf("the total is read from %q, the table's from %q, the KPI of the company from %q", company, plan.Renames["grand"]["company"], plan.TileDataset["kpi"])
	}
	if plan.Renames["far"] != nil {
		t.Errorf("a dataset of another model is the click's no more than before: %v", plan.Renames["far"])
	}
	for _, v := range plan.Variants {
		if v.Name == company && (v.Of != "company" || dump(v.Filters) != `[{"attribute":"Regione","op":"in","value":["Nord"]}]`) {
			t.Errorf("the dataset of the total: %s of %s %s", v.Name, v.Of, dump(v.Filters))
		}
	}
	shaped := plan.Rewrite(AsReport(def))
	text := dump(shaped)
	if strings.Count(text, `MAX([Ricavi], \"`+company+`\")`) != 2 {
		t.Errorf("the tiles still read the company by its name: %s", text)
	}
	if !strings.Contains(text, `MAX([Costi], \"other\")`) {
		t.Errorf("a name of another model was rewritten: %s", text)
	}
	// a dashboard with no click is not rewritten, and no name is written in a text that is not a dataset's
	if again := (&ModelPlan{}).Rewrite(AsReport(def)); dump(again) != dump(AsReport(def)) {
		t.Error("a plan with no variants changes the dashboard")
	}
	// a text that is not the dataset an aggregate or a LOOKUP reads is what it was: a title, a label, a literal of a filter
	for _, same := range []string{`a "company" of 7`, `[Regione] = "company"`, `SUMIF([Regione] = "company", [Ricavi])`, `IF([Regione] = "company", 1, 0)`,
		`SUM([Ricavi]) & "company"`, `COUNT([a], "x", "company")`} {
		if got := renamedIn(same, map[string]string{"company": "x"}); got != same {
			t.Errorf("%s was rewritten: %v", same, got)
		}
	}
	// and the ones that are the dataset are, wherever they are written
	for from, to := range map[string]string{`MAX([a], "company")`: `MAX([a], "x")`, `ROUND(SUM([a], "company"), 2) & "company"`: `ROUND(SUM([a], "x"), 2) & "company"`,
		`LOOKUP([k], [k], [v], "company")`: `LOOKUP([k], [k], [v], "x")`, `SUMIF([a] = 1, [v], "company")`: `SUMIF([a] = 1, [v], "x")`, `COUNT("company")`: `COUNT("x")`} {
		if got := renamedIn(from, map[string]string{"company": "x"}); got != to {
			t.Errorf("%s became %v, want %s", from, got, to)
		}
	}
	// a call that names a dataset inside an argument of another that does, written as a longer name: neither moves the other
	long := map[string]string{"c": "__click_0123456789ab", "X": "__click_x", "Y": "__click_y"}
	for from, to := range map[string]string{
		`SUM(LOOKUP([k],[k],[v],"c"),"c")`:                  `SUM(LOOKUP([k],[k],[v],"__click_0123456789ab"),"__click_0123456789ab")`,
		`LOOKUP(LOOKUP([a],[a],[k],"X"),[k],[v],"Y")`:       `LOOKUP(LOOKUP([a],[a],[k],"__click_x"),[k],[v],"__click_y")`,
		`MAX(SUM([a], "c") + LOOKUP([k],[k],[v],"X"), "Y")`: `MAX(SUM([a], "__click_0123456789ab") + LOOKUP([k],[k],[v],"__click_x"), "__click_y")`} {
		if got := renamedIn(from, long); got != to {
			t.Errorf("%s became %v, want %s", from, got, to)
		}
	}
	// a tile whose title and filter say the dataset's name keeps them
	titled := parse(t, `{"id":"t","type":"kpi","title":"\"company\" at a glance","filter":"[Regione] = \"company\"","value":"MAX([Ricavi], \"company\")"}`)
	got := dump(renamedIn(titled, map[string]string{"company": "x"}))
	if !strings.Contains(got, `"title":"\"company\" at a glance"`) || !strings.Contains(got, `[Regione] = \"company\"`) || !strings.Contains(got, `MAX([Ricavi], \"x\")`) {
		t.Errorf("the tile as rewritten: %s", got)
	}
}
