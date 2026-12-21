const {JSDOM}=require('jsdom');
const assert=require('node:assert/strict');
const https=require('node:https');
const origin=process.env.DS_TEST_ORIGIN;
assert.match(origin,/^https:\/\/127\.0\.0\.1:\d+$/);
let session=process.env.DS_TEST_SESSION,hold=false,heldStatus=0,released=null,overviewRequests=0;
function request(path,options={}){
  assert(path.startsWith('/')&&!path.startsWith('//'));
  return new Promise((resolve,reject)=>{
    const r=https.request(origin+path,{method:options.method||'GET',rejectUnauthorized:false,headers:{...options.headers,Origin:origin,Cookie:'__Host-ds_saas_session='+session}},res=>{
      for(const cookie of res.headers['set-cookie']||[])if(cookie.startsWith('__Host-ds_saas_session='))session=cookie.split(';')[0].slice('__Host-ds_saas_session='.length);
      const chunks=[];res.on('data',c=>chunks.push(c));res.on('end',()=>{
        const body=Buffer.concat(chunks).toString('utf8');
        resolve({status:res.statusCode,ok:res.statusCode>=200&&res.statusCode<300,text:async()=>body,json:async()=>JSON.parse(body)})
      })
    });r.on('error',reject);r.end(options.body)
  });
}
async function main(){
  const html=await (await request('/saas/')).text();
  const dom=new JSDOM(html,{url:origin+'/saas/',runScripts:'dangerously'});
  const w=dom.window,d=w.document,el=id=>d.getElementById(id),errors=[];
  w.addEventListener('error',e=>errors.push(e.message));w.confirm=()=>true;
  w.fetch=async(path,options)=>{
    const delay=path.endsWith('/motor/overview')&&hold;
    const delayedStatus=delay?heldStatus:0;
    if(delay){hold=false;heldStatus=0;}
    const result=await request(path,options);
    if(path.endsWith('/motor/overview'))overviewRequests++;
    if(delay)return new Promise(resolve=>{released=()=>resolve(delayedStatus?{status:delayedStatus,ok:false}:result)});
    return result;
  };
  const until=async(fn,msg)=>{for(let i=0;i<250;i++){if(fn())return;await new Promise(r=>setTimeout(r,12))}throw Error(msg+'; errors='+errors.join('; '))};
  const switchTo=name=>{
    const select=el('business-select'),option=Array.from(select.options).find(o=>o.textContent===name);
    assert(option);select.value=option.value;select.dispatchEvent(new w.Event('change',{bubbles:true}));
  };
  const counts=()=>Array.from(el('motor-overview-counts').querySelectorAll('dd'),e=>Number(e.textContent));
  const pause=()=>new Promise(r=>setTimeout(r,50));
  try{
    for(const path of ['/saas/money.js','/saas/operations.js','/saas/whatsapp.js','/saas/inbox.js','/saas/assistant.js','/saas/app.js']){
      const script=d.createElement('script');script.textContent=await(await request(path)).text();d.body.append(script)
    }
    await until(()=>el('business-select').options.length===4&&overviewRequests>0,'initial workspace');
    switchTo('Alfa');await until(()=>!el('motor-overview').hidden&&counts()[1]===1,'Alfa counts');
    assert.deepEqual(counts(),[0,1,1,0]);
    hold=true;switchTo('Beta');assert(el('motor-overview').hidden);assert.deepEqual(counts(),[]);
    await until(()=>released!==null,'held Beta reply');
    switchTo('Alfa');await until(()=>counts()[1]===1,'return to Alfa');
    released();released=null;await pause();assert.deepEqual(counts(),[0,1,1,0]);
    hold=true;heldStatus=401;switchTo('Beta');await until(()=>released!==null,'held stale 401');
    switchTo('Alfa');await until(()=>counts()[1]===1,'Alfa before stale 401');released();released=null;await pause();assert(!el('app').hidden);assert.deepEqual(counts(),[0,1,1,0]);
    switchTo('Beta');await until(()=>counts()[1]===3,'Beta counts');assert.deepEqual(counts(),[0,3,3,0]);
    // Open the selected scoped panel using real assets and the real API.
    assert(!el('motor-panel-link').hidden);
    const panelURL=new URL(el('motor-panel-link').href);
    assert(panelURL.pathname.endsWith('/'+el('business-select').value+'/'));
    const panelDOM=new JSDOM(await(await request(panelURL.pathname)).text(),{url:panelURL.href,runScripts:'dangerously',pretendToBeVisual:true});
    try{
      const pw=panelDOM.window,pd=pw.document,pe=id=>pd.getElementById(id);
      pw.fetch=(path,options)=>{const u=new URL(path,panelURL);assert.equal(u.pathname,panelURL.pathname+'data');return request(u.pathname,options)};
      const script=pd.createElement('script');script.textContent=await(await request(panelURL.pathname+'panel.js')).text();pd.body.append(script);
      await until(()=>pe('preview-business').textContent==='Beta','scoped original panel');
      assert.equal(pe('preview-contacts').querySelectorAll('button').length,3);
      assert(pe('preview-messages').textContent.includes('Beta <img'));
      assert.equal(pe('preview-messages').querySelector('img'),null);
      assert(!pe('preview-messages').textContent.includes('Alfa'));
      pw.dispatchEvent(new pw.Event('pagehide'));
      assert.equal(pe('preview-messages').textContent,'');
      assert.equal(pe('preview-contacts').textContent,'');
    }finally{panelDOM.window.close()}
    const before=overviewRequests;switchTo('Sin instancia');assert(el('motor-overview').hidden);assert(el('motor-panel-link').hidden);assert.deepEqual(counts(),[]);
    await until(()=>overviewRequests>before,'unassigned response');await until(()=>!el('motor-overview').hidden,'unassigned status');assert(el('motor-overview-status').textContent.includes('aún no tiene un panel'));assert(!el('motor-overview-refresh').hidden);el('motor-overview-refresh').click();await until(()=>!el('motor-overview').hidden,'unassigned refresh');assert.deepEqual(counts(),[]);
    switchTo('No disponible');await until(()=>el('motor-overview-status').textContent.includes('no disponible'),'worker unavailable');assert.deepEqual(counts(),[]);
    hold=true;switchTo('Beta');await until(()=>released!==null,'held reply before logout');
    el('logout').click();await until(()=>!el('login').hidden,'signed out');
    released();released=null;await pause();
    assert(el('motor-overview').hidden);assert.equal(el('motor-overview-status').textContent,'');assert.deepEqual(counts(),[]);assert.deepEqual(errors,[]);
    console.log('Selector: real read-only Motor test counts, switch isolation, unavailable worker, stale response and logout passed');
  }finally{dom.window.close()}
}
main().catch(e=>{console.error(e);process.exitCode=1});
