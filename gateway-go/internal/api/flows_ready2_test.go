package api

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/flowgit"
)

// What the second bug hunt of the flows' draft, tests and Git found: a refused commit is the one
// the panel shows; a rename moves the file at once; a file written by another installation keeps
// its flow; an import trusts ids only of its own files; a flow a commit makes is not matched by
// its name elsewhere; a schedule's save keeps the draft; a save over a flow from Git is refused;
// the map finds the files naming an object whatever its name holds; unique needs its columns.

func TestARefusedCommitIsTheOneThePanelShows(t *testing.T) {
	t.Setenv("GIT__WRITER_ID", "test-writer")
	w := newTrashWorld(t)
	dir := gitBare(t)
	w.gitOn(t, dir)
	now := time.Now().UTC()
	good := w.mk("git_outbox", row{"kind": "write", "path": "tabularia/F/a.tabularia-flow.json", "content": "{}", "message": "a", "created_at": now})
	// a file under the path of a file: it cannot be written, and the push of the three fails
	bad := w.mk("git_outbox", row{"kind": "write", "path": "tabularia/F/a.tabularia-flow.json/x", "content": "{}", "message": "b", "created_at": now})
	after := w.mk("git_outbox", row{"kind": "write", "path": "tabularia/F/c.tabularia-flow.json", "content": "{}", "message": "c", "created_at": now})
	if err := w.gitRound(t); err != nil {
		t.Fatalf("the first one alone is written: %v", err)
	}
	if w.count(`SELECT count(*) FROM git_outbox WHERE id = $1 AND done_at IS NOT NULL`, good) != 1 {
		t.Fatal("the commit before the refused one is not written")
	}
	if err := w.gitRound(t); err == nil {
		t.Fatal("the refused commit was written")
	}
	if w.count(`SELECT count(*) FROM git_outbox WHERE id = $1 AND last_error IS NOT NULL AND done_at IS NULL`, bad) != 1 ||
		w.count(`SELECT count(*) FROM git_outbox WHERE id = $1 AND last_error IS NULL AND done_at IS NULL`, after) != 1 {
		t.Fatal("the error is not on the commit refused")
	}
	if rec := w.call(w.admin, http.MethodPost, "/admin/git/skip", map[string]any{}); rec.Code != http.StatusOK {
		t.Fatalf("skip: %d %s", rec.Code, rec.Body)
	}
	if err := w.gitRound(t); err != nil {
		t.Fatal(err)
	}
	if _, ok := gitFileAt(t, dir, "tabularia/F/c.tabularia-flow.json"); !ok {
		t.Fatal("the commit behind the skipped one is not written")
	}
}

func TestRenamingAPublishedFlowOrItsFolderMovesItsFile(t *testing.T) {
	t.Setenv("GIT__WRITER_ID", "test-writer")
	w := newTrashWorld(t)
	dir := gitBare(t)
	w.gitOn(t, dir)
	id := w.draftFlow("Sales")
	if rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/flows/%d/publish", id), map[string]any{}); rec.Code != http.StatusOK {
		t.Fatalf("publish: %d %s", rec.Code, rec.Body)
	}
	if err := w.gitRound(t); err != nil {
		t.Fatal(err)
	}
	folder := w.folderName(t)
	if rec := w.call(w.editor, http.MethodPatch, fmt.Sprintf("/flows/%d", id), map[string]any{"name": "Sales EU"}); rec.Code != http.StatusOK {
		t.Fatalf("rename: %d %s", rec.Code, rec.Body)
	}
	if err := w.gitRound(t); err != nil {
		t.Fatal(err)
	}
	if _, ok := gitFileAt(t, dir, "tabularia/"+folder+"/Sales EU.tabularia-flow.json"); !ok {
		t.Fatal("the renamed flow's file did not move")
	}
	if _, ok := gitFileAt(t, dir, "tabularia/"+folder+"/Sales.tabularia-flow.json"); ok {
		t.Fatal("the old file is still there")
	}
	if rec := w.call(w.admin, http.MethodPatch, fmt.Sprintf("/projects/%d", w.folder), map[string]any{"name": "Renamed"}); rec.Code != http.StatusOK {
		t.Fatalf("rename the folder: %d %s", rec.Code, rec.Body)
	}
	if err := w.gitRound(t); err != nil {
		t.Fatal(err)
	}
	if _, ok := gitFileAt(t, dir, "tabularia/Renamed/Sales EU.tabularia-flow.json"); !ok {
		t.Fatal("the files did not move with their folder")
	}
}

