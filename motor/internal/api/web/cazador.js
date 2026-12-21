// Dropshipper Motor · Cazador: evalúa productos candidatos con los datos que ves en Dropi y DropKiller.
'use strict';

const DK_SEARCH_KEY = 'ds_cazador_busqueda';
const DK_SEARCH_VERSION = 5;
const CZ = { list: [], cfg: null, timer: null, search: loadDkSearch(), running: null, saving: new Set(), library: false };
const LEVEL = { bueno: ['ok', 'Vale la pena probarlo'], dudoso: ['warn', 'Dudoso: revísalo'], no: ['bad', 'No lo recomiendo'], faltan_datos: ['', 'Faltan datos'] };
const CHECK_ICON = { ok: 'check-circle', warn: 'alert', bad: 'alert', unknown: 'info' };

function loadDkSearch() {
  const empty = { query: '', nicho: '', temporada: '', result: null, error: '' };
  try {
    const saved = JSON.parse(sessionStorage.getItem(DK_SEARCH_KEY));
    if (saved && saved.version !== DK_SEARCH_VERSION) return { ...empty, query: saved.query || '' };
    if (saved) return { ...empty, ...saved, error: saved.running ? 'La consulta se interrumpió al recargar. Puedes volver a buscar.' : saved.error };
  } catch (_) { /* The panel also works with browser storage disabled. */ }
  return empty;
}

function persistDkSearch() {
  try {
    sessionStorage.setItem(DK_SEARCH_KEY, JSON.stringify({ ...CZ.search, version: DK_SEARCH_VERSION, running: !!CZ.running }));
  } catch (_) { /* Keep the current search in memory. */ }
}

async function renderCazador() {
  const [list, cfg, dropkiller] = await Promise.all([api('/api/candidatos'), api('/api/ajustes'), api('/api/dropkiller/estado')]);
  CZ.list = list; CZ.cfg = cfg; CZ.discovery = dropkiller;
  $('#cazador').innerHTML = `
    <div class="view-head"><div><h2>Búsqueda de productos</h2><div class="sub">Explora el catálogo de Dropkiller por nicho, temporada o nombre.</div></div>
    </div>
    <div class="row gap wrap product-search-tabs">
      <button class="btn" id="czCatalogTab" aria-pressed="true">Catálogo</button>
      <button class="btn" id="czSavedTab" aria-pressed="false">Guardados</button>
    </div>
    <div id="czDropkiller"></div>
    <section id="czLibrary" class="hidden">
      <button class="btn primary" id="czNew">${ic('plus', 14)} Agregar producto</button>
      <div id="czSaved"></div>
      <div id="czRules"></div>
    </section>`;
  function showLibrary(show) {
    CZ.library = show;
    window.panelAssistant?.clearProduct();
    $('#czLibrary').classList.toggle('hidden', !show);
    $('#czDropkiller').classList.toggle('hidden', show);
    $('#czCatalogTab').setAttribute('aria-pressed', String(!show));
    $('#czSavedTab').setAttribute('aria-pressed', String(show));
  }
  $('#czCatalogTab').onclick = () => showLibrary(false);
  $('#czSavedTab').onclick = () => showLibrary(true);
  showLibrary(CZ.library);
  $('#czNew').onclick = () => openCandidate(null);
  drawSavedCandidates();
  drawDropkiller(dropkiller.conectado);
  if (dropkiller.conectado && !CZ.search.result && !CZ.search.error) runDkSearch(false);
  drawCzRules();
}

function drawSavedCandidates() {
  const saved = $('#czSaved');
  if (!saved) return;
  const live = CZ.list.filter((c) => c.estado !== 'descartado');
  const emerging = live.filter((c) => c.veredicto?.emergente);
  const evaluated = live.filter((c) => !c.veredicto?.emergente);
  const off = CZ.list.filter((c) => c.estado === 'descartado');
  saved.innerHTML = `<div class="section-title">Productos guardados</div>
    ${evaluated.length ? `<div class="cards">${evaluated.map(czCard).join('')}</div>` : ''}
    ${emerging.length ? `<div class="section-title">Oportunidades emergentes</div><div class="cards">${emerging.map(czCard).join('')}</div>` : ''}
    ${live.length ? '' : '<div class="card"><div class="empty">Guarda un producto del catálogo para evaluarlo o generar su landing.</div></div>'}
    ${off.length ? `<div class="section-title">Descartados</div><div class="cards">${off.map(czCard).join('')}</div>` : ''}`;
  $$('.czcard', saved).forEach((el) => {
    const candidate = CZ.list.find((c) => String(c.id) === el.dataset.id);
    $('[data-evaluate]', el).onclick = () => openCandidate(candidate);
    const photo = $('[data-edit-photo]', el);
    if (photo) photo.onclick = () => openCandidate(candidate);
    const stats = $('[data-saved-stats]', el);
    if (stats) stats.onclick = (event) => {
      event.stopPropagation();
      openDkStats(candidate);
    };
    $('[data-material]', el).onclick = (event) => openCandidateMedia(candidate, event.currentTarget);
    const landing = $('[data-landing]', el);
    if (landing) landing.onclick = (event) => {
      event.stopPropagation();
      openResearchLanding(candidate, landing);
    };
  });
}

function dkFilterOptions(options, selected, emptyLabel) {
  const months = ['ene', 'feb', 'mar', 'abr', 'may', 'jun', 'jul', 'ago', 'sep', 'oct', 'nov', 'dic'];
  return '<option value="">' + esc(emptyLabel) + '</option>' + (options || []).map((option) =>
    `<option value="${esc(option.id)}" ${option.id === selected ? 'selected' : ''}>${esc(option.nombre)}${option.meses?.length ? ' · ' + esc(option.meses.map(m => months[m - 1]).filter(Boolean).join(', ')) : ''}${option.en_ventana ? ' · actual' : ''}</option>`).join('');
}

function matchesDkSearch(result) {
  return result?.query === CZ.search.query.trim() &&
    (result.nicho || '') === (CZ.search.nicho || '') &&
    (result.temporada || '') === (CZ.search.temporada || '');
}

function drawDropkiller(connected) {
  const panel = $('#czDropkiller');
  panel.innerHTML = `<div class="card">
    ${connected ? `<form id="dkSearch" class="product-search-toolbar">
      <label class="field"><span>Qué quieres buscar</span><input id="dkQuery" type="search" maxlength="120" value="${esc(CZ.search.query)}" placeholder="Ej. Navidad, Halloween o lámpara portátil"></label>
      <button class="btn primary" type="submit" id="dkFind">Buscar</button>
      <button class="btn" type="button" id="dkRank">Ver ranking</button>
      </form><details class="product-search-connection" ${CZ.search.nicho || CZ.search.temporada ? 'open' : ''}>
        <summary>Filtros por nicho y temporada</summary>
        <div class="row gap wrap">
          <label class="field"><span>Nicho</span><select id="dkNiche">${dkFilterOptions(CZ.discovery?.nichos, CZ.search.nicho, 'Todos los nichos')}</select></label>
          <label class="field"><span>Temporada</span><select id="dkSeason">${dkFilterOptions(CZ.discovery?.temporadas, CZ.search.temporada, 'Todas las temporadas')}</select></label>
        </div>
        <p class="small muted">Calendario orientativo de Colombia. Los filtros reconocen coincidencias en títulos y etiquetas; no predicen ventas.</p>
      </details>
      <div id="dkResults" aria-live="polite"></div>
      <details class="product-search-connection"><summary>Conexión con Dropkiller</summary>` : '<b>Dropkiller</b><p class="small muted">Conecta tu cuenta Advanced para ver el catálogo de Dropi Colombia.</p>'}
    <div class="row gap wrap">
      <button class="btn ${connected ? '' : 'primary'}" id="dkConnect">${connected ? 'Volver a conectar' : 'Conectar con Dropkiller'}</button>
      ${connected ? '<button class="btn" id="dkTest">Probar conexión</button><button class="btn" id="dkDisconnect">Desconectar</button>' : ''}</div>
    ${connected ? '</details>' : ''}
  </div>`;

  const run = (selector, action) => {
    const button = $(selector, panel);
    if (button) button.onclick = () => busy(button, async () => {
      try { await action(); } catch (err) { toast(err.message, true); }
    });
  };
  run('#dkConnect', async () => {
    const result = await post('/api/dropkiller/conectar');
    window.location.assign(result.url);
  });
  run('#dkTest', async () => {
    await post('/api/dropkiller/probar');
    toast('Dropkiller respondió correctamente.');
  });
  run('#dkDisconnect', async () => {
    await post('/api/dropkiller/desconectar');
    CZ.running = null;
    CZ.search = { query: '', nicho: '', temporada: '', result: null, error: '' };
    persistDkSearch();
    drawDropkiller(false);
  });
  const form = $('#dkSearch', panel);
  if (!form) return;
  $('#dkQuery', panel).oninput = (event) => {
    CZ.search.query = event.target.value;
    persistDkSearch();
    updateRankButton();
  };
  for (const [key, id] of [['nicho', '#dkNiche'], ['temporada', '#dkSeason']]) {
    $(id, panel).onchange = (event) => {
      CZ.search[key] = event.target.value;
      persistDkSearch();
      updateRankButton();
    };
  }
  form.onsubmit = (event) => {
    event.preventDefault();
    runDkSearch(false);
  };
  $('#dkRank', panel).onclick = () => runDkSearch(!CZ.search.result?.suggest ||
    !matchesDkSearch(CZ.search.result));
  drawDkResults();
}

