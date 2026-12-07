# Spec: the consumers of a stream (`stream-consumers`)

Status: **written on 2026-12-01. Its migration was approved in advance by the owner the same
night; what it adds is said below, exactly («The migration»). Pieces 1 and 2 are the ones built
first, out of the map's order, because the service cannot be tried without them; the others
follow `stream-connection` and `stream-service`.** A module of
`docs/specs/stream-consumers-map.md` (**the map**); it stands on `stream-part-append.md`. Where
this spec says nothing, the map holds. Words as there: **verified**, **measured**, **assumed**.

## Objective

A **consumer** is an object of a folder: a topic of a Kafka connection, how its messages become
rows, and the datasource they are added to. While it is on, a pod of its own reads the topic and
commits a batch at a time; the gateway moves the datasource and the consumer's offsets together.

Who uses it: whoever may edit a folder and connect to a Kafka connection.

Success: a batch is in the datasource and its offsets are recorded, or neither, whatever is
killed at whatever point; two pods of the same consumer cannot both add the same messages; a
batch that was begun and never committed leaves nothing in the storage; a consumer that is
paused, or whose datasource is being compacted, makes its pod wait and loses nothing.

## Decisions

| Topic | Decision |
|---|---|
| What a consumer feeds | **A datasource of its own**, made with it, of kind `stream`: nothing else writes it. It is read like any other; it cannot be refreshed or synced (it has no source to read again), and it can be compacted |
| One batch, one part | A batch is one Parquet file, added as a part (`stream-part-append`). Its rows carry `_partition`, `_offset`, `_timestamp` and `_key` after the declared columns |
| The offsets | **The catalog's, not the broker's**: one row a partition, moved in the transaction that moves the datasource. A pod starts from them. The broker's group offsets are written after, for the tools that show a lag, and are never read back |
| A batch that repeats | A commit says the offsets it started from. They must be the ones recorded: otherwise it is refused as **stale**, and the pod starts again from the recorded ones. So a batch committed twice, or by a pod that should no longer be there, is added once |
| No run for a batch | A batch is not a row of `runs`. The consumer's state keeps the totals and the last batch |
| One writer at a time | A commit takes the lock every writer of a datasource takes, and is refused as **busy** while a compaction of the datasource runs: the pod keeps its file and tries again |
| A batch begun and never committed | When a batch is begun, the gateway queues its part and its list for deletion, some hours away. The commit removes them from the queue in its own transaction. A batch that is never committed is deleted by the sweep of always; one committed after its hour is refused as **expired**, before the sweep can take a part that is live |
| The pod's secrets | The connection's password and the registry's reach the pod in a Secret of its own, made by the orchestrator, never in an answer of the gateway |
| Permissions | To make or change a consumer: EDIT on its folder and CONNECT on the connection's. To turn it on and off: RUN on its folder. To read its datasource: as any datasource |

## The migration

`gateway/app/db/migrations/versions/0049_stream_consumers.py`, one revision, additions only:
three tables, empty, which only the Go gateway reads and writes.

**`stream_consumers`**: the object.

| Column | Type | What it is |
|---|---|---|
| `id` | integer, key | |
| `name` | text, ≤ 200, unique in its folder | |
| `description` | text, `''` | |
| `project_id` | → `projects`, indexed | the folder |
| `creator_id` | → `users`, CASCADE, indexed | a deleted creator takes their consumers with them, as with the data APIs |
| `connection_id` | → `connections`, RESTRICT, indexed | the Kafka connection: it cannot be deleted while a consumer reads through it |
| `topic` | text, ≤ 249 | |
| `format` | text, ≤ 16 | `json` or `avro` |
| `columns` | text (JSON), `'[]'` | the declared columns: `[{name, type, path}]` |
| `settings` | text (JSON), `'{}'` | the batch (seconds, rows), where a new consumer starts, when its newest parts are merged |
| `runtime` | text (JSON), `'{}'` | the pod's processor and memory |
| `state` | text, ≤ 16, `'draft'` | `draft`, `active` or `paused` |
| `datasource_id` | → `datasources`, RESTRICT, nullable, indexed | the datasource it feeds: it cannot be deleted while the consumer exists |
| `pod_token_hash` | text, ≤ 64, nullable | sha-256 of the pod's token, set when it is turned on |
| `created_at`, `updated_at` | timestamps | |

