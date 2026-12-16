"""AI assistant: state, models (admin panel) and the streaming chat.

- `GET  /ai/status`            for everyone: is the assistant on? with which models?
- `GET  /ai/models`            observer: the providers' catalogs + the admin's choice
- `PUT  /ai/models/{id}`       superuser: enables/disables a model (audit)
- `GET  /ai/prompts`           observer: the agents' instructions, the text and the context added
- `PUT  /ai/prompts/{agent}`   superuser: changes an agent's text (audit)
- `DELETE /ai/prompts/{agent}` superuser: back to the default text (audit)
- `POST /ai/chat`              for everyone: one turn of the Assistant page's agent, over SSE: it
                               reads, and builds through plans the person confirms (services/agent)

The conversation is saved on the server (services/ai_chats.py), turn by turn: the client
sends only the conversation's id, never its history, and every tool checks the
permissions again at every call. An observer's conversation is saved nowhere.
"""
from __future__ import annotations

import asyncio
import json
import logging
import re
import time
from decimal import Decimal
from uuid import uuid4
from datetime import datetime, timezone
from typing import Any, AsyncIterator, Callable, Literal, Optional

from fastapi import APIRouter, Depends, HTTPException, Request
from fastapi.responses import StreamingResponse
from starlette.background import BackgroundTask
from pydantic import BaseModel, Field
from sqlmodel import Session, select

from app.core.config import get_settings
from app.core.engine_client import get_engine_client
from app.db.session import engine as db_engine, get_session
from app.deps.auth import get_current_user, require_observer, require_superuser
from app.deps.permissions import ensure_can
from app.models.permission import Capability
from app.models import AiChat, AiModel, AiPrompt, Datasource, User
from app.services.permissions import is_observer_only
from app.services import ai_agent, ai_chats, ai_comment, ai_bayes_agent, ai_flow_agent, ai_models, ai_pricing, ai_prompts, ai_script_agent, audit, metadata_only
from app.services.agent import REGISTRY as AGENT_TOOLS, chat as agent_chat
from app.services.ai_models import enabled_model_ids, is_chat_model, provider_models
from app.services.engine_policy import pick_engine
from app.services.permissions import readable_project_ids
from app.services.protected import protected_datasource_ids
from app.core.routing import ReleasingRoute

logger = logging.getLogger(__name__)
router = APIRouter(route_class=ReleasingRoute, prefix="/ai", tags=["ai"])


def _new_session() -> Session:
    """DB session for the agent's tools (one per call): the stream lives longer than the
    request's session. The tests replace it."""
    return Session(db_engine)


# ── state and models ─────────────────────────────────────────────────────────
class AiModelOption(BaseModel):
    id: str  # the reference to send back (services/ai_models.py)
    model: str
    provider: str  # who gets what a conversation with this model sends


class AiStatusOut(BaseModel):
    enabled: bool
    models: list[str] = []
    default_model: Optional[str] = None
    # `models`, with who answers: what the pickers and the notices show
    options: list[AiModelOption] = []
    # metadata-only mode (services/metadata_only.py): the pages say what a model gets
    metadata_only: bool = False
    mcp_metadata_only: bool = False
    # the model an AI comment would be written with (docs/specs/ai-comment.md), in words; None: none can be used
    comment_model: Optional[str] = None


@router.get("/status", response_model=AiStatusOut)
def ai_status(user: User = Depends(get_current_user), session: Session = Depends(get_session)) -> AiStatusOut:
    modes = {"metadata_only": metadata_only.on("chat"), "mcp_metadata_only": metadata_only.on("mcp")}
    if not ai_models.configured(session):
        return AiStatusOut(enabled=False, **modes)
    models = enabled_model_ids(session)
    writer = ai_comment.model_of(session)
    return AiStatusOut(enabled=True, models=models, default_model=ai_models.preferred(get_settings().ai.default_model, models),
                       options=ai_models.options(session, models), comment_model=ai_models.described(session, writer) if writer else None, **modes)


# ── the models ───────────────────────────────────────────────────────────────
class AiModelOut(BaseModel):
    id: str  # the reference: what PUT /ai/models/{id} and the chat take
    model_id: str  # its name at the provider
    provider: str = ai_models.ENVIRONMENT
    provider_name: str = ""
    enabled: bool
    chat: bool  # False = embedding/audio/reranker/image…: cannot be enabled for the chat
    available: bool  # False = enabled in the past, but the provider no longer lists it
    priced: bool = True  # False = no known price: the spending caps count it at an assumed one


class AiModelUpdate(BaseModel):
    enabled: bool


def _model_out(ep: ai_models.Endpoint, ref: str, enabled: bool, available: bool) -> AiModelOut:
    name = ai_models.model_name(ref)
    return AiModelOut(id=ref, model_id=name, provider=ep.key, provider_name=ep.name, enabled=enabled,
                      chat=is_chat_model(name), available=available, priced=ai_pricing.is_priced(name))


async def _catalog_of(ep: ai_models.Endpoint) -> list[str]:
    return await (provider_models() if ep.provider_id is None else provider_models(provider=ep))


def _rows_of(session: Session, ep: ai_models.Endpoint) -> dict[str, bool]:
    return {m.model_id: m.enabled for m in session.exec(select(AiModel)).all() if ai_models.split_ref(m.model_id)[0] == ep.provider_id}


async def _models_of(session: Session, ep: ai_models.Endpoint) -> list[AiModelOut]:
    chosen = _rows_of(session, ep)
    if not ep.active:  # not called: what was chosen stays visible
        return [_model_out(ep, ref, enabled, False) for ref, enabled in sorted(chosen.items())]
    refs = [ai_models.ref_of(ep.provider_id, m) for m in await _catalog_of(ep)]
    out = [_model_out(ep, ref, bool(chosen.get(ref)), True) for ref in refs]
    # enabled in the past and gone from the catalog: visible, so they can be turned off
    return out + [_model_out(ep, ref, enabled, False) for ref, enabled in sorted(chosen.items()) if ref not in refs and enabled]


@router.get("/models", response_model=list[AiModelOut])
async def list_ai_models(
    provider: Optional[str] = None,
    user: User = Depends(require_observer),
    session: Session = Depends(get_session),
) -> list[AiModelOut]:
    """The models of one provider (`?provider=`: its failure is the answer), or of all that answer."""
    if provider is not None:
        ep = ai_models.endpoint_of_key(session, provider)
        if ep is None:
            raise HTTPException(status_code=404, detail="Provider not found")
        return await _models_of(session, ep)
    ai_models.ensure_configured(session)
    found: list[AiModelOut] = []
    failures: list[HTTPException] = []
    every = ai_models.endpoints(session)
    for ep in every:
        try:
            found += await _models_of(session, ep)
        except HTTPException as e:
            failures.append(e)
    if failures and len(failures) == len(every):
        raise failures[0]
    return found


