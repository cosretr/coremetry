import { describe, it, expect } from 'vitest';
import { medianStep, isBridgeableGap, filterGapsPx, nearestFilledIdx, isolatedPointIdxs, bridgeRunFactor, bridgeGapsRefiner } from './gapPolicy';

// uPlot Aşama 2 madde 3+4 — gap köprüleme + cursor dolu-örnek snap'i.
// Kontrat: tek kaçmış scrape köprülenir, gerçek kesinti kırık kalır;
// hover en yakın dolu örneğe sınırlı pencerede snap'ler.

describe('medianStep', () => {
  it('düzenli adım → adımın kendisi', () => {
    expect(medianStep([0, 60, 120, 180])).toBe(60);
  });
  it('birkaç gap medyanı bozmaz', () => {
    // 60'lık adım, bir 300'lük delik: medyan hâlâ 60
    expect(medianStep([0, 60, 120, 420, 480, 540])).toBe(60);
  });
  it('yetersiz veri → 0', () => {
    expect(medianStep([])).toBe(0);
    expect(medianStep([5])).toBe(0);
  });
});

describe('isBridgeableGap', () => {
  const step = 60;
  it('tek kaçmış bucket (gap = 2×step) → köprüle', () => {
    expect(isBridgeableGap(120, step)).toBe(true);
  });
  it('iki kaçmış bucket (gap = 3×step) → kır (gerçek kesinti)', () => {
    expect(isBridgeableGap(180, step)).toBe(false);
  });
  it('sınır: gap = 2.5×step tam eşik → kır', () => {
    expect(isBridgeableGap(150, step)).toBe(false);
  });
  it('bitişik noktalar (gap = step) → köprüle (zaten boşluk yok)', () => {
    expect(isBridgeableGap(60, step)).toBe(true);
  });
  it('step bilinmiyor (0) → köprüleme, mevcut davranış', () => {
    expect(isBridgeableGap(120, 0)).toBe(false);
  });
});

describe('filterGapsPx', () => {
  // pxPerSec = 2 → 60 sn = 120 px
  const pxPerSec = 2;
  const step = 60;
  it('kısa gap (2×step) listeden düşer (köprülenir), uzun kalır', () => {
    const gaps: [number, number][] = [
      [100, 340],  // 240px = 120sn = 2×step → köprüle
      [500, 920],  // 420px = 210sn = 3.5×step → kalır
    ];
    expect(filterGapsPx(gaps, pxPerSec, step)).toEqual([[500, 920]]);
  });
  it('step/pxPerSec bilinmiyor → dokunma (tüm gap listesi aynen)', () => {
    const gaps: [number, number][] = [[1, 2]];
    expect(filterGapsPx(gaps, 0, step)).toEqual(gaps);
    expect(filterGapsPx(gaps, pxPerSec, 0)).toEqual(gaps);
  });
});

describe('nearestFilledIdx', () => {
  const vals = [10, null, null, 40, null, 60];
  it('dolu index olduğu gibi döner', () => {
    expect(nearestFilledIdx(vals, 0)).toBe(0);
    expect(nearestFilledIdx(vals, 3)).toBe(3);
  });
  it('null index en yakın doluya snap (pencere içinde)', () => {
    expect(nearestFilledIdx(vals, 4)).toBe(3);   // sol 1 mesafe
    expect(nearestFilledIdx(vals, 2)).toBe(3);   // sağ 1 mesafe
  });
  it('eşit uzaklıkta soldaki kazanır', () => {
    // idx 1: sol 0 (mesafe 1), sağ 3 (mesafe 2) → 0... idx 2: sol 0 (2), sağ 3 (1) → 3
    expect(nearestFilledIdx([10, null, null, 40], 1)).toBe(0);
    expect(nearestFilledIdx([10, null, 30], 1)).toBe(0); // eşit → sol
  });
  it('pencere dışı → orijinal index (sınırsız arama YOK)', () => {
    expect(nearestFilledIdx([1, null, null, null, null, null, 7], 3, 2)).toBe(3);
  });
  it('sınır dışı index güvenli', () => {
    expect(nearestFilledIdx(vals, -1)).toBe(-1);
    expect(nearestFilledIdx(vals, 99)).toBe(99);
  });
});

