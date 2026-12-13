import { describe, expect, it } from 'vitest';
import type { PurgeResult } from '@/lib/types';
import { purgeSummary } from './purgeSummary';

// v0.10.2628 — regression: a purge where no table truncated returned
// `tablesPurged: null` and the Danger zone showed a TypeError instead of the
// per-table errors.
describe('purgeSummary', () => {
  it('tablesPurged null: hata listesi gösterilir, çökmez', () => {
    const res = { tablesPurged: null, errors: ['spans: timeout', 'logs: timeout'] } as unknown as PurgeResult;
    expect(purgeSummary(res)).toEqual({ kind: 'err', text: 'Purged 0 table(s) · 2 error(s): spans: timeout; logs: timeout' });
  });
  it('başarılı purge', () => {
    expect(purgeSummary({ tablesPurged: ['spans', 'logs'], skipped: ['x'] }))
      .toEqual({ kind: 'ok', text: 'Purged 2 table(s) · 1 skipped (absent on this install)' });
  });
  it('bütün listeler null ya da gövde boş', () => {
    const res = { tablesPurged: null, skipped: null, errors: null } as unknown as PurgeResult;
    expect(purgeSummary(res)).toEqual({ kind: 'ok', text: 'Purged 0 table(s)' });
    expect(purgeSummary(null)).toEqual({ kind: 'ok', text: 'Purged 0 table(s)' });
  });
});
