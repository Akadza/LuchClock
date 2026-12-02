#!/usr/bin/env python3
"""P05 read-only HTTP probes for a dedicated LuchClock test board."""
import argparse
import datetime as dt
import http.client
import ipaddress
import json
from pathlib import Path
import socket
import time

BOUNDS = [100, 1000, 5000, 10000, 25000, 100000, 500000]
METRICS = ("loop", "motor_gap", "encoder_poll_gap", "http",
           "http_root", "http_status", "http_status_send", "http_profile_send")
PHASES = (("idle", 4), ("slow_header", 2.5), ("slow_reader", 4))
SNAPSHOT_ATTEMPTS = 5
SNAPSHOT_RETRY_S = 2


def snapshot(ip):
    conn = http.client.HTTPConnection(ip, 80, timeout=5)
    try:
        conn.request("GET", "/api/profiling", headers={"Connection": "close"})
        response = conn.getresponse()
        if response.status != 200:
            raise ValueError(f"Profiling HTTP {response.status}")
        length = int(response.getheader("Content-Length", "0"))
        if not 0 < length <= 16384:
            raise ValueError("Unexpected profiling Content-Length")
        data = json.loads(response.read())
        if data["schema"] != 1 or data["bounds_us"] != BOUNDS:
            raise ValueError("Unsupported profiling schema or bounds")
        for name in METRICS:
            metric = data["metrics"][name]
            if len(metric["buckets"]) != len(BOUNDS) + 1:
                raise ValueError(f"Invalid buckets: {name}")
        return data
    finally:
        conn.close()


def differences(before, after):
    """Cumulative histogram differences, not per-phase maximum durations."""
    if (after["uptime_ms"] < before["uptime_ms"]
            or before["version"] != after["version"]):
        raise ValueError("Boot/version boundary; cannot compare counters")
    result = {}
    for name in METRICS:
        a, b = before["metrics"][name], after["metrics"][name]
        buckets = [y - x for x, y in zip(a["buckets"], b["buckets"])]
        count = b["count"] - a["count"]
        total = b["total_us"] - a["total_us"]
        if min(buckets) < 0 or count < 0 or total < 0 or sum(buckets) != count:
            raise ValueError(f"Counter discontinuity: {name}")
        result[name] = {
            "count": count, "total_us": total, "buckets": buckets,
            "over_100ms": sum(buckets[-2:]), "over_500ms": buckets[-1],
            "cumulative_max_us": b["max_us"],
        }
    return result


def probe(ip, phase, hold):
    if phase == "idle":
        time.sleep(hold)
        return 0
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as client:
        client.settimeout(3)
        if phase == "slow_reader":
            # Request a large page, then deliberately do not read.
            # The OS may still ACK/buffer data; backpressure is not guaranteed.
            client.setsockopt(socket.SOL_SOCKET, socket.SO_RCVBUF, 1024)
            request = f"GET / HTTP/1.1\r\nHost: {ip}\r\nConnection: close\r\n\r\n"
        elif phase == "slow_header":
            # No final CRLF: a valid GET is never fully submitted.
            request = f"GET /api/status HTTP/1.1\r\nHost: {ip}\r\nX-Probe: "
        else:
            raise ValueError(f"Unknown phase: {phase}")
        client.connect((ip, 80))
        payload = request.encode("ascii")
        client.sendall(payload)
        time.sleep(hold)
        return len(payload)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("ip", type=ipaddress.IPv4Address,
                        help="IPv4 address of the dedicated test ESP")
    parser.add_argument("--repeat", type=int, choices=range(1, 11), default=3)
    args = parser.parse_args()
    ip = str(args.ip)
    stamp = dt.datetime.now().strftime("%Y%m%d-%H%M%S-%f")
    directory = Path(__file__).resolve().parents[2] / "profiling-results" / (
        f"{stamp}-P05-{ip}")
    directory.mkdir(parents=True, exist_ok=False)
    print(f"Output: {directory}", flush=True)
    start = time.monotonic()
    with (directory / "http-probe.jsonl").open("w", encoding="utf-8") as out:
        def record(kind, **fields):
            entry = {"kind": kind, "ip": ip,
                     "utc": dt.datetime.now(dt.timezone.utc).isoformat(),
                     "elapsed_s": round(time.monotonic() - start, 3), **fields}
            out.write(json.dumps(entry, ensure_ascii=False) + "\n")
            out.flush()

        failed = False

        def sample(phase, number, edge):
            nonlocal failed
            for attempt in range(1, SNAPSHOT_ATTEMPTS + 1):
                fields = dict(phase=phase, repeat=number, edge=edge, attempt=attempt)
                record("snapshot_start", **fields)
                t = time.monotonic()
                try:
                    data = snapshot(ip)
                except (OSError, http.client.HTTPException) as exc:
                    failed = True
                    record("snapshot_error", **fields, error=repr(exc),
                           request_ms=round((time.monotonic() - t) * 1000, 3))
                    print(f"{number}/{args.repeat} {phase} {edge}: "
                          f"snapshot {attempt}/{SNAPSHOT_ATTEMPTS} failed: {exc!r}",
                          flush=True)
                    if attempt == SNAPSHOT_ATTEMPTS:
                        raise
                    time.sleep(SNAPSHOT_RETRY_S)
                    continue
                record("snapshot", **fields,
                       request_ms=round((time.monotonic() - t) * 1000, 3), data=data)
                return data

        record("session", repeat=args.repeat, phases=PHASES,
               snapshot_attempts=SNAPSHOT_ATTEMPTS, snapshot_retry_s=SNAPSHOT_RETRY_S)
        try:
            for number in range(1, args.repeat + 1):
                for phase, hold in PHASES:
                    before = sample(phase, number, "before")
                    record("probe_start", phase=phase, repeat=number, hold_s=hold)
                    try:
                        sent = probe(ip, phase, hold)
                        record("probe_end", phase=phase, repeat=number, sent_bytes=sent)
                    except OSError as exc:
                        failed = True
                        record("probe_error", phase=phase, repeat=number,
                               error=repr(exc))
                    time.sleep(2)  # let the board return to the loop after close
                    after = sample(phase, number, "after")
                    delta = differences(before, after)
                    record("delta", phase=phase, repeat=number, metrics=delta)
                    gap = delta["motor_gap"]
                    print(f"{number}/{args.repeat} {phase}: motor_gap "
                          f">100ms={gap['over_100ms']} "
                          f">500ms={gap['over_500ms']}; "
                          f"HTTP >500ms={delta['http']['over_500ms']}", flush=True)
        except KeyboardInterrupt:
            record("interrupted")
            return 130
        except (OSError, http.client.HTTPException, ValueError, KeyError, TypeError) as exc:
            record("session_error", error=repr(exc))
            print(f"Stopped: {exc!r}", flush=True)
            return 1
        record("finished", errors=failed)
        return int(failed)


if __name__ == "__main__":
    raise SystemExit(main())
