# Engine differences

Tabularia runs the same flow on five interchangeable engines. Most of the semantics are
guaranteed to be identical — that guarantee is defined below and enforced by a test suite.
The rest is genuine engine behaviour, and **this page is the contract for it**: read it
before you pick an engine, and especially before you run a flow on an engine other than
the one you designed it with.

## Which engine runs your flow

Every flow carries two engine settings:

- the **development engine** — used by the editor: previews, the Viewer, manual runs;
- the **production engine** (optional, per flow) — used by scheduled runs and *Run in
  production*. When unset, production uses the development engine.

This is deliberate: you can design on Polars locally and run the scheduled DAG on an
external ClickHouse or on BigQuery (how to choose and enable them:
[Engines](../capabilities/engines.md)). It also means **the engine can change between the result you saw and
the result you ship**. Every run records the engine it actually ran on — check it in the
run history when a number surprises you.

## Operation coverage

| Engine | id | Operations | Notes |
|---|---|---|---|
| DuckDB | `duckdb` | all 41 | Default. Out-of-core SQL, spills to disk. Good for very large joins and aggregations. |
| Polars | `polars` | all 41 | In-process, lazy, streaming; sorts, joins and aggregations past the process's share of the memory spill to disk. |
| chDB | `chdb` | 40 — no `foreach` | Out-of-core SQL, ClickHouse dialect, in-process. |
| ClickHouse (external) | `clickhouse` | all 41 on the `s3` transport; 40 — no `foreach` on `push` | Same dialect as chDB, executed on a remote server. The loop runs each iteration as a statement of its own, into one Parquet object each, and reads them back together by column name: every iteration stays inside the memory one query may take, where one statement holding them all would run them at once. The objects are removed when the chain is done. |
| BigQuery | `bigquery` | 40 — no `foreach`; no `median` inside `pivot` | GoogleSQL over temporary external tables on Google Cloud Storage; results through the Storage Read API. |

The count is the 19 transformations and the loop, plus the 21 [statistical tests](../capabilities/statistics.md)
(`stat_t_two_sample`, `stat_anova`, `stat_chi2_independence`… one operation per test), which run on every
engine.

**There is no silent fallback.** If an engine does not implement an operation, the run
fails with an explicit message naming the engine and suggesting another one — it does not
quietly hand the work to a different engine. (The external ClickHouse engine reuses chDB's
implementations, so its message mentions chDB. BigQuery names itself: a median inside a
pivot, for instance, is refused with a message suggesting another engine.)

## What is guaranteed identical

These are the semantics of SQL, and they hold on every engine. They are verified by an
oracle suite where each case declares a hand-computed expected result, run against all
five engines (BigQuery live, against a real project):

- comparisons with `NULL` are false — `ne` and `not_in` do **not** keep nulls;
- aggregates ignore nulls; `count` and `distinct count` never count nulls; `sum`, `mean`,
  `min`, `max` over an all-null group return `NULL`;
- `std` and `var` are the **sample** versions (n−1), and `NULL` with fewer than 2 values —
  on every engine, the ClickHouse ones included (ClickHouse alone would give `NaN`), and in
  the pivot too;
- a pivot with row keys only gives one column `values` (a group by with one measure);
  with spread columns only, one row led by `values` = `func(column)`; the same names,
  rows and types on every engine;
- `median` uses linear interpolation (R7);
- sorting always puts **nulls last**, ascending and descending — a "top N" never returns
  nulls; on several columns each keeps its own direction, the next ones breaking the ties;
- a failed cast yields `NULL`, never an error; numbers cast to integer are **truncated**,
  not rounded; an integer cast to float is the nearest double (`2^53 + 1` is `2^53`: the
  ClickHouse engines gave `NULL`); numeric strings are trimmed of surrounding whitespace;
- in a join, a `NULL` key never matches; a missing side is `NULL`, never a default value;
  a non-key column with the same name on the right gets the `_right` suffix;
