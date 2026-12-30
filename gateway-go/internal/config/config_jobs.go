package config

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// JobsConfig is what the background work reads of the environment (app/main.py
// start_background_work and the services it starts). The panel may change several of
// these: the loops read them through internal/settings, which starts from these values.
type JobsConfig struct {
	// APP__ROLE (AppSettings.role): «all» answers and works, «api» only answers,
	// «orchestrator» only works (and answers /health)
	Role string

	// ORCHESTRATOR__* (OrchestratorSettings). These and the other settings the panel may change
	// are read here to refuse a value pydantic would (a start that fails as the Python one);
	// the values in force are internal/settings' (from PanelEnv, with the panel's on top)
	RefreshWaitSeconds  int64
	LogRetentionDays    int64
	ContractResultsKept int64
	VersionsKept        int64
	AIChatRetentionDays int64
	PollInterval        float64
	QueuePoll           float64
	MaxConcurrent       int64
	Heartbeat           float64
	DeadAfter           float64

	// AUDIT__IP_RETENTION_DAYS (AuditSettings.ip_retention_days); the whole-row retention is
	// Config.AuditRetentionMinutes
	IPRetentionDays int64

	// WEBHOOKS__RETENTION_DAYS (WebhookSettings.retention_days); the timeout is
	// Admin.WebhooksTimeout
	WebhooksRetentionDays int64

	// TRASH__RETENTION_DAYS: the days a deleted object can still be restored; 0, the trash is
	// off and a deletion is for good at once (docs/specs/trash-core.md). Read here to refuse
	// a value out of its range at start; the value in force is the panel's (settings.TrashRetentionDays)
	TrashRetentionDays int64

	// BACKUP__PG_DUMP, BACKUP__TIMEOUT_SECONDS (BackupSettings); enabled, schedule and keep
	// are in Admin
	BackupPgDump  string
	BackupTimeout int64

	// Kube is what the Kubernetes loops read (scaling, script builds, notebooks, settings
	// rollout) that internal/scriptcfg and internal/kube do not
	Kube KubeJobsConfig

	// STREAM__*: how the orchestrator runs the pods of the consumers of a stream (loadStreamPods)
	Streams StreamPods
}

// KubeJobsConfig are the KUBERNETES__*, SCRIPTS__* and NOTEBOOKS__* values the Kubernetes
// loops read, with core/config.py's defaults and bounds. Some are on the panel too
// (internal/settings, settings_jobs.go): these are then the environment's.
type KubeJobsConfig struct {
	// KubernetesSettings
	Namespace                   string // empty = the pod's own (NamespaceFile)
	NamespaceFile               string
	RunWorkerDeployment         string
	RunWorkerAutoscaler         string // "hpa/<name>" | "scaledobject/<name>" | ""
	RunWorkerMaxReplicas        int64
	PreviewWorkerDeployment     string
	PreviewWorkerAutoscaler     string
	PreviewWorkerMaxReplicas    int64
	DocumentsWorkerDeployment   string
	DocumentsWorkerAutoscaler   string
	DocumentsWorkerMaxReplicas  int64
	MaintenanceWorkerDeployment string // no autoscaler: one pod
	RunWorkerReplicas           int64  // the chart's own, without an autoscaler; 0 = not said
	PreviewWorkerReplicas       int64
	DocumentsWorkerReplicas     int64
	RunWorkerMaxMemory          string // the most the panel may give a pod, a Kubernetes quantity
	PreviewWorkerMaxMemory      string
	DocumentsWorkerMaxMemory    string
	MachineMemory               string  // what the workers share, where they are on one machine; empty = not said
	Timeout                     float64 // kubernetes.timeout_seconds
	Rollout                     bool
	Release                     string
	AppName                     string

	// ScriptsSettings
	RegistryInsecure     bool
	RegistryPushSecret   string
	RegistryPullSecret   string
	RegistryCAConfigMap  string
	BuilderImage         string
	BuildTimeoutSeconds  int64   // scripts.build_timeout_seconds
	BuildCPU             string  // scripts.build_cpu
	BuildMemory          string  // scripts.build_memory
	CheckTimeoutSeconds  int64   // scripts.check_timeout_seconds
	ScriptsPollSeconds   float64 // scripts.poll_seconds
	ScriptsLogMaxBytes   int64   // scripts.log_max_bytes
	ScriptsJobTTLSeconds int64   // scripts.job_ttl_seconds

	ScriptsLint bool // scripts.lint

	// ModelsOtherReleaseWait is how long, in seconds, a statistical model group's version queued by
	// another release of Tabularia waits for a gateway of that release (MODELS__OTHER_RELEASE_WAIT_SECONDS)
	ModelsOtherReleaseWait int64

	// ModelsMaxConcurrentBuilds is how many statistical model groups' images are built at once, all the
	// gateway's replicas together (MODELS__MAX_CONCURRENT_BUILDS); the other versions wait queued
	ModelsMaxConcurrentBuilds int64

	// NotebooksSettings
	NotebooksIdleMinutes        int64
	NotebooksStartTimeout       int64
	NotebooksMaxVisitorsPerApp  int64 // notebooks.max_visitors_per_app
	NotebooksMaxVisitorsCeiling int64 // notebooks.max_visitors_ceiling

	// ContainersSettings (max_cpu, max_memory, max_timeout_seconds are Flows')
	ContainersPullCheck   int64   // containers.pull_check_seconds
	ContainersPoll        float64 // containers.poll_seconds
	ContainersJobTTL      int64   // containers.job_ttl_seconds
	ContainersLogMaxBytes int64   // containers.log_max_bytes
}

