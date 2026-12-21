'use strict';
(() => {
  const panel=$('motor-isolated-panel');
  if(!panel)return;
  let epoch=0, detailEpoch=0, workspace=null, tab='products', offset=0, more=false, phone='', before=0;
  const pageSize=50;
  const current=(e,w)=>epoch===e&&workspace===w&&state.active?.id===w;
  const base=w=>'/api/workspaces/'+encodeURIComponent(w)+'/motor';
  function reset(){
    epoch++;detailEpoch++;workspace=null;phone='';offset=0;before=0;more=false;
    for(const id of ['isolated-data','isolated-messages'])$(id).replaceChildren();
    for(const id of ['isolated-contact','isolated-status','isolated-message-status','isolated-page'])$(id).textContent='';
    visible('motor-isolated-panel',false);visible('isolated-detail',false);visible('isolated-pagination',false);visible('saas-modules',true);
  }
  async function request(path, valid, method='GET',body){
    const opts={method,cache:'no-store',credentials:'same-origin',headers:{Accept:'application/json'}};
    if(body!==undefined){opts.headers['Content-Type']='application/json';opts.body=JSON.stringify(body)}
    const response=await fetch(path,opts);
    if(!valid())return;
    if(response.status===401){signedOut();return}
    if(!response.ok)throw new Error(response.status===503?'Motor no disponible. Intenta actualizar.':'No se pudo completar la operación.');
    const data=await response.json();return valid()?data:undefined;
  }
  function closeDetail(){
    detailEpoch++;phone='';before=0;visible('isolated-detail',false);$('isolated-contact').textContent='';$('isolated-messages').replaceChildren();$('isolated-message-status').textContent='';visible('isolated-older',false);
  }
  async function list(){
    if(!workspace)return;
    const e=++epoch,w=workspace, t=tab, currentOffset=offset, valid=()=>current(e,w);
    closeDetail();$('isolated-data').replaceChildren();$('isolated-status').textContent='Cargando…';visible('isolated-pagination',false);
    try {
      const data=await request(base(w)+(t==='products'?'/catalog?offset='+currentOffset:'/conversations?offset='+currentOffset+'&archived='+$('isolated-archived').checked),valid);
      if(!data||!valid())return;
      const rows=t==='products'?data.productos:data.contactos;
      if(!Array.isArray(rows))throw new Error('Respuesta inválida.');
      for(const r of rows){
        const article=node('article',undefined,'item isolated-row'), info=node('div');
        if(t==='products'){
          info.append(node('h3',r.nombre||r.sku),node('p',r.categoria||''),node('p',r.descripcion||''),node('small',r.activo?'Activo':'Inactivo'));
          if(r.precio>0)info.append(node('p',new Intl.NumberFormat('es-CO',{style:'currency',currency:'COP',maximumFractionDigits:0}).format(r.precio),'money'));
          const b=node('button',r.activo?'Desactivar':'Activar','quiet');b.type='button';b.disabled=!/^[A-Za-z0-9_.-]{1,100}$/.test(r.sku);
          b.onclick=async()=>{
            if(!valid()||!confirm((r.activo?'Desactivar':'Activar')+' este producto?'))return;
            b.disabled=true;
            try{const saved=await request(base(w)+'/catalog/'+encodeURIComponent(r.sku)+'/active',valid,'PUT',{activo:!r.activo});if(saved&&valid())await list()}
            catch(err){if(valid()){$('isolated-status').textContent=err.message;b.disabled=false}}
          };article.append(info,b);
        }else{
          info.append(node('h3',r.nombre||r.phone),node('p',r.resumen||''),node('small',[r.estado,r.no_leidos?r.no_leidos+' sin leer':'',r.pausada?'IA en pausa':''].filter(Boolean).join(' · ')));
          const b=node('button','Abrir','quiet');b.type='button';b.onclick=()=>{if(valid())openChat(r.phone)};article.append(info,b);
        }
        $('isolated-data').append(article);
      }
      more=data.mas===true;$('isolated-status').textContent=rows.length?'':'No hay registros en esta página.';
      $('isolated-page').textContent='Página '+(Math.floor(offset/pageSize)+1);$('isolated-prev').disabled=offset===0;$('isolated-next').disabled=!more;visible('isolated-pagination',offset>0||more);
    }catch(err){if(valid())$('isolated-status').textContent=err.message}
  }
  async function openChat(p, older=false){
    if(!older){closeDetail();phone=p;visible('isolated-detail',true)}
    const e=epoch,d=++detailEpoch,w=workspace, valid=()=>current(e,w)&&detailEpoch===d&&phone===p;
    $('isolated-message-status').textContent='Cargando…';visible('isolated-older',false);
    try{
      const data=await request(base(w)+'/conversations/'+encodeURIComponent(p)+'/messages?before='+before,valid);
      if(!data||!valid())return;
      $('isolated-contact').textContent=data.contacto.nombre||data.contacto.phone;
      const rows=data.mensajes;
      if(!Array.isArray(rows))throw new Error('Respuesta inválida.');
      const fragment=document.createDocumentFragment();
      for(const m of rows){const b=node('article',undefined,'isolated-message'+(m.direccion==='out'?' out':''));b.append(node('small',[m.emisor||m.direccion,m.fecha?new Date(m.fecha).toLocaleString('es-CO'):''].filter(Boolean).join(' · ')),node('p',m.texto));fragment.append(b)}
      if(older)$('isolated-messages').prepend(fragment);else $('isolated-messages').replaceChildren(fragment);
      if(rows.length)before=rows[0].id;
      $('isolated-message-status').textContent=rows.length?'':'No hay mensajes.';
      visible('isolated-older',data.mas===true&&rows.length>0);
    }catch(err){if(valid()){$('isolated-message-status').textContent=err.message;visible('isolated-older',older)}}
  }
  function chooseTab(t){tab=t;offset=0;$('isolated-products').setAttribute('aria-current',t==='products'?'page':'false');$('isolated-chats').setAttribute('aria-current',t==='chats'?'page':'false');visible('isolated-archived-label',t==='chats');list()}
  function open(){if(!state.active||!canLeaveOperations())return;reset();resetOperations();state.generation++;closeEditor();setModule('catalog');workspace=state.active.id;visible('saas-modules',false);visible('motor-isolated-panel',true);$('isolated-archived').checked=false;chooseTab('products');$('isolated-title').focus()}
  window.isolatedMotor={reset,open};
  $('motor-isolated-open').onclick=open;
  $('isolated-close').onclick=()=>{reset();$('motor-isolated-open').focus();state.offset=0;loadCatalog().catch(flagError)};
  $('isolated-products').onclick=()=>chooseTab('products');
  $('isolated-chats').onclick=()=>chooseTab('chats');
  $('isolated-reload').onclick=list;
  $('isolated-archived').onchange=()=>{offset=0;list()};
  $('isolated-prev').onclick=()=>{if(offset>=pageSize){offset-=pageSize;list()}};
  $('isolated-next').onclick=()=>{if(more){offset+=pageSize;list()}};
  $('isolated-detail-close').onclick=closeDetail;
  $('isolated-older').onclick=()=>{if(phone)openChat(phone,true)};
})();
