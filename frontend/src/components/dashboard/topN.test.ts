import { describe, it, expect } from 'vitest';
import {
  topNStep, topNWindowSec, clampTopNLimit, topNRowValue, topNMoreLabel,
  topNRowFilters, TOPN_SERVER_CAP, exactTopNNote, topNBarView, belowMinCallsNote,
} from './topN';
import { applyVarsToTopN } from './PanelRenderer';

// v0.9.781 — the Top-N panel's honesty tests.
//
// The panel's whole correctness rests on ONE property: the request must
// collapse the window into a single ClickHouse bucket, because the server
// ranks series by area (Σ|value|) and a multi-bucket ratio aggregation makes
// that sum meaningless — two partial p99s summed is neither the window's p99
// nor a legitimate ranking weight.
//
// The naive "step = window seconds" does NOT give one bucket:
// toStartOfInterval is EPOCH-aligned, so a window that doesn't start on a
// step boundary straddles two bins. Verified against live ClickHouse before
// this code was written — every series came back with npoints=2 at
// step=window, and npoints=1 once the step was raised to an aligning value.

const NS = 1e9;

/** The invariant the panel depends on: both ends floor into the SAME bin. */
function singleBucket(fromNs: number, toNs: number, step: number): boolean {
  return Math.floor(fromNs / NS / step) === Math.floor(toNs / NS / step);
}

describe('topNStep — single-bucket guarantee', () => {
  // The exact window used for the live-ClickHouse probe (2026-08-08 00:22 UTC,
  // a 1h window that straddles a day boundary — the awkward case).
  const probeFrom = 1786144968 * NS;
  const probeTo = 1786148568 * NS;

  it('step=window is NOT enough — the naive choice straddles two buckets', () => {
    // This is the bug the panel would have shipped: 3600s buckets over a
    // window starting at :23 past the hour split into two partial bins.
    expect(singleBucket(probeFrom, probeTo, 3600)).toBe(false);
  });

  it('returns a step that puts the whole window in one bucket', () => {
    const step = topNStep(probeFrom, probeTo);
    expect(singleBucket(probeFrom, probeTo, step)).toBe(true);
  });

  it('holds for every preset window length, at an awkward offset', () => {
    // 5m … 30d, all starting mid-bucket.
    for (const windowSec of [300, 900, 3600, 6 * 3600, 24 * 3600, 7 * 24 * 3600, 30 * 24 * 3600]) {
      const from = 1786144968 * NS;
      const to = from + windowSec * NS;
      const step = topNStep(from, to);
      expect(singleBucket(from, to, step), `window=${windowSec} step=${step}`).toBe(true);
      expect(step).toBeGreaterThanOrEqual(windowSec);
    }
  });

  it('a boundary-aligned window still needs the raise — `to` lands on the NEXT bin', () => {
    // from exactly on an hour boundary, to exactly on the next one: floor(to)
    // is already the following bucket, so a naive step=window splits it.
    const from = 1786118400 * NS;      // multiple of 3600
    const to = from + 3600 * NS;
    expect(singleBucket(from, to, 3600)).toBe(false);
    expect(singleBucket(from, to, topNStep(from, to))).toBe(true);
  });

  it('stays on the 300s grid for ≥5m windows so the MV / rollup fast paths remain reachable', () => {
    // pickNarrowRollupTier + the MV fast-paths require step % baseSec == 0;
    // an off-grid step silently drops every Top-N panel onto raw `spans`.
    for (const windowSec of [300, 900, 3600, 24 * 3600]) {
      const from = 1786144968 * NS;
      const step = topNStep(from, from + windowSec * NS);
      expect(step % 300, `window=${windowSec} step=${step}`).toBe(0);
    }
  });

  it('sub-5m windows keep their exact length as the base (no 300s inflation)', () => {
    const from = 1786144800 * NS;      // multiple of 60
    const step = topNStep(from, from + 60 * NS);
    expect(step % 60).toBe(0);
    expect(singleBucket(from, from + 60 * NS, step)).toBe(true);
  });

  it('terminates on a degenerate (zero-length) window', () => {
    const from = 1786144968 * NS;
    expect(topNStep(from, from)).toBeGreaterThan(0);
  });
});

