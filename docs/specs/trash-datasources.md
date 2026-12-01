# Spec: datasources in the trash (`trash-datasources`)

Status: **written on 2026-12-01.** A module of `docs/specs/trash-map.md` (**the map**); it
stands on `trash-core.md` and on `incremental-parts-lifecycle.md` (what is deleted of a
datasource's file). Where this spec says nothing, those hold. It adds nothing to the schema and
no setting.

## Objective

A deleted datasource goes to the trash with its contract, and **its file stays in the storage
for as long**: restored, it reads the same rows.

Success: with the trash on or off the deletion leaves every other table as today, but when the
file is due; restored, the catalog is what it was before the deletion and nothing is queued to
delete the file; at the end of its days, or deleted now, the file goes as a deleted datasource's
does today.

## Decisions

| Topic | Decision |
|---|---|
| Kept | The datasource, its contract with its versions and its reports, what notebooks read of it (`notebook_reads`, which today leaves by its key) |
| Cut, tied again | `runs.datasource_id` |
| Refusals | Today's, untouched: a saved view, a report, a dashboard or a data API that reads it |
| The file | Queued for deletion in the transaction, as today, **due at the end of the item's days plus today's grace** (with the trash off: today's grace, 75 minutes by default). Nothing new deletes a file: the scheduler's sweep of always does, with the parts of a datasource in parts |
| A restore | Takes the file out of the queue in its transaction. A file that is no longer queued was deleted: the restore is refused |
| An item whose days have ended | Is not restored, even if the scheduler's round has not taken it yet: the grace after it belongs to whoever still reads the file, as today. (In the core: it holds for every kind.) |
| «Delete now» | The file becomes due after today's grace from now |
| Reading the file by its key | Whoever launched a run that wrote or read the file can read it by its key for as long as it is there (today: the grace after the deletion). **While the datasource is in the trash nobody but an administrator reads its file by its key, nor, for a datasource in parts, anything under its prefix.** With the trash off nothing changes |
| The schedule of its refresh | Back; a next time that passed is counted from now |
| A refresh still running when it was deleted | Today its run stays, without the datasource; with the trash, tied again by the restore, and closed by the reconciliation of always |
| The flow that published it, the connection it reads from | Optional: gone, it comes back without; in the trash, tied again by their restore |

## Where the code goes

```
gateway-go/internal/trash/kinds.go          the kind
gateway-go/internal/trash/restore.go        an item whose days ended is not restored
gateway-go/internal/api/datasources_write.go
gateway-go/internal/api/trash.go            the file out of the queue at a restore; due after the grace at «delete now»
gateway-go/internal/objects/objects.go      a file in the trash is not read by its key
```

## Testing strategy

- `trash-guard`'s three tests (a file, a list of parts, no file), on and off; when the file is
  due in each; the restore: the catalog as before, the queue empty.
- A restore after the file left the queue: refused, nothing changed.
- An item whose days ended: not restored.
- «Delete now»: the file due after the grace from now, with its parts.
- The flow and the datasource it published, deleted and restored in the four orders: the
  datasource points at the flow again in each.
- Reading by key: who launched a run on the file reads it before the deletion, not while it is
  in the trash, and again after the restore; with the trash off, as today.
- The schema's test with the kind.

## Open questions

None.