function updateRankButton() {
  const result = CZ.search.result;
  $('#dkRank').textContent = result?.suggest && matchesDkSearch(result)
    ? 'Volver al catálogo' : 'Ver ranking';
}

async function runDkSearch(suggest, append = false) {
  if (CZ.running) return;
  const previous = CZ.search.result;
  const request = { suggest, query: append ? previous.query : CZ.search.query.trim(),
    nicho: (append ? previous.nicho : CZ.search.nicho) || '',
    temporada: (append ? previous.temporada : CZ.search.temporada) || '' };
  CZ.running = request;
  CZ.search.error = '';
  persistDkSearch();
  drawDkResults();
  try {
    const response = suggest
      ? await post('/api/dropkiller/propuestas', { busqueda: request.query, catalogo: true, nicho: request.nicho, temporada: request.temporada })
      : await post('/api/dropkiller/catalogo', {
        busqueda: append ? previous.termino : request.query,
        cursor: append ? previous.cursor_siguiente : '', nicho: request.nicho, temporada: request.temporada,
      });
    if (CZ.running !== request) return;
    const oldProducts = append ? previous.productos : [];
    const seen = new Set(oldProducts.map((p) => p.investigacion?.clave));
    const next = (response.productos || []).filter((p) => !seen.has(p.investigacion?.clave));
    CZ.search.result = { ...request, ...response, productos: [...oldProducts, ...next],
      total: response.total ?? (append ? previous.total : undefined),
      revisados: (append ? previous.revisados || 0 : 0) + (response.revisados || 0),
      more: !suggest && !!response.cursor_siguiente };
  } catch (err) {
    if (CZ.running === request) CZ.search.error = err.message;
  } finally {
    if (CZ.running === request) {
      CZ.running = null;
      persistDkSearch();
      drawDkResults();
    }
  }
}

function drawDkResults() {
  const results = $('#dkResults');
  if (!results) return;
  $('#dkFind').disabled = $('#dkRank').disabled = !!CZ.running;
  updateRankButton();
  const progress = CZ.running ? `<p class="small muted"><span class="spin"></span> ${CZ.running.suggest ? 'Buscando candidatos y verificando sus datos…' : 'Buscando en Dropkiller…'}</p>` : '';
  const error = CZ.search.error ? `<p class="small">${esc(CZ.search.error)}</p>` : '';
  const result = CZ.search.result;
  if (!result) {
    results.innerHTML = progress + error;
    return;
  }
  const products = result.productos || [];
  const ranked = result.suggest ? products.filter((p) => p.puesto > 0).length : 0;
  const subject = result.query ? ` para «${result.query}»` : ' de Dropi Colombia';
  const filterLabels = [CZ.discovery?.nichos?.find(o => o.id === result.nicho)?.nombre, CZ.discovery?.temporadas?.find(o => o.id === result.temporada)?.nombre].filter(Boolean);
  const filtered = filterLabels.length > 0;
  const filterSummary = filtered ? `<p class="small muted">${esc(filterLabels.join(' · '))}. ${!result.suggest ? `Coincidencias de ${result.revisados || 0} productos revisados.${result.more ? ' Puedes revisar otras páginas.' : ''} ` : 'Ranking de una muestra del catálogo. '}La pertinencia temática no mide la demanda.</p>` : '';
  const title = result.suggest ? `Ranking${subject} · ${ranked} clasificados de ${products.length} revisados`
    : result.total > 0 ? `${products.length} de ${result.total.toLocaleString('es-CO')} resultados${subject}`
    : `${products.length} ${products.length === 1 ? 'resultado' : 'resultados'}${result.query ? subject : ' de Dropkiller'}`;
  const analysis = result.analisis ? `<p class="small"><b>Análisis de la IA</b><br>${esc(result.analisis)}</p>` : '';
  const message = result.aviso ? `<p class="small muted">${esc(result.aviso)}</p>` : '';
  const partial = result.resultados_parciales ? '<p class="small muted">Quedan coincidencias por revisar en el catálogo.</p>' : '';
  const summary = `<div class="section-title">${CZ.running || CZ.search.error ? 'Última búsqueda · ' : ''}${esc(title)}</div>
    ${result.suggest ? '<button class="btn" type="button" id="dkExplain">Preguntar por el ranking</button>' : ''}`;
  const catalogNote = !result.suggest && result.query && products.length
    ? `<p class="small muted">${result.termino !== result.query ? 'Consulta ampliada a «' + esc(result.termino) + '». ' : ''}Ventas de 7 días según Dropkiller. Las cifras pueden ser estimadas.</p>` : '';
  results.innerHTML = progress + error + summary + filterSummary + catalogNote + partial + analysis + message + (products.length
    ? `<div class="dk-grid">${products.map((product, index) => researchCard(product, index, result.suggest, result.min_ventas_7d)).join('')}</div>`
    : '<p class="small muted">No hubo coincidencias. Prueba con otro nicho o un término más específico.</p>') +
    (result.more ? '<button class="btn product-search-connection" id="dkMore">Cargar más productos</button>' : '');
  const more = $('#dkMore', results);
  if (more) {
    more.disabled = !!CZ.running;
    more.onclick = () => runDkSearch(false, true);
  }
  const explain = $('#dkExplain', results);
  if (explain) explain.onclick = () => panelAssistant.open('¿Qué explica las primeras posiciones de este ranking?');
  window.panelAssistant?.refresh();
  $$('[data-dk-stats]', results).forEach((button) => {
    button.onclick = () => openDkStats(products[Number(button.dataset.dkStats)]);
  });
  $$('[data-dk-result]', results).forEach((button) => {
    button.onclick = () => {
      const product = products[Number(button.dataset.dkResult)];
      openCandidate(product.por_confirmar ? {
        nombre: product.nombre, enlace: product.enlace, fuente: product.fuente, investigacion: product.investigacion,
        notas: 'Coincidencia de Dropkiller. Confirma país, proveedor y datos en Dropi Colombia.',
        stock: -1, ventas_7d: -1, anunciantes: -1, estado: 'nuevo'
      } : product);
    };
  });
  $$('[data-dk-save]', results).forEach((button) => {
    const product = products[Number(button.dataset.dkSave)];
    const key = product.investigacion?.clave;
    const saved = key && CZ.list.some((candidate) => candidate.investigacion?.clave === key);
    button.disabled = saved || CZ.saving.has(key);
    if (saved) button.textContent = 'Guardado';
    button.onclick = async () => {
      CZ.saving.add(key);
      await busy(button, async () => {
        try {
          const candidate = await post('/api/candidatos', product);
          CZ.list = [candidate, ...CZ.list.filter((item) => item.id !== candidate.id)];
          drawSavedCandidates();
        } catch (err) { toast(err.message, true); }
      });
      CZ.saving.delete(key);
      drawDkResults();
    };
  });
}

