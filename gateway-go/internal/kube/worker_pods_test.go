package kube_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/config"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/kube"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/kube/kubetest"
)

var podsConfig = config.KubeJobsConfig{Namespace: "tab", RunWorkerDeployment: "w", RunWorkerMaxReplicas: 4, RunWorkerMaxMemory: "8Gi"}

func runTarget(t *testing.T) kube.ScalingTarget {
	t.Helper()
	target, err := kube.TargetOf(podsConfig, "run")
	if err != nil || !target.Fixed() || target.MaxMemory != 8<<30 {
		t.Fatalf("%+v %v", target, err)
	}
	return target
}

func TestCanResize(t *testing.T) {
	for minor, want := range map[string]bool{"33": false, "34": true, "34+": true, "37": true, "": false} {
		c := kubetest.New(t, minor, nil)
		if got, err := kube.CanResize(t.Context(), c.API()); err != nil || got != want {
			t.Errorf("1.%s: %v %v", minor, got, err)
		}
		// a cluster brought up to date under a gateway that asked before
		c.Minor = "35"
		if got, err := kube.CanResize(t.Context(), c.API()); err != nil || !got {
			t.Errorf("1.%s then 1.35: %v %v", minor, got, err)
		}
	}
}

func TestSetReplicas(t *testing.T) {
	c := kubetest.New(t, "34", map[string]*kubetest.Deployment{"w": {Replicas: 1}})
	for _, step := range []struct {
		n   int64
		did bool
	}{{3, true}, {3, false}, {1, true}} {
		if did, err := kube.SetReplicas(t.Context(), c.API(), podsConfig, runTarget(t), step.n); err != nil || did != step.did {
			t.Errorf("%d: %v %v", step.n, did, err)
		}
		if c.Deployments["w"].Replicas != step.n {
			t.Errorf("%d asked, %d there are", step.n, c.Deployments["w"].Replicas)
		}
	}
	// the number and nothing else, on `scale` and nowhere else
	if got := c.Took(); !slices.Equal(got, []string{`tab/deployments/w/scale {"spec": {"replicas": 3}}`, `tab/deployments/w/scale {"spec": {"replicas": 1}}`}) {
		t.Errorf("%q", got)
	}
}

func TestSetMemory(t *testing.T) {
	pods := func(limits ...string) map[string]*kubetest.Pod {
		out := map[string]*kubetest.Pod{}
		for i, m := range limits {
			out[string(rune('a'+i))] = &kubetest.Pod{Memory: m}
		}
		return out
	}
	for name, c := range map[string]struct {
		limit, request string
		has            []string
		saved          int64
		want           string
		changed        int
	}{
		"the panel's":                           {"4Gi", "1Gi", []string{"4Gi", "4Gi"}, 6 << 30, "6144Mi", 2},
		"one pod has it already":                {"4Gi", "1Gi", []string{"6Gi", "4Gi"}, 6 << 30, "6144Mi", 1},
		"back to the chart's":                   {"4Gi", "1Gi", []string{"6Gi"}, 0, "4096Mi", 1},
		"the chart's, as they are":              {"4Gi", "1Gi", []string{"4096Mi"}, 0, "4096Mi", 0},
		"a ceiling lowered since":               {"4Gi", "1Gi", []string{"4Gi"}, 64 << 30, "8192Mi", 1},
		"the pods ask for more since":           {"4Gi", "3Gi", []string{"4Gi"}, 2 << 30, "3072Mi", 1},
		"no limit anywhere":                     {"", "1Gi", []string{""}, 0, "", 0},
		"a limit where the chart has none":      {"", "1Gi", []string{""}, 2 << 30, "2048Mi", 1},
		"all the memory reserved, and it stays": {"4Gi", "4Gi", []string{"4Gi"}, 2 << 30, "2048Mi", 1},
	} {
		t.Run(name, func(t *testing.T) {
			k := kubetest.New(t, "34", map[string]*kubetest.Deployment{"w": {Memory: c.limit, Request: c.request, Pods: pods(c.has...)}})
			n, err := kube.SetMemory(t.Context(), k.API(), podsConfig, runTarget(t), c.saved)
			if err != nil || n != c.changed {
				t.Fatalf("%d pods, %v", n, err)
			}
			took := k.Took()
			for _, body := range took {
				if !strings.Contains(body, `"limits": {"memory": "`+c.want+`"}`) || strings.Contains(body, "requests") != (c.limit == c.request) {
					t.Errorf("%s", body)
				}
			}
			if n, err := kube.SetMemory(t.Context(), k.API(), podsConfig, runTarget(t), c.saved); err != nil || n != 0 {
				t.Errorf("the next round: %d pods, %v", n, err)
			}
		})
	}
	// a pod that is starting or going is left alone
	k := kubetest.New(t, "34", map[string]*kubetest.Deployment{"w": {Memory: "4Gi", Request: "1Gi",
		Pods: map[string]*kubetest.Pod{"new": {Memory: "4Gi", Phase: "Pending"}, "old": {Memory: "4Gi", Going: true}}}})
	if n, err := kube.SetMemory(t.Context(), k.API(), podsConfig, runTarget(t), 6<<30); err != nil || n != 0 {
		t.Errorf("%d pods, %v", n, err)
	}
	// the cluster's refusal names the pod
	k = kubetest.New(t, "34", map[string]*kubetest.Deployment{"w": {Memory: "4Gi", Request: "1Gi", Pods: pods("4Gi")}})
	k.Refuse = "/resize"
	if _, err := kube.SetMemory(t.Context(), k.API(), podsConfig, runTarget(t), 6<<30); err == nil || !strings.Contains(err.Error(), "the memory of a: ") || kube.Status(err) != 403 {
		t.Errorf("%v", err)
	}
}

func TestCheckMemory(t *testing.T) {
	w := kube.WorkerTemplate{Limit: 4 << 30, Request: 3 << 30}
	for bytes, want := range map[int64]string{1 << 30: "min", 3 << 30: "", 8 << 30: "", 8<<30 + 1: "ceiling"} {
		got := ""
		if p := kube.CheckMemory(runTarget(t), w, bytes); p != nil {
			got = p.Value("code").(string)
		}
		if got != want {
			t.Errorf("%d: %q, want %q", bytes, got, want)
		}
	}
	if f := (kube.WorkerTemplate{Limit: 4 << 30, Request: 4 << 30}).MemoryFloor(); f != kube.MinWorkerMemory {
		t.Errorf("reserved: from %d", f)
	}
}
