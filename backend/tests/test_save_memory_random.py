"""A flow that saves memory (docs/specs/save-memory.md) against the same flow without: chains drawn at random, over
columns of every kind, whose results must have the same rows, the same types and, after a sort, the same order.

The draws are fixed: a chain that fails is found again by its number. SAVE_MEMORY_CHAINS=500 draws more of them."""
import datetime as dt
import os
import random
import uuid
from collections import Counter
from decimal import Decimal

import polars as pl
import pytest

from app.engine import clickhouse_engine, duckdb_ops
from app.engine.exceptions import EngineError
from tests.conftest import upload_df
from tests.test_save_memory import _run, op, pieces, saver  # noqa: F401 - fixtures

CHAINS = int(os.environ.get("SAVE_MEMORY_CHAINS", "30"))
FROM = int(os.environ.get("SAVE_MEMORY_FROM", "0"))

# every column a chain may use: the type and the values it draws from (None is always among them)
_DAY, _MOMENT = dt.date(2024, 2, 28), dt.datetime(2024, 2, 28, 23, 59, 59, 123456)
KINDS = {
    "k": (pl.Int64, [1, 2, 3, 5, 8, -1, 2**40]),
    "u": (pl.UInt64, [0, 1, 2**63 + 5, 7]),
    "i": (pl.Int8, [-1, 0, 1, 2]),
    "f": (pl.Float64, [0.0, -0.0, 1.5, float("inf"), float("nan"), -2.5]),
    "g": (pl.Float32, [0.0, -0.0, 0.5, float("-inf"), float("inf"), 3.0]),
    "d": (pl.Decimal(12, 3), [Decimal("1.500"), Decimal("-7.125"), Decimal("0.000")]),
    "s": (pl.String, ["", "a", "A", "è", "a b", "null", "日本"]),
    "b": (pl.Boolean, [True, False]),
    "day": (pl.Date, [_DAY + dt.timedelta(days=n) for n in range(4)] + [dt.date(1965, 1, 1)]),
    "t": (pl.Datetime("us"), [_MOMENT + dt.timedelta(hours=n) for n in range(4)]),
    "z": (pl.Datetime("us", "UTC"), [_MOMENT.replace(tzinfo=dt.timezone.utc) + dt.timedelta(hours=n) for n in range(4)]),
    "empty": (pl.Float64, []),
}
NUMBERS = ("k", "i", "f", "g", "d")


def _table(rows: int, unique: str, seed: int) -> pl.DataFrame:
    rnd = random.Random(seed)
    cols = {unique: pl.Series(range(rows), dtype=pl.Int64)}
    for name, (dtype, values) in KINDS.items():
        cols[name] = pl.Series([rnd.choice([*values, None]) for _ in range(rows)], dtype=dtype, strict=False)
    return pl.DataFrame(cols).sample(fraction=1, shuffle=True, seed=seed)