var (
	// ScriptsSettings._build_cpu and _build_memory
	buildCPU    = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?m?$`)
	buildMemory = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?(Ki|Mi|Gi|Ti|K|M|G|T)?$`)
)

// ValidBuildCPU is ScriptsSettings._build_cpu: a CPU quantity above zero (stripped).
func ValidBuildCPU(v string) bool {
	v = strings.TrimSpace(v)
	if !buildCPU.MatchString(v) {
		return false
	}
	f, err := strconv.ParseFloat(strings.TrimRight(v, "m"), 64)
	return err == nil && f > 0
}

// ValidBuildMemory is ScriptsSettings._build_memory.
func ValidBuildMemory(v string) bool { return buildMemory.MatchString(strings.TrimSpace(v)) }

func loadKubeJobs(r *reader) KubeJobsConfig {
	k := KubeJobsConfig{
		Namespace:                   r.str("KUBERNETES__NAMESPACE", ""),
		NamespaceFile:               r.str("KUBERNETES__NAMESPACE_FILE", "/var/run/secrets/kubernetes.io/serviceaccount/namespace"),
		RunWorkerDeployment:         r.str("KUBERNETES__RUN_WORKER_DEPLOYMENT", ""),
		RunWorkerAutoscaler:         r.str("KUBERNETES__RUN_WORKER_AUTOSCALER", ""),
		RunWorkerMaxReplicas:        int64(r.integer("KUBERNETES__RUN_WORKER_MAX_REPLICAS", 10, 1, 0)),
		PreviewWorkerDeployment:     r.str("KUBERNETES__PREVIEW_WORKER_DEPLOYMENT", ""),
		PreviewWorkerAutoscaler:     r.str("KUBERNETES__PREVIEW_WORKER_AUTOSCALER", ""),
		PreviewWorkerMaxReplicas:    int64(r.integer("KUBERNETES__PREVIEW_WORKER_MAX_REPLICAS", 8, 1, 0)),
		DocumentsWorkerDeployment:   r.str("KUBERNETES__DOCUMENTS_WORKER_DEPLOYMENT", ""),
		DocumentsWorkerAutoscaler:   r.str("KUBERNETES__DOCUMENTS_WORKER_AUTOSCALER", ""),
		DocumentsWorkerMaxReplicas:  int64(r.integer("KUBERNETES__DOCUMENTS_WORKER_MAX_REPLICAS", 6, 1, 0)),
		MaintenanceWorkerDeployment: r.str("KUBERNETES__MAINTENANCE_WORKER_DEPLOYMENT", ""),
		RunWorkerReplicas:           int64(r.integer("KUBERNETES__RUN_WORKER_REPLICAS", 0, 0, -1)),
		PreviewWorkerReplicas:       int64(r.integer("KUBERNETES__PREVIEW_WORKER_REPLICAS", 0, 0, -1)),
		DocumentsWorkerReplicas:     int64(r.integer("KUBERNETES__DOCUMENTS_WORKER_REPLICAS", 0, 0, -1)),
		RunWorkerMaxMemory:          r.str("KUBERNETES__RUN_WORKER_MAX_MEMORY", "32Gi"),
		PreviewWorkerMaxMemory:      r.str("KUBERNETES__PREVIEW_WORKER_MAX_MEMORY", "16Gi"),
		DocumentsWorkerMaxMemory:    r.str("KUBERNETES__DOCUMENTS_WORKER_MAX_MEMORY", "16Gi"),
		MachineMemory:               r.str("KUBERNETES__MACHINE_MEMORY", ""),
		Timeout:                     r.float("KUBERNETES__TIMEOUT_SECONDS", 10),
		Rollout:                     r.boolean("KUBERNETES__ROLLOUT", false),
		Release:                     r.str("KUBERNETES__RELEASE", ""),
		AppName:                     r.str("KUBERNETES__APP_NAME", ""),
		RegistryInsecure:            r.boolean("SCRIPTS__REGISTRY_INSECURE", false),
		RegistryPushSecret:          r.str("SCRIPTS__REGISTRY_PUSH_SECRET", ""),
		RegistryPullSecret:          r.str("SCRIPTS__REGISTRY_PULL_SECRET", ""),
		RegistryCAConfigMap:         r.str("SCRIPTS__REGISTRY_CA_CONFIGMAP", ""),
		BuilderImage:                r.str("SCRIPTS__BUILDER_IMAGE", "moby/buildkit:v0.33.1-rootless"),
		BuildTimeoutSeconds:         int64(r.integer("SCRIPTS__BUILD_TIMEOUT_SECONDS", 3600, 60, 0)),
		BuildCPU:                    strings.TrimSpace(r.str("SCRIPTS__BUILD_CPU", "2")),
		BuildMemory:                 strings.TrimSpace(r.str("SCRIPTS__BUILD_MEMORY", "4Gi")),
		CheckTimeoutSeconds:         int64(r.integer("SCRIPTS__CHECK_TIMEOUT_SECONDS", 300, 30, 0)),
		ScriptsPollSeconds:          r.float("SCRIPTS__POLL_SECONDS", 5),
		ScriptsLogMaxBytes:          int64(r.integer("SCRIPTS__LOG_MAX_BYTES", 262_144, 4096, 0)),
		ScriptsJobTTLSeconds:        int64(r.integer("SCRIPTS__JOB_TTL_SECONDS", 3600, 60, 0)),
		NotebooksIdleMinutes:        int64(r.integer("NOTEBOOKS__IDLE_MINUTES", 15, 1, 24*60)),
		NotebooksStartTimeout:       int64(r.integer("NOTEBOOKS__START_TIMEOUT_SECONDS", 300, 30, 3600)),
		ScriptsLint:                 r.boolean("SCRIPTS__LINT", true),
		ModelsOtherReleaseWait:      int64(r.integer("MODELS__OTHER_RELEASE_WAIT_SECONDS", 600, 60, 0)),
		ModelsMaxConcurrentBuilds:   int64(r.integer("MODELS__MAX_CONCURRENT_BUILDS", 1, 1, 0)),
		NotebooksMaxVisitorsPerApp:  int64(r.integer("NOTEBOOKS__MAX_VISITORS_PER_APP", 10, 1, 1000)),
		NotebooksMaxVisitorsCeiling: int64(r.integer("NOTEBOOKS__MAX_VISITORS_CEILING", 50, 1, 1000)),
		ContainersPullCheck:         int64(r.integer("CONTAINERS__PULL_CHECK_SECONDS", 300, 30, 0)),
		ContainersPoll:              r.float("CONTAINERS__POLL_SECONDS", 3),
		ContainersJobTTL:            int64(r.integer("CONTAINERS__JOB_TTL_SECONDS", 3600, 60, 0)),
		ContainersLogMaxBytes:       int64(r.integer("CONTAINERS__LOG_MAX_BYTES", 262_144, 4096, 0)),
	}
	if k.ContainersPoll <= 0 {
		r.fail("CONTAINERS__POLL_SECONDS", "must be greater than 0")
		k.ContainersPoll = 3
	}
	if k.Timeout <= 0 {
		r.fail("KUBERNETES__TIMEOUT_SECONDS", "must be greater than 0")
		k.Timeout = 10
	}
	if k.ScriptsPollSeconds <= 0 {
		r.fail("SCRIPTS__POLL_SECONDS", "must be greater than 0")
		k.ScriptsPollSeconds = 5
	}
	if !ValidBuildCPU(k.BuildCPU) {
		r.fail("SCRIPTS__BUILD_CPU", "is a Kubernetes CPU quantity: 2, 1.5 or 1500m")
		k.BuildCPU = "2"
	}
	if !ValidBuildMemory(k.BuildMemory) {
		r.fail("SCRIPTS__BUILD_MEMORY", "is a Kubernetes memory quantity: 4Gi, 6144Mi")
		k.BuildMemory = "4Gi"
	}
	return k
}

