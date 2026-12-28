package api

// The semantic models, piece 6 (docs/specs/semantic-models.md, «Materializing» and «Materializing
// (piece 6): what the gateway decided»): a model whose published version is `materialized` writes
// its wide table (the facts' rows with every attribute, at the facts' grain) as a datasource of a
// folder. A run is the SQL scripts' own (`/tasks/transform-data`, the same reconcile that publishes
// the datasource), launched by a button, by the model's schedule, or by a cell of a flow group. A
// route of the Go gateway only.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/audit"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/engine"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/enginepolicy"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/jobs"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/reports"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/runlaunch"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/semanticmodels"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/server"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/sqlscripts"
)

func init() {
	register("semantic_models_run", func(d *Deps) []server.Route {
		route := func(method, pattern string, h func(*Deps, http.ResponseWriter, *http.Request, *auth.Principal)) server.Route {
			return server.Route{Method: method, Pattern: pattern, Handler: server.Authed(d.Auth, pattern,
				func(w http.ResponseWriter, r *http.Request, p *auth.Principal) { h(d, w, r, p) })}
		}
		return []server.Route{
			route(http.MethodPost, "/semantic-models/{model_id}/run", runSemanticModel),
			route(http.MethodGet, "/semantic-models/{model_id}/runs", listSemanticModelRuns),
			route(http.MethodPut, "/semantic-models/{model_id}/schedule", setSemanticModelSchedule),
		}
	})
}

// What a person reads when a model cannot write its table.
const (
	// SemanticAlreadyRunning is what a second run of a model is refused with.
	semanticAlreadyRunning = "The model is already writing its table: it can write again once it has finished"
	smRunLiveVersion       = "The published version of the semantic model «%s» is not materialized: publish a materialized version to write its table"
	smRunNotPublished      = "The semantic model «%s» is not published yet: publish it before it writes its table"
	smRunUnreadable        = "The published version of the semantic model «%s» cannot be read any more: publish it again"
	smRunWarningsKept      = 50
)

// semanticRunPlan is what a model's run writes, once everything that does not need the engine is allowed.
type semanticRunPlan struct {
	m       *semanticmodels.Model
	version *semanticmodels.Version
	def     *semanticmodels.Definition
	output  pyjson.Object
	target  *sqlscripts.Datasource
}

func smRefusal(status int, format string, args ...any) *auth.Refusal {
	return &auth.Refusal{Status: status, Detail: fmt.Sprintf(format, args...)}
}

// semanticRunnable is everything a run is checked for before the engine is asked: the person sees the model
// and has RUN on its folder, a version is published and is materialized, and the person may write the
// output (the folder exists and they have EDIT on it; the name is not taken by something that is not a
// written table). A refusal says which.
func (d *Deps) semanticRunnable(ctx context.Context, c *perm.Checker, user *auth.User, m *semanticmodels.Model) (*semanticRunPlan, *auth.Refusal, error) {
	if see, err := semanticmodels.CanSee(ctx, c, m); err != nil {
		return nil, nil, err
	} else if !see {
		return nil, smRefusal(http.StatusNotFound, "%s can no longer see the semantic model «%s»", user.Email, m.Name), nil
	}
	if ok, err := c.Has(ctx, m.ProjectID, perm.Run); err != nil {
		return nil, nil, err
	} else if !ok {
		return nil, smRefusal(http.StatusForbidden, "RUN missing on the folder of the semantic model «%s»", m.Name), nil
	}
	if m.PublishedVersion == nil {
		return nil, smRefusal(http.StatusConflict, smRunNotPublished, m.Name), nil
	}
	v, err := semanticmodels.GetVersion(ctx, d.DB, m.ID, *m.PublishedVersion)
	if err != nil {
		return nil, nil, err
	}
	if v == nil {
		return nil, smRefusal(http.StatusUnprocessableEntity, smRunUnreadable, m.Name), nil
	}
	def, problems := semanticmodels.Check([]byte(v.Content), true)
	if len(problems) > 0 {
		return nil, smRefusal(http.StatusUnprocessableEntity, smRunUnreadable, m.Name), nil
	}
	if def.Mode != semanticmodels.ModeMaterialized || def.Materialized == nil {
		return nil, smRefusal(http.StatusUnprocessableEntity, smRunLiveVersion, m.Name), nil
	}
	output := pyjson.Object{{Key: "name", Value: def.Materialized.Name}, {Key: "project_id", Value: def.Materialized.ProjectID}}
	var one int
	err = d.DB.QueryRow(ctx, `SELECT 1 FROM projects WHERE id = $1`, def.Materialized.ProjectID).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, smRefusal(http.StatusNotFound, "The folder of the semantic model's table no longer exists: choose another"), nil
	}
	if err != nil {
		return nil, nil, err
	}
	if ok, err := c.Has(ctx, def.Materialized.ProjectID, perm.Edit); err != nil {
		return nil, nil, err
	} else if !ok {
		return nil, smRefusal(http.StatusForbidden, "%s cannot write in the folder of the semantic model's table «%s»", user.Email,
			def.Materialized.Name), nil
	}
	target, err := sqlscripts.TargetOf(ctx, d.DB, output)
	if err != nil {
		return nil, nil, err
	}
	if target != nil && target.Kind != "flow" {
		return nil, smRefusal(http.StatusConflict, "«%s» is a datasource of kind «%s»: the model cannot overwrite it, choose another name",
			def.Materialized.Name, target.Kind), nil
	}
	return &semanticRunPlan{m: m, version: v, def: def, output: output, target: target}, nil, nil
}

