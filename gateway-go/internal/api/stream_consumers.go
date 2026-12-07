package api

// The consumers of a stream as objects of a folder (docs/specs/stream-consumers.md, «Piece 4»):
// the lists, the page, making one (with the datasource it feeds), editing, deleting (into the
// trash), starting and stopping. Routes of the Go gateway only (server/go_only_routes.go). The
// pods' side is stream_pods.go.
//
// Who: VIEW on the folder sees a consumer; EDIT on it makes, edits and deletes one, with CONNECT
// on the folder of its connection; RUN on it starts and stops one. An observer only sees.
// Where: a consumer runs on Kubernetes only; elsewhere it can be made and edited, not started.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/audit"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/runlaunch"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/server"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/streams"
)

func init() {
	register("stream_consumers", func(d *Deps) []server.Route {
		route := func(method, pattern string, h func(*Deps, http.ResponseWriter, *http.Request, *auth.Principal)) server.Route {
			return server.Route{Method: method, Pattern: pattern, Handler: server.Authed(d.Auth, pattern,
				func(w http.ResponseWriter, r *http.Request, p *auth.Principal) { h(d, w, r, p) })}
		}
		return []server.Route{
			route(http.MethodGet, "/stream-consumers", listStreamConsumers),
			route(http.MethodGet, "/projects/{project_id}/stream-consumers", listProjectStreamConsumers),
			route(http.MethodPost, "/projects/{project_id}/stream-consumers", createStreamConsumer),
			route(http.MethodGet, "/stream-consumers/{consumer_id}", getStreamConsumer),
			route(http.MethodPatch, "/stream-consumers/{consumer_id}", updateStreamConsumer),
			route(http.MethodDelete, "/stream-consumers/{consumer_id}", deleteStreamConsumer),
			route(http.MethodPost, "/stream-consumers/{consumer_id}/start", startStreamConsumer),
			route(http.MethodPost, "/stream-consumers/{consumer_id}/stop", stopStreamConsumer),
		}
	})
}

// streamsOnKube says whether a consumer can run here: on Kubernetes, by the criterion of the
// scripting environments and the data APIs, with the pods' image the chart sets only with
// streams.enabled (docs/specs/stream-consumers.md, «Piece 5»).
func streamsOnKube(d *Deps) bool {
	return streamsOnKubeOnly(d) && d.Config.Jobs.Streams.Image != ""
}

// ── shapes ────────────────────────────────────────────────────────────────────

type streamNamed struct {
	ID   int64   `json:"id"`
	Name *string `json:"name"`
}

type streamConsumerOut struct {
	ID          int64              `json:"id"`
	Name        string             `json:"name"`
	Description string             `json:"description"`
	ProjectID   int64              `json:"project_id"`
	State       string             `json:"state"`
	Topic       string             `json:"topic"`
	Format      string             `json:"format"`
	Columns     []streams.Column   `json:"columns"`
	Settings    streams.SettingsIn `json:"settings"`
	Connection  streamNamed        `json:"connection"`
	Datasource  *streamNamed       `json:"datasource"`
	// the datasource of the messages it sets aside (docs/specs/stream-rejects.md); null for a
	// consumer made before them, until its next start
	RejectsDatasource *streamNamed    `json:"rejects_datasource"`
	Creator           *dataAPIPerson  `json:"creator"`
	CreatedAt         *string         `json:"created_at"`
	UpdatedAt         *string         `json:"updated_at"`
	HasRead           bool            `json:"has_read"`
	Status            *streams.Status `json:"status"`
	CanEdit           bool            `json:"can_edit"`
	CanRun            bool            `json:"can_run"`
	OnKubernetes      bool            `json:"on_kubernetes"`
}

// streamOuts builds the answers, reading each person and right once.
type streamOuts struct {
	d      *Deps
	ctx    context.Context
	c      *perm.Checker
	people map[int64]*auth.User
	rights map[string]bool
}

