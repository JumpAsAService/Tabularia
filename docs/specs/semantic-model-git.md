# Spec: semantic models in Git (`semantic-model-git`)

Status: **approved by the owner; steps 1 and 2 implemented in 1.5.4 as a preview, step 3 not yet.** Proposed on 2026-12-15. It applies to semantic
models what [flow-export-import.md](flow-export-import.md), [flow-git.md](flow-git.md) and
[flow-git-follow.md](flow-git-follow.md) decided for flows, with the owner's decisions of the flows
kept as they are. Steps 1 and 2 need **no migration**; step 3 needs one small additive one (see
«Migration»).

## Objective

An administrator who has connected the installation to a Git repository for its flows gets the
**semantic models** in the same repository, with nothing more to configure: every publication of
a model becomes a commit of its file; production, following a branch, publishes the models the
branch holds and keeps them read-only.

A model is a good thing to keep in Git: it is a small JSON document that says what the data
means («Ricavi», «Margine %»), that people argue about, and that decides what every dashboard and
every question answers. A review of a measure's formula in a merge request is worth more than
the same change made in a designer nobody reads the history of.

Success:

- a model exported from one installation and imported into another that holds datasources of the
  same names opens in the designer and passes **Verify**, with no hand editing; where a datasource
  is missing the import says which one before anything is written (step 1);
- with Git on, publishing a model puts a commit in the repository within seconds, a rename, a
  move, the trash and a restore follow, and a publication never fails because Git is down
  (step 2);
- with production following `main`, merging a change to a model's file makes it the version
  production answers with, within a minute, with its schedule, its materialized table and the
  dashboards that use it unchanged; a model whose file names a permissions table production
  does not have changes nothing and says so in **Administration → Git** (step 3).

## Decisions

Decisions that are **the owner's for flows and apply here unchanged**:

