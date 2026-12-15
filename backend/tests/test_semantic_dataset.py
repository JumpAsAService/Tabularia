"""A model asked as a dataset of a dashboard or a report (docs/specs/semantic-model-consumers.md, «Reading a model
dataset» and «The cache»): the rows are the route's, the cap says `truncated`, a timeout stops the query on the
server, and the cache's key is what is computed, never who asks."""
from __future__ import annotations

import time
from datetime import datetime, timezone
from zoneinfo import ZoneInfo

import polars as pl
import pytest

from app.engine.query_tag import current_query_tag
from app.reports import data as rdata
from app.reports import definition as rd
from app.reports import expressions as ex
from app.reports import formats, tile_cache, tiles
from app.reports.errors import ModelUnavailable, OverCap, ReportError
from app.semantic import service
from tests import semantic_fixtures as F
from tests.test_semantic_compile import ruled

UTC = ZoneInfo("UTC")
QUESTION = {"measures": ["Ricavi", "Righe"], "attributes": ["Cliente"], "sort": [{"by": "Cliente", "direction": "asc"}]}


@pytest.fixture
def world(storage, monkeypatch):
    w = F.World(storage)
    monkeypatch.setattr(service, "default_engines", w.engines)
    return w


def settings(monkeypatch, **semantic):
    from app.core import config

    s = config.get_settings().model_copy(deep=True)
    for k, v in semantic.items():
        setattr(s.semantic, k, v)
    monkeypatch.setattr(config, "get_settings", lambda: s)


def as_dataset(w, question=None, cap=1000, **extra):
    return rdata.read_dataset("m", {"semantic": w.payload(question or QUESTION, **extra)}, cap, UTC)


# ── the same rows as the route ───────────────────────────────────────────────
def test_a_question_as_a_dataset_gives_the_rows_of_the_route(world):
    route = world.query(QUESTION)
    ds = as_dataset(world)
    assert ds.rows == route["rows"] and len(ds.rows) > 1
    assert list(ds.columns) == [c["name"] for c in route["columns"]]
    assert ds.table is not None  # in columns: the engine's frame, never Python's dicts
    assert ds.notice is None


def test_the_reports_calculated_fields_work_on_the_rows_of_a_model(world):
    ds = as_dataset(world)
    report = rd.load({"v": 1, "datasets": [{"name": "m", "calculated": [{"name": "Doppio", "expr": "[Ricavi] * 2"}]}]})
    now = datetime(2025, 1, 1, tzinfo=timezone.utc)
    ctx = ex.Context(loc=formats.locale("en"), now=now)
    ctx.datasets = {"m": ds.rows}
    rdata.add_calculated(report, {"m": ds}, ctx, ex.Evaluator())
    assert [r["Doppio"] for r in ds.rows] == [None if r["Ricavi"] is None else r["Ricavi"] * 2 for r in ds.rows]
    assert "Doppio" in ds.columns


def test_a_question_with_row_rules_as_a_dataset_is_the_routes(storage, monkeypatch):
    w = ruled(storage, "Regione")
    monkeypatch.setattr(service, "default_engines", w.engines)
    q = {"measures": ["Righe"], "attributes": ["Regione"]}
    got = as_dataset(w, q, asker={"login": "alice"}, permissions=w.permissions)
    assert got.rows == w.query(q, asker={"login": "alice"}, permissions=w.permissions)["rows"]
    assert {r["Regione"] for r in got.rows} == {"Italia", "Francia"}


def test_whoever_sees_nothing_gets_an_empty_dataset_that_says_so(storage, monkeypatch):
    w = ruled(storage, "Regione")
    monkeypatch.setattr(service, "default_engines", w.engines)
    q = {"measures": ["Righe"], "attributes": ["Regione"]}
    ds = as_dataset(w, q, asker={"login": "stranger"}, permissions=w.permissions)
    assert ds.rows == [] and list(ds.columns) == ["Regione", "Righe"] and ds.notice == "no_rows_visible"


# ── the cap ──────────────────────────────────────────────────────────────────
def test_a_cap_of_three_says_truncated(world, monkeypatch):
    payload = world.payload(QUESTION)
    full = service.query_frame(payload, 1000, 60)
    assert full.truncated is False and full.frame.height > 3
    three = service.query_frame(payload, 3, 60)
    assert three.truncated is True and three.frame.height == 3
    assert three.frame.rows() == full.frame.head(3).rows()  # the first rows of the same answer
    exact = service.query_frame(payload, full.frame.height, 60)
    assert exact.truncated is False  # more than the cap, not as many as it


def test_a_dataset_over_the_cap_stops_the_tiles_saying_how(world, monkeypatch):
    settings(monkeypatch, dataset_max_rows=3)
    with pytest.raises(OverCap, match="more than 3 rows.*coarser grain"):
        as_dataset(world)
    # the least of the two caps: the report's own, when it is smaller
    with pytest.raises(OverCap, match="more than 2 rows"):
        as_dataset(world, cap=2)


def test_the_route_s_ceiling_is_not_the_datasets(world, monkeypatch):
    # the dataset asks as many rows as its cap, not the route's 10 000; its own `limit` is not a part of it
    payload = world.payload({**QUESTION, "limit": 1})
    assert service.query_frame(payload, 1000, 60).frame.height > 1


def test_a_pivot_is_not_a_dataset(world):
    with pytest.raises(ReportError, match="no columns to spread"):
        as_dataset(world, {**QUESTION, "columns": ["Regione"]})


