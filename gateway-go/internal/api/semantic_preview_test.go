package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/settings"
)

// The semantic models are a preview, switched off by default (docs/specs/semantic-models.md, «Preview switch»): what is
// refused with the switch off, that the recent objects and the next runs leave the models out, that a dashboard without a model is the same with the
// switch either way, and that the panel's value wins over the environment's.

// previewIs puts the switch as the panel would: the environment's value is `env`, and the panel, when `panel` is not nil,
// says its own on top.
func (w *semanticWorld) previewIs(env bool, panel *bool) {
	w.t.Helper()
	w.d.Config.Admin.SemanticPreview = env
	p := settings.New(w.d.Config, panel != nil, w.d.Log)
	if panel != nil {
		p.Apply(map[string]string{"semantic.preview_enabled": fmt.Sprint(*panel)})
	}
	w.d.Panel = p
}

func flag(b bool) *bool { return &b }

func (w *semanticWorld) refusedAsOff(what string, status int, body string) {
	w.t.Helper()
	var out struct{ Code, Detail string }
	if err := json.Unmarshal([]byte(body), &out); err != nil || status != http.StatusNotFound || out.Code != "semantic_preview_off" ||
		!strings.Contains(out.Detail, "work in progress, switched off on this installation") {
		w.t.Errorf("%s: %d %s", what, status, body)
	}
}

func TestWithThePreviewOffEveryRouteOfTheModelsAnswers404AndItsCode(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.published("Sales")
	id := m.ID
	w.previewIs(false, nil)

	for _, c := range []struct{ method, path string }{
		{http.MethodGet, fmt.Sprintf("/projects/%d/semantic-models", w.folder)},
		{http.MethodPost, fmt.Sprintf("/projects/%d/semantic-models", w.folder)},
		{http.MethodPost, fmt.Sprintf("/projects/%d/semantic-models/import", w.folder)},
		{http.MethodPatch, w.path(id, "")},
		{http.MethodDelete, w.path(id, "")},
		{http.MethodPost, w.path(id, "/publish")},
		{http.MethodPost, w.path(id, "/duplicate")},
		{http.MethodGet, w.path(id, "/export")},
		{http.MethodGet, w.path(id, "/versions")},
		{http.MethodPost, w.path(id, "/query")},
		{http.MethodPost, w.path(id, "/check")},
		{http.MethodPost, w.path(id, "/run")},
		{http.MethodGet, w.path(id, "/used-by")},
		{http.MethodGet, w.path(id, "/publish-impact")},
		{http.MethodGet, w.path(id, "/ask-as")},
	} {
		for _, who := range []string{"editor", "admin"} {
			user := w.editor
			if who == "admin" {
				user = w.admin
			}
			rec := w.call(user, c.method, c.path, map[string]any{})
			w.refusedAsOff(who+" "+c.method+" "+c.path, rec.Code, rec.Body.String())
		}
	}
	// the list and one model too, for an administrator as for anyone: whoever wants to see them switches the preview on
	for _, path := range []string{"/semantic-models", w.path(id, "")} {
		for _, u := range []*auth.User{w.editor, w.admin} {
			rec := w.call(u, http.MethodGet, path, nil)
			w.refusedAsOff(u.FullName+" GET "+path, rec.Code, rec.Body.String())
		}
	}
	// and the search does not find them
	if rec := w.call(w.admin, http.MethodGet, "/search?q=Sales", nil); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"semantic_model"`) {
		t.Errorf("search with the preview off: %d %s", rec.Code, rec.Body)
	}

	// switched on again, everything is as it was
	w.previewIs(true, nil)
	if rec := w.call(w.editor, http.MethodGet, w.path(id, ""), nil); rec.Code != http.StatusOK {
		t.Errorf("preview on: %d %s", rec.Code, rec.Body)
	}
	if rec := w.call(w.editor, http.MethodGet, w.path(id, "/versions"), nil); rec.Code != http.StatusOK {
		t.Errorf("preview on, versions: %d %s", rec.Code, rec.Body)
	}
}

func TestThePanelsValueOfThePreviewWinsOverTheEnvironments(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.published("Sales")
	get := func() int { return w.call(w.editor, http.MethodGet, w.path(m.ID, ""), nil).Code }
	for _, c := range []struct {
		env   bool
		panel *bool
		want  int
	}{
		{false, nil, http.StatusNotFound},
		{true, nil, http.StatusOK},
		{false, flag(true), http.StatusOK},
		{true, flag(false), http.StatusNotFound},
	} {
		w.previewIs(c.env, c.panel)
		if got := get(); got != c.want {
			t.Errorf("env %v, panel %v: %d, want %d", c.env, c.panel != nil && *c.panel, got, c.want)
		}
	}
}

func TestADatasetThatAsksAModelIsRefusedInWordsWithThePreviewOff(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.published("Sales")
	w.tilesEngine()
	id, content, version := w.object(w.editor, "dashboards", w.folder, "Board")
	if rec := w.save(w.editor, "dashboards", id, content, version, []any{modelDataset("d", m.ID, nil)}); rec.Code != http.StatusOK {
		t.Fatalf("preview on, save: %d %s", rec.Code, rec.Body)
	}
	on := w.call(w.editor, http.MethodPost, fmt.Sprintf("/dashboards/%d/data", id), map[string]any{})
	if on.Code != http.StatusOK {
		t.Fatalf("preview on, render: %d %s", on.Code, on.Body)
	}

	w.previewIs(false, nil)
	// a render: not a 500, the tile says why
	rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/dashboards/%d/data", id), map[string]any{})
	if rec.Code != http.StatusOK {
		t.Errorf("render with the preview off: %d %s", rec.Code, rec.Body)
	}
	if _, refused := w.tilesAsked(); !strings.Contains(fmt.Sprint(refused["d"]), "Semantic models are a work in progress, switched off on this installation") ||
		!strings.Contains(fmt.Sprint(refused["d"]), "model") {
		t.Errorf("the dataset is refused in words, said as a model's: %v", refused["d"])
	}
	// a save of a changed source: a problem of the dataset, said in words
	content, version = w.current(w.editor, "dashboards", id)
	rec = w.save(w.editor, "dashboards", id, content, version, []any{modelDataset("d", m.ID, map[string]any{"measures": []any{"Ricavi"}, "attributes": []any{}})})
	// (a problem of a dataset is told after its name, in lower case)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "semantic models are a work in progress, switched off on this installation") {
		t.Errorf("save with the preview off: %d %s", rec.Code, rec.Body)
	}
}

// listed is the `items` of a list route, as (kind, name) pairs in the order the route gives them.
func (w *semanticWorld) listed(u *auth.User, path string) []string {
	w.t.Helper()
	rec := w.call(u, http.MethodGet, path, nil)
	var out struct {
		Items []struct {
			Kind string `json:"kind"`
			Name string `json:"name"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); rec.Code != http.StatusOK || err != nil {
		w.t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
	}
	got := []string{}
	for _, it := range out.Items {
		got = append(got, it.Kind+":"+it.Name)
	}
	return got
}

