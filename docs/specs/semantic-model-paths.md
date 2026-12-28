# Spec: the fastest path to a semantic model's answer

A question to a materialized [semantic model](semantic-models.md) can be answered from several tables that give the
same figures: the wide table, or any aggregate that covers it. This spec says which tables a run makes, where they
are kept on ClickHouse, and how a question finds the one that costs least.

Decided with the owner on 2026-12-28. No database migration.

## What was measured

ClickHouse 24.8, 5 million rows of facts, 300,000 customers, median of five, query cache off. Every path gave the
same answer. The storage was on the same machine, so the times of the parquet files are the best they can be.

| Read from | Revenue by month | One region, 90 days | 8 tiles at once |
|---|---|---|---|
| Wide table, parquet | 136 ms | 225 ms | 1,313 ms |
| Wide table, on the server | 21 ms | 8 ms | 35 ms |
| Aggregate, parquet | 11 ms | 84 ms | 35 ms |
| Aggregate, on the server | 4 ms | 5 ms | 15 ms |

- An aggregate computed from the server's copy of the wide table takes 0.3–1.9 s, from the parquet 2.4–4.1 s.
- The smallest table is not always the one that reads least: with a selective filter the sorted wide table read
  57,000 rows of 5 million, the aggregate file all of its 788,000.
- `EXPLAIN ESTIMATE` says how many rows a query will read in 4–5 ms.
- States of a distinct count (`uniqExactState`) took 386 ms where the wide table took 114. They are not used.

## Decisions

| Topic | Decision |
|---|---|
| Where the tables live | The parquet files stay what they are: the datasource, the aggregates' files, every engine's way. On ClickHouse each has a **copy on the server**, and that is what questions read |
| How copies replace each other | Each run's files have names of their own, and so do their copies. The run's record is the one pointer: the wide table and every aggregate change **together**, when the run closes. No `CREATE OR REPLACE`: it changes one table at a time, and replicated managed servers refuse `CREATE … AS SELECT` |
| When a copy cannot be made | The parquet is read. A run never fails for a copy, a question never waits for one |
| Which path | The one that reads least, by the server's own estimate when there is a choice to make |
| Which aggregates | Those the author defined, and, when the model asks for them, those **worked out from the questions really asked** |
| Same figures | An aggregate is made from the wide table, and only a table that covers the question exactly is a candidate. The path changes the time, never the answer |

## What a run makes

In order, in the one task that writes the model:

1. the wide table's parquet, as today;
2. on ClickHouse with the models' copies on, the wide table's copy, sorted and indexed. It is only registered: a run
   the data contract then refuses leaves the copy of the run before in its place;
3. the author's aggregates, each read **from that copy** when there is one, and written as parquet;
4. the automatic aggregates (below), the same way;
5. at the end, when the output is really delivered, the copies of every aggregate, and the pins: the wide table's and
   the aggregates' together. The pins of the run before go back to the normal cycle and expire unread.

An aggregate's copy has no smallest size: a few rows on the server still save the round trips to the storage. The
models' copies have a ceiling of their own (256 on a server), apart from the viewer's 32. A wide table under the setting's
smallest size leaves its aggregates on their files too.

## Which path a question takes