func newStreamOuts(ctx context.Context, d *Deps, p *auth.Principal) *streamOuts {
	return &streamOuts{d: d, ctx: ctx, c: perm.For(d.DB, &p.User), people: map[int64]*auth.User{}, rights: map[string]bool{}}
}

// streamMay says whether the person has `needed` on the folder, never as an observer alone.
func streamMay(ctx context.Context, c *perm.Checker, projectID int64, needed perm.Capability) (bool, error) {
	rs, err := c.Roles(ctx)
	if err != nil || rs.ObserverOnly() {
		return false, err
	}
	return c.Has(ctx, projectID, needed)
}

func (o *streamOuts) may(projectID int64, needed perm.Capability) (bool, error) {
	key := fmt.Sprintf("%d/%s", projectID, needed)
	if ok, seen := o.rights[key]; seen {
		return ok, nil
	}
	ok, err := streamMay(o.ctx, o.c, projectID, needed)
	if err != nil {
		return false, err
	}
	o.rights[key] = ok
	return ok, nil
}

// named is the name of a connection or a datasource, when the person may read its folder (the
// consumer's folder is not always its connection's, nor, once moved, its datasource's): nil
// otherwise, or when it is gone.
func (o *streamOuts) named(table string, id int64) (*string, error) {
	var name string
	var project int64
	err := o.d.DB.QueryRow(o.ctx, `SELECT name, project_id FROM `+table+` WHERE id = $1`, id).Scan(&name, &project)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	key := fmt.Sprintf("%d/%s", project, perm.View)
	readable, seen := o.rights[key]
	if !seen {
		if readable, err = o.c.Has(o.ctx, project, perm.View); err != nil {
			return nil, err
		}
		o.rights[key] = readable
	}
	if !readable {
		return nil, nil
	}
	return &name, nil
}

func (o *streamOuts) of(s *streams.Object, status *streams.Status) (streamConsumerOut, error) {
	out := streamConsumerOut{ID: s.ID, Name: s.Name, Description: s.Description, ProjectID: s.ProjectID, State: s.State, Topic: s.Topic,
		Format: s.Format, Columns: s.Columns, Settings: streams.SettingsOf(s.Settings), Connection: streamNamed{ID: s.ConnectionID},
		CreatedAt: isoPtr(&s.CreatedAt), UpdatedAt: isoPtr(&s.UpdatedAt), Status: status, OnKubernetes: streamsOnKube(o.d)}
	var err error
	if out.Connection.Name, err = o.named("connections", s.ConnectionID); err != nil {
		return out, err
	}
	if s.DatasourceID != nil {
		out.Datasource = &streamNamed{ID: *s.DatasourceID}
		if out.Datasource.Name, err = o.named("datasources", *s.DatasourceID); err != nil {
			return out, err
		}
	}
	if s.RejectsDatasourceID != nil {
		out.RejectsDatasource = &streamNamed{ID: *s.RejectsDatasourceID}
		if out.RejectsDatasource.Name, err = o.named("datasources", *s.RejectsDatasourceID); err != nil {
			return out, err
		}
	}
	creator, ok := o.people[s.CreatorID]
	if !ok {
		if creator, err = loadUser(o.ctx, o.d.DB, s.CreatorID); err != nil {
			return out, err
		}
		o.people[s.CreatorID] = creator
	}
	if creator != nil {
		out.Creator = &dataAPIPerson{ID: creator.ID, Email: creator.Email, FullName: creator.FullName}
	}
	if out.HasRead, err = streams.HasRead(o.ctx, o.d.DB, s); err != nil {
		return out, err
	}
	if out.CanEdit, err = o.may(s.ProjectID, perm.Edit); err != nil {
		return out, err
	}
	out.CanRun, err = o.may(s.ProjectID, perm.Run)
	return out, err
}

