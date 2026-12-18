import { describe, it, expect, afterEach } from 'vitest';
import { axisUnit, fmtRecordValue } from './mlRecord';
import { fmtSmart, fmtAxisTick } from '@/lib/chartFmt';
import { setLangSource } from '@/lib/format/lang';

// v0.10.2344 — uzun birim her eksen etiketine yazılınca etiket kırpılıyordu
// (operatör ekranında "…est"); eksen yalın sayı gösterir, ölçü adı başlıkta.
describe('axisUnit', () => {
  it('kısa birim eksende kalır, uzun birim düşer', () => {
    expect(axisUnit('ms')).toBe('ms');
    expect(axisUnit('percent')).toBe('%');
    expect(axisUnit('')).toBe('');
    expect(axisUnit('spans/request')).toBe('');
    expect(axisUnit('req/s')).toBe('req/s');
    expect(axisUnit('spans/min')).toBe('');
  });
});

// 2026-12-18 (operatör: ipucu "4.67 GB", metin "4.35 GiB") — bayt kaydının
// ekseni / ipucu metinle aynı değeri ve birimi (IEC, dil ayırıcısı) basar.
describe('bayt: eksen = ipucu = metin', () => {
  afterEach(() => setLangSource(() => 'en'));
  const v = 4.67e9;
  it('EN', () => {
    const u = axisUnit('bytes');
    expect(fmtSmart(v, u)).toBe('4.35 GiB');
    expect(fmtSmart(v, u)).toBe(fmtRecordValue(v, 'bytes', 'en'));
    expect(fmtAxisTick(5 * 1024 ** 3, u)).toBe('5.00 GiB');
  });
  it('TR', () => {
    setLangSource(() => 'tr');
    expect(fmtSmart(v, axisUnit('bytes'))).toBe('4,35 GiB');
    expect(fmtSmart(v, axisUnit('bytes'))).toBe(fmtRecordValue(v, 'bytes', 'tr'));
  });
});
