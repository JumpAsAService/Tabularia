# Spec: semantic models in Explore, reports and dashboards

Status: approved by the owner; implemented in 1.5.4 as a preview, switched off by default. Done: 1–10, 11 (gateway). Pending: 11 (interface), 12, 13. Written 2026-12-15 on the model of `docs/specs/semantic-models.md` (read first:
«Row rules», «Asking a question», «Asking (piece 4a)», «Materializing», «Aggregates», «Roles and many-to-many»),
`docs/specs/semantic-measures-context.md`, `docs/specs/reports.md` and `docs/specs/dashboards.md`. It is the «consumers» spec those
documents announce. The five decisions of the owner below are binding; everything else is a recommendation to approve.

## Objective

A semantic model is built once and asked in its own terms. Today the only person who can ask it is whoever opens its page. This spec
lets the **objects people actually read** use it:

- a **dashboard tile** and a **report element** get their numbers from a model: «Revenue and Margin % by Region and Year», with no
  join and no GROUP BY, the same figure for everyone of the same rights, and each person's own rows where the model has row rules;
- **Explore** shows a model for what it is (its measures and attributes, how fresh it is, who reads it) and opens it on a question
  rather than on a diagram;
- a **scheduled send** (a report or a dashboard attached to a Pushmail cell, a share link) never shows someone rows they would not
  see themselves.

Nothing new is invented for the person who builds: a dashboard and a report keep their datasets, parameters, expressions, clicks,
cache and render. A model is **one more kind of dataset**, whose rows are the answer to a question.

## Decisions

### The owner's (2026-12-15)

| # | Decision | Why |
|---|---|---|
| 1 | A dashboard tile or a report element **asks the model at its own grain**: measures + attributes + filters, the same question as `POST /semantic-models/{id}/query`. | A measure is right only at the grain it is asked at; a ratio or a distinct count taken from rows of another grain is wrong. The model is where the right number is made. |
| 2 | **DuckDB on top** of the model's answer may add a further level of aggregation or calculation, but **re-aggregates additive measures only**. A measure that is not additive is **never re-aggregated**: the model is asked again at the new grain. | The reports already compute totals, groups and matrices in DuckDB over their rows (`reports.md`, «Data in columns»); that stays, and stays correct. What a SUM cannot rebuild is asked of the model, not guessed. |
| 3 | **Row rules**: on a screen each person sees **their own** rows (the question leaves with the identity of whoever looks, also on a shared dashboard); **scheduled sends** (reports, dashboards, exports) read with the identity of **whoever scheduled** and are **refused** when a recipient would not see all those rows; a recipient with no account is a refusal when the model has rules. | A schedule must never be a way round a rule: the document holds the scheduler's rows, so every recipient must be entitled to them. |
| 4 | **Migrations** are allowed when needed, additive only. | See «Migration»: none is needed. |
| 5 | **Order of work**: this comes after the functions of the models (`semantic-measures-context.md`). | The consumers must be built on a model language that is settled. |

### Of this spec (to be approved)

| Question | Decision | Why |
|---|---|---|
| Shape of a model in a dashboard or a report | A **new kind of dataset**, `source.kind = "semantic_model"`, that **is a question** (model, attributes, measures, filters). Elements read it as they read any dataset. An element at another grain uses another dataset; the designer makes it for you. | Zero change to the elements, the expression language, the clicks, the cache and the render; an element's grain is visible and its cost is one question per distinct grain. |
| Which version | Always the model's **published** version, never the draft, no pin. | Everyone reads the same governed figures; a dashboard on a draft would show numbers nobody else can reproduce. |
| Whose rights read the data | **The reader's VIEW on the model**, then the model's own authority (`published_by`) over its tables, exactly as a question does. A reader of a dashboard with no VIEW on the model gets `no_access` in that tile and the others work, as for a dataset today. | One rule for every dataset: the reader's rights decide. Reading with the author's rights would hand the model to anyone who can see the dashboard. |
| What «additive» means | Defined once, exactly, by the engine («Additive measures»); the report language refuses an aggregate that would add a non-additive column, at save and again at run. | The refusal is the only protection against the classic mistake (an average of ratios, a sum of distinct counts). It must not depend on someone remembering. |
| Clicks and filters | A click or a dashboard filter on an attribute of a model dataset is **a filter of the model's question**, applied to every dataset of **the same model**; the answer is asked again, not filtered in DuckDB. | Right for every measure, including `PERCENT` and `TOTAL` (which depend on the filters), and it crosses datasets of the same model, which a row filter cannot. The cost is one new question per distinct filter, shared through the cache. |
| Cache | The key is **the compiled question**: chain, tables' data versions, the **resolved values of the asker's rules**, engine, cap. Never the asker. | Two people with the same effective rows share one query; two people with different rows never share. A new publication, a new run or a new data version changes the key, so nothing is ever purged by hand. |
| Rows | A model dataset has no `limit` of its own: it reads up to the cap and **more than the cap is an error in the tile**, never a cut total. | The dashboards' rule («a total is never computed on cut data») holds. A top N is the element's (`top`, a sort), not the dataset's. |

## What exists today (the ground this builds on)

- A report or a dashboard keeps **datasets** in its JSON definition, each `{name, source, fields, calculated}`, `source.kind` being
  `sql`, `datasource`, `view` or `sql_script` (`reports.md`, «The definition»). Dashboards use exactly a report's schema
  (`dashboards.md`, «How it reuses the reports»), checked by `internal/reports/review.go`.
- The **gateway resolves** each dataset **with the reader's rights** (`internal/reports/render.go` `plan`, `ResolveDatasets`;
  `internal/dashboards/numbers.go` `ResolveEach`, `PlanOf`) into what the engine reads: a catalog chain `{bucket, input_key,
  operations}` or `{connection, sql}`. A dataset the reader may not read is that tile's `no_access`, nothing else.
- The **engine** (`backend/app/reports/data.py`, `tiles.py`, `frames.py`, `sql.py`) reads the resolved dataset as an Arrow table
  and computes groups, totals, matrices and charts in DuckDB (`reports.md`, «Data in columns»); the dashboard's two-level cache
  (`tile_cache.py`) is keyed by the resolved source and **not by who asks**; the rights run first at every request.
- A model is asked by the gateway (`api/semantic_models_ask.go`: `smAsk.answer`) which resolves the tables with the publisher's
  authority, picks the wide table or the aggregates, builds the asker `{login, email, groups}` and sends `/semantic/query`;
  the engine (`app/semantic/service.py`) reads the permissions datasource of each row rule, builds the chain and runs it. Nothing is
  cached and the answer is `private, no-store`.
- A flow group's Pushmail cell takes `to` and `cc` addresses and attaches reports and dashboards; it checks them with the rights of
  **whoever scheduled the group** at the save and at every run (`api/jobs_pushmail.go` `pushmailErrors`; `schedule_authority`).
- A share link reads with the **creator's** rights, for a recipient who has no account (`share-links.md`).
- Explore opens a model on its designer page (`objectTarget`: `/semantic-models/{id}`); it has no preview of its own for any kind.

## The dataset from a model

### In the definition (`v: 1`, no new version)

```json
{"name": "revenue_by_region",
 "source": {
   "kind": "semantic_model",
   "model_id": 12,
   "attributes": ["Regione", "Data ordine.year"],
   "measures": ["Ricavi", "Margine %", "Clienti"],
   "filters": [
     {"attribute": "Regione", "op": "in", "value": "{region}"},
     {"attribute": "Data ordine.year", "op": "between", "value": [2024, 2026]}],
   "sort": [{"by": "Data ordine.year", "direction": "asc"}]},
 "fields": [
   {"name": "Regione", "type": "string", "model": {"role": "attribute"}},
   {"name": "Data ordine.year", "type": "int", "model": {"role": "attribute"}},
   {"name": "Ricavi", "type": "float", "model": {"role": "measure", "reagg": "sum"}},
   {"name": "Margine %", "type": "float", "model": {"role": "measure", "reagg": null}},
   {"name": "Clienti", "type": "int", "model": {"role": "measure", "reagg": null}}],
 "calculated": []}
```

