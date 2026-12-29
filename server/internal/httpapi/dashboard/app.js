'use strict';
const ids = ['clock-1', 'clock-2', 'clock-3', 'clock-4'];
const cards = new Map();
const template = document.getElementById('device-template');
const container = document.getElementById('devices');
const connection = document.getElementById('connection');
const connectionText = document.getElementById('connection-text');
const onlineCount = document.getElementById('online-count');
const lastFrame = document.getElementById('last-frame');
const clockFormat = new Intl.DateTimeFormat('ru-RU', {hour:'2-digit', minute:'2-digit', second:'2-digit', hourCycle:'h23'});
let latest = null;
let source = null;
let watchdog = 0;
for (const [index, id] of ids.entries()) {
  const card = template.content.firstElementChild.cloneNode(true);
  card.querySelector('.device-title').textContent = 'Циферблат ' + (index + 1);
  card.querySelector('.device-id').textContent = id;
  container.append(card);
  cards.set(id, {card, status:card.querySelector('.status-text'), angle:card.querySelector('.angle'), raw:card.querySelector('.raw'), note:card.querySelector('.reading-note'), received:card.querySelector('.received')});
}
function validSnapshot(data) {
  if (!data || !Array.isArray(data.devices) || data.devices.length !== ids.length) return false;
  const seen = new Set();
  for (const d of data.devices) {
    if (!d || !cards.has(d.id) || seen.has(d.id) || typeof d.online !== 'boolean') return false;
    seen.add(d.id);
    const t = d.telemetry;
    if (t == null) { if (d.online) return false; continue; }
    if (!Number.isInteger(t.raw_angle) || t.raw_angle < 0 || t.raw_angle > 4095 || t.source !== 'simulator' || typeof t.received_at !== 'string' || !Number.isFinite(Date.parse(t.received_at))) return false;
  }
  return true;
}
function formatTime(date) { return clockFormat.format(date); }
function draw(data, live) {
  let online = 0;
  const states = new Map((data?.devices ?? []).map(d => [d.id,d]));
  for (const [id, view] of cards) {
    const d = states.get(id);
    const t = d?.telemetry;
    const state = live ? (d?.online ? 'online' : 'offline') : (connection.dataset.state === 'lost' ? 'unknown' : 'waiting');
    if (state === 'online') online++;
    view.card.dataset.state = state;
    view.status.textContent = {online:'На связи', offline:'Не на связи', unknown:'Связь неизвестна', waiting:'Ожидание'}[state];
    view.card.classList.toggle('has-sample', !!t);
    const angle = t ? t.raw_angle * 360 / 4096 : 0;
    view.card.style.setProperty('--angle', angle + 'deg');
    view.angle.replaceChildren(document.createTextNode(t ? angle.toFixed(1) : '—'));
    const unit = document.createElement('span'); unit.textContent = '°'; view.angle.append(unit);
    view.raw.textContent = (t ? t.raw_angle : '—') + ' / 4095';
    view.note.textContent = !t ? 'Нет показаний' : state === 'online' ? 'Симулятор' : 'Последнее показание';
    view.received.textContent = t ? formatTime(new Date(t.received_at)) : '—';
    if (t) view.received.dateTime = t.received_at; else view.received.removeAttribute('datetime');
  }
  onlineCount.replaceChildren(document.createTextNode(live ? online + ' ' : '— '));
  const total = document.createElement('span'); total.textContent = '/ 4'; onlineCount.append(total);
}
function markLost() {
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
      const now = new Date(); lastFrame.textContent = formatTime(now); lastFrame.dateTime = now.toISOString();
      draw(data, true); armWatchdog();
    } catch { markLost(); }
  });
  current.onerror = () => { if (source === current) markLost(); };
  armWatchdog();
}
window.addEventListener('pagehide', () => { clearTimeout(watchdog); source?.close(); source = null; });
window.addEventListener('pageshow', event => { if (event.persisted && !source) { markLost(); connect(); } });
draw(null, false);
connect();
