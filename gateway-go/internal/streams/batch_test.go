package streams

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/engine"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/runlaunch"
)

// A consumer's batch on the real schema, the engine stood in by a server that answers as its
// two routes do. What is defended: the datasource and the offsets move together or not at all;
// a batch from other offsets than the recorded ones adds nothing; a batch that was begun is in
// the deletion queue until its commit takes it out, in the commit's own transaction; a refusal
// changes nothing and always says where the datasource is.

type world struct {
	t   *testing.T
	ctx context.Context
	tx  pgx.Tx
	env Env

	user, folder, conn, ds, consumer int64
	asked                            []string
	// what the stand-in engine answers to an append
	appendStatus int
	appendBody   string
	rowsAdded    int64
	total, parts int64
	// a merge (docs/specs/stream-compaction.md): merge-tail's answer, replace-parts' status
	mergeAnswer   string
	replaceStatus int
	echo          func(partKey string) string // when set, the merge's answer, for the part asked
}

func newWorld(t *testing.T) *world {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set: run gateway-go/scripts/test.sh")
	}
	ctx := context.Background()
	db, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(ctx) })
	w := &world{t: t, ctx: ctx, tx: tx, appendStatus: http.StatusOK, rowsAdded: 100, replaceStatus: http.StatusOK}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		w.asked = append(w.asked, r.Method+" "+r.URL.Path+" "+string(b))
		rw.Header().Set("Content-Type", "application/json")
		var body map[string]any
		_ = json.Unmarshal(b, &body)
		switch r.URL.Path {
		case "/files/upload-link":
			_ = json.NewEncoder(rw).Encode(map[string]any{"url": "https://storage.test/put?signed", "key": body["key"], "expires": body["expires"]})
		case "/files/append-part":
			if w.appendStatus != http.StatusOK {
				rw.WriteHeader(w.appendStatus)
				_, _ = rw.Write([]byte(w.appendBody))
				return
			}
			w.total += w.rowsAdded
			w.parts++
			// the columns as the engine writes them: name first, then dtype
			key, _ := json.Marshal(body["manifest_key"])
			_, _ = fmt.Fprintf(rw, `{"appended": true, "key": %s, "rows": %d, "rows_added": %d, "parts": %d, "cursor": null, "dropped": [],
				"columns": [{"name": "id", "dtype": "Int64"}, {"name": "città", "dtype": "String"}]}`, key, w.total, w.rowsAdded, w.parts)
		case "/files/merge-tail":
			if w.echo != nil {
				key, _ := body["part_key"].(string)
				_, _ = rw.Write([]byte(w.echo(key)))
				return
			}
			_, _ = rw.Write([]byte(w.mergeAnswer))
		case "/files/replace-parts":
			if w.replaceStatus != http.StatusOK {
				rw.WriteHeader(w.replaceStatus)
				_, _ = rw.Write([]byte(`{"detail": "The parts merged are no longer a run of the datasource's list"}`))
				return
			}
			key, _ := json.Marshal(body["manifest_key"])
			_, _ = fmt.Fprintf(rw, `{"key": %s, "rows": 300, "parts": 2}`, key)
		default:
			rw.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	e, err := engine.New(srv.URL, "a test fernet key, not of anything")
	if err != nil {
		t.Fatal(err)
	}
	w.env = Env{DB: tx, Engine: e, Bucket: "data-prep", Grace: 2 * time.Hour}
	w.user = w.one(`INSERT INTO users (email, full_name, hashed_password, is_active, is_superuser, is_observer, is_service, created_at)
		VALUES ('st-ann@x.test', '', 'x', true, false, false, false, now()) RETURNING id`)
	w.folder = w.one(`INSERT INTO projects (name, description, created_at) VALUES ('st-folder', '', now()) RETURNING id`)
	w.conn = w.one(`INSERT INTO connections (name, description, project_id, owner_id, db_type, host, username, password_encrypted, database,
		db_schema, extra, created_at, updated_at) VALUES ('st-kafka', '', $1, $2, 'kafka', 'broker:9092', '', '', '', '', '{}', now(), now()) RETURNING id`, w.folder, w.user)
	w.ds = w.one(`INSERT INTO datasources (name, description, project_id, owner_id, bucket, key, columns, sort_keys, column_descriptions, kind,
		created_at, updated_at) VALUES ('st orders', '', $1, $2, 'data-prep', '', '[]', '[]', '{}', 'stream', now() - interval '1 day',
		now() - interval '1 day') RETURNING id`, w.folder, w.user)
	w.consumer = w.one(`INSERT INTO stream_consumers (name, project_id, creator_id, connection_id, topic, state, datasource_id, created_at, updated_at)
		VALUES ('st consumer', $1, $2, $3, 'orders', 'active', $4, now(), now()) RETURNING id`, w.folder, w.user, w.conn, w.ds)
	return w
}

