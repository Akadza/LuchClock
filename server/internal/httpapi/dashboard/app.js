'use strict';
const ids = ['clock-1', 'clock-2', 'clock-3', 'clock-4'];
const cards = new Map();
let selectedID = ids.includes(document.body?.dataset.device) ? document.body.dataset.device : null;
let otaActive = false, otaEpoch = 0, stopOTAPoll = null;
const dashboardView = document.getElementById('dashboard-view');
const otaView = document.getElementById('ota-view');
const otaLink = document.getElementById('ota-link');
function animateRoute(view) {
  if (window.matchMedia?.('(prefers-reduced-motion: reduce)').matches) return;
  // Animate opacity only: moving a full-height main by even 3px can
  // create a document scrollbar during the transition.
  view.animate?.([{opacity:0.65},{opacity:1}],{duration:150,easing:'ease-out'});
}
function stopOTA() {
  otaEpoch++;
  stopOTAPoll?.();
  stopOTAPoll = null;
  document.getElementById('ota-jobs').replaceChildren();
  document.getElementById('ota-releases').replaceChildren();
  document.getElementById('ota-status').textContent = 'Загрузка…';
}
function leaveOTA() {
  const wasActive = otaActive;
  if (wasActive) stopOTA();
  otaActive = false;
  delete document.body.dataset.page;
  otaView.hidden = true;
  dashboardView.hidden = false;
  otaLink.textContent = 'OTA';
  otaLink.setAttribute('href','/ota');
  return wasActive;
}
function returnFromOTA() {
  if (!otaActive) return;
  window.history.replaceState(null,'','/');
  renderRoute(null);
}
async function enterOTA() {
  if (authMode !== 'admin') return;
  closeSettings(); closeDiagnostics(); closeNTP(); closeLimits(); invalidateJournal();
  stopOTA();
  otaActive = true;
  selectedID = null;
  delete document.body.dataset.device;
  document.body.dataset.page = 'ota';
  dashboardView.hidden = true;
  otaView.hidden = false;
  otaLink.textContent = '← Часы';
  otaLink.setAttribute('href','/');
  document.title = 'LuchClock — Обновление контроллеров';
  syncLimitsButton();
  animateRoute(otaView);
  const epoch = otaEpoch;
  try {
    // The module itself and all metadata are protected server-side.
    const {startOTA} = await import('/assets/ota.js');
    if (!otaActive || epoch !== otaEpoch) return;
    stopOTAPoll = startOTA(() => {
      if (otaActive && epoch === otaEpoch) {
        adminAuth?.expired();
        returnFromOTA();
      }
    });
  } catch {
    if (otaActive && epoch === otaEpoch) {
      document.getElementById('ota-status').textContent = 'Данные OTA недоступны';
      adminAuth?.verifyAccess();
    }
  }
}
const template = document.getElementById('device-template');
const container = document.getElementById('devices');
const connection = document.getElementById('connection');
const connectionText = document.getElementById('connection-text');
const serverTime = document.getElementById('server-time');
let latest = null;
let source = null;
let watchdog = 0;
const detail = {
  raw: document.getElementById('raw-code'),
  angle: document.getElementById('sensor-angle'),
  source: document.getElementById('sample-source'),
  time: document.getElementById('sample-time'),
  status: document.getElementById('sample-status'),
  journalList: document.getElementById('event-list'),
  journalEmpty: document.getElementById('event-empty'),
  journalStatus: document.getElementById('event-status'),
  journalRevision: null,
  journalBusy: false,
  journalEpoch: 0
};
function renderRoute(id) {
  const fromOTA = leaveOTA();
  closeSettings();
  closeDiagnostics();
  closeNTP();
  closeLimits();
  invalidateJournal();
  selectedID = id;
  if (id) document.body.dataset.device = id;
  else delete document.body.dataset.device;
  const title = id ? 'Циферблат ' + (ids.indexOf(id) + 1) : 'Башенные часы';
  document.getElementById('page-title').textContent = title;
  document.title = 'LuchClock — ' + title;
  for (const deviceID of ids) {
    const link = document.getElementById('nav-' + deviceID);
    if (deviceID === id) link.setAttribute('aria-current', 'page');
    else link.removeAttribute('aria-current');
  }
  for (const panel of ['device-nav', 'device-diagnostics', 'device-status-panel']) {
    document.getElementById(panel).hidden = !id;
  }
  document.getElementById('device-events').hidden = false;
  document.getElementById('events-title').textContent = id ? 'Журнал событий' : 'Журнал сервера';
  syncLimitsButton();
  detail.journalList.replaceChildren();
  detail.journalList.hidden = true;
  detail.journalEmpty.hidden = false;
  detail.journalEmpty.textContent = 'Ожидание данных';
  detail.journalStatus.textContent = '';
  cards.clear();
  const nodes = [];
  for (const deviceID of id ? [id] : ids) {
    const card = template.content.firstElementChild.cloneNode(true);
    const link = card.querySelector('.device-link');
    link.textContent = 'Циферблат ' + (ids.indexOf(deviceID) + 1);
    if (!id) link.setAttribute('href', '/devices/' + deviceID);
    const gear = card.querySelector('.device-settings');
    gear.hidden = !id || (authMode === 'admin' && !adminAuth?.canManage);
    if (id) gear.addEventListener('click', () => openSettings(deviceID));
    nodes.push(card);
    cards.set(deviceID, {card, status:card.querySelector('.status-text'), reading:card.querySelector('.clock-reading'), note:card.querySelector('.reading-note'), hour:card.querySelector('.hour-hand'), minute:card.querySelector('.minute-hand')});
  }
  container.replaceChildren(...nodes);
  draw(latest, connection.dataset.state === 'live' && latest !== null);
  if (fromOTA) animateRoute(dashboardView);
}
function routeID(path) {
  if (path === '/') return null;
  if (path === '/ota') return 'ota';
  const id = path.startsWith('/devices/') ? path.slice(9) : '';
  return ids.includes(id) ? id : undefined;
}
document.addEventListener('click', event => {
  if (event.defaultPrevented || event.button !== 0 || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
  const link = event.target.closest?.('a[href]');
  if (!link || link.getAttribute('target') || link.getAttribute('download') !== null) return;
  const href = link.getAttribute('href');
  const id = routeID(href ?? '');
  if (id === undefined) return;
  event.preventDefault();
  if (id === 'ota') {
    if (otaActive || !adminAuth?.canManage) return;
    window.history.pushState(null, '', href);
    enterOTA();
    return;
  }
  if (!otaActive && id === selectedID) return;
  window.history.pushState(null, '', href);
  renderRoute(id);
});
window.addEventListener('popstate', () => {
  const id = routeID(window.location.pathname);
  if (id === 'ota') {
    if (!adminAuth?.canManage) {
      window.history.replaceState(null,'','/');
      renderRoute(null);
    } else if (!otaActive) enterOTA();
    return;
  }
  if (id !== undefined && (otaActive || id !== selectedID)) renderRoute(id);
});
const diagnosticLabels = {
  mode: {idle:'Ожидание',tracking:'Слежение',correcting:'Коррекция',maintenance:'Обслуживание',fault:'Ошибка',unknown:'Неизвестно'},
  magnet: {ok:'Норма',missing:'Нет магнита',weak:'Слабое',strong:'Сильное',unknown:'Неизвестно'},
  motion: {idle:'Остановлен',moving:'Движется',stalled:'Заклинивание',unknown:'Неизвестно'},
  time_sync: {synced:'Синхронизирован',holdover:'Удержание',unsynced:'Нет синхронизации',unknown:'Неизвестно'}
};
function diagnosticLabel(group, value) {
  if (value == null || value === '') return '—';
  return Object.hasOwn(diagnosticLabels[group], value) ? diagnosticLabels[group][value] : value;
}
function optionalInt(value, min, max) {
  return value == null || (Number.isInteger(value) && value >= min && value <= max);
}
function validControllerStatus(status, sensorFault) {
  if (status == null) return true;
  if (typeof status !== 'object' || !['simulator','controller'].includes(status.source) ||
      typeof status.received_at !== 'string' || !Number.isFinite(Date.parse(status.received_at)) ||
      typeof status.firmware_version !== 'string' || status.firmware_version.length > 64 ||
      typeof status.boot_id !== 'string' || !/^[0-9a-f]{32}$/.test(status.boot_id) ||
      !Number.isInteger(status.sample_sequence) || status.sample_sequence < 1 ||
      !Number.isInteger(status.uptime_ms) || status.uptime_ms < 0 ||
      typeof status.sensor_ok !== 'boolean' || status.sensor_ok === !!sensorFault ||
      typeof status.motor_active !== 'boolean') return false;
  const d = status.detail;
  if (d == null) return true;
  if (typeof d !== 'object' || Array.isArray(d) ||
      (d.mode != null && (typeof d.mode !== 'string' || !/^[a-z0-9_.-]{0,32}$/.test(d.mode))) ||
      (d.i2c_ok != null && typeof d.i2c_ok !== 'boolean') ||
      !optionalInt(d.position_seconds,0,43199) || !optionalInt(d.target_seconds,0,43199) ||
      !optionalInt(d.error_seconds,-21600,21600) || !optionalInt(d.rssi_dbm,-127,0) ||
      !optionalInt(d.free_internal_heap_bytes,0,4294967295) || !optionalInt(d.free_psram_bytes,0,4294967295) ||
      (!status.sensor_ok && d.position_seconds != null) ||
      (d.error_seconds != null && (d.position_seconds == null || d.target_seconds == null))) return false;
  for (const key of ['magnet','motion','time_sync']) {
    if (d[key] != null && !Object.hasOwn(diagnosticLabels[key],d[key])) return false;
  }
  return d.active_faults == null || (Array.isArray(d.active_faults) && d.active_faults.length <= 8 &&
    d.active_faults.every(f => f && typeof f.code === 'string' && f.code.length > 0 && f.code.length <= 96 &&
      ['warning','error','critical'].includes(f.level) && typeof f.message === 'string' && f.message.length <= 512));
}
function validSnapshot(data) {
  if (!data || !Array.isArray(data.devices) || data.devices.length !== ids.length ||
      typeof data.server_time !== 'string' || !Number.isFinite(Date.parse(data.server_time)) || !/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}/.test(data.server_time)) return false;
  for (const key of ['server_event_revision', 'journal_dropped']) {
    if (data[key] !== undefined && (!Number.isSafeInteger(data[key]) || data[key] < 0)) return false;
  }
  if (data.journal_degraded !== undefined && typeof data.journal_degraded !== 'boolean') return false;
  const seen = new Set();
  for (const d of data.devices) {
    if (!d || !ids.includes(d.id) || seen.has(d.id) || typeof d.online !== 'boolean') return false;
    seen.add(d.id);
    if (d.event_revision !== undefined && (!Number.isSafeInteger(d.event_revision) || d.event_revision < 0)) return false;
    const t = d.telemetry;
    if (d.sensor_fault !== undefined && typeof d.sensor_fault !== "boolean") return false;
    if (!validControllerStatus(d.diagnostics,d.sensor_fault)) return false;
    if (t == null) { if (d.online && d.sensor_fault !== true) return false; continue; }
    if (d.sensor_fault) return false;
    if (!Number.isInteger(t.raw_angle) || t.raw_angle < 0 || t.raw_angle > 4095 || !['simulator','controller'].includes(t.source) || typeof t.received_at !== 'string' || !Number.isFinite(Date.parse(t.received_at))) return false;
  }
  return true;
}
// Temporary visual demo only: map the simulated sample onto a 12-hour dial.
function demoPosition(sample) {
  const total = sample ? Math.floor(sample.raw_angle * 720 / 4096) : 10 * 60 + 10;
  const hour = Math.floor(total / 60) % 12;
  const minute = total % 60;
  const pad = n => String(n).padStart(2, '0');
  return {text: pad(hour || 12) + ':' + pad(minute), hour: total * 0.5, minute: minute * 6};
}
function controllerPosition(seconds) {
  if (!Number.isInteger(seconds)) return null;
  const hour = Math.floor(seconds/3600)%12, minute = Math.floor(seconds/60)%60;
  const pad = n => String(n).padStart(2,'0');
  return {text:pad(hour||12)+':'+pad(minute),hour:seconds/120,minute:(seconds%3600)/10};
}
function draw(data, live) {
  if (otaActive) return; // Keep the live SSE snapshot; redraw on return.
  const states = new Map((data?.devices ?? []).map(d => [d.id,d]));
  for (const [id, view] of cards) {
    const d = states.get(id);
    const t = d?.telemetry;
    const state = live ? (d?.online ? 'online' : 'offline') : (connection.dataset.state === 'lost' ? 'unknown' : 'waiting');
    view.card.dataset.state = state;
    view.status.textContent = {online:'На связи', offline:'Не на связи', unknown:'Связь неизвестна', waiting:'Ожидание'}[state];
    const extended = d?.diagnostics?.detail;
    const packet = d?.diagnostics || t;
    const simulated = !packet || packet.source === 'simulator' || packet.firmware_version?.startsWith('simulator/');
    const pos = d?.sensor_fault ? null : extended ? controllerPosition(extended.position_seconds) : simulated ? demoPosition(t) : null;
    const fault = !!d?.sensor_fault || !!extended?.active_faults?.length;
    view.card.dataset.position = pos ? 'known' : 'unknown';
    view.card.dataset.fault = String(state === 'online' && fault);
    if (pos) {
      view.hour.setAttribute('transform', 'rotate(' + pos.hour + ' 80 80)');
      view.minute.setAttribute('transform', 'rotate(' + pos.minute + ' 80 80)');
    }
    view.reading.textContent = pos?.text ?? '—';
    view.note.textContent = d?.sensor_fault ? 'Нет данных энкодера' : !simulated ? (state !== 'online' ? 'Последние данные' : fault ? 'Ошибка' : pos ? 'Положение контроллера' : 'Положение неизвестно') : extended ?
      (state !== 'online' ? 'Демо · последнее' : fault ? 'Ошибка · демо' : pos ? 'Демо' : 'Положение неизвестно') :
      !t ? 'Пример · нет данных' : state === 'online' ? 'Демо' : 'Демо · последнее';
  }
  if (selectedID) {
    const device = states.get(selectedID);
    drawDiagnostics(device, live);
    if (live && Number.isSafeInteger(device?.event_revision)) refreshJournal(device.event_revision);
  } else if (live && Number.isSafeInteger(data.server_event_revision)) {
    refreshJournal(data.server_event_revision);
  }
  if (live) journalStatus();
  serverTime.textContent = live ? data.server_time.slice(11,19) : '—';
  if (live) serverTime.dateTime = data.server_time; else serverTime.removeAttribute('datetime');
  drawNTP(data?.server_ntp, live);
}
function setDiagnostic(id, value) {
  const element = document.getElementById(id);
  if (element.textContent !== value) element.textContent = value;
}
// Host NTP is not ESP time synchronization. Missing/invalid/stale data
// must not look healthy, and cannot invalidate the rest of the snapshot.
const ntpButton = document.getElementById('ntp-open');
const ntpDialog = document.getElementById('ntp-dialog');
const ntpLabels = {
  synced:['NTP: OK','Синхронизирован'],
  holdover:['NTP: сбой','Давно не было синхронизации'],
  unsynced:['NTP: сбой','Нет синхронизации'],
  disabled:['NTP: выкл.','Отключён'],
  unknown:['NTP: —','Неизвестно']
};
function closeNTP() { if (ntpDialog.open) ntpDialog.close(); }
function ntpDate(value) {
  return typeof value === 'string' && Number.isFinite(Date.parse(value))
    ? value.slice(0,10).split('-').reverse().join('.')+' '+value.slice(11,19) : '—';
}
function drawNTP(value, live) {
  const d = live && value && typeof value.state === 'string' && Object.hasOwn(ntpLabels,value.state) ? value : null;
  const state = d?.state ?? 'unknown';
  ntpButton.dataset.state = state;
  if (ntpButton.textContent !== ntpLabels[state][0]) ntpButton.textContent = ntpLabels[state][0];
  if (!ntpDialog.open) return;
  const boolean = v => typeof v === 'boolean' ? (v ? 'Да' : 'Нет') : '—';
  const number = (v, suffix, digits=0) => Number.isFinite(v) ? v.toFixed(digits)+suffix : '—';
  setDiagnostic('ntp-state',ntpLabels[state][1]);
  setDiagnostic('ntp-enabled',boolean(d?.enabled));
  setDiagnostic('ntp-kernel',boolean(d?.kernel_synced));
  setDiagnostic('ntp-source',[d?.server_name, d?.server_address].filter((v,i,a)=>typeof v==='string' && v && a.indexOf(v)===i).join(' · ') || '—');
  setDiagnostic('ntp-poll',number(d?.poll_seconds,' с'));
  setDiagnostic('ntp-last',ntpDate(d?.last_sync_at));
  setDiagnostic('ntp-age',number(d?.last_sync_age_seconds,' с'));
  setDiagnostic('ntp-packet',typeof d?.packet_spike==='boolean' ? (d.packet_spike ? 'Отброшен: выброс' : 'Без выброса') : '—');
  setDiagnostic('ntp-offset',number(d?.offset_ms,' мс',3));
  setDiagnostic('ntp-delay',number(d?.delay_ms,' мс',3));
  setDiagnostic('ntp-stratum',number(d?.stratum,''));
  setDiagnostic('ntp-checked',ntpDate(d?.checked_at));
}
ntpButton.addEventListener('click',()=>{
  if (ntpDialog.open) return;
  ntpDialog.showModal();
  drawNTP(latest?.server_ntp,connection.dataset.state==='live');
});
document.getElementById('ntp-close').addEventListener('click',closeNTP);
bindDismiss(ntpDialog,closeNTP);

