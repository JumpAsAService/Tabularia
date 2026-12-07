# Spec: a flow's draft and its published version (`flow-publish`)

Status: **decided by the owner on 2026-12-07** (the first of the four steps towards flows in Git;
`flow-export-import.md` came before it). Its migration (0052) was approved in advance the same
night («migrations yes, no push»).

## Objective

Today every save of a flow is what its schedule, its flow groups and «Run now» run at once:
whoever edits a flow edits production. A flow gets a **draft** and a **published version**:
saving changes the draft, **Publish** makes the draft the version everything runs.

Success: editing and saving a scheduled flow changes nothing in what runs until someone
publishes; the editor says whether the draft differs from what runs; every publication is a
version with who published it, when and why.

## Decisions

| Topic | Decision |
|---|---|
| Save | Updates the draft only (`flows.definition`, as today, a version per save as today) |
| Publish | A button of the editor, with a message: the draft (saved first when it has unsaved changes) becomes the **published version** |
| What runs the published version | The schedule, the flow groups' cells, «Run now» of the flows' list, a flow run by another flow's Run-flow node: everything the orchestrator launches (`loadJobFlow`) |
| What runs the draft | The editor's Run and its previews, the scripts' trials: what a person does while editing, as today. A flow with control nodes (scripts, containers, models, refreshes, flows it runs) is run by the orchestrator: the editor asks for its draft (`POST /flows/{id}/run-now?draft=1`, EDIT needed, the run marked `editor`) |
| The assistant | Its plans run and schedule a flow's published version: a flow its confirmed plan creates is published by that plan (it has no tests yet; with Git on, its file is written at the next round); a flow that exists is never published by the assistant, so a plan that changes it cannot also run or schedule it, nor can a plan run or schedule a flow never published |
| Versions clean-up | The periodic clean-up of old versions never deletes a published version |
| Run from the editor | Whoever may edit runs the draft. Someone who has only the right to run runs the draft **only when it equals the published version**; otherwise the run is refused with a clear sentence |
| A scheduled run and an editor trial | A scheduled run that finds an editor trial in progress **waits** for it to end (it is not skipped); a flow group's cell does not count an editor trial as its own run |
| Partial writes | Saving the schedule, or renaming or moving a flow, writes only those fields, not the draft. A flow that arrived from Git while someone was saving it refuses that save (409) |
| First publication | Publishing a flow never published checks the rights on **all** its script and container nodes and its pinned Bayesian models, as a save does |
| dbt export | With the AI as without it, it uses the published version |
| The assistant and Git | The assistant neither opens for editing nor saves a flow that comes from Git |
| Who publishes | Whoever may edit the flow (EDIT on its folder) (the owner): no new right |
| Existing flows | At the upgrade, each flow's current definition becomes its published version: nothing changes in what runs |
| A flow never published | A new, duplicated or imported flow is a draft: it cannot be scheduled or run from the list until it is published; a flow group or a Run-flow node that reaches it fails with «the flow «name» has never been published» |
| Someone else's schedule | The check that turns off another person's schedule when a flow reads or writes more moves from the save to the publication (a draft runs nothing) |
| Objects in use | A model, a saved script, an environment or an uploaded file that the **published** version uses is in use as when the draft uses it: they are checked in both |
| Versions | The versions list marks the published ones with their message and who published them; restoring an old version («Promote») restores it into the draft |
| What the views show | Lineage and the dbt export show the published version (what runs), or the draft of a flow never published; the JSON export is the draft (what the editor shows) |

## The migration (0052)

Additive, with defaults; one backfill that changes no draft.

| Table | Column | Type | What it is |
|---|---|---|---|
| `flows` | `published_definition` | text, null | the published version's definition (null: never published) |
| `flows` | `published_version` | integer, null | its number in `flow_versions` |
| `flows` | `published_at` | timestamp, null | when |
| `flows` | `published_by` | integer, null, FK users | who |
| `flow_versions` | `published_at` | timestamp, null | set on the versions that were published |
| `flow_versions` | `published_by` | integer, null, FK users | who published it |
| `flow_versions` | `publish_message` | text, null | the message |

Backfill: every flow's `published_definition` is its `definition`, `published_version` its latest
version, `published_at` the upgrade's time; that version is marked published with the message
«published at the upgrade». A gateway of the previous version ignores the columns and runs the
draft, as it always did.

## The gateway

- `POST /flows/{flow_id}/publish` `{message}` (Go only): EDIT on the folder and the flow opens
  for the person; the draft passes the checks of a save; the draft is recorded as a version if it
  is not the latest already, that version is marked published, and `flows.published_*` take it.
  The guard of someone else's schedule compares the new published version with the previous one.
  The audit records `flow.publish`. Publishing what is already published answers 200 and changes
  nothing.
- `loadJobFlow` reads `published_definition`; a flow never published is reported by
  `orchestrate` with the sentence above. The scripts' trial reads the draft.
- `PUT /flows/{flow_id}/schedule` and `POST /flows/{flow_id}/run-now` refuse a flow never
  published (409, «Publish the flow first»); the schedule's check of runnable nodes reads the
  published version.
- The flow's answer (`FlowOut`) gains `published_version`, `published_at` and
  `has_unpublished_changes` (draft ≠ published); the versions' answer gains `published_at`,
  `published_by_name`, `publish_message`.
- The «in use» checks (Bayesian models, saved scripts, environments, storage keys) read both
  definitions.

## The interface

- The editor's top bar: beside Save, **Publish** (EDIT), which opens a small window with the
  message; a state beside the name: «Published (v12)», «Changes not published», «Never
  published». A help mark explains draft and published version.
- The flows' list and Explore: «Never published» / «Changes not published» marks; «Run now» and
  «Schedule» of a flow never published are disabled with the reason.
- The versions list: a mark on the published versions, with message and author.

## Testing

Go: publication (version marked, flows updated, idempotent, rights, the schedule guard), the
orchestrator running the published version while the draft differs, a flow never published
refused by run-now, schedule, flow groups and Run-flow nodes, the «in use» checks on the
published version, the backfill (migration test). Interface: the button, the window, the marks,
five languages. Live on kind, Chrome and Firefox.

## Boundaries

No push. No change to what the editor's own Run does.
