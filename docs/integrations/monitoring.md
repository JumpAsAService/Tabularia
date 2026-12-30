# Monitoring

**Administration → Monitoring** shows how the installation is doing, now and over the last
30 days: memory, processor, jobs, run durations, previews and storage. It is a page of
Tabularia: on Kubernetes one setting turns it on (memory and processor also need
metrics-server). What it measures is published as Prometheus metrics for the monitoring you
already run, every service
answers a health check, and the **Administration** menu has the other pages an operator
watches: run and preview timings under **Performance**, the live **Queue**, the **Workers**
and, on Kubernetes, the **Cluster**.

## At a glance

| What | Where | Who |
|---|---|---|
| Memory, processor, jobs, runs, previews, storage over time | **Administration → Monitoring** | administrators and observers |
| Prometheus metrics | `GET /metrics` on the engine API (port 8000) and on the orchestrator's metrics port (9464) | no sign-in; kept off the public network (below) |
| Health checks | gateway `GET /health`, engine `GET /healthcheck/`, frontend `GET /login` | probes, load balancers |
| Run, preview and warehouse timings | **Administration → Performance** | administrators and observers |
| Jobs running and waiting | **Administration → Queue** | read: administrators and observers; **«Stop»**: administrators |
| Processes per worker | **Administration → Workers** | read: administrators and observers; change: administrators |
| Pods, CPU, memory, warning events | **Administration → Cluster** (Kubernetes only) | administrators and observers |
| Host RAM | the badge in the top bar | everyone signed in; only when a node-exporter is configured |
| Application logs | standard output of every container | your log collector |
| Audit log | **Audit**, and forwarded to a SIEM | see [Audit log to Splunk](../siem-splunk.md) |

## The Monitoring page

On top, four numbers: memory and processor in use, each with a bar against what there is,
the jobs running and waiting, and the runs of the period that failed. Under them,
one chart each, all over the same period and read with one crosshair:

| Chart | What it shows |
|---|---|
| Memory | Memory by service, stacked: the runs (workers and users' code), the previews, ClickHouse, the data services (PostgreSQL, Valkey or Redis, MinIO or another storage) and the rest, with the line of what there is |
| Processor | CPU in use, as a share of what there is, or in cores when that is not known |
| Jobs | Jobs running and waiting, as the Queue page counts them |
| Run durations | Median and 95th percentile of the successful runs, by when they finished (compactions are left out) |
| Previews | 95th percentile of the preview durations, by engine |
| Storage | Size of `datasets`, `cache`, `raw` and `out` in the bucket |

The period is the last hour, 24 hours, 7 days or 30 days. The page reads again every
15 seconds for the last hour and every minute for the other periods, never while its tab
is hidden; it can be paused, and says how long ago it was read.

The line of what there is comes from the machine (Docker Compose, or a cluster where every
pod is on one node) or, on several nodes, from the sum of the containers' limits, only when
every container has one. Otherwise there is no line.

The history is in a Prometheus-compatible store; the runs are read from Tabularia's
database, so they are exact and include those made before the monitoring was turned on.
The browser never talks to the store: the gateway asks it a fixed list of queries. Right
after it is turned on, the charts with no point yet say that the measures are being
collected. When the store does not answer, the page says so, keeps what it had and tries
again.

With no store set, the page says what to do; with only a Grafana set
(`NUXT_PUBLIC_GRAFANA_URL`), it embeds that Grafana.

## Kubernetes

### Turn it on

```bash
helm upgrade tabularia infrastructure/helm/tabularia --namespace tabularia \
  --values my-values.yaml --set monitoring.enabled=true
```

`my-values.yaml` is the values file you installed with. Write `monitoring: { enabled: true }`
in it too, or the next upgrade without `--set` turns it off again.

It is off by default because it needs a volume, and an upgrade must not ask for one by
itself. It installs one store, [VictoriaMetrics](https://victoriametrics.com/), as one pod
with one volume. It asks for 25m of CPU and 128 MiB of memory, is limited to 512 MiB, and
its volume is 2 GiB, of the cluster's default storage class
(`monitoring.storage.storageClassName` names another). It keeps 30 days, has no Ingress,
and only the gateway reaches it. Its image comes from Docker Hub, and `image.registry` does not
apply to it: with a registry of your own, set `monitoring.image.repository`.

Turning `monitoring.enabled` off again removes the store **and its volume**, history
included, as `helm uninstall` does.

The page shows 30 days at most. To keep the history longer, for a Grafana on the same data,
raise the retention and the volume with it (the storage class must allow a volume to grow):

```yaml
monitoring:
  enabled: true
  retention: 90d
  storage:
    size: 6Gi
```

### Memory and processor need metrics-server

The memory and the CPU of the pods come from
[metrics-server](https://github.com/kubernetes-sigs/metrics-server), which managed clusters
usually have already (`kubectl top pods` answers when it is there). Without it the two
numbers on top and the Memory and Processor charts stay empty; jobs, runs, previews and
storage are shown all the same. The same happens with `clusterView.enabled: false`, since
Tabularia then reads no pods.

PostgreSQL, Valkey, the storage or a ClickHouse in a namespace next to Tabularia's are
counted only if you name it (the namespace must exist; the chart creates there a Role that
reads its pods):

```yaml
monitoring:
  extraNamespaces: [tabularia-deps]
```

Services outside the cluster are not measured.

### You already run a Prometheus

Give its address, and nothing is installed:

```yaml
monitoring:
  queryUrl: "http://prometheus-server.monitoring:9090"   # without /api/v1/
```

`monitoring.enabled` and `monitoring.queryUrl` together are refused. Your Prometheus must
collect two things, both with `/metrics` as the path:

| What | Where | What it gives the page |
|---|---|---|
| The engine | its Service, port 8000 | previews, cache, storage |
| The orchestrator | its metrics Service, port 9464 (the chart creates it, with or without its own store) | memory, processor, jobs |

[Examples](#examples) has the scrape jobs and the network rule. A Prometheus that asks for a sign-in works with the user and password in
the address (`https://user:password@…`), which is not kept as a secret of the chart: use it
only on networks you trust.

The RAM badge of the top bar is separate: it needs `monitoring.nodeExporterUrl`, your
node-exporter's `/metrics`.

## Docker Compose

The stack in `infrastructure/docker-compose.yml` has everything already, and the page works
with nothing to set:

| Service | Role |
|---|---|
| `victoriametrics` | Prometheus-compatible store and scraper, every 15 seconds, 3 months of retention. No port on the host. |
| `cadvisor` | CPU, memory, disk and network per container: with no Kubernetes to ask, the page's memory and processor come from here. |
| `grafana` | Dashboards on http://localhost:3001, user `GRAFANA_ADMIN_USER` / `GRAFANA_ADMIN_PASSWORD` (`admin` / `admin` by default). |
| `celery-exporter` | Celery task metrics, from the broker. |
| `node-exporter` | The host: CPU, memory, disk, load. Also the source of the RAM badge. |

The scrape targets are in `infrastructure/monitoring/scrape.yml`.

## Grafana, on the same data

Tabularia does not need Grafana and the chart installs none. If you want your own
dashboards, point a Grafana at the same store: your Prometheus, or the chart's store (its
network policy lets in the gateway only, so a Grafana needs a rule of its own). Docker
Compose already has one, with its data source and the dashboard *Tabularia — Overview*
provisioned from `infrastructure/grafana/`. Where `NUXT_PUBLIC_GRAFANA_URL`
(`frontend.publicGrafanaUrl` in the chart) is set, the Monitoring page keeps a link to it
for administrators.

To use that dashboard in another Grafana, import
`infrastructure/grafana/dashboards/dataprep.json` with its uid, `dataprep-overview`, and
give your Prometheus-type data source the uid `victoriametrics` (or replace it in the file).
Its container and Celery panels are written for the names of the Compose stack.

The Compose Grafana lets anonymous visitors view the dashboards: its port is bound to
`127.0.0.1`, and if you open the stack to others, close it or put an authenticating proxy
in front of it. A proxy with forward authentication can ask the gateway's
`GET /auth/observer` (`/api/auth/observer` with the chart's ingress), which answers `204`
to administrators and observers, from the session cookie, and `401` or `403` to everyone
else.

## The metrics

### The orchestrator's

The process that does the background work (`APP__ROLE` `orchestrator` or `all`) publishes
`GET /metrics` on a port of its own, `MONITORING__METRICS_LISTEN` (empty: off; the chart and
Compose set `:9464`), so that the public API never serves it.

| Metric | Labels | Meaning |
|---|---|---|
| `tabularia_memory_bytes` | `namespace`, `component` | Memory of the pods, summed by component |
| `tabularia_cpu_cores` | `namespace`, `component` | CPU of the pods, in cores |
| `tabularia_pods` | `namespace`, `component`, `phase` | Pods by phase |
| `tabularia_pod_restarts` | `namespace`, `component` | Restarts of the containers of the pods there are now |
| `tabularia_capacity_memory_bytes`, `tabularia_capacity_cpu_cores` | `source` | What there is: `machine` or `limits` (above); otherwise absent |
| `tabularia_jobs` | `state` | Jobs `running` and `waiting` |
| `tabularia_workers` | | Workers online |
| `tabularia_runs_last_hour` | `status` | Runs finished in the last hour, for alerts |
| `tabularia_collector_up` | `collector` | 1 when that source (`kubernetes`, `queue`, `runs`) answered at this read |

`component` is the `app.kubernetes.io/component` label for the pods of the release,
`user-code` for those in the namespaces of scripts and containers, and the image's name for
any other pod, so no series is born at every new pod. Several orchestrators report the same
figures: aggregate them with `max`. A source that does not answer leaves its metrics out
and does not stop the others.

### The engine's

The engine API (the `backend` service in Compose, the `engine` Deployment of the chart)
exposes `GET /metrics` in the Prometheus text format. It is one of two paths the engine
serves without the gateway's internal token, together with the health checks: every
other request is refused unless the gateway sent it.

It holds the request metrics of
[prometheus-fastapi-instrumentator](https://github.com/trallnag/prometheus-fastapi-instrumentator)
(`http_requests_total`, `http_request_duration_seconds`, `http_request_size_bytes`,
`http_response_size_bytes`, labelled by handler, method and status), the process metrics
of the Prometheus client, and Tabularia's own:

| Metric | Type | Labels | Meaning |
|---|---|---|---|
| `dataprep_preview_duration_ms` | histogram | `engine`, `outcome` | Duration of the previews, in milliseconds. Buckets from 100 ms to 120 s. `outcome` is `ok`, `superseded` (a newer preview of the same step replaced it) or `error`. |
| `dataprep_preview_phase_ms_total` | counter | `engine`, `phase` | Time the previews spent in each phase: `client`, `stepcache`, `sql`, `query`, `decode`. |
| `dataprep_cache_hits`, `dataprep_cache_misses` | gauge | | Step cache: previews that reused a cached step, and those that did not. Totals that only grow. |
| `dataprep_cache_entries` | gauge | | Steps in the cache now. |
| `dataprep_storage_bytes`, `dataprep_storage_objects` | gauge | `prefix` | Size and number of objects under `raw`, `datasets`, `cache` and `out` in the bucket. |

The `dataprep_*` values are kept in Valkey, not in the process: the previews, the runs
and the workers all count in the same place, and each scrape reads it. Two things follow:
the workers need no metrics endpoint of their own, and **every engine replica reports the
same totals**. Aggregate them with `max`, not `sum` (the examples below do). If Valkey
loses its data, the totals start again from zero.

The storage sizes are measured by the maintenance worker, asked by the scheduler (`beat`) every
`METRICS__STORAGE_STATS_INTERVAL_SECONDS` (60 by default), a listing of the four prefixes.

### Celery workers

The workers expose no HTTP endpoint. They send Celery task events (they
start with `-E`), which a Celery exporter reads from the broker and turns into metrics:
tasks running per worker, task durations, outcomes, queue length. The queues are
`runs` (runs, database imports), `documents` (reports, dashboards as PDF, exports, e-mails
with documents), `preview` (the previews of the editor and the Viewer) and `maintenance`
(the periodic clean-up). `celery`, the queue of the releases up to 1.5, stays empty.

## The other pages

- **Performance** needs no metrics store: it reads the run history (a window of 1 to
  90 days, at most 20,000 runs), the preview counters in Valkey and, when the external
  ClickHouse engine is configured, the heaviest queries of its `query_log`. The *wait*
  column is the time between launch and a worker taking the run: when it grows, the
  workers are not enough.
- **Queue** shows the workers online, the jobs running and the jobs waiting, refreshed
  every 2 seconds. Only the task's name, id, worker and duration are shown, never its
  arguments. **«Stop»** interrupts a job and is written to the audit log.
- **Workers** (a section of **Administration**) shows the processes of each worker and
  changes how many there are, within seconds and without restarts; on Kubernetes, with
  `adminScaling.enabled`, also the number of pods of the run, documents and preview workers
  (the minimum and maximum, with autoscaling on) and the memory of each.
- **Cluster** shows, on Kubernetes, the pods of Tabularia and of its users' code, their
  state and restarts, CPU and memory against their limits (with metrics-server in the
  cluster) and the warning events. On Docker Compose the page says it has nothing to show.
- The **RAM badge** of the top bar reads the host's memory directly from a node-exporter
  (`MONITORING__NODE_EXPORTER_URL`), not from the metrics store: it is the live value.
  With the variable empty the badge is not shown.

![The Queue page: two online workers, two jobs running, none waiting; one worker busy on two Datasource ingest jobs, each with its Stop button](../media/guide/integrations/queue-page.png)

***Queue** while a flow group refreshes two datasources: one worker has both slots busy, the jobs show their id, worker and time, and **Stop**.*

## Health checks

| Service | Request | Answers |
|---|---|---|
| Gateway (both roles: `api` and `orchestrator`) | `GET /health` | `200 {"status": "ok"}` while the process serves. The chart uses it for the startup, readiness and liveness probes. |
| Engine API | `GET /healthcheck/` | `200 {"status": "healthy"}`. The chart's readiness and liveness probes. |
| Engine API | `GET /healthcheck/redis` | `200`, or `503` when Valkey cannot be reached. |
| Frontend | `GET /login` | the sign-in page. `/` redirects, so the probes ask for the page itself. |

The workers and `beat` have no HTTP endpoint: watch them through the Queue page, the
Celery exporter or the state of their pods.

## Logs

Every process writes its log to standard output at the `INFO` level: collect it with
whatever already collects your containers' logs. What a Script or Container node printed,
and the engine's full traceback of a failed run, are kept with the run and shown on the
**Runs** page, then emptied after `ORCHESTRATOR__LOG_RETENTION_DAYS` (30 days by
default; the run itself stays). The audit log is a different thing, kept in the
database and forwarded to a SIEM if you want: [Audit log to Splunk](../siem-splunk.md).

## Examples

### Scrape with your Prometheus

Two jobs for a release named `tabularia` in the namespace `tabularia`:

```yaml
scrape_configs:
  - job_name: tabularia-engine
    static_configs:
      - targets: ["tabularia-engine.tabularia:8000"]
  - job_name: tabularia-orchestrator
    honor_labels: true
    static_configs:
      - targets: ["tabularia-metrics.tabularia:9464"]
```

`honor_labels: true` (`honorLabels: true` in a ServiceMonitor) keeps the `namespace` the
orchestrator publishes, the one of the pods it measured: without it a Prometheus that labels
its targets renames it `exported_namespace`. The page reads both; your own queries and
alerts are simpler with one.

The chart's network policy (`networkPolicy.enabled`, on by default) lets only Tabularia's
own pods reach the engine. A Prometheus in another namespace needs a rule of its own, here
for a namespace called `monitoring`:

```yaml
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: tabularia-engine-metrics
  namespace: tabularia
spec:
  podSelector:
    matchLabels:
      app.kubernetes.io/name: tabularia
      app.kubernetes.io/component: engine
  policyTypes: [Ingress]
  ingress:
    - from:
        - namespaceSelector:
            matchLabels:
              kubernetes.io/metadata.name: monitoring
      ports:
        - protocol: TCP
          port: 8000
```

The rule opens the engine's port, not only `/metrics`; the engine still refuses every other
path without the gateway's internal token. The orchestrator's metrics port needs no rule of
the chart's: add one only if your cluster denies incoming traffic by default.

### Queries and alerts

Preview p95 by engine, in milliseconds (`max` because every engine replica reports the
same totals):

```promql
histogram_quantile(0.95,
  max by (le, engine) (rate(dataprep_preview_duration_ms_bucket{outcome="ok"}[5m])))
```

Failed previews per minute, and the bucket's size by prefix:

```promql
max(rate(dataprep_preview_duration_ms_count{outcome="error"}[5m])) * 60
max by (prefix) (dataprep_storage_bytes)
```

Alerting rules. The store the chart installs evaluates none: they are for your Prometheus.

```yaml
groups:
  - name: tabularia
    rules:
      - alert: TabulariaEngineDown
        expr: up{job="tabularia-engine"} == 0
        for: 2m
        annotations:
          summary: "The Tabularia engine API is not answering its /metrics"
      - alert: TabulariaOrchestratorDown
        expr: absent(tabularia_collector_up)
        for: 5m
        annotations:
          summary: "No metrics from the Tabularia orchestrator"
      - alert: TabulariaNoWorkers
        expr: max(tabularia_workers) == 0
        for: 5m
        annotations:
          summary: "No Tabularia worker is online"
      - alert: TabulariaJobsWaiting
        expr: max(tabularia_jobs{state="waiting"}) > 0
        for: 30m
        annotations:
          summary: "Tabularia jobs have been waiting for half an hour"
      - alert: TabulariaFailedRuns
        expr: max(tabularia_runs_last_hour{status="FAILURE"}) > 0
        annotations:
          summary: "A Tabularia run failed in the last hour"
      - alert: TabulariaSlowPreviews
        expr: |
          histogram_quantile(0.95,
            max by (le, engine) (rate(dataprep_preview_duration_ms_bucket{outcome="ok"}[10m]))) > 10000
        for: 15m
        annotations:
          summary: "Tabularia previews take more than 10 s at the p95"
```

### Check the services by hand

From a container of the Compose network (on Kubernetes, the same paths on the release's
gateway and engine Services):

```bash
curl -s http://gateway:8000/health          # {"status":"ok"}
curl -s http://backend:8000/healthcheck/    # {"status":"healthy"}
curl -s http://backend:8000/metrics | grep '^dataprep_storage_bytes'
curl -s http://gateway:9464/metrics | grep '^tabularia_jobs'
```

## Permissions

- The Monitoring, Performance, Queue and Cluster pages, and the Workers section, are shown
  to administrators and observers only, and the gateway refuses their data to everyone
  else. Observers read; stopping a job, changing the workers and the **«Open Grafana»** link
  are for administrators.
- Both `/metrics` and the health checks ask for no sign-in. Neither the engine nor the
  orchestrator's metrics port is published: in Compose they have no port on the host, on
  Kubernetes their Services are `ClusterIP`. Keep it that way: the metrics name the engines,
  the request paths, the components and the size of the bucket.
- The store asks for no sign-in either. The chart lets only the gateway reach it.
- On Kubernetes the orchestrator reads the pods with read-only rights, those of the
  **Cluster** page.
- The RAM badge needs only a signed-in user: it is a health indicator, not data.

## Limits

- No alerts, logs, zoom or export on the page, and no history of a single pod (the
  **Cluster** page has the pods as they are now). Alerts are for your Prometheus.
- The periods are fixed: the page goes back 30 days at most, even when the store keeps more.
- The page does not tell installations apart: a Prometheus that collects more than one
  Tabularia mixes their figures.
- The chart's store is one pod with one volume: while it restarts, nothing is collected and
  the page says that the store does not answer.
- The store keeps by time, not by size: if you raise the retention, raise the volume.
- The gateway publishes no request metrics of its own; its health is `/health`, and what it
  does is in the run history (Performance) and the audit log.
- The chart ships no `ServiceMonitor` or `PodMonitor`.
- `dataprep_cache_hits` and `dataprep_cache_misses` only grow but are exposed as gauges:
  `rate()` works on them; a Valkey that loses its data resets them.
- The preview counters behind Performance and `dataprep_preview_*` live in Valkey: they
  cover every worker of the installation, and start again from zero if Valkey loses its
  data. The history over time is what the store has kept.

## Related

- [Integrations](README.md)
- [Configuration reference](../configuration.md#compose-and-helm-only): `MONITORING__*`,
  `METRICS__STORAGE_STATS_INTERVAL_SECONDS`, `NUXT_PUBLIC_GRAFANA_URL`
- [Kubernetes and Helm](../deploy/kubernetes.md)
- [Settings from the panel](../engine-settings.md)
- [Audit log to Splunk](../siem-splunk.md)
