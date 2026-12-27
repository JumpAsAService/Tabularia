# From a draft to production

A flow that feeds a report, a dashboard or another team's table should not change because
someone saved it. Tabularia gives flows the path engineers give code: **a draft** you work on,
**tests** that run before anything changes, **a published version** that is what runs, **every
publication a commit** in a Git repository, and **production following a branch**, so that what
reaches it went through a review.

Each step works on its own. A team of analysts may only ever use the first two; a data
engineering team uses all of them.

![Development publishes a flow: its tests run, then its file is committed on the dev branch; a merge request into main is reviewed in the Git server; production follows main and publishes the flow there, read-only](../media/guide/git/draft-to-production.svg)

## At a glance

| Step | What it gives | Where |
|---|---|---|
| [Draft and published version](#1-draft-and-published-version) | Saving changes the draft; **Publish** makes it what the schedule, the flow groups and «Run now» run | The flow editor |
| [Tests](#2-tests-before-every-publication) | A few rows standing in for the sources, and what a node's result must be; a failure stops the publication | The editor's **Tests** panel |
| [Every publication a commit](#3-every-publication-becomes-a-commit) | The published flow's file in a Git repository, with its message and its author | **Administration → Git**, «Write my published flows» |
| [Production follows a branch](#4-production-follows-a-branch) | The flows on a branch published there by themselves, read-only | **Administration → Git**, «Follow a branch» |

Nothing here needs a plugin or a separate tool: the Git client is built into Tabularia, and any
Git server reachable over HTTPS with a token will do.

## 1. Draft and published version

Every flow has a **draft**, the version the editor shows and saves, and a **published
version**, the one that runs:

- **Save** (or <kbd>Ctrl</kbd>/<kbd>⌘</kbd>+<kbd>S</kbd>) changes the draft only. The editor's
  **Run** and every preview run the draft, so you can try a change on real data without anything
  else seeing it.
- **Publish** makes the draft the published version, with an optional message («what changed,
  and why»). From then on the schedule, the flow groups, «Run now» and the flows that run it use
  that version. Whoever may edit the flow may publish it.
- The editor, the flows' list and Explore say when a draft has changes not published, or was
  never published. A flow never published does not run on a schedule.
- Every publication is a version in the flow's history, with who published it, when, and the
  message. An older version can be promoted back to the draft, and published again. The periodic
  clean-up of old versions never deletes a published one.
- **Run** in the editor: whoever may edit the flow runs the draft. Someone who may only run it
  runs the draft only when it equals the published version; otherwise the run is refused with a
  clear sentence.
- A scheduled run that finds an editor trial in progress **waits** for it to end; it is not
  skipped. A flow group's cell does not count an editor trial as its own run.
- Saving the schedule, or renaming or moving a flow, writes only those fields, not the draft.
  A flow that came from Git while someone was saving it refuses that save (409).
- Publishing a flow never published checks the rights on **all** its script and container nodes
  and its pinned Bayesian models, as a save does. The dbt export, with or without the AI, uses
  the published version.
- The AI assistant does not open a flow that comes from Git to change it, and does not save it.

More: [Draft and published version](flows.md#draft-and-published-version).

## 2. Tests before every publication

A **test** is a small example the flow must get right. It holds:

- **rows standing in for the flow's sources**, taken from them in one click (or edited by hand),
  so that the test does not depend on what the data is today;
- **what one node's result must be** on them: a number of rows, a column never empty, columns
  unique, accepted values, a range, or the exact rows expected.

The **Tests** panel under the canvas runs them on the draft in seconds. **Publish** runs them all
first: if one fails, the draft is not published, and the dialog says which test failed and why.
Each node checked carries a mark on the canvas: green for a moment, or a red cross that says which
rule was not met and opens the test, and stays until the node or one before it changes.
An administrator may publish all the same with a reason, which is kept on the version and in the
audit log.

More: [Tests of a flow](flows.md#tests-of-a-flow).

## 3. Every publication becomes a commit

An administrator connects the installation to a Git repository in **Administration → Git**:
the repository's address, a branch, a token, and the folder Tabularia writes into. From then on:

- each publication becomes **one commit** of the flow's file, its message the publication's
  message, its author the person who published;
- the file is the flow's [export file](flows.md#export-and-import-a-flow): readable JSON, its
  keys in a fixed order so that a diff shows only what changed, every object it uses named by
  kind, name and folder, **no secret** and no data;
- renaming or moving a flow, or a folder that holds published flows, moves its file at once;
  moving it to the trash removes it;
- a branch that does not exist yet is made by the first commit **from the repository's default
  branch** (an empty repository starts a new history), so a merge request from `dev` into `main`
  can be opened;
- the commit's committer is «Tabularia <tabularia@localhost>», or the one the chart sets with
  `git.committerName` and `git.committerEmail` for servers that accept only known committers;
- a publication never waits for Git: if the server does not answer, the commits wait in order
  and the panel says how many, since when, and why.

Reviewers then read a flow's change as they read any other change: in the Git server, line by
line, with comments.

The repository holds the published flows of **all** folders, personal or restricted ones too,
with the folders' names in the paths. Whoever reads the repository sees them all: the folders'
permissions do not apply there.

More: [Flows in Git](../integrations/git.md).

## 4. Production follows a branch

A second installation, production, chooses **Follow a branch** in **Administration → Git**,
with the same repository and the branch where reviewed changes arrive (`main`). It reads the
branch every minute, or at once when the Git server calls its webhook, and:

- **publishes** every flow whose file appears or changes there, with the commit named on the
  version;
- keeps a flow renamed or moved in development **the same flow**, with its schedule and history;
- **adopts** the flows it already had of the same name and folder, the first time;
- sends a flow whose file **left the branch** to the trash, from which an administrator can
  restore it;
- shows those flows **read-only**: they change only with a commit. Their schedule, «Run now»,
  Duplicate and Export work as for any flow;
- keeps going when one file fails: the error stays on that file. A branch it cannot read or apply
  is tried again after a growing wait, up to 30 minutes, or at once on a webhook, **Check now**
  or a change of the map.

When development's objects have other names than production's (a connection «Warehouse (test)»
there, «Warehouse» here), the file waits, and the panel asks once which object stands for it.

More: [Following a branch](../integrations/git.md#following-a-branch).

## Setting it up, end to end

1. **The repository.** Create one (or a folder in an existing one) and two tokens: one that may
   **write** it, for development; one that may **read** it, for production.
2. **Development.** In **Administration → Git**: «Write my published flows to a branch», branch
   `dev`, the write token, the folder (`tabularia`). Check the connection, switch it on, save: a
   first commit writes every flow already published.
3. **The review.** In the Git server, protect `main`: changes reach it only through a merge
   request, approved by someone other than its author.
4. **Production.** In **Administration → Git**: «Follow a branch», branch `main`, the read
   token, the same folder. Save: the flows on `main` are published, and the ones production
   already had are adopted.
5. **The webhook** (optional). In production, **Generate a secret**; in the Git server, add a
   webhook for **push** events to the address the panel shows, with that secret. Changes then
   arrive within seconds instead of within the minute.
6. **The map.** If the panel lists **References to match**, choose which of production's
   connections, datasources or folders each one stands for. It is asked once.

## A change, from idea to production

1. An analyst changes a flow in development, runs it on real data, adds a test, and publishes it
   with the message «Exclude cancelled orders». The tests pass; a commit appears on `dev`.
2. They open a merge request from `dev` into `main`. The reviewer reads the diff of the flow's
   file (a filter node added, its condition), asks a question, approves.
3. The merge request is merged. Within seconds production publishes the new version, marked with
   the merge's commit. Tonight's schedule runs it.

An **urgent fix** follows the same path, faster: a commit on `main` (or a merge request approved
at once). Production cannot be changed by hand, so it never drifts from what the repository says.
Make the same fix in development too (the same change in the editor and published, or the file
imported there as a new version): otherwise the next publication of that flow in development
undoes it, or makes a conflict in the merge request.

A file removed from `main` by mistake sends its flow to the trash. To get it back with its
schedule and history, **restore it from the trash first**, then **revert the commit**: the file
returns and adopts the flow of the same name in the same folder. In the other order a new flow is
made, and restoring the old one would leave two of one name.

## Moving a single flow

For a one-off move between two installations, or a copy kept aside, no repository is needed:
**Export** a flow as a JSON file and **Import** it elsewhere. The import matches every object
the flow uses by its name and folder and asks about the ones it cannot find.

More: [Export and import a flow](flows.md#export-and-import-a-flow).

## Good to know

- Git holds **flows**, not their data, connections or credentials: each installation keeps its
  own, and the map says which stands for which.
- A flow that reads an **uploaded file** cannot travel through Git (the file does not): make it a
  datasource where the flow is written.
- Tests run where the flow is published, in development; production trusts the review and does
  not run them again.
- One installation writes a folder. A copy of the database started with the same encryption key
  cannot be told apart from the original: switch Git off on the copy (or set a different
  `git.writerId`) before starting it. The same copy would also start the schedules.
- Everything here is optional and off until an administrator switches it on. An installation
  without Git works as it always did.

## Related

- [Low-code flows](flows.md)
- [Flows in Git](../integrations/git.md)
- [Scheduling](scheduling.md)
- [Audit log](../governance/audit-log.md)