// semanticRunGaps is what `user` lacks to write the model's table, in words (for a schedule and for a cell of a group).
func (d *Deps) semanticRunGaps(ctx context.Context, user *auth.User, m *semanticmodels.Model) ([]string, error) {
	_, ref, err := d.semanticRunnable(ctx, perm.For(d.DB, user), user, m)
	if err != nil || ref == nil {
		return nil, err
	}
	return []string{ref.Detail}, nil
}

// ── who would read the table ──────────────────────────────────────────────────

// semanticReadersMessage says who would see too much, a handful of them by name.
func semanticReadersMessage(folder string, lacking []struct {
	Login string   `json:"login"`
	Rules []string `json:"rules"`
}, count int) string {
	var named []string
	for i, l := range lacking {
		if i == 5 {
			break
		}
		named = append(named, fmt.Sprintf("%s (%s)", l.Login, strings.Join(l.Rules, ", ")))
	}
	text := strings.Join(named, "; ")
	if more := count - len(named); more > 0 {
		text += fmt.Sprintf(" and %d more", more)
	}
	return fmt.Sprintf("The table would be written in %s, whose readers read it directly, without the model's row rules, "+
		"and these would see rows the rules hide from them: %s. Give them «*» in the permissions of every rule, or write the table in a folder they cannot read", folder, text)
}

// semanticReadersCheck is the folder check of a model with row rules (spec «Row rules»): the table is written only
// where every person who may read the folder (administrators too) has «*» on every rule. `c` is the authority the
// permissions datasources were resolved with. A non-empty text is the reason it is refused; the error is the engine's.
// `named` says the reason may name who lacks the star: only to the person who asked for the write (they read the
// permissions); a reason kept in a run of the schedule or of a group is read by whoever sees the model, and says how
// many, not who.
func (d *Deps) semanticReadersCheck(ctx context.Context, c *perm.Checker, content string, def *semanticmodels.Definition,
	res *semanticmodels.Resolved, folder int64, engineName, slot string, named bool) (string, error) {
	if len(def.RowRules) == 0 {
		return "", nil
	}
	readers, tooMany, err := semanticmodels.Readers(ctx, c, d.DB, folder)
	if err != nil {
		return "", err
	}
	var name string
	if err := d.DB.QueryRow(ctx, `SELECT name FROM projects WHERE id = $1`, folder).Scan(&name); err != nil {
		return "", err
	}
	where := fmt.Sprintf("the folder «%s»", name)
	if tooMany {
		return fmt.Sprintf("The folder «%s» has too many readers (over %d) to be sure each of them sees every row: write the table in another", name,
			semanticmodels.MaxReaders), nil
	}
	out, err := d.semanticReadersAsk(ctx, content, res, readers, engineName, slot)
	if err != nil {
		return "", err
	}
	if out.Count == 0 {
		return "", nil
	}
	if !named {
		return fmt.Sprintf("The table would be written in %s, whose readers read it directly, without the model's row rules, "+
			"and %d of them would see rows the rules hide from them: give them «*» in the permissions of every rule, or write the table "+
			"in a folder they cannot read", where, out.Count), nil
	}
	return semanticReadersMessage(where, out.Lacking, out.Count), nil
}

// semanticReadersAnswer is what the engine says of the people it was asked about: how many lack «*» in the permissions
// of a rule, and the first of them with the rules.
type semanticReadersAnswer struct {
	Count   int `json:"lacking_count"`
	Lacking []struct {
		Login string   `json:"login"`
		Rules []string `json:"rules"`
	} `json:"lacking"`
}

// semanticReadersAsk asks the engine which of `readers` lack «*» in the permissions of a rule of the model.
func (d *Deps) semanticReadersAsk(ctx context.Context, content string, res *semanticmodels.Resolved, readers []semanticmodels.Reader,
	engineName, slot string) (*semanticReadersAnswer, error) {
	_, perms := semanticTables(res)
	raw, err := d.semanticEngineCall(ctx, "/semantic/readers", map[string]any{"model": json.RawMessage(content), "permissions": perms,
		"readers": readers, "engine": engineName, "slot": slot}, false)
	if err != nil {
		return nil, err
	}
	var out semanticReadersAnswer
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("the engine's readers: %w: %.200s", err, raw)
	}
	return &out, nil
}

// ── the run ───────────────────────────────────────────────────────────────────

