# Spec: export and import a flow as a JSON file (`flow-export-import`)

Status: **approved by the owner on 2026-12-07.** No migration. The first step towards flows in
Git (the «steps» the owner chose on 2026-12-07: draft and published version, tests of a flow,
Tabularia writing to Git, an installation following a branch): the file defined here is the one
those steps will write and read.

## Objective

A person can **download a flow as a JSON file** and **import such a file** into a folder, on the
same installation or on another one. The file is readable, carries no secret, and names every
object the flow uses in a way that another installation can recognise.

Who uses it: whoever moves a flow between a test and a production installation, keeps a copy of
it, sends it to a colleague, or (later) keeps it in Git.

Success: a flow exported from one installation and imported into another that holds objects of
the same names opens in the editor and runs, with no hand editing; where an object is missing,
the import says which one before anything is written, and lets the person pick a replacement or
leave it to fix in the editor.

## Decisions

| Topic | Decision |
|---|---|
| What travels | The flow's name, description, engines and definition (nodes, edges, every node's settings). **Not**: its schedule, its notification settings, its versions, its runs, the data of uploaded files, any secret |
| References | Every id of another object the definition holds is listed in the file with a **portable label**: its kind, its id there, its name, its folder path, and what helps recognise it (a connection's type, a Bayesian model's pinned version). The kinds are those of `flowaccess.referenceKinds` (`reach.go`): datasource, flow, connection (also `mirrorConnectionId`), folder, scripting environment, container registry, saved script; plus the Bayesian model (`bayesModelId`, `bayesModelVersion`) and the uploaded file |
| A reference not found | **A matching window** before the import (the owner): every reference with what it was matched to; a missing one is matched by hand to an existing object of its kind, or left **to fix** (the node opens in the editor saying what it misses) |
| Uploaded files | **They do not travel** (the owner): the file names the uploaded file; on import the node asks for the file again. The JSON stays small and readable |
| The name is taken | **The person chooses** (the owner): a **new flow** («name (2)», as Duplicate names it) or a **new version of the existing flow** of that name in that folder (its definition replaced, recorded as a version «imported from file», as an edit is) |
| Secrets | None in the file: connections by name and type only. Recipients, subjects, table names and post-SQL are settings of the flow and travel |
| Format | `{"format": "tabularia.flow", "format_version": 1, …}`. An import refuses a `format_version` it does not know, with a sentence; a later Tabularia reads every earlier version |
| Size | At most 5 MB of file, as a flow's definition is today in practice far below |
| Where the code goes | The Go gateway (new functions in Go only); the interface; no engine change |

## The file

```json
{
  "format": "tabularia.flow",
  "format_version": 1,
  "exported_from": {"app_version": "1.5.3", "installation": "<installation id>"},
  "flow": {
    "name": "Margin by category",
    "description": "",
    "engine": "duckdb",
    "production_engine": null,
    "definition": {"nodes": [ … ], "edges": [ … ]}
  },
  "references": [
    {"ref": "datasource:12", "kind": "datasource", "id": 12, "name": "orders",
     "folder": ["Sample", "Private tables"]},
    {"ref": "connection:4", "kind": "connection", "id": 4, "name": "Warehouse",
     "folder": ["Sample"], "type": "postgresql"},
    {"ref": "bayes_model:3", "kind": "bayes_model", "id": 3, "name": "Churn",
     "folder": ["Models"], "version": 7},
    {"ref": "upload:n4", "kind": "upload", "node": "n4", "filename": "prices.xlsx"}
  ]
}
```

- The definition keeps its ids as they are: `references` says what each one is. Every id of the
  definition is in `references` once per object (two nodes reading the same datasource share
  one reference).
- The datasource snapshots in source nodes (`bucket`, `parquetKey`, `rows`, `columns`) are
  written as they are; the import never keeps them (below).
- `exported_from.installation` is the installation's id (the same one Git's `.tabularia-writer`
  marker holds). It names nothing secret. Together with `flow_id` it identifies a flow across
  installations.
- The keys are written sorted and indented, and the file holds no time of export, so that two
  exports of the same flow are the same file and a diff shows only what changed (what Git will
  need). Numbers are written as the definition has them (a `1.0` stays `1.0`).

## Export

`GET /flows/{flow_id}/export` → the file, as an attachment named after the flow
(`<name>.tabularia-flow.json`). VIEW on the flow's folder. Each reference is labelled from the
catalog as the exporting person sees it; an object they cannot see is still listed by id and
kind with no name (it cannot be matched elsewhere but by hand). The audit records
`flow.export`.

## Import

Two calls, so that nothing is written before the person has seen the matching.

