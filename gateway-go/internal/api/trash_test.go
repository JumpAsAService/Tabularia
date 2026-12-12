package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/objects"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/settings"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/sharelinks"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/trash"
)

// The trash's core (docs/specs/trash-core.md): what a restore does when the catalog has moved
// since the deletion, the three routes, the end of the days, and that the schema refers to a
// kept table nowhere the kinds do not say.

// every kind of object that is deleted from a folder: the ones not yet in the trash are named
// here, and this list empties as the modules land (docs/specs/trash-map.md, «Modules»)
var trashKindsToCome []string

func TestTheKindsTheTrashKeeps(t *testing.T) {
	all := []string{"bayes_model", "connection", "dashboard", "data_api", "datasource", "flow", "flow_group", "folder", "notebook",
		"report", "saved_script", "saved_view", "semantic_model", "sql_script", "stream_consumer"}
	kept := map[string]bool{}
	for _, k := range trash.Kinds() {
		kept[k.Name] = true
	}
	var toCome []string
	for _, k := range all {
		if !kept[k] {
			toCome = append(toCome, k)
		}
	}
	if strings.Join(toCome, " ") != strings.Join(trashKindsToCome, " ") {
		t.Fatalf("the kinds not yet in the trash: %v, said %v", toCome, trashKindsToCome)
	}
}

func TestNothingRefersToAKeptTableUnsaid(t *testing.T) {
	w := newTrashWorld(t)
	exists := func(pair string) bool {
		table, column, _ := strings.Cut(pair, ".")
		return w.count(`SELECT count(*) FROM information_schema.columns WHERE table_schema = 'public' AND table_name = $1
			AND column_name = $2`, table, column) == 1
	}
	for _, k := range trash.Kinds() {
		in := func(list []string, x string) bool {
			for _, y := range list {
				if y == x {
					return true
				}
			}
			return false
		}
		said := func(table, column string) bool {
			pair := table + "." + column
			return in(k.Kept, table) || in(k.Moment, table) || in(k.Cut, pair) || in(k.Refuses, pair) || in(k.Restricted, pair) ||
				in(k.Left, pair) || in(k.NotMine, pair)
		}
		// by key: every column the schema ties to one of the kind's kept tables
		rows, err := w.db.Query(w.ctx, `SELECT c.conrelid::regclass::text, a.attname
			FROM pg_constraint c JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = ANY(c.conkey)
			WHERE c.contype = 'f' AND c.confrelid::regclass::text = ANY($1) ORDER BY 1, 2`, k.Kept)
		if err != nil {
			t.Fatal(err)
		}
		var unsaid []string
		for rows.Next() {
			var table, column string
			if err := rows.Scan(&table, &column); err != nil {
				t.Fatal(err)
			}
			if !said(table, column) {
				unsaid = append(unsaid, table+"."+column+" (a key)")
			}
		}
		rows.Close()
		// by name: every column that ends as the columns that name this kind do
		if k.Suffix != "" {
			rows, err := w.db.Query(w.ctx, `SELECT table_name, column_name FROM information_schema.columns
				WHERE table_schema = 'public' AND right(column_name, length($1)) = $1 AND table_name NOT LIKE 'trash\_%' ORDER BY 1, 2`, k.Suffix)
			if err != nil {
				t.Fatal(err)
			}
			for rows.Next() {
				var table, column string
				if err := rows.Scan(&table, &column); err != nil {
					t.Fatal(err)
				}
				if !said(table, column) {
					unsaid = append(unsaid, table+"."+column+" (by its name)")
				}
			}
			rows.Close()
		}
		if len(unsaid) > 0 {
			sort.Strings(unsaid)
			t.Errorf("%s: its deletion does not say what it does with %s", k.Name, strings.Join(unsaid, ", "))
		}
		// and what is said is in the schema
		for _, table := range append(append([]string{}, k.Kept...), k.Moment...) {
			if w.count(`SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_name = $1`, table) != 1 {
				t.Errorf("%s: no table %s", k.Name, table)
			}
		}
		for _, list := range [][]string{k.Cut, k.Refuses, k.Restricted, k.Left, k.NotMine} {
			for _, pair := range list {
				if !exists(pair) {
					t.Errorf("%s: no column %s", k.Name, pair)
				}
			}
		}
	}
}

// trashedView is a saved view deleted by the editor: its id, its datasource and its item.
func (w *trashWorld) trashedView(name string) (view, ds, item int64) {
	w.t.Helper()
	ds = w.mk("datasources", row{"name": "table of " + name, "project_id": w.folder})
	view = w.mk("saved_views", row{"name": name, "project_id": w.folder, "datasource_id": ds, "owner_id": w.editor.ID})
	if rec := w.call(w.editor, http.MethodDelete, fmt.Sprintf("/saved-views/%d", view), nil); rec.Code != http.StatusNoContent {
		w.t.Fatalf("deleting the view: %d %s", rec.Code, rec.Body)
	}
	if item = w.item("saved_view", view); item == 0 {
		w.t.Fatal("the view is not in the trash")
	}
	return view, ds, item
}

func (w *trashWorld) exec(sql string, args ...any) {
	w.t.Helper()
	if _, err := w.db.Exec(w.ctx, sql, args...); err != nil {
		w.t.Fatalf("%s: %v", sql, err)
	}
}

func (w *trashWorld) restore(item int64, body any) (int, string) {
	w.t.Helper()
	rec := w.call(w.admin, http.MethodPost, fmt.Sprintf("/trash/%d/restore", item), body)
	return rec.Code, rec.Body.String()
}

func TestARestoreUnderANameThatIsTakenIsRefusedAndGoesUnderAnother(t *testing.T) {
	w := newTrashWorld(t)
	view, ds, item := w.trashedView("by region")
	w.mk("saved_views", row{"name": "by region", "project_id": w.folder, "datasource_id": ds})

	rec, got := w.doing(w.admin, http.MethodPost, fmt.Sprintf("/trash/%d/restore", item), nil)
	w.refused(rec, got, http.StatusConflict, "A saved view named «by region» is there now: restore this one under another name")
	if w.item("saved_view", view) != item {
		t.Fatal("a refused restore took the item out of the trash")
	}

	if status, body := w.restore(item, map[string]any{"name": "  "}); status != http.StatusUnprocessableEntity {
		t.Fatalf("an empty name: %d %s", status, body)
	}
	status, body := w.restore(item, map[string]any{"name": "by region (2)"})
	if status != http.StatusOK || !strings.Contains(body, `"name":"by region (2)"`) {
		t.Fatalf("restored under another name: %d %s", status, body)
	}
	if n := w.count(`SELECT count(*) FROM saved_views WHERE id = $1 AND name = 'by region (2)' AND owner_id = $2`, view, w.editor.ID); n != 1 {
		t.Fatalf("the view back under its new name: %d", n)
	}
	if n := w.count(`SELECT count(*) FROM audit_logs WHERE action = 'saved_view.restore' AND target_id = $1
		AND target_label = 'by region (2)' AND detail LIKE '%renamed%'`, view); n != 1 {
		t.Fatalf("the audit of the restore: %d", n)
	}
}

