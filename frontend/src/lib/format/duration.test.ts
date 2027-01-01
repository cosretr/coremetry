import { describe, expect, it } from 'vitest';
import { duration, durationExact } from './duration';

describe('durationExact', () => {
  it('tam milisaniye, dile göre', () => {
    expect(durationExact(3716.2, 'tr')).toBe('3.716,2 ms');
    expect(durationExact(3716.2, 'en')).toBe('3,716.2 ms');
    expect(durationExact(null, 'tr')).toBeUndefined();
  });
  it('1 ms altında ipucu hücreden kaba olmaz', () => {
    expect(duration(0.0375, 'en')).toBe('37.5 µs');
    expect(durationExact(0.0375, 'en')).toBe('0.0375 ms');
    expect(durationExact(0.00012, 'tr')).toBe('0,00012 ms');
    expect(durationExact(0, 'tr')).toBe('0 ms');
  });
});
