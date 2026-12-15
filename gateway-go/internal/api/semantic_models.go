package api

// The semantic models (docs/specs/semantic-models.md, piece 1): an object of a folder, as a SQL
// script or a Bayesian model is, with a draft that is edited and versions written once when the
// draft is published. A route of the Go gateway only (no Python twin); the logic is
// internal/semanticmodels, this file is the routes, their permissions and their answers. The
// routes that ask a model a question, run it and schedule it come with the later pieces.
//
// Who sees a model: an administrator, or whoever has VIEW on its folder; whoever does not gets
// the 404 of a model that does not exist. EDIT saves, publishes, renames, moves, restores,
// duplicates and deletes.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/audit"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/copynames"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyd"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/semanticmodels"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/server"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/trash"
)

// smOtherFields is what a body may hold beside the model (name, description, ids): the body is
// bounded to the model's limit plus this.
const smOtherFields = 16 << 10

const smNameClash = "There is already a semantic model with that name in this folder"

func init() {
	register("semantic_models", func(d *Deps) []server.Route {
		route := func(method, pattern string, h func(*Deps, http.ResponseWriter, *http.Request, *auth.Principal)) server.Route {
			return server.Route{Method: method, Pattern: pattern, Handler: server.Authed(d.Auth, pattern,
				func(w http.ResponseWriter, r *http.Request, p *auth.Principal) { h(d, w, r, p) })}
		}
		return []server.Route{
			route(http.MethodGet, "/semantic-models", listSemanticModels),
			route(http.MethodGet, "/projects/{project_id}/semantic-models", listProjectSemanticModels),
			route(http.MethodPost, "/projects/{project_id}/semantic-models", createSemanticModel),
			route(http.MethodGet, "/semantic-models/{model_id}", getSemanticModel),
			route(http.MethodPatch, "/semantic-models/{model_id}", updateSemanticModel),
			route(http.MethodDelete, "/semantic-models/{model_id}", deleteSemanticModel),
			route(http.MethodPost, "/semantic-models/{model_id}/publish", publishSemanticModel),
			route(http.MethodPost, "/semantic-models/{model_id}/duplicate", duplicateSemanticModel),
			route(http.MethodGet, "/semantic-models/{model_id}/export", exportSemanticModel),
			route(http.MethodPost, "/projects/{project_id}/semantic-models/import/plan", planSemanticImport),
			route(http.MethodPost, "/projects/{project_id}/semantic-models/import", importSemanticModel),
			route(http.MethodGet, "/semantic-models/{model_id}/versions", listSemanticModelVersions),
			route(http.MethodGet, "/semantic-models/{model_id}/versions/{version}", getSemanticModelVersion),
			route(http.MethodPost, "/semantic-models/{model_id}/versions/{version}/restore", restoreSemanticModelVersion),
			route(http.MethodGet, "/semantic-models/{model_id}/used-by", semanticUsedBy),
			route(http.MethodGet, "/semantic-models/{model_id}/publish-impact", semanticPublishImpact),
		}
	})
}

func (d *Deps) semanticStore() *semanticmodels.Store { return &semanticmodels.Store{DB: d.DB} }

// ── shapes ────────────────────────────────────────────────────────────────────

// Where a model is in its life: never published, published and not edited since, or edited
// since it was published.
const (
	smStateDraft     = "draft"
	smStatePublished = "published"
	smStateModified  = "modified"
)

type semanticModelOut struct {
	ID               int64  `json:"id"`
	Name             string `json:"name"`
	Description      string `json:"description"`
	ProjectID        int64  `json:"project_id"`
	OwnerID          *int64 `json:"owner_id"`
	State            string `json:"state"`
	PublishedVersion *int64 `json:"published_version"`
	// Mode is the mode of the published version, `live` or `materialized`; null when never published
	Mode                     *string         `json:"mode"`
	PublishedBy              *string         `json:"published_by"`
	MaterializedDatasourceID *int64          `json:"materialized_datasource_id"`
	RunSchedule              *string         `json:"run_schedule"`
	RunScheduledBy           *int64          `json:"run_scheduled_by"`
	NextRunAt                *string         `json:"next_run_at"`
	LastCheck                json.RawMessage `json:"last_check"`
	CreatedAt                string          `json:"created_at"`
	UpdatedAt                string          `json:"updated_at"`
	Editable                 bool            `json:"editable"`
	// What the published version offers to ask, read from its content (null while never published). The hidden measures and
	// attributes are not counted; RowRules counts the model's row rules, and RulesApplyToYou says they are on the person's
	// questions: a rule is a semi-join of every question, closed by default, so there is no one it does not apply to.
	Measures        *int64 `json:"measures"`
	Attributes      *int64 `json:"attributes"`
	RowRules        *int64 `json:"row_rules"`
	RulesApplyToYou *bool  `json:"rules_apply_to_you"`
}

