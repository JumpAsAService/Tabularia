"""The automatic aggregates (app/semantic/suggest.py): what is chosen from what was asked, and the run that writes them. On a
server with its copies: tests/test_semantic_paths_live.py."""
from __future__ import annotations

import datetime as dt
import time

import polars as pl
import pytest

from app.engine.base import DataSource
from app.semantic import model as semmodel
from app.semantic import suggest
from app.semantic.compile import RuleValues
from tests import semantic_fixtures as F
from tests.conftest import upload_df
from tests.semantic_fixtures import agg, modelled, same

Y, M = "Data ordine.year", "Data ordine.month"
KINDS = {"Cliente": "text", "Regione": "text", "Fascia": "text", "Data ordine": "date",
         **{f"Data ordine.{lv}": "int" for lv in semmodel.DATE_LEVELS}, "sales.amount": "float", "sales.cost": "float", "sales.customer_id": "text"}


def asked(measures, attributes, count=1, filters=(), columns=()) -> dict:
    return {"measures": measures, "attributes": attributes, "columns": list(columns), "filters": list(filters), "count": count}


def parsed(**changes) -> semmodel.Model:
    return semmodel.parse(modelled(**changes))


def picked(model, raw, rows_of, wide=1_000_000, given=(), at_most=suggest.MAX_TABLES):
    rules = [RuleValues() for _ in model.row_rules]
    shapes = suggest.shapes_asked(model, raw)
    covered = suggest.candidates(model, shapes, set(KINDS), rules)
    return suggest.choose(shapes, covered, {g: rows_of(g) for g in covered}, wide, list(given), at_most)


# ── the choice ───────────────────────────────────────────────────────────────
def test_the_grain_is_what_the_question_needs_and_no_more():
    m = parsed()
    raw = [asked(["Ricavi"], ["Regione"], 10, filters=[Y])]
    assert picked(m, raw, lambda g: 100) == [("Regione", Y)]


def test_a_union_takes_the_place_of_two_tables_when_only_one_may_be_written():
    m = parsed()
    raw = [asked(["Ricavi"], ["Regione"], 10), asked(["Costi"], [Y], 10)]
    rows = {("Regione",): 10, (Y,): 10, ("Regione", Y): 90}
    assert picked(m, raw, rows.get, at_most=1) == [("Regione", Y)]
    assert picked(m, raw, rows.get)[0] == ("Regione", Y)
    assert len(picked(m, raw, rows.get)) == 1  # what the small ones would still save is nothing beside a million rows


def test_a_distinct_count_gets_the_grain_of_its_groups():
    m = parsed()
    assert picked(m, [asked(["Clienti"], ["Regione"], 5)], lambda g: 10) == [("Regione",)]
    # filtered by another attribute no table can answer it
    assert picked(m, [asked(["Clienti"], ["Regione"], 5, filters=[Y])], lambda g: 10) == []


CONTEXT = [{"name": "Prima", "expression": "PREVIOUSYEAR([Ricavi])"}, {"name": "Finora", "expression": "YTD([Ricavi])"},
           {"name": "Quota", "expression": 'PERCENT([Ricavi], "Regione")'}]


@pytest.mark.parametrize("shape, question, grain", [
    (asked(["Prima", "Ricavi"], ["Regione"], filters=[Y]), {"filters": [{"attribute": Y, "op": "=", "value": 2024}]}, ("Regione", Y)),
    (asked(["Finora"], [M], filters=[Y]), {"filters": [{"attribute": Y, "op": "=", "value": 2024}]}, (Y, M)),
    (asked(["Prima"], ["Regione"], filters=["Data ordine"]), {"filters": [{"attribute": "Data ordine", "op": "=", "value": "2024-03-05"}]}, ("Regione", "Data ordine")),
    (asked(["Prima"], ["Regione"], columns=[Y]), {}, ("Regione", Y)),
    (asked(["Finora"], [M], columns=[Y]), {}, (Y, M)),
    (asked(["Quota"], ["Cliente"], columns=["Regione"]), {}, ("Regione", "Cliente")),
])
def test_what_looks_at_other_periods_and_a_pivot_have_their_table_too(shape, question, grain):
    from app.semantic import aggregates as semagg
    from app.semantic.compile import read_question

    m = parsed(measures=[*F.model()["measures"], *CONTEXT])
    [got] = [set(g) for g in picked(m, [shape], lambda g: 10)]
    assert got == set(grain)
    real = read_question({k: shape[k] for k in ("measures", "attributes", "columns")} | question)
    assert semagg.covers(m, semmodel.Aggregate("", tuple(got)), real.long_form(10) if real.columns else real, [])


