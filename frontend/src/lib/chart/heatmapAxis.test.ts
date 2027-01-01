import { describe, expect, it } from 'vitest';
import type { LatencyHeatmap } from '@/lib/types';
import { decadeEdges, heatmapTimeTicks, trimHeatmapRows } from './heatmapAxis';

// Sunucunun ızgarası: 0,1 ms'den başlar, onlukta 4 kutu, 28 satır.
const bins = Array.from({ length: 28 }, (_, j) => 10 ** (-1 + (j + 1) / 4));
const map = (filled: number[]): LatencyHeatmap => ({
  times: [0], durationBins: bins, maxCount: 1, counts: [bins.map((_, j) => (filled.includes(j) ? 1 : 0))],
  exemplars: [bins.map((_, j) => `t${j}`)],
});

describe('trimHeatmapRows', () => {
  it('en hızlının bir altı ile en yavaşın bir üstü kalır; örnek trace satırıyla birlikte kayar', () => {
    const d = trimHeatmapRows(map([8, 11]));
    expect(d.durationBins).toEqual(bins.slice(7, 13));
    expect(d.counts[0]).toEqual([0, 1, 0, 0, 1, 0]);
    expect(d.exemplars![0][1]).toBe('t8');
  });
  it('uçlarda taşmaz; boş harita aynen döner', () => {
    expect(trimHeatmapRows(map([0, 27])).durationBins).toHaveLength(28);
    const empty = map([]);
    expect(trimHeatmapRows(empty)).toBe(empty);
  });
});

describe('decadeEdges', () => {
  it('çizgiler tam 1 ms, 10 ms, 100 ms, … sınırında; taban da sayılır', () => {
    expect(decadeEdges(bins).slice(0, 4)).toEqual([{ edge: 4, ms: 1 }, { edge: 8, ms: 10 }, { edge: 12, ms: 100 }, { edge: 16, ms: 1000 }]);
    expect(decadeEdges(bins.slice(8, 11))[0]).toEqual({ edge: 0, ms: 10 });
  });
});

describe('heatmapTimeTicks', () => {
  it('yuvarlak saatler, en çok altı', () => {
    const t0 = new Date(2027, 0, 1, 9, 21).getTime() * 1e6;
    const ticks = heatmapTimeTicks(Array.from({ length: 121 }, (_, i) => t0 + i * 90e9)); // 3 sa
    expect(ticks.length).toBeLessThanOrEqual(6);
    expect(ticks.length).toBeGreaterThanOrEqual(3);
    expect(ticks.every(k => new Date(k.ns / 1e6).getMinutes() % 30 === 0)).toBe(true);
    expect(ticks[0].at).toBe(6); // 09:30 = 9 dk = 6 kutu
  });
});
