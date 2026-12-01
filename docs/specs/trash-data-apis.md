# Spec: data APIs in the trash (`trash-data-apis`)

Status: **written on 2026-12-01.** A module of `docs/specs/trash-map.md` (**the map**); it
stands on `trash-core.md`. Where this spec says nothing, those hold. It adds nothing to the
schema and no setting.

## Objective

A deleted data API goes to the trash with what is under it. Its pods are removed as today,
because it is no longer among the data APIs; restored, it is among them again in the state it
had, and the orchestrator brings its pods back.

Success: with the trash on or off the deletion, from Explore and from Administration, leaves
every other table as today; restored, the catalog is what it was before, but what the
orchestrator knew of its pods; **its keys work again**.

## Decisions

| Topic | Decision |
|---|---|
| Kept | The data API, its versions, its resources, its keys (their hashes: the keys given out work again) and its usage |
| Of the moment | What the orchestrator saw of it and of its pods (`data_api_status`, `data_api_pods`): written again at its next round |
| How | Everything under a data API leaves today by its keys, in one `DELETE`. The rows are now deleted by statements, a table at a time, so that they are kept; with the trash off the catalog is left the same |
| Its state | Back as it was. One that answered answers again once its pods are up |
| Its address | Unique in the installation. Taken meanwhile: the restore is refused, saying so (the name can be changed at the restore, the address cannot: whoever calls it knows it) |
| A datasource it publishes, deleted meanwhile | Cannot be deleted while the data API is there; while it is in the trash it can. Then the restore is refused, naming the datasource: in the trash, «restore it first» |
| The installation's ceilings | A restore is held to them as a creation and an activation are: the most data APIs, and, for one that comes back active, the most pods of the active ones. Past them it is refused with their sentence |
| Its creator, deleted meanwhile | A data API is deleted with its creator (its key says so): it is not restored |

## Where the code goes

```
gateway-go/internal/trash/kinds.go       the kind; a taken address
gateway-go/internal/trash/restore.go     the sentence of a taken address
gateway-go/internal/dataapis/store.go    Delete, through a keeper
gateway-go/internal/api/data_apis.go, data_apis_admin.go
```

## Testing strategy

- `trash-guard`'s test (from Explore and from Administration), on and off, followed by the
  restore: the catalog as before, but the two tables of the moment.
- Restored while its datasource is in the trash: refused, naming it; after the datasource's
  restore, restored.
- Its address taken meanwhile: refused with its sentence. Its creator deleted: refused.
- The schema's test with the kind.

## Open questions

None.
