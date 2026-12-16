package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/audit"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/cron"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/dataapis"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/db"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/protected"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyd"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/server"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/trash"
)

// The trash (docs/specs/trash-core.md): what a deletion opens its item with, and the three
// routes an administrator has on it. The deletions themselves stay in their handlers.

func init() {
	register("trash", func(d *Deps) []server.Route {
		return []server.Route{
			{Method: http.MethodGet, Pattern: "/trash", Handler: adminRole(d, "/trash", false, listTrash(d))},
			// for how long a deletion can be taken back: what the dialog of a deletion tells everybody
			{Method: http.MethodGet, Pattern: "/trash/days", Handler: server.Authed(d.Auth, "/trash/days",
				func(w http.ResponseWriter, _ *http.Request, _ *auth.Principal) {
					server.JSON(w, http.StatusOK, trashDaysOut{Days: d.trashDays()})
				})},
			{Method: http.MethodPost, Pattern: "/trash/{item_id}/restore", Handler: adminRole(d, "/trash/{item_id}/restore", true, restoreTrash(d))},
			{Method: http.MethodDelete, Pattern: "/trash/{item_id}", Handler: adminRole(d, "/trash/{item_id}", true, purgeTrash(d))},
		}
	})
}

// blobGrace is blob_deletion_grace_seconds: how long after nothing points at a file any more
// it is deleted, beyond the longest life of a run that may still read it.
func (d *Deps) blobGrace() time.Duration {
	return time.Duration(d.Panel.RunStaleTimeout()+600) * time.Second
}

// trashFileReason is how the queue of the files to delete names the file of a deleted
// datasource: by it a restore takes the file out of the queue.
func trashFileReason(datasource int64) string {
	return "datasource " + strconv.FormatInt(datasource, 10) + " deleted"
}

// trashRestored is what a restore does beyond the catalog's rows, in its transaction. A
// datasource's file leaves the queue of the files to delete; one that is no longer queued was
// deleted, and the datasource cannot come back without it.
func (d *Deps) trashRestored(ctx context.Context, tx pgx.Tx, back *trash.Listed) (*trash.Refusal, error) {
	if back.Kind == "data_api" {
		return d.dataAPIRestored(ctx, tx, back)
	}
	if back.Kind == "semantic_model" {
		// its aggregate files leave the queue; ones already deleted are rewritten by the next run
		_, err := tx.Exec(ctx, `DELETE FROM pending_blob_deletions WHERE reason = $1`, semanticFilesReason(back.ObjectID))
		return nil, err
	}
	if back.Kind == "flow" {
		// its tests' rows stay in the storage
		_, err := tx.Exec(ctx, `DELETE FROM pending_blob_deletions WHERE reason = $1`, flowTestsReason(back.ObjectID))
		return nil, err
	}
	if back.Kind != "datasource" {
		return nil, nil
	}
	// its contract's notices go through a connection no key ties to it: one deleted after the
	// datasource (nothing held it any more) is, in the trash, restored first; gone for good,
	// the contract comes back without it, as a flow's notices do
	var notices *int64
	err := tx.QueryRow(ctx, `SELECT c.notify_connection_id FROM data_contracts c WHERE c.datasource_id = $1 AND c.notify_connection_id IS NOT NULL
		AND NOT EXISTS (SELECT 1 FROM connections x WHERE x.id = c.notify_connection_id)`, back.ObjectID).Scan(&notices)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if notices != nil {
		var name string
		err := tx.QueryRow(ctx, `SELECT name FROM trash_items WHERE kind = 'connection' AND object_id = $1`, *notices).Scan(&name)
		if err == nil {
			return &trash.Refusal{Status: http.StatusConflict,
				Detail: fmt.Sprintf("The connection «%s» it needs is in the trash: restore it first", name)}, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `UPDATE data_contracts SET notify_connection_id = NULL WHERE datasource_id = $1`, back.ObjectID); err != nil {
			return nil, err
		}
	}
	var key string
	if err := tx.QueryRow(ctx, `SELECT key FROM datasources WHERE id = $1`, back.ObjectID).Scan(&key); err != nil {
		return nil, err
	}
	tag, err := tx.Exec(ctx, `DELETE FROM pending_blob_deletions WHERE reason = $1`, trashFileReason(back.ObjectID))
	if err != nil {
		return nil, err
	}
	if key != "" && tag.RowsAffected() == 0 {
		return &trash.Refusal{Status: http.StatusConflict, Detail: "It cannot be restored: its file has already been deleted from the storage"}, nil
	}
	return nil, nil
}

