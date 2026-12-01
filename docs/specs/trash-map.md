# Capability map: the trash (a deletion that can be taken back)

Status: **phase 0 of the spec-driven method, written on 2026-12-01 and approved by the owner the
same day («yes to everything; the trash first, then the consumers»): the way of keeping, the
folders, where it is seen, «Delete now», the observers and the migration are settled («The
owner's decisions»).** Each module is specified before it is built, by module id
(`docs/specs/trash-<module-id>.md`).

Words, as in the other specs: **verified** = read in this repository's code on 2026-12-01;
**measured** = run and timed, with where; **assumed** = not run here, to be checked by the
module that first depends on it.

## Objective

An object that somebody deletes is not lost at once. For some days an administrator still sees
it where it was, faded, and can put it back as it was. After those days it is gone for good.

Who uses it: whoever deletes by mistake, and the administrator they ask.

Success:

- **nothing that works today changes for an object that is not deleted**: no list, search,
  permission, schedule or run is touched;
- a deleted object is, for everybody and for every part of the product, as deleted as today:
  it is in no list, nothing can read, run or schedule it;
- an administrator restores it and it is **what it was**: the same id, versions, history,
  schedule, links, keys; whatever pointed at it by its id works again;
- after the days of the setting, nothing of it is left, in the catalog or in the storage.

## The owner's decisions (2026-12-01)

| Question | Decision |
|---|---|
| What is asked | «When a user deletes an object of Tabularia (a flow, a report, …) the object is not deleted at once: it is deleted later» |
| Who sees a deleted object | **Administrators only**, where it was, **half transparent**, with a button to restore it |
| How long | **7 days** by default, **changed in Administration → Settings** (the owner, the same day: «also the days of the trash from the administration panel») |
| The condition | «I want no regressions and no new bugs: let us reason the changes well» |
| How a deleted object is kept | **Deleted as today, and kept aside** (C of «The large choices») |
| Folders | **In the trash too**, with their permissions |
| Where the faded rows are | **Explore, and Administration → Trash**; not the pages of a single kind |
| «Delete now» | **Yes**, for an administrator |
| Observers | **See the trash, without the button** |
| The migration | **Approved**: two tables, additions only. `trash-core`'s spec says its exact columns before it is written |
| The order | **The trash first, then the consumers from a stream** |

## What exists (verified)

- **Thirteen kinds of object are deleted from a folder**, each by a handler of its own in the Go
  gateway: flows, flow groups, datasources, connections, saved views, saved scripts, SQL
  scripts, notebooks, reports, dashboards, data APIs, Bayesian models, and folders themselves.
  Only reports and dashboards share code. The assistants and the MCP server delete nothing.
- **A deletion is a short list of statements in one transaction**: rows deleted (`DELETE FROM
  runs WHERE flow_id = $1`) and links cut (`UPDATE datasources SET flow_id = NULL WHERE flow_id
  = $1`). What each kind removes is in «What each kind's deletion does».
- **Some deletions destroy history**: a flow's and a flow group's runs die with them; a folder's
  permissions die with it.
- **Some rows leave by the database's own rule, not by a statement**: everything under a data
  API (versions, resources, keys, usage, state, pods), `notebook_reads` of a notebook and of a
  datasource.
- **Many deletions are refused while the object is used** (409, with the names): a datasource
  read by a saved view, a report, a dashboard or a data API; a connection used by a datasource
  or a flow's notices; a report sent by a flow group; a script used by a flow or a group; a
  model pinned by a flow; a folder that is not empty. Flows, notebooks and data APIs are never
  refused.
- **Outside the database**, a deletion touches only: the datasource's file, queued in
  `pending_blob_deletions` and deleted by the scheduler's sweep about 75 minutes later (with its
  parts, when it is in parts); a data API's pods, removed by the orchestrator when the row is
  no longer there; a notebook's session jobs, reaped the same way. No deletion calls the engine
  or emits a lineage event.
- **A report's or dashboard's share links** are not deleted with it: the scheduler removes them
  at its next round (60 s) because the object is no longer there.
- **Favourites and recents** keep `(kind, id)` with no key to the object: they simply stop
  showing, and are never cleaned.
- **Names are unique in a folder** for every kind but flows; a data API's slug is unique in the
  installation. **Ids are never used twice.**
- **The scheduler takes whatever row is due** (`next_run_at <= now`), with no look at
  permissions or folders; **an administrator passes every permission check**, in every list.
