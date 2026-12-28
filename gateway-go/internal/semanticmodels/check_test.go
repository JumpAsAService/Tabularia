package semanticmodels

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// The shape of a model (docs/specs/semantic-models.md, «The model»): the valid ones, and each
// way a model can be wrong, said at the element it is wrong in.

// valid is the spec's own example.
const valid = `{
  "format": 1,
  "facts": {"alias": "sales", "datasource_id": 41},
  "tables": [
    {"alias": "customer", "datasource_id": 12, "join": {"from": "sales", "on": [["customer_id", "id"]]}},
    {"alias": "region", "datasource_id": 13, "join": {"from": "customer", "on": [["region_code", "code"]]}},
    {"alias": "calendar", "datasource_id": 9, "join": {"from": "sales", "on": [["order_date", "day"]]}}
  ],
  "attributes": [
    {"name": "Cliente", "table": "customer", "column": "name"},
    {"name": "Regione", "table": "region", "column": "name"},
    {"name": "Fascia", "table": "customer", "expression": "IF([customer.age] < 30, \"Giovani\", \"Adulti\")"},
    {"name": "Data ordine", "table": "sales", "column": "order_date", "dates": true}
  ],
  "hierarchies": [
    {"name": "Geografia", "levels": ["Regione", "Cliente"]},
    {"name": "Calendario", "levels": ["Data ordine.year", "Data ordine.quarter", "Data ordine.month"]}
  ],
  "measures": [
    {"name": "Ricavi", "expression": "SUM([sales.amount])", "format": "#,##0.00 €"},
    {"name": "Costi", "expression": "SUM([sales.cost])", "certified": true},
    {"name": "Margine %", "expression": "ROUND(100 * ([Ricavi] - [Costi]) / [Ricavi], 1)", "hidden": false},
    {"name": "Clienti", "expression": "COUNTDISTINCT([sales.customer_id])", "description": "How many"}
  ],
  "mode": "materialized",
  "materialized": {"name": "Vendite — modello", "project_id": 4},
  "row_rules": [{"attribute": "Regione", "permissions": {"datasource_id": 77, "who": "utente", "value": "regione"}}]
}`

// edited is `valid` with one change made on the decoded JSON.
func edited(t *testing.T, change func(m map[string]any)) []byte {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(valid), &m); err != nil {
		t.Fatal(err)
	}
	change(m)
	out, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func list(m map[string]any, key string) []any      { return m[key].([]any) }
func obj(v any) map[string]any                     { return v.(map[string]any) }
func table(m map[string]any, i int) map[string]any { return obj(list(m, "tables")[i]) }

func TestAnAggregateIsReadAndKeepsItsGrainInOrder(t *testing.T) {
	def, problems := Check(edited(t, func(m map[string]any) {
		m["aggregates"] = []any{map[string]any{"name": "per regione", "grain": []any{"Regione", "Data ordine.year"}},
			map[string]any{"name": "per cliente", "grain": []any{"Cliente"}}}
	}), true)
	if len(problems) > 0 {
		t.Fatalf("problems: %v", problems)
	}
	if len(def.Aggregates) != 2 || def.Aggregates[0].Name != "per regione" || strings.Join(def.Aggregates[0].Grain, "|") != "Regione|Data ordine.year" {
		t.Errorf("read wrong: %+v", def.Aggregates)
	}
	if d, _ := Check([]byte(valid), true); d.Aggregates == nil || len(d.Aggregates) != 0 {
		t.Errorf("a model with none has an empty list: %+v", d.Aggregates)
	}
}

func TestAggregatesOfALiveDraftAreKeptAndOnlyAPublicationRefusesThem(t *testing.T) {
	live := edited(t, func(m map[string]any) {
		m["mode"] = "live"
		delete(m, "materialized")
		delete(m, "row_rules")
		m["aggregates"] = []any{map[string]any{"name": "a", "grain": []any{"Regione"}}}
	})
	if _, problems := Check(live, false); len(problems) > 0 {
		t.Errorf("a draft may be switched to live and back without losing its aggregates: %v", problems)
	}
	if _, problems := Check(live, true); len(problems) == 0 {
		t.Error("a published live model with aggregates has nothing to write them")
	}
}

func TestTheSpecsOwnModelIsValid(t *testing.T) {
	def, problems := Check([]byte(valid), true)
	if len(problems) > 0 {
		t.Fatalf("problems: %v", problems)
	}
	if def.Facts.Alias != "sales" || len(def.Tables) != 3 || len(def.Attributes) != 4 || len(def.Measures) != 4 ||
		def.Mode != ModeMaterialized || def.Materialized.ProjectID != 4 || def.RowRules[0].Permissions.DatasourceID != 77 {
		t.Errorf("read wrong: %+v", def)
	}
	if got := def.Datasources(); len(got) != 5 {
		t.Errorf("the datasources named: %v", got)
	}
}

func TestAModelNamesItsEngineOrLeavesItToTheInstallation(t *testing.T) {
	for _, c := range []struct {
		engine any
		want   string
	}{{nil, ""}, {"duckdb", "duckdb"}, {"clickhouse", "clickhouse"}, {"bigquery", "bigquery"}} {
		def, problems := Check(edited(t, func(m map[string]any) { m["engine"] = c.engine }), true)
		if len(problems) > 0 || def.Engine != c.want {
			t.Errorf("engine %v: %q %v", c.engine, def.Engine, problems)
		}
	}
}

