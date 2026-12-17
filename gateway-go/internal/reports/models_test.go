package reports

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/reportdef"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/semanticmodels"
)

// The save of a dataset from a model (docs/specs/semantic-model-consumers.md, «Save-time checks»), with a model that
// answers what the test says: what is judged, what is written, what is kept.

type fakeModels struct {
	cols  []semanticmodels.Column
	err   error
	asked []pyjson.Object
}

func (f *fakeModels) Describe(_ context.Context, _ *perm.Checker, src pyjson.Object) ([]semanticmodels.Column, error) {
	f.asked = append(f.asked, src)
	return f.cols, f.err
}

func defOf(t *testing.T, text string) pyjson.Object {
	t.Helper()
	v, err := pyjson.Loads(text)
	if err != nil {
		t.Fatal(err)
	}
	return v.(pyjson.Object)
}

func fieldsJSON(t *testing.T, def pyjson.Object, i int) string {
	t.Helper()
	ds := list(get(def, "datasets"))[i].(pyjson.Object)
	b, err := json.Marshal(pyjson.Object{{Key: "fields", Value: get(ds, "fields")}})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const modelDef = `{"v": 1, "datasets": [{"name": "rev", "source": {"kind": "semantic_model", "model_id": 12,
	"attributes": ["Regione"], "measures": ["Ricavi", "Margine %"],
	"filters": [{"attribute": "Regione", "op": "in", "value": []}, {"attribute": "Regione", "op": "is_null"},
		{"attribute": "Regione", "op": "=", "value": "Nord"}]},
	"fields": [{"name": "client", "type": "string"}]}]}`

var modelCols = []semanticmodels.Column{
	{Name: "Regione", Kind: "text", Role: "attribute", Many: true},
	{Name: "Ricavi", Kind: "float", Role: "measure", Reagg: "sum"},
	{Name: "Margine %", Kind: "float", Role: "measure"},
}

func TestTheFieldsOfAModelDatasetAreWrittenFromWhatTheModelSaysAndNotFromTheClient(t *testing.T) {
	f := &fakeModels{cols: modelCols}
	def := defOf(t, modelDef)
	if err := CheckModels(context.Background(), f, nil, def, nil); err != nil {
		t.Fatal(err)
	}
	want := `{"fields":[` +
		`{"name":"Regione","type":"string","model":{"role":"attribute","many":true}},` +
		`{"name":"Ricavi","type":"float","model":{"role":"measure","reagg":"sum"}},` +
		`{"name":"Margine %","type":"float","model":{"role":"measure","reagg":null}}]}`
	if got := fieldsJSON(t, def, 0); got != want {
		t.Fatalf("fields\n%s\nwant\n%s", got, want)
	}
	// and what was written is a dataset the definition's own check accepts
	if _, err := reportdef.Dataset(list(get(def, "datasets"))[0], 0, map[string]bool{}, nil); err != nil {
		t.Fatalf("the dataset written is refused: %v", err)
	}
}

func TestTheFormatTheModelDeclaresIsWrittenInTheFieldsAndOnlyWhenItDeclaresOne(t *testing.T) {
	f := &fakeModels{cols: []semanticmodels.Column{
		{Name: "Regione", Kind: "text", Role: "attribute"},
		{Name: "Ricavi", Kind: "float", Role: "measure", Reagg: "sum", Format: "#,##0.00 €", ReportFormat: "#,##0.00 €"},
		{Name: "Lungo", Kind: "float", Role: "measure", Reagg: "sum", Format: strings.Repeat("0", 70)},
		{Name: "Strano", Kind: "float", Role: "measure", Reagg: "sum", Format: "abc"},
		{Name: "Ordini", Kind: "int", Role: "measure", Reagg: "sum"},
	}}
	def := defOf(t, modelDef)
	if err := CheckModels(context.Background(), f, nil, def, nil); err != nil {
		t.Fatal(err)
	}
	want := `{"fields":[` +
		`{"name":"Regione","type":"string","model":{"role":"attribute"}},` +
		`{"name":"Ricavi","type":"float","model":{"role":"measure","reagg":"sum","format":"#,##0.00 €"}},` +
		`{"name":"Lungo","type":"float","model":{"role":"measure","reagg":"sum"}},` +
		`{"name":"Strano","type":"float","model":{"role":"measure","reagg":"sum"}},` +
		`{"name":"Ordini","type":"integer","model":{"role":"measure","reagg":"sum"}}]}`
	if got := fieldsJSON(t, def, 0); got != want {
		t.Fatalf("fields\n%s\nwant\n%s", got, want)
	}
	if _, err := reportdef.Dataset(list(get(def, "datasets"))[0], 0, map[string]bool{}, nil); err != nil {
		t.Fatalf("the dataset written is refused: %v", err)
	}
}

func TestAFilterWithNoValueIsDroppedAtTheSave(t *testing.T) {
	f := &fakeModels{cols: modelCols}
	def := defOf(t, modelDef)
	if err := CheckModels(context.Background(), f, nil, def, nil); err != nil {
		t.Fatal(err)
	}
	ds := list(get(def, "datasets"))[0].(pyjson.Object)
	b, _ := json.Marshal(get(obj(get(ds, "source")), "filters"))
	if want := `[{"attribute":"Regione","op":"is_null"},{"attribute":"Regione","op":"=","value":"Nord"}]`; string(b) != want {
		t.Fatalf("filters %s, want %s", b, want)
	}
	// the model is asked with the source as it will be kept
	if n := len(list(get(f.asked[0], "filters"))); n != 2 {
		t.Errorf("the model was asked with %d filters", n)
	}
	// all of them blank: the key goes
	def = defOf(t, `{"datasets": [{"name": "a", "source": {"kind": "semantic_model", "model_id": 1, "measures": ["Ricavi"],
		"filters": [{"attribute": "Regione", "op": "=", "value": ""}]}}]}`)
	if err := CheckModels(context.Background(), f, nil, def, nil); err != nil {
		t.Fatal(err)
	}
	if _, has := obj(get(list(get(def, "datasets"))[0].(pyjson.Object), "source")).Get("filters"); has {
		t.Error("a source with only blank filters keeps its key")
	}
}

func problemText(t *testing.T, err error) (string, string) {
	t.Helper()
	p, ok := reportdef.AsProblem(err)
	if !ok {
		t.Fatalf("not a problem of the definition: %#v", err)
	}
	return p.Message, p.Where
}

func TestWhatTheModelRefusesIsAProblemOfTheSourceOfAChangedDataset(t *testing.T) {
	for _, c := range []struct {
		name string
		err  error
		want string
	}{
		{"not published", &Refusal{Status: 422, Detail: "the model is not published yet"}, "The dataset «rev»: the model is not published yet"},
		{"a name that is gone", &Refusal{Status: 422, Detail: "the model «Sales»: the model has no measure «Ricavo» (the closest is «Ricavi»)"},
			"(the closest is «Ricavi»)"},
		{"no VIEW", &Unreadable{Message: "a semantic model (12) that does not exist or that you cannot read"},
			"The dataset «rev»: a semantic model (12) that does not exist or that you cannot read"},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := CheckModels(context.Background(), &fakeModels{err: c.err}, nil, defOf(t, modelDef), nil)
			msg, where := problemText(t, err)
			if !strings.Contains(msg, c.want) || where != "datasets[0].source" {
				t.Fatalf("%q at %q", msg, where)
			}
		})
	}
	// an error that is not a refusal is the gateway's, not a problem of the person's definition
	boom := errors.New("the database is down")
	if err := CheckModels(context.Background(), &fakeModels{err: boom}, nil, defOf(t, modelDef), nil); !errors.Is(err, boom) {
		t.Errorf("%v", err)
	}
	// a place for the dataset that is not the first
	two := defOf(t, `{"datasets": [{"name": "s", "source": {"kind": "sql", "sql": "select 1"}},
		{"name": "m", "source": {"kind": "semantic_model", "model_id": 3, "measures": ["R"]}}]}`)
	_, where := problemText(t, CheckModels(context.Background(), &fakeModels{err: &Refusal{Status: 422, Detail: "x"}}, nil, two, nil))
	if where != "datasets[1].source" {
		t.Errorf("where: %q", where)
	}
}