def test_the_attribute_of_a_row_rule_is_always_there():
    m = parsed(row_rules=[{"attribute": "Regione", "permissions": {"datasource_id": 9, "who": "utente", "value": "regione"}}])
    assert picked(m, [asked(["Ricavi"], [Y], 5)], lambda g: 10) == [("Regione", Y)]


def test_what_is_too_large_or_saves_too_little_is_left_out():
    m = parsed()
    raw = [asked(["Ricavi"], ["Cliente", "Data ordine"], 1000), asked(["Ricavi"], ["Regione"], 1)]
    assert picked(m, raw, lambda g: 200_000 if "Cliente" in g else 10) == []  # the large one is refused, the other asked once in a thousand
    raw[1]["count"] = 500
    assert picked(m, raw, lambda g: 200_000 if "Cliente" in g else 10) == [("Regione",)]


def test_the_tables_together_stay_under_half_of_the_wide_one():
    m = parsed()
    names = ["Regione", "Cliente", "Fascia", Y, M, "Data ordine.week", "Data ordine.quarter"]
    chosen = picked(m, [asked(["Ricavi"], [n], 10) for n in names], lambda g: 90_000 if len(g) == 1 else 900_000)
    assert len(chosen) == 5


def test_what_the_author_wrote_already_is_not_written_again():
    m = parsed()
    raw = [asked(["Ricavi"], ["Regione"], 10)]
    assert picked(m, raw, lambda g: 10, given=[(frozenset({0}), 10)]) == []
    assert picked(m, raw, lambda g: 10, given=[(frozenset({0}), 500_000)]) == [("Regione",)]


def test_an_old_question_and_a_broken_one_are_not_counted():
    m = parsed()
    raw = [asked(["Gone"], ["Regione"]), asked(["Ricavi"], ["Gone"]), {"measures": "x", "count": 3}, 7, asked(["Ricavi"], ["Regione"], 0),
           asked(["Ricavi"], ["Regione"], True), asked(["Ricavi"], [Y], 2)]
    assert [s.weight for s in suggest.shapes_asked(m, raw)] == [2.0]
    assert suggest.shapes_asked(m, None) == []


def test_with_no_history_the_model_says_what_is_likely():
    m = parsed()
    shapes = suggest.default_shapes(m, KINDS, [])
    by = [s.question.attributes for s in shapes]
    assert by == [[Y, M], [Y, M, "Regione"], [Y, M, "Cliente"], [Y, M, "Fascia"]]
    assert all("Ricavi" in s.question.measures and s.weight < 1 for s in shapes)
    # one real question weighs more than all of them
    assert sum(s.weight for s in shapes) < 1
    # a model with no date is asked by its texts
    m = semmodel.parse({**modelled(), "attributes": [a for a in modelled()["attributes"] if a["name"] != "Data ordine"]})
    assert [s.question.attributes for s in suggest.default_shapes(m, {"Regione": "text", "Cliente": "text"}, [])] == [["Regione"], ["Cliente"]]


