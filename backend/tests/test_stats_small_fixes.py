"""Small fixes of the tests of statistics: McNemar's correction at b = c, the curve of a perfect
correlation, the notes of the approximations outside their domain, the ties of N > 2e5 values
all equal, and Fisher's r × c table without lists of N entries."""
from __future__ import annotations

import math
import tracemalloc

import polars as pl
import pytest

from app.engine.exceptions import EngineError
from app.engine.stats import exact
from app.engine.stats.catalog import EXACT_NETWORK
from tests.conftest import upload_df
from tests.test_data_correctness import ENGINES, _engine


def run(name, storage, df, test, **params):
    src = upload_df(storage, df, f"datasets/stats_small_{test}.parquet")
    rows = _engine(name, storage).preview(src, [{"type": f"stat_{test}", "params": params}], limit=5000, use_cache=False).rows
    return rows


def number(rows, stat):
    [v] = [r["value"] for r in rows if r["section"] == "test" and r["stat"] == stat]
    return v


def notes(rows):
    return [r["text"] for r in sorted(rows, key=lambda r: r["ord"]) if r["stat"].startswith("note_")]


def test_fisher_rxc_equal_cells_of_a_huge_n_is_the_mode_and_costs_nothing():
    """2 × 3 of 1 M cells: the observed table is the most likely one, so every table counts: p = 1 at once."""
    p, nodes = exact.fisher_rxc([[1_000_000] * 3] * 2, EXACT_NETWORK)
    assert p == 1.0 and nodes == 0


@pytest.mark.parametrize("name", ENGINES)
def test_mcnemar_applies_the_correction_only_when_b_differs_from_c(name, storage):
    """R's mcnemar.test: b = c = 15 → statistic 0, p 1 (not 0.033, 0.855); the number `yates` says 0."""
    def pairs(b, c):
        x = ["y"] * 20 + ["n"] * 20 + ["y"] * b + ["n"] * c
        y = ["y"] * 20 + ["n"] * 20 + ["n"] * b + ["y"] * c
        return pl.DataFrame({"x": x, "y": y})

    rows = run(name, storage, pairs(15, 15), "mcnemar", x="x", y="y", method="asymptotic")
    assert number(rows, "statistic") == 0.0 and number(rows, "p_value") == 1.0 and number(rows, "yates") == 0.0
    rows = run(name, storage, pairs(15, 5), "mcnemar", x="x", y="y", method="asymptotic")
    # (|15 − 5| − 1)² / 20 = 4.05, p = 0.04417134 (chi-square(1) survival, as R)
    assert number(rows, "yates") == 1.0 and number(rows, "statistic") == pytest.approx(4.05)
    assert number(rows, "p_value") == pytest.approx(0.04417134, abs=1e-8)


@pytest.mark.parametrize("test", ["pearson", "spearman"])
@pytest.mark.parametrize("name", ENGINES)
def test_a_perfect_correlation_has_a_curve_and_a_note(name, storage, test):
    xs = [float(i) for i in range(1, 13)]
    rows = run(name, storage, pl.DataFrame({"x": xs, "y": [2.0 * v + 1.0 for v in xs]}), test, x="x", y="y", detail="report")
    curve = [r for r in rows if r["section"] == "curve" and r["stat"] == "density"]
    assert len(curve) == 201 and all(r["x0"] is not None and r["value"] is not None for r in curve)
    assert curve[0]["x0"] <= -4.0 < 4.0 <= curve[-1]["x0"]
    assert any(n.startswith("ρ = +1" if test == "spearman" else "r = +1") for n in notes(rows))
    assert number(rows, "p_value") == 0.0
    assert not any("p = 0" in n for n in notes(rows))  # the note does not say the p-value (it is 1 for `less`)


@pytest.mark.parametrize("name", ENGINES)
def test_a_perfect_positive_correlation_less_has_p_one_and_a_note_without_it(name, storage):
    xs = [float(i) for i in range(1, 13)]
    rows = run(name, storage, pl.DataFrame({"x": xs, "y": [2.0 * v + 1.0 for v in xs]}), "pearson", x="x", y="y",
               alternative="less", detail="report")
    assert number(rows, "p_value") == 1.0
    [note] = [n for n in notes(rows) if n.startswith("r = +1")]
    assert "p =" not in note


@pytest.mark.parametrize("name", ENGINES)
def test_a_nearly_perfect_correlation_keeps_a_visible_curve_and_the_note(name, storage):
    """Non-integer linear data: r = 1 − 2e-16, t ≈ 1e8: the curve stays on the critical values, not on t."""
    xs = [0.1 * i for i in range(1, 25)]
    rows = run(name, storage, pl.DataFrame({"x": xs, "y": [0.3 * v + 0.7 for v in xs]}), "pearson", x="x", y="y",
               detail="report")
    curve = [r for r in rows if r["section"] == "curve" and r["stat"] == "density"]
    assert curve[-1]["x0"] < 100.0
    assert max(r["value"] for r in curve) > 0.3
    assert any(n.startswith("r = +1") for n in notes(rows))