| Topic | Decision |
|---|---|
| Which Git | Any server over HTTPS with a token, **the same repository, branch, folder, user name and token as the flows**: one configuration per installation, not one per kind of object. Optional, off until an administrator configures it; an installation without Git works as before |
| What a commit is | One commit per **publication**; its message is the publication's (or «Publish «name»»), its author the person who published, the committer the installation's. A draft is never written |
| Trash | Moving a model to the trash removes its file; restoring it writes it again if it was published |
| Production follows a branch | The same «Follow a branch» mode: no mode of its own for models. A model whose file is on the branch is published there; **managed by Git, it is read-only** |
| A file leaves the branch | The model goes **to the trash**, as a deletion does |
| No «detach from Git» | An emergency is a commit on the branch |
| How production learns | Every minute (the database's clock) and a signed webhook: the loop and the webhook of the flows, one round reads both kinds of file |

Decisions **taken here** for models, with why:

| Topic | Decision |
|---|---|
| The file | `{"format": "tabularia.semantic-model", "format_version": 1, …}`, the model's JSON as it is in the designer inside it, plus the references (below). Its own `format: 1` inside `model.definition` is the model's and does not change |
| Where in the repository | In the **same tree as the flows**, by folder: `<folder>/<the model's folder path>/<the model's name>.tabularia-semantic-model.json`. The suffix tells the kind of file: a flow and a model of the same name in the same folder never meet, and the reader of the flows (`.tabularia-flow.json`) never sees a model's file. The same rules for odd characters and the `(<id>)` second name as the flows. Two models of one name in one folder cannot exist (the name is unique in its folder), so the `(<id>)` only appears when two names become the same after replacing the characters a path cannot hold |
| What travels | The model's **name, description and definition** (facts, tables, attributes, hierarchies, measures, mode, `engine`, `materialized`, `row_rules`, `aggregates`, `diagram`). **Not**: its versions, its schedule and who set it, the datasource its run wrote, the result of its last check, its runs, the aggregate files, the questions asked of it, who may see it |
| Which version | Git: the **published** version's JSON (what consumers are asked with), with the name and description as they are at that moment. The manual export (step 1): the **draft** (what the designer shows), or a published version with `?version=N` |
| Tests | **No test object for models in this spec** (see «Tests»). The gate is **Verify**, which the publication already runs, and which the following installation runs again before it publishes |
| Who reads the repository | As for flows: it holds the models of **all** folders, with the folders' names in the paths, and the row rules' permissions datasources named by their names (never their data). Whoever reads the repository sees every model's definition, whatever its folder permissions say |

### The file

```json
{
  "format": "tabularia.semantic-model",
  "format_version": 1,
  "exported_from": {"app_version": "1.5.3", "installation": "<installation id>", "model_id": "17"},
  "model": {
    "name": "Vendite",
    "description": "",
    "definition": { "format": 1, "facts": {"alias": "sales", "datasource_id": 41}, "tables": [ … ],
                    "attributes": [ … ], "measures": [ … ], "mode": "materialized",
                    "materialized": {"name": "Vendite — modello", "project_id": 4},
                    "row_rules": [ … ], "aggregates": [ … ] }
  },
  "references": [
    {"ref": "datasource:41", "kind": "datasource", "id": 41, "name": "orders", "folder": ["Sample", "Private tables"],
     "uses": ["amount", "cost", "customer_id", "order_date"]},
    {"ref": "datasource:77", "kind": "datasource", "id": 77, "name": "permissions", "folder": ["Sample", "Security"],
     "role": "row_rule_permissions", "uses": ["regione", "utente"]},
    {"ref": "folder:4", "kind": "folder", "id": 4, "name": "Models", "folder": ["Sample"],
     "role": "materialized"}
  ]
}
```

- The definition **keeps its ids as they are**, as the flow's does: `references` says what each one
  is, once per object (a table that appears in two roles shares one reference). A person
  reading a diff sees the model's JSON unchanged and the labels beside it.
- Keys sorted, indented, no time of export, so two exports of the same published version are
  the same file; **arrays keep their order** (a hierarchy's levels and a semi-additive list are
  ordered by meaning). Numbers as the definition has them.
- `exported_from.model_id` and `exported_from.installation` are what `flow_id` and `installation` are for
  flows: they let a following installation know that a file whose path changed is the same
  model. No secret, nothing to hide. Files written by hand without them are matched by path and
  name.
- A 1 MB definition is the model's own limit; the file is at most 5 MB as the flows'.
- An import refuses a `format_version` it does not know, with a sentence; a later Tabularia reads
  every earlier one.

## How the references become portable

Every id the model holds is one of **four sites**, all of them a datasource or a folder. The
model's shape is closed (the gateway refuses fields it does not know), so the sites are read at
**known paths**, not found by walking the JSON as the flows' nodes need:

| Site | Kind | Role in the file | Carried how |
|---|---|---|---|
| `facts.datasource_id`, `tables[].datasource_id`, `diagram.loose[].datasource_id` | datasource | (none) | label: name, folder path, and `uses`, the column names the model reads from it (join keys, attributes, the columns its formulas name) |
| `row_rules[].permissions.datasource_id` | datasource | `row_rule_permissions` | label as above, plus the role, which makes the matching **stricter** (below) |
| `materialized.project_id` | folder | `materialized` | label: the folder's name and path |
| `materialized_datasource_id`, `engine`, `aggregates`, the schedule | — | — | **not references** (below) |

- **`materialized_datasource_id`** is not in the file: it is the datasource *this* installation's
  run wrote, it names no object of the file. A model that arrives from Git into an installation
  where it never ran has none, and writes it at its first run; a model adopted there keeps its own.
- **The schedule** (`run_schedule`, who set it) does not travel, as a flow's does not: each
  installation decides when it materializes; a model that arrives has no schedule, and one that
  was adopted keeps its own. A flow group's cell that runs a model names it by the id it has
  there and is not touched.
- **`aggregates`** name attributes and date levels of the model itself («grain»), no id: they
  travel as they are, and the files they describe are rewritten by the run of the installation
  that has the model.
- **`engine`** is a name, not an id: it travels as it is. An engine the receiving installation
  has turned off or does not have is **refused as the model's own rule says** (422 with the
  engines that can be used), never swapped for another one: the same formulas can answer
  differently on another engine. See «Open points».

