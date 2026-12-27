// 2026-12-18 (A7) — grafik biçimleyicisi baytı sayfa metniyle AYNI dizgiyle
// basar: fmtSmart / fmtAxisTick bayt birimlerinde lib/format `bytes` (IEC).
// Bayt dışı birimler (ms, %, req/s …) eski çıktısında kalır.
import { describe, it, expect, afterEach } from 'vitest';
import { fmtSmart, fmtAxisTick, isByteUnit } from './chartFmt';
import { bytes } from './format/bytes';
import { setLangSource } from './format/lang';

const KiB = 1024;
const GiB = 1024 ** 3;

afterEach(() => setLangSource(() => 'en'));

describe('isByteUnit', () => {
  it('bayt miktarı birimleri', () => {
    for (const u of ['B', 'bytes', 'By', ' bytes ']) expect(isByteUnit(u)).toBe(true);
  });
  it('hız ve başka birimler bayt sayılmaz', () => {
    for (const u of ['B/s', 'Bps', 'binBps', 'MB', 'decbytes', 'ms', '%', '', undefined, 'iB']) {
      expect(isByteUnit(u)).toBe(false);
    }
  });
});

describe('fmtSmart — bayt (IEC)', () => {
  const cases: Array<[number, string, string]> = [
    [0, '0 B', '0 B'],
    [1023, '1023 B', '1023 B'],
    [1024, '1.00 KiB', '1,00 KiB'],
    [1536, '1.50 KiB', '1,50 KiB'],
    [1023 * KiB, '1,023 KiB', '1.023 KiB'], // binlik ayırıcı: localize,
    [1024 * KiB, '1.00 MiB', '1,00 MiB'],
    [4.67e9, '4.35 GiB', '4,35 GiB'],
    [-2 * GiB, '-2.00 GiB', '-2,00 GiB'],
  ];
  it.each(cases)('EN %d → %s', (v, en) => {
    for (const u of ['B', 'bytes', 'By']) {
      expect(fmtSmart(v, u)).toBe(en);
      expect(fmtSmart(v, u)).toBe(bytes(v, 'en'));
    }
  });
  it.each(cases)('TR %d → %s / %s', (v, _en, tr) => {
    setLangSource(() => 'tr');
    expect(fmtSmart(v, 'bytes')).toBe(tr);
    expect(fmtSmart(v, 'bytes')).toBe(bytes(v, 'tr'));
  });
  it('veri yok → "—"', () => {
    expect(fmtSmart(Number.NaN, 'bytes')).toBe('—');
    expect(fmtSmart(null, 'bytes')).toBe('—');
    expect(fmtSmart(Infinity, 'B')).toBe('—');
  });
});

describe('fmtAxisTick — bayt ekseni = ipucu', () => {
  it('sıfır dışı tick ipucuyla aynı dizgi (EN / TR)', () => {
    for (const v of [512, 1024, 3.5 * GiB, -GiB]) expect(fmtAxisTick(v, 'bytes')).toBe(fmtSmart(v, 'bytes'));
    setLangSource(() => 'tr');
    expect(fmtAxisTick(3.5 * GiB, 'B')).toBe('3,50 GiB');
  });
  it('0 her birimde yalın "0" (eski kural)', () => {
    expect(fmtAxisTick(0, 'bytes')).toBe('0');
  });
});

describe('bayt dışı birimler: ipucu boşluklu, eksen bitişik', () => {
  it('fmtSmart', () => {
    expect(fmtSmart(1500, 'ms')).toBe('1.5 s');
    expect(fmtSmart(234, 'ms')).toBe('234 ms');
    expect(fmtSmart(12.5, '%')).toBe('12.5%');
    expect(fmtSmart(1500, 'req/s')).toBe('1.5k req/s');
    expect(fmtSmart(1500, 'rps')).toBe('1.5k rps');
    expect(fmtSmart(1500, 'B/s')).toBe('1.5k B/s');
    expect(fmtSmart(50, 'MB')).toBe('50.0 MB');
  });
  it('fmtAxisTick', () => {
    expect(fmtAxisTick(1500, 'ms')).toBe('1.5s');
    expect(fmtAxisTick(12.5, '%')).toBe('12.5%');
    expect(fmtAxisTick(1200, 'req/s')).toBe('1.2k');
    expect(fmtAxisTick(1200, 'B/s')).toBe('1.2k');
  });
});
