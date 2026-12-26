// Dropshipper Motor · conversación, simulador y auditoría de la IA.
'use strict';

// ---------- CHAT (detalle) ----------
const SENDER_LABEL = { cliente: '', ia: 'IA', dueno: 'Tú', sistema: 'Sistema' };

function msgHTML(m, simulator) {
  const side = m.direction === 'in' ? 'in' : 'out';
  const who = SENDER_LABEL[m.sender] || '';
  let body = waFormat(m.body || '');
  let quote = '';
  if (m.quoted_text) {
    const from = { negocio: 'Tienda', cliente: 'Cliente' }[m.quoted_from] || 'Mensaje citado';
    const text = String(m.quoted_text);
    quote = `<div class="quote" style="font-size:12px;opacity:.8;border-left:3px solid currentColor;padding-left:6px;margin-bottom:4px;white-space:pre-wrap">↪ ${esc(from)}: ${esc(text.length > 160 ? text.slice(0, 160) + '…' : text)}</div>`;
  }
  const asset = /^producto:([\w-]+):(\d+)$/.exec(m.media_path || '');
  const assetURL = asset ? `/api/materiales-producto/${encodeURIComponent(asset[1])}/${asset[2]}${S.token ? '?token=' + encodeURIComponent(S.token) : ''}` : '';
  if (m.kind === 'video' && (assetURL || m.media_path)) {
    body = `<video controls preload="none" playsinline style="max-width:100%" src="${esc(assetURL || mediaURL(m.media_path))}"></video>`;
  } else if (assetURL && m.kind === 'image') {
    body = `<img alt="Foto del producto" src="${esc(assetURL)}">`;
  } else if (m.kind === 'image') {
    body = (m.media_path ? `<img src="${mediaURL(m.media_path)}" alt="imagen">` : '<i>Imagen</i>') + (m.body ? '<div>' + waFormat(m.body) + '</div>' : '');
  } else if (m.kind === 'audio') {
    body = m.media_path
      ? `<audio controls preload="none" aria-label="Nota de voz" src="${esc(mediaURL(m.media_path))}"></audio>`
      : '<i>Nota de voz</i>';
    if (m.transcript) body += '<div>' + waFormat(m.transcript) + '</div>';
  } else if (m.kind !== 'text' && !m.body) {
    body = `<i>[${esc(m.kind)}]</i>`;
  }
  const ticks = { enviado: 'enviado a WhatsApp', sent: 'enviado a WhatsApp', delivered: 'entregado', read: 'leído', fallido: 'no se pudo enviar', failed: 'no entregado', simulado: '', sin_whatsapp: 'sin WhatsApp' }[m.status] ?? '';
  const late = m.status === 'tardio' ? 'llegó tarde: la IA no lo respondió' : '';
  const meta = [simulator && m.sender === 'cliente' ? '' : who, fmtTime(m.created_at), side === 'out' ? ticks : late].filter(Boolean).join(' · ');
  return `<div class="msg ${side} ${esc(m.sender)}" data-id="${m.id}" data-time="${Date.parse(m.created_at) || 0}">${quote}${body}<span class="meta">${esc(meta)}</span></div>`;
}

// IDs track arrival/pagination, timestamps track the actual WhatsApp order.
// A recovered message belongs where the customer wrote it, not at the end.
function insertChatMessages(body, messages) {
  for (const m of messages) {
    if (m.kind === 'context_reset' || $(`.msg[data-id="${m.id}"]`, body)) continue;
    const time = Date.parse(m.created_at) || 0;
    const next = [...body.querySelectorAll('.msg[data-id]')].find(el =>
      Number(el.dataset.time) > time || (Number(el.dataset.time) === time && Number(el.dataset.id) > m.id));
    if (next) next.insertAdjacentHTML('beforebegin', msgHTML(m, false));
    else body.insertAdjacentHTML('beforeend', msgHTML(m, false));
  }
}

