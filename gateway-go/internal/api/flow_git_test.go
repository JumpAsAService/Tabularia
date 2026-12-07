package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/transport/client"
	"github.com/go-git/go-git/v5/plumbing/transport/server"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/flowgit"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/secret"
)

// Flows written to Git (docs/specs/flow-git.md). What is defended: with Git off nothing is
// queued; a publication queues its commit in its own transaction, with its author and message;
// the loop writes the queue in order to the repository (a bare repository in a temporary folder,
// reached through go-git's server in this process); a rename moves the file, the trash removes
// it and a restore writes it again; two flows of one name in a folder do not share a file;
// «every flow» mirrors the published ones; an unreachable repository keeps the entries waiting
// with the error; the token is never answered.

func gitBare(t *testing.T) string {
	t.Helper()
	client.InstallProtocol("file", server.NewClient(server.DefaultLoader))
	dir := filepath.Join(t.TempDir(), "flows.git")
	if _, err := git.PlainInit(dir, true); err != nil {
		t.Fatal(err)
	}
	return dir
}

// gitOn switches Git on as the settings' row says it, bypassing the form (whose URL must be https).
func (w *trashWorld) gitOn(t *testing.T, dir string) {
	t.Helper()
	w.mk("git_settings", row{"id": 1, "enabled": true, "url": "file://" + dir, "branch": "main", "username": "git",
		"folder": "tabularia", "updated_at": time.Now().UTC()})
}

func gitCommits(t *testing.T, dir string) []*object.Commit {
	t.Helper()
	repo, err := git.PlainOpen(dir)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := repo.Reference(plumbing.NewBranchReferenceName("main"), true)
	if err != nil {
		return nil
	}
	it, err := repo.Log(&git.LogOptions{From: ref.Hash()})
	if err != nil {
		t.Fatal(err)
	}
	var out []*object.Commit
	_ = it.ForEach(func(c *object.Commit) error { out = append(out, c); return nil })
	return out
}

func gitFileAt(t *testing.T, dir, p string) (string, bool) {
	t.Helper()
	got, err := flowgit.Read(context.Background(), flowgit.Remote{URL: "file://" + dir, Branch: "main"}, p)
	if err != nil {
		return "", false
	}
	return string(got), true
}

func (w *trashWorld) gitRound(t *testing.T) error {
	t.Helper()
	return gitRound(context.Background(), w.d, time.Now().UTC())
}

func (w *trashWorld) folderName(t *testing.T) string {
	t.Helper()
	var name string
	if err := w.d.DB.QueryRow(context.Background(), `SELECT name FROM projects WHERE id = $1`, w.folder).Scan(&name); err != nil {
		t.Fatal(err)
	}
	return name
}

func TestWithGitOffAPublicationQueuesNothing(t *testing.T) {
	w := newTrashWorld(t)
	id := w.draftFlow("Quiet")
	if rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/flows/%d/publish", id), map[string]any{}); rec.Code != http.StatusOK {
		t.Fatalf("publish: %d %s", rec.Code, rec.Body)
	}
	if n := w.count(`SELECT count(*) FROM git_outbox`); n != 0 {
		t.Fatalf("%d entries queued with Git off", n)
	}
	if err := w.gitRound(t); err != nil {
		t.Fatalf("a round with Git off: %v", err)
	}
}

