"""The AI path of the dbt export. What the AI writes is kept per flow version, so a
re-export of the same version makes no call and gives the same zip: with keys longer
than their column, with answers that leave items out, with two exports at once, after
a model switch. Every AI call answers within the export's budget, and what it cost
reaches the spending ledger even when it fails. A query too long for the AI is not sent
cut, and the text stored is text YAML can carry."""
import asyncio
import json
import re
import time
from types import SimpleNamespace

import pytest
from sqlmodel import Session, SQLModel, create_engine, select

from app.models import AiSpend, AuditLog, DbtAiText, Flow, FlowVersion, User
from app.services import dbt_ai
from app.services import dbt_export as d
from tests.test_dbt_export import _flow_with_two_outputs, _request, scene  # noqa: F401 (scena is a fixture)


@pytest.fixture
def ai(monkeypatch):
    """A fake provider. `describe(item, call)` writes each description (None leaves the
    item out of the answer); `sql` answers a translation; `delay` makes each call slow;
    `hang` never answers; `broken` answers without `items`, so the output fails
    validation; `error` fails the call; `usage` = (input, output) tokens per request;
    `on_call(item_keys)` runs inside the call (another gateway at work). Counts calls."""
    from pydantic_ai.messages import ModelResponse, ToolCallPart
    from pydantic_ai.models.function import FunctionModel
    from pydantic_ai.usage import RequestUsage

    from app.services import ai_agent

    state = SimpleNamespace(calls=0, prompts=[], model="finto-1", sql="SELECT id, canale FROM __s_0",
                            describe=lambda item, n: f"About {item.get('column') or item.get('name')} call {n}",
                            delay=0.0, hang=False, broken=False, error=None, usage=None, on_call=None)

    async def answer(messages, info):
        state.calls += 1
        n = state.calls
        text = next(p.content for m in messages for p in getattr(m, "parts", []) if type(p).__name__ == "UserPromptPart")
        state.prompts.append(text)
        if state.hang:
            await asyncio.sleep(3600)
        if state.delay:
            await asyncio.sleep(state.delay)
        if state.error:
            raise RuntimeError(state.error)
        uso = RequestUsage(input_tokens=state.usage[0], output_tokens=state.usage[1]) if state.usage else RequestUsage()
        tool = info.output_tools[0].name
        if state.broken:
            return ModelResponse(parts=[ToolCallPart(tool_name=tool, args={"wrong": 1})], usage=uso)
        if text.startswith("{"):
            items = json.loads(text)["items"]
            if state.on_call:
                state.on_call([v["key"] for v in items])
            answer = [{"key": v["key"], "description": t} for v in items if (t := state.describe(v, n)) is not None]
            return ModelResponse(parts=[ToolCallPart(tool_name=tool, args={"items": answer})], usage=uso)
        return ModelResponse(parts=[ToolCallPart(tool_name=tool, args={"sql": state.sql})], usage=uso)

    async def samples(bucket, key):
        return {}

    monkeypatch.setattr(ai_agent, "build_model", lambda model_id: FunctionModel(answer))
    monkeypatch.setattr(dbt_ai, "ai_model", lambda session: state.model)
    monkeypatch.setattr(dbt_ai, "_samples", samples)
    return state


def _ai_settings(monkeypatch, **values):
    """AI settings from the environment, as a deployment sets them."""
    from app.core.config import get_settings

    for name, value in values.items():
        monkeypatch.setenv(f"AI__{name.upper()}", str(value))
    get_settings.cache_clear()


def _version(session, flow, n=1):
    session.add(FlowVersion(flow_id=flow.id, version=n, definition=flow.definition))
    session.commit()


async def _describe(session, user, flow, **kw):
    payload, project = d._build(session, flow, "data-prep", "duckdb", None, d.DbtOptions(ai_descriptions=True))
    await asyncio.wait_for(dbt_ai.describe(session, user, flow, sorted(project.flows_seen), payload, **kw), 20)
    return payload