class Draw:
    """A chain drawn step by step, with what is known of its rows: the columns and their kinds, the columns that tell
    every row from the others (None: there are none), whether the rows have one order."""

    def __init__(self, seed: int, right):
        self.rnd, self.right, self.n = random.Random(seed), right, 0
        self.cols, self.key, self.ordered = {"id": "k", **{c: c for c in KINDS}}, ["id"], False
        self.ops = []
        for _ in range(self.rnd.randint(2, 6)):
            step = self.rnd.choice(["filter", "sort", "sort", "limit", "unique", "unique_by", "group", "group", "join",
                                    "join", "pivot", "sql", "loop", "compute", "union", "fill"])
            if made := getattr(self, step)():
                self.ops.append(made)
        if self.key and self.rnd.random() < 0.5:
            self.ops.append(self.sort())

    def pick(self, kinds=None, least=1, most=1) -> list[str]:
        some = [c for c, kind in self.cols.items() if kinds is None or kind in kinds]
        return self.rnd.sample(some, min(len(some), self.rnd.randint(least, most)))

    def new(self, name: str) -> str:
        self.n += 1
        return f"{name}_{self.n}"

    def filter(self):
        c = self.pick(("k", "i"))
        return c and op("filter", column=c[0], operator=self.rnd.choice(["ge", "le", "ne"]), value=self.rnd.randint(-1, 5))

    def sort(self):
        by = list(dict.fromkeys(self.pick(most=2) + (self.key or [])))
        if not by:
            return None
        self.ordered = bool(self.key)
        return op("sort", by=by, descending=[self.rnd.random() < 0.5 for _ in by])

    def limit(self):
        return op("limit", n=self.rnd.choice([1, 20, 150, 40_000])) if self.ordered else None

    def unique(self):
        kept = None
        if self.rnd.random() < 0.7:  # else every row is another one already
            kept = self.pick(least=2, most=4)
            self.ops.append(op("select", columns=kept))
            self.cols = {c: self.cols[c] for c in kept}
        self.key = kept or self.key
        # the first of each is where the order puts it: the rows are in one order still only if they are all different
        self.ordered = self.ordered and not kept
        return op("unique")

    def unique_by(self):
        by = self.pick(least=1, most=2)
        if not self.ordered or not by:
            return None
        self.key = by
        return op("unique", subset=by)

    def group(self):
        by, over = self.pick(("s", "i", "b", "day", "z", "f", "d", "u", "k"), most=2), self.pick(NUMBERS, most=3)
        over = [c for c in over if c not in by]
        if not by or not over:
            return None
        aggs = []
        for c in over:
            funcs = ["sum", "count", "min", "max", "median", "median", "n_unique"] + (["first", "last"] if self.ordered else [])
            aggs += [{"column": c, "func": f, "alias": self.new(f)} for f in self.rnd.sample(funcs, 2)
                     if not (f in ("min", "max") and self.cols[c] in "fg")]  # a NaN is the largest or none: the engine's
        if not aggs:
            return None
        self.cols = {**{c: self.cols[c] for c in by}, **{a["alias"]: "k" for a in aggs if a["func"] in ("count", "n_unique")},
                     **{a["alias"]: "other" for a in aggs if a["func"] not in ("count", "n_unique")}}
        self.key, self.ordered = by, False
        return op("group_by", by=by, aggregations=aggs)

    def join(self):
        on = [c for c in self.pick(tuple(KINDS), most=2) if self.cols[c] == c and c not in ("empty", "f", "g")]
        if not on:
            return None
        how = self.rnd.choice(["inner", "left", "right", "full", "semi", "anti"])
        names = {c: self.new(c) for c in ("rid", *KINDS) if c not in on}
        steps = [op("filter", column="rid", operator="lt", value=self.rnd.choice([0, 12, 40])), op("rename", mapping=names)]
        if self.rnd.random() < 0.4:
            steps.insert(self.rnd.randint(0, 1), self.rnd.choice([op("unique"), op("sort", by=["rid"])]))
        if how not in ("semi", "anti"):
            self.cols.update({new: ("k" if c == "rid" else c) for c, new in names.items()})
            self.key = self.key and [*self.key, names["rid"]]
        self.ordered = False
        return op("join", right={"source": self.right.model_dump(), "operations": steps}, how=how, on=on)

    def pivot(self):
        index, over, on = self.pick(("s", "day", "k")), self.pick(NUMBERS), self.pick(("b", "i"))
        if not (index and over and on) or len({*index, *over, *on}) < 3:
            return None
        self.cols, self.key, self.ordered = {index[0]: self.cols[index[0]]}, index, False
        return op("pivot", index=index, on=on[0], values=over[0], func=self.rnd.choice(["sum", "count", "median", "n_unique"]))

    def sql(self):
        if self.key and self.rnd.random() < 0.5:
            self.ordered = True
            return op("sql", query=f"SELECT * FROM self ORDER BY {', '.join(f'{c} DESC NULLS LAST' for c in self.key)}")
        c = self.pick(("k", "i"))
        self.ordered = False
        return c and op("sql", query=f"SELECT * FROM self WHERE {c[0]} IS NOT NULL")

    def loop(self):
        c = self.pick(("i",))
        if not c:
            return None
        body, items = [op("filter", column=c[0], operator="eq", value="{{v}}")], self.rnd.sample([-1, 0, 1, 2], self.rnd.randint(1, 4))
        if self.ordered and self.rnd.random() < 0.6:  # the iterations go on from the order of what they are given
            body.append(op("unique"))
            if made := self.unique_by():
                body.append(made)
                self.key = self.key and list(dict.fromkeys([c[0], *self.key]))
        if self.key and self.rnd.random() < 0.6:
            body.append(op("sort", by=self.key))
            self.ordered = True
            if self.rnd.random() < 0.7:
                body.append(op("limit", n=self.rnd.choice([3, 1000])))
        self.ordered = self.ordered and len(items) == 1
        return op("foreach", items=[{"v": v} for v in items], body=body)

    def compute(self):
        c, name = self.pick(("k", "i")), self.new("c")
        if c:
            self.cols[name] = "k"
        return c and op("compute", columns=[{"name": name, "expr": f"{c[0]} + 1"}])

    def union(self):
        if not set(KINDS) <= set(self.cols):
            return None
        self.key, self.ordered = None, False
        self.cols["rid"] = "k"
        return op("union", right={"source": self.right.model_dump(), "operations": []})

    def fill(self):
        c = self.pick(("s",))
        return c and op("fill_null", columns={c[0]: "?"})


