import { describe, it, expect } from 'vitest';
import { occBars, occMarks, occSpanText, occSummary, OCC_MAX_BARS } from './occBars';
import { placeMarkLabels } from '@/lib/chart/xMarks';
import { roundCountSplits } from '@/lib/chart/integerSplits';

const t0 = new Date(2026, 11, 31, 0, 0).getTime() / 1000; // yerel gece yarısı
const pts = (n: number, step: number, f: (i: number) => number, from = t0) =>
  Array.from({ length: n }, (_, i) => ({ time: (from + i * step) * 1e9, count: f(i) }));
const sum = (a: number[]) => a.reduce((x, y) => x + y, 0);

describe('occBars', () => {
  it('10,5 saatlik dakikalık seri 15 dakikaya toplanır; sayı kaybolmaz', () => {
    const p = pts(630, 60, i => (i < 150 ? 27 : i % 7 === 0 ? 1 : 0));
    const b = occBars(p);
    expect(b.step).toBe(900);
    expect(b.starts.length).toBeLessThanOrEqual(OCC_MAX_BARS);
    expect(sum(b.counts)).toBe(sum(p.map(x => x.count)));
    expect(b.starts[0]).toBe(t0);
  });
  it('kısa pencere ham dilimde kalır (yakınlaşınca ince dilim döner)', () => {
    const p = pts(40, 60, i => i, t0 + 17);
    expect(occBars(p)).toEqual({ starts: p.map(x => x.time / 1e9), counts: p.map(x => x.count), step: 60 });
  });
  it('her uzunlukta tavan tutar, toplam korunur', () => {
    for (const [n, s] of [[61, 10], [500, 300], [1000, 1800], [5000, 3600]] as const) {
      const p = pts(n, s, () => 2);
      const b = occBars(p);
      expect(b.starts.length, `${n}x${s}`).toBeLessThanOrEqual(OCC_MAX_BARS + 1); // baş dilim hizası
      expect(b.step % s).toBe(0);
      expect(sum(b.counts)).toBe(2 * n);
    }
  });
  it('boş seri', () => expect(occBars([]).starts).toEqual([]));
});

describe('cümle ve işaretler', () => {
  const o = { firstSeenNs: t0 * 1e9, lastSeenNs: (t0 + 37680) * 1e9, rawStep: 60, nowSec: t0 + 40000, lang: 'tr' as const };
  const p = pts(630, 60, i => (i < 15 ? 30 : 1));
  it('kaç kez, en yoğun ne zaman, son ne zaman', () => {
    expect(occSummary(1065, p, o)).toMatch(/^1[.,]065 kez · en yoğun 31\.12 00:00–00:15: 450 · son 31\.12 10:28$/);
    expect(occSummary(1065, p, { ...o, nowSec: t0 + 37700 })).toMatch(/ · sürüyor$/);
    expect(occSummary(1065, p, { ...o, nowSec: t0 + 37700, resolvedAtNs: (t0 + 37690) * 1e9 })).not.toContain('sürüyor');
  });
  it('çubuklar grubun sayısını aşınca kapsam yazılır; aşmazsa ya da seri grubunsa eskisi gibi', () => {
    expect(occSummary(13, p, o)).toMatch(/^bu grup: 13 · grafik: bu serviste aynı türden tüm hatalar \(1[.,]065\) · en yoğun .*: 450 · son 31\.12 10:28$/);
    expect(occSummary(2000, p, o)).toMatch(/^2[.,]000 kez · /);
    expect(occSummary(13, p, o, true)).toMatch(/^13 kez · /);
  });
  it('işaretler: ilk, son, çözüldü; tek anlık hatada yalnız ilk', () => {
    expect(occMarks(o).map(m => m.label)).toEqual(['ilk 31.12 00:00', 'son 31.12 10:28']);
    expect(occMarks({ ...o, resolvedAtNs: (t0 + 39000) * 1e9 })).toHaveLength(3);
    expect(occMarks({ ...o, lastSeenNs: o.firstSeenNs })).toHaveLength(1);
  });
  it('çubuk aralığı', () => expect(occSpanText(t0, 900)).toBe('31.12 00:00–00:15'));
});

describe('çizim yardımcıları', () => {
  it('etiket sağa sığmazsa sola döner; çakışırsa yazılmaz', () => {
    expect(placeMarkLabels([{ x: 10, w: 80 }, { x: 490, w: 80 }], 0, 500)).toEqual([15, 405]);
    expect(placeMarkLabels([{ x: 10, w: 80 }, { x: 14, w: 80 }], 0, 500)).toEqual([15, null]);
  });
  it('yuvarlak sayım tikleri', () => {
    expect(roundCountSplits(890)).toEqual([0, 250, 500]);
    expect(roundCountSplits(495)).toEqual([0, 200, 400]);
    expect(roundCountSplits(3.3)).toEqual([0, 1, 2]);
    expect(roundCountSplits(1.1)).toEqual([0, 1]);
  });
});
