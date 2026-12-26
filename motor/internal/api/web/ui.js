// Dropshipper Motor · piezas de interfaz compartidas (se carga antes que app.js).
// - Ajuste al visualViewport (teclado móvil) y clase html.kb.
// - Aviso de conexión: qué sigue disponible y qué necesita internet.
// - Aviso de versión nueva sin interrumpir lo que el usuario está haciendo.
// - Popover cercano al control para elecciones rápidas.
'use strict';
(function () {
  const root = document.documentElement;
  const $q = (s, r = document) => r.querySelector(s);

  // ---------- visualViewport: teclado, barras del navegador, rotación ----------
  const vv = window.visualViewport;
  function syncViewport() {
    const h = vv ? vv.height : window.innerHeight;
    const top = vv ? vv.offsetTop : 0;
    root.style.setProperty('--vv-h', Math.round(h) + 'px');
    root.style.setProperty('--vv-top', Math.round(top) + 'px');
    const typing = /^(INPUT|TEXTAREA|SELECT)$/.test(document.activeElement?.tagName || '');
    root.classList.toggle('kb', typing && window.innerHeight - h > 140);
  }
  if (vv) { vv.addEventListener('resize', syncViewport); vv.addEventListener('scroll', syncViewport); }
  window.addEventListener('resize', syncViewport);
  window.addEventListener('orientationchange', () => setTimeout(syncViewport, 250));
  document.addEventListener('focusin', () => setTimeout(syncViewport, 60));
  document.addEventListener('focusout', () => setTimeout(syncViewport, 120));
  syncViewport();

  // ---------- conexión ----------
  function paintOnline() {
    const off = !navigator.onLine;
    root.classList.toggle('offline', off);
    $q('#stripOffline')?.classList.toggle('hidden', !off);
    document.dispatchEvent(new CustomEvent('connectionchange', { detail: { online: !off } }));
  }
  window.addEventListener('online', paintOnline);
  window.addEventListener('offline', paintOnline);
  document.addEventListener('DOMContentLoaded', paintOnline);

  // ---------- borradores: texto escrito que no se debe perder ----------
  function hasDrafts() {
    const fields = document.querySelectorAll('#chatText, #assistantInput, #simText, #modalBox textarea, #modalBox input:not([type=hidden]):not([type=checkbox]):not([type=radio]):not([readonly])');
    return [...fields].some((el) => el.offsetParent !== null && String(el.value || '').trim() !== '' && el.type !== 'search');
  }

  // ---------- actualización de la app ----------
  let waiting = null;
  const strip = () => $q('#stripUpdate');
  function showUpdate(reg) {
    waiting = reg.waiting || waiting;
    if (!waiting) return;
    strip()?.classList.remove('hidden');
  }
  async function applyUpdate() {
    const text = $q('#stripUpdateText');
    if (hasDrafts()) {
      if (text) text.textContent = 'Tienes texto sin enviar. Envíalo o bórralo y vuelve a pulsar Actualizar.';
      return;
    }
    if (!waiting) { location.reload(); return; }
    sessionStorage.setItem('ds_sw_apply', '1');
    waiting.postMessage({ type: 'SKIP_WAITING' });
  }
  let reloading = false;
  if ('serviceWorker' in navigator) {
    navigator.serviceWorker.addEventListener('controllerchange', () => {
      if (reloading || !sessionStorage.getItem('ds_sw_apply')) return;
      reloading = true;
      sessionStorage.removeItem('ds_sw_apply');
      location.reload();
    });
  }
  document.addEventListener('DOMContentLoaded', () => {
    $q('#stripUpdateBtn')?.addEventListener('click', applyUpdate);
  });

  // ---------- popover ----------
  // UI.popover(anchor, [{ label, value, checked, icon, danger }], (value) => …, { title })
  let openPop = null;
  function closePopover(restore = true) {
    if (!openPop) return;
    const { el, back, anchor, onKey } = openPop;
    el.remove(); back.remove();
    document.removeEventListener('keydown', onKey, true);
    anchor.setAttribute('aria-expanded', 'false');
    openPop = null;
    if (restore) anchor.focus();
  }
  function popover(anchor, items, onPick, opts = {}) {
    closePopover(false);
    const back = document.createElement('div');
    back.className = 'pop-backdrop';
    const el = document.createElement('div');
    el.className = 'pop';
    el.setAttribute('role', 'menu');
    if (opts.title) el.setAttribute('aria-label', opts.title);
    items.forEach((it) => {
      const b = document.createElement('button');
      b.type = 'button';
      b.setAttribute('role', 'menuitemradio');
      b.setAttribute('aria-checked', String(!!it.checked));
      if (it.danger) b.classList.add('danger');
      b.textContent = it.label;
      b.dataset.value = it.value;
      b.addEventListener('click', () => { closePopover(); onPick(it.value); });
      el.appendChild(b);
    });
    document.body.append(back, el);
    anchor.setAttribute('aria-expanded', 'true');
    // Posición: debajo del control; si no cabe, encima. Siempre dentro de la pantalla.
    const r = anchor.getBoundingClientRect();
    const w = el.offsetWidth, h = el.offsetHeight;
    const vh = vv ? vv.height : window.innerHeight;
    let left = Math.min(Math.max(12, r.right - w), window.innerWidth - w - 12);
    let top = r.bottom + 8;
    if (top + h > vh - 12) top = Math.max(12, r.top - h - 8);
    el.style.left = left + 'px'; el.style.top = top + 'px';
    const btns = [...el.querySelectorAll('button')];
    const onKey = (e) => {
      if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); closePopover(); return; }
      const i = btns.indexOf(document.activeElement);
      if (e.key === 'ArrowDown') { e.preventDefault(); btns[(i + 1) % btns.length].focus(); }
      if (e.key === 'ArrowUp') { e.preventDefault(); btns[(i - 1 + btns.length) % btns.length].focus(); }
      if (e.key === 'Tab') { e.preventDefault(); btns[(i + (e.shiftKey ? -1 : 1) + btns.length) % btns.length].focus(); }
    };
    document.addEventListener('keydown', onKey, true);
    back.addEventListener('pointerdown', () => closePopover());
    openPop = { el, back, anchor, onKey };
    (btns.find((b) => b.getAttribute('aria-checked') === 'true') || btns[0])?.focus();
    return el;
  }

  // ---------- selector con toque y pulsación larga ----------
  // Toque corto: abre el popover (teclado y ratón igual). Pulsación larga: abre y sigue el dedo;
  // el valor bajo el dedo se muestra en una burbuja y se confirma al soltar.
  // UI.picker(trigger, () => items, (value) => …, { title })
  function picker(trigger, getItems, onPick, opts = {}) {
    const HOLD = 360;
    let timer = null, drag = null, suppress = false, startXY = null;
    const hotOf = (x, y) => {
      const el = document.elementFromPoint(x, y)?.closest?.('.pop button');
      return el && openPop?.el.contains(el) ? el : null;
    };
    const setHot = (b) => {
      if (!drag) return;
      drag.hot?.classList.remove('hot');
      drag.hot = b;
      if (b) { b.classList.add('hot'); drag.bubble.textContent = b.textContent; drag.bubble.hidden = false; }
      else drag.bubble.hidden = true;
    };
    const begin = (e) => {
      const el = popover(trigger, getItems(), onPick, opts);
      const bubble = document.createElement('div');
      bubble.className = 'pop-value'; bubble.hidden = true;
      bubble.setAttribute('aria-hidden', 'true');
      document.body.appendChild(bubble);
      drag = { el, bubble, hot: null, id: e.pointerId };
      try { trigger.setPointerCapture(e.pointerId); } catch (_) {}
      if (navigator.vibrate) navigator.vibrate(8);
    };
    trigger.addEventListener('pointerdown', (e) => {
      if (e.button !== 0 || (e.pointerType === 'mouse' && false)) return;
      startXY = [e.clientX, e.clientY];
      clearTimeout(timer);
      if (e.pointerType === 'mouse') return; // con ratón basta el clic
      timer = setTimeout(() => begin(e), HOLD);
    });
    trigger.addEventListener('pointermove', (e) => {
      if (!drag) {
        if (timer && startXY && Math.hypot(e.clientX - startXY[0], e.clientY - startXY[1]) > 10) { clearTimeout(timer); timer = null; }
        return;
      }
      const b = hotOf(e.clientX, e.clientY);
      if (b !== drag.hot) setHot(b);
      if (b) {
        const r = b.getBoundingClientRect();
        drag.bubble.style.top = Math.max(8, e.clientY - 84) + 'px';
        drag.bubble.style.left = Math.min(Math.max(8, e.clientX - 60), window.innerWidth - 128) + 'px';
      }
      if (b) { drag.bubble.style.top = Math.max(8, e.clientY - 84) + 'px'; }
    });
    const end = (e, cancelled) => {
      clearTimeout(timer); timer = null;
      if (!drag) return;
      const { hot, bubble } = drag;
      drag = null; suppress = true;
      setTimeout(() => { suppress = false; }, 350);
      bubble.remove();
      try { trigger.releasePointerCapture(e.pointerId); } catch (_) {}
      if (hot && !cancelled) { const v = hot.dataset.value; closePopover(false); onPick(v); trigger.focus(); }
      else closePopover(false);
    };
    trigger.addEventListener('pointerup', (e) => end(e, false));
    trigger.addEventListener('pointercancel', (e) => end(e, true));
    trigger.addEventListener('contextmenu', (e) => e.preventDefault());
    trigger.addEventListener('click', (e) => {
      if (suppress) { e.preventDefault(); return; }
      if (openPop && openPop.anchor === trigger) { closePopover(); return; }
      popover(trigger, getItems(), onPick, opts);
    });
    trigger.setAttribute('aria-haspopup', 'menu');
    trigger.setAttribute('aria-expanded', 'false');
  }

  window.UI = { picker, popover, closePopover, hasDrafts, showUpdate, syncViewport };
})();
