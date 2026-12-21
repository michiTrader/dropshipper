const assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm'),path=require('node:path');
const {JSDOM}=require('jsdom');
const ui=path.join(__dirname,'../ui');
const dom=new JSDOM(fs.readFileSync(path.join(ui,'index.html'),'utf8'));
const document=dom.window.document,$=id=>document.getElementById(id);
const state={active:{id:'alpha'},generation:0};
let calls=[],pending,hold=false,signouts=0,active=true;
const resp=data=>({ok:true,status:200,json:async()=>data});
const ctx=vm.createContext({document,$,state,window:dom.window,
 visible:(id,v)=>{$(id).hidden=!v},node:(tag,text,cls)=>{let el=document.createElement(tag);if(text!==undefined)el.textContent=text;if(cls)el.className=cls;return el},
 canLeaveOperations:()=>true,resetOperations:()=>{},closeEditor:()=>{},setModule:()=>{},loadCatalog:async()=>{},flagError:()=>{},signedOut:()=>{signouts++},confirm:()=>true,
 fetch:async(p,o)=>{calls.push([p,o]);if(hold)return new Promise(r=>pending=r);const label=p.includes('/alpha/')?'Alpha':'Beta';
 if(p.endsWith('/active')){active=JSON.parse(o.body).activo;return resp({sku:'sku',activo:active})}
 if(p.includes('/catalog?'))return resp({productos:[{sku:'sku',nombre:label,activo:active}],mas:false});
 if(p.includes('/messages?'))return resp({contacto:{nombre:label},mensajes:[{id:p.endsWith('before=0')?2:1,texto:p.endsWith('before=0')?'recent':'older'}],mas:p.endsWith('before=0')});
 return resp({contactos:[{phone:'555',nombre:label}],mas:false});
 }});
vm.runInContext(fs.readFileSync(path.join(ui,'isolated.js'),'utf8'),ctx);
const tick=()=>new Promise(r=>setTimeout(r,0));
(async()=>{
 $('motor-isolated-open').click();await tick();assert.match($('isolated-data').textContent,/Alpha/);
 assert($('saas-modules').hidden);$('isolated-data').querySelector('button').click();await tick();
 assert.equal(active,false);assert.match($('isolated-data').textContent,/Inactivo/);assert.equal(calls[1][1].method,'PUT');
 $('isolated-chats').click();await tick();$('isolated-data').querySelector('button').click();await tick();
 assert.match($('isolated-messages').textContent,/recent/);$('isolated-older').click();await tick();
 assert.match($('isolated-messages').textContent,/olderrecent/);
 hold=true;$('isolated-reload').click();await tick();const late=pending;
 dom.window.isolatedMotor.reset();state.active={id:'beta'};hold=false;$('motor-isolated-open').click();await tick();
 late(resp({contactos:[{phone:'555',nombre:'Alpha private'}],mas:false}));await tick();
 assert.match($('isolated-data').textContent,/Beta/);assert(!document.body.textContent.includes('Alpha private'));assert.equal($('isolated-messages').textContent,'');
 hold=true;$('isolated-reload').click();await tick();const old=pending;dom.window.isolatedMotor.reset();state.active={id:'alpha'};old({status:401});await tick();assert.equal(signouts,0);
 assert($('motor-isolated-panel').hidden);assert(!$('saas-modules').hidden);
 dom.window.close();console.log('Isolated Motor UI: catalog mutation, chat pagination, stale cross-business response and sign-out guards passed');
})().catch(e=>{console.error(e);process.exitCode=1});
