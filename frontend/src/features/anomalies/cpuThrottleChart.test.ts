import { describe, it, expect } from 'vitest';
import type { ProblemEvent } from '@/lib/types';
import { throttleCurrent, throttleMember, throttleSeriesArgs, throttleThreshold } from './cpuThrottleChart';

const ev = (o: Partial<ProblemEvent>): ProblemEvent => ({
  detector: 'pod_cpu_throttle', eventId: 'e', startedAt: 1, lastSeen: 1, observed: 0, baseline: 0, direction: 'up', live: false, ...o,
});

describe('cpuThrottleChart', () => {
  it('throttleMember: live first, else newest; needs eventId and the detector', () => {
    expect(throttleMember([ev({ eventId: 'a', lastSeen: 5 }), ev({ eventId: 'b', lastSeen: 9 })])?.eventId).toBe('b');
    expect(throttleMember([ev({ eventId: 'a', lastSeen: 5, live: true }), ev({ eventId: 'b', lastSeen: 9 })])?.eventId).toBe('a');
    expect(throttleMember([ev({ eventId: undefined }), ev({ detector: 'pod_oom' })])).toBeNull();
    expect(throttleMember(undefined)).toBeNull();
  });
  it('throttleSeriesArgs: open → no to', () => {
    expect(throttleSeriesArgs({ startedAt: 10, status: 'open' }, 'x')).toEqual({ detector: 'pod_cpu_throttle', id: 'x', from: 10, to: undefined });
    expect(throttleSeriesArgs({ startedAt: 10, resolvedAt: 20, status: 'resolved' }, 'x').to).toBe(20);
  });
  it('throttleCurrent: max of last points; null when empty', () => {
    expect(throttleCurrent([{ groupKey: ['a'], points: [{ time: 1, value: 90 }, { time: 2, value: 40 }] }, { groupKey: ['b'], points: [{ time: 2, value: 61 }] }])).toBe(61);
    expect(throttleCurrent([])).toBeNull();
  });
  it('throttleThreshold: server value, else 50', () => {
    expect(throttleThreshold(undefined)[0].value).toBe(50);
    expect(throttleThreshold(60)[0]).toMatchObject({ value: 60, side: 'above' });
    expect(throttleThreshold(60)[0].label).toBeUndefined();
  });
});
