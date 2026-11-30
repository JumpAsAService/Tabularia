# Spec: a datasource in parts (`parts-format`)

Status: **written on 2026-11-30; the owner settled its one question the same day (64 parts, and the ceiling in Administration → Settings); its six pieces built the same day, see «As built».** First module of
`docs/specs/incremental-datasources-map.md` (**the map**), which holds the owner's decisions, the
order of the modules and the measurements this spec leans on. Where this spec says nothing, the
map holds. Words as in the map: **verified**, **measured**, **assumed**.

## Objective

Let the engine read a datasource that is kept as several Parquet files and one manifest, exactly
as it reads a datasource that is one file: the same previews, counts, flows, reports and exports,
the same answers.

Nothing here writes parts and nothing here is seen by a person: this module is the ground the
next ones stand on (`parts-write` makes the parts, `parts-lifecycle` moves and deletes them,
`db-incremental` is the first thing a person can choose). It is tested with manifests made by
the tests.

Success: for every engine, a table read as one file and the same table read as three parts give
the same rows, columns and types through preview, count, profile, export and a flow's run; a
manifest that breaks a rule is refused with a sentence that names the rule; no reader ever opens
a manifest as if it were Parquet.

## Decisions

| Topic | Decision |
|---|---|
| What points at the parts | **A manifest in the storage**, and the datasource's `key` is the manifest's key (the map, «A datasource in parts») |
| How a manifest is recognised | **By its key**: under `datasets/` and ending in `.parts.json`. No request to the storage, no look at the content |
| Who may write one | **Only the engine**, in `parts-write`. This module trusts a manifest because nothing a person controls can put an object at such a key (verified: uploads, outputs and copies all write at keys the gateway or the engine make) |
| Columns | **The same in every part**, names and types, in the same order. The reader does not reconcile parts; the writer guarantees it |
| The list given to an engine | **Explicit**, part by part, never a pattern over a folder: a folder also holds parts of runs not published and of versions being deleted |
| Ceiling | **64 parts** by default (owner, 2026-11-30: «64 is fine, let us put it in the settings»), from the map's measurement: about 25 ms a part on every query. It is `INGEST__MAX_PARTS` in the environment and **a setting of Administration → Settings**, in the engine's «Import» group, live (read each time it is used), 2 to 256 from the panel. It binds the writers. The reader accepts up to 1,024, so that lowering the setting never makes a datasource unreadable |
| One file | A datasource of one file is read by the code of today, untouched: no manifest, no resolver on its path beyond one test of the key's ending |
| Identity | **The manifest's key.** The step cache, the Viewer's copy on the external ClickHouse, the remembered counts and the existence check take a source by its key and keep doing so (verified: `cache.source_fingerprint`, `MatViewStore._sid`, `rowcount.count_key`, `_source_exists`) |
| What cannot read parts yet | **Refuses with one message**, the same everywhere: «This datasource is kept in parts: *what* cannot read it yet. Compact it first.» A compaction makes one file, which everything reads |

## The manifest

A JSON object, UTF-8, at most 1 MB, written once and never changed.

```json
{
  "format": "tabularia.parts",
  "version": 1,
  "rows": 8000000,
  "columns": [{"name": "id", "dtype": "Int64"}, {"name": "ts", "dtype": "Datetime(time_unit='us', time_zone=None)"}],
  "parts": [
    {"key": "datasets/12/20261129T020000Z-1a2b3c4d.parquet", "rows": 7900000, "bytes": 210012345},
    {"key": "datasets/12/20261130T020000Z-5e6f7a8b/000000.parquet", "rows": 100000, "bytes": 2700123}
  ],
  "cursor": {"column": "id", "max": 8000000}
}
```

- `columns` is what the catalog keeps for a datasource today: names and the engine's type names.
- `parts` are in the order they were added. The first may be the one file the datasource was
  before its first append, wherever that file is.
- `cursor` belongs to `parts-write` and `db-incremental`; this module carries it and does not
  read it. A reader ignores any member it does not know.

A manifest is refused, with a sentence naming the rule, when:

- it is not a JSON object, is larger than 1 MB, or its `format` is not `tabularia.parts`;
- its `version` is not 1 (a higher one: «written by a newer Tabularia»);
- `parts` is empty or holds more than 1,024;
- a part's `key` is not a string of the characters `A-Z a-z 0-9 . _ / -`, does not start with
  `datasets/` or `out/`, does not end in `.parquet`, holds a `..` segment, or comes twice;
