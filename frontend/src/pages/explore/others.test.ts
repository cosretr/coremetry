// S2/Y9 — eşik altı gruplar sessizce düşmez: "Diğer" satırı + açık not.
import { describe, it, expect } from 'vitest';
import { othersOf, othersNotes } from './others';
import { buildPanels } from './PanelStack';
import { buildGroupRows, groupTableCols } from './GroupTable';
import { panelsToCSV } from './exploreCsv';
import { blankQuery, defaultBuilderState, type BuilderState } from './model';
import type { SpanMetricResult, SpanMetricSeries } from '@/lib/types';

const T = 1_751_980_000_000_000_000;
const ser = (k: string, value: number): SpanMetricSeries =>
  ({ groupKey: [k], points: [{ time: T, value }] } as SpanMetricSeries);
const res: SpanMetricResult = {
  series: [ser('cart', 100), ser('pay', 80)], totalSeries: 12, exact: true, rankBy: 'p95',
  others: [{ time: T, value: 40 }], othersGroups: 10, belowMinCalls: 7, minCalls: 20,
};
const state = (over: Partial<BuilderState> = {}): BuilderState => ({
  ...defaultBuilderState(),
  queries: [{ ...blankQuery('A'), agg: 'p95', splitBy: ['service.name'] }], ...over,
});
const panelOf = (r: SpanMetricResult, st = state(), lang: 'tr' | 'en' = 'tr') => buildPanels(st, {
  byLetter: { A: r.series }, from: T, lang,
  totalByLetter: { A: r.totalSeries }, othersByLetter: { A: othersOf(r) },
})[0];

describe('othersOf', () => {
  it('iki aşamalı yanıt değilse ya da Diğer boşsa yok', () => {
    expect(othersOf({ series: [] })).toBeUndefined();
    expect(othersOf({ series: [], exact: true, othersGroups: 0 })).toBeUndefined();
    expect(othersOf(null)).toBeUndefined();
  });
});

describe('"Diğer" satırı', () => {
  it('seri listesinin sonunda, "daha" sayısına ikinci kez girmez', () => {
    const p = panelOf(res);
    expect(p.series.map(s => s.label)).toEqual(['service=cart', 'service=pay', 'Diğer']);
    expect(p.series[2].others).toBe(10);
    expect(p.more).toBe(0);
  });

  it('not: kaç grubun isteği azdı, TR ve EN', () => {
    expect(panelOf(res).notes!.join(' ')).toMatch(/7 grup.*20 kayıt/);
    expect(panelOf(res, state(), 'en').notes!.join(' ')).toMatch(/7 groups.*20 stored spans/);
    expect(panelOf(res, state(), 'en').series[2].label).toBe('Other');
  });

  it('hiçbir grup eşiği geçmezse panel boş değil: Diğer + not', () => {
    const p = panelOf({ ...res, series: [], totalSeries: 7, othersGroups: 7 });
    expect(p.series.map(s => s.label)).toEqual(['Diğer']);
    expect(p.emptyReason).toBeUndefined();
    expect(p.notes!.length).toBeGreaterThan(0);
  });

  it('Diğer hesaplanamadıysa değer uydurulmaz, neden yazılır ve gruplar "daha"da sayılır', () => {
    const p = panelOf({ ...res, others: undefined, othersReason: 'percentile_no_rows' });
    expect(p.series).toHaveLength(2);
    expect(p.more).toBe(10);
    expect(p.notes!.join(' ')).toContain('hesaplanamadı');
  });

  it('tek grupta not yok (kırpma yok)', () => {
    expect(othersNotes(undefined, 'tr')).toEqual([]);
    expect(panelOf({ series: [ser('cart', 1)] }).notes).toBeUndefined();
  });

  it('tabloda hangi sütuna göre sıralanırsa sıralansın sonda (değer null)', () => {
    const rows = buildGroupRows([panelOf(res)]);
    const other = rows.find(r => r.others)!;
    for (const c of groupTableCols(true)) if (c.sortValue) expect(c.sortValue(other), c.id).toBeNull();
    expect(groupTableCols(true).find(c => c.id === 'max')!.sortValue!(rows[0])).toBe(100);
  });

  it('CSV: Diğer satırı ve kaç grup olduğu yazar', () => {
    const csv = panelsToCSV([panelOf(res)]);
    expect(csv).toContain('A,Diğer,ms,');
    expect(csv).toMatch(/# query A: .*10 groups.*7.*20 stored spans/);
    expect(csv).not.toContain('capped');
  });
});

describe('formül paneli', () => {
  const st = state({
    queries: ['A', 'B'].map(l => ({ ...blankQuery(l), agg: 'p95', splitBy: ['service.name'] })),
    formula: 'A / B',
  });
  it('eşleşen grup başına bir çizgi; eşleşmeyen ve Diğer not edilir', () => {
    const p = buildPanels(st, {
      byLetter: { A: res.series, B: [ser('cart', 50)] }, from: T, othersByLetter: { A: othersOf(res) },
    }).find(x => x.isFormula)!;
    expect(p.series.map(s => [s.label, s.points[0].value])).toEqual([['service=cart', 2]]);
    expect(p.notes!.join(' ')).toMatch(/1 grup/);
    expect(p.notes!.join(' ')).toContain('Diğer');
  });
  it('hiç eşleşme yoksa boş ve nedeni yazılı', () => {
    const p = buildPanels(st, { byLetter: { A: [ser('x', 1)], B: [ser('y', 1)] }, from: T }).find(x => x.isFormula)!;
    expect(p.series).toEqual([]);
    expect(p.emptyReason).toContain('ortak grubu yok');
  });
});
