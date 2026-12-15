package api

// The semantic models, piece 4a (docs/specs/semantic-models.md, «Asking a question» and «Asking
// (piece 4a)»): a model is asked a question (POST /semantic-models/{id}/query) and checked
// (POST /semantic-models/{id}/check), and publishing a model checks it first. A route of the Go
// gateway only. The gateway reads no formula: it resolves the tables the model names, with the
// authority the spec says, and the engine (backend/app/semantic, /semantic/check and
// /semantic/query) checks and answers.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/audit"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pystr"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/reports"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/semanticmodels"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/server"
)

func init() {
	register("semantic_models_ask", func(d *Deps) []server.Route {
		route := func(method, pattern string, h func(*Deps, http.ResponseWriter, *http.Request, *auth.Principal)) server.Route {
			return server.Route{Method: method, Pattern: pattern, Handler: server.Authed(d.Auth, pattern,
				func(w http.ResponseWriter, r *http.Request, p *auth.Principal) { h(d, w, r, p) })}
		}
		return []server.Route{
			route(http.MethodPost, "/semantic-models/{model_id}/query", askSemanticModel),
			route(http.MethodPost, "/semantic-models/{model_id}/query/cancel", cancelSemanticQuery),
			route(http.MethodPost, "/semantic-models/{model_id}/check", checkSemanticModel),
		}
	})
}

const (
	// smAskLimit is the most rows a question may ask for (the spec's).
	smAskLimit = 10000
	// smAskBody bounds a question's body: its filters may name many values.
	smAskBody = 4 << 20
	// smAskNames bounds the measures and the attributes of a question: how many, and how long each name
	smAskNames   = 200
	smAskNameLen = 300
	// smAuditText bounds what a list of the audit may take, written as JSON
	smAuditText = 4000

	smVersionDraft     = "draft"
	smVersionPublished = "published"
)

// smEngineWait is how long a question or a check may take, as a preview's; smAnswerMax is the most the
// gateway reads of an answer of the engine. Variables for the tests.
var (
	smEngineWait = 300 * time.Second
	smAnswerMax  = int64(64 << 20)
)

// What a person reads when the model cannot be asked with its publisher's authority. None of it
// names a datasource: whoever asks may not be allowed to read the one that is missing.
const (
	smRepublish = "The model can no longer read all its tables with the rights of whoever published it: " +
		"it must be published again by someone who can read them"
	smPublisherGone = "The person who published the model is no longer there to read its tables: " +
		"it must be published again by someone who can read them"
	smNoDataYet     = "The model cannot be asked yet: a table it reads has no data yet"
	smEngineGone    = "The engine is not answering: try again in a moment"
	smNotPublished  = "This semantic model is not published yet: publish it, or ask its draft (version \"draft\", which needs EDIT)"
	smTableGone     = "A table of the model can no longer be read (its data is gone): someone who may edit the model should check it"
	smSuperseded    = "A newer question took the place of this one"
	smTooLong       = "The question took too long and was stopped"
	smEngineGeneric = "The engine could not answer this question: try again later, or tell whoever edits the model"
	smEngineRefused = "The engine refused the request"
	smTooBig        = "The engine's answer is too large"
	smExplainReads  = "The chain shows the tables the model reads: it needs that you can read every one of them"
	smAsReads       = "Asking as someone else tries the row rules on the tables the model reads: on the published version it needs that you can read every one of them"
	smPublishEngine = "The model could not be verified because the engine is not answering, so it was not published: try again in a moment"
)

// ── shapes ────────────────────────────────────────────────────────────────────

// semanticAskIn is the body of a question (spec «Asking a question»).
type semanticAskIn struct {
	Measures   []string `json:"measures"`
	Attributes []string `json:"attributes"`
	// Columns are the attributes spread into columns (the pivot); the engine checks them
	Columns []string          `json:"columns"`
	Filters []json.RawMessage `json:"filters"`
	Sort    []json.RawMessage `json:"sort"`
	Limit   *int64            `json:"limit"`
	Version *string           `json:"version"`
	Explain bool              `json:"explain"`
	// As asks as someone else, to try the row rules (EDIT only): exactly one of a person or a group.
	As *semanticAsIn `json:"as"`
}

// semanticAsIn is who a question is asked as: a person (UserID) or a group (GroupID), never both.
type semanticAsIn struct {
	UserID  *int64 `json:"user_id"`
	GroupID *int64 `json:"group_id"`
}

// semanticAsOut says whose row rules an answer applied (only when the question asked as someone and the
// model has row rules): Kind is "user" or "group", Label the person's e-mail or the group's name.
type semanticAsOut struct {
	Kind    string `json:"kind"`
	UserID  *int64 `json:"user_id,omitempty"`
	GroupID *int64 `json:"group_id,omitempty"`
	Label   string `json:"label"`
}

// semanticDatasourceOut is a datasource a question read.
type semanticDatasourceOut struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// semanticAnswerOut is what a question answers. Version is the version asked, null for the draft.
type semanticAnswerOut struct {
	Columns     json.RawMessage         `json:"columns"`
	Rows        json.RawMessage         `json:"rows"`
	Truncated   bool                    `json:"truncated"`
	Warnings    []json.RawMessage       `json:"warnings"`
	Datasources []semanticDatasourceOut `json:"datasources"`
	Version     *int64                  `json:"version"`
	Engine      string                  `json:"engine"`
	Chain       json.RawMessage         `json:"chain,omitempty"`
	// Aggregate is the aggregate the answer was read from (only with `explain`, as the chain is); absent when
	// the tables were read.
	Aggregate string         `json:"aggregate,omitempty"`
	As        *semanticAsOut `json:"as,omitempty"`
}

