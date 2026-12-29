# Save memory: a flow that finishes with little memory

Status: done. The option is per flow, off by default, and changes runs only.

## The problem

A flow's steps run together: on an external ClickHouse the whole chain is one query, on DuckDB one plan. Two joins
and an aggregation then want their memory at the same time. Every engine writes to disk what does not fit, but not
everything can be written to disk, and what stays in memory adds up with the steps.

Measured on a join of 42 million rows with 12 million, written to an object storage, four CPUs:

| | Whole | In 4 pieces | In 8 | In 16 |
|---|---|---|---|---|
| ClickHouse 24.8, 768 MB a query | fails | 67 s | 81 s | 116 s |
| ClickHouse 24.8, 1 GB a query | 59 s | | | |
| Polars, 1 GB a process | killed | | 81 s | |
| DuckDB, 1 GB a process | 42 s | | | |

Pieces cost time, and more pieces cost more: each one reads the tables again. Below about 500 MB a ClickHouse query
does not fit however small its pieces.

## What the option does

«Save memory» in the flow's options. A run of that flow prefers finishing to being fast:

1. **One heavy step at a time.** The result of a join, «Remove duplicates», a group by and a pivot is kept in a
   temporary file (DuckDB: a temporary table, which spills) before the next step reads it. Light steps (filter,
   compute, select…) are still computed together with what follows them. There is no limit of rows, unlike the step
   cache: the file is of this run alone and is removed at its end, whatever its end.
2. **In pieces, where the engine cannot spill.** The rows are divided by the hash of the step's keys, each piece is
   computed alone, and the pieces are read back together:
   - ClickHouse: joins, and «Remove duplicates» on some columns;
   - Polars: joins, «Remove duplicates», group by. For the duplicates a piece holds the keys alone and gives the places
     of the rows that stay; the rows are then read once more, in their order;
   - DuckDB: none, it spills all of them. «Remove duplicates» on some columns finds the first row of each key by its
     place in the table of the step before: a window over the keys does not spill (12 million of them failed in 1.3 GB).
   As many pieces as the data and the memory ask, from the rows and their average size: one when they fit. At most 64.
3. **Fewer threads** on DuckDB: the CPUs' share, without the extra ones for remote reads.

The input of a step in pieces is computed once and kept, unless it is a source: every piece reads all of it, and
«the first 100 rows» of something without an order, or of a sort with ties, are other rows at every reading.

**Order.** On DuckDB and Polars a sort is kept only when another heavy step follows: with a limit after it, it holds the
first rows alone. ClickHouse reads a file back in no order, so there rows in order are not kept until a step that
neither looks at the order nor hands it on (join, group by, pivot): a sort is computed with what follows it. «Remove
duplicates» on some columns right after a sort is still divided: each piece is sorted, and the result sorted again.

**Loops.** What a loop reads is kept; its iterations are computed as without the option, and go on from the order of
the rows the loop is given. A table for each of hundreds of
iterations took more memory than it saved.

**Types.** A file has no 128-bit integer, no IP address, no time zone but UTC. Columns of those types get their own back
when the file is read, and a column that takes no NULL stays one: ClickHouse gives 0 and not NULL where such a column has
no row. A step with a type no file can hold (an interval, a union of a text and a number from ClickHouse 26.1) is
computed together with the next, as without the option.

**A ClickHouse with no limit to a query** spills at the thresholds of a query of 2 GB (or of the user's limit).

Rows whose key is NULL go to the first piece: `hash(NULL) % n` is NULL, and no piece would have them. The two sides of
a join are divided only when their keys have the same types, whatever the time zone: 5 as an integer and as a float have
different hashes. If they differ, the step is computed whole.

After, on whole runs of the real engines (ClickHouse with 768 MB a query, so one thread): the join ends in 5 pieces and
152 s, «Remove duplicates» on a column of 42 million rows in 9 pieces and 68 s, where without the option it fails.

## What it does not do

- Results are the same rows, of the same types. Rows in order stay so where they do without the option; a join, a group
  by and a pivot give none.
- A preview, a count and a profile are as without it.
- chDB, BigQuery and an external ClickHouse that is sent the data (`push`) ignore it: the run is as before, and the
  option's help says so.
- It is not turned on by itself. An error of memory in a run says that the option exists.

## Where it lives

In the flow's definition, `options.save_memory` (`true`, or absent). No migration: the definition is JSON. It is
therefore part of the versions, the export, Git and the duplicates of a flow.

## Tests

- For each engine and each heavy step, with a number of pieces forced to 3: the same rows as without the option, on
  keys with NULLs, -0.0, text, two columns, and for every kind of join.
- Chains drawn at random (`backend/tests/test_save_memory_random.py`), over twelve kinds of column with NULLs, NaN,
  infinities and -0.0: the result with the option and without has the same rows and types and, after a sort, the same
  order. `SAVE_MEMORY_CHAINS=500` draws more.
- Three chains over 42 million rows, in 1.3 GB a process and 1 GB a query, against the same questions written by hand
  in SQL: the whole content is the same on the three engines.
- Temporary files are removed after a run that ends, one that fails, one that is interrupted.
- The option crosses every way of running a flow.
- Measured again with the tables above, before and after.
