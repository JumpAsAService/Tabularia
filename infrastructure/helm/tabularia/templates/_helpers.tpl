{{/*
Shared helpers.

The important one is "tabularia.celeryDeployment": the run worker, the preview
worker and beat differ only by command, queue and sizing, so they share a single
deployment template. Keeping them identical is deliberate — they run the same
image and must see the same configuration.
*/}}

{{/*
The cap of a role's parquet cache, in bytes, as a whole number ("0" when off). A number written
as a quantity ("4Gi") would read as 0 and switch the cache off without a word: it fails instead.
*/}}
{{- define "tabularia.parquetCacheBytes" -}}
{{- $raw := "0" -}}
{{- if .parquetCache }}{{- $raw = (.parquetCache.maxBytes | default 0 | toString) -}}{{- end -}}
{{- if not (regexMatch `^[0-9]+(\.[0-9]+)?(e\+?[0-9]+)?$` $raw) -}}
{{- fail (printf "parquetCache.maxBytes must be a number of bytes (4294967296 for 4 GiB), not %q" $raw) -}}
{{- end -}}
{{- printf "%d" (int64 (float64 $raw)) -}}
{{- end }}

{{- define "tabularia.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "tabularia.fullname" -}}
{{- if .Values.fullnameOverride -}}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- printf "%s-%s" .Release.Name (include "tabularia.name" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}
{{- end -}}

{{- define "tabularia.labels" -}}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
app.kubernetes.io/name: {{ include "tabularia.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end -}}

{{- define "tabularia.serviceAccountName" -}}
{{- if .Values.serviceAccount.create -}}
{{- default (include "tabularia.fullname" .) .Values.serviceAccount.name -}}
{{- else -}}
{{- default "default" .Values.serviceAccount.name -}}
{{- end -}}
{{- end -}}

{{/* Name of the Secret every pod reads from. */}}
{{- define "tabularia.secretName" -}}
{{- if .Values.existingSecret -}}
{{- .Values.existingSecret -}}
{{- else -}}
{{- printf "%s-secrets" (include "tabularia.fullname" .) -}}
{{- end -}}
{{- end -}}

{{- define "tabularia.configMapName" -}}
{{- printf "%s-config" (include "tabularia.fullname" .) -}}
{{- end -}}

{{/* Fully qualified image reference; registry is optional. */}}
{{- define "tabularia.image" -}}
{{- $img := index .root.Values.image .component -}}
{{- if .root.Values.image.registry -}}
{{- printf "%s/%s:%s" .root.Values.image.registry $img.repository $img.tag -}}
{{- else -}}
{{- printf "%s:%s" $img.repository $img.tag -}}
{{- end -}}
{{- end -}}

{{/*
Every pod reads the same ConfigMap and Secret, exactly as docker-compose feeds
the same .env to every service. It keeps the deployment honest: SECURITY__FERNET_KEY
in particular MUST be identical everywhere or stored database credentials become
undecryptable.
*/}}
{{/*
A value for an environment variable, quoted. Helm reads every number in a values
file as a float, and `quote` prints a float of a million or more in exponent form
("5e+06"), which the application refuses as an integer — the engine would not
start. Whole numbers are printed in full; everything else as it is.
*/}}
{{- define "tabularia.env" -}}
{{- if and (kindIs "float64" .) (eq (float64 (int64 .)) .) -}}
{{- int64 . | toString | quote -}}
{{- else -}}
{{- toString . | quote -}}
{{- end -}}
{{- end -}}

{{/*
Secrets a role must NOT hold. Every pod reads the one Secret (envFrom); these
`env` entries, which win over envFrom, empty what the role has no use for — as
the production compose file does.
  gateway-only: the engine roles run users' SQL and connections, and whoever took
  one over must not find the key that signs sessions or the metadata password.
  engine-only: the gateway needs neither the storage nor the warehouse keys.
*/}}
{{- define "tabularia.withoutGatewaySecrets" -}}
{{- range list "JWT__SECRET" "DB__PASSWORD" "DB__URL" "AUTH__ADMIN_PASSWORD" "OIDC__CLIENT_SECRET" "AI__SECRET_KEY" "OPENLINEAGE__API_KEY" }}
- name: {{ . }}
  value: ""
{{- end }}
{{- end -}}

{{- define "tabularia.withoutEngineSecrets" -}}
{{- range list "STORAGE__ACCESS_KEY" "STORAGE__SECRET_KEY" "BACKUP__ACCESS_KEY" "BACKUP__SECRET_KEY" "REDIS__PASSWORD" "CLICKHOUSE_EXTERNAL__PASSWORD" "CLICKHOUSE_EXTERNAL__AI_PASSWORD" "BIGQUERY__CREDENTIALS_B64" }}
- name: {{ . }}
  value: ""
{{- end }}
{{- end -}}

{{/*
Rolls the pods when the chart's Secret changes, as checksum/config does for the
ConfigMap: environment variables are read when a container starts, so without it a
new key or password in the values stays unused until something restarts the pods.
A Secret of your own (existingSecret) is outside the chart: restart the pods after
changing it.
*/}}
{{- define "tabularia.secretChecksum" -}}
{{- if not .Values.existingSecret }}
checksum/secret: {{ include (print .Template.BasePath "/secret.yaml") . | sha256sum }}
{{- end }}
{{- end -}}

{{- define "tabularia.envFrom" -}}
- configMapRef:
    name: {{ include "tabularia.configMapName" . }}
- secretRef:
    name: {{ include "tabularia.secretName" . }}
{{- end -}}

{{- define "tabularia.imagePullSecrets" -}}
{{- with .Values.image.pullSecrets }}
imagePullSecrets:
{{ toYaml . | indent 2 }}
{{- end }}
{{- end -}}

{{/*
Deployment shared by the three Celery roles.
Call with: (dict "root" $ "role" "worker" "cfg" .Values.worker "command" (list ...))
*/}}
{{- define "tabularia.celeryDeployment" -}}
{{- $root := .root -}}
{{- $cfg := .cfg -}}
apiVersion: apps/v1
kind: Deployment
metadata:
  name: {{ include "tabularia.fullname" $root }}-{{ .role }}
  labels:
    {{- include "tabularia.labels" $root | nindent 4 }}
    app.kubernetes.io/component: {{ .role }}
spec:
  {{- if .singleton }}
  # One pod: beat must be a singleton (README → Why beat is a singleton), and one is
  # all the maintenance worker needs.
  replicas: 1
  strategy:
    type: Recreate
  {{- else }}
  {{- if and (not $cfg.autoscaling.enabled) (not (and $root.Values.adminScaling.enabled $cfg.replicaCount)) }}
  replicas: {{ $cfg.replicaCount }}
  {{- end }}
  {{- /* with adminScaling the orchestrator gives the number, replicaCount or the panel's
  (tabularia.scalingEnv): written here too, an upgrade would put the chart's back, or stop on it */}}
  {{- end }}
  selector:
    matchLabels:
      app.kubernetes.io/name: {{ include "tabularia.name" $root }}
      app.kubernetes.io/instance: {{ $root.Release.Name }}
      app.kubernetes.io/component: {{ .role }}
  template:
    metadata:
      annotations:
        # Roll the pods when configuration changes; without this a values-only
        # upgrade leaves the old settings running.
        checksum/config: {{ include (print $root.Template.BasePath "/configmap.yaml") $root | sha256sum }}
        {{- include "tabularia.secretChecksum" $root | nindent 8 }}
        {{- with $cfg.podAnnotations }}
        {{- toYaml . | nindent 8 }}
        {{- end }}
      labels:
        {{- include "tabularia.labels" $root | nindent 8 }}
        app.kubernetes.io/component: {{ .role }}
    spec:
      {{- include "tabularia.imagePullSecrets" $root | nindent 6 }}
      serviceAccountName: {{ include "tabularia.serviceAccountName" $root }}
      automountServiceAccountToken: {{ $root.Values.serviceAccount.automountToken }}
      securityContext:
        {{- toYaml $root.Values.podSecurityContext | nindent 8 }}
      # Long-running tasks: let Celery finish the task in flight instead of
      # killing it mid-write during a rolling update.
      terminationGracePeriodSeconds: {{ $cfg.terminationGracePeriodSeconds | default 60 }}
      {{- $charts := and .chartRenderer $root.Values.reports.chartRenderer.enabled }}
      {{- if $charts }}
      {{- $port := $root.Values.reports.chartRenderer.port | int }}
      initContainers:
        # The reports' charts (ECharts to SVG) for the reports this worker renders: from the
        # frontend image, on 127.0.0.1 only, so nothing outside the pod reaches it. A native
        # sidecar (restartPolicy: Always): it starts before the worker and stops after the
        # worker has finished the render in flight. No startup probe, on purpose: the worker
        # never waits for it, and if it is down only a report with a chart fails, saying so.
        - name: chart-renderer
          image: {{ include "tabularia.image" (dict "root" $root "component" "frontend") }}
          imagePullPolicy: {{ $root.Values.image.pullPolicy }}
          restartPolicy: Always
          securityContext:
            {{- toYaml $root.Values.containerSecurityContext | nindent 12 }}
          command: ["node", "/app/chart-renderer/render.mjs", "--serve", "{{ $port }}", "--host", "127.0.0.1"]
          resources:
            {{- toYaml $root.Values.reports.chartRenderer.resources | nindent 12 }}
      {{- end }}
      containers:
        - name: {{ .role }}
          image: {{ include "tabularia.image" (dict "root" $root "component" "backend") }}
          imagePullPolicy: {{ $root.Values.image.pullPolicy }}
          securityContext:
            {{- toYaml $root.Values.containerSecurityContext | nindent 12 }}
          command:
            {{- toYaml .command | nindent 12 }}
          envFrom:
            {{- include "tabularia.envFrom" $root | nindent 12 }}
          env:
            {{- if $cfg.concurrency }}
            - name: CELERY__WORKER_CONCURRENCY
              value: {{ $cfg.concurrency | quote }}
            {{- end }}
            # glibc opens one malloc arena per thread; with Polars/Arrow thread
            # pools that inflates resident memory. Capping the arenas flattens it.
            - name: MALLOC_ARENA_MAX
              value: "2"
            # past the size of /tmp the kubelet evicts the pod at once: DuckDB spills within it
            - name: TMP_SIZE_LIMIT
              value: {{ $cfg.tmpSizeLimit | quote }}
            {{- if (include "tabularia.parquetCacheBytes" $cfg | int64) }}
            # the parquet files the previews read, kept on the pod's disk (see parquetCache in values.yaml)
            - name: ENGINE__PARQUET_CACHE_DIR
              value: /parquet-cache
            - name: ENGINE__PARQUET_CACHE_MAX_BYTES
              value: {{ include "tabularia.parquetCacheBytes" $cfg | quote }}
            {{- end }}
            {{- if .chartRenderer }}
            # the reports' charts: the sidecar above, or none (a report with a chart then fails, saying so)
            - name: REPORTS__CHART_URL
              value: {{ ternary (printf "http://127.0.0.1:%d" ($root.Values.reports.chartRenderer.port | int)) "" $charts | quote }}
            {{- end }}
            {{- include "tabularia.withoutGatewaySecrets" $root | nindent 12 }}
          resources:
            {{- toYaml $cfg.resources | nindent 12 }}
          volumeMounts:
            - name: tmp
              mountPath: /tmp
            {{- if (include "tabularia.parquetCacheBytes" $cfg | int64) }}
            - name: parquet-cache
              mountPath: /parquet-cache
            {{- end }}
      volumes:
        # The image runs with a read-only root filesystem, so every scratch write
        # goes here. Size it for the largest dataset this role handles.
        - name: tmp
          emptyDir:
            sizeLimit: {{ $cfg.tmpSizeLimit }}
        {{- if (include "tabularia.parquetCacheBytes" $cfg | int64) }}
        # The cap plus a gigabyte: a file used a moment ago is not evicted even over the cap,
        # and past the volume's limit the kubelet evicts the pod at once.
        - name: parquet-cache
          emptyDir:
            sizeLimit: {{ add (include "tabularia.parquetCacheBytes" $cfg | int64) 1073741824 | int64 }}
        {{- end }}
      {{- with $cfg.nodeSelector }}
      nodeSelector:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      {{- with $cfg.tolerations }}
      tolerations:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      {{- with $cfg.affinity }}
      affinity:
        {{- toYaml . | nindent 8 }}
      {{- end }}
{{- end -}}

{{/*
Admin → Workers on Kubernetes (adminScaling.enabled): where the gateway finds the
worker Deployments, their autoscalers (none, a CPU HPA or a KEDA ScaledObject, by
the same name), the number of pods without one, and the most pods and memory the panel may
set for each. The maintenance worker is one pod: the panel only shows it.
*/}}
{{- define "tabularia.scalingEnv" -}}
{{- $full := include "tabularia.fullname" . -}}
- name: KUBERNETES__SCALING
  value: "true"
{{- range $kind, $v := dict "run" (dict "role" "worker" "cfg" .Values.worker) "documents" (dict "role" "documents-worker" "cfg" .Values.documentsWorker) "preview" (dict "role" "preview-worker" "cfg" .Values.previewWorker) }}
{{- $name := printf "%s-%s" $full $v.role }}
{{- $a := $v.cfg.autoscaling }}
- name: KUBERNETES__{{ upper $kind }}_WORKER_DEPLOYMENT
  value: {{ $name | quote }}
- name: KUBERNETES__{{ upper $kind }}_WORKER_AUTOSCALER
  value: {{ ternary (printf "%s/%s" (ternary "scaledobject" "hpa" (dig "keda" "enabled" false $a)) $name) "" (and $a.enabled true) | quote }}
- name: KUBERNETES__{{ upper $kind }}_WORKER_MAX_REPLICAS
  value: {{ $a.panelMaxReplicas | default $a.maxReplicas | quote }}
- name: KUBERNETES__{{ upper $kind }}_WORKER_REPLICAS
  value: {{ $v.cfg.replicaCount | quote }}
{{- with $v.cfg.panelMaxMemory }}
- name: KUBERNETES__{{ upper $kind }}_WORKER_MAX_MEMORY
  value: {{ . | quote }}
{{- end }}
{{- end }}
{{- with .Values.adminScaling.machineMemory }}
- name: KUBERNETES__MACHINE_MEMORY
  value: {{ . | quote }}
{{- end }}
- name: KUBERNETES__MAINTENANCE_WORKER_DEPLOYMENT
  value: {{ printf "%s-maintenance-worker" $full | quote }}
{{- end -}}

{{/*
Admin → Scripting environments (scripts.enabled): the two namespaces, and what the
gateway needs to build the images there.
*/}}
{{- define "tabularia.scriptsNamespace" -}}
{{- .Values.scripts.namespace | default (printf "%s-scripts" .Release.Namespace) -}}
{{- end -}}

{{- define "tabularia.scriptBuildsNamespace" -}}
{{- .Values.scripts.buildNamespace | default (printf "%s-script-builds" .Release.Namespace) -}}
{{- end -}}

{{- define "tabularia.scriptTrialsNamespace" -}}
{{- .Values.scripts.trialNamespace | default (printf "%s-scripts-dev" .Release.Namespace) -}}
{{- end -}}

{{/*
The notebooks' own address (scripts.notebooks.host, .origin): the host the Ingress
sends to the gateway alone, and the origin the browser writes — https://<host> with the
Ingress's TLS, http://<host> without, or scripts.notebooks.origin when it has a port.
Empty without scripts. docs/capabilities/notebooks.md, «An address of their own».
*/}}
{{- define "tabularia.notebooksHost" -}}
{{- $n := .Values.scripts.notebooks | default dict -}}
{{- if .Values.scripts.enabled -}}
{{- if $n.host -}}
{{- $n.host | lower -}}
{{- else if $n.origin -}}
{{- regexReplaceAll ":[0-9]+$" (urlParse $n.origin).host "" | lower -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{- define "tabularia.notebooksOrigin" -}}
{{- $n := .Values.scripts.notebooks | default dict -}}
{{- if .Values.scripts.enabled -}}
{{- if $n.origin -}}
{{- $n.origin | trimSuffix "/" -}}
{{- else if $n.host -}}
{{- printf "%s://%s" (ternary "https" "http" (not (empty .Values.ingress.tls))) ($n.host | lower) -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{- define "tabularia.containersNamespace" -}}
{{- .Values.containers.namespace | default (printf "%s-containers" .Release.Namespace) -}}
{{- end -}}

{{- define "tabularia.containerTrialsNamespace" -}}
{{- .Values.containers.trialNamespace | default (printf "%s-containers-dev" .Release.Namespace) -}}
{{- end -}}

{{- define "tabularia.containersEnv" -}}
- name: CONTAINERS__NAMESPACE
  value: {{ include "tabularia.containersNamespace" . | quote }}
- name: CONTAINERS__TRIAL_NAMESPACE
  value: {{ include "tabularia.containerTrialsNamespace" . | quote }}
- name: CONTAINERS__MAX_CPU
  value: {{ .Values.containers.limits.cpu | quote }}
- name: CONTAINERS__MAX_MEMORY
  value: {{ .Values.containers.limits.memory | quote }}
- name: CONTAINERS__MAX_TIMEOUT_SECONDS
  value: {{ .Values.containers.limits.timeoutSeconds | quote }}
{{- end -}}

{{- define "tabularia.scriptsEnv" -}}
{{- $s := .Values.scripts -}}
- name: SCRIPTS__ENABLED
  value: "true"
- name: SCRIPTS__NAMESPACE
  value: {{ include "tabularia.scriptsNamespace" . | quote }}
- name: SCRIPTS__BUILD_NAMESPACE
  value: {{ include "tabularia.scriptBuildsNamespace" . | quote }}
- name: SCRIPTS__TRIAL_NAMESPACE
  value: {{ include "tabularia.scriptTrialsNamespace" . | quote }}
- name: SCRIPTS__REGISTRY
  value: {{ required "scripts.registry.repository is required with scripts.enabled" $s.registry.repository | quote }}
- name: SCRIPTS__REGISTRY_INSECURE
  value: {{ $s.registry.insecure | quote }}
- name: SCRIPTS__REGISTRY_PUSH_SECRET
  value: {{ $s.registry.pushSecret | quote }}
- name: SCRIPTS__REGISTRY_PULL_SECRET
  value: {{ $s.registry.pullSecret | quote }}
{{- if $s.registry.caCert }}
- name: SCRIPTS__REGISTRY_CA_CONFIGMAP
  value: {{ printf "%s-registry-ca" (include "tabularia.fullname" .) | quote }}
{{- end }}
- name: SCRIPTS__BUILDER_IMAGE
  value: {{ $s.builderImage | quote }}
{{- with $s.baseImages }}
- name: SCRIPTS__BASE_IMAGES
  value: {{ toJson . | quote }}
{{- end }}
- name: SCRIPTS__PYPI_INDEX_URL
  value: {{ $s.pypiIndexUrl | quote }}
{{- with $s.cranUrl }}
- name: SCRIPTS__CRAN_URL
  value: {{ . | quote }}
{{- end }}
{{- $n := $s.notebooks | default dict }}
# the marimo notebooks' pods (templates/notebooks-networkpolicy.yaml): they call the
# gateway's Service to read datasources
- name: NOTEBOOKS__GATEWAY_URL
  value: {{ printf "http://%s-gateway.%s.svc:%v" (include "tabularia.fullname" .) .Release.Namespace .Values.service.gatewayPort | quote }}
- name: NOTEBOOKS__IDLE_MINUTES
  value: {{ $n.idleMinutes | default 15 | quote }}
- name: NOTEBOOKS__MAX_LIFETIME_HOURS
  value: {{ $n.maxLifetimeHours | default 12 | quote }}
- name: NOTEBOOKS__MAX_LIVE
  value: {{ $n.maxLive | default 20 | quote }}
- name: NOTEBOOKS__MAX_VISITORS_PER_APP
  value: {{ $n.maxVisitorsPerApp | default 10 | quote }}
- name: NOTEBOOKS__MAX_VISITORS_CEILING
  value: {{ $n.maxVisitorsCeiling | default 50 | quote }}
- name: NOTEBOOKS__START_TIMEOUT_SECONDS
  value: {{ $n.startTimeoutSeconds | default 300 | quote }}
- name: NOTEBOOKS__POD_IP_CHECK
  value: {{ ne $n.podIpCheck false | quote }}
# the notebooks' own address, where their apps and editors are served: without one they
# do not open, unless allowSameOrigin (one machine only)
{{- with (include "tabularia.notebooksOrigin" .) }}
- name: NOTEBOOKS__ORIGIN
  value: {{ . | quote }}
{{- end }}
- name: NOTEBOOKS__ALLOW_SAME_ORIGIN
  value: {{ $n.allowSameOrigin | default false | quote }}
{{- if include "tabularia.egressProxyOn" . }}
{{ include "tabularia.egressProxyEnv" . }}
{{- end }}
{{- end -}}

{{/* The namespace of the data APIs' pods: dataApi.namespace, or the scripts' one. */}}
{{- define "tabularia.dataApiNamespace" -}}
{{- .Values.dataApi.namespace | default (include "tabularia.scriptsNamespace" .) -}}
{{- end -}}

{{/*
How the orchestrator runs the data APIs' pods (internal/dataapis/cluster.go): their image, the
gateway's address they ask for their manifest, the Ingress of each, and their NetworkPolicy:
in, the ingress controller only; out, the gateway's pods and the object storage (DNS the
gateway adds). The storage's namespace is read from its endpoint when it is a Service of this
cluster (minio.deps.svc → deps; a bare name: the release's own namespace); otherwise
dataApi.networkPolicy.storageCIDRs, or any public address, on the storage's port.
*/}}
{{/*
The egress every pod the orchestrator runs needs (the data APIs', the consumers' of a stream):
the gateway's pods, and the object storage. The storage's namespace is read from its endpoint
when it is a Service of this cluster (minio.deps.svc → deps; a bare name: the release's own
namespace); otherwise dataApi.networkPolicy.storageCIDRs, or any public address, on the
storage's port. A JSON list of NetworkPolicyEgressRule.
*/}}
{{- define "tabularia.podsBaseEgress" -}}
{{- $np := .Values.dataApi.networkPolicy | default dict -}}
{{- $gateway := dict "to" (list (dict
      "namespaceSelector" (dict "matchLabels" (dict "kubernetes.io/metadata.name" .Release.Namespace))
      "podSelector" (dict "matchLabels" (dict "app.kubernetes.io/name" (include "tabularia.name" .) "app.kubernetes.io/instance" .Release.Name "app.kubernetes.io/component" "gateway"))))
    "ports" (list (dict "protocol" "TCP" "port" 8000)) -}}
{{- $endpoint := urlParse (.Values.externalServices.storage.endpoint | default "") -}}
{{- $hostport := splitList ":" ($endpoint.host | default "") -}}
{{- $storageHost := first $hostport | default "" -}}
{{- $storagePort := 443 -}}
{{- if eq $endpoint.scheme "http" }}{{ $storagePort = 80 }}{{ end -}}
{{- if eq (len $hostport) 2 }}{{ $storagePort = atoi (index $hostport 1) }}{{ end -}}
{{- $labels := splitList "." $storageHost -}}
{{- $to := list -}}
{{- if and (ge (len $labels) 3) (eq (index $labels 2) "svc") -}}
{{- $to = list (dict "namespaceSelector" (dict "matchLabels" (dict "kubernetes.io/metadata.name" (index $labels 1)))) -}}
{{- else if and (eq (len $labels) 1) $storageHost -}}
{{- $to = list (dict "namespaceSelector" (dict "matchLabels" (dict "kubernetes.io/metadata.name" .Release.Namespace))) -}}
{{- else if $np.storageCIDRs -}}
{{- range $np.storageCIDRs }}{{ $to = append $to (dict "ipBlock" (dict "cidr" .)) }}{{ end -}}
{{- else -}}
{{- $to = list (dict "ipBlock" (dict "cidr" "0.0.0.0/0" "except" (list "10.0.0.0/8" "172.16.0.0/12" "192.168.0.0/16" "100.64.0.0/10" "169.254.0.0/16"))) -}}
{{- end -}}
{{- $storage := dict "to" $to "ports" (list (dict "protocol" "TCP" "port" $storagePort)) -}}
{{- toJson (list $gateway $storage) -}}
{{- end -}}

{{- define "tabularia.dataApiEnv" -}}
{{- $d := .Values.dataApi -}}
{{- $np := $d.networkPolicy | default dict -}}
{{- $ing := $d.ingress | default dict -}}
{{- $secrets := list -}}
{{- range .Values.image.pullSecrets }}{{ $secrets = append $secrets .name }}{{ end -}}
{{- $firstHost := "" -}}
{{- with .Values.ingress.hosts }}{{ $firstHost = (first .).host | default "" }}{{ end -}}
{{- $egress := concat (include "tabularia.podsBaseEgress" . | fromJsonArray) ($np.extraEgress | default list) -}}
{{- $ctl := $np.ingressController | default dict -}}
{{- $from := list (dict
      "namespaceSelector" (dict "matchLabels" (dict "kubernetes.io/metadata.name" ($ctl.namespace | default "ingress-nginx")))
      "podSelector" (dict "matchLabels" ($ctl.podLabels | default (dict "app.kubernetes.io/name" "ingress-nginx")))) -}}
- name: DATA_API__NAMESPACE
  value: {{ include "tabularia.dataApiNamespace" . | quote }}
- name: DATA_API__IMAGE
  value: {{ include "tabularia.image" (dict "root" . "component" "dataApi") | quote }}
- name: DATA_API__IMAGE_PULL_POLICY
  value: {{ .Values.image.pullPolicy | quote }}
- name: DATA_API__IMAGE_PULL_SECRETS
  value: {{ join "," $secrets | quote }}
- name: DATA_API__GATEWAY_URL
  value: {{ printf "http://%s-gateway.%s.svc:%v" (include "tabularia.fullname" .) .Release.Namespace .Values.service.gatewayPort | quote }}
- name: DATA_API__FORWARDED_ALLOW_IPS
  value: {{ $d.trustedProxies | default .Values.gateway.trustedProxies | quote }}
- name: DATA_API__MAX_DISK
  value: {{ $d.maxDisk | default "20Gi" | quote }}
- name: DATA_API__INGRESS_CLASS
  value: {{ $ing.className | default .Values.ingress.className | default "" | quote }}
# the host the data APIs are published on: their own (dataApi.publicHost), or the interface's
- name: DATA_API__INGRESS_HOST
  value: {{ include "tabularia.dataApiHost" . | default $ing.host | default $firstHost | quote }}
- name: DATA_API__INGRESS_TLS_SECRET
  value: {{ include "tabularia.dataApiTLSSecret" . | quote }}
- name: DATA_API__PUBLIC_BASE_URL
  value: {{ include "tabularia.dataApiPublicBaseUrl" . | quote }}
- name: DATA_API__INGRESS_ANNOTATIONS
  value: {{ toJson ($ing.annotations | default dict) | quote }}
- name: DATA_API__NETWORK_POLICY
  value: {{ ne $np.enabled false | quote }}
- name: DATA_API__NETWORK_POLICY_INGRESS_FROM
  value: {{ toJson $from | quote }}
- name: DATA_API__NETWORK_POLICY_EGRESS
  value: {{ toJson $egress | quote }}
{{- end -}}

{{/* The namespace of the consumers' pods: streams.namespace, or the scripts' one. */}}
{{- define "tabularia.streamNamespace" -}}
{{- .Values.streams.namespace | default (include "tabularia.scriptsNamespace" .) -}}
{{- end -}}

{{/*
How the orchestrator runs the pods of the consumers of a stream (internal/streams/cluster.go):
their image, the gateway's address they read their configuration from and commit to, and their
NetworkPolicy: nothing in; out, the gateway's pods, the object storage and the brokers
(streams.networkPolicy.brokerEgress), DNS the gateway adds. STREAM__IMAGE is what switches
them on: the chart sets these only with streams.enabled.
*/}}
{{- define "tabularia.streamEnv" -}}
{{- $np := .Values.streams.networkPolicy | default dict -}}
{{- $secrets := list -}}
{{- range .Values.image.pullSecrets }}{{ $secrets = append $secrets .name }}{{ end -}}
{{- $egress := concat (include "tabularia.podsBaseEgress" . | fromJsonArray) ($np.brokerEgress | default list) ($np.extraEgress | default list) -}}
- name: STREAM__NAMESPACE
  value: {{ include "tabularia.streamNamespace" . | quote }}
- name: STREAM__IMAGE
  value: {{ include "tabularia.image" (dict "root" . "component" "stream") | quote }}
- name: STREAM__IMAGE_PULL_POLICY
  value: {{ .Values.image.pullPolicy | quote }}
- name: STREAM__IMAGE_PULL_SECRETS
  value: {{ join "," $secrets | quote }}
- name: STREAM__GATEWAY_URL
  value: {{ printf "http://%s-gateway.%s.svc:%v" (include "tabularia.fullname" .) .Release.Namespace .Values.service.gatewayPort | quote }}
- name: STREAM__NETWORK_POLICY
  value: {{ ne $np.enabled false | quote }}
- name: STREAM__NETWORK_POLICY_EGRESS
  value: {{ toJson $egress | quote }}
{{- end -}}

{{/*
The subjects of the Roles that let Tabularia talk to the Kubernetes API: the
gateway's account and the orchestrator's (scaling-rbac.yaml).
*/}}
{{- define "tabularia.kubeApiSubjects" -}}
- kind: ServiceAccount
  name: {{ include "tabularia.fullname" . }}-scaler
  namespace: {{ .Release.Namespace }}
- kind: ServiceAccount
  name: {{ include "tabularia.fullname" . }}-orchestrator
  namespace: {{ .Release.Namespace }}
{{- end }}

{{/*
Whether an address range given to a network policy holds the cloud metadata address,
which must then be cut out of it: "true", or nothing. The cut is valid only inside a
wider range (the API refuses an `except` that is not), so a range beside it, such as a
node-local DNS cache on 169.254.20.10/32, is left whole; the metadata address listed
alone is refused. IPv6: the ranges that hold fd00:ec2::254.
*/}}
{{- define "tabularia.coversMetadata" -}}
{{- if contains ":" . -}}
{{- if has . (list "::/0" "fc00::/7" "fd00::/8") }}true{{ end -}}
{{- else -}}
{{- $parts := splitList "/" . -}}
{{- $p := 32 -}}
{{- if eq (len $parts) 2 }}{{ $p = atoi (index $parts 1) }}{{ end -}}
{{- $o := splitList "." (index $parts 0) -}}
{{- if ne (len $o) 4 }}{{ fail (printf "%s is not an IPv4 address range" .) }}{{ end -}}
{{- $a := atoi (index $o 0) }}{{ $b := atoi (index $o 1) }}{{ $c := atoi (index $o 2) }}{{ $d := atoi (index $o 3) -}}
{{- $pow := list 1 2 4 8 16 32 64 128 256 512 1024 2048 4096 8192 16384 32768 65536 -}}
{{- if ge $p 32 -}}
{{- if and (eq $a 169) (eq $b 254) (eq $c 169) (eq $d 254) }}{{ fail "a network policy range must not be the cloud metadata address 169.254.169.254" }}{{ end -}}
{{- else if lt $p 16 -}}
{{- $s := index $pow (sub 16 $p) -}}
{{- if eq (div (add (mul $a 256) $b) $s) (div 43518 $s) }}true{{ end -}}
{{- else if le $p 24 -}}
{{- $s := index $pow (sub 24 $p) -}}
{{- if and (eq $a 169) (eq $b 254) (eq (div $c $s) (div 169 $s)) }}true{{ end -}}
{{- else -}}
{{- $s := index $pow (sub 32 $p) -}}
{{- if and (eq $a 169) (eq $b 254) (eq $c 169) (eq (div $d $s) (div 254 $s)) }}true{{ end -}}
{{- end -}}
{{- end -}}
{{- end }}


{{/*
The ConfigMap holding the certificate authority the gateway trusts for the OIDC provider,
"name|key", or nothing: the chart's own (oidc.caCert) or one that exists (oidc.caConfigMap).
*/}}
{{- define "tabularia.oidcCa" -}}
{{- if .Values.oidc.enabled -}}
{{- $own := .Values.oidc.caCert -}}
{{- $existing := (.Values.oidc.caConfigMap | default dict) -}}
{{- if and $own $existing.name -}}
{{- fail "oidc.caCert and oidc.caConfigMap.name: set one of them, not both" -}}
{{- else if $own -}}
{{ include "tabularia.fullname" . }}-oidc-ca|ca.crt
{{- else if $existing.name -}}
{{ $existing.name }}|{{ $existing.key | default "ca.crt" }}
{{- end -}}
{{- end -}}
{{- end -}}

{{/*
A bound of a workers' autoscaler (an HPA's minReplicas or maxReplicas, a ScaledObject's
minReplicaCount or maxReplicaCount). With adminScaling, Administration → Workers sets them
on the cluster, as a field manager of its own: Helm 4 applies server side and stopped the
whole upgrade on such a field holding another value (a conflict). The live value is
rendered instead while another manager holds the field: the same value is no conflict,
and it is the one the panel would put back anyway.
Args (a dict): root, apiVersion, kind, name, field, value (the chart's)
*/}}
{{- define "tabularia.panelBound" -}}
{{- $v := .value -}}
{{- if .root.Values.adminScaling.enabled -}}
{{- $live := lookup .apiVersion .kind .root.Release.Namespace .name -}}
{{- if $live -}}
{{- range ($live.metadata.managedFields | default list) -}}
{{- if and (ne .manager "helm") (hasKey (dig "fieldsV1" "f:spec" (dict) .) (printf "f:%s" $.field)) -}}
{{- $v = index $live.spec $.field -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- $v -}}
{{- end -}}

{{/*
The data APIs' host of their own (dataApi.publicHost), lower case; empty when off.
*/}}
{{- define "tabularia.dataApiHost" -}}
{{- $d := .Values.dataApi | default dict -}}
{{- $d.publicHost | default "" | lower -}}
{{- end -}}

{{/*
The certificate of the data APIs' host of their own: dataApi.tlsSecretName, or
<release>-data-api-tls when the interface has TLS (ingress.tls); empty without a host of their
own, or without TLS.
*/}}
{{- define "tabularia.dataApiTLSSecret" -}}
{{- $d := .Values.dataApi | default dict -}}
{{- if include "tabularia.dataApiHost" . -}}
{{- if $d.tlsSecretName -}}{{ $d.tlsSecretName }}
{{- else if .Values.ingress.tls | default list -}}{{ include "tabularia.fullname" . }}-data-api-tls
{{- end -}}
{{- end -}}
{{- end -}}

{{/*
DATA_API__PUBLIC_BASE_URL: dataApi.publicBaseUrl when given, otherwise the host of their own
with https when it has a certificate (http without), empty without a host of their own.
*/}}
{{- define "tabularia.dataApiPublicBaseUrl" -}}
{{- $d := .Values.dataApi | default dict -}}
{{- $host := include "tabularia.dataApiHost" . -}}
{{- if $d.publicBaseUrl -}}
{{- $d.publicBaseUrl | trimSuffix "/" -}}
{{- else if $host -}}
{{- if include "tabularia.dataApiTLSSecret" . -}}https://{{ $host }}{{- else -}}http://{{ $host }}{{- end -}}
{{- end -}}
{{- end -}}

{{/*
The share links' host of their own (share.publicHost), lower case; empty when off.
*/}}
{{- define "tabularia.shareHost" -}}
{{- $s := .Values.share | default dict -}}
{{- $s.publicHost | default "" | lower -}}
{{- end -}}

{{/*
SHARE__PUBLIC_BASE_URL: share.publicBaseUrl when given, otherwise the public host with https
when the Ingress has TLS (http without), empty when there is no public host.
*/}}
{{- define "tabularia.sharePublicBaseUrl" -}}
{{- $s := .Values.share | default dict -}}
{{- $host := include "tabularia.shareHost" . -}}
{{- if $s.publicBaseUrl -}}
{{- $s.publicBaseUrl | trimSuffix "/" -}}
{{- else if $host -}}
{{- if or (.Values.ingress.tls | default list) $s.tlsSecretName -}}https://{{ $host }}{{- else -}}http://{{ $host }}{{- end -}}
{{- end -}}
{{- end -}}

{{/*
The egress proxy of the scripts without internet access (templates/egress-proxy.yaml):
whether it runs, its transparent ports (listened on → the storage's port), the ports its
pods take connections on, and what the gateway hands the pods.
*/}}
{{- define "tabularia.egressProxyOn" -}}
{{- if and .Values.scripts.enabled (.Values.scripts.noInternet.proxy | default dict).enabled -}}true{{- end -}}
{{- end -}}

{{- define "tabularia.egressTransparent" -}}
{{- $out := list -}}
{{- range $i, $port := .Values.scripts.noInternet.proxy.ports -}}
{{- $out = append $out (printf "%d=%d" (add 20000 $i) (int $port)) -}}
{{- end -}}
{{- join "," $out -}}
{{- end -}}

{{- define "tabularia.egressPorts" -}}
- protocol: TCP
  port: 3128
{{- range $i, $port := .Values.scripts.noInternet.proxy.ports }}
- protocol: TCP
  port: {{ add 20000 $i }}
{{- end }}
{{- end -}}

{{- define "tabularia.egressProxyEnv" -}}
{{- $p := .Values.scripts.noInternet.proxy -}}
# the egress proxy (templates/egress-proxy.yaml): the way to the storage of the scripts and
# notebooks without internet access
- name: SCRIPTS__EGRESS_PROXY
  value: {{ printf "http://%s-egress-proxy.%s.svc:3128" (include "tabularia.fullname" .) .Release.Namespace | quote }}
- name: SCRIPTS__EGRESS_PORTS
  value: {{ join "," $p.ports | quote }}
{{- with $p.noProxy }}
- name: SCRIPTS__EGRESS_NO_PROXY
  value: {{ join "," . | quote }}
{{- end }}
{{- end -}}


{{/*
What the metrics store collects (templates/monitoring.yaml). The targets are the Services
and not the pods, so that a new pod does not start new series; every replica behind one
reports the same figures.
*/}}
{{- define "tabularia.scrapeConfig" -}}
{{- $interval := toString .Values.monitoring.scrapeInterval -}}
{{- /* the page looks back 90 seconds for the last measure: a longer interval would leave holes */ -}}
{{- if not (regexMatch `^([1-9]|[1-5][0-9]|60)s$|^1m$` $interval) -}}
{{- fail (printf "monitoring.scrapeInterval must be a whole number of seconds, one minute at most (30s, 1m), not %q" $interval) -}}
{{- end -}}
{{- /* the orchestrator answers within 8 seconds; a timeout may not pass the interval */ -}}
{{- $timeout := "10s" -}}
{{- if and (hasSuffix "s" $interval) (lt (trimSuffix "s" $interval | atoi) 10) -}}
{{- $timeout = $interval -}}
{{- end -}}
global:
  scrape_interval: {{ $interval }}
  scrape_timeout: {{ $timeout }}
scrape_configs:
  # memory, CPU and pods, the queue, the runs
  - job_name: tabularia-orchestrator
    metrics_path: /metrics
    static_configs:
      - targets: ["{{ include "tabularia.fullname" . }}-metrics:9464"]
  # previews, cache, storage
  - job_name: tabularia-engine
    metrics_path: /metrics
    static_configs:
      - targets: ["{{ include "tabularia.fullname" . }}-engine:{{ .Values.service.gatewayPort }}"]
{{- end -}}
