const {JSDOM}=require('jsdom');
const assert=require('node:assert/strict');
const fs=require('node:fs');
const path=require('node:path');
const source=fs.readFileSync(path.resolve(__dirname,'../web/ajustes.js'),'utf8');
(async()=>{
  for(const manual of [true,false]){
    const dom=new JSDOM('<main id="ajustes"></main>',{runScripts:'outside-only'});
    const w=dom.window,d=w.document;
    let saved;
    Object.assign(w,{
      $:(s,r=d)=>r.querySelector(s),$$:(s,r=d)=>[...r.querySelectorAll(s)],
      api:async p=>p==='/api/estado'?{modo_manual_nube:manual}:{negocio:{autonomia:{auto_aprobar_pedidos:true},conversacion:{seguimiento_activo:true}}},
      esc:s=>String(s??''),ic:()=>'',fld:(name)=>'<input name="'+name+'" value="test">',
      groupedInteger:String,Theme:{mode:()=>'light'},S:{status:{}},fmtTime:()=>'',toast:()=>{},refreshBadges:()=>{},
      formData:f=>Object.fromEntries(new w.FormData(f).entries()),
      put:async(p,v)=>{saved=v},busy:async(_,f)=>f()
    });
    // The browser exposes named controls directly on form elements.
    w.eval(source);
    await w.renderAjustes();
    const f=d.querySelector('#ajForm');
    for(const el of f.elements)if(el.name)Object.defineProperty(f,el.name,{value:el,configurable:true});
    for(const key of ['auto_aprobar_pedidos','seguimiento_activo']){
      assert.equal(f[key].disabled,manual);
      assert.equal(f[key].checked,!manual);
      f[key].checked=true; // even a manipulated client must not request auto
    }
    await f.onsubmit({preventDefault(){},target:f,submitter:f.querySelector('[type=submit]')});
    assert.equal(saved.autonomia.auto_aprobar_pedidos,!manual);
    assert.equal(saved.conversacion.seguimiento_activo,!manual);
    assert.equal(saved.conversacion.modo_manual_asistido,manual);
    // The owner switches the mode in the form: the options follow immediately.
    f.modo_respuesta.value=manual?'automatico':'manual';
    f.modo_respuesta.dispatchEvent(new w.Event('change'));
    for(const key of ['auto_aprobar_pedidos','seguimiento_activo'])assert.equal(f[key].disabled,!manual);
    dom.window.close();
  }
  console.log('Manual settings: blocked automatic options and safe save verified.');
})().catch(e=>{console.error(e);process.exitCode=1});
