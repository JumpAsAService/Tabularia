package semanticmodels

// What the run of a materialized model (docs/specs/semantic-models.md, «Materializing (piece 6)») keeps
// in the catalog: the record a run leaves in `runs.script`, the lock that lets one run at a time
// write a model's table, the people who would read the table, and which datasource version a
// published version may be asked over.

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
)

// RunKind is `runs.kind` of a model's run.
const RunKind = "semantic"

// runLock is the advisory lock class of «start a model's run» (74610005 is the SQL scripts').
const runLock = 74610006

// RunRecord is what a run keeps in `runs.script` (a JSON text): the published version it wrote,
// the datasources it read and the warnings of the check that went before it.
type RunRecord struct {
	Version     int64             `json:"version"`
	Datasources []int64           `json:"datasources"`
	Warnings    []json.RawMessage `json:"warnings"`
	// Aggregates are the files the run wrote besides the table, one for each aggregate of the version
	// (docs/specs/semantic-models.md, «Aggregates»); a run of a model with none has none.
	Aggregates []RunAggregate `json:"aggregates"`
	// Layout is the sort order and the indexes the engine worked out for the wide table when the run wrote it
	// (the engine's `layout`, not read here): a question over the table gets it back. Absent in runs before it.
	Layout json.RawMessage `json:"layout,omitempty"`
}

// RunAggregate is an aggregate file a run wrote: which aggregate of the version, its grain (as the version said it),
// where it is, and how many rows it has (the engine's count, put there when the run closes).
type RunAggregate struct {
	Name  string   `json:"name"`
	Grain []string `json:"grain"`
	Key   string   `json:"key"`
	Rows  *int64   `json:"rows,omitempty"`
	// Parts is the engine's signature of the parts the file holds (which column is which): a question is offered it back,
	// and the engine reads the file only if the model would write the same parts now.
	Parts string `json:"parts,omitempty"`
	// Auto is one the run chose by itself (docs/specs/semantic-model-paths.md): until the run closes it is a place it may
	// write at, with no name and no grain; once closed, only those written are left.
	Auto bool `json:"auto,omitempty"`
}

// ParseRunRecord reads a run's `script`; nil when it holds none that reads.
func ParseRunRecord(script *string) *RunRecord {
	if script == nil || *script == "" {
		return nil
	}
	var r RunRecord
	if json.Unmarshal([]byte(*script), &r) != nil || r.Version < 1 {
		return nil
	}
	if r.Datasources == nil {
		r.Datasources = []int64{}
	}
	if r.Warnings == nil {
		r.Warnings = []json.RawMessage{}
	}
	if r.Aggregates == nil {
		r.Aggregates = []RunAggregate{}
	}
	return &r
}

