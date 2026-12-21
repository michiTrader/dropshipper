const {JSDOM}=require('jsdom'),assert=require('node:assert/strict'),https=require('node:https');
const origin=process.env.DS_TEST_ORIGIN,session=process.env.DS_TEST_SESSION;
function request(path,options={}){
 return new Promise((resolve,reject)=>{
  const r=https.request(origin+path,{method:options.method||'GET',rejectUnauthorized:false,headers:{...options.headers,Origin:origin,Cookie:'__Host-ds_saas_session='+session}},res=>{
   const chunks=[];res.on('data',c=>chunks.push(c));res.on('end',()=>{const body=Buffer.concat(chunks).toString();resolve({status:res.statusCode,ok:res.statusCode>=200&&res.statusCode<300,text:async()=>body,json:async()=>JSON.parse(body)})})
  });r.on('error',reject);r.end(options.body)
 })
}
(async()=>{
 const html=await(await request('/saas/')).text();
 const dom=new JSDOM(html,{url:origin+'/saas/?negocios=1',runScripts:'dangerously',pretendToBeVisual:true});
 const w=dom.window,d=w.document,el=id=>d.getElementById(id),errors=[];
 w.addEventListener('error',e=>errors.push(e.message));w.confirm=()=>true;w.fetch=request;
 // jsdom does not implement native dialog methods; use the DOM open state.
 w.HTMLDialogElement.prototype.showModal=function(){this.setAttribute('open','')};
 w.HTMLDialogElement.prototype.close=function(){this.removeAttribute('open')};
 const until=async(fn,msg)=>{for(let i=0;i<250;i++){if(fn())return;await new Promise(r=>setTimeout(r,12))}throw Error(msg+'; '+errors.join('; '))};
 const submit=id=>el(id).dispatchEvent(new w.Event('submit',{bubbles:true,cancelable:true}));
 try{
  for(const name of ['money','operations','whatsapp','inbox','assistant','app','isolated']){const s=d.createElement('script');s.textContent=await(await request('/saas/'+name+'.js')).text();d.body.append(s)}
  await until(()=>!el('team-open').hidden&&!el('motor-real-open').hidden,'connected business hub');
  assert(el('saas-modules').hidden);assert.equal(el('motor-real-open').textContent,'Entrar al panel');
  el('team-open').click();await until(()=>el('team-members').textContent.includes('brother@gmail.com'),'team list');
  assert(el('team-dialog').open);assert(!el('transfer-form').hidden);
  el('rename-business').elements.nombre.value='Vantora Store';submit('rename-business');await until(()=>el('business-name').textContent==='Vantora Store','renamed');
  el('invite-form').elements.correo.value='colleague@gmail.com';submit('invite-form');await until(()=>el('team-invites').textContent.includes('colleague@gmail.com'),'invitation');
  el('team-invites').querySelector('button').click();await until(()=>!el('team-invites').textContent.includes('colleague@gmail.com'),'cancel invitation');
  el('transfer-form').elements.confirmacion.value='Vantora Store';submit('transfer-form');
  await until(()=>!el('no-business').hidden,'former owner lost access');
  assert(!el('team-dialog').open);assert.deepEqual(errors,[]);
  console.log('Team DOM: connected business, rename, invite, cancel, transfer and old owner access removal passed');
 }finally{dom.window.close()}
})().catch(e=>{console.error(e);process.exitCode=1});
