# Deploying Tabularia on Kubernetes

Operational notes for whoever moves Tabularia from `infrastructure/docker-compose.yml`
(the **development** stack) to Kubernetes. The compose file is the reference for which
services exist and how they talk to each other; it is **not** a production manifest:
it runs dev servers with hot reload and bind-mounts the sources.

What is marked *verified* below was exercised on 2026-09-12 against the real stack
(Scaleway object storage, managed ClickHouse), with the images of that day. What came
later is not covered by that mark: the Go gateway (1.4.0), the AI service, the data APIs
and the egress proxy were tried on the cluster of the [kind guide](kind.md), not on that
stack.

## Helm chart

A chart that applies everything on this page lives in
[`infrastructure/helm/tabularia`](../../infrastructure/helm/tabularia). It encodes
the constraints as templates — beat cannot be scaled, the root
filesystem is read-only, `/tmp` is sized per role — and refuses to render when a
required secret is missing. Its
[README](../../infrastructure/helm/tabularia/README.md) explains each decision,
and `values-production.example.yaml` is a filled-in starting point.

This page remains the reference for *why*; the chart is *how*.

To try Tabularia on one computer first, without knowing Kubernetes, follow
[Try Tabularia on your computer with minikube](minikube.md). To try the chart as a company would run
it (several nodes, enforced network policies, a private registry with its own
certificate authority), follow [A company-like cluster on one computer](kind.md). To have an AI
agent do the installation, give it [Install Tabularia with an AI agent](ai-agents.md).

## Components

