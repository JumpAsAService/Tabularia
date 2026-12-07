# Spec: the messages a consumer sets aside (`stream-rejects`)

Module of the consumers of a stream (`stream-consumers-map.md`, «A message that cannot be
read, or does not fit the columns»). Decided by the owner on 2026-12-07: a consumer stopped by
one message that does not fit is a consumer nobody can use; such a message is **set aside in a
second datasource, with its reason, and the consumer goes on**.

## Objective

A message that is not a JSON object, or whose value does not fit its column (a text where an
integer is expected), no longer stops the consumer. It goes, whole, into the consumer's
**rejected messages**, a datasource of its own made with the consumer, in the same commit as the
batch it came in: nothing is lost, nothing is added twice, and the offsets move past it.

## Decisions

| Topic | Decision |
|---|---|
| Where they go | A second datasource of the consumer, kind `stream`, in the same folder, named `<the datasource's name> – rejected` (made with the consumer; for a consumer made before, at its next start). `stream_consumers.rejects_datasource_id` (migration 0056) |
| Its columns | Fixed, named as the datasource's own columns of a message: `_partition` (int32), `_offset` (int64), `_timestamp` (timestamp, µs, UTC, the message's), `_key` (text, null when none or not UTF-8), `_value` (text, the whole message, bytes that are not UTF-8 replaced by U+FFFD), `_column` (text, the column that did not fit; empty when the message is not a JSON object), `_reason` (text, the decoder's sentence) |
| What is set aside | A message that is not a JSON object; a value of another type than its column's. Not: a batch the gateway refuses for good, columns or a format the pod cannot read with (the pod still stops, said on the page: these are the consumer's configuration, not a message) |
| A batch | Counts its messages, kept and set aside, against its size. It may hold only rejected messages: their part is committed alone, the offsets move |
| The commit | One transaction: the rows' part to the datasource, the rejected ones' part to the rejected messages, the offsets. Either both or neither |
| What is shown | `status.rejected` (the total set aside), the last batch's `rejected`; the consumer's answer carries `rejects_datasource {id, name}`; the page shows how many and links them |
| Deleting | The rejected messages' datasource stays with its rows, as the datasource does. Neither can be deleted while the consumer is there |
| Lineage | The consumer → its rejected messages (ingest), beside its datasource |

## The protocol (pod ↔ gateway)

- `POST …/batches` (begin) answers `{batch, upload_url, rejects_upload_url, expires_in}`: the
  second link is for the rejected messages' part, under that datasource's folder, with the same
  batch name. The four keys are queued for deletion until the commit.
- `POST …/batches/{batch}/commit` takes `{rows, rejected, from, to}`: `rows` ≥ 0 and `rejected` ≥ 0,
  not both 0; the part of each one that is not 0 must be uploaded. The answer adds `rejected`
  (the rejected messages' datasource's rows now).
- A batch with `rejected` > 0 is committed at `…/batches/{batch}/commit-with-rejected` (the same
  handler): a gateway of before, one replica of it during an upgrade, does not have that route and
  answers 404 «Not Found», which the pod tries again; it would otherwise commit the rows and
  ignore the messages set aside (found by the review).
- A pod of before (no `rejected`) commits as it did.

## The pod

The decoder checks a message's whole row before anything of it is appended; a message that
does not fit is written to the batch's second Parquet file (the columns above) and the reading
goes on. The report adds `rejected` (since the pod started).

## Not here

Reading the rejected messages back into the datasource: a flow does it (read the rejected
messages, correct them, append them to the datasource).
