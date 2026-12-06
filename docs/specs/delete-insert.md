# Spec: delete and insert by key (`delete-insert`)

Status: **approved by the owner on 2026-12-06, with its migration (0051).** It stands on the specs of the incremental datasources
(`incremental-datasources-map.md`, `incremental-parts-format.md`, `incremental-parts-write.md`,
`incremental-db-incremental.md`, `incremental-parts-lifecycle.md`); where this spec says nothing,
those hold. Words as there: **verified**, **measured**, **assumed**.

## Objective

A third way of writing, beside the whole rewrite (`replace` / `snapshot`) and the append. With
**delete and insert** the rows that arrive replace the rows held that have the same **key**: every
row held whose key is among the new rows' keys is deleted, then every new row is inserted. A key
that was not there is simply added. Rows whose key does not come back are left as they are.

It exists in three places:

1. the **Output node that writes into a database table**: today `append` or `replace`;
2. a **datasource read from a database**: today `snapshot` or `append` (by cursor);
3. the **Output node that publishes a datasource**: today a whole rewrite, every run.

**The same choices for a database table and for a Tabularia datasource** (the owner, 2026-12-06:
«the features with the databases must be the same for the Tabularia datasources»). So the Output
that publishes a datasource gains the append too, which the map had planned as
`flow-output-incremental` and was not built: its three modes are the database Output's three,
with the same names and the same meaning.

