/**
 * operationTrend — v0.10.2717, Operations tablosunun trend verisi (SAF).
 *
 * Son dilim çoğu zaman eksiktir: pencere dilimi ortadan keser ya da span'ler
 * henüz yazılmamıştır. Tam dilim gibi çizilince her satır sonda aşağı iniyordu.
 * Eksik dilim çizilmez; saatler sunucunun ızgarasından okunur.
 */
import { settledSlots, sparkGridWindow, type SparkGrid } from '@/lib/sparkline';
import type { OperationSummary, SpanMetricSeries } from '@/lib/types';

/** Satırın kendi dizileri, eksik son dilimler olmadan (diğer alanlar aynen). */
export function settleOperation<T extends OperationSummary>(op: T): T {
  const cut = (xs?: number[]) => xs && settledSlots(op, xs);
  return {
    ...op, sparkline: cut(op.sparkline), errorsSparkline: cut(op.errorsSparkline), p99Sparkline: cut(op.p99Sparkline),
  };
}

export interface AggTrend {
  calls: number[]; errs: number[]; p99: (number | null)[];
  grid: SparkGrid | undefined;
}

/**
 * "All" satırı: dilim dilim toplam çağrı ve hata, en yüksek p99. Satırlar
 * settleOperation'dan geçmiş olmalı. Bölünmüş GET satırları ayrı bir istekten,
 * birkaç saniye arayla gelir ve bir dilim uzun olabilir; ızgaralı satırlarda en
 * kısa dizi esastır, yoksa son dilimin toplamında satırların bir kısmı eksik kalırdı.
 */
export function aggregateTrend(rows: OperationSummary[]): AggTrend {
  const drawn = rows.filter(r => (r.sparkline?.length ?? 0) > 0);
  const lens = drawn.map(r => r.sparkline!.length);
  const gridded = drawn.length > 0 && drawn.every(r => r.sparkStepSec);
  const len = lens.length === 0 ? 0 : lens.reduce((a, b) => (gridded ? Math.min(a, b) : Math.max(a, b)));
  const calls: number[] = new Array(len).fill(0);
  const errs: number[] = new Array(len).fill(0);
  const p99: (number | null)[] = new Array(len).fill(null);
  for (const r of rows) {
    r.sparkline?.forEach((v, i) => { if (i < len) calls[i] += v; });
    r.errorsSparkline?.forEach((v, i) => { if (i < len) errs[i] += v; });
    r.p99Sparkline?.forEach((v, i) => { if (i < len && Number.isFinite(v)) p99[i] = Math.max(p99[i] ?? 0, v); });
  }
  return { calls, errs, p99, grid: gridded ? drawn[0] : undefined };
}

/** Satır altı grafiklerin serileri; nokta dilimin ortasında. Çağrısız dilimin süresi yoktur (NaN). */
export function operationSeries(op: OperationSummary, fromNs: number, toNs: number): {
  calls: SpanMetricSeries[]; errors: SpanMetricSeries[]; p99: SpanMetricSeries[];
} {
  const { sparkline: calls = [], errorsSparkline: errs = [], p99Sparkline: p99s = [] } = settleOperation(op);
  const n = Math.max(calls.length, errs.length, p99s.length);
  if (n === 0 || toNs <= fromNs) return { calls: [], errors: [], p99: [] };
  const win = sparkGridWindow(op, n, { fromMs: fromNs / 1e6, toMs: toNs / 1e6 });
  const stepNs = ((win.toMs - win.fromMs) * 1e6) / n;
  const line = (key: string, xs: number[]): SpanMetricSeries[] => (xs.length
    ? [{ groupKey: [key], points: xs.map((value, i) => ({ time: win.fromMs * 1e6 + stepNs * (i + 0.5), value })) }] : []);
  return {
    calls: line('calls', calls),
    errors: line('errors', errs),
    p99: line('p99 ms', p99s.map((v, i) => (calls.length && !(calls[i] > 0) ? NaN : v))),
  };
}