// dataAPIRestored holds a data API that comes back to the installation's two ceilings, as its
// creation and its activation are: the most data APIs, and the most pods of the active ones.
func (d *Deps) dataAPIRestored(ctx context.Context, tx pgx.Tx, back *trash.Listed) (*trash.Refusal, error) {
	n, err := dataapis.Count(ctx, tx)
	if err != nil {
		return nil, err
	}
	if n > d.Config.DataAPI.MaxAPIs {
		return &trash.Refusal{Status: http.StatusConflict, Detail: fmt.Sprintf(
			"The installation has its most data APIs (%d): delete one first", d.Config.DataAPI.MaxAPIs)}, nil
	}
	var state, runtime string
	if err := tx.QueryRow(ctx, `SELECT state, runtime FROM data_apis WHERE id = $1`, back.ObjectID).Scan(&state, &runtime); err != nil {
		return nil, err
	}
	if state != dataapis.Active {
		return nil, nil
	}
	var rt dataapis.Runtime
	_ = json.Unmarshal([]byte(runtime), &rt)
	no, err := checkDataAPIPods(ctx, d, tx, back.ObjectID, rt)
	if err != nil || no == nil {
		return nil, err
	}
	return &trash.Refusal{Status: no.status, Detail: no.text + ". Pause another data API, or restore this one after"}, nil
}

// trashUserRules is what deleting a user does to the rows of the tables the trash keeps, for
// a restore to do it to the rows kept meanwhile: the tables whose rows go with the user (by
// the column that names them) and the columns emptied, by table.
func trashUserRules() (gone map[string]string, emptied map[string][]string) {
	emptied = map[string][]string{}
	for _, ref := range userEmptied {
		table, column, _ := strings.Cut(ref, ".")
		emptied[table] = append(emptied[table], column)
	}
	return userRowsGone, emptied
}

// trashPurged is what «delete now» does beyond the item, in its transaction: a datasource's
// file, due at the end of the item's days, becomes due after the grace of always from now.
func (d *Deps) trashPurged(ctx context.Context, tx pgx.Tx, gone *trash.Listed, now time.Time) error {
	reason := ""
	switch gone.Kind {
	case "datasource":
		reason = trashFileReason(gone.ObjectID)
	case "flow":
		reason = flowTestsReason(gone.ObjectID)
	case "semantic_model":
		reason = semanticFilesReason(gone.ObjectID)
	default:
		return nil
	}
	_, err := tx.Exec(ctx, `UPDATE pending_blob_deletions SET delete_after = $2 WHERE reason = $1 AND delete_after > $2`,
		reason, now.UTC().Add(d.blobGrace()))
	return err
}

// trashDays is the setting in force (the environment's, or the one Administration → Settings
// put over it): the days a deleted object can still be restored; 0, the trash is off.
func (d *Deps) trashDays() int64 {
	if d.Panel == nil { // a test's handlers with no panel: the environment's
		return d.Config.Jobs.TrashRetentionDays
	}
	return d.Panel.TrashRetentionDays()
}

// trashOpen starts the deletion of an object in its transaction: the statements run through
// what it answers are kept (or, with the trash off, run bare).
func (d *Deps) trashOpen(ctx context.Context, tx pgx.Tx, by *auth.User, kind string, id int64, name string, folder *int64) (*trash.Keeper, error) {
	it := trash.Item{Kind: kind, ObjectID: id, Name: name, ProjectID: folder}
	if by != nil {
		it.By, it.ByLabel = &by.ID, by.Email
	}
	return trash.Open(ctx, tx, d.trashDays(), time.Now(), db.SchemaRevision, it)
}

type trashOut struct {
	ID        int64     `json:"id"`
	Kind      string    `json:"kind"`
	ObjectID  int64     `json:"object_id"`
	Name      string    `json:"name"`
	ProjectID *int64    `json:"project_id"`
	DeletedBy string    `json:"deleted_by"`
	DeletedAt time.Time `json:"deleted_at"`
	PurgeAt   time.Time `json:"purge_at"`
	KeptRows  int64     `json:"kept_rows"`
	KeptBytes int64     `json:"kept_bytes"`
}

func trashOutOf(l *trash.Listed, email func(string) string) trashOut {
	return trashOut{ID: l.ID, Kind: l.Kind, ObjectID: l.ObjectID, Name: l.Name, ProjectID: l.ProjectID, DeletedBy: email(l.ByLabel),
		DeletedAt: l.DeletedAt.UTC(), PurgeAt: l.PurgeAt.UTC(), KeptRows: l.KeptRows, KeptBytes: l.KeptBytes}
}

