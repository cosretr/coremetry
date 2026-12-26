// @vitest-environment jsdom
// S2 — sayfa düzeyi: "Diğer" satırı ve notu, "İlk" kutusu (Y6), satırdan
// trace'lere inişte cluster ve ortam.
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
import { blankQuery, defaultBuilderState, type BuilderState } from './explore/model';

const m = vi.hoisted(() => ({ calls: [] as Array<{ name: string; arg: Record<string, unknown> }> }));
vi.mock('@/lib/api', () => {
  const T = 1.7e18;
  const stub: Record<string, () => Promise<unknown>> = {
    spanMetricTopN: () => Promise.resolve({
      series: [{ groupKey: ['pod-a'], points: [{ time: T, value: 9 }] }], totalSeries: 6, exact: true,
      others: [{ time: T, value: 99 }], othersGroups: 5, belowMinCalls: 3, minCalls: 20,
    }),
    savedViews: () => Promise.resolve([]), listSLOs: () => Promise.resolve([]),
    serviceDeploys: () => Promise.resolve([]), listEvents: () => Promise.resolve([]),
    services: () => Promise.resolve([]), serviceNames: () => Promise.resolve({ names: [], total: 0 }),
    attributeKeys: () => Promise.resolve([]), attributeValues: () => Promise.resolve([]),
  };
  return {
    api: new Proxy({}, { get: (_t, k: string) => (...a: unknown[]) => {
      m.calls.push({ name: k, arg: (a[0] ?? {}) as Record<string, unknown> });
      return (stub[k] ?? (() => Promise.resolve({})))();
    } }),
    isCanceled: () => false,
  };
});
vi.mock('@/components/AuthProvider', () => ({ useAuth: () => ({ user: { username: 'op', role: 'viewer' }, loading: false }) }));
(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

let root: Root | null = null;
let host: HTMLDivElement | null = null;
const settle = (ms = 30) => act(async () => { await new Promise(r => setTimeout(r, ms)); });

async function mount(over: Partial<BuilderState> = {}) {
  const st: BuilderState = {
    ...defaultBuilderState(), viz: 'table',
    queries: [{ ...blankQuery('A'), agg: 'p95', splitBy: ['k8s.pod.name'] }], ...over,
  };
  window.history.replaceState(null, '', `/explore?q=${encodeURIComponent(encodeBuilder(st))}&range=1h&env=uat&cluster=east`);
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
  for (let i = 0; i < 100 && !host.textContent!.includes('Other (5 groups)'); i++) await settle();
}
const rows = () => [...host!.querySelectorAll('tbody tr')];
const topSelect = () => [...host!.querySelectorAll('select')].find(s => [...s.options].map(o => o.value).join() === '5,10,20,50')!;

beforeEach(() => { m.calls = []; localStorage.clear(); });
afterEach(() => { act(() => { root?.unmount(); }); host?.remove(); root = null; host = null; document.body.innerHTML = ''; });

describe('Explore S2', () => {
  it('"Diğer" son satır, sayısı ve notu yazılı; süzgeç ve trace inişi yok', async () => {
    await mount();
    const rs = rows();
    expect(rs.map(r => r.querySelector('b')!.textContent)).toEqual(['pod=pod-a', 'Other (5 groups)']); // değeri büyük, yine sonda
    expect(host!.querySelector('.explore-notes')!.textContent).toMatch(/3 groups have fewer than 20 stored spans.*2 more groups/);
    const btns = [...rs[1].querySelectorAll('button')];
    expect(btns).toHaveLength(1); // ⊕ / ⊖ yok
    expect(btns[0].disabled).toBe(true);
    expect(rs[0].querySelectorAll('button')).toHaveLength(3); // klasik üç eylem duruyor
  }, 30000);

  it('🔴 Y6: "İlk" kutusu gerçekte çizilen sayıyı (50) yazar', async () => {
    await mount();
    expect(topSelect().value).toBe('50');
    expect(m.calls.find(c => c.name === 'spanMetricTopN')!.arg.top).toBeUndefined();
  }, 30000);

  it('seçilen N sunucuya gider; formül varken gitmez', async () => {
    await mount({ topN: 5 });
    expect(topSelect().value).toBe('5');
    expect(m.calls.find(c => c.name === 'spanMetricTopN')!.arg.top).toBe(5);
    act(() => { root!.unmount(); }); host!.remove(); m.calls = [];
    await mount({ topN: 5, formula: 'A * 2' });
    expect(m.calls.find(c => c.name === 'spanMetricTopN')!.arg.top).toBeUndefined();
  }, 30000);

  it('🔴 trace bağlantısı cluster ve ortamı taşır', async () => {
    await mount();
    // Testte rota yok: sayfa /traces'te de çizili kalıp adresini geri yazar; ilk gidilen adres okunur.
    const push = vi.spyOn(window.history, 'pushState');
    act(() => { [...rows()[0].querySelectorAll('button')][2].click(); });
    await settle();
    const to = new URL(String(push.mock.calls[0]?.[2]), 'http://x');
    push.mockRestore();
    const p = to.searchParams;
    expect(to.pathname).toBe('/traces');
    expect([p.has('cluster'), p.get('env'), p.get('range')]).toEqual([false, 'uat', '1h']);
    expect(JSON.parse(p.get('filters')!)).toContainEqual({ k: 'cluster.resolved', op: '=', v: ['east'] });
    expect(p.get('filters')).toContain('pod-a');
  }, 30000);
});
