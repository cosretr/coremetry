// formulaSeries tests (explore-v2 Phase 2; S2/Y1: grup başına hesap).

import { describe, it, expect } from 'vitest';
import { formulaGroups } from './formulaSeries';
import { blankQuery, type BuilderQuery } from './model';
import type { SpanMetricSeries } from '@/lib/types';

const mk = (groupKey: string[], pts: [number, number | null][]): SpanMetricSeries => ({
  groupKey,
  points: pts.map(([time, value]) => ({ time, value })),
} as SpanMetricSeries);

const q = (letter: string, splitBy: string[] = [], over: Partial<BuilderQuery> = {}): BuilderQuery =>
  ({ ...blankQuery(letter), agg: 'p95', splitBy, ...over });

const flat = [q('A'), q('B')];

describe('formulaGroups — bölmesiz sorgular', () => {
  const byLetter = {
    A: [mk([], [[1, 10], [2, 20], [3, 30]])],
    B: [mk([], [[1, 2], [2, 4]])], // 3. kova yok
  };

  it('yalnız ortak kovalar', () => {
    const r = formulaGroups('A / B', flat, byLetter);
    expect(r.groups).toEqual([{ label: '', points: [{ time: 1, value: 5 }, { time: 2, value: 5 }] }]);
    expect(r.unmatched).toBe(0);
  });

  it('oran yüzdesi', () => {
    expect(formulaGroups('B / A * 100', flat, byLetter).groups[0].points)
      .toEqual([{ time: 1, value: 20 }, { time: 2, value: 20 }]);
  });

  it('sıfıra bölme boşluk olur, Infinity değil', () => {
    const r = formulaGroups('A / B', flat, {
      A: [mk([], [[1, 10], [2, 20]])], B: [mk([], [[1, 0], [2, 4]])],
    });
    expect(r.groups[0].points).toEqual([{ time: 2, value: 5 }]);
  });

  it('NaN / null nokta sıfır sayılmaz, boşluk olur', () => {
    const r = formulaGroups('A + B', flat, {
      A: [mk([], [[1, NaN], [2, null], [3, 1]])], B: [mk([], [[1, 5], [2, 5], [3, 5]])],
    });
    expect(r.groups[0].points).toEqual([{ time: 3, value: 6 }]);
  });

  it('verisi olmayan harf ya da bozuk ifade → boş', () => {
    expect(formulaGroups('A / C', flat, byLetter)).toMatchObject({ groups: [], reason: 'noData' });
    expect(formulaGroups('A / B', flat, { A: byLetter.A, B: [] }).groups).toEqual([]);
    expect(formulaGroups('A +* B', flat, byLetter).groups).toEqual([]);
  });
});

describe('formulaGroups — bölünmüş sorgular (Y1)', () => {
  const split = [q('A', ['service.name']), q('B', ['service.name'])];

  it('🔴 p95 toplanmaz: her grup kendi A / B oranını alır', () => {
    const r = formulaGroups('A / B', split, {
      A: [mk(['cart'], [[1, 100]]), mk(['pay'], [[1, 900]])],
      B: [mk(['pay'], [[1, 300]]), mk(['cart'], [[1, 100]])],
    });
    expect(r.groups).toEqual([
      { label: 'service=cart', points: [{ time: 1, value: 1 }] },
      { label: 'service=pay', points: [{ time: 1, value: 3 }] },
    ]);
  });

  it('🔴 yalnız bir tarafta olan grup için değer yok, sayısı söylenir', () => {
    const r = formulaGroups('A / B', split, {
      A: [mk(['cart'], [[1, 100]]), mk(['pay'], [[1, 900]])],
      B: [mk(['cart'], [[1, 50]]), mk(['web'], [[1, 1]])],
    });
    expect(r.groups.map(g => g.label)).toEqual(['service=cart']);
    expect(r.unmatched).toBe(2);
  });

  it('hiçbir grup eşleşmiyorsa boş ve nedeni noMatch', () => {
    const r = formulaGroups('A / B', split, {
      A: [mk(['a'], [[1, 1]])], B: [mk(['b'], [[1, 1]])],
    });
    expect(r).toEqual({ groups: [], unmatched: 2, reason: 'noMatch' });
  });

  it('bölme alanlarının sırası farklı olsa da aynı grup eşleşir', () => {
    const r = formulaGroups('A - B', [q('A', ['service.name', 'cluster']), q('B', ['cluster', 'service.name'])], {
      A: [mk(['cart', 'east'], [[1, 5]])], B: [mk(['east', 'cart'], [[1, 2]])],
    });
    expect(r.groups).toEqual([{ label: 'service=cart, cluster=east', points: [{ time: 1, value: 3 }] }]);
  });

  it('farklı alana bölünmüş iki sorgu hesaplanmaz', () => {
    const r = formulaGroups('A / B', [q('A', ['service.name']), q('B', ['cluster'])], {
      A: [mk(['x'], [[1, 5]])], B: [mk(['x'], [[1, 2]])],
    });
    expect(r).toEqual({ groups: [], unmatched: 0, reason: 'splitMismatch' });
  });

  it('bölünmemiş sorgu tek değerdir, her gruba uygulanır (grubun payı)', () => {
    const r = formulaGroups('A / B * 100', [q('A', ['service.name']), q('B')], {
      A: [mk(['cart'], [[1, 25]]), mk(['pay'], [[1, 75]])], B: [mk([], [[1, 100]])],
    });
    expect(r.groups.map(g => g.points[0].value)).toEqual([25, 75]);
  });

  it('band: yüzdelik çizgisi kendi karşılığıyla eşleşir', () => {
    const r = formulaGroups('A / B', [q('A', [], { agg: 'band' }), q('B', [], { agg: 'band' })], {
      A: [mk(['p50'], [[1, 10]]), mk(['p99'], [[1, 90]])],
      B: [mk(['p50'], [[1, 5]]), mk(['p99'], [[1, 30]])],
    });
    expect(r.groups).toEqual([
      { label: 'p50', points: [{ time: 1, value: 2 }] },
      { label: 'p99', points: [{ time: 1, value: 3 }] },
    ]);
  });
});
