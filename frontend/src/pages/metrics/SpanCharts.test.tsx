// @vitest-environment jsdom
//
// Keşif › Trace'lerden: hangi kaynaktan okunduğu, kaynağın yazması, ağır
// metriğin kendiliğinden çizilmemesi, karodan servise ve Explore'a geçiş.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter, useLocation } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { MetricsCapabilities } from '@/lib/types';

const m = vi.hoisted(() => ({ names: [] as string[], promql: [] as Record<string, unknown>[], red: [] as Record<string, unknown>[], calls: 60 }));
vi.mock('@/lib/api', async (importOriginal) => {
  const mod = await importOriginal<Record<string, unknown>>();
  return {
    ...mod,
    api: {
      ...(mod.api as Record<string, unknown>),
      serviceNames: () => Promise.resolve({ names: [], total: 0 }),
      metricsBrowse: () => Promise.resolve({ source: 'vm', total: m.names.length, families: [], metrics: m.names.map(label => ({ name: `${label}_bucket`, label, kind: 'histogram', estimated: false })) }),
      metricPromql: (p: { query: string; from: number }) => {
        m.promql.push(p);
        const split = /by \([^)]*service_name/.test(p.query);
        return Promise.resolve({
          series: (split ? ['orders-api', 'billing-api'] : ['']).map((s, i) => ({ groupKey: s ? [`service_name=${s}`] : [], points: [{ time: p.from, value: i + 1 }] })),
          meta: { source: 'vm', tookMs: 1, seriesShown: 2, seriesTotal: 45, truncated: true, partial: false },
        });
      },
      metricsSpanRed: (p: { from: number; rank: string; service?: string }) => {
        m.red.push(p);
        const line = (key: string, v: number) => ({ key, calls: m.calls, rate: [v, v], errorRate: [v, null], p95Ms: [v * 10, null] });
        return Promise.resolve({
          tier: '1m', stepSeconds: 60, times: [p.from, p.from + 60e9], groupsTotal: 31, minCalls: p.rank === 'rate' ? undefined : 20, since: p.from + 60e9,
          total: { ...line('', 3), ...(p.service ? {} : { p95Ms: undefined }) }, groups: [line(p.service ? 'GET /orders' : 'orders-api', 2)],
        });
      },
    },
  };
});

import { SpanCharts } from './SpanCharts';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = class { observe() {} unobserve() {} disconnect() {} };
let root: Root, host: HTMLDivElement, search = '';
beforeEach(() => { host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host); m.names = []; m.promql = []; m.red = []; m.calls = 60; });
afterEach(() => { act(() => root.unmount()); host.remove(); });

const flush = async () => { for (let i = 0; i < 3; i++) await act(async () => { await new Promise(r => setTimeout(r, 0)); }); };
function Where() { search = useLocation().search; return null; }
async function mount({ url = '/metrics?tab=discover&dview=spans&range=1h', cluster = '', source = 'vm', series = 10 } = {}) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => {
    root.render(<QueryClientProvider client={qc}><MemoryRouter initialEntries={[url]}><Where />
      <SpanCharts from={1_700_000_000e9} to={1_700_003_600e9} cluster={cluster} caps={{ source } as MetricsCapabilities} seriesOf={() => series} /></MemoryRouter></QueryClientProvider>);
  });
  await flush();
}
const tile = (name: string) => host.querySelector(`[data-tile="${name}"]`)!;
const button = (text: string) => [...host.querySelectorAll<HTMLElement>('button, [role="radio"]')].find(b => b.textContent === text)!;

describe('SpanCharts', () => {
  it('uses the collector span metrics when it sends them and says so', async () => {
    m.names = ['http_server_request_duration_seconds', 'traces_span_metrics_duration_seconds'];
    await mount({ cluster: 'acme-prod-1' });
    expect(m.red).toEqual([]);
    expect(m.promql).toHaveLength(4); // üç toplam + bir bölünmüş
    expect(m.promql.every(p => p.cluster === 'acme-prod-1')).toBe(true);
    expect(host.textContent).toContain('not sampled · traces_span_metrics_duration_seconds');
    expect(host.textContent).toContain('top 2 of 45');
    expect([...host.querySelectorAll('[data-tile]')].map(e => e.getAttribute('data-tile')))
      .toEqual(['Requests / s', 'Error rate', 'Response time p95', 'billing-api', 'orders-api']);
  });

  it('does not draw a heavy metric for the whole fleet until asked', async () => {
    m.names = ['traces_span_metrics_duration_seconds'];
    await mount({ series: 900_000 });
    expect(m.promql).toEqual([]);
    await act(async () => { button('Draw anyway').click(); });
    await flush();
    expect(m.promql).toHaveLength(4);
  });

  it('falls back to the stored traces with a sampling note, in one request', async () => {
    await mount({ cluster: 'acme-prod-1' });
    expect(m.red).toHaveLength(1);
    expect(m.red[0]).toMatchObject({ by: 'service', rank: 'rate' });
    expect(host.textContent).toContain('may be sampled');
    expect(host.textContent).toContain('acme-prod-1 filter not applied');
    expect(host.textContent).toContain('Data starts at');
    expect(button('Span metrics').hasAttribute('disabled')).toBe(true);
    expect(tile('Response time p95').textContent).toContain('Drawn once you pick a service');
    expect(host.textContent).toContain('top 1 of 31');
  });

  it('a service tile narrows to the service, then an operation opens in Explore', async () => {
    await mount({ source: 'clickhouse' });
    await act(async () => { tile('orders-api').querySelector('button')!.click(); });
    await flush();
    expect(new URLSearchParams(search).get('dsvc')).toBe('orders-api');
    expect(m.red.at(-1)).toMatchObject({ service: 'orders-api', by: 'operation' });
    const href = tile('GET /orders').querySelector('a')!.getAttribute('href')!;
    expect(href).toMatch(/^\/explore\?/);
    expect(new URLSearchParams(href.split('?')[1]).get('range')).toBe('1h');
    const q = new URLSearchParams(href.split('?')[1]).get('q')!;
    expect(q).toContain('GET /orders');
    expect(q).toContain('consumer');
  });

  it('changing the measure re-ranks on the server and shows the threshold', async () => {
    await mount();
    await act(async () => { button('Error rate').click(); });
    await flush();
    expect(m.red.at(-1)).toMatchObject({ rank: 'error_rate' });
    expect(host.textContent).toContain('with at least 20 requests');
  });

  it('says there were no requests instead of drawing flat lines', async () => {
    m.calls = 0;
    await mount();
    expect(host.textContent).toContain('No requests in this range');
    expect(host.querySelector('[data-tile]')).toBeNull();
  });
});