// v0.10.1355 (operatör-raporlu, prod "5xx Hataları (Route bazında)") — iki
// örnekli seyrek seri boşluk null'la kırılınca SIKI doktrinde (spanNulls:
// false) hiç çizilmezdi; yalıtık örnek nokta olarak basılır.
describe('isolatedPointIdxs — yalıtık örnek noktası (v0.10.1355)', () => {
  const N = null;
  it.each<[string, (number | null)[], number[] | null]>([
    ['operatör vakası: iki örnek, arası null → iki nokta', [0.0042, N, N, N, 0.0033], [0, 4]],
    ['tek örnek (dizi = 1)', [5], [0]],
    ['ortada tek örnek', [N, N, 7, N, N], [2]],
    ['sürekli seri → nokta yok (çizgi var)', [1, 2, 3, 4], null],
    ['iki ardışık örnek segment çizer → nokta yok', [N, 1, 2, N], null],
    ['NaN null sayılır', [NaN, 3, NaN], [1]],
    ['segment + yalıtık karışık', [1, 2, N, 9, N, 4, 5], [3]],
    ['hepsi null', [N, N], null],
  ])('%s', (_n, vals, want) => { expect(isolatedPointIdxs(vals)).toEqual(want); });

  it('görünen pencere tarama sınırı; komşu pencere dışında doluysa nokta yok', () => {
    // i=2 dolu, i=1 dolu (pencere dışı) → çizgi oraya uzanıyor.
    expect(isolatedPointIdxs([N, 1, 2, N, 8, N], 2, 5)).toEqual([4]);
    // Pencere dışındaki yalıtık örnek çizilmez.
    expect(isolatedPointIdxs([3, N, N, N, 8, N], 2, 5)).toEqual([4]);
  });
});

// 2026-12-18 — AÇIK köprüleme (bridgeNullRuns). Varsayılan SIKI kalır.
describe('bridgeRunFactor / bridgeGapsRefiner — en çok N null köprülenir', () => {
  const step = 60;
  // N null'luk dizide uPlot boşluğu (N+1)·step genişliğinde.
  const gapFor = (nulls: number) => (nulls + 1) * step;
  it('N=5: 5 null köprülenir, 6 null boşluk kalır', () => {
    const f = bridgeRunFactor(5);
    expect(isBridgeableGap(gapFor(5), step, f)).toBe(true);
    expect(isBridgeableGap(gapFor(6), step, f)).toBe(false);
  });
  it('varsayılan faktör (SIKI dışı eski eşik 1.5) 5 null\'u KÖPRÜLEMEZ — gevşetme yalnız açık tercihle', () => {
    expect(isBridgeableGap(gapFor(5), step)).toBe(false);
  });
  it('refiner: kısa boşluk düşer, uzun boşluk kalır (1 px = 1 sn)', () => {
    const xs = Array.from({ length: 20 }, (_, i) => i * step);
    const u = { data: [xs], scales: { x: { min: 0 } }, valToPos: (v: number) => v } as unknown as Parameters<ReturnType<typeof bridgeGapsRefiner>>[0];
    const short: [number, number] = [0, gapFor(5)];
    const long: [number, number] = [step * 10, step * 10 + gapFor(6)];
    expect(bridgeGapsRefiner(5)(u, 1, 0, 19, [short, long])).toEqual([long]);
  });
});

describe('isolatedPointIdxs maxRun — köprülü panelde yalıtık örnek', () => {
  const N = null;
  it('maxRun=0 eski davranış (bayt-aynı)', () => {
    expect(isolatedPointIdxs([3, N, N, 4, N])).toEqual([0, 3]);
  });
  it('köprüyle bağlı örnek nokta OLMAZ; köprü mesafesi ötesindeki örnek nokta olur', () => {
    // 0 ile 3 arasında 2 null (≤5) → bağlı; 3 ile 10 arasında 6 null → kopuk.
    const v = [3, N, N, 4, N, N, N, N, N, N, 9];
    expect(isolatedPointIdxs(v, 0, v.length - 1, 5)).toEqual([10]);
  });
});
