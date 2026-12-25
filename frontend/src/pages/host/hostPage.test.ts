import { describe, it, expect } from 'vitest';
import type { HostTrendPoint } from '@/lib/types';
import {
  isHostEntityId, hostNameFromId, hostTrendSeries, seriesList, hostState, lastMetricBucket, hostLastSeenMs,
  hostServiceItems, hostHasData, staleProcess,
} from './hostPage';

const pt = (bucket: number, o: Partial<HostTrendPoint> = {}): HostTrendPoint => ({ bucket, cpuPct: null, memBytes: null, ...o });

describe('host id', () => {
  it.each([
    ['host:win-host-01', true, 'win-host-01'],
    ['host:', false, ''],
    ['pod:c/ns/p', false, ''],
    ['', false, ''],
  ])('%s', (id, ok, name) => {
    expect(isHostEntityId(id)).toBe(ok);
    expect(hostNameFromId(id)).toBe(name);
  });
});

describe('hostTrendSeries — gaps stay gaps', () => {
  it('null minute is omitted (never 0), bucket s → ns', () => {
    const s = hostTrendSeries([pt(60, { cpuPct: 10 }), pt(120), pt(180, { cpuPct: 30 })], 'cpuPct', 'host');
    expect(s).toEqual({ groupKey: ['host'], points: [{ time: 60e9, value: 10 }, { time: 180e9, value: 30 }] });
  });
  it('no sample → null; seriesList drops it', () => {
    expect(hostTrendSeries([pt(60)], 'procCpuPct', 'p')).toBeNull();
    expect(seriesList(null, hostTrendSeries([pt(60, { memBytes: 5 })], 'memBytes', 'm'))).toHaveLength(1);
  });
});

describe('hostState', () => {
  const to = 1_000_000 * 1e9;
  it.each([
    ['fresh metric → up', [pt(1_000_000 - 60, { cpuPct: 1 })], undefined, 'up'],
    // Operatör 2026-12-25: son verisi 2 dakikalık pod "stale" yazıyordu.
    ['3 min old metric → up', [pt(1_000_000 - 240, { cpuPct: 1 })], undefined, 'up'],
    ['old metric → stale (entity live ignored)', [pt(1_000_000 - 600, { cpuPct: 1 })], 'live', 'stale'],
    ['span-only, entity live → up', [], 'live', 'up'],
    ['span-only, entity stale → stale', [], 'stale', 'stale'],
    ['span-only, entity gone → gone', [], 'gone', 'gone'],
    ['nothing → unknown', [pt(1)], undefined, 'unknown'],
  ] as const)('%s', (_n, trend, live, want) => {
    expect(hostState(trend as readonly HostTrendPoint[], to, live)).toBe(want);
  });
});

describe('last seen', () => {
  it('last metric bucket and max with entity lastSeen', () => {
    const tr = [pt(60, { memBytes: 1 }), pt(120), pt(30, { cpuPct: 1 })];
    expect(lastMetricBucket(tr)).toBe(60);
    expect(hostLastSeenMs(tr)).toBe(120_000);
    expect(hostLastSeenMs(tr, '1970-01-01T00:05:00Z')).toBe(300_000);
    expect(hostLastSeenMs([], '1970-01-01T00:05:00Z')).toBe(300_000);
    expect(hostLastSeenMs([], undefined)).toBeNull();
  });
});

describe('hostServiceItems — entity relation ∪ process metrics', () => {
  it('union, 0 → null, name order', () => {
    const got = hostServiceItems(['svc-b', 'svc-a'], [
      { service: 'svc-a', cpuPct: 4, memBytes: 100, lastSeen: 5e6 },
      { service: 'svc-c', cpuPct: 0, memBytes: 50, lastSeen: 0 },
    ]);
    expect(got).toEqual([
      { service: 'svc-a', cpuPct: 4, memBytes: 100, lastSeenMs: 5 },
      { service: 'svc-b', cpuPct: null, memBytes: null, lastSeenMs: null },
      { service: 'svc-c', cpuPct: null, memBytes: 50, lastSeenMs: null },
    ]);
    expect(hostServiceItems(undefined, undefined)).toEqual([]);
  });
});

describe('hostHasData', () => {
  it.each([
    [null, false], [undefined, false],
    [{ host: 'h', services: [], trend: [] }, false],
    [{ host: 'h', services: [], trend: [pt(1)] }, true],
    [{ host: 'h', services: [], trend: [], now: { cpuPct: 1 } }, true],
  ])('%#', (d, want) => { expect(hostHasData(d as never)).toBe(want); });
});

describe('staleProcess — eski değer güncel gösterilmez', () => {
  const to = 1_790_000_000_000;
  it.each([
    ['taze', { cpuPct: 1, memBytes: 1, lastSeenMs: to - 60_000 }, false],
    ['16 dk önce', { cpuPct: 1, memBytes: null, lastSeenMs: to - 960_000 }, true],
    ['ölçüm yok', { cpuPct: null, memBytes: null, lastSeenMs: to - 960_000 }, false],
    ['zamanı bilinmiyor', { cpuPct: 1, memBytes: 1, lastSeenMs: null }, false],
  ])('%s', (_n, s, want) => { expect(staleProcess(s, to * 1e6)).toBe(want); });
});
