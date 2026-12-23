# Flows in Git

An administrator can connect Tabularia to **a Git repository**. From then on, every
[publication of a flow](../capabilities/flows.md#draft-and-published-version) becomes **a
commit** of that flow's file in the repository: what runs is versioned where engineers keep
everything else, reviewed with the tools they already use, and diffed line by line.

An installation may instead **follow a branch** of the repository: the flows on that branch
are published there by themselves, and only a commit changes them. Development writes, someone
reviews a merge request, production follows `main` ([below](#following-a-branch)).

Git is **optional** and off until it is configured. An installation without Git works exactly
as before. To try it on one computer, with a Git server in the cluster, see
[step 15 of the kind guide](../deploy/kind.md#15-optional-flows-in-git-with-a-git-server-in-the-cluster-gitea).

## At a glance

| What | How |
|---|---|
| Which server | Any Git server reachable over **HTTPS**, with a **token** (an access token the server issues, used as the password) |
| How many repositories | One per installation |
| What goes in it | The **published version** of every flow (and of every [semantic model](#semantic-models-in-the-same-repository)), as the [export file](../capabilities/flows.md#export-and-import-a-flow): its settings and every object it uses named by kind, name and folder. **No secret**, no draft, no data, no connection |
| Where | `<folder>/<the flow's folders>/<the flow's name>.tabularia-flow.json`, under a folder of the repository (`tabularia` by default) |
| When | One commit per publication, within seconds. Its message is the publication's message; its author is the person who published; the committer is «Tabularia» (configurable, [below](#good-to-know)) |
| Who | Administrators configure it in **Administration → Git**; observers see its state. Publishing is unchanged |

## Setting it up

1. Create a repository (or choose one) and a token that may **read and write** it. Most servers
   take any user name with a token; if yours wants a particular one, write it in **User name**.
2. In **Administration → Git**, fill in the repository's **URL** (`https://…`), the **branch**
   (`main` by default; a branch that is not there yet is made by the first commit), the user
   name, the **token** and the **folder** Tabularia writes into.
3. **Check the connection**: it says whether the server answered, and at which commit the branch
   is.
   When the branch does not exist yet, it says so: «the branch «dev» is not there yet: the first
   commit makes it from «main»». A repository that already has commits gets the new branch
   **starting from its default branch**, so the two share a history and a merge request from `dev`
   into `main` can be opened. Only an empty repository starts a new history.
4. Switch Git **on** and **Save**. A first commit writes every flow already published.

The token is kept encrypted, as connections' passwords are, and never shown again: leaving the
field empty keeps it. It never appears in a log or in the audit.

## What happens to the files

- **Publishing** a flow writes its file (a publication that changes nothing in the file makes no
  commit).
- **Renaming or moving** a flow that is published, or renaming or moving a folder that holds
  published flows, queues the move of the file **at once** (a commit «Move …» that removes the old
  path and writes the new one), without waiting for a new publication.
- **Moving a flow to the trash** removes its file; **restoring** it writes it again, if it was
  published.
- Two flows of one name in the same folder do not share a file: the second one's file carries its
  id, `<name> (<id>).tabularia-flow.json`.
- **Write every published flow now** makes one commit after which the folder holds **exactly**
  the published flows: files of flows no longer published, or put in that folder by hand, are
  removed. The folder is Tabularia's; the rest of the repository is never touched.
- Changing the repository, the branch or the folder (in write mode) clears the latest error and
  the latest commit shown, drops the commits waiting for the old place and writes every published
  flow to the new one. The panel asks for confirmation first, saying how many commits are
  dropped and that files in the new folder that are not Tabularia's are removed. The files already
  at the old place are left as they are. Switching writing on from off does the same «every
  published flow», with the same confirmation. Going from «Follow» to «Write» does not. A new
  token makes the queue try again at once.
- The entries of the queue already written stay 90 days as a record, then are deleted.
- Each commit's message ends with the flow's name, its version and its file's path.

## Semantic models in the same repository

The [semantic models](../capabilities/semantic-models.md#export-import-and-git) are in the repository
too, with nothing more to configure: the same repository, branch, folder, user name and token as
the flows. A model is a small JSON document that says what the data means, and a review of a
measure's formula in a merge request is worth more than the same change made in a designer nobody
reads the history of.

| What | How |
|---|---|
| What goes in it | The **published version** of every model, as the [export file](../capabilities/semantic-models.md#export-and-import-a-model) (its name and description as they are at that moment, its definition, and every datasource and folder it names by kind, name and folder), in indented JSON with sorted keys, without the version of the application (an upgrade rewrites nothing): the file changes only when the model does, and a formula's `<` and `>` are written as they are. **No secret and no data**: not its drafts, versions, schedule, runs or aggregate files |
| Where | `<folder>/<the model's folders>/<the model's name>.tabularia-semantic-model.json`, in the **same tree as the flows**. The ending tells the kind of file: a flow and a model of one name in one folder never meet. The same rules as the flows for the characters a path cannot hold; two models whose names become the same path do not share a file: the one with the lower id keeps `<name>.…` and the others carry their id, `<name> (<id>).…`. When that changes (a model is published, renamed, moved, trashed or restored) the files of the others move in the same commits, so a model never has two files and never loses its file to another |
| When | One commit per **publication**, in the publication's own transaction: it is never lost, and a repository that does not answer never makes the publication fail (the commit waits). Its message is «Publish «name»» with the model's name, its version and its file's path; its author is the person who published. Saving a draft, restoring a version into the draft, running or scheduling the model write nothing |

What happens to the files is what happens to the flows':

- **Publishing** writes the file (a publication that changes nothing in the file makes no commit).
- **Renaming or moving** a published model, changing its description, or renaming or moving a folder
  that holds published models, rewrites its file at once (a commit «Move …» that removes the old path
  and writes the new one). A model never published has no file.
- **Moving a model to the trash** removes its file; **restoring** it writes it again, if it was
  published.
- **Write every published flow and semantic model now** (and the first time Git is switched on, or the
  repository, branch or folder changes) makes one commit after which the folder holds **exactly** the
  published ones of both kinds.

The files hold the models of **all** folders, with the folders' names in their paths, and the names
of the datasources a model's row rules read their permissions from (never their data). Whoever can
read the repository sees every model's definition, whatever its folder's permissions say. The
panel shows how many models have a file and how many commits of a model's file wait.

An installation that **follows a branch** reads the flows' files only for now; the models' files are
not applied there.

## When Git does not answer

A publication **never fails** because of Git. Its commit is queued with it, in the same
transaction, and written in order by the orchestrator. If the server cannot be reached, refuses
the token, or the branch moved meanwhile (the commits are then made again on its new tip), the
commits wait (a rejected push of several commits is first tried commit by commit, below):
**Administration → Git** shows how many wait and since when, the latest error, and
when they will be tried again (after 15 seconds, then longer each time, up to every 10 minutes).
**Try again** tries at once.

A commit the server refuses for good (a hook, a scanner that takes a value in a flow for a
secret) holds the ones behind it. When the server refuses a push of several commits as a whole,
Tabularia tries the first commit alone; if it goes through, the others are tried at the next
round, one at a time, until the one refused is the first. The error therefore stays on the right
commit, and it is the one **Skip this commit** skips. The panel shows it with its error; skipping
lets the others go on. The audit log records it.

After a skip, use **Write every published flow now** to bring the folder back in line: a file
that was skipped does not arrive until the flow is published again with a change, and a file that
was to be removed stays.

A **protected branch** refuses every commit: skipping does not help. Fix the token's permission or
choose another branch.

## Good to know

- The URL must begin with `https://` and hold no user name, token, query or fragment. A kept token
  is sent only to the server it was entered for: changing the URL to another server asks for it
  again.
- A Git server with a company certificate: give its authority (PEM) in the chart's
  `git.caCert`; the gateway and the orchestrator trust it besides the public ones.
- A test installation with its own Git server inside the cluster may allow `http://` with the
  chart's `git.allowHttp: true` (`GIT__ALLOW_HTTP` on the gateway and the orchestrator). When the
  setting is switched off later, an `http://` URL already saved is refused too: the loop and the
  check stop with a clear error, and the token is never sent in clear.
- **One installation writes a folder.** The first commit writes `.tabularia-writer` in the
  folder, holding the installation's id: the chart's `git.writerId` (`GIT__WRITER_ID`) or, when
  that is not set, a print of the **first** encryption (Fernet) key. With a rotated key
  («new,old») the print of **any** configured key is accepted, so the folder stays its own.
  Another installation is refused there: the two would remove each other's files. Choose another
  folder or branch for it.
- **A copy of the database started with the same key cannot be told apart** from the original.
  Before starting such a copy, switch Git off on it, or set a different `git.writerId`. (The
  same copy would also start the schedules.)
- A `git.writerId` set to take over an existing folder must be **exactly** the content of
  `.tabularia-writer`; or remove that file from the repository.
- **A branch of its own.** Every commit is made on the branch's tip, cloned (only the tip, a
  shallow clone) into a temporary folder on disk, not in memory: a repository or a branch for the
  flows alone keeps that small and quick. A branch that moved meanwhile is recognised and the
  commits are made again on its new tip, up to 3 times. Folders left by a killed process are
  removed when the loop starts. A branch other tools commit to often makes Tabularia start again
  more often.
- **The committer** is «Tabularia <tabularia@localhost>». For a server whose push rules accept
  only known committers, set `git.committerName` and `git.committerEmail` in the chart
  (`GIT__COMMITTER_NAME`, `GIT__COMMITTER_EMAIL`). The author stays the person who published.
- **Who can read what.** The repository holds the published flows of **all** folders, personal
  or restricted ones too, with the folders' names in the paths. Whoever can read the repository
  sees all of them: the folders' permissions do not apply there. Give the repository's access
  accordingly.
- The repository is a record: what is changed in it by hand is not read back by the
  installation that writes it. Another installation can follow it (below).
- The commits are written with a library built into Tabularia: the images need no `git` program.

## Following a branch

An installation that follows a branch takes its flows from it: it is the other end of the same
repository. The usual arrangement:

| Installation | Mode | Branch |
|---|---|---|
| Development | **Write my published flows** | `dev` |
| Production | **Follow a branch** | `main` |

A publication in development becomes a commit on `dev`; a **merge request** from `dev` into
`main`, reviewed in the Git server, is the promotion; once it is merged, production publishes the
flows it changed. An installation either writes or follows, never both.

### Setting it up

1. In **Administration → Git** of the installation that follows, choose **Follow a branch**, and
   fill in the same repository, the branch to follow (`main`), a token that may **read** it, and
   the same folder the writing installation uses.
2. **Check the connection**, switch Git **on** and **Save**. The branch is read at once, then
   every minute.
3. For changes to arrive at once rather than within the minute, add a **webhook** in the Git
   server: **Generate a secret** in the panel (it is shown once: copy it then), and give the
   server the address the panel shows (`<the installation's address><API prefix>/git/webhook`,
   `/api/git/webhook` on a standard installation), the secret, content type JSON, and the
   **push** events. The signature is accepted in `X-Hub-Signature-256` (`sha256=…`),
   `X-Hub-Signature` (`sha256=…`, some servers) or `X-Gitea-Signature`, or the secret itself in
   `X-Gitlab-Token`. The body may be up to 25 MB. A request that is not signed gets 401, even when
   the installation follows no branch (it does not say). The request is only a signal: the
   installation reads the branch itself, no sooner than 10 seconds after its last reading, so a
   burst of pushes (the server calls for every branch of the repository) is one reading. At most
   4 requests are checked at once; the others get 429, and lose nothing: the branch is read every
   minute anyway.

The flows already in the installation with the name and folder of a file on the branch are
**adopted**: they become the branch's, with their schedules and history. The others are made,
with the folders they need. A branch that does not exist is an error here («nothing to follow»).

The time to read the branch again is decided by the database's clock. A tip that cannot be read
or applied (a missing folder, a huge repository) is not cloned again every minute but after a
growing wait, up to 30 minutes, or sooner when the webhook, **Check now** or a change of the map
asks, but not more than once a minute.

### What happens to the flows

- A file that appears or changes on the branch is **published**: the file's definition becomes
  the flow's draft and its published version, a version noted «from Git» with the commit. Name,
  description and engines come from the file too. An engine that is not offered here is replaced as
  an import does ([Flows](../capabilities/flows.md)), and the table of files says which one was used
  instead: give the ClickHouse servers the same names in both installations to avoid it.
- A flow renamed or moved where it is written stays the **same flow** here, with its schedule and
  runs. A file's identity is the pair (installation, flow id) that the file carries. If the
  installation that writes changes (a development rebuilt, flows imported again), the same path
  stays the same flow, with its schedule and history, instead of being taken for another. A flow moved to the trash and restored where
  it is written comes back here as a new flow (its old one is in the trash).
- A file that **leaves the branch** sends its flow to the **trash**, from which an administrator
  can restore it as an ordinary flow. If a file was removed by mistake, restore the flow from the
  trash **first** (it comes back as an ordinary flow), **then** revert the commit: the file comes
  back and adopts the flow of the same name in the same folder, with its schedule and history.
  Done the other way round (revert first), a new flow is made, and restoring from the trash would
  leave two flows of one name. The whole **folder** missing from the branch is taken for a
  mistake, not for «no flow»: the panel says so, and nothing is applied or sent to the trash until
  it is back.
- The flows from the branch are **read-only**: saving, publishing, renaming, moving and deleting
  them is refused with a sentence naming the branch (the assistant does not open them to change
  nor save them either). An emergency is fixed with a commit on the branch. Their **schedule**,
  «Run now», Duplicate (the copy is an ordinary flow) and Export stay.
- A fix made as a commit directly on `main` must also be made in development (the same change in
  the editor and published, or the file imported there as a new version). Otherwise the next
  publication of that flow in development undoes it, or makes a conflict in the merge request.
- An error on one file, even an unexpected one, stays on that file; the others go on. A reference
  to a flow that another file of the same commit is about to create is not matched by name to a
  flow of the same name elsewhere: it waits until that flow exists. A file applied at the same
  time by another replica, or while the map changed, is applied again at the next round.
- The tests do not run here: they ran where the flow was published, and the merge request is
  the review.
- Leaving «Follow» (Git off, or «Write») makes every flow from the branch an ordinary one again;
  nothing is deleted.

### Objects that differ

A flow's file names the objects it uses by kind, name and folder. Each is matched here as an
[import](../capabilities/flows.md#export-and-import-a-flow) matches it: the same name in the same
folder, or the only one of that name. When development's names differ from production's (a
connection «Warehouse (test)» there, «Warehouse» here), the file **waits**: the panel lists it
under **References to match**, with a choice of this installation's objects of that kind.
Choosing one writes it in the **map** (which object stands for which), and the file is applied
within seconds; the map serves every later file, and changing an entry applies again the files
that name that reference (recognised by their references, not by their text). A reference the file holds without a name (an object deleted where the flow was
written) is never matched by its number: it is listed to match too. An
[import](../capabilities/flows.md#export-and-import-a-flow) matches by id only when the file comes
from this same installation (the file's `exported_from.installation` is this installation's id);
a file from another installation is never matched by id: by name in the same folder, or the only
object of that name, or left to fix by hand. A flow that reads an
uploaded file is not applied: the file does not travel in Git, so make it a datasource where the
flow is written.

The panel lists every file on the branch with its flow and whether it is applied, waiting, or
what stops it; the commit followed and when it was read; and **Check now**.

## Related

- [Draft and published version](../capabilities/flows.md#draft-and-published-version)
- [Tests of a flow](../capabilities/flows.md#tests-of-a-flow)
- [Export and import a flow](../capabilities/flows.md#export-and-import-a-flow)
- [Semantic models: export, import and Git](../capabilities/semantic-models.md#export-import-and-git)
- [Spec: an installation follows a branch](../specs/flow-git-follow.md)