function diagnosticSource(packet) {
  return packet.source === 'simulator' || packet.firmware_version?.startsWith('simulator/') ? 'Симулятор' : 'ESP32-S3';
}
function drawDiagnostics(device, live) {
  const t = device?.telemetry;
  const status = device?.diagnostics;
  const d = status?.detail;
  const packet = status || t;
  const fresh = !!(packet && live && device.online);
  detail.raw.textContent = t ? t.raw_angle + ' / 4095' : '—';
  detail.angle.textContent = t ? (t.raw_angle * 360 / 4096).toFixed(1) + '°' : '—';
  detail.source.textContent = packet ? diagnosticSource(packet) : '—';
  detail.status.textContent = !packet ? 'Нет данных' : !fresh ? 'Последние данные' : device?.sensor_fault ? 'Нет данных энкодера' : '';
  detail.status.dataset.stale = String(!!packet && !fresh);
  if (packet) {
    const date = packet.received_at.slice(0,10).split('-').reverse().join('.');
    detail.time.textContent = date + ' ' + packet.received_at.slice(11,19);
    detail.time.dateTime = packet.received_at;
  } else {
    detail.time.textContent = '—';
    detail.time.removeAttribute('datetime');
  }
  // Unknown is not false. Stale values are deliberately not shown as current.
  setDiagnostic('controller-mode', fresh ? diagnosticLabel('mode',d?.mode) : '—');
  const motor = status?.motor_active ?? t?.motor_active;
  setDiagnostic('controller-motor', fresh && typeof motor === 'boolean' ? (motor ? 'Включён' : 'Выключен') : '—');
  setDiagnostic('controller-sync', fresh ? diagnosticLabel('time_sync',d?.time_sync) : '—');
  setDiagnostic('controller-magnet', fresh ? diagnosticLabel('magnet',d?.magnet) : '—');
  if (diagnosticDialog.open) renderDiagnosticDialog(device,live);
}
const diagnosticDialog = document.getElementById('diagnostics-dialog');
const diagnosticButton = document.getElementById('diagnostics-open');
function closeDiagnostics() {
  if (diagnosticDialog.open) diagnosticDialog.close();
}
function diagnosticTime(seconds) {
  if (!Number.isInteger(seconds)) return '—';
  const p = controllerPosition(seconds);
  return p.text+':'+String(seconds%60).padStart(2,'0');
}
function renderDiagnosticDialog(device, live) {
  const status = device?.diagnostics;
  const d = status?.detail;
  const fresh = !!(status && live && device.online);
  document.getElementById('diagnostics-title').textContent = 'Диагностика · Циферблат '+(ids.indexOf(selectedID)+1);
  setDiagnostic('diagnostics-freshness',!status ? 'Нет диагностических данных' : diagnosticSource(status) + (fresh ? ' · актуальные данные' : ' · последние данные'));
  setDiagnostic('diag-position',diagnosticTime(d?.position_seconds));
  setDiagnostic('diag-target',diagnosticTime(d?.target_seconds));
  setDiagnostic('diag-error',d?.error_seconds == null ? '—' : (d.error_seconds > 0 ? '+' : '')+d.error_seconds+' с');
  setDiagnostic('diag-motion',diagnosticLabel('motion',d?.motion));
  setDiagnostic('diag-i2c',d?.i2c_ok == null ? '—' : d.i2c_ok ? 'На связи' : 'Нет связи');
  setDiagnostic('diag-firmware',status?.firmware_version ?? '—');
  setDiagnostic('diag-uptime',status?.uptime_ms == null ? '—' : Math.floor(status.uptime_ms/1000)+' с');
  setDiagnostic('diag-rssi',d?.rssi_dbm == null ? '—' : d.rssi_dbm+' дБм');
  setDiagnostic('diag-heap',d?.free_internal_heap_bytes == null ? '—' : (d.free_internal_heap_bytes/1024).toFixed(1)+' КБ');
  setDiagnostic('diag-psram',d?.free_psram_bytes == null ? '—' : (d.free_psram_bytes/1048576).toFixed(1)+' МБ');
  const faults = d?.active_faults;
  const list = document.getElementById('diag-faults');
  const empty = document.getElementById('diag-faults-empty');
  const signature = JSON.stringify(faults ?? null);
  if (list.dataset.signature !== signature) {
    list.dataset.signature = signature;
    list.replaceChildren(...(faults ?? []).map(f => {
      const row = document.createElement('li');
      row.dataset.level = f.level;
      row.textContent = f.message || f.code;
      return row;
    }));
  }
  list.hidden = !faults?.length;
  empty.hidden = !!faults?.length;
  empty.textContent = faults == null ? 'Нет данных' : fresh ? 'Ошибок нет' : 'На момент последнего пакета ошибок не было';
}
diagnosticButton.addEventListener('click', () => {
  if (!selectedID || diagnosticDialog.open) return;
  renderDiagnosticDialog(latest?.devices?.find(d => d.id===selectedID),connection.dataset.state==='live');
  diagnosticDialog.showModal();
});
document.getElementById('diagnostics-close').addEventListener('click',closeDiagnostics);
bindDismiss(diagnosticDialog,closeDiagnostics);

