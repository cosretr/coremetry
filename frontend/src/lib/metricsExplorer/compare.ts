// lib/metricsExplorer/compare.ts — grafiğin düne ya da geçen haftaya göre
// kıyası. SAF. Aynı seri (etiketleri aynı) eşleşir; ortalamalar aynı saatlerin.
import type { MxSeriesRow } from './result';

export type MxCompare = 'off' | '24h' | '7d';

export interface CompareResult {
  legend: string;
  now: number;
  then: number;
  /** Yüzde; önceki ortalama 0 ise null. */
  pct: number | null;
}

/** compareRows — oranı en çok değişen seri; eşleşen seri yoksa null. */
export function compareRows(now: MxSeriesRow[], then: MxSeriesRow[]): CompareResult | null {
  const old = new Map(then.map(r => [r.key, r.avg]));
  let best: CompareResult | null = null;
  const size = (c: CompareResult) => (c.pct === null ? Infinity : Math.abs(c.pct));
  for (const r of now) {
    const t = old.get(r.key);
    if (r.avg === null || t === null || t === undefined) continue;
    const c: CompareResult = { legend: r.legend, now: r.avg, then: t, pct: t === 0 ? (r.avg === 0 ? 0 : null) : ((r.avg - t) / Math.abs(t)) * 100 };
    if (!best || size(c) > size(best)) best = c;
  }
  return best;
}