// Roles are AppSettings.role's Literal.
var Roles = []string{"all", "api", "orchestrator"}

// Answers says whether this process serves the API (every role but «orchestrator»).
func (j JobsConfig) Answers() bool { return j.Role != "orchestrator" }

// Works says whether this process does the background work (every role but «api»).
func (j JobsConfig) Works() bool { return j.Role != "api" }

func loadJobs(r *reader) JobsConfig {
	j := JobsConfig{
		Role:                  r.str("APP__ROLE", "all"),
		RefreshWaitSeconds:    int64(r.integer("ORCHESTRATOR__REFRESH_WAIT_SECONDS", 600, -(1 << 62), -(1<<62)-1)),
		LogRetentionDays:      int64(r.integer("ORCHESTRATOR__LOG_RETENTION_DAYS", 30, 0, -1)),
		ContractResultsKept:   int64(r.integer("ORCHESTRATOR__CONTRACT_RESULTS_KEPT", 100, 0, -1)),
		VersionsKept:          int64(r.integer("ORCHESTRATOR__VERSIONS_KEPT", 50, 0, -1)),
		AIChatRetentionDays:   int64(r.integer("ORCHESTRATOR__AI_CHAT_RETENTION_DAYS", 90, 0, -1)),
		PollInterval:          r.float("ORCHESTRATOR__POLL_INTERVAL_SECONDS", 3.0),
		QueuePoll:             r.positive("ORCHESTRATOR__QUEUE_POLL_SECONDS", 1.0),
		MaxConcurrent:         int64(r.integer("ORCHESTRATOR__MAX_CONCURRENT", 20, 1, -1)),
		Heartbeat:             r.positive("ORCHESTRATOR__HEARTBEAT_SECONDS", 10.0),
		DeadAfter:             r.positive("ORCHESTRATOR__DEAD_AFTER_SECONDS", 60.0),
		IPRetentionDays:       int64(r.integer("AUDIT__IP_RETENTION_DAYS", 90, 0, -1)),
		WebhooksRetentionDays: int64(r.integer("WEBHOOKS__RETENTION_DAYS", 30, 1, -1)),
		TrashRetentionDays:    int64(r.integer("TRASH__RETENTION_DAYS", 7, 0, 3650)),
		BackupPgDump:          r.str("BACKUP__PG_DUMP", "pg_dump"),
		BackupTimeout:         int64(r.integer("BACKUP__TIMEOUT_SECONDS", 3600, 60, -1)),
		Kube:                  loadKubeJobs(r),
		Streams:               loadStreamPods(r),
	}
	known := false
	for _, role := range Roles {
		known = known || j.Role == role
	}
	if !known {
		// a Literal pydantic refuses: the Python gateway does not start either
		r.fail("APP__ROLE", fmt.Sprintf("is not one of 'all', 'api', 'orchestrator': %q", j.Role))
	}
	return j
}

