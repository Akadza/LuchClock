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
