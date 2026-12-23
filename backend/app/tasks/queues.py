"""The queues of the workers, and which kind of worker serves each.

  run          flows, imports, compactions: long and heavy
  documents    reports, dashboards, exports, e-mails with documents: a person waits for them,
               so they never stand behind a run of an hour
  maintenance  the periodic upkeep beat schedules: short, light, nobody waits
  preview      what the editor and the dashboards ask, answered while the person looks

One worker per kind (`-Q`): in Compose the services `worker`, `documents-worker`,
`maintenance-worker` and `preview-worker`, on Kubernetes the Deployments of the same names.
"""
from typing import Iterable

RUNS = "runs"
DOCUMENTS = "documents"
MAINTENANCE = "maintenance"
PREVIEW = "preview"
# Up to 1.5.4 all but the previews waited here. The run workers still listen to it, for the
# tasks an older engine sent before the upgrade. Kept for one release.
LEGACY = "celery"

QUEUE_OF = {"run": RUNS, "documents": DOCUMENTS, "maintenance": MAINTENANCE, "preview": PREVIEW}
# what counts as waiting for each queue
LISTENED = {RUNS: (RUNS, LEGACY), DOCUMENTS: (DOCUMENTS,), MAINTENANCE: (MAINTENANCE,), PREVIEW: (PREVIEW,)}


def kind_of(queues: Iterable[str]) -> str:
    """The kind of a worker serving one queue only; 'run' for any other (one worker on
    several queues, as in a small installation, is sized as a run worker)."""
    names = set(queues)
    for kind, queue in QUEUE_OF.items():
        if names == {queue}:
            return kind
    return "run"
