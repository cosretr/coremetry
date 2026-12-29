import { describe, expect, it } from 'vitest';
import { panelSeriesColors } from './seriesRole';

const routes = Array.from({ length: 8 }, (_, i) => `GET /api/route-${i}`);

describe('panelSeriesColors', () => {
  it('8 rotaya kadar hiçbir ikisi aynı rengi almaz', () => {
    expect(new Set(panelSeriesColors(routes)).size).toBe(8);
  });
  it('sıra değişince renk değişmez', () => {
    const a = panelSeriesColors(routes), b = panelSeriesColors([...routes].reverse());
    expect([...b].reverse()).toEqual(a);
  });
  it('verilen renk ve rol korunur, yuva harcamaz', () => {
    const c = panelSeriesColors(['a', 'errors', 'b'], ['data', 'error', 'data'], ['#123456', undefined, undefined]);
    expect(c[0]).toBe('#123456');
    expect(c[1]).toBe('var(--status-critical-fg)');
    expect(c[2]).toBe(panelSeriesColors(['b'])[0]);
  });
});
