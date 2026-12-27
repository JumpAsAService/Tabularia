"""The additional external ClickHouse servers (docs/specs/clickhouse-servers.md), as the engine sees them.

What these tests pin: a server is one entry of the panel's values, all right or not there; nothing of it comes from
the default server; a process keeps the connection it started with and follows the limits; the copies of a server are
its own, on Valkey and on the server, even when two entries are one address and one database; one that is off stops
neither the others nor their sweeps; no password is ever shown; and an installation with one server sees no change.
"""
import json
import logging
import os
import time

import pytest

from app.core import clickhouse_servers, panel_settings
from app.core.config import ClickHouseExternalSettings, get_settings, settings_from_env
from app.core.crypto import encrypt_secret
from app.core.redaction import redact_secrets
from app.engine import EngineError, base, clickhouse_engine, matview
import app.engine as engines_package
from app.engine import clickhouse_engine_ids, engine_catalog, get_engine
from app.engine.clickhouse_engine import ClickHouseEngine
from app.engine.matview import MatViewStore, RegistryKeys
from app.observability import preview_stats
from tests.fakes import FakeRedis, FakeStorage
from tests.test_matview import FakeCtx

NIGHT = "clickhouse_server.nightly"
PEOPLE = "clickhouse_server.people"


def _row(**fields):
    return {"label": "Nightly runs", "host": "ch-night.example", "username": "tab",
            "password": encrypt_secret("s3gr3ta-notte"), **fields}


def _codes(key, row):
    return [(e.get("field", ""), e["code"]) for e in panel_settings.validate({key: row}, settings_from_env())[1]]


def _started_with(**rows):
    """A process that starts now, with these servers."""
    panel_settings.write({clickhouse_servers.PREFIX + name: row for name, row in rows.items()})
    panel_settings.forget()
    get_settings()


@pytest.fixture(autouse=True)
def _no_engine_of_another_test():
    get_engine.cache_clear()
    clickhouse_servers._made.clear()
    yield
    get_engine.cache_clear()
    clickhouse_servers._made.clear()


# ── what is accepted ──────────────────────────────────────────────────────

def test_a_server_is_accepted_whole():
    assert _codes(NIGHT, _row()) == []
    assert _codes(NIGHT, _row(port=8443, secure=True, transport="push", max_execution_time=60, max_memory_usage=2 ** 33,
                              query_cache_seconds=0)) == []


@pytest.mark.parametrize("key", ["Nightly", "a", "a_b", "1a", "abcdefghijklmnopqrstuvwxy", "", "ab\n"])
def test_a_name_has_one_shape(key):
    assert _codes(clickhouse_servers.PREFIX + key, _row()) == [("", "name")]


@pytest.mark.parametrize("row, said", [
    ("ch.example", [("", "object")]),
    (None, [("", "object")]),
    ({}, [("label", "required"), ("host", "required")]),
    (_row(label="  "), [("label", "required")]),
    (_row(label="x" * 61), [("label", "too_long")]),
    (_row(label="two\nlines"), [("label", "text")]),
    (_row(host=""), [("host", "required")]),
    (_row(host="https://ch.example"), [("host", "format_host")]),
    (_row(port=70_000), [("port", "max")]),
    (_row(port="8123"), [("port", "integer")]),
    (_row(password="in-chiaro"), [("password", "secret")]),
    (_row(transport="ftp"), [("transport", "choice")]),
    (_row(max_execution_time=-1), [("max_execution_time", "min")]),
    (_row(color="red"), [("color", "unknown")]),
])
def test_what_is_wrong_is_said_field_by_field(row, said):
    assert _codes(NIGHT, row) == said


def test_a_server_with_a_mistake_is_not_there_and_the_others_are():
    good, _ = panel_settings.validate({NIGHT: _row(port=0), PEOPLE: _row(), "cache.max_steps_mb": 1}, settings_from_env())
    assert NIGHT not in good and PEOPLE in good


def test_seven_at_most():
    keys = [f"{clickhouse_servers.PREFIX}s{i}" for i in range(9)]
    good, errors = panel_settings.validate({k: _row() for k in reversed(keys)}, settings_from_env())
    assert sorted(good) == keys[:7]
    assert [(e["key"], e["code"], e["limit"]) for e in errors] == [(k, "too_many", 7) for k in keys[7:]]


# ── what a process holds ──────────────────────────────────────────────────