- **Nothing in the schema says «deleted»**, and nothing in about 250 places that read these
  tables (65 for datasources, 40 for flows, 27 for folders, 21 for flow groups, …) would look.
- **The Go handlers' deletions have no test on the real schema**: what defends them today are
  the tests of the Python gateway, which no longer serves these routes.
- In Explore a row can already be shown faded and without actions (`tr.blocked`, a flow that is
  locked). The confirmation of a deletion says «this cannot be undone».

## The large choices

### How a deleted object is kept

Three ways were weighed against the owner's condition.

| | A. A mark on the row | B. The folder «Trash» | **C. Deleted as today, and kept aside** |
|---|---|---|---|
| What it is | `deleted_at` on thirteen tables; every reader skips the marked rows | The object is moved to a system folder nobody has permissions on | Today's deletion runs as it is; each statement also **keeps the rows it removes** in the trash's own two tables. A restore puts them back with their ids |
| What must change for objects that are *not* deleted | About 250 queries, the scheduler's five, the orchestrator's loops, the sweeps, the checks «used by», the unique names | Every administrator's list and selector (an administrator sees every folder), the scheduler, the orchestrator's loops, the links, the unique names of the Trash folder | **Nothing.** A deleted object is not in its tables, as today |
| A reader that is forgotten | Shows or runs a deleted object. Nothing fails; nobody notices | The same, for administrators and for everything that does not go through a permission | Cannot happen |
| What can go wrong | Anywhere in the product, silently | Anywhere an administrator or a background loop looks | **Only in a restore**, which is refused whole (one transaction) with its reason |
| Restore | Trivial | Trivial | The rows back; what is in the way (a name taken, a folder gone) said as a refusal |

B was the most tempting, because moving an object exists for every kind and the lists of whoever
is not an administrator are all filtered by folder. It was read through, and it does not hold
(**verified**):

- an object in the Trash folder is still **alive**: an administrator's schedules keep running
  it, a flow scheduled by somebody else fails at every slot and sends its failure notice, a
  data API published by an administrator keeps answering the outside and every data API keeps
  its pods, an administrator's share link keeps answering, a contract's freshness keeps being
  checked and its notices sent;
- **the checks «used by» are skipped**: a datasource read by a report can be moved away, and the
  report breaks instead of the deletion being refused;
- some paths never look at the folder: whoever launched a run still reads its file by its key
  and still sees the object's name among the runs; a saved view still names its datasource;
- **names**: two deleted objects of the same name collide in the Trash; a flow that publishes
  by name makes a second datasource beside the deleted one; for an administrator, an SQL script
  that names a table finds two;
- the lineage catalog would rename every moved object to «Trash/…»;
- an administrator would see the deleted objects mixed with the others in every list, search,
  selector and in the Home.

**Chosen: C.** It is the only one whose risk is confined to the two new actions (keeping,
restoring): what is not deleted is never looked at differently, and what is deleted is as gone
as today, so every list, permission, schedule, pod and sweep behaves exactly as it does now
without knowing a trash exists. A and B spread the change over everything that reads, and their
failure (one reader forgotten among hundreds) is the kind no test finds.

What C costs, said plainly: the deleted object is physically out of its tables and in the
trash's. The owner's words («it is not deleted at once») are kept in what is seen and in what
can be done, not in where the rows lie.

### Keeping is the deletion itself

The handlers' statements are not copied into a second list of «what to save», which could drift
from them. Each statement is run in a form that returns what it removed, and that is what is
kept, in the same transaction:

- a `DELETE … WHERE …` becomes the same `DELETE … WHERE … RETURNING` the whole row, written to
  the trash as it leaves;
- an `UPDATE … SET x = NULL WHERE …` also records, for every row it touched, what `x` was.

So what is kept is, by construction, what was removed. Rows that today leave by the database's
rule (the tables under a data API, `notebook_reads`) are removed by a statement first, so that
they are kept too; a test reads the schema and fails when a table that refers to a kept one is
not declared («Tests that guard»).

A restore, in one transaction: the rows back, the last removed first; then the cut links, where
the row is still there and still unlinked.

**Measured** on the real schema (revision 0049, PostgreSQL 16 and 18, a throwaway database): a
flow (versions, 202 runs with links between them and to other runs, its chats, its published
datasource) and a datasource (contract and its history, runs, a notebook that reads it), deleted
by their handlers' statements in this form and restored, in either order: **every one of the 88
tables identical to before**, row for row. A flow with 50,000 runs (108 MB): 9.9 s to delete
keeping (0.8 s today), 153 MB in the trash, 5.7 s to restore, identical. The rows never pass
through the gateway's memory.

