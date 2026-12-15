package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

// Published semantic models written to Git (docs/specs/semantic-model-git.md, step 2): with Git off nothing is
// queued; a publication queues the commit of the model's file in its own transaction, with its author, at the
// path the model's folder and name give; a publication that changes nothing in the file makes no commit; a
// rename, a move and a folder's rename move the file; the trash removes it and a restore writes it again; the
// «every object» entry holds flows and models in one folder; an unreachable repository keeps the entries waiting.

func (w *semanticWorld) publishAs(t *testing.T, id int64) {
	t.Helper()
	rec := w.call(w.editor, http.MethodPost, w.path(id, "/publish"), nil)
	w.status(rec.Body, http.StatusOK, rec.Code)
}

func (w *semanticWorld) modelFile(folder string, name string) string {
	return fmt.Sprintf("tabularia/%s/%s.tabularia-semantic-model.json", folder, name)
}

func TestWithGitOffAModelPublicationQueuesNothing(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.create(w.editor, w.folder, "Quiet", w.model(nil))
	w.publishAs(t, m.ID)
	if n := w.count(`SELECT count(*) FROM git_outbox`); n != 0 {
		t.Fatalf("%d entries queued with Git off", n)
	}
	if err := w.gitRound(t); err != nil {
		t.Fatalf("a round with Git off: %v", err)
	}
}

func TestAModelPublicationIsACommitOfItsFile(t *testing.T) {
	w := newSemanticWorld(t)
	dir := gitBare(t)
	w.gitOn(t, dir)
	folder := gitName(w.folderName(t))
	m := w.create(w.editor, w.folder, "Vendite: Italia/Nord", w.model(nil))
	// a draft is never written
	if n := w.count(`SELECT count(*) FROM git_outbox`); n != 0 {
		t.Fatalf("a draft queued %d entries", n)
	}
	w.publishAs(t, m.ID)
	want := w.modelFile(folder, "Vendite: Italia_Nord")
	if n := w.count(`SELECT count(*) FROM git_outbox WHERE kind = 'write' AND flow_id IS NULL AND path = $1 AND done_at IS NULL`, want); n != 1 {
		t.Fatalf("the publication's entry is not queued at %s", want)
	}
	if err := w.gitRound(t); err != nil {
		t.Fatal(err)
	}
	commits := gitCommits(t, dir)
	if len(commits) != 1 || !strings.HasPrefix(commits[0].Message, "Publish «Vendite: Italia/Nord»\n\nSemantic model: Vendite: Italia/Nord\nVersion: 1\nFile: "+want) ||
		commits[0].Author.Name != authorName(w.editor) || commits[0].Author.Email != w.editor.Email || commits[0].Committer.Name != "Tabularia" {
		t.Fatalf("%+v", commits)
	}
	body, ok := gitFileAt(t, dir, want)
	if !ok {
		t.Fatal("the file is not in the repository")
	}
	file := portableMap(t, []byte(body))
	if file["format"] != "tabularia.semantic-model" || file["model"].(map[string]any)["name"] != "Vendite: Italia/Nord" ||
		file["exported_from"].(map[string]any)["model_id"] != fmt.Sprint(m.ID) {
		t.Fatalf("the file: %s", body)
	}
	// the file is what the export gives for that version
	exported := w.call(w.editor, http.MethodGet, w.path(m.ID, "/export?version=1"), nil)
	// (but for the version of the application, which the file in Git does not carry: an upgrade would rewrite them all)
	wantFile := portableMap(t, exported.Body.Bytes())
	delete(wantFile["exported_from"].(map[string]any), "app_version")
	haveFile := portableMap(t, []byte(body))
	if _, has := haveFile["exported_from"].(map[string]any)["app_version"]; has || !reflect.DeepEqual(wantFile, haveFile) {
		t.Fatalf("the file is not the export of the published version:\n%s\n%s", exported.Body, body)
	}
	if n := w.count(`SELECT count(*) FROM git_outbox WHERE done_at IS NOT NULL AND commit_sha = $1`, commits[0].Hash.String()); n != 1 {
		t.Fatal("the entry is not done with its commit")
	}

	// the same draft published again by the same person: no version, no entry
	w.publishAs(t, m.ID)
	if n := w.count(`SELECT count(*) FROM git_outbox`); n != 1 {
		t.Fatalf("%d entries after a publication that changes nothing", n)
	}
	// published by someone else: a version (its authority changes) with the same file: queued, and no commit is made
	rec := w.call(w.admin, http.MethodPost, w.path(m.ID, "/publish"), nil)
	w.status(rec.Body, http.StatusOK, rec.Code)
	if n := w.count(`SELECT count(*) FROM git_outbox`); n != 2 {
		t.Fatalf("%d entries after the second publisher's", n)
	}
	if err := w.gitRound(t); err != nil {
		t.Fatal(err)
	}
	if c := gitCommits(t, dir); len(c) != 1 {
		t.Fatalf("a publication that changes nothing in the file made %d commits", len(c))
	}
	if n := w.count(`SELECT count(*) FROM git_outbox WHERE done_at IS NULL`); n != 0 {
		t.Fatal("the entry that changed nothing is not done")
	}
	// changed and published: a second commit
	next := w.model(map[string]any{"measures": []any{map[string]any{"name": "Altro", "expression": "SUM([sales.amount])"}}})
	cur := w.read(w.call(w.admin, http.MethodGet, w.path(m.ID, ""), nil).Body)
	rec = w.call(w.editor, http.MethodPatch, w.path(m.ID, ""), map[string]any{"model": next, "base_hash": cur.DraftHash})
	w.status(rec.Body, http.StatusOK, rec.Code)
	if n := w.count(`SELECT count(*) FROM git_outbox`); n != 2 {
		t.Fatal("saving a draft queued a commit")
	}
	w.publishAs(t, m.ID)
	if err := w.gitRound(t); err != nil {
		t.Fatal(err)
	}
	if c := gitCommits(t, dir); len(c) != 2 || !strings.Contains(c[0].Message, "Version: 3") {
		t.Fatalf("%v", c)
	}
	if body, _ := gitFileAt(t, dir, want); !strings.Contains(body, "Altro") {
		t.Fatal("the new version is not in the file")
	}
}

