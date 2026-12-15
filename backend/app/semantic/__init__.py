"""Semantic models: the engine side (docs/specs/semantic-models.md, «Compiling»).

The gateway keeps the model as JSON and resolves its tables; the engine checks the model, compiles a
question into a chain of the flows' own operations and runs it as a preview is run. Three internal routes
(app/api/routes/semantic.py), all POST, all reached by the gateway only, all run on the preview worker:

    request (all three)
        model        the model's JSON (spec «The model»)
        tables       {alias: {source: {bucket, key}, columns?: [{name, dtype}]}}  only these can be read;
                     `columns` spares reading the schema
        permissions  one entry per row rule, in order: {source: {bucket, key}}
        engine       duckdb | chdb | clickhouse | bigquery (default: the engine's default). polars: error
        slot         the preview slot (a newer request on it knocks this one down: 409)

    POST /semantic/check            + keys: bool
        -> {problems: [{path, item, message, pos?, length?}], keys, warnings}
           `path` is the element in the model's JSON (`measures[2].expression`); `pos/length` mark the
           characters of a formula. `keys` (asked for, and read only if there is no problem): per dimension
           {table, on, repeated_keys, max_repeat, rows}; `warnings`: {code: "key_repeats", table, message}.

    POST /semantic/compile          + form: "question" | "flatten" (required), question, asker, now, flat
        -> {empty, plan: {bucket, input_key, operations, columns: [{name, kind, format}], tables, warnings}}
           `operations` is a chain `/tasks/transform-data` and `/tasks/preview` run as it is. `empty` is true
           (no plan) when the row rules show the asker nothing: not an error. With `flatten`, the chain is the
           wide table's: the facts' rows, every attribute (the hidden ones too: a filter may use them) as a column
           named after it (date levels included) and every fact column a measure uses, as `alias.column`. It has NO row rules (it is what a
           model's run writes, for a folder where every reader sees every row) and refuses an `asker`: the
           gateway must never use it to show rows to a person; what a person is shown is a question's answer.

    POST /semantic/query            + question (required; there is no `form`), asker, now, flat, explain
        -> {columns: [{name, kind, format}], rows, truncated, warnings, tables}
           `chain` (the operations: they hold the tables' sources and the values the row rules let the asker see)
           is answered only with `explain: true`, for whoever may see the model's own tables.

    POST /semantic/describe         + question (required), now
        -> {columns: [{name, kind, format, role: "attribute" | "measure", reagg: "sum" | "min" | "max" | null, many}], warnings}
           The columns a question would answer, reading no data (only the tables' schemas). `reagg` is how a consumer
           may roll a measure up (additive.py); `many`: an attribute beyond a many-to-many join. No `columns` in the question.

    POST /semantic/readers          + readers: [{login, email, groups}] (the people who may read a folder)
        -> {rules, readers, lacking_count, lacking: [{login, rules: [attribute]}]}
           Of those readers, who has NOT `*` on every row rule (by the permissions, one pass over each, whoever the
           readers are): they would see only part of the rows when reading the model's written table directly.
    POST /semantic/covers           + owner: {login, email, groups}, recipients: [{login, email, groups}] (at most 200)
        -> {rules, recipients: [{recipient, covers, rule, missing}]}
           Whether each recipient of a scheduled send is entitled to every row the owner (who schedules it) would be
           shown, rule by rule (`*` of the recipient covers; the owner's `*` does not; the owner's values a subset of
           theirs does; AND over the rules). `rule` is the attribute that fails, `missing` how many values (null: all).
           Never a value: only verdicts, so the gateway cannot leak the permissions.
           `lacking` lists the first 50. Without row rules nobody lacks anything.

    question  {measures: [name], attributes: [name or "Name.level"], filters: [{attribute, op, value | values}],
               sort: [{by, direction: asc | desc}], limit: 1..10000 (default 1000)}
              ops: = != < <= > >= in not_in between is_null not_null; the filters are ANDed. A value is a
              literal of the attribute's kind, never SQL. An attribute with `dates: true` has the levels
              year, quarter, month (numbers), day (the date) and week (the Monday of the ISO week).
    asker     {login, email, groups}: needed when the model has row rules (a rule's permissions `who` is
              matched with each name, trimmed and case-insensitive).
    flat      {bucket, key, columns: [{name, dtype}]}: ask the materialized table instead (no joins).

Errors: 422 for what is wrong with the model or the question (the message says what and where), 404
for a source that is gone, 400 for the engine's own errors, 409 for a request knocked down.

The modules: model (the JSON read), formulas (the report parser and checker, for a model's closed
language), check (the problems), sqltext (the report translator, carried to every engine), compile (the
chain), service (what the routes do) and tasks/semantic_jobs (the worker's task).
"""
