import { h, $, api, act, router, live, badge, empty, figs, table, num, ms, bytes, chart } from './base.js';

const CIRCUIT = { closed: ['Fechado', 'ok'], half_open: ['Em teste', 'warn'], open: ['Aberto', 'bad'] };
const STRATEGY = { round_robin: 'round-robin', least_connections: 'menos conexões' };
const EVERY = 2000, KEEP = 150;

// Histórico de tráfego no navegador: o gateway só expõe contadores acumulados.
const history = []; // [{t, req, fail}]
let prev;
async function status(signal) {
  const s = await api('/_status', { signal });
  const t = Date.now(), sum = k => s.routes.reduce((a, r) => a + r[k], 0), cur = { t, req: sum('requests'), fail: sum('failures') };
  if (prev && t - prev.t >= EVERY / 2) {
    const dt = (t - prev.t) / 1000;
    // Recarregar a configuração zera os contadores: a queda não vira taxa negativa.
    history.push({ t, req: cur.req >= prev.req ? (cur.req - prev.req) / dt : null, fail: cur.fail >= prev.fail ? (cur.fail - prev.fail) / dt : null });
    if (history.length > KEEP) history.shift();
    prev = cur;
  }
  prev ??= cur;
  return s;
}

function routesView(page, ctx) {
  const traffic = h('div', {}), box = h('div', {});
  page.append(h('div', { class: 'head' }, h('h2', {}, 'Rotas e upstreams')), traffic, box);
  live(ctx, traffic, async s => ({ s: await status(s), n: Date.now() }), ({ s }) => {
    const ups = s.routes.flatMap(r => r.upstreams), rate = history.at(-1)?.req;
    return [
      figs([[rate == null ? '–' : num(rate, 1), 'Requisições por segundo'], [num(s.routes.reduce((a, r) => a + r.requests, 0)), 'Requisições'], [num(s.routes.reduce((a, r) => a + r.failures, 0)), 'Falhas'],
        [`${ups.filter(u => u.healthy).length}/${ups.length}`, 'Upstreams saudáveis'], [s.rate_limit.enabled ? num(s.rate_limit.rejected) : 'Desligado', s.rate_limit.enabled ? `Barradas pelo limite (clientes: ${num(s.rate_limit.tracked_clients)})` : 'Limite de requisições']]),
      h('h3', {}, 'Requisições por segundo desde que esta página abriu'),
      history.length > 1 ? chart(history.map(p => ({ x: p.t, y: p.req })), { height: 150, fmt: n => num(n, 1), label: 'Requisições por segundo' }) : h('p', { class: 'dim' }, 'Coletando…'),
      h('p', { class: 'hint' }, `No ar há ${s.uptime}. Configuração recarregada ${num(s.config_reloads)} vez(es); cada recarga zera os contadores.`),
    ];
  }, EVERY);
  live(ctx, box, async s => (await api('/_status', { signal: s })).routes, routes => routes.length ? routes.map(r => h('section', {},
    h('div', { class: 'head route' }, h('h2', {}, r.name), h('code', {}, r.path_prefix), h('span', { class: 'dim' }, STRATEGY[r.strategy] || r.strategy),
      h('a', { class: 'btn', href: '#/testar/' + encodeURIComponent(r.path_prefix) }, 'Testar')),
    h('p', {}, `${num(r.requests)} requisições, ${num(r.failures)} falhas. `, r.latency.samples
      ? `Latência no último minuto: p50 ${ms(r.latency.p50_ms)}, p95 ${ms(r.latency.p95_ms)}, p99 ${ms(r.latency.p99_ms)}.` : 'Sem tráfego no último minuto.'),
    table([['Upstream'], ['Saúde'], ['Circuito'], ['Em andamento', 'num']], r.upstreams.map(u => [
      h('span', { class: 'mono break' }, u.url), u.healthy ? badge('Saudável', 'ok') : badge('Fora do pool', 'bad'), badge(...(CIRCUIT[u.circuit] || [u.circuit, ''])), num(u.active_requests)])),
  )) : empty('Nenhuma rota configurada.', ''), EVERY);
}

