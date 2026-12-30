package kube

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/config"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/scriptcfg"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/settings"
)

// The number of the workers' pods where no autoscaler chooses it, and the memory of each, set
// from Administration → Workers.
//
// Neither changes the Deployment itself: a right to change it is a right to run any image. The
// number goes through its `scale`, the memory through the `resize` of each pod, which takes the
// resources and ignores the rest, and which a running worker gets without a restart. New pods
// are born with the chart's memory: the orchestrator resizes them at its next round
// (internal/jobs/scaling).

// MinWorkerMemory is the least the panel gives a worker's pod.
const MinWorkerMemory = 1 << 30

// resizeSince is the minor version of Kubernetes 1 that also lowers the memory of a running pod.
const resizeSince = 34

// WorkerTemplate is what a worker's Deployment says of its pods.
type WorkerTemplate struct {
	Container      string
	Selector       map[string]string
	Limit, Request int64 // memory, in bytes; 0: none
}

type podContainer struct {
	Name      string `json:"name"`
	Resources struct {
		Limits, Requests struct {
			Memory string `json:"memory"`
		}
	} `json:"resources"`
}

// into reads an answer of ScalingCall into a Go type.
func into(answer any, v any) error {
	s, err := pyjson.Dumps(answer, pyjson.Options{})
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(s), v)
}

// TemplateOf reads a Deployment as ScalingCall gives it. The worker is the first container.
func TemplateOf(deployment any) (WorkerTemplate, error) {
	var d struct {
		Spec struct {
			Selector struct {
				MatchLabels map[string]string `json:"matchLabels"`
			} `json:"selector"`
			Template struct {
				Spec struct {
					Containers []podContainer `json:"containers"`
				} `json:"spec"`
			} `json:"template"`
		} `json:"spec"`
	}
	if err := into(deployment, &d); err != nil {
		return WorkerTemplate{}, err
	}
	if len(d.Spec.Template.Spec.Containers) == 0 || len(d.Spec.Selector.MatchLabels) == 0 {
		return WorkerTemplate{}, errors.New("the workers' Deployment has no container or no selector")
	}
	c := d.Spec.Template.Spec.Containers[0]
	return WorkerTemplate{Container: c.Name, Selector: d.Spec.Selector.MatchLabels,
		Limit: settings.MemoryBytes(c.Resources.Limits.Memory), Request: settings.MemoryBytes(c.Resources.Requests.Memory)}, nil
}

// reserved: the pods ask for all the memory they may take, and must go on doing so (Kubernetes
// does not let a pod leave its class of service).
func (w WorkerTemplate) reserved() bool { return w.Limit > 0 && w.Limit == w.Request }

// MemoryFloor is the least memory a pod of these can be given.
func (w WorkerTemplate) MemoryFloor() int64 {
	if w.reserved() {
		return MinWorkerMemory
	}
	return max(MinWorkerMemory, w.Request)
}

// CheckMemory says why a pod cannot be given this memory, as the code the panel translates; nil
// when it can.
func CheckMemory(t ScalingTarget, w WorkerTemplate, bytes int64) pyjson.Object {
	switch {
	case bytes < w.MemoryFloor():
		return pyjson.Object{{Key: "code", Value: "min"}, {Key: "limit", Value: w.MemoryFloor()}}
	case bytes > t.MaxMemory:
		return pyjson.Object{{Key: "code", Value: "ceiling"}, {Key: "limit", Value: t.MaxMemory}}
	}
	return nil
}

var resizes sync.Map // the API's address → bool: a cluster's version does not change under a panel that is read every few seconds

// CanResize says whether the cluster changes the memory of a running pod.
func CanResize(ctx context.Context, k scriptcfg.Kubernetes) (bool, error) {
	if can, ok := resizes.Load(k.APIURL); ok && can.(bool) {
		return true, nil // an upgrade of the cluster only ever turns it on
	}
	answer, err := ScalingCall(ctx, k, http.MethodGet, "/version", nil)
	if err != nil {
		return false, err
	}
	var v struct{ Major, Minor string }
	if err := into(answer, &v); err != nil {
		return false, err
	}
	minor, _ := strconv.Atoi(strings.TrimRight(v.Minor, "+")) // «34+» on the managed ones
	can := v.Major == "1" && minor >= resizeSince
	resizes.Store(k.APIURL, can)
	return can, nil
}

