// Unit check for shell version integrity, private routes and offline recovery.
const assert = require('node:assert/strict');
const vm = require('node:vm');
const fs = require('node:fs');
const path = require('node:path');
const web = path.resolve(__dirname, '../web');
const hooks = {};
const cache = {match: async p => p==='/' || p==='/app.js' ? 'shell:'+p : undefined};
let network = 0;
const ctx = {
 self:{location:{origin:'https://motor.test'},addEventListener:(k,f)=>hooks[k]=f},
 caches:{open:async()=>cache},URL,Response,
 fetch:async()=>{network++; return 'network';}
};
vm.runInNewContext(fs.readFileSync(path.join(web,'service-worker.js'),'utf8'),ctx);
function request(p, mode='cors', method='GET') {
 let result;
 hooks.fetch({request:{url:'https://motor.test'+p,method,mode},respondWith:p=>result=p});
 return result;
}
(async()=>{
 assert.equal(await request('/','navigate'),'shell:/');
 assert.equal(await request('/app.js'),'shell:/app.js');
 assert.equal(network,0,'cached shell must not mix releases');
 for (const [p,m,method] of [['/saas/','navigate'],['/api/estado'],['/media/customer'],['/webhook/test'],['/?token=secret','navigate'],['/app.js?v=next'],['/api/pedidos','cors','POST']]) assert.equal(request(p,m,method),undefined,p+' must bypass cache');
 console.log('PWA shell coherence and private-data bypass OK');
})().catch(e=>{console.error(e);process.exitCode=1});

// Initial network failure should reveal retry UI, then recover once online.
// Evaluate the real startup code, without unrelated notification logic.
(async()=>{
 const source = fs.readFileSync(path.join(web,'boot.js'),'utf8');
 const code = source.slice(source.indexOf('let starting = false;'),source.indexOf('// Avisos del Motor:'));
 const events={}, handlers={}, elements={};
 const el = (id,hidden=true) => {
  let state=hidden;
  return elements[id]={disabled:false,classList:{contains:()=>state,add:()=>state=true,remove:()=>state=false},addEventListener:(k,f)=>handlers[k]=f};
 };
 el('#startupError'); el('#login'); el('#app'); el('#startupRetry',false);
 let attempts=0;
 const boot=async()=>{
  attempts++;
  if (attempts===1) throw Error('offline');
  elements['#startupError'].classList.add('hidden');elements['#app'].classList.remove('hidden');
 };
 vm.runInNewContext(code,{$:id=>elements[id],window:{addEventListener:(k,f)=>events[k]=f},boot,toast:()=>{}});
 events.DOMContentLoaded();
 await new Promise(resolve=>setImmediate(resolve));
 assert.equal(elements['#startupError'].classList.contains('hidden'),false);
 assert.equal(elements['#startupRetry'].disabled,false);
 events.online();handlers.click();
 await new Promise(resolve=>setImmediate(resolve));
 assert.equal(attempts,2,'concurrent attempts must coalesce');
 assert.equal(elements['#app'].classList.contains('hidden'),false);
 assert.equal(elements['#startupError'].classList.contains('hidden'),true);
 console.log('Mobile offline startup and reconnect OK');
})().catch(e=>{console.error(e);process.exitCode=1});