**`stream_offsets`**: where a consumer has read up to. Key: (`consumer_id`, `partition`).

| Column | Type | What it is |
|---|---|---|
| `consumer_id` | → `stream_consumers`, CASCADE | |
| `partition` | integer | |
| `next_offset` | bigint | the first offset not yet in the datasource |
| `updated_at` | timestamp | |

**`stream_status`**: what is known of a consumer now. Key: `consumer_id`.

| Column | Type | What it is |
|---|---|---|
| `consumer_id` | → `stream_consumers`, CASCADE | |
| `batches`, `rows` | bigint, `0` | the totals since it was made |
| `last_batch_at` | timestamp, nullable | |
| `last_batch` | text (JSON), `'{}'` | the last batch: its rows, its bytes, its offsets |
| `report` | text (JSON), `'{}'` | what the pod last said of itself: its lag by partition, its last error |
| `reported_at` | timestamp, nullable | |
| `cluster` | text (JSON), `'{}'` | what the orchestrator last saw of its pod |
| `checked_at` | timestamp, nullable | |

No existing table changes. A datasource fed by a consumer has `kind = 'stream'`, a value, not a
column. `SchemaRevision` goes to `0049`.

## A batch

Two calls of the pod, with its token.

**Begin.** `POST /internal/stream-consumers/{id}/batches` → `{batch, upload_url, expires_in}`.
The gateway makes the keys of the batch (`runlaunch.ManifestKey` of the datasource: `batch` is
that list's name), queues the part and the list for deletion `streamBatchHours` away (6), and
asks the engine for the link to upload the part. Refused when the consumer is not active (409,
`paused`).

**Commit.** `POST /internal/stream-consumers/{id}/batches/{batch}/commit` with `{rows, from:
{partition: offset}, to: {partition: offset}}`, `from` the offsets the batch started at and `to`
the first ones after it. In one transaction:

1. the datasource's place in line (the advisory lock of one writer); a compaction of it still
   running → **409 `busy`**;
2. the consumer, locked; not active → **409 `paused`**;
3. the batch's two rows in the deletion queue, locked: gone, or due within ten minutes → **409
   `expired`** (the pod begins another batch and uploads again);
4. the offsets recorded, for every partition of `from`: not the ones the batch started at →
   **409 `stale`**, with the recorded ones (a partition with no row yet is at the consumer's
   start);
5. the engine adds the part (`POST /files/append-part`) to the version the datasource points at
   now; a refusal (other columns, too many parts) → **422** with its sentence, and nothing moves;
6. the datasource moves onto the new list (`key`, `rows`, `columns`, both dates); the offsets
   move to `to`; the batch's two rows leave the deletion queue; the list before, when there was
   one, is queued as an object; the totals and the last batch are written.

The answer: `{rows, parts, offsets}`. A transaction that fails after the engine wrote the list
leaves the batch's rows in the deletion queue: the list and the part are deleted in their hour.

Every 409 carries the recorded offsets, so the pod always knows where the datasource is.

## Pieces

1. **The migration and the models** (the three tables).
2. **A batch**: begin and commit, in `gateway-go/internal/streams`, with the pod's two routes.
3. The pod's other two routes: its configuration (the topic, the columns, the settings, the
   recorded offsets, whether it is on) and its report.
4. The object's API: make, read, change, delete, turn on and off; the datasource made with it.
5. The orchestrator's loop: the Deployment, the Secret and the NetworkPolicy of every consumer
   that is on; the pod's state.
6. The form and the page; lineage; audit; the guide.

Pieces 4 to 6 are specified here when piece 3 and the program of `stream-service` are built:
they need what the pod reports.

