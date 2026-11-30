package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/config"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/engine"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/runlaunch"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/settings"
)

// A datasource kept in parts is compacted into one file: the launch records the version it
// read, and the datasource is moved onto the file only if it still points there. What is
// defended: the manifest and every part are queued for deletion and nothing else is; a
// datasource that moved meanwhile keeps what it has and the run fails; a compaction never
// counts as a refresh.

type compactionWorld struct {
	t   *testing.T
	ctx context.Context
	tx  pgx.Tx
	q   *request

	user, folder int64
	asked        *[]string
}

const (
	cwManifest = "datasets/7/20261130T020000Z-0000000a.parts.json"
	cwFirst    = "datasets/7/20261129T020000Z-00000001.parquet"
	cwSecond   = "datasets/7/20261130T020000Z-0000000a/000000.parquet"
)

func newCompactionWorld(t *testing.T) *compactionWorld {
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
	asked := []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		asked = append(asked, r.Method+" "+r.URL.Path+" "+string(b))
		rw.Header().Set("Content-Type", "application/json")
		_, _ = rw.Write([]byte(`{"task_id": "task-compact-1", "status": "submitted", "message": ""}`))
	}))
	t.Cleanup(srv.Close)
	e, err := engine.New(srv.URL, "a test fernet key, not of anything")
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{EngineBucket: "data-prep"}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	d := &Deps{Engine: e, Config: cfg, Panel: settings.New(cfg, false, log), Log: log}
	w := &compactionWorld{t: t, ctx: ctx, tx: tx, q: &request{d: d, ctx: ctx}, asked: &asked}
	w.user = w.one(`INSERT INTO users (email, full_name, hashed_password, is_active, is_superuser, is_observer, is_service, created_at)
		VALUES ('cp-ann@x.test', '', 'x', true, false, false, false, now()) RETURNING id`)
	w.folder = w.one(`INSERT INTO projects (name, description, created_at) VALUES ('cp-folder', '', now()) RETURNING id`)
	return w
}

func (w *compactionWorld) one(sql string, args ...any) int64 {
	w.t.Helper()
	var id int64
	if err := w.tx.QueryRow(w.ctx, sql, args...).Scan(&id); err != nil {
		w.t.Fatalf("%s: %v", sql, err)
	}
	return id
}

func (w *compactionWorld) datasource(key string) int64 {
	return w.one(`INSERT INTO datasources (name, description, project_id, owner_id, bucket, key, rows, columns, sort_keys,
		column_descriptions, kind, created_at, updated_at, refreshed_at)
		VALUES ('cp table', '', $1, $2, 'data-prep', $3, 12, '[{"name": "id", "dtype": "Int64"}]', '["id"]', '{}', 'database',
			now() - interval '1 day', now() - interval '1 day', now() - interval '1 day') RETURNING id`, w.folder, w.user, key)
}

// launch queues the compaction as a group's cell does and gives the run back as the closing
// transaction reads it.
func (w *compactionWorld) launch(ds int64, key string) *runRow {
	w.t.Helper()
	src := &runlaunch.Source{ID: ds, Bucket: "data-prep", Key: key, SortKeys: `["id"]`}
	id, ref, err := runlaunch.Compact(w.ctx, w.q.d.ingestEnv(w.tx), w.user, src, "manual", nil)
	if err != nil || ref != nil {
		w.t.Fatalf("launch: %v %v", ref, err)
	}
	run, err := scanRunTx(w.ctx, w.tx, id)
	if err != nil {
		w.t.Fatal(err)
	}
	return run
}

func (w *compactionWorld) queued() map[string]string {
	w.t.Helper()
	rows, err := w.tx.Query(w.ctx, `SELECT key, bucket || ' ' || reason FROM pending_blob_deletions WHERE reason LIKE '%compact%'`)
	if err != nil {
		w.t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, why string
		if err := rows.Scan(&k, &why); err != nil {
			w.t.Fatal(err)
		}
		out[k] = why
	}
	return out
}

