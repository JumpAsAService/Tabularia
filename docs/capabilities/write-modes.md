# Write modes

An **Output** node that writes to a table of a database, or publishes a Tabularia datasource,
can do it in three ways: the same three for both. The mode is chosen on the node, under
**Write mode**, and is read again at every run.

## At a glance

| Mode | What the run does to the table |
|---|---|
| **Replace** | Empties the table, then inserts all the new rows |
| **Append** | Inserts all the new rows beside the ones already there |
| **Delete and insert (by key)** | Deletes the rows whose key is among the new rows' keys, then inserts all the new rows |

The table is created at the first run if it does not exist, in every mode.

## Delete and insert, by key

Use it when the new rows are the up-to-date version of rows the table may already hold: a
customer that changed, an order that was corrected. Rows of the table whose key does not
appear in the new rows are left alone.

- **The key** is one to twenty columns of the output, chosen on the node. The order in which you
  click them is their order. A floating-point column, a list, a struct or a map cannot be part
  of a key. A flow with this mode and no key does not run.
- **NULL equals NULL.** A row whose key has a NULL in it is matched with the table's rows that
  have a NULL in the same place.
- **Repeated keys are all kept.** If several new rows share a key, none of them is dropped: all
  are inserted, and the run says, under its row in **Runs**, how many keys came on more than one
  row.
- **Running it twice leaves the same rows**: the second run deletes what the first inserted and
  inserts it again.

## What happens if it fails

On PostgreSQL, MySQL, MariaDB, SQL Server and Oracle the deletion and the insertion are **one
transaction**: if the run fails, the table is as it was before.

On **ClickHouse** there is no transaction across the two steps. The run writes the new rows to
a staging table, deletes the old rows with a synchronous `DELETE`, then inserts from the
staging table. If it fails in the middle, **run the flow again**: it brings the table right.
The table must belong to the **MergeTree** family.

On **Trino** the connectors that change tables (Iceberg, Delta Lake) write only one statement
at a time (autocommit), so it goes as on ClickHouse: the new rows are written to a staging table
first, then the old rows are deleted and the new ones inserted. If it fails in the middle,
**run the flow again**. **Replace** works the same way on Trino (the table is emptied, then
filled), and **Append** inserts all the new rows in one statement. Delete and insert and Replace
need a connector that can delete rows.

To compare the key, the staging table takes the table's own column types (and, where the
database has them, its collations), so a key that is text in the table and a number in the flow
is compared as the table's text.

## dbt export

A flow exported to dbt with this mode becomes an `incremental` model with
`incremental_strategy` set to `delete+insert` and a `unique_key` made of the key columns. Most
dbt adapters compare the key with `=`, so there a row whose key has a NULL is not matched and
comes back at every `dbt run`; the export's README says it for each such model.

## Tabularia datasources

An **Output that publishes a datasource** has the same three modes, under **Write mode**:

| Mode | What the run does to the datasource |
|---|---|
| **Replace** | Writes it whole from the flow's output, as one file (as always) |
| **Append** | Adds the flow's output as one more file of the datasource |
| **Delete and insert (by key)** | Takes out the rows whose key is among the output's keys, then adds the output |

- With **Append** and **Delete and insert**, **Overwrite** is ticked and cannot be cleared: to
  append means adding rows to that datasource, to delete and insert means replacing by key the
  rows of that datasource. If every run made a new datasource there would be nothing to append
  to and no key to remove: it would be a replace under another name.
- The **first run** creates the datasource, as one file. From the second run on, the datasource
  is kept in several files: only the files that hold a key that arrives are written again.
- A name already taken by a datasource that no flow published is refused, as always.
- If a refresh or a compaction of the datasource is running, the run is refused with a sentence:
  run the flow again when it is done. If the datasource changes while the run writes into it,
  the run fails and nothing is published.
- **Compact after the run** (off by default): once the output is in, the same run writes the
  datasource into one file again, sorted by its sort keys. Without it, the files add up until a
  compaction (a [flow group](flow-groups.md)'s Compact cell) or the ceiling of files, which asks
  for one. With a data contract, the new version is judged first, and a version the contract
  refuses is neither published nor compacted.
- The dbt export makes such an Output an `incremental` model, with `delete+insert` on its key
  for **Delete and insert**.

A **datasource read from a database** has the same choice as its refresh mode, under
**Refresh mode** in **Datasources**: **Whole** (replace), **Incremental** (append) and
**Incremental with replacement by key** (delete and insert, by a cursor and a key). See
[incremental datasources](incremental-datasources.md#replacement-by-key).