func TestARestoreWithoutWhatItCannotBeWithoutIsRefused(t *testing.T) {
	w := newTrashWorld(t)
	// its datasource is gone: a view cannot be without one
	_, ds, item := w.trashedView("by region")
	w.exec(`DELETE FROM datasources WHERE id = $1`, ds)
	rec, got := w.doing(w.admin, http.MethodPost, fmt.Sprintf("/trash/%d/restore", item), nil)
	w.refused(rec, got, http.StatusConflict, "It cannot be restored: the datasource it needs no longer exists")

	// its folder is gone
	folder := w.mk("projects", row{"name": "Short lived"})
	conn := w.mk("connections", row{"name": "warehouse", "project_id": folder, "db_type": "postgresql"})
	if rec := w.call(w.admin, http.MethodDelete, fmt.Sprintf("/connections/%d", conn), nil); rec.Code != http.StatusNoContent {
		t.Fatalf("deleting the connection: %d %s", rec.Code, rec.Body)
	}
	w.exec(`DELETE FROM projects WHERE id = $1`, folder)
	rec, got = w.doing(w.admin, http.MethodPost, fmt.Sprintf("/trash/%d/restore", w.item("connection", conn)), nil)
	w.refused(rec, got, http.StatusConflict, "It cannot be restored: the folder it was in no longer exists")
}

func TestARestoreWithoutWhatItCanBeWithoutComesBackWithoutIt(t *testing.T) {
	w := newTrashWorld(t)
	owner := w.mk("users", row{"email": "gone@x.test", "is_active": true})
	ds := w.mk("datasources", row{"name": "sales", "project_id": w.folder})
	view := w.mk("saved_views", row{"name": "by region", "project_id": w.folder, "datasource_id": ds, "owner_id": owner})
	if rec := w.call(w.editor, http.MethodDelete, fmt.Sprintf("/saved-views/%d", view), nil); rec.Code != http.StatusNoContent {
		t.Fatalf("deleting the view: %d %s", rec.Code, rec.Body)
	}
	w.exec(`DELETE FROM users WHERE id = $1`, owner)
	if status, body := w.restore(w.item("saved_view", view), nil); status != http.StatusOK {
		t.Fatalf("the restore: %d %s", status, body)
	}
	if n := w.count(`SELECT count(*) FROM saved_views WHERE id = $1 AND owner_id IS NULL AND datasource_id = $2`, view, ds); n != 1 {
		t.Fatalf("the view back without its owner: %d", n)
	}
}

