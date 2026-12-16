import { describe, it, expect } from 'vitest';
import {
  servicesSortScope, servicesSortNote, resortByDisplayed, rowSpark,
} from './servicesMetricRed';
import type { Service, ServiceRedMetricRow, ServiceRedSparkRow, SparklineBucket } from './types';

const svc = (name: string, spanCount: number, errorRate: number, avg: number, p99: number): Service => ({
  name, spanCount, errorCount: Math.round(spanCount * errorRate / 100), errorRate,
  avgDurationMs: avg, p99DurationMs: p99, apdex: 0.9, apdexThresholdMs: 200,
});
const rm = (requests: number, errorRate?: number, avgMs?: number, p99Ms?: number): ServiceRedMetricRow =>
  ({ source: 'http', requests, ratePerSec: requests / 3600, errorRate, avgMs, p99Ms });
const b = (t: number, spans: number, errs = 0, avgMs = 0, p99Ms = 0): SparklineBucket => ({ t, spans, errs, avgMs, p99Ms });

describe('servicesSortScope', () => {
  it('client only when the whole result is on page 0', () => {
    expect(servicesSortScope(0, 30, false, 50)).toBe('client');
    expect(servicesSortScope(0, 50, true, 50)).toBe('client');
    expect(servicesSortScope(0, 51, true, 50)).toBe('server');
    expect(servicesSortScope(1, 30, false, 50)).toBe('server');
    expect(servicesSortScope(0, null, false, 50)).toBe('client');
    expect(servicesSortScope(0, null, true, 50)).toBe('server');
  });
});

describe('resortByDisplayed', () => {
  const rows = [svc('svc-a', 1000, 1, 10, 100), svc('svc-b', 500, 2, 20, 200), svc('svc-c', 100, 3, 30, 300)];
  const metric = { 'svc-c': rm(20000, 0.5, 5, 50) };
  it('reorders by the shown value on a single page, pinned first', () => {
    expect(resortByDisplayed(rows, metric, 'spanCount', 'desc', new Set()).map(r => r.name))
      .toEqual(['svc-c', 'svc-a', 'svc-b']);
    expect(resortByDisplayed(rows, metric, 'p99', 'desc', new Set(['svc-c'])).map(r => r.name))
      .toEqual(['svc-c', 'svc-b', 'svc-a']);
  });
  it('keeps the order on non-metric columns or without metric', () => {
    expect(resortByDisplayed(rows, metric, 'apdex', 'asc', new Set())).toBe(rows);
    expect(resortByDisplayed(rows, {}, 'spanCount', 'desc', new Set())).toBe(rows);
  });
  // v0.10.2633 — operator-reported (Services sort): on a fleet-ranked page
  // the rank value and the cell value come from two reads; two near-equal
  // values (154 / 155) swapped and the column looked unsorted.
  it('orders a fleet-ranked page by the shown value', () => {
    const page = [svc('svc-x', 1, 0, 0, 0), svc('svc-y', 1, 0, 0, 0), svc('svc-z', 90, 0, 0, 0)];
    const shown = { 'svc-x': rm(154), 'svc-y': rm(155) };
    expect(resortByDisplayed(page, shown, 'spanCount', 'desc', new Set()).map(r => r.name))
      .toEqual(['svc-y', 'svc-x', 'svc-z']);
    expect(resortByDisplayed(page, shown, 'spanCount', 'asc', new Set()).map(r => r.name))
      .toEqual(['svc-z', 'svc-x', 'svc-y']);
  });
  // v0.10.2633 — operator-reported (Services sort): without a fleet rank the
  // page comes in sampled-span order while the cells show the unsampled
  // metric, so the sorted column read 7065, 97, 4348. The page is ordered by
  // what it shows; which services are on the page still follows the span rank.
  it('orders a span-ranked page by the shown value, both directions', () => {
    const page = [svc('svc-p', 900, 5, 40, 400), svc('svc-q', 800, 4, 30, 300), svc('svc-r', 700, 3, 20, 200)];
    const shown = { 'svc-p': rm(97, 0.2, 12, 80), 'svc-q': rm(7065, 1.5, 3, 950), 'svc-r': rm(4348, 0.9, 7, 120) };
    expect(resortByDisplayed(page, shown, 'spanCount', 'desc', new Set()).map(r => r.name))
      .toEqual(['svc-q', 'svc-r', 'svc-p']);
    expect(resortByDisplayed(page, shown, 'errorRate', 'asc', new Set()).map(r => r.name))
      .toEqual(['svc-p', 'svc-r', 'svc-q']);
    expect(resortByDisplayed(page, shown, 'avg', 'desc', new Set()).map(r => r.name))
      .toEqual(['svc-p', 'svc-r', 'svc-q']);
    expect(resortByDisplayed(page, shown, 'p99', 'asc', new Set()).map(r => r.name))
      .toEqual(['svc-p', 'svc-r', 'svc-q']);
  });
});

describe('sparklines', () => {
  const span = [b(1, 10, 1, 5, 9)];
  const metric: ServiceRedSparkRow = { source: 'http', buckets: [b(100, 200, 4, 7, 11), b(160, 100, 0, 6, 10)], hasErrors: true, hasLatency: false };
  it('row prefers metric, per-series fallback to spans', () => {
    const r = rowSpark(span, metric);
    expect(r.metric).toBe(true);
    expect(r.count).toEqual([200, 100]);
    expect(r.err).toEqual([2, 0]);
    expect(r.p99).toEqual([9]); // no metric latency → span
    expect(rowSpark(span, undefined)).toMatchObject({ metric: false, count: [10] });
  });
});

describe('servicesSortNote (v0.10.2444)', () => {
  it('filo sırası gelince fleet; geri düşüşte eski kural; metrik dışı sütun null', () => {
    const ranked = { ranked: true, metricRanked: 3 };
    const fallback = { ranked: false, metricRanked: 0, notes: ['pencere 24 saati aşıyor'] };
    expect(servicesSortNote('p99', false, 'server', ranked)).toBe('fleet');
    expect(servicesSortNote('p99', true, 'server', fallback)).toBe('spans');
    expect(servicesSortNote('errorRate', true, 'client', fallback)).toBe('metric');
    expect(servicesSortNote('spanCount', false, 'server', fallback)).toBeNull();
    expect(servicesSortNote('apdex', true, 'server', ranked)).toBeNull();
    expect(servicesSortNote('avg', true, 'server', null)).toBe('spans');
  });
});