def test_nothing_comes_from_the_default_server(monkeypatch):
    """The environment speaks of another machine: its database, user and limits are not this one's."""
    monkeypatch.setenv("CLICKHOUSE_EXTERNAL__HOST", "ch.default")
    monkeypatch.setenv("CLICKHOUSE_EXTERNAL__DATABASE", "of_the_default")
    monkeypatch.setenv("CLICKHOUSE_EXTERNAL__S3_ENDPOINT", "http://of-the-default:9000")
    monkeypatch.setenv("CLICKHOUSE_EXTERNAL__MAX_EXECUTION_TIME", "7")
    _started_with(nightly=_row())
    cfg = clickhouse_servers.config("nightly")
    own = {f: i.default for f, i in ClickHouseExternalSettings.model_fields.items()}
    assert cfg.host == "ch-night.example" and cfg.password.get_secret_value() == "s3gr3ta-notte"
    for field in ("database", "s3_endpoint", "max_execution_time"):
        assert getattr(cfg, field) == own[field], field


def test_the_connection_is_the_one_of_the_start_and_the_limits_follow():
    _started_with(nightly=_row(max_execution_time=60))
    panel_settings.write({NIGHT: _row(host="ch-new.example", label="Night", max_execution_time=90)})
    cfg = clickhouse_servers.config("nightly")
    assert (cfg.host, cfg.max_execution_time, clickhouse_servers.label("nightly")) == ("ch-night.example", 90, "Night")
    panel_settings.forget()
    get_settings()
    assert clickhouse_servers.config("nightly").host == "ch-new.example"


def test_a_server_added_or_removed_waits_for_the_process_to_start_again():
    _started_with(nightly=_row())
    panel_settings.write({PEOPLE: _row(host="ch-people.example")})
    assert list(clickhouse_servers.configs()) == ["nightly"]  # a run on it is not cut half way
    panel_settings.forget()
    get_settings()
    assert list(clickhouse_servers.configs()) == ["people"]


def test_the_settings_of_a_server_are_made_once_until_they_change():
    _started_with(nightly=_row())
    first = clickhouse_servers.config("nightly")
    assert clickhouse_servers.config("nightly") is first
    panel_settings.write({NIGHT: _row(max_execution_time=5)})
    assert clickhouse_servers.config("nightly") is not first


# ── the passwords ─────────────────────────────────────────────────────────

def test_no_password_is_shown_or_logged(caplog):
    row = _row(ai_password=encrypt_secret("s3gr3ta-ai-notte"))
    caplog.set_level(logging.INFO, logger="app.core.panel_settings")
    _started_with(nightly=row)
    assert NIGHT in caplog.text  # that there is one is said…
    for secret in ("s3gr3ta", row["password"], row["ai_password"]):
        assert secret not in caplog.text  # …its passwords are not
    assert clickhouse_servers.shown(row) == {**row, "password": True, "ai_password": True}
    assert panel_settings.shown(NIGHT, _row(password="")) == _row(password="") | {"password": False}
    text = redact_secrets("cannot log in with s3gr3ta-notte nor s3gr3ta-ai-notte")
    assert text == "cannot log in with *** nor ***"

    from app.api.routes.panel_settings import read

    said = json.dumps(read())
    assert row["password"] not in said and row["ai_password"] not in said


# ── the engines ───────────────────────────────────────────────────────────

def test_the_servers_are_engines_after_the_default_one():
    before = [e["id"] for e in engine_catalog()]
    default_ids = clickhouse_engine_ids()
    _started_with(nightly=_row(), people=_row(label="People", host="ch-people.example"))
    after = engine_catalog()
    at = before.index("clickhouse") + 1
    assert [e["id"] for e in after] == before[:at] + ["clickhouse:nightly", "clickhouse:people"] + before[at:]
    assert clickhouse_engine_ids() == default_ids + ["clickhouse:nightly", "clickhouse:people"]
    assert [(e["label"], e["available"]) for e in after[at:at + 2]] == [("Nightly runs", True), ("People", True)]


def test_a_server_the_process_does_not_know_is_said_plainly():
    with pytest.raises(EngineError, match="The ClickHouse server «nightly» is not one this installation has"):
        get_engine("clickhouse:nightly")
    _started_with(nightly=_row())  # and the refusal is not remembered
    assert get_engine("clickhouse:nightly").engine_name == "clickhouse:nightly"


def _engine(server=None, **cfg):
    eng = ClickHouseEngine(storage=FakeStorage(), cache=_Cache(), server=server,
                           cfg=None if server else ClickHouseExternalSettings(host="ch.default", **cfg))
    return eng


class _Cache:
    def __init__(self):
        self.redis = FakeRedis()