// semanticLaunch writes the published version's wide table into its datasource, with `user`'s
// authority; the run recorded and audited (`withRequest`: the audit row carries the request's
// address). The error is a refusal (*auth.Refusal, *semanticRefusal, *reports.Refusal), the engine
// down (*runlaunch.EngineDown) or a failure.
func (d *Deps) semanticLaunch(ctx context.Context, user *auth.User, model *semanticmodels.Model, trigger string, parent *int64,
	withRequest bool) (int64, error) {
	// a preview: with it off no run starts, whatever the way here (a flow group's cell, its schedule, a webhook, a token)
	if !d.semanticPreviewOn() {
		return 0, smRefusal(http.StatusNotFound, "%s", semanticPreviewOffText)
	}
	c := perm.For(d.DB, user)
	m, err := semanticmodels.Get(ctx, d.DB, model.ID)
	if err != nil {
		return 0, err
	}
	if m == nil {
		return 0, smRefusal(http.StatusNotFound, "The semantic model «%s» no longer exists", model.Name)
	}
	plan, ref, err := d.semanticRunnable(ctx, c, user, m)
	if err != nil {
		return 0, err
	}
	if ref != nil {
		return 0, ref
	}
	// one run at a time: said before the scan of the keys, and again under the lock
	if live, err := semanticmodels.LiveRun(ctx, d.DB, m.ID); err != nil {
		return 0, err
	} else if live {
		return 0, smRefusal(http.StatusConflict, "%s", semanticAlreadyRunning)
	}
	content, def, version := plan.version.Content, plan.def, plan.version.Version
	// every table is read with the rights of whoever launches the run
	res, gaps, err := semanticmodels.Resolve(ctx, c, d.DB, def)
	if err != nil {
		return 0, err
	}
	if len(gaps) > 0 {
		why := fmt.Sprintf("The semantic model «%s» reads a datasource that %s cannot read", m.Name, user.Email)
		for _, g := range gaps {
			if g.NoData {
				// named to the person who launched it, who reads it; not in a run that whoever sees the model reads
				what := "a datasource"
				if withRequest {
					what = fmt.Sprintf("the datasource «%s»", g.Name)
				}
				why = fmt.Sprintf("The semantic model «%s» reads %s, which has no data yet", m.Name, what)
				break
			}
		}
		return 0, smRefusal(http.StatusUnprocessableEntity, "%s", why)
	}
	// the table is written over a datasource of that name: never over one the model reads (its facts, a dimension, the
	// permissions of a rule), which the next run, and every question, would read as the wide table
	if plan.target != nil {
		for _, s := range res.Sources {
			if s.ID == plan.target.ID {
				return 0, smRefusal(http.StatusConflict, "«%s» is a table the semantic model «%s» reads: it cannot be written over, choose another name",
					plan.target.Name, m.Name)
			}
		}
	}
	engineName, err := d.semanticEngineName(ctx, c, def)
	if err != nil {
		return 0, err
	}
	// the table is written only where everybody who reads it sees every row
	if why, err := d.semanticReadersCheck(ctx, c, content, def, res, def.Materialized.ProjectID, engineName,
		fmt.Sprintf("u%d:semd:%d", user.ID, m.ID), withRequest); err != nil {
		return 0, err
	} else if why != "" {
		return 0, smRefusal(http.StatusUnprocessableEntity, "%s", why)
	}
	// the keys of the dimensions, of the version that is written: a key that repeats is a warning
	checked, err := d.semanticRunCheck(ctx, c, content, def, res, true, fmt.Sprintf("u%d:semr:%d", user.ID, m.ID))
	if err != nil {
		return 0, err
	}
	if len(checked.Problems) > 0 {
		return 0, smRefusal(http.StatusUnprocessableEntity, "The published version of the semantic model «%s» has errors (%s): publish it again",
			m.Name, checked.Problems[0].Message)
	}
	if checked.Keys != nil {
		if _, _, err := d.semanticStore().SaveCheck(ctx, m.ID, semanticmodels.NewCheck(time.Now(), &version, content, checked.Keys, checked.Warnings)); err != nil {
			return 0, err
		}
	}
	// the wide table as a chain of operations
	tables, _ := semanticTables(res)
	raw, err := d.semanticEngineCall(ctx, "/semantic/compile", map[string]any{"model": json.RawMessage(content), "tables": tables,
		"engine": engineName, "slot": fmt.Sprintf("u%d:semf:%d", user.ID, m.ID), "form": "flatten"}, false)
	if err != nil {
		return 0, err
	}
	var compiled struct {
		Empty bool `json:"empty"`
		Plan  struct {
			Bucket     string          `json:"bucket"`
			InputKey   string          `json:"input_key"`
			Operations json.RawMessage `json:"operations"`
			// the wide table's sort order and indexes, worked out by the engine (it has the columns): the gateway
			// does not read them, it hands them back to the task that writes the table
			Layout json.RawMessage `json:"layout"`
		} `json:"plan"`
	}
	if err := json.Unmarshal(raw, &compiled); err != nil || compiled.Empty || compiled.Plan.Bucket == "" || len(compiled.Plan.Operations) == 0 {
		return 0, fmt.Errorf("the engine's compilation of the wide table: %v: %.200s", err, raw)
	}
	// the chain as a value: pyjson writes a json.RawMessage as a string, which the engine refuses
	operations, err := pyjson.Loads(string(compiled.Plan.Operations))
	if err != nil {
		return 0, fmt.Errorf("the engine's compilation of the wide table: %v", err)
	}
	var targetID *int64
	if plan.target != nil {
		targetID = &plan.target.ID
	}
	contract, err := runlaunch.ContractPayload(ctx, d.DB, targetID)
	if err != nil {
		return 0, err
	}
	outputKey := runlaunch.SnapshotKey(targetID)
	// the aggregates, written by the same task as side files, each worked out from the wide table the task has just written
	side, written, err := d.semanticAggregateChains(ctx, def, content, tables, engineName, user.ID, m.ID, compiled.Plan.Bucket, outputKey)
	if err != nil {
		return 0, err
	}
	// and those the run chooses by itself, when the model asks for them: only then, so that a worker not yet upgraded
	// does not refuse the others' runs for an argument it does not know
	var auto any
	if def.AutoAggregates {
		spec, places, err := d.semanticAutoAggregates(ctx, content, tables, m.ID)
		if err != nil {
			return 0, err
		}
		auto, written = spec, append(written, places...)
	}
	project, _ := sqlscripts.OutputProject(plan.output)
	body := pyjson.Object{{Key: "bucket", Value: compiled.Plan.Bucket}, {Key: "input_key", Value: compiled.Plan.InputKey},
		{Key: "operations", Value: operations}, {Key: "output_key", Value: outputKey},
		{Key: "engine", Value: engineName}}
	if contract != nil {
		body = append(body, pyjson.KV{Key: "contract", Value: contract})
	}
	if len(side) > 0 {
		body = append(body, pyjson.KV{Key: "side_outputs", Value: side})
	}
	if auto != nil {
		body = append(body, pyjson.KV{Key: "auto_aggregates", Value: auto})
	}
	// The layout the engine worked out for the table is kept in the run's record: a question over the table is given
	// it back and uses it as it is, not worked out again from the columns it reads back (which may differ).
	var layout any
	if text := strings.TrimSpace(string(compiled.Plan.Layout)); text != "" && text != "null" {
		if value, err := pyjson.Loads(text); err == nil {
			if _, isObject := value.(pyjson.Object); isObject {
				layout = value
			}
		}
	}
	// The copy the engine keeps of the wide table on its server, sorted and indexed as the layout says: only a ClickHouse
	// run, the only engine with copies (the others get no new argument, so a worker not yet upgraded does not refuse their
	// runs). The group is the model's: its next run replaces this copy.
	if obj, isObject := layout.(pyjson.Object); isObject && enginepolicy.Family(engineName) == "clickhouse" {
		copied := append(pyjson.Object{}, obj...)
		body = append(body, pyjson.KV{Key: "copy", Value: append(copied, pyjson.KV{Key: "group", Value: fmt.Sprintf("semantic-model:%d", m.ID)})})
	}
	// On DuckDB the questions read the table through the preview worker's parquet cache: the run asks it to download
	// the table and its aggregates ahead of the first question (only this engine, for the same reason as the copy).
	if engineName == "duckdb" {
		body = append(body, pyjson.KV{Key: "warm", Value: true})
	}
	env := d.flowEnv()
	tx, err := d.DB.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if err := semanticmodels.InLine(ctx, tx, m.ID); err != nil {
		return 0, err
	}
	if live, err := semanticmodels.LiveRun(ctx, tx, m.ID); err != nil {
		return 0, err
	} else if live {
		return 0, smRefusal(http.StatusConflict, "%s", semanticAlreadyRunning)
	}
	cctx, cancel := context.WithTimeout(ctx, engine.Check)
	res2, raw2, err := env.Engine.JSON(cctx, http.MethodPost, "/tasks/transform-data", body)
	cancel()
	if err != nil {
		return 0, &runlaunch.EngineDown{Err: err}
	}
	if res2.StatusCode >= 400 {
		return 0, reports.EngineFailure(res2.StatusCode, raw2, func(s string) string { return s })
	}
	taskID, tref, err := runlaunch.TaskID(raw2)
	if err != nil {
		return 0, err
	}
	if tref != nil {
		return 0, tref
	}
	warnings := checked.Warnings
	if len(warnings) > smRunWarningsKept {
		warnings = warnings[:smRunWarningsKept]
	}
	record := pyjson.Object{{Key: "version", Value: version}, {Key: "datasources", Value: sourceIDs(res.Sources)},
		{Key: "warnings", Value: rawValues(warnings)}, {Key: "aggregates", Value: written}}
	if layout != nil {
		record = append(record, pyjson.KV{Key: "layout", Value: layout})
	}
	script, _ := pyjson.Dumps(record, pyjson.Options{EnsureASCII: true})
	description := fmt.Sprintf("Written by the semantic model «%s»", m.Name)
	if plan.target != nil && plan.target.Description != "" {
		description = plan.target.Description
	}
	var runID int64
	err = tx.QueryRow(ctx, `INSERT INTO runs (kind, semantic_model_id, task_id, status, launched_by, trigger_type, parent_run_id, engine, input_key,
		output_bucket, output_key, publish_name, publish_project_id, publish_overwrite, publish_description, publish_sort_keys, script, started_at)
		VALUES ('semantic', $1, $2, 'PENDING', $3, $4, $5, $6, $7, $8, $9, $10, $11, true, $12, '[]', $13, $14) RETURNING id`,
		m.ID, taskID, user.ID, trigger, parent, engineName, compiled.Plan.InputKey, compiled.Plan.Bucket, outputKey,
		plan.output.Value("name"), project, description, script, jobs.Now()).Scan(&runID)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	actx := ctx
	if !withRequest {
		actx = context.Background()
	}
	kind := "semantic_model"
	now := jobs.Now()
	named := []any{}
	for _, s := range res.Sources {
		named = append(named, pyjson.Object{{Key: "id", Value: s.ID}, {Key: "name", Value: s.Name}})
	}
	audit.Record(actx, d.DB, d.Log, audit.Event{Actor: user, Action: "semantic_model.run", TargetType: &kind, TargetID: &m.ID,
		TargetLabel: &m.Name, At: &now, Detail: pyjson.Object{{Key: "run_id", Value: runID}, {Key: "version", Value: version},
			{Key: "trigger", Value: trigger}, {Key: "engine", Value: engineName},
			{Key: "datasource", Value: pyjson.Object{{Key: "name", Value: plan.output.Value("name")}, {Key: "project_id", Value: plan.output.Value("project_id")}}},
			{Key: "datasources", Value: named}, {Key: "key_warnings", Value: int64(semanticKeyWarnings(checked))}}})
	return runID, nil
}