// StreamPods is how the orchestrator runs the pod of each consumer of a stream that is on
// (docs/specs/stream-consumers.md, «Piece 5»); the Helm chart sets every value, and sets
// STREAM__IMAGE only with streams.enabled: a consumer runs only where it is set.
type StreamPods struct {
	// STREAM__NAMESPACE: where the pods and their objects go (default: SCRIPTS__NAMESPACE)
	Namespace string
	// KUBERNETES__RELEASE: the release whose objects these are (their names and labels)
	Release string
	// STREAM__IMAGE, STREAM__IMAGE_PULL_POLICY, STREAM__IMAGE_PULL_SECRETS (names,
	// comma-separated, of Secrets of the namespace): the pods' image, tabularia-stream
	Image            string
	ImagePullPolicy  string
	ImagePullSecrets []string
	// STREAM__GATEWAY_URL: the gateway's address inside the cluster, which the pods ask for
	// their configuration and commit to (default: NOTEBOOKS__GATEWAY_URL)
	GatewayURL string
	// STREAM__NETWORK_POLICY: each consumer gets a NetworkPolicy: nothing in; out, DNS and the
	// rules of STREAM__NETWORK_POLICY_EGRESS (a JSON list of NetworkPolicyEgressRule: the
	// gateway, the object storage, the brokers) and nothing else
	NetworkPolicy bool
	Egress        []any
}

