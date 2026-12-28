package semanticmodels

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/copynames"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/protected"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/trash"
)

// NotePublished is the note of a version: a stable English code the interface translates.
const NotePublished = "published"

// ErrNotFound: the model, or the version asked for, is not there (deleted meanwhile).
var ErrNotFound = errors.New("semantic models: not found")

// ErrMoved: the model left the folder the caller's rights were checked on, between that check
// and the row lock (409: try again, the rights are checked on the folder it is in now).
var ErrMoved = errors.New(MovedDetail)

// MovedDetail is what ErrMoved answers.
const MovedDetail = "The model was moved meanwhile: try again"

// lockIn locks the model's row and checks it is still in `folder`, the folder the caller's
// rights were checked on (0: no folder to check, for the store's own callers).
func lockIn(ctx context.Context, tx pgx.Tx, id, folder int64) (*Model, error) {
	m, err := Scan(tx.QueryRow(ctx, `SELECT `+Columns+` FROM semantic_models WHERE id = $1 FOR UPDATE`, id))
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if folder != 0 && m.ProjectID != folder {
		return nil, ErrMoved
	}
	return m, nil
}

// Stale is a save, or a publish, made on a draft that is no longer the one the person opened:
// someone saved another meanwhile (409). Current is the hash of the draft now.
type Stale struct {
	Current string
}

func (s *Stale) Error() string {
	return "The draft was saved by someone else meanwhile: reload to see it"
}

// DraftHash is what a client sends back with a draft it saves, to say which draft it opened.
func DraftHash(draft string) string {
	sum := sha256.Sum256([]byte(draft))
	return hex.EncodeToString(sum[:])
}

// Prepare reads a model as the browser sent it and gives what a draft or a version stores: its
// JSON, compact. The shape is checked (Check), then what it names in the catalog against what
// `c`, the person who saves, may read and write (CheckAccess); everything wrong is one
// *Refused. A draft may have no table yet, a model about to be published needs its facts.
func Prepare(ctx context.Context, c *perm.Checker, q perm.Querier, raw []byte, publish bool) ([]byte, *Definition, error) {
	def, problems := Check(raw, publish)
	if len(problems) == 0 {
		var err error
		if problems, err = CheckAccess(ctx, c, q, def); err != nil {
			return nil, nil, err
		}
	}
	if len(problems) > 0 {
		return nil, nil, &Refused{Problems: problems}
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, raw); err != nil {
		return nil, nil, err
	}
	return compact.Bytes(), def, nil
}

// DB is the pool the store writes through.
type DB interface {
	perm.Querier
	Begin(ctx context.Context) (pgx.Tx, error)
}

// Store writes models and their versions.
type Store struct {
	DB DB
}

// NewModel is a model to create in a folder; its draft is what Prepare gave (Skeleton: none).
type NewModel struct {
	ProjectID   int64
	Name        string
	Description string
	Draft       []byte
}

// Create writes a model with its draft and no version: nothing is published yet. The name is
// the caller's to check (free in its folder: a clash is the database's unique error,
// copynames.Clash).
func (s *Store) Create(ctx context.Context, in NewModel, userID int64) (*Model, error) {
	var out *Model
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		now := time.Now().UTC()
		var id int64
		if err := tx.QueryRow(ctx, `INSERT INTO semantic_models (name, description, project_id, owner_id, draft, created_at,
			updated_at) VALUES ($1, $2, $3, $4, $5, $6, $6) RETURNING id`,
			in.Name, in.Description, in.ProjectID, userID, string(in.Draft), now).Scan(&id); err != nil {
			return err
		}
		var err error
		out, err = Get(ctx, tx, id)
		return err
	})
	return out, err
}

// Changes is what an update does to a model: the fields that are not nil, only those the
// request sent (a field rewritten with the value read before the lock would undo a change made
// meanwhile). A draft is saved with the hash of the draft the person opened (BaseHash). Folder
// is the folder the caller's rights were checked on (0: not checked).
type Changes struct {
	Folder      int64
	Name        *string
	Description *string
	ProjectID   *int64
	Draft       []byte
	BaseHash    string
	// After runs in the transaction, once the row is written, when the name, the description or the folder
	// changed (not for a draft alone): it gets the model as it was and as it is. Git's queue is written there.
	After func(ctx context.Context, tx pgx.Tx, before, after *Model) error
}

// Updated is what an update did.
type Updated struct {
	Model *Model
	// DraftWritten is false when the draft sent was the draft there was: nothing was stored.
	DraftWritten bool
}

