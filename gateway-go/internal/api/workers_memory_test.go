package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/engine"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/kube/kubetest"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/scriptcfg"
)

const gib = int64(1) << 30

type workersWorld struct {
	*trashWorld
	cluster *kubetest.Cluster
}

// newWorkersWorld is an installation on a cluster with one pod of each worker and no autoscaler.
func newWorkersWorld(t *testing.T, minor string) *workersWorld {
	w := &workersWorld{trashWorld: newTrashWorld(t)}
	one := func(memory string) *kubetest.Deployment {
		return &kubetest.Deployment{Replicas: 1, Memory: memory, Request: "1Gi", Pods: map[string]*kubetest.Pod{"pod-" + memory: {Memory: memory}}}
	}
	w.cluster = kubetest.New(t, minor, map[string]*kubetest.Deployment{"run": one("4Gi"), "docs": one("3Gi"), "prev": one("2Gi"), "upkeep": one("512Mi")})
	t.Cleanup(scriptcfg.Reload) // after the environment is back
	t.Setenv("KUBERNETES__SCALING", "true")
	t.Setenv("KUBERNETES__API_URL", w.cluster.API().APIURL)
	t.Setenv("KUBERNETES__TOKEN_FILE", w.cluster.API().TokenFile)
	scriptcfg.Reload()
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		rw.Header().Set("Content-Type", "application/json")
		_, _ = rw.Write([]byte(`{"tick_seconds": 10, "kinds": {}, "workers": []}`))
	}))
	t.Cleanup(srv.Close)
	e, err := engine.New(srv.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	w.d.Engine = e
	k := &w.d.Config.Jobs.Kube
	k.Namespace, k.RunWorkerDeployment, k.DocumentsWorkerDeployment, k.PreviewWorkerDeployment, k.MaintenanceWorkerDeployment = "tab", "run", "docs", "prev", "upkeep"
	k.RunWorkerMaxReplicas, k.DocumentsWorkerMaxReplicas, k.PreviewWorkerMaxReplicas = 4, 4, 4
	k.RunWorkerReplicas, k.DocumentsWorkerReplicas, k.PreviewWorkerReplicas = 1, 1, 1
	k.RunWorkerMaxMemory, k.DocumentsWorkerMaxMemory, k.PreviewWorkerMaxMemory, k.MachineMemory = "8Gi", "8Gi", "8Gi", "16Gi"
	return w
}

type workersAnswer struct {
	Groups []struct {
		Kind    string
		Scaling struct {
			Replicas *int64
			Saved    bool
			Error    *string
		}
		Memory *WorkerMemoryOut
	}
	MachineMemory *int64 `json:"machine_memory"`
}

// asks calls a route of Administration → Workers and reads the state it answers with.
func (w *workersWorld) asks(method, path string, body any, status int) (out workersAnswer, raw string) {
	w.t.Helper()
	rec := w.call(w.admin, method, "/admin/workers"+path, body)
	if rec.Code != status {
		w.t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
	}
	if status == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			w.t.Fatal(err)
		}
	}
	return out, rec.Body.String()
}

func (a workersAnswer) memory(kind string) string {
	for _, g := range a.Groups {
		if g.Kind != kind {
			continue
		}
		if g.Memory == nil {
			return "none"
		}
		value := "chart"
		if g.Memory.Value != nil {
			value = fmt.Sprint(*g.Memory.Value >> 20)
		}
		return fmt.Sprintf("%s of %d, %d–%d, %v, by %v", value, *g.Memory.Chart>>20, g.Memory.Floor>>20, g.Memory.Ceiling>>20, g.Memory.Resizable, g.Memory.UpdatedBy != nil)
	}
	return "no group"
}