func TestASemiAdditiveListIsReadInTheAuthorsOrder(t *testing.T) {
	raw := edited(t, func(m map[string]any) {
		obj(list(m, "measures")[0])["semi_additive"] = []any{
			map[string]any{"attribute": "Cliente", "take": "max"}, map[string]any{"attribute": "Data ordine", "take": "last"}}
	})
	def, problems := Check(raw, true)
	if len(problems) > 0 {
		t.Fatalf("problems: %v", problems)
	}
	got := def.Measures[0].SemiAdditive
	if len(got) != 2 || got[0] != (SemiAdditive{"Cliente", "max"}) || got[1] != (SemiAdditive{"Data ordine", "last"}) {
		t.Errorf("the list: %+v", got)
	}
	if len(def.Measures[1].SemiAdditive) != 0 {
		t.Errorf("a measure with no list has one: %+v", def.Measures[1].SemiAdditive)
	}
	// every take there is
	for _, take := range Takes {
		raw := edited(t, func(m map[string]any) {
			obj(list(m, "measures")[0])["semi_additive"] = []any{map[string]any{"attribute": "Data ordine", "take": take}}
		})
		if _, problems := Check(raw, true); len(problems) > 0 {
			t.Errorf("%s: %v", take, problems)
		}
	}
}

func TestASemiAdditiveItemOfARemovedAttributeIsNotCalledADateLevel(t *testing.T) {
	raw := edited(t, func(m map[string]any) {
		obj(list(m, "measures")[0])["semi_additive"] = []any{map[string]any{"attribute": "Magazzino", "take": "last"}}
	})
	_, problems := Check(raw, false)
	if len(problems) != 1 || problems[0].Path != "measures[0].semi_additive[0].attribute" {
		t.Fatalf("problems: %v", problems)
	}
	if msg := problems[0].Message; !strings.Contains(msg, "no attribute «Magazzino»") || strings.Contains(msg, "date level") {
		t.Errorf("the message: %s", msg)
	}
}

func TestADraftMayBeEmptyAndAModelToPublishMayNot(t *testing.T) {
	if _, problems := Check(Skeleton(), false); len(problems) > 0 {
		t.Errorf("the empty draft: %v", problems)
	}
	_, problems := Check(Skeleton(), true)
	if len(problems) != 1 || problems[0].Path != "facts" {
		t.Errorf("an empty model to publish: %v", problems)
	}
	// a model with only its facts, no attribute and no measure, is a model: nothing to ask yet
	only := []byte(`{"format":1,"facts":{"alias":"sales","datasource_id":1}}`)
	if _, problems := Check(only, true); len(problems) > 0 {
		t.Errorf("a model with only its facts: %v", problems)
	}
}