func compactedResult(run *runRow, dropped ...any) pyjson.Object {
	return pyjson.Object{{Key: "status", Value: "success"}, {Key: "compacted", Value: true}, {Key: "output_key", Value: run.OutputKey},
		{Key: "rows_written", Value: int64(12)}, {Key: "parts", Value: int64(2)},
		{Key: "columns", Value: []any{pyjson.Object{{Key: "name", Value: "id"}, {Key: "dtype", Value: "Int64"}}}},
		{Key: "dropped", Value: dropped}}
}

func TestTheKeyAloneTellsADatasourceInParts(t *testing.T) {
	for key, want := range map[string]bool{
		cwManifest: true, cwFirst: false, "out/3f2a.parts.json": false, "": false, "datasets/7/x.parts.json.parquet": false,
	} {
		if got := runlaunch.InParts(key); got != want {
			t.Errorf("InParts(%q) = %v, want %v", key, got, want)
		}
	}
}

func TestACompactionIsLaunchedOnTheVersionTheDatasourcePointsAt(t *testing.T) {
	w := newCompactionWorld(t)
	ds := w.datasource(cwManifest)
	run := w.launch(ds, cwManifest)
	if run.Kind != "compact" || run.Status != "PENDING" || run.TaskID != "task-compact-1" || run.InputKey != cwManifest ||
		run.DatasourceID == nil || *run.DatasourceID != ds || run.OutputBucket != "data-prep" {
		t.Errorf("the run: %+v", run)
	}
	if !strings.HasPrefix(run.OutputKey, "datasets/") || !strings.HasSuffix(run.OutputKey, ".parquet") || runlaunch.InParts(run.OutputKey) {
		t.Errorf("the file's key: %s", run.OutputKey)
	}
	if len(*w.asked) != 1 {
		t.Fatalf("asked of the engine: %v", *w.asked)
	}
	got := (*w.asked)[0]
	for _, want := range []string{"POST /files/compact ", `"key":"` + cwManifest + `"`, `"output_key":"` + run.OutputKey + `"`,
		`"sort_keys":["id"]`, `"bucket":"data-prep"`} {
		if !strings.Contains(strings.ReplaceAll(got, ": ", ":"), want) {
			t.Errorf("the engine's request lacks %s: %s", want, got)
		}
	}
}

func TestACompactionMovesTheDatasourceOntoItsFileAndQueuesTheParts(t *testing.T) {
	w := newCompactionWorld(t)
	ds := w.datasource(cwManifest)
	run := w.launch(ds, cwManifest)
	// the engine names the manifest and the parts; a key outside the data folders and the file
	// just written are never queued, whatever a result says
	result := compactedResult(run, cwManifest, cwFirst, cwSecond, "out/cp-first.parquet", "cache/ab12.parquet", run.OutputKey, cwFirst, int64(3))
	if err := w.q.finalizeCompact(w.tx, run, result); err != nil {
		t.Fatal(err)
	}
	var key string
	var rows int64
	var refreshedYesterday, updatedYesterday bool
	var snapshotRun *int64
	var columns string
	if err := w.tx.QueryRow(w.ctx, `SELECT key, rows, columns, refreshed_at < now() - interval '1 hour', updated_at < now() - interval '1 hour',
		snapshot_run_id FROM datasources WHERE id = $1`, ds).Scan(&key, &rows, &columns, &refreshedYesterday, &updatedYesterday, &snapshotRun); err != nil {
		t.Fatal(err)
	}
	if key != run.OutputKey || rows != 12 || columns != `[{"name": "id", "dtype": "Int64"}]` {
		t.Errorf("the datasource points at %s with %d rows and columns %s", key, rows, columns)
	}
	// the lists show these dates as the day of the data: a compaction brings none
	if !refreshedYesterday || !updatedYesterday || snapshotRun != nil {
		t.Errorf("a compaction is not a refresh: refreshed yesterday %v, updated yesterday %v, snapshot run %v", refreshedYesterday,
			updatedYesterday, snapshotRun)
	}
	queued := w.queued()
	for _, k := range []string{cwManifest, cwFirst, cwSecond, "out/cp-first.parquet"} {
		if !strings.HasPrefix(queued[k], "data-prep ") || !strings.Contains(queued[k], "compacted") {
			t.Errorf("%s is not queued for deletion: %q", k, queued[k])
		}
	}
	if len(queued) != 4 {
		t.Errorf("queued for deletion: %v", queued)
	}
}

