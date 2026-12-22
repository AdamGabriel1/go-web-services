import { h, $, api, request, qs, act, toast, modal, formModal, confirmModal, router, live, badge, empty, figs, table, when, num, copy } from './base.js';

const STATUS = {
  pending: ['Aguardando', 'info'], running: ['Executando', 'warn'], failed: ['Aguardando retry', 'warn'],
  succeeded: ['Concluído', 'ok'], dead: ['Na DLQ', 'bad'], cancelled: ['Cancelado', ''],
};
const OUTCOME = { running: ['Executando', 'warn'], succeeded: ['Sucesso', 'ok'], failed: ['Falhou', 'bad'], interrupted: ['Interrompida', ''] };
const TEMPLATES = {
  http_webhook: { url: 'https://example.com/hook', body: { ok: true } },
  sleep_demo: { duration: '5s' },
  fail_demo: { message: 'falha simulada' },
};
const PAGE = 20;
const pretty = v => JSON.stringify(v, null, 2);
const st = (map, k) => badge(...(map[k] || [k, '']));

// Lê o texto do /metrics: devolve {nome: valor} e, em byStatus, as contagens por status.
async function metrics(signal) {
  const text = await (await request('/metrics', { signal })).text();
  const out = { byStatus: {} };
  for (const line of text.split('\n')) {
    const m = line.match(/^(\w+)(?:\{status="(\w+)"\})? (\d+)$/);
    if (m) m[2] ? out.byStatus[m[2]] = +m[3] : out[m[1]] = +m[3];
  }
  return out;
}

const cancelJob = (job, done) => confirmModal('Cancelar job?', `O job ${job.type} (${job.id.slice(0, 8)}) não será executado.`, 'Cancelar job', async () => {
  await api(`/api/v1/jobs/${job.id}`, { method: 'DELETE' });
  toast('Job cancelado.');
  done();
});
const retryJob = (btn, job, done) => act(btn, async () => {
  await api(`/api/v1/jobs/${job.id}/retry`, { method: 'POST' });
  toast('Job reenfileirado.');
  done();
});
function actions(job, done) {
  if (job.status === 'dead') return h('button', { onclick: e => retryJob(e.currentTarget, job, done) }, 'Reenfileirar');
  if (job.status === 'pending' || job.status === 'failed') return h('button', { class: 'del', onclick: () => cancelJob(job, done) }, 'Cancelar');
}

function openJob(id, done) {
  const box = h('div', {}), ctl = new AbortController();
  const d = modal('Job ' + id.slice(0, 8), box, { wide: true });
  d.addEventListener('close', () => ctl.abort());
  const refresh = live({ signal: ctl.signal }, box, signal => api('/api/v1/jobs/' + id, { signal }), j => [
    h('dl', {},
      h('dt', {}, 'Status'), h('dd', {}, st(STATUS, j.status)),
      h('dt', {}, 'Tipo'), h('dd', { class: 'mono' }, j.type),
      h('dt', {}, 'ID'), h('dd', {}, h('button', { class: 'link mono', title: 'Copiar ID', onclick: () => copy(j.id) }, j.id)),
      h('dt', {}, 'Tentativas'), h('dd', {}, `${j.attempts} iniciadas, até ${j.maxRetries} retries`),
      h('dt', {}, 'Executar em'), h('dd', {}, when(j.runAt)),
      h('dt', {}, 'Criado'), h('dd', {}, when(j.createdAt)),
      j.idempotencyKey && [h('dt', {}, 'Chave de idempotência'), h('dd', { class: 'mono' }, j.idempotencyKey)]),
    j.lastError && h('div', { class: 'note bad' }, j.lastError),
    h('h3', {}, 'Payload'), h('pre', {}, pretty(j.payload)),
    h('h3', {}, 'Tentativas'),
    j.history.length
      ? table([['Nº'], ['Resultado'], ['Início'], ['Fim'], ['Erro']], j.history.map(a =>
        [a.number, st(OUTCOME, a.outcome), when(a.startedAt), when(a.finishedAt), h('span', { class: 'break' }, a.error || '–')]))
      : h('p', { class: 'dim' }, 'Nenhuma tentativa ainda.'),
    h('div', { class: 'row' }, actions(j, () => { refresh(); done(); })),
  ], 2000);
}

function newJob(done) {
  const payload = h('textarea', { name: 'payload', class: 'mono', rows: 7, spellcheck: 'false', value: pretty(TEMPLATES.http_webhook) });
  let suggested = payload.value;
  const type = h('select', { name: 'type', onchange: () => {
    if (payload.value === suggested) payload.value = suggested = pretty(TEMPLATES[type.value]); // não apaga o que foi editado
  } }, Object.keys(TEMPLATES).map(t => h('option', {}, t)));
  formModal('Novo job', [
    h('label', {}, 'Tipo', type),
    h('label', {}, 'Payload (JSON)', payload),
    h('label', {}, 'Máximo de retries', h('input', { name: 'max', type: 'number', min: 0, max: 20, value: 3, required: true })),
    h('label', {}, 'Executar em', h('input', { name: 'runAt', type: 'datetime-local' }), h('small', {}, 'Vazio executa agora.')),
    h('label', {}, 'Chave de idempotência', h('input', { name: 'key', maxlength: 128 }), h('small', {}, 'Opcional. Repetir a chave devolve o job já existente.')),
  ], 'Enfileirar', async f => {
    let body;
    try { body = JSON.parse(f.get('payload') || '{}'); } catch (e) { throw new Error('Payload não é JSON válido: ' + e.message); }
    const json = { type: f.get('type'), payload: body, maxRetries: +f.get('max') };
    if (f.get('runAt')) json.runAt = new Date(f.get('runAt')).toISOString();
    if (f.get('key')) json.idempotencyKey = f.get('key');
    const res = await request('/api/v1/jobs', { method: 'POST', json });
    toast(res.status === 201 ? 'Job enfileirado.' : 'Já existia um job com essa chave.');
    done();
  });
}

