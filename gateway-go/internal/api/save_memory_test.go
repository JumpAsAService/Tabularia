package api

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
)

// «Save memory» (docs/specs/save-memory.md): the engine is told only when the option is on, by
// the editor's Run (whose body may say otherwise than what is saved) and by the orchestrator,
// which follows the published version.

func TestARunSavesMemoryAsTheFlowOrTheBodySays(t *testing.T) {
	w := newSemanticWorld(t)
	w.mk("datasources", row{"name": "in", "project_id": w.folder, "bucket": "data-prep", "key": "datasets/in.parquet"})
	on, off := `{"nodes": [], "edges": [], "options": {"save_memory": true}}`, `{"nodes": [], "edges": []}`
	saving := w.mk("flows", row{"name": "Saving", "project_id": w.folder, "definition": on, "published_definition": off, "engine": "duckdb"})
	plain := w.mk("flows", row{"name": "Plain", "project_id": w.folder, "definition": off, "published_definition": on, "engine": "duckdb"})

	sent := func() bool {
		t.Helper()
		v, has := w.eng.last(t, "/tasks/transform-data").Body["save_memory"]
		if has && v != true {
			t.Fatalf("save_memory: %v", v)
		}
		return has
	}
	for _, c := range []struct {
		flow  int64
		given any
		want  bool
	}{{saving, nil, true}, {saving, false, false}, {plain, nil, false}, {plain, true, true}} {
		body := map[string]any{"bucket": "data-prep", "input_key": "datasets/in.parquet", "operations": []any{}}
		if c.given != nil {
			body["save_memory"] = c.given
		}
		if rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/flows/%d/runs", c.flow), body); rec.Code != http.StatusCreated {
			t.Fatalf("run: %d %s", rec.Code, rec.Body)
		}
		if got := sent(); got != c.want {
			t.Errorf("flow %d, body %v: sent %v", c.flow, c.given, got)
		}
	}
	bad := map[string]any{"bucket": "data-prep", "input_key": "datasets/in.parquet", "save_memory": "perhaps"}
	if rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/flows/%d/runs", plain), bad); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("a value that is not a boolean: %d %s", rec.Code, rec.Body)
	}

	// the orchestrator: the published version's option, and the draft's for the editor's Run
	req := pyjson.Object{{Key: "bucket", Value: "data-prep"}, {Key: "input_key", Value: "datasets/in.parquet"}, {Key: "operations", Value: []any{}}}
	for _, c := range []struct {
		draft bool
		flow  int64
		want  bool
	}{{false, saving, false}, {false, plain, true}, {true, saving, true}, {true, plain, false}} {
		load := loadJobFlow
		if c.draft {
			load = loadDraftJobFlow
		}
		f, err := load(w.ctx, w.db, c.flow)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.d.launchFlowRun(w.ctx, w.editor, f, req, "manual", nil, "development"); err != nil {
			t.Fatal(err)
		}
		if got := sent(); got != c.want {
			t.Errorf("flow %d, draft %v: sent %v", c.flow, c.draft, got)
		}
	}
}