function researchCard(product, index, suggest, minSales) {
  const r = product.investigacion || {};
  let tagged = 'Dropi Colombia';
  if (product.por_confirmar) tagged = 'Origen pendiente de verificar';
  else if (product.stock === 0) tagged = 'Agotado';
  else if (product.puesto) tagged = `#${product.puesto} · ${r.puntaje || 0}/100`;
  else if (suggest) {
    if (product.ventas_7d == null || product.ventas_7d < 0) tagged = 'Sin dato de ventas semanales';
    else if (product.ventas_7d < minSales) tagged = `${product.ventas_7d} de ${minSales} ventas mínimas en 7 días`;
    else tagged = 'Fuera del ranking';
  }
  const number = (n) => n == null || n < 0 ? 'Sin dato' : Number(n).toLocaleString('es-CO');
  const metric = (name, value) => `<dt>${name}</dt><dd>${value}</dd>`;
  const meta = new URL('https://www.facebook.com/ads/library/');
  meta.search = new URLSearchParams({ active_status: 'active', ad_type: 'all', country: 'CO', q: product.nombre });
  const dropi = dropiLink(product);
  return `<article class="dk-product">
    <button type="button" class="dk-photo-button" data-dk-stats="${index}" aria-label="Ver estadísticas de ${esc(product.nombre)}">
      ${r.imagen ? `<img class="dk-photo" src="${esc(r.imagen)}" alt="" loading="lazy" referrerpolicy="no-referrer">` : '<span class="dk-photo dk-photo-empty">Foto no disponible</span>'}
    </button>
    <div class="dk-product-body"><span class="tag ${product.por_confirmar ? 'warn' : 'info'}">${tagged}</span><h3>${esc(product.nombre)}</h3>
    ${product.coincidencias_filtro?.length ? `<p class="small muted">Coincidencias: ${product.coincidencias_filtro.map(e => esc(e.nombre) + ' («' + esc(e.termino) + '»)').join(' · ')}</p>` : ''}
    ${product.etiquetas?.length ? `<div class="row gap wrap">${product.etiquetas.slice(0, 4).map((tag) => `<span class="tag">${esc(tag)}</span>`).join('')}</div>` : ''}
    ${product.por_confirmar ? '<p class="small muted">Puedes guardar el hallazgo y revisar el proveedor después.</p>' : `
      ${r.proveedor || r.ficha_dropi ? `<p class="small muted">${esc([r.proveedor, r.ficha_dropi ? 'Ficha verificada en Dropi' : ''].filter(Boolean).join(' · '))}</p>` : ''}
      <dl class="kv">${metric('Ventas en 7 días', number(product.ventas_7d))}
      ${metric('Ventas en 30 días', number(r.ventas_30d))}
      ${metric('Stock', number(product.stock))}
      ${metric('Costo proveedor', product.costo > 0 ? cop(product.costo) : 'Sin dato')}
      ${metric('Precio sugerido', product.precio_venta > 0 ? cop(product.precio_venta) : 'Sin dato')}
      ${r.flete_referencia ? metric('Flete a Medellín', cop(product.flete)) : ''}
      ${r.cpa_referencia != null ? metric('CPA objetivo por pedido', cop(r.cpa_referencia)) : ''}
      ${r.ganancia_estimada != null ? metric(`Ganancia por pedido con CPA de ${cop(r.cpa_simulado)}`, cop(r.ganancia_estimada)) : ''}
      </dl>
      ${r.evaluacion ? `<p class="small muted">${esc(r.evaluacion)}</p>` : ''}`}
    <div class="row gap wrap dk-actions">
      <button type="button" class="btn primary" data-dk-save="${index}">Guardar</button>
      <button type="button" class="btn" data-dk-stats="${index}">Detalles</button>
    </div><details class="product-search-connection"><summary>Más opciones</summary><div class="row gap wrap dk-actions">
      ${r.enlace_dropkiller ? dkLink(r.enlace_dropkiller) : ''}
      <button type="button" class="btn" data-dk-result="${index}">${product.por_confirmar ? 'Revisar datos' : 'Evaluar'}</button>
      ${dropi || (product.enlace && product.enlace !== r.enlace_dropkiller ? `<a class="btn" href="${esc(product.enlace)}" target="_blank" rel="noopener noreferrer">Ver ficha del proveedor</a>` : '')}
      ${!product.por_confirmar ? `<a class="btn" href="${esc(meta.href)}" target="_blank" rel="noopener noreferrer">Anuncios en Meta</a>` : ''}
    </div></details></div></article>`;
}

function dropiLink(product) {
  const id = String(product.por_confirmar ? '' : (product.dropi_product_id ?? '')).trim();
  const origin = 'https://app.dropi.co';
  const searchPath = '/dashboard/search';
  const button = (href) => `<a class="btn" href="${esc(href)}" target="_blank" rel="noopener noreferrer">Abrir en Dropi</a>`;
  try {
    const link = new URL(product.enlace);
    if (link.origin === origin && !link.username && !link.password) {
      const detailID = /^\/dashboard\/product-details\/(\d+)(?:\/|$)/.exec(link.pathname)?.[1];
      const searchID = link.pathname === searchPath && link.searchParams.get('search_type') === 'id'
        ? link.searchParams.get('search') : '';
      const linkedID = detailID || searchID;
      if (/^\d+$/.test(linkedID) && (!id || linkedID === id)) return button(link.href);
    }
  } catch (_) { /* Some saved products only have the Dropi ID. */ }
  if (!/^\d+$/.test(id)) return '';
  const link = new URL(searchPath, origin);
  link.search = new URLSearchParams({ search: id, search_type: 'id' });
  return button(link.href);
}

function dkLink(value) {
  try {
    const link = new URL(value);
    if (link.protocol === 'https:' && !link.username && !link.password && !link.port &&
        ['app.dropkiller.com', 'www.dropkiller.com', 'dropkiller.com'].includes(link.hostname)) {
      return `<a class="btn" href="${esc(link.href)}" target="_blank" rel="noopener noreferrer">Abrir ficha en Dropkiller</a>`;
    }
  } catch (_) { /* The catalog may omit the direct link. */ }
  return '';
}

function dkMetaLink(name) {
  const link = new URL('https://www.facebook.com/ads/library/');
  link.search = new URLSearchParams({ active_status: 'all', ad_type: 'all', country: 'CO', q: name });
  return link.href;
}

function dkVideoURL(value) {
  try {
    const url = new URL(value);
    if (url.protocol === 'https:' && !url.username && !url.password) return url.href;
  } catch (_) { /* Optional external media. */ }
  return '';
}

function dkBuyerAges(groups, num) {
  const ages = (groups || []).filter(({ compradores }) => Number.isSafeInteger(compradores) && compradores > 0);
  const total = ages.reduce((sum, age) => sum + age.compradores, 0);
  if (!total) return '<p class="small muted">Sin desglose de edad de los compradores.</p>';
  const colors = ['var(--brand-solid)', 'var(--ok-solid)', 'var(--info)', 'var(--warn)', 'var(--side-muted)'];
  let offset = 0;
  const segments = ages.map((age, index) => {
    const color = colors[index % colors.length];
    const start = offset / total * 100;
    offset += age.compradores;
    return { ...age, color, start, end: offset / total * 100 };
  });
  const gradient = segments.map(({ color, start, end }) => `${color} ${start}% ${end}%`).join(', ');
  return `<div class="dk-video-data"><h5>Edad de los compradores</h5>
    <div class="row gap2 wrap"><div class="dk-ages-donut" aria-hidden="true" style="background:conic-gradient(${gradient})"></div>
    <ul class="dk-ages-legend">${segments.map(({ color, rango, end, start }) => `<li><span style="background:${color}" aria-hidden="true"></span>${esc(rango)} · ${(end - start).toLocaleString('es-CO', { maximumFractionDigits: 1 })}%</li>`).join('')}</ul></div>
    <p class="small muted">${num(total)} compradores con edad registrada</p></div>`;
}

