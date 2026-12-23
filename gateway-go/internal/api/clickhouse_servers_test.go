package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/engine"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/settings"
)

// The additional ClickHouse servers (docs/specs/clickhouse-servers.md): saved in engine_settings as one row each, sent
// to the engine with the other values, their passwords encrypted and never shown; offered once the engine has them;
// not removed while something uses them. An installation without any has the engines it always had.

const serversCatalogJSON = `{"items": [
	{"key": "clickhouse_external.host", "category": "clickhouse", "unit": "", "min": 0, "max": 0, "kind": "str", "rollout": ["engine", "worker"], "env_var": "X", "env_value": %q, "value": null},
	{"key": "clickhouse_external.max_execution_time", "category": "clickhouse", "unit": "seconds", "min": 0, "max": 86400, "kind": "int", "rollout": [], "env_var": "Y", "env_value": 0, "value": null}],
	"unavailable": [%s], "refresh_seconds": 10,
	"clickhouse_servers": {"max": 3, "label_max": 60, "rollout": ["engine", "worker"], "fields": [
		{"field": "host", "kind": "str", "connection": true, "default": ""},
		{"field": "username", "kind": "str", "connection": true, "default": "default"},
		{"field": "password", "kind": "secret", "connection": true, "default": false},
		{"field": "ai_password", "kind": "secret", "connection": true, "default": false},
		{"field": "max_execution_time", "kind": "int", "connection": false, "default": 0}]}}`

// serversEngine is an engine that keeps what it is sent.
type serversEngine struct {
	mu      sync.Mutex
	asked   []string
	values  map[string]any // the last values accepted
	has     []string       // the servers its process has started with
	envHost string
	missing bool   // no default ClickHouse
	refuses string // a field it refuses
	copies  string // the answer to drop-copies
	checked map[string]any
	old     bool // an engine of before
}

func (e *serversEngine) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.asked = append(e.asked, r.Method+" "+r.URL.Path)
	w.Header().Set("Content-Type", "application/json")
	unavailable := ""
	if e.missing {
		unavailable = `"clickhouse"`
	}
	catalog := fmt.Sprintf(serversCatalogJSON, e.envHost, unavailable)
	if e.old {
		catalog = `{"items": [], "unavailable": []}`
	}
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	switch {
	case r.URL.Path == "/engines":
		list := []map[string]any{{"id": "duckdb", "available": true}, {"id": "clickhouse", "available": true, "description": "External ClickHouse server (ch:8123)"}}
		for _, s := range e.has {
			list = append(list, map[string]any{"id": "clickhouse:" + s, "available": true, "label": s, "description": "External ClickHouse server (secret-host:8123)"})
		}
		_ = json.NewEncoder(w).Encode(list)
	case r.URL.Path == "/settings/clickhouse-check":
		e.checked = body
		_, _ = w.Write([]byte(`{"ok": true, "steps": []}`))
	case strings.HasSuffix(r.URL.Path, "/drop-copies"):
		_, _ = w.Write([]byte(e.copies))
	case r.Method == http.MethodPut:
		values, _ := body["values"].(map[string]any)
		for k, v := range values {
			if o, isServer := v.(map[string]any); isServer && e.refuses != "" && o[e.refuses] != nil {
				w.WriteHeader(422)
				_, _ = fmt.Fprintf(w, `{"detail": {"errors": [{"key": %q, "field": %q, "code": "max", "limit": 5}]}}`, k, e.refuses)
				return
			}
		}
		e.values = values
		_, _ = w.Write([]byte(catalog))
	default:
		_, _ = w.Write([]byte(catalog))
	}
}

type serversWorld struct {
	*trashWorld
	eng *serversEngine
}

