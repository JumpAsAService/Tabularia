package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/bayesmodels"
)

// A flow's draft and its published version (docs/specs/flow-publish.md), through the routes on a
// database of the test alone. What is defended: a flow never published is not run nor scheduled;
// publishing makes the draft what the orchestrator loads, marks the version with its message,
// and does nothing a second time; saving afterwards changes the draft and not what runs; the
// objects the published version uses are in use even when the draft no longer uses them.

const publishDraft = `{"nodes": [{"id": "o", "type": "output", "data": {"destType": "datasource", "name": "out", "projectId": %d}}], "edges": []}`

func (w *trashWorld) draftFlow(name string) int64 {
	return w.mk("flows", row{"name": name, "project_id": w.folder, "definition": fmt.Sprintf(publishDraft, w.folder), "engine": "duckdb"})
}

func flowOutOf(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("%s: %v", body, err)
	}
	return out
}

func TestAFlowNeverPublishedIsNotRunNorScheduled(t *testing.T) {
	w := newTrashWorld(t)
	id := w.draftFlow("Draft only")
	if rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/flows/%d/run-now", id), nil); rec.Code != http.StatusConflict ||
		!strings.Contains(rec.Body.String(), "never been published") {
		t.Errorf("run now: %d %s", rec.Code, rec.Body)
	}
	if rec := w.call(w.editor, http.MethodPut, fmt.Sprintf("/flows/%d/schedule", id), map[string]any{"cron": "0 6 * * *"}); rec.Code != http.StatusConflict {
		t.Errorf("schedule: %d %s", rec.Code, rec.Body)
	}
	f, err := loadJobFlow(w.ctx, w.db, id)
	if err != nil || f == nil || !f.Unpublished || f.Definition != "" {
		t.Fatalf("the orchestrator's flow: %+v %v", f, err)
	}
	q := &queue{d: w.d}
	errs, err := q.orchestrate(w.ctx, w.editor, f, 0, map[int64]bool{}, "manual", 0, "development", true)
	if err != nil || len(errs) != 1 || !strings.Contains(errs[0], "«Draft only» has never been published") {
		t.Fatalf("orchestrate: %v %v", errs, err)
	}
	// the editor's trials run the draft
	if draft, err := loadDraftJobFlow(w.ctx, w.db, id); err != nil || draft.Unpublished || draft.Definition == "" {
		t.Fatalf("the draft: %+v %v", draft, err)
	}
	// the answer says it
	out := flowOutOf(t, w.call(w.editor, http.MethodGet, fmt.Sprintf("/flows/%d", id), nil).Body.Bytes())
	if out["published_version"] != nil || out["has_unpublished_changes"] != true {
		t.Fatalf("%v", out)
	}
}

