# Spec: the consumers' service (`stream-service`)

Status: **written on 2026-12-01. Its dependencies were approved by the owner the same night
(«The dependencies»). Piece 1, the reading of a topic into committed batches, is the one built
first; the program around it and its image follow `stream-connection`.** A module of
`docs/specs/stream-consumers-map.md` (**the map**); it stands on `stream-consumers.md` (a batch:
begin and commit). Where this spec says nothing, those hold. Words as there: **verified**,
**measured**, **assumed**.

## Objective

The program that runs in a consumer's pod: it reads a topic from the offsets the gateway has
recorded, turns every message into a row of the declared columns, writes the rows of a batch as
one Parquet file on its own disk, uploads it with the link the gateway gives, and commits it.
Then again, for as long as the consumer is on.

Nobody sees it; the consumer's page shows what it reports.

Success: every message of the topic is in the datasource once, whatever the pod is killed
during; a compaction of the datasource, a gateway that does not answer or a storage that does
not make it wait, without losing or repeating a message; its memory does not grow with the
topic, nor with a batch.

## Decisions

| Topic | Decision |
|---|---|
| Where it starts | From the offsets the gateway recorded, always. A partition with none starts where the consumer says: the oldest message, the newest, or a moment. The broker's group offsets are never read |
| A batch closes | When it has the consumer's rows, or its seconds have passed since its first row, whichever comes first; never empty |
| On disk | The rows are written to the batch's file as they come, a few thousand at a time: the memory holds what is fetched and not yet written, not the batch |
| The file | Parquet, zstd, row groups of 122,880 rows (DuckDB's own, as a compaction writes), with the statistics the engines prune by. The declared columns, then `_partition`, `_offset`, `_timestamp`, `_key` |
| The types | `text`, `integer` (64 bits), `number` (floating point), `boolean`, `timestamp` (an RFC 3339 text, kept to the microsecond in UTC), `timestamp_ms` (milliseconds since 1970, a number), `date` (`2026-12-01`), `json` (any value, kept as its JSON text) |
| A column's value | Found by its path in the message's object (`customer.id`); a path that is not there, or a JSON null, is a NULL |
| A message that does not fit | Until `stream-rejects` keeps it aside: the consumer **stops** before that message, commits what came before it, and reports the partition, the offset and why. Nothing is skipped without a place to put it |
| The commit's answers | Committed: next batch. `busy`: the same file again, after a wait, and nothing more is read meanwhile. `expired`: a new batch for the same file. `stale`: the file is dropped and reading starts again from the recorded offsets. A `stale` or `expired` whose recorded offsets are the batch's own end means the batch is in (its answer was lost): next batch |
| A gateway, a storage or a broker that does not answer | Tried again, with a wait that grows to a minute, for as long as it takes; the state says what is waited for |
| The broker's group | After a commit, the offsets are also written to the consumer's group, for the tools that show a group's lag. A failure there is noted and changes nothing |
| New partitions | Found within a minute, and read from their start |
| One reader | The offsets make a second pod harmless (its batches are `stale`), not useful: the Deployment has one pod, replaced, never doubled |

## The dependencies

Three libraries, in a module of its own (`gateway-go/stream`, as `gateway-go/dataapi`), none in
the gateway. Each licence is quoted from the file the module carries, at the version taken; the
module's `licences.json` lists them and the ones they bring, and its image is not built if one
is missing (as the data APIs').

| Library | Version | For | Its licence file says |
|---|---|---|---|
| `github.com/twmb/franz-go` (with `pkg/kadm`, `pkg/kmsg`) | v1.22.3 | the Kafka protocol, in Go, with no C library | «Copyright 2020, Travis Bischel. All rights reserved. Redistribution and use in source and binary forms, with or without modification, are permitted provided that the following conditions are met: …» (three conditions; the third: «Neither the name of the library nor the names of its contributors may be used to endorse or promote products derived from this software without specific prior written permission») |
| `github.com/apache/arrow-go/v18` | the data APIs' | writing Parquet | «Apache License, Version 2.0, January 2004» |
| `github.com/hamba/avro/v2` | v2.31.0 | reading Avro (`stream-avro`; not linked before) | «MIT License. Copyright (c) 2025 Nicholas Wiersma» |

## Pieces

1. **Reading into committed batches**: the decoding of a JSON message into the declared
   columns; the batch's file; the client of the gateway's two routes; the loop, with every
   answer of the commit; tried against a real broker, with the pod killed at each point.
2. The program: its configuration from the gateway, its Secret, its report (lag, last batch,
   last error), the signals; its image and its licences.
3. TLS and SASL to the brokers: with piece 2, through `kafkaconn` (`stream-connection`).

## Piece 2: the program

Written on 2026-12-06, with `stream-connection` built: the pod reaches the brokers with the
gateway's own `kafkaconn` (TLS and SASL included, so piece 3 comes with it), and the module
requires the gateway's, as the data APIs' does.

| Topic | Decision |
|---|---|
| Its environment | `STREAM__CONSUMER_ID`, `STREAM__GATEWAY_URL`, `STREAM__POD_TOKEN` and `STREAM__PASSWORD` (both from the consumer's Secret; the password is the connection's, empty without SASL), `STREAM__DATA_DIR` (`/data`, an emptyDir), `STREAM__REPORT_SECONDS` (30), `HOSTNAME`. A variable missing or wrong: the pod says which and ends (2) |
| Its configuration | Asked of the gateway at the start (`stream-consumers.md`, piece 3) and again whenever a report's answer carries another revision: the loop is stopped (a batch not yet committed is dropped, the offsets make it harmless) and started again with the new one, in the same process |
| A consumer that is not on | The loop is stopped; the pod reports `paused` and asks again at every report. The orchestrator removes its Deployment anyway: this is for the moments between |
| The client of the brokers | `kafkaconn.Options.ClientOpts` (the guarded dialer, TLS, SASL), with a pod's patience instead of a person's: more retries, longer timeouts |
| The report | What the loop is doing, the lag of every partition (the broker's end offset less the datasource's, read with the report), the last thing that went wrong, the message it stopped at |
| A message that does not fit, a batch refused for good, columns that are not a decoder's | The pod does not end (a restart would only repeat it): it reports `stopped` with why, and waits for another revision |
| A gateway that refuses the token | The token was rotated: the pod ends (1), and its Deployment is the orchestrator's to replace |
| Stopping | SIGTERM: a commit in flight is finished (at most 60 seconds; a commit waiting for a compaction is not waited for), a batch being read is dropped, the last report says `stopped`; within the Deployment's grace (90 seconds) |
| Memory | Go's limit at 80% of the container's (cgroup) unless `GOMEMLIMIT` is set |
| No port | It serves nothing: no Service, no probe. A pod that ends is restarted by its Deployment; one that hangs shows as an old report |
| Its image | `tabularia-stream`, built from `gateway-go/` (`gateway-go/stream/Dockerfile`), without cgo, on Debian slim with the CA certificates, user 10001, the root filesystem read-only but `/data`. `licences.json` lists every module it links, reviewed by hand; `licences.sh` fails the build on one not listed, as the data APIs' |
| Not here | Wiring the image into the release and the CI, and the Deployment: `stream-deploy` and `stream-consumers` piece 5 |

## Where the code goes

```
gateway-go/stream/go.mod                 the module, with the gateway's module beside it
gateway-go/stream/internal/rows/         a message into a row of the declared columns
gateway-go/stream/internal/part/         the batch's Parquet file
gateway-go/stream/internal/gateway/      begin, upload, commit
gateway-go/stream/internal/consume/      the loop, the Kafka source and its lag
gateway-go/stream/internal/program/      the pod: its environment, its configuration, its report
gateway-go/stream/main.go                the program
gateway-go/stream/Dockerfile             its image; licences.json, checked by dataapi/licences.sh
gateway-go/scripts/test.sh               its tests, after the data APIs'
```

## Testing strategy

- Go, in the module:
  - **rows**: every type from its JSON forms; a path into nested objects; a missing field and a
    null; a value of another type refused with a sentence that names the column and the type;
    the four columns of the message's own.
  - **part**: a file read back with the same rows and types; a batch far larger than the rows
    built at a time; nothing left on disk when a batch is dropped.
  - **gateway**: each answer of begin and commit understood, with a gateway stood in.
  - **the loop**, with a broker and a gateway stood in (no network): a batch closed by its rows
    and one by its seconds; `busy` waited without reading on; `expired` with the same file;
    `stale` from the recorded offsets; a lost answer; a message that does not fit.
- **With a real broker** (run when `KAFKA_TEST_BROKERS` is set; the CI has none, and skips
  them): a topic of three partitions read whole;
  the pod stopped after its upload and before its commit, and after its commit and before the
  answer, then started again: every partition and offset once in the files committed.
- Measured in the map: the rate and the memory.

## Boundaries

- Always: start from the recorded offsets; write the file before anything is committed; stop
  rather than skip.
- Ask first: another dependency; a new setting of the installation.
- Never: read or trust the group's offsets; hold a batch in memory; commit a batch whose file
  is not uploaded; keep reading while a commit waits.

## Open questions

None for piece 1.

## As built (2026-12-01)

Piece 1.

- The four packages of «Where the code goes», each with its tests; the module is tested by
  `gateway-go/scripts/test.sh` after the data APIs'.
- **What a batch leaves is kept for the next**: a batch closed by its rows does not read the
  topic again from where it ended, it keeps what was fetched past it.
- **A commit that went in stays in while the pod is being stopped**: the group is still told,
  with a short wait of its own.
- The loop reads the recorded offsets through `Gateway.Offsets`, which the pod's client does not
  have yet: it comes with the pod's configuration (piece 2, and `stream-consumers` piece 3).
- **Run against a real broker** (one node, the Kafka protocol, on the development machine): a
  topic of three partitions and 3,000 messages read whole with the pod killed after its second
  upload and again after a commit whose answer it never heard: every partition and offset once
  in the files taken, the group at the datasource's offsets. The three starts (the oldest, from
  now, from a moment) as told.
- Not built: the program around the loop and its image, with the list of the licences of
  everything it links (piece 2); TLS and SASL (piece 3).

## As built (2026-12-06)

Piece 2, and with it piece 3.

- `internal/program`: the environment of «Piece 2» (`LoadEnv`, which names every variable
  missing or wrong); Go's memory limit from the container's; the program (`Program.Run`): the
  configuration asked until it comes (a 409 waited at the report's pace), the loop started with
  it, a report at every half minute and at a change of what the loop does, the loop stopped and
  started again in the same process when a report's answer carries another revision or another
  state. A message that does not fit, a batch refused for good, columns or a format the pod
  cannot read with: reported `stopped`, with the message's partition and offset when there is
  one, and waited, never ended. A token refused (401, on the configuration, a report or a
  batch): the pod ends with 1. SIGTERM: the last report says `stopped`, with the revision and
  where it stopped.
- **What the review found** (2026-12-06, before the commit), and was mended: the admin client
  of the topic was made lazily from two goroutines (the loop, the report's lag), now under a
  lock; a SIGTERM cut the commit in flight, now finished (the loop has a context of its own,
  `FinishWait` 60 seconds); a failed upload's error carried the signed link into the report,
  now only what failed; a token refused while the loop asked for its offsets was tried again,
  now it ends the pod; a configuration refused (409) was said only to the log, now reported,
  and the gateway keeps that report (answered with no revision); the topic is closed while the
  pod waits after a stop; two configurations are never asked closer than 5 seconds (two
  gateways of different versions during a rollout would otherwise make the pod ask on and on).
  To know for piece 5: the password is the pod's environment, so a password changed in the
  connection reaches the pod only when the orchestrator replaces it (the Secret's change); a
  batch refused because of the datasource, not of the consumer, waits for a pause and a start.
- `OpenKafka` builds the client with `kafkaconn.Options.ClientOpts` and a pod's patience over
  it (`Patience`: 20 retries, a minute, 30 seconds of overhead, client id `tabularia-stream`).
  `consume.Kafka.Lag`: the end offset of every partition less the datasource's.
- The client's `Config`, `Offsets` (from the configuration) and `Report`.
- The module requires the gateway's (`replace … => ../`): `go mod tidy` took `golang.org/x/*`
  to the gateway's versions. 25 modules linked, each reviewed by hand in `licences.json`
  (MIT, BSD-2-Clause, BSD-3-Clause, Apache-2.0; the Apache-2.0 part of
  `klauspost/compress`, `gzhttp`, is not linked). The image (`tabularia-stream`, 120 MB) is
  built without cgo; `dataapi/licences.sh` runs in `stream/` and copies every licence file.
- **On the test cluster**, with the trial broker (no authentication) and the consumer made in
  the catalog by hand (its API is `stream-consumers` piece 4): 45 messages on three partitions
  in three batches of 20, 5 seconds; the settings changed (a new revision, read without a
  restart) and 30 more in one batch; a message whose `id` is not a number stopped the reading
  at its partition and offset after the one before it was committed, the pod still running and
  reporting; paused and active again: `paused`, then the same stop; the column changed to
  text: the gateway refused the batch (the datasource's `id` is a whole number) and nothing
  moved; the pod deleted and made again: from the recorded offsets, nothing added twice
  (76 rows, as many as the messages that fit). The datasource's ten columns as declared.
- Not built: the image in the release and the CI (`stream-deploy`); the Deployment, its Secret
  and its policy (`stream-consumers` piece 5).