func newServersWorld(t *testing.T) *serversWorld {
	t.Helper()
	w := &serversWorld{trashWorld: newTrashWorld(t), eng: &serversEngine{copies: `{"dropped": 2}`}}
	w.d.Panel = settings.New(w.d.Config, true, w.d.Log)
	srv := httptest.NewServer(w.eng)
	t.Cleanup(srv.Close)
	c, err := engine.New(srv.URL, "a test fernet key, not of anything")
	if err != nil {
		t.Fatal(err)
	}
	w.d.Engine = c
	clean := func() {
		w.exec(`DELETE FROM engine_settings WHERE key LIKE 'clickhouse%'`)
		w.exec(`DELETE FROM disabled_engines WHERE engine_id LIKE 'clickhouse%'`)
		w.exec(`DELETE FROM settings_rollouts`)
	}
	clean()
	t.Cleanup(clean)
	return w
}

func (w *serversWorld) put(name string, values map[string]any) *httptest.ResponseRecorder {
	w.t.Helper()
	return w.call(w.admin, http.MethodPut, "/admin/clickhouse-servers/"+name, map[string]any{"values": values})
}

func (w *serversWorld) saved(name string, values map[string]any) ClickHouseServersOut {
	w.t.Helper()
	rec := w.put(name, values)
	if rec.Code != http.StatusOK {
		w.t.Fatalf("saving %s: %d %s", name, rec.Code, rec.Body)
	}
	return w.servers(rec.Body.Bytes())
}

func (w *serversWorld) servers(raw []byte) ClickHouseServersOut {
	w.t.Helper()
	var out ClickHouseServersOut
	if err := json.Unmarshal(raw, &out); err != nil {
		w.t.Fatalf("%v: %s", err, raw)
	}
	return out
}