// semanticAggregateChains compiles every aggregate of the published version into the chain the run's task writes it
// with (`side_outputs` of /tasks/transform-data), and the record the run keeps of where each one goes. Each is worked
// out from the wide table the same task writes first (`wideKey`), so that it agrees with that table by construction and
// the tables are read once, not once more for each aggregate. The engine writes them as it writes the table: streamed,
// never through the gateway.
func (d *Deps) semanticAggregateChains(ctx context.Context, def *semanticmodels.Definition, content string, tables map[string]any,
	engineName string, userID, modelID int64, bucket, wideKey string) (side []any, written []any, err error) {
	side, written = []any{}, []any{}
	stamp := jobs.Now().Format("20060102T150405Z") + "-" + runlaunch.Hex8()
	for i, a := range def.Aggregates {
		raw, err := d.semanticEngineCall(ctx, "/semantic/compile", map[string]any{"model": json.RawMessage(content), "tables": tables,
			"engine": engineName, "slot": fmt.Sprintf("u%d:sema:%d", userID, modelID), "form": "aggregate", "aggregate": a.Name,
			"wide": map[string]any{"bucket": bucket, "key": wideKey}}, false)
		if err != nil {
			return nil, nil, err
		}
		var compiled struct {
			Empty bool `json:"empty"`
			Plan  struct {
				InputKey   string          `json:"input_key"`
				Operations json.RawMessage `json:"operations"`
				Parts      string          `json:"parts"`
				Layout     struct {
					OrderBy []string `json:"order_by"`
				} `json:"layout"`
			} `json:"plan"`
		}
		if err := json.Unmarshal(raw, &compiled); err != nil || compiled.Empty || compiled.Plan.InputKey != wideKey || compiled.Plan.Parts == "" || len(compiled.Plan.Operations) == 0 {
			return nil, nil, fmt.Errorf("the engine's compilation of the aggregate «%s»: %v: %.200s", a.Name, err, raw)
		}
		operations, err := pyjson.Loads(string(compiled.Plan.Operations))
		if err != nil {
			return nil, nil, fmt.Errorf("the engine's compilation of the aggregate «%s»: %v", a.Name, err)
		}
		key := fmt.Sprintf("semantic/%d/%s-%d.parquet", modelID, stamp, i)
		file := pyjson.Object{{Key: "name", Value: a.Name}, {Key: "input_key", Value: compiled.Plan.InputKey},
			{Key: "output_key", Value: key}, {Key: "operations", Value: operations}}
		if len(compiled.Plan.Layout.OrderBy) > 0 {
			// how the file is sorted: a server that keeps a copy of it sorts the copy the same
			file = append(file, pyjson.KV{Key: "order_by", Value: anyList(compiled.Plan.Layout.OrderBy)})
		}
		side = append(side, file)
		written = append(written, pyjson.Object{{Key: "name", Value: a.Name}, {Key: "grain", Value: anyList(a.Grain)}, {Key: "key", Value: key},
			{Key: "parts", Value: compiled.Plan.Parts}})
	}
	return side, written, nil
}