**How a reference is matched** — the order of the flows' import, among the objects the person
(step 1) or the loop's administrator (step 3) may use:

1. the same id, when the object has the same kind and name **and the file comes from this
   installation** (its `exported_from.installation` is ours; never for a file of another
   installation or without it) — step 1 only; the following installation never matches by id;
2. the same name in a folder of the same path (**the map** of **Administration → Git** is
   looked at first in step 3, as for flows: «datasource «orders (test)»» → «orders»);
3. the same name, when only one object of that kind has it — **not for a `row_rule_permissions`
   datasource**: a permissions table decides who sees which rows, so a namesake in another folder is never
   guessed. It is matched by the same name **in the same folder path** or by the map, or not at all;
4. otherwise not matched.

**What happens when a reference is not matched** (the answer to «what if production does not
have it»):

| Reference | Step 1: import (a person, a window) | Step 3: following (nobody to ask) |
|---|---|---|
| A table's datasource | **The import is not made until each one is matched or chosen**: a model cannot be saved with a table that does not exist (the model's own shape check refuses it), and there is no honest «to fix» for it, as a flow's node has | **The file stops**: the model stays as it was (or is not made), the panel names the datasource, its folder, which files need it and a picker of this installation's datasources that writes the map; every round tries again |
| A row rule's permissions datasource | As above, and with no «leave out»: a rule dropped is a model that shows everyone every row | As above: a model is **never published without its rules**; a model already there keeps answering with its previous version's rules |
| The materialized folder | The person picks a folder, or chooses «leave it live»: the draft then has `mode: "live"` and no `materialized`, and the window says so in words. Nothing is silent | The file stops, as a table's datasource does |
| A matched datasource that lacks a column the model uses (`uses`) | The window **warns**, per datasource, with the columns missing; the draft is saved (it is a draft) and the designer's Verify shows each item | The publication's Verify fails with the item's name: the file stops with that message and nothing changes |
| The table the draft would write (`materialized.name` in the matched folder) is one **another model writes**, or the file comes from this installation and its model still exists | The plan **warns** (`materialized_clash`) and the window proposes **«leave it live»** by default: the copy, published and run, would write over the other model's datasource (Duplicate avoids it by making the draft live). The person may choose the folder again, or change the name in the designer, and confirm | To be settled with the step: a new model whose table another writes should stop with the clash named, not be applied |
| An engine not available | The window warns; the draft is saved with it and the designer says it is turned off, as it does today | The file stops with the engines that can be used |

Nothing is ever matched **by id** in step 3 (ids of two installations say nothing of each other),
and a file never brings a datasource, a folder or a row of data: only names.

## The tests

