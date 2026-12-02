"""Offline checks for P05 probe construction and counter interpretation."""
import copy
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


if __name__ == "__main__":
    unittest.main()
