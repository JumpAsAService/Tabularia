# Changelog

All notable changes to Tabularia. The version shown here is the one the gateway
exposes at `/system/info` and in the app's settings menu.

## Unreleased

Development on `main` for the next release. 1.5 is the current line; the long-term support
line stays 1.4.x ([long-term support](docs/lts.md)), which takes fixes only.

## 1.5.11 «Augustus» — 2026-12-30

The number of workers and the memory of each set from the panel, and runs with several joins that no longer run out of
memory on a machine with many cores. No migration; the chart is 2.14.0.

- **A run on DuckDB with more than one join no longer fails for the cores of its machine.** The threads of a join followed
  the cores, and its memory does not grow with them: «Cost to Serve by Channel», in the sample data at the size «robust»,
  ended with «Out of Memory» on 16 threads in a worker of 7.8 GB with two processes, every time. A run now has the
  threads that fit in its memory, whatever the cores: the same flow ends in 13 seconds, on 16, 24 and 32 threads, and
  down to a worker of 5.4 GB. A single large join in a worker of 4 GB takes longer (30 seconds, from 23). Previews are
  as they were.
- **How many workers there are, and the memory of each, are set from the panel.** On Kubernetes, **Administration →
  Workers** changes the number of the run, documents and preview workers, which took an autoscaler before, and the memory
  of each: the workers that run take it within seconds, without a restart (Kubernetes 1.34 or later), and share it among
  their processes. The page adds up what all of them may ask for. Both are kept through a `helm upgrade`, and one click
  gives them back to the chart. In the chart they come with `adminScaling.enabled`, still off by default, which now lets
  the orchestrator list the pods of its namespace and change their resources, and nothing else of them; the ceilings are
  `panelMaxMemory` and `autoscaling.panelMaxReplicas`. With it on, the chart no longer writes `replicas` in those
  Deployments: a number given by hand with `kubectl scale` goes back to the panel's or to `replicaCount`.

## 1.5.10 «Augustus» — 2026-12-29

Runs that end with little memory on DuckDB and on an external ClickHouse, and an option for the flows that need even
less. No migration and no new setting; the chart is 2.13.3.

- **The memory of the external ClickHouse is set from the panel.** **Administration → Settings → ClickHouse** has the
  memory of a query and of all queries together, from the next run and without a restart. They came from the environment
  alone, and the only memory in the panel was chDB's, which changes nothing on the server: a flow kept failing for memory
  whatever was typed there. The form of an additional ClickHouse server now names the two fields too.
- **A query on an external ClickHouse no longer runs out of memory for the cores of its server.** ClickHouse uses a thread
  a core, and each takes memory of its own: with 1.4 GB for a query, the flow that joins the 42 million order rows of the
  sample data to their orders failed at its Output on 24 cores and ran on 8. A query with a limit is now given the threads
  that fit in it, one below about 830 MiB; without a limit nothing changes. On servers before 25.1 a sort also spills to
  disk earlier.
- **ClickHouse's «Out of memory» while it reads a file says what to do.** It has a code of its own, so it came without the
  advice the other memory error has. Both now say that the steps run as one query: the one that took the memory may come
  before the Output that shows the error.
- **A run on DuckDB no longer gets its worker killed for memory.** What it holds while it writes (a block of rows a
  thread) was counted outside its limit: in a worker process of 1 GB a join of 42 million rows with 12 million, a sort and
  «Remove duplicates» on 42 million were killed, and the same join in 3 GB with 16 threads. The blocks now follow the
  memory and the threads, some memory is left out of the limit, and a join has fewer threads where the memory is little:
  all of them end, the join in about 40 seconds in 1 GB and in 16 in 3 GB. With plenty of memory nothing changes.
- **The median of a «Group by» on DuckDB goes to the disk when it does not fit.** With 12 million groups it was killed even
  in 4 GB; it ends in 17 seconds in 1 GB. When the values fit in memory nothing changes.
- **Rows put in order stay in order after «Remove duplicates» on DuckDB.** A limit after the two steps took other rows than
  the first, and an Output was written in no order. Without a sort before it nothing changes.
- **«Remove duplicates» on every column goes to the disk in the runs of an external ClickHouse.** It stopped with an error at a
  quarter of a query's memory.
