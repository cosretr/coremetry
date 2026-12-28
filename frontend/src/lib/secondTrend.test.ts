import { describe, expect, it } from 'vitest';
import { secondSeries, secondTrendWindow } from './secondTrend';
import type { SecondTrend } from './types';

// 2026-12-28 — ≤ 10 dk pencerenin 1 saniyelik istek / hata çizgisi.
const NS = 1e9;
const trend = (over: Partial<SecondTrend> = {}): SecondTrend => ({
  fromSec: 100, toSec: 104, settledToSec: 104,
  points: [{ s: 100, c: 60, e: 0 }, { s: 101, c: 60, e: 30 }, { s: 103, c: 120, e: 0 }], ...over,
});

describe('secondTrendWindow', () => {
  it('10 dakika dahil, uzunu ve boşu değil', () => {
    expect(secondTrendWindow(0, 600 * NS)).toBe(true);
    expect(secondTrendWindow(0, 602 * NS)).toBe(false);
    expect(secondTrendWindow(5, 5)).toBe(false);
  });
});

describe('secondSeries', () => {
  it('saniye ızgarası: çağrısız saniye 0 istek, hata yüzdesi değersiz', () => {
    const s = secondSeries(trend())!;
    expect(s.calls.map(p => p.value)).toEqual([60, 60, 0, 120]);
    expect(s.calls.map(p => p.time)).toEqual([100, 101, 102, 103].map(t => t * NS));
    expect(s.errors.map(p => p.value)).toEqual([0, 30, 0, 0]);
    expect(s.ok.map(p => p.value)).toEqual([60, 30, 0, 120]);
    expect(s.errorPct!.map(p => p.value)).toEqual([0, 50, NaN, 0]);
  });
  it('dolmamış saniye çizilmez', () => {
    expect(secondSeries(trend({ settledToSec: 102 }))!.calls).toHaveLength(2);
  });
  it('saniyede 50 çağrının altında hata yüzdesi 10 saniyede kalır', () => {
    const s = secondSeries(trend({ points: [{ s: 100, c: 10, e: 1 }, { s: 101, c: 10, e: 0 }] }))!;
    expect(s.errorPct).toBeNull();
    expect(s.calls).toHaveLength(4);
  });
  it('boş ya da yok → null (sayfa kendi serisini çizer)', () => {
    expect(secondSeries(null)).toBeNull();
    expect(secondSeries(trend({ points: [], reason: 'sparse' }))).toBeNull();
  });
});