func sourceIDs(sources []semanticmodels.Source) []any {
	out := []any{}
	for _, s := range sources {
		out = append(out, s.ID)
	}
	return out
}

// rawValues reads raw JSON values as the audit and the run's record keep them.
func rawValues(raws []json.RawMessage) []any {
	out := []any{}
	for _, r := range raws {
		out = append(out, jsonValue(r))
	}
	return out
}

// semanticRefusalOf is what a launch's error says as a refusal (a status and a text); false for a failure
// that is not one.
func semanticRefusalOf(err error) (*auth.Refusal, bool) {
	var ar *auth.Refusal
	var sr *semanticRefusal
	var rr *reports.Refusal
	switch {
	case errors.As(err, &ar):
		return ar, true
	case errors.As(err, &sr):
		return &auth.Refusal{Status: sr.Status, Detail: sr.Detail}, true
	case errors.As(err, &rr):
		return &auth.Refusal{Status: rr.Status, Detail: pyjson.Str(rr.Detail)}, true
	}
	if ref := sqlRefusal(err); ref != nil {
		return ref, true
	}
	return nil, false
}

// semanticLaunchFail answers what stopped a launch.
func semanticLaunchFail(d *Deps, w http.ResponseWriter, err error) {
	var ed *runlaunch.EngineDown
	if ref, ok := semanticRefusalOf(err); ok {
		detail(w, ref.Status, ref.Detail)
		return
	}
	if errors.As(err, &ed) {
		detail(w, http.StatusServiceUnavailable, smEngineGone)
		return
	}
	semanticFail(d, w, "semantic models: a run", err)
}

// ── routes ────────────────────────────────────────────────────────────────────

// semanticRunOut is a run of a model as the model's page shows it.
type semanticRunOut struct {
	RunID        int64             `json:"run_id"`
	Status       string            `json:"status"`
	TriggerType  string            `json:"trigger_type"`
	StartedAt    *string           `json:"started_at"`
	FinishedAt   *string           `json:"finished_at"`
	Error        *string           `json:"error"`
	LaunchedBy   *string           `json:"launched_by"`
	Rows         *int64            `json:"rows"`
	DatasourceID *int64            `json:"datasource_id"`
	ParentRunID  *int64            `json:"parent_run_id"`
	Version      *int64            `json:"version"`
	Warnings     []json.RawMessage `json:"warnings"`
	// Aggregates are the aggregate files the run wrote, with their rows once it has closed (a run that failed
	// has none to show: they were not kept).
	Aggregates []semanticRunAggregateOut `json:"aggregates"`
}