1. **The plan**: `POST /projects/{project_id}/flows/import/plan` with the file. EDIT on the
   folder. The answer:
   - the flow's name, and whether a flow of that name is in the folder (its id): the window
     then offers «new flow» or «new version of it»;
   - for each reference, the object it was **matched** to, how (below), and the **candidates**:
     the objects of that kind the person may use (for a connection, of the same type);
   - what the file cannot bring: the uploaded files, by node and file name;
   - a refusal with a sentence when the file is not a flow's, is of a later format, or too large.
2. **The import**: `POST /projects/{project_id}/flows/import` with the file, the chosen
   matching (`{ref: id | null}`, null = to fix), and `mode` (`new`, or `version` with the
   flow's id). The gateway rewrites the definition (below), then writes it through the checks a
   save has today (`authorizeDefinitionKeys`, `checkSave`, the Bayesian pins): a new flow
   (`createFlow`'s path, version note «imported from <file name>») or a new version of the
   chosen one (`updateFlow`'s path, the same note; its name and engines stay as they are). The
   audit records `flow.import` with the file's name and the matching.

**How a reference is matched**, in this order, among the objects the person may use:

1. the same id, when that object has the same kind and the same name **and the file comes from
   this installation** (`exported_from.installation` is this installation's id; the installation
   id is the one of the Git marker: `git.writerId`, else a print of the first Fernet key). A
   file from another installation, or without that field, is never matched by id;
2. the same name in a folder of the same path;
3. the same name, when only one object of that kind has it (connections: of the same type);
4. otherwise not matched: the window asks.

Environments and registries have names unique in an installation and no folder: the name is
enough. A Bayesian model is matched as above, then its pinned version must exist there; when it
does not, the reference is not matched (the window says which version is missing).

**How the definition is rewritten**, per node:

- a matched reference: the id becomes the matched object's; the names kept beside it for
  display (`dsName`, `flowName`, `environmentName`, `registryName`, `scriptName`) take the
  matched object's names;
- a source node of a matched datasource: its snapshot (`bucket`, `parquetKey`, `rows`, `columns`)
  is taken from that datasource as it is now, never from the file;
- a reference left **to fix**: the id is set to null, and the node gets
  `importMissing = {kind, name, folder}`, which the node and its panel show as «To fix: the
  datasource «orders» (Sample › Private tables) is not in this installation: choose one»;
  choosing an object in the panel removes it;
- an uploaded file: its storage keys and upload id are removed (they name another
  installation's objects), its file name kept, and `importMissing = {kind: "upload", filename}`
  asks for the file again;
- every other storage key left in the definition (`datasets/`, `out/`, `raw/`, `cache/`) is
  removed: a key of another installation would be refused by the save's checks, and on the same
  installation the matched objects give them again.

A flow with references to fix is saved and opens in the editor; it runs only once they are
fixed (a source with no datasource and no file stops the run as it does today).

## Interface

- **Export**: in **Flows**, the Export window gets a third choice, «Flow (JSON)», beside dbt and
  OpenLineage; in **Explore**, a flow's row menu gets «Export as JSON».
- **Import**: in **Explore**, the «New» menu of a folder gets «Import a flow…» (beside «New
  flow»), and so does the empty folder's call to action. It opens a file picker, then the
  **matching window**:
  - the flow's name; when it is taken, the choice «New flow «name (2)»» / «New version of
    «name»» (the first by default);
  - a table of the references: kind (icon), name and folder from the file, and «found: …» or a
    picker of the candidates with «leave to fix» among them;
  - the uploaded files the flow will ask for again;
  - «Import», then the editor opens on the flow.
- **The editor**: a node with `importMissing` shows the warning in its card and in its panel,
  until an object is chosen there (the flows' list does not read definitions, so it shows no
  mark).

## Testing

- Go: the export of a flow with one reference of each kind (labels, sorted keys, no secret, the
  snapshots as they are); the plan's matching in each of the four ways and the Bayesian version;
  the rewrite (ids, display names, snapshots from the matched datasource, storage keys removed,
  `importMissing`); new flow and new version; the refusals (format, size, permissions); a
  round trip on the same installation gives a flow whose definition equals the original but for
  the snapshots refreshed.
- Interface: the export choices, the matching window (found, chosen, to fix), the node's
  warning, five languages.
- Live on kind, Chrome and Firefox: export a sample flow, import it in another folder, import it
  as a new version, import a flow whose datasource is missing.

## Boundaries

- Always: no secret in the file; the save's checks unchanged; tests; Chrome and Firefox.
- Ask first: a migration, CI changes, the push.
- Never: importing a flow's schedule or notifications; writing anything before the person has
  confirmed the matching.

## Open questions

None besides the approval of this spec.
