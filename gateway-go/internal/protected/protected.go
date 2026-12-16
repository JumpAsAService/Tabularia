// Package protected is the check of a datasource a semantic model with row rules wrote.
//
// A materialized model writes its wide table as a datasource. Read directly (a flow, a report, a notebook, the preview of
// Explore) that table has no rules, so it is not left readable: a datasource is PROTECTED when it is the
// `materialized_datasource_id` of a model whose published version has row rules. That is derived, never stored, so it
// holds the moment the version is published (or the model is deleted) and needs no migration. Whoever reads a protected
// datasource directly must have «*» in the permissions of every rule of the model, computed as the check of the folder's
// readers computes it (docs/specs/semantic-models.md, «The materialized table and the rules»). Administrators follow the
// same rule, as they do for the rows of a question.
//
// The star itself needs the engine (the permissions are a table), so the gateway installs it with Install; with none
// installed a protected datasource is refused to everybody.
package protected

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
)

// Model is a model that protects a datasource, as the published version says.
type Model struct {
	ID         int64
	Name       string
	Version    int64
	Content    string
	Datasource int64
	DSName     string
	// Key is the datasource's own file
	Key string
	// Trashed: the model was deleted, its table stayed; it protects the table from everybody until the model is back (or is
	// gone for good)
	Trashed bool
}

// Star says whether `user` has «*» in the permissions of every row rule of the model (the version it carries). A reader
// that cannot be told (the engine down) is an error.
type Star func(ctx context.Context, user *auth.User, m Model) (bool, error)

var star atomic.Pointer[Star]

type withinKey struct{}

// Within marks the work of a check of the star itself, which reads the tables of a model with the model's authority:
// the datasources it reads are not themselves asked to be starred (two models that read each other's table would
// ask for ever).
func Within(ctx context.Context) context.Context { return context.WithValue(ctx, withinKey{}, true) }

func within(ctx context.Context) bool { v, _ := ctx.Value(withinKey{}).(bool); return v }

type nobodyKey struct{}

// Nobody marks a read for which nobody can be asked (a share link, a notebook app, a send to other people): every protected
// datasource is then refused, whoever's star would have been asked.
func Nobody(ctx context.Context) context.Context { return context.WithValue(ctx, nobodyKey{}, true) }

func nobody(ctx context.Context) bool { v, _ := ctx.Value(nobodyKey{}).(bool); return v }

// Install sets the check of the star; the gateway does it when it builds its routes.
func Install(s Star) { star.Store(&s) }

// Uninstall is for the tests that want none.
func Uninstall() { star.Store(nil) }

// SnapshotTTL is how long the set of protected datasources is kept per database: a read costs a map lookup, and nothing at all
// where no model with row rules has a table. The gateway's own writes (publishing, running, deleting, restoring) drop it at once
// (Invalidate); another replica's are seen within this time.
var SnapshotTTL = 5 * time.Second

type snapshot struct {
	at     time.Time
	models []Model // every model that protects a datasource
	byDS   map[int64]Model
}

var (
	snapMu    sync.Mutex
	snapshots = map[any]*snapshot{}
	// generation counts the invalidations: a set read before one is never kept after it
	generation uint64
)

// Invalidate forgets the kept sets: a model with rules was published, run, deleted or restored.
func Invalidate() {
	snapMu.Lock()
	snapshots = map[any]*snapshot{}
	generation++
	snapMu.Unlock()
}

// isMissing is an undefined table (SQLSTATE 42P01): a database that has none of the models' tables has no model.
func isMissing(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "42P01"
}

func hasRules(content string) bool {
	var def struct {
		RowRules []json.RawMessage `json:"row_rules"`
	}
	return json.Unmarshal([]byte(content), &def) == nil && len(def.RowRules) > 0
}