// followFileFrom is followFile written by a given installation.
func followFileFrom(t *testing.T, inst, name string, origin int64, definition string) []byte {
	t.Helper()
	b := string(followFile(t, name, origin, definition))
	return []byte(strings.Replace(b, `"app_version": "test",`, fmt.Sprintf(`"app_version": "test", "installation": %q,`, inst), 1))
}

func TestAFileWrittenByAnotherInstallationKeepsItsFlow(t *testing.T) {
	w := newTrashWorld(t)
	dir := gitBare(t)
	w.followOn(t, dir)
	sales, costs := "tabularia/F/Sales.tabularia-flow.json", "tabularia/F/Costs.tabularia-flow.json"
	commitTo(t, dir, flowgit.Change{Kind: "write", Path: sales, Content: followFileFrom(t, "dev-old", "Sales", 5, fmt.Sprintf(followPlain, "s1"))},
		flowgit.Change{Kind: "write", Path: costs, Content: followFileFrom(t, "dev-old", "Costs", 7, fmt.Sprintf(followPlain, "c1"))})
	w.followRound(t)
	s1, c1 := w.flowAt(t, []string{"F"}, "Sales"), w.flowAt(t, []string{"F"}, "Costs")
	if s1 == nil || c1 == nil {
		t.Fatal("not applied")
	}
	// development rebuilt: its ids are swapped, the paths are the same
	commitTo(t, dir, flowgit.Change{Kind: "write", Path: sales, Content: followFileFrom(t, "dev-new", "Sales", 7, fmt.Sprintf(followPlain, "s2"))},
		flowgit.Change{Kind: "write", Path: costs, Content: followFileFrom(t, "dev-new", "Costs", 5, fmt.Sprintf(followPlain, "c2"))})
	w.followRound(t)
	s2, c2 := w.flowAt(t, []string{"F"}, "Sales"), w.flowAt(t, []string{"F"}, "Costs")
	if s2 == nil || c2 == nil || s2.ID != s1.ID || c2.ID != c1.ID {
		t.Fatalf("the flows swapped or were made again: %+v %+v", s2, c2)
	}
	if !strings.Contains(*s2.PublishedDefinition, `"s2"`) || !strings.Contains(*c2.PublishedDefinition, `"c2"`) {
		t.Fatal("the new files are not applied")
	}
	if w.count(`SELECT count(*) FROM flows WHERE name LIKE 'Costs (%' OR name LIKE 'Sales (%'`) != 0 {
		t.Fatal("a flow was made again beside the one it was")
	}
}

func TestAnImportTrustsIdsOnlyOfItsOwnFiles(t *testing.T) {
	cands := []catObj{{ID: 3, Name: "Warehouse", Folder: []string{"Prod"}}, {ID: 12, Name: "Orders", Folder: []string{"Prod"}}}
	id := int64(3)
	name := "Warehouse"
	if m, _ := match(FlowFileRef{ID: &id}, cands, false); m != nil {
		t.Fatal("a reference with no name from another installation matched by its id")
	}
	if m, how := match(FlowFileRef{ID: &id}, cands, true); m == nil || how != "id" {
		t.Fatal("a reference of this installation's file is not matched by its id")
	}
	other := int64(12)
	if m, how := match(FlowFileRef{ID: &other, Name: &name}, cands, false); m == nil || m.ID != 3 || how != "name" {
		t.Fatalf("by its name: %+v %s", m, how)
	}
	t.Setenv("GIT__WRITER_ID", "test-writer") // the test world has no key to print
	w := newTrashWorld(t)
	q := w.d.jobRequest(w.ctx, w.admin)
	file := map[string]any{"exported_from": exportedFromAny(w.d, 1)}
	if !q.fromHere(file) {
		t.Fatal("this installation's file is not said to be its own")
	}
	file["exported_from"].(map[string]any)["installation"] = "elsewhere"
	if q.fromHere(file) {
		t.Fatal("another installation's file is said to be this one's")
	}
}