| Component | Image | Command | Exposure | Replicas |
|---|---|---|---|---|
| Frontend (Nuxt 3) | `frontend/Dockerfile.prod`, see [Frontend](#frontend) | image default | public | N |
| Gateway (Go control plane) | `gateway-go/Dockerfile` | image default, `APP__ROLE=api` | public | N |
| Orchestrator (the gateway's background work) | `gateway-go/Dockerfile` | image default, `APP__ROLE=orchestrator` | none | 1, or more for failover |
| AI service (assistant, SQL parsing, first administrator) | `gateway/Dockerfile`, see [Gateway image](#gateway-image-gatewaydockerfile) | `uvicorn app.main:app`, `APP__ROLE=ai` | internal only | 1, or more for failover |
| Engine API | `backend/Dockerfile`, see [Backend image](#backend-image-backenddockerfile) | image default | **internal only** | N |
| Run worker | `backend/Dockerfile` | `celery -A app.tasks.celery_app worker -E -Q runs,celery --loglevel=info` | none | N |
| Documents worker (reports, PDFs, exports) | `backend/Dockerfile`, with the chart service beside it | `celery -A app.tasks.celery_app worker -E -Q documents --loglevel=info` | none | N |
| Preview worker | `backend/Dockerfile` | `celery -A app.tasks.celery_app worker -E -Q preview --loglevel=info` | none | N |
| Maintenance worker (periodic clean-up) | `backend/Dockerfile` | `celery -A app.tasks.celery_app worker -E -Q maintenance --loglevel=info` | none | 1 |
| Celery beat | `backend/Dockerfile` | `celery -A app.tasks.celery_app beat --schedule /tmp/celerybeat-schedule --loglevel=info` | none | **exactly 1** |
| Data API pods *(optional, one Deployment per active data API, made by the orchestrator)* | `gateway-go/dataapi/Dockerfile` | image default | through the ingress, `/data/{address}/` only | the data API's runtime |
| PostgreSQL | managed service recommended | — | internal | — |
| Valkey / Redis | any Redis-compatible | — | internal | 1 |
| Object storage | any S3-compatible endpoint | — | — | — |
| ClickHouse *(optional engine)* | managed service | — | — | — |

Use the **image default command** for the gateway, the AI service and the engine API.
The compose file overrides the last two with `--reload`, which must not reach production.

- **Gateway: two workloads from one image, told apart by `APP__ROLE`.** With `api` a
  process only answers requests, and can be replicated freely: it is a Go program
  that uses every core its pod is given (on 2 CPUs, 7,600 requests a second on
  `/auth/me` and 3,300 on a folder's list: `gateway-go/scripts/bench/bench.sh`), and
  sessions, the sign-in throttle and the editor's presence notice live in Postgres. With `orchestrator` it
  only does the background work — schedules, flow executions, reconciliation,
  clean-up — and is not exposed. Several orchestrators share the work through the
  database: a schedule slot and a queued execution are each taken by exactly one, and
  a unique index keeps a flow from having two executions running. `all` (the default,
  one process doing both) is what the development compose file runs.
- **Schema.** Migrations (Alembic) are a step of their own: `python -m app.db.migra`,
  run by an init container in the Helm chart before the application starts, under a
  Postgres advisory lock. The application never migrates in production; it checks that
  the database is not behind its code and refuses to start if it is (a newer database
  is fine: that is the previous version during a rolling update). It seeds the admin
  user. See [database-migrations.md](../database-migrations.md); upgrading an
  installation, step by step: [upgrading.md](upgrading.md).
- **Database connections.** Each gateway and orchestrator process keeps its own pool.
  Budget `APP__GATEWAY_THREADS` × 1.25 + `DB__MAX_OVERFLOW` a process (25 with twelve
  threads) and size Postgres' `max_connections` for the sum: the figure is a ceiling
  kept from the Python gateway, the Go gateway's pool has its driver's default size,
  which is smaller.
- **Beat: one replica.** Two beats enqueue every periodic task twice.
- **Postgres** holds all control-plane metadata (users, groups, permissions, versioned
  flows, encrypted connection credentials, runs, audit log): back it up.
- **Valkey** is the Celery broker and the step-cache index. Its content is disposable:
  losing it drops queued tasks and makes the cache start cold, nothing else.
- **One installation per Valkey database.** The queues and keys have fixed names. Two
  installations on the same Valkey and the same `externalServices.redis.db` (staging and
  production on one managed Redis, both on db 0) share them: one's workers run the
  other's tasks, with the wrong key and storage, and Administration → Settings and
  → Workers mix the two. Give each its own db number, or its own instance.
- **One release per namespace.** The namespaces of the users' code are named after the
  release's namespace, and the Jobs, Secrets and images made at run time after run ids:
  two releases in one namespace collide (the second install fails on the namespaces; with
  `scripts.createNamespaces: false` and `containers.createNamespaces: false` they share
  them, and follow each other's Jobs).

## Networking

- **Public**: the frontend and the gateway, on one host: `/` to the frontend, `/api` to
  the gateway (not stripped; the gateway knows its prefix through `APP__ROOT_PATH`).
  The browser calls the API relatively (`NUXT_PUBLIC_API_BASE=/api`). Routing the
  gateway's own paths instead cannot work: they are also pages of the frontend.
- **The notebooks' host** (with scripts): a second host name, `/api` to the gateway
  alone, where the marimo notebooks' apps and editors are served (`scripts.notebooks.host`,
  `NOTEBOOKS__ORIGIN`): there the gateway answers only for them, so a notebook's code
  cannot use the session of whoever opens it. A sibling of the interface's host, with
  its certificate. See [An address of their own](../capabilities/notebooks.md#an-address-of-their-own).
- **The data APIs** (with scripts and `dataApi.enabled`): each active data API's pods,
  in the scripts' namespace, are reached through an Ingress with `/data/{address}/` only,
  on the interface's host or on a host of their own (`dataApi.publicHost`, with nothing
  else of Tabularia on it and its certificate in that namespace), and a NetworkPolicy lets
  in the ingress controller only. See [Data APIs](../data-apis.md#on-the-cluster).
- **Internal**: the engine API is reached only by the gateway, through
  `ENGINE__BASE_URL` (cluster DNS, e.g. `http://engine:8000`). Keep it off the ingress:
  it answers only requests carrying the gateway's internal token, derived from
  `SECURITY__FERNET_KEY` (nothing to configure), and a NetworkPolicy should admit only
  the gateway, the orchestrator and the workers — the chart ships one, on by default.
- **The client's address**: the gateway reads `X-Forwarded-For` from the right, past
  the proxies it trusts (`--forwarded-allow-ips`, the chart's `gateway.trustedProxies`).
  Without it every client seems to be the ingress controller, and the sign-in
  throttle, keyed by (address, email), lets anyone lock the administrator out. The
  default trusts every private range, so any pod of the cluster could choose its
  address: narrow it to the pod CIDR of your ingress controller. The application never
  reads the header itself: the audit log, the sessions and the throttle all use the
  address the server resolved.

Ingress settings the application depends on:

| Setting | Why | Value |
|---|---|---|
| Max request body size | file uploads stream through the gateway to the engine; the gateway refuses one over `UPLOAD__MAX_BYTES` (1 GiB by default) with a 413 | 0 (unlimited) or above `UPLOAD__MAX_BYTES` |
| Request buffering | the proxy must not spool uploads to its own disk | off |
| Read timeout | previews wait for a worker synchronously (`PREVIEW_TIMEOUT_SECONDS` on the engine API, default 120) | above that ceiling |
| Rate limit on `/auth/login` | optional: the gateway already slows repeated failures per (address, email) and per address, across replicas; an edge limit also stops a distributed attack | per client IP, on that path only |

**Egress.** The engine connects to databases that users configure as connections: that
is the product, and also a server-side request surface. Restrict the engine pods' egress
with a `NetworkPolicy` to the object storage, ClickHouse, Valkey and the approved
database hosts, and block cloud metadata endpoints such as `169.254.169.254`. The chart
does it from `networkPolicy.egressCIDRs` (entries are CIDRs or `{cidr, except}`), and
always carves the metadata address out of a range that holds it, `0.0.0.0/0` included.
With the list empty no egress policy is rendered. The other ClickHouse servers an administrator
adds in the panel are not known to the chart: with a policy on, add their addresses to the list
([Other ClickHouse servers](../engine-settings.md#other-clickhouse-servers)).

**Administration → Cluster** (`clusterView.enabled`, on by default) shows the pods of
the release and of the users' code, their state, CPU and memory, and the warning events,
read with read-only rights in those namespaces (no logs, no exec); CPU and memory need
metrics-server.

**Administration → Monitoring** shows memory, processor, jobs, run durations, previews and
storage over time. It is off by default: `monitoring.enabled: true` installs a store (one pod,
one volume), or `monitoring.queryUrl` points at your Prometheus. See
[Monitoring](../integrations/monitoring.md#kubernetes).

**Users' code** (`scripts.enabled`, `containers.enabled`) runs as Jobs in namespaces of
its own, never in the release's. The gateway (`…-scaler`) and the orchestrator
(`…-orchestrator`) are the only pods with a Kubernetes API token, and only the
orchestrator may create the image builds, in their `privileged` namespace. Those
namespaces get a NetworkPolicy: the internet and the other namespaces, not the pods of
the release's namespace, the private ranges (unless listed in
`networkPolicy.userCodePrivateCIDRs`) nor the cloud metadata. It needs a network plugin
that enforces egress rules. See [Python and R in flows](../scripting.md#network-policies)
and [The Container node](../container-node.md).

### Statistical models

The [statistical models](../capabilities/models.md) run as Jobs of the same machinery, so they
need the same settings as the scripts and nothing more: `scripts.enabled: true` with its image
registry and push and pull secrets (the three namespaces, the builder image, the network
policies), and the **scripts bucket** set in **Administration → Scripting environments**,
where a model reads its input. There is no `models` block in the chart. An administrator then
enables each group in **Administration → Statistical models**: the cluster builds its image
(R 4.6 with its packages, which includes compiling the survival group's `flexsurv` and `rstpm2`
and, for the customer lifetime group, installing the GNU Scientific Library from Ubuntu's
repositories, the R image being Ubuntu's; for the boosting group, Python 3.14 with `xgboost-cpu` and `catboost`,
wheels from PyPI or your mirror (`SCRIPTS__PYPI_INDEX_URL`), about 1 GB and no compilation),
built by the same rootless BuildKit as the environments, so with the resources of
`SCRIPTS__BUILD_CPU` and `SCRIPTS__BUILD_MEMORY`, and runs its self-test.
The build needs the registries of R packages (CRAN) or your mirror of them, and for boosting
of Python packages, as an environment does. The customer lifetime group needs one more: its build
runs `apt-get install` against the default Ubuntu archives (`archive.ubuntu.com`), and there is no
setting for an APT mirror, unlike CRAN (`SCRIPTS__CRAN_URL`) and PyPI (`SCRIPTS__PYPI_INDEX_URL`). On a
cluster with no internet the build of that group must therefore be able to reach those archives (let
the builder's egress through to them, or through a transparent proxy or mirror of your own that
answers for the same host names); the other groups install no system package, except the Bayesian group's compiler (see «The Bayesian group» below). Once built, the image
carries the library and nothing is fetched at run time: a model Job at run time has no internet and reaches the scripts bucket
through the egress proxy only. The images are large (an R image with compiled packages
weighs more than a gigabyte): on a big cluster pre-pull them, because the first run on a node
pulls the image. Two variables are read from the gateway's environment (`extraEnv`), and are in
no chart value: `MODELS__ENABLED=false` switches the models off, and `MODELS__MAX_CHART_POINTS`
changes the points a report chart keeps (2,000). Two more, empty by default, point the build of a group that
downloads files (the pre-trained forecasting group's PyTorch wheels and model weights) at a mirror of your own for a
cluster that may not reach the official hosts: `MODELS__WHEELS_BASE_URL` replaces `https://download.pytorch.org/whl/cpu/`
and `MODELS__WEIGHTS_BASE_URL` replaces `https://huggingface.co/`; the paths, the file names and the checksums stay, so the
mirror must hold the same files.

**Every package is pinned by its hash, so a mirror must serve the same bytes.** A group's recipe holds the sha256 of every
file its build installs: each R package's source tarball, each Python package's wheels. The build checks every file and
installs nothing else (pip with `--require-hashes`; the R tarballs checked, then installed from the files with
`R CMD INSTALL`). A CRAN mirror (`SCRIPTS__CRAN_URL`) must serve CRAN's own source tarballs, the current ones under
`src/contrib/` and the older ones under `src/contrib/Archive/<package>/`: a repository that serves packages built for
Linux under the same paths gives other bytes, and the build stops with «a package downloaded is not the file the group's
recipe pins». A PyPI mirror (`SCRIPTS__PYPI_INDEX_URL`) must serve the wheels as PyPI publishes them. When a recipe changes,
every group whose recipe changed is built again, by itself, on the next round of the build loop.

**The pre-trained forecasting group** (Python 3.14, CPU-only PyTorch, the vendored Timestral code and the model weights) builds a
different image from the others, and needs these hosts, **at build time only**: `download.pytorch.org` (the `torch` wheel, 196 MB for
x86-64 and 159 MB for arm64, chosen by the build's architecture), PyPI or your mirror (`SCRIPTS__PYPI_INDEX_URL`) for the rest of the packages, and
`huggingface.co` **with the storage host it redirects the large files to** (the Hub's content delivery network; allow
the redirect, not only the first host) for the weights. Every file is checked by its sha256, pinned in the recipe, and a wrong byte fails the build; nothing is
fetched when a model runs. **An air-gapped cluster** points `MODELS__WHEELS_BASE_URL` and `MODELS__WEIGHTS_BASE_URL` at a mirror
that holds the same paths and files (a copy of `mistralai/Timestral-<size>` at the pinned revision, for the sizes you choose).
**The image's size** depends on the sizes an administrator ticks when enabling the group: about **1.5 GB with 5M and 28M only** (the
default of the sample flow is 28M), **2.8 GB with the four sizes** (5M 21 MB, 28M 111 MB, 123M 490 MB, 209M 837 MB of weights, on a base of about 1.3 GB
of Python, PyTorch and the numeric libraries). The build takes about a minute and a half of work on a good link; pre-pull the image on a large cluster
as for the others. At run time a Job of this group asks for 2 CPUs and up to 4 GiB, and the largest size peaks at about 2 GB. **The weights' licence**:
enabling the group, building it again or changing its sizes asks an administrator to accept the licence of the weights (the
official file of Mistral AI's weights is the authority for its text and its interpretation; Tabularia quotes it and does
not explain it); the acceptance is in the [audit log](../governance/audit-log.md) as `models.licence_accept`, and an installation that
keeps its audit for a limited time should know that, once the row is gone, the next build asks again.

**The Bayesian group** (`bayes`: Python 3.14, CmdStan 2.40.0 and Debian's `g++` and `make`, which compile each model) builds
CmdStan from its release tarball, pinned by URL and sha256 for x86-64 and for arm64, and needs, **at build time only**,
`github.com` **with the storage host it redirects release downloads to** (allow the redirect, not only the first host),
PyPI or your mirror for `numpy` and `pyarrow`, and the Debian mirror of the base image for the toolchain. **An air-gapped
cluster** points `MODELS__SOURCES_BASE_URL` at a mirror of GitHub's release downloads that holds the same paths
(`stan-dev/cmdstan/releases/download/v2.40.0/…`); the sha256 stays the recipe's. The licences of what the group ships are listed, with their texts quoted and never interpreted, in [Licences](../licences.md). The build runs CmdStan's own `make` with one
compiler at a time, which fits the default build Pod (`SCRIPTS__BUILD_MEMORY` 4 GiB; two compilers at once were killed there
for memory), and took about ten minutes on a modest 2018 laptop CPU with the default 2 CPUs and 4 GiB (seven and a half of
them CmdStan's `make`, peak 3.2 GiB); the image weighs about 1.8 GB, half of it CmdStan's precompiled header, which saves about
ten seconds on every compile. The group is supported on x86-64; arm64 is pinned but not yet built
and self-tested on an arm64 node. What the group's card shows (the compile limits, the cache of binaries, the sampling Job's
disk) and the limits of a run are in [Bayesian models, for administrators](../capabilities/bayesian-models.md#for-administrators).

## Backend image (`backend/Dockerfile`)

One Dockerfile for the four backend roles and for both development and production.
The local `docker-compose.yml` builds the very same file with `WITH_CHDB=true` and
`WITH_DEV=true` (test dependencies); production builds it with the defaults.
Production variants:

| Variant | Build | Size | Engines |
|---|---|---|---|
| Lightweight, the default | `docker build backend/` | 727 MB | Polars, DuckDB, ClickHouse external |
| With chDB | add `--build-arg WITH_CHDB=true` | 1.36 GB | the above plus embedded chDB |
| With the SQL Server driver | add `--build-arg WITH_MSSQL=true` | +35 MB | Microsoft's driver, under Microsoft's licence: never published, see [sqlserver.md](../sqlserver.md) |

chDB alone accounts for almost 600 MB, pandas and numpy included, which nothing else in
the application needs. In production the ClickHouse dialect is covered by the external
ClickHouse engine, so the lightweight variant is the default. Without chDB the engine
picker shows it as not configured, and a flow that still asks for it fails with a clear
message. For reference, the development image is 1.41 GB.

*Verified* with `--read-only` and a tmpfs `/tmp`: engine API healthy, run worker ready,
beat started; every available engine producing identical results on real data; CSV and
Excel exports written to `/tmp`; database ingest from PostgreSQL and ClickHouse working in
the lightweight variant.

- runs as uid/gid **10001**, no shell login, no build tools, no `uv`, no test dependencies;
- compatible with a **read-only root filesystem**: the only writable path is `/tmp`
  (`TMPDIR=/tmp`, `HOME=/tmp`); uploads, intermediate parquet files, DuckDB and Polars
  spills and chDB state all go there;
- `MALLOC_ARENA_MAX=2` is preset to limit memory fragmentation from Polars/Arrow threads.

```yaml
securityContext:
  runAsNonRoot: true
  runAsUser: 10001
  runAsGroup: 10001
  readOnlyRootFilesystem: true
  allowPrivilegeEscalation: false
  capabilities: { drop: ["ALL"] }
volumeMounts:
  - { name: tmp, mountPath: /tmp }
volumes:
  - name: tmp
    emptyDir: { sizeLimit: 50Gi }   # size per role, see below
```

### Sizing `/tmp`

Without a sized `/tmp` volume, a large file lands in the container's ephemeral storage
and the kubelet evicts the pod.

| Role | What lands in `/tmp` | Size for |
|---|---|---|
| Engine API | uploaded files and their parquet conversion | largest upload |
| Run worker | source parquet for in-process engines, database refresh results, data written to database or S3 outputs | largest dataset |
| Documents worker | the parquet a report or an export reads, the file it writes | largest export |
| Preview worker | source parquet for in-process engines | largest source |
| Beat | its schedule file | a few KB |

With the **ClickHouse engine in `s3` transport** for a flow, in both its development and
production engine, flow execution never touches local disk: the ClickHouse server reads
sources from and writes results to the bucket. Uploads, exports, database refreshes and
database/S3 outputs still use `/tmp` whatever the engine.

## Gateway image (`gateway/Dockerfile`)

The Python image: the AI service and the schema migrations (`python -m app.db.migra`, the
init container of the gateway pods). The gateway and the orchestrator run the Go image
(`gateway-go/Dockerfile`: the binary, `pg_dump`/`pg_restore` of PostgreSQL 14 to 18 for the
backups, uid/gid 10001), which reaches the AI service at `GATEWAY_GO__AI_SERVICE`.

Same rules as the backend image: one Dockerfile for development and production, uid/gid
**10001**, compatible with a read-only root filesystem, `/tmp` the only writable path.
The gateway itself writes no files, so a small `emptyDir` on `/tmp` is enough. Test
dependencies are included only with `--build-arg WITH_DEV=true`, which the local compose
sets. Production size: 199 MB.

*Verified* read-only against an empty PostgreSQL: the migration step creates the
schema, the admin user is seeded, login works. The `securityContext` shown for the backend
applies unchanged.

## Worker lifecycle

- **Graceful shutdown.** A run can last up to the Celery task limit (3600 s). On
  `SIGTERM` a worker stops taking tasks and waits for the running ones; with Kubernetes'
  default `terminationGracePeriodSeconds: 30`, every deploy would kill in-flight runs
  (the chart sets 3600 s for the run and documents workers, 120 s for the preview and maintenance workers). Tasks are not
  redelivered (`acks_late` is off, on purpose: outputs in append mode are not
  idempotent). Keep the grace period above the task limit (raised from Administration →
  Settings too), or accept that deploys interrupt the longer runs.
- **A worker killed mid-run** (OOMKilled: on cgroup v2 the kernel kills the whole
  container; an emptyDir past its `sizeLimit`; its node lost) leaves its runs started in
  Celery's results. The engine tells them apart from running ones by the worker's own
  record in Valkey (gone, or started again after the run began) and reports them failed,
  «The worker running it stopped before the end», within about half a minute, instead of
  waiting for `ENGINE__RUN_STALE_TIMEOUT_SECONDS`.
- **Gateway and engine.** Stopping, they wait 5 s (`preStop`) for the Service to drop
  them, then finish the requests in flight (a preview waits up to 290 s, an upload as long
  as it takes) for up to their grace period minus 15 s: `gateway.terminationGracePeriodSeconds`
  and `engineApi.terminationGracePeriodSeconds`, 300 s. The orchestrator's is 60 s: it
  closes the executions it carries as interrupted and stops their steps already with a
  worker (revoked), so a flow run again does not write on top of them.
- **Memory.** Set a memory limit per pod. The per-child memory cap is derived from the
  container limit and `CELERY__WORKER_CONCURRENCY`, so the limit is also the tuning knob.

## Probes

| Service | Endpoint |
|---|---|
| Gateway | `GET /health` |
| Engine API | `GET /healthcheck/` |
| Frontend | `GET /login` |

The engine's answers on the event loop, apart from the threads serving requests, and the
gateway's on a goroutine of its own, so a busy pod is not taken for a dead one; the chart
gives every probe 5 s.
Workers and beat expose no HTTP port; rely on the restart policy.

## Configuration

Settings are environment variables with `__` as the nesting delimiter. Every one of
them, with its default, its bounds and the `values.yaml` key the chart sets it from, is
in the [configuration reference](../configuration.md); the commented starting point is
[`infrastructure/.env.example`](../../infrastructure/.env.example). Values marked
*secret* belong in Kubernetes Secrets.

**Comments in env files.** Not every tool strips a trailing `# comment` from a value:
`docker run --env-file` keeps it as part of the value, and the gateway then refuses to
start on `APP__TIMEZONE` — worse, a secret with a trailing comment would be silently
wrong. `infrastructure/.env.example` keeps every comment on its own line; if you derive
ConfigMaps or Secrets from an existing `.env`, check that no value carries a comment.

| Variable | Gateway | Backend roles | Notes |
|---|---|---|---|
| `APP__ENV_NAME=production` | ✓ | | enables the production guard: the gateway refuses to start with development secrets. It has **no effect** on the engine or the workers — nothing reads it there |
| `SECURITY__FERNET_KEY` *secret* | ✓ | ✓ | **same value everywhere**; encrypts database credentials; every process refuses to start without a valid key |
| `APP__TIMEZONE` | ✓ | | timezone in which the **gateway** interprets cron schedules. Celery beat keeps its own clock (`CELERY__TIMEZONE`, UTC by default), but the gateway converts schedules to UTC before enqueuing, so leaving beat on UTC is correct |
| `APP__ROLE` | ✓ | | what a gateway process does: `api` (answer requests), `orchestrator` (schedules, flow executions, clean-up) or `all` (both, the default). Set per workload, not in the shared ConfigMap |
| `OPENLINEAGE__URL` | ✓ | | OpenLineage collector (Marquez, DataHub…); with `OPENLINEAGE__FILE` (JSON Lines) and `OPENLINEAGE__NAMESPACE`. Empty = off. The API key goes in the secret (`secrets.openlineageApiKey`) |
| `APP__GATEWAY_THREADS` | ✓ | | a number kept from the Python gateway (default 40, 12 in the chart). The Go gateway serves every request on a goroutine and does not cap them with it; it still counts, with `DB__POOL_SIZE` and `DB__MAX_OVERFLOW`, in the ceiling of `ORCHESTRATOR__MAX_CONCURRENT` |
| `ORCHESTRATOR__DEAD_AFTER_SECONDS`, `ORCHESTRATOR__QUEUE_TIMEOUT_SECONDS`, `ORCHESTRATOR__MAX_CONCURRENT` | ✓ | | when a silent execution is given up for dead (60), when a queued one is no longer started (900), how many one orchestrator carries at once (20) |
| `DB__HOST`, `DB__PORT`, `DB__USER`, `DB__PASSWORD` *secret*, `DB__NAME` | ✓ | | metadata Postgres |
| `DB__AUTO_MIGRATE` | ✓ | | leave it `false` (the default): the schema is migrated by the init container (`python -m app.db.migra`) and the gateway only checks it. `true` is for the development compose |
| `AUDIT__RETENTION_MINUTES` | ✓ | | how long the audit log is kept, in minutes; `0` (the default) = forever. The privacy notice can quote it (`app.auditRetentionMinutes`) |
| `JWT__SECRET` *secret*, `JWT__ACCESS_TTL_MINUTES` | ✓ | | signs the session tokens; the longest a session lasts, 720 minutes by default |
| `AUTH__COOKIE_DOMAIN` | ✓ | | the session cookie's domain; empty (the default) = the gateway's host. Set the shared domain (`example.com`) only when the UI and the API are on two hosts of it (`auth.cookieDomain`) |
| `AUTH__PERSONAL_TOKENS`, `AUTH__API_TOKEN_MAX_DAYS` | ✓ | | API tokens (docs/api.md): whether people may create their own (`true`), and the longest a token may last (365 days) — `auth.personalTokens`, `auth.apiTokenMaxDays` |
| `WEBHOOKS__RETENTION_DAYS`, `WEBHOOKS__TIMEOUT_SECONDS` | ✓ | | webhook call history kept (30 days) and how long a receiver may take (10 s). Calls go out from the **orchestrator** pods, which the chart's egress policy does not restrict; if your cluster limits their egress otherwise, open it to the receivers |
| `AUTH__SESSION_IDLE_MINUTES` | ✓ | | minutes without activity after which a session closes; `0` (the default) = never. The open page signs out by itself after a one-minute warning (`auth.sessionIdleMinutes` in the chart) |
| `AUTH__ADMIN_EMAIL`, `AUTH__ADMIN_PASSWORD` *secret*, `AUTH__ADMIN_NAME` | ✓ | | break-glass admin, seeded at first start |
| `APP__CORS_ORIGINS` | ✓ | | JSON list with the public frontend URL, e.g. `["https://app.example.com"]`. Needed **only** when the frontend is served from a different host than the gateway — then set `AUTH__COOKIE_DOMAIN` too; the reference ingress puts both on one host, where it can stay unset (`app.corsOrigins` in the chart). `*` is refused: the session is a cookie |
| `ENGINE__BASE_URL` | ✓ | | internal URL of the engine API |
| `ENGINE__BUCKET` | ✓ | | the gateway's own copy of the bucket name; it compares it against the bucket in every request and rejects a mismatch with 403. It **must equal** `STORAGE__BUCKET`, so the chart and the compose file both derive it from the same single value — set it by hand only if you know why |
| `ENGINE__SETTINGS_PANEL` | ✓ | | Administration → Settings may change about a hundred settings of the gateway and the engine at runtime (docs/engine-settings.md); the ones read at start are applied by restarting their pods one at a time (`settingsRollout.enabled`). `false` keeps the environment the only source (`engine.settingsPanel`) |
| `REDIS__HOST`, `REDIS__PORT`, `REDIS__DB` | | ✓ | broker and cache index |
| `STORAGE__ENDPOINT`, `STORAGE__ACCESS_KEY`, `STORAGE__SECRET_KEY` *secret*, `STORAGE__BUCKET`, `STORAGE__REGION` | | ✓ | object storage. The bucket must be for Tabularia alone: it deletes what is old under its own folders, `exports/` (after an hour) and `cache/` among them, whoever wrote it |
| `CELERY__WORKER_CONCURRENCY` | | ✓ | per worker pod |
| `EXPORT__MAX_ROWS` | | ✓ | rows a CSV download may have (default 5,000,000; `0` = no cap): the browser holds the whole file in memory |
| `CACHE__TTL_SECONDS`, `CACHE__SWEEP_INTERVAL_SECONDS` | | ✓ | step cache lifetime and sweep cadence |
| `CLICKHOUSE_EXTERNAL__*` | | ✓ | optional ClickHouse engine, off when the host is empty |
| `BIGQUERY__*` | | ✓ | optional BigQuery engine, off when the project is empty; credentials *secret* |
| `AI__*` | ✓ | | optional AI assistant, off without a base URL and a key (*secret*). Set the spending caps (`AI__MAX_COST_PER_DAY_USD`, `AI__MAX_COST_PER_DAY_TOTAL_USD`) wherever people you do not know can sign in |
| `OIDC__*` | ✓ | | optional SSO, off when the issuer is empty |
| `NUXT_PUBLIC_API_BASE`, `NUXT_PUBLIC_BUCKET` | | | frontend, read at startup: public gateway URL and default bucket |

The Helm chart sets the variables above from named values; any other one goes through
`extraEnv`, by its variable name (secrets through `existingSecret`). The **Helm value**
column of the [configuration reference](../configuration.md) says which is which.

**SSO behind real hostnames.** `OIDC__REDIRECT_URI` is
`https://<host>/api/auth/sso/callback` and must be registered, identical, on the
identity provider; `OIDC__POST_LOGIN_URL` is `https://<host>/auth/callback`. `<host>` is
the address people open Tabularia at: a sign-in started at another name of the same
server (an IP, an internal alias) loses its cookie on the way back and fails with
`tx_missing` (the gateway logs both addresses). The gateway allows a minute between its
clocks and the identity provider's; keep NTP on the nodes. Step by step, with
Keycloak: [Single sign-on with Keycloak](../sso-keycloak.md).

## Frontend

Build the **production** image from `frontend/Dockerfile.prod`; `frontend/Dockerfile` is
the development server with hot reload and must not reach production. The production
image compiles the app with `nuxt build` and ships only the compiled output, served by
Nitro on port 3000. Size: 176 MB.

- **One image for every environment.** The public settings are read at startup, so no
  rebuild per environment: `NUXT_PUBLIC_API_BASE` (public gateway URL, called by the
  browser), `NUXT_PUBLIC_BUCKET` (must equal `STORAGE__BUCKET`) and, optionally,
  `NUXT_PUBLIC_GRAFANA_URL`.
- **No server-side API calls.** Server rendering never calls the gateway; every API call
  comes from the browser. The frontend pods need no route to the gateway.
- **Same hardening as the other images**: uid/gid 10001, read-only root filesystem, `/tmp`
  the only writable path; the `securityContext` shown for the backend applies unchanged.
- **Content-Security-Policy from the frontend itself.** Every page carries one: scripts
  only from `/_nuxt` plus Nuxt's own inline scripts, allowed by hash; `fetch` only to the
  site and to `NUXT_PUBLIC_API_BASE`; frames only the site and `NUXT_PUBLIC_GRAFANA_URL`.
  Nothing to configure on the ingress. The session cookie is written by the gateway,
  `HttpOnly` (no script on the page can read it) and `SameSite=Lax`, and `Secure` when
  the page is served over HTTPS — behind a proxy that terminates TLS, through
  `X-Forwarded-Proto`, which ingress-nginx sets.

*Verified* read-only: the login page renders, a gateway URL set at startup ends up in the
served page, compiled assets are served, and `/` redirects to `/login` without a session.

## Known application limits that affect operations

- **Flow executions are not resumed.** An execution whose orchestrator stops or dies
  is closed as failed, with a message that says so — at once on a clean stop, after
  `ORCHESTRATOR__DEAD_AFTER_SECONDS` (a minute) when the process is killed. The steps
  already done have written their output; the flow has to be launched again. Rollouts
  of the orchestrator make this visible in the run history.
- **Versions before the queue must not run next to this one.** A gateway from before
  `APP__ROLE` existed ran the scheduler in process and knows nothing of the queue:
  stop it before starting the new version (the chart's README has the two commands).
- **The interface and the gateway must be on the same domain.** The browser's session
  is a cookie the gateway writes (`HttpOnly`, `SameSite=Lax`), and the interface's
  server must see it too — the reference ingress serves both from one host, with the
  gateway under `/api`. Two hosts of one domain work with `AUTH__COOKIE_DOMAIN`; two
  unrelated domains leave the browser without a session.
- **Removing someone from an SSO group takes effect at their next sign-in**, or at once
  if an administrator closes their sessions (Audit page). Disabling the account, or
  changing its password, closes them by itself.
