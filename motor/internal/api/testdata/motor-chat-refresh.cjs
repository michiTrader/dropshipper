const {JSDOM}=require('jsdom');
const assert=require('node:assert/strict');
const fs=require('node:fs');
const path=require('node:path');
const source=fs.readFileSync(path.resolve(__dirname,'../web/views.js'),'utf8');
(async()=>{
  const dom=new JSDOM('<div class="chat-layout"><div id="chatPane"></div></div>',{runScripts:'outside-only'});
  const w=dom.window,d=w.document;
  const snippet=source.slice(source.indexOf('let chatOpenRequest'),source.indexOf('function bindChatAttachments'));
  let rejectSend;
  Object.assign(w,{
    S:{chatPhone:'alpha',status:{modo_manual_nube:true}},
    $:(s,r=d)=>r.querySelector(s),STAGE:{},esc:s=>String(s??''),ic:()=>'',contactName:c=>c.phone,chatProductAvatar:()=>'',statusTag:()=>'',cop:()=>'',bindChatAttachments:()=>{},
    api:async url=>url.includes('/mensajes?')?[]:{contacto:{phone:url.split('/').at(-1),ai_paused:true},pedidos:[]},
    post:async url=>url.endsWith('/enviar')?new Promise((_,reject)=>{rejectSend=reject}):{},
    loadChatMessages:async()=>{},loadContacts:async()=>{},insertChatMessages:()=>{},toast:()=>{}
  });
  w.eval(snippet);
  await w.showChat('alpha');
  let input=d.querySelector('#chatText');input.value='draft alpha';input.focus();input.setSelectionRange(3,5);
  await w.showChat('alpha');
  input=d.querySelector('#chatText');
  assert.equal(input.value,'draft alpha');assert.equal(d.activeElement,input);assert.equal(input.selectionStart,3);assert.equal(input.selectionEnd,5);
  const submit=d.querySelector('#chatForm').onsubmit({preventDefault(){}});
  await w.showChat('alpha');
  rejectSend(Error('offline'));await submit;
  assert.equal(d.querySelector('#chatText').value,'draft alpha');
  w.S.chatPhone='beta';await w.showChat('beta');
  assert.equal(d.querySelector('#chatText').value,'');
  dom.window.close();
  console.log('Chat refresh preserves same-chat typing and never copies it to another contact.');
})().catch(e=>{console.error(e);process.exitCode=1});
