// Optional DOM integration test; install jsdom in the test environment.
// Node HTTPS requests target only the temporary loopback Go test server.
const {JSDOM}=require('jsdom');
const assert=require('node:assert/strict');
const https=require('node:https');
const origin=process.env.DS_TEST_ORIGIN;
assert.match(origin,/^https:\/\/127\.0\.0\.1:\d+$/);
let loseNext=false,requestKey,attempts=0,session=process.env.DS_TEST_SESSION;
function request(path,options={}){
  assert(path.startsWith('/')&&!path.startsWith('//'));
  return new Promise((resolve,reject)=>{
    const r=https.request(origin+path,{method:options.method||'GET',rejectUnauthorized:false,headers:{...options.headers,Origin:origin,Cookie:'__Host-ds_saas_session='+session}},res=>{
      for(const cookie of res.headers['set-cookie']||[])if(cookie.startsWith('__Host-ds_saas_session='))session=cookie.split(';')[0].slice('__Host-ds_saas_session='.length);
      const data=[];res.on('data',c=>data.push(c));res.on('end',()=>{
        const body=Buffer.concat(data).toString('utf8'),isOrder=options.method==='POST'&&path.endsWith('/orders');
        if(isOrder){const key=JSON.parse(options.body).solicitud_id;attempts++;if(loseNext){assert.equal(res.statusCode,201);requestKey=key;loseNext=false;reject(new Error('simulated lost response'));return}assert.equal(key,requestKey)}
        resolve({status:res.statusCode,ok:res.statusCode>=200&&res.statusCode<300,text:async()=>body,json:async()=>JSON.parse(body)});
      })
    });r.on('error',reject);r.end(options.body)
  });
}
async function main(){
  const html=await (await request('/saas/')).text();
  const dom=new JSDOM(html,{url:origin+'/saas/',runScripts:'dangerously'});
  const w=dom.window,d=w.document,el=id=>d.getElementById(id),errors=[];
  w.addEventListener('error',e=>errors.push(e.message));w.confirm=()=>true;
  // Synthetic inbox responses exercise the UI independently of provider events.
  // All other requests, including the empty second business, use the real API.
  let fixtureWorkspace='',holdNextInbox=false,resolveInbox=null,replyDraft='';
  const fakeInboxResponse=rows=>({status:200,ok:true,json:async()=>rows});
  const conversations=Array.from({length:26},(_,i)=>({id:'conv-'+i,conexion_id:'conn-'+i,numero:'+12025550101',nombre_conexion:'Ventas editadas',remitente:'+1202555'+String(1000+i),ultimo_mensaje_en:1700000000-i,ultimo_mensaje:i===0?'Etiqueta <img src=x onerror=alert(1)>':'Mensaje '+i}));
  w.fetch=(path,options)=>{
    if(fixtureWorkspace&&path.startsWith('/api/workspaces/'+encodeURIComponent(fixtureWorkspace)+'/conversations')){
      const u=new URL(path,origin),offset=Number(u.searchParams.get('offset')),limit=Number(u.searchParams.get('limit'));
      if(u.pathname.endsWith('/draft')){
        if(options?.method==='PUT')replyDraft=JSON.parse(options.body).texto;
        if(options?.method==='DELETE')replyDraft='';
        return Promise.resolve(fakeInboxResponse({texto:replyDraft}));
      }
      let rows=conversations;
      if(u.pathname.endsWith('/messages')){
        const id=u.pathname.split('/').at(-2);rows=Array.from({length:51},(_,i)=>({id:id+'-msg-'+i,tipo:i===1?'unsupported':'text',texto:i===0?'Texto <img src=x onerror=alert(1)>':'Mensaje '+id+' '+i,enviado_en:1700000000-i,recibido_en:1700000000-i}));
      }
      const result=fakeInboxResponse(rows.slice(offset,offset+limit));
      if(holdNextInbox){holdNextInbox=false;return new Promise(resolve=>{resolveInbox=()=>resolve(result)})}
      return Promise.resolve(result);
    }
    return request(path,options)
  };
  for(const path of ['/saas/money.js','/saas/operations.js','/saas/whatsapp.js','/saas/inbox.js','/saas/assistant.js','/saas/app.js']){
    const script=d.createElement('script');script.textContent=await (await request(path)).text();d.body.append(script)
  }
  const until=async(fn,msg)=>{for(let i=0;i<250;i++){if(fn())return;await new Promise(r=>setTimeout(r,12))}throw Error(msg+'; notice='+el('notice').textContent+'; errors='+errors.join('; '))};
  const click=id=>el(id).click();
  const submit=id=>el(id).dispatchEvent(new w.Event('submit',{bubbles:true,cancelable:true}));
  const fill=(id,name,value)=>{el(id).elements[name].value=value};
  const change=(e,v)=>{e.value=v;e.dispatchEvent(new w.Event('change',{bubbles:true}))};
  const nav=name=>d.querySelector('[data-module="'+name+'"]').click();
  const has=(id,text)=>el(id).textContent.includes(text);
  try{
    if(process.env.DS_TEST_PILOT_KEY){
      await until(()=>!el('login').hidden&&!el('pilot-login').hidden,'pilot login');
      assert(el('google-login').hidden);fill('pilot-login','clave',process.env.DS_TEST_PILOT_KEY);submit('pilot-login');
      await until(()=>!el('app').hidden,'pilot authenticated');
      assert.equal(el('pilot-login').elements.clave.value,'');
    }
    await until(()=>!el('no-business').hidden,'initial workspace');
    click('first-business');fill('business-form','nombre','Tienda de prueba');submit('business-form');
    await until(()=>has('business-name','Tienda de prueba'),'create workspace');
    click('new-item');fill('item-form','nombre','Pizarra demo');fill('item-form','precio','69000');fill('item-form','existencias','10');submit('item-form');
    await until(()=>has('catalog-list','Pizarra demo'),'create article');
    nav('customers');click('new-customer');fill('customer-form','nombre','Cliente demo');fill('customer-form','correo','demo@example.test');submit('customer-form');
    await until(()=>has('customer-list','Cliente demo'),'create customer');
    el('customer-list').querySelector('button').click();fill('customer-form','nombre','Cliente editado');submit('customer-form');
    await until(()=>has('customer-list','Cliente editado'),'edit customer');
    nav('orders');click('new-order');
    await until(()=>el('order-form').elements.cliente.options.length>1&&el('order-lines').querySelector('select').options.length>1,'load order options');
    const customer=el('order-form').elements.cliente,article=el('order-lines').querySelector('select');
    change(customer,customer.options[1].value);change(article,article.options[1].value);
    const qty=el('order-lines').querySelector('input');qty.value='2';qty.dispatchEvent(new w.Event('input',{bubbles:true}));
    assert.match(el('order-total').textContent,/138[.,]000/);
    assert.equal(el('save-order').disabled,false);
    loseNext=true;submit('order-form');
    await until(()=>el('save-order').textContent==='Reintentar guardado'&&!el('save-order').disabled,'retry guard');
    assert.equal(el('order-fields').disabled,true);submit('order-form');
    await until(()=>has('order-detail','Cliente editado'),'save order and load detail');
    assert.equal(attempts,2);assert.equal(el('order-list').querySelectorAll('article').length,1);
    assert.match(el('order-detail').textContent,/138[.,]000/);
    const addNumber=async(name,phone,channel)=>{
      click('new-whatsapp');fill('whatsapp-form','nombre',name);fill('whatsapp-form','telefono',phone);fill('whatsapp-form','canal',channel);submit('whatsapp-form');
      await until(()=>has('whatsapp-list',name)&&!el('new-whatsapp').disabled,'register Whatsapp');
    };
    nav('whatsapp');await until(()=>has('whatsapp-list','Todavía no hay números registrados.'),'load initial numbers');
    await addNumber('Ventas demo','+12025550101','cloud_api');
    await addNumber('Soporte demo','+12025550102','web');
    assert.equal(el('whatsapp-list').querySelectorAll('article').length,2);
    assert.match(el('whatsapp-list').textContent,/Pendiente de vincular/);
    Array.from(el('whatsapp-list').querySelectorAll('article')).find(r=>r.textContent.includes('Ventas demo')).querySelectorAll('button')[1].click();
    assert.equal(el('whatsapp-form').elements.telefono.disabled,true);
    assert.equal(el('whatsapp-form').elements.canal.disabled,true);
    fill('whatsapp-form','nombre','Ventas editadas');submit('whatsapp-form');
    await until(()=>has('whatsapp-list','Ventas editadas')&&!el('new-whatsapp').disabled,'edit whatsapp');
    Array.from(el('whatsapp-list').querySelectorAll('button')).find(b=>b.textContent==='Verificar API').click();
    fill('cloud-form','phone_number_id','123456789');fill('cloud-form','access_token','synthetic-token-for-tests-12345');submit('cloud-form');
    await until(()=>has('whatsapp-list','API verificada'),'verify cloud');
    assert.equal(el('cloud-form').elements.access_token.value,'');
    assert(!has('whatsapp-list','synthetic-token'));

    nav('assistant');await until(()=>!el('assistant-card').hidden,'load default assistant');
    assert.equal(el('assistant-form').elements.nombre.value,'Asistente');assert.equal(el('assistant-form').elements.modo.value,'manual');
    fill('assistant-form','nombre','Sofía demo');fill('assistant-form','tono','Claro y corto');fill('assistant-form','instrucciones','Consulta la ficha del producto.');fill('assistant-form','modo','off');submit('assistant-form');
    await until(()=>has('notice','Configuración guardada.'),'save assistant settings');
    const first=el('business-select').value;fixtureWorkspace=first;
    nav('conversations');await until(()=>el('inbox-list').querySelectorAll('article').length===25,'inbox first list page');
    assert.equal(el('inbox-list').querySelector('img'),null);
    click('inbox-next');await until(()=>has('inbox-list','Mensaje 25'),'inbox second list page');
    assert.equal(el('inbox-list').querySelectorAll('article').length,1);
    click('inbox-prev');await until(()=>el('inbox-list').querySelectorAll('article').length===25,'inbox previous list page');
    el('inbox-list').querySelector('button').click();
    await until(()=>el('inbox-messages').querySelectorAll('article').length===50,'inbox messages first page');
    assert.equal(el('inbox-messages').querySelector('img'),null);assert(has('inbox-messages','Mensaje recibido sin vista previa disponible.'));
    await until(()=>!el('reply-text').disabled,'draft editor ready');
    fill('reply-draft','texto','Respuesta sintética');submit('reply-draft');
    await until(()=>has('reply-status','Borrador guardado.'),'save draft');
    assert.equal(replyDraft,'Respuesta sintética');click('inbox-close');
    assert.equal(el('reply-text').value,'');el('inbox-list').querySelector('button').click();
    await until(()=>el('reply-text').value==='Respuesta sintética','restore draft');
    click('reply-clear');await until(()=>has('reply-status','Borrador eliminado.'),'delete draft');
    await until(()=>el('inbox-messages').querySelectorAll('article').length===50,'restored messages');
    assert(has('inbox-messages','Texto <img'));assert(el('inbox-messages').lastElementChild.textContent.includes('Texto'));
    click('inbox-older');await until(()=>has('inbox-messages','Mensaje conv-0 50'),'inbox older message page');
    assert.equal(el('inbox-messages').querySelectorAll('article').length,1);
    click('inbox-newer');await until(()=>el('inbox-messages').querySelectorAll('article').length===50,'inbox newer message page');
    click('inbox-close');assert.equal(el('inbox-messages').textContent,'');assert(el('inbox-detail').hidden);
    holdNextInbox=true;el('inbox-list').querySelector('button').click();await until(()=>resolveInbox!==null,'hold stale inbox detail');
    click('show-business');fill('business-form','nombre','Otro negocio');submit('business-form');
    await until(()=>has('business-name','Otro negocio'),'switch to new business');
    nav('conversations');await until(()=>has('inbox-list','Todavía no hay conversaciones.'),'empty real inbox second business');
    resolveInbox();resolveInbox=null;await new Promise(r=>setTimeout(r,40));
    assert(!has('inbox-list','Etiqueta'));assert(el('inbox-detail').hidden);assert.equal(el('inbox-messages').textContent,'');
    nav('assistant');await until(()=>!el('assistant-card').hidden,'second business assistant defaults');
    assert.equal(el('assistant-form').elements.nombre.value,'Asistente');assert.equal(el('assistant-form').elements.instrucciones.value,'');assert.equal(el('assistant-form').elements.modo.value,'manual');
    nav('customers');await until(()=>has('customer-list','Todavía no hay clientes.'),'customers isolated');
    nav('orders');await until(()=>has('order-list','Todavía no hay pedidos.'),'orders isolated');assert.equal(el('order-detail').textContent,'');
    nav('whatsapp');await until(()=>has('whatsapp-list','Todavía no hay números registrados.'),'whatsapp isolated');
    await addNumber('Otro número','+12025550103','cloud_api');
    change(el('business-select'),first);await until(()=>has('catalog-list','Pizarra demo'),'switch back');
    nav('assistant');await until(()=>!el('assistant-card').hidden,'restore first assistant settings');
    assert.equal(el('assistant-form').elements.nombre.value,'Sofía demo');assert.equal(el('assistant-form').elements.modo.value,'off');
    nav('customers');await until(()=>has('customer-list','Cliente editado'),'reload customer');
    el('customer-list').querySelector('.archive').click();await until(()=>has('customer-list','Todavía no hay clientes.'),'archive customer');
    nav('orders');await until(()=>has('order-list','Cliente editado'),'customer retained in order history');
    el('order-list').querySelector('button').click();await until(()=>has('order-detail','(archivado)'),'archived customer detail');
    nav('whatsapp');await until(()=>has('whatsapp-list','Ventas editadas'),'restore own connections');assert(!has('whatsapp-list','Otro número'));
    Array.from(el('whatsapp-list').querySelectorAll('article')).find(r=>r.textContent.includes('Ventas editadas')).querySelector('.archive').click();
    await until(()=>has('whatsapp-list','Desactivado'),'disable selected number');assert(has('whatsapp-list','Pendiente de vincular'));
    holdNextInbox=true;nav('conversations');await until(()=>resolveInbox!==null,'hold stale inbox list');
    click('logout');await until(()=>!el('login').hidden,'sign out');
    resolveInbox();resolveInbox=null;await new Promise(r=>setTimeout(r,40));
    for(const id of ['customer-list','order-list','order-detail','order-lines','catalog-list','whatsapp-list','inbox-list','inbox-messages','inbox-sender','inbox-connection'])assert.equal(el(id).textContent,'');
    assert.equal(el('assistant-form').elements.nombre.value,'');assert.equal(el('assistant-form').elements.instrucciones.value,'');
    assert.deepEqual(errors,[]);console.log('DOM + real API: customer CRUD, draft, lost-response retry, WhatsApp metadata, isolation, archive history, mocked inbox pagination and late responses, assistant settings isolation, logout passed');
  }finally{dom.window.close()}
}
main().catch(e=>{console.error(e);process.exitCode=1});