func TestEachWayAModelCanBeWrong(t *testing.T) {
	for _, c := range []struct {
		name   string
		change func(m map[string]any)
		path   string // the path of the first problem
		said   string // what its message says
	}{
		{"another format", func(m map[string]any) { m["format"] = 2 }, "format", "format"},
		{"no format", func(m map[string]any) { delete(m, "format") }, "format", "format"},
		{"an unknown field", func(m map[string]any) { m["colour"] = "red" }, "colour", "not a field"},
		{"an engine that answers no model", func(m map[string]any) { m["engine"] = "polars" }, "engine", "one of duckdb"},
		{"an engine that is not a word", func(m map[string]any) { m["engine"] = 3 }, "engine", "one of duckdb"},
		{"an alias with a space", func(m map[string]any) { table(m, 0)["alias"] = "my customer" }, "tables[0].alias", "letters, digits"},
		{"an empty alias", func(m map[string]any) { table(m, 0)["alias"] = "" }, "tables[0].alias", "must not be empty"},
		{"a repeated alias", func(m map[string]any) { table(m, 1)["alias"] = "customer" }, "tables[1].alias", "already used"},
		{"an alias that is the facts'", func(m map[string]any) { table(m, 0)["alias"] = "sales" }, "tables[0].alias", "already used"},
		{"a datasource that is not a number", func(m map[string]any) { table(m, 0)["datasource_id"] = "12" }, "tables[0].datasource_id", "whole number"},
		{"a datasource that is fractional", func(m map[string]any) { table(m, 0)["datasource_id"] = 1.5 }, "tables[0].datasource_id", "whole number"},
		{"a datasource missing", func(m map[string]any) { delete(table(m, 0), "datasource_id") }, "tables[0].datasource_id", "needed"},
		{"a table with no join", func(m map[string]any) { delete(table(m, 0), "join") }, "tables[0].join", "how it joins"},
		{"a join from nowhere", func(m map[string]any) { obj(table(m, 0)["join"])["from"] = "ghost" }, "tables[0].join.from", "no table «ghost»"},
		{"a table that joins from itself", func(m map[string]any) { obj(table(m, 0)["join"])["from"] = "customer" }, "tables[0].join.from", "itself"},
		{"a cycle", func(m map[string]any) {
			obj(table(m, 0)["join"])["from"] = "region" // customer from region, region from customer
		}, "tables[0].join.from", "circle"},
		{"no key pairs", func(m map[string]any) { obj(table(m, 0)["join"])["on"] = []any{} }, "tables[0].join.on", "at least one"},
		{"a key that is not a pair", func(m map[string]any) { obj(table(m, 0)["join"])["on"] = []any{[]any{"a"}} }, "tables[0].join.on[0]", "pair"},
		{"an empty key column", func(m map[string]any) { obj(table(m, 0)["join"])["on"] = []any{[]any{"a", " "}} }, "tables[0].join.on[0][1]", "not empty"},
		{"too many key pairs", func(m map[string]any) {
			pairs := make([]any, MaxKeyPairs+1)
			for i := range pairs {
				pairs[i] = []any{"a", "b"}
			}
			obj(table(m, 0)["join"])["on"] = pairs
		}, "tables[0].join.on", "more than"},
		{"an attribute on a table that is not there", func(m map[string]any) { obj(list(m, "attributes")[0])["table"] = "ghost" },
			"attributes[0].table", "no table «ghost»"},
		{"an attribute with neither column nor expression", func(m map[string]any) { delete(obj(list(m, "attributes")[0]), "column") },
			"attributes[0]", "needs a column or an expression"},
		{"an attribute with both", func(m map[string]any) { obj(list(m, "attributes")[0])["expression"] = "1" }, "attributes[0]", "not both"},
		{"an attribute named as the engine's columns", func(m map[string]any) { obj(list(m, "attributes")[0])["name"] = "__tab_x" },
			"attributes[0].name", "A name cannot start with «__tab_»: the engine names its own columns that way"},
		{"a measure named as the engine's columns", func(m map[string]any) { obj(list(m, "measures")[0])["name"] = "__tab_p0" },
			"measures[0].name", "A name cannot start with «__tab_»: the engine names its own columns that way"},
		{"an attribute named like a measure", func(m map[string]any) { obj(list(m, "measures")[0])["name"] = "Cliente" },
			"measures[0].name", "already used by attribute «Cliente»"},
		{"two attributes of one name", func(m map[string]any) { obj(list(m, "attributes")[1])["name"] = "Cliente" }, "attributes[1].name", "already used"},
		{"a name with a dot", func(m map[string]any) { obj(list(m, "attributes")[0])["name"] = "Cliente.nome" }, "attributes[0].name", "must not contain"},
		{"a name with brackets", func(m map[string]any) { obj(list(m, "measures")[0])["name"] = "[Ricavi]" }, "measures[0].name", "must not contain"},
		{"a name with a space at its end", func(m map[string]any) { obj(list(m, "measures")[0])["name"] = "Ricavi " }, "measures[0].name", "space"},
		{"a name that is empty", func(m map[string]any) { obj(list(m, "attributes")[0])["name"] = "" }, "attributes[0].name", "must not be empty"},
		{"a semi-additive list that is not a list", func(m map[string]any) { obj(list(m, "measures")[0])["semi_additive"] = "last" },
			"measures[0].semi_additive", "must be a list"},
		{"too long a semi-additive list", func(m map[string]any) {
			items := make([]any, MaxSemiAdditive+1)
			for i := range items {
				items[i] = map[string]any{"attribute": "Cliente", "take": "last"}
			}
			obj(list(m, "measures")[0])["semi_additive"] = items
		}, "measures[0].semi_additive", "more than"},
		{"an item that is not an object", func(m map[string]any) { obj(list(m, "measures")[0])["semi_additive"] = []any{"Data ordine"} },
			"measures[0].semi_additive[0]", "must be an object"},
		{"an item with an unknown field", func(m map[string]any) {
			obj(list(m, "measures")[0])["semi_additive"] = []any{map[string]any{"attribute": "Cliente", "take": "last", "by": "x"}}
		}, "measures[0].semi_additive[0].by", "not a field"},
		{"an item with no attribute", func(m map[string]any) {
			obj(list(m, "measures")[0])["semi_additive"] = []any{map[string]any{"take": "last"}}
		}, "measures[0].semi_additive[0].attribute", "needed"},
		{"an item with no take", func(m map[string]any) {
			obj(list(m, "measures")[0])["semi_additive"] = []any{map[string]any{"attribute": "Data ordine"}}
		}, "measures[0].semi_additive[0].take", "needed"},
		{"an attribute that is not there", func(m map[string]any) {
			obj(list(m, "measures")[0])["semi_additive"] = []any{map[string]any{"attribute": "Ghost", "take": "last"}}
		}, "measures[0].semi_additive[0].attribute", "no attribute «Ghost»"},
		{"a date level instead of the attribute", func(m map[string]any) {
			obj(list(m, "measures")[0])["semi_additive"] = []any{map[string]any{"attribute": "Data ordine.month", "take": "last"}}
		}, "measures[0].semi_additive[0].attribute", "date level"},
		{"a take that does not exist", func(m map[string]any) {
			obj(list(m, "measures")[0])["semi_additive"] = []any{map[string]any{"attribute": "Data ordine", "take": "latest"}}
		}, "measures[0].semi_additive[0].take", "last, first, min, max, avg, sum"},
		{"an attribute twice in the list", func(m map[string]any) {
			obj(list(m, "measures")[0])["semi_additive"] = []any{map[string]any{"attribute": "Data ordine", "take": "last"},
				map[string]any{"attribute": "Data ordine", "take": "first"}}
		}, "measures[0].semi_additive[1].attribute", "already in the list"},
		{"dates that is not a boolean", func(m map[string]any) { obj(list(m, "attributes")[3])["dates"] = "yes" }, "attributes[3].dates", "true or false"},
		{"an expression too long", func(m map[string]any) {
			obj(list(m, "measures")[0])["expression"] = strings.Repeat("1", MaxExpression+1)
		},
			"measures[0].expression", "longer than"},
		{"a measure with no expression", func(m map[string]any) { obj(list(m, "measures")[0])["expression"] = "  " },
			"measures[0].expression", "must not be empty"},
		{"a measure with an unknown field", func(m map[string]any) { obj(list(m, "measures")[0])["unit"] = "eur" }, "measures[0].unit", "not a field"},
		{"a hierarchy that names no attribute", func(m map[string]any) { obj(list(m, "hierarchies")[0])["levels"] = []any{"Regione", "Provincia"} },
			"hierarchies[0].levels[1]", "no attribute"},
		{"a date level of an attribute without dates", func(m map[string]any) {
			obj(list(m, "hierarchies")[1])["levels"] = []any{"Cliente.year"}
		}, "hierarchies[1].levels[0]", "no attribute"},
		{"a date level that is not one", func(m map[string]any) {
			obj(list(m, "hierarchies")[1])["levels"] = []any{"Data ordine.century"}
		}, "hierarchies[1].levels[0]", "date level"},
		{"a hierarchy with no level", func(m map[string]any) { obj(list(m, "hierarchies")[0])["levels"] = []any{} }, "hierarchies[0].levels", "at least one"},
		{"a level twice", func(m map[string]any) { obj(list(m, "hierarchies")[0])["levels"] = []any{"Regione", "Regione"} },
			"hierarchies[0].levels[1]", "twice"},
		{"two hierarchies of one name", func(m map[string]any) { obj(list(m, "hierarchies")[1])["name"] = "Geografia" }, "hierarchies[1].name", "already used"},
		{"another mode", func(m map[string]any) { m["mode"] = "cube" }, "mode", "live"},
		{"materialized with nothing to write", func(m map[string]any) { delete(m, "materialized") }, "materialized", "needs the name and the folder"},
		{"a materialized name that is empty", func(m map[string]any) { obj(m["materialized"])["name"] = "" }, "materialized.name", "must not be empty"},
		{"a materialized folder that is not a number", func(m map[string]any) { obj(m["materialized"])["project_id"] = "x" },
			"materialized.project_id", "whole number"},
		{"a row rule on an attribute that is not there", func(m map[string]any) { obj(list(m, "row_rules")[0])["attribute"] = "Paese" },
			"row_rules[0].attribute", "no attribute"},
		{"a row rule with no permissions", func(m map[string]any) { delete(obj(list(m, "row_rules")[0]), "permissions") },
			"row_rules[0].permissions", "who sees which"},
		{"a row rule with no who", func(m map[string]any) { delete(obj(obj(list(m, "row_rules")[0])["permissions"]), "who") },
			"row_rules[0].permissions.who", "needed"},
		{"a row rule with an unknown field", func(m map[string]any) { obj(list(m, "row_rules")[0])["mode"] = "x" }, "row_rules[0].mode", "not a field"},
		{"too many tables", func(m map[string]any) {
			var tables []any
			for i := 0; i < MaxTables; i++ {
				tables = append(tables, map[string]any{"alias": fmt.Sprintf("t%d", i), "datasource_id": 1,
					"join": map[string]any{"from": "sales", "on": []any{[]any{"a", "b"}}}})
			}
			m["tables"] = tables
		}, "tables", "more than"},
		{"too many measures", func(m map[string]any) {
			var ms []any
			for i := 0; i <= MaxMeasures; i++ {
				ms = append(ms, map[string]any{"name": fmt.Sprintf("m%d", i), "expression": "COUNT()"})
			}
			m["measures"] = ms
		}, "measures", "more than"},
		{"an aggregate with no name", func(m map[string]any) { m["aggregates"] = []any{map[string]any{"grain": []any{"Regione"}}} },
			"aggregates[0].name", "needed"},
		{"two aggregates of one name", func(m map[string]any) {
			m["aggregates"] = []any{map[string]any{"name": "a", "grain": []any{"Regione"}}, map[string]any{"name": "a", "grain": []any{"Cliente"}}}
		}, "aggregates[1].name", "already used"},
		{"an aggregate with no grain", func(m map[string]any) { m["aggregates"] = []any{map[string]any{"name": "a", "grain": []any{}}} },
			"aggregates[0].grain", "at least one"},
		{"an aggregate of an attribute that is not there", func(m map[string]any) {
			m["aggregates"] = []any{map[string]any{"name": "a", "grain": []any{"Regione", "Paese"}}}
		}, "aggregates[0].grain[1]", "no attribute"},
		{"a date level of an attribute with no dates", func(m map[string]any) {
			m["aggregates"] = []any{map[string]any{"name": "a", "grain": []any{"Cliente.year"}}}
		}, "aggregates[0].grain[0]", "no attribute"},
		{"an attribute twice in a grain", func(m map[string]any) {
			m["aggregates"] = []any{map[string]any{"name": "a", "grain": []any{"Regione", "Regione"}}}
		}, "aggregates[0].grain[1]", "twice"},
		{"a grain that is not names", func(m map[string]any) { m["aggregates"] = []any{map[string]any{"name": "a", "grain": []any{3}}} },
			"aggregates[0].grain[0]", "names of attributes"},
		{"an aggregate with an unknown field", func(m map[string]any) {
			m["aggregates"] = []any{map[string]any{"name": "a", "grain": []any{"Regione"}, "rows": 3}}
		}, "aggregates[0].rows", "not a field"},
		{"a grain too large", func(m map[string]any) {
			var g []any
			for i := 0; i <= MaxGrain; i++ {
				g = append(g, "Regione")
			}
			m["aggregates"] = []any{map[string]any{"name": "a", "grain": g}}
		}, "aggregates[0].grain", "more than"},
		{"too many aggregates", func(m map[string]any) {
			var as []any
			for i := 0; i <= MaxAggregates; i++ {
				as = append(as, map[string]any{"name": fmt.Sprintf("a%d", i), "grain": []any{"Regione"}})
			}
			m["aggregates"] = as
		}, "aggregates", "more than"},
		{"aggregates on a live model that is published", func(m map[string]any) {
			m["mode"] = "live"
			delete(m, "materialized")
			delete(m, "row_rules")
			m["aggregates"] = []any{map[string]any{"name": "a", "grain": []any{"Regione"}}}
		}, "aggregates", "materialized"},
		{"tables that is not a list", func(m map[string]any) { m["tables"] = "none" }, "tables", "must be a list"},
		{"facts that is not an object", func(m map[string]any) { m["facts"] = "sales" }, "facts", "object"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, problems := Check(edited(t, c.change), true)
			if len(problems) == 0 {
				t.Fatal("no problem found")
			}
			var found *Problem
			for i := range problems {
				if problems[i].Path == c.path {
					found = &problems[i]
					break
				}
			}
			if found == nil {
				t.Fatalf("no problem at %s: %v", c.path, problems)
			}
			if !strings.Contains(found.Message, c.said) {
				t.Errorf("the problem at %s says %q, want it to say %q", c.path, found.Message, c.said)
			}
			if found.Item == "" {
				t.Errorf("the problem at %s names no item", c.path)
			}
		})
	}
}