let chatOpenRequest = 0;
async function showChat(phone) {
  const request = ++chatOpenRequest;
  const pane = $('#chatPane');
  $('.chat-layout').classList.add('has-chat');
  let data;
  try { data = await api('/api/contactos/' + encodeURIComponent(phone)); }
  catch (err) { if (request === chatOpenRequest && S.chatPhone === phone) pane.innerHTML = `<div class="empty">${esc(err.message)}</div>`; return; }
  if (request !== chatOpenRequest || S.chatPhone !== phone) return;
  // A contact event may refresh this same pane while the owner is typing.
  const samePane = $('#chatBody', pane)?.dataset.phone === phone;
  const previousText = samePane ? $('#chatText', pane) : null;
  const draftText = previousText?.value || '';
  const restoreFocus = previousText && document.activeElement === previousText;
  const selection = restoreFocus ? [previousText.selectionStart, previousText.selectionEnd] : null;
  const c = data.contacto;
  const manual = S.status?.modo_manual_nube === true && !c.simulated;
  const open = data.pedidos.find((o) => ['borrador', 'esperando_pago', 'por_aprobar'].includes(o.status)) || data.pedidos[0];
  pane.innerHTML = `
    <div class="chat-head">
      <button class="btn small icon" id="chatBack" type="button" aria-label="Volver a las conversaciones" title="Volver">${ic('back')}</button>
      <div id="chatProductIdentity">${chatProductAvatar(c)}</div>
      <div class="who"><b>${esc(contactName(c))}</b><div class="chat-product-label" id="chatProductName">${esc(c.producto_contexto?.nombre || 'Producto por identificar')}</div><div class="small muted">${c.simulated ? 'Chat de prueba' : '+' + esc(c.phone)} · ${esc(STAGE[c.stage] || c.stage)}${c.archived ? ' · archivada' : ''}</div></div>
      ${open ? `<span class="row gap chat-order">${statusTag(open.status)} <span class="small">#${open.id} ${cop(open.total)}</span></span>` : ''}
    </div>
    <div class="chat-actions" role="toolbar" aria-label="Acciones de la conversación">
      <button class="btn small primary chat-laia" id="chatLaia" type="button" aria-label="Abrir a Laia">${ic('message', 14)} Laia</button>
      <button class="btn small" id="chatAudit" type="button">${ic('brain', 14)} Qué hizo la IA</button>
      <button class="btn small" id="chatArchive" type="button" title="${c.archived ? 'Devolverla a la bandeja: el chat sigue completo' : 'Guardarla fuera de la bandeja sin borrar nada'}">${ic('archive', 14)} ${c.archived ? 'Desarchivar' : 'Archivar'}</button>
      <button class="btn small" id="chatReset" type="button" title="Borra los mensajes y lo que la IA recuerda de este chat">Reiniciar chat</button>
      ${manual ? '' : c.ai_paused
        ? `<button class="btn small ok" id="chatResume" type="button">${ic('bot', 14)} Devolver a la IA</button>`
        : `<button class="btn small" id="chatTake" type="button">${ic('hand', 14)} Tomar el chat</button>`}
    </div>
    ${manual ? '<div class="paused-bar">Modo manual asistido: revisa los borradores antes de enviarlos.</div>' : c.ai_paused ? '<div class="paused-bar">La IA está en pausa en este chat: respondes tú. <button class="btn small" id="chatResume2">Devolver a la IA</button></div>' : ''}
    <div class="chat-body" id="chatBody"></div>
    <button class="btn small hidden" id="chatOlder" type="button">Ver mensajes anteriores</button>
    ${data.contexto_desde ? '<button class="btn small hidden" id="chatPrevious" type="button">Ver historial previo al reinicio</button>' : ''}
    <form class="chat-input" id="chatForm">
      ${(manual || c.ai_paused) ? '<button class="btn" type="button" id="chatAssist">Pedir borrador a Laia</button>' : ''}
      <button class="btn small icon" type="button" id="chatAttach" aria-label="Adjuntar foto o video" title="Adjuntar foto o video">${ic('image', 17)}</button>
      <input id="chatFile" type="file" accept="image/jpeg,image/png,video/mp4" hidden>
      <textarea id="chatText" rows="1" placeholder="${(manual || c.ai_paused) ? 'Escribe tu mensaje' : 'Al escribir aquí pausas la IA en este chat'}"></textarea>
      <button class="btn primary btn-send" type="submit" aria-label="Enviar mensaje">${ic('send', 17)}<span>Enviar</span></button>
    </form>
    <div class="chat-drop-hint" aria-hidden="true">Suelta una foto o video para adjuntarlo</div>`;
  bindChatAttachments(pane, phone, contactName(c));
  $('#chatProductIdentity').dataset.product = JSON.stringify(c.producto_contexto || null);
  $('#chatBack').onclick = () => { S.chatPhone = null; $('.chat-layout').classList.remove('has-chat'); pane.innerHTML = '<div class="empty">Selecciona una conversación</div>'; loadContacts(); };
  const setPaused = async (paused) => {
    try {
      await post(`/api/contactos/${encodeURIComponent(phone)}/pausar`, { paused });
      if (!paused && confirm('¿Quieres que la IA responda ahora el último mensaje del cliente?')) {
        await post(`/api/contactos/${encodeURIComponent(phone)}/responder`);
      }
      toast(paused ? 'Tomaste el chat: la IA no responderá aquí.' : 'La IA vuelve a atender este chat.');
      showChat(phone);
    } catch (err) { toast(err.message, true); }
  };
  const t = $('#chatTake'); if (t) t.onclick = () => setPaused(true);
  ['#chatResume', '#chatResume2'].forEach((id) => { const b = $(id); if (b) b.onclick = () => setPaused(false); });
  $('#chatAudit').onclick = () => showAudit(phone);
  $('#chatLaia').onclick = () => window.panelAssistant?.open();
  const reset = $('#chatReset');
  reset.onclick = () => {
    if (!confirm('¿Reiniciar este chat por completo? Se borran los mensajes, las notas que la IA tiene del cliente y los borradores de pedido. Los pedidos ya confirmados o enviados se conservan.')) return;
    return busy(reset, async () => {
      try {
        await post(`/api/contactos/${encodeURIComponent(phone)}/reiniciar-chat`, {confirmar: true});
        toast('Chat reiniciado. La IA empieza desde cero.');
        if (S.chatPhone === phone) await showChat(phone);
      } catch (err) { toast(err.message, true); }
    });
  };
  const assist = $('#chatAssist');
  if (assist) assist.onclick = () => openChatDraft(phone).catch(err => toast(err.message, true));
  $('#chatArchive').onclick = async () => {
    const archivar = !c.archived;
    try {
      await post(`/api/contactos/${encodeURIComponent(phone)}/archivar`, { archivado: archivar });
      toast(archivar ? 'Conversación archivada: sigue completa en Archivadas.' : 'Conversación devuelta a la bandeja.');
      leaveChat();
      await loadContacts();
    } catch (err) { toast(err.message, true); }
  };
  const ta = $('#chatText');
  ta.value = draftText;
  if (selection) { ta.focus({preventScroll:true}); ta.setSelectionRange(...selection); }
  ta.addEventListener('keydown', (e) => { if (e.key === 'Enter' && !e.shiftKey) { e.preventDefault(); $('#chatForm').requestSubmit(); } });
  $('#chatForm').onsubmit = async (e) => {
    e.preventDefault();
    const text = ta.value.trim();
    if (!text) return;
    ta.value = '';
    try { await post(`/api/contactos/${encodeURIComponent(phone)}/enviar`, { text }); if (!c.ai_paused) showChat(phone); else loadChatMessages(); }
    catch (err) {
      toast(err.message, true);
      const current = $('#chatText');
      if (S.chatPhone === phone && $('#chatBody')?.dataset.phone === phone && current && !current.value) current.value = text;
    }
  };
  const cutoff = data.contexto_desde || 0;
  S.chatLastId = cutoff;
  $('#chatBody').innerHTML = '';
  const body = $('#chatBody'), older = $('#chatOlder'), previous = $('#chatPrevious');
  body.dataset.phone = phone;
  body.dataset.loadingHistory = '1';
  let before = 0;
  let after = cutoff;
  const loadOlder = async () => {
    older.disabled = true;
    try {
      const page = await api(`/api/contactos/${encodeURIComponent(phone)}/mensajes?antes=${before}&after=${after}`);
      if (!body.isConnected || S.chatPhone !== phone) return;
      const height = body.scrollHeight;
      insertChatMessages(body, page);
      if (page.length) {
        before = page[0].id;
        S.chatLastId = Math.max(S.chatLastId, page.at(-1).id);
      }
      body.scrollTop += body.scrollHeight - height;
      older.classList.toggle('hidden', page.length < 100);
      if (previous && after > 0) previous.classList.toggle('hidden', page.length >= 100);
    } finally { older.disabled = false; }
  };
  older.onclick = () => loadOlder().catch(e => toast(e.message,true));
  if (previous) previous.onclick = async () => {
    previous.disabled = true;
    try {
      before = cutoff;
      after = 0;
      await loadOlder();
      previous.remove();
    } catch (err) { toast(err.message, true); previous.disabled = false; }
  };
  try { await loadOlder(); } finally { delete body.dataset.loadingHistory; }
  if (S.chatPhone === phone && body.isConnected) await loadChatMessages();
  post(`/api/contactos/${encodeURIComponent(phone)}/leido`).then(() => loadContacts()).catch(() => {});
}

function bindChatAttachments(pane, phone, name) {
  const pick = $('#chatFile', pane);
  $('#chatAttach', pane).onclick = () => pick.click();
  pick.onchange = () => {
    previewChatAttachment(phone, name, pick.files[0]);
    pick.value = '';
  };
  pane.classList.remove('chat-dropping');
  pane.ondragover = (event) => {
    if (S.chatPhone !== phone || !event.dataTransfer.types.includes('Files')) return;
    event.preventDefault();
    event.dataTransfer.dropEffect = 'copy';
    pane.classList.add('chat-dropping');
  };
  pane.ondragleave = (event) => {
    if (!pane.contains(event.relatedTarget)) pane.classList.remove('chat-dropping');
  };
  pane.ondrop = (event) => {
    pane.classList.remove('chat-dropping');
    if (S.chatPhone !== phone || !event.dataTransfer.types.includes('Files')) return;
    event.preventDefault();
    const files = event.dataTransfer.files;
    if (files.length > 1) return toast('Adjunta un archivo a la vez.', true);
    previewChatAttachment(phone, name, files[0]);
  };
}

function previewChatAttachment(phone, name, file) {
  if (!file || S.chatPhone !== phone) return;
  const video = file.type === 'video/mp4' || /\.mp4$/i.test(file.name);
  const image = ['image/jpeg', 'image/png'].includes(file.type) || /\.(jpe?g|png)$/i.test(file.name);
  if ((!video && !image) || file.size > (video ? 16_000_000 : 5_000_000)) {
    return toast('Elige una foto JPEG o PNG de hasta 5 MB, o un MP4 de hasta 16 MB.', true);
  }
  const src = URL.createObjectURL(file);
  openModal(`<h3>Adjuntar a ${esc(name)}</h3>
    <p class="small muted">${esc(file.name)}. Al enviar, tomas el chat y Sofía queda en pausa.</p>
    ${video ? `<video class="chat-attachment-preview" controls playsinline src="${esc(src)}" data-preview-src="${esc(src)}"></video>` : `<img class="chat-attachment-preview" alt="Vista previa de la foto" src="${esc(src)}" data-preview-src="${esc(src)}">`}
    <div class="actions"><button class="btn" type="button" data-close>Cancelar</button><button class="btn primary" type="button" id="chatAttachmentSend">Enviar archivo</button></div>`);
  const send = $('#chatAttachmentSend');
  send.onclick = () => busy(send, async () => {
    if (S.chatPhone !== phone) { closeModal(); return; }
    const data = new FormData();
    data.append('archivo', file);
    try {
      await api(`/api/contactos/${encodeURIComponent(phone)}/adjuntos`, {method: 'POST', body: data});
      if (send.isConnected) closeModal();
      if (S.chatPhone === phone) await showChat(phone);
    } catch (err) { toast(err.message, true); }
  });
}

async function loadChatMessages() {
  const phone = S.chatPhone;
  const body = $('#chatBody');
  if (!phone || !body || body.dataset.phone !== phone || body.dataset.loadingHistory) return;
  if (body.dataset.loadingMessages) { body.dataset.reloadMessages = '1'; return; }
  body.dataset.loadingMessages = '1';
  try {
  const msgs = await api(`/api/contactos/${encodeURIComponent(phone)}/mensajes?after=${S.chatLastId}`);
  if (phone !== S.chatPhone || !body.isConnected) return;
  const nearBottom = body.scrollHeight - body.scrollTop - body.clientHeight < 120;
  $('.typing', body)?.remove();
  insertChatMessages(body, msgs);
  for (const m of msgs) {
    S.chatLastId = Math.max(S.chatLastId, m.id);
  }
  if (S.typing[phone]) body.insertAdjacentHTML('beforeend', '<div class="typing">La IA está escribiendo…</div>');
  if (nearBottom || msgs.length) body.scrollTop = body.scrollHeight;
  if (msgs.length >= 1000) body.dataset.reloadMessages = '1';
  } finally {
    delete body.dataset.loadingMessages;
    if (body.dataset.reloadMessages && body.isConnected && S.chatPhone === phone) {
      delete body.dataset.reloadMessages;
      setTimeout(() => loadChatMessages().catch(() => {}), 0);
    }
  }
}

async function openChatDraft(phone) {
  const path = `/api/contactos/${encodeURIComponent(phone)}/borrador-laia`;
  const initial = await api(path);
  if (S.chatPhone !== phone) return;
  openModal(`<h3>Manual asistido con Laia</h3>
    <label class="field"><span>¿Qué quieres decirle?</span><textarea id="draftInstruction" rows="2" maxlength="2000" placeholder="Respóndele que también tengo otros productos"></textarea></label>
    <div class="form-actions"><button class="btn" type="button" id="draftGenerate">Preparar borrador</button></div>
    <label class="field"><span>Mensaje para revisar</span><textarea id="draftText" rows="5" maxlength="4000" style="width:100%"></textarea></label>
    <p class="small muted" id="draftStatus" role="status"></p>
    <div class="form-actions"><button class="btn" data-close>Cerrar</button><button class="btn primary" type="button" id="draftSend">Aceptar y enviar</button></div>`, true);
  const instruction = $('#draftInstruction'), field = $('#draftText'), status = $('#draftStatus');
  const generate = $('#draftGenerate'), send = $('#draftSend');
  let draft;
  const display = (result) => {
    draft = result.borrador;
    const review = draft && ['enviando', 'revisar'].includes(draft.estado);
    const editable = draft?.estado === 'borrador';
    field.value = editable ? draft.texto : '';
    send.disabled = !editable || !!result.desactualizado;
    status.textContent = review ? 'Revisa el historial antes de intentar otro envío.'
      : result.desactualizado && editable ? 'Cambió el chat. Prepara otro borrador para revisar el contexto.' : '';
  };
  display(initial);
  generate.onclick = () => busy(generate, async () => {
    try { display(await post(path, { instruccion: instruction.value })); }
    catch (err) { toast(err.message, true); }
  });
  send.onclick = async () => {
    if (!draft || !field.value.trim()) return;
    send.disabled = true;
    try {
      await post(`${path}/enviar`, { id: draft.id, texto: field.value });
      draft = null;
      closeModal();
      if (S.chatPhone === phone) await loadChatMessages();
    } catch (err) { status.textContent = err.message; }
  };
}

async function showAudit(phone) {
  const rows = await api(`/api/contactos/${encodeURIComponent(phone)}/auditoria`);
  openModal(`<h3>Lo que hizo la IA en este chat</h3>
    <p class="small muted">Cada herramienta que usó la IA, con los datos que envió y lo que le respondió el sistema. Sirve para entender por qué decidió algo.</p>
    <div class="audit">${auditRows(rows) || '<div>Sin registros todavía.</div>'}</div>
    <div class="form-actions"><button class="btn" data-close>Cerrar</button></div>`, true);
}

function auditRows(rows) {
  return rows.slice().reverse().map((a) => {
    let detail = a.detail || '';
    if (detail.length > 600) detail = detail.slice(0, 600) + '…';
    return `<div><b>${esc(a.action.replace('herramienta:', 'Herramienta: '))}</b> <span>(${esc(a.actor)}, ${fmtTime(a.created_at)})</span><br>${esc(detail)}</div>`;
  }).join('');
}

// ---------- SIMULADOR ----------
// Frases genéricas: sirven para cualquier producto.
const SIM_IDEAS = [
  'Hola, vi su anuncio y quiero más información',
  '¿Cuánto vale?',
  '¿Cómo funciona exactamente?',
  '¿Tiene alguna contraindicación o efectos secundarios?',
  'Está muy caro',
  '¿Y si no me funciona?',
  '¿Eres un bot?',
  'Quiero hablar con una persona',
  'Me llevo la oferta más grande',
  'Ana María Restrepo, cc 1036123456, cel 3001234567, Medellín Antioquia, barrio Laureles, Cra 76 # 33-20 apto 301',
  'Soy de Leticia, Amazonas, ¿me llega?',
  'Vivo en Vigía del Fuerte, Antioquia',
  'Sí, todo correcto, confirmo',
];

function newSimPhone() {
  S.simPhone = 'sim-' + Math.random().toString(36).slice(2, 7);
  localStorage.setItem('ds_sim', S.simPhone);
  S.simLastId = 0;
}

async function renderSimulador() {
  if (!S.simPhone) newSimPhone();
  $('#simTitle').textContent = 'Cliente de prueba · ' + S.simPhone.slice(4);
  $('#simIdeas').innerHTML = SIM_IDEAS.map((t) => `<span class="chip">${esc(t)}</span>`).join('');
  $$('#simIdeas .chip').forEach((ch) => { ch.onclick = () => { $('#simText').value = ch.textContent; $('#simText').focus(); }; });
  S.simLastId = 0;
  const st = S.status;
  const aviso = st && st.ia && !st.ia.configurada
    ? notice('warn', 'La IA aún no está conectada, así que no responderá. <a href="#conexiones">Conéctala en Conexiones</a>.') : '';
  $('#simBody').innerHTML = aviso + '<div class="empty small">Escribe como si fueras un cliente que llega desde el anuncio. La IA responde igual que en WhatsApp. Tus mensajes aparecen a la derecha.</div>';
  await loadSimMessages();
  await loadSimSide();
}

async function loadSimMessages() {
  const body = $('#simBody');
  if (!S.simPhone || !body) return;
  let msgs = [];
  try { msgs = await api(`/api/contactos/${encodeURIComponent(S.simPhone)}/mensajes?after=${S.simLastId}`); } catch (_) { return; }
  if (msgs.length && S.simLastId === 0) body.innerHTML = '';
  $('.typing', body)?.remove();
  for (const m of msgs) {
    // Dos cargas simultáneas (evento en vivo + envío) pueden traer los mismos mensajes: se pinta cada uno una sola vez.
    if (!$(`.msg[data-id="${m.id}"]`, body)) body.insertAdjacentHTML('beforeend', msgHTML(m, true));
    S.simLastId = Math.max(S.simLastId, m.id);
  }
  if (S.typing[S.simPhone]) body.insertAdjacentHTML('beforeend', '<div class="typing">escribiendo…</div>');
  $('#simStatus').textContent = S.typing[S.simPhone] ? 'escribiendo…' : 'en línea';
  body.scrollTop = body.scrollHeight;
}

async function loadSimSide() {
  if (!S.simPhone) return;
  try {
    const [data, audit] = await Promise.all([
      api('/api/contactos/' + encodeURIComponent(S.simPhone)),
      api(`/api/contactos/${encodeURIComponent(S.simPhone)}/auditoria`),
    ]);
    const o = data.pedidos[0];
    $('#simOrder').innerHTML = o ? `<div class="row gap wrap">${statusTag(o.status)} ${payTag(o.payment_policy)} ${riskTag(o.risk)}</div>${orderKV(o)}${o.total ? moneyBox(o) : ''}
      <div class="actions">${o.status === 'por_aprobar' ? `<button class="btn ok small" id="simApprove">${ic('check', 14)} Aprobar (como dueño)</button>` : ''}
      ${o.status === 'esperando_pago' ? `<button class="btn ok small" id="simPaid">${ic('dollar', 14)} Marcar pago recibido</button>` : ''}</div>` : '<span class="muted">Aún no hay pedido.</span>';
    const ap = $('#simApprove'); if (ap) ap.onclick = async () => { try { await post(`/api/pedidos/${o.id}/aprobar`); toast('Pedido aprobado.'); } catch (e) { toast(e.message, true); } };
    const pd = $('#simPaid'); if (pd) pd.onclick = async () => { try { await post(`/api/pedidos/${o.id}/pago-confirmado`); toast('Pago confirmado.'); } catch (e) { toast(e.message, true); } };
    $('#simAudit').innerHTML = auditRows(audit.filter((a) => a.action !== 'tokens')) || '<div>La IA aún no ha usado herramientas.</div>';
  } catch (_) {
    $('#simOrder').innerHTML = '<span class="muted">Aún no hay pedido.</span>';
    $('#simAudit').innerHTML = '';
  }
}

async function simSend(text, kind = 'text') {
  try {
    await post('/api/simulador/mensaje', { phone: S.simPhone, name: '', text, kind });
    await loadSimMessages();
  } catch (err) { toast(err.message, true); }
}

$('#simForm').addEventListener('submit', (e) => {
  e.preventDefault();
  const t = $('#simText').value.trim();
  if (!t) return;
  $('#simText').value = '';
  simSend(t);
});
$('#simPhoto').addEventListener('click', () => simSend('[foto del comprobante de pago]', 'image'));
$('#simNew').addEventListener('click', () => { newSimPhone(); renderSimulador(); });
$('#simReset').addEventListener('click', async () => {
  if (!confirm('¿Borrar este chat de prueba y su pedido?')) return;
  try { await del('/api/simulador/' + encodeURIComponent(S.simPhone)); } catch (_) { /* puede no existir */ }
  newSimPhone();
  renderSimulador();
});

Object.assign(window, { showChat, loadChatMessages, renderSimulador, loadSimMessages, loadSimSide });