// semanticModelDetail is a model with its draft, and the hash a save of the draft sends back.
type semanticModelDetail struct {
	semanticModelOut
	Model     json.RawMessage `json:"model"`
	DraftHash string          `json:"draft_hash"`
	// Runnable is RUN on the model's folder: who may write the table of a materialized model.
	Runnable bool `json:"runnable"`
}

type semanticVersionListed struct {
	Version   int64   `json:"version"`
	Note      string  `json:"note"`
	CreatedAt string  `json:"created_at"`
	CreatedBy *string `json:"created_by"`
	Published bool    `json:"published"`
}

type semanticVersionOut struct {
	semanticVersionListed
	Model json.RawMessage `json:"model"`
}

// semanticModelStaleOut is the 409 of a save of a draft someone else has saved over.
type semanticModelStaleOut struct {
	Detail    string `json:"detail"`
	DraftHash string `json:"draft_hash"`
}

// semanticModelRefusedOut is the 422 of a model with problems: one per element.
type semanticModelRefusedOut struct {
	Detail   string                   `json:"detail"`
	Problems []semanticmodels.Problem `json:"problems"`
}

// semanticPublishIn is the body of a publication: the hash of the draft the person looked at, if they say.
type semanticPublishIn struct {
	BaseHash *string `json:"base_hash"`
}

// semanticInput is every body the routes read: a field not in the route's table is refused.
type semanticInput struct {
	Name        *string         `json:"name"`
	Description *string         `json:"description"`
	ProjectID   *int64          `json:"project_id"`
	Model       json.RawMessage `json:"model"`
	BaseHash    *string         `json:"base_hash"`
}

// The fields each route reads of semanticInput: any other one is refused (openapi_semantic_models.go
// draws a body type per route, and a test keeps them equal to these lists).
var (
	semanticCreateFields = []string{"name", "description", "model"}
	semanticUpdateFields = []string{"name", "description", "project_id", "model", "base_hash"}
)

func (in *semanticInput) hasModel() bool {
	m := bytes.TrimSpace(in.Model)
	return len(m) > 0 && !bytes.Equal(m, []byte("null"))
}

// ── helpers ───────────────────────────────────────────────────────────────────

// semanticBody reads a body within the model's limit plus the other fields (413 beyond, before
// anything is decoded) and decodes it strictly (an unknown key is a 422). allowed names the
// fields the route takes.
func semanticBody(w http.ResponseWriter, r *http.Request, allowed ...string) (*semanticInput, bool) {
	limit := int64(semanticmodels.MaxBytes + smOtherFields)
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			detail(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("The request is larger than %d bytes", limit))
		} else {
			detail(w, http.StatusBadRequest, "The request could not be read")
		}
		return nil, false
	}
	var in semanticInput
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil || dec.More() {
		detail(w, http.StatusUnprocessableEntity, "The request is not valid JSON, or not of the expected shape")
		return nil, false
	}
	// the database refuses a NUL in a text: a 422 here, not a failure there
	if (in.Name != nil && strings.ContainsRune(*in.Name, 0)) || (in.Description != nil && strings.ContainsRune(*in.Description, 0)) {
		detail(w, http.StatusUnprocessableEntity, "A name or a description cannot hold a NUL character")
		return nil, false
	}
	ok := map[string]bool{}
	for _, a := range allowed {
		ok[a] = true
	}
	for name, present := range map[string]bool{"name": in.Name != nil, "description": in.Description != nil,
		"project_id": in.ProjectID != nil, "model": len(in.Model) > 0, "base_hash": in.BaseHash != nil} {
		if present && !ok[name] {
			detail(w, http.StatusUnprocessableEntity, "The request is not valid JSON, or not of the expected shape")
			return nil, false
		}
	}
	return &in, true
}

// semanticVisible reads a model this person sees, or answers the 404.
func semanticVisible(d *Deps, w http.ResponseWriter, r *http.Request, c *perm.Checker, id int64) (*semanticmodels.Model, bool) {
	m, refusal, err := semanticmodels.GetVisible(r.Context(), c, d.DB, id)
	if err != nil {
		fail(d, w, "semantic models: reading the model", err)
		return nil, false
	}
	if refusal != nil {
		server.Refuse(w, refusal)
		return nil, false
	}
	return m, true
}

// semanticFolderEdit is the folder a model is created in, or moved to: 404 when it does not
// exist, 403 without EDIT on it. what names it in the 404.
func semanticFolderEdit(d *Deps, w http.ResponseWriter, ctx context.Context, c *perm.Checker, id int64, what string) bool {
	if id < 1 || id > math.MaxInt32 {
		// folders' ids are int4: a larger number is no folder (and the driver could not send it)
		detail(w, http.StatusNotFound, what)
		return false
	}
	exists, err := scFolderExists(ctx, d.DB, id)
	if err != nil {
		fail(d, w, "semantic models: the folder", err)
		return false
	}
	if !exists {
		detail(w, http.StatusNotFound, what)
		return false
	}
	return scEnsure(d, w, ctx, c, id, perm.Edit)
}

