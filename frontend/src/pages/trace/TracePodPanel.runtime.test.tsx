// @vitest-environment jsdom
//
// v0.10.2516 — seçili pod paneli: runtime grafikleri (Heap · GC · DB havuzu,
// en çok üç) İLK blok, CPU / Bellek aşağıda aynen; ClickHouse JVM paneli
// (TraceJvmPanel) yalnız profil heap / GC çözmediğinde — aynı sinyal iki
// kaynaktan çizilmez. Grafik yaprakları sahte (jsdom'da ResizeObserver yok).
import { describe, it, expect, vi, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
vi.hoisted(() => {
  window.matchMedia = ((q: string) => ({
    matches: false, media: q, onchange: null,
    addListener() {}, removeListener() {},
    addEventListener() {}, removeEventListener() {}, dispatchEvent: () => false,
  })) as unknown as typeof window.matchMedia;
});

vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'tr' as const }));
vi.mock('@/components/chart/corePanelEntry', () => ({
  CorePanelMulti: (p: { unit?: string; storageKey: string; items: { name: string }[]; thresholds?: { value: number }[]; height: number; regions?: unknown[] }) => (
    <div data-cpm={p.unit} data-sk={p.storageKey} data-tsp={p.items.map(s => s.name).join('|')} data-thr={(p.thresholds ?? []).map(t => t.value).join('|')}
      data-h={p.height} data-reg={(p.regions ?? []).length} />
  ),
}));
vi.mock('./TraceJvmPanel', () => ({ TraceJvmPanel: () => <div data-testid="ch-jvm" /> }));

import { TracePodPanel } from './TracePodPanel';
import type { PodMetricState, TraceMetricsModel, TraceMetricsWindowInfo, TracePodInfo, TracePodPanelProps } from './traceMetricsModel';
import type { RtChart } from './useTraceRuntime';

const T0 = 1_790_496_000 * 1e9;
const P: TracePodInfo = {
  pod: 'stock-api-6b7d9f8c5-m3t9w', namespace: 'shop', clusterValue: 'zone-a', service: 'stock-api',
  spans: 3, errors: 0, maxSelfNs: 0, maxSelfSpanId: '', critNs: 0, critShare: 0, topSelf: false, rootCause: false,
  entry: false, firstError: null, activeFromNs: T0, activeToNs: T0 + 1e9, flagged: false, runtime: 'java',
  replicaSet: 'stock-api-6b7d9f8c5', nameParts: { head: 'stock-api', rs: '6b7d9f8c5', tail: 'm3t9w' },
};
const M: TraceMetricsModel = {
  pods: [P], groups: [{ service: P.service, pods: [P], spans: 3, errors: 0, maxSelfNs: 0, critShare: 0, flagged: 0, lead: false }],
  byPod: new Map([[P.pod, P]]), podSpans: new Map(), criticalIds: new Set(), errorMarks: [], noPod: null,
  clusterValues: ['zone-a'], primaryCluster: 'zone-a', traceStartNs: T0, traceEndNs: T0 + 1e9, rootWallNs: 1e9,
  selfKnown: true, truncated: false, errorSpans: 0, rootCausePod: '', entryPod: '', counts: { all: 1, err: 0, crit: 0, slow: 0 },
};
const WIN: TraceMetricsWindowInfo = { fromNs: T0 - 300e9, toNs: T0 + 301e9, startNs: T0, endNs: T0 + 1e9, win: 5, stepSec: 15, openWindow: false };
const OK: PodMetricState = {
  kind: 'ok', data: {
    startSec: T0 / 1e9 - 300, stepSec: 15, cpu: [0.2, 0.3], mem: [1e9, 1e9], cpuAt: 0.3, memAt: 1e9,
    cpuLimit: 1, memLimit: 2e9, cpuLevel: 'none', memLevel: 'none', inventory: 'present', now: {},
    cluster: { id: 'c', name: 'zone-a' }, namespace: 'shop', fetchedAtMs: 0,
  },
};
const line = (v: number) => ({ times: [T0 - 15e9, T0, T0 + 15e9], values: [v, v, v] });
const chart = (id: RtChart['id'], source: 'micrometer' | 'jmx', ref: number | null, lines = 1): RtChart => ({
  id, ref, metrics: [`m_${id}`],
  lines: Array.from({ length: lines }, (_, i) => ({ label: `${id}${i}`, series: line(1) })),
  cell: { kind: 'ok', value: 1, ref, extra: null, series: [1, 1, 1], level: 'none', source, metrics: [`m_${id}`] },
});

