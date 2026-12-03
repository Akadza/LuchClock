
#pragma once
#include <Arduino.h>
#include "../../config.h"

// Страница хранится во flash, а не занимает оперативную память.
static const char WEB_UI[] PROGMEM = R"LUCHHTML(
<!DOCTYPE html>
<html lang="ru">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
)LUCHHTML"
#if HTTP_ASYNC_WS_PROBE
R"LUCHHTML(<meta name="luchclock-ws-probe" content="enabled">)LUCHHTML"
#endif
R"LUCHHTML(
<title>LuchClock — Башенные часы</title>
<style>
:root {
  color-scheme: dark;
  --bg:#101318; --panel:#191f27; --line:#303843;
  --text:#f0f3f8; --muted:#aab6c4; --green:#65d6a6;
  --yellow:#f1c46c; --red:#f27c80; --blue:#91b9ef;
}
* {box-sizing:border-box}
body {
  margin:0; background:var(--bg); color:var(--text);
  font-family:system-ui,-apple-system,"Segoe UI",sans-serif;
}
main {max-width:1000px;margin:auto;padding:18px 18px 22px}
header,.between {display:flex;justify-content:space-between;align-items:center;gap:12px}
header {margin-bottom:12px}
h1 {font-size:22px;font-weight:600;letter-spacing:.04em;margin:0 0 4px}
h2 {font-size:14px;font-weight:600;margin:0}
small,.muted {color:var(--muted)}
.card {
  background:var(--panel);border:1px solid var(--line);
  border-radius:11px;padding:18px;margin-bottom:10px;
}
.pill {
  padding:7px 11px;border-radius:25px;background:#28382f;
  color:#a6f0d0;font-size:12px;font-weight:600;
  border:1px solid #39775c;
}
.time-grid {display:grid;grid-template-columns:1fr 1fr;gap:15px}
.time {font-size:clamp(24px,5vw,37px);font-weight:700;letter-spacing:1px}
.label {color:var(--muted);font-size:12px;margin-bottom:7px}
.status-grid {display:grid;grid-template-columns:repeat(4,1fr);gap:10px;margin-top:12px}
.status {
  background:#222b35;border-radius:11px;padding:12px;
  min-height:65px;
}
.status .name {font-size:12px;color:var(--muted);margin-bottom:9px}
.status .value {font-size:13px;font-weight:600}
.ok {color:var(--green)}
.warn {color:var(--yellow)}
.bad {color:var(--red)}
.section-title {margin-bottom:12px}
.mode-heading {display:flex;align-items:center;gap:12px;flex-wrap:wrap}
.mode {display:flex;gap:4px;padding:4px;background:#111720;border:1px solid var(--line);border-radius:11px}
button {
  border:1px solid var(--line);background:#2a3443;
  color:var(--text);padding:9px 13px;border-radius:8px;
  font:inherit;font-size:13px;cursor:pointer;
}
button.active {background:#294966;border-color:#426b91}
.controls button.running {background:#1b5145;border-color:#65d6a6;color:#fff;box-shadow:0 0 0 1px #65d6a6}
.controls button.running:disabled {background:#1b5145!important;border-color:#65d6a6!important;color:#fff!important;box-shadow:0 0 0 1px #65d6a6}
#commandInfo {min-height:26px}
#modeState {display:block;margin-top:6px;color:var(--muted);font-size:12px}
#autoPanel {text-align:center}
#controlArea {transition:background-color .2s ease}
#transitionTrack {height:5px;background:#293545;border-radius:20px;overflow:hidden;margin:10px auto 2px;max-width:440px}
#transitionBar {height:100%;width:100%;background:var(--blue);transition:width .1s linear}
#manualProgress {max-width:440px;margin:auto}
#manualProgress[hidden],#autoProgress[hidden] {display:none!important}
#autoPanel,#manualPanel {animation:modeFade .2s ease}
@keyframes modeFade {from {opacity:.3;transform:translateY(4px)} to {opacity:1;transform:translateY(0)}}
button:disabled {opacity:1;cursor:not-allowed;background:#151b23!important;border-color:#333c48!important;color:#677586!important;box-shadow:inset 0 0 0 1px #202833}
button:active:not(:disabled) {transform:scale(.98)}
.controls {display:grid;grid-template-columns:1fr 1fr;gap:9px;margin:15px auto 0;max-width:560px}
.stop {background:#572c35;border-color:#b75a68;color:#fff;font-weight:700}
.info {
  padding:12px;background:#222b35;border-radius:10px;
  font-size:13px;color:var(--muted);margin-top:10px;
}
.diag {display:grid;grid-template-columns:1fr 1fr;gap:8px}
.diag-item {
  background:#222b35;border-radius:9px;padding:11px 13px;
}
.diag-item .label {color:#d3dce7;font-weight:500}
.diag-item .value {margin-top:6px;font-size:13px;color:var(--text)}
.log {
  max-height:220px;overflow-y:auto;min-height:0;
  padding-right:14px;
  scrollbar-width:thin;
  scrollbar-color:#64758a #222b35;
}
.log::-webkit-scrollbar {width:8px}
.log::-webkit-scrollbar-track {background:#222b35;border-radius:8px}
.log::-webkit-scrollbar-thumb {background:#64758a;border-radius:8px;border:2px solid #222b35}
.log::-webkit-scrollbar-thumb:hover {background:#8495aa}
.event {display:flex;align-items:baseline;justify-content:space-between;gap:16px;padding:10px 0;border-bottom:1px solid var(--line)}
.event:last-child {border:0}
.event .when {color:var(--muted);font-size:13px;white-space:nowrap;order:-1;min-width:155px}
[hidden] {display:none !important}
.mode button {border:0;background:transparent}
.mode button.active {background:#294966}
#autoInfo {display:none}
#controlArea {min-height:112px;display:flex;align-items:center;border-top:1px solid var(--line);margin-top:8px;padding-top:12px}
#autoPanel,#manualPanel {width:100%}
#manualPanel .controls {margin-top:0}
#manualPanel .info {display:block}
#autoPanel {font-size:12px;color:var(--muted)}
#manualPanel .info {background:transparent;padding:8px 0 0;color:var(--text);text-align:center}
@media (min-width:800px) and (min-height:650px) {
  main {height:100dvh;display:flex;flex-direction:column;overflow:hidden}
  header {flex:none}
  .card {flex:none;margin-bottom:10px;padding:14px 18px}
  .card:first-of-type .status {min-height:54px;padding:9px 11px}
  .card:first-of-type .status .name {margin-bottom:4px}
  .card:nth-of-type(3) .diag-item {padding:9px 11px}
  .card:nth-of-type(3) .diag-item .value {margin-top:3px}
  .card:last-of-type {flex:1;min-height:105px;display:flex;flex-direction:column}
  .card:last-of-type .log {flex:1;max-height:none}
  .event {padding:7px 0}
  footer {flex:none;margin-top:0}
}
footer {text-align:center;color:var(--muted);font-size:12px;margin-top:18px}
@media(max-width:600px) {
  .card {padding:15px}
  .status-grid {grid-template-columns:1fr 1fr}
  .diag {grid-template-columns:1fr}
  .between {align-items:flex-start;flex-direction:column}
  .mode {width:100%}
  .mode-heading {gap:5px}
  .mode button {flex:1}
  .controls button {padding:11px 5px}
  .event {display:block}
  .event .when {display:block;margin-bottom:5px}
}

/* Unslop polish: precise instrument panel, quiet surfaces, 4px rhythm. */
:root {--bg:#111418;--panel:#1a1e23;--line:#30363d;--text:#eef0f2;--muted:#aab2bb;--green:#70c9a0;--yellow:#e4bc72;--red:#eb8588;--blue:#9ebcda;--raised:#242a30}
body {line-height:1.45}
main {max-width:1120px;padding:24px 24px 32px}
header {margin-bottom:20px}
h1 {font-size:24px;font-weight:500;letter-spacing:0;line-height:1.2}
h2 {font-size:15px;font-weight:500}
.card {background:var(--panel);border:1px solid var(--line);border-radius:14px;padding:20px 24px;margin-bottom:16px}
.pill {border:1px solid var(--line);border-radius:8px;background:var(--raised);color:var(--text);font-weight:500;padding:6px 10px}
.time-grid {gap:24px}
.time {font-size:clamp(28px,5vw,40px);font-weight:500;letter-spacing:0;font-variant-numeric:tabular-nums;line-height:1.25}
.label {font-size:13px;margin-bottom:8px}
.section-title {margin-bottom:16px}
.mode {background:var(--bg);border-radius:10px}
button {background:var(--raised);border-color:var(--line);padding:10px 16px;border-radius:8px;font-size:14px;min-height:40px;transition:background-color .16s ease,border-color .16s ease,color .16s ease}
button:hover:not(:disabled) {background:#303840}
button:focus-visible {outline:2px solid var(--blue);outline-offset:3px}
.mode button.active {background:#39434e;color:var(--text)}
.controls button.running,.controls button.running:disabled {background:#25453a!important;border-color:#527d68!important;color:#eaf7f0!important;box-shadow:none}
button:disabled {background:#1b2026!important;border-color:#30363d!important;color:#89939f!important;box-shadow:none}
.stop {background:#553035;border-color:#875158;color:#fff;font-weight:500}
.stop:hover:not(:disabled) {background:#683a40}
#controlArea {min-height:120px;margin-top:12px;padding-top:16px}
#autoPanel {font-size:14px}
#modeState {font-size:13px;margin-top:8px}
.controls {gap:12px}
.diag {gap:12px}
.diag-item {background:var(--raised);border:1px solid #343b43;border-radius:10px;padding:16px}
.diag-item .label {color:var(--muted);font-weight:400;margin-bottom:4px}
.diag-item .value {margin-top:4px;font-size:14px;overflow-wrap:anywhere;font-variant-numeric:tabular-nums}
.log {scrollbar-color:#697580 var(--raised)}
.event {gap:20px;padding:12px 0}
.event .when {font-variant-numeric:tabular-nums;font-size:12px;min-width:156px}
footer {margin-top:16px;font-variant-numeric:tabular-nums}
@media (min-width:800px) and (min-height:650px) {
 main {height:auto;min-height:100dvh;display:block;overflow:visible}
 .card {padding:20px 24px;margin-bottom:16px}
 .card:last-of-type {display:block;min-height:0}
 .card:last-of-type .log {max-height:240px}
 .event {padding:12px 0}
}
@media (max-width:600px) {
 main {padding:16px}
 header {gap:8px;margin-bottom:16px}
 h1 {font-size:21px}
 .card {padding:16px;margin-bottom:12px}
 .time-grid {gap:12px}
 .time {font-size:clamp(24px,6vw,34px)}
 .diag-item {padding:12px}
 .controls {gap:8px}
 .controls button {min-height:44px}
 .pill {font-size:11px;padding:6px 8px}
}
@media (prefers-reduced-motion:reduce) {
 #autoPanel,#manualPanel {animation:none}
 button,#controlArea,#transitionBar {transition:none}
}

/* Desktop instrument console: fit the viewport, scroll events only. */
main {max-width:1024px}
.pill.ok {color:var(--green);border-color:#38624f;background:#20352c}
.pill.warn {color:var(--yellow);border-color:#695535;background:#352c20}
.pill.bad {color:var(--red);border-color:#714044;background:#39252a}
.event {justify-content:flex-start;align-items:baseline;gap:16px}
.event .when {order:0;flex:0 0 152px;min-width:0}
.event > div:first-child {order:1;flex:1;min-width:0;text-align:left}
@media (min-width:800px) and (min-height:650px) {
 main {height:100dvh;min-height:0;display:flex;flex-direction:column;overflow:hidden;padding-top:16px;padding-bottom:12px}
 header {flex:none;margin-bottom:12px}
 .card {flex:none;margin-bottom:12px;padding:14px 20px}
 .card:first-of-type .time {font-size:clamp(28px,4vh,36px)}
 .card:first-of-type .time-grid {gap:16px}
 .section-title {margin-bottom:10px}
 #controlArea {min-height:82px;margin-top:8px;padding-top:8px}
 #autoPanel {padding:4px 0}
 #modeState {margin-top:4px}
 .diag {gap:8px}
 .diag-item {padding:10px 12px}
 .diag-item .label {margin-bottom:2px}
 .diag-item .value {margin-top:2px}
 .card:last-of-type {flex:1;min-height:100px;display:flex;flex-direction:column}
 .card:last-of-type .log {flex:1;min-height:0;max-height:none}
 .event {padding:8px 0}
 footer {flex:none;margin-top:0;font-size:11px}
}
@media (min-width:800px) and (max-height:750px) {
 main {padding-top:10px;padding-bottom:8px}
 header {margin-bottom:8px}
 .card {margin-bottom:8px;padding:10px 16px}
 #controlArea {min-height:66px}
 .diag-item {padding:8px 10px}
 .card:last-of-type {min-height:80px}
 .event {padding:6px 0}
}
@media (max-width:600px) {
 .event .when {display:block;flex:none}
 .event > div:first-child {display:block}
}

/* Stable event columns, including relative time before NTP sync. */
.event {display:grid;grid-template-columns:minmax(0,184px) minmax(0,1fr);gap:16px;align-items:start;justify-content:initial}
.event .when {grid-column:1;grid-row:1;order:initial;min-width:0;max-width:100%;white-space:normal;overflow-wrap:anywhere;line-height:1.5}
.event > div:first-child {grid-column:2;grid-row:1;order:initial;min-width:0;overflow-wrap:anywhere;text-align:left;line-height:1.5}
@media (max-width:600px) {
 .event {grid-template-columns:minmax(0,1fr);gap:4px}
 .event .when {grid-column:1;grid-row:1;margin:0}
 .event > div:first-child {grid-column:1;grid-row:2}
}
/* Independent settings dialog with its own scroll; page stays compact. */
.header-actions{display:flex;align-items:stretch;gap:10px}
.header-actions .gear-button{display:flex;align-items:center;justify-content:center;font-size:18px;width:34px;height:auto;min-height:0;padding:0;line-height:1;border-radius:8px;flex:none;align-self:stretch}
.off-note{font-size:13px;color:var(--muted);margin:6px 0 0;background:none;border:0;padding:0}
body.modal-open{overflow:hidden}
.settings-overlay[hidden]{display:none!important}
.settings-overlay{position:fixed;inset:0;z-index:1000;background:rgba(0,0,0,.76);display:flex;align-items:center;justify-content:center;padding:16px}
.settings-dialog{width:min(740px,100%);max-height:min(92dvh,900px);background:var(--panel);border:1px solid var(--line);border-radius:14px;display:flex;flex-direction:column;min-height:0;box-shadow:0 24px 70px rgba(0,0,0,.45)}
.settings-heading{padding:16px 20px;border-bottom:1px solid var(--line);flex-direction:row;align-items:center}
.settings-scroll{overflow-y:auto;overscroll-behavior:contain;min-height:0;padding:18px 20px;flex:1}
.settings-footer{border-top:1px solid var(--line);padding:14px 20px;display:flex;align-items:center;justify-content:space-between;gap:10px;flex-wrap:wrap}
.settings-footer>div{display:flex;gap:8px}
#settingsFields input{max-width:100%}
@media(max-width:600px){.settings-overlay{padding:8px}.settings-dialog{max-height:96dvh}.settings-heading{flex-direction:row}.settings-scroll{padding:12px}.settings-footer{padding:12px}}
/* Subtle severity colors and settings actions. */
.save-button:not(:disabled){background:#284b3b;border-color:#44745a;color:#d6f2e2}
.save-button:hover:not(:disabled){background:#315a46}
.event-warning > div:first-child{color:#d8b574}
.event-critical > div:first-child{color:#d78b8d}
.event-symbol{display:inline-block;margin-right:9px;font-size:14px}
#runBar{transition:width .16s linear}
.mode-card{position:relative}
.fault-actions[hidden]{display:none!important}
.fault-actions{position:absolute;left:50%;bottom:10px;transform:translateX(-50%);display:flex;justify-content:center;z-index:2}
.fault-reset{font-size:12px;padding:6px 12px;background:#4c3034;border-color:#865155;color:#f1d7d9}
.fault-reset:hover{background:#624044}
.calibration-box{margin-top:14px;border-top:1px solid var(--line);padding-top:12px}
.calibration-box .between{align-items:center;gap:8px;flex-wrap:wrap}
.calibration-help{font-size:12px;color:var(--muted);line-height:1.5;margin:8px 0}
.calibration-actions{display:flex;gap:8px;flex-wrap:wrap}
.calibration-actions button{font-size:12px;padding:7px 12px}
#calibrationMessage{display:block;margin-top:8px;color:var(--muted)}
.mode button.active,.mode button.active:disabled {background:#294966!important;border-color:#75a9d5!important;color:#e4f2ff!important;box-shadow:inset 0 0 0 1px #75a9d5!important}
</style>
</head>
<body>
<main>
<header>
  <div>
    <h1>Башенные часы</h1>
    <small><span id="deviceName">LuchClock1</span> · ESP8266</small>
  </div>
  <div class="header-actions"><span class="pill" id="overall" role="status" aria-live="polite">Загрузка...</span><button id="settingsButton" class="gear-button" title="Настройки" aria-label="Настройки" onclick="toggleSettings()">⚙</button></div>
</header>

<section class="card">
  <div class="time-grid">
    <div>
      <div class="label">Точное время</div>
      <div class="time" id="time">--:--:--</div>
    </div>
    <div>
      <div class="label">Положение стрелок</div>
      <div class="time" id="hands">--:--</div>
    </div>
  </div>
  <div class="status-grid" hidden>
    <div class="status">
      <div class="name">Wi-Fi</div>
      <div class="value" id="wifi">Проверка</div>
    </div>
    <div class="status">
      <div class="name">NTP</div>
      <div class="value" id="ntp">Не настроен</div>
    </div>
    <div class="status">
      <div class="name">Энкодер</div>
      <div class="value" id="sensor">Не подключён</div>
    </div>
    <div class="status">
      <div class="name">Код энкодера</div>
      <div class="value" id="magnet">Нет данных</div>
    </div>
  </div>
</section>

<section class="card mode-card">
  <div class="between section-title">
    <div class="mode-heading"><h2>Режим работы</h2><small id="modeHint">Автоматический · ожидание времени</small></div>
    <div class="mode">
      <button id="offBtn" onclick="setMode('off')">Выключен</button>
      <button id="autoBtn" onclick="setMode('auto')">Автоматический</button>
      <button id="manualBtn" onclick="setMode('manual')">Ручной</button>
    </div>
  </div>
  <div id="controlArea"><div id="offPanel"><strong>Двигатель отключён</strong><p class="off-note">Для работы выберите режим.</p></div>
  <div id="autoPanel" hidden><strong id="autoStatus">Ожидание состояния</strong><span id="modeState">Автоматическое движение пока не реализовано</span><span id="motorStatus" hidden>Остановлен</span>
  <div id="autoProgress" hidden><div id="transitionTrack"><div id="autoBar" style="height:100%;width:100%;background:var(--blue);transition:width .1s linear"></div></div></div></div>
  <div id="manualPanel" hidden>
    <div class="controls">
      <button id="backwardBtn" hidden disabled>← Назад</button>
      <button id="stopBtn" class="stop" onclick="sendMotorCommand('stop')">■ Стоп</button>
      <button id="forwardBtn" onclick="sendMotorCommand('forward')">Вперёд →</button>
    </div>
    <div id="runProgress" hidden style="max-width:440px;margin:10px auto"><div class="between"><small>Работа двигателя</small><small id="runTimer">00:00 / 15:00</small></div><div id="transitionTrack"><div id="runBar" style="height:100%;width:0;background:var(--green)"></div></div></div><div id="manualProgress" hidden><div id="transitionTrack"><div id="manualBar" style="height:100%;width:100%;background:var(--blue);transition:width .1s linear"></div></div></div>
    <div class="info" id="commandInfo">
      Тестовый выход D5 / GPIO14: вперёд — 3,3 В, стоп — 0 В.
    </div>
    
  </div>
  </div>
  <div id="faultActions" hidden class="fault-actions"><button id="resetFaultBtn" class="fault-reset" onclick="resetFault()">Сбросить аварию</button></div>
</section>

<section class="card">
  <div class="between section-title">
    <h2>Диагностика</h2>
    <small id="diagSummary">Получение состояния...</small>
  </div>
  <div class="diag">
    <div class="diag-item">
      <div class="label">Подключение Wi-Fi</div>
      <div class="value" id="wifiDetail">—</div>
    </div>
    <div class="diag-item">
      <div class="label">Синхронизация NTP</div>
      <div class="value" id="ntpDetail">—</div>
    </div>
    <div class="diag-item">
      <div class="label">Связь с энкодером</div>
      <div class="value" id="sensorDetail">—</div>
    </div>
    <div class="diag-item">
      <div class="label">Сырой код</div>
      <div class="value" id="magnetDetail">—</div>
    </div>
  </div>
</section>

<section class="card">
  <div class="between section-title">
    <h2>Журнал событий</h2>
    <small>История работы контроллера</small>
  </div>
  <div class="log" id="log">
    <small>Загрузка журнала...</small>
  </div>
</section>

<footer>
  LuchClock <span id="firmwareVersion">—</span> · Тестовый режим ·
  Время работы: <span id="uptime">—</span>
</footer>
</main>
<div id="settingsModal" class="settings-overlay" hidden onclick="if(event.target===this)toggleSettings()">
 <section class="settings-dialog" role="dialog" aria-modal="true" aria-labelledby="settingsTitle">
  <div class="between settings-heading"><h2 id="settingsTitle">Настройки контроллера</h2><button type="button" onclick="toggleSettings()" aria-label="Закрыть настройки">✕</button></div>
  <div class="settings-scroll"><div id="settingsPanel"><div id="settingsFields" class="diag"></div><div class="info">«Применить» — до перезапуска, «Сохранить» — с сохранением после перезапуска. Изменять можно только при остановленном двигателе.</div><div class="calibration-box"><div class="between"><strong>Положение часовой стрелки</strong><small id="clockHourState">Нет свежих данных</small></div><p class="calibration-help">Задайте фактический час на циферблате. Минуты определяются энкодером. Доступно при остановленном приводе в выключенном и ручном режимах. Час хранится в RAM.</p><div class="calibration-actions"><select id="clockHourSelect" aria-label="Час на циферблате" onchange="clockHourDraft=true;updateManualButtons(lastMotorState,lastMotorWait)" disabled style="background:var(--raised);color:var(--text);border:1px solid var(--line);padding:8px;border-radius:8px"><option value="">—</option><option value="0">12</option><option value="1">1</option><option value="2">2</option><option value="3">3</option><option value="4">4</option><option value="5">5</option><option value="6">6</option><option value="7">7</option><option value="8">8</option><option value="9">9</option><option value="10">10</option><option value="11">11</option></select><button id="setClockHourBtn" class="save-button" onclick="setClockHour()" disabled>Задать час</button></div><small id="clockHourMessage"></small></div><div class="calibration-box"><div class="between"><strong>Калибровка энкодера</strong><small id="calibrationState">Проверка...</small></div><p class="calibration-help">Установите минутную стрелку на текущее время NTP. Калибровка сохраняется автоматически. Доступно в выключенном и ручном режимах при остановленном двигателе. Перед сменой минуты кнопка временно блокируется.</p><div class="calibration-actions"><button id="calibrationBtn" class="save-button" onclick="runCalibration()" disabled>Откалибровать</button></div><small id="calibrationMessage"></small></div></div></div>
  <div class="settings-footer"><small id="settingsMessage"></small><div><button id="applySettingsBtn" onclick="submitSettings('apply')" disabled>Применить</button> <button id="saveSettingsBtn" class="save-button" onclick="submitSettings('save')" disabled>Сохранить</button></div></div>
 </section>
</div>

<script>
const $ = id => document.getElementById(id);
let currentMode = '';
let modeRequestPending = false;
let lastLogSignature = '';
let refreshPending = false;
let lastLogRevision=null;
let lastLogAt=-Infinity;
let logRetryAt=0;
let settingsLoading=false;
let commandPending = false;
let lastMotorState = 'stopped';
let motorPermissions = {can_forward:false,can_reverse:false,can_stop:true};
let statusFailures = 0;
let statusKnown = false;
let clockHourDraft=false;
function syncClockHourSelect(s,reset=false){
  if(reset)clockHourDraft=false;
  if(!clockHourDraft)$('clockHourSelect').value=s?.clock_hour_known===true && Number.isInteger(s.clock_hour) && s.clock_hour>=0 && s.clock_hour<12?String(s.clock_hour):'';
}
let modeSwitchUntil = 0;
let lastStatusAt = 0;
let clockBase=0, clockAt=0, clockValid=false;
function tickClock(){
 if(!clockValid)return;
 const sec=Math.floor((clockBase+performance.now()-clockAt)/1000)%86400;
 const pad=n=>String(n).padStart(2,'0');
 text('time',pad(Math.floor(sec/3600))+':'+pad(Math.floor(sec/60)%60)+':'+pad(sec%60));
}
let lastMotorWait = 0;
let lastModeWait = 0;
let lastStatus = null;
let pendingAction = '';
let commandLockUntil = 0;

function formatUptime(seconds) {
  const n = Math.max(0, Number(seconds) || 0);
  const h = Math.floor(n / 3600);
  const m = Math.floor((n % 3600) / 60);
  const sec = Math.floor(n % 60);
  return (h ? h + ' ч ' : '') + m + ' мин ' + sec + ' с';
}
function text(id, value, css) {
  const el = $(id);
  if (!el) return;
  if (el.textContent !== String(value)) el.textContent = value;
  if (css && el.className !== css) el.className = css;
}

function renderStatus(s) {
  clockValid=!!s.ntp_synced && Number.isFinite(s.clock_ms);
  if(clockValid){const now=performance.now();const predicted=(clockBase+now-clockAt)%86400000;const delta=((s.clock_ms-predicted+129600000)%86400000)-43200000;if(!clockAt || Math.abs(delta)>250){clockBase=s.clock_ms;clockAt=now;}tickClock();}else{clockAt=0;}
  text('calibrationBtn',s.calibration_current?'Откалибровано':'Откалибровать');
  text('firmwareVersion','v'+s.version);
  text('clockHourState',s.clock_hour_known?'Текущий час: '+(s.clock_hour===0?12:s.clock_hour):'Час не задан');
  syncClockHourSelect(s);
  text('deviceName',s.device || 'LuchClock1');
  const calAllowed=s.calibration_allowed===true;
  $('calibrationBtn').disabled=!calAllowed || calibrationBusy || settingsBusy;
  $('calibrationBtn').title=calAllowed?'Откалибровать и сохранить':'Калибровка недоступна';
  text('calibrationState',s.calibration_saved?'Сохранено · смещение '+s.calibration_signed_offset:'Не откалиброван');
  if (!modeRequestPending && currentMode !== s.mode) showMode(s.mode);

  text(
    'wifi',
    s.wifi ? 'Подключён' : 'Нет связи',
    'value ' + (s.wifi ? 'ok' : 'bad')
  );

  text(
    'wifiDetail',
    s.wifi ? 'Подключено · ' + s.ip : 'Отключено'
  );

  if (!s.ntp_synced) {
    text('time', '--:--:--');
    text('ntp', 'Ожидание', 'value warn');
    text('ntpDetail', 'Ожидание первой синхронизации');
  } else {
    if(!clockValid)text('time', s.time_local || '--:--:--');

  if (s.ntp_recent) {
      text('ntp', 'Синхронизировано', 'value ok');

      text(
        'ntpDetail',
        'Последняя синхронизация: ' + s.last_ntp_sync
      );
    } else {
      text('ntp', 'Устаревшая синхронизация', 'value warn');

      text(
        'ntpDetail',
        'Последняя синхронизация: ' + s.last_ntp_sync +
        ' · требуется проверка NTP'
      );
    }
  }

  // Physical 12-hour dial; never infer the hour from NTP or an unknown coordinate.
  const minuteKnown=s.encoder_valid && Number.isInteger(s.encoder_minutes) && s.encoder_minutes>=0 && s.encoder_minutes<60;
  const hourKnown=minuteKnown && s.clock_hour_known===true && Number.isInteger(s.clock_hour) && s.clock_hour>=0 && s.clock_hour<12;
  const handsHour=hourKnown?String(s.clock_hour===0?12:s.clock_hour).padStart(2,'0'):'--';
  text('hands',handsHour+':'+(minuteKnown?String(s.encoder_minutes).padStart(2,'0'):'--'));

  text('sensor', s.encoder_connected ? (s.encoder_type==='as5600'?'AS5600':'ACE-128') : (s.encoder_type==='conflict'?'Конфликт датчиков':'Не найден'), 'value ' + (s.encoder_connected ? 'ok' : 'warn'));
  text('sensorDetail', s.encoder_connected ? 'I²C адрес 0x' + Number(s.encoder_address).toString(16).toUpperCase() : 'Нет ответа на I²C (D1/D2)');
  text('magnet', s.encoder_valid ? 'Позиция ' + s.encoder_position + (s.encoder_healthy?'':' · проверка') : 'Нет данных', 'value ' + (s.encoder_healthy ? 'ok' : 'warn'));
  const magnetLabels={ok:'Магнит OK',missing:'Магнит отсутствует',weak:'Слабое поле',strong:'Сильное поле',read_error:'Ошибка чтения',checking:'Проверка'};
  text('magnetDetail', s.encoder_connected ? (s.encoder_raw>=0?s.encoder_raw:'—') + ' · Позиция: ' + (s.encoder_valid?s.encoder_raw_position+'/'+(s.encoder_resolution-1):'—') + ' · Смещение: ' + (s.calibration_signed_offset>0?'+':'') + s.calibration_signed_offset : 'Датчик не найден');
  if(s.encoder_type==='as5600')$('sensorDetail').textContent += ' · '+(magnetLabels[s.encoder_magnet_state]||'Нет данных');

  text('uptime', formatUptime(s.uptime_seconds));
  lastStatus = s;
  lastStatusAt = performance.now();
  statusKnown = true;
  updateSettingsButtons();
  const motorLabels = {stopped:'Остановлен',forward:'Вперёд',reverse:'Назад',waiting:'Остановка · защитная пауза',fault:'Ошибка привода'};
  text('motorStatus', motorLabels[s.motor_state] || 'Неизвестно');
  lastMotorState = s.motor_state || 'stopped';
  motorPermissions = {can_forward:!!s.can_forward,can_reverse:!!s.can_reverse,can_stop:!!s.can_stop};
  lastMotorWait = s.motor_wait_ms || 0;
  lastModeWait = s.mode_wait_ms || 0;
  // Ответ API является единственным источником истины.
  if (pendingAction && ((pendingAction === 'stop' && s.motor_state !== 'forward' && s.motor_state !== 'reverse') ||
      (pendingAction === 'forward' && s.motor_state === 'forward') ||
      (pendingAction === 'backward' && s.motor_state === 'reverse'))) pendingAction = '';
  updateProgress();
  if (s.motor_state === 'waiting') text('motorStatus', 'Остановка · ' + Math.ceil(s.motor_wait_ms / 1000) + ' с');
  $('faultActions').hidden = !s.show_fault_reset;
  updateManualButtons(lastMotorState,lastMotorWait);
  if (s.mode === 'auto') {
    text('autoStatus', s.mode_transition ? 'Остановка · защитная пауза' :
      s.auto_ready ? 'Контроллер готов' : 'Автоматический режим не готов');
    text('modeState', s.mode_transition ? 'Ожидание ' + Math.ceil(s.mode_wait_ms / 1000) + ' с · запуск запрещён' :
      s.auto_ready ? 'Автоматическое движение пока не реализовано' : (!s.ntp_recent ? 'NTP устарел · автоматическое движение запрещено' : !s.encoder_healthy ? 'Проверка энкодера' : !s.clock_hour_known ? 'Час не задан' : s.motor_state === 'stopped' ? 'Автоматическое движение пока не реализовано' : 'Ожидание остановки привода'));
  }
  if (s.mode === 'auto') {
    text('modeHint', s.mode_transition ? 'Переключение · ожидание остановки' :
      s.auto_ready ? 'Автоматический · готов к управлению' : 'Автоматический · не готов');
  } else if(s.mode==='off') {
    text('modeHint','Выключен · выход D5 отключён');
  } else {
    text('modeHint', s.mode_transition ? 'Ручной · ожидание остановки' : 'Ручное управление · тест GPIO14');
  }

  if (s.ntp_recent) {
    text('overall', 'NTP работает', 'pill ok');
  } else if (s.ntp_synced) {
    text('overall', 'Проверить NTP', 'pill warn');
  } else {
    text('overall', 'Ожидание NTP', 'pill warn');
  }

  // NTP and encoder already have their own diagnostic rows.
  text('diagSummary','');
}

function showMode(mode) {
  currentMode = mode;
  $('offBtn').classList.toggle('active', mode === 'off');
  $('autoBtn').classList.toggle('active', mode === 'auto');
  $('manualBtn').classList.toggle('active', mode === 'manual');
  $('manualPanel').hidden = mode !== 'manual';
  $('autoPanel').hidden = mode !== 'auto';
  $('offPanel').hidden = mode !== 'off';
  text('modeHint', mode === 'manual' ? 'Ручное управление · тест GPIO14' : mode === 'off' ? 'Выключен · выход D5 отключён' : 'Автоматический режим');
}

function updateProgress() {
  const s = lastStatus;
  if (!s) return;
  const active = !!s.mode_transition || s.motor_state === 'waiting';
  const left = s.mode_transition ? lastModeWait : lastMotorWait;
  const elapsed = performance.now() - lastStatusAt;
  const remaining = Math.max(0, left - elapsed);
  // Длительность и оставшееся время приходят от ESP; браузер только анимирует шкалу.
  const total = s.mode_transition ? (s.mode_wait_total_ms || 1000) : (s.motor_wait_total_ms || 1000);
  const pct = Math.max(0, Math.min(100, (total - remaining) / total * 100));
  $('autoProgress').hidden = !(active && s.mode === 'auto');
  const run = s.mode==='manual' && s.motor_state==='forward';
  $('runProgress').hidden=!run;
  if(run){
    const ms=Math.min(s.motor_limit_ms,s.motor_run_ms+Math.max(0,performance.now()-lastStatusAt));
    const fmt=v=>String(Math.floor(v/60000)).padStart(2,'0')+':'+String(Math.floor(v/1000)%60).padStart(2,'0');
    text('runTimer',fmt(ms)+' / '+fmt(s.motor_limit_ms));
    $('runBar').style.width=Math.min(100,100*ms/s.motor_limit_ms)+'%';
  }
  $('manualProgress').hidden = !(active && s.mode === 'manual');
  $('autoBar').style.width = pct + '%';
  $('manualBar').style.width = pct + '%';
}
function updateManualButtons(state, remaining) {
  const busy = commandPending || modeRequestPending || !!pendingAction;
  const s = lastStatus;
  const transition = s && s.mode_transition;
  $('forwardBtn').disabled = !statusKnown || busy || !s?.can_forward;
  $('backwardBtn').disabled = !statusKnown || busy || !s?.can_reverse;
  $('stopBtn').disabled = !statusKnown || commandPending || !s?.can_stop;
  $('autoBtn').disabled = !statusKnown || busy || !s?.can_auto || currentMode==='auto';
  $('manualBtn').disabled = !statusKnown || busy || !s?.can_manual;
  const hourBlocked=!statusKnown || busy || settingsBusy || calibrationBusy || !s?.can_set_clock_hour;
  $('clockHourSelect').disabled=hourBlocked;
  $('setClockHourBtn').disabled=hourBlocked || !/^(?:[0-9]|10|11)$/.test($('clockHourSelect').value);
  $('offBtn').disabled = !statusKnown || modeRequestPending || !s?.can_off;
  const reset=$('faultActions').querySelector('button');
  if(reset)reset.disabled=!statusKnown || !s?.can_reset_fault;
  $('forwardBtn').classList.toggle('running', state === 'forward');
  $('backwardBtn').classList.toggle('running', state === 'reverse');
  if(s && s.manual_pause_ms>0)text('commandInfo','Пауза после лимита · '+Math.ceil(s.manual_pause_ms/1000)+' с');
  else if (state === 'fault') text('commandInfo', 'Авария привода · управление заблокировано');
  else if (transition) text('commandInfo', 'Переключение режима · пауза ' + Math.ceil((s.mode_wait_ms || 0) / 1000) + ' с');
  else if (state === 'waiting') text('commandInfo', 'Остановка · защитная пауза ' + Math.ceil(remaining / 1000) + ' с');
  else if (pendingAction) text('commandInfo', 'Ожидание подтверждения команды от ESP');
  else text('commandInfo', 'Привод: ' + ({stopped:'остановлен',forward:'движется вперёд',reverse:'движется назад'}[state] || 'состояние неизвестно'));
}
// Experimental transport is explicit and never selected in normal builds.
let probeSocket=null,probePending=false;
function requestProbeSocket(path){
  if(probePending)return Promise.reject(Error('WS request already pending'));
  probePending=true;
  return new Promise((resolve,reject)=>{
    let socket=probeSocket,sent=false,done=false,timer;
    function finish(error,body){
      if(done)return;
      done=true;clearTimeout(timer);probePending=false;
      if(socket){
        socket.onopen=socket.onmessage=socket.onerror=socket.onclose=null;
        if(error){
          if(probeSocket===socket)probeSocket=null;
          try{socket.close();}catch(e){}
        }
      }
      if(error)reject(error);
      else resolve({ok:true,status:200,json:async()=>JSON.parse(body)});
    }
    function send(){
      try{sent=true;socket.send(path==='/api/status'?'status':'events');}
      catch(e){finish(e);}
    }
    try{
      if(!socket || socket.readyState!==WebSocket.OPEN){
        socket=new WebSocket('ws://'+location.host+'/api/probe/ws');
        probeSocket=socket;
      }
      socket.onmessage=e=>{
        if(!sent || typeof e.data!=='string')finish(Error('Invalid WS response'));
        else finish(null,e.data);
      };
      socket.onerror=()=>finish(Error('WS error'));
      socket.onclose=()=>finish(Error('WS closed'));
      timer=setTimeout(()=>finish(Error('WS timeout')),5000);
      if(socket.readyState===WebSocket.OPEN)send();
      else socket.onopen=send;
    }catch(e){finish(e);}
  });
}
async function request(path,options={}){
  if(location.hash==='#ws-probe' &&
     document.querySelector('meta[name="luchclock-ws-probe"]') &&
     (!options.method || options.method==='GET') &&
     (path==='/api/status' || path==='/api/events'))return requestProbeSocket(path);
  const controller=new AbortController();
  const timer=setTimeout(()=>controller.abort(),5000);
  try{
    const response=await fetch(path,{...options,signal:controller.signal});
    const body=await response.text();
    return {ok:response.ok,status:response.status,json:async()=>JSON.parse(body)};
  }finally{clearTimeout(timer);}
}
async function refresh() {
  if (refreshPending || settingsLoading) return;
  refreshPending = true;
  try {
    const response = await request('/api/status', {cache:'no-store'});
    if (!response.ok) throw Error('HTTP ' + response.status);
    const data = await response.json();
    statusFailures = 0;
    // The RAM journal restarts with the controller; do not trust a coincident revision.
    if(lastStatus && data.uptime_seconds<lastStatus.uptime_seconds)lastLogRevision=null;
    renderStatus(data);
    // Keep status and journal GETs sequential; acknowledge only a successful events response.
    const now=performance.now();
    if(!settingsLoading && now>=logRetryAt &&
       (data.event_revision!==lastLogRevision || now-lastLogAt>=10000))await loadLog();
  } catch (e) {
    statusFailures++;
    if (statusFailures >= 3) {
      text('overall', 'Связь с ESP нестабильна', 'pill bad');
      text('wifiDetail', 'Нет ответа API · состояние Wi-Fi неизвестно');
      motorPermissions = {can_forward:false,can_reverse:false,can_stop:true};
      statusKnown = false;
      updateSettingsButtons();
      clockValid=false;clockAt=0;
      text('time','--:--:--');
      text('hands','--:--');
      text('sensor','Нет связи с ESP','value warn');
      text('magnet','Нет данных','value warn');
      text('magnetDetail','Нет свежих данных');
      text('sensorDetail','Нет ответа API');
      text('clockHourState','Нет свежих данных');
      syncClockHourSelect(null,true);
      text('diagSummary','Нет связи с ESP');
      $('calibrationBtn').disabled=true;
      updateManualButtons(lastMotorState, 0);
    }
  } finally {
    refreshPending = false;
  }
}

async function errorMessage(response){
  try {const data=await response.json();return data.message || 'Ошибка запроса';}catch(e){return 'HTTP '+response.status;}
}
async function post(path) {
  const response = await request(path, {method:'POST'});
  if (!response.ok) {
    const msg = await errorMessage(response);
    throw Error(msg || 'Ошибка запроса');
  }
}

async function setMode(mode) {
  if (modeRequestPending || commandPending || mode === currentMode) return;
  if (!statusKnown || !lastStatus || !lastStatus['can_'+mode]) return;
  const previous = currentMode;
  modeRequestPending = true;
  $('autoBtn').disabled = true;
  $('manualBtn').disabled = true;
  try {
    await post('/api/mode?value=' + mode);
  } catch (e) {
    showMode(previous);
    alert(e.message);
  } finally {
    modeRequestPending = false;
    // Не снимаем защитную блокировку до получения актуального статуса ESP.
    await refresh();
    updateManualButtons(lastMotorState,lastMotorWait);
  }
}

async function sendMotorCommand(action) {
  if (commandPending || modeRequestPending || pendingAction ||
      (action === 'forward' && $('forwardBtn').disabled) ||
      (action === 'backward' && $('backwardBtn').disabled) ||
      (action === 'forward' && !motorPermissions.can_forward) ||
      (action === 'backward' && !motorPermissions.can_reverse)) return;
  commandPending = true;
  pendingAction = action;
  // Не затираем разрешения, полученные от ESP: они обновятся при следующем статусе.
  // Пока запрос выполняется, блокировку обеспечивает commandPending.
  updateManualButtons(lastMotorState, 0);
  try {
    await post('/api/command?action=' + action);
  } catch (e) {
    pendingAction = '';
    alert(e.message);
  } finally {
    commandPending = false;
    await refresh();
    // При сбое подтверждения не оставляем кнопки навсегда заблокированными.
    if (pendingAction) {
      pendingAction = '';
      updateManualButtons(lastMotorState, lastMotorWait);
    }
  }
}

async function loadLog() {
  try {
    const response = await request('/api/events', {cache:'no-store'});
    if (!response.ok) throw Error();
    const data = await response.json();
    if(!Array.isArray(data.events))throw Error('Invalid event list');
    const signature = JSON.stringify(data.events);
    if(signature!==lastLogSignature){
      const container = $('log');
      container.replaceChildren();
      if (!data.events.length) {
        const el = document.createElement('small');
        el.textContent = 'Событий пока нет';
        container.appendChild(el);
      }
      for (const event of data.events) {
      const warning=event.level==='warning';
      const critical=event.level==='critical';
      const item = document.createElement('div');
      item.className = 'event';
      const title = document.createElement('div');
      title.textContent = event.message;
      if(warning||critical){
        item.classList.add(critical?'event-critical':'event-warning');
        const mark=document.createElement('span');
        mark.className='event-symbol';mark.textContent=critical?'✖':'⚠';
        title.prepend(mark);
      }
      const when = document.createElement('div');
      when.className = 'when';
      when.textContent = event.time;
      item.append(title, when);
        container.appendChild(item);
      }
      lastLogSignature=signature;
    }
    lastLogRevision=data.event_revision;
    lastLogAt=performance.now();
    logRetryAt=0;
  } catch (e) {
    lastLogSignature='';
    lastLogRevision=null;
    logRetryAt=performance.now()+1000;
    text('log', 'Не удалось получить журнал');
  }
}


let settingFields=[];
let settingsLoaded=false;
let appliedSettings=null;
let savedSettings=false;
let settingsBusy=false;
let settingsOpenGeneration=0;
function currentSettings(){const result={};for(const [key] of settingFields)result[key]=Number($('setting_'+key).value);return result;}
function updateSettingsButtons(){
  if(!settingsLoaded)return;
  const changed=JSON.stringify(currentSettings())!==JSON.stringify(appliedSettings);
  const blocked=settingsBusy || calibrationBusy || commandPending || !statusKnown || !lastStatus || !lastStatus.settings_allowed;
  $('applySettingsBtn').disabled=blocked || !changed;
  $('saveSettingsBtn').disabled=blocked || (!changed && savedSettings);
}
function toggleSettings(){
  if(settingsBusy || calibrationBusy || commandPending)return;
  const p=$('settingsModal');
  settingsOpenGeneration++;
  text('calibrationMessage','');
  text('clockHourMessage','');
  syncClockHourSelect(statusKnown?lastStatus:null,true);
  updateManualButtons(lastMotorState,lastMotorWait);
  if(p.hidden){
    p.hidden=false;document.body.classList.add('modal-open');
    settingsLoaded=false;
    text('settingsMessage','');
    loadSettings();
  }else{
    p.hidden=true;document.body.classList.remove('modal-open');
    settingsLoaded=false;appliedSettings=null;
    $('settingsFields').replaceChildren();
    text('settingsMessage','');
  }
}
async function loadSettings(){
  const generation=settingsOpenGeneration;
  settingsLoading=true;
  try{
    const response=await request('/api/settings',{cache:'no-store'});
    if(!response.ok)throw Error('HTTP '+response.status);
    const data=await response.json();
    if(generation!==settingsOpenGeneration || $('settingsModal').hidden)return;
    settingFields=data._fields;
    const root=$('settingsFields');root.replaceChildren();
    for(const [key,label,min,max,scale] of settingFields){
      const item=document.createElement('label');item.className='diag-item';
      const title=document.createElement('div');title.className='label';title.textContent=label;
      const input=document.createElement('input');input.type='number';input.id='setting_'+key;
      input.min=min;input.max=max;input.step=scale===3600?'any':1;input.value=data[key]/scale;
      input.style.cssText='width:100%;background:#111720;color:var(--text);border:1px solid var(--line);border-radius:6px;padding:8px';
      input.addEventListener('input',updateSettingsButtons);
      item.append(title,input);root.appendChild(item);
    }
    settingsLoaded=true;appliedSettings=currentSettings();savedSettings=!!data._saved;
    text('settingsMessage','');
    updateSettingsButtons();
  }catch(e){text('settingsMessage','Ошибка: '+e.message)}
  finally{settingsLoading=false;}
}
async function submitSettings(operation){
  if(!settingsLoaded || settingsBusy)return;
  updateSettingsButtons();
  if($(operation==='save'?'saveSettingsBtn':'applySettingsBtn').disabled)return;
  const args=new URLSearchParams();
  for(const [key,label,min,max,scale] of settingFields){
    const raw=$('setting_'+key).value;
    const n=Number(raw);
    if(raw.trim()===''||!Number.isFinite(n)||n<min-0.000001||n>max||(scale!==3600&&!Number.isInteger(n))){
      text('settingsMessage','Проверьте: '+label);return;
    }
    args.set(key,String(Math.round(n*scale)));
  }
  args.set('operation',operation);
  settingsBusy=true;updateSettingsButtons();updateManualButtons(lastMotorState,lastMotorWait);
  try{
    const response=await request('/api/settings',{method:'POST',body:args});
    if(!response.ok)throw Error(await errorMessage(response));
    appliedSettings=currentSettings();
    savedSettings=operation==='save';
    await refresh();
    await loadSettings();
    text('settingsMessage',operation==='save'?'Настройки сохранены':'Применено временно');
  }catch(e){text('settingsMessage','Ошибка: '+e.message)}
  finally{settingsBusy=false;updateSettingsButtons();updateManualButtons(lastMotorState,lastMotorWait);}
}
let calibrationBusy=false;
async function runCalibration(){
  if(calibrationBusy || $('calibrationBtn').disabled)return;
  calibrationBusy=true;$('calibrationBtn').disabled=true;updateSettingsButtons();updateManualButtons(lastMotorState,lastMotorWait);
  try{
    const response=await request('/api/calibration',{method:'POST'});
    if(response.status===409)return;
    if(!response.ok)throw Error(await errorMessage(response));
    text('calibrationBtn','Откалибровано');
    text('calibrationMessage','');
  }catch(e){text('calibrationMessage',e.message)}
  finally{calibrationBusy=false;await refresh();updateSettingsButtons();updateManualButtons(lastMotorState,lastMotorWait);}
}
async function setClockHour(){
  if($('setClockHourBtn').disabled)return;
  const hour=$('clockHourSelect').value;
  if(!/^(?:[0-9]|10|11)$/.test(hour))return;
  commandPending=true;
  updateManualButtons(lastMotorState,lastMotorWait);updateSettingsButtons();
  $('calibrationBtn').disabled=true;
  text('clockHourMessage','');
  try{
    await post('/api/clock-hour?hour='+hour);
    clockHourDraft=false;
    text('clockHourMessage','Час задан');
    await refresh();
  }catch(e){text('clockHourMessage',e.message)}
  finally{commandPending=false;await refresh();updateManualButtons(lastMotorState,lastMotorWait);updateSettingsButtons()}
}
async function resetFault(){
  try{await post('/api/reset-fault');await refresh()}
  catch(e){alert(e.message)}
}

refresh();
setInterval(()=>{if(!modeRequestPending && !commandPending && !settingsBusy && !calibrationBusy)refresh();}, 1000);
setInterval(() => {
  tickClock();
  if (!lastStatus) return;
  const elapsed = performance.now() - lastStatusAt;
  if (lastStatus.motor_state === 'waiting') {
    const remaining = Math.max(0, lastMotorWait - elapsed);
    updateManualButtons('waiting', remaining);
  }
  updateProgress();
  if (lastStatus.mode_transition) {
    const remaining = Math.max(0, lastModeWait - elapsed);
    if (currentMode === 'auto') text('modeState', 'Ожидание ' + (remaining / 1000).toFixed(1) + ' с · запуск запрещён');
    else text('commandInfo', 'Переключение режима · пауза ' + (remaining / 1000).toFixed(1) + ' с');
  }
}, 100);
</script>
</body>
</html>
)LUCHHTML";
