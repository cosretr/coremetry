// @vitest-environment jsdom
// S5 — sayfa düzeyi: Boyutlar görünümü. Sahte sunucu küçük bir veri kümesini
// GERÇEKTEN toplar (kanonik anahtar sırası, cluster → cluster.resolved, listede
// kalmayanlar "others"), böylece üst satır = alt satırlar + "Diğer" uçtan uca okunur.
import '@/test/pageJsdom'; // statik sayfa import'undan ÖNCE
import '@/test/radixJsdom';
import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act } from 'react';
import { BrowserRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ConfirmProvider } from '@/components/ui/ConfirmDialog';
import ExplorePage from './Explore';
import { decodeBuilder, encodeBuilder } from './explore/urlCodec';
import { blankQuery, defaultBuilderState, type BuilderQuery, type BuilderState } from './explore/model';
import type { FilterExpr, SpansCompareResult, SpansCompareSide } from '@/lib/types';

const m = vi.hoisted(() => ({
  calls: [] as Array<{ name: string; arg: Record<string, unknown> }>,
  compare: null as null | ((p: Record<string, unknown>) => Promise<unknown>),
}));
vi.mock('@/lib/api', () => {
  const stub: Record<string, (a: Record<string, unknown>) => Promise<unknown>> = {
    spansCompare: p => m.compare!(p),
    spanMetricTopN: () => Promise.resolve({ series: [{ groupKey: ['x'], points: [{ time: 1.7e18, value: 9 }], window: 42 }], totalSeries: 1 }),
    resolveMetric: () => Promise.resolve({ series: [], exemplars: [] }),
    savedViews: () => Promise.resolve([]), listSLOs: () => Promise.resolve([]),
    serviceDeploys: () => Promise.resolve([]), listEvents: () => Promise.resolve([]),
    services: () => Promise.resolve([]), serviceNames: () => Promise.resolve({ names: [], total: 0 }),
    attributeKeys: () => Promise.resolve([]), attributeValues: () => Promise.resolve([]),
  };
  return {
    api: new Proxy({}, { get: (_t, k: string) => (...a: unknown[]) => {
      const arg = (a[0] ?? {}) as Record<string, unknown>;
      m.calls.push({ name: k, arg });
      return (stub[k] ?? (() => Promise.resolve({})))(arg);
    } }),
    isCanceled: () => false,
  };
});
vi.mock('@/components/AuthProvider', () => ({ useAuth: () => ({ user: { username: 'op', role: 'viewer' }, loading: false }) }));
(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

// ── Sahte sunucu ────────────────────────────────────────────────────────────
const NS = 'resource.k8s.namespace.name';
interface Fact { cluster: string; [NS]: string; 'service.name': string; name: string; n: number; err: number; ms: number }
const f = (cluster: string, ns: string, svc: string, name: string, n: number, err: number, ms: number): Fact =>
  ({ cluster, [NS]: ns, 'service.name': svc, name, n, err, ms });
const FACTS: Fact[] = [
  f('east', 'shop', 'checkout', 'POST /pay', 900, 9, 300), f('east', 'shop', 'cart', 'GET /cart', 700, 2, 40),
  f('east', 'core', 'auth', 'GET /me', 400, 0, 20), f('east', 'jobs', 'mailer', 'send', 12, 1, 900),
  f('west', 'shop', 'checkout', 'POST /pay', 500, 1, 90), f('', 'shop', 'cart', 'GET /cart', 250, 0, 35),
];
const TOP = 2;
const side = (fs: Fact[]): SpansCompareSide => {
  const n = fs.reduce((s, x) => s + x.n, 0);
  const ms = n ? Math.max(...fs.map(x => x.ms)) : null;
  return {
    stored: n, count: n, effective: n, errors: fs.reduce((s, x) => s + x.err, 0), durationMs: fs.reduce((s, x) => s + x.n * x.ms, 0),
    avgMs: ms, p50Ms: n >= 20 ? ms : null, p95Ms: n >= 200 ? ms : null, p99Ms: n >= 1000 ? ms : null,
  };
};
function serve(p: Record<string, unknown>, applied = false): SpansCompareResult {
  const real = (k: string) => (k === 'cluster.resolved' ? 'cluster' : k) as keyof Fact;
  const keys = String(p.groupBy ?? '').split(',').filter(Boolean).map(k => (k === 'cluster' ? 'cluster.resolved' : k)).sort();
  const fs = (JSON.parse(String(p.filters ?? '[]')) as FilterExpr[]).filter(x => x.k !== 'kind');
  const hit = FACTS.filter(x => fs.every(c => (c.op === '=' ? String(x[real(c.k)]) === c.v[0] : String(x[real(c.k)]) !== c.v[0])));
  const groups = new Map<string, Fact[]>();
  for (const x of hit) {
    const g = JSON.stringify(keys.map(k => String(x[real(k)])));
    groups.set(g, [...(groups.get(g) ?? []), x]);
  }
  // Boyut yoksa sunucu satır döndürmez, yalnız toplam (chstore assemble).
  const all = (keys.length ? [...groups] : []).map(([k, v]) => ({ key: JSON.parse(k) as string[], v, a: side(v) }));
  const enough = all.filter(r => r.a.stored >= 200).sort((x, y) => y.a.durationMs - x.a.durationMs);
  const low = all.filter(r => r.a.stored < 200);
  const rest = enough.slice(TOP);
  return {
    keys,
    rows: [...enough.slice(0, TOP).map(r => ({ key: r.key, class: 'enough' as const, a: r.a })), ...low.map(r => ({ key: r.key, class: 'low' as const, a: r.a }))],
    others: rest.length ? { groups: rest.length, a: side(rest.flatMap(r => r.v)) } : undefined,
    total: { groups: all.length, a: side(hit) },
    rankBy: 'duration', minSamples: { p50: 20, p95: 200, p99: 1000 },
    weight: { mode: applied ? 'on' : 'off', applied, rules: 0, coversRange: applied },
  };
}

// ── Kurulum ─────────────────────────────────────────────────────────────────
let root: Root | null = null;
let host: HTMLDivElement | null = null;
const settle = (ms = 30) => act(async () => { await new Promise(r => setTimeout(r, ms)); });
async function until(pred: () => boolean, what: string) {
  for (let i = 0; i < 150; i++) { if (pred()) return; await settle(20); }
  throw new Error(`beklenen gelmedi: ${what}\n${host!.textContent!.slice(-600)}`);
}
async function open(url: string) {
  window.history.replaceState(null, '', url);
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => {
    root!.render(
      <QueryClientProvider client={qc}>
        <BrowserRouter><ConfirmProvider><ExplorePage /></ConfirmProvider></BrowserRouter>
      </QueryClientProvider>,
    );
  });
}
const link = (q: Partial<BuilderQuery>, over: Partial<BuilderState> = {}) => {
  const st: BuilderState = { ...defaultBuilderState(), viz: 'dims', queries: [{ ...blankQuery('A'), agg: 'p95', ...q }], ...over };
  return `/explore?q=${encodeURIComponent(encodeBuilder(st))}&range=1h`;
};
const table = () => host!.querySelector('table[aria-label="Dimensions"]');
const heads = () => [...(table()?.querySelectorAll('thead th') ?? [])].map(h => h.textContent!.replace(/[▲▼↕⋯]/g, '').trim()).filter(Boolean);
const bodyRows = () => [...(table()?.querySelectorAll('tbody tr') ?? [])].map(r => [...r.querySelectorAll('td')].map(c => c.textContent!.trim()));
const btn = (text: string) => [...host!.querySelectorAll('button')].find(b => b.textContent!.trim() === text || b.getAttribute('aria-label') === text) as HTMLButtonElement;
const click = (b: HTMLElement) => act(async () => { b.click(); });
const state = () => decodeBuilder(new URLSearchParams(window.location.search).get('q')!)!;
const compares = () => m.calls.filter(c => c.name === 'spansCompare');
const has = (text: string) => () => bodyRows().some(r => r[0] === text);
const BASE = [{ k: 'kind', op: 'IN' as const, v: ['server', 'consumer'] }];

