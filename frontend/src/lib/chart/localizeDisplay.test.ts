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
  it('TR: süre ekleri tablodaki yazımla aynı (tekil ve çoğul); ms ve s değişmez', () => {
    setLangSource(() => 'tr');
    const S = 1000, H = 3600 * S, D = 24 * H;
    expect(show(250 * S, 'ms')).toBe('4,17 dk');
    expect(show(60 * S, 'ms', 0)).toBe('1 dk');
    expect(show(1.5 * H, 'ms', 1)).toBe('1,5 sa');
    expect(show(2 * D, 'ms', 0)).toBe('2 gün');
    expect(show(50 * S, 'ms', 0)).toBe('50 s');
    setLangSource(() => 'en');
    expect(show(250 * S, 'ms')).toBe('4.17 mins');
  });
  it('ortalama gibi tam olmayan değer de yazıldığı tam sayıyla gruplanır', () => {
    setLangSource(() => 'tr');
    expect(axisLabel(133_722_746.4, { text: '133722746' })).toBe('133.722.746');
  });
  it('ölçek TR metinden de doğru okunur (ondalık virgül 100 kat şişirmez)', () => {
    setLangSource(() => 'tr');
    const tib = 1024 ** 4;
    expect(displayScaleOf(6.85 * tib, numericText('6,85')) / tib).toBeCloseTo(1, 5);
  });
});
