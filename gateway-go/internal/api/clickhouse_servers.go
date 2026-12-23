package api

// The additional external ClickHouse servers (docs/specs/clickhouse-servers.md): the administrator defines them here,
// one row of engine_settings each, and they reach the engine with the panel's other values. The default server keeps
// its own settings (api/engine_settings_write.go).

import (
	"bytes"
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/apitokens"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/audit"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/deps"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/enginepolicy"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyd"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/server"
)

const (
	engineTooOldForServers = "The engine is an older version that knows one ClickHouse server only: update it"
	defaultServerFirst     = "Set up the installation's ClickHouse first: the other servers come after it"
	// a server that is off takes its connection timeout to say so
	clickhouseCallTimeout = 150 * time.Second
)

// clickhouseServerIn is the body of a save and of a test: the fields of the server, as the panel holds them. A
// password left out keeps the saved one; an empty one means «no password».
var clickhouseServerIn = pyd.NewModel("ClickHouseServerIn",
	pyd.F("values", pyd.Dict(pyd.Optional(pyd.Union(pyd.Bool().Strict(), pyd.Int().Strict(), pyd.Float().Strict(), pyd.Str().Strict()))).MaxLen(60)),
)

func init() {
	register("clickhouse_servers", func(d *Deps) []server.Route {
		admin := func(route string, h deps.Handler) http.Handler {
			return withBody(superuser(d, route, func(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
				if ref := apitokens.DenyIfFromToken(r, p, noSettingsFromToken); ref != nil {
					server.Refuse(w, ref)
					return
				}
				h(w, r, p)
			}))
		}
		const one = "/admin/clickhouse-servers/{name}"
		return []server.Route{
			{Method: http.MethodGet, Pattern: "/admin/clickhouse-servers", Handler: observer(d, "/admin/clickhouse-servers", readClickHouseServers(d))},
			{Method: http.MethodPut, Pattern: one, Handler: admin(one, writeClickHouseServer(d))},
			{Method: http.MethodDelete, Pattern: one, Handler: admin(one, removeClickHouseServer(d))},
			{Method: http.MethodPost, Pattern: one + "/check", Handler: admin(one+"/check", checkClickHouseServer(d))},
		}
	})
}

// ── what the engine says a server is made of ─────────────────────────────────────────────────

type serverSpec struct {
	max        int64
	labelMax   int64
	rollout    []string
	fields     []any
	kinds      map[string]string
	connection map[string]bool
}

// serverSpecOf reads the engine's catalog; nil when the engine does not know the additional servers.
func serverSpecOf(catalog any) *serverSpec {
	o, _ := toPyjson(catalog).(pyjson.Object)
	said, ok := o.Value("clickhouse_servers").(pyjson.Object)
	if !ok {
		return nil
	}
	s := &serverSpec{kinds: map[string]string{}, connection: map[string]bool{}}
	s.max, _ = said.Value("max").(int64)
	s.labelMax, _ = said.Value("label_max").(int64)
	comps, _ := said.Value("rollout").([]any)
	for _, c := range comps {
		if name, isText := c.(string); isText {
			s.rollout = append(s.rollout, name)
		}
	}
	s.fields, _ = said.Value("fields").([]any)
	for _, e := range s.fields {
		f, _ := e.(pyjson.Object)
		name, _ := f.Value("field").(string)
		s.kinds[name], _ = f.Value("kind").(string)
		s.connection[name] = f.Value("connection") == true
	}
	return s
}

// savedServer is a server's row as saved; nil when it is not an object.
func savedServer(r engineSettingRow) pyjson.Object {
	if r.ValueJSON == nil {
		return nil
	}
	v, err := pyjson.Loads(*r.ValueJSON)
	if err != nil {
		return nil
	}
	o, _ := v.(pyjson.Object)
	return o
}

// masked is a server's row as it may be shown: a password only as set or not.
func (s *serverSpec) masked(row pyjson.Object) map[string]any {
	out := map[string]any{}
	for _, kv := range row {
		out[kv.Key] = maskedSetting(s.kinds[kv.Key], kv.Value)
	}
	return out
}

