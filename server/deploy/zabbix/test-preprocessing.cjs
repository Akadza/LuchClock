const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const template = require('./luchclock-5.4.json').zabbix_export;
const items = template.templates[0].items;
const master = items.find(i => i.type === 'HTTP_AGENT');
const normalize = new Function('value', master.preprocessing[0].parameters[0]);
const parse = x => JSON.parse(normalize(JSON.stringify(x)));
const base = () => ({
    devices: Array.from({length: 4}, (_, i) => ({id: 'clock-' + (i + 1), online: false})),
    journal_degraded: false, journal_dropped: 0
});
assert.equal(template.version, '5.4');
assert.equal(items.filter(i => i.type === 'HTTP_AGENT').length, 1);
assert.equal(master.history, '0');
assert.equal(master.url, 'http://{HOST.CONN}:{$LUCHCLOCK.HTTP.PORT}/api/v1/devices');
assert.equal(master.preprocessing[0].parameters[0], fs.readFileSync(path.join(__dirname, 'normalize.js'), 'utf8'));
assert.equal(new Set(items.map(i => i.key)).size, items.length);
assert.equal(new Set([...items, ...template.triggers].map(i => i.uuid)).size,
    items.length + template.triggers.length);
assert.equal(template.templates[0].macros.find(m => m.macro === '{$LUCHCLOCK.ESP.ALERTS}').value, '0');
assert.equal(template.templates[0].macros.find(m => m.macro === '{$LUCHCLOCK.INTERVAL}').value, '30s');
assert.equal(template.triggers.filter(t => t.expression.includes('{$LUCHCLOCK.ESP.ALERTS}=1')).length, 8);

const cold = parse(base());
assert.equal(cold.api_ok, 1);
assert.equal(cold.online_count, 0);
assert.equal(cold.ntp_state, 'unknown');
for (const state of ['synced','holdover','unsynced','disabled','unknown','invalid']) {
    assert.equal(parse({...base(),server_ntp:{state}}).ntp_state,state==='invalid'?'unknown':state);
}
assert(items.some(i=>i.key==='luchclock.ntp_state' && i.type==='DEPENDENT' && i.value_type==='CHAR'));
assert(!template.triggers.some(t=>t.expression.includes('luchclock.ntp_state')),'NTP alerts must remain outside Zabbix until explicitly configured');
assert.equal(cold.journal_degraded, 0);
assert.equal(cold.devices['clock-1'].sensor_ok, -1);
assert.equal(cold.devices['clock-1'].active_faults, -1);
assert.equal(cold.devices['clock-1'].rssi_dbm, null);
assert.equal(cold.devices['clock-1'].magnet, 'unknown');

let s = base();
s.devices[1] = {
    id: 'clock-2', online: true, sensor_fault: true,
    diagnostics: {source: 'simulator', firmware_version: 'simulator/1',
        sensor_ok: false, motor_active: true,
        detail: {i2c_ok: false, magnet: 'missing', motion: 'stalled',
            time_sync: 'unsynced', active_faults: [{code: 'sensor', level: 'error'}],
            rssi_dbm: -61, free_internal_heap_bytes: 4096, free_psram_bytes: 0}}
};
s.devices[2] = {id: 'clock-3', online: true, diagnostics: {source: 'controller',
    sensor_ok: true, motor_active: false, detail: {i2c_ok: true, magnet: 'ok',
        motion: 'idle', time_sync: 'synced', error_seconds: -1, rssi_dbm: -1,
        active_faults: []}}};