// semanticMovable says whether this person may move the model: they must read every datasource
// its draft and its published version read (the draft sent with the move, if any, is checked
// when it is saved). A refusal is the 422 of a save, with the problems by item.
func semanticMovable(d *Deps, w http.ResponseWriter, ctx context.Context, c *perm.Checker, m *semanticmodels.Model, in *semanticInput) bool {
	contents := []string{}
	if !in.hasModel() {
		contents = append(contents, m.Draft)
	}
	if m.PublishedVersion != nil {
		v, err := semanticmodels.GetVersion(ctx, d.DB, m.ID, *m.PublishedVersion)
		if err != nil {
			fail(d, w, "semantic models: the published version", err)
			return false
		}
		if v != nil {
			contents = append(contents, v.Content)
		}
	}
	for _, content := range contents {
		if _, _, err := semanticmodels.Prepare(ctx, c, d.DB, []byte(content), false); err != nil {
			semanticFailure(d, w, "semantic models: checking the model", err, smNameClash)
			return false
		}
	}
	return true
}

// semanticEmails reads the e-mails of some users, as this person may see them.
func semanticEmails(ctx context.Context, d *Deps, c *perm.Checker, ids []int64) (map[int64]string, error) {
	out := map[int64]string{}
	if len(ids) == 0 {
		return out, nil
	}
	shown, err := shownEmail(ctx, c)
	if err != nil {
		return nil, err
	}
	rows, err := d.DB.Query(ctx, `SELECT id, email FROM users WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var email string
		if err := rows.Scan(&id, &email); err != nil {
			return nil, err
		}
		out[id] = shown(email)
	}
	return out, rows.Err()
}

func semanticState(m *semanticmodels.Model, changed bool) string {
	switch {
	case m.PublishedVersion == nil:
		return smStateDraft
	case changed:
		return smStateModified
	}
	return smStatePublished
}

// semanticOutOf is a model as the lists and the detail show it.
func semanticOutOf(ctx context.Context, c *perm.Checker, m *semanticmodels.Model, changed bool, publisher *string, editable map[int64]bool) (semanticModelOut, error) {
	out := semanticModelOut{ID: m.ID, Name: m.Name, Description: m.Description, ProjectID: m.ProjectID, OwnerID: m.OwnerID,
		State: semanticState(m, changed), PublishedVersion: m.PublishedVersion, PublishedBy: publisher,
		MaterializedDatasourceID: m.MaterializedDatasourceID, RunSchedule: m.RunSchedule, RunScheduledBy: m.RunScheduledBy,
		NextRunAt: isoPtr(m.NextRunAt), CreatedAt: pyjson.Isoformat(m.CreatedAt), UpdatedAt: pyjson.Isoformat(m.UpdatedAt)}
	if m.LastCheck != nil {
		out.LastCheck = json.RawMessage(*m.LastCheck)
	}
	ok, known := editable[m.ProjectID]
	if !known {
		var err error
		if ok, err = c.Has(ctx, m.ProjectID, perm.Edit); err != nil {
			return out, err
		}
		editable[m.ProjectID] = ok
	}
	out.Editable = ok
	return out, nil
}

// setCounts writes what the published version offers (nil: nothing yet).
func (o *semanticModelOut) setCounts(c *semanticmodels.Counts) {
	if c == nil {
		return
	}
	o.Measures, o.Attributes, o.RowRules = &c.Measures, &c.Attributes, &c.RowRules
	applies := c.RowRules > 0
	o.RulesApplyToYou = &applies
}

// semanticDetailOf is the model with its draft in full.
func semanticDetailOf(ctx context.Context, d *Deps, c *perm.Checker, m *semanticmodels.Model) (*semanticModelDetail, error) {
	changed, err := semanticmodels.DraftChanged(ctx, d.DB, m)
	if err != nil {
		return nil, err
	}
	var publisher *string
	if m.PublishedBy != nil {
		emails, err := semanticEmails(ctx, d, c, []int64{*m.PublishedBy})
		if err != nil {
			return nil, err
		}
		if e, ok := emails[*m.PublishedBy]; ok {
			publisher = &e
		}
	}
	out, err := semanticOutOf(ctx, c, m, changed, publisher, map[int64]bool{})
	if err != nil {
		return nil, err
	}
	if m.PublishedVersion != nil {
		v, err := semanticmodels.GetVersion(ctx, d.DB, m.ID, *m.PublishedVersion)
		if err != nil {
			return nil, err
		}
		if v != nil {
			mode := semanticmodels.ModeOf(v.Content)
			out.Mode = &mode
			if c, ok := semanticmodels.CountsOf(v.Content); ok {
				out.setCounts(&c)
			}
		}
	}
	runnable, err := c.Has(ctx, m.ProjectID, perm.Run)
	if err != nil {
		return nil, err
	}
	return &semanticModelDetail{semanticModelOut: out, Model: json.RawMessage(m.Draft), DraftHash: semanticmodels.DraftHash(m.Draft), Runnable: runnable}, nil
}

// semanticSendDetail answers with the model as it is now.
func semanticSendDetail(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal, id int64, status int) {
	ctx := r.Context()
	m, err := semanticmodels.Get(ctx, d.DB, id)
	if err != nil || m == nil {
		fail(d, w, "semantic models: reading the model again", fmt.Errorf("model %d: %v", id, err))
		return
	}
	det, err := semanticDetailOf(ctx, d, perm.For(d.DB, &p.User), m)
	if err != nil {
		fail(d, w, "semantic models: the model's detail", err)
		return
	}
	server.JSON(w, status, det)
}

// semanticFailure answers what the store refused; anything else is a failure for the log.
func semanticFailure(d *Deps, w http.ResponseWriter, what string, err error, nameClash string) {
	var refused *semanticmodels.Refused
	var stale *semanticmodels.Stale
	switch {
	case errors.As(err, &refused):
		server.JSON(w, http.StatusUnprocessableEntity, semanticModelRefusedOut{
			Detail: "The model has errors and cannot be saved", Problems: refused.Problems})
	case errors.As(err, &stale):
		server.JSON(w, http.StatusConflict, semanticModelStaleOut{Detail: stale.Error(), DraftHash: stale.Current})
	case errors.Is(err, semanticmodels.ErrNotFound):
		detail(w, http.StatusNotFound, semanticmodels.NotFoundDetail)
	case errors.Is(err, semanticmodels.ErrMoved):
		detail(w, http.StatusConflict, semanticmodels.MovedDetail)
	case copynames.Clash(err):
		detail(w, http.StatusConflict, nameClash)
	default:
		fail(d, w, what, err)
	}
}

// ── lists ─────────────────────────────────────────────────────────────────────

func semanticMany(d *Deps, w http.ResponseWriter, r *http.Request, c *perm.Checker, projects []int64) {
	ctx := r.Context()
	rows, err := semanticmodels.Visible(ctx, c, d.DB, projects)
	if err != nil {
		fail(d, w, "semantic models: the list", err)
		return
	}
	var authors []int64
	for i := range rows {
		if rows[i].PublishedBy != nil {
			authors = append(authors, *rows[i].PublishedBy)
		}
	}
	emails, err := semanticEmails(ctx, d, c, authors)
	if err != nil {
		fail(d, w, "semantic models: the emails", err)
		return
	}
	editable := map[int64]bool{}
	out := make([]semanticModelOut, 0, len(rows))
	for i := range rows {
		var publisher *string
		if rows[i].PublishedBy != nil {
			if e, ok := emails[*rows[i].PublishedBy]; ok {
				publisher = &e
			}
		}
		o, err := semanticOutOf(ctx, c, &rows[i].Model, rows[i].DraftChanged, publisher, editable)
		if err != nil {
			fail(d, w, "semantic models: a model of the list", err)
			return
		}
		o.Mode = rows[i].PublishedMode
		o.setCounts(rows[i].Published)
		out = append(out, o)
	}
	server.JSON(w, http.StatusOK, out)
}

// listSemanticModels is GET /semantic-models: the models this person sees, by name.
func listSemanticModels(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	semanticMany(d, w, r, perm.For(d.DB, &p.User), nil)
}

// listProjectSemanticModels is GET /projects/{project_id}/semantic-models.
func listProjectSemanticModels(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	ids, ok := pathInts(w, r, "project_id")
	if !ok {
		return
	}
	ctx := r.Context()
	exists, err := scFolderExists(ctx, d.DB, ids[0])
	if err != nil {
		fail(d, w, "semantic models: the folder", err)
		return
	}
	if !exists {
		detail(w, http.StatusNotFound, "Folder not found")
		return
	}
	c := perm.For(d.DB, &p.User)
	if !scEnsure(d, w, ctx, c, ids[0], perm.View) {
		return
	}
	semanticMany(d, w, r, c, []int64{ids[0]})
}

// getSemanticModel is GET /semantic-models/{model_id}: the model and its draft.
func getSemanticModel(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	ids, ok := pathInts(w, r, "model_id")
	if !ok {
		return
	}
	c := perm.For(d.DB, &p.User)
	m, ok := semanticVisible(d, w, r, c, ids[0])
	if !ok {
		return
	}
	det, err := semanticDetailOf(r.Context(), d, c, m)
	if err != nil {
		fail(d, w, "semantic models: the model's detail", err)
		return
	}
	server.JSON(w, http.StatusOK, det)
}

// ── create, change, copy, delete ──────────────────────────────────────────────

// createSemanticModel is POST /projects/{project_id}/semantic-models: a model with its first
// draft (the one given, or an empty one), not yet published.
func createSemanticModel(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	ids, ok := pathInts(w, r, "project_id")
	if !ok {
		return
	}
	ctx := r.Context()
	c := perm.For(d.DB, &p.User)
	if !semanticFolderEdit(d, w, ctx, c, ids[0], "Folder not found") {
		return
	}
	in, ok := semanticBody(w, r, semanticCreateFields...)
	if !ok {
		return
	}
	if in.Name == nil {
		detail(w, http.StatusUnprocessableEntity, "The request needs a name")
		return
	}
	name, refusal, err := scObjectName(ctx, d.DB, "semantic_models", "semantic model", "semantic model", ids[0], *in.Name, 0)
	if scAnswer(d, w, "semantic models: the name", refusal, err) {
		return
	}
	draft := semanticmodels.Skeleton()
	if in.hasModel() {
		if draft, _, err = semanticmodels.Prepare(ctx, c, d.DB, in.Model, false); err != nil {
			semanticFailure(d, w, "semantic models: checking the model", err, smNameClash)
			return
		}
	}
	description := ""
	if in.Description != nil {
		description = pyd.Strip(*in.Description)
	}
	m, err := d.semanticStore().Create(ctx, semanticmodels.NewModel{ProjectID: ids[0], Name: name, Description: description,
		Draft: draft}, p.User.ID)
	if err != nil {
		semanticFailure(d, w, "semantic models: creating the model", err, smNameClash)
		return
	}
	audit.Record(ctx, d.DB, d.Log, audit.Event{Actor: &p.User, Action: "semantic_model.create", TargetType: scPtrStr("semantic_model"),
		TargetID: scPtrInt(m.ID), TargetLabel: &m.Name, Detail: pyjson.Object{{Key: "project_id", Value: ids[0]}}})
	semanticSendDetail(d, w, r, p, m.ID, http.StatusCreated)
}

// updateSemanticModel is PATCH /semantic-models/{model_id}: renames, describes, moves and saves
// the draft, in one transaction. A draft is saved with the hash of the draft it was opened from.
func updateSemanticModel(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	ids, ok := pathInts(w, r, "model_id")
	if !ok {
		return
	}
	ctx := r.Context()
	c := perm.For(d.DB, &p.User)
	m, ok := semanticVisible(d, w, r, c, ids[0])
	if !ok || !scEnsure(d, w, ctx, c, m.ProjectID, perm.Edit) {
		return
	}
	in, ok := semanticBody(w, r, semanticUpdateFields...)
	if !ok {
		return
	}
	if in.hasModel() && in.BaseHash == nil {
		detail(w, http.StatusUnprocessableEntity, "A draft is saved with the base_hash it was opened from")
		return
	}
	target := m.ProjectID
	if in.ProjectID != nil && *in.ProjectID != m.ProjectID {
		if !semanticFolderEdit(d, w, ctx, c, *in.ProjectID, "Destination folder not found") {
			return
		}
		target = *in.ProjectID
	}
	wanted := m.Name
	if in.Name != nil {
		wanted = *in.Name
	}
	name, refusal, err := scObjectName(ctx, d.DB, "semantic_models", "semantic model", "semantic model", target, wanted, m.ID)
	if scAnswer(d, w, "semantic models: the name", refusal, err) {
		return
	}
	description := m.Description
	if in.Description != nil {
		description = pyd.Strip(*in.Description)
	}
	// only what the request sent: a field written back as it was read before the lock would
	// undo a rename or a move made meanwhile (the store checks the folder under the lock)
	// with Git on, a published model's file moves with its name and its folder, in the same transaction
	ch := semanticmodels.Changes{Folder: m.ProjectID, After: d.req(w, r, p).gitModelChangedTx}
	if in.Name != nil || target != m.ProjectID {
		ch.Name = &name
	}
	if in.Description != nil {
		ch.Description = &description
	}
	if target != m.ProjectID {
		ch.ProjectID = &target
		// a model is asked with its publisher's authority, and a move gives it to the readers of
		// another folder: whoever moves it must read what it reads, as they could publish it; and what reads it
		// reads it by its folder's VIEW, so it does not move from under them
		if refuseReadBy(d, w, ctx, c, "semantic_model", m.ID, "The semantic model") {
			return
		}
		if !semanticMovable(d, w, ctx, c, m, in) {
			return
		}
	}
	if in.hasModel() {
		if ch.Draft, _, err = semanticmodels.Prepare(ctx, c, d.DB, in.Model, false); err != nil {
			semanticFailure(d, w, "semantic models: checking the model", err, smNameClash)
			return
		}
		ch.BaseHash = *in.BaseHash
	}
	changes := pyjson.Object{}
	if name != m.Name {
		changes = append(changes, pyjson.KV{Key: "name", Value: pyjson.Object{{Key: "from", Value: m.Name}, {Key: "to", Value: name}}})
	}
	if target != m.ProjectID {
		changes = append(changes, pyjson.KV{Key: "project_id", Value: pyjson.Object{{Key: "from", Value: m.ProjectID}, {Key: "to", Value: target}}})
	}
	if description != m.Description {
		changes = append(changes, pyjson.KV{Key: "description", Value: true})
	}
	updated, err := d.semanticStore().Update(ctx, m.ID, ch)
	if err != nil {
		semanticFailure(d, w, "semantic models: saving the model", err, smNameClash)
		return
	}
	if updated.DraftWritten {
		changes = append(changes, pyjson.KV{Key: "draft", Value: true})
	}
	if len(changes) == 0 {
		semanticSendDetail(d, w, r, p, m.ID, http.StatusOK)
		return
	}
	audit.Record(ctx, d.DB, d.Log, audit.Event{Actor: &p.User, Action: "semantic_model.update", TargetType: scPtrStr("semantic_model"),
		TargetID: scPtrInt(m.ID), TargetLabel: &name, Detail: changes})
	semanticSendDetail(d, w, r, p, m.ID, http.StatusOK)
}

// semanticAfterPublish is a test's way to make what follows a publication fail: nil, always, in the product.
var semanticAfterPublish func() error

// publishSemanticModel is POST /semantic-models/{model_id}/publish: the draft, checked as a
// model to be asked (its facts are needed) with the publisher's rights over the datasources,
// and then by the engine (its formulas, and the keys of its dimensions, with `keys`), is frozen as
// the next version and becomes the one consumers use. Problems in the formulas stop it, keys that
// repeat do not (they are kept as the model's last_check); an engine that does not answer stops it.
func publishSemanticModel(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	ids, ok := pathInts(w, r, "model_id")
	if !ok {
		return
	}
	ctx := r.Context()
	c := perm.For(d.DB, &p.User)
	m, ok := semanticVisible(d, w, r, c, ids[0])
	if !ok || !scEnsure(d, w, ctx, c, m.ProjectID, perm.Edit) {
		return
	}
	// the draft the person looked at, when they say so: someone else saved another since, and what is
	// published must be what was looked at (the same 409 as a save's)
	var in semanticPublishIn
	if !semanticDecode(w, r, 4<<10, &in) {
		return
	}
	if in.BaseHash != nil && *in.BaseHash != semanticmodels.DraftHash(m.Draft) {
		stale := &semanticmodels.Stale{Current: semanticmodels.DraftHash(m.Draft)}
		server.JSON(w, http.StatusConflict, semanticModelStaleOut{Detail: stale.Error(), DraftHash: stale.Current})
		return
	}
	_, def, err := semanticmodels.Prepare(ctx, c, d.DB, []byte(m.Draft), true)
	if err != nil {
		semanticFailure(d, w, "semantic models: checking the model", err, smNameClash)
		return
	}
	// the engine reads the formulas and scans the keys before a version is frozen: a model that
	// could not be verified is not published
	checked, ok := semanticVerify(d, w, r, p, c, m, def)
	if !ok {
		return
	}
	// a materialized model with row rules is published only where its table could be written: the readers of the
	// folder it names must all see every row (the same check as at every run)
	if def.Mode == semanticmodels.ModeMaterialized && len(def.RowRules) > 0 && def.Materialized != nil {
		if !semanticPublishReaders(d, w, ctx, c, p, m, def) {
			return
		}
	}
	// keys that repeat do not stop the publication: they are the warning every answer carries, written
	// with the version in one transaction (two publications at once leave the winner's)
	// (with Git on, the publication's commit waits in the same transaction: docs/specs/semantic-model-git.md)
	pub, err := d.semanticStore().PublishCheckedIn(ctx, m.ID, m.ProjectID, m.Draft, p.User.ID, semanticmodels.NotePublished,
		semanticmodels.NewCheck(time.Now(), nil, m.Draft, checked.Keys, checked.Warnings), d.req(w, r, p).gitModelPublishedTx(m.PublishedVersion != nil))
	if err != nil {
		semanticFailure(d, w, "semantic models: publishing the model", err, smNameClash)
		return
	}
	// (a version that is not materialized took the schedule away in the publication's own transaction; the
	// datasource stays)
	// the version exists: it is recorded whatever fails after it
	if pub.Written {
		audit.Record(ctx, d.DB, d.Log, audit.Event{Actor: &p.User, Action: "semantic_model.publish", TargetType: scPtrStr("semantic_model"),
			TargetID: scPtrInt(m.ID), TargetLabel: scPtrStr(m.Name), Detail: pyjson.Object{{Key: "version", Value: pub.Version},
				{Key: "key_warnings", Value: int64(semanticKeyWarnings(checked))}}})
	}
	if semanticAfterPublish != nil {
		if err := semanticAfterPublish(); err != nil {
			fail(d, w, "semantic models: after the publication", err)
			return
		}
	}
	semanticSendDetail(d, w, r, p, m.ID, http.StatusOK)
}

// duplicateSemanticModel is POST /semantic-models/{model_id}/duplicate: a copy of the draft in
// the same folder, not published.
func duplicateSemanticModel(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	ids, ok := pathInts(w, r, "model_id")
	if !ok {
		return
	}
	ctx := r.Context()
	c := perm.For(d.DB, &p.User)
	src, ok := semanticVisible(d, w, r, c, ids[0])
	if !ok || !scEnsure(d, w, ctx, c, src.ProjectID, perm.Edit) {
		return
	}
	cp, err := d.semanticStore().Duplicate(ctx, src, p.User.ID)
	if err != nil {
		semanticFailure(d, w, "semantic models: the copy", err, copynames.ClashDetail)
		return
	}
	audit.Record(ctx, d.DB, d.Log, audit.Event{Actor: &p.User, Action: "semantic_model.create", TargetType: scPtrStr("semantic_model"),
		TargetID: scPtrInt(cp.ID), TargetLabel: &cp.Name,
		Detail: pyjson.Object{{Key: "project_id", Value: src.ProjectID}, {Key: "duplicate_of", Value: src.ID}}})
	semanticSendDetail(d, w, r, p, cp.ID, http.StatusCreated)
}

// deleteSemanticModel is DELETE /semantic-models/{model_id}: to the trash, with its versions;
// its runs stay in the history, no longer attached to it.
func deleteSemanticModel(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	ids, ok := pathInts(w, r, "model_id")
	if !ok {
		return
	}
	ctx := r.Context()
	c := perm.For(d.DB, &p.User)
	m, ok := semanticVisible(d, w, r, c, ids[0])
	if !ok || !scEnsure(d, w, ctx, c, m.ProjectID, perm.Edit) {
		return
	}
	// the dashboards and reports that read it keep it (docs/specs/semantic-model-consumers.md, «Permissions»): the 409 names
	// the ones this person sees and counts the others
	if refuseReadBy(d, w, ctx, c, "semantic_model", m.ID, "The semantic model") {
		return
	}
	// the aggregate files of its latest run: nothing points at them once it is gone
	filesBucket, files, err := d.semanticAggregateFiles(ctx, m.ID)
	if err != nil {
		fail(d, w, "semantic models: the aggregate files", err)
		return
	}
	q := d.req(w, r, p)
	err = d.semanticStore().DeleteKeeping(ctx, m.ID, m.ProjectID, func(ctx context.Context, tx pgx.Tx) (*trash.Keeper, error) {
		// with Git on, its file leaves the repository, in order, before the model's rows leave (docs/specs/semantic-model-git.md)
		if err := gitQueueLocked(ctx, tx); err != nil {
			return nil, err
		}
		if err := q.gitModelDeletedTx(tx, m.ID); err != nil {
			return nil, err
		}
		return d.trashOpen(ctx, tx, &p.User, "semantic_model", m.ID, m.Name, &m.ProjectID)
	})
	if err != nil {
		semanticFailure(d, w, "semantic models: deleting the model", err, smNameClash)
		return
	}
	if err := d.queueSemanticFiles(ctx, m.ID, filesBucket, files, d.trashDays() > 0); err != nil {
		d.Log.Warn("semantic models: the aggregate files of a deleted model were not queued", "model", m.ID, "err", err)
	}
	audit.Record(ctx, d.DB, d.Log, audit.Event{Actor: &p.User, Action: "semantic_model.delete", TargetType: scPtrStr("semantic_model"),
		TargetID: scPtrInt(m.ID), TargetLabel: scPtrStr(m.Name), Detail: pyjson.Object{{Key: "project_id", Value: m.ProjectID}}})
	returnsNone(w)
}

// ── versions ──────────────────────────────────────────────────────────────────

// listSemanticModelVersions is GET /semantic-models/{model_id}/versions: newest first, no content.
func listSemanticModelVersions(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	ids, ok := pathInts(w, r, "model_id")
	if !ok {
		return
	}
	ctx := r.Context()
	c := perm.For(d.DB, &p.User)
	m, ok := semanticVisible(d, w, r, c, ids[0])
	if !ok {
		return
	}
	rows, err := semanticmodels.Versions(ctx, d.DB, m.ID)
	if err != nil {
		fail(d, w, "semantic models: the versions", err)
		return
	}
	var authors []int64
	for _, v := range rows {
		if v.CreatedBy != nil {
			authors = append(authors, *v.CreatedBy)
		}
	}
	emails, err := semanticEmails(ctx, d, c, authors)
	if err != nil {
		fail(d, w, "semantic models: the authors", err)
		return
	}
	out := make([]semanticVersionListed, 0, len(rows))
	for _, v := range rows {
		out = append(out, semanticVersionOf(m, v.Version, v.Note, v.CreatedAt, v.CreatedBy, emails))
	}
	server.JSON(w, http.StatusOK, out)
}

func semanticVersionOf(m *semanticmodels.Model, version int64, note string, at time.Time, by *int64, emails map[int64]string) semanticVersionListed {
	l := semanticVersionListed{Version: version, Note: note, CreatedAt: pyjson.Isoformat(at),
		Published: m.PublishedVersion != nil && *m.PublishedVersion == version}
	if by != nil {
		if e, ok := emails[*by]; ok {
			l.CreatedBy = &e
		}
	}
	return l
}

// getSemanticModelVersion is GET /semantic-models/{model_id}/versions/{version}: one version
// with its model.
func getSemanticModelVersion(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	ids, ok := pathInts(w, r, "model_id", "version")
	if !ok {
		return
	}
	ctx := r.Context()
	c := perm.For(d.DB, &p.User)
	m, ok := semanticVisible(d, w, r, c, ids[0])
	if !ok {
		return
	}
	v, err := semanticmodels.GetVersion(ctx, d.DB, m.ID, ids[1])
	if err != nil {
		fail(d, w, "semantic models: the version", err)
		return
	}
	if v == nil {
		detail(w, http.StatusNotFound, "Version not found")
		return
	}
	var authors []int64
	if v.CreatedBy != nil {
		authors = append(authors, *v.CreatedBy)
	}
	emails, err := semanticEmails(ctx, d, c, authors)
	if err != nil {
		fail(d, w, "semantic models: the author", err)
		return
	}
	server.JSON(w, http.StatusOK, semanticVersionOut{semanticVersionListed: semanticVersionOf(m, v.Version, v.Note, v.CreatedAt, v.CreatedBy, emails),
		Model: json.RawMessage(v.Content)})
}

// restoreSemanticModelVersion is POST /semantic-models/{model_id}/versions/{version}/restore:
// the version's model goes into the draft; what is published stays as it was until the draft
// is published.
func restoreSemanticModelVersion(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	ids, ok := pathInts(w, r, "model_id", "version")
	if !ok {
		return
	}
	ctx := r.Context()
	c := perm.For(d.DB, &p.User)
	m, ok := semanticVisible(d, w, r, c, ids[0])
	if !ok || !scEnsure(d, w, ctx, c, m.ProjectID, perm.Edit) {
		return
	}
	if _, err := d.semanticStore().Restore(ctx, m.ID, m.ProjectID, ids[1]); err != nil {
		if errors.Is(err, semanticmodels.ErrNotFound) {
			// the model was seen a moment ago: it is the version that is not there
			if again, gerr := semanticmodels.Get(ctx, d.DB, m.ID); gerr == nil && again != nil {
				detail(w, http.StatusNotFound, "Version not found")
				return
			}
		}
		semanticFailure(d, w, "semantic models: restoring the version", err, smNameClash)
		return
	}
	audit.Record(ctx, d.DB, d.Log, audit.Event{Actor: &p.User, Action: "semantic_model.restore", TargetType: scPtrStr("semantic_model"),
		TargetID: scPtrInt(m.ID), TargetLabel: scPtrStr(m.Name), Detail: pyjson.Object{{Key: "from", Value: ids[1]}}})
	semanticSendDetail(d, w, r, p, m.ID, http.StatusOK)
}

// semanticPublishReaders is the folder check of publishing a materialized model with row rules; false once answered.
func semanticPublishReaders(d *Deps, w http.ResponseWriter, ctx context.Context, c *perm.Checker, p *auth.Principal,
	m *semanticmodels.Model, def *semanticmodels.Definition) bool {
	res, gaps, err := semanticmodels.Resolve(ctx, c, d.DB, def)
	if err != nil {
		fail(d, w, "semantic models: the tables", err)
		return false
	}
	if len(gaps) > 0 {
		semanticRefuse(w, "The model has errors and cannot be published", semanticGapProblems(gaps))
		return false
	}
	engineName, err := d.semanticEngineName(ctx, c, def)
	if err == nil {
		var why string
		why, err = d.semanticReadersCheck(ctx, c, m.Draft, def, res, def.Materialized.ProjectID, engineName,
			fmt.Sprintf("u%d:semd:%d", p.User.ID, m.ID), true)
		if err == nil && why != "" {
			semanticRefuse(w, "The model cannot be published", []semanticmodels.Problem{{Path: "materialized.project_id",
				Item: "The materialized table", Message: why}})
			return false
		}
	}
	if err != nil {
		var refusal *semanticRefusal
		if errors.As(err, &refusal) && refusal.Status == http.StatusServiceUnavailable {
			err = &semanticRefusal{refusal.Status, smPublishEngine}
		}
		semanticFail(d, w, "semantic models: the readers of the folder", err)
		return false
	}
	return true
}
