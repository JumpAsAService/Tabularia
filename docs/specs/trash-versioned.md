# Spec: the objects with versions in the trash (`trash-versioned`)

Status: **written on 2026-12-01.** A module of `docs/specs/trash-map.md` (**the map**); it
stands on `trash-core.md`. Where this spec says nothing, those hold. It adds nothing to the
schema and no setting.

## Objective

Six kinds whose deletion is their row and their versions go through the trash: **reports,
dashboards, saved scripts, SQL scripts, Bayesian models, notebooks**.

Success, for each: with the trash on or off its deletion leaves every other table as today
(`trash-guard`'s tests, unchanged but where «Decisions» says); restored, the catalog is what it
was before the deletion, but what is of the moment.

## Decisions

| Kind | Kept | Cut, tied again | Of the moment | Left as today |
|---|---|---|---|---|
| Report, dashboard | the object, its versions, its openings, **its share links** | — | the links' sessions | favourites |
| Saved script | the script, its versions | `runs.saved_script_id` | — | — |
| SQL script | the script, its versions | `runs.sql_script_id` | — | the datasource it wrote |
| Bayesian model | the model, its versions | — | — | its compiled binaries (a cache by the program's hash) |
| Notebook | the notebook (with its draft), its versions, what it read (`notebook_reads`) | — | its sessions, visitors and tickets | — |

| Topic | Decision |
|---|---|
| A report's or dashboard's share links | **They leave with it, in its transaction**, and come back with it: they answer again, each in the state it had, unless expired meanwhile. Today the scheduler removes them at its next round, within a minute, because the object is gone: the one thing this module changes with the trash **off** too, so that a link never outlives its object. A link whose creator was deleted meanwhile does not come back (its key deletes it with the creator) |
| What a restored report or dashboard still misses | The answer of the restore names the objects its datasets read that are in the trash (a datasource, a saved view, an SQL script, a connection): `missing: [{kind, object_id, name}]`. It is restored all the same: those were deleted after it, when nothing refused |
| Schedules | A saved script's and an SQL script's come back, as the core says |
| A run of a script still going when it was deleted | Cannot be: both deletions are refused while one is |
| A notebook's session jobs | Reaped by the orchestrator as today; a restored notebook has no session |
| What a notebook read of a datasource that is itself in the trash | Moves to the datasource's item, and comes back with it: in whichever order the two are restored, the notebook's reads are what they were |
| A scripting environment deleted meanwhile | The script or the notebook cannot be without it: the restore is refused, naming it |

## Where the code goes

```
gateway-go/internal/trash/kinds.go            the six kinds
gateway-go/internal/versioned/versioned.go    Delete, through a keeper
gateway-go/internal/api/versioned.go          the share links; what a restore misses
gateway-go/internal/api/scripts.go, sql_scripts.go, notebooks.go
gateway-go/internal/bayesmodels/save.go
gateway-go/internal/api/trash.go              `missing` in the restore's answer
```

## Testing strategy

- `trash-guard`'s six tests, on and off, each followed by its restore: the catalog as before,
  but the tables of the moment.
- A report's links: gone with it and back with it; one whose creator was deleted meanwhile is
  not; the scheduler's round on links finds nothing to do after a deletion.
- A report restored while a datasource it reads is in the trash: restored, and named.
- A script restored after its environment was deleted: refused.
- A schedule whose next time passed in the trash: counted from now, not fired.
- The schema's test (`TestNothingRefersToAKeptTableUnsaid`) with the six kinds.

## Boundaries

- Always: the statements of today, in today's order, through the keeper.
- Never: touch a refusal's check; keep what is of the moment.

## Open questions

None.