def test_an_engine_works_on_its_own_server_and_speaks_the_same_dialect():
    _started_with(nightly=_row(max_execution_time=60))
    night, default = _engine("nightly"), _engine()
    assert (night.engine_name, night.cfg.host) == ("clickhouse:nightly", "ch-night.example")
    assert (default.engine_name, default.cfg.host, default.server) == ("clickhouse", "ch.default", None)
    assert clickhouse_engine.ClickHouseContext.engine_name == "clickhouse"
    panel_settings.write({NIGHT: _row(max_execution_time=5)})
    assert night.cfg.max_execution_time == night.matviews.cfg.max_execution_time == 5


def test_two_servers_never_share_a_connection(monkeypatch):
    """One address, one user and two passwords, one of them wrong: the second must not work on the first's client."""
    import clickhouse_connect

    made = []
    monkeypatch.setattr(clickhouse_connect, "get_client", lambda **k: made.append(k) or object())
    monkeypatch.setattr(clickhouse_engine, "_CLIENTS_PER_THREAD", type("T", (), {})())
    _started_with(nightly=_row(), people=_row(password=encrypt_secret("un-altra-password")))
    night, people = _engine("nightly"), _engine("people")
    first = night._client()
    assert night._client() is first and people._client() is not first
    assert [k["password"] for k in made] == ["s3gr3ta-notte", "un-altra-password"]


def test_the_previews_statistics_name_the_defined_servers_only():
    _started_with(nightly=_row())
    assert preview_stats._engine_label("clickhouse:nightly") == "clickhouse:nightly"
    assert preview_stats._engine_label("clickhouse:whatever") == "unknown"
    assert preview_stats._engine_label("clickhouse") == "clickhouse"


# ── the copies on the servers ─────────────────────────────────────────────

def test_the_default_servers_registry_does_not_move():
    """Written out: under another name, the copies there today would all look orphaned."""
    keys = RegistryKeys.of(None)
    assert (keys.index_set, keys.atime_zset, keys.pinned_hash) == (matview.INDEX_SET, matview.ATIME_ZSET, matview.PINNED_HASH)
    assert keys.index_set == "dataprep:matview" and MatViewStore(FakeRedis(), _cfg()).prefix == "_mv_"
    ours = RegistryKeys.of("nightly")
    assert ours.index_set == "dataprep:matview@nightly"
    assert not set(vars(ours).values()) & set(vars(keys).values())


def _cfg(**kw):
    return ClickHouseExternalSettings(**{"host": "ch.example", "transport": "s3", "materialize_min_rows": 1_000_000,
                                         "materialize_database": "mv", "materialize_ttl_seconds": 1800, **kw})


def test_two_entries_on_one_database_do_not_sweep_each_other():
    """One address and one database, as two users of it: each sweep drops what has its prefix and is not in its
    registry. With one prefix the copies of one would be the orphans of the other."""
    rows = {"materialize_min_rows": 1_000_000, "materialize_database": "mv", "materialize_ttl_seconds": 1800}
    _started_with(nightly=_row(**rows), night=_row(**rows))
    redis, ctx = FakeRedis(), FakeCtx(rows=5_000_000)
    stores = [MatViewStore(redis, _cfg()), MatViewStore(redis, clickhouse_servers.config("nightly"), "nightly"),
              MatViewStore(redis, clickhouse_servers.config("night"), "night")]
    source = base.DataSource(bucket="b", key="k.parquet")
    for store in stores:
        assert store.resolve(ctx, source)
    tables = sorted(ctx.tables)
    assert len(tables) == 3
    for name in ctx.tables:
        ctx.tables[name] = time.time() - 10_000  # made long ago: only the registry says they are in use
    for store in stores:
        assert store.evict(ctx, 1800) == 0
    assert sorted(ctx.tables) == tables
    # and what is an orphan of one goes away with its sweep only
    ctx.tables["_mvs_nightly_" + "0" * 32] = time.time() - 10_000
    assert [s.evict(ctx, 1800) for s in (stores[0], stores[2], stores[1])] == [0, 0, 1]


@pytest.fixture
def sweeps(monkeypatch):
    """The sweep's task on three servers, each engine's outcome as given."""
    from app.tasks import jobs

    outcomes: dict = {}
    asked: list = []

    class Engine:
        def __init__(self, engine_id):
            self.id, self.cfg = engine_id, _cfg()

        def evict_matviews(self):
            asked.append(self.id)
            if isinstance(outcomes[self.id], Exception):
                raise outcomes[self.id]
            return outcomes[self.id]

    monkeypatch.setattr(engines_package, "clickhouse_engine_ids", lambda: list(outcomes))
    monkeypatch.setattr(jobs, "get_engine", Engine)
    return jobs.evict_matview_task, outcomes, asked


