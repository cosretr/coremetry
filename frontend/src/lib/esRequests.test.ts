// esRequests — v0.10.1878.
import { describe, it, expect } from 'vitest';
import { esSurfaceText, esChange, esChangeIsSpike, esChangeText, fmtPerMin, fmtMs, fmtCount } from './esRequests';

describe('esRequests', () => {
  it('surface labels read naturally', () => {
    expect(esSurfaceText('route:GET /api/logs', 'tr')).toBe('GET /api/logs');
    expect(esSurfaceText('worker:templater', 'tr')).toBe('arka plan · templater');
    expect(esSurfaceText('diğer', 'tr')).toBe('etiketsiz');
    expect(esSurfaceText('diğerleri', 'tr')).toBe('diğerleri');
  });

  it('change: none / new / ratio', () => {
    expect(esChange(0, 5)).toEqual({ kind: 'none' });
    expect(esChange(3, 0)).toEqual({ kind: 'new' });
    expect(esChange(60, 10)).toEqual({ kind: 'ratio', ratio: 6, up: true });
    expect(esChange(5, 10)).toEqual({ kind: 'ratio', ratio: 0.5, up: false });
    expect(esChangeText(60, 10, 'tr')).toBe('×6');
    expect(esChangeText(3, 0, 'tr')).toBe('yeni');
    expect(esChangeText(0, 5, 'tr')).toBe('—');
  });

  it('spike = at least 2x AND at least 1 request per minute', () => {
    expect(esChangeIsSpike(60, 10)).toBe(true);
    expect(esChangeIsSpike(19, 10)).toBe(false);  // 1,9 kat
    expect(esChangeIsSpike(0.5, 0.1)).toBe(false); // 5 kat ama gürültü
    expect(esChangeIsSpike(4, 0)).toBe(true);      // yeni yüzey
    expect(esChangeIsSpike(0.4, 0)).toBe(false);
    expect(esChangeIsSpike(0, 10)).toBe(false);
  });

  it('formatters', () => {
    expect(fmtPerMin(0, 'tr')).toBe('0');
    expect(fmtPerMin(0.04, 'tr')).toBe('< 0,1');
    expect(fmtPerMin(12.34, 'tr')).toBe('12,3');
    expect(fmtMs(0, 'tr')).toBe('—');
    expect(fmtMs(184.6, 'tr')).toBe('185 ms');
    expect(fmtMs(2400, 'tr')).toBe('2,4 s');
    expect(fmtCount(1350, 'tr')).toBe('1.350');
    expect(fmtCount(12, 'tr')).toBe('12');
  });

  it('İngilizce arayüzde sayı ve metin İngilizce', () => {
    expect(fmtCount(1167, 'en')).toBe('1,167');
    expect(fmtPerMin(0.04, 'en')).toBe('< 0.1');
    expect(fmtPerMin(12.34, 'en')).toBe('12.3');
    expect(fmtMs(2400, 'en')).toBe('2.4 s');
    expect(esChangeText(13, 8, 'en')).toBe('×1.6');
    expect(esChangeText(3, 0, 'en')).toBe('new');
    expect(esSurfaceText('worker:templater', 'en')).toBe('background · templater');
    expect(esSurfaceText('diğer', 'en')).toBe('untagged');
  });
});
