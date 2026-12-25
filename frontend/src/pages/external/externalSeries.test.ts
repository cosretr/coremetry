import { describe, it, expect } from 'vitest';
import { externalTrendSeries, sparkValues } from './externalSeries';
import { dbTrendPanelTitle } from '@/pages/databases/trendBucket';
import { dbTrendBridgeBuckets } from '@/pages/databases/trendGrid';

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
    // 1 dk ve üstü: kova kendi değeri (sonrakiler 0). Adım < 60 sn: son 60 sn'lik
    // kayan pencere — çağrı sonraki kovalarda azalarak sürer, pencere dolunca 0.
    if (step >= 60) expect(s.calls[0].points.slice(1).every(p => p.value === 0)).toBe(true);
    else expect(s.calls[0].points.slice(Math.ceil(60 / step)).every(p => p.value === 0)).toBe(true);
  });

  it('sunucunun rps / errorRate alanları önceliklidir; yoksa kovadan türetilir', () => {
    const s = externalTrendSeries([
      pt(0, 120, { errors: 6, rps: 2.5, errorRate: 7 }),
      pt(60, 60, { errors: 6 }),
    ], 60, 0, 120);
    expect(s.calls[0].points.map(p => p.value)).toEqual([2.5, 1]);
    expect(s.errors[0].points.map(p => p.value)).toEqual([7, 10]);
  });

  it('çağrısız kova hata % / gecikme almaz (0 uydurulmaz; ızgarada değersiz NaN)', () => {
    const s = externalTrendSeries([pt(0, 10, { avgMs: 5, p95Ms: 20 }), pt(60, 0), pt(120, 10, { avgMs: 6, p95Ms: 21 })], 60, 0, 180);
    expect(s.errors[0].points.map(p => p.time / 1e9 - 30)).toEqual([0, 60, 120]);
    expect(s.errors[0].points.map(p => p.value)).toEqual([0, NaN, 0]);
    expect(s.latency.map(x => x.groupKey[0])).toEqual(['Avg', 'P95', 'P99']);
    expect(s.latency[0].points.map(p => p.value)).toEqual([5, NaN, 6]);
  });

  // v0.10.2673 — 10 sn kova: değer serileri pencere ızgarasında (boş kova
  // NaN), köprü kararı panelde (bridgeNullRuns = dbTrendBridgeBuckets).
  it('10 sn: hata % / gecikme ızgarada, boş kova NaN, son kısmi kova dahil', () => {
    const s = externalTrendSeries([pt(0, 5, { errors: 1 }), pt(40, 5)], 10, 0, 55);
    // 2026-12-20 — adım < 60 sn: çağrı/s ve hata % son 60 sn'nin kayan
    // penceresinden (Grafana rate[1m] gibi; kova kova zıplamaz). Pencere başta
    // kısa (henüz 6 kova yok). Dolmakta olan son kova (50–55) yok.
    expect(s.errors[0].points.map(p => p.time / 1e9 - 5)).toEqual([0, 10, 20, 30, 40]);
    expect(s.errors[0].points.map(p => p.value)).toEqual([20, 20, 20, 20, 10]);
    expect(s.latency[0].points.filter(p => Number.isFinite(p.value)).length).toBe(2);
    const calls = s.calls[0].points.map(p => p.value);
    [0.5, 0.25, 5 / 30, 0.125, 0.2].forEach((v, i) => expect(calls[i]).toBeCloseTo(v, 6));
  });

  it('kova etiketi ve köprü: 10 sn → "· 10 sn", 30 kova (5 dk); 1 dk / 5 dk → 5', () => {
    expect(dbTrendPanelTitle('Çağrı / sn', 10)).toBe('Çağrı / sn · 10 sn');
    expect(dbTrendBridgeBuckets(10)).toBe(30);
    expect(dbTrendBridgeBuckets(60)).toBe(5);
    expect(dbTrendBridgeBuckets(300)).toBe(5);
  });

  it('eski kaynak (p95 yok): ortalama + P99, boş P95 serisi yok', () => {
    const s = externalTrendSeries([pt(0, 10), pt(300, 10)], 300, 0, 600);
    expect(s.latency.map(x => x.groupKey[0])).toEqual(['Avg', 'P99']);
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

// v0.10.2706 (operatör: "grafiklerin bitiminde çizgi direkt aşağıya iniyor").
describe('verisi henüz tamamlanmamış son kovalar', () => {
  it('sunucunun sınırını aşan kova 0 çizilmez; sınır yoksa pencere sonu', () => {
    const pts = [pt(0, 60), pt(60, 60), pt(120, 3)]; // 180–240 hiç gelmedi
    expect(externalTrendSeries(pts, 60, 0, 240, 150).calls[0].points.map(p => p.value)).toEqual([1, 1]);
    expect(externalTrendSeries(pts, 60, 0, 240).calls[0].points.map(p => p.value)).toEqual([1, 1, 0.05, 0]);
  });
});

describe('sparkValues', () => {
  it('adım ızgarası: çağrısız adım 0', () => {
    expect(sparkValues([{ t: 0, calls: 3, errors: 0 }, { t: 240, calls: 1, errors: 1 }], 120, 0, 360)).toEqual([3, 0, 1]);
  });
  it('yarım kenar adımları çizilmez; çağrı yalnız oradaysa bütün ızgara', () => {
    const p = (t: number, calls: number) => ({ t, calls, errors: 0 });
    expect(sparkValues([p(0, 1), p(120, 8), p(240, 9), p(360, 2)], 120, 60, 400)).toEqual([8, 9]);
    expect(sparkValues([p(360, 2)], 120, 60, 400)).toEqual([0, 0, 0, 2]);
  });
  it('adım yoksa yalnız gelen noktalar; boş → []', () => {
    expect(sparkValues([{ t: 9, calls: 2, errors: 0 }, { t: 3, calls: 1, errors: 0 }], 0, 0, 10)).toEqual([1, 2]);
    expect(sparkValues(undefined, 60, 0, 60)).toEqual([]);
  });
});
