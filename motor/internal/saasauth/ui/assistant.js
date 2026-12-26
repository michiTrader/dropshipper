'use strict';
const assistantState={generation:0,loaded:false};
function assistantCurrent(w,g,l){return operations.module==='assistant'&&operationCurrent(w,g)&&l===assistantState.generation}
function resetAssistant(){
  assistantState.generation++;assistantState.loaded=false;
  const f=$('assistant-form');f.reset();f.elements.modo.selectedIndex=-1;
  $('assistant-fields').disabled=true;$('assistant-save').disabled=true;
  $('assistant-loading').replaceChildren();$('assistant-updated').textContent='';
  visible('assistant-loading',false);visible('assistant-card',false);visible('assistant-save',false);visible('assistant-readonly',false);
}
function renderAssistant(data,w){
  if(!data||typeof data.nombre!=='string'||typeof data.tono!=='string'||typeof data.instrucciones!=='string'||!['manual','off'].includes(data.modo))throw Error('No se pudo interpretar la configuración.');
  const f=$('assistant-form');for(const k of ['nombre','tono','instrucciones','modo'])f.elements[k].value=data[k];
  $('assistant-updated').textContent=data.actualizado_en?'Último cambio: '+inboxDate(data.actualizado_en):'Configuración predeterminada.';
  assistantState.loaded=true;visible('assistant-loading',false);visible('assistant-card',true);
  $('assistant-fields').disabled=w.rol!=='owner';$('assistant-save').disabled=w.rol!=='owner';
  visible('assistant-save',w.rol==='owner');visible('assistant-readonly',w.rol!=='owner')
}
async function loadAssistant(){
  const w=state.active;if(!w||operations.module!=='assistant')return;
  resetAssistant();const g=operations.generation,l=assistantState.generation,current=()=>assistantCurrent(w,g,l);
  const box=$('assistant-loading');box.append(node('p','Cargando configuración…'));visible('assistant-loading',true);
  try{
    const data=await api(operationPath(w,'assistant'));if(current())renderAssistant(data,w)
  }catch(e){if(current()){box.replaceChildren(node('p','No se pudo cargar la configuración.'),makeButton('Reintentar',()=>{if(current())loadAssistant()},'quiet'));flagError(e)}}
}
async function saveAssistant(e){
  e.preventDefault();
  const w=state.active,g=operations.generation,l=assistantState.generation,f=e.currentTarget;
  const current=()=>assistantCurrent(w,g,l);
  if(!w||!current()||w.rol!=='owner'||!assistantState.loaded||operations.busy)return;
  const payload={nombre:f.elements.nombre.value.trim(),tono:f.elements.tono.value.trim(),instrucciones:f.elements.instrucciones.value.trim(),modo:f.elements.modo.value};
  if(!payload.nombre||!payload.tono||!['manual','off'].includes(payload.modo)){notice('Completa el nombre y el estilo de respuesta del asistente.',true);return}
  operations.busy=true;$('assistant-fields').disabled=true;$('assistant-save').disabled=true;notice();
  try{
    const saved=await api(operationPath(w,'assistant'),'PUT',payload);
    if(current()){renderAssistant(saved,w);notice('Configuración guardada. No se habilitaron mensajes automáticos.')}
  }catch(e){if(current())flagError(e)}finally{if(current()){operations.busy=false;$('assistant-fields').disabled=false;$('assistant-save').disabled=false}}
}
function setupAssistant(){$('assistant-form').addEventListener('submit',saveAssistant)}
