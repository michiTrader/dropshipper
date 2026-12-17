'use strict';
const whatsappState={offset:0,listGeneration:0,editing:null,cloudEditing:null,qrGeneration:0,qrTimer:null,qrPanel:null};
const whatsappPageSize=25;
const whatsappChannels={cloud_api:'API oficial de WhatsApp',web:'WhatsApp Web (QR)'};
function whatsappPath(w,id){return operationPath(w,'whatsapp-connections',id)}
function whatsappCurrent(w,g){return operations.module==='whatsapp'&&operationCurrent(w,g)}
function resetWhatsApp(){
 clearWebPanel();
  whatsappState.offset=0;whatsappState.listGeneration++;closeWhatsAppEditor();closeCloudEditor();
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
  clearWebPanel();closeCloudEditor();const f=$('whatsapp-form');f.reset();whatsappState.editing=connection?.id||null;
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
    const pending=c.estado==='pending',disabled=c.estado==='disabled',verified=pending&&c.api?.configurado===true;
    info.append(
      node('span',verified?'API verificada':pending?'Pendiente de vincular':disabled?'Desactivado':'Estado desconocido','pill '+(verified?'verified':pending?'pending':'disabled')),
      node('h3',c.nombre),node('p',c.telefono),node('p',whatsappChannels[c.canal]||'Método desconocido')
    );
    if(verified)info.append(node('p','Envío no habilitado.'));
    if(pending&&c.canal==='web'&&!c.web_disponible)info.append(node('p','Vinculación QR pendiente de habilitación.'));
    if(pending&&c.canal==='cloud_api'&&!c.api_disponible)info.append(node('p','Verificación de API no habilitada en el servidor.'));
    row.append(info);
    if(w.rol==='owner'&&pending){
      const actions=node('div',undefined,'item-actions');
      if(c.canal==='web'&&c.web_disponible)actions.append(makeButton('Vincular QR',()=>openWebPanel(w,c,g,row)));
      if(c.canal==='cloud_api'&&c.api_disponible)actions.append(makeButton(verified?'Actualizar API':'Verificar API',()=>{if(whatsappCurrent(w,g))openCloudEditor(c)}));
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
  clearWebPanel();list.replaceChildren(node('p','Cargando números…','list-empty'));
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
  if(!confirm('¿Desactivar «'+c.nombre+'»? Se eliminará su credencial local si existe, el registro se conservará y no se podrá reactivar desde esta pantalla.'))return;
  clearWebPanel();closeCloudEditor();
  operations.busy=true;setWhatsAppFormBusy(true);notice();
  try{
    await api(whatsappPath(w,c.id),'DELETE');
    if(!whatsappCurrent(w,g))return;
    closeWhatsAppEditor();setWhatsAppFormBusy(true);const loaded=await loadWhatsApp();
    if(whatsappCurrent(w,g)&&loaded)notice('Número desactivado.');
  }catch(e){if(whatsappCurrent(w,g))whatsappError(e)}
  finally{if(whatsappCurrent(w,g)){operations.busy=false;setWhatsAppFormBusy(false)}}
}
function closeCloudEditor(){
  whatsappState.cloudEditing=null;const f=$('cloud-form');f.reset();for(const e of f.elements)e.disabled=false;$('cloud-connection-name').textContent='';visible('cloud-editor',false);
}
function openCloudEditor(c){
  if(operations.busy||operations.module!=='whatsapp'||state.active?.rol!=='owner'||c.canal!=='cloud_api'||c.estado!=='pending'||!c.api_disponible)return;
  clearWebPanel();closeWhatsAppEditor();closeCloudEditor();whatsappState.cloudEditing=c.id;
  $('cloud-connection-name').textContent=c.nombre+' · '+c.telefono;
  const f=$('cloud-form');f.elements.phone_number_id.value=c.api?.phone_number_id||'';visible('cloud-editor',true);f.elements.phone_number_id.focus();
}
async function verifyCloud(e){
  e.preventDefault();
  const w=state.active,g=operations.generation,id=whatsappState.cloudEditing,f=e.currentTarget;
  if(!w||!whatsappCurrent(w,g)||w.rol!=='owner'||!id||operations.busy)return;
  const phoneID=f.elements.phone_number_id.value.trim(),token=f.elements.access_token.value;
  if(!/^[1-9][0-9]{0,31}$/.test(phoneID)||!token||token.length>4096||!/^[A-Za-z0-9._~+/-]+=*$/.test(token)){f.elements.access_token.value='';notice('Escribe un identificador y una credencial válidos.',true);return}
  // Clear the write-only secret from the DOM before starting the network request.
  f.elements.access_token.value='';operations.busy=true;for(const input of f.elements)input.disabled=true;notice();
  try{
    await api(whatsappPath(w,id)+'/cloud','PUT',{phone_number_id:phoneID,access_token:token});
    if(!whatsappCurrent(w,g))return;
    closeCloudEditor();const loaded=await loadWhatsApp();
    if(whatsappCurrent(w,g)&&loaded)notice('Identidad verificada y credencial cifrada. Mensajes aún no habilitados.');
  }catch(err){if(whatsappCurrent(w,g))flagError(err)}
  finally{if(whatsappCurrent(w,g)){operations.busy=false;for(const input of f.elements)input.disabled=false}}
}
function setupWhatsApp(){
  $('cloud-form').addEventListener('submit',verifyCloud);
  $('cancel-cloud').addEventListener('click',()=>{if(!operations.busy)closeCloudEditor()});
  $('new-whatsapp').addEventListener('click',()=>openWhatsAppEditor());
  $('cancel-whatsapp').addEventListener('click',()=>{if(!operations.busy)closeWhatsAppEditor()});
  $('whatsapp-form').addEventListener('submit',saveWhatsApp);
  for(const [suffix,delta] of [['prev',-1],['next',1]])$('whatsapp-'+suffix).addEventListener('click',()=>{
    if(operations.module!=='whatsapp'||!canLeaveOperations())return;
    closeWhatsAppEditor();closeCloudEditor();whatsappState.offset=Math.max(0,whatsappState.offset+delta*whatsappPageSize);loadWhatsApp()
  });
}

function clearWebPanel(){
  whatsappState.qrGeneration++;
  clearTimeout(whatsappState.qrTimer);whatsappState.qrTimer=null;
  whatsappState.qrPanel?.remove();whatsappState.qrPanel=null;
}
async function openWebPanel(w,c,g,row){
  if(!whatsappCurrent(w,g)||operations.busy||w.rol!=='owner')return;
  clearWebPanel();closeWhatsAppEditor();closeCloudEditor();
  const seq=whatsappState.qrGeneration,panel=node('div',undefined,'qr-panel'),status=node('p','Preparando vinculación…'),image=node('img'),path=whatsappPath(w,c.id)+'/web';
  image.hidden=true;image.alt='Código QR de vinculación temporal';image.width=200;image.height=200;
  status.setAttribute('role','status');
  const current=()=>whatsappCurrent(w,g)&&whatsappState.qrGeneration===seq;
  const cancel=makeButton('Cancelar vinculación',async()=>{
    if(!current())return;cancel.disabled=true;
    try{await api(path,'DELETE');if(current())clearWebPanel()}catch(e){if(current()){status.textContent=e.message;cancel.disabled=false}}
  });
  panel.append(status,image,cancel);row.append(panel);whatsappState.qrPanel=panel;
  const labels={sin_vincular:'Sin vincular',iniciando:'Preparando vinculación…',esperando_qr:'Escanea el código con tu dispositivo autorizado.',escaneado:'Código escaneado. Verificando el número…',verificado_sin_sesion:'Identidad verificada. La sesión persistente y los mensajes aún no están habilitados.',numero_no_coincide:'El número no coincide.',caducado:'Código caducado. Inicia una nueva vinculación.',cancelado:'Vinculación cancelada.',error:'No se pudo completar la vinculación.'};
  const render=async(method)=>{
    try{
      const r=await api(path,method);if(!current())return;
      status.textContent=labels[r.estado]||'Estado no disponible';
      image.hidden=true;image.removeAttribute('src');
      if(r.estado==='esperando_qr'&&typeof r.qr==='string'&&r.qr.length<100000&&/^data:image\/png;base64,[A-Za-z0-9+/=]+$/.test(r.qr)){image.src=r.qr;image.hidden=false}
      if(['iniciando','esperando_qr','escaneado'].includes(r.estado))whatsappState.qrTimer=setTimeout(()=>{if(current())render('GET')},1500);
    }catch(e){if(current()){image.hidden=true;image.removeAttribute('src');status.textContent=e.message}}
  };
  await render('POST');
}