def _columns(payload):
    return {c["name"]: c.get("description") or "" for c in payload["sources"][0]["tables"][0]["columns"]}


def _translation_refusal(sql, detail="boh", code="translation_failed"):
    return (422, {"detail": {"code": code, "message": "x", "params": {
        "dialect": "clickhouse", "detail": detail, "model": "margin", "sql": sql,
        "source_dialect": "duckdb", "target_dialect": "clickhouse", "columns": ["id", "canale"]}}})


# ── #54: a key longer than the column that stores it ──────────────────────────
@pytest.mark.anyio
async def test_a_column_name_over_500_characters_is_remembered_and_found_again(session, scene, ai):
    """Survey exports name a column after the whole question, and a nested Struct's
    type runs to hundreds of characters: the key is longer than its column. It was
    stored cut, never found again (a paid call on every export), and the second insert
    broke the unique key, a 500 instead of the zip. Two questions that differ only at
    the end collided on the very first export."""
    question = "How satisfied are you with " + "the service you received today " * 18
    assert len(question) > 500
    columns = json.loads(scene.orders.columns) + [{"name": question + "[Price]", "dtype": "Int64"},
                                                    {"name": question + "[Quality]", "dtype": "Int64"}]
    scene.orders.columns = json.dumps(columns)
    session.add(scene.orders)
    session.commit()
    ai.describe = lambda v, n: f"Answer about {(v.get('column') or v.get('name'))[-9:]}"   # the end tells the two apart
    flow = _flow_with_two_outputs(session, scene)
    _version(session, flow)

    p1 = await _describe(session, scene.boss, flow)
    c = _columns(p1)
    assert c[question + "[Price]"] == "(AI) Answer about y [Price]"
    assert c[question + "[Quality]"] == "(AI) Answer about [Quality]"
    assert ai.calls == 1
    assert all(len(r.key) <= 500 for r in session.exec(select(DbtAiText)).all())

    p2 = await _describe(session, scene.boss, flow)
    assert ai.calls == 1                                 # found again: no new call
    assert p2["sources"] == p1["sources"] and p2["ai"] == p1["ai"]


# ── #55: an answer that leaves items out ──────────────────────────────────────
@pytest.mark.anyio
async def test_items_the_ai_leaves_out_are_asked_once_more_then_kept_as_without_description(session, scene, ai):
    """Models drop items from long lists, or answer some with nothing. Those items were
    asked again at every export of the version: a paid call each time, a different zip,
    and a refusal once the provider was down. Now they are asked once more in the same
    export, and what is still missing is remembered as «no description»."""
    def describe(item, n):
        if item.get("kind") == "flow":
            return "What the flow does"
        if item["column"] == "importo":
            return '  ""  '                                # an empty answer, every time
        return None if n == 1 else f"About {item['column']}"   # left out the first time

    ai.describe = describe
    flow = _flow_with_two_outputs(session, scene)
    _version(session, flow)

    p1 = await _describe(session, scene.boss, flow)
    assert ai.calls == 2
    second = [v["key"] for v in json.loads(ai.prompts[1])["items"]]
    assert second == [f"col:ds:{scene.orders.id}:id:", f"col:ds:{scene.orders.id}:importo:"]   # only the missing ones
    assert _columns(p1) == {"id": "(AI) About id", "canale": "Sales channel", "importo": ""}

    p2 = await _describe(session, scene.boss, flow)
    assert ai.calls == 2 and p2 == p1                       # the same version: no call, the same payload
    ai.error = "503 upstream"
    p3 = await _describe(session, scene.boss, flow)          # the provider is down: nothing to ask
    assert ai.calls == 2 and p3 == p1


