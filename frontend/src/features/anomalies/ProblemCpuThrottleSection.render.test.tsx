// @vitest-environment jsdom
//
// ProblemCpuThrottleSection — CPU throttle dilim 3 (2026-12-18).
// NE ÇİVİLİYOR (grafik motoru sahte — CorePanelMulti prop'larını DOM'a yazar):
//   • yalnız pod_cpu_throttle üyesi olan ML Problem'inde çizilir; başka dedektörde hiçbir şey;
//   • istek: detector + olay kimliği + Problem başlangıcı; sürüyorsa `to` yok;
//   • pod başına bir seri, %50 eşik çizgisi, şimdiki değer, "+N pod" ipucu;
//   • boş yanıt / hata → kartın içinde "veri yok" (boş kutu ya da spinner değil);
//   • öncü olay throttle ise genel ölçüm kutusu çizilmez (iki grafik yok).
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';

vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'en' as const }));
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { QueryClient, QueryClientProvider, keepPreviousData } from '@tanstack/react-query';
import type { MLSourceSeries, ProblemEvent } from '@/lib/types';

const MIN = 60e9;
const T0 = 1_791_015_960 * 1e9;

const m = vi.hoisted(() => ({
  calls: [] as Record<string, unknown>[],
  events: [] as ProblemEvent[],
  mode: 'ok' as 'ok' | 'empty' | 'fail',
}));

const ev = (detector: string, over: Partial<ProblemEvent> = {}): ProblemEvent => ({
  detector, eventId: `ev-${detector}`, startedAt: T0, lastSeen: T0 + 10 * MIN, observed: 80, baseline: 50, direction: 'up', live: true, ...over,
});

vi.mock('@/lib/api', () => ({
  api: {
    problemEvents: async () => ({ problemId: 'p1', items: m.events, total: m.events.length, detectors: 1 }),
    mlSourceSeries: async (p: Record<string, unknown>): Promise<MLSourceSeries> => {
      m.calls.push(p);
      if (m.mode === 'fail') throw new Error('HTTP 500');
      const base = { query: { expr: 'x', label: 'CPU throttle', unit: 'percent', by: 'pod' }, stepSec: 60, threshold: 50 };
      if (m.mode === 'empty') return { ...base, series: [], reasonCode: 'empty' };
      return {
        ...base, more: 3,
        series: [
          { groupKey: ['pod-a'], points: [{ time: T0, value: 60 }, { time: T0 + MIN, value: 92.5 }] },
          { groupKey: ['pod-b'], points: [{ time: T0, value: 55 }, { time: T0 + MIN, value: 70 }] },
        ],
      };
    },
  },
  isCanceled: () => false,
}));

vi.mock('@/components/coremetry/HelpTip', () => ({ HelpTip: ({ text }: { text: string }) => <span data-help>{text}</span> }));
vi.mock('@/components/coremetry/anomalies/MLEventCourse', () => ({ MLEventCourse: ({ id }: { id: string }) => <div data-course={id} /> }));

vi.mock('@/components/chart/corePanelEntry', () => ({
  CorePanelMulti: (p: {
    unit?: string; loading?: boolean; emptyReason?: string;
    thresholds?: { value: number; label?: string }[];
    items: { name: string; series: unknown[] }[];
  }) => (
    <div data-panel data-unit={p.unit ?? ''} data-loading={p.loading ? '1' : ''} data-empty={p.emptyReason ?? ''}
      data-thresholds={JSON.stringify(p.thresholds ?? [])} data-items={p.items.map(i => i.name).join(',')} />
  ),
}));

import { ProblemCpuThrottleSection } from './ProblemCpuThrottleSection';
import { ProblemMeasureSection } from './ProblemMeasureSection';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const prob = { id: 'p1', ruleId: 'anomaly-auto:svc:content-api', startedAt: T0, status: 'open' as const };

let host: HTMLDivElement | null = null;
let root: Root | null = null;

