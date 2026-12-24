import { describe, expect, it } from 'vitest';
import { redSeriesColor } from './redChart';

describe('redSeriesColor', () => {
  it.each([
    ['calls', 'var(--series-1)'], ['avg', 'var(--info)'], ['Ort.', 'var(--info)'],
    ['P50', 'var(--ok)'], ['p95 ms', 'var(--orange)'], ['P99', 'var(--err)'],
    ['errors', undefined], ['checkout', undefined], [undefined, undefined],
  ])('%s → %s', (name, want) => { expect(redSeriesColor(name)).toBe(want); });
  it('çağrı hiçbir zaman hata rengini almaz; seriler birbirinden ayrı', () => {
    const c = ['calls', 'p50', 'p95', 'p99'].map(redSeriesColor);
    expect(new Set(c).size).toBe(4);
    expect(c[0]).not.toBe('var(--err)');
  });
});