func sendStreamConsumer(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal, id int64, status int) {
	ctx := r.Context()
	s, err := streams.Load(ctx, d.DB, id)
	if err == nil && s == nil {
		err = errors.New("the consumer is gone")
	}
	if err != nil {
		fail(d, w, "stream consumers: reading it back", err)
		return
	}
	st, err := streams.StatusOf(ctx, d.DB, []int64{id}, true)
	if err != nil {
		fail(d, w, "stream consumers: the status", err)
		return
	}
	out, err := newStreamOuts(ctx, d, p).of(s, st[id])
	if err != nil {
		fail(d, w, "stream consumers: the answer", err)
		return
	}
	server.JSON(w, status, out)
}

func sendStreamConsumers(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal, projects []int64) {
	ctx := r.Context()
	o := newStreamOuts(ctx, d, p)
	admin, err := o.c.IsAdmin(ctx)
	if err != nil {
		fail(d, w, "stream consumers: the rights", err)
		return
	}
	if !admin {
		readable, err := o.c.Readable(ctx)
		if err != nil {
			fail(d, w, "stream consumers: the rights", err)
			return
		}
		only := map[int64]bool{}
		for id := range readable {
			if projects == nil || containsID(projects, id) {
				only[id] = true
			}
		}
		projects = perm.Sorted(only)
	}
	list, err := streams.In(ctx, d.DB, projects)
	if err != nil {
		fail(d, w, "stream consumers: the list", err)
		return
	}
	ids := make([]int64, len(list))
	for i, s := range list {
		ids[i] = s.ID
	}
	status, err := streams.StatusOf(ctx, d.DB, ids, false)
	if err != nil {
		fail(d, w, "stream consumers: the status", err)
		return
	}
	out := make([]streamConsumerOut, 0, len(list))
	for _, s := range list {
		so, err := o.of(s, status[s.ID])
		if err != nil {
			fail(d, w, "stream consumers: the list", err)
			return
		}
		out = append(out, so)
	}
	server.JSON(w, http.StatusOK, out)
}

func containsID(list []int64, id int64) bool {
	for _, x := range list {
		if x == id {
			return true
		}
	}
	return false
}

// ── guards ────────────────────────────────────────────────────────────────────

// streamVisible is the consumer of the path when the person sees it (404 otherwise).
func streamVisible(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal) (*streams.Object, *perm.Checker, bool) {
	ids, ok := pathInts(w, r, "consumer_id")
	if !ok {
		return nil, nil, false
	}
	ctx := r.Context()
	s, err := streams.Load(ctx, d.DB, ids[0])
	if err != nil {
		fail(d, w, "stream consumers: reading it", err)
		return nil, nil, false
	}
	c := perm.For(d.DB, &p.User)
	if s != nil {
		ok, err := c.Has(ctx, s.ProjectID, perm.View)
		if err != nil {
			fail(d, w, "stream consumers: the rights", err)
			return nil, nil, false
		}
		if ok {
			return s, c, true
		}
	}
	detail(w, http.StatusNotFound, "Consumer not found")
	return nil, nil, false
}

// streamAllowed is streamVisible plus `needed` on its folder (403 otherwise).
func streamAllowed(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal, needed perm.Capability) (*streams.Object, *perm.Checker, bool) {
	s, c, ok := streamVisible(d, w, r, p)
	if !ok {
		return nil, nil, false
	}
	if !streamEnsure(d, w, r.Context(), c, s.ProjectID, needed) {
		return nil, nil, false
	}
	return s, c, true
}

func streamEnsure(d *Deps, w http.ResponseWriter, ctx context.Context, c *perm.Checker, projectID int64, needed perm.Capability) bool {
	ok, err := streamMay(ctx, c, projectID, needed)
	if err != nil {
		fail(d, w, "stream consumers: the rights", err)
		return false
	}
	if !ok {
		detail(w, http.StatusForbidden, fmt.Sprintf("Missing '%s' permission on folder %d", needed, projectID))
		return false
	}
	return true
}

