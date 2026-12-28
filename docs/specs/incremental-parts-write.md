# Spec: writing a datasource in parts (`parts-write`)

Status: **written on 2026-11-30 and approved by the owner the same day, with the two answers
below («Answered»).** Second module of
`docs/specs/incremental-datasources-map.md` (**the map**); it stands on
`docs/specs/incremental-parts-format.md` (**the format**), built the same day. Where this spec
says nothing, the map and the format hold. Words as there: **verified**, **measured**,
**assumed**.

## Objective

Two operations of the engine, on files, with no database and no gateway:

- **append**: given the version a datasource points at and a Parquet file of new rows, the next
  version, which is the same files plus one;
- **compact**: given a version in parts, the one file that holds the same rows, sorted by the
  datasource's sort keys when it has them.

A sync needs nothing here: it is a snapshot refresh, which already writes one file.

Nobody sees this module either. `db-incremental` calls it from the import of a database,
`flow-output-incremental` from a flow's run; `parts-lifecycle` deletes what it leaves behind.

Success: after an append the datasource read through any engine is the old rows followed by the
new ones, and no old file was read or written; after a compaction it is the same rows in one
file, sorted by the datasource's sort keys; neither holds the table in memory, whatever its size;
a file of new
rows that does not have the datasource's columns is refused with a sentence that names them.

## Decisions

| Topic | Decision |
|---|---|
| How new rows enter | **In union** (the owner, 2026-11-30): the new file becomes one more part. No key, no row replaced, no old part touched |
| One refresh, one part | The rows a refresh read are one part, whatever their number. The import already streams them to one Parquet file on the worker's disk (verified), with row groups of the installation's size |
| No new rows | **Nothing is written.** The task answers with the key the datasource already points at and «0 rows added»: no manifest, no part, no new version |
| Columns | The new file must have **the datasource's columns: the same names, in the same order, with the same types**. Otherwise the append is refused, naming what was added, removed or changed, and asking for a sync (the owner: the refresh fails until someone runs one) |
| The ceiling | An append that would leave more parts than `INGEST__MAX_PARTS` is refused, asking for a compaction (the map, «Sync and compaction») |
| The cursor | The manifest keeps the highest value of the cursor column among all the rows held. After an append it is the greater of the previous one and the new file's |
| Compaction | **Always one file** (the owner), written by **DuckDB on disk** within the worker's memory budget. **Sorted by the datasource's sort keys** (the owner, 2026-11-30), as the import sorts a snapshot; with no sort keys, the parts in the order they were added and the rows in the order they have |
| Where the files go | The new part and the manifest go where the gateway's key says (the map, «A run's files live in the run's own folder»). This module never chooses a key |
| What it deletes | **Nothing.** It says which objects the new version no longer needs; `parts-lifecycle` deletes them after the grace period |

## Append

```
append(storage, bucket, current_key, new_rows_path, manifest_key, cursor_column=None) → result
```

`current_key` is what the datasource points at: one Parquet file, or a manifest. `manifest_key`
is the key the gateway made for this run, `datasets/<id>/<moment>-<hex>.parts.json`; the part is
written at `datasets/<id>/<moment>-<hex>/000000.parquet`.

1. The new file's footer is read: its rows and its columns. With no rows, the answer is «nothing
   new» and nothing else happens.
2. The datasource's columns are the manifest's, or the one file's footer when it is not in parts
   yet. They are compared with the new file's, by name, order and type.
3. The parts the next version will have are counted against the ceiling.
4. The new file is uploaded as the part.
5. The manifest is written: the previous parts as they were (a datasource of one file becomes
   its first part, with the rows of its footer and its size), then the new one; the rows of the
   whole; the columns; the cursor.

The result: the manifest's key, the rows of the whole and the rows added, the columns, the number
of parts, the cursor's value, and nothing to delete but the previous manifest when there was one.

The manifest is written last: a run that dies before leaves a part nobody lists, in the run's own
folder, which the gateway queues for deletion without the task's answer (the map).

**The columns' types are the file's own**, as Parquet says them. A column that was all NULL when
the datasource was first read has the type the database declares, where the import knows it (MySQL,
MariaDB and Trino since the release after 1.5.7), and is text otherwise. One that is text stays
text: a later refresh that brings numbers in it is a change of type, refused like any other.

## The cursor's value

```
highest(storage, bucket, key, column) → value or nothing
```

What `db-incremental` asks before reading the source: the highest value of `column` among the
rows the datasource holds.

- From the manifest, when it keeps the cursor of that column.
- Otherwise from the footers (the least and greatest values every row group says), one request a
  file.
- Otherwise, when a footer does not say them, by a query that reads that one column.
- Nothing, when the datasource holds no row or every value of the column is NULL: the next
  refresh reads everything.