async function mount(node: React.ReactNode): Promise<HTMLElement> {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, retryDelay: 0, placeholderData: keepPreviousData } } });
  await act(async () => { root!.render(<QueryClientProvider client={qc}>{node}</QueryClientProvider>); });
  await act(async () => { await new Promise(r => setTimeout(r, 30)); });
  return host;
}

const panel = (el: HTMLElement) => el.querySelector<HTMLElement>('[data-panel]');

beforeEach(() => { m.calls = []; m.mode = 'ok'; m.events = [ev('pod_cpu_throttle')]; });
afterEach(() => {
  act(() => { root?.unmount(); });
  host?.remove();
  host = null; root = null;
});

describe('ProblemCpuThrottleSection', () => {
  it('draws per-pod lines, the 50% threshold, current value and +N hint', async () => {
    const el = await mount(<ProblemCpuThrottleSection problem={prob} />);
    const p = panel(el)!;
    expect(p.dataset.items).toBe('pod-a,pod-b');
    expect(p.dataset.unit).toBe('percent');
    const thr = JSON.parse(p.dataset.thresholds!) as { value: number; label?: string }[];
    expect(thr).toHaveLength(1);
    expect(thr[0].value).toBe(50);
    expect(thr[0].label).toBeUndefined(); // çizim içi etiket yok
    expect(el.querySelector('[data-testid="cpu-thr-now"]')!.textContent).toBe('92.5%');
    expect(el.querySelector('[data-testid="cpu-thr-more"]')!.textContent).toContain('+3 pods');
    expect(el.textContent).toContain('CPU throttle');
    expect(m.calls).toEqual([{ detector: 'pod_cpu_throttle', id: 'ev-pod_cpu_throttle', from: T0, to: undefined }]);
  });

  it('resolved Problem sends its end', async () => {
    await mount(<ProblemCpuThrottleSection problem={{ ...prob, status: 'resolved', resolvedAt: T0 + 60 * MIN }} />);
    expect(m.calls[0].to).toBe(T0 + 60 * MIN);
  });

  it('renders nothing for other detectors (no request)', async () => {
    m.events = [ev('pod_mem_leak'), ev('svc_response_time')];
    const el = await mount(<ProblemCpuThrottleSection problem={prob} />);
    expect(el.querySelector('[data-testid="pd-cpu-throttle-chart"]')).toBeNull();
    expect(m.calls).toHaveLength(0);
  });

  it('renders nothing for a non-ML Problem', async () => {
    const el = await mount(<ProblemCpuThrottleSection problem={{ ...prob, ruleId: 'builtin-warn-http-p99-3s' }} />);
    expect(el.querySelector('[data-testid="pd-cpu-throttle-chart"]')).toBeNull();
  });

  it.each(['empty', 'fail'] as const)('%s → no-data state inside the box', async (mode) => {
    m.mode = mode;
    const el = await mount(<ProblemCpuThrottleSection problem={prob} />);
    const p = panel(el)!;
    expect(p.dataset.loading).toBe('');
    expect(p.dataset.empty).toBe('No throttle data for this window.');
    expect(el.querySelector('[data-testid="cpu-thr-more"]')).toBeNull();
  });

  it('measure section steps aside when the lead event is the throttle event', async () => {
    const el = await mount(<ProblemMeasureSection problem={prob} window={{ fromNs: T0, toNs: T0 + MIN }} live />);
    expect(el.querySelector('[data-testid="pd-measure-chart"]')).toBeNull();
  });

  it('measure section still draws for another lead', async () => {
    m.events = [ev('svc_response_time'), ev('pod_cpu_throttle', { live: false })];
    const el = await mount(<ProblemMeasureSection problem={prob} window={{ fromNs: T0, toNs: T0 + MIN }} live />);
    expect(el.querySelector('[data-testid="pd-measure-chart"]')).not.toBeNull();
  });
});
