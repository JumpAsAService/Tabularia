package reportdef

import (
	"strings"
	"testing"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
)

// A dataset that reads a semantic model (docs/specs/semantic-model-consumers.md, «The dataset from a model»): the shape of
// its source and of the `model` of its fields.

func modelDataset(t *testing.T, text string) error {
	t.Helper()
	v, err := pyjson.Loads(text)
	if err != nil {
		t.Fatal(err)
	}
	params := map[string]pyjson.Object{"region": {{Key: "name", Value: "region"}, {Key: "multi", Value: true}},
		"year": {{Key: "name", Value: "year"}}}
	_, err = Dataset(v, 0, map[string]bool{}, params)
	return err
}

func TestTheSourceOfAModelDataset(t *testing.T) {
	const head = `{"name": "d", "source": {"kind": "semantic_model", `
	for _, c := range []struct {
		name, source, want string // want "" is a source that is accepted
	}{
		{"the spec's own", `"model_id": 12, "attributes": ["Regione", "Data ordine.year"], "measures": ["Ricavi"],
			"filters": [{"attribute": "Regione", "op": "in", "value": "{region}"},
				{"attribute": "Data ordine.year", "op": "between", "value": [2024, 2026]},
				{"attribute": "Regione", "op": "is_null"},
				{"attribute": "Regione", "op": "=", "value": "{year}"},
				{"attribute": "Data ordine", "op": ">=", "value": "{today-30}"},
				{"attribute": "Regione", "op": "not_in", "value": ["a", "b"]}],
			"sort": [{"by": "Data ordine.year", "direction": "asc"}, {"by": "Ricavi"}]`, ""},
		{"only measures", `"model_id": 1, "measures": ["Ricavi"]`, ""},
		{"a filter left blank", `"model_id": 1, "measures": ["Ricavi"], "filters": [{"attribute": "Regione", "op": "in", "value": []},
			{"attribute": "Regione", "op": "=", "value": null}, {"attribute": "Regione", "op": "="}]`, ""},
		{"no model", `"measures": ["Ricavi"]`, "«model_id» is missing"},
		{"a model that is no number", `"model_id": "12", "measures": ["Ricavi"]`, "semantic model is a number"},
		{"asks nothing", `"model_id": 1, "attributes": [], "measures": []`, "asks its model for nothing"},
		{"no names at all", `"model_id": 1`, "asks its model for nothing"},
		{"names that are not a list", `"model_id": 1, "measures": "Ricavi"`, "measures are a list"},
		{"a name that is empty", `"model_id": 1, "measures": [" "]`, "cannot be empty"},
		{"a name that is long", `"model_id": 1, "measures": ["` + strings.Repeat("x", 301) + `"]`, "at most 300 characters"},
		{"a limit of its own", `"model_id": 1, "measures": ["Ricavi"], "limit": 10`, "unknown key «limit»"},
		{"columns of a matrix", `"model_id": 1, "measures": ["Ricavi"], "columns": ["Regione"]`, "unknown key «columns»"},
		{"a version", `"model_id": 1, "measures": ["Ricavi"], "version": 3`, "unknown key «version»"},
		{"an operator of the datasets", `"model_id": 1, "measures": ["Ricavi"], "filters": [{"attribute": "Regione", "op": "contains", "value": "a"}]`,
			"filter operator is one of"},
		{"a parameter the definition has not", `"model_id": 1, "measures": ["Ricavi"], "filters": [{"attribute": "Regione", "op": "=", "value": "{nowhere}"}]`,
			"has no parameter «nowhere»"},
		{"a list parameter for an order", `"model_id": 1, "measures": ["Ricavi"], "filters": [{"attribute": "Regione", "op": "<", "value": "{region}"}]`,
			"holds a list"},
		{"between of three", `"model_id": 1, "measures": ["Ricavi"], "filters": [{"attribute": "Regione", "op": "between", "value": [1, 2, 3]}]`,
			"between takes two values"},
		{"between of a parameter", `"model_id": 1, "measures": ["Ricavi"], "filters": [{"attribute": "Regione", "op": "between", "value": "{year}"}]`,
			"between takes two values"},
		{"in of a value", `"model_id": 1, "measures": ["Ricavi"], "filters": [{"attribute": "Regione", "op": "in", "value": "a"}]`,
			"takes a list of at most"},
		{"a list where one value goes", `"model_id": 1, "measures": ["Ricavi"], "filters": [{"attribute": "Regione", "op": "=", "value": ["a", "b"]}]`,
			"takes one value"},
		{"a value for is_null", `"model_id": 1, "measures": ["Ricavi"], "filters": [{"attribute": "Regione", "op": "is_null", "value": "a"}]`,
			"is_null takes no value"},
		{"a filter of the datasets' shape", `"model_id": 1, "measures": ["Ricavi"], "filters": [{"column": "Regione", "op": "=", "value": "a"}]`,
			"unknown key «column»"},
		{"a sort that goes nowhere", `"model_id": 1, "measures": ["Ricavi"], "sort": [{"by": "Ricavi", "direction": "up"}]`, "sort direction is one of"},
		{"a nested value", `"model_id": 1, "measures": ["Ricavi"], "filters": [{"attribute": "Regione", "op": "in", "value": [["a"]]}]`,
			"takes simple values"},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := modelDataset(t, head+c.source+`}}`)
			if c.want == "" {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				return
			}
			p, ok := AsProblem(err)
			if !ok || !strings.Contains(p.Message, c.want) || !strings.HasPrefix(p.Where, "datasets[0].source") {
				t.Fatalf("%v (%v), want a problem of the source holding %q", err, p, c.want)
			}
		})
	}
}