func TestARenameAMoveAndTheTrashMoveTheFile(t *testing.T) {
	w := newSemanticWorld(t)
	dir := gitBare(t)
	w.gitOn(t, dir)
	folder := gitName(w.folderName(t))
	target := w.mk("projects", row{"name": "Target"})
	for _, c := range []string{"edit", "connect", "manage"} {
		w.mk("permissions", row{"project_id": target, "user_id": w.editor.ID, "capability": c})
	}
	m := w.create(w.editor, w.folder, "Vendite", w.model(nil))
	never := w.create(w.editor, w.folder, "Never published", w.model(nil))
	w.publishAs(t, m.ID)
	if err := w.gitRound(t); err != nil {
		t.Fatal(err)
	}
	first := w.modelFile(folder, "Vendite")
	if _, ok := gitFileAt(t, dir, first); !ok {
		t.Fatal("the first file")
	}
	// renamed: the file moves at once, in a commit of its own, with no new version; a model never published has none
	rec := w.call(w.editor, http.MethodPatch, w.path(never.ID, ""), map[string]any{"name": "Still never"})
	w.status(rec.Body, http.StatusOK, rec.Code)
	if n := w.count(`SELECT count(*) FROM git_outbox WHERE done_at IS NULL`); n != 0 {
		t.Fatalf("renaming a model never published queued %d entries", n)
	}
	rec = w.call(w.editor, http.MethodPatch, w.path(m.ID, ""), map[string]any{"name": "Ricavi"})
	w.status(rec.Body, http.StatusOK, rec.Code)
	if err := w.gitRound(t); err != nil {
		t.Fatal(err)
	}
	renamed := w.modelFile(folder, "Ricavi")
	if _, ok := gitFileAt(t, dir, first); ok {
		t.Fatal("the old file is still there")
	}
	if body, ok := gitFileAt(t, dir, renamed); !ok || !strings.Contains(body, `"name": "Ricavi"`) {
		t.Fatalf("the renamed file: %q", body)
	}
	if c := gitCommits(t, dir); len(c) != 2 || !strings.HasPrefix(c[0].Message, "Move «Ricavi»") || c[0].Author.Email != w.editor.Email {
		t.Fatalf("%v", c)
	}
	// a new description rewrites the file in place
	rec = w.call(w.editor, http.MethodPatch, w.path(m.ID, ""), map[string]any{"description": "the revenue"})
	w.status(rec.Body, http.StatusOK, rec.Code)
	if err := w.gitRound(t); err != nil {
		t.Fatal(err)
	}
	if body, _ := gitFileAt(t, dir, renamed); !strings.Contains(body, `"description": "the revenue"`) {
		t.Fatalf("the description is not in the file: %s", body)
	}
	if c := gitCommits(t, dir); len(c) != 3 || !strings.HasPrefix(c[0].Message, "Update the description of «Ricavi»") {
		t.Fatalf("%v", c)
	}
	// moved to another folder
	rec = w.call(w.editor, http.MethodPatch, w.path(m.ID, ""), map[string]any{"project_id": target})
	w.status(rec.Body, http.StatusOK, rec.Code)
	if err := w.gitRound(t); err != nil {
		t.Fatal(err)
	}
	moved := w.modelFile("Target", "Ricavi")
	if _, ok := gitFileAt(t, dir, renamed); ok {
		t.Fatal("the file stayed in the old folder")
	}
	if _, ok := gitFileAt(t, dir, moved); !ok {
		t.Fatal("the file is not in the new folder")
	}
	// the folder renamed: the files under it follow
	rec = w.call(w.editor, http.MethodPatch, fmt.Sprintf("/projects/%d", target), map[string]any{"name": "Renamed"})
	if rec.Code != http.StatusOK {
		t.Fatalf("folder rename: %d %s", rec.Code, rec.Body)
	}
	if err := w.gitRound(t); err != nil {
		t.Fatal(err)
	}
	inRenamed := w.modelFile("Renamed", "Ricavi")
	if _, ok := gitFileAt(t, dir, moved); ok {
		t.Fatal("the file stayed under the folder's old name")
	}
	if _, ok := gitFileAt(t, dir, inRenamed); !ok {
		t.Fatal("the file did not follow its folder")
	}
	// the trash removes it; a restore writes it again; a model never published has no file to remove
	for _, id := range []int64{never.ID, m.ID} {
		if rec := w.call(w.editor, http.MethodDelete, w.path(id, ""), nil); rec.Code != http.StatusNoContent && rec.Code != http.StatusOK {
			t.Fatalf("delete: %d %s", rec.Code, rec.Body)
		}
	}
	if n := w.count(`SELECT count(*) FROM git_outbox WHERE kind = 'remove' AND done_at IS NULL`); n != 1 {
		t.Fatalf("%d removals queued: only the published model had a file", n)
	}
	if err := w.gitRound(t); err != nil {
		t.Fatal(err)
	}
	if _, ok := gitFileAt(t, dir, inRenamed); ok {
		t.Fatal("a model in the trash keeps its file")
	}
	if w.on() {
		item := w.item("semantic_model", m.ID)
		if rec := w.call(w.admin, http.MethodPost, fmt.Sprintf("/trash/%d/restore", item), map[string]any{}); rec.Code != http.StatusOK {
			t.Fatalf("restore: %d %s", rec.Code, rec.Body)
		}
		if err := w.gitRound(t); err != nil {
			t.Fatal(err)
		}
		if _, ok := gitFileAt(t, dir, inRenamed); !ok {
			t.Fatal("a restored model's file is not written again")
		}
		// restored, a model never published has no file
		other := w.item("semantic_model", never.ID)
		before := w.count(`SELECT count(*) FROM git_outbox`)
		if rec := w.call(w.admin, http.MethodPost, fmt.Sprintf("/trash/%d/restore", other), map[string]any{}); rec.Code != http.StatusOK {
			t.Fatalf("restore: %d %s", rec.Code, rec.Body)
		}
		if w.count(`SELECT count(*) FROM git_outbox`) != before {
			t.Fatal("restoring a model never published queued a commit")
		}
	}
}

