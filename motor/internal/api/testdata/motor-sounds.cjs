// node motor/internal/api/testdata/motor-sounds.cjs
const assert = require('node:assert/strict');
const { readFileSync } = require('node:fs');
const vm = require('node:vm');
const path = require('node:path');
const source = readFileSync(path.join(__dirname, '../web/boot.js'), 'utf8');
const code = source.slice(source.indexOf('window.MotorSounds ='));
const toasts = [], storage = new Map(), requests = [], events = {}, signals = {};
let messageRows = [], alerts = [], orders = [], played = 0;
const document = {
  hidden: false, hasFocus: () => true,
  createElement: () => ({ setAttribute() {} }), body: { append: n => { signals[n.id] = n; } },
  addEventListener: (name, cb) => { events[name] = cb; },
};
const audioOsc = () => ({ frequency: { setValueAtTime() {} }, connect() {}, disconnect() {}, start() { played++; }, stop() {} });
class AudioContext {
  constructor() { this.state = 'running'; this.currentTime = 0; }
  resume() { return Promise.resolve(); }
  createOscillator() { return audioOsc(); }
  createGain() { return { gain: { setValueAtTime() {}, linearRampToValueAtTime() {}, exponentialRampToValueAtTime() {} }, connect() {}, disconnect() {} }; }
}
const env = {
  window: { AudioContext }, document, S: { status: { tienda: 'Vantora' } }, location: { pathname: '/' },
  navigator: { locks: { request: async (k, cb) => cb() } }, localStorage: { getItem: k => storage.get(k) || null, setItem: (k,v) => storage.set(k,v) },
  $: id => id === '#app' ? { classList: { contains: () => false } } : signals[id.slice(1)],
  requestAnimationFrame: cb => cb(), toast: value => toasts.push(value),
  setTimeout, clearTimeout,
  api: async url => { requests.push(url); return url === '/api/alertas' ? alerts : url.includes('pedidos?') ? orders : messageRows; },
};
vm.runInNewContext(code, env);
const sounds = env.window.MotorSounds;
const tick = async (ms = 10) => new Promise(resolve => setTimeout(resolve, ms));
const message = (id, extra = {}) => ({ id, direction: 'in', sender: 'cliente', created_at: new Date().toISOString(), ...extra });
const event = (id, phone = 'test-customer') => ({ type: 'mensaje', id, phone });
(async () => {
  // New chat: visual default, no audible playback; repeated SSE ID ignored.
  messageRows = [message(1)]; sounds.handle(event(1)); await tick();
  assert.deepEqual(toasts, ['Nueva conversación']); assert.equal(played, 0);
  assert.equal(signals.motorSoundStatus.textContent, 'Nueva conversación');
  sounds.handle(event(1)); await tick(); assert.equal(toasts.length, 1);
  // Outbound, recovered history, simulator never notify.
  messageRows = [message(2, { direction: 'out', sender: 'ia' })]; sounds.handle(event(2)); await tick();
  messageRows = [message(3, { status: 'tardio' })]; sounds.handle(event(3)); await tick();
  messageRows = [message(4, {created_at: new Date(Date.now() - 86400000).toISOString()})]; sounds.handle(event(4)); await tick();
  messageRows = [message(6, {created_at: new Date(Date.now() + 86400000).toISOString()})]; sounds.handle(event(6)); await tick();
  const before = requests.length; sounds.handle(event(4, 'sim-123')); await tick();
  assert.equal(requests.length, before); assert.equal(toasts.length, 1);
  // Audio is enabled only for this business/device, on a trusted gesture.
  const prefKey = [...storage.keys()].find(k => k.endsWith(':seen')).slice(0, -5);
  storage.set(prefKey, JSON.stringify({ enabled: true, volume: 50 }));
  events.pointerdown({ isTrusted: true }); await tick();
  messageRows = [message(1), message(5)]; sounds.handle(event(5)); await tick();
  assert.equal(toasts.at(-1), 'Nuevo mensaje de cliente'); assert.equal(played, 1);
  // Approval is a fresh unresolved alert attached to an order still pending.
  orders = [{ id: 11, status: 'por_aprobar' }, { id: 12, status: 'aprobado' }];
  alerts = [
    { id: 21, kind: 'aprobacion', phone: 'test-customer', order_id: 11, created_at: new Date().toISOString() },
    { id: 22, kind: 'aprobacion', phone: 'test-customer', order_id: 12, created_at: new Date().toISOString() },
    { id: 23, kind: 'aprobacion', phone: 'test-customer', order_id: 11, created_at: new Date(Date.now() - 86400000).toISOString() },
  ];
  sounds.handle({ type: 'alerta' }); await tick(350);
  assert.equal(toasts.at(-1), 'Nuevo pedido por aprobar'); assert.equal(played, 4);
  const count = toasts.length; sounds.handle({ type: 'pedido' }); await tick(350);
  assert.equal(toasts.length, count);
  // Different business does not inherit prior consent or dedup history.
  env.S.status = { tienda: 'Otro negocio' }; messageRows = [message(1)];
  sounds.handle(event(1)); await tick(); assert.equal(toasts.at(-1), 'Nueva conversación'); assert.equal(played, 4);
  document.hidden = true; sounds.handle(event(9)); await tick(); assert.equal(toasts.length, count + 1);
  // Persisted de-dup does not retain customer IDs or message bodies.
  assert.ok(![...storage.values()].join(' ').includes('test-customer'));
  console.log('Motor sounds: opt-in, isolation, foreground, classification, accessible visual fallback and dedup OK');
})().catch(e => { console.error(e); process.exitCode = 1; });
