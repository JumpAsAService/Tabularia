package api

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/config"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/engine"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/flowaccess"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/jobs"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/protected"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyd"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/runlaunch"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/scriptcfg"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/semanticmodels"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/server"
)

// routes/runs.py: reading one run, or a flow's, reconciled with the engine on the way
// (_reconcile), every branch in Go: a Script or Container run (script_runs.close_if_orphaned),
// a scheduled orchestration closed for staying queued too long (its notice), a run whose
// datasource has a data contract on. A run that closes tells the lineage catalog
// (openlineage.run_closed), after the commit.

func init() {
	register("runs_read", func(d *Deps) []server.Route {
		return []server.Route{
			{Method: http.MethodGet, Pattern: "/runs/{run_id}", Handler: server.Authed(d.Auth, "/runs/{run_id}", d.getRun)},
			{Method: http.MethodGet, Pattern: "/flows/{flow_id}/runs", Handler: server.Authed(d.Auth, "/flows/{flow_id}/runs", d.listRuns)},
		}
	})
}

var terminal = map[string]bool{"SUCCESS": true, "FAILURE": true}

const (
	placeholderTask          = "pending-"
	neverQueuedAfterSeconds  = 300
	sideEffectAttempts       = 3
	queueTimedOut            = "The run stayed in the queue too long without an orchestrator picking it up: it did not run. Launch the flow again."
	neverQueued              = "The run was never queued on the engine: the gateway stopped while launching it. Launch it again."
	revokedByAdministrator   = "Job stopped (revoked by an administrator)"
	oomMessage               = "The run was stopped: its worker process was killed, most often because it ran out of available memory. Reduce the data (filter/limit) or simplify the flow; if it needs more memory, raise the workers' limit (worker.resources.limits.memory in the Helm chart, WORKER_MEM_LIMIT with Compose). A worker stopped meanwhile (an upgrade, a drained node) ends a run the same way: run it again."
	saveMemoryHint           = "«Save memory», in the flow's options, makes a run finish with less memory, in more time." // the worker's (engine/pieces.py)
	saveMemoryIfOff          = "If «Save memory» is off in the flow's options, turn it on: a run then needs less memory, and more time."
	webhookPayloadMaxErrorLn = 1000
)

var (
	oomSigns          = []string{"signal 9", "sigkill", "workerlosterror", "memoryerror", "out of memory"}
	engineTold        = []string{"The worker running it stopped before the end"}
	dbMessagePrefixes = []string{"PostgreSQL:", "ClickHouse:", "MySQL:", "MariaDB:", "Trino:", "Oracle:", "SQL Server:", "S3:",
		"Database:", "SFTP:", "API:", "Google Sheets:"}
)

func (q *request) readRun(id int64) (*runRow, error) {
	var x runRow
	err := q.d.DB.QueryRow(q.ctx, `SELECT `+runColumns+` FROM runs r WHERE r.id = $1`, id).Scan(x.dest()...)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &x, err
}

func ageSeconds(t time.Time) float64 { return jobs.Now().Sub(t).Seconds() }

func runes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// friendlyError is _friendly_error: an OOM kill said in words.
func friendlyError(e, detail *string) *string {
	if e != nil {
		for _, p := range append(append([]string{}, dbMessagePrefixes...), engineTold...) {
			if strings.HasPrefix(*e, p) {
				return e
			}
		}
	}
	blob := strings.ToLower(deref(e) + "\n" + deref(detail))
	for _, s := range oomSigns {
		if strings.Contains(blob, s) {
			return strp(oomMessage)
		}
	}
	return e
}

