package scaling

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/api"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/config"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/kube/kubetest"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/settings"
)

func TestARoundWithoutAnAutoscaler(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set: run gateway-go/scripts/test.sh")
	}
	db, err := pgxpool.New(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	clean := func() {
		_, _ = db.Exec(context.Background(), `DELETE FROM worker_scaling`)
		_, _ = db.Exec(context.Background(), `DELETE FROM gateway_settings WHERE key LIKE 'workers.%_memory_bytes'`)
	}
	clean()
	t.Cleanup(func() { clean(); db.Close() })
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}

	// a helm upgrade has just left one pod of each, born with the chart's memory
	cluster := kubetest.New(t, "34", map[string]*kubetest.Deployment{
		"run":  {Replicas: 1, Memory: "4Gi", Request: "1Gi", Pods: map[string]*kubetest.Pod{"r": {Memory: "4Gi"}}},
		"docs": {Replicas: 1, Memory: "3Gi", Request: "1Gi", Pods: map[string]*kubetest.Pod{"d": {Memory: "3Gi"}}},
		"prev": {Replicas: 1, Memory: "2Gi", Request: "1Gi", Pods: map[string]*kubetest.Pod{"p": {Memory: "2Gi"}}},
	})
	cfg := &config.Config{}
	cfg.Jobs.Kube = config.KubeJobsConfig{Namespace: "tab", Timeout: 10,
		RunWorkerDeployment: "run", RunWorkerMaxReplicas: 3, RunWorkerReplicas: 1, RunWorkerMaxMemory: "8Gi",
		DocumentsWorkerDeployment: "docs", DocumentsWorkerMaxReplicas: 3, DocumentsWorkerReplicas: 2, DocumentsWorkerMaxMemory: "8Gi",
		PreviewWorkerDeployment: "prev", PreviewWorkerMaxReplicas: 3, PreviewWorkerMaxMemory: "8Gi"} // the number not said
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := &scaling{db: db, log: log, panel: settings.New(cfg, false, log), cfg: cfg.Jobs.Kube, enabled: true, api: cluster.API()}
	round := func() int64 {
		t.Helper()
		n, err := s.oneRound(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	number := func(kind string) int64 { return cluster.Deployments[kind].Replicas }

	exec(`INSERT INTO worker_scaling (kind, min_replicas, max_replicas, updated_at) VALUES ('run', 5, 5, now())`) // the ceiling is 3 since
	exec(`INSERT INTO gateway_settings (key, value, updated_at) VALUES ($1, $2, now())`, api.WorkerMemoryKey("run"), "6442450944")
	if n := round(); n != 3 {
		t.Errorf("%d put right: %q", n, cluster.Took())
	}
	if number("run") != 3 || number("docs") != 2 || number("prev") != 1 {
		t.Errorf("pods: %d, %d, %d", number("run"), number("docs"), number("prev"))
	}
	if m := cluster.Deployments["run"].Pods["r"].Memory; m != "6144Mi" {
		t.Errorf("memory: %s", m)
	}
	cluster.Took()
	if n := round(); n != 0 || len(cluster.Took()) != 0 {
		t.Errorf("a round with nothing to do did %d", n)
	}

	// what one kind refuses does not keep the others waiting
	cluster.Refuse = "/deployments/run"
	cluster.Deployments["docs"].Replicas = 1
	if _, err := s.oneRound(t.Context()); err == nil || !strings.Contains(err.Error(), "forbidden") {
		t.Errorf("%v", err)
	}
	if number("docs") != 2 {
		t.Error("the documents workers waited for the run ones")
	}
	cluster.Refuse = ""

	// given back to the chart from the panel
	clean()
	round()
	if m := cluster.Deployments["run"].Pods["r"].Memory; number("run") != 1 || m != "4096Mi" {
		t.Errorf("the chart's: %d pods of %s", number("run"), m)
	}
}
