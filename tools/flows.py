#!/usr/bin/env python3
"""Verificación de flujos: python3 tools/flows.py [url]. Sale con código 1 si algo falla."""
import sys
from playwright.sync_api import sync_playwright
URL = sys.argv[1] if len(sys.argv) > 1 else 'http://localhost:8080'
res = []
def check(name, ok, extra=''):
    res.append(ok); print(('OK   ' if ok else 'FALLA'), name, extra)

with sync_playwright() as p:
    b = p.chromium.launch()
    ctx = b.new_context(viewport={'width': 390, 'height': 800}, has_touch=True, is_mobile=True, service_workers='allow')
    pg = ctx.new_page(); errs = []
    pg.on('pageerror', lambda e: errs.append(str(e)))
    pg.goto(URL); pg.wait_for_timeout(1200)

    # 1. navegación por la barra inferior
    pg.click('#nav a[data-view="pedidos"]'); pg.wait_for_timeout(300)
    check('nav: Pedidos activo', pg.evaluate("location.hash") == '#pedidos' and pg.locator('#view-pedidos.active').count() == 1)
    check('nav: aria-current', pg.locator('#nav a[aria-current="page"]').count() == 1)
    pg.click('#nav a[data-view="inicio"]'); pg.wait_for_timeout(500)

    # 2. selector de período: toque
    t = pg.locator('#salesPeriod'); t.scroll_into_view_if_needed()
    t.tap(); pg.wait_for_timeout(200)
    check('período: toque abre popover', pg.locator('.pop').count() == 1 and t.get_attribute('aria-expanded') == 'true')
    pg.locator('.pop button[data-value="30"]').tap(); pg.wait_for_timeout(300)
    check('período: toque elige 30 días', '30' in (pg.locator('#salesPeriod').inner_text()))
    check('período: foco vuelve al control', pg.evaluate("document.activeElement.id") == 'salesPeriod')

    # 3. selector de período: pulsación larga y arrastre (valor bajo el dedo, confirma al soltar)
    box = pg.locator('#salesPeriod').bounding_box()
    cx, cy = box['x'] + box['width'] / 2, box['y'] + box['height'] / 2
    cdp = ctx.new_cdp_session(pg)
    tp = lambda typ, x, y: cdp.send('Input.dispatchTouchEvent', {'type': typ, 'touchPoints': [{'x': x, 'y': y}] if typ != 'touchEnd' else []})
    tp('touchStart', cx, cy); pg.wait_for_timeout(600)
    check('pulsación larga: abre popover', pg.locator('.pop').count() == 1)
    ob = pg.locator('.pop button[data-value="7"]').bounding_box()
    tx, ty = ob['x'] + ob['width'] / 2, ob['y'] + ob['height'] / 2
    for i in range(1, 6): tp('touchMove', cx + (tx - cx) * i / 5, cy + (ty - cy) * i / 5); pg.wait_for_timeout(30)
    pg.wait_for_timeout(100)
    bub = pg.locator('.pop-value')
    check('pulsación larga: burbuja con valor bajo el dedo', bub.count() == 1 and 'Últimos 7' in bub.inner_text())
    check('pulsación larga: aún no confirmado', '30' in pg.locator('#salesPeriod').inner_text())
    tp('touchEnd', tx, ty); pg.wait_for_timeout(400)
    check('pulsación larga: confirma al soltar', '7' in pg.locator('#salesPeriod').inner_text() and '30' not in pg.locator('#salesPeriod').inner_text() and pg.locator('.pop').count() == 0)

    # 4. hoja "Más": abrir, cerrar y devolver el foco
    pg.click('#mobileNavToggle'); pg.wait_for_timeout(400)
    check('Más: hoja abierta', pg.locator('#modal:not(.hidden) .modal-box').count() >= 1 or pg.locator('#modalBox').is_visible())
    br = pg.evaluate("getComputedStyle(document.querySelector('#modalBox')).borderTopLeftRadius")
    check('Más: esquinas superiores 32px', br == '32px', br)
    pg.keyboard.press('Escape'); pg.wait_for_timeout(300)
    check('Más: Escape cierra', not pg.locator('#modalBox').is_visible())
    check('Más: foco vuelve al botón', pg.evaluate("document.activeElement.id") == 'mobileNavToggle', pg.evaluate("document.activeElement.id||document.activeElement.tagName"))

    # 5. chat: abrir conversación, modo inmersivo
    pg.click('#nav a[data-view="chats"]'); pg.wait_for_timeout(600)
    pg.locator('#contactList > *').first.tap(); pg.wait_for_timeout(900)
    check('chat: abre conversación', pg.locator('#chatForm').count() == 1)
    check('chat: barra global oculta (inmersivo)', not pg.locator('#nav').is_visible())
    pg.fill('#chatText', 'borrador de prueba'); 
    check('chat: borrador detectado', pg.evaluate("UI.hasDrafts()") is True)
    pg.locator('#chatBack').tap(); pg.wait_for_timeout(500)
    check('chat: volver muestra la barra', pg.locator('#nav').is_visible())

    # 6. teclado: Tab muestra foco visible
    pg.goto(URL + '#inicio'); pg.wait_for_timeout(700)
    pg.keyboard.press('Tab'); pg.keyboard.press('Tab')
    ol = pg.evaluate("(()=>{const e=document.activeElement;const s=getComputedStyle(e);return s.outlineStyle+'|'+s.outlineWidth+'|'+s.boxShadow.slice(0,40)})()")
    check('teclado: foco visible', 'none|0px' not in ol.split('|rgba')[0] or 'rgb' in ol, ol)

    # 7. service worker + offline
    pg.wait_for_timeout(1500)
    sw = pg.evaluate("navigator.serviceWorker.getRegistration().then(r=>!!(r&&(r.active||r.waiting)))")
    check('PWA: service worker registrado', sw is True)
    keys = pg.evaluate("caches.keys()")
    check('PWA: caché del armazón', any(k.startswith('dropshipper-shell') for k in keys), str(keys))
    leaked = pg.evaluate("caches.open(%s).then(c=>c.keys()).then(r=>r.map(x=>new URL(x.url).pathname).filter(u=>u.startsWith('/api')||u.startsWith('/media')))" % repr(keys[0]) if keys else "[]")
    check('PWA: sin /api ni /media en caché', leaked == [], str(leaked))
    ctx.set_offline(True); pg.wait_for_timeout(400)
    check('offline: aviso visible', pg.locator('#stripOffline').is_visible())
    pg.reload(); pg.wait_for_timeout(1000)
    check('offline: recarga abre el armazón', pg.locator('#app, .layout, body').first.is_visible() and pg.locator('#nav').count() == 1)
    ctx.set_offline(False); pg.wait_for_timeout(500)
    # 8. profundo: recarga en #pedidos
    pg.goto(URL + '#pedidos'); pg.wait_for_timeout(900)
    check('enlace directo: #pedidos activo', pg.locator('#view-pedidos.active').count() == 1)
    check('sin errores JS', errs == [], str(errs[:3]))
    b.close()
print(f'\n{sum(res)}/{len(res)} correctos'); sys.exit(0 if all(res) else 1)