// InLine puts the caller in line to start a run of the model: released by the transaction's end.
func InLine(ctx context.Context, tx pgx.Tx, modelID int64) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1, $2)`, runLock, modelID)
	return err
}

// LiveRun says whether a run of the model is still queued or running.
func LiveRun(ctx context.Context, q perm.Querier, modelID int64) (bool, error) {
	var id int64
	err := q.QueryRow(ctx, `SELECT id FROM runs WHERE semantic_model_id = $1 AND kind = 'semantic'
		AND status NOT IN ('SUCCESS', 'FAILURE') ORDER BY id DESC LIMIT 1`, modelID).Scan(&id)
	if isNoRows(err) {
		return false, nil
	}
	return err == nil, err
}

// MaterializedContent says whether a model's JSON (a published version's) is materialized: the only
// kind that has a table to write.
func MaterializedContent(content string) bool {
	if content == "" {
		return false
	}
	def, problems := Check([]byte(content), true)
	return len(problems) == 0 && def.Mode == ModeMaterialized && def.Materialized != nil
}

// ModeOf is the mode of a model's JSON as the lists show it: ModeMaterialized when it says so, else ModeLive
// (the default).
func ModeOf(content string) string {
	var o struct {
		Mode string `json:"mode"`
	}
	if json.Unmarshal([]byte(content), &o) == nil && o.Mode == ModeMaterialized {
		return ModeMaterialized
	}
	return ModeLive
}

// stopSchedule takes the model's schedule away (the version being published is not materialized), in
// the transaction that publishes it: a publication of a materialized version that comes right after
// cannot have its schedule cleared by this one.
func stopSchedule(ctx context.Context, tx pgx.Tx, id int64) error {
	_, err := tx.Exec(ctx, `UPDATE semantic_models SET run_schedule = NULL, run_scheduled_by = NULL, next_run_at = NULL
		WHERE id = $1 AND (run_schedule IS NOT NULL OR run_scheduled_by IS NOT NULL OR next_run_at IS NOT NULL)`, id)
	return err
}

// SetMaterialized remembers the datasource a run of the model wrote (a model deleted meanwhile has no row).
func SetMaterialized(ctx context.Context, tx pgx.Tx, modelID, datasourceID int64) error {
	_, err := tx.Exec(ctx, `UPDATE semantic_models SET materialized_datasource_id = $2 WHERE id = $1`, modelID, datasourceID)
	return err
}

// ── the people who would read the table ──────────────────────────────────────

// Reader is a person who may read a folder: who the row rules would be asked of, if they were asked.
type Reader struct {
	Login  string   `json:"login"`
	Email  string   `json:"email"`
	Groups []string `json:"groups"`
}

// MaxReaders is the most people one folder may have for the folder check: more is refused, not cut
// (a check on some of the readers is no check).
const MaxReaders = 100000

// Readers lists every active person who may read (VIEW) the folder `folder`: the administrators, and
// whoever has VIEW or more on it or on one of its ancestors, directly or by a group. Their groups
// are those of Tabularia, except the ones whose name contains «@» (see «Row rules»). The second
// result says there are more than MaxReaders.
func Readers(ctx context.Context, c *perm.Checker, q perm.Querier, folder int64) ([]Reader, bool, error) {
	parents, err := c.Parents(ctx)
	if err != nil {
		return nil, false, err
	}
	chain := perm.Ancestors(parents, folder)
	if len(chain) == 0 {
		chain = []int64{folder}
	}
	rows, err := q.Query(ctx, `SELECT u.id, u.email FROM users u WHERE u.is_active AND (
			u.is_superuser
			OR EXISTS (SELECT 1 FROM user_groups ug JOIN groups g ON g.id = ug.group_id WHERE ug.user_id = u.id AND g.is_admin)
			OR EXISTS (SELECT 1 FROM permissions p WHERE p.project_id = ANY($1) AND p.capability IN ('view', 'run', 'edit', 'manage')
				AND (p.user_id = u.id OR p.group_id IN (SELECT group_id FROM user_groups WHERE user_id = u.id))))
		ORDER BY u.id LIMIT $2`, chain, MaxReaders+1)
	if err != nil {
		return nil, false, err
	}
	out := []Reader{} // never null: the engine reads a list
	var ids []int64
	at := map[int64]int{}
	for rows.Next() {
		var id int64
		var r Reader
		if err := rows.Scan(&id, &r.Email); err != nil {
			rows.Close()
			return nil, false, err
		}
		r.Login, r.Groups = r.Email, []string{}
		at[id] = len(out)
		ids = append(ids, id)
		out = append(out, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	if len(out) > MaxReaders {
		return nil, true, nil
	}
	if len(ids) == 0 {
		return out, false, nil
	}
	gr, err := q.Query(ctx, `SELECT ug.user_id, g.name FROM user_groups ug JOIN groups g ON g.id = ug.group_id
		WHERE ug.user_id = ANY($1) ORDER BY ug.user_id, g.name`, ids)
	if err != nil {
		return nil, false, err
	}
	defer gr.Close()
	for gr.Next() {
		var id int64
		var name string
		if err := gr.Scan(&id, &name); err != nil {
			return nil, false, err
		}
		if strings.Contains(name, "@") {
			continue
		}
		out[at[id]].Groups = append(out[at[id]].Groups, name)
	}
	return out, false, gr.Err()
}

// ReaderOf is the person as the check of the readers sees them: their login and e-mail, and the groups of Tabularia they are
// in, except the ones whose name contains «@».
func ReaderOf(ctx context.Context, q perm.Querier, u *auth.User) (Reader, error) {
	r := Reader{Login: u.Email, Email: u.Email, Groups: []string{}}
	rows, err := q.Query(ctx, `SELECT g.name FROM user_groups ug JOIN groups g ON g.id = ug.group_id WHERE ug.user_id = $1
		ORDER BY g.name`, u.ID)
	if err != nil {
		return r, err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return r, err
		}
		if !strings.Contains(name, "@") {
			r.Groups = append(r.Groups, name)
		}
	}
	return r, rows.Err()
}

// ── the wide table, asked ────────────────────────────────────────────────────

// Flat is the datasource a published version may be asked over: the wide table a run wrote.
type Flat struct {
	Source  Source
	Columns []map[string]string
	// Aggregates are the aggregate files the same run wrote (in the table's bucket): a question may be answered
	// from one of them instead of the table.
	Aggregates []RunAggregate
	// Layout is the one the run recorded for the table, as the engine said it; empty for a run that recorded none.
	Layout json.RawMessage
	// Rows are the table's, as the run counted them: what it costs to read against an aggregate. Nil when not known.
	Rows *int64
}

// FlatFor finds the wide table a published version of a model may be asked over: the datasource the
// model's last run wrote, only when its current version is the one that run wrote (the datasource
// points at that run: `snapshot_run_id`), the run succeeded, belongs to this model and recorded
// exactly this published version. A person who cannot read the datasource (`c`: the model's authority), a
// datasource with no data or no known columns, or any other case, is nil: the model is asked live.
func FlatFor(ctx context.Context, c *perm.Checker, q perm.Querier, m *Model, version int64) (*Flat, error) {
	if m.MaterializedDatasourceID == nil {
		return nil, nil
	}
	var src Source
	var bucket, key, columns *string
	var run *int64
	err := q.QueryRow(ctx, `SELECT id, name, project_id, bucket, key, columns, snapshot_run_id FROM datasources WHERE id = $1`,
		*m.MaterializedDatasourceID).Scan(&src.ID, &src.Name, &src.ProjectID, &bucket, &key, &columns, &run)
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	src.Bucket, src.Key, src.Columns = deref(bucket), deref(key), deref(columns)
	if run == nil || src.Bucket == "" || src.Key == "" {
		return nil, nil
	}
	var script *string
	var status string
	var model, rows *int64
	err = q.QueryRow(ctx, `SELECT status, semantic_model_id, script, rows_written FROM runs WHERE id = $1 AND kind = 'semantic'`, *run).
		Scan(&status, &model, &script, &rows)
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rec := ParseRunRecord(script)
	if status != "SUCCESS" || model == nil || *model != m.ID || rec == nil || rec.Version != version {
		return nil, nil
	}
	if ok, err := c.Has(ctx, src.ProjectID, perm.View); err != nil || !ok {
		return nil, err
	}
	cols, ok := SchemaOf(src)
	if !ok {
		return nil, nil
	}
	return &Flat{Source: src, Columns: cols, Aggregates: rec.Aggregates, Layout: rec.Layout, Rows: rows}, nil
}
