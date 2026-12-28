package api

// Defects found by hunting them on a running installation (2026-12-28): what a run of a semantic model tells whoever does not
// see its table, the aggregate files nobody addresses by key, a model deleted while its run writes, a copy left live.

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

var oneAggregate = map[string]any{"aggregates": []any{map[string]any{"name": "a", "grain": []any{"Cliente"}}}, "auto_aggregates": true}

func TestTheRunsTellOfTheTableOnlyWhoeverSeesItsFolder(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.create(w.editor, w.folder, "Sales", w.materialized(w.folder, oneAggregate))
	w.publish(w.editor, m.ID)
	w.withSideOutputs(920)
	run, code, body := w.run(w.editor, m.ID)
	if code != http.StatusAccepted {
		t.Fatalf("%d %s", code, body)
	}
	w.finish(w.editor, run.RunID)
	key := aggregatesOf(w, run.RunID)[0].Key
	failed, code, body := w.run(w.editor, m.ID)
	if code != http.StatusAccepted {
		t.Fatalf("%d %s", code, body)
	}
	w.exec(`UPDATE runs SET status = 'FAILURE', error = 'Data contract violated: accepted_values on Region (1600 rows)', error_detail = 'trace 1600', finished_at = now()
		WHERE id = $1`, failed.RunID)
	paths := []string{"/runs", fmt.Sprintf("/runs/%d", run.RunID), fmt.Sprintf("/runs/%d", failed.RunID), w.path(m.ID, "/runs"), "/runs?q=Region"}
	all := func() (out string) {
		for _, p := range paths {
			rec := w.call(w.viewer, http.MethodGet, p, nil)
			if rec.Code != http.StatusOK {
				t.Fatalf("%s: %d %s", p, rec.Code, rec.Body)
			}
			out += rec.Body.String() + "\n"
		}
		return out
	}
	// who sees the folder of the table reads everything, the reason of the failure first
	if got := all(); !strings.Contains(got, "accepted_values on Region (1600 rows)") || !strings.Contains(got, "920") || !strings.Contains(got, "Wide") {
		t.Fatalf("to whoever sees the folder: %s", got)
	}
	// the table moves where the viewer does not see it: a failed run says where it would have written
	away := w.folderOf("Elsewhere")
	w.exec(`UPDATE datasources SET project_id = $1 WHERE project_id = $2 AND name = 'Wide'`, away, w.folder)
	w.exec(`UPDATE runs SET publish_project_id = $1 WHERE semantic_model_id = $2`, away, m.ID)
	got := all()
	for _, secret := range []string{"1600", "920", "accepted_values", "Wide", key, `"rows_written":3`} {
		if strings.Contains(got, secret) {
			t.Errorf("«%s» told to someone who does not see the table: %s", secret, got)
		}
	}
	if !strings.Contains(got, semanticRunFailedElsewhere) || !strings.Contains(got, `"aggregates":[{"name":"a","rows":null}]`) {
		t.Errorf("a run is still a run: %s", got)
	}
	// and searching for the reason does not find it
	if rec := w.call(w.viewer, http.MethodGet, "/runs?q=Region", nil); !strings.Contains(rec.Body.String(), `"total":0`) {
		t.Errorf("found by its hidden reason: %s", rec.Body)
	}
	if rec := w.call(w.admin, http.MethodGet, "/runs?q=Region", nil); !strings.Contains(rec.Body.String(), "1600") {
		t.Errorf("an administrator: %s", rec.Body)
	}
}

func TestNobodyAddressesAnAggregateFileByItsKey(t *testing.T) {
	w := newSemanticWorld(t)
	key := "semantic/3/20261228-0.parquet"
	for _, in := range []map[string]any{{"input_key": key, "operations": []any{}}, {"input_key": "out/x.parquet", "operations": []any{map[string]any{"type": "join", "right_key": key}}}} {
		if rec := w.call(w.admin, http.MethodPost, "/tasks/preview", in); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "semantic/3/") {
			t.Errorf("an administrator, %v: %d %s", in, rec.Code, rec.Body)
		}
		if rec := w.call(w.editor, http.MethodPost, "/tasks/preview", in); rec.Code != http.StatusForbidden {
			t.Errorf("an editor, %v: %d %s", in, rec.Code, rec.Body)
		}
	}
}

