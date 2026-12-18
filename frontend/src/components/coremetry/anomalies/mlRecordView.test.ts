import { describe, it, expect } from 'vitest';
import { fitRecordView, isLimitBand } from './mlRecord';
import type { MLRecordView } from '@/lib/types';

// 2026-12-18 (operatör: bellek sızıntısı grafiği düz çizgi) — eksen ölçülen
// seriye oturur; veriden uzak bant kenarı görünüme kırpılır.
const GiB = 1024 ** 3;
const ramp = (from: number, to: number, n: number) => Array.from({ length: n }, (_, i) => from + ((to - from) * i) / (n - 1));

describe('fitRecordView', () => {
  it('sızıntı: 3,4 → 4,3 GiB, bant 0 – 8 GiB → görünüm veriye yakın, eğim görünür', () => {
    const v = ramp(3.4 * GiB, 4.3 * GiB, 72);
    const r = fitRecordView(v, v.map(() => 0), v.map(() => 8 * GiB));
    expect(r.clipped).toBe(true);
    const [lo, hi] = r.range!;
    expect(lo).toBeGreaterThan(3 * GiB);
    expect(hi).toBeLessThan(4.7 * GiB);
    // artış eksen yüksekliğinin çoğunu kaplar (eskiden ~%11)
    expect((4.3 - 3.4) * GiB / (hi - lo)).toBeGreaterThan(0.6);
    expect(r.lo!.every(x => x === lo)).toBe(true);
    expect(r.hi!.every(x => x === hi)).toBe(true);
  });
  it('dar bant verinin yanında → bant aynen, kırpma yok', () => {
    const v = [43, 44, 42, 43, 60, 61, 43];
    const lo = v.map(() => 30);
    const hi = v.map(() => 50);
    const r = fitRecordView(v, lo, hi);
    expect(r.clipped).toBe(false);
    expect(r.lo).toEqual(lo);
    expect(r.hi).toEqual(hi);
  });
  it('bugünkü sıradan kayıt (gecikme 43 – 135, bant 0 – 95) kırpılmaz', () => {
    const v = Array.from({ length: 30 }, (_, i) => (i >= 10 && i < 15 ? 135 : 43));
    const r = fitRecordView(v, v.map(() => 0), v.map(() => 95));
    expect(r.clipped).toBe(false);
    expect(r.lo![0]).toBe(0);
  });
  it('düz seri: asgari pay, uzak bant kırpılır', () => {
    const v = Array.from({ length: 10 }, () => 100);
    const r = fitRecordView(v, v.map(() => 0), v.map(() => 1000));
    expect(r.range).toEqual([95, 105]);
    expect(r.clipped).toBe(true);
    expect(fitRecordView(v, v.map(() => 90), v.map(() => 110)).clipped).toBe(false);
    expect(fitRecordView([0, 0, 0], null, null).range).toEqual([0, 1]);
  });
  it('değer bandın çok dışında: bant kırpılmaz, sapma görünür', () => {
    const v = [50, 51, 49, 50, 500, 520, 50];
    const r = fitRecordView(v, v.map(() => 40), v.map(() => 60));
    expect(r.clipped).toBe(false);
    const apart = fitRecordView([1000, 1010, 1005], [10, 10, 10], [20, 20, 20]);
    expect(apart.clipped).toBe(false);
    expect(apart.lo).toEqual([10, 10, 10]);
    expect(apart.range![0]).toBeLessThanOrEqual(10);
  });
  it('bant yok / veri yok', () => {
    const r = fitRecordView([3, 4, 5], null, null);
    expect(r.lo).toBeNull();
    expect(r.clipped).toBe(false);
    expect(r.range![0]).toBeLessThan(3);
    expect(fitRecordView([], null, null).range).toBeNull();
    expect(fitRecordView([Number.NaN], [0], [1]).range).toBeNull();
  });
});

describe('isLimitBand', () => {
  const base = { detector: 'pod_mem_leak', baseline: { expected: 4.4 * GiB, lo: 0, hi: 8 * GiB, method: 'mem_limit', stepSec: 300 } } as MLRecordView;
  it('pod_mem_leak + mem_limit + lo 0 → limit bandı', () => {
    expect(isLimitBand(base)).toBe(true);
    expect(isLimitBand({ ...base, baseline: { ...base.baseline, method: 'mem_window_start' } })).toBe(false);
    expect(isLimitBand({ ...base, detector: 'op_latency' })).toBe(false);
    expect(isLimitBand({ ...base, baseline: { ...base.baseline, lo: 1 } })).toBe(false);
  });
});