func (w *world) one(sql string, args ...any) int64 {
	w.t.Helper()
	var id int64
	if err := w.tx.QueryRow(w.ctx, sql, args...).Scan(&id); err != nil {
		w.t.Fatalf("%s: %v", sql, err)
	}
	return id
}

func (w *world) exec(sql string, args ...any) {
	w.t.Helper()
	if _, err := w.tx.Exec(w.ctx, sql, args...); err != nil {
		w.t.Fatalf("%s: %v", sql, err)
	}
}

func (w *world) get() *Consumer {
	w.t.Helper()
	c, err := Get(w.ctx, w.tx, w.consumer)
	if err != nil || c == nil {
		w.t.Fatalf("the consumer: %v %v", c, err)
	}
	return c
}

func (w *world) begin() *Begun {
	w.t.Helper()
	b, ref, err := Begin(w.ctx, w.env, w.get())
	if err != nil || ref != nil {
		w.t.Fatalf("begin: %+v %v", ref, err)
	}
	return b
}

// queued is the deletion queue of the datasource's folder: key → as a version (with its parts).
func (w *world) queued() map[string]bool {
	w.t.Helper()
	rows, err := w.tx.Query(w.ctx, `SELECT key, with_parts FROM pending_blob_deletions WHERE key LIKE $1`, "datasets/"+itoa(w.ds)+"/%")
	if err != nil {
		w.t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var k string
		var whole bool
		if err := rows.Scan(&k, &whole); err != nil {
			w.t.Fatal(err)
		}
		out[k] = whole
	}
	return out
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }

type state struct {
	key, columns string
	rows         *int64
	offsets      map[int32]int64
	batches      int64
	total        int64
}

func (w *world) now() state {
	w.t.Helper()
	var s state
	if err := w.tx.QueryRow(w.ctx, `SELECT key, rows, columns FROM datasources WHERE id = $1`, w.ds).Scan(&s.key, &s.rows, &s.columns); err != nil {
		w.t.Fatal(err)
	}
	var err error
	if s.offsets, err = Offsets(w.ctx, w.tx, w.consumer); err != nil {
		w.t.Fatal(err)
	}
	_ = w.tx.QueryRow(w.ctx, `SELECT batches, rows FROM stream_status WHERE consumer_id = $1`, w.consumer).Scan(&s.batches, &s.total)
	return s
}

func in(rows int64, from, to map[int32]int64) CommitInput {
	return CommitInput{Rows: rows, From: from, To: to}
}