// load reads who protects what: the models with a table whose published version has rules, and (kept in the trash, where
// they are in no list but their table is) the models deleted with theirs, which protect it still, from everybody.
func load(ctx context.Context, q perm.Querier) (*snapshot, error) {
	sn := &snapshot{at: time.Now(), byDS: map[int64]Model{}}
	add := func(sql string, trashed bool) error {
		rows, err := q.Query(ctx, sql)
		if err != nil {
			if isMissing(err) {
				return nil
			}
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var m Model
			if err := rows.Scan(&m.ID, &m.Name, &m.Version, &m.Content, &m.Datasource, &m.DSName, &m.Key); err != nil {
				return err
			}
			if !hasRules(m.Content) {
				continue
			}
			m.Trashed = trashed
			if _, dup := sn.byDS[m.Datasource]; !dup || (dup && !trashed) {
				sn.byDS[m.Datasource] = m
			}
			sn.models = append(sn.models, m)
		}
		err = rows.Err()
		if isMissing(err) {
			return nil
		}
		return err
	}
	if err := add(`SELECT m.id, m.name, v.version, v.content, d.id, d.name, coalesce(d.key, '')
		FROM semantic_models m
		JOIN datasources d ON d.id = m.materialized_datasource_id
		JOIN semantic_model_versions v ON v.model_id = m.id AND v.version = m.published_version ORDER BY m.id`, false); err != nil {
		return nil, err
	}
	// the tables of its earlier runs (a new version named the table otherwise): the model protects every table a run of it wrote.
	// The runs are many (one every few minutes, for years) and the tables few: the pairs are made distinct first, and the
	// published version is joined once for each
	if err := add(`SELECT m.id, m.name, v.version, v.content, d.id, d.name, coalesce(d.key, '')
		FROM (SELECT DISTINCT semantic_model_id, datasource_id FROM runs WHERE kind = 'semantic' AND datasource_id IS NOT NULL
			AND semantic_model_id IS NOT NULL) r
		JOIN semantic_models m ON m.id = r.semantic_model_id
		JOIN datasources d ON d.id = r.datasource_id
		JOIN semantic_model_versions v ON v.model_id = m.id AND v.version = m.published_version ORDER BY m.id, d.id`, false); err != nil {
		return nil, err
	}
	// a model in the trash: its table, and (the trash keeps which runs were its) the tables its runs wrote
	const keptModel = `(m.data::jsonb->>'id')::bigint, coalesce(m.data::jsonb->>'name', ''), v.version, v.content, d.id, d.name, coalesce(d.key, '')`
	const keptVersion = `JOIN LATERAL (SELECT (t.data::jsonb->>'version')::bigint AS version, t.data::jsonb->>'content' AS content FROM trash_rows t
			WHERE t.item_id = m.item_id AND t.table_name = 'semantic_model_versions'
			AND (t.data::jsonb->>'version')::bigint = (m.data::jsonb->>'published_version')::bigint LIMIT 1) v ON true`
	if err := add(`SELECT `+keptModel+`
		FROM trash_rows m
		JOIN trash_items i ON i.id = m.item_id AND i.kind = 'semantic_model'
		JOIN datasources d ON d.id = (m.data::jsonb->>'materialized_datasource_id')::bigint
		`+keptVersion+`
		WHERE m.table_name = 'semantic_models' AND m.op = 'row' ORDER BY m.id`, true); err != nil {
		return nil, err
	}
	if err := add(`SELECT `+keptModel+`
		FROM (SELECT DISTINCT l.item_id, r.datasource_id FROM trash_rows l
			JOIN trash_items i ON i.id = l.item_id AND i.kind = 'semantic_model'
			JOIN runs r ON r.id = l.row_id
			WHERE l.op = 'link' AND l.table_name = 'runs' AND l.column_name = 'semantic_model_id'
			AND r.kind = 'semantic' AND r.datasource_id IS NOT NULL) x
		JOIN trash_rows m ON m.item_id = x.item_id AND m.table_name = 'semantic_models' AND m.op = 'row'
		JOIN datasources d ON d.id = x.datasource_id
		`+keptVersion+`
		ORDER BY m.id, d.id`, true); err != nil {
		return nil, err
	}
	return sn, nil
}

// current is the set for this database: kept for a few seconds when q is the pool, read at once from a transaction.
func current(ctx context.Context, q perm.Querier) (*snapshot, error) {
	pool, kept := q.(*pgxpool.Pool)
	if kept && SnapshotTTL > 0 {
		snapMu.Lock()
		sn := snapshots[pool]
		snapMu.Unlock()
		if sn != nil && time.Since(sn.at) < SnapshotTTL {
			return sn, nil
		}
	}
	snapMu.Lock()
	before := generation
	snapMu.Unlock()
	sn, err := load(ctx, q)
	if err != nil {
		return nil, err
	}
	if kept && SnapshotTTL > 0 {
		snapMu.Lock()
		if generation == before { // nothing was written that this set could have missed
			snapshots[pool] = sn
		}
		snapMu.Unlock()
	}
	return sn, nil
}