@router.put("/models/{model_id:path}", response_model=AiModelOut)
async def set_ai_model(
    model_id: str,
    body: AiModelUpdate,
    request: Request = None,  # type: ignore[assignment]
    user: User = Depends(require_superuser),
    session: Session = Depends(get_session),
) -> AiModelOut:
    ep = ai_models.endpoint_of(model_id, session)
    if ep is None:
        ai_models.ensure_configured(session)
        raise HTTPException(status_code=404, detail="The provider of this model is off or gone")
    offered = await _catalog_of(ep)
    row = session.get(AiModel, model_id)
    name = ai_models.model_name(model_id)
    if name not in offered and row is None:
        raise HTTPException(status_code=404, detail=f"Model unknown to the provider: {name}")
    if body.enabled and not is_chat_model(name):
        raise HTTPException(status_code=422, detail="This model is not a chat model (embedding, audio, image or reranker)")
    if body.enabled and name not in offered:
        raise HTTPException(status_code=422, detail="The provider no longer offers this model")
    if row is None:
        row = AiModel(model_id=model_id)
    row.enabled = body.enabled
    row.updated_at = datetime.now(timezone.utc).replace(tzinfo=None)
    row.updated_by = user.id
    session.add(row)
    session.commit()
    audit.record_audit(
        session, actor=user, action=audit.AI_MODEL_ENABLE if body.enabled else audit.AI_MODEL_DISABLE,
        target_type="ai_model", target_label=ai_models.described(session, model_id), request=request,
    )
    return _model_out(ep, model_id, body.enabled, name in offered)


# ── the agents' instructions ─────────────────────────────────────────────────
class AiPromptOut(BaseModel):
    agent: str
    text: str
    default: str
    custom: bool
    # what Tabularia adds at every request, with example values: shown, not editable
    context: str
    updated_at: Optional[datetime] = None
    updated_by: Optional[str] = None


class AiPromptUpdate(BaseModel):
    text: str = Field(min_length=1, max_length=ai_prompts.MAX_CHARS)


def _example_context(agent: str, locale: str) -> str:
    """The context with example values in place of the request's ones."""
    withheld = metadata_only.on("chat")
    if agent == "assistant":
        return ai_agent.context(None, locale, withheld=withheld)
    if agent == "flow":
        return ai_flow_agent.context(None, locale, "‹flow name›", "op-3", withheld=withheld)
    if agent == "script":
        return ai_script_agent.context(ai_script_agent.ScriptDeps(
            user=None, session_factory=_new_session, engine=None, model_id="", locale=locale,  # type: ignore[arg-type]
            language_version="3.12", environment="‹environment›", packages=["‹packages›"], variables=["‹variables›"],
            files=[{"path": "main.py", "content": "‹the files' content›"}], entrypoint="main.py",
            error_withheld=withheld,
        ))
    if agent == "bayes":
        return ai_bayes_agent.context(ai_bayes_agent.BayesDeps(
            user=None, session_factory=_new_session, engine=None, model_id="", locale=locale,  # type: ignore[arg-type]
            graph={"plates": [{"id": "‹plate›", "kind": "rows", "label": "‹label›"}],
                   "nodes": [{"id": "‹node›", "kind": "parameter", "name": "‹name›", "label": "‹label›", "plate": None,
                              "prior": {"dist": "normal", "args": {"mu": {"expr": "0"}, "sigma": {"expr": "2.5"}}}}]},
            findings=[{"code": "‹code›", "severity": "‹severity›", "message": "‹the finding›"}],
            preview={"‹node›": {"‹a quantile›": 0.0}},
            run={"version": 1, "sampler": {"divergences": 0}, "nodes": [{"node": "‹node›", "rhat_max": 1.0}]},
            selected="‹node›",
        ))
    if agent == "title":
        return ai_prompts.language_line(locale, "the title")
    if agent == "dbt_translate":
        from app.services.dbt_ai import translation_context

        return translation_context("‹source dialect›", "‹target dialect›", ["‹the model's columns›"])
    if agent == "comment":
        return ai_comment.context(locale)
    return ""


def _prompt_out(session: Session, user: User, agent: str, locale: str) -> AiPromptOut:
    from app.services.masking import mask_email
    from app.services.permissions import is_admin

    row = session.get(AiPrompt, agent)
    custom = row is not None and bool(row.text.strip())
    by = row.updated_by if custom else None
    return AiPromptOut(
        agent=agent, text=row.text if custom else ai_prompts.DEFAULTS[agent], default=ai_prompts.DEFAULTS[agent],
        custom=custom, context=_example_context(agent, locale),
        updated_at=row.updated_at if custom else None,
        updated_by=(by if is_admin(session, user) else mask_email(by)) if by else None,
    )


def _agent(agent: str) -> str:
    if agent not in ai_prompts.AGENTS:
        raise HTTPException(status_code=404, detail=f"Unknown agent: {agent}")
    return agent


@router.get("/prompts", response_model=list[AiPromptOut])
def list_ai_prompts(
    locale: str = "en", user: User = Depends(require_observer), session: Session = Depends(get_session),
) -> list[AiPromptOut]:
    return [_prompt_out(session, user, a, locale[:10]) for a in ai_prompts.AGENTS]


@router.put("/prompts/{agent}", response_model=AiPromptOut)
def set_ai_prompt(
    agent: str,
    body: AiPromptUpdate,
    locale: str = "en",
    request: Request = None,  # type: ignore[assignment]
    user: User = Depends(require_superuser),
    session: Session = Depends(get_session),
) -> AiPromptOut:
    _agent(agent)
    text = body.text.strip()
    if not text:
        raise HTTPException(status_code=422, detail="The instructions cannot be empty: restore the default instead")
    ai_prompts.save(session, agent, text, user.email)
    audit.record_audit(
        session, actor=user, action=audit.AI_PROMPT_UPDATE, target_type="ai_prompt", target_label=agent,
        detail={"chars": len(text)}, request=request,
    )
    return _prompt_out(session, user, agent, locale[:10])


