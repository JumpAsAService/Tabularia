package streams

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// The messages a consumer sets aside (docs/specs/stream-rejects.md) and its small parts merged
// (docs/specs/stream-compaction.md), on the real schema with the stand-in engine. What is
// defended: a batch's two parts go in together, each to its datasource, with the offsets; a
// batch of rejected messages alone moves only theirs; the ceiling of parts is a 409 «full» the
// pod waits on; a merge swaps the list only while its parts are still a run of it, and queues
// what it replaced.

func (w *world) withRejects() int64 {
	w.t.Helper()
	id := w.one(`INSERT INTO datasources (name, description, project_id, owner_id, bucket, key, columns, sort_keys, column_descriptions, kind,
		created_at, updated_at) VALUES ('st orders – rejected', '', $1, $2, 'data-prep', '', '[]', '[]', '{}', 'stream', now(), now())
		RETURNING id`, w.folder, w.user)
	w.exec(`UPDATE stream_consumers SET rejects_datasource_id = $2 WHERE id = $1`, w.consumer, id)
	return id
}

func (w *world) keyOf(ds int64) string {
	w.t.Helper()
	var key string
	if err := w.tx.QueryRow(w.ctx, `SELECT key FROM datasources WHERE id = $1`, ds).Scan(&key); err != nil {
		w.t.Fatal(err)
	}
	return key
}

func TestABatchsRowsAndRejectedMessagesGoInTogether(t *testing.T) {
	w := newWorld(t)
	rejects := w.withRejects()
	b := w.begin()
	if b.RejectsUploadURL == "" {
		t.Fatal("no link for the rejected messages' part")
	}
	var queued int64
	_ = w.tx.QueryRow(w.ctx, `SELECT count(*) FROM pending_blob_deletions WHERE reason LIKE '%' || $1 || '%'`, b.Batch).Scan(&queued)
	if queued != 4 {
		t.Fatalf("the batch's keys queued: %d", queued)
	}
	done, ref, err := Commit(w.ctx, w.env, w.consumer, b.Batch, CommitInput{Rows: 100, Rejected: 100,
		From: map[int32]int64{0: 0}, To: map[int32]int64{0: 200}})
	if err != nil || ref != nil {
		t.Fatalf("%+v %v", ref, err)
	}
	if done.Rows != 100 || done.Rejected != 200 || done.Offsets[0] != 200 {
		t.Fatalf("%+v", done)
	}
	main, set := w.keyOf(w.ds), w.keyOf(rejects)
	if !strings.HasPrefix(main, fmt.Sprintf("datasets/%d/", w.ds)) || !strings.HasPrefix(set, fmt.Sprintf("datasets/%d/", rejects)) {
		t.Fatalf("the datasources: %q %q", main, set)
	}
	_ = w.tx.QueryRow(w.ctx, `SELECT count(*) FROM pending_blob_deletions WHERE reason LIKE '%' || $1 || '%'`, b.Batch).Scan(&queued)
	var rejected int64
	_ = w.tx.QueryRow(w.ctx, `SELECT rejected FROM stream_status WHERE consumer_id = $1`, w.consumer).Scan(&rejected)
	if queued != 0 || rejected != 100 {
		t.Fatalf("queued %d, rejected %d", queued, rejected)
	}
}

func TestABatchOfRejectedMessagesAloneMovesOnlyTheirDatasource(t *testing.T) {
	w := newWorld(t)
	rejects := w.withRejects()
	b := w.begin()
	w.rowsAdded = 3
	done, ref, err := Commit(w.ctx, w.env, w.consumer, b.Batch, CommitInput{Rejected: 3, From: map[int32]int64{0: 0}, To: map[int32]int64{0: 3}})
	if err != nil || ref != nil {
		t.Fatalf("%+v %v", ref, err)
	}
	if w.keyOf(w.ds) != "" || w.keyOf(rejects) == "" || done.Offsets[0] != 3 || done.Rows != 0 || done.Rejected != 3 {
		t.Fatalf("%+v: %q %q", done, w.keyOf(w.ds), w.keyOf(rejects))
	}
	appends := 0
	for _, a := range w.asked {
		if strings.HasPrefix(a, "POST /files/append-part") {
			appends++
		}
	}
	if appends != 1 {
		t.Fatalf("appends: %d", appends)
	}
}

func TestRejectedMessagesNeedTheirDatasource(t *testing.T) {
	w := newWorld(t)
	b := w.begin()
	if b.RejectsUploadURL != "" {
		t.Fatal("a link for a part that has no datasource")
	}
	_, ref, err := Commit(w.ctx, w.env, w.consumer, b.Batch, CommitInput{Rejected: 1, From: map[int32]int64{0: 0}, To: map[int32]int64{0: 1}})
	if err != nil || ref == nil || ref.Status != http.StatusUnprocessableEntity {
		t.Fatalf("%+v %v", ref, err)
	}
}

