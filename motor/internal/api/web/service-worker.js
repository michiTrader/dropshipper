'use strict';

const ASSET_CACHE = 'dropshipper-static-v1';
const ASSETS = new Set(['/offline.html', '/styles.css', '/icon.svg']);

self.addEventListener('install', event => {
  event.waitUntil(caches.open(ASSET_CACHE).then(cache => cache.addAll([...ASSETS])));
});

self.addEventListener('activate', event => {
  event.waitUntil(caches.keys().then(keys => Promise.all(keys
    .filter(key => key.startsWith('dropshipper-static-') && key !== ASSET_CACHE)
    .map(key => caches.delete(key)))));
});

self.addEventListener('fetch', event => {
  const {request} = event;
  const url = new URL(request.url);
  if (request.method !== 'GET' || url.origin !== self.location.origin || url.search) return;
  if (request.mode === 'navigate' && url.pathname === '/') {
    event.respondWith(fetch(request).catch(() => caches.match('/offline.html')));
  } else if (ASSETS.has(url.pathname)) {
    event.respondWith(fetch(request).catch(() => caches.match(url.pathname)));
  }
});
