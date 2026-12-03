'use strict';
const fs=require('node:fs'),vm=require('node:vm'),assert=require('node:assert/strict');
const html=fs.readFileSync('src/web/web_ui.h','utf8');
const js=html.match(/<script>([\s\S]*?)<\/script>/)[1];
new vm.Script(js);
const sockets=[];
class FakeSocket{
  static OPEN=1;
  constructor(url){this.url=url;this.readyState=0;this.sent=[];sockets.push(this);}
  send(text){assert.equal(this.readyState,1);this.sent.push(text);}
  close(){this.readyState=3;}
  open(){this.readyState=1;this.onopen();}
  reply(data){this.onmessage({data});}
}
let expiry,marker=true,httpCalls=0;
const ctx=vm.createContext({
  WebSocket:FakeSocket,location:{host:'esp.local',hash:'#ws-probe'},
  document:{querySelector:()=>marker},
  setTimeout(fn){expiry=fn;return 1;},clearTimeout(){},
  AbortController:class{abort(){}},
  fetch:async()=>{httpCalls++;return {ok:true,status:200,text:async()=>'{"http":true}'};}
});
vm.runInContext(js.slice(js.indexOf('let probeSocket='),js.indexOf('async function refresh()')),ctx);
const request=(path,options)=>ctx.request(path,options);
(async()=>{
  let p=request('/api/status');assert.equal(sockets.length,1);
  await assert.rejects(request('/api/events'),/already pending/);
  const a=sockets[0];assert.equal(a.url,'ws://esp.local/api/probe/ws');
  a.open();assert.deepEqual(a.sent,['status']);a.reply('{"ok":1}');
  assert.equal((await (await p).json()).ok,1);
  p=request('/api/events');assert.equal(sockets.length,1);
  assert.deepEqual(a.sent,['status','events']);a.reply('{"events":[]}');await p;
  p=request('/api/status');expiry();await assert.rejects(p,/timeout/);
  assert.equal(a.readyState,3);
  p=request('/api/status');assert.equal(sockets.length,2);
  sockets[1].open();sockets[1].reply('{"ok":2}');await p;
  await request('/api/settings');assert.equal(httpCalls,1);
  await request('/api/status',{method:'POST'});assert.equal(httpCalls,2);
  marker=false;await request('/api/status');assert.equal(httpCalls,3);
  marker=true;ctx.location.hash='';await request('/api/status');assert.equal(httpCalls,4);
  console.log('WS request reuse, no overlap, timeout/reconnect, HTTP gate OK');
})().catch(e=>{console.error(e);process.exitCode=1;});
