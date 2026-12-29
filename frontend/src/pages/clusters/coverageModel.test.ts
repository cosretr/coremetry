import { describe, expect, it } from 'vitest';
import { canInstrument, clusterNames, coveredRatio, groupFilter, groupLabel, signalGlyph, TEAMLESS_KEY } from './coverageModel';
import type { CoverageGroup } from '@/lib/types';

const g = (over: Partial<CoverageGroup>): CoverageGroup => ({ key: '', total: 0, none: 0, partial: 0, full: 0, unknown: 0, ...over });

describe('coverageModel', () => {
  it('canInstrument: yalnız iz göndermediği bilinen uygulama satırı', () => {
    const w = (trace: 'yes' | 'no' | 'stale' | 'unknown', system = false) => ({ signals: { trace, metric: 'yes' as const, log: 'unknown' as const }, system });
    expect(canInstrument(w('no'))).toBe(true);
    for (const x of [w('yes'), w('stale'), w('unknown'), w('no', true)]) expect(canInstrument(x)).toBe(false);
  });

  it('groupFilter: anahtar → liste süzgeci', () => {
    expect(groupFilter('cluster', 'c-1')).toEqual({ cluster: 'c-1' });
    expect(groupFilter('namespace', 'c-1/shop')).toEqual({ cluster: 'c-1', namespace: 'shop' });
    expect(groupFilter('namespace', 'bozuk')).toEqual({});
    expect(groupFilter('team', TEAMLESS_KEY)).toEqual({ team: TEAMLESS_KEY });
    expect(groupFilter('team', '')).toEqual({});
  });

  it('groupFilter: detay sayfasının cluster kapsamı korunur', () => {
    expect(groupFilter('team', 'payments', 'edge')).toEqual({ cluster: 'edge', team: 'payments' });
    expect(groupFilter('namespace', 'c-1/shop', 'edge')).toEqual({ cluster: 'edge', namespace: 'shop' });
    expect(groupFilter('cluster', '', 'edge')).toEqual({ cluster: 'edge' });
  });

  it('groupLabel: cluster adı, tek cluster\'da yalnız namespace, takımsız', () => {
    const names = clusterNames([{ clusterId: 'c-1', cluster: 'edge', state: 'ok', workloads: 0, derived: 0, derivedRatio: 0 }]);
    expect(groupLabel(g({ key: 'c-1', clusterId: 'c-1' }), 'cluster', names, '(takımsız)', false)).toBe('edge');
    expect(groupLabel(g({ key: 'c-1/shop', clusterId: 'c-1', namespace: 'shop' }), 'namespace', names, '', false)).toBe('edge / shop');
    expect(groupLabel(g({ key: 'c-1/shop', clusterId: 'c-1', namespace: 'shop' }), 'namespace', names, '', true)).toBe('shop');
    expect(groupLabel(g({ key: TEAMLESS_KEY }), 'team', names, '(takımsız)', false)).toBe('(takımsız)');
    expect(groupLabel(g({ key: 'c-9', clusterId: 'c-9' }), 'cluster', names, '', false)).toBe('c-9');
  });

  it('coveredRatio: Bilinmiyor paydadan düşer', () => {
    expect(coveredRatio({ total: 10, full: 4, unknown: 2 })).toBe(0.5);
    expect(coveredRatio({ total: 3, full: 0, unknown: 3 })).toBeNull();
  });

  it('signalGlyph', () => {
    expect(signalGlyph('yes')).toBe('✓');
    expect(signalGlyph('no')).toBe('—');
    expect(signalGlyph('stale')).toBe('stale');
    expect(signalGlyph('unknown')).toBe('?');
  });
});