// semanticRunAggregateOut is one aggregate a run wrote: its name and its rows, and whether the run chose it by itself (its
// name is then its grain).
type semanticRunAggregateOut struct {
	Name string `json:"name"`
	Rows *int64 `json:"rows"`
	Auto bool   `json:"auto,omitempty"`
}

// semanticRunFailedElsewhere is the error of a run for whoever does not see the folder of its table.
const semanticRunFailedElsewhere = "The run failed. Whoever sees the folder of the model's table reads why"

// semanticRunsHidden keeps, for the runs of one answer, whether the person sees the folder of each table.
type semanticRunsHidden map[string]bool

// semanticRunSeen is a run of a semantic model as this person may read it: whole for whoever sees the folder its table is
// (or would be) in; for anybody else who sees the model, without what tells of the table: its rows and those of the
// aggregates (they count over every row, which the row rules may hide from this person), its name and files, and the reason of
// a failure, which may quote the data. Every answer that carries such a run goes through here. Any other run is as it is.
func (q *request) semanticRunSeen(run *runRow, kept semanticRunsHidden) (*runRow, error) {
	if run.Kind != semanticmodels.RunKind || (run.DatasourceID == nil && run.PublishProjectID == nil) {
		return run, nil
	}
	of := fmt.Sprint(optInt64(run.DatasourceID), "/", optInt64(run.PublishProjectID))
	hidden, known := kept[of]
	if !known {
		folder := run.PublishProjectID
		if run.DatasourceID != nil {
			var at int64
			err := q.d.DB.QueryRow(q.ctx, `SELECT project_id FROM datasources WHERE id = $1`, *run.DatasourceID).Scan(&at)
			if err != nil && !scNoRows(err) {
				return nil, err
			}
			if err == nil {
				folder = &at
			}
		}
		hidden = true
		if folder != nil {
			sees, err := q.c.Has(q.ctx, *folder, perm.View)
			if err != nil {
				return nil, err
			}
			hidden = !sees
		}
		kept[of] = hidden
	}
	if !hidden {
		return run, nil
	}
	x := *run
	x.RowsWritten, x.DatasourceID, x.PublishName, x.ErrorDetail, x.OutputKey, x.InputKey = nil, nil, nil, nil, "", ""
	if x.Error != nil {
		said := semanticRunFailedElsewhere
		x.Error = &said
	}
	if rec := semanticmodels.ParseRunRecord(run.Script); rec != nil {
		told := semanticmodels.RunRecord{Version: rec.Version, Datasources: []int64{}, Warnings: rec.Warnings, Aggregates: []semanticmodels.RunAggregate{}}
		for _, a := range rec.Aggregates {
			told.Aggregates = append(told.Aggregates, semanticmodels.RunAggregate{Name: a.Name, Grain: []string{}, Auto: a.Auto})
		}
		raw, err := json.Marshal(told)
		if err != nil {
			return nil, err
		}
		script := string(raw)
		x.Script = &script
	} else {
		x.Script = nil
	}
	return &x, nil
}

func semanticRunOf(run *runRow) semanticRunOut {
	o := semanticRunOut{RunID: run.ID, Status: run.Status, TriggerType: run.TriggerType, StartedAt: isoPtr(&run.StartedAt),
		FinishedAt: isoPtr(run.FinishedAt), Error: run.Error, Rows: run.RowsWritten, DatasourceID: run.DatasourceID,
		ParentRunID: run.ParentRunID, Warnings: []json.RawMessage{}, Aggregates: []semanticRunAggregateOut{}}
	if rec := semanticmodels.ParseRunRecord(run.Script); rec != nil {
		v := rec.Version
		o.Version, o.Warnings = &v, rec.Warnings
		if run.Status == "SUCCESS" {
			for _, a := range rec.Aggregates {
				o.Aggregates = append(o.Aggregates, semanticRunAggregateOut{Name: a.Name, Rows: a.Rows, Auto: a.Auto})
			}
		}
	}
	return o
}

// runSemanticModel is POST /semantic-models/{model_id}/run: VIEW on the model, RUN on its folder, then the
// write of its published version's table; the run as the model's runs list it.
func runSemanticModel(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	ids, ok := pathInts(w, r, "model_id")
	if !ok {
		return
	}
	ctx := r.Context()
	c := perm.For(d.DB, &p.User)
	m, ok := semanticVisible(d, w, r, c, ids[0])
	if !ok || !scEnsure(d, w, ctx, c, m.ProjectID, perm.Run) {
		return
	}
	runID, err := d.semanticLaunch(ctx, &p.User, m, "manual", nil, true)
	if err != nil {
		semanticLaunchFail(d, w, err)
		return
	}
	q := d.req(w, r, p)
	run, err := q.readRun(runID)
	if err != nil || run == nil {
		q.fail(errors.Join(err, errors.New("the run just written is gone")))
		return
	}
	out := semanticRunOf(run)
	by := p.User.Email
	out.LaunchedBy = &by
	server.JSON(w, http.StatusAccepted, out)
}

