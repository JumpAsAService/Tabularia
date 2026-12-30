# Release checklist

What to do, in order, when installing or upgrading Tabularia. Written for whoever
runs the deploy; the product changes are in `CHANGELOG.md`.

## Before

1. **Schema.** Database migrations are a step of their own, run before the new
   gateways start: `python -m app.db.migra` from the new gateway image (the Helm
   chart runs it as an init container; with the repository's compose file the AI
   service applies it at its start and the Go gateway waits for that service to be
   healthy). It applies the Alembic revisions in one
   transaction under a Postgres advisory lock, then checks the database against
   the models and rolls everything back on any difference. A gateway refuses to
   start on a database behind its code. Revisions go forward only and are written
   so the previous version keeps working during a rolling update; undoing a
   migration means restoring the backup below. A database from before Alembic
   (until 2026-10) is adopted by the first run, nothing to do by hand. To
   rehearse an upgrade, restore the backup on a scratch database and run the step
   against it, then `python -m app.db.migra controlla`. See
   [database-migrations.md](../database-migrations.md).
2. **Backups.** Take a backup of the Postgres metadata database. Object storage
   is append-only by design (every refresh writes a new snapshot), but the
   metadata is not. With the Compose stack of `infrastructure/`, back up its `keys`
   volume too when the encryption key was created there (no `SECURITY__FERNET_KEY`
   in `.env`): without it the stored connection passwords cannot be read.
