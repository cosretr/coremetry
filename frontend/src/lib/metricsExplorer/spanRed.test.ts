import { describe, expect, it } from 'vitest';
import type { SpanREDLine } from '@/lib/types';
import { decodeMx } from './model';
import { findSpanMetrics, redPromql, redQueries, redQuerySearch, redTile, redUnit, type SpanMetricsBase } from './spanRed';

const base: SpanMetricsBase = { name: 'traces_span_metrics_duration_seconds', unit: 's' };
const ENTRY = 'span_kind=~"SPAN_KIND_SERVER|SPAN_KIND_CONSUMER"';

describe('findSpanMetrics', () => {
  it('finds the connector histogram by its known names, newest first', () => {
    expect(findSpanMetrics(['spanmetrics_duration_milliseconds', 'traces_span_metrics_duration_seconds'])).toEqual(base);
    expect(findSpanMetrics(['traces_spanmetrics_duration_milliseconds'])).toEqual({ name: 'traces_spanmetrics_duration_milliseconds', unit: 'ms' });
  });
  it('does not take another metric that merely mentions spans', () => {
    expect(findSpanMetrics(['otelcol_receiver_accepted_spans', 'span_batch_duration_seconds'])).toBeNull();
  });
});

describe('redPromql', () => {
  it('counts entry spans only, scoped to the service', () => {
    expect(redPromql(base, 'rate', { service: 'orders-api' }, 60))
      .toBe(`sum(rate(traces_span_metrics_duration_seconds_count{${ENTRY}, service_name="orders-api"}[300s]))`);
  });
  it('p95 keeps the buckets and splits by the label', () => {
    const q = redPromql(base, 'p95', { service: '' }, 60, 'service');
    expect(q).toContain('histogram_quantile(0.95');
    expect(q).toContain('traces_span_metrics_duration_seconds_bucket');
    expect(q).toMatch(/by \((?=[^)]*\ble\b)(?=[^)]*\bservice_name\b)/);
  });
  it('a total without errors reads 0%, a split leaves clean values out', () => {
    const total = redPromql(base, 'error_rate', { service: 'orders-api' }, 60);
    expect(total).toContain('status_code="STATUS_CODE_ERROR"');
    expect(total).toMatch(/ or sum\(rate\([^)]*\)\) \* 0$/);
    expect(redPromql(base, 'error_rate', { service: 'orders-api' }, 60, 'operation')).not.toContain(' or ');
  });
  it('the route split skips spans without a route', () => {
    expect(redPromql(base, 'rate', { service: 'orders-api' }, 60, 'route')).toContain('http_route!=""');
  });
});

it('a tile opens in the Query tab as an editable builder query', () => {
  const search = redQuerySearch(new URLSearchParams('range=1h'), redQueries(base, 'error_rate', { service: 'orders-api', only: { by: 'operation', value: 'GET /orders' } }));
  const sp = new URLSearchParams(search.slice(1));
  expect(sp.get('range')).toBe('1h');
  const qs = decodeMx(sp.get('mx'))!.queries;
  expect(qs.map(q => [q.id, q.kind, q.hidden])).toEqual([['A', 'metric', true], ['B', 'metric', true], ['F1', 'formula', false]]);
  expect(qs[1].filters).toContainEqual({ k: 'span_name', op: '=', v: 'GET /orders' });
});

describe('redTile', () => {
  const line: SpanREDLine = { key: 'orders-api', calls: 110, rate: [100, 0, 10], errorRate: [0, null, 11], };
  it('weights the average error rate by requests', () => {
    const tile = redTile(line, 'error_rate', [1, 2, 3])!;
    expect(tile.avg).toBeCloseTo(1); // düz ortalama 5,5 olurdu
    expect(tile.peak).toBe(11);
    expect(tile.values).toEqual([0, null, 11]);
  });
  it('is undefined when p95 was not measured', () => {
    expect(redTile(line, 'p95', [1, 2, 3])).toBeUndefined();
  });
});

it('units follow the source', () => {
  expect([redUnit('rate', 's'), redUnit('error_rate', 's'), redUnit('p95', 's'), redUnit('p95', 'ms')]).toEqual([undefined, '%', 's', 'ms']);
});
