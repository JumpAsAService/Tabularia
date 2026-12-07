package server_test

import (
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/api"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/apidocs"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/server"
)

// A route only the Go gateway has is in no FastAPI schema: its entry in the reference (api's
// openapi_*.go) is the only one it can have, and these tests keep it from going missing.

// builtSchema is the schema /openapi.json sends.
func builtSchema(t *testing.T) map[string]any {
	t.Helper()
	rec := httptest.NewRecorder()
	apidocs.New("Tabularia", "1.0", "", api.OpenAPIExtra()).OpenAPI(rec, nil)
	var schema map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &schema); err != nil {
		t.Fatalf("the reference is not JSON: %v", err)
	}
	return schema
}

func TestEveryGoOnlyRouteIsDocumentedAndNothingElse(t *testing.T) {
	want := map[string]bool{}
	for _, r := range server.GoOnlyRoutes() {
		want[r[0]+" "+r[1]] = true
	}
	got := map[string]bool{}
	for _, op := range api.OpenAPIExtra().Ops {
		key := op.Method + " " + op.Path
		if got[key] {
			t.Errorf("%s is described twice", key)
		}
		got[key] = true
		if !want[key] {
			t.Errorf("%s is described, and is not a Go-only route", key)
		}
		if op.Tag == "" || op.Summary == "" {
			t.Errorf("%s has no tag or no summary", key)
		}
		ok := false
		for _, r := range op.Responses {
			ok = ok || r.Code/100 == 2
		}
		if !ok {
			t.Errorf("%s has no successful answer", key)
		}
	}
	for key := range want {
		if !got[key] {
			t.Errorf("%s has no description: add it to api/openapi_*.go", key)
		}
	}
}

func TestTheReferenceHoldsTheGoOnlyRoutes(t *testing.T) {
	schema := builtSchema(t)
	paths := schema["paths"].(map[string]any)
	ids := map[string]string{}
	for _, r := range server.GoOnlyRoutes() {
		item, ok := paths[r[1]].(map[string]any)
		if !ok {
			t.Fatalf("%s is not in the paths", r[1])
		}
		op, ok := item[strings.ToLower(r[0])].(map[string]any)
		if !ok {
			t.Fatalf("%s %s is not in the paths", r[0], r[1])
		}
		id, _ := op["operationId"].(string)
		if prev, dup := ids[id]; dup || id == "" {
			t.Errorf("operationId %q of %s %s is empty or also %s", id, r[0], r[1], prev)
		}
		ids[id] = r[0] + " " + r[1]
	}
	for _, p := range []string{"/flows/{flow_id}/publish", "/admin/git"} {
		if _, ok := paths[p]; !ok {
			t.Errorf("%s is missing", p)
		}
	}
	if !strings.Contains(string(mustJSON(t, schema)), "Tabularia — Gateway") {
		t.Error("the placeholders are not filled in")
	}
}

func mustJSON(t *testing.T, v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestEveryReferenceTargetExists(t *testing.T) {
	schema := builtSchema(t)
	schemas := schema["components"].(map[string]any)["schemas"].(map[string]any)
	var walk func(path string, v any)
	walk = func(path string, v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, c := range x {
				if k == "$ref" {
					ref, _ := c.(string)
					name, ok := strings.CutPrefix(ref, "#/components/schemas/")
					if !ok {
						t.Errorf("%s: %q is not a component reference", path, ref)
					} else if _, ok := schemas[name]; !ok {
						t.Errorf("%s: %q does not exist", path, ref)
					}
					continue
				}
				walk(path+"/"+k, c)
			}
		case []any:
			for i, c := range x {
				walk(path+"/"+string(rune('0'+i%10)), c)
			}
		}
	}
	walk("", schema)
}

func TestTheReferenceIsTheSameEveryTime(t *testing.T) {
	a := mustJSON(t, builtSchema(t))
	b := mustJSON(t, builtSchema(t))
	if string(a) != string(b) {
		t.Fatal("two builds differ")
	}
}

