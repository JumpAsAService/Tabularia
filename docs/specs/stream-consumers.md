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

Pieces 3 to 6 are specified here when `stream-connection` and `stream-service` are built: they
need the connection's shape and what the pod reports.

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