### What a restore does when the world has moved

| What happened meanwhile | The restore |
|---|---|
| The name is taken in the folder (or the data API's slug) | Refused, naming the object that has it; the administrator may restore under another name |
| The folder is in the trash | Refused: «restore the folder first» |
| The folder, or something the object cannot be without, no longer exists | Refused, saying what |
| Something it pointed at *optionally* is gone (its owner, the flow that published it) | Restored without that link, as if the other had been deleted while it was there. When the other is itself in the trash, its own restore ties the link again |
| Something whose deletion it would have refused is in the trash (the connection of a datasource or of a flow's notices, the datasource of a data API) | Refused: «restore it first». It was deleted after, when nothing held it any more |
| An object it reads is in the trash (a report whose datasource was deleted after it) | Restored, and the answer names what it still misses, by the same checks that refuse a deletion today |
| The schema was upgraded | The kept rows are by column name: new columns take their default. An upgrade that renames or retypes a column of a kept table must say what becomes of the kept rows (a rule for whoever writes a migration) |
| It was scheduled | The schedule is back; its next time is counted from now, not fired for the times missed |
| A run of it was still going when it was deleted | Back as failed («interrupted: its flow was deleted»), so that it holds nothing |

**Verified by the probe:** a datasource restored while the flow that published it is still in
the trash is refused by the database itself (its key to the flow); nothing is left half
restored. The rule above (restore it without the link, and let the flow's restore tie it) is
what the module builds on that.

### What is kept, and what is not

- **Kept and restored:** the object's row, its versions, its runs (flows, flow groups), its
  chats, its contract with its history, the openings counted, a data API's versions, resources
  and keys (the keys work again), a report's or dashboard's share links (they answer again,
  unless expired meanwhile), a folder's permissions; every cut link.
- **Not kept, as it is of the moment:** a notebook's sessions, tickets and visitors; who is in
  a flow's editor; a data API's state and pods (the orchestrator makes them again); a link's
  sessions.
- **The datasource's file** is queued for deletion as today, due when the trash's days end
  instead of 75 minutes later; a restore takes it out of the queue in its own transaction (as a
  consumer's batch does). Nothing new deletes a file.

### The end of the days

A round of the scheduler deletes the trash's rows that are due. Nothing else is left to do: the
real deletion already happened, so the end cannot fail halfway on a pod or a file. The files go
by the sweep of always.

### The setting

`TRASH__RETENTION_DAYS`, 7, and in Administration → Settings («History kept»). **0 turns the
trash off**: a deletion is today's, statement for statement. An object keeps the end it was
given when it was deleted.

### Who

- Deleting: whoever may today, with the same refusals. Nothing changes in the answer.
- Seeing the trash: administrators and observers. Restoring, and deleting now for good:
  administrators.
- Audit: `<kind>.delete` as today; new `<kind>.restore` and `trash.purge`.

### What is seen

- **Explore**, for an administrator: the deleted objects of the folder after its own, faded as
  a locked flow is today, with who deleted them and the days left; one action, «Restore» (and
  «Delete now» in the row's menu). A deleted folder is a faded row of its parent.
- **Administration → Trash**: everything in the trash, with the same two actions and the
  setting's value. It is where an object whose folder is itself deleted is found.
- For everybody, the confirmation of a deletion no longer says «this cannot be undone» but «an
  administrator can restore it within 7 days».
- Nobody else sees anything new.

## What each kind's deletion does (verified)

| Kind | Rows it deletes | Links it cuts | Outside the database | Refused while |
|---|---|---|---|---|
| Flow | its runs, versions, dbt texts, chats and their turns | `datasources.flow_id`, `runs.parent_run_id` of other runs | — | never |
| Flow group | its runs | `runs.parent_run_id` | — | it is queued or running |
| Datasource | its contract, the contract's versions and results; `notebook_reads` (by the key) | `runs.datasource_id` | its file, queued | a saved view, report, dashboard or data API reads it |
| Connection | — | — | — | a datasource, a flow's notices, a data contract's notices (since the trash), a report or a dashboard uses it |
| Saved view | — | — | — | a report or dashboard reads it |
| Saved script | its versions | `runs.saved_script_id` | — | it runs; a flow or a group uses it |
| SQL script | its versions | `runs.sql_script_id` | — | it is writing; a group, report or dashboard uses it |
| Notebook | its versions, sessions, tickets, visitors; `notebook_reads` (by the key) | — | session jobs, reaped | never |
| Report, dashboard | its versions, its openings | — | share links, swept in a minute | a flow group sends it |
| Data API | everything under it (by the key) | — | its pods, removed by the orchestrator | never |
| Bayesian model | its versions | — | — | a flow pins it |
| Folder | its permissions | `runs.publish_project_id` | — | it is not empty; a webhook is limited to it |

Not in the trash, and unchanged: a datasource's contract deleted by itself; what Administration
deletes (users, groups, registries, environments, webhooks, tokens, banners); a user's own
things (chats, sessions, favourites).

## Modules

| Module id | Responsibility | Depends on |
|---|---|---|
| `trash-guard` | Tests of **today's** deletions in the Go gateway, on the real schema, one kind at a time, before any handler is touched: what is left in every table after each. They have none today | — |
| `trash-core` | The migration; keeping (`DELETE` and `UPDATE` that keep), the restore with its refusals, the end of the days, the setting; the three routes (list, restore, delete now); the tests that guard. Two kinds through it end to end: saved views and connections | `trash-guard` |
| `trash-versioned` | Reports and dashboards (with their share links), saved scripts, SQL scripts, Bayesian models, notebooks | `trash-core` |
| `trash-runs` | Flows and flow groups: their runs, the schedule, a run still going | `trash-core` |
| `trash-datasources` | Datasources: the file's later deletion and its way back, the contract, `notebook_reads` | `trash-core` |
| `trash-data-apis` | Data APIs: what is under them, the keys, the pods that come back | `trash-core` |
| `trash-folders` | Folders with their permissions; an object whose folder is in the trash; a deleted user's own folder (not kept) | the five above |
| `trash-ui` | Explore's faded rows, Administration → Trash, the confirmation's sentence, five languages; the guide page; Chrome and Firefox, narrow and wide | `trash-core` (then each kind as it lands) |

Build order: `trash-guard` → `trash-core` → `trash-versioned`, `trash-runs`, `trash-datasources`,
`trash-data-apis` → `trash-folders`; `trash-ui` beside them. **Released when every kind is in**:
a product where some deletions can be taken back and others cannot is worse than either.

## Tests that guard

Four, in Go on the real schema, each over every kind with a fixture that has rows in every table
the kind touches (the test fails if one is empty):

1. **Today is pinned first** (`trash-guard`): the state of every table after each of today's
   deletions, and each refusal. Written and green before a handler changes.
2. **Keeping changes nothing else**: the same deletion with the trash on and with it off leaves
   every table but the trash's identical.
3. **Delete and restore is nothing**: every table identical to before, but the ones declared
   «of the moment».
4. **Nothing is forgotten**: read from the schema, every table that refers to a kept table is
   declared as kept, cut, of the moment, or a refusal. A new table that refers to one fails
   this test until somebody decides.

And: each refusal of a restore, with nothing changed; the end of the days leaves nothing; with
the setting at 0 a deletion is today's. The existing suites (engine, gateways, frontend) whole
before the release, as always.

## Risks and what must be measured first

- **A long history makes a deletion slower** (measured above: 50,000 runs, 10 s instead of 1).
  To decide in `trash-runs`: keep it in the request, or say «deleting» and finish behind.
- **The trash takes room in the catalog** for its days (153 MB for that flow). **Assumed**
  acceptable; the page shows the size.
- **A datasource's file stays 7 days instead of 75 minutes.** A large datasource deleted to
  free room does not free it until an administrator deletes it now.
- **Whoever launched a run can read its file by its key** for as long as the file is there
  (verified: today, for the 75 minutes after a deletion). With the trash that becomes its days.
  To decide in `trash-datasources`: a file queued by a deletion is no longer readable by key.
- **Upgrades while the trash is not empty**: covered for added columns; a rename needs the rule
  above. To be written in the contributors' guide with the module.
- **Stream consumers** (not yet creatable) will hold a datasource and a connection by a key:
  when their API is built, they join the trash as a kind, and the two deletions get their
  refusal.

## Migrations

One, additions only, **approved by the owner on 2026-12-01** (its exact columns in
`trash-core`'s spec, before it is written): two tables, the deleted objects (kind, id, name, folder, who, when, until
when) and the rows kept for each. No existing table changes.

## Dependencies

None.

## Not now

- A trash each user sees and restores from by themselves.
- Restoring a single version, or a run, of an object that is not deleted.
- Keeping what Administration deletes.
- A different number of days by kind or by folder.

## Open questions

None: the seven of the first writing were answered on 2026-12-01 («The owner's decisions»).
