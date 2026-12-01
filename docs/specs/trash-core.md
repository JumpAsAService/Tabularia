# Spec: the trash's core (`trash-core`)

Status: **written on 2026-12-01. Its migration was approved by the owner the same day; what it
adds is said below, exactly («The migration»).** A module of `docs/specs/trash-map.md` (**the
map**); it stands on `trash-guard.md`. Where this spec says nothing, the map holds. Words as
there: **verified**, **measured**, **assumed**.

## Objective

What every kind's deletion will use: a way to run a deletion's statements **keeping what they
remove**, the restore, the end of the days, the routes, and the tests that guard every
kind. Two kinds go through it end to end, the two whose deletion is one row: **saved views**
and **connections**.

Who sees it: nobody yet but through the API (the pages are `trash-ui`).

Success: with the trash on, deleting a saved view or a connection leaves every table but the
trash's as today's deletion does; restoring it leaves the catalog as it was before the
deletion; with the trash off a deletion leaves the catalog as today's does (its statements are
today's, but where a module says it names what today leaves to a key of the database).

## Decisions

| Topic | Decision |
|---|---|
| The setting | `TRASH__RETENTION_DAYS` (`trash.retentionDays` in the chart), an integer from 0 to 3650, **7**. 0: the trash is off. **Also in Administration → Settings, under «History kept»** (the owner's request), in force at once: the panel's value over the environment's, as for every setting there. An object keeps the days it was deleted with |
| One item an object | A deleted object is one row of `trash_items`. An object is in the trash at most once (its id is never used again) |
| What is kept | Each row removed, as JSON by column name, in the order it was removed; each link cut, as the row's id and what the column was |
| A restore | One transaction: the item locked; the rows back, the last removed first; the links tied again where the row is still there and still unlinked; the item gone. Any refusal leaves everything as it was |
| A reference that is no longer there | Decided as if the row had been there when its target was deleted. **The target's deletion would have been refused** (a datasource's connection, a flow's notices' connection, a data API's datasource): the target was deleted after, when nothing held it; in the trash, the restore is refused, «restore it first»; gone for good, an optional column is restored empty and a required one refuses. **The target's deletion would have cut the link** (the flow that published a datasource, a run's datasource), or the target is not an object of a folder (a user): an optional column is restored empty; a row whose key is «deleted with its target» is not restored; a required one refuses, naming what is missing. The object's own row is never dropped: it refuses |
| A link handed over | When an optional column is restored empty because its target is in the trash, the link is written into the target's item: the target's restore ties it again |
| The name | Restored under its name, or under the one the administrator gives. A name already in the folder refuses, naming it |
| The folder | It must exist. In the trash: «restore the folder first». Gone: said |
| A schedule | Back as it was. A next time that has passed is counted again from now, not fired |
| Upgrades | A kept row is read by the names of its columns: a column the table has gained takes its default, one it has lost is ignored |
| The end of the days | The scheduler's round deletes the items due, with their rows, and records each in the audit |
| Who | List: administrators and observers. Restore, delete now: administrators |

## The migration

`gateway/app/db/migrations/versions/0050_trash.py`, one revision, additions only: two tables,
empty, which only the Go gateway reads and writes. No existing table changes.

**`trash_items`**: a deleted object.

| Column | Type | What it is |
|---|---|---|
| `id` | integer, key | |
| `kind` | text, ≤ 32 | `flow`, `flow_group`, `datasource`, `connection`, `saved_view`, `saved_script`, `sql_script`, `notebook`, `report`, `dashboard`, `data_api`, `bayes_model`, `folder` |
| `object_id` | integer | the object's id; unique with `kind` |
| `name` | text | its name when it was deleted |
| `project_id` | integer, nullable, indexed | the folder it was in (a folder's parent). Not a key: the folder may be deleted after it |
| `deleted_by` | integer, nullable | who deleted it. Not a key: a deleted user leaves the label |
| `deleted_by_label` | text, ≤ 320 | their e-mail then |
| `deleted_at` | timestamp | |
| `purge_at` | timestamp, indexed | when it is gone for good |
| `revision` | text, ≤ 32 | the schema's revision when it was deleted |
| `kept_rows` | integer, `0` | how many rows are kept for it |
| `kept_bytes` | bigint, `0` | and their size |

**`trash_rows`**: what is kept for an item, in the order it was removed.

| Column | Type | What it is |
|---|---|---|
| `id` | bigint, key | the order |
| `item_id` | → `trash_items`, CASCADE, indexed | |
| `table_name` | text, ≤ 63 | the table the row was in |
| `op` | text, ≤ 8 | `row`: a row removed. `link`: a column emptied |
| `column_name` | text, ≤ 63, nullable | for a link, the column |
| `row_id` | bigint, nullable; indexed with `table_name` | the id of the row removed, or of the row whose column was emptied (none for a table with no whole-number id): how a restore finds that something is in the trash without reading the JSON |
| `data` | text (JSON) | a row: its columns by name. A link: `{"id": …, "was": …}` |

`SchemaRevision` goes to `0050`.

## Keeping

```go
k, err := trash.Open(ctx, tx, days, trash.Item{Kind, ObjectID, Name, ProjectID, By})
k.Delete(ctx, "runs", "flow_id = $1", id)                      // DELETE FROM runs WHERE flow_id = $1
k.Cut(ctx, "datasources", "flow_id", "flow_id = $1", id)       // UPDATE datasources SET flow_id = NULL WHERE flow_id = $1
k.Drop(ctx, "notebook_sessions", "notebook_id = $1", id)       // of the moment: deleted, never kept
err = k.Close(ctx)
```

With `days` 0, `Open` writes nothing and the three run the statements in their comments,
today's. Otherwise:

- `Delete` runs the same `DELETE` with `RETURNING` the row as JSON, written to `trash_rows` in
  the same statement;
- `Cut` reads the rows the condition finds with what the column holds, locks them, empties the
  column and writes each id with what it was, in one statement;
- `Close` writes how many rows are kept and their size.

Tables and columns are names in the code, never a request's.

## The routes

Go only (`internal/server/go_only_routes.go`).

- `GET /trash?project_id=&kind=` → the items, the newest first: `id`, `kind`, `object_id`,
  `name`, `project_id`, `deleted_by` (the label), `deleted_at`, `purge_at`, `kept_rows`,
  `kept_bytes`. Administrators and observers.
- `POST /trash/{item_id}/restore` with `{"name": …}` or nothing → `{kind, object_id, name,
  project_id}`. Administrators. 404: no such item. 409: a refusal, with its sentence.
  Audit: `<kind>.restore`.
- `DELETE /trash/{item_id}` → 204. Administrators. Audit: `trash.purge`, with `by:
  "administrator"`.

## Pieces

1. The migration and the models.
2. `internal/trash`: keeping, the restore with the rule of the references, the end of the days.
3. The setting; the scheduler's round; the three routes.
4. Saved views and connections through it.
5. The tests that guard, over every kind (the kinds not yet in the trash are named as such, and
   the list must empty).

## Where the code goes

```
gateway/app/db/migrations/versions/0050_trash.py
gateway/app/models/trash.py                   the two tables, for the migrated schema
gateway-go/internal/trash/                    keep.go, restore.go, kinds.go
gateway-go/internal/api/trash.go              the routes; what a handler opens an item with
gateway-go/internal/api/saved_views_write.go, connections_write.go   the two deletions
gateway-go/internal/api/jobs_scheduler.go     the round
gateway-go/internal/config/                   TRASH__RETENTION_DAYS
gateway-go/internal/db/db.go                  SchemaRevision
```

## Testing strategy

Go, on the real schema, each test in a database of its own (`trash-guard`):

- **Keeping changes nothing else**: every test of `trash-guard` runs twice, with the trash on
  and off, with the same expectation, the trash's two tables aside.
- **Delete and restore is nothing**: after each deletion of a kind in the trash, the restore
  leaves the catalog identical to before, but two audit rows and the tables declared «of the
  moment».
- **Nothing is forgotten**: from the schema, every key that refers to a table of a kind in the
  trash is declared for that kind as kept, cut, of the moment, or a refusal of the deletion.
- **The rule of the references**, one test each on small tables of the real schema: an optional
  target gone; an optional target in the trash, tied again by its restore; a row «deleted with
  its target»; a required target gone and in the trash; a name taken, and restored under
  another; a folder gone.
- The end of the days leaves nothing; an item not yet due stays; with 0 a deletion writes no
  item.
- The routes: who may; the list's filter; 404; the audit.

## Boundaries

- Always: keep in the transaction that deletes; restore in one transaction; refuse whole.
- Ask first: another migration; a new setting.
- Never: read a kept row for anything but its restore; restore a row into a table by position;
  build a statement from a request's text.

## Open questions

None.

## As built (2026-12-01)

As specified, with what the kinds' modules added to the core:

- **The rule of a reference that is no longer there** was tightened while `trash-data-apis` was
  built (the decision above is the tightened one): what the target's own deletion does with a
  row like this one is read from the kinds' declarations (`Refuses`, `Restricted`), not from
  the key alone. A data API came back without its datasource before.
- **An item whose days have ended is not restored**, even before the scheduler's round takes
  it (`trash-datasources`: the grace after it belongs to whoever still reads the file).
- A kind may declare statements run after its restore (`Tidy`: a folder's permissions whose
  subject went meanwhile), the sentence of something that cannot be had twice beside the name
  (`Taken`: a data API's address) and the column of `runs` by which its own runs are found
  (`Runs`: one still open comes back closed).
- Two more routes for the pages: `GET /trash/days` (for everybody: what the dialog of a
  deletion says) and `GET /trash?top=true` (what was deleted at the top, in no folder).
- The kept rows of a table are laid out in a temporary table of the transaction
  (`trash_batch`), read once by their columns' names, corrected there and inserted from there:
  the references are checked with the tables' own indexes, not by reading the JSON again for
  each key.
- Tests: `gateway-go/internal/api/trash_test.go`, with the world of `trash-guard`.

**After an independent review of the code (2026-12-01)**, which found nothing that blocked and
these, all corrected, each with its test:

- **A user deleted while something of theirs is in the trash.** Deleting a user deletes their
  conversations with the assistant and empties what names them, by statements, not by keys: a
  restored flow brought back the conversations of somebody deleted meanwhile. A restore now
  does to the kept rows what the user's deletion did to the rows that were there: the list is
  the one the deletion of a user runs (`userEmptied`, `userRowsGone`); a chat's turns follow
  their chat (`Follows`).
- **A long history and the request's patience.** Keeping 50,000 runs takes several seconds; a
  proxy that closed the request cancelled the transaction, and the flow could no longer be
  deleted at all. The deletion of a flow and of a flow group, and every restore, now end once
  begun, whatever becomes of the request.
- **The same deletion asked twice at once** answered an error to the second (a name «already
  taken», for a Bayesian model). The second now finds the item there, keeps nothing and is
  answered as a second deletion always was.
- **Rows deleted with their target** (`notebook_reads`) were lost when the target was itself in
  the trash and was restored second. They now move to the target's item and come back with it:
  delete and restore is nothing in every order.
- **Finding what is in the trash** read the JSON of every kept row of a table. `trash_rows` has
  the row's id beside it, indexed with the table's name (the migration above).
- **Tying 50,000 links** took minutes when the trash's rows had just been written (no
  statistics, and the planner read every row with an empty column once for each link). The
  statement now leaves it one way, by the rows' ids. **Measured** on the development machine,
  through the routes, a flow of 50,000 runs each started by a flow group's run, both deleted:
  16 s to delete the flow, 18 s to restore it while the group is in the trash, 3 s to restore
  the group, which ties the 50,000; the catalog identical to before.
- An item that kept nothing of its object restores nothing and says so; a restored data API is
  held to the installation's ceilings (the most data APIs, the most pods); the name given at a
  restore is counted in characters; a kept value that no longer fits its column refuses the
  restore, naming the revision it was kept at; the parts of a datasource in the trash are not
  read by their keys either; what a restore hands to another item is counted on it.

Left as it is, and said: a column renamed by a later revision comes back empty unless the
revision rewrites the kept rows (`docs/database-migrations.md`).

**Then, at the owner's request, the rest:**

- **The days in Administration → Settings** (`trash.retention_days`, «History kept», 0 – 3650):
  the item in both lists of the panel's settings (the Python gateway's `overrides.ITEMS`, from
  which the reference of the settings and the golden cases are generated, and the Go gateway's),
  the field in the Python settings (`TrashSettings`), the labels in five languages, the golden
  cases of a check (0, 3651, −1). Tested through the routes: a value saved there is the one a
  deletion keeps its object for; 0 saved there turns the trash off; what was in the trash keeps
  its days.
- **A deleted user's own folder** goes to the trash when something that was in it is there
  (`trash-folders.md`); an empty one, with nothing of it in the trash, is deleted for good as
  before.
- **A data contract's notices**: a connection that sends them is no longer deleted (it is
  refused, naming the datasources), as one that sends a flow's notices is not. Before, it was
  deleted and the notices stopped with no word said. A restored datasource whose contract's
  connection is in the trash asks to restore it first; gone for good, the contract comes back
  without it.