func TestTheMemoryOfTheWorkers(t *testing.T) {
	w := newWorkersWorld(t, "34")
	state, _ := w.asks("GET", "", nil, 200)
	if got := state.memory("run"); got != "chart of 4096, 1024–8192, true, by false" {
		t.Error(got)
	}
	if got := state.memory("maintenance"); got != "none" {
		t.Errorf("maintenance: %s", got)
	}
	if state.MachineMemory == nil || *state.MachineMemory != 16*gib {
		t.Errorf("machine: %v", state.MachineMemory)
	}

	body := func(n int64) map[string]any { return map[string]any{"memory_bytes": n} }
	state, _ = w.asks("PUT", "/run/memory", body(6*gib+7), 200) // whole MiB
	if got := state.memory("run"); got != "6144 of 4096, 1024–8192, true, by true" {
		t.Error(got)
	}
	if got := state.memory("documents"); got != "chart of 3072, 1024–8192, true, by false" {
		t.Error(got)
	}
	// the gateway answers the internet: it writes the row, the orchestrator has the right over the pods
	if took := w.cluster.Took(); len(took) != 0 {
		t.Errorf("the gateway changed the cluster: %q", took)
	}
	for n, want := range map[int64]string{gib - 1: `{"code":"min","limit":1073741824}`, 9 * gib: `{"code":"ceiling","limit":8589934592}`} {
		if _, raw := w.asks("PUT", "/run/memory", body(n), 422); !strings.Contains(strings.ReplaceAll(raw, " ", ""), want) {
			t.Errorf("%d: %s", n, raw)
		}
	}
	for _, bad := range []any{body(0), map[string]any{}, map[string]any{"memory_bytes": "6"}} {
		w.asks("PUT", "/run/memory", bad, 422)
	}
	w.asks("PUT", "/maintenance/memory", body(2*gib), 422)
	if rec := w.call(w.user("someone", false), "PUT", "/admin/workers/run/memory", body(2*gib)); rec.Code != 403 {
		t.Errorf("not an administrator: %d", rec.Code)
	}

	state, _ = w.asks("DELETE", "/run/memory", nil, 200)
	if got := state.memory("run"); got != "chart of 4096, 1024–8192, true, by false" {
		t.Error(got)
	}
	w.asks("DELETE", "/run/memory", nil, 200) // nothing to give back: nothing to record
	if u, r := w.count(`SELECT count(*) FROM audit_logs WHERE action = 'workers.memory_update'`), w.count(`SELECT count(*) FROM audit_logs WHERE action = 'workers.memory_reset'`); u != 1 || r != 1 {
		t.Errorf("the audit log: %d changes, %d resets", u, r)
	}
}

func TestTheMemoryWhereItCannotChange(t *testing.T) {
	w := newWorkersWorld(t, "33") // raises the memory of a running pod, and does not lower it
	state, _ := w.asks("GET", "", nil, 200)
	if got := state.memory("run"); got != "chart of 4096, 1024–8192, false, by false" {
		t.Error(got)
	}
	body := map[string]any{"memory_bytes": 2 * gib}
	w.asks("PUT", "/run/memory", body, 409)
	w.cluster.Minor, w.cluster.Refuse = "34", "/deployments/run"
	w.asks("PUT", "/run/memory", body, 502)
	if n := w.count(`SELECT count(*) FROM gateway_settings WHERE key LIKE 'workers.%'`); n != 0 {
		t.Errorf("%d rows saved by a refusal", n)
	}
	t.Setenv("KUBERNETES__SCALING", "false")
	w.asks("PUT", "/run/memory", body, 409)
	state, _ = w.asks("GET", "", nil, 200)
	if got := state.memory("run"); got != "none" || state.MachineMemory != nil {
		t.Errorf("without the option: %s %v", got, state.MachineMemory)
	}
}

func TestTheNumberOfWorkersWithoutAnAutoscaler(t *testing.T) {
	w := newWorkersWorld(t, "34")
	pods := func(n, m int64) map[string]any { return map[string]any{"min_replicas": n, "max_replicas": m} }
	state, _ := w.asks("PUT", "/run/scaling", pods(3, 3), 200)
	if g := state.Groups[0]; g.Kind != "run" || *g.Scaling.Replicas != 3 || !g.Scaling.Saved || g.Scaling.Error != nil {
		t.Errorf("%+v", g.Scaling)
	}
	for _, c := range []struct {
		lo, hi int64
		want   string
	}{{1, 3, "no_autoscaler"}, {0, 0, "greater_than_equal"}, {5, 5, "ceiling"}} {
		if _, raw := w.asks("PUT", "/run/scaling", pods(c.lo, c.hi), 422); !strings.Contains(raw, c.want) {
			t.Errorf("%d–%d: %s", c.lo, c.hi, raw)
		}
	}
	state, _ = w.asks("DELETE", "/run/scaling", nil, 200) // the chart's number is known: it is back now
	if g := state.Groups[0]; *g.Scaling.Replicas != 1 || g.Scaling.Saved {
		t.Errorf("given back: %+v", g.Scaling)
	}
}
