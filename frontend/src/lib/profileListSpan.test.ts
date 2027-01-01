import { expect, it } from 'vitest';
import { profileListSpan } from './profileListSpan';

const t = (d: number, h: number, m: number) => ({ startTime: new Date(2026, 11, d, h, m).getTime() * 1e6 });

it('yalnız tavanda kesilen liste aralığını söyler; sıra önemsiz', () => {
  expect(profileListSpan([t(5, 12, 20), t(5, 12, 11), t(5, 12, 28)], 3)).toBe('12:11 - 12:28');
  expect(profileListSpan([t(5, 12, 11), t(5, 12, 28)], 3)).toBeNull();
});
it('iki güne yayılırsa tarih eklenir', () => {
  expect(profileListSpan([t(6, 0, 5), t(5, 23, 50)], 2)).toBe('05.12 23:50 - 06.12 00:05');
});
