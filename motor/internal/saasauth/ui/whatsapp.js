'use strict';
const whatsappState={offset:0,listGeneration:0,editing:null};
const whatsappPageSize=25;
const whatsappChannels={cloud_api:'API oficial de WhatsApp',web:'WhatsApp Web (QR)'};
function whatsappPath(w,id){return operationPath(w,'whatsapp-connections',id)}
function whatsappCurrent(w,g){return operations.module==='whatsapp'&&operationCurrent(w,g)}
function resetWhatsApp(){
  whatsappState.offset=0;whatsappState.listGeneration++;closeWhatsAppEditor();
  $('whatsapp-list').replaceChildren();
  $('whatsapp-count').textContent='';$('whatsapp-page').textContent='';
  $('whatsapp-prev').disabled=true;$('whatsapp-next').disabled=true;
}
function closeWhatsAppEditor(){
  whatsappState.editing=null;
  const f=$('whatsapp-form');f.reset();setWhatsAppFormBusy(false);
  $('whatsapp-editor-title').textContent='Nuevo número';
  visible('whatsapp-immutable-help',false);visible('whatsapp-editor',false);
}
function setWhatsAppFormBusy(busy){
  const f=$('whatsapp-form');
  f.elements.nombre.disabled=busy;
  f.elements.telefono.disabled=busy||!!whatsappState.editing;
  f.elements.canal.disabled=busy||!!whatsappState.editing;
  f.querySelector('[type=submit]').disabled=busy;
  $('cancel-whatsapp').disabled=busy;
  $('new-whatsapp').disabled=busy;
}
function openWhatsAppEditor(connection=null){
  if(operations.busy||operations.module!=='whatsapp'||state.active?.rol!=='owner'||(connection&&connection.estado!=='pending'))return;
  const f=$('whatsapp-form');f.reset();whatsappState.editing=connection?.id||null;
  if(connection){
    f.elements.nombre.value=connection.nombre;f.elements.telefono.value=connection.telefono;f.elements.canal.value=connection.canal;
  }
  setWhatsAppFormBusy(false);
  $('whatsapp-editor-title').textContent=connection?'Editar nombre de conexión':'Nuevo número';
  visible('whatsapp-immutable-help',!!connection);visible('whatsapp-editor',true);
  f.elements.nombre.focus();
}
function renderWhatsApp(rows,w,g,list){
  list.replaceChildren();
  for(const c of rows){
    const row=node('article',undefined,'item'),info=node('div');
    const pending=c.estado==='pending',disabled=c.estado==='disabled';
    info.append(
      node('span',pending?'Pendiente de vincular':disabled?'Desactivado':'Estado desconocido','pill '+(pending?'pending':'disabled')),
      node('h3',c.nombre),node('p',c.telefono),node('p',whatsappChannels[c.canal]||'Método desconocido')
    );
    row.append(info);
    if(w.rol==='owner'&&pending){
      const actions=node('div',undefined,'item-actions');
      actions.append(makeButton('Editar',()=>{if(whatsappCurrent(w,g))openWhatsAppEditor(c)}),
        makeButton('Desactivar',()=>disableWhatsApp(w,c,g),'archive'));
      row.append(actions);
    }
    list.append(row);
  }
}
async function loadWhatsApp(){
  const w=state.active;if(!w||operations.module!=='whatsapp')return;
  const g=operations.generation,l=++whatsappState.listGeneration,offset=whatsappState.offset,list=$('whatsapp-list');
  const current=()=>whatsappCurrent(w,g)&&whatsappState.listGeneration===l;
  list.replaceChildren(node('p','Cargando números…','list-empty'));
  $('whatsapp-count').textContent='';$('whatsapp-page').textContent='';
  $('whatsapp-prev').disabled=true;$('whatsapp-next').disabled=true;
  try{
    const rows=await api(whatsappPath(w)+'?limit='+whatsappPageSize+'&offset='+offset);
    if(!current())return;
    if(!Array.isArray(rows))throw Error('No se pudo interpretar la lista de números.');
    if(!rows.length)list.replaceChildren(node('p',offset?'No hay más números.':'Todavía no hay números registrados.','list-empty'));
    else renderWhatsApp(rows,w,g,list);
    $('whatsapp-count').textContent=rows.length+' en esta página';
    $('whatsapp-page').textContent='Página '+(Math.floor(offset/whatsappPageSize)+1);
    $('whatsapp-prev').disabled=offset===0;
    $('whatsapp-next').disabled=rows.length<whatsappPageSize||offset+whatsappPageSize>1000000;
    return true;
  }catch(e){
    if(current()){
      list.replaceChildren(node('p','No se pudo cargar la lista de números.','list-empty'),makeButton('Reintentar',loadWhatsApp,'quiet'));
      $('whatsapp-prev').disabled=offset===0;flagError(e)
    }
  }
}
function whatsappError(e){
  if(e.status===409)notice('El mismo número no puede registrarse dos veces en este negocio, o la conexión cambió de estado. Revisa la lista.',true);
  else flagError(e);
}
async function saveWhatsApp(e){
  e.preventDefault();
  const w=state.active,g=operations.generation,f=e.currentTarget,id=whatsappState.editing;
  if(!w||!whatsappCurrent(w,g)||w.rol!=='owner'||operations.busy)return;
  const payload={nombre:f.elements.nombre.value.trim(),telefono:f.elements.telefono.value.trim(),canal:f.elements.canal.value};
  if(!payload.nombre||!/^\+[1-9][0-9]{7,14}$/.test(payload.telefono)||!Object.hasOwn(whatsappChannels,payload.canal)){
    notice('Escribe un nombre y un teléfono con código de país, sin espacios.',true);return
  }
  operations.busy=true;setWhatsAppFormBusy(true);notice();
  try{
    await api(whatsappPath(w,id),id?'PUT':'POST',payload);
    if(!whatsappCurrent(w,g))return;
    closeWhatsAppEditor();setWhatsAppFormBusy(true);if(!id)whatsappState.offset=0;
    const loaded=await loadWhatsApp();
    if(whatsappCurrent(w,g)&&loaded)notice(id?'Nombre actualizado.':'Número registrado. Su vinculación está pendiente.');
  }catch(err){if(whatsappCurrent(w,g))whatsappError(err)}
  finally{if(whatsappCurrent(w,g)){operations.busy=false;setWhatsAppFormBusy(false)}}
}
async function disableWhatsApp(w,c,g){
  if(!whatsappCurrent(w,g)||w.rol!=='owner'||c.estado!=='pending'||operations.busy)return;
  if(!confirm('¿Desactivar «'+c.nombre+'»? El registro se conservará en este negocio y no podrá reactivarse desde esta pantalla.'))return;
  operations.busy=true;setWhatsAppFormBusy(true);notice();
  try{
    await api(whatsappPath(w,c.id),'DELETE');
    if(!whatsappCurrent(w,g))return;
    closeWhatsAppEditor();setWhatsAppFormBusy(true);const loaded=await loadWhatsApp();
    if(whatsappCurrent(w,g)&&loaded)notice('Número desactivado.');
  }catch(e){if(whatsappCurrent(w,g))whatsappError(e)}
  finally{if(whatsappCurrent(w,g)){operations.busy=false;setWhatsAppFormBusy(false)}}
}
function setupWhatsApp(){
  $('new-whatsapp').addEventListener('click',()=>openWhatsAppEditor());
  $('cancel-whatsapp').addEventListener('click',()=>{if(!operations.busy)closeWhatsAppEditor()});
  $('whatsapp-form').addEventListener('submit',saveWhatsApp);
  for(const [suffix,delta] of [['prev',-1],['next',1]])$('whatsapp-'+suffix).addEventListener('click',()=>{
    if(operations.module!=='whatsapp'||!canLeaveOperations())return;
    closeWhatsAppEditor();whatsappState.offset=Math.max(0,whatsappState.offset+delta*whatsappPageSize);loadWhatsApp()
  });
}
