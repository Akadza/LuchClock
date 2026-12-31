'use strict';
const statusEl = document.getElementById('ota-status');
const jobsEl = document.getElementById('ota-jobs');
const releasesEl = document.getElementById('ota-releases');
const labels = {queued:'В очереди',offered:'Передано контроллеру',downloading:'Загрузка',verifying:'Проверка',rebooting:'Перезагрузка',validating:'Самодиагностика',succeeded:'Подтверждено',failed:'Ошибка',rolled_back:'Откат',cancelled:'Отменено',resolved:'Разрешено вручную'};
const terminal = new Set(['succeeded','failed','rolled_back','cancelled','resolved']);
function row(container, title, detail) {
  const item = document.createElement('div');
  item.className = 'ota-row';
  const name = document.createElement('span');
  name.textContent = title;
  const desc = document.createElement('span');
  desc.textContent = detail;
  item.append(name, desc);
  container.append(item);
}
async function refresh() {
  try {
    const response = await fetch('/api/v1/ota', {cache:'no-store'});
    if (!response.ok) throw new Error('HTTP '+response.status);
    const data = await response.json();
    statusEl.textContent = data.enabled ? 'Доступно · только чтение' : 'OTA не включено';
    jobsEl.replaceChildren();
    releasesEl.replaceChildren();
    for (const job of data.jobs) {
      const percent = Math.floor(job.bytes_written * 100 / job.release.size_bytes);
      const stale = !terminal.has(job.state) && job.state !== 'queued' && Date.now()-Date.parse(job.updated_at)>120000;
      const last = job.history[job.history.length-1];
      row(jobsEl, job.device+' · '+job.release.firmware_version, (labels[job.state] || job.state)+' · '+percent+'%'+(stale?' · нет новых отчётов':'')+(job.blocked?' · '+job.blocked:'')+(last.code?' · '+last.code:''));
    }
    for (const release of data.releases) row(releasesEl, release.firmware_version, release.idf_version+' · '+(release.size_bytes/1048576).toFixed(2)+' МиБ · '+release.sha256.slice(0,12));
    if (!data.jobs.length) row(jobsEl,'Нет заданий','');
    if (!data.releases.length) row(releasesEl,'Нет прошивок','');
  } catch {
    statusEl.textContent = 'Данные OTA недоступны';
  } finally { setTimeout(refresh, 3000); }
}
refresh();
