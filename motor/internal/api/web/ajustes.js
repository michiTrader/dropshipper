// Dropshipper Motor · ajustes del negocio, la persona de la IA, la autonomía y los supuestos financieros.
'use strict';

const sw = (name, title, desc, on, disabled = false) => `<label class="switch"><input type="checkbox" name="${name}" ${on ? 'checked' : ''} ${disabled ? 'disabled' : ''}><div><b>${title}</b><span>${desc}</span></div></label>`;
const pctField = (name, label, frac, help) => `<label class="field"><span>${label}</span><div class="suffix"><input name="${name}" type="number" step="0.5" min="0" max="100" value="${Math.round((Number(frac) || 0) * 1000) / 10}"><em>%</em></div>${help ? `<small>${help}</small>` : ''}</label>`;

// Preferences are enumerated on both the UI and server. Blank means inherit.
const personaProfiles = [['equilibrado','Equilibrado'],['directo','Directo'],['cordial','Cordial'],['consultivo','Consultivo'],['profesional','Profesional'],['tecnico','Técnico'],['adaptativo','Adaptable al cliente'],['personalizado','Personalizado']];
const personaStyles = [
  ['longitud','Extensión',[['breve','Breve'],['normal','Normal'],['espejo','Adaptarse al cliente'],['detallada','Detallada si lo necesita']]],
  ['trato','Tratamiento',[['tu','Tú'],['usted','Usted'],['adaptar','Adaptarse al cliente']]],
  ['calidez','Calidez',[['sobria','Sobria'],['cordial','Cordial'],['cercana','Cercana']]],
  ['emojis','Emojis',[['ninguno','Ninguno'],['discretos','Discretos'],['expresivos','Hasta dos']]],
  ['idioma','Variante del español',[['colombiano','Colombiana'],['neutro','Neutra']]],
  ['saludo','Saludo',[['breve','Breve'],['presentacion','Presentación inicial'],['segun_cliente','Según el cliente']]],
];
const personaSituations = [
  ['precio','Consulta de precio',[['solo','Solo el dato solicitado'],['contexto','Añadir condición relevante']]],
  ['comparar','Comparación',[['datos','Características verificadas'],['orientar','Orientar según necesidad']]],
  ['envio','Consulta de envío',[['plazo','Plazo directo'],['explicar','Explicar condiciones']]],
  ['objecion','Objeción de precio',[['aceptar','Respetar presupuesto'],['alternativas','Alternativas si las pide']]],
  ['desconfia','Desconfianza',[['evidencia','Evidencia verificable'],['humano','Ofrecer atención humana']]],
  ['duda','Indecisión',[['dar_espacio','Dar espacio'],['aclarar','Aclarar sin insistir']]],
  ['cancela','Cancelación',[['directa','Reconocer y tramitar'],['empatica','Empatía y siguiente paso']]],
  ['reclamo','Reclamo',[['breve','Reconocer y derivar'],['empatica','Explicar y derivar']]],
  ['audio','Audio incomprensible',[['texto','Pedir texto'],['reintento','Pedir texto o reenvío']]],
  ['compra','Compra explícita',[['pasos','Datos por pasos'],['resumen','Lista corta de datos faltantes']]],
  ['producto','Producto sin identificar',[['preguntar','Preguntar qué producto busca'],['opciones','Mostrar opciones verificadas']]],
  ['sin_datos','Dato por confirmar',[['reconocer','Reconocer que falta confirmar'],['humano','Ofrecer atención humana']]],
];
const personaSelect = (name, label, value, options, inherit = true) => `<label class="field"><span>${esc(label)}</span><select name="${esc(name)}">${inherit ? '<option value="">Automático</option>' : ''}${options.map(([key,text]) => `<option value="${esc(key)}" ${value === key ? 'selected' : ''}>${esc(text)}</option>`).join('')}</select></label>`;
const personaControls = (prefix, data, choices) => choices.map(([key,label,options]) => personaSelect(prefix + key, label, (data || {})[key], options)).join('');

// Examples are deliberately local and contain no actual order, prices or
// customer information. They illustrate a draft preference, not model output.
function personaExamples(form) {
  const read = name => form.elements.namedItem(name)?.value || '';
  const profile = read('persona_perfil');
  const formal = read('estilo_trato') === 'usted' ||
    (read('estilo_trato') === '' && profile === 'profesional');
  const brief = read('estilo_longitud') === 'breve' ||
    (read('estilo_longitud') === '' && profile === 'directo');
  const warm = read('estilo_calidez') === 'cercana' ||
    (read('estilo_calidez') === '' && profile === 'cordial');
  const emoji = ['discretos','expresivos'].includes(read('estilo_emojis')) ? ' 😊' : '';
  const product = formal ? '¿Qué producto le interesa?' : '¿Qué producto te interesa?';
  const query = '¿Cuál es el precio?';
  const answer = read('situacion_producto') === 'opciones' ?
    (formal ? '¿Qué producto del catálogo le interesa? Así le confirmo el precio de la opción correcta.' : '¿Qué producto del catálogo te interesa? Así te confirmo el precio de la opción correcta.') :
    (warm && !brief ? 'Con gusto.' + emoji + ' ' : '') + product;
  const cancel = read('situacion_cancela') === 'empatica' ? 'Entiendo. Voy a revisar la cancelación y te confirmo su estado.' : 'Entendido. Revisaré el estado de la cancelación.';
  const unknown = read('situacion_sin_datos') === 'humano' ?
    (formal ? 'No tengo ese dato confirmado. Si lo desea, puede atenderle una persona del equipo.' : 'No tengo ese dato confirmado. Si quieres, puede atenderte una persona del equipo.') :
    'No tengo ese dato confirmado todavía.';
  return [[query, answer], ['Quiero cancelar mi pedido.', formal ? cancel.replace('te confirmo','le confirmo') : cancel], ['¿Me confirmas las medidas?', unknown]];
}

function refreshPersonaExamples(form) {
  const root = form.querySelector('#personaExampleList');
  if (!root) return;
  // Use text nodes, not HTML: preview remains illustrative and safe.
  root.replaceChildren();
  for (const [question, reply] of personaExamples(form)) {
    const row = document.createElement('div');
    row.style.marginBottom = '10px';
    const q = document.createElement('p'); q.className = 'small muted'; q.textContent = 'Cliente: ' + question;
    const a = document.createElement('p'); a.textContent = reply;
    row.append(q, a); root.append(row);
  }
}

