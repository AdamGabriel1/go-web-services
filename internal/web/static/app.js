import { h, api, qs, act, router, live, badge, empty, figs, table, when, num, ms, chart, date } from './base.js';

const STATE = { UP: ['No ar', 'ok'], DEGRADED: ['Lento', 'warn'], DOWN: ['Fora do ar', 'bad'], '': ['Aguardando', ''] };
const KIND = { DOWN: ['Queda', 'bad'], DEGRADED: ['Lentidão', 'warn'], CERT_EXPIRING: ['Certificado', 'info'] };
const WINDOWS = [['1h', 'Última hora'], ['24h', 'Últimas 24 horas'], ['168h', 'Últimos 7 dias'], ['720h', 'Últimos 30 dias']];
let since = '24h';

const windowSelect = refresh => h('select', { 'aria-label': 'Período', style: { width: 'auto' }, value: since, onchange: e => { since = e.target.value; refresh(); } },
  WINDOWS.map(([v, l]) => h('option', { value: v }, l)));
const pct = n => num(n, n === 100 ? 0 : 2) + '%';
function span(a, b) {
  const s = Math.round((date(b) - date(a)) / 1000);
  return s < 60 ? `${s} s` : s < 3600 ? `${Math.floor(s / 60)} min` : s < 86400 ? `${Math.floor(s / 3600)} h ${Math.floor(s % 3600 / 60)} min` : `${Math.floor(s / 86400)} d ${Math.floor(s % 86400 / 3600)} h`;
}
const incidents = list => table([['Tipo'], ['Alvo'], ['Início'], ['Duração'], ['Motivo']], list.map(i => [
  badge(...(KIND[i.kind] || [i.kind, ''])), h('a', { href: '#/alvo/' + encodeURIComponent(i.target) }, i.target), when(i.started_at),
  i.resolved_at ? span(i.started_at, i.resolved_at) : badge('Em aberto', 'warn'), h('span', { class: 'break' }, i.reason || '–')]));

function targetsView(page, ctx) {
  const box = h('div', {});
  page.append(h('div', { class: 'head' }, h('h2', {}, 'Alvos monitorados')), box);
  live(ctx, box, signal => api('/api/targets', { signal }), ({ targets }) => {
    const order = { DOWN: 0, DEGRADED: 1, UP: 3 }, n = s => targets.filter(t => (t.state || '') === s).length;
    return [
      figs([[n('UP'), 'No ar'], [n('DEGRADED'), 'Lentos'], [n('DOWN'), 'Fora do ar'], [targets.length, 'Total']]),
      table([['Estado'], ['Alvo'], ['Tipo'], ['Latência', 'num'], ['Certificado', 'num'], ['Última sondagem'], ['Detalhe']],
        [...targets].sort((a, b) => (order[a.state] ?? 2) - (order[b.state] ?? 2)).map(t => [
          badge(...STATE[t.state || '']),
          h('div', {}, h('a', { href: '#/alvo/' + encodeURIComponent(t.name) }, t.name), h('div', { class: 'dim mono break' }, t.target)),
          t.type.toUpperCase(), t.last ? ms(t.last.TotalMs) : '–', t.last?.CertDaysLeft == null ? '–' : `${t.last.CertDaysLeft} dias`,
          t.last ? when(t.last.CheckedAt) : '–', h('span', { class: 'break' }, t.last?.Err || '–')])),
    ];
  }, 3000);
}

function targetView(page, ctx) {
  const name = ctx.args[0], now = h('div', {}), hist = h('div', {});
  page.append(h('div', { class: 'head' }, h('h2', { class: 'break' }, name), windowSelect(() => refresh())), now, hist);
  live(ctx, now, async signal => (await api('/api/targets', { signal })).targets.find(t => t.name === name) || null, t => !t
    ? h('div', { class: 'note' }, 'Este alvo não está na configuração atual. O histórico gravado continua abaixo.')
    : h('dl', {}, h('dt', {}, 'Estado'), h('dd', {}, badge(...STATE[t.state || ''])),
      h('dt', {}, 'Endereço'), h('dd', { class: 'mono' }, t.target), h('dt', {}, 'Intervalo'), h('dd', {}, t.interval),
      t.last?.Err && [h('dt', {}, 'Último erro'), h('dd', {}, t.last.Err)]), 3000);
  const refresh = live(ctx, hist, async signal => {
    const [series, report] = await Promise.all([api('/api/series?' + qs({ target: name, since }), { signal }), api('/api/report?' + qs({ since }), { signal })]);
    return { series, stats: report.targets.find(t => t.target === name), inc: report.incidents.filter(i => i.target === name) };
  }, ({ series, stats, inc }) => {
    if (!stats) return empty('Sem sondagens neste período.', 'Escolha um período maior ou aguarde a próxima sondagem.');
    const from = +new Date(series.since), to = +new Date(series.until), at = new Map(series.points.map(p => [Math.round((new Date(p.at) - from) / series.step_ms), p]));
    const slots = Array.from({ length: 120 }, (_, i) => at.get(i));
    // Lacuna menor que o intervalo de sondagem é normal: liga os pontos e só quebra a linha em falha.
    return [
      figs([[pct(stats.uptime_pct), 'Uptime'], [num(stats.checks), 'Sondagens'], [ms(stats.avg_ms), 'Média'], [ms(stats.p50_ms), 'p50'], [ms(stats.p95_ms), 'p95'], [ms(stats.p99_ms), 'p99']]),
      h('h3', {}, 'Disponibilidade'),
      h('div', { class: 'strip', role: 'img', 'aria-label': `Disponibilidade de ${pct(stats.uptime_pct)} no período` }, slots.map((p, i) =>
        h('div', { class: !p ? '' : p.up === p.checks ? 'ok' : p.up ? 'warn' : 'bad', title: `${when(from + i * series.step_ms)}: ${p ? `${p.up} de ${p.checks} com sucesso` : 'sem sondagem'}` }))),
      h('p', { class: 'hint' }, 'Verde: tudo certo. Laranja: parte falhou. Vermelho: tudo falhou. Cinza: sem sondagem.'),
      h('h3', {}, 'Latência média das sondagens com sucesso'),
      chart(series.points.map(p => ({ x: +new Date(p.at), y: p.avg_ms })), { fmt: ms, from, to, label: `Latência de ${name}: média ${ms(stats.avg_ms)}, p95 ${ms(stats.p95_ms)}` }),
      h('h3', {}, 'Incidentes'), inc.length ? incidents(inc) : h('p', { class: 'dim' }, 'Nenhum incidente iniciado no período.'),
    ];
  }, 15000);
}