// ---- the Python schema is left as it was ----

func decodeSchema(t *testing.T, text string) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestThePythonSchemaIsLeftAsItWas: with the Go routes joined, each path and method of the
// Python schema is what it was but where a Patch changes it, and each component is what it was
// but for the properties a Go type adds. Nothing is taken away.
func TestThePythonSchemaIsLeftAsItWas(t *testing.T) {
	extra := api.OpenAPIExtra()
	text, rep, err := apidocs.Build(apidocs.Base(), extra)
	if err != nil {
		t.Fatal(err)
	}
	before, after := decodeSchema(t, apidocs.Base()), decodeSchema(t, text)
	patched := map[string]bool{}
	for _, p := range extra.Patches {
		patched[strings.ToLower(p.Method)+" "+p.Path] = true
	}
	bp, ap := before["paths"].(map[string]any), after["paths"].(map[string]any)
	for path, item := range bp {
		for method, op := range item.(map[string]any) {
			got := ap[path].(map[string]any)[method]
			if patched[method+" "+path] {
				continue
			}
			if !reflect.DeepEqual(op, got) {
				t.Errorf("%s %s of the Python schema changed", method, path)
			}
		}
	}
	for _, p := range extra.Patches {
		if _, ok := bp[p.Path].(map[string]any)[strings.ToLower(p.Method)]; !ok {
			t.Errorf("the patch of %s %s: not a Python route", p.Method, p.Path)
		}
	}
	bs := before["components"].(map[string]any)["schemas"].(map[string]any)
	as := after["components"].(map[string]any)["schemas"].(map[string]any)
	for name, c := range bs {
		old, now := c.(map[string]any), as[name].(map[string]any)
		oldProps, _ := old["properties"].(map[string]any)
		nowProps, _ := now["properties"].(map[string]any)
		for k, v := range oldProps {
			if !reflect.DeepEqual(v, nowProps[k]) {
				t.Errorf("%s.%s of the Python schema changed", name, k)
			}
		}
		if len(nowProps) != len(oldProps)+len(rep.Added[name]) {
			t.Errorf("%s: %d properties were added, the report says %v", name, len(nowProps)-len(oldProps), rep.Added[name])
		}
		for k, v := range old {
			if k != "properties" && !reflect.DeepEqual(v, now[k]) {
				t.Errorf("%s.%s of the Python schema changed", name, k)
			}
		}
	}
	if len(rep.PythonOnly) != 0 {
		t.Errorf("properties of the Python schema that a Go type does not have: %v", rep.PythonOnly)
	}
}

// TestAGoTypeOfAPythonNameIsAnotherThing: the types of a Python component's name are merged
// into it only when they are declared to be it, so a Go type that only shares the name never
// lands in the wrong component.
func TestAGoTypeOfAPythonNameIsAnotherThing(t *testing.T) {
	declared := map[string]bool{}
	for _, v := range api.OpenAPIExtra().Types {
		declared[reflect.TypeOf(v).Name()] = true
	}
	_, rep, err := apidocs.Build(apidocs.Base(), api.OpenAPIExtra())
	if err != nil {
		t.Fatal(err)
	}
	base := decodeSchema(t, apidocs.Base())["components"].(map[string]any)["schemas"].(map[string]any)
	aliased := map[string]bool{}
	for _, a := range api.OpenAPIExtra().Aliases {
		aliased[a.Component] = true
	}
	for name := range rep.Added {
		if _, ok := base[name]; !ok {
			t.Errorf("%s was merged and is not in the Python schema", name)
		}
		if !declared[name] && !aliased[name] {
			t.Errorf("%s got properties though no Go type is declared to be it", name)
		}
	}
	for _, name := range rep.Created {
		if _, ok := base[name]; ok {
			t.Errorf("%s was created over a Python component", name)
		}
	}
}

