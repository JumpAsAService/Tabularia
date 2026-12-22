"""The columns of a ClickHouse chain, asked once per text and never of the whole chain again.

A chain is one SQL text that wraps the one before it, and nearly every step asks which columns its
input has: a DESCRIBE of the whole text so far. The server analyses every level of it each time, so
the cost of a chain grew with the square of its length (and worse): a question of a semantic model
spent nearly all of its time there. What a step's columns depend on is the step itself and the
columns of its input, so the input, when its columns are known already, is described by an empty
stand-in that has the same names and types: a short text, whatever is underneath."""
from __future__ import annotations

from app.engine.chdb_ops import _lit, _qi
from app.engine.exceptions import EngineError
from app.engine.query_tag import was_interrupted

Schema = list[tuple[str, str]]

# what `chdb_ops.op_sql` names its input: a free query may hold a scalar subquery, which the server
# runs while it analyses the text, so what it answers may depend on the rows
_FREE_SQL = "__tab_input_"


def _stand_in(schema: Schema) -> str:
    """A subquery with the columns of `schema`. `materialize`: a constant is not a column for the
    functions that ask for one. No table function (`null(…)`), which needs a grant of its own."""
    cols = ", ".join(f"materialize(defaultValueOfTypeName({_lit(t)})) AS {_qi(n)}" for n, t in schema)
    return f"(SELECT {cols})"


class DescribedChain:
    """What the contexts of chDB and of the external ClickHouse share: `schema_of`/`columns_of` over
    `_describe`, which each of them sends its own way. The memory dies with the context (one
    question, one run): a file that changes is seen by the next one, and a table or a file a chain
    makes by itself has a new name."""

    def _describe(self, sql: str) -> Schema:
        raise NotImplementedError

    def schema_of(self, sql: str) -> Schema:
        """(name, ClickHouse type) of the SQL fragment's columns."""
        known: dict[str, Schema] = self.__dict__.setdefault("_schemas", {})
        text = f"({sql})"
        got = known.get(text)
        if got is None:
            got = known[text] = self._described(sql, text, known)
        return list(got)

    def columns_of(self, sql: str) -> list[str]:
        return [name for name, _ in self.schema_of(sql)]

    def _described(self, sql: str, text: str, known: dict[str, Schema]) -> Schema:
        short = text
        for inner in reversed(known):  # the last one described is the nearest input
            if len(inner) < len(short) and known[inner] and inner in short:
                short = short.replace(inner, _stand_in(known[inner]))
        if len(short) < len(text) and _FREE_SQL not in short:
            try:
                return self._describe(short[1:-1])
            except EngineError as e:
                if was_interrupted(e):
                    raise
                # the whole text says it, in the words it always had
        return self._describe(sql)
