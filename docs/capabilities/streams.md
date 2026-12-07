# Consumers of a stream

A **consumer** reads the messages of a Kafka topic as they arrive and adds them, a batch at a
time, to a **datasource**: the flows, reports, dashboards and data APIs read that datasource as
they read any other, and see the new rows a minute or so after they were sent. It is made in a
form, with no code: which topic, and which field of a message goes into which column.

The topic lives in a Kafka cluster **outside Tabularia**, reached through a
[Kafka connection](../connections/kafka.md). Tabularia only reads it.

## At a glance

| | |
|---|---|
| Where | A folder in Explore, **New → Stream consumer** |
| What it reads | One topic of a Kafka connection, its messages as JSON objects |
| What it writes | Its own datasource, made with it, which grows by one part a batch; and a second one, `<name> – rejected`, for the messages that do not fit its columns |
| A batch | Every 60 seconds or 100,000 messages, whichever comes first (both can be changed); one file of the datasource, the newest small files merged by the consumer itself ([below](#many-small-parts)) |
| Where it runs | A pod of its own on Kubernetes, started and stopped from its page |
| What happens to it | Its starts, stops, failures and recoveries on the **Runs** page, under **Stream consumers** |
| Permissions | EDIT on the folder to make and change it, with CONNECT on the connection's folder; RUN to start and stop it; VIEW to see it |

## Before you start

- A **Kafka connection** that works: its **Test connection** answers, and the gateway's network
  reaches every broker ([Kafka connections](../connections/kafka.md#the-network)).
- **Kubernetes**, with the consumers switched on in the chart (`streams.enabled`). Elsewhere, and
  on Docker Compose, a consumer can be made and edited, not started: its page says why.

## Making one

1. In a folder of Explore, **New → Stream consumer**.
2. Give it a **name**, choose the **connection** and the **topic** (from the list the connection
   gives, or typed).
3. **Read a sample**: up to 20 messages, the oldest or the newest, read without moving anything
   in the cluster. The form shows them and **proposes the columns**: one for each field of their
   JSON objects, a nested field as `customer_country` from `customer.country`, each with a type
   read from the values.
4. Correct the columns: rename them, change a type, add a field the sample did not have, remove
   what you do not need, put them in order.
5. Under **Batch and start**, change the batch if you need to, and where a new consumer starts:
   from the **oldest** message the topic still holds (the default), from the **newest** (only what
   arrives from now on), or from a **moment**.
6. Name the datasource (the consumer's name by default) and save. The consumer is made
   **stopped**, a draft, with its datasource empty, and with the datasource of the messages it
   will set aside, `<the datasource's name> – rejected`, empty too.
7. On its page, **Start**.

### The columns

| Type | What a value must be | Kept as |
|---|---|---|
| text | Anything; a number or a boolean is written as its text | Text |
| integer | A whole number | A 64-bit integer |
| number | A number | A floating point number |
| boolean | `true` or `false` | A boolean |
| timestamp | An RFC 3339 time (`2026-12-07T10:15:00Z`) | A timestamp in UTC, to the microsecond |
| timestamp_ms | Milliseconds since 1970, a number | A timestamp in UTC |
| date | A day (`2026-12-07`) | A date |
| json | Anything | Its JSON text |

A column's **path** is where its value is in the message (`customer.country`); a field that is not
there, or is `null`, gives an empty value. A message that is not a JSON object, or has a value of
another type (a text where an integer is expected), is **set aside**: see
[Messages that do not fit](#messages-that-do-not-fit).

### Messages that do not fit

A message that does not fit the columns does not stop the consumer. It goes, whole, into the
consumer's second datasource, `<the datasource's name> – rejected`, in the same batch as the
messages around it: nothing is lost, nothing is added twice. Each row says where the message
was and why it was set aside:

| Column | What it holds |
|---|---|
| `_partition`, `_offset` | Where the message is in the topic |
| `_timestamp` | The message's time |
| `_key` | Its key, when it has one that is text |
| `_value` | The whole message, as text |
| `_column` | The column it did not fit (empty when it is not a JSON object) |
| `_reason` | Why |

The consumer's page says how many messages it has set aside, and links them. It is a datasource
like the others: a flow can read it, parse `_value` and correct what was wrong.

A consumer made before this existed gets its datasource of rejected messages at its next start.

## Its page

- **State**: draft (never started), on, or stopped. **Start** and **Stop** need RUN on the folder.
- **What the pod is doing**: starting, reading, committing a batch, waiting for messages,
  stopped. When the consumer is on and its pod has said nothing for two minutes, the page says
  so: the pod may be restarting, or unable to start (see the Runs page).
- **The lag**: how many messages wait in the topic, in all and for each partition.
- **The batches and rows** since the pod started, the last batch (when, how many rows, how many
  set aside), and the consumer's totals, the messages set aside among them.
- **Where it has read up to** in each partition: the first message that is not in the datasource
  yet. The same position is written to the cluster under the group `tabularia-stream-<id>`, so
  the tools that show a group's lag show this one's.
- **Its datasource**, linked, and its last events.

A batch is added **once**: a pod that restarts, or a batch sent twice, does not add the same
messages twice. A batch that was being read when the pod stopped is read again by the next one.

## Changing it

The name, the description, the batch and where to start can be changed at any time; a consumer
that is on takes them at its next report. The **topic, the connection and the columns** can be
changed only while it is stopped **and has not read anything yet**: once rows are in its
datasource they are fixed, because the rows already there were made with them. To read another
topic, or the same with other columns, make another consumer.

The datasource is renamed on its own page.

## When it stops

A consumer that is on stops reading, and the page and the Runs page say why, when:

- **the brokers cannot be reached**, or refuse its credentials: it tries again by itself, and the
  Runs page writes a failure, then a recovery when it reads again;
- **its pod cannot start** in the cluster (its image, its memory): the Runs page writes a failure
  seen in the cluster;
- **its configuration cannot be read** (its connection is no longer a Kafka connection): it waits
  for a change, said on its page.

A message that does not fit is not one of these: it is [set aside](#messages-that-do-not-fit).

A failure is written once, when the consumer turns from well to failing, not at every report: a
consumer failing for hours is one line. The events are kept 90 days.

## Deleting it

**Delete** puts the consumer in the [trash](trash.md), with where it had read up to, its status
and its events. **Its datasource stays**, with its rows: nothing feeds it any more. Restored, the
consumer comes back stopped, and continues from where it was when started again.

The datasource of the messages set aside stays too. A datasource fed by a consumer (either of
them), the consumer's connection and its folder cannot be deleted while the consumer is there.

## Lineage

On the [lineage](lineage.md) page a consumer stands between its Kafka connection and its
datasource, its topic and its state in its details; from the datasource on, the flows, reports
and data APIs that read it.

## Many small parts

Every batch is one more file of the datasource, and a datasource holds at most
`INGEST__MAX_PARTS` files (64 by default, Administration → Settings). The consumer keeps far
below that by itself: when its **newest small files** (under 128 MB each) are 12, it merges them
into one, in the background, while the batches keep arriving. The large files are left alone. Both
numbers are in its form, under **Batch and start**. The same is done for the datasource of the
messages set aside.

Should a datasource reach the ceiling all the same (a stream of many GB), the consumer **waits**
for a merge instead of stopping: its page says so, and it goes on by itself.

The files stay in the order the messages came. To have the datasource as **one file, sorted**,
put a **Compact** cell in a [flow group](flow-groups.md) on a schedule, at night for instance
([incremental datasources](incremental-datasources.md#compaction) work the same way): the
consumer waits while it runs, and goes on after it. A merge is not a run: it is not on the Runs
page.

## Not yet

- Topics in **Avro** with a schema registry.
- Consumers on Docker Compose.
