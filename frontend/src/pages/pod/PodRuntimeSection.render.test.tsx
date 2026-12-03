// @vitest-environment jsdom
// PodRuntimeSection — 2026-11-21: pod sayfasında runtime sinyalleri yalnız
// varlık katmanının bu pod'a çözdüğü sinyaller; grafikler pod'a süzülü.
import { describe, it, expect, vi, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

const m = vi.hoisted(() => ({ filters: [] as string[] }));
vi.mock('@/lib/api', async (importOriginal) => {
  const mod = await importOriginal<Record<string, unknown>>();
  return {
    ...mod,
    api: {
      ...(mod.api as Record<string, unknown>),
      serviceRuntimeSignals: async () => ({
        service: 'svc-a', mode: 'shadow', pods: 2, atNs: 1,
        profile: { runtime: 'dotnet', signals: [
          { signal: 'heap_used', metric: 'process_runtime_dotnet_gc_heap_size_bytes', kind: 'gauge', agg: 'avg', scale: 1, genLabel: 'generation' },
          { signal: 'pool_queue', metric: 'process_runtime_dotnet_thread_pool_queue_length', kind: 'gauge', agg: 'avg', scale: 1 },
        ] },
        signals: [
          { check: 'memory-leak', level: 'warning', service: 'svc-a', pod: 'svc-a-pod-1', pods: 1, value: 900, baseline: 400, threshold: 15, unit: 'MB', rising: true, summary: 'x',
            podEntity: { id: 'pod:cl-a/ns-a/svc-a-pod-1', clusterId: 'cl-a', namespace: 'ns-a', pod: 'svc-a-pod-1' } },
          { check: 'gc-pressure', level: 'warning', service: 'svc-a', pod: 'svc-a-pod-2', pods: 1, value: 20, baseline: 5, threshold: 10, unit: '%', rising: true, summary: 'y',
            podEntity: { id: 'pod:cl-a/ns-a/svc-a-pod-2', clusterId: 'cl-a', namespace: 'ns-a', pod: 'svc-a-pod-2' } },
        ],
      }),
      metricQuery: async (q: { filters?: string }) => {
        m.filters.push(q.filters ?? '');
        return [{ groupKey: ['gen2'], points: [{ time: 1e9, value: 1 }] }];
      },
    },
  };
});
// v0.10.2529 — kartlar Overview primitifi CorePanelMulti ile çizilir.
vi.mock('@/components/chart/corePanelEntry', () => ({
  CorePanelMulti: ({ onExpandClick }: { onExpandClick?: () => void }) => (
    <div data-testid="tsp" data-expand={onExpandClick ? '1' : '0'} onClick={onExpandClick} />
  ),
}));

import { Route, Routes, useLocation } from 'react-router';
import PodRuntimeSection from './PodRuntimeSection';
import { podRuntimeLink } from './podRuntimeCards';
import { metricsLinkHref } from '@/lib/metricsLink';
import { decodeMx } from '@/lib/metricsExplorer/model';
import { compileMxQuery, substituteIntervals } from '@/lib/metricsExplorer/compile';
import type { RuntimeResolvedSignal } from '@/lib/types';

function MetricsProbe() {
  const loc = useLocation();
  return <div data-testid="metrics-probe">{loc.search}</div>;
}

/** Kartın Metrics bağlantısı → Metrics sayfasının derleyeceği MetricsQL. */
function compiledFor(res: RuntimeResolvedSignal, service: string, pod: string): string {
  const href = metricsLinkHref({ service, range: { preset: '1h' } }, podRuntimeLink(res, pod)!)!;
  const model = decodeMx(new URLSearchParams(href.split('?')[1]).get('mx'))!;
  return substituteIntervals(compileMxQuery(model.queries[0]), 6);
}

// v0.10.2490 — eşleme kanıtı. Beklenen metinler yerel yığında panelin
// /api/metrics/query sorgusuyla AYNI seri kümesini (sayı + son değer) döndürdü
// (docs/frontend/chart-open-in-metrics.md "Doğrulama").
describe('podRuntimeLink — panel sorgusu ↔ Metrics sorgusu', () => {
  const base = { signal: 'x', kind: 'gauge', scale: 1 } as unknown as RuntimeResolvedSignal;
  it('gauge avg: servis + host_name', () => {
    expect(compiledFor({ ...base, metric: 'process_runtime_memory_rss_bytes', agg: 'avg' }, 'svc-a', 'pod-1'))
      .toBe('avg(process_runtime_memory_rss_bytes{service_name="svc-a", host_name="pod-1"})');
  });
  it('counter rate: sum(rate) ve 300 sn taban pencere', () => {
    expect(compiledFor({ ...base, metric: 'demo_x_total', agg: 'rate' }, 'svc-a', 'pod-1'))
      .toBe('sum(rate(demo_x_total{service_name="svc-a", host_name="pod-1"}[300s]))');
  });
  it('podScoped: servis süzgeci yok', () => {
    expect(compiledFor({ ...base, metric: 'hikaricp_connections_active', agg: 'avg', podScoped: true }, '', 'pod-1'))
      .toBe('avg(hikaricp_connections_active{host_name="pod-1"})');
  });
  it('nesil kırılımı + filterKey noktalı anahtardan etikete', () => {
    expect(compiledFor({ ...base, metric: 'm_bytes', agg: 'avg', genLabel: 'generation', filterKey: 'jvm.memory.type', filterValue: 'heap' }, 'svc-a', 'pod-1'))
      .toBe('avg by (generation) (m_bytes{service_name="svc-a", host_name="pod-1", jvm_memory_type="heap"})');
  });
});

let root: Root | null = null;
let host: HTMLDivElement;
afterEach(() => { act(() => root?.unmount()); root = null; host?.remove(); });

describe('PodRuntimeSection', () => {
  it('shows only this pod\'s entity-resolved signals and pod-filtered charts', async () => {
    host = document.createElement('div');
    document.body.appendChild(host);
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    await act(async () => {
      root = createRoot(host);
      root.render(<QueryClientProvider client={qc}><MemoryRouter initialEntries={['/pod']}><Routes>
        <Route path="/pod" element={<PodRuntimeSection service="svc-a" pod="svc-a-pod-1" from={0} to={3600e9} range={{ preset: '1h' }} rangeParam="1h" />} />
        <Route path="/metrics" element={<MetricsProbe />} />
      </Routes></MemoryRouter></QueryClientProvider>);
    });
    for (let i = 0; i < 6; i++) await act(async () => { await new Promise(r => setTimeout(r, 0)); });
    expect(host.querySelector('[data-testid="rt-sig-memory-leak"]')).not.toBeNull();
    expect(host.querySelector('[data-testid="rt-sig-gc-pressure"]')).toBeNull(); // başka pod
    expect(host.querySelector('[data-testid="pod-rt-heap_used"]')).not.toBeNull();
    expect(host.querySelector('[data-testid="pod-rt-pool_queue"]')).not.toBeNull();
    expect(m.filters.every(f => f.includes('"resource.host.name"') && f.includes('svc-a-pod-1'))).toBe(true);
    const link = host.querySelector('[data-testid="rt-sig-memory-leak"] a');
    expect(link?.getAttribute('href')).toContain('pod=svc-a-pod-1');
    // v0.10.2490 — grafiğe tık → Metrics, aynı sorgu ve sayfa aralığı.
    const chart = host.querySelector('[data-testid="pod-rt-pool_queue"] [data-testid="tsp"]') as HTMLElement;
    expect(chart.dataset.expand).toBe('1');
    await act(async () => { chart.click(); });
    const search = new URLSearchParams(host.querySelector('[data-testid="metrics-probe"]')?.textContent ?? '');
    expect(search.get('range')).toBe('1h');
    const q = decodeMx(search.get('mx'))!.queries[0];
    expect(compileMxQuery(q)).toBe('avg(process_runtime_dotnet_thread_pool_queue_length{service_name="svc-a", host_name="svc-a-pod-1"})');
  });
});
