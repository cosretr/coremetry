import { describe, it, expect } from 'vitest';
import { countTile, coverageNote, emptyState, partsLimitTone, partsTile, type CHTotals } from './healthTiles';

const ok = (value: number) => ({ value, measured: true });
const bad = { value: 0, measured: false, error: 'query_log kapalı' };
const totals = (over: Partial<CHTotals>): CHTotals => ({
  slowQueries: ok(0), merges: ok(0), maxParts: ok(0), replicationLag: ok(0), mutations: ok(0), ...over,
});

describe('healthTiles', () => {
  it('ton her basamağa ulaşır: yarısı warn, sınır err', () => {
    expect(partsLimitTone(499, 1000, 3000)).toBe('');
    expect(partsLimitTone(500, 1000, 3000)).toBe('warn');
    expect(partsLimitTone(1000, 1000, 3000)).toBe('err');
    expect(partsLimitTone(1500, 0, 3000)).toBe('warn');
    expect(partsLimitTone(5000)).toBe('');
  });
  it('okunamayan sayı 0 değil ölçülemedi', () => {
    expect(countTile(bad, 'x')).toMatchObject({ value: 'ölçülemedi', sub: 'query_log kapalı' });
    expect(countTile(ok(0), '>500ms')).toMatchObject({ value: '0', sub: '>500ms', cls: '' });
    expect(countTile(undefined, 'x').value).toBe('—');
    expect(countTile(ok(3), 'x', 0).cls).toBe('warn');
  });
  it('parça kutusu yeri ve gerçek sınırı yazar', () => {
    expect(partsTile(totals({ maxParts: ok(640), maxPartsAt: 'spans_local · 2026-12-26', partsDelay: 1000, partsThrow: 3000 })))
      .toMatchObject({ value: '640', cls: 'warn' });
    expect(partsTile(totals({ maxParts: ok(640) })).sub).toBe('sınır okunamadı');
    expect(partsTile(totals({ maxParts: bad })).value).toBe('ölçülemedi');
  });
  it('eksik sunucu ve boş/okunamadı ayrımı', () => {
    expect(coverageNote(totals({ nodes: 4, nodesAnswered: 3 }))).toContain('4 sunucudan 3');
    expect(coverageNote(totals({ nodes: 4, nodesAnswered: 4 }))).toBe('');
    expect(coverageNote(totals({ nodesError: 'zaman aşımı' }))).toContain('Sunucu listesi okunamadı');
    expect(emptyState(bad, 'yok').kind).toBe('error');
    expect(emptyState(ok(0), 'yok')).toEqual({ kind: 'empty', message: 'yok' });
  });
});
