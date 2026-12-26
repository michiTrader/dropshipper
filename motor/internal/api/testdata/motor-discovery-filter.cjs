// No supplier credentials or external requests: exercise search state with a fake catalog.
const assert=require('node:assert/strict');
const fs=require('node:fs');
const vm=require('node:vm');
const path=require('node:path');
const {JSDOM}=require('jsdom');
const source=fs.readFileSync(path.join(__dirname,'../web/cazador.js'),'utf8');
const dom=new JSDOM('<div id="czDropkiller"></div>');
const d=dom.window.document;
let requests=[],nextReply;
const ctx=vm.createContext({
  window:{},$:(s,r=d)=>r.querySelector(s),$$:(s,r=d)=>[...r.querySelectorAll(s)],
  sessionStorage:{getItem:()=>null,setItem(){}},esc:s=>String(s??''),
  post:async(p,input)=>{requests.push({p,input});if(nextReply){const deferred=nextReply;nextReply=null;return deferred;}return {productos:[],cursor_siguiente:'next',revisados:5}},
});
vm.runInContext(source,ctx);
const state=()=>vm.runInContext('CZ',ctx);
const draw=()=>vm.runInContext('drawDropkiller(true)',ctx);
const find=(s)=>d.querySelector(s);
const doSearch=(more=false)=>vm.runInContext('runDkSearch(false,'+more+')',ctx);
(async()=>{
  state().discovery={nichos:[{nombre:'Hogar',id:'hogar'}],temporadas:[{nombre:'Navidad',id:'navidad'}]};
  draw();
  state().search.query='decoración';
  await doSearch();
  assert(find('#dkMore'));
  find('#dkSeason').value='navidad';find('#dkSeason').onchange({target:find('#dkSeason')});
  assert(!find('#dkMore'));
  assert.match(find('#dkResults').textContent,/Cambiaste la búsqueda/);
  const count=requests.length;await doSearch(true);assert.equal(requests.length,count);
  await doSearch();assert.equal(requests.at(-1).input.temporada,'navidad');assert(find('#dkMore'));
  await doSearch(true);assert.equal(requests.at(-1).input.cursor,'next');
  let resolve;nextReply=new Promise(r=>{resolve=r});
  const inflight=doSearch();
  find('#dkNiche').value='hogar';find('#dkNiche').onchange({target:find('#dkNiche')});
  resolve({productos:[],cursor_siguiente:'old'});
  await inflight;
  assert(!find('#dkMore'));assert.match(find('#dkResults').textContent,/Cambiaste la búsqueda/);
  assert.equal((source.match(/\$\(id, panel\)\.onchange/g)||[]).length,1,'filter binding must not leak into unrelated modal code');
  dom.window.close();
  console.log('Catalog filters: stale results and pagination blocked, changed settings preserved.');
})().catch(e=>{console.error(e);process.exitCode=1});