// runError is what a failed run says of itself: friendlyError, and for a flow's run stopped by its memory the option
// that helps, on the engines that compute in the worker and follow it. The worker says it itself in the errors that
// come from its engine, without knowing whether a flow is behind them: a SQL script's or a model's run has no options.
func runError(kind string, engine, e, detail *string) *string {
	f := friendlyError(e, detail)
	if f == nil {
		return f
	}
	if kind != "flow" {
		return strp(strings.TrimSuffix(*f, " "+saveMemoryHint))
	}
	if follows := engine == nil || *engine == "duckdb" || *engine == "polars"; !follows || *f != oomMessage && !strings.HasPrefix(*f, engineTold[0]) {
		return f
	}
	return strp(*f + " " + saveMemoryIfOff)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// pyDumps is json.dumps(v): Python's defaults.
func pyDumps(v any) string {
	s, _ := pyjson.Dumps(v, pyjson.Options{EnsureASCII: true})
	return s
}

// sftpWritten is _sftp_written.
func sftpWritten(summary *string, outcome any) *string {
	o, ok := outcome.(pyjson.Object)
	if summary == nil || *summary == "" || !ok {
		return nil
	}
	v, err := pyjson.Loads(*summary)
	d, isObj := v.(pyjson.Object)
	if err != nil || !isObj {
		return nil
	}
	switch d.Value("type") {
	case "sftp":
		for _, k := range []string{"path", "bytes"} {
			if x, has := o.Get(k); has {
				d = d.Set(k, x)
			}
		}
	case "s3":
		k := o.Value("key")
		if !pyjson.Truthy(k) || pyjson.Repr(k) == pyjson.Repr(d.Value("key")) {
			return nil
		}
		d = d.Set("written_key", k)
	default:
		return nil
	}
	s := runes(pyDumps(d), 2000)
	return &s
}

// notesOf is _notes_of.
func notesOf(result pyjson.Object) *string {
	if mode := result.Value("mode"); mode == "append" || mode == "delete_insert" {
		// a refresh by append: what it added, and in how many parts the datasource is now; by
		// delete and insert, what it took out too, and the keys that came on more than one row
		notes := pyjson.Object{{Key: "mode", Value: mode}, {Key: "rows_added", Value: pyjson.Or(result.Value("rows_written"), int64(0))}}
		if mode == "delete_insert" {
			notes = notes.Set("rows_deleted", pyjson.Or(result.Value("rows_deleted"), int64(0)))
			if repeated, _ := result.Value("duplicate_keys").(int64); repeated > 0 {
				notes = notes.Set("duplicate_keys", repeated)
			}
		}
		if parts, ok := result.Value("parts").(int64); ok {
			notes = notes.Set("parts", parts)
		}
		s := pyDumps(notes)
		return &s
	}
	missing, _ := result.Value("missing").([]any)
	repeated, _ := result.Value("duplicate_keys").(int64)
	if dest, ok := result.Value("destination").(pyjson.Object); ok && repeated == 0 {
		// a database Output by delete and insert: the keys that came on more than one new row
		repeated, _ = dest.Value("duplicate_keys").(int64)
	}
	if len(missing) == 0 && repeated == 0 {
		return nil
	}
	shown := missing
	if len(shown) > 50 {
		shown = shown[:50]
	}
	notes := pyjson.Object{{Key: "missing", Value: append([]any{}, shown...)},
		{Key: "missing_count", Value: pyjson.Or(result.Value("missing_count"), int64(len(missing)))},
		{Key: "expansions", Value: result.Value("expansions")}}
	if repeated != 0 {
		notes = notes.Set("duplicate_keys", repeated)
	}
	s := runes(pyDumps(notes), 20000)
	return &s
}

// emailSent is _email_sent: the worker's outcome over the summary written at launch.
func emailSent(summary *string, outcome any) string {
	text := deref(summary)
	if text == "" {
		text = "{}"
	}
	launched, err := pyjson.Loads(text)
	if err != nil {
		launched = pyjson.Object{}
	}
	l, okL := launched.(pyjson.Object)
	o, okO := outcome.(pyjson.Object)
	if okL && okO {
		merged := append(pyjson.Object(nil), l...)
		for _, kv := range o {
			merged = merged.Set(kv.Key, kv.Value)
		}
		return pyDumps(merged)
	}
	return runes(pyDumps(outcome), 2000)
}

// emailNotSent is _email_not_sent.
func emailNotSent(summary *string) *string {
	if summary == nil || *summary == "" {
		return nil
	}
	v, err := pyjson.Loads(*summary)
	d, ok := v.(pyjson.Object)
	if err != nil || !ok || d.Value("ok") != nil {
		return nil
	}
	d = d.Set("ok", false).Set("error", "not sent: the run did not succeed")
	s := pyDumps(d)
	return &s
}

// queueDeletion is blobgc.schedule_blob_deletion (in the caller's transaction): the object is
// deleted by the scheduler's sweep after the grace period, longer than any run. `withParts`
// says the key is a VERSION of a datasource: when it is a list of parts, the engine deletes
// the parts it lists with it (docs/specs/incremental-parts-lifecycle.md).
func (q *request) queueDeletion(tx pgx.Tx, bucket, key, reason string, withParts bool) error {
	if key == "" {
		return nil
	}
	now := jobs.Now()
	grace := time.Duration(q.d.Panel.RunStaleTimeout()+600) * time.Second
	_, err := tx.Exec(q.ctx, `INSERT INTO pending_blob_deletions (bucket, key, reason, delete_after, created_at, with_parts)
		VALUES ($1, $2, $3, $4, $5, $6)`, bucket, key, reason, now.Add(grace), now, withParts)
	return err
}

// dropVersion queues a version of a datasource nobody points at any more: the file, or the
// list of parts with every part it lists. Only for a key a datasource pointed at and left for
// good (replaced by a whole refresh, published over, deleted): never for a list that shares
// its parts with the one the datasource is on.
func (q *request) dropVersion(tx pgx.Tx, bucket, key, reason string) error {
	return q.queueDeletion(tx, bucket, key, reason, runlaunch.InParts(key))
}

// dropObject queues that one object and nothing else.
func (q *request) dropObject(tx pgx.Tx, bucket, key, reason string) error {
	return q.queueDeletion(tx, bucket, key, reason, false)
}

// dropRunOutput queues what a run wrote and nothing points at. A whole import or a flow wrote
// one file. A refresh by append wrote a list of parts, which lists the parts of the version
// it added to: the list goes as an object, with the one part the run added, and never as a
// version.
func (q *request) dropRunOutput(tx pgx.Tx, run *runRow, reason string) error {
	if err := q.dropObject(tx, run.OutputBucket, run.OutputKey, reason); err != nil {
		return err
	}
	if runlaunch.InParts(run.OutputKey) {
		return q.dropObject(tx, run.OutputBucket, runlaunch.PartKeyOf(run.OutputKey), reason)
	}
	return nil
}

// contractTargetID is _contract_target_id.
func (q *request) contractTargetID(run *runRow) (*int64, error) {
	if run.DatasourceID != nil {
		return run.DatasourceID, nil
	}
	if run.PublishName != nil && *run.PublishName != "" && run.PublishProjectID != nil && *run.PublishProjectID != 0 {
		var id int64
		err := q.d.DB.QueryRow(q.ctx, `SELECT id FROM datasources WHERE project_id = $1 AND name = $2 ORDER BY id LIMIT 1`,
			*run.PublishProjectID, *run.PublishName).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return &id, err
	}
	return nil, nil
}

// progressOf keeps the engine's progress of a running run, for run_out (session.info).
type progressOf map[int64]pyjson.Object

// reconcile is _reconcile: a run not finished aligned with its task on the engine.
func (q *request) reconcile(run *runRow, progress progressOf) (*runRow, error) {
	if terminal[run.Status] {
		return run, nil
	}
	if run.Kind == "orchestration" {
		if run.Status == "PENDING" {
			return q.closeIfQueuedTooLong(run)
		}
		return run, nil
	}
	if run.Kind == "script" || run.Kind == "container" || run.Kind == "model" || run.Kind == "model_predict" {
		// a Kubernetes Job the orchestration follows: here only an orphan is closed
		return q.closeIfOrphaned(run, scriptcfg.Load(config.FromOS()))
	}
	if strings.HasPrefix(run.TaskID, placeholderTask) {
		return q.closeIfNeverQueued(run)
	}
	ctx, cancel := context.WithTimeout(q.ctx, engine.Check)
	res, raw, err := q.d.Engine.JSON(ctx, http.MethodGet, "/tasks/"+run.TaskID, nil)
	cancel()
	if err != nil {
		q.d.Log.Warn("reconciling a run put off", "run", run.ID, "err", err)
		return run, nil
	}
	_ = res
	parsed, err := pyjson.Loads(string(raw))
	if err != nil {
		q.d.Log.Warn("reconciling a run put off", "run", run.ID, "err", err)
		return run, nil
	}
	data, ok := parsed.(pyjson.Object)
	if !ok {
		return nil, errors.New("the engine's task is not an object")
	}
	newStatus := run.Status
	if v, has := data.Get("status"); has {
		s, isText := v.(string)
		if !isText {
			return nil, errors.New("the engine's status is not a text")
		}
		newStatus = s
	}
	if p, ok := data.Value("progress").(pyjson.Object); ok {
		progress[run.ID] = p
	}
	result := data.Value("result")
	if !pyjson.Truthy(result) {
		result = pyjson.Object{}
	}
	textOf := func(k string) (*string, error) {
		switch v := data.Value(k).(type) {
		case nil:
			return nil, nil
		case string:
			return &v, nil
		}
		return nil, fmt.Errorf("the engine's %s is not a text", k)
	}
	errText, err := textOf("error")
	if err != nil {
		return nil, err
	}
	errDetail, err := textOf("error_detail")
	if err != nil {
		return nil, err
	}
	if newStatus == "REVOKED" {
		newStatus = "FAILURE"
		if errText == nil || *errText == "" {
			errText = strp(revokedByAdministrator)
		}
		errDetail = nil
	}
	started := run.StartedAt
	if run.EngineStartedAt != nil {
		started = *run.EngineStartedAt
	}
	stale := q.d.Panel.RunStaleTimeout()
	if !terminal[newStatus] && ageSeconds(started) > float64(stale) {
		ctx, cancel := context.WithTimeout(q.ctx, engine.Check)
		if _, _, err := q.d.Engine.JSON(ctx, http.MethodDelete, "/tasks/"+run.TaskID, nil); err != nil {
			q.d.Log.Warn("revoking a stale run's task failed", "run", run.ID, "err", err)
		}
		cancel()
		newStatus = "FAILURE"
		errText = strp(fmt.Sprintf("Timeout: the run exceeded the maximum time (%d min) without completing and was stopped. "+
			"If the flow is just slow, raise the limit (ENGINE__RUN_STALE_TIMEOUT_SECONDS) or reduce the data.", pyFloorDiv(stale, 60)))
		errDetail = nil
	}
	if newStatus == run.Status {
		return run, nil
	}
	if !terminal[newStatus] {
		// conditional: another process may have closed the run meanwhile
		sql := `UPDATE runs SET status = $2 WHERE id = $1 AND status NOT IN ('SUCCESS', 'FAILURE')`
		if newStatus == "STARTED" && run.EngineStartedAt == nil {
			sql = `UPDATE runs SET status = $2, engine_started_at = $3 WHERE id = $1 AND status NOT IN ('SUCCESS', 'FAILURE')`
			_, err = q.d.DB.Exec(q.ctx, sql, run.ID, newStatus, jobs.Now())
		} else {
			_, err = q.d.DB.Exec(q.ctx, sql, run.ID, newStatus)
		}
		if err != nil {
			return nil, err
		}
		return q.readRun(run.ID)
	}
	// the terminal claim and its effect, atomic
	type col struct {
		name  string
		value any
	}
	values := []col{{"status", newStatus}, {"finished_at", jobs.Now()}}
	res2, isObj := result.(pyjson.Object)
	if newStatus == "SUCCESS" && !isObj {
		return nil, errors.New("the engine's result is not an object")
	}
	// the data contract's report
	report, refused, err := q.contractVerdict(run, newStatus, res2)
	if err != nil {
		return nil, err
	}
	if refused {
		rows, err := intColumn(res2.Value("rows_written"))
		if err != nil {
			return nil, err
		}
		values = []col{{"status", "FAILURE"}, values[1], {"rows_written", rows}, {"error", runes(brokenRulesMessage(report), 2000)}}
		if ns := emailNotSent(run.Email); ns != nil {
			values = append(values, col{"email", *ns})
		}
	} else if newStatus == "SUCCESS" {
		rows, err := intColumn(res2.Value("rows_written"))
		if err != nil {
			return nil, err
		}
		values = append(values, col{"rows_written", rows})
		if m, has := res2.Get("mirror"); has && m != nil {
			values = append(values, col{"mirror", runes(pyDumps(m), 2000)})
		}
		if e, has := res2.Get("email"); has && e != nil {
			values = append(values, col{"email", emailSent(run.Email, e)})
		}
		if wr := sftpWritten(run.Destination, res2.Value("destination")); wr != nil {
			values = append(values, col{"destination", *wr})
		}
		if n := notesOf(res2); n != nil {
			values = append(values, col{"notes", *n})
		}
	} else {
		f := runError(run.Kind, run.Engine, errText, errDetail)
		values = append(values, col{"error", runes(deref(f), 2000)})
		var detail any
		if errDetail != nil && *errDetail != "" {
			detail = runes(*errDetail, 20000)
		}
		values = append(values, col{"error_detail", detail})
		if ns := emailNotSent(run.Email); ns != nil {
			values = append(values, col{"email", *ns})
		}
	}
	set := make([]string, len(values))
	args := []any{run.ID}
	for i, c := range values {
		args = append(args, c.value)
		set[i] = fmt.Sprintf("%s = $%d", c.name, i+2)
	}
	claim := `UPDATE runs SET ` + strings.Join(set, ", ") + ` WHERE id = $1 AND status NOT IN ('SUCCESS', 'FAILURE')`
	for attempt := 1; attempt <= sideEffectAttempts; attempt++ {
		claimed := true
		err := pgx.BeginFunc(q.ctx, q.d.DB, func(tx pgx.Tx) error {
			tag, err := tx.Exec(q.ctx, claim, args...)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 { // another request closed this run already
				claimed = false
				return errRollback
			}
			after, err := scanRunTx(q.ctx, tx, run.ID)
			if err != nil {
				return err
			}
			if after.Kind == "semantic" {
				if err := q.closeSemanticAggregates(tx, after, newStatus == "SUCCESS" && !refused, res2); err != nil {
					return err
				}
			}
			if refused {
				if err := q.refuseSnapshot(tx, after, report); err != nil {
					return err
				}
			} else if newStatus == "SUCCESS" && after.Kind == "ingest" {
				if err := q.finalizeIngest(tx, after, res2); err != nil {
					return err
				}
				if err := q.recordContract(tx, run.ID, report, "refresh"); err != nil {
					return err
				}
			} else if newStatus == "SUCCESS" && after.Kind == "compact" {
				if err := q.finalizeCompact(tx, after, res2); err != nil {
					return err
				}
			} else if after.Kind == "compact" {
				// failed, stopped or timed out: the task may have uploaded its file already (it
				// is its last step), and nothing will ever point at it
				if err := q.dropObject(tx, after.OutputBucket, after.OutputKey,
					fmt.Sprintf("compaction %d did not succeed", after.ID)); err != nil {
					return err
				}
			} else if (after.Kind == "ingest" || (after.Kind == "flow" && newStatus != "SUCCESS")) && runlaunch.InParts(after.OutputKey) {
				// a refresh by append, or a flow publishing into parts, that failed, was stopped
				// or timed out: it may have uploaded its part, and its list too
				if err := q.dropRunOutput(tx, after, fmt.Sprintf("refresh %d did not succeed", after.ID)); err != nil {
					return err
				}
			} else if newStatus == "SUCCESS" && after.PublishName != nil && *after.PublishName != "" && after.PublishProjectID != nil &&
				*after.PublishProjectID != 0 && after.DatasourceID == nil {
				if err := q.publishDatasource(tx, after, res2); err != nil {
					return err
				}
				if err := q.recordMaterialized(tx, after); err != nil {
					return err
				}
				if err := q.recordContract(tx, run.ID, report, "publish"); err != nil {
					return err
				}
			}
			if after, err = scanRunTx(q.ctx, tx, run.ID); err != nil {
				return err
			}
			return q.enqueueWebhooks(tx, after)
		})
		if !claimed {
			return q.readRun(run.ID)
		}
		if err == nil {
			protected.Invalidate()                       // the table a run published is protected from now on, committed
			q.d.Lineage.RunClosed(q.ctx, q.d.DB, run.ID) // after the commit: tells a fact written already
			return q.readRun(run.ID)
		}
		q.d.Log.Warn("run: post-claim effect failed", "run", run.ID, "attempt", attempt, "err", err)
	}
	return q.readRun(run.ID)
}

var errRollback = errors.New("rollback")

func pyFloorDiv(a, b int64) int64 {
	return int64(math.Floor(float64(a) / float64(b)))
}

// intColumn is a JSON value written into an integer column as psycopg and PostgreSQL do.
func intColumn(v any) (any, error) {
	switch x := v.(type) {
	case nil:
		return nil, nil
	case int64:
		return x, nil
	case float64:
		return int64(math.RoundToEven(x)), nil
	case bool:
		return nil, errors.New("a boolean is no integer column")
	}
	return nil, fmt.Errorf("%T is no integer column", v)
}

func scanRunTx(ctx context.Context, tx pgx.Tx, id int64) (*runRow, error) {
	var x runRow
	err := tx.QueryRow(ctx, `SELECT `+runColumns+` FROM runs r WHERE r.id = $1`, id).Scan(x.dest()...)
	return &x, err
}

// closeIfQueuedTooLong is close_if_queued_too_long: the run closed sends its notice
// (notify_failure).
func (q *request) closeIfQueuedTooLong(run *runRow) (*runRow, error) {
	if ageSeconds(run.StartedAt) <= q.d.Panel.QueueTimeout() {
		return run, nil
	}
	closed := false
	err := pgx.BeginFunc(q.ctx, q.d.DB, func(tx pgx.Tx) error {
		tag, err := tx.Exec(q.ctx, `UPDATE runs SET status = 'FAILURE', error = $2, finished_at = $3 WHERE id = $1 AND status = 'PENDING'`,
			run.ID, queueTimedOut, jobs.Now())
		if err != nil || tag.RowsAffected() != 1 {
			return err
		}
		closed = true
		after, err := scanRunTx(q.ctx, tx, run.ID)
		if err != nil {
			return err
		}
		if err := q.closeSemanticAggregates(tx, after, false, nil); err != nil {
			return err
		}
		return q.enqueueWebhooks(tx, after)
	})
	if err != nil {
		return nil, err
	}
	after, err := q.readRun(run.ID)
	if err == nil && closed && after != nil {
		q.d.notifyFailure(q.ctx, after)
	}
	return after, err
}

// closeIfNeverQueued is _close_if_never_queued.
func (q *request) closeIfNeverQueued(run *runRow) (*runRow, error) {
	if ageSeconds(run.StartedAt) <= neverQueuedAfterSeconds {
		return run, nil
	}
	if _, err := q.d.DB.Exec(q.ctx, `UPDATE runs SET status = 'FAILURE', finished_at = $2, error = $3
		WHERE id = $1 AND status NOT IN ('SUCCESS', 'FAILURE')`, run.ID, jobs.Now(), neverQueued); err != nil {
		return nil, err
	}
	return q.readRun(run.ID)
}

type dsSnapshot struct {
	ID            int64
	Bucket, Key   string
	Kind          string
	OwnerID       *int64
	SnapshotRunID *int64
}

// modeNotAnswered is what a refresh says when the engine wrote it another way than asked.
const modeNotAnswered = "The engine did not refresh this datasource the way it was asked (an engine of an earlier version?): nothing was changed. Run the refresh again once every part of Tabularia is upgraded."

// appendOvertaken is what a refresh by append says when its datasource moved while it ran.
const appendOvertaken = "The datasource changed while it was being refreshed: nothing was added. Run the refresh again."

// appendOfNothing is what it says when the datasource was deleted while it ran.
const appendOfNothing = "The datasource was deleted while it was being refreshed."

// appendNotAnswered is what it says when the engine's answer is not an append's.
const appendNotAnswered = "The engine did not answer as an incremental refresh does: nothing was added. Engine and gateway must be of the same version."

// finalizeAppend is the swap of a refresh by append, its datasource locked (ds). With nothing
// added the datasource keeps its version, and only says it was refreshed. Otherwise it moves
// onto the new list of parts, if it still points at the version the rows were added to
// (the result's base_key); when it moved meanwhile the run fails and what it wrote is dropped.
func (q *request) finalizeAppend(tx pgx.Tx, run *runRow, ds *dsSnapshot, result pyjson.Object) error {
	undone := func(reason, said string) error {
		if err := q.dropRunOutput(tx, run, reason); err != nil {
			return err
		}
		if err := q.dropWritten(tx, run, result, reason); err != nil {
			return err
		}
		_, err := tx.Exec(q.ctx, `UPDATE runs SET status = 'FAILURE', rows_written = NULL, notes = NULL, error = $2 WHERE id = $1`, run.ID, said)
		return err
	}
	appended, answered := result.Value("appended").(bool)
	base, _ := result.Value("base_key").(string)
	mode := result.Value("mode")
	if (mode != "append" && mode != "delete_insert") || !answered || base == "" {
		return undone(fmt.Sprintf("refresh %d: the engine's answer is not an append's", run.ID), appendNotAnswered)
	}
	if runlaunch.Incremental(run.PublishMode) && mode != run.PublishMode {
		// an engine of the previous version appended what was to be deleted and inserted (its API
		// drops the field it does not know): the datasource would hold every changed row twice
		return undone(fmt.Sprintf("refresh %d: asked %s, the engine answered %v", run.ID, run.PublishMode, mode), modeNotAnswered)
	}
	now := jobs.Now()
	if !appended {
		// no new rows: nothing was written. The run's own key was never used: it names the
		// version the datasource is on, which is what a contract was judged on
		if _, err := tx.Exec(q.ctx, `UPDATE runs SET output_key = $2 WHERE id = $1`, run.ID, base); err != nil {
			return err
		}
		_, err := tx.Exec(q.ctx, `UPDATE datasources SET refreshed_at = $2, snapshot_run_id = $3 WHERE id = $1`, ds.ID, now, run.ID)
		return err
	}
	if ds.Key != base || ds.Bucket != run.OutputBucket {
		return undone(fmt.Sprintf("refresh %d: datasource %d moved while it ran", run.ID, ds.ID), appendOvertaken)
	}
	rows, err := intColumn(result.Value("rows"))
	if err != nil {
		return err
	}
	if _, err := tx.Exec(q.ctx, `UPDATE datasources SET key = $2, rows = $3, columns = $4, refreshed_at = $5, updated_at = $5,
		snapshot_run_id = $6 WHERE id = $1`, ds.ID, run.OutputKey, rows, pyDumps(pyjson.Or(result.Value("columns"), []any{})),
		now, run.ID); err != nil {
		return err
	}
	if mode == "delete_insert" {
		// the list before and each object a part was written again from, or that held only rows
		// of the keys that arrived: the new list names none of them (docs/specs/delete-insert.md)
		dropped, _ := result.Value("dropped").([]any)
		for _, k := range dropped {
			key, _ := k.(string)
			if key == "" || key == run.OutputKey {
				continue
			}
			if err := q.dropObject(tx, ds.Bucket, key, fmt.Sprintf("datasource %d: replaced by a delete and insert", ds.ID)); err != nil {
				return err
			}
		}
		return nil
	}
	if runlaunch.InParts(ds.Key) {
		// the list before: its parts are the new list's too, so it goes alone
		return q.dropObject(tx, ds.Bucket, ds.Key, fmt.Sprintf("datasource %d: list of parts replaced by an append", ds.ID))
	}
	return nil // one file until now: it is the first part of the new list
}

// finalizeIngest is _finalize_ingest: the snapshot's swap, its datasource locked.
func (q *request) finalizeIngest(tx pgx.Tx, run *runRow, result pyjson.Object) error {
	var ds *dsSnapshot
	if run.DatasourceID != nil {
		var x dsSnapshot
		err := tx.QueryRow(q.ctx, `SELECT id, bucket, key, kind, owner_id, snapshot_run_id FROM datasources WHERE id = $1 FOR UPDATE`,
			*run.DatasourceID).Scan(&x.ID, &x.Bucket, &x.Key, &x.Kind, &x.OwnerID, &x.SnapshotRunID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err == nil {
			ds = &x
		}
	}
	appends := runlaunch.InParts(run.OutputKey) // launched as a refresh by append
	// an append that adds nothing after all does not stay a success that «added N rows»
	lost := func(reason, said string) error {
		if err := q.dropRunOutput(tx, run, reason); err != nil || !appends {
			return err
		}
		_, err := tx.Exec(q.ctx, `UPDATE runs SET status = 'FAILURE', rows_written = NULL, notes = NULL, error = $2 WHERE id = $1`, run.ID, said)
		return err
	}
	if ds == nil {
		return lost("datasource gone during the refresh", appendOfNothing)
	}
	if ds.SnapshotRunID != nil && run.ID < *ds.SnapshotRunID {
		return lost(fmt.Sprintf("refresh %d overtaken by run %d", run.ID, *ds.SnapshotRunID), appendOvertaken)
	}
	if appends {
		return q.finalizeAppend(tx, run, ds, result)
	}
	bucket := pyjson.Or(result.Value("bucket"), run.OutputBucket)
	rows, err := intColumn(result.Value("rows_written"))
	if err != nil {
		return err
	}
	now := jobs.Now()
	if _, err := tx.Exec(q.ctx, `UPDATE datasources SET bucket = $2, key = $3, rows = $4, columns = $5, refreshed_at = $6,
		updated_at = $6, snapshot_run_id = $7 WHERE id = $1`, ds.ID, pyjson.Str(bucket), run.OutputKey, rows,
		pyDumps(pyjson.Or(result.Value("columns"), []any{})), now, run.ID); err != nil {
		return err
	}
	if ds.Key != "" && ds.Key != run.OutputKey {
		// replaced whole: a datasource that was in parts (a sync) leaves its list and every part
		return q.dropVersion(tx, ds.Bucket, ds.Key, fmt.Sprintf("snapshot of datasource %d replaced", ds.ID))
	}
	return nil
}

// compactionOvertaken is what a compaction's run says when its datasource moved while it ran.
const compactionOvertaken = "The datasource changed while it was being compacted: nothing was changed. Run the compaction again."

// compactionOfNothing is what it says when the datasource was deleted while it ran.
const compactionOfNothing = "The datasource was deleted while it was being compacted."

// maxDroppedObjects bounds what one compaction may queue for deletion: a manifest and the most
// parts a reader takes (the engine's READ_MAX_PARTS).
const maxDroppedObjects = 1025

// finalizeCompact moves a datasource kept in parts onto the one file its compaction wrote,
// the datasource locked, and queues the manifest and the parts for deletion after the grace
// period. The pointer moves only if the datasource still points at the version the
// compaction read (the run's input_key): otherwise the file is dropped and the run fails,
// and nothing is lost. A compaction changes no row, so the datasource's dates and the order
// of the refreshes (snapshot_run_id) are left as they are.
func (q *request) finalizeCompact(tx pgx.Tx, run *runRow, result pyjson.Object) error {
	if done, _ := result.Value("compacted").(bool); !done {
		return nil // one file already: the engine wrote nothing
	}
	var dsID int64
	var bucket, key string
	found := false
	if run.DatasourceID != nil {
		err := tx.QueryRow(q.ctx, `SELECT id, bucket, key FROM datasources WHERE id = $1 FOR UPDATE`, *run.DatasourceID).
			Scan(&dsID, &bucket, &key)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		found = err == nil
	}
	undone := func(reason, said string) error {
		if err := q.dropObject(tx, run.OutputBucket, run.OutputKey, reason); err != nil {
			return err
		}
		_, err := tx.Exec(q.ctx, `UPDATE runs SET status = 'FAILURE', rows_written = NULL, error = $2 WHERE id = $1`, run.ID, said)
		return err
	}
	if !found {
		return undone("datasource gone during the compaction", compactionOfNothing)
	}
	if key != run.InputKey || bucket != run.OutputBucket {
		return undone(fmt.Sprintf("compaction %d: datasource %d moved while it ran", run.ID, dsID), compactionOvertaken)
	}
	rows, err := intColumn(result.Value("rows_written"))
	if err != nil {
		return err
	}
	// neither date moves: the lists show `updated_at` as the day of the data of a datasource
	// a flow publishes, and a compaction brings no data
	if _, err := tx.Exec(q.ctx, `UPDATE datasources SET key = $2, rows = $3, columns = $4 WHERE id = $1`,
		dsID, run.OutputKey, rows, pyDumps(pyjson.Or(result.Value("columns"), []any{}))); err != nil {
		return err
	}
	// what the engine says is no longer needed: the manifest and its parts. Only objects of the
	// managed data folders, never the file just written; the manifest in any case.
	reason := fmt.Sprintf("datasource %d compacted", dsID)
	queued := map[string]bool{run.OutputKey: true}
	dropped, _ := result.Value("dropped").([]any)
	if len(dropped) > maxDroppedObjects {
		dropped = dropped[:maxDroppedObjects]
	}
	for _, v := range append([]any{key}, dropped...) {
		k, _ := v.(string)
		if k == "" || queued[k] || !(strings.HasPrefix(k, "datasets/") || strings.HasPrefix(k, "out/")) {
			continue
		}
		queued[k] = true
		// each object by its name, as the engine named them: the list too goes as an object
		if err := q.dropObject(tx, bucket, k, reason); err != nil {
			return err
		}
	}
	return nil
}

// publishDatasource is _publish_datasource: the datasource the run promised, created or
// overwritten.
func (q *request) publishDatasource(tx pgx.Tx, run *runRow, result pyjson.Object) error {
	columns := pyDumps(pyjson.Or(result.Value("columns"), []any{}))
	rows, err := intColumn(result.Value("rows_written"))
	if err != nil {
		return err
	}
	find := func(name string) (*dsSnapshot, error) {
		var x dsSnapshot
		// locked: the key read here is the one queued for deletion below, and a compaction
		// may be moving the datasource onto its file in this very moment
		err := tx.QueryRow(q.ctx, `SELECT id, bucket, key, kind, owner_id, snapshot_run_id FROM datasources
			WHERE project_id = $1 AND name = $2 ORDER BY id LIMIT 1 FOR UPDATE`, *run.PublishProjectID, name).
			Scan(&x.ID, &x.Bucket, &x.Key, &x.Kind, &x.OwnerID, &x.SnapshotRunID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return &x, err
	}
	if runlaunch.InParts(run.OutputKey) {
		published, ok := result.Value("publish").(pyjson.Object)
		if !ok {
			// an engine of the previous version wrote the output whole where the part goes, and
			// never touched the datasource: it must not be moved, nor its version dropped
			return q.publishUndone(tx, run, nil, fmt.Sprintf("publish %d: the engine did not publish into parts", run.ID), modeNotPublished)
		}
		return q.publishIntoParts(tx, run, published, find)
	}
	if run.PublishOverwrite {
		existing, err := find(*run.PublishName)
		if err != nil {
			return err
		}
		if existing != nil && existing.Kind == "flow" {
			if existing.SnapshotRunID != nil && run.ID < *existing.SnapshotRunID {
				return q.dropRunOutput(tx, run, fmt.Sprintf("publish %d overtaken by run %d", run.ID, *existing.SnapshotRunID))
			}
			owner := existing.OwnerID
			if owner == nil || *owner == 0 {
				owner = run.LaunchedBy
			}
			if _, err := tx.Exec(q.ctx, `UPDATE datasources SET bucket = $2, key = $3, rows = $4, columns = $5, sort_keys = $6,
				description = $7, flow_id = $8, owner_id = $9, snapshot_run_id = $10 WHERE id = $1`, existing.ID, run.OutputBucket,
				run.OutputKey, rows, columns, run.PublishSortKeys, run.PublishDescription, run.FlowID, owner, run.ID); err != nil {
				return err
			}
			if _, err := tx.Exec(q.ctx, `UPDATE runs SET datasource_id = $2 WHERE id = $1`, run.ID, existing.ID); err != nil {
				return err
			}
			if existing.Key != "" && existing.Key != run.OutputKey {
				return q.dropVersion(tx, existing.Bucket, existing.Key, fmt.Sprintf("datasource %d overwritten", existing.ID))
			}
			return nil
		}
	}
	suffix := fmt.Sprintf("%s (%s)", *run.PublishName, runes(run.TaskID, 8))
	first := *run.PublishName
	if taken, err := find(first); err != nil {
		return err
	} else if taken != nil {
		first = suffix
	}
	candidates := []string{first}
	if suffix != first {
		candidates = append(candidates, suffix)
	}
	for _, name := range candidates {
		var id int64
		err := pgx.BeginFunc(q.ctx, tx, func(sp pgx.Tx) error { // a savepoint: a clash undoes this attempt only
			now := jobs.Now()
			return sp.QueryRow(q.ctx, `INSERT INTO datasources (name, description, project_id, owner_id, bucket, key, rows, columns,
				sort_keys, column_descriptions, kind, flow_id, snapshot_run_id, created_at, updated_at)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, '{}', 'flow', $10, $11, $12, $12) RETURNING id`,
				name, run.PublishDescription, *run.PublishProjectID, run.LaunchedBy, run.OutputBucket, run.OutputKey, rows, columns,
				run.PublishSortKeys, run.FlowID, run.ID, now).Scan(&id)
		})
		if err != nil {
			var pe interface{ SQLState() string }
			if errors.As(err, &pe) && strings.HasPrefix(pe.SQLState(), "23") { // IntegrityError
				continue
			}
			return err
		}
		_, err = tx.Exec(q.ctx, `UPDATE runs SET datasource_id = $2 WHERE id = $1`, run.ID, id)
		return err
	}
	q.d.Log.Error("run: datasource not published (repeated conflicts or project deleted)", "run", run.ID)
	return q.dropRunOutput(tx, run, fmt.Sprintf("publishing of run %d failed", run.ID))
}

// publishOvertaken is what a flow's Output by append or delete and insert says when its
// datasource moved while the run wrote into it.
const publishOvertaken = "The datasource changed while this run was writing into it: nothing was published. Run the flow again."

// publishIntoParts is the close of an Output that appended or deleted and inserted into its
// datasource (docs/specs/delete-insert.md, `flow-output-modes`): the datasource moves onto the
// version the run wrote only if it still points at the one the run read (base_key); otherwise
// the run fails and what it wrote is dropped. An output of no rows changes nothing.
// dropWritten queues what the engine says it wrote for a version that is not taken: the parts a
// delete and insert wrote again, beside the run's list and part (dropRunOutput drops those).
func (q *request) dropWritten(tx pgx.Tx, run *runRow, answer pyjson.Object, reason string) error {
	if answer == nil {
		return nil
	}
	written, _ := answer.Value("written").([]any)
	for _, k := range written {
		key, _ := k.(string)
		if key == "" || key == run.OutputKey || key == runlaunch.PartKeyOf(run.OutputKey) {
			continue
		}
		if err := q.dropObject(tx, run.OutputBucket, key, reason); err != nil {
			return err
		}
	}
	return nil
}

// modeNotPublished is what a flow's run into parts says when the engine did not publish it so.
const modeNotPublished = "The engine did not add this output to its datasource (an engine of an earlier version?): nothing was published. Run the flow again once every part of Tabularia is upgraded."

// publishUndone fails a flow's run into parts and drops what it wrote: its list, its part and,
// when the version was compacted, its file. The datasource is not touched.
func (q *request) publishUndone(tx pgx.Tx, run *runRow, published pyjson.Object, reason, said string) error {
	if err := q.dropRunOutput(tx, run, reason); err != nil {
		return err
	}
	if err := q.dropWritten(tx, run, published, reason); err != nil {
		return err
	}
	if key, _ := published.Value("key").(string); published != nil && published.Value("compacted") == true && key != "" {
		if err := q.dropObject(tx, run.OutputBucket, key, reason); err != nil {
			return err
		}
	}
	_, err := tx.Exec(q.ctx, `UPDATE runs SET status = 'FAILURE', rows_written = NULL, notes = NULL, error = $2 WHERE id = $1`, run.ID, said)
	return err
}

func (q *request) publishIntoParts(tx pgx.Tx, run *runRow, published pyjson.Object, find func(string) (*dsSnapshot, error)) error {
	undone := func(reason string) error {
		return q.publishUndone(tx, run, published, reason, publishOvertaken)
	}
	existing, err := find(*run.PublishName)
	if err != nil {
		return err
	}
	base, _ := published.Value("base_key").(string)
	if existing == nil || existing.Kind != "flow" || existing.Key != base || existing.Bucket != run.OutputBucket {
		return undone(fmt.Sprintf("publish %d: its datasource moved while it ran", run.ID))
	}
	owner := existing.OwnerID
	if owner == nil || *owner == 0 {
		owner = run.LaunchedBy
	}
	if _, err := tx.Exec(q.ctx, `UPDATE runs SET datasource_id = $2 WHERE id = $1`, run.ID, existing.ID); err != nil {
		return err
	}
	if published.Value("appended") != true {
		// no rows: the datasource keeps its version; the run's part (never listed) goes
		if _, err := tx.Exec(q.ctx, `UPDATE datasources SET sort_keys = $2, description = $3, flow_id = $4, owner_id = $5,
			snapshot_run_id = $6 WHERE id = $1`, existing.ID, run.PublishSortKeys, run.PublishDescription, run.FlowID, owner, run.ID); err != nil {
			return err
		}
		return q.dropRunOutput(tx, run, fmt.Sprintf("publish %d added no rows", run.ID))
	}
	key, _ := published.Value("key").(string)
	rows, err := intColumn(published.Value("rows"))
	if err != nil {
		return err
	}
	if _, err := tx.Exec(q.ctx, `UPDATE datasources SET key = $2, rows = $3, columns = $4, sort_keys = $5, description = $6,
		flow_id = $7, owner_id = $8, snapshot_run_id = $9 WHERE id = $1`, existing.ID, key, rows,
		pyDumps(pyjson.Or(published.Value("columns"), []any{})), run.PublishSortKeys, run.PublishDescription, run.FlowID, owner,
		run.ID); err != nil {
		return err
	}
	// what nobody needs now: the list before, the parts written again or emptied, and, when the
	// version was compacted, the new list and its parts too
	dropped, _ := published.Value("dropped").([]any)
	for _, k := range dropped {
		if k, _ := k.(string); k != "" && k != key {
			if err := q.dropObject(tx, run.OutputBucket, k, fmt.Sprintf("datasource %d: replaced by publish %d", existing.ID, run.ID)); err != nil {
				return err
			}
		}
	}
	return nil
}

// runEvent is webhooks.run_event.
func runEvent(run *runRow) string {
	outcome := map[string]string{"SUCCESS": "succeeded", "FAILURE": "failed"}[run.Status]
	if outcome == "" || run.FlowGroupID != nil || run.SavedScriptID != nil {
		return ""
	}
	if run.Kind == "orchestration" || (run.Kind == "flow" && run.ParentRunID == nil) {
		return "flow.run." + outcome
	}
	if run.Kind == "ingest" {
		return "datasource.refresh." + outcome
	}
	return ""
}

// webhookISO is webhooks._iso.
func webhookISO(t *time.Time) any {
	if t == nil {
		return nil
	}
	return strings.Replace(pyjson.Isoformat(*t), "+00:00", "Z", 1)
}

// enqueueWebhooks is webhooks.enqueue_for_run: the deliveries born in the transaction that
// closes the run. A fault is logged, never returned.
func (q *request) enqueueWebhooks(tx pgx.Tx, run *runRow) error {
	event := runEvent(run)
	if event == "" {
		return nil
	}
	type hook struct {
		id      int64
		project *int64
	}
	rows, err := q.d.DB.Query(q.ctx, `SELECT id, events, project_id FROM webhooks WHERE active`)
	if err != nil {
		q.d.Log.Error("webhook: deliveries not prepared", "run", run.ID, "err", err)
		return nil
	}
	var subscribed []hook
	for rows.Next() {
		var h hook
		var events string
		if err := rows.Scan(&h.id, &events, &h.project); err != nil {
			rows.Close()
			return nil
		}
		if events == "" {
			events = "[]"
		}
		if v, err := pyjson.Loads(events); err == nil {
			list, _ := v.([]any)
			for _, e := range list {
				if e == event {
					subscribed = append(subscribed, h)
					break
				}
			}
		}
	}
	rows.Close()
	if len(subscribed) == 0 {
		return nil
	}
	var duration any
	if run.FinishedAt != nil {
		duration = pyRound(float64(run.FinishedAt.Sub(run.StartedAt).Microseconds())/1e6, 1)
	}
	var errText any
	if run.Error != nil && *run.Error != "" {
		errText = runes(*run.Error, webhookPayloadMaxErrorLn)
	}
	data := pyjson.Object{{Key: "run", Value: pyjson.Object{{Key: "id", Value: run.ID}, {Key: "kind", Value: run.Kind},
		{Key: "status", Value: run.Status}, {Key: "trigger", Value: run.TriggerType}, {Key: "started_at", Value: webhookISO(&run.StartedAt)},
		{Key: "finished_at", Value: webhookISO(run.FinishedAt)}, {Key: "duration_seconds", Value: duration},
		{Key: "rows_written", Value: optInt64(run.RowsWritten)}, {Key: "error", Value: errText}}}}
	var folder *int64
	read := func(sql string, id int64) (string, int64, bool) {
		var name string
		var project int64
		err := q.d.DB.QueryRow(q.ctx, sql, id).Scan(&name, &project)
		return name, project, err == nil
	}
	if run.FlowID != nil && run.Kind != "ingest" {
		if name, project, ok := read(`SELECT name, project_id FROM flows WHERE id = $1`, *run.FlowID); ok {
			data = data.Set("flow", pyjson.Object{{Key: "id", Value: *run.FlowID}, {Key: "name", Value: name}})
			folder = &project
		}
	}
	if run.Kind == "ingest" && run.DatasourceID != nil {
		if name, project, ok := read(`SELECT name, project_id FROM datasources WHERE id = $1`, *run.DatasourceID); ok {
			data = data.Set("datasource", pyjson.Object{{Key: "id", Value: *run.DatasourceID}, {Key: "name", Value: name}})
			folder = &project
		}
	}
	if folder != nil {
		var name any
		var n string
		if err := q.d.DB.QueryRow(q.ctx, `SELECT name FROM projects WHERE id = $1`, *folder).Scan(&n); err == nil {
			name = n
		}
		data = data.Set("folder", pyjson.Object{{Key: "id", Value: *folder}, {Key: "name", Value: name}})
	}
	parents, err := perm.For(q.d.DB, &q.p.User).Parents(q.ctx)
	if err != nil {
		return nil
	}
	at := jobs.Now()
	for _, h := range subscribed {
		in := h.project == nil
		if !in && folder != nil {
			for _, a := range perm.Ancestors(parents, *folder) {
				in = in || a == *h.project
			}
		}
		if !in {
			continue
		}
		body, _ := pyjson.Dumps(pyjson.Object{{Key: "id", Value: newUUID()}, {Key: "event", Value: event},
			{Key: "created_at", Value: webhookISO(&at)}, {Key: "data", Value: data}}, pyjson.Options{Compact: true})
		if _, err := tx.Exec(q.ctx, `INSERT INTO webhook_deliveries (webhook_id, event, payload, status, attempts, next_attempt_at, created_at)
			VALUES ($1, $2, $3, 'pending', 0, $4, $4)`, h.id, event, body, at); err != nil {
			return err
		}
	}
	return nil
}

func optInt64(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}

// newUUID is str(uuid.uuid4()).
func newUUID() string {
	h := newHex()
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// runProgressModel is RunProgress, to validate what the engine says as pydantic does.
var runProgressModel = pyd.NewModel("RunProgress",
	pyd.F("phase", pyd.Str()), pyd.F("seconds", pyd.Int()),
	pyd.F("rows", pyd.Optional(pyd.Int())).Default(nil), pyd.F("file", pyd.Optional(pyd.Int())).Default(nil),
	pyd.F("files", pyd.Optional(pyd.Int())).Default(nil), pyd.F("call", pyd.Optional(pyd.Int())).Default(nil),
	pyd.F("calls", pyd.Optional(pyd.Int())).Default(nil), pyd.F("pages", pyd.Optional(pyd.Int())).Default(nil),
)

// runOut is run_out: a run not finished carries its progress.
func runOut(run *runRow, progress progressOf) RunOut {
	out := run.out()
	if terminal[run.Status] {
		return out
	}
	phase := pyd.NewObject()
	if run.Status == "PENDING" {
		phase.Set("phase", "queued")
		phase.Set("seconds", int64(ageSeconds(run.StartedAt)))
	} else {
		from := progress[run.ID]
		for _, k := range []string{"phase", "rows", "file", "files", "call", "calls", "pages"} {
			if v, ok := from.Get(k); ok {
				phase.Set(k, toPyd(v))
			}
		}
		if _, ok := phase.Get("phase"); !ok {
			phase.Set("phase", "running")
		}
		started := run.StartedAt
		if run.EngineStartedAt != nil {
			started = *run.EngineStartedAt
		}
		phase.Set("seconds", int64(ageSeconds(started)))
	}
	v, errs := runProgressModel.Type().Validate(phase)
	if len(errs) > 0 {
		return out // an engine that sends something else: shown without progress
	}
	mv := v.(*pyd.ModelValue)
	p := &runProgress{Phase: mv.Get("phase").(string), Seconds: mv.Get("seconds").(int64)}
	for k, dst := range map[string]**int64{"rows": &p.Rows, "file": &p.File, "files": &p.Files, "call": &p.Call, "calls": &p.Calls, "pages": &p.Pages} {
		if n, ok := mv.Get(k).(int64); ok {
			*dst = &n
		}
	}
	out.Progress = p
	return out
}

// getRun is GET /runs/{run_id} (get_run): read with the rights of the object it belongs to,
// then reconciled.
func (d *Deps) getRun(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	ids, ok := pathInts(w, r, "run_id")
	if !ok {
		return
	}
	q := d.req(w, r, p)
	run, err := q.readRun(ids[0])
	if err != nil {
		q.fail(err)
		return
	}
	notFound := func() { q.refuse(http.StatusNotFound, "Run not found") }
	if run == nil {
		notFound()
		return
	}
	adminOrLauncher := func() (bool, error) {
		admin, err := q.c.IsAdmin(q.ctx)
		return admin || (run.LaunchedBy != nil && *run.LaunchedBy == p.User.ID), err
	}
	projectOf := func(sql string, id int64) (*int64, error) {
		var pid int64
		err := d.DB.QueryRow(q.ctx, sql, id).Scan(&pid)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return &pid, err
	}
	switch {
	case run.Kind == "ingest" || run.Kind == "compact":
		var pid *int64
		if run.DatasourceID != nil {
			if pid, err = projectOf(`SELECT project_id FROM datasources WHERE id = $1`, *run.DatasourceID); err != nil {
				q.fail(err)
				return
			}
		}
		if pid != nil {
			if !q.ensure(*pid, perm.View) {
				return
			}
		} else if ok, err := adminOrLauncher(); err != nil || !ok {
			if err != nil {
				q.fail(err)
			} else {
				notFound()
			}
			return
		}
	case run.FlowGroupID != nil:
		pid, err := projectOf(`SELECT project_id FROM flow_groups WHERE id = $1`, *run.FlowGroupID)
		if err != nil {
			q.fail(err)
			return
		}
		if pid == nil {
			notFound()
			return
		}
		if !q.ensure(*pid, perm.View) {
			return
		}
	case run.SavedScriptID != nil || (run.Kind == "script" && run.FlowID == nil):
		var s *flowaccess.SavedScript
		if run.SavedScriptID != nil {
			if s, err = q.acc.SavedScriptByID(q.ctx, *run.SavedScriptID); err != nil {
				q.fail(err)
				return
			}
		}
		if s == nil {
			if ok, err := adminOrLauncher(); err != nil || !ok {
				if err != nil {
					q.fail(err)
				} else {
					notFound()
				}
				return
			}
		} else if see, err := q.acc.CanSeeScript(q.ctx, s); err != nil || !see {
			if err != nil {
				q.fail(err)
			} else {
				notFound()
			}
			return
		}
	case run.Kind == "sql":
		var pid *int64
		if run.SQLScriptID != nil {
			if pid, err = projectOf(`SELECT project_id FROM sql_scripts WHERE id = $1`, *run.SQLScriptID); err != nil {
				q.fail(err)
				return
			}
		}
		if pid == nil {
			if ok, err := adminOrLauncher(); err != nil || !ok {
				if err != nil {
					q.fail(err)
				} else {
					notFound()
				}
				return
			}
		} else if see, err := q.c.Has(q.ctx, *pid, perm.View); err != nil || !see {
			if err != nil {
				q.fail(err)
			} else {
				notFound()
			}
			return
		}
	case run.Kind == "semantic":
		var pid *int64
		if run.SemanticModelID != nil {
			if pid, err = projectOf(`SELECT project_id FROM semantic_models WHERE id = $1`, *run.SemanticModelID); err != nil {
				q.fail(err)
				return
			}
		}
		if pid == nil {
			if ok, err := adminOrLauncher(); err != nil || !ok {
				if err != nil {
					q.fail(err)
				} else {
					notFound()
				}
				return
			}
		} else if see, err := q.c.Has(q.ctx, *pid, perm.View); err != nil || !see {
			if err != nil {
				q.fail(err)
			} else {
				notFound()
			}
			return
		}
	case run.FlowID == nil && run.ParentRunID != nil:
		var pid *int64
		if parent, err := q.readRun(*run.ParentRunID); err != nil {
			q.fail(err)
			return
		} else if parent != nil && parent.FlowGroupID != nil {
			if pid, err = projectOf(`SELECT project_id FROM flow_groups WHERE id = $1`, *parent.FlowGroupID); err != nil {
				q.fail(err)
				return
			}
		}
		if pid == nil {
			if ok, err := adminOrLauncher(); err != nil || !ok {
				if err != nil {
					q.fail(err)
				} else {
					notFound()
				}
				return
			}
		} else if !q.ensure(*pid, perm.View) {
			return
		}
	default:
		var fid int64
		if run.FlowID != nil {
			fid = *run.FlowID
		}
		f := q.flow(fid)
		if f == nil || !q.ensure(f.ProjectID, perm.View) {
			return
		}
		if run.Kind == "script" || run.Kind == "container" {
			if why, err := q.acc.Blocked(q.ctx, f.Definition); err != nil || why != "" {
				if err != nil {
					q.fail(err)
				} else {
					notFound()
				}
				return
			}
		}
	}
	progress := progressOf{}
	if run, err = q.reconcile(run, progress); err != nil {
		q.fail(err)
		return
	}
	seen, err := q.semanticRunSeen(run, semanticRunsHidden{})
	if err != nil {
		q.fail(err)
		return
	}
	out := runOut(seen, progress)
	if seen != run && out.Progress != nil {
		out.Progress.Rows = nil
	}
	server.JSON(w, http.StatusOK, out)
}

// listRuns is GET /flows/{flow_id}/runs: the flow's last 50 runs, each reconciled.
func (d *Deps) listRuns(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	ids, ok := pathInts(w, r, "flow_id")
	if !ok {
		return
	}
	q := d.req(w, r, p)
	f := q.flow(ids[0])
	if f == nil || !q.ensure(f.ProjectID, perm.View) {
		return
	}
	rows, err := d.DB.Query(q.ctx, `SELECT `+runColumns+` FROM runs r WHERE r.flow_id = $1 ORDER BY r.started_at DESC LIMIT 50`, f.ID)
	if err != nil {
		q.fail(err)
		return
	}
	var runs []*runRow
	for rows.Next() {
		var x runRow
		if err := rows.Scan(x.dest()...); err != nil {
			rows.Close()
			q.fail(err)
			return
		}
		runs = append(runs, &x)
	}
	rows.Close()
	progress := progressOf{}
	out := []RunOut{}
	for _, run := range runs {
		x, err := q.reconcile(run, progress)
		if err != nil {
			q.fail(err)
			return
		}
		out = append(out, runOut(x, progress))
	}
	server.JSON(w, http.StatusOK, out)
}

// recordMaterialized is what a run of a semantic model leaves on the model once its datasource is published: the
// datasource it wrote (docs/specs/semantic-models.md, «Materializing»). Any other run does nothing.
func (q *request) recordMaterialized(tx pgx.Tx, run *runRow) error {
	if run.Kind != "semantic" || run.SemanticModelID == nil {
		return nil
	}
	var ds *int64
	if err := tx.QueryRow(q.ctx, `SELECT datasource_id FROM runs WHERE id = $1`, run.ID).Scan(&ds); err != nil {
		return err
	}
	if ds == nil {
		return nil // overtaken by a newer run: that one tells the model
	}
	return semanticmodels.SetMaterialized(q.ctx, tx, *run.SemanticModelID, *ds)
}