The flows have tests (`flow-tests.md`) because a change to a flow can silently drop rows. A model
is checked by **Verify** (the shape, the formulas by the engine, the keys of the dimensions, the
row rules' columns, the readers of the materialized folder), and Verify **is** the gate here:

- in development it runs at every publication, so what reaches Git has passed it;
- in production it runs again at the application of a file (the datasources, columns and engine
  there are not the ones it was made with), and a file that fails it changes nothing.

**A test object of its own is out of this spec** (the owner may ask for it): the cheap form would
be *saved questions with the expected answer*, kept in the model's file in a `tests` list, run
by the engine on the published version, and the application in production would not run them
(the review is the check there, as for flows). It would be a new optional key of `model`, so the format says
now: **a reader ignores the keys of `model` it does not know and writes none of them back**, and the
file stays `format_version` 1. Verify catches what a
test of the same model would catch about the *shape*; what it cannot catch is «the margin
became negative», and that is what the tests would be for.

## Step 1 — Export and import as a JSON file

Like the flows' first step, it is **propedeutic**: it defines the file, the references and
their matching, which steps 2 and 3 only reuse, and it is useful alone (copying a model from a
test to a production installation, a backup, a colleague).

No migration.

**Export.** `GET /semantic-models/{model_id}/export` → the file as an attachment
`<name>.tabularia-semantic-model.json`; `?version=N` for a published version, the draft
otherwise. VIEW on the model's folder (the definition is what the designer shows to whoever
opens the model). Each reference is labelled from the catalog **as the exporting person sees
it**: a datasource they cannot read is listed by id and kind with no name (it cannot be matched
elsewhere but by hand). Audit `semantic_model.export`.

**Import**, in two calls so that nothing is written before the person has seen the matching:

1. `POST /projects/{project_id}/semantic-models/import/plan` with the file. EDIT on the folder.
   The answer: the model's name and whether one of that name is in the folder (its id, whether
   it is published, and the **draft's hash**); for each reference the object it was matched to,
   how, and the candidates the person may use (datasources they can read; folders they can
   write in); `uses` against the columns of each matched datasource; the engine; and a refusal with a sentence
   when the file is not a model's, is of a later format, is too large, or its definition does not pass the
   model's own shape check.
2. `POST /projects/{project_id}/semantic-models/import` with the file, the chosen matching
   (`{ref: id}`; the materialized folder may be `null`, meaning «leave it live») and `mode`: `new`
   (a new model, «name (2)» when the name is taken, as Duplicate names it) or `replace_draft` with
   the model's id and the draft's hash. The gateway rewrites the ids, then writes through the
   checks a save has today (`Prepare`: the shape, then what the importer may read and write).
   The model is **a draft: never published by an import**, as a flow is. Audit `semantic_model.import`
   with the file's name and the matching.

«Replace the draft» is the only way to put a file onto an existing model, and a model's **draft
has no history** (only published versions do): the window says that unpublished changes are
lost, shows whether the draft differs from the published version, and the hash makes a draft
saved by someone else since the plan a 409.

Not an import: an installation's own Git files (step 3 does not go through this window, it uses
the same rewriting without asking).

**The interface.** The designer's top bar gets «Export as JSON» (draft or a version); Explore's
row menu for a model gets «Export as JSON»; a folder's «New» menu (and an empty folder's call
to action) gets «Import a semantic model…», a file picker and then the **matching window**:
the name (the choice «new model»/«replace the draft of «name»» when it is taken), a table of the
references (kind icon, name, folder, `found: …` or a picker of the candidates; the permissions
datasources marked as such), what is warned (missing columns, engine), «Import», then the
designer opens. Five languages.

**Tests.** Go: the export of a model with every site (a table, facts, a loose table of the
diagram, a row rule, the materialized folder), no id in a label that the person cannot see, sorted keys, arrays in order, two exports
equal; each way of matching, and the **row-rule permissions never matched by a lone namesake**;
the rewrite of all four sites, a table in two roles; `uses` against the columns; «leave it live»;
new and replace-draft (409 on a stale hash); the refusals (format, size, permissions, a datasource the
importer cannot read); a **round trip** on the same installation gives a draft equal to the original. Interface: the
menus, the matching window, five languages. Live on kind, Chrome and Firefox: export the sample model,
import into another folder, import onto an existing draft, import with a datasource missing.

## Step 2 — Published models written to Git

Reuses the whole machinery of `flow-git.md`: the settings, the token, the marker
`.tabularia-writer`, the queue, the loop, the retries and the skip. **No migration.**

