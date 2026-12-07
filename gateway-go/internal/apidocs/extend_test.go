package apidocs

import (
	"encoding/json"
	"strings"
	"testing"
)

type sample struct {
	ID     int64           `json:"id"`
	Name   *string         `json:"name"`
	Note   string          `json:"note,omitempty"`
	Tags   []string        `json:"tags"`
	Extra  map[string]any  `json:"extra"`
	Counts map[string]int  `json:"counts"`
	Inner  *sampleInner    `json:"inner,omitempty"`
	Any    any             `json:"any"`
	Skip   string          `json:"-"`
	Raw    json.RawMessage `json:"raw"`
	embed
}

type embed struct {
	FromEmbedded bool `json:"from_embedded"`
}

type sampleInner struct {
	Self *sampleInner `json:"self,omitempty"`
}

func TestNothingChangesWithoutRoutes(t *testing.T) {
	text, _, err := Build(schema, Extra{})
	if err != nil {
		t.Fatal(err)
	}
	if text != schema {
		t.Fatal("the schema written back is not the schema read")
	}
}

func TestASchemaFromAGoType(t *testing.T) {
	text, rep, err := Build(schema, Extra{Ops: []Op{{
		Method: "POST", Path: "/sample/{sample_id}", Tag: "samples", Summary: "Make Sample", Auth: AuthAdmin,
		Query: []Param{{Name: "q", Type: "integer"}},
		Body:  sample{}, Responses: []Resp{OK(sample{}), Err(404, "")},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Created) == 0 {
		t.Fatal("no component created")
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(text), &doc); err != nil {
		t.Fatal(err)
	}
	s := doc["components"].(map[string]any)["schemas"].(map[string]any)["Sample"].(map[string]any)
	props := s["properties"].(map[string]any)
	for _, k := range []string{"id", "name", "tags", "extra", "counts", "inner", "any", "raw", "from_embedded", "note"} {
		if _, ok := props[k]; !ok {
			t.Errorf("%s is not a property", k)
		}
	}
	if _, ok := props["Skip"]; ok {
		t.Error("a field the JSON skips is a property")
	}
	if _, ok := s["required"]; ok {
		t.Error("a body has no required fields of its own")
	}
	s = doc["components"].(map[string]any)["schemas"].(map[string]any)["Sample_Response"].(map[string]any)
	required := strings.Join(toStrings(s["required"].([]any)), ",")
	if !strings.Contains(required, "name") || strings.Contains(required, "note") || strings.Contains(required, "inner") {
		t.Errorf("required: %s", required)
	}
	op := doc["paths"].(map[string]any)["/sample/{sample_id}"].(map[string]any)["post"].(map[string]any)
	if op["operationId"] != "make_sample_sample__sample_id__post" {
		t.Error(op["operationId"])
	}
	for _, code := range []string{"200", "401", "403", "404"} {
		if _, ok := op["responses"].(map[string]any)[code]; !ok {
			t.Errorf("no %s answer", code)
		}
	}
	if p := op["parameters"].([]any)[0].(map[string]any); p["name"] != "sample_id" || p["schema"].(map[string]any)["type"] != "integer" {
		t.Error(p)
	}
}

func toStrings(v []any) []string {
	out := make([]string, len(v))
	for i, s := range v {
		out[i] = s.(string)
	}
	return out
}

func TestAnOpMayNotTakeAPythonRoute(t *testing.T) {
	_, _, err := Build(schema, Extra{Ops: []Op{{Method: "POST", Path: "/flows/{flow_id}/run-now", Tag: "flows", Summary: "x",
		Responses: []Resp{NoContent()}}}})
	if err == nil || !strings.Contains(err.Error(), "Patch") {
		t.Fatal(err)
	}
}

type notAComponent struct {
	A int `json:"a"`
}

func TestATypeDeclaredToBeAMissingComponentIsAnError(t *testing.T) {
	if _, _, err := Build(schema, Extra{Types: []any{notAComponent{}}}); err == nil {
		t.Fatal("a type with no Python component of its name was accepted")
	}
	if _, _, err := Build(schema, Extra{Aliases: []Alias{{Type: notAComponent{}, Component: "NoSuchComponent"}}}); err == nil {
		t.Fatal("an alias to no component was accepted")
	}
}

type TokenOut struct {
	Other string `json:"other"`
}

func TestAGoTypeOfAPythonNameButNotDeclaredStaysApart(t *testing.T) {
	text, rep, err := Build(schema, Extra{Ops: []Op{{Method: "GET", Path: "/x", Tag: "x", Summary: "X", Responses: []Resp{OK(TokenOut{})}}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Added["TokenOut"]) != 0 || !strings.Contains(text, `"TokenOutGo"`) {
		t.Fatal(rep.Added, "the type was merged into the Python component")
	}
}

func TestAPatchAddsToAPythonRoute(t *testing.T) {
	text, _, err := Build(schema, Extra{Patches: []Patch{{Method: "POST", Path: "/flows/{flow_id}/run-now", Description: "Runs the published version.",
		Query: []Param{{Name: "draft", Type: "integer", Enum: []any{1}}}, Responses: []Resp{Err(409, "Never published")}}}})
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	_ = json.Unmarshal([]byte(text), &doc)
	op := doc["paths"].(map[string]any)["/flows/{flow_id}/run-now"].(map[string]any)["post"].(map[string]any)
	if !strings.Contains(op["description"].(string), "published version") {
		t.Error(op["description"])
	}
	if _, ok := op["responses"].(map[string]any)["409"]; !ok {
		t.Error("no 409")
	}
	found := false
	for _, p := range op["parameters"].([]any) {
		found = found || p.(map[string]any)["name"] == "draft"
	}
	if !found {
		t.Error("no draft parameter")
	}
}

func TestBodiesHaveRequiredOnlyWhenSaidAndWritingRoutesRefuseReadOnlyTokens(t *testing.T) {
	text, _, err := Build(schema, Extra{Ops: []Op{{Method: "PUT", Path: "/y/{y_id}", Tag: "y", Summary: "Y", Body: sample{},
		BodyRequired: []string{"name"}, Responses: []Resp{NoContent(), Err(422, "A text")}}}})
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	_ = json.Unmarshal([]byte(text), &doc)
	op := doc["paths"].(map[string]any)["/y/{y_id}"].(map[string]any)["put"].(map[string]any)
	body := op["requestBody"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)
	if req := body["required"].([]any); len(req) != 1 || req[0] != "name" {
		t.Error(body)
	}
	rs := op["responses"].(map[string]any)
	if d := rs["403"].(map[string]any)["description"].(string); !strings.Contains(d, "Read-only token") {
		t.Error(d)
	}
	if _, ok := rs["422"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)["oneOf"]; !ok {
		t.Error("the 422 of a text and the 422 of validation are not one oneOf")
	}
}
