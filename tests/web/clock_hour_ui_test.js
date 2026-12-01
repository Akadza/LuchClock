'use strict';
const fs=require('node:fs'),vm=require('node:vm'),assert=require('node:assert/strict');
const html=fs.readFileSync('src/web/web_ui.h','utf8');
const js=html.match(/<script>([\s\S]*?)<\/script>/)[1];
new vm.Script(js); // Syntax check for the entire production UI script.
const source=js.match(/function syncClockHourSelect\(s,reset=false\)\{[\s\S]*?\n\}/)[0];
const select={value:''};
const ctx=vm.createContext({$:()=>select});
vm.runInContext('let clockHourDraft=false;'+source,ctx);
function run(s,reset){ctx.status=s;ctx.reset=reset;vm.runInContext('syncClockHourSelect(status,reset)',ctx);}
run({clock_hour_known:true,clock_hour:4},true);assert.equal(select.value,'4');
run({clock_hour_known:true,clock_hour:0},false);assert.equal(select.value,'0');
run({clock_hour_known:false,clock_hour:-1},false);assert.equal(select.value,'');
select.value='7';vm.runInContext('clockHourDraft=true',ctx);
run({clock_hour_known:true,clock_hour:4},false);assert.equal(select.value,'7');
run({clock_hour_known:true,clock_hour:4},true);assert.equal(select.value,'4');
run(null,true);assert.equal(select.value,'');
assert.equal((html.match(/id="clockHourSelect"/g)||[]).length,1);
assert.ok(html.indexOf('id="clockHourSelect"')>html.indexOf('id="settingsModal"'));
assert.ok(html.includes('<option value="">—</option>'));
console.log('Clock hour UI synchronization OK');

 // Exercise the real renderStatus, not a duplicate formatter.
const rendered={},nodes={};
const noop=()=>{};
const renderCtx=vm.createContext({
  text:(id,value)=>{rendered[id]=String(value);},
  $:id=>nodes[id]||(nodes[id]={textContent:''}),
  performance:{now:()=>1000},clockValid:false,clockBase:0,clockAt:0,
  calibrationBusy:false,settingsBusy:false,modeRequestPending:true,currentMode:'off',
  lastStatus:null,pendingAction:'',syncClockHourSelect:noop,tickClock:noop,
  formatUptime:()=>'',loadLog:noop,updateSettingsButtons:noop,updateProgress:noop,updateManualButtons:noop
});
vm.runInContext(js.slice(js.indexOf('function renderStatus(s)'),js.indexOf('function showMode(')),renderCtx);
function render(overrides){
  renderCtx.status={mode:'off',motor_state:'stopped',ntp_synced:true,ntp_recent:true,clock_ms:31500000,
    encoder_connected:true,encoder_valid:true,encoder_healthy:true,encoder_type:'ace128',
    encoder_resolution:128,clock_hour_known:true,clock_hour:0,encoder_minutes:0,...overrides};
  vm.runInContext('renderStatus(status)',renderCtx);
}
render({});assert.equal(rendered.hands,'12:00');
render({clock_hour:4,encoder_minutes:16});assert.equal(rendered.hands,'04:16');
render({clock_hour_known:false,clock_hour:-1,encoder_minutes:16});assert.equal(rendered.hands,'--:16');
render({encoder_valid:false,encoder_minutes:-1});assert.equal(rendered.hands,'--:--');
render({encoder_healthy:false,clock_hour:11,encoder_minutes:59});assert.equal(rendered.hands,'11:59');
assert.equal(rendered.diagSummary,'');
render({ntp_recent:false});assert.equal(rendered.diagSummary,'');
assert.ok(html.includes('Положение стрелок'));
assert.ok(!html.includes('Время синхронизировано · энкодер:'));
console.log('Hands display and concise diagnostics OK');

let logRefreshes=0;renderCtx.loadLog=()=>{++logRefreshes;};
render({clock_hour_known:true});assert.equal(logRefreshes,0);
render({clock_hour_known:false,clock_hour:-1});assert.equal(logRefreshes,1);
render({clock_hour_known:false,clock_hour:-1});assert.equal(logRefreshes,1);
render({clock_hour_known:true});assert.equal(logRefreshes,1);
render({clock_hour_known:false,clock_hour:-1,auto_fault:true});assert.equal(logRefreshes,2);
console.log('Hour loss refreshes journal once per observed transition');
