// Optional browser regression test. Run with Node and Chrome on PATH.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {pathToFileURL} = require('node:url');
const {spawnSync} = require('node:child_process');

const chrome = ['google-chrome', 'chromium', 'chromium-browser'].find(name =>
  spawnSync(name, ['--version'], {encoding:'utf8'}).status === 0);
if (!chrome) {
  console.log('SKIP dashboard layout: Chrome unavailable');
  return;
}
const read = name => fs.readFileSync(path.join(__dirname, '../internal/httpapi/dashboard', name), 'utf8');
const fixture = read('index.html')
  .replace('<link rel="stylesheet" href="/assets/dashboard.css">', '<style>' + read('style.css') + '</style>')
  .replace('<script defer src="/assets/dashboard.js"></script>', '')
  .replace('<!-- brand-logo -->','<span class="brand-fallback">Луч</span>')
  .replace('</body>', '<script>window.EventSource = class {addEventListener(){} close(){}};</script><script>' +
    read('app.js') + '</script></body>');
const sizes = [[1920,900], [1366,900], [1366,650], [1280,720], [1280,640], [1280,600], [1280,560], [1280,540], [1280,820], [1024,768], [700,640], [390,760], [320,640]];
function frame(width, height, detail) {
  const page = detail ? fixture.replace('<body>', '<body data-device="clock-3">') : fixture;
  return '<iframe width="'+width+'" height="'+height+'" srcdoc="'+page.replaceAll('&','&amp;').replaceAll('"','&quot;')+'"></iframe>';
}
function measure() {
  const result = Array.from(document.querySelectorAll('iframe'), frame => {
    const doc = frame.contentDocument;
    const rect = el => {
      const {x,y,width,height} = el.getBoundingClientRect();
      return [x,y,width,height].map(n=>Math.round(n*10)/10);
    };
    const cards = () => Array.from(doc.querySelectorAll(doc.body.dataset.device ?
      '.device, .detail-panel:not([hidden])' : '.device'),rect);
    const before = cards();
    const buttons = Array.from(doc.querySelectorAll('.device-settings:not([hidden])'));
    const button = buttons[0];
    const gear = button ? rect(button) : null;
    const note = doc.createRange();
    note.selectNodeContents(doc.querySelector('.reading-note'));
    const noteRect = note.getBoundingClientRect();
    const textBounds = [noteRect.x,noteRect.y,noteRect.width,noteRect.height];
    const list = doc.getElementById('event-list');
    const journal = doc.getElementById('device-events');
    const journalBefore = rect(journal);
    {

      doc.getElementById('event-empty').hidden = true;
      list.hidden = false;
      for(let i=0;i<1000;i++) {
        const row = doc.createElement('li');
        row.innerHTML = '<time>29.12 15:57:10</time><span class="event-message">Циферблат 3 · Нет телеметрии более 10 с</span>';
        list.append(row);
      }
      doc.getElementById('event-status').textContent = '1000 / 1000';
      doc.getElementById('sample-time').textContent = '29.12.2026 15:57:10';
      doc.getElementById('sample-status').textContent = 'Последние данные';
    }
    const journalAfter = rect(journal);
    const listHeight = list.clientHeight, listScroll = list.scrollHeight;
    let closeButton = null, closeIcon = null;
    let limitsHeight = null;
    if (!doc.body.dataset.device) {
      const limits = doc.getElementById('limits-dialog');
      const fields = doc.getElementById('limits-fields');
      for (let i=0;i<5;i++) {
        const label = doc.createElement('label');
        label.innerHTML = 'Циферблат ' + i + '<input type="number" value="1000">';
        fields.append(label);
      }
      limits.showModal();
      limitsHeight = rect(limits);
      limits.close();
    }
    if (doc.body.dataset.device) {
      const dialog = doc.getElementById('settings-dialog');
      dialog.showModal();
      const close = doc.getElementById('settings-close');
      closeButton = rect(close);
      closeIcon = rect(close.querySelector('svg'));
      dialog.close();
    }
    const root = doc.documentElement;
    return {before,after:cards(),overflow:root.scrollWidth-root.clientWidth,
      closeButton, closeIcon, journalBefore, journalAfter, listHeight, listScroll, limitsHeight,
      limitsHidden:doc.getElementById('limits-open').hidden,
      height:root.scrollHeight, dial:rect(doc.querySelector('.dial')),
      reading:rect(doc.querySelector('.clock-reading')), gear, gearCount:buttons.length,
      gearInCard:!!button?.closest('.device'), textBounds,
      gearName:button?.getAttribute('aria-label'), gearTarget:button?.getAttribute('aria-controls'),
      brand:parseFloat(doc.defaultView.getComputedStyle(doc.querySelector('.brand-subtitle')).fontSize),
      zoom:parseFloat(doc.defaultView.getComputedStyle(doc.body).zoom),
      labels:doc.querySelectorAll('.reading-label').length};
  });
  document.getElementById('result').textContent = JSON.stringify(result);
}
const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'luch-layout-'));
try {
  const html = '<!doctype html><meta charset="utf-8"><pre id="result"></pre>' +
    sizes.map(([w,h]) => frame(w,h,false) + frame(w,h,true)).join('') +
    '<script>window.onload = ' + measure.toString() + '</script>';
  const file = path.join(dir,'layout.html');
  fs.writeFileSync(file,html);
  const run = spawnSync(chrome, ['--headless','--disable-gpu','--no-first-run',
    '--user-data-dir='+dir,'--dump-dom',pathToFileURL(file).href],
    {encoding:'utf8',timeout:30000,maxBuffer:12*1024*1024});
  assert.equal(run.status,0,run.stderr?.slice(-500));
  const result = JSON.parse(run.stdout.match(/<pre id="result">([^<]+)<\/pre>/)[1]);
  sizes.forEach(([w,h],i) => {
    const home = result[i*2], detail = result[i*2+1];
    console.log(w,h, JSON.stringify({home:home.before,detail:detail.after,homeHeight:home.height,detailHeight:detail.height,journal:home.journalAfter,list:home.listHeight,limits:home.limitsHeight}));
    assert.equal(home.before.length,4);
    assert.equal(home.gearCount,0,'no controller settings on the overview');
    assert.equal(home.limitsHidden,false);
    assert.equal(detail.limitsHidden,true);
    assert.equal(detail.gearCount,1);
    assert.equal(detail.gearInCard,true);
    assert.equal(detail.gearName,'Настройки контроллера');
    assert.equal(detail.gearTarget,'settings-dialog');
    const [bx,by,bw,bh] = detail.closeButton;
    const [ix,iy,iw,ih] = detail.closeIcon;
    assert.ok(Math.abs((bx+bw/2)-(ix+iw/2))<1,'close icon horizontal center at '+w);
    assert.ok(Math.abs((by+bh/2)-(iy+ih/2))<1,'close icon vertical center at '+w);
    const [gx,gy,gw,gh]=detail.gear;
    const [cx,cy,cw,ch]=detail.before[0];
    assert.ok(gx>=cx+cw/2 && gy>=cy+ch/2,'gear in lower right at '+w);
    assert.ok(gx+gw<cx+cw && gy+gh<cy+ch,'gear inside card at '+w);
    assert.ok(gw>=(w<700?44:24) && gh>=(w<700?44:24),'button target at '+w);
    const overlaps = ([x,y,width,height]) => gx<x+width && gx+gw>x && gy<y+height && gy+gh>y;
    assert.ok(!overlaps(detail.dial),'gear overlaps dial at '+w);
    // The full reading block spans its column; the text note is measured separately.
    assert.ok(!overlaps(detail.reading),'gear overlaps time at '+w);
    assert.ok(!overlaps(detail.textBounds),'gear overlaps note at '+w);
    assert.equal(home.labels,0,'redundant position label');
    assert.equal(detail.labels,0);
    assert.deepEqual(detail.reading,home.reading,'time position at '+w);
    if(w>=1200&&h>=820) {
      assert.equal(home.zoom,1.25);
      assert.equal(home.dial[2],200);
    }
    assert.ok(home.brand>=16);
    assert.equal(detail.before.length,4);
    assert.equal(home.overflow,0);
    assert.equal(detail.overflow,0);
    assert.equal(detail.before[0][1],home.before[0][1], 'card top at '+w);
    if(w>=700) {
      assert.ok(home.height<=h,'overview page scroll at '+w+'x'+h);
      assert.ok(home.journalAfter[1]+home.journalAfter[3]<=h+0.1,'journal clipped at '+w+'x'+h);
      assert.ok(home.journalAfter[1]>home.after[3][1]+home.after[3][3],'journal must follow instruments');
      assert.deepEqual(home.journalAfter,home.journalBefore,'stable journal height');
      assert.ok(home.listHeight>=28 && home.listScroll>home.listHeight,'scroll inside journal at '+w+'x'+h);
      assert.ok(home.limitsHeight[1]>=0 && home.limitsHeight[1]+home.limitsHeight[3]<=h+0.1,'limits dialog fits');
      assert.deepEqual(home.after,home.before,'home dial positions stable');
      assert.deepEqual(detail.before,home.before,'empty log at '+w);
      assert.deepEqual(detail.after,home.before,'full log at '+w);
      assert.deepEqual(detail.dial,home.dial,'dial at '+w);
      assert.ok(detail.height<=h,'page overflow at '+w);
    }
  });
  console.log('PASS Chrome dashboard geometry');
} finally {
  fs.rmSync(dir,{recursive:true,force:true});
}
