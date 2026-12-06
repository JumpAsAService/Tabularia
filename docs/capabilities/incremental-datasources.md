# Incremental datasources

A datasource read from a database is normally refreshed **whole**: the table or the query is
read again from the first row to the last, and the new file replaces the old one. For a table
of hundreds of millions of rows that grows by a few thousand a night, almost all of that work
reads and writes what was already there.

An **incremental** datasource reads from its source only the rows that are new since the last
refresh and adds them to the ones it holds. The whole refresh stays as it is, and stays the
default: incremental is a choice made on one datasource, and can be left again.

There are two incremental modes:

- **Incremental** adds the new rows beside the ones held: no row is ever replaced.
- **Incremental with replacement by key** first takes out of the datasource every row whose
  **key** is among the new rows' keys, then adds the new rows. A row modified at the source comes
  back and takes the place of its old version (see [below](#replacement-by-key)).

## At a glance

| | |
|---|---|
| Which datasources | The ones read from a database, by a table's name or a query |
| What a refresh reads | The rows whose **cursor** is past the highest one the datasource holds |
| What happens to the rows | They are **added**, as one more file beside the others. With replacement by key, the rows held with the same key go first |
| The cursor | One column: a whole number, a decimal, a date or a timestamp. Not text |
| Rows modified at the source | With replacement by key and a modification time as the cursor, at the next refresh; otherwise with a **sync** |
| Rows deleted at the source | They leave the datasource with a **sync**, which reads everything again |
| Many small files | A **compaction** writes them into one file again, without reading the source |
| On a schedule | The refresh on the datasource's own schedule; the sync and the compaction as cells of a [flow group](flow-groups.md) |
| Who | EDIT on the datasource's folder to choose the mode; RUN and CONNECT to refresh, as always |

## Choosing the mode

1. Create the datasource as usual. Its first import reads everything.
2. Open its row in **Datasources**. Under **Refresh mode** choose **Incremental** and the
   **cursor column**, or **Incremental with replacement by key**, the cursor column and the
   **key columns**, then save.

From then on **Refresh now**, the datasource's schedule and a flow group's Refresh cell all
read only the new rows. To go back, choose **Whole**: the next refresh reads everything and
the datasource is one file again.

## The cursor

The cursor is how a refresh knows which rows are new: it reads the rows whose cursor is
**greater than** the highest one the datasource already holds. So the column must be one
that

- **only grows** as rows are added: a sequence, an identity, a creation time;
- **a row keeps for life**. A modification time is not a cursor for **Incremental**: a row
  modified at the source would be read again and **added a second time**, beside its old
  version. With **replacement by key** it is the cursor to choose: the row read again replaces
  its old version.

What to know before choosing it:

- **Rows whose cursor is empty (NULL) are never read** by an incremental refresh. They reach
  the datasource with a sync.
- **A row committed late with an older cursor is missed** until the next sync. This happens
  when two transactions take their numbers in one order and commit in the other, or when rows
  arrive with a creation time already in the past.
- **Two rows with the same cursor**: if one of them is committed after a refresh has read the
  other, it is not read until a sync. A unique column makes the question disappear.
- A **floating-point** column is taken as a cursor only while its highest value is a whole
  number: some databases hand over an identifier with no declared precision that way. A
  column of real fractions is refused.
- **Text is not offered**: a database orders text by its collation, and the two orders would
  not agree.
- With a **timestamp**, the comparison is made in the database, on the column as it is: an
  index on the cursor column is what makes a refresh as quick as its new rows.

A datasource that holds rows but no value at all in the cursor column cannot be refreshed
incrementally: the refresh fails and asks for another cursor or a sync, instead of reading
everything and adding every row twice.

## What a refresh does

- **New rows**: they are written as one more file, and the datasource is those files read
  together as one table. The flows, the Viewer, the reports and the dashboards read it like
  any other datasource. The run says how many rows it added and in how many files the
  datasource is now.
- **No new rows**: the refresh succeeds, changes nothing and says «0 rows added».
- **The columns changed at the source** (one added, removed, renamed, or of another type): the
  refresh **fails**, naming them, and nothing is added. It keeps failing until a sync is run.
  Nothing is synced by itself.
- **Too many files**: past the ceiling (64 by default, Administration → Settings → Import) the
  refresh fails and asks for a compaction. A scheduled compaction keeps a datasource far from
  it.
- A refresh and a compaction of the same datasource never run together: one waits for the
  other, or is refused while the other runs.

With a [data contract](../governance/data-contracts.md) on the datasource, the contract is
judged on the whole datasource after the rows are added, as after a whole refresh. Today that
means every file is downloaded to be judged, at every refresh: on a very large datasource the
contract costs more than the refresh.

## Replacement by key

With **Incremental with replacement by key** a refresh reads the rows past the cursor, as the
plain incremental mode does, and then:

1. every row the datasource holds whose **key** is among the new rows' keys is taken out;
2. every new row is added, as one more file.

- **The key** is one to twenty columns of the datasource, in the order you click them. A
  floating-point column, a list or a struct cannot be part of a key.
- **NULL equals NULL**: a new row with a NULL in a key column replaces the rows held with a
  NULL in the same place.
- **Repeated keys are all kept**: if several new rows share a key, all of them are added, and
  the run says how many keys came on more than one row.
- **Only the files that hold such a key are written again**, each without those rows; the
  others are not touched. A file left with no rows leaves the datasource. The work of a refresh
  grows with the rows that changed, not with the size of the datasource.
- **The cursor should be a modification time** (`updated_at`, a version number): a row changed
  at the source then has a newer cursor, comes back, and replaces its old version. Everything
  said above about the cursor holds: a NULL cursor is never read, a row committed late with an
  older modification time is missed until a sync.
- **Rows deleted at the source** are not seen by a refresh: they leave with a sync.

The run says the rows added, the rows taken out, and in how many files the datasource is now.

The same mode exists for an Output that writes into a database table: see
[write modes](write-modes.md).

## Sync

A **sync** reads the source whole, exactly as a whole refresh does, and its one file replaces
everything the datasource held. It is what brings in

- the rows modified at the source,
- the rows deleted at the source,
- the rows an incremental refresh could not see (an empty cursor, a late commit),
- the columns that changed.

Run it with **Sync now** on the datasource, or on a schedule with a **Sync** cell in a
[flow group](flow-groups.md). How often is a matter of how much the source changes behind the
cursor: once a week or once a month is common; a table that is only ever added to may never
need one.

## Compaction

Every file costs a little at each query, whatever the query. A **Compact** cell of a
[flow group](flow-groups.md#compacting-a-datasource) writes the files of a datasource into one
again, sorted by the datasource's sort keys, without reading the source. Schedule one after
the refreshes, in a later step of the same group, for example once a night for a datasource
refreshed every hour.

A typical group for a large table:

| Step | Cell | When |
|---|---|---|
| 1 | Refresh the datasource | every run |
| 2 | Compact the datasource | every run |

and a second group, on its own schedule, with one **Sync** cell.

## Databases

The condition on the cursor is written for PostgreSQL, MySQL, MariaDB, ClickHouse, SQL Server,
Oracle and Trino. A query of SQL Server that begins with `WITH` cannot be refreshed
incrementally: make it a view, or write it without `WITH`.

## Related

- [Flow groups](flow-groups.md): the Sync and Compact cells.
- [Scheduling](scheduling.md): the datasource's own schedule.
- [Configuration](../configuration.md): `INGEST__MAX_PARTS`.
