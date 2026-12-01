# Spec: what a deletion leaves today (`trash-guard`)

Status: **written and built on 2026-12-01, before any handler was touched.** First module of
`docs/specs/trash-map.md` (**the map**). It changes no behaviour and adds nothing to the
product: it is tests, and one line of the tests' script.

## Objective

The Go gateway's deletions had no test on the real schema. Before the trash changes how a
deletion is written, each of the thirteen is pinned: **what it leaves in every table of the
catalog**, and each refusal that is cheap to stage.

Success: a deletion that removes one row more or less than today, cuts another link, or touches
a table it did not, fails a test that says which.

## Decisions

| Topic | Decision |
|---|---|
| Through what | The routes, mounted as the server mounts them, with a signed-in session: the route, the permission and the handler are the ones a browser reaches |
| What is compared | **Every table**, read whole before and after the request. A test states what the request left as four lists of counts: rows removed, rows added, links cut (a column that went from a value to NULL), columns changed otherwise. A table or a column that is not named did not change |
| A twin | Every object deleted has a second one beside it with the same rows: a deletion that took the neighbour's rows shows as a count |
| A database of its own | Each test makes its database from a pristine copy of the migrated one (`<database>_template`, made by `gateway-go/scripts/test.sh` right after the migrations). The other packages' tests write the shared database at the same time, and some empty tables in it: a whole-catalog comparison there would see them |
| The rows of a fixture | Made by a function of the test's database that fills every column that must have a value with one of its type: a test names only the columns that matter to it, and a column added to the schema later does not break it |

## What is pinned

One test for each kind, with what the map's table says it removes and cuts: flows, flow groups,
datasources (a file, a list of parts, no file), connections, saved views, saved scripts, SQL
scripts, notebooks, reports, dashboards, data APIs (from Explore and from Administration),
Bayesian models, folders.

Refusals, each with «nothing changed»: a connection used by a datasource or by a flow's notices;
a flow group or a saved script that runs; a datasource read by a saved view, a report, a
dashboard, a data API; a saved view read by a report; a folder with a subfolder, with an object
of each of the twelve kinds, with a webhook limited to it.

Not pinned here (they are refused before anything is written, and the trash does not touch
their checks): a report or a dashboard sent by a flow group; a script used by a flow or a
group; an SQL script that is writing or is used; a Bayesian model pinned by a flow (which has
its own tests).

## Where the code goes

```
gateway-go/internal/api/trash_world_test.go   the world: the database, the routes, the catalog before and after
gateway-go/internal/api/trash_guard_test.go   the deletions
gateway-go/scripts/test.sh                    the pristine copy
```

## As built (2026-12-01)

As specified: 21 tests, green on the handlers as they were. The comparison caught, on its first
run, the session's own activity written by the request's authentication: the world makes each
session's first request itself, so that what a test's request leaves is the request's own.