function dkSalesChart(history, num, title, limit) {
  const date = (day) => Date.parse(day.fecha + 'T00:00:00Z');
  const days = (history || []).filter((day) => Number.isFinite(date(day)) && Number.isSafeInteger(day.ventas) && day.ventas >= 0)
    .slice(0, limit).reverse();
  if (!days.length) return '';
  const max = Math.max(1, ...days.map((day) => day.ventas));
  const intervals = Math.min(3, max);
  const step = Math.ceil(max / intervals);
  const width = 360, left = 34, right = 349, top = 14, bottom = 132;
  const start = date(days[0]), end = date(days.at(-1));
  const yFor = (sales) => bottom - (bottom - top) * sales / (step * intervals);
  const dateLabel = new Intl.DateTimeFormat('es-CO', { day: 'numeric', month: 'short', year: 'numeric', timeZone: 'UTC' });
  const axisNumber = new Intl.NumberFormat('es-CO', { notation: 'compact', maximumFractionDigits: 1 });
  const points = days.map((day) => ({
    x: start === end ? (left + right) / 2 : left + (date(day) - start) * (right - left) / (end - start),
    y: yFor(day.ventas),
    date: dateLabel.format(date(day)), sales: num(day.ventas),
  }));
  // Horizontal tangents smooth the line without overshooting the sampled values.
  const curve = points.map(({ x, y }, index) => {
    if (!index) return `M${x} ${y}`;
    const previous = points[index - 1];
    const middle = (previous.x + x) / 2;
    return `C${middle} ${previous.y}, ${middle} ${y}, ${x} ${y}`;
  }).join(' ');
  const rows = Array.from({ length: intervals + 1 }, (_, i) => {
    const y = yFor(i * step);
    return `<path d="M${left} ${y}H${right}"/><text x="${left - 6}" y="${y}" text-anchor="end" dominant-baseline="middle">${esc(axisNumber.format(i * step))}</text>`;
  }).join('');
  return `<div class="dk-video-data"><h5>${title}</h5>
    <div class="dk-chart" data-dk-chart role="slider" tabindex="0"
      aria-label="${esc(title)}" aria-valuemin="1" aria-valuemax="${points.length}" aria-valuenow="${points.length}"
      aria-valuetext="${esc(points.at(-1).date)}, ${esc(points.at(-1).sales)} ventas">
      <svg viewBox="0 0 ${width} 146" aria-hidden="true" focusable="false">
        <g class="dk-chart-grid">${rows}
          ${points.map(({ x }) => `<path d="M${x} ${top}V${bottom}"/>`).join('')}
        </g>
        <path class="dk-chart-area" d="${curve} L${points.at(-1).x} ${bottom} H${points[0].x} Z"/>
        <path class="dk-chart-line" d="${curve}"/>
        <line class="dk-chart-guide" y1="${top}" y2="${bottom}" visibility="hidden"/>
        ${points.map(({ x, y, date, sales }) => `<circle class="dk-chart-point" cx="${x}" cy="${y}" r="2" data-date="${esc(date)}" data-sales="${esc(sales)}"/>`).join('')}
      </svg>
      <div class="dk-chart-tooltip" aria-hidden="true" hidden><span></span><strong></strong></div>
    </div>
    <div class="row small muted dk-chart-dates"><span>${esc(points[0].date)}</span><span class="spacer"></span>${start !== end ? `<span>${esc(points.at(-1).date)}</span>` : ''}</div></div>`;
}

function bindDkSalesChart(chart) {
  const svg = $('svg', chart);
  const guide = $('.dk-chart-guide', svg);
  const points = $$('.dk-chart-point', svg);
  const tooltip = $('.dk-chart-tooltip', chart);
  const { width, height } = svg.viewBox.baseVal;
  let index = points.length - 1;

  const show = (next) => {
    points[index].classList.remove('selected');
    index = next;
    const point = points[index];
    const x = point.getAttribute('cx');
    point.classList.add('selected');
    guide.setAttribute('x1', x);
    guide.setAttribute('x2', x);
    guide.setAttribute('visibility', 'visible');
    tooltip.style.setProperty('--dk-tooltip-x', Number(x) / width * 100 + '%');
    tooltip.style.setProperty('--dk-tooltip-y', Number(point.getAttribute('cy')) / height * 100 + '%');
    tooltip.classList.toggle('before-point', Number(x) > width / 2);
    const { date, sales } = point.dataset;
    $('span', tooltip).textContent = date;
    $('strong', tooltip).textContent = 'Ventas: ' + sales;
    tooltip.hidden = false;
    chart.setAttribute('aria-valuenow', index + 1);
    chart.setAttribute('aria-valuetext', `${date}, ${sales} ventas`);
  };
  const hide = () => {
    points[index].classList.remove('selected');
    guide.setAttribute('visibility', 'hidden');
    tooltip.hidden = true;
  };
  const inspect = (event) => {
    const bounds = svg.getBoundingClientRect();
    if (!bounds.width) return;
    const x = (event.clientX - bounds.left) * width / bounds.width;
    let nearest = 0;
    for (let i = 1; i < points.length; i++) {
      if (Math.abs(Number(points[i].getAttribute('cx')) - x) < Math.abs(Number(points[nearest].getAttribute('cx')) - x)) nearest = i;
    }
    if (nearest !== index || tooltip.hidden) show(nearest);
  };
  chart.addEventListener('pointermove', inspect);
  chart.addEventListener('pointerdown', inspect);
  chart.addEventListener('pointerleave', (event) => {
    if (event.pointerType !== 'touch') hide();
  });
  chart.addEventListener('pointercancel', hide);
  chart.addEventListener('focus', () => {
    if (tooltip.hidden) show(index);
  });
  chart.addEventListener('blur', hide);
  chart.addEventListener('keydown', (event) => {
    const next = { ArrowLeft: index - 1, ArrowDown: index - 1, ArrowRight: index + 1,
      ArrowUp: index + 1, Home: 0, End: points.length - 1 }[event.key];
    if (next === undefined) return;
    event.preventDefault();
    show(Math.min(points.length - 1, Math.max(0, next)));
  });
}

function dkVideoPanel(product, videos, num, loading, catalogNotice) {
  const verified = videos.some((video) => video.ventas_atribuidas > 0);
  const heading = verified ? 'Videos ganadores' : 'Videos y anuncios';
  if (loading) return `<h4>${heading}</h4><p class="small muted">Buscando videos de esta ficha…</p>`;
  const search = `<a class="btn" href="${esc(dkMetaLink(product.nombre))}" target="_blank" rel="noopener noreferrer">Buscar anuncios en Meta</a>`;
  if (!videos.length) return `<h4>${heading}</h4><p class="small muted">${catalogNotice
    ? 'No se pudieron consultar los videos de esta ficha.'
    : 'Dropkiller no devolvió videos que coincidan en Colombia.'}</p>${search}`;
  const card = (video) => {
    const source = dkVideoURL(video.video_url);
    const poster = dkVideoURL(video.miniatura);
    const link = dkVideoURL(video.enlace);
    const title = video.titulo || 'Video del producto';
    return `<article class="dk-video-card">
      <div class="dk-video-main">
        ${source ? `<video class="dk-video-media" controls playsinline preload="none" src="${esc(source)}"${poster ? ` poster="${esc(poster)}"` : ''} aria-label="${esc(title)}"></video>`
          : poster ? `<img class="dk-video-media" src="${esc(poster)}" alt="" loading="lazy" referrerpolicy="no-referrer">` : ''}
        <div><strong>${esc(title)}</strong>
        <div class="small ${video.ventas_atribuidas > 0 ? 'dk-video-sales' : 'muted'}">${video.ventas_atribuidas == null ? 'Sin datos de ventas atribuidas' : `${num(video.ventas_atribuidas)} ventas atribuidas`}</div>
        ${video.vistas != null ? `<div class="small muted">${num(video.vistas)} reproducciones</div>` : ''}
        ${video.dias_activo != null ? `<div class="small muted">${video.dias_activo === 0 ? 'Menos de un día activo' : `${num(video.dias_activo)} ${video.dias_activo === 1 ? 'día activo' : 'días activo'}`}</div>` : ''}
        ${video.coincidencia_por_nombre ? '<div class="small muted">Coincide por nombre · proveedor sin verificar</div>' : ''}
        ${video.angulo ? `<p class="small">Ángulo de venta · ${esc(video.angulo)}</p>` : ''}
        ${link ? `<a class="btn" href="${esc(link)}" target="_blank" rel="noopener noreferrer">Abrir anuncio</a>` : ''}</div>
      </div>
      ${source ? `<a class="btn small" href="${esc(source)}" target="_blank" rel="noopener noreferrer" download>Abrir archivo de video</a>` : ''}
      ${dkBuyerAges(video.edades, num)}
      ${dkSalesChart(video.historial, num, 'Ventas atribuidas por día', 7) || '<p class="small muted">Sin historial diario de ventas del video.</p>'}
    </article>`;
  };
  return `<h4>${heading}</h4>${card(videos[0])}
    ${videos.length > 1 ? `<details class="dk-more-videos"><summary>Ver más videos (${videos.length - 1})</summary>${videos.slice(1).map(card).join('')}</details>` : ''}
    ${search}`;
}

