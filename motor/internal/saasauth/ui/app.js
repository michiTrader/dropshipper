'use strict';
const $=id=>document.getElementById(id);
const state={workspaces:[],active:null,items:[],offset:0,limit:50,editing:null,generation:0,sessionGeneration:0,editorGeneration:0};
const kinds={products:'Productos',services:'Servicios',mixed:'Productos y servicios',product:'Producto',service:'Servicio'};
const visible=(id,show)=>{$(id).hidden=!show};
function notice(message='',error=false){const e=$('notice');e.textContent=message;e.hidden=!message;e.classList.toggle('error',error)}
function node(tag,text,className){const e=document.createElement(tag);if(text!==undefined)e.textContent=text;if(className)e.className=className;return e}
async function api(path,method='GET',body){
  const options={method,credentials:'same-origin',cache:'no-store',headers:{Accept:'application/json'}};
  if(body!==undefined){options.headers['Content-Type']='application/json';options.body=JSON.stringify(body)}
  const r=await fetch(path,options);
  if(r.status===401){signedOut();throw new Error(path==='/auth/pilot'?'Clave de acceso inválida.':'Inicia sesión nuevamente.')}
  if(!r.ok){let m;try{m=(await r.json()).error}catch{}throw Object.assign(new Error(m||'No se pudo completar la operación.'),{status:r.status})}
  return r.status===204?null:r.json();
}
function signedOut(){clearMotorOverview();$('pilot-login').reset();resetOperations();visible('workspace-content',false);state.sessionGeneration++;state.generation++;state.workspaces=[];state.active=null;state.items=[];state.editing=null;state.offset=0;$('business-list').replaceChildren();$('business-select').replaceChildren();$('catalog-list').replaceChildren();$('user-name').textContent='';$('business-name').textContent='';$('context').textContent='';$('page-count').textContent='';$('page-number').textContent='';$('business-form').reset();$('item-form').reset();visible('app',false);visible('account',false);visible('login',true);visible('item-editor',false);visible('business-form',false)}
function path(w,item){return '/api/workspaces/'+encodeURIComponent(w.id)+'/catalog'+(item?'/'+encodeURIComponent(item):'')}
function flagError(e){notice(e.message||'No se pudo completar la operación.',true)}
async function loadWorkspaces(preferred){
  const session=state.sessionGeneration;
  const ws=await api('/api/workspaces');if(session!==state.sessionGeneration)return;
  state.workspaces=ws;
  const select=$('business-select'),list=$('business-list');select.replaceChildren();list.replaceChildren();
  for(const w of ws){const option=node('option',w.nombre);option.value=w.id;select.append(option);
    const button=node('button',undefined,'business-choice');button.type='button';button.dataset.id=w.id;const info=node('span');info.append(node('strong',w.nombre),node('small',kinds[w.tipo]||w.tipo));button.append(info,node('span',w.moneda));button.addEventListener('click',()=>choose(w.id));list.append(button)}
  if(!ws.length){clearMotorOverview();state.active=null;state.generation++;resetOperations();visible('workspace-content',false);visible('catalog',false);visible('no-business',true);select.disabled=true;return}
  select.disabled=false;choose(ws.some(w=>w.id===preferred)?preferred:ws[0].id);
}
function choose(id){
  const w=state.workspaces.find(w=>w.id===id);if(!w)return;
  if(!canLeaveOperations()){if(state.active)$('business-select').value=state.active.id;return}resetOperations();notice();
  clearMotorOverview();state.active=w;state.offset=0;state.items=[];state.generation++;closeEditor();
  $('business-select').value=id;for(const b of $('business-list').children)b.setAttribute('aria-current',String(b.dataset.id===id));
  $('business-name').textContent=w.nombre;$('context').textContent=(kinds[w.tipo]||w.tipo)+' · '+w.moneda;
  visible('no-business',false);visible('workspace-content',true);setModule('catalog');visible('new-item',w.rol==='owner');
  $('catalog-list').replaceChildren(node('p','Cargando catálogo…','list-empty'));$('page-count').textContent='';$('page-number').textContent='';$('prev-page').disabled=true;$('next-page').disabled=true;
  loadCatalog().catch(e=>{if(state.active?.id===w.id&&operations.module==='catalog')flagError(e)});
  loadMotorOverview(w);
}
// An optional, read-only test worker summary. Never show previous business data.
let motorOverviewGeneration=0;
function clearMotorOverview(){
  motorOverviewGeneration++;
  if(typeof window!=="undefined")window.isolatedMotor?.reset();
  if($('motor-isolated-open'))visible('motor-isolated-open',false);
  visible('motor-overview',false);
  $('motor-overview-status').textContent='';
  $('motor-overview-counts').replaceChildren();
  visible('motor-panel-link',false);$('motor-panel-link').removeAttribute('href');
  if($('motor-real-open'))visible('motor-real-open',false);
  if($('motor-overview-refresh'))visible('motor-overview-refresh',false);
}
async function loadMotorOverview(w){
  const generation=motorOverviewGeneration, session=state.sessionGeneration;
  const current=()=>generation===motorOverviewGeneration&&session===state.sessionGeneration&&state.active?.id===w.id;
  const showStatus=(message,retry=true)=>{
    if(!current())return;
    $('motor-overview-status').textContent=message;
    if($('motor-overview-refresh'))visible('motor-overview-refresh',retry);
    visible('motor-overview',true);
  };
  try{
    const r=await fetch('/api/workspaces/'+encodeURIComponent(w.id)+'/motor/overview',{method:'GET',credentials:'same-origin',cache:'no-store',headers:{Accept:'application/json'}});
    if(!current())return;
    if(r.status===401){signedOut();return}
    if(r.status===503){
      showStatus('Motor de pruebas no disponible.');return;
    }
    if(!r.ok){showStatus('No se pudo consultar el estado del Motor.');return}
    const data=await r.json();
    if(!current())return;
    if(data.estado==='motor_real'&&$('motor-real-open')){
      $('motor-overview-status').textContent='Motor real · Chats, productos y pedidos existentes';
      visible('motor-real-open',true);visible('motor-overview',true);return;
    }
    if(data.estado==='motor_aislado_reservado'||data.estado==='motor_aislado_no_disponible'){
      showStatus(data.estado==='motor_aislado_reservado'?'Motor reservado · Pendiente de instalación':'Motor aislado no disponible');return;
    }
    if(data.estado==='sin_asignar'){showStatus('Este negocio aún no tiene Motor asignado. Su catálogo SaaS es independiente.');return}
    const isolated=data.estado==='motor_aislado';
    if(data.estado!=='prueba'&&!isolated)return;
    const fields=isolated?[['chats_hoy','Chats hoy'],['por_aprobar','Por aprobar'],['borradores','Borradores'],['pedidos_mes','Pedidos del mes']]:[['productos','Productos'],['contactos','Contactos'],['mensajes','Mensajes'],['pedidos','Pedidos']];
    if(!data.resumen||!fields.every(([key])=>Number.isSafeInteger(data.resumen[key])&&data.resumen[key]>=0))return;
    const list=$('motor-overview-counts');
    for(const [key,label] of fields){
      const cell=node('div');cell.append(node('dt',label),node('dd',String(data.resumen[key])));list.append(cell)
    }
    showStatus(isolated?'Motor aislado · Datos de este negocio':'Motor de pruebas · Solo lectura');
    if(isolated&&$('motor-isolated-open'))visible('motor-isolated-open',true);
    if(!isolated&&data.panel_disponible===true){$('motor-panel-link').href='/saas/motor/'+encodeURIComponent(w.id)+'/';visible('motor-panel-link',true)}
    visible('motor-overview',true);
  }catch(e){showStatus('No se pudo consultar el estado del Motor.')}
}
$('motor-overview-refresh')?.addEventListener('click',()=>{
  const w=state.active;if(!w)return;clearMotorOverview();loadMotorOverview(w);
});
async function loadCatalog(){
  const w=state.active;if(!w)return;
  const generation=++state.generation,offset=state.offset;
  const results=await api(path(w)+'?limit='+state.limit+'&offset='+offset);
  if(generation!==state.generation||state.active?.id!==w.id)return;
  state.items=results;renderCatalog();
}
function renderCatalog(){
  const list=$('catalog-list'),w=state.active;list.replaceChildren();
  if(!state.items.length)list.append(node('p',state.offset?'No hay más artículos en esta página.':'Todavía no hay artículos.','list-empty'));
  for(const item of state.items){
    const row=node('article',undefined,'item'),info=node('div');
    info.append(node('span',kinds[item.tipo]||item.tipo,'pill'),node('h3',item.nombre));
    if(item.descripcion)info.append(node('p',item.descripcion));
    info.append(node('p',moneyLabel(item.precio_unidades_menores,item.moneda),'money'));
    if(item.tipo==='product')info.append(node('p',item.existencias===null?'Existencias sin especificar':'Existencias: '+item.existencias));
    row.append(info);
    if(w.rol==='owner'){
      const actions=node('div',undefined,'item-actions'),edit=node('button','Editar'),archive=node('button','Archivar','archive');
      edit.type=archive.type='button';edit.addEventListener('click',()=>openEditor(item));archive.addEventListener('click',()=>archiveItem(w,item,archive));actions.append(edit,archive);row.append(actions)
    }
    list.append(row)
  }
  $('page-count').textContent=state.items.length+' en esta página';$('page-number').textContent='Página '+(Math.floor(state.offset/state.limit)+1);
  $('prev-page').disabled=state.offset===0;$('next-page').disabled=state.items.length<state.limit
}
function syncStock(){const f=$('item-form'),product=f.elements.tipo.value==='product';visible('stock-label',product);f.elements.existencias.disabled=!product;if(!product)f.elements.existencias.value=''}
function openEditor(item=null){
  const w=state.active;if(!w||w.rol!=='owner')return;
  const f=$('item-form');f.reset();state.editorGeneration++;state.editing=item?.id||null;
  f.elements.tipo.replaceChildren();
  for(const kind of (w.tipo==='mixed'?['product','service']:w.tipo==='products'?['product']:['service'])){
    const option=node('option',kinds[kind]);option.value=kind;f.elements.tipo.append(option)
  }
  f.elements.tipo.disabled=!!item;
  if(item){f.elements.tipo.value=item.tipo;f.elements.nombre.value=item.nombre;f.elements.descripcion.value=item.descripcion;f.elements.precio.value=moneyFromMinor(item.precio_unidades_menores,item.moneda);f.elements.existencias.value=item.existencias??''}
  $('price-currency').textContent='('+w.moneda+')';$('editor-title').textContent=item?'Editar artículo':'Nuevo artículo';syncStock();visible('item-editor',true);f.elements.nombre.focus();
}
function closeEditor(){state.editorGeneration++;state.editing=null;$('item-form').reset();visible('item-editor',false)}
async function archiveItem(w,item,button){
  if(state.active?.id!==w.id||!confirm('¿Archivar «'+item.nombre+'»? No se borrará del historial.'))return;
  button.disabled=true;
  try{await api(path(w,item.id),'DELETE');if(state.active?.id===w.id){await loadCatalog();notice('Artículo archivado.')}}catch(e){flagError(e)}finally{button.disabled=false}
}
function showBusiness(){if(!canLeaveOperations())return;visible('business-form',true);$('business-form').elements.nombre.focus()}
$('show-business').addEventListener('click',showBusiness);$('first-business').addEventListener('click',showBusiness);
$('cancel-business').addEventListener('click',()=>{visible('business-form',false);$('business-form').reset()});
$('business-select').addEventListener('change',e=>choose(e.target.value));
$('new-item').addEventListener('click',()=>openEditor());$('cancel-item').addEventListener('click',closeEditor);
$('item-form').elements.tipo.addEventListener('change',syncStock);
$('business-form').addEventListener('submit',async e=>{
  e.preventDefault();const f=e.currentTarget,b=f.querySelector('[type=submit]'),session=state.sessionGeneration;
  b.disabled=true;
  try{const w=await api('/api/workspaces','POST',{nombre:f.elements.nombre.value,tipo:f.elements.tipo.value,moneda:f.elements.moneda.value});if(session!==state.sessionGeneration)return;f.reset();visible('business-form',false);await loadWorkspaces(w.id);notice('Negocio creado.')}catch(e){flagError(e)}finally{b.disabled=false}
});
$('item-form').addEventListener('submit',async e=>{
  e.preventDefault();const f=e.currentTarget,w=state.active,editing=state.editing,editorGeneration=state.editorGeneration,b=f.querySelector('[type=submit]');if(!w||w.rol!=='owner')return;
  b.disabled=true;
  try{
    const stock=f.elements.tipo.value==='product'&&f.elements.existencias.value!==''?Number(f.elements.existencias.value):null;
    if(stock!==null&&(!Number.isSafeInteger(stock)||stock<0||stock>1000000000))throw new Error('Existencias inválidas.');
    const payload={tipo:f.elements.tipo.value,nombre:f.elements.nombre.value,descripcion:f.elements.descripcion.value,precio_unidades_menores:moneyToMinor(f.elements.precio.value,w.moneda),existencias:stock};
    await api(path(w,editing),editing?'PUT':'POST',payload);
    if(state.active?.id===w.id){if(state.editorGeneration===editorGeneration)closeEditor();await loadCatalog();notice('Artículo guardado.')}
  }catch(e){flagError(e)}finally{b.disabled=false}
});
$('prev-page').addEventListener('click',()=>{state.offset=Math.max(0,state.offset-state.limit);loadCatalog().catch(flagError)});
$('next-page').addEventListener('click',()=>{state.offset+=state.limit;loadCatalog().catch(flagError)});
$('logout').addEventListener('click',async e=>{e.currentTarget.disabled=true;const b=e.currentTarget;try{await api('/auth/session','DELETE');signedOut();notice('Sesión cerrada.')}catch(err){flagError(err)}finally{b.disabled=false}});
setupOperations();
async function enterAccount(u){$('user-name').textContent=u.nombre||'Mi cuenta';visible('login',false);visible('account',true);visible('app',true);await loadWorkspaces()}
$('pilot-recovery')?.addEventListener('click',()=>{visible('pilot-login',true);visible('pilot-recovery',false);$('pilot-login').elements.clave.focus()});
$('pilot-login').addEventListener('submit',async e=>{
  e.preventDefault();const f=e.currentTarget,b=f.querySelector('[type=submit]');
  if(b.disabled)return;
  const clave=f.elements.clave.value.trim();f.reset();b.disabled=true;
  if(!/^[0-9a-f]{64}$/.test(clave)){b.disabled=false;notice('Usa la clave privada de 64 caracteres, no el token del Motor.',true);return}
  try{const u=await api('/auth/pilot','POST',{clave});notice();await enterAccount(u)}
  catch(err){flagError(err)}finally{b.disabled=false}
});
(async()=>{try{
  const m=await api('/auth/method');
  visible('google-login',m.metodo==='google'||m.metodo==='google_pilot');visible('pilot-login',m.metodo==='pilot');visible('pilot-recovery',m.metodo==='google_pilot');
  const u=await api('/auth/session');await enterAccount(u)
}catch(e){if(!$('login').hidden)return;flagError(e);visible('login',true)}})();

