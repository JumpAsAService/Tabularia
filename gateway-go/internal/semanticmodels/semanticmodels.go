// Package semanticmodels is the store of the semantic models (docs/specs/semantic-models.md):
// what a person says the data means — the facts, the tables that describe them, how they join,
// the measures and the hierarchies — kept as an object of a folder, as a SQL script or a
// Bayesian model is. A model has a draft, which is edited and saved as often as one likes, and
// published versions, each written once when the draft is published and never changed after;
// an older version can be restored into the draft.
//
// Who sees a model: an administrator, or whoever has VIEW on its folder (whoever does not gets
// the 404 of a model that does not exist). EDIT saves, publishes, renames, moves, duplicates and
// deletes it.
//
// This file holds the rows, their reading and the visibility; check.go the shape of a model's
// JSON; save.go the writes.
package semanticmodels

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
)

// NotFoundDetail is the 404's, the same for a model that does not exist and for one not seen.
const NotFoundDetail = "Semantic model not found"

func isNoRows(err error) bool { return errors.Is(err, pgx.ErrNoRows) }

// Model is a row of semantic_models.
type Model struct {
	ID                       int64
	Name                     string
	Description              string
	ProjectID                int64
	OwnerID                  *int64
	Draft                    string // the model's JSON being edited
	PublishedVersion         *int64 // nil: never published
	PublishedBy              *int64
	MaterializedDatasourceID *int64
	RunSchedule              *string
	RunScheduledBy           *int64
	NextRunAt                *time.Time
	LastCheck                *string // JSON
	CreatedAt                time.Time
	UpdatedAt                time.Time
}

// Columns of semantic_models read into a Model.
const Columns = `id, name, description, project_id, owner_id, draft, published_version, published_by,
	materialized_datasource_id, run_schedule, run_scheduled_by, next_run_at, last_check, created_at, updated_at`

// Scan reads Columns.
func Scan(row pgx.Row) (*Model, error) {
	var m Model
	if err := row.Scan(&m.ID, &m.Name, &m.Description, &m.ProjectID, &m.OwnerID, &m.Draft, &m.PublishedVersion,
		&m.PublishedBy, &m.MaterializedDatasourceID, &m.RunSchedule, &m.RunScheduledBy, &m.NextRunAt, &m.LastCheck,
		&m.CreatedAt, &m.UpdatedAt); err != nil {
		return nil, err
	}
	return &m, nil
}

// Get reads a model; nil when there is none.
func Get(ctx context.Context, q perm.Querier, id int64) (*Model, error) {
	m, err := Scan(q.QueryRow(ctx, `SELECT `+Columns+` FROM semantic_models WHERE id = $1`, id))
	if isNoRows(err) {
		return nil, nil
	}
	return m, err
}

// Version is a row of semantic_model_versions.
type Version struct {
	ModelID   int64
	Version   int64
	Content   string // the model's JSON as published
	Note      string
	CreatedAt time.Time
	CreatedBy *int64
}

const versionColumns = `model_id, version, content, note, created_at, created_by`

func scanVersion(row pgx.Row) (*Version, error) {
	var v Version
	if err := row.Scan(&v.ModelID, &v.Version, &v.Content, &v.Note, &v.CreatedAt, &v.CreatedBy); err != nil {
		return nil, err
	}
	return &v, nil
}

// GetVersion reads one version in full; nil when there is none.
func GetVersion(ctx context.Context, q perm.Querier, modelID, version int64) (*Version, error) {
	v, err := scanVersion(q.QueryRow(ctx, `SELECT `+versionColumns+` FROM semantic_model_versions
		WHERE model_id = $1 AND version = $2`, modelID, version))
	if isNoRows(err) {
		return nil, nil
	}
	return v, err
}

// VersionInfo is a version as the list of versions shows it: never the content.
type VersionInfo struct {
	Version   int64
	Note      string
	CreatedAt time.Time
	CreatedBy *int64
}