const eventLabels = {
  link_online: ['Связь установлена', 'info'],
  link_offline: ['Нет телеметрии более 10 с', 'warning']
};
function sourceLabel(id) {
  if (id === 'server') return 'Сервер';
  return ids.includes(id) ? 'Циферблат ' + (ids.indexOf(id) + 1) : id;
}
function journalStatus() {
  const warning = latest?.journal_degraded ? 'Ошибка записи' :
    latest?.journal_dropped ? 'Пропущено: ' + latest.journal_dropped : '';
  detail.journalStatus.dataset.alert = String(!!warning);
  const text = warning || detail.journalSummary || '';
  if (detail.journalStatus.textContent !== text) detail.journalStatus.textContent = text;
}
function validJournal(data) {
  return data && Number.isSafeInteger(data.revision) && data.revision >= 0 &&
    Number.isInteger(data.limit) && data.limit >= 1 && data.limit <= 1000 &&
    Array.isArray(data.events) && data.events.length <= data.limit &&
    data.events.every(e => e && typeof e.code === 'string' && e.code.length > 0 && e.code.length <= 96 &&
      (e.message === undefined || (typeof e.message === 'string' && e.message.length <= 1024)) &&
      (e.level === undefined || (typeof e.level === 'string' && e.level.length <= 24)) &&
      (e.source === undefined || (typeof e.source === 'string' && e.source.length <= 64)) &&
      typeof e.at === 'string' && Number.isFinite(Date.parse(e.at)) && /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}/.test(e.at));
}
async function refreshJournal(revision, force = false) {
  if (detail.journalBusy || (!force && detail.journalRevision === revision)) return;
  const epoch = detail.journalEpoch;
  detail.journalBusy = true;
  try {
    const url = selectedID ? '/api/v1/devices/' + selectedID + '/events' : '/api/v1/server/events';
    const response = await fetch(url, {cache:'no-store', signal:AbortSignal.timeout(4000)});
    if (!response.ok) throw new Error('HTTP ' + response.status);
    const data = await response.json();
    if (epoch !== detail.journalEpoch) return;
    if (!validJournal(data)) throw new Error('invalid journal');
    const items = data.events.map(event => {
      const row = document.createElement('li');
      const time = document.createElement('time');
      const message = document.createElement('span');
      const fallback = Object.hasOwn(eventLabels, event.code) ? eventLabels[event.code] : [event.code, 'info'];
      const label = event.message || fallback[0];
      const level = event.level || fallback[1];
      time.dateTime = event.at;
      time.textContent = event.at.slice(8,10) + '.' + event.at.slice(5,7) + ' ' + event.at.slice(11,19);
      message.className = 'event-message';
      message.textContent = !selectedID && event.source && event.source !== 'server' ? sourceLabel(event.source) + ' · ' + label : label;
      row.dataset.level = level;
      row.append(time);
      row.append(message);
      return row;
    });
    detail.journalList.replaceChildren(...items);
    detail.journalList.hidden = items.length === 0;
    detail.journalEmpty.hidden = items.length !== 0;
    detail.journalEmpty.textContent = 'Событий нет';
    detail.journalSummary = '';
    journalStatus();
    detail.journalRevision = data.revision;
  } catch {
    if (epoch === detail.journalEpoch) {
      detail.journalSummary = 'Не удалось обновить журнал';
      journalStatus();
    }
  } finally {
    if (epoch === detail.journalEpoch) detail.journalBusy = false;
  }
}
function invalidateJournal() {
  detail.journalEpoch++;
  detail.journalBusy = false;
  detail.journalRevision = null;
  detail.journalSummary = '';
  detail.journalStatus.textContent = 'Журнал не обновляется';
}
// Only firmware-confirmed settings are displayed. The selected boot/revision
// can change between opening a dialog and requesting an update.
function syncDeviceSettings() {
  const gear = cards.get(selectedID)?.card.querySelector('.device-settings');
  if (gear) gear.hidden = !adminAuth?.canManage;
  if (!adminAuth?.canManage && settings.dialog.open) closeSettings();
}
const settings = {
  dialog: document.getElementById('settings-dialog'),
  close: document.getElementById('settings-close'),
  title: document.getElementById('settings-title'),
  firmware: document.getElementById('settings-firmware'),
  content: document.getElementById('settings-content'),
  message: document.getElementById('settings-message'),
  epoch: 0
};
function clearSettings(message = '') {
  settings.epoch++;
  settings.saving = false;
  settings.close.disabled = false;
  settings.content.replaceChildren();
  settings.firmware.textContent = '';
  settings.message.textContent = message;
}
function closeSettings() {
  clearSettings();
  if (settings.dialog.open) settings.dialog.close();
}
function boundedText(value, max) {
  return typeof value === 'string' && value.length > 0 && value.length <= max;
}
function validSettings(data, id) {
  if (!data || data.schema_version !== 1 || data.device_id !== id ||
      !boundedText(data.firmware_version, 100) || !Number.isSafeInteger(data.revision) || data.revision < 0 ||
      !Array.isArray(data.groups) || data.groups.length > 16) return false;
  if (data.snapshot_id !== undefined &&
      (!/^[a-f0-9]{32}$/.test(data.snapshot_id) || typeof data.saved !== 'boolean' ||
       typeof data.editable !== 'boolean' || data.revision > 4294967295)) return false;
  const keys = new Set();
  for (const group of data.groups) {
    if (!group || !boundedText(group.title, 100) || !Array.isArray(group.fields) || group.fields.length > 128) return false;
    for (const field of group.fields) {
      if (!field || !boundedText(field.key, 100) || keys.has(field.key) ||
          !boundedText(field.label, 150) || (field.unit !== undefined && !boundedText(field.unit, 30))) return false;
      keys.add(field.key);
      if (keys.size > 128) return false;
      const v = field.value;
      if (data.snapshot_id !== undefined &&
          (field.type !== 'integer' || !Number.isInteger(v) || !Number.isInteger(field.min) ||
           !Number.isInteger(field.max) || field.min < 0 || field.max > 4294967295 ||
           v < field.min || v > field.max || !/^[a-zA-Z][a-zA-Z0-9_]{0,31}$/.test(field.key))) return false;
      if (v === null) {
        if (!['boolean','integer','number','text','enum'].includes(field.type)) return false;
      } else if (field.type === 'boolean' ? typeof v !== 'boolean'
          : field.type === 'integer' ? !Number.isSafeInteger(v)
          : field.type === 'number' ? typeof v !== 'number' || !Number.isFinite(v)
          : ['text','enum'].includes(field.type) ? typeof v !== 'string' || v.length > 512
          : true) return false;
    }
  }
  return true;
}
function settingChoices(field) {
  if (field.min !== 0) return null;
  if (field.key === 'correctionPolicy' && (field.max === 1 || field.max === 2)) {
    return ['Догоняющая','Симметричная','По NTP и скорости'].slice(0,field.max+1);
  }
  if (field.key === 'groupEnabled' && field.max === 1) return ['Отключена','Разрешена'];
  return null;
}
function settingInput(field) {
  const choices = settingChoices(field);
  const input = document.createElement(choices ? 'select' : 'input');
  if (choices) {
    choices.forEach((text, i) => {
      const option = document.createElement('option');
      option.value = String(i);
      option.textContent = text;
      input.append(option);
    });
  } else {
    input.type = 'number';
    input.inputMode = 'numeric';
    input.min = String(field.min);
    input.max = String(field.max);
    input.step = '1';
    input.required = true;
    input.title = field.min + '–' + field.max;
  }
  input.value = String(field.value);
  input.setAttribute('aria-label', field.label + (field.unit ? ', ' + field.unit : ''));
  return input;
}
function renderSettings(data) {
  const editable = data.snapshot_id && data.editable && adminAuth?.canManage;
  const inputs = new Map();
  settings.firmware.textContent = 'Прошивка ' + data.firmware_version;
  settings.message.textContent = data.groups.some(g => g.fields.length) ? 'Просмотр параметров' : 'Нет доступных параметров';
  if (data.snapshot_id) {
    settings.message.textContent = !editable ? 'Контроллер разрешает только просмотр.' :
      data.saved ? 'Настройки сохранены в памяти контроллера.' : 'Настройки применены до перезагрузки.';
  }
  const sections = [];
  for (const group of data.groups) {
    if (!group.fields.length) continue;
    const section = document.createElement('section');
    section.className = 'settings-group';
    const title = document.createElement('h3');
    title.textContent = group.title;
    const list = document.createElement('dl');
    for (const field of group.fields) {
      const row = document.createElement('div');
      row.className = 'settings-row';
      const label = document.createElement('dt');
      label.textContent = field.label;
      const value = document.createElement('dd');
      const text = field.value === null ? '—' : field.type === 'boolean' ? (field.value ? 'Да' : 'Нет') : String(field.value);
      if (editable) {
        const input = settingInput(field);
        inputs.set(field.key, {input, field});
        value.append(input);
        if (field.unit) label.textContent += ', ' + field.unit;
      } else {
        const display = settingChoices(field)?.[field.value] ?? text;
        value.textContent = display + (field.value !== null && field.unit ? ' ' + field.unit : '');
      }
      row.append(label);
      row.append(value);
      list.append(row);
    }
    section.append(title);
    section.append(list);
    sections.push(section);
  }
  if (editable && inputs.size) {
    const actions = document.createElement('div');
    actions.className = 'settings-actions limits-actions';
    const apply = document.createElement('button');
    const save = document.createElement('button');
    apply.className = 'action-button';
    save.className = 'action-button primary';
    apply.type = save.type = 'button';
    apply.textContent = 'Применить до перезагрузки';
    save.textContent = 'Сохранить на ESP';
    const refresh = () => {
      const changed = [...inputs.values()].some(({input, field}) => input.value !== String(field.value));
      apply.disabled = settings.saving || !changed;
      save.disabled = settings.saving || (!changed && data.saved);
    };
    for (const {input} of inputs.values()) input.addEventListener('input', refresh);
    refresh();
    const submit = op => {
      if (settings.saving || !adminAuth?.canManage || !settings.dialog.open || data.device_id !== selectedID) return;
      const values = Object.create(null);
      for (const [key, {input, field}] of inputs) {
        const n = Number(input.value);
        if (!input.value || !Number.isInteger(n) || n < field.min || n > field.max) {
          input.reportValidity();
          return;
        }
        values[key] = n;
      }
      if (values.ntpStaleSec <= values.ntpRequestSec) {
        settings.message.textContent = 'Срок актуальности NTP должен быть больше интервала синхронизации.';
        inputs.get('ntpStaleSec').input.focus();
        return;
      }
      settings.saving = true;
      settings.close.disabled = true;
      for (const {input} of inputs.values()) input.disabled = true;
      refresh();
      settings.dialog.scrollTop = 0;
      settings.message.textContent = 'Ожидание подтверждения от контроллера…';
      requestSettings(data.device_id, {op, snapshot_id:data.snapshot_id, revision:data.revision, values});
    };
    apply.addEventListener('click', () => submit('apply'));
    save.addEventListener('click', () => submit('save'));
    actions.append(apply);
    actions.append(save);
    sections.push(actions);
  }
  settings.content.replaceChildren(...sections);
}
function openSettings(id) {
  if (!id || id !== selectedID || settings.dialog.open || (authMode === 'admin' && !adminAuth?.canManage)) return;
  clearSettings('Загрузка…');
  settings.title.textContent = 'Настройки · Циферблат ' + (ids.indexOf(id) + 1);
  settings.dialog.showModal();
  return requestSettings(id);
}
async function requestSettings(id, write) {
  const epoch = ++settings.epoch;
  const current = () => epoch === settings.epoch && id === selectedID && settings.dialog.open;
  const uncertain = 'Нет подтверждения. Откройте настройки заново и проверьте значения.';
  try {
    const options = {cache:'no-store', signal:AbortSignal.timeout(11000)};
    if (write) Object.assign(options, {
      method:'PUT', headers:{'Content-Type':'application/json','X-LuchClock':'dashboard'}, body:JSON.stringify(write)
    });
    const response = await fetch('/api/v1/devices/' + id + '/settings', options);
    if (!current()) return;
    if (response.status === 401) { adminAuth?.expired(); return; }
    if (response.status === 503 && !write) {
      clearSettings('Контроллер пока не предоставил настройки');
      return;
    }
    const data = await response.json();
    if (!current()) return;
    if (!response.ok) {
      const message = {
        settings_busy:'Контроллер занят другим запросом. Откройте настройки позже.',
        settings_stale:'Настройки устарели. Откройте их заново.',
        settings_blocked:'Контроллер заблокировал изменение настроек.',
        settings_invalid:'Контроллер или сервер отклонил значения. Проверьте параметры.',
        settings_failed:'Ошибка контроллера. Проверьте настройки повторно.'
      }[data.error];
      clearSettings(message || (write ? uncertain : 'Не удалось получить настройки'));
      return;
    }
    if (!validSettings(data, id) || (write && !data.snapshot_id)) throw new Error('invalid settings');
    settings.saving = false;
    settings.close.disabled = false;
    renderSettings(data);
  } catch {
    if (current()) clearSettings(write ? uncertain : 'Не удалось получить настройки');
  }
}
// Both dialogs support keyboard dismissal and require the complete click outside.
function bindDismiss(dialog, close, canClose = () => true) {
  let pressed = false;
  function outside(event) {
    if (!dialog.open || event.target !== dialog) return false;
    const {left, top, right, bottom} = dialog.getBoundingClientRect();
    return event.clientX < left || event.clientX >= right || event.clientY < top || event.clientY >= bottom;
  }
  dialog.addEventListener('pointerdown', event => { pressed = event.button === 0 && outside(event); });
  dialog.addEventListener('pointercancel', () => { pressed = false; });
  dialog.addEventListener('click', event => {
    const dismiss = pressed && event.button === 0 && outside(event);
    pressed = false;
    if (dismiss && canClose()) close();
  });
  dialog.addEventListener('cancel', event => { if (!canClose()) event.preventDefault(); });
  dialog.addEventListener('close', () => { pressed = false; });
}
settings.close.addEventListener('click', closeSettings);
bindDismiss(settings.dialog, closeSettings, () => !settings.saving);
settings.dialog.addEventListener('close', () => { if (!settings.dialog.open) clearSettings(); });