func TestPublishingMakesTheDraftWhatRunsAndASaveChangesOnlyTheDraft(t *testing.T) {
	w := newTrashWorld(t)
	id := w.draftFlow("Margins")
	rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/flows/%d/publish", id), map[string]any{"message": "first cut"})
	if rec.Code != http.StatusOK {
		t.Fatalf("publish: %d %s", rec.Code, rec.Body)
	}
	out := flowOutOf(t, rec.Body.Bytes())
	if out["published_version"] != 1.0 || out["has_unpublished_changes"] != false || out["published_at"] == nil {
		t.Fatalf("%v", out)
	}
	if n := w.count(`SELECT count(*) FROM flow_versions WHERE flow_id = $1 AND version = 1 AND publish_message = 'first cut'
		AND published_by = $2`, id, w.editor.ID); n != 1 {
		t.Fatal("the version is not marked published with its message")
	}
	if n := w.count(`SELECT count(*) FROM audit_logs WHERE action = 'flow.publish' AND target_id = $1`, id); n != 1 {
		t.Fatal("the publication is not in the audit")
	}
	// a second time changes nothing
	if rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/flows/%d/publish", id), map[string]any{}); rec.Code != http.StatusOK ||
		w.count(`SELECT count(*) FROM flow_versions WHERE flow_id = $1`, id) != 1 {
		t.Fatalf("publish again: %d %s", rec.Code, rec.Body)
	}
	published := fmt.Sprintf(publishDraft, w.folder)
	// a save changes the draft, not what runs
	changed := strings.Replace(published, `"out"`, `"out two"`, 1)
	if rec := w.call(w.editor, http.MethodPatch, fmt.Sprintf("/flows/%d", id), map[string]any{"definition": changed}); rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	if f, err := loadJobFlow(w.ctx, w.db, id); err != nil || f.Definition != published || f.Unpublished {
		t.Fatalf("what runs moved with the draft: %+v %v", f, err)
	}
	out = flowOutOf(t, w.call(w.editor, http.MethodGet, fmt.Sprintf("/flows/%d", id), nil).Body.Bytes())
	if out["has_unpublished_changes"] != true || out["published_version"] != 1.0 {
		t.Fatalf("%v", out)
	}
	// publishing again: version 2 runs, and the versions say which is published
	if rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/flows/%d/publish", id), map[string]any{"message": "renamed"}); rec.Code != http.StatusOK {
		t.Fatalf("publish: %d %s", rec.Code, rec.Body)
	}
	if f, _ := loadJobFlow(w.ctx, w.db, id); f.Definition != changed {
		t.Fatal("what runs is not the new published version")
	}
	var versions []map[string]any
	if err := json.Unmarshal(w.call(w.editor, http.MethodGet, fmt.Sprintf("/flows/%d/versions", id), nil).Body.Bytes(), &versions); err != nil {
		t.Fatal(err)
	}
	if len(versions) != 2 || versions[0]["is_published"] != true || versions[0]["publish_message"] != "renamed" ||
		versions[1]["is_published"] != false || versions[1]["published_at"] == nil {
		t.Fatalf("versions: %v", versions)
	}
	// the run-now of a published flow is accepted
	if rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/flows/%d/run-now", id), nil); rec.Code != http.StatusAccepted {
		t.Fatalf("run now: %d %s", rec.Code, rec.Body)
	}
}

func TestPublishingNeedsTheRightToEdit(t *testing.T) {
	w := newTrashWorld(t)
	other := w.mk("projects", row{"name": "Elsewhere"})
	id := w.mk("flows", row{"name": "Theirs", "project_id": other, "definition": "{}", "engine": "duckdb"})
	if rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/flows/%d/publish", id), map[string]any{}); rec.Code != http.StatusForbidden && rec.Code != http.StatusNotFound {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	long := strings.Repeat("x", 501)
	mine := w.draftFlow("Mine")
	if rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/flows/%d/publish", mine), map[string]any{"message": long}); rec.Code != 422 {
		t.Fatalf("a long message: %d %s", rec.Code, rec.Body)
	}
}

func TestAModelThePublishedVersionPinsIsInUse(t *testing.T) {
	w := newTrashWorld(t)
	model := w.mk("bayes_models", row{"name": "Churn", "project_id": w.folder})
	pinned := fmt.Sprintf(`{"nodes": [{"id": "b", "type": "bayes_model", "data": {"bayesModelId": %d, "bayesModelVersion": 1}}]}`, model)
	id := w.mk("flows", row{"name": "Scores", "project_id": w.folder, "definition": "{}", "published_definition": pinned, "engine": "duckdb"})
	uses, err := bayesmodels.Using(w.ctx, w.db, model)
	if err != nil || len(uses) != 1 || uses[0].FlowID != id {
		t.Fatalf("uses: %v %v", uses, err)
	}
	counts, err := bayesmodels.UseCounts(w.ctx, w.db)
	if err != nil || counts[model] != 1 {
		t.Fatalf("counts: %v %v", counts, err)
	}
}
