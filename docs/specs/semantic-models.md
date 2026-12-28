# Spec: semantic models

Status: approved by the owner; implemented in 1.5.4 as a preview, switched off by default. Decided with the owner on 2026-12-12:
our own format (no external standard), live or materialized, a key that is not unique
warns and does not block, measures are aggregates only, the materialized table is a
datasource in Explore, it is refreshed by a flow group cell, its own schedule and a button.
Then: every engine that matters (ClickHouse first), not DuckDB alone; a question reads with
the model's authority, not the asker's; row-level security lives in the model, with its
permissions in a datasource.

## Objective

A person describes once **what the data means**: which table holds the facts, which tables
describe them (customers, products, the calendar), how they join, which measures exist
(«Ricavi», «Margine %», «Clienti distinti») and how the attributes nest (Anno → Trimestre
→ Mese). That description is **a semantic model**, an object of a folder like a flow or a
SQL script: saved with its versions, found in Explore and in the search, shared through
the folder's permissions.

A model is then asked questions in its own terms — «Ricavi e Margine % per Regione e
Anno» — without writing a join or a GROUP BY, and gives the same answer to whoever asks (within
what the model's row rules let each person see).
It runs in one of two modes, the author's choice:

- **Live** (ROLAP): every question is compiled to one SQL query over the published
  datasources the model names, joins included.
- **Materialized** (MOLAP, first form): the joined table — the facts with every attribute
  of their dimensions, at the facts' grain — is written as **a datasource in Explore**, and
  refreshed on a schedule, by a flow group cell or by hand. Questions then read that one
  table. Being a parquet datasource, it is already usable by reports, dashboards, flows,
  data APIs and the assistant as any other.

This spec covers the backend and the **model designer** (the page where a model is built
and tried). The consumers that ask a model in its own terms (dashboards, the XMLA
endpoint, data APIs, the assistant) come later, each with its own spec.

## Decisions

- **One format, ours.** A model is JSON in the shape below, versioned with the model. No
  external semantic standard is read or written.
- **One compiler, in the engine.** The measures are written in the report formula
  language, which lives in Python (`app/reports/expressions.py`, `app/reports/sql.py`).
  The engine compiles a question with them; the gateway never parses a measure. There is
  no third implementation of the language (Go stays out of it, the frontend keeps its
  mirror `reportExpressions.ts` for completion and early errors only).
- **Every engine that matters, ClickHouse first.** Nearly every installation runs on
  ClickHouse (external, or chDB: the same operations), then BigQuery and DuckDB; a model
  runs on all of them, on the engine the installation (or the model) chooses. Polars is
  left out: a model there answers that it needs another engine. How: see «Compiling».
- **Joins are many-to-one, from the facts outwards.** Every other table joins to a table
  already in the model (a star or a snowflake: customer → region is fine), by one or more
  key columns, as a LEFT JOIN: a fact row whose key finds nothing keeps its measures, with
  empty attributes. No cycles, one path between two tables. The one exception is a join the
  author marks `many` (a bridge table, see «Roles and many-to-many: what was decided»); a
  table may be on the canvas more than once, each time in a role of its own.
- **A key that is not unique warns.** When a dimension's key has duplicates the join
  multiplies fact rows and inflates sums. The model is still saved and still answers; the
  designer and every answer carry a warning naming the table, the key and how many keys
  repeat. The check runs on demand in the designer, at every publish and at every
  materialization (it scans the dimension table), not at every question: an answer
  carries the result of the last check.
- **Measures are aggregates.** A measure is an expression whose every field sits inside
  an aggregate: `SUM`, `AVG`, `MIN`, `MAX`, `COUNT`, `COUNTDISTINCT`, `SUMIF`, `COUNTIF`,
  and arithmetic and functions around them (`SUM([sales.amount]) - SUM([sales.cost])`,
  `ROUND(100 * … / …, 1)`, `IF(COUNT() > 0, …)`). Not allowed: `FIRST`, `LAST` (a model has
  no row order), `ROWNUMBER`, `LOOKUP`, `PAGE`, `PAGES`, `REPORT`, `PARAM`. A measure may
  use another measure by its name (`[Ricavi] - [Costi]`), expanded before compiling,
  without cycles. Time intelligence is here as `PREVIOUSYEAR`, `YTD` and their nesting `PREVIOUSYEAR(YTD(…))` (below).
  What a measure may also do is look outside its cell with `TOTAL`, `PERCENT`, `UNFILTERED`,
  `RUNNING`, `PREVIOUS`, `PREVIOUSYEAR` and `YTD` (the next paragraphs; the whole design, with the
  tests and what was left out, is `docs/specs/semantic-measures-context.md`).
- **Measures that look outside their cell: `TOTAL`, `PERCENT`, `UNFILTERED`.** Their first
  argument is a measure (an aggregate with arithmetic around it, or another measure's
  name), the others are attributes of the model in quotes. `TOTAL(m, "A", …)` is `m` over the
  rows the question lets through, grouped by the named attributes only (all the rows with
  none); `PERCENT(m)` is the cell's `m` over `m` of its parent (the group without the last
  attribute of the rows, the columns kept), as a fraction, and `PERCENT(m, "A")` is
  `m / TOTAL(m, "A")`; `UNFILTERED(m, "A", …)` is the cell's `m` with the question's filters
  taken off (those on the named attributes or their date levels, all of them with no name; the
  filters on the question's own attributes stay). They are computed by a **branch of the
  chain**, the same chain at another grain or over other rows joined back to the cells on
  their keys (NULL keys included), so they are right for every measure (`TOTAL([Clienti])`
  of a distinct count is the distinct count of all the rows, not the sum of the cells). The
  row rules of the asker are in every branch, always (not
  even `UNFILTERED` takes them off); a branch never sees `limit`, so a share over a
  truncated answer is a share of the real total. Two functions with the same context (the
  same kept attributes and the same filters left out) share one branch, a context equal to
  the cell's own is no branch, and a question may have at most 6 contexts. They are for
  measures (not for calculated attributes), one level deep (no `TOTAL(PERCENT(…))`, no
  `SUM(TOTAL(…))`), and `TOTAL` and `UNFILTERED` are for models only (a report refuses them).
  An aggregate table answers a question with them only when it covers the main chain and
  every branch (a `COUNTDISTINCT` branch needs exactly the aggregate's grain). The check
  refuses a name that is no attribute (with the closest name), a `PERCENT` of something that is
  not a number, and a nesting; the question refuses a name it does not group by.
- **Measures that work in the order of the answer: `RUNNING`, `PREVIOUS`.** Same arguments
  (a measure, then attributes in quotes), the meaning the reports give them, and no branch, no
  read more: they are **window columns**, `compute`s over the rows already grouped (after the
  `group_by` and the branches' joins, before the `sort` and the `limit`), in the order of the
  answer, which is the question's `sort` and then its attributes ascending, NULLs last (a unique
  order, no tie is broken by the engine). The group they restart at is the parent of the cell
  (the group without the last attribute of the rows), or the named attributes, and always each
  combination of a pivot's columns (the rows run down once for each column); a name the
  question does not group by is refused. `RUNNING(m)` accumulates the **parts** of `m` (a sum,
  a count, a minimum, a maximum; an average is its sum and its count, as an aggregate table
  holds it) and computes `m`'s arithmetic over them, so a running ratio is the ratio of the
  running sums and a running average the running sum over the running count; it is refused for
  a measure with `COUNTDISTINCT` («RUNNING cannot add up «Clienti»: it counts distinct values
  …») and for a semi-additive one («RUNNING cannot run over «Giacenza»: it is semi-additive …»),
  because their parts cannot be added. `PREVIOUS(m)` is the finished value of `m` on the row above
  in its group (the row of the answer, not the previous period), NULL on the first, for every
  measure. A question cannot sort by a measure that uses either («the answer cannot be sorted by
  «Cumulato»: it runs over the order of the sort»); sorted by a measure descending, `RUNNING` is
  a Pareto's cumulative. A `limit` cuts the end of the order, so every row shown has its complete
  value. At most 8 window columns in a question (the sums, counts, extremes and rows above they
  need, shared between measures). Over a bridge a running value adds the groups' cells, a fact
  row in two groups counting in both, as the sum of the groups does. An aggregate table holds
  their parts and answers them when it covers the question; the wide table answers as the tables.
  In a pivot they run over the answer's long form (one row for each cell that has data): a cell the pivot shows empty
  (Sud with no 2025) is no row, so its `RUNNING` is empty and the `PREVIOUS` of Sud's 2026 is Sud's 2024, the row above
  in the long form, not the empty cell of 2025. Window texts order with a NULL flag key first
  (`CASE WHEN c IS NULL THEN 1 ELSE 0 END ASC, c`), not `NULLS LAST`, which BigQuery's text loses on the windows of aggregates, and a
  float key is partitioned by its text (BigQuery does not partition by FLOAT64).
- **The same period a year earlier: `PREVIOUSYEAR(m)` and `PREVIOUSYEAR(m, "Date attribute")`.** `m` over the
  rows one year before the cell's period, shown on the cell. It is a **branch** like `TOTAL`'s, with the date moved:
  the question's filters on the date attribute (any level, or the date) are written one year earlier as
  constants (the year level minus one, a day or a date the same day a year before, a week 364 days before, a
  quarter or a month unchanged; a value that is the 29th of February becomes the 28th, the only approximation),
  the rows with no date are left out (they have no year before and must not meet the cell that has none), the
  branch is grouped by the question's own grain **unshifted**, and then (on the grouped rows, cheap) the date's
  keys are moved **forward**: the year level plus one, a day or the date itself by `DATE(YEAR(d) + 1, MONTH(d),
  DAY(d))`, a week by 364 days, a quarter or a month as they are; the branch's rows are joined to the cells on
  those keys (NULL keys null-safe, as always). Moving the levels after the grouping, not the rows' dates before,
  keeps 29 February in its month, quarter and year (2025 compares with the year that holds it), while the cell
  of the day 2024-02-29 itself has NULL for its year before (2025-02-29 does not exist) and the day 2025-02-28 compares
  with 2024-02-28 alone. No cell is invented: a year with no row a year before gives NULL, not 0, and a cell that
  existed only a year ago is not added. The change on the year before is a division written by whoever needs
  it (`[Ricavi] / PREVIOUSYEAR([Ricavi]) - 1`, NULL on a zero or empty denominator). The date is the one
  attribute with `dates` on that the question uses (levels in the rows or filters), or the one the second argument
  names (needed when the question uses two: a date that is only filtered «not empty» or by month is not a second one). The question
  must **know the year**: the rows have the year, the day, the date or the week (an open filter such as `>= 2025` is then right,
  the cell's own year is in the rows), or, with none of them, a **closed** filter on the date: `=`, `in`, `between`, or a start AND an end
  (`>=` with `<=` or `<`, on the year, the day, the week or the date). A start or an end alone is refused («close the period»): moved back a
  year its other end stays open and the current year would come in as the year before. Months or quarters of every year together are
  refused, and so is a date-time grouped by itself («ask its day level»), a question with no date at all, and a **week used together with
  the days or the date** (rows or filters): the week goes back 364 days and the day to the same day, so the two would not agree
  (a week with the year, the quarter or the month is fine). The sentences are those of
  `docs/specs/semantic-measures-context.md`. A filter on the month or the quarter says nothing of the year and
  stays. **29 February in a filter** goes where its operator keeps its meaning (the year before has no 29th): `<`, `>=` and the first end of
  `between` to 1 March, `=`, `in`, `<=`, `>` and the second end to 28 February, `!=` and `not_in` lose the value (there is no day to leave out).
  A filter on an attribute that is **not a level of the date** but is made from it (an attribute calculated from the date's column, or another
  attribute of a calendar table the date lives in) is not moved: it stays as written in the year before, which may then be empty; the answer's
  `warnings` say so («previous_year_filter_not_moved») and name the level to filter on instead. It is right for every measure (a distinct count, an average, a semi-additive stock: the stock of the last day with data of the
  year before), shares a branch with every other `PREVIOUSYEAR` of the question (one read, however many
  measures), counts as one of the six contexts, and is never the cell's own context. An aggregate table answers when it covers
  the main chain, which covers the branch (the same attributes and filters, other constants; a distinct count only at the
  aggregate's exact grain). Models only (a report refuses it), for measures (not calculated attributes), one level deep (the only nesting is
  `PREVIOUSYEAR(YTD(…))`, below).
- **The year to date: `YTD(m)` and `YTD(m, "Date attribute")`.** `m` over the rows from 1 January of the cell's year to the end of
  the cell's period (the finest date level of the grain: quarter, month, day or the date); the calendar year, a fiscal year is not
  here. It is a **branch** like `PREVIOUSYEAR`'s but with no move, and a window in it: the question's filters on the date attribute that
  are **finer than the year** are not applied to the accumulation (the question may show March only, and March's year to date still
  starts in January): a filter on the date or the day becomes the filter on the **year** level that keeps the rows it could reach
  (`= 2026-03-05` or `between 2026-03-01 and 2026-03-31` are `year between 2026 and 2026`, `<= 2026-03-31` is `year <= 2026`, `>` and `>=` are
  `year >=`), one on a quarter, a month or a week goes, one that reaches no year in particular (`!=`, `not_in`, «empty», «not empty») goes,
  one on the year stays; the other filters and the row rules stay as they are, and the rows with no date are left out (no date, no year to
  date: the cell of NULL has NULL). The branch is grouped by the question's own grain, and on the grouped rows each aggregate of the measure
  (an average as its sum and its count, as `RUNNING` has it) is accumulated by a window over the **parts**, partitioned by the cell's other
  keys (a pivot's columns included) and by the year, in the order of the date's levels, quarter, month, day, the date, ascending; the
  measure's arithmetic runs over the accumulated parts (a ratio is the ratio of the running sums), and the result is joined back to the
  cells on the null-safe keys. The window runs over the groups of the year that have rows: a month with no rows adds nothing, which is
  exact, and a sum of NULLs only stays NULL until a value comes. The **year** is the grain's `year` level; with the day or the date in the
  grain and no year, `YEAR(…)` of it, computed on the grouped rows; with neither (months or quarters only) the year the question's filters fix
  (`year =`, a one-value `in`, `between` the same year twice, or a date or day filter that reaches one year only), which every row of the
  branch is in. Refused, naming the measure: a distinct count or a semi-additive aggregate in `m` (as `RUNNING`: the values of two months
  overlap, a stock is not added), a question with no level finer than the year («with the years alone the year to date is the year itself»),
  a **week** (a week can belong to two years), months or quarters of every year together with no year fixed, no date and two dates (the sentences
  of `PREVIOUSYEAR`, said for `YTD`). A `limit` does not touch the branch: every line shown has the year to date of the data. The measure is not
  a window of the answer, so the answer can be sorted by it. It shares a branch with every other `YTD` of the same date in the question, counts as
  one of the six contexts, and an aggregate table answers it when it covers the main chain and has the year in its grain (a level or the date),
  with the parts the aggregate holds; a distinct count is refused whatever the grain. Models only (a report refuses it), for measures, one level deep.
  An attribute of the grain that is made from the date (calculated from its column, or another attribute of the calendar table it lives in,
  such as a month's name) does not break the accumulation: it is left out of the partition and ordered after the date's levels. A **filter**
  on such an attribute is not widened (it does not know the date): it stays in the branch and cuts the accumulation to its rows, and the
  answer's `warnings` say so («ytd_filter_kept», next to «previous_year_filter_not_moved») and name the level to filter on instead.
  The window columns of the branches count toward the cap of eight with those of `RUNNING` and `PREVIOUS`.
- **The year to date of a year ago: `PREVIOUSYEAR(YTD(m))`**, the only nesting of two context functions: the year to date as it was at the same
  point of the year before (`m` over the rows from 1 January of the year before to the same period a year earlier; with rows `Year, Month`
  and the year 2026 in the filter, January shows what the year had on 31 January 2025, March the same as February when March 2025 has no row).
  The argument of `PREVIOUSYEAR` must be the `YTD` call itself, or a measure that is one (`PREVIOUSYEAR([Da inizio anno])`), not arithmetic
  around it; both may name the date attribute, and if both do it is the same one. The branch is the year to date's over the question's filters
  **moved back a year and then widened to the year** (row rules always inside), grouped at the question's grain. Because a period with no rows a
  year ago must still carry the year's accumulation up to it, the branch is not joined to the cells: it is joined **in full** (the engines'
  `full` join, on the null-safe key pairs, which both sides name alike so that the join fills them whichever side a period is on) to the
  **grid of the cells** (the question's own chain, its filters and row rules, no `limit`, the rows with no date out), the window accumulates
  the parts over that grid, per year and per the other keys (a pivot's columns included, an attribute made from the date not a key, as in `YTD`),
  and only the rows that come from a cell (a flag column) are kept: a period that existed a year ago and not now is not added, and the `limit`
  cuts neither the branch nor the grid. The year before is grouped without the attributes made from the date (their value of a year before is another one: the
  weekday of the same day), so the grid and the join back go by the other keys only. The cells' date keys are written **a year back** in the
  grid (the year level minus one, a day the same day a year before) instead of the branch's keys a year ahead, so that the rows of 29 February stay in the accumulation of the year before: the
  cell of the day 29 February has no year to date a year ago (NULL), and the 28th of February of the next year does not include the 29th. The
  rules for the year, the week, the distinct counts and the semi-additive measures, the warnings for filters on attributes made from the date
  (one warning for the two, `previous_ytd_filter_kept`: the filter is applied as it is to the year before and to its accumulation), the aggregates (covered when `YTD` is), and the wide table are those of `YTD`
  and `PREVIOUSYEAR`; it counts as one context and its windows count toward the eight. Every other nesting is refused as before.
- **Who does what, through the folder.** VIEW on the model's folder opens the model, reads
  its definition and asks it questions; EDIT saves, publishes, renames, moves, duplicates,
  deletes it; RUN materializes it now and sets its schedule. Administrators see every
  model.
- **A question reads with the model's authority.** The model is the governed way in:
  whoever has VIEW on it asks questions without reading its tables directly — one gives
  people the model, not the tables. The authority is that of **whoever published the
  version** (`published_by`), checked again at every question: if they no longer read a
  table the model uses, the model answers that it must be published again by someone who
  does, naming no table the asker cannot see. Questions on the **draft** (the designer,
  EDIT only) read with the asker's own rights: whoever builds the model sees only what
  they may read. Row rules (below) then decide which rows each asker sees.
- **The materialized table is written with the authority of the schedule's owner** (as a
  SQL script's or a flow's output) and lives in the folder the author chose. Whoever reads
  that folder reads the table directly, bypassing the model: the designer says so, and a
  model with row rules may write only where every reader sees every row (see «Row rules»).
- **Draft and published.** Editing changes the draft; publishing freezes a version and
  points the model at it. Questions from consumers, schedules and cells use the published
  version; the designer asks the draft. A model never published is asked only in the
  designer.
- **Every question is audited** (`semantic_model.query`), with the measures, attributes,
  filters and the datasources read, as a SQL script's run.

## The model

```json
{
  "format": 1,
  "facts": {"alias": "sales", "datasource_id": 41},
  "tables": [
    {"alias": "customer", "datasource_id": 12,
     "join": {"from": "sales", "on": [["customer_id", "id"]]}},
    {"alias": "region", "datasource_id": 13,
     "join": {"from": "customer", "on": [["region_code", "code"]]}},
    {"alias": "calendar", "datasource_id": 9,
     "join": {"from": "sales", "on": [["order_date", "day"]]}}
  ],
  "attributes": [
    {"name": "Cliente", "table": "customer", "column": "name"},
    {"name": "Regione", "table": "region", "column": "name"},
    {"name": "Fascia", "table": "customer",
     "expression": "IF([customer.age] < 30, \"Giovani\", \"Adulti\")"},
    {"name": "Data ordine", "table": "sales", "column": "order_date", "dates": true}
  ],
  "hierarchies": [
    {"name": "Geografia", "levels": ["Regione", "Cliente"]},
    {"name": "Calendario", "levels": ["Data ordine.year", "Data ordine.quarter", "Data ordine.month"]}
  ],
  "measures": [
    {"name": "Ricavi", "expression": "SUM([sales.amount])", "format": "#,##0.00 €"},
    {"name": "Costi", "expression": "SUM([sales.cost])", "format": "#,##0.00 €"},
    {"name": "Margine %", "expression": "ROUND(100 * ([Ricavi] - [Costi]) / [Ricavi], 1)",
     "format": "0.0\"%\""},
    {"name": "Clienti", "expression": "COUNTDISTINCT([sales.customer_id])"}
  ],
  "mode": "live",
  "materialized": {"name": "Vendite — modello", "project_id": 4}
}
```

- `alias`: letters, digits and `_`, unique in the model; it is how measures name columns,
  `[alias.column]`. Column names are those of the datasource as published.
- `datasource_id`: a datasource of the catalog. The model follows the datasource (a new
  version of it is read as it comes); removing a column a model uses makes the model's
  check fail with the measure or attribute that names it.
- `join.on`: pairs `[column of "from", column of this table]`; several pairs = a compound
  key. `join.many` (optional, a boolean): the table has many rows for one key of the table it
  joins from, a bridge (see «Roles and many-to-many: what was decided»).
- `attributes`: what a question groups and filters by. A column, or a row-level
  `expression` (no aggregates) over the columns of its `table` and the tables on its join
  path. Names are unique across attributes and measures. `description` and `hidden`
  (kept for hierarchies and filters, not offered alone) are optional on every item.
- `attributes[].sort_by` (optional, a text of at most 300 characters): the attribute (or the date level of a
  date attribute, `Data.month`) of the **same table** the groups of this one come out in the order of; not the
  attribute itself, and one that has none of its own (no chain). The gateway checks it in a second pass, once
  every attribute is known, at `attributes[i].sort_by`; the engine's check adds that an attribute beyond a
  `many` join has none. How it is compiled and what it covers: docs/specs/semantic-measures-context.md,
  «Format: `sort_by` on an attribute».
- `dates: true` on a date or timestamp attribute adds the levels `Anno`, `Trimestre`,
  `Mese`, `Giorno` (and `Settimana`), named `<attribute>.<level>`, in the person's
  locale for display and stable internal keys (`year`, `quarter`, `month`, `day`, `week`)
  in the JSON.
- `hierarchies`: ordered levels, each an attribute (or a date level). They are navigation hints:
  the Question tab of the designer drills down them (see «Columns, and hierarchies in the
  question»); a question may group by any attributes. A level that is `hidden` is not offered alone
  in the Question tab's list, but it is asked through its hierarchy, and the engine and the gateway
  answer a question that names it like any other (hidden is not secret).
  A date (`dates: true`) gets its own hierarchy in the designer when it becomes one: named as the
  attribute, levels `<name>.year`, `<name>.month`, `<name>.day`; an ordinary hierarchy from then
  on, that goes with the date's levels when the attribute stops being a date. A date that has none
  (a model made before) offers a button that adds it. Nothing of this is in the gateway or the engine.
- `aggregates`: `[{"name": "…", "grain": ["Regione", "Data ordine.year"]}]`, the model summed at a grain, written by
  the run of a materialized model and read by the questions it can answer (see «Aggregates»).
- `auto_aggregates`: true when the run also chooses and writes aggregates by itself
  ([semantic-model-paths.md](semantic-model-paths.md)); absent means no. Only for a materialized version.
- `measures[].format`: the report formats; `description`, `certified` (a badge, set by
  whoever has EDIT) optional.
- `mode`: `live` or `materialized`. `materialized` holds the output's name and folder;
  the datasource it writes is remembered on the model (`materialized_datasource_id`).
- `engine` (optional): `duckdb`, `chdb`, `clickhouse` or `bigquery`, the engine every question of the version, its check
  and its runs are computed on, for whoever asks; absent, the installation's default (past Polars, the first other usable
  engine). An engine the administrator turned off is refused (422, with the engines that can be used), never swapped for
  another; the designer keeps showing it, said turned off. Polars is not accepted: its formulas are not SQL.
- `diagram` (optional): where the designer draws each table on its canvas,
  `{"positions": {"<alias>": {"x": 120, "y": -40, "w": 320}}, "loose": [{"alias": "calendar", "datasource_id": 9}]}`.
  It is layout only: the engine ignores it, and moving or widening a card, or putting a table
  on the canvas without joining it, changes no answer. The gateway accepts nothing else in it.
  `positions` holds only aliases of the model's tables or of loose tables (a position for a
  table that is not on the canvas is refused, and the designer drops the positions of the tables
  it removes), finite numbers for `x` and `y` whose absolute value is at most 1,000,000, an
  optional `w` (the width the person gave the card, a finite number from 120 to 2000; the
  designer keeps it between 200 and 640), and no more entries than the model may have tables.
  `loose` lists the tables that are on the canvas and not in the model: each is
  `{alias, datasource_id}`, with an alias that follows the same rules as a table's and is used
  by no table of the model and no other loose one, and a datasource id that is a positive whole
  number; at most as many as the model may have tables. A loose table is read by nobody: no
  question, check or run sees it. A model without positions is laid out by the designer itself.

The gateway checks the shape (aliases, joins forming a tree, unique names, the datasources
exist and are readable by the editor); the engine checks the expressions (fields that
exist, aggregates only, measure references without cycles) and returns errors by item,
which the designer shows next to the item.

## Row rules

Row-level security lives in the model: it is the one place every question goes through, and
the place where the query is written by us.

```json
"row_rules": [
  {"attribute": "Regione", "permissions": {"datasource_id": 77,
   "who": "utente", "value": "regione"}}
]
```

- **The permissions are a datasource** of the catalog (fed by hand or by a flow, from an
  HR registry for instance), with a column naming **who** — a user (login or e-mail) or a
  group of Tabularia — and a column with **an allowed value** of the attribute. A row
  whose value is `*` means «every value».
  The two columns are different ones: a rule whose `who` and `value` name the same column is refused when the model is checked.
- **The rule is a semi-join added to every question**: `WHERE <attribute> IN (SELECT value
  FROM permissions WHERE who IN (<the asker>, <the asker's groups>))`, or nothing for
  whoever has `*`. A semi-join, not a join: no rows multiplied, no columns added. Several
  rules are ANDed. The attribute may be on any table of the model (Regione on the region
  dimension filters the facts through the joins).
- **Groups named like an e-mail are not sent.** The permissions' `who` is matched with the asker's login, e-mail and groups,
  as one list. With single sign-on, groups are made from whatever the identity provider says, so a group called
  `ceo@azienda.it` would give its members the rows of the person of that e-mail: the gateway does not send to the engine
  any group whose name contains `@`. (A group of that name cannot be used in a rule.)
- **Closed by default.** Whoever is not in the permissions sees no rows (the answer says
  «nessuna riga visibile per te in questo modello», not an error). Administrators follow
  the rules as everyone else; the designer lets an EDITor ask «as» a user or group to try
  the rules, audited.
- **The same on both modes.** On a materialized model the wide table keeps the attribute's
  column and the semi-join is applied when it is asked: the permissions are never baked
  into the table, and a change to them holds at the next question, without a new run.
- **The materialized table and the rules.** Read directly (a flow, a report, a notebook),
  the table has no rules. So a model with row rules writes its table only into a folder
  whose readers all have `*` on every rule; otherwise publishing a materialized version or
  running is refused, naming who would see too much. The check runs again at every run
  (readers and permissions change).
  **Decided with the owner on 2026-12-16 («protected datasource»).** The folder check is no longer the only guard: the table is
  a **protected datasource**, a state derived and never stored (it is the `materialized_datasource_id` of a model whose
  published version has row rules). Whoever reads it directly, on any road (the preview of Explore, a flow, the dataset of a
  report or a dashboard, a SQL script, a notebook, a copy of it, a data contract, the model of another model), must have `*` in
  the permissions of every rule, computed as the folder check computes it, asked of the engine at every read (kept for ten
  seconds at most). Administrators follow the same rule. A run the check refuses leaves the old table where it is, readable
  only by those who have `*`. A share link and a notebook app never read it (nobody is there to ask), the AI assistant does
  not read it, and a data API does not serve it. The single point of the key-based reads is `objects.ensureKeys`; the others
  are `reports.ReadableDatasource`, `sqlscripts.ReadableDatasources`, `semanticmodels.Resolve` and the routes that copy or
  check a datasource.

  Added after the review of the same day. **Saved Python/R scripts** (their inputs), **notebook apps** (the list and the read
  of datasources) and the **SQL datasets of a link, an app or a send** (the catalog hides every protected table there, whatever
  star the author has) follow the same rule. A **Pushmail** never sends the table: not as an attachment, nor through a report or
  a dashboard that reads it (refused at the save and at every run, the recipients are not asked). The **dbt export** and the
  **contracts' reports** (samples of the rows) refuse it. A **model in the trash** keeps protecting its table from everybody
  (decided: the table is not moved to the trash with the model, which would reach the references that keep a datasource in
  place; protection ends when the model is gone for good, and the table is then an ordinary datasource of its folder). The set
  of protected tables is kept in each gateway for five seconds (its own writes drop it at once), so that a read costs nothing
  where no model with rules has a table. **For an administrator the protection is a barrier against accidents, not a security
  boundary**: they can change the model or its permissions, and the aggregate files a run writes beside the table
  (`semantic/<id>/…`) are reachable by key by whoever may read them as an administrator does.
  The set holds the model's current table, **every table a run of it wrote** (a new version that renames the table or
  moves it leaves the old one protected), and the table of a model in the trash. The Python services (the assistant and MCP,
  the AI comments of reports and dashboards, the SQL tools, the flow assistant's previews) have nobody to ask for the star:
  they refuse a protected table to everybody, administrators included. The tables of a model's runs stay protected while the model is in the trash too (the trash remembers which runs were its). A table a run of the model wrote once stays protected even if a flow of its own writes it again later with the same name: the rule errs by closing too much. The set is read as the pairs (model, table), never run by run, so it costs the same after years of scheduled runs.
- **Who can change the permissions decides who sees what.** The designer shows who can
  write the permissions datasource and warns when its folder is more open to writing than
  the model's. Its reads by the model are with the model's authority, so askers need not
  read it.
- **No answer of one person is served to another**: answers are not cached across askers
  (a cache, if any, keys on the rules' resolved values).
- Later consumers (dashboards, scheduled reports, e-mails, data APIs, the assistant) must
  ask as the person who will see the answer; each of their specs says who that is.

## Asking a question

`POST /api/semantic-models/{id}/query`

```json
{"measures": ["Ricavi", "Margine %"],
 "attributes": ["Regione", "Data ordine.Anno"],
 "filters": [{"attribute": "Data ordine.Anno", "op": "in", "values": [2025, 2026]},
             {"attribute": "Regione", "op": "not_in", "values": ["Estero"]}],
 "sort": [{"by": "Ricavi", "direction": "desc"}],
 "limit": 1000,
 "version": "published"}
```

- `filters` on attributes: `=`, `!=`, `in`, `not_in`, `<`, `<=`, `>`, `>=`, `between`,
  `is_null`, `not_null`; ANDed. Values are parameters, never pasted into SQL text.
- `columns` (optional): attributes whose values become columns (see below).
- `limit`: at most 10 000 rows (the designer asks 1 000); the answer says when more
  groups existed. With `columns` it counts the rows of the wide answer.
- `version`: `published` (default) or `draft` (EDIT only).
- The answer: `columns` (name, kind, format), `rows`, `truncated`, `warnings` (keys that
  repeat, from the last check), `sql` (the compiled query, for the designer's «Mostra
  SQL», only with EDIT), `datasources` read.

The gateway resolves the tables (with the model's authority, or the asker's on the
draft) and the asker's row rules (the asker's login and groups), and sends the engine's
`semantic` operation like a SQL script's catalog chain (`/tasks/preview`):
`{"type": "semantic", "params": {"model": …, "question": …, "rules": …, "tables": {alias:
{"source": {bucket, key}}}}}`. Only the `tables` the gateway resolved can be read, the
permissions datasource among them.

### Columns, and hierarchies in the question

`"columns": ["Canale"]` spreads the values of those attributes into columns, as the flows' pivot
does, with the same standard (`MAX_PIVOT_COLUMNS`, `pivot_label`, the cross-engine rules of
`backend/app/engine/operations.py`):

- At most 500 distinct combinations of the columns' values (those that exist, with the
  filters and the asker's row rules applied); more is an error that says so.
- A column is named by its combination's label: a NULL is `null`, a condition `true` or `false`,
  a date its ISO text, several attributes are joined with `_`; the columns come in the order of
  their labels' text. With one measure there is one column for each combination, with several one
  for each (combination, measure), named `<label>_<measure>`. A name that two columns would share
  (with an attribute of the rows too) is an error.
- The measures are computed at the grain of rows × columns as any question is, so the semi-additive
  measures, the row rules and the materialized table behave as they do without columns; a
  combination that a group of rows has no row for is NULL, whatever the measure.
- An attribute is in `attributes` or in `columns`, not both; columns need at least one measure; the
  `sort` names attributes of the rows only (a sort by a measure or by a column is refused). With no
  attribute in the rows the answer is one row.
- `limit` counts the rows of the answer (the groups of rows); `truncated` says that more existed.
  The engine reads the answer «long» (one row for each group × combination) cut at `limit` × the
  combinations, at most 200 000 rows, and spread into at most 1 000 000 cells (groups × combinations ×
  measures): a question that would need more gives the whole groups that fit, with `truncated`.
- The columns follow the values of the combinations (a month 2 before a month 10, each attribute in
  turn), NULL last. Two combinations with the same label (a NULL and a text `null`) are an error.
- In the answer, each column that holds a measure for a combination has `pivot`:
  `{"attributes": [...], "values": [labels of the combination], "measure": "<measure>"}`, with the
  measure's `kind` and `format`, to draw a header of two lines. The other keys of the answer are as
  without columns.

The gateway only passes `columns` on (bounded as `attributes` are: 200 names of 300 characters)
and writes them in the audit entry; `/semantic/compile` of a question with columns gives the chain
at the grain the pivot is made from.

**The hierarchies** are the model's, and the question asks for plain attributes; the Question tab
makes them a way to go down. A hierarchy dragged to the rows (or added with its button, or Enter)
puts its first level there, and that is all the question knows of it. In the answer a value of that
level opens: its row stays where it is, with its numbers, and the rows of the next level come under
it; pressed again it closes. Any number of rows are open together, each level opens the next, the last
one goes no further, and so does the one above a level that is spread in the columns.

- **The rows under a value are a question of their own**, asked as any other: the attributes are the
  levels the row has a value of and then the next level, last; the same measures, columns, version and
  «ask as»; and as filters the person's own, the values on the way down (`level = value`, a NULL as
  `is_null`, the value as the answer gave it) and the value of every other attribute of the row. Those
  values are in the attributes too because `UNFILTERED(m)` takes off the filters on what is not grouped
  by, and a name in `TOTAL(m, "A")` must be grouped by; with the next level last, the group above of
  `PERCENT` and `RUNNING` is the row opened. A `TOTAL(m)` is of the rows of that value, not of the whole
  question, and it is said under them. Nothing is worked out in the page from the rows on
  screen: an average, a ratio, a distinct count or a semi-additive measure does not add up. With two
  hierarchies in the rows, a row opened along one opens along the other.
- **The order goes down with them**: a sort by the hierarchy's level is by the next level, a sort by a
  measure stays; otherwise the usual order. With columns, the rows go under the combinations of the
  answer above; one they do not have is empty.
- **One at a time.** The gateway has one place for the questions of a person to a model, and a new one
  stops the one running: the values opened are asked in line, after the question of the page. «Stop»
  stops them all.
- **What is open is state of the answer.** It is not in the question, nor in a dataset made of it. When
  a filter, a measure, a column, the sort, the version or «ask as» changes, the values that the new
  answer still has stay open and are asked again after it; until then their rows are dimmed (or gone,
  when they were of another version or another person). When the rows change, everything is closed.
- A value that fails says so under its row, with a way to try again; the table stays. A value with more
  than the question's `limit` rows says that there are more. With changes not saved, nothing is opened
  and the row says why. «Show chain» is of the question made last, and says of which row.

The engine sees none of this.

## Compiling

In the engine (`app/semantic/`), a question becomes **a chain of the flows' own
operations**, run by the chosen engine as a flow's chain is:

1. The tables needed: those of the fields in the chosen measures, attributes, filters and
   row rules, plus every table on their join paths to the facts. Each is read with its
   columns renamed `alias.column`.
2. `join` (left, on the key pairs) for each of those tables, from the facts outwards.
3. `compute` for the calculated attributes, the date levels and the arguments of the
   aggregates that are expressions (`SUMIF(cond, x)` becomes a column `IF(cond, x,
   NULL)` summed).
4. The row rules' semi-joins and the question's filters (`filter`, values as literals the
   engine quotes, never text pasted by the person).
5. `group_by` the attributes with the aggregates (`sum`, `mean`, `min`, `max`, `count`,
   `n_unique`).
6. `compute` for the arithmetic around the aggregates: a measure is computed **after**
   grouping (`Margine %` is a ratio of sums, not an average of ratios).
7. `sort`, `limit` (`limit + 1`, to know whether more groups existed).

Steps 2, 4, 5 and 7 are the operations the engines already run with one meaning (the
cross-engine data standard): a join, a group or a sort gives the same result on every
engine. What is new is only the text of `compute`: the formula translated into the
engine's dialect. It is translated by the report translator (`Translator`, which writes
DuckDB SQL) and then carried to ClickHouse and BigQuery with sqlglot — **only for a
closed list of functions** (arithmetic, comparisons, `IF`, `IFS`, `ISNULL`, `COALESCE`,
`ROUND`, `ABS`, `FLOOR`, `CEILING`, `POWER`, the text functions, `DATE`, `YEAR`, `MONTH`,
`DAY`, `WEEKDAY`, `DATEADD`, `DATEDIFF`, `TODAY`), each with a test that gives the same
value on the three engines, ClickHouse the reference (division by zero, NULLs, integer
division, rounding of halves, text in UTF-8, dates at month ends). A function outside the
list is refused when the model is checked, naming it. The compute guard of each engine
still checks the text.

A model's figure is the same whether asked live or over the materialized table, and on
every engine within the standard's tolerance for floats. It may differ from a report's
total in the last digit of a float, where the report folds floats in Python in row order;
the documentation says so.

## Compiling: what the engine decided

Where the text above was silent, the engine (`app/semantic/`; the JSON of the three internal
routes is in the package's docstring) does this:

- **The chain, not an operation.** The `semantic` operation is not registered in the engines.
  `POST /semantic/compile` answers the chain of existing operations (`bucket`, `input_key`,
  `operations`) and the gateway sends it to `/tasks/preview` or `/tasks/transform-data` as it is,
  so the engines, the cache and the cancellation need nothing new. `POST /semantic/query` runs it as a
  preview and answers `columns`, `rows`, `truncated`, `warnings`, and the `chain`; the engine does
  not write SQL text, so «Mostra SQL» shows the chain's operations and the formulas' translated text.
- **Columns of the chain.** Every attribute used is a column named exactly as the attribute
  (`Regione`, `Data ordine.year`) computed before the grouping; a measure's aggregates are columns
  `__tab_g<i>`; `COUNT()` sums a constant column; a question with no attribute groups on a constant,
  one with no measure counts rows; all of these are dropped by the final `select`. A grouping of
  no rows has no group, not even a total of zero.
- **Order.** The requested sort keys, then the attributes ascending (so a `limit` is
  deterministic); NULLs last, whatever the direction.
- **Filters** follow SQL: `!=` and `not_in` leave out the rows where the attribute is NULL. A value is
  checked against the attribute's kind (a text for a text, a number for a number, `2025-01-31` for a
  date, that or `2025-01-31T10:30:00` for a date-time and nothing else: a value that is not one is the question's
  422, not an error of the engine) and sent as a typed literal; a text with an apostrophe, a backslash or `; DROP`
  is only a text. A value of the permissions for a date attribute is read the same way.
- **Date levels.** `year`, `quarter` (1-4) and `month` (1-12) are whole numbers, `day` is the date and
  `week` the Monday of the ISO week (a date, so it sorts and filters as one).
- **Row rules.** The asker is `{login, email, groups}`; the permissions' `who` is compared with each
  of them, trimmed and case-insensitive. The values are read as text and coerced to the attribute's
  kind; those that do not fit are left out with the warning `permission_values_ignored`. `*` is every
  row (no filter, the rows with no region included). No value is `empty: true` and the warning
  `no_rows_visible`, not an error. The rule is applied through the join path, so a rule on a snowflake's
  outer table cuts a question that never asks for it; more than 10 000 values is an error.
- **Formulas.** Differences from the reports, so the engines agree: `ROUND` is half away from zero on
  the shortest decimal, read at 9 places (BigQuery's `NUMERIC`), places 0-9; `TRIM` takes spaces only;
  `TEXT`, `&` and `CONCAT` take text, whole numbers and conditions; `DATEDIFF` in days or weeks of
  date-times, and the difference of two date-times, are refused (take the dates first); a NULL is an empty
  text in a concatenation, as in the reports; `TODAY()` is a constant of the compile (`now`); the
  difference of two dates is days; `POWER` is NULL where the result is not a finite number;
  `DATE(2023, 2, 29)` is NULL. A formula that cannot be written for the chosen engine is an error
  that names it (Polars: «needs another engine»).
- **Dates.** Every engine holds the years 1900-2299 (ClickHouse's Date32; its narrow Date wraps in silence outside
  1970-2149, so the engine text always writes the wide types): `DATE(y, m, d)` and any constant date outside them is
  NULL on all engines.
- **The wide table is never shown.** `/semantic/compile` needs its `form`; `flatten` has no row rules and refuses an
  `asker`; `/semantic/query` is always a question, and answers `chain` (which holds sources and the rules' values) only
  with `explain: true`.
- **The guard of compute expressions** (the same as the flows') reads tokens: a `;` inside a text is text, a `;` outside
  one, or text that cannot be split, is refused. The check runs it on the text written for each engine.
- **Size.** A measure written out with the measures it uses (each use is a copy) has at most 5,000 parts: measures
  that each use the one before twice double at every step, and the check would never end. Beyond, the measure's
  problem says so.
- **Names.** A name with a backslash (attribute, measure, a column a formula reads) is refused with a message: the engines
  do not write it alike.
- **Keys.** The check, with `keys`, counts per dimension the keys that repeat (compound keys as a
  whole, NULLs not counted); a repeated key is the warning `key_repeats`, the sums are inflated as
  documented, and a question that does not need that table does not meet the repetition.
- **Wide table.** Every attribute is in `flatten`, the hidden ones too (decided 2026-12-12: a hidden attribute is
  only not offered alone, a filter may still use it, and a question over the written table must answer as the live
  one does). A question can be compiled over the written table (`flat`) with the same compiler: one table, the
  columns by the attributes' names.

## Asking (piece 4a): what the gateway decided

Where the text above was silent, the gateway (`api/semantic_models_ask.go`, `semanticmodels/resolve.go`) does this.

**`POST /semantic-models/{id}/query`**

- **Who.** VIEW on the model's folder opens the published version. `version: "draft"` and `explain: true` need EDIT
  (403 otherwise; a person who does not see the model gets its 404 first). A model never published, asked without
  `draft`, answers 409 («not published yet»), whoever asks. `limit` is 1-10 000 (422 outside), `version` is
  `published` (default) or `draft`; `measures` and `attributes` take at most 200 names of at most 300 characters (422
  beyond); a field the route does not read is a 422. A read-only API token may ask (the question reads; the check writes
  `last_check`, so it may not check). `explain` on a published version needs, besides EDIT, that the asker reads every
  table the model reads themselves (403 otherwise): the chain holds their sources and the values the row rules allow.
- **Authority.** A published version resolves *every* table of the model (the facts, the dimensions, the permissions
  datasource of each row rule) with the rights of `published_by`, read again at every question. A table that person no
  longer reads, a person who is gone or deactivated, a table with no data yet: a 422 that says the model must be
  published again, naming no table or datasource. The draft resolves with the asker's rights; a table they cannot read
  and one that does not exist are said alike, as the problems of a refused save (`There is no datasource N that you may
  read`, with the path of the element). Every datasource is read at its current version (`datasources.bucket/key`).
- **The materialized table is asked only when it is from the published version.** The engine can ask a model over the
  table its run wrote (`flat`); the gateway sends it only under the conditions of «Materializing (piece 6)» below, and
  otherwise a materialized model is asked over its own tables, as a live one.
- **The asker** sent to the engine is `{login, email, groups}`: the login is the e-mail (Tabularia has no other login
  name; people sign in with their e-mail), the groups are the names of the groups the asker is in, except those whose name contains `@` (see «Row rules»).
  The tables are sent with the catalog's `columns` (`[{name, dtype}]`, the engine's own `ColumnInfo`) when they read so,
  so that the engine does not read each table's schema at every question.
- **Engine.** The installation's default (`PickEngine`, as the SQL scripts on the catalog); the slot is
  `u<user>:sem:<model>[:draft]` and the wait 300 s, as a preview. Nothing is cached, and the answer says
  `Cache-Control: private, no-store`.
- **Answer.** `columns`, `rows`, `truncated`, `warnings` (the engine's, then the keys that repeat from `last_check`
  when it looked at *this* version, or at this very draft), `datasources` (id and name of those read, only those the
  asker may read themselves), `version` (the number, null for the draft), `engine`, and `chain` only with `explain`.
- **Errors of the engine.** 422 (the model or the question) is passed on with its words; 404 (a source is gone) is a 422
  that says the data of a table is gone and names nothing; 400 (the engine's own: Polars, a guard) a 422 `The engine
  cannot answer this: …`; 409 (a newer question took the slot) a 409; 504, and a question that outlasts the wait (300 s),
  a 504; 429 a 429; any 5xx a 502; any other 4xx (a 401, a 403: the gateway's fault with the engine, not the asker's) a 502;
  an engine that does not answer a 503, and a person who closes the connection is not an engine that is down. When the
  asker of a published version does not read every table it reads, only the 422 words are passed on: the engine's own
  errors are told in general and the original goes to the log. The gateway reads at most 64 MiB of an answer (a 502 beyond).
- **Audit** `semantic_model.query`, success or failure (a 422 of the draft, an internal failure too), once the question is
  allowed: `measures`, `attributes`, `filters`, `datasources` (all that were read, whatever the asker may see; each of
  these lists is cut at 4 000 characters of JSON), `version` (number or `"draft"`), `explain`, `engine` and `rows`.

**`POST /semantic-models/{id}/check`** (EDIT)

- Body `{"version": "draft" | <number>, "keys": bool}` (default: the draft, no keys). The tables are resolved with the
  rights of whoever asks. It answers 200 with `{problems, keys, warnings, last_check}`: the problems of the model's shape
  and of the datasources it names (in the shape of a refused save's `problems`, the engine's with `pos` and `length`), the
  engine's own problems, and with `keys` the per-dimension counts of the engine, the warnings in words, and the
  `last_check` just written. Problems of the shape or of the access are answered without calling the engine, and nothing
  is saved when there is a problem.
- **`last_check`** (on the model, in its detail and in its list, `null` before the first check with keys) has two parts, so that
  a check of the draft never wipes out what is known of what is published:
  `{"published": {"checked_at": "<UTC, no zone>", "version": <number>, "checked": <dimensions scanned>, "tables": [<the
  engine's entry of each dimension whose key repeats>], "warnings": [<the engine's, in words>]} | null, "draft":
  {"checked_at": …, "draft_hash": "<hash of the draft checked>", "checked": …, "tables": […], "warnings": […]} | null}`.
  A check of the draft with keys writes `draft`; a check of version N with keys writes `published` only when N is the
  version published now (otherwise it answers and writes nothing, `last_check` null in its answer); a publication writes
  `published`, inside the transaction that makes the version, so that two publications at once leave the warnings of the
  one that won. An answer of the published version carries the warnings of `published`; an answer of the draft those of
  `draft` when its hash is the draft's now (a draft saved since is not the one checked).

**Publishing** calls the same check with `keys: true` (the publisher's rights) before it freezes a version. Its engine slot is its own (`u<user>:semp:<model>`), so that a «Verifica» started
meanwhile does not knock it down. A problem in a formula is a 422 with the problems by element and nothing is published; a key that repeats publishes all the same,
and `last_check` (with the new version) carries the warning; an engine that does not answer is a 503 (`the model was not
published`): a model that was not verified is not published. The audit of the publication counts the key warnings.

## Materializing

When `mode` is `materialized`, a run writes the joined table: the facts' rows (one row per
fact row: the grain does not change), every attribute (the hidden ones too, see «Ask as, who writes the permissions, and
the small ones») as a column named after
it (date levels included), and every fact column a measure needs, named `alias.column`.
Measures are not stored as values — they are aggregates, computed when the table is asked.
Asking a materialized model reads that table with the same compiler (one table, no joins).

- A run is a run like a SQL script's (`runs.semantic_model_id`), launched through
  `/tasks/transform-data` with the `semantic` operation in its `flatten` form, published
  as a datasource version by the same reconcile path (`publishDatasource`). The first run
  creates the datasource in the chosen folder; the following ones add versions.
- Before writing, the run checks the keys; a repeated key is a warning on the run (the
  run still writes, as decided), shown in Runs and on the model.
- **Triggers:** the button «Aggiorna ora» (RUN); the model's own schedule
  (`run_schedule`, `run_scheduled_by`, `next_run_at`, as a SQL script's), fired by the
  scheduler; a flow group cell of kind `semantic_model`, so a group can refresh the model
  after the flows that feed its tables.
- The datasource shows in Explore with its origin («scritto dal modello Vendite»), in
  lineage as the model's output, and the model's tables as its inputs.
- A question reads the wide table only when it was written from the version now published (the
  run records the version it wrote); a model published again since is asked live until the next
  run, so an attribute added meanwhile is never missing from the table it reads.
- Switching a model back to `live` keeps the datasource (it is the person's to delete) and
  stops the schedule.

## Semi-additive measures

Decided with the owner on 2026-12-12, to be built after materializing (piece 7). A stock, a
balance, a headcount adds up across products, branches and customers, but not across time:
the stock of March is the stock of its last day, not the sum of its days. Ratios, averages
and distinct counts need nothing of the kind (a model always aggregates from the facts' rows,
at the grain asked); a semi-additive measure does.

```json
{"name": "Giacenza", "expression": "SUM([stock.qty])",
 "semi_additive": [{"attribute": "Data", "take": "last"},
                   {"attribute": "Scenario", "take": "max"}]}
```

- `semi_additive` is a **list**: a measure may be non-additive along more than one attribute
  (time, and a scenario or a snapshot). Each item names an attribute of the model and what
  is taken along it: `last`, `first`, `min`, `max`, `avg`, `sum`.
- **How it is computed.** The measure's expression is first aggregated by the attributes the
  question asks **plus** every attribute of the list at its own grain (a date at the day).
  Then the list's attributes are collapsed one at a time, **from the last of the list to the
  first**, each with its `take`, within each group of what remains: in the example, the
  scenario is collapsed first (the largest scenario's value for each day), then the day (the
  last day's value of each group). The order of the list is therefore part of the meaning,
  and the designer shows it.
- An attribute of the list that the question asks at its own grain is not collapsed (each
  day shows its own stock). Asked at a coarser level of the same date (`Data.month`), it is
  collapsed within each month (the stock of each month's last day). Not asked at all, it is
  collapsed over the whole range the filters leave (the stock «now» is the last day's).
- `last` and `first` are the value at the largest or the smallest value of the attribute
  that has data in the group (not the calendar's last day): a month whose last day has no
  row takes its last day with rows. The attribute must be orderable (a date, a number, a
  text in the engine's order).
- Only the measure's own aggregate is semi-additive: an arithmetic measure over a
  semi-additive one (`[Giacenza] * [Prezzo medio]`) takes its operands as computed, each at
  the grain asked.
- In the chain: one `group_by` at the finer grain, then one aggregation per item of the list
  with a «value at the largest/smallest of» aggregate (`arg_max`/`arg_min` on DuckDB,
  `argMax`/`argMin` on ClickHouse, `ANY_VALUE(… HAVING MAX …)` on BigQuery), added to the
  engines' aggregates with its parity tests; `min`, `max`, `avg`, `sum` are the aggregates there are.
- A semi-additive measure on a materialized model reads the wide table as any other.

## The object

`semantic_models` (migration 0057):

| Column | |
|---|---|
| `id`, `name`, `description`, `project_id`, `owner_id` | as a SQL script; the name is unique in its folder |
| `draft` | the model JSON being edited |
| `published_version`, `published_by` | the version consumers use (null = never published), and whose authority it reads with |
| `materialized_datasource_id` | the datasource the last run wrote; null = none |
| `run_schedule`, `run_scheduled_by`, `next_run_at` | as a SQL script's |
| `last_check` | JSON: when the keys were last checked, and what repeated |
| `created_at`, `updated_at`, `deleted_at` | `deleted_at` is not used: the trash keeps a deleted model's rows apart, as for every object |

`semantic_model_versions`: `model_id`, `version`, `content`, `note`, `created_at`,
`created_by` — written at every publish; an older version can be restored into the draft.
`runs.semantic_model_id` (FK, `ON DELETE SET NULL`) names the model a run belongs to.
A flow group cell's `kind` (`FlowGroupCell` in `gateway/app/schemas/models.py`) gains
`semantic_model`, with `id` the model's; the generated Go models follow, as for `compact`
and `sync`. No table changes for it: cells live in the group's definition.

## Routes

Under `/api/semantic-models`, Go only, documented in the OpenAPI as every Go route:
list (by folder), create, read, save the draft, publish, versions, restore, rename, move,
duplicate, delete (to the trash), `check` (expressions and keys, on the draft or a
version), `query`, `run` (materialize now), `schedule`. Plus what every object of a folder
has: the folder's contents list, the search, Explore's recent items, the audit
(`semantic_model.*`), the trash and the deleted-user references. Later additions: `rule-writers` and `ask-as` (see «Ask as, who writes the permissions, and the small ones»).

## The designer

A page `/semantic-models/{id}` under the top bar, in two tabs.

**Diagram** (the default) draws the model as a canvas, as the data view diagrams of an OLAP
cube do:

- **Left: the catalog.** The datasources the person may read, by folder, with a search.
  A datasource is dragged onto the canvas, or added with the button of its entry (for
  whoever does not drag). «From a database…» opens the dialog that makes a datasource of a
  table of a connection, in the model's folder; the new datasource is a table of the
  canvas at once, and its columns appear when its first ingestion ends (the page reads the
  list again every few seconds, for a few minutes at most).
- **Centre: the canvas.** Each table is a card: its alias, its datasource, a FACTS badge for
  the facts, its problems and its repeated-key warnings, and its columns with their types
  (the body scrolls past eight). A card is widened from its left and right edges (200 to 640
  px); its row never draws the name, the type and the marks over one another: the name is cut
  with an ellipsis (its full text in the tooltip) and the type and the buttons keep their size. A column has a handle on each side and, on hover or focus,
  three buttons: add it as an attribute (a date one with its levels), make a measure of it
  (a menu of SUM, AVG, MIN, MAX, COUNT, COUNTDISTINCT that writes `AGG([alias.column])`), and
  «Join to…» (a menu of the columns it may be joined to). A column an attribute is made of
  shows a mark. The toolbar has the zoom, fit to view, «Arrange» (the automatic layout) and
  «?» (a short help; the same steps are the empty canvas).
- **Right: the rest of the model and the inspector.** The measures, hierarchies and row
  rules, and below them the inspector of what is selected: a table (alias, datasource, how
  it joins), a join, an attribute, a measure, a hierarchy or a row rule.

How the canvas makes the model:

- The first datasource dropped is the facts (`facts`). Any other is a **loose table**: a
  card on the canvas, drawn with a dashed edge and a line that says how to join it, that is
  not in the model (it is kept in `diagram.loose`). No join is guessed: the person decides
  the relation by dragging. A loose table has no attribute or measure buttons, only «Join
  to…», and an X that takes it off the canvas. Next to Save, Verify and Publish the page
  says how many tables are not joined; it blocks nothing.
- A join is drawn by dragging from the column of the table the join starts at (the facts,
  or a dimension already linked) to the key column of the dimension. Dragged from a table of
  the model onto a loose one, the loose table enters the model as a dimension: `join.from` is
  the table the drag started at and `join.on` the dragged pair. Dragged the other way round
  (from the loose table to one of the model) the join is turned for you: the loose table is
  always the one that enters. Two loose tables are not joined to each other until one of them
  is in the model. The arrow goes from `join.from` to the dimension. One arrow is drawn for
  each pair of `join.on`. Dragging onto a dimension that already joins from that table adds
  a pair; onto one that joins from another table asks whether to replace it. The facts are
  never the target, and a join that would close a circle is refused with the reason.
- Clicking an arrow opens the inspector of the join: the table it joins from, the pairs
  (each side picked from the columns of its table), add or remove a pair, «Reverse» (when
  it can: the other table is not the facts and this one has the key columns it joined on,
  so that it takes the other's place) and «Remove the join», which, after asking, takes the
  table and what hangs from it out of the model, with their attributes, and leaves the tables
  on the canvas, loose, where they were. Delete on a selected arrow does the same. «Remove the
  table» (in the inspector of a table) removes it from the canvas for good.
- Where the cards are, and how wide, is saved in `diagram.positions`. Moving a card makes the draft
  unsaved but is not an edit of the model's meaning: no problem shown is cleared and the
  question is not asked again. Renaming an alias moves its position with it.
- For a reader (no EDIT) the canvas is read-only, shows the published version, and has no
  catalog. On a narrow screen the catalog and the right panel are drawers opened from the
  canvas toolbar. Cards and arrows are reached with Tab and selected with Enter; nothing
  needs a mouse, a function key, Home, End or the Menu key.

**Question** tries the model. Beside it, the attributes (a date one with its levels) and
the measures, to be dragged (or clicked, and by keyboard) into «Rows» and «Values»; filters
above; the answer as a table below, with «Show chain». It always asks the draft as it was
saved, so an edit is tried before it is published, and it says when the page holds changes
the answer does not have.

Top bar: name, draft/published state («Draft changed after v3»), «Publish», «Verify»,
mode (Live / Materialized, with the output's name and folder), save, copy and delete. The
page follows the rules of every page: Chrome and Firefox, keyboard shortcuts with a Mac
and a ThinkPad route, the five languages.

Explore gets the type «Semantic model» (icon and colour of its own, no logo) with
«New semantic model» in a folder's menu.

## Pieces

1. **The object.** Migration 0057, the store (versions, publish, restore, duplicate,
   trash), the routes without `query`/`run`, folder contents, search, recent items,
   audit, OpenAPI, Explore's entry. Tests: the store, permissions, trash, the route
   documentation test.
2. **The compiler.** `app/semantic/` in the engine: model checks, the question as a chain
   of operations, the `semantic` operation (question and `flatten` forms), the key check.
   Tests with small tables: star and snowflake, compound keys, a missing key (LEFT JOIN),
   a repeated key (warning, inflated sum as documented), measures over measures, refused
   functions, ratios computed after grouping, filters as literals, the guards.
3. **Parity.** The closed list of functions translated to ClickHouse and BigQuery, and the
   same questions answered alike on ClickHouse, chDB, BigQuery and DuckDB (ClickHouse the
   reference, on the local ClickHouse of the test stack).
4. **Asking.** The `query` and `check` routes (tables resolved with the model's
   authority, the asker's on the draft, only the tables needed), then the designer page
   with its question band.
5. **Row rules.** The rules in the model, the permissions datasource, the semi-joins, the
   «ask as» in the designer, the folder check of the materialized table. Tests: closed by
   default, `*`, groups, several rules, a rule through a snowflake, no answer reused
   across askers.
6. **Materializing.** The run kind, reconcile, the button, the schedule, the flow group
   cell, the warnings on the run, the row-rules folder check at every run.
7. **Semi-additive measures** (see the section): the `semi_additive` list in the model and
   its check, the two-step aggregation in the compiler, the new aggregate in every engine
   with parity tests, the designer's editor for the list.
8. **Around it.** Lineage, the documentation page (docs and site), the guide for kind,
   a bug hunt.

## The wide table's order and indexes

Decided 2026-12-15. The questions asked of a materialized model filter its wide table by the same few columns: the row rules
of whoever asks (an `IN` for each) and a range of dates. Written in the order of the tables' rows, every such filter reads
the whole file. So the table is written **sorted**, and on ClickHouse its copy on the server is built when the run ends.
The layout is worked out by the engine (`semantic/layout.py`) from the model and the table's columns only, so the run and a
question work out the same one without agreeing on anything.

- **`order_by`**, at most 4 columns of the wide table: the attributes of the row rules, in their order and without doubles; then
  the main date: the date that opens the first hierarchy that begins with a date (or a level of one), else the first
  attribute with `dates: true`, else the first attribute that is a date. With neither rules nor dates, the levels of the first
  hierarchy. It may be empty (then nothing is sorted). Ascending, NULLs last, the `sort` operation of every engine. The `sort`
  is put in the chains only for DuckDB, chDB and ClickHouse: on BigQuery an `ORDER BY` with no `LIMIT` does not keep the order
  of what is downloaded and risks «Resources exceeded». The layout is in the plan whatever the engine.
- **The layout is recorded.** The run keeps the layout in its record (`runs.script`, key `layout`, no migration) and the gateway
  gives it back to the engine with `flat.layout`; a question uses it as it is, names stripped. Only for a run from before it was
  recorded, or one that does not read, is it worked out again from the table's columns (the two ways may differ, for instance for
  a column that is all NULL).
- **`minmax`**: the attributes that are dates, date-times or numbers, and the date levels, except the first column of
  `order_by` (the primary index already). **`bloom`**: the text attributes that are not in `order_by`. At most 32 indexes
  together, in the order of the model's attributes. The list called `bloom` is the text columns: the kind of index each gets is
  chosen on the server (below).
- **The chains.** `compile_flatten` puts a `sort` before the final `select` and the plan says its `layout`. `compile_aggregate`
  sorts by the grain's columns, those of `order_by` first. An aggregate has an order and no indexes, and
  a copy whatever its size ([semantic-model-paths.md](semantic-model-paths.md)).
- **A question** over the wide table (not over an aggregate, not over the live tables) gives `preview` the `order_by` as
  `sort_keys` and the indexes as `indexes`. Only the ClickHouse engine uses them (the others ignore them as they ignore
  `sort_keys`): the copy's identity is the source, the keys and the indexes, so a question finds the copy the run built.
- **The copy on ClickHouse.** The gateway hands the layout, plus `group = semantic-model:<id>`, to `/tasks/transform-data` as
  `copy`; the task, once the output and the side outputs are written, asks the engine to `pin_copy`. The copy is a `MergeTree`
  with `ORDER BY` the `order_by` and the indexes named `ix_<n>` (never from the text of a column), `GRANULARITY 4`.
  `minmax` columns get `minmax`. A text column gets `set(256)` when it has at most 256 distinct values, `bloom_filter(0.01)`
  otherwise. The values are counted when the copy is built: `uniqCombined` of all those columns in one pass over the first
  1,000,000 rows, with a 20 s limit (a column with more values beyond the sample only has a `set` that overflows, and is useless,
  where it does); if the count fails or times out, every one gets a bloom filter. A column that is not in the table, or a bloom
  filter on a type that refuses it, is left out. **The fall-back:** if the server refuses the CREATE with the indexes, it is
  tried again without the text indexes, then without any, each try under a table name of its own (a replicated server may have
  made the one that timed out for us); an interruption is not retried. An index never costs the copy.
- **Pinned.** The copy is built under the same rules as the viewer's (switched on by the administrator, above the row threshold,
  under the cap of copies) and is **pinned** to its group (`dataprep:matview:pinned`): it does not expire for inactivity until the
  group pins another one, when the old copy goes back to the normal cycle (it is not dropped: a question may be reading it).
  A group that cannot pin the new copy (below the threshold, at the cap, a failure) lets its old pin go too: it is of data that is
  gone, and would hold a place of the cap for ever. A pin does not outlive its reason either: when copies are switched off all the
  pins are forgotten, and a pinned copy not read for 7 days (`PINNED_MAX_IDLE_SECONDS`: the model deleted, live again, on another
  engine) goes back to the normal cycle. When the registry (Valkey) does not answer nothing is built and nothing is dropped:
  questions read `s3()`. A failure never fails the run, and the pin is made only once the output is really delivered (not for a
  contract that refused it); the first question builds the copy as before.
- **Who is asked.** The gateway sends `copy` only for a ClickHouse run, the only engine with copies. The aggregates of the
  same run are copied and pinned with the table ([semantic-model-paths.md](semantic-model-paths.md)).
- **Not done: projections.** The aggregates do their work on every engine, not only on one.

## Materializing (piece 6): what the gateway decided

Where the text above was silent, the gateway (`api/semantic_models_run.go`, `semanticmodels/run.go`, the reconcile in
`api/runs_reconcile.go`) does this. The engine gets one new internal route, `POST /semantic/readers`.

**The run**

- **Record.** A run has `kind='semantic'` and `semantic_model_id`; `runs.script` holds
  `{"version":N,"datasources":[ids],"warnings":[...]}` (the published version it wrote, the datasources it read, the key
  warnings). There is no new migration. Run reconciliation publishes the datasource as a SQL script's run does, with the
  description «Written by the semantic model «X»», and writes `semantic_models.materialized_datasource_id`. Explore shows
  no origin beyond that description (there is no mechanism for it yet); the model's lineage is piece 8, and a `semantic`
  run is not emitted to lineage until then.
- **Only the published version is written.** A model never published, or whose published version is `live`, is refused
  (409 «not published yet» / 422 «the published version is not materialized», in plain words): publish a materialized
  version first. The draft is never written. One run at a time per model (an advisory lock, then 409 «already running»,
  also for the schedule and for a flow group cell).
- **Authority** is a SQL script's: the launcher needs VIEW on the model, RUN on its folder and EDIT on the output folder,
  and every table is resolved with the launcher's own rights (the schedule: its owner, `run_scheduled_by`). This differs
  from a question, which reads with the rights of `published_by`.
- **The chain** is `/semantic/compile` with `form: "flatten"` (a `{bucket, input_key, operations}`), then
  `/tasks/transform-data` with the `output_key` and the engine (`PickEngine`). The wide table keeps the facts' grain.
- **Keys.** Before writing, the run checks the keys of the published version (`/semantic/check` with keys); a repeated key
  is a warning of the run and the run still writes. `last_check.published` is updated with the result.
- **Row rules.** A model with `row_rules` writes only in a folder whose readers all have `*` on every rule. The readers
  are every active user with VIEW on the folder (administrators included); groups whose name contains `@` are not
  readers (see «Row rules»). The engine reads each permissions table (`/semantic/readers`) and answers who lacks the star;
  the engine lists at most 50 of them, the message names the first 5 and says how many more. Only the person who publishes or
  launches the run is told who (they read the permissions); a run of the schedule or of a group, whose reason whoever sees
  the model reads, says how many and not who (and a datasource with no data yet is not named either). The check is made at
  publication of a materialized version (422, path `materialized.project_id`) and again at every run. A run that fails the
  check is refused (422) and nothing is written.

**Tying the table to its version.** The datasource's current version has `snapshot_run_id`, the run that wrote it. A
question on the published version of a materialized model is asked over the table (`flat={bucket, key, columns:
[{name, dtype}]}`, and no other table) only if that run is a successful `semantic` run of this model whose `script.version`
is exactly the published version. In every other case (never run, written by someone else or by a flow, a later
publication, a run that failed) it is asked live, over the model's own tables. The permissions datasources of the row rules
are still sent, since the rules are applied when the table is asked.

**Routes** (all in the OpenAPI document; audit `semantic_model.run` and `semantic_model.schedule`)

- `POST /semantic-models/{id}/run` (RUN on the folder): 202 with the run.
- `GET /semantic-models/{id}/runs?limit=` (VIEW; 1-100, default 10): status, trigger, who, rows, the datasource, the
  parent run of a group, the `version` written and the `warnings`.
- `PUT /semantic-models/{id}/schedule` (RUN) with `{cron}` (empty clears it): `run_schedule`, `run_scheduled_by`,
  `next_run_at`, fired by the scheduler and listed in the home's next runs. Publishing a version that is not materialized
  clears the schedule, in the publication's own transaction; a schedule that finds the published version not materialized
  all the same (set while one was being published) is turned off by the scheduler. The detail of a model carries `runnable` (RUN on its folder) next to `editable`.
- `RunOut` (the Runs list) is not extended: a semantic run shows with its publish name.

**The flow group cell** `semantic_model` (the id is the model's) runs as a `sql` cell does and waits for the run. A group
cannot be saved with the cell of a model that is not published as materialized.

**The designer** shows, when the published version is materialized, the datasource it wrote with a link, «Refresh now»
(RUN only), the schedule control, and the latest runs with their status, rows, version and repeated keys.

Each piece ends with its tests green and is committed separately, outside office hours.

## Semi-additive measures (piece 7): what was decided

Where the text of «Semi-additive measures» above was silent, this is what the engine, the gateway and the designer do.

**The model**

- `semi_additive` is a list of `{attribute, take}` on a measure, at most 8 items. The gateway checks the shape (known keys,
  types, the attribute is an attribute of the model and not a date level, each attribute once, `take` one of `last`,
  `first`, `min`, `max`, `avg`, `sum`) with the problem at `measures[i].semi_additive[j].attribute` or `.take`; the engine checks
  again what it can see (the same, plus: the attribute can be ordered, a true-or-false attribute cannot; and the measure
  has **an aggregate of its own**: a measure that only does arithmetic over other measures has nothing to collapse, and its
  problem is at `measures[i].semi_additive`).
- The list applies to **the aggregates written in the text of the measure that has it**. A measure that uses another
  by its name takes that measure's aggregates with that measure's list, collapsed as it says; the arithmetic around them,
  in either measure, is computed after, on the collapsed values. A measure with an aggregate and arithmetic of its own
  (`SUM([stock.qty]) * 2 + 1`) collapses the aggregate and then does the arithmetic.
- **`sum` is a take**, for the snapshot per entity: `[Magazzino: sum, Data: last]` collapses the day first (the last day with data
  of EACH warehouse), then adds the warehouses; `[Data: last, Magazzino: sum]` adds the warehouses day by day and takes the last
  day with data of all of them together, so a warehouse with no rows that day drops out. What is added along attributes that are
  not in the list needs no take: it is the plain sum of the measure.

**The chain**

- The aggregates are grouped by their list (two measures with the same aggregate and the same list share a column, as
  before). The plain ones (no list) are one group by the question's attributes, as always. Each distinct list is another
  branch: the same tables, joins, computed columns and filters, then the two steps below. The branches are put together
  with a `union` of the engines (the other branches are read as a sub-flow from the facts, so the tables are read once
  more for each list), then a `group_by` on the question's attributes taking the `max` of each column, every column
  having a value in one branch only. A question with one list and no plain measure is one branch, with no union.
- **Step one**: rows with no value in an attribute still to be collapsed are left out of this measure (a `filter`;
  every other measure still counts them), then one `group_by` at the question's attributes plus the **fine column** of
  each attribute of the list still to be collapsed, with the aggregates as written. The fine column of an attribute is the
  attribute itself; for a date-time with `dates` it is its `day` level, so that the rows of a day add up, as «a date at
  the day» says. **Step two**: from the last item of the list to the first, one `group_by` on what remains with that item's
  take, over the value columns of the step before: `last`/`first` is the new aggregate `arg_max`/`arg_min` of the engines
  ordered by the item's fine column, `min`, `max`, `avg` and `sum` are `min`, `max`, `mean`, `sum`. Names change at each step
  (`__tab_g3__f`, `__tab_g3__s1`, then `__tab_g3`) so that no aggregate reads a column that has its own alias.
- **Which attributes are collapsed.** An attribute of the list is not collapsed when the question asks for it or for its
  `day` level (the same grain); it is when the question asks only a coarser level of it (`Data.month`, `Data.year`,
  `Data.week`) or does not ask for it. When all of the list is asked at its own grain there is nothing to collapse and the
  measure is a plain aggregate. The items still to be collapsed keep their relative order.
- **«Has data» means has a value.** `arg_max`/`arg_min` take no row whose value or whose order column is NULL, on every engine (that
  is what ClickHouse's `argMax` does and DuckDB's `arg_max`; on BigQuery the order is made NULL where the value is, and the value where the order is). A day
  whose figure is NULL (every amount empty) is therefore not the last day with data: the last day before it that has a
  figure is. A group with no day with a figure gives NULL, not zero, and the group stays in the answer when another
  measure of the question has it. A group made only of rows with no date is left out of a question that asks only
  semi-additive measures.
- **Types.** The value keeps the aggregate's type (a sum of whole numbers stays whole under `last`, `first`, `min`, `max`);
  `avg` gives a decimal number.
- **The new aggregate** `arg_max`/`arg_min` is an aggregation of the operation `group_by` alone, `{"column": value,
  "func": "arg_max", "by": order, "alias": …}`: DuckDB `arg_max`, chDB and ClickHouse `argMax`, BigQuery
  `ANY_VALUE(IF(order IS NULL, NULL, value) HAVING MAX IF(value IS NULL, NULL, order))`, Polars the value of the last row after sorting by
  `by` among those with a value and an order (so a flow can use it on every engine). A missing `by` is an error. The
  pivot and the dbt export do not have it and refuse it, naming it. A tie between two rows with the same order has no
  answer the engines agree on; the chains of a model never have one (each fine group is one value of the attribute).
- Row rules and the wide table need nothing: the rules are filters of the base, and an attribute named by a list is always
  a column of the wide table (a hidden one too, with its `day` level), so asking the written table gives the live figures.

**The designer**

- In the inspector of a measure, «Semi-additive»: one row for each item, with the attribute (a select over the model's
  attributes not already in the list), what is taken, and buttons to move it earlier, later and to remove it, all
  reached with Tab and Enter (no drag). «Add an attribute» adds the first free attribute, a date first, taking the last
  value. The problems of an item are shown under its row. The explanation of why the order matters, with an example, is
  folded under the list, and one line is in the diagram's «?».
- The list of measures shows a «semi-additive» badge, whose title spells the list.
- **Renaming** an attribute renames it in the lists. **Removing** an attribute (or the table it is on) **leaves the items
  that name it**, as it leaves the row rules: dropping them would turn a stock into a sum over time without a word. The
  confirmation says how many stay, and the gateway refuses the model until they are changed or removed.

## Ask as, who writes the permissions, and the small ones: what was decided

Decided with the owner on 2026-12-12; the gateway (`api/semantic_models_ask.go`, `api/semantic_models_writers.go`), the engine
(`app/semantic/compile.py`) and the designer do this.

**Ask as** (the promise of «Row rules»)

- `POST /semantic-models/{id}/query` takes `as`: `{"user_id": N}` or `{"group_id": N}`, exactly one. It needs EDIT on the model's
  folder (403 otherwise), on the draft and on the published version alike. The authority over the tables is unchanged (the draft
  reads with the asker's rights, a published version with `published_by`'s); only the identity sent to the engine for the row rules
  (`asker`) changes: for a person, their login and e-mail (the same address) and the names of their groups, those with an `@`
  excluded; for a group, `{login: "", email: "", groups: [that group]}` and nothing else. A person who does not exist, is not
  active or is a service account (one answer for the three: an id must not tell who is behind it), a group that does not exist, and
  a group whose name contains an `@` are a 422; a body with both or neither is a 422.
- **On the published version, `as` follows the rules of `explain`**: it needs that the asker reads every table the version reads
  (403 otherwise). The publisher's authority reads those tables, so asking as someone the rules let see more would hand an editor
  who cannot read the facts the very rows the rules keep from them. On the draft the tables are read with the asker's own rights,
  and `as` gives nothing they could not take by editing the rules.
- A model **without row rules ignores `as`**: no error, no mention in the answer or in the audit. With rules the answer carries
  `as: {kind: "user"|"group", user_id|group_id, label}` (the e-mail or the group's name), and the audit of `semantic_model.query`
  carries the same `as` (who was impersonated); the question is audited as the asker's. The `label` of a person is their e-mail
  masked for an observer, as the search shows it. Nothing is cached, as for every question;
  `explain` with `as` follows the rules of `explain` (EDIT, and every table readable by the asker for a published version).
- `GET /semantic-models/{id}/ask-as?q=` (EDIT) finds who may be asked as: active people whose e-mail or name contains `q`
  (from two characters on, so the route is no directory; at most 10), and groups by name (at most 10, no group with an `@`). A person's
  e-mail is masked for an observer, as everywhere. **To be confirmed by the owner:** this lets any editor of a model search the
  people of the installation by name; the alternative is to restrict it to administrators.
- In the designer, the Question tab shows **Ask as** only to whoever edits a model whose saved draft has row rules: yourself by
  default, a search that lists groups and people as buttons (reached with Tab and Enter), a reset. Above the answer a band says «Answer as
  X: the row rules are X's». The question is asked again when the choice changes.

**Who can write the permissions**

- `GET /semantic-models/{id}/rule-writers?datasource_id=N` (EDIT on the model; the caller must read the datasource, else 404 as for
  any datasource they may not see). It answers who has EDIT or more on the datasource's folder, by a grant there or on a folder above:
  the people and groups the grants name (groups first, at most 8 of them in all, `more` counts the rest), and `open_wider` when an
  active person (administrators left out) who can write it, by a grant or through a group, has no EDIT on the model's folder, with up
  to 5 of them in `without_edit` and their count. **The names are told only to whoever manages that folder** (`listed`: the folder's
  own sharing page is MANAGE's): to anyone else only `open_wider` and no name, no count, no folder.
- The row rule's editor shows the line and the warning, for whoever edits; the route reads the datasource the rule names now, saved or
  not.

**The small ones**

- **Wide table.** `flatten` writes every attribute, the hidden ones too (and their date levels): a hidden attribute is only not
  offered alone, a filter may still use it, and a question over the written table has to answer as the live one does (a test asks
  the same filtered question both ways). **Hidden is not secret**: whoever reads the folder of the written table reads a hidden
  attribute's column as any other; the guide says so.
- **Mode in the lists.** The lists of models (`GET /semantic-models`, `GET /projects/{id}/semantic-models`) and the detail carry
  `mode`: the mode of the **published** version (`live` or `materialized`), null when never published. The flow group catalog offers only
  models published as materialized.
- **Publishing with `base_hash`.** `POST /semantic-models/{id}/publish` takes an optional body `{"base_hash": "…"}`, the `draft_hash`
  the caller looked at. When it is not the draft's now, the answer is the 409 of a stale save (`draft_hash` is the current one) and nothing
  is published. Without a body or without the field, nothing changes. The designer always sends it.
- **The page's failures.** A failed first read shows its words and a **Try again** button. A 403 on a save, a check or a publication
  turns the page read-only with a message (what was typed stays on screen).

## Aggregates

Decided 2026-12-14, built the same day. A question on the live model or on the wide table reads every fact row
each time: on 42 million rows that is 8–23 s, nearly all of it reading the files. An
**aggregate** is the model summed at a grain the author chooses, a table of thousands of
rows that answers in well under a second.

- **Defined in the model:** `aggregates: [{name, grain: [attribute or level…]}]`, edited in
  the designer. Written by the same run as the materialized table (Refresh now, the
  schedule, the flow group's cell), one Parquet file each, recorded with the version they
  were written from; a new publication makes them stale until written again.
- **Chosen by itself:** a question goes to the smallest written aggregate of the published
  version that covers it (every attribute in rows, columns and filters is in the grain, every
  measure can be rebuilt from it), else it reads the tables as today. The answer is the same
  either way: parity tests compare the two on every engine. `explain` says which was read.
- **What can be rebuilt:** sums and counts from a finer grain; averages from the sum and the
  count kept beside them; measures computed after the grouping from their parts.
  `COUNTDISTINCT` only at the exact grain (no approximate counts without saying so).
  Semi-additive measures only when the grain holds their attributes. Row rules only when
  the grain holds the attribute each rule filters; otherwise the aggregate is not used.
- **Grains the run chooses by itself**, from the questions the audit log records most:
  [semantic-model-paths.md](semantic-model-paths.md).

### Aggregates: what was decided

Where the text above was silent, the gateway (`semanticmodels/check.go`, `api/semantic_models_run.go`,
`api/semantic_models_aggregates.go`, `api/runs_reconcile.go`), the engine (`app/semantic/aggregates.py`, `compile.py`,
`service.py`, `tasks/jobs.py`) and the designer do this. **No migration:** the aggregates are recorded in the run's own
record, `runs.script`, which already holds the version the run wrote.

**The model**

- `aggregates: [{name, grain}]`, at most 20, each with a name of its own (the rules of any name; unique among the
  aggregates) and a `grain` of 1 to 16 names, each an attribute or a date level `<attribute>.<level>`, each once. The gateway
  refuses what does not fit, with the problem at `aggregates[i].name`, `.grain` or `.grain[j]`; the engine's check says
  the same of a grain that names something the model has not. A draft may have aggregates in any mode (so that the mode
  can be switched without losing them); **publishing** a model that has aggregates and is not materialized is refused
  (path `aggregates`): they are written by the run that writes the table, and a run is only for a materialized version.
  Aggregates of a live model are a later step.

**What is written**

- One file for each aggregate, at the grain: one column for each name of the grain (named as the attributes and the date levels
  are named in a question), and the **parts** of the measures. A part is a plain aggregate of the facts' rows at that grain, kept once
  however many measures use it: `SUM(x)`, `COUNT(x)`, `MIN(x)`, `MAX(x)`, `COUNTDISTINCT(x)`, and for `AVG(x)` both its `SUM(x)`
  and its `COUNT(x)`; `COUNT()` is always there. SUMIF and COUNTIF are the SUM and the COUNT of an `IF`. The columns are
  `__tab_p<i>`, `i` the order the parts are found in, going over the measures of the version in order: the file and the question
  that reads it agree on which is which by the model alone. A measure that does not read is left out (the check says why).
- The chain is worked out **from the wide table** the same task has just written (`/semantic/compile` with `form: "aggregate"`, the
  aggregate's name and `wide: {bucket, key}`, the key being the task's own output): one grouping by the grain with the parts, over the
  wide table's columns. So an aggregate agrees with the table a question over a materialized model reads **by construction**, a repeated
  key included, and the tables are read once for the run, not once more for each of up to 20 aggregates. There are no row rules and no
  filters: an aggregate holds every row at its grain, and the rules are applied when it is read.
- **Parts that depend on the moment are not stored.** A part whose argument calls `TODAY()` would freeze the day of the writing; it is left
  out, and a question that needs it (every measure that uses it) is read from the table. The signature below leaves it out too.
- **Attributes that depend on the moment are not stored either.** A calculated attribute that calls `TODAY()` (the last 30 days) would
  freeze the day of the run in the wide table, so the table holds the columns it reads and not the attribute (nor its date levels): every
  question works it out with its own `now`, from the wide table, the tables or an aggregate alike. An aggregate never answers a question
  that asks, filters by or sorts by such an attribute (or a date level of it), nor one under a row rule on it. A wide table written
  before is read as follows: when it holds the columns the attribute reads, its old column is not read and the attribute is worked out again;
  when it holds only the old column (nothing else read the raw column), that column is read as it is, with the day of its run, until the
  model is run again.
- **The signature of the parts.** The compile answers `parts`, a short hash of the parts in order (column and canonical key). The run
  records it with the aggregate and the gateway offers it back with the file; the engine reads the file only when the model would write the
  same parts now, so that an upgrade that changes their order or their form never makes a question read a column by position wrongly.
- **The same task as the table.** The gateway puts each chain in the `side_outputs` of the `/tasks/transform-data` that
  writes the wide table (a file each, under `semantic/<model>/<moment>-<random>-<i>.parquet` in the same bucket), and the
  worker writes them after the table with the same engine, **streamed to the file as the table is, never through memory or
  the gateway**. All or none: one that fails fails the task and the files already written are taken off the storage. The run's
  record gets `aggregates: [{name, grain, key}]` at launch and, when the run closes, the engine's `rows` of each. The files of
  a run that failed, was stopped (with its orchestration), left queued too long, or whose table the data contract refused are queued for deletion
  with the grace the table's are; those of the successful run before are queued when a new one succeeds. When a model is deleted its latest run's
  files are queued for the trash's days plus the grace (a restore takes them out of the queue, «delete now» makes them due; a model restored after they
  went is asked from its table until its next run).
- **Registered where the table is.** A question is offered the aggregates of the run the materialized datasource comes from
  (`snapshot_run_id`), under the same conditions the table is asked under (that run is a success of this model and wrote exactly
  the version published now; the model's authority reads the datasource). So a new publication makes them stale at once, with no
  new bookkeeping, and the designer lists, for each, whether the latest successful run wrote it for the published version
  (`GET /semantic-models/{id}/runs` carries `aggregates: [{name, rows}]`).

**Which one answers**

- The gateway offers `aggregates: [{name, bucket, key, rows}]` to `/semantic/query` with the `flat` it already sends; the engine
  chooses, because only it knows the formulas. The candidates are tried **smallest first** (by `rows`, then by the grain's size,
  then by name); one whose file cannot be read, or lacks a column, is passed over. None covers: the table is asked, as before.
  On an engine that keeps copies on its server the first that covers is weighed against the wide table
  ([semantic-model-paths.md](semantic-model-paths.md)).
- **Covers**, exactly: (1) every attribute of the rows, the columns and the filters is a name of the grain, or a level of a date
  that is (the level is computed from the date: `Data.year` from `Data`); (2) for each row rule that is **not `*`** for the asker
  (an asker that is «ask as» too: the rules are the identity's they are read for), its attribute is itself in the grain; (3) each
  aggregate of each measure has its part(s) in the file; (4) `COUNTDISTINCT` only when the question's groups (rows and columns) are
  **exactly** the grain; (5) a semi-additive measure only when every attribute of its list is in the grain and its aggregate is
  a sum, count, minimum or maximum (an average, or a distinct count, along an attribute would need parts at that attribute that are
  not kept).
- **Rebuilt as:** `SUM` as the sum of the sums, `COUNT` as the sum of the counts, `MIN` and `MAX` again, `AVG` as the sum of the
  sums over the sum of the counts (the division of the language: NULL when there is no count), `COUNTDISTINCT` as it is (the groups
  are the grain's). The arithmetic around the aggregates is computed after, as always, and a semi-additive measure goes through the same
  two steps of the chain over the file. The kinds of the columns are those of the tables' answer.
- **The same answer.** An aggregate is worked out from the wide table, and the tests ask every kind of measure, filters, columns, sorts, row rules and
  semi-additive measures twice on DuckDB and chDB, over the aggregates and over the wide table, and compare the columns (kind and format) and the rows
  (floats within 1e-9). **There is no difference, repeated keys included**: both carry the repetition the wide table has. (A model asked over its own
  tables, with no wide table, is not asked from aggregates: they are offered with the table only.) An aggregate may differ from the table in the last digit of a float, as a sum in another order does.
- The answer carries `aggregate` (the name) only with `explain`, as the chain is; the engine's own answer carries it whenever one was read.
  The draft is never answered from an aggregate (it has no run), and neither is a published version whose table is not from it. The
  audit of `semantic_model.query` carries `aggregate` (the name) when one answered.
- `GET /semantic-models/{id}/runs` shows `aggregates` with their rows only to whoever may see the written datasource: the rows of an aggregate count
  the model's groups over every row, which the row rules may hide.

**The designer.** The model's side has an **Aggregates** group beside the hierarchies and the rules: add, rename, remove, and in the
inspector the grain as a list (add from the attributes and the date levels, move, remove). Each aggregate says what the PUBLISHED version and the runs say of it, not what the draft does:
«Written for version N: R rows», «To be written…» (published again since, or not run yet), «Not in the published version yet», «The
published version has one of that name with another grain», or «Written only when the model is materialized». An attribute renamed
is renamed in the grains; one removed leaves them, and a grain left empty is refused by the check.

## Roles and many-to-many: what was decided

Where the text above was silent, the gateway (`semanticmodels/check.go`, `api/semantic_models_ask.go`), the engine
(`app/semantic/model.py`, `check.py`, `compile.py`, `service.py`) and the designer do this. **No migration:** the model is JSON.

**A table in several roles**

- The same datasource may be on the canvas more than once, each time under an alias of its own and joined from its own column
  (`ship_date` and `order_date` both reach a calendar: `calendar` and `calendar_2`). Nothing in the format is new: the gateway resolves one
  table for each alias, the engine joins it once for each, and each role has its own attributes, filters and row rules. The tests ask
  it on DuckDB, chDB and a ClickHouse server (a table reached twice, a filter on each role, a row rule on one role only); BigQuery is compiled, not run.
- The designer helps with the names: the attribute made from a column of a table whose datasource is on the canvas under another alias
  too is named «<Column> (<alias>)», so that the two roles are told apart without a number; the card of a second role shows its alias as its title.

**Many-to-many through a bridge table**

- A join may say `"many": true`: the table joined has MANY rows for one key of the table it joins from (a bridge: one sale, several
  promotions). A table joined from the bridge is many-to-one as usual (bridge → promotion). The format is `join: {from, on, many?}`;
  `many` is a boolean, `false` when absent.
- **What a measure reads.** A measure reads only columns of the facts and of tables reached **without crossing a many join** (the
  bridge itself is across it). The engine's check refuses a measure that reads beyond one, naming the measure and the column; a question
  that asks such a measure is refused with the same sentence (the gateway never parses a formula). An attribute, a filter or a row rule
  may be beyond a many join.
- **Grouping** by an attribute beyond a many join counts each fact row **once in each group it belongs to**: a sale with two promotions
  is in both rows, and the groups do not add up to the total (the standard meaning of a many-to-many relation; the designer says so).
- **Filtering** by such an attribute keeps a fact row when **at least one** of its bridge rows matches, and counts it once.
- **A row rule** on such an attribute is a filter of the same kind: a fact row is seen when at least one of its bridge rows is allowed.
- **A question that uses no attribute beyond a many join does not join those tables at all** (as a table that gives nothing is not
  joined today), so its totals are exact.
- **Limits:** at most 4 many joins in a model, and a many join may not start from a table that is itself beyond a many join (one bridge on
  a path): the meaning stays simple. A semi-additive list cannot name an attribute beyond a many join (the collapse needs one value of it for a
  fact row); the check says so.
- **No warning for the key.** The key check (repeated keys) skips a many join: that its key repeats is what it says.

**How the chain does it**

- The chain compiles with the flows' own operations, so every engine gives the same result, and **no fact row is numbered or
  compared with another**. A bridge is not joined plainly (that would copy the fact rows): its join's right side is the bridge joined to
  the tables beyond it, with the calculated attributes, the filters and the row rules that are beyond it worked out there, and
  reduced with `unique` (SQL's `DISTINCT *`) to the distinct rows of **(the bridge's key columns, the columns the question groups by
  that are beyond it)**. The fact rows then join that, and meet one row for each group they belong to.
- Which join: with groups and no filter beyond the bridge, a **left** join (a fact row with no bridge row is in the group of NULL, as a
  left join always gave); with a filter or a row rule beyond it, an **inner** join of the rows that pass, so that a fact row stays when
  **at least one** bridge row passes all the filters of that bridge (with no group beyond it, the distinct keys alone: a semi-join);
  when every filter beyond the bridge is `is_null`, a fact row with no bridge row at all passes as well (its NULL is null): the
  join is a left join to the rows that pass (marked) and to the keys the bridge has, and a fact row stays when it has a hit or has no
  key. Each bridge of a question is reduced on its own side; two bridges multiply their groups, and filters on different
  bridges are independent. Two filters on the same bridge hold of the same bridge row.
- **An attribute beyond a bridge is worked out on the bridge's side**, so it reads only the bridge and the tables beyond it: an
  attribute whose formula reads the facts, or a table that is not beyond the same bridge, is refused by the check, naming the
  column. A filter beyond a bridge also narrows the groups of that bridge: only the bridge rows that pass give their groups.
- **The tables on the fact side are not touched by this**: a repeated key in an ordinary dimension still copies the fact rows, with
  or without a bridge in the question (the key check warns of it, and says, for a dimension beyond a bridge, that rows with the same
  values change nothing there). The same measure by an attribute therefore gives the same figure whether or not a filter on the
  bridge is added.
- Hence every kind of measure gives the deduplicated answer: sums, counts, averages, `COUNTDISTINCT`, `SUMIF`/`COUNTIF` and the
  semi-additive collapse. A question with columns (a pivot) and a drill are questions over the same chain.
- The tests: hand-worked cases, and a seeded comparison with an independent Python oracle (two bridges, NULLs, NaN, a bridge key that
  is NULL or points at nothing, a bridge row twice, every operator, every kind of measure) on DuckDB, chDB and a ClickHouse server.
  BigQuery is compiled, not run: a test reads its chain and checks it holds no window function over the facts.

**Materialized models and aggregates**

- The wide table holds only the attributes reached **without** crossing a many join (and the columns the measures read, which are all of
  that kind). A question that uses an attribute beyond one, in its rows, columns, filters or in a row rule of the model, is asked of the
  **model's own tables** (the live path), as a question is when the table is not of the published version; the gateway decides, because it
  knows the joins. The engine refuses a materialized-table question that names such an attribute, and says why.
- An aggregate's grain cannot name such an attribute: the gateway and the engine's check refuse it. The wide table's order and indexes ignore them.

**The designer**

- In the join's inspector, a switch «Many rows for one key (through this table)». The edge of a many join is drawn thicker, with an «∞» on it
  (at the middle of the edge), and has its meaning in its aria label. In the Question tab, the hierarchies, an aggregate's grain and the semi-additive list, an attribute beyond a many join carries a small «many» badge
  (and is not offered where it would be refused: the grain and the semi-additive list),
  and the help says, in generic words, that its rows do not add up to the total.

## Performance of a question on DuckDB: what was decided

Decided and built 2026-12-15, from measures on small data (none changes an answer; each has a test in
`tests/test_duckdb_optimizations.py`):

- **Parquet footers remembered** (`parquet_metadata_cache`) on every DuckDB connection: a question's chain reads
  the same files at every step, and the footer is now read once per connection.
- **The guards of formulas remembered** (`refused_by_the_guard`, `for_engine`, `forbidden_expression`: pure
  functions of two strings, `lru_cache`). A question asks again and again the same formulas, and sqlglot's parse is
  most of the compilation time of a model with formulas.
- **`httpfs` loaded at the first read in place**, not when the connection opens: a question answered from the local
  parquet cache (or from downloaded files) never loads it.
- **The local cache warmed at the end of a run.** When the run of a materialized model on DuckDB finishes (the wide
  table and the aggregates are written; the gateway asks it with `warm`, on this engine only), the task asks the **preview** queue to read ahead into the
  pod's parquet cache (`ENGINE__PARQUET_CACHE_DIR` and `ENGINE__PARQUET_CACHE_MAX_BYTES`, see
  [configuration](../configuration.md)) the aggregates first, then the wide table, so that the first question after the
  run does not pay the download (measured on a 42 M rows table: 14 s, then 0.5 s). With the cache off the task does
  nothing. It never fails the run: a broker that does not answer, a storage that is down or a file too large for the
  cache are only logged. With several preview replicas **one** of them takes the task and is warmed: the others
  download on their first question, as before.

## Performance of a question on ClickHouse and of a live model: what was decided

Decided and built 2026-12-15 (none changes an answer; the tests compare each with it off):

- **A live model narrows the facts before the joins** (`compile.py`, `_Build.prefilters`). On ClickHouse (server and
  chDB) a filter or a row rule on a plain column of a dimension, with an operator that is never true of a NULL, also
  becomes a semi-join of the facts to that dimension (through the snowflake's tables); the filter stays where it was and
  the joins stay LEFT. Not on DuckDB, where it was measured slower for a filter that keeps a third of the rows, nor on
  BigQuery (not measured), nor for a filter whose values are long (a row rule of thousands of values would be written
  twice towards the server's `max_query_size`). On every engine a filter on the year, quarter, month or day of the
  facts' own date also adds a range on that date. Measured over 5 M facts on the server, cold: 6.9 s to 2.7 s for 2
  regions of 20, 4.1 s to 2.5 s for one segment of 3.
- **Consecutive filters are one `WHERE`** in the text the ClickHouse engines write, instead of a subquery each.
- **The columns of a table are described once per question**, and a single parquet file is given to `s3()` with its
  structure read from its footer (remembered for an hour per process; types it cannot be sure of, and very wide
  files, are left to the server's inference).
- **The server's query cache** keeps the answer to a model's question for `CLICKHOUSE_EXTERNAL__QUERY_CACHE_SECONDS`
  (30 by default, 0 = off), only for the question's own read and only on a server that knows all its settings (24.4
  and newer). Its key is the text of the query, which holds the values the row rules gave the person asking: people
  with different values never share an answer. With the `push` transport the text changes at every question and the
  cache never answers.
- **The server keeps a copy of a materialized model's wide table** (MergeTree, sorted and indexed as the layout
  says) by default from 200,000 rows (`CLICKHOUSE_EXTERNAL__MATERIALIZE_MODEL_MIN_ROWS`, 0 = off). Only the run
  builds it; a question uses it when it is there and reads the parquet otherwise.
- **The columns of an aggregate are remembered** for ten minutes per process: a run writes its aggregates under keys
  of their own.

## Preview switch

The semantic models come out as a **preview**, switched off by default on an installation. One switch, read at every request (a change in the panel reaches the other gateway replicas within 10 seconds):

- **Environment:** `SEMANTIC__PREVIEW_ENABLED` (default `false`; Helm `semantic.previewEnabled`).
- **Panel:** `semantic.preview_enabled` in Administration → Settings (group «Semantic models (preview)»). The panel's value wins over the environment's, as for the other settings; no database change.
- **The pages learn it** from `GET /system/info` (`semantic_preview`). Off: the navigation to the models is hidden («New → Semantic model», the import of a model's file), the pages of `/semantic-models*` say «Semantic models are a preview, switched off on this installation», and the designers of dashboards and reports do not offer a model as a source.
- **The gateway refuses.** Every route whose path has the `semantic-models` segment answers `404` with `{"code": "semantic_preview_off", "detail": …}`, for everyone, an administrator included: whoever wants to see the models switches the preview on. Nobody **runs or reads** a model with the preview off; the **metadata** (a model's name and definition) still shows in lineage and in the Git export, while the trash leaves models out, and a folder that holds models cannot be moved or deleted until the preview is on (the refusal says so).
- **A dataset that asks a model** (`source.kind = "semantic_model"`) is refused in words: at the save of a changed source (a problem of the dataset), at the dataset's fields, and at the render (the tile's own error, never a 500). A source that did not change keeps its saved fields at a save.
- **Flow groups.** A cell of a model starts no run, whichever way the group is run (by hand, on its schedule, by a webhook or an API token): the cell fails with the preview's sentence, and the other cells fail or not exactly as they would with any cell refused. A new cell of a model is refused at the save (422); the gaps' check does not ask the engine about it.
- **Pushmail.** A document that reads a model is refused at once, at the save, in the gaps and at every run, without asking the engine anything.
- **A run already sent to the engine** before the switch was turned off goes to the end and publishes its table: the switch stops what starts after it.
- **The pages read the switch once per session** (`/system/info`): after it is changed, the page is reloaded. If `/system/info` cannot be read, the model page says so instead of saying the preview is off.
- **Elsewhere:** the search, Explore's «Recent» and the home page's next runs do not list models (the other objects are listed as before), and the scheduler writes no model's table on its schedule; the due time is kept, so a model that was due runs when the switch is turned on again.
- **Unchanged:** a dashboard or report with no model answers the same bytes with the switch on or off. On: everything as before.

## Not in this spec

- **Consumers** asking a model in its own terms: the XMLA endpoint serving a model as a cube,
  data APIs, the assistant. Each later, on the `query` route; the materialized table is usable by
  all of them already, as a datasource. Dashboards, reports and Pushmail do ask a model since 1.5.4:
  see [semantic-model-consumers.md](semantic-model-consumers.md).
- **Aggregates of a live model**: later; see «Aggregates» above.
- **Time intelligence beyond `PREVIOUSYEAR`, `YTD` and `PREVIOUSYEAR(YTD(…))`**: other periods (month to date, quarter to date, a
  moving window, the last 12 months), a fiscal year (the year is the calendar year), and calculation groups (a variant such as «year
  to date» applied to many measures at once).
- **Context functions beyond measures**: in a calculated attribute (an attribute is a row's, not a cell's), a distinct count or a
  semi-additive measure inside `RUNNING` and `YTD` (refused with the reason), ranks, and the order of an attribute inside a pivot's columns.
- **Row-level security on datasources** themselves (on every path to a parquet: flows,
  notebooks, exports): here it holds only through the model.
- **Polars** as a model's engine.
- **A following installation applying models' files** (step 3 of [semantic-model-git.md](semantic-model-git.md)):
  export and import as a file, and the models written to Git, are done; production following a branch with
  models is pending.
