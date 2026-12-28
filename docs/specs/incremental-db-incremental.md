# Spec: incremental refresh of a database datasource (`db-incremental`)

Status: **written on 2026-11-30. The owner approved its migration in advance the same day; what
it adds is said below, exactly («The migration»).** A module of
`docs/specs/incremental-datasources-map.md` (**the map**); it stands on
`incremental-parts-write.md` (the append, the cursor) and `incremental-parts-lifecycle.md` (what
is deleted). Where this spec says nothing, those hold. Words as there: **verified**,
**measured**, **assumed**.

## Objective

A datasource read from a database may be refreshed **by append**: a refresh reads from the
source only the rows whose cursor is past the highest one the datasource holds, and adds them as
one more part. The whole refresh of today stays, unchanged and the default.

Who uses it: whoever manages a datasource read from a table or a query of a database.

Success: a refresh of a table of which a few thousand rows are new reads and writes those rows
only; a sync reads everything again, as a whole refresh does; a datasource left on the whole
refresh behaves exactly as before.

## Decisions

| Topic | Decision |
|---|---|
| Which datasources | The ones read from a database by a table's name or a query (`source_type` `table` or `sql`). Files, APIs and sheets keep the modes they have |
| The mode | `snapshot` (today, the default) or `append`, per datasource, changed in the datasource's panel. A datasource is **created** on the whole refresh: its columns are not known before its first import, and the cursor is chosen among them |
| The cursor | One column of the datasource: a whole number, a decimal, a date or a timestamp. **Not text**: a database orders text by its collation, the files by bytes, and the two disagree. A floating-point column is taken when its highest value is a whole number below 2^53 (some databases hand over an identifier without a declared precision as a floating-point number), refused otherwise |
| What a refresh reads | `cursor > highest`, the highest value being the one of `parts_write.highest` on the version the datasource points at. Strictly greater: a row committed later with a cursor **equal to or lower than** the highest already read is not read until a sync. It happens with a sequence whose numbers are taken in one order and committed in another, and with a creation time set at the start of a long transaction. The guide says it and recommends a sync on a schedule |
| A datasource that holds rows and no cursor value | The refresh **fails**: every value of the cursor column is NULL, and reading everything again would add every row twice. It asks for another cursor or a sync |
| Rows whose cursor is NULL | An append never reads them (`NULL > x` is not true in any database). The form says so |
| No new rows | The refresh succeeds, changes nothing and says «0 rows added» (the owner). The datasource's «refreshed» date moves, its key does not |
| Columns that changed | The refresh fails naming them, until a sync (the owner; `parts_write.append`) |
| Too many parts | The refresh fails asking for a compaction (`INGEST__MAX_PARTS`, 64) |
| The sync | A whole refresh of a datasource in append mode: one file replaces every part. By hand («Sync now», beside «Refresh now») and on a schedule as a **flow group's Sync cell**, as the compaction is a Compact cell (the owner asked for the compaction in the flow group on 2026-11-30; the sync follows it there: one place for what is scheduled around a datasource besides its own refresh) |
| The datasource's own schedule | Runs the refresh of the datasource's mode: an append for a datasource in append mode |
| One at a time | A refresh does not start while a compaction of the same datasource runs, and a compaction waits for a refresh (built). The swap checks all the same that the datasource still points at the version the append read |
| The data contract | Evaluated on the new version, parts and all, as on a snapshot. Known: the contract downloads what it judges (**verified**), so a datasource with a contract pays the download of every part at every refresh until `parts-consumers` evaluates it in place |
| Help | A help mark beside the choice of the mode, with two sentences and a link to the guide's page (the owner, 2026-11-30) |

## The migration

`gateway/app/db/migrations/versions/0048_incremental_datasources.py`, one revision, additive, each column
with a server default so that a gateway of the previous version keeps working on the new schema:

| Table | Column | Type | Default | What it is |
|---|---|---|---|---|
| `datasources` | `refresh_mode` | text, not null | `'snapshot'` | `snapshot` or `append` |
| `datasources` | `cursor_column` | text, null | NULL | the cursor's column, in append mode |
| `pending_blob_deletions` | `with_parts` | boolean, not null | `false` | the key is a version: a manifest is deleted with the parts it lists (`parts-lifecycle`) |

No row is changed: every datasource stays on the whole refresh (the owner: nothing is
converted). The version an append read is not a column: the engine's result says it
(`base_key`), and the gateway moves the pointer only if the datasource still points there.
`SchemaRevision` goes to `0048`.