async function renderAjustes() {
  const [cfg, status, zonas, productos] = await Promise.all([api('/api/ajustes'), api('/api/estado'), api('/api/zonas'), api('/api/productos')]);
  const manual = status.modo_manual_nube === true;
  const forzado = status.modo_manual_servidor === true;
  const n = cfg.negocio; const p = n.persona || {}; const a = n.autonomia || {}; const c = n.conversacion || {}; const f = n.finanzas || {}; const d = n.dropi || {}; const nt = n.notificar || {}; const pe = n.pedidos || {};
  $('#ajustes').innerHTML = `
    <div class="view-head"><div><h2>Ajustes</h2><div class="sub">Datos del negocio y reglas de funcionamiento. Los cambios se aplican al instante, sin reiniciar.</div></div></div>
    <form id="ajForm" autocomplete="off">
      <div class="card"><div class="card-head"><span class="ico">${ic('user', 18)}</span><div><h3>Tienda</h3><div class="desc">Datos de este negocio.</div></div></div>
        <div class="fgrid">
          ${fld('nombre_tienda', 'Nombre de la tienda', n.nombre_tienda)}${fld('ciudad', 'Ciudad base', n.ciudad)}
        </div></div>
      <div class="card" style="margin-top:16px"><div class="card-head"><span class="ico">${ic('message', 18)}</span><div><h3>Personalidad del agente</h3><div class="desc">Elige un estilo propio de este negocio. Se aplica a nuevas respuestas.</div></div></div>
        <div class="fgrid">
          ${fld('persona_nombre', 'Nombre del asistente', p.nombre, { help: 'Nombre con el que se identifica como asistente virtual.' })}${fld('persona_rol', 'Rol', p.rol, { ph: 'Asistente de ventas' })}
          ${personaSelect('persona_perfil', 'Personalidad', p.perfil || 'equilibrado', personaProfiles, false)}
        </div>
        <details style="margin-top:12px"><summary>Personalizar forma de hablar</summary><div class="fgrid" style="margin-top:12px">${personaControls('estilo_', p.estilo, personaStyles)}</div></details>
        <details style="margin-top:12px"><summary>Configurar situaciones</summary><div class="fgrid" style="margin-top:12px">${personaControls('situacion_', p.situaciones, personaSituations)}</div></details>
        <label class="field" style="margin-top:12px"><span>Instrucciones propias de atención</span>
          <textarea name="persona_instrucciones" rows="5" maxlength="2000" placeholder="Escribe con tus palabras cómo quieres que atienda a tus clientes. Por ejemplo: cuando pregunten por un producto, envíales la foto.">${esc(p.instrucciones || '')}</textarea>
          <small>Se aplican a las respuestas nuevas (máximo 2000 caracteres). No pueden cambiar las reglas fijas: reconocer que es IA, respetar cancelaciones y negativas, usar datos verificables y derivar reclamos a una persona.</small></label>
        <details style="margin-top:12px"><summary>Ver ejemplos de respuesta</summary>
          <p class="small muted">Ejemplos ilustrativos de tus selecciones. No usan IA, no se envían a clientes ni crean pedidos.</p>
          <div id="personaExampleList" aria-live="polite"></div>
        </details>
        <div style="display:flex;gap:8px;flex-wrap:wrap;margin-top:12px">
          <button type="button" class="btn small" id="personaWithLaia">Configurar con Laia</button>
          <button type="button" class="btn small" id="personaReset">Restablecer estilo</button>
        </div>
        ${p.tono ? `<details style="margin-top:12px"><summary>Nota anterior (solo referencia)</summary><p class="muted">${esc(p.tono)}</p></details>` : ''}
        <p class="small muted">Siempre debe reconocer que es IA, respetar cancelaciones y negativas, usar datos verificables y derivar reclamos a una persona. Estas reglas no se pueden cambiar aquí.</p>
      </div>

      <div class="card" style="margin-top:16px" id="pedidosCard"><div class="card-head"><span class="ico">${ic('list', 18)}</span><div><h3>Datos que pide Sofía</h3><div class="desc">Cuando un cliente acepta comprar, Sofía pide estos datos. Elige qué pide y con qué se completa el pedido; la vista previa se actualiza al instante.</div></div></div>
        <div class="fgrid">
          ${sw('pedidos_nombre_completo', 'Nombre y apellido', 'Apagado: Sofía pide solo el nombre.', pe.nombre_completo)}${sw('pedidos_pedir_correo', 'Pedir correo al cliente', 'Apagado: se usa el correo genérico de abajo.', pe.pedir_correo)}
          ${fld('pedidos_correo_generico', 'Correo genérico de los pedidos', pe.correo_generico, { ph: 'pedidos@mitienda.com', type: 'email', help: 'Va a Dropi cuando el cliente no da correo. Si lo dejas vacío, Sofía lo pedirá.' })}
          <label class="field"><span>Departamento</span><select name="pedidos_departamento">
            <option value="auto" ${pe.departamento !== 'siempre' ? 'selected' : ''}>Se deduce de la ciudad (recomendado)</option>
            <option value="siempre" ${pe.departamento === 'siempre' ? 'selected' : ''}>Preguntarlo siempre</option>
          </select></label>
          <label class="field"><span>Barrio</span><select name="pedidos_barrio">
            <option value="auto" ${pe.barrio !== 'siempre' && pe.barrio !== 'nunca' ? 'selected' : ''}>Solo donde hay reglas de barrio (recomendado)</option>
            <option value="siempre" ${pe.barrio === 'siempre' ? 'selected' : ''}>Preguntarlo siempre</option>
            <option value="nunca" ${pe.barrio === 'nunca' ? 'selected' : ''}>No preguntarlo</option>
          </select></label>
          <label class="field"><span>Formato de la petición</span><select name="pedidos_formato">
            <option value="lista" ${pe.formato !== 'pasos' ? 'selected' : ''}>Lista en un solo mensaje (recomendado)</option>
            <option value="pasos" ${pe.formato === 'pasos' ? 'selected' : ''}>Por pasos, de a uno o dos datos</option>
          </select></label>
        </div>
        <div style="margin-top:12px;background:var(--inset);border-radius:16px;padding:14px">
          <div class="small muted">Así pediría Sofía los datos:</div>
          <pre id="pedidosPreviewMsg" style="white-space:pre-wrap;margin:8px 0 4px;font-family:inherit">Cargando vista previa…</pre>
          <div class="small muted" id="pedidosPreviewAuto"></div>
          <div class="small" id="pedidosPreviewNote" aria-live="polite"></div>
        </div>
        <div style="display:flex;gap:8px;flex-wrap:wrap;margin-top:12px">
          <a class="btn small" href="#simulador" title="Guarda primero para probar la política en el Simulador">${ic('flask', 14)} Probar en el Simulador</a>
          <button type="button" class="btn small" id="pedidosWithLaia">Configurar con Laia</button>
          <button type="button" class="btn small" id="pedidosUndo" hidden>Deshacer último cambio</button>
        </div>
        <p class="small muted">Nombre, ciudad y dirección no se pueden quitar: sin ellos la transportadora no entrega. El celular es siempre el de WhatsApp y la cédula nunca se pide.</p>
      </div>

      <div class="card" style="margin-top:16px"><div class="card-head"><span class="ico">${ic('bot', 18)}</span><div><h3>Respuestas de la IA</h3><div class="desc">Elige si Sofía responde sola a los clientes o si revisas cada respuesta antes de enviarla.</div></div></div>
        <div class="fgrid">
          <label class="field"><span>Modo de respuesta</span><select name="modo_respuesta" ${forzado ? 'disabled' : ''}>
            <option value="automatico" ${!manual ? 'selected' : ''}>Automático: Sofía responde sola</option>
            <option value="manual" ${manual ? 'selected' : ''}>Manual asistido: revisas cada respuesta</option>
          </select><small>${forzado ? 'Este servidor está en modo manual asistido. El modo se cambia desde el servidor.' : 'El cambio se aplica de inmediato, sin reiniciar. Al pasar a automático, los chats que estaban en pausa vuelven a la IA.'}</small></label>
        </div>
        ${forzado ? '' : '<div style="margin-top:12px"><button type="button" class="btn small" id="devolverTodos">Devolver todos los chats a la IA</button><p class="small muted">Úsalo si tomaste chats y quieres que Sofía vuelva a atenderlos. No responde a las conversaciones antiguas: solo a los mensajes de las últimas 24 horas.</p></div>'}
      </div>

      <div class="card" style="margin-top:16px"><div class="card-head"><span class="ico">${ic('shield', 18)}</span><div><h3>Autonomía de la IA</h3><div class="desc" id="autonomiaDesc">${manual ? 'Modo manual asistido: revisas las respuestas y los pedidos antes de enviarlos.' : 'Configura las reglas de aprobación de pedidos.'}</div></div></div>
        ${sw('auto_aprobar_pedidos', 'Aprobar pedidos automáticamente', manual ? 'No disponible en modo manual asistido.' : 'Si está apagado, cada pedido espera tu aprobación.', !manual && a.auto_aprobar_pedidos, manual)}
        <div class="fgrid" style="margin-left:26px">
          <label class="field"><span>Valor máximo para aprobar sola (COP)</span><input name="auto_max_valor" type="text" inputmode="numeric" data-cop-field value="${groupedInteger(a.auto_max_valor || 0)}"></label>
          <label class="field"><span>Espera antes de aprobar (minutos)</span><input name="auto_espera_minutos" type="number" min="0" max="1440" required value="${a.auto_espera_minutos ?? 10}"><small>Tiempo para que el cliente pueda cancelar antes de que la IA apruebe el pedido. Con 0, la aprobación automática es inmediata.</small></label>
          ${sw('auto_solo_contraentrega', 'Solo contraentrega', 'No aprueba solas las que requieren anticipo.', a.auto_solo_contraentrega)}
          ${sw('auto_solo_riesgo_normal', 'Solo zonas de riesgo normal', 'Las zonas lejanas o difíciles siempre pasan por ti.', a.auto_solo_riesgo_normal)}
        </div>
        <div style="margin-top:14px;background:var(--inset);border-radius:16px;padding:14px"><h4 style="margin:0 0 8px">Probar: ¿este pedido se aprobaría solo?</h4>
          <div class="fgrid c3">
            <label class="field"><span>Producto</span><select id="autoSimSku"></select></label>
            <label class="field"><span>Oferta</span><select id="autoSimOffer"></select></label>
            <label class="field"><span>Ciudad o municipio</span><input id="autoSimCity" type="text" placeholder="Medellín"></label>
          </div>
          <button type="button" class="btn small" id="autoSimBtn">Probar aprobación</button>
          <div id="autoSimResult"></div>
        </div></div>

      <div class="card" style="margin-top:16px"><div class="card-head"><span class="ico">${ic('dollar', 18)}</span><div><h3>Supuestos financieros</h3><div class="desc">Con ellos se calcula la ganancia esperada y cuánto puedes pagar por anuncio. Aplican a todos los productos.</div></div></div>
        <div class="fgrid">
          ${pctField('tasa_devolucion', 'Devoluciones esperadas', f.tasa_devolucion, 'De cada 100 pedidos enviados, cuántos regresan.')}
          ${pctField('tasa_confirmacion', 'Pedidos que se confirman', f.tasa_confirmacion, 'De los chats que llegan a pedido, cuántos se confirman.')}
          ${pctField('margen_seguridad', 'Margen de seguridad', f.margen_seguridad, 'Se resta del tope de anuncios para no operar al límite.')}
          <label class="field"><span>Dólar (COP por US$1)</span><input name="trm_cop_usd" type="number" min="0" step="any" value="${f.trm_cop_usd || 4000}"><small>Solo para mostrar equivalentes en dólares.</small></label>
        </div></div>

      <div class="card" style="margin-top:16px"><div class="card-head"><span class="ico">${ic('truck', 18)}</span><div><h3>Despacho y avisos</h3></div></div>
        <div class="fgrid">
          <label class="field"><span>Cómo se crean las órdenes en Dropi</span><select name="dropi_modo"><option value="manual" ${d.modo !== 'api' ? 'selected' : ''}>Manual: copio los datos y registro la guía</option><option value="api" ${d.modo === 'api' ? 'selected' : ''}>Por API (requiere token de integraciones de Dropi)</option></select></label>
          ${fld('whatsapp_dueno', 'Tu WhatsApp para avisos (opcional)', nt.whatsapp_dueno, { ph: '573001234567', help: 'Recibes avisos de pedidos nuevos y de clientes que piden una persona. Solo llega si escribiste al número del negocio en las últimas 24 h.' })}
        </div></div>

      <div class="card" style="margin-top:16px"><div class="card-head"><span class="ico">${ic('message', 18)}</span><div><h3>Ritmo de la conversación</h3><div class="desc">Hace que la IA se sienta natural: deja que el cliente termine de escribir y responde en varios mensajes cortos.</div></div></div>
        <div class="fgrid c3">
          <label class="field"><span>Espera antes de responder (segundos)</span><input name="espera_agrupar_seg" type="number" min="0" max="600" value="${c.espera_agrupar_seg ?? 60}"><small>La IA espera este tiempo desde el último mensaje del cliente, por si escribe en varios mensajes seguidos. Por defecto 60 (1 minuto); 0 responde de inmediato.</small></label>
          <label class="field"><span>Pausa entre mensajes (ms)</span><input name="pausa_entre_mensajes_ms" type="number" min="0" step="100" value="${c.pausa_entre_mensajes_ms ?? 1200}"></label>
          <label class="field"><span>Espera para mensajes separados (segundos)</span><input name="espera_mensajes_separados_seg" type="number" min="0" max="600" required value="${c.espera_mensajes_separados_seg ?? 120}"><small>Sofía espera este tiempo desde el último mensaje si el cliente está enviando datos del pedido o dice que va a seguir escribiendo. Con 0 se usa la espera normal.</small></label>
          <label class="field"><span>Mensajes que la IA recuerda</span><input name="historial_maximo" type="number" min="4" max="200" value="${c.historial_maximo ?? 40}"></label>
        </div></div>

      <div class="card" style="margin-top:16px"><div class="card-head"><div><h3>Seguimiento automático</h3></div></div>
        <div class="fgrid">
          <label class="switch"><input name="seguimiento_activo" type="checkbox" ${!manual && c.seguimiento_activo ? 'checked' : ''} ${manual ? 'disabled' : ''}><div><b>Volver a escribir si el cliente no responde</b><span>${manual ? 'No disponible en modo manual asistido.' : 'Envía un recordatorio dentro de las 24 horas.'}</span></div></label>
          <label class="field"><span>Esperar (minutos)</span><input name="seguimiento_minutos" type="number" min="1" max="1439" required value="${c.seguimiento_minutos || 120}"><small>120 minutos equivalen a 2 horas.</small></label>
          <label class="field"><span>Mensaje del recordatorio</span><input name="seguimiento_texto" type="text" maxlength="300" value="${esc(c.seguimiento_texto || '')}" placeholder="Hola, ¿sigues interesado o te quedó alguna duda?"><small>Déjalo vacío para usar el texto de siempre.</small></label>
          <label class="field"><span>Desde qué hora se puede enviar</span><input name="seguimiento_hora_inicio" type="number" min="0" max="23" value="${c.seguimiento_hora_inicio ?? 0}"><small>Hora de Colombia. Con 0 y 24 se envía a cualquier hora.</small></label>
          <label class="field"><span>Hasta qué hora se puede enviar</span><input name="seguimiento_hora_fin" type="number" min="1" max="24" value="${c.seguimiento_hora_fin ?? 24}"><small>Fuera de este horario el recordatorio espera; si pasan 24 horas ya no se envía.</small></label>
        </div></div>

      <div class="card" style="margin-top:16px"><div class="card-head"><span class="ico">${ic('chat', 18)}</span><div><h3>Mensajes automáticos</h3><div class="desc">Textos que se envían solos al cliente. Puedes cambiarlos; las llaves entre corchetes se reemplazan por el dato real.</div></div></div>
        <div class="fgrid">
          <label class="field"><span>Pedido aprobado</span><textarea name="mensaje_pedido_confirmado" rows="3" maxlength="500">${esc((n.mensajes && n.mensajes.pedido_confirmado) || '')}</textarea><small>Se envía cuando apruebas el pedido. Puedes usar {nombre} y {producto}.</small></label>
          <label class="field"><span>Pago recibido</span><textarea name="mensaje_pago_recibido" rows="3" maxlength="500">${esc((n.mensajes && n.mensajes.pago_recibido) || '')}</textarea><small>Se envía al confirmar el anticipo. Puedes usar {monto}.</small></label>
        </div></div>

      <div class="card" style="margin-top:16px"><div class="card-head"><span class="ico">${ic('message', 18)}</span><div><h3>Respuestas fijas</h3><div class="desc">Textos que el sistema envía tal cual, sin consultar a la IA (por ejemplo, cuando falta saber qué producto busca). Puedes personalizarlos; si los dejas vacíos se usa el texto recomendado.</div></div></div>
        <div class="fgrid">
          <label class="field"><span>Si falta saber qué producto busca</span><textarea name="mensaje_pregunta_producto" rows="2" maxlength="500">${esc((n.mensajes && n.mensajes.pregunta_producto) || '')}</textarea><small>Se envía cuando el cliente pregunta el precio o pide información sin decir qué producto quiere, y tienes varios productos. Si empiezas con un saludo, saldrá siempre así.</small></label>
          <label class="field"><span>Si pide un video y no hay</span><textarea name="mensaje_sin_video" rows="2" maxlength="500">${esc((n.mensajes && n.mensajes.sin_video) || '')}</textarea><small>Se envía cuando el cliente pide un video del producto y no hay ningún video cargado.</small></label>
          <label class="field"><span>Si dice que está caro y aún no sabes qué producto busca</span><textarea name="mensaje_precio_sin_producto" rows="2" maxlength="500">${esc((n.mensajes && n.mensajes.precio_sin_producto) || '')}</textarea><small>Se envía cuando el cliente objeta el precio antes de decir qué producto busca.</small></label>
          <label class="field"><span>Cuando el cliente solo saluda</span><textarea name="mensaje_ayuda" rows="2" maxlength="500">${esc((n.mensajes && n.mensajes.ayuda) || '')}</textarea><small>El saludo «¡Hola!» se añade solo cuando el cliente saluda primero; aquí va la pregunta que le sigue.</small></label>
          <label class="field"><span>Cuando preguntan «¿cómo estás?»</span><textarea name="mensaje_como_estas" rows="2" maxlength="500">${esc((n.mensajes && n.mensajes.como_estas) || '')}</textarea><small>Se envía cuando el cliente solo pregunta cómo estás.</small></label>
          <label class="field"><span>Si dice que está caro (respetar presupuesto)</span><textarea name="mensaje_objecion_precio" rows="2" maxlength="500">${esc((n.mensajes && n.mensajes.objecion_precio) || '')}</textarea><small>Solo se usa si en «Configurar situaciones» la objeción de precio está en «Respetar presupuesto».</small></label>
        </div></div>

      <div class="form-actions" style="position:sticky;bottom:0;background:var(--bg);padding:12px 0;margin-top:8px"><span class="spacer"></span><button class="btn primary" type="submit">Guardar ajustes</button></div>
    </form>
    <div class="card" style="margin-top:16px" id="zonasCard"><div class="card-head"><span class="ico">${ic('box', 18)}</span><div><h3>Zonas y pagos</h3><div class="desc">Decide cómo paga el cliente según el destino: contraentrega o anticipo. Los cambios se aplican al instante, sin reiniciar, y se pueden deshacer.</div></div></div>
      <div id="zonasEditor">Cargando reglas de zona…</div>
    </div>
    <div class="card" style="margin-top:16px"><div class="card-head"><span class="ico">${ic('sun', 18)}</span><div><h3>Apariencia</h3><div class="desc">Elige el tema del panel. Se recuerda en este dispositivo.</div></div></div>
      <div class="themes" id="themeOpts">${[['light', 'Claro', 'Fondo blanco, ideal de día', 'sun'], ['dark', 'Oscuro', 'Descansa la vista de noche', 'moon'], ['auto', 'Automático', 'Sigue el tema de tu equipo', 'monitor']]
        .map(([k, t, d2, i]) => `<button type="button" class="themeopt ${Theme.mode() === k ? 'sel' : ''}" data-theme="${k}">${ic(i, 20)}<div><b>${t}</b><span>${d2}</span></div></button>`).join('')}</div></div>
    <div class="card" style="margin-top:16px"><h3>Sesión</h3>
      <div class="small muted" style="margin-bottom:10px">Motor v${esc(S.status ? S.status.version : '')} · iniciado ${fmtTime(S.status && S.status.iniciado)}</div>
      <button class="btn" id="logout">Cerrar sesión en este dispositivo</button></div>`;

  const settingsForm = $('#ajForm');
  refreshPersonaExamples(settingsForm);
  renderZonasEditor(zonas);
  setupAutoSim(productos);
  const pedidosPreview = $('#pedidosPreviewMsg');
  const pedidosAuto = $('#pedidosPreviewAuto');
  const pedidosNote = $('#pedidosPreviewNote');
  const pedidosUndo = $('#pedidosUndo');
  const pedidosPolicy = () => ({
    pedidos: {
      correo_generico: (settingsForm.elements.namedItem('pedidos_correo_generico').value || '').trim(),
      nombre_completo: settingsForm.elements.namedItem('pedidos_nombre_completo').checked,
      departamento: settingsForm.elements.namedItem('pedidos_departamento').value,
      barrio: settingsForm.elements.namedItem('pedidos_barrio').value,
      pedir_correo: settingsForm.elements.namedItem('pedidos_pedir_correo').checked,
      formato: settingsForm.elements.namedItem('pedidos_formato').value,
    },
  });
  let pedidosTimer = 0;
  const refreshPedidosPreview = async () => {
    if (!pedidosPreview) return;
    try {
      const res = await post('/api/ajustes/pedidos/vista-previa', pedidosPolicy());
      pedidosPreview.textContent = res.mensaje;
      pedidosAuto.textContent = 'Completa el motor solo: ' + (res.completa || []).join(' · ') + '.';
      pedidosNote.textContent = res.aviso || 'Listo: el motor aplicará esta política tal como se ve.';
      pedidosNote.style.color = res.aviso ? 'var(--warn)' : 'var(--ok)';
      if (pedidosUndo) pedidosUndo.hidden = !res.anterior;
    } catch (err) { pedidosPreview.textContent = err.message; }
  };
  const schedulePedidosPreview = () => { clearTimeout(pedidosTimer); pedidosTimer = setTimeout(refreshPedidosPreview, 200); };
  settingsForm.addEventListener('input', e => { if ((e.target.name || '').startsWith('pedidos_')) schedulePedidosPreview(); });
  settingsForm.addEventListener('change', e => { if ((e.target.name || '').startsWith('pedidos_')) schedulePedidosPreview(); });
  refreshPedidosPreview();
  const pedidosWithLaia = $('#pedidosWithLaia');
  if (pedidosWithLaia) pedidosWithLaia.onclick = () => window.panelAssistant?.openPedidos();
  if (pedidosUndo) pedidosUndo.onclick = () => {
    if (!confirm('¿Deshacer el último cambio de los datos que pide Sofía?')) return;
    return busy(pedidosUndo, async () => {
      try {
        await post('/api/ajustes/pedidos/deshacer', {});
        toast('Cambio deshecho. Sofía vuelve a pedir los datos como antes.');
        renderAjustes();
      } catch (err) { toast(err.message, true); }
    });
  };
  const modoSelect = settingsForm.elements.namedItem('modo_respuesta');
  const modoManual = () => forzado || modoSelect.value === 'manual';
  const setSwitchText = (name, text) => { const span = settingsForm.elements.namedItem(name)?.closest('label')?.querySelector('span'); if (span) span.textContent = text; };
  const applyModo = () => {
    const m = modoManual();
    for (const [name, off, on] of [
      ['auto_aprobar_pedidos', 'No disponible en modo manual asistido.', 'Si está apagado, cada pedido espera tu aprobación.'],
      ['seguimiento_activo', 'No disponible en modo manual asistido.', 'Envía un recordatorio dentro de las 24 horas.'],
    ]) {
      const el = settingsForm.elements.namedItem(name);
      el.disabled = m;
      if (m) el.checked = false;
      setSwitchText(name, m ? off : on);
    }
    const desc = $('#autonomiaDesc');
    if (desc) desc.textContent = m ? 'Modo manual asistido: revisas las respuestas y los pedidos antes de enviarlos.' : 'Configura las reglas de aprobación de pedidos.';
  };
  if (!forzado) modoSelect.addEventListener('change', applyModo);
  applyModo();
  // Without a generic email the customer email is always asked: keep the
  // switch checked and locked so the panel matches what the engine really does.
  const pedidosEmailSwitch = settingsForm.elements.namedItem('pedidos_pedir_correo');
  const pedidosGenericInput = settingsForm.elements.namedItem('pedidos_correo_generico');
  const pedidosEmailWanted = pedidosEmailSwitch.checked;
  const syncPedidosEmail = () => {
    const valid = /^[^\s@]+@[^\s@]+\.[A-Za-z]{2,}$/.test((pedidosGenericInput.value || '').trim());
    pedidosEmailSwitch.disabled = !valid;
    if (!valid) pedidosEmailSwitch.checked = true;
    else if (!pedidosEmailSwitch.dataset.touched) pedidosEmailSwitch.checked = pedidosEmailWanted;
    setSwitchText('pedidos_pedir_correo', valid ? 'Apagado: se usa el correo genérico de abajo.' : 'Sin correo genérico, Sofía siempre pedirá el correo al cliente.');
  };
  pedidosEmailSwitch.addEventListener('change', () => { pedidosEmailSwitch.dataset.touched = '1'; });
  pedidosGenericInput.addEventListener('input', syncPedidosEmail);
  syncPedidosEmail();
  const devolver = $('#devolverTodos');
  if (devolver) devolver.onclick = () => {
    if (!confirm('¿Devolver todos los chats a la IA? Sofía volverá a atender los chats donde habías tomado el control. Solo responderá los mensajes de las últimas 24 horas; las conversaciones antiguas no se responden.')) return;
    return busy(devolver, async () => {
      try {
        const res = await post('/api/contactos/devolver-todos', {});
        const n = res && Number(res.chats_devueltos) || 0;
        toast(n ? `${n} ${n === 1 ? 'chat volvió' : 'chats volvieron'} a la IA.` : 'No había chats en pausa.');
        refreshBadges();
      } catch (err) { toast(err.message, true); }
    });
  };
  settingsForm.addEventListener('change', e => {
    if (/^(persona_|estilo_|situacion_)/.test(e.target.name || '')) refreshPersonaExamples(settingsForm);
  });
  $('#personaReset').onclick = () => {
    settingsForm.elements.namedItem('persona_perfil').value = 'equilibrado';
    for (const [prefix, choices] of [['estilo_', personaStyles], ['situacion_', personaSituations]]) {
      for (const [key] of choices) settingsForm.elements.namedItem(prefix + key).value = '';
    }
    refreshPersonaExamples(settingsForm);
    toast('Estilo restablecido en el formulario. Guarda para aplicar los cambios.');
  };
  $('#personaWithLaia').onclick = () => window.panelAssistant?.openPersonality();

  $('#themeOpts').onclick = (e) => { const b = e.target.closest('[data-theme]'); if (!b) return; Theme.set(b.dataset.theme); $$('#themeOpts .themeopt').forEach((x) => x.classList.toggle('sel', x === b)); };
  $('#logout').onclick = async () => {
    try {
      await del('/api/acceso/sesion');
      localStorage.removeItem('ds_token'); S.token = '';
      if (es) es.close();
      showLogin('pedir');
    } catch (err) { toast(err.message, true); }
  };
  $('#ajForm').onsubmit = async (e) => {
    e.preventDefault();
    const g = formData(e.target); const ck = (k) => e.target[k].checked; const num = (k) => Number(g[k]) || 0;
    const manual = modoManual();
    const body = {
      nombre_tienda: g.nombre_tienda.trim(), ciudad: g.ciudad.trim(),
      persona: { nombre: g.persona_nombre.trim(), rol: g.persona_rol.trim(), perfil: g.persona_perfil,
        estilo: Object.fromEntries(personaStyles.map(([key]) => [key, g['estilo_' + key] || ''])),
        situaciones: Object.fromEntries(personaSituations.map(([key]) => [key, g['situacion_' + key] || ''])),
        instrucciones: (g.persona_instrucciones || '').trim(),
      },
      autonomia: { auto_aprobar_pedidos: !manual && ck('auto_aprobar_pedidos'), auto_espera_minutos: num('auto_espera_minutos'), auto_max_valor: Number(g.auto_max_valor.replaceAll('.', '')) || 0, auto_solo_contraentrega: ck('auto_solo_contraentrega'), auto_solo_riesgo_normal: ck('auto_solo_riesgo_normal') },
      finanzas: { tasa_devolucion: num('tasa_devolucion') / 100, tasa_confirmacion: num('tasa_confirmacion') / 100, margen_seguridad: num('margen_seguridad') / 100, trm_cop_usd: num('trm_cop_usd') },
      dropi: { modo: g.dropi_modo }, notificar: { whatsapp_dueno: g.whatsapp_dueno.trim() },
      pedidos: { correo_generico: (g.pedidos_correo_generico || '').trim(), nombre_completo: ck('pedidos_nombre_completo'), departamento: g.pedidos_departamento, barrio: g.pedidos_barrio, pedir_correo: ck('pedidos_pedir_correo'), formato: g.pedidos_formato },
      mensajes: { pedido_confirmado: (g.mensaje_pedido_confirmado || '').trim(), pago_recibido: (g.mensaje_pago_recibido || '').trim(), pregunta_producto: (g.mensaje_pregunta_producto || '').trim(), sin_video: (g.mensaje_sin_video || '').trim(), precio_sin_producto: (g.mensaje_precio_sin_producto || '').trim(), ayuda: (g.mensaje_ayuda || '').trim(), como_estas: (g.mensaje_como_estas || '').trim(), objecion_precio: (g.mensaje_objecion_precio || '').trim() },
      conversacion: { modo_manual_asistido: manual, espera_agrupar_seg: num('espera_agrupar_seg'), espera_mensajes_separados_seg: num('espera_mensajes_separados_seg'), pausa_entre_mensajes_ms: num('pausa_entre_mensajes_ms'), historial_maximo: num('historial_maximo'), seguimiento_activo: !manual && ck('seguimiento_activo'), seguimiento_minutos: num('seguimiento_minutos'), seguimiento_texto: (g.seguimiento_texto || '').trim(), seguimiento_hora_inicio: num('seguimiento_hora_inicio'), seguimiento_hora_fin: num('seguimiento_hora_fin') || 24 },
    };
    await busy(e.submitter, async () => {
      try {
        const res = await put('/api/ajustes/negocio', body);
        const n = res && Number(res.chats_devueltos) || 0;
        toast(manual ? 'Ajustes guardados. Sofía espera tu revisión en cada respuesta.'
          : n ? `Ajustes guardados. Sofía responde sola; ${n} ${n === 1 ? 'chat volvió' : 'chats volvieron'} a la IA.`
          : 'Ajustes guardados. Sofía responde sola.');
        refreshBadges();
        refreshPedidosPreview();
      } catch (err) { toast(err.message, true); }
    });
  };

}

