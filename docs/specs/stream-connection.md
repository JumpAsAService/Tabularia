# Spec: the Kafka connection (`stream-connection`)

Status: **written on 2026-12-01, with the owner's decision of the same day on where a Kafka
connection is tried («Gateway Go, the same library»).** A module of
`docs/specs/stream-consumers-map.md` (**the map**). Where this spec says nothing, the map holds.
Words as there: **verified**, **measured**, **assumed**. It adds nothing to the catalog's schema.

## Objective

A connection of a new kind, **Kafka**: the brokers to start from, how to reach them (plain, TLS
with an authority of one's own, SASL), and the three things a person does with it before a
consumer exists: **test** it, **list its topics**, **look at a sample** of a topic's messages,
from which the consumer's form will propose its columns.

Who uses it: whoever may CONNECT in a folder, as for every connection.

Success: a Kafka connection is made, tested, edited and deleted as any other; its test says, in
the person's language, whether the brokers answer and, when not, why (unreachable, the
certificate, the credentials); its topics are listed; a sample of a topic comes back within a
few seconds with columns proposed from its JSON; nothing of it ever reaches the engine, and it
is offered nowhere a database is chosen.

## Decisions

| Topic | Decision |
|---|---|
| Who speaks Kafka | **The Go gateway**, with the library the consumers' pods use (`franz-go`, the owner's decision). One package, `gateway-go/internal/kafkaconn`, holds how a connection becomes a client (its TLS, its SASL) and the three actions; the pods will use the same package. The engine never sees a Kafka connection |
| The servers | `host`: one or more `host:port`, separated by commas (at most 20), the bootstrap servers. `port` is not used |
| How it is reached | `extra.security`: `plaintext`, `tls`, `sasl_plaintext`, `sasl_tls`; **`tls` by default** |
| SASL | `extra.mechanism`: `PLAIN`, `SCRAM-SHA-256` or `SCRAM-SHA-512`; `username` and the password (encrypted, never read back), as every connection's secret |
| TLS | `extra.verify_tls` (on by default; off is said with a warning, as for MLflow) and `extra.ca_cert`, the PEM of an authority of one's own (not a secret) |
| A password over plain text | `sasl_plaintext` is accepted (a broker inside a private network), with the form's warning that the password travels in clear |
| An edit that points the secret elsewhere | Other servers, another mechanism or another user: the password must be typed again (as an MLflow or API connection) |
| The test | Connect, read the cluster's metadata, within **10 seconds**. The answer: how many brokers, the cluster's id, how many topics. A failure says one of `unreachable`, `timeout`, `tls`, `auth`, `refused` (and `topic` for a sample) with the broker's words, in five languages; the test answers 200 either way, the topics and the sample a 502 |
| Topics | `POST /connections/{conn_id}/kafka/topics` → `{topics: [{name, partitions}]}`, sorted, without the internal ones (`__consumer_offsets`, `_schemas`, those starting with `__`) unless asked (`{"internal": true}`); at most 5,000 |
| A sample | `POST /connections/{conn_id}/kafka/sample` `{topic, from: "oldest" \| "newest", count}` (count 1 – 50, 20 by default) → `{messages, columns, partitions, any_json}`. Read **without a consumer group and without committing anything**, spread over the partitions, within 5 seconds. Each message: partition, offset, time, key (as text, at most 1 kB), value (as text, at most 64 kB, `truncated` when cut), whether it is a JSON object |
| Proposed columns | From the JSON objects of the sample: every field, nested objects walked to three levels (`customer.id`), one column each, named by its path with `_` for `.`. Its type from every value seen: all whole numbers → `integer`; numbers → `number`; booleans → `boolean`; RFC 3339 texts → `timestamp`; `YYYY-MM-DD` → `date`; other texts → `text`; arrays, deeper objects, or values of different kinds → `json`. Whole numbers all between 10¹² and 4.1·10¹² in a field whose name says time (`time`, `ts`, `_at`, `date`) → `timestamp_ms`. A name starting with `_` (reserved for `_partition`, `_offset`, `_timestamp`, `_key`) gets `f` before it. A sample with no JSON object proposes none, and says so |
| Where it is not offered | Wherever a database is chosen (a datasource from a database, an Input or Output node, an SQL script, a report's or dashboard's SQL dataset): the pickers leave it out, and the gateway refuses it as it refuses an MLflow or SMTP connection (`NotDatabases`). What would be handed to the engine for it holds only its kind, never its servers or its secret |
| Permissions | As every connection: CONNECT on its folder to make, edit, test, list, sample; a draft is tested with CONNECT on the folder it is made in |
| Network | From the gateway's pods to the brokers. Where the chart's `networkPolicy.egressCIDRs` restricts the gateway, the brokers are added there (said in the guide) |
| What is not here | The schema registry (its address and its credentials come with `stream-avro`); a client certificate (mutual TLS); Kerberos and OAUTHBEARER |

## The dependencies

The owner approved `franz-go` for the consumers' module and image on 2026-12-01 and, the same
day, for the gateway. It brings into the gateway's module, quoted from the file each carries at
the version taken:

