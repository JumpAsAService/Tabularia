package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/config"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/semanticmodels"
)

// The semantic models' routes (docs/specs/semantic-models.md, piece 1) on a PostgreSQL the
// Python migrations made (gateway-go/scripts/test.sh): the life of a model from its draft to its
// versions, who may do what, the model's shape and its datasources, the trash, the search, the
// recent objects, the folder's delete check and the people who are deleted.

type semanticWorld struct {
	*trashWorld
	viewer, stranger *auth.User
	facts            int64 // a datasource everybody of the folder reads
	eng              *semanticEngine
}

func newSemanticWorld(t *testing.T) *semanticWorld {
	t.Helper()
	return semanticWorldOf(newTrashWorld(t))
}

func semanticWorldOf(w *trashWorld) *semanticWorld {
	modelRowsKept.reset() // the checks of clicks are kept for seconds, by process: a test counting the engine's calls starts from nothing
	s := &semanticWorld{trashWorld: w, viewer: w.user("viewer", false), stranger: w.user("stranger", false)}
	w.mk("permissions", row{"project_id": w.folder, "user_id": s.viewer.ID, "capability": "view"})
	s.facts = w.mk("datasources", row{"name": "sales", "project_id": w.folder})
	s.eng = newSemanticEngine(w.t, w.d)
	return s
}

