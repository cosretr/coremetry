// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest';
import { createTheme, FieldType, getDisplayProcessor } from '@grafana/data';
import { setLangSource } from '@/lib/format/lang';
import { localizeDisplay } from './localizeDisplay';

const show = (v: number, unit: string, decimals = 2) => {
  const p = localizeDisplay(getDisplayProcessor({
    field: { name: 'v', type: FieldType.number, values: [], config: { unit, decimals } }, theme: createTheme(),
  }));
  const d = p(v);
  return `${d.text}${d.suffix ?? ''}`;
};
afterEach(() => setLangSource(() => 'en'));

describe('localizeDisplay — grafik yazısı sayfa yazısıyla aynı', () => {
  it('TR: ondalık virgül, yüzde işareti önde', () => {
    setLangSource(() => 'tr');
    expect(show(2.86, 'percent')).toBe('%2,86');
    expect(show(-2.86, 'percent')).toBe('-%2,86');
    expect(show(19.7, 'ms', 1)).toBe('19,7 ms');
  });
  it('EN: Grafana çıktısı aynen', () => {
    setLangSource(() => 'en');
    expect(show(2.86, 'percent')).toBe('2.86%');
    expect(show(19.7, 'ms', 1)).toBe('19.7 ms');
  });
});
