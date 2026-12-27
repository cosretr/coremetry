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
import type { FilterExpr, SpansCompareResult, SpansCompareSide, SpansContributionResult } from '@/lib/types';

const m = vi.hoisted(() => ({
  calls: [] as Array<{ name: string; arg: Record<string, unknown>; signal?: AbortSignal }>,
  why: null as null | ((p: Record<string, unknown>) => Promise<unknown>),
  compare: null as null | ((p: Record<string, unknown>, signal?: AbortSignal) => Promise<unknown>),
}));
vi.mock('@/lib/api', () => {
  const stub: Record<string, (a: Record<string, unknown>, s?: AbortSignal) => Promise<unknown>> = {
    spansCompare: (p, s) => m.compare!(p, s),
    spansContribution: p => m.why!(p),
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
const real = (k: string) => (k === 'cluster.resolved' ? 'cluster' : k === 'op_group' ? 'name' : k) as keyof Fact;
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

// "Fark nereden geliyor?" ucu: katkı formülü sunucudakiyle aynı (yalnız başarılılar).
function serveWhy(p: Record<string, unknown>): SpansContributionResult {
  const hit = FACTS.filter(pass(p.filters)), diff = !!p.bFilters;
  const inA = hit.filter(pass(p.aFilters)), inB = diff ? hit.filter(pass(p.bFilters)) : [];
  const ok = (fs: Fact[]) => fs.reduce((s, x) => s + x.n - x.err, 0);
  const sum = (fs: Fact[]) => fs.reduce((s, x) => s + (x.n - x.err) * (diff ? x.ms : x.ms > 200 ? 1 : 0), 0);
  const sd = (fs: Fact[], all: Fact[]) => (ok(fs) ? { count: ok(fs), effective: ok(fs), share: ok(fs) / ok(all), value: sum(fs) / ok(fs) } : undefined);
  const A = sd(inA, inA)!, B = sd(inB, inB);
  const dims = ['cluster.resolved', NS, 'service.name', 'resource.k8s.pod.name', 'op_group'].map(key => {
    const at = (x: Fact) => (key.includes('pod') ? `${x.cluster}-${x['service.name']}-0` : String(x[real(key)]));
    const rows = [...new Set([...inA, ...inB].map(at))].map(value => {
      const a = sd(inA.filter(x => at(x) === value), inA), b = sd(inB.filter(x => at(x) === value), inB);
      const slowShare = diff ? undefined : (a!.count * a!.value) / (A.count * A.value);
      return {
        value, a, b, slowShare,
        contribution: diff ? (b ? b.share * (b.value - A.value) : 0) - (a ? a.share * (a.value - A.value) : 0) : slowShare! - a!.share,
        own: a && b ? b.share * (b.value - a.value) : undefined, mix: a && b ? (b.share - a.share) * (a.value - A.value) : undefined,
      };
    }).sort((x, y) => Math.abs(y.contribution) - Math.abs(x.contribution));
    return { key, groups: rows.length, common: rows.filter(r => r.a && r.b).length, rows };
  });
  return {
    mode: diff ? 'diff' : 'concentration', measure: diff ? 'duration' : 'slow', population: 'success', thresholdMs: diff ? undefined : 200,
    a: A, b: B, difference: B ? B.value - A.value : null, dims, minSamples: 200, weight: { mode: 'off', applied: false, rules: 0, coversRange: false },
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
const whys = () => m.calls.filter(c => c.name === 'spansContribution');
const whyRow = (dim: string) => [...(at('why-panel')?.querySelectorAll('tbody tr') ?? [])].map(r => [...r.querySelectorAll('td')].map(c => c.textContent!.trim())).find(r => r[0] === dim)?.slice(1);
const at = (id: string) => host!.querySelector(`[data-testid="${id}"]`);

beforeEach(() => { m.calls = []; m.compare = p => Promise.resolve(serve(p)); m.why = p => Promise.resolve(serveWhy(p)); localStorage.clear(); });
afterEach(() => { act(() => { root?.unmount(); }); host?.remove(); root = null; host = null; document.body.innerHTML = ''; });

const WHY = 'Where does the difference come from?';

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
      ['checkout', '90 ms', '300 ms', '+210 ms · +233%', '900 / 500', '9 / 1', 'AB'],
      ['cart', '100 ms', '105 ms', '+5 ms · +5%', '700 / 600', '2 / 0', 'AB'],
    ]);
    expect(at('ab-summary')!.textContent).toBe('B (west) is 200 ms slower than A (east): A 100 ms, B 300 ms. Largest difference: checkout, +210 ms.');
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
      ['checkout', '90 ms', '300 ms', '+210 ms · +233%'], ['cart', '100 ms', '105 ms', '+5 ms · +5%'],
      ['auth', '20 ms', 'none', 'only in A'], ['mailer', '900 ms', '50 ms', 'few requests']]);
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

describe('Explore S7 — Fark nereden geliyor?', () => {
  it('🔴 sayfa açılışında istenmez; düğmeyle açılır, beş boyutu ve cümleyi yazar; değere basınca inilir', async () => {
    await open(link({ splitBy: ['service.name'] }, SIDES));
    await until(() => !!btn(WHY), 'düğme');
    await settle(400);
    expect(whys()).toHaveLength(0);
    await click(btn(WHY));
    await until(() => !!at('why-sentence'), 'panel');
    expect(whys()).toHaveLength(1);
    expect(whys()[0].arg).toMatchObject({ measure: 'duration', aFilters: JSON.stringify(SIDES.a), bFilters: JSON.stringify(SIDES.b), clusterRule: 1 });
    expect(whys()[0].arg).not.toHaveProperty('groupBy');
    expect(at('why-sentence')!.textContent).toMatch(/^Average duration of successful requests is 80\.9 ms in A and 155 ms in B: a difference of \+74\.3 ms\. The difference sits in one place: .*service checkout, endpoint POST \/pay\. For POST \/pay: the change in its own duration adds \+69\.9 ms/);
    expect(at('why-success')!.textContent).toContain('only successful requests are counted');
    expect(whyRow('Cluster')![0]).toBe('A and B are split by this dimension');
    expect(whyRow('Pod')![0]).toContain('A and B have no pod in common.');
    expect(whyRow('Service')).toEqual([expect.stringMatching(/^checkout\+6\d\.\d ms.*auth\+\d+\.\d ms.*only in A/), expect.stringMatching(/^\d+%/)]);
    await click([...at('why-panel')!.querySelectorAll('button')].find(b => b.textContent === 'POST /pay')!);
    await until(() => query().filters.length === 2, 'inme');
    expect(query().filters).toEqual([...BASE, eq('op_group', 'POST /pay')]);
    expect(urlAb()).toEqual(SIDES);
    await until(() => whyRow('Endpoint')?.[0] === 'In the filter: POST /pay', 'yeni panel');
    await click([...at('why-panel')!.querySelectorAll('button')].find(b => b.textContent === 'Close')!);
    expect(at('why-panel')).toBeNull();
  }, 30000);

  it('ölçü değişince ayrı okuma; ortak değeri olmayan boyuta bölünür; bölme panelin okumasını değiştirmez', async () => {
    await open(link({ splitBy: ['service.name'] }, SIDES));
    await until(() => !!btn(WHY), 'düğme');
    await click(btn(WHY));
    await until(() => !!at('why-sentence'), 'panel');
    await click(btn('Show the slowest on each side'));
    await until(() => query().splitBy[0] === 'resource.k8s.pod.name', 'pod');
    await settle(100);
    expect(whys()).toHaveLength(1);
    await click(btn('Share of slow requests'));
    await until(() => whys().length === 2, 'ikinci ölçü');
    expect(whys()[1].arg).toMatchObject({ measure: 'slow' });
  }, 30000);

  it('A/B yokken aynı düğme yavaş isteklerin yoğunlaştığı değerleri gösterir', async () => {
    await open(link({ splitBy: ['cluster'] }));
    await until(() => !!btn('Where are slow requests concentrated?'), 'düğme');
    await click(btn('Where are slow requests concentrated?'));
    await until(() => !!at('why-sentence'), 'panel');
    expect(whys()[0].arg).not.toHaveProperty('measure');
    expect(at('why-sentence')!.textContent).toMatch(/^Requests slower than 200 ms are 1\d\.\d% of successful requests\. Most slow requests are in one place: cluster west \(97\.\d%\)/);
    expect(whyRow('Service')![0]).toMatch(/^checkout97\.\d%\(usually/);
  }, 30000);

  it('hata: sunucunun cümlesi, yarım liste yok; yeniden dene', async () => {
    m.why = () => Promise.reject(new Error('HTTP 413: {"code":"memory","error":"Too much memory.","errorTr":"Bellek yetmedi."}'));
    await open(link({ splitBy: ['service.name'] }, SIDES));
    await until(() => !!btn(WHY), 'düğme');
    await click(btn(WHY));
    await until(() => !!at('why-panel')?.textContent!.includes('Too much memory.'), 'hata');
    expect(at('why-panel')!.querySelector('table')).toBeNull();
    m.why = p => Promise.resolve(serveWhy(p));
    await click(btn('Try again'));
    await until(() => !!at('why-sentence'), 'yeniden');
  }, 30000);
});

describe('Explore S8 — uzun aralıkta önce son 1 saat', () => {
  const HOUR = 3_600e9;
  const span = (c: { arg: Record<string, unknown> }) => Math.round((Number(c.arg.to) - Number(c.arg.from)) / HOUR);
  // Tamamı elle bırakılır; son 1 saat hemen döner.
  const gated = () => {
    const g: { done: Array<() => void>; fail: Array<(e: Error) => void> } = { done: [], fail: [] };
    m.compare = p => (Math.round((Number(p.to) - Number(p.from)) / HOUR) === 1 ? Promise.resolve(serve(p))
      : new Promise((ok, no) => { g.done.push(() => ok(serve({ ...p, filters: '[]' }))); g.fail.push(no); }));
    return g;
  };

  it('🔴 sırayla iki okuma; ilk bölüm adıyla görünür, tamamı gelince yerini alır', async () => {
    const g = gated();
    await open(link({ splitBy: ['service.name'] }, SIDES, '24h'));
    await until(has('checkout'), 'ilk bölüm');
    expect(compares().map(span)).toEqual([1, 24]);
    expect(compares()[0].arg.to).toBe(compares()[1].arg.to);
    expect(at('dims-partial')!.textContent).toBe('Only the last hour for now. The rest of the time range is loading.');
    expect(btn(WHY)).toBeUndefined(); // panel bütün aralığı okur, yarım bölümün yanında açılmaz
    await act(async () => { g.done[0](); });
    await until(() => !at('dims-partial'), 'tamamı');
    expect(has('checkout')()).toBe(true);
    expect(btn(WHY)).toBeTruthy();
    expect(compares()).toHaveLength(2);
  }, 30000);

  it('🔴 tamamı süre sınırını aşarsa ilk bölüm sebebiyle kalır; yeniden denenir', async () => {
    const g = gated();
    await open(link({ splitBy: ['service.name'] }, SIDES, '24h'));
    await until(has('checkout'), 'ilk bölüm');
    await act(async () => { g.fail[0](new Error('HTTP 504: {"code":"timeout","error":"Too slow.","errorTr":"Yavaş."}')); });
    await until(() => !!at('dims-partial')?.textContent!.includes('Too slow.'), 'sebep');
    expect(at('dims-partial')!.textContent).toContain('Only the last hour is shown.');
    expect(has('checkout')()).toBe(true);
    await click(btn('Try again'));
    await until(() => g.done.length === 2, 'ikinci deneme');
    await act(async () => { g.done[1](); });
    await until(() => !at('dims-partial'), 'tamamı');
  }, 30000);

  it('sayfadan çıkınca süren okuma iptal edilir; kısa aralıkta tek okuma', async () => {
    gated();
    await open(link({ splitBy: ['service.name'] }, SIDES, '24h'));
    await until(() => compares().length === 2, 'tamamının isteği');
    act(() => { root!.unmount(); }); root = null;
    expect(compares()[1].signal!.aborted).toBe(true);
    m.calls = [];
    m.compare = p => Promise.resolve(serve(p));
    await open(link({ splitBy: ['service.name'] }, SIDES, '1h'));
    await until(has('checkout'), 'satır');
    expect(compares().map(span)).toEqual([1]);
    expect(at('dims-partial')).toBeNull();
  }, 30000);

  it('ilk bölüm boşsa ya da düşerse gösterilmez, tamamı yine istenir', async () => {
    for (const bad of [() => Promise.resolve({ ...serve({}), rows: [], total: { groups: 0, a: side([]), b: side([]) } }), () => Promise.reject(new Error('HTTP 504: x'))]) {
      m.calls = [];
      m.compare = p => (Math.round((Number(p.to) - Number(p.from)) / HOUR) === 1 ? bad() : new Promise(() => {}));
      await open(link({ splitBy: ['service.name'] }, SIDES, '24h'));
      await until(() => compares().length === 2, 'tamamının isteği');
      await settle();
      expect(at('dims-partial')).toBeNull();
      expect(at('ab-empty')).toBeNull();
    }
  }, 30000);
});
