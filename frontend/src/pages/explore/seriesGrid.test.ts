import { describe, it, expect } from 'vitest';
import type { PanelData, PanelSeries } from './PanelStack';
import { seriesGrid } from './seriesGrid';

const s = (label: string, pts: [number, number][], over: Partial<PanelSeries> = {}): PanelSeries =>
  ({ label, color: '#123456', points: pts.map(([time, value]) => ({ time, value })), ...over });
const panel = (series: PanelSeries[], over: Partial<PanelData> = {}): PanelData =>
  ({ key: 'A', letter: 'A', desc: 'p95', unit: 'ms', isFormula: false, state: 'ready', series, more: 0, ...over });
const names = (g: ReturnType<typeof seriesGrid>) => g!.tiles.map(t => t.row.label);

describe('seriesGrid — küçük grafikler', () => {
  it('bütün karolar aynı tavanı ve aynı kovaları kullanır; eksik kova null', () => {
    const g = seriesGrid(panel([s('hızlı', [[1, 5], [3, 7]]), s('yavaş', [[1, 400], [2, 420], [3, 440]])]), new Set())!;
    expect(g.max).toBe(440);
    expect(g.times).toEqual([1, 2, 3]);
    expect(names(g)).toEqual(['yavaş', 'hızlı']); // ortalaması yüksek olan önce
    expect(g.tiles[1].values).toEqual([5, null, 7]);
  });

  it('sıra bütün aralığın değerine göre, kayıt sayısı sunucudan', () => {
    const g = seriesGrid(panel([
      s('sivri', [[1, 1], [2, 900]], { window: 2, calls: 12 }),
      s('düz', [[1, 300], [2, 300]], { window: 300, calls: 5000 }),
    ]), new Set())!;
    expect(names(g)).toEqual(['düz', 'sivri']);
    expect(g.tiles.map(t => t.calls)).toEqual([5000, 12]);
  });

  it('kaydı az olan sonda: sınır ölçüye göre; sayı yoksa ya da ölçü sayımsa hayır', () => {
    const p = panel([s('a', [[1, 5]], { calls: 150 }), s('b', [[1, 4]], { calls: 200 }), s('c', [[1, 3]])]);
    const got = (agg?: string) => seriesGrid(p, new Set(), agg)!.tiles.map(t => t.row.label + (t.low ? ' az' : ''));
    expect(got('p95')).toEqual(['b', 'c', 'a az']);
    expect(got('p99')).toEqual(['c', 'a az', 'b az']);
    expect(got('p50')).toEqual(['a', 'b', 'c']);
    expect(got('count')).toEqual(['a', 'b', 'c']);
  });

  it('gizlenen seri çizilmez; "Diğer" sonda, toplanabilir ölçüde hiç', () => {
    const all = [s('Diğer', [[1, 999]], { others: 4 }), s('a', [[1, 1]]), s('b', [[1, 2]])];
    expect(names(seriesGrid(panel(all), new Set(['A:b'])))).toEqual(['a', 'Diğer']);
    expect(names(seriesGrid(panel(all, { unit: '/s' }), new Set()))).toEqual(['b', 'a']);
  });

  it('SLO yakınsa ölçeğe girer, uzaksa çizgileri ezmez', () => {
    const near = seriesGrid(panel([s('a', [[1, 600]])], { thresholds: [{ value: 1000, label: 'SLO' }] }), new Set())!;
    expect([near.max, near.slo?.inScale]).toEqual([1000, true]);
    const far = seriesGrid(panel([s('a', [[1, 100]])], { thresholds: [{ value: 1000, label: 'SLO' }] }), new Set())!;
    expect([far.max, far.slo?.inScale]).toEqual([100, false]);
  });

  it('hazır olmayan ya da boş panel karo üretmez', () => {
    expect(seriesGrid(panel([], { state: 'loading' }), new Set())).toBeNull();
    expect(seriesGrid(panel([]), new Set())).toBeNull();
  });
});
