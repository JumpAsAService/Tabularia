"""Every task has the queue of its kind of work (tasks/queues.py): what a person waits for
never stands behind a run, and the upkeep has a small worker of its own."""
import importlib

from app.core import export_slots
from app.tasks.celery_app import celery_app
from app.tasks.queues import LEGACY, LISTENED, QUEUE_OF

for module in celery_app.conf.include:
    importlib.import_module(module)

EXPECTED = {
    "documents": {
        "jobs.export_task", "jobs.db_export_task", "jobs.pushmail_task", "report_jobs.render_report_task",
        "report_jobs.render_stat_report_task", "report_jobs.render_model_report_task", "report_jobs.render_dashboard_task",
    },
    "maintenance": {"jobs.evict_cache_task", "jobs.storage_stats_task", "jobs.evict_matview_task", "jobs.sweep_exports_task"},
    "preview": {
        "jobs.preview_task", "jobs.db_query_task", "report_jobs.report_choices_task", "semantic_jobs.semantic_task",
        "semantic_jobs.warm_cache_task", "contract_jobs.evaluate_contract_task", "contract_jobs.profile_dataset_task",
    },
    "runs": {
        "jobs.transform_data_task", "jobs.convert_to_parquet_task", "jobs.compact_task", "jobs.ingest_database_task",
        "jobs.ingest_sharepoint_task", "jobs.ingest_sftp_task", "jobs.ingest_gsheets_task", "jobs.ingest_s3_task",
        "jobs.ingest_api_task", "contract_jobs.check_before_publish_task",
    },
}
# these are always sent with their queue (`queue="preview"`): no route needed
SENT_TO_PREVIEW = {"jobs.count_task", "jobs.profile_task", "jobs.materialize_step_task", "report_jobs.report_count_task",
                   "report_jobs.dashboard_tiles_task"}


def queue(name: str) -> str:
    return celery_app.amqp.router.route({}, f"app.tasks.{name}")["queue"].name


def test_every_task_goes_to_the_queue_of_its_kind():
    assert {q: {n for n in names if queue(n) == q} for q, names in EXPECTED.items()} == EXPECTED


def test_a_new_task_is_placed_on_purpose():
    ours = {n.removeprefix("app.tasks.") for n in celery_app.tasks if n.startswith("app.tasks.")}
    assert ours == set().union(*EXPECTED.values()) | SENT_TO_PREVIEW


def test_what_takes_an_export_place_is_on_the_documents_queue():
    assert {queue(n.removeprefix("app.tasks.")) for n in export_slots.TASKS} == {"documents"}


def test_beat_schedules_only_upkeep_and_a_stale_sweep_expires():
    for entry in celery_app.conf.beat_schedule.values():
        assert queue(entry["task"].removeprefix("app.tasks.")) == "maintenance"
        assert entry["options"]["expires"] == entry["schedule"]


def test_the_run_workers_still_empty_the_queue_of_the_older_version():
    assert LEGACY in LISTENED["runs"] and set(LISTENED) == set(QUEUE_OF.values())
    assert LEGACY not in QUEUE_OF.values()  # nothing is sent there any more
