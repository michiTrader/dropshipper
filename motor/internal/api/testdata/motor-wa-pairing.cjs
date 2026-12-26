// NODE_PATH=/path/to/node_modules node motor-wa-pairing.cjs
// DOM test with fake status responses, no real telephone or provider.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const { JSDOM } = require('jsdom');
const d = new JSDOM('<div id="waHeaderStatus"></div><div id="waBody"></div>');
const document = d.window.document;
const $ = s => document.querySelector(s);
const source = fs.readFileSync(path.resolve(__dirname,'../web/conexiones.js'),'utf8');
const snippet = source.slice(source.indexOf('const WA_STATES'),source.indexOf('// ----- API oficial de Meta (Cloud) -----'));
let timers=0, pending;
const ctx = vm.createContext({document,$,CN:{cfg:{whatsapp:{canal:'web'}},est:{modo_manual_nube:true}},S:{view:'conexiones'},
  esc:s=>String(s??''),ic:()=>'',setInterval:()=>++timers,clearInterval:()=>{},api:()=>new Promise(r=>{pending=r;})});
vm.runInContext(snippet,ctx);
(async()=>{
  const first={estado:'esperando_qr',vinculado:false,qr:'data:image/png;base64,AA'};
  ctx.paintWAWeb(first);
  $('#waPairDetails').open=true;
  $('#waPhone').value='000-test';
  $('#waCodeOut').textContent='TEST-CODE';
  ctx.paintWAWeb({...first,qr:'data:image/png;base64,BB'});
  assert.equal($('#waPhone').value,'000-test');
  assert.equal($('#waCodeOut').textContent,'TEST-CODE');
  assert.equal($('#waPairDetails').open,true);
  ctx.paintWAWeb({estado:'conectado',vinculado:true});
  assert.equal($('#waCodeOut'),null);
  assert.match($('#waHeaderStatus').textContent,/Conectado/);
  assert.match($('#waBody').textContent,/respuestas revisadas/);
  ctx.paintWAWeb({estado:'reconectando',vinculado:true});
  assert.match($('#waHeaderStatus').textContent,/Reconectando/);
  assert.match($('#waBody').textContent,/espera a que la conexión/);
  const p=ctx.drawWAWeb();
  ctx.stopWAPoll();
  ctx.CN.cfg.whatsapp.canal='cloud';
  $('#waBody').textContent='Cloud setup';
  pending(first);
  await p;
  assert.equal($('#waBody').textContent,'Cloud setup');
  assert.equal(timers,0,'stale request must not start a poll');
  console.log('WA pairing input and code retained; stale responses rejected; status correct.');
})().catch(e=>{console.error(e);process.exitCode=1});