async function openDkStats(product) {
  const base = product.investigacion || {};
  const num = (n) => n == null || n < 0 ? 'Sin dato' : Number(n).toLocaleString('es-CO');
  const line = (label, value) => `<dt>${label}</dt><dd>${value}</dd>`;
  const draw = (el, fresh = {}, notice = '', loading = false) => {
    const r = { ...base, ...fresh.investigacion };
    const known = (newValue, original) => newValue != null && newValue >= 0 ? newValue : original;
    const latestCost = fresh.costo > 0 && (fresh.fuente_costo === 'Dropi' || !base.ficha_dropi || product.costo <= 0);
    const cost = latestCost ? fresh.costo : product.costo;
    const pending = !r.ficha_dropi && (fresh.investigacion
      ? !!fresh.por_confirmar && !!(product.por_confirmar || base.por_confirmar)
      : !!(product.por_confirmar || base.por_confirmar));
    const costSource = latestCost ? fresh.fuente_costo : base.ficha_dropi ? 'Dropi' : product.fuente_costo;
    const direct = dkLink(r.enlace_dropkiller);
    const link = direct || '<a class="btn" href="https://app.dropkiller.com/" target="_blank" rel="noopener noreferrer">Ir a Dropkiller</a>';
    const sales7d = known(fresh.ventas_7d, product.ventas_7d);
    const price = fresh.precio_venta > 0 ? fresh.precio_venta : product.precio_venta;
    if (!product.id && (cost !== product.costo || price !== product.precio_venta)) {
      delete r.cpa_referencia;
      delete r.cpa_simulado;
      delete r.ganancia_estimada;
      delete r.evaluacion;
    }
    window.panelAssistant?.product(product.id ? product : {
      ...product, ventas_7d: sales7d, stock: known(fresh.stock, product.stock),
      costo: cost, precio_venta: price, por_confirmar: pending, investigacion: r,
    }, product.id ? 'guardado' : 'catalogo');
    const sales = [['Ventas en 7 días', sales7d], ['Ventas en 30 días', r.ventas_30d], ['Ventas acumuladas', r.ventas_acumuladas]];
    el.innerHTML = `<div class="dk-detail-grid"><section>
      <h4>Estadísticas del producto</h4>
      <p class="small muted">${esc(notice || (pending ? 'Origen pendiente de verificar. Datos reportados por Dropkiller.' : 'Datos del catálogo y del historial disponible.'))}</p>
      ${fresh.aviso_catalogo ? `<p class="small muted">${esc(fresh.aviso_catalogo)}</p>` : ''}
      <dl class="dk-sales-summary">${sales.map(([label, value]) => `<div><dt>${label}</dt><dd>${num(value)}</dd></div>`).join('')}</dl>
      <dl class="kv">
        ${line('Stock', num(known(fresh.stock, product.stock)))}
        ${line('Costo proveedor', cost > 0 && (costSource || !pending) ? `${cop(cost)}${costSource ? ` <span class="small muted">· ${esc(costSource)}</span>` : ''}` : 'Sin dato')}
        ${product.id && product.precio_venta > 0 ? line('Precio guardado', cop(product.precio_venta)) : ''}
        ${price > 0 && (!product.id || fresh.precio_venta > 0) ? line('Precio sugerido del catálogo', cop(price)) : ''}
        ${r.proveedor ? line('Proveedor', esc(r.proveedor)) : ''}
        ${line('Anuncios en la muestra', num(r.anuncios_observados))}
        ${line('Máx. vistas de un anuncio observado', num(r.vistas_anuncio))}
        ${r.anuncio_activo_desde ? line('Anuncio activo más antiguo observado', esc(r.anuncio_activo_desde)) : ''}
      </dl>
      ${dkSalesChart(fresh.historial, num, 'Ventas del producto por día', 30)}
      ${fresh.historial?.length ? `<details open><summary>Historial diario</summary><div class="dk-history"><table><thead><tr><th>Fecha</th><th>Ventas</th><th>Stock</th><th>Precio</th></tr></thead>
        <tbody>${fresh.historial.map((day) => `<tr><td>${esc(day.fecha)}</td><td>${num(day.ventas)}</td><td>${num(day.stock)}</td><td>${num(day.precio)}</td></tr>`).join('')}</tbody>
      </table></div></details>` : ''}
      </section><section class="dk-detail-videos" aria-label="Videos y público">${dkVideoPanel(product, fresh.videos || [], num, loading, notice || fresh.aviso_catalogo)}</section></div>
      <div class="form-actions">${link}<button type="button" class="btn" data-ask-assistant>Preguntar a la IA</button><button type="button" class="btn" data-close>Cerrar</button></div>`;
    $('[data-close]', el).onclick = closeModal;
    const ask = $('[data-ask-assistant]', el);
    if (ask) ask.onclick = () => panelAssistant.open(product.puesto
      ? '¿Por qué este producto quedó en el puesto ' + product.puesto + '?'
      : '¿Qué potencial tiene este producto y qué debería verificar?');
    $$('[data-dk-chart]', el).forEach(bindDkSalesChart);
  };
  openModal(`<h3>${esc(product.nombre)}</h3><div id="dkStatsBody" aria-live="polite"></div>`, true);
  $('#modalBox').classList.add('dk-detail');
  const el = $('#dkStatsBody');
  const canQuery = base.dropkiller_id || product.dropi_product_id;
  draw(el, {}, canQuery ? 'Consultando estadísticas del producto…' : 'Esta ficha solo tiene las cifras disponibles en el catálogo.', Boolean(canQuery));
  if (canQuery) {
    try {
      const fresh = await post('/api/dropkiller/estadisticas', { dropkiller_id: base.dropkiller_id, dropi_product_id: product.dropi_product_id, nombre: product.nombre });
      if (el.isConnected && !$('#modal').classList.contains('hidden')) {
        draw(el, fresh);
      }
    } catch (err) {
      if (el.isConnected) draw(el, {}, err.message);
    }
  }
}

async function openCandidateMedia(candidate, button) {
  await busy(button, async () => {
    const route = '/api/candidatos/' + candidate.id + '/material';
    const meta = new URL('https://www.facebook.com/ads/library/');
    meta.search = new URLSearchParams({ active_status: 'active', ad_type: 'all', country: 'CO', q: candidate.nombre, search_type: 'keyword_unordered' });
    try {
      let items = await api(route);
      openModal(`<h3>Material de ${esc(candidate.nombre)}</h3>
        <p><a href="${esc(meta.href)}" target="_blank" rel="noopener noreferrer">Buscar anuncios activos en Meta</a></p>
        <form id="czMediaForm" class="row gap wrap">
          <label class="field"><span>Imagen o video (hasta 20 MB)</span><input name="archivo" type="file" accept="image/jpeg,image/png,image/webp,image/gif,video/mp4,video/webm" required></label>
          <button class="btn primary" type="submit">Agregar archivo</button>
        </form>
        <div id="czMediaList"></div>
        ${(candidate.investigacion?.dropkiller_id || candidate.dropi_product_id) ? '<details id="czMediaAds"><summary>Videos del producto en Dropkiller</summary><div aria-live="polite"></div></details>' : ''}
        <div class="form-actions"><button class="btn" data-close>Cerrar</button></div>`, true);
      const ads = $('#czMediaAds');
      if (ads) ads.addEventListener('toggle', async () => {
        if (!ads.open || ads.dataset.loaded) return;
        const result = $('div', ads);
        ads.dataset.loaded = 'true';
        result.textContent = 'Buscando videos…';
        try {
          const data = await post('/api/dropkiller/estadisticas', {
            dropkiller_id: candidate.investigacion?.dropkiller_id,
            dropi_product_id: candidate.dropi_product_id, nombre: candidate.nombre,
          });
          result.innerHTML = dkVideoPanel(candidate, data.videos || [], groupedInteger, false, data.aviso_catalogo);
        } catch (err) { delete ads.dataset.loaded; result.textContent = err.message; }
      });
      const form = $('#czMediaForm');
      const list = $('#czMediaList');
      function paint() {
        list.innerHTML = items.length ? items.map((item) => {
          const url = route + '/' + item.id;
          const visual = item.tipo.startsWith('image/') ? `<img src="${url}" alt="${esc(item.nombre)}" loading="lazy">` :
            `<video src="${url}" controls preload="metadata" aria-label="${esc(item.nombre)}"></video>`;
          return `<article class="card cz-media-item">${visual}<div>${esc(item.nombre)}</div>
            <div class="row gap wrap"><a class="btn" href="${url}?descargar" download>Descargar</a>
            <button type="button" class="btn danger" data-remove-media="${item.id}">Quitar</button></div></article>`;
        }).join('') : '<p class="muted">Aún no hay archivos guardados.</p>';
      }
      paint();
      list.onclick = (event) => {
        const remove = event.target.closest('[data-remove-media]');
        if (!remove || !confirm('¿Quitar este archivo del producto?')) return;
        busy(remove, async () => {
          try {
            await del(route + '/' + remove.dataset.removeMedia);
            items = items.filter((item) => String(item.id) !== remove.dataset.removeMedia);
            paint();
          } catch (err) { toast(err.message, true); }
        });
      };
      for (const [key, id] of [['nicho', '#dkNiche'], ['temporada', '#dkSeason']]) {
    $(id, panel).onchange = (event) => {
      CZ.search[key] = event.target.value;
      persistDkSearch();
      updateRankButton();
    };
  }
  form.onsubmit = (event) => {
        event.preventDefault();
        busy(form.querySelector('button'), async () => {
          try {
            const item = await api(route, { method: 'POST', body: new FormData(form) });
            items = [...items, item];
            form.reset();
            paint();
          } catch (err) { toast(err.message, true); }
        });
      };
    } catch (err) { toast(err.message, true); }
  });
}

