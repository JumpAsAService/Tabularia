package api

import (
	"fmt"
	"strings"
	"testing"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/connpayload"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/runlaunch"
)

// A database datasource refreshed by append (docs/specs/incremental-db-incremental.md) and
// what is deleted around its parts (docs/specs/incremental-parts-lifecycle.md). What is
// defended: only a database datasource in append mode, already imported, is launched as an
// append, and a sync reads it whole; the datasource moves onto the new list of parts only if
// it still points at the version the rows were added to; a list that shares its parts with a
// live version is never queued as a version, and a version left for good always is.

const (
	inOne      = "datasets/7/20261129T020000Z-00000001.parquet"
	inManifest = "datasets/7/20261130T020000Z-0000000a.parts.json"
)

func (w *compactionWorld) launchRefresh(src *runlaunch.Source, dbType string) *runRow {
	w.t.Helper()
	conn := &connpayload.Conn{DBType: dbType, Host: "db.x.test", Database: "shop"}
	id, ref, err := runlaunch.Ingest(w.ctx, w.q.d.ingestEnv(w.tx), w.user, src, conn, "manual", nil)
	if err != nil || ref != nil {
		w.t.Fatalf("launch: %v %v", ref, err)
	}
	run, err := scanRunTx(w.ctx, w.tx, id)
	if err != nil {
		w.t.Fatal(err)
	}
	return run
}

func appendSource(ds int64, key string) *runlaunch.Source {
	table, ref := "table", "orders"
	return &runlaunch.Source{ID: ds, Bucket: "data-prep", Key: key, SourceType: &table, SourceRef: &ref, SortKeys: `["id"]`,
		RefreshMode: "append", CursorColumn: "id"}
}