@router.delete("/prompts/{agent}", response_model=AiPromptOut)
def reset_ai_prompt(
    agent: str,
    locale: str = "en",
    request: Request = None,  # type: ignore[assignment]
    user: User = Depends(require_superuser),
    session: Session = Depends(get_session),
) -> AiPromptOut:
    _agent(agent)
    if ai_prompts.reset(session, agent):
        audit.record_audit(
            session, actor=user, action=audit.AI_PROMPT_RESET, target_type="ai_prompt", target_label=agent, request=request,
        )
    return _prompt_out(session, user, agent, locale[:10])


# ── chat ─────────────────────────────────────────────────────────────────────
class ChatRequest(BaseModel):
    message: str = Field(min_length=1, max_length=8000)
    model: str = Field(min_length=1, max_length=300)
    # The conversation to continue. The SERVER keeps the history: the client no longer
    # sends it (and so can no longer forge it — audit A8). Missing = a new conversation.
    chat_id: Optional[int] = None
    engine: Optional[str] = Field(default=None, max_length=40)
    locale: str = Field(default="en", max_length=10)
    # datasources in focus on the page: context for the assistant, not a permission
    focus: list[int] = Field(default_factory=list, max_length=8)


def _sse(event: str, data: dict[str, Any]) -> bytes:
    return f"event: {event}\ndata: {json.dumps(data, ensure_ascii=False, default=str)}\n\n".encode()


def _tool_result_payload(part: Any) -> dict[str, Any]:
    """What the chat shows of a result: the outcome, and the TABLE when the tool returned
    one (the true numbers, not the model's transcription)."""
    content = getattr(part, "content", None)
    # refused by the tool, or its arguments by their schema: the model is told and tries again
    ok = type(part).__name__ != "RetryPromptPart" and getattr(part, "outcome", "success") == "success"
    out: dict[str, Any] = {"id": getattr(part, "tool_call_id", None), "name": getattr(part, "tool_name", None), "ok": ok}
    # a TABLE is the result of a query: `rows` is a list. (describe_datasource has `rows`
    # too, but there it is the number of rows.)
    if isinstance(content, dict) and isinstance(content.get("rows"), list) and isinstance(content.get("columns"), list) and "row_count" in content:
        out["table"] = {k: content.get(k) for k in ("datasource", "columns", "rows", "row_count", "truncated")}
        if isinstance(content.get("chart"), dict):
            out["chart"] = content["chart"]
    elif isinstance(content, dict) and content.get("error"):
        out["ok"], out["error"] = False, str(content["error"])[:500]
    elif isinstance(content, dict) and content.get("node"):
        # the flow editor's tools: which node they made or changed, and a step whose preview failed
        out["node"] = str(content["node"])
        if content.get("preview_error"):
            out["warning"] = str(content["preview_error"])[:500]
    elif isinstance(content, dict) and isinstance(content.get("datasources"), list):
        out["count"] = len(content["datasources"])
    elif isinstance(content, list):
        out["count"] = len(content)
    elif not ok:
        out["error"] = str(content)[:500]
    if isinstance(content, dict):
        # the agent's tools (services/agent): how many they found, the object they read or made
        # (its name, for the step's words), the plan they added to
        listed = next((content[k] for k in _LISTS if isinstance(content.get(k), list)), None)
        if listed is not None and "count" not in out:
            out["count"] = len(listed)
        if isinstance(content.get("name"), str) and content["name"]:
            out["subject"] = content["name"][:120]
        if isinstance(content.get("plan_id"), int):
            out["plan_id"] = content["plan_id"]
    return out


# the lists the agent's reading tools return, for a step's count
_LISTS = ("results", "folders", "connections", "runs", "environments")


# ── saved conversations ──────────────────────────────────────────────────────
@router.get("/chats")
def list_chats(user: User = Depends(get_current_user), session: Session = Depends(get_session)):
    """The conversations of WHOEVER ASKS, newest first. Never those of others.

    For an OBSERVER the list is empty by construction — their conversations are not
    saved — but it is said out loud here: if one day something wrote a chat in their
    name, it would not be served to anyone signing in with the shared account anyway."""
    if is_observer_only(session, user):
        return []
    return ai_chats.listing(session, user, get_settings().ai.max_chats_listed)


@router.get("/chats/{chat_id}")
def get_chat(chat_id: int, user: User = Depends(get_current_user), session: Session = Depends(get_session)):
    """A whole conversation, ready to put back on screen: questions, answers, steps and the
    cost of each turn."""
    return ai_chats.detail(session, user, chat_id)


@router.delete("/chats/{chat_id}", status_code=204)
def delete_chat(chat_id: int, user: User = Depends(get_current_user), session: Session = Depends(get_session)):
    ai_chats.remove(session, user, chat_id)


@router.get("/chats/{chat_id}/turns/{seq}/steps/{step_id}/export")
async def export_step(
    chat_id: int, seq: int, step_id: str, fmt: str = "csv",
    request: Request = None,  # type: ignore[assignment]
    user: User = Depends(get_current_user),
    session: Session = Depends(get_session),
):
    """Downloads the COMPLETE result of an assistant query.

    The chat shows at most `AI__MAX_RESULT_ROWS` rows; the file holds them all, because
    the engine runs the query again on the normal export path — streaming, format cap,
    audit. The SQL is read again from the saved turn: the client sends only the step's
    id, never a query."""
    if fmt not in ("csv", "xlsx"):
        raise HTTPException(status_code=422, detail="Unsupported format: use csv or xlsx")
    datasource_id, sql = ai_chats.step_query(session, user, chat_id, seq, step_id)
    # the permissions are checked NOW: the conversation may be old and whoever wrote it may
    # have lost access meanwhile
    ds = session.get(Datasource, datasource_id)
    if ds is None or ds.project_id not in readable_project_ids(session, user) or ds.id in protected_datasource_ids(session):
        raise HTTPException(status_code=404, detail="Datasource not available")
    name = re.sub(r"[^A-Za-z0-9._-]+", "_", ds.name)[:60] or "result"
    payload = {
        "bucket": ds.bucket, "input_key": ds.key,
        "operations": [{"type": "sql", "params": {"query": sql}}],
        "format": fmt, "filename": f"{name}.{fmt}",
    }
    engine = await pick_engine(session, None)
    if engine:
        payload["engine"] = engine
    audit.record_audit(
        session, actor=user, action=audit.EXPORT_DOWNLOAD, request=request,
        target_type="datasource", target_id=ds.id, target_label=ds.name,
        detail={"format": fmt, "via": "ai", "chat_id": chat_id, "sql": sql[:2000]},
    )
    client = get_engine_client()
    req = client.build_request("POST", "/tasks/export", json=payload, timeout=600)
    resp = await client.send(req, stream=True)
    if resp.status_code >= 400:
        text = (await resp.aread()).decode(errors="replace")[:500]
        await resp.aclose()
        raise HTTPException(status_code=resp.status_code, detail=f"Export failed: {text}")
    return StreamingResponse(
        resp.aiter_bytes(),
        status_code=resp.status_code,
        media_type=resp.headers.get("content-type"),
        headers={"Content-Disposition": resp.headers.get("content-disposition", f'attachment; filename="{name}.{fmt}"')},
        background=BackgroundTask(resp.aclose),
    )


