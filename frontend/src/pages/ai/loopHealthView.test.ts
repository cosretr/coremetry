import { describe, it, expect } from 'vitest';
import type { LoopHealthReport } from '@/lib/types';
import { argBadShare, argBadTopTools, capTurns, catCount, catTotal, dailySeries, flagRows, linkFixShare, mismatchShare, negClaimShare, scopeDailySeries, scopeShare } from './loopHealthView';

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
  scope: { turns: 5, eval: 20, out: 3, daily: [{ day: '2026-12-01', eval: 10, out: 1 }, { day: '2026-12-02', eval: 0, out: 0 }, { day: '2026-12-03', eval: 10, out: 2 }] },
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
  it('düzeltilen link payı: (değişen + sökülen) / denetlenen', () => {
    const v = { ...rep.verify!, links: { turns: 3, checked: 20, replaced: 1, dropped: 2, bare: 4 } };
    expect(linkFixShare(v)).toBe(0.15);
    expect(linkFixShare(rep.verify)).toBeNull();
    expect(linkFixShare(null)).toBeNull();
  });
  it('dayanaksız "yok" iddiası payı: işaretlenen / iddia taşıyan tur (v0.10.2535)', () => {
    const v = { ...rep.verify!, negClaim: { turns: 8, flagged: 2 } };
    expect(negClaimShare(v)).toBe(0.25);
    expect(negClaimShare({ ...rep.verify!, negClaim: { turns: 0, flagged: 0 } })).toBeNull();
    expect(negClaimShare(rep.verify)).toBeNull();
    expect(negClaimShare(null)).toBeNull();
  });
  it('kapsam reddi payı + günlük çizgi (v0.10.2533)', () => {
    expect(scopeShare(rep.scope)).toBe(0.15);
    expect(scopeShare(null)).toBeNull();
    expect(scopeShare({ turns: 0, eval: 0, out: 0, daily: [] })).toBeNull();
    const s = scopeDailySeries(rep.scope, 'R');
    expect(s).toHaveLength(1);
    expect(s[0].points).toEqual([{ time: Date.UTC(2026, 11, 1) * 1e6, value: 10 }, { time: Date.UTC(2026, 11, 3) * 1e6, value: 20 }]);
  });
  it('bayrak satırları kategori=anahtar', () => {
    expect(flagRows(rep)).toEqual([{ key: 'skill_mode=server', count: 4 }, { key: 'loop_first=1', count: 5 }]);
  });
  it('v0.10.2553 — geçersiz argüman payı ve ilk 5 araç', () => {
    expect(argBadShare(rep)).toBeNull();
    const r = { ...rep, sums: { arg_checked: 40, arg_bad: 6 }, cats: { ...rep.cats, arg_bad_tools: ['a', 'b', 'c', 'd', 'e', 'f'].map((key, i) => ({ key, count: 6 - i })) } };
    expect(argBadShare(r)).toBe(0.15);
    expect(argBadTopTools(r).map(c => c.key)).toEqual(['a', 'b', 'c', 'd', 'e']);
    expect(argBadTopTools(null)).toEqual([]);
  });
});
