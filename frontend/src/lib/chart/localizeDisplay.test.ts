// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest';
import { createTheme, FieldType, getDisplayProcessor } from '@grafana/data';
import { setLangSource } from '@/lib/format/lang';
import { displayScaleOf } from './axisSize';
import { axisLabel, localizeDisplay, numericText } from './localizeDisplay';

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
  it('sayı eki sayfa metniyle aynı: bin / K', () => {
    setLangSource(() => 'tr');
    expect(show(2850, 'short')).toBe('2,85 bin');
    expect(show(1_200_000, 'short', 1)).toBe('1,2 mn');
    setLangSource(() => 'en');
    expect(show(2850, 'short')).toBe('2.85K');
    expect(show(1_200_000, 'short', 1)).toBe('1.2M');
  });
  it('birimsiz eksen etiketi binlik ayraçlı, değer yuvarlanmaz', () => {
    setLangSource(() => 'tr');
    expect(axisLabel(30_500, { text: '30500' })).toBe('30.500');
    expect(axisLabel(5000, { text: '5000' })).toBe('5000');
    expect(axisLabel(30_000, { text: '30000', suffix: ' req/s' })).toBe('30000 req/s');
    setLangSource(() => 'en');
    expect(axisLabel(30_500, { text: '30500' })).toBe('30,500');
  });
  it('ölçek TR metinden de doğru okunur (ondalık virgül 100 kat şişirmez)', () => {
    setLangSource(() => 'tr');
    const tib = 1024 ** 4;
    expect(displayScaleOf(6.85 * tib, numericText('6,85')) / tib).toBeCloseTo(1, 5);
  });
});
