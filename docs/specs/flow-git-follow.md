# Spec: an installation follows a branch (`flow-git-follow`)

Status: **decided by the owner on 2026-12-07** (the fourth of the four steps towards flows in
Git, after `flow-publish.md`, `flow-tests.md` and `flow-git.md`). Its migration (0055) is
additive, as the owner approved for these steps.

## Objective

An installation (production) may **follow a branch** of the Git repository another
installation (development) writes to. A flow whose file appears or changes on that branch is
**published there by itself**; a file that leaves the branch sends its flow to the trash.
**Promotion is a merge request** in the Git server: development publishes to its branch
(`dev`), someone reviews and merges into `main`, production follows `main`.

In the installation that follows, the flows that come from Git are **read-only**: what runs
there is what the branch holds, and the only way to change it is a commit on the branch.

Success: with production following `main`, merging a merge request that changes a flow's file
makes, within a minute (seconds with the webhook), the new version the one production runs:
same schedules, same run history, the commit named on the version. A file that cannot be
applied (it names a connection production does not have) changes nothing there and says why in
**Administration → Git**, where the administrator picks what stands for it.

## Decisions

| Topic | Decision |
|---|---|
| Write or follow | An installation **writes** (the third step) **or follows**, never both: **Administration → Git** has a mode, «Write my published flows» or «Follow a branch». The repository's URL, branch, user name, token and folder are the same fields |
| What is read | The files `*.tabularia-flow.json` under the folder, at the branch's tip. Nothing else of the repository |
| How production learns | **Every minute** (by the database's clock) the orchestrator asks the server for the branch's tip (one light request); **and a webhook** (the owner): the Git server calls `POST /api/git/webhook` at every push, signed with a secret Tabularia generates, and the next round starts within seconds. «Check now» in the panel does the same |
| Which flow a file is | In order: the flow that file **already** made or updated (by its path); the flow of the **same id in the writing installation** (the pair `exported_from.installation` + `exported_from.flow_id`, written in every file: a flow renamed or moved in development keeps its schedules and history in production; if the writing installation changes (development rebuilt, flows imported again), the same path stays the same flow, with its schedule and history, instead of being taken for another); a flow **not from Git of the same name in the same folder** (it is adopted: this is how the flows already in production are attached the first time); otherwise **a new flow** |
| Where | The file's path under the folder is the flow's folder path; missing folders are made (owned by the administrator who last saved the Git settings). The flow's name is the file's (`flow.name`) |
| References | Matched by their name in a folder of the same path, or as the only object of that name (never by their id: ids of two installations say nothing of each other), after **the map**: a table the administrator fills in **Administration → Git** saying which object stands for one the files name («connection «Warehouse (test)»» → «Warehouse»). A reference the file names without a name (an object gone where it was written) is never matched by its number: ids of two installations say nothing of each other. A reference to a flow that another file of the same commit is about to create is not matched by name to a namesake elsewhere: it waits until that flow exists. A reference not matched **stops that file**: the flow stays as it was, the panel names what is missing, with a picker that writes the map. Every round tries again |
| Uploaded files | A flow whose source is an uploaded file is not applied (the file does not travel): the panel says to make it a datasource |
| Tests | **Not run in production** (the owner): the merge request's review is the check; the tests ran in development before the publication |
| What is written | The file's definition becomes the flow's draft **and** its published version, in one transaction: a version noted «from Git <commit>», published by no one (shown «from Git»), its message the tip commit's subject. Name, description and engines too (an engine production does not offer falls back to its default, as the import does) |
| Read-only | A flow from Git refuses, with a sentence naming the branch: saving, renaming, moving, publishing, promoting an old version, importing a version onto it, moving it to the trash. Its **schedule**, its runs, «Run now», its tests panel, Duplicate (the copy is an ordinary flow) and Export stay. **No detaching** (the owner): an emergency is a commit on the branch |
| Schedules | They stay as production set them, whoever wrote the new version: the review is the check, and each run is still checked with its scheduler's rights. The audit records each application |
| A file that leaves the branch | Its flow goes **to the trash** (the owner), as a deletion does: restorable by an administrator, restored as an ordinary flow (no longer from Git). The **folder** gone from the branch is an error, not «no file»: nothing is applied and nothing sent to the trash until it is back |
| The map changed | The files that name that reference (recognised by their references, not by their text) are applied again at once: an object chosen wrongly is corrected without waiting for a commit |
| Files that cannot be read | A file larger than 5 MB, not UTF-8, or not a flow's file waits with its error; the others are applied. Any error on a file, even an unexpected one, stays on that file and the others go on |
| A tip that cannot be applied | A tip that cannot be read or applied (a missing folder, a huge repository) is not cloned again every minute: the wait grows up to 30 minutes, or ends at once on a webhook, «Check now» or a change of the map |
| Concurrency | A file applied at the same moment by another replica, or while the map changed, is applied again at the next round |
| A missing branch | An error («nothing to follow»); the branch is never made by a following installation |
| A file removed by mistake | The flow goes to the trash. To get it back with schedule and history: restore it from the trash first (an ordinary flow again), then revert the commit: the file returns and adopts the flow of the same name in the same folder. In the other order a new flow is made, and the restore would leave two flows of one name |
| An emergency fix on `main` | It must also be made in development (the same change in the editor and published, or the file imported as a new version); otherwise development's next publication of that flow undoes it or conflicts in the merge request |
| The assistant | It does not open a flow from Git to change it, nor save it |
| Mode changed | Leaving «Follow» (Git off, or «Write») makes every flow from Git an ordinary flow again; nothing is deleted |
| Who | Administrators configure it, fill the map and generate the webhook's secret; observers see the state |
| Secrets | The webhook's secret is generated by Tabularia, shown **once**, kept encrypted (Fernet), never answered again (only whether one is set). The webhook's body is never trusted: it only wakes the round, which reads the branch itself |

## The file

The file the third step writes gains `exported_from.flow_id` (the flow's id where it was
written, as a string like `app_version`) and `exported_from.installation` (the writing
installation's id, the one of the `.tabularia-writer` marker). Exports downloaded by hand carry it too: it names
nothing secret, and an import ignores it. Files written by hand without it are matched by path
and name.

## The migration (0055)

- `git_settings`: `mode` (`write`; `follow`), `webhook_secret_encrypted`, and the following
  state: `follow_commit` (the tip last read), `follow_read_at`, `follow_checked_at`,
  `follow_wake_at` (a webhook or «Check now» asked for a round).
- `flows.git_managed` (false): the flow comes from the branch it follows (read-only).
- `flow_versions.git_commit`: the commit a version came from.
- `git_follow_files`: one row per file of the branch's tip: `path` (unique), `blob` (the file's
  Git hash), `content`, `flow_id` (no foreign key, as `git_outbox`), `commit` and `subject` (the
  tip's commit it was read at, and its first line), `applied_blob`, `error`,
  `missing` (JSON: the references not matched), `updated_at`, `applied_at`.
- `git_reference_map`: `kind`, `name`, `folder` (the path, JSON), `target_id`; unique on
  `kind, name, folder`; `updated_at`, `updated_by`.

Additive only; server defaults; nothing removed.

## The gateway

- `GET /admin/git` adds `mode`, `webhook_secret_set`, `follow_commit`, `follow_read_at`,
  `follow_checked_at`, and the files' counts (applied, waiting with an error).
- `PUT /admin/git` takes `mode`. Switching to «follow» starts a round; leaving it clears
  `git_managed`.
- `POST /admin/git/webhook-secret` → `{secret}`: a new secret, shown once (admin).
- `POST /admin/git/sync`: a round now (admin), as the webhook does.
- `GET /admin/git/follow` (observer): the files (path, flow, state, error, commit), the
  references not matched (kind, name, folder, type, the files that need them, the candidates),
  and the map.
- `PUT /admin/git/map` `{kind, name, folder, target_id}` (admin): writes an entry of the map
  (`target_id` null removes it) and starts a round. Audit `git.map`.
- `POST /git/webhook` (no session): accepted when signed with the secret, by
  `X-Hub-Signature-256: sha256=<hmac>` (GitHub, Gitea, Forgejo and others), `X-Hub-Signature:
  sha256=<hmac>` (some servers), `X-Gitea-Signature`, or `X-Gitlab-Token`; 204 and the round
  wakes; 401 otherwise, **also** when the installation follows no branch (it does not reveal
  that). The body (25 MB at most) is not read for anything else.
- The routes that change a flow refuse a flow from Git with 409.

## The orchestrator

The `flow_git_loop` of the third step, in «follow» mode, under the same advisory lock: every
minute, or within 5 seconds of a wake, it reads the branch's tip (`ls-remote`). When the tip
moved, it clones the branch (shallow, into a temporary folder on disk), reads the folder's files, and updates
`git_follow_files`: a new or changed blob waits to be applied; a path gone sends its flow to the
trash. Then every file whose blob is not applied yet is applied, each in its own transaction (which
checks again that the settings and the file are the ones read, and writes the draft, the version
and the publication together), in passes (a flow that names another flow from the same commit finds it on the next pass). An
error stays on the file and is tried again at the next round.

## The interface

- **Administration → Git**: the mode; in «Follow»: the webhook (its address to copy, «Generate
  a secret» showing it once), the state (the commit followed, when it was read, «Check now»),
  the files (each with its flow, applied or what stops it), the **references to match** (each
  with a picker of this installation's objects of that kind), and the map with «Remove».
- **The flow editor**: a flow from Git opens read-only, with a band «This flow comes from Git
  (branch «main»): change it in the repository»; Save, Publish and the editing actions are
  absent. The version history shows «from Git <commit>».
- Five languages.

## Testing

Go: against a local bare repository, a file applied (new flow, folders made, version from Git),
changed (same flow, new version), renamed in the writer (same flow by `flow_id`), adopted (an
ordinary flow of that name), removed (to the trash, restored as ordinary), a missing connection
(the file waits, the map makes it apply), an uploaded file refused, two flows naming each other
applied in passes; the read-only refusals; the webhook's three signatures and a wrong one; the
mode changes. Live on kind with the Git server in the cluster: a commit on the branch through
Gitea, applied within a minute and at once with the webhook; Chrome and Firefox for the panel
and the read-only editor.

## Not in this step

- Datasources, connections, dashboards in Git: flows only (the owner).
- Opening the merge request from Tabularia: it is opened in the Git server.
- A production that also writes: one mode per installation.
