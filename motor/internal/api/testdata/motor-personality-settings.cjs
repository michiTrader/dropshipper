const {JSDOM} = require('jsdom');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
(async () => {
  const dom = new JSDOM('<main id="ajustes"></main>', {runScripts:'outside-only'});
  const w = dom.window, d = w.document;
  let saved, opened = 0;
  Object.assign(w, {
    $: (s,r=d)=>r.querySelector(s), $$: (s,r=d)=>[...r.querySelectorAll(s)],
    api: async p=>p === '/api/estado' ? {modo_manual_nube:true} : {negocio:{persona:{
      perfil:'adaptativo', estilo:{longitud:'espejo', trato:'usted'},
      situaciones:{producto:'preguntar', cancela:'empatica', sin_datos:'humano'}
    }}},
    esc: s=>String(s??''), ic:()=>'', fld:name=>'<input name="'+name+'" value="test">',
    groupedInteger:String, Theme:{mode:()=>'light'}, S:{status:{}}, fmtTime:()=>'', toast:()=>{},
    refreshBadges:()=>{}, formData:f=>Object.fromEntries(new w.FormData(f).entries()),
    put:async (p,v)=>{saved=v}, busy:async(_,f)=>f(), panelAssistant:{openPersonality:()=>{opened++;}}
  });
  w.eval(fs.readFileSync(path.resolve(__dirname, '../web/ajustes.js'), 'utf8'));
  await w.renderAjustes();
  const f = d.querySelector('#ajForm');
  for (const el of f.elements) if(el.name) Object.defineProperty(f,el.name,{value:el,configurable:true});
  const set = (name,value) => {
    f.elements.namedItem(name).value = value;
    f.elements.namedItem(name).dispatchEvent(new w.Event('change', {bubbles:true}));
  };
  const example = d.querySelector('#personaExampleList');
  assert.match(example.textContent,/Qué producto le interesa/);
  assert.match(example.textContent,/puede atenderle una persona/);
  set('situacion_producto','opciones');
  assert.match(example.textContent,/producto del catálogo le interesa/);
  set('estilo_trato','tu');
  assert.match(example.textContent,/producto del catálogo te interesa/);
  assert.match(example.textContent,/puede atenderte una persona/);
  set('persona_instrucciones','Saluda por el nombre.\nEnvía la foto cuando pregunten por un producto.');
  d.querySelector('#personaWithLaia').click();
  assert.equal(opened,1);
  assert.equal(saved,undefined);
  await f.onsubmit({preventDefault(){},target:f,submitter:f.querySelector('[type=submit]')});
  assert.equal(saved.persona.perfil,'adaptativo');
  assert.equal(saved.persona.estilo.longitud,'espejo');
  assert.equal(saved.persona.situaciones.producto,'opciones');
  assert.equal(saved.persona.situaciones.sin_datos,'humano');
  assert.equal(saved.persona.instrucciones,'Saluda por el nombre.\nEnvía la foto cuando pregunten por un producto.');
  saved=undefined;
  d.querySelector('#personaReset').click();
  assert.equal(f.persona_perfil.value,'equilibrado');
  assert.equal(f.estilo_longitud.value,'');
  assert.equal(f.situacion_sin_datos.value,'');
  assert.equal(f.persona_nombre.value,'test');
  assert.equal(f.persona_instrucciones.value,'Saluda por el nombre.\nEnvía la foto cuando pregunten por un producto.');
  assert.equal(saved,undefined);
  await f.onsubmit({preventDefault(){},target:f,submitter:f.querySelector('[type=submit]')});
  assert.equal(saved.persona.situaciones.producto,'');
  assert.equal(saved.autonomia.auto_aprobar_pedidos,false);
  dom.window.close();
  console.log('Personality options, local previews, Laia shortcut, explicit save and scoped reset verified.');
})().catch(e=>{console.error(e);process.exitCode=1});
