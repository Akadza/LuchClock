import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
const script=await readFile(new URL('../internal/httpapi/dashboard/ota.js',import.meta.url),'utf8');
const {startOTA}=await import('data:text/javascript;base64,'+Buffer.from(script).toString('base64'));
class Element {
  children=[];
  textContent='';
  append(...items){this.children.push(...items);}
  replaceChildren(...items){this.children=items;}
}
const views=new Map(['ota-status','ota-jobs','ota-releases'].map(key=>[key,new Element()]));
globalThis.document={getElementById:id=>views.get(id),createElement:()=>new Element()};
const requests=[],timers=new Map();
let nextTimer=0;
globalThis.setTimeout=(fn,ms)=>{const id=++nextTimer;timers.set(id,{fn,ms});return id;};
globalThis.clearTimeout=id=>timers.delete(id);
globalThis.fetch=(url,options)=>new Promise(resolve=>requests.push({url,options,resolve}));
const flush=async()=>{for(let i=0;i<8;i++)await Promise.resolve();};
const payload={enabled:true,jobs:[],releases:[{firmware_version:'version1',channel:'test',size_bytes:1024,sha256:'abc'}]};
const success=()=>({ok:true,status:200,json:async()=>payload});
const tick=async()=>{
  const entry=[...timers].find(([,t])=>t.ms===3000);
  assert(entry,'one polling timer');
  timers.delete(entry[0]);entry[1].fn();await flush();
};
let denied=0;
const stop=startOTA(()=>denied++);
assert.equal(requests.length,1);
requests[0].resolve(success());await flush();
assert.equal(views.get('ota-releases').children[0].children[0].textContent,'version1');
const row=views.get('ota-releases').children[0];
await tick();
requests[1].resolve(success());await flush();
assert.equal(views.get('ota-releases').children[0],row,'unchanged data must not replace rows');
await tick();
stop();
assert(requests[2].options.signal.aborted);
assert.equal(timers.size,1,'in-flight deadline is cleaned in finally');
requests[2].resolve(success());await flush();
assert.equal(timers.size,0);
assert.equal(views.get('ota-releases').children.length,0,'late response must not restore private data');
const stop2=startOTA(()=>denied++);
requests[3].resolve({ok:false,status:401});await flush();
assert.equal(denied,1);
assert.equal(timers.size,0);
assert.equal(views.get('ota-jobs').children.length,0);
stop2();
console.log('PASS OTA polling: stable rows, abort, stale response, authorization revoked');