## Piece 3: the pod's configuration and its report

Written on 2026-12-06, with `stream-connection` built. Two more routes of the pod, with its
token, Go only, beside a batch's two.

**The stored settings.** `stream_consumers.settings` holds `{batch_rows, batch_seconds, start,
start_at}` (and, with `stream-compaction`, its own). Read leniently, as a connection's options:
a value missing or out of bounds takes its default.

| Key | Values | Default |
|---|---|---|
| `batch_rows` | 1 – 1,000,000 | 100,000 |
| `batch_seconds` | 5 – 3,600 | 60 |
| `start` | `earliest`, `latest`, `time` | `earliest` |
| `start_at` | an RFC 3339 moment, for `time` (without one, `earliest`) | — |

**The configuration.** `GET /internal/stream-consumers/{id}/config` →

```json
{"state": "active", "revision": "<sha-256, hex>", "topic": "orders", "format": "json",
 "columns": [{"name": "id", "type": "integer", "path": "id"}],
 "batch": {"rows": 100000, "seconds": 60}, "start": {"where": "earliest", "at": null},
 "group": "tabularia-stream-12",
 "connection": {"servers": ["broker:9092"], "security": "sasl_tls", "mechanism": "PLAIN",
                "username": "app", "verify_tls": true, "ca_cert": ""},
 "offsets": {"0": 1200, "1": 1185}}
```

- `connection` is the consumer's Kafka connection read as the gateway reads it to test it
  (`kafkaconn.ParseOptions`): never its password, which the pod has from its Secret.
- `group` is `tabularia-stream-<id>`, the broker's group the datasource's offsets are written to
  for the tools that show a lag.
- `revision` is the sha-256 of everything above but `state`, `revision` and `offsets`: what the
  pod reads with. A pod whose revision is not the gateway's reads its configuration again.
- A consumer whose connection is not of the kind `kafka` (it can only be by an edit of the
  catalog) is answered 409 with its sentence; one whose columns are not a list, 409 too: the pod
  says it in a report and waits. That report is kept, and answered with the state and no
  revision.

**The report.** `POST /internal/stream-consumers/{id}/report`, at most 1 MB, every 30 seconds
and at a change of what the pod is doing (not more often than every 5):

```json
{"doing": "reading", "waiting": "", "error": "",
 "stopped": {"partition": 2, "offset": 881, "reason": "…"},
 "lag": {"0": 0, "1": 12}, "batches": 40, "rows": 412000, "last_batch_at": "…",
 "pod": "<the pod's name>", "version": "1.5.3", "started_at": "…", "revision": "…"}
```

- `doing` is one of `starting`, `reading`, `committing`, `waiting`, `stopped`, `paused`; the
  texts are cut to 2,000 characters; at most 10,000 partitions in `lag`. Anything else is a 422.
- It is kept as the pod sent it, checked, in `stream_status.report` with `reported_at` (the row
  made when missing). `batches` and `rows` there are the pod's since it started; the consumer's
  totals stay the commits'.
- The answer is `{state, revision}`: the pod's poll as well, so nothing else is asked every half
  minute.

What a consumer's page shows of it, and when a report is old enough to say the pod is gone, is
piece 6's.

## Piece 4: the object's API

Written on 2026-12-06, after piece 3. Routes of the Go gateway only, with a person's session.

