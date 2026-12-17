import { describe, expect, it } from 'vitest';
import type { TraceThinningDay } from '@/lib/types';
import { classShares, deletesMore, pct, rowNumbers, thinRows, validateThinning, type ThinningForm } from './traceThinning';

const form = (p: Partial<ThinningForm> = {}): ThinningForm => ({ mode: 'on', fullDays: '1', keepPercent: '10', retentionDays: '30', ...p });
const est = (day: string, p: Partial<TraceThinningDay> = {}): TraceThinningDay => ({
  day, measuredAt: 1, keepPercent: 10, spans: 1000, bytes: 4000, traces: 100, keepTraces: 12, keepSpans: 150, bytesSaved: 3400,
  byClass: {}, sampledTraces: 100, sampleDen: 1, bucketFraction: 1, refsInDay: 0, elapsedMs: 5, ...p,
});

describe('trace saklama yardımcıları', () => {
  it('pct sıfıra bölmez, tek ondalık', () => {
    expect([pct(1, 0), pct(1, 3), pct(5, 5)]).toEqual([0, 33.3, 100]);
  });

  it('classShares dört sınıfı sırayla, eksikleri 0 verir', () => {
    const got = classShares({ hash: { traces: 30, spans: 300 }, error: { traces: 10, spans: 50 } }, 40);
    expect(got.map(g => [g.id, g.share])).toEqual([['hash', 75], ['error', 25], ['ref', 0], ['slow', 0]]);
  });

  it('sınırlar alanın altında söylenir', () => {
    expect(validateThinning(form())).toEqual({});
    expect(validateThinning(form({ keepPercent: '0' })).keepPercent).toBeTruthy();
    expect(validateThinning(form({ keepPercent: '10.5' })).keepPercent).toBeTruthy();
    expect(validateThinning(form({ keepPercent: '' })).keepPercent).toBeTruthy();
    expect(validateThinning(form({ fullDays: '90' })).fullDays).toBeTruthy();
    expect(validateThinning(form({ fullDays: '7', retentionDays: '8' })).retentionDays).toBe('8 günden uzun olmalı');
    expect(validateThinning(form({ mode: 'off', fullDays: '7', retentionDays: '7' }))).toEqual({});
  });

  it('daha çok silen değişiklik onay ister, gerisi istemez', () => {
    const cur = { mode: 'on' as const, keepPercent: 10, fullDays: 2 };
    const same = form({ fullDays: '2' });
    expect(deletesMore(cur, 30, same)).toEqual({ thin: false, retention: false });
    expect(deletesMore({ ...cur, mode: 'off' }, 30, same).thin).toBe(true);
    expect(deletesMore({ ...cur, mode: 'shadow' }, 30, same).thin).toBe(true);
    expect(deletesMore(cur, 30, form({ fullDays: '2', keepPercent: '5' })).thin).toBe(true);
    expect(deletesMore(cur, 30, form({ fullDays: '1' })).thin).toBe(true);
    expect(deletesMore(cur, 30, form({ fullDays: '2', keepPercent: '20' })).thin).toBe(false);
    expect(deletesMore(cur, 30, form({ mode: 'shadow' })).thin).toBe(false);
    expect(deletesMore(cur, 30, form({ fullDays: '2', retentionDays: '14' })).retention).toBe(true);
  });

  it('tahmin ile gerçek aynı satırda; inceltilen günde gerçek sayı', () => {
    const rows = thinRows([est('2026-12-14'), est('2026-12-13', { failed: true })], [
      { partition: '20261215', percent: 10, stage: 'delete' },
      { partition: '20261214', percent: 10, stage: 'done', spansBefore: 1000, spansAfter: 120, bytesBefore: 4000, bytesAfter: 600 },
    ]);
    expect(rows.map(r => r.day)).toEqual(['2026-12-15', '2026-12-14', '2026-12-13']);
    expect(rowNumbers(rows[0])).toBeNull();
    expect(rowNumbers(rows[1])).toEqual({ spans: 1000, bytes: 4000, keepPct: 12, saved: 3400, real: true });
    expect(rowNumbers(rows[2])).toBeNull();
    expect(rowNumbers(thinRows([est('2026-12-12')], [])[0])).toMatchObject({ keepPct: 15, real: false });
  });
});
