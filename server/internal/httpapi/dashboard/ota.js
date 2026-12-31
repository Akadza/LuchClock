'use strict';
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
// Each entry owns its timer and request. Leaving a route or signing out
// aborts the request and removes all private rows, including BFCache cases.
export function startOTA(onDenied) {
  const statusEl = document.getElementById('ota-status');
  const jobsEl = document.getElementById('ota-jobs');
  const releasesEl = document.getElementById('ota-releases');
  let stopped = false, timer = 0, request = null, rendered = null;
  function clear() { jobsEl.replaceChildren(); releasesEl.replaceChildren(); rendered = null; }
  function stop() {
    stopped = true;
    clearTimeout(timer);
    request?.abort();
    clear();
  }
  async function refresh() {
    if (stopped) return;
    request = new AbortController();
    const deadline = setTimeout(()=>request?.abort(),4000);
    try {
      const response = await fetch('/api/v1/ota', {cache:'no-store',signal:request.signal});
      if (stopped) return;
      if (response.status === 401 || response.status === 403) {
        stop();
        onDenied();
        return;
      }
      if (!response.ok) throw new Error('HTTP '+response.status);
      const data = await response.json();
      if (stopped) return;
      statusEl.textContent = data.enabled ? 'Доступно · только чтение' : 'OTA не включено';
      const signature = JSON.stringify([data.jobs,data.releases]);
      // Re-render when a job crosses the stale threshold even if the API
      // payload did not change; otherwise preserve list scroll and focus.
      const staleJobs = data.jobs.filter(job => !terminal.has(job.state) && job.state !== 'queued' && Date.now()-Date.parse(job.updated_at)>120000).map(job=>job.id);
      const key = signature + JSON.stringify(staleJobs);
      if (rendered === key) return;
      clear();
      for (const job of data.jobs) {
        const percent = Math.floor(job.bytes_written * 100 / job.release.size_bytes);
        const stale = !terminal.has(job.state) && job.state !== 'queued' && Date.now()-Date.parse(job.updated_at)>120000;
        const last = job.history.at(-1);
        row(jobsEl, job.device+' · '+job.release.firmware_version, (labels[job.state] || job.state)+' · '+percent+'%'+(stale?' · нет новых отчётов':'')+(job.blocked?' · '+job.blocked:'')+(last?.code?' · '+last.code:''));
      }
      for (const release of data.releases) row(releasesEl, release.firmware_version, (release.channel==='stable'?'Стабильная':'Тестовая')+(release.protected&&release.channel==='test'?' · защищена':'')+' · '+(release.size_bytes/1048576).toFixed(2)+' МиБ · '+release.sha256.slice(0,12));
      if (!data.jobs.length) row(jobsEl,'Нет заданий','');
      if (!data.releases.length) row(releasesEl,'Нет прошивок','');
      rendered = key;
    } catch {
      if (!stopped) { clear(); statusEl.textContent = 'Данные OTA недоступны'; }
    } finally {
      clearTimeout(deadline);
      request = null;
      if (!stopped) timer = setTimeout(refresh, 3000);
    }
  }
  refresh();
  return stop;
}
