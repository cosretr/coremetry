// Y2 (explore-ab S4 önyüz ayağı) — "Ort" ve "Δ %" bütün aralığın değeriyle:
// 8 sakin + 4 yoğun dilimin p95 ortalaması 116 ms yazarken aralığın p95'i 290 ms.
import { describe, it, expect } from 'vitest';
import { buildPanels } from './PanelStack';
import { buildGroupRows } from './GroupTable';
import { blankQuery, defaultBuilderState, usesWindowValue, type BuilderState } from './model';
import type { SpanMetricSeries } from '@/lib/types';

const T = 1.7e18;
const STEP = 60;
const pts = (vs: number[], at = T) => vs.map((value, i) => ({ time: at + i * STEP * 1e9, value }));
const BUCKETS = [...Array<number>(8).fill(29), ...Array<number>(4).fill(290)]; // dilim ortalaması 116
const OFF = 24 * 3600 * 1e9;

function row(agg: string, cur: number | undefined, prev?: { points: number[]; window?: number }) {
  const state: BuilderState = { ...defaultBuilderState(), cmp: prev ? '24h' : undefined, queries: [{ ...blankQuery('A'), agg, splitBy: ['service.name'] }] };
  const series: SpanMetricSeries[] = [{ groupKey: ['cart'], points: pts(BUCKETS), window: cur }];
  const panels = buildPanels(state, {
    byLetter: { A: series }, from: T, errorByLetter: {}, exemplarsByLetter: {}, overlaysByLetter: {}, totalByLetter: { A: 1 },
    otlpExemplarsByLetter: {}, cappedByLetter: {}, othersByLetter: {}, lang: 'tr', noteByLetter: {}, stepByLetter: { A: STEP },
    compareByLetter: prev ? { A: [{ groupKey: ['cart'], points: pts(prev.points, T - OFF), window: prev.window }] } : {},
    compareStepByLetter: { A: STEP }, compareOffsetNs: prev ? OFF : 0,
  });
  return buildGroupRows(panels)[0];
}

describe('bütün aralığın değeri', () => {
  it('🔴 p95: "Ort" sunucunun değeri, dilim ortalaması değil', () => {
    expect(row('p95', 290)).toMatchObject({ avg: 290, avgWhole: true });
  });
  it('değer yoksa bugünkü hesap', () => {
    expect(row('p95', undefined)).toMatchObject({ avg: 116, avgWhole: false });
  });
  it('🔴 Δ %: iki tarafta da varsa ondan; 290 / 145 = +%100', () => {
    expect(row('p95', 290, { points: [100, 100], window: 145 })).toMatchObject({ prevValue: 145, deltaPct: 100 });
  });
  it('Δ %: bir taraf eksikse iki taraf da dilim ortalaması (karışık kıyas yok)', () => {
    expect(row('p95', 290, { points: [58, 58] })).toMatchObject({ avg: 290, prevValue: 58, deltaPct: 100 });
  });
  it('toplanabilir ölçü ve toplam / min / maks değişmez', () => {
    expect(row('count', 1392)).toMatchObject({ avg: 116, sum: 1392, avgWhole: false });
    for (const agg of ['count', 'rate', 'sum', 'min', 'max', 'band', 'apdex']) expect(usesWindowValue({ source: 'span', agg }), agg).toBe(false);
    for (const agg of ['avg', 'error_rate', 'p50', 'p90', 'p95', 'p99', 'p999']) expect(usesWindowValue({ source: 'span', agg }), agg).toBe(true);
    expect(usesWindowValue({ source: 'metric', agg: 'p95' })).toBe(false);
  });
});