func exportedFromAny(d *Deps, id int64) map[string]any {
	out := map[string]any{}
	for k, v := range exportedFrom(d, id) {
		out[k] = v
	}
	return out
}

func TestAReferenceToAFlowTheCommitMakesWaitsForIt(t *testing.T) {
	w := newTrashWorld(t)
	dir := gitBare(t)
	w.followOn(t, dir)
	old := w.mk("projects", row{"name": "Old"})
	elsewhere := w.mk("flows", row{"name": "B", "project_id": old, "definition": fmt.Sprintf(followPlain, "old"), "engine": "duckdb"})
	// «A» (first in the paths' order) runs «B» of folder X, which the same commit adds
	runner := fmt.Sprintf(`{"nodes": [{"id": "r", "type": "flow", "data": {"flowId": %d, "flowName": "B"}}], "edges": []}`, elsewhere)
	ref := map[string]any{"ref": fmt.Sprintf("flow:%d", elsewhere), "kind": "flow", "id": elsewhere, "name": "B", "folder": []string{"X"}}
	commitTo(t, dir, flowgit.Change{Kind: "write", Path: "tabularia/A/A.tabularia-flow.json", Content: followFile(t, "A", 1, runner, ref)},
		flowgit.Change{Kind: "write", Path: "tabularia/X/B.tabularia-flow.json", Content: followFile(t, "B", 2, fmt.Sprintf(followPlain, "new"))})
	w.followRound(t)
	a, b := w.flowAt(t, []string{"A"}, "A"), w.flowAt(t, []string{"X"}, "B")
	if a == nil || b == nil {
		t.Fatal("not applied")
	}
	if !strings.Contains(*a.PublishedDefinition, fmt.Sprintf(`"flowId":%d`, b.ID)) {
		t.Fatalf("A runs another «B» than the one the commit made: %s", *a.PublishedDefinition)
	}
}

