'use strict';
const el=id=>document.getElementById(id);
const make=(tag,text,cls)=>{const n=document.createElement(tag);if(text!==undefined)n.textContent=String(text);if(cls)n.className=cls;return n};
const sections=['inicio','chats','pedidos','productos'];
let generation=0,snapshot=null,contact=null;
function clearPanel(){
  generation++;snapshot=null;contact=null;
  el('preview-business').textContent='Motor';
  el('preview-chat-name').textContent='Selecciona una conversación';
  for(const id of ['preview-kpis','preview-contacts','preview-messages','preview-orders','preview-products'])el(id).replaceChildren();
}
function showView(){
  const view=sections.includes(location.hash.slice(1))?location.hash.slice(1):'inicio';
  for(const name of sections){const section=el('view-'+name);section.hidden=name!==view;section.classList.toggle('active',name===view)}
  for(const a of document.querySelectorAll('[data-view]')){if(a.dataset.view===view)a.setAttribute('aria-current','page');else a.removeAttribute('aria-current')}
}
function table(id,head,rows){
  const target=el(id),thead=make('thead'),hr=make('tr'),body=make('tbody');
  head.forEach(h=>hr.append(make('th',h)));thead.append(hr);
  for(const row of rows){const tr=make('tr');for(const value of row)tr.append(make('td',value??''));body.append(tr)}
  if(!rows.length){const tr=make('tr'),td=make('td','Sin registros en esta instancia.');td.colSpan=head.length;tr.append(td);body.append(tr)}
  target.replaceChildren(thead,body);
}
function chooseContact(id){
  if(!snapshot)return;
  const c=snapshot.contactos.find(row=>row.id===id);
  if(!c)return;contact=id;
  el('preview-chat-name').textContent=c.nombre||'Contacto de prueba';
  for(const b of el('preview-contacts').querySelectorAll('button'))b.setAttribute('aria-current',String(Number(b.dataset.contact)===id));
  const rows=snapshot.mensajes.filter(m=>m.contacto===id).slice().reverse(),box=el('preview-messages');
  box.replaceChildren();
  for(const m of rows)box.append(make('div',m.texto,m.direccion==='out'?'bubble out':'bubble in'));
  if(!rows.length)box.append(make('p','Sin mensajes recientes.','muted'));
}
function render(data){
  snapshot=data.panel;el('preview-business').textContent=data.negocio;
  const labels=[['productos','Productos'],['contactos','Contactos'],['mensajes','Mensajes'],['pedidos','Pedidos']];
  for(const [key,label] of labels){const card=make('div',undefined,'kpi');card.append(make('div',label,'l'),make('div',snapshot.resumen[key],'v'));el('preview-kpis').append(card)}
  table('preview-products',['SKU','Nombre','Estado'],snapshot.productos.map(p=>[p.sku,p.nombre,p.activo?'Activo':'Archivado']));
  table('preview-orders',['Pedido','Producto','Estado','Unidades'],snapshot.pedidos.map(o=>[o.id,o.producto,o.estado,o.unidades]));
  for(const c of snapshot.contactos){const b=make('button',c.nombre||'Contacto de prueba','btn');b.type='button';b.dataset.contact=c.id;b.addEventListener('click',()=>chooseContact(c.id));el('preview-contacts').append(b)}
  if(snapshot.contactos.length)chooseContact(snapshot.contactos[0].id);else el('preview-contacts').append(make('p','Sin conversaciones.','muted'));
  el('preview-status').textContent='Vista de registros recientes · Datos sintéticos';
}
async function load(){
  clearPanel();const current=generation;el('preview-status').textContent='Cargando instancia…';
  try{
    const r=await fetch('./data',{method:'GET',credentials:'same-origin',cache:'no-store',headers:{Accept:'application/json'}});
    if(current!==generation)return;
    if(r.status===401){el('preview-status').textContent='Sesión vencida. Vuelve a Mis negocios.';return}
    if(!r.ok){el('preview-status').textContent='Instancia no disponible.';return}
    const data=await r.json();if(current!==generation)return;
    const p=data.panel;if(!p||!p.resumen||!['productos','contactos','mensajes','pedidos'].every(k=>Array.isArray(p[k])&&Number.isSafeInteger(p.resumen[k])&&p.resumen[k]>=0))throw Error('invalid panel');
    render(data);
  }catch{if(current===generation){clearPanel();el('preview-status').textContent='No se pudo cargar la instancia.'}}
}
document.addEventListener('visibilitychange',()=>{if(document.hidden){clearPanel();el('preview-status').textContent='Vista en pausa.'}else load()});
window.addEventListener('pagehide',clearPanel);
window.addEventListener('pageshow',e=>{if(e.persisted)load()});
window.addEventListener('hashchange',showView);
el('refresh').addEventListener('click',load);
showView();load();
