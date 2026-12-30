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
  document.getElementById('limits-open').hidden = !!id || document.body.dataset.auth === 'readonly';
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
    if (t == null) { if (d.online && d.sensor_fault !== true) return false; continue; }
    if (d.sensor_fault) return false;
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
    view.reading.textContent = d?.sensor_fault ? '—' : pos.text;
    view.note.textContent = d?.sensor_fault ? 'Нет данных энкодера' : !t ? 'Пример · нет данных' : state === 'online' ? 'Демо' : 'Демо · последнее';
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
}
function drawDiagnostics(device, live) {
  const t = device?.telemetry;
  const fresh = !!(t && live && device.online);
  detail.raw.textContent = t ? t.raw_angle + ' / 4095' : '—';
  detail.angle.textContent = t ? (t.raw_angle * 360 / 4096).toFixed(1) + '°' : '—';
  detail.source.textContent = t ? 'Симулятор' : '—';
  detail.status.textContent = device?.sensor_fault ? 'Нет данных энкодера' : !t ? 'Нет данных' : fresh ? '' : 'Последние данные';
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
    detail.journalSummary = items.length + ' / ' + data.limit;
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
// A firmware-supplied schema is the only source of settings labels and values.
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
bindDismiss(settings.dialog, closeSettings);
settings.dialog.addEventListener('close', () => { if (!settings.dialog.open) clearSettings(); });

// Limits belong to the server, independently of the read-only firmware schema.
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
  let session = null, busy = false, pendingLimits = false, revision = 0;
  function showState(value) {
    session = value?.authenticated === true && typeof value.username === 'string' ? value.username : null;
    button.textContent = session ? 'Выйти' : 'Войти';
    button.title = session ? 'Администратор: ' + session : 'Вход администратора';
    button.hidden = false;
  }
  async function check() {
    const current = ++revision;
    const resp = await fetch('/api/v1/auth/session', {cache:'no-store',signal:AbortSignal.timeout(4000)});
    if (!resp.ok) throw new Error();
    const value = await resp.json();
    if (current === revision) showState(value);
    return session;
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
  adminAuth = {needsLogin:false, showLogin, expired() { revision++; showState(null); this.needsLogin=true; },
    async requestLimits() {
      if (busy || dialog.open || limits.dialog.open || selectedID) return;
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
  check().catch(()=>{});
}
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
installAdminUI();
connect();