// deletions is what is queued for deletion: key → whether it goes as a version, with its parts.
func (w *compactionWorld) deletions() map[string]bool {
	w.t.Helper()
	rows, err := w.tx.Query(w.ctx, `SELECT key, with_parts FROM pending_blob_deletions WHERE bucket = 'data-prep' AND key LIKE 'datasets/%'`)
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

func appendResult(run *runRow, base string, appended bool) pyjson.Object {
	out := pyjson.Object{{Key: "status", Value: "success"}, {Key: "mode", Value: "append"}, {Key: "bucket", Value: "data-prep"},
		{Key: "appended", Value: appended}, {Key: "base_key", Value: base}, {Key: "dropped", Value: []any{}}}
	if !appended {
		return out.Set("output_key", base).Set("rows_written", int64(0))
	}
	return out.Set("output_key", run.OutputKey).Set("rows_written", int64(3)).Set("rows", int64(15)).Set("parts", int64(2)).
		Set("columns", []any{pyjson.Object{{Key: "name", Value: "id"}, {Key: "dtype", Value: "Int64"}}})
}

type dsNow struct {
	key, columns                         string
	rows                                 int64
	refreshedYesterday, updatedYesterday bool
	snapshotRun                          *int64
}

func (w *compactionWorld) now(ds int64) dsNow {
	w.t.Helper()
	var x dsNow
	if err := w.tx.QueryRow(w.ctx, `SELECT key, rows, columns, refreshed_at < now() - interval '1 hour', updated_at < now() - interval '1 hour',
		snapshot_run_id FROM datasources WHERE id = $1`, ds).Scan(&x.key, &x.rows, &x.columns, &x.refreshedYesterday, &x.updatedYesterday,
		&x.snapshotRun); err != nil {
		w.t.Fatal(err)
	}
	return x
}

func TestWhereAnAppendWritesItsListAndItsPart(t *testing.T) {
	key := runlaunch.ManifestKey(7)
	if !runlaunch.InParts(key) || !strings.HasPrefix(key, "datasets/7/") {
		t.Errorf("the list's key: %s", key)
	}
	if got := runlaunch.PartKeyOf(inManifest); got != "datasets/7/20261130T020000Z-0000000a/000000.parquet" {
		t.Errorf("the part's key: %s", got)
	}
}

func TestOnlyADatabaseDatasourceInAppendModeAlreadyImportedIsLaunchedAsAnAppend(t *testing.T) {
	w := newCompactionWorld(t)
	ds := w.datasource(inOne)

	run := w.launchRefresh(appendSource(ds, inOne), "postgresql")
	if run.Kind != "ingest" || !runlaunch.InParts(run.OutputKey) || run.Notes != nil {
		t.Errorf("the run of an append: %s %s %v", run.Kind, run.OutputKey, run.Notes)
	}
	asked := strings.ReplaceAll((*w.asked)[len(*w.asked)-1], ": ", ":")
	for _, want := range []string{"POST /db/ingest ", `"output_key":"` + run.OutputKey + `"`,
		`"append":{"bucket":"data-prep","key":"` + inOne + `","cursor_column":"id"}`, `"sort_keys":["id"]`} {
		if !strings.Contains(asked, want) {
			t.Errorf("the engine's request lacks %s: %s", want, asked)
		}
	}

	whole := func(name string, src *runlaunch.Source, dbType, notes string) {
		t.Helper()
		run := w.launchRefresh(src, dbType)
		asked := (*w.asked)[len(*w.asked)-1]
		if runlaunch.InParts(run.OutputKey) || !strings.HasSuffix(run.OutputKey, ".parquet") || strings.Contains(asked, `"append"`) {
			t.Errorf("%s is launched as an append: %s %s", name, run.OutputKey, asked)
		}
		got := ""
		if run.Notes != nil {
			got = *run.Notes
		}
		if got != notes {
			t.Errorf("%s: the run's notes are %q, want %q", name, got, notes)
		}
	}
	sync := appendSource(ds, inOne)
	sync.Whole = true
	whole("a sync", sync, "postgresql", `{"mode": "sync"}`)
	first := appendSource(ds, "")
	whole("the first import", first, "postgresql", "")
	snapshot := appendSource(ds, inOne)
	snapshot.RefreshMode = "snapshot"
	whole("a datasource on the whole refresh", snapshot, "postgresql", "")
	noCursor := appendSource(ds, inOne)
	noCursor.CursorColumn = ""
	whole("a datasource with no cursor", noCursor, "postgresql", "")
	wholeSnapshot := appendSource(ds, inOne)
	wholeSnapshot.RefreshMode, wholeSnapshot.Whole = "snapshot", true
	whole("a whole refresh of a datasource on the whole refresh", wholeSnapshot, "postgresql", "")
}

func TestAnAppendMovesTheDatasourceOntoItsListAndTheFileBecomesItsFirstPart(t *testing.T) {
	w := newCompactionWorld(t)
	ds := w.datasource(inOne)
	run := w.launchRefresh(appendSource(ds, inOne), "postgresql")
	if err := w.q.finalizeIngest(w.tx, run, appendResult(run, inOne, true)); err != nil {
		t.Fatal(err)
	}
	now := w.now(ds)
	if now.key != run.OutputKey || now.rows != 15 || now.columns != `[{"name": "id", "dtype": "Int64"}]` {
		t.Errorf("the datasource: %+v", now)
	}
	if now.refreshedYesterday || now.updatedYesterday || now.snapshotRun == nil || *now.snapshotRun != run.ID {
		t.Errorf("an append is a refresh: %+v", now)
	}
	// the one file is the first part of the list: nothing is dropped
	if queued := w.deletions(); len(queued) != 0 {
		t.Errorf("queued for deletion: %v", queued)
	}
}

func TestAnAppendOverAListDropsThatListAloneNeverItsParts(t *testing.T) {
	w := newCompactionWorld(t)
	ds := w.datasource(inManifest)
	run := w.launchRefresh(appendSource(ds, inManifest), "postgresql")
	if err := w.q.finalizeIngest(w.tx, run, appendResult(run, inManifest, true)); err != nil {
		t.Fatal(err)
	}
	if now := w.now(ds); now.key != run.OutputKey {
		t.Errorf("the datasource points at %s", now.key)
	}
	queued := w.deletions()
	if whole, there := queued[inManifest]; len(queued) != 1 || !there || whole {
		t.Errorf("queued for deletion (key → with its parts): %v", queued)
	}
}

func TestARefreshWithNothingNewLeavesTheVersionAndSaysItWasRefreshed(t *testing.T) {
	w := newCompactionWorld(t)
	ds := w.datasource(inManifest)
	run := w.launchRefresh(appendSource(ds, inManifest), "postgresql")
	if err := w.q.finalizeIngest(w.tx, run, appendResult(run, inManifest, false)); err != nil {
		t.Fatal(err)
	}
	now := w.now(ds)
	if now.key != inManifest || now.rows != 12 {
		t.Errorf("the datasource: %+v", now)
	}
	// «refreshed» moves; the day of the data does not
	if now.refreshedYesterday || !now.updatedYesterday || now.snapshotRun == nil || *now.snapshotRun != run.ID {
		t.Errorf("the dates: %+v", now)
	}
	if queued := w.deletions(); len(queued) != 0 {
		t.Errorf("queued for deletion: %v", queued)
	}
	// the run names the version the datasource is on, not a list that was never written
	after, err := scanRunTx(w.ctx, w.tx, run.ID)
	if err != nil || after.OutputKey != inManifest {
		t.Errorf("the run's key: %s (%v)", after.OutputKey, err)
	}
}

func TestAnAppendThatCannotStandDropsItsListAsAnObjectAndItsPart(t *testing.T) {
	newer := "datasets/7/20261130T040000Z-0000000c.parquet"
	cases := []struct {
		name   string
		before func(w *compactionWorld, ds int64, run *runRow)
		result func(run *runRow) pyjson.Object
		said   string
		key    string
	}{
		{"the datasource moved while it ran",
			func(w *compactionWorld, ds int64, _ *runRow) {
				if _, err := w.tx.Exec(w.ctx, `UPDATE datasources SET key = $2 WHERE id = $1`, ds, newer); err != nil {
					w.t.Fatal(err)
				}
			},
			func(run *runRow) pyjson.Object { return appendResult(run, inManifest, true) }, appendOvertaken, newer},
		{"the engine answered as a whole import does",
			func(*compactionWorld, int64, *runRow) {},
			func(run *runRow) pyjson.Object {
				return pyjson.Object{{Key: "status", Value: "success"}, {Key: "output_key", Value: run.OutputKey}, {Key: "rows_written", Value: int64(15)}}
			}, appendNotAnswered, inManifest},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newCompactionWorld(t)
			ds := w.datasource(inManifest)
			run := w.launchRefresh(appendSource(ds, inManifest), "postgresql")
			if _, err := w.tx.Exec(w.ctx, `UPDATE runs SET status = 'SUCCESS', rows_written = 3, notes = '{"mode": "append"}' WHERE id = $1`, run.ID); err != nil {
				t.Fatal(err)
			}
			c.before(w, ds, run)
			if err := w.q.finalizeIngest(w.tx, run, c.result(run)); err != nil {
				t.Fatal(err)
			}
			if now := w.now(ds); now.key != c.key || now.rows != 12 || !now.refreshedYesterday {
				t.Errorf("the datasource: %+v", now)
			}
			after, err := scanRunTx(w.ctx, w.tx, run.ID)
			if err != nil {
				t.Fatal(err)
			}
			if after.Status != "FAILURE" || after.Error == nil || *after.Error != c.said || after.RowsWritten != nil || after.Notes != nil {
				t.Errorf("the run: %s %v %v %v", after.Status, after.Error, after.RowsWritten, after.Notes)
			}
			// its list as an object and its one part: as a version, the list would take with it
			// the parts of the datasource it tried to add to
			queued := w.deletions()
			part := runlaunch.PartKeyOf(run.OutputKey)
			if len(queued) != 2 || queued[run.OutputKey] || queued[part] {
				t.Errorf("queued for deletion (key → with its parts): %v", queued)
			}
			if _, there := queued[run.OutputKey]; !there {
				t.Errorf("the run's list is not queued: %v", queued)
			}
			if _, there := queued[part]; !there {
				t.Errorf("the run's part is not queued: %v", queued)
			}
		})
	}
}

