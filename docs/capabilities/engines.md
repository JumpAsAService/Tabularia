# Engines: where the work runs

Tabularia computes flows, previews and the Viewer on one of five engines: Polars, DuckDB
and chDB inside the workers, or an external ClickHouse server and Google BigQuery
outside them. The flow does not change from one to the other, because it is stored as a
list of operations and each engine translates them; the engine is a setting of the flow,
and a flow can use one engine while you design it and another in production. An
administrator decides which engines may be chosen.

## At a glance

| Engine | id | Where the compute runs | What it needs | Choose it when |
|---|---|---|---|---|
| **DuckDB** *(default)* | `duckdb` | In the worker process, spilling to disk | Nothing | Day-to-day work, very large joins and aggregations on one machine |
| **Polars** | `polars` | In the worker process, streaming, spilling to disk | Nothing | Day-to-day work, with Polars' own SQL in the calculated columns |
| **chDB** | `chdb` | In the worker process (embedded ClickHouse) | An image built with chDB | Trying the ClickHouse dialect without a server |
| **ClickHouse (external)** | `clickhouse` | On a managed or self-hosted ClickHouse server | `CLICKHOUSE_EXTERNAL__HOST` and a server the workers can reach | Big tables, a ClickHouse you already run |
| **BigQuery** | `bigquery` | On Google BigQuery, serverless | `BIGQUERY__PROJECT`, a service account, and Google Cloud Storage as the object storage | Data already on Google Cloud, no servers to run |

Polars and DuckDB run every operation. chDB, ClickHouse and BigQuery run all of them but
the **Foreach loop**, and BigQuery has no median inside a pivot. An engine that cannot
run an operation fails with a message that names it; it never hands the work to another
engine without saying so.

## How it works

### Each engine reads the same parquet files

Datasources, cached steps and results are parquet files in one bucket. The in-process
engines read them in the worker, DuckDB and chDB reading only the columns and row groups
a query needs. The external ClickHouse engine, with the `s3` transport (the default),
has the server read and write the files on the storage itself, so nothing passes
through the workers; with `push`, the worker loads the source into a staging table and
streams the result back, for a server that cannot see the bucket. BigQuery reads each
file as a temporary external table of the query, so nothing is loaded into a dataset.

### Which engines exist on an installation

- **Polars** and **DuckDB** are always there.
- **chDB** is only in images built with `WITH_CHDB=true`. The published images are built
  without it; the development Docker Compose stack builds its images with it. Where it
  is missing, the engine picker shows it as «not configured».