func TestWithThePreviewOffNoModelIsListedInRecentOrNextRunsAndTheOthersStay(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.published("Sales")
	w.object(w.editor, "dashboards", w.folder, "Board")
	w.object(w.editor, "reports", w.folder, "Doc")
	if _, err := w.db.Exec(w.ctx, `UPDATE semantic_models SET run_schedule = '0 * * * *', next_run_at = now() + interval '1 hour',
		run_scheduled_by = $2 WHERE id = $1`, m.ID, w.editor.ID); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/explore/recent?limit=20", "/home/next-runs"} {
		for _, u := range []*auth.User{w.editor, w.admin} {
			w.previewIs(true, nil)
			on := w.listed(u, path)
			hasModel := func(l []string) bool {
				for _, x := range l {
					if strings.HasPrefix(x, "semantic:") {
						return true
					}
				}
				return false
			}
			// (the recent objects are the person's own: the administrator made none)
			if u == w.editor && !hasModel(on) {
				t.Fatalf("%s as %s, preview on: no model in %v", path, u.FullName, on)
			}
			w.previewIs(false, nil)
			off := w.listed(u, path)
			var want []string
			for _, x := range on {
				if !strings.HasPrefix(x, "semantic:") {
					want = append(want, x)
				}
			}
			if hasModel(off) || strings.Join(off, "|") != strings.Join(want, "|") {
				t.Errorf("%s as %s, preview off: %v, want %v", path, u.FullName, off, want)
			}
		}
	}
}

func TestADashboardWithNoModelIsTheSameWithThePreviewOnOrOff(t *testing.T) {
	w := newSemanticWorld(t)
	var seen []string
	for _, on := range []bool{true, false} {
		w.previewIs(on, nil)
		id, content, version := w.object(w.editor, "dashboards", w.folder, fmt.Sprintf("Plain %v", on))
		rec := w.save(w.editor, "dashboards", id, content, version, []any{})
		if rec.Code != http.StatusOK {
			t.Fatalf("on=%v: %d %s", on, rec.Code, rec.Body)
		}
		var got map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &got)
		c, _ := json.Marshal(got["content"])
		seen = append(seen, string(c))
	}
	if seen[0] != seen[1] {
		t.Errorf("a dashboard with no model differs with the switch:\n%s\n%s", seen[0], seen[1])
	}
}