func TestEveryProblemIsFoundAtOnce(t *testing.T) {
	raw := edited(t, func(m map[string]any) {
		table(m, 0)["alias"] = "bad alias"
		obj(list(m, "attributes")[0])["table"] = "ghost"
		obj(list(m, "measures")[0])["expression"] = ""
	})
	_, problems := Check(raw, true)
	paths := map[string]bool{}
	for _, p := range problems {
		paths[p.Path] = true
	}
	for _, want := range []string{"tables[0].alias", "attributes[0].table", "measures[0].expression"} {
		if !paths[want] {
			t.Errorf("no problem at %s: %v", want, problems)
		}
	}
	for i := 1; i < len(problems); i++ {
		if problems[i-1].Path > problems[i].Path {
			t.Errorf("the problems are not sorted by path: %v", problems)
		}
	}
}

func TestADateLevelIsAHierarchyLevelOfAnAttributeWithDates(t *testing.T) {
	for _, level := range DateLevels {
		raw := edited(t, func(m map[string]any) {
			obj(list(m, "hierarchies")[1])["levels"] = []any{"Data ordine." + level}
		})
		if _, problems := Check(raw, true); len(problems) > 0 {
			t.Errorf("%s: %v", level, problems)
		}
	}
}

func TestAModelThatIsNotJSONOrIsTooBigIsRefused(t *testing.T) {
	for _, raw := range []string{``, `{`, `[]`, `"x"`, `{} {}`, `null`} {
		if _, problems := Check([]byte(raw), false); len(problems) == 0 {
			t.Errorf("%q was accepted", raw)
		}
	}
	big := append([]byte(`{"format":1,"description":"`), make([]byte, MaxBytes)...)
	if _, problems := Check(big, false); len(problems) != 1 || !strings.Contains(problems[0].Message, "larger") {
		t.Errorf("a model of more than %d bytes: %v", MaxBytes, problems)
	}
}

