// Dropshipper Motor · service worker.
// - Guarda SOLO el armazón público de la app (HTML, CSS, JS, fuentes, iconos).
// - Nunca guarda /api/, /media/, /webhook/ ni respuestas con datos privados.
// - No se activa solo: la versión nueva espera a que la persona pulse "Actualizar"
//   (así no se interrumpe una tarea ni se pierden borradores).
'use strict';

const VERSION = 'v6';
const SHELL_CACHE = 'dropshipper-shell-' + VERSION;
const SHELL = [
  '/', '/offline.html', '/manifest.webmanifest',
  '/styles.css', '/theme.js', '/ui.js', '/app.js', '/views.js', '/productos.js', '/cazador.js',
  '/conexiones.js', '/envios.js', '/ajustes.js', '/assistant.js', '/boot.js',
  '/icon.svg', '/icon-192.png', '/icon-512.png', '/icon-maskable-512.png', '/apple-touch-icon.png',
  '/fonts/barlow-latin-400-normal.woff2', '/fonts/barlow-latin-500-normal.woff2',
  '/fonts/barlow-latin-600-normal.woff2', '/fonts/barlow-latin-700-normal.woff2',
  '/fonts/jetbrains-mono-latin-400-normal.woff2', '/fonts/jetbrains-mono-latin-500-normal.woff2',
  '/fonts/jetbrains-mono-latin-700-normal.woff2',
];
const SHELL_SET = new Set(SHELL);
const PRIVATE = ['/api/', '/media/', '/webhook/'];

self.addEventListener('install', (event) => {
  // cache: 'reload' evita copiar una versión vieja guardada por el navegador.
  event.waitUntil(caches.open(SHELL_CACHE).then((cache) =>
    Promise.all(SHELL.map((path) => cache.add(new Request(path, { cache: 'reload' }))))));
});

self.addEventListener('activate', (event) => {
  event.waitUntil((async () => {
    const keys = await caches.keys();
    await Promise.all(keys.filter((k) => k.startsWith('dropshipper-shell-') && k !== SHELL_CACHE).map((k) => caches.delete(k)));
    await self.clients.claim();
  })());
});

self.addEventListener('message', (event) => {
  if (event.data && event.data.type === 'SKIP_WAITING') self.skipWaiting();
});

const isPrivate = (url) => PRIVATE.some((p) => url.pathname.startsWith(p));

self.addEventListener('fetch', (event) => {
  const { request } = event;
  if (request.method !== 'GET') return;
  const url = new URL(request.url);
  if (url.origin !== self.location.origin || isPrivate(url)) return; // red directa, sin copia

  // Navegación: la red manda; sin red, el armazón guardado (la app es de una sola página).
  if (request.mode === 'navigate') {
    event.respondWith((async () => {
      try {
        return await fetch(request);
      } catch (_) {
        const cache = await caches.open(SHELL_CACHE);
        // '/' se guarda directo (/index.html es una redirección y el navegador no la sirve en navegación).
        if (url.pathname === '/' || url.pathname === '/index.html') {
          return (await cache.match('/')) || (await cache.match('/offline.html'));
        }
        return (await cache.match('/offline.html')) || Response.error();
      }
    })());
    return;
  }

  // Armazón: copia guardada al instante y se refresca en segundo plano.
  if (SHELL_SET.has(url.pathname)) {
    event.respondWith((async () => {
      const cache = await caches.open(SHELL_CACHE);
      const hit = await cache.match(url.pathname);
      const net = fetch(request).then((res) => {
        if (res.ok && !res.headers.get('set-cookie')) cache.put(url.pathname, res.clone());
        return res;
      }).catch(() => null);
      return hit || (await net) || Response.error();
    })());
  }
});