// streamConnection checks the connection a consumer reads through: there, of the kind kafka, and
// the person may connect with it. False when it answered.
func streamConnection(d *Deps, w http.ResponseWriter, ctx context.Context, c *perm.Checker, id int64) bool {
	var project int64
	var dbType string
	err := d.DB.QueryRow(ctx, `SELECT project_id, db_type FROM connections WHERE id = $1`, id).Scan(&project, &dbType)
	if errors.Is(err, pgx.ErrNoRows) {
		detail(w, http.StatusUnprocessableEntity, "Connection not found")
		return false
	}
	if err != nil {
		fail(d, w, "stream consumers: the connection", err)
		return false
	}
	ok, err := c.Has(ctx, project, perm.Connect)
	if err != nil {
		fail(d, w, "stream consumers: the rights", err)
		return false
	}
	if !ok {
		detail(w, http.StatusForbidden, fmt.Sprintf("Missing 'connect' permission on folder %d, the connection's", project))
		return false
	}
	if dbType != "kafka" {
		detail(w, http.StatusUnprocessableEntity, "A consumer reads through a Kafka connection")
		return false
	}
	return true
}

func auditStream(ctx context.Context, d *Deps, actor *auth.User, action string, s *streams.Object, more pyjson.Object) {
	target := "stream_consumer"
	label := s.Name
	dt := append(pyjson.Object{{Key: "project_id", Value: s.ProjectID}, {Key: "topic", Value: s.Topic}}, more...)
	audit.Record(ctx, d.DB, d.Log, audit.Event{Actor: actor, Action: action, TargetType: &target, TargetID: &s.ID, TargetLabel: &label,
		Detail: dt})
}

// ── the body ──────────────────────────────────────────────────────────────────

type streamConsumerIn struct {
	Name           *string             `json:"name"`
	Description    *string             `json:"description"`
	ConnectionID   *int64              `json:"connection_id"`
	Topic          *string             `json:"topic"`
	Format         *string             `json:"format"`
	Columns        *[]streams.Column   `json:"columns"`
	Settings       *streams.SettingsIn `json:"settings"`
	DatasourceName *string             `json:"datasource_name"`
}

// checked says what is wrong with the fields sent ("" when nothing), trimmed, and the settings
// as they are stored.
func (in *streamConsumerIn) checked() (settings string, wrong string) {
	trim := func(s *string) {
		if s != nil {
			*s = strings.TrimSpace(*s)
		}
	}
	trim(in.Name)
	trim(in.Topic)
	trim(in.Format)
	trim(in.DatasourceName)
	if in.Name != nil {
		if wrong = streams.CheckName(*in.Name); wrong != "" {
			return "", wrong
		}
	}
	if in.DatasourceName != nil {
		if wrong = streams.CheckName(*in.DatasourceName); wrong != "" {
			return "", "The datasource: " + strings.ToLower(wrong[:1]) + wrong[1:]
		}
	}
	if in.Description != nil {
		if wrong = streams.CheckDescription(*in.Description); wrong != "" {
			return "", wrong
		}
	}
	if in.Topic != nil {
		if wrong = streams.CheckTopic(*in.Topic); wrong != "" {
			return "", wrong
		}
	}
	if in.Format != nil {
		if wrong = streams.CheckFormat(*in.Format); wrong != "" {
			return "", wrong
		}
	}
	if in.Columns != nil {
		if wrong = streams.CheckColumns(*in.Columns); wrong != "" {
			return "", wrong
		}
	}
	if in.Settings != nil {
		return streams.CheckSettings(*in.Settings)
	}
	return "", ""
}

func decodeStreamBody(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		detail(w, http.StatusUnprocessableEntity, "The request is not valid JSON, or not of the expected shape")
		return false
	}
	return true
}

// ── routes ────────────────────────────────────────────────────────────────────

// GET /stream-consumers
func listStreamConsumers(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	sendStreamConsumers(d, w, r, p, nil)
}