// Versions lists a model's versions, newest first.
func Versions(ctx context.Context, q perm.Querier, modelID int64) ([]VersionInfo, error) {
	rows, err := q.Query(ctx, `SELECT version, note, created_at, created_by FROM semantic_model_versions
		WHERE model_id = $1 ORDER BY version DESC`, modelID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []VersionInfo{}
	for rows.Next() {
		var v VersionInfo
		if err := rows.Scan(&v.Version, &v.Note, &v.CreatedAt, &v.CreatedBy); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// CanSee: an administrator sees every model; anyone else needs VIEW on the folder.
func CanSee(ctx context.Context, c *perm.Checker, m *Model) (bool, error) {
	if admin, err := c.IsAdmin(ctx); err != nil || admin {
		return admin, err
	}
	return c.Has(ctx, m.ProjectID, perm.View)
}

// CanEdit: seen, and EDIT on the folder (save, publish, rename, move, restore, duplicate, delete).
func CanEdit(ctx context.Context, c *perm.Checker, m *Model) (bool, error) {
	ok, err := CanSee(ctx, c, m)
	if err != nil || !ok {
		return false, err
	}
	return c.Has(ctx, m.ProjectID, perm.Edit)
}

// NotFound is the 404 of a model that does not exist or is not seen: one body for both.
func NotFound() *auth.Refusal {
	return &auth.Refusal{Status: http.StatusNotFound, Detail: NotFoundDetail}
}

// GetVisible reads a model this person sees, or the 404.
func GetVisible(ctx context.Context, c *perm.Checker, q perm.Querier, id int64) (*Model, *auth.Refusal, error) {
	m, err := Get(ctx, q, id)
	if err != nil {
		return nil, nil, err
	}
	if m == nil {
		return nil, NotFound(), nil
	}
	ok, err := CanSee(ctx, c, m)
	if err != nil {
		return nil, nil, err
	}
	if !ok {
		return nil, NotFound(), nil
	}
	return m, nil, nil
}

// Listed is a model in a list: never its draft, but whether it differs from what is published,
// and the email of whoever published it.
type Listed struct {
	Model
	DraftChanged     bool
	PublishedByEmail *string // the email of PublishedBy; nil when nobody, or the person is gone
	PublishedMode    *string // the mode of the published version (ModeLive or ModeMaterialized); nil when never published
	// Published holds what the published version offers to ask (nil when never published): read from its content, no engine.
	Published *Counts
}

// Counts is what a published version offers: the measures and attributes a question may name (the hidden ones are not
// counted: they are for the model's own formulas) and its row rules.
type Counts struct {
	Measures, Attributes, RowRules int64
}

// CountsOf reads the counts of a version's content; false when it is not a model's JSON.
func CountsOf(content string) (Counts, bool) {
	_, c, ok := Summary(content)
	return c, ok
}

// Summary reads a version's mode and counts with one decoding of its content; the counts are not ok when it is not a
// model's JSON (the mode is then the one ModeOf gives).
func Summary(content string) (string, Counts, bool) {
	var o struct {
		Mode     string `json:"mode"`
		Measures []struct {
			Hidden bool `json:"hidden"`
		} `json:"measures"`
		Attributes []struct {
			Hidden bool `json:"hidden"`
		} `json:"attributes"`
		RowRules []json.RawMessage `json:"row_rules"`
	}
	if json.Unmarshal([]byte(content), &o) != nil {
		return ModeOf(content), Counts{}, false
	}
	mode := ModeLive
	if o.Mode == ModeMaterialized {
		mode = ModeMaterialized
	}
	c := Counts{RowRules: int64(len(o.RowRules))}
	for _, m := range o.Measures {
		if !m.Hidden {
			c.Measures++
		}
	}
	for _, a := range o.Attributes {
		if !a.Hidden {
			c.Attributes++
		}
	}
	return mode, c, true
}

// Visible lists the models this person sees (in `projects` when not nil), by name; never a draft.
func Visible(ctx context.Context, c *perm.Checker, q perm.Querier, projects []int64) ([]Listed, error) {
	admin, err := c.IsAdmin(ctx)
	if err != nil {
		return nil, err
	}
	where, args := "", []any{}
	switch {
	case admin && projects != nil:
		where, args = ` WHERE m.project_id = ANY($1)`, []any{projects}
	case !admin:
		readable, err := c.Readable(ctx)
		if err != nil {
			return nil, err
		}
		if projects != nil {
			only := map[int64]bool{}
			for _, p := range projects {
				if readable[p] {
					only[p] = true
				}
			}
			readable = only
		}
		if len(readable) == 0 {
			return nil, nil
		}
		where, args = ` WHERE m.project_id = ANY($1)`, []any{perm.Sorted(readable)}
	}
	// the draft is compared in the database, so that no list carries a draft
	rows, err := q.Query(ctx, `SELECT m.id, m.name, m.description, m.project_id, m.owner_id, m.published_version, m.published_by,
		m.materialized_datasource_id, m.run_schedule, m.run_scheduled_by, m.next_run_at, m.last_check, m.created_at,
		m.updated_at, m.published_version IS NULL OR v.content IS DISTINCT FROM m.draft, u.email,
		v.content
		FROM semantic_models m LEFT JOIN semantic_model_versions v ON v.model_id = m.id AND v.version = m.published_version
		LEFT JOIN users u ON u.id = m.published_by`+where+` ORDER BY m.name, m.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Listed
	for rows.Next() {
		var l Listed
		var published *string
		if err := rows.Scan(&l.ID, &l.Name, &l.Description, &l.ProjectID, &l.OwnerID, &l.PublishedVersion, &l.PublishedBy,
			&l.MaterializedDatasourceID, &l.RunSchedule, &l.RunScheduledBy, &l.NextRunAt, &l.LastCheck, &l.CreatedAt,
			&l.UpdatedAt, &l.DraftChanged, &l.PublishedByEmail, &published); err != nil {
			return nil, err
		}
		// the mode is read in Go, not cast in SQL: a text Go accepts (an unpaired \ud800 in a
		// description) is one Postgres's jsonb refuses, and one model would have failed every list
		if published != nil {
			mode, c, ok := Summary(*published)
			l.PublishedMode = &mode
			if ok {
				l.Published = &c
			}
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// DraftChanged says whether a model's draft is not what its published version holds (a model
// never published has a draft that is changed).
func DraftChanged(ctx context.Context, q perm.Querier, m *Model) (bool, error) {
	if m.PublishedVersion == nil {
		return true, nil
	}
	v, err := GetVersion(ctx, q, m.ID, *m.PublishedVersion)
	if err != nil || v == nil {
		return true, err
	}
	return v.Content != m.Draft, nil
}
