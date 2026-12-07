# Spec: flows written to Git (`flow-git`)

Status: **decided by the owner on 2026-12-07** (the third of the four steps towards flows in Git,
after `flow-publish.md` and `flow-tests.md`). Its migration (0054) was approved in advance the
same night. The fourth step (an installation that follows a branch) has its own section at the
end and is built after this one.

## Objective

An administrator may connect the installation to **a Git repository**. From then on, every
publication of a flow becomes **a commit** of that flow's file in the repository: the history of
what ran is kept where engineers keep everything else, reviewed with the tools they already have,
and ready to be read by another installation (the fourth step).

Git is **optional**: off until an administrator configures it in the administration panel
(the owner). An installation without Git works exactly as before.

Success: with Git configured, publishing a flow puts, within seconds, a commit in the repository
whose file is the flow's export file of what was published, whose message is the publication's
message, and whose author is the person who published. A publication never fails because Git is
slow or down: the commit follows when Git answers again, and the panel says what is waiting.

## Decisions

| Topic | Decision |
|---|---|
| Which Git | **Any Git server over HTTPS** with a **token** (the owner): the repository's URL, a user name (some servers need a given one; most take any), the token as password. No host-specific API: plain Git |
| How many repositories | **One** per installation (the owner), configured by an administrator |
| What goes in it | **Flows only** (the owner): datasources, connections and the rest stay in the installation |
| Which version of a flow | The **published** one, as the export file (`flow-export-import.md`): no secret, every object named by kind, name and folder. A draft is never written |
| Where in the repository | Under a folder of the repository (`tabularia` by default), at `<folder>/<the flow's folder path>/<the flow's name>.tabularia-flow.json`. A name's characters a path cannot hold (`/`, `\`, control characters, a leading `.`) become `_`. Two flows of a folder may share a name: when another flow's file is already at that path, the later one's file takes its id, `<name> (<id>).tabularia-flow.json` |
| One commit per publication | Message: the publication's message (or «Publish «name»» when it has none) and, below it, the flow's path, version, and the forced-publication reason when there is one. Author: the person who published (their name and email in Tabularia). Committer: «Tabularia <tabularia@localhost>» by default, configurable (`git.committerName`, `git.committerEmail`; `GIT__COMMITTER_NAME`, `GIT__COMMITTER_EMAIL`), for servers whose push rules accept only known committers |
| Moved or renamed flow | Renaming or moving a published flow, or renaming or moving a folder that holds published flows, with Git in write mode queues the move **at once** (a commit «Move …» removes the old path and writes the new one), without waiting for a new publication |
| A branch that is not there | If the repository has commits, the first commit creates the branch **from the repository's default branch** (common history: a merge request `dev` → `main` can be opened). Only an empty repository starts a new history. «Check» says: «the branch «dev» is not there yet: the first commit makes it from «main»». In follow mode a missing branch is an error («nothing to follow») |
| Flow moved to the trash | Its file is removed (one commit); restored, it is written again if it was published |
| The first time | When Git is switched on, and on «Write every published flow now»: one commit makes the folder hold exactly the published flows (files of flows no longer published, or written by hand in that folder, are removed: the folder is Tabularia's) |
| Order and failures | The commits wait in a queue in the catalog, written **in the same transaction as the publication** (no publication without its commit). The orchestrator writes them in order, one replica at a time; a push refused because the branch moved is retried on the new tip; an error is kept, shown in the panel, and retried with a growing wait (up to 10 minutes). A push refused as a whole (hook, secret scanner) is retried with the first commit alone; if it goes through, the others are retried at the next round, one at a time, until the refused one is the first: the error stays on the right commit, the one «Skip» skips. After a skip, «Write every published flow now» realigns the folder (a skipped file does not arrive until the flow is published again with a change; a file to remove stays). A protected branch refuses **all** commits: skipping does not help, the permission or the branch must change |
| The queue's record | Entries already written stay 90 days as a record, then are deleted |
| Changing the place | Changing the repository, the branch or the folder (write mode) clears the latest error and the latest commit shown, drops the waiting commits (the panel asks for confirmation, saying how many) and queues «every published flow» (also confirmed: files in the folder that are not Tabularia's are removed). Switching writing on from off does the same, confirmed. Going from follow to write does not. A new token makes the queue try again at once |
| Who writes a folder | The marker `<folder>/.tabularia-writer` holds the installation's id: `git.writerId` (`GIT__WRITER_ID`), else a print of the **first** Fernet key. With a rotated key («new,old») the print of **any** configured key is accepted. A copy of the database started with the same key is **not** told apart: Git must be switched off on the copy (or a different `git.writerId` set) before starting it (it would also start the schedules). A `git.writerId` set to resume an existing folder must be exactly the content of that file, or the file is removed from the repository |
| Who reads the repository | It holds the published flows of **all** folders, personal or restricted ones too, with the folders' names in the paths. Whoever reads the repository sees them all; the folders' permissions do not apply there |
| Only HTTPS | The URL must be `https://`. `http://` is accepted only when the installation says so (`GIT__ALLOW_HTTP=true`, for a test cluster's own Git server). An `http://` URL already saved is refused too when the setting is switched off later: the loop and the check stop with a clear error, so the token never leaves in clear |
| Secrets | The token is encrypted in the catalog as the connections' passwords are (Fernet), never answered back by the API (only whether one is set), never in a log or an audit entry |
| Who | Only administrators configure Git. Publishing is unchanged: whoever may publish a flow makes its commit |
| Read back | **Not in this step**: what the repository holds is not read by this installation (the fourth step) |

## The migration (0054)

- `git_settings` (one row, `id = 1`): `enabled` (false), `url`, `branch` (`main`), `username`
  (`git`), `token_encrypted`, `folder` (`tabularia`), `updated_at`, `updated_by`, and the
  latest outcome: `last_commit`, `last_commit_at`, `last_error`, `last_error_at`.
- `git_outbox`: `id`, `kind` (`write` | `remove` | `all`), `flow_id` (null for `all`; no foreign
  key: a removed flow keeps its entry), `path`, `old_path`, `content` (the file, or for `all` a
  JSON object path → file), `message`, `author_name`, `author_email`, `created_at`, `done_at`,
  `commit_sha`, `attempts` (0), `next_try_at`, `last_error`.
- `flows.git_path` (null): the path the flow's file was last written at.

Additive only; server defaults; nothing removed.

## The gateway

- `GET /admin/git` → the settings (the token as `token_set: true|false`), the queue (waiting
  entries, the oldest's age), the latest commit and the latest error.
- `PUT /admin/git` `{enabled, url, branch, username, token?, folder}`: checks the URL, the branch
  name and the folder; a token sent replaces the kept one, an empty one keeps it. Switching Git on
  queues «every published flow». Audit `git.settings` (never the token).
- `POST /admin/git/check` (the form's values, or the kept ones): connects and lists the branch:
  «branch found at <commit>», «the repository is empty: the branch is made at the first commit», «the branch «dev» is not there yet: the first commit makes it from «main»»,
  or what the server answered (wrong token, unknown repository, no such host).
- `POST /admin/git/write-all`: queues «every published flow» now.
- `POST /admin/git/retry`: the waiting entries are tried at once.
- Publishing a flow (`POST /flows/{id}/publish`), moving it to the trash and restoring it queue
  their entry when Git is on, in their own transaction.

## The orchestrator

A loop (`flow-git`) wakes every 5 seconds, takes a Postgres advisory lock (one replica writes),
and when entries are waiting: clones the branch (shallow, only the tip, into a temporary folder on disk, not in memory), applies each entry as its
own commit in order, pushes, and marks them done with their commit; a push refused because the
branch moved is recognised and the commits are made again on the new tip (three times, then later). Folders left by a killed process are removed when the loop starts. The library is go-git
(Apache-2.0, pure Go): the image needs no `git` program.

## The interface

Administration → **Git**: on/off, URL, branch, user name, token (a password field: «set» when one
is kept), folder; «Check the connection»; «Write every published flow now»; the state: latest
commit (short hash, when), waiting commits, latest error with «Try again». Changing the repository,
branch or folder, or switching writing on, asks for confirmation (how many waiting commits are
dropped; files that are not Tabularia's are removed from the folder). A short text says what
goes in the repository and what does not. Five languages.

## Testing

Go: the paths (folder, names with odd characters, two flows of one name in a folder), the queue written in the publication's transaction, the loop against a local
bare repository (commits in order, author and message, a move, a removal, «every published flow»
removing stale files, a push refused and retried on the new tip, an unreachable server leaving
the entries waiting with their error), the settings never answering the token. Live on kind with
a Git server in the cluster: publish, see the commit; Chrome and Firefox for the panel.

## The fourth step: an installation follows a branch

Its own spec: [flow-git-follow.md](flow-git-follow.md). Recorded here as it was decided the same
night, so that this step did not close the way to it:
an installation may **follow a branch** (production follows `main`); a flow whose file appears or
changes on that branch is imported and published there, through the import's matching (by name
and folder) and the tests; **promotion is a merge request** in the Git server, reviewed there;
flows managed by Git are **read-only** in the installation that follows the branch; a map per
installation says which connection stands for which (a test database here, the production one
there). Its own spec comes before it is built.
