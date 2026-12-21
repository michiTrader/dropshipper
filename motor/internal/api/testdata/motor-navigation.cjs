// Run: NODE_PATH=/path/to/node_modules node motor/internal/api/testdata/motor-navigation.cjs
// Requires Playwright + Chromium (CHROMIUM_PATH optional). No live API or customer data.
const { chromium } = require('playwright');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const web = path.resolve(__dirname, '../web');
const contentType = { '.html': 'text/html', '.js': 'application/javascript', '.css': 'text/css', '.svg': 'image/svg+xml' };
(async () => {
  const browser = await chromium.launch({
    executablePath: process.env.CHROMIUM_PATH || undefined,
    args: ['--no-sandbox'],
  });
  try {
    for (const [width, height] of [[320,568],[390,844],[768,1024],[844,390],[1440,900]]) {
      const page = await browser.newPage({ viewport: { width, height } });
      const errors = [];
      page.on('pageerror', (e) => errors.push(e.message));
      await page.route('http://motor.test/**', async (route) => {
        const pathname = new URL(route.request().url()).pathname;
        if (pathname === '/boot.js') return route.fulfill({ body: '', contentType: 'application/javascript' });
        if (pathname === '/api/stats') return route.fulfill({ json: { por_aprobar: 3 } });
        if (pathname === '/api/estado') return route.fulfill({ json: {} });
        if (pathname.startsWith('/api/')) return route.fulfill({ json: [] });
        const file = path.join(web, pathname === '/' ? 'index.html' : pathname);
        if (fs.existsSync(file) && fs.statSync(file).isFile()) return route.fulfill({ path: file, contentType: contentType[path.extname(file)] || undefined });
        return route.fulfill({ status: 404 });
      });
      await page.goto('http://motor.test/#inicio');
      await page.evaluate(async () => {
        // Render only navigation against deterministic mocked routes.
        Object.keys(VIEWS).forEach(key => VIEWS[key] = () => {});
        document.querySelector('#app').classList.remove('hidden');
        hydrateIcons();
        S.proofs = 2;
        await refreshBadges();
        go();
      });
      // Execute real notification settings code without auto-starting the Motor.
      const boot = fs.readFileSync(path.join(web,'boot.js'),'utf8');
      await page.addScriptTag({content:boot.slice(boot.indexOf('window.MotorSounds ='))});
      const visible = await page.locator('#nav > a:visible, #mobileNavToggle:visible').evaluateAll(nodes => nodes.map(n => n.dataset.view || 'more'));
      if (width <= 900) {
        assert.deepEqual(visible, ['inicio','chats','pedidos','more']);
        assert.equal(await page.locator('#badgePedidos').textContent(), '5');
        assert.equal(await page.locator('#badgeMore').textContent(), '4');
        assert.match(await page.locator('#mobileNavToggle').getAttribute('aria-label'), /4 pasos/);
        await page.locator('#mobileNavToggle').click();
        assert.equal(await page.locator('#mobileNavToggle').getAttribute('aria-expanded'), 'true');
        assert.equal(await page.locator('#modalBox').getAttribute('role'), 'dialog');
        assert.equal(await page.locator('#modalBox [data-sheet-link]').count(), 7);
        assert.equal(await page.locator('#modalBox :focus').getAttribute('data-close'), '');
        await page.keyboard.press('Shift+Tab');
        assert.equal(await page.locator('#modalBox :focus').getAttribute('data-theme-set'), 'auto');
        await page.keyboard.press('Escape');
        assert.equal(await page.locator('#mobileNavToggle').getAttribute('aria-expanded'),'false');
        assert(await page.locator('#mobileNavToggle').evaluate(el => el===document.activeElement));
        await page.locator('#mobileNavToggle').click();
        await page.locator('#modalBox [data-sound-settings]').click();
        await page.locator('#motorSoundForm').waitFor({state:'visible'});
        assert.equal(await page.locator('#mobileNavToggle').getAttribute('aria-expanded'),'false');
        const sound = await page.locator('#modalBox').boundingBox();
        assert(sound.x >= -1 && sound.y >= -1 && sound.width <= width+1 && sound.height <= height+1);
        await page.keyboard.press('Escape');
        assert(await page.locator('#mobileNavToggle').evaluate(el=>el===document.activeElement));
        await page.locator('#mobileNavToggle').click();
        await page.locator('#modalBox a[href="#cazador"]').click();
        await page.waitForURL('**/#cazador');
        await page.locator('#mobileNavToggle.active').waitFor({state:'visible'});
        assert.match(await page.locator('#mobileNavToggle').getAttribute('aria-label'), /Búsqueda de productos/);
        await page.locator('#mobileNavToggle').click();
        await page.locator('#modalBox a[href="#aprobaciones"]').click();
        await page.waitForURL('**/#aprobaciones');
        await page.locator('#nav a[data-view="pedidos"].mobile-section-active').waitFor({state:'visible'});
        await page.locator('#view-aprobaciones h2:focus').waitFor({state:'visible'});
        await page.locator('#view-aprobaciones a[href="#pedidos"]').click();
        await page.waitForURL('**/#pedidos');
        await page.locator('.order-approval-link').waitFor({ state:'visible' });
        assert.equal(await page.locator('#badgeAprobQuick').textContent(), '5');
        await page.locator('#orderTools').click();
        assert(await page.locator('#orderCleanSim').isVisible());
        await page.keyboard.press('Escape');
        assert(!await page.locator('#orderCleanSim').isVisible());
        assert(await page.locator('#orderTools').evaluate(el=>el===document.activeElement));
        assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));
      } else {
        assert(visible.includes('aprobaciones') && visible.includes('conexiones') && visible.includes('cazador'));
        assert(!visible.includes('more'));
        assert(await page.locator('#navSounds').isVisible());
        await page.locator('#navSounds').click();
        await page.locator('#motorSoundForm').waitFor({state:'visible'});
        await page.keyboard.press('Escape');
        assert(await page.locator('#navSounds').evaluate(el=>el===document.activeElement));
      }
      await page.evaluate(() => {
        openModal('<h3>Ficha</h3><input id="demoDraft" value="texto sin guardar"><button id="demoAsk">Consultar</button>');
        const ask = document.querySelector('#demoAsk');
        ask.onclick = () => window.panelAssistant.open();
        ask.focus();
      });
      await page.locator('#demoAsk').click();
      assert(await page.locator('#panelAssistant').isVisible());
      assert(await page.locator('body').evaluate(el => el.classList.contains('assistant-over-modal')));
      assert(await page.locator('#modalBox').evaluate(el => el.inert));
      await page.locator('#assistantClose').click();
      assert(!await page.locator('#modalBox').evaluate(el => el.inert));
      assert.equal(await page.locator('#demoDraft').inputValue(), 'texto sin guardar');
      assert(await page.locator('#demoAsk').evaluate(el=>el===document.activeElement));
      await page.keyboard.press('Escape');
      assert(await page.locator('#modal').evaluate(el => el.classList.contains('hidden')));
      assert(!await page.locator('#app').evaluate(el => el.inert));
      assert.deepEqual(errors, []);
      console.log(width+'x'+height, 'navigation passed');
      await page.close();
    }
  } finally { await browser.close(); }
})().catch(err => { console.error(err); process.exitCode = 1 });