- a datetime without timezone is an instant in **UTC**.
- **statistics**: a hypothesis test gives, on every engine, the same rows: the same
  texts, the same counts, and every number equal within a relative **1e-9** (tested on a table of
  5,000 rows with ties, empty values, `NaN`, `-0.0` and a column near 1e9). A row with an empty or
  `NaN` value in a column the test uses is left out on every engine, and the p-value of a test
  never depends on the engine (see below).

## Statistical models

The [statistical models](../capabilities/models.md) (`model` and `model_predict` nodes) are not
operations of the engines and are not counted among the 41: no engine fits a Cox model. The engine
only writes the rows that reach the node, and only the columns the model reads (every column for Predict), into the scripts
bucket; the model runs in R in a Job of its group on Kubernetes, and the engine imports its
results. So the same flow gives the same numbers on every engine for what comes before the model,
and the model's numbers depend on the group's version (kept in the results) and not on the engine.
Compose cannot run them.

## Statistics

The [hypothesis tests](../capabilities/statistics.md) are the one place where the engines'
own functions are deliberately not used for the result. They split the work in two:

- **In the engine**, on the rows and however large the table: the passes that read them
  (counts, means, variances and covariances, quantiles, rank sums, contingency tables,
  histograms, the distance between two distribution functions). They are written in each
  engine's own dialect and read at most one row per group, cell or interval. Means and
  variances are taken of the values less a centre read first, and the stable forms of
  ClickHouse's variance (`varSampStable`) are used, so that a column near 1e9 gives the same
  variance everywhere.
- **In Tabularia's worker**, in one Python module that uses only the standard library,
  **from those numbers to the result**: the statistic, the degrees of freedom, the p-value, the
  critical values, the intervals, the comparisons between pairs, the exact distributions of
  small samples and the curve the report draws. It sees aggregates, never the rows.

Why not in the engine: DuckDB, Polars and BigQuery have no distribution function, and
ClickHouse has whole tests for only some of the 21, with its own approximations. One
implementation of the last step is what makes the answer the same on every engine.

What you may notice:

- The functions of an engine that look like these tests (`welchTTest`, `studentTTest`, `mannWhitneyUTest`
  on ClickHouse) are not used for the result.
- The p-value is accurate to a relative 1e-12 even with a billion rows; the adjusted p-values of the
  Tukey and Games–Howell comparisons to an absolute 2e-10, so one below 1e-8 is right in size and
  not in its digits.
- The work of a test on a very large table is its aggregation passes, on the engine: the
  rank tests sort the *distinct* values, and the report's quartiles keep a column's values
  in the engine's memory. A development sample or a Filter before the test bounds the cost.
- BigQuery computes a group's quartiles through a window function, because it has no exact
  quantile aggregate.

## What differs

Two kinds of difference. The first kind is the dangerous one, because the result changes
without any error.

### Differences that change results silently

| Operation | What differs | Engines |
|---|---|---|
| `not_in` with a `NULL` in the list | DuckDB and BigQuery return **zero rows** (strict SQL: `<> NULL` is never true). | DuckDB, BigQuery |
| `round()` in `compute` | Polars and the ClickHouse engines round half to **even** (`0.5 → 0`); DuckDB and BigQuery round half **away from zero** (`0.5 → 1`), and so does Polars on a decimal column (up to 1.5.4 to even). Relevant for money. | DuckDB, BigQuery |
| `CAST(x AS INTEGER)` in `compute` | Polars and the ClickHouse engines truncate (`47.5 → 47`); DuckDB rounds (`47.5 → 48`). The `cast` operation truncates on every engine: prefer it. | DuckDB |
| `concat()` in `compute` | Polars, DuckDB and BigQuery skip a `NULL` argument; the ClickHouse engines return `NULL`. The `\|\|` operator is consistent everywhere — prefer it. | chDB, ClickHouse |
| `contains` / `ends_with` on a **numeric** column | The number is turned into text differently: `100.0` on Polars and DuckDB, `100` on the ClickHouse engines and BigQuery. | chDB, ClickHouse, BigQuery |
| `join` with key columns of different types | Two integer types of different widths join on every engine, on a common type (the only pair refused: `Int64` with `UInt64` on the ClickHouse engines). A date with a datetime, or a decimal with an integer, also joins on DuckDB and the ClickHouse engines. A number with a text, or an integer with a float, joins only on DuckDB, which coerces and finds matches. Everywhere else these pairs raise an error. | all |
| `cast` to boolean | Polars **fails** on text; DuckDB and BigQuery parse `"true"`/`"false"` (DuckDB also `t`/`1`/`yes`/`y` and `f`/`0`/`no`/`n`, in any case; BigQuery: any non-zero number is `true`); the ClickHouse engines return an integer and turn `-1` into `NULL`. | all |
| A list or a struct column's nulls in the preview's column profile | A ClickHouse array is never null: the ClickHouse engines read a missing list as an empty one, and the profile says 0 nulls where the others count them. | chDB, ClickHouse |