func TestABegunBatchIsQueuedForDeletionAndGetsALinkForItsOnePart(t *testing.T) {
	w := newWorld(t)
	b := w.begin()
	if !batchName.MatchString(b.Batch) || b.UploadURL != "https://storage.test/put?signed" || b.ExpiresIn != uploadSeconds {
		t.Errorf("the batch: %+v", b)
	}
	manifest, part := keysOf(w.ds, b.Batch)
	queued := w.queued()
	if _, m := queued[manifest]; len(queued) != 2 || !m || queued[manifest] || queued[part] {
		t.Errorf("queued for deletion (key → with its parts): %v", queued)
	}
	if _, p := queued[part]; !p {
		t.Errorf("the part is not queued: %v", queued)
	}
	var soonest time.Duration
	if err := w.tx.QueryRow(w.ctx, `SELECT min(delete_after) - now() AT TIME ZONE 'utc' FROM pending_blob_deletions WHERE key = $1`, part).
		Scan(&soonest); err != nil || soonest < BatchLife-time.Minute || soonest > BatchLife+time.Minute {
		t.Errorf("due in %v (%v), wanted about %v", soonest, err, BatchLife)
	}
	asked := strings.ReplaceAll(w.asked[len(w.asked)-1], " ", "")
	if !strings.HasPrefix(asked, "POST/files/upload-link") || !strings.Contains(asked, `"key":"`+part+`"`) || !strings.Contains(asked, `"bucket":"data-prep"`) {
		t.Errorf("asked of the engine: %s", asked)
	}
	// a consumer that is not on begins nothing, and is told where its datasource is
	w.exec(`UPDATE stream_consumers SET state = 'paused' WHERE id = $1`, w.consumer)
	if b, ref, err := Begin(w.ctx, w.env, w.get()); err != nil || b != nil || ref == nil || ref.Status != 409 || ref.Code != IsPaused {
		t.Errorf("a paused consumer began a batch: %+v %+v %v", b, ref, err)
	}
	if len(w.queued()) != 2 {
		t.Errorf("a refused begin queued something: %v", w.queued())
	}
}

func TestACommitMovesTheDatasourceAndTheOffsetsTogether(t *testing.T) {
	w := newWorld(t)
	first := w.begin()
	done, ref, err := Commit(w.ctx, w.env, w.consumer, first.Batch, in(100, map[int32]int64{0: 0, 1: 0}, map[int32]int64{0: 60, 1: 40}))
	if err != nil || ref != nil {
		t.Fatalf("commit: %+v %v", ref, err)
	}
	manifest, part := keysOf(w.ds, first.Batch)
	if done.Rows != 100 || done.Parts != 1 || done.Offsets[0] != 60 || done.Offsets[1] != 40 {
		t.Errorf("the answer: %+v", done)
	}
	// the first batch makes the datasource: the engine was given no version to add to
	asked := strings.ReplaceAll(w.asked[len(w.asked)-1], " ", "")
	for _, want := range []string{"POST/files/append-part", `"key":""`, `"part_key":"` + part + `"`, `"manifest_key":"` + manifest + `"`} {
		if !strings.Contains(asked, want) {
			t.Errorf("the engine's request lacks %s: %s", want, asked)
		}
	}
	now := w.now()
	if now.key != manifest || now.rows == nil || *now.rows != 100 || now.columns != `[{"name": "id", "dtype": "Int64"}, {"name": "citt`+"\\u00e0"+`", "dtype": "String"}]` {
		t.Errorf("the datasource: %s %v %s", now.key, now.rows, now.columns)
	}
	if now.offsets[0] != 60 || now.offsets[1] != 40 || now.batches != 1 || now.total != 100 {
		t.Errorf("the consumer: %+v", now)
	}
	// the batch is the datasource's: nothing of it is queued any more, and there was no list before
	if queued := w.queued(); len(queued) != 0 {
		t.Errorf("queued for deletion: %v", queued)
	}

	// the next batch starts where this one ended; the list before goes alone, never with its parts
	second := w.begin()
	if _, ref, err := Commit(w.ctx, w.env, w.consumer, second.Batch, in(100, map[int32]int64{0: 60}, map[int32]int64{0: 160})); err != nil || ref != nil {
		t.Fatalf("the second commit: %+v %v", ref, err)
	}
	next, _ := keysOf(w.ds, second.Batch)
	now = w.now()
	if now.key != next || *now.rows != 200 || now.offsets[0] != 160 || now.offsets[1] != 40 || now.batches != 2 || now.total != 200 {
		t.Errorf("after the second batch: %+v", now)
	}
	queued := w.queued()
	if whole, there := queued[manifest]; len(queued) != 1 || !there || whole {
		t.Errorf("queued for deletion (key → with its parts): %v", queued)
	}
	if !runlaunch.InParts(now.key) {
		t.Errorf("the datasource's key is not a list of parts: %s", now.key)
	}
}