**Why none.** The queue (`git_outbox`) does not need to know what a file is: its loop only
reads `kind` (`write`, `remove`, `all`), `path`, `old_path`, `content`, the message and the
author. `flow_id` is only filled by the entries of flows and read by nothing that matters here:
a model's entries leave it null (it has no foreign key). The path's suffix is the object's kind.
`flows.git_path` remembers the path written, to remove the old file at a move; a model needs
no such column, because it is not ambiguous: the old path is **computed from the name and folder
before the change**, in the same transaction that makes it, and an inconsistency (two names
that collide after the characters are replaced) is repaired by **Write everything now**, which
makes the folder hold exactly what it should.

**What queues a commit** (each in its own transaction, as the flows' do, so that no publication
is without its commit):

- **Publishing** (`POST /semantic-models/{id}/publish`): the file of the published version, in
  the transaction of `PublishChecked` (which gains a hook that receives the transaction, as
  `DeleteKeeping` already has). A publication that changes nothing in the file makes no commit.
  Message: the publication's, with the model's path and version below it.
- **Renaming, moving, or changing the description** of a published model, and renaming or moving
  a **folder** that holds published models: a commit «Move …» that removes the old path and
  writes the new one, at once. The file holds the name and the description, which are not
  versioned, so a change to them rewrites it even when no version is published.
- **The trash and the restore**: remove the file; write it again if the model was published
  (a model never published has no file).
- **«Write every published object now»** and the **first time** (Git switched on, a new repository,
  branch or folder): the `all` entry now holds **flows and models** — the folder holds exactly the
  published ones of both kinds. The interface's button keeps its place and says «flows and
  semantic models». (A replica of the previous version that runs «write every flow» during a
  rolling update would remove the model files; the next run of the new version writes them
  again.)

**What does not queue anything**: saving a draft, restoring a version into the draft, running or
scheduling the model, a datasource's new version, a change of permissions.

**The gateway.** No new route: `GET /admin/git` gains the number of model files written and
waiting (the queue is shared); `POST /admin/git/write-all` writes both kinds. The file is built by
the code of the export (step 1), from the version's JSON.

**The interface.** The Git panel's text says that the flows **and the semantic models** are in
the repository, and what does not go (datasources, connections, dashboards, reports). The designer
has no Git state of its own in this step: the panel is the place, as for flows. Five languages.

**Tests.** Go, against a local bare repository: a publication writes the file at the right path, with the publication's
message and author; a publication with no change makes no commit; a rename and a move
(old removed, new written), a folder rename that moves its models, the trash and the restore, a
model never published (no file), the `all` entry removing stale model files and keeping the flows', both kinds in one
folder with the same name, an unreachable server leaving the entries waiting, the transaction (a failure
after the publication leaves its entry). Live on kind with the Gitea of the guide: publish a model, see the commit and
its file in the repository; Chrome and Firefox for the panel text.

## Step 3 — An installation follows a branch, with models

Reuses `flow-git-follow.md`: one mode («Follow a branch»), the loop, the webhook, the map, the
files list. **One small additive migration** (below).

**What is read.** One clone, two suffixes: `flowgit.Files` takes a list of suffixes
(`.tabularia-flow.json`, `.tabularia-semantic-model.json`) and the rows of `git_follow_files` hold both;
the file's kind is its suffix. The loop applies the flows first and the models after in the same round
(a model names datasources, which Git does not bring, so the order between kinds matters little; it is a
rule for the day a reference between kinds exists).

**Which model a file is**, in order, as for flows: the model the file **already** made or updated
(`git_follow_files.model_id`, below); the model of the **same id in the writing installation**
(`exported_from.installation` + `exported_from.model_id`, so a model renamed or moved in
development keeps its schedule, its materialized table and the dashboards that read it); a model **not from Git
of the same name in the same folder** (it is adopted: how the models already in production are attached the first time);
otherwise **a new model**. The model's folder is the file's folder path; missing folders are made (owned by the administrator who last saved
the settings), as for flows.

