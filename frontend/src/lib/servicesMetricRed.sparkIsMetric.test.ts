import { describe, expect, it } from 'vitest';
import { sparkIsMetric } from './servicesMetricRed';
import type { ServiceRedSparkRow } from './types';

// v0.10.2605 — mini-grafiğin kaynağı metrikse tık Overview'a gider.
describe('sparkIsMetric', () => {
  const row = (o: Partial<ServiceRedSparkRow>): ServiceRedSparkRow =>
    ({ buckets: [{ t: 1, spans: 10, errs: 0, avgMs: 5, p99Ms: 9 }], hasErrors: true, hasLatency: true, ...o } as ServiceRedSparkRow);
  it('metrik satırı ve sütunu', () => {
    expect(sparkIsMetric(row({}), 'avg')).toBe(true);
    expect(sparkIsMetric(row({ hasLatency: false }), 'p99')).toBe(false);
    expect(sparkIsMetric(row({ hasErrors: false }), 'error_rate')).toBe(false);
    expect(sparkIsMetric(row({ hasLatency: false }), 'rate')).toBe(true);
    expect(sparkIsMetric(row({ buckets: [] }), 'rate')).toBe(false);
    expect(sparkIsMetric(undefined, 'avg')).toBe(false);
  });
});