3. **Configuration.** Compare `infrastructure/.env.example` with the deployed
   values; the [configuration reference](../configuration.md) has every variable of the
   release, its default and what must change before production. New in 1.0.0: `INGEST__PARQUET_ROW_GROUP_ROWS` (default 1,000,000 —
   raise the worker memory ceilings with it, they are documented next to it),
   `CLICKHOUSE_EXTERNAL__MATERIALIZE_MIN_ROWS` (now `0` = off),
   `PREVIEW_WORKER_CONCURRENCY` (4), `SHAREPOINT__GRAPH_BASE` /
   `SHAREPOINT__LOGIN_BASE` (only on a sovereign cloud).
   **New in 1.1.0:** `EXPORT__MAX_ROWS` (default 5,000,000 rows per CSV
   download; 0 = no cap). And `JWT__SECRET` must be at least 32 characters in
   production: a shorter one now stops the gateway at startup — generate one with
   `openssl rand -hex 32` before upgrading (everyone signs in again).
   `INGEST__DB_READ_TIMEOUT_SECONDS` (default 3000): how long an import from
   ClickHouse waits for the first rows; keep it below
   `CELERY__TASK_SOFT_TIME_LIMIT`.
   **New in 1.2.0:** `AUTH__SESSION_IDLE_MINUTES` (default 0 = off): minutes
   without activity after which a session closes. Sessions are now rows in the
   metadata database (revision 0002 of the migration step): the upgrade **signs
   everyone out once**, and the interface must keep reaching the gateway on the same
   site (the session is an `HttpOnly` cookie the gateway writes).
   API tokens, service accounts and webhooks (revision 0003): `AUTH__PERSONAL_TOKENS`
   (default `true`), `AUTH__API_TOKEN_MAX_DAYS` (365), `WEBHOOKS__RETENTION_DAYS`
   (30), `WEBHOOKS__TIMEOUT_SECONDS` (10). Webhook calls leave from the
   orchestrators: if your network limits their egress, open it to the receivers.
   SFTP connections (revision 0011: three columns on `connections`, empty for the
   existing ones): `SFTP__MAX_FILE_BYTES` (512 MB per file), `SFTP__MAX_FILES` (500),
   `SFTP__MAX_TOTAL_BYTES` (2 GB per refresh), `SFTP__TIMEOUT_SECONDS` (30) on the
   backend and the workers, whose image now carries paramiko. Workers reach the SFTP servers: open their egress to them — see
   [sftp.md](../sftp.md).
   HTTP API datasources (no schema change: the connection uses the existing columns):
   `API__TIMEOUT_SECONDS` (30), `API__MAX_PAGES` (1000), `API__MAX_CALLS` (500),
   `API__MAX_ROWS` (2 000 000), `API__MAX_RESPONSE_BYTES` (100 MB),
   `API__MAX_TOTAL_BYTES` (1 GB), `API__MAX_RETRIES` (4), `API__MAX_RETRY_WAIT_SECONDS`
   (120), `API__MAX_REDIRECTS` (5), `API__MAX_REQUEST_SECONDS` (300), `API__MIN_INTERVAL_SECONDS` (0) on the backend and
   the workers. Workers call the APIs: open their egress to them — see
   [api-datasource.md](../api-datasource.md).
   Placeholders, ranges and the «S3 folder» datasource (revision 0012: a nullable
   `notes` column on `runs`): `PLACEHOLDERS__MAX_VALUES` (1000 values per range and
   combinations per file datasource), `S3_SOURCE__MAX_FILE_BYTES` (512 MB),
   `S3_SOURCE__MAX_FILES` (500), `S3_SOURCE__MAX_TOTAL_BYTES` (2 GB),
   `S3_SOURCE__MAX_LISTED` (100 000) on the backend and the workers. Workers read the
   buckets of the S3 connections: open their egress to the endpoints — see
   [s3-datasource.md](../s3-datasource.md) and [placeholders.md](../placeholders.md).
   Revision 0013 is a DATA migration: it writes the literal braces of the stored
   definitions (email subject and attachment name, S3 key and copy key, SFTP Output
   folder, SFTP datasource folder and pattern, SharePoint path) as doubled braces, so
   they keep their meaning under the placeholder language; its downgrade is a no-op —
   roll the code back only together with a database backup.
   **Update the workers (and the engine API) before the gateway** this time. A worker
   of the previous version, under the new gateway, gets these wrong:
   - an S3 key or copy key with placeholders is written literally (`exports/{today}/x.csv`);
   - an email subject or attachment name with placeholders is sent literally;
   - the Output node's time zone is ignored (the SFTP file name is resolved in UTC);
   - a templated SFTP Output folder fails («not found»);
   - `mode: append` of a file datasource is ignored: the refresh keeps only the window
     just read (a snapshot of the last days), and `{last_refresh}`/the variables of a
     file datasource are not understood (the refresh fails on the braces).
   Engine settings from the panel (revision 0004): `ENGINE__SETTINGS_PANEL` (default
   `true`; `false` keeps the environment the only source, see
   `docs/engine-settings.md`). Audit log to Splunk (revision 0005): no variable, off
   until an administrator turns it on; the calls to Splunk leave from the
   orchestrators like webhooks (`docs/siem-splunk.md`).
   **The administrator's password has no default any more.** `AUTH__ADMIN_PASSWORD`
   must be set, at least 12 characters and not a published one (`admin`, the guides'
   examples): the gateway refuses to start otherwise, in every environment. An
   administrator still holding `admin` gets the configured password at the next start
   and its sessions close. `AUTH__ALLOW_KNOWN_ADMIN_PASSWORD=true` is for a local
   development stack only and is ignored with `APP__ENV_NAME=production`. New
   passwords follow the same rule (12 characters, published ones refused); existing
   ones keep working. Also new: `UPLOAD__MAX_BYTES` (1 GiB, 0 = none, on the gateway
   and the engine), `AUDIT__IP_RETENTION_DAYS` (90: client addresses are then emptied
   from audit entries, tokens and sessions), `SMTP__VERIFY_TLS` (`true`; `false` only
   for a relay with a self-signed certificate). The client address is the one uvicorn
   resolves: behind a reverse proxy set `FORWARDED_ALLOW_IPS` to the proxy's address
   (the chart's `gateway.trustedProxies`), or every request shows the proxy's.
   Revision 0014 adds a nullable `locale` to `users`: email notices go out in the
   recipient's interface language, English for addresses that are not users.
   **New in 1.2.1, the Compose stack of `infrastructure/` only:** it starts with no
   `.env`. `SECURITY__KEYS_DIR` (the `keys` volume) holds the encryption key created at
   the first start when `SECURITY__FERNET_KEY` is empty, and `AUTH__FIRST_RUN_SETUP`
   lets the sign-in page create the first administrator while no account exists. A
   `.env` with its key and password keeps working as it is. The sample data is part of
   the stack (`--scale sampledb-init=0 --scale sampledb-postgres=0 --scale
   sampledb-clickhouse=0` leaves it out), and a one-shot `keys-init` container gives the
   `keys` volume to the services. Upgrade with `git pull` and `docker compose up -d
   --build`: without `--build` Compose keeps the images it has. Kubernetes and the chart
   are unchanged.
   **New in 1.2.1, Kubernetes:** revisions 0015, 0016 and 0017 add the five tables
   of the scripting environments, empty, and two columns; 0018 adds the three tables of
   the container registries, empty (Administration → Container registries, off until
   `containers.enabled`). Scripting stays off until
   `scripts.enabled`, which needs an image registry and creates three namespaces of its
   own: the scripts, their trials and the image builds (`SCRIPTS__*`, see
   [scripting.md](../scripting.md)). Every pod restarts once on this upgrade: they now
   also roll when the chart's Secret changes. With `networkPolicy.egressCIDRs` set and
   the broker or the storage in another namespace of the cluster, the workers could
   not reach them before; they now can, from their host names.
   **New in 1.2.2:** revision 0021 adds the one-row table of the database backups;
   revisions 0019 and 0020 add the two tables of the saved scripts,
   empty, and a nullable column of `runs` (the saved script a run belongs to), with its
   indexes (Explore → New → Script, only where scripting is on). From this version the
   orchestrators trim history every hour (runs' logs after 30 days, the latest 100
   contract reports per datasource, the latest 50 versions of flows and saved scripts,
   assistant conversations untouched for 90 days) and vacuum what they touched: set the
   four `ORCHESTRATOR__*` values (`orchestrator.*` in the chart) to 0 to keep it all. The
   space goes back to Postgres for new rows, not to the disk: `VACUUM FULL` (it locks
   the tables) or `pg_repack`, in a maintenance window, give it back to the disk. The
   chart adds a read-only Role (`…-cluster-view`) for Administration → Cluster
   (`clusterView.enabled`, on by default); the gateway now always gets its service
   account's token on Kubernetes. On Kubernetes, the namespaces
   of the users' code (the scripts, their trials, the image builds, the Container nodes
   and their trials) get a network policy, on by default (`scripts.blockTabularia`,
   `containers.blockTabularia`): the code reaches the internet and the other namespaces
   of the cluster, not the release's namespace, the cloud metadata address nor the
   private ranges. **Before upgrading**, list in `networkPolicy.userCodePrivateCIDRs`
   the private addresses the scripts, the image builds and the Container nodes must
   reach (the registry the builds push to, a scripts bucket on a private endpoint, a
   company database), or they stop reaching them. The orchestrator gets a service
   account of its own (`…-orchestrator`), the only one that may create the image
   builds' Jobs.
   **New in 1.3.0:** fifteen revisions, 0023 to 0037. They add the tables of the
   agents' instructions (0023), SQL scripts (0024, 0025: also a nullable
   `runs.sql_script_id`), notebooks (0026 to 0029, 0031), the agent's drafts and plans
   (0030), reports (0032, 0033), AI providers (0035), dashboards (0036) and AI comments
   (0037); 0034 changes only the grants of personal folders, which 1.2.2 did not have,
   so coming from it nothing changes. None renames or drops a column. There is no way
   down: going back to 1.2.2 is restoring the backup of step 2. New variables, all with
   defaults: `REPORTS__*` (rows, pages, the layout's memory and time, the API's wait),
   `DASHBOARDS__*` (rows and the shared cache, which lives in Valkey and under `cache/` in
   the bucket), `AI__COMMENT_*`, `AI__METADATA_ONLY`, `MCP__*` (the MCP server at `/mcp`
   is **on** by default for API tokens: `MCP__ENABLED=false` to keep it off),
   `NOTEBOOKS__*` and `NUXT_PUBLIC_SOURCE_URL`. **Reports draw their charts with a small
   Node service from the frontend image**: in the Helm chart a native sidecar of the run
   workers (`reports.chartRenderer`, on by default), which needs Kubernetes 1.29 or later
   (on an older cluster set it to `false`: a report with a chart then fails, saying so);
   in the Compose stack of `infrastructure/` a new `chart-renderer` service, built by
   `docker compose up -d --build`. Size the workers for the reports and the preview
   workers for the dashboards: a million rows of a dataset take some 500 MiB of the
   worker while it renders (see `REPORTS__MAX_ROWS` and `DASHBOARDS__MAX_ROWS` in the
   [configuration reference](../configuration.md)). **Notebooks** (Kubernetes, with
   scripting on) open only from a host of their own: set `scripts.notebooks.host`, with
   its DNS name and certificate, before people use them
   ([notebooks.md](../capabilities/notebooks.md), «An address of their own»); an existing
   Python environment needs **Build again** to carry marimo. With the external ClickHouse
   before 25.3, a flow with a join on keys of two integer types writes the key column as
   `k` instead of `l.k` at its next run: whatever reads its output by the old name has to
   change (`CHANGELOG.md`, 1.3.0). With the Helm chart, `ai.max*`, `ai.comment*` and
   `ai.commentModel` now apply without `ai.enabled` too, to the providers added in
   Administration → AI models.
   **New in 1.4.0:** the gateway is a Go program, in an image of its own. Five things
   follow. A new image, `tabularia-gateway-go`, runs the gateway and the orchestrator:
   a private registry must hold it before the upgrade. The `tabularia-gateway` image
   stays, as the **AI service** (`APP__ROLE=ai`: the assistant, the SQL parsing) and
   for the migration step; the chart (2.5.0) adds its Deployment, the Compose stack of
   `infrastructure/` a service `ai`. The variables keep their names, but
   `FORWARDED_ALLOW_IPS` is read as `GATEWAY_GO__FORWARDED_ALLOW_IPS`. The interface's
   server reads `NUXT_GATEWAY_INTERNAL_URL` (the chart and the Compose stack set it).
   Revisions 0038 (a column on `users`) and 0039 (the share links' three tables).
   **New in 1.4.1:** revisions 0040 and 0041, and a fifth image, `tabularia-data-api`,
   for the pods of the data APIs (chart 2.6.0). They are off by default
   (`dataApi.enabled`, Kubernetes only): a private registry needs the image only when
   you turn them on ([data-apis.md](../data-apis.md)).
   **New in 1.4.2, the first release of the long-term support line:** revision 0042 (a
   column on the versions of the scripting environments). **Take the backup of step 2
   before upgrading from 1.4.1 or earlier**: their gateway wants its exact revision and
   refuses the migrated database, so going back means restoring it. From 1.4.2 on, a
   rollback to an earlier patch of the line needs no backup ([lts.md](../lts.md)). With
   scripting on, the chart (2.7.0) runs an **egress proxy** (`scripts.noInternet.proxy`,
   two pods of the Go gateway's image): it serves the versions of an environment whose
   **Internet access** an administrator switches off, and changes nothing until one is.
   The defaults of the AI assistant's limits are ten times as wide, with a ceiling of
   20 USD a day for the whole installation (`AI__MAX_COST_PER_DAY_TOTAL_USD`); a value
   you set stays as it is. The image tag `lts` follows the line.
   **New in 1.4.3:** images only (chart 2.7.1). No migration, no new variable.
   **New in 1.4.4:** images only (chart 2.7.2). No migration, no new variable. The step
   cache carries the release that computed it, so the first preview of each step after
   the upgrade computes again, once. The sample company is a new one (a pasta and bakery
   maker): a new installation gets it, one that loaded the samples before keeps them
   until they are loaded again.
   **New in 1.4.5:** images only (chart 2.8.0), and of the five only the interface's
   differs from 1.4.4: the Viewer built on three areas, the flow editor's chain, the
   keyboard on every page. A view saved before opens as it did.
   **New in 1.4.6:** images only (chart 2.8.1). No migration, no new variable. The first
   preview of each step after the upgrade computes again, once.
   **New in 1.4.7:** images only (chart 2.8.2), and of the five only the interface
   behaves differently from 1.4.6. No migration, no new variable. The first preview of each step after
   the upgrade computes again, once.
   **New in 1.5.0 «Augustus»** (chart 2.9.0), the first release after the long-term support
   line: revisions 0043 to 0047 (the home page's layouts, the statistical models, their
   re-check, the Bayesian models and the cache of their compiled programs). Take the backup
   of step 2 before upgrading from 1.4: a migration of a minor release may do more than add,
   so going back to 1.4 means restoring it ([upgrading.md](upgrading.md#when-something-goes-wrong)). The statistical and Bayesian models are
   off until an administrator enables each group in **Administration → Statistical models**,
   and run only on Kubernetes with scripting on ([kind.md](kind.md), step 14). The first
   preview of each step after the upgrade computes again, once.
   **New in 1.5.1:** no migration (chart 2.9.1). The new variables are optional:
   `AI__MAX_RESULT_CHARS_FOR_MODEL` (how much of a long result the assistants' model is given)
   and the `DATA_API__XMLA_*` group, `dataApi.xmla` in the chart, which is off by default
   ([data APIs](../data-apis.md#pivot-tables-xmla)). The engine's image is the code of 1.5.0.
   **New in 1.5.2:** no migration (chart 2.9.3). The new variables are optional and for the
   external ClickHouse engine only: `CLICKHOUSE_EXTERNAL__MAX_MEMORY_USAGE` and
   `CLICKHOUSE_EXTERNAL__MAX_MEMORY_USAGE_FOR_USER`, `externalServices.clickhouse.maxMemoryUsage`
   and `maxMemoryUsageForUser` in the chart; 0, the default, sets no limit. Only the engine's
   and the interface's images differ from 1.5.1.
   **New in 1.5.3:** revisions 0048 to 0051 (chart 2.10.0), all additive with server defaults:
   the incremental datasources, the consumers of a stream (not usable yet: `streams.enabled`
   stays false and their image is not published), the trash and delete and insert by key. Take
   the backup of step 2 all the same. The new variables are optional: `TRASH__RETENTION_DAYS`
   (`trash.retentionDays`, 7; 0 turns the trash off) and `INGEST__MAX_PARTS` (64, also in
   Administration → Settings). Let every part reach 1.5.3 before using the new write modes
   (append and delete and insert into a datasource, delete and insert into a table): while a
   gateway, an engine or a worker of 1.5.2 still runs, such a run is refused or fails with a
   sentence and changes nothing.
   **New in 1.5.4:** revisions 0052 to 0058 (chart 2.11.0). Take the backup of step 2: revision 0058
   can stop the upgrade and rewrites the e-mails in lower case, which no rollback gives back.
   - **0052 (`flow_publish`)** gives every flow a published version equal to its current
     definition, so nothing changes in what runs. From then on **saving a flow no longer changes
     what runs**: the schedule, the flow groups, «Run now» and the API (`POST /flows/{id}/run-now`)
     run the published version. A script or a CI job that saves a flow through the API and then
     runs it must publish it first (`POST /flows/{id}/publish`), or the run is the old version (a
     flow never published answers 409). A rollback to 1.5.3 runs the drafts again, the changes
     nobody published included.
   - **0053 `flow_tests`, 0054 `flow_git`, 0055 `flow_git_follow`, 0056 `stream_events` and 0057
     `semantic_models`** only add tables and columns. Git stays off until an administrator
     configures it in **Administration → Git**; the semantic models are a work in progress, off.
   - **0058 stops the upgrade, listing them, when two accounts have the same e-mail but for upper case
     or blanks.** It merges nothing and changes nothing. Look for them before upgrading, in the
     metadata database:
     `SELECT lower(trim(email)), array_agg(id ORDER BY id), array_agg(email ORDER BY id) FROM users
     GROUP BY 1 HAVING count(*) > 1;`
     For each pair, delete the account that should not stay (**Administration → Users**) or change
     its address in SQL. With Helm, if it stops, the new pods stay in `Init:Error` (then
     `Init:CrashLoopBackOff`) while the old ones keep serving: correct the accounts and the pods try
     again. With Compose the `ai` service, which migrates the schema at its start, does not become
     healthy and the gateway waits for it: read `docker compose logs ai`.
   - **Single sign-on.** A new account is made from the `email` claim only when the identity
     provider declares it verified (`email_verified`), and an existing account is linked by its
     e-mail only then; a provider that sends no `email_verified` creates no account. Keycloak: tick
     **Email verified** on the users. Microsoft Entra ID, whose tokens have no `email`: set
     `OIDC__EMAIL_FROM_USERNAME=true` (`oidc.emailFromUsername`).
   - **New variables, all optional:** `SEMANTIC__PREVIEW_ENABLED` (`false`),
     `SEMANTIC__DATASET_MAX_ROWS` (1,000,000), `SEMANTIC__DATASET_SECONDS` (120);
     `OIDC__EMAIL_FROM_USERNAME` (`false`); `GIT__CA_FILE` (`git.caCert`), `GIT__ALLOW_HTTP` (`false`),
     `GIT__WRITER_ID`, `GIT__COMMITTER_NAME`, `GIT__COMMITTER_EMAIL`;
     `ENGINE__OUTPUT_ROW_GROUP_ROWS` (1,000,000), `ENGINE__PARQUET_CACHE_DIR` and
     `ENGINE__PARQUET_CACHE_MAX_BYTES` (`previewWorker.parquetCache.maxBytes`, 0 = off, in bytes). On
     an external ClickHouse two are **on** by default and touch only the semantic models:
     `CLICKHOUSE_EXTERNAL__MATERIALIZE_MODEL_MIN_ROWS` (200,000; it needs `CREATE`, and a refusal is
     skipped without an error) and `CLICKHOUSE_EXTERNAL__QUERY_CACHE_SECONDS` (30; servers 24.4 and newer).
   - **Behaviour for every installation.** On an external ClickHouse (23.6 or later) and on chDB, the
     queries run in UTC: `toDate`, `toYear` of a date-time, `today()` and `now()` in hand-written SQL
     move to UTC. A preview's label travels in the query id (`tab-prev:…`), no longer in
     `log_comment`. DuckDB writes its outputs in ZSTD with row groups of up to 1,000,000 rows: the
     writer holds a row group in memory outside DuckDB's limit, some 20 bytes a cell, so up to about
     200 MB.
   - **Images:** the usual five change; `tabularia-stream` is still not published.
   **New in 1.5.11:** no migration (chart 2.14.0). The new variables are set by the chart. Going back to
   1.5.10 needs nothing, unless Administration → Workers has set numbers: give them back to the chart there
   first. Only with `adminScaling.enabled`:
   - **Rights:** the orchestrator gets a Role in the release's namespace to list the pods and change their
     resources. Whoever runs the upgrade must be allowed to create it.
   - **Number of workers:** the chart no longer writes `replicas` in the worker Deployments without an
     autoscaler. A number given with `kubectl scale` goes back to the panel's, or to `replicaCount`.
   - **Memory of a worker from the panel:** it needs Kubernetes 1.34 or later. The most it may give is
     `panelMaxMemory` of each worker: set it to what your nodes can hold.
   **New in 1.5.10:** no migration and no new variable (chart 2.13.3, where only the images change). The
   memory of the external ClickHouse typed in the panel (Administration → Settings → ClickHouse) now wins
   over the environment's. Turn on «Save memory» in a flow once every worker runs the new image: an older
   one refuses the run.
   **New in 1.5.9:** no migration and no new variable (chart 2.13.2, where only the images change). It
   carries security corrections: upgrade when you can. 1.5.8 was never published: from 1.5.7 come here.
   - **Connections:** changing the host, port or user of a database, SMTP or S3 connection, or making its
     encryption weaker, needs the password typed again. A script that does it through the API without the
     password now gets a 422.
   - **Flow tests:** a test reads only what whoever runs it may read. One that names a datasource they
     cannot see fails for them and says so.
   - **Semantic models** (off by default): a model made materialized from this version on lets its runs write
     up to 8 aggregates by themselves; the ones there are stay as they were. Going back to 1.5.7 needs nothing
     for the rest, but 1.5.7 refuses a model that carries that switch, on or off: before going back set
     those models to **Live** and publish them.
   **New in 1.5.7:** no migration (chart 2.13.0); going back to 1.5.6 needs nothing.
   - **Administration → Monitoring** has a history on Kubernetes too, off by default: `monitoring.enabled`
     installs a store with a volume, `monitoring.queryUrl` names a Prometheus of yours
     ([Monitoring](../integrations/monitoring.md#kubernetes)). Turning it off again, or going back to a
     chart without it, deletes that volume.
   - The chart adds a Service, `<release>-tabularia-metrics`, for the orchestrator's metrics (port 9464).
   - New variables, which the chart and Docker Compose set by themselves: `MONITORING__QUERY_URL`,
     `MONITORING__METRICS_LISTEN`, `MONITORING__EXTRA_NAMESPACES`.
   **New in 1.5.6:** no migration and no new variable (chart 2.12.1, where only the images change); going
   back to 1.5.5 needs nothing. With an external ClickHouse server, do not wait: up to 1.5.5 the clean-up
   could drop a table of yours whose name begins with `_mv_` or `_mvs_` in Tabularia's database.
   **New in 1.5.5:** revision 0059 (chart 2.12.0), which only widens a column of the assistant's drafts.
   - **The workers' queue becomes three:** read «From 1.5.4 to 1.5.5» below before
     upgrading with a compose file or manifests of your own.
   - **Polars 2.2** (from 1.41), for the installations that allow the engine; DuckDB stays the default.
     No new variable: a sort, a join or an aggregation larger than the memory now spills in the
     worker's `/tmp`, within the same `TMP_SIZE_LIMIT` as DuckDB. A few results change, all listed in
     the changelog: look at the flows on Polars that use `%` or `//` on negative numbers, `round()` on
     a decimal, or a random sample.
   - **Several external ClickHouse servers:** optional, added in **Administration → Settings**. With one
     server nothing changes.
4. **SQL Server.** The published backend images no longer contain the SQL Server
   driver (since 1.1.1): it is Microsoft's, under Microsoft's licence, and an AGPL
   image cannot carry it. If you have SQL Server connections, build or extend the
   backend image with the driver **before** upgrading, and run that image for the
   engine API, both workers and beat — see [sqlserver.md](../sqlserver.md). Without
   it, those connections and their datasources fail with «the SQL Server driver is
   not installed», and nothing else is affected.

## Rollout order

**From 1.5.3 to 1.5.4:** the backup and the check of the e-mails above, then the migration step and
the rest together. A new gateway calls new endpoints of the engine (flow tests, semantic models):
until the engine and the workers have rolled, creating a test or asking a model may fail. With the
Compose stack of `infrastructure/`: `git pull`, then `docker compose up -d --build`.

**From 1.4.2, 1.4.3 or 1.4.4 to a later 1.4.x:** replace the images; nothing depends on the order.

**From 1.4.0 or 1.4.1 to 1.4.2:** the backup, then the migration step; nothing else
depends on the order.

**From 1.3.0 to 1.4.0:** copy `tabularia-gateway-go` into your registry if you use one,
then the migration step and the rest together. With Helm, `helm upgrade` does it: the
gateway and orchestrator pods change image, the AI service is a new Deployment. With the
Compose stack of `infrastructure/`: `git pull`, then `docker compose up -d --build`,
which builds the Go gateway and starts the `ai` service.

**From 1.2.2 to 1.3.0:** the migration step, then the engine API, the workers and beat,
then the gateways and orchestrators, the interface last: the new gateway calls the
engine's new endpoints (reports, dashboards, SQL on a connection, the SQL scripts'
exports), and until the engine and its workers have rolled those features may fail; the
rest of Tabularia goes on working. With Helm the pods roll together and this lasts
minutes: try the new features once the rollout has ended. With the Compose stack of
`infrastructure/`: `git pull`, then `docker compose up -d --build`; it also builds the
new `chart-renderer` service and runs `sampledb-init` again, whose image changed: the
sample data gains its dashboard and two reports, and nothing is duplicated. On kind, the
guide's step 13, «Run it again», does the same.

**From 1.2.1 to 1.2.2:** the migration step; nothing else depends on the order. An image
build that starts while the old orchestrator is still running fails with *Forbidden*
(its service account no longer creates builds): **Build again** once the upgrade is done.

**From 1.5.4 (or an earlier 1.5) to 1.5.5:** the workers' queue `celery` becomes three: `runs`,
`documents` and `maintenance`. The chart and the compose of `infrastructure/` have the two new
workers; **a compose file or manifests of your own must be changed before the upgrade**: the
run worker listens to `-Q runs,celery`, and two workers are added, `-Q documents` (with
`REPORTS__CHART_URL` and the chart service) and `-Q maintenance` (one copy, one process).
Without them no run starts, no report or export is made and nothing is cleaned up. The order
does not matter: what is queued waits for its worker, and what the old release had left in
`celery` is still executed. Going back to 1.5.4, let the queues empty first: its workers do not
read the new ones.

**From 1.2.0 to 1.2.1:** the migration step, then the engine API and the workers, then
the gateways and orchestrators: the gateway's scripting environments and Container
nodes call the engine's new `/scripts` endpoints. Nothing else depends on the order.

**From 1.1.x to 1.2.0:** the migration step, then **the workers, beat and the engine
API**, then the gateways and orchestrators, the interface last (revision 0013 above:
an old worker under a new gateway writes placeholders literally). With the compose of
`infrastructure/`: `docker compose up -d backend worker preview-worker beat`, then
`docker compose up -d` (its gateway applies the migrations when it starts). The rule
below, gateway first, is for an upgrade from 1.0.x.

1. **The gateway first (and the orchestrators), then the workers, then the
   engine API.** From this release the engine API answers only requests that
   carry the gateway's internal token: a new engine behind an old gateway
   refuses everything (401) until the gateway is upgraded, while an old engine
   simply ignores the token of a new gateway. Workers before the API, because a
   new API talking to an old preview worker cancels previews with a signal the
   old worker does not clean up after. With compose: `docker compose up -d
   gateway orchestrator`, then `docker compose up -d`; with Helm, see the chart
   README → Upgrades. **The interface last** when upgrading past 1.1.0: it signs
   in with a cookie an older gateway does not read.
2. **Recreate, do not restart, the beat and worker containers** (`docker compose
   up -d --force-recreate` or a rolling replacement of the pods): a restart
   keeps the old code and the old memory limits.
3. **Refresh the large datasources once** after the upgrade so their Parquet
   files are rewritten with the new row groups — and set **sort keys** on the
   columns people filter by (typically a date) while doing it. Until then those
   files keep their old layout and the old speed.

## After

1. Open the sign-in screen in the dark and light themes, sign in, check the
   version in the settings menu (it comes from the gateway, so it is the
   version actually running).
   Open **Your sessions** in the same menu: this browser is listed as «this
   device». Sign out, then press Back: the app must not come back.
2. Open a flow with a large source and click through five or six nodes
   quickly: the preview of the last node should appear, the others should be
   cancelled, nothing should hang.
3. Refresh a datasource, change page and come back: the spinner must still be
   there until the refresh ends.
4. Check the admin **Performance** page and the Grafana dashboard: the preview
   panels fill within a few minutes of use.
5. If the deployment uses the external ClickHouse: confirm no `_mv_…` tables are
   left on it (the sweep runs every 30 minutes and now runs even with
   materialization off).
6. **From 1.3.0.** The settings menu says 1.3.0 «Catone». Open **Analysis →
   Dashboards** and a dashboard (with the sample data, `Sample` → «Sales overview»):
   every tile shows numbers, a click on a bar filters the others, **PDF** downloads
   what is on the screen. Open **Analysis → Reports** and a report («Margin review»): its pages
   show with their charts (a report with charts that fails saying the chart service
   does not answer means the documents workers' `chart-renderer` sidecar (the run workers' up to 1.5.4), or the Compose
   service, is not running), and PDF and Excel download. Where an AI model is enabled, add an AI
   comment to a copy of a dashboard and **Try it**: a text marked as written by AI, or a
   line saying why there is none. Where scripting is on, open a notebook's app: it opens
   on the notebooks' own host. With the external ClickHouse before 25.3, run once the
   flows with a join and check what reads their output (above).
7. **From 1.4.0.** The settings menu says the release and «Romulus». On Kubernetes,
   `kubectl get pods` shows the gateway, the orchestrator and the `ai` pods `Running`;
   with the Compose stack, `docker compose ps` shows `gateway` and `ai` `(healthy)`.
   Ask the assistant a question where an AI model is enabled: the answer comes through
   the AI service. From 1.4.2 with scripting on, two `egress-proxy` pods run too.
8. **From 1.5.4.** The settings menu says 1.5.4. Open a flow: the editor says «Published».
   **Administration → Git** opens, off. **New** offers no «Semantic model» while the preview is off;
   switched on in **Administration → Settings** and the page reloaded, it does.
9. **From 1.5.5.** The settings menu says 1.5.5. Three kinds of worker run beside the previews' one:
   run a flow (the run workers) and download a report as PDF (the documents workers). One that stays
   waiting has no worker on its queue: see «From 1.5.4 to 1.5.5» above.

## Known limits to tell users

- Two people saving the same flow: last save wins. The editor says who else has
  it open; the version history keeps the overwritten work.
- CSV export stops at `EXPORT__MAX_ROWS` (5,000,000 by default). Excel export stops
  at 1,048,575 rows.
- The step cache in the editor materializes every intermediate step; on very
  large sources use the source node's development sample.
- The external ClickHouse has a memory ceiling of its own (7 GiB on the current
  instance): two heavy sorts over a 25M-row, 50-column table at once can hit it
  and fail with a clear error.
