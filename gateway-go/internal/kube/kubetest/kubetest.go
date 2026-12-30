// Package kubetest is a small Kubernetes API for the tests of the workers' pods: a Deployment
// per worker with its pods, the `scale` of the one and the `resize` of the others.
package kubetest

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/scriptcfg"
)

// Pod is one of a Deployment's.
type Pod struct {
	Memory string // its limit
	Phase  string // empty: Running
	Going  bool   // being deleted
}

// Deployment is a worker's; its pods ask for Request and are born with Memory.
type Deployment struct {
	Replicas        int64
	Memory, Request string
	Pods            map[string]*Pod
}

// Cluster is the API; read and change it between the calls only.
type Cluster struct {
	Minor       string // of its version, 1.<Minor>
	Deployments map[string]*Deployment
	Refuse      string // a path that answers 403
	Changes     []string

	mu  sync.Mutex
	api scriptcfg.Kubernetes
}

// New starts the API and makes it the environment's.
func New(t testing.TB, minor string, deployments map[string]*Deployment) *Cluster {
	t.Helper()
	c := &Cluster{Minor: minor, Deployments: deployments}
	srv := httptest.NewServer(http.HandlerFunc(c.serve))
	t.Cleanup(srv.Close)
	token := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(token, []byte("test-token"), 0o600); err != nil {
		t.Fatal(err)
	}
	c.api = scriptcfg.Kubernetes{APIURL: srv.URL, TokenFile: token, TimeoutSeconds: 10}
	return c
}

// API is where the cluster answers.
func (c *Cluster) API() scriptcfg.Kubernetes { return c.api }

// Took gives the changes asked since the last time, in order.
func (c *Cluster) Took() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := c.Changes
	c.Changes = nil
	return out
}

func (c *Cluster) serve(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	body, _ := io.ReadAll(r.Body)
	fail := func(status int, message string) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"message": message})
	}
	if c.Refuse != "" && strings.Contains(r.URL.Path, c.Refuse) {
		fail(http.StatusForbidden, "forbidden")
		return
	}
	if r.Method == http.MethodPatch {
		kind := "application/merge-patch+json"
		if strings.HasSuffix(r.URL.Path, "/resize") { // a merge patch would replace the list of containers
			kind = "application/strategic-merge-patch+json"
		}
		if r.Header.Get("Content-Type") != kind {
			fail(http.StatusUnsupportedMediaType, r.Header.Get("Content-Type"))
			return
		}
		c.Changes = append(c.Changes, r.URL.Path[strings.LastIndex(r.URL.Path, "/namespaces/")+len("/namespaces/"):]+" "+string(body))
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	at := func(resource string) (name, sub string) {
		if i := slices.Index(parts, resource); i >= 0 && i+1 < len(parts) {
			name = parts[i+1]
			if i+2 < len(parts) {
				sub = parts[i+2]
			}
		}
		return
	}
	switch name, sub := at("deployments"); {
	case r.URL.Path == "/version":
		_ = json.NewEncoder(w).Encode(map[string]any{"major": "1", "minor": c.Minor})
		return
	case name != "":
		d := c.Deployments[name]
		if d == nil {
			fail(http.StatusNotFound, name+" not found")
			return
		}
		if sub == "scale" {
			if r.Method == http.MethodPatch {
				var in struct{ Spec struct{ Replicas int64 } }
				_ = json.Unmarshal(body, &in)
				d.Replicas = in.Spec.Replicas
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"spec": map[string]any{"replicas": d.Replicas}})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"spec": map[string]any{"replicas": d.Replicas, "selector": map[string]any{"matchLabels": map[string]any{"app": name}},
				"template": map[string]any{"spec": map[string]any{"containers": containers(d.Memory, d.Request)}}},
			"status": map[string]any{"replicas": len(d.Pods), "readyReplicas": len(d.Pods)}})
		return
	}
	name, sub := at("pods")
	if name == "" { // the list of one Deployment's
		app := strings.TrimPrefix(r.URL.Query().Get("labelSelector"), "app=")
		items := []any{}
		if d := c.Deployments[app]; d != nil {
			for n, p := range d.Pods {
				meta := map[string]any{"name": n}
				if p.Going {
					meta["deletionTimestamp"] = "2026-01-01T00:00:00Z"
				}
				items = append(items, map[string]any{"metadata": meta, "spec": map[string]any{"containers": containers(p.Memory, d.Request)},
					"status": map[string]any{"phase": phase(p)}})
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"items": items})
		return
	}
	for _, d := range c.Deployments {
		if p := d.Pods[name]; p != nil && sub == "resize" && r.Method == http.MethodPatch {
			var in struct {
				Spec struct {
					Containers []struct {
						Name      string
						Resources struct{ Limits struct{ Memory string } }
					}
				}
			}
			if err := json.Unmarshal(body, &in); err != nil || len(in.Spec.Containers) != 1 || in.Spec.Containers[0].Name != "worker" {
				fail(http.StatusUnprocessableEntity, fmt.Sprint("not a resize: ", string(body)))
				return
			}
			p.Memory = in.Spec.Containers[0].Resources.Limits.Memory
			_, _ = w.Write([]byte(`{}`))
			return
		}
	}
	fail(http.StatusNotFound, r.URL.Path+" not found")
}

func phase(p *Pod) string {
	if p.Phase != "" {
		return p.Phase
	}
	return "Running"
}

func containers(limit, request string) []any {
	res := map[string]any{"requests": map[string]any{"memory": request}}
	if limit != "" {
		res["limits"] = map[string]any{"memory": limit}
	}
	return []any{map[string]any{"name": "worker", "resources": res}, map[string]any{"name": "sidecar"}}
}
