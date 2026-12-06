package streams

// The Kubernetes objects of a consumer that is on (docs/specs/stream-consumers.md, «Piece 5»),
// as the orchestrator's loop applies them in STREAM__NAMESPACE: a Secret with the pod's token
// and the connection's password, a Deployment of one pod, and a NetworkPolicy. Every one is
// labelled with the release and the consumer's id, so the loop finds the ones it must remove.
// Pure functions: what is applied is decided here, and tested without a cluster.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/config"
)

// The labels, the annotation and the Secret's keys.
const (
	LabelID        = "tabularia.org/stream-consumer"
	LabelComponent = "app.kubernetes.io/component"
	LabelInstance  = "app.kubernetes.io/instance"
	LabelName      = "app.kubernetes.io/name"
	LabelManagedBy = "app.kubernetes.io/managed-by"
	Component      = "stream-consumer"
	// on the pod: a fingerprint of its token and its password (a new one restarts it)
	AnnotationSecret = "tabularia.org/pod-secret"
	// FieldManager owns the fields the loop applies
	FieldManager = "tabularia-stream-consumers"
	SecretToken  = "pod-token"
	SecretPass   = "password"
	// PodGraceSeconds: a commit in flight is finished, then the last report (stream-service)
	PodGraceSeconds = 90
)

// Name is the name of every object of the consumer.
func Name(release string, id int64) string {
	suffix := "-stream-" + strconv.FormatInt(id, 10)
	if len(release)+len(suffix) > 63 {
		release = release[:63-len(suffix)]
	}
	return release + suffix
}

// Labels are what every object of the consumer carries.
func Labels(release string, id int64) map[string]any {
	return map[string]any{LabelName: "tabularia-stream", LabelInstance: release, LabelComponent: Component,
		LabelManagedBy: "tabularia", LabelID: strconv.FormatInt(id, 10)}
}

// Selector picks every object of every consumer of the release.
func Selector(release string) string {
	return LabelInstance + "=" + release + "," + LabelComponent + "=" + Component
}

func podLabels(release string, id int64) map[string]any {
	return map[string]any{LabelInstance: release, LabelComponent: Component, LabelID: strconv.FormatInt(id, 10)}
}

// ParseID is the consumer an object belongs to, by its label; 0 when it has none.
func ParseID(labels map[string]any) int64 {
	s, _ := labels[LabelID].(string)
	id, err := strconv.ParseInt(s, 10, 64)
	if err != nil || id < 1 {
		return 0
	}
	return id
}

// Runtime is what the pod is given; read from stream_consumers.runtime, each value missing or
// not a quantity taking its default.
type Runtime struct {
	CPU    string `json:"cpu"`
	Memory string `json:"memory"`
	Disk   string `json:"disk"`
}

// The defaults of a consumer's pod: the measured peak of the program is about 150 MB
// (docs/specs/stream-consumers-map.md).
const (
	DefaultCPU    = "500m"
	DefaultMemory = "256Mi"
	DefaultDisk   = "2Gi"
)

var (
	cpuQuantity    = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?m?$`)
	memoryQuantity = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?(Ki|Mi|Gi|Ti|K|M|G|T)?$`)
)

// ParseRuntime reads the stored runtime leniently.
func ParseRuntime(raw string) Runtime {
	rt := Runtime{CPU: DefaultCPU, Memory: DefaultMemory, Disk: DefaultDisk}
	var in Runtime
	if json.Unmarshal([]byte(raw), &in) != nil {
		return rt
	}
	if v := strings.TrimSpace(in.CPU); cpuQuantity.MatchString(v) {
		rt.CPU = v
	}
	if v := strings.TrimSpace(in.Memory); memoryQuantity.MatchString(v) {
		rt.Memory = v
	}
	if v := strings.TrimSpace(in.Disk); memoryQuantity.MatchString(v) {
		rt.Disk = v
	}
	return rt
}

// diskLimit is the disk with 256Mi more for the logs, as a quantity in Mi (the disk itself when
// it cannot be read: it was checked as a quantity, so only a unit this does not know).
func diskLimit(disk string) string {
	m := regexp.MustCompile(`^([0-9]+)(Mi|Gi|Ti)$`).FindStringSubmatch(disk)
	if m == nil {
		return disk
	}
	n, _ := strconv.ParseInt(m[1], 10, 64)
	mi := map[string]int64{"Mi": 1, "Gi": 1024, "Ti": 1024 * 1024}[m[2]] * n
	return strconv.FormatInt(mi+256, 10) + "Mi"
}

// PodWant is what the objects of one consumer are made from.
type PodWant struct {
	ID int64
	// the token the Secret holds and the connection's password: their fingerprint restarts the
	// pod when either changes (neither is written anywhere but the Secret)
	Token, Password string
	Runtime         Runtime
}

// SecretMark is the fingerprint of a token and a password together: enough to change with
// either, nothing to learn either from (the token is random and long).
func SecretMark(token, password string) string {
	sum := sha256.Sum256([]byte(token + "\x00" + password))
	return hex.EncodeToString(sum[:8])
}

func meta(c config.StreamPods, id int64) map[string]any {
	return map[string]any{"name": Name(c.Release, id), "namespace": c.Namespace, "labels": Labels(c.Release, id)}
}