| Module | Version | Its licence file says |
|---|---|---|
| `github.com/twmb/franz-go` | v1.22.3 | «Copyright 2020, Travis Bischel. All rights reserved.» and the three conditions quoted in `stream-service.md` |
| `github.com/twmb/franz-go/pkg/kmsg` | v1.15.1 | the same |
| `github.com/twmb/franz-go/pkg/kadm` | v1.20.0 | the same |
| `github.com/klauspost/compress` | v1.20.3 | «Copyright (c) 2012 The Go Authors. All rights reserved. Copyright (c) 2019 Klaus Post. All rights reserved.» |
| `github.com/pierrec/lz4/v4` | v4.1.33 | «Copyright (c) 2015, Pierre Curto. All rights reserved.» |

For the tests only, `github.com/twmb/franz-go/pkg/kfake`, a broker in the test's own process
from the same project (same licence): the routes are tested in CI without a broker.

## Where the code goes

```
gateway-go/go.mod                              franz-go, kadm; kfake for the tests
gateway-go/internal/kafkaconn/                 options.go (the connection → a client), probe.go (test,
                                               topics, sample), propose.go (the columns), their tests
gateway-go/internal/connpayload/connpayload.go kafka among NotDatabases; its payload holds its kind only
gateway-go/internal/api/connections_kafka.go   the kind's checks, the test, the two routes
gateway-go/internal/api/connections_create.go  the kind supported; created, tested as a draft, edited
gateway-go/internal/api/connections_inspect.go the test of a saved connection
gateway-go/internal/server/go_only_routes.go   the two routes
frontend/components/ui/ConnectionDialog.vue    the kind's fields, its test's answer
frontend/composables/useConnections.ts         the kind; the pickers of a database leave it out
frontend/i18n/locales/*.gen.ts                 five languages
```

## Testing strategy

- `kafkaconn`, without a network: every option accepted and refused with its sentence; the
  client's TLS (an authority of one's own, verification off) and SASL (each mechanism); the
  columns proposed from samples of every type, nested, mixed, not JSON; the names.
- `kafkaconn` against `kfake`: the test (plain, SASL PLAIN, SCRAM-SHA-256/512; a wrong password
  is `auth`; nothing listening is `unreachable`), the topics (internal ones left out), a sample
  from the oldest and the newest of a topic of three partitions, the truncation, nothing
  committed (no group exists after).
- The routes, on the real schema with `kfake`: a Kafka connection made, tested as a draft and
  saved, edited (the password asked again when the servers change), listed, sampled, deleted;
  CONNECT required; refused as a database where a datasource, a node or an SQL script would use
  it; its payload for the engine holds no secret.
- **With a real broker** (`KAFKA_TEST_BROKERS`, as the consumers' module): test, topics, sample.
- Frontend: the kind's fields and checks (unit), types; the dialog on Chrome and Firefox.

## Boundaries

- Always: a timeout on every call to a broker; read a sample without a group and commit nothing;
  keep the secret encrypted and out of every answer and log.
- Ask first: another dependency; the registry's secret (with `stream-avro`).
- Never: hand a Kafka connection's servers or secret to the engine; write to a topic.

## Open questions

None.

## As built (2026-12-01)

As specified, with what a real broker taught:

- **A wrong password and a TLS that does not match look the same** to the client of many
  brokers: the connection closed at once (`EOF`). When SASL is asked and that happens, the
  gateway tries once more without SASL: a connection that is made then (dialled, TLS done, its
  first request answered) says the way to the brokers is right, so the credentials are not, and
  the test says `auth`. A broker answers one ApiVersions before SASL and closes at a second one,
  so the connection's own initialisation is what is looked at (franz-go's hook), not a request.
- **The TLS handshake is the gateway's own**, with its own time: a plain listener does not
  answer a TLS hello at all, and without it the test only timed out.
- The client dials through the same guard as MLflow's (no loopback, link-local or metadata
  address), at the moment of connecting, for the bootstrap servers and every broker they name.
- `connpayload.Payload` of a Kafka connection is `{"db_type": "kafka"}` and nothing else; the
  database pickers of Explore and of the Input node leave it out; `GET /connections/{id}/tables`
  refuses it with its sentence.
- The data APIs' module requires the gateway's: it now takes the compression modules at the
  versions franz-go needs (`klauspost/compress` v1.20.3, `pierrec/lz4/v4` v4.1.33, from v1.18.3
  and v4.1.25); neither is linked into the data APIs' program (its licence list is unchanged).
- **Tests**: `kafkaconn` without a network and against `kfake` (plain; SASL PLAIN, SCRAM-SHA-256
  and -512; a wrong password; nothing listening; TLS to a plain listener; a forbidden address;
  topics; a sample from the oldest and the newest of three partitions, cut at 64 kB, with no
  group left behind); the routes on the real schema; **live** (`KAFKA_TEST_BROKERS`…) against
  Kafka 4.0 with a plain and a SASL PLAIN listener: every case above, and a client without SASL
  at a SASL listener told as `auth`.
- **On the test cluster**, in Chromium and Firefox: the form's fields per security, the
  warnings, a test in clear, TLS to a plain listener, a wrong password, SASL accepted, the
  connection saved; through the gateway, its topics and a sample of 3 messages with seven
  columns proposed (integer, two texts from a nested object, number, boolean, timestamp, JSON).
- **A note for the trial brokers**: the native image of Kafka (`apache/kafka-native`) cannot do
  SASL (it fails creating its SASL server); the JVM image (`apache/kafka`) can.

