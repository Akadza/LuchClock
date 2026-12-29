const assert=require('node:assert/strict'),vm=require('node:vm'),fs=require('node:fs');
class Element {
 constructor(){this.dataset={}; this.nodes=[]; this.children=[]; this.textContent=''; this.style={setProperty:(name,value)=>this.angleValue=value};this.classList={toggle:(name,value)=>this.hasSample=value};}
 querySelector(key){return this.nodes[key]??(this.nodes[key]=new Element())}
 cloneNode(){return new Element()}
 append(node){this.children.push(node)}
 replaceChildren(...nodes){this.children=nodes}
 setAttribute(name,value){this[name]=value}
 removeAttribute(name){delete this[name]}
}
const views=new Map(['device-template','devices','connection','connection-text','server-time'].map(id=>[id,new Element()]));
views.get('connection').dataset.state='waiting';views.get('device-template').content={firstElementChild:new Element()};
const fakeDocument={getElementById:id=>views.get(id),createElement:()=>new Element(),createTextNode:text=>({textContent:text})};
const sources=[];class FakeSource {constructor(url){this.url=url;sources.push(this)}addEventListener(key,fn){this[key]=fn}close(){this.closed=true}}
const clocks=[0,1024,2048,3072].map((a,i)=>({id:'clock-'+(i+1),online:true,telemetry:{raw_angle:a,source:'simulator',received_at:'2026-12-29T13:40:12+03:00'}}));
let timeoutFn;const listeners={};const context={document:fakeDocument,EventSource:FakeSource,window:{addEventListener:(key,fn)=>listeners[key]=fn},setTimeout:fn=>{timeoutFn=fn;return 1},clearTimeout:()=>{},Intl,Date,JSON,Map,Set};
vm.runInNewContext(fs.readFileSync(require('node:path').join(__dirname, '../internal/httpapi/dashboard/app.js'),'utf8'),context);
const cards=views.get('devices').children;
const currentTime=()=>views.get('server-time').textContent;
const dataTime='2026-12-29T13:40:12.123456789+03:00';
const reading=i=>cards[i].querySelector('.clock-reading').textContent;
const note=i=>cards[i].querySelector('.reading-note').textContent;
assert.equal(cards.length,4);assert.equal(currentTime(),'—');assert.equal(reading(0),'10:10');assert.equal(note(0),'Пример · нет данных');
for (let i=0;i<4;i++) assert.equal(cards[i].querySelector('.device-link').href,'/devices/clock-'+(i+1));
const emit=(data,src=sources.at(-1))=>src.devices({data:JSON.stringify({server_time:dataTime,...data})});
emit({devices:clocks});
assert.equal(currentTime(),'13:40:12');
assert.equal(cards[0].dataset.state,'online');assert.equal(reading(0),'12:00');assert.equal(reading(1),'03:00');
assert.equal(cards[1].querySelector('.hour-hand').transform,'rotate(90 80 80)');
assert.equal(cards[1].querySelector('.minute-hand').transform,'rotate(0 80 80)');
emit({devices:clocks.map(d=>({...d,online:false}))});assert.equal(cards[0].dataset.state,'offline');assert.equal(note(0),'Демо · последнее');
sources[0].onerror();assert.equal(currentTime(),'—');assert.equal(cards[0].dataset.state,'unknown');assert.equal(reading(1),'03:00');
timeoutFn();assert.equal(sources[0].closed,true);assert.equal(sources.length,2);
emit({devices:clocks});assert.equal(currentTime(),'13:40:12');
emit({devices:clocks.map((d,i)=>i===0?{...d,telemetry:{...d.telemetry,raw_angle:4096}}:d)});assert.equal(currentTime(),'—');
emit({devices:clocks.map((d,i)=>i===0?{...d,telemetry:{...d.telemetry,raw_angle:4095}}:d)});assert.equal(reading(0),'11:59');
emit({devices:clocks.map(d=>({id:d.id,online:false}))});assert.equal(note(0),'Пример · нет данных');assert.equal(reading(0),'10:10');
listeners.pagehide();assert.equal(sources[1].closed,true);
console.log('PASS fake DOM: server time, demo hands, waiting, live, offline, disconnected, watchdog, reconnect, malformed frame, pagehide');

const detailViews=new Map(['device-template','devices','connection','connection-text','server-time','page-title','nav-clock-3','device-nav','device-diagnostics','device-status-panel','device-events','raw-code','sensor-angle','sample-source','sample-time','sample-status','event-list','event-empty','event-status'].map(id=>[id,new Element()]));
detailViews.get('connection').dataset.state='waiting';
detailViews.get('device-template').content={firstElementChild:new Element()};
const detailDoc={...fakeDocument,body:{dataset:{device:'clock-3'}},getElementById:id=>detailViews.get(id)};
vm.runInNewContext(fs.readFileSync(require('node:path').join(__dirname,'../internal/httpapi/dashboard/app.js'),'utf8'),{...context,document:detailDoc});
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
listeners.pagehide();
console.log('PASS fake DOM: detail routing, selected device, diagnostics, stale samples, missing samples, malformed frame');

(async () => {
  const calls=[];
  let journal={revision:1,limit:100,events:[{code:'link_online',at:dataTime}]};
  const sourceDoc={...detailDoc};
  vm.runInNewContext(fs.readFileSync(require('node:path').join(__dirname,'../internal/httpapi/dashboard/app.js'),'utf8'),{
    ...context,document:sourceDoc,AbortSignal,
    fetch:async url=>{calls.push(url);return {ok:true,json:async()=>journal}}
  });
  const flush=()=>new Promise(resolve=>setImmediate(resolve));
  const frame=rev=>({devices:clocks.map(d=>({...d,event_revision:d.id==='clock-3'?rev:0}))});
  emit(frame(1)); await flush();
  assert.equal(calls.length,1);
  assert.equal(calls[0],'/api/v1/devices/clock-3/events');
  assert.equal(detailViews.get('event-list').children.length,1);
  assert.equal(detailViews.get('event-list').children[0].children[1].textContent,'Связь установлена');
  assert.equal(value('event-status'),'1 / 100 · RAM сервера');
  emit(frame(1)); await flush(); assert.equal(calls.length,1);
  journal={revision:2,limit:100,events:[{code:'link_offline',at:dataTime}]};
  emit(frame(2)); await flush(); assert.equal(calls.length,2);
  assert.equal(detailViews.get('event-list').children[0].dataset.level,'warning');
  sources.at(-1).onerror(); assert.equal(value('event-status'),'Журнал не обновляется');
  emit(frame(2)); await flush(); assert.equal(calls.length,3);
  listeners.pagehide();
  console.log('PASS fake DOM: per-device journal, revision-driven requests, link loss and refresh');
  require('./dashboard_layout_test.cjs');
})().catch(err=>{console.error(err);process.exitCode=1});
