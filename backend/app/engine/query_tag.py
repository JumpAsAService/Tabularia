"""The label of a task's queries.

Whoever starts an interactive job (the preview) declares a label; the ClickHouse engine
puts it at the start of the query id of EVERY query of that job («label.<uuid>»; not in
`log_comment`, which is part of the key of ClickHouse's query cache). It serves one thing:
killing them on the server (`KILL QUERY WHERE startsWith(query_id, 'label.')`) when the job is
interrupted. Interrupting the worker is not enough — the server goes on running, and a
step-cache write goes on for a minute for a result nobody will read.

A ContextVar and not a parameter of `preview()`: the signature is common to the engines
and the others would have no use for it.
"""
from contextlib import contextmanager
from contextvars import ContextVar
import math
import re
import time

_TAG: ContextVar[str | None] = ContextVar("tabularia_query_tag", default=None)
_SAFE = re.compile(r"^[A-Za-z0-9:_-]{1,96}$")


def current_query_tag() -> str | None:
    return _TAG.get()


def is_safe_tag(tag: str) -> bool:
    """The label ends up inside a KILL QUERY: harmless characters only."""
    return bool(_SAFE.match(tag or ""))


@contextmanager
def query_tag(tag: str | None):
    token = _TAG.set(tag if tag and is_safe_tag(tag) else None)
    try:
        yield
    finally:
        _TAG.reset(token)


# ── ClickHouse's query cache, for the questions of a semantic model ─────────────────────────────────────
# Whoever asks a model's question says for how long an answer to the same text may be served again by the
# server (the engines that have no such cache ignore it). The key of that cache is the text of the query and
# its settings, so a question with other row-rule values is another text, and two people with different
# values never share an answer. It is declared around the question's own read only: the reads of the
# permissions are never put in it, a changed permission is seen at once.
_CACHE_SECONDS: ContextVar[int] = ContextVar("tabularia_query_cache_seconds", default=0)


def current_query_cache() -> int:
    return _CACHE_SECONDS.get()


@contextmanager
def query_cache(seconds: int):
    token = _CACHE_SECONDS.set(max(0, int(seconds or 0)))
    try:
        yield
    finally:
        _CACHE_SECONDS.reset(token)


# The most bytes of SQL the server reads for a query (`max_query_size`; ClickHouse's default is 256 KiB). A model's question
# raises it for its own read: the row rules of a person may hold thousands of values, and they are written in every branch.
_QUERY_SIZE: ContextVar[int] = ContextVar("tabularia_query_size", default=0)


def current_query_size() -> int:
    return _QUERY_SIZE.get()


@contextmanager
def query_size(nbytes: int):
    token = _QUERY_SIZE.set(max(0, int(nbytes or 0)))
    try:
        yield
    finally:
        _QUERY_SIZE.reset(token)


# The time of the work in hand: the seconds it was given and when they are over (`time.monotonic()`); None = no limit.
# `semantic/deadline.py` interrupts the thread then, but a thread waiting for a server's answer, or inside a native call, is
# interrupted only once that returns: the engines that run their queries so also tell the query itself when to stop
# (`max_execution_time`).
_TIME: ContextVar[tuple[float, float] | None] = ContextVar("tabularia_query_time", default=None)


def current_query_time(whole: bool = False) -> int | None:
    """Whole seconds a query may still run, never less than 1; None = no limit. A second more than what is left, so
    that the interruption comes first and the error is the work's («too long»), not the engine's. `whole`: of all the
    seconds given instead, the same number at every request, for a query whose settings are part of a cache's key."""
    held = _TIME.get()
    if held is None:
        return None
    seconds, ends = held
    return max(1, math.ceil(seconds if whole else ends - time.monotonic()) + 1)


@contextmanager
def query_time(seconds: float):
    """The queries of the block have `seconds` in all, or what an outer block leaves them if that is less."""
    mine, outer = (seconds, time.monotonic() + seconds), _TIME.get()
    token = _TIME.set(mine if outer is None or mine[1] < outer[1] else outer)
    try:
        yield
    finally:
        _TIME.reset(token)


def was_interrupted(exc: BaseException | None) -> bool:
    """True when the chain of causes holds the task's interruption (the preview was
    superseded: the worker gets SIGUSR1 → SoftTimeLimitExceeded). By NAME and not by
    type — the engine does not import Celery — going up the chain: the exception almost
    always arrives WRAPPED, in an EngineError when the task was talking to ClickHouse, in
    botocore's HTTPClientError when it was talking to S3. Seen live: 19 "raised
    unexpected" tracebacks in an hour for previews nobody waited for."""
    seen = 0
    while exc is not None and seen < 12:
        if type(exc).__name__ in ("SoftTimeLimitExceeded", "KeyboardInterrupt"):
            return True
        if "SoftTimeLimitExceeded" in str(exc):  # botocore reports it only in the message
            return True
        exc = exc.__cause__ or exc.__context__
        seen += 1
    return False
