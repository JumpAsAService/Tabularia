# Spec: the Monitoring page, native (`monitoring`)

Status: **decided by the owner on 2026-12-27** (a prototype was approved on video). No migration.

## Objective

**Administration → Monitoring** shows how the installation is doing, now and over the last 30
days, on Kubernetes too and with nothing to set up elsewhere: memory, processor, jobs, run
durations, previews, storage. It is a page of Tabularia, not a dashboard of another product.

## Decisions

| Topic | Decision |
|---|---|
| Where the history is | A Prometheus-compatible store. The chart can install one, **VictoriaMetrics** (one pod, one volume); whoever already runs a Prometheus gives its address and nothing is installed |
| Default | Off in the chart (`monitoring.enabled: false`): it needs a volume, and an upgrade must not ask for one by itself |
| Who measures | The **orchestrator** publishes the pods' memory and CPU (from metrics-server, with the rights of the Cluster page) and the queue; the **engine** already publishes previews, cache and storage |
| The runs | Read from Postgres, which has their history already: exact, and from before the monitoring was turned on |
| The browser | Never talks to the store. The gateway asks a **fixed** list of queries: no query comes from the page |
| Who sees it | Administrators and observers |
| Kept for | 30 days, 2 GiB; both are values of the chart |
| Grafana | Not installed. Whoever wants one points it at the same store; the page keeps the link when `NUXT_PUBLIC_GRAFANA_URL` is set |
| Later | Alerts by e-mail, logs |

## What the orchestrator publishes

`GET /metrics` (Prometheus text) on a **listener of its own**, `MONITORING__METRICS_LISTEN`
(empty: off; the chart and Compose set `:9464`), only in a process that does the background work
(`APP__ROLE` `orchestrator` or `all`). A port apart, so that the public API never serves it.

| Metric | Labels | Meaning |
|---|---|---|
| `tabularia_memory_bytes` | `namespace`, `component` | Memory of the pods, summed by component |
| `tabularia_cpu_cores` | `namespace`, `component` | CPU of the pods, in cores |
| `tabularia_pods` | `namespace`, `component`, `phase` | Pods by phase |
| `tabularia_pod_restarts` | `namespace`, `component` | Restarts of the containers of the pods there are now |
| `tabularia_capacity_memory_bytes`, `tabularia_capacity_cpu_cores` | `source` | What there is: `machine` (not on Kubernetes, or every pod on one node: that machine's), or `limits` (several nodes: the sum of the containers' limits, only when every container has one). Otherwise absent |
| `tabularia_jobs` | `state` | Jobs `running` and `waiting`, as the Queue page counts them |
| `tabularia_workers` | | Workers online |
| `tabularia_runs_last_hour` | `status` | Runs finished in the last hour, for whoever wants an alert |
| `tabularia_collector_up` | `collector` | 1 when that source (`kubernetes`, `queue`, `runs`) answered at this read |

`component` never comes from a name that changes at every pod (the series would grow without
end): the label `app.kubernetes.io/component` for the pods of the release; `user-code` in the
namespaces of scripts and containers; the image's name without registry and tag for any other pod.
Several orchestrators report the same figures: aggregate them with `max`.

A source that does not answer leaves its metrics out, never stops the others, and never makes the
read longer than 8 seconds.

The namespaces are the Cluster page's plus `MONITORING__EXTRA_NAMESPACES` (comma-separated), for
a database, a storage or a ClickHouse installed in a namespace next to Tabularia's.

## What the page asks

`GET /admin/monitoring?minutes=60` (observer; `minutes` one of 60, 1440, 10080, 43200, default 60):

