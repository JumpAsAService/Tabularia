package semanticmodels

import (
	"strings"
	"testing"
)

func datasetModel() *Definition {
	return &Definition{
		Attributes: []Attribute{{Name: "Regione", Table: "geo", Column: "region"}, {Name: "Data ordine", Table: "sales", Column: "d", Dates: true}},
		Measures:   []Measure{{Name: "Ricavi", Expression: "SUM([sales.amount])"}, {Name: "Margine %", Expression: "1"}},
	}
}

func TestADatasetsNamesAreCheckedAgainstThePublishedModel(t *testing.T) {
	d := datasetModel()
	for _, c := range []struct {
		name string
		q    DatasetQuestion
		want string // "" is fine, otherwise what the sentence holds
	}{
		{"all there", DatasetQuestion{Attributes: []string{"Regione", "Data ordine.year"}, Measures: []string{"Ricavi", "Margine %"},
			Filters: []string{"Regione", "Data ordine.month"}, Sort: []string{"Ricavi", "Regione"}}, ""},
		{"an attribute that is gone, with the closest", DatasetQuestion{Attributes: []string{"Regon"}},
			"the model has no attribute «Regon» (the closest is «Regione»)"},
		{"a measure that is gone, with the closest, case ignored", DatasetQuestion{Measures: []string{"ricavo"}},
			"the model has no measure «ricavo» (the closest is «Ricavi»)"},
		{"a date level that is gone, with the closest", DatasetQuestion{Attributes: []string{"Data ordine.yeer"}},
			"the model has no attribute «Data ordine.yeer» (the closest is «Data ordine.year»)"},
		{"a level of an attribute with no dates", DatasetQuestion{Attributes: []string{"Regione.year"}},
			"the attribute «Regione» has no date levels"},
		{"nothing near", DatasetQuestion{Measures: []string{"zzzzzz"}}, "the model has no measure «zzzzzz»"},
		{"a measure where an attribute goes", DatasetQuestion{Attributes: []string{"Ricavi"}}, "«Ricavi» is a measure of the model, not an attribute"},
		{"an attribute where a measure goes", DatasetQuestion{Measures: []string{"Regione"}}, "«Regione» is an attribute of the model, not a measure"},
		{"a name twice", DatasetQuestion{Attributes: []string{"Regione", "Regione"}}, "it names «Regione» twice"},
		{"a filter on a measure", DatasetQuestion{Attributes: []string{"Regione"}, Filters: []string{"Ricavi"}},
			"a filter: «Ricavi» is a measure of the model, not an attribute"},
		{"a filter on a name that is gone", DatasetQuestion{Attributes: []string{"Regione"}, Filters: []string{"Regionn"}},
			"a filter: the model has no attribute «Regionn» (the closest is «Regione»)"},
		{"a sort by what it does not ask", DatasetQuestion{Attributes: []string{"Regione"}, Sort: []string{"Ricavi"}},
			"it sorts by «Ricavi», which it does not ask"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := d.CheckDataset(c.q)
			if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
				t.Fatalf("%q, want it to hold %q", got, c.want)
			}
		})
	}
}

func TestTheClosestNameIsOnlyOneThatMightBeMeant(t *testing.T) {
	known := []string{"Ricavi", "Margine %", "Clienti"}
	for name, want := range map[string]string{"Ricavo": "Ricavi", "clienti": "Clienti", "Margine": "Margine %", "Totale": "", "": ""} {
		if got := Closest(name, known); got != want {
			t.Errorf("Closest(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestTheEnginesDescribeIsReadAndItsKindsAreTheReportsTypes(t *testing.T) {
	got, err := ParseDescribed([]byte(`{"columns": [
		{"name": "Regione", "kind": "text", "format": "", "role": "attribute", "reagg": null, "many": true},
		{"name": "Ricavi", "kind": "float", "format": "#,##0", "role": "measure", "reagg": "sum", "many": false},
		{"name": "Clienti", "kind": "int", "format": null, "role": "measure", "reagg": null, "many": false}], "warnings": []}`))
	if err != nil || len(got.Columns) != 3 {
		t.Fatalf("%v %+v", err, got)
	}
	if c := got.Columns[0]; c.Role != "attribute" || !c.Many || c.Reagg != "" {
		t.Errorf("the attribute: %+v", c)
	}
	if c := got.Columns[1]; c.Reagg != "sum" || c.Format != "#,##0" {
		t.Errorf("the additive measure: %+v", c)
	}
	if c := got.Columns[2]; c.Reagg != "" || c.Format != "" {
		t.Errorf("the one that is never re-aggregated: %+v", c)
	}
	for _, bad := range []string{`{"columns": [{"name": "", "role": "measure"}]}`, `{"columns": [{"name": "x", "role": "other"}]}`, `nope`} {
		if _, err := ParseDescribed([]byte(bad)); err == nil {
			t.Errorf("%s was read", bad)
		}
	}
	for kind, want := range map[string]string{"text": "string", "int": "integer", "float": "float", "bool": "boolean", "date": "date",
		"datetime": "datetime", "": "other", "number": "other"} {
		if got := FieldType(kind); got != want {
			t.Errorf("FieldType(%q) = %q, want %q", kind, got, want)
		}
	}
}

func TestTheEnginesReportFormatIsKeptApartFromTheModelsOwn(t *testing.T) {
	d, err := ParseDescribed([]byte(`{"columns":[
		{"name":"A","kind":"float","format":"#,##0.00 €","report_format":"#,##0.00 €","role":"measure","reagg":"sum"},
		{"name":"B","kind":"float","format":"abc","report_format":null,"role":"measure","reagg":"sum"},
		{"name":"C","kind":"float","format":"0","role":"measure","reagg":"sum"}],"warnings":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	got := []string{d.Columns[0].ReportFormat, d.Columns[1].ReportFormat, d.Columns[2].ReportFormat, d.Columns[1].Format}
	want := []string{"#,##0.00 €", "", "", "abc"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("column %d: %q, want %q", i, got[i], want[i])
		}
	}
}