// semanticCheckIn is the body of a check: Version is "draft" (the default) or the number of a version.
type semanticCheckIn struct {
	Version json.RawMessage `json:"version"`
	Keys    bool            `json:"keys"`
}

// semanticCheckOut is what a check found: the problems by element (the shape of a refused save's),
// and with `keys` what the scan of the dimensions counted, the warnings in words and the
// `last_check` written on the model.
type semanticCheckOut struct {
	Problems  []semanticmodels.Problem  `json:"problems"`
	Keys      *[]json.RawMessage        `json:"keys"`
	Warnings  []json.RawMessage         `json:"warnings"`
	LastCheck *semanticmodels.LastCheck `json:"last_check"`
}

// ── errors ────────────────────────────────────────────────────────────────────

// semanticRefusal is an answer the engine's failure comes to: its status and what to say.
type semanticRefusal struct {
	Status int
	Detail string
}

func (e *semanticRefusal) Error() string { return fmt.Sprintf("%d %s", e.Status, e.Detail) }

// semanticEngineFailure is the engine's refusal in the gateway's words: a model or a question
// that is wrong (the engine's 422: whoever asks may read what it says), a source that is gone, the
// engine's own error, a request knocked down. What it says of a source is not passed on (it may
// name where a datasource is). With `restricted` (a published version asked by someone who does
// not read every table it reads) only the words about the model and the question are passed on:
// the engine's own errors are told in general, and the original goes to the log.
func semanticEngineFailure(log *slog.Logger, status int, raw []byte, restricted bool) *semanticRefusal {
	said := string(raw)
	var o struct {
		Detail any `json:"detail"`
	}
	if json.Unmarshal(raw, &o) == nil && o.Detail != nil {
		if s, ok := o.Detail.(string); ok {
			said = s
		} else if b, err := json.Marshal(o.Detail); err == nil {
			said = string(b)
		}
	}
	said = pystr.Cut(said, 2000)
	general := func(code int, text string) *semanticRefusal {
		if log != nil {
			log.Warn("semantic models: the engine refused", "status", status, "detail", said)
		}
		return &semanticRefusal{code, text}
	}
	switch {
	case status == http.StatusGatewayTimeout:
		return &semanticRefusal{http.StatusGatewayTimeout, smTooLong}
	case status == http.StatusTooManyRequests:
		return &semanticRefusal{http.StatusTooManyRequests, "The engine is busy: try again in a moment"}
	case status == http.StatusConflict:
		return &semanticRefusal{http.StatusConflict, smSuperseded}
	case status == http.StatusNotFound:
		return &semanticRefusal{http.StatusUnprocessableEntity, smTableGone}
	case status == http.StatusUnprocessableEntity:
		return &semanticRefusal{http.StatusUnprocessableEntity, said}
	case status == http.StatusBadRequest:
		if restricted {
			return general(http.StatusUnprocessableEntity, smEngineGeneric)
		}
		return &semanticRefusal{http.StatusUnprocessableEntity, "The engine cannot answer this: " + said}
	case status >= 500:
		if restricted {
			return general(http.StatusBadGateway, smEngineGeneric)
		}
		return &semanticRefusal{http.StatusBadGateway, "The engine failed: " + said}
	}
	// any other 4xx (a 401, a 403…) is the gateway's fault with the engine, not the asker's
	return general(http.StatusBadGateway, smEngineRefused)
}

// semanticFail answers what a question or a check failed with.
func semanticFail(d *Deps, w http.ResponseWriter, what string, err error) {
	var refusal *semanticRefusal
	var ref *reports.Refusal
	switch {
	case errors.As(err, &refusal):
		detail(w, refusal.Status, refusal.Detail)
	case errors.As(err, &ref):
		server.JSON(w, ref.Status, map[string]any{"detail": ref.Detail})
	case errors.Is(err, context.Canceled):
		// the person closed the connection: nobody reads this, and it is no failure of the engine
		detail(w, 499, "The request was cancelled")
	default:
		fail(d, w, what, err)
	}
}

// semanticRefuse is the 422 of a model with problems, one per element.
func semanticRefuse(w http.ResponseWriter, text string, problems []semanticmodels.Problem) {
	server.JSON(w, http.StatusUnprocessableEntity, semanticModelRefusedOut{Detail: text, Problems: problems})
}

// ── the engine ────────────────────────────────────────────────────────────────

