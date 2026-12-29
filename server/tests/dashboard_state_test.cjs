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
