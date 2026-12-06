import { describe, expect, it } from 'vitest';
import { peakThreshold, quantileOf, thinExemplars, type ThinExemplar } from './exemplarThin';

// v0.10.2604 — ◆ yalnız hata ve tepe dilimlerinde, aralıklı.
describe('thinExemplars', () => {
  const ex = (sec: number, value: number, kind: ThinExemplar['kind'] = 'slow'): ThinExemplar => ({ time: sec * 1e9, value, traceId: `t${sec}`, kind });
  const xOf = (t: number) => t; // 1 sn = 1 px

  it('düz dilimler (hata da olsa) çizilmez, yalnız tepeler', () => {
    const flat = Array.from({ length: 20 }, (_, i) => ex(i * 50, 10, i % 2 ? 'error' : 'slow'));
    const exs = [...flat, ex(1100, 60), ex(1200, 45, 'error')];
    const got = thinExemplars(exs, xOf, peakThreshold(exs.map(e => e.value)));
    expect(got.map(e => e.traceId)).toEqual(['t1100', 't1200']);
    expect(thinExemplars(flat, xOf, peakThreshold(flat.map(e => e.value)))).toEqual([]);
  });

  it('yakın işaretlerde hata önce, sonra yüksek değer; en az 28 px aralık', () => {
    const exs = [ex(100, 50), ex(110, 55), ex(120, 54, 'error'), ex(200, 52)];
    const got = thinExemplars(exs, xOf, 50);
    expect(got.map(e => e.traceId)).toEqual(['t120', 't200']);
  });

  it('pencere dışı (NaN) atlanır; boş seride tepe yok', () => {
    expect(thinExemplars([ex(5, 99)], () => NaN, 0)).toEqual([]);
    expect(quantileOf([], 0.9)).toBe(Number.POSITIVE_INFINITY);
    expect(thinExemplars([ex(5, 99)], xOf, peakThreshold([null]))).toEqual([]);
  });
});
