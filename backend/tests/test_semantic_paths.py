"""Which table answers a question over a materialized model (app/semantic/paths.py): the choice alone, on an engine that
says what it is told to say. That every path gives the same answer is tests/test_semantic_paths_live.py's."""
from __future__ import annotations

import pytest

from app.engine.base import DataSource
from app.semantic import aggregates as semagg
from app.semantic import paths
from app.semantic.paths import FILE_FACTOR, FILE_FIXED, SMALL_ROWS, Path, aggregate_answers


class Server:
    engine_name = "clickhouse"

    def __init__(self, copies=(), estimates=None):
        self.copies, self.estimates, self.asked = set(copies), estimates or {}, []

    def has_copy(self, source, sort_keys=None, indexes=None):
        return source.key in self.copies

    def estimate_rows(self, source, operations, sort_keys=None, indexes=None):
        self.asked.append(source.key)
        got = self.estimates.get(source.key)
        if isinstance(got, Exception):
            raise got
        return got


@pytest.fixture(autouse=True)
def forget():
    paths._ESTIMATES.clear()


def path(key: str, rows: int | None, wide: bool = False) -> Path:
    agg = None if wide else semagg.AggInput(key, "b", key, ("Regione",), {}, {})
    return Path(agg, rows, DataSource(bucket="b", key=key), {"sort_keys": ["Regione"], "indexes": {"minmax": [], "bloom": []}})


def chain(p: Path) -> dict:
    return {"bucket": "b", "input_key": p.source.key, "operations": []}


def two(small: int = 2 * SMALL_ROWS) -> tuple[Path, Path]:
    return path("a", small), path("wide", 100 * SMALL_ROWS, wide=True)


def test_an_engine_without_copies_takes_the_aggregate():
    assert aggregate_answers(object(), *two(), True, chain)
    assert aggregate_answers(Server(), *two(), True, chain)  # nor when none of the two has one


def test_a_small_aggregate_on_the_server_is_taken_without_asking():
    server = Server({"a", "wide"}, {"wide": 1})
    assert aggregate_answers(server, *two(SMALL_ROWS), True, chain) and server.asked == []


def test_a_question_that_filters_nothing_takes_the_aggregate_without_asking():
    server = Server({"a", "wide"}, {"wide": 1})
    assert aggregate_answers(server, *two(), False, chain) and server.asked == []


def test_a_selective_filter_goes_where_the_fewest_rows_are_read():
    server = Server({"a", "wide"}, {"a": 2 * SMALL_ROWS, "wide": 57_000})
    agg, wide = two()
    assert not aggregate_answers(server, agg, wide, True, chain)
    assert wide.to_json(True) == {"aggregate": None, "rows": 100 * SMALL_ROWS, "on_server": True, "weight": 57_000, "chosen": True}
    # asked once: the copies do not change
    assert not aggregate_answers(server, *two(), True, chain) and server.asked == ["wide", "a"]


def test_the_aggregate_is_not_asked_about_when_the_wide_table_reads_more_than_the_whole_of_it():
    server = Server({"a", "wide"}, {"a": 5, "wide": 3 * SMALL_ROWS})
    assert aggregate_answers(server, *two(), True, chain) and server.asked == ["wide"]


def test_an_estimate_that_fails_counts_every_row():
    server = Server({"a", "wide"}, {"a": None, "wide": RuntimeError("no")})
    assert aggregate_answers(server, *two(), True, chain)


def test_a_server_that_could_not_say_is_not_asked_again_at_once(monkeypatch):
    server = Server({"a", "wide"}, {"a": 5, "wide": RuntimeError("busy")})
    for _ in range(3):
        assert aggregate_answers(server, *two(), True, chain)
    assert server.asked == ["wide"]
    late = paths.time.monotonic() + paths._FAILED_SECONDS + 1
    monkeypatch.setattr(paths.time, "monotonic", lambda: late)
    assert aggregate_answers(server, *two(), True, chain) and server.asked == ["wide", "wide"]


def test_a_file_is_weighed_against_a_copy():
    # the aggregate lost its copy: a file against a wide table read in part
    server = Server({"wide"}, {"wide": 10_000})
    agg, wide = path("a", 50_000), path("wide", 5_000_000, wide=True)
    assert not aggregate_answers(server, agg, wide, True, chain)
    assert agg.weight == 50_000 * FILE_FACTOR + FILE_FIXED
    # with nothing to filter the wide table is read whole
    assert aggregate_answers(server, path("a", 50_000), path("wide", 5_000_000, wide=True), False, chain)


def test_rows_nobody_said_are_the_last_choice():
    assert not aggregate_answers(Server({"wide"}), path("a", None), path("wide", 1000, wide=True), True, chain)


def test_an_interruption_is_not_swallowed(monkeypatch):
    import app.engine.query_tag as query_tag

    monkeypatch.setattr(query_tag, "was_interrupted", lambda e: True)
    with pytest.raises(RuntimeError):
        aggregate_answers(Server({"a", "wide"}, {"wide": RuntimeError("stopped")}), *two(), True, chain)
