# Spec: measures that look outside their cell

Status: proposed, to be approved before any code. Written 2026-12-15 on the model of
`docs/specs/semantic-models.md` (read it first: «Compiling», «Semi-additive measures»,
«Aggregates», «Roles and many-to-many»). It lifts three refusals of that spec (`PERCENT`,
`RUNNING`, `PREVIOUS`, and the line «time intelligence is a later piece») and adds one small
thing, sorting an attribute by another one.

## Objective

A measure of a model is today **the value of one cell**: the aggregates of the fact rows that
belong to one group of the question (`Regione = Nord, Anno = 2026`), and arithmetic around them.
People need measures that **look outside their cell**:

1. the **share** of a cell in a larger group (`Ricavi` of a region over `Ricavi` of all regions);
2. a **running total** and the **previous row**, over the rows of the answer in its order;
3. a value **with the question's filters taken off**, or at **a grain the author chooses** (the
   total of the year on every row of its months);
4. **time**: the same period a year earlier, the year to date, and from them the change on the
   year before.

They are written in the same language as every measure, with the same meaning the reports give to
`PERCENT`, `RUNNING` and `PREVIOUS` where a model can have it, and four functions of our own for what
the reports do not have. Each one is **correct for every measure**, additive or not (`COUNTDISTINCT`,
`AVG`, semi-additive): where a cheap calculation over the rows of the answer would be wrong, the
engine computes the value with **a branch of the chain** (the same measure, at another grain or over
other rows, joined back to the cell); where even that has no meaning, the function is refused for that
measure, with the reason in words.

## Decisions

- **A new family of «context functions», inside the measure language, no new format.** They are
  written in the measure's `expression` (a JSON string already), so **no migration**, no change of
  `format: 1`. A model that uses them and is read by an older engine is refused at its check with
  «X is not available in a model», as today.
- **A context function takes a measure, not a column.** Its first argument is what a measure is: an
  aggregate with arithmetic around it, or the name of another measure (`TOTAL([Ricavi])`,
  `PERCENT(SUM([sales.amount]))`, `PREVIOUSYEAR([Ricavi] - [Costi])`). It evaluates *that whole
  measure* in another context. The names after it, in quotes, are attributes of the model (or date
  levels, `"Data ordine.year"`).
- **One mechanism for everything that is not a plain window: the branch.** A branch is the same chain
  (tables, joins, calculated attributes, row rules, filters) with a different grain, other filters, or
  a date moved, grouped, and **joined back to the cells by their keys**. It is correct by construction
  for any aggregate, because it is the measure computed by the engine over the right rows, not an
  operation on already-grouped numbers. It uses operations that exist (`group_by`, `join` with a
  `right` sub-flow, `compute`, `filter`, `select`), as the semi-additive branches do.
- **A window only where the question's own order is the meaning.** `RUNNING` and `PREVIOUS` (and the
  accumulation of `YTD`) are `compute` columns with a window text (`SUM(x) OVER (PARTITION BY … ORDER BY …
  ROWS BETWEEN UNBOUNDED PRECEDING AND CURRENT ROW)`), run on the **already grouped rows**, before the
  `limit`. **No new operation** in the registry, so Polars (which shares the registry and is not a model
  engine) is untouched and nothing appears in the flow editor. The texts are fixed by a probe on the four
  engines before any other piece (see «Pieces», 1). Only if a text cannot be made to agree on all four
  would a thin internal operation be added, hidden from the editor, with an implementation in each of the
  five engines and its own parity test.
- **Running and accumulating are done on the parts, never on the finished value.** `RUNNING(m)` and
  `YTD(m)` accumulate each aggregate of `m` (a sum, a count, a minimum, a maximum, and for `AVG` its sum and
  its count) and then compute the arithmetic around them over the accumulated parts: a running
  `Margine %` is the ratio of the running sums, a running average is the running sum over the running
  count. A measure with a `COUNTDISTINCT` or a semi-additive aggregate **cannot** be accumulated (the
  distinct customers of two months overlap; a stock is not added) and is refused, naming it. This is
  exactly the set of aggregates an aggregate table can rebuild (`aggregates.py`), so the two agree.
- **`PREVIOUS` needs no restriction.** It is the finished value of the measure on the row above, and
  every cell's value is exact whatever the measure.
- **Totals are totals of the data, not of the rows shown.** A branch never sees `limit`, so a share over a
  truncated answer is a share of the real total. The row rules of the asker
  are **in every branch, always**: no function can show a figure the asker's rules hide.
- **The question's filters are respected by every function except `UNFILTERED`**, which takes them off,
  and by the date functions, which move the filters on the date (see below). A function that does not say
  otherwise computes over the rows the question lets through.
- **No cell is invented.** The cells of the answer are those the current data has, as always. A year with no
  row a year earlier gives NULL, not zero; a group that existed only a year ago is not added to the answer.
  NULL means «no rows», as a grouping of no rows has no group today.
- **Names are ours, in English, uppercase, in the style of the existing ones:** `TOTAL`, `UNFILTERED`,
  `PREVIOUSYEAR`, `YTD`; `PERCENT`, `RUNNING`, `PREVIOUS` keep the reports' names. The four new ones are
  **models only** (a report refuses them with «X is only available in a semantic model»).
- **One level of nesting, no more.** A context function cannot sit inside an aggregate (`SUM(TOTAL(…))`)
  nor inside another, with one exception: the two date functions go together
  (`PREVIOUSYEAR(YTD([Ricavi]))`). Everything else is written with a measure that names another
  (`[Quota]`), and the check says which nesting was refused.
- **A bounded cost.** At most **6 different contexts** (branches) in one question, 8 window columns; beyond,
  the question is refused with a sentence that says how many it needs. See «Costs».
- **Sorting an attribute by another** is included (`sort_by`, last section of the format part), because it is
  small and the month's name by its number is the first thing people ask after a time measure.