def _check_spending(session: Session, user: User) -> None:
    """The daily caps, checked BEFORE the stream opens: a refusal must come as an
    error of the request, not as an event halfway through an answer."""
    refusal = ai_chats.over_the_ceiling(session, user)
    if refusal:
        raise HTTPException(status_code=429, detail=refusal)


REFUSED = "The model declined to answer this request. Rephrase it, or try another model."
TOO_LONG = "The answer went over the length allowed for one request. Ask for it in smaller pieces."
NO_USABLE_ANSWER = "The model gave no usable answer. Try again, or choose another model."
# what the library says when a tool's calls were refused one time too many (tool_manager._check_max_retries)
_RETRIES_OUT = re.compile(r"^Tool '([^']+)' exceeded max retries")


def _refused_too_often(e: Any, kind: str) -> Optional[str]:
    """The words for a turn that stopped because the model kept calling one tool wrongly: which step,
    and where the reasons are. None when the turn failed for another reason.

    The reasons themselves are not repeated: each refusal is a step of the turn already, with its own."""
    hit = _RETRIES_OUT.match(str(getattr(e, "message", "") or ""))
    if hit is None:
        return None
    name = hit.group(1)
    known = AGENT_TOOLS.get(name) if kind == "assistant" else None
    step = known.title if known is not None else name
    return (f"The assistant kept getting «{step}» wrong: each of its calls was refused, and the turn stopped there. The steps "
            "above say why each was refused. Ask again, saying more precisely what you want, or try another model.")


def _cut_short(messages: list[Any]) -> bool:
    return bool(messages) and getattr(messages[-1], "finish_reason", None) == "length"


def _provider_of(model_id: str) -> str:
    with _new_session() as session:
        return ai_models.provider_label(session, model_id) or ai_models.model_name(model_id)


def _what_it_said(e: Any) -> str:
    """For the log, and only for a request it refused: its reason is what an administrator needs,
    and a refused key may come back quoted in the others."""
    if getattr(e, "status_code", None) != 400 or not isinstance(getattr(e, "body", None), dict):
        return ""
    said = e.body.get("error") if isinstance(e.body.get("error"), dict) else e.body
    return f": {str(said.get('message'))[:300]}"


