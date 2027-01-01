import { describe, expect, it } from 'vitest';
import { scatterDurTicks, scatterSpan, scatterTimeLabels } from './scatterAxis';

const at = (...a: [number, number, number, number, number, number]) => new Date(...a).getTime();

describe('scatterAxis', () => {
  it('süre çizgileri yuvarlak değerlerde (en büyük sürenin yüzdesinde değil)', () => {
    expect(scatterDurTicks(3420)).toEqual([10, 100, 1000]);
    expect(scatterDurTicks(4)).toEqual([1]);
  });
  it('baş, orta, son; gün değişirse tarihle', () => {
    expect(scatterTimeLabels(at(2027, 0, 1, 12, 26, 34), at(2027, 0, 1, 12, 26, 40))).toEqual(['12:26:34', '12:26:37', '12:26:40']);
    expect(scatterTimeLabels(at(2026, 11, 31, 23, 0, 0), at(2027, 0, 1, 1, 0, 0))[0]).toContain('31.12');
  });
  it('aralık satırlardan (sıra önemsiz)', () => {
    expect(scatterSpan([{ startTime: 5e6 }, { startTime: 2e6 }])).toEqual({ from: 2, to: 5 });
    expect(scatterSpan([])).toBeNull();
  });
});
