// Dropshipper Motor · arranque (se carga al final, cuando ya existen todas las vistas).
'use strict';

// Selector de tema: Claro -> Oscuro -> Automático (ver theme.js).
function paintThemeButton() {
  const m = window.Theme.mode();
  const icon = { light: 'sun', dark: 'moon', auto: 'monitor' }[m];
  const label = { light: 'Tema: Claro', dark: 'Tema: Oscuro', auto: 'Tema: Automático' }[m];
  $('#themeIcon').innerHTML = ic(icon, 15);
  $('#themeLabel').textContent = label;
}
$('#themeToggle').addEventListener('click', () => window.Theme.cycle());
document.addEventListener('themechange', paintThemeButton);

hydrateIcons();
paintThemeButton();
// Service worker: la versión nueva queda en espera y se ofrece con "Actualizar" (ver ui.js).
if ('serviceWorker' in navigator && window.isSecureContext) {
  navigator.serviceWorker.register('/service-worker.js', { updateViaCache: 'none' }).then((reg) => {
    if (reg.waiting && navigator.serviceWorker.controller) window.UI.showUpdate(reg);
    reg.addEventListener('updatefound', () => {
      const nw = reg.installing;
      if (!nw) return;
      nw.addEventListener('statechange', () => {
        if (nw.state === 'installed' && navigator.serviceWorker.controller) window.UI.showUpdate(reg);
      });
    });
    // Buscar versión nueva al volver a la app y cada hora.
    const check = () => reg.update().catch(() => {});
    document.addEventListener('visibilitychange', () => { if (!document.hidden) check(); });
    setInterval(check, 3600 * 1000);
  }).catch(() => {});
}
let starting = false;
async function startMotor() {
  if (starting) return;
  starting = true;
  const retry = $('#startupRetry');
  if (retry) retry.disabled = true;
  try { await boot(); }
  catch (err) {
    if (!$('#login').classList.contains('hidden')) return;
    if ($('#app').classList.contains('hidden')) $('#startupError')?.classList.remove('hidden');
    else toast(err.message, true);
  } finally {
    starting = false;
    if (retry) retry.disabled = false;
  }
}
window.addEventListener('DOMContentLoaded', () => {
  $('#startupRetry')?.addEventListener('click', startMotor);
  window.addEventListener('online', () => {
    if (!$('#startupError')?.classList.contains('hidden')) startMotor();
  });
  startMotor();
});