func (w *serversWorld) codes(rec *httptest.ResponseRecorder) []string {
	w.t.Helper()
	var out struct {
		Detail struct {
			Errors []struct{ Key, Field, Code string }
		}
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusUnprocessableEntity {
		w.t.Fatalf("want a 422 with its errors, got %d %s", rec.Code, rec.Body)
	}
	var said []string
	for _, e := range out.Detail.Errors {
		said = append(said, e.Key+" "+e.Field+" "+e.Code)
	}
	return said
}

func night(extra map[string]any) map[string]any {
	v := map[string]any{"label": "Nightly loads", "host": "ch-night.x.test", "username": "tab", "password": "s3gr3ta-notte"}
	for k, x := range extra {
		v[k] = x
	}
	return v
}

func (w *serversWorld) pending() []string {
	w.t.Helper()
	rows, err := w.db.Query(w.ctx, `SELECT component FROM settings_rollouts ORDER BY component`)
	if err != nil {
		w.t.Fatal(err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			w.t.Fatal(err)
		}
		out = append(out, c)
	}
	return out
}

func TestAServerIsSavedSentAndNeverShowsItsPassword(t *testing.T) {
	w := newServersWorld(t)
	rec := w.put("nightly", night(map[string]any{"max_execution_time": 60}))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	out := w.servers(rec.Body.Bytes())
	if len(out.Servers) != 1 || out.Servers[0].EngineID != "clickhouse:nightly" || !out.Servers[0].Allowed || out.Servers[0].Ready || !out.Editable {
		t.Fatalf("%s", rec.Body)
	}
	if v := out.Servers[0].Values; v["password"] != true || v["label"] != "Nightly loads" {
		t.Errorf("the values shown: %v", v)
	}
	// the engine has it whole, with the password encrypted
	sent, _ := w.eng.values["clickhouse_server.nightly"].(map[string]any)
	token, _ := sent["password"].(string)
	clear, err := w.d.Fernet.Decrypt(token)
	if err != nil || clear != "s3gr3ta-notte" || sent["host"] != "ch-night.x.test" || sent["max_execution_time"] != float64(60) {
		t.Fatalf("the engine was sent %v (%v)", sent, err)
	}
	var kept string
	if err := w.db.QueryRow(w.ctx, `SELECT value_json FROM engine_settings WHERE key = 'clickhouse_server.nightly'`).Scan(&kept); err != nil {
		t.Fatal(err)
	}
	var trail string
	if err := w.db.QueryRow(w.ctx, `SELECT detail::text FROM audit_logs WHERE action = 'clickhouse_server.create' ORDER BY id DESC LIMIT 1`).Scan(&trail); err != nil {
		t.Fatal(err)
	}
	for what, text := range map[string]string{"the answer": rec.Body.String(), "the audit": trail, "the table": kept} {
		if strings.Contains(text, "s3gr3ta") || (what != "the table" && strings.Contains(text, token)) {
			t.Errorf("%s has the password: %s", what, text)
		}
	}
	if got := w.pending(); !reflect.DeepEqual(got, []string{"engine", "worker"}) {
		t.Errorf("to restart: %v", got)
	}
}

func TestAPasswordLeftOutStaysAndALimitAsksNoRestart(t *testing.T) {
	w := newServersWorld(t)
	w.saved("nightly", night(map[string]any{"ai_password": "un-altro-segreto"}))
	first := w.eng.values["clickhouse_server.nightly"].(map[string]any)
	w.exec(`DELETE FROM settings_rollouts`)

	form := night(map[string]any{"max_execution_time": 90, "ai_password": ""})
	delete(form, "password")
	w.saved("nightly", form)
	now := w.eng.values["clickhouse_server.nightly"].(map[string]any)
	if now["password"] != first["password"] || now["max_execution_time"] != float64(90) {
		t.Errorf("the password or the limit: %v", now)
	}
	if clear, err := w.d.Fernet.Decrypt(now["ai_password"].(string)); err != nil || clear != "" {
		t.Errorf("a password emptied: %q %v", clear, err)
	}
	if got := w.pending(); len(got) == 0 {
		t.Error("a password changed: the processes must restart")
	}
	w.exec(`DELETE FROM settings_rollouts`)

	delete(form, "ai_password")
	form["max_execution_time"], form["label"] = 30, "Night"
	w.saved("nightly", form)
	if got := w.pending(); len(got) != 0 {
		t.Errorf("a limit and the label ask a restart: %v", got)
	}
	// saved again as it is: nothing is sent, nothing recorded
	before := w.count(`SELECT count(*) FROM audit_logs WHERE action = 'clickhouse_server.update'`)
	w.eng.asked = nil
	w.saved("nightly", form)
	if slices.Contains(w.eng.asked, "PUT /settings") || w.count(`SELECT count(*) FROM audit_logs WHERE action = 'clickhouse_server.update'`) != before {
		t.Errorf("a save without changes: %v", w.eng.asked)
	}
}

func TestWhatIsWrongIsSaidAndNothingIsSaved(t *testing.T) {
	w := newServersWorld(t)
	for _, name := range []string{"Night", "a", "a_b", "1a", "abcdefghijklmnopqrstuvwxy"} {
		if got := w.codes(w.put(name, night(nil))); !reflect.DeepEqual(got, []string{"clickhouse_server." + name + "  name"}) {
			t.Errorf("%s: %v", name, got)
		}
	}
	if got := w.codes(w.put("nightly", night(map[string]any{"password": strings.Repeat("x", 1025)}))); !reflect.DeepEqual(got, []string{"clickhouse_server.nightly password too_long"}) {
		t.Errorf("%v", got)
	}
	w.eng.refuses = "max_execution_time"
	if got := w.codes(w.put("nightly", night(map[string]any{"max_execution_time": 9}))); !reflect.DeepEqual(got, []string{"clickhouse_server.nightly max_execution_time max"}) {
		t.Errorf("%v", got)
	}
	w.eng.refuses = ""
	if n := w.count(`SELECT count(*) FROM engine_settings WHERE key LIKE 'clickhouse_server.%'`); n != 0 {
		t.Errorf("%d rows after refusals", n)
	}
	for i := range 3 {
		w.saved(fmt.Sprintf("s%d", i), night(nil))
	}
	if got := w.codes(w.put("one-more", night(nil))); !reflect.DeepEqual(got, []string{"clickhouse_server.one-more  too_many"}) {
		t.Errorf("%v", got)
	}
	w.saved("s1", night(map[string]any{"label": "still editable"}))
}

func TestTheServersWantADefaultOneAndAnEngineThatKnowsThem(t *testing.T) {
	w := newServersWorld(t)
	w.eng.missing = true
	if rec := w.put("nightly", night(nil)); rec.Code != http.StatusConflict {
		t.Errorf("without a default server: %d %s", rec.Code, rec.Body)
	}
	w.eng.missing = false
	w.saved("nightly", night(nil))
	// and the default one does not go while there are others, unless the environment has one under it
	w.exec(`INSERT INTO engine_settings (key, value, value_json, updated_at) VALUES ('clickhouse_external.host', 1, '"ch.x.test"', now())`)
	off := map[string]any{"values": map[string]any{"clickhouse_external.host": nil}}
	if got := w.codes(w.call(w.admin, http.MethodPut, "/admin/engine-settings", off)); !reflect.DeepEqual(got, []string{"clickhouse_external.host  other_servers"}) {
		t.Errorf("%v", got)
	}
	w.eng.envHost = "ch-env.x.test"
	if rec := w.call(w.admin, http.MethodPut, "/admin/engine-settings", off); rec.Code != http.StatusOK {
		t.Errorf("with the environment's: %d %s", rec.Code, rec.Body)
	}
	// the other settings are saved with the servers there, and send them along
	if _, there := w.eng.values["clickhouse_server.nightly"].(map[string]any); !there {
		t.Errorf("the engine lost the server: %v", w.eng.values)
	}
	w.eng.old = true
	for _, rec := range []*httptest.ResponseRecorder{w.put("other", night(nil)), w.call(w.admin, http.MethodGet, "/admin/clickhouse-servers", nil)} {
		if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "older version") {
			t.Errorf("an engine of before: %d %s", rec.Code, rec.Body)
		}
	}
}