function reportView(page, ctx) {
  const box = h('div', {});
  page.append(h('div', { class: 'head' }, h('h2', {}, 'Relatório'), windowSelect(() => refresh())), box);
  const refresh = live(ctx, box, async signal => { const r = await api('/api/report?' + qs({ since }), { signal }); return { targets: r.targets, incidents: r.incidents }; }, r => !r.targets.length
    ? empty('Sem sondagens neste período.', 'Escolha um período maior.')
    : [table([['Alvo'], ['Uptime', 'num'], ['Sondagens', 'num'], ['Média', 'num'], ['p50', 'num'], ['p95', 'num'], ['p99', 'num']], r.targets.map(t => [
      h('a', { href: '#/alvo/' + encodeURIComponent(t.target) }, t.target), pct(t.uptime_pct), num(t.checks), ...[t.avg_ms, t.p50_ms, t.p95_ms, t.p99_ms].map(ms)])),
    h('h3', {}, `Incidentes iniciados no período: ${r.incidents.length}`),
    r.incidents.length ? incidents(r.incidents) : h('p', { class: 'dim' }, 'Nenhum.')], 15000);
}

function checkView(page, ctx) {
  const out = h('div', { 'aria-live': 'polite' });
  const go = h('button', { class: 'go' }, 'Sondar');
  const form = h('form', { class: 'bar', onsubmit: e => {
    e.preventDefault();
    const f = new FormData(form);
    out.replaceChildren(h('p', { class: 'dim' }, 'Sondando…'));
    act(go, async () => {
      try {
        const r = await api('/api/check', { method: 'POST', signal: ctx.signal, json: { target: f.get('target').trim(), timeout: f.get('timeout') + 's', expect: +f.get('expect') } });
        out.replaceChildren(...result(r));
      } catch (x) { out.replaceChildren(); throw x; }
    });
  } },
    h('label', { class: 'wide' }, 'URL ou host:porta', h('input', { name: 'target', required: true, placeholder: 'https://exemplo.com ou db.exemplo.com:5432', autocapitalize: 'off', spellcheck: 'false' })),
    h('label', {}, 'Timeout (s)', h('input', { name: 'timeout', type: 'number', min: 1, max: 60, value: 5, required: true })),
    h('label', {}, 'Status HTTP esperado', h('input', { name: 'expect', type: 'number', min: 100, max: 599, value: 200, required: true })), go);
  page.append(h('div', { class: 'head' }, h('h2', {}, 'Sondar agora')), h('p', { class: 'dim' }, 'Faz uma sondagem única. O resultado não entra no histórico.'), form, out);
  api('/api/targets', { signal: ctx.signal }).then(d => {
    if (!d.can_check) form.replaceWith(h('div', { class: 'note' }, 'Desligado porque o painel está exposto na rede. Inicie com --http 127.0.0.1:8090 para usar.'));
  }, () => {});
}
function result(r) {
  const phases = [['DNS', r.DNSMs], ['TCP', r.ConnectMs], ['TLS', r.TLSMs], ['Até o primeiro byte', r.TTFBMs], ['Total', r.TotalMs]].filter(([, v]) => v);
  return [
    h('div', { class: 'row', style: { marginBottom: '16px' } }, r.OK ? badge('OK', 'ok') : badge('Falhou', 'bad'), r.Err && h('span', { class: 'break' }, r.Err)),
    h('div', { class: 'phases' }, phases.map(([l, v]) => [h('span', {}, l), h('div', { class: 'track' }, h('div', { style: { width: Math.min(100, v / r.TotalMs * 100) + '%' } })), h('span', { class: 'num' }, ms(v))])),
    (r.StatusCode || r.CertDaysLeft != null) ? h('dl', { style: { marginTop: '20px' } },
      r.StatusCode ? [h('dt', {}, 'Status HTTP'), h('dd', {}, r.StatusCode)] : null,
      r.CertDaysLeft != null && [h('dt', {}, 'Certificado'), h('dd', {}, `${r.CertSubject || '(sem nome)'}, emitido por ${r.CertIssuer || '–'}`),
        h('dt', {}, 'Expira em'), h('dd', {}, `${r.CertDaysLeft} dias`), h('dt', {}, 'Nomes cobertos'), h('dd', { class: 'mono' }, (r.CertSANs || []).join(', ') || '–')]) : null,
  ].filter(Boolean);
}

router({ alvos: targetsView, alvo: targetView, relatorio: reportView, sondar: checkView }, 'alvos');