func TestABatchFromOtherOffsetsThanTheRecordedOnesAddsNothing(t *testing.T) {
	w := newWorld(t)
	first := w.begin()
	if _, ref, err := Commit(w.ctx, w.env, w.consumer, first.Batch, in(100, map[int32]int64{0: 0}, map[int32]int64{0: 100})); err != nil || ref != nil {
		t.Fatalf("commit: %+v %v", ref, err)
	}
	before := w.now()
	asked := len(w.asked)
	// a pod that should no longer be there, or one that started again from the beginning
	old := w.begin()
	_, ref, err := Commit(w.ctx, w.env, w.consumer, old.Batch, in(100, map[int32]int64{0: 0}, map[int32]int64{0: 100}))
	if err != nil || ref == nil || ref.Status != 409 || ref.Code != Stale || ref.Offsets[0] != 100 {
		t.Fatalf("a batch from offset 0 again: %+v %v", ref, err)
	}
	after := w.now()
	if after.key != before.key || *after.rows != *before.rows || after.offsets[0] != 100 || after.batches != 1 {
		t.Errorf("a stale batch changed something: %+v", after)
	}
	if len(w.asked) != asked+1 { // the link of its begin, and no append
		t.Errorf("the engine was asked: %v", w.asked[asked:])
	}
	// it stays in the deletion queue: the sweep takes its part
	if queued := w.queued(); len(queued) != 2 {
		t.Errorf("queued for deletion: %v", queued)
	}
	// the very commit that succeeded, sent again (its answer was lost): no longer a batch in
	// time, and the recorded offsets say it is in
	_, ref, err = Commit(w.ctx, w.env, w.consumer, first.Batch, in(100, map[int32]int64{0: 0}, map[int32]int64{0: 100}))
	if err != nil || ref == nil || ref.Status != 409 || ref.Code != Expired || ref.Offsets[0] != 100 {
		t.Errorf("the same commit again: %+v %v", ref, err)
	}
	if again := w.now(); *again.rows != 100 || again.batches != 1 {
		t.Errorf("a batch was added twice: %+v", again)
	}
}

func TestACommitWaitsForACompactionAndForAConsumerThatIsOn(t *testing.T) {
	w := newWorld(t)
	b := w.begin()
	commit := func() (*Committed, *Refusal, error) {
		return Commit(w.ctx, w.env, w.consumer, b.Batch, in(100, map[int32]int64{0: 0}, map[int32]int64{0: 100}))
	}
	run := w.one(`INSERT INTO runs (kind, datasource_id, task_id, status, trigger_type, input_key, output_bucket, output_key,
		publish_description, publish_overwrite, publish_sort_keys, started_at) VALUES ('compact', $1, 't-1', 'STARTED', 'manual', '', 'data-prep',
		'datasets/1/x.parquet', '', false, '[]', now()) RETURNING id`, w.ds)
	if _, ref, err := commit(); err != nil || ref == nil || ref.Status != 409 || ref.Code != Busy {
		t.Fatalf("a commit beside a compaction: %+v %v", ref, err)
	}
	w.exec(`UPDATE runs SET status = 'SUCCESS' WHERE id = $1`, run)
	w.exec(`UPDATE stream_consumers SET state = 'paused' WHERE id = $1`, w.consumer)
	if _, ref, err := commit(); err != nil || ref == nil || ref.Status != 409 || ref.Code != IsPaused {
		t.Fatalf("a commit of a paused consumer: %+v %v", ref, err)
	}
	if now := w.now(); now.key != "" || len(now.offsets) != 0 || len(w.queued()) != 2 {
		t.Errorf("a refused commit changed something: %+v %v", now, w.queued())
	}
	// and when both are over, the same batch with the same file goes in
	w.exec(`UPDATE stream_consumers SET state = 'active' WHERE id = $1`, w.consumer)
	if done, ref, err := commit(); err != nil || ref != nil || done.Rows != 100 {
		t.Fatalf("the commit after the wait: %+v %+v %v", done, ref, err)
	}
}

