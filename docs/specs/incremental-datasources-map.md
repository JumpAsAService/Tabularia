# Capability map: incremental datasources

Status: **phase 0 of the spec-driven method, written on 2026-11-30; the owner answered its four
questions the same day and settled the point born of them: the new rows go in **union**, there
is no merge by key («The owner's decisions»). Nothing is open.** It is the
map of the parts of the incremental refresh the owner asked for on 2026-11-30: the modules with
their stable ids, their dependencies and the order of construction, the large choices, what must
be measured before a module's spec, and the questions that are the owner's. No module spec is
written before this map is approved; each one is then written by module id
(`docs/specs/incremental-<module-id>.md`).

Words, as in the other specs: **verified** = read in this repository's code on 2026-11-30;
**measured** = run and timed, with where; **assumed** = known from an engine's documentation but
not run here, to be checked by the module that first depends on it.

## Objective

Today a refresh reads its source whole and writes the datasource whole. For a table of a
database that grows by a few thousand rows a night out of hundreds of millions, almost all of
that work reads and writes what was already there.

An **incremental datasource** reads from its source only what is new since the last refresh and
writes only what changes. It is a choice made on one datasource, beside the whole refresh of
today, which stays as it is and stays the default.

Who uses it: whoever creates or manages a datasource read from a database, and whoever builds a
flow that publishes a datasource.

Success: a table of a billion rows of which a hundred thousand are new is refreshed in the time
those hundred thousand rows take, with a worker's memory no higher than for a small table; the
flows, the Viewer, the reports and the contracts read it like any other datasource; a datasource
left on the whole refresh behaves exactly as before, byte for byte in what it stores.

## The owner's decisions (2026-11-30)

| Question | Decision |
|---|---|
| Which datasources | **Both** the ones read from a database and the ones a flow publishes |
| Size | «We must always think of enormous databases that do not fit in memory. Polars is limiting in this; DuckDB at least must cover it»: whatever is written here (a part, a compaction) is written by **DuckDB, on disk**, never in memory, whatever engine computed the rows (rule of 2026-11-22: never everything in RAM) |
| Rows deleted at the source | **A sync now and then** (see «Two complementary operations»). No soft-delete column |
| The whole refresh | «We must not take away the whole refresh of today. It must be an alternative»: the snapshot mode is **kept as it is and stays the default**; incremental is chosen per datasource, and can be left again |
| How the new rows enter | «What merge? They go in **union**»: an incremental refresh **adds** the rows it read to the ones already held. No key, no row replaced. A row modified or deleted at the source is put right by a sync |
| Two complementary operations | «Two complementary logics: one is the **sync** (downloads everything again), the other is the **compaction** (compacts the n files into a single file)». Both are a person's to run, by hand or on a schedule; neither happens by itself |
| Columns that change at the source | The refresh **fails**, naming the columns, **until someone runs a sync**, by hand or scheduled. No sync nobody asked for |
| Existing datasources | **Nothing is converted.** A datasource becomes incremental when a person chooses it |
| Order | The one of this map (the owner: as is most convenient): database datasources first, the flows after |
| Release | **When everything is built.** No release holds a datasource in parts that some part of the app refuses. On 2026-11-30 the owner asked for a sub-version with the work done so far: it holds the reading of parts and the Compact cell and nothing that adds a part, so no datasource can be in parts in it and the rule holds |
| Where a compaction is scheduled | **In a flow group** (the owner, 2026-11-30: «let us put the compaction of a datasource inside the flow group»): a cell of its own, beside the Refresh cell. A datasource has no compaction schedule of its own |
| The rows after a compaction | **Sorted by the datasource's sort keys** (the owner, 2026-11-30) |
| A compaction from a flow | **An Output node may ask for it** (the owner, 2026-11-30: «the possibility, in a flow's Output node, to run the compaction, always if requested»): a choice of the Output that publishes by append, off unless a person turns it on. With it, the run that added its rows compacts the datasource before it ends. Part of `flow-output-incremental` |
| Help beside the choice | **A help beside the option, which sends to the documentation** (the owner, 2026-11-30): the Output's «compact after the run», and with it the choice of the append mode on a datasource's form, each carry a help mark with one or two sentences and a link to the guide's page |
| The migration | **Approved in advance by the owner on 2026-11-30** («fine for the migration»): the one `db-incremental` needs, below |

## What exists (verified)

- **File and API datasources already have two modes**, snapshot and append by key (`mode`,
  `keys` in their `source_ref`; the gateway passes the current snapshot as `previous`). The merge
  is in memory: the previous snapshot is read whole with Polars, joined and written again
  (`ingest/file_templates.py`, `ingest/http_api.py`).
- **Database datasources have no incremental mode.** Their `source_ref` is plain text (a table's
  name or a query), not JSON, and no route changes a datasource's source after its creation.
  The import itself streams: batches to a Parquet writer on a temporary file, then one upload.
- **Datasources a flow publishes are written whole**: every engine writes one Parquet at the key
  the gateway chose; the gateway points the datasource at it when the run closes.
- **A datasource is one object.** The engines receive `{bucket, key}` and nothing else. The step
  cache, the Viewer's copy on the external ClickHouse, the row counts and the profile identify a
  source by its key alone, and rely on a key never changing content: no etag, no size.
- **The swap is the gateway's.** It makes the new key, launches the task, and when the task has
  succeeded (and the contract, evaluated by the engine on the new file, has not refused it) it
  moves `key`, `rows`, `columns` in one transaction and queues the old object for deletion after a
  grace period longer than any run (`pending_blob_deletions`). A failed refresh changes nothing.
- **One refresh of a datasource at a time** (an advisory lock and a 409). A flow that publishes
  over a datasource is ordered by run id only: the older run is dropped if a newer one published.
- **No history of a datasource's versions** and no sweep of orphans under `datasets/`.
- **The gateway never reads the storage and the engine has no database**: whatever the two share
  travels in a task's request and in its result.
- **Only one place reads many files as one table**: the loop on the external ClickHouse, with a
  glob and `schema_inference_mode = 'union'`.

## The large choices

### A datasource in parts

An incremental datasource is kept as **parts**: several Parquet files and one small **manifest**
that lists them. A refresh adds parts and replaces only the parts whose rows change; the others
are not read and not written.

- **The manifest is an object in the storage, and it is what the datasource's key points at**
  (`datasets/<id>/<moment>-<hex>.parts.json`). It is written once and never changed, like a
  snapshot today. So the catalog keeps one immutable key per version, the swap stays the
  gateway's transaction of today, and the step cache, the Viewer's copy and the permissions on a
  key keep working unchanged: a new version is a new key.
- **The engine resolves a manifest into its parts in one place.** Every reader goes through it;
  a reader that needs exactly one file and has not learnt parts yet **refuses with a message**,
  never reads a manifest as if it were Parquet.
- **No table for the parts in the catalog's database**, because the gateway does not read the
  storage and the engine has no database: the list lives where the engine can write it.
- The manifest carries what must not be recomputed: the rows and the columns of the whole, each
  part's rows and bytes, the highest value of the cursor column.
- **Parts of one version have the same columns and types.** When the columns change at the
  source the refresh fails, naming them, until a sync is run (the owner's decision).
- It is Tabularia's own list, the smallest thing that works. An open table format, tried on a
  branch and set aside by the owner on 2026-11-28, is not resumed here.

### One incremental mode beside the snapshot: append

| Mode | What is read from the source | What happens to the rows |
|---|---|---|
| **Snapshot** (today, the default) | everything | the datasource is rebuilt |
| **Append** | rows whose cursor is past the highest one already held | added as a new part, in union with the others; nothing is rewritten |

- **The cursor** is a column that only grows and that a row keeps for life (a sequence, a
  creation time). Its highest value is in the manifest, so it always matches the version the
  datasource points at.
- **Nothing is merged** (the owner's decision): no key, no row replaced, no part rewritten. So
  the cursor must not be a column that changes when a row is modified: with a modification time
  as the cursor, a row modified at the source is read again and **added again**, beside its old
  version. The form says so where the cursor is chosen.
- **Rows modified or deleted at the source** reach the datasource with a sync, not with a
  refresh.
- A mode that replaces rows by key, and one that replaces the last days whole, are not in this
  map: «Not now».

### Sync and compaction

Two operations beside the incremental refresh, complementary (the owner's words and decision):

- **Sync** downloads everything again: the source is read whole, exactly as a snapshot refresh
  does, and its one file replaces every part. It is what brings in the rows modified or deleted
  at the source and the columns that changed. By hand («Sync now») and on a schedule as a
  **cell of a flow group**, as the compaction is (`db-incremental`).
- **Compaction** does not touch the source: it writes the n parts the datasource has into **one
  file**, sorted by the datasource's sort keys, and the datasource points at that. It is a
  **cell of a flow group** (`compaction-cell`): by hand with the group's «Run now», on a
  schedule with the group's, after the refreshes it follows in the grid. A datasource has no
  compaction or sync schedule of its own: its own schedule is its refresh's.

Both end in one Parquet file, the datasource of today: a manifest exists only between an
appended part and the next sync or compaction. Neither runs by itself. Each is a run of the
datasource like a refresh: one at a time with the refreshes, the contract evaluated on what it
wrote, the pointer moved only when it has succeeded.

A datasource may gather more parts than the engines read well (the ceiling is a number
`parts-format` measures). A refresh that would pass it fails, asking for a compaction; the form
proposes a compaction schedule when the append mode is chosen, so that nobody meets the ceiling.

### A run's files live in the run's own folder

Everything a run writes goes under a folder named after the key the gateway gave it
(`datasets/<id>/<moment>-<hex>/`), and its manifest beside it. So:

- a run (a refresh, a sync, a compaction) that fails, is refused by the contract or is abandoned
  leaves a folder nobody points at:
  the gateway, which knows the run's key, queues the folder for deletion without needing the
  task's result;
- a run that succeeds leaves the previous manifest without a use (after an append) or the
  previous manifest and all its parts (after a sync or a compaction); the gateway queues them
  with the grace period of today;
- a deleted datasource queues its whole folder.

### The swap must know what it appended to

An appended version is the version current when the run started plus the new part. The gateway
moves the pointer only if the datasource still points at that version; otherwise the run fails,
saying the datasource moved while it ran, and nothing is lost. Refreshes are already one at a
time; this closes the case of two flows publishing into the same datasource.

## Modules

| Module id | Responsibility | Depends on |
|---|---|---|
| `parts-format` | The manifest (format, key, limits) and its one resolver in the engine. The five engines read a datasource in parts; row counts, profile and existence answer from the manifest. Every other reader of one file refuses with a message | — |
| `parts-write` | Given the current version and a file of new rows: the new part and the new manifest (append). Given a version in parts: its one file (compaction), written by DuckDB on disk within the worker's memory budget. No database, no gateway: tested on files | `parts-format` |
| `compaction-cell` | A flow group's Compact cell: the engine's task, the gateway's launch, the swap that checks the version the compaction read, the manifest and the parts queued for deletion, the cell in the editor (**built on 2026-11-30**, `docs/specs/incremental-compaction-cell.md`) | `parts-write` (its compaction) |
| `parts-lifecycle` | The gateway and the engine's file routes around a manifest: the run's folder, deletion of dropped parts, of a refused run and of a deleted datasource, duplication, the swap that checks the base version, sizes in the administration | `parts-format` |
| `db-incremental` | Database datasources: the mode and the cursor; sync and compaction by hand and on their schedules; the refresh that fails when the columns changed; where the settings are kept and how they are changed, the form, the run's notes, the guide | `parts-write`, `parts-lifecycle` |
| `parts-consumers` | What needs one file learns parts or receives one built for it: outputs to S3, SFTP, a database and email, exports, script inputs, dbt seeds, notebooks, the data APIs' pods, contracts on a table too large to download | `parts-format` |
| `flow-output-incremental` | An Output that publishes into a datasource by append (its rows in union with the ones held) instead of rewriting it; the Output's own choice «compact after the run», off by default; sync and compaction of such a datasource | `parts-write`, `parts-lifecycle` |
| `flow-incremental-read` | A flow whose input reads only the rows past what its destination already holds | `flow-output-incremental` |

Build order: `parts-format` → `parts-write` (its compaction first, then `compaction-cell`; the
append after), `parts-lifecycle` → `db-incremental` → `parts-consumers` →
`flow-output-incremental` → `flow-incremental-read`.

Nothing is released before the last module (the owner's decision), so no release holds a
datasource in parts that an email attachment or a data API refuses. While the modules are being
built, on the development line, a reader that has not learnt parts yet still refuses with a
message and never reads a manifest as Parquet: that is what keeps a half-built state safe.

## Risks and what must be measured first

| Module | Risk | Measured before its spec |
|---|---|---|
| `parts-format` | An engine that reads a list of files slower than one file, or that caps the length of the list | **Measured, below**: a fixed price a part, no cap met. Left for the module: the external ClickHouse server and BigQuery, when one can be reached |
| `parts-format` | The Viewer's copy on the external ClickHouse is rebuilt whole at every new version | How long it takes on the sample's large tables; whether it must wait for a later module |
| `parts-write` | A compaction writes the whole table once, on the worker's temporary disk, as a snapshot refresh does today | Time, and the disk it needs, on 42 million and on a billion rows |
| `parts-lifecycle` | Deleting a folder by its prefix is new: today every deletion names one object | A review of its own on the deletions, as the swap had |
| `db-incremental` | A cursor that does not only grow, or rows committed late with an older cursor, are silently missed until the next sync; a cursor that changes with a modification adds the row twice | Nothing to measure: the form says both where the cursor is chosen, and the guide shows the sync as the remedy |
| `flow-incremental-read` | A flow with joins or aggregations is not right when fed only new rows | Its spec decides which flows may ask for it |

### Measured on 2026-11-30: reading parts from a remote bucket

A table of 8 million rows and 8 columns (213 MB, zstd, sorted by `id`), read in place from the
installation's remote bucket by a worker of the test cluster, as one file, as 64 parts and as
512 parts, the parts given as an explicit list. Median of three runs, each in a new process;
one session, and the network varied (single runs between one and three times the median).

| Engine | Shape | count | sum, filter on the sorted column | group by | first 100 rows | open and schema |
|---|---|---|---|---|---|---|
| DuckDB 1.5.4, 16 threads | 1 file | 0.24 s | 1.16 s | 3.74 s | 1.87 s | 0.27 s |
| | 64 parts | 2.59 s | 1.94 s | 4.15 s | 1.91 s | 0.15 s |
| | 512 parts | 14.29 s | 14.46 s | 14.67 s | 12.71 s | 0.24 s |
| Polars 1.41.2 | 1 file | 0.35 s | 1.84 s | 4.00 s | 1.81 s | 0.26 s |
| | 64 parts | 1.61 s | 1.65 s | 4.48 s | 0.60 s | 0.23 s |
| | 512 parts | 9.30 s | 7.01 s | 10.48 s | 0.46 s | 0.24 s |

What it says:

- **Every part costs a fixed price to open, whatever the query**: about 25 ms a part on DuckDB.
  At 64 parts a query is some tenths of a second to two seconds slower; at 512 every query takes
  about fourteen seconds, and the data read is the same.
- **A filter on the sorted column does not skip parts**: the engine opens every file to learn
  that it has nothing to give.
- **No engine refused a number of files**: DuckDB and Polars read 512 from the bucket; the
  embedded ClickHouse (26.11) read a list of 64, 512 and 1,500 names in braces from local files,
  with and without `glob_expansion_max_elements` raised. The cap assumed above was not met.
- So **the ceiling of parts is a matter of time, not of a limit**: it is **64** (the owner,
  2026-11-30), a setting of Administration → Settings, and a compaction schedule keeps a
  datasource well under it.
- A count of the rows need not open any part: the manifest holds it.

Not measured: the external ClickHouse server (off), BigQuery (no credentials), the embedded
ClickHouse on the bucket, more than 512 parts on the bucket, parts of unequal size.

## Migrations

One is expected, in `db-incremental`: where a database datasource keeps its mode and its cursor
(its `source_ref` is plain text and cannot hold them; the compaction's schedule is a flow
group's, so it needs no column). The owner approved it in advance on 2026-11-30; its spec
still says exactly what it adds before it is written. `parts-format`, `parts-write` and `compaction-cell` need none:
the manifest is an object. `parts-lifecycle` adds one column, in that same migration
(`pending_blob_deletions.with_parts`: a `reason` is a text for people, not something to decide by).

## Not now

- Seeing rows deleted at the source without a sync (a soft-delete column, a log of
  changes).
- A mode that replaces rows by key (a row modified at the source replacing its old version
  without a sync), and one that replaces the last N days whole.
- The append by key that file and API datasources already have stays as it is, in memory: it is
  not moved onto parts here.
- Versions of a datasource kept and restored.
- The Viewer's copy on the external ClickHouse updated by parts instead of rebuilt.
- Changing a datasource's table or query after its creation.
- Reading parts written by anything but Tabularia.

## Open questions

None.

## Answered (2026-11-30)

- *The order*: as in this map.
- *Where a datasource in parts cannot be used at first*: it does not arise, nothing is released
  before everything is built.
- *Columns that change at the source*: the refresh fails until a sync is run.
- *Existing datasources*: nothing is converted; the person chooses.
- *Compaction into one file and a merge by key*: there is no merge; the new rows go in union, and
  a compaction always makes one file.
