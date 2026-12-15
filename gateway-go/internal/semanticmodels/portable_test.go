package semanticmodels

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// A model as a file (docs/specs/semantic-model-git.md): the four places that hold an id, what the
// model reads from each datasource, the file's own bytes and what is read back.

func decoded(t *testing.T, raw string) map[string]any {
	t.Helper()
	def, err := DecodeDefinition([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return def
}

func TestEveryPlaceThatHoldsAnIDIsFound(t *testing.T) {
	def := decoded(t, string(edited(t, func(m map[string]any) {
		m["diagram"] = map[string]any{"loose": []any{map[string]any{"alias": "extra", "datasource_id": 55}}}
	})))
	got := map[string]string{}
	for _, s := range Sites(def) {
		got[s.Path] = s.Ref() + "/" + s.Role
	}
	want := map[string]string{
		"facts.datasource_id":                    "datasource:41/",
		"tables[0].datasource_id":                "datasource:12/",
		"tables[1].datasource_id":                "datasource:13/",
		"tables[2].datasource_id":                "datasource:9/",
		"diagram.loose[0].datasource_id":         "datasource:55/",
		"row_rules[0].permissions.datasource_id": "datasource:77/row_rule_permissions",
		"materialized.project_id":                "folder:4/materialized",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("sites:\n got %v\nwant %v", got, want)
	}
}

func TestATableInTwoRolesIsOneReferenceAndPermissionsAreStrict(t *testing.T) {
	def := decoded(t, string(edited(t, func(m map[string]any) {
		// the customers table again, as the buyer; and the permissions table also a dimension
		tables := list(m, "tables")
		tables = append(tables, map[string]any{"alias": "buyer", "datasource_id": 12,
			"join": map[string]any{"from": "sales", "on": []any{[]any{"buyer_id", "id"}}}},
			map[string]any{"alias": "perm", "datasource_id": 77,
				"join": map[string]any{"from": "sales", "on": []any{[]any{"x", "y"}}}})
		m["tables"] = tables
	})))
	refs := References(Sites(def))
	byRef := map[string]*RefOf{}
	for _, r := range refs {
		byRef[r.Ref] = r
	}
	if len(refs) != 6 || len(byRef["datasource:12"].Sites) != 2 {
		t.Fatalf("%d references; datasource:12 has %d sites", len(refs), len(byRef["datasource:12"].Sites))
	}
	if r := byRef["datasource:77"]; r.Role != RolePermissions || !r.Strict() || len(r.Sites) != 2 {
		t.Fatalf("a datasource that is also read as permissions is strict: %+v", r)
	}
	if byRef["datasource:12"].Strict() || byRef["folder:4"].Role != RoleMaterialized {
		t.Fatal("the others are not strict")
	}
	// setting a site rewrites the model's JSON in place
	for _, s := range byRef["datasource:12"].Sites {
		s.Set(901)
	}
	out, _ := json.Marshal(def)
	if strings.Count(string(out), `"datasource_id":901`) != 2 || strings.Contains(string(out), `"datasource_id":12`) {
		t.Fatalf("%s", out)
	}
}

func TestWhatTheModelReadsFromEachDatasource(t *testing.T) {
	def := decoded(t, valid)
	got := Uses(def)
	// the join's «from» side is the facts' column, the other the table's own; the formulas, the attributes and
	// the permissions' two columns count too
	want := map[int64][]string{
		41: {"amount", "cost", "customer_id", "order_date"},
		12: {"age", "id", "name", "region_code"},
		13: {"code", "name"},
		9:  {"day"},
		77: {"regione", "utente"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("uses:\n got %v\nwant %v", got, want)
	}
}

func TestAFileIsTheSameBytesWhenItIsMadeTwiceAndKeepsTheOrderOfLists(t *testing.T) {
	make := func() []byte {
		def := decoded(t, valid)
		f := &File{Format: FileFormat, FormatVersion: FileVersion, ExportedFrom: map[string]string{"model_id": "17", "app_version": "1.5.3"},
			Model:      FileModel{Name: "Vendite", Description: "a < b & c", Definition: def},
			References: []FileRef{{Ref: "datasource:41", Kind: "datasource", Uses: []string{"amount"}}}}
		out, err := f.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	a, b := make(), make()
	if !bytes.Equal(a, b) {
		t.Fatal("two files of the same model differ")
	}
	text := string(a)
	// keys sorted inside the definition, a formula as it was written, the list of levels in order
	if strings.Index(text, `"aggregates"`) >= 0 || strings.Index(text, `"attributes"`) > strings.Index(text, `"facts"`) ||
		!strings.Contains(text, `IF([customer.age] < 30`) || !strings.Contains(text, "a < b & c") || !strings.HasSuffix(text, "}\n") {
		t.Fatalf("the file:\n%s", text)
	}
	if strings.Index(text, `"Data ordine.year"`) > strings.Index(text, `"Data ordine.quarter"`) {
		t.Fatal("the levels of a hierarchy are in the author's order")
	}
	if strings.Contains(text, "exported_at") || strings.Contains(text, "time") {
		t.Fatal("a time in the file")
	}
}

func TestAFileIsReadBackAndWhatIsNotAModelsIsRefused(t *testing.T) {
	good := `{"format": "tabularia.semantic-model", "format_version": 1, "exported_from": {"installation": "x", "model_id": "3"},
		"model": {"name": " Vendite ", "description": "d", "definition": ` + valid + `, "tests": [{"unknown": true}]},
		"references": [{"ref": "datasource:41", "kind": "datasource", "id": 41, "name": "orders", "folder": ["A", "B"], "uses": ["amount"]}]}`
	p, err := Parse([]byte(good))
	if err != nil || p.Name != "Vendite" || p.Description != "d" || p.ExportedFrom["installation"] != "x" ||
		p.References["datasource:41"].Folder[1] != "B" || p.Definition["mode"] != "materialized" {
		t.Fatalf("%+v %v", p, err)
	}
	for text, want := range map[string]string{
		`not json`: "not a Tabularia semantic model", `[]`: "not a Tabularia semantic model",
		`{"format": "tabularia.flow", "format_version": 1}`:                                   "not a Tabularia semantic model",
		`{"format": "tabularia.semantic-model", "format_version": 2, "model": {}}`:            "later format (2)",
		`{"format": "tabularia.semantic-model", "format_version": 0, "model": {}}`:            "later format (0)",
		`{"format": "tabularia.semantic-model", "format_version": 1}`:                         "holds no model",
		`{"format": "tabularia.semantic-model", "format_version": 1, "model": {"name": "x"}}`: "no definition",
	} {
		if _, err := Parse([]byte(text)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want «%s»", text, err, want)
		}
	}
}