// semanticEngineCall sends one request to the engine and returns what it answered, at most
// smAnswerMax bytes of it. `restricted`: see semanticEngineFailure.
func (d *Deps) semanticEngineCall(ctx context.Context, path string, req map[string]any, restricted bool) ([]byte, error) {
	if d.Engine == nil {
		return nil, &semanticRefusal{http.StatusServiceUnavailable, smEngineGone}
	}
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	cctx, cancel := context.WithTimeout(ctx, smEngineWait)
	defer cancel()
	// what went wrong with the connection: too slow is a 504, a person who left is no engine down
	down := func(err error) error {
		switch {
		case errors.Is(err, context.Canceled) && ctx.Err() != nil:
			return context.Canceled
		case errors.Is(err, context.DeadlineExceeded):
			return &semanticRefusal{http.StatusGatewayTimeout, smTooLong}
		}
		return &semanticRefusal{http.StatusServiceUnavailable, smEngineGone}
	}
	hr, err := d.Engine.Request(cctx, http.MethodPost, path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	hr.Header.Set("Content-Type", "application/json")
	res, err := d.Engine.Do(hr)
	if err != nil {
		return nil, down(err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, smAnswerMax+1))
	if err != nil {
		return nil, down(err)
	}
	if int64(len(raw)) > smAnswerMax {
		return nil, &semanticRefusal{http.StatusBadGateway, smTooBig}
	}
	if res.StatusCode >= 400 {
		return nil, semanticEngineFailure(d.Log, res.StatusCode, raw, restricted)
	}
	return raw, nil
}

// semanticEngineName is the engine a model is asked on: the one the model names (`engine`), when the
// administrator lets it be used (otherwise the 422 says which are), or the installation's default, as the
// SQL scripts on the catalog pick it, except Polars, which answers no model (its formulas are not SQL): an
// installation whose default is Polars asks its models on the first other usable engine, in the preferred
// order; with none, Polars is sent and its refusal says the model needs another engine.
func (d *Deps) semanticEngineName(ctx context.Context, c *perm.Checker, def *semanticmodels.Definition) (string, error) {
	if d.Engine == nil {
		return "", &semanticRefusal{http.StatusServiceUnavailable, smEngineGone}
	}
	rs := &reports.Resolver{Q: d.DB, C: c, Engine: d.Engine, Log: d.Log, SQL: d.SQL}
	if def != nil && def.Engine != "" {
		return rs.PickEngine(ctx, def.Engine)
	}
	return semanticEngineOf(func(requested any) (string, error) { return rs.PickEngine(ctx, requested) })
}

// semanticEngineOf is the choice above over a picker: the default, or past Polars the first other
// engine the picker allows, in the preferred order.
func semanticEngineOf(pick func(requested any) (string, error)) (string, error) {
	name, err := pick(nil)
	if err != nil || name != "polars" {
		return name, err
	}
	for _, other := range []string{"duckdb", "chdb", "clickhouse", "bigquery"} {
		if got, err := pick(other); err == nil {
			return got, nil
		}
	}
	return name, nil
}

// semanticTables is the `tables` and the `permissions` of an engine request: only what the
// gateway resolved can be read.
func semanticTables(res *semanticmodels.Resolved) (map[string]any, []any) {
	// the catalog's columns ([{name, dtype}], the engine's own) spare the engine a read of each table's schema
	source := func(s semanticmodels.Source, schema bool) map[string]any {
		t := map[string]any{"source": map[string]any{"bucket": s.Bucket, "key": s.Key}}
		if cols, ok := semanticmodels.SchemaOf(s); ok && schema {
			t["columns"] = cols
		}
		return t
	}
	tables := map[string]any{}
	for alias, s := range res.Tables {
		tables[alias] = source(s, true)
	}
	perms := make([]any, 0, len(res.Permissions))
	for _, s := range res.Permissions {
		perms = append(perms, source(s, false))
	}
	return tables, perms
}

// semanticChecked is what the engine's check answered.
type semanticChecked struct {
	Problems []semanticmodels.Problem `json:"problems"`
	Keys     []json.RawMessage        `json:"keys"`
	Warnings []json.RawMessage        `json:"warnings"`
}

// semanticRunCheck asks the engine to check a model whose tables are resolved; with keys it scans
// the dimensions' keys too.
func (d *Deps) semanticRunCheck(ctx context.Context, c *perm.Checker, content string, def *semanticmodels.Definition,
	res *semanticmodels.Resolved, keys bool, slot string) (*semanticChecked, error) {
	engineName, err := d.semanticEngineName(ctx, c, def)
	if err != nil {
		return nil, err
	}
	tables, perms := semanticTables(res)
	raw, err := d.semanticEngineCall(ctx, "/semantic/check", map[string]any{"model": json.RawMessage(content), "tables": tables,
		"permissions": perms, "engine": engineName, "slot": slot, "keys": keys}, false)
	if err != nil {
		return nil, err
	}
	var out semanticChecked
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("the engine's check: %w: %.200s", err, raw)
	}
	if out.Problems == nil {
		out.Problems = []semanticmodels.Problem{}
	}
	if out.Warnings == nil {
		out.Warnings = []json.RawMessage{}
	}
	return &out, nil
}

// semanticGapProblems says what a person may not have of what the model names, as problems by
// element (an unreadable datasource and one that does not exist are said alike).
func semanticGapProblems(gaps []semanticmodels.Gap) []semanticmodels.Problem {
	out := make([]semanticmodels.Problem, 0, len(gaps))
	for _, g := range gaps {
		msg := fmt.Sprintf("There is no datasource %d that you may read", g.Ref.ID)
		if g.NoData {
			msg = fmt.Sprintf("The datasource «%s» has no data yet", g.Name)
		}
		out = append(out, semanticmodels.Problem{Path: g.Ref.Path, Item: g.Ref.Item, Message: msg})
	}
	return out
}

// ── the asker ─────────────────────────────────────────────────────────────────

