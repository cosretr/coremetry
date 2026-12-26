import { describe, it, expect } from 'vitest';
import { errorPct, errorTotals, kpiDelta, kpiState, kpiTrend, lastOf, stepOf, totalsFromSteps, vals } from './overviewKpi';
import type { SpanMetricSeries } from '@/lib/types';

// v0.10.2720 (H2/H3) — karo aralığın tamamını gösterir; değer yokken 0 yazmaz.
const pts = (v: number[], step = 60) => v.map((value, i) => ({ time: (i + 1) * step * 1e9, value }));

describe('aralık toplamı', () => {
  it('öğlenki hata akşam kaybolmaz: son adım 0, aralık oranı değil', () => {
    const t = totalsFromSteps(pts([10, 10, 10, 10]), pts([0, 40, 0, 0]), 60)!;
    expect(t.requests).toBe(2400);
    expect(errorPct(t)).toBeCloseTo(10);
    expect(lastOf([0, 40, 0, 0])).toBe(0);
  });
  it('hata oranı istek ağırlıklıdır, yüzdelerin ortalaması değil', () => {
    expect(errorPct(totalsFromSteps(pts([99, 1]), pts([0, 100]), 60))).toBeCloseTo(1);
  });
  it('adım sunucudan gelmezse en küçük boşluktan; seri yoksa null', () => {
    expect(stepOf([{ time: 0, value: 1 }, { time: 300e9, value: 1 }, { time: 360e9, value: 1 }])).toBe(60);
    expect(totalsFromSteps(pts([2, 2]), null, null)).toEqual({ requests: 240, errors: null });
    expect(totalsFromSteps([], [], 60)).toBeNull();
    expect(totalsFromSteps(undefined, undefined, 60)).toBeNull();
  });
  it('istek yoksa ya da hata bilinmiyorsa oran yok', () => {
    expect(errorPct({ requests: 0, errors: 0 })).toBeNull();
    expect(errorPct({ requests: 5, errors: null })).toBeNull();
    expect(errorPct({ requests: 5, errors: 0 })).toBe(0);
  });
  it('metrik: pencere sorgusu önce; okunamazsa ya da adımlarla çelişen 0 ise adımlar', () => {
    const steps = { requests: 100, errors: 7 };
    expect(errorTotals(200, 4, steps)).toEqual({ requests: 200, errors: 4 });
    expect(errorTotals(200, null, steps)).toBe(steps);
    expect(errorTotals(200, 0, steps)).toBe(steps);
    expect(errorTotals(200, 0, { requests: 100, errors: 0 })).toEqual({ requests: 200, errors: 0 });
  });
});

describe('kpiState', () => {
  it('sıfır ölçülmüş değerdir; yokluğun nedeni ayrı', () => {
    expect(kpiState({ value: 0 })).toBe('ok');
    expect(kpiState({ value: null, pending: true, failed: true })).toBe('loading');
    expect(kpiState({ value: null, failed: true, requests: null })).toBe('error');
    expect(kpiState({ value: null, requests: 0 })).toBe('noreq');
    expect(kpiState({ value: null, requests: 12 })).toBe('nodata');
  });
});

describe('lastOf', () => {
  it('sonlu olmayan sondaki noktayı atlar', () => {
    expect(lastOf([1, 2, NaN, null])).toBe(2);
    expect(lastOf([])).toBeNull();
  });
});

// v0.10.842 — Operator-reported: boşta bir batch servisinde (3h pencere, rate
// hep 0) /metric-red error_rate serisi `points: null` ile geldi; vals()
// null üstünde .map çağırdı ve React hata sınırı TÜM /service sayfasını
// aldı. Go tarafı artık [] yazar; burası ikinci katman (sayfa-düzeyi sınır).
describe('vals', () => {
  it('points null gelirse boş dizi döner, fırlatmaz', () => {
    const nullPoints = [{ groupKey: [], points: null }] as unknown as SpanMetricSeries[];
    expect(vals(nullPoints)).toEqual([]);
  });

  it('ilk serinin değerlerini sırayla verir; seri yoksa boş', () => {
    expect(vals([{ groupKey: [], points: [{ time: 1, value: 2 }, { time: 2, value: 3 }] }])).toEqual([2, 3]);
    expect(vals(undefined)).toEqual([]);
    expect(vals(null)).toEqual([]);
    expect(vals([])).toEqual([]);
  });
});

describe('kpiDelta / kpiTrend (H11)', () => {
  it('yüzde ve puan; hata oranında %2 → %4 = 2 puan', () => {
    expect(kpiDelta(110, 100, 'pct', 'up')).toEqual({ value: 10, unit: 'pct', dir: 'up', bad: true });
    expect(kpiDelta(4, 2, 'pt', 'up')).toEqual({ value: 2, unit: 'pt', dir: 'up', bad: true });
    expect(kpiDelta(100.2, 100, 'pct', 'up')).toMatchObject({ dir: 'flat', bad: false });
  });
  it('iyileşme ve eğilim renksiz; Throughput düşüşü kötüleşme', () => {
    expect(kpiDelta(90, 100, 'pct', 'up')).toMatchObject({ dir: 'down', bad: false });
    expect(kpiDelta(90, 100, 'pct', 'down')).toMatchObject({ dir: 'down', bad: true });
    expect(kpiTrend([1, 1, 2, 2, 3, 3], 'pct')).toMatchObject({ dir: 'up', bad: false });
  });
  it('taban yoksa fark yok; sıfırdan başlayan hata oranı puanla yazılır', () => {
    expect(kpiDelta(5, null, 'pct')).toBeNull();
    expect(kpiDelta(5, 0, 'pct')).toBeNull();
    expect(kpiDelta(0, 0, 'pt')).toBeNull();
    expect(kpiDelta(3, 0, 'pt', 'up')).toMatchObject({ value: 3, bad: true });
    expect(kpiTrend([1, 2, 3], 'pct')).toBeNull();
  });
});