def test_the_candidates_are_few_and_quickly_found():
    measures = [{"name": f"M{i}", "expression": f"SUM([sales.amount]) / COUNT() + {i}"} for i in range(60)]
    m = parsed(measures=[*F.model()["measures"], *measures])
    names = ["Regione", "Cliente", "Fascia", Y, M, "Data ordine", "Data ordine.week", "Data ordine.day"]
    raw = [asked([f"M{i % 60}", "Ricavi"], [names[i % 8], names[(i // 8) % 8]] if i % 8 != (i // 8) % 8 else [names[i % 8]], 100 - i, filters=[names[i % 5]])
           for i in range(100)]
    start = time.perf_counter()
    shapes = [*suggest.shapes_asked(m, raw), *suggest.default_shapes(m, KINDS, [])]
    covered = suggest.candidates(m, shapes, set(KINDS), [])
    took = time.perf_counter() - start
    assert 0 < len(covered) <= suggest.MAX_CANDIDATES
    assert took < 5


# ── the counts ───────────────────────────────────────────────────────────────
@pytest.mark.parametrize("engine", [*F.ENGINES, "polars"])
def test_the_rows_of_a_grain_are_about_right_and_a_null_is_a_value(storage, engine):
    i = pl.int_range(0, 20_000)
    df = pl.select(i.alias("id"), (i % 100).alias("Set price; now"), pl.when(i % 7 != 0).then(pl.format("x{}", i % 7)).alias("c.d"),
                   (pl.lit(dt.date(2024, 1, 1)) + pl.duration(days=i % 50)).alias("day"), pl.lit(None, pl.String).alias("none"))
    src = upload_df(storage, df, "semantic/counted.parquet")
    if engine == "polars":
        from app.engine.polars_engine import PolarsEngine

        impl = PolarsEngine(storage=storage)
    else:
        impl = F.engine_named(engine, storage)
    groups = [["Set price; now"], ["c.d"], ["Set price; now", "c.d"], ["day", "none"], ["none"], ["id"]]
    got = impl.distinct_counts(src, groups)
    for g, n in zip(groups, got):
        exact = df.select(g).n_unique()
        assert abs(n - exact) <= max(1, exact * 0.4), (g, n, exact)


# ── the run ──────────────────────────────────────────────────────────────────
ROWS = 6000


def sales(rows: int = ROWS) -> pl.DataFrame:
    i = pl.int_range(0, rows)
    return pl.select(i.alias("id"), pl.format("c{}", i * 7 % 5 + 1).alias("customer_id"),
                     (pl.lit(dt.date(2023, 1, 1)) + pl.duration(days=i * 13 % 1000)).alias("order_date"),
                     pl.when(i % 11 != 0).then((i % 500).cast(pl.Float64)).alias("amount"), (i % 90).cast(pl.Float64).alias("cost"),
                     (i % 7).alias("qty"))


class Run:
    """The task of a model's run, over the fake storage, and the questions asked of what it wrote."""

    def __init__(self, storage, monkeypatch, engine="duckdb", model=None):
        import app.tasks.jobs as jobs
        import app.utils as utils

        self.jobs, self.w = jobs, F.World(storage, engine, model or modelled(), sales=sales())
        monkeypatch.setattr(jobs, "get_engine", lambda name=None: self.w.engine)
        monkeypatch.setattr(jobs, "get_storage_service", lambda: storage)
        monkeypatch.setattr(utils, "get_storage_service", lambda: storage)
        monkeypatch.setattr(suggest, "MIN_WIDE_ROWS", 1000)
        self.key = f"semantic/suggested_{engine}.parquet"

    def __call__(self, shapes, slots=8, side=(), **task):
        plan = self.w.compile(form="flatten")["plan"]
        self.slots = [f"{self.key}-auto-{i}.parquet" for i in range(slots)]
        chains = []
        for i, name in enumerate(side):
            p = self.w.compile(form="aggregate", aggregate=name, wide={"bucket": plan["bucket"], "key": self.key})["plan"]
            chains.append({"name": name, "input_key": self.key, "output_key": f"{self.key}-{i}.parquet", "operations": p["operations"]})
        out = self.jobs.transform_data_task(
            plan["bucket"], plan["input_key"], plan["operations"], self.key, side_outputs=chains or None, engine=self.w.engine_name,
            auto_aggregates={"model": self.w.model, "tables": self.w.tables_sent(), "shapes": shapes, "slots": self.slots}, **task)
        self.flat = {"bucket": plan["bucket"], "key": self.key, "columns": out["columns"], "layout": plan["layout"], "rows": out["rows_written"]}
        self.offered = [{**a, "bucket": plan["bucket"]} for a in out["auto_aggregates"]]
        return out


HISTORY = [asked(["Ricavi", "Margine %"], ["Regione", Y], 20), asked(["Clienti"], ["Regione"], 10), asked(["Costi"], ["Cliente"], 5, filters=[M])]


@pytest.mark.parametrize("engine", F.ENGINES)
def test_the_run_writes_them_and_the_questions_are_answered_from_them(storage, monkeypatch, engine):
    r = Run(storage, monkeypatch, engine)
    out = r(HISTORY)
    assert out["status"] == "success" and out["rows_written"] == ROWS and "side_outputs" not in out
    written = out["auto_aggregates"]
    assert 1 <= len(written) <= 8 and [a["key"] for a in written] == r.slots[:len(written)]
    assert all(set(a) == {"name", "key", "grain", "rows", "parts"} and 0 < a["rows"] <= ROWS / 10 * 1.15 for a in written)
    assert ["Regione"] in [a["grain"] for a in written]
    for q in ({"measures": ["Ricavi", "Margine %"], "attributes": ["Regione", Y]}, {"measures": ["Clienti"], "attributes": ["Regione"]}):
        plain = r.w.query(q, flat=r.flat)
        fast = r.w.query(q, flat=r.flat, aggregates=r.offered, explain=True)
        assert fast["aggregate"] in [a["name"] for a in written]
        assert len(plain["rows"]) == len(fast["rows"]) > 1
        for x, y in zip(plain["rows"], fast["rows"]):
            assert all(same(x[k], y[k]) for k in x)


def test_the_authors_are_there_first(storage, monkeypatch):
    r = Run(storage, monkeypatch, model=modelled(agg("mine", "Regione", Y)))
    out = r([asked(["Ricavi"], ["Regione", Y], 1000)], side=["mine"])
    assert [s["name"] for s in out["side_outputs"]] == ["mine"]
    assert ["Regione", Y] not in [a["grain"] for a in out["auto_aggregates"]]


def test_a_small_table_and_a_run_out_of_time_write_none(storage, monkeypatch):
    r = Run(storage, monkeypatch)
    monkeypatch.setattr(r.jobs, "_soft_limit", lambda: 0.0)
    assert r(HISTORY)["auto_aggregates"] == []
    monkeypatch.undo()
    r = Run(storage, monkeypatch)
    monkeypatch.setattr(suggest, "MIN_WIDE_ROWS", ROWS + 1)
    assert r(HISTORY)["auto_aggregates"] == []


def test_a_failure_here_leaves_the_run_what_it_wrote(storage, monkeypatch):
    r = Run(storage, monkeypatch, model=modelled(agg("mine", "Regione")))
    monkeypatch.setattr(type(r.w.engine), "distinct_counts", lambda *a, **k: (_ for _ in ()).throw(RuntimeError("down")))
    out = r(HISTORY, side=["mine"])
    assert out["status"] == "success" and out["auto_aggregates"] == [] and out["side_outputs"][0]["rows"] == 4
    monkeypatch.undo()
    # one that cannot be written is not said, and the others are
    r = Run(storage, monkeypatch)
    real = type(r.w.engine).run

    def run(self, source, operations, destination, **k):
        if destination.key.endswith("-auto-0.parquet"):
            raise RuntimeError("no space")
        return real(self, source, operations, destination, **k)

    monkeypatch.setattr(type(r.w.engine), "run", run)
    out = r(HISTORY)
    assert out["status"] == "success" and r.slots[0] not in [a["key"] for a in out["auto_aggregates"]] and out["auto_aggregates"]


class SoftTimeLimitExceeded(Exception):
    pass


def test_a_run_that_is_stopped_leaves_no_file(storage, monkeypatch):
    r = Run(storage, monkeypatch, model=modelled(agg("mine", "Regione")))
    monkeypatch.setattr(type(r.w.engine), "distinct_counts", lambda *a, **k: (_ for _ in ()).throw(SoftTimeLimitExceeded()))
    with pytest.raises(SoftTimeLimitExceeded):
        r(HISTORY, side=["mine"])
    assert not [k for k in (r.key, f"{r.key}-0.parquet") if storage.exists(F.BUCKET, k)]


def test_a_run_whose_time_is_over_here_ends_with_what_it_wrote(storage, monkeypatch):
    r = Run(storage, monkeypatch)
    real, late = type(r.w.engine).run, []

    def run(self, source, operations, destination, **k):
        if destination.key.endswith("-auto-1.parquet"):
            late.append(time.monotonic() + 4000)
            monkeypatch.setattr(suggest.time, "monotonic", lambda: late[0])
            raise SoftTimeLimitExceeded()
        return real(self, source, operations, destination, **k)

    monkeypatch.setattr(type(r.w.engine), "run", run)
    out = r(HISTORY)
    assert late and out["status"] == "success" and [a["key"] for a in out["auto_aggregates"]] == r.slots[:1]


def test_with_row_rules_a_person_with_a_rule_is_answered_from_them(storage, monkeypatch):
    m = modelled(row_rules=[{"attribute": "Regione", "permissions": {"datasource_id": 9, "who": "utente", "value": "regione"}}])
    r = Run(storage, monkeypatch, model=m)
    out = r([asked(["Ricavi"], [Y], 5)])
    assert out["auto_aggregates"] and all("Regione" in a["grain"] for a in out["auto_aggregates"])
    perms = upload_df(storage, F.PERMISSIONS, "datasets/perm_auto.parquet")
    who = {"asker": {"login": "alice", "email": "", "groups": []}, "permissions": [{"source": {"bucket": perms.bucket, "key": perms.key}}]}
    q = {"measures": ["Ricavi"], "attributes": [Y]}
    fast = r.w.query(q, flat=r.flat, aggregates=r.offered, explain=True, **who)
    plain = r.w.query(q, flat=r.flat, **who)
    assert fast["aggregate"] and [x["Ricavi"] for x in fast["rows"]] == pytest.approx([x["Ricavi"] for x in plain["rows"]])


def test_the_model_says_true_or_false():
    assert semmodel.parse(modelled(auto_aggregates=True)).auto_aggregates and not parsed().auto_aggregates
    with pytest.raises(semmodel.ModelError, match="auto_aggregates"):
        parsed(auto_aggregates="yes")
