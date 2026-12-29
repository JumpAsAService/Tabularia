<!-- {% raw %} GitHub Pages: no Liquid in this page -->
# Flows: low-code data preparation

A flow is a data pipeline drawn on a canvas: sources on the left, transformations in the
middle, outputs on the right, each step a node you configure in a form instead of
writing code. Every node shows the data it produces as soon as you click it, computed on
the whole table by the engine the flow runs on. A saved flow keeps its versions, runs by
hand or on a schedule, and publishes its result as a datasource, a database table, a file
or an email.

![Building a flow in the editor: a source, a filter, a group by and a sort, each previewed as it is added](../media/guide/flows/build-a-flow.gif)

*A flow built on the sample `orders`: the source, a Filter on `stato`, a Group by on `canale` with a count, a Sort. Each node shows its rows as soon as it is set.*

## At a glance

| | |
|---|---|
| Where | **Explore** → a folder → **New** → **New flow**, or the **Flows** tab → **New flow**. Both ask for the **Execution engine** first. |
| What a flow holds | Source nodes, transformations (19 operations plus the **Foreach loop**), 21 statistical tests, statistical models, Script and Container nodes, Output nodes, notes |
| What you see | The selected node's first 100 rows as a table, or a chart computed on all its rows |
| Engines | Polars, DuckDB, chDB, ClickHouse (external), BigQuery: one for the editor, optionally another for production ([Engines](engines.md)) |
| Permissions | VIEW to open, EDIT to save, RUN to run; publishing and connections need more ([Permissions](#permissions)) |

## The editor

The editor has five areas:

- **The palette**, on the left, with a search box. Its groups are **Sources**,
  **Transforms**, **Statistics** (the hypothesis tests, a group you open when you need it),
  **Models** (the statistical models and Predict, for the groups an administrator enabled),
  **Control** (the **Foreach loop**, **Script** and **Container**),
  **Output** and **Notes**. Drag an item onto the canvas to create the node: a
  transformation dropped on a node becomes its next step, dropped on a connection it
  goes into that connection (both light up under it), dropped on the empty canvas it
  stays a free node.
- **The canvas**, where you connect nodes by dragging from the handle on a node's right
  to the handle on the next one's left. A connection is removed with a click on it or
  from the keyboard. **Arrange the flow** lays the nodes out, **Undo (Ctrl+Z)** and
  **Redo (Ctrl+Shift+Z)** step through your changes, and a minimap helps on large flows.
  A right-click on a node (which it selects) opens a ring of transformations around the
  pointer: a choice adds the step beside that node. When the node already feeds another,
  the step goes **between the two** and the rest of the chain moves on; hold **Shift**
  while choosing to start a new branch instead (a node that already forks always gets
  one more branch). A right-click on the empty canvas puts the step where you clicked.
  From the keyboard, `m` (or Shift+F10, or the Menu key) opens the ring beside the selected node.
  **Customize**, in the ring's centre, picks up to eight transformations and their
  order, saved for your account. A flow too long to read whole opens on its outputs; the
  fit button shows all of it.
- **The keyboard**: the keyboard button in the canvas' top right corner (or **?**) lists
  every key, the editor's and the ones of [every page](../concepts.md#the-keyboard-on-every-page)
  (`g` then a letter to leave for a section, `,` and `.` for Table and Chart). Tab moves between the nodes and Enter selects the one in focus; **Alt+←**
  and **Alt+→** go to the step before and after, **Alt+↑** and **Alt+↓** to the branch
  above and below; **Shift+arrows** move the selected node; **Ctrl+Enter** (⌘ on a Mac)
  runs the flow, **Esc** stops a preview being computed, **Ctrl+C/X/V/D** copy, cut,
  paste and duplicate nodes, **Del** or **Backspace** removes them. On a Mac the list
  writes them as ⌘, ⌥, ⇧, ⌫ and ↩.
- **The panel**, on the right, with the selected node's settings. Column pickers list the
  columns that reach the node, so a filter or a group-by is chosen, not typed. When an
  AI model is configured, a second tab, **Assistant**, builds the flow with you
  ([AI in Tabularia](../integrations/ai.md)).
- **The data view**, at the bottom, with a **Table** tab and a **Chart** tab for the
  selected node ([Preview and analysis](preview-and-analysis.md)).
- **The toolbar**: the flow's name and folder, **Save** (Ctrl+S, with an **Unsaved**
  marker while there are changes), **Upload file**, **Source**, **Operation** (the same
  ring, beside the selected node or the flow's last one) and **Run**.

Nodes that need a second input, **Join** and **Union (append rows)**, have two handles
on their left: the top one takes the previous step (the left table), the bottom one the
branch to join or append (the right table). The right branch can be transformed before
it arrives, like any chain.

![The flow editor with the sample flow Margin by Category and Month: the palette on the left, five chains joined on the canvas, the Join node's settings on the right and its rows below](../media/guide/flows/flow-editor-margin.png)

*The sample flow «Margin by Category and Month» in the editor: the palette, the canvas with five source chains, the selected Join's settings in the panel and its first rows in the data view.*

## The node catalogue

Every transformation below (the statistical tests included) is part of the flow's declarative definition and runs on
every engine, with the exceptions listed in [Engine differences](../engines/engine-differences.md).

### Sources and outputs

| Node | What it does |
|---|---|
| **Source** | Reads a datasource of the catalogue (an uploaded file, a database table or query, an SFTP or S3 folder, a SharePoint file, an HTTP API call: see [Sources](../sources/README.md)), or a file uploaded from the toolbar. It can carry **Upstream filters**, AND-ed conditions applied right after the read in development and in production, and a **Development sample** (**first N rows** or **random %**) that only previews and editor runs use. |
| **Output (datasource / database)** | Writes the result of the chain. **Destination**: **Tabularia Datasource**, **Database table** (append or replace, optional post-insert SQL), **File on S3 / object storage**, **SFTP server (file)** or **Email with attachment**. See [Destinations](../connections/destinations.md). |
| **Note** | An annotation on the canvas. It is not part of the flow and never runs. |

### Columns

| Node | What it does |
|---|---|
| **Select columns** | Keeps the listed columns, in that order. |
| **Reorder columns** | Puts the listed columns first, in the order you drag them; the others follow. |
| **Drop columns** | Removes the listed columns. |
| **Rename** | Renames columns. |
| **Change type** | Converts columns to integer, decimal, text, boolean, date or datetime. A value that cannot be converted becomes null, never an error; a number converted to an integer is truncated. |
| **Computed column** | Adds or overwrites columns from SQL expressions in the engine's dialect (`quantita * prezzo_unitario`, `CASE WHEN … END`, window functions with `OVER`). The columns are computed in order, so one can use the previous ones. |
| **Execute SQL** | A whole `SELECT` over the node's input, named `self` (or `input`). It may read its input and nothing else: any other table, table function or file is refused before it runs. Its preview starts only when you press **Preview**. |

### Rows

| Node | What it does |
|---|---|
| **Filter** | Keeps the rows that match one condition: equals, not equal to, greater/less (or equal) than, is one of, is not one of, between, contains, starts with, ends with, is null, is not null. Dates get a calendar; **is one of** offers the column's distinct values. |
| **Sort** | Sorts on one or more columns, each ascending or descending; nulls always go last. |
| **Limit rows** | Keeps the first N rows. |
| **Unique rows** | Removes duplicates, on all columns or on the ones you list, keeping one row per group. Put a **Sort** before it when it matters which one. |
| **Sample rows** | Keeps a fraction of the rows, chosen by a hash of their content: the same rows at every preview. |
| **Fill nulls** | Replaces nulls with a value, column by column. |
| **Drop nulls** | Removes the rows with a null in any column, or in the ones you list. |

### Combining and reshaping

| Node | What it does |
|---|---|
| **Group by** | Groups on columns and computes aggregations: sum, average, minimum, maximum, count, median, std deviation, variance, first, last, distinct count. Nulls are ignored, as in SQL. |
| **Join** | Joins the right branch: inner, left, right, full, semi, anti or cross. Keys with the same name on both sides become one column; a non-key column present on both sides gets the `_right` suffix. A cross join that would exceed `ENGINE_MAX_CROSS_JOIN_ROWS` (50 million by default) is refused. |
| **Union (append rows)** | Appends the right branch's rows: **align by name** (missing columns become null) or **require identical schemas**. Chain several unions to append more sources. |
| **Pivot (rows→columns)** | Turns the values of a column into columns, aggregated with one function. Column names are the values as text; at most 500 new columns. **Row keys** or **Columns from the values of** may be left empty, not both: with row keys only, one row per key and one column `values` with the aggregate; with columns only, one row whose first column `values` names the measure (`sum(amount)`), then one column per value. A row key named `values` is refused. |
| **Unpivot (columns→rows)** | Turns columns into a label column and a value column. |

### Statistics

Twenty-one hypothesis tests, one node each, in the palette's **Statistics** group, in six
families: means, variances, proportions and categories, correlation, ranks, distributions.
Drop one after any step, choose its columns and options, and the step outputs a table of
results (statistic, degrees of freedom, p-value, confidence interval, effect size, the
numbers of each group, the comparisons between pairs) that the next nodes read like any
other data. A **Report** tab beside **Table** and **Chart** shows the test as pages, with
its charts and every number needed to redo it by hand, downloadable as PDF or Excel. Like
every transformation, a test runs on every engine and gives the same numbers on all of
them, on the rows that reach it.

| Family | Nodes |
|---|---|
| **Means** | **One-sample t test**, **Two-sample t test** (Welch or Student), **Paired t test**, **One-way ANOVA** (classic or Welch, with Tukey's HSD, Games–Howell or a t test per pair) |
| **Variances** | **F test of two variances**, **Levene's test** |
| **Proportions and categories** | **Test of one proportion**, **Test of two proportions**, **Chi-square test of independence** (with post-hoc on the cells or the pairs), **Chi-square goodness-of-fit test**, **Fisher's exact test** (2 × 2, or r × c with the Freeman–Halton test), **McNemar's test** (Bowker's on larger tables), **Cochran–Mantel–Haenszel test**, **G test of independence** |
| **Correlation** | **Pearson's correlation**, **Spearman's rank correlation** |
| **Ranks** | **Mann–Whitney U test**, **Wilcoxon signed-rank test**, **Kruskal–Wallis test** (with Dunn's comparisons) |
| **Distributions** | **Two-sample Kolmogorov–Smirnov test**, **Test of normality** |

Every test, its options, its output and its report are in [Statistics](statistics.md). A
flow with a statistics node cannot be exported to dbt.

### Models

Sixteen statistical models, in the palette's **Models** group, under one subtitle for each group an
administrator enabled and you may use: **Regression** (**Linear regression**, **Logistic
regression**, both with ridge, lasso or elastic-net penalties), **Survival** (**Kaplan–Meier**,
**Cox proportional hazards**, and **Parametric survival**, which describes the time to an event with a Weibull or
another distribution and predicts how long), **Time series** (**ARIMA**, also dropped as AR, MA,
ARMA, ARIMA, SARIMA or SARIMAX with the orders set; **Decomposition**, which splits a series into trend, seasons and
remainder; **Volatility (GARCH)**; and **Risk simulation**, the value at risk and the expected shortfall of a series),
**Boosting** (**XGBoost** and **CatBoost**,
for a number, a yes-or-no or a class, with the importance of each predictor), **Customer
lifetime** (**Customer lifetime value** and **BG/BB**, which read one row per customer and give the
purchases to expect, the probability that the customer is still active and the discounted value),
**Experiments** (**A/B test** and **A/B test planning**) and **Pre-trained forecasting**
(**Forecast (Timestral)**).
**Predict** applies a model registered in MLflow to the rows
that reach it. A model is a step node like **Script**: it is not an operation of the engine
but a Job on Kubernetes, with one input and one output. Choose its columns and options in the
panel, press **Run** to fit it on the development sample, and read its **Table** and its
**Report**, whose first page holds the checks of the model's assumptions; a run of the flow
fits it on every row and can record it in MLflow. A model whose group is not enabled, or on
Docker Compose, is greyed out with the reason and does not run. Everything is in
[Statistical models](models.md). A flow whose output reads a model cannot be exported to dbt.

### Control

| Node | What it does |
|---|---|
| **Foreach loop** | Runs the operations placed inside it once per row of a driver table (or per item of a static list), with `{{column}}` placeholders in their parameters, and appends the results. At most 1,000 iterations per loop and 100,000 in all. Not available on chDB, ClickHouse and BigQuery. |
| **Script** | Runs Python or R code as a Kubernetes Job in an environment an administrator defines ([Python and R](../scripting.md)). |
| **Container** | Runs an image from a registry an administrator grants ([Docker images in flows](../container-node.md)). |

Script and Container need Kubernetes: on a Docker Compose installation they appear
greyed out with the reason. Flows saved before flow groups existed may still hold
**Refresh datasource** and **Run flow** nodes: they keep running, but are no longer
offered; ordering refreshes and flows is the job of a [flow group](flow-groups.md).

## How it works

### The definition is declarative

A flow is stored as JSON: the nodes and the edges of the canvas. To preview a node or
run an output, the chain that leads to it is turned into a **list of typed operations**,
each a `type` and its `params`; the right branch of a join becomes a sub-flow (a source
plus its own operations). Nothing in that list is code to evaluate: each engine
translates the same operations into its own plan, which is why a flow designed on one
engine can run on another. The same list is what the API accepts on
`POST /tasks/preview`, and what the [dbt export](../dbt-export.md) turns into models.

### Previews, cache and runs

Clicking a node previews it: the chain up to that node runs on the whole input (or on
the development sample, if the source has one) and the first 100 rows come back with
the schema. The node then shows the rows and columns of that preview («100+ rows» when
there are more). Repeated previews reuse a
per-step cache, and clicking quickly through the nodes cancels the previews you left
behind: see [Preview and analysis](preview-and-analysis.md).

**Run** works on the whole data:

- with Output nodes, it starts **one run per output**, each recorded in the run history
  with its engine, its rows and its outcome (the flow must be saved first);
- without Output nodes, it opens **Run flow**, where **Publish the output as a
  datasource** names a datasource and a folder for the result of the last node.

Scheduled runs and **Run in production** (the run button on the flow's card in the
**Flows** tab, «Run now with the production engine») use the flow's production engine,
never the development sample. See [Scheduling](scheduling.md).

A flow whose runs need more memory than there is can be set to **Save memory**, in the
flow's options in the editor. It is part of the flow's definition, so it follows its
versions, exports and copies, and it changes runs only: see
[Save memory](engines.md#save-memory).

### Draft and published version

A flow has a **draft** and a **published version**. **Save** changes the draft; **Publish**, in
the editor's top bar, makes the draft the version that everything else runs: the flow's
schedule, the flow groups, **Run now** in the flows' list and a flow run by another flow. The
editor's own **Run** and its previews run the draft, so you can try a change before anyone
depends on it.

- Beside the flow's name the editor says where it stands: **Published · v12**, **Changes not
  published** or **Never published**. The flows' list and Explore mark the last two.
- Publishing asks for an optional message, saves the draft first if it has unsaved changes, and
  records who published which version and why: the versions list marks the version that runs
  and every version that was published.
- Whoever may edit the flow may publish it.
- A flow never published (a new, duplicated or imported one) cannot be scheduled nor run from the
  list until it is published; a flow group or another flow that runs it stops with «the flow …
  has never been published».
- An object the published version uses (a Bayesian model, a saved script, a scripting
  environment, an uploaded file) is in use even when the draft no longer uses it.
- When someone else publishes a version that reads or writes more than the one before, the
  schedule set by another person is turned off, as an edit did before.

At the upgrade to the version that brought it, every flow's current definition became its
published version: what runs did not change.

### Tests of a flow

A flow can carry **tests**: a few rows standing in for its sources, and what the result of one of
its nodes must be on them. They run in a few seconds, on the draft, from the editor's **Tests**
panel, and **before every publication**.

- **Making a test**: give it a name, choose the node it checks (usually an Output), and the
  editor takes the first rows of each source (up to 200 a source) as its test rows, with the
  source's column types, lists and structs included. The sources'
  filters still apply to them; the editor's development sample does not. Then add its
  expectations, or take the node's current result as the **expected result**.
- **Expectations**: the number of rows (equal, at least, at most); a column never empty; columns
  unique together; a column's accepted values; a column's range (at least, at most; numbers, and
  dates as their ISO text). The **expected result** must be the same rows, in any order.
- **When a test fails**, the publication is refused and the window says which test and which
  expectation failed. An **administrator** may publish all the same, writing why: the reason is
  kept on the version and in the audit.
- Whoever may edit the flow makes, changes and deletes its tests; whoever may open it runs them.
  The tests go to the trash with their flow and come back with it.

### Versions, copies and names

Every save that changes the canvas records a version, with who saved it. In the
**Flows** tab, a flow's card lists its **Versions**; **Promote** makes an old one the
draft again, recorded as a new version («promoted from vN»); publish it to make it run. The latest
`ORCHESTRATOR__VERSIONS_KEPT` versions are kept per flow (50 by default); the current
one always stays.

In **Explore**, **Rename** and **Duplicate** act on a flow like on any object. A
duplicate is created in the same folder as «name (1)», without the schedule; its Output
nodes still write where the original writes, so give them a new name and path before
running it.

### Export and import a flow

A flow can be **downloaded as a JSON file** and **imported** into a folder, on the same
installation or on another one: to move it from a test installation to the production one, to
keep a copy, or to send it to a colleague.

- **Export**: in **Flows**, the **Export** button offers **Flow (JSON)**; in **Explore**, a
  flow's row menu has **Export as JSON**. The file `<name>.tabularia-flow.json` holds the flow's
  name, description, engines and every node's settings, and names each object the flow uses (a
  datasource, a connection, a folder, a saved script, a scripting environment, a registry, a
  Bayesian model and its version, another flow) by its kind, its name and its folder. It holds
  **no secret**: a connection travels by name and type only. It does not hold the flow's
  schedule, its notifications, its versions or its runs, nor the data of an uploaded file.
- **Import**: in **Explore**, a folder's **New** menu has **Import a flow…**. After you pick the
  file, a window shows what each object of the flow was matched to in this installation: the
  same object when the file comes from here, otherwise the object of the same name in a folder
  of the same path, or the only one of that name. A missing one you match by hand to an object
  you may use, or leave **to fix**. When the folder holds a flow of the same name you choose a
  **new flow** («name (2)») or a **new version** of that flow. A new flow whose engine is not
  offered here takes another one, and the window says which: a ClickHouse server that is missing is
  replaced by the default one where it is allowed, any other engine by the installation's default;
  a production engine that has no replacement is left out, so production runs on the flow's own.
  Nothing is written before you confirm.
- **To fix**: a node whose object was left to fix, or that read an uploaded file, opens in the
  editor with a warning saying what it misses («Upload the file prices.xlsx again», «the
  datasource orders is not in this installation: choose one»); choosing the object in its panel
  removes it. The flow runs once nothing is left to fix.

The file's keys are written in a fixed order, so two exports of the same flow are the same file
and a comparison shows only what changed.

### Flows in Git

When an administrator has connected the installation to a Git repository, every publication
becomes a commit of the flow's file (the same file as the export) in that repository, with the
publication's message and the person who published as its author. Moving a flow to the trash
removes its file; renaming it moves the file at its next publication. Git is optional and off
until it is configured: see [Flows in Git](../integrations/git.md).

An installation may instead **follow a branch** of that repository (production following `main`,
where development's publications arrive through merge requests): the flows on the branch are
published there by themselves, and the editor opens them **read-only**, with a band saying they
come from Git. Their schedule, «Run now», Duplicate and Export work as for any flow; saving,
publishing, renaming, moving and deleting them is refused, since only a commit on the branch
changes them. Their versions say the commit they came from. See
[Following a branch](../integrations/git.md#following-a-branch).

### Someone else has it open

When another person has the same flow open, the editor says so above the canvas:
«Also open by …, the last one to save overwrites the other». There is no merge: agree
who saves.

## Example: revenue by region and channel, on the sample data

The sample databases of the Compose stack (a pasta and bakery company: orders on Postgres,
customers on ClickHouse) are imported into **Sample / Private tables**. This flow
computes the net revenue of fulfilled orders by region and sales channel, joining the
order system with the CRM. An administrator grants you EDIT on the folder you work in
and VIEW on **Sample** first: the sample folder starts with no permissions.

1. **New flow**, engine **Polars**. Drag a **Source** and choose `order_rows`
   (one row per order line: `ordine_id`, `prodotto_id`, `quantita`, `prezzo_unitario`,
   `sconto_pct`). Its preview shows the first 100 rows.
2. **Change type**: `quantita`, `prezzo_unitario` and `sconto_pct` to *decimal* (the
   quantities and prices are stored as text).
3. **Computed column**: name `ricavo_netto`, expression
   `quantita * prezzo_unitario * (1 - sconto_pct / 100)`.
4. A second **Source**, `orders`, then **Select columns** `id`, `cliente_id`, `canale`,
   `stato`, then **Rename** `id` → `ordine_id`.
5. **Join**: the computed column into the top handle, the renamed orders into the bottom
   one; type *inner*, key `ordine_id` on both sides.
6. **Filter**: `stato` *equals* `evaso` (fulfilled).
7. A third **Source**, `customers` (from the CRM), then **Select columns** `id`,
   `regione`, then **Rename** `id` → `cliente_id`, into a second **Join** on
   `cliente_id`.
8. **Group by** `regione`, `canale`: *sum* of `ricavo_netto` as `ricavo`, *distinct
   count* of `ordine_id` as `ordini`.
9. **Sort** on `ricavo`, descending.
10. **Output**, destination **Tabularia Datasource**, name `Revenue by Region and
    Channel`, a folder you can edit. **Save**, then **Run**.

Each step can be checked as you go: click the Join to see the order lines with their
order attached, the Group by to see one row per region and channel. The run publishes the datasource; the
[Viewer](preview-and-analysis.md#the-viewer) and the other flows read it from then on.

![Clicking the nodes of the sample flow one after another: the table under the canvas changes to each step's result](../media/guide/flows/preview-any-step.gif)

*Click a node, see its data: the raw order lines, the computed `ricavo_netto`, the join with the orders, then the margin per category and month.*

The **Sample / Flows** folder holds the complete version of this analysis, «Margin by
Category and Month»: five sources, six joins, an **Execute SQL** step that picks the
list price and the production cost in force on the day of each order, and the margin
per category.

### What the engine receives

The chain up to the Group by of step 8, as the editor sends it to `POST /tasks/preview`
(the storage keys are examples, and the preview slot is left out):

```json
{
  "bucket": "data-prep",
  "input_key": "datasets/5/20261027T050000Z-3f9a1c2e.parquet",
  "engine": "polars",
  "limit": 100,
  "operations": [
    {"type": "cast", "params": {"columns": {"quantita": "float", "prezzo_unitario": "float", "sconto_pct": "float"}}},
    {"type": "compute", "params": {"columns": [{"name": "ricavo_netto", "expr": "quantita * prezzo_unitario * (1 - sconto_pct / 100)"}]}},
    {"type": "join", "params": {"how": "inner", "on": ["ordine_id"], "right": {
      "source": {"bucket": "data-prep", "key": "datasets/4/20261027T050000Z-8b1d0e77.parquet"},
      "operations": [
        {"type": "select", "params": {"columns": ["id", "cliente_id", "canale", "stato"]}},
        {"type": "rename", "params": {"mapping": {"id": "ordine_id"}}}
      ]}}},
    {"type": "filter", "params": {"column": "stato", "operator": "eq", "value": "evaso"}},
    {"type": "join", "params": {"how": "inner", "on": ["cliente_id"], "right": {
      "source": {"bucket": "data-prep", "key": "datasets/7/20261027T050000Z-c42f9a10.parquet"},
      "operations": [
        {"type": "select", "params": {"columns": ["id", "regione"]}},
        {"type": "rename", "params": {"mapping": {"id": "cliente_id"}}}
      ]}}},
    {"type": "group_by", "params": {"by": ["regione", "canale"], "aggregations": [
      {"column": "ricavo_netto", "func": "sum", "alias": "ricavo"},
      {"column": "ordine_id", "func": "n_unique", "alias": "ordini"}]}}
  ]
}
```

The gateway checks that you may read every storage key in the request before the
engine sees it.

## Permissions

Permissions are those of the flow's folder ([Permissions](../governance/permissions.md)):

| To | You need |
|---|---|
| Open a flow, see its versions | **VIEW** on its folder, and read access to the datasources its previews read |
| Create, save, rename, duplicate, move, delete, promote a version | **EDIT** on its folder (and on the destination folder, to move it) |
| Run it, by hand or in production | **RUN** on its folder |
| Publish a datasource | **EDIT** on the destination folder |
| Write to a database, S3, SFTP, or send an email | **CONNECT** on the connection's folder |
| Open a flow with a Script or Container node | The node's environment or registry granted to you by an administrator; otherwise the flow is listed greyed out and does not open |

An observer account sees the editor read-only: it can preview and add transformations to
explore, but not save, run, or add sources and outputs. Every save, run, promotion and
deletion is in the audit log.

## Limits and good to know

- The editor shows 100 rows per node; downloads (**Download this node's data**, CSV or
  Excel) and runs read everything.
- A development sample never reaches production: scheduled runs and **Run in
  production** read the whole table. Sample the big table only: joining two sampled
  sources loses most matches.
- A step's result is cached only up to `CACHE__MAX_STEP_ROWS` rows (1 million by
  default); larger steps are recomputed at every preview, and the node says so.
- Previews wait at most `PREVIEW_TIMEOUT_SECONDS` (120 by default).
- **Execute SQL** and **Computed column** use the engine's SQL dialect: an expression
  written for one engine may fail, or round differently, on another. See
  [Engine differences](../engines/engine-differences.md).
- Two people saving the same flow: the last save wins.

## Related

- [Preview and analysis](preview-and-analysis.md): the data view, the Viewer, saved views
- [Engines](engines.md): where a flow runs, development and production engines
- [Scheduling](scheduling.md) and [Flow groups](flow-groups.md): running flows unattended and in order
- [Dynamic dates](../placeholders.md): file and table names that change with the date
- [Export to dbt](../dbt-export.md): a flow as a dbt project
<!-- {% endraw %} -->