function jobsView(page, ctx) {
  const status = STATUS[ctx.args[0]] ? ctx.args[0] : '';
  let offset = 0, type = '';
  const counts = h('div', {}), list = h('div', {});
  const reload = () => { refreshCounts(); refreshList(); };
  const move = d => { offset = Math.max(0, offset + d); refreshList(); };
  page.append(
    h('div', { class: 'head' }, h('h2', {}, status ? `Jobs: ${STATUS[status][0].toLowerCase()}` : 'Todos os jobs'),
      h('select', { 'aria-label': 'Filtrar por tipo', style: { width: 'auto' }, onchange: e => { type = e.target.value; offset = 0; refreshList(); } },
        h('option', { value: '' }, 'Todos os tipos'), Object.keys(TEMPLATES).map(t => h('option', {}, t))),
      h('button', { class: 'go', onclick: () => newJob(reload) }, 'Novo job')),
    counts, list);
  const refreshCounts = live(ctx, counts, async s => (await metrics(s)).byStatus, c =>
    h('div', { class: 'figs' }, Object.entries(STATUS).map(([k, [label]]) =>
      h('button', { 'aria-pressed': String(k === status), onclick: () => { location.hash = '#/jobs' + (k === status ? '' : '/' + k); } },
        h('b', {}, num(c[k] || 0)), h('span', {}, label)))), 2000);
  // Pede um item a mais para saber se existe próxima página.
  const refreshList = live(ctx, list, signal => api('/api/v1/jobs?' + qs({ status, type, limit: PAGE + 1, offset }), { signal }), ({ items }) => {
    if (!items.length) return offset
      ? empty('Fim da lista.', h('button', { onclick: () => move(-PAGE) }, 'Voltar'))
      : empty('Nenhum job aqui.', status || type ? 'Troque o filtro ou enfileire um novo job.' : 'Use “Novo job” para enfileirar o primeiro.');
    return [
      table([['Job'], ['Tipo'], ['Status'], ['Tentativas', 'num'], ['Executar em'], ['Último erro'], ['']], items.slice(0, PAGE).map(j => [
        h('button', { class: 'link mono', 'aria-label': 'Abrir job ' + j.id, onclick: () => openJob(j.id, reload) }, j.id.slice(0, 8)),
        h('span', { class: 'mono' }, j.type), st(STATUS, j.status), `${j.attempts}/${j.maxRetries + 1}`, when(j.runAt),
        h('span', { class: 'break dim' }, (j.lastError || '–').slice(0, 140)), h('div', { class: 'row' }, actions(j, reload))])),
      (offset > 0 || items.length > PAGE) && h('div', { class: 'row', style: { marginTop: '16px' } },
        h('button', { disabled: !offset, onclick: () => move(-PAGE) }, 'Anterior'),
        h('span', { class: 'dim' }, `${offset + 1} a ${offset + Math.min(items.length, PAGE)}`),
        h('button', { disabled: items.length <= PAGE, onclick: () => move(PAGE) }, 'Próxima')),
    ];
  }, 2000);
}

function metricsView(page, ctx) {
  const box = h('div', {});
  page.append(h('div', { class: 'head' }, h('h2', {}, 'Métricas desde o último início'), h('a', { class: 'btn', href: '/metrics', target: '_blank' }, 'Ver formato Prometheus')), box);
  live(ctx, box, metrics, m => {
    const total = Object.values(m.byStatus).reduce((a, b) => a + b, 0);
    return [
      figs([['running', 'Executando agora'], ['enqueued_total', 'Enfileirados'], ['succeeded_total', 'Concluídos'], ['retried_total', 'Retries agendados'], ['dead_total', 'Enviados à DLQ'], ['interrupted_total', 'Interrompidos'], ]
        .map(([k, l]) => [num(m['gopulse_jobs_' + k] || 0), l]).concat([[num(m.gopulse_handler_errors_total || 0), 'Erros de handler']])),
      h('h3', {}, `Jobs guardados no banco: ${num(total)}`),
      h('div', { class: 'dist' }, Object.entries(STATUS).map(([k, [label, kind]]) => {
        const n = m.byStatus[k] || 0;
        return [h('a', { href: '#/jobs/' + k }, label), h('div', { class: 'track' }, h('div', { class: kind, style: { width: (total ? n / total * 100 : 0) + '%' } })), h('span', { class: 'num' }, num(n))];
      })),
    ];
  }, 2000);
}

live({ signal: new AbortController().signal }, $('#side'),
  s => api('/healthz', { signal: s }).then(() => 'Servidor no ar', e => e.status === 503 ? 'Servidor encerrando ou com falha' : 'Sem conexão'), t => h('span', {}, t), 5000);
router({ jobs: jobsView, metricas: metricsView }, 'jobs');