**What is applied**, in one transaction, **through the same code as a publication**: the name,
the description and the rewritten definition become the model's draft **and** its next published
version (a version noted `from_git:<commit>`, a stable code the interface translates, so it
shows «from Git <commit>»), the version's **Verify** having passed first (formulas, keys,
row rules' readers, the engine): a file that does not pass it changes nothing and the file's
error says why; keys that repeat are a warning as at any publication, written as the model's
last check. A model that stops being materialized loses its schedule in that transaction, as it does at any
publication.

**Whose authority**: a question reads with the authority of the model's `published_by`. A
model from Git has **the administrator who last saved the Git settings** (the same person the
loop works as, who owns the folders and the flows it makes). If that person stops being an administrator the
round says so and applies nothing (as for flows); a person who saves the settings again takes
the authority over, **and every model from Git is re-pointed to them** on the next round without a new
version. An administrator sees every table: the review of the merge request is what decides what
the model reads.

**Read-only.** A model managed by Git refuses, with a sentence naming the branch (409), saving
the draft, publishing, restoring a version, renaming, moving, replacing its draft by an import,
moving it to the trash. What stays: **asking it, Verify, its runs, «Run now», its schedule**,
its export, **Duplicate** (the copy is an ordinary model), the list of versions. No detaching
(the owner). The designer opens in the read-only mode it has for whoever has only VIEW, with
a band «This model comes from Git (branch «main»): change it in the repository».
A model is managed by Git **when a file of the followed branch has made it and the installation
is following**: leaving the mode makes every model an ordinary one again (nothing is stored to
clear). Restored from the trash it is an ordinary model (its file's row is gone).

**A file that leaves the branch**: the model goes to the trash (restorable by an administrator,
and an ordinary model then), its aggregate files queue for deletion as any deletion does; the
folder gone from the branch is an error and applies nothing. A file removed by mistake is
restored as for flows (restore from the trash, then revert the commit).

**A model, its run and its dashboards.** A new model from a materialized file **has no table
until it runs**: the application does not run it (a run reads and writes a lot; it is production's
decision when and by whom), the schedule is the administrators' of that installation, and the model
asks like any materialized model that never ran. A file applied to an adopted model keeps its
`materialized_datasource_id`, its schedule and its runs. A changed materialization (a new
name or folder) makes the next run write a new datasource, as it does on any publication.

**The reference map** is the flows': `git_reference_map` already holds `kind`, `name`, `folder` and
`target_id`, all it needs for datasources and folders. The panel's list of
«references to match» shows those of both kinds of file, each with the files that need it, and a picker of
this installation's datasources or folders; a change of the map applies the files that name it again at once.
Permissions datasources are marked, and the picker for one says that it decides who sees which rows.

**The gateway.** Nothing new beyond the flows' routes: `GET /admin/git/follow` lists the files with
a `kind` (`flow`, `semantic_model`) and the model they made; `PUT /admin/git/map` and the webhook are
unchanged. The routes that change a model (`PATCH`, `publish`, `versions/{v}/restore`, `import` onto it,
`DELETE`) refuse a managed one with 409, the same sentence everywhere (a `semanticGitRefused`, as `gitManagedRefused`
is the flows').

**Tests.** Go, against a local bare repository: a model applied (new model, folders made,
version «from Git», `published_by`), changed (same model, new version, schedule and materialized datasource kept),
renamed in the writer (same model by `model_id`), adopted (an ordinary model of that name), removed (to the trash,
restored as ordinary); a missing datasource, a missing permissions datasource (the file waits, the previous version
keeps answering, the map makes it apply); a permissions datasource **never matched to a lone namesake**; a missing
folder; a column missing (the file stops with Verify's item); an engine turned off; the read-only refusals one by one and
what stays allowed; a flow and a model with the same id (`flow_id`/`model_id` never confused: the reset of orphan rows in
the loop looks at its own kind); the mode left; the authority passed to a new administrator. Live on kind with Gitea:
a commit on the branch applied within a minute and at once with the webhook; a model with a row rule asked as two
different people; Chrome and Firefox for the panel and the read-only designer.

## Migration

**Steps 1 and 2: none** — checked in the code and the migrations: the queue (0054) is
kind-agnostic (it reads `path` and the three `kind`s), the version table of models (0057)
carries a free text `note` that can hold the `from_git:<commit>` code, and the model row has
`published_by`, so what flows keep in `git_path`, `git_managed` and `flow_versions.git_commit`
is replaced by the old path computed at the change, by the note, and by a derived state.

**Step 3: one migration (the next free revision, 0059 at the time of writing), to be approved** — one column:

| Table | Column | Type | What it is |
|---|---|---|---|
| `git_follow_files` | `model_id` | integer, null, indexed, no foreign key | the model a file made; null for flows' files and for those not applied yet |

Additive, no default needed (null), no row removed or changed. A gateway of the previous version
ignores the column and ignores the model files too (its loop reads `.tabularia-flow.json` only).

**Why not reuse `flow_id`** (which would need no migration): the flows' code reads it as a flow's id
in several places — its first step on every round **clears the file's `flow_id` when no flow of that id
exists**, the files list joins it to `flows`, and the lookup «the flow this file already made» uses it —
so a model's id kept there would be erased as an orphan at the next round, or taken for a flow of the same number.
A column of its own is the cheap, safe way; the alternative (negative ids, or a path test added to
every query that touches the column) would be a bug waiting for the next change.

**Why no `git_managed` column on models**: the state is derived — a model is managed when a row of
`git_follow_files` with its `model_id` has an applied file and the installation follows. It leaves with the
mode, with the file's removal (the row is deleted) and with the restore from the trash, with nothing to
clear. One indexed lookup per route that changes a model.

## Interface and docs

- The designer and Explore: as in the three steps above. The Git panel (**Administration →
  Git**): text, counters and the files list say «flows and semantic models»; the map and the
  references to match take both kinds.
- Documents: `docs/integrations/git.md` and `docs/capabilities/semantic-models.md` get their
  section; the kind guide's step 15 (Gitea) gets the model's publication and its application;
  the OpenAPI describes the new routes (step 1) in `openapi_semantic_models.go`; «Not in this spec» of
  `semantic-models.md` drops its mention of Git. Five languages for every text.

## Boundaries

- Always: no secret and no data in a file; **a row rule is never dropped or guessed**; the checks of a
  save and of a publication unchanged (the file goes through them); tests with each step; Chrome and Firefox.
- Ask first: the migration of step 3 (the next free revision, 0059 at the time of writing), CI changes, the push.
- Never: a model published by an import; a reference matched by id in the following installation;
  a model from Git published without its rules; a run started by the application of a file.

## Open points

Decided here, to be confirmed with the approval:

1. **No test object for models** (above). If the owner wants tests, they are a separate spec that adds
   a key to `model` and a panel in the designer.
2. **The materialized folder unmatched in an import becomes «live»**, said in the window, instead of refusing the import.
3. **`published_by` of a model from Git is the administrator who last saved the settings**.

Needs the owner's decision:

1. **The engine.** A model pinned to `duckdb` in development and an installation in production that runs on ClickHouse
   cannot apply the file (the engine is refused, never swapped). Choose: (a) as written, the author leaves
   `engine` unset in a model meant to be promoted (the usual case), (b) an **engine map** in the panel
   like the reference map («duckdb» → «clickhouse»), which needs its own table (a migration), or (c) a
   following installation **ignores** the file's `engine` and uses its own default (simplest, but the same formulas
   may answer differently, and the review does not show it).
2. **The authority of a model from Git** (`published_by`): the administrator of the settings (as written), or a
   service identity of its own with the rights an administrator picks (more to build).
3. **The replacement of a draft by an import** (step 1): allowed with a warning (as written), or only «new model».