func TestPublicationsBecomeCommitsInOrder(t *testing.T) {
	w := newTrashWorld(t)
	dir := gitBare(t)
	w.gitOn(t, dir)
	id := w.draftFlow("Orders: daily/clean")
	if rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/flows/%d/publish", id), map[string]any{"message": "first cut"}); rec.Code != http.StatusOK {
		t.Fatalf("publish: %d %s", rec.Code, rec.Body)
	}
	want := fmt.Sprintf("tabularia/%s/Orders: daily_clean.tabularia-flow.json", gitName(w.folderName(t)))
	if n := w.count(`SELECT count(*) FROM git_outbox WHERE kind = 'write' AND flow_id = $1 AND path = $2 AND done_at IS NULL`, id, want); n != 1 {
		t.Fatalf("the publication's entry is not queued at %s", want)
	}
	if n := w.count(`SELECT count(*) FROM flows WHERE id = $1 AND git_path = $2`, id, want); n != 1 {
		t.Fatal("the flow does not know where its file is")
	}
	if err := w.gitRound(t); err != nil {
		t.Fatal(err)
	}
	commits := gitCommits(t, dir)
	if len(commits) != 1 || !strings.HasPrefix(commits[0].Message, "first cut\n\nFlow: Orders: daily/clean\nVersion: ") ||
		commits[0].Author.Name != authorName(w.editor) || commits[0].Author.Email != w.editor.Email || commits[0].Committer.Name != "Tabularia" {
		t.Fatalf("%+v", commits)
	}
	file, ok := gitFileAt(t, dir, want)
	var parsed map[string]any
	if !ok || json.Unmarshal([]byte(file), &parsed) != nil || parsed["format"] != "tabularia.flow" {
		t.Fatalf("the file: %q", file)
	}
	if n := w.count(`SELECT count(*) FROM git_outbox WHERE done_at IS NOT NULL AND commit_sha = $1`, commits[0].Hash.String()); n != 1 {
		t.Fatal("the entry is not done with its commit")
	}
	if n := w.count(`SELECT count(*) FROM git_settings WHERE last_commit = $1 AND last_error IS NULL`, commits[0].Hash.String()); n != 1 {
		t.Fatal("the settings do not say the latest commit")
	}
	// renamed: the file moves at once (a commit of its own); published again: its new version
	if rec := w.call(w.editor, http.MethodPatch, fmt.Sprintf("/flows/%d", id), map[string]any{"name": "Orders v2"}); rec.Code != http.StatusOK {
		t.Fatalf("rename: %d %s", rec.Code, rec.Body)
	}
	w.mustDraftChange(t, id)
	if rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/flows/%d/publish", id), map[string]any{}); rec.Code != http.StatusOK {
		t.Fatalf("publish again: %d %s", rec.Code, rec.Body)
	}
	if err := w.gitRound(t); err != nil {
		t.Fatal(err)
	}
	moved := fmt.Sprintf("tabularia/%s/Orders v2.tabularia-flow.json", gitName(w.folderName(t)))
	if _, ok := gitFileAt(t, dir, want); ok {
		t.Fatal("the old file is still there")
	}
	if _, ok := gitFileAt(t, dir, moved); !ok {
		t.Fatal("the moved file is not there")
	}
	if c := gitCommits(t, dir); len(c) != 3 || !strings.HasPrefix(c[0].Message, "Publish «Orders v2»") ||
		!strings.HasPrefix(c[1].Message, "Move «Orders v2»") {
		t.Fatalf("%v", c)
	}
	// to the trash: removed; restored: written again
	if rec := w.call(w.editor, http.MethodDelete, fmt.Sprintf("/flows/%d", id), nil); rec.Code != http.StatusNoContent && rec.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if err := w.gitRound(t); err != nil {
		t.Fatal(err)
	}
	if _, ok := gitFileAt(t, dir, moved); ok {
		t.Fatal("a flow in the trash keeps its file")
	}
	if w.on() {
		item := w.item("flow", id)
		if rec := w.call(w.admin, http.MethodPost, fmt.Sprintf("/trash/%d/restore", item), map[string]any{}); rec.Code != http.StatusOK {
			t.Fatalf("restore: %d %s", rec.Code, rec.Body)
		}
		if err := w.gitRound(t); err != nil {
			t.Fatal(err)
		}
		if _, ok := gitFileAt(t, dir, moved); !ok {
			t.Fatal("a restored flow's file is not written again")
		}
	}
}

// mustDraftChange saves a draft that differs from the published version.
func (w *trashWorld) mustDraftChange(t *testing.T, id int64) {
	t.Helper()
	if n := w.count(`UPDATE flows SET definition = replace(definition, '"nodes"', '"note": "changed", "nodes"') WHERE id = $1 RETURNING 1`, id); n != 1 {
		t.Fatal("the draft not changed")
	}
}