s.devices[3] = {id: 'clock-4', online: true, telemetry: {source: 'simulator', raw_angle: 12}};
s.journal_degraded = true;
s.journal_dropped = 2;
const live = parse(s);
assert.equal(live.online_count, 3);
assert.equal(live.journal_degraded, 1);
assert.equal(live.journal_dropped, 2);
assert.deepEqual(live.devices['clock-2'], {
    online: 1, source: 'simulator', firmware: 'simulator/1', sensor_ok: 0, motor_active: 1,
    i2c_ok: 0, magnet: 'missing', motion: 'stalled', time_sync: 'unsynced',
    active_faults: 1, error_seconds: null, rssi_dbm: -61, free_internal_heap_bytes: 4096,
    free_psram_bytes: 0
});
assert.equal(live.devices['clock-3'].error_seconds, -1);
assert.equal(live.devices['clock-3'].rssi_dbm, -1);
assert.equal(live.devices['clock-3'].active_faults, 0);
assert.equal(live.devices['clock-4'].sensor_ok, -1);
assert.equal(live.devices['clock-4'].source, 'simulator');
s.devices[1].online = false;
assert.deepEqual(parse(s).devices['clock-2'], cold.devices['clock-2']);
s.devices[2].diagnostics.detail.active_faults = null;
assert.equal(parse(s).devices['clock-3'].active_faults, -1);
s.devices[2].diagnostics.detail.error_seconds = '12';
assert.equal(parse(s).devices['clock-3'].error_seconds, null);
s.devices[2].diagnostics.detail.error_seconds = 21601;
assert.equal(parse(s).devices['clock-3'].error_seconds, null);

for (const invalid of [null, {}, {...base(), devices: []}, {...base(), journal_dropped: -1},
    {...base(), journal_degraded: 'false'}, {...base(), devices: Array(4).fill(base().devices[0])},
    {...base(), devices: [{id: ['clock-1'], online: false}, ...base().devices.slice(1)]}]) {
    assert.throws(() => parse(invalid));
}
assert.throws(() => normalize('<html>error</html>'));

// Zabbix 5.4.0 rejects JavaScript custom error handlers. All optional
// numbers now use a single script returning native null for no observation.
for (const i of items) {
    for (const step of i.preprocessing) {
        assert(!Object.hasOwn(step, 'error_handler'), i.key + ': unexpected custom handler');
    }
}
const optionalMetrics = new Set(['error_seconds', 'rssi_dbm', 'free_internal_heap_bytes', 'free_psram_bytes']);
let optionalCount = 0;
for (const i of items.filter(i => i.type === 'DEPENDENT')) {
    assert.equal(i.master_item.key, master.key);
    assert.equal(i.preprocessing.length, 1);
    const step = i.preprocessing[0];
    const match = /^luchclock\.([a-z_]+)\[(clock-[1-4])\]$/.exec(i.key);
    const optional = match && optionalMetrics.has(match[1]);
    if (optional) {
        optionalCount++;
        assert.equal(step.type, 'JAVASCRIPT');
        const extract = new Function('value', step.parameters[0]);
        for (const snapshot of [live, cold]) {
            const expected = snapshot.devices[match[2]][match[1]];
            assert.equal(extract(JSON.stringify(snapshot)), expected, i.key);
        }
        // Zero and negative numbers have to remain distinct from unknown.
        for (const val of [0, -1, 123, null, '', '12', false, undefined]) {
            const specimen = JSON.parse(JSON.stringify(cold));
            specimen.devices[match[2]][match[1]] = val;
            assert.equal(extract(JSON.stringify(specimen)),
                typeof val === 'number' ? val : null, i.key);
        }
    } else {
        assert.equal(step.type, 'JSONPATH');
        const parts = step.parameters[0].slice(2)
            .replace(/\["([^"]+)"\]/g, '.$1').split('.');
        for (const snapshot of [live, cold]) {
            let v = snapshot;
            for (const part of parts) {
                assert(Object.hasOwn(v, part), i.key + ': missing field ' + part);
                v = v[part];
            }
            assert.notEqual(v, null);
        }
    }
}
assert.equal(optionalCount, 16);
const snapshotFile = process.argv[2];
if (snapshotFile) {
    const actual = JSON.parse(normalize(fs.readFileSync(snapshotFile, 'utf8')));
    assert.equal(actual.api_ok, 1);
    console.log('Actual API snapshot valid; online controllers:', actual.online_count);
}
console.log('Zabbix preprocessing and export checks passed (' + items.length + ' items, ' +
    template.triggers.length + ' triggers)');