func TestAModelThatIsNotUTF8OrHoldsANulIsRefused(t *testing.T) {
	for _, raw := range [][]byte{
		[]byte("{\"format\":1,\"mode\":\"live\",\"measures\":[{\"name\":\"\xff\xfe\",\"expression\":\"COUNT()\"}]}"),
		[]byte(`{"format":1,"mode":"live","measures":[{"name":"a\u0000b","expression":"COUNT()"}]}`),
	} {
		if _, problems := Check(raw, false); len(problems) != 1 || !strings.Contains(problems[0].Message, "UTF-8") {
			t.Errorf("%q: %+v", raw, problems)
		}
	}
}

func TestACopysDraftIsLiveWithNoOutputOfItsOwn(t *testing.T) {
	var o map[string]any
	if err := json.Unmarshal([]byte(copyDraft(`{"format":1,"mode":"materialized","materialized":{"name":"X","project_id":4},"aggregates":[],"auto_aggregates":true}`)), &o); err != nil {
		t.Fatal(err)
	}
	if len(o) != 2 || o["mode"] != "live" || o["format"] != float64(1) {
		t.Errorf("the copy: %v", o)
	}
	for _, same := range []string{`{"format":1,"mode":"live"}`, `{"format":1}`, `not json`} {
		if got := copyDraft(same); got != same {
			t.Errorf("%s copied as %s", same, got)
		}
	}
}