let host: HTMLDivElement | null = null;
let root: Root | null = null;
async function mount(o: Partial<TracePodPanelProps>) {
  host = document.createElement('div');
  document.body.appendChild(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, enabled: false } } });
  const props: TracePodPanelProps = {
    model: M, selected: P, metrics: () => OK, window: WIN,
    onClose: vi.fn(), onShowSpans: vi.fn(), onOpenSpan: vi.fn(), onRetry: vi.fn(), announce: vi.fn(), ...o,
  };
  act(() => {
    root = createRoot(host!);
    root.render(<QueryClientProvider client={qc}><MemoryRouter><TracePodPanel {...props} /></MemoryRouter></QueryClientProvider>);
  });
  await act(async () => { await new Promise(r => setTimeout(r, 20)); });
  return host!;
}
afterEach(() => { act(() => { root?.unmount(); }); host?.remove(); root = null; host = null; });

describe('TracePodPanel — runtime ilk blok (v0.10.2516)', () => {
  it('sıra: Heap · GC · DB havuzu, sonra Bellek / CPU; ClickHouse JVM yok (profil heap / GC çözdü)', async () => {
    const el = await mount({ runtime: { pending: false, heapGcResolved: true, charts: [chart('heap', 'micrometer', 2e9), chart('gc', 'micrometer', null), chart('db', 'micrometer', 10)] } });
    const order = [...el.querySelectorAll<HTMLElement>('[data-chart]')].map(n => n.dataset.chart);
    expect(order).toEqual(['rt-heap', 'rt-gc', 'rt-db', 'mem', 'cpu']);
    expect(el.querySelector('[data-testid="ch-jvm"]')).toBeNull();
    // Tek sessiz referans çizgisi (limit / max), aynı yükseklik, trace bandı.
    const tsp = [...el.querySelectorAll<HTMLElement>('[data-sk^="trace-pod-rt-"]')];
    expect(tsp.map(n => n.dataset.thr)).toEqual(['2000000000', '', '10']);
    expect(new Set(tsp.map(n => n.dataset.h)).size).toBe(1);
    expect(tsp.every(n => n.dataset.reg === '1')).toBe(true);
    // Satır sonunda tek bağlantı: pod sayfası (aynı pencere).
    const more = [...el.querySelectorAll('a')].find(a => a.textContent === 'Tüm runtime grafikleri');
    expect(more?.getAttribute('href')).toContain('pod=stock-api-6b7d9f8c5-m3t9w');
  });

  it('yalnız JMX datasource çözülen pod: tek DB grafiği (datasource çizgileri), ClickHouse JVM paneli çizilir', async () => {
    const el = await mount({ runtime: { pending: false, heapGcResolved: false, charts: [chart('db', 'jmx', 10, 5)] } });
    expect([...el.querySelectorAll<HTMLElement>('[data-chart^="rt-"]')].map(n => n.dataset.chart)).toEqual(['rt-db']);
    expect(el.querySelector<HTMLElement>('[data-sk="trace-pod-rt-db"]')?.dataset.tsp).toBe('db0|db1|db2|db3|db4');
    expect(el.querySelector('[data-testid="ch-jvm"]')).not.toBeNull();
  });

  it('profil okunurken ClickHouse JVM paneli beklenir; çözülen grafik yoksa boş yuva yok', async () => {
    const el = await mount({ runtime: { pending: true, heapGcResolved: false, charts: [] } });
    expect(el.querySelector('[data-testid="ch-jvm"]')).toBeNull();
    act(() => { root?.unmount(); }); host?.remove();
    const el2 = await mount({ runtime: { pending: false, heapGcResolved: false, charts: [] } });
    expect(el2.querySelector('[data-rt]')).toBeNull();
    expect(el2.querySelector('[data-testid="ch-jvm"]')).not.toBeNull();
  });
});