describe('topNWindowSec', () => {
  it('converts the ns window to seconds', () => {
    expect(topNWindowSec(0, 3600 * NS)).toBe(3600);
  });
  it('never returns 0 (it is a divisor)', () => {
    expect(topNWindowSec(5, 5)).toBe(1);
  });
});

describe('clampTopNLimit', () => {
  it('never exceeds the server-side 50-series trim', () => {
    // Asking for 100 would render a "top 100" that is really a top 50 with a
    // silently missing tail.
    expect(clampTopNLimit(100)).toBe(TOPN_SERVER_CAP);
    expect(clampTopNLimit(51)).toBe(TOPN_SERVER_CAP);
  });
  it('passes sane values through', () => {
    expect(clampTopNLimit(5)).toBe(5);
    expect(clampTopNLimit(20)).toBe(20);
  });
  it('defaults an absent / nonsense limit to 10', () => {
    expect(clampTopNLimit(undefined)).toBe(10);
    expect(clampTopNLimit(0)).toBe(10);
    expect(clampTopNLimit(-3)).toBe(10);
    expect(clampTopNLimit(NaN)).toBe(10);
  });
  it('floors a fractional limit', () => {
    expect(clampTopNLimit(10.7)).toBe(10);
  });
});

describe('topNRowValue', () => {
  const pt = (value: number) => ({ time: 0, value });

  it('single bucket = the exact window aggregate, passed through', () => {
    expect(topNRowValue([pt(2104.2)], 'p99', 57600, 3600)).toBeCloseTo(2104.2);
    expect(topNRowValue([pt(2259)], 'count', 57600, 3600)).toBe(2259);
    expect(topNRowValue([pt(12.025)], 'error_rate', 57600, 3600)).toBeCloseTo(12.025);
  });

  it('rate is renormalised from per-step to per-window', () => {
    // The backend computes rate as count/step (rollup_fastpath rateDiv). With
    // a step raised to 48× the window, the raw number reads 48× too small —
    // live probe: api-gateway showed 0.01307 rps for 2259 calls in an hour,
    // whose true rate is 0.6275.
    const v = topNRowValue([pt(0.013072)], 'rate', 172800, 3600);
    expect(v).toBeCloseTo(0.6275, 3);
  });

  it('empty series has no value', () => {
    expect(topNRowValue([], 'count', 3600, 3600)).toBeNull();
  });

  it('defensive: additive aggs still reduce EXACTLY across buckets', () => {
    // Cannot happen while topNStep feeds the request, but each bucket only
    // holds in-window spans, so summing counts stays exact.
    expect(topNRowValue([pt(1099), pt(1114)], 'count', 3600, 3600)).toBe(2213);
    expect(topNRowValue([pt(2), pt(3)], 'errors', 3600, 3600)).toBe(5);
    expect(topNRowValue([pt(1.5), pt(2.5)], 'sum', 3600, 3600)).toBe(4);
  });

  it('defensive: ratio aggs return null rather than a confident wrong number', () => {
    // Summing or averaging two partial p99s is the silent lie this panel
    // exists to avoid — "—" is the honest render.
    expect(topNRowValue([pt(16914.8), pt(8172.8)], 'p99', 3600, 3600)).toBeNull();
    expect(topNRowValue([pt(5), pt(9)], 'error_rate', 3600, 3600)).toBeNull();
    expect(topNRowValue([pt(5), pt(9)], 'avg', 3600, 3600)).toBeNull();
    expect(topNRowValue([pt(5), pt(9)], 'max', 3600, 3600)).toBeNull();
  });

  it('agg matching is case-insensitive', () => {
    expect(topNRowValue([pt(1), pt(2)], 'COUNT', 3600, 3600)).toBe(3);
  });
});