async def _turn_stream(
    *, agent: Any, message: str, history: list, deps: Any, model: Any, model_id: str, user: User,
    engine: Optional[str], ephemeral: bool, chat_id: Optional[int], locale: str,
    kind: str = "assistant", flow_id: Optional[int] = None,
    extra_done: Optional[Callable[[], dict[str, Any]]] = None,
    request_limit: Optional[int] = None,
) -> AsyncIterator[bytes]:
    """One turn of either assistant, as Server-Sent Events: text, tool calls and
    results, then `done` with the usage — after the turn is saved on the server (a
    new conversation is born here, at the end of its first turn) — or `error`.

    A turn stopped halfway (a cap, the provider, an unexpected error, the person's
    Stop or a page that closed) has still cost what its requests cost: that goes to
    the spending ledger, which the daily caps read. `extra_done` goes with `error` too: the flow editor applies what was
    built before the stop."""
    from pydantic_ai import (
        AgentRunResultEvent, capture_run_messages, FunctionToolCallEvent, FunctionToolResultEvent, ModelMessagesTypeAdapter,
        PartDeltaEvent, PartStartEvent, TextPart, TextPartDelta,
    )
    from pydantic_ai.exceptions import (
        ContentFilterError, IncompleteToolCall, ModelAPIError, ModelHTTPError, UnexpectedModelBehavior, UsageLimitExceeded,
    )
    from pydantic_ai.usage import RunUsage, UsageLimits

    cfg = get_settings().ai
    # ours, passed in: pydantic-ai counts into it, so a turn that stops halfway still says what it spent
    spent = RunUsage()
    accounted = False
    # when each tool call started: its step shows how long it took
    started: dict[str, float] = {}

    # the run's messages as they are made: what a turn that does not end had done (the library keeps a
    # response or a tool call it was stopped in, marked as interrupted, and mends it when it is replayed)
    run_messages: list[Any] = []
    # A turn that did not end is worth remembering when what it did still stands: the chat's drafts and
    # plans live on the server, and the flow editor is handed the canvas with the error. A proposal of
    # the script or Bayesian assistant that never reached the person is not something to build on.
    keeps_unfinished = kind in ("assistant", "flow") and not ephemeral

    def settle(*, remember: bool = True) -> dict[str, Any]:
        """An unfinished turn, once: saved as far as it went when there is something to remember, and
        what it spent on the ledger either way. What it returns goes with the error: the conversation."""
        nonlocal accounted, chat_id
        if accounted or not spent.requests:
            return {}
        accounted = True
        cost = ai_pricing.cost_of(spent, model_id)
        new = run_messages[len(history):] if remember and keeps_unfinished else []
        # a question the model never began to answer leaves nothing: only its request
        if not any(type(m).__name__ == "ModelResponse" and m.parts for m in new):
            new = []
        try:
            with _new_session() as s:
                if new:
                    if chat_id is None:
                        chat_id = getattr(deps, "chat_id", None)
                    if chat_id is None:
                        chat_id = ai_chats.create(s, user, message, model_id, engine, kind=kind, flow_id=flow_id).id
                    ai_chats.save_turn(
                        s, chat_id, question=message, messages=ModelMessagesTypeAdapter.dump_python(new, mode="json"),
                        model_id=model_id, input_tokens=spent.input_tokens, output_tokens=spent.output_tokens,
                        requests=spent.requests, cost=cost,
                        metadata_only=bool(getattr(deps, "metadata_turn", False)), unfinished=True,
                    )
                    return {"chat_id": chat_id}
                ai_chats.record_spend(s, user_id=user.id, model_id=model_id, input_tokens=spent.input_tokens,
                                      output_tokens=spent.output_tokens, cost=cost)
        except Exception:  # noqa: BLE001 — the user already has the error: the ledger must not hide it
            logger.exception("assistant: the interrupted turn was not saved or counted (chat %s)", chat_id)
        return {}

    def unfinished(*, remember: bool = True) -> dict[str, Any]:
        kept = settle(remember=remember)
        try:
            return {**kept, **(extra_done() if extra_done is not None else {})}
        except Exception:  # noqa: BLE001
            return kept

    captured = capture_run_messages()
    run_messages = captured.__enter__()
    try:
        async with agent.run_stream_events(
            message, message_history=history, deps=deps, model=model, usage=spent,
            # the rounds do not cap the tokens: ai_agent.TurnGuard does, and the cost, or an inflated
            # history would spend as much as it likes (audit A8)
            usage_limits=UsageLimits(request_limit=request_limit or cfg.max_requests),
        ) as events:
            async for ev in events:
                if isinstance(ev, PartStartEvent) and isinstance(ev.part, TextPart):
                    if ev.part.content:
                        yield _sse("text", {"delta": ev.part.content})
                elif isinstance(ev, PartDeltaEvent) and isinstance(ev.delta, TextPartDelta):
                    if ev.delta.content_delta:
                        yield _sse("text", {"delta": ev.delta.content_delta})
                elif isinstance(ev, FunctionToolCallEvent):
                    try:
                        args = ev.part.args_as_dict()
                    except Exception:  # noqa: BLE001 — malformed arguments: the tool will see them
                        args = {}
                    started[ev.part.tool_call_id] = time.monotonic()
                    call = {"id": ev.part.tool_call_id, "name": ev.part.tool_name, "args": args}
                    known = AGENT_TOOLS.get(ev.part.tool_name) if kind == "assistant" else None
                    if known is not None:
                        # the agent's tools: what the step does, in words, for a tool the page has no words for
                        call["title"] = known.title
                    yield _sse("tool_call", call)
                elif isinstance(ev, FunctionToolResultEvent):
                    result = _tool_result_payload(ev.part)
                    since = started.pop(ev.part.tool_call_id, None)
                    if since is not None:
                        result["duration_ms"] = round((time.monotonic() - since) * 1000)
                    yield _sse("tool_result", result)
                elif isinstance(ev, AgentRunResultEvent):
                    usage = ev.result.usage
                    usage = usage() if callable(usage) else usage  # a method in 1.x, a property in 2.x
                    # pydantic-ai prices under the PROVIDER: with our OpenAI-compatible endpoint many
                    # models are not found. The fallback looks by name (see ai_pricing).
                    cost = ai_pricing.cost_of(usage, model_id)
                    # this turn's NEW messages: the earlier history is saved already and must not be
                    # written again
                    try:
                        new_items = ev.result.new_messages()
                    except AttributeError:  # pragma: no cover — older pydantic-ai
                        new_items = ev.result.all_messages()[len(history):]
                    turn = None
                    accounted = True  # from here the turn is saved, or its spending recorded
                    try:
                        # an OWN session: the request's is closed already, the stream lives longer
                        with _new_session() as s_save:
                            if ephemeral:
                                ai_chats.record_spend(
                                    s_save, user_id=user.id, model_id=model_id,
                                    input_tokens=usage.input_tokens,
                                    output_tokens=usage.output_tokens, cost=cost,
                                )
                                raise _NothingToSave
                            if chat_id is None:
                                # the Assistant page's agent creates a new conversation before its first draft or plan
                                chat_id = getattr(deps, "chat_id", None)
                            if chat_id is None:
                                chat_id = ai_chats.create(s_save, user, message, model_id, engine, kind=kind, flow_id=flow_id).id
                            turn = ai_chats.save_turn(
                                s_save, chat_id, question=message,
                                messages=ModelMessagesTypeAdapter.dump_python(new_items, mode="json"),
                                model_id=model_id, input_tokens=usage.input_tokens,
                                output_tokens=usage.output_tokens, requests=usage.requests, cost=cost,
                                metadata_only=bool(getattr(deps, "metadata_turn", False)),
                            )
                            summary = ai_chats.summary(s_save, s_save.get(AiChat, chat_id))
                    except _NothingToSave:
                        summary = None  # observer: there is nothing to summarize
                    except Exception:  # noqa: BLE001 — the answer was given already: it is not lost to a saving error
                        logger.exception("assistant: turn not saved (chat %s)", chat_id)
                        summary = None
                    yield _sse("done", {
                        "chat_id": chat_id,
                        "seq": turn.seq if turn is not None else None,
                        "usage": {
                            "requests": usage.requests, "input_tokens": usage.input_tokens,
                            "output_tokens": usage.output_tokens,
                            "cost_usd": str(cost) if cost is not None else None,
                        },
                        "chat_total": summary,
                        # the model ran out of room: what it wrote stops there, and the page says so
                        "truncated": _cut_short(new_items),
                        **(extra_done() if extra_done is not None else {}),
                    })
                    # The model writes the title, but AFTER closing the turn: doing it earlier would have
                    # kept the status line on «writing the answer» while it was writing the title. Its
                    # cost is added to the turn. (The flow editor shows no list of conversations: no
                    # title there.)
                    if turn is not None and turn.seq == 0 and kind == "assistant":
                        _in_flight.add(asyncio.create_task(
                            _name_chat(chat_id, turn.id, model_id, message, locale)
                        ))
    except metadata_only.TurnOutdated:
        logger.info("assistant: metadata-only mode came on during a turn (chat %s): it stops", chat_id)
        # what the turn read was read outside the mode: not something a later turn may be given
        yield _sse("error", {"code": "metadata_only", "message": metadata_only.TURN_OUTDATED, **unfinished(remember=False)})
    except UsageLimitExceeded as e:
        # the same event for steps, tokens and cost: the user needs to know the question was
        # too big, not which counter stopped it
        logger.info("assistant: usage cap reached (chat %s): %s", chat_id, e)
        yield _sse("error", {"code": "too_many_steps", "message": "The question went beyond the limits set for a single turn. Try narrowing it down.", **unfinished()})
    except (ai_agent.ModelRefused, ContentFilterError):
        # an answer of the API, not a failure. `discard`: what was written before it is not an answer
        logger.info("assistant: the model declined the turn (chat %s, model %s)", chat_id, model_id)
        yield _sse("error", {"code": "refused", "discard": True, "message": REFUSED, **unfinished(remember=False)})
    except IncompleteToolCall:
        logger.warning("assistant: a tool call went over the length allowed (chat %s, model %s)", chat_id, model_id)
        yield _sse("error", {"code": "too_long", "message": TOO_LONG, **unfinished()})
    except UnexpectedModelBehavior as e:
        logger.warning("assistant: no usable answer from the model (chat %s, model %s)", chat_id, model_id, exc_info=True)
        refused = _refused_too_often(e, kind)
        yield _sse("error", {"code": "tool_refused" if refused else "model_behavior", "message": refused or NO_USABLE_ANSWER,
                             **unfinished()})
    except ModelAPIError as e:
        status = e.status_code if isinstance(e, ModelHTTPError) else None
        logger.warning("assistant: the provider answered %s for %s%s", status or "nothing", model_id, _what_it_said(e))
        code, message = ai_models.failure(status, _provider_of(model_id))
        yield _sse("error", {"code": code, "message": message, **unfinished()})
    except Exception:  # noqa: BLE001 — the stream has started already: the error goes INSIDE the stream
        logger.exception("assistant: error during the conversation")
        yield _sse("error", {"code": "internal", "message": "Unexpected error in the assistant.", **unfinished()})
    finally:
        try:
            captured.__exit__(None, None, None)
        except (ValueError, RuntimeError):  # ended from another context than it began in: nothing to put back there
            pass
        # A turn the person stopped, or whose page went away, ends here and nowhere else: closing
        # the stream cancels this generator, which is no Exception, so none of the branches above
        # runs. What it spent is still spent: without this line Stop would take a turn off the
        # ledger, and the daily caps with it. (Nothing awaits before it: a cancellation cannot cut it.)
        # It is remembered only in a conversation the page already knows, and only the chat's: a new
        # one would be a conversation nobody can find again, and the flow editor never got the canvas
        # this turn built, so a later turn would be told of nodes that are not there.
        settle(remember=kind == "assistant" and chat_id is not None)
        await ai_agent.close_model(model)


