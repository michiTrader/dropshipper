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
window.addEventListener('DOMContentLoaded', () => {
  boot().catch((err) => { if (!$('#login').classList.contains('hidden')) return; toast(err.message, true); });
});