func TestTwoFlowsOfOneNameDoNotShareAFileAndEveryFlowMirrors(t *testing.T) {
	w := newTrashWorld(t)
	dir := gitBare(t)
	w.gitOn(t, dir)
	a, b := w.draftFlow("Twin"), w.draftFlow("Twin")
	unpublished := w.draftFlow("Never published")
	for _, id := range []int64{a, b} {
		if rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/flows/%d/publish", id), map[string]any{}); rec.Code != http.StatusOK {
			t.Fatalf("publish: %d %s", rec.Code, rec.Body)
		}
	}
	folder := gitName(w.folderName(t))
	first := fmt.Sprintf("tabularia/%s/Twin.tabularia-flow.json", folder)
	second := fmt.Sprintf("tabularia/%s/Twin (%d).tabularia-flow.json", folder, b)
	if n := w.count(`SELECT count(*) FROM flows WHERE (id = $1 AND git_path = $2) OR (id = $3 AND git_path = $4)`, a, first, b, second); n != 2 {
		t.Fatal("two flows of one name share a path")
	}
	if err := w.gitRound(t); err != nil {
		t.Fatal(err)
	}
	// a file put there by hand, and every flow written anew: the folder holds the published ones
	if _, err := flowgit.Apply(context.Background(), flowgit.Remote{URL: "file://" + dir, Branch: "main"},
		[]flowgit.Change{{Kind: "write", Path: "tabularia/stray.tabularia-flow.json", Content: []byte("{}"), Message: "by hand"},
			{Kind: "write", Path: "README.md", Content: []byte("theirs"), Message: "readme"}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if rec := w.call(w.admin, http.MethodPost, "/admin/git/write-all", map[string]any{}); rec.Code != http.StatusOK {
		t.Fatalf("write-all: %d %s", rec.Code, rec.Body)
	}
	if err := w.gitRound(t); err != nil {
		t.Fatal(err)
	}
	for p, there := range map[string]bool{first: true, second: true, "README.md": true, "tabularia/stray.tabularia-flow.json": false,
		fmt.Sprintf("tabularia/%s/Never published.tabularia-flow.json", folder): false} {
		if _, ok := gitFileAt(t, dir, p); ok != there {
			t.Errorf("%s: there %v, want %v", p, ok, there)
		}
	}
	_ = unpublished
}

func TestAnUnreachableRepositoryKeepsTheCommitsWaiting(t *testing.T) {
	w := newTrashWorld(t)
	w.gitOn(t, filepath.Join(t.TempDir(), "not-there.git"))
	id := w.draftFlow("Waiting")
	if rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/flows/%d/publish", id), map[string]any{}); rec.Code != http.StatusOK {
		t.Fatalf("publish: %d %s", rec.Code, rec.Body)
	}
	if err := w.gitRound(t); err == nil {
		t.Fatal("a round with no repository says nothing")
	}
	if n := w.count(`SELECT count(*) FROM git_outbox WHERE done_at IS NULL AND attempts = 1 AND next_try_at IS NOT NULL AND last_error <> ''`); n != 1 {
		t.Fatal("the entry does not wait with its error")
	}
	// waiting: the next round does not try before its time
	if err := w.gitRound(t); err != nil {
		t.Fatalf("a round before the entry's time: %v", err)
	}
	var out GitSettingsOut
	rec := w.call(w.admin, http.MethodGet, "/admin/git", nil)
	if json.Unmarshal(rec.Body.Bytes(), &out) != nil || out.Waiting != 1 || out.LastError == nil || out.NextTryAt == nil {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if rec := w.call(w.admin, http.MethodPost, "/admin/git/retry", map[string]any{}); rec.Code != http.StatusOK {
		t.Fatalf("retry: %d %s", rec.Code, rec.Body)
	}
	if n := w.count(`SELECT count(*) FROM git_outbox WHERE next_try_at IS NULL AND done_at IS NULL`); n != 1 {
		t.Fatal("retry does not make the entry due")
	}
}

func TestTheSettingsCheckTheFormAndNeverAnswerTheToken(t *testing.T) {
	w := newTrashWorld(t)
	f, err := secret.NewFernet("Vd3m7oIM2w3o2r6Y-ZbM6O1t3Qk3c7HnS0WBu6Mxx2E=") // a test key, not a secret of anything
	if err != nil {
		t.Fatal(err)
	}
	w.d.Fernet = f
	for body, sentence := range map[string]string{
		`{"enabled": true, "url": ""}`:                                                  "without the repository's URL",
		`{"enabled": true, "url": "http://git.example.com/a.git"}`:                      "must begin with https://",
		`{"enabled": true, "url": "https://me:tok@git.example.com/a.git"}`:              "must not hold a user name",
		`{"enabled": false, "url": "https://git.example.com/a.git", "branch": "a..b"}`:  "not a branch name",
		`{"enabled": false, "url": "https://git.example.com/a.git", "folder": "../up"}`: "path of names",
	} {
		var in map[string]any
		_ = json.Unmarshal([]byte(body), &in)
		if rec := w.call(w.admin, http.MethodPut, "/admin/git", in); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), sentence) {
			t.Errorf("%s: %d %s", body, rec.Code, rec.Body)
		}
	}
	// only an administrator changes them
	if rec := w.call(w.editor, http.MethodPut, "/admin/git", map[string]any{"enabled": false}); rec.Code != http.StatusForbidden {
		t.Fatalf("an editor: %d", rec.Code)
	}
	rec := w.call(w.admin, http.MethodPut, "/admin/git", map[string]any{"enabled": false, "url": "https://git.example.com/flows.git",
		"token": "a-token-not-of-anything"})
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "a-token-not-of-anything") || !strings.Contains(rec.Body.String(), `"token_set":true`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if n := w.count(`SELECT count(*) FROM git_settings WHERE token_encrypted IS NOT NULL AND token_encrypted <> 'a-token-not-of-anything'`); n != 1 {
		t.Fatal("the token is not kept encrypted")
	}
	// an empty token keeps the kept one; the audit never holds it
	if rec := w.call(w.admin, http.MethodPut, "/admin/git", map[string]any{"enabled": false, "url": "https://git.example.com/flows.git", "token": ""}); !strings.Contains(rec.Body.String(), `"token_set":true`) {
		t.Fatalf("%s", rec.Body)
	}
	if n := w.count(`SELECT count(*) FROM audit_logs WHERE action = 'git.settings' AND detail::text LIKE '%a-token-not-of-anything%'`); n != 0 {
		t.Fatal("the token is in the audit")
	}
	if n := w.count(`SELECT count(*) FROM audit_logs WHERE action = 'git.settings'`); n != 2 {
		t.Fatalf("%d audit entries", n)
	}
}