@pytest.mark.anyio
async def test_when_the_second_ask_fails_the_first_answer_is_kept(session, scene, ai):
    """The first answer was paid for: a failure on the second ask stops the export, but
    the next export asks only what is still missing."""
    ai.describe = lambda v, n: None if v.get("column") == "id" else "Described"
    flow = _flow_with_two_outputs(session, scene)
    _version(session, flow)
    ai.on_call = lambda keys: setattr(ai, "error", "503 upstream") if ai.calls == 1 else None
    with pytest.raises(d.DbtExportError) as e:
        await _describe(session, scene.boss, flow)
    assert e.value.code == "ai_failed" and ai.calls == 2
    ai.error, ai.on_call = None, None
    ai.describe = lambda v, n: "Described"
    p = await _describe(session, scene.boss, flow)
    assert ai.calls == 3 and [v["key"] for v in json.loads(ai.prompts[-1])["items"]] == [f"col:ds:{scene.orders.id}:id:"]
    assert _columns(p)["id"] == "(AI) Described"


# ── #57: a provider that does not answer ──────────────────────────────────────
@pytest.mark.anyio
async def test_a_provider_that_does_not_answer_stops_the_export_within_its_budget(session, scene, ai, monkeypatch):
    """A provider that accepts the connection and never answers held the download for
    up to 3 × 600 s, past the ingress' 300 s: the user got a generic 504 instead of
    «the AI did not answer»."""
    _ai_settings(monkeypatch, dbt_export_timeout_seconds=0.5)
    ai.hang = True
    flow = _flow_with_two_outputs(session, scene)
    start = time.monotonic()
    with pytest.raises(d.DbtExportError) as e:
        await _describe(session, scene.boss, flow)
    assert time.monotonic() - start < 5
    assert e.value.code == "ai_failed" and "0.5 s" in e.value.params["detail"]


def test_the_default_ai_budget_ends_before_the_ingress_cuts_the_request():
    from app.core.config import AiSettings

    # infrastructure/helm/tabularia/values.yaml: proxy-read-timeout "300"; the engine needs time too
    assert AiSettings().dbt_export_timeout_seconds <= 200


@pytest.mark.anyio
async def test_the_budget_is_for_the_whole_export_not_for_each_call(session, scene, ai, fake_engine, monkeypatch):
    """Descriptions and translations are several calls in one request: each one under
    the budget can still add up past it."""
    from fastapi import HTTPException

    from app.routes import flows as flows_routes

    _ai_settings(monkeypatch, dbt_export_timeout_seconds=1.0)
    ai.delay = 0.6
    flow = _flow_with_two_outputs(session, scene)
    fake_engine.dbt_export_script = [_translation_refusal("SELECT id, canale FROM __s_0 QUALIFY strano"), None]
    opz = d.DbtOptions(target="clickhouse", ai_descriptions=True, ai_translations=True)
    with pytest.raises(HTTPException) as e:
        await asyncio.wait_for(flows_routes.export_flow_dbt_with_options(flow.id, opz, _request(), scene.boss, session), 20)
    assert e.value.status_code == 422 and "did not answer" in e.value.detail and ai.calls == 2


# ── #56: what a failed call cost ──────────────────────────────────────────────
@pytest.mark.anyio
async def test_a_failed_ai_call_still_reaches_the_spending_ledger(session, scene, ai):
    """An answer that fails validation is retried by pydantic-ai: two billed requests,
    and nothing in ai_spend, so the daily caps never saw them."""
    ai.broken, ai.usage = True, (50_000, 4_000)
    flow = _flow_with_two_outputs(session, scene)
    with pytest.raises(d.DbtExportError) as e:
        await _describe(session, scene.boss, flow)
    assert e.value.code == "ai_failed" and ai.calls == 2
    rows = session.exec(select(AiSpend)).all()
    assert sum(r.input_tokens for r in rows) == 100_000 and sum(r.output_tokens for r in rows) == 8_000

    before = len(rows)
    with pytest.raises(d.DbtExportError):
        await dbt_ai.translate(session, scene.boss, flow, _translation_refusal("SELECT 1")[1]["detail"]["params"])
    assert ai.calls == 4 and sum(r.input_tokens for r in session.exec(select(AiSpend)).all()[before:]) == 100_000


