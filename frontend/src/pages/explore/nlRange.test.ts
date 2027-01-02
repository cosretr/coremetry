import { describe, expect, it } from 'vitest';
import { nlRange } from './nlRange';

describe('nlRange', () => {
  it('sunucunun çözdüğü aralık hazır pencerenin yerine geçer', () => {
    expect(nlRange({ preset: '24h', fromMs: 1000, toMs: 2000 })).toEqual({ preset: 'custom', fromMs: 1000, toMs: 2000 });
  });
  it('aralık yoksa ya da tersse hazır pencere kalır', () => {
    expect(nlRange({ preset: '6h' })).toEqual({ preset: '6h' });
    expect(nlRange({ preset: '6h', fromMs: 2000, toMs: 1000 })).toEqual({ preset: '6h' });
  });
});
