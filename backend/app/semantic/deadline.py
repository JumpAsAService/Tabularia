"""A time limit on work that runs in the calling thread, with the interruption the engines already understand.

A dataset of a dashboard or a report that asks a model is bounded by `SEMANTIC__DATASET_SECONDS`. Past it the work
is interrupted from outside, by raising `KeyboardInterrupt` in the thread that runs it: the same interruption a
superseded preview gets (`SoftTimeLimitExceeded`, recognised by name in app/engine/query_tag.py). The engines
already clean up after it, which is the point: DuckDB interrupts its query, ClickHouse and BigQuery stop it
**on the server** (`KILL QUERY` by the label of the work, see `query_tag`), and the connection is forgotten.
"""
from __future__ import annotations

import contextlib
import ctypes
import threading
from collections.abc import Iterator

from app.engine.query_tag import was_interrupted


class Overrun(Exception):
    """The work took longer than it was given, and was interrupted."""


def _raise_in(thread_id: int, exc: type[BaseException] | None) -> None:
    ctypes.pythonapi.PyThreadState_SetAsyncExc(ctypes.c_ulong(thread_id), ctypes.py_object(exc) if exc else None)


@contextlib.contextmanager
def deadline(seconds: float) -> Iterator[None]:
    """Runs the block with at most `seconds`: past them it is interrupted and `Overrun` is raised. A block that
    ends first is left alone, and a timer that fired just after it ended leaves nothing pending."""
    thread = threading.get_ident()
    lock = threading.Lock()
    state = {"over": False, "fired": False}

    def fire() -> None:
        with lock:
            if not state["over"]:
                state["fired"] = True
                _raise_in(thread, KeyboardInterrupt)

    timer = threading.Timer(seconds, fire)
    timer.daemon = True
    timer.start()
    try:
        try:
            yield
        except BaseException as e:
            if state["fired"] and was_interrupted(e):
                raise Overrun(f"no answer in {seconds:g} seconds") from None
            raise
        finally:
            timer.cancel()
            with lock:
                state["over"] = True
                if state["fired"]:
                    _raise_in(thread, None)  # fired after the block ended: nothing must arrive later
    except KeyboardInterrupt:
        if state["fired"]:  # delivered a moment late, inside the cleanup above
            raise Overrun(f"no answer in {seconds:g} seconds") from None
        raise