_SSE_HEADERS = {"Cache-Control": "no-cache", "X-Accel-Buffering": "no"}


@router.post("/chat")
async def chat(
    body: ChatRequest,
    request: Request,
    user: User = Depends(get_current_user),
    session: Session = Depends(get_session),
) -> StreamingResponse:
    ai_models.refuse_unless_usable(session, body.model)
    cfg = get_settings().ai
    engine = await pick_engine(session, body.engine)
    # A NEW conversation: the row is created when the turn is over (see ai_chats.crea), so
    # an interrupted request leaves no empty chat.
    _check_spending(session, user)
    # OBSERVER: the conversation is saved nowhere. It is a shared account on an open
    # installation — a public demo — and a stranger's questions must neither stay nor be
    # readable by the next visitor. Only the accounting remains, without text, because
    # the spending cap must keep seeing what whoever comes in from there costs.
    ephemeral = is_observer_only(session, user)
    chat = (ai_chats.open_session(session, user, body.chat_id, body.model, engine)
            if body.chat_id and not ephemeral else None)
    chat_id = chat.id if chat is not None else None
    withheld = metadata_only.on("chat")
    history = ai_chats.history(session, chat, cfg.max_history_messages, withheld) if chat is not None else []

    # The agent reads and builds with the registry's tools (services/agent/chat.py): an
    # observer only reads. What it builds is a plan the person confirms from its card: the
    # audit of every action says it came from the chat. (An observer's queries have no
    # preview slot: without a saved chat there is no earlier question to overtake, and two
    # visitors of the shared guest must not cancel each other's.)
    level = "read" if ephemeral else "write"
    if request is not None:
        request.state.via = "chat"
    deps = ai_agent.ChatDeps(
        user=user, session_factory=_new_session, engine=engine, model_id=body.model,
        locale=body.locale, request=request, chat_id=chat_id,
        focus=ai_agent.readable_focus(session, user, body.focus),
        prompt=ai_prompts.text(session, "assistant"),
        level=level, ephemeral=ephemeral, question=body.message,
        plans=agent_chat.plans_in_words(session, user, chat_id, withheld),
        metadata_turn=withheld, history_withheld=withheld and chat is not None and ai_chats.turns_withheld(session, chat),
    )
    stream = _turn_stream(
        agent=agent_chat.agent, message=body.message, history=history, deps=deps,
        model=ai_agent.build_model(body.model), model_id=body.model, user=user, engine=engine,
        ephemeral=ephemeral, chat_id=chat_id, locale=body.locale,
        extra_done=lambda: agent_chat.turn_extras(deps),
        request_limit=agent_chat.request_limit(level, cfg.max_requests, cfg.max_flow_requests),
    )
    return StreamingResponse(stream, media_type="text/event-stream", headers=_SSE_HEADERS)


# ── the flow editor's assistant ──────────────────────────────────────────────
class FlowAssistRequest(BaseModel):
    message: str = Field(min_length=1, max_length=8000)
    model: str = Field(min_length=1, max_length=300)
    chat_id: Optional[int] = None
    # the flow being edited, None while it is not saved yet
    flow_id: Optional[int] = None
    # the canvas as the editor saves it: the assistant changes THIS, not the saved flow
    definition: str = Field(max_length=ai_flow_agent.MAX_DEFINITION_CHARS)
    engine: Optional[str] = Field(default=None, max_length=40)
    locale: str = Field(default="en", max_length=10)
    selected: Optional[str] = Field(default=None, max_length=100)
    # the editor's id counters ({"op-": 12, ...}): new nodes never take back the id of
    # one the user just deleted, whose columns and counts the editor may still hold
    counters: dict[str, int] = Field(default_factory=dict, max_length=8)


