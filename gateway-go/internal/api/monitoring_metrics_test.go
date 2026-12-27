package api

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/config"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/engine"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/scriptcfg"
)

// What the orchestrator publishes (docs/specs/monitoring.md): the figures of a Kubernetes and of
// an engine that are not there, in the text a scraper reads.

// pods and usage are the fake API's answers by namespace; a namespace that is not there is a 403.
type fakeCluster struct {
	pods, usage map[string]string
	stuck       bool // metrics-server never answers
}

func (f *fakeCluster) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	from := f.pods
	if strings.HasPrefix(r.URL.Path, "/apis/metrics.k8s.io/") {
		from = f.usage
		if f.stuck {
			<-r.Context().Done()
		}
	}
	parts := strings.Split(strings.TrimSuffix(r.URL.Path, "/pods"), "/")
	items, ok := from[parts[len(parts)-1]]
	if !ok {
		http.Error(w, `{"message": "forbidden"}`, http.StatusForbidden)
		return
	}
	_, _ = io.WriteString(w, `{"items": [`+items+`]}`)
}

func metricsDeps(t *testing.T, cluster *fakeCluster, queue http.HandlerFunc) *Deps {
	t.Helper()
	api := httptest.NewServer(cluster)
	t.Cleanup(api.Close)
	token := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(token, []byte("test-token"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(scriptcfg.Reload) // after the environment is back
	t.Setenv("KUBERNETES__API_URL", api.URL)
	t.Setenv("KUBERNETES__TOKEN_FILE", token)
	t.Setenv("SCRIPTS__ENABLED", "true")
	t.Setenv("SCRIPTS__NAMESPACE", "scripts")
	scriptcfg.Reload()
	eng := httptest.NewServer(queue)
	t.Cleanup(eng.Close)
	client, err := engine.New(eng.URL, "a test fernet key, not of anything")
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{MonitoringExtraNamespaces: []string{"databases", "scripts"}}
	cfg.Jobs.Kube.Namespace, cfg.Jobs.Kube.Release, cfg.Jobs.Kube.AppName = "tab", "one", "tabularia"
	return &Deps{Config: cfg, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Engine: client}
}

func scrape(t *testing.T, d *Deps, sources ...metricsSource) string {
	t.Helper()
	e := &metricsExporter{d: d, down: map[string]bool{}, own: func() []metric { return nil }, sources: sources}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/plain; version=0.0.4") {
		t.Fatalf("%d %s", rec.Code, rec.Header())
	}
	return rec.Body.String()
}

// has checks the lines that must and must not (after a «-») be there.
func has(t *testing.T, text string, lines ...string) {
	t.Helper()
	all := "\n" + text
	for _, l := range lines {
		l, not := strings.CutPrefix(l, "-")
		if strings.Contains(all, "\n"+l) == not {
			t.Errorf("%q there: %v\n%s", l, !not, text)
		}
	}
}

const releaseLabels = `"app.kubernetes.io/name": "tabularia", "app.kubernetes.io/instance": "one", "app.kubernetes.io/component": `

func queueOf(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, body) }
}

const aQueue = `{"workers": [{"name": "a"}, {"name": "b"}], "running_count": 3, "waiting": 7}`

