'use strict';

(() => {
  const toggle = $('#assistantToggle');
  const panel = $('#panelAssistant');
  const input = $('#assistantInput');
  const history = $('#assistantHistory');
  const status = $('#assistantStatus');
  const form = $('#assistantForm');
  const send = $('#assistantSend');
  const mic = $('#assistantMic');
  const mobile = window.matchMedia('(max-width: 900px), (max-height: 540px) and (pointer: coarse)');
  const viewport = window.visualViewport;
  const messages = [];
  let selected = null;
  let orderContext = null;
  let recognition = null;

  function context() {
    const { view, arg } = route();
    const vista = $('#nav a[data-view="' + view + '"] span')?.textContent || 'DropShipper';
    if (view === 'productos' && arg && PS.p && encodeURIComponent(PS.sku) === arg) {
      const p = PS.p;
      return { vista, pestana: PS.tab, producto: {
        nombre: p.nombre?.slice(0, 150), categoria: p.categoria?.slice(0, 150),
        descripcion: p.descripcion_corta?.slice(0, 500), activo: p.activo,
        costo_cop: p.costo_proveedor, costo_confirmado: p.costo_confirmado,
        flete_cop: p.flete_estimado, flete_confirmado: p.flete_confirmado,
        ofertas: (p.ofertas || []).slice(0, 10).map(({ unidades, precio }) => ({ unidades, precio })),
      } };
    }
    if (view === 'pedidos') return { vista, pedido: orderContext || undefined };
    if (view === 'conexiones') {
      const { dropi, whatsapp_web, ia } = CN.cfg || {};
      return { vista, conexiones: {
        dropi_configurado: dropi?.configurado,
        dropi_enlazado: dropi?.mcp_conectado,
        whatsapp_web: whatsapp_web?.estado,
        ia_lista: ia?.proveedores?.some((provider) => provider.activo && provider.lista),
      } };
    }
    if (view !== 'cazador') return { vista };
    const saved = CZ.list.filter((product) => product.estado !== 'descartado');
    const library = {
      total_guardados: saved.length,
      guardados: productListEvidence(saved, 'guardado'),
      total_descartados: CZ.list.length - saved.length,
    };
    const producto = selected ? productEvidence(selected.product, selected.source, true) : undefined;
    if (CZ.library) return {
      vista, pestana: 'Guardados', producto, ...library,
      descartados: productListEvidence(CZ.list.filter((product) => product.estado === 'descartado'), 'guardado'),
    };
    const result = CZ.search.result;
    return {
      vista, pestana: 'Catálogo', producto, ...library, busqueda: result?.query || '', ranking: !!result?.suggest,
      total_resultados: result?.productos?.length || 0,
      resultados: productListEvidence(result?.productos || [], 'catalogo'),
    };
  }

  function productListEvidence(products, source) {
    const evidence = [];
    const encoder = new TextEncoder();
    let bytes = 0;
    for (const product of products.slice(0, 30)) {
      const entry = productEvidence(product, source);
      bytes += encoder.encode(JSON.stringify(entry)).length + 1;
      if (bytes > 6500) break;
      evidence.push(entry);
    }
    return evidence;
  }

  function productEvidence(product, source, detailed = false) {
    const r = product.investigacion || {};
    const v = product.veredicto;
    const fromCatalog = source === 'catalogo';
    const scopePending = product.por_confirmar ?? r.por_confirmar;
    const amountsAvailable = !fromCatalog || !scopePending;
    const price = amountsAvailable && product.precio_venta > 0 ? product.precio_venta : undefined;
    const cost = amountsAvailable && product.costo > 0 ? product.costo : undefined;
    const freight = amountsAvailable && product.flete > 0 ? product.flete : undefined;
    const inputsKnown = price != null && cost != null && freight != null;
    const rankedEstimate = fromCatalog && inputsKnown && r.cpa_simulado != null && r.ganancia_estimada != null;
    return {
      nombre: product.nombre?.slice(0, 150), fuente: source, id_guardado: product.id || undefined,
      estado: product.estado, puesto: fromCatalog ? product.puesto : undefined,
      puntaje_del_catalogo: fromCatalog ? r.puntaje : undefined,
      ventas_7d: product.ventas_7d >= 0 ? product.ventas_7d : undefined,
      ventas_30d: r.ventas_30d, stock: product.stock >= 0 ? product.stock : undefined,
      origen_pendiente: scopePending,
      costo_proveedor_cop: cost, flete_cop: freight,
      precio_sugerido_catalogo_cop: fromCatalog ? price : undefined,
      precio_guardado_cop: source === 'guardado' ? price : undefined,
      precio_en_editor_cop: source === 'editor' ? price : undefined,
      vistas_anuncio: r.vistas_anuncio, anuncio_activo_desde: r.anuncio_activo_desde,
      anuncios_activos: product.anuncios_activos ?? undefined,
      vendedores: product.anunciantes >= 0 ? product.anunciantes : undefined,
      tiene_landing: product.tiene_landing,
      subtotal_si_se_entrega_antes_de_pauta_cop: inputsKnown
        ? v?.ganancia_si_entrega ?? price - cost - freight : undefined,
      cpa_objetivo_cop: v?.estimacion_economica ? v.cpa_objetivo : fromCatalog && inputsKnown ? r.cpa_referencia : undefined,
      cpa_equilibrio_cop: v?.estimacion_economica ? v.cpa_equilibrio : undefined,
      estimacion_economica: v?.estimacion_economica,
      estimacion_del_ranking: rankedEstimate ? {
        cpa_simulado_cop: r.cpa_simulado,
        ajuste_por_devoluciones_cop: r.ganancia_estimada + r.cpa_simulado - (price - cost - freight),
        ganancia_esperada_cop: r.ganancia_estimada,
      } : undefined,
      veredicto: v ? {
        nivel: v.nivel, titulo: v.titulo,
        revision: detailed ? v.revision?.filter((check) => check.estado !== 'ok').slice(0, 8) : undefined,
      } : undefined,
      veredicto_del_editor_disponible: source === 'editor' ? Boolean(v) : undefined,
    };
  }

  function refresh() {
    const locked = $('#app').classList.contains('hidden');
    toggle.classList.toggle('hidden', locked);
    if (locked && !panel.classList.contains('hidden')) close();
    const view = route().view;
    if (view !== 'cazador') selected = null;
    if (view !== 'pedidos') orderContext = null;
    const current = context();
    $('#assistantContext').textContent = current.producto?.nombre
      ? 'Producto: ' + current.producto.nombre : current.pedido ? 'Pedido #' + current.pedido.id : current.vista;
  }

  function open(suggestion) {
    refresh();
    if (toggle.classList.contains('hidden')) return;
    panel.classList.remove('hidden');
    toggle.classList.add('assistant-open');
    toggle.setAttribute('aria-expanded', 'true');
    if (suggestion && !input.value.trim()) input.value = suggestion;
    syncViewport();
    (mobile.matches ? $('#assistantClose') : input).focus({ preventScroll: true });
  }

  function close() {
    cancelDictation();
    panel.classList.add('hidden');
    toggle.classList.remove('assistant-open');
    toggle.setAttribute('aria-expanded', 'false');
    toggle.focus({ preventScroll: true });
  }

  function syncViewport() {
    if (!viewport || panel.classList.contains('hidden')) return;
    panel.style.setProperty('--assistant-viewport-height', viewport.height + 'px');
    panel.style.setProperty('--assistant-viewport-top', viewport.offsetTop + 'px');
  }

  viewport?.addEventListener('resize', syncViewport);
  viewport?.addEventListener('scroll', syncViewport);

  function append(role, content, html = "") {
    const bubble = document.createElement('div');
    bubble.className = 'assistant-message ' + role;
    const label = document.createElement('strong');
    label.textContent = role === 'user' ? 'Tú' : 'Laia';
    const body = document.createElement('div');
    if (role === 'assistant' && html) {
      body.className = 'assistant-markdown';
      const template = document.createElement('template');
      template.innerHTML = html;
      template.content.querySelectorAll('img').forEach((img) => img.replaceWith(img.alt));
      body.append(template.content);
    } else {
      body.textContent = content;
    }
    bubble.append(label, body);
    history.append(bubble);
    if (role === 'assistant') history.scrollTop = bubble.offsetTop - 12;
    else history.scrollTop = history.scrollHeight;
    return bubble;
  }

  toggle.onclick = () => open();
  $('#assistantClose').onclick = close;
  panel.onkeydown = (event) => {
    if (event.key === 'Escape') {
      event.stopPropagation();
      close();
    }
  };

  input.addEventListener('keydown', (event) => {
    if (event.key !== 'Enter' || event.shiftKey || event.isComposing || event.keyCode === 229) return;
    event.preventDefault();
    if (!event.repeat && !send.disabled) form.requestSubmit(send);
  });

  form.onsubmit = async (event) => {
    event.preventDefault();
    const question = input.value.trim();
    if (!question || send.disabled) return;
    cancelDictation();
    const bubble = append('user', question);
    input.value = '';
    send.disabled = mic.disabled = true;
    status.textContent = 'Consultando al asistente…';
    try {
      const snapshot = context();
      const editor = snapshot.producto?.fuente === 'editor' ? selected : null;
      if (editor?.evaluate) {
        const verdict = await editor.evaluate();
        if (verdict) snapshot.producto = productEvidence({ ...editor.product, veredicto: verdict }, 'editor', true);
      }
      const result = await post('/api/asistente', { pregunta: question, panel: snapshot, historial: messages.slice(-8) });
      messages.push({ role: 'user', content: question }, { role: 'assistant', content: result.respuesta.slice(0, 1800) });
      if (messages.length > 8) messages.splice(0, messages.length - 8);
      append('assistant', result.respuesta, result.html);
      status.textContent = '';
    } catch (error) {
      bubble.remove();
      if (!input.value) input.value = question;
      status.textContent = error.message;
    } finally {
      send.disabled = mic.disabled = false;
    }
  };

  function markDictation(active) {
    mic.setAttribute('aria-pressed', String(active));
    mic.title = active ? 'Detener dictado' : 'Dictar mensaje';
  }

  function cancelDictation() {
    if (!recognition) return;
    const session = recognition;
    recognition = null;
    session.abort();
    markDictation(false);
    status.textContent = '';
  }

  mic.onclick = () => {
    if (recognition) {
      recognition.stop();
      return;
    }
    const SpeechRecognition = window.SpeechRecognition || window.webkitSpeechRecognition;
    if (!SpeechRecognition) {
      status.textContent = 'Este navegador no ofrece dictado. Puedes escribir o abrir DropShipper en un navegador compatible.';
      return;
    }
    const session = new SpeechRecognition();
    session.lang = 'es-CO';
    session.onresult = (event) => {
      if (recognition !== session) return;
      const transcript = event.results[event.resultIndex][0].transcript;
      input.value = [input.value.trim(), transcript.trim()].filter(Boolean).join(' ').slice(0, input.maxLength);
      status.textContent = 'Puedes editar la transcripción antes de enviarla.';
      input.focus();
    };
    session.onerror = (event) => {
      if (recognition !== session || event.error === 'aborted') return;
      status.textContent = ['not-allowed', 'service-not-allowed'].includes(event.error)
        ? 'El navegador bloqueó el micrófono. Revisa sus permisos.'
        : 'El navegador no pudo transcribir el audio. Intenta de nuevo o escribe tu mensaje.';
    };
    session.onend = () => {
      if (recognition !== session) return;
      recognition = null;
      markDictation(false);
      if (status.textContent === 'Escuchando…') status.textContent = 'Puedes volver a dictar o escribir tu mensaje.';
    };
    try {
      session.start();
      recognition = session;
      markDictation(true);
      status.textContent = 'Escuchando…';
    } catch {
      status.textContent = 'No se pudo iniciar el micrófono.';
    }
  };

  window.panelAssistant = {
    refresh, open,
    product(product, source, evaluate) { selected = { product, source, evaluate }; refresh(); },
    order(order) { orderContext = order; refresh(); },
    clearProduct() { selected = null; orderContext = null; refresh(); },
  };
})();