// listSemanticModelRuns is GET /semantic-models/{model_id}/runs: the model's latest runs, newest first
// (a run still going is brought up to date with the engine first: published once it has succeeded).
func listSemanticModelRuns(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	ids, ok := pathInts(w, r, "model_id")
	if !ok {
		return
	}
	limit := 10
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 100 {
			detail(w, http.StatusUnprocessableEntity, "The limit is between 1 and 100")
			return
		}
		limit = n
	}
	ctx := r.Context()
	q := d.req(w, r, p)
	m, ok := semanticVisible(d, w, r, q.c, ids[0])
	if !ok {
		return
	}
	rows, err := d.DB.Query(ctx, `SELECT `+runColumns+` FROM runs r WHERE r.semantic_model_id = $1 AND r.kind = 'semantic'
		ORDER BY r.id DESC LIMIT $2`, m.ID, limit)
	if err != nil {
		fail(d, w, "semantic models: the runs", err)
		return
	}
	var runs []*runRow
	for rows.Next() {
		var x runRow
		if err := rows.Scan(x.dest()...); err != nil {
			rows.Close()
			fail(d, w, "semantic models: a run", err)
			return
		}
		runs = append(runs, &x)
	}
	rows.Close()
	for i, run := range runs {
		if !terminal[run.Status] {
			if runs[i], err = q.reconcile(run, progressOf{}); err != nil {
				fail(d, w, "semantic models: reconciling a run", err)
				return
			}
		}
	}
	emails := map[int64]string{}
	for _, run := range runs {
		if run.LaunchedBy != nil {
			if _, seen := emails[*run.LaunchedBy]; !seen {
				var email string
				err := d.DB.QueryRow(ctx, `SELECT email FROM users WHERE id = $1`, *run.LaunchedBy).Scan(&email)
				if err != nil && !scNoRows(err) {
					fail(d, w, "semantic models: who launched a run", err)
					return
				}
				if err == nil {
					emails[*run.LaunchedBy] = email
				}
			}
		}
	}
	hidden := semanticRunsHidden{}
	out := make([]semanticRunOut, 0, len(runs))
	for _, run := range runs {
		if run, err = q.semanticRunSeen(run, hidden); err != nil {
			fail(d, w, "semantic models: a permission", err)
			return
		}
		o := semanticRunOf(run)
		if run.LaunchedBy != nil {
			if e, has := emails[*run.LaunchedBy]; has {
				o.LaunchedBy = &e
			}
		}
		out = append(out, o)
	}
	server.JSON(w, http.StatusOK, out)
}

// semanticScheduleIn is the body of a schedule: a 5-field cron, or none to clear it.
type semanticScheduleIn struct {
	Cron *string `json:"cron"`
}

// setSemanticModelSchedule is PUT /semantic-models/{model_id}/schedule: a cron (what the schedule would lack to
// write the table is refused first) or none. Needs RUN on the folder; it writes with the rights of whoever sets it.
func setSemanticModelSchedule(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	ids, ok := pathInts(w, r, "model_id")
	if !ok {
		return
	}
	ctx := r.Context()
	c := perm.For(d.DB, &p.User)
	m, ok := semanticVisible(d, w, r, c, ids[0])
	if !ok || !scEnsure(d, w, ctx, c, m.ProjectID, perm.Run) {
		return
	}
	var in semanticScheduleIn
	if !semanticDecode(w, r, 4<<10, &in) {
		return
	}
	spec := ""
	if in.Cron != nil {
		spec = strings.TrimSpace(*in.Cron)
	}
	var schedule, by any
	var next *time.Time
	if spec != "" {
		valid, ok := scValidCron(d, w, spec)
		if !ok {
			return
		}
		missing, err := d.semanticRunGaps(ctx, &p.User, m)
		if err != nil {
			fail(d, w, "semantic models: what the schedule lacks", err)
			return
		}
		if len(missing) > 0 {
			detail(w, http.StatusUnprocessableEntity, fmt.Sprintf("The schedule would not write: %s", missing[0]))
			return
		}
		if next, ok = scNextRun(d, w, valid); !ok {
			return
		}
		schedule, by = valid, p.User.ID
	}
	if _, err := d.DB.Exec(ctx, `UPDATE semantic_models SET run_schedule = $1, run_scheduled_by = $2, next_run_at = $3 WHERE id = $4`,
		schedule, by, next, m.ID); err != nil {
		fail(d, w, "semantic models: the schedule", err)
		return
	}
	audit.Record(ctx, d.DB, d.Log, audit.Event{Actor: &p.User, Action: "semantic_model.schedule", TargetType: scPtrStr("semantic_model"),
		TargetID: &m.ID, TargetLabel: &m.Name, Detail: pyjson.Object{{Key: "cron", Value: schedule}}})
	semanticSendDetail(d, w, r, p, m.ID, http.StatusOK)
}

// ── the schedule's tick ───────────────────────────────────────────────────────