// GET /projects/{project_id}/stream-consumers
func listProjectStreamConsumers(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	ids, ok := pathInts(w, r, "project_id")
	if !ok {
		return
	}
	sendStreamConsumers(d, w, r, p, ids)
}

// GET /stream-consumers/{consumer_id}
func getStreamConsumer(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	s, _, ok := streamVisible(d, w, r, p)
	if !ok {
		return
	}
	sendStreamConsumer(d, w, r, p, s.ID, http.StatusOK)
}

// POST /projects/{project_id}/stream-consumers: the consumer, a draft, and the datasource it feeds.
func createStreamConsumer(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	ids, ok := pathInts(w, r, "project_id")
	if !ok {
		return
	}
	ctx := r.Context()
	var in streamConsumerIn
	if !decodeStreamBody(w, r, &in) {
		return
	}
	pr, err := readProject(ctx, d.DB, ids[0])
	if err != nil {
		fail(d, w, "stream consumers: the folder", err)
		return
	}
	if pr == nil {
		detail(w, http.StatusNotFound, "Folder not found")
		return
	}
	c := perm.For(d.DB, &p.User)
	if !streamEnsure(d, w, ctx, c, pr.ID, perm.Edit) {
		return
	}
	if in.Name == nil || in.ConnectionID == nil || in.Topic == nil || in.Columns == nil {
		detail(w, http.StatusUnprocessableEntity, "A consumer needs a name, a connection, a topic and its columns")
		return
	}
	if in.Format == nil {
		json := "json"
		in.Format = &json
	}
	if in.Description == nil {
		empty := ""
		in.Description = &empty
	}
	if in.DatasourceName == nil {
		name := *in.Name
		in.DatasourceName = &name
	}
	settings, wrong := in.checked()
	if wrong != "" {
		detail(w, http.StatusUnprocessableEntity, wrong)
		return
	}
	if in.Settings == nil {
		settings, _ = streams.CheckSettings(streams.SettingsIn{BatchRows: streams.DefaultBatchRows,
			BatchSeconds: streams.DefaultBatchSeconds, Start: streams.StartEarliest})
	}
	if !streamConnection(d, w, ctx, c, *in.ConnectionID) {
		return
	}
	var s *streams.Object
	err = inTx(ctx, d, func(tx pgx.Tx) error {
		s, err = streams.Insert(ctx, tx, streams.NewConsumer{Name: *in.Name, Description: *in.Description, Topic: *in.Topic,
			Format: *in.Format, ConnectionID: *in.ConnectionID, ProjectID: pr.ID, Creator: p.User.ID, Columns: *in.Columns,
			Settings: settings, DatasourceName: *in.DatasourceName, Bucket: d.Config.EngineBucket}, time.Now().UTC())
		return err
	})
	var taken *streams.ErrNameTaken
	if errors.As(err, &taken) {
		detail(w, http.StatusConflict, taken.Error())
		return
	}
	if foreignKeyViolation(err) {
		detail(w, http.StatusConflict, "The folder or the connection is gone meanwhile")
		return
	}
	if uniqueViolation(err) {
		detail(w, http.StatusConflict, "A consumer or a datasource with this name already exists in this folder")
		return
	}
	if err != nil {
		fail(d, w, "stream consumers: making it", err)
		return
	}
	auditStream(ctx, d, &p.User, "stream_consumer.create", s, pyjson.Object{{Key: "datasource_id", Value: *s.DatasourceID},
		{Key: "connection_id", Value: s.ConnectionID}})
	sendStreamConsumer(d, w, r, p, s.ID, http.StatusCreated)
}

