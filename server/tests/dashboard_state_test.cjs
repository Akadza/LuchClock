const assert=require('node:assert/strict'),vm=require('node:vm'),fs=require('node:fs');
class Element {
 constructor(){this.dataset={}; this.nodes=[]; this.children=[]; this.textContent=''; this.style={setProperty:(name,value)=>this.angleValue=value};this.classList={toggle:(name,value)=>this.hasSample=value};}
 querySelector(key){return this.nodes[key]??(this.nodes[key]=new Element())}
 cloneNode(){return new Element()}
 append(node){this.children.push(node)}
 replaceChildren(...nodes){this.children=nodes}
 setAttribute(name,value){this[name]=value}
 removeAttribute(name){delete this[name]}
 getAttribute(name){return this[name]??null}
 addEventListener(name,fn){this[name+'Handler']=fn}
 showModal(){this.open=true}
 close(){this.open=false;this.closeHandler?.()}
}
const views=new Map(['device-template','devices','connection','connection-text','server-time'].map(id=>[id,new Element()]));
views.get('connection').dataset.state='waiting';views.get('device-template').content={firstElementChild:new Element()};
const getView=(map,id)=>map.get(id)??(map.set(id,new Element()),map.get(id));
const docListeners={};
const fakeDocument={body:{dataset:{}},addEventListener:(key,fn)=>docListeners[key]=fn,getElementById:id=>getView(views,id),createElement:()=>new Element(),createTextNode:text=>({textContent:text})};
const sources=[];class FakeSource {constructor(url){this.url=url;sources.push(this)}addEventListener(key,fn){this[key]=fn}close(){this.closed=true}}
const clocks=[0,1024,2048,3072].map((a,i)=>({id:'clock-'+(i+1),online:true,telemetry:{raw_angle:a,source:'simulator',received_at:'2026-12-29T13:40:12+03:00'}}));
let timeoutFn;const listeners={};const context={document:fakeDocument,EventSource:FakeSource,window:{location:{pathname:'/'},history:{pushState:(_state,_title,href)=>context.window.location.pathname=href},addEventListener:(key,fn)=>listeners[key]=fn},setTimeout:fn=>{timeoutFn=fn;return 1},clearTimeout:()=>{},Intl,Date,JSON,Map,Set};
vm.runInNewContext(fs.readFileSync(require('node:path').join(__dirname, '../internal/httpapi/dashboard/app.js'),'utf8'),context);
const cards=views.get('devices').children;
const currentTime=()=>views.get('server-time').textContent;
const dataTime='2026-12-29T13:40:12.123456789+03:00';
const reading=i=>cards[i].querySelector('.clock-reading').textContent;
const note=i=>cards[i].querySelector('.reading-note').textContent;
assert.equal(cards.length,4);assert.equal(currentTime(),'—');assert.equal(reading(0),'10:10');assert.equal(note(0),'Пример · нет данных');
for (let i=0;i<4;i++) {
  assert.equal(cards[i].querySelector('.device-link').href,'/devices/clock-'+(i+1));
  const gear=cards[i].querySelector('.device-settings');
  assert.equal(gear.hidden,true);
  assert.equal(gear.clickHandler,undefined);
}
const emit=(data,src=sources.at(-1))=>src.devices({data:JSON.stringify({server_time:dataTime,...data})});
emit({devices:clocks});
assert.equal(currentTime(),'13:40:12');
assert.equal(views.get('connection').hidden,true,'hide healthy connection');
assert.equal(cards[0].dataset.state,'online');assert.equal(reading(0),'12:00');assert.equal(reading(1),'03:00');
assert.equal(cards[1].querySelector('.hour-hand').transform,'rotate(90 80 80)');
assert.equal(cards[1].querySelector('.minute-hand').transform,'rotate(0 80 80)');
// Host NTP uses SSE and never infers all four clocks' health.
const ntpView=views.get('ntp-open');
assert.equal(ntpView.textContent,'NTP: —');
emit({devices:clocks,server_ntp:{state:'synced',enabled:true,kernel_synced:true,server_address:'192.168.3.2',poll_seconds:64,last_sync_age_seconds:0,offset_ms:0,delay_ms:2.5,stratum:2}});
assert.equal(ntpView.textContent,'NTP: OK');
ntpView.clickHandler();
assert.equal(views.get('ntp-dialog').open,true);
assert.equal(views.get('ntp-source').textContent,'192.168.3.2');
assert.equal(views.get('ntp-offset').textContent,'0.000 мс');
assert.equal(views.get('ntp-poll').textContent,'64 с');
assert.equal(views.get('ntp-packet').textContent,'—');
emit({devices:clocks,server_ntp:{state:'synced',packet_spike:true,offset_ms:0.562,delay_ms:1.032,stratum:5}});
assert.equal(ntpView.textContent,'NTP: OK');
assert.equal(views.get('ntp-packet').textContent,'Отброшен: выброс');
assert.equal(views.get('ntp-offset').textContent,'0.562 мс');
emit({devices:clocks,server_ntp:{state:'synced',packet_spike:false}});
assert.equal(views.get('ntp-packet').textContent,'Без выброса');
emit({devices:clocks,server_ntp:{state:'holdover'}});
assert.equal(ntpView.dataset.state,'holdover');
assert.equal(views.get('ntp-offset').textContent,'—');
emit({devices:clocks,server_ntp:{state:{toString:0}}});
assert.equal(ntpView.dataset.state,'unknown');
emit({devices:clocks,server_ntp:{state:'invalid'}});
assert.equal(ntpView.dataset.state,'unknown');
assert.equal(cards[0].dataset.state,'online');
sources.at(-1).onerror();
assert.equal(ntpView.textContent,'NTP: —');
assert.equal(views.get('ntp-state').textContent,'Неизвестно');
views.get('ntp-close').clickHandler();
assert.equal(views.get('ntp-dialog').open,false);
emit({devices:clocks});
emit({devices:clocks.map(d=>({...d,online:false}))});assert.equal(cards[0].dataset.state,'offline');assert.equal(note(0),'Демо · последнее');
sources[0].onerror();assert.equal(views.get('connection').hidden,false,'show disconnected state');assert.equal(views.get('connection-text').textContent,'Нет связи');assert.equal(currentTime(),'—');assert.equal(cards[0].dataset.state,'unknown');assert.equal(reading(1),'03:00');
timeoutFn();assert.equal(sources[0].closed,true);assert.equal(sources.length,2);
emit({devices:clocks});assert.equal(currentTime(),'13:40:12');assert.equal(views.get('connection').hidden,true,'hide warning on reconnect');
emit({devices:clocks.map((d,i)=>i===0?{...d,telemetry:{...d.telemetry,raw_angle:4096}}:d)});assert.equal(currentTime(),'—');
emit({devices:clocks.map((d,i)=>i===0?{...d,telemetry:{...d.telemetry,raw_angle:4095}}:d)});assert.equal(reading(0),'11:59');
emit({devices:clocks.map(d=>({id:d.id,online:false}))});assert.equal(note(0),'Пример · нет данных');assert.equal(reading(0),'10:10');
listeners.pagehide();assert.equal(sources[1].closed,true);
console.log('PASS fake DOM: server time, demo hands, waiting, live, offline, disconnected, watchdog, reconnect, malformed frame, pagehide');

