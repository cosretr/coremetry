// Oracle grubunun örnek kartı ilk 14 satırı gösterir; açılabilen trace'ler
// 14'ün dışında kalıp hepsi "Coremetry'de yok" görünüyordu (operatör, 2026-12-30).
import { describe, expect, it } from 'vitest';
import { openableFirst } from './sampleTrace';

describe('openableFirst', () => {
  it('bulunan, bilinmeyen, yok, id\'siz sırası; basamak içinde sıra korunur', () => {
    const s = [
      { traceId: 'yok1', traceInCoremetry: false }, { traceId: '' }, { traceId: 'b1' },
      { traceId: 'var1', traceInCoremetry: true }, { traceId: 'yok2', traceInCoremetry: false },
      { traceId: 'b2' }, { traceId: 'var2', traceInCoremetry: true },
    ];
    const before = s.map(x => x.traceId);
    expect(openableFirst(s).map(x => x.traceId)).toEqual(['var1', 'var2', 'b1', 'b2', 'yok1', 'yok2', '']);
    expect(s.map(x => x.traceId)).toEqual(before);
  });

  it('100 örnekte sonda kalan açılabilir trace ilk 14\'e girer', () => {
    const s = Array.from({ length: 100 }, (_, i) => ({ traceId: `t${i}`, traceInCoremetry: i >= 97 }));
    expect(openableFirst(s).slice(0, 14).map(x => x.traceId).slice(0, 4)).toEqual(['t97', 't98', 't99', 't0']);
  });
});