// Installing the isolated SaaS never caches private data; legacy scope untouched.
if('serviceWorker' in navigator && window.isSecureContext){
  navigator.serviceWorker.register('/saas/sw.js',{scope:'/saas/'}).catch(()=>{});
}

// Only a visual preference is persisted, never business data or account keys.
function applyTheme(dark){
 document.documentElement.dataset.theme=dark?'dark':'light';
 $('theme-toggle').textContent=dark?'Claro':'Oscuro';
 $('theme-toggle').setAttribute('aria-pressed',String(dark));
 document.querySelector('meta[name="theme-color"]').content=dark?'#0d1017':'#f4f3ef';
}
let dark=false;
try{dark=localStorage.getItem('ds-saas-theme')==='dark'}catch{}
applyTheme(dark);
$('theme-toggle').addEventListener('click',()=>{
 dark=!dark;applyTheme(dark);
 try{localStorage.setItem('ds-saas-theme',dark?'dark':'light')}catch{}
});

// The server opens the actual single-owner Motor session; no token in JS or URL.
$('motor-real-open')?.addEventListener('click',async()=>{
  const w=state.active, generation=state.generation, session=state.sessionGeneration, button=$('motor-real-open');
  if(!w||button.hidden)return;
  button.disabled=true;
  try {
    await api('/api/workspaces/'+encodeURIComponent(w.id)+'/motor/open','POST');
    if(state.generation===generation&&state.sessionGeneration===session&&state.active?.id===w.id)location.assign('/#chats');
  }catch(e){flagError(e)}finally{button.disabled=false}
});