### Words used below

- **Grain** of a question: its attributes in the rows plus its attributes in the columns. A **cell** is one
  group of the grain (in a question with columns, one group of rows × one combination of columns: the engine
  already computes the answer «long», one row for each).
- **Parent** of a cell: the cell's group without the **last attribute of the rows**; the columns are kept
  (so a pivot's column adds to 100 %). With one attribute in the rows, or none, the parent is the whole
  (per column combination).
- **Context** of a branch: what differs from the question's own cells: the attributes kept, the filters
  taken off, the date moved, the accumulation. Two functions with the same context share one branch.

## The functions

Examples use this small model (the data is the one of the oracle test, «Tests»): facts `sales`
(`date`, `region`, `customer`, `amount`), attributes `Regione`, `Data` (`dates: true`, so `Data.year`,
`Data.month`, …), measures `Ricavi = SUM([sales.amount])`, `Clienti = COUNTDISTINCT([sales.customer])`.

### `TOTAL(m)` and `TOTAL(m, "Attr", …)`

**Meaning.** `m` computed over **the rows the question lets through**, at the grain of the named attributes
only; with no name, over all of them. In a cell of `Regione, Anno`, `TOTAL([Ricavi])` is the revenue of the
whole answer, `TOTAL([Ricavi], "Anno")` the revenue of the cell's year (every region).
The names must be attributes the question groups by, in the rows or in the columns; a name the question
does not group by is refused (the cell has no value of it to keep).

**Example.** Rows `Regione`: `Ricavi` 380 / 200, `Clienti` 3 / 2, `TOTAL([Ricavi])` 580 / 580,
`TOTAL([Clienti])` **4** / 4 (the distinct customers of all rows, not 3 + 2).

**Compile.** One branch, grouped by the named attributes only (none: one row), with the aggregates of every measure that
uses that context in the same `group_by`; joined to the cells on the kept keys. With no kept key both sides get
a constant helper column and are joined on it (as `__tab_all` is used today by a question with no attribute). When the context equals the cell's own (`TOTAL(m, "Regione", "Anno")` in a question grouped by
exactly those) there is **no branch**: the value is the cell's.

**Joining on keys that can be NULL.** A group may have NULL for an attribute, and a SQL join never matches
NULLs. After each `group_by` (main and branch, on the aggregated rows: cheap), two helper columns are
computed for each kept key: a flag `IF key IS NULL THEN 1 ELSE 0` and the key with NULL replaced by a typed
constant (0, empty text, 1900-01-01, false); the join is on the pairs. They are dropped by the final
`select`. A NULL group therefore finds its own total, as in SQL's `GROUP BY`.

**Costs.** One more read of the tables for each distinct context, however many measures use it.

**Refusals.**
- `TOTAL([Ricavi], "Regione")` in a question that does not group by Regione: ««Regione» is named by TOTAL in
  «Quota» but the question does not group by it: ask for Regione in the rows or the columns, or take the name
  out of the measure».
- A name that is no attribute: «there is no attribute «Regon» in the model (did you mean «Regione»?)»,
  at the check, at the name's position in the text.

### `PERCENT(m)` and `PERCENT(m, "Attr", …)`