func TestTheOrchestratorsMetrics(t *testing.T) {
	limits := `"resources": {"limits": {"cpu": "500m", "memory": "1Gi"}}`
	cluster := &fakeCluster{
		pods: map[string]string{
			"tab": `{"metadata": {"name": "w1", "labels": {` + releaseLabels + `"worker"}}, "spec": {"nodeName": "n1", "containers": [{"image": "x/backend:1", ` + limits + `}]},
				"status": {"phase": "Running", "containerStatuses": [{"restartCount": 2}, {"restartCount": 1}]}},
				{"metadata": {"name": "w2", "labels": {` + releaseLabels + `"worker"}}, "spec": {"nodeName": "n2", "containers": [{"image": "x/backend:1", ` + limits + `}]}, "status": {"phase": "Running"}},
				{"metadata": {"name": "old", "labels": {` + releaseLabels + `"worker"}}, "spec": {"nodeName": "n3", "containers": [{"image": "x/backend:1"}]}, "status": {"phase": "Failed"}},
				{"metadata": {"name": "pg-0", "labels": {"app.kubernetes.io/instance": "pg", "app.kubernetes.io/component": "primary"}},
				 "spec": {"nodeName": "n1", "containers": [{"image": "registry.example:5000/bitnami/postgresql:16@sha256:00", ` + limits + `}]}, "status": {"phase": "Running"}}`,
			"scripts":   `{"metadata": {"name": "job-1234", "labels": {"app.kubernetes.io/component": "x"}}, "spec": {"nodeName": "n1", "containers": [{"image": "env-12", ` + limits + `}]}, "status": {"phase": "Pending"}}`,
			"databases": `{"metadata": {"name": "ch-0", "labels": {` + releaseLabels + `"worker"}}, "spec": {"nodeName": "n1", "containers": [{"image": "clickhouse/clickhouse-server", ` + limits + `}]}, "status": {"phase": "Running"}}`,
		},
		usage: map[string]string{
			"tab": `{"metadata": {"name": "w1"}, "containers": [{"usage": {"cpu": "250m", "memory": "100Mi"}}, {"usage": {"cpu": "1", "memory": "1Mi"}}]},
				{"metadata": {"name": "w2"}, "containers": [{"usage": {"cpu": "500000000n", "memory": "1000"}}]}, {"metadata": {"name": "gone"}, "containers": [{"usage": {"cpu": "9", "memory": "9Gi"}}]}`,
			"databases": `{"metadata": {"name": "ch-0"}, "containers": [{"usage": {"cpu": "2", "memory": "2Gi"}}]}`,
		},
	}
	d := metricsDeps(t, cluster, queueOf(aQueue))
	sources := []metricsSource{{"queue", queueMetrics}, {"kubernetes", kubeMetrics},
		{"runs", func(context.Context, *Deps) ([]metric, error) { return nil, errors.New("no database") }}}
	text := scrape(t, d, sources...)
	has(t, text,
		`# TYPE tabularia_memory_bytes gauge`,
		`tabularia_memory_bytes{namespace="tab",component="worker"} 105907176`,
		`tabularia_cpu_cores{namespace="tab",component="worker"} 1.75`,
		`tabularia_memory_bytes{namespace="databases",component="clickhouse-server"} 2147483648`,
		`tabularia_pods{namespace="tab",component="worker",phase="Running"} 2`,
		`tabularia_pods{namespace="tab",component="worker",phase="Failed"} 1`,
		`tabularia_pods{namespace="tab",component="postgresql",phase="Running"} 1`,
		`tabularia_pods{namespace="scripts",component="user-code",phase="Pending"} 1`, // once: the namespace is in both lists
		`tabularia_pod_restarts{namespace="tab",component="worker"} 3`,
		`tabularia_pod_restarts{namespace="databases",component="clickhouse-server"} 0`,
		`tabularia_capacity_memory_bytes{source="limits"} 5368709120`,
		`tabularia_capacity_cpu_cores{source="limits"} 2.5`,
		`tabularia_jobs{state="running"} 3`, `tabularia_jobs{state="waiting"} 7`, `tabularia_workers 2`,
		`tabularia_collector_up{collector="kubernetes"} 1`, `tabularia_collector_up{collector="queue"} 1`,
		`tabularia_collector_up{collector="runs"} 0`,
		`-tabularia_runs_last_hour`, `-tabularia_memory_bytes{namespace="scripts"`)
	if strings.Contains(text, "job-1234") || strings.Contains(text, "9663676416") {
		t.Errorf("a pod's own name, or one that is gone:\n%s", text)
	}

	// a container without a memory limit: how much memory there is cannot be told, the cores can
	cluster.pods["databases"] = strings.Replace(cluster.pods["databases"], `"memory": "1Gi"`, `"x": "1"`, 1)
	has(t, scrape(t, d, sources...), `-tabularia_capacity_memory_bytes`, `tabularia_capacity_cpu_cores{source="limits"} 2.5`)

	// every pod that runs on one node: that machine's
	cluster.pods["tab"] = strings.Replace(cluster.pods["tab"], `"n2"`, `"n1"`, 1)
	has(t, scrape(t, d, sources...), `tabularia_capacity_memory_bytes{source="machine"}`, `tabularia_capacity_cpu_cores{source="machine"}`,
		`-tabularia_capacity_cpu_cores{source="limits"}`)

	// no metrics-server: the pods all the same
	usage := cluster.usage
	cluster.usage = nil
	has(t, scrape(t, d, sources...), `-tabularia_memory_bytes`, `tabularia_pods{namespace="tab",component="worker",phase="Running"} 2`,
		`tabularia_collector_up{collector="kubernetes"} 1`)
	cluster.usage = usage

	// a namespace that may not be read: the others, and the collector says so
	delete(cluster.pods, "databases")
	has(t, scrape(t, d, sources...), `tabularia_memory_bytes{namespace="tab",component="worker"}`, `-tabularia_pods{namespace="databases"`,
		`-tabularia_capacity_cpu_cores`, `tabularia_collector_up{collector="kubernetes"} 0`)
}

