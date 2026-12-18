// @vitest-environment jsdom
// TimeChart.byteAxis — 2026-12-18 (A7). Bayt birimli eksen (sol ve sağ):
// tick'ler gösterilen IEC biriminde yuvarlak, etiket = ipucu = lib/format
// `bytes`. Bayt dışı birimde eski [0, yarı, tepe] tick'leri ve etiketler.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import type uPlot from 'uplot';
import { bytes } from '@/lib/format/bytes';
import { setLangSource } from '@/lib/format/lang';
import { sortedTooltipRows } from '@/lib/chart/tooltipModel';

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

import { TimeChart, type TimeChartSeries } from './TimeChart';

const GiB = 1024 ** 3;
const MiB = 1024 ** 2;
const TIMES = [60, 120, 180];

let host: HTMLDivElement | null = null;
let root: Root | null = null;
function mount(leftUnit: string, rightUnit: string, series: TimeChartSeries[], yAxisLeft = false): uPlot.Options {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  act(() => { root!.render(<TimeChart times={TIMES} series={series} height={150} leftUnit={leftUnit} rightUnit={rightUnit} hideLegend yAxisLeft={yAxisLeft} />); });
  return cap.spec!.buildOptions(600) as uPlot.Options;
}
beforeEach(() => { cap.spec = null; });
afterEach(() => { act(() => { root?.unmount(); }); host?.remove(); host = null; root = null; setLangSource(() => 'en'); });

type SplitsFn = (u: uPlot, i: number, mn: number, mx: number) => number[];
type ValuesFn = (u: uPlot, splits: number[]) => string[];
const fakeU = (y: [number, number], y2: [number, number]) => ({
  bbox: { height: 120 },
  scales: { y: { min: y[0], max: y[1] }, y2: { min: y2[0], max: y2[1] } },
}) as unknown as uPlot;
const roundIn = (v: number, unit: number, step: number) => Math.abs(v / unit / step - Math.round(v / unit / step)) < 1e-6;

const SERIES: TimeChartSeries[] = [
  { key: 'a', label: 'heap', data: [3.3 * GiB, 4.1 * GiB, 4.45 * GiB], color: 'var(--accent)', type: 'line' },
  { key: 'b', label: 'rss', data: [200 * MiB, 500 * MiB, 800 * MiB], color: 'var(--text2)', type: 'line', axis: 'right' },
];

describe('TimeChart bayt ekseni', () => {
  it('üst şerit (varsayılan ana eksen): [0, yarı, tepe] kalır, etiket bytes()', () => {
    const o = mount('bytes', 'B', SERIES);
    const u = fakeU([0, 4.67 * GiB], [0, 880 * MiB]);
    const top = (o.axes![1].splits as unknown as SplitsFn)(u, 1, 0, 4.67 * GiB);
    expect(top).toEqual([0, 4.67 * GiB / 2, 4.67 * GiB]);
    expect((o.axes![1].values as ValuesFn)(u, top.slice(1))).toEqual(top.slice(1).map(v => bytes(v, 'en')));
  });

  it('dikey sol (yAxisLeft) ve sağ: IEC biriminde yuvarlak tick + bytes() etiketi', () => {
    const o = mount('bytes', 'B', SERIES, true);
    const u = fakeU([0, 4.67 * GiB], [0, 880 * MiB]);
    const left = (o.axes![1].splits as unknown as SplitsFn)(u, 1, 0, 4.67 * GiB);
    expect(left.length).toBeGreaterThanOrEqual(2);
    for (const v of left) expect(roundIn(v, GiB, 0.5)).toBe(true);
    expect((o.axes![1].values as ValuesFn)(u, left.filter(v => v !== 0))).toEqual(left.filter(v => v !== 0).map(v => bytes(v, 'en')));
    const right = (o.axes![2].splits as unknown as SplitsFn)(u, 2, 0, 880 * MiB);
    for (const v of right) expect(roundIn(v, MiB, 1)).toBe(true);
    expect((o.axes![2].values as ValuesFn)(u, [512 * MiB])).toEqual(['512 MiB']);
  });

  it('eksen = ipucu = bytes() (TR)', () => {
    setLangSource(() => 'tr');
    const o = mount('bytes', '', SERIES.slice(0, 1));
    const v = 4.67e9;
    const axis = (o.axes![1].values as ValuesFn)(fakeU([0, 5 * GiB], [0, 1]), [v])[0];
    const tip = sortedTooltipRows([{ label: 'heap', color: '#000', value: v, unit: 'bytes' }])[0].text;
    expect(axis).toBe('4,35 GiB');
    expect(tip).toBe(axis);
    expect(tip).toBe(bytes(v, 'tr'));
  });

  it('bayt dışı birim: [0, yarı, tepe] ve eski etiketler', () => {
    const o = mount('ms', '%', SERIES.map(s => ({ ...s, data: [100, 200, 300] })));
    const u = fakeU([0, 1500], [0, 40]);
    expect((o.axes![1].splits as unknown as SplitsFn)(u, 1, 0, 1500)).toEqual([0, 750, 1500]);
    expect((o.axes![1].values as ValuesFn)(u, [0, 750, 1500])).toEqual(['0', '750ms', '1.5s']);
    expect((o.axes![2].values as ValuesFn)(u, [12.5])).toEqual(['12.5%']);
  });
});