@router.post("/flow-assist")
async def flow_assist(
    body: FlowAssistRequest,
    request: Request,
    user: User = Depends(get_current_user),
    session: Session = Depends(get_session),
) -> StreamingResponse:
    """One turn of the flow editor's assistant. It changes the canvas the editor
    sent and returns it in `done.definition` (null when nothing changed), with the
    nodes it added or changed in `done.touched`: the editor applies it as one Undo
    step, and lists `done.settings_changed` (the settings of test and model steps the
    turn changed). It never saves, runs or schedules the flow."""
    ai_models.refuse_unless_usable(session, body.model)
    cfg = get_settings().ai
    if is_observer_only(session, user):
        raise HTTPException(status_code=403, detail="Observers do not change flows")
    flow = ai_flow_agent.flow_of(session, body.flow_id)
    if body.flow_id is not None and flow is None:
        raise HTTPException(status_code=404, detail="Flow not found")
    if flow is not None:
        ensure_can(session, user, flow.project_id, Capability.EDIT)
    # an existing flow keeps the engine it has even if the administrator no longer
    # offers it for new choices: the editor still previews it
    engine = body.engine if flow is not None and body.engine and body.engine == flow.engine else await pick_engine(session, body.engine)
    _check_spending(session, user)
    draft = ai_flow_agent.parse_definition(body.definition, body.counters)
    chat = ai_chats.open_session(session, user, body.chat_id, body.model, engine, kind="flow") if body.chat_id else None
    if chat is not None:
        # a conversation started on a new flow follows it once saved; another flow's is not continued here
        ai_chats.follow_flow(session, chat, flow.id if flow is not None else None)
    chat_id = chat.id if chat is not None else None
    withheld = metadata_only.on("chat")
    history = ai_chats.history(session, chat, cfg.max_history_messages, withheld) if chat is not None else []
    deps = ai_flow_agent.FlowDeps(
        user=user, session_factory=_new_session, engine=engine, model_id=body.model, locale=body.locale,
        request=request, chat_id=chat_id, draft=draft,
        flow_id=flow.id if flow is not None else None, flow_name=flow.name if flow is not None else "",
        project_id=flow.project_id if flow is not None else None, selected=body.selected,
        preview_key=uuid4().hex[:10], prompt=ai_prompts.text(session, "flow"),
        metadata_turn=withheld, history_withheld=withheld and chat is not None and ai_chats.turns_withheld(session, chat),
    )

    def changes() -> dict[str, Any]:
        # `settings_changed`: every setting of a test or model step on the canvas the turn changed, worked out from the
        # canvas (not from the model's words): the editor lists them under the answer
        return {"definition": json.dumps(draft.definition()) if draft.changed() else None,
                "touched": [n for n in draft.touched if any(x["id"] == n for x in draft.nodes)],
                "settings_changed": draft.settings_changed()}

    stream = _turn_stream(
        agent=ai_flow_agent.flow_agent, message=body.message, history=history, deps=deps,
        model=ai_agent.build_model(body.model), model_id=body.model, user=user, engine=engine,
        ephemeral=False, chat_id=chat_id, locale=body.locale, kind="flow",
        flow_id=flow.id if flow is not None else None, extra_done=changes, request_limit=cfg.max_flow_requests,
    )
    return StreamingResponse(stream, media_type="text/event-stream", headers=_SSE_HEADERS)


# ── the script editor's assistant ────────────────────────────────────────────
class ScriptFileIn(BaseModel):
    path: str = Field(min_length=1, max_length=900)
    content: str = Field(max_length=300_000)


class ScriptColumnIn(BaseModel):
    name: str = Field(max_length=300)
    dtype: str = Field(default="", max_length=100)


class ScriptInputIn(BaseModel):
    variable: str = Field(min_length=1, max_length=200)
    columns: list[ScriptColumnIn] = Field(default_factory=list, max_length=2000)


class ScriptAssistRequest(BaseModel):
    message: str = Field(min_length=1, max_length=8000)
    model: str = Field(min_length=1, max_length=300)
    chat_id: Optional[int] = None
    environment_id: int
    files: list[ScriptFileIn] = Field(default_factory=list, max_length=60)
    entrypoint: str = Field(default="", max_length=900)
    # names only: the script's variables, as the editor lists them
    variables: list[str] = Field(default_factory=list, max_length=300)
    # names and types of the inputs' columns: no rows
    inputs: list[ScriptInputIn] = Field(default_factory=list, max_length=50)
    output: Literal["required", "optional", "none"] = "optional"
    saved: bool = False
    # the last run's log, when it failed: only its error part reaches the model
    run_log: str = Field(default="", max_length=300_000)
    run_exit_code: Optional[int] = None
    locale: str = Field(default="en", max_length=10)


@router.post("/script-assist")
async def script_assist(
    body: ScriptAssistRequest,
    request: Request,
    user: User = Depends(get_current_user),
    session: Session = Depends(get_session),
) -> StreamingResponse:
    """One turn of the script editor's assistant. Its proposal of files comes back in
    `done.proposal` (null when it proposed nothing): the editor applies it if the person
    wants. No data reaches the model: the code, the environment, the names of the
    variables and of the inputs' columns, and the error of a failed run; in metadata-only
    mode not even that (`done.error_withheld`: the person is told)."""
    from app.models import ScriptEnvironment, ScriptEnvironmentVersion
    from app.services import script_nodes

    ai_models.refuse_unless_usable(session, body.model)
    cfg = get_settings().ai
    if is_observer_only(session, user):
        raise HTTPException(status_code=403, detail="Observers do not write scripts")
    env = session.get(ScriptEnvironment, body.environment_id)
    if env is None or not script_nodes.can_use(session, user, env):
        raise HTTPException(status_code=404, detail="Environment not found")
    if sum(len(f.content) for f in body.files) > script_nodes.MAX_CODE_BYTES:
        raise HTTPException(status_code=422, detail="The code is too large for the assistant")
    _check_spending(session, user)
    version = session.get(ScriptEnvironmentVersion, env.current_version_id) if env.current_version_id else None
    if version is None:  # never built: the latest declared
        version = session.exec(select(ScriptEnvironmentVersion).where(ScriptEnvironmentVersion.environment_id == env.id)
                               .order_by(ScriptEnvironmentVersion.number.desc())).first()
    error = ""
    withheld = metadata_only.on("chat")
    failed_run = bool(body.run_log) or body.run_exit_code is not None
    if failed_run and not withheld:
        error = ai_script_agent.error_excerpt(body.run_log, env.language)
        if not error and body.run_exit_code is not None:
            error = f"(no error message in the log; the process ended with exit code {body.run_exit_code})"
    chat = ai_chats.open_session(session, user, body.chat_id, body.model, None, kind="script") if body.chat_id else None
    chat_id = chat.id if chat is not None else None
    history = ai_chats.history(session, chat, cfg.max_history_messages, withheld) if chat is not None else []
    deps = ai_script_agent.ScriptDeps(
        user=user, session_factory=_new_session, engine=None, model_id=body.model, locale=body.locale,
        request=request, chat_id=chat_id, language=env.language,
        language_version=version.language_version if version else "", environment=env.name,
        packages=[p.strip() for p in (version.packages if version else "").splitlines() if p.strip()],
        variables=[v for v in body.variables if v], files=[f.model_dump() for f in body.files],
        entrypoint=body.entrypoint, inputs=[i.model_dump() for i in body.inputs], output=body.output,
        saved=body.saved, error=error, prompt=ai_prompts.text(session, "script"),
        metadata_turn=withheld, history_withheld=withheld and chat is not None and ai_chats.turns_withheld(session, chat),
        error_withheld=withheld and failed_run, exit_code=body.run_exit_code if withheld else None,
    )
    stream = _turn_stream(
        agent=ai_script_agent.script_agent, message=body.message, history=history, deps=deps,
        model=ai_agent.build_model(body.model), model_id=body.model, user=user, engine=None,
        ephemeral=False, chat_id=chat_id, locale=body.locale, kind="script",
        extra_done=lambda: {"proposal": deps.proposal, "error_withheld": deps.error_withheld},
    )
    return StreamingResponse(stream, media_type="text/event-stream", headers=_SSE_HEADERS)