// The diagram is only where the canvas draws the tables, but it is checked like the rest.
func TestTheDiagramIsOnlyLayoutAndIsChecked(t *testing.T) {
	pos := func(x, y any) map[string]any { return map[string]any{"x": x, "y": y} }
	ok := func(m map[string]any) {
		m["diagram"] = map[string]any{"positions": map[string]any{"sales": pos(0, 0), "customer": pos(-320.5, 1e6)}}
	}
	if _, problems := Check(edited(t, ok), true); len(problems) > 0 {
		t.Fatalf("a diagram with positions: %v", problems)
	}
	for _, empty := range []map[string]any{{}, {"positions": map[string]any{}}} {
		if _, problems := Check(edited(t, func(m map[string]any) { m["diagram"] = empty }), true); len(problems) > 0 {
			t.Errorf("an empty diagram %v: %v", empty, problems)
		}
	}

	for _, c := range []struct {
		name    string
		diagram any
		path    string
		said    string
	}{
		{"not an object", "left", "diagram", "object"},
		{"another field", map[string]any{"zoom": 2}, "diagram.zoom", "not a field"},
		{"positions not an object", map[string]any{"positions": []any{}}, "diagram.positions", "must be an object"},
		{"a table that is not there", map[string]any{"positions": map[string]any{"ghost": pos(1, 1)}}, "diagram.positions.ghost", "no table «ghost»"},
		{"a position that is not an object", map[string]any{"positions": map[string]any{"sales": "here"}}, "diagram.positions.sales", "object"},
		{"a coordinate that is not a number", map[string]any{"positions": map[string]any{"sales": pos("1", 0)}}, "diagram.positions.sales.x", "number"},
		{"a coordinate missing", map[string]any{"positions": map[string]any{"sales": map[string]any{"x": 1}}}, "diagram.positions.sales.y", "number"},
		{"a coordinate too far", map[string]any{"positions": map[string]any{"sales": pos(0, 1e6+1)}}, "diagram.positions.sales.y", "between"},
		{"an unknown key of a position", map[string]any{"positions": map[string]any{"sales": map[string]any{"x": 1, "y": 1, "z": 1}}}, "diagram.positions.sales.z", "not a field"},
		{"a width that is not a number", map[string]any{"positions": map[string]any{"sales": map[string]any{"x": 1, "y": 1, "w": "wide"}}}, "diagram.positions.sales.w", "between 120 and 2000"},
		{"a width too small", map[string]any{"positions": map[string]any{"sales": map[string]any{"x": 1, "y": 1, "w": 119}}}, "diagram.positions.sales.w", "between 120 and 2000"},
		{"a width too large", map[string]any{"positions": map[string]any{"sales": map[string]any{"x": 1, "y": 1, "w": 2001}}}, "diagram.positions.sales.w", "between 120 and 2000"},
		{"loose not a list", map[string]any{"loose": map[string]any{}}, "diagram.loose", "must be a list"},
		{"a loose table that is not an object", map[string]any{"loose": []any{"x"}}, "diagram.loose[0]", "object"},
		{"a loose table with another key", map[string]any{"loose": []any{map[string]any{"alias": "a", "datasource_id": 1, "join": 1}}}, "diagram.loose[0].join", "not a field"},
		{"a loose table with no alias", map[string]any{"loose": []any{map[string]any{"datasource_id": 1}}}, "diagram.loose[0].alias", "needed"},
		{"a loose alias that is not an alias", map[string]any{"loose": []any{map[string]any{"alias": "a b", "datasource_id": 1}}}, "diagram.loose[0].alias", "letters, digits"},
		{"a loose alias of a table of the model", map[string]any{"loose": []any{map[string]any{"alias": "sales", "datasource_id": 1}}}, "diagram.loose[0].alias", "already used"},
		{"a loose alias twice", map[string]any{"loose": []any{map[string]any{"alias": "a", "datasource_id": 1}, map[string]any{"alias": "a", "datasource_id": 2}}}, "diagram.loose[1].alias", "already used"},
		{"a loose table with no datasource", map[string]any{"loose": []any{map[string]any{"alias": "a"}}}, "diagram.loose[0].datasource_id", "needed"},
		{"a loose datasource that is not positive", map[string]any{"loose": []any{map[string]any{"alias": "a", "datasource_id": 0}}}, "diagram.loose[0].datasource_id", "whole number"},
		{"a loose datasource that is not whole", map[string]any{"loose": []any{map[string]any{"alias": "a", "datasource_id": 1.5}}}, "diagram.loose[0].datasource_id", "whole number"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, problems := Check(edited(t, func(m map[string]any) { m["diagram"] = c.diagram }), true)
			var found *Problem
			for i := range problems {
				if problems[i].Path == c.path {
					found = &problems[i]
					break
				}
			}
			if found == nil {
				t.Fatalf("no problem at %s: %v", c.path, problems)
			}
			if !strings.Contains(found.Message, c.said) {
				t.Errorf("the problem at %s says %q, want %q", c.path, found.Message, c.said)
			}
		})
	}

	t.Run("more positions than tables can be", func(t *testing.T) {
		many := map[string]any{}
		for i := 0; i <= 2*MaxTables; i++ {
			many[fmt.Sprintf("t%d", i)] = pos(0, 0)
		}
		_, problems := Check(edited(t, func(m map[string]any) { m["diagram"] = map[string]any{"positions": many} }), true)
		for _, p := range problems {
			if p.Path == "diagram.positions" && strings.Contains(p.Message, "more than") {
				return
			}
		}
		t.Fatalf("not refused: %v", problems)
	})
}

// A table put on the canvas and not joined yet is kept in the diagram: it has a place and a width like the
// others, and the engine never sees it.
func TestLooseTablesLiveInTheDiagram(t *testing.T) {
	pos := func(x, y any) map[string]any { return map[string]any{"x": x, "y": y} }
	m := edited(t, func(m map[string]any) {
		m["diagram"] = map[string]any{
			"loose":     []any{map[string]any{"alias": "stores", "datasource_id": 7}, map[string]any{"alias": "region_2", "datasource_id": 8}},
			"positions": map[string]any{"sales": map[string]any{"x": 0, "y": 0, "w": 120}, "stores": map[string]any{"x": 5, "y": 5, "w": 2000}, "region_2": pos(1, 1)},
		}
	})
	def, problems := Check(m, true)
	if len(problems) > 0 {
		t.Fatalf("a diagram with loose tables and widths: %v", problems)
	}
	for _, tb := range def.Tables {
		if tb.Alias == "stores" || tb.Alias == "region_2" {
			t.Errorf("a loose table is in the definition: %v", def.Tables)
		}
	}
	// no loose table at all is as good as none
	if _, problems := Check(edited(t, func(m map[string]any) { m["diagram"] = map[string]any{"loose": []any{}} }), true); len(problems) > 0 {
		t.Errorf("an empty list of loose tables: %v", problems)
	}
	t.Run("every loose table has its place, beyond the tables of the model", func(t *testing.T) {
		loose, places := []any{}, map[string]any{"sales": pos(0, 0)}
		for i := 0; i < MaxTables; i++ {
			a := fmt.Sprintf("t%d", i)
			loose = append(loose, map[string]any{"alias": a, "datasource_id": 1})
			places[a] = pos(i, i)
		}
		_, problems := Check(edited(t, func(m map[string]any) { m["diagram"] = map[string]any{"loose": loose, "positions": places} }), true)
		if len(problems) > 0 {
			t.Fatalf("%d loose tables with their places: %v", MaxTables, problems)
		}
	})
	t.Run("more loose tables than tables can be", func(t *testing.T) {
		many := []any{}
		for i := 0; i <= MaxTables; i++ {
			many = append(many, map[string]any{"alias": fmt.Sprintf("t%d", i), "datasource_id": 1})
		}
		_, problems := Check(edited(t, func(m map[string]any) { m["diagram"] = map[string]any{"loose": many} }), true)
		for _, p := range problems {
			if p.Path == "diagram.loose" && strings.Contains(p.Message, "more than") {
				return
			}
		}
		t.Fatalf("not refused: %v", problems)
	})
}