func TestAModelDeletedWhileItsRunWritesKeepsTrackOfItsFiles(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.create(w.editor, w.folder, "Sales", w.materialized(w.folder, map[string]any{"aggregates": oneAggregate["aggregates"]}))
	w.publish(w.editor, m.ID)
	w.withSideOutputs(7)
	first, _, _ := w.run(w.editor, m.ID)
	w.finish(w.editor, first.RunID)
	second, code, body := w.run(w.editor, m.ID)
	if code != http.StatusAccepted {
		t.Fatalf("%d %s", code, body)
	}
	old, fresh := aggregatesOf(w, first.RunID)[0].Key, aggregatesOf(w, second.RunID)[0].Key
	if rec := w.call(w.editor, http.MethodDelete, w.path(m.ID, ""), nil); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	w.finish(w.admin, second.RunID)
	if a := aggregatesOf(w, second.RunID); len(a) != 1 || a[0].Rows == nil || *a[0].Rows != 7 {
		t.Errorf("the record of a run whose model is in the trash: %+v", a)
	}
	if n := w.count(`SELECT count(*) FROM pending_blob_deletions WHERE key = $1 AND reason = $2`, fresh, semanticFilesReason(m.ID)); n != 1 {
		t.Errorf("the new files do not wait in the trash: %d", n)
	}
	// restored: the files a question reads leave the queue, the ones they replaced stay in it
	var item int64
	if err := w.db.QueryRow(w.ctx, `SELECT id FROM trash_items WHERE kind = 'semantic_model' AND object_id = $1`, m.ID).Scan(&item); err != nil {
		t.Fatal(err)
	}
	if rec := w.call(w.admin, http.MethodPost, fmt.Sprintf("/trash/%d/restore", item), map[string]any{}); rec.Code != http.StatusOK {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body)
	}
	if n := w.count(`SELECT count(*) FROM pending_blob_deletions WHERE key = $1`, fresh); n != 0 {
		t.Errorf("the files of the latest run are to be deleted after a restore: %d", n)
	}
	if n := w.count(`SELECT count(*) FROM pending_blob_deletions WHERE key = $1`, old); n != 1 {
		t.Errorf("the replaced files are never deleted: %d", n)
	}
	// gone for good while a run writes: nothing will ever point at its files
	last, _, _ := w.run(w.editor, m.ID)
	key := aggregatesOf(w, last.RunID)[0].Key
	if rec := w.call(w.editor, http.MethodDelete, w.path(m.ID, ""), nil); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	w.exec(`DELETE FROM trash_rows WHERE item_id IN (SELECT id FROM trash_items WHERE object_id = $1)`, m.ID)
	w.exec(`DELETE FROM trash_items WHERE object_id = $1`, m.ID)
	w.finish(w.admin, last.RunID)
	if n := w.count(`SELECT count(*) FROM pending_blob_deletions WHERE key = $1`, key); n != 1 {
		t.Errorf("the files of a model gone for good: %d", n)
	}
}

func TestACopyOfAMaterializedModelWithAggregatesIsAskedAndPublished(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.create(w.editor, w.folder, "Sales", w.materialized(w.folder, oneAggregate))
	rec := w.call(w.editor, http.MethodPost, w.path(m.ID, "/duplicate"), nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	cp := w.read(rec.Body)
	w.publish(w.editor, cp.ID)
	if rec, _ := w.ask(w.viewer, cp.ID, map[string]any{"measures": []string{"Ricavi"}}); rec.Code != http.StatusOK {
		t.Errorf("asking the copy: %d %s", rec.Code, rec.Body)
	}
}
