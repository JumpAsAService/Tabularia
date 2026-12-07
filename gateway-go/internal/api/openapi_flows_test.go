package api

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// The reference types written by hand for the step routes say what these routes take: they are
// kept to what the gateway forwards and what the engine reads.

// bodyFields are the names encoding/json reads for a struct's fields.
func bodyFields(v any) []string {
	t := reflect.TypeOf(v)
	var out []string
	for i := 0; i < t.NumField(); i++ {
		name := strings.Split(t.Field(i).Tag.Get("json"), ",")[0]
		if name != "" && name != "-" {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

func TestStatReportInHasTheKeysTheGatewayForwards(t *testing.T) {
	want := append([]string(nil), statReportKeys...)
	sort.Strings(want)
	if got := bodyFields(statReportIn{}); !reflect.DeepEqual(got, want) {
		t.Fatalf("statReportIn has %v, the gateway forwards %v", got, want)
	}
}

// pydanticFields are the fields of a Pydantic class of the engine, from its source.
func pydanticFields(t *testing.T, class string) []string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	var source []byte
	for ; dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		if b, err := os.ReadFile(filepath.Join(dir, "backend", "app", "api", "models.py")); err == nil {
			source = b
			break
		}
	}
	if source == nil {
		t.Skip("the engine's source is not here")
	}
	text := string(source)
	start := strings.Index(text, "class "+class+"(")
	if start < 0 {
		t.Fatalf("no class %s in the engine's models", class)
	}
	body := text[start+1:]
	if end := regexp.MustCompile(`\nclass |\n\S`).FindStringIndex(body[strings.Index(body, "\n"):]); end != nil {
		body = body[:strings.Index(body, "\n")+end[0]]
	}
	var out []string
	for _, m := range regexp.MustCompile(`(?m)^    ([a-z_]+): `).FindAllStringSubmatch(body, -1) {
		out = append(out, m[1])
	}
	sort.Strings(out)
	return out
}

func TestCountAndProfileBodiesAreTheEnginesRequests(t *testing.T) {
	for class, v := range map[string]any{"CountRequest": countIn{}, "ProfileRequest": profileIn{}} {
		want := pydanticFields(t, class)
		if len(want) == 0 {
			t.Fatalf("no field read of %s", class)
		}
		if got := bodyFields(v); !reflect.DeepEqual(got, want) {
			t.Errorf("%T has %v, the engine's %s has %v", v, got, class, want)
		}
	}
}

func TestCancelBodyIsTheEnginesCancelSlotRequest(t *testing.T) {
	if got, want := bodyFields(slotIn{}), pydanticFields(t, "CancelSlotRequest"); !reflect.DeepEqual(got, want) {
		t.Fatalf("slotIn has %v, the engine's has %v", got, want)
	}
}
