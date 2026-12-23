"""The sample flows are published as soon as they are made: what is not published does not run.

    python3 -m unittest infrastructure/sampledb/test_seed_flows.py

On a gateway written here, which refuses the schedule and the run of a flow never published, as the
real one does since 1.5.4 (gateway-go/internal/api/flows_publish.go). Standard library only.
"""
import os
import sys
import unittest
from unittest import mock

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import seed_tabularia as seed  # noqa: E402
from test_seed_experiments import datasources  # noqa: E402

FOLDER, TABLES = 2, 3


class Gateway:
    def __init__(self):
        self.flows, self.schedules, self.published, self.ran = {}, {}, [], []

    def must(self, method, path, body=None, **_):
        status, answer = self.call(method, path, body)
        assert status < 400, f"{method} {path}: {status} {answer}"
        return answer

    def call(self, method, path, body=None, **_):
        if (method, path) == ("GET", "/flows"):
            return 200, [dict(f) for f in self.flows.values()]
        if (method, path) == ("GET", "/datasources"):
            return 200, []
        if (method, path) == ("POST", f"/projects/{FOLDER}/flows"):
            i = len(self.flows) + 1
            self.flows[i] = {"id": i, "name": body["name"], "project_id": FOLDER, "published_version": None}
            return 201, dict(self.flows[i])
        _, kind, i, *what = path.split("/")
        if kind == "runs":
            return 200, {"status": "SUCCESS"}
        flow = self.flows[int(i)]
        if what == ["publish"]:
            flow["published_version"] = 1
            self.published.append(flow["name"])
            return 200, dict(flow)
        if flow["published_version"] is None:
            return 409, "This flow has never been published"
        if what == ["schedule"]:
            self.schedules[flow["name"]] = body["cron"]
        elif what == ["run-now"]:
            self.ran.append(flow["name"])
        else:
            raise AssertionError(f"the seed asked {method} {path}")
        return 200, {"run_id": "1"}


class Flows(unittest.TestCase):
    def seed(self, gateway):
        with mock.patch.object(seed, "gw", gateway), mock.patch.object(seed, "log"):
            made = seed.create_flows(FOLDER, "duckdb", datasources(), TABLES)
            return seed.run_once(made, TABLES)

    def test_every_flow_is_published_scheduled_and_run(self):
        gateway = Gateway()
        self.assertEqual(self.seed(gateway), [])
        self.assertEqual(len(gateway.flows), 11)
        self.assertEqual(gateway.published, [f["name"] for f in gateway.flows.values()])
        self.assertEqual(gateway.ran, gateway.published)
        self.assertEqual(len(gateway.schedules), 3)

    def test_again_it_publishes_only_what_was_left_unpublished(self):
        gateway = Gateway()
        self.seed(gateway)
        half = gateway.flows[1]
        half["published_version"], gateway.published, gateway.schedules = None, [], {}
        self.assertEqual(self.seed(gateway), [])
        self.assertEqual((len(gateway.flows), gateway.published, list(gateway.schedules)), (11, [half["name"]], [half["name"]]))


if __name__ == "__main__":
    unittest.main()
