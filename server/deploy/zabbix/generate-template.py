#!/usr/bin/env python3
"""Generate the Zabbix 5.4 JSON export, with stable UUIDs and one HTTP poll."""
import hashlib
import json
from pathlib import Path
import sys
import uuid

HERE = Path(__file__).resolve().parent
TEMPLATE = "LuchClock by HTTP"
GROUP = "Templates/LuchClock"
MASTER = "luchclock.snapshot"
API_OK = "luchclock.api_ok"

def uid(name):
    return uuid.UUID(bytes=hashlib.sha256(("luchclock:zabbix:" + name).encode()).digest()[:16], version=4).hex

def item(key, name, **settings):
    return {"uuid": uid("item:" + key), "name": name, "key": key, **settings}

def dependent(key, name, path, value_type="UNSIGNED", units="", optional=False):
    # The normalized snapshot always has the path. Only real optional numbers
    # are discarded when absent; -1/unknown are explicit for status items.
    steps = [{"type": "JSONPATH", "parameters": [path]}]
    if optional:
        # Zabbix 5.4.0 rejects a custom error_handler on JavaScript.
        # Extract from the normalized object directly: native JS null discards
        # the observation without falsely reporting zero or an unsupported item.
        # Paths are generated above/below, not received from an external source.
        script = ("var observation = JSON.parse(value)." + path[2:] + ";\n"
                  "return typeof observation === 'number' && isFinite(observation) ? observation : null;")
        steps = [{"type": "JAVASCRIPT", "parameters": [script]}]
    return item(key, name, type="DEPENDENT", value_type=value_type, delay="0",
                history="7d", trends="0" if value_type == "CHAR" else "30d",
                **({"units": units} if units else {}),
                master_item={"key": MASTER}, preprocessing=steps)

def trigger(key, name, expression, priority):
    return {"uuid": uid("trigger:" + key), "name": name, "expression": expression,
            "priority": priority}

def ref(key):
    return "/" + TEMPLATE + "/" + key

def last(key):
    return "last(" + ref(key) + ")"

recent = "nodata(" + ref(API_OK) + ",2m)=0"
esp_enabled = "{$LUCHCLOCK.ESP.ALERTS}=1"

items = [
    item(MASTER, "LuchClock: telemetry snapshot", type="HTTP_AGENT",
         value_type="TEXT", url="http://{HOST.CONN}:{$LUCHCLOCK.HTTP.PORT}/api/v1/devices",
         delay="{$LUCHCLOCK.INTERVAL}", timeout="3s", history="0", trends="0",
         status_codes="200", follow_redirects="NO",
         preprocessing=[{"type": "JAVASCRIPT", "parameters": [(HERE / "normalize.js").read_text()]}]),
    dependent(API_OK, "LuchClock: valid API reply", "$.api_ok"),
    dependent("luchclock.journal_degraded", "LuchClock: journal degraded", "$.journal_degraded"),
    dependent("luchclock.journal_dropped", "LuchClock: dropped journal events since process start", "$.journal_dropped"),
    dependent("luchclock.online_count", "LuchClock: controllers online", "$.online_count"),
    dependent("luchclock.ntp_state", "LuchClock: server NTP state", "$.ntp_state", "CHAR"),
]
triggers = [
    trigger("api", "LuchClock: no valid API response for 2 minutes",
            "nodata(" + ref(API_OK) + ",2m)=1", "HIGH"),
    trigger("journal", "LuchClock: journal write degraded",
            last("luchclock.journal_degraded") + "=1 and " + recent, "HIGH"),
    trigger("dropped", "LuchClock: journal events dropped since process start",
            last("luchclock.journal_dropped") + ">0 and " + recent, "WARNING"),
]
# Fixed four controllers, no network discovery. Signed statuses use -1 for
# unknown; CHAR statuses use unknown; no numeric defaults for RAM/RSSI/error.
metrics = [
    ("online", "Online", "UNSIGNED", "", False),
    ("source", "Source", "CHAR", "", False),
    ("firmware", "Firmware version", "CHAR", "", False),
    ("sensor_ok", "Encoder valid (-1 unknown)", "FLOAT", "", False),
    ("motor_active", "Motor active (-1 unknown)", "FLOAT", "", False),
    ("i2c_ok", "I2C OK (-1 unknown)", "FLOAT", "", False),
    ("magnet", "Magnet", "CHAR", "", False),
    ("motion", "Motion", "CHAR", "", False),
    ("time_sync", "Time synchronization", "CHAR", "", False),
    ("active_faults", "Active faults (-1 unknown)", "FLOAT", "", False),
    ("error_seconds", "Reported clock error", "FLOAT", "s", True),
    ("rssi_dbm", "Wi-Fi RSSI", "FLOAT", "dBm", True),
    ("free_internal_heap_bytes", "Free internal heap", "UNSIGNED", "B", True),
    ("free_psram_bytes", "Free PSRAM", "UNSIGNED", "B", True),
]
for index in range(1, 5):
    device = f"clock-{index}"
    def key(metric):
        return f"luchclock.{metric}[{device}]"
    for metric, label, typ, units, optional in metrics:
        items.append(dependent(key(metric), f"{device}: {label}",
                               f'$.devices["{device}"].{metric}', typ, units, optional))
    online = ref(key("online"))
    triggers.append(trigger(device + ":offline", device + ": offline for 3 consecutive polls",
        f"max({online},#3)=0 and count({online},#3)>=3 and {recent} and {esp_enabled}", "HIGH"))
    triggers.append(trigger(device + ":fault", device + ": controller reports active faults",
        f"{last(key('active_faults'))}>0 and {last(key('online'))}=1 and {recent} and {esp_enabled}", "WARNING"))

export = {"zabbix_export": {
    "version": "5.4", "date": "2026-12-30T00:00:00Z",
    "groups": [{"uuid": uid("group:" + GROUP), "name": GROUP}],
    "templates": [{"uuid": uid("template:" + TEMPLATE), "template": TEMPLATE,
        "name": TEMPLATE, "description": "Read-only LuchClock monitoring. ESP alerts off until commissioning.",
        "groups": [{"name": GROUP}], "items": items,
        "macros": [
            {"macro": "{$LUCHCLOCK.HTTP.PORT}", "value": "80"},
            {"macro": "{$LUCHCLOCK.INTERVAL}", "value": "30s",
             "description": "Recommended 10-30s; API nodata trigger is fixed at 2m."},
            {"macro": "{$LUCHCLOCK.ESP.ALERTS}", "value": "0",
             "description": "Set to 1 after all four physical controllers are commissioned; leave 0 on simulator."}
        ]}],
    "triggers": triggers
}}
serialized = json.dumps(export, ensure_ascii=False, indent=2) + "\n"
target = HERE / "luchclock-5.4.json"
if "--check" in sys.argv:
    if target.read_text() != serialized:
        sys.exit("Generated template is out of date")
else:
    target.write_text(serialized)