const detailViews=new Map(['device-template','devices','connection','connection-text','server-time','page-title','nav-clock-3','device-nav','device-diagnostics','device-status-panel','device-events','raw-code','sensor-angle','sample-source','sample-time','sample-status','event-list','event-empty','event-status'].map(id=>[id,new Element()]));
detailViews.get('connection').dataset.state='waiting';
detailViews.get('device-template').content={firstElementChild:new Element()};
const detailDoc={...fakeDocument,body:{dataset:{device:'clock-3'}},getElementById:id=>getView(detailViews,id)};
vm.runInNewContext(fs.readFileSync(require('node:path').join(__dirname,'../internal/httpapi/dashboard/app.js'),'utf8'),{...context,document:detailDoc});
context.window.location.pathname='/devices/clock-3';
const dc=detailViews.get('devices').children, value=id=>detailViews.get(id).textContent;
assert.equal(dc.length,1);
assert.equal(value('page-title'),'Циферблат 3');
assert.equal(detailDoc.title,'LuchClock — Циферблат 3');
assert.equal(detailViews.get('nav-clock-3')['aria-current'],'page');
for (const id of ['device-nav','device-diagnostics','device-status-panel','device-events']) assert.equal(detailViews.get(id).hidden,false);
assert.equal(dc[0].querySelector('.device-link').href,undefined);
assert.equal(value('raw-code'),'—');
emit({devices:clocks});
assert.equal(value('raw-code'),'2048 / 4095');
assert.equal(value('sensor-angle'),'180.0°');
assert.equal(value('sample-source'),'Симулятор');
assert.equal(value('sample-time'),'29.12.2026 13:40:12');
assert.equal(value('sample-status'),'');
assert.equal(dc[0].querySelector('.clock-reading').textContent,'06:00');
emit({devices:clocks.map((d,i)=>i===0?{...d,telemetry:{...d.telemetry,raw_angle:100}}:d)});
assert.equal(value('raw-code'),'2048 / 4095');
emit({devices:clocks.map((d,i)=>i===2?{...d,online:false}:d)});
assert.equal(dc[0].dataset.state,'offline');
assert.equal(value('sample-status'),'Последние данные');
assert.equal(value('raw-code'),'2048 / 4095');
sources.at(-1).onerror();
assert.equal(dc[0].dataset.state,'unknown');
assert.equal(value('sample-status'),'Последние данные');
emit({devices:clocks.map((d,i)=>i===2?{id:d.id,online:false}:d)});
assert.equal(value('raw-code'),'—');
assert.equal(value('sample-status'),'Нет данных');
emit({devices:[clocks[0],clocks[0],clocks[2],clocks[3]]});
assert.equal(dc[0].dataset.state,'unknown');
// Controller-reported logical position differs from the raw demo angle.
const extStatus={received_at:clocks[2].telemetry.received_at,source:'simulator',firmware_version:'sim/1',
  boot_id:'0123456789abcdef0123456789abcdef',sample_sequence:7,uptime_ms:0,sensor_ok:true,motor_active:false,
  detail:{mode:'idle',magnet:'ok',i2c_ok:true,motion:'idle',time_sync:'synced',position_seconds:9*3600+15*60,
    target_seconds:9*3600+15*60,error_seconds:0,rssi_dbm:-55,free_internal_heap_bytes:0,active_faults:[]}};
