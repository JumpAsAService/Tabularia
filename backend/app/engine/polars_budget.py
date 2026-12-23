"""How much memory a process's Polars holds before it writes to disk, and how much disk.

From Polars 2 a sort, a join or an aggregation that does not fit in memory spills to disk
by itself. Left alone it starts at 80% of the CONTAINER's memory and may write 64 GB: every
Celery child counts on the whole of both, as DuckDB's connections did, so two heavy
previews at once are killed by the kernel before either spills, and a pod writes past the
size of its /tmp and is evicted. Each process gets a share like its DuckDB's instead (see
duckdb_budget), and spills in its own temporary directory (core/tempdirs.py), which the
process Celery starts in its place removes when it was killed.

Polars takes these numbers from the environment, once, when it is imported: they are set
here and read again. It costs a tenth of a millisecond, so it is done at every session, as
for DuckDB: the pool's size may have changed from the panel.
"""
from __future__ import annotations

import logging
import os
import shutil
import tempfile

import polars as pl

from app.engine import duckdb_budget
from app.engine.exceptions import EngineError

logger = logging.getLogger(__name__)

# what Polars counts leaves out its buffers for reading and writing and what the allocator has
# not given back: in 1 GiB (one process) an aggregation of 6 million groups told to hold the
# whole share peaked between 870 and 1,015 MB, told to hold three quarters of it at 825, a
# second slower
HELD_SHARE = 0.75
# without a size for /tmp: the share of its free space all the processes together may take
# (DuckDB's own cap on its spill, for each connection)
FREE_SHARE = 0.9
MIN_SPILL_MIB = 64


def _spill_mib(folder: str) -> int:
    said = duckdb_budget.spill_mib()
    if said:
        return said
    free = shutil.disk_usage(folder).free
    return max(MIN_SPILL_MIB, int(free * FREE_SHARE / duckdb_budget.processes()) // 2**20)


def apply() -> None:
    """Gives this process's Polars its share of the memory and of the disk. It never fails:
    with Polars' own numbers a query still runs."""
    try:
        folder = tempfile.gettempdir()
        memory_mib, _ = duckdb_budget.budget()
        wanted = {
            "POLARS_OOC_SPILL_DIR": os.path.join(folder, "polars"),
            "POLARS_OOC_MEMORY_BUDGET_MB": str(int(memory_mib * HELD_SHARE)),
            "POLARS_OOC_DISK_BUDGET_MB": str(_spill_mib(folder)),
        }
        if all(os.environ.get(name) == value for name, value in wanted.items()):
            return
        os.makedirs(wanted["POLARS_OOC_SPILL_DIR"], exist_ok=True)
        os.environ.update(wanted)
        pl.Config.reload_env_vars()
    except Exception:  # noqa: BLE001
        logger.warning("Polars: its share of memory and disk was not set", exc_info=True)


def refuse_full_disk(e: BaseException) -> None:
    """Raises what to do about it when `e` says the query wrote to disk all it was given:
    trying again in memory, as for an operation the streaming engine lacks, only asks more."""
    if "out-of-core disk budget" in str(e):
        raise EngineError(
            "This operation needs more disk space than this process may use for its temporary files. "
            "Reduce the rows or the columns before it, or give the workers a larger /tmp."
        ) from e