// model is a model of the spec's shape over the datasource `facts`, with a dimension, an
// attribute, a measure and a hierarchy.
func (w *semanticWorld) model(extra map[string]any) map[string]any {
	m := map[string]any{
		"format": 1,
		"facts":  map[string]any{"alias": "sales", "datasource_id": w.facts},
		"tables": []any{map[string]any{"alias": "customer", "datasource_id": w.facts,
			"join": map[string]any{"from": "sales", "on": []any{[]any{"customer_id", "id"}}}}},
		"attributes":  []any{map[string]any{"name": "Cliente", "table": "customer", "column": "name"}},
		"hierarchies": []any{map[string]any{"name": "Geografia", "levels": []any{"Cliente"}}},
		"measures":    []any{map[string]any{"name": "Ricavi", "expression": "SUM([sales.amount])"}},
		"mode":        "live",
	}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

type semanticAnswer struct {
	ID               int64           `json:"id"`
	Name             string          `json:"name"`
	Description      string          `json:"description"`
	ProjectID        int64           `json:"project_id"`
	State            string          `json:"state"`
	PublishedVersion *int64          `json:"published_version"`
	PublishedBy      *string         `json:"published_by"`
	Editable         bool            `json:"editable"`
	Model            json.RawMessage `json:"model"`
	DraftHash        string          `json:"draft_hash"`
	Detail           string          `json:"detail"`
	Problems         []struct {
		Path    string `json:"path"`
		Item    string `json:"item"`
		Message string `json:"message"`
	} `json:"problems"`
}

func (w *semanticWorld) read(rec interface{ String() string }) semanticAnswer {
	w.t.Helper()
	var a semanticAnswer
	if err := json.Unmarshal([]byte(rec.String()), &a); err != nil {
		w.t.Fatalf("%v: %s", err, rec.String())
	}
	return a
}

func (w *semanticWorld) create(u *auth.User, folder int64, name string, model map[string]any) semanticAnswer {
	w.t.Helper()
	body := map[string]any{"name": name}
	if model != nil {
		body["model"] = model
	}
	rec := w.call(u, http.MethodPost, fmt.Sprintf("/projects/%d/semantic-models", folder), body)
	if rec.Code != http.StatusCreated {
		w.t.Fatalf("creating %q: %d %s", name, rec.Code, rec.Body)
	}
	return w.read(rec.Body)
}

func (w *semanticWorld) path(id int64, rest string) string {
	return fmt.Sprintf("/semantic-models/%d%s", id, rest)
}

func (w *semanticWorld) status(rec interface{ String() string }, code int, got int) {
	w.t.Helper()
	if got != code {
		w.t.Fatalf("status %d, want %d: %s", got, code, rec.String())
	}
}

func TestASemanticModelIsMadeEditedPublishedAndRestored(t *testing.T) {
	w := newSemanticWorld(t)

	// made empty: nothing to ask yet, not published, with no version
	m := w.create(w.editor, w.folder, "Sales", nil)
	if m.State != "draft" || m.PublishedVersion != nil || !m.Editable || m.ProjectID != w.folder || m.DraftHash == "" {
		t.Fatalf("a new model: %+v", m)
	}
	if n := w.count(`SELECT count(*) FROM semantic_model_versions WHERE model_id = $1`, m.ID); n != 0 {
		t.Fatalf("a new model has %d versions", n)
	}
	// its name is free once in a folder
	rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/projects/%d/semantic-models", w.folder), map[string]any{"name": "Sales"})
	w.status(rec.Body, http.StatusConflict, rec.Code)
	rec = w.call(w.editor, http.MethodPost, fmt.Sprintf("/projects/%d/semantic-models", w.folder), map[string]any{"name": "  "})
	w.status(rec.Body, http.StatusUnprocessableEntity, rec.Code)

	// there is nothing to publish in an empty draft
	rec = w.call(w.editor, http.MethodPost, w.path(m.ID, "/publish"), nil)
	w.status(rec.Body, http.StatusUnprocessableEntity, rec.Code)
	if got := w.read(rec.Body); len(got.Problems) != 1 || got.Problems[0].Path != "facts" {
		t.Fatalf("publishing an empty draft: %s", rec.Body)
	}

	// a draft is saved with the hash of the one that was opened
	draft := w.model(nil)
	rec = w.call(w.editor, http.MethodPatch, w.path(m.ID, ""), map[string]any{"model": draft})
	w.status(rec.Body, http.StatusUnprocessableEntity, rec.Code)
	rec = w.call(w.editor, http.MethodPatch, w.path(m.ID, ""), map[string]any{"model": draft, "base_hash": "not the hash"})
	w.status(rec.Body, http.StatusConflict, rec.Code)
	var stale struct {
		DraftHash string `json:"draft_hash"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &stale); err != nil || stale.DraftHash != m.DraftHash {
		t.Fatalf("the stale answer carries the hash of the draft there is: %s", rec.Body)
	}
	rec = w.call(w.editor, http.MethodPatch, w.path(m.ID, ""), map[string]any{"model": draft, "base_hash": m.DraftHash})
	w.status(rec.Body, http.StatusOK, rec.Code)
	saved := w.read(rec.Body)
	if saved.State != "draft" || saved.DraftHash == m.DraftHash || !strings.Contains(string(saved.Model), `"Ricavi"`) {
		t.Fatalf("the saved draft: %+v", saved)
	}
	// the same draft again changes nothing and is not stale
	rec = w.call(w.editor, http.MethodPatch, w.path(m.ID, ""), map[string]any{"model": draft, "base_hash": saved.DraftHash})
	w.status(rec.Body, http.StatusOK, rec.Code)

	// publish: version 1, whose authority is the publisher's
	rec = w.call(w.editor, http.MethodPost, w.path(m.ID, "/publish"), nil)
	w.status(rec.Body, http.StatusOK, rec.Code)
	pub := w.read(rec.Body)
	if pub.State != "published" || pub.PublishedVersion == nil || *pub.PublishedVersion != 1 || pub.PublishedBy == nil || *pub.PublishedBy != w.editor.Email {
		t.Fatalf("published: %+v", pub)
	}
	if n := w.count(`SELECT published_by FROM semantic_models WHERE id = $1`, m.ID); n != w.editor.ID {
		t.Fatalf("published_by: %d", n)
	}
	// publishing it again, unchanged, makes no version
	rec = w.call(w.editor, http.MethodPost, w.path(m.ID, "/publish"), nil)
	w.status(rec.Body, http.StatusOK, rec.Code)
	if n := w.count(`SELECT count(*) FROM semantic_model_versions WHERE model_id = $1`, m.ID); n != 1 {
		t.Fatalf("%d versions after publishing twice", n)
	}

	// edited since: modified, and what is published is what it was
	next := w.model(map[string]any{"measures": []any{
		map[string]any{"name": "Ricavi", "expression": "SUM([sales.amount])"}, map[string]any{"name": "Clienti", "expression": "COUNTDISTINCT([sales.customer_id])"}}})
	rec = w.call(w.editor, http.MethodPatch, w.path(m.ID, ""), map[string]any{"model": next, "base_hash": pub.DraftHash})
	w.status(rec.Body, http.StatusOK, rec.Code)
	if got := w.read(rec.Body); got.State != "modified" || *got.PublishedVersion != 1 {
		t.Fatalf("an edited draft: %+v", got)
	}
	rec = w.call(w.editor, http.MethodPost, w.path(m.ID, "/publish"), nil)
	w.status(rec.Body, http.StatusOK, rec.Code)
	if got := w.read(rec.Body); got.State != "published" || *got.PublishedVersion != 2 {
		t.Fatalf("published again: %+v", got)
	}

	// the versions, newest first, and one in full
	rec = w.call(w.viewer, http.MethodGet, w.path(m.ID, "/versions"), nil)
	w.status(rec.Body, http.StatusOK, rec.Code)
	var versions []struct {
		Version   int64   `json:"version"`
		Note      string  `json:"note"`
		CreatedBy *string `json:"created_by"`
		Published bool    `json:"published"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &versions); err != nil || len(versions) != 2 || versions[0].Version != 2 || !versions[0].Published ||
		versions[1].Version != 1 || versions[1].Published || versions[1].Note != "published" || versions[1].CreatedBy == nil || *versions[1].CreatedBy != w.editor.Email {
		t.Fatalf("the versions: %s", rec.Body)
	}
	rec = w.call(w.viewer, http.MethodGet, w.path(m.ID, "/versions/1"), nil)
	w.status(rec.Body, http.StatusOK, rec.Code)
	if strings.Contains(rec.Body.String(), `"Clienti"`) || !strings.Contains(rec.Body.String(), `"Ricavi"`) {
		t.Fatalf("version 1 in full: %s", rec.Body)
	}
	rec = w.call(w.viewer, http.MethodGet, w.path(m.ID, "/versions/9"), nil)
	w.status(rec.Body, http.StatusNotFound, rec.Code)

	// restored into the draft: the published version stays 2
	rec = w.call(w.editor, http.MethodPost, w.path(m.ID, "/versions/1/restore"), nil)
	w.status(rec.Body, http.StatusOK, rec.Code)
	if got := w.read(rec.Body); got.State != "modified" || *got.PublishedVersion != 2 || strings.Contains(string(got.Model), `"Clienti"`) {
		t.Fatalf("restored into the draft: %+v", got)
	}
	rec = w.call(w.editor, http.MethodPost, w.path(m.ID, "/versions/9/restore"), nil)
	w.status(rec.Body, http.StatusNotFound, rec.Code)
	if n := w.count(`SELECT count(*) FROM semantic_model_versions WHERE model_id = $1`, m.ID); n != 2 {
		t.Fatalf("a restore wrote a version: %d", n)
	}

	// renamed and described; a name taken is refused
	other := w.create(w.editor, w.folder, "Costs", nil)
	rec = w.call(w.editor, http.MethodPatch, w.path(other.ID, ""), map[string]any{"name": "Sales"})
	w.status(rec.Body, http.StatusConflict, rec.Code)
	rec = w.call(w.editor, http.MethodPatch, w.path(other.ID, ""), map[string]any{"name": " Expenses ", "description": " the costs "})
	w.status(rec.Body, http.StatusOK, rec.Code)
	if got := w.read(rec.Body); got.Name != "Expenses" || got.Description != "the costs" {
		t.Fatalf("renamed: %+v", got)
	}
	// a field the route does not read is refused
	rec = w.call(w.editor, http.MethodPatch, w.path(other.ID, ""), map[string]any{"published_version": 3})
	w.status(rec.Body, http.StatusUnprocessableEntity, rec.Code)
	rec = w.call(w.editor, http.MethodPost, fmt.Sprintf("/projects/%d/semantic-models", w.folder), map[string]any{"name": "x", "project_id": w.folder})
	w.status(rec.Body, http.StatusUnprocessableEntity, rec.Code)

	// the lists
	rec = w.call(w.viewer, http.MethodGet, fmt.Sprintf("/projects/%d/semantic-models", w.folder), nil)
	w.status(rec.Body, http.StatusOK, rec.Code)
	var listed []semanticAnswer
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil || len(listed) != 2 || listed[0].Name != "Expenses" || listed[1].Name != "Sales" ||
		listed[1].State != "modified" || listed[1].Editable || listed[0].Model != nil {
		t.Fatalf("the folder's list: %s", rec.Body)
	}
	rec = w.call(w.admin, http.MethodGet, "/semantic-models", nil)
	w.status(rec.Body, http.StatusOK, rec.Code)
}

func TestWhatIsWrongWithAModelIsSaidAtItsElementAndWhatIsNotReadableIsRefused(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.create(w.editor, w.folder, "Sales", nil)

	// a shape problem is one entry per element
	bad := w.model(map[string]any{"tables": []any{map[string]any{"alias": "customer", "datasource_id": w.facts,
		"join": map[string]any{"from": "ghost", "on": []any{[]any{"a", "b"}}}}},
		"measures": []any{map[string]any{"name": "Ricavi", "expression": ""}}})
	rec := w.call(w.editor, http.MethodPatch, w.path(m.ID, ""), map[string]any{"model": bad, "base_hash": m.DraftHash})
	w.status(rec.Body, http.StatusUnprocessableEntity, rec.Code)
	got := w.read(rec.Body)
	paths := map[string]bool{}
	for _, p := range got.Problems {
		paths[p.Path] = true
	}
	if !paths["tables[0].join.from"] || !paths["measures[0].expression"] || len(got.Problems) != 2 {
		t.Fatalf("the problems: %s", rec.Body)
	}
	if n := w.count(`SELECT count(*) FROM semantic_models WHERE id = $1 AND draft = $2`, m.ID, string(semanticmodels.Skeleton())); n != 1 {
		t.Fatal("a draft with errors was stored")
	}

	// a datasource that is not there, one in a folder the editor cannot read: said alike
	hidden := w.mk("projects", row{"name": "Hidden"})
	secret := w.mk("datasources", row{"name": "payroll", "project_id": hidden})
	for _, id := range []int64{secret, 987654} {
		wrong := w.model(map[string]any{"facts": map[string]any{"alias": "sales", "datasource_id": id}})
		rec = w.call(w.editor, http.MethodPatch, w.path(m.ID, ""), map[string]any{"model": wrong, "base_hash": m.DraftHash})
		w.status(rec.Body, http.StatusUnprocessableEntity, rec.Code)
		got = w.read(rec.Body)
		if len(got.Problems) != 1 || got.Problems[0].Path != "facts.datasource_id" || strings.Contains(got.Problems[0].Message, "payroll") {
			t.Fatalf("a datasource of %d: %s", id, rec.Body)
		}
	}
	// the row rules' datasource too, and the folder a materialized model writes to
	wrong := w.model(map[string]any{"attributes": []any{map[string]any{"name": "Cliente", "table": "customer", "column": "name"}},
		"row_rules": []any{map[string]any{"attribute": "Cliente", "permissions": map[string]any{"datasource_id": secret, "who": "u", "value": "v"}}},
		"mode":      "materialized", "materialized": map[string]any{"name": "wide", "project_id": hidden}})
	rec = w.call(w.editor, http.MethodPatch, w.path(m.ID, ""), map[string]any{"model": wrong, "base_hash": m.DraftHash})
	w.status(rec.Body, http.StatusUnprocessableEntity, rec.Code)
	got = w.read(rec.Body)
	if len(got.Problems) != 2 || got.Problems[0].Path != "materialized.project_id" || got.Problems[1].Path != "row_rules[0].permissions.datasource_id" {
		t.Fatalf("the rules' datasource and the folder: %s", rec.Body)
	}
	// an administrator reads and writes everywhere
	rec = w.call(w.admin, http.MethodPatch, w.path(m.ID, ""), map[string]any{"model": wrong, "base_hash": m.DraftHash})
	w.status(rec.Body, http.StatusOK, rec.Code)

	// a body over the limit is refused before it is read
	huge := map[string]any{"name": "huge", "model": map[string]any{"format": 1, "description": strings.Repeat("x", 1<<21)}}
	rec = w.call(w.editor, http.MethodPost, fmt.Sprintf("/projects/%d/semantic-models", w.folder), huge)
	w.status(rec.Body, http.StatusRequestEntityTooLarge, rec.Code)
}

func TestWhoMayDoWhatWithASemanticModel(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.create(w.editor, w.folder, "Sales", w.model(nil))
	if rec := w.call(w.editor, http.MethodPost, w.path(m.ID, "/publish"), nil); rec.Code != http.StatusOK {
		t.Fatalf("publish: %d %s", rec.Code, rec.Body)
	}
	other := w.mk("projects", row{"name": "Other"})

	type call struct {
		name, method, path string
		body               any
	}
	reads := []call{
		{"get", http.MethodGet, w.path(m.ID, ""), nil},
		{"versions", http.MethodGet, w.path(m.ID, "/versions"), nil},
		{"one version", http.MethodGet, w.path(m.ID, "/versions/1"), nil},
	}
	writes := []call{
		{"save", http.MethodPatch, w.path(m.ID, ""), map[string]any{"description": "x"}},
		{"rename", http.MethodPatch, w.path(m.ID, ""), map[string]any{"name": "Renamed"}},
		{"move", http.MethodPatch, w.path(m.ID, ""), map[string]any{"project_id": other}},
		{"publish", http.MethodPost, w.path(m.ID, "/publish"), nil},
		{"restore", http.MethodPost, w.path(m.ID, "/versions/1/restore"), nil},
		{"duplicate", http.MethodPost, w.path(m.ID, "/duplicate"), nil},
		{"delete", http.MethodDelete, w.path(m.ID, ""), nil},
	}
	// VIEW reads, and does not write
	for _, c := range reads {
		if rec := w.call(w.viewer, c.method, c.path, c.body); rec.Code != http.StatusOK {
			t.Errorf("%s as a viewer: %d %s", c.name, rec.Code, rec.Body)
		}
	}
	for _, c := range writes {
		if rec := w.call(w.viewer, c.method, c.path, c.body); rec.Code != http.StatusForbidden {
			t.Errorf("%s as a viewer: %d %s", c.name, rec.Code, rec.Body)
		}
	}
	// whoever cannot see the folder gets the 404 of a model that does not exist, on every route
	missing := w.call(w.stranger, http.MethodGet, w.path(m.ID+1000, ""), nil)
	for _, c := range append(append([]call{}, reads...), writes...) {
		rec := w.call(w.stranger, c.method, c.path, c.body)
		if rec.Code != http.StatusNotFound || rec.Body.String() != missing.Body.String() {
			t.Errorf("%s as a stranger: %d %s (a model that is not there: %s)", c.name, rec.Code, rec.Body, missing.Body)
		}
	}
	// the folder's list and creation
	if rec := w.call(w.stranger, http.MethodGet, fmt.Sprintf("/projects/%d/semantic-models", w.folder), nil); rec.Code != http.StatusForbidden {
		t.Errorf("the folder's list as a stranger: %d", rec.Code)
	}
	if rec := w.call(w.viewer, http.MethodPost, fmt.Sprintf("/projects/%d/semantic-models", w.folder), map[string]any{"name": "x"}); rec.Code != http.StatusForbidden {
		t.Errorf("creating as a viewer: %d", rec.Code)
	}
	if rec := w.call(w.editor, http.MethodGet, fmt.Sprintf("/projects/%d/semantic-models", 987654), nil); rec.Code != http.StatusNotFound {
		t.Errorf("the list of a folder that does not exist: %d", rec.Code)
	}
	// the overall list holds only what is seen
	for u, want := range map[*auth.User]int{w.viewer: 1, w.editor: 1, w.stranger: 0, w.admin: 1} {
		rec := w.call(u, http.MethodGet, "/semantic-models", nil)
		var all []semanticAnswer
		if err := json.Unmarshal(rec.Body.Bytes(), &all); err != nil || len(all) != want {
			t.Errorf("the list as %s: %s", u.FullName, rec.Body)
		}
	}
	// a move needs EDIT on the destination too; an editor of both may
	if rec := w.call(w.editor, http.MethodPatch, w.path(m.ID, ""), map[string]any{"project_id": other}); rec.Code != http.StatusForbidden {
		t.Errorf("moving to a folder with no EDIT: %d %s", rec.Code, rec.Body)
	}
	if rec := w.call(w.editor, http.MethodPatch, w.path(m.ID, ""), map[string]any{"project_id": 987654}); rec.Code != http.StatusNotFound {
		t.Errorf("moving to a folder that is not there: %d %s", rec.Code, rec.Body)
	}
	w.mk("permissions", row{"project_id": other, "user_id": w.editor.ID, "capability": "edit"})
	rec := w.call(w.editor, http.MethodPatch, w.path(m.ID, ""), map[string]any{"project_id": other})
	w.status(rec.Body, http.StatusOK, rec.Code)
	if got := w.read(rec.Body); got.ProjectID != other {
		t.Errorf("moved: %+v", got)
	}
	// and the viewer, who had VIEW only on the first folder, no longer sees it
	if rec := w.call(w.viewer, http.MethodGet, w.path(m.ID, ""), nil); rec.Code != http.StatusNotFound {
		t.Errorf("the viewer after the move: %d", rec.Code)
	}
	// a name taken in the destination refuses the move
	w.create(w.editor, w.folder, "Sales", nil)
	rec = w.call(w.editor, http.MethodPatch, w.path(m.ID, ""), map[string]any{"project_id": w.folder})
	w.status(rec.Body, http.StatusConflict, rec.Code)
}

func TestWhoMovesASemanticModelReadsWhatItReadsAndTextsAreChecked(t *testing.T) {
	w := newSemanticWorld(t)
	// a model an administrator made and published over a datasource the editor cannot read
	secret := w.mk("projects", row{"name": "Secret"})
	hidden := w.mk("datasources", row{"name": "salaries", "project_id": secret})
	m := w.create(w.admin, w.folder, "Pay", w.model(map[string]any{"facts": map[string]any{"alias": "sales", "datasource_id": hidden}}))
	if rec := w.call(w.admin, http.MethodPost, w.path(m.ID, "/publish"), nil); rec.Code != http.StatusOK {
		t.Fatalf("publish: %d %s", rec.Code, rec.Body)
	}
	other := w.mk("projects", row{"name": "Other"})
	w.mk("permissions", row{"project_id": other, "user_id": w.editor.ID, "capability": "edit"})
	// the editor renames it (no data changes hands) but does not move it: the publisher's
	// authority would go to the readers of another folder
	rec := w.call(w.editor, http.MethodPatch, w.path(m.ID, ""), map[string]any{"name": "Payroll"})
	w.status(rec.Body, http.StatusOK, rec.Code)
	rec = w.call(w.editor, http.MethodPatch, w.path(m.ID, ""), map[string]any{"project_id": other})
	w.status(rec.Body, http.StatusUnprocessableEntity, rec.Code)
	if strings.Contains(rec.Body.String(), "salaries") {
		t.Errorf("the refusal names the datasource: %s", rec.Body)
	}
	if got := w.call(w.admin, http.MethodGet, w.path(m.ID, ""), nil); w.read(got.Body).ProjectID != w.folder {
		t.Errorf("moved all the same: %s", got.Body)
	}
	// the administrator, who reads it, moves it
	rec = w.call(w.admin, http.MethodPatch, w.path(m.ID, ""), map[string]any{"project_id": other})
	w.status(rec.Body, http.StatusOK, rec.Code)

	// a folder id no folder can have is a folder not found, not a failure
	own := w.create(w.editor, w.folder, "Mine", nil)
	rec = w.call(w.editor, http.MethodPatch, w.path(own.ID, ""), map[string]any{"project_id": int64(3000000000)})
	w.status(rec.Body, http.StatusNotFound, rec.Code)
	// a NUL in a name or a description, bytes that are not UTF-8 in the model: 422s
	for _, body := range []map[string]any{{"name": "a\x00b"}, {"description": "a\x00b"}} {
		rec = w.call(w.editor, http.MethodPatch, w.path(own.ID, ""), body)
		w.status(rec.Body, http.StatusUnprocessableEntity, rec.Code)
	}
}

func TestACopyOfASemanticModelIsADraftOfItsOwn(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.create(w.editor, w.folder, "Sales", w.model(nil))
	if rec := w.call(w.editor, http.MethodPost, w.path(m.ID, "/publish"), nil); rec.Code != http.StatusOK {
		t.Fatalf("publish: %d %s", rec.Code, rec.Body)
	}
	w.exec(`UPDATE semantic_models SET materialized_datasource_id = $2, run_schedule = '0 3 * * *' WHERE id = $1`, m.ID, w.facts)

	rec := w.call(w.editor, http.MethodPost, w.path(m.ID, "/duplicate"), nil)
	w.status(rec.Body, http.StatusCreated, rec.Code)
	cp := w.read(rec.Body)
	if cp.ID == m.ID || cp.Name != "Sales (1)" || cp.State != "draft" || cp.PublishedVersion != nil || cp.ProjectID != w.folder {
		t.Fatalf("the copy: %+v", cp)
	}
	if string(cp.Model) != string(m.Model) && !strings.Contains(string(cp.Model), `"Ricavi"`) {
		t.Fatalf("the copy's draft: %s", cp.Model)
	}
	var published *int64
	var materialized *int64
	var schedule *string
	if err := w.db.QueryRow(w.ctx, `SELECT published_by, materialized_datasource_id, run_schedule FROM semantic_models WHERE id = $1`, cp.ID).Scan(&published, &materialized, &schedule); err != nil ||
		published != nil || materialized != nil || schedule != nil {
		t.Fatalf("the copy kept what is the original's: %v %v %v %v", published, materialized, schedule, err)
	}
	if n := w.count(`SELECT count(*) FROM semantic_model_versions WHERE model_id = $1`, cp.ID); n != 0 {
		t.Fatalf("the copy has %d versions", n)
	}
	if n := w.count(`SELECT owner_id FROM semantic_models WHERE id = $1`, cp.ID); n != w.editor.ID {
		t.Fatalf("the copy's owner: %d", n)
	}
	// a second copy takes the next name
	rec = w.call(w.editor, http.MethodPost, w.path(m.ID, "/duplicate"), nil)
	w.status(rec.Body, http.StatusCreated, rec.Code)
	if got := w.read(rec.Body); got.Name != "Sales (2)" {
		t.Fatalf("the second copy: %+v", got)
	}
}

func TestDeletingASemanticModelTakesItsVersionsAndLeavesItsRuns(t *testing.T) {
	trashOnAndOff(t, func(tw *trashWorld) {
		w := semanticWorldOf(tw)
		m := w.create(w.editor, w.folder, "Sales", w.model(nil))
		hash := m.DraftHash
		for i := 1; i <= 2; i++ {
			draft := w.model(map[string]any{"measures": []any{map[string]any{"name": fmt.Sprint("Measure ", i), "expression": "COUNT()"}}})
			rec := w.call(w.editor, http.MethodPatch, w.path(m.ID, ""), map[string]any{"model": draft, "base_hash": hash})
			if rec.Code != http.StatusOK {
				t.Fatalf("saving the draft %d: %d %s", i, rec.Code, rec.Body)
			}
			hash = w.read(rec.Body).DraftHash
			if rec := w.call(w.editor, http.MethodPost, w.path(m.ID, "/publish"), nil); rec.Code != http.StatusOK {
				t.Fatalf("publish: %d %s", rec.Code, rec.Body)
			}
		}
		w.exec(`UPDATE semantic_models SET run_schedule = '0 3 * * *', run_scheduled_by = $2, next_run_at = '2030-01-01T03:00:00' WHERE id = $1`, m.ID, w.editor.ID)
		for i := 0; i < 3; i++ {
			w.mk("runs", row{"semantic_model_id": m.ID, "status": "SUCCESS"})
		}
		w.create(w.editor, w.folder, "Costs", nil)
		versions := int(w.count(`SELECT count(*) FROM semantic_model_versions WHERE model_id = $1`, m.ID))
		if versions != 2 {
			t.Fatalf("%d versions before the delete", versions)
		}

		rec, got := w.doing(w.editor, http.MethodDelete, w.path(m.ID, ""), nil)
		w.leaves(rec, got, http.StatusNoContent, left{
			removed: map[string]int{"semantic_models": 1, "semantic_model_versions": versions},
			cut:     map[string]int{"runs.semantic_model_id": 3},
			added:   map[string]int{"audit_logs": 1},
		})
		if rec := w.call(w.editor, http.MethodGet, w.path(m.ID, ""), nil); rec.Code != http.StatusNotFound {
			t.Fatalf("a deleted model is still there: %d", rec.Code)
		}
		w.restored("semantic_model", m.ID, left{added: map[string]int{"audit_logs": 2}})
		if w.on() {
			if rec := w.call(w.editor, http.MethodGet, w.path(m.ID, "/versions"), nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"published"`) {
				t.Fatalf("the restored model's versions: %d %s", rec.Code, rec.Body)
			}
			if n := w.count(`SELECT count(*) FROM runs WHERE semantic_model_id = $1`, m.ID); n != 3 {
				t.Fatalf("its runs are tied to it again: %d", n)
			}
		}
	})
}

func TestASemanticModelIsSearchedAndRecentAndKeepsItsFolder(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.create(w.editor, w.folder, "Findable model", w.model(nil))

	kinds := func(u *auth.User) []string {
		hits, err := searchHits(w.ctx, w.d, &auth.Principal{User: *u}, "findable model")
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, h := range hits {
			out = append(out, fmt.Sprintf("%s:%d", h.Kind, h.ID))
		}
		return out
	}
	want := fmt.Sprintf("semantic_model:%d", m.ID)
	for _, u := range []*auth.User{w.editor, w.viewer, w.admin} {
		if got := kinds(u); len(got) != 1 || got[0] != want {
			t.Errorf("search as %s: %v", u.FullName, got)
		}
	}
	if got := kinds(w.stranger); len(got) != 0 {
		t.Errorf("search as a stranger: %v", got)
	}

	recent := func(u *auth.User) []RecentItem {
		rec := w.call(u, http.MethodGet, "/explore/recent?limit=20", nil)
		w.status(rec.Body, http.StatusOK, rec.Code)
		var out RecentOut
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		var mine []RecentItem
		for _, it := range out.Items {
			if it.Kind == "semantic" && it.ID == m.ID {
				mine = append(mine, it)
			}
		}
		return mine
	}
	if got := recent(w.editor); len(got) != 1 || got[0].Name != "Findable model" || got[0].ProjectID != w.folder {
		t.Errorf("recent for the owner: %v", got)
	}
	if got := recent(w.viewer); len(got) != 0 {
		t.Errorf("recent for a person who touched nothing: %v", got)
	}
	// whoever published a version has touched it
	w.exec(`INSERT INTO semantic_model_versions (model_id, version, content, note, created_at, created_by) VALUES ($1, 1, '{}', 'published', now(), $2)`, m.ID, w.viewer.ID)
	if got := recent(w.viewer); len(got) != 1 {
		t.Errorf("recent for the author of a version: %v", got)
	}
	w.exec(`DELETE FROM semantic_model_versions WHERE model_id = $1`, m.ID)

	// a folder that holds a model cannot be deleted
	alone := w.mk("projects", row{"name": "Only models"})
	w.create(w.admin, alone, "Alone", nil)
	refusal, err := removeFolder(w.ctx, w.d, w.admin, alone, true)
	if err != nil || refusal == nil || refusal.Status != http.StatusConflict || refusal.Detail != "The folder contains semantic models: move or delete them first" {
		t.Errorf("delete of a folder with a model: %v %v", refusal, err)
	}
}

// What points at a person is emptied when they are deleted: the owner, the publisher, the author
// of a version and the schedule's.
func TestTheSemanticModelsOfADeletedPersonLoseTheirName(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.create(w.editor, w.folder, "Sales", w.model(nil))
	if rec := w.call(w.editor, http.MethodPost, w.path(m.ID, "/publish"), nil); rec.Code != http.StatusOK {
		t.Fatalf("publish: %d %s", rec.Code, rec.Body)
	}
	w.exec(`UPDATE semantic_models SET run_scheduled_by = $2 WHERE id = $1`, m.ID, w.editor.ID)
	if err := removeUser(w.ctx, w.d, &userRow{User: *w.editor}); err != nil {
		t.Fatalf("deleting a person who owns models: %v", err)
	}
	if n := w.count(`SELECT count(*) FROM semantic_models WHERE id = $1 AND owner_id IS NULL AND published_by IS NULL
		AND run_scheduled_by IS NULL AND published_version = 1`, m.ID); n != 1 {
		t.Errorf("the model after the delete of its people: %d", n)
	}
	if n := w.count(`SELECT count(*) FROM semantic_model_versions WHERE model_id = $1 AND created_by IS NULL`, m.ID); n != 1 {
		t.Errorf("the version after the delete of its author: %d", n)
	}
}

func TestTheSemanticModelRoutesAreRegistered(t *testing.T) {
	routes := map[string]bool{}
	for _, r := range Routes(&Deps{Config: &config.Config{}}) {
		routes[r.Method+" "+r.Pattern] = true
	}
	for _, want := range []string{
		"GET /semantic-models", "GET /projects/{project_id}/semantic-models", "POST /projects/{project_id}/semantic-models",
		"GET /semantic-models/{model_id}", "PATCH /semantic-models/{model_id}", "DELETE /semantic-models/{model_id}",
		"POST /semantic-models/{model_id}/publish", "POST /semantic-models/{model_id}/duplicate",
		"GET /semantic-models/{model_id}/versions", "GET /semantic-models/{model_id}/versions/{version}",
		"POST /semantic-models/{model_id}/versions/{version}/restore",
		"POST /semantic-models/{model_id}/query", "POST /semantic-models/{model_id}/check",
		"GET /semantic-models/{model_id}/rule-writers", "GET /semantic-models/{model_id}/ask-as",
	} {
		if !routes[want] {
			t.Errorf("missing route %s", want)
		}
	}
	// piece 6: the model's run, its runs and its schedule
	for _, want := range []string{"POST /semantic-models/{model_id}/run", "GET /semantic-models/{model_id}/runs",
		"PUT /semantic-models/{model_id}/schedule"} {
		if !routes[want] {
			t.Errorf("missing route %s", want)
		}
	}
}

func TestTheListOfModelsSaysTheModeOfThePublishedVersion(t *testing.T) {
	w := newSemanticWorld(t)
	draft := w.create(w.editor, w.folder, "Never published", w.model(nil))
	live := w.create(w.editor, w.folder, "Live", w.model(nil))
	mat := w.create(w.editor, w.folder, "Materialized", w.materialized(w.folder, nil))
	w.eng.tasksAre("SUCCESS")
	w.publish(w.editor, live.ID)
	w.publish(w.editor, mat.ID)
	// the draft of a published model changes mode: the list still says the published version's
	if rec := w.call(w.editor, http.MethodPatch, w.path(live.ID, ""), map[string]any{
		"model": w.materialized(w.folder, nil), "base_hash": w.read(w.call(w.editor, http.MethodGet, w.path(live.ID, ""), nil).Body).DraftHash}); rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	for _, path := range []string{"/semantic-models", fmt.Sprintf("/projects/%d/semantic-models", w.folder)} {
		var rows []struct {
			ID   int64   `json:"id"`
			Mode *string `json:"mode"`
		}
		rec := w.call(w.viewer, http.MethodGet, path, nil)
		if err := json.Unmarshal(rec.Body.Bytes(), &rows); err != nil {
			t.Fatal(err)
		}
		got := map[int64]string{}
		for _, r := range rows {
			if r.Mode == nil {
				got[r.ID] = "null"
			} else {
				got[r.ID] = *r.Mode
			}
		}
		if got[draft.ID] != "null" || got[live.ID] != "live" || got[mat.ID] != "materialized" {
			t.Errorf("%s: %v", path, got)
		}
	}
	var det struct {
		Mode *string `json:"mode"`
	}
	_ = json.Unmarshal(w.call(w.viewer, http.MethodGet, w.path(mat.ID, ""), nil).Body.Bytes(), &det)
	if det.Mode == nil || *det.Mode != "materialized" {
		t.Errorf("the detail's mode: %v", det.Mode)
	}
}

func TestAPublicationWithTheHashOfTheDraftLookedAtRefusesADraftSavedSince(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.create(w.editor, w.folder, "Hashed", w.model(nil))
	w.eng.tasksAre("SUCCESS")
	// someone else saves another draft: the publication that looked at the first is a 409 that says the new hash
	other := w.model(map[string]any{"measures": []any{map[string]any{"name": "Ricavi", "expression": "SUM([sales.amount])"}, map[string]any{"name": "Costi", "expression": "SUM([sales.cost])"}}})
	if rec := w.call(w.editor, http.MethodPatch, w.path(m.ID, ""), map[string]any{"model": other, "base_hash": m.DraftHash}); rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	rec := w.call(w.editor, http.MethodPost, w.path(m.ID, "/publish"), map[string]any{"base_hash": m.DraftHash})
	var stale struct {
		Detail    string `json:"detail"`
		DraftHash string `json:"draft_hash"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &stale)
	if rec.Code != http.StatusConflict || stale.DraftHash == "" || stale.DraftHash == m.DraftHash {
		t.Fatalf("a stale hash: %d %s", rec.Code, rec.Body)
	}
	if n := w.count(`SELECT count(*) FROM semantic_model_versions WHERE model_id = $1`, m.ID); n != 0 {
		t.Errorf("a version was made: %d", n)
	}
	// the current hash publishes; so does no body at all, and an unknown field is refused
	if rec = w.call(w.editor, http.MethodPost, w.path(m.ID, "/publish"), map[string]any{"base_hash": stale.DraftHash}); rec.Code != http.StatusOK {
		t.Fatalf("the current hash: %d %s", rec.Code, rec.Body)
	}
	if rec = w.call(w.editor, http.MethodPost, w.path(m.ID, "/publish"), map[string]any{"nope": 1}); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("an unknown field: %d %s", rec.Code, rec.Body)
	}
}
