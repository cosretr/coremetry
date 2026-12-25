import { timeRangeToNs } from '@/lib/utils';
import type { EndpointRow, SpanMetricSeries, TimeRange } from '@/lib/types';

// series.ts — the /endpoint page's RED chart data (v0.9.839; extracted
// from the retired sparkline modal in Endpoints.tsx, v0.5.387).
//
// NO FETCH AT ALL, and specifically NOT /api/spans/metric-batch: an
// endpoint's identity on this surface is http.route, and metric-batch
// keys on span NAME. The series are the table row's OWN sparkline
// arrays, which the MV produced beside the RED numbers on the same row
// — so the charts and the score strip can never disagree.

/** Eksik son dilimler atılır (sunucunun settledToSec'i). Izgara yoksa ya da tam
 *  dilim hiç yoksa (kısa pencere, kaba dilim) dizi aynen döner. */
export function settledSlots<T>(row: EndpointRow, xs: T[]): T[] {
  const { sparkFromSec: from, sparkStepSec: step, settledToSec: end } = row;
  if (from === undefined || !step || !end) return xs;
  const full = xs.filter((_, i) => from + step * (i + 1) <= end + 1e-3);
  return full.length ? full : xs;
}

/**
 * bucketsToSeries converts the row's three 30-bucket sparkline arrays
 * into SpanMetricSeries shape so the chart can plot them on a time
 * axis. The backend doesn't ship per-bucket timestamps (the payload
 * size is bounded that way) so we reconstruct them client-side from the
 * selected range — bucket i sits at the midpoint of its slice of the
 * window, matching the backend's `intDiv(time - from, bucketNs)`.
 *
 * Calls are divided by the bucket width to become real rps, and errors
 * are divided by calls to become an error %, because a bare per-bucket
 * counter ("12500") answers no question on its own. The tile's headline
 * stats keep reading the raw counters — only the axis and tooltip turn
 * into rates (the Datadog dialect).
 */
export function bucketsToSeries(row: EndpointRow, range: TimeRange): {
  calls: SpanMetricSeries[]; errors: SpanMetricSeries[]; p99: SpanMetricSeries[];
  avg: SpanMetricSeries[]; p50: SpanMetricSeries[]; p95: SpanMetricSeries[];
} {
  const { from, to } = timeRangeToNs(range);
  const calls = row.sparkline ?? [];
  const errs = row.errorsSparkline ?? [];
  const p99s = row.p99Sparkline ?? [];
  const n = Math.max(calls.length, errs.length, p99s.length);
  if (n === 0 || to <= from) {
    return { calls: [], errors: [], p99: [], avg: [], p50: [], p95: [] };
  }
  // v0.10.2706 (operatör: "bitiminde çizgi direkt aşağıya iniyor") — ızgara
  // sunucudan: son dilim pencereden kısa ya da verisi henüz yazılmamış olabilir;
  // tam dilim gibi çizilmez. Izgara yoksa (eski yanıt) pencere eşit bölünür.
  const step = row.sparkStepSec ?? 0;
  const gridded = step > 0 && row.sparkFromSec !== undefined;
  const bucketNs = gridded ? step * 1e9 : (to - from) / n;
  const startNs = gridded ? row.sparkFromSec! * 1e9 : from;
  const whole = <T,>(xs: T[]) => settledSlots(row, xs);
  const bucketSec = bucketNs / 1e9;
  const timeAtBucket = (i: number) => startNs + bucketNs * i + bucketNs / 2;
  const rpsPoints = calls.map((v, i) => ({
    time: timeAtBucket(i),
    value: bucketSec > 0 ? v / bucketSec : v,
  }));
  const errPctPoints = errs.map((v, i) => ({
    time: timeAtBucket(i),
    value: (calls[i] ?? 0) > 0 ? (v / calls[i]) * 100 : 0,
  }));
  // Çağrısız dilimin süresi yoktur: 0 ms değil, değersiz (NaN).
  const lat = (v: number, i: number) => ({ time: timeAtBucket(i), value: calls.length && !(calls[i] > 0) ? NaN : v });
  const p99Points = p99s.map(lat);
  // v0.10.1199 — gecikme seçicisi: aynı kovalardan ortalama / p95 (eski sunucu boş).
  const qSeries = (vals: number[] | undefined, key: string): SpanMetricSeries[] =>
    vals && vals.length ? [{ groupKey: [key], points: whole(vals.map(lat)) }] : [];
  return {
    calls: calls.length ? [{ groupKey: ['calls'], points: whole(rpsPoints) }] : [],
    errors: errs.length ? [{ groupKey: ['errors'], points: whole(errPctPoints) }] : [],
    p99: p99s.length ? [{ groupKey: ['p99 ms'], points: whole(p99Points) }] : [],
    avg: qSeries(row.avgSparkline, 'avg ms'),
    p50: qSeries(row.p50Sparkline, 'p50 ms'),
    p95: qSeries(row.p95Sparkline, 'p95 ms'),
  };
}