| Mode | Output → database table | Output → Tabularia datasource | Datasource read from a database |
|---|---|---|---|
| Whole rewrite | `replace` (built) | `replace` (built, today's only way) | `snapshot` (built) |
| Append | `append` (built) | `append` (**new**: one more part) | `append` (built: one more part, by cursor) |
| Delete and insert | `delete_insert` (**new**) | `delete_insert` (**new**) | `delete_insert` (**new**, by cursor) |

Who uses it: whoever keeps a table or a datasource up to date with rows that change after they
are first written (an order's status, a price, a balance). With the append, a row that changes
enters twice; with delete and insert it takes the place of its old self.

Success: a refresh that brings a thousand changed rows of a datasource of a hundred million
rewrites only the parts that hold those keys, and the datasource holds each key's latest rows
once; running the same flow twice leaves the same rows (the operation is idempotent).

This is a decision the owner took on 2026-12-06. It supersedes «no merge by key» of
2026-11-30 (`incremental-datasources-map.md`) for these three places only: the append stays a
union, and files and APIs keep their own «append by key».

## Decisions

| Topic | Decision |
|---|---|
| The name | `delete_insert` in code, in payloads and in the saved flows; «Delete and insert (by key)» in the interface |
| What a key is | 1 to 20 columns, chosen by the person, in the order chosen. Each must be a column of the new rows and of what is held. Not floating-point (equality of floats is not dependable), not a list, a struct or a map. Text, whole numbers, decimals, dates, timestamps and booleans are keys |
| A key is a group | As files' «append by key» does (`file_templates.append_by_key`): every row held with a key that arrives is deleted, every new row is inserted. **Repeated keys in the new rows are all kept** (it is delete and insert, not an upsert of one row); the run says how many keys came on more than one row (`duplicate_keys`, as files and APIs say it) |
| NULL in a key | **NULL equals NULL** (the owner): a new row with a NULL in a key column replaces the held rows with NULL in the same place. Running again never duplicates a row |
| Where the rows come from | In a database Output, the flow's output; in a datasource read from a database, the rows past the cursor; in an Output that publishes a datasource, the flow's whole output |
| Deleted rows at the source | Not seen, as with the append: only a sync (or a `replace`) removes them |
| The datasource's files | **Only the parts touched are rewritten** (the owner). A part that holds no arriving key is not read past its key columns and is not written. A part that holds some is written again without those rows; a part left with no rows leaves the list. The new rows are one more part. The manifest is written last |
| The parts' ceiling | A delete and insert adds at most one part (the rewritten ones keep their place): the same ceiling as the append (`INGEST__MAX_PARTS`) |
| ClickHouse as a destination | **DELETE then INSERT** (the owner): the rows are loaded into a staging table first, so a load that fails leaves the table as it was; then a synchronous lightweight DELETE of the keys, then one INSERT … SELECT. ClickHouse has no transaction: a failure between the two leaves the keys deleted, and the sentence says that running the flow again puts everything right (idempotent) |
| Every other database | Delete and insert in **one transaction** with the inserts: all or nothing |
| Compaction, sync | Unchanged. A compaction of a datasource written by delete and insert sorts by the sort keys as always |
| The cursor (datasource from a database) | Required, as for the append, and now it **may be a modification time**: a row modified at the source has a newer cursor, comes back, and replaces its old self. The guide says so: it is the reason to choose this mode over the append |

## The modules

| Module id | What it does | Depends on |
|---|---|---|
| `db-dest-delete-insert` | The database Output: `mode: delete_insert` + `keys`, on the seven dialects | — |
| `parts-delete-insert` | The engine's primitive: `parts_write.delete_insert` | the parts (built) |
| `db-ds-delete-insert` | A datasource read from a database refreshed by delete and insert | `parts-delete-insert`, migration 0051 |
| `flow-output-modes` | An Output that publishes a datasource by append or by delete and insert, and «compact after the run» (replaces `flow-output-incremental` of the map) | `parts-delete-insert`, migration 0051 |

Build order: `db-dest-delete-insert` (independent, no migration) → `parts-delete-insert` →
`db-ds-delete-insert` → `flow-output-modes`. One commit per module, each with its tests.

## The migration (0051, approved on 2026-12-06)

`gateway/app/db/migrations/versions/0051_delete_insert.py`, additive, each column with a server
default so that a gateway of the previous version keeps working on the new schema:

| Table | Column | Type | Default | What it is |
|---|---|---|---|---|
| `datasources` | `key_columns` | text, not null | `'[]'` | the key's columns, a JSON list, in `delete_insert` mode |
| `runs` | `publish_mode` | text, not null | `'replace'` | how an Output publishes its datasource: `replace`, `append` or `delete_insert` |
| `runs` | `publish_compact` | boolean, not null | `false` | the Output's «compact after the run» |
| `runs` | `publish_keys` | text, not null | `'[]'` | the key's columns of that publish, a JSON list |

`datasources.refresh_mode` takes a third value, `delete_insert`; it is text with no CHECK
(0048), so it needs no change. `SchemaRevision` goes to `0051`. No row is changed.

## `db-dest-delete-insert`: the database Output

The spec of the destination (`backend/app/ingest/db_destination.py`, `DbDestinationSpec`) gains
`mode: "delete_insert"` and `keys: list[str]` (required with that mode, ignored with the others: a node
keeps its keys when its mode changes). The
rule of the destination holds: columns matched by name, the table made on the first write
(where a delete and insert is an insert).

Before anything is written, each key must be a column of the output and of the table (when the
table exists): a missing one stops the write with a sentence that names it.

Per dialect, the new rows go into a **staging** first, then one DELETE of the held rows whose key
is among the staging's, then one INSERT … SELECT from the staging:

| Dialect | Staging | The null-safe match |
|---|---|---|
| PostgreSQL | the temporary table of the session it already uses | `=` join first (an index serves it), then a second DELETE for the staging rows with a NULL in the key, with `IS NOT DISTINCT FROM`, only when there are any |
| MySQL / MariaDB | `CREATE TEMPORARY TABLE` (no implicit commit), filled with the chunks of today | `<=>` (an index serves it), `DELETE t FROM target t JOIN staging s ON …` |
| SQL Server | `#` temporary table of the session | `EXISTS (SELECT t.k… INTERSECT SELECT s.k…)` |
| Oracle | a table next to the target (`<table>__TAB_STG_<hex>`), made before the data's transaction (DDL commits) and dropped at the end, whatever happens | `DECODE(t.k, s.k, 1, 0) = 1` |
| Trino | a table next to the target, as Oracle (Trino has no temporary tables) | `IS NOT DISTINCT FROM`. A connector without row-level DELETE refuses: the sentence says the table's connector does not delete rows |
| ClickHouse | the staging of today (`<table>__tab_stg_<hex>`) | `DELETE FROM t WHERE (isNull(k), assumeNotNull(k)…) IN (SELECT … FROM staging)` with `lightweight_deletes_sync = 2`: each key column as a pair with no NULL in it. A lightweight DELETE ignores `transform_null_in` (**measured** on 24.8: a NULL key deleted nothing). A table whose engine is not a MergeTree refuses with a sentence |

The post-SQL runs as today. A failed post-SQL after the rows are written says that running the
flow again is safe (as for `replace`).

Around it:

- **Gateway**: `RunDestinationSpec.mode` accepts `delete_insert` and `keys` (pydantic model
  `gateway/app/schemas/models.py`, Go regenerated); `flowresolver.go` and `flowrun.go` carry
  `keys`; a `delete_insert` with no key is refused at launch (422).
- **Lineage**: OpenLineage marks it as it marks the append (`ALTER`).
- **dbt export** (the owner, 2026-12-06: «add the feature to the dbt export too»): an Output's
  mode becomes the model's materialization, for a table and for a published datasource alike:
  `replace` → `table`; `append` → `incremental` with `incremental_strategy='append'` (as today
  for a table); `delete_insert` → `incremental` with `incremental_strategy='delete+insert'` and
  `unique_key` = the keys, in their order. Go `dbtexport/export.go` sets `incremental_strategy`
  and `unique_key` on the model (the datasource branch reads `publish.mode` and `publish.keys`,
  which `flow-output-modes` adds); the engine's `dbt_export.py` writes them in the model's
  `config()`. The README of the export says it for each such model: dbt's NULL keys are not
  null-safe in every adapter (`delete+insert` joins with `=`), so a NULL key may give a repeated
  row there that Tabularia would not. The table branch is built in `db-dest-delete-insert`, the
  datasource branch in `flow-output-modes`.
- **Assistant tools**: the enum in `mcp/tools.json` and the output description of the assistant.
- **Interface** (`NodePanel.vue`, database branch): the third choice of «Write mode», and under
  it the key's columns as checkboxes of the output's columns (the same control as the sort keys,
  order = order clicked); the node's summary on the canvas says «delete and insert by k1, k2».

Tests: one per dialect in the existing files (`test_db_destination*.py`): a key replaced, a key
added, a key left, a NULL key replaced, repeated keys kept, a key missing from the table refused,
the rollback on a failure (all dialects but ClickHouse), the ClickHouse sentence after a failure
between DELETE and INSERT. Live on PostgreSQL and ClickHouse (the bench); MySQL, MariaDB, SQL
Server, Oracle and Trino by the text of their statements, on the «before the release» list as
for the incremental refresh.

## `parts-delete-insert`: the engine's primitive

`parts_write.delete_insert(storage, bucket, key, rows_path, manifest_key, keys, cursor_column=None)`,
`append`'s twin, with the same answer plus `rows_deleted`, `parts_rewritten` and
`duplicate_keys`.

1. The new rows' columns must be the datasource's (`_parts_held`, as the append: the same
   refusal). No new rows: nothing is written (`appended` False), as the append.
2. The keys are checked: present, not repeated, of an accepted type.
3. **Which parts are touched**: one DuckDB query over the parts that reads only the key columns
   (`read_parquet([...], filename = true)` semi-joined to the new rows, null-safe, grouped by
   file): the number of rows to delete per part. A datasource that is one file is one part.
4. **Each touched part** is written again by DuckDB on disk (`COPY … ANTI JOIN … TO`, the types
   kept as the compaction keeps them; the order of its rows is DuckDB's, as a join gives it: a
   compaction sorts by the sort keys anyway) into the run's folder:
   `<manifest folder>/rewritten-<i>.parquet`. Its rows are counted: they must be the part's rows
   minus the ones counted in step 3, or nothing is written and the run fails. A part left empty
   leaves the list.
5. The new rows become the run's part (`000000.parquet`), the manifest is written last, with the
   cursor as the append computes it.
6. `dropped`: the previous manifest and each part that was rewritten or left (the gateway queues
   them after the grace period, as for a compaction).

Memory: DuckDB with the engine's budget and its spill directory (as `compact`); the new rows are
read from their local file. Nothing is held in memory past a batch.

Tests (`backend/tests/test_parts_delete_insert.py`): a key in one part only (only that part
rewritten, the others' keys unchanged in the manifest), keys across parts, a part emptied and
left, a key not held (no part rewritten), NULL keys, repeated keys counted, a datasource that is
one file, the columns refused, the ceiling, types kept (timestamp ms, decimal), a missing part.

## `db-ds-delete-insert`: a datasource read from a database

- **Mode**: `refresh_mode` `delete_insert`, with `cursor_column` and `key_columns`. The same
  datasources as the append (`kind` database, `source_type` `table` or `sql`); chosen after the
  creation, in the datasource's panel, as the append.
- **Gateway** (`datasources_write.go`): `checkedRefreshMode` accepts the third value, requires
  the cursor as for the append and 1–20 key columns among the datasource's columns, of an
  accepted type; PATCH saves `key_columns`; the audit says the keys.
- **Launch** (`runlaunch`): `Appends` becomes true for both incremental modes; the payload's
  `append` gains `keys` when the mode is `delete_insert`. The first import (no key yet) and the
  sync are whole refreshes, as today.
- **Engine**: `ingest_database_task`'s `append` carries `keys`; `db_incremental` delivers to
  `parts_write.delete_insert` instead of `append` when there are keys. The keys travel in a new
  keyword of the task (`delete_insert = {keys}`), not inside `append`: a worker of the previous
  version would ignore an unknown field of `append` and append the rows, while it refuses an
  unknown keyword, so the run fails instead of duplicating rows.
- **Close** (`finalizeAppend`): unchanged (it swaps on `base_key`); the run's notes say rows
  added, rows deleted, keys repeated.
- **Interface** (`datasources.vue`): a third choice under «Refresh mode», «Incremental with
  replacement by key», with the cursor and the key's columns; the help mark points to the guide.

## `flow-output-modes`: an Output that publishes a datasource

- **Node**: `publishMode` (`replace` by default, `append`, `delete_insert`), `publishKeys` (with
  `delete_insert`) and `publishCompact` («compact after the run», off by default, with
  `append` and `delete_insert`) in the node's data. In the datasource branch of `NodePanel.vue`,
  under «Overwrite»: the same «Write mode» select as the database branch, with the same three
  labels; under it the key's columns (the sort keys' control) and the compaction's checkbox with
  its help mark pointing to the guide (the owner, 2026-11-30). `append` and `delete_insert`
  imply overwrite: with them «Overwrite» is ticked and locked (the owner, 2026-12-06). To append
  means adding rows to that datasource, to delete and insert means replacing by key the rows of
  that datasource: if every run made a new one there would be nothing to append to and no key to
  remove, it would be a `replace` under another name. A name already taken by a datasource that a
  flow did not publish is refused as today. The canvas summary says the mode as for a database.
- **Help in the form** (the owner, 2026-12-06): a help mark beside «Write mode», in the
  datasource branch and in the database branch, with the three modes in one sentence each, the
  reason «Overwrite» is locked (the sentence above, shortened) and a link to the guide's page
  (`docs/capabilities/write-modes.md`, new: the three modes for a table, a datasource published
  by a flow and a datasource read from a database, the key, NULLs, repeated keys, «compact after
  the run», and what a sync is for).
- **Launch** (as built): the frontend and `flowresolver.go` carry `mode`, `keys` and `compact` in
  `publish`; `flowrun.go` saves them in `runs.publish_mode` / `publish_keys` / `publish_compact`.
  When the datasource exists, is the flow's own, is in the engine's bucket and the mode is not
  `replace`, the run is a new list of parts: `runs.output_key` is `runlaunch.ManifestKey(ds)`,
  and the task writes the flow's output at that list's part (`PartKeyOf`), so a run that does
  not stand is cleaned up as a refresh by append is (`dropRunOutput`: the list and its part).
  The sort operation for the sort keys is not added (the parts are sorted by the compaction). A
  refresh or a compaction of that datasource running at launch refuses the run (409, with a
  sentence: run the flow again when it is done).
- **Engine** (as built): `transform_data_task(publish_parts = {key, manifest_key, mode, keys,
  compact_to, sort_keys})`, a keyword an older worker refuses. After the flow's output is
  written, `parts_write.publish_part` adds it to the datasource's current key: `append_part`
  for `append`, `delete_insert_part` (the new rows read where the run wrote them, not uploaded
  again) for `delete_insert`. An output of no rows changes nothing. With a contract, the new
  version is judged first; with `compact_to` (the datasource's next snapshot key) and a version
  the contract does not refuse, it is then compacted into that file. The result carries
  `publish = {mode, appended, base_key, key, rows, columns, parts, rows_added, rows_deleted,
  duplicate_keys, compacted, dropped}`, and the top-level `mode`, `parts`, `rows_deleted`,
  `duplicate_keys` the run's notes are made of, as a refresh's.
- **Close** (`publishDatasource` → `publishIntoParts`): the swap is done only if the datasource
  still points at the key the run read (`base_key`, as `finalizeAppend`); otherwise the run fails
  with «The datasource changed while this run was writing into it: nothing was published» and
  what it wrote is dropped (its list, its part, its compacted file). Every key of `dropped` is
  queued for deletion, one object each. Known: a delete and insert whose version the contract
  refuses leaves the parts it wrote again (`rewritten-…`) behind; they are never listed.
- **The first run** (no datasource yet) publishes as today: one file.
- **Back to replace**: the next run rewrites the datasource as one file and drops the parts
  (`dropVersion`, built).
- **Columns that changed**: an append or a delete and insert whose output has other columns than
  the datasource fails naming them (`parts_write`'s refusal); a run in `replace` rewrites it.

## Boundaries

- Always: the parts' rules (manifest last, nothing deleted by the engine), the memory rule (DuckDB
  on disk, never everything in RAM), tests for every module, Chrome and Firefox for the interface.
- Ask first: the migration (0051), any change to CI, the push.
- Never: a key-based merge for the append, files or APIs (they keep their own); a floating-point
  key; reading a whole datasource into memory.

## Open questions

None.