func TestADatasetWhoseSourceDidNotChangeIsNotJudgedAgainButItsFieldsAreKept(t *testing.T) {
	current := defOf(t, `{"datasets": [{"name": "rev", "source": {"kind": "semantic_model", "model_id": 12, "attributes": ["Regione"],
		"measures": ["Ricavi", "Margine %"], "filters": [{"attribute": "Regione", "op": "is_null"}, {"attribute": "Regione", "op": "=", "value": "Nord"}]},
		"fields": [{"name": "Regione", "type": "string", "model": {"role": "attribute"}}]}]}`)
	// the model cannot say its columns now (a name was renamed since): the saved copy stays, and no problem is made of it
	f := &fakeModels{err: &Refusal{Status: 422, Detail: "the model has no measure «Ricavi»"}}
	def := defOf(t, modelDef)
	if err := CheckModels(context.Background(), f, nil, def, current); err != nil {
		t.Fatalf("an old source is judged again: %v", err)
	}
	if got, want := fieldsJSON(t, def, 0), `{"fields":[{"name":"Regione","type":"string","model":{"role":"attribute"}}]}`; got != want {
		t.Errorf("fields %s, want the saved ones %s", got, want)
	}
	// the model says its columns: they are written again, at every save
	f = &fakeModels{cols: modelCols}
	def = defOf(t, modelDef)
	if err := CheckModels(context.Background(), f, nil, def, current); err != nil || !strings.Contains(fieldsJSON(t, def, 0), "Margine %") {
		t.Fatalf("%v %s", err, fieldsJSON(t, def, 0))
	}
	// a source that changed is judged
	changed := defOf(t, strings.Replace(modelDef, `"model_id": 12`, `"model_id": 13`, 1))
	if err := CheckModels(context.Background(), &fakeModels{err: &Refusal{Status: 422, Detail: "x"}}, nil, changed, current); err == nil {
		t.Error("a new source was not judged")
	}
	// and so is one that is new
	if err := CheckModels(context.Background(), &fakeModels{err: &Refusal{Status: 422, Detail: "x"}}, nil, def, defOf(t, `{"datasets": []}`)); err == nil {
		t.Error("a dataset that was not there was not judged")
	}
}

