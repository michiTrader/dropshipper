'use strict';
const operations={module:'catalog',generation:0,offset:0,customer:null,busy:false,orderAttempt:null,choices:{customers:[],catalog:[]},more:{customers:false,catalog:false},loading:{customers:false,catalog:false},detailGeneration:0,listGeneration:0,editorGeneration:0};
const modules=['catalog','customers','orders','whatsapp','conversations','assistant'];
const pageSize=25, choiceSize=100;
function operationPath(w,resource,id){return '/api/workspaces/'+encodeURIComponent(w.id)+'/'+resource+(id?'/'+encodeURIComponent(id):'')}
function operationCurrent(w,g){return state.active?.id===w.id&&operations.generation===g}
function canLeaveOperations(){
  if(operations.busy){notice('Espera a que termine la operación.');return false}
  return !operations.orderAttempt||confirm('El último guardado puede haber creado un borrador. Revisa la lista de pedidos antes de crear otro. ¿Salir del formulario?')
}
function resetOperations(){
  resetWhatsApp();resetInbox();resetAssistant();
  operations.generation++;operations.detailGeneration++;operations.listGeneration++;operations.editorGeneration++;operations.offset=0;operations.customer=null;operations.busy=false;operations.orderAttempt=null;
  operations.choices={customers:[],catalog:[]};operations.more={customers:false,catalog:false};operations.loading={customers:false,catalog:false};
  for(const id of ['customer-list','order-list','order-detail','order-lines'])$(id).replaceChildren();
  for(const id of ['customer-count','customer-page','order-count','order-page','order-total'])$(id).textContent='';
  $('customer-form').reset();$('order-form').reset();$('order-form').elements.cliente.replaceChildren();
  $('order-fields').disabled=false;$('cancel-order').disabled=false;$('save-order').disabled=false;$('save-order').textContent='Guardar borrador';
  for(const id of ['customer-editor','order-editor','order-detail','more-customers','more-items'])visible(id,false);
}
function setModule(module){
  operations.module=module;
  for(const id of modules)visible(id,id===module);
  for(const b of document.querySelectorAll('[data-module]')){if(b.dataset.module===module)b.setAttribute('aria-current','page');else b.removeAttribute('aria-current')}
  const owner=state.active?.rol==='owner';
  visible('new-customer',owner);visible('new-order',owner);visible('new-whatsapp',owner);
}
function switchModule(module){
  if(!modules.includes(module)||!state.active||operations.module===module||!canLeaveOperations())return;
  state.generation++;closeEditor();resetOperations();notice();setModule(module);
  if(module==='catalog'){state.offset=0;state.items=[];$('catalog-list').replaceChildren(node('p','Cargando catálogo…','list-empty'));loadCatalog().catch(flagError)}
  else if(module==='whatsapp')loadWhatsApp();
  else if(module==='conversations')loadInbox();
  else if(module==='assistant')loadAssistant();
  else loadOperations();
}
function makeButton(text,handler,cls){const b=node('button',text,cls);b.type='button';b.addEventListener('click',handler);return b}
function renderPage(resource,rows){
  const prefix=resource==='customers'?'customer':'order';
  $(prefix+'-count').textContent=rows.length+' en esta página';
  $(prefix+'-page').textContent='Página '+(Math.floor(operations.offset/pageSize)+1);
  $(prefix+'-prev').disabled=operations.offset===0;
  $(prefix+'-next').disabled=rows.length<pageSize||operations.offset+pageSize>1000000;
}
async function loadOperations(){
  const w=state.active,resource=operations.module;if(!w||resource==='catalog')return;
  const g=operations.generation,l=++operations.listGeneration,offset=operations.offset,prefix=resource==='customers'?'customer':'order',list=$(prefix+'-list');
  list.replaceChildren(node('p','Cargando…','list-empty'));$(prefix+'-prev').disabled=true;$(prefix+'-next').disabled=true;
  try{
    const rows=await api(operationPath(w,resource)+'?limit='+pageSize+'&offset='+offset);
    if(!operationCurrent(w,g)||l!==operations.listGeneration)return;
    if(!rows.length)list.replaceChildren(node('p',offset?'No hay más resultados.':resource==='customers'?'Todavía no hay clientes.':'Todavía no hay pedidos.','list-empty'));
    else if(resource==='customers')renderCustomers(rows,w,list);
    else renderOrders(rows,w,list);
    renderPage(resource,rows);
  }catch(e){if(operationCurrent(w,g)&&l===operations.listGeneration){list.replaceChildren(node('p','No se pudo cargar la lista.','list-empty'),makeButton('Reintentar',loadOperations,'quiet'));flagError(e)}}
}
function renderCustomers(rows,w,list){
  list.replaceChildren();
  for(const c of rows){
    const row=node('article',undefined,'item'),info=node('div');
    info.append(node('h3',c.nombre));if(c.telefono)info.append(node('p',c.telefono));if(c.correo)info.append(node('p',c.correo));row.append(info);
    if(w.rol==='owner'){const actions=node('div',undefined,'item-actions');actions.append(makeButton('Editar',()=>openCustomer(c)),makeButton('Archivar',()=>archiveCustomer(w,c),'archive'));row.append(actions)}
    list.append(row)
  }
}
function openCustomer(c=null){
  if(operations.busy||state.active?.rol!=='owner')return;
  operations.customer=c?.id||null;const f=$('customer-form');f.reset();
  if(c){f.elements.nombre.value=c.nombre;f.elements.correo.value=c.correo;f.elements.telefono.value=c.telefono}
  $('customer-editor-title').textContent=c?'Editar cliente':'Nuevo cliente';visible('customer-editor',true);f.elements.nombre.focus()
}
function closeCustomer(){if(operations.busy)return;operations.customer=null;$('customer-form').reset();visible('customer-editor',false)}
async function archiveCustomer(w,c){
  if(operations.busy||state.active?.id!==w.id||!confirm('¿Archivar «'+c.nombre+'»? Sus pedidos se conservarán.'))return;
  const g=operations.generation;operations.busy=true;
  try{await api(operationPath(w,'customers',c.id),'DELETE');if(operationCurrent(w,g)){operations.busy=false;closeCustomer();await loadOperations();if(operationCurrent(w,g))notice('Cliente archivado.')}}
  catch(e){if(operationCurrent(w,g))flagError(e)}finally{if(state.active?.id===w.id)operations.busy=false}
}
async function saveCustomer(e){
  e.preventDefault();const f=e.currentTarget,w=state.active,c=operations.customer,g=operations.generation,b=f.querySelector('[type=submit]');
  if(!w||w.rol!=='owner'||operations.busy)return;
  operations.busy=true;b.disabled=true;
  try{await api(operationPath(w,'customers',c),c?'PUT':'POST',{nombre:f.elements.nombre.value,correo:f.elements.correo.value,telefono:f.elements.telefono.value});
    if(operationCurrent(w,g)){operations.busy=false;closeCustomer();operations.offset=0;await loadOperations();if(operationCurrent(w,g))notice('Cliente guardado.')}
  }catch(e){if(operationCurrent(w,g))flagError(e)}finally{b.disabled=false;if(state.active?.id===w.id)operations.busy=false}
}
function orderDate(o){return new Date(o.creado_en*1000).toLocaleString('es-CO',{dateStyle:'medium',timeStyle:'short'})}
function orderReference(o){return 'Pedido '+o.id.slice(0,8)}
function renderOrders(rows,w,list){
  list.replaceChildren();
  for(const o of rows){
    const row=node('article',undefined,'item'),info=node('div');
    info.append(node('span','Borrador','pill'),node('h3',orderReference(o)),node('p',o.cliente_nombre||'Cliente'),node('p',orderDate(o)),node('p',moneyLabel(o.total_unidades_menores,o.moneda),'money'));
    const actions=node('div',undefined,'item-actions');actions.append(makeButton('Ver detalle',()=>openOrderDetail(w,o.id)));row.append(info,actions);list.append(row)
  }
}
async function openOrderDetail(w,id){
  if(!canLeaveOperations())return;closeOrder();
  const g=operations.generation,d=++operations.detailGeneration,box=$('order-detail');box.replaceChildren(node('p','Cargando pedido…'));visible('order-detail',true);
  try{
    const order=await api(operationPath(w,'orders',id));
    const customer=await api(operationPath(w,'customers',order.cliente_id));
    if(!operationCurrent(w,g)||d!==operations.detailGeneration)return;
    const head=node('div',undefined,'module-heading');head.append(node('h2',orderReference(order)),makeButton('Cerrar',()=>{operations.detailGeneration++;box.replaceChildren();visible('order-detail',false)},'quiet'));
    box.replaceChildren(head,node('p','Borrador · '+orderDate(order)),node('h3',customer.nombre+(customer.archivado_en?' (archivado)':'')));
    for(const l of order.articulos){const row=node('div',undefined,'detail-line'),info=node('div');info.append(node('strong',l.nombre),node('p',l.cantidad+' × '+moneyLabel(l.precio_unitario_unidades_menores,order.moneda)));row.append(info,node('strong',moneyLabel(l.cantidad*l.precio_unitario_unidades_menores,order.moneda)));box.append(row)}
    const total=node('p',undefined,'order-total');total.append(node('span','Total guardado'),node('strong',moneyLabel(order.total_unidades_menores,order.moneda)));box.append(total);
  }catch(e){if(operationCurrent(w,g)&&d===operations.detailGeneration){box.replaceChildren(node('p','No se pudo cargar el detalle.'),makeButton('Cerrar',()=>{operations.detailGeneration++;visible('order-detail',false)},'quiet'));flagError(e)}}
}
function fillSelect(select,choices,placeholder,label){const selected=select.value;select.replaceChildren();const first=node('option',placeholder);first.value='';select.append(first);for(const c of choices){const o=node('option',label(c));o.value=c.id;select.append(o)}if(choices.some(c=>c.id===selected))select.value=selected}
function fillOrderChoices(){
  const f=$('order-form');fillSelect(f.elements.cliente,operations.choices.customers,'Seleccionar cliente',c=>c.nombre+(c.telefono?' · '+c.telefono:''));
  for(const select of $('order-lines').querySelectorAll('select'))fillSelect(select,operations.choices.catalog,'Seleccionar artículo',c=>c.nombre+' · '+moneyLabel(c.precio_unidades_menores,c.moneda));
  visible('more-customers',operations.more.customers);visible('more-items',operations.more.catalog);updateEstimate()
}
async function loadChoices(resource,w,g){
  if(!w)return;const editor=operations.editorGeneration;
  const current=()=>operationCurrent(w,g)&&editor===operations.editorGeneration&&!$('order-editor').hidden;
  if(operations.loading[resource])return;
  operations.loading[resource]=true;
  const more=$(resource==='customers'?'more-customers':'more-items');more.disabled=true;
  try{
    const rows=await api(operationPath(w,resource)+'?limit='+choiceSize+'&offset='+operations.choices[resource].length);
    if(!current())return;
    const ids=new Set(operations.choices[resource].map(c=>c.id));operations.choices[resource].push(...rows.filter(c=>!ids.has(c.id)));operations.more[resource]=rows.length===choiceSize;fillOrderChoices()
  }catch(e){if(current()){operations.more[resource]=true;visible(resource==='customers'?'more-customers':'more-items',true);flagError(e)}}finally{
    if(current()){operations.loading[resource]=false;more.disabled=false}
  }
}
function appendOrderLine(){
  const parent=$('order-lines');if(parent.children.length>=50)return;
  const row=node('div',undefined,'order-line'),itemLabel=node('label','Artículo'),select=node('select'),qtyLabel=node('label','Cantidad'),qty=node('input');
  select.required=true;qty.type='number';qty.min='1';qty.max='1000';qty.step='1';qty.value='1';qty.required=true;
  itemLabel.append(select);qtyLabel.append(qty);
  select.addEventListener('change',updateEstimate);qty.addEventListener('input',updateEstimate);
  const remove=makeButton('Quitar',()=>{row.remove();updateEstimate()},'quiet');row.append(itemLabel,qtyLabel,remove);parent.append(row);fillOrderChoices();
}
function readLines(){return Array.from($('order-lines').children,row=>({articulo_id:row.querySelector('select').value,cantidad:Number(row.querySelector('input').value)}))}
function updateEstimate(){
  const w=state.active;if(!w)return;const lines=readLines(),seen=new Set();let total=0,valid=lines.length>0;
  for(const row of $('order-lines').children)row.querySelector('button').disabled=lines.length===1;
  for(const l of lines){const i=operations.choices.catalog.find(c=>c.id===l.articulo_id);if(!i||seen.has(l.articulo_id)||!Number.isSafeInteger(l.cantidad)||l.cantidad<1||l.cantidad>1000){valid=false;continue}seen.add(l.articulo_id);total+=i.precio_unidades_menores*l.cantidad}
  if(total>1000000000000000||!Number.isSafeInteger(total))valid=false;
  $('order-total').textContent=valid?moneyLabel(total,w.moneda):'—';
  $('save-order').disabled=operations.busy||(!operations.orderAttempt&&(!valid||!$('order-form').elements.cliente.value));
  $('add-line').disabled=lines.length>=50;
}
function closeOrder(){
  operations.editorGeneration++;operations.orderAttempt=null;operations.choices={customers:[],catalog:[]};operations.more={customers:false,catalog:false};operations.loading={customers:false,catalog:false};$('order-form').reset();$('order-form').elements.cliente.replaceChildren();$('order-lines').replaceChildren();$('order-fields').disabled=false;$('save-order').textContent='Guardar borrador';visible('order-editor',false);visible('more-customers',false);visible('more-items',false)
}
async function openOrder(){
  const w=state.active;if(!w||w.rol!=='owner'||!canLeaveOperations())return;
  closeOrder();operations.detailGeneration++;visible('order-detail',false);$('order-detail').replaceChildren();
  const g=operations.generation,editor=operations.editorGeneration;visible('order-editor',true);appendOrderLine();$('save-order').disabled=true;
  await Promise.all([loadChoices('customers',w,g),loadChoices('catalog',w,g)]);
  if(!operationCurrent(w,g)||editor!==operations.editorGeneration||$('order-editor').hidden)return;
  if(!operations.choices.customers.length||!operations.choices.catalog.length)notice('Crea al menos un cliente y un artículo activo para guardar un pedido.');$('order-form').elements.cliente.focus()
}
async function saveOrder(e){
  e.preventDefault();const w=state.active,g=operations.generation,f=e.currentTarget;if(!w||w.rol!=='owner'||operations.busy)return;
  if(!operations.orderAttempt){
    const lines=readLines(),customer=f.elements.cliente.value;
    if(!customer||!lines.length||new Set(lines.map(l=>l.articulo_id)).size!==lines.length||lines.some(l=>!l.articulo_id||!Number.isSafeInteger(l.cantidad)||l.cantidad<1||l.cantidad>1000)){notice('Selecciona un cliente y artículos diferentes con cantidades válidas.',true);return}
    operations.orderAttempt={solicitud_id:crypto.randomUUID(),cliente_id:customer,articulos:lines};
  }
  operations.busy=true;$('order-fields').disabled=true;$('save-order').disabled=true;$('cancel-order').disabled=true;
  try{const order=await api(operationPath(w,'orders'),'POST',operations.orderAttempt);
    if(operationCurrent(w,g)){operations.busy=false;closeOrder();operations.offset=0;await loadOperations();if(operationCurrent(w,g)){notice('Borrador guardado.');await openOrderDetail(w,order.id)}}
  }catch(e){if(operationCurrent(w,g)){
    if(e.status>=400&&e.status<500){operations.orderAttempt=null;$('order-fields').disabled=false;flagError(e)}
    else{notice('No se pudo confirmar el guardado. Reintenta con la misma solicitud para evitar duplicados.',true);$('save-order').textContent='Reintentar guardado'}
  }}finally{if(state.active?.id===w.id){operations.busy=false;$('cancel-order').disabled=false;if(!operations.orderAttempt)$('save-order').textContent='Guardar borrador';updateEstimate()}}
}
function setupOperations(){
  setupWhatsApp();setupInbox();setupAssistant();
  for(const b of document.querySelectorAll('[data-module]'))b.addEventListener('click',()=>switchModule(b.dataset.module));
  $('new-customer').addEventListener('click',()=>openCustomer());$('cancel-customer').addEventListener('click',closeCustomer);$('customer-form').addEventListener('submit',saveCustomer);
  $('new-order').addEventListener('click',openOrder);$('cancel-order').addEventListener('click',()=>{if(canLeaveOperations()){closeOrder();loadOperations()}});
  $('order-form').addEventListener('submit',saveOrder);$('order-form').elements.cliente.addEventListener('change',updateEstimate);$('add-line').addEventListener('click',appendOrderLine);
  $('more-customers').addEventListener('click',()=>loadChoices('customers',state.active,operations.generation));$('more-items').addEventListener('click',()=>loadChoices('catalog',state.active,operations.generation));
  for(const prefix of ['customer','order'])for(const [suffix,delta] of [['prev',-1],['next',1]])$(prefix+'-'+suffix).addEventListener('click',()=>{if(!canLeaveOperations())return;closeCustomer();closeOrder();operations.detailGeneration++;visible('order-detail',false);$('order-detail').replaceChildren();operations.offset=Math.max(0,operations.offset+delta*pageSize);loadOperations()});
}