// GET /trash?project_id=&kind=&top=: what is in the trash, the newest first. project_id: what
// was in that folder; top=true: what was at the top, in no folder.
func listTrash(d *Deps) adminHandler {
	return func(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
		ctx := r.Context()
		var project *int64
		if raw := strings.TrimSpace(r.URL.Query().Get("project_id")); raw != "" {
			n, err := strconv.ParseInt(raw, 10, 32)
			if err != nil {
				adminDetail(w, http.StatusUnprocessableEntity, "project_id is not a folder's id")
				return
			}
			project = &n
		}
		top := r.URL.Query().Get("top") == "true"
		kind := r.URL.Query().Get("kind")
		if kind != "" && trash.KindOf(kind) == nil {
			adminDetail(w, http.StatusUnprocessableEntity, "kind is not one the trash keeps")
			return
		}
		list, err := trash.List(ctx, d.DB, project, top, kind)
		if err != nil {
			adminFail(d, w, "trash: listing", err)
			return
		}
		email, err := shownEmail(ctx, perm.For(d.DB, &p.User))
		if err != nil {
			adminFail(d, w, "trash: reading the roles", err)
			return
		}
		items := make([]trashOut, 0, len(list))
		for _, l := range list {
			items = append(items, trashOutOf(l, email))
		}
		server.JSON(w, http.StatusOK, trashListOut{Days: d.trashDays(), Items: items})
	}
}

func trashItemID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("item_id"), 10, 32)
	if err != nil || id <= 0 {
		adminDetail(w, http.StatusNotFound, "Not in the trash")
		return 0, false
	}
	return id, true
}

// trashRestoreIn is the body of a restore (named so that the reference draws its schema from it).
type trashRestoreIn struct {
	Name *string `json:"name"`
}

// POST /trash/{item_id}/restore, with {"name": …} or nothing: the object back as it was.
func restoreTrash(d *Deps) adminHandler {
	return func(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
		ctx := r.Context()
		id, ok := trashItemID(w, r)
		if !ok {
			return
		}
		var in trashRestoreIn
		if err := decodeJSON(r, &in); err != nil && !errors.Is(err, io.EOF) {
			adminDetail(w, http.StatusUnprocessableEntity, "The request is not valid JSON")
			return
		}
		gone, emptied := trashUserRules()
		o := trash.Options{Now: time.Now(), GoneWithUser: gone, EmptiedWithUser: emptied,
			NextFire: func(spec string, after time.Time) (time.Time, bool) {
				n, err := cron.NextFire(spec, after, d.Panel.AppTimezone())
				return n, err == nil
			}}
		if in.Name != nil {
			// no kind takes a longer name (200 is the longest any of their forms accepts)
			o.Name = strings.TrimSpace(*in.Name)
			if n := len([]rune(o.Name)); n == 0 || n > 200 {
				adminDetail(w, http.StatusUnprocessableEntity, "The name must have from 1 to 200 characters")
				return
			}
		}
		var back *trash.Listed
		var refusal *trash.Refusal
		// a restore that has begun ends, whatever becomes of the request: a long history takes
		// longer to put back than a proxy may wait, and half a restore is none
		ctx = context.WithoutCancel(ctx)
		q := d.req(w, r, p)
		q.ctx = ctx
		err := pgx.BeginFunc(ctx, d.DB, func(tx pgx.Tx) error {
			// first: a flow's file in Git is queued in this transaction, in order
			if err := gitQueueLocked(ctx, tx); err != nil {
				return err
			}
			var err error
			if back, refusal, err = trash.Restore(ctx, tx, id, o); err != nil {
				return err
			}
			if refusal == nil {
				refusal, err = d.trashRestored(ctx, tx, back)
			}
			if err == nil && refusal == nil && back.Kind == "flow" {
				err = q.gitRestoredTx(tx, back.ObjectID)
			}
			if err == nil && refusal == nil && back.Kind == "semantic_model" {
				err = q.gitModelRestoredTx(tx, back.ObjectID)
			}
			if err != nil {
				return err
			}
			if refusal != nil {
				return errRollback
			}
			return nil
		})
		if refusal != nil {
			adminDetail(w, refusal.Status, refusal.Detail)
			return
		}
		if err != nil {
			adminFail(d, w, "trash: restoring", err)
			return
		}
		protected.Invalidate() // a model back, or a datasource back, changes which tables are protected
		kind := trash.KindOf(back.Kind)
		detail := pyjson.Object{{Key: "deleted_by", Value: back.ByLabel}}
		if o.Name != "" {
			detail = append(detail, pyjson.KV{Key: "renamed", Value: true})
		}
		audit.Record(ctx, d.DB, d.Log, audit.Event{Actor: &p.User, Action: kind.Audit + ".restore", TargetType: &kind.Name,
			TargetID: &back.ObjectID, TargetLabel: &back.Name, Detail: detail})
		// what it reads that is itself in the trash: restored all the same, and named
		missing, err := trashStillMissing(ctx, d, back)
		if err != nil {
			d.Log.Error("trash: what the restored object still misses", "kind", back.Kind, "id", back.ObjectID, "err", err)
			missing = []trashMissing{}
		}
		server.JSON(w, http.StatusOK, trashRestoredOut{Kind: back.Kind, ObjectID: back.ObjectID, Name: back.Name,
			ProjectID: back.ProjectID, Missing: missing})
	}
}