func TestTheCeilingOfPartsIsAFullToWaitOn(t *testing.T) {
	w := newWorld(t)
	b := w.begin()
	w.appendStatus, w.appendBody = http.StatusConflict, `{"detail": "This datasource would be kept in 65 parts, more than the 64 allowed"}`
	_, ref, err := Commit(w.ctx, w.env, w.consumer, b.Batch, in(100, map[int32]int64{0: 0}, map[int32]int64{0: 100}))
	if err != nil || ref == nil || ref.Status != http.StatusConflict || ref.Code != Full || ref.Offsets == nil {
		t.Fatalf("%+v %v", ref, err)
	}
	if w.keyOf(w.ds) != "" {
		t.Fatal("the datasource moved")
	}
}

func TestAMergeSwapsTheListWhileItsPartsAreARunOfIt(t *testing.T) {
	w := newWorld(t)
	old := fmt.Sprintf("datasets/%d/20261207T020000Z-00000001.parts.json", w.ds)
	w.exec(`UPDATE datasources SET key = $2, rows = 300 WHERE id = $1`, w.ds, old)
	p1, p2 := fmt.Sprintf("datasets/%d/a/000000.parquet", w.ds), fmt.Sprintf("datasets/%d/b/000000.parquet", w.ds)
	s := ParseSettings("{}")
	if s.MergeParts != DefaultMergeParts || s.MergeBelowMB != DefaultMergeBelowMB {
		t.Fatalf("the defaults: %+v", s)
	}

	// nothing to merge: nothing changes, nothing stays queued
	w.mergeAnswer = `{"merged": false}`
	if changed, err := Merge(w.ctx, w.env, w.ds, s); err != nil || changed || len(w.queued()) != 0 {
		t.Fatalf("nothing to merge: %v %v %v", changed, err, w.queued())
	}
	w.echo = func(partKey string) string {
		return fmt.Sprintf(`{"merged": true, "replaced": [%q, %q], "part": {"key": %q, "rows": 200, "bytes": 1000}, "columns": []}`, p1, p2, partKey)
	}
	// the list moved meanwhile (a compaction, another merge): nothing changes, the merged file stays queued
	w.replaceStatus = http.StatusConflict
	if changed, err := Merge(w.ctx, w.env, w.ds, s); err != nil || changed || w.keyOf(w.ds) != old {
		t.Fatalf("the list moved: %v %v", changed, err)
	}
	if n := len(w.queued()); n != 2 {
		t.Fatalf("the merged file and its list not queued: %v", w.queued())
	}
	// swapped
	w.replaceStatus = http.StatusOK
	changed, err := Merge(w.ctx, w.env, w.ds, s)
	if err != nil || !changed {
		t.Fatalf("%v %v", changed, err)
	}
	now := w.keyOf(w.ds)
	q := w.queued()
	if now == old || !strings.HasSuffix(now, ".parts.json") {
		t.Fatalf("the datasource: %q", now)
	}
	for _, k := range []string{old, p1, p2} {
		if whole, ok := q[k]; !ok || whole {
			t.Fatalf("%s not queued alone: %v", k, q)
		}
	}
	if _, ok := q[now]; ok {
		t.Fatal("the new list is queued for deletion")
	}
	var asked string
	for _, a := range w.asked {
		if strings.HasPrefix(a, "POST /files/merge-tail") {
			asked = a
		}
	}
	if !strings.Contains(asked, `"at_least":12`) || !strings.Contains(asked, fmt.Sprintf(`"below_bytes":%d`, int64(128)<<20)) {
		t.Fatalf("the merge asked: %s", asked)
	}
}

func TestTheMergeSettingsAreCheckedAndDefaulted(t *testing.T) {
	stored, wrong := CheckSettings(SettingsIn{BatchRows: 10, BatchSeconds: 60, Start: StartEarliest})
	if wrong != "" || !strings.Contains(stored, `"merge_parts":12`) || !strings.Contains(stored, `"merge_below_mb":128`) {
		t.Fatalf("%s %s", stored, wrong)
	}
	for _, in := range []SettingsIn{{BatchRows: 10, BatchSeconds: 60, Start: StartEarliest, MergeParts: 1},
		{BatchRows: 10, BatchSeconds: 60, Start: StartEarliest, MergeParts: 61},
		{BatchRows: 10, BatchSeconds: 60, Start: StartEarliest, MergeBelowMB: 2000}} {
		if _, wrong := CheckSettings(in); wrong == "" {
			t.Fatalf("taken: %+v", in)
		}
	}
	if got := ParseSettings(`{"merge_parts": 4, "merge_below_mb": 16}`); got.MergeParts != 4 || got.MergeBelowMB != 16 {
		t.Fatalf("%+v", got)
	}
}
