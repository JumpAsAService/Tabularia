# Kafka connections

A Kafka connection names the brokers of a Kafka cluster that lives **outside Tabularia**, and
how to reach them: in clear, with TLS, with SASL (a user and a password), or both. Tabularia
only **reads** topics, never writes to them. The consumers that turn a topic's messages into the
rows of a datasource use these connections ([consumers of a stream](../capabilities/streams.md));
a Kafka connection can also be tested, its topics listed and a sample of a topic read.

## At a glance

| | |
|---|---|
| Where | A folder in Explore, **New → New connection**, type **Kafka** |
| Used by | The [consumers of a stream](../capabilities/streams.md); never a datasource, a node or a SQL script: a Kafka connection is not a database |
| Authentication | None, or SASL with **PLAIN**, **SCRAM-SHA-256** or **SCRAM-SHA-512** |
| Encryption | TLS, verified against the system's authorities or your own |
| Permissions | CONNECT on the connection's folder |

## The fields

| Field | Meaning |
|---|---|
| Bootstrap servers | One or more `host:port`, separated by commas (`broker-1.example.com:9092,broker-2.example.com:9092`), at most 20. The other brokers of the cluster are learnt from them. |
| How the brokers are reached | **TLS, without authentication** (the default), **TLS with SASL**, **SASL without TLS**, **Plain: no TLS, no authentication**. As the cluster's administrators set up the listener you use. |
| SASL mechanism | PLAIN, SCRAM-SHA-256 or SCRAM-SHA-512, with SASL. |
| Username, Password | SASL's, with SASL. The password is encrypted and never shown again; editing, an empty field keeps the stored one. |
| Verify the brokers' certificate | On by default, with TLS. Off only for a test cluster: the audit log marks the connection. |
| Certificate authority | Optional, with TLS verified: your company's own authority (PEM), if it signed the brokers' certificates. |

The password goes **only to the servers it was given for**: changing the servers, the user or
the mechanism, or choosing a weaker encryption, asks for it again. With **SASL without TLS** the
password and the messages travel in clear, and the form says so.

## Test connection

**Test connection** connects to the brokers and reads the cluster's metadata, within ten
seconds: how many brokers and how many topics answer. When it fails it says why:

| The answer | What to check |
|---|---|
| The brokers cannot be reached | The servers' names and ports; that the gateway's network reaches them (below) |
| The brokers refused the connection | That a listener is on that port |
| The brokers did not answer in time | A firewall that drops instead of refusing; the servers' names |
| TLS did not work | Whether that listener expects TLS (or does not); the certificate authority |
| The brokers refused the credentials | The user, the password and the mechanism; whether that listener expects SASL |

## Topics and a sample

Two calls of the API, which the consumers' form uses (and a script can):

- `POST /connections/{id}/kafka/topics` lists the topics with their partitions, without the
  cluster's own (`__consumer_offsets`…) unless `{"internal": true}` is sent.
- `POST /connections/{id}/kafka/sample` with `{"topic": "orders", "from": "newest", "count": 20}`
  reads up to 50 messages from the oldest or the newest of a topic, spread over its partitions,
  **without a consumer group and without committing anything**: nothing changes in the cluster.
  Each message comes with its partition, offset, time, key and value (cut at 64 kB), and the
  sample proposes the **columns** of its JSON objects: one per field, nested objects as
  `customer_id` from `customer.id`, each with a type read from the values (whole numbers,
  numbers, booleans, RFC 3339 times, days, texts; anything else as JSON).

## The network

The gateway is what talks to the brokers: from its pods, to every broker of the cluster (the
bootstrap servers return the others' addresses, which must be reachable too). The gateway does
not call loopback, link-local or the clouds' metadata addresses. Where the chart's
`networkPolicy.egressCIDRs` restricts the gateway, add the brokers' addresses there.

## Not yet

- The schema registry for Avro topics comes with the consumers that read Avro.
- A client certificate (mutual TLS), Kerberos and OAUTHBEARER are not offered.
