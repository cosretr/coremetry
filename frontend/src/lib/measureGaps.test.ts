import { describe, expect, it } from 'vitest';
import { gapsInWindow } from './measureGaps';

const g = (from: number, to: number) => ({ detector: 'svc_error_rate', from, to });

describe('gapsInWindow', () => {
  it('yalnız pencereyle kesişen aralıklar, yeniden eskiye', () => {
    expect(gapsInWindow([g(10, 20), g(30, 40), g(50, 60)], 15e9, 45e9).shown.map(x => x.from)).toEqual([30, 10]);
    expect(gapsInWindow([g(10, 20)], 20e9, 45e9).shown).toEqual([]);
  });
  it('üçten fazlası sayılır, okunmamış liste boştur', () => {
    const r = gapsInWindow([g(1, 2), g(3, 4), g(5, 6), g(7, 8), g(9, 10)], 0, 1e12);
    expect([r.shown.length, r.more]).toEqual([3, 2]);
    expect(gapsInWindow(undefined, 0, 1)).toEqual({ shown: [], more: 0 });
  });
});