// fireSemanticModel is fireSQLScript for a model: the slot taken, then the write started with the schedule
// author's authority; a write that cannot start recorded as a failed run.
func (s *scheduler) fireSemanticModel(ctx context.Context, id int64, now, seen time.Time) error {
	m, err := semanticmodels.Get(ctx, s.d.DB, id)
	if err != nil || m == nil {
		return err
	}
	spec, by := m.RunSchedule, m.RunScheduledBy
	off := func(why string) error {
		return s.disable(ctx, "semantic_models", "run_schedule", "run_scheduled_by", "next_run_at", id, why)
	}
	user, err := loadUserOpt(ctx, s.d.DB, by)
	if err != nil {
		return err
	}
	if user == nil || !user.IsActive {
		return off("the schedule's author is gone or deactivated")
	}
	c := perm.For(s.d.DB, user)
	see, err := semanticmodels.CanSee(ctx, c, m)
	if err != nil {
		return err
	}
	run := false
	if see {
		if run, err = c.Has(ctx, m.ProjectID, perm.Run); err != nil {
			return err
		}
	}
	if !run {
		return off(fmt.Sprintf("%s can no longer run the model", user.Email))
	}
	// a published version that is not materialized has nothing to write, at this slot or any later one (a schedule
	// set while a live version was being published, a publication whose schedule was not cleared): the schedule goes
	if m.PublishedVersion != nil {
		v, err := semanticmodels.GetVersion(ctx, s.d.DB, m.ID, *m.PublishedVersion)
		if err != nil {
			return err
		}
		if v != nil && !semanticmodels.MaterializedContent(v.Content) {
			return off("the published version is not materialized")
		}
	}
	taken := false
	if err := pgx.BeginFunc(ctx, s.d.DB, func(tx pgx.Tx) error {
		var err error
		taken, err = s.takeSlot(ctx, tx, "semantic_models", "run_schedule", "next_run_at", id, spec, seen, now)
		return err
	}); err != nil {
		return err
	}
	if !taken {
		return nil
	}
	_, err = s.d.semanticLaunch(ctx, user, m, "schedule", nil, false)
	if err == nil {
		s.d.Log.Info("scheduler: semantic model writing its table", "model", id, "name", m.Name)
		return nil
	}
	if ref, ok := semanticRefusalOf(err); ok {
		if ref.Status == http.StatusConflict && ref.Detail == semanticAlreadyRunning {
			s.d.Log.Info("scheduler: semantic model still writing, slot skipped", "model", id, "name", m.Name)
			return nil
		}
		s.d.Log.Warn("scheduler: semantic model not written", "model", id, "name", m.Name, "detail", ref.Detail)
		return s.d.failedSemanticRun(ctx, user, id, "schedule",
			fmt.Sprintf("Scheduled write not started, with the rights of %s: %s", user.Email, ref.Detail))
	}
	s.d.Log.Error("scheduler: semantic model not written", "model", id, "name", m.Name, "err", err)
	why := "internal error"
	var down *runlaunch.EngineDown
	if errors.As(err, &down) {
		why = "the engine could not be reached"
	}
	return s.d.failedSemanticRun(ctx, user, id, "schedule", fmt.Sprintf("Scheduled write not started: %s", why))
}

// failedSemanticRun is failedSQLRun for a model: a write that could not start, kept as a failed run with its reason.
func (d *Deps) failedSemanticRun(ctx context.Context, user *auth.User, modelID int64, trigger, reason string) error {
	var by *int64
	if user != nil {
		by = &user.ID
	}
	var id int64
	err := d.DB.QueryRow(ctx, `INSERT INTO runs (kind, semantic_model_id, task_id, status, launched_by, trigger_type, error, input_key,
		output_bucket, output_key, publish_description, publish_overwrite, publish_sort_keys, started_at, finished_at)
		VALUES ('semantic', $1, '', 'FAILURE', $2, $3, $4, '', '', '', '', false, '[]', $5, $6) RETURNING id`, modelID, by, trigger,
		runes(reason, 2000), jobs.Now(), time.Now().UTC()).Scan(&id)
	if err != nil {
		return err
	}
	d.Lineage.RunClosed(ctx, d.DB, id)
	return nil
}

// ── a cell of a flow group ────────────────────────────────────────────────────

// semanticCell is sqlCell for a model: the run is launched (or the one already going is waited for) and awaited.
func (q *queue) semanticCell(ctx context.Context, id, userID int64, trigger string, modelID int64, cells *groupCells, step, col int,
	since *time.Time) (string, error) {
	d := q.d
	m, err := semanticmodels.Get(ctx, d.DB, modelID)
	if err != nil {
		return "", err
	}
	user, err := loadUser(ctx, d.DB, userID)
	if err != nil {
		return "", err
	}
	if m == nil {
		return fmt.Sprintf("semantic model %d no longer exists", modelID), nil
	}
	if user == nil || !user.IsActive {
		return userGone, nil
	}
	name := m.Name
	var runID int64
	parent := id
	for attempt := 0; ; attempt++ {
		if attempt == slotAttempts {
			return fmt.Sprintf("'%s': its write could not be started", name), nil
		}
		var liveID int64
		var started time.Time
		err := d.DB.QueryRow(ctx, `SELECT id, started_at FROM runs WHERE semantic_model_id = $1 AND kind = 'semantic'
			AND status NOT IN ('SUCCESS', 'FAILURE') ORDER BY id DESC LIMIT 1`, modelID).Scan(&liveID, &started)
		if err == nil {
			if since == nil || !started.Before(*since) {
				return q.waitFor(ctx, id, liveID, name, cells, step, col, true, true)
			}
			if _, err := q.waitFor(ctx, id, liveID, name, cells, step, col, false, true); err != nil {
				return "", err
			}
			continue
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return "", err
		}
		rid, err := d.semanticLaunch(ctx, user, m, trigger, &parent, false)
		if ref, ok := semanticRefusalOf(err); ok {
			if ref.Status == http.StatusConflict && ref.Detail == semanticAlreadyRunning {
				continue
			}
			return fmt.Sprintf("'%s': %s", name, ref.Detail), nil
		}
		var down *runlaunch.EngineDown
		if errors.As(err, &down) {
			return fmt.Sprintf("'%s': the engine is not answering", name), nil
		}
		if err != nil {
			return "", err
		}
		runID = rid
		break
	}
	cells.set(ctx, step, col, "run_id", runID, "waited", false)
	run, err := q.waitRun(ctx, runID)
	if err != nil {
		return "", err
	}
	if run.Status != "SUCCESS" {
		why := run.Status
		if run.Error != nil && *run.Error != "" {
			why = *run.Error
		}
		return fmt.Sprintf("'%s': %s", name, why), nil
	}
	return "", nil
}
