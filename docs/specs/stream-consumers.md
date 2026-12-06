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