func TestTheTrashIsForAdministrators(t *testing.T) {
	w := newTrashWorld(t)
	observer := w.user("observer", false)
	w.exec(`UPDATE users SET is_observer = true WHERE id = $1`, observer.ID)
	view, _, item := w.trashedView("by region")
	other := w.mk("projects", row{"name": "Other"})
	conn := w.mk("connections", row{"name": "warehouse", "project_id": other, "db_type": "postgresql"})
	if rec := w.call(w.admin, http.MethodDelete, fmt.Sprintf("/connections/%d", conn), nil); rec.Code != http.StatusNoContent {
		t.Fatalf("deleting the connection: %d %s", rec.Code, rec.Body)
	}

	// whoever is neither sees nothing and does nothing
	for _, c := range [][2]string{{http.MethodGet, "/trash"}, {http.MethodPost, fmt.Sprintf("/trash/%d/restore", item)},
		{http.MethodDelete, fmt.Sprintf("/trash/%d", item)}} {
		if rec := w.call(w.editor, c[0], c[1], nil); rec.Code != http.StatusForbidden {
			t.Fatalf("%s %s by an editor: %d %s", c[0], c[1], rec.Code, rec.Body)
		}
	}
	// an observer sees, with the e-mails masked, and does nothing
	rec := w.call(observer, http.MethodGet, "/trash", nil)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "editor@x.test") || !strings.Contains(rec.Body.String(), `"name":"by region"`) {
		t.Fatalf("the list for an observer: %d %s", rec.Code, rec.Body)
	}
	for _, c := range [][2]string{{http.MethodPost, fmt.Sprintf("/trash/%d/restore", item)}, {http.MethodDelete, fmt.Sprintf("/trash/%d", item)}} {
		if rec := w.call(observer, c[0], c[1], nil); rec.Code != http.StatusForbidden {
			t.Fatalf("%s %s by an observer: %d %s", c[0], c[1], rec.Code, rec.Body)
		}
	}

	// an administrator: the whole list, the newest first; a folder's; a kind's
	type listed struct {
		Days  int64 `json:"days"`
		Items []struct {
			ID        int64     `json:"id"`
			Kind      string    `json:"kind"`
			ObjectID  int64     `json:"object_id"`
			Name      string    `json:"name"`
			ProjectID *int64    `json:"project_id"`
			DeletedBy string    `json:"deleted_by"`
			DeletedAt time.Time `json:"deleted_at"`
			PurgeAt   time.Time `json:"purge_at"`
			KeptRows  int64     `json:"kept_rows"`
			KeptBytes int64     `json:"kept_bytes"`
		} `json:"items"`
	}
	list := func(query string) listed {
		t.Helper()
		rec := w.call(w.admin, http.MethodGet, "/trash"+query, nil)
		var out listed
		if err := json.Unmarshal(rec.Body.Bytes(), &out); rec.Code != http.StatusOK || err != nil {
			t.Fatalf("the list %s: %d %s %v", query, rec.Code, rec.Body, err)
		}
		return out
	}
	all := list("")
	if all.Days != 7 || len(all.Items) != 2 || all.Items[0].Kind != "connection" || all.Items[1].Kind != "saved_view" {
		t.Fatalf("the whole list: %+v", all)
	}
	v := all.Items[1]
	if v.ID != item || v.ObjectID != view || v.Name != "by region" || v.ProjectID == nil || *v.ProjectID != w.folder ||
		v.DeletedBy != "editor@x.test" || v.KeptRows != 1 || v.KeptBytes < 20 ||
		v.PurgeAt.Sub(v.DeletedAt) != 7*24*time.Hour || time.Since(v.DeletedAt) > time.Minute || time.Since(v.DeletedAt) < -time.Minute {
		t.Fatalf("the view in the list: %+v", v)
	}
	if got := list(fmt.Sprintf("?project_id=%d", other)); len(got.Items) != 1 || got.Items[0].Kind != "connection" {
		t.Fatalf("a folder's: %+v", got)
	}
	if got := list("?kind=saved_view"); len(got.Items) != 1 || got.Items[0].ObjectID != view {
		t.Fatalf("a kind's: %+v", got)
	}
	// what was in no folder: a folder of the top level
	top := w.mk("projects", row{"name": "Top"})
	w.deleted(w.admin, fmt.Sprintf("/projects/%d", top))
	if got := list("?top=true"); len(got.Items) != 1 || got.Items[0].Kind != "folder" || got.Items[0].ProjectID != nil {
		t.Fatalf("the top's: %+v", got)
	}
	// the days, for everybody: what the dialog of a deletion says
	if rec := w.call(w.editor, http.MethodGet, "/trash/days", nil); rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"days":7}` {
		t.Fatalf("the days for an editor: %d %s", rec.Code, rec.Body)
	}
	if rec := w.call(w.admin, http.MethodGet, "/trash?kind=nonsense", nil); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("a kind that is none: %d", rec.Code)
	}

	// what is not there
	for _, c := range [][2]string{{http.MethodPost, "/trash/999999/restore"}, {http.MethodDelete, "/trash/999999"}, {http.MethodPost, "/trash/x/restore"}} {
		if rec := w.call(w.admin, c[0], c[1], nil); rec.Code != http.StatusNotFound {
			t.Fatalf("%s %s: %d %s", c[0], c[1], rec.Code, rec.Body)
		}
	}
}

func TestDeletedNowIsGoneForGood(t *testing.T) {
	w := newTrashWorld(t)
	view, _, item := w.trashedView("by region")
	rec, got := w.doing(w.admin, http.MethodDelete, fmt.Sprintf("/trash/%d", item), nil)
	w.leaves(rec, got, http.StatusNoContent, left{added: map[string]int{"audit_logs": 1}})
	if n := w.count(`SELECT (SELECT count(*) FROM trash_items) + (SELECT count(*) FROM trash_rows) + (SELECT count(*) FROM saved_views WHERE id = $1)`, view); n != 0 {
		t.Fatalf("left after «delete now»: %d", n)
	}
	if n := w.count(`SELECT count(*) FROM audit_logs WHERE action = 'trash.purge' AND target_type = 'saved_view' AND target_id = $1
		AND target_label = 'by region' AND detail LIKE '%"by": "administrator"%' AND actor_id = $2`, view, w.admin.ID); n != 1 {
		t.Fatalf("the audit of «delete now»: %d", n)
	}
}

func TestTheEndOfTheDays(t *testing.T) {
	w := newTrashWorld(t)
	old, _, oldItem := w.trashedView("old")
	_, _, recent := w.trashedView("recent")
	w.exec(`UPDATE trash_items SET deleted_at = deleted_at - interval '7 days 1 minute', purge_at = purge_at - interval '7 days 1 minute'
		WHERE id = $1`, oldItem)

	n, err := sweepTrash(w.ctx, w.d, time.Now())
	if err != nil || n != 1 {
		t.Fatalf("the round: %d %v", n, err)
	}
	if w.count(`SELECT count(*) FROM trash_items`) != 1 || w.count(`SELECT count(*) FROM trash_items WHERE id = $1`, recent) != 1 ||
		w.count(`SELECT count(*) FROM trash_rows WHERE item_id = $1`, oldItem) != 0 {
		t.Fatal("the round took what was not due, or left what was")
	}
	if n := w.count(`SELECT count(*) FROM audit_logs WHERE action = 'trash.purge' AND target_id = $1 AND actor_id IS NULL
		AND actor_label = 'scheduler' AND detail LIKE '%"by": "days"%'`, old); n != 1 {
		t.Fatalf("the audit of the end of the days: %d", n)
	}
	// a second round has nothing to do
	if n, err := sweepTrash(w.ctx, w.d, time.Now()); err != nil || n != 0 {
		t.Fatalf("the second round: %d %v", n, err)
	}
}

// ── docs/specs/trash-versioned.md ────────────────────────────────────────────

func (w *trashWorld) deleted(u *auth.User, path string) {
	w.t.Helper()
	if rec := w.call(u, http.MethodDelete, path, nil); rec.Code != http.StatusNoContent {
		w.t.Fatalf("DELETE %s: %d %s", path, rec.Code, rec.Body)
	}
}

func TestAReportsLinksLeaveAndComeBackWithIt(t *testing.T) {
	w := newTrashWorld(t)
	gone := w.user("leaving", false)
	report := w.trashVersioned("reports", "report_versions", "report_views", "report_id", "report", "Sales")
	theirs := w.mk("share_links", row{"kind": "report", "object_id": report, "creator_id": gone.ID, "token_hash": "theirs",
		"expires_at": "2030-01-01T00:00:00"})
	w.mk("report_views", row{"report_id": report, "user_id": gone.ID})
	w.deleted(w.editor, fmt.Sprintf("/reports/%d", report))
	if n := w.count(`SELECT count(*) FROM share_links WHERE object_id = $1`, report); n != 0 {
		t.Fatalf("links left after the deletion: %d", n)
	}
	// the scheduler's round on the links has nothing left to do
	if n, err := sharelinks.Sweep(w.ctx, w.db, time.Now().UTC()); err != nil || n != 0 {
		t.Fatalf("the round on the links: %d %v", n, err)
	}
	// somebody whose link and whose opening it kept is deleted meanwhile: neither comes back,
	// as neither would be there (their keys delete them with the user)
	w.exec(`DELETE FROM user_sessions WHERE user_id = $1`, gone.ID)
	w.exec(`DELETE FROM users WHERE id = $1`, gone.ID)
	if status, body := w.restore(w.item("report", report), nil); status != http.StatusOK {
		t.Fatalf("the restore: %d %s", status, body)
	}
	if n := w.count(`SELECT count(*) FROM share_links WHERE kind = 'report' AND object_id = $1 AND creator_id = $2`, report, w.editor.ID); n != 1 {
		t.Fatalf("the editor's link back: %d", n)
	}
	if n := w.count(`SELECT (SELECT count(*) FROM share_links WHERE id = $1) + (SELECT count(*) FROM report_views WHERE user_id = $2)`,
		theirs, gone.ID); n != 0 {
		t.Fatalf("what was of the deleted user came back: %d", n)
	}
	if n := w.count(`SELECT count(*) FROM report_views WHERE report_id = $1`, report); n != 2 {
		t.Fatalf("the openings back: %d", n)
	}
}

func TestARestoredReportNamesWhatItReadsThatIsInTheTrash(t *testing.T) {
	w := newTrashWorld(t)
	ds := w.mk("datasources", row{"name": "sales", "project_id": w.folder})
	view := w.mk("saved_views", row{"name": "by region", "project_id": w.folder, "datasource_id": ds})
	kept := w.mk("saved_views", row{"name": "by month", "project_id": w.folder, "datasource_id": ds})
	report := w.mk("reports", row{"name": "Sales", "project_id": w.folder, "current_version": 1})
	w.mk("report_versions", row{"report_id": report, "version": 1, "content": fmt.Sprintf(`{"v": 1, "datasets": [
		{"name": "a", "source": {"kind": "view", "view_id": %d}}, {"name": "b", "source": {"kind": "view", "view_id": %d}},
		{"name": "c", "source": {"kind": "datasource", "datasource_id": %d}}]}`, view, kept, ds)})
	// the report first, then the view it read: nothing holds the view any more
	w.deleted(w.editor, fmt.Sprintf("/reports/%d", report))
	w.deleted(w.editor, fmt.Sprintf("/saved-views/%d", view))

	status, body := w.restore(w.item("report", report), nil)
	want := fmt.Sprintf(`"missing":[{"kind":"saved_view","object_id":%d,"name":"by region"}]`, view)
	if status != http.StatusOK || !strings.Contains(body, want) {
		t.Fatalf("the restore: %d %s, want %s", status, body, want)
	}
	// and the view restored after it, nothing is missing: the report holds it again
	if status, body := w.restore(w.item("saved_view", view), nil); status != http.StatusOK {
		t.Fatalf("the view's restore: %d %s", status, body)
	}
	rec, got := w.doing(w.editor, http.MethodDelete, fmt.Sprintf("/saved-views/%d", view), nil)
	w.refused(rec, got, http.StatusConflict, "The saved view is read by the reports «Sales»")
}

func TestAScriptWhoseEnvironmentIsGoneIsNotRestored(t *testing.T) {
	w := newTrashWorld(t)
	env := w.mk("script_environments", row{"name": "python"})
	s := w.mk("saved_scripts", row{"name": "clean", "project_id": w.folder, "environment_id": env})
	nb := w.mk("notebooks", row{"name": "explore", "project_id": w.folder, "environment_id": env})
	w.deleted(w.admin, fmt.Sprintf("/scripts/%d", s))
	w.deleted(w.admin, fmt.Sprintf("/notebooks/%d", nb))
	w.exec(`DELETE FROM script_environments WHERE id = $1`, env)
	for _, kind := range []string{"saved_script", "notebook"} {
		id := s
		if kind == "notebook" {
			id = nb
		}
		rec, got := w.doing(w.admin, http.MethodPost, fmt.Sprintf("/trash/%d/restore", w.item(kind, id)), nil)
		w.refused(rec, got, http.StatusConflict, "It cannot be restored: the scripting environment it needs no longer exists")
	}
}

func TestAScheduleThatPassedInTheTrashIsCountedFromNow(t *testing.T) {
	w := newTrashWorld(t)
	past := w.mk("sql_scripts", row{"name": "totals", "project_id": w.folder, "run_schedule": "0 2 * * *",
		"run_scheduled_by": w.editor.ID, "next_run_at": "2020-01-01T02:00:00"})
	ahead := w.mk("sql_scripts", row{"name": "margins", "project_id": w.folder, "run_schedule": "0 2 * * *",
		"run_scheduled_by": w.editor.ID, "next_run_at": "2030-01-01T02:00:00"})
	for _, id := range []int64{past, ahead} {
		w.deleted(w.editor, fmt.Sprintf("/sql-scripts/%d", id))
		if status, body := w.restore(w.item("sql_script", id), nil); status != http.StatusOK {
			t.Fatalf("the restore: %d %s", status, body)
		}
	}
	// the one that passed: the next two o'clock from now, within a day; never the past one, which
	// the scheduler would fire at once
	if n := w.count(`SELECT count(*) FROM sql_scripts WHERE id = $1 AND run_schedule = '0 2 * * *' AND run_scheduled_by = $2
		AND next_run_at > (now() AT TIME ZONE 'utc') AND next_run_at <= (now() AT TIME ZONE 'utc') + interval '1 day'
		AND extract(hour FROM next_run_at) = 2 AND extract(minute FROM next_run_at) = 0`, past, w.editor.ID); n != 1 {
		t.Fatalf("the schedule that passed, counted from now: %d", n)
	}
	// the one still ahead: as it was
	if n := w.count(`SELECT count(*) FROM sql_scripts WHERE id = $1 AND next_run_at = '2030-01-01T02:00:00'`, ahead); n != 1 {
		t.Fatalf("the schedule still ahead: %d", n)
	}
}

// ── docs/specs/trash-runs.md ─────────────────────────────────────────────────

func TestARunOpenWhenItsFlowWasDeletedComesBackClosed(t *testing.T) {
	w := newTrashWorld(t)
	flow := w.mk("flows", row{"name": "nightly", "project_id": w.folder, "definition": "{}"})
	open := w.mk("runs", row{"flow_id": flow, "kind": "orchestration", "status": "STARTED"})
	step := w.mk("runs", row{"flow_id": flow, "kind": "flow", "status": "PENDING", "parent_run_id": open})
	done := w.mk("runs", row{"flow_id": flow, "kind": "orchestration", "status": "SUCCESS", "error": nil})
	w.deleted(w.editor, fmt.Sprintf("/flows/%d", flow))
	if status, body := w.restore(w.item("flow", flow), nil); status != http.StatusOK {
		t.Fatalf("the restore: %d %s", status, body)
	}
	if n := w.count(`SELECT count(*) FROM runs WHERE id = ANY($1) AND status = 'FAILURE'
		AND error = 'Interrupted: the flow was deleted while this run was open' AND finished_at > (now() AT TIME ZONE 'utc') - interval '1 minute'`,
		[]int64{open, step}); n != 2 {
		t.Fatalf("the open runs back closed: %d", n)
	}
	if n := w.count(`SELECT count(*) FROM runs WHERE id = $1 AND status = 'SUCCESS' AND error IS NULL`, done); n != 1 {
		t.Fatalf("the run that had ended, as it was: %d", n)
	}
	if n := w.count(`SELECT count(*) FROM runs WHERE id = $1 AND parent_run_id = $2`, step, open); n != 1 {
		t.Fatalf("the step under its orchestration again: %d", n)
	}
	// nothing holds the flow's one live orchestration any more
	w.mk("runs", row{"flow_id": flow, "kind": "orchestration", "status": "STARTED"})
}

func TestAFlowComesBackWithoutWhatWasDeletedMeanwhileAndIsTiedAgainByItsRestore(t *testing.T) {
	w := newTrashWorld(t)
	conn := w.mk("connections", row{"name": "mail", "project_id": w.folder, "db_type": "smtp"})
	group := w.mk("flow_groups", row{"name": "morning", "project_id": w.folder, "definition": `{"rows": []}`})
	groupRun := w.mk("runs", row{"flow_group_id": group, "kind": "group", "status": "SUCCESS"})
	flow := w.mk("flows", row{"name": "nightly", "project_id": w.folder, "definition": "{}", "notify_connection_id": conn})
	run := w.mk("runs", row{"flow_id": flow, "status": "SUCCESS", "parent_run_id": groupRun})
	before := w.catalog()

	// the flow first; then its notices' connection and the group that ran it, which nothing holds any more
	w.deleted(w.editor, fmt.Sprintf("/flows/%d", flow))
	w.deleted(w.editor, fmt.Sprintf("/connections/%d", conn))
	w.deleted(w.editor, fmt.Sprintf("/flow-groups/%d", group))

	// the connection could not have been deleted while the flow sent its notices through it: the
	// flow does not come back before it
	rec, got := w.doing(w.admin, http.MethodPost, fmt.Sprintf("/trash/%d/restore", w.item("flow", flow)), nil)
	w.refused(rec, got, http.StatusConflict, "The connection «mail» it needs is in the trash: restore it first")
	if status, body := w.restore(w.item("connection", conn), nil); status != http.StatusOK {
		t.Fatalf("the connection's restore: %d %s", status, body)
	}
	// a group's deletion leaves the runs it started, unlinked: the flow's run comes back so
	if status, body := w.restore(w.item("flow", flow), nil); status != http.StatusOK {
		t.Fatalf("the flow's restore: %d %s", status, body)
	}
	if n := w.count(`SELECT (SELECT count(*) FROM flows WHERE id = $1 AND notify_connection_id = $3)
		+ (SELECT count(*) FROM runs WHERE id = $2 AND parent_run_id IS NULL)`, flow, run, conn); n != 2 {
		t.Fatalf("the flow back with its connection, its run without its parent: %d", n)
	}
	// and the group's restore ties it again
	if status, body := w.restore(w.item("flow_group", group), nil); status != http.StatusOK {
		t.Fatalf("the group's restore: %d %s", status, body)
	}
	w.leaves(nil, since(before, w.catalog()), 0, left{added: map[string]int{"audit_logs": 6}})
}

func TestAFlowComesBackWithoutAConnectionThatIsGoneForGood(t *testing.T) {
	w := newTrashWorld(t)
	conn := w.mk("connections", row{"name": "mail", "project_id": w.folder, "db_type": "smtp"})
	flow := w.mk("flows", row{"name": "nightly", "project_id": w.folder, "definition": "{}", "notify_connection_id": conn})
	w.deleted(w.editor, fmt.Sprintf("/flows/%d", flow))
	w.deleted(w.editor, fmt.Sprintf("/connections/%d", conn))
	w.deleted(w.admin, fmt.Sprintf("/trash/%d", w.item("connection", conn)))
	if status, body := w.restore(w.item("flow", flow), nil); status != http.StatusOK {
		t.Fatalf("the flow's restore: %d %s", status, body)
	}
	if n := w.count(`SELECT count(*) FROM flows WHERE id = $1 AND notify_connection_id IS NULL`, flow); n != 1 {
		t.Fatalf("the flow back without the connection that no longer exists: %d", n)
	}
}

// ── docs/specs/trash-datasources.md ──────────────────────────────────────────

const trashKey = "datasets/9/20261201T020000Z-0000000f.parts.json"

func (w *trashWorld) trashedDatasource(name string) (ds, item int64) {
	w.t.Helper()
	ds = w.mk("datasources", row{"name": name, "project_id": w.folder, "bucket": "data-prep", "key": trashKey, "kind": "database",
		"columns": "[]"})
	w.deleted(w.editor, fmt.Sprintf("/datasources/%d", ds))
	return ds, w.item("datasource", ds)
}

func TestADatasourceWhoseFileWasDeletedIsNotRestored(t *testing.T) {
	w := newTrashWorld(t)
	_, item := w.trashedDatasource("events")
	w.exec(`DELETE FROM pending_blob_deletions`) // as the sweep leaves the queue once the file is gone
	rec, got := w.doing(w.admin, http.MethodPost, fmt.Sprintf("/trash/%d/restore", item), nil)
	w.refused(rec, got, http.StatusConflict, "It cannot be restored: its file has already been deleted from the storage")
}

func TestAnItemWhoseDaysEndedIsNotRestored(t *testing.T) {
	w := newTrashWorld(t)
	_, item := w.trashedDatasource("events")
	w.exec(`UPDATE trash_items SET purge_at = (now() AT TIME ZONE 'utc') - interval '1 second' WHERE id = $1`, item)
	rec, got := w.doing(w.admin, http.MethodPost, fmt.Sprintf("/trash/%d/restore", item), nil)
	w.refused(rec, got, http.StatusConflict, "It can no longer be restored: its days in the trash have ended")
}

func TestADatasourceDeletedNowLeavesItsFileTheGraceOfAlways(t *testing.T) {
	w := newTrashWorld(t)
	ds, item := w.trashedDatasource("events")
	if n := w.count(`SELECT count(*) FROM pending_blob_deletions WHERE delete_after > (now() AT TIME ZONE 'utc') + interval '7 days'`); n != 1 {
		t.Fatalf("the file due after the item's days: %d", n)
	}
	w.deleted(w.admin, fmt.Sprintf("/trash/%d", item))
	if n := w.count(`SELECT count(*) FROM pending_blob_deletions WHERE reason = $1 AND key = $2 AND with_parts
		AND delete_after BETWEEN (now() AT TIME ZONE 'utc') + interval '5 minutes' AND (now() AT TIME ZONE 'utc') + interval '15 minutes'`,
		fmt.Sprintf("datasource %d deleted", ds), trashKey); n != 1 {
		t.Fatalf("the file due after the grace from now, with its parts: %d", n)
	}
}

func TestAFlowAndWhatItPublishedComeBackTiedInAnyOrder(t *testing.T) {
	for _, order := range [][4]string{{"flow", "datasource", "flow", "datasource"}, {"flow", "datasource", "datasource", "flow"},
		{"datasource", "flow", "flow", "datasource"}, {"datasource", "flow", "datasource", "flow"}} {
		t.Run(strings.Join(order[:], " "), func(t *testing.T) {
			w := newTrashWorldWith(t, 7)
			flow, ds := w.trashFlow("nightly")
			w.exec(`UPDATE datasources SET bucket = 'data-prep', key = $2, kind = 'flow', columns = '[]' WHERE id = $1`, ds, trashKey)
			before := w.catalog()
			id := map[string]int64{"flow": flow, "datasource": ds}
			path := map[string]string{"flow": "/flows/%d", "datasource": "/datasources/%d"}
			for _, kind := range order[:2] {
				w.deleted(w.editor, fmt.Sprintf(path[kind], id[kind]))
			}
			for _, kind := range order[2:] {
				if status, body := w.restore(w.item(kind, id[kind]), nil); status != http.StatusOK {
					t.Fatalf("the restore of the %s: %d %s", kind, status, body)
				}
			}
			w.leaves(nil, since(before, w.catalog()), 0, left{added: map[string]int{"audit_logs": 4}})
		})
	}
}

func TestTheFileOfADatasourceInTheTrashIsNotReadByItsKey(t *testing.T) {
	trashOnAndOff(t, func(w *trashWorld) {
		// somebody who launched a run that wrote the file, and has no folder
		launcher := w.user("launcher", false)
		ds := w.mk("datasources", row{"name": "events", "project_id": w.folder, "bucket": "data-prep", "key": trashKey, "kind": "database",
			"columns": "[]"})
		w.mk("runs", row{"datasource_id": ds, "status": "SUCCESS", "output_key": trashKey, "launched_by": launcher.ID})
		reads := func(u *auth.User) bool {
			w.t.Helper()
			ref, err := objects.EnsureCanReadKeys(w.ctx, perm.For(w.db, u), w.db, u, map[string]bool{trashKey: true})
			if err != nil {
				w.t.Fatal(err)
			}
			return ref == nil
		}
		if !reads(launcher) || !reads(w.editor) {
			w.t.Fatal("before the deletion: who launched the run and who sees the folder read the file")
		}
		w.deleted(w.editor, fmt.Sprintf("/datasources/%d", ds))
		// in the trash nobody but an administrator does; with the trash off, as before it: whoever
		// launched the run still does, for the grace
		if got := reads(launcher); got != !w.on() {
			w.t.Fatalf("who launched the run reads the deleted datasource's file: %v", got)
		}
		if reads(w.editor) || !reads(w.admin) {
			w.t.Fatal("after the deletion: the folder no longer opens the file; an administrator reads everything")
		}
		if !w.on() {
			return
		}
		if status, body := w.restore(w.item("datasource", ds), nil); status != http.StatusOK {
			w.t.Fatalf("the restore: %d %s", status, body)
		}
		if !reads(launcher) || !reads(w.editor) {
			w.t.Fatal("after the restore: as before the deletion")
		}
	})
}

// ── docs/specs/trash-data-apis.md ────────────────────────────────────────────

func TestADataAPIIsNotRestoredWithoutWhatItCannotBeWithout(t *testing.T) {
	w := newTrashWorld(t)
	creator := w.user("creator", false)
	ds := w.mk("datasources", row{"name": "orders", "project_id": w.folder, "bucket": "data-prep", "key": trashKey, "kind": "database",
		"columns": "[]"})
	api := w.mk("data_apis", row{"name": "Public", "slug": "public", "project_id": w.folder, "creator_id": creator.ID, "state": "active"})
	w.mk("data_api_resources", row{"data_api_id": api, "datasource_id": ds, "name": "orders"})
	key := w.mk("data_api_keys", row{"data_api_id": api, "name": "partner", "hash": "the key's hash", "created_by": creator.ID})
	// the data API first; then the datasource it published, which nothing holds any more
	w.deleted(w.editor, fmt.Sprintf("/data-apis/%d", api))
	w.deleted(w.editor, fmt.Sprintf("/datasources/%d", ds))
	item := w.item("data_api", api)

	rec, got := w.doing(w.admin, http.MethodPost, fmt.Sprintf("/trash/%d/restore", item), nil)
	w.refused(rec, got, http.StatusConflict, "The datasource «orders» it needs is in the trash: restore it first")
	if status, body := w.restore(w.item("datasource", ds), nil); status != http.StatusOK {
		t.Fatalf("the datasource's restore: %d %s", status, body)
	}

	// its address taken meanwhile
	other := w.mk("data_apis", row{"name": "Another", "slug": "public", "project_id": w.folder, "creator_id": creator.ID})
	rec, got = w.doing(w.admin, http.MethodPost, fmt.Sprintf("/trash/%d/restore", item), map[string]any{"name": "Public again"})
	w.refused(rec, got, http.StatusConflict, "Its address is another data API's now")
	w.exec(`DELETE FROM data_apis WHERE id = $1`, other)

	// back: active as it was, its key as it was, and the datasource held again
	if status, body := w.restore(item, nil); status != http.StatusOK {
		t.Fatalf("the restore: %d %s", status, body)
	}
	if n := w.count(`SELECT (SELECT count(*) FROM data_apis WHERE id = $1 AND state = 'active' AND slug = 'public')
		+ (SELECT count(*) FROM data_api_keys WHERE id = $2 AND hash = 'the key''s hash')`, api, key); n != 2 {
		t.Fatalf("the data API back with its key: %d", n)
	}
	rec, got = w.doing(w.editor, http.MethodDelete, fmt.Sprintf("/datasources/%d", ds), nil)
	w.refused(rec, got, http.StatusConflict, "The datasource is published by data APIs ('Public')")

	// its creator deleted while it is in the trash: a data API goes with its creator
	w.deleted(w.editor, fmt.Sprintf("/data-apis/%d", api))
	w.exec(`DELETE FROM user_sessions WHERE user_id = $1`, creator.ID)
	w.exec(`DELETE FROM users WHERE id = $1`, creator.ID)
	rec, got = w.doing(w.admin, http.MethodPost, fmt.Sprintf("/trash/%d/restore", w.item("data_api", api)), nil)
	w.refused(rec, got, http.StatusConflict, "It cannot be restored: the user it needs no longer exists")
}

// ── docs/specs/trash-folders.md ──────────────────────────────────────────────

func TestWhatWasInAFolderComesBackAfterItsFolder(t *testing.T) {
	w := newTrashWorld(t)
	gone := w.user("leaving", false)
	parent := w.mk("projects", row{"name": "Sales", "parent_id": w.folder})
	folder := w.mk("projects", row{"name": "2026", "parent_id": parent, "description": "the year"})
	w.mk("permissions", row{"project_id": folder, "user_id": w.editor.ID, "capability": "manage"})
	w.mk("permissions", row{"project_id": parent, "user_id": w.editor.ID, "capability": "manage"})
	flow, _ := w.trashFlow("nightly")
	w.exec(`UPDATE flows SET project_id = $2 WHERE id = $1`, flow, folder)
	conn := w.mk("connections", row{"name": "warehouse", "project_id": folder, "db_type": "postgresql"})
	before := w.catalog()
	theirs := w.mk("permissions", row{"project_id": folder, "user_id": gone.ID, "capability": "view"})

	// the folder emptied into the trash, then deleted; then its parent
	w.deleted(w.editor, fmt.Sprintf("/flows/%d", flow))
	w.deleted(w.editor, fmt.Sprintf("/connections/%d", conn))
	w.deleted(w.editor, fmt.Sprintf("/projects/%d", folder))
	w.deleted(w.editor, fmt.Sprintf("/projects/%d", parent))
	// somebody who had a permission on it is deleted meanwhile, as an administrator deletes a user
	w.exec(`DELETE FROM user_sessions WHERE user_id = $1`, gone.ID)
	w.exec(`DELETE FROM users WHERE id = $1`, gone.ID)

	// nothing comes back before what it was in
	rec, got := w.doing(w.admin, http.MethodPost, fmt.Sprintf("/trash/%d/restore", w.item("flow", flow)), nil)
	w.refused(rec, got, http.StatusConflict, "The folder «2026» it was in is in the trash: restore it first")
	rec, got = w.doing(w.admin, http.MethodPost, fmt.Sprintf("/trash/%d/restore", w.item("folder", folder)), nil)
	w.refused(rec, got, http.StatusConflict, "The folder «Sales» it was in is in the trash: restore it first")
	// the trash of a folder, by its id, while the folder is itself there
	listed := w.call(w.admin, http.MethodGet, fmt.Sprintf("/trash?project_id=%d", folder), nil).Body.String()
	if !strings.Contains(listed, `"kind":"flow"`) || !strings.Contains(listed, `"kind":"connection"`) || strings.Contains(listed, `"kind":"folder"`) {
		t.Fatalf("what was in the folder, in the trash: %s", listed)
	}

	for _, c := range [][2]any{{"folder", parent}, {"folder", folder}, {"flow", flow}, {"connection", conn}} {
		if status, body := w.restore(w.item(c[0].(string), c[1].(int64)), nil); status != http.StatusOK {
			t.Fatalf("the restore of the %s: %d %s", c[0], status, body)
		}
	}
	// everything as before the deleted user's permission was given; that one did not come back
	w.leaves(nil, since(before, w.catalog()), 0, left{added: map[string]int{"audit_logs": 8},
		removed: map[string]int{"users": 1, "user_sessions": 1}})
	if n := w.count(`SELECT count(*) FROM permissions WHERE id = $1 OR (user_id IS NULL AND group_id IS NULL)`, theirs); n != 0 {
		t.Fatalf("the deleted user's permission came back: %d", n)
	}
}

func TestAFolderWhoseParentIsGoneForGoodComesBackAtTheTop(t *testing.T) {
	w := newTrashWorld(t)
	parent := w.mk("projects", row{"name": "Sales", "parent_id": w.folder})
	folder := w.mk("projects", row{"name": "2026", "parent_id": parent})
	w.deleted(w.admin, fmt.Sprintf("/projects/%d", folder))
	w.deleted(w.admin, fmt.Sprintf("/projects/%d", parent))
	w.deleted(w.admin, fmt.Sprintf("/trash/%d", w.item("folder", parent)))
	if status, body := w.restore(w.item("folder", folder), nil); status != http.StatusOK {
		t.Fatalf("the restore: %d %s", status, body)
	}
	if n := w.count(`SELECT count(*) FROM projects WHERE id = $1 AND parent_id IS NULL AND name = '2026'`, folder); n != 1 {
		t.Fatalf("the folder back at the top: %d", n)
	}
}

func TestADeletedUsersOwnFolderIsKeptOnlyForWhatIsInTheTrash(t *testing.T) {
	w := newTrashWorld(t)
	// an empty one, with nothing of it in the trash: it was nobody else's, and goes for good
	leaving := w.user("leaving", false)
	own := w.mk("projects", row{"name": "leaving", "owner_id": leaving.ID})
	w.mk("permissions", row{"project_id": own, "user_id": leaving.ID, "capability": "edit"})
	w.deleted(w.admin, fmt.Sprintf("/users/%d", leaving.ID))
	if n := w.count(`SELECT (SELECT count(*) FROM projects WHERE id = $1) + (SELECT count(*) FROM trash_items)`, own); n != 0 {
		t.Fatalf("the deleted user's own empty folder: left or kept (%d)", n)
	}

	// one emptied into the trash: it goes to the trash too, or what was in it could not come back
	other := w.user("other", false)
	theirs := w.mk("projects", row{"name": "other", "owner_id": other.ID})
	w.mk("permissions", row{"project_id": theirs, "user_id": other.ID, "capability": "edit"})
	flow := w.mk("flows", row{"name": "mine", "project_id": theirs, "definition": "{}", "owner_id": other.ID})
	w.deleted(w.admin, fmt.Sprintf("/flows/%d", flow))
	w.deleted(w.admin, fmt.Sprintf("/users/%d", other.ID))
	if w.count(`SELECT count(*) FROM projects WHERE id = $1`, theirs) != 0 || w.item("folder", theirs) == 0 {
		t.Fatal("the deleted user's own folder, with something of it in the trash, is in the trash")
	}
	rec, got := w.doing(w.admin, http.MethodPost, fmt.Sprintf("/trash/%d/restore", w.item("flow", flow)), nil)
	w.refused(rec, got, http.StatusConflict, "The folder «other» it was in is in the trash: restore it first")
	for _, c := range [][2]any{{"folder", theirs}, {"flow", flow}} {
		if status, body := w.restore(w.item(c[0].(string), c[1].(int64)), nil); status != http.StatusOK {
			t.Fatalf("the restore of the %s: %d %s", c[0], status, body)
		}
	}
	// back as a folder of nobody, with what was in it
	if n := w.count(`SELECT (SELECT count(*) FROM projects WHERE id = $1 AND owner_id IS NULL AND parent_id IS NULL)
		+ (SELECT count(*) FROM flows WHERE id = $2 AND project_id = $1 AND owner_id IS NULL)
		+ (SELECT count(*) FROM permissions WHERE project_id = $1)`, theirs, flow); n != 2 {
		t.Fatalf("the folder and its flow back, with no permission of the deleted user: %d", n)
	}
}

func TestARestoredDatasourcesContractKeepsItsNoticesOrSaysWhatIsMissing(t *testing.T) {
	w := newTrashWorld(t)
	conn := w.mk("connections", row{"name": "mail", "project_id": w.folder, "db_type": "smtp"})
	ds := w.mk("datasources", row{"name": "orders", "project_id": w.folder, "bucket": "data-prep", "key": "", "kind": "database", "columns": "[]"})
	w.mk("data_contracts", row{"datasource_id": ds, "notify_connection_id": conn, "notify_emails": "a@x.test"})
	// the datasource first; then the connection of its contract's notices, which nothing holds any more
	w.deleted(w.editor, fmt.Sprintf("/datasources/%d", ds))
	w.deleted(w.editor, fmt.Sprintf("/connections/%d", conn))
	rec, got := w.doing(w.admin, http.MethodPost, fmt.Sprintf("/trash/%d/restore", w.item("datasource", ds)), nil)
	w.refused(rec, got, http.StatusConflict, "The connection «mail» it needs is in the trash: restore it first")
	// gone for good: the contract comes back without it, its recipients as they were
	w.deleted(w.admin, fmt.Sprintf("/trash/%d", w.item("connection", conn)))
	if status, body := w.restore(w.item("datasource", ds), nil); status != http.StatusOK {
		t.Fatalf("the restore: %d %s", status, body)
	}
	if n := w.count(`SELECT count(*) FROM data_contracts WHERE datasource_id = $1 AND notify_connection_id IS NULL AND notify_emails = 'a@x.test'`, ds); n != 1 {
		t.Fatalf("the contract back without the connection that no longer exists: %d", n)
	}
}

func TestTheDaysInForceAreThePanels(t *testing.T) {
	w := newTrashWorld(t)
	// an installation whose Administration → Settings is on (ENGINE__SETTINGS_PANEL)
	panel := settings.New(w.d.Config, true, w.d.Log)
	w.d.Panel, w.d.Auth.Settings = panel, panel
	panel.Reload(w.ctx, w.db)
	days := func() string {
		t.Helper()
		return strings.TrimSpace(w.call(w.editor, http.MethodGet, "/trash/days", nil).Body.String())
	}
	if got := days(); got != `{"days":7}` {
		t.Fatalf("the environment's days: %s", got)
	}
	// out of its range: refused, nothing saved
	rec := w.call(w.admin, http.MethodPut, "/admin/gateway-settings", map[string]any{"values": map[string]any{"trash.retention_days": 3651}})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "trash.retention_days") {
		t.Fatalf("3651 days: %d %s", rec.Code, rec.Body)
	}
	// an administrator saves 30 days; the gateway reads them as it reads every setting of the panel
	rec = w.call(w.admin, http.MethodPut, "/admin/gateway-settings", map[string]any{"values": map[string]any{"trash.retention_days": 30}})
	if rec.Code != http.StatusOK {
		t.Fatalf("saving 30 days: %d %s", rec.Code, rec.Body)
	}
	panel.Reload(w.ctx, w.db)
	if got := days(); got != `{"days":30}` {
		t.Fatalf("the panel's days: %s", got)
	}
	// a deletion now keeps its object for 30 days; one made before keeps its 7
	_, _, before := w.trashedView("before")
	w.exec(`UPDATE trash_items SET deleted_at = deleted_at - interval '1 hour', purge_at = purge_at - interval '1 hour' WHERE id = $1`, before)
	_, _, after := w.trashedView("after")
	if n := w.count(`SELECT count(*) FROM trash_items WHERE id = $1 AND purge_at - deleted_at = interval '30 days'`, after); n != 1 {
		t.Fatal("a deletion after the change keeps its object 30 days")
	}
	// 0: the trash off, from the panel
	rec = w.call(w.admin, http.MethodPut, "/admin/gateway-settings", map[string]any{"values": map[string]any{"trash.retention_days": 0}})
	if rec.Code != http.StatusOK {
		t.Fatalf("saving 0 days: %d %s", rec.Code, rec.Body)
	}
	panel.Reload(w.ctx, w.db)
	ds := w.mk("datasources", row{"name": "off", "project_id": w.folder})
	view := w.mk("saved_views", row{"name": "gone for good", "project_id": w.folder, "datasource_id": ds})
	w.deleted(w.editor, fmt.Sprintf("/saved-views/%d", view))
	if w.item("saved_view", view) != 0 || days() != `{"days":0}` {
		t.Fatal("with 0 days from the panel a deletion is for good")
	}
	// what was in the trash before stays, with its own days
	if n := w.count(`SELECT count(*) FROM trash_items WHERE id = ANY($1)`, []int64{before, after}); n != 2 {
		t.Fatalf("what was in the trash before: %d", n)
	}
}

func TestTheSameDeletionAskedTwiceAtOnceKeepsTheObjectOnce(t *testing.T) {
	w := newTrashWorld(t)
	ds := w.mk("datasources", row{"name": "sales", "project_id": w.folder})
	for round := 0; round < 5; round++ {
		view := w.mk("saved_views", row{"name": fmt.Sprintf("view %d", round), "project_id": w.folder, "datasource_id": ds})
		codes := make(chan int, 2)
		for i := 0; i < 2; i++ {
			go func() { codes <- w.call(w.editor, http.MethodDelete, fmt.Sprintf("/saved-views/%d", view), nil).Code }()
		}
		// each is answered as a deletion always was: done, or (the second, once the first is in) no longer there
		for i := 0; i < 2; i++ {
			if code := <-codes; code != http.StatusNoContent && code != http.StatusNotFound {
				t.Fatalf("round %d: a deletion asked twice at once answered %d", round, code)
			}
		}
		if n := w.count(`SELECT (SELECT count(*) FROM trash_items WHERE kind = 'saved_view' AND object_id = $1) * 10
			+ (SELECT count(*) FROM trash_rows r JOIN trash_items i ON i.id = r.item_id WHERE i.object_id = $1 AND i.kind = 'saved_view')`, view); n != 11 {
			t.Fatalf("round %d: the view in the trash once, with its one row: %d", round, n)
		}
		if status, body := w.restore(w.item("saved_view", view), nil); status != http.StatusOK {
			t.Fatalf("round %d: its restore: %d %s", round, status, body)
		}
	}
}

// ── what the review of 2026-12-01 found ──────────────────────────────────────

func TestARestoredFlowDoesNotBringBackWhatWasOfADeletedUser(t *testing.T) {
	w := newTrashWorld(t)
	gone := w.user("leaving", false)
	flow := w.mk("flows", row{"name": "nightly", "project_id": w.folder, "definition": "{}", "owner_id": gone.ID,
		"run_schedule": "0 5 * * *", "run_scheduled_by": gone.ID, "next_run_at": "2030-01-01T05:00:00"})
	w.mk("flow_versions", row{"flow_id": flow, "version": 1, "created_by": gone.ID})
	run := w.mk("runs", row{"flow_id": flow, "status": "SUCCESS", "launched_by": gone.ID})
	theirs := w.mk("ai_chats", row{"kind": "flow", "flow_id": flow, "user_id": gone.ID})
	for i := 1; i <= 3; i++ {
		w.mk("ai_chat_turns", row{"chat_id": theirs, "seq": i})
	}
	kept := w.mk("ai_chats", row{"kind": "flow", "flow_id": flow, "user_id": w.editor.ID})
	w.mk("ai_chat_turns", row{"chat_id": kept, "seq": 1})

	w.deleted(w.editor, fmt.Sprintf("/flows/%d", flow))
	// the user is deleted as an administrator deletes one: their chats go with them
	w.deleted(w.admin, fmt.Sprintf("/users/%d", gone.ID))
	if status, body := w.restore(w.item("flow", flow), nil); status != http.StatusOK {
		t.Fatalf("the restore: %d %s", status, body)
	}
	if n := w.count(`SELECT (SELECT count(*) FROM ai_chats WHERE id = $1) + (SELECT count(*) FROM ai_chat_turns WHERE chat_id = $1)`, theirs); n != 0 {
		t.Fatalf("the deleted user's conversation came back: %d rows", n)
	}
	if n := w.count(`SELECT (SELECT count(*) FROM ai_chats WHERE id = $1) + (SELECT count(*) FROM ai_chat_turns WHERE chat_id = $1)`, kept); n != 2 {
		t.Fatalf("the editor's conversation back: %d rows", n)
	}
	// and what named them is empty, as on every row that was there when they were deleted
	if n := w.count(`SELECT (SELECT count(*) FROM flows WHERE id = $1 AND owner_id IS NULL AND run_scheduled_by IS NULL AND run_schedule = '0 5 * * *')
		+ (SELECT count(*) FROM flow_versions WHERE flow_id = $1 AND created_by IS NULL)
		+ (SELECT count(*) FROM runs WHERE id = $2 AND launched_by IS NULL)`, flow, run); n != 3 {
		t.Fatalf("the flow, its version and its run back without the deleted user: %d", n)
	}
}

func TestWhatANotebookReadComesBackWhicheverIsRestoredFirst(t *testing.T) {
	for _, order := range [][4]string{{"datasource", "notebook", "datasource", "notebook"}, {"datasource", "notebook", "notebook", "datasource"},
		{"notebook", "datasource", "datasource", "notebook"}, {"notebook", "datasource", "notebook", "datasource"}} {
		t.Run(strings.Join(order[:], " "), func(t *testing.T) {
			w := newTrashWorldWith(t, 7)
			env := w.mk("script_environments", row{"name": "python"})
			ds := w.mk("datasources", row{"name": "sales", "project_id": w.folder, "bucket": "data-prep", "key": "", "kind": "database", "columns": "[]"})
			other := w.mk("datasources", row{"name": "costs", "project_id": w.folder})
			nb := w.mk("notebooks", row{"name": "explore", "project_id": w.folder, "environment_id": env})
			w.mk("notebook_reads", row{"notebook_id": nb, "datasource_id": ds, "mode": "edit"})
			w.mk("notebook_reads", row{"notebook_id": nb, "datasource_id": other, "mode": "edit"})
			before := w.catalog()
			id := map[string]int64{"notebook": nb, "datasource": ds}
			path := map[string]string{"notebook": "/notebooks/%d", "datasource": "/datasources/%d"}
			for _, kind := range order[:2] {
				w.deleted(w.admin, fmt.Sprintf(path[kind], id[kind]))
			}
			for _, kind := range order[2:] {
				if status, body := w.restore(w.item(kind, id[kind]), nil); status != http.StatusOK {
					t.Fatalf("the restore of the %s: %d %s", kind, status, body)
				}
			}
			w.leaves(nil, since(before, w.catalog()), 0, left{added: map[string]int{"audit_logs": 4}})
		})
	}
}

func TestARestoredDataAPIIsHeldToTheCeilingOfPods(t *testing.T) {
	w := newTrashWorld(t)
	w.d.Config.DataAPI.MaxTotalReplicas = 2
	api := func(name string, replicas int) int64 {
		return w.mk("data_apis", row{"name": name, "slug": name, "project_id": w.folder, "creator_id": w.editor.ID, "state": "active",
			"runtime": fmt.Sprintf(`{"replicas": %d}`, replicas)})
	}
	first := api("first", 2)
	w.deleted(w.editor, fmt.Sprintf("/data-apis/%d", first))
	// another takes the pods meanwhile
	second := api("second", 1)
	rec, got := w.doing(w.admin, http.MethodPost, fmt.Sprintf("/trash/%d/restore", w.item("data_api", first)), nil)
	w.refused(rec, got, http.StatusConflict, "The active data APIs may run at most 2 pods together: 1 are taken, this one asks for 2")
	w.exec(`UPDATE data_apis SET state = 'paused' WHERE id = $1`, second)
	if status, body := w.restore(w.item("data_api", first), nil); status != http.StatusOK {
		t.Fatalf("the restore once the pods are free: %d %s", status, body)
	}
	// and the most data APIs of the installation
	w.deleted(w.editor, fmt.Sprintf("/data-apis/%d", first))
	w.d.Config.DataAPI.MaxAPIs = 1
	rec, got = w.doing(w.admin, http.MethodPost, fmt.Sprintf("/trash/%d/restore", w.item("data_api", first)), nil)
	w.refused(rec, got, http.StatusConflict, "The installation has its most data APIs (1): delete one first")
}

func TestAnItemThatKeptNothingOfItsObjectRestoresNothing(t *testing.T) {
	w := newTrashWorld(t)
	_, _, item := w.trashedView("by region")
	w.exec(`DELETE FROM trash_rows WHERE item_id = $1`, item)
	rec, got := w.doing(w.admin, http.MethodPost, fmt.Sprintf("/trash/%d/restore", item), nil)
	w.refused(rec, got, http.StatusConflict, "It cannot be restored: nothing of it was kept")
}

func TestThePartsOfADatasourceInTheTrashAreNotReadByTheirKeys(t *testing.T) {
	w := newTrashWorld(t)
	launcher := w.user("launcher", false)
	ds := w.mk("datasources", row{"name": "events", "project_id": w.folder, "bucket": "data-prep", "kind": "database", "columns": "[]"})
	list := fmt.Sprintf("datasets/%d/20261201T020000Z-0000000a.parts.json", ds)
	part := fmt.Sprintf("datasets/%d/20261201T020000Z-0000000a/000000.parquet", ds)
	w.exec(`UPDATE datasources SET key = $2 WHERE id = $1`, ds, list)
	w.mk("runs", row{"datasource_id": ds, "status": "SUCCESS", "output_key": part, "launched_by": launcher.ID})
	reads := func() bool {
		ref, err := objects.EnsureCanReadKeys(w.ctx, perm.For(w.db, launcher), w.db, launcher, map[string]bool{part: true})
		if err != nil {
			t.Fatal(err)
		}
		return ref == nil
	}
	if !reads() {
		t.Fatal("who launched the run reads the part it wrote")
	}
	w.deleted(w.editor, fmt.Sprintf("/datasources/%d", ds))
	if reads() {
		t.Fatal("a part of a datasource in the trash was read by its key")
	}
	if status, body := w.restore(w.item("datasource", ds), nil); status != http.StatusOK || !reads() {
		t.Fatalf("after the restore: %d %s", status, body)
	}
}