async function openResearchLanding(candidate, button) {
  await busy(button, async () => {
    try {
      const route = `/api/candidatos/${candidate.id}/landing`;
      let result = candidate.tiene_landing ? await api(route) : null;
      const media = (await api(`/api/candidatos/${candidate.id}/material`)).filter((item) => item.tipo.startsWith('image/'));
      openModal(`<h3>Landing de ${esc(candidate.nombre)}</h3>
        <form id="czLandingForm">
          <label class="field"><span>WhatsApp comercial público (opcional)</span><input name="whatsapp" type="tel" placeholder="+57…" autocomplete="off" maxlength="16"><small>Escríbelo para incluir el botón de WhatsApp en el nuevo borrador.</small></label>
          <div class="fgrid">
            <label class="field"><span>Imagen principal</span><select name="image"><option value="0">Imagen del catálogo</option>${media.map((item) => `<option value="${item.id}">${esc(item.nombre)}</option>`).join('')}</select></label>
            <label class="field"><span>Plazo de entrega</span><input name="shipping" maxlength="250" placeholder="Ej. 2 a 4 días hábiles en Bogotá"></label>
            <label class="field"><span>Reseñas verificadas</span><textarea name="reviews" rows="2" maxlength="2400" placeholder="Una reseña por línea"></textarea></label>
            <label><input name="freeShipping" type="checkbox"> Envío gratis confirmado</label>
            <label><input name="cashOnDelivery" type="checkbox"> Pago al recibir disponible</label>
            <label><input name="popular" type="checkbox"> El paquete de 2 es el más elegido según tus pedidos</label>
            <label class="field"><span>Datos para comparar con la alternativa</span><textarea name="comparison" maxlength="500" rows="2"></textarea></label>
            <label class="field"><span>Carrito Shopify para 1 unidad</span><input name="shop1" type="url"></label>
            <label class="field"><span>Carrito Shopify para 2 unidades</span><input name="shop2" type="url"></label>
            <label class="field"><span>Carrito Shopify para 3 unidades</span><input name="shop3" type="url"></label>
          </div>
          <p class="small muted">Verifica que cada carrito de Shopify tenga el mismo precio que muestra la oferta.</p>
          <div class="form-actions"><button class="btn" type="submit" id="czLandingGenerate">${result ? 'Regenerar con datos actuales' : 'Generar borrador'}</button></div>
          <p class="small muted" id="czLandingStatus" aria-live="polite">${result ? 'Vista previa del borrador guardado. Regenera para aplicar cambios en precio o stock.' : ''}</p>
        </form>
        <iframe id="czLandingPreview" class="dk-landing-preview hidden" title="Vista previa de la landing" sandbox=""></iframe>
        <div class="form-actions"><button class="btn primary" id="czLandingDownload" disabled>Descargar HTML</button><button class="btn" id="czLandingShopify" disabled>Copiar contenido para Shopify</button><button class="btn" data-close>Cerrar</button></div>`, true);
      const form = $('#czLandingForm');
      const preview = $('#czLandingPreview');
      const download = $('#czLandingDownload');
      const status = $('#czLandingStatus');
      const copyShopify = $('#czLandingShopify');
      const options = result?.opciones || {};
      const fields = form.elements;
      fields.whatsapp.value = options.whatsapp_publico || '';
      fields.image.value = String(options.imagen_id || 0);
      if (!fields.image.value) fields.image.value = '0';
      fields.shipping.value = options.entrega || '';
      fields.reviews.value = options.resenas || '';
      fields.comparison.value = options.comparacion_datos || '';
      fields.freeShipping.checked = !!options.envio_gratis;
      fields.cashOnDelivery.checked = !!options.contraentrega;
      fields.popular.checked = !!options.dos_mas_elegido;
      [fields.shop1, fields.shop2, fields.shop3].forEach((field, i) => { field.value = options.shopify?.[i] || ''; });
      function showLanding() {
        preview.srcdoc = result.html;
        preview.classList.remove('hidden');
        download.disabled = false;
        copyShopify.disabled = false;
      }
      if (result) showLanding();
      for (const [key, id] of [['nicho', '#dkNiche'], ['temporada', '#dkSeason']]) {
    $(id, panel).onchange = (event) => {
      CZ.search[key] = event.target.value;
      persistDkSearch();
      updateRankButton();
    };
  }
  form.onsubmit = (event) => {
        event.preventDefault();
        if ($('#czLandingGenerate', form).disabled) return;
        busy($('#czLandingGenerate', form), async () => {
          status.textContent = 'Generando borrador…';
          try {
            const fields = form.elements;
            result = await post(route, {
              whatsapp_publico: fields.whatsapp.value.trim(), imagen_id: Number(fields.image.value),
              entrega: fields.shipping.value, resenas: fields.reviews.value,
              envio_gratis: fields.freeShipping.checked, contraentrega: fields.cashOnDelivery.checked,
              dos_mas_elegido: fields.popular.checked, comparacion_datos: fields.comparison.value,
              shopify: [fields.shop1.value, fields.shop2.value, fields.shop3.value],
            });
            candidate.tiene_landing = true;
            drawSavedCandidates();
            if (!form.isConnected) return;
            showLanding();
            status.textContent = 'Borrador actualizado con los datos guardados.';
          } catch (err) { status.textContent = err.message; }
        });
      };
      copyShopify.onclick = async () => {
        try {
          const content = new DOMParser().parseFromString(result.html, 'text/html').querySelector('main');
          if (!content) throw new Error('Regenera el borrador para exportarlo.');
          await navigator.clipboard.writeText(content.innerHTML);
          status.textContent = 'Contenido copiado. Pégalo en el editor HTML de tu página de Shopify.';
        } catch (err) { status.textContent = err.message; }
      };
      download.onclick = () => {
        if (!result) return;
        const url = URL.createObjectURL(new Blob([result.html], { type: 'text/html;charset=utf-8' }));
        const link = document.createElement('a');
        link.href = url;
        link.download = `landing-producto-${candidate.id}.html`;
        link.click();
        setTimeout(() => URL.revokeObjectURL(url), 1000);
      };
    } catch (err) {
      toast(err.message, true);
    }
  });
}

function czCard(c) {
  const v = c.veredicto || {}; const lv = LEVEL[v.nivel] || ['', v.titulo || ''];
  return `<div class="card pcard czcard ${c.estado === 'descartado' ? 'off' : ''}" data-id="${c.id}">
    <div class="top"><div><div class="nm">${esc(c.nombre)}</div><div class="sku">${c.dropi_product_id ? 'Dropi ' + esc(c.dropi_product_id) : 'Sin ID de Dropi'}${c.producto_sku ? ' · ya creado como ' + esc(c.producto_sku) : ''}</div></div>
      <div class="row gap wrap" style="justify-content:flex-end"><span class="tag ${lv[0]}">${esc(lv[1])}</span>${v.emergente ? '<span class="tag info">Emergente</span>' : ''}${c.estado === 'convertido' ? '<span class="tag info">Creado</span>' : ''}</div></div>
    ${c.investigacion?.imagen ? `<button type="button" class="dk-photo-button" data-edit-photo aria-label="Evaluar ${esc(c.nombre)}"><img class="dk-saved-photo" src="${esc(c.investigacion.imagen)}" alt="" loading="lazy" referrerpolicy="no-referrer"></button>` : ''}
    <div class="small muted">${esc(candidateStockText(c))}</div>
    ${v.nivel === 'faltan_datos' ? `<div class="small muted">${esc(v.resumen || '')}</div>` : `<dl class="kv">
      <dt>Antes de pauta y devoluciones</dt><dd>${cop(v.ganancia_si_entrega)}</dd>
      <dt>Máx. en anuncios por pedido</dt><dd><b>${cop(v.cpa_objetivo)}</b></dd>
      <dt>Ventas en 7 días</dt><dd>${c.ventas_7d >= 0 ? c.ventas_7d : '<span class="muted">sin dato</span>'}</dd>
      </dl>`}
    <div class="small muted">Anuncios activos registrados · ${c.anuncios_activos ?? 'Sin dato'}</div>
    <div class="row gap wrap dk-actions"><button type="button" class="btn primary" data-evaluate>Evaluar producto</button>
      ${dropiLink(c)}
      <button type="button" class="btn" data-material>Material</button>
      ${c.investigacion ? '<button type="button" class="btn" data-saved-stats>Estadísticas</button>' : ''}
      ${c.estado !== 'descartado' ? `<button type="button" class="btn" data-landing>${c.tiene_landing ? 'Ver landing' : 'Generar landing'}</button>` : ''}</div></div>`;
}