func TestAnAppendOfADatasourceThatIsGoneOrWasRefreshedLaterDropsOnlyWhatItWrote(t *testing.T) {
	w := newCompactionWorld(t)
	ds := w.datasource(inManifest)
	run := w.launchRefresh(appendSource(ds, inManifest), "postgresql")
	// a run launched after this one refreshed the datasource already
	if _, err := w.tx.Exec(w.ctx, `UPDATE datasources SET snapshot_run_id = $2 WHERE id = $1`, ds, run.ID+1); err != nil {
		t.Fatal(err)
	}
	if err := w.q.finalizeIngest(w.tx, run, appendResult(run, inManifest, true)); err != nil {
		t.Fatal(err)
	}
	if now := w.now(ds); now.key != inManifest {
		t.Errorf("the datasource points at %s", now.key)
	}
	queued := w.deletions()
	if len(queued) != 2 || queued[run.OutputKey] || queued[runlaunch.PartKeyOf(run.OutputKey)] {
		t.Errorf("queued for deletion (key → with its parts): %v", queued)
	}
	// and the run does not stay a success that «added three rows»
	after, err := scanRunTx(w.ctx, w.tx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Status != "FAILURE" || after.Error == nil || *after.Error != appendOvertaken || after.RowsWritten != nil {
		t.Errorf("the run: %s %v %v", after.Status, after.Error, after.RowsWritten)
	}
}

func TestAnAppendOfADatasourceDeletedMeanwhileIsAFailedRunAndDropsOnlyWhatItWrote(t *testing.T) {
	gone := newCompactionWorld(t)
	dsGone := gone.datasource(inManifest)
	orphan := gone.launchRefresh(appendSource(dsGone, inManifest), "postgresql")
	if _, err := gone.tx.Exec(gone.ctx, `UPDATE runs SET datasource_id = NULL WHERE id = $1`, orphan.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := gone.tx.Exec(gone.ctx, `DELETE FROM datasources WHERE id = $1`, dsGone); err != nil {
		t.Fatal(err)
	}
	orphan, err := scanRunTx(gone.ctx, gone.tx, orphan.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := gone.q.finalizeIngest(gone.tx, orphan, appendResult(orphan, inManifest, true)); err != nil {
		t.Fatal(err)
	}
	queued := gone.deletions()
	if len(queued) != 2 || queued[orphan.OutputKey] || queued[runlaunch.PartKeyOf(orphan.OutputKey)] {
		t.Errorf("a deleted datasource: queued for deletion (key → with its parts): %v", queued)
	}
	if after, err := scanRunTx(gone.ctx, gone.tx, orphan.ID); err != nil || after.Status != "FAILURE" || after.Error == nil ||
		*after.Error != appendOfNothing {
		t.Errorf("a deleted datasource: the run: %s %v (%v)", after.Status, after.Error, err)
	}
}

func TestAnAppendRefusedByTheContractDropsItsListAsAnObjectAndItsPart(t *testing.T) {
	w := newCompactionWorld(t)
	ds := w.datasource(inManifest)
	run := w.launchRefresh(appendSource(ds, inManifest), "postgresql")
	if err := w.q.refuseSnapshot(w.tx, run, pyjson.Object{{Key: "outcome", Value: "failed"}}); err != nil {
		t.Fatal(err)
	}
	queued := w.deletions()
	part := runlaunch.PartKeyOf(run.OutputKey)
	_, list := queued[run.OutputKey]
	_, added := queued[part]
	if len(queued) != 2 || !list || !added || queued[run.OutputKey] || queued[part] {
		t.Errorf("queued for deletion (key → with its parts): %v", queued)
	}
	if now := w.now(ds); now.key != inManifest {
		t.Errorf("the datasource points at %s", now.key)
	}
}

func TestADatasourceInAnotherBucketIsReadWholeNotAppended(t *testing.T) {
	w := newCompactionWorld(t)
	ds := w.datasource(inOne)
	src := appendSource(ds, inOne)
	src.Bucket = "the-bucket-of-before"
	run := w.launchRefresh(src, "postgresql")
	if runlaunch.InParts(run.OutputKey) || strings.Contains((*w.asked)[len(*w.asked)-1], `"append"`) {
		t.Errorf("an append into a bucket the engine does not write: %s", run.OutputKey)
	}
}

func TestASyncReplacesAListWithOneFileAndDropsTheListWithItsParts(t *testing.T) {
	w := newCompactionWorld(t)
	ds := w.datasource(inManifest)
	src := appendSource(ds, inManifest)
	src.Whole = true
	run := w.launchRefresh(src, "postgresql")
	result := pyjson.Object{{Key: "status", Value: "success"}, {Key: "bucket", Value: "data-prep"}, {Key: "output_key", Value: run.OutputKey},
		{Key: "rows_written", Value: int64(20)}, {Key: "columns", Value: []any{pyjson.Object{{Key: "name", Value: "id"}, {Key: "dtype", Value: "Int64"}}}}}
	if err := w.q.finalizeIngest(w.tx, run, result); err != nil {
		t.Fatal(err)
	}
	if now := w.now(ds); now.key != run.OutputKey || now.rows != 20 || runlaunch.InParts(now.key) {
		t.Errorf("the datasource: %+v", now)
	}
	// the version it left for good: the list, and with it every part it lists
	queued := w.deletions()
	if whole, there := queued[inManifest]; len(queued) != 1 || !there || !whole {
		t.Errorf("queued for deletion (key → with its parts): %v", queued)
	}
}

func TestAWholeRefreshOfOneFileDropsThatFileAsBefore(t *testing.T) {
	w := newCompactionWorld(t)
	ds := w.datasource(inOne)
	src := appendSource(ds, inOne)
	src.RefreshMode = "snapshot"
	run := w.launchRefresh(src, "postgresql")
	result := pyjson.Object{{Key: "status", Value: "success"}, {Key: "output_key", Value: run.OutputKey}, {Key: "rows_written", Value: int64(20)},
		{Key: "columns", Value: []any{}}}
	if err := w.q.finalizeIngest(w.tx, run, result); err != nil {
		t.Fatal(err)
	}
	queued := w.deletions()
	if whole, there := queued[inOne]; len(queued) != 1 || !there || whole {
		t.Errorf("queued for deletion (key → with its parts): %v", queued)
	}
}

func TestTheNotesOfAnAppendSayWhatItAdded(t *testing.T) {
	w := newCompactionWorld(t)
	run := w.launchRefresh(appendSource(w.datasource(inOne), inOne), "postgresql")
	notes := notesOf(appendResult(run, inOne, true))
	if notes == nil || *notes != `{"mode": "append", "rows_added": 3, "parts": 2}` {
		t.Errorf("the notes: %v", notes)
	}
	nothing := notesOf(appendResult(run, inOne, false))
	if nothing == nil || *nothing != `{"mode": "append", "rows_added": 0}` {
		t.Errorf("the notes of nothing new: %v", nothing)
	}
	if plain := notesOf(pyjson.Object{{Key: "rows_written", Value: int64(3)}}); plain != nil {
		t.Errorf("a whole import has notes: %s", *plain)
	}
}

func TestTheModeAndTheCursorOfADatasourceAreChecked(t *testing.T) {
	table, sheet := "table", "gsheets"
	columns := `[{"name": "id", "dtype": "Int64"}, {"name": "price", "dtype": "Decimal(precision=18, scale=2)"},
		{"name": "day", "dtype": "Date"}, {"name": "at", "dtype": "Datetime(time_unit='us', time_zone=None)"},
		{"name": "ratio", "dtype": "Float64"}, {"name": "name", "dtype": "String"}, {"name": "ok", "dtype": "Boolean"}]`
	db := &datasourceRow{Kind: "database", SourceType: &table, Columns: columns}
	for _, cursor := range []string{"id", "price", "day", "at", "ratio"} {
		mode, got, keys, ref := checkedRefreshMode(db, "append", cursor, []string{"id"})
		if ref != nil || mode != "append" || got == nil || *got != cursor || keys != "[]" {
			t.Errorf("%s as the cursor: %s %v %v", cursor, mode, got, ref)
		}
	}
	// back to the whole refresh the cursor is forgotten, whatever was sent with it
	if mode, got, keys, ref := checkedRefreshMode(db, "snapshot", "id", []string{"id"}); ref != nil || mode != "snapshot" || got != nil || keys != "[]" {
		t.Errorf("snapshot: %s %v %v", mode, got, ref)
	}
	refused := []struct {
		ds     *datasourceRow
		cursor string
		said   string
	}{
		{db, "", "An incremental refresh needs a cursor column"},
		{db, "region", "Not a column of this datasource: region"},
		{db, "name", "The column name (String) cannot be the cursor"},
		{db, "ok", "The column ok (Boolean) cannot be the cursor"},
		{&datasourceRow{Kind: "database", SourceType: &table, Columns: "[]"}, "id", "has no columns yet"},
		{&datasourceRow{Kind: "flow", Columns: columns}, "id", "Only a datasource read from a table or a query of a database"},
		{&datasourceRow{Kind: "database", SourceType: &sheet, Columns: columns}, "id", "Only a datasource read from a table or a query of a database"},
	}
	for _, c := range refused {
		_, _, _, ref := checkedRefreshMode(c.ds, "append", c.cursor, nil)
		if ref == nil || ref.Status != 422 || !strings.Contains(ref.Detail, c.said) {
			t.Errorf("cursor %q: %v, want a 422 saying %q", c.cursor, ref, c.said)
		}
	}
}

// docs/specs/delete-insert.md: delete and insert takes the append's cursor and a key of the
// datasource's own columns, none floating-point; the key is kept as JSON.
func TestTheKeyOfADeleteAndInsertIsChecked(t *testing.T) {
	table := "table"
	columns := `[{"name": "id", "dtype": "Int64"}, {"name": "region", "dtype": "String"}, {"name": "at", "dtype": "Date"},
		{"name": "ratio", "dtype": "Float64"}, {"name": "tags", "dtype": "List(String)"}]`
	db := &datasourceRow{Kind: "database", SourceType: &table, Columns: columns}
	mode, cursor, keys, ref := checkedRefreshMode(db, "delete_insert", "at", []string{" id ", "region", ""})
	if ref != nil || mode != "delete_insert" || cursor == nil || *cursor != "at" || keys != `["id", "region"]` {
		t.Errorf("delete and insert: %s %v %s %v", mode, cursor, keys, ref)
	}
	refused := []struct {
		keys   []string
		cursor string
		said   string
	}{
		{nil, "at", "needs the key's columns"},
		{[]string{"id", "id"}, "at", "The key names id more than once"},
		{[]string{"nope"}, "at", "Not a column of this datasource: nope"},
		{[]string{"ratio"}, "at", "The column ratio (Float64) cannot be part of a key"},
		{[]string{"tags"}, "at", "The column tags (List(String)) cannot be part of a key"},
		{[]string{"id"}, "", "An incremental refresh needs a cursor column"},
	}
	for _, c := range refused {
		_, _, _, ref := checkedRefreshMode(db, "delete_insert", c.cursor, c.keys)
		if ref == nil || ref.Status != 422 || !strings.Contains(ref.Detail, c.said) {
			t.Errorf("keys %v: %v, want a 422 saying %q", c.keys, ref, c.said)
		}
	}
	many := make([]string, 21)
	for i := range many {
		many[i] = fmt.Sprintf("c%d", i)
	}
	if _, _, _, ref := checkedRefreshMode(db, "delete_insert", "at", many); ref == nil || !strings.Contains(ref.Detail, "at most 20 columns") {
		t.Errorf("21 columns: %v", ref)
	}
}

// ── delete and insert by key (docs/specs/delete-insert.md) ────────────────────────────────────

func deleteInsertSource(ds int64, key string) *runlaunch.Source {
	src := appendSource(ds, key)
	src.RefreshMode, src.CursorColumn, src.KeyColumns = "delete_insert", "changed", []string{"id", "region"}
	return src
}

func TestARefreshByDeleteAndInsertSendsItsKeyAsAKeywordOfItsOwn(t *testing.T) {
	w := newCompactionWorld(t)
	ds := w.datasource(inOne)
	run := w.launchRefresh(deleteInsertSource(ds, inOne), "postgresql")
	if !runlaunch.InParts(run.OutputKey) {
		t.Errorf("a delete and insert writes a list: %s", run.OutputKey)
	}
	asked := strings.ReplaceAll((*w.asked)[len(*w.asked)-1], ": ", ":")
	for _, want := range []string{`"append":{"bucket":"data-prep","key":"` + inOne + `","cursor_column":"changed"}`,
		`"delete_insert":{"keys":["id","region"]}`} {
		if !strings.Contains(asked, want) {
			t.Errorf("the engine's request lacks %s: %s", want, asked)
		}
	}
	// without its key it is never launched as an append: a whole refresh instead
	noKey := deleteInsertSource(ds, inOne)
	noKey.KeyColumns = nil
	if run := w.launchRefresh(noKey, "postgresql"); runlaunch.InParts(run.OutputKey) {
		t.Errorf("a delete and insert without a key is launched incrementally: %s", run.OutputKey)
	}
	// a sync of such a datasource says so
	sync := deleteInsertSource(ds, inOne)
	sync.Whole = true
	if run := w.launchRefresh(sync, "postgresql"); run.Notes == nil || *run.Notes != `{"mode": "sync"}` {
		t.Errorf("the notes of a sync: %v", run.Notes)
	}
}

func TestADeleteAndInsertDropsTheListBeforeAndThePartsItWroteAgain(t *testing.T) {
	w := newCompactionWorld(t)
	ds := w.datasource(inManifest)
	run := w.launchRefresh(deleteInsertSource(ds, inManifest), "postgresql")
	rewrittenFrom := "datasets/7/20261129T020000Z-00000009/000000.parquet"
	result := appendResult(run, inManifest, true).Set("mode", "delete_insert").Set("rows_deleted", int64(4)).
		Set("duplicate_keys", int64(1)).Set("dropped", []any{inManifest, rewrittenFrom})
	if err := w.q.finalizeIngest(w.tx, run, result); err != nil {
		t.Fatal(err)
	}
	if now := w.now(ds); now.key != run.OutputKey || now.rows != 15 {
		t.Errorf("the datasource: %+v", now)
	}
	queued := w.deletions()
	if len(queued) != 2 || queued[inManifest] || queued[rewrittenFrom] {
		t.Errorf("queued for deletion (key → with its parts): %v", queued)
	}
	if notes := notesOf(result); notes == nil ||
		*notes != `{"mode": "delete_insert", "rows_added": 3, "rows_deleted": 4, "duplicate_keys": 1, "parts": 2}` {
		t.Errorf("the notes: %v", notes)
	}
}

// ── an Output that publishes into its datasource's parts (`flow-output-modes`) ──────────────

// flowPublish is a flow's run that published by mode into the flow datasource at key: the
// datasource, and the run as its close reads it.
func (w *compactionWorld) flowPublish(key, mode string) (int64, *runRow) {
	w.t.Helper()
	ds := w.one(`INSERT INTO datasources (name, description, project_id, owner_id, bucket, key, rows, columns, sort_keys,
		column_descriptions, kind, created_at, updated_at, refreshed_at) VALUES ('fp out', '', $1, $2, 'data-prep', $3, 12,
		'[{"name": "id", "dtype": "Int64"}]', '["id"]', '{}', 'flow', now(), now(), now()) RETURNING id`, w.folder, w.user, key)
	manifest := runlaunch.ManifestKey(ds)
	id := w.one(`INSERT INTO runs (kind, task_id, status, launched_by, trigger_type, input_key, output_bucket, output_key,
		publish_name, publish_project_id, publish_description, publish_overwrite, publish_sort_keys, started_at, publish_mode,
		publish_keys) VALUES ('flow', 'task-fp', 'SUCCESS', $1, 'manual', 'in.parquet', 'data-prep', $2, 'fp out', $3, '', false,
		'["id"]', now(), $4, '["id"]') RETURNING id`, w.user, manifest, w.folder, mode)
	run, err := scanRunTx(w.ctx, w.tx, id)
	if err != nil {
		w.t.Fatal(err)
	}
	return ds, run
}

func publishedResult(run *runRow, base string, appended bool, more ...pyjson.KV) pyjson.Object {
	pub := pyjson.Object{{Key: "mode", Value: "delete_insert"}, {Key: "appended", Value: appended}, {Key: "base_key", Value: base},
		{Key: "compacted", Value: false}}
	if appended {
		pub = append(pub, pyjson.KV{Key: "key", Value: run.OutputKey}, pyjson.KV{Key: "rows", Value: int64(20)},
			pyjson.KV{Key: "columns", Value: []any{pyjson.Object{{Key: "name", Value: "id"}, {Key: "dtype", Value: "Int64"}}}},
			pyjson.KV{Key: "dropped", Value: []any{base}})
	} else {
		pub = append(pub, pyjson.KV{Key: "key", Value: base}, pyjson.KV{Key: "dropped", Value: []any{}})
	}
	for _, kv := range more {
		pub = pub.Set(kv.Key, kv.Value)
	}
	return pyjson.Object{{Key: "status", Value: "success"}, {Key: "rows_written", Value: int64(3)}, {Key: "publish", Value: pub}}
}

func TestAnOutputIntoPartsMovesItsDatasourceOntoTheNewVersionAndDropsWhatItNoLongerNeeds(t *testing.T) {
	w := newCompactionWorld(t)
	ds, run := w.flowPublish(inManifest, "delete_insert")
	if err := w.q.publishDatasource(w.tx, run, publishedResult(run, inManifest, true)); err != nil {
		t.Fatal(err)
	}
	if now := w.now(ds); now.key != run.OutputKey || now.rows != 20 || now.snapshotRun == nil || *now.snapshotRun != run.ID {
		t.Errorf("the datasource: %+v", now)
	}
	if queued := w.deletions(); len(queued) != 1 || queued[inManifest] {
		t.Errorf("queued for deletion (key → with its parts): %v", queued)
	}
}

func TestAnOutputIntoPartsCompactedPointsAtItsFileAndDropsTheNewListToo(t *testing.T) {
	w := newCompactionWorld(t)
	ds, run := w.flowPublish(inManifest, "append")
	file := "datasets/7/20261206T030000Z-0000000f.parquet"
	part := runlaunch.PartKeyOf(run.OutputKey)
	result := publishedResult(run, inManifest, true, pyjson.KV{Key: "key", Value: file}, pyjson.KV{Key: "compacted", Value: true},
		pyjson.KV{Key: "dropped", Value: []any{inManifest, run.OutputKey, part}})
	if err := w.q.publishDatasource(w.tx, run, result); err != nil {
		t.Fatal(err)
	}
	if now := w.now(ds); now.key != file {
		t.Errorf("the datasource points at %s", now.key)
	}
	if queued := w.deletions(); len(queued) != 3 || !(queued[inManifest] == false && queued[run.OutputKey] == false) {
		t.Errorf("queued for deletion: %v", queued)
	}
}

func TestAnOutputIntoPartsWhoseDatasourceMovedFailsAndDropsWhatItWrote(t *testing.T) {
	w := newCompactionWorld(t)
	ds, run := w.flowPublish(inManifest, "delete_insert")
	rewritten := strings.TrimSuffix(run.OutputKey, ".parts.json") + "/rewritten-000000.parquet"
	result := publishedResult(run, inOne, true, pyjson.KV{Key: "written", // read another version
		Value: []any{rewritten, runlaunch.PartKeyOf(run.OutputKey), run.OutputKey}})
	if err := w.q.publishDatasource(w.tx, run, result); err != nil {
		t.Fatal(err)
	}
	if now := w.now(ds); now.key != inManifest {
		t.Errorf("the datasource moved to %s", now.key)
	}
	after, err := scanRunTx(w.ctx, w.tx, run.ID)
	if err != nil || after.Status != "FAILURE" || after.Error == nil || *after.Error != publishOvertaken {
		t.Errorf("the run: %+v (%v)", after, err)
	}
	queued := w.deletions()
	if _, list := queued[run.OutputKey]; !list || len(queued) != 3 {
		t.Errorf("queued for deletion: %v", queued)
	}
	if _, again := queued[rewritten]; !again {
		t.Errorf("the part written again is not queued: %v", queued)
	}
}

func TestAnOutputIntoPartsOfNoRowsKeepsTheVersionAndDropsItsPart(t *testing.T) {
	w := newCompactionWorld(t)
	ds, run := w.flowPublish(inManifest, "append")
	if err := w.q.publishDatasource(w.tx, run, publishedResult(run, inManifest, false)); err != nil {
		t.Fatal(err)
	}
	if now := w.now(ds); now.key != inManifest || now.snapshotRun == nil || *now.snapshotRun != run.ID {
		t.Errorf("the datasource: %+v", now)
	}
	if _, part := w.deletions()[runlaunch.PartKeyOf(run.OutputKey)]; !part {
		t.Errorf("the run's part is not queued: %v", w.deletions())
	}
}

// ── what the review of 2026-12-06 found: versions of the engine and the gateway side by side ──

func TestAnOutputIntoPartsAnsweredWithoutAPublishFailsAndLeavesTheDatasource(t *testing.T) {
	w := newCompactionWorld(t)
	ds, run := w.flowPublish(inManifest, "delete_insert")
	// an engine of the previous version: the output written whole where the part goes, no publish
	whole := pyjson.Object{{Key: "status", Value: "success"}, {Key: "rows_written", Value: int64(3)},
		{Key: "columns", Value: []any{}}}
	if err := w.q.publishDatasource(w.tx, run, whole); err != nil {
		t.Fatal(err)
	}
	if now := w.now(ds); now.key != inManifest || now.rows != 12 {
		t.Errorf("the datasource was touched: %+v", now)
	}
	after, err := scanRunTx(w.ctx, w.tx, run.ID)
	if err != nil || after.Status != "FAILURE" || after.Error == nil || *after.Error != modeNotPublished || after.RowsWritten != nil {
		t.Errorf("the run: %+v (%v)", after, err)
	}
	queued := w.deletions()
	if _, version := queued[inManifest]; version || len(queued) != 2 {
		t.Errorf("queued for deletion: %v", queued)
	}
}

func TestARefreshAskedToDeleteAndInsertThatAppendedIsRefused(t *testing.T) {
	w := newCompactionWorld(t)
	ds := w.datasource(inManifest)
	run := w.launchRefresh(deleteInsertSource(ds, inManifest), "postgresql")
	if run.PublishMode != "delete_insert" {
		t.Fatalf("the mode asked is not kept: %q", run.PublishMode)
	}
	// an engine API of the previous version dropped `delete_insert` and appended
	if err := w.q.finalizeIngest(w.tx, run, appendResult(run, inManifest, true)); err != nil {
		t.Fatal(err)
	}
	if now := w.now(ds); now.key != inManifest {
		t.Errorf("the datasource moved to %s", now.key)
	}
	after, err := scanRunTx(w.ctx, w.tx, run.ID)
	if err != nil || after.Status != "FAILURE" || after.Error == nil || *after.Error != modeNotAnswered {
		t.Errorf("the run: %+v (%v)", after, err)
	}
}