**Meaning.** The cell's `m` over the `m` of its group, as a **fraction** (0.25, shown as 25 % by the
percent format of the reports; the reports' `PERCENT` is a fraction too). Without names the group is the
**parent** (the reports' «one level up»: a detail over its group, a group over its parent); with names it
is the group of the cells that have the same value of the named attributes
(the reports' `PERCENT(x, "region")`). `PERCENT(m, names)` is exactly `m / TOTAL(m, names)`; it is written
as that, with the division of the language: a zero or NULL denominator gives NULL.

**Example.** Rows `Anno, Regione`: `PERCENT([Ricavi])` is the region's share of its year
(2025: Nord 150 of 190 = 0.789…); `PERCENT([Ricavi], "Regione")` is the year's share of the region's
whole history (Nord 2025: 150 of 380). Rows `Regione` alone: the share of the whole (380 of 580).
In the rows the designer opens under a value (rows `Anno, Mese`, a filter `Anno = 2025`), the parent is the
year opened, the natural reading.

**Compile, costs, refusals.** As `TOTAL` (the same branch; `PERCENT([Ricavi])` and `TOTAL([Ricavi], "Anno")`
in a question grouped by `Anno, Regione` are one branch). A name that is no attribute of the question: as
`TOTAL`. A non-numeric `m` (a date, a text) is refused by the check: «PERCENT takes a measure that gives a
number».

### `UNFILTERED(m)` and `UNFILTERED(m, "Attr", …)`

**Meaning.** `m` in the cell, **without the question's filters** (all of them, or only those on the named
attributes or their date levels). It is how a figure is compared with «everything»: rows `Regione`, filter
`Anno = 2026`, `[Ricavi] / UNFILTERED([Ricavi])` is the share of the year in the region's whole history.
The **row rules are never taken off**: unfiltered is still «what the asker
may see». A filter on an attribute that is in the grain is kept in the branch anyway (it cannot change
the cell's value, and keeping it makes the branch smaller). So are the values the designer opens a row
with: each is an attribute of the question as well as a filter, and is never taken off, only the person's
own filters are.

**Example.** Rows `Regione`, filter `Anno = 2026`: `Ricavi` 200 / 160, `UNFILTERED([Ricavi])` 380 / 200.

**Compile.** One branch at the cell's own grain with the chosen filters left out, joined on all the keys.
No branch when no filter is taken off (the question has none, or none on those names).

**Costs, refusals.** One more read per distinct context. A name that matches no filter and no attribute of
the model: refused at the check as above; a name of a real attribute the question does not filter is
fine (nothing is taken off).

### `RUNNING(m)` and `RUNNING(m, "Attr", …)`

**Meaning.** `m` accumulated over the rows of the answer **in their order** (the question's `sort`, then the
attributes ascending, NULLs last) from the first of the group to this one. Without names the group is the
parent (the running total restarts at each year of `Anno, Mese`); with names it restarts at each value of
the named attributes. In a question with columns it runs down the rows, once for each combination of
columns.

**Example.** Rows `Anno, Mese`, filter `Anno in (2025, 2026)`: `Ricavi` 140, 50 | 120, 140, 100 and
`RUNNING([Ricavi])` 140, 190 | 120, 260, 360. `RUNNING(AVG([sales.amount]))` in the same cells:
70, 63.33… | 120, 86.67…, 90 (the sum over the count, not the average of averages). Sorted by `Ricavi`
descending, the same function is the cumulative share of a Pareto chart.

**Compile.** No branch, no extra read. The question's aggregates get, for `RUNNING`, the parts (`AVG`
becomes its sum and its count, as `_from_parts` does for aggregate tables); after the `group_by` and the
branches' joins, a `compute` adds `SUM(part) OVER (PARTITION BY <group> ORDER BY <sort keys, NULLS LAST>
ROWS BETWEEN UNBOUNDED PRECEDING AND CURRENT ROW)` (`MIN`, `MAX` for those parts) cast to the kind the
engines' own aggregate gives, a second `compute` runs the measure's arithmetic over them. The order is
unique (the sort keys end with every attribute of the grain), so no tie is broken by the engine. A sort key
is a column that exists at that step (attributes, ordinary measures, branch measures); **a question cannot
sort by a measure that uses `RUNNING` or `PREVIOUS`**, because those work in the sort's order.

**Costs.** None on the tables; one pass of windows over the grouped rows (bounded by the 10 000-row answer
or the 200 000 of a pivot's long form).

**Truncation.** A value depends only on the rows before it in the order, and the `limit` cuts the end:
every row shown has the value it has in the complete answer.

**Refusals.**
- A measure with `COUNTDISTINCT`: «RUNNING cannot add up «Clienti»: it counts distinct customers, and the
  customers of two rows overlap, so the count up to here is not the sum of the counts. Use a measure made of
  SUM, COUNT, AVG, MIN, MAX, SUMIF or COUNTIF».
- A semi-additive measure: «RUNNING cannot run over «Giacenza»: it is semi-additive, its value is the last
  (or first, …) of a period and is not added up».
- Asked in a sort: «the answer cannot be sorted by «Cumulato»: it runs over the order of the sort».

### `PREVIOUS(m)` and `PREVIOUS(m, "Attr", …)`

**Meaning.** The finished value of `m` on **the row above** in the same group, NULL on the first (the
reports' `PREVIOUS`). The group is the parent, or restarts at the named attributes, as `RUNNING`. The row above
is the previous row **of the answer**, not the previous period: a month with no row is not a row.
The difference with the month before is `[Ricavi] - PREVIOUS([Ricavi])`; the year before, by date, is
`PREVIOUSYEAR`.

**Example.** Same cells as above: `PREVIOUS([Ricavi])` NULL, 140 | NULL, 120, 140.

**Compile.** After the measure's own value is a column, a `compute` adds the first value of the one-row frame
before the current one (`first_value(x) OVER (PARTITION BY … ORDER BY … ROWS BETWEEN 1 PRECEDING AND 1
PRECEDING)`; not `SUM` of the frame, which is 0 and not NULL on ClickHouse for an empty frame; and not
`LAG`, which not every engine writes the same). The engines' text is fixed by the probe. No branch, no read.

**Costs, truncation.** As `RUNNING`. Every measure is allowed: it moves values already exact.

### `PREVIOUSYEAR(m)` and `PREVIOUSYEAR(m, "Date attribute")`

**Meaning.** `m` over the same period **one year earlier**. «The period» is what the question shows of the
date: the levels of a `dates: true` attribute in the grain (`Data.year`, `Data.quarter`, `Data.month`,
`Data.day` or the date itself, `Data.week`) and the **filters on that attribute** (any level or the date).
The year level moves back one; quarter and month stay; a day or a date moves to the same day a year before;
a week to the week 52 weeks before (364 days, the same weekday). The filters on the date move the same
way, so a question filtered on 2026 compares with 2025. Filters on other attributes and the row rules
stay as they are.

An attribute of the grain **calculated from the date's column** (an expression over the date's one column and nothing else: a weekday, a
label such as «2026-3»), or a column of a calendar that joins by that single column (one row for each date: the date on the calendar, or
the facts' date that joins it), has another value for the same day a year before. Next to the day (or the date itself) it is no key of the year before: the branch is grouped and joined without it, and
every cell gets the value of its own day. With any other level (year, quarter, month, week) it stays a key, and the answer may then be empty
where the attribute changes between the years: one warning, `previous_year_period_is_the_attribute`, says so (a month's name does not change,
and the warning is then only prudent). An attribute that is only of the date's own table (a channel next to the order's date), a calendar
joined by a surrogate key or by more than one column, or an expression that reads another column next to the date (the days of a delivery, an
`IF` between the date and a channel), or a date that is itself an expression over several columns, is always a key; so is any attribute when the date is a date-time (the hour of the same day a year before is another one), and a table joined by the date's column that is a bridge (`many`).

The date attribute is the one the question uses; if it uses levels or filters of more than one, the
function must name it (`PREVIOUSYEAR([Ricavi], "Data ordine")`). The second argument is an attribute with
`dates: true`, by its name without a level.

**Example.** Rows `Anno`: `Ricavi` 30, 190, 360; `PREVIOUSYEAR([Ricavi])` NULL (2023 has no rows), 30, 190;
`[Ricavi] / PREVIOUSYEAR([Ricavi]) - 1` NULL, 5.33…, 0.894… (the change on the year before is a division,
written by whoever needs it, with the language's NULL on a zero or empty denominator). Rows `Anno, Mese`,
filter `Anno = 2026`: `PREVIOUSYEAR([Ricavi])` 140, 50, NULL (no row in March 2025).

**Compile.**
1. One branch from the same chain, with the date attribute's filters **moved back** (the values of the filter
   are constants: year − 1, the day a year before, the week 364 days before) and the rows with **no date**
   taken out (they have no year before; they must not match the NULL-date cell).
2. Grouped by the question's grain, **unshifted**, with the aggregates.
3. On the grouped rows (cheap), the date's key columns are moved **forward**: `year + 1`; quarter and month
   unchanged; a day by `DATE(YEAR(d) + 1, MONTH(d), DAY(d))`; a week by `DATEADD("d", 364, w)`.
4. Joined to the cells on the keys (those of the date moved, the others plain), then the measure's arithmetic.

Moving the rows' levels after the grouping, not the rows' dates before, is what keeps 29 February in the
year: the revenue of 29 February 2024 is in the month, the quarter and the year of 2024, which 2025 compares with.

**The 29th of February.** At the day level `DATE(2025, 2, 29)` is NULL (the function already says so): 29 February
2024 has no day to be compared with in 2025 and the cell of 29 February 2024 has NULL for its previous year. A **filter
whose value is 29 February** is moved to the 28th (a filter ending on the 29th compares with the filter ending on the 28th);
this is the only approximation, and the documentation says it.

**Year to be known.** The branch needs to know *which year* the cells are of: the grain has `year`, `day`, the date
or `week`, or the question has a filter on the date attribute (any level, bounded on at least one side). A
question with months and no year and no filter on the date pools every year, and has no «year before»: refused.

**Costs.** One branch for each date attribute × combination of moves (`PREVIOUSYEAR` of any number of
measures is one). In the cells' grain nothing changes, so the branch is as big as the main.

**Refusals.**
- No date at all: «PREVIOUSYEAR in «Ricavi anno prima» needs a date: group by a level of «Data ordine»
  (Data ordine.year, Data ordine.month, …) or filter on it; this question does neither».
- Two date attributes: «this question uses «Data ordine» and «Data spedizione»: say which one
  PREVIOUSYEAR follows, as PREVIOUSYEAR([Ricavi], "Data ordine")».
- Months or quarters of every year together: «this question shows the months of every year together, so there is
  no year before: add «Data ordine.year» to the rows or filter the year».
- A date-time grouped by itself: «ask the day level: a year before is counted in days».
- The model has no `dates: true` attribute (check): «PREVIOUSYEAR needs a date attribute in the model
  (an attribute with «dates» on)».

### `YTD(m)` and `YTD(m, "Date attribute")`

**Meaning.** `m` over the rows **from 1 January of the cell's year to the end of the cell's period**:
the cell is a month, the total from January to that month; a day, from January to that day. The period is the
finest date level of the grain (quarter, month, day or the date). It accumulates the rows of the **calendar
year**; a fiscal year is not in this spec.

The filters on the date's levels finer than the year (quarter, month, day, week, the date, a range of dates) are **not**
applied to the accumulation (the question may show only March, and March's year to date still starts in
January); those on a date or a day are replaced by a filter on the year level that keeps the rows the original could reach
(`Data between 2026-03-01 and 2026-03-31` becomes `Data.year between 2026 and 2026`), those on a quarter or a month
simply go (they say nothing of the year). A filter on the year level stays as it is.

**Example.** Rows `Anno, Mese`, filter `Anno = 2026`: `Ricavi` 120, 140, 100 and `YTD([Ricavi])` 120, 260, 360.
Add the filter `Mese = 3`: `Ricavi` 100, `YTD([Ricavi])` still 360.

**Compile.** A branch like `PREVIOUSYEAR`'s but with no move: the date's finer filters widened to the year,
undated rows out, grouped by the grain, then a `compute` with the window over the **parts** of the measure
(as `RUNNING`) **partitioned by the cell's other keys and its year and ordered by the date levels
ascending**, then the arithmetic, then joined to the cells. The window runs inside the branch, over the groups
of the year that have rows: a month with no rows adds nothing, which is exact. The year is the grain's `year`,
or `YEAR(date)` computed on the grouped rows when the grain holds a day or the date; or, when the grain has no year
but the question filters the year level with `=` (or a one-value `in`), that value (the year is pinned).

**Costs.** One branch.

**Refusals.**
- `COUNTDISTINCT` or semi-additive: as `RUNNING`, naming the measure and the function.
- No level finer than the year: «YTD needs a month, a quarter or a day in the question: with the years alone the
  year to date is the year itself».
- A week: «YTD does not go by week: a week can belong to two years; ask the month or the day».
- No year to start from, and no date: as `PREVIOUSYEAR`, with the same sentences.

### `PREVIOUSYEAR(YTD(m))`: the year to date of a year ago

The only nesting. It is the year to date as it was at the same point of the year before:
rows `Anno, Mese`, filter `Anno = 2026`: 140, 190, **190** (at the end of March 2025 the year had 190, though
March 2025 itself has no rows).

**Compile.** The branch of `YTD` for the year before (the filters moved back a year as `PREVIOUSYEAR` does, then widened as `YTD` does; the
row rules always inside), grouped at the question's grain **without the attributes made from the date** (their value of a year before is
another one, the weekday of the same day: they are no key of the grid). Because a period with no rows a year ago must still have the
year's accumulation, the branch is not joined to the cells directly: it is joined **in full** to the **grid of the cells**: the question's own
chain (its filters and row rules, no `limit`, the rows with no date out) grouped by the same keys, with the null-safe key pairs of both sides
named alike so that the join fills them. The grid is written in the coordinates of the year before: the cells' date keys are moved **back**
(the year level minus one, a day or the date the same day a year before; the cell of 29 February has none and gets NULL), not the branch's
moved forward, so that the rows of 29 February stay in the accumulation of the year before (moved forward they would be dropped, as they have
no day a year later, and the 1 March of the next year would miss them). The window accumulates the parts over that grid, per year and per the
other keys (a pivot's columns included), and only the rows that come from a cell (a flag column) are kept: a period that existed a year ago and
not now is not added; the cells are then joined back on their own keys. The `limit` touches neither the branch nor the grid. Only this
composition needs the grid; it is the last piece of the plan so that everything else can be used without it. When the filter is on an attribute
made from the date the answer says so with one warning (`previous_ytd_filter_kept`).

### What the functions share

**Costs, in short (reads of the tables, the main read not counted).**

| Function | Extra reads | Extra work |
|---|---|---|
| `TOTAL`, `PERCENT`, `UNFILTERED` | 1 for each distinct context | join on the keys, a few columns |
| `PREVIOUSYEAR`, `YTD` | 1 for each date attribute × moves | the key columns moved, the join; `YTD` a window |
| `PREVIOUSYEAR(YTD())` | 2 (the year before's branch and the grid of the cells) | a full join and a window over the grid |
| `RUNNING`, `PREVIOUS` | 0 | a window over the grouped rows |

**How a second branch is avoided.** (1) The aggregates of every measure that uses the same context are
in one branch's `group_by`, found by what they compute (`index`, as the plain aggregates are shared
today: two measures that sum the same column share it, in the main and in a branch). (2) A context is
identified by its **kept keys, the filters left out, the date moves and the accumulation**, not by the
function that asked: `PERCENT([R])` and `TOTAL([R], "Anno")` in the same grain are one branch.
(3) A context equal to the cell's own is no branch. (4) `RUNNING` and `PREVIOUS` never make a branch. A
question needing more than **6 contexts** is refused: «the question asks for N different views of the
measures (the whole, the year, the year before, …); the limit is 6: ask fewer measures or split it».

**Questions with columns.** The compiler is given the long form (rows + columns as attributes) and is told
which of them are the columns (a field `across` of the long-form question). `TOTAL(m)` with no name is the whole
of the answer (all combinations); `PERCENT(m)` is over the parent, which keeps the columns (a pivot's column adds
to 100 %); `RUNNING` and `PREVIOUS` partition by the columns, so each column runs down the rows. The measures are computed at the grain of
rows × columns as ever and the service's pivot spreads them.

**Measures in materialized models and aggregates.**
- On the wide table (`flat`): the branches read the same table, the same chain, no joins; nothing to say.
- Aggregate tables: an aggregate answers a question only if it covers **the main chain and every branch**
  (the rules of «Aggregates: what was decided», evaluated for each, with the branch's own attributes and filters
  and groups): a branch that groups by a subset of the grain is covered when the main is, **except** that a
  `COUNTDISTINCT` branch is covered only when its groups are exactly the aggregate's grain (rule 4: a
  `TOTAL([Clienti])` is not answered from an aggregate; it is read from the table, correctly), and a
  semi-additive branch needs its attributes in the grain (rule 5). `PREVIOUSYEAR` is covered when the main is
  (the same levels, other constants); `YTD` needs the year (a level, or the date) in the grain, which it needs
  in the question anyway. The window functions use parts the aggregate holds. The rule is tested by the
  parity test of aggregates: the same question over the tables and over an aggregate gives the same cells.
- The parts of an aggregate table are found by walking **every aggregate in the measure's tree**, including those
  in the arguments of context functions; a model that adds a measure of this kind changes the parts' signature, so the
  aggregates written before are not read until they are written again (as for any new measure).

**What the answer says.** `explain` shows the branches as nested sub-flows of the chain (as `union` already
shows its branches); «Show chain» in the designer prints them; the audit entry of the question
(`semantic_model.query`) records the number of contexts.

## Format: `sort_by` on an attribute

An attribute may say that it is ordered by another: `{"name": "Nome mese", "table": "sales", "expression":
"…", "sort_by": "Data.month"}`. When the attribute is in the rows, its groups come out in the order of the
`sort_by` attribute (ascending, or the question's direction), the way the month's name comes in the order of
its number.

- **Rule.** `sort_by` names an attribute of **the same table** (or a date level of a date attribute of that
  table); no chain (the target has no `sort_by` of its own) and not itself. The same-table rule means no
  other table is read, so the gateway's decision on which tables a question needs and what it may read does
  not change.
- **How it is compiled.** The key is **not** added to the grouping (a name with two keys would split in two): it is an extra
  aggregation of the same `group_by`, the **minimum** of the key in the group, held in a hidden column; the `sort` uses it
  (before the attribute), a `select` before the sort keeps it, and a last `select` drops it. A name with several
  keys is ordered by its smallest. Windows (`RUNNING`, `PREVIOUS`) order by the same keys.
- **The key is the name's, not the cell's.** The minimum of the group is the minimum of a CELL of the grain (`[Gruppo, Regione]`: the cell
  Zeta/Sud has its own March, the name Zeta also has January). So after the grouping the key is worked out again at the level of the name:
  `MIN(key) OVER (PARTITION BY the rows' attributes up to this one)` (the pivot's columns are not in it; on BigQuery a FLOAT key is
  partitioned by its text). The sort and the windows (`RUNNING` inside a pivot's column too) use that one, so all the rows of a name come
  together, and a pivot cut by its `limit` finds the rows of a group together. With only semi-additive measures the key rides on the first
  semi-additive branch, never on a branch of its own (it would read back the groups the collapse leaves out, those with no value to collapse by).
- **`YTD`.** A year to date accumulates the attributes made from the date (a month's name) in the order of their keys, and then of their
  own values, never of their names alone. `PREVIOUSYEAR(YTD(…))` leaves those attributes out of its grid (every cell gets the accumulation of
  its own period a year before), so with such an attribute in the rows and no month, day or date level of the date, the period is the date's
  finest level in the rows (a quarter) and a month's name only orders the rows inside it: the answer then carries the warning
  `ytd_period_is_the_level`, which says so and advises adding `<date>.month` to the rows. «Made from the date» is an expression over the
  date's columns, or any other column of the date's table when that is a dimension (a calendar), or a column of a calendar joined from
  the date's table by the date's single column, not many (the facts' order date joins the calendar's day: its weekday or month name). The
  one exception is an expression that also reads a column the date does not decide (one of another table, unless that table is joined to the date's by the date's single column, not many: a calendar for the facts' date; nor the column of the facts that joins, alone and not many, the calendar whose day is the date, which equals the date on every row; or, when the date is a column of the facts, another column of the
  facts: the days of a delivery, an `IF` between the date and a region): it is a partition of the year to date and a key of the year before.
  **Limit.** From the schema alone a calendar cannot be told from a header table that carries the date and a channel (a calendar joined by a
  surrogate key, or a header joined by its order number): the column of such a table is treated as part of the date's period, so a channel
  of the order's header accumulates across its values, and a weekday column of a calendar next to the month is accumulated in the order of
  its values. With no day in the rows and a column of the date's table that is not joined by the date's single column, the answer carries the
  warning `ytd_attribute_taken_for_calendar`; a false warning on a calendar joined by a surrogate key is accepted.
  **Limit (1.5.4).** An attribute made from the date in a pivot's **columns** (a weekday across, the month in the rows) is accumulated
  like one in the rows: in the order of its values within the rows' period, not per column; the year before of the year to date gives
  each column the whole period. Partitioning such a column per column is to be decided.
- **`sort` of the question** by that attribute uses the key. **Columns:** a pivot's columns keep the order
  of their values (the pivot's own standard), `sort_by` is not applied to them in this spec.
- **Aggregates and the wide table.** A question over an aggregate needs the key in the grain too (it is an
  attribute the question uses, rule 1); the wide table holds every attribute.
- **Designer.** The attribute's inspector has «Sort by» (a select of the attributes of the same table and of
  the date levels; none for an attribute beyond a many join); renaming an attribute renames it in the `sort_by` of the others; removing one leaves the
  items that name it and the check refuses the model, as it does for the row rules.

## Check

The engine's check (`app/semantic/check.py`, `formulas.py`) and the gateway's (`semanticmodels/check.go`)
do different things, and only the first reads formulas.

**Python (the engine).**
- `sqltext.REFUSED` loses `PERCENT`, `RUNNING`, `PREVIOUS`. A new table `CONTEXT_FUNCTIONS` (name → arity, what
  the names are, whether it accumulates) is the closed list; `FUNCTIONS` does not contain them (they are not
  scalar and not aggregate); `scan` allows them in a measure and refuses them in a calculated attribute, with
  the sentence the aggregates have («… cannot be written in a calculated attribute, which works on one row»).
- The report parser's `ARITY`/usage tables learn the four new names, so that the parser and the hints know them; the
  reports' checker refuses them with «TOTAL is only available in a semantic model».
- `formulas.split` cuts the context calls out of the tree, as it cuts the aggregates: each is replaced by
  the field of the column that will hold it, and its argument is split on its own (its aggregates go to the
  aggregates **of that context**, not of the main). The report checker types the arithmetic around them with those fields,
  so it never sees `PERCENT` or `RUNNING` (whose own rules there are the reports').
- New problems at `measures[i].expression`, with the position: the argument is not a measure; a name is not
  a quoted text or no attribute / date level of the model (with the closest name); a context function inside an
  aggregate or inside another (except the date pair); `RUNNING` or `YTD` over a `COUNTDISTINCT` or a
  semi-additive aggregate, naming it; a date function in a model with no `dates: true` attribute; the
  second argument of a date function that is not a date attribute; a context function in a measure whose
  every aggregate is beyond a many join is already refused by the beyond-many rule. Whatever depends on the
  question (a name the question does not group by, no date, two dates) is refused when the question is
  compiled, with the sentences above, as the 422 of an engine error that names the measure.
- `sort_by`: the target exists, is of the same table, has none of its own, is not itself and not a date level of itself, and the
  attribute is not beyond a many-to-many join (a fact row has several values of both, and which key goes with which name is not told).
- The same `scan` and the expansion are run **on the text each engine receives** (the guard of compute
  expressions reads window texts; the check builds each of them for the four engines, as it does for the
  formulas today).

**Go (the gateway).**
- Formulas are not read in Go and still are not: the new functions need **no change** in `check.go`, in
  `NeedsTables` (the gateway decides which tables a question reads from attributes, columns and filters
  alone) nor in the routes. A measure with `PERCENT` is a string of at most 4 000 characters.
- `attributes[].sort_by`: the key is accepted (a string, at most 300 characters), and checked in a second pass
  once every attribute is known: names an attribute of the model (or a date level of one, cut at the LAST dot of the
  name, as the engine reads it) **of the same table**, not itself nor a date level of itself, the target has none,
  and the attribute is not beyond a many join (the same sentence as the engine's). Problems at `attributes[i].sort_by`. Rename and remove in the designer; the OpenAPI reference gets the
  field. The versions, publish, save and duplicate move the JSON as they do.
- The question route is unchanged: more branches are the engine's business, inside the same timeouts and Stop.

## Designer

- **One list of functions.** `frontend/composables/reportExpressions.ts` has the functions of the language
  with their signatures; it gets a field `scope` (`both`, `report`, `model`): the new four are `model`,
  `LOOKUP`, `PAGE`, `PAGES`, `REPORT`, `PARAM`, `ROWNUMBER`, `FORMAT` are `report`, `PERCENT`, `RUNNING`,
  `PREVIOUS` are `both` with a note on each side (what the reports' and the model's differ in: the group a
  report names is a table's, a model's is an attribute). The measure editor of the model (the inspector's
  formula field) offers the functions of `both` and `model`, and a function of `report` is underlined with the
  engine's reason (`REFUSED`). Today the model's editor does not list functions; this gives it the list and the signatures.
- **One truth, tested.** A backend test reads the names and arities from `reportExpressions.ts` and compares them
  with `ARITY`, `sqltext.FUNCTIONS`, `CONTEXT_FUNCTIONS` and `REFUSED`: if a function is added to one side only, the
  suite fails. The five languages get a description for each (`reportDesigner.fn.<NAME>`, as today, the new four
  and the changed notes), and the page of the documentation that lists the language gains a column «Reports / Models».
- **The measure's inspector** says, under the formula, what it needs from the question in one line («needs a
  date», «works in the order of the answer», «adds up: not for distinct counts»), and shows a **badge** on the
  measure in the list for «looks outside the cell». The reasons are the check's.
- **Question tab.** A measure refused by the question shows the engine's sentence next to the measure, not
  as a generic error; `RUNNING`/`PREVIOUS` measures have the note «follows the sort»; «Show chain» prints the
  branches. In the rows opened under a value, a `TOTAL` without names is of that value, and a line under them
  says so. The `sort_by` attribute's order is the default there too.
- All of it reached with Tab and Enter, Mac and ThinkPad routes, the five languages, Chrome and Firefox
  (the rules of every page).

## Tests

The parity file `tests/test_semantic_parity.py` is the model: every function below gives the same cells on
DuckDB, chDB and ClickHouse (and BigQuery where its engine is available), floats within 1e-9, types and
`format` equal. Dataset for the hand oracle (`tests/test_semantic_context_oracle.py`, as `test_semantic_many_oracle.py`
does), fixed in the file and small enough to check by eye:

| # | date | region | customer | amount |
|---|---|---|---|---|
| 1 | 2024-02-29 | Nord | c1 | 30 |
| 2 | 2025-01-10 | Nord | c1 | 100 |
| 3 | 2025-02-15 | Nord | c2 | 50 |
| 4 | 2025-01-05 | Sud | c4 | 40 |
| 5 | 2026-01-20 | Nord | c1 | 120 |
| 6 | 2026-02-10 | Nord | c3 | 80 |
| 7 | 2026-02-25 | Sud | c4 | 60 |
| 8 | 2026-03-02 | Sud | c1 | 100 |

**Oracle, computed by hand** (the values the test asserts, written in the test as literals, not computed):
- Rows `Regione`: `Ricavi` Nord 380, Sud 200; `Clienti` 3, 2; `TOTAL([Ricavi])` 580, 580; `TOTAL([Clienti])` 4, 4;
  `PERCENT([Ricavi])` 0.6551724…, 0.3448275…; `PERCENT([Clienti])` 0.75, 0.5.
- Rows `Anno, Regione`: `PERCENT([Ricavi])` 2024 Nord 1; 2025 Nord 150/190, Sud 40/190; 2026 Nord 200/360, Sud 160/360;
  `PERCENT([Ricavi], "Regione")`: 30/380, 150/380, 200/380 | 40/200, 160/200.
- Rows `Regione`, filter `Anno = 2026`: `Ricavi` 200, 160; `UNFILTERED([Ricavi])` 380, 200;
  `UNFILTERED([Ricavi], "Regione")` 200, 160 (no filter on Regione to take off); `UNFILTERED([Ricavi], "Anno")` 380, 200.
- Rows `Anno`: `PREVIOUSYEAR([Ricavi])` NULL, 30, 190; change on the year before NULL, 5.3333…, 0.8947…
- Rows `Anno, Mese`, filter `Anno = 2026`: `PREVIOUSYEAR` 140, 50, NULL; `YTD` 120, 260, 360; with the extra filter `Mese = 3`: 360;
  `PREVIOUSYEAR(YTD())` 140, 190, 190.
- Rows `Anno, Mese`, filter `Anno in (2025, 2026)`: `RUNNING([Ricavi])` 140, 190 | 120, 260, 360; running `AVG` 70, 63.33… | 120, 86.67…, 90;
  `PREVIOUS` NULL, 140 | NULL, 120, 140; sorted by `Ricavi` descending: running in that order.
- 29 February: rows `Anno, Mese`, filter `Anno = 2025`: `PREVIOUSYEAR([Ricavi])` of February 2025 is 30 (the 29th of 2024 is in the month);
  rows `Data.day`, filter `Anno = 2024`: the cell 2024-02-29 has `PREVIOUSYEAR` NULL; a filter `Data <= 2025-02-28` is moved to `Data <= 2024-02-28`,
  which leaves the 29th out.
- NULLs: a row with no date and one with no region added to a second small fixture: the NULL cell gets its own total and no previous year;
  a year with no rows: NULL, not 0; a zero denominator: NULL.

**Tests that every piece adds** (in the file of the piece's function):
- parity of each function on every engine, with a measure of each kind: `SUM`, `AVG`, `MIN`, `MAX`, `COUNT`, `COUNTDISTINCT`, `SUMIF`,
  a ratio of sums, a semi-additive measure (where it is allowed);
- **truncation**: `limit` 1 and 2 give the real total and the real running value; `truncated` is true;
- **row rules**: an asker who sees only Nord gets `TOTAL` = Nord's, `UNFILTERED` = Nord's, `PREVIOUSYEAR` = Nord's, never the whole;
  the same with «ask as»;
- **filters**: the filter on the date moves with `PREVIOUSYEAR`; a filter on another attribute stays in the branch;
- **many-to-many**: grouping by an attribute beyond a bridge: `TOTAL` counts each fact row once (the groups do not add to it);
- **columns**: `PERCENT` adds to 1 in each column; `RUNNING` restarts in each column; the long form keeps the cells;
- **aggregates**: the same question over the tables and over an aggregate gives the same cells for a covered question; for a
  `TOTAL([Clienti])` it is read from the tables (the rule), and says so with `explain`;
- **wide table**: the same cells over `flat`;
- **refusals**: each sentence above, from the check and from the question; the `REFUSED` test of `test_semantic_check.py`
  drops `PERCENT`, `RUNNING`, `PREVIOUS` from its list; a report with `TOTAL` is refused;
- **branch sharing**: two measures with the same context give one sub-flow (the chain is inspected); the cap of 6;
  a context equal to the cell's is no branch;
- **NULL keys**: a NULL group in the grain gets its own `TOTAL`;
- **a window text on each engine** (the probe of piece 1), run on a fixture with NULL in the order columns and ties absent;
- `sort_by`: oracle (the months' names come in the order of their numbers), a name with two keys uses the smallest, in
  a question with a sort, a drill and an aggregate; the Go test of the shape (same table, no chain, no self, rename and remove).

## Pieces

Small, in this order, each committable alone with its tests, and the suite green.

1. **The probe and the seam (no behaviour).** (a) A test file that runs on the four engines the exact texts for the cumulative window, the
   one-row-before value, the cast of the window's sum, the `NULLS LAST` order, and the `join` of a grouped sub-flow on helper columns that
   replace NULL keys; the texts that pass become constants of `sqltext.py`. If one cannot be made to agree, the piece adds the thin hidden
   operation and says so before the next piece. (b) `compile.py`: the aggregation of the main chain moves into one function that takes (grain,
   filters, aggregates) and returns the operations, used by the main; the semi-additive union goes with it; `_Build` builds a chain for a given
   grain and filter list without changing the lists the main holds. Every existing test passes unchanged.
2. **`TOTAL`, `PERCENT`, `UNFILTERED`**: grammar and check (Python), `formulas.split` cutting context calls, the branch with null-safe keys, the
   cap and the sharing, the aggregate-table coverage per branch, the parts walk, the TS list with `scope` and the drift test, the
   five-language descriptions, the inspector's one line and badge; `REFUSED` loses `PERCENT`. Oracle and parity of the above.
3. **`RUNNING` and `PREVIOUS`**: the window columns, the parts for `AVG`, the sort refusal, the `across` field of the long form; `REFUSED`
   loses the other two; the designer's «follows the sort».
4. **`PREVIOUSYEAR`**: moving the filters and the keys, the date attribute choice, the year rule, the 29th, the refusals.
5. **`YTD`**: the widening of the filters, the window over parts per year, the pinned-year case, the refusals.
6. **`PREVIOUSYEAR(YTD())`**: the full join over the grid and the flag; the check's allowed nesting.
7. **`sort_by`**: Go shape check and OpenAPI, Python check and compile, the aggregates' coverage, the designer's «Sort by».
8. **Documentation**: this spec's decisions moved into `semantic-models.md` («Measures are aggregates» no longer lists the three,
   «Time intelligence» leaves «Not in this spec»), the language's page with the Reports/Models column, the guide's example.

Each piece updates the engine's docstring of `compile.py`/`sqltext.py` and the list in `semantic-models.md` it changes.

## Not in this spec

- **Calculation groups** (a variant of the measure, such as «year to date» or «change on last year», applied to many measures at once).
- **A fiscal year** (YTD and PREVIOUSYEAR use the calendar year); a `year_start` on the date attribute would be the way.
- **Other periods**: month to date, quarter to date, the previous month or quarter by date, a moving window of N periods or N days,
  parallel periods, the last 12 months; `PREVIOUS` by row and `PREVIOUSYEAR` are what there is.
- **Distinct counts and semi-additive measures in `RUNNING` and `YTD`** (they need the rows of each period, not the cells; the
  engine would have to repeat each row for every period it enters). Refused with the reason, as above.
- **Filling the missing**: a period or group with no row in the current data does not appear because the year before had it.
- **Ranks** (`RANK`, top N) and **the order of an attribute inside a column** (`sort_by` for a pivot's columns).
- **The new functions in reports** (they stay `model`); **reports and dashboards over a model** are the consumers of the model's spec.
- **Context functions in a calculated attribute** (an attribute is a row's, not a cell's).

## Open questions for the owner

1. **`PERCENT(m)` without names: the parent (the reports' meaning) or the whole?** Recommendation: the **parent**, as in the reports,
   and the whole with `TOTAL`; it is what is written above. The only cost is that the same measure changes with the order of the rows.
2. **Is `PREVIOUSYEAR(YTD(m))` needed in the first release?** It is the most delicate part (a full join and a window over a grid) and the
   last piece but one of the plan. Recommendation: **yes, but last**; the rest is usable without it, and the change on the year to date
   is the question people ask right after the year to date.
3. **Is it enough to refuse `COUNTDISTINCT` and semi-additive measures in `RUNNING` and `YTD`?** Doing them exactly means repeating each
   fact row for every period it enters (heavy at the day level). Recommendation: **refuse for now**, with the sentence; the share, the total
   and the year before work for them already.
4. **`PERCENT` as a fraction (0.25, shown 25 %) or already multiplied by 100?** Recommendation: **fraction**, as in the reports, so that a
   measure from a report and one from a model are the same number; the model's existing example `ROUND(100 * … , 1)` stays valid.
5. **A fiscal year now?** If the companies using it start on a month other than January, `YTD` and `PREVIOUSYEAR` by calendar year are wrong
   for them. Recommendation: **later**, as a `year_start` of the date attribute, after seeing a real model.
6. **A cell that existed only a year ago** (a region with no sales in 2026 and some in 2025) is not shown by `PREVIOUSYEAR`. Recommendation: keep it
   so (the answer's cells are always those of the current data); filling would need a list of what should exist.
