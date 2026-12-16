package semanticmodels

// What a question and a check need of the catalog (docs/specs/semantic-models.md, «Asking a
// question»): every datasource a model names, as the version it has now (the bucket and the key
// of its parquet), read by a person whose rights decide which of them exist. The person is
// whoever asks, or whoever published the version: the caller picks the checker.

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/protected"
)

// Source is a datasource as the engine reads it: where its current version is.
type Source struct {
	ID        int64
	Name      string
	ProjectID int64
	Bucket    string
	Key       string
	Columns   string // the datasource's columns, JSON as the catalog keeps them
}

// Resolved is what a model names, as sources.
type Resolved struct {
	Tables      map[string]Source // by alias, the facts' too
	Permissions []Source          // of each row rule, in order
	Sources     []Source          // each datasource once, in the order the model names them
}

// Gap is something the model names that this person cannot have: a datasource that does not
// exist or that they may not read (said alike), or one with no data yet.
type Gap struct {
	Ref    DatasourceRef
	Name   string // the datasource's, known only when NoData: the person reads it
	NoData bool
}

// lookup reads the datasources of `ids`, those the checker's person may read; the rest are not
// in the answer.
func lookup(ctx context.Context, c *perm.Checker, q perm.Querier, ids []int64) (map[int64]Source, error) {
	out := map[int64]Source{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT id, name, project_id, bucket, key, columns FROM datasources WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	var found []Source
	for rows.Next() {
		var s Source
		var bucket, key, columns *string
		if err := rows.Scan(&s.ID, &s.Name, &s.ProjectID, &bucket, &key, &columns); err != nil {
			rows.Close()
			return nil, err
		}
		s.Bucket, s.Key, s.Columns = deref(bucket), deref(key), deref(columns)
		found = append(found, s)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// the table of a model with row rules is read directly only by whoever has «*» in them: for the others, it is not there
	hidden, err := protected.Hidden(ctx, q, c.User(), ids)
	if err != nil {
		return nil, err
	}
	may := map[int64]bool{}
	for _, s := range found {
		if hidden[s.ID] {
			continue
		}
		ok, known := may[s.ProjectID]
		if !known {
			var err error
			if ok, err = c.Has(ctx, s.ProjectID, perm.View); err != nil {
				return nil, err
			}
			may[s.ProjectID] = ok
		}
		if ok {
			out[s.ID] = s
		}
	}
	return out, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// Resolve gives every datasource a model names (the facts, the dimensions, the permissions of
// its row rules) as the current version of each, for the person `c` stands for. What they may
// not have comes back as gaps, and then the sources are not complete.
func Resolve(ctx context.Context, c *perm.Checker, q perm.Querier, def *Definition) (*Resolved, []Gap, error) {
	refs := def.Datasources()
	ids := make([]int64, 0, len(refs))
	for _, r := range refs {
		ids = append(ids, r.ID)
	}
	have, err := lookup(ctx, c, q, ids)
	if err != nil {
		return nil, nil, err
	}
	out := &Resolved{Tables: map[string]Source{}, Permissions: make([]Source, len(def.RowRules))}
	var gaps []Gap
	seen := map[int64]bool{}
	for _, r := range refs {
		s, ok := have[r.ID]
		switch {
		case !ok:
			gaps = append(gaps, Gap{Ref: r})
			continue
		case s.Bucket == "" || s.Key == "":
			gaps = append(gaps, Gap{Ref: r, Name: s.Name, NoData: true})
			continue
		}
		if r.Rule > 0 {
			out.Permissions[r.Rule-1] = s
		} else {
			out.Tables[r.Alias] = s
		}
		if !seen[s.ID] {
			seen[s.ID] = true
			out.Sources = append(out.Sources, s)
		}
	}
	return out, gaps, nil
}

// SchemaOf reads the columns of a datasource as the engine takes them in `tables` ([{name, dtype}]:
// the catalog keeps the engine's own ColumnInfo, so the engine need not read the schema of the
// table at every question); false when the catalog's text does not read so.
func SchemaOf(s Source) ([]map[string]string, bool) {
	var cols []struct {
		Name  string `json:"name"`
		Dtype string `json:"dtype"`
	}
	if json.Unmarshal([]byte(s.Columns), &cols) != nil || len(cols) == 0 {
		return nil, false
	}
	out := make([]map[string]string, 0, len(cols))
	for _, c := range cols {
		if c.Name == "" || c.Dtype == "" {
			return nil, false
		}
		out = append(out, map[string]string{"name": c.Name, "dtype": c.Dtype})
	}
	return out, true
}

// ── the last check ────────────────────────────────────────────────────────────

// LastCheck is what `semantic_models.last_check` holds: what the last checks that looked at the
// keys found, kept on the model so that every answer can carry it without a scan. There are two
// parts, so that a check of the draft never wipes out the warnings of what is published:
//
//	{"published": {"checked_at": "2026-12-12T10:00:00",  when (UTC, no zone)
//	               "version": 3,                         the published version checked: only a check of
//	                                                     the version that is published writes this part
//	               "checked": 2,                         how many dimensions were scanned
//	               "tables": [{"table": "customer", "on": [["customer_id","id"]], "repeated_keys": 4,
//	                           "max_repeat": 3, "rows": 9}],   only the dimensions whose key repeats
//	               "warnings": [{"code": "key_repeats", "table": "customer", "message": "…"}]},
//	 "draft":     {"checked_at": …, "draft_hash": "…",  the draft checked: a draft saved since is not it
//	               "checked": …, "tables": […], "warnings": […]}}
//
// A part is null until it has been checked. The published version's part is written by every
// publication (inside it) and by a check of that version with keys; the draft's by a check of the
// draft with keys.
type LastCheck struct {
	Published *CheckPart `json:"published"`
	Draft     *CheckPart `json:"draft"`
}

// CheckPart is one part of a LastCheck: Version for the published part, DraftHash for the draft's.
type CheckPart struct {
	CheckedAt string            `json:"checked_at"`
	Version   *int64            `json:"version,omitempty"`
	DraftHash string            `json:"draft_hash,omitempty"`
	Checked   int               `json:"checked"`
	Tables    []json.RawMessage `json:"tables"`
	Warnings  []json.RawMessage `json:"warnings"`
}

// ParseLastCheck reads what a model keeps; nil when there is none or it cannot be read.
func ParseLastCheck(raw *string) *LastCheck {
	if raw == nil {
		return nil
	}
	var l LastCheck
	if json.Unmarshal([]byte(*raw), &l) != nil {
		return nil
	}
	return &l
}

// WarningsFor are the warnings an answer carries: those of the published part when it is the
// published version `version` that is asked, those of the draft's when it is the very draft
// `draft` that is asked (version nil).
func (l *LastCheck) WarningsFor(version *int64, draft string) []json.RawMessage {
	if l == nil {
		return nil
	}
	if version != nil {
		if l.Published != nil && l.Published.Version != nil && *l.Published.Version == *version {
			return l.Published.Warnings
		}
		return nil
	}
	if l.Draft != nil && l.Draft.DraftHash != "" && l.Draft.DraftHash == DraftHash(draft) {
		return l.Draft.Warnings
	}
	return nil
}

// NewCheck makes what a check of `version` (nil: the draft `draft`) found, from the engine's
// `keys` and `warnings`.
func NewCheck(at time.Time, version *int64, draft string, keys, warnings []json.RawMessage) *CheckPart {
	l := &CheckPart{CheckedAt: at.UTC().Format("2006-01-02T15:04:05"), Version: version, Checked: len(keys),
		Tables: []json.RawMessage{}, Warnings: []json.RawMessage{}}
	if version == nil {
		l.DraftHash = DraftHash(draft)
	}
	for _, k := range keys {
		var n struct {
			Repeated int64 `json:"repeated_keys"`
		}
		if json.Unmarshal(k, &n) == nil && n.Repeated > 0 {
			l.Tables = append(l.Tables, k)
		}
	}
	if warnings != nil {
		l.Warnings = warnings
	}
	return l
}

// writeCheck puts a check in its part of the model's last_check (the row is locked by the caller).
func writeCheck(ctx context.Context, tx pgx.Tx, m *Model, c *CheckPart) error {
	last := ParseLastCheck(m.LastCheck)
	if last == nil {
		last = &LastCheck{}
	}
	if c.Version != nil {
		last.Published = c
	} else {
		last.Draft = c
	}
	raw, err := json.Marshal(last)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE semantic_models SET last_check = $2 WHERE id = $1`, m.ID, string(raw))
	return err
}

// SaveCheck writes what a check found on the model (not its updated_at: the model did not change).
// A check of a version is the published part, and only if that version is the one published now
// (false: nothing is written); a check of the draft is the draft's part. The last_check as it is
// now comes back.
func (s *Store) SaveCheck(ctx context.Context, id int64, c *CheckPart) (*LastCheck, bool, error) {
	var out *LastCheck
	written := false
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		m, err := lockIn(ctx, tx, id, 0)
		if err != nil {
			return err
		}
		if c.Version != nil && (m.PublishedVersion == nil || *m.PublishedVersion != *c.Version) {
			out = ParseLastCheck(m.LastCheck)
			return nil
		}
		if err := writeCheck(ctx, tx, m, c); err != nil {
			return err
		}
		written = true
		m, err = Get(ctx, tx, id)
		if err != nil {
			return err
		}
		out = ParseLastCheck(m.LastCheck)
		return nil
	})
	return out, written, err
}
