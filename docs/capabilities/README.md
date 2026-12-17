# Capabilities

What Tabularia does, one capability per page: preparing data on a canvas, analysing it,
asking it questions, printing it as reports, showing it on dashboards, running Python, R, SQL and container images
on it, chaining and scheduling the work, and choosing where it is computed. Each page
says where the feature is in the interface, how it works, who may use it and what it
does not do, with an example on the sample data of the Docker Compose stack.

![The flow editor with the sample flow Margin by Category and Month](../media/guide/flows/flow-editor-margin.png)

*The flow editor, where most of the work starts: the sample flow «Margin by Category and Month» with the selected step's rows below.*

## The map

### Prepare and analyse

| Capability | What it gives you | Page |
|---|---|---|
| The home page | The page Tabularia opens on, a grid of widgets each person arranges: what they changed last, what failed, their shortcuts and notes | [The home page](home.md) |
| Low-code flows | A pipeline drawn on a canvas: sources, 19 transformations and a loop, 21 statistical tests, outputs, each step previewed on the whole table | [Flows](flows.md) |
| From a draft to production | A draft and a published version, tests before every publication, every publication a commit in Git, and production following a reviewed branch | [From a draft to production](flows-to-production.md) |
| Statistics | The whole picture: 21 hypothesis tests that run on every engine and 16 statistical models that run on Kubernetes, how to choose between them and how to read a report | [Statistics in Tabularia](statistics-overview.md) |
| Hypothesis tests | 21 tests as nodes of a flow (t tests, ANOVA with post-hoc comparisons, variances, proportions, chi-square, Fisher, McNemar, Cochran–Mantel–Haenszel, G test, correlation, rank tests, normality), the same numbers on every engine, with a report of each test as PDF or Excel | [Statistics: hypothesis tests](statistics.md) |
| Statistical models | Seventeen models in eight groups, as nodes of a flow, run as Jobs on Kubernetes (R, and Python for boosting, pre-trained forecasting and Bayesian models): linear and logistic regression (with ridge, lasso and elastic net), Kaplan–Meier, Cox, parametric survival, ARIMA, the decomposition of a series, volatility (GARCH) and risk simulation, XGBoost and CatBoost, customer lifetime value and BG/BB, A/B tests with their planning, forecasts from a pre-trained model, and Bayesian models drawn as a graph; each with a report that opens on the checks of its assumptions and explains its method; optional recording in MLflow, and a Predict node that applies a registered model | [Statistical models](models.md) |
| Bayesian models | A model drawn as a graph of data, parameters with their priors and a likelihood, with ten templates and groups for hierarchical models and series; its Stan program shown read only, saved in versions, sampled by a node of a flow with a report of the sampler's measures and predictive checks drawn as charts; optional MLflow recording and an assistant that proposes changes you apply; an administrator's guide for the compile cache and the limits | [Bayesian models](bayesian-models.md) |
| Preview and analysis | The data of every step as a table or a chart, the Viewer, where a table is built by dragging fields onto Rows, Columns and Measures, with filters and computed fields, saved views, CSV and Excel downloads | [Preview and analysis](preview-and-analysis.md) |
| Semantic models (work in progress, off by default) | What the data means, said once: the facts, the tables that describe them, the joins drawn on a canvas, measures, attributes with the levels of their dates, row rules that keep each person to their rows, measures that do not add up across time; asked by name from the designer or the API, live or written as a table | [Semantic models](semantic-models.md) |
| Lineage | How connections, datasources, flows, scripts, notebooks, semantic models, flow groups and destinations depend on each other, what a change would reach, what is stale | [Lineage](lineage.md) |
| Ask your data | Questions in plain language over the datasources you may read, answered with the query and the table behind the numbers | [Ask your data](ask-your-data.md) |
| Pixel-perfect reports | Paginated reports designed in the browser: bands in millimetres, tables grouped with subtotals over many pages, 14 kinds of chart and KPI cards, parameters; read on screen, downloaded as PDF or Excel, sent by email | [Reports](reports.md), [functions](report-functions.md) |
| Dashboards | A screen of live tiles on an adaptive grid: KPIs, 14 kinds of chart, tables, matrices; parameters, a click on a chart that filters the others, a refresh shared by everyone; a PDF or an image, an email from a flow group | [Dashboards](dashboards.md) |
| Share links | A report or a dashboard given to someone outside Tabularia with a link and a password of their own, live and with your rights, or embedded in another site's pages; expiry, revocation, audit, an off switch for the administrator | [Share links](share-links.md) |

