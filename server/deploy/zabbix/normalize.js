// Zabbix 5.4 preprocessing (ES5 / Duktape). Input: GET /api/v1/devices.
// Consume the existing public, read-only snapshot; never derive logical time.
function flag(v) {
    return v === true ? 1 : v === false ? 0 : -1;
}
function integer(v, lo, hi) {
    return typeof v === 'number' && isFinite(v) && Math.floor(v) === v &&
        v >= lo && v <= hi ? v : null;
}
function category(v, allowed) {
    return allowed.indexOf(v) >= 0 ? v : 'unknown';
}
function label(v) {
    return typeof v === 'string' && v.length ? v : 'unknown';
}
var payload = JSON.parse(value);
if (!payload || !Array.isArray(payload.devices) || payload.devices.length !== 4 ||
    typeof payload.journal_degraded !== 'boolean' ||
    integer(payload.journal_dropped, 0, 9007199254740991) === null) {
    throw 'Invalid LuchClock snapshot';
}
var output = {
    api_ok: 1,
    journal_degraded: flag(payload.journal_degraded),
    journal_dropped: payload.journal_dropped,
    online_count: 0,
    ntp_state: category((payload.server_ntp || {}).state, ['synced', 'holdover', 'unsynced', 'disabled']),
    devices: {}
};
for (var i = 0; i < payload.devices.length; i++) {
    var d = payload.devices[i];
    if (!d || typeof d.id !== 'string' || !/^clock-[1-4]$/.test(d.id) ||
        Object.prototype.hasOwnProperty.call(output.devices, d.id) ||
        typeof d.online !== 'boolean') {
        throw 'Invalid or duplicate controller';
    }
    // Offline snapshots can retain the previous packet. Do not report it as live.
    var status = d.online && d.diagnostics ? d.diagnostics : {};
    var detail = status.detail || {};
    var packet = d.online ? (d.diagnostics || d.telemetry || {}) : {};
    var faults = Array.isArray(detail.active_faults) ? detail.active_faults.length : -1;
    if (faults > 8) faults = -1;
    output.online_count += d.online ? 1 : 0;
    output.devices[d.id] = {
        online: flag(d.online),
        source: label(packet.source),
        firmware: label(packet.firmware_version),
        sensor_ok: flag(status.sensor_ok),
        motor_active: flag(status.motor_active),
        i2c_ok: flag(detail.i2c_ok),
        magnet: category(detail.magnet, ['ok', 'missing', 'weak', 'strong']),
        motion: category(detail.motion, ['idle', 'moving', 'stalled']),
        time_sync: category(detail.time_sync, ['synced', 'holdover', 'unsynced']),
        active_faults: faults,
        error_seconds: integer(detail.error_seconds, -21600, 21600),
        rssi_dbm: integer(detail.rssi_dbm, -127, 0),
        free_internal_heap_bytes: integer(detail.free_internal_heap_bytes, 0, 4294967295),
        free_psram_bytes: integer(detail.free_psram_bytes, 0, 4294967295)
    };
}
return JSON.stringify(output);