// SetReplicas gives a Deployment without an autoscaler its number of pods, where it has another;
// whether it did.
func SetReplicas(ctx context.Context, k scriptcfg.Kubernetes, cfg config.KubeJobsConfig, t ScalingTarget, n int64) (bool, error) {
	path, _, err := ScalingPaths(cfg, t)
	if err != nil {
		return false, err
	}
	answer, err := ScalingCall(ctx, k, http.MethodGet, path+"/scale", nil)
	if err != nil {
		return false, err
	}
	var has struct {
		Spec struct {
			Replicas int64 `json:"replicas"`
		} `json:"spec"`
	}
	if err := into(answer, &has); err != nil || has.Spec.Replicas == n {
		return false, err
	}
	_, err = ScalingCall(ctx, k, http.MethodPatch, path+"/scale", pyjson.Object{{Key: "spec", Value: pyjson.Object{{Key: "replicas", Value: n}}}})
	return err == nil, err
}

// SetMemory gives the running pods of a kind of worker the memory saved from the panel, or the
// chart's where none is (0); how many had another.
func SetMemory(ctx context.Context, k scriptcfg.Kubernetes, cfg config.KubeJobsConfig, t ScalingTarget, saved int64) (int, error) {
	path, _, err := ScalingPaths(cfg, t)
	if err != nil {
		return 0, err
	}
	answer, err := ScalingCall(ctx, k, http.MethodGet, path, nil)
	if err != nil {
		return 0, err
	}
	w, err := TemplateOf(answer)
	if err != nil {
		return 0, err
	}
	want := w.Limit
	if saved > 0 && t.MaxMemory > 0 { // the chart's bounds may have changed since: they win
		want = max(min(saved, t.MaxMemory), w.MemoryFloor())
	}
	if want == 0 {
		return 0, nil
	}
	var labels []string
	for l, v := range w.Selector {
		labels = append(labels, l+"="+v)
	}
	slices.Sort(labels)
	ns, err := ScalingNamespace(cfg)
	if err != nil {
		return 0, err
	}
	pods := "/api/v1/namespaces/" + ns + "/pods"
	if answer, err = ScalingCall(ctx, k, http.MethodGet, pods+"?labelSelector="+url.QueryEscape(strings.Join(labels, ",")), nil); err != nil {
		return 0, err
	}
	var list struct {
		Items []struct {
			Metadata struct {
				Name              string  `json:"name"`
				DeletionTimestamp *string `json:"deletionTimestamp"`
			} `json:"metadata"`
			Spec struct {
				Containers []podContainer `json:"containers"`
			} `json:"spec"`
			Status struct {
				Phase string `json:"phase"`
			} `json:"status"`
		} `json:"items"`
	}
	if err := into(answer, &list); err != nil {
		return 0, err
	}
	memory := pyjson.Object{{Key: "memory", Value: quantity(want)}}
	resources := pyjson.Object{{Key: "limits", Value: memory}}
	if w.reserved() {
		resources = append(resources, pyjson.KV{Key: "requests", Value: memory})
	}
	body := pyjson.Object{{Key: "spec", Value: pyjson.Object{{Key: "containers", Value: []any{
		pyjson.Object{{Key: "name", Value: w.Container}, {Key: "resources", Value: resources}}}}}}}
	n := 0
	for _, p := range list.Items {
		if p.Status.Phase != "Running" || p.Metadata.DeletionTimestamp != nil {
			continue
		}
		at := slices.IndexFunc(p.Spec.Containers, func(c podContainer) bool { return c.Name == w.Container })
		if at < 0 || settings.MemoryBytes(p.Spec.Containers[at].Resources.Limits.Memory) == want {
			continue
		}
		_, err := scalingCall(ctx, k, http.MethodPatch, pods+"/"+p.Metadata.Name+"/resize", "application/strategic-merge-patch+json", body)
		if Status(err) == http.StatusNotFound {
			continue // gone since the list
		}
		if err != nil {
			return n, fmt.Errorf("the memory of %s: %w", p.Metadata.Name, err)
		}
		n++
	}
	return n, nil
}

func quantity(bytes int64) string {
	if bytes%(1<<20) == 0 {
		return strconv.FormatInt(bytes>>20, 10) + "Mi"
	}
	return strconv.FormatInt(bytes, 10)
}
