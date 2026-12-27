// @vitest-environment jsdom
//
// Explore.filterPin.test.tsx — filtre çubuğu FAZ 4 (Explore) PİN testi.
// Geçişten ÖNCE eski kodda (FilterQueryBox) yeşil yazıldı; geçişten sonra
// (FilterBar çipleri) aynı istek ve URL çıktısını bekler. GERÇEK sayfa monte
// edilir, yalnız `@/lib/api` sahte. Explore sorguyu ANINDA atar (Run düğmesi
// yok): süzgeç değişikliği traces / repeats'te hemen, metrik kipinde 300 ms
// gecikmeyle bir tur. Sorgu çağrıları kaydedilir; öneri uçları
// ve kabuk istekleri sorgu turu sayılmaz.
import '@/test/pageJsdom'; // statik sayfa import'undan ÖNCE
import '@/test/radixJsdom';
import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act } from 'react';
import { BrowserRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ConfirmProvider } from '@/components/ui/ConfirmDialog';
import ExplorePage from './Explore';
import { encodeBuilder } from './explore/urlCodec';
import { blankQuery, defaultBuilderState } from './explore/model';
import type { FilterExpr } from '@/lib/types';

const m = vi.hoisted(() => ({ calls: [] as Array<{ name: string; arg: Record<string, unknown> }> }));
// Sorgu turu uçları; kabuk istekleri (ortam, tercih, kayıtlı görünüm …) ve
// öneri uçları (attributeKeys / attributeValues / serviceNames) sayılmaz.
const QUERY = new Set(['traces', 'spanRepeats', 'spanMetric', 'resolveMetric', 'spanMetricTopN', 'metricQuery', 'services']);

vi.mock('@/lib/api', () => {
  const traces = [{ traceId: '0'.repeat(32), serviceName: 'svc-a', rootName: 'GET /a', startTime: 1.7e18, durationMs: 12, spanCount: 4, hasError: false }];
  const stub: Record<string, (...a: unknown[]) => Promise<unknown>> = {
    traces: () => Promise.resolve({ traces, hasMore: false }),
    spanRepeats: () => Promise.resolve([]),
    services: () => Promise.resolve([{ name: 'svc-a' }]),
    attributeKeys: () => Promise.resolve([{ key: 'http.method', count: 10 }]),
    attributeValues: () => Promise.resolve([{ value: 'GET', count: 3 }]),
    operationNames: () => Promise.resolve({ names: [], total: 0 }),
    spanMetric: () => Promise.resolve({ series: [] }),
    resolveMetric: () => Promise.resolve({ series: [], exemplars: [] }),
    savedViews: () => Promise.resolve([]),
    serviceNames: () => Promise.resolve({ names: ['svc-a'], total: 1 }),
    listSLOs: () => Promise.resolve([]),
    serviceDeploys: () => Promise.resolve([]),
    listEvents: () => Promise.resolve([]),
  };
  return {
    api: new Proxy({}, {
      get: (_t, k: string) => (...a: unknown[]) => {
        m.calls.push({ name: k, arg: (a[0] ?? {}) as Record<string, unknown> });
        return (stub[k] ?? (() => Promise.resolve({})))(...a);
      },
    }),
    isCanceled: () => false,
  };
});
vi.mock('@/components/AuthProvider', () => ({
  useAuth: () => ({ user: { username: 'op', role: 'viewer' }, loading: false }),
}));

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

let root: Root | null = null;
let host: HTMLDivElement | null = null;
const settle = (ms = 40) => act(async () => { await new Promise(r => setTimeout(r, ms)); });