def _plain(df: pl.DataFrame, in_order: bool) -> pl.DataFrame:
    """The rows to compare: without the sign of a zero, which is the engine's choice, and put in one order when they
    have none of their own. Two NaN are equal."""
    df = df.with_columns(pl.col(pl.Float64, pl.Float32) + 0.0)
    return df if in_order else df.sort(df.columns, nulls_last=True)


def _outcome(engine, source, ops, **kwargs):
    try:
        return _run(engine, source, ops, **kwargs)
    except EngineError as e:
        return e


@pytest.mark.parametrize("little", [False, True])
def test_the_result_is_the_same_with_and_without(saver, pieces, monkeypatch, little):  # noqa: F811
    """`little` memory: the ways an engine takes on its own when it has little, against those it takes when it has a lot."""
    name, table = type(saver).__name__, uuid.uuid4().hex
    if name == "PolarsEngine" and little:
        return  # it has one way

    def memory(is_little: bool) -> None:
        if name == "DuckDBEngine":  # a median by a sort
            monkeypatch.setattr(duckdb_ops, "_medians_fit", lambda *_: not is_little)
        elif name == "ClickHouseEngine":  # a limit to a query: repeated rows are removed by grouping them
            monkeypatch.setattr(saver.cfg, "max_memory_usage", 1_500_000_000 if is_little else 0)

    rows = 300
    if name == "ClickHouseEngine":
        # a file of one row group is read on one thread, and its rows are in order by luck
        rows = 60_000
        monkeypatch.setitem(clickhouse_engine._PARQUET_OUT, "output_format_parquet_row_group_size", 4_000)
    left = upload_df(saver.storage, _table(rows, "id", 1), f"datasets/{table}-l.parquet")
    right = upload_df(saver.storage, _table(40, "rid", 2), f"datasets/{table}-r.parquet")
    wrong, seen = [], Counter()
    for seed in range(FROM, FROM + CHAINS):
        pieces.n = 2 + seed % 5
        drawn = Draw(seed, right)
        memory(False)
        whole = _outcome(saver, left, drawn.ops)
        memory(little)
        saved = _outcome(saver, left, drawn.ops, save_memory=True)
        steps = [o["type"] for o in drawn.ops]
        if isinstance(whole, EngineError) or isinstance(saved, EngineError):
            seen["refused"] += 1
            if type(whole) is not type(saved):
                wrong.append(f"{seed} {steps}: without «{str(whole)[:300]}», with «{str(saved)[:300]}»")
            continue
        seen["compared"] += 1
        seen["in order"] += drawn.ordered
        seen["rows"] += whole.height
        if whole.schema != saved.schema:
            wrong.append(f"{seed} {steps}: types " + str([(c, whole.schema.get(c), saved.schema.get(c)) for c in
                         {**whole.schema, **saved.schema} if whole.schema.get(c) != saved.schema.get(c)] or "in another order"))
            continue
        if not _plain(whole, drawn.ordered).equals(_plain(saved, drawn.ordered)):
            same = _plain(whole, False).equals(_plain(saved, False))
            wrong.append(f"{seed} {steps}: " + ("the order" if same else f"{whole.height} and {saved.height} rows"))
    print(name, dict(seen), "pieces asked", pieces.asked)
    assert not wrong, f"{len(wrong)} chains of {CHAINS}:\n" + "\n".join(wrong)
    assert seen["compared"] >= CHAINS * 0.9 and seen["rows"] and (pieces.asked or name == "DuckDBEngine")
