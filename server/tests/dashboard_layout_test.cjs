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
const sizes = [[2048,1388], [1920,900], [1366,900], [1366,650], [1280,720], [1280,640], [1280,600], [1280,560], [1280,540], [1280,820], [1024,768], [700,640], [390,760], [320,640]];
function frame(width, height, detail) {
  const page = fixture.replace('<body>', detail
    ? '<body class="has-background" data-device="clock-3">'
    : '<body class="has-background">');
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
      '#dashboard-view .device, #dashboard-view .detail-panel:not([hidden])' : '#dashboard-view .device'),rect);
    // Longest NTP label must not shift the dashboard between routes.
    doc.getElementById('ntp-open').textContent = 'NTP: выкл.';
    const before = cards();
    const headingBefore = rect(doc.querySelector("#dashboard-view .overview h1"));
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
      doc.getElementById('event-status').textContent = '';
      doc.getElementById('sample-time').textContent = '29.12.2026 15:57:10';
      doc.getElementById('sample-status').textContent = 'Последние данные';
    }
    const journalAfter = rect(journal);
    const listHeight = list.clientHeight, listScroll = list.scrollHeight;
    let closeButton = null, closeIcon = null, diagnosticsRect = null;
    let limitsHeight = null, numberField = null;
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
      const input = fields.querySelector('input[type=number]');
      const inputStyle = doc.defaultView.getComputedStyle(input);
      numberField = {
        width:parseFloat(inputStyle.width),
        textAlign:inputStyle.textAlign,
        appearance:inputStyle.appearance,
        paddingLeft:inputStyle.paddingLeft, paddingRight:inputStyle.paddingRight,
        fontSize:parseFloat(inputStyle.fontSize),
        type:input.type
      };
      limits.close();
    }
    if (doc.body.dataset.device) {
      const dialog = doc.getElementById('settings-dialog');
      dialog.showModal();
      const close = doc.getElementById('settings-close');
      closeButton = rect(close);
      closeIcon = rect(close.querySelector('svg'));
      dialog.close();
      const diagnosis = doc.getElementById('diagnostics-dialog');
      diagnosis.showModal();
      diagnosticsRect = rect(diagnosis);
      diagnosis.close();
    }
    const ntp = doc.getElementById('ntp-dialog');
    doc.getElementById('ntp-source').textContent = 'ntp.internal · 2001:db8:0:1:2:3:4:5';
    ntp.showModal();
    const ntpRect = rect(ntp);
    ntp.close();
    const root = doc.documentElement;
    const background = doc.defaultView.getComputedStyle(root);
    const photo = {
      size:background.backgroundSize.split(',').at(-1).trim(),
      position:background.backgroundPositionX.split(',').at(-1).trim(),
      attachment:background.backgroundAttachment.split(',').at(-1).trim(),
      viewportWidth:root.clientWidth
    };
    let otaLayout = null;
    if (!doc.body.dataset.device) {
      const dash = doc.getElementById('dashboard-view');
      const ota = doc.getElementById('ota-view');
      dash.hidden = true;
      ota.hidden = false;
      doc.body.dataset.page = 'ota';
      const lists = ['ota-jobs','ota-releases'].map(id=>doc.getElementById(id));
      for (const list of lists) {
        for(let i=0;i<50;i++) {
          const item = doc.createElement('div');
          item.className = 'ota-row';
          item.innerHTML = '<span>clock-4 · development-firmware-version-12345</span><span>Самодиагностика · 100% · проверка-образа</span>';
          list.append(item);
        }
      }
      otaLayout = {height:root.scrollHeight,overflow:root.scrollWidth-root.clientWidth,
        heading:rect(ota.querySelector(".overview h1")), firstPanel:rect(ota.querySelector(".detail-panel")),
        panels:lists.map(list=>({rect:rect(list),height:list.clientHeight,scroll:list.scrollHeight})),
        background:doc.defaultView.getComputedStyle(root).backgroundImage};
      ota.hidden = true;
      dash.hidden = false;
      delete doc.body.dataset.page;
    }
    return {before,headingBefore,after:cards(),overflow:root.scrollWidth-root.clientWidth,otaLayout,
      closeButton, closeIcon, diagnosticsRect, ntpRect, journalBefore, journalAfter, listHeight, listScroll, limitsHeight, numberField, photo,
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
    console.log(w,h, JSON.stringify({home:home.before,detail:detail.after,homeHeight:home.height,detailHeight:detail.height,journal:home.journalAfter,list:home.listHeight,limits:home.limitsHeight,diagnostics:detail.diagnosticsRect,photo:home.photo,numberField:home.numberField}));
    assert.equal(home.before.length,4);
    assert.equal(home.gearCount,0,'no controller settings on the overview');
    assert.equal(home.limitsHidden,false);
    assert.equal(home.numberField.type,'number','native number control');
    assert.equal(home.numberField.textAlign,'center','digits separated from native arrows');
    assert.equal(home.numberField.width,72,'compact field');
    assert.equal(home.numberField.appearance,'textfield','no native spinner taking up the text area');
    assert.equal(home.numberField.paddingLeft,home.numberField.paddingRight,'symmetric digit padding');
    for (const view of [home,detail]) {
      const photoWidth = Number(view.photo.size.match(/^([\d.]+)px auto$/)?.[1]);
      const shift = Number(view.photo.position.match(/^calc\(50% - ([\d.]+)px\)$/)?.[1]);
      const left = (view.photo.viewportWidth-photoWidth)/2-shift;
      const axis = left + photoWidth*891/1672;
      assert.equal(view.photo.attachment,'fixed');
      assert.ok(Math.abs(axis-view.photo.viewportWidth/2)<1,'tower axis centered at '+w+'x'+h);
      assert.ok(left<=0.1 && left+photoWidth>=view.photo.viewportWidth-0.1,'photo covers width');
      assert.ok(photoWidth*941/1672>=h-0.1,'photo covers height');
      if(w>=700) {
        const [first,second] = view.before;
        assert.ok(Math.abs(axis-(first[0]+first[2]+second[0])/2)<1,'tower aligned between cards');
      }
    }
    for (const view of [home,detail]) {
      const [x,y,width,height] = view.ntpRect;
      assert.ok(x>=-0.1 && y>=-0.1 && x+width<=w+0.1 && y+height<=h+0.1,'NTP dialog fits '+w+'x'+h);
    }
    assert.equal(detail.limitsHidden,true);
    assert.ok(detail.diagnosticsRect[0]>=0 && detail.diagnosticsRect[1]>=0 &&
       detail.diagnosticsRect[0]+detail.diagnosticsRect[2]<=w+0.1 &&
       detail.diagnosticsRect[1]+detail.diagnosticsRect[3]<=h+0.1,'diagnostics dialog fits '+w+'x'+h);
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
    assert.equal(home.otaLayout.overflow,0,'OTA horizontal overflow '+w+'x'+h);
    assert.ok(home.otaLayout.background.includes('background.jpg'),'OTA lost shared background');
    if(w>=700) {
      assert.deepEqual(home.otaLayout.heading.slice(0,2),home.headingBefore.slice(0,2),'OTA heading aligned '+w+'x'+h);
      assert.deepEqual(home.otaLayout.firstPanel.slice(0,2),home.before[0].slice(0,2),'OTA panel aligned '+w+'x'+h);
      assert.ok(home.otaLayout.height<=h+1,'OTA page overflow '+w+'x'+h+' '+JSON.stringify(home.otaLayout));
      for(const panel of home.otaLayout.panels) {
        assert.ok(panel.height>0&&panel.scroll>panel.height,'OTA list scrolls internally '+w+'x'+h);
        assert.ok(panel.rect[1]+panel.rect[3]<=h+0.1,'OTA list clipped '+w+'x'+h);
      }
    }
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
