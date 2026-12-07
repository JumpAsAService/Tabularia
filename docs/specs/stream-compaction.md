# Spec: a consumer's small parts merged (`stream-compaction`)

Module of the consumers of a stream (`stream-consumers-map.md`, «Too many parts, much sooner»).
Decided by the owner on 2026-12-07: a datasource holds at most `INGEST__MAX_PARTS` files (64), a
batch a minute reaches it in an hour, and a consumer stopped there is a consumer nobody can use.

## Objective

The newest small parts of a datasource fed by a consumer are merged into one by themselves, in
the background, while batches keep arriving: the datasource stays far below the ceiling. At the
ceiling all the same the consumer **waits** for a merge instead of stopping.

## Decisions

| Topic | Decision |
|---|---|
| What is merged | The **trailing run** of the list: its last parts, each under `merge_below_mb` (128 MB by default), when they are at least `merge_parts` (12 by default). They become one part, in their place, in their order: rows and types as they were. The large parts before them are left alone |
| At the ceiling | When the list is within `merge_parts` of the ceiling, the last `merge_parts` parts are merged whatever their size: there is always a way on |
| The settings | `merge_parts` (2 – 60, default 12) and `merge_below_mb` (1 – 1,024, default 128) in the consumer's settings, in its form under «Batch and start» |
| Who merges | The orchestrator's loop of the consumers, every round, for each consumer that is on and each of its two datasources held in parts; one merge of a datasource at a time (an advisory lock, on the one connection the merge uses: it never asks the pool for another), at most two merges at once, in the background: the round does not wait for it |
| A merge that fails | Tried again after a wait that doubles, from a minute to an hour; written as a failure of the consumer, source `merge`, on the Runs page, and its recovery when a merge goes through again |
| How | Two calls of the engine. `merge-tail` writes the merged file **without touching the datasource**, at a key the gateway chose; then, in the datasource's line (as a batch's commit), `replace-parts` writes the next list: the current one, the merged parts replaced by the new one. Batches committed meanwhile only added parts after them, and stay. A compaction that ran meanwhile, or anything else that changed those parts: the merged file is dropped, nothing changes |
| The batches | Never wait for a merge, but for its last step (the datasource's line, a list written). A batch refused because the list is at the ceiling is answered `409 full`: the pod waits as for a compaction, and goes on after the merge |
| What is deleted | After the swap: the list before (alone) and each merged part, a grace later, as every replaced object |
| The whole compaction | Stays a Compact cell of a flow group (sorted, one file): for a stream of several GB a day, at night |
| Runs | A merge is not a run: not on the Runs page, but for a merge that fails (above). The datasource's version changes as with a batch |

## The engine

- `POST /files/merge-tail {bucket, key, part_key, below_bytes, at_least}` → `{merged: false}`, or
  `{merged: true, replaced: [keys], part: {key, rows, bytes}, columns}`. Near the ceiling the last
  `max(2, min(at_least, ceiling))` parts whatever their size (a ceiling set lower than
  `merge_parts` still leaves a way on). `key` is a list of parts,
  `part_key` the part of a list name in the same datasource's folder. Synchronous; DuckDB on
  disk.
- `POST /files/replace-parts {bucket, key, replaced, part: {key, rows, bytes}, manifest_key}` →
  `{key, rows, parts}`; 409 when `replaced` is not a run of the current list. It reads only the
  list.
- `append-part` at the ceiling: 409 (was 422), its sentence.

## Testing

The engine: the run chosen (sizes, the ceiling's fallback), rows, order and types kept, the
swap refused when the list moved. The gateway: a merge swapped while a batch was committed
between its two steps; a compaction between them; `full` answered and the pod going on. On the
test cluster: a consumer at one batch every 5 seconds, `merge_parts` 4, an hour without a stop.