// Limits belong to the server, independently of the firmware schema.
const limitNames = ['server', ...ids];
const limitURL = '/api/v1/journals/limits';
const limits = {
  dialog: document.getElementById('limits-dialog'),
  close: document.getElementById('limits-close'),
  form: document.getElementById('limits-form'),
  fields: document.getElementById('limits-fields'),
  feedback: document.getElementById('limits-feedback'),
  save: document.getElementById('limits-save'),
  reload: document.getElementById('limits-reload'),
  inputs: new Map(), config: null, request: 0, saving: false, confirmed: null
};
function limitFormBusy(busy) {
  limits.fields.disabled = busy;
  limits.save.disabled = busy;
  limits.close.disabled = limits.saving;
}
function resetConfirmation() {
  limits.confirmed = null;
  limits.save.textContent = 'Сохранить';
  limits.feedback.textContent = '';
}
function validConfig(data) {
  return Number.isSafeInteger(data?.version) && data.version > 0 && data.limits &&
    Object.keys(data.limits).length === limitNames.length &&
    limitNames.every(name => Number.isInteger(data.limits[name]) && data.limits[name] >= 1 && data.limits[name] <= 1000);
}
function displayLimits(config) {
  limits.config = config;
  limits.fields.replaceChildren();
  limits.inputs.clear();
  for (const name of limitNames) {
    const label = document.createElement('label');
    label.textContent = sourceLabel(name);
    const input = document.createElement('input');
    input.type = 'number';
    input.min = '1';
    input.max = '1000';
    input.step = '1';
    input.required = true;
    input.value = String(config.limits[name]);
    input.name = name;
    label.append(input);
    limits.fields.append(label);
    limits.inputs.set(name, input);
  }
  limitFormBusy(false);
}
async function loadLimits() {
  const request = ++limits.request;
  limits.config = null;
  limits.reload.hidden = true;
  resetConfirmation();
  limitFormBusy(true);
  limits.feedback.textContent = 'Загрузка…';
  try {
    const response = await fetch(limitURL, {cache:'no-store', signal:AbortSignal.timeout(4000)});
    if (!response.ok) throw new Error();
    const config = await response.json();
    if (request !== limits.request || !limits.dialog.open) return;
    if (!validConfig(config)) throw new Error();
    displayLimits(config);
    limits.feedback.textContent = '';
  } catch {
    if (request !== limits.request || !limits.dialog.open) return;
    limits.feedback.textContent = 'Не удалось загрузить лимиты.';
    limits.reload.hidden = false;
  }
}
function closeLimits() {
  if (limits.dialog.open && !limits.saving) limits.dialog.close();
}
function openLimits() {
  if (limits.dialog.open || selectedID) return;
  limits.fields.replaceChildren();
  limits.dialog.showModal();
  loadLimits();
}
const authMode = document.body.dataset.auth;
let adminAuth = null;
function syncLimitsButton() {
  // Public LAN and readonly dashboards do not expose the settings action.
  // The local standalone development dashboard still has its editor.
  document.getElementById('limits-open').hidden = otaActive || !!selectedID ||
    authMode === 'readonly' || (authMode === 'admin' && !adminAuth?.canManage);
}
document.getElementById('limits-open').addEventListener('click', () => {
  if (authMode === 'readonly') return;
  if (adminAuth) { adminAuth.requestLimits(); return; }
  openLimits();
});
limits.close.addEventListener('click', closeLimits);
bindDismiss(limits.dialog, closeLimits, () => !limits.saving);
limits.reload.addEventListener('click', loadLimits);
limits.form.addEventListener('input', resetConfirmation);
limits.form.addEventListener('submit', async event => {
  event.preventDefault();
  if (!limits.config || limits.saving || limits.save.disabled || !limits.dialog.open) return;
  const values = {};
  const reduced = [];
  for (const name of limitNames) {
    const n = Number(limits.inputs.get(name).value);
    if (!Number.isInteger(n) || n < 1 || n > 1000) {
      limits.feedback.textContent = 'Укажите целое число от 1 до 1000.';
      return;
    }
    values[name] = n;
    if (n < limits.config.limits[name]) reduced.push(sourceLabel(name));
  }
  if (reduced.length && limits.confirmed !== JSON.stringify(values)) {
    limits.confirmed = JSON.stringify(values);
    limits.feedback.textContent = 'Старые записи сверх нового лимита будут удалены из журналов: ' + reduced.join(', ') + '.';
    limits.save.textContent = 'Подтвердить уменьшение';
    return;
  }
  limits.saving = true;
  limitFormBusy(true);
  limits.feedback.textContent = 'Сохранение…';
  let saved = false;
  limits.reload.hidden = true;
  try {
    const response = await fetch(limitURL, {
      method:'PUT', cache:'no-store', signal:AbortSignal.timeout(5000),
      headers:{'Content-Type':'application/json','X-LuchClock':'dashboard'},
      body:JSON.stringify({version:limits.config.version, limits:values, confirm_prune:reduced.length > 0})
    });
    if (response.status === 401 && adminAuth) {
      // Do not automatically replay a destructive request after sign-in.
      limits.config = null;
      limits.feedback.textContent = 'Сеанс завершён. Войдите заново и проверьте текущие лимиты.';
      adminAuth.expired();
      return;
    }
    if (response.status === 409) {
      limits.config = null;
      limits.feedback.textContent = 'Лимиты уже изменены в другом окне. Загрузите текущие значения.';
      limits.reload.hidden = false;
      return;
    }
    if (!response.ok) throw new Error();
    const result = await response.json();
    if (!validConfig(result) || !limitNames.every(name => result.limits[name] === values[name])) throw new Error();
    saved = true;
    invalidateJournal();
    refreshJournal(null, true);
  } catch {
    resetConfirmation();
    limits.feedback.textContent = 'Сохранение не подтверждено. Проверьте лимиты перед повтором.';
    limits.reload.hidden = false;
  } finally {
    limits.saving = false;
    limitFormBusy(!limits.config);
    if (saved) closeLimits();
    if (adminAuth?.needsLogin) {
      closeLimits();
      adminAuth.showLogin(true);
    }
  }
});