// ---------- zonas y pagos (se guardan aparte del formulario de ajustes) ----------
const ZONE_LEVELS = [['normal', 'Normal (contraentrega)'], ['lejano', 'Lejano'], ['dificil_acceso', 'Difícil acceso'], ['zona_roja', 'Zona roja']];
const ZONE_PAYS = [['contraentrega', 'Contraentrega'], ['anticipo_parcial', 'Anticipo parcial'], ['anticipado_total', 'Anticipado total']];
const zoneOptions = (pairs, current) => pairs.map(([k, l]) => `<option value="${k}" ${k === current ? 'selected' : ''}>${l}</option>`).join('');
const zoneLevelName = (k) => (ZONE_LEVELS.find(([key]) => key === k) || [k, k])[1];
const zonePayName = (k) => (ZONE_PAYS.find(([key]) => key === k) || [k, k])[1];

function renderZonasEditor(z) {
  const box = $('#zonasEditor');
  if (!box || !z) return;
  const doc = z.config || {};
  const pol = doc.politicas || {};
  const depts = doc.departamentos || {};
  const deptNames = Object.keys(depts);
  const trs = doc.transportadoras || {};
  const levelOpts = (cur) => zoneOptions(ZONE_LEVELS.map(([k, l]) => [k, l.split(' (')[0]]), cur);
  const deptOpts = (cur) => deptNames.map((n) => `<option value="${esc(n)}" ${n === cur ? 'selected' : ''}>${esc(n)}</option>`).join('');
  box.innerHTML = `
    <div class="fgrid">
      <label class="field"><span>Si el departamento no está en la lista</span><select id="zPorDefecto">${levelOpts(doc.por_defecto || 'lejano')}</select><small>Se aplica ese nivel. Nunca es contraentrega por defecto.</small></label>
    </div>
    <h4 style="margin:16px 0 6px">Política de pago por nivel</h4>
    <div class="table-wrap"><table class="table"><thead><tr><th>Nivel</th><th>Pago</th><th>Anticipo (%)</th><th>Mínimo (COP)</th><th>Transportadoras sugeridas</th><th>Lo que se le dice al cliente</th></tr></thead><tbody>
    ${ZONE_LEVELS.map(([lvl, label]) => {
      const p = pol[lvl] || {};
      return `<tr><td><b>${esc(label)}</b></td>
        <td><select data-zpol="${lvl}" data-zfield="pago">${zoneOptions(ZONE_PAYS, p.pago || 'anticipo_parcial')}</select></td>
        <td><input data-zpol="${lvl}" data-zfield="anticipo_porcentaje" type="number" min="0" max="100" step="1" value="${Math.round((Number(p.anticipo_porcentaje) || 0) * 100)}" style="width:72px"></td>
        <td><input data-zpol="${lvl}" data-zfield="anticipo_minimo" type="number" min="0" step="1000" value="${Number(p.anticipo_minimo) || 0}" style="width:110px"></td>
        <td><input data-ztr="${lvl}" type="text" value="${esc((trs[lvl] || []).join(', '))}" placeholder="Coordinadora, Envía"></td>
        <td><input data-zpol="${lvl}" data-zfield="explicacion_cliente" type="text" value="${esc(p.explicacion_cliente || '')}"></td></tr>`;
    }).join('')}
    </tbody></table></div>
    <h4 style="margin:16px 0 6px">Riesgo por departamento</h4>
    <div class="fgrid c3">${deptNames.map((name) => `<label class="field"><span>${esc(name)}</span><select data-zdept="${esc(name)}">${levelOpts(depts[name].riesgo)}</select></label>`).join('')}</div>
    <h4 style="margin:16px 0 6px">Excepciones por ciudad</h4>
    <div id="zExcepciones"></div>
    <button type="button" class="btn small" id="zAddEx">Añadir excepción</button>
    <h4 style="margin:16px 0 6px">Barrios con regla propia</h4>
    <div id="zBarrios"></div>
    <button type="button" class="btn small" id="zAddBar">Añadir barrio</button>
    <div style="margin-top:16px;background:var(--inset);border-radius:16px;padding:14px"><h4 style="margin:0 0 8px">Probar: ¿cómo paga una ciudad?</h4>
      <div class="fgrid c3">
        <label class="field"><span>Departamento (opcional)</span><input id="zTestDept" type="text" placeholder="Antioquia"></label>
        <label class="field"><span>Ciudad o municipio</span><input id="zTestCity" type="text" placeholder="Medellín"></label>
        <label class="field"><span>Barrio (opcional)</span><input id="zTestHood" type="text" placeholder="Laureles"></label>
      </div>
      <button type="button" class="btn small" id="zTestBtn">Consultar</button>
      <div id="zTestResult"></div>
    </div>
    <div style="display:flex;gap:8px;flex-wrap:wrap;margin-top:14px">
      <button type="button" class="btn primary small" id="zSave">Guardar zonas</button>
      <button type="button" class="btn small" id="zUndo" ${z.puede_deshacer ? '' : 'hidden'}>Deshacer último cambio</button>
    </div>`;
  const exBox = $('#zExcepciones'), barBox = $('#zBarrios');
  const addEx = (dept, ciudad, riesgo) => {
    const row = document.createElement('div');
    row.dataset.zrow = 'ex';
    row.className = 'inline';
    row.style.marginBottom = '6px';
    row.innerHTML = `<select data-zx="dept">${deptOpts(dept || deptNames[0] || '')}</select><input data-zx="ciudad" value="${esc(ciudad || '')}" placeholder="Ciudad o municipio"><select data-zx="riesgo">${levelOpts(riesgo || 'lejano')}</select><button type="button" class="btn small" data-zdel>Quitar</button>`;
    row.querySelector('[data-zdel]').onclick = () => row.remove();
    exBox.append(row);
  };
  const addBar = (ciudad, barrio, riesgo) => {
    const row = document.createElement('div');
    row.dataset.zrow = 'bar';
    row.className = 'inline';
    row.style.marginBottom = '6px';
    row.innerHTML = `<input data-zb="ciudad" value="${esc(ciudad || '')}" placeholder="Ciudad"><input data-zb="barrio" value="${esc(barrio || '')}" placeholder="Barrio o sector"><select data-zb="riesgo">${levelOpts(riesgo || 'zona_roja')}</select><button type="button" class="btn small" data-zdel>Quitar</button>`;
    row.querySelector('[data-zdel]').onclick = () => row.remove();
    barBox.append(row);
  };
  for (const [name, d] of Object.entries(depts)) for (const [ciudad, riesgo] of Object.entries(d.ciudades || {})) addEx(name, ciudad, riesgo);
  for (const [k, riesgo] of Object.entries(doc.barrios || {})) { const [ciudad, barrio] = k.split('|'); addBar(ciudad || '', barrio || '', riesgo); }
  $('#zAddEx').onclick = () => addEx('', '', 'lejano');
  $('#zAddBar').onclick = () => addBar('', '', 'zona_roja');
  const collect = () => {
    const out = { por_defecto: $('#zPorDefecto').value, politicas: {}, transportadoras: {}, departamentos: {}, barrios: {} };
    document.querySelectorAll('[data-zdept]').forEach((el) => { out.departamentos[el.dataset.zdept] = { riesgo: el.value, ciudades: {} }; });
    document.querySelectorAll('[data-zpol]').forEach((el) => {
      const lvl = el.dataset.zpol, f = el.dataset.zfield;
      out.politicas[lvl] = out.politicas[lvl] || {};
      if (f === 'anticipo_porcentaje') out.politicas[lvl][f] = (Number(el.value) || 0) / 100;
      else if (f === 'anticipo_minimo') out.politicas[lvl][f] = Number(el.value) || 0;
      else out.politicas[lvl][f] = el.value;
    });
    document.querySelectorAll('[data-ztr]').forEach((el) => {
      out.transportadoras[el.dataset.ztr] = el.value.split(',').map((s) => s.trim()).filter(Boolean);
    });
    exBox.querySelectorAll('[data-zrow]').forEach((row) => {
      const dept = row.querySelector('[data-zx="dept"]').value;
      const ciudad = row.querySelector('[data-zx="ciudad"]').value.trim();
      const riesgo = row.querySelector('[data-zx="riesgo"]').value;
      if (!dept || !ciudad) return;
      if (!out.departamentos[dept]) out.departamentos[dept] = { riesgo: 'lejano', ciudades: {} };
      out.departamentos[dept].ciudades[ciudad] = riesgo;
    });
    barBox.querySelectorAll('[data-zrow]').forEach((row) => {
      const ciudad = row.querySelector('[data-zb="ciudad"]').value.trim();
      const barrio = row.querySelector('[data-zb="barrio"]').value.trim();
      if (!ciudad || !barrio) return;
      out.barrios[ciudad + '|' + barrio] = row.querySelector('[data-zb="riesgo"]').value;
    });
    return out;
  };
  $('#zTestBtn').onclick = async () => {
    const body = { departamento: $('#zTestDept').value.trim(), ciudad: $('#zTestCity').value.trim(), barrio: $('#zTestHood').value.trim() };
    if (!body.ciudad) { toast('Escribe una ciudad para probar.', true); return; }
    try {
      const d = await post('/api/zonas/consultar', body);
      const carriers = (d.transportadoras_sugeridas || []).join(', ') || 'Sin transportadoras sugeridas';
      $('#zTestResult').innerHTML = `<div class="notice info" style="margin-top:10px"><div>${esc(zoneLevelName(d.riesgo))} · ${esc(zonePayName(d.politica_pago))}${d.zona_reconocida ? '' : ' · zona no reconocida'}<br>Anticipo: ${cop(d.anticipo)} · Contraentrega: ${cop(d.contraentrega)}<br>${esc(d.motivo)}<br>Transportadoras: ${esc(carriers)}<br><span class="small muted">Le dirá al cliente: ${esc(d.explicacion_cliente || '')}</span></div></div>`;
    } catch (err) { toast(err.message, true); }
  };
  $('#zSave').onclick = () => busy($('#zSave'), async () => {
    try {
      await put('/api/zonas', collect());
      toast('Zonas y pagos guardados. Se aplican de inmediato.');
      renderZonasEditor(await api('/api/zonas'));
    } catch (err) { toast(err.message, true); }
  });
  $('#zUndo').onclick = () => {
    if (!confirm('¿Deshacer el último cambio de zonas y pagos?')) return;
    return busy($('#zUndo'), async () => {
      try {
        await post('/api/zonas/deshacer', {});
        toast('Cambio deshecho.');
        renderZonasEditor(await api('/api/zonas'));
      } catch (err) { toast(err.message, true); }
    });
  };
}