// Of lists the models that protect these datasources (by id) or the datasources these keys belong to: the datasource's own
// file, anything under its prefix `datasets/<id>/` (a datasource in parts: `datasets/1/` is not `datasets/12/`), and the
// output of the runs of the model (the table before it was published as the datasource).
func Of(ctx context.Context, q perm.Querier, ids []int64, keys []string) ([]Model, error) {
	if (len(ids) == 0 && len(keys) == 0) || within(ctx) {
		return nil, nil
	}
	sn, err := current(ctx, q)
	if err != nil || len(sn.byDS) == 0 {
		return nil, err
	}
	hit := map[int64]bool{}
	for _, id := range ids {
		if _, ok := sn.byDS[id]; ok {
			hit[id] = true
		}
	}
	var unmatched []string
	for _, k := range keys {
		found := false
		for id, m := range sn.byDS {
			if (m.Key != "" && k == m.Key) || strings.HasPrefix(k, "datasets/"+strconv.FormatInt(id, 10)+"/") {
				hit[id], found = true, true
			}
		}
		if !found {
			unmatched = append(unmatched, k)
		}
	}
	if len(unmatched) > 0 { // the file a run wrote, before it was the datasource's
		seen := map[int64]bool{}
		owners := make([]int64, 0, len(sn.models))
		for _, m := range sn.models {
			if !seen[m.ID] {
				seen[m.ID] = true
				owners = append(owners, m.ID)
			}
		}
		// the runs of a model in the trash have lost its id, and the trash remembers them
		rows, err := q.Query(ctx, `SELECT DISTINCT coalesce(r.semantic_model_id, t.object_id) FROM runs r
			LEFT JOIN (SELECT l.row_id, i.object_id FROM trash_rows l JOIN trash_items i ON i.id = l.item_id AND i.kind = 'semantic_model'
				WHERE l.op = 'link' AND l.table_name = 'runs' AND l.column_name = 'semantic_model_id' AND i.object_id = ANY($1)) t ON t.row_id = r.id
			WHERE r.kind = 'semantic' AND r.output_key = ANY($2) AND (r.semantic_model_id = ANY($1) OR t.object_id IS NOT NULL)`, owners, unmatched)
		if err != nil {
			return nil, err
		}
		var written []int64
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return nil, err
			}
			written = append(written, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		for _, m := range sn.models {
			for _, id := range written {
				if m.ID == id {
					hit[m.Datasource] = true
				}
			}
		}
	}
	var out []Model
	for id := range hit {
		out = append(out, sn.byDS[id])
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// Sentence says why the datasource may not be read directly.
func Sentence(m Model) string {
	if m.Trashed {
		return fmt.Sprintf("The datasource «%s» is the table of the semantic model «%s», which is in the trash with its rows' rules: "+
			"nobody reads it directly until the model is restored", m.DSName, m.Name)
	}
	return fmt.Sprintf("The datasource «%s» is the table of the semantic model «%s», whose rows depend on who looks: "+
		"it is read directly only by whoever has «*» in the permissions of every row rule of the model, and you do not", m.DSName, m.Name)
}

// Unchecked says why a datasource is not read now: whether the person has the star could not be told (the engine reads the
// permissions), and what cannot be told is not let through.
func Unchecked(m Model) string {
	return fmt.Sprintf("The datasource «%s» is the table of the semantic model «%s», whose rows depend on who looks: "+
		"whether you have «*» in its row rules could not be checked now, try again in a moment", m.DSName, m.Name)
}

// ForData says why a data API does not serve the datasource: whoever calls it has no identity to be given rows for.
func ForData(m Model) string {
	return fmt.Sprintf("The datasource «%s» is the table of the semantic model «%s», whose rows depend on who looks: "+
		"a data API, which is read by people the rules cannot be asked of, does not serve it", m.DSName, m.Name)
}

// Check is "" when `user` may read these datasources and keys directly, else the sentence for the first (by model) that
// the person may not. An error is the gateway's own: nothing is concluded.
func Check(ctx context.Context, q perm.Querier, user *auth.User, ids []int64, keys []string) (string, error) {
	models, err := Of(ctx, q, ids, keys)
	if err != nil || len(models) == 0 {
		return "", err
	}
	s := star.Load()
	for _, m := range models {
		if s == nil || m.Trashed || nobody(ctx) {
			return Sentence(m), nil
		}
		ok, err := (*s)(ctx, user, m)
		if err != nil {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			// what cannot be told is not let through
			return Unchecked(m), nil
		}
		if !ok {
			return Sentence(m), nil
		}
	}
	return "", nil
}

// Hidden is the datasources, among `ids`, that `user` may not read directly: for a list that leaves them out.
func Hidden(ctx context.Context, q perm.Querier, user *auth.User, ids []int64) (map[int64]bool, error) {
	models, err := Of(ctx, q, ids, nil)
	if err != nil || len(models) == 0 {
		return nil, err
	}
	s := star.Load()
	out := map[int64]bool{}
	for _, m := range models {
		if s == nil || m.Trashed || nobody(ctx) {
			out[m.Datasource] = true
			continue
		}
		ok, err := (*s)(ctx, user, m)
		if err != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil || !ok { // what cannot be told is not let through
			out[m.Datasource] = true
		}
	}
	return out, nil
}

// Ids lists which of `ids` are protected, whoever asks (a data API never serves them).
func Ids(ctx context.Context, q perm.Querier, ids []int64) (map[int64]Model, error) {
	models, err := Of(ctx, q, ids, nil)
	if err != nil || len(models) == 0 {
		return nil, err
	}
	out := map[int64]Model{}
	for _, m := range models {
		out[m.Datasource] = m
	}
	return out, nil
}