func TestADefinitionWithNoModelDatasetNeverAsksTheModels(t *testing.T) {
	f := &fakeModels{err: errors.New("never")}
	def := defOf(t, `{"datasets": [{"name": "a", "source": {"kind": "datasource", "datasource_id": 1}}, {"name": "b", "source": {"kind": "sql", "sql": "select 1"}}]}`)
	if err := CheckModels(context.Background(), f, nil, def, nil); err != nil || len(f.asked) != 0 {
		t.Fatalf("%v %d", err, len(f.asked))
	}
	// and a definition with one, where no reader of models is given, is a refusal said in words
	err := CheckModels(context.Background(), nil, nil, defOf(t, modelDef), nil)
	if msg, _ := problemText(t, err); !strings.Contains(msg, "semantic models are a work in progress, switched off") {
		t.Errorf("%v", err)
	}
}

func TestAModelIsWhatAReportOrADashboardReadsByItsID(t *testing.T) {
	if got := PointsTo["semantic_model"]; got != [2]string{"semantic_model", "model_id"} {
		t.Fatalf("PointsTo: %v", got)
	}
	def := `{"datasets": [{"name": "a", "source": {"kind": "semantic_model", "model_id": 12, "measures": ["R"]}},
		{"name": "b", "source": {"kind": "datasource", "datasource_id": 12}}]}`
	if !names(def, "semantic_model", "model_id", 12) || names(def, "semantic_model", "model_id", 13) || names(def, "semantic_model", "model_id", 1) {
		t.Error("the model is found by its id and by nothing else")
	}
	if names(strings.Replace(def, `"semantic_model"`, `"datasource"`, 1), "semantic_model", "model_id", 12) {
		t.Error("a datasource of the same number is not the model")
	}
}