func TestWithThePreviewOffAFlowGroupCellOfAModelDoesNotRunAndANewOneIsRefused(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.create(w.editor, w.folder, "Sales", w.materialized(w.folder, nil))
	w.publish(w.editor, m.ID)
	group := func(id int64) (int, string) {
		rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/projects/%d/flow-groups", w.folder), map[string]any{
			"name": fmt.Sprintf("G%d", time.Now().UnixNano()), "definition": map[string]any{"steps": []any{[]any{map[string]any{"kind": "semantic_model", "id": id}}}}})
		return rec.Code, rec.Body.String()
	}
	if code, b := group(m.ID); code != http.StatusCreated {
		t.Fatalf("preview on, a group with a cell of a model: %d %s", code, b)
	}
	w.previewIs(false, nil)
	// a new cell of a model is refused at the save
	if code, b := group(m.ID); code != http.StatusUnprocessableEntity || !strings.Contains(b, semanticPreviewOffText) || !strings.Contains(b, "semantic_preview_off") {
		t.Errorf("a new cell, preview off: %d %s", code, b)
	}
	// a cell already there fails in its own words, whichever way the group is run, and nothing is launched or asked
	parent := w.mk("runs", row{"kind": "orchestration", "status": "STARTED", "trigger_type": "manual", "launched_by": w.editor.ID,
		"task_id": "", "input_key": "", "output_bucket": "", "output_key": "", "publish_overwrite": false, "publish_description": "", "publish_sort_keys": "[]"})
	q := &queue{d: w.d, alive: map[int64]bool{parent: true}}
	cells := newGroupCells(w.d, parent, [][]*groupCell{{{kind: "semantic_model", id: m.ID}}})
	before := len(w.eng.calls("/semantic/readers"))
	why, err := q.semanticCell(w.ctx, parent, w.editor.ID, "manual", m.ID, cells, 0, 0, nil)
	if err != nil || !strings.Contains(why, semanticPreviewOffText) || !strings.Contains(why, "Sales") {
		t.Errorf("the cell: %q %v", why, err)
	}
	if n := w.count(`SELECT count(*) FROM runs WHERE semantic_model_id = $1`, m.ID); n != 0 {
		t.Errorf("%d runs of the model were made", n)
	}
	if after := len(w.eng.calls("/semantic/readers")); after != before {
		t.Errorf("the engine was asked about the model's readers")
	}
	// switched on again, it runs as before
	w.previewIs(true, nil)
	w.eng.tasksAre("SUCCESS")
	ctx, cancel := context.WithTimeout(w.ctx, 30*time.Second)
	defer cancel()
	if why, err = q.semanticCell(ctx, parent, w.editor.ID, "manual", m.ID, cells, 0, 0, nil); err != nil || why != "" {
		t.Errorf("preview on, the cell: %q %v", why, err)
	}
}

func TestWithThePreviewOffAPushmailOfADocumentThatReadsAModelIsRefusedWithoutAskingTheEngine(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.published("Sales")
	oid, content, version := w.object(w.editor, "reports", w.folder, "Sent report")
	if rec := w.save(w.editor, "reports", oid, content, version, []any{modelDataset("d", m.ID, nil)}); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	w.previewIs(false, nil)
	asked := func() int { return len(w.eng.calls("/semantic/covers")) + len(w.eng.calls("/semantic/describe")) }
	before := asked()
	var def any
	_ = json.Unmarshal([]byte(fmt.Sprintf(`{"steps": [[{"kind": "pushmail", "id": 1, "pushmail": {"to": ["a@x.test"], "reports": [{"reportId": %d, "fileName": "f"}]}}]]}`, oid)), &def)
	rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/projects/%d/flow-groups", w.folder), map[string]any{"name": "Monday", "definition": def})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), semanticPreviewOffText) {
		t.Errorf("a group that sends it: %d %s", rec.Code, rec.Body)
	}
	// the cell run by the queue says it too
	problems, err := w.d.pushmailErrors(w.ctx, w.editor, pyjsonObject(t, `{"to": ["a@x.test"], "reports": [{"reportId": `+fmt.Sprint(oid)+`, "fileName": "f"}]}`), nil)
	if err != nil || !strings.Contains(strings.Join(problems, "|"), semanticPreviewOffText) {
		t.Errorf("the gaps and the run: %v %v", problems, err)
	}
	if asked() != before {
		t.Errorf("the engine was asked while the preview is off")
	}
}

func TestWithThePreviewOffAFolderOfModelsSaysHowToMoveThem(t *testing.T) {
	w := newSemanticWorld(t)
	own := w.folderOf("Only models")
	w.create(w.admin, own, "Sales", w.model(nil))
	w.previewIs(false, nil)
	rec := w.call(w.admin, http.MethodDelete, fmt.Sprintf("/projects/%d", own), nil)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "semantic models") || !strings.Contains(rec.Body.String(), "preview switched on") {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}

func pyjsonObject(t *testing.T, text string) pyjson.Object {
	t.Helper()
	v, err := pyjson.Loads(text)
	if err != nil {
		t.Fatal(err)
	}
	return v.(pyjson.Object)
}
