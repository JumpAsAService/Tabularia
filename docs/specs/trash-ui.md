# Spec: the trash in the pages (`trash-ui`)

Status: **written and built on 2026-12-01.** A module of `docs/specs/trash-map.md` (**the
map**); it stands on `trash-core.md`. Where this spec says nothing, those hold.

## Objective

The owner's words: a deleted object is «visible only to administrators, half transparent, with
the button to restore it». Where it was: in its folder, in Explore. And all together, in
Administration, where what was in a folder that is itself deleted is found.

Success: an administrator opens the folder an object was deleted from and sees it under the
folder's list, faded, with who deleted it and the days it has left, and restores it with one
click; whoever is not an administrator or an observer sees nothing new, but the sentence of
the deletion's dialog.

## Decisions

| Topic | Decision |
|---|---|
| Where, in Explore | **Under the list of the open folder**, apart from it (a dashed line, a small heading «n deleted here»), never mixed with the folder's rows: the list's keys, filters, counts and menus are untouched. At the top level: the folders deleted there |
| What a row shows | The kind's icon, the name struck through, the kind, who deleted it and how long ago, the days left (in the colour of a warning on the last day) |
| Half transparent | What is deleted is faded (55%); the buttons that act on it are not |
| The buttons | **Restore**, and a trash can: «Delete now, for good», after a confirmation. For an administrator only; an observer sees the rows |
| A name that is taken | The restore answers with a dialog that asks for another name, the taken one already in the field |
| A refusal | In the person's language for the ones met often (the folder or something needed is in the trash, the folder is gone, the days ended), with the name it carries; otherwise the gateway's sentence |
| What is still missing | After a restore that names what the object reads in the trash: a warning that lists it |
| After a restore | The folder's lists and the tree are read again |
| Administration → Trash | Everything in the trash, with the folder each was in, how much is kept for each, the same two buttons; the count in the panel's navigation |
| The dialog of a deletion | «This cannot be undone» becomes «An administrator can restore it for n days» where the trash is on; the days are read from `GET /trash/days`, which answers everybody |
| The pages of a single kind | No faded rows there (the owner's decision). Their confirmations of a deletion (Flows, Datasources, Connections, Bayesian models) say the days too, as Explore's; a datasource's no longer says that its file is removed |
| The days | Read once a session (`useTrashDays`); Administration → Trash says them and that they are changed in Settings, under «History kept» |
| A phone | The rows stay rows; who deleted it gives way to the days and the buttons |

## Where the code goes

```
frontend/composables/useTrash.ts            the calls, and the pure rules (tests/trash.test.mjs)
frontend/components/trash/TrashList.vue     the list, for a folder or whole
frontend/components/trash/kindIcon.ts
frontend/components/admin/TrashSection.vue
frontend/components/ProjectBrowser.vue      the list under the folder's; the dialog's sentence
frontend/components/AdminPanel.vue          the section
frontend/i18n/locales/*.gen.ts              `trash.*`, five languages
docs/capabilities/trash.md                  the guide
```

## Testing strategy

- `tests/trash.test.mjs`: the days left, the order, the kinds, the sizes, the refusals told.
- `tests/i18n.test.mjs`: the five languages have the same keys and plural forms.
- On the test cluster, in Chromium and in Firefox, wide (1440) and narrow (390): the rows under
  a folder's list; the dialog's sentence; a restore; a restore under another name; «Delete
  now»; Administration → Trash; no sideways scroll; no failed request but the refusal asked for.

## Not built

- The faded rows in the pages of a single kind (the owner's decision: Explore and Administration
  only).
