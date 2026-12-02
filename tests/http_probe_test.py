"""Offline checks for P05 probe construction and counter interpretation."""
import copy
import json
import tempfile
from pathlib import Path
import sys
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "tools" / "profiling"))
import http_probe


def sample():
    return {"version": "1.21-dev", "uptime_ms": 1000, "metrics": {
        name: {"count": 10, "total_us": 1000, "max_us": 100,
               "buckets": [10, 0, 0, 0, 0, 0, 0, 0]}
        for name in http_probe.METRICS}}


class ProbeTest(unittest.TestCase):
    def test_histogram_delta(self):
        before = sample()
        after = copy.deepcopy(before)
        after["uptime_ms"] += 3000
        metric = after["metrics"]["motor_gap"]
        metric["count"] += 3
        metric["total_us"] += 1800000
        metric["buckets"][-2] += 1
        metric["buckets"][-1] += 2
        metric["max_us"] = 1000000
        delta = http_probe.differences(before, after)["motor_gap"]
        self.assertEqual((delta["over_100ms"], delta["over_500ms"]), (3, 2))

    def test_reset_or_decreasing_counter(self):
        before = sample()
        after = copy.deepcopy(before)
        after["uptime_ms"] = 0
        with self.assertRaises(ValueError):
            http_probe.differences(before, after)
        after = copy.deepcopy(before)
        after["metrics"]["http"]["count"] -= 1
        with self.assertRaises(ValueError):
            http_probe.differences(before, after)

    @patch("http_probe.time.sleep")
    @patch("http_probe.socket.socket")
    def test_read_only_requests(self, factory, sleep):
        client = factory.return_value.__enter__.return_value
        http_probe.probe("192.0.2.1", "slow_header", 2.5)
        request = client.sendall.call_args.args[0]
        self.assertTrue(request.startswith(b"GET /api/status "))
        self.assertFalse(request.endswith(b"\r\n\r\n"))
        sleep.assert_called_with(2.5)
        http_probe.probe("192.0.2.1", "slow_reader", 4)
        request = client.sendall.call_args.args[0]
        self.assertTrue(request.startswith(b"GET / "))
        self.assertTrue(request.endswith(b"\r\n\r\n"))
        client.recv.assert_not_called()
        sleep.assert_called_with(4)

    def test_recovers_snapshot_after_slow_header_timeout(self):
        with tempfile.TemporaryDirectory() as tmp:
            script = str(Path(tmp) / "tools/profiling/http_probe.py")
            with patch.object(http_probe, "__file__", script), \
                 patch.object(sys, "argv", ["http_probe.py", "192.0.2.1", "--repeat", "1"]), \
                 patch.object(http_probe.time, "sleep"), \
                 patch.object(http_probe, "probe", return_value=57) as probe, \
                 patch.object(http_probe, "snapshot", side_effect=[
                     sample(), sample(), sample(), TimeoutError("timed out"),
                     sample(), sample(), sample()]):
                result = http_probe.main()
            records = [json.loads(line) for line in
                       next(Path(tmp).glob("profiling-results/*/http-probe.jsonl")).read_text().splitlines()]
        self.assertEqual(result, 1)  # recovered failure is still a failure
        self.assertEqual(probe.call_count, 3)
        errors = [r for r in records if r["kind"] == "snapshot_error"]
        self.assertEqual(len(errors), 1)
        self.assertEqual((errors[0]["phase"], errors[0]["edge"]), ("slow_header", "after"))
        self.assertEqual(len([r for r in records if r["kind"] == "delta"]), 3)
        self.assertEqual(records[-1]["kind"], "finished")
        self.assertTrue(records[-1]["errors"])

    def test_stops_after_bounded_snapshot_failures(self):
        with tempfile.TemporaryDirectory() as tmp:
            script = str(Path(tmp) / "tools/profiling/http_probe.py")
            with patch.object(http_probe, "__file__", script), \
                 patch.object(sys, "argv", ["http_probe.py", "192.0.2.1", "--repeat", "1"]), \
                 patch.object(http_probe.time, "sleep"), \
                 patch.object(http_probe, "probe") as probe, \
                 patch.object(http_probe, "snapshot", side_effect=TimeoutError("timed out")) as snap:
                result = http_probe.main()
            records = [json.loads(line) for line in
                       next(Path(tmp).glob("profiling-results/*/http-probe.jsonl")).read_text().splitlines()]
        self.assertEqual(result, 1)
        self.assertEqual(snap.call_count, 5)
        probe.assert_not_called()
        self.assertEqual(len([r for r in records if r["kind"] == "snapshot_error"]), 5)
        self.assertEqual(records[-1]["kind"], "session_error")


if __name__ == "__main__":
    unittest.main()
