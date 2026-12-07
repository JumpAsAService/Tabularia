package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/flowgit"
)

// What the bug hunt of the flows' draft, tests and Git found (docs/specs/flow-publish.md,
// flow-tests.md, flow-git.md, flow-git-follow.md): the editor's Run of a flow with control
// nodes runs the draft; a test of another flow is not found; a test's rows leave the storage
// with it; a folder holding flows from Git keeps its name; a stuck commit can be skipped; a
// followed file is never matched by an id of another installation; a path that holds another
// flow's file now starts that flow again.

func TestTheEditorsRunRunsTheDraftAndRunNowThePublishedVersion(t *testing.T) {
	w := newTrashWorld(t)
	id := w.draftFlow("Draft run")
	// never published: Run now is refused, the editor's Run is not
	if rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/flows/%d/run-now", id), nil); rec.Code != http.StatusConflict {
		t.Fatalf("run now of a flow never published: %d %s", rec.Code, rec.Body)
	}
	rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/flows/%d/run-now?draft=1", id), nil)
	if rec.Code != http.StatusOK && rec.Code != http.StatusAccepted && rec.Code != http.StatusCreated {
		t.Fatalf("the editor's run: %d %s", rec.Code, rec.Body)
	}
	if n := w.count(`SELECT count(*) FROM runs WHERE flow_id = $1 AND kind = 'orchestration' AND trigger_type = 'editor'`, id); n != 1 {
		t.Fatal("the editor's run is not marked as the editor's")
	}
	flow, err := loadDraftJobFlow(context.Background(), w.db, id)
	if err != nil || flow == nil || flow.Unpublished {
		t.Fatalf("the draft as the orchestrator loads it: %+v %v", flow, err)
	}
}

func TestATestOfAnotherFlowIsNotFoundAndItsRowsLeaveTheStorage(t *testing.T) {
	w := newTrashWorld(t)
	a, b := w.draftFlow("A"), w.draftFlow("B")
	sources := `{"s": {"bucket": "data-prep", "key": "out/flow-tests/f1-s-aa.parquet", "rows": 2, "columns": []}}`
	test := w.mk("flow_tests", row{"flow_id": a, "name": "t", "node_id": "o", "sources": sources, "expectations": "[]"})
	if rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/flows/%d/tests/run", b), map[string]any{"test_id": test}); rec.Code != http.StatusNotFound {
		t.Fatalf("a test of another flow: %d %s", rec.Code, rec.Body)
	}
	if rec := w.call(w.editor, http.MethodDelete, fmt.Sprintf("/flow-tests/%d", test), nil); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if n := w.count(`SELECT count(*) FROM pending_blob_deletions WHERE key = 'out/flow-tests/f1-s-aa.parquet'`); n != 1 {
		t.Fatal("a deleted test's rows stay in the storage")
	}
	// a flow to the trash: its tests' rows wait for the item's days; restored, they stay
	w.mk("flow_tests", row{"flow_id": a, "name": "u", "node_id": "o", "sources": strings.ReplaceAll(sources, "aa", "bb"),
		"expectations": "[]"})
	if rec := w.call(w.editor, http.MethodDelete, fmt.Sprintf("/flows/%d", a), nil); rec.Code != http.StatusNoContent {
		t.Fatalf("delete the flow: %d %s", rec.Code, rec.Body)
	}
	if n := w.count(`SELECT count(*) FROM pending_blob_deletions WHERE key = 'out/flow-tests/f1-s-bb.parquet' AND reason = $1`,
		flowTestsReason(a)); n != 1 {
		t.Fatal("the rows of a flow in the trash are not queued for its days")
	}
	if w.on() {
		item := w.item("flow", a)
		if rec := w.call(w.admin, http.MethodPost, fmt.Sprintf("/trash/%d/restore", item), map[string]any{}); rec.Code != http.StatusOK {
			t.Fatalf("restore: %d %s", rec.Code, rec.Body)
		}
		if n := w.count(`SELECT count(*) FROM pending_blob_deletions WHERE reason = $1`, flowTestsReason(a)); n != 0 {
			t.Fatal("a restored flow's test rows are still queued for deletion")
		}
	}
}