def test_a_server_that_is_off_does_not_stop_the_other_sweeps(sweeps):
    task, outcomes, asked = sweeps
    outcomes.update({"clickhouse": 2, "clickhouse:nightly": RuntimeError("off"), "clickhouse:people": 3})
    assert task() == {"removed": 2, "ttl_seconds": 1800, "servers": {
        "clickhouse:nightly": {"error": "off"}, "clickhouse:people": {"removed": 3, "ttl_seconds": 1800}}}
    outcomes["clickhouse"] = RuntimeError("the default one is off")
    asked.clear()
    with pytest.raises(RuntimeError, match="the default one is off"):
        task()  # as it always failed…
    assert asked == ["clickhouse", "clickhouse:nightly", "clickhouse:people"]  # …after the others' turn


def test_with_one_server_the_sweep_answers_as_it_did(sweeps):
    task, outcomes, _ = sweeps
    assert task() == {"removed": 0, "skipped": True}
    outcomes["clickhouse"] = 4
    assert task() == {"removed": 4, "ttl_seconds": 1800}


# ── the heaviest queries ──────────────────────────────────────────────────

def test_the_heaviest_queries_are_asked_to_a_server_there_is(monkeypatch):
    from app.api.routes import observability

    assert observability.warehouse(60, 20, "clickhouse:nightly") == {"enabled": False, "queries": []}
    _started_with(nightly=_row())
    asked = []
    monkeypatch.setattr(ClickHouseEngine, "_client", lambda self: asked.append(self.engine_name) or _NoRows())
    said = observability.warehouse(60, 20, "clickhouse:nightly")
    assert asked == ["clickhouse:nightly"] and said["enabled"] is True and said["queries"] == []


class _NoRows:
    def query(self, *_a, **_k):
        return type("R", (), {"result_rows": [], "named_results": lambda self: []})()


# ── what the panel asks for ───────────────────────────────────────────────

def test_the_fields_of_a_server_are_described_to_the_panel():
    from app.api.routes.panel_settings import read

    said = read()["clickhouse_servers"]
    assert (said["max"], said["label_max"]) == (7, 60)
    assert {"engine", "worker", "preview-worker"} <= set(said["rollout"])
    fields = {f["field"]: f for f in said["fields"]}
    assert set(fields) == set(clickhouse_servers.FIELDS)
    assert fields["host"]["connection"] and not fields["max_execution_time"]["connection"]
    assert fields["password"] | {"kind": "secret", "default": False} == fields["password"]
    # a new form filled with the defaults is accepted as it is: only the name, the label and the address are missing
    row = {f: v["default"] for f, v in fields.items() if v["kind"] != "secret"}
    assert _codes(NIGHT, {**row, "label": "Night", "host": "ch.example"}) == []


def test_the_connection_of_a_server_being_edited_is_tried(monkeypatch):
    from app.api.routes.panel_settings import Check, clickhouse_check
    from app.engine import clickhouse_check as checker

    tried = []
    monkeypatch.setattr(checker, "check", lambda cfg, storage=None: tried.append(cfg) or {"ok": True, "steps": []})
    refused = clickhouse_check(Check(server=_row(port=0)))
    assert refused.status_code == 422 and json.loads(refused.body)["detail"]["errors"][0]["field"] == "port" and not tried
    assert clickhouse_check(Check(server=_row())) == {"ok": True, "steps": []}
    assert (tried[0].host, tried[0].password.get_secret_value()) == ("ch-night.example", "s3gr3ta-notte")
    assert clickhouse_servers.configs() == {}  # nothing is saved


