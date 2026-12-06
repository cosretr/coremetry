import { describe, expect, it } from 'vitest';
import { blankQuery, spanNeedsField } from './model';
import { AGG_OPTIONS } from './presets';
import { AGGS_BY_METRIC, applySpanMetric, spanMetricOf, SPAN_METRICS } from './spanMetric';

describe('spanMetric (v0.10.2609)', () => {
  it('bugünkü her toplama bir metriğin altında (işlev kaybı yok)', () => {
    const all = new Set(SPAN_METRICS.flatMap(m => AGGS_BY_METRIC[m]));
    for (const o of AGG_OPTIONS) expect(all.has(o.v)).toBe(true);
  });
  it('metrik okuma', () => {
    const q = blankQuery('A');
    expect(spanMetricOf({ ...q, agg: 'rate', metric: '' })).toBe('requests');
    expect(spanMetricOf({ ...q, agg: 'error_rate', metric: '' })).toBe('failures');
    expect(spanMetricOf({ ...q, agg: 'p99', metric: 'duration_ms' })).toBe('latency');
    expect(spanMetricOf({ ...q, agg: 'avg', metric: 'http.status_code' })).toBe('custom');
  });
  it('metrik seçimi toplamayı ve alanı tutarlı kurar', () => {
    const q = { ...blankQuery('A'), agg: 'p99', metric: 'duration_ms' };
    expect(applySpanMetric(q, 'requests')).toMatchObject({ agg: 'rate', metric: '' });
    expect(applySpanMetric(q, 'latency')).toMatchObject({ agg: 'p99', metric: 'duration_ms' });
    const c = applySpanMetric(q, 'custom');
    expect(c.agg).toBe('p99');
    expect(c.metric).toBe('http.status_code');
    expect(spanMetricOf(c)).toBe('custom'); // seçim geri dönmez
    expect(spanNeedsField(applySpanMetric(q, 'failures').agg)).toBe(false);
  });
});
