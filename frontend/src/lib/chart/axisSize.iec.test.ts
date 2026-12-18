// 2026-12-18 — IEC bayt ekseni: tick'ler GÖSTERİLEN birimde yuvarlak olmalı.
// Operatörün gördüğü grafikte ham bayt merdiveni "3.26 GiB / 3.73 GiB" basardı.
import { describe, expect, it } from 'vitest';
import { iecTickPlan } from './axisSize';

const GiB = 1024 ** 3;
const MiB = 1024 ** 2;

describe('iecTickPlan', () => {
  it('GiB aralığında tick\'ler yuvarlak GiB değerleridir', () => {
    const ticks = iecTickPlan(3.3 * GiB, 4.45 * GiB, 160);
    expect(ticks.length).toBeGreaterThanOrEqual(2);
    for (const v of ticks) {
      const g = v / GiB;
      expect(Math.abs(g * 20 - Math.round(g * 20))).toBeLessThan(1e-6); // 0,05 GiB katı
      expect(v).toBeGreaterThanOrEqual(3.3 * GiB);
      expect(v).toBeLessThanOrEqual(4.45 * GiB + 1);
    }
  });
  it('MiB aralığında tick\'ler yuvarlak MiB değerleridir', () => {
    const ticks = iecTickPlan(200 * MiB, 800 * MiB, 160);
    for (const v of ticks) expect(Math.abs(v / MiB - Math.round(v / MiB))).toBeLessThan(1e-6);
  });
  it('1 baytın altı ve sonsuz değer çökmez', () => {
    expect(iecTickPlan(0, 0.5, 160).length).toBeGreaterThan(0);
    expect(iecTickPlan(Number.NaN, 1, 160)).toEqual([]);
  });
});
