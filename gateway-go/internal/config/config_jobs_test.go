package config

import (
	"strings"
	"testing"
)

func TestTheRoleIsAppSettingsRole(t *testing.T) {
	base := map[string]string{"GATEWAY_GO__UPSTREAM": "http://gateway:8000", "SECURITY__FERNET_KEY": "k"}
	c, err := Load(env(base))
	if err != nil {
		t.Fatal(err)
	}
	if c.Jobs.Role != "all" || !c.Jobs.Answers() || !c.Jobs.Works() {
		t.Errorf("default role %+v", c.Jobs)
	}
	base["APP__ROLE"] = "api"
	if c, err = Load(env(base)); err != nil || !c.Jobs.Answers() || c.Jobs.Works() {
		t.Errorf("api: %v %+v", err, c)
	}
	base["APP__ROLE"] = "worker"
	if _, err = Load(env(base)); err == nil || !strings.Contains(err.Error(), "APP__ROLE") {
		t.Errorf("an unknown role starts: %v", err)
	}
	// an orchestrator answers only /health: it needs no Python gateway behind
	c, err = Load(env(map[string]string{"APP__ROLE": "orchestrator", "SECURITY__FERNET_KEY": "k"}))
	if err != nil || c.Jobs.Answers() || !c.Jobs.Works() {
		t.Errorf("orchestrator: %v %+v", err, c)
	}
	if c.Jobs.MaxConcurrent != 20 || c.Jobs.QueuePoll != 1 || c.Jobs.DeadAfter != 60 || c.Jobs.IPRetentionDays != 90 ||
		c.Jobs.LogRetentionDays != 30 || c.Jobs.VersionsKept != 50 || c.Jobs.BackupPgDump != "pg_dump" {
		t.Errorf("defaults %+v", c.Jobs)
	}
	for k, v := range map[string]string{"ORCHESTRATOR__MAX_CONCURRENT": "0", "ORCHESTRATOR__QUEUE_POLL_SECONDS": "0",
		"AUDIT__IP_RETENTION_DAYS": "-1", "BACKUP__TIMEOUT_SECONDS": "59"} {
		vars := map[string]string{"APP__ROLE": "orchestrator", "SECURITY__FERNET_KEY": "k", k: v}
		if _, err := Load(env(vars)); err == nil || !strings.Contains(err.Error(), k) {
			t.Errorf("%s=%s accepted: %v", k, v, err)
		}
	}
}

// How long a model group's version of another release waits for a gateway of that release: ten
// minutes unless MODELS__OTHER_RELEASE_WAIT_SECONDS says otherwise, never under a minute.
func TestTheWaitForAnotherReleasesVersion(t *testing.T) {
	vars := map[string]string{"APP__ROLE": "orchestrator", "SECURITY__FERNET_KEY": "k"}
	c, err := Load(env(vars))
	if err != nil || c.Jobs.Kube.ModelsOtherReleaseWait != 600 {
		t.Fatalf("default: %v %d", err, c.Jobs.Kube.ModelsOtherReleaseWait)
	}
	vars["MODELS__OTHER_RELEASE_WAIT_SECONDS"] = "1800"
	if c, err = Load(env(vars)); err != nil || c.Jobs.Kube.ModelsOtherReleaseWait != 1800 {
		t.Errorf("set: %v %d", err, c.Jobs.Kube.ModelsOtherReleaseWait)
	}
	for _, bad := range []string{"59", "ten minutes"} {
		vars["MODELS__OTHER_RELEASE_WAIT_SECONDS"] = bad
		if _, err := Load(env(vars)); err == nil || !strings.Contains(err.Error(), "MODELS__OTHER_RELEASE_WAIT_SECONDS") {
			t.Errorf("%q accepted: %v", bad, err)
		}
	}
}

// How many statistical model groups' images are built at once: one unless MODELS__MAX_CONCURRENT_BUILDS
// says otherwise, never fewer, and a refusal at start names the variable.
func TestTheLimitOfConcurrentModelBuilds(t *testing.T) {
	vars := map[string]string{"APP__ROLE": "orchestrator", "SECURITY__FERNET_KEY": "k"}
	c, err := Load(env(vars))
	if err != nil || c.Jobs.Kube.ModelsMaxConcurrentBuilds != 1 {
		t.Fatalf("default: %v %d", err, c.Jobs.Kube.ModelsMaxConcurrentBuilds)
	}
	vars["MODELS__MAX_CONCURRENT_BUILDS"] = "3"
	if c, err = Load(env(vars)); err != nil || c.Jobs.Kube.ModelsMaxConcurrentBuilds != 3 {
		t.Errorf("set: %v %d", err, c.Jobs.Kube.ModelsMaxConcurrentBuilds)
	}
	for _, bad := range []string{"0", "-1", "two"} {
		vars["MODELS__MAX_CONCURRENT_BUILDS"] = bad
		if _, err := Load(env(vars)); err == nil || !strings.Contains(err.Error(), "MODELS__MAX_CONCURRENT_BUILDS") {
			t.Errorf("%q accepted: %v", bad, err)
		}
	}
}

// What the chart writes for the workers' pods when the panel may change them.
func TestTheWorkersPodsAsTheChartWritesThem(t *testing.T) {
	vars := map[string]string{"APP__ROLE": "orchestrator", "SECURITY__FERNET_KEY": "k"}
	c, err := Load(env(vars))
	if err != nil {
		t.Fatal(err)
	}
	if k := c.Jobs.Kube; k.RunWorkerReplicas != 0 || k.RunWorkerMaxMemory != "32Gi" || k.PreviewWorkerMaxMemory != "16Gi" || k.MachineMemory != "" {
		t.Errorf("defaults %+v", k)
	}
	vars["KUBERNETES__MACHINE_MEMORY"] = "24576Mi"
	for kind, n := range map[string]string{"RUN": "2", "DOCUMENTS": "3", "PREVIEW": "0"} {
		vars["KUBERNETES__"+kind+"_WORKER_REPLICAS"], vars["KUBERNETES__"+kind+"_WORKER_MAX_MEMORY"] = n, n+"Gi"
	}
	if c, err = Load(env(vars)); err != nil {
		t.Fatal(err)
	}
	if k := c.Jobs.Kube; k.RunWorkerReplicas != 2 || k.DocumentsWorkerReplicas != 3 || k.PreviewWorkerReplicas != 0 ||
		k.RunWorkerMaxMemory != "2Gi" || k.DocumentsWorkerMaxMemory != "3Gi" || k.MachineMemory != "24576Mi" {
		t.Errorf("%+v", k)
	}
	vars["KUBERNETES__RUN_WORKER_REPLICAS"] = "-1"
	if _, err := Load(env(vars)); err == nil || !strings.Contains(err.Error(), "KUBERNETES__RUN_WORKER_REPLICAS") {
		t.Errorf("-1 accepted: %v", err)
	}
}
