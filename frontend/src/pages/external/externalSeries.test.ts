import { describe, it, expect } from 'vitest';
import { externalTrendSeries, sparkValues } from './externalSeries';

// v0.10.2671 (External audit Dilim 4) — detay grafiklerinin kovası
// sunucunun bucketSec'inden gelir (1 dk ≤ 6 sa, 5 dk üstü; ileride daha ince
// katman). Her birim için aynı kurallar: çağrısız tam kova 0 req/s, dolmakta
// olan son kova çizilmez, hata % / gecikme yalnız çağrı olan kovada.

const pt = (bucket: number, calls: number, extra: Record<string, number> = {}) =>
  ({ bucket, calls, errors: 0, avgMs: 10, p99Ms: 30, ...extra });

describe('externalTrendSeries — kova genişliği tablosu', () => {
  it.each([
    // [ad, bucketSec, pencere sonu (s), beklenen çağrı kovaları (başlangıç s)]
    ['10 sn', 10, 35, [0, 10, 20]],
    ['1 dk', 60, 150, [0, 60]],
    ['5 dk', 300, 900, [0, 300, 600]],
  ] as const)('%s: ızgara tam kovalar, zaman kova ortası', (_n, step, to, want) => {
    const s = externalTrendSeries([pt(0, step * 2)], step, 0, to);
    expect(s.calls[0].points.map(p => p.time / 1e9 - step / 2)).toEqual([...want]);
    expect(s.calls[0].points[0].value).toBe(2); // calls / bucketSec
    expect(s.calls[0].points.slice(1).every(p => p.value === 0)).toBe(true);
  });

  it('sunucunun rps / errorRate alanları önceliklidir; yoksa kovadan türetilir', () => {
    const s = externalTrendSeries([
      pt(0, 120, { errors: 6, rps: 2.5, errorRate: 7 }),
      pt(60, 60, { errors: 6 }),
    ], 60, 0, 120);
    expect(s.calls[0].points.map(p => p.value)).toEqual([2.5, 1]);
    expect(s.errors[0].points.map(p => p.value)).toEqual([7, 10]);
  });

  it('çağrısız kova hata % / gecikme almaz (0 uydurulmaz)', () => {
    const s = externalTrendSeries([pt(0, 10, { p50Ms: 5, p95Ms: 20 }), pt(60, 0), pt(120, 10, { p50Ms: 6, p95Ms: 21 })], 60, 0, 180);
    expect(s.errors[0].points.map(p => p.time / 1e9 - 30)).toEqual([0, 120]);
    expect(s.latency.map(x => x.groupKey[0])).toEqual(['P50', 'P95', 'P99']);
    expect(s.latency[0].points.map(p => p.value)).toEqual([5, 6]);
  });

  it('eski kaynak (p50/p95 yok): yalnız P99 serisi', () => {
    const s = externalTrendSeries([pt(0, 10), pt(300, 10)], 300, 0, 600);
    expect(s.latency.map(x => x.groupKey[0])).toEqual(['P99']);
  });

  it('bucketSec yoksa doldurma yok, gelen kovalar sıralı', () => {
    const s = externalTrendSeries([pt(300, 5), pt(0, 5)], undefined, 0, 600);
    expect(s.calls[0].points.map(p => p.time / 1e9)).toEqual([0, 300]);
  });

  it('boş girdi → boş seriler (grafik boş durumu söyler)', () => {
    expect(externalTrendSeries(undefined, 60, 0, 60)).toEqual({ calls: [], errors: [], latency: [] });
    expect(externalTrendSeries([], 300, 0, 600)).toEqual({ calls: [], errors: [], latency: [] });
  });
});

describe('sparkValues', () => {
  it('adım ızgarası: çağrısız adım 0', () => {
    expect(sparkValues([{ t: 0, calls: 3, errors: 0 }, { t: 240, calls: 1, errors: 1 }], 120, 0, 360)).toEqual([3, 0, 1]);
  });
  it('adım yoksa yalnız gelen noktalar; boş → []', () => {
    expect(sparkValues([{ t: 9, calls: 2, errors: 0 }, { t: 3, calls: 1, errors: 0 }], 0, 0, 10)).toEqual([1, 2]);
    expect(sparkValues(undefined, 60, 0, 60)).toEqual([]);
  });
});