// PATCH /stream-consumers/{consumer_id}
func updateStreamConsumer(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	s, c, ok := streamAllowed(d, w, r, p, perm.Edit)
	if !ok {
		return
	}
	ctx := r.Context()
	var in streamConsumerIn
	if !decodeStreamBody(w, r, &in) {
		return
	}
	if in.DatasourceName != nil {
		detail(w, http.StatusUnprocessableEntity, "The datasource is renamed on its own page")
		return
	}
	settings, wrong := in.checked()
	if wrong != "" {
		detail(w, http.StatusUnprocessableEntity, wrong)
		return
	}
	change := streams.Change{Description: in.Description}
	var changed []any
	if in.Name != nil && *in.Name != s.Name {
		change.Name = in.Name
		changed = append(changed, "name")
	}
	if in.Description != nil && *in.Description != s.Description {
		changed = append(changed, "description")
	}
	if in.Settings != nil && settings != s.Settings {
		change.Settings = &settings
		changed = append(changed, "settings")
	}
	fixed := false
	if in.Topic != nil && *in.Topic != s.Topic {
		change.Topic, fixed = in.Topic, true
		changed = append(changed, "topic")
	}
	if in.Format != nil && *in.Format != s.Format {
		change.Format, fixed = in.Format, true
		changed = append(changed, "format")
	}
	if in.Columns != nil && !sameColumns(*in.Columns, s.Columns) {
		change.Columns, fixed = *in.Columns, true
		changed = append(changed, "columns")
	}
	if in.ConnectionID != nil && *in.ConnectionID != s.ConnectionID {
		if !streamConnection(d, w, ctx, c, *in.ConnectionID) {
			return
		}
		change.ConnectionID, fixed = in.ConnectionID, true
		changed = append(changed, "connection")
	}
	if len(changed) == 0 {
		sendStreamConsumer(d, w, r, p, s.ID, http.StatusOK)
		return
	}
	var refused string
	gone := false
	err := inTx(ctx, d, func(tx pgx.Tx) error {
		now, err := streams.LoadForUpdate(ctx, tx, s.ID)
		if err != nil {
			return err
		}
		if now == nil {
			gone = true
			return nil
		}
		if fixed {
			// a pod that is on may be writing its first batch with what it read before: it would
			// be committed with the old columns, from the old topic
			if now.State == streams.Active {
				refused = "Stop the consumer before changing its topic, connection or columns"
				return nil
			}
			read, err := streams.HasRead(ctx, tx, now)
			if err != nil {
				return err
			}
			if read {
				refused = "The consumer has read from its topic: its topic, connection and columns stay as they are"
				return nil
			}
		}
		return streams.Update(ctx, tx, s.ID, change, time.Now().UTC())
	})
	if gone {
		detail(w, http.StatusNotFound, "Consumer not found")
		return
	}
	if refused != "" {
		detail(w, http.StatusConflict, refused)
		return
	}
	if foreignKeyViolation(err) {
		detail(w, http.StatusConflict, "The connection is gone meanwhile")
		return
	}
	if uniqueViolation(err) {
		detail(w, http.StatusConflict, "There is already a consumer with this name in this folder")
		return
	}
	if err != nil {
		fail(d, w, "stream consumers: saving it", err)
		return
	}
	auditStream(ctx, d, &p.User, "stream_consumer.update", s, pyjson.Object{{Key: "changed", Value: changed}})
	sendStreamConsumer(d, w, r, p, s.ID, http.StatusOK)
}

