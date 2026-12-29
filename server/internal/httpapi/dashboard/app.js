'use strict';
const ids = ['clock-1', 'clock-2', 'clock-3', 'clock-4'];
const cards = new Map();
const selectedID = ids.includes(document.body?.dataset.device) ? document.body.dataset.device : null;
const template = document.getElementById('device-template');
const container = document.getElementById('devices');
const connection = document.getElementById('connection');
const connectionText = document.getElementById('connection-text');
const serverTime = document.getElementById('server-time');
let latest = null;
let source = null;
let watchdog = 0;
for (const id of selectedID ? [selectedID] : ids) {
  const index = ids.indexOf(id);
  const card = template.content.firstElementChild.cloneNode(true);
  const link = card.querySelector('.device-link');
  link.textContent = selectedID ? 'Положение стрелок' : 'Циферблат ' + (index + 1);
  if (!selectedID) link.setAttribute('href', '/devices/' + id);
  container.append(card);
  cards.set(id, {card, status:card.querySelector('.status-text'), reading:card.querySelector('.clock-reading'), note:card.querySelector('.reading-note'), hour:card.querySelector('.hour-hand'), minute:card.querySelector('.minute-hand')});
}
let detail = null;
if (selectedID) {
  const title = 'Циферблат ' + (ids.indexOf(selectedID) + 1);
  document.getElementById('page-title').textContent = title;
  document.title = 'LuchClock — ' + title;
  document.getElementById('nav-' + selectedID).setAttribute('aria-current', 'page');
  for (const id of ['device-nav', 'device-diagnostics', 'device-status-panel', 'device-events']) {
    document.getElementById(id).hidden = false;
  }
  detail = {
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
}
function validSnapshot(data) {
  if (!data || !Array.isArray(data.devices) || data.devices.length !== ids.length ||
      typeof data.server_time !== 'string' || !Number.isFinite(Date.parse(data.server_time)) || !/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}/.test(data.server_time)) return false;
  const seen = new Set();
  for (const d of data.devices) {
    if (!d || !ids.includes(d.id) || seen.has(d.id) || typeof d.online !== 'boolean') return false;
    seen.add(d.id);
    if (d.event_revision !== undefined && (!Number.isSafeInteger(d.event_revision) || d.event_revision < 0)) return false;
    const t = d.telemetry;
    if (t == null) { if (d.online) return false; continue; }
    if (!Number.isInteger(t.raw_angle) || t.raw_angle < 0 || t.raw_angle > 4095 || t.source !== 'simulator' || typeof t.received_at !== 'string' || !Number.isFinite(Date.parse(t.received_at))) return false;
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
function draw(data, live) {
  const states = new Map((data?.devices ?? []).map(d => [d.id,d]));
  for (const [id, view] of cards) {
    const d = states.get(id);
    const t = d?.telemetry;
    const state = live ? (d?.online ? 'online' : 'offline') : (connection.dataset.state === 'lost' ? 'unknown' : 'waiting');
    view.card.dataset.state = state;
    view.status.textContent = {online:'На связи', offline:'Не на связи', unknown:'Связь неизвестна', waiting:'Ожидание'}[state];
    const pos = demoPosition(t);
    view.hour.setAttribute('transform', 'rotate(' + pos.hour + ' 80 80)');
    view.minute.setAttribute('transform', 'rotate(' + pos.minute + ' 80 80)');
    view.reading.textContent = pos.text;
    view.note.textContent = !t ? 'Пример · нет данных' : state === 'online' ? 'Демо' : 'Демо · последнее';
  }
  if (detail) {
    const device = states.get(selectedID);
    drawDiagnostics(device, live);
    if (live && Number.isSafeInteger(device?.event_revision)) refreshJournal(device.event_revision);
  }
  serverTime.textContent = live ? data.server_time.slice(11,19) : '—';
  if (live) serverTime.dateTime = data.server_time; else serverTime.removeAttribute('datetime');
}
function drawDiagnostics(device, live) {
  const t = device?.telemetry;
  const fresh = !!(t && live && device.online);
  detail.raw.textContent = t ? t.raw_angle + ' / 4095' : '—';
  detail.angle.textContent = t ? (t.raw_angle * 360 / 4096).toFixed(1) + '°' : '—';
  detail.source.textContent = t ? 'Симулятор' : '—';
  detail.status.textContent = !t ? 'Нет данных' : fresh ? '' : 'Последние данные';
  detail.status.dataset.stale = String(!!t && !fresh);
  if (t) {
    const date = t.received_at.slice(0,10).split('-').reverse().join('.');
    detail.time.textContent = date + ' ' + t.received_at.slice(11,19);
    detail.time.dateTime = t.received_at;
  } else {
    detail.time.textContent = '—';
    detail.time.removeAttribute('datetime');
  }
}
const eventLabels = {
  link_online: ['Связь установлена', 'info'],
  link_offline: ['Нет телеметрии более 10 с', 'warning']
};
function validJournal(data) {
  return data && Number.isSafeInteger(data.revision) && data.revision >= 0 &&
    Number.isInteger(data.limit) && data.limit >= 1 && data.limit <= 1000 &&
    Array.isArray(data.events) && data.events.length <= data.limit &&
    data.events.every(e => e && Object.hasOwn(eventLabels, e.code) &&
      typeof e.at === 'string' && Number.isFinite(Date.parse(e.at)) && /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}/.test(e.at));
}
async function refreshJournal(revision) {
  if (detail.journalBusy || detail.journalRevision === revision) return;
  const epoch = detail.journalEpoch;
  detail.journalBusy = true;
  try {
    const response = await fetch('/api/v1/devices/' + selectedID + '/events', {cache:'no-store', signal:AbortSignal.timeout(4000)});
    if (!response.ok) throw new Error('HTTP ' + response.status);
    const data = await response.json();
    if (epoch !== detail.journalEpoch) return;
    if (!validJournal(data)) throw new Error('invalid journal');
    const items = data.events.map(event => {
      const row = document.createElement('li');
      const time = document.createElement('time');
      const message = document.createElement('span');
      const [label, level] = eventLabels[event.code];
      time.dateTime = event.at;
      time.textContent = event.at.slice(8,10) + '.' + event.at.slice(5,7) + ' ' + event.at.slice(11,19);
      message.className = 'event-message';
      message.textContent = label;
      row.dataset.level = level;
      row.append(time);
      row.append(message);
      return row;
    });
    detail.journalList.replaceChildren(...items);
    detail.journalList.hidden = items.length === 0;
    detail.journalEmpty.hidden = items.length !== 0;
    detail.journalEmpty.textContent = 'Событий нет';
    detail.journalStatus.textContent = items.length + ' / ' + data.limit + ' · RAM сервера';
    detail.journalRevision = data.revision;
  } catch {
    if (epoch === detail.journalEpoch) detail.journalStatus.textContent = 'Не удалось обновить журнал';
  } finally {
    detail.journalBusy = false;
  }
}
function invalidateJournal() {
  if (!detail) return;
  detail.journalEpoch++;
  detail.journalRevision = null;
  detail.journalStatus.textContent = 'Журнал не обновляется';
}
function markLost() {
  invalidateJournal();
  connection.dataset.state = 'lost';
  connectionText.textContent = 'Поток прерван';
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
      connectionText.textContent = 'Поток подключён';
      draw(data, true); armWatchdog();
    } catch { markLost(); }
  });
  current.onerror = () => { if (source === current) markLost(); };
  armWatchdog();
}
window.addEventListener('pagehide', () => { clearTimeout(watchdog); source?.close(); source = null; invalidateJournal(); });
window.addEventListener('pageshow', event => { if (event.persisted && !source) { markLost(); connect(); } });
draw(null, false);
connect();
