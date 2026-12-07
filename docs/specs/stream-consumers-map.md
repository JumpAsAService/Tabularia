# Capability map: consumers from a stream

Status: **phase 0 of the spec-driven method, written on 2026-12-01 with the owner's eight
answers of that night («The owner's decisions»): the large choices are settled, and what is
still to be confirmed is in «Open questions».** It is
the map of the parts of what the owner asked for on 2026-12-01 («a simplified service to manage
the consumers from a stream such as Kafka»): the modules with their stable ids, their
dependencies and the order of construction, the large choices, what must be measured before a
module's spec. The owner asked for the perimeter and for the work to start the same night («let
us mark out the perimeter and start working on it»; «go ahead tonight»): each module is still
specified before it is built, by module id (`docs/specs/stream-<module-id>.md`).

Words, as in the other specs: **verified** = read in this repository's code on 2026-12-01;
**measured** = run and timed, with where; **assumed** = known from a system's documentation but
not run here, to be checked by the module that first depends on it.

## Objective

A **consumer** reads the messages of a topic and adds them, a small batch at a time, to a
datasource. The flows, the Viewer, the reports and the dashboards read that datasource like any
other: the stream becomes a table that is a few seconds or minutes behind.

Who uses it: whoever has a topic and wants its messages as rows, without writing a program.

Success: a consumer set up in a form, with no code; a datasource that grows as the messages
arrive; every message in it **once**, whatever is restarted or fails; a consumer that is behind,
stopped or refusing messages says so where it is managed; a topic of any size read with a memory
that does not grow with it.

## The owner's decisions (2026-12-01)