# ── a model that cannot be asked ─────────────────────────────────────────────
def test_a_name_that_is_gone_is_the_models_and_says_so(world):
    with pytest.raises(ModelUnavailable) as e:
        as_dataset(world, {"measures": ["Ricavi netti"], "attributes": ["Cliente"]})
    assert e.value.code == "model" and "Ricavi netti" in e.value.message
    failure = tiles.attempt("t", lambda: as_dataset(world, {"measures": ["Ricavi netti"]}))[1]
    assert failure["code"] == "model"  # the tile's code


# ── the time ─────────────────────────────────────────────────────────────────
class Server:
    """What an engine that runs its query on a server does when it is interrupted: stops it there, by the label of
    the work (ClickHouse's kill_tagged, which the real engine calls from its own interruption handler)."""

    def __init__(self, real):
        self.real, self.queries, self.killed, self.tags = real, [], [], []

    def preview(self, *a, **k):
        self.tags.append(current_query_tag())
        self.queries.append("running")
        try:
            while True:  # the server works, the worker waits in short steps: where an interruption arrives
                time.sleep(0.01)
        except BaseException:
            self.kill_tagged(current_query_tag())
            self.queries.clear()
            raise

    def kill_tagged(self, tag):
        self.killed.append(tag)

    def __getattr__(self, name):
        return getattr(self.real, name)


def test_a_timeout_stops_the_query_on_the_server_and_says_so(world, monkeypatch):
    server = Server(world.engine)
    monkeypatch.setattr(service, "default_engines", lambda name: server)
    settings(monkeypatch, dataset_seconds=1)
    # the schemas and the rules are read by the real engine's own methods; only the query hangs
    started = time.monotonic()
    with pytest.raises(ReportError) as e:
        as_dataset(world)
    assert time.monotonic() - started < 10
    assert e.value.message == "The model took too long: ask at a coarser grain or filter more" and e.value.tag == "timeout"
    assert server.killed == server.tags and server.killed[0].startswith("tab-model:")  # killed by the label it ran under
    assert server.queries == []
    assert current_query_tag() is None  # nothing is left behind
    # and the time over, nothing arrives later in this thread
    time.sleep(0.2)


def test_a_question_that_answers_in_time_is_left_alone(world, monkeypatch):
    settings(monkeypatch, dataset_seconds=30)
    assert as_dataset(world).rows


def test_a_real_duckdb_query_is_interrupted_by_the_deadline():
    from app.semantic.deadline import Overrun, deadline
    import duckdb

    from app.engine.duckdb_engine import _interruptible

    con = duckdb.connect()
    started = time.monotonic()
    with pytest.raises(Overrun):
        with deadline(0.5):
            _interruptible(con, lambda: con.execute("SELECT count(*) FROM range(100000000000) a, range(1000) b").fetchall())
    assert time.monotonic() - started < 8


# ── the cache's key ──────────────────────────────────────────────────────────
def key(w, who, cap=1000, q=None, **extra):
    spec = {"semantic": w.payload(q or {"measures": ["Righe"], "attributes": ["Regione"]}, asker=who, permissions=w.permissions, **extra)}
    return tile_cache.rows_hash(spec, cap)


def test_two_askers_with_other_rules_never_share_a_key_two_with_the_same_rows_do(storage, monkeypatch):
    w = ruled(storage, "Regione")
    monkeypatch.setattr(service, "default_engines", w.engines)
    # carol and dan are both «Italia»; alice is «Italia» and «Francia»; boss is «*»; stranger is no one
    carol, dan = key(w, {"login": "carol"}), key(w, {"login": "dan", "email": "dan@x.com"})
    assert carol == dan  # the same effective rows: one query, one tile
    others = {key(w, {"login": n}) for n in ("alice", "boss", "eu")}
    assert len(others) == 3 and carol not in others
    # a person with no rows shares the key of everyone with no rows, and it is not the key of anyone with some
    nobody = key(w, {"login": "stranger"})
    assert nobody == key(w, {"login": "somebody-else", "groups": ["nobody-at-all"]}) and nobody not in others | {carol}


def test_the_askers_name_is_not_in_the_key_and_the_key_follows_what_is_computed(storage, monkeypatch):
    w = ruled(storage, "Regione")
    monkeypatch.setattr(service, "default_engines", w.engines)
    base = key(w, {"login": "carol"})
    assert key(w, {"login": "carol"}) == base  # stable
    assert key(w, {"login": "carol"}, cap=999) != base  # the cap is a part of it
    assert key(w, {"login": "carol"}, q={"measures": ["Ricavi"], "attributes": ["Regione"]}) != base
    # the key follows the chain and not the request: a slot (or a model's version) that compiles the same shares it
    assert key(w, {"login": "carol"}, slot="other") == base


def test_a_permissions_change_changes_the_key_at_the_next_question(storage, monkeypatch):
    w = ruled(storage, "Regione")
    monkeypatch.setattr(service, "default_engines", w.engines)
    before = key(w, {"login": "carol"})
    grown = pl.concat([F.PERMISSIONS, pl.DataFrame({"utente": ["carol"], "regione": ["Francia"]})])
    F.upload_all(storage, perm0=grown)  # the datasource's new version, at the same place the question names
    assert key(w, {"login": "carol"}) != before


def test_the_key_of_a_question_that_cannot_be_compiled_is_its_own_never_shared_and_not_an_error(world):
    ok = tile_cache.rows_hash({"semantic": world.payload(QUESTION)}, 1000)
    gone = tile_cache.rows_hash({"semantic": world.payload({"measures": ["Nope"], "attributes": ["Cliente"]})}, 1000)
    assert ok != gone and len(gone) == 64
    # ... and is never shared: it holds nothing of the asker, and the read under it may succeed (a moment's failure
    # of the compile, the permissions table's read) with one person's rows
    again = tile_cache.rows_hash({"semantic": world.payload({"measures": ["Nope"], "attributes": ["Cliente"]})}, 1000)
    assert again != gone