func TestASourceThatDoesNotAnswerStopsNothing(t *testing.T) {
	was := metricsTimeout
	metricsTimeout = 200 * time.Millisecond
	t.Cleanup(func() { metricsTimeout = was })
	stuck := make(chan struct{})
	t.Cleanup(func() { close(stuck) })
	d := metricsDeps(t, &fakeCluster{}, queueOf(aQueue))
	began := time.Now()
	text := scrape(t, d, metricsSource{"queue", queueMetrics},
		metricsSource{"stuck", func(context.Context, *Deps) ([]metric, error) { <-stuck; return nil, nil }})
	if took := time.Since(began); took > 3*time.Second {
		t.Errorf("the read took %v", took)
	}
	has(t, text, `tabularia_workers 2`, `tabularia_collector_up{collector="queue"} 1`, `tabularia_collector_up{collector="stuck"} 0`)

	// metrics-server hangs: the pods are counted all the same
	cluster := &fakeCluster{stuck: true, pods: map[string]string{"scripts": "", "databases": "",
		"tab": `{"metadata": {"name": "w"}, "spec": {"containers": [{"image": "a/b:1"}]}, "status": {"phase": "Running"}}`}}
	has(t, scrape(t, metricsDeps(t, cluster, queueOf(aQueue)), metricsSource{"kubernetes", kubeMetrics}),
		`tabularia_pods{namespace="tab",component="b",phase="Running"} 1`, `-tabularia_memory_bytes`, `tabularia_collector_up{collector="kubernetes"} 1`)

	for _, bad := range []http.HandlerFunc{queueOf(`{}`), queueOf(`not json`),
		func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) }} {
		has(t, scrape(t, metricsDeps(t, &fakeCluster{}, bad), metricsSource{"queue", queueMetrics}),
			`-tabularia_jobs`, `-tabularia_workers`, `tabularia_collector_up{collector="queue"} 0`)
	}
}

func TestMetricsText(t *testing.T) {
	got := string(metricsText([]metric{{"tabularia_workers", nil, 0},
		{"tabularia_jobs", []string{"state", "a\"b\\c\nd"}, 1.5}, {"tabularia_memory_bytes", []string{"namespace", "n", "component", "c"}, 1e15}}))
	want := "# HELP tabularia_memory_bytes Memory of the pods, summed by component\n# TYPE tabularia_memory_bytes gauge\n" +
		"tabularia_memory_bytes{namespace=\"n\",component=\"c\"} 1000000000000000\n" +
		"# HELP tabularia_jobs Jobs running and waiting\n# TYPE tabularia_jobs gauge\ntabularia_jobs{state=\"a\\\"b\\\\c\\nd\"} 1.5\n" +
		"# HELP tabularia_workers Workers online\n# TYPE tabularia_workers gauge\ntabularia_workers 0\n"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestImageName(t *testing.T) {
	for in, want := range map[string]string{"postgres": "postgres", "postgres:16-alpine": "postgres", "ghcr.io/a/b/minio@sha256:12": "minio",
		"localhost:5000/valkey": "valkey", "registry:5000/x/redis:7": "redis", "": "unknown"} {
		if got := imageName(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// Off Kubernetes: no such source, and the machine's own memory and cores. With a real database,
// the runs of the last hour, as Administration → Performance counts them.
func TestTheMetricsOffKubernetes(t *testing.T) {
	w := newTrashWorld(t)
	t.Setenv("KUBERNETES_SERVICE_HOST", "")
	t.Setenv("KUBERNETES__TOKEN_FILE", filepath.Join(t.TempDir(), "none"))
	eng := httptest.NewServer(queueOf(aQueue))
	t.Cleanup(eng.Close)
	w.d.Engine, _ = engine.New(eng.URL, "a test fernet key, not of anything")
	ago := func(d time.Duration) string { return time.Now().UTC().Add(-d).Format("2006-01-02T15:04:05.000000") }
	for _, r := range []row{
		{"kind": "flow", "status": "SUCCESS", "finished_at": ago(time.Minute)},
		{"kind": "ingest", "status": "SUCCESS", "finished_at": ago(2 * time.Minute)},
		{"kind": "compact", "status": "SUCCESS", "finished_at": ago(time.Minute)},
		{"kind": "flow", "status": "SUCCESS", "finished_at": ago(2 * time.Hour)},
		{"kind": "flow", "status": "STARTED"},
	} {
		w.mk("runs", r)
	}
	rec := httptest.NewRecorder()
	Metrics(w.d).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	has(t, rec.Body.String(), `tabularia_runs_last_hour{status="SUCCESS"} 2`, `tabularia_runs_last_hour{status="FAILURE"} 0`,
		`-tabularia_runs_last_hour{status="STARTED"}`, `tabularia_capacity_cpu_cores{source="machine"}`,
		`tabularia_capacity_memory_bytes{source="machine"}`, `tabularia_collector_up{collector="runs"} 1`,
		`-tabularia_collector_up{collector="kubernetes"}`)
}