// ── what uses a server ───────────────────────────────────────────────────────────────────────

// EngineUse is an object that names an engine.
type EngineUse struct {
	Kind      string `json:"kind"`
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	ProjectID int64  `json:"project_id"`
}

// engineUses is what names each engine now, in one pass: the flows (development or production), and the models (the
// draft or the published version), reports, dashboards, data APIs and SQL scripts (their current version) and saved
// views whose definition has it. The older versions do not count: one brought back says that its server is not there.
func engineUses(ctx context.Context, q perm.Querier) (map[string][]EngineUse, error) {
	rows, err := q.Query(ctx, `
		WITH defined(kind, id, name, project_id, content) AS (
			SELECT 'semantic_model', id, name, project_id, draft FROM semantic_models
			UNION ALL SELECT 'semantic_model', o.id, o.name, o.project_id, v.content FROM semantic_models o
				JOIN semantic_model_versions v ON v.model_id = o.id AND v.version = o.published_version
			UNION ALL SELECT 'report', o.id, o.name, o.project_id, v.content FROM reports o
				JOIN report_versions v ON v.report_id = o.id AND v.version = o.current_version
			UNION ALL SELECT 'dashboard', o.id, o.name, o.project_id, v.content FROM dashboards o
				JOIN dashboard_versions v ON v.dashboard_id = o.id AND v.version = o.current_version
			UNION ALL SELECT 'data_api', o.id, o.name, o.project_id, v.content FROM data_apis o
				JOIN data_api_versions v ON v.data_api_id = o.id AND v.version = o.current_version
			UNION ALL SELECT 'sql_script', o.id, o.name, o.project_id, v.content FROM sql_scripts o
				JOIN sql_script_versions v ON v.script_id = o.id AND v.version = o.current_version
			UNION ALL SELECT 'saved_view', id, name, project_id, spec FROM saved_views)
		SELECT d.kind AS kind, d.id AS id, d.name AS name, d.project_id, named[1]
			FROM defined d CROSS JOIN LATERAL regexp_matches(d.content, '"engine"\s*:\s*"([^"\\]+)"', 'g') AS named
		UNION SELECT 'flow', id, name, project_id, engine FROM flows
		UNION SELECT 'flow', id, name, project_id, production_engine FROM flows WHERE production_engine IS NOT NULL
		ORDER BY kind, name, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]EngineUse{}
	for rows.Next() {
		var u EngineUse
		var id string
		if err := rows.Scan(&u.Kind, &u.ID, &u.Name, &u.ProjectID, &id); err != nil {
			return nil, err
		}
		out[id] = append(out[id], u)
	}
	return out, rows.Err()
}

// ── reading ──────────────────────────────────────────────────────────────────────────────────

// ClickHouseServerOut is a server in the panel.
type ClickHouseServerOut struct {
	Name     string `json:"name"`
	EngineID string `json:"engine_id"`
	// Values are its fields, the label among them; a password is only true or false.
	Values  map[string]any `json:"values"`
	Allowed bool           `json:"allowed"`
	// Ready says that the engine has restarted since it was added: before, it is in no menu.
	Ready     bool        `json:"ready"`
	Uses      []EngineUse `json:"uses"`
	UpdatedAt string      `json:"updated_at"`
	UpdatedBy *string     `json:"updated_by"`
}

// ClickHouseServersOut is GET /admin/clickhouse-servers.
type ClickHouseServersOut struct {
	Servers []ClickHouseServerOut `json:"servers"`
	// Fields are the fields a server has, with their kinds, limits and defaults, as the engine says them.
	Fields       []any `json:"fields"`
	Max          int64 `json:"max"`
	LabelMax     int64 `json:"label_max"`
	Editable     bool  `json:"editable"`
	PanelEnabled bool  `json:"panel_enabled"`
}

// serversCatalog is the engine's catalog and what it says of the servers; refused (and false) when the engine does
// not answer or is too old.
func serversCatalog(ctx context.Context, d *Deps, w http.ResponseWriter) (any, *serverSpec, bool) {
	cat, status, err := engineCatalog(ctx, d)
	if err != nil || (status != 0 && status != http.StatusNotFound) {
		detail(w, http.StatusServiceUnavailable, engineSettingsNoReply)
		return nil, nil, false
	}
	spec := serverSpecOf(cat)
	if status == http.StatusNotFound || spec == nil {
		detail(w, http.StatusServiceUnavailable, engineTooOldForServers)
		return nil, nil, false
	}
	return cat, spec, true
}

func readClickHouseServers(d *Deps) deps.Handler {
	return func(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
		ctx := r.Context()
		_, spec, ok := serversCatalog(ctx, d, w)
		if !ok {
			return
		}
		full, err := perm.For(d.DB, &p.User).IsAdmin(ctx)
		if err != nil {
			fail(d, w, "clickhouse servers", err)
			return
		}
		rows, err := savedEngineSettings(ctx, d.DB)
		if err != nil {
			fail(d, w, "clickhouse servers", err)
			return
		}
		off, err := enginepolicy.Disabled(ctx, d.DB)
		if err != nil {
			fail(d, w, "clickhouse servers", err)
			return
		}
		uses, err := engineUses(ctx, d.DB)
		if err != nil {
			fail(d, w, "clickhouse servers", err)
			return
		}
		ready := engineIDs(ctx, d)
		out := ClickHouseServersOut{Servers: []ClickHouseServerOut{}, Fields: spec.fields, Max: spec.max, LabelMax: spec.labelMax,
			Editable: full && d.Panel.FromPanel() && p.TokenName == "", PanelEnabled: d.Panel.FromPanel()}
		for _, key := range serverKeys(rows) {
			row := rows[key]
			name := strings.TrimPrefix(key, enginepolicy.ServerPrefix)
			id := enginepolicy.ServerID(name)
			s := ClickHouseServerOut{Name: name, EngineID: id, Values: spec.masked(savedServer(row)), Allowed: !off[id], Ready: ready[id],
				Uses: append([]EngineUse{}, uses[id]...), UpdatedAt: pyjson.Isoformat(row.UpdatedAt)}
			if by, isText := updatedBy(row.UpdatedBy, full).(string); isText {
				s.UpdatedBy = &by
			}
			out.Servers = append(out.Servers, s)
		}
		server.JSON(w, http.StatusOK, out)
	}
}

func serverKeys(rows map[string]engineSettingRow) []string {
	var keys []string
	for k := range rows {
		if strings.HasPrefix(k, enginepolicy.ServerPrefix) {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return keys
}

// engineIDs are the engines the engine's process has now; none when it does not say.
func engineIDs(ctx context.Context, d *Deps) map[string]bool {
	out := map[string]bool{}
	v, status, err := engineGet(ctx, d, "/engines")
	if err != nil || status != 0 {
		return out
	}
	list, _ := toPyjson(v).([]any)
	for _, e := range list {
		o, _ := e.(pyjson.Object)
		if id, isText := o.Value("id").(string); isText && o.Value("available") == true {
			out[id] = true
		}
	}
	return out
}

// ── saving ───────────────────────────────────────────────────────────────────────────────────

func writeErrors(w http.ResponseWriter, errs ...any) {
	writePyStatus(w, http.StatusUnprocessableEntity, pyjson.Object{{Key: "detail", Value: pyjson.Object{{Key: "errors", Value: errs}}}})
}

func serverError(key, field, code string) pyjson.Object {
	e := pyjson.Object{{Key: "key", Value: key}}
	if field != "" {
		e = append(e, pyjson.KV{Key: "field", Value: field})
	}
	return append(e, pyjson.KV{Key: "code", Value: code})
}

// serverRow is the row asked for: the passwords typed encrypted, those left out as they were saved. A field left out
// is not kept: it has its default, which the engine knows.
func serverRow(d *Deps, spec *serverSpec, key string, given *pyd.Object, saved pyjson.Object) (pyjson.Object, []any, error) {
	values := pyd.NewObject()
	for _, k := range given.Keys() {
		if v, _ := given.Get(k); v != nil {
			values.Set(k, v)
		}
	}
	row, wrong, err := sealed(d, spec.kinds, values)
	if err != nil {
		return nil, nil, err
	}
	errs := []any{}
	for _, e := range wrong { // sealed names the field as the key
		o := e.(pyjson.Object)
		errs = append(errs, serverError(key, o.Value("key").(string), o.Value("code").(string)))
	}
	for _, kv := range saved {
		if _, typed := row.Get(kv.Key); !typed && spec.kinds[kv.Key] == "secret" {
			row = append(row, kv)
		}
	}
	return row, errs, nil
}

// beginServers opens the transaction of a change to the settings and holds their lock; the caller rolls it back.
func beginServers(ctx context.Context, d *Deps, w http.ResponseWriter) (pgx.Tx, bool) {
	if !d.Panel.FromPanel() {
		detail(w, http.StatusForbidden, envOnlyEngine)
		return nil, false
	}
	tx, err := d.DB.Begin(ctx)
	if err != nil {
		fail(d, w, "clickhouse servers", err)
		return nil, false
	}
	got, err := lockSettings(ctx, tx, engineSettingsLock)
	if err == nil && got {
		return tx, true
	}
	_ = tx.Rollback(ctx)
	if err != nil {
		fail(d, w, "clickhouse servers", err)
	} else {
		detail(w, http.StatusConflict, "Another change to the settings is in progress: try again in a moment")
	}
	return nil, false
}

// savedForEngine is every saved value as it is sent to the engine; false when one cannot be read.
func savedForEngine(ctx context.Context, tx pgx.Tx, rows map[string]engineSettingRow) (pyjson.Object, bool) {
	out := pyjson.Object{}
	for _, k := range sortedRowKeys(ctx, tx) {
		if fromGateway[k] {
			continue
		}
		v, ok := engineSettingValue(rows[k])
		if !ok {
			return nil, false
		}
		out = append(out, pyjson.KV{Key: k, Value: v})
	}
	return out, true
}

func writeClickHouseServer(d *Deps) deps.Handler {
	return func(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
		name := r.PathValue("name")
		key := enginepolicy.ServerPrefix + name
		var ps pyd.Params
		body := ps.Body(bodyOf(r), clickhouseServerIn)
		if !validated(w, &ps) {
			return
		}
		if !enginepolicy.ServerName(name) {
			writeErrors(w, serverError(key, "", "name"))
			return
		}
		ctx := r.Context()
		tx, ok := beginServers(ctx, d, w)
		if !ok {
			return
		}
		defer tx.Rollback(ctx)
		cat, spec, ok := serversCatalog(ctx, d, w)
		if !ok {
			return
		}
		rows, err := savedEngineSettings(ctx, tx)
		if err != nil {
			fail(d, w, "clickhouse servers", err)
			return
		}
		old, exists := rows[key]
		saved := savedServer(old)
		if !exists {
			if clickhouseMissing(cat) {
				detail(w, http.StatusConflict, defaultServerFirst)
				return
			}
			if int64(len(serverKeys(rows))) >= spec.max {
				writeErrors(w, append(serverError(key, "", "too_many"), pyjson.KV{Key: "limit", Value: spec.max}))
				return
			}
		}
		row, errs, err := serverRow(d, spec, key, body.Get("values").(*pyd.Object), saved)
		if err != nil {
			fail(d, w, "clickhouse servers", err)
			return
		}
		if len(errs) > 0 {
			writeErrors(w, errs...)
			return
		}
		changes, restart := pyjson.Object{}, !exists
		for _, kv := range append(append(pyjson.Object{}, saved...), row...) {
			from, to := saved.Value(kv.Key), row.Value(kv.Key)
			if _, seen := changes.Get(kv.Key); seen || pyEqual(from, to) {
				continue
			}
			changes = append(changes, pyjson.KV{Key: kv.Key, Value: pyjson.Object{{Key: "from", Value: maskedSetting(spec.kinds[kv.Key], from)},
				{Key: "to", Value: maskedSetting(spec.kinds[kv.Key], to)}}})
			restart = restart || spec.connection[kv.Key]
		}
		if exists && len(changes) == 0 {
			_ = tx.Rollback(ctx)
			readClickHouseServers(d)(w, r, p)
			return
		}
		before, ok := savedForEngine(ctx, tx, rows)
		if !ok {
			server.InternalError(w)
			return
		}
		if _, ok := applyOnEngine(ctx, d, w, before, pyjson.Object{{Key: key, Value: row}}, []string{key}); !ok {
			return
		}
		now := time.Now().UTC()
		if restart {
			if err := markRollouts(ctx, tx, spec.rollout, now); err != nil {
				fail(d, w, "clickhouse servers", err)
				return
			}
		}
		if err := saveEngineSetting(ctx, tx, key, row, now, p.User.Email); err != nil {
			fail(d, w, "clickhouse servers", err)
			return
		}
		if err := tx.Commit(ctx); err != nil {
			fail(d, w, "clickhouse servers", err)
			return
		}
		action := "clickhouse_server.update"
		if !exists {
			action = "clickhouse_server.create"
		}
		auditServer(ctx, d, p, action, name, pyjson.Object{{Key: "changes", Value: changes}})
		readClickHouseServers(d)(w, r, p)
	}
}

func auditServer(ctx context.Context, d *Deps, p *auth.Principal, action, name string, detail pyjson.Object) {
	kind, label := "clickhouse_server", enginepolicy.ServerID(name)
	audit.Record(ctx, d.DB, d.Log, audit.Event{Actor: &p.User, Action: action, TargetType: &kind, TargetLabel: &label, Detail: detail})
}

// clickhouseMissing says whether this installation has no default ClickHouse server.
func clickhouseMissing(catalog any) bool {
	o, _ := toPyjson(catalog).(pyjson.Object)
	list, _ := o.Value("unavailable").([]any)
	return slices.Contains(list, any("clickhouse"))
}

// ── removing ─────────────────────────────────────────────────────────────────────────────────

// ServerInUse is the 409 of a removal: `detail.code` is `in_use`, with what uses the server, or `copies_left` when the
// server did not answer and its copies stay in `detail.database`, in tables that begin with `detail.prefix`; asked
// again with `leave_copies=true` it is removed all the same.
type ServerInUse struct {
	Detail ServerInUseDetail `json:"detail"`
}

// ServerInUseDetail is ServerInUse's detail.
type ServerInUseDetail struct {
	Code     string      `json:"code"`
	Uses     []EngineUse `json:"uses,omitempty"`
	Error    string      `json:"error,omitempty"`
	Database string      `json:"database,omitempty"`
	Prefix   string      `json:"prefix,omitempty"`
}

func removeClickHouseServer(d *Deps) deps.Handler {
	return func(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
		name := r.PathValue("name")
		key, id := enginepolicy.ServerPrefix+name, enginepolicy.ServerID(name)
		var ps pyd.Params
		leave := ps.Query(pyd.ParseQuery(r.URL.RawQuery), "leave_copies", pyd.Bool(), false)
		if !validated(w, &ps) {
			return
		}
		ctx := r.Context()
		tx, ok := beginServers(ctx, d, w)
		if !ok {
			return
		}
		defer tx.Rollback(ctx)
		rows, err := savedEngineSettings(ctx, tx)
		if err != nil {
			fail(d, w, "clickhouse servers", err)
			return
		}
		if _, exists := rows[key]; !exists {
			detail(w, http.StatusNotFound, "Server not found")
			return
		}
		uses, err := engineUses(ctx, tx)
		if err != nil {
			fail(d, w, "clickhouse servers", err)
			return
		}
		if used := uses[id]; len(used) > 0 {
			server.JSON(w, http.StatusConflict, ServerInUse{ServerInUseDetail{Code: "in_use", Uses: used}})
			return
		}
		_, spec, ok := serversCatalog(ctx, d, w)
		if !ok {
			return
		}
		if leave != true {
			left, err := dropServerCopies(ctx, d, name)
			if err != nil {
				detail(w, http.StatusServiceUnavailable, nothingChanged)
				return
			}
			if left != nil {
				server.JSON(w, http.StatusConflict, ServerInUse{*left})
				return
			}
		}
		before, ok := savedForEngine(ctx, tx, rows)
		if !ok {
			server.InternalError(w)
			return
		}
		if _, ok := applyOnEngine(ctx, d, w, before, pyjson.Object{{Key: key, Value: nil}}, []string{key}); !ok {
			return
		}
		if _, err := tx.Exec(ctx, `DELETE FROM engine_settings WHERE key = $1`, key); err != nil {
			fail(d, w, "clickhouse servers", err)
			return
		}
		// another server of this name, one day, starts allowed as any new one
		if _, err := tx.Exec(ctx, `DELETE FROM disabled_engines WHERE engine_id = $1`, id); err != nil {
			fail(d, w, "clickhouse servers", err)
			return
		}
		if err := markRollouts(ctx, tx, spec.rollout, time.Now().UTC()); err != nil {
			fail(d, w, "clickhouse servers", err)
			return
		}
		if err := tx.Commit(ctx); err != nil {
			fail(d, w, "clickhouse servers", err)
			return
		}
		auditServer(ctx, d, p, "clickhouse_server.delete", name, pyjson.Object{{Key: "copies_left", Value: leave}})
		readClickHouseServers(d)(w, r, p)
	}
}

// dropServerCopies asks the engine to drop the copies kept on a server; what is left there when it does not answer.
func dropServerCopies(ctx context.Context, d *Deps, name string) (*ServerInUseDetail, error) {
	res, raw, err := engineCall(ctx, d, "/settings/clickhouse-servers/"+url.PathEscape(name)+"/drop-copies", pyjson.Object{})
	if err != nil {
		return nil, err
	}
	v, err := pyjson.Loads(string(raw))
	o, isObject := v.(pyjson.Object)
	if err != nil || res != http.StatusOK || !isObject {
		return nil, errEngineRefuses
	}
	why, failed := o.Get("error")
	if !failed {
		return nil, nil
	}
	left := &ServerInUseDetail{Code: "copies_left", Error: pyjson.Str(why)}
	left.Database, _ = o.Value("database").(string)
	left.Prefix, _ = o.Value("prefix").(string)
	return left, nil
}

// engineCall is a POST to the engine that waits for a ClickHouse server: its status and its answer.
func engineCall(ctx context.Context, d *Deps, path string, payload any) (int, []byte, error) {
	raw, err := pyjson.Dumps(payload, pyjson.Options{})
	if err != nil {
		return 0, nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, clickhouseCallTimeout)
	defer cancel()
	req, err := d.Engine.Request(ctx, http.MethodPost, path, bytes.NewReader([]byte(raw)))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := d.Engine.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	var b bytes.Buffer
	_, err = b.ReadFrom(res.Body)
	return res.StatusCode, b.Bytes(), err
}

// ── testing ──────────────────────────────────────────────────────────────────────────────────

// checkClickHouseServer tries the server in the form, saved or not: nothing is written.
func checkClickHouseServer(d *Deps) deps.Handler {
	return func(w http.ResponseWriter, r *http.Request, _ *auth.Principal) {
		name := r.PathValue("name")
		key := enginepolicy.ServerPrefix + name
		var ps pyd.Params
		body := ps.Body(bodyOf(r), clickhouseServerIn)
		if !validated(w, &ps) {
			return
		}
		if !enginepolicy.ServerName(name) {
			writeErrors(w, serverError(key, "", "name"))
			return
		}
		ctx := r.Context()
		_, spec, ok := serversCatalog(ctx, d, w)
		if !ok {
			return
		}
		rows, err := savedEngineSettings(ctx, d.DB)
		if err != nil {
			fail(d, w, "clickhouse servers", err)
			return
		}
		row, errs, err := serverRow(d, spec, key, body.Get("values").(*pyd.Object), savedServer(rows[key]))
		if err != nil {
			fail(d, w, "clickhouse servers", err)
			return
		}
		if len(errs) > 0 {
			writeErrors(w, errs...)
			return
		}
		answerClickHouseCheck(d, w, r, pyjson.Object{{Key: "server", Value: row}})
	}
}
