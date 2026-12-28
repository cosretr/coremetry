// lib/metricsExplorer/spikeCause — ani artış hangi etiketin hangi değerinde.
// SAF. Toplanan sayılarda (hız, adet) artıştaki pay söylenir. Yüzdelik ve
// ortalama paylaştırılamaz: orada yalnız değer başına önce ve sonra söylenir.
import type { SpanMetricSeries } from '@/lib/types';
import { labelsOf, rateWindowSec } from './compile';
import type { Jump } from './jump';
import type { MxQuery } from './model';

/** Bakılan etiket sayısı: her biri bir sorgu. */
export const CAUSE_LABELS = 6;
const POINTS_BEFORE = 10;
const POINTS_DURING = 30;

export interface CauseWindow {
  /** unix sn, uçlar dahil. */
  beforeFrom: number; beforeTo: number;
  duringFrom: number; duringTo: number;
  stepSec: number;
}

/**
 * causeWindow — karşılaştırılan iki aralık. Hız ve yüzdelik geriye baktığı
 * için artış `gap` noktaya yayılır; bu geçiş iki aralığın da dışında kalır.
 * Uzun süren artışın yalnız ilk 30 noktası okunur.
 */
export function causeWindow(q: MxQuery, startSec: number, endSec: number, stepSec: number): CauseWindow {
  const gap = q.fn === 'raw' || q.fn === 'increase' ? 1 : Math.ceil(rateWindowSec(stepSec) / stepSec);
  const duringFrom = Math.min(endSec, startSec + Math.floor(gap / 2) * stepSec);
  return {
    beforeFrom: startSec - (gap + POINTS_BEFORE) * stepSec, beforeTo: startSec - gap * stepSec,
    duringFrom, duringTo: Math.min(endSec, duringFrom + (POINTS_DURING - 1) * stepSec), stepSec,
  };
}

export interface ValueLevels { value: string; before: number | null; during: number | null }

const mean = (v: number[]) => (v.length ? v.reduce((a, b) => a + b, 0) / v.length : null);

export function levelsOf(s: SpanMetricSeries, w: CauseWindow): Omit<ValueLevels, 'value'> {
  const within = (from: number, to: number) => mean(s.points
    .filter(p => Number.isFinite(p.value) && p.time / 1e9 >= from - 0.5 && p.time / 1e9 <= to + 0.5).map(p => p.value));
  return { before: within(w.beforeFrom, w.beforeTo), during: within(w.duringFrom, w.duringTo) };
}

export function valueLevels(series: SpanMetricSeries[], label: string, w: CauseWindow): ValueLevels[] {
  return series.map(s => ({ value: labelsOf(s.groupKey)[label] ?? '', ...levelsOf(s, w) }));
}

/** Değerlerin toplamı grafiği veriyor mu. */
export function isAdditive(q: MxQuery): boolean {
  return (q.fn === 'rate' || q.fn === 'irate' || q.fn === 'increase' || q.fn === 'raw') && (q.agg === 'sum' || q.agg === 'count');
}

export interface Cause {
  label: string;
  value: string;
  before: number;
  during: number;
  /** Artıştaki payı (0-1); paylaştırılamayan sorguda yok. */
  share?: number;
  /** Bakılan öteki değerler ve kaçının belirgin artmadığı. */
  others: number;
  steady: number;
  score: number;
}

const median = (v: number[]) => { const s = [...v].sort((a, b) => a - b); return s[s.length >> 1]; };
const RISE = 1.25;

/**
 * causeIn — bu etikette artışı taşıyan tek değer; yoksa null. Pay tek başına
 * yetmez: trafiğin %90'ını zaten taşıyan değer artışın da %90'ını taşır ve
 * bir şey anlatmaz, bu yüzden önceki payının belirgin üstünde olmalı.
 */
export function causeIn(label: string, values: ValueLevels[], additive: boolean, total: Pick<Jump, 'before' | 'after'>): Cause | null {
  if (values.length < 2) return null;
  const rose = (v: ValueLevels) => (v.during ?? 0) > (v.before ?? 0) * RISE;
  const finish = (top: ValueLevels, score: number, share?: number): Cause => {
    const rest = values.filter(v => v !== top);
    return { label, value: top.value, before: top.before ?? 0, during: top.during ?? 0, share, others: rest.length, steady: rest.filter(v => !rose(v)).length, score };
  };
  if (additive) {
    const delta = (v: ValueLevels) => (v.during ?? 0) - (v.before ?? 0);
    // Değerlerin toplamı çizgiden büyük çıkabilir (dilimler tam örtüşmez): pay büyüğüne göre.
    const rise = Math.max(total.after - total.before, values.reduce((n, v) => n + Math.max(0, delta(v)), 0));
    const top = values.reduce((a, b) => (delta(b) > delta(a) ? b : a));
    const share = Math.min(1, delta(top) / rise);
    const had = total.before > 0 ? (top.before ?? 0) / total.before : 0;
    return share >= 0.5 && share - had >= 0.2 ? finish(top, share - had, share) : null;
  }
  const known = values.filter(v => v.before !== null && v.before > 0 && v.during !== null);
  if (known.length < 2) return null;
  const ratio = (v: ValueLevels) => v.during! / v.before!;
  const top = known.reduce((a, b) => (ratio(b) > ratio(a) ? b : a));
  const rest = Math.max(1, median(known.filter(v => v !== top).map(ratio)));
  const score = 1 - (rest - 1) / (ratio(top) - 1);
  return ratio(top) >= RISE && score >= 0.6 ? finish(top, score) : null;
}

/** En açıklayıcı önce; yakın puanlarda öndeki etiket (cluster, servis, …) kazanır. */
export function rankCauses(causes: (Cause | null)[]): Cause[] {
  return causes.flatMap((c, i) => (c ? [{ c, rank: c.score - i * 0.02 }] : [])).sort((a, b) => b.rank - a.rank).map(x => x.c);
}