func TestABatchThatWaitedTooLongIsRefusedBeforeTheSweepCanTakeALivePart(t *testing.T) {
	w := newWorld(t)
	b := w.begin()
	_, part := keysOf(w.ds, b.Batch)
	commit := func() (*Committed, *Refusal, error) {
		return Commit(w.ctx, w.env, w.consumer, b.Batch, in(100, map[int32]int64{0: 0}, map[int32]int64{0: 100}))
	}
	// due within the margin: the sweep may be about to take it
	w.exec(`UPDATE pending_blob_deletions SET delete_after = now() AT TIME ZONE 'utc' + interval '5 minutes' WHERE key = $1`, part)
	if _, ref, err := commit(); err != nil || ref == nil || ref.Code != Expired {
		t.Fatalf("a batch due in five minutes: %+v %v", ref, err)
	}
	// swept already
	w.exec(`DELETE FROM pending_blob_deletions WHERE key = $1`, part)
	if _, ref, err := commit(); err != nil || ref == nil || ref.Code != Expired {
		t.Fatalf("a batch whose part was swept: %+v %v", ref, err)
	}
	if now := w.now(); now.key != "" || len(now.offsets) != 0 {
		t.Errorf("an expired batch changed something: %+v", now)
	}
	// a batch that was never begun, or of another datasource, is no batch
	if _, ref, err := Commit(w.ctx, w.env, w.consumer, "20261201T020000Z-0000000a", in(1, map[int32]int64{0: 0}, map[int32]int64{0: 1})); err != nil ||
		ref == nil || ref.Code != Expired {
		t.Errorf("a batch never begun: %+v %v", ref, err)
	}
	if _, ref, err := Commit(w.ctx, w.env, w.consumer, "../../x", in(1, map[int32]int64{0: 0}, map[int32]int64{0: 1})); err != nil || ref == nil || ref.Status != 404 {
		t.Errorf("a batch with a made-up name: %+v %v", ref, err)
	}
}

func TestWhatTheEngineRefusesIsThePodsRefusalAndNothingMoves(t *testing.T) {
	w := newWorld(t)
	b := w.begin()
	w.appendStatus = http.StatusUnprocessableEntity
	w.appendBody = `{"detail": "The new rows do not have this datasource's columns (removed: note): nothing was added."}`
	_, ref, err := Commit(w.ctx, w.env, w.consumer, b.Batch, in(100, map[int32]int64{0: 0}, map[int32]int64{0: 100}))
	if err != nil || ref == nil || ref.Status != 422 || !strings.Contains(ref.Detail, "removed: note") {
		t.Fatalf("the engine's refusal: %+v %v", ref, err)
	}
	if now := w.now(); now.key != "" || len(now.offsets) != 0 || len(w.queued()) != 2 {
		t.Errorf("a refused part changed something: %+v %v", now, w.queued())
	}
	// a part that does not hold the rows the batch says is not the batch
	w.appendStatus, w.rowsAdded = http.StatusOK, 99
	if _, ref, err := Commit(w.ctx, w.env, w.consumer, b.Batch, in(100, map[int32]int64{0: 0}, map[int32]int64{0: 100})); err != nil || ref == nil ||
		ref.Status != 422 || !strings.Contains(ref.Detail, "holds 99 rows and the batch says 100") {
		t.Errorf("a part of other rows: %+v %v", ref, err)
	}
	if now := w.now(); now.key != "" || len(now.offsets) != 0 {
		t.Errorf("a part of other rows moved the datasource: %+v", now)
	}
	// an engine that does not answer is an error of the gateway, not a refusal of the batch
	w.appendStatus, w.appendBody = http.StatusInternalServerError, "boom"
	if _, ref, err := Commit(w.ctx, w.env, w.consumer, b.Batch, in(100, map[int32]int64{0: 0}, map[int32]int64{0: 100})); err == nil || ref != nil {
		t.Errorf("an engine in trouble: %+v %v", ref, err)
	}
}