func loadStreamPods(r *reader) StreamPods {
	p := StreamPods{
		Namespace:       strings.TrimSpace(r.str("STREAM__NAMESPACE", "")),
		Release:         strings.TrimSpace(r.str("KUBERNETES__RELEASE", "")),
		Image:           strings.TrimSpace(r.str("STREAM__IMAGE", "")),
		ImagePullPolicy: strings.TrimSpace(r.str("STREAM__IMAGE_PULL_POLICY", "IfNotPresent")),
		GatewayURL:      strings.TrimRight(strings.TrimSpace(r.str("STREAM__GATEWAY_URL", "")), "/"),
		NetworkPolicy:   r.boolean("STREAM__NETWORK_POLICY", true),
		Egress:          jsonList(r, "STREAM__NETWORK_POLICY_EGRESS"),
	}
	if p.Namespace == "" {
		p.Namespace = strings.TrimSpace(r.str("SCRIPTS__NAMESPACE", ""))
	}
	if p.Release == "" {
		p.Release = "tabularia"
	}
	switch p.ImagePullPolicy {
	case "Always", "IfNotPresent", "Never":
	default:
		r.fail("STREAM__IMAGE_PULL_POLICY", fmt.Sprintf("is not Always, IfNotPresent or Never: %q", p.ImagePullPolicy))
		p.ImagePullPolicy = "IfNotPresent"
	}
	for _, name := range strings.Split(r.str("STREAM__IMAGE_PULL_SECRETS", ""), ",") {
		if name = strings.TrimSpace(name); name != "" {
			p.ImagePullSecrets = append(p.ImagePullSecrets, name)
		}
	}
	if p.GatewayURL == "" {
		p.GatewayURL = strings.TrimRight(strings.TrimSpace(r.str("NOTEBOOKS__GATEWAY_URL", "")), "/")
	}
	return p
}