The value is kept in the manifest as JSON with its type beside it: a number as a number; a date,
a time and a decimal as text in their plain form, so that nothing is lost between the engine,
the manifest and the query sent to the database. Which types may be a cursor is
`db-incremental`'s to say; this module keeps integers, decimals, dates, timestamps and text, and
refuses a floating-point or a nested column.

## Compact

```
compact(storage, bucket, manifest_key, file_key, sort_keys=()) → result
```

One statement of DuckDB: every part read in the order of the manifest, copied to one Parquet file
on the worker's temporary disk, with the import's compression, then uploaded at `file_key`, a
key the gateway made as for a snapshot. The row groups are DuckDB's own size (122,880 rows, what
a flow's output written by DuckDB has), or the installation's `INGEST__PARQUET_ROW_GROUP_ROWS`
when that is smaller: DuckDB holds a row group in memory while it writes it, outside what it can
spill (**measured**: with groups of a million rows a table of 85 MB could not be written within
64 MiB; with DuckDB's size it is, sorted, spilling some 70 MB).

- **With sort keys** (the datasource's own, which the gateway sends: the engine has no database)
  the statement orders the rows by them, ascending, as the import asks the database to
  (verified: a plain `ORDER BY` of the keys), NULLs last (the import leaves the place of the
  NULLs to each database; here it is one). The sort is DuckDB's, out of core: past the memory budget it spills to the temporary
  directory. A sort key that is not a column of the datasource is refused with a sentence naming
  it. Rows equal on every sort key keep no promised order.
- **With no sort keys** the rows keep the order of the parts and, inside a part, their own
  (`preserve_insertion_order`).

- The connection has the memory and the threads `duckdb_budget` gives every connection of the
  engine, and spills to its temporary directory past them (verified: the engine's own budget).
- The parts are read in place when the storage can be addressed, downloaded one at a time
  otherwise.
- **The disk it needs is the size of the table**, once, as a snapshot refresh needs today
  (verified: the import writes the whole file to the temporary disk before the upload); **with
  sort keys, about that much again** while the sort runs, for what it spills (assumed: to be
  measured with the time, below).
- The rows written are counted and must be the manifest's: a compaction that lost or gained a
  row fails and writes nothing.
- A datasource of one file is not compacted: the answer is its own key and «nothing to do».

The result: the file's key, its rows and columns, and what the new version no longer needs: the
manifest and every part.

## Where the code goes

```
backend/app/engine/parts_write.py     append, highest, compact, their errors
backend/app/engine/parts.py           writing a manifest (the one place that knows its shape)
backend/tests/test_parts_write.py
```

No route, no task, no setting: the callers are the next modules'.

## Pieces

1. The manifest written from its parts, and read back by the format's own reader.
2. Append: the columns compared, the ceiling, the part and the manifest; «nothing new».
3. The cursor's highest value, from the manifest, the footers and the query; its JSON form.
4. Compact, with the rows checked.

## Testing strategy

- `pytest`, in `backend/tests`, on small tables (rule of 2026-11-19), against the tests' storage
  and, for the reads in place, the throwaway S3 of the CI.
- **Append**: a datasource of one file and then three appends is read by DuckDB and by Polars as
  the rows in the order they came; no old part was downloaded or uploaded (the storage counts);
  the manifest passes every rule of the format.
- **Refusals**: a column added, one removed, one renamed, two swapped, one with another type: one
  test each, with the sentence; the ceiling reached; a file with no rows.
- **A run that dies**: a part uploaded and no manifest leaves the datasource exactly as it was.
- **The cursor**: an integer, a decimal, a date, a timestamp and a text column, each from the
  manifest, from the footers and from the query; all NULL; the value back from its JSON form
  equal to the value put in.
- **Compact**: with no sort keys the file read back equals the parts read in order, row for
  row; with sort keys it holds the same rows (compared as a multiset) and they are in the keys'
  order, NULLs last; a sort key that is no column is refused; the row groups are
  no larger than the installation's setting; a manifest whose part is gone fails and uploads nothing; under a memory
  budget smaller than the table the compaction still ends (a table of 1.2 million rows, some 85 MB in memory, sorted within 64 MiB: below a few tens of megabytes DuckDB does not work at all).
- **Measured before the release**, on the sample's large tables: the time and the disk of a
  compaction of 42 million rows, with and without sort keys.

## Boundaries

- Always: write the manifest last; refuse instead of reconciling columns; leave every deletion to
  the lifecycle.
- Ask first: a part larger than one file, a new setting.
- Never: read an old part to append; hold a table in memory; choose a key; delete an object.

## Open questions

None.

## Answered (2026-11-30)

- *The order of the rows after a compaction*: sorted by the datasource's sort keys (the owner).
  The price, an out-of-core sort of the whole table at every compaction, is accepted; a
  datasource with no sort keys keeps the order of its parts.
- *A refresh that reads no new row*: the simplest and least intrusive way (the owner): it
  succeeds, changes nothing and says «0 rows added» in the run's notes. No new version.

## As built (2026-11-30)

All four pieces. The compaction first, for a flow group's Compact cell
(`docs/specs/incremental-compaction-cell.md`); the append and the cursor's value the same day.

- **The manifest's writer** is `parts.write(storage, bucket, key, listed, columns, cursor)`. What
  it writes is first read by the reader's own rules, so a writer cannot leave a list a reader
  refuses; a list longer than `INGEST__MAX_PARTS` is refused there, for every writer
  (`TooManyPartsError`, «Compact it first»). `parts.document` is the same check without the
  upload: the append asks it before it uploads its part, so a list it could not write leaves no
  part behind.
- **Append** is `parts_write.append(storage, bucket, key, rows_path, manifest_key,
  cursor_column)`, as specified. Its answer: `appended`, `key`, `rows`, `rows_added`, `columns`,
  `parts`, `cursor`, `dropped` (the previous manifest, or nothing when the datasource was one
  file). With no rows: `appended` false, the key it was given, and the storage is not asked
  anything. Learnt while building it:
  - of an old file only a footer is ever read, with one ranged request: the one file's when it
    becomes the first part (its rows, its columns, its size), nothing at all once the
    datasource is in parts;
  - the manifest keeps the types as text, written when it was made. Before a refusal the
    newest part's own footer is asked: a later version that writes a type another way must
    not refuse every refresh until a sync;
  - the refusal names what changed: «added: …; removed: …; changed type: qty (Int64 →
    String)», or «in another order: …».
- **The cursor** in the manifest is `{"column", "kind", "max"}`, `kind` one of `integer`,
  `decimal`, `date`, `timestamp`, `text`:

  | `kind` | `max` | Beside it |
  |---|---|---|
  | `integer` | a JSON number, whatever its width (an unsigned 64-bit one too) | |
  | `decimal` | text, plain, with the digits of its scale: `"12.20"` | |
  | `date` | `"2026-02-01"` | |
  | `timestamp` | `"2026-02-01 00:00:00.000005"`, with the digits of the column's unit | `unit` (`ms`, `us`, `ns`: 3, 6 or 9 digits), and `zone: "UTC"` when the column carries a time zone (the value is then in UTC) |
  | `text` | itself | |

  A date and a timestamp never pass through a type that would round them: they are taken as the
  file stores them (days, or the unit's count since 1970) and written out digit by digit.
- **The cursor's value** is `parts_write.highest(storage, bucket, key, column)`: the manifest's
  when it keeps the cursor of that column (no file is asked); otherwise each file's footer, one
  request a file; a query on that one column, by DuckDB, when a row group does not say its
  greatest value, and always for text (a writer may cut a long text short in the statistics).
  After a compaction or a sync the datasource is one file with no manifest: its footer answers.
- **Compact** is `parts_write.compact(storage, bucket, key, file_key, sort_keys, progress)`, as
  specified, with these things learnt while building it:
  - the row groups are DuckDB's own size, not the import's («Compact», above): DuckDB holds a
    row group in memory outside what it spills;
  - with sort keys the connection is told it need not remember the order it read
    (`preserve_insertion_order = false`): the statement's `ORDER BY` is kept all the same, and
    the sort needs less memory;
  - **the types are kept, or the compaction refuses** (**measured**: DuckDB reads a timestamp
    to the millisecond as one to the microsecond and writes it so; a categorical comes back as
    text, a duration as a number, a time zone other than UTC as UTC). A column to the
    millisecond is cast back to it in the statement. For a type DuckDB does not have, the
    compaction fails naming the column and both types and uploads nothing: a file of other
    types would make the next rows added «not the datasource's». Read in the imports from a
    database (`ingest/db_source.py`), not run driver by driver: their timestamps are to the
    milli-, micro- or nanosecond, with no zone or in UTC, and they make no categorical; what a
    flow's Output may write is `flow-output-incremental`'s to say.
- Its answer carries `dropped`, the manifest and every part, and `sorted_by`. It deletes nothing.
- **The contract is not evaluated again** on a compacted file, against the map («the contract
  evaluated on what it wrote»): the rows are the ones the contract judged when they entered, and
  a rule about freshness would refuse a compaction for a reason that is not the compaction's.
- The task is `app.tasks.jobs.compact_task`, queued by the engine's `POST /files/compact`
  (internal, keys of the datasets only). The append and the cursor have no task of their own:
  the import of a database calls them (`db-incremental`).
- Tests: `backend/tests/test_parts_write.py`, 66, among them the sort of a table of 85 MB within
  64 MiB. Not done yet: the measure on 42 million rows.
