// @vitest-environment jsdom
//
// 2026-12-18 (operatör: bellek sızıntısı grafiği düz çizgi) — ölçü kipinde
// panel kırpılmış zarfı + sabit y aralığını alır, zeroBase yok; istek kipi
// değişmez; limit bandı (pod_mem_leak) "Normal aralık" değil "Limit" yazar.
import { describe, it, expect, vi, afterEach } from 'vitest';

const m = vi.hoisted(() => ({ lang: 'tr' as 'tr' | 'en', panels: [] as unknown[] }));
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => m.lang }));
vi.mock('@/components/viz/TimeSeriesPanel', () => ({
  TimeSeriesPanel: (p: unknown) => { m.panels.push(p); return <div data-testid="tsp" />; },
}));
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import type { MLRecordView } from '@/lib/types';
import { MLRecordChart } from './MLRecordChart';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const GiB = 1024 ** 3;
const T0 = 1_800_000_000;
const n = 72;
const lv = Array.from({ length: n }, (_, i) => 3.4 * GiB + (0.9 * GiB * i) / (n - 1));
const leak: MLRecordView = {
  v: 1, subject: { service: 'content-api', pod: 'pod-a', resolved: true },
  series: { source: 'thanos:c1', query: 'q', aggregation: 'sum', unit: 'bytes', stepSec: 300 },
  baseline: { expected: 4.4 * GiB, lo: 0, hi: 8 * GiB, method: 'mem_limit', stepSec: 300 },
  direction: 'up', onsetAt: T0 * 1e9, detectedAt: (T0 + n * 300) * 1e9,
  peakValue: lv[n - 1], valueAtDetection: lv[n - 1], expectedValue: 4.4 * GiB, volume: 0, evidence: [], class: 'service_anomaly',
  snapshot: { t0: T0, step: 300, aggregation: 'sum', v: lv, lo: lv.map(() => 0), hi: lv.map(() => 8 * GiB) },
  title: '', detector: 'pod_mem_leak',
} as MLRecordView;
const lat = Array.from({ length: 30 }, (_, i) => (i >= 10 && i < 15 ? 135 : 43));
const ordinary: MLRecordView = {
  ...leak, subject: { service: 'content-api', operation: 'GET /x', resolved: true },
  series: { source: 'vm', query: 'q', aggregation: 'p95', unit: 'ms', stepSec: 300 },
  baseline: { expected: 43, lo: 0, hi: 95, method: 'm', stepSec: 300 }, peakValue: 135, valueAtDetection: 135,
  onsetAt: (T0 + 600) * 1e9, detectedAt: (T0 + 600) * 1e9,
  snapshot: { t0: T0, step: 60, aggregation: 'p95', v: lat, lo: lat.map(() => 0), hi: lat.map(() => 95) }, detector: 'op_latency',
} as MLRecordView;

type Pt = { value: number | null };
type Panel = { zeroBase?: boolean; yRange?: [number, number] | null; thresholds?: { value: number; label?: string }[];
  envelope?: { lo: { points: Pt[] }; hi: { points: Pt[] } }; series: { unit?: string }[] };

let host: HTMLDivElement | null = null;
let root: Root | null = null;
afterEach(() => { act(() => { root?.unmount(); }); host?.remove(); host = null; root = null; m.panels = []; m.lang = 'tr'; });
async function renderChart(r: MLRecordView, frameless = false): Promise<HTMLElement> {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  await act(async () => { root!.render(<MemoryRouter><MLRecordChart rec={r} frameless={frameless} /></MemoryRouter>); });
  for (let i = 0; i < 3; i++) await act(async () => { await new Promise(res => setTimeout(res, 0)); });
  return host;
}
const lastPanel = () => m.panels[m.panels.length - 1] as Panel;
const legend = (el: HTMLElement) => el.querySelector('[data-testid="ml-record-chart-legend"]')!.textContent!;