function candidateStockText(c) {
  const count = c.stock === 0 ? 'Agotado' : c.stock > 0 ? `${c.stock} unidades` : 'Sin dato de stock';
  if (c.consulta_stock === 'no_encontrado') return 'Ficha no encontrada en Dropi · Stock sin confirmar';
  if (c.consulta_stock === 'sin_confirmar') return c.stock >= 0 ? `Stock sin confirmar · Último dato: ${count.toLowerCase()}` : 'Dropi no confirmó el stock';
  return c.stock_consultado ? `${count} · Consultado ${fmtTime(c.stock_consultado)}` : count;
}

function drawCzRules() {
  const z = (CZ.cfg.negocio.cazador || {});
  $('#czRules').innerHTML = `<details class="card" style="margin-bottom:6px"><summary style="cursor:pointer;font-weight:600">Mis reglas para elegir productos</summary>
    <div class="fgrid" style="margin-top:12px">
      <label class="field"><span>Ventas mínimas en 7 días</span><input id="czMin" type="number" min="0" step="1" value="${z.min_ventas_7d || 50}"><small>Menos que esto = poca demanda.</small></label>
      <label class="field"><span>Mínimo para anuncios por pedido (COP)</span><input id="czCpa" type="text" data-cop-field inputmode="numeric" value="${groupedInteger(z.cpa_minimo || 15000)}"><small>Si después de costos y devoluciones queda menos que esto para publicidad, el producto no sirve.</small></label>
      <label class="field"><span>Máximo de vendedores anunciándolo</span><input id="czAds" type="number" min="0" step="1" value="${z.max_anunciantes || 0}"><small>0 = no revisar. Más que esto = producto saturado.</small></label>
    </div><div class="form-actions"><span class="spacer"></span><button class="btn primary" id="czRulesSave">Guardar reglas</button></div>
    <div class="small muted">Las devoluciones esperadas, el margen de seguridad y la confirmación se cambian en <a href="#ajustes">Ajustes</a>.</div></details>`;
  $('#czRulesSave').onclick = (ev) => busy(ev.currentTarget, async () => {
    try {
      const nz = { min_ventas_7d: Math.max(0, parseInt($('#czMin').value, 10) || 0), cpa_minimo: Math.max(0, numOrNull($('#czCpa').value.replaceAll('.', '')) || 0), max_anunciantes: Math.max(0, parseInt($('#czAds').value, 10) || 0) };
      await put('/api/ajustes/negocio', { cazador: nz });
      toast('Listo. Tus reglas ya se usan para juzgar los productos.');
      renderCazador();
    } catch (err) { toast(err.message, true); }
  });
}

const numOrNull = (v) => { v = String(v ?? '').trim(); return v === '' ? null : Number(v); };