// Roles and many-to-many (spec «Roles and many-to-many: what was decided»).

// withBridge is `valid` plus a bridge from the facts and a table joined from it.
func withBridge(m map[string]any) {
	m["tables"] = append(list(m, "tables"),
		map[string]any{"alias": "sale_promo", "datasource_id": 20, "join": map[string]any{"from": "sales", "on": []any{[]any{"id", "sale_id"}}, "many": true}},
		map[string]any{"alias": "promo", "datasource_id": 21, "join": map[string]any{"from": "sale_promo", "on": []any{[]any{"promo_id", "id"}}}})
	m["attributes"] = append(list(m, "attributes"), map[string]any{"name": "Promozione", "table": "promo", "column": "name"},
		map[string]any{"name": "Peso", "table": "sale_promo", "column": "weight"})
}

func TestTwoAliasesOfOneDatasourceAreTwoRolesOfATable(t *testing.T) {
	def, problems := Check(edited(t, func(m map[string]any) {
		m["tables"] = append(list(m, "tables"), map[string]any{"alias": "calendar_2", "datasource_id": 9,
			"join": map[string]any{"from": "sales", "on": []any{[]any{"ship_date", "day"}}}})
		m["attributes"] = append(list(m, "attributes"), map[string]any{"name": "Mese spedizione", "table": "calendar_2", "column": "month"})
	}), true)
	if len(problems) > 0 {
		t.Fatalf("problems: %v", problems)
	}
	refs := 0
	for _, r := range def.Datasources() {
		if r.ID == 9 {
			refs++
		}
	}
	if refs != 2 {
		t.Errorf("the datasource is named by two tables, got %d references", refs)
	}
}

func TestAManyJoinIsReadAndItsAttributesAreBeyondIt(t *testing.T) {
	def, problems := Check(edited(t, withBridge), true)
	if len(problems) > 0 {
		t.Fatalf("problems: %v", problems)
	}
	if !def.Tables[3].Join.Many || def.Tables[4].Join.Many || def.Tables[0].Join.Many {
		t.Errorf("many read wrong: %+v", def.Tables)
	}
	for alias, want := range map[string]bool{"sales": false, "customer": false, "region": false, "sale_promo": true, "promo": true, "nowhere": false} {
		if got := def.BeyondMany(alias); got != want {
			t.Errorf("BeyondMany(%s) = %v, want %v", alias, got, want)
		}
	}
	filters := func(attr string) []json.RawMessage {
		return []json.RawMessage{json.RawMessage(`{"attribute":"` + attr + `","op":"=","value":"x"}`)}
	}
	cases := []struct {
		name               string
		attrs, cols        []string
		filters            []json.RawMessage
		needsTables        bool
		rowRuleOnTheBridge bool
	}{
		{name: "the facts' side only", attrs: []string{"Regione", "Data ordine.year"}, filters: filters("Cliente")},
		{name: "an attribute beyond", attrs: []string{"Promozione"}, needsTables: true},
		{name: "a column beyond", attrs: []string{"Regione"}, cols: []string{"Peso"}, needsTables: true},
		{name: "a filter beyond", attrs: []string{"Regione"}, filters: filters("Promozione"), needsTables: true},
		{name: "a rule beyond", attrs: []string{"Regione"}, needsTables: true, rowRuleOnTheBridge: true},
	}
	for _, c := range cases {
		d := *def
		if c.rowRuleOnTheBridge {
			d.RowRules = append(append([]RowRule{}, def.RowRules...), RowRule{Attribute: "Promozione"})
		}
		if got := d.NeedsTables(c.attrs, c.cols, c.filters); got != c.needsTables {
			t.Errorf("%s: NeedsTables = %v, want %v", c.name, got, c.needsTables)
		}
	}
}

func TestManyMustBeTrueOrFalseAndTheLimitsHold(t *testing.T) {
	_, problems := Check(edited(t, func(m map[string]any) { obj(table(m, 0)["join"])["many"] = "yes" }), true)
	if len(problems) != 1 || problems[0].Path != "tables[0].join.many" {
		t.Errorf("a text for many: %v", problems)
	}
	// five many joins: the fifth is one too many
	_, problems = Check(edited(t, func(m map[string]any) {
		for i := 0; i < 5; i++ {
			m["tables"] = append(list(m, "tables"), map[string]any{"alias": fmt.Sprintf("b%d", i), "datasource_id": 30 + i,
				"join": map[string]any{"from": "sales", "on": []any{[]any{"id", "x"}}, "many": true}})
		}
	}), true)
	if len(problems) != 1 || problems[0].Path != "tables[7].join.many" || !strings.Contains(problems[0].Message, "at most 4") {
		t.Errorf("five many joins: %v", problems)
	}
	// a many join from a table that is beyond one
	_, problems = Check(edited(t, func(m map[string]any) {
		withBridge(m)
		m["tables"] = append(list(m, "tables"), map[string]any{"alias": "deeper", "datasource_id": 40,
			"join": map[string]any{"from": "promo", "on": []any{[]any{"id", "x"}}, "many": true}})
	}), true)
	if len(problems) != 1 || problems[0].Path != "tables[5].join.many" || !strings.Contains(problems[0].Message, "one bridge on a path") {
		t.Errorf("a bridge beyond a bridge: %v", problems)
	}
}

func TestAnAggregateGrainCannotNameAnAttributeBeyondAManyJoin(t *testing.T) {
	_, problems := Check(edited(t, func(m map[string]any) {
		withBridge(m)
		m["aggregates"] = []any{map[string]any{"name": "ok", "grain": []any{"Regione"}},
			map[string]any{"name": "bad", "grain": []any{"Regione", "Promozione"}}}
	}), true)
	if len(problems) != 1 || problems[0].Path != "aggregates[1].grain[1]" || !strings.Contains(problems[0].Message, "many-to-many") {
		t.Errorf("a grain beyond the bridge: %v", problems)
	}
}

