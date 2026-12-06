// spanMetric — v0.10.2609 (operatör 2026-12-07, Dynatrace "multidimensional
// analysis" gibi okunur sorgu; docs/frontend/mockups/explore-configure-view.html).
// Span sorgusunun tek toplama listesi (AGG_OPTIONS) iki seçime ayrılır:
// METRIC (ne ölçülüyor) + AGGREGATION (nasıl). Model değişmez: q.agg ve
// q.metric (alan) aynen; bu dosya yalnız görünüm eşlemesidir. Hiçbir toplama
// kaybolmaz — süre dışı alan "custom" metrikte bugünkü alan kutusuyla kalır.
import { spanNeedsField, type BuilderQuery } from './model';

export type SpanMetric = 'requests' | 'failures' | 'latency' | 'apdex' | 'custom';
export const SPAN_METRICS: SpanMetric[] = ['requests', 'failures', 'latency', 'apdex', 'custom'];

const FIELD_AGGS = ['avg', 'p50', 'p90', 'p95', 'p99', 'p999', 'band', 'min', 'max', 'sum'];
export const AGGS_BY_METRIC: Record<SpanMetric, string[]> = {
  requests: ['rate', 'per_min', 'count'],
  failures: ['error_rate', 'errors'],
  latency: FIELD_AGGS,
  apdex: ['apdex'],
  custom: FIELD_AGGS,
};
const DEFAULT_AGG: Record<SpanMetric, string> = { requests: 'rate', failures: 'error_rate', latency: 'p95', apdex: 'apdex', custom: 'avg' };
export const LATENCY_FIELD = 'duration_ms';
export const CUSTOM_DEFAULT_FIELD = 'http.status_code';

/** SAF: sorgunun metriği. Süre alanı (ya da boş) → latency; başka alan → custom. */
export function spanMetricOf(q: Pick<BuilderQuery, 'agg' | 'metric'>): SpanMetric {
  if (AGGS_BY_METRIC.requests.includes(q.agg)) return 'requests';
  if (AGGS_BY_METRIC.failures.includes(q.agg)) return 'failures';
  if (q.agg === 'apdex') return 'apdex';
  if (spanNeedsField(q.agg)) return !q.metric || q.metric === LATENCY_FIELD ? 'latency' : 'custom';
  return 'requests';
}

/** SAF: metrik seçilince sorgu — toplama o metriğin listesindeyse korunur. */
export function applySpanMetric(q: BuilderQuery, m: SpanMetric): BuilderQuery {
  const agg = AGGS_BY_METRIC[m].includes(q.agg) ? q.agg : DEFAULT_AGG[m];
  if (m === 'latency') return { ...q, agg, metric: LATENCY_FIELD };
  // custom süre dışı bir alan taşımalı; yoksa sonraki okumada yine latency olur.
  if (m === 'custom') return { ...q, agg, metric: q.metric && q.metric !== LATENCY_FIELD ? q.metric : CUSTOM_DEFAULT_FIELD };
  return { ...q, agg, metric: '' };
}