```json
{
  "status": "ok",
  "minutes": 60,
  "now": "2026-12-27T21:00:00Z",
  "stats": {
    "memory_bytes": 4831838208, "memory_capacity_bytes": 16500000000,
    "cpu_cores": 1.4, "cpu_capacity_cores": 8, "capacity": "machine",
    "running": 2, "waiting": 0, "runs": 38, "failed": 1
  },
  "charts": {
    "memory":   {"start": 1798398000000, "step": 30000, "series": [{"name": "runs", "values": [1.0, null]}]},
    "cpu":      {"start": 0, "step": 30000, "series": [{"name": "cpu", "values": []}]},
    "jobs":     {"start": 0, "step": 30000, "series": [{"name": "running", "values": []}, {"name": "waiting", "values": []}]},
    "runs":     {"start": 0, "step": 120000, "series": [{"name": "median", "values": []}, {"name": "p95", "values": []}]},
    "previews": {"start": 0, "step": 30000, "series": [{"name": "duckdb", "values": []}]},
    "storage":  {"start": 0, "step": 30000, "series": [{"name": "datasets", "values": []}]}
  }
}
```

- `status`: `off` (no store set: `stats` and `charts` are left out), `ok`, `unreachable` (the store
  did not answer: 200 all the same, with the figures that come from Postgres and the others null
  or empty).
- `start` is the first point in epoch milliseconds, `step` the distance in milliseconds, `values`
  one value per point, `null` where nothing was measured. All the charts have 121 points
  (the runs 31), and end at the same moment.
- Units: bytes, cores, jobs, seconds (`runs` and `previews`).
- Series, in this order, one absent when it was never measured. `memory`: `runs` (`worker`,
  `user-code`), `previews` (`preview-worker`), `clickhouse`, `data` (Postgres, Valkey or Redis,
  MinIO or another storage), `other`. `storage`: `datasets`, `cache`, `raw`, `out`. `previews`: the
  engines by name.
- `memory_bytes`, `cpu_cores`, `running` and `waiting` are the last measured values, **whatever the
  period**; `runs` and `failed` count the period. A figure not known is `null`.
- The runs are those of the Performance page (not the compactions), by when they finished.
- One answer per period is shared by every open page for 10 seconds.

On Docker Compose there is no Kubernetes to ask: when `tabularia_memory_bytes` has no series the
gateway reads cAdvisor's, already collected there.

| Variable | Default | |
|---|---|---|
| `MONITORING__QUERY_URL` | empty (off) | The store, up to and not including `/api/v1/` |
| `MONITORING__METRICS_LISTEN` | empty (off) | Where the orchestrator publishes its metrics |
| `MONITORING__EXTRA_NAMESPACES` | empty | Other namespaces to measure |

## The chart

```yaml
monitoring:
  nodeExporterUrl: ""
  enabled: false          # installs the store
  queryUrl: ""            # or yours: enabled stays false
  extraNamespaces: []     # they must exist; a Role that reads their pods is created there
  scrapeInterval: 30s
  retention: 30d
  image: { repository: victoriametrics/victoria-metrics, tag: v1.158.0 }
  storage: { size: 2Gi, storageClassName: "" }
  resources: { requests: { cpu: 25m, memory: 128Mi }, limits: { memory: 512Mi } }
```

`enabled` and `queryUrl` together are refused. The store is a Deployment with one replica
(`Recreate`, its volume belongs to one pod), component `metrics-store`, read-only root, the
chart's security contexts, no service account token. It collects from the engine's Service and
from a new Service of the orchestrator's metrics port, which exists also without the store, for
whoever has a Prometheus. Only the gateway reaches the store; the store is let into the engine.
Neither has an Ingress.

## The page

The prototype's: four numbers on top (memory and processor with a bar, jobs, runs not
succeeded), then memory by service, stacked, with the line of what there is; processor; jobs;
run durations; previews; storage. One crosshair over all the charts. The period, pause, how long
ago it was read. It reads again every 15 seconds for the last hour, every minute for the others,
and never while the tab is hidden.

- Nothing set: what to do, and the pages that need nothing (as today). With only a Grafana set,
  the page embeds it, as today.
- Just turned on: the charts that have no point yet say that the measures are being collected.
- The store does not answer: the page says so, keeps what it had, and tries again.
- Light and dark themes, phones, five languages, `prefers-reduced-motion`.

## Not here

Alerts, logs, zooming on a chart, exporting, per-pod history (the Cluster page has the pods),
queries written by a person, a store with a sign-in of its own (`https://user:password@…` works,
and the address is not a secret of the chart: keep it for networks you trust).