func sameColumns(a, b []streams.Column) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// DELETE /stream-consumers/{consumer_id}: into the trash, its offsets and its status with it.
// Its datasource stays.
func deleteStreamConsumer(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	s, _, ok := streamAllowed(d, w, r, p, perm.Edit)
	if !ok {
		return
	}
	ctx := r.Context()
	gone := false
	err := pgx.BeginFunc(ctx, d.DB, func(tx pgx.Tx) error {
		// in the order a commit takes them (streams.Commit): the datasource's line, then the
		// consumer, then its offsets and its status; another order deadlocks with a commit
		if s.DatasourceID != nil {
			if err := runlaunch.InLine(ctx, tx, *s.DatasourceID); err != nil {
				return err
			}
		}
		now, err := streams.LoadForUpdate(ctx, tx, s.ID)
		if err != nil {
			return err
		}
		if now == nil {
			gone = true
			return nil
		}
		keep, err := d.trashOpen(ctx, tx, &p.User, "stream_consumer", s.ID, s.Name, &s.ProjectID)
		if err != nil {
			return err
		}
		for _, table := range []string{"stream_events", "stream_status", "stream_offsets"} {
			if _, err := keep.Delete(ctx, table, `consumer_id = $1`, s.ID); err != nil {
				return err
			}
		}
		if _, err := keep.Delete(ctx, "stream_consumers", `id = $1`, s.ID); err != nil {
			return err
		}
		return keep.Close(ctx)
	})
	if gone {
		detail(w, http.StatusNotFound, "Consumer not found")
		return
	}
	if err != nil {
		fail(d, w, "stream consumers: deleting it", err)
		return
	}
	auditStream(ctx, d, &p.User, "stream_consumer.delete", s, pyjson.Object{{Key: "state", Value: s.State}})
	returnsNone(w)
}

// POST /stream-consumers/{consumer_id}/start
func startStreamConsumer(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	s, _, ok := streamAllowed(d, w, r, p, perm.Run)
	if !ok {
		return
	}
	ctx := r.Context()
	if !streamsOnKube(d) {
		detail(w, http.StatusConflict, "Consumers of a stream need Kubernetes, with streams switched on in the chart (streams.enabled)")
		return
	}
	if s.State == streams.Active {
		sendStreamConsumer(d, w, r, p, s.ID, http.StatusOK)
		return
	}
	if wrong := streams.CheckColumns(s.Columns); wrong != "" {
		detail(w, http.StatusConflict, "The consumer cannot start: "+strings.ToLower(wrong[:1])+wrong[1:])
		return
	}
	var dbType string
	if err := d.DB.QueryRow(ctx, `SELECT db_type FROM connections WHERE id = $1`, s.ConnectionID).Scan(&dbType); err != nil {
		fail(d, w, "stream consumers: the connection", err)
		return
	}
	if dbType != "kafka" {
		detail(w, http.StatusConflict, "The consumer cannot start: its connection is not a Kafka connection")
		return
	}
	// a consumer made before the messages set aside gets their datasource now
	// (docs/specs/stream-rejects.md), with its start
	var changed bool
	err := pgx.BeginFunc(ctx, d.DB, func(tx pgx.Tx) error {
		locked, err := streams.LoadForUpdate(ctx, tx, s.ID)
		if err != nil || locked == nil {
			return err
		}
		now := time.Now().UTC()
		if err := streams.EnsureRejects(ctx, tx, locked, d.Config.EngineBucket, now); err != nil {
			return err
		}
		changed, err = streams.SetState(ctx, tx, s.ID, streams.Active, now)
		return err
	})
	if err != nil {
		fail(d, w, "stream consumers: starting it", err)
		return
	}
	if !changed {
		streamAfterRace(d, w, r, p, s.ID)
		return
	}
	auditStream(ctx, d, &p.User, "stream_consumer.start", s, pyjson.Object{{Key: "from", Value: s.State}})
	streamEvent(ctx, d, s.ID, streams.EventStart, &p.User.ID)
	sendStreamConsumer(d, w, r, p, s.ID, http.StatusOK)
}

// POST /stream-consumers/{consumer_id}/stop
func stopStreamConsumer(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	s, _, ok := streamAllowed(d, w, r, p, perm.Run)
	if !ok {
		return
	}
	ctx := r.Context()
	if s.State != streams.Active {
		detail(w, http.StatusConflict, "Only a consumer that is on can be stopped")
		return
	}
	changed, err := streams.SetState(ctx, d.DB, s.ID, streams.Paused, time.Now().UTC())
	if err != nil {
		fail(d, w, "stream consumers: stopping it", err)
		return
	}
	if !changed {
		streamAfterRace(d, w, r, p, s.ID)
		return
	}
	auditStream(ctx, d, &p.User, "stream_consumer.stop", s, nil)
	streamEvent(ctx, d, s.ID, streams.EventStop, &p.User.ID)
	sendStreamConsumer(d, w, r, p, s.ID, http.StatusOK)
}

