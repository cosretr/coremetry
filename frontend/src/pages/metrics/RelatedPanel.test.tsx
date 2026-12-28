// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { blankMxQuery, decodeMx, withMetric, type MxQuery } from '@/lib/metricsExplorer/model';

const m = vi.hoisted(() => ({ promql: [] as string[], browse: [] as Record<string, unknown>[], jump: true, series: 10 }));
vi.mock('@/lib/api', async (importOriginal) => {
  const mod = await importOriginal<Record<string, unknown>>();
  const row = (name: string) => ({ name, label: name, kind: 'gauge', estimated: false });
  return {
    ...mod,
    api: {
      ...(mod.api as Record<string, unknown>),
      metricsBrowse: (p: { family?: string }) => {
        m.browse.push(p);
        const names = p.family ? ['pool_size', 'pool_waiting', 'pool_used'] : ['pool_waiting', 'cpu_busy', 'mem_used'];
        return Promise.resolve({ metrics: names.map(row), total: p.family ? 3 : 70, families: [], source: 'vm' });
      },
      metricsDiscoverCardinality: () => Promise.resolve({ supported: true, stats: { seriesCountByMetricName: [{ name: 'pool_size', value: m.series }] } }),
      metricPromql: (p: { query: string; from: number; to: number; step: number }) => {
        m.promql.push(p.query);
        const rises = m.jump && /pool_used|pool_waiting|cpu_busy/.test(p.query);
        const points = [];
        for (let t = p.from, i = 0; t <= p.to; t += p.step * 1e9, i++) points.push({ time: t, value: rises && i >= 30 && i < 40 ? (p.query.includes('cpu') ? 60 : 30) : 10 });
        return Promise.resolve({ series: [{ groupKey: [], points }] });
      },
    },
  };
});
import { RelatedPanel } from './RelatedPanel';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = class { observe() {} unobserve() {} disconnect() {} };
let root: Root; let host: HTMLDivElement;
beforeEach(() => { host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host); m.promql = []; m.browse = []; m.jump = true; m.series = 10; });
afterEach(() => { act(() => root.unmount()); host.remove(); });

const used = withMetric(blankMxQuery('A'), 'pool_used', 'gauge');
const inService: MxQuery = { ...used, filters: [{ k: 'service_name', op: '=', v: 'orders-api' }] };
async function mount(q: MxQuery) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => {
    root.render(<QueryClientProvider client={qc}><MemoryRouter initialEntries={['/metrics?mrel=1&range=1h&brk=zone']}><RelatedPanel query={q} from={1_700_000_000e9} to={1_700_003_600e9} /></MemoryRouter></QueryClientProvider>);
  });
  for (let i = 0; i < 8; i++) await act(async () => { await new Promise(r => setTimeout(r, 0)); });
}
const tiles = (label: string) => [...document.querySelectorAll(`[role="group"][aria-label*="${label}"] [data-tile]`)].map(x => x.getAttribute('data-tile'));

describe('RelatedPanel', () => {
  it('artış varsa servisin öteki metriklerine de bakar; en çok artan önce, kendisi listede yok', async () => {
    await mount(inService);
    expect(tiles('Rose together')).toEqual(['cpu_busy', 'pool_waiting']);
    expect(document.body.textContent).toContain('looked at 4 of 70 metrics of orders-api');
    expect(document.querySelector('[data-tile="cpu_busy"]')!.textContent).toContain('rose 6.0×');
    expect(tiles('Same family')).toEqual(['pool_size', 'pool_waiting']);
    expect(m.promql.every(q => q.includes('service_name="orders-api"'))).toBe(true);
  });

  it('artış yoksa servisin metrikleri hiç sorgulanmaz ve bu yazar', async () => {
    m.jump = false;
    await mount(inService);
    expect(document.body.textContent).toContain('No sudden increase');
    expect(m.browse).toHaveLength(1);
    expect(m.promql).toHaveLength(3);
  });

  it('servissiz çok serili metrik sorgulanmaz; karo aynı servis ve aralıkla açılır', async () => {
    m.series = 200_000;
    await mount(used);
    expect(m.promql.some(q => q.includes('pool_size'))).toBe(false);
    expect(document.querySelector('[data-tile="pool_size"]')!.textContent).toContain('Too many series');
    const sp = new URL(document.querySelector<HTMLAnchorElement>('[data-tile="pool_waiting"] a')!.href).searchParams;
    expect(decodeMx(sp.get('mx'))!.queries[0].metric).toBe('pool_waiting');
    expect([sp.get('range'), sp.get('mrel'), sp.has('brk')]).toEqual(['1h', '1', false]);
  });
});