func TestOnlyAnAdministratorTouchesTheServers(t *testing.T) {
	w := newServersWorld(t)
	w.saved("nightly", night(nil))
	for _, c := range []struct{ method, path string }{
		{http.MethodGet, "/admin/clickhouse-servers"}, {http.MethodPut, "/admin/clickhouse-servers/nightly"},
		{http.MethodDelete, "/admin/clickhouse-servers/nightly"}, {http.MethodPost, "/admin/clickhouse-servers/nightly/check"},
	} {
		if rec := w.call(w.editor, c.method, c.path, map[string]any{"values": night(nil)}); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s: %d %s", c.method, c.path, rec.Code, rec.Body)
		}
	}
	w.d.Panel = settings.New(w.d.Config, false, w.d.Log)
	if rec := w.put("nightly", night(nil)); rec.Code != http.StatusForbidden {
		t.Errorf("with the panel off: %d %s", rec.Code, rec.Body)
	}
}

func TestTheConnectionInTheFormIsTriedWithTheSavedPassword(t *testing.T) {
	w := newServersWorld(t)
	w.saved("nightly", night(nil))
	form := night(map[string]any{"host": "ch-new.x.test"})
	delete(form, "password")
	rec := w.call(w.admin, http.MethodPost, "/admin/clickhouse-servers/nightly/check", map[string]any{"values": form})
	sent, _ := w.eng.checked["server"].(map[string]any)
	token, _ := sent["password"].(string)
	clear, err := w.d.Fernet.Decrypt(token)
	if rec.Code != http.StatusOK || sent["host"] != "ch-new.x.test" || err != nil || clear != "s3gr3ta-notte" {
		t.Errorf("%d %s, asked %v", rec.Code, rec.Body, w.eng.checked)
	}
	if got := w.servers(w.call(w.admin, http.MethodGet, "/admin/clickhouse-servers", nil).Body.Bytes()); got.Servers[0].Values["host"] != "ch-night.x.test" {
		t.Error("a test saved the connection")
	}
}

// ── the menus and the policy ─────────────────────────────────────────────────