// sortBy sets the `sort_by` of the attributes of `valid`, by their place.
func sortBy(t *testing.T, to map[int]any) []byte {
	return edited(t, func(m map[string]any) {
		for i, v := range to {
			obj(list(m, "attributes")[i])["sort_by"] = v
		}
	})
}

func TestAnAttributeMayBeOrderedByAnotherOfItsTableOrByADateLevel(t *testing.T) {
	// «Cliente» (0) and «Fascia» (2) are of customer: one by the other; «Data ordine» (3) is a date, its level is a key
	raw := edited(t, func(m map[string]any) {
		a := list(m, "attributes")
		obj(a[0])["sort_by"] = "Fascia"
		obj(a[1])["table"] = "sales"
		obj(a[1])["sort_by"] = "Data ordine.month"
		a = append(a, map[string]any{"name": "Nome mese", "table": "sales", "expression": "TEXT([sales.order_date])", "sort_by": "Data ordine.month"})
		m["attributes"] = a
	})
	def, problems := Check(raw, true)
	if len(problems) > 0 {
		t.Fatalf("problems: %v", problems)
	}
	if def.Attributes[0].SortBy != "Fascia" || def.Attributes[4].SortBy != "Data ordine.month" || def.Attributes[2].SortBy != "" {
		t.Errorf("sort_by read wrong: %+v", def.Attributes)
	}
}

func TestSortByIsRefusedWhenItIsNotAnAttributeOfTheSameTableOrWouldChain(t *testing.T) {
	cases := []struct {
		name string
		set  map[int]any
		path string
		want string
	}{
		{"no such attribute", map[int]any{0: "Nope"}, "attributes[0].sort_by", "no attribute"},
		{"a level of an attribute with no dates", map[int]any{0: "Cliente.month"}, "attributes[0].sort_by", "no attribute"},
		{"itself", map[int]any{0: "Cliente"}, "attributes[0].sort_by", "itself"},
		{"another table", map[int]any{0: "Regione"}, "attributes[0].sort_by", "table"},
		{"a chain", map[int]any{0: "Fascia", 2: "Cliente"}, "attributes[0].sort_by", "chain"},
		{"not a text", map[int]any{0: 3}, "attributes[0].sort_by", "text"},
		{"too long", map[int]any{0: strings.Repeat("x", 301)}, "attributes[0].sort_by", "300"},
	}
	for _, c := range cases {
		_, problems := Check(sortBy(t, c.set), true)
		found := false
		for _, p := range problems {
			if p.Path == c.path && strings.Contains(p.Message, c.want) {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: wanted a problem at %s mentioning %q, got %v", c.name, c.path, c.want, problems)
		}
	}
	// two attributes ordered by the same one are no chain
	if _, problems := Check(sortBy(t, map[int]any{0: "Fascia", 1: nil}), true); len(problems) > 0 {
		t.Errorf("one key for one attribute: %v", problems)
	}
}

func TestSortByDoesNotChangeWhichTablesAQuestionNeeds(t *testing.T) {
	def, problems := Check(sortBy(t, map[int]any{0: "Fascia"}), true)
	if len(problems) > 0 {
		t.Fatalf("problems: %v", problems)
	}
	plain, _ := Check([]byte(valid), true)
	for _, attrs := range [][]string{{"Cliente"}, {"Fascia"}, {"Regione"}, {"Cliente", "Regione"}} {
		if a, b := def.NeedsTables(attrs, nil, nil), plain.NeedsTables(attrs, nil, nil); a != b {
			t.Errorf("%v: NeedsTables %v with sort_by, %v without", attrs, a, b)
		}
	}
}

func TestSortByIsRefusedBeyondAManyJoinAndOnALevelOfItself(t *testing.T) {
	_, problems := Check(edited(t, func(m map[string]any) {
		withBridge(m)
		a := list(m, "attributes")
		a = append(a, map[string]any{"name": "Rango", "table": "promo", "column": "rank"})
		obj(a[len(a)-3])["sort_by"] = "Rango" // Promozione, beyond the bridge
		m["attributes"] = a
	}), true)
	found := false
	for _, p := range problems {
		if p.Path == "attributes[4].sort_by" && strings.Contains(p.Message, "many-to-many") {
			found = true
		}
	}
	if !found {
		t.Errorf("a sort_by beyond a many join is not refused: %v", problems)
	}
	_, problems = Check(sortBy(t, map[int]any{3: "Data ordine.month"}), true)
	if len(problems) != 1 || problems[0].Path != "attributes[3].sort_by" || !strings.Contains(problems[0].Message, "date level of itself") {
		t.Errorf("a level of itself: %v", problems)
	}
}

func TestADateLevelIsCutAtTheLastDotOfTheName(t *testing.T) {
	// the checker refuses a dot in a name, but the cut is the engine's (the last dot) wherever a name does hold one
	attrs := map[string]Attribute{"Data v2.0": {Name: "Data v2.0", Table: "sales", Dates: true}, "Data": {Name: "Data", Table: "sales"}}
	for s, want := range map[string]bool{"Data v2.0.month": true, "Data v2.0.hour": false, "Data v2.0": true, "Data.month": false, "Nope.month": false} {
		if got := levelExists(s, attrs); got != want {
			t.Errorf("levelExists(%q) = %v, want %v", s, got, want)
		}
	}
	if a := attributeOf("Data v2.0.month", attrs); a.Name != "Data v2.0" {
		t.Errorf("attributeOf: %+v", a)
	}
}