function installAdminUI() {
  if (authMode !== 'admin') {
    if (authMode === 'readonly') document.getElementById('limits-open').hidden = true;
    return;
  }
  const button = document.getElementById('auth-button');
  const dialog = document.getElementById('auth-dialog');
  const close = document.getElementById('auth-close');
  const form = document.getElementById('auth-form');
  const feedback = document.getElementById('auth-feedback');
  const username = document.getElementById('auth-user');
  const password = document.getElementById('auth-password');
  const submit = document.getElementById('auth-submit');
  let session = null, busy = false, pendingLimits = false, revision = 0, accessConfirmed = false;
  function showState(value) {
    session = value?.authenticated === true && typeof value.username === 'string' ? value.username : null;
    button.textContent = session ? 'Выйти' : 'Войти';
    button.dataset.signedIn = String(!!session);
    button.title = session ? 'Администратор: ' + session : 'Вход администратора';
    button.hidden = false;
    accessConfirmed = !!session;
    syncDeviceSettings();
    otaLink.hidden = !accessConfirmed;
    if (!accessConfirmed) returnFromOTA();
    syncLimitsButton();
  }
  async function check() {
    const current = ++revision;
    try {
      const resp = await fetch('/api/v1/auth/session', {cache:'no-store',signal:AbortSignal.timeout(4000)});
      if (!resp.ok) throw new Error();
      const value = await resp.json();
      if (current === revision) showState(value);
      return session;
    } catch (error) {
      if (current === revision) { accessConfirmed=false; syncDeviceSettings(); otaLink.hidden=true; returnFromOTA(); syncLimitsButton(); }
      throw error;
    }
  }
  // Use a fresh document for explicit sign-in. A tab that has just logged
  // out should not keep or manually retrieve a password from the browser.
  // The visible HTML form lets the browser's own password manager fill it.
  function showLogin(forLimits) {
    const url = new URL(window.location.href);
    url.searchParams.set('login', forLimits ? 'limits' : 'admin');
    window.location.replace(url.href);
  }
  function openRequestedLogin(intent) {
    pendingLimits = intent === 'limits' && !selectedID;
    feedback.textContent = '';
    // The server rendered the form visible. Upgrade the nonmodal dialog
    // without replacing its inputs or wiping values autofilled by Chrome.
    if (dialog.open) dialog.removeAttribute('open');
    dialog.showModal();
    const url = new URL(window.location.href);
    url.searchParams.delete('login');
    window.history.replaceState(window.history.state, '', url.href);
  }
  function dismiss() {
    if (!busy && dialog.open) dialog.close();
  }
  function setBusy(value) {
    busy = value;
    submit.disabled = close.disabled = username.disabled = password.disabled = value;
  }
  async function post(action, body) {
    return fetch('/api/v1/auth/'+action, {method:'POST', cache:'no-store', signal:AbortSignal.timeout(5000),
      headers:{'Content-Type':'application/json','X-LuchClock':'dashboard'},body:JSON.stringify(body)});
  }
  adminAuth = {needsLogin:false, get canManage(){return accessConfirmed;}, showLogin, verifyAccess() { check().catch(()=>{}); }, expired() { revision++; showState(null); this.needsLogin=true; },
    async requestLimits() {
      if (busy || dialog.open || limits.dialog.open || otaActive || selectedID) return;
      button.disabled = true;
      try { if (await check()) openLimits(); else showLogin(true); }
      catch { showLogin(true); }
      finally { button.disabled=false; }
    }
  };
  button.addEventListener('click', async () => {
    if (busy || dialog.open) return;
    if (!session) { showLogin(false); return; }
    button.disabled = true;
    try {
      revision++;
      const resp=await post('logout',{});
      if (!resp.ok) throw new Error();
      showState(null);
      password.value = '';
      closeLimits();
    } catch { button.title='Не удалось подтвердить выход. Повторите попытку.'; }
    finally { button.disabled=false; }
  });
  form.addEventListener('submit',async event => {
    event.preventDefault();
    if (busy) return;
    setBusy(true);
    feedback.textContent='Вход…';
    try {
      revision++;
      const resp=await post('login',{username:username.value,password:password.value});
      if (resp.status===401) { feedback.textContent='Неверное имя пользователя или пароль.'; return; }
      if (resp.status===429) { feedback.textContent='Слишком много попыток. Повторите через минуту.'; return; }
      if (!resp.ok) throw new Error();
      showState(await resp.json());
      if (!session) throw new Error();
      const next=pendingLimits;
      setBusy(false);
      dismiss();
      if (next) openLimits();
    } catch { feedback.textContent='Не удалось выполнить вход.'; }
    finally { password.value=''; setBusy(false); }
  });
  close.addEventListener('click',dismiss);
  bindDismiss(dialog,dismiss,()=>!busy);
  dialog.addEventListener('close',()=>{password.value='';feedback.textContent='';pendingLimits=false;});
  window.addEventListener('pagehide',()=>{password.value='';});
  showState(null);
  const intent = new URL(window.location.href).searchParams.get('login');
  if (intent === 'admin' || intent === 'limits') openRequestedLogin(intent);
  function refreshAuth() {
    // No periodic session heartbeat: preserve the administrator idle timeout.
    check().catch(()=>{});
  }
  document.addEventListener('visibilitychange',()=>{if (!document.hidden&&!busy) refreshAuth();});
  window.addEventListener('pageshow', event=>{if (event.persisted) refreshAuth();});
  refreshAuth();
}
function markLost() {
  if (settings.dialog.open) clearSettings(settings.saving ? 'Связь потеряна. Проверьте результат записи после восстановления.' : 'Связь потеряна. Откройте настройки после восстановления.');
  invalidateJournal();
  connection.dataset.state = 'lost';
  connectionText.textContent = 'Нет связи';
  connection.title = 'Нет связи браузера с сервером';
  connection.hidden = false;
  draw(latest, false);
}
function armWatchdog() {
  clearTimeout(watchdog);
  watchdog = setTimeout(() => { markLost(); source?.close(); connect(); }, 5000);
}
function connect() {
  source = new EventSource('/api/v1/devices/stream');
  const current = source;
  current.addEventListener('devices', event => {
    if (source !== current) return;
    try {
      const data = JSON.parse(event.data);
      if (!validSnapshot(data)) { markLost(); return; }
      latest = data;
      connection.dataset.state = 'live';
      connectionText.textContent = '';
      connection.title = '';
      connection.hidden = true;
      draw(data, true); armWatchdog();
    } catch { markLost(); }
  });
  current.onerror = () => { if (source === current) markLost(); };
  armWatchdog();
}
window.addEventListener('pagehide', () => { if (otaActive) stopOTA(); clearTimeout(watchdog); source?.close(); source = null; closeSettings(); closeDiagnostics(); invalidateJournal(); });
window.addEventListener('pageshow', event => { if (event.persisted && !source) { markLost(); connect(); if (otaActive) enterOTA(); } });
renderRoute(selectedID);
installAdminUI();
if (window.location.pathname === '/ota') enterOTA();
connect();