async function mount(url: string) {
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

/** Beklenen sorgu çağrısı gelene kadar bekle (sabit süre değil). */
async function waitFor(pred: () => boolean, what: string) {
  for (let i = 0; i < 100; i++) {
    if (pred()) return;
    await settle(20);
  }
  throw new Error(`beklenen gelmedi: ${what} [${m.calls.map(c => c.name).join(',')}]`);
}

const queryCalls = () => m.calls.filter(c => QUERY.has(c.name));
const named = (n: string) => m.calls.filter(c => c.name === n);
/** Zaman sınırları (ns / ms) çalışmaya göre değişir; pin şekli tutar. */
const norm = (a: unknown) => JSON.parse(JSON.stringify(a, (_k, v) => (typeof v === 'number' && v > 1e9 ? 'T' : v)));
const url = () => new URLSearchParams(window.location.search);
const removeBtn = (k: string) => [...host!.querySelectorAll('button')].find(b => {
  const a = b.getAttribute('aria-label') ?? '';
  return a.startsWith('Remove') && a.includes(k);
}) as HTMLButtonElement;

beforeEach(() => { m.calls = []; try { localStorage.clear(); } catch { /* özel pencere */ } });
afterEach(() => {
  act(() => { root?.unmount(); });
  host?.remove();
  root = null; host = null;
  document.body.innerHTML = '';
});

const F: FilterExpr[] = [
  { k: 'http.method', op: '=', v: ['GET'] },
  { k: 'service.name', op: '!=', v: ['svc-a'] },
];
const enc = (f: FilterExpr[]) => encodeURIComponent(JSON.stringify(f));

describe('Explore süzgeç pini — istek + URL (FAZ 4 öncesi ve sonrası aynı)', () => {
  it('traces: açılış, çip kaldırma, limit', async () => {
    await mount(`/explore?result=traces&filters=${enc(F)}&range=1h`);
    await waitFor(() => named('traces').length === 1, 'traces açılış');
    await settle();
    expect(queryCalls().map(c => c.name).sort()).toEqual(['services', 'traces']);
    const t0 = named('traces')[0].arg;
    expect(norm(t0)).toMatchInlineSnapshot(`
      {
        "count": "skip",
        "filters": "[{"k":"http.method","op":"=","v":["GET"]},{"k":"service.name","op":"!=","v":["svc-a"]}]",
        "from": "T",
        "limit": 50,
        "order": "desc",
        "sort": "time",
        "to": "T",
      }
    `);
    expect(t0.filters).toBe(JSON.stringify(F));
    expect(t0.dsl).toBeUndefined();
    expect([t0.sort, t0.order, t0.limit, t0.count, t0.extraAttrs]).toEqual(['time', 'desc', 50, 'skip', undefined]);
    expect(url().get('result')).toBe('traces');
    expect(url().get('filters')).toBe(JSON.stringify(F));
    expect(url().get('range')).toBe('1h');
    expect([...url().keys()].sort()).toEqual(['filters', 'range', 'result']);

    act(() => removeBtn('service.name').click());
    await waitFor(() => named('traces').length === 2, 'traces kaldırma');
    await settle();
    expect(named('traces').length).toBe(2);
    expect(named('traces')[1].arg.filters).toBe(JSON.stringify([F[0]]));
    expect(url().get('filters')).toBe(JSON.stringify([F[0]]));

    act(() => removeBtn('http.method').click());
    await waitFor(() => named('traces').length === 3, 'traces son çip');
    expect(named('traces')[2].arg.filters).toBeUndefined();
    await settle();
    expect(url().get('filters')).toBeNull();
    expect(url().get('result')).toBe('traces');

    const sel = [...host!.querySelectorAll('select')].find(s => [...s.options].some(o => o.value === '100')) as HTMLSelectElement;
    act(() => { sel.value = '100'; sel.dispatchEvent(new Event('change', { bubbles: true })); });
    await waitFor(() => named('traces').length === 4, 'traces limit');
    expect(named('traces')[3].arg.limit).toBe(100);
    await settle();
    expect(url().get('limit')).toBe('100');
    expect(named('traces').length).toBe(4);
  }, 30000);

  it('repeats: açılış ve çip kaldırma', async () => {
    await mount(`/explore?result=repeats&filters=${enc(F)}&groupBy=db.statement&minRepeats=10&range=1h`);
    await waitFor(() => named('spanRepeats').length === 1, 'repeats açılış');
    await settle();
    expect(queryCalls().map(c => c.name).sort()).toEqual(['services', 'spanRepeats']);
    const r0 = named('spanRepeats')[0].arg;
    expect(norm(r0)).toMatchInlineSnapshot(`
      {
        "filters": "[{"k":"http.method","op":"=","v":["GET"]},{"k":"service.name","op":"!=","v":["svc-a"]}]",
        "from": "T",
        "groupBy": [
          "db.statement",
        ],
        "minRepeats": 10,
        "to": "T",
      }
    `);
    expect(r0.filters).toBe(JSON.stringify(F));
    expect(r0.groupBy).toEqual(['db.statement']);
    expect(r0.minRepeats).toBe(10);
    expect([...url().keys()].sort()).toEqual(['filters', 'groupBy', 'minRepeats', 'range', 'result']);

    act(() => removeBtn('http.method').click());
    await waitFor(() => named('spanRepeats').length === 2, 'repeats kaldırma');
    await settle();
    expect(named('spanRepeats').length).toBe(2);
    expect(named('spanRepeats')[1].arg.filters).toBe(JSON.stringify([F[1]]));
    expect(url().get('filters')).toBe(JSON.stringify([F[1]]));
  }, 30000);

  it('traces advanced (DSL): açılış', async () => {
    await mount('/explore?result=traces&mode=advanced&dsl=duration%20%3E%20500ms&range=1h');
    await waitFor(() => named('traces').length === 1, 'dsl açılış');
    const t0 = named('traces')[0].arg;
    expect(t0.filters).toBeUndefined();
    expect(t0.dsl).toBe('duration > 500ms');
    await settle(400);
    expect(url().get('mode')).toBe('advanced');
    expect(url().get('dsl')).toBe('duration > 500ms');
    expect(named('traces').length).toBe(1);
  }, 30000);

  it('metrik (span sorgusu): açılış ve çip kaldırma ?q= ve fan-out', async () => {
    const st = defaultBuilderState();
    st.queries = [{ ...blankQuery('A'), filters: F }];
    const q = encodeBuilder(st);
    await mount(`/explore?q=${encodeURIComponent(q)}&range=1h`);
    const fan = () => m.calls.filter(c => ['spanMetric', 'resolveMetric', 'spanMetricTopN'].includes(c.name));
    await waitFor(() => fan().length >= 1, 'metrik açılış');
    await settle(400);
    const n0 = fan().length;
    expect(fan().map(c => c.name)).toMatchInlineSnapshot(`
      [
        "spanMetricTopN",
      ]
    `);
    expect(norm(fan()[0].arg)).toMatchInlineSnapshot(`
      {
        "agg": "count",
        "field": "duration_ms",
        "filters": "[{"k":"http.method","op":"=","v":["GET"]},{"k":"service.name","op":"!=","v":["svc-a"]}]",
        "from": "T",
        "step": 10,
        "to": "T",
      }
    `);
    expect(url().get('q')).toBe(q);
    expect(named('traces').length).toBe(0);

    act(() => removeBtn('http.method').click());
    await waitFor(() => fan().length > n0, 'metrik kaldırma');
    await settle(400);
    const last = JSON.stringify(fan().at(-1)!.arg);
    expect(norm(fan().at(-1)!.arg)).toMatchInlineSnapshot(`
      {
        "agg": "count",
        "field": "duration_ms",
        "filters": "[{"k":"service.name","op":"!=","v":["svc-a"]}]",
        "from": "T",
        "step": 10,
        "to": "T",
      }
    `);
    expect(last).not.toContain('http.method');
    expect(last).toContain('svc-a');
    const st2 = defaultBuilderState();
    st2.queries = [{ ...blankQuery('A'), filters: [F[1]] }];
    expect(url().get('q')).toBe(encodeBuilder(st2));
  }, 30000);
});
