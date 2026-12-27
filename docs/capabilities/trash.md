# The trash

When somebody deletes a flow, a datasource, a report or any other object of a folder, it is not
lost at once. For some days it is in the **trash**: nobody sees it and nothing can use it, and
an administrator can put it back **as it was**. After those days it is gone for good.

## At a glance

| | |
|---|---|
| What goes to the trash | Every object of a folder: flows, flow groups, datasources, connections, saved views, scripts, SQL scripts, notebooks, reports, dashboards, data APIs, Bayesian models, semantic models, and folders themselves |
| For how long | **7 days**, changed in **Administration → Settings**, under «History kept» (or `TRASH__RETENTION_DAYS`, `trash.retentionDays` in the chart). 0 turns the trash off |
| Who sees it | **Administrators** (and observers, without the buttons). For everybody else a deleted object is simply gone |
| Where | **Explore**, under the list of the folder the object was in; **Administration → Trash**, all of it |
| What comes back | The object with its id, its versions, its run history, its schedule, its contract, its share links, its keys, its permissions (a folder's) |
| What does not | What was of the moment: a notebook's sessions, who was in a flow's editor, the state of a data API's pods (the orchestrator brings them up again) |
| Who may delete | Whoever may today, with the same refusals («it is used by …») |

## Deleting

Who may delete does not change. In Explore and in Flows, an object that nothing uses and that
has no schedule leaves the list without a question: for six seconds **Undo** (or Ctrl/⌘+Z)
takes it back, and only then is it deleted. Folders, connections, datasources, anything
scheduled or used by something else, a report or dashboard with a live share link, a published
semantic model, and a data API or stream consumer that is not a draft still ask. The dialog that asks for confirmation says for how
many days an administrator can restore it. A deletion the server refuses (something still uses
the object) puts the row back and says why.

Several objects can be deleted together, in Explore ([several rows](../concepts.md#folders-and-permissions)):
those nothing uses leave at once, with one **Undo**; the others are listed in one dialog that says
who uses them.

From that moment the object is deleted for everything in Tabularia: it is in no list, search or
selector, its schedule does not run, a data API stops answering, a share link no longer opens,
and its name is free in the folder. What pointed at it by its id (a flow group's cell that ran
a deleted flow) fails as it does after any deletion, and works again if the object is restored.

## Restoring

An administrator opens the folder the object was in, in **Explore**: under the folder's list,
«deleted here» shows what was deleted from it, faded, with who deleted it and the days it has
left. **Restore** puts it back; the trash can icon beside it deletes it **now, for good**.
**Administration → Trash** lists everything in the trash with the folder each was in: it is
where an object whose folder was itself deleted is found.

A restored object is what it was:

- the same id: links, favourites and whatever uses it by its id work again;
- a flow's or a flow group's **runs**, an object's **versions**, a datasource's **contract**
  with its history, a report's or dashboard's **share links** (each in the state it had), a
  data API's **keys**;
- its **schedule**. A next time that passed while it was in the trash is not run: the next one
  is counted from the restore.

Sometimes the folder has changed while the object was away, and the restore says what is in
the way instead of guessing:

| What happened meanwhile | The restore |
|---|---|
| Another object took its name in the folder | Asks for another name to restore it under |
| Its folder was deleted too | «Restore the folder first»: folders are in the trash with their permissions |
| Something it cannot work without was deleted after it (the connection of a datasource or of a flow's notices, the datasource of a data API) | «Restore it first», naming it |
| A report or a dashboard reads something that is still in the trash | It is restored, and the message names what to restore too |
| Its folder, or what it cannot be without, is gone for good | It cannot be restored, and says why |

## Datasources and the storage

A deleted datasource's file stays in the storage for as long as the datasource is in the trash,
so that it comes back with its rows. **Deleting a large datasource does not free its space at
once**: it is freed when its days end, or when an administrator deletes it now from the trash
(then after the usual grace, a little over an hour by default).

While a datasource is in the trash nobody but an administrator can read its file.

## Folders

A folder can only be deleted when it is empty, and it is empty once everything in it has been
deleted. The folder then goes to the trash too, with its permissions: what was in it comes back
after the folder has. Deleting a folder **now, for good** from the trash makes what was in it
impossible to restore.

When a user is deleted, their own folder goes with them if it is empty. If what was in it is in
the trash, the folder goes to the trash too: restored, it is a folder of nobody, which an
administrator gives to somebody from its permissions.

## For administrators

- **The setting.** **Administration → Settings → History kept → Deleted objects kept in the
  trash for**, from 0 to 3650 days, 7 by default, in force at once; the installation's value is
  `TRASH__RETENTION_DAYS` (`trash.retentionDays` in the Helm chart), which the panel's value
  overrides. An object keeps the days it was deleted with: changing the setting changes what is
  deleted from then on. With 0 a deletion is for good at once, as before the trash existed.
- **A long history.** Deleting or restoring a flow with tens of thousands of runs takes some
  seconds more than it did, as the runs are kept. Once begun it ends, even if the page stops
  waiting.
- **The room it takes.** What is kept of a deleted object stays in the catalog database until
  its days end; a flow with a long run history is the largest (**Administration → Trash** shows
  how much each keeps). A datasource's file stays in the storage.
- **The audit** records the deletion as before (`flow.delete`, …), the restore
  (`flow.restore`, …) and the end (`trash.purge`, by an administrator or by the days).
- **The API**: `GET /trash`, `POST /trash/{id}/restore` (optionally with `{"name": "…"}`),
  `DELETE /trash/{id}`.
- **Upgrades.** What is in the trash is restored into the tables of the version that restores
  it: an object deleted before an upgrade comes back after it.
- **What is not in the trash**: users, groups, registries, scripting environments, webhooks,
  tokens, and a datasource's contract deleted by itself. These are deleted for good, as before.