// Secret holds the pod's token and the connection's password.
func Secret(c config.StreamPods, w PodWant) map[string]any {
	return map[string]any{"apiVersion": "v1", "kind": "Secret", "metadata": meta(c, w.ID), "type": "Opaque",
		"stringData": map[string]any{SecretToken: w.Token, SecretPass: w.Password}}
}

// Deployment runs the consumer's one pod: never two at once (Recreate); non-root, read-only
// root, no capabilities, no service account token; the batch's file in an emptyDir.
func Deployment(c config.StreamPods, w PodWant) map[string]any {
	rt := w.Runtime
	name := Name(c.Release, w.ID)
	fromSecret := func(env, key string) map[string]any {
		return map[string]any{"name": env, "valueFrom": map[string]any{"secretKeyRef": map[string]any{"name": name, "key": key}}}
	}
	container := map[string]any{
		"name": "stream", "image": c.Image, "imagePullPolicy": c.ImagePullPolicy,
		"env": []any{
			map[string]any{"name": "STREAM__CONSUMER_ID", "value": strconv.FormatInt(w.ID, 10)},
			map[string]any{"name": "STREAM__GATEWAY_URL", "value": c.GatewayURL},
			fromSecret("STREAM__POD_TOKEN", SecretToken),
			fromSecret("STREAM__PASSWORD", SecretPass),
			map[string]any{"name": "STREAM__DATA_DIR", "value": "/data"},
		},
		"resources": map[string]any{
			"requests": map[string]any{"cpu": rt.CPU, "memory": rt.Memory, "ephemeral-storage": rt.Disk},
			// the logs and the writable layer beside the batch's file
			"limits": map[string]any{"cpu": rt.CPU, "memory": rt.Memory, "ephemeral-storage": diskLimit(rt.Disk)},
		},
		"securityContext": map[string]any{"allowPrivilegeEscalation": false, "readOnlyRootFilesystem": true,
			"runAsNonRoot": true, "runAsUser": 10001, "runAsGroup": 10001,
			"capabilities": map[string]any{"drop": []any{"ALL"}}},
		"volumeMounts": []any{map[string]any{"name": "data", "mountPath": "/data"}},
	}
	pod := map[string]any{
		"automountServiceAccountToken":  false,
		"enableServiceLinks":            false,
		"terminationGracePeriodSeconds": PodGraceSeconds,
		"securityContext": map[string]any{"runAsNonRoot": true, "runAsUser": 10001, "runAsGroup": 10001, "fsGroup": 10001,
			"seccompProfile": map[string]any{"type": "RuntimeDefault"}},
		"containers": []any{container},
		"volumes":    []any{map[string]any{"name": "data", "emptyDir": map[string]any{"sizeLimit": rt.Disk}}},
	}
	if len(c.ImagePullSecrets) > 0 {
		secrets := []any{}
		for _, s := range c.ImagePullSecrets {
			secrets = append(secrets, map[string]any{"name": s})
		}
		pod["imagePullSecrets"] = secrets
	}
	return map[string]any{"apiVersion": "apps/v1", "kind": "Deployment", "metadata": meta(c, w.ID), "spec": map[string]any{
		"replicas":             1,
		"selector":             map[string]any{"matchLabels": podLabels(c.Release, w.ID)},
		"revisionHistoryLimit": 2,
		// one reader of a topic for a datasource: the pod before stops before the next starts
		"strategy": map[string]any{"type": "Recreate"},
		"template": map[string]any{
			"metadata": map[string]any{"labels": Labels(c.Release, w.ID),
				"annotations": map[string]any{AnnotationSecret: SecretMark(w.Token, w.Password)}},
			"spec": pod,
		},
	}}
}

// NetworkPolicy lets nothing in; out, DNS and the rules of STREAM__NETWORK_POLICY_EGRESS (the
// gateway, the object storage, the brokers), nothing else. Nil when the policies are off.
func NetworkPolicy(c config.StreamPods, id int64) map[string]any {
	if !c.NetworkPolicy {
		return nil
	}
	egress := []any{map[string]any{"ports": []any{map[string]any{"protocol": "UDP", "port": 53},
		map[string]any{"protocol": "TCP", "port": 53}}}}
	egress = append(egress, c.Egress...)
	return map[string]any{"apiVersion": "networking.k8s.io/v1", "kind": "NetworkPolicy", "metadata": meta(c, id),
		"spec": map[string]any{
			"podSelector": map[string]any{"matchLabels": podLabels(c.Release, id)},
			"policyTypes": []any{"Ingress", "Egress"},
			"ingress":     []any{},
			"egress":      egress,
		}}
}

// PodCluster is what the loop saw of the consumer's pod.
type PodCluster struct {
	Name     string `json:"name"`
	Phase    string `json:"phase"`
	Ready    bool   `json:"ready"`
	Restarts int64  `json:"restarts"`
	Reason   string `json:"reason"`
}

// ClusterStatus is what the loop saw of the consumer: stream_status.cluster.
type ClusterStatus struct {
	Wanted int         `json:"wanted"`
	Ready  int         `json:"ready"`
	Pod    *PodCluster `json:"pod"`
	Error  string      `json:"error"`
}