@pytest.mark.parametrize("name", ENGINES)
def test_notes_of_the_approximations_outside_their_domain(name, storage):
    xs = [float(i) for i in range(8)]
    ys = [3.0, 1.0, 4.0, 1.5, 5.0, 9.0, 2.0, 6.0]
    [note] = notes(run(name, storage, pl.DataFrame({"x": xs, "y": ys}), "spearman", x="x", y="y"))
    assert note.startswith("Only 8 pairs: the t approximation of ρ is poor below 10")
    xs = [float(i) for i in range(12)]
    ys = [3.0, 1.0, 4.0, 1.5, 5.0, 9.0, 2.0, 6.0, 5.5, 3.5, 8.0, 7.0]
    assert notes(run(name, storage, pl.DataFrame({"x": xs, "y": ys}), "spearman", x="x", y="y")) == []
    v = pl.DataFrame({"v": [1.0, 2.0, 2.5, 3.0, 3.5, 4.0, 9.0, 1.2, 2.2, 5.0]})
    [note] = notes(run(name, storage, v, "normality", value="v", method="jarque_bera"))
    assert note.startswith("Only 10 values: the chi-square(2) of Jarque–Bera") and "below 50" in note
    assert "from 20 values" in note  # D'Agostino's is refused below 20: the note says so
    v = pl.DataFrame({"v": [math.sin(i) * i for i in range(30)]})
    [note] = notes(run(name, storage, v, "normality", value="v", method="jarque_bera"))
    assert "(D'Agostino's method is better there)" in note and "from 20" not in note
    assert notes(run(name, storage, pl.DataFrame({"v": [math.sin(i) * i for i in range(60)]}), "normality", value="v",
                     method="jarque_bera")) == []


@pytest.mark.parametrize("test, extra", [("mann_whitney", {}), ("kruskal_wallis", {})])
@pytest.mark.parametrize("name", ENGINES)
def test_all_equal_values_of_a_large_n_are_refused(name, storage, test, extra):
    """N = 300 000 equal values: the ties' correction leaves ~1e-16, not 0, and the refusal «all equal» must still be given."""
    n = 300_000
    df = pl.DataFrame({"v": [5.0] * n, "g": ["a", "b"] * (n // 2)})
    src = upload_df(storage, df, f"datasets/stats_small_{test}.parquet")
    with pytest.raises(EngineError) as e:
        _engine(name, storage).preview(src, [{"type": f"stat_{test}", "params": {"value": "v", "group": "g", **extra}}],
                                       limit=100, use_cache=False)
    assert "are equal" in str(e.value)


def test_fisher_rxc_unbalanced_huge_n_is_computed():
    """N = 1 000 001, cells of a few: the network is short (the rows' totals are 999 995 and 6), so it is computed.
    Reference, independent of the network: every filling (b, c) of the small row (a = 6 − b − c), each table's
    probability Π R! Π C! / (N! Π x!) by lgamma, summed over those no more likely than the observed (R's 1e-7 slack)."""
    table = [[999990, 3, 2], [5, 1, 0]]
    rows, cols = [sum(r) for r in table], [sum(c) for c in zip(*table)]
    n = sum(rows)
    const = sum(math.lgamma(v + 1) for v in rows + cols) - math.lgamma(n + 1)

    def logp(small):
        a, b, c = small
        big = [cols[0] - a, cols[1] - b, cols[2] - c]
        return const - sum(math.lgamma(x + 1) for x in big + list(small))

    obs = logp((5, 1, 0))
    ref = sum(math.exp(logp((6 - b - c, b, c))) for b in range(5) for c in range(3)
              if 0 <= 6 - b - c and logp((6 - b - c, b, c)) <= obs + 1e-7)
    p, _ = exact.fisher_rxc(table, EXACT_NETWORK)
    assert p == pytest.approx(ref, rel=1e-9)
    assert 0.0 < p < 1.0


def test_fisher_rxc_refuses_a_balanced_huge_table_by_steps_without_lists_of_n():
    """3 × 3 of about 1 M cells (N = 9.0 M): refused by the steps of the network (1.8e13), with no memory that grows with N."""
    tracemalloc.start()
    with pytest.raises(exact.TooMuchWork):
        exact.fisher_rxc([[1_000_000, 1_100_000, 900_000], [1_000_000, 900_000, 1_100_000], [1_000_000] * 3], EXACT_NETWORK)
    peak = tracemalloc.get_traced_memory()[1]
    tracemalloc.stop()
    assert peak < 1_000_000


def test_count_vectors_agrees_with_going_through_them():
    for total, caps in [(7, (3, 4, 5)), (0, (2, 2)), (5, (9,)), (6, (1,) * 8), (9, (3, 2, 2, 5)), (12, (4, 4, 4))]:
        assert exact._count_vectors(total, caps) == sum(1 for _ in exact._column_vectors(total, caps))
    # many rows (the dynamic programme, on the smaller of total and what is left): symmetric
    caps = (3,) * 14
    assert exact._count_vectors(13, caps) == exact._count_vectors(42 - 13, caps) > 0