func TestTheManifestIsQueuedEvenWhenTheEngineDoesNotNameIt(t *testing.T) {
	w := newCompactionWorld(t)
	ds := w.datasource(cwManifest)
	run := w.launch(ds, cwManifest)
	if err := w.q.finalizeCompact(w.tx, run, compactedResult(run, cwFirst)); err != nil {
		t.Fatal(err)
	}
	if queued := w.queued(); len(queued) != 2 || queued[cwManifest] == "" || queued[cwFirst] == "" {
		t.Errorf("queued for deletion: %v", queued)
	}
}

func TestADatasourceThatMovedWhileItWasCompactedKeepsWhatItHas(t *testing.T) {
	w := newCompactionWorld(t)
	ds := w.datasource(cwManifest)
	run := w.launch(ds, cwManifest)
	if _, err := w.tx.Exec(w.ctx, `UPDATE runs SET status = 'SUCCESS', rows_written = 12 WHERE id = $1`, run.ID); err != nil {
		t.Fatal(err)
	}
	// a refresh ended meanwhile: the datasource points at another version
	newer := "datasets/7/20261130T040000Z-0000000c.parquet"
	if _, err := w.tx.Exec(w.ctx, `UPDATE datasources SET key = $2 WHERE id = $1`, ds, newer); err != nil {
		t.Fatal(err)
	}
	if err := w.q.finalizeCompact(w.tx, run, compactedResult(run, cwManifest, cwFirst, cwSecond)); err != nil {
		t.Fatal(err)
	}
	var key string
	if err := w.tx.QueryRow(w.ctx, `SELECT key FROM datasources WHERE id = $1`, ds).Scan(&key); err != nil || key != newer {
		t.Errorf("the datasource points at %s (%v)", key, err)
	}
	after, err := scanRunTx(w.ctx, w.tx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Status != "FAILURE" || after.Error == nil || *after.Error != compactionOvertaken || after.RowsWritten != nil {
		t.Errorf("the run: %s %v %v", after.Status, after.Error, after.RowsWritten)
	}
	// only the file nobody will point at: the parts are the other version's to drop
	if queued := w.queued(); len(queued) != 1 || queued[run.OutputKey] == "" {
		t.Errorf("queued for deletion: %v", queued)
	}
}

func TestACompactionOfOneFileOrOfADatasourceThatIsGoneChangesNothing(t *testing.T) {
	w := newCompactionWorld(t)
	ds := w.datasource(cwManifest)
	run := w.launch(ds, cwManifest)
	nothing := pyjson.Object{{Key: "status", Value: "success"}, {Key: "compacted", Value: false}, {Key: "dropped", Value: []any{}}}
	if err := w.q.finalizeCompact(w.tx, run, nothing); err != nil {
		t.Fatal(err)
	}
	var key string
	if err := w.tx.QueryRow(w.ctx, `SELECT key FROM datasources WHERE id = $1`, ds).Scan(&key); err != nil || key != cwManifest {
		t.Errorf("the datasource points at %s (%v)", key, err)
	}
	if queued := w.queued(); len(queued) != 0 {
		t.Errorf("queued for deletion: %v", queued)
	}
	// the datasource deleted while its compaction ran: the file has no owner
	if _, err := w.tx.Exec(w.ctx, `UPDATE runs SET datasource_id = NULL WHERE id = $1`, run.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := w.tx.Exec(w.ctx, `DELETE FROM datasources WHERE id = $1`, ds); err != nil {
		t.Fatal(err)
	}
	orphan, err := scanRunTx(w.ctx, w.tx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.q.finalizeCompact(w.tx, orphan, compactedResult(orphan, cwManifest, cwFirst)); err != nil {
		t.Fatal(err)
	}
	if queued := w.queued(); len(queued) != 1 || queued[run.OutputKey] == "" {
		t.Errorf("queued for deletion: %v", queued)
	}
	// and the run does not say it compacted something
	after, err := scanRunTx(w.ctx, w.tx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Status != "FAILURE" || after.Error == nil || *after.Error != compactionOfNothing || after.RowsWritten != nil {
		t.Errorf("the run: %s %v %v", after.Status, after.Error, after.RowsWritten)
	}
}