- a part's `rows` or `bytes` is not a non-negative integer, or `rows` is not the sum of the
  parts' rows;
- `columns` is empty.

The parts are in the manifest's bucket: a manifest names no bucket.

## The resolver

One module, `engine/parts.py`, and nothing else in the engine reads a manifest:

- `is_manifest(key)`: the test on the key.
- `load(storage, bucket, key)`: the manifest, checked. A manifest never changes, so a process
  remembers the last 256 it read. A key that is not there is the source that is not there
  (`SourceNotFoundError`, as today).
- `keys_of(storage, source)`: the parts' keys, or the source's own key when it is one file.
- `one_file(source, what)`: for a reader of exactly one file. It returns the key of a datasource
  of one file and raises the refusal above for a manifest, with `what` in the sentence.

A part that is not there is an error of the datasource, said with the datasource's key and the
part's: a manifest with a missing part is broken, not absent. The engines open the files of a
list as a query reaches them, not all at once (verified on DuckDB and Polars against a real
storage): a part that is gone is met while the query runs, and not at all by a query that stops
before it, such as the first rows of a preview. So every entry point of an engine reads what it
raises (`said_when_a_part_is_gone`): an object store's «no such object» that names a part of a
manifest the process has read becomes that sentence. No part is asked for in advance: one
request a part on every query is the price the map measured.

## The engines

Each engine's one place that turns a source into something to query asks the resolver for the
keys and opens them together. Whatever it did for one file (read in place or download, the time
zones made naive UTC, the names paired with the footer's) it does for the list.

| Engine | In place | Downloaded |
|---|---|---|
| DuckDB (`DuckContext.scan`) | `read_parquet([…])` on the `s3://` addresses | every part to the temporary folder, `read_parquet([…])` on the paths |
| Polars (`OperationContext.scan`) | `scan_parquet([…], storage_options=…)` | every part downloaded, `scan_parquet([…])` |
| chDB (`ChdbContext.scan`) | `s3()` on one address whose last segment is the list in braces | `file()` on the list in braces |
| External ClickHouse, transport `s3` (`s3_table_function`) | `s3()` as chDB, with the named collection or the keys as today | — |
| External ClickHouse, transport `push` | — | each part downloaded and inserted into the staging table, in order |
| BigQuery (`BigQueryContext.scan`) | `source_uris` with one address a part, each part asked for first (what BigQuery does of a listed file that is gone was never seen); the true column names from the first part's footer | — |

- A run of Polars downloads its sources (verified), so a datasource in parts costs it the disk
  of the whole table, as one file does today.
- **Verified** on the external ClickHouse 24.8 and on chDB (2026-11-30, against a throwaway
  storage): the list in braces of `s3()` and of `file()` holds names with `/` in them, so the
  parts of a datasource may be in several folders.
- **The external server reads the braces as a pattern** (verified on 24.8: three parts listed,
  one deleted, and the count was that of two, with no error). A part that is gone would be a
  table with fewer rows. So on the `s3` transport every part is asked for before the server is
  given the list, one request a part, and a missing one is the broken datasource it is. A part
  found is remembered as there for some tens of seconds, as every source already is. chDB,
  DuckDB and Polars raise by themselves when a query reaches a part that is gone.
- **Not run anywhere yet**: BigQuery. Its piece is built on the engine's documentation and its
  test doubles, and is tried on a real project before the release, which waits for every module
  anyway (the map).

## Counts, profile, the Viewer's copy

- **Rows** (`rowcount.parquet_rows`): the manifest's `rows`. No part is opened.
- **Footer statistics** (`profile.footer_stats`): each part's footer is read (one request a
  part) and joined: nulls added, the least of the least values, the greatest of the greatest. A
  statistic a part lacks is lacking for the whole, and the engine computes it as today.
- **The copy on the external ClickHouse** (`matview_count`, `matview_build`): the count is the
  manifest's; the copy is filled by one `INSERT … SELECT` from the list. It is named after the
  manifest's key, so a new version makes a new copy, as a refresh does today.
