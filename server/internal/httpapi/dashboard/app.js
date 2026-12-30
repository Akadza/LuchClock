'use strict';
const ids = ['clock-1', 'clock-2', 'clock-3', 'clock-4'];
const cards = new Map();
let selectedID = ids.includes(document.body?.dataset.device) ? document.body.dataset.device : null;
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
  closeSettings();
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
  for (const panel of ['device-nav', 'device-diagnostics', 'device-status-panel', 'device-events']) {
    document.getElementById(panel).hidden = !id;
  }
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
    gear.hidden = !id;
    if (id) gear.addEventListener('click', () => openSettings(deviceID));
    nodes.push(card);
    cards.set(deviceID, {card, status:card.querySelector('.status-text'), reading:card.querySelector('.clock-reading'), note:card.querySelector('.reading-note'), hour:card.querySelector('.hour-hand'), minute:card.querySelector('.minute-hand')});
  }
  container.replaceChildren(...nodes);
  draw(latest, connection.dataset.state === 'live' && latest !== null);
}
function routeID(path) {
  if (path === '/') return null;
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
  if (id === selectedID) return;
  window.history.pushState(null, '', href);
  renderRoute(id);
});
window.addEventListener('popstate', () => {
  const id = routeID(window.location.pathname);
  if (id !== undefined && id !== selectedID) renderRoute(id);
});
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
  if (selectedID) {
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
    detail.journalStatus.textContent = items.length + ' / ' + data.limit;
    detail.journalRevision = data.revision;
  } catch {
    if (epoch === detail.journalEpoch) detail.journalStatus.textContent = 'Не удалось обновить журнал';
  } finally {
    if (epoch === detail.journalEpoch) detail.journalBusy = false;
  }
}
function invalidateJournal() {
  detail.journalEpoch++;
  detail.journalBusy = false;
  detail.journalRevision = null;
  detail.journalStatus.textContent = 'Журнал не обновляется';
}
// A firmware-supplied schema is the only source of settings labels and values.
const settings = {
  dialog: document.getElementById('settings-dialog'),
  close: document.getElementById('settings-close'),
  title: document.getElementById('settings-title'),
  firmware: document.getElementById('settings-firmware'),
  content: document.getElementById('settings-content'),
  message: document.getElementById('settings-message'),
  backdropPressed: false,
  epoch: 0
};
function clearSettings(message = '') {
  settings.epoch++;
  settings.backdropPressed = false;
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
  const keys = new Set();
  for (const group of data.groups) {
    if (!group || !boundedText(group.title, 100) || !Array.isArray(group.fields) || group.fields.length > 128) return false;
    for (const field of group.fields) {
      if (!field || !boundedText(field.key, 100) || keys.has(field.key) ||
          !boundedText(field.label, 150) || (field.unit !== undefined && !boundedText(field.unit, 30))) return false;
      keys.add(field.key);
      if (keys.size > 128) return false;
      const v = field.value;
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
function renderSettings(data) {
  settings.firmware.textContent = 'Прошивка ' + data.firmware_version;
  settings.message.textContent = data.groups.some(g => g.fields.length) ? 'Просмотр параметров' : 'Нет доступных параметров';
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
      value.textContent = text + (field.value !== null && field.unit ? ' ' + field.unit : '');
      row.append(label);
      row.append(value);
      list.append(row);
    }
    section.append(title);
    section.append(list);
    sections.push(section);
  }
  settings.content.replaceChildren(...sections);
}
async function openSettings(id) {
  if (!id || id !== selectedID || settings.dialog.open) return;
  clearSettings('Загрузка…');
  const epoch = settings.epoch;
  settings.title.textContent = 'Настройки · Циферблат ' + (ids.indexOf(id) + 1);
  settings.dialog.showModal();
  try {
    const response = await fetch('/api/v1/devices/' + id + '/settings', {cache:'no-store', signal:AbortSignal.timeout(4000)});
    if (epoch !== settings.epoch || id !== selectedID || !settings.dialog.open) return;
    if (response.status === 503) {
      settings.message.textContent = 'Контроллер пока не предоставил настройки';
      return;
    }
    if (!response.ok) throw new Error('HTTP ' + response.status);
    const data = await response.json();
    if (epoch !== settings.epoch || id !== selectedID || !settings.dialog.open) return;
    if (!validSettings(data, id)) throw new Error('invalid settings');
    renderSettings(data);
  } catch {
    if (epoch === settings.epoch && settings.dialog.open) settings.message.textContent = 'Не удалось получить настройки';
  }
}
settings.close.addEventListener('click', closeSettings);
// Native modal dialogs retarget backdrop pointer events to the dialog itself.
// Check viewport coordinates too, and require the gesture to start outside.
function isSettingsBackdrop(event) {
  if (!settings.dialog.open || event.target !== settings.dialog) return false;
  const {left, top, right, bottom} = settings.dialog.getBoundingClientRect();
  return event.clientX < left || event.clientX >= right || event.clientY < top || event.clientY >= bottom;
}
settings.dialog.addEventListener('pointerdown', event => {
  settings.backdropPressed = event.button === 0 && isSettingsBackdrop(event);
});
settings.dialog.addEventListener('pointercancel', () => { settings.backdropPressed = false; });
settings.dialog.addEventListener('click', event => {
  const dismiss = settings.backdropPressed && event.button === 0 && isSettingsBackdrop(event);
  settings.backdropPressed = false;
  if (dismiss) closeSettings();
});
settings.dialog.addEventListener('close', () => { if (!settings.dialog.open) clearSettings(); });
function markLost() {
  if (settings.dialog.open) clearSettings('Связь потеряна. Откройте настройки после восстановления.');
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
window.addEventListener('pagehide', () => { clearTimeout(watchdog); source?.close(); source = null; closeSettings(); invalidateJournal(); });
window.addEventListener('pageshow', event => { if (event.persisted && !source) { markLost(); connect(); } });
renderRoute(selectedID);
connect();