`backend/app/semantic/paths.py`. The candidates are the aggregates that cover the question (the rules of
[Aggregates](semantic-models.md#aggregates-what-was-decided), unchanged) and the wide table.

1. No aggregate covers it: the wide table.
2. The smallest one that covers it is on the server and has at most a million rows, or the question filters nothing: that
   one. What another table could save is less than finding it out would cost.
3. Otherwise that one and the wide table are weighed. The weight is the rows to read: for a copy the server's estimate,
   after the primary key and the indexes; for a file every row, five times over and with 200,000 added, which is what the
   storage's round trips and the parquet's decoding cost in the measures above. The lighter answers. The larger aggregates are
   not weighed: they are sorted alike, and what a filter spares of one it spares of the smallest.
4. An estimate that fails or takes more than a second is not an error: the copy counts whole.

An estimate costs a question about 17 ms (three short round trips), so the second is asked for only when the first leaves a
doubt. An estimate is remembered by the text it was asked with. The copies never change once made, so it stays true, and a
dashboard's key and its read take the same path.

The engines with no copies (DuckDB, chDB, BigQuery) keep the rule there was: the smallest aggregate that covers.

`explain` answers `path`: the smallest aggregate and the wide table, each with its rows, its weight when it was needed,
whether it is on the server and which one was chosen.

## Automatic aggregates

`"auto_aggregates": true` in the model, a switch beside the aggregates in the designer. It is on for a model that is
made materialized in the designer, and absent means off. Only a materialized version may be published with it, as with
aggregates.

**The questions.** The gateway reads the model's own successful `semantic_model.query` events of the last 30 days, the
latest 5,000 (one whose lists were too long for the audit is not counted): the designer's, the API's, the dashboards' and the reports'. Of each it takes the **names** only
(measures, attributes, columns, the attributes filtered), never a filter's value nor who asked, and sends the engine
the 100 most frequent shapes with how many times each was asked. The engine takes each filter as one on a single value, which is
what lets it plan for `YTD` and `PREVIOUSYEAR`; whether a table answers is decided again on the real question. The audit has no
index on the model: when it is so large that this takes over 5 seconds, the run goes by the model, as with no history.

**With no history** the shapes are the model's own: the year and month of its main date, alone and with each level of
its hierarchies and each of its text attributes. They weigh little, so real questions soon decide.

**The candidates.** For each shape, the smallest grain that covers it: its attributes, columns and filtered attributes,
the attributes of the row rules (without them nobody who has a rule could use it), the keys that order an attribute.
Then the unions of the most asked ones, since one table may serve two shapes.

**The choice** (`backend/app/semantic/suggest.py`). The rows of each candidate are counted, approximately and in one
read, over the wide table just written. Then, one at a time, the candidate that saves the most rows over all the
questions, given those already chosen and the author's own, until:

- there are 8;
- half of the time a run may take has gone (nothing new is started);
- the next one would save less than 1% of what the questions read;
- a candidate has more than a tenth of the wide table's rows (it is never chosen), or the chosen ones together would
  pass half of them.

A wide table of fewer than 100,000 rows gets none: it answers at once as it is.

Every run chooses again, so the tables follow the questions. A failure here never fails the run: the model has the
author's aggregates and the wide table, as today. The same when the run's time is over while they are being written: those
written are kept. A run that somebody stops fails, and leaves no file.

**What is recorded.** The gateway sends the keys the automatic aggregates may use and records them at launch, so that a
run that dies leaves nothing behind. When the run closes, the record keeps those written, with their grain, rows and
parts. A question is offered them as the author's. The files of the run before are deleted, also when the new one wrote none.

**Places.** The models' copies are at most 256 on a server, and the aggregates stop at 200: the last ones are for the wide
tables, without which a model is read from its files.

**Going back** to a gateway that does not know `auto_aggregates`: it refuses the version that has the key, and switches off its
schedule. Publish the model without it first.

## Settings

None new. The models' copies follow `CLICKHOUSE_EXTERNAL__MATERIALIZE_MODEL_MIN_ROWS`: 0 switches off every copy of a
model, the aggregates' too. The threshold itself is for the wide table.

## Pieces

1. Copies of the aggregates, and aggregates made from the wide table's copy.
2. The choice of the path, and `path` in `explain`.
3. Automatic aggregates: engine, gateway.
4. The designer: the switch, the automatic aggregates that were written, the path in «Show chain», and the choice to ask
   the published version (the draft is never read from the table, so it has no path to show).
5. A trial on a cluster of its own, with an external ClickHouse, on Chromium and Firefox.

## Tests

- Every kind of question answered from each candidate, on ClickHouse, equal to the wide table's answer.
- A run the contract refuses does not replace the pinned copies; a run that succeeds replaces all of them.
- The path: a selective filter goes to the wide table, a broad one to the aggregate; a failed estimate falls back.
- The choice of the aggregates on a known history, with row rules, with distinct counts, with no history.
- A run whose automatic part fails is a success without automatic aggregates.
- Models with neither aggregates nor the switch send the engine what they sent before.

## Not in this spec

- Copies of the tables of a **live** model (2 to 9 times faster in the measures): a step of its own.
- Refreshing an aggregate with only the new rows, approximate distinct counts, projections.
