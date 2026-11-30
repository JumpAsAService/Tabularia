# Spec: a flow group's Compact cell (`compaction-cell`)

Status: **asked for by the owner on 2026-11-30 («let us put the compaction of a datasource
inside the flow group») and built the same day.** A module of
`docs/specs/incremental-datasources-map.md` (**the map**); it stands on the compaction of
`docs/specs/incremental-parts-write.md` and on the format of
`docs/specs/incremental-parts-format.md`. Words as there: **verified**, **measured**,
**assumed**.

## Objective

A person schedules the compaction of a datasource kept in parts where the rest of the night's
work is scheduled: in a flow group, as a cell, after the refreshes it follows. By hand it is the
group's «Run now».

Success: a group with a Compact cell on a datasource in parts leaves the datasource as one
file with the same rows, sorted by its sort keys, and its parts queued for deletion; on a
datasource that is one file the cell succeeds at once and starts nothing; a compaction never
loses a version of the datasource written while it ran.

## Decisions

| Topic | Decision |
|---|---|
| Where | A new kind of cell, `compact`, with the datasource's id, as a Refresh cell has. No setting of its own, no panel |
| Which datasources | The gateway takes any datasource the person may run. The editor offers the ones a refresh or a flow writes (`database`, `flow`): the only ones that can be in parts |
| Rights | **RUN on the datasource's folder.** No connection is used: the source is not read |
| One file already | **Nothing is launched**: the gateway tells a datasource in parts by its key alone (as the engine does), and the cell succeeds at once |
| With a refresh | A refresh and a compaction of the same datasource **cannot share a step** (refused when the grid is saved, and said in the editor). At run time the cell waits for a refresh or a compaction already going, then looks at the datasource again: another compaction's outcome is not taken as the cell's (one that lost its race failed for a version that is no longer the datasource's) |
| The swap | The run keeps the key the datasource pointed at when it was launched. The datasource moves onto the file **only if it still points there**; otherwise the file is queued for deletion and the run fails with «The datasource changed while it was being compacted: nothing was changed. Run the compaction again.» |
| What a compaction is not | **Not a refresh**: `refreshed_at`, `updated_at` (the lists show it as the day of the data) and the order of the refreshes (`snapshot_run_id`) are left as they are, so a refresh that started before the compaction and ends after it still wins. No webhook event, no row in the performance page |
| A compaction that does not succeed | Its file, which the task may have uploaded already, is queued for deletion; the datasource is as it was. A datasource deleted while it was compacted: the run fails saying so |
| Deletions | The manifest and the parts the engine names, each queued with the grace period of a replaced snapshot. Only keys of the managed data folders, never the file just written, at most a manifest and 1,024 parts; the manifest in any case |
| The contract | Not evaluated again (`incremental-parts-write.md`, «As built») |
| Migration | **None.** A cell's kind is text in the group's definition; a run's kind is text |

## How it runs

1. The cell checks that the datasource and the person still exist and that the person has RUN.
2. In line with every other starter of the datasource's refresh (the same advisory lock): an
   import or a compaction still going is given back to the cell, which waits; a datasource
   that is one file ends the cell; otherwise the engine is asked (`POST /files/compact`, with
   the datasource's key, the key of the new file and its sort keys) and a run of kind
   `compact` is recorded, child of the group's run, with the key it read in `input_key`.
3. The run is followed like any task of the engine. When it has succeeded, in the transaction
   that closes it, the datasource is locked and the swap of «Decisions» happens.
4. The cell succeeds or fails with the run.

A refresh is **not** made to wait for a compaction: it may end while the compaction runs, and
the swap's check then drops the compaction's file. Tying the two the other way belongs to
`db-incremental`, with the append whose swap needs the same check.

## Where the code is

```
backend/app/tasks/jobs.py              compact_task
backend/app/api/routes/files.py        POST /files/compact
gateway/app/schemas/models.py          the cell's kind (the Go models are generated from it)
gateway-go/internal/runlaunch          Compact, InParts, LiveWrite
gateway-go/internal/api/jobs_ingest.go startCompactionIfFree
gateway-go/internal/api/jobs_group.go  compactCell, the rights a scheduled run checks
gateway-go/internal/api/runs_reconcile.go  finalizeCompact
gateway-go/internal/api/flow_groups.go     the cell checked when the grid is saved
frontend/pages/flow-group.vue          the cell, its catalog section, the rule of the step
frontend/pages/runs.vue                a compaction among the runs
```

The frozen Python gateway does not run the cell. Its helpers, which the assistants' tools use,
read, name and check one (`gateway/app/routes/flow_groups.py`,
`gateway/app/services/agent/group_tools.py`), so that a group with a Compact cell can be
described and planned by an assistant.

## Testing

- Engine: `backend/tests/test_parts_write.py` (the task's answer, the route's keys).
- Gateway: `gateway-go/internal/api/compaction_test.go`, on the real schema: the launch, the
  swap, a datasource that moved, one that is gone, one file, what is queued and what never is.
- Frontend: `frontend/tests/flow-group-cells.test.mjs`, `frontend/tests/run-groups.test.mjs`.
- By hand on the test cluster: a datasource put in parts by hand, a group with the cell, run.

## Not here

- «Compact now» on a datasource's own row, and a compaction schedule on the datasource: the
  group is the one place (the owner).
- A datasource that says in the list that it is in parts, and how many: `db-incremental`.

## The bug hunt of 2026-11-30

Three independent reviews (engine, gateway, interface and documents) and a run on the test
cluster, before the first push. Nothing lost data; what they found and what was done:

| Found | Done |
|---|---|
| On the external ClickHouse and on chDB the first rows of a datasource in parts were whichever part answered first, other rows at every request (**measured** on 24.8 and on chDB: four parts of 150,000 rows, the first fifty from the fourth) | A preview whose rows are the first ones reads the parts on one stream; a scan of everything keeps its threads. A test on parts large enough to race |
| The assistants' tools stopped on a group with a Compact cell, and a plan that rewrote the grid would have dropped it | The Python helpers read, name and check the cell; the tools plan it |
| A failed part or a refusal came back from a task with its sentence inside itself | The two errors are rebuilt from their arguments |
| An engine's error that named a part and held «404» for another reason (a plan printed with a filter on that value) read as «a part is gone» | The part is asked of the storage first; the list read last is the one named |
| A compaction that failed after its upload left its file for ever | The file of a compaction that did not succeed is queued for deletion |
| A cell took the failure of a compaction already going as its own | It waits, then looks at the datasource again |
| A compaction moved `updated_at`, the date the lists show for a datasource a flow publishes | Neither date moves |
| A datasource deleted while it was compacted left a run that said it had succeeded | The run fails saying so |
| The file could be asked at the key of a part; the route took any bucket; an empty manifest was a fault of the storage; a compacted file with other columns than the list's was uploaded | Refused, each with its sentence |
| An overwrite by a flow read the datasource's key without its lock, beside a compaction | Read under the lock |

Left as they are, known: a flow or a SQL script that writes the datasource in the same step as
its compaction is not refused by the grid (said in the guide); the temporary files of a task
killed outright stay on the worker's disk, as an import's do; a duplication and a data API on
a datasource in parts answer with the engine's status and not its sentence (`parts-lifecycle`,
`parts-consumers`); the ceiling of parts is a setting nothing enforces until the append exists.