- **`model_id`** a model of the installation. **`attributes`**, **`measures`**: names as the model writes them, **date levels** as
  `<attribute>.<level>` with the stable internal keys (`year`, `quarter`, `month`, `day`, `week`), as in a question. At least one of
  the two; at most 200 names of 300 characters, as the route. No `columns` (a matrix is the element's), no `limit`, no `version`
  (always the published one).
- **`filters`** are the question's: `attribute`, `op` (`=`, `!=`, `in`, `not_in`, `<`, `<=`, `>`, `>=`, `between`, `is_null`,
  `not_null`) and `value`. A value is a literal, a placeholder of Tabularia's language (`{today-30}`) or a **parameter** `{region}`
  as for a datasource's filters. A parameter with several values turns `=` into `in`; a parameter with **no value, or an empty list,
  drops its filter** (what a datasource's filters do). `contains` and the other operators of datasets are not offered here: a model
  filters by the operators above. Values are parameters of the query, never text pasted into SQL (the model's rule).
- **`sort`** is optional; without it the rows come in the order of the attributes, ascending, so that «the order the categories
  first appear» (`reports.md`) is deterministic.
- **`fields`** are the answer's columns in the order attributes, measures, with the report's field types (the model's kinds mapped:
  text → `string`, whole → `int`, decimal → `float`, date, date-time, condition → `bool`). `model` says what the column is and, for a
  measure, **how it may be re-aggregated** (`reagg`: `"sum"`, `"min"`, `"max"` or `null`, see «Additive measures»), and for an
  attribute beyond a many-to-many join `"many": true`. A column also carries `"format"` when its model declares one (a measure's `format`):
  only if it is at most 64 characters and a pattern the reports read (the engine's `describe` says it as `report_format`; the model's
  own check is unchanged, so a longer or unreadable format is simply not copied). So `model` is `{role, reagg, many, format}`. A new tile or
  column made from the field takes that format; those already made keep theirs, and a change of the model's format is **not propagated** to
  them. A tile that changes measure drops the format it took from the model's field it showed (the author's own stays). The gateway **writes these from the published version at every save**
  (the client's copy is never trusted); «Refresh fields» rewrites them. They exist so that the check of an expression needs no
  model, as a datasource's `fields` do.
- **`calculated`** are the report's: expressions per row of the answer. A calculated field over a model dataset is `reagg: "sum"`
  only when it is one column that is, times a literal (see below); otherwise `null`.
- A column is named as the model names it: `[Ricavi]`, `[Data ordine.year]`. The expression language already takes any text inside
  the brackets (a doubled `]` escapes), so no renaming is needed. A calculated field may not take the name of a column (as today).
- Limits: a definition keeps its 10 datasets and 40 tiles; a model dataset counts as one.

### Save-time checks (gateway, Go)

For a dataset of this kind, at every save and at «check», **for sources that changed** (as for a datasource, so an old definition is
not re-judged at every save):

1. The person who saves has **VIEW on the model's folder** (else the 404 of a model they do not see, said as a problem of
   `datasets[i].source`, naming nothing the person cannot see) and **EDIT on the object's folder** as always.
2. The model is **published** (`422 «the model is not published yet»`).
3. Every name exists in the published version: attributes, measures, date levels (`dates: true`), with the closest name in the
   message; no name twice; a filter's attribute is an attribute (or a date level); the operator takes the right number of values;
   `between` takes two; a `{param}` names a parameter of the definition (the existing check).
4. The gateway parses the model **shape** only (`semanticmodels.Check`, as it does for a question): **it never parses a measure.**
   What needs the measure language (the reaggregation class, the kinds, the formats) comes from the engine's `/semantic/describe`
   (below), called with the model's own authority and no data read.
5. No dataset reads a model through a parameter's `choices` that depends on itself (the existing circular check).

### The engine's `describe`

A new internal route `POST /semantic/describe` `{model, question}` → `{columns: [{name, kind, format, role, reagg, many}], warnings}`
for a question, **reading no data** (tables' schemas are sent as for `/semantic/compile`, or read as it does). It is what the gateway
writes into `fields`, and what the designer calls to draw the columns. `reagg` is computed by `app/semantic/additive.py` (next section).

## Additive measures: what the engine re-aggregates

A dataset is the answer at a **grain** (its attributes). A tile or a report group that groups **more coarsely** than that grain
(a total over a dataset by Region, a table grouped by Region over a dataset by Region × Month, a matrix, a KPI over a dataset with
attributes) is re-aggregating the column. This is allowed for a measure column **only when the measure is additive**, and the way to
roll it up is fixed by its class. The classification is made once, in the engine, on the measure as expanded (the names of other
measures replaced by their expressions, as the compiler does), and is the same everywhere (the dataset's `fields`, the check of an
expression, the run).

**Class `sum`** (rolled up with `SUM`): the expanded expression is a **linear combination** of aggregates, that is a sum of terms
`k × A` where each `A` is `SUM(x)`, `COUNT(x)`, `COUNT()`, `SUMIF(…)` or `COUNTIF(…)`, `k` a numeric literal (it may be negative, a
fraction, `1`), and **no constant term** (`SUM(x) + 1` is not additive: the 1 would be added once per group). Allowed around the
terms: `+`, `-`, unary `-`, multiplication or division **by a literal**, parentheses. Example: `SUM([sales.amount])`,
`SUM(x) / 100`, `-COUNT()`, `COUNT() - COUNTIF(…)`. (`SUMIF` and `COUNTIF` are `SUM` and `COUNT` of an `IF`, as the reports define them.)
**With more than one term, every term must be a `COUNT` or a `COUNTIF`**: a `SUM` or a `SUMIF` of a cell with nothing to add is
NULL, a NULL term makes the whole cell NULL, and the other terms of that cell would be lost when the cells are added up
(`SUM([amount]) - SUM([cost])` over a cell where every cost is NULL). So a margin `SUM(a) - SUM(b)` is not additive: a total of it is
asked of the model. A calculated field of the report is `sum` only when it is **one** `sum` column times a literal, for the same reason.

**Class `min`** (rolled up with `MIN`): the expanded expression is exactly one `MIN(x)` and nothing else (a name of another measure
that is itself class `min` counts as the aggregate it names). **Class `max`**: the same with `MAX`. Not allowed: any arithmetic
around them, because `MAX(a) - MAX(b)` of the parts is not the `MAX(a) - MAX(b)` of the whole, and a negative factor turns a minimum
into a maximum.

**Everything else is not additive (`reagg: null`) and is never re-aggregated**: in particular

- `AVG`, `COUNTDISTINCT`, any other aggregate, any non-linear arithmetic (`SUM(a) * SUM(b)`, `ROUND(…)`, `IF(…)`, `COALESCE`, a ratio
  `SUM(a) / SUM(b)`, a percentage `100 * … / …`);
- a measure with **`semi_additive`** (a stock does not add over time);
- a measure that uses a **context function**, however deep after expansion: `TOTAL`, `PERCENT`, `UNFILTERED`, `RUNNING`, `PREVIOUS`,
  `PREVIOUSYEAR`, `YTD`. Their value belongs to the question's grain and filters;
- a measure that references any of the above by name.

**One more condition, about the dataset and not the measure.** An attribute **beyond a many-to-many join** (a bridge) makes cells that
overlap: summing the cells over it counts a fact row once for each of its tags. So a dataset with such an attribute cannot be
re-aggregated **away from it**: every aggregate over any measure column of that dataset must group by that attribute too (or the
dataset has one row per such attribute value and the check says so). The check names the attribute and the sentence says to keep it
in the grouping or to ask the model without it.

**Floating point.** A re-aggregated sum of decimals equals the model's answer at the coarser grain up to the last bits of a float
(different order of addition): the tests compare with a relative tolerance of 1e-9 for decimals and exactly for whole numbers; the
report engine's exactness rule for sums (Python's `sum` over the values DuckDB computed) is kept, so a total is the same on
every reading.

### Where it is enforced

1. **At save and in the live check** (`app/reports/definition.py` and the expression check the designer calls): for every aggregate
   `A` of an element or of a calculated field that reads a column `f` with `model.role = "measure"` and `reagg = null` of dataset `D`:
   it is **refused** unless every group of `A` is **one row** of `D`, which is known when (a) `D` has **no attributes** (one row), or (b)
   the keys of the groups that `A` is computed in (a table's group levels, a chart's category and split, a matrix's rows and columns)
   are **plain fields** that together cover **all the attributes of `D`**. A detail row of a table, a label, a tooltip and a per-row
   calculated field read `[f]` outside any aggregate and are always allowed. The message names the measure, the element and the way
   out: «`Margine %` cannot be summed or averaged across rows of the model: add a dataset of the model at the grain of this
   element». The designer offers the button that does it.
2. **At run, as a backstop** (`tiles.py`, `frames.py`): the engine counts the rows of each group of such an aggregate; a group of
   **more than one row** stops the tile with `not_additive`, naming the measure. It cannot be reached through a definition the check
   passed, except by a model that changed under it (a measure that was `sum` and is now a ratio): then it is exactly what the tile
   should say.
3. **Statistics are not re-aggregation.** Over a column of class `sum`, `min` or `max` any aggregate is allowed (an `AVG` of the
   monthly revenue is the average of the cells, a number with a meaning); the designer proposes the roll-up of the class as default
   (`SUM`, `MIN`, `MAX`). Over a non-additive column no aggregate across cells is allowed, because the usual meaning of an average
   of ratios is the error this exists to prevent; the number the person wants is a measure of the model.

### When DuckDB on top serves, and when the model is asked

| What the element needs | Done by | Why |
|---|---|---|
| A **total** of an additive column (grand total, a group's footer, a KPI) over a dataset that has the rows | DuckDB, `SUM`/`MIN`/`MAX` of the class | Exact: the cells partition the fact rows. |
| A **second level of grouping** of the report over the rows of the model (a table grouped by Region over Region × Month) | DuckDB, for additive columns | The report's own group machinery. |
| A **calculation on the rows** (a margin of two additive columns of the same row, a rank, a label, a format, a threshold colour) | the report's expressions, row by row | It reads the cell, not a re-aggregation. |
| A **conditional or running figure on the report's order** (the report's `RUNNING`, `PREVIOUS`) over the rows | the report's expressions | Report functions over the rows as shown. |
| A **total of a non-additive measure** (`Margine %` of the whole, `Clienti` of the whole) | **the model**, a dataset at the grain of the total (no attributes) | `COUNTDISTINCT` of all is not the sum of the cells; a ratio of totals is not the sum of ratios. The report names that dataset in the aggregate, `MAX([Margine %], "totals")`, as it names another dataset for a share today. |
| A **group of the report that is coarser than the dataset**, for a non-additive measure | **the model**, a dataset at that grain | Same. |
| A **drill** (Region → Customer) | **the model**, each level asked with the filters of the path (later piece) | The cells below the first level are not rows of the one above. |
| A **click or a global filter** on an attribute | **the model**: the filter is added to the question | Context measures and semi-additive ones change with the filter. |

The designer builds the second dataset for the author («Add the total», «Ask the model at this grain»); nothing is silently re-asked
at run: **an element reads the datasets its author drew**, so the cost of a page is the list of its datasets.

## Reading a model dataset

### Gateway (Go): one preparation for the route and the consumers

`smAsk.answer` today mixes the HTTP route with the resolution of the tables, the choice of the wide table and aggregates and the
building of the asker. The first piece **moves that into a function that returns what the engine is sent**, the route calls it, and
nothing changes (every existing test passes). Dashboards and reports call the same function:

```
semanticmodels.Prepare(ctx, authority, model, asker, question) → {payload, sources, restricted}
```

with `authority` being the model's own (`published_by`, read again at every request) and `asker` `{login, email, groups}` of **the
person the rows are for** («Row rules and identity»). Everything the route says today holds: a table the publisher no longer reads is
«publish again», a table with no data yet, the `@` groups left out, the aggregates and the wide table chosen as there.

Then `reports.Resolver.plan` gets a branch for `semantic_model` that, **for the person who reads**:

1. checks VIEW on the model's folder with the reader's rights (`no_access` otherwise);
2. refuses a model not published (`model`);
3. calls `Prepare` and hands the engine `{"semantic": {payload}}` as the dataset's `resolved` shape. The dataset's parameters are
   resolved to values first, as for a datasource's filters.

`ResolveEach` keeps its meaning: a dataset the reader may not read is its tiles' error, the others work.

### Engine (Python)

- `app/reports/data.py` reads the new shape beside `{bucket, input_key, operations}`, `{connection, sql}` and `{rows}`:
  `semantic.service.query_frame(payload)` runs the question as `query_payload` does and returns the answer **as a frame** (the
  engine's `preview(frame=True)`, never Python dicts), with its columns, `truncated` and the warnings. From there it is a dataset like
  any other: calculated fields, DuckDB, tiles.
- The question's ceiling is a parameter: the route keeps 10 000 (`MAX_LIMIT`), a dataset passes **the row cap + 1**, so that «more
  than the cap» is known and said (`truncated`), exactly as for a datasource.
- **Row cap**: `min(REPORTS__MAX_ROWS or DASHBOARDS__MAX_ROWS, SEMANTIC__DATASET_MAX_ROWS)`. New setting
  `SEMANTIC__DATASET_MAX_ROWS`, default 1 000 000 (an answer is aggregated, so it is rarely near).
- **Time**: a model read in a dashboard or a report is bounded by `SEMANTIC__DATASET_SECONDS` (default 120; a request's total stays
  `TilesSeconds` = 300). Past it the engine's own query is stopped **on the server** (as «Stop» does, `semantic_models_ask.go`
  `cancelSemanticQuery`), and the tile says `error` with the sentence «The model took too long: ask at a coarser grain or filter more».
  A saved dashboard's computation is shared and is not stoppable by one person (`dashboards.md`, «The cache»); the **designer's**
  preview has a slot of its own per tab, so a newer request stops the older one **and its query on the model's engine**.
- **Engine of the model**: the model's (`engine`, or the installation's default) answers the question; the report's DuckDB works on the
  frame it gets. Whatever the model's engine, the rows are the same (the parity tests of the models). An engine the administrator
  turned off is the 422 of the route, said in the tile.
- **Warnings** of the answer (a repeated key from the last check) go to the designer's dataset panel; the viewer does not show them.
  The one warning that is shown to the reader is **«No rows are visible to you in this model»** (a person with no entry in the
  permissions): the answer is empty, not an error, and the tiles carry `notice: "no_rows_visible"` so that they say it instead of
  drawing zeros or an empty chart without a word.

### What a tile or an element says

New `code`s of a tile's error (`dashboards.md`, «The answer, tile by tile»), the existing four unchanged:

| `code` | Means |
|---|---|
| `model` | The model cannot be asked now, said in words: not published (any more), must be **published again** (the publisher no longer reads a table), **a measure or an attribute the tile uses is gone** (names it, with the closest name that exists), deleted, or its engine turned off. For a name that is gone: «The model «Sales» no longer has the measure «Ricavi netti» (it was renamed or removed in version 7). Edit the dataset «revenue_by_region».» |
| `not_additive` | The backstop above: a group of more than one row over a non-additive measure. |

`no_access` for a model is the same words as for a dataset («You cannot read the dataset… ask whoever manages its data»): nothing
about the model, its tables or its rules. A report render stops with the same sentences, naming the dataset, as today.

## Dashboards

### The designer

- **Datasets panel**: a fifth kind in the dataset dialog (`RdDatasetDialog.vue`): **Semantic model**. A search among the published
  models the person may VIEW, then **the Question tab's own wells** («Rows» attributes, «Values» measures, filters), through the same
  component the model's page uses, **extracted** (`SmFields.vue` + the wells of `SmQuestion.vue` become a shared
  `SemanticQuestionPicker` in `components/semantic/`, both pages use it; its tests move with it). Hierarchies drag as there; date
  attributes offer their levels; measures show the `certified` badge, the format and a «looks outside its cell» mark.
- A **preview** of the answer (20 rows and the count) in the dialog, one question to the model with a slot per designer tab. The
  `fields` route (`POST /dashboards/{id}/fields`) gains this kind: it runs the question and counts the rows (the cost is the
  tile's own: the dialog says so before the first run on a model whose engine is a remote one).
- **From a tile**: a tile of a model dataset shows, in its fields list (`DdTileFields.vue`), the columns with a badge «measure» or
  «attribute» and, on a measure, its roll-up (`Σ`, min, max) or **«not additive»** with the reason as the tooltip. Dragging a measure
  onto a tile picks the roll-up of its class; dragging a non-additive one writes the plain reference and, if the tile groups more
  coarsely than the dataset, offers **«Ask the model at this grain»**: it creates (or reuses) the dataset with the attributes of the
  tile's grouping and the measure, and points the tile at it.
- **A new tile from the model's fields**: dropping measures and attributes onto the canvas creates the tile and the dataset of its
  question together (the dataset is named by the question: `Ricavi by Regione`), and reuses a dataset that already holds exactly
  that question, so that tiles of one grain share a read.
- A **KPI** with a total of a non-additive measure and a **chart or table with a grand total** get the totals dataset by one button;
  a table whose footer would sum a ratio shows the sentence at the footer's field, not at the save.
- Nothing about the model's tables, rules or sources is shown to someone who only has VIEW on the dashboard (as for datasets).

### Filters, parameters and clicks

- **Dashboard filters** are the parameters it already has. A parameter's **`choices`** may name a model dataset: the list is the
  distinct values of an attribute, read **without the filter it fills** (the existing rule), through a question with that attribute and
  **no measure** (the model answers it: distinct groups). The list a person sees is the one **their rules** allow.
- To filter every dataset of a model by one parameter the designer **writes the same `filters` entry into each dataset of that model**
  the author ticks (a list with all ticked by default for datasets that have the attribute; a dataset that must stay whole, a
  company total, is unticked). There is no hidden «global filter»: what a dataset reads is in its own source.
- **A click** (`dashboards.md`, «A click filters the others») on a tile of a model dataset names the **attribute** by the plain field
  of its category or its group (a click on an expression has no attribute and the tile says it cannot filter, as `hot` already
  expresses). The click is turned, on the server, into **a filter of the question** `attribute in values` (`is_null` for the empty
  group) added to **every other tile whose dataset reads the same model**, whatever its grain: the same click filters the KPI of the
  company, the by-month chart and the table. The tile clicked keeps its bars and highlights the chosen ones, as today.
  - A click on datasets of **other** models, or other kinds, filters nothing (the rule «same dataset» becomes «same dataset, or
    same model»); a parameter is the way to cross models, as before.
  - The empty group can be chosen **alone**; chosen with other values on a model dataset it is refused (the model's filters are
    ANDed and take no «or empty»): the strip says so, 422 at the API.
  - Everything else of the click stands: ids and raw keys, not expressions; unknown tile, more than 100 values, a tile that cannot
    filter → 422; a value that no longer exists is dropped; the address carries it; a click on a tile the reader may not read counts
    for nothing.
  - A click **re-asks** the model (the key changes with the filter); the tiles it does not touch stay as they are. A tile whose
    dataset is **not** touched by the click is not asked.
- **Refresh** (by hand, interval) and the **cache** work as for every dataset («Cache» below). A wall screen shows the **rows of the
  account it is signed in as**.
#### How piece 7 does it (decisions where the text above left room)

- **A tile touched by a click reads a dataset of its own.** For each tile whose dataset reads the same model as a clicked tile, the
  gateway makes a dataset (`__click_<hash>`: the same source, fields and calculated fields, named by the dataset and the clicks that
  touch it, never by who asks) whose question is the dataset's own with the clicks' filters added after its filters; the definition
  the engine gets points those tiles at it. Tiles on one dataset touched by the same clicks share one read; the tile clicked
  keeps its dataset and its bars, and reads another only when a click on another tile touches it. Nothing is filtered in DuckDB: the
  engine reads the new dataset as any other, and the cache's key is the compiled question, so it holds the filter and nobody.
- **The click says which dataset it was judged on** (`base`, written by the gateway, never by the browser): the values of a click
  are judged on the rows of the dataset it was made on, not on those another click left, as for any dataset.
- **Which values**: every level of the tile's category, split or groups is an attribute, `attribute in values` (`is_null` for the
  empty group); a value the attribute cannot hold (a text for a number) is left out as one that is gone is. The filters are ANDed,
  so the values of a click on a split or on nested groups must make a full grid (every combination of the values of each level):
  anything else is a 422, and the strip says so. The empty group is chosen alone at its level.
- **A value that is gone is dropped, before anything is asked.** The gateway asks the model, as the reader, which of the chosen values
  are there (the clicked dataset's own question, narrowed to the attributes of the click, no measure, its filters and the click's),
  and keeps those; with none left the click counts for nothing (the others are not filtered, and the tile clicked says nothing is
  chosen). So it holds for the screen, the PDF, a scheduled send and a share link alike. If the model cannot answer, or its answer
  does not hold the attribute, the click stays as it came and the engine judges it on its rows. A value the attribute cannot hold
  (a text for a number, an integer past 64 bits) is the same: it matches nothing. A click that filters nothing is still told to
  the engine as a click on a model (`base`), so that it never cuts rows by itself.
- **What the reader sees of the grid rule.** On a chart with a split (or a table with nested groups) a plain click chooses one
  `[category, series]` pair; with Ctrl or Cmd the values chosen must make a full grid, every category with every series chosen
  (two categories and two series are four pairs). Anything else is refused: the strip says «On a model the values chosen must go
  together in every combination: choose them one level at a time» and the click is not made. A link or an API request with such
  values answers 422.
- **Which clicks count.** The gateway drops the clicks on a tile whose dataset the reader may not read, and those on a tile that
  names, as a text in an expression (`SUM([x], "name")`), a dataset the reader may not read. The engine decides the same with its
  own list of the datasets a tile reads (aggregates and LOOKUP, through the calculated fields); the gateway looks at the text only,
  so it may drop a click the engine would have kept (a name written in a place the engine does not read) and never the reverse
  that matters: every click on a model is told to the engine with its `base`, usable or not, so the engine never cuts rows by one.
- **Choices**: a list from a model dataset reads the question narrowed to the attribute it is made of, no measure, sorted, without the
  filter the parameter fills and with the reader's rows. A value that is an expression reads the dataset whole.
- **A clicked attribute beyond a many-to-many join** needs no special care: each dataset made by clicks is prepared with the click's
  filters among its own, so the choice between the wide table a run wrote and the model's own tables already counts them.
- **The gateway and the engine meet in a fixture** (`backend/tests/fixtures/dashboard_model_click.json`): the Go test that writes the
  definition and the clicks of a plan (`UPDATE_GOLDEN=1`) and the Python test that loads and computes them share it.


### Going out of a dashboard

PDF and image downloaded by a person are that person's rows (they are made from the numbers the screen reads, `dashboards.md`, «Going
out»). A **scheduled send** and a **share link** follow «Row rules and identity».