# ── the Bayesian model editor's assistant ────────────────────────────────────
class BayesRunIn(BaseModel):
    """The facts of a run the person chose to read: the sampler's and each node's extremes. The route
    that gives them (lot A4) sends nothing else, and the agent keeps only these keys."""
    version: Optional[int] = None
    sampler: dict[str, float] = Field(default_factory=dict, max_length=40)
    nodes: list[dict[str, Any]] = Field(default_factory=list, max_length=ai_bayes_agent.MAX_RUN_NODES)


class BayesAssistRequest(BaseModel):
    message: str = Field(min_length=1, max_length=8000)
    model: str = Field(min_length=1, max_length=300)
    chat_id: Optional[int] = None
    graph: dict[str, Any]
    findings: list[dict[str, Any]] = Field(default_factory=list, max_length=200)
    selected: Optional[str] = Field(default=None, max_length=100)
    preview: dict[str, dict[str, Optional[float]]] = Field(default_factory=dict, max_length=400)
    run: Optional[BayesRunIn] = None
    version: Optional[int] = None  # the version the editor holds, to say when a run is of another
    saved: bool = True
    locale: str = Field(default="en", max_length=10)


@router.post("/bayes-assist")
async def bayes_assist(
    body: BayesAssistRequest,
    request: Request,
    user: User = Depends(get_current_user),
    session: Session = Depends(get_session),
) -> StreamingResponse:
    """One turn of the Bayesian model editor's assistant. Its proposal comes back in `done.proposal`
    (null when it proposed nothing): `{summary, changes: [{node, field, slot, before, value, why}]}`,
    which the editor places, checks with `POST /bayes-models/check` and applies if the person wants.
    What reaches the model: the graph, the findings, the preview's numbers and, of a run, the
    sampler's facts and each node's extremes of R-hat and ESS; never a row of data, never a posterior
    number, in any mode."""
    ai_models.refuse_unless_usable(session, body.model)
    cfg = get_settings().ai
    if is_observer_only(session, user):
        raise HTTPException(status_code=403, detail="Observers do not write models")
    if not ai_bayes_agent.group_usable(session, user):
        raise HTTPException(status_code=404, detail="Bayesian models are not available to you")
    if len(json.dumps(body.graph, separators=(",", ":"), ensure_ascii=False).encode()) > ai_bayes_agent.limit("max_graph_bytes"):
        raise HTTPException(status_code=422, detail="The graph is too large for the assistant")
    _check_spending(session, user)
    withheld = metadata_only.on("chat")
    chat = ai_chats.open_session(session, user, body.chat_id, body.model, None, kind="bayes") if body.chat_id else None
    chat_id = chat.id if chat is not None else None
    history = ai_chats.history(session, chat, cfg.max_history_messages, withheld) if chat is not None else []
    deps = ai_bayes_agent.BayesDeps(
        user=user, session_factory=_new_session, engine=None, model_id=body.model, locale=body.locale,
        request=request, chat_id=chat_id, graph=body.graph, findings=body.findings, selected=body.selected,
        preview=body.preview, run=body.run.model_dump() if body.run else None, editor_version=body.version,
        saved=body.saved, prompt=ai_prompts.text(session, "bayes"),
        metadata_turn=withheld, history_withheld=withheld and chat is not None and ai_chats.turns_withheld(session, chat),
    )
    stream = _turn_stream(
        agent=ai_bayes_agent.bayes_agent, message=body.message, history=history, deps=deps,
        model=ai_agent.build_model(body.model), model_id=body.model, user=user, engine=None,
        ephemeral=False, chat_id=chat_id, locale=body.locale, kind="bayes",
        extra_done=lambda: {"proposal": deps.proposal},
    )
    return StreamingResponse(stream, media_type="text/event-stream", headers=_SSE_HEADERS)


@router.get("/flow-chats/latest")
def latest_flow_chat(flow_id: int, user: User = Depends(get_current_user), session: Session = Depends(get_session)):
    """The user's latest conversation with the flow editor's assistant about this
    flow, to show again when the editor opens it; null when there is none."""
    if is_observer_only(session, user):
        return None
    chat = ai_chats.latest_flow_chat(session, user, flow_id)
    return ai_chats.detail(session, user, chat.id) if chat is not None else None


# Background tasks must be kept by reference: asyncio keeps only a weak reference to
# them, and without this the title would vanish halfway at the garbage collector's
# discretion.
_in_flight: set = set()


class _NothingToSave(Exception):
    """Not an error: it only says there is no conversation to write for this turn
    (observer). It serves to leave the saving block without going through the `except`
    that logs a fault."""


async def _name_chat(chat_id: int, turn_id: int, model_id: str, question: str, locale: str) -> None:
    """Names the conversation just born, outside the user's turn."""
    try:
        with _new_session() as session:
            prompt = ai_prompts.text(session, "title")
        title, usage = await ai_agent.suggest_title(model_id, question, locale, prompt)
        with _new_session() as session:
            if title:
                ai_chats.rename(session, chat_id, title)
            ai_chats.add_cost(session, turn_id, ai_pricing.cost_of(usage, model_id) if usage else None)
    except Exception:  # noqa: BLE001 — an extra: the conversation keeps the fallback title
        logger.info("assistant: chat %s not renamed", chat_id, exc_info=True)
    finally:
        _in_flight.discard(asyncio.current_task())