- **Existence** (`_source_exists`, BigQuery's check): the manifest alone.

## Readers of one file

Each calls `one_file` and so refuses a manifest with the one message (verified list):

- the file routes `POST /files/copy` and `GET /files/presigned`;
- `POST /scripts/input/export` (a script's input) and the dbt seed;
- the previous snapshot of a file or API datasource in append by key (`read_previous`).

**The contract's evaluation reads parts** (`contracts/service.py`): it downloads every part and
judges them together, as it downloads the one file today. It could not be among the refusals:
an incremental refresh hands its new version, a manifest, to the contract before the swap.

`DELETE /files/object` deletes the object it is given, a manifest like any other: what happens
to the parts is `parts-lifecycle`'s.

Everything that goes through an engine's `scan` (preview, count, profile, export, the reports,
the email attachment, a flow's inputs and joins, SQL scripts) reads parts with no change of its
own.

## Where the code goes

```
backend/app/engine/parts.py            the manifest, its rules, the resolver
backend/app/engine/storage_direct.py   the addresses of a list (DuckDB, Polars, chDB)
backend/app/engine/context.py          Polars
backend/app/engine/duckdb_engine.py    DuckDB
backend/app/engine/chdb_engine.py      chDB
backend/app/engine/clickhouse_engine.py  external ClickHouse, the Viewer's copy
backend/app/engine/bigquery_engine.py  BigQuery
backend/app/engine/rowcount.py, profile.py
backend/app/api/routes/files.py, scripts.py, dbt.py; contracts/service.py; ingest/file_templates.py, http_api.py
backend/app/core/config.py             INGEST__MAX_PARTS
backend/app/core/panel_settings.py     the ceiling among the panel's items
frontend/i18n/locales/*                its name and help, five languages
docs/engine-settings.md                its row
backend/tests/test_parts_*.py
```

No change to the gateway or to the database; the interface gains one row in Administration →
Settings, which lists the engine's items by itself. The configuration reference is generated
again for the new setting.

## Pieces

1. The manifest and the resolver, with every rule and its sentence; the ceiling as a setting,
   in the environment and in the panel.
2. DuckDB and Polars, in place and downloaded.
3. chDB and the external ClickHouse (both transports), and the answer to the assumption on the
   braces.
4. BigQuery.
5. Counts, footer statistics, the Viewer's copy.
6. The readers of one file refuse.

Each piece ends with its tests green and the engine's whole suite green.

## As built (2026-11-30)

- **A part that is gone is met while a query runs**, not when the source is opened (see «The
  resolver»): the entry points of the five engines carry `said_when_a_part_is_gone`.
- **The external ClickHouse and BigQuery ask for every part first**, because the server skips a
  listed file that is gone without a word (verified) and BigQuery was never seen doing either.
- **The contract's evaluation reads parts**; the other readers of one file refuse, as designed.
- The ceiling is `ingest.max_parts` (`INGEST__MAX_PARTS`), in the «Import» group of the panel.
- Tried against real servers: DuckDB, Polars and chDB reading in place from an S3-compatible
  storage; the external ClickHouse 24.8 on both transports. In CI the external ClickHouse runs
  the push transport only: the `s3` transport's test of parts runs where
  `CLICKHOUSE_TEST_TRANSPORT=s3` is set, which the CI does not do today.
- Not tried against a real service: BigQuery.

## Testing strategy

- `pytest`, in `backend/tests`, on small tables (rule of 2026-11-19).
- **Parity**: one table of a few thousand rows with every column type the engines' standard
  covers, written as one file and as three parts of unequal size; for each engine installed in
  the test environment, preview, count, profile, export and a run of a chain with a join give
  the same result on both. Run in place (against the test storage) and downloaded.
- **The rules**: one manifest for each rule broken, and the sentence it gets.
- **Identity**: the step-cache fingerprint and the copy's name of a datasource in parts are
  those of its manifest's key and change when the key does.
- **The refusals**: each reader of one file, given a manifest, answers with the one message and
  touches nothing.
- **A missing part**: the error names the datasource and the part.
- Nothing is measured again here: the timings are the map's.

## Boundaries

- Always: reach a datasource's files through the resolver; refuse rather than read a manifest as
  Parquet; keep a datasource of one file on the path of today.
- Ask first: any change to what the gateway sends for a source, any new setting beyond the
  ceiling, a migration (none is expected).
- Never: a pattern over a folder to find parts; a part outside the installation's bucket or
  outside `datasets/` and `out/`; a manifest taken from anywhere but a key ending in
  `.parts.json` under `datasets/`.

## Open questions

None. Answered on 2026-11-30: the ceiling is 64 parts, and it is a setting of the panel.