| Question | Decision |
|---|---|
| What a consumer is for | **Feeding a datasource.** Starting a flow on an event is not asked |
| How it runs | «As the data APIs and the XMLA endpoint: a configurable service **in Go**, always on» |
| Formats of a message | **JSON** for certain, and **Avro** with a schema registry; the registry, and the tools around it, «may be outside Tabularia» |
| Systems | **The Kafka protocol only**, with TLS and SASL |
| One service or many | **One pod for each consumer**, as a data API: made and watched by the orchestrator, with its own resources. Kubernetes only |
| New dependencies | **Approved**: a Kafka client in Go with no C library under it, a reader of Avro, and the Arrow library for Go (which the data APIs' module already uses), in a module and an image of their own. Their licences are quoted in the spec of the module that brings each |
| The migration | **Approved in advance**: the consumers' table and the one of their offsets and state. The spec of `stream-consumers` still says exactly what it adds before it is written |
| A message that cannot be read, or does not fit the columns | **Kept aside and the consumer goes on**: a second datasource of the rejected messages, each with its reason, its partition and its offset |
| Too many parts | **The consumer merges its newest small parts by itself**, when they pass a number chosen in its form, and leaves the large ones alone. The whole compaction, sorted, stays a Compact cell of a flow group |

## What exists (verified)

- **A datasource can be kept in parts**: several Parquet files and a list that names them; a
  refresh by append adds one part and writes the next list; a datasource moves onto a new list
  only in a transaction of the gateway, under the lock of «one writer of a datasource at a
  time», and only if it still points at the version the part was added to
  (`incremental-datasources-map.md`, `incremental-db-incremental.md`). A compaction writes the
  parts into one file. The most parts a writer leaves is a setting (64).
- **Every part is added by a run**: a task of the engine and a row of `runs`. Nothing adds a
  part without one.
- **The engine reads its sources itself and writes the Parquet**; the gateway never reads the
  storage, and no process but the engine holds the storage's credentials.
- **The data APIs are the one thing always on per object**: a Deployment for each, made and
  watched by the orchestrator every 30 seconds, in a namespace of its own; the pod holds no
  credential of the storage or of the database and asks the gateway for everything; a module
  and an image of its own (`gateway-go/dataapi`), with its licences listed. Kubernetes only.
- **No connection speaks Kafka.** A connection holds one encrypted secret (and, for SFTP, an
  encrypted key); its options (`extra`) are kept in clear.
- **No dependency of the product is a messaging client**: the engine has none in Python, the
  gateway none in Go (its Kubernetes and Valkey clients are written by hand).
- **The scheduler's step is one minute.** A Celery task lives an hour at most.

## The large choices

### One batch, one part; the offsets move with the datasource

A consumer gathers messages for a time or up to a number of rows (the consumer's own setting),
writes them as one Parquet file and adds it to the datasource as a part. **The position it read
up to (the offset of every partition) is written by the gateway in the same transaction that
moves the datasource onto the list with the new part.** So:

- a batch is in the datasource and its offsets are recorded, or neither: a service killed at any
  point starts again from the recorded offsets and writes the same batch again, which is added
  once;
- the offsets kept in the broker (a consumer group's) are not what decides: they are written
  after, for the tools that show a group's lag, and never read back.

Every row carries where it came from (`_partition`, `_offset`, the message's time and key): two
rows are never the same row, and a doubt about a duplicate is settled by a query.

### No run for every batch

A batch a minute is 1,440 rows of `runs` a day for one consumer. A batch is not a run: the
consumer keeps its state (the offsets, the last batch, the rows and the bytes of the day, the
last error) in rows of its own, and the Runs page shows a consumer's starts, stops and failures,
not its batches.

### The service writes the file, the engine adds it

The service writes the Parquet file itself, on its own disk, and uploads it with a link the
gateway asks the engine for (as a data API's pod downloads with one): it holds no credential of
the storage. Then it tells the gateway «this part, these offsets». The engine checks the part
against the datasource (its columns, from the part's footer) and writes the next list; the
gateway moves the datasource and the offsets. This is `stream-part-append`: an append of a file
that is already in the storage, beside the append of today, whose file is on the worker's disk.

### Too many parts, much sooner

A batch a minute reaches the ceiling of 64 parts in an hour, and a compaction as it is today
writes the **whole** table again. For a datasource that only grows, a whole rewrite every hour
is not affordable. So (the owner's decision) the consumer **merges its newest small parts** into
one when they pass a number (its own setting), leaving the large ones alone; the whole
compaction, sorted, stays a Compact cell of a flow group, for the night. It is the one thing
here that rewrites files without being asked each time: it is asked once, in the consumer's
form. To be measured before its spec.

### One pod for each consumer

As a data API (the owner's decision): a Deployment for each consumer that is on, made and
watched by the orchestrator in a namespace of its own, with the resources chosen for it; a
consumer that is paused has none. The pod holds no credential of the storage or of the catalog;
what it needs to reach the brokers and the registry it is handed by the gateway. One pod, never
two, reads a topic for one datasource: the offsets are the datasource's own, and a second reader
would write the same messages again. So a consumer is Kubernetes only, as the data APIs are.

### The columns are declared, not discovered at every message

The datasource's columns are fixed when the consumer is made: from a sample of the topic's
messages (JSON), which the person corrects in the form, or from the registry's schema (Avro). A
message that does not fit them does not change the datasource.

## Modules

| Module id | Responsibility | Depends on |
|---|---|---|
| `stream-part-append` | The engine adds a part that is already in the storage (columns checked from its footer, the next list written); a link to upload one. The gateway's commit of a batch: the datasource and the offsets in one transaction, under the lock of one writer, with no run | — (stands on `parts-write`, `parts-lifecycle`) |
| `stream-connection` | The connection «Kafka»: servers, TLS with an authority of one's own, SASL, the schema registry's address and credentials; its test; the list of topics; a sample of a topic's messages | — |
| `stream-service` | The Go service: reads a topic from the recorded offsets, decodes JSON, writes the batch's Parquet file, uploads it, commits it; holds back when the gateway does (a compaction running); reports its state and its lag | `stream-part-append`, `stream-connection` |
| `stream-consumers` | The object: where it is kept, its API and permissions, its form (topic, format, columns, batch) and its page (state, lag, last batch, start and stop), the datasource it feeds, lineage, audit | `stream-service` |
| `stream-compaction` | The newest small parts merged into one, by the consumer's own setting; the ceiling of parts for a datasource fed by a stream | `stream-part-append` |
| `stream-avro` | Avro in the registry's wire format: the schema read from the registry, a message of another version of the schema read by Avro's rules | `stream-service` |
| `stream-rejects` | A message that cannot be read, or does not fit the columns: kept aside with its reason, without stopping the consumer | `stream-service` |
| `stream-deploy` | The chart, Docker Compose, the configuration reference, the measures for Monitoring, the guide | all |

Built so far (2026-12-07): every module but `stream-avro` and `stream-deploy` (`stream-rejects` and `stream-compaction` built on 2026-12-07, before `stream-avro`, by the owner's decision: a consumer stopped by one message or by the ceiling of parts is not usable). Before that, `stream-part-append`; `stream-consumers` pieces 1 and 2; `stream-service`
piece 1; `stream-connection` (the owner chose, the same day, that the gateway itself tries a Kafka
connection, with the pods' library: `stream-connection.md`). On 2026-12-06: `stream-service`
pieces 2 and 3 (the program and its image) and `stream-consumers` piece 3 (the pod's
configuration and report).

Build order: `stream-part-append` → `stream-connection` → `stream-service` → `stream-consumers`
→ `stream-compaction` → `stream-avro` → `stream-rejects` → `stream-deploy`.

## Risks and what must be measured first

| Module | Risk | Measured before its spec |
|---|---|---|
| `stream-service` | A Go program that turns JSON into Parquet at the rate of a busy topic, within a small memory | **Measured, below** |
| `stream-part-append` | The transaction that moves the datasource is taken once a batch: its cost, and what waits behind the lock | The time of a commit with a compaction waiting; the smallest interval between batches that holds |
| `stream-compaction` | Merging the newest parts while batches keep arriving | The time and the disk of a merge of 32 parts of a minute each |
| `stream-consumers` | A datasource whose key changes every minute: the step cache, the row counts, and the Viewer's copy on an external ClickHouse, which is rebuilt whole at every new version (**verified** in the incremental map) | What a preview and the Viewer cost on a datasource that changes every minute; whether the copy must wait |
| `stream-avro` | Schemas that change in ways Avro's rules do not resolve | Nothing to measure: its spec says what is refused |
| `stream-deploy` | A service that needs the network of the brokers, which the chart's policy closes unless listed | A trial on the test cluster with a broker outside it |

### Measured on 2026-12-01: JSON messages into Parquet, in Go

A throwaway program with the three libraries proposed, on the development machine (an old
processor), against a broker of one node on the same machine: 300,000 messages of about 1 KB
(297 MB of JSON) on three partitions, read from the start, decoded into seven typed columns plus
the partition, the offset and the message's time, written with zstd in files of 60,000 rows,
8,192 rows built in memory at a time.

| Run | Rows a second | JSON a second | Peak memory |
|---|---|---|---|
| one processor | 164,000 | 162 MB | 174 MB |
| all processors | 163,000 | 161 MB | 146 MB |
| one processor, one file of 300,000 rows, Go's memory limit at 96 MiB | 136,000 | 135 MB | 117 MB |

What it says:

- **The service is not what limits a consumer**: one processor decodes and writes more than a
  hundred thousand messages a second. The time of a batch is the commit's.
- **Its memory is that of what it fetches and of the rows it has not yet written**, some tens of
  megabytes, not of the batch: the batch is on its disk. A pod of 256 Mi holds it.
- The files are read by Polars and by DuckDB with the types meant (whole numbers, text, floating
  point, booleans, a timestamp to the microsecond in UTC) and carry the statistics the engines
  prune by; no two rows have the same partition and offset.

Not measured: Avro; a broker over a real network, with TLS; messages of very different sizes; a
topic that is being written while it is read.

## Migrations

One is expected, in `stream-consumers`: the table of the consumers and the one of their offsets
and state. `stream-part-append` needs none (the offsets' table is made by the module that first
has a consumer; until then its tests carry the offsets in the request). It is the owner's to
approve, and its spec says exactly what it adds before it is written.

## Dependencies

Three libraries would enter the product, in a module and an image of their own (as the data
APIs'), none in the gateway or in the engine. Their licences are quoted from their own
repositories in the spec of the module that brings them, not here from memory. Each is the
owner's to approve.

| For | What |
|---|---|
| The Kafka protocol | a client written in Go, with no C library under it |
| Avro | a reader of Avro in Go |
| Parquet | the Arrow library for Go, which the data APIs' module already uses |

## Not now

- Starting a flow or a flow group when messages arrive.
- Writing to a topic (a producer; an Output of a flow to Kafka).
- Other systems than the Kafka protocol.
- Protobuf; a message that is text or CSV.
- Changes of a database read from its log (rows updated and deleted: a merge by key, which the
  incremental datasources do not have).
- A consumer of several topics, or a topic chosen by a pattern.
- Client certificates (mutual TLS), Kerberos, tokens of a cloud's identity.
- Keeping only the last N days of a stream (dropping the oldest parts).

## Open questions

Answered by the owner on 2026-12-01: the shape (a pod for each), the dependencies, the
migration, the rejected messages, the merge of the newest parts. Left:

1. **Avro and the registry**: read as «the registry is not Tabularia's: the connection holds its
   address and its credentials, and the pod must reach it». Is that what «it may be outside
   Tabularia» meant? (`stream-avro` is built on this reading; it is the sixth module, so the
   answer has time.)
2. **Where a new consumer starts**: from the oldest message kept, from now, or from a moment
   (proposed: a choice of the form, the oldest by default).
3. **When it is released**: after the incremental datasources (1.5.3), as a release of its own?