func TestASchedulesSaveKeepsTheDraftAndASaveOverAFlowFromGitIsRefused(t *testing.T) {
	w := newTrashWorld(t)
	id := w.draftFlow("Kept")
	q := w.d.jobRequest(w.ctx, w.admin)
	f, err := q.reread(id)
	if err != nil {
		t.Fatal(err)
	}
	// someone saves the draft after f was read
	if _, err := w.db.Exec(w.ctx, `UPDATE flows SET definition = '{"nodes": [], "edges": [], "x": 1}' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	spec := "0 6 * * *"
	f.RunSchedule = &spec
	if ref, err := q.saveSchedule(f); ref != nil || err != nil {
		t.Fatal(ref, err)
	}
	if w.count(`SELECT count(*) FROM flows WHERE id = $1 AND definition LIKE '%"x": 1%' AND run_schedule = '0 6 * * *'`, id) != 1 {
		t.Fatal("the schedule's save wrote back the draft it read")
	}
	f.Name = "Renamed"
	if ref, err := q.saveFlow(f, f.Definition, "name"); ref != nil || err != nil {
		t.Fatal(ref, err)
	}
	if w.count(`SELECT count(*) FROM flows WHERE id = $1 AND definition LIKE '%"x": 1%' AND name = 'Renamed'`, id) != 1 {
		t.Fatal("a rename wrote back the draft it read")
	}
	if _, err := w.db.Exec(w.ctx, `UPDATE flows SET git_managed = true WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := q.saveFlow(f, f.Definition, "name"); err != errSavedFromGit {
		t.Fatalf("a save over a flow that came from Git meanwhile: %v", err)
	}
}

func TestTheMapFindsTheFilesNamingAnObjectWhateverItsNameHolds(t *testing.T) {
	w := newTrashWorld(t)
	dir := gitBare(t)
	w.followOn(t, dir)
	rd := w.mk("projects", row{"name": "R&D"})
	conn := w.mk("connections", row{"name": "P&L <warehouse>", "project_id": rd, "db_type": "postgresql", "host": "a.x.test"})
	def := fmt.Sprintf(`{"nodes": [{"id": "o", "type": "output", "data": {"destType": "database", "connectionId": %d, "table": "t", "mode": "append"}}], "edges": []}`, conn)
	ref := map[string]any{"ref": fmt.Sprintf("connection:%d", conn), "kind": "connection", "id": conn, "name": "P&L <warehouse>",
		"folder": []string{"R&D"}, "type": "postgresql"}
	commitTo(t, dir, flowgit.Change{Kind: "write", Path: "tabularia/S/Load.tabularia-flow.json", Content: followFile(t, "Load", 5, def, ref)},
		flowgit.Change{Kind: "write", Path: "tabularia/S/Other.tabularia-flow.json", Content: followFile(t, "Other", 6, fmt.Sprintf(followPlain, "a"))})
	w.followRound(t)
	if w.count(`SELECT count(*) FROM git_follow_files WHERE applied_blob = blob`) != 2 {
		t.Fatal("not applied")
	}
	other := w.mk("connections", row{"name": "P&L 2", "project_id": rd, "db_type": "postgresql", "host": "b.x.test"})
	if rec := w.call(w.admin, http.MethodPut, "/admin/git/map", map[string]any{"kind": "connection", "name": "P&L <warehouse>",
		"folder": []string{"R&D"}, "target_id": other}); rec.Code != http.StatusNoContent {
		t.Fatalf("map: %d %s", rec.Code, rec.Body)
	}
	if w.count(`SELECT count(*) FROM git_follow_files WHERE applied_blob IS NULL AND path LIKE '%Load%'`) != 1 ||
		w.count(`SELECT count(*) FROM git_follow_files WHERE applied_blob = blob AND path LIKE '%Other%'`) != 1 {
		t.Fatal("the files naming the object are not the ones applied again")
	}
}

func TestUniqueFailsOnAColumnNoLongerThere(t *testing.T) {
	ro := judge(TestRule{Kind: "unique", Columns: []string{"id", "gone"}}, map[string]bool{"id": true}, []map[string]any{{"id": 1}})
	if ro.Passed || !strings.Contains(ro.Found, "no column gone") {
		t.Fatalf("%+v", ro)
	}
}

func TestAScheduledSlotWaitsForAnEditorsTrial(t *testing.T) {
	w := newTrashWorld(t)
	id := w.draftFlow("Trial")
	now := time.Now().UTC()
	base := row{"kind": "orchestration", "flow_id": id, "task_id": "", "input_key": "", "output_bucket": "", "output_key": "",
		"publish_description": "", "publish_overwrite": false, "publish_sort_keys": "[]", "started_at": now}
	with := func(extra row) row {
		out := row{}
		for k, v := range base {
			out[k] = v
		}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}
	w.mk("runs", with(row{"status": "STARTED", "trigger_type": "editor"}))
	slot := w.mk("runs", with(row{"status": "PENDING", "trigger_type": "schedule"}))
	q := &queue{d: w.d}
	q.claim(w.ctx, 5)
	if w.count(`SELECT count(*) FROM runs WHERE id = $1 AND status = 'PENDING'`, slot) != 1 {
		t.Fatal("the scheduled slot was skipped for a trial of the draft")
	}
}

func TestAFileOfBeforeInstallationsWereNamedFollowsItsMove(t *testing.T) {
	w := newTrashWorld(t)
	dir := gitBare(t)
	w.followOn(t, dir)
	old := "tabularia/F/Sales.tabularia-flow.json"
	commitTo(t, dir, flowgit.Change{Kind: "write", Path: old, Content: followFile(t, "Sales", 5, fmt.Sprintf(followPlain, "s1"))})
	w.followRound(t)
	before := w.flowAt(t, []string{"F"}, "Sales")
	if before == nil {
		t.Fatal("not applied")
	}
	// renamed where it is written, by a version that names its installation
	commitTo(t, dir, flowgit.Change{Kind: "write", Path: "tabularia/F/Sales EU.tabularia-flow.json", OldPath: old,
		Content: followFileFrom(t, "dev", "Sales EU", 5, fmt.Sprintf(followPlain, "s1"))})
	w.followRound(t)
	after := w.flowAt(t, []string{"F"}, "Sales EU")
	if after == nil || after.ID != before.ID {
		t.Fatalf("the flow did not follow its file: %+v", after)
	}
}
