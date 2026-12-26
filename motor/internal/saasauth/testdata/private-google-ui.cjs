const assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm'),path=require('node:path'),{JSDOM}=require('jsdom');
const root=path.join(__dirname,'../ui');
const html=fs.readFileSync(path.join(root,'index.html'),'utf8'),source=fs.readFileSync(path.join(root,'app.js'),'utf8');
const auth=source.slice(source.indexOf("$('pilot-recovery')?.addEventListener"),source.indexOf('// Installing the isolated SaaS'));
(async()=>{
 for(const method of ['pilot','google_pilot','google']){
  const dom=new JSDOM(html),d=dom.window.document,$=id=>d.getElementById(id);
  const ctx=vm.createContext({$,visible:(id,show)=>{$(id).hidden=!show},api:async p=>{if(p==='/auth/method')return{metodo:method};throw Error('unauthorized')},flagError:()=>{},notice:()=>{},enterAccount:()=>{}});
  vm.runInContext(auth,ctx);
  await new Promise(r=>setTimeout(r,0));
  assert.equal($('google-login').hidden,method==='pilot');
  assert.equal($('pilot-login').hidden,method!=='pilot');
  assert.equal($('pilot-recovery').hidden,method!=='google_pilot');
  if(method==='google_pilot'){$('pilot-recovery').click();assert(!$('pilot-login').hidden);assert($('pilot-recovery').hidden)}
  dom.window.close();
 }
 console.log('Private Google, recovery and legacy key login modes displayed correctly.');
})().catch(e=>{console.error(e);process.exitCode=1});