func TestEveryObjectNowHoldsFlowsAndModelsInOneFolderAndRemovesStaleFiles(t *testing.T) {
	w := newSemanticWorld(t)
	dir := gitBare(t)
	w.gitOn(t, dir)
	folder := gitName(w.folderName(t))
	flow := w.draftFlow("Same")
	if rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/flows/%d/publish", flow), map[string]any{}); rec.Code != http.StatusOK {
		t.Fatalf("publish: %d %s", rec.Code, rec.Body)
	}
	m := w.create(w.editor, w.folder, "Same", w.model(nil)) // a flow and a model of one name in one folder
	w.publishAs(t, m.ID)
	// two models whose names become one path
	a := w.create(w.editor, w.folder, "A/B", w.model(nil))
	b := w.create(w.editor, w.folder, "A_B", w.model(nil))
	w.publishAs(t, a.ID)
	w.publishAs(t, b.ID)
	draft := w.create(w.editor, w.folder, "Draft", w.model(nil))
	_ = draft
	if err := w.gitRound(t); err != nil {
		t.Fatal(err)
	}
	flowFile := fmt.Sprintf("tabularia/%s/Same.tabularia-flow.json", folder)
	modelFile := w.modelFile(folder, "Same")
	for _, p := range []string{flowFile, modelFile, w.modelFile(folder, "A_B"), fmt.Sprintf("tabularia/%s/A_B (%d).tabularia-semantic-model.json", folder, b.ID)} {
		if _, ok := gitFileAt(t, dir, p); !ok {
			t.Fatalf("%s is not in the repository", p)
		}
	}
	// a stale file of a model (it was renamed behind the queue's back) and one that is not Tabularia's own place
	if n := w.count(`UPDATE semantic_models SET name = 'Elsewhere' WHERE id = $1 RETURNING 1`, m.ID); n != 1 {
		t.Fatal("rename")
	}
	rec := w.call(w.admin, http.MethodPost, "/admin/git/write-all", nil)
	w.status(rec.Body, http.StatusOK, rec.Code)
	if n := w.count(`SELECT count(*) FROM git_outbox WHERE kind = 'all' AND done_at IS NULL`); n != 1 {
		t.Fatal("no «every object» entry")
	}
	if err := w.gitRound(t); err != nil {
		t.Fatal(err)
	}
	if _, ok := gitFileAt(t, dir, modelFile); ok {
		t.Fatal("a stale model file is still there after «every object»")
	}
	if _, ok := gitFileAt(t, dir, w.modelFile(folder, "Elsewhere")); !ok {
		t.Fatal("the model is not at its place")
	}
	if _, ok := gitFileAt(t, dir, flowFile); !ok {
		t.Fatal("«every object» removed a flow's file")
	}
	if _, ok := gitFileAt(t, dir, w.modelFile(folder, "Draft")); ok {
		t.Fatal("a model never published has a file")
	}
	// the panel counts the models that have a file
	rec = w.call(w.admin, http.MethodGet, "/admin/git", nil)
	var state struct {
		Published int64 `json:"models_published"`
		Waiting   int64 `json:"models_waiting"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &state); err != nil || state.Published != 3 || state.Waiting != 0 {
		t.Fatalf("%s", rec.Body)
	}
}

func TestAnUnreachableRepositoryNeverFailsAModelPublication(t *testing.T) {
	w := newSemanticWorld(t)
	w.mk("git_settings", row{"id": 1, "enabled": true, "url": "file:///nonexistent/repository.git", "branch": "main", "username": "git",
		"folder": "tabularia", "updated_at": nowNaive()})
	m := w.create(w.editor, w.folder, "Vendite", w.model(nil))
	w.publishAs(t, m.ID) // 200: the commit waits
	if err := w.gitRound(t); err == nil {
		t.Fatal("a round to nowhere says nothing")
	}
	if n := w.count(`SELECT count(*) FROM git_outbox WHERE done_at IS NULL AND attempts = 1 AND last_error IS NOT NULL`); n != 1 {
		t.Fatal("the entry does not keep its error")
	}
	rec := w.call(w.admin, http.MethodGet, "/admin/git", nil)
	var state struct {
		Waiting       int64 `json:"waiting"`
		ModelsWaiting int64 `json:"models_waiting"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &state); err != nil || state.Waiting != 1 || state.ModelsWaiting != 1 {
		t.Fatalf("%s", rec.Body)
	}
}

