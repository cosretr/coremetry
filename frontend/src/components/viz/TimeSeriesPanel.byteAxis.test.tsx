// @vitest-environment jsdom
// TimeSeriesPanel.byteAxis — 2026-12-18 (A7). Bayt birimli eksen (sol ve sağ):
// oluk ölçülür (sabit 56 px "4.25 GiB"in ilk hanesini kesiyordu), tick'ler
// gösterilen IEC biriminde yuvarlak; eksen = ipucu = lib/format `bytes`.
// Bayt dışı birimde eksen eskisi gibi (56 px, uPlot'un kendi tick'leri).
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import type uPlot from 'uplot';
import { bytes } from '@/lib/format/bytes';
import { setLangSource } from '@/lib/format/lang';

const cap = vi.hoisted(() => {
  if (typeof window !== 'undefined' && !window.matchMedia) {
    window.matchMedia = ((q: string) => ({
      matches: false, media: q, onchange: null, addListener() {}, removeListener() {},
      addEventListener() {}, removeEventListener() {}, dispatchEvent: () => false,
    })) as unknown as typeof window.matchMedia;
  }
  return { spec: null as null | { buildOptions: (w: number) => unknown } };
});
vi.mock('@/lib/chart/engine', async (importOriginal) => {
  const mod = await importOriginal<Record<string, unknown>>();
  return { ...mod, useChartEngine: (_host: unknown, spec: typeof cap.spec) => { cap.spec = spec; return { current: null }; } };
});

import { TimeSeriesPanel, type TSSeries } from './TimeSeriesPanel';

const NS = 1e9;
const GiB = 1024 ** 3;
const MiB = 1024 ** 2;
const pts = (vals: number[]) => vals.map((value, i) => ({ time: (i + 1) * NS, value }));

let host: HTMLDivElement | null = null;
let root: Root | null = null;
function mount(series: TSSeries[]): uPlot.Options {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  act(() => { root!.render(<TimeSeriesPanel series={series} height={200} />); });
  return cap.spec!.buildOptions(600) as uPlot.Options;
}
beforeEach(() => { cap.spec = null; });
afterEach(() => { act(() => { root?.unmount(); }); host?.remove(); host = null; root = null; setLangSource(() => 'en'); });

type SplitsFn = (u: uPlot, i: number, mn: number, mx: number) => number[];
type ValuesFn = (u: uPlot, splits: number[]) => string[];
const fakeU = { bbox: { height: 160 } } as unknown as uPlot;

function roundIn(v: number, unit: number, step: number): boolean {
  const x = v / unit / step;
  return Math.abs(x - Math.round(x)) < 1e-6;
}

describe('TimeSeriesPanel bayt ekseni', () => {
  const series: TSSeries[] = [
    { label: 'heap', unit: 'bytes', points: pts([3.3 * GiB, 4.1 * GiB, 4.45 * GiB]) },
    { label: 'rss', unit: 'B', axis: 'right', points: pts([200 * MiB, 500 * MiB, 800 * MiB]) },
  ];

  it('sol eksen: ölçülen oluk + GiB katı tick + bytes() etiketi', () => {
    const o = mount(series);
    const ax = o.axes![1];
    expect(typeof ax.size).toBe('function');
    const ticks = (ax.splits as SplitsFn)(fakeU, 1, 3.3 * GiB, 4.45 * GiB);
    expect(ticks.length).toBeGreaterThanOrEqual(2);
    for (const v of ticks) expect(roundIn(v, GiB, 0.05)).toBe(true);
    const labels = (ax.values as ValuesFn)(fakeU, ticks);
    expect(labels).toEqual(ticks.map(v => bytes(v, 'en')));
  });

  it('sağ eksen: aynı kural (MiB katı)', () => {
    const o = mount(series);
    const ax = o.axes![2];
    expect(typeof ax.size).toBe('function');
    const ticks = (ax.splits as SplitsFn)(fakeU, 2, 200 * MiB, 800 * MiB);
    for (const v of ticks) expect(roundIn(v, MiB, 1)).toBe(true);
    expect((ax.values as ValuesFn)(fakeU, ticks)).toEqual(ticks.map(v => bytes(v, 'en')));
  });

  it('ipucu değeri = eksen etiketi = bytes() (TR ayırıcısı)', () => {
    setLangSource(() => 'tr');
    const o = mount(series);
    const v = 4.67e9;
    const tip = (o.series![1] as { value: (u: uPlot, v: number) => string }).value(fakeU, v);
    expect(tip).toBe('4,35 GiB');
    expect((o.axes![1].values as ValuesFn)(fakeU, [v])).toEqual([tip]);
    expect(tip).toBe(bytes(v, 'tr'));
  });

  it('bayt dışı birim: 56 px oluk, tick planı yok, eski etiket', () => {
    const o = mount([
      { label: 'p95', unit: 'ms', points: pts([120, 1500, 900]) },
      { label: 'oran', unit: '%', axis: 'right', points: pts([1, 2, 3]) },
    ]);
    expect(o.axes![1].size).toBe(56);
    expect(o.axes![1].splits).toBeUndefined();
    expect(o.axes![2].size).toBe(56);
    expect((o.axes![1].values as ValuesFn)(fakeU, [1500, 250])).toEqual(['1.5 s', '250 ms']);
    expect((o.axes![2].values as ValuesFn)(fakeU, [12.5])).toEqual(['12.5%']);
  });
});
