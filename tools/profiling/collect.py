#!/usr/bin/env python3
"""Pull optional ESP diagnostics; save local JSONL, CSV and offline HTML."""
import argparse
import csv
import datetime as dt
import html
from http.client import HTTPException
import json
from pathlib import Path
import re
import time
from urllib.request import urlopen
from urllib.parse import urlsplit

ROOT = Path(__file__).resolve().parents[2] / "profiling-results"


def read_snapshot(url, timeout):
    with urlopen(url, timeout=timeout) as response:
        data = json.load(response)
    if not isinstance(data, dict) or data.get("schema") != 1 or not isinstance(data.get("metrics"), dict):
        raise ValueError("Unsupported profiling schema")
    return data


def is_new_boot(previous, current):
    """Detect an observed counter reset, including across failed requests."""
    if not previous or not current:
        return False
    if current["uptime_ms"] < previous["uptime_ms"]:
        return True
    a = previous["metrics"].get("loop")
    b = current["metrics"].get("loop")
    return bool(a and b and b["count"] < a["count"])


def boot_sessions(records):
    previous = None
    for record in records:
        data = record.get("data")
        if not data:
            continue
        if previous is None or is_new_boot(previous, data):
            yield record
        previous = data


def metric_delta(previous, current, name):
    """Mean of newly observed measurements; do not subtract across a reset."""
    if not previous or not current or is_new_boot(previous, current):
        return None
    a, b = previous["metrics"].get(name), current["metrics"].get(name)
    if not a or not b:
        return None
    count, total = b["count"] - a["count"], b["total_us"] - a["total_us"]
    return total / count if count > 0 and total >= 0 else None


def flatten(records):
    previous = None
    for record in records:
        data = record.get("data")
        row = {"elapsed_s": record["elapsed_s"], "request_ms": record["request_ms"],
               "error": record.get("error", "")}
        if data:
            for key in ("uptime_ms", "heap_free", "heap_min", "heap_max_block",
                        "heap_min_block", "heap_fragmentation", "heap_fragmentation_max"):
                row[key] = data.get(key)
            for key in ("reset_code", "reset_reason", "reset_info", "wifi_rssi_dbm"):
                if key in data:
                    row[key] = data[key]
            for name, stats in data["metrics"].items():
                row[name + "_count"] = stats["count"]
                row[name + "_max_us"] = stats["max_us"]
                row[name + "_mean_us"] = metric_delta(previous, data, name)
            previous = data
        else:
            previous = None
        yield row


def chart(rows, key, label, unit):
    points = [(r["elapsed_s"], r.get(key)) for r in rows]
    valid = [(x, y) for x, y in points if isinstance(y, (int, float))]
    title = html.escape(label)
    if not valid:
        return f"<section><h2>{title}</h2><p>No measurements.</p></section>"
    x_max = max(1, max(x for x, _ in points))
    observed_min = min(y for _, y in valid)
    observed_max = max(y for _, y in valid)
    y_min = min(0, observed_min)
    y_max = max(0, observed_max)
    if y_max == y_min:
        y_max = y_min + 1
    def xy(x, y):
        return 64 + 690*x/x_max, 178 - 145*(y-y_min)/(y_max-y_min)
    segments, segment = [], []
    for x, y in points:
        if not isinstance(y, (int, float)):
            if segment:
                segments.append(segment)
                segment = []
        else:
            segment.append(xy(x, y))
    if segment:
        segments.append(segment)
    paths = "".join(
        '<polyline fill="none" stroke="#286b9c" stroke-width="2" points="' +
        " ".join(f"{x:.2f},{y:.2f}" for x, y in seg) + '"/>' +
        (f'<circle cx="{seg[0][0]:.2f}" cy="{seg[0][1]:.2f}" r="3" fill="#286b9c"/>' if len(seg)==1 else "")
        for seg in segments)
    return (f'<section><h2>{title}</h2><svg viewBox="0 0 780 210" role="img" aria-label="{title}">'
            '<path d="M64 25V178H754" fill="none" stroke="#8b929b"/>'
            f'<text x="60" y="23" text-anchor="end">{y_max:.1f}</text>'
            f'<text x="60" y="178" text-anchor="end">{y_min:.1f}</text>'
            f'<text x="64" y="200">0 s</text><text x="754" y="200" text-anchor="end">{x_max:.1f} s</text>'
            f'{paths}</svg><p>Observed range: {observed_min:.2f} {html.escape(unit)} to {observed_max:.2f} {html.escape(unit)}</p></section>')


