// @vitest-environment jsdom
// v0.10.2695 — pod sayfasında keşfedilen HER JVM / JBoss metriği bir panel;
// sayfanın kendisine dönen "Tam detay" düğmesi yalnız servis pod satırında.
import '@/test/pageJsdom';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

const METRICS = ['jvm_memory_used_bytes', 'jvm_gc_collection_seconds_sum', 'jboss_datasource_in_use', 'jvm_threads_live'];
const fail = { metrics: false, trend: false };
vi.mock('@/lib/api', () => ({ api: {
  clusterJmxMetrics: async () => { if (fail.metrics) throw new Error('500'); return { metrics: METRICS }; },
  clusterJmxTrend: async () => { if (fail.trend) throw new Error('500'); return { series: [{ name: 'a', points: [{ t: 1, v: 1 }] }] }; },
} }));
vi.mock('@/pages/clusters/trendSeries', () => ({ namedSeriesToSeries: () => [] }));
vi.mock('@/components/MultiLineChart', () => ({ MultiLineChart: ({ height }: { height: number }) => <div data-chart={height} /> }));
import { PodJmxInline } from './PodJmxInline';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
let host: HTMLDivElement; let root: Root;
afterEach(() => { act(() => root.unmount()); host.remove(); });
async function mount(extra: { onFull?: () => void; chartHeight?: number }) {
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, retryDelay: 0 } } });
  await act(async () => { root.render(<QueryClientProvider client={qc}><PodJmxInline cluster="c-1" ns="shop" deploy="orders" pod="orders-1" cFrom={1} cTo={2} {...extra} /></QueryClientProvider>); });
  for (let i = 0; i < 6; i++) await act(async () => { await new Promise(r => setTimeout(r, 0)); });
}

describe('PodJmxInline', () => {
  it('pod sayfası: bütün metrikler, düğme yok, istenen yükseklik', async () => {
    await mount({ chartHeight: 180 });
    expect(host.querySelectorAll('[data-chart="180"]')).toHaveLength(METRICS.length);
    for (const m of METRICS) expect(host.textContent).toContain(m);
    expect(host.querySelector('button')).toBeNull();
  });
  it('servis pod satırı: düğme durur, yükseklik 130', async () => {
    await mount({ onFull: () => {} });
    expect(host.querySelector('button')).not.toBeNull();
    expect(host.querySelectorAll('[data-chart="130"]')).toHaveLength(METRICS.length);
  });
  it('okunamadı ile seri yok ayrı yazılır', async () => {
    for (const k of ['metrics', 'trend'] as const) {
      fail[k] = true;
      await mount({});
      expect(host.querySelector('[role="alert"]')?.textContent).toMatch(/okunamadı|could not be read/);
      fail[k] = false;
      if (k === 'metrics') { act(() => root.unmount()); host.remove(); }
    }
  });
});