// A flow renamed and published with no change of its definition moves its file; a flow in the
// trash forgets its place, and restored after another flow took it, it does not remove that
// flow's file.
func TestARenameMovesTheFileAndARestoreNeverRemovesAnotherFlowsFile(t *testing.T) {
	w := newTrashWorld(t)
	if !w.on() {
		t.Skip("the trash is off")
	}
	dir := gitBare(t)
	w.gitOn(t, dir)
	folder := gitName(w.folderName(t))
	at := func(name string) string { return fmt.Sprintf("tabularia/%s/%s.tabularia-flow.json", folder, name) }
	a := w.draftFlow("Sales")
	publish := func(id int64) {
		t.Helper()
		if rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/flows/%d/publish", id), map[string]any{}); rec.Code != http.StatusOK {
			t.Fatalf("publish %d: %d %s", id, rec.Code, rec.Body)
		}
		if err := w.gitRound(t); err != nil {
			t.Fatal(err)
		}
	}
	publish(a)
	if rec := w.call(w.editor, http.MethodPatch, fmt.Sprintf("/flows/%d", a), map[string]any{"name": "Revenue"}); rec.Code != http.StatusOK {
		t.Fatalf("rename: %d %s", rec.Code, rec.Body)
	}
	publish(a) // nothing to publish, but its file moves
	if _, ok := gitFileAt(t, dir, at("Revenue")); !ok {
		t.Fatal("the renamed flow's file did not move")
	}
	if _, ok := gitFileAt(t, dir, at("Sales")); ok {
		t.Fatal("the old file is still there")
	}
	// to the trash; another «Revenue» takes the place; the first comes back
	if rec := w.call(w.editor, http.MethodDelete, fmt.Sprintf("/flows/%d", a), nil); rec.Code != http.StatusNoContent && rec.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	b := w.draftFlow("Revenue")
	publish(b)
	if rec := w.call(w.admin, http.MethodPost, fmt.Sprintf("/trash/%d/restore", w.item("flow", a)), map[string]any{}); rec.Code != http.StatusOK {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body)
	}
	if err := w.gitRound(t); err != nil {
		t.Fatal(err)
	}
	mine, ok := gitFileAt(t, dir, at("Revenue"))
	if !ok || !strings.Contains(mine, fmt.Sprintf(`"name": "Revenue"`)) {
		t.Fatal("the other flow's file was removed by the restore")
	}
	if _, ok := gitFileAt(t, dir, at(fmt.Sprintf("Revenue (%d)", a))); !ok {
		t.Fatal("the restored flow's file is not at its place with its id")
	}
	if n := w.count(`SELECT count(*) FROM git_outbox WHERE kind = 'write' AND flow_id = $1 AND old_path IS NOT NULL AND created_at >= (SELECT max(created_at) FROM git_outbox WHERE kind = 'remove')`, a); n != 0 {
		t.Fatal("the restore's entry removes an old place")
	}
}