function setupAutoSim(products) {
  const skuSel = $('#autoSimSku'), offerSel = $('#autoSimOffer');
  if (!skuSel || !offerSel) return;
  const list = (products || []).filter((p) => p.activo !== false);
  skuSel.innerHTML = list.map((p) => `<option value="${esc(p.sku)}">${esc(p.nombre)}</option>`).join('');
  const loadOffers = async () => {
    const sku = skuSel.value;
    if (!sku) { offerSel.innerHTML = ''; return; }
    try {
      const d = await api('/api/productos/' + encodeURIComponent(sku));
      const offers = (d.producto && d.producto.ofertas) || [];
      offerSel.innerHTML = offers.map((o) => `<option value="${esc(o.id)}">${esc(o.etiqueta || o.id)} · ${cop(o.precio || 0)}</option>`).join('');
    } catch (err) { offerSel.innerHTML = ''; toast(err.message, true); }
  };
  skuSel.onchange = loadOffers;
  loadOffers();
  $('#autoSimBtn').onclick = async () => {
    const body = { producto_sku: skuSel.value, oferta_id: offerSel.value, ciudad: $('#autoSimCity').value.trim() };
    if (!body.ciudad) { toast('Escribe una ciudad para probar.', true); return; }
    try {
      const res = await post('/api/autonomia/simular', body);
      const ap = res.aprobacion || {};
      const d = res.envio || {};
      const carriers = (d.transportadoras_sugeridas || []).join(', ') || 'Sin transportadoras sugeridas';
      const color = ap.aprobaria ? 'var(--ok)' : 'var(--warn)';
      $('#autoSimResult').innerHTML = `<div class="notice info" style="margin-top:10px"><div><b style="color:${color}">${ap.aprobaria ? 'Se aprobaría sola' : 'No se aprobaría sola'}</b> — ${esc(ap.motivo || '')}<br>${esc(res.producto || '')} · ${esc(res.oferta || '')} · Total ${cop(res.total || 0)}<br>${esc(zoneLevelName(d.riesgo))} · ${esc(zonePayName(d.politica_pago))} · Anticipo ${cop(d.anticipo || 0)} · Contraentrega ${cop(d.contraentrega || 0)}<br><span class="small muted">${esc(d.motivo || '')} · Transportadoras: ${esc(carriers)}</span></div></div>`;
    } catch (err) { toast(err.message, true); }
  };
}

Object.assign(window, { renderAjustes });
