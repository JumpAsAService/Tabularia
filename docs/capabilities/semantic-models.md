# Semantic models

A **semantic model** says once what the data means: which table holds the facts (the order
lines, the events), which tables describe them (customers, products, the calendar), how they
join, which measures exist («Revenue», «Margin %», «Distinct customers») and how the attributes
nest (Year → Quarter → Month). Whoever has the right to ask it then asks in those words, a
measure by an attribute, without writing a join or a `GROUP BY`, and gets the same answer as
everybody else.

> [!IMPORTANT]
> **The semantic models are a work in progress, switched off by default:** they may still change
> in ways that are not compatible, so build no production work on them yet. An administrator
> switches them on in **Administration → Settings → Semantic models (work in progress)**, or with
> `SEMANTIC__PREVIEW_ENABLED` (Helm `semantic.previewEnabled`); the panel's value wins, and the
> pages read it once per session, so reload after changing it. Off, **New → Semantic model** is
> not offered, every route under `/semantic-models` answers `404` with the code
> `semantic_preview_off`, and no model is run or read.

A model is an object of a folder, like a flow or a SQL script: it has its versions, it is found
in Explore and in the search, and it is shared through the folder's permissions. It is built on
a canvas, by dragging tables and drawing the joins, and it is asked in the designer, from the API,
or, once it is [materialized](#live-or-materialized), as a table that everything else in
Tabularia reads like any datasource (a model with row rules makes it a
[protected](#the-folder-of-a-table-with-row-rules) one).

## At a glance

| | |
|---|---|
| Where | A folder in Explore, **New → Semantic model**; its page is the designer |
| What it holds | The facts, the dimensions with how they join, the attributes (with the levels of the dates), the hierarchies, the measures, the row rules, the aggregates |
| Two modes | **Live**: every question is one query over the model's tables. **Materialized**: the joined table is written as a datasource and refreshed |
| A question | Measures by attributes, with filters, a sort and a limit: in the designer, or `POST /api/semantic-models/{id}/query` |
| Authority | Whoever may view the model asks it **without reading its tables**: it reads with the rights of whoever published the version |
| Row rules | Each person sees only the rows a permissions datasource allows them; whoever is not in it sees none |
| Engines | ClickHouse (external or chDB), BigQuery and DuckDB, the same answer on each; not Polars |
| Permissions | VIEW on the folder to open and ask it, EDIT to change and publish it, RUN to refresh and schedule it |
| As a file, and in Git | [Export as JSON and import](#export-and-import-a-model) with a matching window; with [Git](#the-models-in-git) on, every publication is a commit of the model's file |

## When you need one

A flow answers one question and writes one table. A semantic model is for the questions you
have not thought of yet: the same facts, asked by region today and by product tomorrow, with the
same definition of «Revenue» for the sales team and for finance. Use one when:

- many people ask the same data, and each should get the same figures, with the same names;
- the people who ask should not need the rights to read the tables underneath, or should see
  only some of their rows;
- a figure is a ratio, a distinct count or a stock, that cannot be summed from a table that
  someone already grouped.

For a table computed once for one report, a [flow](flows.md) or a [SQL script](../sql-scripts.md)
is simpler.

## Making one

1. In a folder of Explore, **New → Semantic model**. It is made empty, under the first free name
   «New semantic model», and its page opens.
2. In the **Diagram** tab, add the tables and draw the joins ([below](#the-diagram)).
3. Turn columns into attributes and measures; try the model in the **Question** tab.
4. **Verify**, then **Publish**. Until then the model can be asked only in the designer, by whoever
   may edit it.

The top bar has the name, the state (**Draft**, **Published**, or «Draft changed after v3»),
**Publish**, **Verify**, the mode (**Live** or **Materialized**), save, copy and delete. The page
follows the rules of every page: Chrome and Firefox, shortcuts that have a Mac route and one for
a laptop without function keys, and the five languages.

## The diagram

The **Diagram** tab draws the model as a canvas.

- **On the left, the catalog**: the datasources you may read, by folder, with a search. Drag one
  onto the canvas, or press its plus button (the same, with no mouse). **From a database…** opens
  the dialog that makes a datasource of a table of a connection, in the model's folder: the new
  datasource is a table of the canvas at once, and its columns appear when its first import ends.
- **In the centre, the canvas**: each table is a card with its alias, its datasource, a **facts**
  badge for the facts, its problems and its repeated-key warnings, and its columns with their
  types. Pull a card's left or right edge to make it wider. A toolbar has the zoom, fit to view, **Arrange** (the automatic layout) and **?** (a
  short help with the same steps).
- **On the right**, the measures, the hierarchies and the row rules, and under them the
  inspector of what is selected: a table, a join, an attribute, a measure, a hierarchy or a rule.

The first datasource dropped is the **facts**: the table that holds what is measured. Every
other one stays **loose**: it is on the canvas, drawn with a dashed edge, and is not part of the
model until you join it, when it becomes a **dimension**, which describes the facts (or another
dimension). Nothing is joined for you: you decide each relation by dragging.

### Joins

A join is drawn by **dragging from a column of a table of the model to a column of a loose table**
(or the other way round): the loose table enters the model as a dimension joined on those two
columns, and the arrow goes from the table where you started to the dimension, which is looked up
by its key. A dimension already in the model is joined to another the same way.

- Two loose tables are not joined to each other: join one of them to the model first. Next to
  **Verify** the page says how many tables are not joined; it does not stop you from saving or
  publishing, and a loose table is not part of the model. Take one off the canvas with its X.
- Dragging onto a dimension that already joins from that table adds a pair of columns (a
  compound key); onto one that joins from another table asks whether to replace the join.
- Every join is **many-to-one and a left join**: a fact row whose key finds nothing in the
  dimension keeps its measures, with empty attributes. There are no cycles and one path between
  two tables. A bridge table is the one exception: see [Many-to-many](#many-to-many-through-a-bridge-table).
- Click an arrow to see its pairs, add or remove one, **Reverse** it (when the other table is
  not the facts and this one has the key columns) or **Remove the join**: the table and what hangs
  from it leave the model, with their attributes, and stay on the canvas, loose, after asking.
- A **repeated key** (two rows of the dimension with the same key) multiplies fact rows and
  inflates the sums. It is a **warning, not a block**: see [Verify](#verify).

Without a mouse: add a datasource with the button on its entry, join a column with its **Join
to…** button, move between the cards and the arrows with Tab, open one with Enter and remove the
selected join with Delete. Where the cards sit is saved with the model and changes no answer.

### One table in several roles

The same datasource may be on the canvas more than once, each time joined from its own column: a
calendar reached by the order date and again by the ship date is two tables of the model, `calendar`
and `calendar_2`, each with its own attributes, filters and row rules. Add the datasource again from the
catalog (its plus button, or drag it onto the canvas) and join a column of the facts to it. The card shows the
alias as its title, and an attribute made of a column of a table whose datasource is on the canvas
under another alias too is named «Column (alias)», so the two roles are told apart: «Month (calendar)»,
«Month (calendar_2)». Rename an alias with its field in the inspector and every formula that uses it follows.

### Many-to-many through a bridge table

Some relations are many-to-many: one fact row belongs to several things (a sale with several promotions).
Put a **bridge** table between them: join it from the facts, select its join and turn on **Many rows for one
key (through this table)**; join the table that describes the things (the promotions) from the bridge as an
ordinary dimension. The arrow of the bridge is drawn thicker, with an «∞».

- **A measure reads the facts, and the tables reached without crossing the bridge.** One that reads a column of the
  bridge, or of what lies beyond it, is refused by **Verify**, with the measure's name: summing it would count a fact row once for
  each of its bridge rows. Use that column as an attribute or a filter instead.
- **Grouping** by an attribute beyond the bridge counts each fact row **once in each group it belongs to**: a sale
  with two promotions is in both rows, so the groups do **not** add up to the total. The Question tab says so, and marks these
  attributes with a «many» badge (also in the hierarchies, the grains and the semi-additive lists, where they cannot be chosen).
- **Filtering** by such an attribute keeps a fact row when **at least one** of its bridge rows matches, and counts it once,
  however many match. Two filters on the same bridge must hold of the **same** bridge row. A filter also narrows the groups of
  that bridge: only the bridge rows that pass give their groups.
- **«Is not» and «not in» keep a row that has other bridge rows too.** A fact row with two bridge rows, one that is the excluded
  value and one that is not, is kept: the second one passes. To leave out the rows that have the excluded value at all, that
  value cannot be asked with a filter here; ask the question grouped by the attribute and read the groups.
- **A row rule on such an attribute is a filter of the same kind, and that matters for who sees what.** A person who is allowed one
  value sees a fact row that has that value, with the **whole** amount of the row, even when the row also has other values they are not
  allowed. Use a row rule on the facts' own attributes (or on a table reached without a bridge) when the amounts must be split.
- **A question that uses nothing beyond the bridge does not join it**: its totals are exact and as fast as before.
- Every kind of measure gives the deduplicated answer: sums, counts, averages, `COUNTDISTINCT`, `SUMIF` and `COUNTIF`, and
  the semi-additive ones. Columns (a pivot) and a drill work the same.
- **A materialized model's table holds no attribute beyond the bridge** (one row per fact row). A question that uses
  one is answered from the model's own tables, as when the table is not of the published version; an aggregate's grain cannot
  name one. A semi-additive list cannot name one either.
- Limits: at most 4 many-to-many joins in a model, and no bridge from a table that is itself beyond a bridge (one bridge
  on a path). **Verify** does not warn that the key of a bridge repeats: it is expected.

## Attributes, dates and hierarchies

An **attribute** is what a question groups and filters by: a column of a table (Region, from the
customers), or a **formula** that reads, row by row and with no aggregate, the columns of its table
and of the tables it joins through (`IF([customer.age] < 30, "Under 30", "30 and over")`).
The button on a column of the diagram adds it as an attribute; **Calculated** adds a formula.

A date attribute with **dates** on has its **levels**: Year, Quarter (1 to 4), Month (1 to 12),
Day and Week (the Monday of the ISO week). They are asked as `Order date.year`, `Order date.month`
and so on, and can be dragged from the model's list like any attribute.

A **hierarchy** is an ordered list of attributes (Region → Customer; Year → Quarter → Month). It
is a way to drill down in the Question tab (see below); a question may group by any attributes. An
attribute can be **hidden**: it is not offered alone but stays for hierarchies, filters and row
rules, and a hierarchy's hidden levels are asked through the hierarchy.

An attribute can be **sorted by** another: a month's name comes out in the order of its number
(January, February, March), not alphabetically. The inspector's **Sort by** names an attribute of
the same table, or a date level of one of its dates (`Order date.month`). The key is not a
grouping: a name that has two keys stays one group, and takes its smallest key. The order is used
wherever the attribute is in the rows: the default order of the answer, a sort by the attribute
(either direction), what `RUNNING` and `PREVIOUS` run along, the cut of a `limit` and the drill.
The columns of a pivot keep the order of their values. An aggregate can answer such a question
only when the key is in its grain too. The key cannot be the attribute itself, cannot have a sort
of its own, and cannot be on another table; an attribute beyond a many-to-many join cannot have one.
Renaming the key renames it here; removing it leaves the reference and the check refuses the model.
A year to date accumulates a month's name in the order of its key; with the name in the rows and no month (or day) of the date, the period
is the date's finest level there (a quarter) and the answer says so in a warning (`ytd_period_is_the_level`): add the month to the rows.

Names are unique across attributes and measures. A name with a backslash, or one that starts with `__tab_` (the engine's own column names), is refused.

## Measures

A **measure** is an aggregate expression, written in the formula language of the
[reports](report-functions.md) with the columns as `[alias.column]`:

```
SUM([order_rows.quantita] * [order_rows.prezzo_unitario])
ROUND(100 * ([Revenue] - [Cost]) / [Revenue], 1)
COUNTDISTINCT([orders.cliente_id])
```

- **Every column sits inside an aggregate**: `SUM`, `AVG`, `MIN`, `MAX`, `COUNT`,
  `COUNTDISTINCT`, `SUMIF`, `COUNTIF`, with arithmetic and functions around them
  (`IF(COUNT() > 0, …)`). A measure may use another by its name, `[Revenue] - [Cost]`, with no
  cycles.
- **A ratio is a ratio of sums**, computed after the grouping: «Margin %» for a region is its
  margin over its revenue, not the average of its customers' percentages.
- **Not allowed**, because a model has no row order and no page: `FIRST`, `LAST`,
  `ROWNUMBER`, `LOOKUP`, `PAGE`, `PAGES`, `REPORT`, `PARAM`.
- **A measure can look outside its cell**: `TOTAL([Revenue])` is the revenue of every row the
  question lets through, on every line; `PERCENT([Revenue])` is the line's share of its group
  (the group above it in the rows, and with columns each column adds to 100 %);
  `UNFILTERED([Revenue])` is the line's revenue without the question's filters. Name attributes
  in quotes to choose the group: `TOTAL([Revenue], "Region")`, `PERCENT([Revenue], "Region")`,
  `UNFILTERED([Revenue], "Year")`. They are right for every measure (the total of a distinct
  count is the distinct count of all the rows, not the sum of the lines), they never show a row
  the asker's rules hide, a `limit` does not change them, and a question can ask for at most six
  different views. `TOTAL` and `UNFILTERED` exist only in models; a report refuses them. In the designer the
  formula field lists the functions a model has (a report's `PARAM` or `FIRST` are underlined),
  and a measure that looks outside its cell has a badge in the field list and a line under its formula.
- **A measure can work in the order of the answer**: `RUNNING([Revenue])` is the revenue added up
  from the first line of its group to this one, `PREVIOUS([Revenue])` the revenue of the line above
  (empty on the first), and `[Revenue] - PREVIOUS([Revenue])` the change on it. The group is the
  one above (the running total restarts at each year of «Year, Month»), or the attributes you
  name: `RUNNING([Revenue], "Month")`; with columns each column runs down the rows by itself. The
  order is the one of the answer: the question's sort, then the attributes ascending; sorted by revenue,
  descending, `RUNNING([Revenue]) / TOTAL([Revenue])` is the cumulative share of a Pareto chart. A
  running average is the running sum over the running count, a running ratio the ratio of the running
  sums. `RUNNING` is not for measures that count distinct values or are semi-additive (the sentence
  says which); `PREVIOUS` is for every measure. A question cannot be sorted by a measure that uses
  them. Nothing more is read from the tables, and a `limit` shows each line with its complete value.
  In a pivot they follow the rows that have data, not the cells the pivot draws: a cell shown empty (a region with no sales in
  2025) is no row, so its running total is empty and the «previous» of that region's 2026 is its 2024.
- **A measure can look at the year before**: `PREVIOUSYEAR([Revenue])` is the revenue of the same period one year
  earlier, shown on this year's line: in «Year, Month» each month shows the same month of the year before, and a filter on 2026
  compares with 2025. The change on the year before is written by you, `[Revenue] / PREVIOUSYEAR([Revenue]) - 1`. Where the year
  before has no rows the value is empty, not zero, and a line that existed only a year ago is not added. The question must
  say which year it is about: the year, the day, the date or the week in the rows, or, with none of them, a filter on the date that has an
  end on both sides (`=`, `in`, `between`, or a start and an end); a start or an end alone is refused, because the year before would
  have an open end. Months or quarters of every year together have no «year before» and the answer says so, and a week cannot be asked together
  with days or the date. With more than one date in the question, name it:
  `PREVIOUSYEAR([Revenue], "Order date")`. The 29th of February stays in its month and its year; the day 29 February itself has no
  year before, and a filter whose value is the 29th goes to the 28th or to 1 March, whichever keeps the meaning of its operator (`<=` and `=` the 28th, `<` and `>=` 1 March). A filter on a year made from the date (an attribute of your own, not a level of the date) is not moved back: the answer warns you and says which level to filter on. It is right for every measure,
  models only (a report refuses it), and counts as one of the six views.
- **A measure can add up the year so far**: `YTD([Revenue])` is the revenue from 1 January of the line's year to the end of its period:
  in «Year, Month» each month shows the year up to that month, and it starts again in January. A ratio or an average is worked out over the
  sums (the year's revenue so far over the year's orders so far), not averaged. Filters on a month, a quarter or a day do not cut the
  accumulation: asking only March, `YTD` of March still starts in January; a filter on the year does apply. The question must show a month, a
  quarter or a day (or the date), and know the year: the year in the rows, the day or the date in the rows, or a single year in a
  filter; the years alone, a week, months of every year together and a distinct count or a stock are refused with what to do. Rows with no
  date are left out. A filter on an attribute made from the date (not a level of it, such as a month's name) does cut the accumulation, and the
  answer warns you and names the level to filter on; showing such an attribute next to the months does not. With more than one date in the
  question, name it: `YTD([Revenue], "Order date")`. It is right for sums, counts,
  averages, minima, maxima and ratios of them, models only (a report refuses it), and counts as one of the six views.
- **The day in the rows.** When the question shows the day, an attribute that is the day of the date in another form (a weekday, the
  label of a period, a column of a calendar joined by the date's single column, also when the date is on the facts and the
  calendar is joined through them) is not a key of the year before and does not split the running total: each day finds its own
  day a year before. An expression that reads columns the date does not decide (the days of a delivery, an `IF` between the date
  and a region) does split it, and is a key. Two warnings, which change no result, say where the answer may mislead:
  `previous_year_period_is_the_attribute` (an attribute calculated from the date stays a key because no day is in the rows) and
  `ytd_attribute_taken_for_calendar` (a column of the date's own table, not joined by the date, is taken for part of the calendar).
- **The year so far, a year ago**: `PREVIOUSYEAR(YTD([Revenue]))` is what the year had reached at the same point of the year before:
  in «Year, Month» filtered on 2026, March shows the year up to the end of March 2025, which is February's total when March 2025 has no sales.
  Everything said of `YTD` and of `PREVIOUSYEAR` holds (the year in the rows or fixed by a filter, no week, no distinct counts or stocks,
  the name of the date when the question has two, the warnings about filters on attributes made from the date), and the filters on a month, a
  quarter or a day do not cut the year before's accumulation. A period that had sales a year ago and none now is not added as a line.
- **The functions around the aggregates** are a closed list, the same on every engine:
  arithmetic and comparisons, `IF`, `IFS`, `ISNULL`, `COALESCE`, `ROUND`, `ABS`, `FLOOR`,
  `CEILING`, `POWER`, the text functions, `DATE`, `YEAR`, `MONTH`, `DAY`, `WEEKDAY`, `DATEADD`,
  `DATEDIFF` and `TODAY`. A function outside the list is refused when the model is checked,
  naming it, with the characters of the formula that carry it. Some differ in small ways from the
  reports so that every engine agrees (`ROUND` is half away from zero; `DATE(2023, 2, 29)` is
  empty); the designer's message says which.
- A measure has a **format** (`#,##0.00 €`, `0.0"%"`, `0%`, or a preset), a description, and two
  marks: **certified** (a badge, for whoever has EDIT to say «this is the figure to trust») and
  **hidden**.
- Time intelligence: the same period last year is `PREVIOUSYEAR`, the year so far is `YTD` and the year so far a year ago is `PREVIOUSYEAR(YTD(…))`, above.

A measure that is a stock, a balance or a headcount can be made [semi-additive](#semi-additive-measures).

## Trying it: the Question tab

The **Question** tab asks the model. Beside it are the attributes (a date one with its levels)
and the measures, to be dragged, or added with their plus button or with Enter, into **Rows** and
**Values**; above, the **filters** (is one of, is none of, between, is empty, is not empty, and
the comparisons); the answer is a table below, with **Show chain**, the operations the engine ran.

**Columns.** The **Columns** area beside Rows spreads the values of its attributes into columns:
*Revenue* with *Category* in Rows and *Channel* in Columns is a grid with a column for each channel,
and empty where a category has no sales through it. A column is named after its value (an empty value
is `null`, several attributes are joined with `_`); with several measures the header has two lines,
the value over the measure. As in a flow's pivot there are at most **500** columns, only the
combinations that exist are made, and more is an error. Columns need a measure, an attribute is in
Rows or in Columns, and the sort can only name attributes of the Rows. The limit counts the rows of
the grid.

**Hierarchies.** The list has a **Hierarchies** group: drag one to Rows (or use its plus button, or
Enter): its first level goes there, even a hidden one. In the answer a value of that level opens: a
click (or the right arrow) shows the rows of the next level under it, a step in, and the row stays where
it is with its own numbers; another click (or the left arrow) closes it. Open as many as you like, each
level opens the next, and **Close all** closes them together. The numbers of the rows under a value are
asked of the engine, never added up in the page, so averages and distinct counts are right at every
level. A share (`PERCENT`) is of the value opened; a `TOTAL([Revenue])` there is the total of that
value, not of the whole question, and a line under the rows says so. With another attribute in Rows,
the rows under a value keep the one of their row. Change a filter, a measure, a column or the sort,
and what is open stays open. The last level goes no further, and a level of a date works like any
other.
Every date comes with its hierarchy, year › month › day, named as the date: drag it to Rows and
open a year to see its months, a month to see its days. For a date added before this, the
inspector of the attribute has **Add its hierarchy**.

It asks **the draft as it was saved**, so an edit is tried before it is published, and it says
when the page holds changes that the answer does not have. **Ask the published version** asks what the
consumers ask instead: that is the one that reads a materialized model's table and its aggregates. The
question is then made with the names of that version, whatever the draft on screen calls them. A model
you can only read shows the published version. An answer cut at 1,000 groups says that more exist. While a question runs,
**Ask** becomes **Stop**: it stops the question on the engine too, not only on the page (a newer
question stops the one before by itself).

## Verify

**Verify** checks the model without asking anything: the shape (aliases, joins that form a tree,
unique names), that the datasources exist and that you may read them, and every formula, with the
problem shown next to the item that has it. With it, the engine **scans the dimensions' keys**:

- A key that repeats is a **warning**: the model is saved, published and answered all the same,
  and the warning names the table, the key and how many keys repeat. Sums that go through that
  table are inflated; a question that does not need the table does not meet the repetition.
- The check runs on demand, at every publication and at every materialization. An answer carries
  the result of the last check.

A publication whose formulas have a problem is refused, with the problems by item; a key that
repeats does not refuse it.

## Draft, publishing and versions

Editing changes the **draft**; **Publish** freezes a **version** and points the model at it. What
consumers, schedules and flow groups use is the published version; the designer asks the draft, unless
it is told to ask the published version. A
model never published is asked only in the designer.

- The page says «Draft changed after v3» when the draft differs from what is published.
- **Versions** lists them, with the one **in use**; **Restore into the draft** brings an older one
  back, and what is published stays as it is until you publish again.
- If someone else saved the draft while you were editing, the page says so and keeps your changes:
  **Load their draft**, or **Keep mine and save over it**. **Publish** sends the hash of the draft you
  looked at, so a draft saved by someone else since is never published unseen: the same message.
- If the gateway refuses a save or a publication because you may no longer edit the model, the page
  becomes **read-only** with a message; what you typed stays on screen, unsaved.
- If the model cannot be read at first, the page offers **Try again**.
- **Delete** puts the model, with its versions, in the [trash](trash.md). The datasource a
  materialized model wrote stays, and so do the runs in the history.
- **Duplicate** makes a live draft: the copy has no table of its own yet, and leaves the aggregates,
  which are written with one.

## Who can do what

| To | You need |
|---|---|
| See the model, read its definition, ask its published version | VIEW on its folder |
| Ask the draft, show the chain, save, publish, restore, rename, move, duplicate, delete | EDIT on its folder |
| Refresh the table now, set its schedule | RUN on its folder (and EDIT on the folder it writes to) |
| Add its tables | read access to each datasource: a model you save names only those you may read |

Administrators see every model.

### With whose authority a question reads

A model is **the governed way in**: one gives people the model, not its tables.

- A question on the **published version** reads **every table of the model with the rights of the
  person who published it**, checked again at every question. The person asking needs none of those
  rights. If the publisher no longer reads a table, or has left, the model answers that it must be
  published again by someone who does, and names no table that the asker cannot see.
- A question on the **draft** (the designer, EDIT only) reads with **your own rights**: whoever
  builds a model sees only what they may read.
- The **runs** of a materialized model are listed for whoever sees the model. How many rows they
  wrote, where, and why one failed are told only to who also sees the folder of its table: those
  counts are over every row.
- The chain of operations of a published version is shown only to someone who reads every
  table of the model themselves, because it holds their sources.
- **Row rules** then decide which rows each asker sees.

Every question is in the audit log as `semantic_model.query`, with the measures, the attributes,
the filters and the datasources read; so are creating, saving, publishing, restoring, deleting,
running and scheduling a model.

## Row rules

Row-level security lives in the model, the one place that every question goes through.

A **row rule** names an attribute and a **permissions datasource**: a table, fed by hand or by a
flow (from an HR registry, say), with a column that says **who**, a person (their e-mail) or a
group of Tabularia, and a column with an **allowed value** of the attribute. In the designer: **Add
a row rule**, then the attribute it filters, the datasource, and the two columns.

| In the permissions | The person sees |
|---|---|
| a row for them (or one of their groups) with the value `Online` | the rows whose attribute is `Online` |
| a row for them with the value `*` | every row, empty values included |
| nothing for them | **no rows**, and the answer says so: «No rows are visible to you in this model» |

- The rule is a **filter added to every question**; it adds no column and multiplies no row. The
  attribute may be on any table of the model: a rule on the Region of the region table filters the
  facts through the joins, even for a question that does not ask for the region.
- Several rules are **combined with and**: a person sees the rows that every rule allows.
- **Closed by default.** Whoever is not in the permissions sees nothing. Administrators follow the
  rules like everyone else.
- A group is matched by its name, together with the asker's e-mail. **A group whose name contains
  an `@` is ignored**, so that a group made by a single sign-on from a text that looks like a
  person's address cannot give its members that person's rows.
- The permissions are read by the model with its own authority: the people who ask it need not
  read them. Whoever can **write** the permissions datasource decides who sees what: give that
  datasource's folder fewer editors than the model's. In the row rule's editor, whoever edits the
  model sees **who can write that datasource** (people and groups, a handful and «and N more») and
  a **warning when someone can write the permissions but cannot edit the model**. The names are
  told only to whoever manages the datasource's folder; anyone else gets the warning without them.
- On a [materialized](#live-or-materialized) model the rules are never written into the table: a
  change to the permissions holds at the next question, with no new run. Read directly, the table
  carries no rules: so it is [protected](#the-folder-of-a-table-with-row-rules) (only holders of `*`
  on every rule read it, on every road), and a model with row rules writes it only
  [where every reader sees every row](#the-folder-of-a-table-with-row-rules).
- An answer is shared only between people whose row rules give the same values: the key of the
  dashboards' cache and of ClickHouse's query cache is the compiled question, which carries those
  values. It is never shared between people who see different rows.

### Trying the rules: ask as

In the **Question** tab, whoever has EDIT on a model that has row rules sees **Ask as**: it is
yourself by default, and **Change** finds a person (from two characters of the e-mail or the name) or
a group. The question is then answered with **that person's rules** (their e-mail and groups), or
with only that group's, and a band above the answer says so: «Answer as … : the row rules are
…'s». Only what the rules see changes: the tables are read with the authority they always are, the
answer is never kept, and the audit records who the question was asked as. A group whose name
contains an `@` cannot be asked as, a person who is not active either. A model with no row rules
ignores it. On the **published** version, asking as someone else needs that you can read every table
the model reads, as the chain does: the published version reads its tables with its publisher's
rights, and the rules of someone who sees more must not hand you rows of tables you cannot read.
Through the API it is the `as` of the question (`{"user_id": 7}` or `{"group_id": 3}`), which needs
EDIT.

## Live or materialized

In **Live** mode every question is compiled to one query over the model's own tables, joins
included, and answers with the data as it is.

In **Materialized** mode the model also writes **the joined table** as a datasource, in the
folder and under the name you choose. The table has the facts' grain (one row for each fact row)
with every attribute as a column (the hidden ones too: a filter may still use them, and a question
over the table must answer as the live model does; so **hidden is not secret**, and whoever reads the
table's folder reads a hidden attribute as any other column), the levels of the dates among them, and the fact
columns the measures use. It holds no measure values: measures are aggregates, computed when the
table is asked. The datasource shows in Explore, in the [lineage](lineage.md) as the model's
output, and anything reads it as it reads any other: flows, reports, dashboards, data APIs, the
assistant. A model with row rules is the exception: its table is
[protected](#the-folder-of-a-table-with-row-rules).

To use it: switch the mode in the model, choose the output's name and folder, **Publish**, then
write the table.

### Refreshing it

- **Refresh now** (RUN only) writes the table from the **published** version, never from the draft.
  The first write creates the datasource; the next ones add versions to it. One write at a time: a
  second one answers «already running».
- **Schedule** sets a cron ([scheduling](scheduling.md)): the scheduler writes the table with the
  rights of whoever set it, checked again each time. Publishing a version that is not
  materialized clears the schedule.
- A **Semantic model** cell in a [flow group](flow-groups.md) refreshes the model after the flows
  that feed its tables, and waits for it. The group cannot be saved with the cell of a model whose
  published version is not materialized.
- The model's page shows the datasource with a link, the last runs (when, how many rows, which
  version, who or what started them) and the **warnings of the last run**, such as «Keys of
  customer repeat on 12 values». A run still writes when a key repeats.
- A write uses the rights of whoever launches it, **not** those of the publisher: RUN on the
  model's folder, EDIT on the output folder, read access to every table.

### When a question reads the table

A question reads the wide table (one table, no joins) **only when it was written from the version
now published**. A model published again since is asked live, over its own tables, until the next
write, so an attribute added meanwhile is never missing from the table it reads. The figure is the
same either way, within the engines' tolerance for floats.

### Faster filters on the table

On DuckDB and ClickHouse the table is written **sorted** by the columns questions filter by most: first the attributes of the row
rules, then the main date of the model (BigQuery writes it as it comes). A filter on a rule or on a range of dates then reads less
of the table: the more the filter narrows the first columns of the order, the less it reads (a range of dates helps less when
the rules come first). On ClickHouse, when the administrator has switched on copies on the server, the run also builds the table's
copy there, sorted and with indexes on the dates, the numbers and the text attributes, so it is ready after the run and the first
question does not wait for it. The copy of the previous run is dropped some time after the new one is ready; a copy nobody asks
for in a week, or any copy once the administrator switches the copies off, is let go as the others are.

### The folder of a table with row rules

The table of a model with row rules is **protected**. Read directly (Explore, a flow, a SQL
script, a notebook, a report's or a dashboard's dataset, a copy of it, a data contract, the dbt
export), it is read only by whoever has `*` on every rule, administrators included. The data APIs,
share links, notebook apps, Pushmail and the AI services never read it. The tables written by
earlier runs, and those of a model in the trash, stay protected. For an administrator this is a
barrier against accidents, not a security boundary: they can change the model or its permissions.

A model with row rules writes its table **only into a folder whose readers all have `*` on every
rule**. The readers are every active person with VIEW on that folder, administrators included. If
not, publishing the materialized version and every write are refused, naming up to five of the
people who would see too much (and how many more); a write started by a schedule or a group says
how many, not who. The check runs again at every write, because readers and permissions change.

### Going back to live

Switch the mode back to **Live** and publish. The datasource is kept, as it is the person's to
delete; nothing refreshes it any more, and the schedule is cleared.

## Aggregates

A question that reads every row of the facts can take seconds when they are millions. An
**aggregate** is the model summed at a grain you choose: a table of the grain's attributes with the
measures' parts, thousands of rows instead of millions, written beside the materialized table and
read in its place by the questions it can answer. The answer is the same.

In the model's **Aggregates** group, **Add an aggregate**, name it and pick its **grain** from the
attributes and the levels of the dates (`Order date.year`). Aggregates belong to **materialized**
models: they are written by the same run that writes the table (Refresh now, the schedule, the
cell of a flow group) for the **published version**, and the group says for each one «Written for
version 3: 120 rows» or «To be written». A model published again makes the written ones stale until
the next run, and then it is asked as before.

**Let each run choose more.** You need not guess which grains are worth it. With this switch, on by
default when a model becomes materialized, every run also writes up to 8 aggregates of its own
choice: those that would save the most reading, given what the model was asked in the last 30 days in
the designer, the dashboards, the reports and the API. Only the names of the measures and
attributes are looked at, never the values of a filter nor who asked. A model nobody has asked yet
starts from its main date, its hierarchies and its texts. Every run chooses again, so the
tables follow the questions; the group lists the ones there are, each named after its grain. A
table under 100,000 rows gets none, since it is fast as it is. If the choice fails the run does not.

**Which one answers.** Automatically, with no choice to make: a question goes to the **smallest**
written aggregate of the published version that covers it, else it reads the table or the
tables as it always did. On an external ClickHouse, which keeps a copy of the table and of every
aggregate, a question that filters weighs the two first: the sorted table can have fewer rows to
read than a larger aggregate. The answer is the same either way. An aggregate covers a question when:

- every attribute in the rows, the columns and the filters is in its grain (a date level is found
  when the grain holds the date itself);
- every measure can be rebuilt from it: sums and counts are added up, minima and maxima taken again,
  an average comes from the sum and the count kept beside it, and a measure computed around
  aggregates (a ratio of sums) from its parts;
- a **distinct count** is asked at **exactly** the grain: distinct values of two groups cannot be
  added, and there are no approximate counts;
- a **semi-additive** measure has every attribute of its list in the grain, and is a sum, count,
  minimum or maximum (an average along an attribute is read from the tables);
- the asker's **row rules**, those that are not `*` for them (also when an editor asks as someone
  else), are on attributes that are in the grain: the rule filters rows, and the aggregate needs the
  attribute to filter.

A question that is none of these is not an error: it is read from the tables. **Explain** (the
designer's «Show chain», with **Ask the published version**) says which tables could answer and which was
read, and the audit of the question too. The draft is never answered from an aggregate.

The files are written by the engine as the table is, never through the gateway and never all in
memory, and each one is worked out **from the wide table** the same run has just written: an aggregate
and the table give the same figures, even when a key repeats. A measure that depends on the day
(`TODAY()`) is not stored in an aggregate; a question that uses it reads the table. A run that fails
leaves none of the files, and a run that succeeds replaces those of the one before. Nobody opens the
files by themselves, administrators included: only a question of the model reads them. An aggregate is
only as fresh as the run that wrote it, as the table is. The group says what the **published**
version has: an aggregate added or changed in the draft is «not in the published version» until
published and run.

## Semi-additive measures

A stock, a balance or a headcount adds up across products, branches and customers, but **not
across time**: the stock of March is the stock of its last day, not the sum of its days.
Ratios, averages and distinct counts need nothing of the kind; a **semi-additive** measure does.

In the inspector of a measure, **Semi-additive** lists the attributes the measure is **not added
along**, and what is **taken** along each:

| Take | What the measure takes along that attribute |
|---|---|
| Last value | the value at the largest value of the attribute that has data |
| First value | the value at the smallest |
| Smallest, Largest | the smallest or the largest |
| Average | the average |
| Sum | the sum |

«Last» and «first» mean the last or the first value **with data** in the group, not the
calendar's last day: a month whose last day has no row takes its last day that has rows. A
day whose figure is empty is not a day with data either.

**The order of the list is part of the meaning.** The measure is first added at the grain of the
question and of every attribute of the list; then the attributes are collapsed **one at a time,
from the last of the list to the first**, each with its own take. Take a `Stock` measure,
`SUM([stock.qty])`:

- **[Warehouse: Sum, Date: Last value]**: the last day of each warehouse is taken first, then the
  warehouses are added. A warehouse that last had a row last week counts with its figure of
  last week.
- **[Date: Last value, Warehouse: Sum]**, the other way round: the warehouses are added day by
  day, then the last day with data of all of them together is taken. A warehouse with no rows
  that day drops out.

The designer shows the order and a note that explains why it matters; **Move earlier** and **Move
later** change it, with no drag, and **Add an attribute** adds the first free attribute, a date
first, taking the last value.

Which attributes are collapsed depends on the question:

- An attribute **asked at its own grain** is not collapsed: each day shows its own stock.
- A **coarser level** of the same date (`Date.month`) is collapsed within each month: the stock of
  each month's last day.
- An attribute **not asked at all** is collapsed over the whole range the filters leave: the
  stock «now» is that of the last day.

Only the measure's own aggregate is semi-additive. An arithmetic measure over a semi-additive one
(`[Stock] * [Average price]`) takes each as computed, at the grain asked. A measure that only
does arithmetic over other measures has nothing to collapse, and cannot have a list. Renaming an
attribute renames it in the lists; removing one **leaves** the items that name it, because
dropping them would turn a stock into a sum over time without a word, and the model cannot be saved
until they are changed or removed. A materialized model reads its table for these measures like
any other.

## Engines

A model runs on **ClickHouse** (external, or the embedded chDB), **BigQuery** and **DuckDB**.
**Engine**, in the designer's bar, chooses the one every question of the model and its runs are
computed on, for whoever asks; **Default engine** leaves it to the installation. The choice is part
of the model: it is saved with the draft and takes effect when published. If the administrator
turns that engine off, the model's questions are refused, saying which engines can be used, until
another is chosen. The same question gives the same answer on each,
within the standard tolerance for floating-point numbers; it may differ from a report's total in
the last digit of a float. **Polars** is left out: a model asked there answers that it needs
another engine ([engines](engines.md)).

## Asking from outside

`POST /api/semantic-models/{id}/query`, with an [API token](../api.md) or a session. The question
names measures and attributes by their names in the model:

```bash
curl -s -X POST "https://tabularia.example.com/api/semantic-models/12/query" \
  -H "Authorization: Bearer $TABULARIA_TOKEN" -H "Content-Type: application/json" \
  -d '{"measures": ["Revenue", "Margin %"],
       "attributes": ["Channel", "Order date.year"],
       "filters": [{"attribute": "Order date.year", "op": "in", "values": [2025, 2026]},
                   {"attribute": "Channel", "op": "not_in", "values": ["Online"]}],
       "sort": [{"by": "Revenue", "direction": "desc"}],
       "limit": 100}'
```

```json
{
  "columns": [{"name": "Channel", "kind": "text", "format": null},
              {"name": "Order date.year", "kind": "number", "format": null},
              {"name": "Revenue", "kind": "number", "format": "#,##0.00 €"},
              {"name": "Margin %", "kind": "number", "format": "0.0\"%\""}],
  "rows": [{"Channel": "Supermercati", "Order date.year": 2026, "Revenue": 1204311.5, "Margin %": 31.2}],
  "truncated": false,
  "warnings": [],
  "datasources": [{"id": 41, "name": "order_rows"}],
  "version": 3,
  "engine": "duckdb"
}
```

(The figures are an illustration.) The fields of the question:

| Field | |
|---|---|
| `measures`, `attributes` | names in the model; a date level as `Name.year`, `.quarter`, `.month`, `.day`, `.week`. Up to 200 of each |
| `columns` | attributes whose values become columns, as a flow's pivot: at most 500 distinct combinations (more is a 422), named after their values (`null` for empty, several joined with `_`); needs a measure; an attribute is in `attributes` or in `columns`; `sort` then names attributes of `attributes` only. The answer's columns for them carry `pivot` (`attributes`, `values`, `measure`); `limit` counts the rows of the answer |
| `filters` | on attributes, combined with and: `=`, `!=`, `in`, `not_in`, `<`, `<=`, `>`, `>=`, `between`, `is_null`, `not_null`. Values are checked against the attribute's kind (a date as `2026-01-31`) and never pasted into SQL text; `!=` and `not_in` leave out the rows where the attribute is empty |
| `sort` | `by` a measure or attribute, `direction` `asc` or `desc`. Empty values come last |
| `limit` | 1 to 10,000 (the designer asks 1,000); `truncated` says that more groups existed |
| `version` | `published` (the default) or `draft` (EDIT) |
| `explain` | `true` adds the `chain` of operations, for an editor who reads every table of the model |

`warnings` carries the keys that repeat, from the last check. A model never published answers
409 («not published yet»); someone who does not see the model gets its 404. A read-only API token
may ask a model; it may not check it. Nothing is cached: the answer says `Cache-Control: private,
no-store`.

## In dashboards and reports

A dashboard or a report can ask a model: **New dataset → Semantic model**, a model that is
published and that you may view. The dataset is a question (measures, attributes and filters), and
each tile reads it at its own grain: a tile at another grain uses another dataset, which the
designer makes for you. See [Dashboards](dashboards.md) and [Reports](reports.md).

- **The published version, as the person who looks.** The model's draft is never read. Whoever looks
  needs VIEW on the model, and the question leaves with their identity: the [row rules](#row-rules)
  give each person their own rows, and every read is audited.
- **What does not add up is never added up again.** A ratio, a distinct count or a stock is never
  summed from rows of another grain. A report refuses an aggregate that would; the designer offers
  **Ask the model at this grain** and **Add the total**, and Excel keeps `SUBTOTAL` only for what
  adds up.
- **A click or a parameter is a filter of the model's question**, applied to every tile that reads
  the same model, whatever the grain of its dataset. A tile whose rules hide every row says so.
- **Scheduled sends.** A report or dashboard that reads a model with row rules, sent by a flow group's
  Pushmail cell, is read with the rows of whoever scheduled it, and goes only to recipients entitled to
  at least those rows: checked at the save and at every run. A share link is refused for such a document.
- **Limits.** A dataset has at most `SEMANTIC__DATASET_MAX_ROWS` rows (1,000,000) and the model has
  `SEMANTIC__DATASET_SECONDS` (120) to answer; past the rows the tile says so, and never shows a cut
  total. A model that a dashboard or a report reads cannot be deleted or moved.
- **Formats.** A dataset's fields carry the model's format when a report can write it.
- With the models switched off, a dataset that asks a model is refused with a sentence.

## Example: the sample company

On the sample data of the [Docker Compose stack](../getting-started-docker-compose.md) (or the
[kind cluster](../deploy/kind.md#16-optional-a-semantic-model)), in the `Sample` folder:

1. **New → Semantic model**, named «Sales».
2. Drag `order_rows` onto the canvas: it is the facts. Drag `products`, `orders` and `calendar`:
   they stay loose until you join them.
3. Draw the joins, each by dragging a column onto a column of the loose table: `prodotto_id` of
   `order_rows` to `id` of `products`; `ordine_id` to `id` of `orders`; then, from `orders`,
   `data_ordine` to `giorno` of `calendar`. The calendar joins from
   `orders` because that is where the date is.
4. On the column buttons, add the attributes Category (`products.categoria`), Channel
   (`orders.canale`) and Order date (`orders.data_ordine`, with its date levels).
5. Add the measures `Quantity` = `SUM([order_rows.quantita])` and `Revenue` =
   `SUM([order_rows.quantita] * [order_rows.prezzo_unitario])`.
6. In **Question**, put Revenue in Values and Category in Rows. **Ask**.

Then **Publish**: a colleague with VIEW on the folder asks the same model without reading
`order_rows`, `products` or `orders`.

## Limits and good to know

- A question reads at most 10,000 groups; the designer shows 1,000.
- A semi-additive list has up to 8 items.
- A model has up to 20 aggregates, with up to 16 attributes in a grain, and up to 8 more chosen by each run; aggregates are written
  only by a materialized model.
- A key that repeats inflates sums: **Verify** says where. (A bridge is the case where it is meant.)
- A model has up to 4 many-to-many joins, with one bridge on a path.
- The model follows its datasources: a new version of a datasource is read as it comes, and
  removing a column the model uses makes its check fail, naming the measure or attribute.
- The materialized table has no row rules when read directly; see
  [the folder rule](#the-folder-of-a-table-with-row-rules).
- Dates are held between 1900 and 2299 on every engine; outside that range a constant date is
  empty.
- An attribute made from the date in a pivot's **columns** (a weekday across, the month in the
  rows) does not split `YTD` column by column: the running total goes through the columns in the
  order of their values within the rows' period, and `PREVIOUSYEAR(YTD(…))` gives each column the
  whole period.

## Export, import and Git

### Export and import a model

A model can leave as a **JSON file** and arrive as another model: to copy it from a test to a
production installation, as a backup, or to hand it to a colleague.

- **Export**: the designer's top bar has **Export as JSON** (the saved draft, or, for whoever only
  reads, the published version), each version of the list has its own **Export**, and Explore's row menu
  has **Export as JSON**. The file (`<name>.tabularia-semantic-model.json`) holds the model's name,
  description and definition, and, for every datasource and folder it names, a label: its kind, name,
  folder and the columns the model reads from it. It holds **no data and no secret**, and not the
  model's versions, schedule, runs, aggregate files or who may see it. An object you cannot see is
  listed by kind and id only, with no name (it can then be matched only by hand). Two exports of the
  same version made by the same person are the same file; the file Tabularia keeps in Git is the same
  without the application's version, so it changes only when the model does.
- **Import**: a folder's **New → Import a semantic model…** (also the empty folder's button) asks for
  the file and opens the **matching window**, which shows what the file names and what it will be
  bound to here. Nothing is written before **Import**, and what is written is **a draft: an import
  never publishes**.

The window matches each datasource by its **name in a folder of the same path**, or by its name when
only one datasource has it; a file exported by the same installation is matched by id. The
datasource of a **row rule's permissions** is different: it decides who sees which rows, so a
namesake in another folder is never guessed. It is matched only by the same name in the same folder
path (and not even then when two datasources share that name and path), or chosen by you, and it cannot be left out. Every datasource has to be matched or chosen
(you may choose among the datasources you can read) before the model can be imported. The folder a
materialized model writes to may be left out: the draft is then **live**, and the window says so. It is
also proposed live when the table the copy would write, in that folder, is the one another model writes (an
import into the same installation keeps the table's name and folder): a run of the copy would write over it. A
matched datasource that lacks a column the model reads, or an engine that is not available here,
is warned about: the draft is saved all the same, and **Verify** shows each item.

When a model of that name is already in the folder you choose between **a new model** (its name gets
a number, «Sales (1)») and **replacing the draft** of that model. A draft has no history (only the
published versions do): the window says what is lost, whether the draft differs from the published
version, and a draft saved by someone else since the window was opened is refused. The model's name
and description stay, and the published version is untouched.

The file's `format_version` is 1: a later Tabularia reads every earlier one, and an older one
refuses a later format with a sentence. A file is at most 5 MB.

### The models in Git

With [Git](../integrations/git.md#semantic-models-in-the-same-repository) switched on in
**Administration → Git**, every **publication** of a model is a commit of its file, in the same
repository and folder as the flows, within seconds: `<folder>/<the model's folders>/<its name>.tabularia-semantic-model.json`,
with the published version's JSON, the publication's author and a message that names the model and
its version. A rename, a move, the trash and a restore follow; a draft is never written; a repository
that does not answer never makes a publication fail. The file is the export of that version.

## Not yet

- **Time intelligence**: the other periods (month to date, a moving window, the last 12 months), a fiscal year and calculation groups.
- **Aggregates for a live model** (they are written with the materialized table).
- **Consumers that ask a model in its own terms**: XMLA, the data APIs and the assistant.
  Dashboards, reports and Pushmail do: see [In dashboards and reports](#in-dashboards-and-reports).
- Row-level security on datasources themselves (a table read by a flow or a notebook): it holds
  only through the model.
- **Production following a branch with models**: the models' files are written to Git, but an
  installation that follows a branch does not apply them yet.

## Related

- [Lineage](lineage.md): a model between its tables and the table it writes
- [Flow groups](flow-groups.md) and [Scheduling](scheduling.md): refreshing a materialized model
- [Flows in Git](../integrations/git.md#semantic-models-in-the-same-repository): the models' files in the repository
- [Engines](engines.md), [Report functions](report-functions.md): where it runs, the formulas
- [The trash](trash.md), [OpenLineage](../openlineage.md): deleting a model, and its runs in your catalog
- [Permissions](../governance/permissions.md)
