// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { blankMxQuery, defaultMxModel, withMetric, type MxModel, type MxQuery } from '@/lib/metricsExplorer/model';

const m = vi.hoisted(() => ({ promql: [] as { query: string; from: number; to: number; limit?: number }[], rise: true, spread: false }));
vi.mock('@/lib/api', async (importOriginal) => {
  const mod = await importOriginal<Record<string, unknown>>();
  return {
    ...mod,
    api: {
      ...(mod.api as Record<string, unknown>),
      metricsDiscoverLabels: () => Promise.resolve({
        supported: true, labels: [{ name: 'zone' }, { name: 'http_route' }, { name: 'env', valueCount: 1 }, { name: 'service_name' }], hasMore: false, partial: false, limit: 200, valueCounts: false, windowSec: 86400,
      }),
      metricPromql: (p: { query: string; from: number; to: number; step: number }) => {
        m.promql.push(p);
        const rises = (sec: number) => m.rise && sec >= 1_700_001_800 && sec < 1_700_002_700;
        const line = (key: string, base: number, grows: boolean) => {
          const points = [];
          for (let t = p.from; t <= p.to; t += p.step * 1e9) points.push({ time: t, value: base + (grows && rises(t / 1e9) ? 60 : 0) });
          return { groupKey: key ? [key] : [], points };
        };
        const series = p.query.includes('by (zone)') ? [line('zone="a"', 10, m.spread), line('zone="b"', 10, true)]
          : p.query.includes('by (http_route)') ? [line('http_route="/x"', 10, true), line('http_route="/y"', 10, true), line('http_route="/z"', 10, true)]
            : [line('', 30, true)];
        return Promise.resolve({ series });
      },
    },
  };
});
vi.mock('@/components/chart/corePanelEntry', () => ({ CorePanelMulti: ({ regions }: { regions?: unknown[] }) => <i data-testid="chart" data-regions={regions?.length ?? 0} /> }));
vi.mock('@/components/LazyMount', () => ({ LazyMount: () => null }));
import { QueryTab } from './QueryTab';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = class { observe() {} unobserve() {} disconnect() {} };
let root: Root; let host: HTMLDivElement; let next: MxModel | null;
beforeEach(() => { host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host); m.promql = []; m.rise = true; m.spread = false; next = null; });
afterEach(() => { act(() => root.unmount()); host.remove(); });

const q: MxQuery = { ...withMetric(blankMxQuery('A'), 'requests_total', 'counter'), filters: [{ k: 'service_name', op: '=', v: 'orders-api' }] };
const settle = async () => { for (let i = 0; i < 8; i++) await act(async () => { await new Promise(r => setTimeout(r, 0)); }); };
async function mount(query: MxQuery = q) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => {
    root.render(<QueryClientProvider client={qc}><MemoryRouter>
      <QueryTab model={{ ...defaultMxModel(), queries: [query] }} onModel={n => { next = n; }} from={1_700_000_000e9} to={1_700_003_600e9} cluster="" canEdit />
    </MemoryRouter></QueryClientProvider>);
  });
  await settle();
}
const button = (text: string) => [...document.querySelectorAll('button')].find(b => b.textContent === text);
const ask = async () => { await act(async () => { button('Where does it come from?')!.click(); }); await settle(); };

describe('QueryTab: ani artış', () => {
  it('artış ek sorgusuz bulunur; sorulunca etiket başına bir sorgu, artışın çevresinde', async () => {
    await mount();
    expect(document.body.textContent).toContain('Sudden increase around');
    expect(m.promql).toHaveLength(1);
    await ask();
    const extra = m.promql.slice(1);
    expect(extra.map(p => /by \((\w+)\)/.exec(p.query)![1])).toEqual(['http_route', 'zone']);
    expect(extra.every(p => p.limit === 20 && p.to - p.from < m.promql[0].to - m.promql[0].from)).toBe(true);
    expect(document.body.textContent).toContain('of the increase is zone = b: 10.0 → 70.0. None of the other values rose (1).');
    expect(document.body.textContent).toContain('Labels checked: http_route, zone');
    expect(document.querySelector('[data-testid="chart"]')!.getAttribute('data-regions')).toBe('1');
  });

  it('"Yalnız" sorguya süzgeç yazar', async () => {
    await mount();
    await ask();
    await act(async () => { button('Only b')!.click(); });
    expect(next!.queries[0].filters).toEqual([...q.filters, { k: 'zone', op: '=', v: 'b' }]);
  });

  it('birçok değere dağılmışsa bunu söyler, tahmin etmez', async () => {
    m.spread = true;
    await mount();
    await ask();
    expect(document.body.textContent).toContain('spread over many values');
    expect(document.body.textContent).not.toContain('of the increase is');
  });

  it('artış yoksa ya da çizgi bölünmüşse teklif yok', async () => {
    m.rise = false;
    await mount();
    expect(button('Where does it come from?')).toBeUndefined();
    m.rise = true;
    act(() => root.unmount()); root = createRoot(host);
    await mount({ ...q, by: ['zone'] });
    expect(button('Where does it come from?')).toBeUndefined();
  });
});