describe('topNMoreLabel', () => {
  it('counts what the server trimmed away, not just what we sliced', () => {
    // 100 groups exist, the server shipped 50, the panel renders 10.
    expect(topNMoreLabel(10, 50, 100)).toBe('+90 more');
  });
  it('falls back to the received count when no trim happened', () => {
    expect(topNMoreLabel(10, 42, undefined)).toBe('+32 more');
  });
  it('returns null when nothing is hidden — no "+0 more" that reads as a bug', () => {
    expect(topNMoreLabel(10, 10, undefined)).toBeNull();
    expect(topNMoreLabel(50, 50, 50)).toBeNull();
  });
});

describe('topNRowFilters', () => {
  it('pairs each group-by key with this row s value', () => {
    expect(topNRowFilters('service.name, http.route', ['checkout', '/api/orders']))
      .toEqual([
        { k: 'service.name', op: '=', v: ['checkout'] },
        { k: 'http.route', op: '=', v: ['/api/orders'] },
      ]);
  });
  it('tolerates a shorter group key than key list', () => {
    expect(topNRowFilters('service.name, http.route', ['checkout']))
      .toEqual([{ k: 'service.name', op: '=', v: ['checkout'] }]);
  });
  it('no group-by = no filters (the pivot degrades to a plain window link)', () => {
    expect(topNRowFilters('', ['x'])).toEqual([]);
    expect(topNRowFilters(undefined, ['x'])).toEqual([]);
  });
});

describe('applyVarsToTopN', () => {
  const cfg = (over: Partial<Parameters<typeof applyVarsToTopN>[0]> = {}) =>
    ({ agg: 'p99', groupBy: 'service.name', ...over }) as Parameters<typeof applyVarsToTopN>[0];

  it('expands variables in dsl / groupBy / filters', () => {
    const r = applyVarsToTopN(
      cfg({ dsl: 'service.name = "${service}"', groupBy: '${dim}', filters: '[{"k":"env","op":"=","v":["${env}"]}]' }),
      { service: 'checkout', dim: 'http.route', env: 'prod' },
    );
    expect(r.dsl).toBe('service.name = "checkout"');
    expect(r.groupBy).toBe('http.route');
    expect(r.filters).toContain('prod');
  });

  it('an empty variable DROPS its DSL line instead of matching the empty string', () => {
    // service.name = "" would match nothing; "no service picked" must mean
    // "no service filter".
    const r = applyVarsToTopN(
      cfg({ dsl: 'duration > 100ms\nservice.name = "${service}"' }),
      { service: '' },
    );
    expect(r.dsl).toBe('duration > 100ms');
  });

  it('is a no-op without vars', () => {
    const c = cfg({ dsl: 'x = "${y}"' });
    expect(applyVarsToTopN(c, undefined)).toBe(c);
  });

  it('never turns groupBy into undefined (it is a required field)', () => {
    const r = applyVarsToTopN(cfg({ groupBy: '${dim}' }), { dim: '' });
    expect(typeof r.groupBy).toBe('string');
  });
});

// Sorgu güvenilirliği FAZ 1 — iki aşamalı yolun notu: ölçüt, Diğer'deki grup
// sayısı, eşik altı grup sayısı ve Diğer çizilemiyorsa nedeni.
describe('exactTopNNote', () => {
  it('kırpma yoksa ya da eski yolda not yok', () => {
    expect(exactTopNNote({}, 8, false, 'en')).toBeNull();
    expect(exactTopNNote({ exact: true, othersGroups: 0 }, 3, false, 'en')).toBeNull();
  });
  it('ölçüt + Diğer + eşik altı', () => {
    const n = exactTopNNote({ exact: true, rankBy: 'p95', othersGroups: 61, belowMinCalls: 59, minCalls: 20 }, 8, false, 'en');
    expect(n).toContain('p95');
    expect(n).toContain('61');
    expect(n).toContain('59');
    expect(n).toContain('20');
  });
  it('Diğer çizilemiyorsa neden yazılır', () => {
    const blocked = exactTopNNote({ exact: true, rankBy: 'p95', othersGroups: 4 }, 8, true, 'en') ?? '';
    const reason = exactTopNNote({ exact: true, rankBy: 'p95', othersGroups: 4, othersReason: 'percentile_no_rows' }, 8, false, 'en') ?? '';
    expect(blocked).not.toBe(exactTopNNote({ exact: true, rankBy: 'p95', othersGroups: 4 }, 8, false, 'en'));
    expect(reason.length).toBeGreaterThan((exactTopNNote({ exact: true, rankBy: 'p95', othersGroups: 4 }, 8, false, 'en') ?? '').length);
  });
});