## Reports

- The report's **dataset dialog** has the same new kind, the same picker, the same `fields`. Elements are unchanged. Totals,
  groups, matrices, `PERCENT`, `PREVIOUS`, `LOOKUP` and the rest work on the answer's rows as on any dataset; the additive rules above
  apply to the aggregates of a column that came from a measure.
- **Parameters** work as in «The definition»: the values are checked against types and choices, then a dataset's filters read them;
  `{none}` drops the filter. A report's **choices from a dataset** read the model dataset as a datasource's list is read («Filters,
  parameters and clicks»).
- **A render reads once per dataset per render** and **does not cache** (a report's render never did); the rows are the model's at
  the moment, for the identity of who renders (`Row rules and identity`). The row cap is the report's, `REPORTS__MAX_ROWS`, bounded by
  `SEMANTIC__DATASET_MAX_ROWS`. A model dataset past the cap stops the render naming the dataset («aggregate or filter»), as a SQL one.
- **The viewer** (on screen, `state`) and the **PDF, Excel, e-mail body** are the same numbers of the same read. The Excel's outline
  levels and `SUBTOTAL` formulas are written only for columns whose class allows them; a column of a non-additive measure carries
  **the value of its dataset's row** and its footer reads the totals dataset the author chose, never `SUBTOTAL(…)`.
- A model that changed (a name gone) stops a render with the `model` sentence, naming the dataset and the version; the PDF of a
  **scheduled** send is not made (see below).
- **Golden PDF unchanged** for every report without a model dataset: the branch is new, nothing else moves.

## Explore

Explore has no preview panel for any kind; opening is the preview. For a model it becomes useful to **readers**, not only to
authors:

- **Row**: the meta line of a model in a folder says its mode and freshness: `Published v7 · live` or `Published v7 · materialized,
  refreshed 06:10`, with the number of **measures and attributes** (`12 measures · 38 attributes`) and, to whoever may know it, a
  mark when it has row rules («rules apply to you»). These come from the list the folder already loads (`mode` is there; the counts
  are added to `GET /projects/{id}/semantic-models`, from the published content, no engine call).
- **Opening a model as a reader** (VIEW without EDIT) lands on the **Question** tab, not the Diagram: a **sample question** is
  placed in the wells and **not run** (a run on a live model is a query on someone's database): the certified measures first (at
  most three), the first level of the first hierarchy or the first attribute as rows, no filters, 20 rows. «Run» shows the table; the
  diagram stays one tab away, read-only, as today. An author keeps the Diagram as the default.
- On the Question tab, a reader sees **«Use in a dashboard» and «Use in a report»**: they ask for a folder (EDIT) and create a
  **draft** with one model dataset holding the current question and one table tile (a dashboard) or one table element (a report);
  the object opens in its designer. Both shortcuts are the last piece of this spec: nothing else waits for them.
- **«Used by»** on the model's page: the dashboards and reports that read it, **the ones the person may see by name** and a count of the
  others (the pattern of the datasource's 409 message), and the Pushmail groups sending them. Computed with the existing `Reading`.
- What Explore does **not** do: it does not run the model on listing, does not draw a thumbnail, does not search by measure.

## Row rules and identity

The principle (`semantic-models.md`, «Row rules»): the rule is a semi-join added to **every question**, closed by default; no answer of
one person is served to another. A consumer must decide **whose identity the question carries**. It is the identity of **the person
for whom the rows are made**, always a Tabularia user (login, e-mail, groups without `@`), always sent as the route sends it.

| Where the rows are read | The identity | Notes |
|---|---|---|
| A dashboard or a report **on screen**, a tile refresh, a click, a wall screen | **The person looking** | Two people on one shared dashboard see their own rows. |
| The designer's **preview**, the dialog's rows | The person editing | No «preview as another person» in this spec. |
| A **PDF, image or Excel downloaded** from the viewer, `GET /…/render` with a token | The person (or the token's owner) who asks | Their own rows; what they do with the file is theirs. |
| A **scheduled flow group** that sends or renders a report or dashboard (Pushmail cell), also «run now» | **Whoever scheduled** it (`run_scheduled_by`, or the person who launches a manual run) | And the recipients' check below. |
| A **notebook in edit mode** `tabularia.report()`, a data API that renders | The person who runs it | No recipients are involved. |
| A **notebook app** (any session that is not `edit`) | Its **author**, for whoever opens it | Refused for a model with row rules, like a link: an app is seen by people other than the author. |
| A **share link** (password or embedded) | The link's **creator**, for a recipient with no account | Refused for a model with row rules, below; so is the AI comment, new or kept. |

**The wide table of such a model** (`materialized_datasource_id` of a model whose published version has row rules) is read
directly by none of these consumers unless the person has `*` in every rule (`semantic-models.md`, «The materialized table and
the rules»). Where nobody can be asked (a share link, a notebook app, a data API, the assistant), it is not read at all.

### The check of a scheduled send

A model dataset of a report or dashboard a Pushmail cell sends, **whose model has row rules**, is valid only if **every recipient of
the cell (`to` and `cc`) is entitled to every row the scheduler would be shown**. It is checked **where the cell is already checked**
(`pushmailErrors`/`pushmailDocErrors`, at the save of the group and again, with the author's rights, **at every run**, so that a
change of permissions holds at the next send). A failure stops the cell with the reason and **nothing is sent** (and, at save, is an
error of the group like the others).

1. The model's published version tells whether it has `row_rules` (Go reads the shape). None: nothing to check, for any recipient.
2. **A recipient with no account** (an address that is no active user's e-mail, compared without case: an external person, a shared
   mailbox, a list, a deactivated user, a service account) is **refused**: a rule has nothing to say about someone it does not know.
   Message: «`ann@client.example` is not a user of this installation, and the model «Sales» has row rules: it cannot be sent to them.»
3. For every other recipient the gateway builds their identity (login = e-mail, their groups without `@`) and asks the engine, in **one
   call**, `POST /semantic/covers` `{model, permissions, owner: asker, recipients: [asker, …]}`. For each rule the engine reads the
   rows of the **scheduler** and of **each recipient** from the permissions datasource and answers, for each recipient, whether they
   **cover** the scheduler:
   - the rule gives the recipient **`*`**: covers;
   - else the scheduler has `*` (more than they could have): does not cover;
   - else the scheduler's allowed values are a **subset** of the recipient's: covers (an empty set of the scheduler's covers: they
     would see nothing, nothing leaks);
   - rules are ANDed per attribute, so **the recipient covers iff every rule covers**.
   The answer holds **only** `{recipient, covers, rule: "<attribute>", missing: <how many values>}`: never the values, never the
   scheduler's, so the gateway cannot leak them.
4. A refusal names the **addresses** (the scheduler typed them) and the **attribute** of the rule, at most five and a count:
   «`ann@acme.example` would not see all the rows this send holds for «Regione» (the model «Sales» has row rules).» It names no value,
   no permissions datasource and nothing about the person beyond that they do not cover.
5. **Sizes**: at most 200 recipients are checked per cell (more is a refusal with the number); each permissions table is read once per
   check, bounded by the existing 10 000 values per person.
6. **When there is no scheduler left** (the user who scheduled is deactivated) the group does not run, as today.
7. **A dashboard or a report with several model datasets** is valid only if the check passes for each model it reads (the scheduler's
   rows of each model against each recipient's).
8. **What is checked is the values the rules give, not the people's belief**: a recipient who is entitled to the same values by
   another route (e.g. the scheduler's groups grant them) passes; one who is entitled to more passes; the model is the only judge.
   The comparison is by **value**, not by row of data: a value the scheduler is given that no row of the facts carries still has
   to be the recipient's (prudent: the permissions may well meet a row tomorrow).

A send that reads a model without row rules needs no check, and does not change anything about how reports are sent today.

### Share links

A link reads with the creator's rights for someone with no account, so for a model with row rules it **cannot be created**, and a link
whose object **later** reads such a model answers its tiles with `model` (`The rows of this model depend on who looks: it cannot be
shown through a link`), no number. This extends decision 3 by the same reasoning (an unknown recipient has no rule); it needs the
owner's yes (see «Open questions»). A model without rules is shared as any dataset.

### How piece 9 does it

- **Endpoint.** `POST /semantic/covers` (engine, internal) takes `{model, permissions, owner, recipients}` (at most 200) and answers
  `{rules, recipients: [{recipient, covers, rule, missing}]}`: never a value. The permissions are aggregated in the engine for each
  rule (the owner's values, who has `*`, how many values each name has, which of the owner's values each name holds): no table of
  them is loaded in Python. Values are compared as the rule reads them (the cast to text takes the spaces around a value off) and
  exactly otherwise (case counts). A name with more than 10 000 values is a mistake of the permissions, said without naming a column.
- **Where it is checked.** `pushmailErrors` at the save of the group, and `cellDocuments` through a gate on the resolver that reads the
  documents of the cell: the gate runs on **the very preparation the read is made with** (version, content and permissions of the
  model), so a publication or a change of the permissions between a check and a read is checked again and cannot slip through.
- **The memo.** A run of a cell remembers what was said of each preparation, keyed by model, version and permissions: the save-time check
  and the render's gate of one run are one call for a model. A new run asks again.
- **What a refusal names.** Addresses (at most five and a count) and the attribute, with the model's name: never a value, a column, a
  permissions datasource or anything of the person. An address that matches no active user, or more than one (the index of e-mails
  is case-sensitive), is refused by name too.
- **A side effect, accepted:** saving a group tells its author which of the addresses they typed are users of this installation.
- **Links** stay refused, at creation (password and embeddable) and, for a link made before the model got rules, in the tiles (`model`).

## The cache

The promise of `dashboards.md` stands: **a hundred people on one dashboard run one query**, and it must survive rules.

- **Key = what is computed.** For a model dataset the worker does not key on the dataset's spec as sent (that holds the asker). It
  **resolves the asker's rule values first** (one small read of each permissions table, ≤ 10 000 values, never cached: «a change to
  them holds at the next question»), **compiles the question** (no data read: `/semantic/compile`) and hashes the **compiled chain**:
  its operations (which hold the tables' sources, i.e. their **data versions**, the rules' **resolved values**, the aggregate or the
  wide table chosen, the date literals) plus the engine and the cap. `rows_hash` of a model dataset is that hash. The tile's key
  then is `tile_hash` as today.
- **Therefore**: two people with the same effective rows (the same resolved values, `*` included) share one query and one tile; two
  with different values never share, in any layer (the rows on the bucket, the tile's numbers in Valkey); a person with **no rows**
  shares the empty answer of everyone with no rows. The asker's name is **never** in a key, a path or a log line.
- **Invalidation needs nothing.** A new **publication** changes the chain; a new **run** of a materialized model changes the wide
  table's key; a new **version of a datasource** changes the source; a **permissions change** changes the values. An entry that nothing
  can ask for again leaves by its lifetime (`DASHBOARDS__CACHE_SECONDS`) and by the bucket's budget, as every other entry. The
  `generation` of a **refresh by hand** works as today.
- **Rights come first and are never cached**: VIEW on the model, the publisher's rights over the tables and the rule values are
  checked at every request, and only then the key is used.
- **A report's render** does not cache (as today); a **scheduled** dashboard send reads with no cache (`dashboards.md`, «Going out»).
- **Limits** of the cache (a tile's bytes, Valkey's memory, the bucket's) and **without Valkey** (no cache, still works) are
  unchanged; the cache's counter `dataprep_dashboard_cache` gets a `reason` for «model read» entries.
- **Cost to watch** (a piece's test, not a promise): the compile on every request, even on a hit, is the price of the key. It is
  measured with a rule and a materialized model; if it is more than a tenth of the cheapest hit, the compile of an unchanged
  (model version, question, rule values) triple is memoised in the worker for the length of the request.

## Permissions

| Action | Needs |
|---|---|
| Add or change a model dataset in a dashboard or report | EDIT on the object's folder **and VIEW on the model's folder**; the model published (checked at save, for what changed). |
| **Open** the dashboard or report (VIEW) | As today. The model's data is read **if the reader has VIEW on the model's folder**. Without it: that tile says `no_access`, every other tile works. |
| Read the data through the model | The reader's VIEW, then **the publisher's authority over the tables** (read again at each request): a reader needs no right on the tables, which is what a model is for. |
| See the model's name, its measures' names, the version in a tile's error | Only if the reader has VIEW on the model (the error of a reader who has not says only `no_access`). |
| Delete, move or trash a model that dashboards or reports read | **409 naming** the ones the person may see and counting the others, as for a datasource; the trash restores it as for every object. |
| Deactivate or lose the publisher's access | The model answers «publish again» in every tile; the model's page says it. |
| Ask a model from a data API, the XMLA endpoint or the assistant | **Outside** this spec. |

A read-only API token may ask the render route as it asks the question route (it reads).

## Lineage and who uses a model

- The graph of lineage does not have reports or dashboards as nodes today (they are listed as readers by the 409 of the objects they
  read, `Reading`). This spec **does not add nodes**: it adds **`semantic_model` to `reports.PointsTo`** (`{"semantic_model",
  "model_id"}`) so that `Reading`, the 409 of a delete or a move, `GroupsReading` (the Pushmail groups that send them) and the
  schedule authority all see a model dataset like any other source. «Used by» on the model's page is built on the same function.
- **When the model changes.** The published content of a model is the contract of its consumers. Publishing a version that
  **removes or renames a measure or attribute a dataset uses**, or **changes a measure from additive to not additive** while a
  dataset re-aggregates it, **lists those consumers in the publish dialog** (the ones the publisher may see by name, a count of the
  others), and publishes all the same (see «Open questions»). The consumer's tile then says `model` with the names, until its author
  edits the dataset: nothing guesses a rename.
- A flow group's schedule that sends such a dashboard keeps the existing **schedule authority**: a change by someone else that reaches
  further (a dataset that reads another model, a new measure) switches the schedule off; **a new publication of the model** by anyone
  does not, because the model is read as the model is **at each run**, with the row-rule check of every run.
- A deleted-to-trash model leaves its consumers with `model` («the model is in the trash»); restoring it brings them back.

## Limits and costs

- A dashboard of 40 tiles may ask the model up to 10 times (10 datasets); two tiles at the same grain share one dataset and one read.
  `Rows` cap and `SEMANTIC__DATASET_SECONDS` above; `SEMANTIC__DATASET_MAX_ROWS` bounds memory (a million rows of a few columns is
  some tens of MiB as Arrow).
- The model's own bounds hold: a question names at most 200 measures and attributes, at most 6 contexts of context functions, 500
  combinations of a pivot (not used here).
- **Audit.** `semantic_model.query` is written **for each read the engine actually made** (a cache miss), by the gateway, with the
  existing detail plus `via: {"kind": "dashboard"|"report"|"send", "id": N}` and the identity the rules used; a cache hit is **not**
  a question (the opening is audited as `dashboard.open` / `report.render`, as today). The engine's answer to the gateway carries which
  datasets were read and which were cached.
- **Where it is not done**: no model is asked in a loop at render (each dataset once); a tile never re-asks by itself; a click asks
  only the datasets of its model.

## Migration

**None.** Everything is JSON inside `report_versions.content` and `dashboard_versions.content` (a new `source.kind`, new keys of
`fields`), a cache in Valkey and the bucket, the audit's JSON detail, settings and internal routes. The reverse lookup (`Reading`)
works on the content as it does for every kind. Nothing needs a column, an index or a backfill, so **no revision of `gateway/alembic`
and no schema change in the Go generated models** are part of this spec. (If a consumers table ever turns out to be needed for speed,
it would be one additive table and would be said in its own piece.)

Other exact changes that are **not** migrations:

- Settings: `SEMANTIC__DATASET_MAX_ROWS` (default 1 000 000), `SEMANTIC__DATASET_SECONDS` (default 120), in `app/core/config.py` and
  the settings reference (with the Helm and Compose values).
- Internal engine routes: `POST /semantic/describe`, `POST /semantic/covers`; `/reports/tiles` and `/reports/render` accept the
  `{"semantic": …}` resolved shape.
- Public routes: **none new**. `POST /dashboards/{id}/fields` and the report's equivalent accept the new kind; the OpenAPI schemas of
  the dataset source, of a field's `model`, of the tile's `code` and `notice`, and of the list of models (`measures`, `attributes`
  counts) are documented; the OpenAPI test passes.
- Frontend: the five languages (the dataset kind, the picker, the badges, the messages above), the shared picker component.

## Pieces

Small, in this order, each committable alone with its tests, the suites green (Go for the gateway, Python for engine and reports,
node tests for the frontend, a proof on Chrome and Firefox on kind for every piece that shows). No piece starts before the model
functions of `semantic-measures-context.md` are done.

1. **The preparation of an ask, no behaviour** (Go). `semanticmodels.Prepare` out of `smAsk.answer`. Tests: every existing test of
   the ask route unchanged; a table test that `Prepare` gives the payload the route sends for the published, the draft and the
   materialized cases.
2. **The engine's classification and describe** (Python). `app/semantic/additive.py` (`sum`, `min`, `max`, `null`; the many-attribute
   flag), `/semantic/describe`. Tests: the classification table (see «Tests»), parametrised over every measure shape of the model
   spec and of the context functions; describe reads no data.
3. **A model dataset in the definition** (Go + OpenAPI). `source.kind = "semantic_model"`, the save-time checks, `fields` written from
   describe, `PointsTo`, the delete/move 409, `GroupsReading`. Tests: the save checks one by one (no VIEW, not published, a name gone
   with the closest name, a filter with no value dropped), the 409 naming only what is visible, the OpenAPI test.
4. **Reading in the engine** (Python). `data.py` reads `{"semantic": …}` (`query_frame`, cap + 1), the rows' hash by compiled chain,
   calculated fields, `truncated`, timeouts and the kill on the server. Tests: the same question through the route and as a dataset
   give the same rows; a cap of 3 says `truncated`; a timeout kills the query.
5. **The additive rules in the report language** (Python). The static refusal in `definition.py` and the live check, the run's
   backstop `not_additive`. Tests: the oracles of «Tests» (additive reaggregated = the model at the coarser grain; a distinct count
   never summed).
6. **A dashboard reads a model with the reader's identity** (Go + Python). `plan` branch, `ResolveEach` for `no_access`/`model`,
   the notice `no_rows_visible`, the cache by compiled chain, the audit of the reads. Tests: **two people on one dashboard** (Nord
   and Sud, a `*` person, a person with no row), the same effective rows share one query, a permissions change holds at the next
   request, publication/run/data version change the key.
7. **Filters, choices and clicks as the model's filters** (Go + Python + frontend). The `filters` of the dataset with parameters,
   choices from a model attribute without the filter it fills, the click turned into a question filter across datasets of one model,
   the empty group alone. Tests: a click on a bar filters a KPI of another grain exactly as the model asked with the filter; `PERCENT`
   follows the click; the empty group with other values is refused.
8. **Reports on a model** (Python + Go). The render with the renderer's identity, parameters, the Excel's footers, the model-changed
   stop. Tests: a report with a model dataset renders PDF, Excel and e-mail body with the same numbers; the golden PDF of the old reports
   is byte-identical.
9. **Scheduled sends and share links** (Go + Python). `/semantic/covers`, the check in `pushmailErrors` at save and at every run, the
   share link refusal. Tests: **a send refused** for a narrower recipient, for an external one, for a deactivated one; a superset
   passes; `*` passes; a model without rules is untouched; the check repeats at every run and notices a permissions change; names
   and no values in the message; a share link on a model with rules is refused at creation and answers `model` later.
10. **The designers** (frontend). The shared picker extracted from the model's page, the dataset dialog's kind, the badges and the
    roll-up, «Ask the model at this grain», «Add the total», the tile from the fields, the live check's sentences, the five
    languages. Node tests of the definition building and of the check mirror; proof on Chrome and Firefox on kind.
11. **Explore and the model's page** (Go + frontend). The counts in the lists, the meta line, the reader's landing on the Question
    tab with the sample question, «Used by», the publish dialog's list of consumers. Tests: the list route, the landing for a reader and
    for an author, «Used by» naming only what is visible.
12. **«Use in a dashboard / a report»** (frontend + Go): the two shortcuts of the Question tab.
13. **Around it.** The documentation page (docs and site), a step of the guide for kind (a dashboard of the guide's model with two
    people), the settings reference, a bug hunt over the whole.

### How piece 8 does it

Most of the render of a report on a model came with the pieces before it: the gateway's resolver reads each model dataset with the
checker of whoever renders (the person on screen, the person or token's owner who downloads, the one who scheduled a send), once per
dataset per render, and sends it to the engine as `{"semantic": …}`; the engine reads it as a frame under the cap
`min(REPORTS__MAX_ROWS, SEMANTIC__DATASET_MAX_ROWS)` and stops naming the dataset past it. The viewer, the PDF, the Excel file and
the body of the e-mail are made from that one read of each render. What this piece adds:

- **`model_ref`.** Beside `semantic` the gateway sends `{"name", "version"}` of the model and the published version the dataset reads
  (only for a dataset from a model). A failure of the model is said with it: `(the model «Sales», version 7)`.
- **A name that is gone** (an attribute or a measure the model no longer has, `NameGone` in the engine) is the one failure that says
  the sentence of «The answer, tile by tile»: the model, the name, the closest name that exists, the version, «Edit the dataset
  «…»». The render stops with it (code `model`); in a scheduled send nothing is sent and no PDF is made.
- **Excel.** A `SUBTOTAL` formula is written for a column's total only when the column is not a measure that does not add up; such a
  cell keeps the value of its dataset's row, and its footer the number the author's totals dataset gave.

### How piece 11 does it (gateway)

Three additions to the models' routes, none of which calls the engine on a listing and none of which refuses a publication:

- **Counts in the lists.** `GET /semantic-models` and `GET /projects/{id}/semantic-models` (and the detail) carry `measures` and
  `attributes` of the **published** content (the hidden ones are not counted: they are the model's own), `row_rules` (how many) and
  `rules_apply_to_you`. All are `null` while the model was never published. A row rule is a semi-join of **every** question, closed by
  default, so «the rules apply to you» is true for anyone when the model has any: whether the person's own rows are few or many is
  in the permissions' datasource, and reading it is a query, not a list. The numbers are read from the content the list already
  loads for `mode`.
- **`GET /semantic-models/{id}/used-by`** (VIEW on the model). `Reading` for dashboards and for reports, `GroupsReading` for the
  Pushmail groups that send them, each group once. An object is named when its folder is one the person may see (`CanSee`, as the 409
  of a delete); `other_dashboards`, `other_reports` and `other_groups` count the rest, and nothing else of them is told.
- **`GET /semantic-models/{id}/publish-impact`** (EDIT on the model), a read-only preview that the publish dialog opens with; the
  publication itself is unchanged (a route of its own, not a dry-run flag, so that the dialog can ask while the person is still
  editing, and publishing is never made to wait on it). It compares the **draft** with the **published version** against the
  datasets of the current version of each consumer, and lists the datasets that ask (or filter by) an attribute or a measure the draft
  does not have (`removed`, with `renamed_to` when the draft has the same column or the same formula under one other new name, and
  `closest` when a name is near), and those that ask a measure that the consumer **rolls up** (an aggregate call over `[Name]` in
  any expression outside its datasets, read as text) while the engine's `describe` of the **draft** now says it does not add up
  (`not_additive`). One `describe` for all such measures, with the caller's authority and no data read; if it cannot answer,
  `additivity_checked` is false and the removed names are listed all the same. Consumers are named only when the person may see
  them, as above, with `other_dashboards` and `other_reports` for the rest.

The reading of «rolls up» is deliberately the wide one: a consumer listed without really rolling the column up is a false
alarm for the publisher, who can still publish; one missed would be a tile that stops later. It is read per dataset: an aggregate
of the reports' language (`SUM`, `AVG`, `MIN`, `MAX`, `COUNT`, `COUNTDISTINCT`, `FIRST`, `LAST`, the `*IF` ones, `PERCENT`,
`RUNNING`) whose arguments hold `[Measure]` at any of its occurrences, or hold a calculated field of the dataset made of it (a
field made of a field, up to ten steps); an element that names another dataset is not read for this one, so two datasets on two
models with a measure of the same name do not blame each other.

Known limits of the preview: a `join` that becomes `many: true` (which makes the attributes beyond it overlap) is not checked. A group is named in «Used by» only when the person sees its folder **and** it sends at least one dashboard or
report they see that reads the model; otherwise it is counted.

## Tests

The suites run in the CI images; a model fixture of the tests is small (a facts table of a few hundred rows, three dimensions, one
permissions table), as the model's own.

**Oracles (the reason this spec is safe):**

- **A re-aggregated total equals the model at the total's grain.** For each additive shape: `SUM`, `COUNT`, `COUNT()`, `SUMIF`,
  `COUNTIF`, `COUNT() - COUNTIF(…)`, `2 * SUM(x)`, `-SUM(x)`, `SUM(x) / 100`, a reference to another additive measure, `MIN`, `MAX`: the
  report total of a column of a dataset by Region × Month, computed by DuckDB, equals the model's answer at no attributes (decimals
  within 1e-9 relative, wholes exact), **and** a group's footer equals the model at that group's grain.
- **A distinct count is never summed.** A fixture where customers buy in several months: `Clienti` by Region × Month cannot be
  summed (**refused at save**, naming the measure and the way out), is refused at run even when a stale definition reaches it
  (`not_additive`), the sum of the cells is shown by the test to differ from the model's total (the oracle that the refusal
  matters), and the totals dataset gives the model's own number.
- **The classifier**, one case each: `AVG`, `COUNTDISTINCT`, a ratio, a percentage, `ROUND(SUM(x))`, `SUM(x) + 1`, `SUM(a) * SUM(b)`,
  `MAX(a) - MAX(b)`, `-MIN(x)`, `IF(…)`, a measure with `semi_additive`, one with each of `TOTAL`, `PERCENT`, `UNFILTERED`,
  `RUNNING`, `PREVIOUS`, `PREVIOUSYEAR`, `YTD`, a measure that references each of them by name, and the many-attribute dataset
  (aggregates over any measure refused unless grouped by it).
- **Statistics are allowed**: `AVG([Ricavi])` over cells is accepted and equals the average of the cells; `AVG([Margine %])` is refused.

**Row rules and identity:**

- **Two people, one dashboard**: A (Nord) and B (Sud) open the same saved dashboard: their numbers differ and each equals the model asked
  as that person; the entries kept in the cache differ; a third person with the same values as A is served A's entry with **one**
  model read in total (counted); a `*` person sees all; a person with no entry sees the empty answer and the notice, not an error; a
  change to the permissions datasource holds at the next request without a new run; a rule through a snowflake; two rules ANDed.
- **A click** (Nord's person): the filter is added to the question, never widens the person's rows.
- **Cache keys**: contain no identity, change with a publication, a run, a new datasource version, a permissions change; an entry is
  never served after a refresh by hand.
- **No VIEW on the model**: that tile says `no_access`, the others work; the save is refused to an editor without VIEW.

**Scheduled sends and links:**

- **A send refused**: the scheduler (Nord, Centro) sends to a person with Nord only → refused, naming the address and the attribute,
  no value, nothing sent, the run says so; to a person with `*` → sent; to a person with Nord, Centro, Sud → sent; to an external
  address → refused; to a deactivated user and to a service account → refused; with a model with no rules → sent as today; the check
  runs again at **every** run and notices that the recipient's permissions changed; with two models, one failing.
- **Share link**: creation on a model with rules is refused; a link made before the model got rules answers `model` in the tiles.

**Changes of the model:** a measure renamed or removed → the tile says which, with the closest name, others work, a render stops
naming the dataset; a measure turned from additive to a ratio → the tile says `not_additive`/`model`; the model unpublished or in the
trash; the delete guard's 409 names only visible consumers; the publish dialog lists consumers.

**Limits:** more than the cap → `truncated`, no number, not even a plain table's rows; a slow model → the query is killed on the server
and the tile says so; a newer designer request stops the older one and its query.

**Regression:** every report and dashboard test unchanged; the golden PDF byte-identical; the OpenAPI and the five-languages tests.

**Frontend:** node tests for the dataset dialog's definition building, the roll-up chosen by class, the shared picker (the model's
page keeps its tests), the click→filter request, the message of each `code`; Chrome and Firefox on kind for the two-person dashboard,
a report, the Explore row and the reader's landing, with the keyboard and the five themes.

## Not in this spec

- **XMLA, data APIs, the assistant and the chat/MCP** asking a model (`semantic-models.md`, «Not in this spec»). They have their own
  identity questions.
- **A draft model in a dashboard** («preview on the draft» for an editor of the model) and **a pinned version** of a model.
- **Preview as another person** in the dashboard or report designer (the model's page has «Ask as»).
- **A row filter in DuckDB for a click** as an optimisation when the clicked attribute is in the grain and no measure looks outside its
  cell: valid in those cases only, left out while every click re-asks the model.
- **A drill** inside a tile (a hierarchy asked level by level with the filters of the path) and **drill to another dashboard**.
- **Automatic re-asking at the grain** (the engine choosing a second question for a total): the author draws every dataset.
- **Pivots of the model** (`columns`) as a dataset's shape; the element's matrix does it over the rows.
- **Lineage nodes** for reports and dashboards, a **consumers table**, a **pinning of a dashboard to a version**.
- **A group as recipient** (an address that stands for a list of people whose rights are known) and **a recipient entitled by hand**.
- **Time intelligence in the report language** (the functions that stay «models only»).
- **Row-level security on datasources** read directly (`semantic-models.md`).
- **The AI comment** of a dashboard (`ai-comment.md`): it reads the numbers of the person who opens, so it follows their rows; the
  piece that touches it is a test in piece 6, not a feature.

## Open questions for the owner

1. **Share links and embeddable links on a model with row rules: refuse?** A link reads with its creator's rights for someone who is
   not a user, so the rules have nothing to say. Recommendation: **refuse** (at creation, and in the tiles if the model later gets
   rules), as decision 3 does for a recipient with no account. The alternative is to let the creator with `*` on every rule share
   (they are consciously giving their view), which is an exception worth deciding explicitly.
2. **Publishing a model that breaks consumers: warn or block?** The publish dialog lists the dashboards and reports that use a measure
   being removed or made non-additive. Recommendation: **warn and publish** (a model's author must be free to fix a model, and the
   tile says what is wrong), with the list for the author to act on. Blocking would make a model that many read impossible to correct
   without finding every author first.
3. **A recipient the scheduler named whose address is not a user** (a shared mailbox, a client): refused for a model with rules, as
   decided. Do you want, later, a way to say that an address stands for a **group of Tabularia** (so a team mailbox can receive a
   send, entitled as that group)? Recommendation: **not now**; it is a new object with its own governance, and the refusal is the safe
   default.
4. **The refusal names the recipient's address and the attribute** (never a value). It tells the scheduler that this person has narrower
   rights, which the scheduler typed the address of but may not otherwise know. Recommendation: **name the addresses** (the scheduler
   needs to know whom to remove); the alternative is a count only, at the price of a message nobody can act on.
5. **A dashboard on the draft of a model for the model's editors** (to try a new measure on a tile before publishing). Recommendation:
   **not in the first version**: the draft is read with the editor's own rights and would give two people two different dashboards;
   the model's Question tab is where a draft is tried. It can come later as an explicit «preview on draft» in the designer only.