func TestABatchThatDoesNotSayItsOffsetsIsNotABatch(t *testing.T) {
	w := newWorld(t)
	b := w.begin()
	for name, bad := range map[string]CommitInput{
		"no rows":             in(0, map[int32]int64{0: 0}, map[int32]int64{0: 10}),
		"no offsets":          in(10, nil, nil),
		"other partitions":    in(10, map[int32]int64{0: 0}, map[int32]int64{1: 10}),
		"backwards":           in(10, map[int32]int64{0: 10}, map[int32]int64{0: 5}),
		"nothing moved":       in(10, map[int32]int64{0: 10}, map[int32]int64{0: 10}),
		"a negative offset":   in(10, map[int32]int64{0: -1}, map[int32]int64{0: 10}),
		"a partition missing": in(10, map[int32]int64{0: 0, 1: 0}, map[int32]int64{0: 10}),
	} {
		if _, ref, err := Commit(w.ctx, w.env, w.consumer, b.Batch, bad); err != nil || ref == nil || ref.Status != 422 {
			t.Errorf("%s: %+v %v", name, ref, err)
		}
	}
	if now := w.now(); now.key != "" || len(w.asked) != 1 {
		t.Errorf("a batch that is none reached the engine: %v", w.asked)
	}
}

func TestOnlyAConsumersOwnTokenOpensIt(t *testing.T) {
	w := newWorld(t)
	other := w.one(`INSERT INTO stream_consumers (name, project_id, creator_id, connection_id, topic, state, created_at, updated_at)
		VALUES ('st other', $1, $2, $3, 'orders', 'active', now(), now()) RETURNING id`, w.folder, w.user, w.conn)
	if c, err := ByPodToken(w.ctx, w.tx, w.consumer, PodTokenPrefix+strings.Repeat("a", 40)); err != nil || c != nil {
		t.Errorf("a consumer with no token yet was opened: %v %v", c, err)
	}
	token, err := RotatePodToken(w.ctx, w.tx, w.consumer)
	if err != nil || !strings.HasPrefix(token, PodTokenPrefix) {
		t.Fatalf("the token: %q %v", token, err)
	}
	theirs, err := RotatePodToken(w.ctx, w.tx, other)
	if err != nil {
		t.Fatal(err)
	}
	if c, err := ByPodToken(w.ctx, w.tx, w.consumer, token); err != nil || c == nil || c.ID != w.consumer || c.State != Active {
		t.Errorf("its own token: %+v %v", c, err)
	}
	for name, wrong := range map[string]string{"another consumer's": theirs, "none": "", "a made-up one": "tsp_x", "a data API's": "tdp_" + token[4:]} {
		if c, err := ByPodToken(w.ctx, w.tx, w.consumer, wrong); err != nil || c != nil {
			t.Errorf("%s token opened the consumer: %v %v", name, c, err)
		}
	}
	// a new token stops the one before at once
	if _, err := RotatePodToken(w.ctx, w.tx, w.consumer); err != nil {
		t.Fatal(err)
	}
	if c, _ := ByPodToken(w.ctx, w.tx, w.consumer, token); c != nil {
		t.Errorf("the token before still opens the consumer")
	}
}
