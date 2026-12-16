package semanticmodels

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"
)

// The cases shared with the engine (backend/tests/fixtures/semantic_check_cases.json, read by
// backend/tests/test_semantic_check_cases.py): a model, a change to it and the verdict, ok or error. The gateway
// and the engine each check a model, and the two must say the same of every case; the cases marked
// `gateway_only` are rules the engine leaves to the gateway (it reads a model kindly) and those marked `engine_only` rules the gateway
// leaves to the engine (it does not read formulas), each said with the reason.

type sharedCases struct {
	Base  map[string]any `json:"base"`
	Cases []struct {
		Name        string         `json:"name"`
		Verdict     string         `json:"verdict"`
		Set         map[string]any `json:"set"`
		Unset       []string       `json:"unset"`
		GatewayOnly *string        `json:"gateway_only"`
		EngineOnly  *string        `json:"engine_only"`
		// Path is where the first problem is (the gateway's word); the engine's own is the same unless the case says PythonPath.
		Path       string `json:"path"`
		PythonPath string `json:"python_path"`
		PathNote   string `json:"path_note"`
	} `json:"cases"`
}

// patchAt sets (or, with `remove`, deletes) the value at a path of keys and list positions, as `tables.0.join.on`; a position
// one past the end of a list appends.
func patchAt(t *testing.T, root map[string]any, path string, value any, remove bool) {
	t.Helper()
	parts := strings.Split(path, ".")
	var cur any = root
	for _, p := range parts[:len(parts)-1] {
		switch c := cur.(type) {
		case map[string]any:
			cur = c[p]
		case []any:
			i, err := strconv.Atoi(p)
			if err != nil {
				t.Fatalf("path %q: %q is no position", path, p)
			}
			cur = c[i]
		}
	}
	last := parts[len(parts)-1]
	switch c := cur.(type) {
	case map[string]any:
		if remove {
			delete(c, last)
		} else {
			c[last] = value
		}
	case []any:
		i, err := strconv.Atoi(last)
		if err != nil || i > len(c) {
			t.Fatalf("path %q: %q is no position", path, last)
		}
		if remove {
			t.Fatalf("path %q: a list item is replaced, not removed", path)
		}
		if i == len(c) {
			// a list is held by its parent: it is set again there
			parent := strings.Join(parts[:len(parts)-1], ".")
			patchAt(t, root, parent, append(c, value), false)
		} else {
			c[i] = value
		}
	default:
		t.Fatalf("path %q does not lead anywhere", path)
	}
}

func TestTheCasesSharedWithTheEngineGiveTheSameVerdicts(t *testing.T) {
	raw, err := os.ReadFile("../../../backend/tests/fixtures/semantic_check_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var shared sharedCases
	if err := json.Unmarshal(raw, &shared); err != nil {
		t.Fatal(err)
	}
	if len(shared.Cases) < 100 {
		t.Fatalf("the shared cases are %d: they are read wrong", len(shared.Cases))
	}
	for _, c := range shared.Cases {
		t.Run(c.Name, func(t *testing.T) {
			if c.EngineOnly != nil {
				t.Skip(*c.EngineOnly) // a rule the engine has and the gateway leaves to it
			}
			var m map[string]any
			b, _ := json.Marshal(shared.Base)
			if err := json.Unmarshal(b, &m); err != nil {
				t.Fatal(err)
			}
			for path, v := range c.Set {
				patchAt(t, m, path, v, false)
			}
			for _, path := range c.Unset {
				patchAt(t, m, path, nil, true)
			}
			out, _ := json.Marshal(m)
			_, problems := Check(out, true)
			got := "ok"
			if len(problems) > 0 {
				got = "error"
			}
			if got != c.Verdict {
				t.Errorf("verdict %s, shared %s: %v", got, c.Verdict, problems)
			}
			if got == "error" && c.Verdict == "error" && (c.Path == "" || problems[0].Path != c.Path) {
				t.Errorf("PATH %q|%s|", problems[0].Path, c.Name)
			}
		})
	}
}