// semanticAsker is who asks, for the row rules: their login (the e-mail, which is what people sign
// in with), their e-mail and the names of their groups.
func semanticAsker(ctx context.Context, d *Deps, u *auth.User) (map[string]any, error) {
	return semanticAskerOf(ctx, d, u.ID, u.Email)
}

// semanticAskerOf is the asker of a person known by id and e-mail.
func semanticAskerOf(ctx context.Context, d *Deps, id int64, email string) (map[string]any, error) {
	rows, err := d.DB.Query(ctx, `SELECT g.name FROM user_groups ug JOIN groups g ON g.id = ug.group_id
		WHERE ug.user_id = $1 ORDER BY g.name`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	groups := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		// a group named like an e-mail would be taken for the person whose e-mail it is (groups made
		// by single sign-on carry whatever the provider says): such a name is not sent
		if strings.Contains(name, "@") {
			continue
		}
		groups = append(groups, name)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return map[string]any{"login": email, "email": email, "groups": groups}, nil
}

// semanticAskAs is the asker a question "as" someone sends to the engine: the person's login, e-mail
// and groups, or for a group only that group (no login, no e-mail). A person who is gone, deactivated
// or a service account (one answer for the three: an id says nothing about who is behind it), a group
// that does not exist, and a group named like an e-mail (it is never sent) are a 422: the second
// result is what to say, empty when all is well. `shown` masks the e-mail for an observer, as the
// search of the candidates does.
func semanticAskAs(ctx context.Context, d *Deps, as *semanticAsIn, shown func(string) string) (map[string]any, *semanticAsOut, string, error) {
	switch {
	case as.UserID != nil && as.GroupID == nil:
		u, err := readUser(ctx, d.DB, *as.UserID)
		if err != nil {
			return nil, nil, "", err
		}
		if u == nil || !u.IsActive || u.IsService {
			return nil, nil, "There is no active person to ask as", nil
		}
		asker, err := semanticAskerOf(ctx, d, u.ID, u.Email)
		if err != nil {
			return nil, nil, "", err
		}
		return asker, &semanticAsOut{Kind: "user", UserID: &u.ID, Label: shown(u.Email)}, "", nil
	case as.GroupID != nil && as.UserID == nil:
		var name string
		err := d.DB.QueryRow(ctx, `SELECT name FROM groups WHERE id = $1`, *as.GroupID).Scan(&name)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, "There is no such group to ask as", nil
		}
		if err != nil {
			return nil, nil, "", err
		}
		if strings.Contains(name, "@") {
			return nil, nil, "A group whose name contains an @ cannot be used in a row rule, so it cannot be asked as", nil
		}
		return map[string]any{"login": "", "email": "", "groups": []string{name}},
			&semanticAsOut{Kind: "group", GroupID: as.GroupID, Label: name}, "", nil
	}
	return nil, nil, "Ask as a person (user_id) or as a group (group_id), not both and not neither", nil
}

// semanticPublisher is whose authority a published version is read with: whoever published it,
// who must still be there and active. The checker is theirs; why not is said without a table.
func semanticPublisher(ctx context.Context, d *Deps, m *semanticmodels.Model) (*perm.Checker, string, error) {
	if m.PublishedBy == nil {
		return nil, smPublisherGone, nil
	}
	u, err := readUser(ctx, d.DB, *m.PublishedBy)
	if err != nil {
		return nil, "", err
	}
	if u == nil || !u.IsActive {
		return nil, smPublisherGone, nil
	}
	return perm.For(d.DB, &u.User), "", nil
}

// ── reading a body ────────────────────────────────────────────────────────────

// semanticDecode reads a body of at most `limit` bytes into `into`, strictly (an unknown key is a
// 422); an empty body is an empty object.
func semanticDecode(w http.ResponseWriter, r *http.Request, limit int64, into any) bool {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			detail(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("The request is larger than %d bytes", limit))
		} else {
			detail(w, http.StatusBadRequest, "The request could not be read")
		}
		return false
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = []byte("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil || dec.More() {
		detail(w, http.StatusUnprocessableEntity, "The request is not valid JSON, or not of the expected shape")
		return false
	}
	return true
}

// jsonValue is a raw JSON value as the audit keeps it.
func jsonValue(raw []byte) any {
	v, err := pyjson.Loads(string(raw))
	if err != nil {
		return string(raw)
	}
	return v
}

// ── POST /semantic-models/{model_id}/query ────────────────────────────────────

// smAsk is a question being answered.
type smAsk struct {
	d       *Deps
	w       http.ResponseWriter
	r       *http.Request
	p       *auth.Principal
	c       *perm.Checker // the asker's
	m       *semanticmodels.Model
	in      *semanticAskIn
	draft   bool
	version *int64 // asked; nil: the draft
	// what the question read, to say it in the audit
	engineName string
	sources    []semanticmodels.Source
	rows       int
	// restricted: a published version asked by someone who does not read every table it reads
	restricted bool
	// asAs is who the question was asked as, once the model's row rules took it
	asAs *semanticAsOut
	// aggregate is the one the answer was read from, when one was
	aggregate string
}

