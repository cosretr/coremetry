import { describe, expect, it } from 'vitest';
import { findJumpIn } from './jump';
import { blankMxQuery, type MxQuery } from './model';
import { causeIn, causeWindow, isAdditive, rankCauses, valueLevels, type ValueLevels } from './spikeCause';

const v = (value: string, before: number | null, during: number | null): ValueLevels => ({ value, before, during });
const q = (p: Partial<MxQuery>): MxQuery => ({ ...blankMxQuery('A'), metric: 'm', ...p });

describe('findJumpIn', () => {
  it('hız penceresinin yaydığı artışı sık noktalarda da bulur', () => {
    // 360 nokta, artış 10 noktaya yayılıyor, 60 nokta sürüyor
    const ramp = (i: number) => (i < 200 || i >= 270 ? 0 : i < 210 ? (i - 200) / 10 : i < 260 ? 1 : (270 - i) / 10);
    const j = findJumpIn(Array.from({ length: 360 }, (_, i) => 100 + 300 * ramp(i) + (i % 3)))!;
    expect(j.start).toBeGreaterThanOrEqual(203);
    expect(j.start).toBeLessThanOrEqual(207);
    expect(j.end).toBeGreaterThanOrEqual(262);
    expect(j.end).toBeLessThanOrEqual(267);
    expect(findJumpIn(Array.from({ length: 360 }, (_, i) => 100 + (i % 3)))).toBeNull();
  });
});

describe('causeWindow', () => {
  it('hızda geçiş noktaları iki aralığın da dışında; uzun artışta ilk 30 nokta', () => {
    expect(causeWindow(q({ fn: 'rate' }), 10_000, 20_000, 60)).toEqual({ beforeFrom: 9_100, beforeTo: 9_700, duringFrom: 10_120, duringTo: 11_860, stepSec: 60 });
    expect(causeWindow(q({ fn: 'raw' }), 10_000, 10_060, 60)).toEqual({ beforeFrom: 9_340, beforeTo: 9_940, duringFrom: 10_000, duringTo: 10_060, stepSec: 60 });
  });
  it('değerlerin iki düzeyi noktalardan; hiç noktası yoksa null', () => {
    const w = causeWindow(q({ fn: 'raw' }), 1_000, 1_060, 60);
    const pts = (...p: [number, number][]) => p.map(([t, value]) => ({ time: t * 1e9, value }));
    expect(valueLevels([
      { groupKey: ['zone="a"'], points: pts([400, 1], [940, 3], [1_000, 9], [1_060, 11], [1_120, 99]) },
      { groupKey: ['zone="b"'], points: pts([1_000, 5]) },
    ], 'zone', w)).toEqual([v('a', 2, 10), v('b', null, 5)]);
  });
});

describe('causeIn', () => {
  it('toplanan sayıda artıştaki pay', () => {
    expect(causeIn('zone', [v('a', 40, 42), v('b', 30, 330), v('c', 30, 30)], true, { before: 100, after: 402 }))
      .toMatchObject({ value: 'b', before: 30, during: 330, share: 300 / 302, others: 2, steady: 2 });
    expect(causeIn('status', [v('200', 100, 101), v('500', null, 60)], true, { before: 100, after: 161 })).toMatchObject({ value: '500', before: 0 });
  });
  it('zaten trafiğin çoğunu taşıyan, dağılmış ya da tek değerli etiket açıklama değildir', () => {
    expect(causeIn('zone', [v('a', 90, 180), v('b', 10, 20)], true, { before: 100, after: 200 })).toBeNull();
    expect(causeIn('pod', [v('a', 10, 20), v('b', 10, 21), v('c', 10, 20)], true, { before: 30, after: 61 })).toBeNull();
    expect(causeIn('zone', [v('a', 10, 90)], true, { before: 10, after: 90 })).toBeNull();
  });
  it('yüzdelikte pay yok; yalnız bir değer artmış olmalı', () => {
    const c = causeIn('zone', [v('a', 0.1, 0.11), v('b', 0.1, 0.8), v('c', 0.2, 0.2), v('d', null, 3)], false, { before: 0.1, after: 0.4 })!;
    expect(c).toMatchObject({ value: 'b', others: 3, steady: 2 });
    expect(c.share).toBeUndefined();
    expect(causeIn('zone', [v('a', 0.1, 0.7), v('b', 0.1, 0.8)], false, { before: 0.1, after: 0.75 })).toBeNull();
  });
  it('sıralama: açıklayıcı önce, yakın puanda etiket sırası', () => {
    const c = (label: string, score: number) => ({ label, value: '', before: 0, during: 1, others: 1, steady: 1, score });
    expect(rankCauses([c('cluster', 0.93), null, c('route', 0.5), c('pod', 0.95)]).map(x => x.label)).toEqual(['cluster', 'pod', 'route']);
  });
  it('hangi sorgu toplanır', () => {
    expect([q({ fn: 'rate', agg: 'sum' }), q({ fn: 'raw', agg: 'avg' }), q({ fn: 'p95', agg: 'sum' }), q({ fn: 'mean', agg: 'sum' })].map(isAdditive)).toEqual([true, false, false, false]);
  });
});
