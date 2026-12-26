const assert=require('node:assert/strict');
const fs=require('node:fs');
const vm=require('node:vm');
const path=require('node:path');
const {JSDOM}=require('jsdom');
const ui=path.join(__dirname,'../ui');
const html=fs.readFileSync(path.join(ui,'index.html'),'utf8');
const source=fs.readFileSync(path.join(ui,'app.js'),'utf8');
const dom=new JSDOM(html);
const d=dom.window.document;
const $=id=>d.getElementById(id);
let reply,requests=0;
const state={sessionGeneration:0,active:{id:'a'}};
const ctx=vm.createContext({state,$,visible:(id,show)=>{$(id).hidden=!show},
  node:(tag,text)=>{const el=d.createElement(tag);if(text!==undefined)el.textContent=text;return el},
  fetch:async()=>{requests++;return await reply},
  signedOut:()=>{state.active=null;state.sessionGeneration++}
});
vm.runInContext(source.slice(source.indexOf('let motorOverviewGeneration'),source.indexOf('async function loadCatalog')),ctx);
const load=()=>ctx.loadMotorOverview(state.active);
const set=(obj)=>reply={ok:true,status:200,json:async()=>obj};
const counts=()=>$('motor-overview-counts').textContent;
(async()=>{
  set({estado:'sin_asignar'});await load();
  assert.match($('motor-overview-status').textContent,/aún no tiene Motor/);
  assert($('motor-real-open').hidden);
  set({estado:'motor_aislado_reservado'});$('motor-overview-refresh').click();await new Promise(r=>setTimeout(r,0));
  assert.match($('motor-overview-status').textContent,/Pendiente/);
  assert.equal(requests,2);
  ctx.clearMotorOverview();
  set({estado:'motor_aislado',resumen:{chats_hoy:7,por_aprobar:1,borradores:2,pedidos_mes:8}});await load();
  assert.match(counts(),/Chats hoy7/);assert($('motor-panel-link').hidden);
  let resolve;reply=new Promise(r=>{resolve=r});const old=load();
  ctx.clearMotorOverview();state.active={id:'b'};
  set({estado:'motor_real'});await load();
  resolve({ok:true,status:200,json:async()=>({estado:'motor_aislado',resumen:{chats_hoy:99,por_aprobar:99,borradores:99,pedidos_mes:99}})});
  await old;assert.equal(counts(),'');assert.equal($('motor-real-open').hidden,false);
  dom.window.close();
  console.log('Motor overview: useful status and refresh, no stale cross-business data.');
})().catch(e=>{console.error(e);process.exitCode=1});