// askSemanticModel is POST /semantic-models/{model_id}/query: the model asked a question in its
// own terms. VIEW opens the published version; the draft and `explain` need EDIT. A version is
// read with the authority of whoever published it, checked again at every question; the draft
// with the asker's own. The answer is the asker's: it is never cached.
func askSemanticModel(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal) {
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
	var in semanticAskIn
	if !semanticDecode(w, r, smAskBody, &in) {
		return
	}
	version := smVersionPublished
	if in.Version != nil {
		version = *in.Version
	}
	if version != smVersionPublished && version != smVersionDraft {
		detail(w, http.StatusUnprocessableEntity, "The version is \"published\" or \"draft\"")
		return
	}
	if in.Limit != nil && (*in.Limit < 1 || *in.Limit > smAskLimit) {
		detail(w, http.StatusUnprocessableEntity, fmt.Sprintf("The limit is between 1 and %d rows", smAskLimit))
		return
	}
	for _, names := range []struct {
		what string
		list []string
	}{{"measures", in.Measures}, {"attributes", in.Attributes}, {"columns", in.Columns}} {
		if len(names.list) > smAskNames {
			detail(w, http.StatusUnprocessableEntity, fmt.Sprintf("A question names at most %d %s", smAskNames, names.what))
			return
		}
		for _, n := range names.list {
			if utf8.RuneCountInString(n) > smAskNameLen {
				detail(w, http.StatusUnprocessableEntity, fmt.Sprintf("A name in %s is at most %d characters", names.what, smAskNameLen))
				return
			}
		}
	}
	s := &smAsk{d: d, w: w, r: r, p: p, c: c, m: m, in: &in, draft: version == smVersionDraft}
	// the draft and the chain are the author's: whoever only views gets the answer
	if (s.draft || in.Explain || in.As != nil) && !scEnsure(d, w, ctx, c, m.ProjectID, perm.Edit) {
		return
	}
	if !s.draft && m.PublishedVersion == nil {
		detail(w, http.StatusConflict, smNotPublished)
		return
	}
	// whatever a question's answer holds is one asker's: no cache between people
	w.Header().Set("Cache-Control", "private, no-store")
	s.answer()
}

// smAskSlot is the place of one person's question to one model on the preview worker: a newer question on it
// stops the one before, and «Stop» stops it (cancelSemanticQuery).
func smAskSlot(userID, modelID int64, draft bool) string {
	slot := fmt.Sprintf("u%d:sem:%d", userID, modelID)
	if draft {
		slot += ":draft"
	}
	return slot
}

// semanticCancelIn is the body of a question stopped: which version it asked.
type semanticCancelIn struct {
	Version *string `json:"version"`
}

// cancelSemanticQuery is POST /semantic-models/{model_id}/query/cancel: «Stop» on a question that takes long.
// The question running is stopped on the engine too (its query on the server with it), not only left
// unread. Only the caller's own question: the place is theirs. Nothing running is no error.
func cancelSemanticQuery(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	ids, ok := pathInts(w, r, "model_id")
	if !ok {
		return
	}
	c := perm.For(d.DB, &p.User)
	m, ok := semanticVisible(d, w, r, c, ids[0])
	if !ok {
		return
	}
	var in semanticCancelIn
	if !semanticDecode(w, r, 4096, &in) {
		return
	}
	version := smVersionPublished
	if in.Version != nil {
		version = *in.Version
	}
	if version != smVersionPublished && version != smVersionDraft {
		detail(w, http.StatusUnprocessableEntity, "The version is \"published\" or \"draft\"")
		return
	}
	body, _ := json.Marshal(map[string]string{"slot": smAskSlot(p.User.ID, m.ID, version == smVersionDraft)})
	d.forward(w, r, http.MethodPost, "/tasks/preview/cancel", body, false)
}

// readsAll says whether the asker may read every one of the sources themselves.
func (s *smAsk) readsAll(sources []semanticmodels.Source) (bool, error) {
	may := map[int64]bool{}
	for _, src := range sources {
		ok, known := may[src.ProjectID]
		if !known {
			var err error
			if ok, err = s.c.Has(s.r.Context(), src.ProjectID, perm.View); err != nil {
				return false, err
			}
			may[src.ProjectID] = ok
		}
		if !ok {
			return false, nil
		}
	}
	return true, nil
}

// refuse audits a question the model's problems stopped (the draft's) and answers them.
func (s *smAsk) refuse(text string, problems []semanticmodels.Problem) {
	s.audit("failure")
	semanticRefuse(s.w, text, problems)
}