@pytest.mark.anyio
async def test_the_export_s_ai_calls_have_the_assistant_s_per_turn_limits(session, scene, ai, monkeypatch):
    """The assistant stops a turn over its token or cost limit (audit A8); the export
    sent up to 400 columns in one call with only a limit on the number of requests."""
    _ai_settings(monkeypatch, max_input_tokens_per_turn=1000)
    ai.usage = (5_000, 10)
    flow = _flow_with_two_outputs(session, scene)
    with pytest.raises(d.DbtExportError) as e:
        await _describe(session, scene.boss, flow)
    assert e.value.code == "ai_failed" and "input_tokens_limit" in e.value.params["detail"]
    assert sum(r.input_tokens for r in session.exec(select(AiSpend)).all()) == 5_000


# ── #58 #64: a query too long for the AI ──────────────────────────────────────
@pytest.mark.anyio
async def test_a_query_too_long_for_the_ai_is_refused_not_sent_cut(session, scene, ai, fake_engine):
    """The AI got the first 20,000 characters and nothing said the rest was missing: a
    proposal without the hidden steps passed the engine's checks, which compare columns,
    not steps. A proposal kept from such a cut prompt is not reused either."""
    from fastapi import HTTPException

    from app.routes import flows as flows_routes

    flow = _flow_with_two_outputs(session, scene)
    _version(session, flow)
    columns = ",\n".join(f'    "attribute_{i:04d}"' for i in range(1000))
    long_one = f"SELECT\n{columns}\nFROM __s_0\nWHERE secret_filter = 1"
    assert len(long_one) > 20_000
    session.add(DbtAiText(flow_id=flow.id, flow_version=1, kind="translate", key=dbt_ai.translation_key(long_one, "duckdb", "clickhouse"),
                          text="SELECT id, canale FROM __s_0", model_id="finto-1"))
    session.commit()
    fake_engine.dbt_export_script = [_translation_refusal(long_one), None]
    opz = d.DbtOptions(target="clickhouse", ai_translations=True)
    with pytest.raises(HTTPException) as e:
        await flows_routes.export_flow_dbt_with_options(flow.id, opz, _request(), scene.boss, session)
    assert ai.calls == 0 and len(fake_engine.dbt_exports) == 1
    assert e.value.status_code == 422
    assert "«margin»" in e.value.detail and f"{len(long_one):,}" in e.value.detail and "20,000" in e.value.detail

    # under the limit the AI gets the whole query, its last step included
    short_one = "SELECT\n" + ",\n".join(f'    "attribute_{i:04d}"' for i in range(880)) + "\nFROM __s_0\nWHERE secret_filter = 1"
    assert 19_000 < len(short_one) <= 20_000
    fake_engine.dbt_export_script = [_translation_refusal(short_one), None]
    answer = await flows_routes.export_flow_dbt_with_options(flow.id, opz, _request(), scene.boss, session)
    assert answer.status_code == 200 and ai.calls == 1 and ai.prompts[0] == short_one


@pytest.mark.anyio
@pytest.mark.parametrize("code", ["translation_failed", "query_not_translatable"])
async def test_a_model_over_clickhouse_max_query_size_is_not_sent_to_the_ai(session, scene, ai, fake_engine, code):
    """A model over ClickHouse's max_query_size came back as a translation failure, so
    with the AI option on the gateway paid for calls that could never pass the same
    size check. The refusal keeps the engine's reason."""
    from fastapi import HTTPException

    from app.routes import flows as flows_routes

    flow = _flow_with_two_outputs(session, scene)
    huge = "SELECT " + ", ".join(f"c{i}" for i in range(60_000)) + " FROM __s_0"
    assert len(huge) > 262_144
    reason = "Max query size exceeded (can be increased with the `max_query_size` setting): Syntax error: failed at position 262145"
    refusal = _translation_refusal(huge, detail=reason, code=code)
    refusal[1]["detail"]["params"]["datasource"] = "orders query"
    fake_engine.dbt_export_script = [refusal, None]
    with pytest.raises(HTTPException) as e:
        await flows_routes.export_flow_dbt_with_options(flow.id, d.DbtOptions(target="clickhouse", ai_translations=True),
                                                       _request(), scene.boss, session)
    assert ai.calls == 0 and e.value.status_code == 422 and "Max query size exceeded" in e.value.detail