func TestTheFieldsOfAModelDatasetSayWhatEachColumnIs(t *testing.T) {
	const head = `{"name": "d", "source": {"kind": "semantic_model", "model_id": 1, "measures": ["Ricavi"]}, "fields": [`
	for _, c := range []struct{ name, fields, want string }{
		{"the spec's", `{"name": "Regione", "type": "string", "model": {"role": "attribute", "many": true}},
			{"name": "Ricavi", "type": "float", "model": {"role": "measure", "reagg": "sum"}},
			{"name": "Margine %", "type": "float", "model": {"role": "measure", "reagg": null}}`, ""},
		{"a field with no model", `{"name": "Ricavi", "type": "float"}`, ""},
		{"a role that is not one", `{"name": "Ricavi", "model": {"role": "kpi"}}`, "role is one of"},
		{"a format", `{"name": "Ricavi", "type": "float", "model": {"role": "measure", "reagg": "sum", "format": "#,##0.00 €"}}`, ""},
		{"a format that is no text", `{"name": "Ricavi", "model": {"role": "measure", "format": 3}}`, "format is a text"},
		{"no role", `{"name": "Ricavi", "model": {"reagg": "sum"}}`, "«role» is missing"},
		{"a roll-up of an average", `{"name": "Ricavi", "model": {"role": "measure", "reagg": "avg"}}`, "roll-up is one of"},
		{"many that is no bool", `{"name": "R", "model": {"role": "attribute", "many": "yes"}}`, "«many» is true or false"},
		{"another key", `{"name": "R", "model": {"role": "attribute", "colour": "x"}}`, "unknown key «colour»"},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := modelDataset(t, head+c.fields+`]}`)
			if c.want == "" && err != nil {
				t.Fatalf("refused: %v", err)
			}
			if c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
				t.Fatalf("%v, want %q", err, c.want)
			}
		})
	}
}

func TestModelEmptyIsNoValueAtAll(t *testing.T) {
	for _, c := range []struct {
		v    any
		want bool
	}{{nil, true}, {"", true}, {"  ", true}, {[]any{}, true}, {"a", false}, {int64(0), false}, {false, false}, {[]any{"a"}, false}} {
		if got := ModelEmpty(c.v); got != c.want {
			t.Errorf("ModelEmpty(%#v) = %v", c.v, got)
		}
	}
}
