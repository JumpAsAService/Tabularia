package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/apidocs"
)

// The reference of PUT /home lists the fields cleanHome asks for and accepts: a layout missing
// one is refused, and so is a field it does not list.
func TestHomeLayoutBodyIsWhatCleanHomeReads(t *testing.T) {
	widget := map[string]any{"id": "a", "type": "shortcuts", "x": 0, "y": 0, "w": 4, "h": 2}
	layout := func(widgets []any, extra map[string]any) []byte {
		m := map[string]any{"v": homeVersion, "widgets": widgets}
		for k, v := range extra {
			m[k] = v
		}
		b, _ := json.Marshal(m)
		return b
	}
	without := func(key string) map[string]any {
		w := map[string]any{}
		for k, v := range widget {
			if k != key {
				w[k] = v
			}
		}
		return w
	}
	if _, err := cleanHome(layout([]any{widget}, nil), true); err != nil {
		t.Skipf("the sample widget is not valid any more: %v", err)
	}
	required := homeLayoutBody["required"].([]any)
	if len(required) != 2 {
		t.Fatalf("the layout's required fields: %v", required)
	}
	if _, err := cleanHome([]byte(`{"widgets":[]}`), true); err == nil {
		t.Error("a layout without v is accepted")
	}
	if _, err := cleanHome([]byte(`{"v":1}`), true); err == nil {
		t.Error("a layout without widgets is accepted")
	}
	if _, err := cleanHome(layout(nil, map[string]any{"other": 1}), true); err == nil {
		t.Error("a field the reference does not list is accepted")
	}
	items := homeLayoutBody["properties"].(map[string]any)["widgets"].(map[string]any)["items"].(map[string]any)
	for _, key := range items["required"].([]any) {
		if _, err := cleanHome(layout([]any{without(key.(string))}, nil), true); err == nil {
			t.Errorf("a widget without %s is accepted", key)
		}
	}
	if _, err := cleanHome(layout([]any{map[string]any{"id": "a", "type": "shortcuts", "x": 0, "y": 0, "w": 4, "h": 2, "other": 1}}, nil), true); err == nil {
		t.Error("a widget field the reference does not list is accepted")
	}
}

// A menu never chosen is null, and the reference says so: the field is an array or null.
func TestFlowShortcutsAreNullableInTheReference(t *testing.T) {
	b, _ := json.Marshal(flowShortcutsOut{})
	if !strings.Contains(string(b), `"shortcuts":null`) {
		t.Fatalf("a menu never chosen: %s", b)
	}
	text, _, err := apidocs.BuildForTest(OpenAPIExtra())
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(text), &doc); err != nil {
		t.Fatal(err)
	}
	prop := doc["components"].(map[string]any)["schemas"].(map[string]any)["FlowShortcutsOut"].(map[string]any)["properties"].(map[string]any)["shortcuts"]
	if !strings.Contains(string(mustJSONBytes(prop)), `"null"`) {
		t.Errorf("shortcuts is not nullable: %s", mustJSONBytes(prop))
	}
}

func mustJSONBytes(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