// answer is the rest of a question once it is allowed: the content, the tables, the engine. Whatever
// stops it from here is audited.
func (s *smAsk) answer() {
	d, w, ctx, m := s.d, s.w, s.r.Context(), s.m
	content := m.Draft
	authority := s.c
	if !s.draft {
		s.version = m.PublishedVersion
		v, err := semanticmodels.GetVersion(ctx, d.DB, m.ID, *m.PublishedVersion)
		if err != nil || v == nil {
			s.failed(fmt.Errorf("the published version of model %d (%d): %v", m.ID, *m.PublishedVersion, err))
			return
		}
		content = v.Content
		var why string
		if authority, why, err = semanticPublisher(ctx, d, m); err != nil {
			s.failed(err)
			return
		} else if authority == nil {
			s.failed(&semanticRefusal{http.StatusUnprocessableEntity, why})
			return
		}
	}
	def, problems := semanticmodels.Check([]byte(content), true)
	if len(problems) > 0 {
		if s.draft {
			s.refuse("The model has errors and cannot be asked", problems)
		} else {
			s.failed(&semanticRefusal{http.StatusUnprocessableEntity, "The published model cannot be read any more: publish it again"})
		}
		return
	}
	res, gaps, err := semanticmodels.Resolve(ctx, authority, d.DB, def)
	if err != nil {
		s.failed(err)
		return
	}
	if len(gaps) > 0 {
		if s.draft {
			s.refuse("The model reads a datasource you cannot have", semanticGapProblems(gaps))
			return
		}
		why := smRepublish
		for _, g := range gaps {
			if g.NoData {
				why = smNoDataYet
			}
		}
		s.failed(&semanticRefusal{http.StatusUnprocessableEntity, why})
		return
	}
	// A materialized model's published version is asked over the table its run wrote (the engine's `flat`) when the
	// datasource is, as it stands, what a run wrote from this very version (spec «Materializing (piece 6)»); any
	// other case (published again since, the datasource gone or unreadable, the draft) is asked over the model's own tables.
	// A question that uses an attribute beyond a many-to-many join (a bridge) is asked over the tables too: the wide table
	// has one row for each fact row and holds none of them.
	var flat *semanticmodels.Flat
	if !s.draft && def.Mode == semanticmodels.ModeMaterialized && !def.NeedsTables(s.in.Attributes, s.in.Columns, s.in.Filters) {
		if flat, err = semanticmodels.FlatFor(ctx, authority, d.DB, m, *m.PublishedVersion); err != nil {
			s.failed(err)
			return
		}
	}
	if flat != nil {
		over := &semanticmodels.Resolved{Tables: map[string]semanticmodels.Source{}, Permissions: res.Permissions,
			Sources: []semanticmodels.Source{flat.Source}}
		seen := map[int64]bool{flat.Source.ID: true}
		for _, src := range res.Permissions {
			if src.ID != 0 && !seen[src.ID] {
				seen[src.ID] = true
				over.Sources = append(over.Sources, src)
			}
		}
		res = over
	}
	s.sources = res.Sources
	if !s.draft {
		all, err := s.readsAll(res.Sources)
		if err != nil {
			s.failed(err)
			return
		}
		s.restricted = !all
		// the chain holds the tables' sources and the values the row rules let people see: it is for
		// whoever could read all of it themselves
		if s.in.Explain && !all {
			detail(w, http.StatusForbidden, smExplainReads)
			return
		}
	}
	asker, err := semanticAsker(ctx, d, &s.p.User)
	if err != nil {
		s.failed(err)
		return
	}
	// "as": only the identity of the row rules changes; the tables were resolved above with the same
	// authority as ever. A model with no row rules has nothing to try and ignores it.
	if s.in.As != nil && len(def.RowRules) > 0 {
		// on the published version the tables are read with the publisher's authority: asking as
		// someone the rules let see more would hand rows of tables the asker cannot read. As for
		// the chain, it is for whoever could read all of it themselves
		if s.restricted {
			s.audit("failure")
			detail(w, http.StatusForbidden, smAsReads)
			return
		}
		shown, err := shownEmail(ctx, s.c)
		if err != nil {
			s.failed(err)
			return
		}
		var why string
		if asker, s.asAs, why, err = semanticAskAs(ctx, d, s.in.As, shown); err != nil {
			s.failed(err)
			return
		} else if why != "" {
			s.audit("failure")
			detail(w, http.StatusUnprocessableEntity, why)
			return
		}
	}
	if s.engineName, err = d.semanticEngineName(ctx, s.c, def); err != nil {
		s.failed(err)
		return
	}
	tables, perms := semanticTables(res)
	question := map[string]any{"measures": smStrings(s.in.Measures), "attributes": smStrings(s.in.Attributes),
		"columns": smStrings(s.in.Columns), "filters": smRaws(s.in.Filters), "sort": smRaws(s.in.Sort)}
	if s.in.Limit != nil {
		question["limit"] = *s.in.Limit
	}
	slot := smAskSlot(s.p.User.ID, m.ID, s.draft)
	req := map[string]any{"model": json.RawMessage(content), "tables": tables, "permissions": perms, "question": question,
		"asker": asker, "engine": s.engineName, "slot": slot, "explain": s.in.Explain}
	if flat != nil {
		wide := map[string]any{"bucket": flat.Source.Bucket, "key": flat.Source.Key, "columns": flat.Columns}
		if len(flat.Layout) > 0 && string(flat.Layout) != "null" {
			wide["layout"] = flat.Layout // the one the run used: the copy the engine finds is the one the run built
		}
		req["flat"] = wide
		// the aggregates the same run wrote: the engine picks the smallest that covers the question, or none
		if len(flat.Aggregates) > 0 {
			offered := make([]map[string]any, 0, len(flat.Aggregates))
			for _, a := range flat.Aggregates {
				o := map[string]any{"name": a.Name, "bucket": flat.Source.Bucket, "key": a.Key, "parts": a.Parts}
				if a.Rows != nil {
					o["rows"] = *a.Rows
				}
				offered = append(offered, o)
			}
			req["aggregates"] = offered
		}
	}
	raw, err := d.semanticEngineCall(ctx, "/semantic/query", req, s.restricted)
	if err != nil {
		s.failed(err)
		return
	}
	var ans struct {
		Columns   json.RawMessage   `json:"columns"`
		Rows      smRows            `json:"rows"`
		Truncated bool              `json:"truncated"`
		Warnings  []json.RawMessage `json:"warnings"`
		Chain     json.RawMessage   `json:"chain"`
		Aggregate string            `json:"aggregate"`
	}
	if err := json.Unmarshal(raw, &ans); err != nil {
		s.failed(fmt.Errorf("the engine's answer: %w: %.200s", err, raw))
		return
	}
	s.rows = ans.Rows.N
	if ans.Warnings == nil {
		ans.Warnings = []json.RawMessage{}
	}
	// the keys that repeat, from the last check of what is being asked
	ans.Warnings = append(ans.Warnings, semanticmodels.ParseLastCheck(m.LastCheck).WarningsFor(s.version, m.Draft)...)
	seen, err := s.visibleSources()
	if err != nil {
		s.failed(err)
		return
	}
	out := semanticAnswerOut{Columns: ans.Columns, Rows: ans.Rows.Raw, Truncated: ans.Truncated, Warnings: ans.Warnings,
		Datasources: seen, Version: s.version, Engine: s.engineName, As: s.asAs}
	s.aggregate = ans.Aggregate
	if s.in.Explain {
		out.Chain, out.Aggregate = ans.Chain, ans.Aggregate
	}
	s.audit("success")
	server.JSON(w, http.StatusOK, out)
}