func (w *serversWorld) offered(admin bool) map[string]map[string]any {
	w.t.Helper()
	u := w.editor
	if admin {
		u = w.admin
	}
	var list []map[string]any
	if err := json.Unmarshal(w.call(u, http.MethodGet, "/engines", nil).Body.Bytes(), &list); err != nil {
		w.t.Fatal(err)
	}
	out := map[string]map[string]any{}
	for _, e := range list {
		out[e["id"].(string)] = e
	}
	return out
}

func TestAServerIsOfferedOnceTheEngineHasIt(t *testing.T) {
	w := newServersWorld(t)
	w.saved("nightly", night(nil))
	if _, there := w.offered(true)["clickhouse:nightly"]; there {
		t.Error("offered before the engine restarted")
	}
	w.eng.has = []string{"nightly", "gone"} // «gone» was removed here, and the engine has not restarted since
	list := w.offered(false)
	if len(list) != 3 || list["clickhouse:nightly"] == nil {
		t.Fatalf("%v", list)
	}
	if text := fmt.Sprint(list["clickhouse:nightly"]["description"]); strings.Contains(text, "secret-host") {
		t.Errorf("the address is shown to everyone: %s", text)
	}
	if text := fmt.Sprint(w.offered(true)["clickhouse:nightly"]["description"]); !strings.Contains(text, "secret-host") {
		t.Errorf("the address is not shown to the administrator: %s", text)
	}
	// stopped: said so, and no flow can take it
	if rec := w.call(w.admin, http.MethodPut, "/engine-policy/clickhouse:nightly", map[string]any{"allowed": false}); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if e := w.offered(false)["clickhouse:nightly"]; e["available"] != false || e["disabled_by_admin"] != true {
		t.Errorf("%v", e)
	}
	flow := map[string]any{"name": "Night", "project_id": w.folder, "engine": "clickhouse:nightly", "definition": `{"nodes": [], "edges": []}`}
	if rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/projects/%d/flows", w.folder), flow); rec.Code != 422 || !strings.Contains(rec.Body.String(), "disabled by the administrator") {
		t.Errorf("a flow on a stopped server: %d %s", rec.Code, rec.Body)
	}
	flow["engine"] = "clickhouse:nowhere"
	if rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/projects/%d/flows", w.folder), flow); rec.Code != 422 || !strings.Contains(rec.Body.String(), "Engine not available") {
		t.Errorf("a flow on a server there is not: %d %s", rec.Code, rec.Body)
	}
	for _, e := range []string{"polars", "duckdb", "chdb", "bigquery"} {
		t.Cleanup(func() { w.exec(`DELETE FROM disabled_engines WHERE engine_id = $1`, e) })
		if rec := w.call(w.admin, http.MethodPut, "/engine-policy/"+e, map[string]any{"allowed": false}); rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", e, rec.Code, rec.Body)
		}
	}
	w.call(w.admin, http.MethodPut, "/engine-policy/clickhouse:nightly", map[string]any{"allowed": true})
	if rec := w.call(w.admin, http.MethodPut, "/engine-policy/clickhouse", map[string]any{"allowed": false}); rec.Code != 422 {
		t.Errorf("the last engine a flow can start on was stopped, with an additional server left: %d %s", rec.Code, rec.Body)
	}
}

// ── removing ─────────────────────────────────────────────────────────────────