**The size of the `contains` difference, measured on real data.** On a table of 150,000
Italian company names, 37,396 of which contain a full stop, the filter `contains "."`
returns **150,000 rows on Polars** and **37,396 on DuckDB and chDB**: to Polars the full
stop is a metacharacter matching any character. A filter written during design and run in
production on another engine can silently go from "every customer" to "a quarter of them".

Until `contains` is made uniform, treat it as a **regex on Polars** and a **literal
substring elsewhere**. For literal matching that behaves the same everywhere, prefer
`starts with` and `ends with`, which have no such difference.

### Engine-level behaviour

Legitimate dialect differences. Know them, choose accordingly.

| Topic | Behaviour |
|---|---|
| `median` of a decimal column | Between two values DuckDB and the ClickHouse engines keep the column's decimals (`30.9614` and `30.9615` give `30.9614`); Polars gives a double (`30.96145`). |
| Integer overflow in `sum` | A sum of integers is made in 128 bits on every engine, and one that does not fit an `Int64` is an error naming the column (in a group or a crosstab, the same message everywhere); change the column to a decimal number first. Before 1.5.4 Polars, chDB and ClickHouse wrapped around silently. |
| Copy of a semantic model's table (external ClickHouse) | The ClickHouse user of the engine needs `CREATE` on its database to make the MergeTree copy of a materialized model's wide table (from `CLICKHOUSE_EXTERNAL__MATERIALIZE_MODEL_MIN_ROWS` rows, 200,000 by default). A server that refuses is skipped without an error and the questions read the parquet. The assistant's read-only user ([clickhouse-ai-user](clickhouse-ai-user.md)) never makes one. |
| `first` / `last`, and which row `unique` keeps | After a `sort`, the first and last rows **in that order**, on Polars, DuckDB and the ClickHouse engines (checked on 400 000 rows, a ClickHouse server included). Without a sort, the first and last rows of the data as read on Polars and DuckDB; any row of the group on the ClickHouse engines and BigQuery. |
| Casting text to `datetime` | The ClickHouse engines parse almost anything, including a numeric string read as a Unix timestamp, into a `DateTime64(6)` that holds 1900–2299: a year outside it is `NULL` there (a cast to datetime used to go through the 32-bit `DateTime`: a date of 1955 became 1970-01-01, one of 2150 2106, and an instant lost its microseconds); Polars, DuckDB and BigQuery only accept standard formats and return `NULL` otherwise. Polars and DuckDB **drop** a `Z` or a UTC offset written after the seconds and keep the clock time: `2024-01-05 10:30:00+02` is 10:30 UTC, not 08:30. They disagree on `24:00:00` (DuckDB: midnight of the next day; Polars: `NULL`), on `23:59:60`, a `Z` right after the minutes, a lowercase `z` and an offset after a space (Polars reads them; DuckDB: `NULL`). |
| Casting text to `date` | Permissiveness varies: `2024-1-5` works on Polars, DuckDB and BigQuery, `2024/01/05` and `2024-01-05 10:00` only on DuckDB. A two-digit year is that year, not this century's: `24-01-05` is the year 24 on Polars and DuckDB. Use ISO dates. |
| Casting text to `float` | `inf`, `nan` and a number beyond the double range (`1e400` → infinity) agree on Polars and DuckDB; `1_000.5` is 1000.5 on DuckDB and `NULL` on Polars. |
| A number with a point in SQL (`1.22`) | A double on Polars, in calculated columns, contract rules and SQL nodes: `amount / 1.22` keeps all its digits. DuckDB reads an exact decimal, whose digits add up when it is multiplied. On Polars a decimal is asked for by name: `CAST(1.22 AS DECIMAL(10, 2))`. |
| `CAST(text AS TIMESTAMP)` in a SQL node or script | Polars finds the format from the first values and takes no `Z` nor offset: with one, `CAST` fails and `TRY_CAST` is `NULL`. The `cast` operation, a calculated column and a contract rule read it and keep the clock time. |
| An `Int64` put together with a `UInt64` (a union, a sum) | An exact `Decimal(38, 0)` on Polars, as on DuckDB. Up to 1.5.4 Polars gave a double, which rounds past 2^53. |
| `NaN` in a filter `greater than` | Polars and DuckDB hold `NaN` the greatest number. DuckDB may leave its rows out all the same, when every other value of that stretch of the file is below the limit: a file says its highest value without counting `NaN`. |
| Position of a text (`strpos`, `position`) | DuckDB counts characters; Polars, and ClickHouse's `position`, count bytes: `strpos('città x', 'x')` is 7 on DuckDB and 8 on Polars. ClickHouse's `positionUTF8` counts characters. |
| `mean` of a boolean column | Polars and the ClickHouse engines count `true` as 1 (true, false, true → 0.667); DuckDB has no mean of a boolean, and the run fails. |
| Integer division `//` | Truncates toward zero on Polars, DuckDB and BigQuery (`-7 // 2 = -3`), and `%` takes the sign of the dividend on every engine (`-5 % 3 = -2`). Up to 1.5.4 Polars rounded down (`-4`, and `1`). `DIV` / `intDiv` exist only on the ClickHouse engines and BigQuery. |
| SQL functions inside `compute` | `compute` parses real SQL expressions, so the dialect is the engine's: `year(d)` works on DuckDB and the ClickHouse engines but not on Polars (use `EXTRACT`); `^` is a power operator only on DuckDB. These fail loudly. **BigQuery transpiles the expression from the DuckDB dialect with sqlglot** (`%` → `MOD`, `strftime` → `FORMAT_DATE`, `year()` → `EXTRACT`, `//` → `DIV`); GoogleSQL-only functions pass through untouched, and an expression sqlglot cannot parse is sent as written. |
| Whitespace trimmed when casting text to a number | Polars and BigQuery remove tabs and newlines too; DuckDB and the ClickHouse engines remove spaces only. |
| `sample` (random p%) | Deterministic on every engine, but each engine hashes rows its own way, so the *same* fraction picks *different* rows on Polars, DuckDB, the ClickHouse engines and BigQuery (`FARM_FINGERPRINT`). |
| Column names on BigQuery | BigQuery only accepts letters, digits and underscores. Names such as `Ragione Sociale` or `Importo (€)` are mapped to safe names inside the query and restored in the results; nothing changes for the flow, but a `compute` or `sql` expression must quote such a column with backticks exactly as the flow names it. |

## Rules of thumb

1. **Keep the production engine equal to the development engine** unless you have a
   reason not to. When they differ, re-check any flow that uses an operation from the
   first table above.
2. **Prefer `\|\|` over `concat()`**, and ISO dates in text you cast.
3. **Sort explicitly** when you rely on `first`, `last`, or which duplicate `unique` keeps.
4. **In `compute`, write the engine's SQL** (its dialect): `round()`, a `CAST` to an integer, `%`
   and the date functions can give other numbers on another engine.
5. **Check the engine recorded on the run** when a production number differs from what you
   saw in the editor. It is the first thing to look at.
6. **On BigQuery, write `compute` expressions in the DuckDB dialect**: they are translated;
   GoogleSQL-only functions work too but will not run elsewhere.

## Where these findings come from

The catalogue above is the result of an audit that ran the same inputs through the four
in-process and ClickHouse engines and compared them; the BigQuery entries come from the
same oracle suite run live against a GCP project on 2026-09-18. The guarantees are locked
by that suite, [`backend/tests/test_data_correctness.py`](../../backend/tests/test_data_correctness.py),
where each case declares its hand-computed expected result.