// fieldsAreIn says what a struct's fields lack in the schema of the component, and goes down
// into the fields that are structs of their own where the component's property says what they are.
func fieldsAreIn(t reflect.Type, schema map[string]any, schemas map[string]any, at string, seen map[string]bool) []string {
	for schema["$ref"] != nil {
		schema, _ = schemas[strings.TrimPrefix(schema["$ref"].(string), "#/components/schemas/")].(map[string]any)
		if schema == nil {
			return []string{at + ": the component does not exist"}
		}
	}
	for _, key := range []string{"anyOf", "oneOf", "allOf"} {
		if alts, ok := schema[key].([]any); ok { // a nullable struct, say
			for _, a := range alts {
				if m, ok := a.(map[string]any); ok && (m["$ref"] != nil || m["properties"] != nil) {
					return fieldsAreIn(t, m, schemas, at, seen)
				}
			}
			return nil
		}
	}
	for t.Kind() == reflect.Ptr || t.Kind() == reflect.Slice || t.Kind() == reflect.Map {
		t = t.Elem()
		if schema["items"] != nil {
			schema, _ = schema["items"].(map[string]any)
		} else if schema["additionalProperties"] != nil {
			schema, _ = schema["additionalProperties"].(map[string]any)
		}
		if schema == nil {
			return nil
		}
		return fieldsAreIn(t, schema, schemas, at, seen)
	}
	props, _ := schema["properties"].(map[string]any)
	if t.Kind() != reflect.Struct || props == nil || seen[at] {
		return nil
	}
	seen[at] = true
	var problems []string
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		tag := f.Tag.Get("json")
		if tag == "-" {
			continue
		}
		name := strings.Split(tag, ",")[0]
		if f.Anonymous && name == "" && f.Type.Kind() == reflect.Struct {
			problems = append(problems, fieldsAreIn(f.Type, schema, schemas, at, map[string]bool{})...)
			continue
		}
		if !f.IsExported() {
			continue
		}
		if name == "" {
			name = f.Name
		}
		p, ok := props[name].(map[string]any)
		if !ok {
			problems = append(problems, at+"."+name+": not a property")
			continue
		}
		problems = append(problems, fieldsAreIn(f.Type, p, schemas, at+"."+name, seen)...)
	}
	return problems
}

func TestTheFieldsOfAnAnswerAreInItsComponentsAndTheirs(t *testing.T) {
	extra := api.OpenAPIExtra()
	schemas := builtSchema(t)["components"].(map[string]any)["schemas"].(map[string]any)
	check := func(v any, component string) {
		typ := reflect.TypeOf(v)
		comp, ok := schemas[component].(map[string]any)
		if !ok {
			t.Errorf("%s is declared as the component %s, and the schema has none", typ, component)
			return
		}
		for _, p := range fieldsAreIn(typ, comp, schemas, component, map[string]bool{}) {
			t.Error(p)
		}
	}
	for _, v := range extra.Types {
		check(v, reflect.TypeOf(v).Name())
	}
	for _, a := range extra.Aliases {
		check(a.Type, a.Component)
	}
}

func TestTheFieldCheckSeesAMissingField(t *testing.T) {
	type inner struct {
		A int `json:"a"`
		B int `json:"b"`
	}
	type outer struct {
		In *inner `json:"in"`
	}
	schemas := map[string]any{"Inner": map[string]any{"properties": map[string]any{"a": map[string]any{}}}}
	comp := map[string]any{"properties": map[string]any{"in": map[string]any{"anyOf": []any{map[string]any{"$ref": "#/components/schemas/Inner"}, map[string]any{"type": "null"}}}}}
	got := fieldsAreIn(reflect.TypeOf(outer{}), comp, schemas, "Outer", map[string]bool{})
	if len(got) != 1 || !strings.Contains(got[0], "in.b") {
		t.Fatal(got)
	}
}