function testView(page, ctx) {
  const out = h('div', { 'aria-live': 'polite' }), go = h('button', { class: 'go' }, 'Enviar');
  const log = h('tbody', {});
  let body;
  const form = h('form', { class: 'bar', onsubmit: e => {
    e.preventDefault();
    const f = new FormData(form), path = f.get('path'), key = f.get('key').trim(), n = +f.get('n');
    out.replaceChildren();
    act(go, async () => {
      const codes = {};
      for (let i = 0; i < n; i++) {
        const t0 = performance.now();
        const res = await fetch(path, { method: f.get('method'), headers: key ? { [f.get('header')]: key } : {}, signal: ctx.signal, redirect: 'manual', cache: 'no-store' })
          .catch(x => { if (x.name === 'AbortError') throw x; throw new Error('Sem conexão com o gateway.'); });
        body = await res.text();
        const code = res.type === 'opaqueredirect' ? 'redirecionamento' : res.status;
        codes[code] = (codes[code] || 0) + 1;
        log.prepend(h('tr', {}, h('td', {}, badge(String(code), code >= 500 ? 'bad' : code >= 400 ? 'warn' : 'ok')), h('td', { class: 'mono break' }, path), h('td', { class: 'num' }, ms(performance.now() - t0)), h('td', { class: 'num' }, bytes(new Blob([body]).size)), h('td', { class: 'mono break' }, body.slice(0, 120) || '–')));
        while (log.children.length > 100) log.lastChild.remove();
      }
      out.replaceChildren(h('p', {}, Object.entries(codes).map(([c, q]) => `${q}× ${c}`).join(', ')), h('pre', {}, body.slice(0, 20000) || '(resposta vazia)'));
    });
  } },
    h('label', {}, 'Método', h('select', { name: 'method' }, ['GET', 'HEAD', 'DELETE', 'OPTIONS'].map(m => h('option', {}, m)))),
    h('label', { class: 'wide' }, 'Caminho', h('input', { name: 'path', class: 'mono', required: true, pattern: '/([^\\/\\\\].*)?', title: 'Comece com uma barra', value: ctx.args[0] || '/' })),
    h('label', {}, 'Cabeçalho da chave', h('input', { name: 'header', value: 'X-API-Key', required: true, pattern: '[A-Za-z0-9\\-]+' })),
    h('label', {}, 'Chave de API', h('input', { name: 'key', autocomplete: 'off', placeholder: 'opcional' })),
    h('label', {}, 'Repetições', h('input', { name: 'n', type: 'number', min: 1, max: 50, value: 1, required: true })), go);
  page.append(h('div', { class: 'head' }, h('h2', {}, 'Testar requisição')),
    h('p', { class: 'dim' }, 'A requisição passa pelo gateway de verdade: conta nas métricas e no limite por cliente. Repita para ver o balanceamento ou o 429.'),
    form, out, h('h3', {}, 'Enviadas nesta tela'),
    h('div', { class: 'scroll' }, h('table', {}, h('thead', {}, h('tr', {}, [['Status'], ['Caminho'], ['Tempo', 'num'], ['Tamanho', 'num'], ['Início da resposta']].map(([t, c]) => h('th', { class: c }, t)))), log)));
}

const STATE = { UP: ['No ar', 'ok'], DEGRADED: ['Lento', 'warn'], DOWN: ['Fora do ar', 'bad'] };

// Junta por nome os health checks do gateway e os alvos do netprobe.
function servicesView(page, ctx) {
  const box = h('div', {});
  page.append(h('div', { class: 'head' }, h('h2', {}, 'Serviços')), box);
  live(ctx, box, async signal => {
    const [s, m] = await Promise.all([api('/_status', { signal }), api('/_monitor', { signal }).catch(e => { if (e.name === 'AbortError') throw e; return { error: e.message }; })]);
    return { routes: s.routes, m };
  }, ({ routes, m }) => {
    const targets = m.live?.targets || [], stats = m.report?.targets || [];
    const rows = [...new Set([...routes.map(r => r.name), ...targets.map(t => t.name)])].map(name => {
      const r = routes.find(x => x.name === name), t = targets.find(x => x.name === name), st = stats.find(x => x.target === name);
      const url = r ? r.port && `${location.protocol}//${location.hostname}:${r.port}${r.path_prefix}` : t.type === 'http' && new URL(t.target).origin + '/';
      const good = r && r.upstreams.filter(u => u.healthy && u.circuit !== 'open').length;
      return { name, url, r, t, st, good, bad: (r && good < r.upstreams.length) || (t?.state && t.state !== 'UP') };
    });
    const down = rows.filter(x => x.bad).length;
    return [
      m.error && h('div', { class: 'note warn' }, `Sem dados do monitor: ${m.error}.`),
      figs([[rows.length - down, 'Sem problemas'], [down, 'Com problemas']]),
      table([['Serviço'], ['Gateway'], ['Monitor'], ['Uptime em 24 h', 'num'], ['p95', 'num'], ['Último erro']], rows.sort((a, b) => b.bad - a.bad).map(x => [
        x.url ? h('a', { href: x.url }, x.name) : x.name,
        !x.r ? '–' : x.good === x.r.upstreams.length ? badge('Saudável', 'ok') : badge(`${x.good} de ${x.r.upstreams.length} upstreams`, x.good ? 'warn' : 'bad'),
        !x.t ? '–' : badge(...(STATE[x.t.state] || ['Aguardando', ''])),
        x.st ? num(x.st.uptime_pct, 1) + '%' : '–', x.st ? ms(x.st.p95_ms) : '–', h('span', { class: 'break' }, x.t?.last?.Err || '–')])),
    ];
  }, 5000);
}

api('/_status').then(s => s.auth && $('#side').append(h('button', { onclick: e => act(e.currentTarget, async () => {
  // Por fetch: com no-referrer, um formulário mandaria Origin nulo e seria recusado.
  await fetch('/_logout', { method: 'POST' });
  location.assign('/_login?next=/_ui/');
}) }, 'Sair')), () => {});
router({ servicos: servicesView, rotas: routesView, testar: testView }, 'servicos');
