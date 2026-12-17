'use strict';
const inboxState={offset:0,messageOffset:0,listGeneration:0,messageGeneration:0,selected:null};
const inboxPageSize=25, inboxMessagePageSize=50, inboxPageLimit=1000000;
function inboxPath(w,id){return operationPath(w,'conversations',id)}
function inboxCurrent(w,g){return operations.module==='conversations'&&operationCurrent(w,g)}
function inboxDate(timestamp){
  if(!Number.isSafeInteger(timestamp)||timestamp<=0)return '';
  const date=new Date(timestamp*1000);return Number.isNaN(date.valueOf())?'':date.toLocaleString('es-CO',{dateStyle:'medium',timeStyle:'short'})
}
function inboxTime(timestamp){
  const text=inboxDate(timestamp),time=node('time',text);
  if(text)time.dateTime=new Date(timestamp*1000).toISOString();
  return time
}
function closeInboxDetail(focus=false){
  const id=inboxState.selected;
  inboxState.selected=null;inboxState.messageOffset=0;inboxState.messageGeneration++;
  $('inbox-messages').replaceChildren();
  for(const el of ['inbox-sender','inbox-connection','inbox-message-page'])$(el).textContent='';
  $('inbox-newer').disabled=true;$('inbox-older').disabled=true;
  $('inbox-grid').classList.remove('inbox-open');visible('inbox-detail',false);
  for(const b of $('inbox-list').querySelectorAll('button[data-conversation]')){
    b.removeAttribute('aria-current');if(focus&&b.dataset.conversation===id)b.focus()
  }
}
function resetInbox(){
  closeInboxDetail();inboxState.listGeneration++;inboxState.offset=0;
  $('inbox-list').replaceChildren();$('inbox-count').textContent='';$('inbox-page').textContent='';
  $('inbox-prev').disabled=true;$('inbox-next').disabled=true;$('inbox-refresh').disabled=false;
}
async function loadInbox(){
  const w=state.active;if(!w||operations.module!=='conversations')return;
  const g=operations.generation,l=++inboxState.listGeneration,offset=inboxState.offset,list=$('inbox-list');
  const current=()=>inboxCurrent(w,g)&&inboxState.listGeneration===l;
  closeInboxDetail();list.replaceChildren(node('p','Cargando conversaciones…','list-empty'));
  $('inbox-count').textContent='';$('inbox-page').textContent='';$('inbox-prev').disabled=true;$('inbox-next').disabled=true;$('inbox-refresh').disabled=true;
  try{
    const rows=await api(inboxPath(w)+'?limit='+inboxPageSize+'&offset='+offset);
    if(!current())return;
    if(!Array.isArray(rows))throw Error('No se pudo interpretar la lista de conversaciones.');
    list.replaceChildren();
    if(!rows.length)list.append(node('p',offset?'No hay más conversaciones.':'Todavía no hay conversaciones.','list-empty'));
    for(const c of rows){
      const row=node('article',undefined,'inbox-row');
      const button=makeButton('',()=>{if(current())openInboxConversation(w,g,c)},'inbox-conversation');
      button.dataset.conversation=c.id;
      const header=node('span',undefined,'inbox-row-heading');header.append(node('strong',c.remitente),inboxTime(c.ultimo_mensaje_en));
      const channel=node('span',(c.nombre_conexion||'WhatsApp')+' · '+c.numero,'inbox-channel');
      const preview=node('span',c.ultimo_mensaje||'Mensaje sin texto disponible','inbox-preview');
      button.append(header,channel,preview);row.append(button);list.append(row)
    }
    $('inbox-count').textContent=rows.length+' en esta página';
    $('inbox-page').textContent='Página '+(Math.floor(offset/inboxPageSize)+1);
    $('inbox-prev').disabled=offset===0;
    $('inbox-next').disabled=rows.length<inboxPageSize||offset+inboxPageSize>inboxPageLimit;
  }catch(e){
    if(current()){
      list.replaceChildren(node('p','No se pudo cargar la lista.','list-empty'));
      $('inbox-prev').disabled=offset===0;flagError(e)
    }
  }finally{if(current())$('inbox-refresh').disabled=false}
}
function openInboxConversation(w,g,c){
  if(!inboxCurrent(w,g))return;
  closeInboxDetail();inboxState.selected=c.id;
  $('inbox-sender').textContent=c.remitente;
  $('inbox-connection').textContent=(c.nombre_conexion||'WhatsApp')+' · '+c.numero;
  for(const b of $('inbox-list').querySelectorAll('button[data-conversation]'))if(b.dataset.conversation===c.id)b.setAttribute('aria-current','true');
  $('inbox-grid').classList.add('inbox-open');visible('inbox-detail',true);
  $('inbox-sender').focus();notice();loadInboxMessages()
}
async function loadInboxMessages(){
  const w=state.active,id=inboxState.selected;if(!w||!id||operations.module!=='conversations')return;
  const g=operations.generation,m=++inboxState.messageGeneration,offset=inboxState.messageOffset,list=$('inbox-messages');
  const current=()=>inboxCurrent(w,g)&&id===inboxState.selected&&m===inboxState.messageGeneration;
  list.replaceChildren(node('p','Cargando mensajes…','list-empty'));$('inbox-message-page').textContent='';
  $('inbox-newer').disabled=true;$('inbox-older').disabled=true;
  try{
    const rows=await api(inboxPath(w,id)+'/messages?limit='+inboxMessagePageSize+'&offset='+offset);
    if(!current())return;
    if(!Array.isArray(rows))throw Error('No se pudo interpretar el historial de mensajes.');
    list.replaceChildren();
    if(!rows.length)list.append(node('p',offset?'No hay mensajes más antiguos.':'Todavía no hay mensajes.','list-empty'));
    // The API returns pages newest-first. Present each page in chat reading order.
    for(const message of rows.slice().reverse()){
      const bubble=node('article',undefined,'inbox-message');
      const isText=message.tipo==='text';
      bubble.append(node('p',isText?message.texto:'Mensaje recibido sin vista previa disponible.',isText?'':'inbox-unsupported'),inboxTime(message.enviado_en));
      list.append(bubble)
    }
    $('inbox-message-page').textContent='Página '+(Math.floor(offset/inboxMessagePageSize)+1);
    $('inbox-newer').disabled=offset===0;
    $('inbox-older').disabled=rows.length<inboxMessagePageSize||offset+inboxMessagePageSize>inboxPageLimit;
  }catch(e){
    if(current()){
      const retry=makeButton('Reintentar',()=>{if(current())loadInboxMessages()},'quiet');
      list.replaceChildren(node('p','No se pudo cargar el historial.','list-empty'),retry);
      $('inbox-newer').disabled=offset===0;flagError(e)
    }
  }
}
function setupInbox(){
  $('inbox-refresh').addEventListener('click',()=>{inboxState.offset=0;notice();loadInbox()});
  $('inbox-close').addEventListener('click',()=>closeInboxDetail(true));
  for(const [suffix,delta] of [['prev',-1],['next',1]])$('inbox-'+suffix).addEventListener('click',()=>{
    if(operations.module!=='conversations')return;
    inboxState.offset=Math.max(0,inboxState.offset+delta*inboxPageSize);notice();loadInbox()
  });
  for(const [suffix,delta] of [['newer',-1],['older',1]])$('inbox-'+suffix).addEventListener('click',()=>{
    if(operations.module!=='conversations'||!inboxState.selected)return;
    inboxState.messageOffset=Math.max(0,inboxState.messageOffset+delta*inboxMessagePageSize);notice();loadInboxMessages()
  })
}