// smRows is the rows of an answer, kept as they came and counted in the same pass.
type smRows struct {
	Raw json.RawMessage
	N   int
}

func (r *smRows) UnmarshalJSON(b []byte) error {
	r.Raw = append(json.RawMessage(nil), b...)
	r.N = countElements(b)
	return nil
}

// countElements counts the elements of a JSON array at its top level, without reading them again.
func countElements(b []byte) int {
	depth, n, inString, escaped, any := 0, 0, false, false, false
	for _, c := range b {
		if inString {
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString, any = true, true
		case '[', '{':
			depth++
			if depth > 1 {
				any = true
			}
		case ']', '}':
			depth--
		case ',':
			if depth == 1 {
				n++
			}
		case ' ', '\n', '\t', '\r':
		default:
			if depth >= 1 {
				any = true
			}
		}
	}
	if any {
		n++
	}
	return n
}

// visibleSources is the datasources read that the asker may see: a name they cannot read is not told.
func (s *smAsk) visibleSources() ([]semanticDatasourceOut, error) {
	out := []semanticDatasourceOut{}
	may := map[int64]bool{}
	for _, src := range s.sources {
		ok, known := may[src.ProjectID]
		if !known {
			var err error
			if ok, err = s.c.Has(s.r.Context(), src.ProjectID, perm.View); err != nil {
				return nil, err
			}
			may[src.ProjectID] = ok
		}
		if ok {
			out = append(out, semanticDatasourceOut{ID: src.ID, Name: src.Name})
		}
	}
	return out, nil
}

// failed audits a question that did not get its answer and says why.
func (s *smAsk) failed(err error) {
	s.audit("failure")
	semanticFail(s.d, s.w, "semantic models: a question", err)
}