func TestTheCommitAndThePublicationAreOneTransaction(t *testing.T) {
	w := newSemanticWorld(t)
	dir := gitBare(t)
	w.gitOn(t, dir)
	m := w.create(w.editor, w.folder, "Vendite", w.model(nil))
	// what fails after the publication leaves it, with its entry
	semanticAfterPublish = func() error { return errors.New("after") }
	t.Cleanup(func() { semanticAfterPublish = nil })
	rec := w.call(w.editor, http.MethodPost, w.path(m.ID, "/publish"), nil)
	w.status(rec.Body, http.StatusInternalServerError, rec.Code)
	semanticAfterPublish = nil
	if w.count(`SELECT count(*) FROM semantic_model_versions WHERE model_id = $1`, m.ID) != 1 || w.count(`SELECT count(*) FROM git_outbox WHERE done_at IS NULL`) != 1 {
		t.Fatal("the publication and its entry are not both there")
	}
	// the queue refusing the entry takes the publication with it
	other := w.create(w.editor, w.folder, "Other", w.model(nil))
	for _, stmt := range []string{`CREATE FUNCTION git_outbox_refuses() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'no'; END $$`,
		`CREATE TRIGGER git_outbox_refuses BEFORE INSERT ON git_outbox FOR EACH ROW EXECUTE FUNCTION git_outbox_refuses()`} {
		if _, err := w.db.Exec(w.ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	rec = w.call(w.editor, http.MethodPost, w.path(other.ID, "/publish"), nil)
	w.status(rec.Body, http.StatusInternalServerError, rec.Code)
	if n := w.count(`SELECT count(*) FROM semantic_model_versions WHERE model_id = $1`, other.ID); n != 0 {
		t.Fatalf("%d versions of a publication whose commit could not be queued", n)
	}
}

// holds says whether the file at `path` is the file of the model called `name`.
func holds(t *testing.T, dir, path, name string) bool {
	t.Helper()
	body, ok := gitFileAt(t, dir, path)
	return ok && strings.Contains(body, fmt.Sprintf(`"name": %q`, name))
}

func TestTwoModelsOfOnePathNeverOverwriteEachOthersFile(t *testing.T) {
	w := newSemanticWorld(t)
	dir := gitBare(t)
	w.gitOn(t, dir)
	folder := gitName(w.folderName(t))
	plain := w.modelFile(folder, "A_B")
	a := w.create(w.editor, w.folder, "A/B", w.model(nil)) // the lower id
	b := w.create(w.editor, w.folder, "A_B", w.model(nil))
	withB := fmt.Sprintf("tabularia/%s/A_B (%d).tabularia-semantic-model.json", folder, b.ID)
	withA := fmt.Sprintf("tabularia/%s/A_B (%d).tabularia-semantic-model.json", folder, a.ID)
	round := func() {
		t.Helper()
		if err := w.gitRound(t); err != nil {
			t.Fatal(err)
		}
	}
	// published in the reverse order of the ids: the lower id takes the plain path, and the other's file moves away
	w.publishAs(t, b.ID)
	round()
	if !holds(t, dir, plain, "A_B") {
		t.Fatal("b alone has the plain path")
	}
	w.publishAs(t, a.ID)
	round()
	if !holds(t, dir, plain, "A/B") || !holds(t, dir, withB, "A_B") {
		t.Fatal("a took the plain path and b's file did not follow it")
	}
	// the one with the plain path goes to the trash: the other's file takes the plain path, and there is one file for it
	if rec := w.call(w.editor, http.MethodDelete, w.path(a.ID, ""), nil); rec.Code != http.StatusNoContent && rec.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	round()
	if !holds(t, dir, plain, "A_B") {
		t.Fatal("b did not take the plain path")
	}
	if _, ok := gitFileAt(t, dir, withB); ok {
		t.Fatal("two files for model b")
	}
	if w.on() {
		rec := w.call(w.admin, http.MethodPost, fmt.Sprintf("/trash/%d/restore", w.item("semantic_model", a.ID)), map[string]any{})
		w.status(rec.Body, http.StatusOK, rec.Code)
		round()
		if !holds(t, dir, plain, "A/B") || !holds(t, dir, withB, "A_B") {
			t.Fatal("a restored model takes its place back, and b's file follows")
		}
	}
	_ = withA
}

func TestARenameOntoATakenPathMovesTheOtherFile(t *testing.T) {
	w := newSemanticWorld(t)
	dir := gitBare(t)
	w.gitOn(t, dir)
	folder := gitName(w.folderName(t))
	x := w.create(w.editor, w.folder, "X", w.model(nil)) // id 1
	y := w.create(w.editor, w.folder, "A_B", w.model(nil))
	w.publishAs(t, x.ID)
	w.publishAs(t, y.ID)
	if err := w.gitRound(t); err != nil {
		t.Fatal(err)
	}
	rec := w.call(w.editor, http.MethodPatch, w.path(x.ID, ""), map[string]any{"name": "A/B"})
	w.status(rec.Body, http.StatusOK, rec.Code)
	if err := w.gitRound(t); err != nil {
		t.Fatal(err)
	}
	plain := w.modelFile(folder, "A_B")
	withY := fmt.Sprintf("tabularia/%s/A_B (%d).tabularia-semantic-model.json", folder, y.ID)
	if !holds(t, dir, plain, "A/B") || !holds(t, dir, withY, "A_B") {
		t.Fatal("x took the plain path and y's file did not follow it")
	}
	if _, ok := gitFileAt(t, dir, w.modelFile(folder, "X")); ok {
		t.Fatal("x's old file is still there")
	}
	// x renamed away again: y takes the plain path back, and its second file goes
	rec = w.call(w.editor, http.MethodPatch, w.path(x.ID, ""), map[string]any{"name": "X"})
	w.status(rec.Body, http.StatusOK, rec.Code)
	if err := w.gitRound(t); err != nil {
		t.Fatal(err)
	}
	if !holds(t, dir, plain, "A_B") || !holds(t, dir, w.modelFile(folder, "X"), "X") {
		t.Fatal("the files did not settle")
	}
	if _, ok := gitFileAt(t, dir, withY); ok {
		t.Fatal("two files for model y")
	}
}

func TestAFolderRenameMovesItsModelsInTheSameTransaction(t *testing.T) {
	w := newSemanticWorld(t)
	dir := gitBare(t)
	w.gitOn(t, dir)
	sub := w.mk("projects", row{"name": "Sub", "parent_id": w.folder})
	m := w.create(w.editor, sub, "Vendite", w.model(nil))
	w.publishAs(t, m.ID)
	if err := w.gitRound(t); err != nil {
		t.Fatal(err)
	}
	folder := gitName(w.folderName(t))
	rec := w.call(w.editor, http.MethodPatch, fmt.Sprintf("/projects/%d", sub), map[string]any{"name": "Renamed"})
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	// queued by the folder's own change: before any round
	if n := w.count(`SELECT count(*) FROM git_outbox WHERE done_at IS NULL AND old_path = $1`, fmt.Sprintf("tabularia/%s/Sub/Vendite.tabularia-semantic-model.json", folder)); n != 1 {
		t.Fatalf("%d entries for the move", n)
	}
}