### Code and containers

| Capability | What it gives you | Page |
|---|---|---|
| Python and R | Code in environments an administrator defines, run as Kubernetes Jobs, as a step of a flow or as a saved script | [Python and R](../scripting.md) |
| SQL scripts | SQL kept in a folder with its versions, run on the catalogue or on a database connection, exported or written into a datasource | [SQL scripts](../sql-scripts.md) |
| marimo notebooks | Notebooks written in marimo's editor, kept in a folder and opened as web apps that read the datasources with their author's rights | [marimo notebooks as apps](notebooks.md) |
| Data APIs | Datasources published as read-only HTTP APIs for other systems, with chosen columns and filters, keys shown once, expiry, rate limits and allowed addresses, answered by pods of their own; Kubernetes only | [Data APIs](../data-apis.md) |
| Docker images in flows | Your own images, from the registries an administrator grants, run as a step of a flow with its input and output | [The Container node](../container-node.md) |

### Orchestrate

| Capability | What it gives you | Page |
|---|---|---|
| Flow groups | Flows, refreshes, scripts, images and emails in steps: the cells of a step in parallel, the steps in order | [Flow groups](flow-groups.md) |
| Incremental datasources | A datasource of a database refreshed by reading only its new rows, with a sync and a compaction to keep it right and quick | [Incremental datasources](incremental-datasources.md) |
| Consumers of a stream | A Kafka topic read as it arrives into a datasource, a batch a minute, made in a form; its failures on the Runs page | [Consumers of a stream](streams.md) |
| Write modes | The three ways an Output writes to a database table or a Tabularia datasource: replace, append, and delete and insert by key | [Write modes](write-modes.md) |
| The trash | A deleted object can be restored by an administrator for some days, as it was: its versions, its runs, its schedule | [The trash](trash.md) |
| Scheduling | Flows, datasource refreshes, scripts and flow groups on a cron, in the installation's time zone, with an email when a scheduled flow fails | [Scheduling](scheduling.md) |
| Dynamic dates | File names, folders, API calls and outputs with dates that move by themselves (`{yesterday:yyyyMMdd}`) and ranges of days | [Placeholders](../placeholders.md) |
| Pushmail | Datasources sent by email as Excel files, reports as PDF or Excel with their summary in the message, dashboards as PDF or image, as a step of a flow group | [Pushmail](../pushmail.md) |

### Where it runs, and where it goes

| Capability | What it gives you | Page |
|---|---|---|
| Engines | The same flow on Polars, DuckDB, chDB, an external ClickHouse or BigQuery, one engine for design and another for production | [Engines](engines.md) |
| Export to dbt | A flow as a dbt project: models, sources, tests from the data contract, ready for your repository | [Export to dbt](../dbt-export.md) |

## Common ground

A few things hold for every capability above.

- **Everything lives in folders.** Flows, datasources, saved views, scripts, SQL
  scripts, notebooks, semantic models, reports, dashboards, flow groups and connections are objects in a folder, and the folder's
  permissions decide who sees, runs, edits or connects: VIEW, RUN, EDIT, MANAGE and
  CONNECT ([Permissions](../governance/permissions.md)).
- **Datasources are the shared currency.** Flows read datasources and publish new ones;
  the Viewer, the assistant, SQL scripts and flow groups read the same catalogue. Where
  data comes from is in [Sources](../sources/README.md), where it can go in
  [Destinations](../connections/destinations.md).
- **The whole table, unless you ask otherwise.** Previews, charts and runs read every
  row. A development sample, per source node, is the explicit exception, and it never
  reaches a scheduled run.
- **Everything is recorded.** Runs keep their history, objects keep their versions, and
  saves, runs, exports and permission changes go to the audit log.
- **Kubernetes for code.** Python, R, notebooks and container images run as Kubernetes
  Jobs: on a Docker Compose installation those features are shown greyed out with the
  reason.
- **AI is optional.** The assistants need a model configured by an administrator
  ([AI in Tabularia](../integrations/ai.md)); without one, nothing else changes.