# ── #52: two exports of the same version at once ──────────────────────────────
class TestOverlappingExports:
    """Two admins, or two tabs, export the same new version with AI descriptions. Both
    found nothing stored, both paid the provider, and the second zip carried texts that
    no later re-export gives back. Each export has its own session on a database file,
    as two requests do."""

    @pytest.fixture
    def db_engine(self, tmp_path):
        engine = create_engine(f"sqlite:///{tmp_path / 'gateway.db'}", connect_args={"check_same_thread": False})
        SQLModel.metadata.create_all(engine)
        yield engine
        engine.dispose()

    @pytest.mark.anyio
    async def test_overlapping_exports_ask_the_ai_once_and_give_the_same_texts(self, db_engine, session, scene, ai):
        flow = _flow_with_two_outputs(session, scene)
        _version(session, flow)
        ai.delay = 0.3
        with Session(db_engine) as other_one:
            p1, p2 = await asyncio.gather(
                _describe(session, scene.boss, flow),
                _describe(other_one, other_one.get(User, scene.boss.id), other_one.get(Flow, flow.id)))
        assert ai.calls == 1
        assert p1 == p2 and _columns(p1)["id"] == "(AI) About id call 1"
        assert await _describe(session, scene.boss, flow) == p1 and ai.calls == 1
        assert session.exec(select(DbtAiText).where(DbtAiText.kind == "claim")).all() == []   # nothing left held

    @pytest.mark.anyio
    async def test_texts_another_gateway_stored_first_win(self, db_engine, session, scene, ai):
        """Another replica (an older one during a rolling update) stores its texts while
        this export waits for the AI: the insert must not fail and the zip must carry
        what is stored, the texts every later re-export gives."""
        flow = _flow_with_two_outputs(session, scene)
        _version(session, flow)

        def the_other_gateway(keys):
            with Session(db_engine) as other:
                for k in keys:
                    other.add(DbtAiText(flow_id=flow.id, flow_version=1, kind="describe", key=k, text="From the other gateway", model_id="m-2"))
                other.commit()

        ai.on_call = the_other_gateway
        p1 = await _describe(session, scene.boss, flow)
        assert _columns(p1)["id"] == "(AI) From the other gateway" and p1["ai"]["model"] == "m-2"
        ai.on_call = None
        assert await _describe(session, scene.boss, flow) == p1 and ai.calls == 1


@pytest.mark.anyio
async def test_a_claim_left_by_an_export_that_died_expires(session, scene, ai):
    """A gateway that dies while asking the AI leaves its claim: the version is not
    blocked past that export's own deadline."""
    flow = _flow_with_two_outputs(session, scene)
    _version(session, flow)
    session.add(DbtAiText(flow_id=flow.id, flow_version=1, kind="claim", key="describe", text=f"{time.time() - 1:.3f}"))
    session.commit()
    p = await _describe(session, scene.boss, flow)
    assert ai.calls == 1 and _columns(p)["id"] == "(AI) About id call 1"


# ── #59: the model the README names ───────────────────────────────────────────
@pytest.mark.anyio
async def test_after_a_model_switch_the_readme_names_the_model_that_wrote_the_texts(session, scene, ai):
    """The texts are kept per version; the README named the model configured now, so the
    zip changed and named a model that wrote nothing. With every text stored, a re-export
    needs no AI at all."""
    flow = _flow_with_two_outputs(session, scene)
    _version(session, flow)
    p1 = await _describe(session, scene.boss, flow)
    assert p1["ai"]["model"] == "finto-1"
    ai.model = "other-model-2"
    assert await _describe(session, scene.boss, flow) == p1 and ai.calls == 1
    ai.model = None                                       # the AI switched off since
    assert await _describe(session, scene.boss, flow) == p1


