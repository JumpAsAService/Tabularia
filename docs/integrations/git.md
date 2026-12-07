# Flows in Git

An administrator can connect Tabularia to **a Git repository**. From then on, every
[publication of a flow](../capabilities/flows.md#draft-and-published-version) becomes **a
commit** of that flow's file in the repository: what runs is versioned where engineers keep
everything else, reviewed with the tools they already use, and diffed line by line.

An installation may instead **follow a branch** of the repository: the flows on that branch
are published there by themselves, and only a commit changes them. Development writes, someone
reviews a merge request, production follows `main` ([below](#following-a-branch)).

Git is **optional** and off until it is configured. An installation without Git works exactly
as before.

## At a glance

| What | How |
|---|---|
| Which server | Any Git server reachable over **HTTPS**, with a **token** (an access token the server issues, used as the password) |
| How many repositories | One per installation |
| What goes in it | The **published version** of every flow, as the [export file](../capabilities/flows.md#export-and-import-a-flow): its settings and every object it uses named by kind, name and folder. **No secret**, no draft, no data, no connection |
| Where | `<folder>/<the flow's folders>/<the flow's name>.tabularia-flow.json`, under a folder of the repository (`tabularia` by default) |
| When | One commit per publication, within seconds. Its message is the publication's message; its author is the person who published; the committer is «Tabularia» |
| Who | Administrators configure it in **Administration → Git**; observers see its state. Publishing is unchanged |

## Setting it up

1. Create a repository (or choose one) and a token that may **read and write** it. Most servers
   take any user name with a token; if yours wants a particular one, write it in **User name**.
2. In **Administration → Git**, fill in the repository's **URL** (`https://…`), the **branch**
   (`main` by default; it is created by the first commit if the repository has none), the user
   name, the **token** and the **folder** Tabularia writes into.
3. **Check the connection**: it says whether the server answered, and at which commit the branch
   is.
4. Switch Git **on** and **Save**. A first commit writes every flow already published.

The token is kept encrypted, as connections' passwords are, and never shown again: leaving the
field empty keeps it. It never appears in a log or in the audit.

## What happens to the files

- **Publishing** a flow writes its file (a publication that changes nothing in the file makes no
  commit).
- **Renaming or moving** a flow moves its file at the flow's next publication: one commit removes
  the old path and writes the new one.
- **Moving a flow to the trash** removes its file; **restoring** it writes it again, if it was
  published.
- Two flows of one name in the same folder do not share a file: the second one's file carries its
  id, `<name> (<id>).tabularia-flow.json`.
- **Write every published flow now** makes one commit after which the folder holds **exactly**
  the published flows: files of flows no longer published, or put in that folder by hand, are
  removed. The folder is Tabularia's; the rest of the repository is never touched.
- Changing the repository, the branch or the folder writes every published flow to the new place;
  what was waiting for the old one is dropped, and the files already at the old place are left as
  they are.
- Each commit's message ends with the flow's name, its version and its file's path.

## When Git does not answer

A publication **never fails** because of Git. Its commit is queued with it, in the same
transaction, and written in order by the orchestrator. If the server cannot be reached, refuses
the token, or the branch moved meanwhile (the commits are then made again on its new tip), the
commits wait: **Administration → Git** shows how many wait and since when, the latest error, and
when they will be tried again (after 15 seconds, then longer each time, up to every 10 minutes).
**Try again** tries at once.

A commit the server refuses for good (a hook, a protected branch, a scanner that takes a value in
a flow for a secret) holds the ones behind it. The panel shows it with its error; **Skip this
commit** leaves that publication's file unwritten and lets the others go on (the flow's next
publication writes its file again). The audit log records it.

## Good to know

- The URL must begin with `https://` and hold no user name, token, query or fragment. A kept token
  is sent only to the server it was entered for: changing the URL to another server asks for it
  again.
- A Git server with a company certificate: give its authority (PEM) in the chart's
  `git.caCert`; the gateway and the orchestrator trust it besides the public ones.
- A test installation with its own Git server inside the cluster may allow `http://` with the
  chart's `git.allowHttp: true` (`GIT__ALLOW_HTTP` on the gateway and the orchestrator).
- **One installation writes a folder.** The first commit writes `.tabularia-writer` in the
  folder, naming the installation (a print of its encryption key, or the chart's `git.writerId`).
  Another installation, a copy of the database restored elsewhere for instance, is refused there:
  the two would remove each other's files. Choose another folder or branch for it; if it is the
  same installation after its key changed, set `git.writerId` or remove that file in the
  repository.
- **A branch of its own.** Every commit is made on the branch's tip, cloned (only the tip) into a
  temporary folder: a repository or a branch for the flows alone keeps that small and quick. A
  branch other tools commit to often makes Tabularia start again more often.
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
   **push** events. Most Git servers sign the request with the secret; servers that send it as a
   token instead are accepted too. The request is only a signal: the installation reads the
   branch itself.

The flows already in the installation with the name and folder of a file on the branch are
**adopted**: they become the branch's, with their schedules and history. The others are made,
with the folders they need.

### What happens to the flows

- A file that appears or changes on the branch is **published**: the file's definition becomes
  the flow's draft and its published version, a version noted «from Git» with the commit. Name,
  description and engines come from the file too.
- A flow renamed or moved where it is written stays the **same flow** here, with its schedule and
  runs: the file carries the id the flow had there. A flow moved to the trash and restored where
  it is written comes back here as a new flow (its old one is in the trash).
- A file that **leaves the branch** sends its flow to the **trash**, from which an administrator
  can restore it as an ordinary flow. The whole **folder** missing from the branch is taken for a
  mistake, not for «no flow»: the panel says so, and nothing is applied or sent to the trash until
  it is back.
- The flows from the branch are **read-only**: saving, publishing, renaming, moving and deleting
  them is refused with a sentence naming the branch. An emergency is fixed with a commit on the
  branch. Their **schedule**, «Run now», Duplicate (the copy is an ordinary flow) and Export stay.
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
within seconds; the map serves every later file, and changing an entry applies again the flows
that use it. A reference the file holds without a name (an object deleted where the flow was
written) is never matched by its number: it is listed to match too. A flow that reads an
uploaded file is not applied: the file does not travel in Git, so make it a datasource where the
flow is written.

The panel lists every file on the branch with its flow and whether it is applied, waiting, or
what stops it; the commit followed and when it was read; and **Check now**.

## Related

- [Draft and published version](../capabilities/flows.md#draft-and-published-version)
- [Tests of a flow](../capabilities/flows.md#tests-of-a-flow)
- [Export and import a flow](../capabilities/flows.md#export-and-import-a-flow)
- [Spec: an installation follows a branch](../specs/flow-git-follow.md)