// The tests of a flow go to the trash with it and come back with it.
func TestAFlowsTestsComeBackWithItFromTheTrash(t *testing.T) {
	w := newTrashWorld(t)
	if !w.on() {
		t.Skip("the trash is off")
	}
	id := w.draftFlow("Tested")
	w.mk("flow_tests", row{"flow_id": id, "name": "kept", "node_id": "o", "sources": "{}", "expectations": "[]",
		"created_at": time.Now().UTC(), "updated_at": time.Now().UTC()})
	if rec := w.call(w.editor, http.MethodDelete, fmt.Sprintf("/flows/%d", id), nil); rec.Code != http.StatusNoContent && rec.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if rec := w.call(w.admin, http.MethodPost, fmt.Sprintf("/trash/%d/restore", w.item("flow", id)), map[string]any{}); rec.Code != http.StatusOK {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body)
	}
	if n := w.count(`SELECT count(*) FROM flow_tests WHERE flow_id = $1 AND name = 'kept'`, id); n != 1 {
		t.Fatal("the flow's test did not come back")
	}
}

// The kept token goes only to the server it was entered for.
func TestTheKeptTokenGoesOnlyToItsServer(t *testing.T) {
	w := newTrashWorld(t)
	f, err := secret.NewFernet("Vd3m7oIM2w3o2r6Y-ZbM6O1t3Qk3c7HnS0WBu6Mxx2E=") // a test key, not a secret of anything
	if err != nil {
		t.Fatal(err)
	}
	w.d.Fernet = f
	if rec := w.call(w.admin, http.MethodPut, "/admin/git", map[string]any{"url": "https://git.example.com/a.git", "token": "kept-token"}); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	for _, path := range []string{"/admin/git", "/admin/git/check"} {
		method := http.MethodPut
		if path == "/admin/git/check" {
			method = http.MethodPost
		}
		rec := w.call(w.admin, method, path, map[string]any{"url": "https://elsewhere.example.net/a.git"})
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "enter the token again") {
			t.Errorf("%s to another server: %d %s", path, rec.Code, rec.Body)
		}
	}
	// the same server, another repository: the kept token is used
	if rec := w.call(w.admin, http.MethodPut, "/admin/git", map[string]any{"url": "https://git.example.com/b.git"}); rec.Code != http.StatusOK {
		t.Fatalf("the same server: %d %s", rec.Code, rec.Body)
	}
}