@pytest.mark.anyio
async def test_texts_of_two_models_name_both(session, scene, ai):
    ai.describe = lambda v, n: None if v.get("column") == "id" else "Described"
    ai.on_call = lambda keys: setattr(ai, "error", "503 upstream") if ai.calls == 1 else None
    flow = _flow_with_two_outputs(session, scene)
    _version(session, flow)
    with pytest.raises(d.DbtExportError):
        await _describe(session, scene.boss, flow)
    ai.error, ai.on_call, ai.model = None, None, "other-model-2"
    ai.describe = lambda v, n: "Described"
    p = await _describe(session, scene.boss, flow)
    assert p["ai"]["model"] == "finto-1, other-model-2"


@pytest.mark.anyio
async def test_the_audit_names_the_model_that_wrote_the_translation(session, scene, ai, fake_engine):
    from app.routes import flows as flows_routes

    flow = _flow_with_two_outputs(session, scene)
    _version(session, flow)
    opz = d.DbtOptions(target="clickhouse", ai_translations=True)
    for model in ("finto-1", "other-model-2"):
        ai.model = model
        fake_engine.dbt_export_script = [_translation_refusal("SELECT id, canale FROM __s_0 QUALIFY strano"), None]
        await flows_routes.export_flow_dbt_with_options(flow.id, opz, _request(), scene.boss, session)
    assert ai.calls == 1
    details = [json.loads(r.detail)["ai"] for r in session.exec(select(AuditLog).where(AuditLog.action == "export.download")).all()]
    assert details == [{"model": "finto-1", "translated": ["margin"]}] * 2


# ── #61: text YAML can carry ──────────────────────────────────────────────────
_NOT_YAML = re.compile("[^\t\n\r\x20-\x7e\x85\xa0-\ud7ff\ue000-\ufffd\U00010000-\U0010ffff]")


@pytest.mark.anyio
async def test_ai_text_is_stored_without_characters_yaml_cannot_carry(session, scene, ai):
    """Sample values decoded with the wrong code page carry C1 controls, and the AI
    echoes them: one of them in schema.yml and `dbt parse` refuses the whole project."""
    import yaml

    ai.describe = lambda v, n: "Name,\x00 e.g. Smith\x96Jones\x7f;\x01 ok\ufffe\x85next\u2028line\x0bend"
    flow = _flow_with_two_outputs(session, scene)
    _version(session, flow)
    p = await _describe(session, scene.boss, flow)
    assert _columns(p)["id"] == "(AI) Name, e.g. SmithJones; ok next line end"
    for r in session.exec(select(DbtAiText)).all():
        assert not _NOT_YAML.search(r.text), repr(r.text)
        # as the engine writes it (a JSON string is a YAML double-quoted scalar)
        assert yaml.safe_load(f"description: {json.dumps(r.text, ensure_ascii=False)}") == {"description": r.text}


# ── handed over by the engine lane (E1 #53 #2): the AI's refusals, the source() macro ──
@pytest.mark.parametrize("reason, params, english, italian", [
    ("function_not_allowed", {"function": "dictGet"}, "it calls dictGet, which reads data or settings outside the model",
     "chiama dictGet, che legge dati o impostazioni fuori dal modello"),
    ("settings", {}, "it changes the server's settings (SETTINGS)", "cambia le impostazioni del server (SETTINGS)"),
])
def test_the_engine_s_new_reasons_to_refuse_an_ai_translation_are_sentences(reason, params, english, italian):
    """The engine refuses a proposal that reads outside the model or changes the server's
    settings: without a sentence the user read the bare reason code."""
    from app.services.dbt_messages import engine_message

    detail = {"code": "ai_translation_invalid", "message": "x", "params": {"model": "margin", "reason": reason, **params}}
    assert engine_message(detail, "en") == (f"The AI's translation of «margin» did not pass the checks: {english}. "
                                                  "Export with another target, or without the AI translation.")
    assert italian in engine_message(detail, "it")
    for language in ("de", "es", "fr"):
        assert reason not in engine_message(detail, language)