describe('ölçü kipi: eksen ölçülen seriye oturur', () => {
  it('sızıntı: sabit y aralığı veriye yakın, zeroBase yok, limit 8 GiB görünüm dışında → çizgi yok, gölge yok', async () => {
    for (const frameless of [false, true]) {
      await renderChart(leak, frameless);
      const p = lastPanel();
      expect(p.zeroBase).toBe(false);
      const [lo, hi] = p.yRange!;
      expect(lo).toBeGreaterThan(3 * GiB);
      expect(hi).toBeLessThan(4.7 * GiB);
      expect(p.envelope).toBeUndefined();
      expect(p.thresholds).toBeUndefined();
      expect(p.series[0].unit).toBe('bytes');
      act(() => { root?.unmount(); }); root = null;
    }
  });
  it('limit görünüm içindeyse kesikli çizgi + etiketi', async () => {
    const near = { ...leak, baseline: { ...leak.baseline, hi: 4.5 * GiB }, snapshot: { ...leak.snapshot, hi: lv.map(() => 4.5 * GiB) } };
    await renderChart(near);
    const p = lastPanel();
    expect(p.thresholds).toEqual([expect.objectContaining({ value: 4.5 * GiB })]);
    // çizim içi etiket yok (çizginin üstüne biniyordu); ad ve değer lejantta
    expect(p.thresholds![0].label).toBeUndefined();
    expect(p.yRange![1]).toBeGreaterThanOrEqual(4.5 * GiB);
  });
  it('limitsiz sızıntı (pencere başı): gölge, kırmızı bölge ve eşik çizgisi yok; lejant "Pencere başı"', async () => {
    const start = { ...leak, baseline: { ...leak.baseline, hi: lv[0], method: 'mem_window_start' }, snapshot: { ...leak.snapshot, hi: lv.map(() => lv[0]) } } as MLRecordView;
    const el = await renderChart(start);
    const p = lastPanel() as Panel & { regions?: unknown[] };
    expect(p.envelope).toBeUndefined();
    expect(p.regions ?? []).toHaveLength(0);
    expect(p.thresholds).toBeUndefined(); // panel eşiğin üstünü gölgeler: tüm çizim gri olurdu
    expect(legend(el)).toContain('Pencere başı 3,40 GiB');
    expect(legend(el)).not.toContain('Normal aralık');
    expect(legend(el)).not.toContain('Normalin dışında');
  });
  it('uzak bant kenarı (limit dışı dedektör) kırpılmış zarf olarak gider', async () => {
    const other = { ...leak, detector: 'op_memory', baseline: { ...leak.baseline, method: 'm' } };
    await renderChart(other);
    const p = lastPanel();
    const [lo, hi] = p.yRange!;
    expect(p.envelope!.lo.points.every(x => x.value === lo)).toBe(true);
    expect(p.envelope!.hi.points.every(x => x.value === hi)).toBe(true);
  });
  it('sıradan kayıt bugünkü gibi: zarf aynen, sabit aralık yok', async () => {
    await renderChart(ordinary);
    const p = lastPanel();
    expect(p.yRange).toBeNull();
    expect(p.zeroBase).toBe(false);
    expect(p.envelope!.lo.points[0].value).toBe(0);
    expect(p.envelope!.hi.points[0].value).toBe(95);
  });
  it('istek kipi değişmez: zeroBase, zarf ve sabit aralık yok', async () => {
    const pct = Array.from({ length: 30 }, (_, i) => (i >= 10 && i < 15 ? 20 : 1));
    const rqRec = { ...ordinary, detector: 'svc_error_rate', series: { ...ordinary.series, aggregation: 'err_ratio', unit: 'percent', stepSec: 60 },
      baseline: { ...ordinary.baseline, lo: 0, hi: 5 },
      snapshot: { t0: T0, step: 60, aggregation: 'err_ratio', v: pct, lo: pct.map(() => 0), hi: pct.map(() => 5), n: pct.map(() => 100) } } as MLRecordView;
    const el = await renderChart(rqRec);
    expect(el.querySelector('[data-mode="requests"]')).not.toBeNull();
    const p = lastPanel();
    expect(p.zeroBase).toBe(true);
    expect(p.yRange).toBeNull();
    expect(p.envelope).toBeUndefined();
  });
});

describe('limit bandı açıklaması', () => {
  it('TR: "Limit 8,00 GiB", "Normal aralık" yok', async () => {
    const el = await renderChart(leak);
    expect(el.querySelector('[data-testid="ml-record-chart-limit"]')!.textContent).toBe('Limit 8,00 GiB');
    expect(legend(el)).not.toContain('Normal aralık');
  });
  it('EN: "Limit 8.00 GiB", no "Normal range"', async () => {
    m.lang = 'en';
    const el = await renderChart(leak);
    expect(el.querySelector('[data-testid="ml-record-chart-limit"]')!.textContent).toBe('Limit 8.00 GiB');
    expect(legend(el)).not.toContain('Normal range');
  });
  it('sıradan kayıtta "Normal aralık" kalır', async () => {
    const el = await renderChart(ordinary);
    expect(legend(el)).toContain('Normal aralık');
    expect(el.querySelector('[data-testid="ml-record-chart-limit"]')).toBeNull();
  });
});
