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

  let proposalMode = '';
  let sessionEpoch = 0;
  const makeModeButton = (label, title) => {
    const button = document.createElement('button');
    button.className = 'btn small';
    button.type = 'button';
    button.textContent = label;
    button.title = title;
    button.setAttribute('aria-pressed', 'false');
    button.style.marginBottom = '8px';
    return button;
  };
  const personalityButton = makeModeButton('Personalidad', 'Solicitar un cambio de personalidad para el agente de este negocio');
  const pedidosButton = makeModeButton('Datos del pedido', 'Solicitar un cambio en los datos que pide el agente a los clientes');
  form.prepend(pedidosButton);
  form.prepend(personalityButton);

  function setProposalMode(active) {
    proposalMode = active;
    personalityButton.setAttribute('aria-pressed', String(active === 'personalidad'));
    pedidosButton.setAttribute('aria-pressed', String(active === 'pedidos'));
    personalityButton.classList.toggle('primary', active === 'personalidad');
    pedidosButton.classList.toggle('primary', active === 'pedidos');
    input.placeholder = active === 'personalidad' ? 'Describe cómo quieres que responda tu agente…'
      : active === 'pedidos' ? 'Describe qué datos debe pedir tu agente…' : 'Escríbele a Laia…';
  }
  const toggleProposalMode = (key) => {
    setProposalMode(proposalMode === key ? '' : key);
    status.textContent = proposalMode ? 'Laia propondrá cambios; tú decides si se aplican.' : '';
    input.focus();
  };
  personalityButton.onclick = () => toggleProposalMode('personalidad');
  pedidosButton.onclick = () => toggleProposalMode('pedidos');

  const preferenceLabels = {
    perfil: 'Perfil', longitud: 'Extensión', trato: 'Tratamiento', calidez: 'Calidez', emojis: 'Emojis', idioma: 'Idioma',
    saludo: 'Saludo', precio: 'Pregunta por el precio', comparar: 'Comparación', envio: 'Envío',
    objecion: 'Objeción al precio', desconfia: 'Desconfianza', duda: 'Dudas', cancela: 'Cancelación',
    reclamo: 'Reclamos', audio: 'Audio no entendido', compra: 'Intención de compra', producto: 'Producto sin identificar', sin_datos: 'Dato por confirmar',
  };
  const preferenceValues = {
    directo: 'Directo', equilibrado: 'Equilibrado', cordial: 'Cordial', consultivo: 'Consultivo', profesional: 'Profesional',
    tecnico: 'Técnico', adaptativo: 'Adaptable al cliente', personalizado: 'Personalizado', tu: 'Tú', usted: 'Usted', adaptar: 'Adaptar al cliente',
    breve: 'Breve', normal: 'Normal', espejo: 'Adaptarse al cliente', detallada: 'Detallada', sobria: 'Sobria', cercana: 'Cercana',
    ninguno: 'Ninguno', discretos: 'Discretos', expresivos: 'Expresivos', colombiano: 'Colombiano', neutro: 'Neutro',
    presentacion: 'Presentación', segun_cliente: 'Según el cliente', solo: 'Solo el precio', contexto: 'Precio con contexto',
    datos: 'Datos verificados', orientar: 'Orientar', plazo: 'Solo el plazo', explicar: 'Explicar condiciones',
    aceptar: 'Reconocer el presupuesto', alternativas: 'Alternativas solicitadas', evidencia: 'Evidencia verificable',
    humano: 'Ofrecer atención humana', dar_espacio: 'Dar espacio', aclarar: 'Aclarar', directa: 'Directa',
    empatica: 'Empática', texto: 'Pedir texto', reintento: 'Ofrecer reintento', pasos: 'Por pasos', resumen: 'Resumen', preguntar: 'Preguntar qué producto busca', opciones: 'Mostrar opciones verificadas', reconocer: 'Reconocer que falta confirmar',
  };

  function renderPersonalityProposal(bubble, proposal, epoch) {
    const before = { perfil: proposal.antes.perfil, ...proposal.antes.estilo, ...proposal.antes.situaciones };
    const after = { perfil: proposal.despues.perfil, ...proposal.despues.estilo, ...proposal.despues.situaciones };
    const beforeInstr = proposal.antes.instrucciones || '';
    const afterInstr = proposal.despues.instrucciones || '';
    const list = document.createElement('ul');
    list.style.paddingInlineStart = '1.2em';
    for (const key of Object.keys(preferenceLabels)) {
      if (before[key] === after[key]) continue;
      const item = document.createElement('li');
      item.textContent = preferenceLabels[key] + ': ' + (preferenceValues[before[key]] || 'Predeterminado')
        + ' → ' + (preferenceValues[after[key]] || 'Predeterminado');
      list.append(item);
    }
    const extra = document.createElement('div');
    if (beforeInstr !== afterInstr) {
      const label = document.createElement('p');
      label.className = 'small muted';
      label.textContent = afterInstr ? 'Instrucciones propias (quedarían así):' : 'Se quitan las instrucciones propias.';
      const text = document.createElement('p');
      text.style.whiteSpace = 'pre-wrap';
      text.textContent = afterInstr;
      extra.append(label, text);
    }
    const expiry = document.createElement('p');
    expiry.className = 'small muted';
    expiry.textContent = 'Válida durante ' + proposal.vigencia_minutos + ' minutos.';
    const actions = document.createElement('div');
    actions.style.display = 'flex';
    actions.style.flexWrap = 'wrap';
    actions.style.gap = '8px';
    const apply = document.createElement('button');
    const discard = document.createElement('button');
    apply.type = discard.type = 'button';
    apply.className = 'btn primary small';
    discard.className = 'btn small';
    apply.textContent = 'Aplicar cambios';
    discard.textContent = 'Descartar';
    actions.append(apply, discard);
    bubble.append(list, extra, expiry, actions);
    async function decide(confirmed) {
      if (sessionEpoch !== epoch || $('#app').classList.contains('hidden')) return;
      apply.disabled = discard.disabled = true;
      try {
        await post('/api/asistente', {
          modo: confirmed ? 'aplicar_personalidad' : 'descartar_personalidad',
          propuesta_id: proposal.id, confirmar: confirmed,
        });
        expiry.textContent = confirmed ? 'Personalidad guardada para los próximos mensajes.' : 'Propuesta descartada.';
        actions.remove();
        if (confirmed && route().view === 'ajustes') {
          // Synchronize only the reviewed fields, preserving unsaved changes
          // elsewhere in the owner's settings form.
          const settingsForm = document.getElementById('ajForm');
          const instrField = settingsForm?.elements.namedItem('persona_instrucciones');
          if (instrField && beforeInstr !== afterInstr) {
            instrField.value = afterInstr;
            instrField.dispatchEvent(new Event('change', { bubbles: true }));
          }
          for (const key of Object.keys(preferenceLabels)) {
            if (before[key] === after[key]) continue;
            const fieldName = key === 'perfil' ? 'persona_perfil'
              : Object.hasOwn(proposal.despues.estilo, key) ? 'estilo_' + key : 'situacion_' + key;
            const field = settingsForm?.elements.namedItem(fieldName);
            if (field) {
              field.value = after[key] || (key === 'perfil' ? 'equilibrado' : '');
              field.dispatchEvent(new Event('change', { bubbles: true }));
            }
          }
        }
      } catch (err) {
        expiry.textContent = err.message;
        // A failed approval is consumed on the server, so require a fresh
        // proposal rather than imply that repeating might apply unseen data.
        if (confirmed) actions.remove();
        else apply.disabled = discard.disabled = false;
      }
    }
    apply.onclick = () => decide(true);
    discard.onclick = () => decide(false);
  }

  const pedidosFieldLabels = {
    nombre_completo: ['Nombre', (v) => (v ? 'Nombre y apellido' : 'Solo el nombre')],
    departamento: ['Departamento', (v) => (v === 'siempre' ? 'Preguntar siempre' : 'Se deduce de la ciudad')],
    barrio: ['Barrio', (v) => (v === 'siempre' ? 'Preguntar siempre' : v === 'nunca' ? 'No preguntar' : 'Solo donde hay reglas')],
    pedir_correo: ['Correo', (v) => (v ? 'Lo pide al cliente' : 'Correo genérico de la tienda')],
    formato: ['Formato', (v) => (v === 'pasos' ? 'Por pasos' : 'Lista en un mensaje')],
  };

  function renderPedidosProposal(bubble, proposal, epoch) {
    const before = proposal.antes;
    const after = proposal.despues;
    const list = document.createElement('ul');
    list.style.paddingInlineStart = '1.2em';
    for (const [key, [label, describe]] of Object.entries(pedidosFieldLabels)) {
      if (before[key] === after[key]) continue;
      const item = document.createElement('li');
      item.textContent = label + ': ' + describe(before[key]) + ' → ' + describe(after[key]);
      list.append(item);
    }
    const expiry = document.createElement('p');
    expiry.className = 'small muted';
    expiry.textContent = 'Válida durante ' + proposal.vigencia_minutos + ' minutos.';
    const actions = document.createElement('div');
    actions.style.display = 'flex';
    actions.style.flexWrap = 'wrap';
    actions.style.gap = '8px';
    const apply = document.createElement('button');
    const discard = document.createElement('button');
    apply.type = discard.type = 'button';
    apply.className = 'btn primary small';
    discard.className = 'btn small';
    apply.textContent = 'Aplicar cambios';
    discard.textContent = 'Descartar';
    actions.append(apply, discard);
    bubble.append(list, expiry, actions);
    async function decide(confirmed) {
      if (sessionEpoch !== epoch || $('#app').classList.contains('hidden')) return;
      apply.disabled = discard.disabled = true;
      try {
        await post('/api/asistente', {
          modo: confirmed ? 'aplicar_datos_pedido' : 'descartar_datos_pedido',
          propuesta_id: proposal.id, confirmar: confirmed,
        });
        expiry.textContent = confirmed ? 'Datos del pedido guardados para los próximos mensajes.' : 'Propuesta descartada.';
        actions.remove();
        if (confirmed && route().view === 'ajustes') {
          const settingsForm = document.getElementById('ajForm');
          const sync = (name, value, checked) => {
            const field = settingsForm?.elements.namedItem(name);
            if (!field) return;
            if (checked === undefined) field.value = value;
            else field.checked = checked;
            field.dispatchEvent(new Event('change', { bubbles: true }));
          };
          if (before.nombre_completo !== after.nombre_completo) sync('pedidos_nombre_completo', null, after.nombre_completo);
          if (before.pedir_correo !== after.pedir_correo) sync('pedidos_pedir_correo', null, after.pedir_correo);
          if (before.departamento !== after.departamento) sync('pedidos_departamento', after.departamento);
          if (before.barrio !== after.barrio) sync('pedidos_barrio', after.barrio);
          if (before.formato !== after.formato) sync('pedidos_formato', after.formato);
        }
      } catch (err) {
        expiry.textContent = err.message;
        if (confirmed) actions.remove();
        else apply.disabled = discard.disabled = false;
      }
    }
    apply.onclick = () => decide(true);
    discard.onclick = () => decide(false);
  }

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
    if (locked) {
      sessionEpoch++;
      history.replaceChildren();
      messages.length = 0;
      setProposalMode('');
      if (!panel.classList.contains('hidden')) close();
    }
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
    window.setModalAssistantActive?.(true);
    (mobile.matches ? $('#assistantClose') : input).focus({ preventScroll: true });
  }

  function close() {
    cancelDictation();
    panel.classList.add('hidden');
    toggle.classList.remove('assistant-open');
    toggle.setAttribute('aria-expanded', 'false');
    if (!window.setModalAssistantActive?.(false)) toggle.focus({ preventScroll: true });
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
    send.disabled = mic.disabled = personalityButton.disabled = pedidosButton.disabled = true;
    const mode = proposalMode;
    const epoch = sessionEpoch;
    status.textContent = mode ? 'Preparando propuesta…' : 'Consultando al asistente…';
    try {
      if (mode === 'personalidad') {
        const result = await post('/api/asistente', { modo: 'proponer_personalidad', pregunta: question });
        if (sessionEpoch !== epoch) return;
        const review = append('assistant', result.respuesta);
        if (result.propuesta) renderPersonalityProposal(review, result.propuesta, epoch);
        status.textContent = '';
        return;
      }
      if (mode === 'pedidos') {
        const result = await post('/api/asistente', { modo: 'proponer_datos_pedido', pregunta: question });
        if (sessionEpoch !== epoch) return;
        const review = append('assistant', result.respuesta);
        if (result.propuesta) renderPedidosProposal(review, result.propuesta, epoch);
        status.textContent = '';
        return;
      }
      const snapshot = context();
      const editor = snapshot.producto?.fuente === 'editor' ? selected : null;
      if (editor?.evaluate) {
        const verdict = await editor.evaluate();
        if (verdict) snapshot.producto = productEvidence({ ...editor.product, veredicto: verdict }, 'editor', true);
      }
      const result = await post('/api/asistente', { pregunta: question, panel: snapshot, historial: messages.slice(-8) });
      if (sessionEpoch !== epoch) return;
      messages.push({ role: 'user', content: question }, { role: 'assistant', content: result.respuesta.slice(0, 1800) });
      if (messages.length > 8) messages.splice(0, messages.length - 8);
      append('assistant', result.respuesta, result.html);
      status.textContent = '';
    } catch (error) {
      if (sessionEpoch !== epoch) return;
      bubble.remove();
      if (!input.value) input.value = question;
      status.textContent = error.message;
    } finally {
      send.disabled = mic.disabled = personalityButton.disabled = pedidosButton.disabled = false;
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
    openPersonality() {
      if (send.disabled) return;
      open();
      if (panel.classList.contains('hidden')) return;
      setProposalMode('personalidad');
      status.textContent = 'Laia propondrá cambios en la personalidad; tú decides si se aplican.';
    },
    openPedidos() {
      if (send.disabled) return;
      open();
      if (panel.classList.contains('hidden')) return;
      setProposalMode('pedidos');
      status.textContent = 'Laia propondrá cambios en los datos que pide Sofía; tú decides si se aplican.';
    },
    product(product, source, evaluate) { selected = { product, source, evaluate }; refresh(); },
    order(order) { orderContext = order; refresh(); },
    clearProduct() { selected = null; orderContext = null; refresh(); },
  };
})();
