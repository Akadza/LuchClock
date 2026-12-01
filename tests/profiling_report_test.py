import importlib.util
import tempfile
from pathlib import Path

spec = importlib.util.spec_from_file_location("collector", Path(__file__).resolve().parents[1] / "tools/profiling/collect.py")
collector = importlib.util.module_from_spec(spec)
spec.loader.exec_module(collector)

def sample(uptime, count, total):
    return {"schema": 1, "version": "test", "uptime_ms": uptime, "heap_free": 12345,
            "metrics": {"loop": {"count": count, "total_us": total, "max_us": 100, "buckets": [count,0,0,0,0,0,0,0]}}}

a, b, c = sample(100, 2, 20), sample(200, 4, 60), sample(10, 1, 10)
assert collector.metric_delta(a, b, "loop") == 20
assert collector.metric_delta(b, c, "loop") is None
assert collector.metric_delta(a, a, "loop") is None
records = [{"elapsed_s": 0, "request_ms": 10, "data": a},
           {"elapsed_s": 1, "request_ms": 11, "data": b},
           {"elapsed_s": 2, "request_ms": 12, "error": "timeout"},
           {"elapsed_s": 3, "request_ms": 13, "data": c}]
assert list(collector.flatten(records))[-1]["loop_mean_us"] is None
with tempfile.TemporaryDirectory() as folder:
    path = Path(folder)
    collector.report(path, records, "<test>", "http://example.invalid")
    assert "&lt;test&gt;" in (path / "report.html").read_text()
    assert "3 successful samples / 4 attempts" in (path / "report.html").read_text()
    assert "loop_mean_us" in (path / "samples.csv").read_text()
    collector.report(path, [], "empty", "http://example.invalid")
    assert "0 successful samples" in (path / "report.html").read_text()
print("Profiling report tests OK")

# Exercise the real collector loop and HTTPResponse.read(), not just report().
import io
import json
import http.client
from unittest.mock import patch

class FakeSocket:
    def __init__(self, payload):
        self.payload = payload

    def makefile(self, *args, **kwargs):
        return io.BytesIO(self.payload)

def response(body, declared_length=None):
    length = len(body) if declared_length is None else declared_length
    header = f"HTTP/1.1 200 OK\r\nContent-Length: {length}\r\nConnection: close\r\n\r\n".encode("ascii")
    result = http.client.HTTPResponse(FakeSocket(header + body))
    result.begin()
    return result

with tempfile.TemporaryDirectory() as folder:
    clock = [0.0]
    def sleep(seconds):
        clock[0] += seconds

    replies = [
        response(json.dumps(a).encode()),
        response(b"x" * 955, 2000),
        TimeoutError("timed out"),
        response(b'{"schema":'),
        response(b'[]'),
        response(json.dumps(b).encode()),
    ]
    with patch.object(collector, "ROOT", Path(folder)), \
         patch.object(collector, "urlopen", side_effect=replies) as fetch, \
         patch.object(collector.time, "monotonic", side_effect=lambda: clock[0]), \
         patch.object(collector.time, "sleep", side_effect=sleep), \
         patch("sys.argv", ["collect.py", "127.0.0.1", "--duration", "6", "--interval", "1"]):
        assert collector.main() == 0
    assert fetch.call_count == 6
    session, = Path(folder).iterdir()
    saved = [json.loads(line) for line in (session / "samples.jsonl").read_text(encoding="utf-8").splitlines()]
    assert len(saved) == 6
    assert saved[0]["data"] == a and saved[-1]["data"] == b
    assert "IncompleteRead" in saved[1]["error"]
    assert "955 bytes read, 1045 more expected" in saved[1]["error"]
    assert "TimeoutError" in saved[2]["error"]
    assert "JSONDecodeError" in saved[3]["error"]
    assert "ValueError" in saved[4]["error"]
    assert all("data" not in row for row in saved[1:5])
    assert [row["elapsed_s"] for row in saved] == list(range(6))
    assert "2 successful samples / 6 attempts" in (session / "report.html").read_text(encoding="utf-8")
    assert len((session / "samples.csv").read_text(encoding="utf-8").splitlines()) == 7
print("Profiling interrupted HTTP response recovery OK")

# Optional detailed metrics appear in reports without breaking old snapshots.
with tempfile.TemporaryDirectory() as folder:
    detailed=sample(200,4,60)
    detailed["metrics"]["http_status_send"]={"count":1,"total_us":1000,"max_us":1000,"buckets":[0,1,0,0,0,0,0,0]}
    collector.report(Path(folder),[{"elapsed_s":0,"request_ms":1,"data":detailed}],"details","http://example.invalid")
    assert "Status response send maximum since boot" in (Path(folder)/"report.html").read_text(encoding="utf-8")
    assert "http_status_send_max_us" in (Path(folder)/"samples.csv").read_text(encoding="utf-8")

# A reboot after failed requests must retain both boot diagnoses, not just the final one.
first = dict(sample(60000, 200, 2000), reset_code=6, reset_reason="External System",
             reset_info="External System", wifi_rssi_dbm=-55)
second = dict(sample(1000, 3, 30), reset_code=2, reset_reason="Exception",
              reset_info='Fatal exception: <2> "detail"\nnext', wifi_rssi_dbm=-73)
boot_records = [{"elapsed_s": 0, "request_ms": 10, "data": first},
                {"elapsed_s": 5, "request_ms": 3000, "error": "timeout"},
                {"elapsed_s": 10, "request_ms": 10, "data": second},
                {"elapsed_s": 15, "request_ms": 10, "data": dict(second, uptime_ms=6000, wifi_rssi_dbm=None)}]
with tempfile.TemporaryDirectory() as folder:
    path = Path(folder)
    collector.report(path, boot_records, "reboot", "http://example.invalid")
    page = (path / "report.html").read_text(encoding="utf-8")
    assert "Observed boot sessions: 2" in page
    assert "External System" in page and "Exception" in page
    assert "Fatal exception: &lt;2&gt; &quot;detail&quot;" in page
    assert "Wi-Fi RSSI" in page and "-73.00 dBm" in page
    with (path / "samples.csv").open(encoding="utf-8", newline="") as file:
        import csv
        rows = list(csv.DictReader(file))
    assert rows[0]["reset_code"] == "6" and rows[2]["reset_code"] == "2"
    assert rows[2]["reset_info"] == second["reset_info"]
    assert rows[2]["wifi_rssi_dbm"] == "-73" and rows[3]["wifi_rssi_dbm"] == ""
# A reset can also be visible in the loop counter even if uptime has caught up.
assert collector.metric_delta(first, dict(second, uptime_ms=70000), "loop") is None
