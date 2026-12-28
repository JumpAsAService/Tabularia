# Spec: tests of a flow (`flow-tests`)

Status: **decided by the owner on 2026-12-07** (the second of the four steps towards flows in
Git, after `flow-publish.md`). Its migration (0053) was approved in advance the same night.

## Objective

A flow carries **tests**: a few rows standing in for its sources, and what its result must be on
them. They run in a few seconds on small data, from the editor and at every publication; a
failed test **blocks the publication**, and an administrator may publish all the same, saying
why (the owner).

Success: a change that breaks what a flow promises (a filter that drops too much, a join that
duplicates rows, a column that becomes empty) is stopped before it reaches what runs.

## Decisions

| Topic | Decision |
|---|---|
| What a test is | A name; **test rows** for each source node of the flow (the first rows of the source, taken when the test is made: at most 200 a source); the **node checked** (an Output node, or any step); its **expectations** |
| Expectations | Rules of the kinds the data contracts have, on the checked node's result: the number of rows (equal, at least, at most); a column never empty; columns unique together; a column's accepted values; a column's range (at least, at most). And the **expected result**: the result's rows, taken when the test is saved, which the result must equal (same columns, same rows, in any order) |
| Where tests run | The draft, with its sources replaced by the test rows: the engine computes the checked node's result as a preview does (small data, synchronously), the gateway judges the expectations on it |
| When | «Run the tests» in the editor, any time; and before every publication: all of the flow's tests |
| A failed test | The publication is **refused** with what failed; an **administrator** may publish all the same with a reason, recorded in the audit and on the version |
| A flow with no test | Publishes as before |
| The unique rule | It **fails** when one of its columns is no longer in the result |
| A failed creation | When creating or changing a test fails halfway, the test rows already written are removed from the storage |
| What a test may read | What whoever runs it may: the operations asked of the engine pass the checks of a preview (the bucket, the managed areas, the right to every file they name). One that names a file of others fails, saying so |
| Test rows | Written once as a Parquet file of the engine's storage (`out/flow-tests/…`), with the columns and types of the source; kept with the test |
| Who | Whoever may edit the flow makes, changes and deletes its tests; whoever may open it runs them |

## The migration (0053)

`flow_tests`: `id`, `flow_id` (FK flows, deleted with the flow), `name`, `node_id` (the node
checked), `sources` (JSON: node id → `{bucket, key, rows, columns}` of the test rows),
`expectations` (JSON list of rules), `expected` (JSON: the expected result's columns and rows,
null when none), `last_outcome` (JSON, the latest run's), `last_run_at`, `created_by`,
`created_at`, `updated_at`. And `flow_versions.publish_forced_reason` (text, null): the reason of
a publication an administrator forced.

## The engine

`POST /files/rows-to-parquet` `{bucket, key, columns: [{name, dtype}], rows: [[…]]}`: at most
200 rows and 1 MB, written as one Parquet file with the columns' types (Polars dtypes as the
previews say them). Used to write the test rows. Nested types (lists, arrays, structs, and these
inside each other) are read from their text too, by a parser that evaluates nothing; their values
come as the preview's JSON (a list, an object, dates as ISO texts) and are converted to the
column's type, so a flow's steps meet the same types as on the source. A type the parser does not
read (a category, an object) is written as text.

## The gateway

- `GET/POST /flows/{flow_id}/tests`, `PATCH/DELETE /flow-tests/{test_id}`: the tests of a flow.
  Making a test takes, for each source node, the rows the editor read from it (at most 200),
  writes them through the engine, and keeps their keys.
- `POST /flows/{flow_id}/tests/run` (optionally one test): resolves the draft with each source
  node replaced by its test rows (`flowresolver`, as a scheduled run resolves it), asks the
  engine's preview of the checked node (limit: 1 000 rows, the most a preview gives: a test works on small data), judges the expectations, records
  the outcome on the test and answers it: per test, passed or failed, and per rule what was
  found.
- `POST /flows/{flow_id}/publish` runs every test first: a failure answers 409 with the
  outcome; `{"force_reason": "…"}` from an administrator publishes all the same (audit
  `flow.publish` with `forced: true` and the reason; the version keeps it).

## The interface

- In the editor, a **Tests** panel (a tab beside the preview): the flow's tests with their last
  outcome; **New test** (name, the node checked, the expectations, «take the current result as
  the expected result»); **Run the tests**; each test's outcome rule by rule.
- The Publish window shows the tests' outcome; on a failure it says what failed, and an
  administrator gets «Publish all the same» with a reason.

## Testing

Go: the routes, the resolution with test rows, every rule kind passing and failing, the expected
result, publication refused and forced. Engine: rows-to-parquet with types. Interface: panel,
window, five languages. Live on kind, Chrome and Firefox.
