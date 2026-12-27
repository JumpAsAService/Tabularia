<!-- {% raw %} GitHub Pages: no Liquid in this page -->
# Getting started with Docker Compose

From an empty machine to a first scheduled flow, in about half an hour. You install
Tabularia on one machine with Docker Compose, load the sample data, build a flow that
filters, computes and aggregates, publish its result as a datasource, and let it run
every night.

This is the **trial stack**: it builds the images from the repository and runs the
`main` branch with development settings. To run Tabularia for real, use Kubernetes and
the Helm chart: [Kubernetes and Helm](deploy/kubernetes.md). To have an AI agent install a
published release for you: [Install Tabularia with an AI agent](deploy/ai-agents.md).

Every command and click below was run, in this order, on a clean machine (Docker in
Docker, a fresh `git clone` of `main`). The screenshots come from that run.

**Systems:** Linux, macOS, Windows 10 or 11. What each needs first (step 1):
- **Windows**: Docker Desktop, with WSL 2; the commands run in **PowerShell**.
- **Linux**: Docker Engine with the Compose plugin; the commands run in your terminal.
- **macOS**: Docker Desktop; the commands run in Terminal.

- [1. Prerequisites](#1-prerequisites)
- [2. Get the code](#2-get-the-code)
- [3. Configure](#3-configure)
- [4. Start](#4-start)
- [5. Create the administrator](#5-create-the-administrator)
- [6. Load some data](#6-load-some-data)
- [7. Build your first flow](#7-build-your-first-flow)
- [8. Schedule it](#8-schedule-it)
- [9. Where to go next](#9-where-to-go-next)
- [10. Stop, update, back up, reset](#10-stop-update-back-up-reset)
- [Troubleshooting](#troubleshooting)

## 1. Prerequisites

**Docker.** Docker Engine with the Compose plugin, version 2.24 or later (the
`docker compose` command, not the old `docker-compose`). This guide was run with Docker Engine 29 and Compose 5 on
x86_64 Linux; Docker Desktop on macOS and Windows works the same way.

#### Windows

Install [Docker Desktop](https://www.docker.com/products/docker-desktop/) (it brings
Compose), keep **Use WSL 2** selected, and open it once. Every command of this guide runs
in **PowerShell** (Start menu → `PowerShell`), not as administrator. Docker gets half of
the computer's memory by default; to give it more (see *Resources* below), in PowerShell
run `notepad "$env:USERPROFILE\.wslconfig"`, write `[wsl2]` and, on the next line,
`memory=8GB` (or more), save, quit Docker Desktop, run `wsl --shutdown`, and open Docker
Desktop again.

#### Linux

Install [Docker Engine](https://docs.docker.com/engine/install/) and its Compose plugin
for your distribution. Every command of this guide runs in your terminal, as your normal
user.

#### macOS

Install [Docker Desktop](https://www.docker.com/products/docker-desktop/) (it brings
Compose) and open it once. Its memory is set in *Settings → Resources* (see *Resources*
below). Every command of this guide runs in **Terminal** (Applications → Utilities).

#### All systems

Check:

```bash
docker version
docker compose version
```

**git** to get the code, or a browser: on GitHub, *Code → Download ZIP* gives the same
files (the folder is then `Tabularia-main`). Nothing else: no key to generate, no file
to edit.

**Resources.** Measured on the clean run:

| | Measured | Give Docker at least |
|---|---|---|
| CPU | 8 cores used for the first build | 4 cores |
| Memory | 2.6 GB at rest, with the sample data | 8 GB. The engine and the run, documents and preview workers may grow to 4–6 GB each while they work (18 GB together): with less memory for Docker, lower `BACKEND_MEM_LIMIT`, `WORKER_MEM_LIMIT`, `DOCUMENTS_WORKER_MEM_LIMIT` and `PREVIEW_WORKER_MEM_LIMIT` in `.env` |
| Disk | 13.5 GB after the first start, with the sample data (images and build cache take most of it) | 20 GB free |
| Time | 2 min 42 s for the first `docker compose up -d` (8 cores, a fast connection); then about 15 s until the sign-in page answers | count 5–15 minutes on a laptop or a slower link |

With Docker Desktop, give Docker its memory as in *Docker* above for your system.

**Free ports.** The stack publishes these ports **on 127.0.0.1 only**: open the
browser on the same machine.

| Port | Service |
|---|---|
| 3000 | the app |
| 8000 | the gateway (the API the app calls) |
| 3001 | Grafana |
| 9001 / 9002 | MinIO console / MinIO S3 API |
| 5433 | PostgreSQL (Tabularia's metadata) |
| 5434, 8124 | the sample databases (PostgreSQL, ClickHouse), unless you leave the sample data out |

> [!NOTE]
> On a remote server the browser needs both 3000 and 8000 on its own `localhost`:
> the app calls the gateway at `http://localhost:8000`. Forwarding only 3000 is not
> enough.

This prints the ones already taken (nothing printed: all free):

#### Windows

```powershell
Get-NetTCPConnection -State Listen | Where-Object LocalPort -In 3000,3001,8000,9001,9002,5433,5434,8124
```

#### Linux

```bash
ss -ltn | grep -E ':(3000|3001|8000|9001|9002|5433|5434|8124)\b'
```

#### macOS

```bash
lsof -nP -iTCP -sTCP:LISTEN | grep -E ':(3000|3001|8000|9001|9002|5433|5434|8124) '
```

#### All systems

**Architecture.** Compose builds the images for your machine's architecture. This guide
was run on amd64; the release images on Docker Hub are published for amd64 and arm64
from the same Dockerfiles.

## 2. Get the code

As your normal user (not root):

```bash
git clone https://github.com/JumpAsAService/Tabularia.git
cd Tabularia/infrastructure
```

Every `docker compose` command of this guide runs from this `infrastructure` folder.

> [!NOTE]
> **One Tabularia per machine.** The compose file gives its containers fixed names
> (`dataprep-gateway`, `dataprep-postgres`, …) and its network the fixed name
> `dataprep-network`, so a second copy cannot run beside the first: Docker answers
> *container name already in use*. The volumes, on the other hand, are named after the
> folder (`infrastructure_postgres_data`, …): a second clone, wherever it is, shares the
> data of the first. The images are tagged `tabularia-backend:dev` and so on, and a build
> from another clone moves those tags. To keep a stack you already have, stop it first
> (`docker compose stop`, in its folder). For a separate trial with its own data, set
> `COMPOSE_PROJECT_NAME` (for example `export COMPOSE_PROJECT_NAME=tabularia-trial`, in
> PowerShell `$env:COMPOSE_PROJECT_NAME="tabularia-trial"`) before every `docker compose`
> command: the volumes then take that prefix, and the backup commands of step 10 use it in
> place of `infrastructure`.

#### Windows

Nothing more to do.

#### Linux

The app container runs as user id 1000 and writes into the `frontend` folder of your
clone. If `id -u` prints something other than `1000`, or you cloned as root, give it
that folder before starting: `sudo chown -R 1000:1000 ../frontend`.

#### macOS

Nothing more to do.

## 3. Configure

Nothing to do for a trial. At the first start the stack creates the key that encrypts
the passwords of your database connections (in the `keys` volume, kept with the data),
and the sign-in page creates the administrator (step 5).

To change a setting later, for example the time zone of the schedules, copy the example
settings and edit the copy:

```bash
cp .env.example .env
```

```dotenv
# the time zone of the schedules: '0 6 * * *' means 06:00 here (an IANA name; default UTC)
APP__TIMEZONE=Europe/Rome
```

Then `docker compose up -d` again. Dates on screen follow your browser. Every setting,
with its default: [Configuration reference](configuration.md).

One setting is chosen **before** the first start, not later: the size of the sample
data. See [More sample data](#more-sample-data).

## 4. Start

```bash
docker compose up -d
```

The first time, Compose builds the images (the engine, the gateway, the app, the sample
data loader) and pulls
the others: 2–3 minutes on a fast machine, 5–15 on a laptop. The command returns when
every container has started. Then check:

```bash
docker compose ps
```

`postgres`, `redis`, `minio`, `gateway`, `ai`, `sampledb-postgres` and
`sampledb-clickhouse` must say `(healthy)`; the others `Up`
(`cadvisor` reports `health: starting` for its first minute). A container that says
`Restarting` has a problem: see [Troubleshooting](#troubleshooting).

The logs of one service, for example the gateway:

```bash
docker compose logs --tail 50 gateway
```

The app compiles its pages when it starts: the sign-in page answers about 15 seconds
after `up` returns.

| Service | URL | Credentials |
|---|---|---|
| Tabularia | http://localhost:3000 | the administrator you create at the first visit |
| Gateway (API) | http://localhost:8000 | through the app's sign-in, or an API token |
| Grafana | http://localhost:3001 | read-only without signing in; `admin` / `admin` to edit (`GRAFANA_ADMIN_*` in `.env`). Not needed for the app’s own Administration → Monitoring page, which links to it |
| MinIO console | http://localhost:9001 | `minioadmin` / `minioadmin` (`STORAGE__ACCESS_KEY` / `STORAGE__SECRET_KEY`) |

## 5. Create the administrator

Open http://localhost:3000. The first time, the page asks for the administrator: a name,
an email and a password (at least 12 characters; `admin` and other well-known passwords
are refused), typed twice. **Create the administrator** signs you in. The page appears
only while the installation has no account at all; from then on it is the ordinary
sign-in, with that email and password.

![The sign-in page of a new installation, asking for the name, email and password of the first administrator](media/getting-started/01-sign-in.png)

The installation opens on your [home page](capabilities/home.md), a grid of widgets you can
arrange. **Explore**, the first item of the bar, is where the folders are: the sample data
(step 6) arrives there a minute or two later; reload the page to see the `Sample` folder.

**Theme and language** are in the gear at the top right: five themes (Dark, Light,
Dracula, Monokai, Imperium) and five languages (English, Italiano, Français, Deutsch,
Español). The choice is kept by your browser. The same menu has *Your sessions*,
*API tokens* and *Sign out*.

![The settings menu opened from the gear: the signed-in account, the Theme, Language and Preferred engine lists, then Your sessions, API tokens and Sign out](media/getting-started/02-settings.png)

## 6. Load some data

### a. The sample data (already there)

A fictional pasta and bakery company: an ERP on PostgreSQL and a CRM on ClickHouse, with a
ready-made `Sample` folder in Tabularia. It is part of the stack: three containers, the
two databases and `sampledb-init`, which fills them, waits for the administrator of
step 5, signs in as that administrator and builds the folder. At the `small` scale the
data takes seconds; the container then runs the eleven sample flows once and makes the
views, the reports and the dashboard, about two minutes. Follow it:

```bash
docker compose logs -f sampledb-init
```

While no administrator exists it says *waiting for the administrator: open
http://localhost:3000 and create it*. It ends with `DONE. The «Sample» folder is ready: …`
and exits; `docker compose ps -a` then shows it `Exited (0)`, as it should. It runs again at
every `docker compose up -d` and finds everything already there.

Reload Explore: the `Sample` folder holds the two connections (*Sample ERP (Postgres)*,
*Sample CRM (ClickHouse)*), four saved views, the reports *Margin review* and *Agent scorecard*
([Reports](capabilities/reports.md#the-sample-reports)), the dashboard *Sales overview*
([Dashboards](capabilities/dashboards.md#example-sales-overview)), and three folders: *Flows* (eleven flows,
three of them scheduled), *Private tables* (the company's tables and the flows' results)
and *Public tables* (a calendar, the regions).

![The Sample folder in Explore: the folders Flows, Private tables and Public tables, then the connections, the saved views, the reports and the dashboard](media/getting-started/03-sample-folder.png)

The folder is created with no permissions on it: the administrator sees it, other users
only once the administrator shares it. More: [the sample database](../infrastructure/sampledb/README.md).

#### More sample data

The sample company comes in four sizes. `small`, the default, is made to show everything
working in a few minutes on a laptop; the larger ones are for trying Tabularia on
millions of rows, or on a billion.

| Size | Orders and order lines | CRM activities | Time to generate | Free disk |
|---|---|---|---|---|
| `small` | 30,000 orders, ~100,000 lines | 60,000 | seconds | under 1 GB |
| `medium` | 1 million orders, ~3.5 million lines | 2 million | a few minutes | a few GB |
| `robust` | 12 million orders, ~42 million lines | 60 million | longer | ~20 GB |
| `massive` | as `robust` | **1 billion** | a couple of hours | ~50 GB |

**Choose it before the first `docker compose up -d`.** `sampledb-init` generates the data
only into empty databases: once they are filled, a new size is ignored.

1. From the `infrastructure` folder, create the settings file (as in step 3):

   ```bash
   cp .env.example .env
   ```

2. Open `.env` in a text editor (on Windows, `notepad .env`), find the line
   `#SAMPLES_SCALE=small`, remove the `#` and write the size you want, for example:

   ```dotenv
   SAMPLES_SCALE=medium
   ```

3. Save, then start as in step 4 and create the administrator as in step 5.
   `docker compose logs -f sampledb-init` shows the generation and the import.

**Already started with another size?** The sample databases keep the data of the first
start. To begin again at a new size, reset the stack: `docker compose down -v`
(section 10) deletes **everything**, users, flows and connections included. Then set
`SAMPLES_SCALE` as above and run `docker compose up -d` again.

**Sample data from an older version?** `sampledb-init` fills only empty databases, so
volumes made before the customers had a life (their `clienti` has no `stato` and the
acquisition date means nothing) keep the old tables, and the examples of
[Statistical models](capabilities/models.md) need the new ones. To begin the sample data
again without losing the rest, delete the `Sample` folder in Explore (its tables are copies
of the old data), then, from the `infrastructure` folder:

```bash
docker compose down
docker volume ls --filter name=sampledb
```

The second command lists the two volumes of the sample databases, whose names end in
`sampledb_pg` and `sampledb_ch`; remove those two with `docker volume rm <name> <name>`,
then run `docker compose up -d --build`. Users, flows and connections are kept, because the
other volumes are not touched.

With `massive`, the billion rows are in the CRM log on ClickHouse, where Tabularia reads
large tables best; the import into the `Sample` folder takes about a quarter of an hour
more. More detail: [the sample database](../infrastructure/sampledb/README.md).

### b. Or a file of your own

CSV, TSV, JSON, Excel and parquet files are loaded from the flow editor: in a new flow
(step 7, first two clicks), **Upload file** in the toolbar. The file becomes the flow's
source and the preview shows it at once. An Excel workbook is read from its first visible
sheet; when it has more than one, a window lists them and every sheet you tick becomes a
source of its own.

![The flow editor after Upload file: the CSV is the Source node of a new flow, and the grid under the canvas previews its rows](media/getting-started/14-upload-csv.png)

An uploaded file belongs to that flow. To turn it into a datasource others can use,
publish it with an Output node, as in step 7.

## 7. Build your first flow

The flow: from the sample `orders` table, keep the shipped orders, add the order year,
count the orders by sales channel and year, and publish the result as a datasource.
With your own file, the steps are the same with your columns.

**1. A folder.** In **Explore**, at *All folders*, click **New**, type `My first flows`
and click **Create**. The new folder opens.

**2. A flow.** In the folder, **New → New flow**, then pick the engine: **DuckDB**, the one
marked *Preferred*. The editor opens with one empty *Source* node.

![The New flow dialog listing the engines, each with a line on what it suits; the preferred one is marked](media/getting-started/04-new-flow.png)

**3. Name it.** Click the name field at the top left (*Untitled flow*) and type
`Orders by channel and year`.

**4. The source.** The *Source* node is selected: in the right panel, under
*or use a catalog datasource*, open **choose a datasource…**, type `orders` and pick
**orders (30000 rows)** *Sample › Private tables*. The grid at the bottom previews the
table.

![The flow editor with the Source node set to the orders datasource: its name and row count on the node, its first rows in the grid under the canvas](media/getting-started/05-source.png)

**5. A filter.** Click **+ Operation** in the toolbar: a ring of transformations opens
beside the selected node. Choose **Filter**. The step appears after the node, already
connected; until it has its settings, the grid shows the rows of its input, with a line
saying so. In the right panel set **Column** `stato`, **Operator** `equals`, **Value** `evaso` (shipped)
and press Enter. The preview shows only shipped orders.

![A Filter node after the source, with Column stato, Operator equals and Value evaso in the right panel; the grid shows only shipped orders](media/getting-started/06-filter.png)

**6. A computed column.** **+ Operation** again, then **Computed column**. In the
first box type the column name `order_year`, in the second the SQL expression
`EXTRACT(YEAR FROM data_ordine)`, then press Tab. The preview gains an `order_year`
column. A wrong expression is reported in the preview while you type.

![A Computed column node with the name order_year and the expression EXTRACT(YEAR FROM data_ordine); the grid has the new order_year column](media/getting-started/07-computed-column.png)

**7. A group by.** **+ Operation**, then **Group by**. Tick `canale` and
`order_year`. Under *Aggregations* click **+ add**, choose the column `id`, the function
`count`, type `orders` as the alias and press Tab (the alias is applied when you leave
the box; until then the column is called `id_count`). The preview now has one row per
channel and year.

![A Group by node with canale and order_year ticked and the aggregation count of id as orders; the grid has one row per channel and year](media/getting-started/08-group-by.png)

**Preview any step.** Click any node of the canvas: the grid shows that step's output.
The steps already computed are kept in a cache (the green glow), so going back to them
is fast.

**8. The output.** At the bottom of the left sidebar, drag **Output (datasource /
database)** onto the canvas, to the right of *Group by*. Connect them: drag from the
small dot on the right edge of *Group by* to the dot on the left edge of the Output.
With the Output selected, in the right panel:

- **Destination**: *Tabularia Datasource* (the default);
- **Datasource name**: `shipped_orders_by_channel_year`;
- **Folder**: `My first flows`;
- **Description**: `Shipped orders per sales channel and year`;
- switch on **Overwrite if it already exists**: every later run, the scheduled ones too,
  refreshes the same datasource.

The wand button in the canvas controls (*Arrange the flow*) lines the nodes up.

![The Output node connected after Group by, with destination Tabularia Datasource, the datasource name, its folder and the overwrite option in the right panel](media/getting-started/09-output.png)

**9. Save.** **Save** in the toolbar (or Ctrl+S): *Flow "Orders by channel and year"
saved*, and the address becomes `/editor?flow=<id>`.

**10. Run.** **Run** in the toolbar opens *Run flow*: the flow runs on the whole dataset,
on a worker, and launches one run per Output. Click **Run**. A couple of seconds later
the toolbar and a notification say *Datasource "shipped_orders_by_channel_year":
completed: 20 rows → datasource "shipped_orders_by_channel_year"*.

![The flow of five nodes after Run: a message says the run completed and names the datasource it wrote, 20 rows](media/getting-started/10-run.png)

**11. The result.** **Datasources** in the top bar lists it (search `shipped`); click it
to read and edit its description and its fields' descriptions. **Analysis → Viewer**
opens it to build a table from its fields (rows, groups, a cross table), with filters
and charts, without changing it. **Runs** has the run: the
page opens on *Failed*, click **All**.

![The Datasources page listing the datasource the flow published, with its folder, rows and last refresh](media/getting-started/11-datasources.png)

## 8. Schedule it

**Flows** in the top bar lists every flow. On the row of *Orders by channel and year*,
click the calendar button (**Schedule run**).

![The Schedule dialog of the flow: a cron expression field, the presets Every 15 min, Every hour, Every night (03:00) and Every Monday (06:00), and the engine for scheduled runs](media/getting-started/13-schedule.png)

- **Cron expression**: minute, hour, day of month, month, day of week, read in the time
  zone of `APP__TIMEZONE` (the dialog shows it). The presets fill it in: *Every 15 min*,
  *Every hour*, *Every night (03:00)*, *Every Monday (06:00)*. Every day at 06:00 is
  `0 6 * * *`.
- **Engine for scheduled runs**: *same as development* (the engine the flow was built
  with) or another one, for example a ClickHouse or BigQuery engine once configured. The
  editor keeps working with the development engine.

Click **Save**. The row gets a green **next run** label, with the date and time on your
clock (hover it for the cron), and the *Schedule load* panel above the list places the
flow's runs on the coming week.

To see it fire now, set the cron two minutes ahead **on the clock of `APP__TIMEZONE`**,
which is UTC until you change it and may not be your own: in Italy, UTC is one hour
behind in winter and two in summer. The dialog names the time zone (*Times in timezone
UTC*) and, under the cron, reads it back (*At 18:13*). So when that clock says 18:11,
type `13 18 * * *`. Within a minute after 18:13, **Runs** (click **All**) shows two new
rows for the flow whose author is **schedule**: the launch and the run of its Output.
Then put the real schedule back.

![The Runs page: the runs of Orders by channel and year, all Success, the latest ones started by the schedule and the earlier one by the administrator](media/getting-started/12-runs.png)

Every run reads the whole table, never the development sample (that is for the previews), and with
*Overwrite if it already exists* it refreshes the same datasource each time.

## 9. Where to go next

**Your databases.** In a folder, **New → New connection**: PostgreSQL, MySQL, MariaDB,
ClickHouse, Trino, Oracle, Microsoft SQL Server, S3, SMTP, SharePoint, SFTP, HTTP API.
Then **New → Datasource from a database** reads a table or a query into a snapshot that
flows use and that you refresh by hand or on a schedule. The two sample connections are
working examples. SQL Server needs its driver in the image: [Microsoft SQL Server](sqlserver.md).

**Files on a server.** An SFTP connection reads the files of a folder that match a
pattern, stacks them into one table, and writes flow results back as files:
[SFTP](sftp.md). The same for a bucket: [S3 buckets](s3-datasource.md).

**An HTTP API.** A datasource «API call» turns the answers of a REST/JSON API into a
table. The guide walks through free APIs field by field, starting with the ECB exchange
rates from Frankfurter, no key needed:
[HTTP APIs, examples](api-datasource.md#examples-three-free-apis-field-by-field).

**Dates that move by themselves.** `{today-30}` in an API path, a file name or an
output name becomes a date at each run, in the time zone you choose:
[Dynamic dates in inputs and outputs](placeholders.md).

**SQL on the catalog.** Explore → New → **SQL script**: SQL over the datasources you can
read, run with Ctrl+Enter, saved with its versions in a folder and shared with it:
[SQL scripts](sql-scripts.md).

**Data contracts.** The **Data contract** button of a datasource (in Datasources and
Explore) declares its columns, types and rules on the values; every new load is checked,
with a warning or an error, and the contract exports to ODCS. See
[Data contracts](governance/data-contracts.md).

**Export to dbt.** On the Flows page, **Export flow → dbt** turns a flow into a dbt
project for your data team, with the data contract as tests. Read its
[limits](dbt-export.md#limits) before relying on it: [Export to dbt](dbt-export.md).

**Python, R and your own images (Kubernetes only).** The Script node (Python and R
code in environments an administrator builds), saved scripts and the Container node
(images from your container registries) run as Kubernetes Jobs, so this stack does not
have them. You still see them, greyed out, with the reason when you point at them: the
*Scripting environments* and *Container registries* sections of Administration, the
*Script* and *Container* nodes in the editor's sidebar (they cannot be dragged), and
**New → Script (Python or R)** in Explore. A flow made on a cluster with these nodes
opens and saves as it is; a run that reaches one of them fails, saying that scripting
or containers are off on this installation. **Administration → Backups**, the automatic
backups of the database, is greyed out as well: on this stack back up the `postgres`
service with its own `pg_dump`. To try them on your own computer, use
[minikube](deploy/minikube.md) or a [kind](deploy/kind.md) cluster; what they do is in
[Python and R in flows](scripting.md) and [The Container node](container-node.md).

**Production.** Kubernetes and the Helm chart: [Kubernetes and Helm](deploy/kubernetes.md),
then the [install and upgrade checklist](deploy/release-checklist.md).

## 10. Stop, update, back up, reset

All from the `infrastructure` folder.

**Stop and start again**, keeping everything:

```bash
docker compose stop
docker compose start
```

`docker compose down` also removes the containers (not the data); `docker compose up -d`
creates them again.

**Update** to the latest `main`:

```bash
git pull
docker compose up -d --build
```

Compose rebuilds what changed and recreates those containers; the gateway upgrades its
database schema by itself when it starts. With nothing new it takes seconds.

**Back up.** The data lives in Docker volumes named after the folder:
`infrastructure_postgres_data` (users, flows, schedules, connections, runs),
`infrastructure_minio_data` (the datasets, as parquet files) and `infrastructure_keys`
(the key that encrypts the connection passwords: without it they cannot be read). Stop
the stack, archive the three, keep `.env` with them if you made one, start again:

```bash
docker compose stop
mkdir -p ~/tabularia-backup
for v in postgres_data minio_data keys; do
  docker run --rm -v infrastructure_$v:/data -v ~/tabularia-backup:/backup alpine \
    tar czf /backup/$v.tgz -C /data .
done
[ -f .env ] && cp .env ~/tabularia-backup/env
docker compose start
```

**Restore** into empty volumes (after a reset, or on another machine): create the
containers and volumes without starting them, unpack, start.

```bash
docker compose create
for v in postgres_data minio_data keys; do
  docker run --rm -v infrastructure_$v:/data -v ~/tabularia-backup:/backup alpine \
    tar xzf /backup/$v.tgz -C /data
done
docker compose up -d
```

**Reset.** `down -v` removes the containers **and every volume**:

```bash
docker compose down -v
```

> [!WARNING]
> **`-v` deletes all the data**: users, flows, schedules, connections, run history,
> every dataset, the sample databases. Only the images and your `.env` remain. Without
> `-v`, `docker compose down` keeps the data.

To also free the disk the images and the build cache take (11–13 GB):

```bash
docker compose down -v --rmi all
docker builder prune -f
```

## Troubleshooting

The messages below are the real ones, reproduced on the clean run.

**The gateway never becomes healthy: `SECURITY__FERNET_KEY is not valid`.** A key was
set in `.env` but is not a key (typed by hand, cut short). `docker compose logs gateway`
shows:

```text
RuntimeError: SECURITY__FERNET_KEY is not valid (Fernet key must be 32 url-safe base64-encoded bytes.): …
```

Remove the `SECURITY__FERNET_KEY=` value from `.env` (the stack then uses the key it
created) or generate a real one with `openssl rand -base64 32 | tr '+/' '-_'`, then
`docker compose up -d`.

**The gateway never becomes healthy: `SECURITY__KEYS_DIR must be writable by the
services`.** The images were built before the `keys` volume existed: `docker compose up
-d` keeps the images it already has. Rebuild them; the `keys-init` container then gives
the volume to the services:

```bash
git pull
docker compose up -d --build
```

**`pull access denied for tabularia-backend` (or `tabularia-gateway`), and nothing
starts.** A copy of `infrastructure/docker-compose.yml` from before 2026-11-12 let Compose
look for these images on Docker Hub first, where no image has these names, and some
versions of Docker stop there instead of building them. Update the clone (`git pull`), or
build them yourself:

```bash
docker compose up -d --build
```

Today the file says to build them from the clone at every start (`pull_policy: build`):
with nothing changed it takes a second, and an image left by an earlier try, from an
older clone, is never started in their place.

**A port is already in use.**

```text
Error response from daemon: failed to set up container networking: driver failed programming external connectivity on endpoint dataprep-frontend (…): failed to bind host port 127.0.0.1:3000/tcp: address already in use
```

Another program holds the port (another Tabularia, another dev server). Stop it, then
recreate the container that failed: the container is left running **without** its port,
and a plain `up -d` or `restart` does not bind it again.

```bash
docker compose up -d --force-recreate frontend
```

**The app keeps restarting: `EACCES: permission denied, mkdir '/app/.nuxt'`.** On
Linux, `docker compose ps` shows `frontend  Restarting (1)` and
`docker compose logs frontend` this error. The clone belongs to a user other than id
1000: see the Linux block of [step 2](#2-get-the-code), then
`docker compose up -d --force-recreate frontend`.

**Not enough memory.** A worker that runs out of memory is killed and restarted:
`docker compose ps` shows it `Restarting (137)`, previews or runs never answer, and

```bash
docker inspect -f '{{.State.OOMKilled}}' infrastructure-preview-worker-1
```

prints `true`. Give Docker more memory (Docker Desktop: *Settings → Resources*); the
ceilings of the engine containers are `BACKEND_MEM_LIMIT`, `WORKER_MEM_LIMIT`,
`DOCUMENTS_WORKER_MEM_LIMIT`, `PREVIEW_WORKER_MEM_LIMIT` and `MAINTENANCE_WORKER_MEM_LIMIT` in `.env`.

**The browser says *Unable to connect*.** The app is not there yet: the first
`docker compose up -d` is still building (its output shows the build steps), or the app
is still compiling its pages. Wait for the gateway to be `(healthy)` in
`docker compose ps`; `docker compose logs --tail 5 frontend` ends with
`Nuxt Nitro server built` when the app is ready.

**Sign-in fails: *Incorrect email or password*.** Sign in with the email and password
of the administrator you created (or, if you set them in `.env`, `AUTH__ADMIN_EMAIL` and
`AUTH__ADMIN_PASSWORD`). After repeated failures the sign-in is paused: *Too many sign-in
attempts. Try again in 60 seconds.*

**The gateway does not become `(healthy)`.** `docker compose logs --tail 20 gateway`
names the reason. *Cannot create the administrator* means an `AUTH__ADMIN_PASSWORD` set
in `.env` is `admin`, another well-known password or shorter than 12 characters: choose
another one, or remove the line to create the administrator at the sign-in page, and run
`docker compose up -d` again.

**The `Sample` folder does not appear.**

- The administrator was created a moment ago: `sampledb-init` needs about two minutes
  more (`docker compose logs -f sampledb-init`).
- You are signed in as a user other than an administrator: the folder is shared with
  nobody until an administrator grants it.
<!-- {% endraw %} -->
