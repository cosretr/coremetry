import { describe, it, expect } from 'vitest';
import { dbTrendGrid, dbTrendBridgeBuckets, DB_TREND_BRIDGE_BUCKETS } from './trendGrid';
import type { DBDetailTrendPoint } from '@/lib/types';

// 2026-12-18 — /database detay grafikleri: boş dakikalar. Sunucu yalnız
// çağrı olan kovaları döndürür; ızgara burada kurulur.
const T0 = 1_800_000_000; // 60 ve 300'e bölünür
const pt = (sec: number, o: Partial<DBDetailTrendPoint> = {}): DBDetailTrendPoint => ({
  t: sec * 1e9, rps: 2, errorRate: 10, p99Ms: 40, avgMs: 12, p50Ms: 9, ...o,
});
const vals = (xs: { value: number }[]) => xs.map(x => (Number.isNaN(x.value) ? null : x.value));

describe('dbTrendGrid', () => {
  // Pencere 10 dk + 30 sn: 11 kova, sonuncusu (T0+600) dolmakta.
  const from = T0;
  const to = T0 + 630;
  const pts = [pt(T0), pt(T0 + 240, { errorRate: 0 }), pt(T0 + 600, { rps: 0.1 })];

  it('Çağrı/s: pencere içindeki çağrısız tam kova 0', () => {
    const g = dbTrendGrid(pts, 60, from, to);
    expect(g.calls).toHaveLength(11);
    expect(vals(g.calls).slice(0, 10)).toEqual([2, 0, 0, 0, 2, 0, 0, 0, 0, 0]);
  });

  it('Çağrı/s: dolmakta olan son kova çizilmez (sahte düşüş yok)', () => {
    const g = dbTrendGrid(pts, 60, from, to);
    expect(vals(g.calls)[10]).toBeNull();
    // Hata % ve süre o kovanın gerçek örneğini korur.
    expect(vals(g.p99)[10]).toBe(40);
  });

  it('Hata % ve süre: boş kova değersiz (asla 0); ölçülmüş 0 korunur', () => {
    const g = dbTrendGrid(pts, 60, from, to);
    expect(vals(g.errors)).toEqual([10, null, null, null, 0, null, null, null, null, null, 10]);
    for (const s of [g.avg, g.p99]) {
      expect(vals(s).filter(v => v === 0)).toEqual([]);
      expect(vals(s)[1]).toBeNull();
    }
    expect([vals(g.avg)[0], vals(g.p99)[0]]).toEqual([12, 40]);
  });

  it('sunucunun settledToSec sınırını aşan kova 0 çizilmez (v0.10.2706)', () => {
    const g = dbTrendGrid(pts, 60, from, to, T0 + 570);
    expect(vals(g.calls).slice(-3)).toEqual([0, null, null]);
  });

  it('ızgara pencere başından kova hizasıyla başlar (5 dk)', () => {
    const g = dbTrendGrid([pt(T0 + 600)], 300, T0 + 100, T0 + 1450);
    expect(g.calls.map(x => x.time / 1e9)).toEqual([T0, T0 + 300, T0 + 600, T0 + 900, T0 + 1200]);
    expect(vals(g.calls)).toEqual([0, 0, 2, 0, null]);
  });

  it('kova genişliği bilinmiyorsa doldurma yok, yalnız gelen kovalar', () => {
    const g = dbTrendGrid(pts, undefined, from, to);
    expect(vals(g.calls)).toEqual([2, 2, 0.1]);
  });

  it('boş yük → boş seriler (panel boş durumu)', () => {
    expect(dbTrendGrid([], 60, from, to).calls).toEqual([]);
  });

  it('köprü eşiği 5 kova', () => {
    expect(DB_TREND_BRIDGE_BUCKETS).toBe(5);
  });
});

// v0.10.2672 — db_summary_10s: köprü zaman tabanlı en az 5 dk; 1 dk / 5 dk
// kovada DEĞİŞMEZ (5 kova).
describe('dbTrendBridgeBuckets', () => {
  it('10 sn → 30 kova, 1 dk / 5 dk → 5, bilinmiyor → 5', () => {
    expect(dbTrendBridgeBuckets(10)).toBe(30);
    expect(dbTrendBridgeBuckets(60)).toBe(5);
    expect(dbTrendBridgeBuckets(300)).toBe(5);
    expect(dbTrendBridgeBuckets(undefined)).toBe(5);
    expect(dbTrendBridgeBuckets(0)).toBe(5);
  });
});
