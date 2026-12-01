# Spec: flows and flow groups in the trash (`trash-runs`)

Status: **written on 2026-12-01.** A module of `docs/specs/trash-map.md` (**the map**); it
stands on `trash-core.md`. Where this spec says nothing, those hold. It adds nothing to the
schema and no setting.

## Objective

The two kinds whose deletion takes a history of runs with it: **flows** and **flow groups**.
Today that history is lost at once; in the trash it is kept and comes back with the object.

Success: with the trash on or off the deletion leaves every other table as today
(`trash-guard`'s tests); restored, the catalog is what it was before, runs and links included.

## Decisions

| Kind | Kept | Cut, tied again | Left as today |
|---|---|---|---|
| Flow | the flow, its versions, **its runs**, its dbt texts, its chats with their turns | `datasources.flow_id` (what it published); `runs.parent_run_id` of the runs its own started | who is in its editor (`flow_presence`, emptied by the scheduler); favourites |
| Flow group | the group, **its runs** | `runs.parent_run_id` of the runs its own started | — |

| Topic | Decision |
|---|---|
| A long history | Kept in the database, by the statement that deletes: nothing of it passes through the gateway. **Measured** through the routes on the development machine: 50,000 runs with 2 kB of error each, 16 s to delete and 18 s to restore (1 s to delete before the trash); a few thousand, about a second. **A deletion or a restore that has begun ends**, whatever becomes of the request: a proxy that gives up waiting does not undo it |
| A run still open when its flow was deleted | A flow's deletion is not refused while it runs, today as before. Its open runs are kept as they are and **come back closed**: failed, «Interrupted: the flow was deleted while this run was open», at the moment of the restore. No notice and no webhook: nothing happened now. A group cannot be deleted while it runs |
| A conversation with the assistant about the flow | Back with the flow, but one of somebody deleted meanwhile: deleting a user deletes their conversations |
| The schedule | Back, with its author. A next time that passed is counted from now |
| What a run pointed at that is gone (who launched it, a datasource, a script, a folder it published into) | Back without it, as the core says. A datasource or a script that is in the trash ties its runs again when it is restored |
| A flow's notices | The connection they go through cannot be deleted while the flow is there; while the flow is in the trash it can. Then the flow does not come back before it: «restore it first». Once the connection is gone for good, the flow comes back without it |
| A datasource the flow published, deleted meanwhile | The flow comes back; the datasource, when restored, points at it again |
| What uses the flow by its id (a flow group's cells, another flow's node, a report's Pushmail) | Not checked by the deletion today, and not now: broken while the flow is in the trash, working again when it is back with its id |

## Where the code goes

```
gateway-go/internal/trash/kinds.go     the two kinds; a kind's own runs
gateway-go/internal/trash/restore.go   an open run comes back closed
gateway-go/internal/api/flows.go, flow_groups.go
```

## Testing strategy

- `trash-guard`'s two tests, on and off, each followed by its restore: the catalog as before.
- A flow deleted with a run open: restored, the run is failed with its sentence, and the flow
  can run again (the index of one live run a flow).
- A flow and the datasource it published, deleted and restored in the four orders: the
  datasource points at the flow again in each (with `trash-datasources`).
- A flow whose notices' connection was deleted meanwhile: refused until the connection is back;
  back without it once the connection is gone for good.
- A run's parent in a flow group that was deleted after the flow: back unlinked; the group
  restored, linked again.
- The schema's test with the two kinds.

## Open questions

None.
