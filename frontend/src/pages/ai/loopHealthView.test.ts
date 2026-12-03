import { describe, it, expect } from 'vitest';
import type { LoopHealthReport } from '@/lib/types';
import { capTurns, catCount, catTotal, dailySeries, flagRows, mismatchShare } from './loopHealthView';

// v0.10.2532 — döngü sağlığı paneli: uç cevabından karo / çizgi / bayrak satırları.
const rep: LoopHealthReport = {
  days: 7, truncated: false, turns: 6, clipped: 1, lengthTurns: 1, noCallTurns: 2,
  rounds: [{ key: '1', count: 3 }, { key: '8', count: 3 }], calls: [{ key: '0', count: 2 }],
  cats: {
    stop: [{ key: 'stop', count: 2 }, { key: 'round_cap', count: 2 }, { key: 'call_cap', count: 1 }, { key: 'empty', count: 1 }],
    misses: [{ key: 'tool_a', count: 2 }, { key: 'tool_b', count: 1 }],
    skill_mode: [{ key: 'server', count: 4 }], loop_first: [{ key: '1', count: 5 }],
  },
  sums: { free: 2 }, sizes: { tools: { turns: 6, avg: 12, max: 20 } },
  daily: [{ day: '2026-12-01', turns: 4, cap: 2, truncated: 0, empty: 1 }, { day: '2026-12-02', turns: 2, cap: 1, truncated: 0, empty: 0 }],
  verify: { turns: 10, ran: 6, read: 6, mismatchTurns: 1, truncated: 0, checked: 40, verified: 30, derived: 8, mismatch: 2, kinds: [], tiers: [], enforce: [] },
  generatedAt: 0,
};

describe('loopHealthView', () => {
  it('karolar', () => {
    expect(capTurns(rep)).toBe(3);
    expect(catCount(rep, 'stop', 'empty')).toBe(1);
    expect(catCount(rep, 'stop', 'truncated')).toBe(0);
    expect(catTotal(rep, 'misses')).toBe(3);
    expect(mismatchShare(rep.verify)).toBe(0.05);
    expect(mismatchShare(null)).toBeNull();
    expect(mismatchShare({ ...rep.verify!, checked: 0 })).toBeNull();
  });
  it('günlük çizgi: dört seri, UTC gün başı ns', () => {
    const s = dailySeries(rep, { turns: 'T', cap: 'C', truncated: 'K', empty: 'B' });
    expect(s.map(x => x.groupKey[0])).toEqual(['T', 'C', 'K', 'B']);
    expect(s[0].points[0]).toEqual({ time: Date.UTC(2026, 11, 1) * 1e6, value: 4 });
    expect(s[1].points.map(p => p.value)).toEqual([2, 1]);
  });
  it('bayrak satırları kategori=anahtar', () => {
    expect(flagRows(rep)).toEqual([{ key: 'skill_mode=server', count: 4 }, { key: 'loop_first=1', count: 5 }]);
  });
});