func TestAFolderHoldingFlowsFromGitKeepsItsNameAndPlace(t *testing.T) {
	w := newTrashWorld(t)
	id := w.draftFlow("Followed")
	if _, err := w.db.Exec(w.ctx, `UPDATE flows SET git_managed = true WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if rec := w.call(w.admin, http.MethodPatch, fmt.Sprintf("/projects/%d", w.folder), map[string]any{"name": "Renamed"}); rec.Code != http.StatusConflict ||
		!strings.Contains(rec.Body.String(), "come from Git") {
		t.Fatalf("rename: %d %s", rec.Code, rec.Body)
	}
	// its description is not its path
	if rec := w.call(w.admin, http.MethodPatch, fmt.Sprintf("/projects/%d", w.folder), map[string]any{"description": "x"}); rec.Code != http.StatusOK {
		t.Fatalf("description: %d %s", rec.Code, rec.Body)
	}
}

func TestAStuckCommitIsSkippedAndTheOthersGoOn(t *testing.T) {
	t.Setenv("GIT__WRITER_ID", "test-writer") // the test world has no key to print
	w := newTrashWorld(t)
	dir := gitBare(t)
	w.gitOn(t, dir)
	first := w.mk("git_outbox", row{"kind": "write", "path": "tabularia/F/a.tabularia-flow.json", "content": "{}", "message": "a",
		"created_at": time.Now().UTC(), "attempts": 4, "last_error": "pre-receive hook declined"})
	w.mk("git_outbox", row{"kind": "write", "path": "tabularia/F/b.tabularia-flow.json", "content": "{}", "message": "b",
		"created_at": time.Now().UTC()})
	rec := w.call(w.admin, http.MethodGet, "/admin/git", nil)
	var out GitSettingsOut
	if json.Unmarshal(rec.Body.Bytes(), &out) != nil || out.FirstWaiting == nil || out.FirstWaiting.ID != first {
		t.Fatalf("the first waiting: %s", rec.Body)
	}
	if rec := w.call(w.editor, http.MethodPost, "/admin/git/skip", map[string]any{}); rec.Code != http.StatusForbidden {
		t.Fatalf("an editor skips: %d", rec.Code)
	}
	if rec := w.call(w.admin, http.MethodPost, "/admin/git/skip", map[string]any{}); rec.Code != http.StatusOK {
		t.Fatalf("skip: %d %s", rec.Code, rec.Body)
	}
	if err := w.gitRound(t); err != nil {
		t.Fatal(err)
	}
	if _, ok := gitFileAt(t, dir, "tabularia/F/b.tabularia-flow.json"); !ok {
		t.Fatal("the commit behind the skipped one is not written")
	}
	if _, ok := gitFileAt(t, dir, "tabularia/F/a.tabularia-flow.json"); ok {
		t.Fatal("the skipped commit is written")
	}
	if _, ok := gitFileAt(t, dir, "tabularia/"+flowgit.WriterFile); !ok {
		t.Fatal("the folder does not name its writer")
	}
}

func TestAFollowedReferenceIsNeverMatchedByAnotherInstallationsID(t *testing.T) {
	w := newTrashWorld(t)
	dir := gitBare(t)
	w.followOn(t, dir)
	sandbox := w.mk("projects", row{"name": "Sandbox"})
	// the id the file names is this installation's «Warehouse» of another folder; the one of the
	// file's folder is another
	wrong := w.mk("connections", row{"name": "Warehouse", "project_id": sandbox, "db_type": "postgresql", "host": "a.x.test"})
	prod := w.mk("projects", row{"name": "Prod"})
	right := w.mk("connections", row{"name": "Warehouse", "project_id": prod, "db_type": "postgresql", "host": "b.x.test"})
	def := fmt.Sprintf(`{"nodes": [{"id": "o", "type": "output", "data": {"destType": "database", "connectionId": %d, "table": "t", "mode": "append"}}], "edges": []}`, wrong)
	ref := map[string]any{"ref": fmt.Sprintf("connection:%d", wrong), "kind": "connection", "id": wrong, "name": "Warehouse",
		"folder": []string{"Prod"}, "type": "postgresql"}
	commitTo(t, dir, flowgit.Change{Kind: "write", Path: "tabularia/Sales/Load.tabularia-flow.json", Content: followFile(t, "Load", 5, def, ref)})
	w.followRound(t)
	f := w.flowAt(t, []string{"Sales"}, "Load")
	if f == nil || !strings.Contains(f.Definition, fmt.Sprintf(`"connectionId":%d`, right)) {
		t.Fatalf("matched by its id, not by its name and folder: %+v", f)
	}
}

func TestAPathHoldingAnotherFlowsFileStartsThatFlow(t *testing.T) {
	w := newTrashWorld(t)
	dir := gitBare(t)
	w.followOn(t, dir)
	path := "tabularia/Sales/X.tabularia-flow.json"
	commitTo(t, dir, flowgit.Change{Kind: "write", Path: path, Content: followFile(t, "X", 5, fmt.Sprintf(followPlain, "b"))},
		flowgit.Change{Kind: "write", Path: "tabularia/Sales/Other.tabularia-flow.json", Content: followFile(t, "Other", 9, fmt.Sprintf(followPlain, "o"))})
	w.followRound(t)
	b := w.flowAt(t, []string{"Sales"}, "X")
	if b == nil {
		t.Fatal("X not applied")
	}
	// where it is written, flow 3 took the name X and the file, flow 5's file moved to «X (5)»
	commitTo(t, dir, flowgit.Change{Kind: "write", Path: path, Content: followFile(t, "X", 3, fmt.Sprintf(followPlain, "a"))},
		flowgit.Change{Kind: "write", Path: "tabularia/Sales/X (5).tabularia-flow.json", Content: followFile(t, "X", 5, fmt.Sprintf(followPlain, "b"))})
	w.followRound(t)
	// flow 5 here keeps its definition (it moved with its file); flow 3 is another flow
	if n := w.count(`SELECT count(*) FROM flows WHERE id = $1 AND published_definition LIKE '%"b"%'`, b.ID); n != 1 {
		t.Fatal("the flow whose file moved took another flow's definition")
	}
	if n := w.count(`SELECT count(*) FROM flows WHERE git_managed AND published_definition LIKE '%"a"%' AND id <> $1`, b.ID); n != 1 {
		t.Fatal("the flow now on the path is not a flow of its own")
	}
}
