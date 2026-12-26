// Test the real connection view with mocked authenticated data. No live credentials.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const path = require('node:path');
const source = fs.readFileSync(path.resolve(__dirname,'../web/conexiones.js'),'utf8');
const snippet = source.slice(source.indexOf('async function renderConexiones()'),source.indexOf('// =============== IA'));
(async () => {
  for (const nube of [true,false]) {
    const root = {innerHTML:''};
    let started=0, stopped=0, others=0;
    const ctx = {CN:{},S:{},window:{},$:()=>root,
      api:async p=>p==='/api/estado'?{modo_nube:nube}:{},
      stopNgPoll:()=>stopped++,drawNgrok:()=>started++,
      drawIA:()=>others++,drawDropi:()=>others++,drawWhatsApp:()=>others++,
      drawPagos:()=>others++,drawSeguridad:()=>others++,drawAsistencia:()=>others++,
      refreshBadges:()=>{}};
    vm.runInNewContext(snippet,ctx);
    await ctx.renderConexiones();
    assert.equal(stopped,1);
    assert.equal(started,nube?0:1);
    assert.equal(root.innerHTML.includes('id="cnNgrok"'),!nube);
    assert.equal(others,6);
  }
  console.log('Cloud connections hide tunnel; local mode retains it.');
})().catch(e=>{console.error(e);process.exitCode=1});
