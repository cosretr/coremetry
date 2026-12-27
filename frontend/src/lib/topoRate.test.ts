import { describe, expect, it } from 'vitest';
import { ratePerMinText } from './topoRate';

describe('ratePerMinText — düşük hız "0" okunmaz', () => {
  it.each([
    [undefined, '0'], [0, '0'], [0.03, '<0,1'], [0.1, '0,1'], [0.34, '0,3'], [1, '1'], [2.46, '2,5'],
    [9.94, '9,9'], [9.96, '10'], [42.4, '42'], [21900, '21,9 bin'],
  ])('%s → %s', (v, want) => { expect(ratePerMinText(v, 'tr')).toBe(want); });
  it('EN ondalık nokta', () => { expect(ratePerMinText(0.34, 'en')).toBe('0.3'); });
});
