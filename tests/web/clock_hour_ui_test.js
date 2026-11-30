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