function openCandidate(c) {
  const isNew = !c?.id; c = c || { nombre: '', dropi_product_id: '', costo: 0, precio_venta: 0, flete: 0, stock: -1, ventas_7d: -1, anunciantes: -1, enlace: '', notas: '', estado: 'nuevo' };
  const known = (v) => (v >= 0 ? v : '');
  const inp = (name, label, val, help, o = {}) => `<label class="field${o.full ? ' full' : ''}"><span>${label}</span><input data-k="${name}" type="${o.cop ? 'text' : o.type || 'number'}" ${o.cop ? 'data-cop-field inputmode="numeric"' : 'min="0" step="1"'} value="${esc(o.cop ? groupedInteger(val ?? '') : val ?? '')}" ${o.ph ? `placeholder="${esc(o.ph)}"` : ''}><small>${help}</small></label>`;
  openModal(`<h3>${isNew ? 'Agregar producto' : 'Producto: ' + esc(c.nombre)}</h3>
    <div class="fgrid">
      ${inp('nombre', 'Nombre', c.nombre, 'Como lo llamas tú.', { type: 'text', full: true })}
      <label class="field"><span>ID del producto en Dropi</span><div class="inline"><input data-k="dropi_product_id" value="${esc(c.dropi_product_id)}"><button class="btn" type="button" id="czPull" ${isNew ? 'disabled title="Guarda primero"' : ''}>${ic('refresh', 14)} Traer de Dropi</button></div><small>Opcional. Con Dropi conectado, trae costo y stock reales.</small></label>
      ${inp('enlace', 'Enlace (opcional)', c.enlace, 'Dónde lo viste.', { type: 'text' })}
      ${inp('costo', 'Costo del proveedor (COP)', c.costo || '', 'Lo que te cobra Dropi por unidad.', { cop: true })}
      ${inp('precio_venta', 'Precio al que lo venderías (COP)', c.precio_venta || '', 'Lo que pagaría el cliente.', { cop: true })}
      ${inp('flete', 'Flete para la evaluación (COP)', c.flete || '', 'Escribe tu estimado o usa una tarifa de Dropi.', { cop: true })}
      ${inp('stock', 'Stock del proveedor', known(c.stock), 'Unidades disponibles en Dropi. Vacío = no lo sé.')}
      ${inp('ventas_7d', 'Ventas en los últimos 7 días', known(c.ventas_7d), 'Lo muestra DropKiller bajo el producto en Dropi. Vacío = no lo sé.')}
      ${inp('anunciantes', 'Vendedores que lo anuncian', known(c.anunciantes), 'Lo ves en la biblioteca de anuncios de Meta. Vacío = no lo sé.')}
      ${inp('anuncios_activos', 'Anuncios activos', c.anuncios_activos ?? '', 'Cuenta los anuncios activos del producto en Meta. Vacío = sin verificar.')}
      <label class="field full"><span>Notas</span><textarea data-k="notas" rows="2" style="width:100%">${esc(c.notas)}</textarea></label>
    </div>
    <section class="cz-tools" aria-label="Flete y stock">
      <details><summary>Cotizar envío con Dropi</summary><div class="cz-quote">
        <label class="field"><span>Departamento</span><input id="czQuoteDept" value="Antioquia"></label>
        <label class="field"><span>Ciudad</span><input id="czQuoteCity" value="Medellín"></label>
        <button type="button" class="btn" id="czQuote">Cotizar flete</button>
      </div><div class="small muted" id="czQuoteInfo" aria-live="polite">${c.investigacion?.flete_referencia ? `Referencia del catálogo: ${esc(c.investigacion.flete_referencia)}.` : 'Consulta para una unidad con pago contra entrega.'}</div></details>
      <div class="row gap wrap"><span id="czStockInfo" class="small muted" aria-live="polite">${esc(candidateStockText(c))}</span>${!isNew && c.dropi_product_id && c.estado !== 'descartado' ? '<button type="button" class="btn" id="czStock">Actualizar stock</button>' : ''}</div>
    </section>
    <div id="czVerdict"></div>
    <div class="form-actions"><button class="btn primary" id="czSave">Guardar</button>
      <button class="btn" id="czAskLaia" type="button">${ic('message', 14)} Preguntar a Laia</button>
      ${!isNew && !c.producto_sku ? `<button class="btn" id="czMake">${ic('tag', 14)} Crear ficha de producto</button>` : ''}
      ${!isNew && c.estado !== 'descartado' ? '<button class="btn" id="czDrop">Descartar</button>' : ''}
      ${!isNew && c.estado === 'descartado' ? '<button class="btn" id="czBack">Volver a evaluarlo</button>' : ''}
      ${!isNew ? '<button class="btn danger" id="czDel">Borrar</button>' : ''}<button class="btn" data-close>Cerrar</button></div>`, true);
  const box = $('#modalBox');
  box.classList.add('cz-editor');
  const stockField = $('[data-k="stock"]', box);
  const idField = $('[data-k="dropi_product_id"]', box);
  function syncStockField() {
    stockField.readOnly = Boolean(c.stock_consultado && idField.value.trim() === c.dropi_product_id);
    $('small', stockField.parentElement).textContent = stockField.readOnly
      ? 'Último dato registrado. Usa Actualizar stock para consultarlo en Dropi.'
      : 'Unidades disponibles en Dropi. Vacío = no lo sé.';
  }
  syncStockField();
  idField.addEventListener('input', syncStockField);
  const read = () => {
    const o = {}; $$('[data-k]', box).forEach((e) => { o[e.dataset.k] = e.dataset.k.match(/^(nombre|dropi_product_id|enlace|notas)$/) ? e.value : numOrNull(e.matches('[data-cop-field]') ? e.value.replaceAll('.', '') : e.value); });
    o.costo = o.costo || 0; o.precio_venta = o.precio_venta || 0; o.flete = o.flete || 0; o.estado = c.estado;
    return { ...o, fuente: c.fuente, investigacion: isNew ? c.investigacion : undefined };
  };
  const paint = (d) => {
    const v = d.veredicto; const lv = LEVEL[v.nivel] || ['', v.titulo];
    const estimate = v.estimacion_economica;
    const amount = (label, value) => `<div class="cuenta-row"><span class="l">${label}</span><span class="v">${cop(value)}</span></div>`;
    $('#czVerdict', box).innerHTML = `<div class="card" style="margin-top:14px"><div class="row gap"><b>Veredicto</b><span class="tag ${lv[0]}">${esc(v.titulo)}</span></div>
      <div class="small" style="margin:6px 0 10px">${esc(v.resumen)}</div>
      ${estimate ? `<div class="cuenta"><div class="cuenta-title">Cuenta estimada por pedido</div>
        ${amount('Subtotal si se entrega, antes de pauta', v.ganancia_si_entrega)}
        ${amount('Ajuste por devoluciones (' + pct(estimate.tasa_devolucion) + ')', estimate.ajuste_por_devoluciones_cop)}
        ${amount('Publicidad simulada', -estimate.cpa_simulado_cop)}
        ${amount('Ganancia esperada', estimate.ganancia_esperada_cop)}
      </div>` : ''}
      ${v.precio_minimo_viable ? `<div class="cz-minimum"><div><b>Mínimo con tus costos: ${cop(v.precio_minimo_viable)}</b><div class="small muted">Umbral para publicidad y devoluciones según tus ajustes. La demanda y el stock se revisan aparte.</div></div><button type="button" class="btn" id="czUseMinimum">Usar precio</button></div>` : ''}
      ${(v.revision || []).map((k) => `<div class="cz-verdict-check small"><span class="tag ${k.estado === 'unknown' ? 'info' : k.estado}">${esc(k.nombre)}</span><span>${esc(k.detalle)}</span></div>`).join('')}</div>`;
    const use = $('#czUseMinimum', box);
    if (use) use.onclick = () => { $('[data-k="precio_venta"]', box).value = groupedInteger(v.precio_minimo_viable); calc(); };
  };
  const editor = $('#czVerdict', box);
  const shareEditor = (data, verdict, evaluate) => window.panelAssistant?.product({
    ...c, ...data, investigacion: c.investigacion, veredicto: verdict,
  }, 'editor', evaluate);
  let revision = 0;
  const calc = () => {
    const current = ++revision;
    const data = read();
    editor.textContent = 'Calculando con los datos del editor…';
    clearTimeout(CZ.timer);
    let calculation;
    const evaluate = () => {
      calculation ??= post('/api/candidatos/calcular', data).then((result) => {
        if (current === revision && editor.isConnected && !$('#modal').classList.contains('hidden')) {
          paint(result);
          shareEditor(data, result.veredicto);
        }
        return result.veredicto;
      }).catch((err) => {
        if (current === revision && editor.isConnected) editor.textContent = err.message;
      });
      return calculation;
    };
    shareEditor(data, undefined, evaluate);
    CZ.timer = setTimeout(evaluate, 200);
  };
  $$('[data-k]', box).forEach((e) => e.addEventListener('input', calc));
  $('#czAskLaia', box).onclick = () => window.panelAssistant?.open('Explícame el veredicto y la cuenta con el precio que tengo en el editor.');
  calc();
  const save = async () => (isNew ? post('/api/candidatos', read()) : put('/api/candidatos/' + c.id, read()));
  $('#czQuote', box).onclick = (ev) => busy(ev.currentTarget, async () => {
    const info = $('#czQuoteInfo', box);
    const data = read();
    const dept = $('#czQuoteDept', box).value.trim();
    const city = $('#czQuoteCity', box).value.trim();
    const freight = $('[data-k="flete"]', box);
    const previousFreight = freight.value;
    try {
      info.textContent = 'Consultando Dropi…';
      const quote = await post('/api/candidatos/cotizar', { dropi_product_id: data.dropi_product_id, precio_venta: data.precio_venta, departamento: dept, ciudad: city });
      if (!info.isConnected) return;
      const current = read();
      if (current.dropi_product_id !== data.dropi_product_id || current.precio_venta !== data.precio_venta || freight.value !== previousFreight ||
          $('#czQuoteDept', box).value.trim() !== dept || $('#czQuoteCity', box).value.trim() !== city) {
        info.textContent = 'Cambiaste los datos. Vuelve a cotizar para aplicarlos.';
        return;
      }
      freight.value = groupedInteger(quote.flete);
      info.textContent = `${quote.transportadora || 'Dropi'} · ${city} · ${cop(quote.flete)} con recaudo de ${cop(data.precio_venta)}.`;
      calc();
    } catch (err) { info.textContent = err.message; }
  });
  const stockButton = $('#czStock', box);
  if (stockButton) stockButton.onclick = () => busy(stockButton, async () => {
    const info = $('#czStockInfo', box);
    if (read().dropi_product_id.trim() !== c.dropi_product_id) { info.textContent = 'Guarda el nuevo ID antes de consultar.'; return; }
    try {
      const result = await post(`/api/candidatos/${c.id}/stock`);
      if (!info.isConnected) return;
      CZ.list = CZ.list.map((item) => item.id === result.id ? result : item);
      if (CZ.library) drawSavedCandidates();
      if (read().dropi_product_id.trim() !== c.dropi_product_id) { info.textContent = 'Guarda el nuevo ID antes de consultar.'; return; }
      info.textContent = candidateStockText(result);
      c.stock_consultado = result.stock_consultado;
      stockField.value = known(result.stock);
      syncStockField();
      calc();
    } catch (err) { info.textContent = err.message; }
  });
  const act = (sel, fn, msg) => { const b = $(sel, box); if (b) b.onclick = () => busy(b, async () => { try { await fn(); if (msg) toast(msg); closeModal(); renderCazador(); } catch (err) { toast(err.message, true); } }); };
  act('#czSave', save, 'Guardado.');
  act('#czDel', async () => { if (!confirm('¿Borrar este producto de la lista? No se puede deshacer.')) throw new Error('Cancelado'); await del('/api/candidatos/' + c.id); }, 'Borrado.');
  act('#czDrop', async () => { await put('/api/candidatos/' + c.id, { ...read(), estado: 'descartado' }); }, 'Descartado.');
  act('#czBack', async () => { await put('/api/candidatos/' + c.id, { ...read(), estado: 'nuevo' }); }, 'Listo, vuelve a la lista.');
  act('#czMake', async () => {
    await save();
    const r = await post(`/api/candidatos/${c.id}/crear-producto`);
    toast(r.aviso_ficha ? `Ficha creada. ${r.aviso_ficha}` : 'Ficha creada. Revísala en Productos antes de activarla.', !!r.aviso_ficha);
  });
  const pull = $('#czPull', box);
  if (pull) pull.onclick = () => busy(pull, async () => {
    try { await save(); const result = await post(`/api/candidatos/${c.id}/traer-dropi`); if (editor.isConnected) openCandidate(result); toast('Ficha actualizada desde Dropi.'); } catch (err) { toast(err.message, true); }
  });
}

function showSavedCandidates() {
  CZ.library = true;
  if (location.hash === '#cazador') renderCazador();
  else location.hash = 'cazador';
}

Object.assign(window, { renderCazador, showSavedCandidates });
