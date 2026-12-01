# Spec: folders in the trash (`trash-folders`)

Status: **written on 2026-12-01.** The last kind of `docs/specs/trash-map.md` (**the map**); it
stands on `trash-core.md`. Where this spec says nothing, those hold. It adds nothing to the
schema and no setting.

## Objective

A folder is deleted only when it is empty, and with the trash a folder is empty as soon as
everything in it has been deleted. Were the folder then deleted for good, nothing that was in
it could come back. So a deleted folder goes to the trash too, **with its permissions**.

Success: with the trash on or off the deletion leaves every other table as today; restored,
the folder has the permissions it had; an object whose folder is in the trash says so, and
comes back once the folder has.

## Decisions

| Topic | Decision |
|---|---|
| Kept | The folder and its permissions |
| Cut, tied again | `runs.publish_project_id` (the runs that published into it) |
| Refusals | Today's, untouched: a subfolder, an object of any kind, a webhook limited to it; a personal folder, but for an administrator |
| An object whose folder is in the trash | Its restore is refused: «The folder «…» it was in is in the trash: restore it first». Whose folder is gone for good: refused, «no longer exists» |
| A folder whose parent is in the trash | The same. Whose parent is gone for good: it comes back at the top |
| A permission of a user or a group deleted meanwhile | Not restored: deleting a user or a group deletes their permissions |
| A user's own folder, deleted with the user | **Kept when something that was in it is in the trash**: otherwise none of it could come back. It comes back a folder of nobody (its owner is gone, and so are their permissions), for an administrator to give to somebody. An empty one with nothing of it in the trash is deleted for good, as before |
| The trash's list by folder | An item names the folder it was in by its id, which the folder has again when it is back |

## Where the code goes

```
gateway-go/internal/trash/kinds.go      the kind; what is tidied after a restore
gateway-go/internal/trash/restore.go
gateway-go/internal/api/projects.go     removeFolder, through a keeper
gateway-go/internal/api/users.go        a deleted user's own folder, not kept
```

## Testing strategy

- `trash-guard`'s test, on and off, followed by the restore: the catalog as before.
- A folder emptied into the trash and deleted: its objects are refused until it is back, then
  restored into it; everything as before.
- A subfolder restored after its parent was deleted for good: at the top.
- A permission whose user was deleted meanwhile does not come back; the others do.
- A user deleted with their own empty folder: the folder is gone and not in the trash. One whose
  folder was emptied into the trash: the folder is in the trash; restored, then what was in it,
  back as a folder of nobody.
- The schema's test with the kind: every table with a folder is one that keeps it from being
  deleted.

## Open questions

None.
