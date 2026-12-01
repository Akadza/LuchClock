'use strict';
const fs=require('node:fs'),vm=require('node:vm'),assert=require('node:assert/strict');
const html=fs.readFileSync('src/web/web_ui.h','utf8');
const js=html.match(/<script>([\s\S]*?)<\/script>/)[1];
let now=1000,revision=1,uptime=10,failLog=false,advanceDuringLog=false,delayLog=null;
const calls=[];
function node(){return {textContent:'',children:[],classList:{add(){}},append(...els){this.children.push(...els)},appendChild(el){this.children.push(el)},prepend(el){this.children.unshift(el)},replaceChildren(){this.children=[]}}}
const root=node();
const ctx=vm.createContext({
  performance:{now:()=>now},document:{createElement:node},$:()=>root,text:(id,v)=>{root.textContent=v;},
  refreshPending:false,settingsLoading:false,statusFailures:0,lastStatus:null,lastLogSignature:'',
  lastLogRevision:null,lastLogAt:-Infinity,logRetryAt:0,
  renderStatus(s){ctx.lastStatus=s;},
  request:async(path)=>{
    calls.push(path);
    if(path==='/api/status')return {ok:true,json:async()=>({event_revision:revision,uptime_seconds:uptime,clock_hour_known:false})};
    if(path!=='/api/events')throw Error('unexpected path '+path);
    if(failLog)return {ok:false};
    const captured=revision;
    if(advanceDuringLog){revision++;advanceDuringLog=false;}
    if(delayLog)await delayLog;
    return {ok:true,json:async()=>({event_revision:captured,events:[{message:'Event '+captured,level:'critical',time:'10:00:00'}]})};
  }
});
vm.runInContext(js.slice(js.indexOf('async function refresh()'),js.indexOf('async function errorMessage(')),ctx);
vm.runInContext(js.slice(js.indexOf('async function loadLog()'),js.indexOf('let settingFields=')),ctx);
const refresh=()=>vm.runInContext('refresh()',ctx);
const logCalls=()=>calls.filter(x=>x==='/api/events').length;
(async()=>{
  await refresh();assert.equal(logCalls(),1,'initial status loads journal');
  assert.equal(root.children[0].children[0].textContent,'Event 1');
  now+=400;await refresh();assert.equal(logCalls(),1,'unchanged revision does not reload');
  revision++;now+=400;await refresh();assert.equal(logCalls(),2,'new event even with unchanged hour');
  revision++;advanceDuringLog=true;now+=400;await refresh();assert.equal(logCalls(),3);
  now+=400;await refresh();assert.equal(logCalls(),4,'acknowledge returned revision, not future events');
  revision++;failLog=true;now+=400;await refresh();assert.equal(logCalls(),5);
  failLog=false;now+=400;await refresh();assert.equal(logCalls(),5,'retry backoff');
  now+=1000;await refresh();assert.equal(logCalls(),6,'failed journal request is retried');
  revision++;let release;delayLog=new Promise(r=>{release=r;});
  now+=400;const pending=refresh();await new Promise(r=>setImmediate(r));
  const before=calls.length;await refresh();assert.equal(calls.length,before,'no overlapping status while journal in flight');
  release();await pending;delayLog=null;
  uptime=1;now+=400;await refresh();assert.equal(logCalls(),8,'reboot invalidates acknowledged revision');
  now+=10000;await refresh();assert.equal(logCalls(),9,'periodic reconciliation');
  assert.equal(root.children[0].children[0].textContent,'Event '+revision);
  console.log('Event journal revision, retry, reboot and serialization OK');
})().catch(e=>{console.error(e);process.exitCode=1;});

// Test the real startup timer, keeping immediate refresh and command guards.
const timerSource=js.slice(js.lastIndexOf('\nrefresh();'),js.lastIndexOf('setInterval(() => {'));
let refreshes=0,interval=0,poll;
const timerCtx=vm.createContext({refresh:()=>refreshes++,setInterval:(fn,ms)=>{poll=fn;interval=ms;},modeRequestPending:false,commandPending:false,settingsBusy:false,calibrationBusy:false});
vm.runInContext(timerSource,timerCtx);
assert.equal(refreshes,1);assert.equal(interval,1000);
poll();assert.equal(refreshes,2);
for(const key of ['modeRequestPending','commandPending','settingsBusy','calibrationBusy']){timerCtx[key]=true;poll();assert.equal(refreshes,2);timerCtx[key]=false;}
