# Spec: several external ClickHouse servers (`clickhouse-servers`)

Status: **approved by the owner on 2026-12-23 and built, in the five pieces below.** «Today» is what
was read in the code before it. How to use it: [Other ClickHouse servers](../engine-settings.md#other-clickhouse-servers).

## Objective

With an external ClickHouse the work is done by the server, not by the workers: more workers
do not make a query faster, and a heavy nightly flow and the dashboards people are looking at
compete for the same machine. Today an installation has one external ClickHouse. This gives it
several, each with a name, and lets every flow and model say which one it runs on.

Who uses it: the administrator defines the servers; whoever makes flows and semantic models
picks one from the engine menu that is already there.

Success:

- an installation with one server sees no change: same engine, same menu, same cache, same
  copies, no flow to touch;
- a flow can develop on one server and run in production on another;
- a server that is off stops only what runs on it, and the message says which server it is;
- no server ever drops or reads another one's tables.

### When one server is enough

If the aim is only to keep the nightly runs from slowing the dashboards, two **users** of the
same ClickHouse, each with its own memory limit and priority, do it without a second machine.
The design covers this case with no extra work: a «server» here is a connection, so two of them
may have the same address and different users.

## Today

| Where | What it assumes |
|---|---|
| Settings, `clickhouse_external` | One section: address, user, transport, limits, copies. Set from the environment or from the panel, with the passwords encrypted |
| Engine registry | One entry, `clickhouse`, made when the process starts |
| `flows.engine`, `flows.production_engine`, a model's or a dataset's engine | A text, checked against a fixed list of five names, written out in four packages of the gateway and one module of the engine |
| Step cache | An entry's fingerprint starts from the engine's name and the release |
| Copies on the server (`_mv_…`) | One registry in Valkey, one clean-up, which also drops every `_mv_` table it does not know |
| Clean-up task, «heaviest queries» page, redaction of secrets, dbt export | Each reads the one section |

The clean-up is the dangerous one: two entries pointing at the same database would each see the
other's copies as orphans and drop them. The design has to exclude it by construction.

## Design

### A server has a name that never changes

- The one of today is the **default server** and keeps the id `clickhouse`. It is still
  configured where it is now, environment included.
- Every other one has the id `clickhouse:<name>`, for example `clickhouse:nightly`. The name:
  2 to 24 characters, lower-case letters, digits and `-`, starting with a letter. It is chosen once.
- What people read is the **label** («Nightly loads»), which can be changed at any time.
- At most **8** servers, the default included.

The id goes where `clickhouse` goes today, so flows, runs, models and datasets need no new column.

**One function says what kind of engine an id is.** `family("clickhouse:nightly")` is
`clickhouse`; for every other id it is the id itself. Each comparison with `"clickhouse"` that
is about the *dialect* or about *what the engine can do* goes through it, in the engine and in
the gateway. Comparisons about a *database connection* (an import, an export to a database) stay
as they are: those are other people's ClickHouse servers, not engines.

### Where the servers are kept

In the table `engine_settings`, one row per server, key `clickhouse_server.<name>`, the
connection as JSON in `value_json`. **No migration** for them (revision 0059 only widens the engine of
the assistant's drafts, which had room for 20 characters). They travel to the engine's processes as
the other settings do. Passwords are encrypted by the gateway as soon as they are typed, with
the key and the rules of the default server (`panel-settings.md`, «The external ClickHouse's
connection»): never shown again, never in the audit or the logs.

A server has all the fields of the default one: address, user, AI assistant's user, database,
transport, storage as seen from it, memory and time limits, thresholds and lifetime of the
copies. **Nothing is inherited**: a limit right for one machine is wrong for another. The form of
a new server starts from the values in force on the default one, passwords excluded.

### When a change applies

As for the default server today: saved at once, in force when the processes that use ClickHouse
have been restarted, which the panel does on Kubernetes and asks for on Compose. A process keeps
one connection for its life; changing it half way would write copies on one server and look for
them on another.

A new server is offered in the menus **only once that restart is over**, or a flow could be sent
to a worker that does not know it yet.

### Choosing

- The engine menu lists the servers one by one, by label, with the address in the description
  for administrators only. With a single server the menu is the one of today.
- **Flows:** development engine and production engine may be two servers. A run records the one
  it used, as it records the engine now.
- **Semantic models:** the model's engine names its server. The wide table's copy is made and
  read there: writing and reading are never on two different servers.
- **Dashboards, reports, saved views, data APIs:** a dataset keeps its own engine; without one it
  takes the installation's default, chosen as today.
- **The installation's default** when nobody chose never falls on an additional server by itself:
  only the default server can be picked that way.
- **No automatic choice by load, and no fallback to another server.** A run that moved by itself
  would change cost, speed and the version that computed it without anyone having decided it.

### Permission

The administrator allows or stops each server for everyone, in the page that does it for the
engines. Stopping a server blocks new choices; the flows that already use it go on, as today.

### Step cache

The full id is part of the fingerprint, so two servers never share an entry: their versions may
differ, and so may a result. The default server's fingerprints do not change, so its cache
survives the upgrade.

The cached files are in the common storage: a server with the `s3` transport must reach the
installation's bucket. The connection test already checks it.

### Copies on the server

Each server has its own registry in Valkey, its own cap (32 tables), its own lifetime and its own
clean-up; the scheduled task goes through the servers one at a time, and one that does not answer
does not stop the others.

The tables of an additional server start with `_mvs_<name>_`, which the clean-up of the default
one (`_mv_`) does not match; each clean-up lists only its own prefix. Names contain no `_`, so no
server's prefix is the beginning of another's. Two servers with the same address and database are
therefore safe.

### Removing a server, or pointing it elsewhere

- **Removing** is refused while something uses it, with the list: flows (development or
  production), models, datasets of reports and dashboards, saved views. The count the engine page
  shows today looks at flows only and has to be completed.
- Before the connection goes, its copies are dropped. If the server does not answer, the
  administrator is told that tables starting with `_mvs_<name>_` remain in that database, and can
  remove the server all the same.
- **Pointing it elsewhere** (address or database) empties its registry of copies: on the new
  machine they do not exist. The panel says that the old tables stay where they were.
- The default server cannot be removed while others exist.

### The other places

| Place | Change |
|---|---|
| Connection test | The same, on the server being edited |
| Heaviest queries | A choice of the server; one that is off says so without hiding the others |
| Redaction | The passwords of every server |
| Metrics | The label is the id; with at most 8 servers the number of series is bounded |
| dbt export to ClickHouse | The project is written for **one** server: the flow's production engine if it is a ClickHouse, else the default. A source on another one is refused, with the message there is today |
| Export, import and Git of a flow | The file holds the id. Today an engine the installation does not know is replaced **without saying it**: the development one by the default, the production one by none, so that production runs on the development engine. With servers' names this becomes likely. An unknown `clickhouse:<name>` takes the default ClickHouse server where it is allowed (same dialect), else what happens today, **and the import and the sync say which engine was replaced by which**. Installations that promote flows from one to the other should use the same names |
| Editor's halo, counts, column profiles | They use the fingerprint: nothing else to do |
| Pivot tables from a spreadsheet, the assistant | The model's or the dataset's engine, as above. The assistant uses the AI user **of that server** |

### Network

Each server must be reachable from the engine's pods and from every worker. With the chart's
network policy on, its address goes into `networkPolicy.egressCIDRs` or `egressNamespaces`. The
chart works out the namespace of the default server alone, since it cannot read the panel's
settings: the guide and the form say it, and the connection test finds it out.

## The owner's decisions (2026-12-23)

| # | Question | Decision |
|---|---|---|
| 1 | Where are the additional servers defined? | **In the panel only.** One place, no migration. The environment and the chart go on describing the default server alone; they can be added later without changing the ids |
| 2 | May a server be reserved to some groups? | **No:** allowed or stopped for everyone. It would be about cost, not about secrecy: the data is protected by Tabularia's own permissions in either case |
| 3 | A server for everything people look at (dashboards, reports, views without an engine of their own)? | **No:** each dataset can already say its engine |
| 4 | When? | **After the consolidation**, so that the semantic models are not changed twice |

## Pieces

Each one is committed with its tests and leaves an installation with one server as it was.

1. **The family.** `family()` in the engine and in the gateway, the comparisons moved onto it, one
   list of known engines in the gateway instead of several. No visible change.
2. **The engine with several servers.** Settings per server, registry, fingerprints, copies and
   clean-up per server, redaction.
3. **The gateway.** Saving, encrypting, testing, restarting, the engine policy, what uses a
   server, removal, audit.
4. **The interface.** The panel, the menus, the page of the heaviest queries, in five languages.
5. **The consumers.** Semantic models, dbt, import and Git, the guides.

## Tests

- **One server:** the existing suites pass untouched, and the default server's fingerprints and
  table names are compared with fixed values, so that an upgrade cannot empty the cache unnoticed.
- **Two entries on the same address and database:** each clean-up leaves the other's copies alone.
  This is the test the design exists for.
- **Two servers of different versions:** the same flow on both; no cache entry in common; a run in
  development on one and in production on the other.
- **A server off:** its flows fail naming it; the others' flows, clean-up and pages work.
- **A model** whose wide table is written and read on an additional server, never on the default.
- **Removal** refused with the whole list of what uses it; allowed with the server off.
- **Import and Git sync** of a flow whose server does not exist here: the replacement is the one above and is said.
- **Secrets:** no password of any server in answers, audit, logs or error messages.
- On kind with two ClickHouse containers and small tables, one at a time with the other heavy
  work; the interface in Chrome and Firefox.

## Not doing

- Additional servers from the environment or the chart, servers reserved to groups, one server for all
  the dashboards (decisions 1, 2 and 3).
- Choosing a server by load, or moving to another when one is off.
- Joining, in one flow, data computed on two servers other than through the storage.
- Managing the servers themselves: creating them, scaling them, their users and their limits.
- Several BigQuery projects. The id's shape would allow it; nobody has asked.