def _as_dbt_reads(argument: str) -> tuple[str, str | None]:
    """A source() argument as dbt reads it: (what Jinja renders, what dbt's static parser
    takes, None when it cannot read it and leaves it to Jinja). The static parser takes a
    string literal as written, escapes included (seen with dbt 1.12.5); Jinja reads a
    string literal as Python does."""
    import ast

    pieces = argument.split(" ~ ")
    jinja = "".join(ast.literal_eval(x) for x in pieces)
    static = argument[1:-1] if len(pieces) == 1 and argument[0] == argument[-1] and argument[0] in "'\"" else None
    return jinja, static


@pytest.mark.parametrize("table", ["ordini", "o'brien", 'say "hi"', "o'brien\\x", "both ' and \"", "\\", "'"])
@pytest.mark.parametrize("target", ["duckdb", "native", "clickhouse"])
def test_a_table_name_with_a_quote_or_a_backslash_is_read_by_dbt_as_written(session, scene, target, table):
    """`{{ source('…', '<table>') }}` was written with the raw table name: a quote in it
    ended the Jinja string, and dbt could not parse the model. An escaped literal is no
    answer either: dbt's static parser would read the escapes as part of the name.
    The adapter then quotes the name without escaping it: a double quote breaks
    dbt-duckdb and dbt-postgres, a backslash dbt-clickhouse, so those are refused
    (review of the #2 fix: this test asserted their payload was built). A single quote
    is refused on every target, as the engine does: nobody names a table that way."""
    for name in ("src", "db_1_vendite"):
        m = re.fullmatch(r"\{\{ source\('(\w+)', (.+)\) \}\}", d._macro_source(name, table))
        assert m and m.group(1) == name and _as_dbt_reads(m.group(2))[0] == table
    scene.orders.source_ref = f"vendite.{table}"
    session.add(scene.orders)
    session.commit()
    if "'" in table or ('"' in table and target != "clickhouse") or ("\\" in table and target == "clickhouse"):
        with pytest.raises(d.DbtExportError) as e:
            d.build_export_payload(session, _flow_with_two_outputs(session, scene), "data-prep", target)
        assert e.value.code == "name_not_quotable" and e.value.params["name"] == table
        return
    p = d.build_export_payload(session, _flow_with_two_outputs(session, scene), "data-prep", target)
    item = p["source_map"][scene.orders.key]
    macro = item.get("ref") or item["macro"]
    m = re.fullmatch(r"\{\{ source\('(\w+)', (.+)\) \}\}", macro)
    assert m, macro
    jinja, static = _as_dbt_reads(m.group(2))
    assert jinja == table and static in (table, None), macro
    assert item["label"] == table


def test_a_text_cannot_open_jinja_even_with_three_braces():
    for raw in ("{{{ x }}}", "{{{{ x", "{%{% y", "a {#{# b", "{{ 1 }}"):
        text = dbt_ai._clean(raw)
        assert not re.search(r"\{[{%#]", text), (raw, text)


def test_the_ai_reads_and_keys_the_published_flow_not_the_draft():
    draft = json.dumps({"nodes": [{"id": "n1", "type": "source", "data": {"label": "DRAFT only"}}]})
    published = json.dumps({"nodes": [{"id": "n1", "type": "source", "data": {"label": "published step"}}]})
    flow = SimpleNamespace(id=1, definition=draft, published_definition=published, published_version=2)
    seen = json.dumps(dbt_ai._steps(flow))
    assert "published step" in seen and "DRAFT only" not in seen
    # the key and the version are the published one, as the export's origin (the draft may be on version 5)
    assert dbt_ai._version(None, flow) == 2
    # a flow never published: its draft
    assert "DRAFT only" in json.dumps(dbt_ai._steps(SimpleNamespace(definition=draft, published_definition=None)))
