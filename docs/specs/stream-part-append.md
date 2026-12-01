# Spec: a part that is already in the storage, added to a datasource (`stream-part-append`)

Status: **written on 2026-12-01.** First module of `docs/specs/stream-consumers-map.md` (**the
map**); it stands on `incremental-parts-write.md` (the append, the list of parts) and
`incremental-parts-lifecycle.md` (what is deleted). Where this spec says nothing, those hold.
Words as there: **verified**, **measured**, **assumed**. It adds no dependency and nothing to
the catalog's schema.

## Objective

A consumer writes a batch of messages as a Parquet file and must add it to its datasource. It is
not the engine: it holds no credential of the storage and it is not a task of a worker. This
module is what the engine and the gateway offer it:

- **a link to upload one file**, at a key the gateway chose;
- **the append of a file that is already there**: its columns checked against the datasource's,
  the next list of parts written.

The append of today (`parts_write.append`) takes a file on the worker's own disk and uploads it;
this one is its twin for a file somebody else uploaded. The commit of a batch in the gateway,
with the consumer's offsets, is `stream-consumers`': it needs the consumers' table.

Nobody sees this module.

Success: after the append the datasource read through any engine is its rows followed by the
part's; a part that does not have the datasource's columns is refused with the sentence that
names them, and nothing is written; the first part of a datasource that does not exist yet makes
it; the engine reads of the part its footer only, whatever its size.

## Decisions

| Topic | Decision |
|---|---|
| Where the part is | At `datasets/<id>/<moment>-<hex>/000000.parquet`, the part of the list `datasets/<id>/<moment>-<hex>.parts.json`: the same two keys a refresh by append uses (`runlaunch.ManifestKey`, `PartKeyOf`), so everything that cleans up after a refresh that did not succeed cleans up after a batch |
| Who uploads it | The consumer, with a link signed by the engine for that one key and for a few minutes. The link is asked by the gateway, which chose the key |
| What the engine reads | The part's footer, with ranged reads: its rows, its columns, its size. Never its data |
| A datasource that does not exist yet | The first part makes it: a list of one part. (A refresh by append always starts from a file; a consumer starts from nothing.) |
| Columns | As the append of today: the same names, in the same order, with the same types, or the refusal that names what changed |
| A part of no rows | Refused: a consumer does not commit an empty batch, and an empty part would cost every reader a file to open |
| The ceiling of parts | As the append of today (`INGEST__MAX_PARTS`). A datasource fed by a stream stays under it by merging its newest parts (`stream-compaction`) |
| Synchronous | The append is a route that answers when it is done, not a task: it reads a footer or two and writes a small list. A batch is committed in the time of a request |
| What it deletes | Nothing, as the rest of `parts-write`: it says what the new version no longer needs (the list before) |

## The engine

```
parts_write.append_part(storage, bucket, key, part_key, manifest_key) → result
```

`key` is what the datasource points at: one Parquet file, a list of parts, or nothing (`""`).
`part_key` must be the part of `manifest_key` (`part_key_of`).

1. The part's footer is read. A part that is not there is said as that; one with no rows is
   refused.
2. The datasource's columns are the list's, or the one file's footer, or the part's own when the
   datasource does not exist yet. They are compared with the part's.
3. The parts the next version will have are counted against the ceiling.
4. The list is written: the parts before, then this one.

The result is the append's: `appended`, `key`, `rows`, `rows_added`, `columns`, `parts`,
`dropped` (the list before, when there was one).

Two routes, internal, for the gateway:

- `POST /files/upload-link` `{key, bucket?, expires?}` → `{url, key, expires}`: a link to PUT
  one object. Only for the part of a list (`datasets/<id>/<name>/000000.parquet`), only in the
  engine's bucket, valid 60 to 3,600 seconds (600 unless asked).
- `POST /files/append-part` `{key, part_key, manifest_key, bucket?}` → the result above. A
  refusal of the columns or of the ceiling is a 422 with the sentence; a part or a datasource
  that is not there a 404.

## Where the code goes

```
backend/app/engine/parts_write.py     append_part; the append of today shares its second half
backend/app/api/routes/files.py       POST /files/upload-link, POST /files/append-part
backend/tests/test_parts_write.py     the append of a part in the storage
backend/tests/test_stream_part_append.py   the two routes
```

## Testing strategy

- `pytest`, on small tables, against the tests' storage.
- A datasource that does not exist, then three parts: read by DuckDB and by Polars as the rows
  in the order they came; of each part only the footer was read (the storage counts); nothing
  was downloaded.
- The same refusals as the append of today, one test each, with nothing written; a part of no
  rows; a part that is not there; a part that is not the list's own; the ceiling.
- The append of today is unchanged: its tests pass as they are.
- The routes: the keys they take and refuse; the link is for a PUT of that one key; the answer
  of an append; the refusals as 422 and 404.
- Live, with the module that first uploads a part (`stream-service`): a file put through the
  link on the throwaway S3 and appended.

## Boundaries

- Always: read of a part its footer only; write the list last; refuse instead of reconciling
  columns.
- Ask first: a new setting.
- Never: download a part; choose a key; delete an object; hand out a link for anything but the
  part of a list.

## Open questions

None.

## As built (2026-12-01)

As specified.

- `parts_write.append_part(storage, bucket, key, part_key, manifest_key)`; the append of a
  refresh and this one share what checks the columns and counts the parts (`_parts_held`), so
  the two cannot drift apart.
- The refusal of other columns ends, for a part, with «The rows a consumer writes must have the
  columns its datasource has.» (a refresh's ends by asking for a sync, which a consumer has
  not).
- `POST /files/upload-link` and `POST /files/append-part` in `backend/app/api/routes/files.py`.
- Tests: `backend/tests/test_parts_write.py` (the append of a part), 
  `backend/tests/test_stream_part_append.py` (the routes).
- **Run live** on a throwaway S3: three files written by the Go program of the map's measure
  were put through the engine's links, added as parts through the route (60,000, 120,000,
  180,000 rows), counted in place by DuckDB, and compacted into one file with their types kept.
