package api

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/flowgit"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/secret"
)

// An installation follows a branch (docs/specs/flow-git-follow.md). What is defended: a file on
// the branch is published here (its folders made, its version marked with the commit, published
// by no one); a changed file makes a new version of the same flow; a file renamed where it was
// written moves the same flow; a file gone sends its flow to the trash, restored as an ordinary
// flow; a reference not matched stops the file and the map makes it apply; an ordinary flow of
// the name is adopted; an uploaded file is refused; two flows naming each other are applied in
// passes; the flows from Git refuse every change; the webhook wakes the loop only when signed;
// leaving «follow» makes the flows ordinary again.

const followPlain = `{"nodes": [{"id": "f", "type": "operation", "data": {"opType": "filter", "note": %q}}], "edges": []}`

// followFile is a flow's file as an installation that writes the branch writes it.
func followFile(t *testing.T, name string, origin int64, definition string, refs ...map[string]any) []byte {
	t.Helper()
	var def any
	if err := json.Unmarshal([]byte(definition), &def); err != nil {
		t.Fatal(err)
	}
	if refs == nil {
		refs = []map[string]any{}
	}
	b, err := json.MarshalIndent(map[string]any{"format": "tabularia.flow", "format_version": 1,
		"exported_from": map[string]string{"app_version": "test", "flow_id": fmt.Sprint(origin)},
		"flow":          map[string]any{"name": name, "description": "", "engine": "duckdb", "production_engine": nil, "definition": def},
		"references":    refs}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// commitTo makes one commit on the branch of the bare repository, as the writing installation does.
func commitTo(t *testing.T, dir string, changes ...flowgit.Change) string {
	t.Helper()
	for i := range changes {
		if changes[i].Message == "" {
			changes[i].Message = "a change"
		}
		changes[i].Author = object.Signature{Name: "Dev", Email: "dev@x.test"}
	}
	shas, err := flowgit.Apply(context.Background(), flowgit.Remote{URL: "file://" + dir, Branch: "main"}, changes, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	return shas[len(shas)-1]
}

func (w *trashWorld) followOn(t *testing.T, dir string) {
	t.Helper()
	w.mk("git_settings", row{"id": 1, "enabled": true, "url": "file://" + dir, "branch": "main", "username": "git",
		"folder": "tabularia", "mode": "follow", "updated_by": w.admin.ID, "updated_at": time.Now().UTC()})
}

// followRound runs a round now, as if the minute had passed.
func (w *trashWorld) followRound(t *testing.T) {
	t.Helper()
	if err := w.followRoundErr(t); err != nil {
		t.Fatalf("the round: %v", err)
	}
}

func (w *trashWorld) followRoundErr(t *testing.T) error {
	t.Helper()
	if _, err := w.db.Exec(w.ctx, `UPDATE git_settings SET follow_checked_at = NULL WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	return gitRound(context.Background(), w.d, time.Now().UTC())
}

func (w *trashWorld) flowAt(t *testing.T, folderPath []string, name string) *flowRow {
	t.Helper()
	q := w.d.jobRequest(w.ctx, w.admin)
	folder, err := q.findFolder(folderPath)
	if err != nil {
		t.Fatal(err)
	}
	if folder == nil {
		return nil
	}
	f, err := scanFlow(w.db.QueryRow(w.ctx, `SELECT `+flowColumns+` FROM flows WHERE project_id = $1 AND name = $2`, *folder, name))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestAFollowedBranchPublishesItsFlowsHere(t *testing.T) {
	w := newTrashWorld(t)
	dir := gitBare(t)
	w.followOn(t, dir)
	path := "tabularia/Sales/Daily/Orders.tabularia-flow.json"
	sha := commitTo(t, dir, flowgit.Change{Kind: "write", Path: path, Content: followFile(t, "Orders", 101, fmt.Sprintf(followPlain, "one")),
		Message: "Merge: first orders\n\nreviewed"})
	w.followRound(t)
	f := w.flowAt(t, []string{"Sales", "Daily"}, "Orders")
	if f == nil || !f.GitManaged || f.PublishedDefinition == nil || *f.PublishedDefinition != f.Definition || f.PublishedVersion == nil {
		t.Fatalf("the flow: %+v", f)
	}
	if n := w.count(`SELECT count(*) FROM flow_versions WHERE flow_id = $1 AND git_commit = $2 AND published_by IS NULL
		AND note LIKE 'from Git %' AND publish_message = 'Merge: first orders'`, f.ID, sha); n != 1 {
		t.Fatal("the version does not say its commit")
	}
	if n := w.count(`SELECT count(*) FROM git_follow_files WHERE path = $1 AND flow_id = $2 AND applied_blob = blob`, path, f.ID); n != 1 {
		t.Fatal("the file is not applied")
	}
	if n := w.count(`SELECT count(*) FROM git_settings WHERE follow_commit = $1 AND last_error IS NULL`, sha); n != 1 {
		t.Fatal("the settings do not say the commit followed")
	}
	if n := w.count(`SELECT count(*) FROM audit_logs WHERE action = 'flow.publish' AND target_id = $1 AND actor_label = 'Git'`, f.ID); n != 1 {
		t.Fatal("the publication is not in the audit, by Git")
	}
	// read-only: every change is refused, naming the branch
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{http.MethodPatch, fmt.Sprintf("/flows/%d", f.ID), map[string]any{"name": "Mine"}},
		{http.MethodPost, fmt.Sprintf("/flows/%d/publish", f.ID), map[string]any{}},
		{http.MethodDelete, fmt.Sprintf("/flows/%d", f.ID), nil},
		{http.MethodPost, fmt.Sprintf("/flows/%d/versions/1/promote", f.ID), map[string]any{}},
	} {
		if rec := w.call(w.admin, c.method, c.path, c.body); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "branch «main»") {
			t.Errorf("%s %s: %d %s", c.method, c.path, rec.Code, rec.Body)
		}
	}
	// a copy is an ordinary flow
	if rec := w.call(w.admin, http.MethodPost, fmt.Sprintf("/flows/%d/duplicate", f.ID), map[string]any{}); rec.Code != http.StatusCreated ||
		flowOutOf(t, rec.Body.Bytes())["git_managed"] != false {
		t.Errorf("duplicate: %d %s", rec.Code, rec.Body)
	}
	// nothing new on the branch: nothing changes
	w.followRound(t)
	if n := w.count(`SELECT count(*) FROM flow_versions WHERE flow_id = $1`, f.ID); n != 1 {
		t.Fatalf("%d versions after a round with no commit", n)
	}
	// changed: a new version of the same flow
	sha2 := commitTo(t, dir, flowgit.Change{Kind: "write", Path: path, Content: followFile(t, "Orders", 101, fmt.Sprintf(followPlain, "two"))})
	w.followRound(t)
	g := w.flowAt(t, []string{"Sales", "Daily"}, "Orders")
	if g == nil || g.ID != f.ID || !strings.Contains(*g.PublishedDefinition, `"two"`) || *g.PublishedVersion != *f.PublishedVersion+1 {
		t.Fatalf("after the change: %+v", g)
	}
	if n := w.count(`SELECT count(*) FROM flow_versions WHERE flow_id = $1 AND git_commit = $2`, f.ID, sha2); n != 1 {
		t.Fatal("the new version does not say its commit")
	}
	// renamed and moved where it was written: the same flow follows its file
	moved := "tabularia/Sales/Weekly/Orders v2.tabularia-flow.json"
	commitTo(t, dir, flowgit.Change{Kind: "write", Path: moved, OldPath: path,
		Content: followFile(t, "Orders v2", 101, fmt.Sprintf(followPlain, "two"))})
	w.followRound(t)
	h := w.flowAt(t, []string{"Sales", "Weekly"}, "Orders v2")
	if h == nil || h.ID != f.ID || !h.GitManaged {
		t.Fatalf("after the move: %+v", h)
	}
	if n := w.count(`SELECT count(*) FROM git_follow_files`); n != 1 {
		t.Fatalf("%d files followed after the move", n)
	}
	// gone from the branch: to the trash, restored as an ordinary flow
	keep := "tabularia/Other/Keep.tabularia-flow.json"
	commitTo(t, dir, flowgit.Change{Kind: "remove", Path: moved},
		flowgit.Change{Kind: "write", Path: keep, Content: followFile(t, "Keep", 102, fmt.Sprintf(followPlain, "keep"))})
	w.followRound(t)
	if n := w.count(`SELECT count(*) FROM flows WHERE id = $1`, f.ID); n != 0 {
		t.Fatal("a flow whose file left the branch is still here")
	}
	if n := w.count(`SELECT count(*) FROM git_follow_files WHERE path = $1`, moved); n != 0 {
		t.Fatal("a file gone is still followed")
	}
	// the whole folder gone (a reorganisation, a mistake): an error, and nothing to the trash
	kept := w.flowAt(t, []string{"Other"}, "Keep")
	commitTo(t, dir, flowgit.Change{Kind: "remove", Path: keep})
	if err := w.followRoundErr(t); err == nil {
		t.Fatal("a branch without the folder is not an error")
	}
	if n := w.count(`SELECT count(*) FROM flows WHERE id = $1 AND git_managed`, kept.ID); n != 1 {
		t.Fatal("the folder gone sent a flow to the trash")
	}
	if n := w.count(`SELECT count(*) FROM git_settings WHERE last_error LIKE '%is not on the branch%'`); n != 1 {
		t.Fatal("the panel does not say the folder is gone")
	}
	if w.on() {
		item := w.item("flow", f.ID)
		if rec := w.call(w.admin, http.MethodPost, fmt.Sprintf("/trash/%d/restore", item), map[string]any{}); rec.Code != http.StatusOK {
			t.Fatalf("restore: %d %s", rec.Code, rec.Body)
		}
		if n := w.count(`SELECT count(*) FROM flows WHERE id = $1 AND NOT git_managed`, f.ID); n != 1 {
			t.Fatal("a restored flow is still from Git")
		}
	}
}

func TestAFollowedFileWaitsForWhatItNamesAndTheMapMakesItApply(t *testing.T) {
	w := newTrashWorld(t)
	w.d.Fernet, _ = secret.NewFernet("Vd3m7oIM2w3o2r6Y-ZbM6O1t3Qk3c7HnS0WBu6Mxx2E=") // a test key, not a secret of anything
	dir := gitBare(t)
	w.followOn(t, dir)
	conn := w.mk("connections", row{"name": "Warehouse", "project_id": w.folder, "db_type": "postgresql", "host": "db.x.test"})
	def := `{"nodes": [{"id": "o", "type": "output", "data": {"destType": "database", "connectionId": 9001, "table": "t", "mode": "append"}}], "edges": []}`
	ref := map[string]any{"ref": "connection:9001", "kind": "connection", "id": 9001, "name": "Warehouse (test)", "folder": []string{"Dev"},
		"type": "postgresql"}
	path := "tabularia/Sales/Load.tabularia-flow.json"
	commitTo(t, dir, flowgit.Change{Kind: "write", Path: path, Content: followFile(t, "Load", 7, def, ref)})
	w.followRound(t)
	if f := w.flowAt(t, []string{"Sales"}, "Load"); f != nil {
		t.Fatal("a file naming a connection not here was applied")
	}
	rec := w.call(w.admin, http.MethodGet, "/admin/git/follow", nil)
	var out FollowOut
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("follow: %d %s", rec.Code, rec.Body)
	}
	if len(out.Files) != 1 || out.Files[0].State != "error" || len(out.Missing) != 1 || out.Missing[0].Name != "Warehouse (test)" ||
		len(out.Missing[0].Candidates) != 1 || out.Missing[0].Candidates[0].ID != conn {
		t.Fatalf("follow: %s", rec.Body)
	}
	// an editor may not write the map
	if rec := w.call(w.editor, http.MethodPut, "/admin/git/map", map[string]any{"kind": "connection", "name": "Warehouse (test)",
		"folder": []string{"Dev"}, "target_id": conn}); rec.Code != http.StatusForbidden {
		t.Fatalf("an editor's map: %d", rec.Code)
	}
	if rec := w.call(w.admin, http.MethodPut, "/admin/git/map", map[string]any{"kind": "connection", "name": "Warehouse (test)",
		"folder": []string{"Dev"}, "target_id": conn}); rec.Code != http.StatusNoContent {
		t.Fatalf("map: %d %s", rec.Code, rec.Body)
	}
	w.followRound(t)
	f := w.flowAt(t, []string{"Sales"}, "Load")
	if f == nil || !strings.Contains(f.Definition, fmt.Sprintf(`"connectionId":%d`, conn)) || !f.GitManaged {
		t.Fatalf("after the map: %+v", f)
	}
	// chosen again: the flow applied follows the map at once, not at the file's next commit
	other := w.mk("connections", row{"name": "Warehouse 2", "project_id": w.folder, "db_type": "postgresql", "host": "db2.x.test"})
	if rec := w.call(w.admin, http.MethodPut, "/admin/git/map", map[string]any{"kind": "connection", "name": "Warehouse (test)",
		"folder": []string{"Dev"}, "target_id": other}); rec.Code != http.StatusNoContent {
		t.Fatalf("map again: %d %s", rec.Code, rec.Body)
	}
	w.followRound(t)
	if g := w.flowAt(t, []string{"Sales"}, "Load"); g == nil || g.ID != f.ID || !strings.Contains(*g.PublishedDefinition, fmt.Sprintf(`"connectionId":%d`, other)) {
		t.Fatalf("after the map changed: %+v", g)
	}
	rec = w.call(w.admin, http.MethodGet, "/admin/git/follow", nil)
	if json.Unmarshal(rec.Body.Bytes(), &out) != nil || len(out.Missing) != 0 || out.Files[0].State != "applied" || len(out.Map) != 1 ||
		out.Map[0].TargetName == nil || *out.Map[0].TargetName != "Warehouse 2" {
		t.Fatalf("follow after the map: %s", rec.Body)
	}
}

func TestAReferenceWithoutANameIsNeverMatchedByItsNumber(t *testing.T) {
	w := newTrashWorld(t)
	dir := gitBare(t)
	w.followOn(t, dir)
	conn := w.mk("connections", row{"name": "Production DB", "project_id": w.folder, "db_type": "postgresql", "host": "db.x.test"})
	// the file names the connection by an id that happens to be this installation's, and no name
	def := fmt.Sprintf(`{"nodes": [{"id": "o", "type": "output", "data": {"destType": "database", "connectionId": %d, "table": "t", "mode": "append"}}], "edges": []}`, conn)
	ref := map[string]any{"ref": fmt.Sprintf("connection:%d", conn), "kind": "connection", "id": conn}
	commitTo(t, dir, flowgit.Change{Kind: "write", Path: "tabularia/Sales/Blind.tabularia-flow.json", Content: followFile(t, "Blind", 8, def, ref)},
		flowgit.Change{Kind: "write", Path: "tabularia/Sales/Latin1.tabularia-flow.json", Content: []byte("{\"format\": \"caf\xe9\"}")})
	w.followRound(t)
	if f := w.flowAt(t, []string{"Sales"}, "Blind"); f != nil {
		t.Fatal("a reference with no name was matched by its number")
	}
	if n := w.count(`SELECT count(*) FROM git_follow_files WHERE missing LIKE $1`, fmt.Sprintf("%%connection:%d%%", conn)); n != 1 {
		t.Fatal("the reference with no name is not listed to match")
	}
	if n := w.count(`SELECT count(*) FROM git_follow_files WHERE path LIKE '%Latin1%' AND error LIKE '%not UTF-8%'`); n != 1 {
		t.Fatal("a file not UTF-8 is not said, or stopped the others")
	}
	if rec := w.call(w.admin, http.MethodPut, "/admin/git/map", map[string]any{"kind": "connection", "name": fmt.Sprintf("connection:%d", conn),
		"folder": []string{}, "target_id": conn}); rec.Code != http.StatusNoContent {
		t.Fatalf("map: %d %s", rec.Code, rec.Body)
	}
	w.followRound(t)
	if f := w.flowAt(t, []string{"Sales"}, "Blind"); f == nil {
		t.Fatal("the map does not make the reference with no name apply")
	}
}

func TestAnOrdinaryFlowOfTheNameIsAdoptedAndLeavingFollowFreesIt(t *testing.T) {
	w := newTrashWorld(t)
	w.d.Fernet, _ = secret.NewFernet("Vd3m7oIM2w3o2r6Y-ZbM6O1t3Qk3c7HnS0WBu6Mxx2E=") // a test key, not a secret of anything
	dir := gitBare(t)
	w.followOn(t, dir)
	id := w.draftFlow("Margins")
	folder := w.folderName(t)
	commitTo(t, dir, flowgit.Change{Kind: "write", Path: "tabularia/" + folder + "/Margins.tabularia-flow.json",
		Content: followFile(t, "Margins", 55, fmt.Sprintf(followPlain, "from dev"))})
	w.followRound(t)
	if n := w.count(`SELECT count(*) FROM flows WHERE id = $1 AND git_managed AND published_definition LIKE '%from dev%'`, id); n != 1 {
		t.Fatal("the ordinary flow of that name is not adopted")
	}
	if n := w.count(`SELECT count(*) FROM flows WHERE name = 'Margins'`); n != 1 {
		t.Fatal("adopting made another flow")
	}
	// back to writing: every flow is ordinary again, and the branch it followed is not rewritten
	t.Setenv("GIT__ALLOW_HTTP", "true")
	if rec := w.call(w.admin, http.MethodPut, "/admin/git", map[string]any{"enabled": true, "url": "http://git.x.test/r.git",
		"branch": "main", "folder": "tabularia", "mode": "write"}); rec.Code != http.StatusOK {
		t.Fatalf("settings: %d %s", rec.Code, rec.Body)
	}
	if n := w.count(`SELECT count(*) FROM git_outbox WHERE done_at IS NULL`); n != 0 {
		t.Fatal("leaving «follow» queued «every flow» onto the branch it followed")
	}
	if n := w.count(`SELECT count(*) FROM flows WHERE git_managed`); n != 0 {
		t.Fatal("flows still from Git after leaving «follow»")
	}
	if n := w.count(`SELECT count(*) FROM git_follow_files`); n != 0 {
		t.Fatal("files still followed after leaving «follow»")
	}
	if rec := w.call(w.editor, http.MethodPatch, fmt.Sprintf("/flows/%d", id), map[string]any{"name": "Margins (mine)"}); rec.Code != http.StatusOK {
		t.Fatalf("an ordinary flow again: %d %s", rec.Code, rec.Body)
	}
}

func TestAnUploadedFileIsNotAppliedAndTwoFlowsNamingEachOtherAre(t *testing.T) {
	w := newTrashWorld(t)
	dir := gitBare(t)
	w.followOn(t, dir)
	upload := `{"nodes": [{"id": "u", "type": "source", "data": {"datasourceId": null, "bucket": "b", "parquetKey": "datasets/up/p.parquet", "filename": "prices.xlsx"}}], "edges": []}`
	// «A reader» reads the flow «Z maker» of the same commit: applied after it, on a later pass
	reader := `{"nodes": [{"id": "r", "type": "flow", "data": {"flowId": 31, "flowName": "Z maker"}}], "edges": []}`
	ref := map[string]any{"ref": "flow:31", "kind": "flow", "id": 31, "name": "Z maker", "folder": []string{"Sales"}}
	commitTo(t, dir,
		flowgit.Change{Kind: "write", Path: "tabularia/Sales/Prices.tabularia-flow.json", Content: followFile(t, "Prices", 30, upload)},
		flowgit.Change{Kind: "write", Path: "tabularia/Sales/A reader.tabularia-flow.json", Content: followFile(t, "A reader", 32, reader, ref)},
		flowgit.Change{Kind: "write", Path: "tabularia/Sales/Z maker.tabularia-flow.json", Content: followFile(t, "Z maker", 31, fmt.Sprintf(followPlain, "z"))})
	w.followRound(t)
	if f := w.flowAt(t, []string{"Sales"}, "Prices"); f != nil {
		t.Fatal("a flow reading an uploaded file was applied")
	}
	if n := w.count(`SELECT count(*) FROM git_follow_files WHERE path LIKE '%Prices%' AND error LIKE '%uploaded file%'`); n != 1 {
		t.Fatal("the uploaded file's refusal is not said")
	}
	maker, reading := w.flowAt(t, []string{"Sales"}, "Z maker"), w.flowAt(t, []string{"Sales"}, "A reader")
	if maker == nil || reading == nil || !strings.Contains(reading.Definition, fmt.Sprintf(`"flowId":%d`, maker.ID)) {
		t.Fatalf("the flows naming each other: %+v %+v", maker, reading)
	}
}

func TestTheWebhookWakesTheLoopOnlyWhenSigned(t *testing.T) {
	w := newTrashWorld(t)
	w.d.Fernet, _ = secret.NewFernet("Vd3m7oIM2w3o2r6Y-ZbM6O1t3Qk3c7HnS0WBu6Mxx2E=") // a test key, not a secret of anything
	body := []byte(`{"ref": "refs/heads/main"}`)
	post := func(header, value string) int {
		r := httptest.NewRequest(http.MethodPost, "/git/webhook", bytes.NewReader(body))
		if header != "" {
			r.Header.Set(header, value)
		}
		rec := httptest.NewRecorder()
		w.mux.ServeHTTP(rec, r)
		return rec.Code
	}
	// following nothing is not said to an unsigned request
	if code := post("X-Gitlab-Token", "x"); code != http.StatusUnauthorized {
		t.Fatalf("following nothing: %d", code)
	}
	w.followOn(t, gitBare(t))
	rec := w.call(w.admin, http.MethodPost, "/admin/git/webhook-secret", map[string]any{})
	var got map[string]string
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil || len(got["secret"]) != 64 {
		t.Fatalf("secret: %d %s", rec.Code, rec.Body)
	}
	if rec := w.call(w.editor, http.MethodPost, "/admin/git/webhook-secret", map[string]any{}); rec.Code != http.StatusForbidden {
		t.Fatalf("an editor's secret: %d", rec.Code)
	}
	if strings.Contains(w.call(w.admin, http.MethodGet, "/admin/git", nil).Body.String(), got["secret"]) {
		t.Fatal("the settings answer the secret")
	}
	mac := hmac.New(sha256.New, []byte(got["secret"]))
	mac.Write(body)
	sig := hex.EncodeToString(mac.Sum(nil))
	woken := func() bool {
		return w.count(`SELECT count(*) FROM git_settings WHERE follow_wake_at IS NOT NULL`) == 1
	}
	for _, c := range []struct {
		header, value string
		want          int
	}{
		{"", "", http.StatusUnauthorized},
		{"X-Hub-Signature-256", "sha256=" + strings.Repeat("0", 64), http.StatusUnauthorized},
		{"X-Gitlab-Token", "not it", http.StatusUnauthorized},
	} {
		if code := post(c.header, c.value); code != c.want || woken() {
			t.Fatalf("%s: %d, woken %v", c.header, code, woken())
		}
	}
	for _, c := range []struct{ header, value string }{
		{"X-Hub-Signature-256", "sha256=" + sig}, {"X-Hub-Signature", "sha256=" + sig}, {"X-Gitea-Signature", sig},
		{"X-Gitlab-Token", got["secret"]},
	} {
		if _, err := w.db.Exec(w.ctx, `UPDATE git_settings SET follow_wake_at = NULL`); err != nil {
			t.Fatal(err)
		}
		if code := post(c.header, c.value); code != http.StatusNoContent || !woken() {
			t.Fatalf("%s: %d, woken %v", c.header, code, woken())
		}
	}
}

func TestAFollowedFlowSaysTheEngineItCouldNotHave(t *testing.T) {
	w := newTrashWorld(t)
	dir := gitBare(t)
	w.followOn(t, dir)
	path := "tabularia/Sales/Orders.tabularia-flow.json"
	content := bytes.Replace(followFile(t, "Orders", 101, fmt.Sprintf(followPlain, "one")), []byte(`"engine": "duckdb"`), []byte(`"engine": "clickhouse:nowhere"`), 1)
	engines := func() (FollowFileOut, int) {
		t.Helper()
		rec := w.call(w.admin, http.MethodGet, "/admin/git/follow", nil)
		var out FollowOut
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Files) != 1 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		return out.Files[0], len(out.Missing)
	}
	commitTo(t, dir, flowgit.Change{Kind: "write", Path: path, Content: content})
	w.followRound(t)
	if f := w.flowAt(t, []string{"Sales"}, "Orders"); f == nil || f.Engine != "clickhouse" {
		t.Fatalf("the flow: %+v", f)
	}
	if f, missing := engines(); f.State != "applied" || missing != 0 || fmt.Sprint(f.Engines) != "[{clickhouse:nowhere clickhouse false}]" {
		t.Errorf("%+v, %d objects missing", f, missing)
	}
	// the file corrected: nothing to say any more
	commitTo(t, dir, flowgit.Change{Kind: "write", Path: path, Content: followFile(t, "Orders", 101, fmt.Sprintf(followPlain, "two"))})
	w.followRound(t)
	if f, _ := engines(); f.State != "applied" || len(f.Engines) != 0 {
		t.Errorf("%+v", f)
	}
}