const extended=(device)=>clocks.map((d,i)=>i===2?{...d,...device}:d);
emit({devices:extended({diagnostics:extStatus})});
assert.equal(dc[0].querySelector('.clock-reading').textContent,'09:15','render firmware position, not encoder demo');
assert.equal(value('controller-motor'),'Выключен');
assert.equal(value('controller-sync'),'Синхронизирован');
detailViews.get('diagnostics-open').clickHandler();
assert.equal(detailViews.get('diagnostics-dialog').open,true);
assert.equal(value('diag-heap'),'0.0 КБ','zero is not absent');
assert.equal(value('diag-uptime'),'0 с');
assert.equal(value('diag-error'),'0 с');
assert.equal(value('diag-position'),'09:15:00');
assert.equal(value('diag-faults-empty'),'Ошибок нет');
const brokenStatus={...extStatus,sensor_ok:false,detail:{mode:'fault',i2c_ok:true,magnet:'missing',motion:'idle',
  active_faults:[{code:'magnet_missing',level:'error',message:'Нет магнита'}]}};
emit({devices:extended({diagnostics:brokenStatus,sensor_fault:true,telemetry:null})});
assert.equal(dc[0].dataset.state,'online','sensor fault is not link loss');
assert.equal(dc[0].dataset.position,'unknown');
assert.equal(dc[0].querySelector('.clock-reading').textContent,'—');
assert.equal(value('sample-source'),'Симулятор');
assert.equal(value('sample-status'),'Нет данных энкодера');
assert.equal(value('controller-magnet'),'Нет магнита');
assert.equal(detailViews.get('diag-faults').children[0].textContent,'Нет магнита');
emit({devices:extended({diagnostics:brokenStatus,sensor_fault:true,telemetry:null,online:false})});
assert.equal(value('controller-magnet'),'—','offline state is not current');
assert.match(value('diagnostics-freshness'),/последние данные/);
emit({devices:extended({diagnostics:{...extStatus,detail:{mode:'idle',active_faults:null}}})});
assert.equal(dc[0].querySelector('.clock-reading').textContent,'—','unknown logical position is not demo');
assert.equal(value('diag-faults-empty'),'Нет данных');
emit({devices:extended({diagnostics:{...extStatus,source:'controller',firmware_version:'esp32/1',detail:null},telemetry:{...extended()[2].telemetry,source:'controller',firmware_version:'esp32/1'}})});
assert.equal(dc[0].querySelector('.clock-reading').textContent,'—','physical raw angle is not a logical time');
assert.equal(value('sample-source'),'ESP32-S3');

