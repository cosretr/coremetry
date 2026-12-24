// @vitest-environment jsdom
import { describe, expect, it } from 'vitest';
import { FieldType, createTheme, getDisplayProcessor } from '@grafana/data';
import { keepSmall } from './smallValue';

const show = (unit: string, v: number, dec: number) => {
  const disp = getDisplayProcessor({ field: { type: FieldType.number, config: { unit } } as never, theme: createTheme() });
  const d = keepSmall(disp(v, dec > 0 ? dec : undefined), () => disp(v), dec);
  return `${d.text}${d.suffix ?? ''}`;
};

describe('keepSmall', () => {
  it.each([
    [0.04, '0.0400 cores'], [0.12, '0.120 cores'], [0.96, '1.0 cores'], [1.23, '1.2 cores'], [0, '0 cores'],
  ])('çekirdek, eksen 0.5 adımlı: %s → %s', (v, want) => {
    expect(show('cores', v, 1).replace(/^0\.0 /, '0 ').replace(/^1 /, '1.0 ')).toBe(want);
  });
  it('dar bantta eksenin ondalığı korunur (v0.9.1368)', () => {
    expect(show('bytes', 7.53e12, 3)).toMatch(/^6\.84\d TiB$/);
  });
  it('eksen ondalıksızsa dokunmaz', () => {
    expect(show('cores', 0.04, 0)).toBe('0.0400 cores');
  });
});