// Update renames, describes, moves and saves a draft in one transaction, under the model's
// row lock. A draft sent over one that is not the one the person opened is *Stale.
func (s *Store) Update(ctx context.Context, id int64, ch Changes) (*Updated, error) {
	out := &Updated{}
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		m, err := lockIn(ctx, tx, id, ch.Folder)
		if err != nil {
			return err
		}
		name, description, project, draft := m.Name, m.Description, m.ProjectID, m.Draft
		if ch.Name != nil {
			name = *ch.Name
		}
		if ch.Description != nil {
			description = *ch.Description
		}
		if ch.ProjectID != nil {
			project = *ch.ProjectID
		}
		if ch.Draft != nil && string(ch.Draft) != m.Draft {
			if ch.BaseHash != DraftHash(m.Draft) {
				return &Stale{Current: DraftHash(m.Draft)}
			}
			draft, out.DraftWritten = string(ch.Draft), true
		}
		if name != m.Name || description != m.Description || project != m.ProjectID || out.DraftWritten {
			if _, err := tx.Exec(ctx, `UPDATE semantic_models SET name = $2, description = $3, project_id = $4, draft = $5,
				updated_at = $6 WHERE id = $1`, id, name, description, project, draft, time.Now().UTC()); err != nil {
				return err
			}
		}
		out.Model, err = Get(ctx, tx, id)
		if err != nil {
			return err
		}
		if ch.After != nil && (name != m.Name || description != m.Description || project != m.ProjectID) {
			return ch.After(ctx, tx, m, out.Model)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Published is what a publish did.
type Published struct {
	Model *Model
	// Written is false when the draft is what the published version already holds: no version
	// is made.
	Written bool
	Version int64
}

// Publish freezes `draft`, the draft the caller checked, as the next version and makes it the
// one consumers use, with `userID` as the authority it reads with; `folder` is the folder the
// caller's rights were checked on (0: not checked). Under the model's row lock,
// a draft that is no longer `draft` is *Stale: what was checked is not what would be
// published. A draft equal to the published version's writes nothing.
func (s *Store) Publish(ctx context.Context, id, folder int64, draft string, userID int64, note string) (*Published, error) {
	return s.PublishChecked(ctx, id, folder, draft, userID, note, nil)
}

// PublishChecked is Publish that also writes what the check before it found, in the same
// transaction: `check` becomes the `published` part of last_check, for the version that results
// (the one just made, or the one already published when the draft is what it holds). Two
// publications at once leave the warnings of the version that won.
func (s *Store) PublishChecked(ctx context.Context, id, folder int64, draft string, userID int64, note string, check *CheckPart) (*Published, error) {
	return s.PublishCheckedIn(ctx, id, folder, draft, userID, note, check, nil)
}

// PublishCheckedIn is PublishChecked with `after`, which runs in the same transaction when a version was made (not
// when the draft was what the caller had already published): the commit of the publication in Git's queue is written
// there, so that no publication is without it.
func (s *Store) PublishCheckedIn(ctx context.Context, id, folder int64, draft string, userID int64, note string, check *CheckPart,
	after func(ctx context.Context, tx pgx.Tx, p *Published) error) (*Published, error) {
	out := &Published{}
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		m, err := lockIn(ctx, tx, id, folder)
		if err != nil {
			return err
		}
		if m.Draft != draft {
			return &Stale{Current: DraftHash(m.Draft)}
		}
		// a version that is not materialized has no table to write: its schedule goes with the publication
		if !MaterializedContent(draft) {
			if err := stopSchedule(ctx, tx, id); err != nil {
				return err
			}
		}
		if m.PublishedVersion != nil {
			out.Version = *m.PublishedVersion
			v, err := GetVersion(ctx, tx, id, out.Version)
			if err != nil {
				return err
			}
			if v != nil && v.Content == draft && m.PublishedBy != nil && *m.PublishedBy == userID {
				out.Model = m
				if check != nil {
					check.Version, check.DraftHash = &out.Version, ""
					if err := writeCheck(ctx, tx, m, check); err != nil {
						return err
					}
					out.Model, err = Get(ctx, tx, id)
				}
				return err
			}
			// the same text published by someone else is a new version: the authority changes
		}
		var last int64
		if err := tx.QueryRow(ctx, `SELECT coalesce(max(version), 0) FROM semantic_model_versions WHERE model_id = $1`, id).Scan(&last); err != nil {
			return err
		}
		out.Version, out.Written = last+1, true
		now := time.Now().UTC()
		if _, err := tx.Exec(ctx, `INSERT INTO semantic_model_versions (model_id, version, content, note, created_at, created_by)
			VALUES ($1, $2, $3, $4, $5, $6)`, id, out.Version, draft, note, now, userID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE semantic_models SET published_version = $2, published_by = $3, updated_at = $4 WHERE id = $1`,
			id, out.Version, userID, now); err != nil {
			return err
		}
		if check != nil {
			check.Version, check.DraftHash = &out.Version, ""
			if err := writeCheck(ctx, tx, m, check); err != nil {
				return err
			}
		}
		out.Model, err = Get(ctx, tx, id)
		if err != nil {
			return err
		}
		if after != nil {
			return after(ctx, tx, out)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Restore puts a version's content into the draft, as it was published: the published version
// stays what it was until the draft is published. Nothing is checked again here (a person
// who may not read a datasource of an old version meets it when they publish). `folder` is the
// folder the caller's rights were checked on (0: not checked).
func (s *Store) Restore(ctx context.Context, id, folder, from int64) (*Model, error) {
	var out *Model
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := lockIn(ctx, tx, id, folder); err != nil {
			return err
		}
		v, err := GetVersion(ctx, tx, id, from)
		if err != nil {
			return err
		}
		if v == nil {
			return ErrNotFound
		}
		tag, err := tx.Exec(ctx, `UPDATE semantic_models SET draft = $2, updated_at = $3 WHERE id = $1`, id, v.Content, time.Now().UTC())
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrNotFound
		}
		out, err = Get(ctx, tx, id)
		return err
	})
	return out, err
}

// Duplicate copies a model into its own folder under the first free copy name
// (copynames.Free): the copy has the source's draft and is not published, with no version,
// no datasource written and no schedule: it is a model of its own to be published by whoever
// made it. Its draft is live, with no output of its own (copyDraft): two models writing
// one datasource of one name in one folder would clash. A name taken at the same moment is the database's unique error (copynames.Clash).
func (s *Store) Duplicate(ctx context.Context, src *Model, userID int64) (*Model, error) {
	var out *Model
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		m, err := Get(ctx, tx, src.ID)
		if err != nil {
			return err
		}
		if m == nil {
			return ErrNotFound
		}
		name, err := copynames.Free(ctx, tx, "semantic_models", m.ProjectID, m.Name)
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		var id int64
		if err := tx.QueryRow(ctx, `INSERT INTO semantic_models (name, description, project_id, owner_id, draft, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $6) RETURNING id`, name, m.Description, m.ProjectID, userID, copyDraft(m.Draft), now).Scan(&id); err != nil {
			return err
		}
		out, err = Get(ctx, tx, id)
		return err
	})
	return out, err
}

// DeleteKeeping removes a model and its versions in one transaction, with what it removes kept
// by the keeper `open` gives for the transaction (docs/specs/trash-versioned.md); `folder` is
// the folder the caller's rights were checked on (0: not checked). The runs
// that name it stay in the history, no longer attached to it (and attached again by a
// restore).
func (s *Store) DeleteKeeping(ctx context.Context, id, folder int64, open func(context.Context, pgx.Tx) (*trash.Keeper, error)) error {
	return s.inTx(ctx, func(tx pgx.Tx) error {
		// the row lock first, as every other write: a publish running meanwhile would add a
		// version after the versions were removed, and the model's delete would then fail
		if _, err := lockIn(ctx, tx, id, folder); err != nil {
			return err
		}
		keep, err := open(ctx, tx)
		if err != nil {
			return err
		}
		if _, err := keep.Cut(ctx, "runs", "semantic_model_id", `semantic_model_id = $1`, id); err != nil {
			return err
		}
		if _, err := keep.Delete(ctx, "semantic_model_versions", `model_id = $1`, id); err != nil {
			return err
		}
		n, err := keep.Delete(ctx, "semantic_models", `id = $1`, id)
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrNotFound
		}
		return keep.Close(ctx)
	})
}

func (s *Store) inTx(ctx context.Context, f func(pgx.Tx) error) error {
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if err := f(tx); err != nil {
		return err
	}
	err = tx.Commit(ctx)
	if err == nil {
		protected.Invalidate() // a publication, a delete or a restore changes which tables are protected
	}
	return err
}

// OnlyMaterialized are the keys of a definition that only a materialized model has: its output and the aggregates written
// with it. A model turned live leaves them all, or it could be neither asked nor published.
var OnlyMaterialized = []string{"materialized", "aggregates", "auto_aggregates"}

// copyDraft is a duplicate's draft: the source's, live and with no output. A draft that does
// not read as an object (it always does: it was checked when saved) is copied as it is.
func copyDraft(draft string) string {
	var o map[string]json.RawMessage
	if err := json.Unmarshal([]byte(draft), &o); err != nil || o == nil {
		return draft
	}
	before := len(o)
	for _, k := range OnlyMaterialized {
		delete(o, k)
	}
	if mode, ok := o["mode"]; len(o) == before && (!ok || string(mode) == `"live"`) {
		return draft
	}
	o["mode"] = json.RawMessage(`"live"`)
	out, err := json.Marshal(o)
	if err != nil {
		return draft
	}
	return string(out)
}
