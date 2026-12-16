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
    waiting.postMessage({ type: 'SKIP_WAITING' });
  }
  let reloading = false;
  if ('serviceWorker' in navigator) {
    navigator.serviceWorker.addEventListener('controllerchange', () => {
      if (reloading || !sessionStorage.getItem('ds_sw_apply')) return;
      reloading = true;
      location.reload();
    });
  }
  document.addEventListener('DOMContentLoaded', () => {
    $q('#stripUpdateBtn')?.addEventListener('click', () => { sessionStorage.setItem('ds_sw_apply', '1'); applyUpdate(); });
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
  }

  window.UI = { popover, closePopover, hasDrafts, showUpdate, syncViewport };
})();
