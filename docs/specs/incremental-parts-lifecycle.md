# Spec: the life of a datasource's parts (`parts-lifecycle`)

Status: **written on 2026-11-30, with `incremental-db-incremental.md`, which is its first user.**
A module of `docs/specs/incremental-datasources-map.md` (**the map**). Where this spec says
nothing, the map, `incremental-parts-format.md` and `incremental-parts-write.md` hold. Words as
there: **verified**, **measured**, **assumed**.

## Objective

A datasource in parts is several objects, and the versions of one datasource share them: the
manifest an append writes lists every part of the manifest before it. Until now the gateway
queued for deletion one object at a time, the key a datasource no longer points at
(**verified**: `pending_blob_deletions`, swept by the scheduler after a grace period longer than
any run). This module says, for every place that queues a key, which objects go with it, so that

- a version nobody points at any more leaves nothing behind, and
- nothing a live version lists is ever deleted.

Nobody sees it.

## The two deletions

| What is dropped | When | What is deleted |
|---|---|---|
| **A version** | The datasource moved off it for good: a sync or a whole refresh replaced it, a flow published over it, a compaction wrote it into one file, the datasource was deleted | The key and, when it is a manifest, **every part it lists** |
| **An object** | A previous manifest after an append (its parts are the next manifest's too); what a run wrote and nothing points at | That one object |

A manifest queued as a version is read by the engine **when the deletion is carried out**, after
the grace period, not when it is queued: the gateway never reads the storage, and by then nothing
reads that version any more.

What a run of an append wrote and nobody points at (the run failed, was stopped, was refused by
the data contract, or found the datasource moved) is two objects, both known from the run's key
alone: its manifest, queued **as an object**, and its one part
(`datasets/<id>/<moment>-<hex>/000000.parquet`). Queueing that manifest as a version would delete
the parts of the datasource it tried to add to.

## Decisions

| Topic | Decision |
|---|---|
| Where the difference is kept | A column of `pending_blob_deletions`, `with_parts` (boolean, false unless said). It is the one thing this module adds to the catalog, in the migration of `db-incremental` |
| Who expands a manifest | The engine, in `DELETE /files/object` with `with_parts=true`: the parts under `datasets/` or `out/`, then the manifest. A manifest that is not there is a deletion done; one that cannot be read is deleted alone, and said in the log |
| The compaction | As built: the engine names what is dropped and the gateway queues each object. Its manifest is queued as a version too: the same objects twice, and a deletion of what is gone is a deletion done |
| A deleted datasource | Its key, as a version. Not its whole folder: a folder deleted by its prefix would take the files of a run still writing |
| Duplication, the data APIs, the other readers of one file | They refuse a datasource in parts with the one sentence («Compact it first»): `parts-consumers` |
| Sizes in the administration | Unchanged: they are counted by prefix (**verified**: `prefix_stats`), and the parts are under the datasets' prefix |

## Engine and gateway of different versions

Nothing of this is released yet, so no installation has parts and a version that does not know
them. For the record, what a mixed installation would do during an upgrade:

- an engine of the version before ignores `with_parts`: it deletes the list and leaves its
  parts, which nothing lists any more (space, never data);
- a gateway of the version before, on the new schema, replaces a datasource in parts by
  queueing its key as it always did: the list goes and its parts stay, as above;
- a worker of the version before refuses the task of an append, which fails (`db-incremental`).

None of the three deletes anything a datasource reads.

## Where the code goes

```
gateway/app/db/migrations/versions/0048_incremental_datasources.py   pending_blob_deletions.with_parts
gateway/app/models/blob_deletion.py                        the field
gateway-go/internal/api/runs_reconcile.go                  dropVersion, dropObject, dropRunOutput: every call site says which
gateway-go/internal/api/datasources_write.go               a deleted datasource: its key as a version
gateway-go/internal/api/jobs_scheduler_chores.go           the sweep passes with_parts
gateway-go/internal/runlaunch/runlaunch.go                 PartKeyOf
backend/app/api/routes/files.py                            DELETE /files/object?with_parts=true
```

## Testing strategy

- Engine (`pytest`): a manifest deleted with its parts leaves none of them and no manifest;
  without the flag only the manifest goes; a part outside the managed folders is left; a
  manifest that is gone is a 204; a broken one is deleted alone.
- Gateway (Go, on the real schema): each call site queues what its row of the table above says;
  an append that fails, is refused or is overtaken queues its manifest as an object and its
  part, never a version; the sweep sends the flag.

## Boundaries

- Always: say at every call site whether a version or an object is dropped.
- Never: expand a manifest when it is queued; queue as a version a manifest some datasource may
  still point at, or one that shares parts with it.

## Open questions

None.