func smStrings(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

func smRaws(v []json.RawMessage) []json.RawMessage {
	if v == nil {
		return []json.RawMessage{}
	}
	return v
}

// smAuditList is a list as the audit keeps it: whole, or when its JSON is longer than smAuditText a
// text of that many characters (the record says what was asked, not a list of thousands).
func smAuditList(items []any) any {
	if text, err := json.Marshal(items); err == nil && len(text) > smAuditText {
		return []any{pystr.Cut(string(text), smAuditText)}
	}
	return items
}

// audit is the question's record: what was asked, of which version, what was read, how many rows.
func (s *smAsk) audit(outcome string) {
	version := any(smVersionDraft)
	if s.version != nil {
		version = *s.version
	}
	filters, measures, attributes, read := []any{}, []any{}, []any{}, []any{}
	for _, f := range s.in.Filters {
		filters = append(filters, jsonValue(f))
	}
	for _, src := range s.sources {
		read = append(read, pyjson.Object{{Key: "id", Value: src.ID}, {Key: "name", Value: src.Name}})
	}
	for _, v := range s.in.Measures {
		measures = append(measures, v)
	}
	for _, v := range s.in.Attributes {
		attributes = append(attributes, v)
	}
	columns := []any{}
	for _, v := range s.in.Columns {
		columns = append(columns, v)
	}
	info := pyjson.Object{{Key: "measures", Value: smAuditList(measures)}, {Key: "attributes", Value: smAuditList(attributes)}, {Key: "columns", Value: smAuditList(columns)},
		{Key: "filters", Value: smAuditList(filters)}, {Key: "version", Value: version}, {Key: "explain", Value: s.in.Explain},
		{Key: "engine", Value: s.engineName}, {Key: "datasources", Value: smAuditList(read)}, {Key: "rows", Value: int64(s.rows)}}
	if s.aggregate != "" {
		info = append(info, pyjson.KV{Key: "aggregate", Value: s.aggregate})
	}
	// who was asked as (a question that asked as someone, on a model that has row rules)
	if s.asAs != nil {
		who := pyjson.Object{{Key: "kind", Value: s.asAs.Kind}, {Key: "label", Value: s.asAs.Label}}
		if s.asAs.UserID != nil {
			who = append(who, pyjson.KV{Key: "user_id", Value: *s.asAs.UserID})
		}
		if s.asAs.GroupID != nil {
			who = append(who, pyjson.KV{Key: "group_id", Value: *s.asAs.GroupID})
		}
		info = append(info, pyjson.KV{Key: "as", Value: who})
	}
	audit.Record(s.r.Context(), s.d.DB, s.d.Log, audit.Event{Actor: &s.p.User, Action: "semantic_model.query", Outcome: outcome,
		TargetType: scPtrStr("semantic_model"), TargetID: scPtrInt(s.m.ID), TargetLabel: scPtrStr(s.m.Name), Detail: info})
}

// ── POST /semantic-models/{model_id}/check ────────────────────────────────────

// checkSemanticModel is POST /semantic-models/{model_id}/check: the problems of the draft or of a
// version, element by element, and with `keys` how many keys repeat in each dimension (which scans
// them, and is kept on the model as `last_check`). Needs EDIT; the tables are read with the
// rights of whoever asks.
func checkSemanticModel(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal) {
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
	var in semanticCheckIn
	if !semanticDecode(w, r, 4<<10, &in) {
		return
	}
	var version *int64 // nil: the draft
	if v := bytes.TrimSpace(in.Version); len(v) > 0 && string(v) != "null" && string(v) != `"`+smVersionDraft+`"` {
		var n int64
		if json.Unmarshal(v, &n) != nil || n < 1 {
			detail(w, http.StatusUnprocessableEntity, "The version is \"draft\" or the number of a version")
			return
		}
		version = &n
	}
	content := m.Draft
	if version != nil {
		v, err := semanticmodels.GetVersion(ctx, d.DB, m.ID, *version)
		if err != nil {
			fail(d, w, "semantic models: the version", err)
			return
		}
		if v == nil {
			detail(w, http.StatusNotFound, "Version not found")
			return
		}
		content = v.Content
	}
	out := semanticCheckOut{Problems: []semanticmodels.Problem{}, Warnings: []json.RawMessage{}}
	def, problems := semanticmodels.Check([]byte(content), true)
	if len(problems) == 0 {
		var err error
		if problems, err = semanticmodels.CheckAccess(ctx, c, d.DB, def); err != nil {
			fail(d, w, "semantic models: the access", err)
			return
		}
	}
	var res *semanticmodels.Resolved
	if len(problems) == 0 {
		var gaps []semanticmodels.Gap
		var err error
		if res, gaps, err = semanticmodels.Resolve(ctx, c, d.DB, def); err != nil {
			fail(d, w, "semantic models: the tables", err)
			return
		}
		problems = semanticGapProblems(gaps)
	}
	if len(problems) > 0 {
		out.Problems = problems
		server.JSON(w, http.StatusOK, out)
		return
	}
	checked, err := d.semanticRunCheck(ctx, c, content, def, res, in.Keys, fmt.Sprintf("u%d:semc:%d", p.User.ID, m.ID))
	if err != nil {
		semanticFail(d, w, "semantic models: the check", err)
		return
	}
	out.Problems, out.Warnings = checked.Problems, checked.Warnings
	if checked.Keys != nil {
		out.Keys = &checked.Keys
	}
	// what repeats is kept on the model: for the draft (its part), or for a version only when it is the
	// published one; a check of an older version answers and writes nothing
	if in.Keys && len(checked.Problems) == 0 && checked.Keys != nil {
		last, written, err := d.semanticStore().SaveCheck(ctx, m.ID, semanticmodels.NewCheck(time.Now(), version, content, checked.Keys, checked.Warnings))
		if err != nil {
			fail(d, w, "semantic models: saving the check", err)
			return
		}
		if written {
			out.LastCheck = last
		}
	}
	server.JSON(w, http.StatusOK, out)
}

// ── publishing ────────────────────────────────────────────────────────────────

// semanticVerify is what publishing does before it freezes a version: the engine reads the model's
// formulas and scans the dimensions' keys, with the publisher's rights. Problems stop the
// publication (the 422 is answered here, false); keys that repeat do not, they are the warnings of
// the last check, which the caller writes once the version has its number.
func semanticVerify(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal, c *perm.Checker, m *semanticmodels.Model,
	def *semanticmodels.Definition) (*semanticChecked, bool) {
	ctx := r.Context()
	res, gaps, err := semanticmodels.Resolve(ctx, c, d.DB, def)
	if err != nil {
		fail(d, w, "semantic models: the tables", err)
		return nil, false
	}
	if len(gaps) > 0 {
		semanticRefuse(w, "The model has errors and cannot be published", semanticGapProblems(gaps))
		return nil, false
	}
	checked, err := d.semanticRunCheck(ctx, c, m.Draft, def, res, true, fmt.Sprintf("u%d:semp:%d", p.User.ID, m.ID))
	if err != nil {
		var refusal *semanticRefusal
		if errors.As(err, &refusal) && refusal.Status == http.StatusServiceUnavailable {
			err = &semanticRefusal{refusal.Status, smPublishEngine}
		}
		semanticFail(d, w, "semantic models: verifying the model", err)
		return nil, false
	}
	if len(checked.Problems) > 0 {
		semanticRefuse(w, "The model has errors and cannot be published", checked.Problems)
		return nil, false
	}
	return checked, true
}

// semanticKeyWarnings counts the dimensions whose key repeats in a check.
func semanticKeyWarnings(c *semanticChecked) int {
	n := 0
	for _, w := range c.Warnings {
		var o struct {
			Code string `json:"code"`
		}
		if json.Unmarshal(w, &o) == nil && strings.EqualFold(o.Code, "key_repeats") {
			n++
		}
	}
	return n
}