// trashMissing is an object in the trash that a restored one reads.
type trashMissing struct {
	Kind     string `json:"kind"`
	ObjectID int64  `json:"object_id"`
	Name     string `json:"name"`
}

// trashReadKinds is, for what a report's or dashboard's dataset may read (pointsTo), the kind
// the trash keeps it as.
var trashReadKinds = map[string]string{"sql_script": "sql_script", "view": "saved_view", "datasource": "datasource", "connection": "connection",
	"semantic_model": "semantic_model"}

// trashStillMissing is what a restored report or dashboard reads, in the version it is on,
// that is in the trash: deleted after it, when nothing held it any more.
func trashStillMissing(ctx context.Context, d *Deps, back *trash.Listed) ([]trashMissing, error) {
	out := []trashMissing{}
	k := shareKind(back.Kind)
	if k == nil {
		return out, nil
	}
	var content string
	err := d.DB.QueryRow(ctx, `SELECT v.content FROM `+k.Table+` o JOIN `+k.Versions+` v ON o.id = v.`+k.FK+` AND o.current_version = v.version
		WHERE o.id = $1`, back.ObjectID).Scan(&content)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	parsed, err := pyd.LoadsStr(content)
	if err != nil {
		return out, nil
	}
	def, ok := parsed.(*pyd.Object)
	if !ok {
		return out, nil
	}
	datasets, _ := def.Get("datasets")
	list, _ := datasets.([]any)
	seen := map[string]bool{}
	for _, e := range list {
		ds, ok := e.(*pyd.Object)
		if !ok {
			continue
		}
		src, _ := ds.Get("source")
		so, ok := src.(*pyd.Object)
		if !ok {
			continue
		}
		sourceKind, _ := so.Get("kind")
		for reads, to := range pointsTo {
			id, isInt := 0, false
			if v, _ := so.Get(to[1]); sourceKind == to[0] {
				if n, ok := v.(int64); ok {
					id, isInt = int(n), true
				}
			}
			key := trashReadKinds[reads] + " " + strconv.Itoa(id)
			if !isInt || seen[key] {
				continue
			}
			seen[key] = true
			var name string
			err := d.DB.QueryRow(ctx, `SELECT name FROM trash_items WHERE kind = $1 AND object_id = $2`, trashReadKinds[reads], id).Scan(&name)
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				return nil, err
			}
			out = append(out, trashMissing{Kind: trashReadKinds[reads], ObjectID: int64(id), Name: name})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Kind < out[j].Kind || (out[i].Kind == out[j].Kind && out[i].ObjectID < out[j].ObjectID)
	})
	return out, nil
}

// DELETE /trash/{item_id}: gone for good now, before its days end.
func purgeTrash(d *Deps) adminHandler {
	return func(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
		ctx := r.Context()
		id, ok := trashItemID(w, r)
		if !ok {
			return
		}
		var gone *trash.Listed
		err := pgx.BeginFunc(ctx, d.DB, func(tx pgx.Tx) error {
			var err error
			if gone, err = trash.Purge(ctx, tx, id); err != nil || gone == nil {
				return err
			}
			return d.trashPurged(ctx, tx, gone, time.Now())
		})
		if err != nil {
			adminFail(d, w, "trash: deleting for good", err)
			return
		}
		if gone == nil {
			adminDetail(w, http.StatusNotFound, "Not in the trash")
			return
		}
		auditPurge(ctx, d, &p.User, gone, "administrator")
		adminNone(w)
	}
}

// auditPurge records that an item left the trash for good: by an administrator, or by the end
// of its days.
func auditPurge(ctx context.Context, d *Deps, actor *auth.User, gone *trash.Listed, by string) {
	label := ""
	if actor == nil {
		label = "scheduler"
	}
	audit.Record(ctx, d.DB, d.Log, audit.Event{Actor: actor, ActorLabel: label, Action: "trash.purge", TargetType: &gone.Kind,
		TargetID: &gone.ObjectID, TargetLabel: &gone.Name,
		Detail: pyjson.Object{{Key: "by", Value: by}, {Key: "deleted_by", Value: gone.ByLabel}, {Key: "deleted_at", Value: gone.DeletedAt.UTC().Format(time.RFC3339)}}})
}

// sweepTrash is the scheduler's round on the trash: the items whose days ended are gone.
func sweepTrash(ctx context.Context, d *Deps, now time.Time) (int, error) {
	gone, err := trash.Sweep(ctx, d.DB, now)
	if err != nil {
		return 0, err
	}
	for _, g := range gone {
		auditPurge(ctx, d, nil, g, "days")
	}
	return len(gone), nil
}