detailViews.get('diagnostics-close').clickHandler();
assert.equal(detailViews.get('diagnostics-dialog').open,false);
emit({devices:extended({diagnostics:{...extStatus,detail:{...extStatus.detail,position_seconds:43200}}})});
assert.equal(dc[0].dataset.state,'unknown','malformed logical position rejected');
listeners.pagehide();
console.log('PASS fake DOM: detail routing, selected device, diagnostics, stale samples, missing samples, malformed frame');

(async () => {
  const calls=[];
  let pendingSettings=null;
  let delaySettings=false;
  let journal={revision:1,limit:100,events:[{code:'link_online',at:dataTime}]};
  const sourceDoc={...detailDoc};
  vm.runInNewContext(fs.readFileSync(require('node:path').join(__dirname,'../internal/httpapi/dashboard/app.js'),'utf8'),{
    ...context,document:sourceDoc,AbortSignal,
    fetch:async url=>{
      calls.push(url);
      if (url.endsWith('/settings')) {
        if (delaySettings) return new Promise(resolve=>{pendingSettings=resolve});
        return {ok:true,json:async()=>({
        schema_version:1,device_id:'clock-3',firmware_version:'test-v2',revision:7,
        groups:[{title:'Параметры прошивки',fields:[
          {key:'custom_limit',label:'Новый параметр',type:'integer',value:42,unit:'с'},
          {key:'custom_flag',label:'Новый флаг',type:'boolean',value:true}
        ]}]
      })};
      }
      return {ok:true,json:async()=>journal};
    }
  });
  const flush=()=>new Promise(resolve=>setImmediate(resolve));
  const frame=rev=>({devices:clocks.map(d=>({...d,event_revision:d.id==='clock-3'?rev:0}))});
  emit(frame(1)); await flush();
  assert.equal(calls.length,1);
  assert.equal(calls[0],'/api/v1/devices/clock-3/events');
  assert.equal(detailViews.get('event-list').children.length,1);
  assert.equal(detailViews.get('event-list').children[0].children[1].textContent,'Связь установлена');
  assert.equal(value('event-status'),'','hide healthy journal count');
  emit(frame(1)); await flush(); assert.equal(calls.length,1);
  journal={revision:2,limit:100,events:[{code:'link_offline',at:dataTime}]};
  emit(frame(2)); await flush(); assert.equal(calls.length,2);
  assert.equal(detailViews.get('event-list').children[0].dataset.level,'warning');
  sources.at(-1).onerror(); assert.equal(value('event-status'),'Журнал не обновляется');
  emit(frame(2)); await flush(); assert.equal(calls.length,3);
  const oldSource=sources.at(-1), sourceCount=sources.length;
  const clickRoute=href=>{
    let prevented=false;
    const link=new Element(); link.href=href;
    docListeners.click({button:0,target:{closest:()=>link},preventDefault:()=>{prevented=true}});
    assert.ok(prevented);
  };
  clickRoute('/devices/clock-2');
  assert.equal(value('page-title'),'Циферблат 2');
  assert.equal(value('raw-code'),'1024 / 4095');
  assert.equal(sources.at(-1),oldSource);assert.equal(sources.length,sourceCount);
  assert.equal(value('server-time'),'13:40:12');
  await flush();
  assert.equal(calls.at(-1),'/api/v1/devices/clock-2/events');
  clickRoute('/');
  assert.equal(value('page-title'),'Башенные часы');
  assert.equal(detailViews.get('devices').children.length,4);
  context.window.location.pathname='/devices/clock-3';listeners.popstate();
  assert.equal(value('raw-code'),'2048 / 4095');
  assert.equal(sources.length,sourceCount);
  const currentGear=()=>detailViews.get('devices').children[0].querySelector('.device-settings');
  const gear=currentGear();
  const dialog=detailViews.get('settings-dialog');
  assert.equal(gear.hidden,false);
  emit(frame(2)); await flush();
  assert.equal(currentGear(),gear,'telemetry preserves the settings control');
  gear.clickHandler();
  await flush();
  assert.equal(dialog.open,true);
  assert.equal(calls.at(-1),'/api/v1/devices/clock-3/settings');
  const group=detailViews.get('settings-content').children[0];
  assert.equal(group.children[0].textContent,'Параметры прошивки');
  assert.equal(group.children[1].children[0].children[0].textContent,'Новый параметр');
  assert.equal(group.children[1].children[0].children[1].textContent,'42 с');
  assert.equal(group.children[1].children[1].children[1].textContent,'Да');
  dialog.getBoundingClientRect=()=>({left:10,top:20,right:110,bottom:120});
  const pointer=(target,clientX,clientY,button=0)=>({target,clientX,clientY,button});
  const inside=pointer(dialog,50,60), outside=pointer(dialog,5,10);
  const field=pointer(group,50,60);
  dialog.pointerdownHandler(field); dialog.clickHandler(field);
  assert.equal(dialog.open,true,'click inside content keeps settings open');
  dialog.pointerdownHandler(inside); dialog.clickHandler(inside);
  assert.equal(dialog.open,true,'click inside dialog bounds keeps settings open');
  dialog.pointerdownHandler(inside); dialog.clickHandler(outside);
  assert.equal(dialog.open,true,'dragging from inside to outside does not dismiss');
  dialog.pointerdownHandler(outside); dialog.pointercancelHandler(); dialog.clickHandler(outside);
  assert.equal(dialog.open,true,'cancelled pointer gesture does not dismiss');
  dialog.pointerdownHandler(pointer(dialog,5,10,2)); dialog.clickHandler(outside);
  assert.equal(dialog.open,true,'secondary button does not dismiss');
  dialog.pointerdownHandler(outside); dialog.clickHandler(outside);
  assert.equal(dialog.open,false,'click on the backdrop dismisses settings');
  assert.equal(detailViews.get('settings-content').children.length,0);
  delaySettings=true;
  currentGear().clickHandler(); await flush();
  assert.equal(dialog.open,true);
  dialog.pointerdownHandler(outside); dialog.clickHandler(outside);
  pendingSettings({ok:true,json:async()=>({schema_version:1,device_id:'clock-3',firmware_version:'late',revision:1,groups:[{title:'Запоздавшие данные',fields:[{key:'late',label:'Late',type:'integer',value:1}]}]})});
  await flush();
  assert.equal(dialog.open,false);
  assert.equal(detailViews.get('settings-content').children.length,0,'late response cannot repopulate a dismissed dialog');
  delaySettings=false;
  currentGear().clickHandler(); await flush();
  detailViews.get('settings-close').clickHandler();
  assert.equal(dialog.open,false,'close icon still dismisses settings');
  currentGear().clickHandler(); await flush();
  assert.equal(dialog.open,true,'settings can be reopened after dismissal');
  clickRoute('/devices/clock-1');
  assert.equal(dialog.open,false);
  delaySettings=true;
  assert.notEqual(currentGear(),gear);
  gear.clickHandler();
  assert.equal(dialog.open,false,'detached button cannot open settings for another device');
  currentGear().clickHandler();
  await flush();
  assert.equal(calls.at(-1),'/api/v1/devices/clock-1/settings');
  clickRoute('/devices/clock-2');
  pendingSettings({ok:true,json:async()=>({schema_version:1,device_id:'clock-1',firmware_version:'late',revision:1,groups:[{title:'Чужие данные',fields:[]}]})});
  await flush();
  assert.equal(dialog.open,false);
  assert.equal(detailViews.get('settings-content').children.length,0);
  assert.equal(value('page-title'),'Циферблат 2');
  listeners.pagehide();
  console.log('PASS dynamic settings schema and dialog reset on navigation');
  console.log('PASS navigation: same SSE, immediate sample, home and history');
  console.log('PASS fake DOM: per-device journal, revision-driven requests, link loss and refresh');
  // Main journal and limits editor share the same persistent SSE connection.
  const overviewCalls=[];
  let config={version:1,limits:{server:100,'clock-1':100,'clock-2':100,'clock-3':100,'clock-4':100}};
  let conflict=false;
  const overviewDoc={...detailDoc,body:{dataset:{}}};
  vm.runInNewContext(fs.readFileSync(require('node:path').join(__dirname,'../internal/httpapi/dashboard/app.js'),'utf8'),{
    ...context,document:overviewDoc,AbortSignal,
    fetch:async (url,options)=>{
      overviewCalls.push([url,options]);
      if (url==='/api/v1/server/events') {
        return {ok:true,json:async()=>({revision:2,limit:config.limits.server,events:[
          {source:'clock-3',code:'new_code',at:dataTime,level:'warning',message:'<b>Новый сигнал</b>'},
          {source:'server',code:'server_started',at:dataTime,level:'info',message:'Сервер запущен'}
        ]})};
      }
      assert.equal(url,'/api/v1/journals/limits');
      if (options.method==='PUT') {
        if (conflict) return {ok:false,status:409};
        const body=JSON.parse(options.body);
        assert.equal(body.version,config.version);
        assert.equal(body.confirm_prune,true);
        assert.equal(options.headers['X-LuchClock'],'dashboard');
        config={version:2,limits:body.limits};
      }
      return {ok:true,json:async()=>config};
    }
  });
  const control=id=>detailViews.get(id);
  const homeFrame={devices:clocks,server_event_revision:2};
  emit(homeFrame); await flush();
  assert.equal(value('events-title'),'Журнал сервера');
  assert.equal(overviewCalls[0][0],'/api/v1/server/events');
  assert.equal(control('event-list').children[0].children[1].textContent,'Циферблат 3 · <b>Новый сигнал</b>');
  assert.equal(control('event-list').children[0].dataset.level,'warning');
  assert.equal(value('event-status'),'','hide healthy journal count');
  emit({...homeFrame,journal_degraded:true}); await flush();
  assert.equal(value('event-status'),'Ошибка записи');
  emit(homeFrame); await flush();
  assert.equal(overviewCalls.length,1,'no reload for unchanged server revision');
  assert.equal(value('event-status'),'','hide healthy journal count');
  assert.equal(control('limits-open').hidden,false);
  control('limits-open').clickHandler(); await flush();
  const inputs=()=>control('limits-fields').children.map(label=>label.children[0]);
  const submit=()=>control('limits-form').submitHandler({preventDefault(){}});
  assert.equal(inputs().length,5);
  inputs()[0].value='0'; await submit();
  assert.equal(overviewCalls.length,2,'invalid value stays local');
  inputs()[0].value='50'; inputs()[2].value='250';
  await submit();
  assert.equal(overviewCalls.length,2,'lower limit needs confirmation');
  assert.match(value('limits-feedback'),/удалены/);
  control('limits-form').inputHandler();
  await submit();
  assert.equal(overviewCalls.length,2,'editing invalidates confirmation');
  await submit(); await flush();
  assert.equal(control('limits-dialog').open,false);
  assert.equal(config.limits.server,50);
  assert.equal(config.limits['clock-2'],250);
  assert.equal(value('event-status'),'','hide healthy journal count');
  control('limits-open').clickHandler(); await flush();
  assert.equal(inputs()[0].value,'50');
  conflict=true;
  inputs()[0].value='200'; await submit();
  assert.equal(control('limits-dialog').open,true);
  assert.equal(control('limits-reload').hidden,false);
  assert.equal(control('limits-save').disabled,true);
  assert.match(value('limits-feedback'),/другом окне/);
  control('limits-reload').clickHandler(); await flush();
  assert.equal(inputs()[0].value,'50');
  control('limits-close').clickHandler();
  listeners.pagehide();
  console.log('PASS overview, unknown event, limit validation, pruning confirmation, conflict and reload');
  // Real administrator flow on a selected device, with no background settings requests.
  const settingsCalls=[];
  const settingsViews = new Map([['device-template',views.get('device-template')]]);
  const settingView = id => getView(settingsViews,id);
  const adminDoc = {...fakeDocument,body:{dataset:{auth:'admin',device:'clock-1'}},getElementById:settingView};
  const adminWindow = {...context.window,location:{pathname:'/devices/clock-1',href:'http://localhost/devices/clock-1'}};
  let revision=3, fieldValue=10, saved=true, rejected=false;
  const snapshot = () => String(revision).padStart(32,'0');
  vm.runInNewContext(fs.readFileSync(require('node:path').join(__dirname,'../internal/httpapi/dashboard/app.js'),'utf8'),{
    ...context,document:adminDoc,window:adminWindow,AbortSignal,URL,
    fetch:async (url,options)=>{
      if (url.endsWith('/session')) return {ok:true,json:async()=>({authenticated:true,username:'operator'})};
      if (url.endsWith('/logout')) return {ok:true};
      if (url.endsWith('/events')) return {ok:true,json:async()=>journal};
      assert.equal(url,'/api/v1/devices/clock-1/settings');
      settingsCalls.push(options);
      if (options.method==='PUT') {
        const payload=JSON.parse(options.body);
        assert.equal(payload.snapshot_id,snapshot());
        assert.equal(payload.revision,revision);
        assert.equal(options.headers['X-LuchClock'],'dashboard');
        if (rejected) return {ok:false,status:409,json:async()=>({error:'settings_stale'})};
        fieldValue=payload.values.newKey;
        saved=payload.op==='save';
        revision++;
      }
      return {ok:true,json:async()=>({device_id:'clock-1',firmware_version:'test/1',revision,saved,
        editable:true,snapshot_id:snapshot(),schema_version:1,groups:[{title:'Параметры прошивки',fields:[
          {key:'newKey',type:'integer',min:1,max:12,label:'Параметр',value:fieldValue},
          {key:'correctionPolicy',type:'integer',min:0,max:2,label:'Коррекция',value:2},
          {key:'groupEnabled',type:'integer',min:0,max:1,label:'Сверка',value:0}
        ]}]})};
    }
  });
  const cog=settingView('devices').children[0].querySelector('.device-settings');
  assert.equal(cog.hidden,true,'administrator check pending');
  await flush();
  assert.equal(cog.hidden,false);
  assert.equal(settingsCalls.length,0);
  await cog.clickHandler();
  const ui=()=>settingView('settings-content').children;
  const edit=()=>ui()[0].children[1].children[0].children[1].children[0];
  const applyAction=()=>ui()[1].children[0];
  const saveAction=()=>ui()[1].children[1];
  assert.equal(edit().value,'10');
  const strategy=ui()[0].children[1].children[1].children[1].children[0];
  assert.equal(strategy.value,'2');
  assert.equal(strategy.children[2].textContent,'По NTP и скорости');
  assert.equal(applyAction().disabled,true);
  assert.equal(saveAction().disabled,true);
  edit().value='11'; edit().inputHandler();
  assert.equal(applyAction().disabled,false);
  applyAction().clickHandler();
  assert.equal(settingView('settings-close').disabled,true);
  await flush();
  assert.equal(fieldValue,11);
  assert.equal(saved,false);
  assert.equal(saveAction().disabled,false);
  saveAction().clickHandler(); await flush();
  assert.equal(saved,true);
  assert.equal(revision,5);
  assert.equal(settingsCalls.length,3);
  assert.deepEqual(JSON.parse(settingsCalls[2].body).values,{newKey:11,correctionPolicy:2,groupEnabled:0});
  rejected=true;
  edit().value='12'; edit().inputHandler(); saveAction().clickHandler(); await flush();
  assert.match(settingView('settings-message').textContent,/устарели/);
  assert.equal(ui().length,0,'stale snapshot cannot be replayed');
  settingView('settings-close').clickHandler();
  await settingView('auth-button').clickHandler();
  assert.equal(cog.hidden,true,'settings disappear on logout');
  listeners.pagehide();
  console.log('PASS administrator settings read, apply, save, stale and logout');
  const otaTest = require('node:child_process').spawnSync(process.execPath, [require('node:path').join(__dirname, 'ota_view_test.mjs')], {stdio:'inherit'});
  assert.equal(otaTest.status, 0, 'OTA polling tests');
  require('./dashboard_layout_test.cjs');
})().catch(err=>{console.error(err);process.exitCode=1});