## How a refresh runs

1. **The launch** (`runlaunch.Ingest`). In append mode, with a cursor, a key already there and no
   sync asked: the run's key is a manifest's (`datasets/<id>/<moment>-<hex>.parts.json`) and the
   request carries `append: {bucket, key, cursor_column}`, the version the datasource points at.
   Otherwise the request of today.
2. **The task** (`ingest_database_task`, a new argument `append`: a worker of the previous
   version refuses the task instead of reading everything into a manifest's key).
   - the highest cursor of the version it was given (`parts_write.highest`);
   - the source's query with `cursor > value` added, the value written as each database reads
     it («The condition», below);
   - the rows streamed to one Parquet file on the worker's disk, as today;
   - `parts_write.append`: the columns compared, the ceiling, the part, the manifest;
   - the contract, on the key the datasource will be at.
3. **The result**: `mode: "append"`, `appended`, `base_key`, `output_key` (the manifest, or the
   key given when nothing was added), `rows_written` (the rows **added**: what the run wrote),
   `rows` (the datasource's), `columns`, `parts`, `cursor`, `dropped`.
4. **The swap** (`finalizeIngest`), the datasource locked:
   - nothing added: the «refreshed» date and the run that refreshed it; nothing else;
   - added, and the datasource still points at `base_key`: its key, rows and columns move; the
     previous manifest, when there was one, is queued as an object;
   - added, and the datasource moved meanwhile: the run fails («The datasource changed while it
     was being refreshed: nothing was added. Run the refresh again.») and what it wrote is
     queued;
   - a run launched as an append whose result is not an append's fails, and what it wrote is
     queued.
5. **A run that does not succeed** queues its manifest (as an object) and its part.

The run's notes say `mode` (`append` or `sync`), `rows_added` and `parts`; the Runs page shows
«1,204 rows added · 5 parts».

## The condition

The cursor's value comes from the manifest or the files as `{kind, max}` (`parts-write`). It is
written into the query as a literal, never bound (**verified**: the drivers are handed a text),
after being checked against its own form (digits; a date; a timestamp), so nothing of it can be
read as SQL. The column is quoted as the sort keys are.

The imports hand over a timestamp that carries a zone at the source as the UTC instant
(**verified** for Oracle and SQL Server, where the code says so; **assumed** for the others), so
the literal must be read as UTC where the column carries a zone and as it is where it does not,
without knowing which:

| Database | Whole number, decimal | Date | Timestamp |
|---|---|---|---|
| PostgreSQL | the digits | `'2026-02-01'` | `'2026-02-01 00:00:00.000005+00'`, untyped: the column's type decides, and a column with no zone ignores the zone (documented) |
| MySQL, MariaDB | the digits | `'2026-02-01'` | `'2026-02-01 00:00:00.000005'`: read in the session's zone, as the values were handed over |
| ClickHouse | the digits | `toDate('2026-02-01')` | `toDateTime64('2026-02-01 00:00:00.000005', 6, 'UTC')`, and the column compared a second time cut to the same digits (below) |
| SQL Server | the digits | `'2026-02-01'` | `'2026-02-01T00:00:00.000'`, untyped, with three digits when the rest is zero (a `datetime` takes no more) and seven otherwise: converted to the column's own type, a `datetimeoffset` reads it as UTC |
| Oracle | the digits | `DATE '2026-02-01'` | `TIMESTAMP '2026-02-01 00:00:00.000005'`, the session's time zone set to UTC for the refresh |
| Trino | the digits | `DATE '2026-02-01'` | `TIMESTAMP '2026-02-01 00:00:00.000005'`, the session's time zone UTC |

A query of SQL Server that begins with `WITH` cannot be wrapped (**verified**: `_tsql_query`):
an append on it is refused, asking for a view or a query without it. One that ends with
`ORDER BY` (and has no `TOP`) is refused too, with a sentence: the server takes no `ORDER BY`
inside what the condition is put around, and the datasource's sort keys order the rows.

The cursor's column is quoted as the sort keys are, except on Oracle, where it is quoted as it
is: it is the name the database handed over, not one someone typed, and Oracle would read a
typed `created_at` as `CREATED_AT`.

**A column finer than what the datasource holds.** ClickHouse's `DateTime64` of 7 or 8 digits
reaches a datasource cut to the microsecond (**verified**: the import). Compared as it is, its
highest row would be past its own cut value and be added again at every refresh. So on
ClickHouse a timestamp is compared twice: `col > value AND toDateTime64(col, n, 'UTC') > value`,
the first for the table's index, the second exact. The same may hold for Trino's
`timestamp(7..12)` and SQL Server's `datetime2(7)` if their drivers hand over microseconds
(**assumed**, not run): they are on the list of what is run before the release.

The session's zone is set to UTC (Oracle, Trino) for every read of an incremental refresh, the
first one of a datasource still empty too. A sync is a whole import and keeps the session it
always had: a query whose values depend on the session's zone (`CURRENT_DATE`, a cast of a
column with a local zone) may give a sync and a refresh different values. Known, and said in
the guide's page of the two databases when they are run.

**Run** on 2026-12-01, live, each database set to a zone that is not UTC (the session of
PostgreSQL in America/New_York, the server of ClickHouse in America/Sao_Paulo): for every
cursor, a refresh with nothing new added nothing, five new rows were added exactly once, and a
third refresh added nothing again.

| Database | Source | Cursors run |
|---|---|---|
| PostgreSQL 16 | a table, and a query | `bigserial`, `int`, `numeric` (handed over as a floating-point number), `timestamp(6)`, `timestamptz`, `date` |
| ClickHouse 24.8 | a table | `UInt64`, `DateTime`, `DateTime64(3)`, `DateTime64(6)`, `DateTime64(6, 'Europe/Rome')`, `Date`, `Decimal(18, 2)` |

A text column was refused on both. **Not run**: MySQL, MariaDB, SQL Server, Oracle and Trino,
whose condition is tested as text only; they are on the list of what is run before the
release.

## The API

- `DatasourceOut` gains `refresh_mode`, `cursor_column` and `in_parts` (told by the key).
- `PATCH /datasources/{id}` takes `refresh_mode` and `cursor_column`. Append needs a cursor that
  is one of the datasource's columns, of a type that may be one; a datasource that is not read
  from a table or a query of a database, or has no columns yet, is refused with a sentence.
  Back to `snapshot` forgets the cursor. EDIT on the folder, as the rest of the panel.
- `POST /datasources/{id}/refresh?whole=true` is the sync. Without it, the datasource's mode.
- A flow group's cell of kind `sync` names a datasource: RUN on its folder and CONNECT on its
  connection's, as the Refresh cell. Not in the same step as a Refresh or a Compact cell of the
  same datasource.

## Where the code goes

```
gateway/app/db/migrations/versions/0048_incremental_datasources.py
gateway/app/models/datasource.py, blob_deletion.py         the fields
gateway/app/schemas/models.py                              DatasourceOut, DatasourceUpdate, FlowGroupCell.kind
gateway-go/internal/db/db.go                               SchemaRevision
gateway-go/internal/runlaunch/runlaunch.go                 ManifestKey, PartKeyOf, the append's request
gateway-go/internal/api/runs_reconcile.go                  the swap, the notes, what is queued
gateway-go/internal/api/datasources*.go                    the fields, the PATCH, ?whole=true
gateway-go/internal/api/jobs_group.go, flow_groups.go      the Sync cell
backend/app/ingest/db_source.py                            the condition, the rows left on disk for the append
backend/app/tasks/jobs.py, api/routes/                     the task's `append`, the route
frontend/pages/datasources.vue                             the mode, the cursor, the help, «Sync now»
frontend/pages/flow-group.vue, runs.vue                    the Sync cell, the notes
docs/capabilities/incremental-datasources.md               the guide's page the help sends to
```

## Testing strategy

- Engine (`pytest`): the condition as text for every database and kind; a value that is not of
  its form is refused; the task on an in-memory storage with a stand-in driver: rows added, none
  to add, columns changed, the ceiling, a cursor all NULL; a worker's task without `append` is
  the import of today, byte for byte in what it asks.
- Live: PostgreSQL and ClickHouse, each with a whole-number and a timestamp cursor (with and
  without zone on PostgreSQL): two refreshes add exactly the new rows.
- Gateway (Go, on the real schema): the launch's request in each mode; the four outcomes of the
  swap; what each queues; the PATCH's refusals; the Sync cell; a refresh not started while a
  compaction runs.
- Frontend: the panel's choice and its refusals, the Sync cell among the cells, the notes.
- The test cluster: a table of the cluster's PostgreSQL refreshed by append three times,
  compacted by a group, synced; on Chrome and Firefox.

## Boundaries

- Always: leave a datasource in snapshot mode exactly as it is; write a value into SQL only
  after checking its form.
- Ask first: another migration, a new setting.
- Never: read the source whole in an append; add rows when the datasource holds no cursor value;
  convert a datasource to append by itself.

## As built (2026-12-01)

As specified, with what was learnt on the way:

- **A column the driver cannot type takes the datasource's type.** MySQL, MariaDB and Trino
  are read through a path that types a column from its first rows: one that is all NULL in the
  new rows came out as text, and the rows were refused as «not the datasource's» at every
  refresh. In an append, and only there, such a column takes the type it has in the
  datasource, before the one the database declares. A whole import gives it the declared type
  (since the release after 1.5.7; it was text, and the first value after 50,000 rows stopped the
  import).
- **Oracle: a whole second is compared as a `DATE`** (`TO_DATE(…)`), and only a value with a
  fraction as a `TIMESTAMP`: against a `TIMESTAMP` Oracle converts a `DATE` column, and no
  index on it serves.
- **A refresh and a compaction** of one datasource: the refresh route answers 409 while a
  compaction runs («This datasource is being compacted…»); the scheduler skips the slot; a
  flow group's Refresh and Sync cells wait for it.
- **A Sync cell waits for an import already going and then reads the source itself**, where a
  Refresh cell takes that import's outcome as its own: an import already going may be an
  append.
- **A sync is marked from its launch** (`notes: {"mode": "sync"}`): its result is a whole
  import's and says nothing of it.
- **Found by the review of 2026-12-01 and put right**:
  - the refresh route read the datasource before it took its place in line: an append that had
    ended and that nobody had looked at yet moved the datasource in between, and the refresh
    asked for was launched on the version before, to fail as «changed while it was being
    refreshed». The datasource is read again once in line;
  - a deleted datasource queued the key read before the deletion: a refresh that ended in
    between left the version it wrote with no owner. The key is read with the row locked;
  - a step closed because its orchestration was interrupted queued nothing of what it may
    have written (a compaction's file, an append's list and part);
  - a flow group's Refresh or Sync cell that first waited for a compaction had only what was
    left of its time for the refresh itself: each wait has its own;
  - an append is launched only on a datasource in the engine's own bucket (otherwise the
    whole import of always, which brings it there);
  - an append whose datasource was deleted, or was refreshed by a later run, while it ran is a
    failed run, not a success that «added N rows»;
  - a refresh with nothing new names, as its key, the version the datasource is on (the list
    it would have written never was);
  - SQL Server: a query that ends with `ORDER BY` failed every append with the server's own
    error; it is refused with a sentence;
  - Oracle: the cursor's column was put in uppercase, as a typed name is, and a column created
    in quotes was not found;
  - what a refresh raises for too many parts, for a list that cannot be read and for a source
    that is not there reached the run as the error's class around its arguments: the task's
    backend rebuilds an exception from its arguments, and these could not be rebuilt;
  - a decimal cursor of more than 28 digits could not be written out;
  - a datasource whose file could not be read was told it had «no value in its cursor».
- **Found on the way, in the import itself, and fixed** (**measured** on ClickHouse 24.8): a
  `DateTime64` of 1, 2, 4, 5, 7 or 8 digits was imported at the wrong moment (the year 7593, or
  2532, for a moment of 2026), in every datasource read from ClickHouse, incremental or not.
  The server hands it over as a timestamp in the unit that holds its digits; the import read it
  as an integer in that many decimals. It was met here because a cursor on such a column never
  moved.
- The Python gateway carries the new cell kind and the fields in its models, its schemas and
  the assistants' tools; the append itself is the Go gateway's, as every new function.
- Tests: `backend/tests/test_db_incremental.py` (the condition for every database, the task,
  the route, the two deletions), `gateway-go/internal/api/incremental_test.go` (the launch,
  the four outcomes of the swap, what each queues, the checks of the mode),
  `gateway/tests/test_agent_objects.py` (the Sync cell in the assistants' tools).

## Not here

- The mode chosen while creating the datasource.
- Text cursors; a cursor of several columns; `>=` with a window of overlap.
- A contract evaluated without downloading (`parts-consumers`).
- The number of parts shown on the datasource (the run's notes say it; the catalog does not
  keep it).

## Open questions

None.