def test_removing_a_server_drops_its_copies_or_says_where_they_are_left(monkeypatch):
    from app.api.routes.panel_settings import drop_copies

    assert drop_copies("nightly") == {"dropped": 0}
    _started_with(nightly=_row(transport="s3", database="work"))
    a = "a" * 32
    ctx = FakeCtx(rows=0, existing=(f"_mvs_nightly_{a}", f"_mvs_nightly_{a}_tmp_0123abcd", "_mvs_nightly_sales", f"_mvs_night_{a}", f"_mv_{a}"))
    ctx.cleanup = lambda: None
    monkeypatch.setattr(clickhouse_engine, "ClickHouseContext", lambda *a, **k: ctx)
    monkeypatch.setattr(ClickHouseEngine, "_client", lambda self: object())
    monkeypatch.setattr("app.utils.get_storage_service", FakeStorage)
    monkeypatch.setattr(clickhouse_engine, "StepCache", lambda storage: _Cache())
    assert drop_copies("nightly") == {"dropped": 2}
    assert sorted(ctx.tables) == [f"_mv_{a}", f"_mvs_night_{a}", "_mvs_nightly_sales"]

    def off(self):
        raise RuntimeError("refused for s3gr3ta-notte")

    monkeypatch.setattr(ClickHouseEngine, "_client", off)
    assert drop_copies("nightly") == {"error": "refused for ***", "prefix": "_mvs_nightly_", "database": "work"}
    with pytest.raises(ValueError):
        MatViewStore(FakeRedis(), _cfg()).drop_all(ctx)


# ── on a real server ──────────────────────────────────────────────────────

@pytest.mark.skipif(not (os.getenv("CLICKHOUSE_TEST_HOST") and os.getenv("CLICKHOUSE_TEST_S3_ENDPOINT")),
                    reason="serve un ClickHouse con lo storage (CLICKHOUSE_TEST_HOST, CLICKHOUSE_TEST_S3_ENDPOINT)")
def test_two_entries_on_one_real_database_keep_their_own_copies(tmp_path):
    import polars as pl

    from app.engine.cache import StepCache
    from app.utils import get_storage_service

    row = _row(host=os.environ["CLICKHOUSE_TEST_HOST"], port=int(os.getenv("CLICKHOUSE_TEST_PORT", "8123")),
               username=os.getenv("CLICKHOUSE_TEST_USER", "default"), transport="s3",
               password=encrypt_secret(os.getenv("CLICKHOUSE_TEST_PASSWORD", "")),
               database=os.getenv("CLICKHOUSE_TEST_DB", "default"), materialize_min_rows=1,
               materialize_database=os.getenv("CLICKHOUSE_TEST_DB", "default"),
               s3_endpoint=os.environ["CLICKHOUSE_TEST_S3_ENDPOINT"])
    _started_with(nightly=row, night=row)
    storage, redis = get_storage_service(), FakeRedis()
    bucket = os.getenv("S3_TEST_BUCKET", "ci-tests")
    storage.create_bucket(bucket)
    pl.DataFrame({"n": [1, 2, 3]}).write_parquet(tmp_path / "a.parquet")
    storage.upload_file(str(tmp_path / "a.parquet"), bucket, "servers/a.parquet")
    source = base.DataSource(bucket=bucket, key="servers/a.parquet")
    engines = {n: ClickHouseEngine(storage=storage, cache=StepCache(storage, redis_client=redis), server=n)
               for n in ("nightly", "night")}

    def tables(name):
        return [r[0] for r in engines[name]._client().query(
            "SELECT name FROM system.tables WHERE database = currentDatabase() AND startsWith(name, {p:String})",
            parameters={"p": f"_mvs_{name}_"}).result_rows]

    try:
        for eng in engines.values():
            assert eng.preview(source, [], use_cache=False).rows == [{"n": 1}, {"n": 2}, {"n": 3}]
        made = {n: tables(n) for n in engines}
        assert [len(t) for t in made.values()] == [1, 1]
        # every copy is «old» for a sweep without a lifetime: what saves the other's is the prefix alone
        store = engines["night"].matviews
        ctx = clickhouse_engine.ClickHouseContext(engines["night"]._client(), storage, engines["night"].cfg, [])
        store.evict(ctx, -60)
        assert (tables("night"), tables("nightly")) == ([], made["nightly"])
    finally:
        for name, eng in engines.items():
            for table in tables(name):
                eng._client().command(f"DROP TABLE IF EXISTS `{table}`")


def test_a_dbt_project_is_written_for_the_flows_server(monkeypatch):
    from app.api.routes import dbt
    from app.engine.dbt_export import DbtExportError

    monkeypatch.setattr(clickhouse_servers, "config", lambda name: _cfg(host="ch.night") if name == "nightly" else None)
    req = lambda **target: dbt.ExportRequest(flow_name="f", models=[], source_map={}, mode="clickhouse", clickhouse=target)  # noqa: E731
    assert dbt._server(req(engine="clickhouse:nightly")).host == "ch.night"
    assert dbt._server(req()) is dbt.get_settings().clickhouse_external   # the default server: nothing said
    for engine in ("clickhouse:gone", "duckdb"):
        with pytest.raises(DbtExportError, match="does not have"):
            dbt._server(req(engine=engine))