- **ClickHouse (external)** appears once `CLICKHOUSE_EXTERNAL__HOST` is set, with the
  connection settings in [Configuration](../configuration.md#external-clickhouse-engine),
  or once an administrator sets the server in **Administration → Settings → ClickHouse
  connection**, with a connection test ([guide](../engine-settings.md#the-clickhouse-connection)).
- **More ClickHouse servers**, one entry each in the pickers, once an administrator adds them in
  the panel: the nightly loads on one, what people look at on another
  ([guide](../engine-settings.md#other-clickhouse-servers)). Development and production may be two
  of them.
- **BigQuery** appears once `BIGQUERY__PROJECT` and the service account's key are set;
  the object storage must be Google Cloud Storage
  ([Configuration](../configuration.md#bigquery-engine)).

### Choosing the engine of a flow

Every flow carries two engines:

- **The development engine**, chosen when the flow is created: **Explore** → **New** →
  **New flow**, or **New flow** in the **Flows** tab, opens the **Execution engine**
  list, where your **Preferred engine** is marked «preferred». The editor uses it for
  previews, charts, downloads and the **Run** button. The editor's toolbar shows it
  beside the brand, followed by the production engine when that is another one
  («Polars → ClickHouse»).
- **The production engine**, optional: in the **Flows** tab, open the flow's card and
  set **Engine (production)**. Scheduled runs, flow groups and **Run in production** use
  it; «same as development» leaves them on the development engine.

![The New flow button open on the Execution engine list: Polars marked preferred, DuckDB, chDB, ClickHouse (external), BigQuery](../media/guide/engines/new-flow-engine-picker.png)

***New flow** asks for the development engine first; your preferred one is marked.*

![A flow's card in the Flows tab with Engine (production) set to same as development](../media/guide/engines/flow-card-production-engine.png)

*A flow's card in the **Flows** tab: **Engine (production)**, the engine of its schedules and of **Run in production**.*

So a flow can be designed on Polars, with a development sample on its sources, and run
every night on ClickHouse or BigQuery on the whole table. Every run records the engine it
actually ran on (the `engine` field of the run in the API), which is the first thing to
check when a production number differs from what the editor showed.

The engine is chosen in three more places, each for itself: the Viewer (**engine**, at
the top), a [SQL script](../sql-scripts.md) on the catalogue, and the **Preferred
engine** in **Settings**, which is only the default the Viewer and new flows start from.

### The engines the administrator allows

**Administration → Engines** lists each engine with **Flows still using it**. Turning one
off («Stop new flows from choosing it») removes it from every picker: it can no longer be
chosen for a new flow, as a development or production engine of an existing one, or in
the Viewer. It does **not** stop the flows that already use it: their schedules keep
running, and the count beside the engine is the list of flows to move. At least one
engine always stays allowed. The pickers tell «not allowed here» apart from «not
configured», so nobody looks for a missing variable when the reason is a policy.
Allowing and disallowing are in the audit log (`engine.allow`, `engine.disallow`).

![Administration, Engines: polars used by 13 flows, duckdb, chdb, clickhouse and bigquery by none, each with its switch](../media/guide/admin/engines-allowed.png)

***Administration → Engines**: each engine, the flows still using it, and the switch that allows or stops it.*

### Save memory

A flow's steps run together, so two joins and an aggregation want their memory at the same
time. **Save memory**, in the flow's options beside the engine in the editor, makes the runs
of that flow prefer finishing to being fast: one heavy step at a time (join, «Remove
duplicates», group by, pivot), its result kept in a temporary file that the next step reads
and that is removed when the run ends. It is off by default, and previews, counts and
profiles do not change. The result has the same rows and types; a sort keeps its order, and
the steps of a loop are computed as without the option.

| Engine | What the option does |
|---|---|
| **ClickHouse (external)**, reading from the storage (`s3`) | One heavy step at a time; joins, and «Remove duplicates» on some columns, in pieces |
| **DuckDB** | One heavy step at a time, in temporary tables that spill to disk, with fewer threads |
| **Polars** | One heavy step at a time; joins, «Remove duplicates» and group by in pieces |
| **chDB**, **BigQuery**, **ClickHouse (external)** with `push` | No effect: the run is as without it |

Pieces cost time, since each one reads the tables again. The option does not make every run
fit: below a certain memory a query fails however small its pieces.

### One semantics, documented differences

The engines follow one data standard, the semantics of SQL: comparisons with null are
false, aggregates ignore nulls, a failed cast gives null, sorting puts nulls last, a null
join key never matches, datetimes are UTC instants. An oracle test suite runs the same
hand-computed expectations on all five engines. What still differs (rounding of a `.5`,
the modulo of negative numbers, how text is cast to dates, the SQL dialect of
**Computed column** and **Execute SQL**) is listed in
[Engine differences](../engines/engine-differences.md): read it before giving a flow a
production engine other than its development one.

## Example: design on Polars, run on ClickHouse

A team designs on Polars and wants the nightly run on the company's ClickHouse.

1. **The administrator enables the engine.** With Helm, in the values:

   ```yaml
   externalServices:
     clickhouse:
       host: clickhouse.example.com
       port: 8443
       secure: true
       username: tabularia
       database: tabularia
       transport: s3
       s3Endpoint: https://s3.example.com
       s3NamedCollection: tabularia_bucket
   secrets:
     clickhousePassword: "…"
   ```

   With Docker Compose, the same settings are the `CLICKHOUSE_EXTERNAL__*` variables in
   `infrastructure/.env`. After the restart, **ClickHouse (external)** appears in the
   pickers.
2. **The analyst keeps designing on Polars.** The flow «Revenue by Region and Channel»
   ([the flows example](flows.md#example-revenue-by-region-and-channel-on-the-sample-data))
   stays on Polars; its `order_rows` source gets a **Development sample** of the first
   100,000 rows, so previews stay fast.
3. **The production engine is set.** In the **Flows** tab, on the flow's card,
   **Engine (production)** → **ClickHouse (external)**. The same change through the API:

   ```bash
   curl -X PATCH https://tabularia.example.com/api/flows/42 \
     -H "Authorization: Bearer tab_…" -H "Content-Type: application/json" \
     -d '{"production_engine": "clickhouse"}'
   ```

4. **A trial run.** The card's run button («Run now with the production engine») runs
   the flow on ClickHouse, on every row: the development sample is never applied in
   production. Compare the result with the editor's; if a number differs, check the
   operations listed in [Engine differences](../engines/engine-differences.md).
5. **The schedule.** Put the flow on a schedule ([Scheduling](scheduling.md)): every
   scheduled run uses ClickHouse, and records it.

On BigQuery the steps are the same, with `BIGQUERY__MAXIMUM_BYTES_BILLED` (20 GiB by
default) as the ceiling every query is checked against before it runs.

### Measured numbers

From the measurements published with the project:

- **External ClickHouse, `s3` transport**: an aggregation over 25 million rows answers
  in 0.6 s instead of 18 s, because the parquet files are written with large row groups
  (`INGEST__PARQUET_ROW_GROUP_ROWS`, one million by default) that the server can skip.
- **BigQuery**, on a table of 25 million rows and 50 columns with a development sample
  of 100,000 rows: 0.6–1.1 s per click in the editor with the step cache, 1.1–2.9 s
  without. BigQuery bills the columns a query touches: on that table an aggregation
  read 100 MB–1 GB, a sort of whole rows about 19 GB.

## Permissions

| To | You need |
|---|---|
| Choose the development engine of a new flow | **EDIT** on the folder, and the engine allowed |
| Change a flow's development or production engine | **EDIT** on the flow's folder, and the engine allowed |
| Run in production | **RUN** on the flow's folder |
| Allow or disallow an engine | Administrator; observers see the panel read-only |

## Limits and good to know

- The development engine can be changed after creation only through the API
  (`PATCH /flows/{id}` with `engine`); the interface changes the production engine.
- A duplicate keeps both engines of the original; if one of them is no longer allowed,
  the copy is refused.
- Multi-replica ClickHouse services are not handled yet: cancelling a query and the
  **Performance** page talk to one replica. With several servers the page asks which one.
- Two ClickHouse servers share no step cache, since their versions may differ: a flow run on the
  second computes its steps again.
- DuckDB and Polars spill to the worker's temporary disk when a sort, a join or an
  aggregation does not fit their process's share of the memory; on Kubernetes they use at
  most half of `TMP_SIZE_LIMIT`, and a query that needs more fails saying so. chDB has its own memory and spill limits (`CHDB_MAX_*`).
- Engine limits that can change while everything runs are in **Administration →
  Settings** ([Settings from the panel](../engine-settings.md)).

## Related

- [Engine differences](../engines/engine-differences.md): the contract between engines
- [The ClickHouse user for the assistant](../engines/clickhouse-ai-user.md)
- [Flows](flows.md) and [Preview and analysis](preview-and-analysis.md)
- [Configuration](../configuration.md#embedded-engines-chdb-duckdb-polars): every engine variable
