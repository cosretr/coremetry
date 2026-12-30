import { describe, expect, it } from 'vitest';
import { silenceLeftText } from './silenceLeft';

describe('silenceLeftText', () => {
  it.each([
    [0, '< 1 dk', '< 1 min'],
    [59_999, '< 1 dk', '< 1 min'],
    [60_000, '1 dk', '1 min'],
    [45 * 60_000 + 30_000, '45 dk', '45 min'],
    [2.9 * 3_600_000, '2 sa', '2 h'],
    [6.5 * 86_400_000, '6 gün', '6 d'],
  ])('%s ms → %s / %s', (ms, tr, en) => {
    expect(silenceLeftText(ms, 'tr')).toBe(tr);
    expect(silenceLeftText(ms, 'en')).toBe(en);
  });
});
