// @vitest-environment jsdom
// Sayfa düzeyi: A / B farkı (explore-ab S6). Sahte sunucu küçük bir veri kümesini
// iki tarafta GERÇEKTEN toplar; adres, geçmiş ve tablo uçtan uca okunur.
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
  calls: [] as Array<{ name: string; arg: Record<string, unknown>; signal?: AbortSignal }>,
  compare: null as null | ((p: Record<string, unknown>, signal?: AbortSignal) => Promise<unknown>),
}));
vi.mock('@/lib/api', () => {
  const stub: Record<string, (a: Record<string, unknown>, s?: AbortSignal) => Promise<unknown>> = {
    spansCompare: (p, s) => m.compare!(p, s),
    spanMetricTopN: () => Promise.resolve({ series: [{ groupKey: [], points: [{ time: 1.7e18, value: 9 }], window: 42 }], totalSeries: 1 }),
    resolveMetric: () => Promise.resolve({ series: [], exemplars: [] }),
    savedViews: () => Promise.resolve([]), listSLOs: () => Promise.resolve([]),
    serviceDeploys: () => Promise.resolve([]), listEvents: () => Promise.resolve([]),
    services: () => Promise.resolve([]), serviceNames: () => Promise.resolve({ names: [], total: 0 }),
    attributeKeys: () => Promise.resolve([]), attributeValues: () => Promise.resolve([]),
  };
  return {
    api: new Proxy({}, { get: (_t, k: string) => (...a: unknown[]) => {
      const arg = (a[0] ?? {}) as Record<string, unknown>;
      const signal = a[1] instanceof AbortSignal ? a[1] : undefined;
      m.calls.push({ name: k, arg, signal });
      return (stub[k] ?? (() => Promise.resolve({})))(arg, signal);
    } }),
    isCanceled: () => false,
  };
});
vi.mock('@/components/AuthProvider', () => ({ useAuth: () => ({ user: { username: 'op', role: 'editor' }, loading: false }) }));
(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

// ── Sahte sunucu ────────────────────────────────────────────────────────────
const NS = 'resource.k8s.namespace.name';
interface Fact { cluster: string; [NS]: string; 'service.name': string; name: string; n: number; err: number; ms: number }
const f = (cluster: string, ns: string, svc: string, name: string, n: number, err: number, ms: number): Fact =>
  ({ cluster, [NS]: ns, 'service.name': svc, name, n, err, ms });
const FACTS: Fact[] = [
  f('east', 'shop', 'checkout', 'POST /pay', 900, 9, 90), f('east', 'shop', 'cart', 'GET /cart', 700, 2, 100),
  f('east', 'jobs', 'mailer', 'send', 12, 1, 900), f('east', 'core', 'auth', 'GET /me', 500, 0, 20),
  f('west', 'shop', 'checkout', 'POST /pay', 500, 1, 300), f('west', 'shop', 'cart', 'GET /cart', 600, 0, 105),
  f('west', 'jobs', 'mailer', 'send', 400, 0, 50), f('', 'shop', 'cart', 'GET /cart', 250, 0, 35),
];
const side = (fs: Fact[]): SpansCompareSide => {
  const n = fs.reduce((s, x) => s + x.n, 0);
  const ms = n ? Math.max(...fs.map(x => x.ms)) : null; // az kayıtta da değer: gerçek sunucu gibi
  return { stored: n, count: n, effective: n, errors: fs.reduce((s, x) => s + x.err, 0), durationMs: 0, avgMs: ms, p50Ms: ms, p95Ms: ms, p99Ms: ms };
};
const real = (k: string) => (k === 'cluster.resolved' ? 'cluster' : k) as keyof Fact;
const pass = (raw: unknown) => {
  const fs = (JSON.parse(String(raw ?? '[]')) as FilterExpr[]).filter(x => x.k !== 'kind');
  return (x: Fact) => fs.every(c => (c.op === '=' ? String(x[real(c.k)]) === c.v[0] : String(x[real(c.k)]) !== c.v[0]));
};
function serve(p: Record<string, unknown>): SpansCompareResult {
  const keys = String(p.groupBy ?? '').split(',').filter(Boolean).map(k => (k === 'cluster' ? 'cluster.resolved' : k)).sort();
  const hit = FACTS.filter(pass(p.filters));
  const inA = pass(p.aFilters), inB = p.bFilters ? pass(p.bFilters) : null;
  const both = (fs: Fact[]) => ({ a: side(fs.filter(inA)), ...(inB ? { b: side(fs.filter(inB)) } : {}) });
  const any = hit.filter(x => inA(x) || (inB?.(x) ?? false));
  const groups = new Map<string, Fact[]>();
  for (const x of keys.length ? any : []) {
    const g = JSON.stringify(keys.map(k => String(x[real(k)])));
    groups.set(g, [...(groups.get(g) ?? []), x]);
  }
  return {
    keys, rows: [...groups].map(([k, v]) => ({ key: JSON.parse(k) as string[], class: 'enough' as const, ...both(v) })),
    total: { groups: groups.size, ...both(any) }, rankBy: inB ? 'contribution' : 'duration', minSamples: { p50: 20, p95: 200, p99: 1000 },
    weight: { mode: 'off', applied: false, rules: 0, coversRange: false },
  };
}

// ── Kurulum ─────────────────────────────────────────────────────────────────
let root: Root | null = null;
let host: HTMLDivElement | null = null;
const settle = (ms = 30) => act(async () => { await new Promise(r => setTimeout(r, ms)); });
async function until(pred: () => boolean, what: string) {
  for (let i = 0; i < 150; i++) { if (pred()) return; await settle(20); }
  throw new Error(`beklenen gelmedi: ${what}\n${host!.textContent!.slice(-900)}`);
}
async function open(url: string) {
  act(() => { root?.unmount(); }); host?.remove();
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
const BASE: FilterExpr[] = [{ k: 'kind', op: 'IN', v: ['server', 'consumer'] }];
const eq = (k: string, v: string): FilterExpr => ({ k, op: '=', v: [v] });
const SIDES = { a: [eq('cluster', 'east')], b: [eq('cluster', 'west')] };
const link = (q: Partial<BuilderQuery>, ab?: unknown, range = '1h') => {
  const st: BuilderState = { ...defaultBuilderState(), viz: 'dims', queries: [{ ...blankQuery('A'), agg: 'p95', filters: BASE, ...q }] };
  return `/explore?q=${encodeURIComponent(encodeBuilder(st))}${ab ? `&ab=${encodeURIComponent(JSON.stringify(ab))}` : ''}&range=${range}`;
};
const table = () => host!.querySelector('table[aria-label="A / B difference"]');
const heads = () => [...(table()?.querySelectorAll('thead th') ?? [])].map(h => h.textContent!.replace(/[▲▼↕⋯]/g, '').trim()).filter(Boolean);
const bodyRows = () => [...(table()?.querySelectorAll('tbody tr') ?? [])].map(r => [...r.querySelectorAll('td')].map(c => c.textContent!.trim()));
const has = (text: string) => () => bodyRows().some(r => r[0] === text);
const btn = (text: string) => [...host!.querySelectorAll('button')].find(b => b.textContent!.trim() === text || b.getAttribute('aria-label') === text) as HTMLButtonElement;
const click = (b: HTMLElement) => act(async () => { b.click(); });
const sp = () => new URLSearchParams(window.location.search);
const query = () => decodeBuilder(sp().get('q')!)!.queries[0];
const urlAb = () => JSON.parse(sp().get('ab') ?? 'null') as unknown;
const compares = () => m.calls.filter(c => c.name === 'spansCompare');
const at = (id: string) => host!.querySelector(`[data-testid="${id}"]`);

beforeEach(() => { m.calls = []; m.compare = p => Promise.resolve(serve(p)); localStorage.clear(); });
afterEach(() => { act(() => { root?.unmount(); }); host?.remove(); root = null; host = null; document.body.innerHTML = ''; });

describe('Explore S6 — A / B farkı', () => {
  it('🔴 iki satırdan seçim: ortak değer süzgece, farklı olan taraflara; tablo, cümle, uyarı', async () => {
    await open(link({ splitBy: ['cluster', NS] }));
    await until(() => !!btn('east · shop: use as A'), 'seçim düğmesi');
    const len = window.history.length;
    await click(btn('east · shop: use as A'));
    expect(at('ab-pick')!.textContent).toBe('A is east · shop. Now press B on another row.');
    expect(btn('east · shop: use as A').getAttribute('aria-pressed')).toBe('true');
    await click(btn('west · shop: use as B'));
    await until(has('checkout'), 'A/B satırı');
    expect(window.history.length).toBe(len + 1);
    expect(urlAb()).toEqual(SIDES);
    expect(query()).toMatchObject({ splitBy: ['service.name'], filters: [...BASE, eq(NS, 'shop')] });
    expect(compares().at(-1)!.arg).toMatchObject({
      groupBy: 'service.name', aFilters: JSON.stringify(SIDES.a), bFilters: JSON.stringify(SIDES.b), clusterRule: 1 });
    expect(heads()).toEqual(['Service', 'A (p95)', 'B (p95)', 'Difference (B − A)', 'Stored requests A / B', 'Errors (count) A / B', 'Traces']);
    expect(bodyRows().map(r => r.slice(0, 7))).toEqual([
      ['checkout', '90ms', '300ms', '+210ms · +233%', '900 / 500', '9 / 1', 'AB'],
      ['cart', '100ms', '105ms', '+5.0ms · +5%', '700 / 600', '2 / 0', 'AB'],
    ]);
    expect(at('ab-summary')!.textContent).toBe('B (west) is 200ms slower than A (east): A 100ms, B 300ms. Largest difference: checkout, +210ms.');
    expect(at('ab-trust')!.textContent).toContain('Do not trust this duration difference yet.');
    // Renk yalnız ±%20 üstünde.
    expect([...table()!.querySelectorAll('.explore-delta')].map(e => e.className)).toEqual(['explore-delta delta-bad', 'explore-delta delta-none']);
  }, 30000);

  it('🔴 paylaşılan link ve yeniden yükleme aynı karşılaştırmayı açar; Geri tek nüfusa döner', async () => {
    await open(link({ splitBy: ['cluster'] }));
    await until(() => !!btn('east: use as A'), 'tablo');
    await click(btn('west: use as B')); // sıra serbest: önce B
    await click(btn('east: use as A'));
    await until(has('shop'), 'A/B');
    const url = window.location.pathname + window.location.search;
    const shown = bodyRows();
    await act(async () => { window.history.back(); });
    await until(() => !table() && !!btn('east: use as A'), 'geri');
    expect(sp().get('ab')).toBeNull();
    await open(url);
    await until(has('shop'), 'yeniden yükleme');
    expect(bodyRows()).toEqual(shown);
    await settle(350);
    expect(window.location.pathname + window.location.search).toBe(url);
  }, 30000);

  it('az kayıtlı satır sonda, renksiz, "few requests"; yön değişse de sonda; tek taraflı adıyla', async () => {
    await open(link({ splitBy: ['service.name'] }, SIDES));
    await until(has('mailer'), 'satır');
    expect(bodyRows().map(r => [r[0], r[1], r[2], r[3]])).toEqual([
      ['checkout', '90ms', '300ms', '+210ms · +233%'], ['cart', '100ms', '105ms', '+5.0ms · +5%'],
      ['auth', '20ms', 'none', 'only in A'], ['mailer', '900ms', '50ms', 'few requests']]);
    expect(at('ab-low')!.textContent).toBe('1 row has few requests and is not ranked.');
    const n = compares().length;
    for (const label of ['Difference', 'A (p95)', 'Stored requests', 'Service']) {
      const th = [...table()!.querySelectorAll('thead th')].find(h => h.textContent!.includes(label))!;
      for (let i = 0; i < 2; i++) {
        await click((th.querySelector('button') ?? th) as HTMLElement);
        expect(bodyRows().at(-1)![0], label).toBe('mailer');
      }
    }
    expect(compares()).toHaveLength(n);
  }, 30000);

  it('değere basınca inilir, taraflar durur; trace bağlantısı tarafın ve satırın süzgecini taşır', async () => {
    await open(link({ splitBy: ['service.name'] }, SIDES));
    await until(has('checkout'), 'satır');
    const hrefs = [...table()!.querySelectorAll('tbody tr')][0].querySelectorAll('a');
    const fs = (a: Element) => JSON.parse(new URL((a as HTMLAnchorElement).href).searchParams.get('filters')!) as unknown;
    expect(hrefs).toHaveLength(2);
    expect(fs(hrefs[1])).toEqual([...BASE, eq('cluster.resolved', 'west'), eq('service.name', 'checkout')]);
    await click(btn('checkout'));
    await until(has('POST /pay'), 'endpoint');
    expect(urlAb()).toEqual(SIDES);
    expect(query()).toMatchObject({ splitBy: ['name'], filters: [...BASE, eq('service.name', 'checkout')] });
  }, 30000);

  it('elle seçim: taraflar dolana dek tek nüfus; değiştir ve kapat', async () => {
    await open(link({ splitBy: ['service.name'] }));
    await until(() => !!btn('Compare A and B'), 'düğme');
    const len = window.history.length;
    await click(btn('Compare A and B'));
    await until(() => !!at('ab-bar'), 'çubuk');
    expect(urlAb()).toEqual({ a: [], b: [] });
    expect(table()).toBeNull();
    expect(at('ab-bar')!.textContent).toContain('Add at least one filter to both A and B');
    expect(compares().every(c => c.arg.aFilters === undefined)).toBe(true);
    await click(btn('Close the comparison'));
    expect(at('ab-bar')).toBeNull();
    expect(window.history.length).toBe(len);

    await open(link({ splitBy: ['service.name'] }, SIDES));
    await until(has('checkout'), 'A/B');
    await click(btn('Swap A and B'));
    await until(() => at('ab-summary')?.textContent!.includes('slower') ?? false, 'yer değişti');
    expect(urlAb()).toEqual({ a: SIDES.b, b: SIDES.a });
    await click(btn('Close the comparison'));
    await until(() => !!btn('east: use as A'), 'kapandı');
    expect(query().splitBy).toEqual(['cluster']);
    expect(sp().get('ab')).toBeNull();
  }, 30000);

  it('bir taraf boş: sebep yazılır, fark ve tablo yok; cluster\'ı belli olmayanlara geçilir', async () => {
    await open(link({ splitBy: ['service.name'] }, { a: SIDES.a, b: [eq('cluster', 'north')] }));
    await until(() => !!at('ab-empty'), 'boş taraf');
    expect(at('ab-empty')!.textContent).toMatch(/B \(north\) has no records.*other side has 2\.1K.*without a known cluster/);
    expect([table(), at('ab-summary'), at('ab-trust')]).toEqual([null, null, null]);
    await click(btn('Show records without a cluster'));
    await until(() => sp().get('ab') === null, 'kapandı');
    expect(query()).toMatchObject({ splitBy: ['service.name'], filters: [...BASE, eq('cluster', '')] });
  }, 30000);

  it('hata: tablo sunucunun cümlesini yazar, cümle ve sayı yok', async () => {
    m.compare = () => Promise.reject(new Error('HTTP 504: {"code":"timeout","error":"Too slow.","errorTr":"Uzun sürdü."}'));
    await open(link({ splitBy: ['service.name'] }, SIDES));
    await until(() => !!table()?.textContent!.includes('Too slow.'), 'hata');
    expect(at('ab-summary')).toBeNull();
  }, 30000);

  it('🔴 öteki görünümler tarafları ne okur ne adrese yazar', async () => {
    await open(link({ splitBy: ['service.name'] }, SIDES).replace(/q=[^&]+/, `q=${encodeURIComponent(encodeBuilder({ ...defaultBuilderState(), viz: 'table', queries: [{ ...blankQuery('A'), agg: 'p95' }] }))}`));
    await settle(400);
    expect(compares()).toHaveLength(0);
    expect(sp().get('ab')).toBeNull();
  }, 30000);
});