| Topic | Decision |
|---|---|
| Where | On Kubernetes only, as the data APIs (the scripting environments' criterion: their namespace and registry). Elsewhere a consumer can be made, listed and edited (a draft), and turning one on answers 409 «Consumers of a stream need Kubernetes». No new setting of the installation |
| Routes | `GET /stream-consumers` (every one the person sees), `GET /projects/{project_id}/stream-consumers`, `POST /projects/{project_id}/stream-consumers`, `GET`, `PATCH`, `DELETE /stream-consumers/{consumer_id}`, `POST /stream-consumers/{consumer_id}/start`, `POST /stream-consumers/{consumer_id}/stop` |
| Who | VIEW on its folder sees it. EDIT on its folder makes, edits and deletes it, with CONNECT on the folder of the connection it names (when made, and when the connection changes). RUN on its folder starts and stops it. An observer only sees |
| Making one | `{name, description, connection_id, topic, format, columns, settings, datasource_name}`. In one transaction: the datasource, of kind `stream`, in the same folder, named `datasource_name` (the consumer's name when not given), with no data yet (`key` empty) and the person as its owner; the consumer, `draft`, pointing at it. A name already taken in the folder, of a consumer or of a datasource: 409 |
| Its checks | `name` 1 – 200 characters; `description` at most 2,000; `topic` 1 – 249 characters of `a-z A-Z 0-9 . _ -`; `format` `json` (`avro` answers 422 «comes with Avro»); `columns` 1 – 500 of `{name, type, path}`: a name of 1 – 128 characters, not beginning with `_`, once (its case aside: the engines do not tell `id` from `ID`); a type of the pod's (`text`, `integer`, `number`, `boolean`, `timestamp`, `timestamp_ms`, `date`, `json`); a path of at most 10 keys joined by dots, none empty (empty: the name, held to the same rule), kept trimmed; `settings` as piece 3 says, but strictly (a value out of bounds is a 422, not its default); the connection, of the kind `kafka` |
| Editing | `PATCH` with any of the fields above. The name, the description and the settings at any time (a pod that is on reads them at its next report). The topic, the connection, the format and the columns **only while the consumer has read nothing** (no offset recorded, its datasource without data): afterwards 409 «The consumer has read from its topic: its topic, connection and columns stay as they are». And **only while it is not on** (409 «Stop the consumer before…»): a pod may be writing its first batch with what it read before, which would be committed from the old topic, with the old columns. The datasource is renamed on its own page |
| Starting | `draft` or `paused` → `active`, with valid columns and a Kafka connection; the pod's token is forgotten (`pod_token_hash` empty): the orchestrator makes a new one with the pod (piece 5), and a pod of before is refused from then on. Already `active`: the same answer, nothing changed. Two starts at once change it once (the second finds it on) |
| Stopping | `active` → `paused`; any other state: 409 |
| Deleting | Into the trash (a kind of its own, `stream_consumer`): the consumer, its offsets and its status leave and come back together. **Its datasource stays**, with its rows: nothing feeds it any more. A consumer restored comes back `paused`, with no token; one whose datasource or connection was deleted meanwhile is restored after them («restore it first», the trash's rule) |
| What it holds | A datasource fed by a consumer cannot be deleted: 409 «The datasource is fed by the consumer 'x': delete it first». A connection a consumer reads through: 409, its consumers named. In both, a consumer in a folder the person cannot see is counted, not named. A folder with a consumer: 409 «The folder contains consumers of a stream: move or delete them first». A deletion takes the datasource's line and then the consumer, in the order a commit takes them |
| The answer | `{id, name, description, project_id, state, topic, format, columns, settings, connection: {id, name}, datasource: {id, name}, creator, created_at, updated_at, has_read, status: {batches, rows, last_batch_at, last_batch, reported_at, report, offsets}, can_edit, can_run, on_kubernetes}`; the lists, the same without `status.last_batch` and `status.offsets`. The name of the connection, and of the datasource, is null to whoever may not read its folder |
| Audit | `stream_consumer.create`, `.update` (the fields changed), `.delete`, `.start`, `.stop` |
| Not here | Moving and copying a consumer; its versions; lineage (piece 6) |

## Piece 5: the orchestrator's loop

Written on 2026-12-06, with the owner's decision of the same day on the installation's new
settings («as the data APIs»). It follows the data APIs' reconcile loop
(`api/jobs_data_apis.go`, `dataapis/cluster.go`) wherever this says nothing.

| Topic | Decision |
|---|---|
| The settings | Read by the Go gateway only (`internal/config/config_jobs.go`), set by the chart: `STREAM__NAMESPACE` (the scripts' namespace when empty), `STREAM__IMAGE`, `STREAM__IMAGE_PULL_POLICY` (`IfNotPresent`), `STREAM__IMAGE_PULL_SECRETS`, `STREAM__GATEWAY_URL` (`NOTEBOOKS__GATEWAY_URL` when empty), `STREAM__NETWORK_POLICY` (on), `STREAM__NETWORK_POLICY_EGRESS` (a JSON list of egress rules). No `…_ENABLED`: the chart sets `STREAM__IMAGE` only with `streams.enabled`, and a consumer runs only where it is set |
| Where they come from | The chart's section `streams` (`enabled: false`, `namespace`, `networkPolicy: {enabled, brokerEgress, extraEgress}`) and `image.stream` (`tabularia-stream`). The orchestrator gets a Role of its own in the namespace (Deployments, Secrets, NetworkPolicies: get, list, create, patch, delete; pods: get, list), **with `streams.enabled` off too** (in the scripts' namespace), so that a loop switched off removes what is left; the gateway gets none of its own. In the scripts' namespace the users' code policy (`scripts.blockTabularia`) leaves the consumers' pods out, as the data APIs': policies add up, and it would open them |
| Where a consumer runs | Kubernetes with the scripting environments (piece 4's criterion) **and** `STREAM__IMAGE` set. Otherwise starting one answers 409 «Consumers of a stream need Kubernetes, with streams switched on in the chart (streams.enabled)», and `on_kubernetes` is false |
| What a consumer has | **Active**: a Secret, a Deployment of **one** pod (strategy `Recreate`: never two at once, the offsets make a second one useless) and, with the policies on, a NetworkPolicy. **Draft or paused**: nothing; its objects are removed. Deleted, or its objects labelled for a consumer the catalog no longer has: removed |
| The names | `<release>-stream-<id>` (cut to 63), labels `app.kubernetes.io/instance=<release>`, `app.kubernetes.io/component=stream-consumer`, `tabularia.org/stream-consumer=<id>` |
| The Secret | `pod-token` and `password` (the connection's, decrypted by the gateway; empty without SASL). The token is made here, at the first round after a start (the route forgets the one before), its sha-256 in the catalog; one whose Secret is gone, or holds another token, gets a new one. A password changed in the connection is put in the Secret at the next round |
| The pod | The image, `STREAM__CONSUMER_ID`, `STREAM__GATEWAY_URL`, the token and the password from the Secret, `/data` an emptyDir; non-root (10001), read-only root, no capabilities, no service account token; `terminationGracePeriodSeconds` 90. An annotation, a fingerprint of the token and the password together, restarts it when either changes |
| Its resources | From `stream_consumers.runtime` (`{cpu, memory, disk}`), each missing or not a quantity taking its default: `500m`, `256Mi` (requests and limits; the measured peak is about 150 MB), a disk of `2Gi`. Its editing is an administrator's, later (as the data APIs' runtime); not here |
| The NetworkPolicy | In: nothing. Out: DNS, the gateway's pods (as the data APIs'), the object storage (as the data APIs'), and the brokers: `streams.networkPolicy.brokerEgress`, by default any address on the ports 9092, 9093, 9094 and 9096 (the usual ones of Kafka, and SASL/SCRAM on some managed services); an installation lists its brokers there to close it, and adds what else with `extraEgress` |
| What it keeps of the cluster | `stream_status.cluster` and `checked_at`: `{wanted, ready, pod: {name, phase, ready, restarts, reason}, error}`, written every round for every active consumer |
| The round | Every 30 seconds in the orchestrator, one at a time across them (the session advisory lock 7402160); where consumers cannot run, it returns at once; with `STREAM__IMAGE` empty it removes what is left, and the pods' routes refuse every token (a pod left over cannot go on writing). It removes a consumer's pod before its policy and its Secret (a pod that is stopping keeps both), and gives a token only to a consumer that is still on |
| Not here | The image in the release and the CI, the chart's documentation page beyond its values (`stream-deploy`); the page (piece 6) |

## Piece 6: the form, the page, lineage, the guide

Written on 2026-12-07, after piece 5. What a person sees of a consumer: everything piece 4's API
and piece 5's status already hold, shown; nothing new is stored but what «The Runs page» says.

| Topic | Decision |
|---|---|
| Where it is made | A folder's **New** menu in Explore gets **Stream consumer** (with EDIT on the folder). The consumer is listed in its folder with its icon (`RadioReceiver`) and its state, found by the search, and opened at `/stream-consumer?id=<id>` |
| The form | One form makes and edits it. Name and description; the **connection**, among the Kafka connections the person may connect with; the **topic**, from the connection's list (`POST /connections/{id}/kafka/topics`) or typed; the format, JSON (Avro shown, off, «comes with Avro»); **Read a sample** (`…/kafka/sample`, 20 messages, the oldest or the newest) shows the messages and **proposes the columns** the sample answers, which the person corrects in a table (name, type, path; add, remove, move); the batch (rows, seconds) and where to start (the oldest, the newest, a moment), under «Batch and start»; the datasource's name, when made. The topic, the connection, the format and the columns are shown locked, with piece 4's reason, once the consumer has read or while it is on |
| The page | The state and its actions: **Start** and **Stop** (RUN), **Edit** (EDIT), **Delete** (into the trash). What the pod reports: what it is doing, its error, where it stopped (partition, offset, reason), the lag (the total, and each partition's), the batches and rows since it started, the last batch (when, rows, bytes); the consumer's totals; the datasource, linked; the offsets per partition. A consumer that is on and whose last report is older than **2 minutes** (4 reports) says «No news from the consumer's pod since …». Without Kubernetes (`on_kubernetes` false) the page says why it cannot be started. Read again every 10 seconds while the page is visible |
| Lineage | On the lineage page: the Kafka connection → the consumer (`stream:<id>`, type `stream_consumer`, its topic and state in its `meta`) → its datasource, and from there what already reads the datasource. The topic is the consumer's, not a node of its own: one topic read by two consumers is two lines from the same connection |
| The Runs page | A consumer's **starts, stops, failures and recoveries** (the map's «No run for every batch»), not its batches, in a list of their own beside the runs. Migration 0056 (approved by the owner on 2026-12-07): `stream_events` `{id, consumer_id, kind, source, actor_id, detail, at}`. A start and a stop are written by their routes, with who. A **failure** is written when a source turns from well to failing, a **recovery** when the failing source is at work again: the source `pod` is its report (failing: an error, or where it stopped; at work: reading or committing), the source `cluster` the orchestrator's look (failing: the status's error, a pod that cannot start; at work: the pod ready). A pod failing for hours is one row; a start or a stop begins afresh (a failure before a stop is closed by it), and nothing is written for a consumer that is not on. The source `merge` is a merge of its small parts that failed (`stream-compaction.md`). Kept 90 days, removed by the orchestrator's loop; they go into the trash with the consumer. Routes: `GET /stream-events` (`kind`, `q`, `limit`, `offset`; the consumers of the folders the person reads) and `GET /stream-consumers/{id}/events` (`limit`) |
| The guide | `docs/capabilities/streams.md`: a consumer from a Kafka topic to a datasource, made in the form, its page, what to do when it stops; linked from the connections' guide and the site's menu |
| Not here | Avro (`stream-avro`); the image in the release and the CI, Docker Compose (`stream-deploy`); merging the small parts (`stream-compaction`) |

Tests: the form's helpers (the columns proposed and corrected, the locked fields, the settings
sent back unchanged) and the page's (the pod gone, the lag) in the frontend's unit tests; the
lineage graph's nodes and edges in Go; on the test cluster with the trial broker, in Chrome and
Firefox: made from a sample, started, rows in the datasource, stopped, edited, deleted and
restored.

## Where the code goes

```
gateway/app/db/migrations/versions/0049_stream_consumers.py
gateway/app/models/stream_consumer.py          the three tables, for the migrated schema
gateway-go/internal/streams/                   batch.go (begin, commit), store.go, their tests
gateway-go/internal/api/stream_pods.go         the pod's routes
gateway-go/internal/db/db.go                   SchemaRevision
```

## Testing strategy

- Go, on the real schema (`gateway-go/scripts/test.sh`), the engine stood in by a server that
  answers as `append-part` does:
  - a begun batch queues its two keys; a commit moves the datasource, the offsets and the
    totals together and empties the queue of the batch; the list before is queued as an object;
  - the first batch of a consumer makes its datasource's first version;
  - a commit from other offsets than the recorded ones is `stale` and changes nothing; the same
    commit sent twice is added once;
  - a commit while a compaction runs is `busy`; of a paused consumer, `paused`; of a batch whose
    rows left the queue, or are about to, `expired`; each changes nothing;
  - the engine's refusal is the pod's 422 and changes nothing, and the batch stays queued for
    deletion;
  - a token of another consumer is refused.
- The Python gateway's `test_migrations.py`: the models and the revisions agree.
- Live, with `stream-service`: a pod killed between its upload and its commit, and between its
  commit and the answer, adds every message once.

## Boundaries

- Always: move the offsets and the datasource in one transaction; answer a refused commit with
  the recorded offsets.
- Ask first: another migration; a new setting of the installation.
- Never: trust the broker's offsets; let a pod choose a key; add a part outside the lock of one
  writer; hand a secret to a pod in an answer.

## Open questions

None for pieces 1 and 2.

## As built (2026-12-01)

Pieces 1 and 2.

- The revision and the models, checked against each other on an empty database.
- `gateway-go/internal/streams`: `Begin`, `Commit`, the pod's token (`tsp_…`, kept as its
  sha-256). The commit's steps are the ones above, in that order.
- **The same commit sent twice** (the pod did not hear the answer) is answered `expired`, not
  `stale`: its rows have left the deletion queue, which is looked at first. Either way the answer
  carries the recorded offsets, which are the batch's own end: that is how the pod knows the
  batch is in.
- The two routes are Go only (`internal/server/go_only_routes.go`).
- Tests: `gateway-go/internal/streams/batch_test.go`, on the real schema.

## As built (2026-12-06)

Piece 3.

- `gateway-go/internal/streams/pod.go`: `ParseSettings`, `ConfigOf` (the revision is the
  sha-256 of the configuration's JSON without the state, the offsets and itself), `Report.Check`,
  `SaveReport`. The two routes in `api/stream_pods.go`, Go only.
- Tests on the real schema: the settings' bounds; the connection read without its password,
  the user only with SASL; the revision moved by the columns, the settings, the topic and the
  servers, not by the state or the offsets; a connection of another kind and columns that are
  not a list, said; a report checked, cut, kept without touching the commits' totals, answered
  with the state and the revision; the routes open only to the consumer's own token.
- On the test cluster with the program of `stream-service` piece 2 (there, «As built»).

Piece 4.

- `gateway-go/internal/streams/object.go`: the checks (`CheckName`, `CheckTopic`, `CheckFormat`,
  `CheckColumns`, `CheckSettings`), the rows (`Load`, `In`, `Insert` with its datasource,
  `Update`, `SetState`, `HasRead`, `StatusOf`), who holds what (`FeedersOf`, `ReadersOf`).
  `gateway-go/internal/api/stream_consumers.go`: the eight routes, Go only.
- The trash: the kind `stream_consumer` (its offsets and its status kept with it; restored
  `paused`, with no token, by a tidy statement). The kinds `connection`, `datasource` and
  `folder` now refuse their deletion under a consumer, with the consumer named (they were held
  only by the database's RESTRICT, with no row possible until now).
- The frontend, only what the trash and the audit need: the kind's label in five languages and
  its icon (`RadioReceiver`), the five audit actions. The consumers' page is piece 6.
- Tests on the real schema, through the routes as the server mounts them: made with its
  datasource (kind `stream`, empty, the person's), the names taken (the consumer's, the
  datasource's); every check; who may do what (a viewer, an outsider, a connection whose
  folder the person may not connect with); the topic, the connection and the columns fixed
  once an offset is recorded, the rest editable; started (the token forgotten), started again
  (nothing), stopped, refused without columns, with a connection no longer Kafka, without
  Kubernetes; deleted with its offsets and status and restored paused, the trash on and off;
  its datasource, its connection and its folder not deleted under it.
- **The review** (2026-12-06, before the commit) found, and it was mended: the fixed fields
  could change while the pod wrote its first batch with the old ones (now refused while the
  consumer is on); a deletion locked the consumer's rows in the other order from a commit's and
  could deadlock with one (now the datasource's line, then the consumer, as a commit); the
  names of a connection and a datasource the person may not read were shown, and the refusals
  named consumers of folders the person cannot see (now null, and counted); a column's path was
  checked trimmed and kept as sent, and a name used as its path was not checked; two columns
  differing only by case passed; a start or a stop overtaken by another request, or by a
  deletion, answered 500 (now the consumer as it is, or 404); a moment to start from with a
  fraction of a second came back without it, and a page sending the settings back changed them.

Piece 5.

- `gateway-go/internal/config/config_jobs.go`: `StreamPods`, the seven `STREAM__*` settings.
  `gateway-go/internal/streams/cluster.go`: the Secret, the Deployment, the NetworkPolicy, the
  runtime's defaults, the status the page reads. `gateway-go/internal/api/jobs_streams.go`: the
  loop (job `stream_consumers_loop`). Piece 4's `on_kubernetes` and its start now ask for
  `STREAM__IMAGE` too.
- The chart: `streams` and `image.stream` in `values.yaml`; `templates/streams.yaml` (the
  orchestrator's Role in the namespace); `tabularia.streamEnv` on the gateway's and the
  orchestrator's containers. The data APIs' egress to the gateway and the storage is now one
  define, `tabularia.podsBaseEgress`, which both use: with `streams.enabled` off the chart
  renders as before but for the orchestrator's Role in the scripts' namespace (the review's). `docs/configuration.md` has the seven settings.
- Tests: the objects without a cluster (one pod, `Recreate`, no secret outside the Secret, the
  fingerprint following the token and the password, the policy); the loop on the real schema
  against a namespace kept in memory (a draft has nothing; a start makes the three objects with
  a token the catalog knows and the password; a second round rotates nothing; a password
  changed reaches the Secret and restarts the pod; a stop removes everything and empties the
  status; a start again gets a new token; an orphan is removed; without the image everything
  is removed; what the cluster refuses, and a password the key cannot read, are kept for the
  page).
- **On the test cluster** (kind, three nodes, Calico enforcing the policies), with the chart's
  Role and settings applied by hand (rendered by `helm template` with the test cluster's
  values) and the trial broker: a consumer started had its Secret, its Deployment and its
  NetworkPolicy within a round, and its pod read 30 messages of three partitions through the
  policy (the gateway, the object storage outside the cluster, the broker on 9092); stopped,
  everything was removed and its last report said `stopped`; started again, a new token, and
  15 more messages read: 45 rows, none twice.
- **The review** (2026-12-06, before the commit) found, and it was mended: the users' code
  policy of the scripts' namespace took the consumers' pods in too, which opened them to the
  internet (policies add up) or, with their own policy off, cut them off the gateway; switching
  `streams.enabled` off took the orchestrator's Role away with the image, so its pods were left
  running and writing (now the Role stays, the loop removes them, the pods' routes refuse);
  the objects of a consumer stopped were removed Secret first; a namespace of their own was
  not made when it was the data APIs' while those were off; a pod's reason could begin with
  «: »; a status written for a consumer deleted during the round ended the round; a token
  could be made for a consumer stopped during the round; the disk's limit left no room for the
  logs (now 256Mi more); the brokers' default ports gained 9096.