- **Save memory, an option of each flow.** In the editor's bar, beside the engine; off by default. The runs of that flow
  do one heavy step at a time (joins, duplicates, group by, pivot), keeping its result in a temporary file, and divide in
  pieces the ones the engine cannot write to disk: joins and duplicates on some columns on an external ClickHouse; joins,
  duplicates and group by on Polars. They take longer and need less memory. A run that fails for memory says that the
  option exists. Previews do not change, nor do chDB, BigQuery and an external ClickHouse that is sent the data. See
  [Save memory](docs/capabilities/engines.md#save-memory).
- **chDB is called chDB.** Its box in the settings and its texts said «embedded engines» or «embedded ClickHouse».

## 1.5.9 «Augustus» — 2026-12-29

Security corrections, a faster and more talkative semantic model, and less waiting on the engines. No migration and no
new setting; the chart is 2.13.2. Upgrading is recommended to everyone on 1.5. There is no 1.5.8: its tag exists, its
images were never published.

- **The first rows of a datasource in parts are the first parts' rows on an external ClickHouse.** With parts smaller
  than the rows a preview asks for, the preview could show a later part's rows in their place; a server that computes on
  one thread could write any result in another order, sorted ones included, without losing a row. Seen on ClickHouse
  24.8.
- **The same when the data is pushed to an external ClickHouse that does not read the storage.** The preview of a large
  datasource could begin at a row of the middle.
- **An import from MySQL, MariaDB or Trino no longer fails on a column that starts empty.** A date, a number or a time
  that was NULL in the first 50,000 rows stopped the import at its first value. The column now takes the type the
  database declares; one that is NULL in every row does too, where it used to become text.
- **Less waiting, with the same results.** On an external ClickHouse a run no longer asks the server to read its own
  output again, for the row count, the columns and the copy kept for the next previews. On DuckDB the first rows of a
  datasource in many parts open the parts they are in, not all of them, and the count after «Remove duplicates» on some
  columns reads those columns alone. Rows are handed to a database faster where it takes them one by one.
- **Security: the saved password of a connection stays with its server.** A new host, port or user of a database, SMTP or
  S3 connection needs the password typed again, as SFTP, API, MLflow and Kafka connections already did; so does a weaker
  encryption, for every type. The form says it, the API answers 422. The name of a PostgreSQL database is only a name.
- **Security: a SQL node on Polars reads its own tables only,** and writes none.
- **Security: the tests of a flow read what whoever runs them may read,** as previews and runs do.
- **Security: «Ask as» and «Show chain» on a materialized semantic model are for whoever reads every table of the model,**
  as on a live one and as the guide says.
- **A materialized semantic model answers by the shortest path.** On an external ClickHouse the run keeps a copy of the
  model's aggregates on the server beside the one of its table, and a question reads whichever costs it least; «Show
  chain» says what could answer and what did, once the designer asks the published version, a choice it now has. On
  every engine, each run may choose and write up to 8 aggregates by itself, from what the model was asked in the last 30
  days: on by default when a model becomes materialized, a switch beside the aggregates, off for the models there are.
  Semantic models stay a work in progress, off by default.
- **A hierarchy of a semantic model opens under its value.** In the Question tab a press on a value keeps it where it is,
  with its numbers, and opens under it what it is made of, level after level and as many values at a time as wanted;
  before, the lower level took its place. Every number under it is the engine's answer. `TOTAL` with no names, under an
  open value, is the total of that value, and the table says so.
- **The page of a semantic model answers the hand.** The tables slide to their places with the view behind them; a join
  pulled from a column shows the tables that can take it, takes the row under the pointer and says why another is
  refused; what is chosen in the panel lights the columns it reads and their way to the facts; the diagram tells what a
  check, a publication and a write did; the fields of a question are arranged by hand; «Show chain» draws the tables that
  could answer and the one that was read. With reduced motion everything is there at once.
- **Large pages answer sooner.** A style rule had everything inside an element worked out again at every change of it,
  whatever the finish chosen.
- **Semantic models: corrections.** «Keep mine and save over it» saves what is on screen even when nothing else was
  changed, so that a publication never carries a draft nobody looked at; saving a model no longer writes back a name
  or a description changed meanwhile by somebody else. A question asked of the published version is made with that
  version's names, and an edit of the draft no longer changes it. The copy of a materialized model with aggregates,
  and one imported without its table, can be asked and published. The runs tell the rows written and the reason of a
  failure to whoever sees the folder of the table. The files of a model deleted while it was being written are deleted
  with it. The import window speaks the language of the page. A join dropped on a card that was scrolled ends on the
  column under the pointer, not on another one, and while a question waits the page says whether it is running.
- **The kind of a join is chosen on two circles.** A click on the left, on the shared area or on the right keeps those
  rows or leaves them out, and the kind of join is written under them; semi and cross have a button each. The small
  example with rows that was under the kind of a join, and under the write mode of an output, is gone.

## 1.5.7 «Augustus» — 2026-12-27

How the installation is doing, on a page of its own, and corrections to 1.5.6. No migration; three new settings,
none to be set by hand; the chart is 2.13.0, and an upgrade installs nothing more unless you turn the monitoring on.

- **Administration → Monitoring is a page of Tabularia, on Kubernetes too.** Memory and processor by service, jobs,
  run durations, previews and storage, now and over the last 30 days, for administrators and observers. With the Helm
  chart it is turned on by `monitoring.enabled=true`, which installs a store of one pod and one volume, or by
  `monitoring.queryUrl` with a Prometheus you already run; Docker Compose has it with nothing to set. It is off by
  default in the chart, needs no migration, and memory and processor need metrics-server. Until it is on, the page
  says what to set; before, on Kubernetes, it was an empty frame looking for Grafana on the reader's own computer. See
  [Monitoring](docs/integrations/monitoring.md).
- **The orchestrator publishes Prometheus metrics** of pods, jobs, workers and recent runs, on a port of its own
  (`MONITORING__METRICS_LISTEN`), which the public API never serves.
- **The Assistant's questions are back in the conversation.** In 1.5.6 the card with the choices the Assistant asks
  about was drawn over the list of the datasources, one letter per line, and could not be read. The «Ask» button of
  the semantic models had shrunk to nothing for the same reason: a style of the flow assistant's drawing reached
  both.
- **The list of the datasources beside the Assistant scrolls.** With more datasources than the panel is high, the
  last ones could be reached only by filtering. On a phone the page is no longer wider than the screen.
- **The bars of a report's chart in the order you choose.** Under **Options → Order** of a chart, **Order by** takes a
  formula: with months written by hand, such as `TEXT(YEAR([date])) & "-" & TEXT(MONTH([date]))`, `LAST([date])` puts
  them in the order of time. Left empty, the order goes by the first series as before. `PREVIOUS` along the axis works
  with it too.
- **Administration → Cluster shows the pods while the metrics are not there.** With a metrics-server installed and
  not up yet, or whose image could not be downloaded, the page gave an error in the place of the pods. Now only the
  memory and the processor are missing.

## 1.5.6 «Augustus» — 2026-12-27

An interface that answers at once and shows what it is doing: pages remembered, one palette for everything,
deletes that can be taken back, a flow editor and dashboards that move with the hand. No migration and no new
setting; the chart is 2.12.1, and only its images change. **With an external ClickHouse server, upgrade**: up to
1.5.5 a table of yours whose name begins with `_mv_`, in Tabularia's database, could be dropped as an old copy.

- **An AI agent can install Tabularia for you.** [A guide written for the agent](docs/deploy/ai-agents.md): what
  to ask, what to run, how to check each step, and to leave alone what is already on the computer. The README and
  the site have the sentence to paste.
- **A table of yours is never dropped from ClickHouse as an old copy.** The sweep of the copies Tabularia keeps on
  an external server went by how a name begins (`_mv_`, `_mvs_<server>_`): a table of the administrator's called
  like that, in the same database, was dropped after half an hour. The whole name must now be one Tabularia makes.
- **After a restart the additional ClickHouse servers are there sooner.** The gateway sent the engine its settings
  every minute: when it came up first, the workers started without them, and stopped to start again. It now tries
  every 5 seconds until the engine answers.
- **«Copy» works on a plain http address too.** A browser gives its clipboard only to a page served over
  https, so on an address of the company's network a share link, an API token or a command was not copied
  and most buttons said nothing. Every copy button now goes through the older way when it has to.
- **Pages come sooner, and a page opened again is there at once.** The top bar stays while the pages change
  under it; what the tab last read of a list, a folder, the Home, the runs calendar, a dashboard or a report is
  shown at the first frame and read again behind (a dashboard says the time of its numbers). Only the language
  in use is downloaded, and scripts and styles travel compressed (gzip, Brotli): the first page weighed 3.4 MB
  without a proxy that compressed it. A skeleton shows only after 120 ms.
- **Ctrl+K (⌘K) searches and acts, from every page.** One palette finds the objects of every folder, the places
  of the app and its commands (new flow, theme, language, engine); Tab on an object offers to run it in
  production, show it in its folder or copy its link. Press **g** and pause, and the bar shows which letter
  leads where. A menu of the bar, once open, passes to the next when the pointer rests on its button.
- **Deleting no longer always asks first.** In Explore and Flows, what nothing uses and has no schedule leaves
  the list at the key or the click, and **Undo** or Ctrl/⌘+Z takes it back for six seconds. Folders,
  connections, datasources, anything scheduled or used by something else, a report or dashboard with a live
  share link, a published semantic model, and a data API or stream consumer past its draft still ask; a
  refused delete puts the row back and says why. Rename, move, star and Run answer the click, and come back
  with the reason if refused; an object can also be dragged onto a folder. The space bar opens a quick look
  into a row of Explore, Flows or Datasources.
- **Runs follow you from page to page.** What you start (a flow, an import, a script, a group, a model) is a
  ring in the bar until it ends, and a notice says how it ended if its page is no longer there. The Runs page
  keeps what is running on top and refreshes by itself; a short run is seen to end as it ends. **Run** on a
  script answers the click and keeps the last rows until the new ones come.
- **Notices can be acted on, and wait while you read them.** A toast may carry a button («Undo», «Open»); its
  time stands still under the pointer, with the keyboard in it or with the tab hidden; an error stays until
  closed. Alt+N (or F8) reaches the newest.
- **Filters and parameters apply by themselves.** In the Viewer the table follows the filters as they are
  written, and **Refresh** takes the place of **Apply**. On dashboards and reports a choice in a list, a yes or
  no and a date apply at once; text and numbers wait for Enter. The button is still needed on share links, on
  a dashboard slower than 3 s or a report slower than 2 s, and in the Viewer on an engine billed by what it
  reads (BigQuery), after an answer slower than 3 s and once you have stopped one.
- **A dashboard shows what changed.** Charts move from the old numbers to the new ones on the same axis, the
  tiles that an update changed are marked with the time, and **E** (or the button in its corner) grows a tile
  to fill the window.
- **The flow editor opens at once, and helps the hand.** A saved flow reopens as it was left. A thread pulled
  from a node shows where it may go (**c** from the keyboard); a step can be dragged into a link, or taken out
  with its neighbours joined (**Shift+Delete**); nodes line up as they are moved; files dropped on the canvas
  become sources; a double click (Enter) goes into a node and Esc comes back. A run is seen on the nodes it
  goes through, and the cached steps of a chain are a strip to walk over the table.
- **Tables do more, and wide ones are light.** A click on a header sorts (**s**) in the Viewer and in the
  results of a datasource, a SQL script or the assistant; **Profile** (**p**) draws each column's shape under
  its name, and in the Viewer dragging it filters; **/** finds a column. Past 40 columns only those in view
  are drawn.
- **The assistant keeps working while you are elsewhere.** A ring in the bar says when the answer is ready or
  waits for you; scrolling up to read is no longer pulled back down.
- **The lineage is a map you travel.** The graph is read once, so centre, direction and depth answer at once;
  a double click recentres, and the map says when it was read. A count of the health line («3 failed») is a
  button that frames those objects and walks through them; on stale data the panel names the flows to run
  again and the sources that changed, and **Show where it comes from** lights the way from the source.
- **A schedule is seen, and moved by hand.** Under the cron expression there is its week, hour by hour, over
  what is planned already: a daily launch is dragged to another time, a day is taken out with a click, and the
  expression rewrites itself. It says how many other launches share the hour, and when the hour is crowded.
- **Several rows of Explore at once.** A row's icon is its box under the pointer (**x** from the keyboard,
  Shift for a range, «Select» in the menu on a phone); a bar offers **Move** and **Delete**, the rows picked
  are dragged onto a folder as a pile, and one **Undo** takes back the whole move.
- **An old version is compared before it is restored.** On a report, **Compare** draws the version with today's
  data under a line that is pulled across the page. In a SQL script, **View** colours the lines that a version
  adds and those it lacks, with arrows from one difference to the next, and so does a proposal of the assistant.
- **The flow assistant works on the canvas.** Each step it tries appears as an outline in the place it will
  have; a refused one goes away, and at the end the outlines become nodes. Stop leaves the flow as it was.
- **The tests of a flow answer on the nodes they check**, with a mark that says how many failed and opens the
  test; it stays until the node, or one before it, changes.
- **Choices show what they do.** The kind of a join and the write mode of an output play a small example on a
  few rows; the kinds of join are now in the five languages. Under the Viewer's filters a bar says how many
  rows they leave.
- **Nothing jumps.** A dashboard grows to the full screen tile by tile, and asking for its PDF no longer moves
  it; a chart that changes kind keeps the old drawing, dimmed, until the new numbers are there; a dialog grows
  with its fields; the guided tour's light travels from step to step. In «Reorder columns» and in a sort the
  real row is taken in hand (arrows and Shift+arrow from the keyboard), and so is a widget of the Home.

## 1.5.5 «Augustus» — 2026-12-24

Reports and exports on workers of their own, several external ClickHouse servers, Polars 2.2 that
spills to disk, and an interface that shows where things go. One small migration (0059); the chart
is 2.12.0. **Upgrading with a compose file or manifests of your own: change the workers' queues
first**, or nothing is executed ([release checklist](docs/deploy/release-checklist.md)). The
consumers' image of a stream is still not published.

- **The semantic models are called a work in progress**, no longer a preview: still switched off
  by default, they may change in ways that are not compatible, so build no production work on them
  yet. Only the words change (Administration → Settings, the page of a model switched off, the
  refusals, the guides); the switch, `SEMANTIC__PREVIEW_ENABLED`, `semantic.previewEnabled` and the
  code `semantic_preview_off` stay as they are.
- **The finishes are four: plain (the default), glass, honeycomb and neo-brutal.** Carbon, titanium, marble,
  slate, aurora, edge light, grain and retro-future are gone; whoever had chosen one is back on plain.
  The reflections' slider and their drift stay. Neo-brutal squares the corners the pages had left round.
- **The interface shows where things go.** A new page's content settles into place; the mark of a chosen tab
  slides to it (the top bar, the editor, Runs, Administration and the other rows of tabs); the Home's widgets
  slide aside while they are arranged; «Tidy the flow» slides the nodes to their places; a node is ticked when
  its work has gone well (an Output's run, a step of a flow group, a step a preview has just put in the cache),
  and so is a «Copy» button; the last menus that popped open grow from their button. A run that has gone well sends a
  wave from the sources to the Output; the flow the assistant writes is built in front of you, step by step; an
  element chosen in the Lineage lights the path it comes from and leads to, while the rest steps back (its edges no
  longer move all the time); a new theme opens in a circle from where you chose it.
  A publication sends its wave too, and two nodes you join light their connection; signing in, the mark goes to its place
  in the bar; in Explore the rows close the gap of one deleted or moved, and a folder comes in from the side it lies on;
  «Expand» of a report's preview grows. A list that is filtered, searched or turned to its next page stays on
  screen until the answer comes, instead of giving way to grey bars: its rows close up, and the next page comes in
  from its side. The cards of a flow group, the Viewer's fields and columns make room for the one you drop; a group
  that runs sends a light from a finished step to the next; a job goes up from the ones waiting to the ones running;
  «Arrange» slides the tables of a semantic model; a column a step adds is tinted for a moment; the test of a
  connection draws its tick. A run that fails marks the step that failed, in red, until you change it or run again;
  the tests of a flow are ticked in order; the rows of a step's form, of the filters and of the rules make room for
  each other; on the cluster's map a pod grows in, closes up, or beats once when it restarts; the choice lists open
  out of their field, a node's panel comes in from the node's side, the bar of the changes to save rises, the
  assistants' words fade in as they arrive, and a refused sign-in shakes its card once. Not from the keyboard, and
  not under reduced motion.
- **The editor of a Bayesian model moves too.** A template is built in front of you; the curve of a prior turns into the
  new one on the new axes, so that a wider prior is seen to widen; a node put in another box slides there and the view
  follows it; a copy comes out of its original; the nodes that keep the model from being saved light up in red, those an
  answer of the assistant has changed in the accent colour; the lines of the Stan program a change has written are tinted
  for a moment.
- **The Home reads itself again every 30 seconds**, all its widgets together (they had intervals of their own, from ten
  seconds to never), and at once when you come back to its tab. What is new shows: a new row and a number that has
  changed are tinted for a moment. The Queue, Flows, the workers, the Git state and the pods of a data API say what has
  changed in the same way; «Save» wears a tick once it has saved, and so does the result of a query or a script; a new
  version and a new run enter their list from the top.
- **A report or an export no longer waits behind a long run.** The workers' queue is split in three: `runs`
  (runs, imports), `documents` (reports, dashboards as PDF, exports, e-mails with documents) and `maintenance`
  (the periodic clean-up), each with its worker; the previews keep theirs. The chart adds `documentsWorker`
  (two pods, as the run workers, with an autoscaler and its place in Administration → Workers) and
  `maintenanceWorker` (one small pod); Compose adds `documents-worker` and `maintenance-worker`. The charts'
  sidecar moves to the documents workers. A periodic job nobody took expires instead of piling up.
  **Upgrade note:** a compose file or manifests of your own must have the run worker listen to
  `-Q runs,celery` and add the two workers, or nothing is executed
  ([release checklist](docs/deploy/release-checklist.md)).
- **Several external ClickHouse servers.** Administration → Settings → **Other ClickHouse servers** adds up to
  seven beside the one there is, each an engine of its own in the menus: the nightly loads on one, what people
  look at on another. A flow may be made on one and run in production on another; semantic models, datasets and
  saved views choose theirs. Each keeps its own copies, limits and passwords, is tested before it is saved, and
  cannot be removed while something uses it. Nothing moves to another server by itself, and with one server nothing
  changes. One small migration, 0059: the assistant's drafts take a server's name
  ([guide](docs/engine-settings.md#other-clickhouse-servers)).
- **Test connection of a ClickHouse server says what to do when the server cannot read the storage**: typically
  a storage of your own network and a ClickHouse in the cloud, which need a storage both can reach or `push`
  ([the ClickHouse connection](docs/engine-settings.md#the-clickhouse-connection)).
- **Polars 2.2: a sort, a join or an aggregation larger than the memory spills to disk** instead of having the
  worker killed. Each process keeps to its share of the memory and of the temporary disk, as DuckDB does, and a
  query that needs more disk says so. DuckDB stays the default engine. Flows on Polars give the same results, with
  these differences: `%` and `//` on negative numbers truncate, as on the other engines (`-5 % 3` is -2, it was 1);
  a decimal divided or multiplied in a calculated column keeps more digits, and `round()` of one rounds a half away
  from zero; a running total has its value on a row
  whose number is empty too; a signed and an unsigned 64-bit integer together are an exact decimal, no longer a
  rounded double; a text with a day alone becomes a datetime at midnight; the random
  sample picks other rows, still the same at every run
  ([engine differences](docs/engines/engine-differences.md)).
- **Importing a flow, or following it from Git, says when its engine is not here** and which one is used instead;
  it used to replace it in silence. A ClickHouse server that is missing gives way to the default ClickHouse.
- The editor's bar stays on one line: «Data ready: select a step to see its rows» is gone, a long message is cut
  short instead of squeezing the buttons, and in a narrow window the flow's name gives way first.
- The time limit of a model's read stops the query on an external ClickHouse and on chDB too, where it
  used to run on to its own end.
- The choices of a parameter that read a semantic model no longer hold up the other requests of the API;
  on chDB the answers of a model asked by several people together are kept, as on the other engines.
- A scheduled send of a semantic model whose rules give someone thousands of long values is no longer
  refused on ClickHouse and chDB («Max query size exceeded»).
- The sample data starts again from the beginning when it had been interrupted while the databases were
  filling: it used to find the orders, take the databases for whole and leave the CRM empty. Its image no
  longer runs as root.
- The flows of the sample data run again: since 1.5.4 only a published flow runs, and the sample ones
  were left as drafts, so on a new installation their views, dashboard and reports were missing. Filling
  the samples again repairs an installation of 1.5.4.
- After a restart of the whole machine, or of a cluster whose Valkey keeps nothing, the engine and the workers
  could come up before the gateway and stay on the environment's ClickHouse server instead of the one set in
  Administration → Settings, without the servers added there. They now start again by themselves, once, when the
  panel's values arrive.
- The files of a semantic model's aggregates are removed from the storage when a refresh replaces them: the
  engine refused to delete them, so they stayed there and the clean-up tried again every minute. Those left by
  1.5.4 go at the first clean-up.
- **The dbt export with the AI options refuses what the plain one refuses.** With descriptions or translations
  written by the AI, the table of a semantic model with row rules was exported with every row in its files, and an
  Output after a statistical model gave the model's input as its result. Both are refused now, in the five
  languages; a model no exported Output reads is left out with a note.

## 1.5.4 «Augustus» — 2026-12-17

Flows with a draft and a published version, tests before publishing, and Git; the semantic models
as a preview, switched off by default; consumers of a stream with their page. Seven migrations
(0052 to 0058); the chart is 2.11.0. Revision 0058 stops the upgrade when two accounts have the
same e-mail but for case: look for them first ([release checklist](docs/deploy/release-checklist.md)).
From now on saving a flow no longer changes what runs: publish it. The consumers' image of a
stream is still not published.

- **Upgrade note, single sign-on and e-mails.** E-mails are now stored in lower case and are unique without
  regard to case (database revision 0058: the upgrade **stops, listing them**, when two accounts differ only by
  case; rename or delete one, then upgrade again). A new account is created from the `email` claim only when the
  identity provider declares it verified (`email_verified`), and an existing account is linked by its e-mail only
  then; a provider that sends no `email_verified` creates no new account (Keycloak: tick «Email verified» on the
  user, or verify the address). People already signed in through SSO keep entering.
  **Microsoft Entra ID** (tokens with `preferred_username`/`upn` and no `email`): set
  `OIDC__EMAIL_FROM_USERNAME=true` (chart `oidc.emailFromUsername`) so that **new** accounts get their address
  from it. See [Single sign-on](docs/sso-keycloak.md#e-mail-of-new-accounts).

- **The semantic models are a preview, switched off by default.** `SEMANTIC__PREVIEW_ENABLED`
  (Helm `semantic.previewEnabled`) or **Administration → Settings → Semantic models (preview)**,
  where the panel's value wins. Off, the navigation to the models is hidden, their pages say it is
  a preview, every `/semantic-models` route answers 404 with the code `semantic_preview_off` (for
  everyone), no model is run (a flow group's cell included) or read (a Pushmail document too), and a
  dashboard or report dataset that asks a model is refused with a clear message. Dashboards and
  reports that use no model do not change. Off, the search, Explore's «Recent», the home page and the
  trash do not list models, the scheduler leaves them (a model that is due runs when the switch is on
  again), and a folder that holds models cannot be moved or deleted until the preview is switched on.
- **Semantic models.** A model says once what the data means: which table holds the facts, which
  describe them (customers, products, the calendar), how they join, which measures exist
  («Revenue», «Margin %», «Distinct customers») and how the attributes nest (Year → Quarter →
  Month). It is an object of a folder, with its versions, found in Explore and in the search;
  **New → Semantic model** makes one (database revision 0057). Guide:
  [Semantic models](docs/capabilities/semantic-models.md).
  - **The designer is a canvas.** Datasources, or tables of a database, are dragged onto it; a join
    is drawn from the facts' column to the dimension's key; one click turns a column into an
    attribute (a date one with its year, quarter, month, day and week) or into a measure. The
    **Question** tab tries the model, measures in Values and attributes in Rows, before it is
    published. A key that repeats in a dimension is a warning, not a block: sums are inflated, and
    **Verify** says which table and how many keys.
  - **A question is answered with the model's authority.** Whoever may view the model asks it
    without reading its tables; it reads with the rights of whoever published the version, checked
    again at every question (the draft, with the asker's own). `POST /api/semantic-models/{id}/query`
    compiles one question to one query on ClickHouse, chDB, BigQuery or DuckDB, with the same
    answer on each; every question is audited. **Row rules** keep each person to the rows a
    permissions datasource allows them, closed by default. Whoever edits the model can **ask as**
    a person or a group to try the rules (audited, and on the published version only for whoever
    reads every table it reads), and the rule's editor says who can write the permissions.
  - **Live or materialized.** A materialized model writes its joined table as a datasource, with
    **Refresh now**, a schedule of its own, or a **Semantic model** cell in a flow group; a
    question reads that table only when it was written from the version now published.
  - **Semi-additive measures.** A stock, a balance or a headcount adds up across products and
    branches but not across time: a measure can name the attributes it is not added along and
    what is taken along each (last, first, smallest, largest, average, sum), in an order that is
    the author's choice.
  - **The lineage draws a model** between the tables it reads and the table it writes, and the
    group that refreshes it; it asks the same permissions as every other object. A run of a model
    is reported to OpenLineage as a SQL script's is. Not yet: other periods (month to date, a
    moving window, the last 12 months) and a fiscal year; XMLA, the data APIs and the assistant
    asking a model in its own terms; an installation that follows a branch applying the models'
    files; and, in the interface, the «Used by» list, the counts in the lists and the «Use in a
    dashboard» and «Use in a report» shortcuts (the routes `GET /semantic-models/{id}/used-by` and
    `GET /semantic-models/{id}/publish-impact` exist already).
  - **A model as a JSON file, and in Git.** **Export as JSON** (the designer, a version, Explore's
    row menu) writes the model with a label for each datasource and folder it names, and **New →
    Import a semantic model…** matches them here in a window before anything is written, as a draft,
    never published; the permissions datasource of a row rule is never matched to a lone namesake.
    With Git on in **Administration → Git**, every publication of a model is a commit of its file in
    the same repository as the flows (`….tabularia-semantic-model.json`). No database change.
    Guide: [Semantic models](docs/capabilities/semantic-models.md#export-import-and-git).
  - **Measures that look outside their cell** (models only; a report refuses them with a sentence):
    `TOTAL`, `PERCENT`, `UNFILTERED`, `RUNNING`, `PREVIOUS`, `PREVIOUSYEAR`, `YTD` and
    `PREVIOUSYEAR(YTD(…))`. They are right for every measure (the total of a distinct count is the
    distinct count of all the rows), never show a row the asker's rules hide, and a question can ask
    for up to six different views. [Measures](docs/capabilities/semantic-models.md#measures);
    [in a report](docs/capabilities/report-functions.md#reports-and-models).
  - **Time functions and the day in the rows.** With the day in the rows, an attribute that is the
    day of the date in another form (a weekday, the label of a period, a column of a calendar joined
    by the date's single column, also when the date is on the facts and the calendar is joined
    through them) is no key of the year before and no partition of the running total; an
    expression that reads columns the date does not decide (the days of a delivery, an `IF` between
    the date and a region) is a partition of the year to date and a key of the year before. Two
    warnings, `ytd_attribute_taken_for_calendar` and `previous_year_period_is_the_attribute`, say
    where the answer may mislead; they change no result.
  - **Attributes and joins.** Hierarchies to drill down (a date gets its own), **Sort by** an
    attribute, the columns of a pivot, one table in several roles, many-to-many through a bridge
    table (up to 4 in a model), joins drawn only by drag, and `COUNT` among a column's quick aggregates.
  - **Aggregates.** A materialized model writes its joined table summed at the grains the author
    chooses (up to 20), and a question reads the smallest that answers it, with the same answer.
  - **A model chooses its engine** (ClickHouse, chDB, BigQuery, DuckDB, or the installation's default),
    and **Stop** halts a long question on the engine's server too, not only on the page.
  - **The table of a model with row rules is protected.** Read directly (Explore, a flow, a SQL
    script, a notebook, the dataset of a report or a dashboard, a copy, a contract, the dbt export),
    it is read only by whoever has `*` on every rule, administrators included. Data APIs, share links,
    notebook apps, Pushmail and the AI services never read it. The tables of earlier runs and of a
    model in the trash stay protected.
  - **Dashboards, reports and Pushmail read a model.** A fifth kind of dataset asks a published
    model as the person who looks (the row rules, audited). A measure that does not add up is never
    added up again («Ask the model at this grain», «Add the total»); a click or a parameter is a
    filter of the model's question, across every tile of the same model; a tile whose rules hide
    every row says so; Excel keeps `SUBTOTAL` only for what adds up. A scheduled send of a model
    with row rules goes only to recipients entitled to at least the scheduler's rows, checked at the
    save and at every run, and a share link of a document that reads a model with row rules is refused.
    `SEMANTIC__DATASET_MAX_ROWS` (1,000,000) and
    `SEMANTIC__DATASET_SECONDS` (120) bound a dataset (chart `semantic.datasetMaxRows`,
    `semantic.datasetSeconds`). A model a dashboard or a report reads cannot be deleted or moved; a
    dataset's fields carry the model's format when a report can write it.
    [Semantic models in dashboards and reports](docs/capabilities/semantic-models.md#in-dashboards-and-reports).
  - **Faster.** A materialized model's wide table is written sorted by the rules' attributes and the
    main date. On an external ClickHouse a MergeTree copy with skipping indexes is made from 200,000
    rows (`CLICKHOUSE_EXTERNAL__MATERIALIZE_MODEL_MIN_ROWS`; it needs `CREATE`, and is best effort),
    and the server's query cache serves an answer again for 30 seconds
    (`CLICKHOUSE_EXTERNAL__QUERY_CACHE_SECONDS`, servers 24.4 and newer). DuckDB reads the footer of a
    parquet file once and can keep files on the pod's disk (`previewWorker.parquetCache.maxBytes`, off).
  - The kind guide has an optional step 16: a semantic model on the sample data, asked, written as a table
    and kept to a second person's rows.

- **Explore shows a folder as cards.** A switch beside the filter turns the list into cards: the
  subfolders in a row on top, then the objects grouped by kind, each with its icon, name and state.
  The details the list gives in its columns appear on hover or focus (or in the card's menu on a
  touch screen). The list stays the default; the choice is kept in the browser, for every folder.

- **A sum of integers beyond 64 bits is an error on every engine.** On ClickHouse, chDB and Polars a
  sum that went past 9.2 × 10^18 wrapped round to the other sign in silence, so a total could
  turn negative; DuckDB already refused it. Every engine now refuses it in a group or a crosstab
  with the same message, naming the column, so the column can be changed to a decimal number
  first. A sum of a `UInt64` column is now an `Int64` on ClickHouse and chDB too, as on DuckDB.
- **What changed for flows, reports and dashboards that use no semantic model.** Apart from the
  points below, what a report or a dashboard over ordinary datasets shows has not changed since
  1.5.3 (a test compares the tiles, the PDF, the Excel sheets and the Pushmail body with the ones
  1.5.3 gave). The changes that do reach people who do not use the models are these, all wanted:
  - A **sum of integers** is made in 128 bits on every engine (see above).
  - The **CSV export** (of a datasource, of a database's query, and the email destination when it sends
    CSV) writes an apostrophe before a text cell that begins with `=`, `+`, `-`, `@`, a tab or a carriage
    return, so Excel does not read it as a formula. Numbers are untouched, and so are texts made only of
    digits and separators (`-5`, `+39 02 1234`, `(1,5)`); so is every other format (Excel, Parquet, JSON).
  - On ClickHouse, `s3()` is given the **structure** of the file (its columns, all `Nullable`) when it is
    known, instead of reading the file's footer at every statement, and consecutive filters are one
    `WHERE`. A preview's label travels in the **query id** (`tab-prev:…`) instead of `log_comment`, so that
    ClickHouse's query cache is not defeated by it.
  - **DuckDB writes its outputs and the step cache in ZSTD**, with row groups of up to 1,000,000 rows
    (`ENGINE__OUTPUT_ROW_GROUP_ROWS`; a wide table's groups are cut to about 10 million cells). Files
    written before stay as they are and are replaced by the next run. The writer holds a row group in
    memory outside DuckDB's own limit, about 20 bytes a cell, so at most some 200 MB.
  - The new ClickHouse defaults for the questions of **semantic models** (a copy of a model's wide table,
    the server's query cache) touch nothing else: a flow, a dataset or a dashboard of another kind reads as before.
  - A report that uses `TOTAL`, `UNFILTERED`, `PREVIOUSYEAR` or `YTD` now says «TOTAL is only available
    in a semantic model» (they are functions of a model's measures), where it said «unknown function».
  - On an external ClickHouse server (23.6 or later) the queries run with `session_timezone = 'UTC'`, as
    DuckDB runs in UTC, and chDB's session is in UTC whatever the zone of the process. On a server started
    in another zone this changes, to what the other engines give: `toYear`, `toMonth` and `toDate` of a
    date-time; a date-time filter written as a text; the cast of a text to a date-time; `today()` and
    `now()` in hand-written SQL and in calculated columns (around midnight, one or two hours in Italy);
    `toString` of a date-time and the distinct values of one.
- **A bug hunt on the engines, the data APIs, the Bayesian models, statistics, models and the dbt
  export.**
  - Engines: a `foreach` can no longer make a source out of its driver's values (a struct cell,
    dict keys, a value split in two placeholders): the sources a body reads are the ones written
    in it. A `sql` node's intermediate result has a row ceiling in a preview; a `FORMAT`
    clause is refused on ClickHouse and chDB with a message of its own (date-format functions are
    not); a `SETTINGS` clause is allowed, as in 1.5.3 (`… LEFT JOIN … SETTINGS join_use_nulls = 1`), except
    `format_schema`, `format_template_resultset`, `format_template_row` and `allow_introspection_functions`,
    which name a file of the server or open its introspection;
    the internal
    copy and delete refuse keys that climb out of their folder; the worker no longer logs the
    operations' values.
  - Data APIs: an error of the pod no longer carries the storage's signed link; XMLA shows only the
    columns the definition publishes; the download of a resource has a deadline and a ceiling; a
    page stops at 16 MiB (`next` says the rest); two renewals of one key at once make one key; a
    key limited to resources forgets one that is removed or points elsewhere (a key left with none
    is revoked); the usage counters saturate instead of failing the report.
  - Bayesian models: a pin written `5.0` is a pin to the checks as to the run; a delete refused by
    flows names only those of readable folders; a node's latest sampling run is found behind any
    number of checks; a version whose program no longer passes today's checks is neither restored,
    copied nor run; the step has a Script's limits of timeout and retry delay, and its input the
    group's row limit.
  - Statistics: McNemar applies the continuity correction only when b ≠ c (b = c = 15 gave
    p = 0.855, now 1); Fisher r×c no longer builds lists as long as the table's total; a perfect or
    near-perfect correlation draws its curve; notes where Spearman's t and Jarque–Bera are rough.
  - Models and Predict: a Script's limits of timeout and retry delay, checked when the flow is
    saved; the engine stops the input one row past the group's limit; MLflow model files over
    4 MiB are refused instead of cut; more than 5,000 versions of a registered model is an error
    rather than a wrong «latest».
  - dbt export: a `compute` expression, a `sql` node or a contract's expression rule is written
    into the project only if it is one expression (or one SELECT) with no forbidden function, as
    the engine runs it; the AI's texts describe the published version; Jinja openings are cut in
    every form; every Output left out is noted.

- **Consumers of a stream have their page.** A folder's **New → Stream consumer** makes one in a
  form: the Kafka connection and the topic, a sample of its messages read to propose the columns,
  corrected in a table, the batch and where to start. Its page shows what its pod is doing, the
  lag of every partition, the last batch, where it has read up to, and starts and stops it. The
  Runs page lists, beside the runs, the consumers' starts, stops, failures and recoveries
  (database revision 0056, `stream_events`: a failure is written when the consumer turns from
  well to failing, not at every report; kept 90 days, and in the trash with the consumer). The
  lineage draws a consumer between its connection and its datasources. Guide:
  [Consumers of a stream](docs/capabilities/streams.md).
  - **A message that does not fit no longer stops the consumer.** It is set aside, whole, with
    where it was and why, in a second datasource made with the consumer (`<name> – rejected`; a
    consumer made before gets it at its next start), in the same commit as the batch: nothing
    lost, nothing twice ([spec](docs/specs/stream-rejects.md)). Revision 0056 adds
    `stream_consumers.rejects_datasource_id` and `stream_status.rejected`.
  - **A consumer merges its own small files.** A batch a minute reached the ceiling of a
    datasource's parts (64) in an hour, and the consumer stopped there. Now its newest small
    files (under 128 MB) are merged into one in the background when they are 12, both numbers in
    its form; batches never wait for it but for the swap of the list. At the ceiling all the same
    the consumer waits for a merge instead of stopping (`409 full`). The engine's `append-part`
    answers the ceiling with 409, no longer 422 ([spec](docs/specs/stream-compaction.md)).
  - The consumers' image, `tabularia-stream`, is **not published** on Docker Hub yet: build it from
    `gateway-go/stream/Dockerfile` and set it in the chart (`image.stream`, with `streams.enabled: true`).

- **The API reference covers every route.** `/api/docs` and `/openapi.json` now describe the
  152 operations the Go gateway serves on its own (publication, flow tests, a flow's JSON file,
  Git, sharing, data APIs, streams, the trash, models), and the routes whose behaviour changed
  (Run now runs the published version, `draft=1`). Their schemas are drawn from the code; tests
  check every recorded answer against the reference, every route's authentication, and that the
  older part stays as it was. A body sent to a route without an account is limited to 8 MB, and a
  model build's body over 64 KiB is refused instead of answered with an empty 200.

- **Flows in Git, ready for production.** A Git server with a company certificate is trusted
  through the chart's `git.caCert`; the folder an installation writes names it
  (`.tabularia-writer`), so that another installation does not overwrite its files (a copy of the
  database started with the same key is not told apart: switch Git off on it, or give it its own
  `git.writerId`); a commit the server refuses for good can be skipped from the panel; the branch is cloned
  to a temporary folder instead of memory. The editor's Run of a flow with scripts, containers or
  models runs its draft; the assistant runs and schedules only published flows (a flow its plan
  creates is published by the confirmed plan); a flow's test rows leave the storage with the test.
  - A branch that does not exist yet is made by the first commit from the repository's default
    branch (a merge request `dev` into `main` can be opened); only an empty repository starts a
    new history. A following installation reports a missing branch as an error.
  - A push the server refuses as a whole is retried commit by commit, so the error stays on the
    right commit, the one «Skip» skips. After a skip, «Write every published flow now» realigns the
    folder. A protected branch refuses every commit: skipping does not help.
  - The clone is shallow and on disk, in a temporary folder; a branch that moved is recognised and
    the commits redone on its tip (up to 3 times); folders left by a killed process are removed.
  - Renaming or moving a published flow, or a folder holding published flows, queues the move of
    the file at once.
  - The folder's marker holds the installation's id (`git.writerId`, else a print of the first
    encryption key; with a rotated key any configured key's print is accepted).
  - The exported file carries `exported_from.installation`. An import matches by id only a file
    from the same installation; following, a file's identity is (installation, flow id), so a
    rebuilt development keeps the flows' schedules and history.
  - `git.committerName` and `git.committerEmail` set the committer (default
    «Tabularia <tabularia@localhost>»); the author stays whoever published.
  - `http://` is refused for a saved URL too when `git.allowHttp` is switched off later.
  - Changing the repository, branch or folder, or switching writing on, clears the shown error and
    commit, drops the waiting commits and writes every published flow, after a confirmation that
    says how many are dropped; a new token retries the queue at once. Written entries stay 90 days.
  - The repository holds the published flows of all folders, personal ones too, with the folders'
    names in the paths: folder permissions do not apply there.
  - Following: the clock is the database's; an unreadable tip is retried after a growing wait up
    to 30 minutes (sooner on the webhook, «Sync now» or a change of the map, at most once a
    minute); one file's error,
    even an unexpected one, stays on that file; a reference to a flow another file of the same
    commit is about to create waits for it; changing a map entry applies again the files that name
    it; a file applied at once by another replica is applied again next round.
  - The webhook accepts `X-Hub-Signature-256`, `X-Hub-Signature`, `X-Gitea-Signature` or
    `X-Gitlab-Token`, a body up to 25 MB, and answers 401 to an unsigned request even when no
    branch is followed.
    A burst of calls is one reading of the branch (none sooner than 10 seconds after the last),
    and at most 4 calls are checked at once: the others get 429 with `Retry-After`.
  - Documented how to recover a file removed by mistake (restore from the trash, then revert) and
    that an emergency fix on `main` must also be made in development.
  - A test's rows keep the types of nested columns (lists, arrays, structs): they were written
    as their text, so a step that reads a list met a text in a test.
  - Draft and published: the clean-up of old versions never deletes a published one; Run from the
    editor runs the draft for whoever may edit, and for someone who may only run it only when the
    draft equals the published version; a scheduled run waits for an editor trial in progress;
    saving a schedule or renaming writes only those fields; a flow that came from Git while it
    was saved refuses the save (409); publishing a flow never published checks the rights on all
    its script and container nodes and pinned models; the dbt export with the AI uses the
    published version. The assistant neither opens nor saves a flow from Git.
  - Tests: the unique rule fails when one of its columns is gone; test rows already written are
    removed from the storage when creating or changing a test fails halfway.
  - The kind guide has an optional step 15: a Git server in the cluster (Gitea), development
    writing a branch, a merge request, and production following `main` with a web hook.
- **An installation can follow a branch of the Git repository.** In **Administration → Git**,
  an installation (production) chooses «Follow a branch» instead of writing to one: the flows
  whose files are on that branch (`main`, say, where another installation's publications are
  merged after review) are published there by themselves, within a minute or at once when the
  Git server calls the webhook; a file that leaves the branch sends its flow to the trash. Those
  flows are read-only: they change only with a commit, so promotion is a merge request. A file
  that names a connection or a datasource the installation does not have waits, and the panel
  lets an administrator say what stands for it; flows already there of the same name are adopted.
  Off until configured (migration 0055). ([flows in Git](docs/integrations/git.md#following-a-branch))
- **Flows can be written to a Git repository.** An administrator connects the installation to a
  Git repository (any server over HTTPS, with a token) in **Administration → Git**; from then on
  every publication of a flow becomes a commit of its file (the export file of the published
  version: no secret), with the publication's message and its author. Moving a flow to the trash
  removes its file, a rename moves it at the next publication, and «Write every published flow
  now» makes the folder hold exactly the published flows. A publication never waits for Git: its
  commit is queued with it and written by the orchestrator, retried when the server does not
  answer. Off until configured (migration 0054). ([flows in Git](docs/integrations/git.md))
- **A flow can carry tests, run before every publication.** A test holds a few rows standing in
  for the flow's sources (taken from them) and what one node's result must be on them: a number
  of rows, a column never empty, columns unique, accepted values, a range, or the exact expected
  result. The editor's Tests panel runs them on the draft in seconds; a publication runs them
  all first, and a failure refuses it, unless an administrator publishes all the same with a
  reason kept on the version and in the audit (migration 0053).
  ([tests of a flow](docs/capabilities/flows.md#tests-of-a-flow))
- **A flow has a draft and a published version.** Saving a flow no longer changes what runs:
  **Publish**, in the editor, makes the draft the version its schedule, the flow groups, Run now
  and the flows that run it use, with a message and its author recorded on the version. The
  editor's Run and previews run the draft. The editor, the flows' list and Explore say whether a
  flow's draft has changes not published, or was never published; a flow never published is
  not scheduled nor run from the list. Whoever may edit a flow may publish it. At the upgrade
  every flow's current definition becomes its published version (migration 0052), so nothing
  changes in what runs. ([draft and published version](docs/capabilities/flows.md#draft-and-published-version))

- **A flow can be exported as a JSON file and imported.** In **Flows** (Export → Flow (JSON)) and
  in a flow's row menu in **Explore**, a flow downloads as `<name>.tabularia-flow.json`: its
  settings and every object it uses named by kind, name and folder, with no secret, no schedule
  and no uploaded data. **Import a flow…**, in a folder's New menu, matches each of those objects
  in this installation (the same one, else the same name in the same folder, else the only one
  of that name) and shows the matching before anything is written: a missing object is matched
  by hand or left to fix, and the node then says what it misses in the editor. A flow of the
  same name can be replaced by a new version or kept beside a new flow. The file is the first
  piece of keeping flows in Git. ([flows](docs/capabilities/flows.md#export-and-import-a-flow))

## 1.5.3 «Augustus» — 2026-12-07

Datasources that refresh only their new rows, delete and insert by key, the trash and Kafka
connections. Four migrations (0048 to 0051), all additive; the chart is 2.10.0. Let every part
of Tabularia reach 1.5.3 before using the new write modes. The consumers of a stream are not
usable yet: their switch (`streams.enabled`) stays off and their image is not published.

- **Delete and insert by key, on a database table.** An Output that writes into a table has a
  third write mode beside *Append* and *Replace*: **Delete and insert (by key)**. You choose the
  key's columns (one to twenty, not floating-point); every row of the table whose key is among
  the new rows' keys is deleted, then every new row is inserted. A key that comes back takes the
  place of its old rows, a new key is added, the others are left as they are, and running the
  flow twice leaves the same rows. A NULL in a key matches a NULL; keys that come on more than
  one new row are all kept, and the run says how many there were. On PostgreSQL, MySQL, MariaDB,
  SQL Server and Oracle the delete and the inserts are one transaction; on ClickHouse, which has
  none, and on Trino, whose Iceberg and Delta Lake connectors write only in autocommit, the rows
  are staged first and a failure between the delete and the insert says that running the flow
  again puts the table right (a MergeTree table is needed on ClickHouse). Tried live on
  PostgreSQL 16, MySQL 8.4, MariaDB 11.4, SQL Server 2022, Oracle 23, ClickHouse 24.8 and Trino 476
  with Iceberg. The dbt export makes such an Output an incremental model with `delete+insert` on
  its key. ([write modes](docs/capabilities/write-modes.md))
- **Fixed: an Output could not write into a Trino table of Iceberg or Delta Lake.** Every write,
  append and replace too, failed with «Catalog only supports writes using autocommit»: the rows
  were written inside an explicit transaction, which these connectors refuse. Trino now writes
  in autocommit through a staging table, so a failed load leaves the table as it was.
- **Upgrading: let every part reach this version before using the new write modes.** While a
  gateway, an engine or a worker of the previous version still runs, a run that appends to a
  datasource or deletes and inserts into one is refused, or fails with a sentence, and changes
  nothing; it never falls back to a whole rewrite. Run it again once the upgrade is done.
- **A datasource read from a database can be refreshed by replacement by key.** Beside *Whole*
  and *Incremental*, a third refresh mode: **Incremental with replacement by key**. A refresh
  reads the rows past the cursor, as the incremental mode does, takes out of the datasource every
  row whose key (one to twenty of its columns) is among the new rows' keys, then adds the new
  rows. So the cursor can be a modification time: a row changed at the source comes back and
  takes the place of its old version instead of entering twice. Only the files of the
  datasource that hold such a key are written again (with DuckDB, on disk); the others are not
  touched. NULL equals NULL in a key; the run says the rows added, the rows taken out and the
  keys that came on more than one row. Sync and compaction work as for the incremental mode.
  A schema migration (0051) adds the key's column and three columns of the runs used by the
  Output's modes; it changes no row.
  ([incremental datasources](docs/capabilities/incremental-datasources.md#replacement-by-key))
- **An Output that publishes a datasource has the database's three write modes.** Beside
  *Replace* (the whole datasource, as always), **Append** adds the flow's output as one more file
  of the datasource, and **Delete and insert (by key)** first takes out the rows whose key is
  among the output's keys. With these two, *Overwrite* is ticked and locked: they always write
  into the same datasource. The first run creates it; from then on only the files that hold a
  key that arrives are written again, and the datasource moves onto the new version only if it
  is still the one the run read. **Compact after the run**, off by default, writes the
  datasource into one file again at the end of the run. The dbt export follows the mode.
  ([write modes](docs/capabilities/write-modes.md#tabularia-datasources))

- **What was loading arrives instead of popping in.** When a page's or a widget's skeleton
  gives way to its content, a list comes in as a list: its first rows one after another (the
  Home's widgets and their rows, the flows, the datasources, the runs, the connections, the
  reports, Explore), whole in under half a second whatever its length, and every row answers
  the pointer from its first frame. What is not a list (an empty page's line, an editor) comes
  in with one short fade. It happens when a skeleton gives way to the content, and only then: a
  sort, a refresh in the background and the data grid move nothing; a search or a filter that
  loads its list again shows its skeleton, and the rows arrive as the first time. With reduced
  motion asked of the system it is one short fade, with no order.
- **A finish's reflections can drift.** A new switch under the sheen in the settings menu, off by
  default: the reflection the finish lays on the page wanders very slowly (a round in two
  minutes), so the page is never quite still and nobody sees it move. For every finish that has
  a reflection on the page (not slate, not brutal); only the page's ground moves, never a bar or
  a box. It is not offered with reduced motion or more contrast asked of the system.
- **A datasource's and a flow's detail open over a moment**, like every other expander of the
  app: these two rows still opened and closed at once.
- **Kafka connections.** A new kind of connection names the brokers of a Kafka cluster and how
  to reach them: TLS (verified, with your own authority if needed), SASL with PLAIN or SCRAM,
  or in clear. **Test connection** says how many brokers and topics answer, or why not (the
  network, TLS, the credentials). Its topics can be listed and a sample of a topic read, with
  the columns its JSON messages propose, without a consumer group and without committing
  anything. It is the first piece of the consumers of a stream; a Kafka connection is never
  offered where a database is chosen. ([Kafka connections](docs/connections/kafka.md))
- **The trash: a deletion can be taken back.** A deleted flow, flow group, datasource,
  connection, saved view, script, SQL script, notebook, report, dashboard, data API, Bayesian
  model or folder is no longer lost at once: for **7 days** (Administration → Settings →
  History kept, or `TRASH__RETENTION_DAYS`, `trash.retentionDays` in the chart; 0 turns it off)
  an administrator can **restore it as it was**, with its id, its versions, its run history, its schedule, its contract, its share
  links, its keys and, for a folder, its permissions. ([the trash](docs/capabilities/trash.md))
  - Nothing changes for whoever deletes, but the dialog's sentence, and nothing for whoever does
    not: a deleted object is in no list, its schedule does not run, its name is free.
  - Administrators see what was deleted from a folder under the folder's list in **Explore**,
    faded, with **Restore** and **Delete now**; **Administration → Trash** lists it all.
    Observers see it without the buttons.
  - A restore that cannot be done says why: the name is taken (it asks for another), the
    folder or something the object needs is itself in the trash («restore it first»).
  - A deleted datasource's file stays in the storage for as long, so deleting a large
    datasource frees its space when its days end or when an administrator deletes it now.
    Meanwhile only an administrator can read the file.
  - A report's or dashboard's share links now leave with it, at once, instead of at the
    scheduler's next round.
  - **A connection that sends a data contract's notices is no longer deleted**: the deletion is
    refused, naming the datasources, as for one that sends a flow's failure notices. Before, it
    was deleted and the contract's notices stopped with no word said.
  - The audit gains `<kind>.restore` and `trash.purge`. Two tables are added to the catalog
    (migration 0050).
- **Incremental datasources: a refresh that reads only the new rows.** A datasource read from a
  database (a table or a query) can be refreshed **incrementally**: chosen on the datasource,
  with a **cursor column** (a sequence, a creation time), a refresh reads from the source only
  the rows past the highest cursor the datasource holds and adds them, as one more file beside
  the others. The whole refresh stays as it is and stays the default; nothing is converted.
  ([incremental datasources](docs/capabilities/incremental-datasources.md))
  - A refresh with nothing new changes nothing and says «0 rows added». Columns that changed at
    the source fail the refresh, naming them, until a sync is run.
  - **Sync** reads the source whole again and brings in the rows modified or deleted there:
    **Sync now** on the datasource, or a **Sync** cell in a flow group.
  - **Compact**, a new cell of flow groups, writes the files of a datasource into one again,
    sorted by the datasource's sort keys, on the worker's disk whatever the table's size, without
    reading the source ([flow groups](docs/capabilities/flow-groups.md#compacting-a-datasource)).
    The most files a datasource may gather is a new setting of Administration → Settings (64).
  - All five engines read such a datasource as one table (in place on the object storage where
    the engine can); its row count and its profile's statistics come from the list of its files
    and their footers.
  - The cursor may be a whole number, a decimal, a date or a timestamp, not text. The condition
    is written for PostgreSQL, MySQL, MariaDB, ClickHouse, SQL Server, Oracle and Trino.
  - Not yet: an Output of a flow that adds to a datasource instead of rewriting it. A datasource
    kept in several files is refused, with one sentence asking for a compaction, by what still
    needs one file (a script's input, a notebook, a data API, a duplication, a dbt seed).
  - Upgrading applies one schema revision (`0048`), additions only.

- **Fixed: a ClickHouse `DateTime64` of 1, 2, 4, 5, 7 or 8 digits was imported at the wrong
  moment.** A datasource read from ClickHouse took a `DateTime64` whose precision is not 3, 6 or
  9 digits as an integer in that many decimals, while the server hands it over as a timestamp
  already: a moment of 2026 landed in the year 7593 (1, 4, 7 digits) or 2532 (2, 5, 8). Columns
  of 0, 3, 6 and 9 digits, and `DateTime`, were right and are unchanged. A datasource imported
  before holds the wrong moments in such a column until its next refresh.

## 1.5.2 «Augustus» — 2026-11-28

The engines do less to give the same answers, and the app gets a guided tour. No migration.
The two new settings are optional and change nothing when left alone; the chart is 2.9.3.
The two gateways' and the data APIs' images are the code of 1.5.1.

- **The DuckDB engine does less to give the same answers, above all on tables read from an
  object storage.** Measured on the sample's large tables (42 million and a billion rows) read
  from a bucket in another network, from workers of four CPUs' share:
  - *A count of a column that has no NULLs does not read the column.* DuckDB is asked to prove
    it from the file's footer (a plan, no data); proved, `count(column)` is the number of rows.
    The billion-row table grouped by type and counted on its 4 GB identifier did not answer in
    the two minutes a preview has; it answers in about fifteen seconds.
  - *A scan of remote files gets more threads.* Up to DuckDB 1.x a thread reading a remote
    Parquet file waits for its own request, so a scan was bound by the requests in flight: 34.5 s
    with 4 threads, 9.5 s with 16. A connection that reads the storage to the end gets four
    times its CPUs' share, as far as its memory allows 125 MB a thread; the first rows of a
    chain that stops early keep the CPUs' share (more threads only fetched row groups to throw
    away). The heavy shapes were run again inside the same memory: none gave up.
  - *Planning a chain asks the storage about each file once.* Every step's planning asked
    again: twenty light steps over two tables made 46 requests and took 5.1 s before a row was
    read; now 2 requests and 0.7 s.
  - *An aggregation is computed once.* Its row count comes with its rows (the Viewer and the
    editor asked it apart, running the aggregation again), in the editor its result is kept in
    the step cache as it is shown, and a step's copy no longer counts the chain before writing
    it. A crosstab runs its chain twice, not three times.
  - *A count is not slower than what it counts.* Under a count's cap DuckDB handed the rows over
    in the file's order: counting a filter over 42 million rows took 7.9 s, and 2.3 s where the
    order cannot change the number, which the engine now tells.
  - *The result of an «Execute SQL» step is written by the sandbox's own DuckDB* where it
    writes exactly what Python wrote (checked kind by kind): 7.7 s against 24.7 s after a join
    of 42 million rows.
  - *A preview nobody waits for stops at once*, as a column profile already did.

  The Viewer's five clicks on the billion-row table: 493 s with three previews timed out, now
  57 s with every one answered. The sample's eleven flows on DuckDB: 599 s, now 249 s.
- **A guided tour of the app, on the sample's own objects.** A person who sees the «Sample»
  folder gets, on their first visit, a walk of about ten minutes through every area: the top
  bar and its keys, the Home, Explore and a folder, a connection and a datasource, the flow
  editor (canvas, palette, preview, a step's settings, run, output), the flows' activity, the
  Viewer, a report, a dashboard, Lineage, Runs, the Queue and Administration. Each step opens
  the real object of the sample and points at the part it talks about; a person gets only the
  steps of the areas their account has. It is not modal: the app stays usable under it, a
  menu or a dialog that opens hides it, and going elsewhere ends it. What was seen is kept
  in the browser, per person; Esc leaves and the settings menu offers to resume, and «Skip
  tour» means never again. Without the sample folder there is no tour and no menu entry, and
  the question costs one light request in a browser session. In the five languages; not on
  screens narrower than 900 pixels.
- **In the flow editor, a link that leaves a cached step shows data passing.** A step whose
  result is in the step cache already had a halo; the links leaving it are now drawn as small
  dots in the cache's colour, which travel towards the next step for about six seconds when
  the editor opens, when a step's result lands in the cache and when the engine has finished
  working along the link, and then stand still. The fast dashes of a link the engine is
  working along win over them, a selected or hovered link is drawn plain, and under reduced
  motion the dots do not travel. They do not travel without end on purpose: measured, a link
  animated forever kept a processor core busy with the editor at rest.
- **The external ClickHouse engine can be given a memory limit, and spills to disk before it.**
  `CLICKHOUSE_EXTERNAL__MAX_MEMORY_USAGE` (one query) and `CLICKHOUSE_EXTERNAL__MAX_MEMORY_USAGE_FOR_USER`
  (all of Tabularia's queries at one time), `externalServices.clickhouse.maxMemoryUsage` and
  `maxMemoryUsageForUser` in the chart; 0, the default, changes nothing. A managed service often has
  no limit per query: a join with a large right side or a group by with many keys then grows until
  the server runs out of memory for all its users. With a limit, every query carries it together
  with the thresholds that make the server spill a group by, a sort and a join to disk before
  reaching it, in proportion to the limit; a `DISTINCT` over too many rows fails by name. Measured
  on ClickHouse 25.3: the server's own ratio defaults never spilled under a query's limit, and of
  the join algorithms only `grace_hash` spills for every kind of join.
- **The loop runs on the external ClickHouse** (s3 transport). A flow on that engine with a
  «for each» step was refused. Each iteration is now a statement of its own, written by the
  server as one Parquet object under a prefix of the chain's, and the result is read from all of
  them together by column name: a column only some iterations have is NULL in the others, as
  on Polars and DuckDB. One statement with every iteration in it would have run them all at
  once on the server, in one query's memory. The objects are removed when the chain is done,
  and the cache's periodic sweep removes by age what a worker that died left behind.
- A query the external ClickHouse stops for its memory limit says what to do about it, and a
  removal of duplicates over more rows than fit says that it is the duplicates.
- **A preview nobody waits for any more stops on the external ClickHouse too.** A preview given
  up on at its timeout went on running on the server: the worker's process was ended before it
  could stop its query, and `KILL QUERY` needs a grant on `system.processes` that a managed
  service does not give by default, so a superseded preview was not stopped either. Measured: a
  preview abandoned at 120 seconds worked for 334, holding 4.7 GB. Now the timeout interrupts the
  task from inside as a newer request does; the statement that was running is stopped under its
  own id, which needs no grant; and the server is told to end an interactive query by itself a
  few seconds after the API's timeout. A superseded preview of a billion rows is cancelled on the
  server within the second.
- **A crosstab reads what is upstream once, on the external ClickHouse.** The pivot counted the
  combinations of its column fields, listed them, and then filled the table: three executions of
  everything before it. On ClickHouse and chDB the count and the list are now one bounded pass.
  On the external ClickHouse reading from the bucket there is one pass in all: the cells (one per
  combination of row and column fields) are aggregated once and kept as a small object of the
  step cache, the columns are found in them and the table is spread from them. Asked again (the
  count after the preview, a sort on the result, the next Apply, the flow's next run on the same
  data) it is read from the kept cells. On a billion rows with 1,000 row values: 103 seconds, now
  43, and 1.4 when asked again; with 500,000 row values 130 seconds, now 100, and 1.6 again. The
  result is the same, checked row by row against the previous method on both.
- **In the editor, an aggregation over files in the bucket is computed once.** On the external
  ClickHouse a node's preview ran the aggregation, a task afterwards ran it twice more to keep a
  copy (once to count it, once to write it), and the node after it ran it again while that copy
  was not there. A copy is now made in one execution, and an aggregation is kept before its rows
  are read, so the nodes after it start from the copy. On a billion rows: the group by 60 seconds
  once, the sort and the filter after it about a second each.
- **An aggregated preview on the external ClickHouse brings its row count.** A grouped table or a
  crosstab cut at its first rows was counted by running the whole aggregation a second time. The
  rows and their total now come from one statement, and the count asked next is remembered. On a
  billion rows in the Viewer: a table grouped by a text column from 61 to 39 seconds, a crosstab
  from 134 to 83.

## 1.5.1 «Augustus» — 2026-11-26

The interface, the assistants, and a first version of pivot tables over the data APIs. No
migration. The new settings are optional and keep today's behaviour when left alone; the
chart is 2.9.1.

- **A data API may answer pivot tables (XMLA), off by default.** A spreadsheet connects to a
  data API as to an analysis server and builds pivot tables on its resources: each resource is
  a cube, generated from its columns (numbers are measures with their aggregations, the other
  columns are dimensions, dates have a year, quarter, month and day hierarchy). The pods answer
  with DuckDB on the copy they already hold; the key of the data API is the password. It is
  enabled for the installation (`DATA_API__XMLA_ENABLED`, `dataApi.xmla.enabled` in the chart)
  and then on each data API, with caps on cells, tuples and members
  ([data APIs](docs/data-apis.md#pivot-tables-xmla), [the spec](docs/specs/xmla.md)). **It has
  been tested against the protocol as written, with recorded conversations, and not yet with a
  spreadsheet program**: treat it as a preview, and expect statements a real spreadsheet writes
  to be refused; the pod can keep those for a day to report them
  (`DATA_API__XMLA_KEEP_REFUSED`).
- Every kind of connection has a generic icon and a colour of its own, wherever a connection or
  its kind is listed or chosen. No brand's logo is used.
- One look across the pages: every page's title has the same size and place, with its description
  under it (Performance, Cluster, Scripting and the Bayesian models had a larger one, with the
  description or the refresh button out of place); the tables of Performance and of the cluster's
  events sit in a box instead of on the page; the tables inside a box no longer come out darker
  than the box when a finish is on; the first column of Performance's table is a column again.
- The corners of containers, controls and small things are three tokens, so the neo-brutal finish
  squares all of them, and its hard shadow stays off the buttons that are only text.
- Explore shows a folder's content on one rounded sheet, with the kind filter as its heading, and
  the band of recent items above it is the same surface: with a finish on, the list was a square
  slab against the page.
- Every question the app asks before a deletion, a revocation or a discarded draft is now the
  app's own dialog instead of the browser's: the button names the action, a destructive one is
  red with the focus on Cancel, Esc and a click outside cancel. The browser's warning on closing
  a tab remains, and only appears when there are unsaved changes.
- Changing page is no longer a hard cut: the new page's content fades in over 100 ms, starting
  from a visible opacity so nothing flashes. The top bar stays still; nothing is held back or
  mounted twice; nothing animates when a page only changes its filter or folder, when a
  leave-with-unsaved-changes question is answered Cancel, or with reduced motion.
- Expanders open and close over a moment instead of at once, everywhere: the groups of the admin
  settings, the AI agents' instructions, logs and advanced options, the detail of a run, the
  Explore start box, the palette's groups in the flow editor, the sections of the report
  designer, the tokens of a service account and the deliveries of a webhook, and the rest. What
  is below slides instead of jumping, a click half-way turns the movement round, the keyboard
  works as before, and nothing moves with reduced motion.
- A turn of an assistant that the person stops, or whose page is closed, is now counted on the
  spending ledger the daily caps read: before, only a turn that ended or failed was, so Stop took
  what a turn had cost off the count.
- Two texts the models read named things that do not exist, and cost them refused calls: the
  chat's instructions a `chart` parameter of the query tool (it is `chart_type`, with `chart_x`
  and `chart_y`), the Bayesian assistant's tool the slots of a node as `coef:0` and `arg:mu`
  (they are `terms[0].coef`, `args.mu`). Installations that rewrote the chat's instructions keep
  their own text.
- The assistants no longer carry a long result whole through a conversation. The chat shows the
  person every row of a query or a preview, and keeps it; the model is given the first rows that
  fit a budget (`AI__MAX_RESULT_CHARS_FOR_MODEL`, 40,000 characters by default, `0` for
  everything) and a note of how many there are, in the turn and in those after it. A wide
  `SELECT *` used to stay in every request that followed and end the turn on its input cap.
- The rule that data are not instructions is now Tabularia's own for the chat and the script
  assistant, as it was for the flow and Bayesian ones: said at every request after the
  administrators' text, so rewriting an assistant's instructions cannot lose it. The script
  assistant gets the files, the inputs' columns and the last error between markers with a tag
  that is new at every request.
- When a model keeps calling one tool wrongly, the turn's error names the step that was refused
  and points at the reasons, instead of «choose another model». The flow editor's assistant may
  be refused four times in a row on one tool before its turn stops (it was two).
- `AI__MAX_RESULT_CHARS_FOR_MODEL` is also in Administration → Settings, with the other limits
  of the assistant.
- The script assistant's proposal shows what applying it would change before it is applied: per
  file, the true difference line by line against the code as it is now (the count compared two
  sets of lines, and missed repeated and moved ones). It warns when a file it touches was edited
  after the proposal was written, since applying replaces those edits. Once applied, «Undo» on
  the card puts every touched file back, the removed ones too, for as long as they were not
  edited since.
- A turn of the chat or of the flow editor's assistant that does not reach its end (a cap, the
  provider, a tool refused too often) is kept as far as it went, and shown as stopped: the next
  message goes on from what it had done, instead of starting again and, in the chat, opening a
  new draft. The same for a turn stopped with Stop in a chat conversation that already exists.
  A turn the model declined, one overtaken by metadata-only mode, and the script and Bayesian
  assistants' turns are counted and not kept, as before.
- A finish can be laid over the theme: carbon, titanium, marble, slate, glass, aurora (soft colour patches, no glass), glow (a thin
  thread of light on the edges), grain (paper or film), honeycomb (a fine hexagonal mesh), brutal
  (neo-brutalism: solid blocks, hard shadows, square corners) or retro (retro-futurism: perspective
  grid, chrome and neon), chosen under the
  theme in the settings menu, with a slider for how strong the reflections are. The theme gives
  the colours and the finish the texture and the sheen, tinted by the theme's own accents, so each
  finish follows the five themes. The material is on bars, the page behind the content, headers,
  side navigations and tab strips, never behind data. Without a finish nothing changes. The
  slider goes up to reflections strong enough to cost some legibility of secondary text: that is
  the person's choice; with the system's high-contrast setting the material is not drawn.

## 1.5.0 «Augustus» — 2026-11-24

Sixth release, named «Augustus» after the first emperor, who found Rome a city of brick and
left it a city of marble. The first release after the long-term support line: a home page
each person arranges, hypothesis tests, statistical models, volatility and risk, pre-trained
forecasts and Bayesian models in the flow editor. Five database migrations (0043 to 0047) and
chart 2.9.0: take the backup first, as [upgrading](docs/deploy/upgrading.md) says.

- **Tabularia opens on a home page each person arranges.** Under a greeting and the day in
  four numbers (runs today, failed, running now, due in 24 hours), a grid of widgets on the
  dashboards' 12 columns. Fifteen of them: Clock, Shortcuts, Favourites (pinned from a row's
  menu in Explore, «Add to home»), Recent, **Flow runs** (the last runs of each flow as bars,
  as tall as they lasted and green, red or blue as they ended), **Runs by day** (succeeded
  and failed, per day), Running now, Failed runs, Next runs, Datasources, Notices, Note, and
  for administrators Queue, Sessions and Backups. **Customise** moves and resizes them by
  dragging or from the keyboard (arrows, Shift+arrows, Enter, Delete), adds and removes
  them, with undo and a reset to the default; every change is saved as it is made. The
  layout is kept on the server per person and the default is the same on Docker Compose and
  on Kubernetes. A widget shows only what its reader may see on the page it mirrors.
  **Explore moves to `/explore`**: the brand at the top left leads home (`g` `h`), old links
  to a folder (`/?folder=7`) are redirected. New routes: `GET`/`PUT /home`,
  `POST /home/reset`, `/home/favourites`, `/home/next-runs`, `/home/flow-runs`; database
  migration 0043. [The home page](docs/capabilities/home.md), [the spec](docs/specs/home.md).
- **Hypothesis tests in the flow editor.** A **Statistics** group in the palette holds 21
  tests, one node each, in six families: means (one-sample, two-sample and paired t tests,
  one-way ANOVA classic or Welch), variances (F test, Levene), proportions and categories
  (one and two proportions, chi-square of independence and goodness of fit, Fisher's exact
  test for 2 × 2 and r × c tables, McNemar and Bowker, Cochran–Mantel–Haenszel, G test), correlation (Pearson, Spearman), ranks (Mann–Whitney, Wilcoxon signed-rank,
  Kruskal–Wallis) and distributions (two-sample Kolmogorov–Smirnov, normality). The
  comparisons between groups come with the test: Tukey's HSD, Games–Howell and a t test per
  pair after an ANOVA, Dunn after Kruskal–Wallis, the cells or the pairs after a chi-square,
  with the Holm, Bonferroni and Šidák corrections. A test outputs a long table of ten columns
  the next nodes read like any other data, with R's significance codes (`***`, `**`, `*`,
  `.`) beside every p-value. A **Report** tab beside Table and Chart draws the pages of the
  test (hypotheses, formula and every number to redo it by hand, groups, comparisons, box
  plots, intervals, histograms and the distribution of the statistic with its rejection
  region), in the five languages, downloadable as **PDF** or **Excel**. A test is computed on
  the rows that reach the node, and says so when they come from a development sample.
  The counting passes run in the engine the flow uses, the last step (p-values, quantiles,
  exact distributions) in one module on the aggregates, so every engine gives the same
  numbers, equal within a relative 1e-9. New operations `stat_<test>` (21); new route
  `POST /tasks/stat-report`; saved reports and dashboards do not change; a flow with a test
  cannot be exported to dbt (`op_not_exportable`). [Statistics](docs/capabilities/statistics.md).
- **Statistical models in the flow editor.** A **Models** group in the palette holds ten models
  and a Predict node, for Kubernetes (the first seven are in this entry and the next one, the
  other three in the entries after them): five in R, namely linear regression (ordinary or weighted least squares,
  classical, robust HC0 to HC3, HAC or clustered errors), logistic regression (maximum
  likelihood or Firth, logit or probit), both with ridge, lasso or elastic-net penalties and
  the penalty chosen by cross-validation; Kaplan–Meier (log-rank and Peto–Peto tests, strata,
  restricted mean); Cox (Efron, Breslow or exact ties, strata, start–stop rows, robust errors);
  and ARIMA from AR to SARIMAX, with the orders given or searched for; then XGBoost and
  CatBoost, in Python (next entry). A model runs as a
  Job, in an image built per group from a recipe with pinned packages, and writes the ten-column
  table of the statistics. Its **Report** tab opens on the checks of its assumptions, each with
  its verdict and advice, then the coefficients, the fit and the diagnostic charts, as PDF or
  Excel, in the five languages. **Run** in the node's panel fits it on the development sample
  and marks its numbers «not up to date» when the node or a step before it changes. Before its
  first Run the Table shows the columns it will hand on, without rows, and the steps after it
  that keep, drop, order, rename, cast or filter columns are set up with them (their types are
  declared in the catalogue and checked against what the runners write); the flow assistant
  builds after a model the same way. A flow run
  can log the model to an [MLflow](docs/connections/mlflow.md) server (parameters, metrics, the
  report, the model and a registered version; «Continue without MLflow» lets the step go on
  when the server is down), and **Predict** applies a version Tabularia registered, fixed or the
  latest, after checking its card's hash. An administrator enables each group (regression,
  survival, time series, boosting, customer lifetime) in **Administration → Statistical models**: the build, the self-test
  against values computed outside Tabularia, limits (CPU, memory, longest run, input rows) and
  who may use it. They are off on Docker Compose. New routes `GET /models/groups`,
  `/admin/models…`, `POST /tasks/model-report`; migration 0044; an Output that reads a model
  cannot be exported to dbt (`model_not_exportable`).
  [Statistical models](docs/capabilities/models.md).
- **Boosting models: XGBoost and CatBoost.** A fourth group of statistical models, written in
  Python, with a node each for gradient-boosted trees: a regression, a binary or a multiclass
  outcome. Categorical predictors are native and missing values are kept. A validation part
  (random, stratified, by group, or the last rows in time) sets the trees by early stopping, and
  the report warns that its numbers are slightly optimistic. The report gives the importance of
  each predictor as gain and as SHAP, with the SHAP beeswarm, the learning curves, and by task
  the ROC, calibration, confusion matrix, or observed against predicted. Where the regressions
  have tests, these have diagnostics (against the average, overfitting, trees, class imbalance,
  calibration, stability of the importance, unused predictors, leakage): rules of thumb with
  advice, with no p-value; their thresholds were tuned on clean data so they no longer cry wolf
  (overfitting, calibration and leakage in particular), and when early stopping reads a metric
  other than the loss, the report says if the loss kept falling after the kept tree (advice
  *stop_on_loss*). With balanced class weights, validation and the baseline are weighted as the
  fit. The run stops before the model file passes the group's size limit, and its time budget
  counts from the runner's start, with the SHAP sample sized on the time left. An infinite number
  in a predictor or the outcome is refused with the column's name, by both nodes and by Predict.
  The model is logged to MLflow as the library's own file,
  `xgboost.json` or `catboost.cbm`, with its sha256 in the card, never a pickle, and **Predict**
  checks the fingerprint before applying it. The image is built from wheels in minutes. New
  route `POST /scripts/objects/upload` of the engine; the assistants and the MCP tools know the
  two nodes. [Boosting](docs/capabilities/models.md#boosting-python-xgboost-and-catboost).
- **Parametric survival.** A third node in the **Survival** group, for the time to an event described
  by a distribution: Weibull, exponential, log-normal, log-logistic, generalized gamma or Gompertz,
  or **auto**, which fits all six and keeps the one with the lowest AIC, preferring a simpler
  distribution nested in it when it is within a margin you set (the **AIC margin**, 2 by default),
  with the candidates, their Akaike weights and a chart of each against Kaplan–Meier. The
  predictors come as **time ratios** (Gompertz: hazard ratios only; the Weibull and the exponential
  also as hazard ratios, with Cox's beside) and the node answers how long: the median, quantiles
  and survival at times, with intervals, for the profile in the report and for every row in the
  **rows** output and in **Predict**, also beyond the last time observed. Strata give each value a
  baseline and a shape, weights count rows, a **start time column** gives delayed entry, and **Time
  already survived** turns the answers into the time left (S(a + t)/S(a)). The checks speak only
  from tests with a p-value against the node's significance level (the shape against the
  exponential, the distribution against the generalized gamma, proportional hazards); the agreement
  with Kaplan–Meier, the influential rows, the events per parameter and the extrapolation are
  measures with no verdict. The survival image gains `flexsurv` (51 packages), so the group
  builds again; MLflow records the candidates, the parameters and the distribution chosen.
  [Parametric survival](docs/capabilities/models.md#parametric-survival).
- **Customer lifetime value and BG/BB.** A fifth group of statistical models, **Customer lifetime**,
  for customers who leave without saying so (a shop, a web store, a donor). From one row per
  customer (the repeat purchases, the time of the last one, how long the customer has been known,
  optionally the average spend) the nodes give the purchases to expect over a horizon, the
  probability that the customer is still active, the expected spend (Gamma–Gamma) and the
  discounted value (the CLV, of revenue unless a margin is set). **Customer lifetime value** fits
  Pareto/NBD, BG/NBD and MBG/NBD, chosen by *auto* or compared; **BG/BB** is for purchases at fixed
  occasions. A holdout, if the summary has one, checks the model on purchases it did not see.
  The report has the frequency fit, the P(alive) map, the spend model, the distribution and
  concentration of the CLV and the top customers; the verdicts come from tests against the
  significance level and the rest (the holdout's error, the customers counted, the horizon, the
  estimates at an edge) are measures. The node writes the scores as rows, MLflow records the
  model with the purchase model chosen, and **Predict** scores other customers. The image
  installs the GNU Scientific Library from Ubuntu's repositories (the R base image is Ubuntu) and the Administration card shows its version
  (the recipe's new `system_libraries` field). [Customer lifetime
  value](docs/capabilities/models.md#customer-lifetime-value-r), [how to read a
  verdict](docs/capabilities/models.md#how-a-check-speaks-verdicts-facts-and-measures); the
  assistants and the MCP tools know the three nodes.
- **A/B tests.** A sixth group of the Models palette, **Experiments**, with two nodes that make no
  model. **A/B test** reads one row per unit (or rows already summed) of a randomized experiment, with
  a binary, continuous or ratio metric, and compares each treatment with the control: the difference
  and the relative lift with their intervals (Fieller's, which agrees with the test), Welch's t or z,
  Holm, Benjamini–Hochberg or Bonferroni across the treatments. The first page opens with the
  decision and, when the units are not split as planned (the sample ratio mismatch), with a band that
  says the comparisons may be biased. It also does CUPED with a covariate measured before the
  experiment (fill or exclude the units without one), a cap on a heavy tail, a Bayesian reading
  (probability of beating the control, expected loss: measures, never verdicts), always-valid
  p-values and confidence sequences for results looked at early, the lift detectable at this size and
  secondary metrics corrected among themselves, each with its own direction (higher or lower is
  better; the primary's by default), shown as ↑ or ↓ in the report. **A/B test planning** sizes the next experiment
  from history: the units and days to detect a lift, or the lift the units or the days allow, with
  CUPED too. The report explains the method under each block and in a final page, from templates in
  five languages with the run's numbers; PDF and Excel; a **Variants** output keeps the variant
  column's own type. A flow run is logged to MLflow with no model to register. The sample data have
  the web shop's three experiments (one with a real sample ratio mismatch) and two flows. The
  image installs the same R packages as the other groups plus `arrow`; the assistants and the MCP
  tools know the nodes. [A/B tests](docs/capabilities/models.md#ab-tests-r).
- **Decomposition.** A node of the Models palette's **Time series** group, beside ARIMA, that splits a series into
  a trend, seasonal patterns and a remainder, and makes no model (no model card, no Predict; a flow run is
  logged to MLflow). Four methods: **STL** (loess, optionally robust), the **classical** moving average
  (additive or multiplicative), **MSTL** (several seasons at once, such as 7 and 365 for daily data) and **EMD**
  (the oscillations the data themselves contain, with no fixed period). Its output is the decomposed series, one
  row per instant, with `trend`, one `seasonal_<period>` per period, `remainder` and the seasonally adjusted
  series (or the IMFs and the residue), known in the editor before the run, and the time column keeps its type. The
  report says in words how strong the trend and each season are, which seasons a test supports (Friedman or
  Kruskal–Wallis), and whether the remainder is noise (Ljung–Box, ADF, KPSS): a verdict only from a test with a
  p-value, the strengths as measures; it explains the method under each block and in a last page, in five
  languages, as PDF or Excel. **The node refuses a series with gaps** and says how to build the calendar: a
  calendar Left join and Fill nulls with 0, or an interpolation on request. Up to 200,000 rows. The sample
  data have a flow, **Orders: weekly and yearly seasons**, when the time series group is enabled; the assistants
  and the MCP tools know the node. [Decomposition](docs/capabilities/models.md#decomposition-r).
- **Pre-trained forecasting (Timestral).** A seventh group of the Models palette, **Pre-trained forecasting**, with one node,
  **Forecast (Timestral)**: it forecasts each series from its own past with a model trained in advance by Mistral AI, so
  **nothing is fitted on your data**, and writes the median, the bands (90 % and 80 % by default, any of 21 levels), the
  seasonal naïve forecast it is compared with, and the series' covariates when you have them (past ones, and known ones such as a
  planned promotion or the holidays, whose future rows are the horizon). A holdout keeps the last steps out and measures them: MASE
  and relative MASE against the seasonal naïve forecast, sMAPE, the scaled quantile loss and the coverage of the bands, as
  measures with no verdict; one test, Wilcoxon's signed-rank on the series' differences, is the only verdict, and the report says
  why five series can never reach 0.05. Up to 10,000 series and 1,024 steps; four sizes (5M, 28M, 123M, 209M); a run stops at once,
  with the speed it measured, when it will not fit its timeout. The report and the Excel run in five languages and end with the
  licence; a flow run is logged to MLflow with the weights' tags and the series' metrics, with no model to register and no Predict.
  **The weights are under a licence of their own**: Mistral AI's Modified MIT License, which the panel, the node and the reports
  quote word for word and never explain: the official file is authoritative for its text and its interpretation. **Tabularia does not ship
  the weights**: the group's image downloads them, at pinned revisions and checked by sha256, from Hugging Face (or your
  mirror, `MODELS__WEIGHTS_BASE_URL`) when an administrator enables the group, and **enabling it, building it again or changing its sizes
  asks the administrator to read and accept the licence** (`models.licence_accept` in the audit log): read the official file
  before enabling. The sample data have a flow, **Orders by channel: four weeks ahead**, when the group is
  enabled; the assistants and the MCP tools know the node.
  [Pre-trained forecasting](docs/capabilities/models.md#pre-trained-forecasting-timestral).
- **Volatility (GARCH) and Risk simulation.** Two nodes of the Models palette's **Time series** group, beside ARIMA, from the
  R package `rugarch`. **Volatility (GARCH)** estimates how large each day's movement of a series of prices or returns is
  expected to be: ARCH, GARCH, GJR-GARCH and EGARCH, with normal, Student t or skewed Student t errors, the persistence and
  half-life of a shock, the asymmetry and the tails, a forecast and a 1-day value at risk backtested on the last returns
  kept out (Kupiec and Christoffersen). Its checks (the weighted Ljung–Box tests, ARCH-LM, Nyblom's stability test, the
  sign-bias test) give a verdict only from a p-value against the node's alpha; persistence, half-life, VaR and the
  rest are measures. It makes a model card, so it can be registered and applied with **Predict** to the consecutive days
  after the model's last one (the volatility and the 1-day VaR of each new row, and forecast rows), without refitting.
  **Risk simulation** fits its own ARIMA or GARCH and simulates up to 10 million paths: the value at risk and the
  expected shortfall with Monte Carlo intervals, in money with a position, the probability of passing a level, the maximum
  drawdown and the fan, for the risk of a fall or of a rise. **The paths are never held in memory**: batches are written to
  a Parquet file in the Job's disk and the measures are computed in streaming, so the peak does not depend on the
  number of paths (at 10 million values the simulation grew by under 256 MiB); the same seed gives the same numbers bit for
  bit, whatever the memory. It makes no model (no card, no Predict). The editor's node menu has **Simulate risk from this
  model** on an ARIMA or a GARCH node. Reports and Excel in five languages. New R packages in the time series image (`rugarch`
  and 22 dependencies, the licences each declares in the docs; six declare GPL-2 only), installed in your cluster when
  the group is built. The sample data have a table of the **prices of three raw materials** (`ref.quotazioni_materie_prime`,
  `small` only, from a generator of its own: the other tables are byte for byte what they were) and, with the group
  enabled, three flows: **Durum wheat: volatility**, **Durum wheat: risk of the next month** and **Orders: will next
  month's orders exceed 1,000?**; the assistants and the MCP tools know the nodes.
  [Volatility (GARCH)](docs/capabilities/models.md#volatility-garch-r),
  [Risk simulation](docs/capabilities/models.md#risk-simulation-r), [the spec](docs/specs/garch-risk.md).
- **Bayesian models.** A space of its own, **Scripting → Bayesian models** (`g` `y`), to draw a
  model as a graph (data, parameters with their priors and a chart of each, a likelihood, boxes for
  the groups of a hierarchical model, series and latent states) from ten templates (four GLMs, three
  hierarchical, three time series) or from an empty canvas, with typed expressions for the free
  model, the Stan program written from the drawing and shown read only, a check of every graph,
  versions with restore, and a glossary. A **Bayesian model** node in the **Models** section of the
  flow editor's palette pins a saved version, binds the model's variables to the columns of its
  input, samples it with Stan (CmdStan 2.40.0, in a Job of the administrator-enabled group `bayes`
  with no internet access; the model is compiled in its own Job and kept in a cache an administrator
  can read and empty, each binary checked by its SHA-256 before it runs) and returns the summary, the
  draws or replicated data, with the posterior predictive checks and a prior predictive check as a
  trial. The **Report** tab, in PDF and Excel, gives the sampler's measures and facts (R-hat,
  effective sample sizes, divergences, tree depth, E-BFMI, prior-to-posterior contraction), charts of
  the draws and the predictive checks as charts, each with a sentence that says what it measures and
  no verdict; a coefficient of a linear predictor is also given on the column's own scale. A model
  with correlated group effects runs without the posterior checks and the replicated data (Stan
  reads the draws back at 8 significant digits, which its check on the correlations cannot meet), and
  the panel says so. A run can be recorded in MLflow (parameters, summary metrics, the report and the
  model's card and program, never a draw) and registered; Predict refuses a Bayesian model. An
  assistant in the editor explains the model and proposes changes to its nodes, checked by the
  gateway before they apply. The draws are written to Parquet while the chains sample, never held
  in memory. Database migrations 0046 and 0047. [Bayesian models](docs/capabilities/bayesian-models.md),
  [the licences of CmdStan and what it bundles](docs/licences.md).
- **Every test's and every model's report explains its method in words.** The 21 hypothesis tests and the ten
  models (linear and logistic, also penalized; Kaplan–Meier, Cox, parametric survival; ARIMA; XGBoost and CatBoost;
  customer lifetime value and BG/BB) read their result in one to three sentences in italics under each block, with the
  run's numbers, and end on a page **How this report was computed**: a paragraph for each analysis that ran and, for
  the models, the formulas, which Excel keeps as the sheet «Reading». As in the A/B test and the decomposition, a
  sentence says «rejected» or «significant» only when a p-value is below the node's α, and «the data do not show…;
  they do not prove there is none» when it is not; an R², an AUC, an effect size or a check read by a threshold (a
  VIF, a boosting diagnostic) is said as a number, never as good or bad. The checks a test rejects are named as the
  table names them. ARIMA's box of the four cases of ADF and KPSS marks the case the tests give, read at the ends of
  their tables, and none when a test gives no verdict; its words are the decomposition's. Five languages, from
  templates, no text written at run time. [The spec](docs/specs/report-explanations.md).
- **A boosting chart's note no longer covers the verdict under it.** With `class_weight = balanced` (classes) the
  learning curves' «Overfitting — ✓ ok» and the sentence on the weighted curves were drawn on the same line, as were
  the stop metric's verdict and the note on a binary error rate; the note is now under the verdict.
- **ARIMA keeps the time column's type, and says «not computed» at the ends of its tables.** The forecast's
  `time` (and Predict's) is no longer narrowed from `Int64` to `Int32`: it keeps the input column's exact type. ADF's
  and KPSS's p-values come from tables that stop at both ends, and ARIMA compared the clipped value with `alpha`
  as if it were exact; now the verdict is read from the statistic's side of the table and, past an end, for an
  `alpha` it cannot answer, the check is «not computed». ARIMA stops at 20,000 rows, whatever the group allows.
- **The sample data has customers with a life.** The pasta and bakery company's customers
  are no longer all there from the start and ordering at random: about 30% are in the
  portfolio when the data opens and the others are acquired over the three years, faster each
  year and with a season; each one orders at a rate of its own (a supermarket more often
  than a shop), has an order size of its own, and churns at a hazard that depends on channel,
  macro-area and agent. Nobody writes the churn down: `clienti` has the acquisition date
  (`data_acquisizione`, now meaningful) and a new `stato` computed as a CRM would
  (`attivo`, `inattivo` after six months with no order, `nuovo`), so «inactive» and «lost»
  are not the same thing. The CRM contacts follow the lives too. The tables agree with each
  other: a customer is followed by an agent of its own macro-area, hired by the day it was
  acquired; an order is `in_lavorazione` only in the window's last three weeks; `nuovo` is a
  customer with nothing delivered yet; a contact ends in `ordine` only when an order follows
  within two weeks. Same sizes at every
  `SAMPLES_SCALE`, same seasons and anomalies; a customer table made before this has no
  `stato`: remove the sample volumes to get the new data. See
  [the sample data](infrastructure/sampledb/README.md#the-customers-lives).

## 1.4.7 «Romulus» — 2026-11-18 · long-term support

One fix, for a browser two people use one after the other. Images only: no migration, no
new setting.

- **What the browser kept of one person no longer reaches the next.** Two things outlived
  a sign-out on the same browser. The folder tree kept for the path under a name
  («Sample › Flows») stayed for up to a minute: signing in as someone else within it, a
  path could name a folder that person cannot see. And what was copied in the flow editor
  or in the report designer stayed until something else was copied: the next person could
  paste it. Both now go when the person changes. The gateway was never involved: every
  answer it gives was, and is, only what the signed-in person may read.

Upgrading is replacing the five images (chart 2.8.2); only the interface behaves differently from 1.4.6.
The first preview of each step computes again, once: the step cache carries the release
that computed it. What was copied in an editor is emptied at the sign-out, also for the
same person signing in again.

## 1.4.6 «Romulus» — 2026-11-15 · long-term support

Fixes, found by installing Tabularia from zero with each guide of the site. Images only:
no migration, no new setting.

- **The trial stack starts on every machine.** `docker compose up -d` no longer tries to
  download the `tabularia-*` images before building them (on some Docker versions it stopped
  at «pull access denied»), and the images build from Docker Hub and PyPI alone: `uv` came
  from an image on ghcr.io, and a machine that could not reach it failed the whole build,
  with the sample-data loader looking like the culprit.
- **«Last run from here: 1 hour ago» for a run just made.** The panels of the Script and
  Container nodes and the lineage page received their times without the UTC offset, and the
  browser read them as local time: an hour off in Italy in winter, two in summer. They carry
  the offset now.
- **The first click on «Run» is never lost.** In the Script and Container panels, «Run»
  pressed straight from a field being edited saved the field, redrew the panel under the
  pointer and lost the click. The run now starts at the first click, with what was just typed.
- **What is typed in those panels stays while a run goes.** The «Running… 3 s» of the panel
  redrew it every second and wrote the saved value over the text being typed.
- **The Go gateway's image has PostgreSQL's own libpq 18 under pg_dump 18** (the database
  backups), as intended: it read PostgreSQL's repository before it had the CA certificates,
  and Debian's libpq 15 came in instead.
- Documentation: a security policy ([SECURITY.md](SECURITY.md)); the size of the sample data,
  and that it is chosen before the first start; the minikube guide downloads the tag's zip.

Upgrading is replacing the five images (chart 2.8.1). The first preview of each step
computes again, once: the step cache carries the release that computed it.

## 1.4.5 «Romulus» — 2026-11-12 · long-term support

The interface of the 1.4 line, renewed: the Viewer built on three areas, steps that go into
the chain in the flow editor, the keyboard on every page, switches for every on/off. It is the
one exception the long-term support line makes to «fixes only» ([docs/lts.md](docs/lts.md)):
nothing changes in the engine, in the gateway, in the database or in the configuration since
1.4.4, only the interface's image differs, and upgrading is replacing the images.

- **Every on/off is a switch, and the switch moves.** What turns a setting or a function on
  and off was a checkbox in most places (a contract's «active», automatic backups, the
  privacy notice, share links, a scripting environment or a registry «enabled», a variable's
  «secret», an Output node's «overwrite», the yes/no options of a step, of a report's table
  or chart, of a dashboard tile, of a data API's runtime, the Viewer's «don't repeat row
  dimensions»): 48 of them are now switches, with the two that already were (a webhook's
  Active, a version's Internet access) and the panel's settings, all drawn by one rule that
  hangs on `role="switch"`. A choice in a set (columns, sheets, values, events, groups,
  formats, a consent) stays a checkbox. Nothing changes in what they do: same labels, same
  keys, same saved values; a screen reader now hears «switch, on / off». Pressed, the knob
  gives towards the other side; released, it slides across on a short spring (260 ms, a pixel
  past its place and back) while the track's colour fades. Under reduced motion it changes
  place without the spring.
- **The language menu shows each language's flag beside its name**, at sign-in, in the
  settings menu and where a report or a dashboard chooses its language. The flags are
  drawn in the page (no emoji: they differ, or are two letters, from one system to another).
- **The Viewer's table starts empty, and you build it by dragging fields onto three
  areas**, as a report's matrix: **Rows** down the left, **Columns** across the top,
  **Measures** in the middle. Opening a datasource no longer loads every column: the page
  lists its fields (name, type, description) and says how many rows there are, from the
  metadata, and asks the engine nothing. Fields in Rows alone are the rows as they are,
  with those columns (the engine reads only them); with measures the table is grouped and
  each measure aggregated (sum for a number, count otherwise; average, min, max and
  distinct count on the chip); a field in Columns makes a cross table, with the first
  measure and the pivot's cap of 500 columns said in words; measures alone are one row of
  totals. The engine always aggregates. Chips are dragged within and between the areas and
  removed with ×; a field dropped on **Filters** starts a filter, on the chart it goes to
  the axis or to the value. The **Pivot** box of the side panel is gone: the three areas
  are its face. The chart asks nothing until it has its columns (it used to run a count by
  the first column of every datasource opened). On a datasource of 12 million rows and 80
  columns: 4 requests and about 1.6 s at opening before, none now; a column of rows comes
  in about 0.25 s, a group by on two fields in 0.5 s, a cross table in 0.7 s. All of it
  from the keyboard too (the list under **?**), with announcements for a screen reader,
  and by touch.
- **Saved views keep the three areas.** A view saved before opens as it did (its pivot
  becomes Rows, Columns and the measure; without a pivot, every field in Rows). A filter
  left without its value is ignored instead of matching the empty text, and is not saved.
  **CSV** and **Excel** export the table as built (every field while it is empty).
- **Explore → New → View** starts a saved view from a folder: the Viewer asks for the
  datasource, opens on the empty table and proposes that folder at **Save view**; nothing
  is created before.
- **Adding a step puts it in the chain.** In the flow editor a transformation added to a
  node that already feeds another goes between the two, and what follows slides one step
  on; at the end of a chain it is appended; a node that forks, or Shift, gets one more
  branch. One rule for the right-click ring (mouse and keyboard), **+ Operation** (which
  now opens the ring beside the node instead of always making the first transformation of
  the list) and a drop from the palette, which goes into the edge or after the node it is
  dropped on, and for a value picked in a column's profile (Filter to this value, Exclude,
  Fill nulls), which used to branch aside. The new node never lands on the node clicked,
  and one Undo takes the whole insertion back.
- **A long flow opens readable**: at 60% on its outputs, the rest in the minimap, instead
  of fitted whole at a third of its size. The fit button still shows everything.
- **A step not configured yet shows its input's rows**, with a line saying so, instead of
  an empty table, when the editor already holds them. Nothing more is asked of the engine.
- **The canvas from the keyboard.** The panel and the preview follow a node selected with
  Tab and Enter; Alt+←/→ walk to the step before and after, Alt+↑/↓ between branches;
  Ctrl/⌘+Enter is Run; a bare arrow no longer nudges the selected node (Shift+arrow moves
  it). A keyboard button on the canvas, and «?», list every key of the editor. The zoom,
  fit and lock buttons have a name and a tooltip.
- **The keyboard on every page.** `g` then a letter goes to a section of the top bar
  (`g e` Explore, `g f` Flows, `g d` Datasources, `g r` Runs, …: the letter comes from the
  English name and is the same in every language, and only the sections you see answer);
  `,` and `.` go to the previous and the next sub-tab of the page (the sections of
  Administration, Table and Chart in the editor and the Viewer, the status filter of Runs,
  the kind filter of Explore, a data API's tabs); `/` leads to the page's search box, or to
  the search of the top bar; `?` lists the keys. A keyboard button in the top bar opens the
  same list: the keys of everywhere, of the page on screen and of its table. Nothing acts
  while you type, with a modifier, or with a dialog or a menu open, and a key asks the
  gateway exactly what the click does.
- **Explore from the keyboard, completed**: Home and End (or Ctrl/⌘+↑ and ↓) for the first
  and the last row, Del (⌘+⌫ on a Mac) for the delete dialog, `h` for a flow's run
  history, `n` for **New**, and `r` and `m` beside F2 and Shift+F10.
- **Rows of tabs and filters are one Tab stop**: the arrows move along them (the sections
  of Administration, Table/Chart, Node/Assistant, the filters of Runs, Explore, Audit and
  Lineage, the chart types, the periods), and a screen reader hears tabs and radio groups
  instead of pressed buttons.
- **Every shortcut works on a Mac and on a laptop without function keys**: `m` opens the
  editor's ring of steps beside Shift+F10, Ctrl/⌘+↑ and ↓ reach a column's first and last
  row in the data grid, and on a Mac the lists of keys show ⌘ ⌥ ⇧ ⌫ ↩ and only the keys a
  Mac has.
- **Edges move only where the engine works**: along what leads to the node being
  previewed, and during a run started in the editor. At rest they are still.
- **Runs**: a failed run's detail links to its flow, flow group, datasource or script;
  failures that follow one another for the same reason on the same object are one row
  («×9, last 13:14») that lists its runs. The filter in force is readable on every theme
  (it was 3.2:1 on the dark one), in the Flows calendar too.
- The editor's «Flow loaded» leaves the bar after a few seconds and is no longer a toast as
  well; an installation without the memory reading is asked for it once a browser session,
  not once a page; the announcement banners have a plain 1px border.

## 1.4.4 «Romulus» — 2026-11-11 · long-term support

A patch of the 1.4 line: data-correctness fixes on ClickHouse imports and on the dbt export, a
Polars preview that no longer downloads its whole source, and the new sample company.

**Upgrading.** No migration: replace the images. The first preview after the upgrade recomputes
(the step cache starts again); the new sample comes with new installations, a loaded one stays until reloaded.

- **A release never reads what another release computed.** The step cache knew a result by
  engine, source and chain of steps: after an upgrade that changes what a step gives under the
  same operations (an `Enum` read as its label, here) previews and runs went on starting from
  the copies the release before had made, with its counts and column profiles, for as long as
  somebody kept reading them. The release is now part of every fingerprint, and of the
  dashboards' cached numbers; nothing is deleted, the old copies expire by the cache's TTL.
- **The Polars engine reads previews, counts and column profiles in place on the storage.** A
  preview downloaded its whole source before reading the first rows: 6.4 s for 500 rows of an
  830 MB datasource, now 0.5 s (0.05 s for 3 of its 80 columns), because only the columns and
  row groups the chain needs travel. A run and an export still read their source whole;
  `STORAGE__DIRECT_READ=false` goes back to the download.
- **dbt export, a 4-byte float stays one and an instant keeps its unit.** A Postgres `real` or
  a ClickHouse `Float32` became a double (`0.1` as text was `0.10000000149011612`), and an
  instant read to the millisecond lost its unit: as text it now has three digits of fraction,
  as in Tabularia. On native Postgres an instant made text has its whole fraction when the
  flow's engine writes it so.
- **dbt export, a filter with the calendar's value and a decimal made integer run on
  ClickHouse.** The editor's calendar writes `2024-01-05T10:30`, without seconds, which
  ClickHouse refused, and a `Decimal` cast to an integer overflowed in its range check: both
  failed the model.
- **dbt export, a file over the seed cap is refused by the plan.** A file loaded in the editor
  with more than 50,000 rows is refused naming the file; before, the download failed after the
  plan had offered every target.
- **dbt export, a contract gives Tabularia's verdict on instants and word boundaries.** A
  `range` rule on an instant with an offset, a `Z` or the calendar's value without seconds
  ERRORed on ClickHouse and read the offset otherwise on DuckDB and Postgres; a pattern's `\b`
  was a backspace on Postgres, so the rule passed every value there.
- **dbt export, a model that writes the customer's own table says what dbt does to it**, in its
  header and in the README: dbt rebuilds a *replace* table (types, keys, indexes, grants and
  comments lost; views and foreign keys dropped on Postgres), widens column types on an append,
  and on ClickHouse appends **by position** (a table with its columns in another order gets its
  values swapped). The README also says a MySQL query on ClickHouse compares text by bytes.
- **dbt export with the AI options takes a pivot with rows only or columns only.** A flow that
  exported without AI was refused (`step_invalid`) as soon as the AI options were on.
- **An imported ClickHouse table gives an `Enum` as its label** (it was its code: 'rosso' was
  1) **and a `FixedString` as text** (it was binary, which the CSV export could not write).
- **The sample company changes sector: it now makes pasta and bakery goods.** Same two
  databases, same schemas, tables and sizes at every `SAMPLES_SCALE`, and the same eleven
  flows, reports, dashboard and views; what they hold is new. The catalogue has 24 products in
  94 SKUs and five categories (`Pasta di semola`, `Pasta fresca`, `Biscotti`,
  `Sostitutivi del pane`, `Dolci da ricorrenza`), the channels are `Supermercati`,
  `Ristorazione`, `Ingrosso`, `Negozi` and `Online`, the depots Verona, Torino, Bari, Roma and
  Ancona; the two fulfilment anomalies are still there to find (Bari's cancelled orders grow
  year after year, Torino has a bad spring in 2025). One column changes its name: the
  products' shelf life, in months, is `catalogo.prodotti.conservazione_mesi`. The guides'
  examples and numbers are those of the new data; their screenshots will follow.

## 1.4.3 «Romulus» — 2026-11-10 · long-term support

A patch of the 1.4 line: data-correctness fixes found by a second hunt on the dbt export's
ClickHouse paths and on MySQL sources, run with real dbt against a Kubernetes stack. No new
feature, no change of configuration, no migration: upgrading from 1.4.2 is replacing the images.

- **The ClickHouse engines cast a date outside 1970–2106 to an instant as it is.** A cast to an
  instant read the value as a 32-bit `DateTime`: 1955-03-12 became 1970-01-01 and 2150-06-01
  became 2106-02-07. It is now read on `DateTime64`, as the other engines do; and an integer
  cast to a float is rounded to the nearest float instead of becoming NULL beyond 2^53.
- **dbt export, a federated MySQL or MariaDB source is filtered as Tabularia filters it.**
  DuckDB pushed a filter down into MySQL, where a case-insensitive collation kept «Alfa» and
  «ALFA » for `name = 'alfa'`, and read a `TINYINT(1)` holding 2 as true. The profile of a
  project that reads MySQL turns both off (`mysql_experimental_filter_pushdown`,
  `mysql_tinyint1_as_boolean`), and the folder package's guide says so.
- **dbt export, a Postgres query on the ClickHouse target keeps its numbers.** An integer
  divided by an integer is `intDiv` (Postgres truncates; ClickHouse divided with decimals), a
  `::numeric` without precision is no longer a decimal without decimals, a `::int` rounds as
  Postgres does, and `date_trunc` holds dates before 1970. A query whose types the export cannot
  tell is refused as not translatable, so the AI proposal or the federated target take it,
  instead of a model that changes the numbers.
- **dbt export, -0.0 and 0.0 are one key on ClickHouse** in a group by, a unique and a join (the
  join missed their rows), as in the ClickHouse engine; and a float among texts in an unpivot
  keeps its `.0`.
- **dbt export, the ClickHouse syntax check stays on.** On a stack without chDB it read a valid
  model's answer as «no answer» and turned itself off, so an untranslatable query reached
  `dbt run` instead of the export's refusal and its AI proposal.

## 1.4.2 «Romulus» — 2026-11-10 · long-term support

The first long-term support release: from here on the 1.4 line takes security, data-correctness
and keep-running fixes only, as 1.4.x patches, and the `lts` image tag follows it
([docs/lts.md](docs/lts.md)). It carries everything made since 1.4.1: a preview that never
shows another node's rows, the real row count and a column profile to act on; one data grid
for the editor and the Viewer, with a keyboard; the engines checked against each other on a
real external ClickHouse and a real BigQuery, with what differed fixed; an «Internet access»
switch on every version of a Python or R environment, its storage reached through a small
egress proxy; the AI assistant's limits ten times as wide by default and a provider's chat
models on as soon as it is added; and a security and robustness pass. Read **Upgrading**
below before upgrading: take a backup of the database first.

- **Active sessions, by person.** Administration → Audit showed one card a browser or script,
  hundreds on a busy installation. It is now a table a person (sessions active and open, their
  devices, when last seen), online ones by default with «All» beside, a search over name,
  e-mail, IP and device, the first eight people and the rest on request; a person opens on
  their sessions, the identical ones (same device, address and way in) as one line that
  signs out together, six lines and the rest on request.
- **Every icon of the top bar moves**, by what it holds (Analysis's bars rise, Connections
  plugs in, Administration's shield grows…), the «…» of more actions ripples its three dots,
  and a schedule's calendar-clock ticks: only for a fine pointer and without reduced motion.
- **Internet access, version by version, for scripts and notebooks.** Administration →
  Scripting environments has an **Internet access** switch on every version of a Python or
  R environment. Off, the scripts of that version (Script nodes, their trials, saved
  scripts) and the notebooks on it cannot reach the internet: the chart's new
  NetworkPolicy (`templates/scripts-no-internet.yaml`) lets the pods labelled
  `tabularia.io/internet=off` reach only the cluster's DNS, the storage's namespace and
  what `scripts.noInternet.allowNamespaces` / `allowCIDRs` list (a scripts bucket in a
  cloud goes there), and the notebooks the gateway; the policy of the users' code leaves
  them out. The pickers show *no internet* next to the environment, a run's log starts
  with a line saying so, and the audit records each change (`scripting.version_internet`).
  Every version keeps the internet unless an administrator turns it off; a new version
  starts with the setting of the version in use. Database migration 0042 adds the column
  (`script_environment_versions.internet_access`, true for every existing version).
  `PATCH /admin/scripting/environments/{id}/versions/{version_id}` sets it, administrators
  only. docs/scripting.md, «Internet access».
- **Scripts without internet access reach a storage outside the cluster, through an egress
  proxy.** A scripts bucket on AWS S3, Scaleway, GCS or a MinIO elsewhere no longer needs
  its addresses in `scripts.noInternet.allowCIDRs` (they change, and a NetworkPolicy takes
  no names): the chart runs an egress proxy (`templates/egress-proxy.yaml`,
  `scripts.noInternet.proxy`, on with scripting; the Go gateway's image with
  `APP__ROLE=egress-proxy`, two replicas) that lets through only the hosts of
  `externalServices.storage.endpoint` and of the scripts bucket, with their virtual-hosted
  names, and answers 403 to anything else. It resolves the names itself, never connects to
  a loopback, link-local or metadata address, limits and times out its connections, logs
  each one, and only the pods without internet access reach it. They get `HTTPS_PROXY` /
  `HTTP_PROXY` / `NO_PROXY` (requests, urllib, boto3, s3fs, Polars, R's curl and httr), and
  the bucket's names at the proxy in their `/etc/hosts` for Arrow (pyarrow and R's arrow),
  which ignores those variables: the proxy passes their TLS through by its server name. The
  scripts change in nothing. A bucket that is a Service of the cluster is reached directly,
  as before. The panel says how the bucket is reached, and warns only when `allowCIDRs` is
  still needed (an endpoint given by address, a port the proxy does not pass on, the proxy
  switched off). docs/scripting.md, «Internet access».
- **The privacy notice starts switched off.** A new installation no longer shows the sample
  privacy bar on the sign-in page: the administrator adapts its text and switches it on in
  Administration. An installation that already has a notice keeps its own setting.
- **An honest column profile, on the first 100,000 rows.** The profile's query reads the
  step's first 100,000 rows (a million before), stops after 20 seconds (a minute before) and
  never runs beside the rows or their count: what the parquet statistics know over every row
  (nulls, a number's or a date's range) still wins over the sample. The panel now says first
  which rows its figures are of («First 100,000 of 42,007,616 rows», «All 764 rows»), marks
  «all rows» beside the figures that are exact for the whole table, counts the distinct values
  exactly on every engine («28,510 in the sample», no «≈» any more), shows a text's lengths
  only (no alphabetical range), and says «Unique in the sample, likely a key» for a column of
  (almost) all different values, without asking its most frequent values.
- **A profile to act on.** An opened column shows a number's spread as a 20-bar histogram
  (`POST /tasks/profile` with `histogram`, one query for that column), or a category's five
  most frequent values with their share and a bar; the nulls appear among them, as ∅, only
  when there are some. In the editor each value has **Filter to this value** and **Exclude**,
  which add a Filter step after the node on screen, and ∅ has **Fill nulls…**, which adds a
  Fill nulls step for the column; in the Viewer they add a filter to the view.
- **The null bar reads at a glance.** No line at all under a column without nulls; with
  nulls, the line fills in the null-handling colour (`--op-nulls-ink`, 3:1 at least on the
  header in every theme) and «33% ∅» follows the type when there is room. A grey line only
  keeps the place while the profile is asked, with a shimmer (none under reduced motion).
- **The editor's summary never breaks in a word.** As the bar narrows, «Use a sample» goes
  into a «…» menu, the cache's mark keeps its icon, «12 columns removed» becomes «−12», and
  in a 1024px window the tabs keep their icons and the count its short form; the node's name
  keeps 14 characters, whole in its tooltip, and the buttons' focus rings are no longer cut.
  «Use a sample» is offered for a source of more than a million rows, never for a slow step
  alone.
- **Keyboard and focus.** Ctrl+Home goes to the first cell, and the active cell keeps its ring
  after Ctrl+Home and Ctrl+End; a column's profile takes the focus itself (a second Enter no
  longer copies the name), describes its figures for a screen reader, moves to the column
  beside with ← and →, and closes on a click anywhere outside (every popover of the app does
  now, on a part of the page that takes no focus too). The Table and Chart tabs say which is
  pressed; «0% null» is no longer read for every column; a keyboard icon above the table lists
  the keys.
- **Failures that say why.** A profile or a count that did not come says why (it took more than
  20 seconds, the worker was lost) and offers **Try again** or **Count again**. The Viewer keeps
  «of N» while a new Apply computes, and no longer stretches a table of a few columns.
- **A profile never restarts a worker.** The preview workers' restarts were the kernel
  stopping a whole worker at its 4 GiB while a profile ran Polars on a join of 42 million rows
  with 12 million at full width (Polars' hash join needs more than that there, for a 100-row
  preview too). A profile now watches its process's memory and, past its share of the
  container, stops itself alone: the other previews go on, and the panel says at once that
  the profile needed more than the worker's memory, instead of waiting for its time cap.

- **The editor profiles a step's columns on request.** A profile is a query over up to a
  million rows of the step, at every click: too much on chains of billions. The editor now asks
  by itself only what the parquet footer says, with no query (`footer_only`: the nulls of every
  row, a number's or a date's range, of a source or a cached step that keeps rows and values),
  and makes the whole profile when a column is opened. The Viewer profiles whole as before,
  except on BigQuery, where every query is billed by the bytes of the columns it reads (a
  `LIMIT` included): there the Viewer too asks the footer only until a column is opened.
- **A step's column profile.** After the rows and their count, the editor and the Viewer
  ask `POST /tasks/profile`: under every column's name a thin bar fills with its share of
  nulls (the share in the tooltip), and a click on the name, or Enter, opens its numbers:
  nulls, distinct values (an estimate, «≈»), min and max, a text's lengths, and the five
  most frequent values (one query for that column, at the click). For a source, or a cached
  step followed only by select, reorder, drop, rename or sort, the nulls and the range of
  numbers and dates are read from the parquet footer, exact for every row; the rest is one
  aggregate query over the step's first 1,000,000 rows, and the panel says so. Remembered
  on Valkey with the step's fingerprint, stopped at the next click, at most 60 s; it never
  runs beside the preview, and on DuckDB it stops at once at the next click. Same numbers on
  Polars, DuckDB and chDB; DuckDB and Polars count the distinct values of the sample, their
  own estimates were measured 25% and 13% off.
- **The keyboard in the grid.** One tab stop, an active cell moved by the arrows (up into
  the column names), Home and End, Ctrl+Home and Ctrl+End, Page Up and Page Down, past the
  rows drawn too; Ctrl+C (Cmd+C) copies the cell's exact value. A column's accessible name
  is its name (the actions described once), the row numbers are row headers, and «Compute
  again» gives the focus back to the preview, not the page. In the editor Delete and Ctrl+C
  in the grid no longer touch the selected nodes, and an Esc right after a click cancels for
  good.
- **The header of the node being computed.** Its columns are named at once when the page
  knows them, over a skeleton; otherwise the old header dims with the old rows. The pinned
  row numbers are ruled, cast a shadow once the columns scroll under them, and no longer
  let a pixel of them through. Rows with `∅` are as tall as the others, a value cut by a
  rounding has two pixels of air and any cut value its tooltip, «new» reads at 4.5:1 in
  the light theme, «1 column removed» says columns and its list opens under its button.
- **The cache cap, said quietly.** The toast is gone: a small mark sits on the node's
  border and the summary says «over the cache cap», a button explaining it; the node's
  panel keeps its note.
- **The Viewer cuts no value.** A column's width was measured once, with a canvas that knows
  neither the page's tabular figures nor, on a first visit, IBM Plex (not loaded yet), and on
  the values with the most characters rather than the widest: 95 cells were cut by a pixel or
  four on the customers table at 1440 px in Chrome («Palermo», «Bergamo»). Now the ~8 longest values of each
  column are measured in the page itself, in the cells' own type, with a character of air,
  and again when the fonts finish loading; a column that reaches its cap (28em) gives every
  value its tooltip.
- **One way to write a number.** The cache-cap toast and the node's panel said «1.000.000» in
  the browser's language beside «42,007,616», and a source said «42007616 rows - 6 columns»:
  every count now goes through the interface's formatter. In the grid, integer columns that
  are quantities are grouped (`11,123` clienti); identifiers, codes, years and periods stay as
  they are, by the column's name (`id`, `*_id`, `cap`, `anno`, `codice_*`, `*_code`,
  `partita_iva`, `periodo`: `groupsThousands` in `previewGrid.ts`). Sums keep two decimals
  once a column reaches a thousand (`281,667,430.94`), the exact value in the tooltip and in a
  copy.
- **A step's changes arrive with its rows.** The `new` / `renamed` / `type changed` marks and
  «N removed» are computed from the columns of the node before as the page knows them,
  instead of after a request for them (0.2 to 1.8 s later, the bar reshaping meanwhile); when
  they are not known the summary keeps their place. «N removed» is a button opening the list
  of the columns removed, from the keyboard too; a Pivot's spread column and its values are no
  longer counted as removed.
- **The summary keeps the node in place and names it.** It follows the tabs, the node first
  («Group by regione, segmento», «Join on ordine_id»: two Group by nodes are told apart; a
  node's own label when it has one), the later parts added after it; «Computing…» shows only
  past 300 ms, so a quick answer does not flash it (the old rows dim at once all the same).
  After «Cancel», or Esc from the preview or the canvas, «Compute again» takes the grid's place
  and the focus.
- **Accessibility of the grid.** While computing only the body dims, the header keeps its
  contrast (the type fell to 1.75:1 in the light theme); `aria-rowcount` is the real total
  when known and -1 otherwise (it said 101 of 42 million); a screen reader hears the summary
  once a click, when everything has arrived; the region's focus ring is no longer covered by
  the pinned row numbers; the Viewer's + and × buttons have names, its error is an alert and the grid no
  longer says «No data» under it; the skeleton no longer draws a summary line the table does
  not have.

- **The editor never shows a node's rows as another's.** At the click the rows on screen dim
  and the summary says «Computing Group by…»; past 2 s it counts the seconds and offers
  «Cancel» (which stops the query on the server) and «Use a sample» (it opens the source's
  sample setting, nothing changes by itself). A step opened again in the same page shows at
  once from memory: the fixed half-second wait is gone. The rows come before the input
  columns, and a columns request left over from the node before is stopped.
- **One data grid.** The Viewer now uses the editor's grid (`DataGrid.vue`), which scrolls in
  its own box with the header in place and draws only the rows in view: 500 rows × 40 columns
  scroll at about 23 ms a frame where the old table took 82. The Viewer is as tall as the
  window: header, Apply, the count and the export stay in view. Numbers keep the same
  decimals on a whole column (the exact value in the tooltip and in a copy; selected cells
  copy as tab-separated exact values), the type is said short at 11px (`Datetime(us)`), rows
  are numbered, a column's name copies with a click, and a step's columns are marked `new`,
  `renamed` or `type changed` against its input, with «N removed» in the summary.
- **The real row count, said one way everywhere.** «First 100 of 764 rows», «First 100 of
  more than 10,000,000 rows», «First 100 rows» while counting: in the editor, in the Viewer
  and on a node of the canvas.
- **A step's real row count.** `POST /tasks/count` (a route of the Go gateway only, checked
  as a preview) says how many rows a step gives, up to 10,000,000 («more than» past it). It
  is asked after the preview's rows, never before them: a count made before for the same step
  is remembered on Valkey under the step cache's fingerprint; a source, or a step the cache
  holds, followed only by operations that keep every row (select, rename, cast, computed
  column, sort, fill nulls; a `limit` counted in) is read from the parquet footer in
  milliseconds; anything else is counted by the preview worker from the nearest cached step,
  on every engine, at most 60 s. `POST /tasks/preview/cancel` stops the preview or count that
  holds one of the person's own slots, killing its query on the server.
- **A preview waits for a copy of its own steps that is being written.** A Pivot clicked right
  after its Group by found the copy of the Group by's input running and computed the same
  rows again beside it (16.6 s on 42M × 12M rows, the two sharing the worker). Now a preview
  or a count whose chain has a step being copied into the cache waits for that copy (at most
  120 s) and starts from it: 5.6 s, the copy's remaining time and 0.1 s of pivot.

- **A rollback between patches of the LTS line works.** The Go gateway and orchestrator start
  on a database at a later schema revision than theirs, with a warning in the log («database
  at 0043, this gateway reads 0042: running, the migrations of a patch only add»), and still
  refuse an older one, which needs the migration step. The patches of the 1.4 line migrate
  only by adding, so 1.4.3 → 1.4.2 is a `helm rollback` with nothing to do on the database.
  docs/database-migrations.md, docs/lts.md.

### Changed

- **A provider added starts with its chat models on.** Administration → AI models → Add a
  provider (and `POST /ai/providers`) now enables every chat model its catalog offers, so
  people can try the assistant at once: the administrator turns off those they do not want.
  The audit records them in one line (`ai.model_enable` on the provider, the models listed).
  If the catalog does not answer, the provider is saved all the same and the panel says its
  models are to be enabled by hand. Image, moderation, realtime and the old completion
  models (`dall-e`, `gpt-image`, `moderation`, `babbage`…) join embedding, audio and
  reranker among those that cannot be enabled. The environment's provider (`AI__BASE_URL`)
  still starts with none.
- **The assistant's limits by default, ten times as wide, and a daily ceiling.** For an
  installation that never set them: round-trips per question `AI__MAX_REQUESTS` 12 → 120
  (up to 200), for the assistants that build `AI__MAX_FLOW_REQUESTS` 30 → 300 (up to 400),
  rows per query `AI__MAX_RESULT_ROWS` 200 → 2000 (up to 20,000; a query still stops at the
  engine's preview cap of 1000 rows, and the model is told so), spending per answer
  `AI__MAX_COST_PER_TURN_USD` 0.50 → 5, input tokens per answer
  `AI__MAX_INPUT_TOKENS_PER_TURN` 400,000 → 4,000,000 (up to 40,000,000), and the whole
  installation's spending per day `AI__MAX_COST_PER_DAY_TOTAL_USD` 0 (none) → 20 USD, about
  20 euros (the costs are counted in dollars). The ceiling per person per day stays off. Only
  the defaults change: a value set in Administration → Settings, in the environment or in
  the chart's values stays as it is.

### Upgrading

- **Take a backup of the database before upgrading to 1.4.2.** Its migration (0042) brings
  the database past what 1.4.1 reads, and 1.4.1's gateway wants its exact revision: going
  back from 1.4.2 to 1.4.1 means restoring that backup (Administration → Backups, or
  `pg_dump`). From 1.4.2 on, a rollback to an earlier 1.4 patch needs no backup.

### Security

- The gateway's internal routes (`/api/internal/data-apis/…`, for the data APIs' pods) are
  no longer published by the chart's Ingress: the pods reach them inside the cluster, and
  from outside the path now ends on the interface.
- A data API deleted stops answering at its pods' next poll (10 s measured), instead of
  serving its last keys and data until its Deployment was removed (30–50 s, up to 15
  minutes if the reconcile loop was stuck).
- certifi 2026.10.23 (it no longer trusts a root whose intermediates' keys are compromised),
  pyasn1 0.6.5, dnspython 2.9.2 and opentelemetry-api 1.45.2, in the backend's and the
  gateway's locks.

### Fixed

- The AI comment of a report and a dashboard works on the reasoning models behind an
  OpenAI-compatible endpoint (DeepSeek, gpt-oss, Qwen3 on Scaleway and the like): they think
  before the first word, and with 500 tokens they ran out while thinking and gave no text
  («The AI comment is not available. (UnexpectedModelBehavior)»). Every model now has the
  thinking room Claude had; a model that does not think pays only for its answer.
- In the flow editor «Upload file» is a real button: it had none of its neighbours' hover,
  press and focus, and it could not be reached with the keyboard. The «Explore» and logout
  buttons of the bar now press like the others too.
- On BigQuery the SQL node no longer refuses a query that holds two backtick-quoted names
  with a dot between them, as in `` SELECT `a` * 1.5 AS `b` FROM self ``: the check against
  `dataset.table` names read the text between two quoted names as one. Found against a real
  project, where it refused the column profile's histogram.
- On BigQuery the column profile works: its query named a column `rows`, a reserved word
  there (a syntax error). Checked against a real project: the profile, the row count, the
  most frequent values and the histogram say the same numbers as DuckDB.
- On the external ClickHouse a preview and a column profile read the first rows in the
  file's order, as the other engines do: a large dataset gave other rows at every request,
  and in the Viewer a column's histogram could count another sample than its profile's (all
  zeros).
- On the external ClickHouse, -0.0 and 0.0 are one key in a group by, a unique, a join and a
  pivot, as on DuckDB and Polars: they made two groups, and a join on a float key missed
  the rows of the other zero. The column profile counts them as one distinct value too.
- On the external ClickHouse a group by's `count` and `n_unique` are Int64, as on DuckDB and
  BigQuery (they were UInt64): a flow made on DuckDB no longer writes other column types
  when it runs on ClickHouse. A flow that already ran there writes Int64 from its next run.
- A data API answers 400 `key_in_query` to a key sent only in the address (it said
  `key_missing`), 400 `not_sortable` to an empty `_sort=` (the order was dropped without a
  word), 503 `no_data` for a resource whose datasource has no data file (it said «still
  loading» for ever), and pages past a NaN or an infinity in a float sort column (the next
  page's cursor was refused).
- A data API's pod stopping (a rollout, a scale-in) keeps serving 8 s after it leaves the
  readiness, so the ingress controller stops sending it requests first: two requests waited
  5 s at every rollout.

## 1.4.1 «Romulus» — 2026-11-07

Data APIs: on Kubernetes, a datasource can now be published as a read-only HTTP API for the
systems that integrate with Tabularia, a CRM first of all, each API with pods of its own. Off
by default (`dataApi.enabled`); with it off, upgrading from 1.4.0 changes nothing but the
schema (migrations 0040 and 0041) and two fixes in the interface. A new image,
`tabularia-data-api`; chart 2.6.0.

- **Data APIs** ([docs/data-apis.md](docs/data-apis.md)). A new Explore object, on Kubernetes
  only: an address, one or more resources (a datasource each, the columns that go out, the
  filterable ones and their operators, the default order, the largest page) and keys
  (`tdk_…`, shown once and kept as their SHA-256, with an expiry, a rate limit, resources and
  addresses; revoked, or renewed with a grace period). MANAGE on the folder or an
  administrator makes and manages them, VIEW reads them; a datasource they publish and a
  folder that holds them cannot be deleted. The definition keeps its versions; the audit
  records every change and every key event. The lineage draws a data API as a reader of the
  datasources it publishes.
- **The pods.** A new image, `tabularia-data-api` (amd64 and arm64, from
  `gateway-go/dataapi`, a Go module of its own with DuckDB linked in, so the gateway's image
  stays without cgo), answers `/data/{api}/{resource}`: typed filters (`col=`, `__in`,
  `__gt/__gte/__lt/__lte`, `__null`), `_columns`, `_sort`, `_limit`, cursors bound to the
  data's version (`409` after a refresh), `_count=true`, CSV, `openapi.json` (OpenAPI 3.1),
  the keys checked in the pod and a JSON log line per request. Each pod downloads the
  datasource's latest parquet once per version through a short-lived signed link and serves
  it from a read-only DuckDB file sorted by the first filterable column, never loading the
  table in memory; it runs at most as many queries at once as it has CPUs. The pods ask the
  gateway for their manifest every `DATA_API__POLL_SECONDS` (20) with a token of their own
  API, and the gateway checks the creator's authority at every poll.
- **On the cluster.** The orchestrator keeps the Kubernetes objects of every active data API
  in the scripts' namespace (or `dataApi.namespace`): a Deployment (not root, read-only root,
  no capability, requests equal to limits, a rollout that keeps one pod answering), a Secret
  with a pod token made anew at every activation, a Service, an Ingress with
  `/data/{address}/` only, a NetworkPolicy (in, the ingress controller only; out, DNS, the
  gateway and the object storage only), a PodDisruptionBudget from two pods and a CPU
  autoscaler when asked. A paused API keeps its objects with no pod; a deleted one, or one
  gone with its creator's account, loses them. Each pod's data directory gets six times its
  parquets plus 256Mi, up to `dataApi.maxDisk` (20Gi). The chart gives the orchestrator, and it
  only, the rights it needs in that namespace. On kind (3 nodes, Calico) with 42 million
  rows: a lookup by key in 2 ms in the pod, 1,100 requests a second on three pods of 1 CPU
  with a p99 of 18 ms, about 230 MB of memory per pod, a revoked key refused in 11 s, a
  refresh served 33 s after its run ended.
- **A host of their own.** `dataApi.publicHost` publishes every active API's
  `/data/{address}/` on a host with nothing else of Tabularia on it, with its certificate
  (`dataApi.tlsSecretName`, asked for once by an Ingress with no path);
  `DATA_API__PUBLIC_BASE_URL` is the address the pages write.
- **The page.** Three tabs: **Definition**; **Pods and traffic** (the pods ready, the data
  version each serves, what the cluster refused, the requests, rows, errors and over-the-rate
  answers of the last hour, day or week; usage kept `DATA_API__USAGE_RETENTION_DAYS`, 30);
  **Documentation** (the address, the key, each resource with its columns, types, filters
  and operators, the parameters, the answers and every error code, `curl` lines with the real
  address, the OpenAPI to download), written by the gateway with the pods' own code, so it
  needs VIEW and no key.
- **The runtime is the administrator's.** Only an administrator decides how an API's pods run
  (replicas or autoscaling, CPU and memory of each pod): from Administration → **Data APIs**,
  which lists every API with its creator, state, pods, keys and last 24 hours and pauses or
  deletes any of them, or from the API's page (`PUT /admin/data-apis/{id}/runtime`, audited).
  A new API starts with one pod of 250m and 256Mi; whoever made it sees the runtime read-only.
  A runtime is from 100m to 16 CPU and 256Mi to 64Gi a pod, at most 40 pods, and
  `dataApi.maxTotalReplicas` caps the pods of all the active APIs together; an active API gets
  a new runtime within half a minute, its pods replaced one at a time.

### Fixed

- A dashboard's KPI tile never cuts its figure: it gets smaller to fit, down to 16 px, then
  turns to the compact form (€ 7.54B) with the whole figure in its tooltip; in print it only
  gets smaller. On the viewer and the share links' pages.
- The administration's sections share the panel's table style: the share links' table was
  bare, and on a phone pushed the page sideways.
- A time column written by Polars (TIME_NS in the parquet) can be filtered on in a data API; a
  128-bit integer is no longer offered as filterable.

## 1.4.0 «Romulus» — 2026-11-07

Fifth release, and a new name: «Romulus», after the founder of Rome, because this is the
first release built on new ground: the gateway is rewritten in Go. Every request the
browser, the scripts and the engine send reaches the same addresses and gets the same
answers as before, checked request by request against the Python gateway; what changes is
how much one replica carries. Reports and dashboards can now be shared outside Tabularia
through a link with its own password, or embedded in an allowed site. The flow editor gets
a right-click menu, Explore a calmer and faster list, the whole interface short motion and
answers to the pointer, and the documentation separate paths for Windows, Linux and macOS.

**Upgrading from 1.3.0.** A new image, `tabularia-gateway-go`, runs the gateway and the
orchestrator; the `tabularia-gateway` image stays, now as the **AI service**
(`APP__ROLE=ai`: the assistant, the SQL parsing, the migrations) — the Helm chart (2.5.0)
and `infrastructure/docker-compose.yml` add it for you. The environment variables are the
same; `FORWARDED_ALLOW_IPS` is read as `GATEWAY_GO__FORWARDED_ALLOW_IPS`. Two schema
migrations (0038: a column on `users`; 0039: the share links' three tables). Read docs/deploy/upgrading.md before upgrading. The frontend's server reads
`NUXT_GATEWAY_INTERNAL_URL` (the production image defaults it to `http://gateway:8000`; the
chart and `infrastructure/docker-compose.yml` set it).

- **The gateway is in Go.** The same 362 routes (348 answered by the Go gateway, the 14 of
  the AI assistant by the AI service), the background work by `APP__ROLE` (api,
  orchestrator, all), the same database, cookies and errors: verified against the Python
  gateway on 6696 requests and on every background loop, one round at a time. On 2 CPUs a
  Go replica answers 9 to 45 times the requests a second of a Python one (7,600 a second
  on `/auth/me`, 3,300 on a folder's list), with a median latency under load of 8 to 45 ms
  instead of hundreds, and uses 10 MB of memory idle instead of 141
  (`gateway-go/scripts/bench/bench.sh`). Its image carries `pg_dump` 14 to 18 for the
  backups. A request still running when the gateway stops is allowed to finish, as before.

- **Hover, everywhere but the report designer and the dashboards.** One answer per kind of
  control, quick and sober: a row's name underlines, the top bar's and the editor's tabs
  grow their accent line, a palette item widens its category bar, checkboxes take a soft
  halo, and an action's icon moves by what it does (reload turns, add and close turn a
  quarter, download drops, forward slides). Fine pointer only; touch and reduced motion keep
  the colour change alone.
- **The data preview reads better** (the editor's grid and the Viewer's table): column type
  small in mono under the name, header ruled while the body scrolls, every digit tabular,
  long texts cut with the whole value in the tooltip, the row and the column under the
  pointer tinted, nulls shown as `∅` in the Viewer too (they were blank), errors in a framed
  block with an icon.
- **Fixed:** the runs' timeline in Flows drew two or more bars for one run (the
  orchestration and each of its steps), and the flow's run count doubled.
- **Share links.** A pixel-perfect report or a dashboard can be given to someone outside
  Tabularia: **Share** in its viewer (an administrator, or MANAGE on the folder) makes a link
  with a temporary password, which the recipient replaces with their own at the first entry;
  a link is for one person. They read it live, with the creator's rights, and change its
  parameters; downloads only if allowed. Or a link is **embeddable**: no password, shown only
  inside the pages of the sites listed (`frame-ancestors`), and only in a frame. Every link
  expires (90 days at most by default), can be revoked or given a new temporary password,
  and every opening and wrong password is in the audit; five wrong passwords from one
  address brake it, fifty on a link lock it. The AI comment is written at the opening, at most
  20 times an hour per link. **Administration → Share links** has the off switch, the limits
  and every link. For an installation on an internal network, the chart's `share.publicHost`
  publishes the links alone on a host of their own (and the guide has the same for Caddy):
  [Share links](docs/capabilities/share-links.md).
- **A pivot with rows only, or columns only.** The **Pivot** node, the Viewer, saved
  views, reports and the dbt export (federated target) accept a pivot with just the row
  keys or just the columns to spread. Rows only: one row per key and one column `values`
  with the aggregate, as a group by with one measure. Columns only: one row, its first
  column `values` holding the measure's label (`sum(amount)`), then one column per value
  with the aggregate over the whole table, named as before. The same on all five
  engines; a row key already named `values` is refused, as is a pivot with neither.
  Before, the Viewer ignored such a pivot without a word and the node refused it.

- **Explore's two pieces of motion**: a flow's run history drops in (opacity and 4px, the
  shared short duration) when opened with the pointer, at once from the keyboard; a row
  created, duplicated or deleted here fades in (150 ms) or out (100 ms), and a new one keeps
  a short accent tint. Changing folder, filter or segment never animates.
- **Explore's top level is a starting page**: above the folders, a compact band with
  «Recent» (what you saved a version of or own, newest first; new Go route
  `GET /explore/recent`, one query, only what you may read) and «Failed runs (24h)», two
  rows each and «Show all»; it folds away and stays folded per person in the browser.
- **A datasource opens from Explore**: a click on its row opens a side panel with its
  columns and types, its first 20 rows, its contract, and «Open in Viewer» or «New flow
  from here» (the editor starts with it as the source; `/editor?ds=<id>`, and the Viewer
  takes `/viewer?ds=<id>`). Ctrl/⌘ or the middle click opens it in the Viewer in a new tab.
- **Deleting from Explore asks in the app's dialog, and says what would break**: the
  browser's confirm() is gone; the dialog names the object and its consequence, and what
  uses it as far as the lineage knows («Used by 8 flows»), or says plainly when that is not
  tracked for its kind. Cancel has the focus; Delete is in the danger colour. The folder
  panel's deletion uses the same dialog.
- **Explore from the keyboard, and Back goes up**: each folder opened is a step of the
  browser's history (Back went out of Explore); `/` focuses the filter, ↑ ↓ move the active
  row, Enter opens it, Backspace or Alt+↑ goes up a folder (landing on the one left),
  F2 renames, Shift+F10 or the Menu key opens the row's menu. A link to a folder from the
  search now opens it even when Explore is already on screen.
- **Explore on a phone**: under 720px a row's details move to a second line under its name
  instead of disappearing, the row keeps only «⋯», and the filter takes the bar's spare
  room so its buttons stay on one line.
- **Explore's row actions in one menu**: each row keeps at most its kind's main command
  (a flow's run history, a database datasource's refresh) and a «⋯» button; the menu, also
  on right click where the pointer is, lists the commands in the same order for every kind
  with Delete last, apart and in the danger colour. From the keyboard it opens without
  motion and moves with the arrows; «Move» opens the folder picker at once.
- **Explore's bar and New menu, tidied**: the filter box has a single focus ring, keeps
  its width when the clear button appears and shares the height of the buttons beside it;
  a folder's description takes the room there is instead of stopping at 36 characters; the
  New menu is grouped into «Create» and «Import / Connect», and an item not available here
  stays on one line with its reason in a tooltip (and read out to screen readers).
- **An empty folder in Explore says what can be made in it**: «New flow» (straight to the
  editor on the preferred engine), «Datasource from a database» and «New folder», each
  only to whoever may create it.
- **Explore's filter leads on to the search across every folder**: under the filtered list,
  and in place of «Nothing here matches», a row «Search "q" everywhere» hands the same words
  to the top bar's search.
- **Explore no longer says a folder is empty while it is still loading**: the list shows its
  skeleton until both the folder tree and the folder's contents have arrived (the top level
  said «No folders yet» for the moment the tree took); the path keeps its place and «New»
  waits, disabled, instead of appearing late.
- **Dialogs, side panels, menus and toasts arrive and leave instead of popping**: short
  fades and a 97% grow for dialogs, a slide from the right edge for side panels, a grow
  from the button for menus (none when opened from the keyboard), only a fade under
  reduced motion; the right-click ring no longer lights two items at once.
- **Buttons answer the pointer**: on hover a fill sweeps across a button from left to right
  (a deeper veil on Run and the other primaries, the accent tint on plain buttons, a red
  tint on destructive ones, whose red text stays readable all along), and a press shrinks
  it slightly; mouse only, a fade under reduced motion, never on small row buttons, tabs or
  menus. The «Leave without saving» and the schedule's «Disable» buttons are now red like
  the other destructive ones, and the red of destructive buttons and row actions reaches
  4.5:1 in every theme (it was 3.75 on Dracula, 3.87 on Monokai, 4.17 on the light theme).
- **A right-click menu in the flow editor**: right-click on the canvas or on a node opens a
  ring of transformations around the pointer; a choice creates the node at the click,
  connected to the selected node. Each person picks up to eight and their order
  (**Customize**, kept on the server: `GET`/`PUT /users/me/flow-shortcuts`, migration 0038).
- **A schedule that never fires is refused when it is saved**: a valid cron with no date
  ('0 0 31 2 *', February has no 31st) answered 500 from every schedule's PUT and, once
  saved, made the schedule load page answer 500 to everyone. Now the save says it never
  fires; one saved earlier is skipped by the load page and disabled by the scheduler.
- **A SQL script's write and a flow group's queue no longer wait for each other**: they
  used the same advisory-lock namespace, so a script and a group with the same id
  serialised; the SQL scripts have a namespace of their own.
- **Changing the privacy notice is audited with its address and browser**, as every other
  event.

- **The sample data at the scale of a billion rows**: `SAMPLES_SCALE=massive` fills the
  ClickHouse CRM log with a billion activities (the order system stays at `robust`'s
  size), for trying Tabularia on a table that size — about an hour to generate, a quarter
  of an hour to import into the «Sample» folder, ~50 GB of free disk. `robusta` is now
  `robust`; the earlier name is still accepted. The kind guide lists the four scales, and
  the kind Job that generates them may use 3 GiB: from `medium` up the generator peaks at
  2.1 GB (measured), past the 2 GiB the Job had.
- **The sample flows are made on DuckDB**, at every scale, when the engine policy allows
  it (`SAMPLES_ENGINE` still chooses another): it spills to disk where Polars holds a group
  in memory. On Polars, *Top 20 Products by Revenue* passed 7 GB at `robust` and was
  killed; on DuckDB it takes 18 s and some 300 MB. Flows made by earlier samples keep
  their engine.
- **A first flow from where one lands**: at the top of Explore, «New» now offers a flow,
  a group, a report, a dashboard, a script… and makes it in one's own folder, as the menu
  says. Before, it offered only «New folder», to the administrators only: a first flow
  seemed impossible to make until one opened a folder.
- **Changing page never looks frozen.** A thin bar at the top shows while a page's code
  arrives; that code is fetched before the click (when a link shows, when the pointer or
  the focus reaches it, and, for the pages opened by buttons — the editor, a dashboard, a
  report — once the app is idle). Explore's folders, Administration, the flow editor, the
  Viewer, the Assistant and the Flows page ask the server for everything at once instead
  of one request after another: on a server 150 ms away a folder opened in 2.5 s, now in
  0.6 s (Administration likewise). A folder opened while the previous one was still
  loading could receive the previous one's lists; no longer.
- **The page shows what its address names.** Another flow opened from inside the editor
  (from the search, a link) stayed the old one on screen under the new address; so did
  another report or dashboard in their designers. Each now opens in its own, after the
  usual question when there are unsaved changes. And leaving a new flow nobody touched no
  longer asks about «unsaved changes».

- **An Excel file of a report holds a million rows at most**, all its sheets together: over
  that it is refused with a message, as a PDF is past its pages, before the rows are written.
  2.1 million detail rows took a worker past its 8 GiB and the other work on it with it. The
  book is now written in constant memory: a million rows peak at about 3 GB.
- **A table comparing a row with the one above (`PREVIOUS`) offers no sort to its reader.**
  Sorted by revenue, «vs month before» compared July with December; such a table now keeps the
  designer's order, and a link asking for a sort leaves it as it is.
- **A datasource over a report's or a dashboard's row limit is counted, not read.** Finding
  it too big read the limit's 3 million rows first: 10-17 s and 1.5 GB of a preview worker,
  at every change in the dashboard designer. A dataset with steps is still read at once.

- **A preview whose worker ran out of memory says so**, in the editor and for a query on a
  connection: a 422 telling what to change (a development sample, a filter earlier, an
  aggregation in the SQL), or a 503 to try again when the worker went away for another reason.
  It was a 500, «Internal Server Error» as plain text.
- **An orchestrator that is stopping takes no more runs.** In the seconds between its stop signal
  and its end it went on taking runs from the queue, then closed them as interrupted: at every
  upgrade or rollout a run started then failed. They now stay queued for the next orchestrator;
  on Kubernetes the orchestrator no longer waits five seconds before stopping (no Service sends
  it requests).

- **Every run reads every record, from the editor too.** A run started from the editor kept its
  previews' development sample and published a datasource of the sample's rows, while its dialog
  said «the entire dataset»: the sample is now the previews' only (and a Script or Container
  node's trial's, which publishes nothing).

- **DuckDB is the default engine.** A new flow, the assistant's query and a SQL script with no
  engine chosen run on DuckDB (or on the first engine the administrator allows), which spills
  to disk where Polars holds a group in memory: on 42 million rows a Polars aggregation took an
  8 GiB worker down. Existing flows keep their engine; a person's favourite engine still wins.
- **The SQL step and the SQL scripts read their tables in place.** Their sandbox copied every
  table into a database of its own, every column, before the query ran: now it reads the run's
  files through views, only the columns and row groups the query needs, and still nothing else
  (DuckDB's allowed paths, with every other access switched off and locked). A GROUP BY over
  20 million rows: 20 s → 6 s.

- **Smaller things the bug hunt found.** A dataset over the row limit suggests aggregating it in
  its query or in a flow (a datasource has no SQL to change); a step's error counts the chain's
  steps from 1 («operation #2» was the third); an Excel export over the format's limit says
  «more than 1,048,575 rows» instead of naming the limit as the table's size; on Kubernetes with
  the panel's scaling off, Administration → Workers no longer suggests `docker compose --scale`;
  the kind guide labels Tabularia's namespace for the `restricted` Pod Security it promised.

## 1.3.0 «Catone» — 2026-11-02

Fourth release, and a new name: «Catone», after Marcus Porcius Cato, censor in 184 BC,
remembered for the rigour of his census: he valued what each citizen held and let the
state's contracts on strict terms. This is the release in which Tabularia reads its
numbers back to people: pixel-perfect reports in PDF, Excel and email, dashboards of live
tiles, and an AI comment on their numbers, all read with the rights of whoever reads. SQL
scripts join flows as a way to shape data, on the catalog or on a database connection;
marimo notebooks become apps (Kubernetes); the Assistant and a new MCP server build flows
and other objects through plans a person confirms; administrators add AI providers,
Anthropic among them, rewrite the agents' instructions and can keep every row of data away
from the models. Google Sheets joins the sources, Oracle and SQL Server the Output's
databases, and every database connection gets one choice of encryption. Two corrections
change data a flow writes: a join on ClickHouse before 25.3 and a full join on Polars
(below). Before upgrading read `docs/deploy/release-checklist.md`: fifteen schema
revisions, forward only, a sidecar for the run workers, and a host of their own for the
notebooks.

- **Upgrade note: schema revisions 0023 to 0037, forward only.** The migration step
  applies fifteen revisions. They add tables, and columns that are nullable or have a
  default; none renames or drops a column or a table. Only 0034 changes rows, and on an
  installation coming from 1.2.2 it finds none to change. The 1.2.2 code keeps working on
  the migrated database during the rolling update. There is no way down: **to go back to
  1.2.2, restore the backup taken before the upgrade** (docs/deploy/upgrading.md). `helm
  rollback` starts the 1.2.2 pods on the migrated database, which 1.2.2 accepts with a
  warning, but they know nothing of what 1.3.0 made (reports, dashboards, SQL scripts,
  notebooks, plans).
  - 0023: `ai_prompts`, the agents' instructions as administrators rewrite them.
  - 0024: `sql_scripts` and `sql_script_versions`.
  - 0025: `runs.sql_script_id` and the SQL scripts' schedule (`run_schedule`,
    `run_scheduled_by`, `next_run_at`), all nullable.
  - 0026: `notebooks` and `notebook_versions`.
  - 0027: `notebook_sessions`, the notebooks' live pods.
  - 0028: `notebooks.max_visitors` (nullable) and `notebook_visitors`.
  - 0029: `notebook_reads`, what each notebook read, for the Lineage page.
  - 0030: `agent_drafts` and `agent_plans`, the agent's drafts and the plans a person
    confirms.
  - 0031: `notebook_tickets`, the one-minute tickets that open a notebook's app or editor.
  - 0032: `reports` and `report_versions`.
  - 0033: `reports.views_total` (default 0), `reports.last_viewed_at` and `report_views`.
  - 0034: data only. On the personal folders, recognised by the audit line of their
    creation, the person's MANAGE becomes EDIT and the MANAGE and CONNECT grants go.
    1.2.2 had no personal folders: coming from it, nothing changes.
  - 0035: `ai_providers`, the AI providers added from the panel.
  - 0036: `dashboards`, `dashboard_versions` and `dashboard_views`.
  - 0037: `ai_comments` and `ai_comment_threads`.

  **On the external ClickHouse before 25.3 (24.x included)**, the datasources and tables
  written by a flow with a join on keys of two integer types change the name of a column
  at their next run, from `l.k` to `k`: see the first fix below.
- **Pixel-perfect reports**, a new object of a folder with its versions (Explore → New →
  Report): a page of fixed size in millimetres with a header, a body and a footer,
  holding texts with expressions, images, lines, rectangles, tables and matrices that
  group and subtotal over many pages, 14 kinds of chart and KPI cards. Its datasets are
  SQL on the catalog or on a connection, a datasource, a saved view or a saved SQL script,
  read with the rights of whoever opens it; its parameters fill a bar in the viewer, the
  address, the API and the emails, and a list may filter the dataset its choices come
  from. A spreadsheet-like expression language of its own (`[Revenue]`, `SUM`, `IF`,
  `FORMAT`, `PARAM`, an aggregate on a named group, `PREVIOUS`, `LOOKUP`, `SUMIF`,
  `COUNTIF`), with number and date formats in five languages. The designer draws what
  prints: bands, a 1 mm snap with guides, undo, copy and paste between reports, the
  expression checked while it is typed, and each dataset's rows counted, with a warning
  before it is too big. The viewer shows the pages the engine laid out, sorts and opens
  groups on screen, and downloads PDF and Excel; `GET /reports/{id}/render` gives the same
  with a token, `tabularia.report()` in a notebook, and a flow group's Pushmail cell sends
  up to five, with a summary in the message. Groups, totals and charts are computed in
  columns by DuckDB inside the worker (a million rows: 1.3 s and 469 MiB, measured), the
  pages laid out by Typst in a child process with limits of its own, and the charts drawn
  by a small Node service from the frontend image: a sidecar of the run workers in the
  chart (`reports.chartRenderer`), the `chart-renderer` service in the Compose stack. A
  schedule sends with its author's rights, and someone else's change that makes a report
  read something else switches it off; what a report reads cannot be deleted under it
  (409, naming it). A **Reports** tab lists every report one may open, the most read
  first (distinct readers over 30 days); the bar's new **Analysis** menu holds the
  Viewer, Reports and Dashboards. `REPORTS__MAX_ROWS` (3,000,000), `REPORTS__MAX_PAGES`,
  `REPORTS__RENDER_MEMORY_MB`, `REPORTS__RENDER_SECONDS`, `REPORTS__API_WAIT_SECONDS`.
  Schema revisions 0032 and 0033. Guides: docs/capabilities/reports.md,
  docs/capabilities/report-functions.md.
- **Dashboards**: a screen of live tiles on an adaptive grid of 12 columns, an object of a folder
  with its versions (Explore → New → Dashboard, Analysis → Dashboards, the most read first). KPIs,
  14 kinds of chart, tables, matrices, texts and images; datasets and parameters as a report's,
  with the same rights and expressions, read tile by tile with the rights of whoever reads. A click
  on a bar, a slice or a group filters the other tiles on its dataset, and stays in the address.
  Refresh by hand or by itself, with a cache shared by everyone (`DASHBOARDS__*`): the rights are
  checked first, at every request. A PDF or an image of what is on screen, the API
  (`GET /dashboards/{id}/render`), and an email from a flow group's Pushmail cell. The sample data
  ends with «Sales overview». Schema revision 0036 adds its tables and nothing else. Guide:
  docs/capabilities/dashboards.md. **Not in this version:** custom tiles, a click across datasets,
  comments by people, alerts, a dashboard public without signing in, CSV or Excel of a tile, and MCP tools.
- **AI comments**: a new element of dashboards and reports, a short text the configured model writes on
  the numbers of the KPIs, charts and tables you pick, with your instruction. It reads their aggregated
  numbers as the screen writes them and never a row, and has no tool. It is on the screen, in a report's
  pages, in the PDF and the image, in the email and its summary, always marked as written by AI, with the
  model and the time of the numbers, and that it may be wrong. The same numbers make one call for everyone,
  on whoever caused it, under the daily ceilings; a read-only API token, a notebook and an observer cause none.
  The numbers never depend on it: when it cannot write, the document or the email goes out with one line in
  its place. Excel has no place for it. A report without the element is byte for byte what it was. With
  `AI__METADATA_ONLY` on, the provider receives nothing. `AI__COMMENT_*`. Schema revision 0037 adds its two tables.
  Guides: docs/capabilities/reports.md, docs/capabilities/dashboards.md, docs/pushmail.md, docs/integrations/ai.md.
- **Sample reports**: the sample data now ends with two pixel-perfect reports as well, in the `Sample` folder.
  «Margin review», for the directors: key figures against the same months a year earlier, charts, a table by
  category and month with totals, a share of its group and the change on the month before. «Agent scorecard», for a
  sales manager: an Area list and an Agent list that follows it, a matrix, the CRM's contacts read with `LOOKUP`, a
  colour on what stands out. Running the seed again changes neither; neither holds an AI comment, and the guide says
  how to add one. The comment at the top of the seed no longer calls the saved views reports.
  Guide: docs/capabilities/reports.md, «The sample reports».
- **A dashboard or a report too big for its worker says so in words.** Over a dataset too
  large for the worker's memory, every tile answered «Internal Server Error» and a PDF
  «Worker exited prematurely: signal 9 (SIGKILL)». The tiles, a parameter's list, a
  report's pages and its documents now name the dataset and say what to do: on Docker
  Compose, that the worker ran out of memory reading it, and to aggregate it first, in its
  query or in a flow. On Kubernetes the kernel stops the whole container at its memory
  limit (`memory.oom.group`), and an upgrade or a drained node look the same, so the cause
  is not said for certain: the worker reading that dataset stopped before the end, most
  often because the rows were too many for its memory; try again, then aggregate.
  `DASHBOARDS__MAX_ROWS` and `REPORTS__MAX_ROWS` count rows, not bytes: a wide table
  reaches the workers' memory first (measured with 4 GB: 24 columns hold 1 million rows,
  not 3).
- **SQL scripts**, a new object of a folder next to flows and views (Explore → New → SQL
  script): SQL written in an editor with completion, run either over the datasources the
  runner may read, by their names, on the catalog's engines, or as it is on a database
  connection (PostgreSQL, MySQL, MariaDB, ClickHouse, Trino, Oracle, SQL Server; CONNECT
  needed, as for an import), kept with its versions and shared through the folder's
  permissions. The whole result exports as CSV or Excel. A script may write a datasource
  by hand, on its own schedule with its author's rights, or as the new **SQL** cell of a
  flow group; the datasource keeps its id and its data contract is checked. Someone
  else's change that makes the script read further switches its schedule off, and the
  schedules of the groups that run it. Every run and export is audited. Schema revisions
  0024 and 0025. Guide: docs/sql-scripts.md.
- **The Output node writes into Oracle and SQL Server.** 1.2.2 offered both as
  destinations of «Database table», but the engine had no writer for them: a run failed
  with a `KeyError`. They now write as the other databases do: the table created when
  missing, «Replace» emptying it and writing again in one transaction, columns matched by
  name, the post-SQL in the same transaction (a PL/SQL block runs whole). Oracle with
  array inserts of 10,000 rows, its naming rule (a plain name is UPPERCASE), timestamps
  with their microseconds and synonyms resolved; SQL Server with `executemany` in one
  transaction on one connection (about 16,000 rows a second), only where its optional
  driver is installed. Time zones, categories and times of day reach both. «Replace
  (TRUNCATE + INSERT)» is now «Replace (empty + INSERT)»: TRUNCATE was true on PostgreSQL
  only. Guide: docs/connections/destinations.md.
- **marimo notebooks as apps (Kubernetes).** A new object of the folders: a marimo
  notebook written in marimo's own editor inside Tabularia, with its versions, published
  as a web app that only the people with VIEW open (EDIT opens the editor). The app reads
  data with `tabularia.read("Folder/Name")` and reports with `tabularia.report()`, with
  the rights of whoever saved the version it runs; the pod gets a token of its own and a
  short-lived link to the datasource's parquet, never a key. A pod starts when someone
  opens the notebook (about 4.5 s) and stops after `NOTEBOOKS__IDLE_MINUTES` unused; at
  most `NOTEBOOKS__MAX_LIVE` run at once, and `NOTEBOOKS__MAX_VISITORS_PER_APP` people use
  an app at once (marimo gives each a kernel and a copy of the data; a notebook may set its
  own number, up to `NOTEBOOKS__MAX_VISITORS_CEILING`). **The apps and editors are served
  on a host of their own** (`NOTEBOOKS__ORIGIN`, Helm `scripts.notebooks.host`): marimo
  shows whatever HTML a notebook writes, and on the interface's address it would act with
  the session of whoever opens it. Without that host they do not open, and say why. An
  existing Python environment needs «Build again» to carry marimo. Schema revisions 0026
  to 0029 and 0031. Guide: docs/capabilities/notebooks.md.
- **The Assistant builds, and an MCP server lets other agents do the same, never a change
  without a person's confirmation.** The Assistant page reads and builds with one set of
  tools shared with `/mcp`: flows in a draft on the server (sources, steps, every kind of
  Output), datasources of every kind, SQL scripts, flow groups, notebooks, schedules and
  runs, from existing connections only (never a connection, never a secret), always with
  the rights of whoever uses it. It asks what it is not sure of with a card of choices,
  and every change is a **plan** shown in full (the diff, an Output's post-SQL, an
  email's recipients, a container's command) with Confirm, Change and Cancel: only the
  person's click applies it, once, within 30 minutes, every action checked again through
  the code the interface uses. `/mcp` speaks MCP over Streamable HTTP without sessions,
  signed in with an API token (a read token only reads); `confirm_plan` is marked
  destructive so that clients ask their human first, `MCP__CONFIRM_IN_TABULARIA_ONLY`
  leaves the confirmation to the plan's page in Tabularia (`/agent-plan`), and
  `MCP__ENABLED` turns the server off. Every applied action is audited with `via` and its
  plan; `AI__MAX_FLOW_REQUESTS` bounds the Assistant too when it may build. Schema
  revision 0030. Guides: docs/capabilities/ask-your-data.md, docs/configuration.md (MCP);
  the tools and the plans in docs/specs/mcp-agent.md.
- **Several AI providers from the administration panel, Anthropic among them.**
  Administration → AI models adds providers: any OpenAI-compatible endpoint, or Anthropic
  through its own SDK. The key is encrypted and never shown again, and every change is
  audited. `AI__BASE_URL` stays, as the provider «from the environment», read only: its
  models, conversations and spending carry on unchanged. People see each model's
  provider, and the disclosure says who receives what they send. A model with no known
  price no longer escapes the spending ceilings: it counts at $4 in and $20 out per
  million tokens. Schema revision 0035. Guide: docs/integrations/ai.md, «The providers».
- **The external ClickHouse's connection from the administration panel.**
  Administration → Settings → ClickHouse connection sets the server, port and TLS, the
  working database, the user and its password, the AI assistant's user, the transport and
  how the server reaches the storage; `CLICKHOUSE_EXTERNAL__*` stay the starting values.
  **Test connection** tries the values before they are saved, step by step (sign-in,
  database, AI user, reading from the storage or temporary tables), with the server's
  own reason. The password is encrypted with the key gateway and engine already share,
  never shown again, and audited only as changed. It applies after the engine, the
  workers and the scheduler restart, which the panel offers. No schema revision. Guide:
  docs/engine-settings.md, «The ClickHouse connection».
- **The AI agents' instructions, editable in Administration → AI models.** The system
  prompts of the data assistant, the flow and script assistants, the conversations'
  titles and the dbt export's descriptions and SQL translations are in two parts: a text
  administrators rewrite or restore, audited, and a context Tabularia adds at every
  request (the date, the engine's dialect, the object at hand, and last the language of
  the person's interface, so that data in another language does not pull the answer away
  from it). Schema revision 0023. Guide: docs/integrations/ai.md, «The agents'
  instructions».
- **A metadata-only mode for the AI**: `AI__METADATA_ONLY` (the assistants and the AI
  comment) and `MCP__METADATA_ONLY` (the MCP server), off by default and changed live from
  Administration. No value of a row of data then reaches the model; names, types,
  descriptions, row counts and what people wrote in a filter or a SQL still do. The
  barrier is in the tools, not in the prompt: each tool declares whether it returns
  values of the data, and those are neither offered nor callable. Tried with a marked
  value in every column, on every way in: none reached the model. Guide:
  docs/integrations/ai.md, «Metadata-only mode».
- **New chart kinds in the Viewer, the editor's preview and the chat**: bars and line on
  two axes, waterfall, funnel, heatmap (at most 1,000 cells, saying so), KPI with an
  optional trend, gauge and bullet, as the reports draw them; the aggregates still come
  from the engine, and the assistant knows when each fits. Saved views open as they were.
  Guide: docs/capabilities/preview-and-analysis.md.
- **The lineage of every object that runs**, on the Lineage page and in OpenLineage: SQL
  scripts (with their SQL), saved Python and R scripts, Script and Container nodes as
  child jobs of their flow, flow groups with their cells, containers with their image
  (registry, repository, tag, digest), Pushmail cells and emails (the server, never the
  recipients), notebooks as readers of what they read. Renaming or moving an object
  renames its job. The runs that prepare a Script or Container node's input no longer
  make a new job each time. Guide: docs/openlineage.md.
- **Google Sheets as a source.** A `gsheets` connection holds a Google service account's
  JSON key, encrypted like every secret; a spreadsheet shared with its email becomes a
  datasource refreshed and scheduled as any other: the spreadsheet listed through Drive
  or its link pasted, the tab (found again when renamed), an optional A1 range. Read-only
  scopes; the types follow the sheet's formats (codes such as 00123 keep their zeros,
  formula errors become empty and are counted); the connection's test says what to do for
  the usual mistakes. Lineage, the run history and the dbt export (as a seed) know it. No
  new dependency. Guide: docs/sources/google-sheets.md.
- **One encryption choice for every database connection**, «Encryption (TLS)»: verify
  (the default for a new connection: certificate and name checked, with an optional
  certificate authority of the company's own, then the only one trusted), trust
  (encrypted, the certificate taken as it is) or none (with a warning). On PostgreSQL,
  MySQL, MariaDB, ClickHouse, Trino and Oracle (TCPS), on every path (test, tables,
  imports, SQL scripts, reports, Output) and in the dbt export's profiles; SQL Server has
  the choice without an authority of its own, its driver reading only the system's store.
  **Connections saved before have no choice and keep their driver's previous behaviour**
  until someone picks one: an upgrade breaks none. Guide: docs/connections/databases.md,
  «Encryption (TLS)».
- **Every person has a personal folder**, born with the account and named after the email
  before the @, first in Explore as «My folder», seen by the person and the
  administrators only. The person holds **EDIT** there: they build, run and rename; no
  connections, no subfolders, no sharing; an administrator may grant more. Not MANAGE:
  MANAGE holds CONNECT, and a connection may point at any host the workers reach, so a
  right every account is born with would let any account read an internal database or
  the cloud metadata address. A development build of this release gave MANAGE for two
  days (reproduced: a plain account read an internal database); revision 0034 lowers it
  wherever such a build ran. Accounts that existed before get their folder at their next
  sign-in; service accounts and observers get none. An empty personal folder goes with
  its account, one holding anything stays. Guide: docs/governance/permissions.md,
  «Personal folders».
- **The audit log records accounts and groups**: `user.create`, `user.update`,
  `user.deactivate`, `user.reactivate`, `group.update`, `group.delete`,
  `group.member_add`, `group.member_remove`, also when single sign-on does it by itself
  (`"via": "sso"`); the administrator created at startup has `startup` as its actor. They
  reach the SIEM unchanged. Observers no longer see people's names. Guide:
  docs/governance/audit-log.md.
- **The notices of the third-party software, and a link to the source.** Every build
  writes `third-party-notices.txt` with each bundled package's licence and notices,
  served by the interface and linked from the settings menu, as MIT, BSD and Apache ask
  (the published images carried none). The menu also offers **Source code**, as the AGPL
  asks of whoever runs a changed version for others: `NUXT_PUBLIC_SOURCE_URL` (Helm
  `frontend.publicSourceUrl`) points it at theirs. The website does the same.
- **The mark draws itself when a page loads**: about 0.6 s, once, on a full load and never
  on a change of page, in CSS; with reduced motion it is simply there. In the app and on
  the website.
- **The documentation in sections, with pictures**: Capabilities, Sources, Connections,
  Integrations, Security & governance and Concepts, a page per source, connection and
  capability, on the website with a sidebar that folds; 56 screenshots and 7 GIFs taken
  from the running application on the sample data, and worked examples tried on a real
  installation. Existing pages keep their addresses.
- **The sample data on kind**: step 13 of the kind guide runs the sample databases in
  `tabularia-deps`, behind a network policy (`infrastructure/kind/samples.yaml`), and
  builds the `Sample` folder through the gateway; run again, it duplicates nothing and
  adds what a new release brings. Guide: docs/deploy/kind.md.
- **Fixed: a join wrote a wrongly named column on ClickHouse before 25.3, and a full join
  made up rows on Polars.** On the external ClickHouse engine before 25.3 (24.x
  included), a join on a key of two integer types (Int32 and UInt32, as PostgreSQL and
  ClickHouse sources give) named the key column `l.k` instead of `k`: a run wrote it so
  into its datasource or table, a rename of it was ignored, and a step reading `k`
  afterwards failed (the sample flow «Customer Segments by Region (RFM)» did). Every
  column of a join now carries its alias. **Upgrade note:** what was written is not
  touched; a flow that wrote `l.k` writes `k` at its next run, so whatever reads `l.k`
  from its output (a view, a report, a query of your own, an Output appending to that
  table) has to read `k`. The engine's step cache starts over under a new name
  (`clickhouse.2`): each chain is worked out once more, and the old copies expire. On
  Polars, a full join on keys of two integer types declared the left's type on a wider
  column: **a pivot after it made up rows**, and sort, group by, unique and fill null
  failed. Both sides are widened first.
- **Fixed (security): SQL on the catalog could read any file of the worker.** Polars
  took `"read_csv"(…)` written in quotes, or with a comment before the parenthesis, past
  the check, in a flow's SQL node as anywhere SQL runs on the catalog; chDB's
  `file('/path')` was stopped only by a bug of an older sqlglot. Both names are now
  refused wherever they appear.
- **Fixed (security): a calculated column could read any file of the bucket or the worker on
  DuckDB.** When the check of a compute expression could not parse it, it fell back on a
  list of words that missed `read_*` and `PIVOT`: an expression such as `(PIVOT
  read_parquet('s3a://…') …)` read objects outside the folders one may see, from an editor
  preview with VIEW alone. An expression the check cannot read is now refused, on every
  engine. Found by the audit of the observer role for a public demo.
- **A cap on the exports one person has running at once**: `EXPORT__MAX_RUNNING_PER_PERSON`
  (3 by default, also in Administration → Settings). Exports, SQL scripts' results,
  reports and dashboards rendered share the queue of the flows' runs, and one person —
  or a demo's shared guest — could hold all of it for an hour. The interface past the cap
  asks to wait; code (the REST API with a token, a notebook's `tabularia.report()`) waits
  for its turn instead of failing.
- **Fixed (security): SQL on a database connection could write.** It runs inside `SELECT
  * FROM (…)`, which refuses a statement that is not a query, but a function the query
  calls could still write: on PostgreSQL a plain `SELECT wipe()` deleted the rows, through
  a SQL datasource (and the new SQL scripts and reports). On PostgreSQL, MySQL and MariaDB
  it now runs in a read-only transaction the query cannot turn back. The barrier stays a
  read-only database user on the connection, as the guides say; on ClickHouse, Trino,
  Oracle and SQL Server it is the only one.
- **Fixed: a saved Python or R script could publish data that broke a blocking data
  contract.** The contract is now checked before the datasource is replaced, as for
  flows, refreshes and SQL scripts, and the refusal goes into the contract's history.
- **Fixed: two SQL nodes in a row failed on ClickHouse 24.8** («Unknown table expression
  identifier 'self'»): each level now names its CTEs apart, and nothing else of the
  author's SQL is rewritten.
- **Fixed: a `--` comment on the last line of a database SQL datasource** swallowed the
  closing parenthesis Tabularia puts around the query.
- **Fixed: an Output into an existing PostgreSQL table with other column types**
  (INTEGER, NUMERIC…) failed; it now writes, times in UTC.
- **Fixed: two saves at once of a flow, a data contract, a saved script or an environment
  answered 500**: they now take their turn. A user or a group created twice at once is a
  409, not a 500.
- **Fixed in the lineage:** a Pushmail cell or an Output's email lost its summary (no
  inputs, no email, the group's job empty, the cell's name gone from Runs); email
  addresses could reach the error messages of OpenLineage events; a flow group's events
  read the folders once (184 queries became 74).
- **Fixed: a long turn of the AI assistant stopped half way**, saying to narrow the
  question. A turn that builds reads its context at every round, mostly from the
  provider's cache at a tenth of the price, and the cap of 400,000 input tokens counted
  all of it: it stopped at $0.15 to $0.23 of a $0.50 ceiling, and each retry paid as much
  again. `AI__MAX_INPUT_TOKENS_PER_TURN` now counts what is not read from the cache; the
  spending ceilings stand for the rest.
- **Fixed: the assistant's tables showed a sum's binary noise** (1411085.7500000007): they
  read 1,411,085.75, with the exact value in the cell's tooltip and in the file; and the
  model no longer writes «$» on amounts nothing says are dollars.
- **Fixed:** «Test connection» of an SMTP connection not saved yet tried STARTTLS whatever
  the form said; a flow's run said `"engine": null`; `/auth/me` said `is_service: false`
  for a service account.
- **Fixed in the interface:** the palette lost the Script or Container node after a
  reload (5 reloads in 12 on kind); the widths a page gives its lists were ignored (the
  Viewer's pickers took the whole column); a click on Duplicate also opened the row; a
  saved script's Create, clicked before its environment had loaded, was refused; the
  privacy notice's placeholder was swallowed by the translations; refused sign-ins and
  «(disattivato)» were written in Italian in the audit log; the sample flows drew each
  edge out of a source as a loop (folders seeded before keep it until seeded again); the
  Grafana dashboard is in English, named «Tabularia — Overview».
- **Fixed (Helm chart): the AI limits and the AI comment's settings applied only with
  `ai.enabled`.** `ai.max*`, `ai.comment*Seconds` and `ai.commentModel` reached the
  gateway only with the switch of the endpoint given in the values: with the providers
  added from Administration → AI models they were ignored without a word, and the code's
  defaults applied. Only the endpoint's address, key and default model stay behind it.
- **The code is in English throughout**: comments, identifiers, log lines, OpenAPI
  descriptions and the metrics' help. Nothing that crosses a service boundary changed
  (routes, JSON fields, Celery tasks, Valkey keys, variables, metric names), and a
  translation test in the CI checks the interface's five languages.

## 1.2.2 «Appio» — 2026-10-25

- **Administration → Settings holds every setting an administrator may own**, about a
  hundred instead of fourteen, in a box per component (Gateway, Kubernetes, Engine) with
  a search: sign-in and sessions, single sign-on, orchestration and schedules, history
  kept, webhooks, the AI assistant's limits and budget, dbt export, uploads, backups'
  timeout, monitoring, OpenLineage, the Kubernetes calls, scripts, image builds and
  Container nodes, the workers' recycling and memory, the embedded engines, the caps of
  SFTP, S3 folders, HTTP APIs and placeholders. Most apply within ten seconds on every
  process, gateway and orchestrator replicas included. The ones read only when a process
  starts carry a restart icon; a banner lists the components still running a previous
  value and, on Kubernetes, restarts their pods one at a time through the eviction API
  (Helm `settingsRollout.enabled`, on by default; the chart grants reading and evicting
  the release's pods, not changing its Deployments); on Docker Compose it names the
  services to restart. Addresses, credentials, the switches tied to the cluster and the
  audit log's retention stay in the environment, on purpose. Constraints between
  settings are checked (heartbeat and dead-after, executions and database pool, the
  run's lost threshold and the engine's hard limit, both ways). Schema revision 0022
  adds two empty tables and a column. Guide: docs/engine-settings.md.
- **Fixed: `helm rollback` to the previous release stopped half way.** The `migrate` step
  of the older release found a database revision it did not know and every new gateway
  and orchestrator pod stayed in `Init:CrashLoopBackOff`, while the other components had
  already gone back. From this release on, a database newer than the code is left as it
  is, with a warning, and the rollback completes. **Upgrade note:** 1.2.1 and earlier
  still stop that way: to go back from 1.2.2 to 1.2.1, restore the backup taken before
  the upgrade (docs/deploy/upgrading.md, tried on kind).
- **Fixed (Helm chart): with `clusterView` and `settingsRollout` off, the backups never
  ran.** Without a service account token the gateway took the cluster for Docker Compose:
  the nightly backup and «Back up now» stayed off. It now knows a Kubernetes pod by
  `KUBERNETES_SERVICE_HOST`, which Kubernetes always sets.
- **Fixed (Helm chart): the scripts' or the Container nodes' namespace set to the
  release's own, with `blockTabularia: false`, gave the gateway rights on the release's
  Secret.** That namespace is now refused whatever `blockTabularia` says, and so are two
  user-code namespaces with the same name. `extraEnv` refuses too the names the chart sets
  container by container (`APP__GATEWAY_THREADS`, `CELERY__WORKER_CONCURRENCY`, …),
  which silently covered the value given there.
- **Fixed: after restoring a backup, no backup could be made for over an hour.** A
  backup is taken while its own run is marked in the database, so the restored database
  said a backup was running, on a process long gone: «Back up now» was refused and the
  nightly one skipped until that claim aged past the longest a backup may take. A running
  backup now writes a heartbeat; a claim without one for two minutes is ignored.
- **Fixed: a database password with «@», «/», «%» or a space stopped the gateway**: it
  read the part after the «@» as the host. User and password are now escaped in the
  address, for the backups' `pg_dump` too.
- **The restore of a backup in the upgrade guide is all or nothing** (`--single-transaction
  --exit-on-error`), and says what to look at before starting the release again: a restore
  stopped half way left a database the release would have set up as a new installation.
- **Fixed: with PostgreSQL not answering, the sign-in and every page answered a bare
  «Internal Server Error».** They now answer 503, «The database is not answering».
- **An assistant for scripts**, beside the code of a Script node or a saved script
  (where an AI assistant is configured): it writes and fixes Python and R for the
  script's environment, proposes whole files that are applied only when the user says
  so (one change, Ctrl+Z takes it back), and «Explain and fix the last error» starts
  from a failed run. No data reaches the model: the code, the environment and its
  packages, the names of the variables and of the inputs' columns, and only the error
  part of a failed run's log. The editor of a saved script now shows its latest run
  too, with the line it stopped at.
- **The Refresh datasource and Run flow nodes are no longer offered in the editor**: a
  flow group does the same, in steps (refreshes, flows, scripts, images, Pushmail).
  Flows saved with them keep running and scheduling as before; selecting one of these
  nodes says where to go instead.
- **Pushmail, a new cell of the flow groups**: one email through an SMTP connection
  with one `.xlsx` per datasource (up to 20), To and Cc, a subject and file names with
  the date placeholders, and the rows at most of each datasource; a datasource with
  more sends its first rows and the email says so. Several datasources, or a big one,
  bring a warning to ask the administrators how large a message the SMTP relay takes;
  more than 15 MB of files is never sent. CONNECT on the connection, the allowed
  domains and VIEW on the datasources are checked when the group is saved and again
  when it runs; every email is audited. Guide: docs/pushmail.md.
- **SharePoint reads CSV files too**, not only Excel: the datasource has a format —
  Excel and CSV by each file's extension (the default), Excel only, CSV only — and the
  CSV options of the SFTP datasource (separator, encoding, header); the sheet is now
  optional (empty = the first). One table can stack workbooks and CSV files, united by
  column name. Datasources saved before keep reading Excel files only, so a `Budget/*`
  of theirs does not start taking the CSV files beside the workbooks. The connection
  type is called «SharePoint» (it was «SharePoint (Excel)»).
- **The sheet of an Excel file is chosen, no longer always the first.** Uploading a
  workbook with several sheets in the editor opens a window that lists them (the hidden
  ones marked): every sheet ticked becomes a source on the canvas, and the source shows
  its sheet. Without a choice the first *visible* sheet is read (before, a hidden first
  sheet was). An empty or missing sheet is refused saying so. In the SharePoint, SFTP and
  «S3 folder» datasources, «Check the files» now lists the sheets of the first workbook
  found, and the sheet is picked from that list instead of typed; for SFTP and S3 «the
  first sheet» names which one it is.
- **The Sort node sorts on several columns, a direction each**: the first column decides,
  the next ones break the ties (region ascending, then amount descending). In the editor a
  row per column, with ascending/descending, arrows to change which decides first, and «+
  add a column»; the node's label shows the direction of each. Same order on every engine
  and in the dbt export (before, DuckDB, the ClickHouse engines and BigQuery applied the
  first direction to every column of a list). Flows saved before, one column with one
  yes/no, open and run as they did. The AI assistant writes the new form too.
- **Fixed: on ClickHouse (external, or chDB) every filter on a date-time failed.** The
  editor's calendar sends `2024-01-15T10:30`, without seconds, and ClickHouse reads a
  DateTime only with them («Cannot parse time component of DateTime»). The value is now
  written in full for a date-time column; a text column keeps it as it is. A value that is
  not a date (`15/01/2024`) is refused in the same words on every engine, not with the
  database's error and the query in it.
- **Fixed: the filter «contains» on Polars read the value as a regular expression** (also
  in a source node's filters): «Speck+Brie» found nothing and a run published an empty
  datasource, «1.5» found «105» too, «Vino (» was an error. The text as written now, as on
  the other engines.
- **Fixed (DuckDB): a pivot with «distinct count» counted every row**; **«first», «last»
  and «Unique» took any row of the group** on large data (DuckDB aggregates in parallel),
  where Polars took the first: both now take the first row in the data's order (Polars'
  «Unique» kept any too).
- **Fixed: a union «identical schemas» of two inputs with the same columns in another order
  swapped them without a word on DuckDB and ClickHouse** (the products' names in the ids).
  Columns are now put together by name on every engine; inputs with other columns or types
  are refused, saying which.
- **Fixed: a CSV saved by Excel in Italian (or French, German, Spanish) uploaded from the
  editor**: `;`-separated, it answered 500; with decimal commas, the prices stayed text and a
  conversion emptied them; in Windows-1252, «Città» came as «Citt�». The separator, the
  decimal comma (thousands grouped by dots too: «1.500» is fifteen hundred, not 1.5) and the
  encoding are now read from the file; codes such as postcodes, and columns given a type
  by hand, are left as they are.
  A column whose type changes after the first 10,000 rows no longer answers 500: the types
  are guessed again on the whole file. Any CSV the reader cannot read is refused saying
  why; spaces around the headers go, as for the SFTP and S3 datasources.
- **Fixed: a division by zero showed as an empty cell in the preview** (a missing value that
  «is null» did not find); it shows inf or NaN.
- **Fixed: converting text to yes/no failed on Polars, read «true» as empty on
  ClickHouse, and «1» or «yes» as empty on BigQuery**: true/t/1/yes/y and false/f/0/no/n
  on every engine, anything else empty.
- **Fixed: Ctrl+S in the flow editor, with the cursor still in a field of the node's panel,
  saved the value from before the one just typed**, said «saved», and the change was lost at
  the next reload. The field now gives its value first.
- **Fixed in the interface:** the chart of the Viewer and of the editor's preview stayed blank
  with its axes chosen, until a control changed; a saved view now keeps its chart (the tab and
  the axes); changes in Administration → Settings not saved are asked about before going to
  another section or page; the Viewer says when it shows the first rows only; thirty-one
  actions of the audit log showed as raw keys; the runs' status was in English in every
  language, and so was a wrong sign-in; «+ Operation» put the new node off the canvas;
  a node just added showed a red error instead of a hint; the editor's way back went to
  All folders instead of the flow's; the code editor of a saved script spoke of a node and
  a flow; the pages Runs, Connections and Viewer, and the Explore's path, were wider than a
  phone; the page kept asking every few seconds for a memory reading the installation does
  not have (on Kubernetes). A few texts in Italian, French, German and Spanish too.
- **Fixed: about twenty-five texts of the Explore page were in English in French, German
  and Spanish** (the search, New, the empty folder, the path).
- **Fixed: an orchestrator that stopped left the flow's steps writing.** A `helm
  upgrade`, a restart from Administration → Settings, an eviction or an OOM closed the
  flow as interrupted, but its Output or refresh already with a worker went on, and the
  flow could start again at once on top of it (the same rows twice in an append Output).
  The steps still open of an interrupted flow are now stopped with it: their engine tasks
  revoked, the Jobs of Script and Container nodes deleted. After a database outage the
  orphans' sweep waits until every live orchestrator has beaten again, and never closes
  what its own process runs. A step the engine finished meanwhile keeps its outcome: a
  refresh's new data is swapped in, an Output published.
- **Fixed: a worker killed mid-run left its runs «running» for an hour,** then failed them
  with «Timeout… raise the limit». On cgroup v2 an OOM kills the whole container, and an
  evicted pod or a lost node write nothing either. The engine now tells such a task from
  a running one by the worker's own record and fails it within seconds (the same pod's
  container started again) or about a minute (the pod gone), saying the worker stopped.
  A worker stopping gracefully (an upgrade, a drain, a scale-in) keeps its record until
  its runs end: they finish, and are not called lost.
- **Fixed: one failed answer of the Kubernetes API failed a Script or Container node,**
  ignored its retries and deleted a Job running fine (a 503 during a control plane
  upgrade, a 429). It is asked again at the next look; a log the cluster cannot give (the
  Pod's node lost) no longer fails the node either. A Pod the cluster takes away (a drained
  node), a container that cannot be created and a Pod never scheduled are now said to be,
  as is a script or container out of memory, with its limit, instead of «exit code 137».
  Two Container nodes of one registry at once no longer fail on its pull Secret (409); an
  image build or «Try in the cluster» the cluster refuses (Pod Security, a quota) fails at
  once saying why, instead of after an hour; a build killed at its memory says so.
- **Fixed: an editor's trial still running could be closed as an orphan** when its input
  waited long in the workers' queue, and one whose gateway pod went stayed «running» for
  half an hour. Trials now beat on their own run: a live one is never closed, a dead one
  within two minutes. A run closed meanwhile keeps its outcome.
- **Fixed: with two gateway replicas, a setting just saved could show «not applied»** for
  up to ten seconds, on the page served by the other replica. The page now puts in force
  the values it reads.
- **Fixed (Helm chart): with Helm 4, every `helm upgrade` failed once the workers'
  autoscaling bounds had been changed from Administration → Workers** (a server-side
  apply conflict on `maxReplicas`, the upgrade stopped half way). The chart now renders
  the bounds the panel set.
- **Helm chart: the gateway and the engine stop gracefully.** They wait 5 s for the Service
  to drop them, then finish the requests in flight within a 300 s grace period
  (`gateway.terminationGracePeriodSeconds`, `engineApi.terminationGracePeriodSeconds`): an
  upgrade or a scale-in no longer answers 500 or 502 to the requests caught in between
  (tried on kind: none of 2,791 requests failed while both rolled). Their probes answer on
  the event loop and wait 5 s, so a busy gateway is not restarted as a dead one; the
  gateway's database connections time out and keep alive. An engine that does not answer
  is a 503 that says so, not a 500.
- **Fixed: DuckDB took the processes per worker from the environment, not from
  Administration → Workers:** a pool grown from the panel gave each process a share of
  memory meant for fewer, and the kernel killed the container. It also spills within the
  pod's `/tmp` now (`TMP_SIZE_LIMIT`, set by the chart), past which the kubelet evicts
  the pod; its CPUs are read on cgroup v1 too.
- **Fixed:** a backup stopped by its orchestrator's shutdown is recorded as failed (it
  vanished, and the night's backup was skipped in silence); the engine's API empties its
  temporary directory when its container starts again in the same pod; the SIEM export
  and the workers' scaling no longer share a database lock, nor a flow group's queue and
  a datasource's refresh; a flow group's parallel Container cells each link their own
  run; a failed attempt's output is deleted before the next one; «Try in the cluster»
  answers within 270 s, under the ingress' 300 s, saying when a large image is still
  downloading.
- **Documented:** one installation per Redis database, one release per namespace, the
  workers' grace period above the tasks' hard limit (the panel cannot check the chart),
  KEDA's `cooldownPeriod`.
- **Fixed: a failed task could show the error as Python's own words**
  (`<class 'botocore.exceptions.EndpointConnectionError'>(…)`); it now reads as a sentence,
  «The object storage is not answering: …» for the storage.
- **Fixed: about fifty texts of the administration panel were in English in French,
  German and Spanish** (users, groups, banners, engines).
- **Fixed: the space bar typed nothing in the code editor of the Script node on Chrome
  and Edge.** The editor takes the text through the browser's EditContext there, an
  element the flow canvas did not recognise as a text field, and the canvas kept the
  space for itself (hold space to pan). The keys typed in the code editor now stay
  there, on every browser.
- **Fixed (Helm chart): the scripts and the containers could reach Tabularia's own
  namespace.** The policy the design promised was never written: the code of a Script or
  Container node, the trials and the image builds could reach the database, the broker,
  the storage of the release and the cloud metadata addresses. Their namespaces now get a
  NetworkPolicy (`scripts.blockTabularia`, `containers.blockTabularia`, on by default):
  the internet and the other namespaces stay open, Tabularia's and the metadata do not,
  and nothing reaches into them. Private networks outside the cluster are opened with
  `networkPolicy.userCodePrivateCIDRs`: **before upgrading, list there the registry the
  image builds push to when its address is private** (see the chart's README,
  Upgrades). The policy needs a network plugin that enforces egress rules (Calico,
  Cilium). The guides' dependencies (`infrastructure/minikube/dependencies.yaml`) now
  let only Tabularia's namespace reach their database and queue.
- **Fixed (Helm chart): a link-local range such as a node-local DNS cache
  (`169.254.20.10/32`) in `networkPolicy.egressCIDRs` made a policy the cluster
  refused.** The metadata address is cut only out of the ranges that hold it; listing
  it alone is refused. The scripts' or containers' namespaces set to the release's own
  are refused too: their policy would cut Tabularia off.
- **Fixed: Ctrl+X in the code editor cut the Script node off the flow (Chrome, Edge).**
  The flow editor's shortcuts (cut, copy, paste, undo, delete, duplicate) now leave alone
  the code editor and every dialog, on every browser; Ctrl+S saves what was typed in the
  last moment too.
- **Fixed: an editor's «Run» of a Script or Container node could stay open for ever**
  when the gateway running it stopped. It is closed saying so, and the next «Run» starts
  a new one.
- **Fixed (Helm chart): the gateway, which answers the internet, could create Jobs in the
  image builds' `privileged` namespace.** The orchestrator, which alone runs the builds,
  now has a service account of its own (`<release>-orchestrator`), the only one that may
  create them; the gateway's may still read and delete them.
- **Fixed: a successful image build could end as failed** when the Kubernetes API did not
  answer right between the build and its check. The check's Job is created before the
  build's is deleted, and the next round goes on.
- **Fixed: the dbt export refused a flow whose email Output sends what a Script or
  Container node writes.** An email has no model: the export goes on, with a note.
- **Faster: the editor's previews of Script and Container nodes** read two runs per node,
  instead of the flow's last 500 with their logs.
- **Docker Compose: scripting and containers show as unavailable**, greyed out with the
  reason (they need Kubernetes, with the feature on in the chart), in Administration, in the palette, in Explore and on the
  nodes of a flow that came from a cluster; such a flow is saved as it is.
- **Fixed in the flow editor:** the preview of a join whose right branch reads a Script
  node; an observer could change a Script or Container node's panel; a failed «Run»
  hid its log; the tags of a Container node were cleared at every change; a dialog
  opened at once ignored Esc.
- **Saved scripts (Kubernetes).** A Python or R script becomes an object of a folder,
  next to flows and views (**Explore → New → Script**), with the code editor of the
  Script node and its **versions** (every save that changes it is one; an older one can
  be looked at and restored). It **reads datasources** declared as its inputs, each by
  an alias (`TABULARIA_INPUT_<ALIAS>`, and `TABULARIA_INPUTS` with the real names and
  folders, so two datasources with the same name stay apart; a refresh changes nothing
  for the script), may leave an **output** shown at the end of the run and, when asked,
  **published as a datasource**. It runs on its own (**Run** on its page, followed to its
  end with its log and the first rows of its output), **on a schedule**, as a **cell of a
  flow group**, and from any flow's **Script node by reference**: fixed once, every flow
  runs the new version. Whoever lacks VIEW on its folder or the use of its environment
  does not see it at all; every run checks again, with the runner's authority, each
  input and the publish folder; a change by someone else that makes it reach more
  switches off the schedules that run it. Migrations 0019 and 0020
  ([Python and R in flows](docs/scripting.md#saved-scripts)).
- **The Scripting tab**, for whoever may use a scripting environment or a container
  registry: their saved scripts with their last run and schedule, their environments
  with packages and variables, their registries with images and variables. The
  **Lineage** shows saved scripts: what they read, what they publish, the flows that run
  them.
- **Container images, guided.** The Container node reads the chosen image's own
  configuration from the registry: what it runs by default, its platforms, its build
  date, size and labels; one click copies its command, or adds a variable it declares.
  A **flow group** can run an image as a **Container cell**, a step of its own
  ([The Container node](docs/container-node.md#in-a-flow-group)).
- **Faster: a short step is seen ending sooner.** Tabularia looked at a running step
  (a Script or Container Job, an engine run, a refresh) at a fixed interval, and the
  interface at another: a one-second script was seen ending after nine to eleven
  seconds. It now looks soon at first, then every second for half a minute, then at the
  interval set (`ORCHESTRATOR__POLL_INTERVAL_SECONDS`, `SCRIPTS__POLL_SECONDS`,
  `CONTAINERS__POLL_SECONDS`, now a ceiling); the same script is seen ending in four to
  six seconds.
- **Administration → Cluster (Kubernetes).** What Tabularia has running, refreshed every
  three seconds: the pods of the release and of the users' code (scripts, their trials,
  image builds, containers), their state with the reason a container waits or died
  (CrashLoopBackOff, ImagePullBackOff, OOMKilled…), restarts, age, node, CPU and memory
  against their limits (with metrics-server), and the warning events; a script's or a
  container's Job links to the flow, saved script or group that started it. Read at a
  glance: one bar of every pod by state; a map with a row per node of the cluster and a
  tile per pod on it (a square for Tabularia's, a circle for a script or a container; the
  pods not on a node yet apart), each leading to its row; the pods grouped by component
  ("2 of 2 ready"), with the last minute of CPU drawn from the page's own readings and
  memory against the limit; a row lights up for a moment when its pod changes state. A
  pod per block at phone width. Read-only, for administrators and observers
  (`clusterView.enabled` in the chart, on by default: read rights on pods, events and pod
  metrics in those namespaces only).
- **The database stops growing with history.** Every hour the orchestrators keep the
  latest 100 data contract reports per datasource (`ORCHESTRATOR__CONTRACT_RESULTS_KEPT`;
  a report whose notice is still to be sent always stays), the latest 50 versions of a
  flow and of a saved script (`ORCHESTRATOR__VERSIONS_KEPT`; the one in use always), and
  delete the assistant's conversations untouched for 90 days
  (`ORCHESTRATOR__AI_CHAT_RETENTION_DAYS`; the spending ledger stays). 0 keeps everything
  of that kind. A pass that removed something ends with `VACUUM (ANALYZE)` of the tables
  it touched: Postgres does not reuse the space of deleted or rewritten rows until a
  vacuum passes, and this one does not block the application.
- **Runs keep their logs for 30 days** (`ORCHESTRATOR__LOG_RETENTION_DAYS`,
  `orchestrator.logRetentionDays` in the chart; 0 keeps them for ever). A run kept what
  a Script or Container node printed (up to 256 KB) and the engine's full traceback of a
  failure for ever: a chatty container scheduled every five minutes added tens of
  gigabytes a year to the database. Past the window the orchestrator empties them, older
  runs included on its first pass; the runs stay, with their outcome, short error,
  timings, attempts and exit code, and say that their log was removed.
- **Fixed: single sign-on with Keycloak failing in company setups.** Reproduced on
  minikube with Keycloak behind the chart's ingress:
  - **a second sign-in started meanwhile broke the first.** A double click, another tab
    or the Back button replaced the only transaction cookie, and the first one came back
    as `state_mismatch`. Each sign-in now has its own cookie;
  - **clocks a fraction of a second apart refused the tokens.** An id_token from a
    Keycloak whose clock is ahead, or a transaction or session token signed by another
    gateway replica, was "not yet valid": with someone already signed in to Keycloak the
    round trip takes less than that. A minute of tolerance, as the identity providers
    allow;
  - **a sign-in started on http with an https redirect URI lost its cookie**: `Secure` now
    follows the browser's scheme, as the session's cookie already did;
  - **`tx_missing` said nothing useful.** The gateway logs the address the sign-in
    started at and the redirect URI's when they differ, and the login page tells the
    person what to do for the common codes, in the five languages.
- **Fixed: single sign-on with an identity provider whose certificate a company's own
  authority signed.** The gateway trusted the public authorities only: every sign-in
  failed with `idp_unreachable`. `oidc.caCert` (the authority's certificate) or
  `oidc.caConfigMap` (an existing ConfigMap, a trust-manager bundle) now gives it,
  besides the public ones, for every call to the provider (`OIDC__CA_FILE`); a
  certificate not trusted has a code of its own, `idp_untrusted`, which names the host
  in the log and tells the person to call their administrator. Whoever cannot have the
  authority may accept the certificate unchecked with `OIDC__VERIFY_TLS=false`
  (`oidc.verifyTls`): the installer's choice, explained with its risk in the Keycloak
  guide and logged at every start. Reproduced and tried on
  minikube with Keycloak behind such a certificate.
- **A guide to single sign-on with Keycloak** ([docs/sso-keycloak.md](docs/sso-keycloak.md)), on
  the website too: the client in Keycloak, groups or roles, the chart's values, the
  checks, and what each error code means. Every step run against Keycloak 26 with the
  chart. The website's menu also lists the upgrade guide.
- **SSO groups from any part of the token.** `OIDC__GROUPS_CLAIM` (`oidc.groupsClaim`)
  takes a path as it appears in the token's JSON — `realm_access.roles`,
  `resource_access.<client id>.roles` for Keycloak's realm and client roles, a client id
  with dots included — and several sources comma-separated, joined. A path the id_token
  does not carry is read from the access token, where Keycloak puts the roles by default
  (signature, issuer, expiry and person checked), then from userinfo. Tried on minikube
  with Keycloak 26.
- **The audit of an SSO sign-in says when the token carried none of the group claims.**
  Keycloak and Entra leave the claim out for a person in no group, so it counts as no
  groups: administrator rights and memberships go (with `OIDC__AUTHORITATIVE`, the
  default). A claim name set wrong in Administration → Settings looks the same, and now
  the audit and the log name the missing claim; the local administrator can still sign in.
- **Automatic backups of the database.** Every night at 03:00 an orchestrator runs
  `pg_dump` of Tabularia's database and streams it to the engine, which stores it in the
  object storage — by default Tabularia's bucket under `backups/postgres/`; a bucket of
  their own (`BACKUP__BUCKET`, `backup.bucket` in the chart) is advised in production —
  and keeps the latest 14. **Administration → Backups** changes the schedule, the number
  kept and whether it runs, without a restart; «Back up now» makes one at once; the
  backups are listed and an administrator downloads them (each download is in the audit
  log, and so is each backup, failed or not). Nothing is written on the orchestrator's
  disk. The gateway image now carries `pg_dump` and `pg_restore` of PostgreSQL 14 to 18
  (5 MB): a backup is made with the server's own version, so the server's own
  `pg_restore` reads it. Migration 0021 adds the table of the settings. Kubernetes only: on
  Docker Compose the section is greyed out, with the reason, like scripting and containers.
- **A guide to upgrading on Kubernetes and minikube** ([docs/deploy/upgrading.md](docs/deploy/upgrading.md)):
  what an upgrade keeps (PostgreSQL and its volume, the bucket, the secrets), how the
  `migrate` init container moves the schema while the previous pods keep serving, the
  order in which the pods roll, how to back up and check, and the way back — `helm
  rollback` one release, a restore further. Every command was run on minikube. The
  migration command (`python -m app.db.migra`) now speaks English.
- **Fixed: the Lineage page failed** as soon as the graph held a datasource or a flow
  the reader cannot read, or one deleted since.
- **Fixed: «Run» of a Script or Container node right after a change ran the flow as
  saved before it** (within a third of a second). The change is saved first.

## 1.2.1 «Appio» — 2026-10-21

Still «Appio». On Kubernetes, flows run code outside Tabularia: Python and R written in
the editor, in environments an administrator builds (the Script node), and images of
your own from your container registries (the Container node), each with access given
by group or user in the administration panel. A flow that uses what one may not use
does not open. The chart was tried on a three-node cluster with enforced network
policies and Pod Security, as a company runs it, and two guides come with it: minikube
to try Tabularia on your own computer, kind for a company-like cluster on one. The
Compose stack starts with three commands and nothing to configure.

- **Try it with three commands and nothing to configure.** `git clone`, `cd
  Tabularia/infrastructure`, `docker compose up -d`: no `.env`, no key to generate, no
  password to choose in a file. The Compose stack creates the key that encrypts the
  connection passwords at the first start, in a `keys` volume every service shares
  (`SECURITY__KEYS_DIR`; created once even when the services start together, readable by
  them only), and the sign-in page creates the first administrator while the
  installation has no account (`AUTH__FIRST_RUN_SETUP`; the stack answers on 127.0.0.1
  only, never in production, closed for good once any account exists, audited). The
  sample data is part of the stack: its container waits for that administrator and
  signs in with a start-up token the gateway leaves in the same volume (`POST
  /auth/bootstrap`), so the `Sample` folder appears a couple of minutes after the first
  sign-in. A key or a password set in `.env` still wins; on Kubernetes nothing changes
  (the chart sets both). **Upgrade note:** back the `keys` volume up with the database
  (the guide's backup step now includes it); an existing `.env` with its key keeps
  working as it is. To leave the sample data out: `docker compose up -d --scale
  sampledb-init=0 --scale sampledb-postgres=0 --scale sampledb-clickhouse=0`.
- **Fixed: the gateway never became healthy on a machine with images built before the
  `keys` volume** (*SECURITY__KEYS_DIR must be writable by the services*). `docker compose
  up -d` keeps images it already has; one without the keys directory left the new volume
  to root. A one-shot `keys-init` container now gives the volume to the services before
  any of them starts, whatever image or container mounts it first.

- **The Container node (Kubernetes)** — a step of a flow that runs an image of yours, as
  a Kubernetes Job ([docs/container-node.md](docs/container-node.md)): a registry, an
  image and a tag among those granted to you (the tags read from the registry), the
  command and arguments (or the image's own), variables, CPU and memory within the
  installation's limits (`containers.limits`), timeout and retries. The tag is resolved
  to its digest when the run starts and every attempt runs that digest; the registry's
  pull Secret is written right before the Pod needs it; the registry's variables (secret
  ones through a Secret) and the node's are in its environment. Input and output are
  optional, through the scripts bucket, as on the Script node; a node with neither gets
  no bucket credentials. The Pod runs at the `baseline` Pod Security level, without a
  service account token. A failure stops the flow; **Run** in the panel tries the saved
  node on the sample in the trials' namespace, and its output previews the nodes after
  it; **Runs** shows the image by digest, the command, the exit code and the log. A
  schedule set by someone else is switched off when the image, command or variables
  change; the dbt export refuses an output that reads what a Container node writes.
- **Container registries (Kubernetes)** — Administration → Container registries, where
  the images of the Container node come from
  ([docs/container-registries.md](docs/container-registries.md)). An administrator
  defines each registry: its address, HTTPS checked against the public authorities or
  your company's authority (PEM), HTTP for an internal registry, or a certificate not
  checked for a test one (recorded in the audit); a user and a password or token,
  encrypted and never read back; the repositories whose images may run (`team/forecast`,
  `team/*`, `*`); who may use it, groups or single users, each with all the repositories
  or some of them; variables and secrets every container of it finds. In the flow editor
  only what one may use is shown, and a flow that uses a registry or an image one has no
  access to does not open (nor its versions, copies, runs, schedules or groups of flows):
  Explore, Flows and the search list it greyed out, with a lock and the reason. The same
  now holds for a flow with a Script node of a scripting environment one may not use. **Test** signs in the way the registry asks (a token from its authentication
  service, as Docker Hub, GHCR, GitLab, Harbor and Scaleway do, or Basic), reads an allowed
  repository and keeps the result; a failure says which part to fix. **Try in the
  cluster** checks the nodes instead: a Pod downloads the image by digest and runs
  nothing of it, and a failure is explained (a certificate the nodes do not trust, HTTP,
  credentials refused). The chart creates the containers' namespaces at the `baseline`
  Pod Security level (`containers.namespace`, `containers.trialNamespace` with a quota)
  and Tabularia keeps a pull Secret per registry there. Migration 0018;
  `containers.enabled` in the chart (`CONTAINERS__ENABLED`).
- **A guide to a company-like cluster on one computer**
  ([docs/deploy/kind.md](docs/deploy/kind.md)): kind with three nodes, enforced network
  policies and Pod Security, a private registry with TLS signed by a certificate
  authority of your own and a password, nodes that trust it, PostgreSQL, Valkey and
  MinIO in their own namespace, Tabularia's images copied into the registry (or built
  from a branch), Python and R scripts built and run through it. Every command was run
  as written. `infrastructure/kind/storage.yaml` holds the object storage it applies.
- **Fixed (Helm chart): with `networkPolicy.egressCIDRs` set, the workers could not reach
  a broker or a storage installed in another namespace of the cluster.** The policy
  allowed in-cluster traffic to the release's own namespace only, so the workers timed
  out on Valkey while their pods looked ready. The namespaces of the broker, the storage
  and ClickHouse are now allowed from their Service host names, and
  `networkPolicy.egressNamespaces` lists any other.
- **Scripting on real clusters**, found by running the chart as a company would (three
  nodes, enforced network policies, a registry with its own certificate authority and a
  password):
  - a registry signed by your company's authority: `scripts.registry.caCert` makes the
    builds trust it; before, they failed to push (*x509: certificate signed by unknown
    authority*);
  - an image a node cannot download (refused credentials, an untrusted certificate, an
    image no longer there) now fails the run in about half a minute saying which, instead
    of waiting for the whole timeout and reporting that the script ran too long. A build
    or a check that cannot start, or a push the registry refuses, says why too;
  - each environment image records the architecture it was built for (migration
    0017), and its check and scripts run on nodes of that architecture: on a cluster
    with amd64 and arm64 nodes, a script no longer lands on the other one.
- **A guide to try Tabularia on your own computer with minikube**
  ([docs/deploy/minikube.md](docs/deploy/minikube.md)), for people who do not know
  Kubernetes: Windows, macOS and Linux, every command in full (PowerShell and bash where
  they differ), the data in a bucket of your cloud, optional ClickHouse and Python and R,
  and what to do when a step fails. `infrastructure/minikube/` holds what it applies:
  PostgreSQL and Valkey for one computer, and a settings file to fill in.
- **Fixed (Helm chart): a new key or password in the values was not used until the pods
  restarted by themselves.** The pods carried the ConfigMap's checksum but not the
  Secret's, so `helm upgrade` with a corrected `secrets.*` value left the old one running.
  The pods that read the Secret now roll when it changes; a Secret of your own
  (`existingSecret`) is still yours to roll.

- **Fixed: a run started from the Flows tab kept spinning until the page was reloaded,**
  and its end was never announced. The tab now follows the run it started: the row stops
  when it ends, and a message says whether it succeeded or why it failed. Flows already
  running when the page opened are refreshed quietly until they end.
- **Python and R in flows (Kubernetes): the Script node.** A flow step written in
  Python or R runs as a Kubernetes Job, outside Tabularia, in a scripting environment
  an administrator defined ([docs/scripting.md](docs/scripting.md)).
  - **Scripting environments** (Administration): a language version (Python 3.11–3.14,
    R 4.5–4.6) and a list of packages, built once into an image by a Job (rootless
    BuildKit) and checked by a second one; versions, an earlier one can be put back;
    variables of their own, secret or not, separate from Tabularia's; the groups that
    may use each one. Packages come from PyPI and CRAN (or mirrors), searched from the
    panel, with a warning for a Python version that has no wheel.
  - **The Script node**: its input (an edge in) and output (an edge out) are optional.
    The step before it is written to a bucket kept for the scripts, the script reads
    it with `TABULARIA_INPUT` and writes `TABULARIA_OUTPUT`, which the next nodes
    read; with no edges it simply runs as a step. Several files (modules next to the
    one that runs), retries, a timeout; a failure stops the flow; its run shows the
    attempts, the exit code, the log and the variables it had (secret ones by name).
    **Run** in its panel tries the saved node on the sources' sample in a few seconds,
    and the nodes after a script preview what it wrote last (a trial or the flow's
    run, saying which and whether the code changed since). Trials run in a namespace
    of their own with a ResourceQuota (`scripts.trialQuota`), never among the flows'
    runs; one that does not fit says so at once.
  - **Problems before running**: the code editor underlines what Ruff finds in Python
    (undefined names, syntax errors, unused imports) and the imports the environment
    does not have, when typing pauses, and marks the
    line where the last run stopped, with its log under the code (`SCRIPTS__LINT`).
  - **Image builds** run with their own CPU and memory (`SCRIPTS__BUILD_CPU`,
    `SCRIPTS__BUILD_MEMORY`) and as many compilers as those allow, never as many as
    the node has cores: an R environment with `arrow` and `forecast` no longer runs
    the node out of memory.
  - **dbt export**: a script is not dbt. An Output that reads what a Script node writes,
    however far down, refuses the export and says which; a Script node no exported
    Output reads from is left out, with a note in the project.
  - **The code editor** is Monaco (VS Code's), served by the frontend: the variables
    and the installed packages are listed and inserted with a click, and offered while
    typing, with the public names of each module after its alias.
  - **Safety**: no Tabularia key reaches a Job (the scripts bucket has its own, which
    should not list the bucket), the code may not name the scripts bucket, writing a
    script needs the environment's groups, and someone else's schedule stops when the
    code changes.

  On the chart: `scripts.enabled`, three namespaces of its own (scripts, trials,
  builds) and a service account limited to Jobs, their logs and events, and the code
  and variables they mount. Revisions 0015
  and 0016 add six tables and two nullable columns.

## 1.2.0 «Appio» — 2026-10-18

Third release, still «Appio». New sources: SFTP folders (in and out), HTTP APIs and S3
folders, all with one placeholder language for dates, ranges and file names, in
inputs and outputs alike. Flows run together in flow groups; API tokens, service
accounts and signed webhooks open Tabularia to other systems; the audit log can
stream to Splunk; engine settings and worker processes are set from the
administration panel. The editor gains an assistant, a minimap and a mark on the
steps already in the cache, and DuckDB and chDB read their sources in place. A
closing security round makes the administrator's password required (at least 12
characters, published ones refused), caps uploads, keeps client addresses for a
limited time and sends notices in the recipient's language. Before upgrading read
`docs/deploy/release-checklist.md`: this time the workers go before the gateway, and
`AUTH__ADMIN_PASSWORD` has no default any more.

- **Security closing round for 1.2.0.** **Upgrade note:** `AUTH__ADMIN_PASSWORD` has no
  default any more; the gateway refuses to create the administrator with an empty,
  published (`admin`, the guides' examples) or shorter-than-12-characters password, in
  every environment, and the development Compose refuses to start without one. An
  administrator still holding `admin` from an older release gets the configured password
  at the next start (its sessions close), or the gateway stops and says why;
  `AUTH__ALLOW_KNOWN_ADMIN_PASSWORD=true` keeps a fixed password on a local development
  stack only. **Uploads** have a ceiling, `UPLOAD__MAX_BYTES` (1 GiB, 0 = none): a 413
  before the engine is called, a chunked body cut at the ceiling, and the engine API as
  a second barrier. **Client addresses** are kept `AUDIT__IP_RETENTION_DAYS` (90) and
  then emptied from audit entries, tokens and sessions (the entries stay); deleting an
  account empties its addresses at once. **The client's address** is the one the server
  resolved (uvicorn's `FORWARDED_ALLOW_IPS` / the chart's `gateway.trustedProxies`): a
  forged `X-Forwarded-For` no longer lands in the audit log, sessions or tokens. **Sign-in**
  spends the bcrypt time on unknown emails too (the timing told which accounts exist),
  and one address failing on many accounts is slowed after 30 failures. **SMTP**
  verifies the server's certificate (`SMTP__VERIFY_TLS=false` to opt out for a
  self-signed relay). **API docs** load pinned Swagger UI / ReDoc versions checked by
  hash, under a CSP. Observers no longer read hosts, endpoints, IdP groups or emails in
  audit details, nor colleagues' emails in the editor's presence. SSO never grants or
  removes administrator or observer groups by name (administration only through
  `OIDC__SUPERUSER_GROUP`). Folders, user deletion, datasource moves, group creation
  and job stops are audited. The Helm egress policy accepts `{cidr, except}` and always
  excludes the cloud metadata address; the committed `.gitignore` covers every `.env`.
  **Schedules** keep to their author's rights: a scheduled flow or flow group checks,
  before it starts, everything it will need from its author (RUN on every flow it runs,
  read access to every source, RUN and CONNECT for every refresh, CONNECT on every
  connection it writes to, EDIT where it publishes); a gap fails the run with the
  reason and sends the failure notice. An edit, a version promotion or a move by
  someone else that widens what a flow or group reaches switches its schedule off,
  audited with the reason; adding a cell to a flow group needs RUN on the cell's
  folder. **One refresh per datasource at a time**: the manual refresh, the scheduler
  and a flow's Refresh node queue on a per-datasource lock (a second manual refresh
  gets 409, a scheduled slot is skipped, a flow waits for the running import), and the
  snapshot swap reads the datasource `FOR UPDATE`, so the newer snapshot always wins.

- **The SQL Server driver is no longer in the images** (as in 1.1.1). `mssql-python`
  depends on Microsoft's ODBC driver (`mssql-python-odbc`), proprietary and under a
  licence an AGPL-3.0 image cannot meet, so the published backend images are built
  without it and whoever reads from SQL Server adds it, accepting Microsoft's terms:
  `--build-arg WITH_MSSQL=true` (the new `sqlserver` extra), or a four-line Dockerfile
  on top of the published image, then the Compose or Helm image pointed at that build.
  Without the driver the type stays available, marked «not installed here» in the
  connection form with a link to the guide; a connection can be saved, and testing it,
  listing its tables or importing from it says, in the user's language, that the driver
  is not installed — no other database is affected. The engine reports its optional
  drivers (`GET /db/drivers`, relayed by the gateway at `GET /connections/drivers`).
  The release workflow now checks the licences of every package in the images and
  stops on a proprietary or AGPL-incompatible one; the development stack builds without
  the driver too (`WITH_MSSQL=true docker compose build` to add it). See
  `docs/sqlserver.md`.
- **One placeholder language for inputs and outputs, ranges, and S3 folders as
  datasources.** The placeholders of the API call — `{today}`, `{yesterday}`, `{now}`,
  offsets (`{today-7d}`, `{today-1m}` clamped, `{now-2h}`), `{start_of_month}`,
  `{last_refresh}`, readable (`yyyyMMdd`, `HH:mm`, `'T'`) or strftime formats, `epoch`,
  a time zone, escaped braces — now hold in the folder and glob of the SFTP, SharePoint and new
  S3 datasources, and in the SFTP Output (folder and file name, a dated folder created
  when missing), the S3 Output's key (and the copy's) and the email's subject and
  attachment name, with `{run_id}`, `{flow}` and a time zone on the Output node. The
  SFTP Output's `{date}`, `{datetime}`, `{run_id}`, `{flow}` write the same bytes as
  before; a resolved value never takes a name out of its folder. **Range variables**
  (`day = today-7 .. today step 1d`, the end excluded, `{day_end}` the end of each
  window) make one call or one expansion per value with `_param_<name>` on every row;
  a file missing for a value is skipped and listed on the run, none at all fails the
  refresh; at most `PLACEHOLDERS__MAX_VALUES` (1000) values. The file datasources can
  refresh **appended by key** like the API one. Templates are checked by the engine
  when a datasource is saved and before a run, and every form previews the resolved
  value while typing. The datasource **«S3 folder»** reads the objects of a bucket's
  folder through the S3 connection of the Outputs — CSV, parquet, Excel, NDJSON,
  `_file` and `_file_modified_at`, caps checked on the listing before downloading
  (`S3_SOURCE__MAX_FILE_BYTES`, `__MAX_FILES`, `__MAX_TOTAL_BYTES`, `__MAX_LISTED`),
  nothing outside the bucket and folder — with «Check the files», scheduled refresh,
  OpenLineage (`s3://bucket/folder/glob`) and the dbt export (a seed). Runs keep their
  notes (revision 0012). Braces now always mean a placeholder in those fields; the
  definitions stored before keep their meaning — revision 0013 writes their literal
  braces doubled, as escapes (email subject and attachment name, S3 key and copy key, SFTP
  Output folder, SFTP datasource folder and pattern, SharePoint path; the SFTP file
  name keeps its four old placeholders). An email Output refused at launch stops the
  flow's sequence like a failed send; an S3 copy whose key cannot be resolved is
  skipped and said on the run, never refusing the publish. See `docs/placeholders.md`,
  `docs/s3-datasource.md`.
- **HTTP APIs as datasources.** A connection of type HTTP API (base URL, default
  headers, and an API key in a header or in the query, a bearer token, basic, or
  OAuth2 client credentials with the token kept until it expires and asked again once
  on a 401; the secret encrypted like every other) reaches any REST/JSON API. The
  datasource «API call» makes a GET or POST at each refresh, scheduled too, with
  placeholders resolved in its own time zone — `{today-7d}`, `{today-1m}`, `{now-2h}`,
  `{start_of_month}`, `{last_refresh}`, formats such as `{today:%Y%m%d}` and
  `{now:epoch}` — and list variables that make one call per value, kept in
  `_param_<name>`. The answer (JSON, NDJSON, CSV) becomes a table: a records path, an
  optional JMESPath expression, nested objects as `a.b.c` columns, a list exploded into
  rows, an object keyed by date as one row per key (`_key`); a column with mixed types
  becomes text. Pagination by page, offset, cursor or next link; retries on 429 and
  5xx honouring `Retry-After`; a minimum interval between requests; every limit fails
  the refresh instead of cutting the data (`API__MAX_PAGES`, `API__MAX_CALLS`,
  `API__MAX_ROWS`, `API__MAX_RESPONSE_BYTES`, `API__MAX_TOTAL_BYTES`…). Each refresh
  rebuilds the table, or appends to it by key columns, replacing rows whose key comes
  again. «Try the call» shows the resolved request, the answer and the first rows
  before saving. Credentials and headers go only to the base URL's host — never to
  another host a redirect or a next link points to — and the secret is masked in every
  message, run and trial. In OpenLineage and in the dbt export (a seed). See
  `docs/api-datasource.md`.
- **SFTP connections: files in, files out.** A connection of type SFTP (host, port,
  user, password or private key, encrypted like every other secret) reaches any SSH
  server. The datasource «SFTP folder» reads every file of a folder that matches a
  glob (`vendite_*.csv`) — CSV, parquet, Excel, NDJSON — at each refresh, scheduled
  too, and stacks them into one table where every row says its file in `_file`; files
  that are not machine readable are refused, naming the file, and the files stay on the
  server. An Output node can write the flow's result to the server as CSV, parquet or
  Excel, under a name with `{date}`, `{datetime}`, `{run_id}` and `{flow}`, through a
  temporary name renamed in one step. The server's host key is accepted at the first
  «Test connection», which shows it without sending any credential, and «Accept this
  key», which sends them only to that key; every connection after checks it before
  any credential: a different key is refused until it is accepted again, and each
  acceptance is in the audit log. Caps per file, per refresh and in total
  (`SFTP__MAX_FILE_BYTES`, `SFTP__MAX_FILES`, `SFTP__MAX_TOTAL_BYTES`).
  See `docs/sftp.md`.
- **Error messages in English.** The engine's and the gateway's error messages — under a
  preview, in the run and import history, in toasts, in failure emails, at startup —
  were still in Italian in an otherwise English product: about 550 of them now read in
  English, with the same information and the same placeholders, and the five engines
  word the same error the same way. The dbt export's errors keep their codes, translated
  into the reader's language as before. A run stored earlier with the Italian «flusso già
  in esecuzione» is still recognised as a launch refused, not as a failure.
- **The assistants say, on every message, that they are an AI.** In the data assistant's
  page and in the flow editor's panel each answer is labelled «AI assistant» with the
  model that wrote it and each question as the user's (screen readers hear it too), and
  a notice that stays under the input says it is an AI that can make mistakes and that
  the results must be checked. A downloaded conversation opens with the same notice and
  labels who wrote what. The disclosure dialog before the first question was already
  there; a page read later, or by someone who never saw it, now says it as well
  (EU AI Act, article 50).
- **An assistant in the flow editor.** The right panel gets a second tab, Assistant,
  that builds the flow on the canvas with you: it reads the catalogue as the data
  assistant does, puts datasources on the canvas, adds and changes steps with the
  parameters the node panel shows, and checks each step on a preview of the data (with
  your rights, checked as the editor's previews are), fixing a step that fails before
  going on. What it built comes back as a whole and is applied as one Undo step; it
  never saves, runs or schedules the flow, and if you change the canvas while it works
  its version waits for your go-ahead. The conversation is kept with the flow and
  reopens with it; spending caps and the audit log (`ai.query`, via flow editor) count
  it like the data assistant's. Its disclosure shows only when the tab is first opened.
  Migration 0009 marks the conversations of each assistant.
- **Rename from the Explore.** Flows, flow groups, saved views, datasources and folders
  get a Rename button: the name becomes a field in its row, Enter or leaving the field
  keeps it, Escape gives up, and a name already taken in the folder is refused with
  the field still open. Renaming a datasource does not change the Output nodes that
  write it by name: update them, or their next run creates one with the old name.
- **OpenLineage follows renames and moves.** The folder path is part of the names
  flows and datasources have in a lineage catalog, so renaming or moving a flow, a
  datasource or a folder renamed them there only at their next run, and the old names
  stayed. Now the catalog gets them under their new names at once (datasources with
  the standard `lifecycleStateChange` RENAME facet naming the old one), together with
  the flows that read or write a renamed datasource, and on Marquez the old jobs and
  datasets are deleted through its API. Saving a flow or a folder without changing a
  name sends nothing. Folder and flow names can no longer be blank.
- **Duplicate from the Explore.** Flows, flow groups, saved views, connections and
  datasources get a Duplicate button: the copy lands in the same folder as «name (1)»,
  then «(2)», and a copy of «name (1)» takes the next free number, as a file manager
  does. It takes the rights creating one takes (CONNECT for connections, which keep
  their encrypted password, and for database datasources) and its author owns it.
  A flow's Output nodes are copied as they are, and the message says so: rename them
  before running the copy. A datasource's copy has its own data file, copied on the
  storage without downloading it, so refreshing or deleting either never touches the
  other; its data contract comes along, to be checked again. Schedules, failure and
  contract alerts stay with the original.
- **A minimap in the flow editor.** A small overview in the corner of the canvas,
  one shape per node in the colour of its kind and the visible part outlined, themed
  like the zoom controls: drag it to move the view, scroll on it to zoom. It comes from
  Vue Flow's own minimap package (MIT).
- **The flow editor shows which nodes are in the step cache.** An operation whose
  result is cached gets a soft ring set off its border, in each theme's positive
  green (Imperium: its gold), and an icon in its footer that says so in words: the
  nodes after it start from there. The editor asks the
  server (`POST /tasks/cache-status`, checked like a preview), which looks up the
  same fingerprints previews use, for the flow's engine, so the ring is right also
  for copies made by other users, gone once the cache expires, and gone as soon as a
  node upstream changes.
- **Cache copies give way to previews.** After a preview, the copy of its upstream
  step into the cache ran on the preview worker's slots in arrival order: during the
  review it took 39% of that worker's time, and clicks queued behind it. Copies now go
  to the preview queue at the lowest priority, only one runs at a time, and a copy
  that finds previews waiting gives up (the next preview of that node asks for it
  again). The queue page counts every priority list, so waiting copies show there.
- **DuckDB and chDB read their sources in place.** Both engines downloaded every
  source and every cached step whole before reading it, even for a preview of 100
  rows of a few columns. They now read the object storage by ranges, only the columns
  and row groups a query needs: on a 541 MB parquet a filtered DuckDB preview went
  from 1.3 s to 0.13 s with the storage on the same machine, and the gap grows with a
  remote one. DuckDB uses its httpfs extension, shipped in the image (installed at
  build time; workers never download code), with the credentials as a per-connection
  temporary secret; chDB's `s3()` takes them from the process environment, so no
  query carries them. Execute-SQL and computed columns still cannot reach the
  storage. `STORAGE__DIRECT_READ=false` goes back to downloading.
- **Fixed: ClickHouse destinations wrote by position.** An Output appending to a
  ClickHouse table whose columns were in another order put values in the wrong
  columns without any error, and "replace" swapped in a plain MergeTree built from
  the flow, losing the customer's engine, ORDER BY, partitions, TTL and DEFAULT
  columns. Columns are now matched by name, as on the other databases; a column the
  table lacks stops the write with a message naming it, columns the flow lacks take
  their DEFAULT, and "replace" loads a copy of the table's own definition before the
  atomic swap. Tested against a real ClickHouse.
- **DuckDB works within its share of the worker.** Each connection gets the memory of
  one worker task (the container limit × 0.75 / concurrency, minus room for Python)
  and the CPUs divided the same way, and spills to disk past it instead of growing
  until the kernel kills the task. Each connection has its own spill directory:
  sharing one, two tasks spilling at once read each other's files and returned wrong
  sums. The Execute-SQL node's sandbox now lives on disk under the same budget.
- **Request bodies are capped at 8 MB before they are read** (uploads excepted): one
  user saving a flow of a hundred megabytes could take a gateway replica down.
- **A flow waits for each Output to really end.** The ten-minute cap counted the time
  in the worker queue too; on expiry the flow moved on, so later steps read data not
  written yet and the flow could be started again while the output was writing. The
  wait is now bounded only by the run's own lifetime (`ENGINE__RUN_STALE_TIMEOUT_SECONDS`);
  `ORCHESTRATOR__OUTPUT_WAIT_SECONDS` is gone (an existing value is ignored).
- **Lineage starts from an object.** The page loads nothing until a flow, a datasource
  or a connection is searched and applied (the whole graph stays one click away), and a
  node's downstream impact is asked for when its panel opens. Each flow's latest run is
  read with two aggregate queries on a new index (`runs(flow_id, started_at)`, schema
  revision 0007) instead of loading every run: with a year of history the page took
  seconds and hundreds of megabytes per call.
- **Fixed: deletes that answered 500 on Postgres.** A flow whose runs had started
  imports or sub-flow runs can be deleted (those runs stay, detached); deleting a
  datasource used by saved views, or a connection that sends the failure notices of
  flows, now says which ones block it.
- **Saving a flow checks the datasources it names by id.** A flow can read a
  datasource by its id alone, and a schedule runs with its author's rights: with
  EDIT on a folder, a user could make an admin's nightly run copy a datasource they
  cannot read. Whoever saves a flow must now be able to read every datasource it
  names (a datasource deleted since does not block the save).
- **Exports are written by a worker.** The file used to be built inside the API
  process, a whole Excel file in memory (up to a million rows), next to every other
  request. A worker now writes it and leaves it on the storage; the browser follows
  the export and then saves the file as it arrives, instead of holding it in memory,
  and the file is deleted as soon as it has been sent (one never taken is swept
  after an hour). Only the user who started an export sees its state and its file.
  Exports now share the workers' queue with runs. `POST /tasks/export` keeps its
  contract for API callers (the file in the response); the browser uses the new
  `POST /tasks/exports`, `GET /tasks/exports/{id}` and `GET /tasks/exports/{id}/file`.
- **Fixed: filter and fill values lost their column's type.** The form read every
  typed value as JSON: on a text column of codes "20121" became the number 20121
  (Polars refused the comparison, DuckDB cast the whole column and matched "0144"
  with "144"), and an empty box became null and kept zero rows without a word. Values
  are now read as their column stores them (`""` means the empty string), and every
  engine refuses a filter left without a value, saying which.
- **Fixed: `EXTRACT(YEAR FROM d)` on DuckDB and BigQuery.** Their computed columns
  still refused any expression with the word FROM, so 4 of the 11 Sample flows could
  not run on duckdb; they now use the same parsing check as ClickHouse.
- **Fixed: wrong totals in DuckDB previews after an SQL node.** To spare work, the
  preview cut the SQL node's result to the rows it shows, even when other operations
  followed: a group_by after it counted a sample (the Sample RFM flow showed 37
  groups instead of 58). It now cuts only when the SQL node is the last operation.
- **Gateway: permissions computed once per request.** Each check reloaded the whole
  folder tree and every grant of every user, several times per request (a preview by
  a non-admin cost 0.25 s at 2,000 folders). The tree is read as (id, parent) pairs,
  grants only for the user and their groups, and the answers are reused within the
  request until something is written.
- **Run history from indexes** (schema revision 0008): a datasource's refreshes, the
  "importing…" flag of the datasource lists and the history page read indexes on
  `runs` instead of the whole table; the Flows page's calendar is counted by the
  database instead of loading every run of 180 days, and each flow's latest run is a
  per-flow lookup.
- **Polls no longer hold a database connection while the engine answers.** The run,
  flow-runs and datasource-refresh polls waited up to 30 s for the engine with their
  transaction open; with enough of them the next request froze the replica. They now
  give the connection back before waiting and check permissions in a worker thread.
- **Fixed: editing a connection could blank its database and schema.** The Connections
  page and the Explore folder reuse one dialog; opening a connection after a SharePoint
  one (or the reverse) fired the "type changed" reset, the form showed database and
  schema (or tenant and library) empty, and Save stored them so. The reset now
  happens only when the user changes the type, and an edit sends only the fields it
  changed.
- **Fixed: the parameter form after Undo, Redo or a change of operation type.** It was
  rebuilt only for another node, so it kept showing values the node no longer had,
  and the next edit wrote them back. It now follows the node's parameters.
- **A ClickHouse post-SQL that fails says the data is already written.** ClickHouse
  cannot undo the load, and a run that said only "failed" was run again, appending
  every row a second time. The message now gives the rows written and whether running
  the flow again is safe (replace) or would duplicate them (append).
- **Timestamps written in UTC.** ClickHouse columns created by an Output are
  `DateTime64(6, 'UTC')`, so a server in another time zone shows and filters the
  values Tabularia shows; MySQL writes with the session in UTC, so a `TIMESTAMP`
  column stores the right instant (it was one or two hours off).

- **Flow groups**: several flows and database refreshes run as one, in order and in
  parallel. A group is a grid: each row is a step, the cells of a row start together,
  and the next step starts when every cell of the previous one has succeeded; the first
  failed step stops the group and the steps after it are skipped. Cells are filled by
  dragging flows and database datasources from a panel (searchable by name or folder)
  or by choosing them in an empty cell, which also works from the keyboard; the same
  object twice in one step is refused. A group lives in a folder like a flow (Explore,
  global search, move, delete, audit), is run by hand or on a cron schedule, and its
  page shows the state of every cell in the latest run and in the earlier ones. Its
  flows run on their production engines, as a scheduled run does. A flow already
  running when its cell starts is never started a second time: the cell waits for
  it, and its outcome counts when it runs in production and started after the
  previous step ended; otherwise (a development run, or one that may have read data
  older than the earlier steps) the cell lets it end and then runs the flow. While
  the group runs a flow, the flow's own schedule cannot start it again. Cells count
  in the orchestrator's `ORCHESTRATOR__MAX_CONCURRENT` like flow runs. Rights: VIEW
  reads a group, EDIT changes it, RUN runs and schedules it; every cell checks again,
  with the rights of whoever runs the group, when it runs, and a schedule turns
  itself off when its author is deactivated or loses RUN. A cell whose flow or
  datasource the reader cannot read shows its state but not its error. Endpoints
  under `/flow-groups`; the flows inside send their own `flow.run.*` webhooks.
  Schema revision 0006.
- **Fixed: deleting an account answered 500 on Postgres** when the account had saved
  a flow version, a saved view or a banner, changed an AI model, the engine policy or
  the privacy notice, or set a flow's or a datasource's schedule: those references
  are now cleared first, as the others already were. A schedule left without its
  author turns itself off the next time it is due.
- **Audit log to Splunk** (Administration → SIEM, described in `docs/siem-splunk.md`):
  every audit entry goes to Splunk through the HTTP Event Collector within about
  fifteen seconds, one event per entry with CIM-friendly `user` and `src`. The audit
  table is the queue: forwarding moves on only when Splunk confirms, waits and
  retries (5 s up to 5 min) when it does not, and resumes from the first unconfirmed
  entry, so nothing is skipped. Delivery is at least once, and each event carries
  the entry's `id` to deduplicate. With several replicas one process sends, under a
  lock in the database. A test button shows Splunk's own answer; the panel shows sent
  and waiting entries and the last error. The HEC token is stored encrypted and never
  shown again; observers see the state without the address or errors; API tokens
  cannot change the destination. Certificate verification is on by default and can
  be turned off for Splunk's factory self-signed certificate. Schema revision 0005.
- **Engine settings from the administration panel** (Administration → Settings,
  described in `docs/engine-settings.md`): twelve parameters the engine reads when it
  needs them, grouped as Import, Export, Execution, Step cache, ClickHouse and BigQuery,
  each with a description in the five languages. A change applies to every engine
  process within ten seconds, without restarts; task time limits apply from the next
  task, because they now travel in each task's message. The environment stays the
  starting value and one click goes back to it. The engine checks every value (ranges
  narrower than the environment's, the soft time limit below the hard one, the import
  read timeout below the soft limit) and the hard limit cannot exceed
  `ENGINE__RUN_STALE_TIMEOUT_SECONDS` minus five minutes. Values live in the gateway's
  database (schema revision 0004) and are sent again every minute, so a flushed Valkey
  heals itself. Administrators change them, observers see them, API tokens cannot
  change them, and each change is in the audit log with the old and new values.
  `ENGINE__SETTINGS_PANEL=false` keeps the environment the only source.
- **Fixed: a database import wrote one row group per driver batch larger than the row
  group size**, instead of splitting it (25,000 rows delivered at once came out as one
  block with a 10,000-row setting), and left a tiny row group after every block. Blocks
  are now exactly the configured size, except the last.
- **API tokens, service accounts and webhooks**: an API for integrations, described
  in `docs/api.md` (and on the `/docs` page the gateway serves, now in English).
  - **Personal API tokens** (Settings → API tokens) for one's own scripts, and
    **service accounts** (Administration → Service accounts) for schedulers, CI and
    department scripts: they sign in only with a token, never with a password or
    SSO, and get permissions from groups and folders like anyone else. Tokens are
    read-only or read-and-write, never more powerful than their account, always
    expire (at most `AUTH__API_TOKEN_MAX_DAYS`, 365 days), and are shown once:
    only a fingerprint is kept. Administrators see and revoke every token. Each
    action records the token's name in the audit log. A token cannot create other
    tokens, users or passwords, and is accepted only in the `Authorization` header.
    A read-only token can still export and preview. A new password, or deactivating
    the account, revokes its tokens with its sessions (reactivating does not bring
    them back). A token cannot reactivate an account or make one an administrator or
    an observer, so revoking a leaked token closes the door it opened.
    `AUTH__PERSONAL_TOKENS=false` leaves tokens to service accounts only, and
    switches off the personal ones already given out. Observer accounts have no
    personal tokens, and lose the ones they had when they become observers.
  - **Webhooks** (Administration → Webhooks): Tabularia calls an address when a flow
    run or a datasource refresh succeeds or fails, optionally only for one folder.
    Calls are signed (`X-Tabularia-Signature`, HMAC-SHA256 with the webhook's
    secret), queued in the same transaction that closes the run, retried for about
    seven hours, and delivered at least once (deduplicate on
    `X-Tabularia-Delivery`). Runs closed because their process died, the gateway
    shut down or they waited too long in the queue send `flow.run.failed` too.
    Loopback, link-local, multicast and the clouds' metadata addresses are refused,
    and the connection goes to the address that was checked, with the certificate
    checked against the name. Up to 16 calls go out at once per process, at most 2
    to the same webhook, so a receiver that is down does not hold up the others;
    `SSL_CERT_FILE` adds a company certificate authority. The call history, with
    a resend button, is kept `WEBHOOKS__RETENTION_DAYS` (30). A folder a webhook
    watches cannot be deleted until the webhook is changed.
  - Schema revision 0003 (three tables and `users.is_service`).
- **Fixed: an observer could find hidden IP addresses and email addresses in the
  audit log by searching for them** and counting the results. An observer's search
  now looks only at what the observer sees (the action, and targets that are not an
  email address).
- **Fixed: `NaN` or `Infinity` in a JSON body gave a 500 instead of a 422**, on any
  route, including sign-in.
- **Fixed: inputs of type url had the browser's default look**, and focused inputs,
  open selects, the selected node and a few active buttons glowed in the default
  theme's blue in every theme. They follow the theme's accent now.
- **Fixed: changing the theme after moving to another page did nothing** until the
  page was reloaded, and the choice was not saved. The theme was applied by a watcher
  created by the first page's top bar, which went away with that page. The preferred
  engine had the same fault (chosen, but forgotten at the next load). Both are now
  applied and saved at the moment they are chosen.
- **Explore: a row opens from anywhere on it**, not just from its name. Folders,
  flows, saved views and connections respond across the whole row, look like a button
  under the pointer and while pressed; the action buttons on the right stay separate,
  Ctrl/Cmd-click and middle-click open flows and views in a new tab, and selecting
  text in a row does not open it. Datasources, which open nothing, no longer look
  clickable.
- **A new theme, Imperium**, in Settings → Theme: the colours of Rome in a modern
  key. Light: travertine and marble surfaces, ink text, Tyrian purple for the main
  action, the focus and the current page, gold as a detail, Pompeian red for errors,
  laurel for success. Every colour measured for AA. Two charts that kept fixed colours
  in every theme (the run calendar and the schedule load) now follow the theme, and
  so do text selection and checkboxes.
- **Sessions that can be closed.** A session was a signed token and nothing more:
  signing out only dropped the browser's cookie, and a copied token kept working for
  up to twelve hours; nobody could sign anyone out, a new password closed nothing, and
  the token sat in a cookie the page's JavaScript could read. Now every sign-in,
  password or SSO, is a row in a new `user_sessions` table, and the gateway checks it
  on each request in the same query that loads the user (no extra round trip).
  - The browser keeps the session in an `HttpOnly`, `SameSite=Lax` cookie the gateway
    writes — `Secure` over HTTPS — so no script on the page can read it. Requests
    that change something and arrive with the cookie alone must carry an
    `X-Tabularia-Csrf` header, which a page on another site cannot add. Scripts and
    the API keep using `Authorization: Bearer`, unchanged.
  - Signing out ends the session on the server: the token stops working wherever it
    was copied.
  - **Your sessions**, in the settings menu: where the account is signed in (browser
    and system, address, last activity, password or SSO), with a button to close one
    or all the others.
  - The Audit page lists the open sessions one per browser or script, and an
    administrator closes any of them; observers see them masked and cannot close them.
    Closing is recorded in the audit log, and so is signing out.
  - A password set by an administrator, or a disabled account, closes that user's
    sessions (an administrator changing their own password stays signed in where
    they did it).
  - `AUTH__SESSION_IDLE_MINUTES` (`auth.sessionIdleMinutes` in the chart; 0, the
    default, = off): after that many minutes without a key, click or scroll, the
    page warns for a minute, then signs out and says why on the sign-in page. The
    activity is shared between the tabs, so working in one keeps the others open.
    The gateway refuses a session no request has used for that long.
    `JWT__ACCESS_TTL_MINUTES` stays the longest a session lasts.
  - SSO no longer passes the token through the address bar (`#token=…`): the gateway
    writes the cookie on its redirect, and the landing page only asks who signed in.
  - Expired and idle sessions are deleted by the orchestrator's clean-up, and with
    them the addresses they kept. An observer's session keeps neither address nor
    browser, as in the audit log. The last address of each user, which was kept
    forever on the user row (`users.last_seen_ip`) and no longer shown anywhere, is
    not written any more, and the upgrade clears it.
  - A sign-in that was still checking the old password while an administrator set a
    new one does not open a session: the two now wait for each other.
  - Observers no longer read in the audit log the email of the person a session,
    promotion or group change was about, nor the browser it came from.
  - **Upgrading signs everyone out once**: tokens from before carry no session and
    are refused. Upgrade the gateway before the interface. The interface and the
    gateway stay on one host (gateway under `/api`, as the chart and the compose file
    already do); on two hosts of one domain, set `AUTH__COOKIE_DOMAIN`
    (`auth.cookieDomain`). `APP__CORS_ORIGINS` now refuses `*`.
  - The shared observer account of a public demo sees and closes only its own
    session: closing the others would sign every visitor out.
  - For scripts using the API: `/audit/sessions` returns a page (`items`, `total`;
    the 100 most recent by default, `?limit=` up to 500), one row per session with
    `id`, `ip` and `user_agent` (it was one row per user with `last_seen_ip`); new
    `POST /auth/logout`, `GET /auth/sessions`, `DELETE /auth/sessions/{id}` and
    `POST /auth/sessions/close-others`; `/auth/login` leaves `access_token` empty
    when the request carries `X-Tabularia-Csrf` (the browser), and returns it as
    before otherwise.
  - The session cookie no longer travels past the gateway: the engine does not
    receive it.
- **Fixed: adopting a database from before Alembic** would have stopped at the first
  revision after the baseline: the adoption created every table of the current
  models, the new revision found its table already there. It now creates only the
  baseline's tables.
- **Fixed: the development compose did not start on a new machine.** It asked for
  `minio/minio:latest`, which has been withdrawn from Docker Hub; machines that had
  it cached never noticed. It now uses the community fork pinned to a release,
  `pgsty/minio:RELEASE.2026-08-04T00-00-00Z`, as the production compose already
  did; `MINIO_IMAGE` replaces it.
- **The quickstart generates the Fernet key without extra packages**: with `openssl`
  or a Python one-liner that needs only the standard library, or with Docker alone.
- **Everything in Explore moves to another folder**, not only flows: datasources,
  saved views, connections and folders have the same "move to another folder"
  button. The folder picker shows each folder's path and, for a folder, leaves out
  the folder itself and everything inside it; the row leaves the list in place with
  a message. The gateway checks the rights on both folders, as before.
- **Fixed: the end of an import blanked the Datasources list**, which looked like a
  crash: the whole page reloaded behind a skeleton. The rows now update in place,
  the open row stays open, and a message says "import completed, N rows" or, when
  it failed, why. Explore says the same at the end of a refresh started there. Only
  imports seen running get a message, not ones that ended before the page opened.
- **Pickers show where things live.** Datasources, flows, saved views and connections
  have names that are unique only inside their folder, so two "orders" in two folders
  looked the same. Their pickers (source, refresh and run-flow nodes, the Output
  node's connections, the viewer, the database datasource dialog) now show the folder
  path under each name, the name first and never cut for the path; searching a
  folder name finds what lives in it.
- **Sort keys can be changed after the import.** A database datasource's sort keys
  are edited in Datasources → open the row → Order, picked from its columns in the
  order ticked, and apply from the next refresh. They used to be fixed at creation:
  a mistyped key failed every refresh for good. A key that is no longer a column
  (renamed at the source) is shown and can be removed; a flow's datasource keeps
  taking them from its Output node.
- **Fixed: an SMTP connection with malformed options broke every flow launch** with a
  500. The options are checked when the connection is saved, and a malformed
  allowed-domains list already saved stops the email instead of lifting the
  restriction.
- **Fixed: saving a view could overwrite another datasource's view** with the same
  name in the same folder. It is refused, with a message.
- **Fixed: a run that failed showed its email as pending forever** (in the API); it
  now reads "not sent".
- **Fixed, viewer copies on ClickHouse:** a preview no longer fails when its
  materialized copy is dropped by the TTL sweep at the same moment (it reads the
  parquet instead), and the caches of sources below the threshold or recently failed
  no longer grow without end.
- **Release images published by CI, for amd64 and arm64** (`docs/release-process.md`).
  A `v*` tag builds the three images from scratch, smoke-tests them, and pushes each
  one only after two secret scans pass: the maintainer's own secrets, matched by
  fingerprint layer by layer (deleted files and nested archives included) without CI
  ever holding them, and TruffleHog for anybody's live cloud credentials. The tag
  must agree with the version in the code and in the Helm chart.

## 1.1.1 «Appio» — 2026-10-18

**The SQL Server driver is no longer in the images; how to add it.** `mssql-python`
(MIT) depends on `mssql-python-odbc`, Microsoft's ODBC Driver 18 for SQL Server:
proprietary, under a licence that allows redistributing it only on terms an AGPL-3.0
project cannot meet. The 1.1.0 images carried it; the 1.1.1 images do not. Nothing
else changes from 1.1.0.

- **Adding the driver.** Whoever reads from SQL Server adds it to their own backend
  image and accepts Microsoft's licence directly: build from the release tag with
  `--build-arg WITH_MSSQL=true` (the new `sqlserver` extra of the backend, at the
  versions in `uv.lock`), or extend the published image with
  `pip --python /opt/venv/bin/python install "mssql-python==1.15.0"`, then point the
  engine API, the workers and beat at that image (Compose `image:`, Helm
  `image.backend`). The system libraries the driver needs stay in every image. See
  `docs/sqlserver.md`.
- **Without the driver** a SQL Server connection can still be saved; testing it,
  listing its tables or importing from it says that the driver is not installed, with
  the guide, instead of failing on an import error. No other database is affected.
- The development stack builds without the driver too, like the published images
  (`WITH_MSSQL=true docker compose build` to add it). Helm chart 2.0.1 installs 1.1.1.

## 1.1.0 «Appio» — 2026-10-11

Second release, still «Appio». Since 1.0.0 Tabularia is ready for production on one
machine with Docker Compose and on Kubernetes with Helm chart 2.0; the metadata
database moves forward with Alembic migrations; the gateway runs in more than one
copy; flows export as dbt projects and as OpenLineage, datasources carry data
contracts, and an optional AI assistant answers over the datasources a user may read.
Oracle and Microsoft SQL Server join the sources, BigQuery the engines and Google
Cloud Storage the object stores. Before upgrading read
`docs/deploy/release-checklist.md`: the migration step, a JWT secret of at least 32
characters in production, and the order in which the services roll out.

- **Interface: the nine major findings of the 2026-10-11 UI/UX review, fixed.** The
  review (audit 13/20, critique 22/40, report in
  `docs/audit/FRONTEND-AUDIT-2026-10-11.md`) found nothing blocking and nine major
  issues; all nine are closed, each verified in the browser.

  *Navigation.* The top bar gave the navigation only what the search box and the
  memory gauge left over: at 1440px Connections, Runs and Administration were out of
  view, and on a phone the navigation was zero pixels wide with the settings gear off
  screen. The navigation now has precedence: the memory gauge keeps its bars (numbers
  in its tooltip, now translated) below 1800px and hides on a phone, the search
  narrows and widens while in use, the brand keeps its mark below 1100px. All nine
  entries are visible at 1440px. Global search now lands on the datasource or
  connection it found, even past the first page. Explore no longer overflows between
  721 and ~1170px and Flows keeps its row actions on a phone.

  *Numbers and dates* follow the interface language everywhere (they were Italian in
  16 places, whatever the language): «42,007,616», «Oct 11, 10:27 AM», never
  «11/10/26». The Viewer aligns numbers right with tabular figures, gives a column the
  same decimals and does not group integers (a period like 202607 no longer reads
  «202.607»); its number formatter is built once, not per cell.

  *Contrast.* Primary buttons in the default dark theme were white on #4f8cff, 3.22:1;
  their fill is now the light theme's gradient (4.58:1) and hover darkens instead of
  lightening. The privacy notice, the run status pills, the engine badge, node labels
  and lineage edge labels pass AA in all four themes (measured in the browser: 16/16
  above 4.5), through a per-theme `--enc-text-mix` for encoding colours used as text
  and `--danger-fill` / `--on-danger` for red fills.

  *Accessibility.* Form labels are now real labels (a `v-label-fields` directive links
  each label to the field after it; unnamed fields went to zero on the pages
  measured), the Select is a combobox with a listbox, `<html lang>` is sent by the
  server, the flow export choice is a real dialog, the Administration menu works with
  arrows and Esc, the settings panel, the «New» panels and «Save view» take focus and
  close with Esc, the folder drawer is modal, groups in Admin are selectable from the
  keyboard, and Esc inside a Select no longer closes the whole dialog with what had
  been typed.

  *Editor.* Unsaved changes are marked next to the flow name, leaving (Projects, sign
  out, a link) asks to stay, leave without saving or save and leave, closing the tab
  triggers the browser's warning, and Ctrl/Cmd+S saves. Nodes carry the operation's
  name instead of its id and say in one line what they do («stato = evaso», «agente_id
  → ricavo, ordini, clienti») instead of «1 parameters». A flow opens fitted to its
  nodes (a 32-node flow is wholly in view) instead of zoomed 2× on empty canvas.

  *Import progress* no longer speaks every second to screen readers: the ticking text
  is hidden from them, the page announces start and end once, and the clock ticks in
  its own small component instead of redrawing the page.
- **An import says where it is.** While a datasource is imported or refreshed, the
  Datasources page (under the name) and the Explore show the phase and the time since
  it started: queued, the database preparing the data (the query has gone out and no
  row has come back yet — the long silence of a large sort), the rows received so far,
  file 3 of 12 for SharePoint, saving to storage, checking the data contract. Every
  database gets it, because the phases come from the writer they all share. The worker
  reports them at most every two seconds in the task's own state, the engine returns
  them with the status and the gateway adds the seconds, counted on the server and run
  on in the browser between two polls; nothing is stored. There is no percentage: the
  total of a query is not known in advance. With an engine from before, only the time
  shows.
- **Large ClickHouse tables import instead of failing after five minutes.** ClickHouse
  sends no row until it has the first one: with sort keys on columns outside the
  table's own key it reads and sorts the whole table first, and the client gave up
  after 300 seconds without data — the library's default — whenever nothing kept the
  connection alive: always with a `readonly=1` user, which cannot ask for the progress
  headers that do it, and behind a proxy that holds them back. Imports from ClickHouse
  and writes into it now wait `INGEST__DB_READ_TIMEOUT_SECONDS` (default 3000, below
  the task's own limit); the connection test and the table list keep 300. The message
  told the user to check host, port and firewall; it now says the server accepted the
  query and was still computing it. Measured on 50 million rows (3.4 GB) sorted
  outside the key by a read-only user on one thread: 14 seconds before the first byte,
  growing with the table.
- **Microsoft SQL Server as a source.** A connection to SQL Server (host, port,
  database, user; tried on SQL Server 2022) imports a table, a view or a SQL query,
  refreshes it and schedules it like the other databases. It streams: mssql-python,
  Microsoft's own driver, carries its ODBC layer inside the wheel — no Microsoft ODBC
  driver in the image, three small system libraries only — and hands over Arrow
  batches; the shared writer gathers them into whole row groups (2.5 million rows in 5
  seconds, three row groups of up to a million, the worker's memory following the row
  group). The connection chooses how to encrypt: verify the server's certificate (the
  default), trust a self-signed one, or no encryption. A SQL source is sent as
  written, CTEs and `ORDER BY` included, but it must be one query that reads: a batch
  carrying `; DELETE …`, or a `SELECT … INTO` that would create a table, is refused
  before it reaches the server. Integer `decimal` up to 18 digits arrives as Int64,
  other decimals and `money` as Float64, `datetimeoffset` as UTC, `xml` as text;
  `geography`, `geometry` and `hierarchyid` arrive in their binary form (`.STAsText()`
  or `.ToString()` in a SQL source for text), and `sql_variant` is refused naming the
  column. The server's own messages reach the user, with what to check: a failed login
  (which is also how SQL Server reports a database that does not exist), a certificate
  that cannot be verified, a host that does not resolve or refuses. A dbt export of a
  flow reading from SQL Server is refused with the reason, as for Oracle.
- **Oracle as a source.** A connection to Oracle (12c and later; host, port, service
  name, user) imports a table, a view or a SQL query, refreshes it and schedules it
  like the other databases. It streams: python-oracledb in Thin mode — pure Python,
  no Oracle client in the image — hands over Arrow batches straight from the server,
  and the shared writer gathers them into whole row groups (2.5 million rows: three
  row groups of up to a million, 139,000 rows/s, the worker's memory following the
  row group, not the table). Oracle's rules apply: names without quotes are read in
  upper case, quoted ones as written, and the table list returns them in that form.
  `NUMBER` without precision (and over 18 digits) arrives as Float64, like
  Postgres `numeric`; `TIMESTAMP WITH TIME ZONE` is converted to UTC on the server;
  intervals, XML and object types are refused naming the columns, with a hint to
  convert them in a SQL source. The server's own messages reach the user
  (`ORA-01017`, a service name not registered with the listener). A dbt export of a
  flow reading from Oracle is refused with the reason: no dbt target can read it.
- **Ready for production on Kubernetes: Helm chart 2.0, tried on a real cluster.**
  The chart had never run on one; it now has, on minikube with Calico and
  ingress-nginx: install, three upgrades, the migration step queued across three
  pods, the live tour 153/153, single sign-on through Keycloak 11/11 and every page
  in Firefox 14/14. What changed: the gateway is published under `/api` on the UI's
  host (the old per-path routing sent pages such as `/flows` and the SSO return to
  the API, so reloading a page showed JSON and SSO did not work); the engine API
  refuses any caller without the gateway's internal token — derived from the
  Fernet key, so nothing to configure, in compose too — and the NetworkPolicy that
  admits only the gateway and the workers is on by default; the gateway reads the
  client's real address past `gateway.trustedProxies`, so a stranger's wrong
  passwords no longer lock the administrator out; each role loses the secrets it
  has no use for; CORS is closed by default; no pod mounts the service account
  token; PodDisruptionBudgets; two gateway replicas; the RAM badge is off, not
  failing, without a node-exporter. **Upgrade the gateway before the engine this
  time** (release checklist, chart README → Upgrades): a new engine refuses an old
  gateway.
- **Ready for production on compose: the open findings of the 2026-10-08 audit.** "Run
  now" on a flow that is already queued or running answers 409, in the language of the
  interface, instead of queueing a row that could only be refused: repeated, it pushed
  every other flow down the queue. The check and the enqueue are serialized per flow
  with a Postgres advisory lock, so it holds across gateway replicas and against the
  scheduler (twenty launches at once on three replicas: one accepted, nineteen 409). The
  gateway's control calls to the engine (launch, status, revoke, clean-up) give up after
  30 seconds: a hung engine or a half-open connection used to keep an execution "alive"
  forever, its flow blocked and its schedules skipped until a restart. In production
  `JWT__SECRET` must be at least 32 characters. Every page now carries a
  Content-Security-Policy, set by the frontend server: scripts only from the app (Nuxt's
  inline ones allowed by hash), requests only to the site and the gateway, so an
  injected script can neither run nor send the session token away; vue-i18n compiles
  messages without `eval` to live with it. The session cookie is `Secure` over HTTPS. A
  CSV download stops at `EXPORT__MAX_ROWS` (5,000,000 by default) with a clear message
  instead of filling the browser's memory — and the engine's reason for refusing a
  download (that one, or Excel's row limit) now reaches the user instead of a bare "400
  Bad Request". anyio, cryptography, urllib3 and pydantic-settings updated.
- **Helm chart: the engine starts with ClickHouse or BigQuery switched on.** Helm reads
  every number in a values file as a float, and the chart wrote a million or more in
  exponent form: `CLICKHOUSE_EXTERNAL__MATERIALIZE_MIN_ROWS: "5e+06"` by default, and
  `BIGQUERY__MAXIMUM_BYTES_BILLED: "2.147483648e+10"`, which the engine refuses as
  integers — with either engine enabled its pods would not start. Whole numbers are now
  written out in full, for every setting. The chart also gains what the application
  learned since chart 1.1.0: `app.auditRetentionMinutes`, the AI spending caps,
  `openlineage.endpoint` and `timeoutSeconds`, and `extraEnv` for any other variable of
  `infrastructure/.env.example` (a name the chart already sets is refused).
  `.env.example` documents the variables it lacked (`DB__AUTO_MIGRATE`,
  `APP__ROOT_PATH`, the OpenLineage endpoint and timeout, the chDB and cross-join
  limits).
- **Database migrations with Alembic.** The gateway's schema was `create_all` plus a
  list of idempotent `ALTER … IF NOT EXISTS` run at startup: additions only, no version,
  a manual "every new column needs its ALTER" rule, and drift — a database created today
  and one upgraded over months differed (a missing foreign key, TEXT vs VARCHAR, server
  defaults on one side only). Now the schema has Alembic revisions generated from the
  models, a single command (`python -m app.db.migra`) runs them in one transaction under
  an advisory lock and then compares the database with the models, and in production it
  is a step of its own: a `migrate` init container in the Helm chart (1.2.0); the
  development compose migrates at startup (`DB__AUTO_MIGRATE=true`). Otherwise the
  application only checks the revision and refuses to start on a database behind its
  code. A database from before Alembic is adopted on the first run; revisions go forward
  only and follow expand/contract rules so rolling updates keep working. Three indexes
  that lived only in the old ALTER list — one of them the unique SSO identity — are now
  declared in the models; a test fails when models and revisions disagree. See
  docs/database-migrations.md.
- **The dbt export's oracles are in the repository.** `e2e/dbt_export/` holds the
  end-to-end checks that prove an exported project gives the data Tabularia publishes
  — every operation on three targets, contracts, lifecycle, the folder in a team
  project, every Sample flow, determinism, the dialog in a browser, the AI — with the
  image of the real dbt they run (`Dockerfile.dbt`) and a runner (`esegui.py veloce |
  completo | browser | ai`) that checks the prerequisites, runs them against a stack
  and says which are green. Everything installation-specific comes from environment
  variables.
- **A dbt model for ClickHouse is read by ClickHouse before it is written.** sqlglot
  translated Postgres constructs ClickHouse does not have (`SIMILAR TO`, `LATERAL`,
  `TABLESAMPLE`) without an error, and the data team found out at `dbt run`. Every
  ClickHouse model now goes through `EXPLAIN AST` (chDB, or the engine's ClickHouse; no
  execution); a syntax error refuses the export with ClickHouse's words or, with the AI
  option, gets an AI translation that must pass the same check — with a second attempt,
  the reason in front, when the first does not (the model sometimes sent the query back
  as it was). Checked live, three times out of three: a
  Postgres query with `SIMILAR TO` became `match(...)`, ran in dbt on ClickHouse and
  gave the rows Tabularia publishes.
- **The dbt export can ask the AI.** Two options in the export dialog, shown when the
  assistant has an enabled model and off by default: descriptions written by AI where
  they are missing (a paragraph on what each flow does, a sentence for every column of
  the outputs, sources and seeds without one — in English, marked `(AI)`, from the
  structure of the flow and at most 3 sample values per column), and an AI translation
  where a query does not translate, used only if it passes Tabularia's own checks (one
  SELECT, nothing that writes, no table function, only the tables the model reads, the
  same columns). What the AI writes is kept per version of the flow, so re-exporting
  gives the same zip without a new call; spending goes through the assistant's
  accounting and caps.
- **`std` and `var` of a single value are NULL on ClickHouse too.** The ClickHouse and
  chDB engines gave `NaN` where Polars, DuckDB and BigQuery give `NULL`, in an aggregate
  and in a pivot, and "fill null" downstream did not replace it. Now every engine gives
  `NULL`, and so does a dbt project on ClickHouse. A cross-engine test reads the raw
  value (the old one turned `NaN` into `NULL` before comparing, so it never saw it).
- **A dbt export is the same every time, and says no in your language.** The same
  version of a flow with the same options now gives the same zip, byte for byte: the
  files no longer carry the export time (the version and when it was saved do; who
  exported it is in the README only), the zip entries are in order with a fixed date,
  and the steps shared by several outputs are named in the same order in every gateway
  process (they followed the order of a Python set, which changes between processes).
  Re-exporting into a repository shows only what changed in the flow. Why a target is
  not available and why a download was refused now come in the language of the
  interface: gateway and engine send a code, the gateway words it in English, Italian,
  German, Spanish or French (the frontend sends the interface language as
  `Accept-Language`).
- **The dbt export asks how the data team wants it.** Export → dbt opens a dialog:
  where it runs (a target that cannot work for the flow is disabled, with the reason),
  a complete project or a **folder to copy into an existing project** (with an
  `INTEGRATION.md`: what their profile needs, which sources they must already declare,
  `dbt build -s +tag:<flow>`), a folder name and a model prefix, staging /
  intermediate / marts layers, the schema, the team's own source names and the sources
  their project already declares, the materialization of each output, the contract
  tests and the emails in or out. The choices are remembered per flow; a refusal from
  the engine is shown in the dialog, in words. Checked by copying the folder into a
  project with its own model and `sources.yml`, on ClickHouse and DuckDB.
- **PostgreSQL `numeric` columns are numbers.** Amounts and prices from Postgres were
  imported as text, so they could not be summed or compared with a number; they are now
  doubles, like the decimals of a CSV or an Excel file. The new type arrives with the
  next refresh of each datasource: a flow that treated such a column as text, or a
  contract `column` rule that declared it `string`, needs a look then (a blocking rule
  keeps the old data and says so). Doubles and not exact decimals: the Postgres driver
  does not say the precision, and the engines compute doubles the same way. Also found
  by the dbt export oracle: on ClickHouse the same value read as text was `100` instead
  of `100.00`.
- **The dbt export runs on your ClickHouse.** A third target, next to the federated
  DuckDB and the native one: dbt-clickhouse on the ClickHouse Tabularia computes on
  (or another, through `CLICKHOUSE_HOST`), the usual setup of a customer whose data
  sits in Postgres or MySQL. ClickHouse reads those sources live through database
  engines — one `tab_src_<connection>_<schema>` database per source schema, created
  once by `dbt run-operation create_tabularia_sources` with the passwords from env
  vars (and the file log off, so they do not land in `logs/dbt.log`) — and
  `sources.yml` points at them; from there on everything runs in ClickHouse. Sources
  can sit on several connections, a datasource defined by a SQL query is translated to
  ClickHouse over the same databases, semi and anti joins are ClickHouse's own `LEFT
  SEMI/ANTI JOIN` (as in the engine), and the profile sets `join_use_nulls`. In the
  Flows page it is the first dbt option of the Export dialog.
- **A dbt model says what it does and where it comes from.** The SQL of an exported
  model is one `WITH` list with a step per node, each named after what it does
  (`filter_canale`, `aggregate_by_canale`, `left_join_customers`) and opened by a
  comment in plain words, laid out one clause per line. The head of the file says
  which flow, which version (and when it was saved) and which output it comes from,
  and who built it; `schema.yml` carries the same under `config.meta.tabularia`,
  with the tags `tabularia` and the flow's name, so `dbt run -s tag:tabularia` picks
  everything that came from the app. Contract `accepted_values` tests use the
  `arguments:` form, so dbt 1.12 no longer warns about them.
- **ClickHouse: `EXTRACT(YEAR FROM data)` and a `WITH` in the sql node.** ClickHouse
  is the engine almost every customer runs, and two everyday things failed on it.
  The compute check looked for words, so `EXTRACT(… FROM …)`, `TRIM(… FROM …)` or a
  column named `url` were refused as if they were subqueries; it now parses the
  expression and refuses only what reads outside the row — subqueries, tables and
  table functions (`s3()`, `file()`, `remote()`…), dictionaries, `joinGet`, models.
  A sql node whose query had its own `WITH` failed with a syntax error, because the
  engine put a second `WITH` in front of it; the engine's `input`/`self` now join the
  query's own list. Both found by running the dbt export oracle with ClickHouse as
  the reference engine, against a local ClickHouse reading the parquet in MinIO
  through `s3()`, as in production.
- **The dbt export gives the data Tabularia publishes, checked case by case.** An
  oracle runs every operation of the editor (60 cases, both targets) on tricky data
  through Tabularia and through a real dbt and compares the results column by
  column. It found, and this fixes: the cast (no trimming, rounding instead of
  truncation), the sort (no `NULLS LAST`), a compute that replaced a column moved it
  to the end, right/full joins lost the key of right-only rows, pivot labels, an
  unpivot that dropped NULL rows, a `sql` node with its own `WITH` that did not
  compile; natively, upper-case column names lost their case (sqlglot lowercased
  them, and expanding `*` again lowercased every alias born mid-flow), `TRY_CAST`,
  `contains`, `ends_with`, `UNION BY NAME`, semi/anti joins had no equivalent; a
  SharePoint datasource was taken for a database table. The first step of every
  model now casts the sources to the types Tabularia read them with, seeds declare
  their column types instead of letting dbt guess, and contract rules map to tests
  that pass, warn or fail exactly when Tabularia's check does.
- **A Polars panic no longer kills a worker.** Found by the same oracle: Postgres
  `numeric` columns were written to parquet as an opaque Arrow extension type, on
  which Polars' streaming reader panics as soon as a filter or a null check is
  pushed into the read; the panic is a `BaseException`, which no `except Exception`
  stopped, so the worker process exited mid-task and the run failed with
  "Worker exited prematurely". The import now writes the plain text underneath (the
  type users already saw), the Polars engine catches panics as errors, and every
  task turns a panic that still slips through into an ordinary failed run.
- **No more surprise logouts.** The frontend dropped the session whenever its
  "who am I?" request failed for any reason: a page change while the request was
  still in flight, a network hiccup, or a 502/503 while a gateway restarted — so a
  rolling update logged out everyone loading a page. Now only a 401 (expired or
  forged token, deactivated user) ends the session, as the rest of the API client
  already did. Verified in the browser: 117 rapid page loads, and all gateways
  stopped and restarted, without losing the session; a forged token and a
  deactivated user still land on the login page.
- **Dependencies.** PyJWT 2.15.1 (2.13 accepted a token with stray characters
  appended to its signature); Nuxt 3.21.11 and Vue 3.5.43 with their server
  renderer fixes; the production frontend image no longer ships npm, yarn or
  corepack.
- **The dbt export is for administrators.** A dbt project is self-contained: it
  carries the upstream flows, the text of SQL queries and, as seeds, the data of
  sources that are not in a database — including those of folders the person
  viewing the flow cannot see. So only administrators (the personal flag or an
  admin group: the way to give it to the data team) can export it; observers and
  ordinary users see only the OpenLineage option in the Export dialog, and the
  route answers 403.
- **The dbt export grows up.** It already produced a model per output; now the
  project is one you can put in a repository as it is: the steps shared by
  several outputs are `ephemeral` models referenced with `ref()`, database
  outputs in append are `incremental` models (and, natively, land in the
  destination table), `sources.yml` carries the tables' and columns'
  descriptions, `schema.yml` carries every model's columns and descriptions and
  the datasource's **data contract as dbt tests** with its severities, a
  datasource defined by a SQL query is an ephemeral model (run in the source
  database through DuckDB's `postgres_query`/`mysql_query` when federated), the
  output of another flow brings that flow's models along, and a file the flow
  reads becomes a seed (up to 50 000 rows). The native translation now casts
  `ROUND` for PostgreSQL and refuses `pivot` with a clear message instead of a
  broken model. All of it is verified with a real `dbt seed/run/test` in a
  throwaway container, and every Sample flow's result is compared with what
  Tabularia publishes. Guide: `docs/dbt-export.md`.
- **OpenLineage, optionally.** The lineage Tabularia already derives for its own
  Lineage page can now be told to an external catalog in the OpenLineage
  standard, with the official client: set `OPENLINEAGE__URL` (Marquez, DataHub,
  Astro, or any collector) or `OPENLINEAGE__FILE` (JSON Lines) and every run
  that closes becomes a job — a flow run named after its folder path, its
  output nodes as child jobs with a parent facet, a datasource refresh on its
  own — with what it read and wrote: datasources (named as in Tabularia under
  their folder path, with schema, snapshot version, the parquet as a symlink
  and the Tabularia id in a facet), database tables under the standard naming, the tables of a SQL query (the
  query in the `sql` facet), SharePoint files, published datasources, tables
  written, S3/GCS objects. Events leave after the commit that closes the run,
  through a bounded queue and a background thread, so a collector that is down
  or slow never fails or delays a run. Only metadata leaves the installation.
  `GET /flows/{id}/openlineage` exports a flow's dependencies as a static job
  event without running it, and `POST` sends it to the collector. Verified
  against a local Marquez.
- **Data contracts: what a datasource promises to whoever uses it.** A flow
  that publishes garbage on time is worse than one that fails: the failure is in
  the run history, the garbage is in everybody's dashboards. A datasource can now
  carry a contract — which columns it has, of which type, and the rules its
  values follow — and the rules are checked **every time new data arrives, before
  it is published**: on a refresh from a database or SharePoint and on a flow
  that overwrites the datasource.

  **Two severities, per rule, and nothing in between.** A *warning* does not
  block: the new data is published and the violation is reported. An *error*
  blocks: the new data is not published, the run fails saying which rule broke,
  and the datasource **keeps serving the last good data** — same snapshot, same
  rows, as if the update had never been attempted. The check sits between the
  write and the swap, so there is no moment in which the bad data is readable.

  Nine kinds of rule: column present and of a type, not null, unique (one column
  or several), accepted values, range, pattern, row count, freshness, and a free
  SQL condition that must hold on every row. One evaluator for every engine, so a
  contract means the same thing whether the flow ran on Polars or on BigQuery. A
  rule that cannot be evaluated (its column is gone, the expression does not run)
  does not hold — silence is not consent. Freshness is the only rule that breaks
  without anything arriving, so the scheduler re-reads it as time passes.

  **The state is an icon wherever the datasource appears** — the Explore, the
  Datasources page, the Viewer, and the source nodes of the editor, so whoever
  builds on a datasource sees whether its producer is keeping the promise: a
  plain shield (not checked yet), a shield with a check (respected), with an
  exclamation mark (warnings), with a cross (violated, or the last update was
  refused). Shape and colour both change, and the state is also written out in
  the tooltip. The dialog groups the rules by column and puts next to each one
  its **last result** — how many rows broke it, a few offending values — rather
  than a separate report to cross-reference. *Propose from the data* writes a
  first contract from what the datasource contains today; a history keeps every
  check and every refusal; people who can only read the folder read the contract
  and its report, without the commands.

  **Be told when the state changes.** A contract can carry addresses and an SMTP
  connection, with the same barriers as the failure notice of a flow. One mail
  per *change* of state, not per check — a refresh refused every night says so
  once — and only for what happens on its own: whoever saves a contract or
  presses *Check now* is already looking. The mail is sent by the scheduler from
  a queue, never inside the transaction that publishes the data, and with several
  orchestrators exactly one of them sends it.

  **Export to ODCS.** The contract downloads as an Open Data Contract Standard
  v3.0.2 document (YAML), validated against the official schema: columns with
  logical and physical types, `required` and `unique` for the blocking rules,
  every rule as a quality check with its severity, freshness as a service level.
  Export only: the contract in Tabularia stays the source.
- **Undo, redo, copy and paste in the flow editor.** Ctrl/Cmd+Z and Shift+Z (or
  Y) walk back and forth through the changes to the canvas — a node added, moved,
  deleted, a parameter edited, an edge drawn — and Ctrl/Cmd+C, X, V and D copy,
  cut, paste and duplicate the selected nodes with the edges between them, also
  from one flow to another. A drag is one step, not one per pixel; loading a flow
  or re-attaching a source to its fresh snapshot is not a step at all, because
  undoing it would lead to a state nobody chose. The shortcuts stay out of the
  way while typing in a field or selecting text.
- **The gateway can run in more than one copy, and orchestration scales on its
  own.** One gateway process served about 95 requests a second, and everything
  that was not a request — the scheduler, the running orchestrations, the login
  throttle, who has a flow open — lived in its memory, so a second copy would
  have run every schedule twice. `APP__ROLE` now splits the two jobs: `api`
  answers requests, `orchestrator` runs schedules and flows, `all` (the default)
  does both, exactly as before, for an installation that wants one process.

  An orchestration is a row in `runs` that waits to be claimed: any orchestrator
  takes it with a conditional update, beats while it works, and if it dies the
  others close its runs after a minute instead of leaving them running forever.
  A unique index allows one live orchestration per flow, whichever copy is asked.
  The login throttle and editor presence moved to tables for the same reason.
  Schema changes run once, behind a lock, and only when there is something to
  apply. The Helm chart (1.1.0) deploys the two roles separately; coming from
  chart 1.0.x, scale the old gateway to zero first.

  Found on the way: **the failure notice of a scheduled flow never fired.** It
  looked for runs of kind `flow`, and what the scheduler runs is the
  orchestration. It does now.
- **An observer role: reads the administration panels, writes nothing.** Granted
  by a flag on the person or by a group, like administration itself; an
  administrator is already an observer, because whoever commands sees.

  The split is by **method**, not by panel: every GET on an admin surface accepts
  an observer, every POST, PUT, PATCH and DELETE stays with the administrator. A
  panel declared "read-only" that happened to contain a write route would be a
  silent hole; this way the containment is structural.

  **The panels open, the personal data does not.** They hold emails, IP addresses
  and the trace of who did what — what an administrator needs to decide, and what
  someone who only watches does not need at all. For an observer, addresses are
  masked to `a***@example.com` (the domain stays: it says inside or outside the
  organisation), names are dropped and IPs are omitted. The audit still says
  *what* happened, which is the point of the register, and the mask is stable, so
  "these three actions are the same person" is still visible.

  Also, for everyone and not only for observers: the heavy-query list in the
  Performance tab now empties the arguments of `s3(...)` and `url(...)`.
  ClickHouse masks the secret key in its query log by itself, but not the access
  key, and leaves the endpoint, the bucket and the object path in clear — checked
  against a ClickHouse 24.8. In a list of slow queries none of that says anything
  useful.
- **What an installation open to strangers needed.** Three gaps that were there
  all along, found while planning a public demo.

  Uploading a file asked only for a login — no capability at all — so a
  read-only account could write into the installation's bucket. An upload has no
  folder to ask permission on, which is why it was never gated; the question that
  does make sense is whether this person creates things or only looks at them, so
  it now needs EDIT somewhere.

  The assistant had a ceiling per turn and none per day: a thousand turns under
  the ceiling still cost a thousand times. `AI__MAX_COST_PER_DAY_USD` caps what
  one account can spend between midnights, refused before the stream opens so it
  arrives as an error and not as a broken answer. A turn whose model could not be
  priced counts as zero — not because it was free, but because guessing would be
  worse than admitting we do not know.

  Repeated sign-in attempts had no brake beyond bcrypt: 25 in under seven seconds
  during the audit. Now five attempts pass and the sixth waits, doubling with
  each further failure, counted per (address, email) so an office behind one NAT
  cannot lock itself out and switching account does not reset the count. A
  successful sign-in clears it.

  Also fixed, and it only shows up with several people on one account: the
  assistant's preview slot was scoped per user, so a second question cancelled
  the first person's answer mid-stream. It is scoped per conversation now, which
  is also right for one person with two tabs open.
- **The assistant can answer across two datasources.** It could only ever query
  one, because the SQL node may read nothing but its own input — so a question
  spanning two tables got two separate queries and a total the model added up in
  its head, which is how a confident wrong number happens. It now joins them:
  the model names the second datasource by **id**, never a bucket or a key, and
  the gateway resolves it under the same permissions as everything else, builds
  the join as a flow operation, and runs the SQL on the joined result. The
  allow-list is untouched — the query still sees only `self` — so the capability
  costs nothing in containment: a datasource the caller cannot read cannot be
  joined, and the engine is not even called.
- **A datasource says when it is ready for the assistant.** A table whose fields
  carry no descriptions forces the model to guess from column names, which is
  exactly how it once invented the contents of a table it had never read. The
  catalog now marks the ones that are complete — the table has a description and
  so does every one of its fields — with the same symbol the assistant carries
  in the navigation, so the connection reads without explanation. Short of that,
  the existing counter shows how far along it is, which is the part that invites
  finishing. The rule lives on the server: three surfaces show it, and written
  three times it would drift on the first change.
- **Be told when a scheduled flow fails.** "Schedule it and forget" only works
  if something wakes you: a flow that broke at three in the morning stayed
  broken in silence until someone opened the run history or noticed the data was
  stale. A flow can now carry a list of addresses and an SMTP connection, set
  where the schedule is set, because it is the other half of the same decision.

  Three rules, each of them a choice rather than an omission. Only scheduled
  runs notify — whoever presses Run is already watching the screen, and noise
  teaches people to ignore the real ones. Only the *transition* into failure
  notifies: a broken flow firing every five minutes would send three hundred
  mails a day and by the third nobody reads them, so it speaks again only after
  a run has succeeded in between. And a notice that cannot be sent never changes
  anything — the run has already failed, and an error there would only make it
  harder to understand.

  The addresses go through the same barrier as the email output node: a
  connection that restricts its domains restricts these too, and configuring one
  needs CONNECT on the connection, so a person with only RUN on a flow cannot
  send from someone else's mail server.
- **Conversations with the assistant are saved, and each turn shows what it
  cost.** The history now lives in the gateway database instead of the browser:
  conversations survive a closed tab, and reopening one costs nothing — the
  answers are already there. The chat page lists your own conversations, reopens
  them with their steps and results, and lets you delete them. Under every
  answer, and on the conversation as a whole, is the cost of the call. The
  figure comes from the price data shipped with `pydantic-ai` — we keep no price
  list of our own to go stale. That lookup is scoped to the *provider*, which
  for an OpenAI-compatible endpoint only resolves models that exist at OpenAI
  too, so when it comes back empty we look the same data up by model name. It
  is an estimate from the model's list price, not your provider's invoice, and
  the tooltip says so; `—` means the model could not be priced at all, which is
  not the same as free.
  Two security consequences: the client no longer sends the history, so it can
  no longer forge one (an injected `system` part used to reach the model
  verbatim), and a turn is now capped by cost and input tokens, not only by the
  number of model round-trips. New tables `ai_chats` and `ai_chat_turns`; new
  settings `AI__MAX_COST_PER_TURN_USD` and `AI__MAX_INPUT_TOKENS_PER_TURN`.
  Conversations are private to their author and are deleted with the account.
  The assistant names each conversation itself from the first question, so the
  list reads like a set of topics rather than truncated sentences; a search box
  filters it. While the assistant works, the three-dot placeholder is replaced
  by a status line — a pulsing dot and a sentence naming the phase it is in
  (scanning the catalog, reading the fields of X, querying X, writing the
  answer). The phases are read from the same stream events the steps are read
  from: nothing there is invented. A conversation is created once its first
  turn completes, so an interrupted request no longer leaves an empty one.
- **Security fixes from the 2026-09-19 audit.** Moving a folder now requires
  MANAGE on the folder being moved, not EDIT: with EDIT alone it granted MANAGE
  (and therefore CONNECT) over the whole moved subtree. A folder can no longer
  be moved inside its own subtree. Scheduled datasource refreshes re-check RUN
  and CONNECT every time they fire and switch themselves off when the
  permissions are gone, instead of running forever with the schedule author's
  authority; moving a datasource drops someone else's schedule. The storage
  credentials are stripped from engine error messages, which could carry them
  in clear text out of a ClickHouse syntax error — into a toast, into
  `Run.error_detail` and on to the model provider. The scatter tooltip escapes
  cell values and column names, which reached `innerHTML` unescaped. The SQL
  node's allow-list no longer trusts how the parser labels a node: a dotted
  reference in `FROM`/`JOIN` position is refused whatever its type, closing a
  bypass through `ARRAY JOIN` that read other tables of the server.
  The Ingress now routes every prefix the gateway serves — `/ai`, `/search`,
  `/saved-views`, `/engine-policy` and `/admin/performance` were missing, so on
  Kubernetes those calls fell through to the frontend and got its 404 page.
  Development stack only: published ports are bound to localhost and Nuxt
  DevTools are off — its RPC is unauthenticated and the container has the
  sources mounted writable.
- **A dedicated ClickHouse user for the AI assistant (optional).**
  `CLICKHOUSE_EXTERNAL__AI_USERNAME` / `CLICKHOUSE_EXTERNAL__AI_PASSWORD` (Helm:
  `externalServices.clickhouse.aiUsername`, `secrets.clickhouseAiPassword`): when
  both are set and the transport is `s3`, the assistant's queries run on the
  external ClickHouse as that user instead of the engine's account — a second
  barrier behind the SQL node allow-list. With `readonly = 2` and only
  `CREATE TEMPORARY TABLE, S3` it reads the parquet files and nothing else: no
  `system`, no tables, no `url()`/`file()`. Flows, runs, the Viewer and the
  editor previews keep the main account. Unset = exactly as before. Grants,
  what was verified and the one limit (the `S3` grant also covers writes on
  these versions): `docs/engines/clickhouse-ai-user.md`.
- **Security: the SQL node can only read its own input (allow-list).** On the
  engines that run the query on a real server (external ClickHouse, chDB,
  BigQuery) the free-form SQL node was protected by a deny-list of dangerous
  table functions. A live test of the AI assistant showed it was not enough:
  `merge('db', 'regex')` was not on the list and read another table of the
  server through the node, and `information_schema` listed the tables; on
  BigQuery an unquoted `dataset.table` passed too. The node now parses the query
  (sqlglot, scope-aware) and accepts only `self`/`input`, CTEs in their own
  scope and row generators (`numbers`, `UNNEST`, …); `x IN table`, `dictGet*`,
  `joinGet`, `getSetting` are refused, and a query that cannot be parsed is
  refused rather than waved through. This matters for RBAC: the engine reads
  everything, so a query able to name another table would make the permission
  on the datasource decorative — for flows and, since the assistant, for anyone
  with VIEW. DuckDB (locked in-memory sandbox) and Polars were not affected.
- **Administrator groups, and promotion from the admin page.** A group can be
  marked as an *administrators group*: every member is an administrator for as
  long as they belong to it, and stops being one on leaving. With SSO the
  membership follows the identity provider, so admin rights can be granted from
  there without `OIDC__SUPERUSER_GROUP`. The Users table gains a promote/demote
  switch for the personal flag and shows when someone is admin *through* a
  group. Every path is audited (`user.promote/demote`, `group.promote/demote`,
  `group.admin_join/admin_leave`) and none lets an administrator lock themselves
  out: demoting or deactivating yourself, demoting or deleting your only admin
  group, or leaving it answers 409. New column `groups.is_admin`, added at
  gateway start-up. `/auth/me` reports the effective role.
- **AI assistant (optional).** A chat over the catalog, open to every user,
  built with pydantic-ai against any OpenAI-compatible endpoint (`AI__BASE_URL`,
  `AI__ACCESS_KEY`, `AI__SECRET_KEY`; verified on Scaleway Generative APIs).
  The assistant lists, describes and queries only the datasources the user can
  read; field descriptions reach the model with the columns; queries are one
  read-only `SELECT … FROM self` run by the engine through the `sql` node, with
  capped rows, and each one is written to the audit log (`ai.query`). The page
  shows the steps, the SQL and the result table of every query next to the
  answer. Administrators enable the models in Admin → AI models: none is
  usable by default. The conversation is not stored on the server.
- **Datasource description.** Next to the field descriptions, the Datasources
  page now edits a description of the datasource itself (what it contains,
  what one row is, period, caveats; up to 4,000 characters), saved with the
  same button. The assistant gets a short version when listing the catalog and
  the full text when describing a datasource, and its catalog search matches
  words rather than exact substrings (`anagrafica di test` finds
  `anagrafica_test`), falling back to the full list instead of an empty one.

- **Step-cache written after the answer, and capped.** Every engine used to
  materialise the previous step *inside* the preview: on a 25M-row table the
  external ClickHouse copied 2.4 GB to the bucket at every click (40 s), and
  the next click cancelled and restarted it. The preview now answers after its
  own query and hands the steps to a separate task, which writes each one once
  (a lock on Valkey). Steps above `CACHE__MAX_STEP_ROWS` (default 1M) are not
  cached at all and are remembered as such: a copy as large as the source
  gains nothing over the original parquet. The final output of a run is cached
  under the same cap. The preview reports the cache state of the upstream step
  (`cache_state`, `cache_cap_rows`); the editor shows a mark on the node and a
  hint in its panel when that step is recomputed at every preview, plus one
  warning toast per node and session.
- **Flow editor.** Edges can be removed: a «×» on hover or selection, and
  Delete/Backspace on a selected edge. Operation and Output nodes show the row
  and column counts known from their last preview ("100+" when the preview was
  full), at no extra query.

- **BigQuery engine (optional).** A fifth engine, `bigquery`, runs the
  transformations on Google BigQuery: the parquet files stay in the bucket and
  are read as temporary external tables, results come back through the Storage
  Read API and are written as parquet like the other engines. Needs Google
  Cloud Storage as the object storage and a service account
  (`BIGQUERY__PROJECT`, `BIGQUERY__CREDENTIALS_FILE` or `_B64`). Every query is
  capped by `BIGQUERY__MAXIMUM_BYTES_BILLED` and labelled with the preview tag,
  so a superseded preview is cancelled on the service. Native step-cache: the
  intermediate steps of the editor are written as tables with an expiration in
  the `BIGQUERY__CACHE_DATASET` dataset (default `tabularia_cache`, created by
  the engine; needs "BigQuery Data Editor") by a deferred task, so the preview
  never waits for them and the next clicks read a small native table. Median
  in pivot and `foreach` are not supported on this engine.
- **Google Cloud Storage as object storage.** Works through the S3-compatible
  XML API with HMAC keys. Batch deletes, which GCS does not implement, fall back
  to single deletes; deleting a missing object is not an error on any storage.

- **Automatic development sample.** With `PREVIEW__DEFAULT_SAMPLE_ROWS` > 0
  (Helm: `app.previewDefaultSampleRows`), every source node without a sample
  of its own is read only for its first N rows in editor previews and trial
  runs. The node shows an "automatic sample" badge; users switch it off per
  node with "off (all rows)" or pick their own sample. Scheduled runs and
  "Run in production" are never sampled. Off by default. Meant for
  deployments where every read is billed (remote object storage, pay-per-use
  warehouses).

## 1.0.0 «Appio» — 2026-09-18

First release, named after Appius Claudius Caecus, the censor of 312 BC who
rewrote the citizen rolls and built Rome's first aqueduct: counting,
classifying and cleaning the registers, and the first pipeline. Everything below is what the product does today; see
`docs/deploy/release-checklist.md` for what to do when installing it and for
the known limits.

### What it is
- A visual data-preparation tool: connect a source, build a flow of
  transformation nodes on a canvas, preview every step, publish the result as a
  datasource or write it to a database, S3 or email, schedule it.
- The same flow runs on four interchangeable engines — Polars, DuckDB, chDB and
  an external ClickHouse — with one verified SQL semantics across them (a
  cross-engine correctness suite runs all four on the same "dirty" data).
- A read-only Viewer with pivot, charts and saved views; lineage; a dbt export
  of a flow; an admin area with users, groups, per-project permissions, audit
  log, queue, engine policy, monitoring and performance.

### Sources and destinations
- Files (CSV, TSV, JSON, NDJSON, Excel, Parquet) and databases (PostgreSQL,
  MySQL/MariaDB, ClickHouse, Trino) as sources, with manual and scheduled
  refresh, upstream filters, development sampling and sort keys on import.
- **New in this release:** Excel files on SharePoint as a datasource — a site
  (connection) plus a path in its document library, globs allowed, and a
  sheet; several matching files are stacked into one table with a `_file`
  column. Files must be machine readable (header in the first row, one name
  per column); anything else is rejected naming the file. Not yet exercised
  against a real Microsoft tenant.
- Destinations: datasource, database table (append/replace with post-SQL),
  S3 object or dataset, email attachment; an S3 mirror of the output.

### Access and operations
- Gateway with JWT login and optional OIDC single sign-on (Keycloak, Entra);
  RBAC on users, groups and projects; audit log of logins, changes, runs,
  exports and permissions.
- Helm chart for Kubernetes; Docker Compose for development; Prometheus-style
  metrics scraped by VictoriaMetrics and dashboards in Grafana.

### Notable improvements landed just before the release
- Previews on large tables: Parquet files are now written in row groups of one
  million rows (aggregations on a 25M-row table went from 18.7 s to 0.6 s), the
  ClickHouse client is reused per worker thread, and the synchronous
  materialized-copy feature is off by default.
- A newer preview takes down the one it replaces: clicking through nodes no
  longer queues work nobody will read (eight rapid clicks: the wanted preview
  in 25 s instead of 79 s, and other users are no longer blocked behind it).
- "Also open by …" notice in the flow editor; the datasource refresh spinner is
  driven by the server and survives reloads and scheduled refreshes.
- Timestamps reach the browser with their UTC offset (run times were shown
  shifted by the client's timezone).
- New sign-in screen and a vector logo that follows the theme.
- Admin Performance page: slowest flows, refreshes and previews, queue wait,
  heaviest warehouse queries — with no new table behind it.

### Known limits
- Saving a flow that two people have open is last-write-wins; the editor warns
  who else has it open, and the version history keeps the overwritten work.
- CSV export has no row cap (Excel export stops at the format's 1,048,575 rows).
- In the flow editor, every intermediate step of a preview is materialized to
  the step cache; on very large sources use the source node's development
  sample, or each step costs a full write.
- Sort keys on a datasource cannot be edited after import (re-import to change
  them).
- The SharePoint connector, the new sign-in screen and the admin Performance
  page were verified through the API and headless renders, not clicked
  through in a browser.
