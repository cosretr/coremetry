// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { blankMxQuery, withMetric, type MxQuery } from '@/lib/metricsExplorer/model';

const m = vi.hoisted(() => ({ promql: [] as Record<string, unknown>[], supported: true, fail: false }));
vi.mock('@/lib/api', async (importOriginal) => {
  const mod = await importOriginal<Record<string, unknown>>();
  return {
    ...mod,
    api: {
      ...(mod.api as Record<string, unknown>),
      metricsDiscoverLabels: () => Promise.resolve(m.supported
        ? { supported: true, labels: ['__name__', 'http_route', 'le', 'service_name', 'zone'].map(name => ({ name })), hasMore: false, partial: false, limit: 200, valueCounts: false, windowSec: 86400 }
        : { supported: false, reason: 'Yalnız VictoriaMetrics' }),
      metricPromql: (p: { from: number }) => {
        m.promql.push(p);
        if (m.fail) return Promise.reject(new Error('HTTP 502: {"error":"kaynak yok"}'));
        const s = (v: string, y: number) => ({ groupKey: [`service_name="${v}"`], points: [{ time: p.from, value: y }] });
        return Promise.resolve({ series: [s('stock-api', 4), s('orders-api', 9)], meta: { source: 'vm', tookMs: 1, seriesShown: 2, seriesTotal: 57, truncated: true, partial: false } });
      },
    },
  };
});
import { BreakdownPanel } from './BreakdownPanel';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = class { observe() {} unobserve() {} disconnect() {} };
let root: Root; let host: HTMLDivElement; let next: MxQuery | null;
beforeEach(() => { host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host); m.promql = []; m.supported = true; m.fail = false; next = null; });
afterEach(() => { act(() => root.unmount()); host.remove(); });

const base = withMetric(blankMxQuery('A'), 'http_requests_total', 'counter');
async function mount(q: MxQuery = base, url = '/metrics') {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => {
    root.render(<QueryClientProvider client={qc}><MemoryRouter initialEntries={[url]}><BreakdownPanel query={q} onQuery={n => { next = n; }} from={1_700_000_000e9} to={1_700_003_600e9} cluster="acme-1" /></MemoryRouter></QueryClientProvider>);
  });
  for (let i = 0; i < 3; i++) await act(async () => { await new Promise(r => setTimeout(r, 0)); });
}
const byLabel = (l: string) => document.querySelector<HTMLElement>(`[aria-label="${l}"]`)!;

describe('BreakdownPanel', () => {
  it('tek sorgu, sunucuda ilk 20; tepesi yüksek olan önce; kaç değerden seçildiği yazar', async () => {
    await mount();
    expect(m.promql).toHaveLength(1);
    expect(m.promql[0]).toMatchObject({ query: 'sum by (service_name) (rate(http_requests_total[300s]))', limit: 20, rank: 'max', step: 60, cluster: 'acme-1' });
    expect([...document.querySelectorAll('[data-tile]')].map(x => x.getAttribute('data-tile'))).toEqual(['orders-api', 'stock-api']);
    expect(document.querySelector('[role="status"]')!.textContent).toBe('All on one scale: 0 – 9.00 · top 2 of 57 values by peak');
  });

  it('etiket seçimi sorguyu değiştirir; bağlantıdaki etiket açılır, bu metrikte yoksa ilk öneri', async () => {
    await mount(base, '/metrics?brk=zone');
    expect(m.promql[0].query).toContain('by (zone)');
    await act(async () => { [...document.querySelectorAll<HTMLElement>('[role="radio"]')].find(b => b.textContent === 'http_route')!.click(); });
    await act(async () => { await new Promise(r => setTimeout(r, 0)); });
    expect(m.promql.at(-1)!.query).toContain('by (http_route)');
    act(() => root.unmount()); root = createRoot(host); m.promql = [];
    await mount(base, '/metrics?brk=olmayan');
    expect(m.promql[0].query).toContain('by (service_name)');
  });

  it('Süz ve Dışla sorguya süzgeç yazar; süzülen etikete bir daha bölünmez', async () => {
    await mount();
    await act(async () => { byLabel('All except orders-api').click(); });
    expect(next!.filters).toEqual([{ k: 'service_name', op: '!=', v: 'orders-api' }]);
    await act(async () => { byLabel('Only orders-api').click(); });
    expect(next!.filters).toEqual([{ k: 'service_name', op: '=', v: 'orders-api' }]);
    act(() => root.unmount()); root = createRoot(host); m.promql = [];
    await mount(next!, '/metrics?brk=service_name');
    expect(m.promql[0].query).toBe('sum by (http_route) (rate(http_requests_total{service_name="orders-api"}[300s]))');
  });

  it('etiket listesi yoksa sorgu gitmez, elle seçim açık; okuma hatası söylenir', async () => {
    m.supported = false;
    await mount();
    expect(m.promql).toHaveLength(0);
    expect(document.body.textContent).toContain('No label to split by');
    act(() => root.unmount()); root = createRoot(host);
    await mount(base, '/metrics?brk=pod');
    expect(m.promql[0].query).toContain('by (pod)');
    act(() => root.unmount()); root = createRoot(host);
    m.supported = true; m.fail = true;
    await mount();
    expect(document.body.textContent).toContain('The data could not be read.');
    expect(document.body.textContent).not.toContain('HTTP 502');
  });
});