func TestAServerInUseIsNotRemovedAndTheWholeListIsSaid(t *testing.T) {
	w := newServersWorld(t)
	w.saved("nightly", night(nil))
	const id = "clickhouse:nightly"
	definition := `{"v": 1, "datasets": [{"name": "a", "engine": "clickhouse:nightly"}]}`
	want := map[string]int64{
		"flow":       w.mk("flows", row{"name": "dev", "project_id": w.folder, "engine": id}),
		"saved_view": w.mk("saved_views", row{"name": "view", "project_id": w.folder, "datasource_id": w.mk("datasources", row{"name": "ds", "project_id": w.folder}), "spec": `{"engine":"clickhouse:nightly"}`}),
	}
	production := w.mk("flows", row{"name": "prod", "project_id": w.folder, "engine": "duckdb", "production_engine": id})
	for table, kind := range map[string]string{"reports": "report", "dashboards": "dashboard", "data_apis": "data_api", "sql_scripts": "sql_script"} {
		made := func(name string) int64 {
			cols := row{"name": name, "project_id": w.folder, "current_version": 2}
			if table == "data_apis" {
				cols["slug"], cols["creator_id"] = strings.ReplaceAll(name, " ", "-"), w.editor.ID
			}
			return w.mk(table, cols)
		}
		o := made(kind)
		fk := map[string]string{"sql_scripts": "script_id"}[table]
		if fk == "" {
			fk = kind + "_id"
		}
		w.mk(strings.TrimSuffix(table, "s")+"_versions", row{fk: o, "version": 2, "content": definition})
		want[kind] = o
		// an older version that named it does not count
		past := made(kind + " before")
		w.mk(strings.TrimSuffix(table, "s")+"_versions", row{fk: past, "version": 1, "content": definition})
		w.mk(strings.TrimSuffix(table, "s")+"_versions", row{fk: past, "version": 2, "content": `{"note": "\"engine\": \"clickhouse:nightly\""}`})
	}
	want["semantic_model"] = w.mk("semantic_models", row{"name": "model", "project_id": w.folder, "draft": `{"engine": "duckdb"}`, "published_version": 1})
	w.mk("semantic_model_versions", row{"model_id": want["semantic_model"], "version": 1, "content": `{"engine": "clickhouse:nightly"}`})

	w.eng.asked = nil
	rec := w.call(w.admin, http.MethodDelete, "/admin/clickhouse-servers/nightly", nil)
	var said ServerInUse
	if err := json.Unmarshal(rec.Body.Bytes(), &said); err != nil || rec.Code != http.StatusConflict || said.Detail.Code != "in_use" {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	got := map[string][]int64{}
	for _, u := range said.Detail.Uses {
		got[u.Kind] = append(got[u.Kind], u.ID)
	}
	for kind, one := range want {
		if kind == "flow" {
			if !reflect.DeepEqual(got[kind], []int64{one, production}) {
				t.Errorf("flows: %v", got[kind])
			}
		} else if !reflect.DeepEqual(got[kind], []int64{one}) {
			t.Errorf("%s: %v, want only %d", kind, got[kind], one)
		}
	}
	if len(w.eng.asked) != 0 {
		t.Errorf("the engine was asked before the refusal: %v", w.eng.asked)
	}
	var policy []EnginePolicyOut
	if err := json.Unmarshal(w.call(w.admin, http.MethodGet, "/engine-policy", nil).Body.Bytes(), &policy); err != nil {
		t.Fatal(err)
	}
	if last := policy[len(policy)-1]; last != (EnginePolicyOut{EngineID: id, Allowed: true, FlowsUsing: 2, OthersUsing: 6}) {
		t.Errorf("the policy's page: %+v", last)
	}
}

func TestAServerIsRemovedWithItsCopiesOrSayingWhereTheyAre(t *testing.T) {
	w := newServersWorld(t)
	w.saved("nightly", night(nil))
	w.call(w.admin, http.MethodPut, "/engine-policy/clickhouse:nightly", map[string]any{"allowed": false})
	w.eng.copies = `{"error": "it does not answer", "prefix": "_mvs_nightly_", "database": "work"}`
	rec := w.call(w.admin, http.MethodDelete, "/admin/clickhouse-servers/nightly", nil)
	var said ServerInUse
	if err := json.Unmarshal(rec.Body.Bytes(), &said); err != nil || rec.Code != http.StatusConflict ||
		!reflect.DeepEqual(said.Detail, ServerInUseDetail{Code: "copies_left", Error: "it does not answer", Database: "work", Prefix: "_mvs_nightly_"}) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if _, there := w.eng.values["clickhouse_server.nightly"]; !there {
		t.Error("the engine lost a server that was not removed")
	}
	if rec = w.call(w.admin, http.MethodDelete, "/admin/clickhouse-servers/nightly?leave_copies=true", nil); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if _, there := w.eng.values["clickhouse_server.nightly"]; there || w.count(`SELECT count(*) FROM engine_settings WHERE key LIKE 'clickhouse_server.%'`) != 0 {
		t.Error("the server is still there")
	}
	if w.count(`SELECT count(*) FROM disabled_engines WHERE engine_id = 'clickhouse:nightly'`) != 0 {
		t.Error("another server of that name would start stopped")
	}
	if rec = w.call(w.admin, http.MethodDelete, "/admin/clickhouse-servers/nightly", nil); rec.Code != http.StatusNotFound {
		t.Errorf("removed twice: %d %s", rec.Code, rec.Body)
	}
	w.eng.copies = `{"dropped": 3}`
	w.saved("nightly", night(nil))
	if rec = w.call(w.admin, http.MethodDelete, "/admin/clickhouse-servers/nightly", nil); rec.Code != http.StatusOK || !slices.Contains(w.eng.asked, "POST /settings/clickhouse-servers/nightly/drop-copies") {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}

// ── a flow's file that names a server ────────────────────────────────────────

func TestAFileNamingAServerNotHereTakesTheDefaultOneAndSaysSo(t *testing.T) {
	w := newServersWorld(t)
	file := func(engine string, production any) map[string]any {
		return map[string]any{"mode": "new", "file": map[string]any{"format": "tabularia.flow", "format_version": 1, "references": []any{},
			"exported_from": map[string]any{"app_version": "test", "flow_id": "9"},
			"flow": map[string]any{"name": "Night", "description": "", "engine": engine, "production_engine": production,
				"definition": map[string]any{"nodes": []any{}, "edges": []any{}}}}}
	}
	send := func(what string, body map[string]any, out any) {
		t.Helper()
		rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/projects/%d/flows/%s", w.folder, what), body)
		if rec.Code >= 300 {
			t.Fatalf("%s: %d %s", what, rec.Code, rec.Body)
		}
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
	}
	check := func(body map[string]any, engine string, production *string, want ...EngineReplaced) {
		t.Helper()
		var plan struct{ Engines []EngineReplaced }
		send("import/plan", body, &plan)
		if fmt.Sprint(plan.Engines) != fmt.Sprint(want) {
			t.Errorf("the plan says %v, not %v", plan.Engines, want)
		}
		var f struct {
			ID         int64
			Engine     string
			Production *string `json:"production_engine"`
		}
		send("import", body, &f)
		if f.Engine != engine || derefOr(f.Production, "-") != derefOr(production, "-") {
			t.Errorf("the flow: %s %s", f.Engine, derefOr(f.Production, "-"))
		}
		n := w.count(`SELECT count(*) FROM audit_logs WHERE action = 'flow.import' AND target_id = $1 AND detail::text LIKE '%engines_replaced%'`, f.ID)
		if (n == 1) != (len(want) > 0) {
			t.Errorf("the audit: %d, with %d engines replaced", n, len(want))
		}
	}
	w.saved("nightly", night(nil))
	w.eng.has = []string{"nightly"}
	check(file("clickhouse:nightly", "clickhouse:nightly"), "clickhouse:nightly", strp("clickhouse:nightly"))
	check(file("clickhouse:nowhere", "clickhouse:nowhere"), "clickhouse", strp("clickhouse"),
		EngineReplaced{Asked: "clickhouse:nowhere", Used: "clickhouse"}, EngineReplaced{Asked: "clickhouse:nowhere", Used: "clickhouse", Production: true})
	// the default server stopped: the installation's default engine, and no production engine
	t.Cleanup(func() { w.exec(`DELETE FROM disabled_engines WHERE engine_id = 'clickhouse'`) })
	if rec := w.call(w.admin, http.MethodPut, "/engine-policy/clickhouse", map[string]any{"allowed": false}); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	check(file("clickhouse:nowhere", "clickhouse:nowhere"), "duckdb", nil,
		EngineReplaced{Asked: "clickhouse:nowhere", Used: "duckdb"}, EngineReplaced{Asked: "clickhouse:nowhere", Production: true})
}