// F1 — en az çağrı eşiği grup sayısından BAĞIMSIZ (sunucu, ≤50 grupta da eşik
// altını ilk-N'e koymaz, Diğer'e katlar). Top-N bar paneli ?top göndermez
// (n=50) ve değere göre sıralar: eskiden 15 grupta 10 tek çağrılı %100 hatalı
// grup listenin başına geçiyordu. Panel sunucunun listesini aynen sıralar,
// eşik altını açık notla söyler; hepsi eşik altıysa boş panel değil not.
describe('topNBarView (F1)', () => {
  const pt = (v: number) => [{ time: 1, value: v }];
  const norm = [0, 1, 2, 3, 4].map(i => ({ groupKey: [`w-norm-${i}`], points: pt(3.3 * (i + 1)) }));
  const exactResp = {
    series: norm, totalSeries: 15,
    exact: true, rankBy: 'error_rate', othersGroups: 10, belowMinCalls: 10, minCalls: 20,
    others: pt(100),
  };
  it('sunucu eşik altını döndürmeyince üstte tek çağrılı grup yok; eşik altı notta, "+N more" onları saymaz', () => {
    const v = topNBarView(exactResp, 'error_rate', 3600, 3600, 10, 'en');
    expect(v.rows.map(r => r.key[0])).toEqual(['w-norm-4', 'w-norm-3', 'w-norm-2', 'w-norm-1', 'w-norm-0']);
    expect(v.rows.some(r => r.key[0].startsWith('w-solo'))).toBe(false);
    expect(v.more).toBeNull();
    expect(v.note).toContain('10');
    expect(v.note).toContain('20');
    expect(topNBarView(exactResp, 'error_rate', 3600, 3600, 10, 'tr').note).toContain('Diğer');
    // limit 3 → eşiği geçen 2 grup daha var: "+2 more" (eşik altı 10 değil).
    expect(topNBarView(exactResp, 'error_rate', 3600, 3600, 3, 'en').more).toBe('+2 more');
  });
  it('hiçbir grup eşiği geçmiyorsa satır yok ama not var (boş panel değil)', () => {
    const v = topNBarView({ series: [], totalSeries: 3, exact: true, rankBy: 'error_rate', othersGroups: 3, belowMinCalls: 3, minCalls: 20, others: pt(100) },
      'error_rate', 3600, 3600, 10, 'en');
    expect(v.rows).toEqual([]);
    expect(v.note).toContain('3');
    expect(v.note).toContain('20');
    expect(belowMinCallsNote({ exact: true, belowMinCalls: 3, minCalls: 20 }, 'tr')).toMatch(/3 grup.*20.*Diğer/);
  });
  it('eski yol (ayar kapalı) ve eşik 0: not yok, sıralama ve "+N more" eskisi gibi', () => {
    const legacy = topNBarView({ series: [{ groupKey: ['a'], points: pt(1) }, { groupKey: ['b'], points: pt(5) }], totalSeries: 70 },
      'error_rate', 3600, 3600, 10, 'en');
    expect(legacy.rows.map(r => r.key[0])).toEqual(['b', 'a']);
    expect(legacy.more).toBe('+68 more');
    expect(legacy.note).toBeNull();
    expect(belowMinCallsNote({ exact: true, belowMinCalls: 0, minCalls: 0 }, 'en')).toBeNull();
    expect(topNBarView(null, 'count', 60, 60, 10, 'en')).toEqual({ rows: [], more: null, note: null });
  });
});