def report(folder, records, label, url):
    rows = list(flatten(records))
    keys = sorted({key for row in rows for key in row} - {"elapsed_s", "request_ms", "error"})
    with (folder / "samples.csv").open("w", newline="", encoding="utf-8") as file:
        writer = csv.DictWriter(file, fieldnames=["elapsed_s", "request_ms", "error"] + keys)
        writer.writeheader()
        writer.writerows(rows)
    good = [r for r in records if r.get("data")]
    last = good[-1]["data"] if good else {}
    summary = []
    for name, s in last.get("metrics", {}).items():
        avg = s["total_us"] / s["count"] if s["count"] else 0
        summary.append(f"<tr><td>{html.escape(name)}</td><td>{s['count']}</td><td>{avg:.2f}</td>"
                       f"<td>{s['max_us']}</td><td>{html.escape(str(s['buckets']))}</td></tr>")
    charts = "".join(chart(rows, *args) for args in [
        ("heap_free", "Free heap", "bytes"), ("heap_max_block", "Largest free block", "bytes"),
        ("heap_fragmentation", "Heap fragmentation", "%"), ("loop_mean_us", "Mean loop duration between samples", "us"),
        ("loop_max_us", "Loop maximum since boot", "us"), ("motor_gap_max_us", "Motor check maximum gap since boot", "us"),
        ("encoder_poll_gap_max_us", "Encoder poll maximum gap since boot", "us"),
        ("http_max_us", "HTTP maximum since boot (includes idle calls)", "us"),
        ("http_status_mean_us", "Status handler mean between samples", "us"),
        ("request_ms", "Collector HTTP round trip (including errors)", "ms")])
    # Optional metrics are additive; old schema-1 snapshots remain readable.
    for name, metric_label in [
        ("http_status_snapshot", "Status snapshot"),
        ("http_status_json", "Status JSON construction"),
        ("http_status_send", "Status response send"),
        ("http_profile_json", "Profiling JSON construction"),
        ("http_profile_send", "Profiling response send"),
        ("system_yield", "System yield"),
        ("heap_sample", "Heap sampling"),
        ("time_event", "NTP event logging"),
    ]:
        if name in last.get("metrics", {}):
            charts += chart(rows, name + "_max_us", metric_label + " maximum since boot", "us")
            charts += chart(rows, name + "_mean_us", metric_label + " mean between samples", "us")
    if any("wifi_rssi_dbm" in row for row in rows):
        charts += chart(rows, "wifi_rssi_dbm", "Wi-Fi RSSI", "dBm")
    boots = list(boot_sessions(records))
    boot_rows = []
    for record in boots:
        data = record["data"]
        values = [record["elapsed_s"], data["uptime_ms"], data.get("reset_code", "unknown"),
                  data.get("reset_reason", "unknown"), data.get("reset_info", "unknown")]
        boot_rows.append("<tr>" + "".join("<td>" + html.escape(str(v)) + "</td>" for v in values) + "</tr>")
    boot_summary = (f"<section><h2>Observed boot sessions: {len(boots)}</h2>"
                    "<p>First row is the initial observed boot, not a reset during the test. "
                    "Later rows indicate a detected uptime or loop counter reset; elapsed time is the first successful sample, not the exact reset time. "
                    "Unobserved resets and timer wrap may limit detection.</p>"
                    "<table><thead><tr><th>Elapsed (s)</th><th>Uptime (ms)</th><th>Reset code</th>"
                    "<th>Reset reason</th><th>Reset info</th></tr></thead><tbody>"
                    + "".join(boot_rows) + "</tbody></table></section>")
    page = f"""<!doctype html><html lang="en"><meta charset="utf-8"><title>LuchClock profiling</title>
<style>body{{font:15px system-ui,sans-serif;max-width:1000px;margin:32px auto;padding:0 16px;color:#17212b;background:#f7f8fa}}
section{{background:white;border:1px solid #d9dfe5;padding:16px;margin:16px 0}}h2{{font-size:18px}}
svg{{width:100%;height:auto}}svg text{{font-size:11px;fill:#49535e}}table{{width:100%;border-collapse:collapse;font-size:13px}}
td,th{{text-align:left;padding:7px;border-bottom:1px solid #ddd}}code{{overflow-wrap:anywhere}}</style>
<h1>LuchClock — {html.escape(label)}</h1><p>Endpoint: <code>{html.escape(url)}</code> · Firmware: {html.escape(str(last.get('version','unknown')))}</p>
<p>{len(good)} successful samples / {len(records)} attempts. No interpolation across missing samples.
Maxima and final table are cumulative since boot, not per-session peaks. Heap sampled approximately once per second.
Profiling itself adds overhead. A reboot or timer wrap breaks the cumulative series; compare separate boot sessions.</p>
{boot_summary}{charts}<section><h2>Final successful snapshot (microseconds)</h2>
<p>Histogram upper bounds: {html.escape(str(last.get('bounds_us',[])))}; final bucket is overflow.</p>
<table><thead><tr><th>Metric</th><th>Count</th><th>Mean</th><th>Max</th><th>Histogram counts</th></tr></thead>
<tbody>{''.join(summary)}</tbody></table></section></html>"""
    (folder / "report.html").write_text(page, encoding="utf-8")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("host", help="ESP address or http://address")
    parser.add_argument("--duration", type=float, default=300, help="seconds")
    parser.add_argument("--interval", type=float, default=5, help="seconds between starts")
    parser.add_argument("--timeout", type=float, default=3, help="HTTP timeout seconds")
    parser.add_argument("--label", default="baseline")
    args = parser.parse_args()
    if not all(0 < x < float("inf") for x in (args.duration, args.interval, args.timeout)):
        parser.error("duration, interval and timeout must be finite and positive")
    if args.interval < 1:
        parser.error("interval must be at least one second")
    base = args.host if "://" in args.host else "http://" + args.host
    parsed = urlsplit(base)
    if parsed.scheme != "http" or not parsed.hostname or parsed.path not in ("", "/") or parsed.query or parsed.fragment or parsed.username:
        parser.error("use an HTTP ESP host, without credentials or path")
    url = base.rstrip("/") + "/api/profiling"
    label = re.sub(r"[^a-zA-Z0-9_-]+", "-", args.label).strip("-") or "session"
    folder = ROOT / (dt.datetime.now().strftime("%Y%m%d-%H%M%S-%f") + "-" + label)
    folder.mkdir(parents=True)
    records = []
    start = time.monotonic()
    try:
        with (folder / "samples.jsonl").open("w", encoding="utf-8") as raw:
            while time.monotonic() - start < args.duration:
                sent = time.monotonic()
                record = {"elapsed_s": round(sent-start, 3), "utc": dt.datetime.now(dt.timezone.utc).isoformat()}
                try:
                    record["data"] = read_snapshot(url, args.timeout)
                except (OSError, HTTPException, ValueError, TypeError) as exc:
                    record["error"] = f"{type(exc).__name__}: {exc}"
                record["request_ms"] = round((time.monotonic()-sent)*1000, 2)
                records.append(record)
                raw.write(json.dumps(record, ensure_ascii=False)+"\n")
                raw.flush()
                print(f"{record['elapsed_s']:.1f}s: {record.get('error', 'OK')} ({record['request_ms']} ms)", flush=True)
                time.sleep(max(0, min(args.interval-(time.monotonic()-sent), args.duration-(time.monotonic()-start))))
    except KeyboardInterrupt:
        pass
    finally:
        report(folder, records, args.label, url)
        print("Report:", folder / "report.html")
    return 0 if any(r.get("data") for r in records) else 1


if __name__ == "__main__":
    raise SystemExit(main())