beforeEach(() => { m.calls = []; m.compare = p => Promise.resolve(serve(p)); localStorage.clear(); });
afterEach(() => { act(() => { root?.unmount(); }); host?.remove(); root = null; host = null; document.body.innerHTML = ''; });

describe('Explore S5 — Boyutlar görünümü', () => {
  it('görünüme geçiş: boş sorgu cluster sütunuyla açılır, giriş süzgeci görünür', async () => {
    await open('/explore?range=1h');
    await settle();
    expect(compares()).toHaveLength(0);
    await click([...host!.querySelectorAll('button')].find(b => b.textContent!.includes('Dimensions'))!);
    await until(has('east'), 'cluster satırı');
    expect(heads()).toEqual(['Cluster', 'Response time (p95)', 'Stored requests', 'Errors (count)', 'Share of requests', 'Traces']);
    expect(JSON.parse(String(compares()[0].arg.filters))).toEqual(BASE);
    expect(state().queries[0].filters).toEqual(BASE);
    expect(host!.textContent).toContain('kind');
    // Boş cluster adı ayrı satır, adıyla yazılır.
    expect(bodyRows().map(r => r[0])).toEqual(['east', 'west', 'Other (1 combination)']);
    expect(m.calls.some(c => c.name === 'spanMetricTopN' && c.arg.window !== undefined)).toBe(false);
  }, 30000);

  it('🔴 inme: süzgeç eklenir, sıradaki boyut gelir; alt satırlar + "Diğer" = üst satır', async () => {
    await open(link({ splitBy: ['cluster'], filters: BASE }));
    await until(has('east'), 'cluster satırı');
    const parent = bodyRows().find(r => r[0] === 'east')!;
    const before = window.history.length;
    await click(btn('east'));
    await until(has('shop'), 'namespace satırı');
    expect(heads()[0]).toBe('Namespace');
    expect(window.history.length).toBe(before + 1);
    expect(state().queries[0]).toMatchObject({ splitBy: [NS], filters: [...BASE, { k: 'cluster', op: '=', v: ['east'] }] });
    const last = compares().at(-1)!.arg;
    const r = serve(last);
    const listed = [...r.rows.map(x => x.a), ...(r.others ? [r.others.a] : [])];
    const east = serve({ groupBy: 'cluster' }).rows.find(x => x.key[0] === 'east')!.a;
    expect(listed.reduce((s, a) => s + a.count, 0)).toBe(east.count);
    // Aynı toplam EKRANDAN: hata adedi sütunu (2,01 K gibi kısaltma yok).
    const errs = bodyRows().map(c => Number(c[3]));
    expect(errs.reduce((a, b) => a + b, 0)).toBe(Number(parent[3]));
  }, 30000);

  it('🔴 tarayıcının Geri ve İleri tuşu inme adımını geri alır ve yeniler', async () => {
    await open(link({ splitBy: ['cluster'], filters: BASE }));
    await until(has('east'), 'cluster satırı');
    await click(btn('east'));
    await until(has('shop'), 'namespace');
    await click(btn('shop'));
    await until(has('checkout'), 'servis');
    await act(async () => { window.history.back(); });
    await until(has('shop'), 'geri: namespace');
    expect(state().queries[0].splitBy).toEqual([NS]);
    await act(async () => { window.history.back(); });
    await until(has('east'), 'geri: cluster');
    expect(state().queries[0]).toMatchObject({ splitBy: ['cluster'], filters: BASE });
    await act(async () => { window.history.forward(); });
    await until(has('shop'), 'ileri: namespace');
  }, 30000);

  it('ekrandaki Geri: inmeden sonra geçmişe döner, paylaşılan linkte süzgeci kaldırır', async () => {
    await open(link({ splitBy: ['cluster'], filters: BASE }));
    await until(has('east'), 'cluster');
    expect(btn('‹ Back')).toBeUndefined();
    await click(btn('east'));
    await until(has('shop'), 'namespace');
    const len = window.history.length;
    await click(btn('‹ Back'));
    await until(has('east'), 'geri');
    expect(window.history.length).toBe(len); // yeni kayıt yok
    act(() => { root!.unmount(); }); host!.remove();

    await open(link({ splitBy: [NS], filters: [...BASE, { k: 'cluster', op: '=', v: ['east'] }] }));
    await until(has('shop'), 'link');
    await click(btn('‹ Back'));
    await until(() => heads()[0] === 'Cluster', 'cluster geri geldi');
    expect(heads().slice(0, 2)).toEqual(['Cluster', 'Namespace']);
    expect(state().queries[0].filters).toEqual(BASE);
  }, 30000);

  it('🔴 karar 6: yalnız inme geçmişe girer; ölçü, sıra ve boyut değişimi girmez', async () => {
    await open(link({ splitBy: ['cluster', 'service.name'], filters: BASE }));
    await until(has('east'), 'satır');
    const len = window.history.length;
    await click(btn('Move Service left'));
    await until(() => heads()[0] === 'Service', 'sıra değişti');
    await click(btn('Remove Cluster from the split'));
    await until(() => heads()[1] === 'Response time (p95)', 'boyut kalktı');
    await settle(350);
    expect(window.history.length).toBe(len);
    expect(state().queries[0].splitBy).toEqual(['service.name']);
  }, 30000);

  it('🔴 sütun eşlemesi adla: bölme sırası sunucununkinin tersi', async () => {
    await open(link({ splitBy: ['service.name', 'cluster'], filters: BASE }));
    await until(has('checkout'), 'satır');
    expect(heads().slice(0, 2)).toEqual(['Service', 'Cluster']);
    expect(bodyRows()[0].slice(0, 2)).toEqual(['checkout', 'east']);
    // İkinci sütundaki değere basınca o boyut süzgece gider.
    await click([...table()!.querySelectorAll('tbody tr')][0].querySelectorAll('button')[1]);
    await until(() => state().queries[0].filters.length === 2, 'süzgeç');
    expect(state().queries[0]).toMatchObject({ splitBy: ['service.name'], filters: [...BASE, { k: 'cluster', op: '=', v: ['east'] }] });
  }, 30000);

  it('az kayıt: "few requests", 0 değil; yön değişse de sonda; Diğer en sonda', async () => {
    await open(link({ splitBy: ['service.name'], filters: BASE }));
    await until(has('mailer'), 'satır');
    const names = () => bodyRows().map(r => r[0]);
    expect(names()).toEqual(['checkout', 'cart', 'mailer', 'Other (1 combination)']);
    expect(bodyRows()[2][1]).toBe('few requests');
    const n = compares().length;
    const th = [...table()!.querySelectorAll('thead th')].find(h => h.textContent!.includes('Response time'))!;
    await click((th.querySelector('button') ?? th) as HTMLElement);
    await settle();
    expect(names()).toEqual(['cart', 'checkout', 'mailer', 'Other (1 combination)']);
    expect(compares()).toHaveLength(n); // sıralama yeniden okumaz, sayfayı yeniden kurmaz
    expect(host!.querySelector('[data-testid="dims-cap"]')!.textContent).toMatch(/3 of 4 combinations.*sorts only these rows/);
  }, 30000);

  it('hata: sunucunun cümlesi, satır yok; yeniden dene çalışır', async () => {
    m.compare = () => Promise.reject(new Error('HTTP 413: {"code":"memory","error":"Memory limit exceeded: no rows are shown.","errorTr":"Bellek sınırı aşıldı."}'));
    await open(link({ splitBy: ['cluster'], filters: BASE }));
    await until(() => !!table()?.textContent!.includes('Memory limit exceeded: no rows are shown.'), 'hata');
    expect(compares()).toHaveLength(1); // kendiliğinden yeniden denenmez
    expect(host!.querySelector('[data-testid="dims-summary"]')).toBeNull();
    m.compare = p => Promise.resolve(serve(p));
    await click([...table()!.querySelectorAll('tbody button')][0] as HTMLElement);
    await until(has('east'), 'yeniden');
  }, 30000);

  it('boş sonuç ve boyutsuz sorgu sebebini yazar', async () => {
    await open(link({ splitBy: ['cluster'], filters: [{ k: 'service.name', op: '=', v: ['none'] }] }));
    await until(() => !!table()?.textContent!.includes('No records in this range and filter'), 'boş');
    act(() => { root!.unmount(); }); host!.remove();
    await open(link({ splitBy: [] }));
    await until(() => !!table()?.textContent!.includes('Add at least one dimension'), 'boyutsuz');
    expect(heads()).toContain('Stored spans'); // giriş süzgeci yok: "istek" denmez
  }, 30000);

  it('karar 7: düzeltme kapalıyken adet, açıkken oran', async () => {
    m.compare = p => Promise.resolve(serve(p, true));
    await open(link({ splitBy: ['cluster'], filters: BASE }));
    await until(has('east'), 'satır');
    expect(heads()).toEqual(['Cluster', 'Response time (p95)', 'Requests', 'Error rate', 'Share of requests', 'Traces']);
    expect(bodyRows()[0][3]).toMatch(/%$/);
  }, 30000);

  it('trace bağlantısı satırın süzgeçlerini taşır; "Diğer"de yok', async () => {
    await open(link({ splitBy: ['cluster'], filters: BASE }));
    await until(has('east'), 'satır');
    const links = [...table()!.querySelectorAll('tbody a')] as HTMLAnchorElement[];
    expect(links).toHaveLength(2);
    const fs = new URL(links[0].href).searchParams.get('filters')!;
    expect(JSON.parse(fs)).toEqual([...BASE, { k: 'cluster', op: '=', v: ['east'] }]);
  }, 30000);

  it('🔴 kayıtlı klasik sorgu: ne isteği ne adresi değişir; "Ort" için window=1 gider', async () => {
    const url = link({ agg: 'p90', splitBy: ['resource.k8s.pod.name'] }, { viz: 'table' });
    await open(url);
    await until(() => m.calls.some(c => c.name === 'spanMetricTopN'), 'klasik istek');
    await settle(350);
    const a = m.calls.find(c => c.name === 'spanMetricTopN')!.arg;
    expect(a).toMatchObject({ agg: 'p90', groupBy: 'resource.k8s.pod.name', window: 1 });
    expect(a.filters).toBeUndefined();
    expect(compares()).toHaveLength(0);
    expect(new URLSearchParams(window.location.search).get('q')).toBe(new URLSearchParams(url.split('?')[1]).get('q'));
  }, 30000);
});
