# Write modes

An **Output** node that writes to a table of a database can do it in three ways. The mode is
chosen on the node, under **Write mode**, and is read again at every run.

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

On every database except ClickHouse the deletion and the insertion are **one transaction**: if
the run fails, the table is as it was before.

On **ClickHouse** there is no transaction across the two steps. The run writes the new rows to
a staging table, deletes the old rows with a synchronous `DELETE`, then inserts from the
staging table. If it fails in the middle, **run the flow again**: it brings the table right.
The table must belong to the **MergeTree** family.

On **Trino** the mode works only with connectors that can delete rows, such as Iceberg and
Delta Lake.

## dbt export

A flow exported to dbt with this mode becomes an `incremental` model with
`incremental_strategy` set to `delete+insert` and a `unique_key` made of the key columns. Most
dbt adapters compare the key with `=`, so there a row whose key has a NULL is not matched and
comes back at every `dbt run`; the export's README says it for each such model.

## Tabularia datasources

A **datasource read from a database** has the same choice as its refresh mode, under
**Refresh mode** in **Datasources**: **Whole** (replace), **Incremental** (append) and
**Incremental with replacement by key** (delete and insert, by a cursor and a key). See
[incremental datasources](incremental-datasources.md#replacement-by-key).

The same three modes are coming for the Output that publishes a datasource.