// Avisos del Motor: tonos originales, consentimiento por navegador/negocio.
// Los eventos son señales; sus datos se comprueban contra las APIs autenticadas.
window.MotorSounds = (() => {
  const labels = { approval: 'Nuevo pedido por aprobar', chat: 'Nueva conversación', message: 'Nuevo mensaje de cliente' };
  const tones = { approval: [[523, 0, .11], [659, .12, .11], [784, .24, .22]], chat: [[392, 0, .13], [587, .15, .18]], message: [[659, 0, .13]] };
  const defaults = { enabled: false, approval: true, chat: true, message: true, volume: 45 };
  const started = Date.now();
  const fresh = d => Number.isFinite(Date.parse(d)) && Date.parse(d) >= started - 2000 && Date.parse(d) <= Date.now() + 60000;
  let context, lastSound = 0, lastKind, approvalTimer, approvalRunning = false;
  const memory = new Map(); // También funciona cuando el almacenamiento está deshabilitado.
  const inFlight = new Set();
  function scope() {
    const state = S.status || {};
    return 'ds-motor-sounds-v1:' + encodeURIComponent(location.pathname + ':' + (state.negocio_id || state.business_id || state.tienda || 'motor-local'));
  }
  function read(key, fallback) {
    try { return JSON.parse(localStorage.getItem(key)) ?? fallback; } catch (_) { return fallback; }
  }
  function write(key, val) {
    try { localStorage.setItem(key, JSON.stringify(val)); } catch (_) { /* solo memoria */ }
    memory.set(key, val);
  }
  function prefs() {
    const key = scope();
    const p = { ...defaults, ...read(key, memory.get(key) || {}) };
    return { ...p, volume: Math.max(0, Math.min(100, Number(p.volume) || 0)) };
  }
  const foreground = () => !document.hidden && document.hasFocus() && !$('#app').classList.contains('hidden');
  function unlock() {
    try {
      const Audio = window.AudioContext || window.webkitAudioContext;
      if (!Audio) return Promise.resolve(false);
      if (!context || context.state === 'closed') context = new Audio();
      return Promise.resolve(context.resume()).then(() => context.state === 'running', () => false);
    } catch (_) { return Promise.resolve(false); }
  }
  function play(kind, volume) {
    if (!context || context.state !== 'running' || volume <= 0 || !tones[kind]) return false;
    // Short sine tones with envelope: no copied sample, no system volume changes.
    try {
      const start = context.currentTime + .015;
      for (const [frequency, offset, duration] of tones[kind]) {
        const o = context.createOscillator(), g = context.createGain(), t = start + offset;
        o.type = 'sine'; o.frequency.setValueAtTime(frequency, t);
        g.gain.setValueAtTime(0, t);
        g.gain.linearRampToValueAtTime(.11 * volume / 100, t + .015);
        g.gain.exponentialRampToValueAtTime(.0001, t + duration);
        o.connect(g); g.connect(context.destination);
        o.onended = () => { o.disconnect(); g.disconnect(); };
        o.start(t); o.stop(t + duration + .02);
      }
      return true;
    } catch (_) { return false; }
  }
  function markOnce(kind, id) {
    const key = scope() + ':seen', now = Date.now(), token = kind + ':' + id;
    const old = read(key, memory.get(key) || []);
    const entries = Array.isArray(old) ? old.filter(v => Array.isArray(v) && typeof v[0] === 'string' && v[1] > now - 86400000) : [];
    if (entries.some(v => v[0] === token)) return false;
    entries.push([token, now]); write(key, entries.slice(-256));
    return true;
  }
  function announce(kind) {
    // The existing toast stays visible and a separate live region announces it.
    // No customer identifiers are displayed or stored by this feature.
    let region = $('#motorSoundStatus');
    if (!region) {
      region = document.createElement('div'); region.id = 'motorSoundStatus'; region.className = 'sr-only';
      region.setAttribute('role', 'status'); region.setAttribute('aria-live', 'polite'); region.setAttribute('aria-atomic', 'true');
      document.body.append(region);
    }
    region.textContent = '';
    requestAnimationFrame(() => { region.textContent = labels[kind]; });
    toast(labels[kind]);
  }
  async function notify(kind, id, eventScope) {
    if (!foreground() || scope() !== eventScope) return;
    const emit = () => {
      if (!foreground() || scope() !== eventScope || !markOnce(kind === 'chat' ? 'message' : kind, id)) return;
      announce(kind);
      const p = prefs(), now = Date.now();
      if (p.enabled && p[kind] && (now - lastSound >= 650 || (kind === 'approval' && lastKind !== 'approval')) && play(kind, p.volume)) { lastSound = now; lastKind = kind; }
    };
    // A same-origin Web Lock makes the storage claim atomic across tabs when supported.
    if (navigator.locks?.request) {
      try { await navigator.locks.request(scope() + ':notify', emit); return; } catch (_) { /* fall back to foreground guard */ }
    }
    emit();
  }
  const validId = val => Number.isSafeInteger(val) && val > 0 && val < Number.MAX_SAFE_INTEGER;
  function messageKind(rows, id) {
    if (!Array.isArray(rows)) return null;
    const msg = rows.find(m => m.id === id);
    if (!msg || !fresh(msg.created_at) || msg.direction !== 'in' || msg.sender !== 'cliente' || msg.status === 'tardio' || msg.status === 'historial') return null;
    // The latest 100 bubbles ending at this event are sufficient to tell whether
    // ANY earlier bubble existed, without downloading the whole conversation.
    return rows.some(m => m.id < id) ? 'message' : 'chat';
  }
  async function checkMessage(ev) {
    if (!validId(ev.id) || typeof ev.phone !== 'string' || !ev.phone || ev.phone.startsWith('sim-')) return;
    const eventScope = scope(), key = eventScope + ':' + ev.id;
    if (inFlight.has(key)) return;
    inFlight.add(key);
    try {
      const rows = await api('/api/contactos/' + encodeURIComponent(ev.phone) + '/mensajes?antes=' + (ev.id + 1));
      const kind = messageKind(rows, ev.id);
      if (kind) await notify(kind, ev.id, eventScope);
    } catch (_) { /* live badges remain available */ } finally { inFlight.delete(key); }
  }
  async function checkApprovals() {
    if (approvalRunning || !foreground()) return;
    approvalRunning = true;
    const eventScope = scope();
    try {
      // The approval transition also produces an authenticated alert. Merely
      // editing an order, receiving its proof or refreshing its status is not a sale.
      const [alerts, orders] = await Promise.all([api('/api/alertas'), api('/api/pedidos?estado=por_aprobar')]);
      const pending = new Set(orders.filter(o => o.status === 'por_aprobar').map(o => o.id));
      for (const a of alerts.filter(a => a.kind === 'aprobacion' && !a.resolved && validId(a.id) && pending.has(a.order_id) && !String(a.phone || '').startsWith('sim-') && fresh(a.created_at)).reverse()) {
        await notify('approval', a.id, eventScope);
      }
    } catch (_) { /* existing approval indicators still work */ } finally { approvalRunning = false; }
  }
  function handle(ev) {
    if (!ev || !foreground()) return;
    if (ev.type === 'mensaje') void checkMessage(ev);
    if (ev.type === 'alerta' || ev.type === 'pedido') {
      clearTimeout(approvalTimer); approvalTimer = setTimeout(() => { void checkApprovals(); }, 300);
    }
  }
  // Autoplay restrictions depend on the browser; a trusted interaction can
  // unlock audio for enabled preferences without unexpectedly playing a tone.
  const onGesture = ev => { if (ev.isTrusted && foreground() && prefs().enabled && (!context || context.state !== 'running')) void unlock(); };
  document.addEventListener('pointerdown', onGesture, true);
  document.addEventListener('keydown', onGesture, true);
  function openSettings() {
    const settingsScope = scope();
    const p = prefs();
    const checked = v => v ? ' checked' : '';
    openModal(`<h3>Sonidos de notificaciones</h3>
      <p class="muted">Preferencias de ${esc(S.status?.tienda || 'este negocio')} en este navegador. Los avisos visuales siguen disponibles aunque el sonido esté desactivado.</p>
      <form id="motorSoundForm">
        <label class="field"><span><input type="checkbox" name="enabled"${checked(p.enabled)}> Activar sonidos</span></label>
        ${Object.keys(labels).map(k => `<label class="field"><span><input type="checkbox" name="${k}"${checked(p[k])}> ${labels[k]}</span></label>`).join('')}
        <label class="field"><span>Volumen <output id="motorSoundVolume">${p.volume}%</output></span><input aria-label="Volumen" name="volume" type="range" min="0" max="100" step="5" value="${p.volume}"></label>
        <label class="field"><span>Escuchar tono</span><select name="sample">${Object.entries(labels).map(([k,v]) => `<option value="${k}">${v}</option>`).join('')}</select></label>
        <p class="muted" role="status" id="motorSoundHint">Los sonidos requieren la app abierta y activa; algunos navegadores exigen una interacción cada vez que se abre.</p>
        <div class="actions"><button class="btn" type="button" id="motorSoundTest">Probar sonido</button><button class="btn primary" type="submit">Guardar</button></div>
      </form>`);
    const form = $('#motorSoundForm'), hint = $('#motorSoundHint');
    const el = name => form.elements.namedItem(name);
    const volume = () => Number(el('volume').value);
    el('volume').addEventListener('input', () => { $('#motorSoundVolume').textContent = volume() + '%'; });
    $('#motorSoundTest').addEventListener('click', async () => {
      const ok = await unlock();
      if (form.isConnected) hint.textContent = ok && play(el('sample').value, volume()) ? 'Tono reproducido.' : 'No se pudo reproducir. Verifica el volumen o los permisos del navegador.';
    });
    form.addEventListener('submit', async ev => {
      ev.preventDefault();
      if (scope() !== settingsScope || !foreground()) { closeModal(); return; }
      const next = { enabled: el('enabled').checked, approval: el('approval').checked, chat: el('chat').checked, message: el('message').checked, volume: volume() };
      write(settingsScope, next);
      const ok = !next.enabled || await unlock();
      if (!form.isConnected) return;
      if (!ok) { hint.textContent = 'Guardado; el navegador bloquea el audio. Prueba el sonido tras tocar el panel.'; return; }
      closeModal(); toast('Preferencias de sonido guardadas.');
    });
  }
  return { handle, openSettings };
})();
