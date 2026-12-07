package api

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/apidocs"
)

// TestEveryGoRouteAnswersAsTheReferenceSays makes requests to the routes only this gateway has,
// as an administrator and as an editor, and lets contractRecord compare each answer to the
// schema (the codes and the JSON). The requests stay away from what needs the engine or a
// cluster; the trash's and the other worlds' tests add theirs.
func TestEveryGoRouteAnswersAsTheReferenceSays(t *testing.T) {
	w := newTrashWorld(t)
	f := w.folder
	flow := w.mk("flows", row{"name": "Flow", "project_id": f, "definition": `{"nodes":[],"edges":[]}`, "engine": "polars"})
	id := func(n int64) string { return strconv.FormatInt(n, 10) }
	get := func(path string) {
		t.Helper()
		w.call(w.admin, http.MethodGet, path, nil)
		w.call(w.editor, http.MethodGet, path, nil)
	}
	for _, p := range []string{"/home", "/home/favourites", "/home/next-runs", "/home/flow-runs", "/explore/recent",
		"/users/me/flow-shortcuts", "/share-links", "/admin/share-links", "/data-apis/limits", "/data-apis",
		"/projects/" + id(f) + "/data-apis", "/stream-consumers", "/projects/" + id(f) + "/stream-consumers", "/trash", "/trash/days",
		"/models/groups", "/admin/models", "/admin/models/bayes/compile", "/bayes-models", "/projects/" + id(f) + "/bayes-models",
		"/admin/git", "/admin/git/follow", "/admin/data-apis", "/flows/" + id(flow) + "/export", "/flows/" + id(flow) + "/tests",
		"/admin/models/nope", "/data-apis/9999", "/stream-consumers/9999", "/bayes-models/9999", "/flows/9999/export",
		"/data-apis/9999/versions", "/data-apis/9999/keys", "/bayes-models/9999/versions", "/bayes-models/9999/uses",
		"/bayes-models/9999/runs", "/models/mlflow/9999/experiments"} {
		get(p)
	}
	post := func(method, path string, body any) {
		t.Helper()
		w.call(w.admin, method, path, body)
		w.call(w.editor, method, path, body)
	}
	post(http.MethodPut, "/users/me/flow-shortcuts", map[string]any{"shortcuts": []string{}})
	post(http.MethodPost, "/home/reset", nil)
	post(http.MethodPost, "/bayes-models/check", map[string]any{"graph": map[string]any{}})
	post(http.MethodPost, "/admin/git/check", map[string]any{"url": ""})
	post(http.MethodPut, "/admin/git", map[string]any{"enabled": false})
	post(http.MethodPost, "/admin/git/retry", nil)
	post(http.MethodPost, "/admin/git/skip", nil)
	post(http.MethodPost, "/admin/git/sync", nil)
	post(http.MethodPost, "/admin/git/write-all", nil)
	post(http.MethodPost, "/admin/git/webhook-secret", nil)
	post(http.MethodPut, "/admin/git/map", map[string]any{"kind": "nope", "name": "x"})
	post(http.MethodPost, "/flows/"+id(flow)+"/tests", map[string]any{"name": "t"})
	post(http.MethodPost, "/flows/"+id(flow)+"/tests/run", nil)
	post(http.MethodPost, "/flows/"+id(flow)+"/publish", map[string]any{})
	post(http.MethodPost, "/projects/"+id(f)+"/flows/import/plan", map[string]any{"file": map[string]any{}})
	post(http.MethodPost, "/projects/"+id(f)+"/flows/import", map[string]any{"file": map[string]any{}})
	post(http.MethodPatch, "/flow-tests/9999", map[string]any{})
	post(http.MethodDelete, "/flow-tests/9999", nil)
	post(http.MethodPost, "/share-links", map[string]any{"kind": "report", "object_id": 9999})
	post(http.MethodPost, "/trash/9999/restore", nil)
	post(http.MethodDelete, "/trash/9999", nil)
	post(http.MethodPost, "/data-apis/9999/pause", nil)
	post(http.MethodPost, "/admin/models/nope/enable", nil)
	post(http.MethodPut, "/home/favourites/report/9999", nil)
	post(http.MethodDelete, "/home/favourites/report/9999", nil)
	post(http.MethodPost, "/bayes-models/9999/duplicate", nil)
	post(http.MethodDelete, "/bayes-models/9999", nil)
	post(http.MethodPost, "/stream-consumers/9999/start", nil)
	// the objects that are not there, and the bodies that say little
	post(http.MethodPut, "/home", map[string]any{"widgets": []any{}})
	post(http.MethodPost, "/share-links/9999/password", map[string]any{"password": "x"})
	post(http.MethodPost, "/share-links/9999/revoke", nil)
	post(http.MethodPost, "/projects/"+id(f)+"/data-apis", map[string]any{"name": "x", "slug": "x"})
	post(http.MethodPatch, "/data-apis/9999", map[string]any{})
	post(http.MethodPost, "/data-apis/9999/duplicate", nil)
	post(http.MethodPost, "/data-apis/9999/activate", nil)
	post(http.MethodPost, "/data-apis/9999/versions/1/restore", nil)
	post(http.MethodPost, "/data-apis/9999/keys", map[string]any{"name": "k", "expires_at": "2099-01-01T00:00:00Z"})
	post(http.MethodPost, "/data-apis/9999/keys/1/revoke", nil)
	post(http.MethodPost, "/data-apis/9999/keys/1/renew", map[string]any{"expires_at": "2099-01-01T00:00:00Z"})
	post(http.MethodPost, "/projects/"+id(f)+"/bayes-models", map[string]any{"name": "m", "graph": map[string]any{}})
	post(http.MethodPatch, "/bayes-models/9999", map[string]any{})
	post(http.MethodPost, "/bayes-models/9999/versions/1/restore", nil)
	post(http.MethodPost, "/bayes-models/9999/versions/1/compile", nil)
	for _, p := range []string{"/data-apis/9999/versions/1", "/data-apis/9999/status", "/data-apis/9999/documentation",
		"/models/mlflow/9999/versions", "/bayes-models/9999/versions/1", "/bayes-models/9999/runs/1/facts",
		"/internal/data-apis/9999/manifest", "/internal/stream-consumers/9999/config"} {
		get(p)
	}
	post(http.MethodPost, "/internal/data-apis/9999/usage", map[string]any{})
	post(http.MethodPost, "/internal/stream-consumers/9999/batches", map[string]any{})
	post(http.MethodPost, "/internal/stream-consumers/9999/batches/1/commit", map[string]any{})
	post(http.MethodPost, "/internal/stream-consumers/9999/report", map[string]any{"doing": "x"})
	post(http.MethodPost, "/git/webhook", map[string]any{})
	// the public side of a share link, with a token that is none
	for _, p := range []string{"/share/nope", "/share/nope/frame", "/share/nope/parameters", "/share/nope/exports/h", "/share/nope/exports/h/file"} {
		w.call(w.admin, http.MethodGet, p, nil)
	}
	for _, p := range []string{"/share/nope/session", "/share/nope/password", "/share/nope/data", "/share/nope/render", "/share/nope/comment"} {
		w.call(w.admin, http.MethodPost, p, map[string]any{"password": "x", "format": "pdf", "params": map[string]any{}})
	}
}

var templateParam = regexp.MustCompile(`\{[^}]+\}`)

// TestEveryGoRouteAsksWhoCalls: without credentials a route that asks who calls is a 401, and an
// administrator's route is a 403 to an editor.
func TestEveryGoRouteAsksWhoCalls(t *testing.T) {
	w := newTrashWorld(t)
	for _, op := range OpenAPIExtra().Ops {
		if op.Auth == apidocs.AuthNone {
			continue
		}
		path := templateParam.ReplaceAllString(op.Path, "1")
		body := strings.NewReader("{}")
		r := httptest.NewRequest(op.Method, path, body)
		r.Header.Set("Content-Type", "application/json")
		r.RemoteAddr = "192.0.2.10:5555"
		rec := httptest.NewRecorder()
		w.mux.ServeHTTP(rec, r)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without credentials: %d, not 401 (%.120s)", op.Method, op.Path, rec.Code, rec.Body.String())
		}
		if op.Auth != apidocs.AuthAdmin {
			continue
		}
		rec = w.call(w.editor, op.Method, path, map[string]any{})
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s %s as an editor: %d, not 403 (%.120s)", op.Method, op.Path, rec.Code, rec.Body.String())
		}
	}
}