// streamEvent writes a start or a stop for the Runs page; one not written is logged, not
// refused: the consumer started or stopped all the same.
func streamEvent(ctx context.Context, d *Deps, id int64, kind string, actor *int64) {
	if err := streams.AddEvent(context.WithoutCancel(ctx), d.DB, id, kind, "", actor, "", time.Now().UTC()); err != nil {
		d.Log.Warn("stream consumers: the event not kept", "consumer", id, "kind", kind, "error", err)
	}
}

// streamAfterRace answers a start or a stop another request overtook: the consumer as it is now,
// or 404 when it was deleted meanwhile.
func streamAfterRace(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal, id int64) {
	s, err := streams.Load(r.Context(), d.DB, id)
	if err != nil {
		fail(d, w, "stream consumers: reading it", err)
		return
	}
	if s == nil {
		detail(w, http.StatusNotFound, "Consumer not found")
		return
	}
	sendStreamConsumer(d, w, r, p, id, http.StatusOK)
}

// refuseStreamFed is the 409 of deleting a datasource consumers feed: the ones the person sees
// named, the others counted.
func refuseStreamFed(ctx context.Context, d *Deps, w http.ResponseWriter, c *perm.Checker, datasourceID int64) bool {
	found, err := streams.FeedersOf(ctx, d.DB, datasourceID)
	if err != nil {
		fail(d, w, "stream consumers: who feeds the datasource", err)
		return true
	}
	return refuseStreamHeld(ctx, d, w, c, found, "The datasource is fed by %s: delete it first", "the consumer ", "who feeds the datasource")
}

// refuseStreamReaders is the 409 of deleting a connection consumers read through: the ones the
// person sees named, the others counted.
func refuseStreamReaders(ctx context.Context, d *Deps, w http.ResponseWriter, c *perm.Checker, connectionID int64) bool {
	found, err := streams.ReadersOf(ctx, d.DB, connectionID)
	if err != nil {
		fail(d, w, "stream consumers: who reads through the connection", err)
		return true
	}
	return refuseStreamHeld(ctx, d, w, c, found, "Consumers of a stream read through the connection (%s): delete them first", "", "who reads through the connection")
}

// refuseStreamHeld says the 409: `one` before the name of the only consumer, when it is one and seen.
func refuseStreamHeld(ctx context.Context, d *Deps, w http.ResponseWriter, c *perm.Checker, found []streams.Named, sentence, one, what string) bool {
	if len(found) == 0 {
		return false
	}
	var seen []string
	for _, n := range found {
		ok, err := c.Has(ctx, n.ProjectID, perm.View)
		if err != nil {
			fail(d, w, "stream consumers: "+what, err)
			return true
		}
		if ok {
			seen = append(seen, "'"+n.Name+"'")
		}
	}
	others := len(found) - len(seen)
	who := strings.Join(seen[:min(5, len(seen))], ", ")
	if len(seen) > 5 {
		who += ", …"
	}
	switch {
	case len(seen) == 0 && others == 1:
		who = "a consumer you cannot see"
	case len(seen) == 0:
		who = fmt.Sprintf("%d consumers you cannot see", others)
	case others > 0:
		who += fmt.Sprintf(" and %d you cannot see", others)
	}
	if one != "" && len(found) == 1 && len(seen) == 1 {
		who = one + seen[0]
	}
	detail(w, http.StatusConflict, fmt.Sprintf(sentence, who))
	return true
}

// foreignKeyViolation is a row that names another one gone meanwhile.
func foreignKeyViolation(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23503"
}
