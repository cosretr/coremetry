import { describe, expect, it } from 'vitest';
import type { PurgeResult } from '@/lib/types';
import { groupPurgeErrors, purgeSummary } from './purgeSummary';

// v0.10.2628 — regression: a purge where no table truncated returned
// `tablesPurged: null` and the Danger zone showed a TypeError instead of the
// per-table errors.
describe('purgeSummary', () => {
  it('tablesPurged null: hata listesi gösterilir, çökmez', () => {
    const res = { tablesPurged: null, errors: ['spans: timeout', 'logs: timeout'] } as unknown as PurgeResult;
    expect(purgeSummary(res)).toEqual({ kind: 'err', text: 'Purged 0 table(s) · 2 error(s): spans, logs: timeout' });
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

  // v0.10.2631 — operator-reported: one ClickHouse fault was printed once per
  // table (72 times) with a full ATTACH TABLE dump. The server now stops and
  // sends one reason; the summary shows it once.
  it('purge durduruldu: tek neden + denenmeyen tablo sayısı', () => {
    const res: PurgeResult = {
      tablesPurged: [],
      skipped: ['operation_group_summary_5m'],
      aborted: 'this ClickHouse node cannot run ON CLUSTER DDL: its startup DDL worker did not start because table otherapp.events_full failed to load (Code: 33).',
      notAttempted: ['spans', 'logs', 'metric_points'],
    };
    const got = purgeSummary(res);
    expect(got.kind).toBe('err');
    expect(got.text).toBe(
      'Purged 0 table(s) · 1 skipped (absent on this install) · Purge stopped: this ClickHouse node cannot run ON CLUSTER DDL: ' +
        'its startup DDL worker did not start because table otherapp.events_full failed to load (Code: 33). 3 table(s) were not attempted.',
    );
  });
});

describe('groupPurgeErrors', () => {
  it('aynı nedenli tablolar tek satırda, ilk görülme sırasıyla', () => {
    expect(groupPurgeErrors(['spans: timeout', 'logs: no cluster', 'metric_points: timeout']))
      .toEqual(['spans, metric_points: timeout', 'logs: no cluster']);
  });
  it('beşten fazla tablo: ilk beşi + kalan sayısı', () => {
    const errors = ['a', 'b', 'c', 'd', 'e', 'f', 'g'].map((t) => `${t}: boom`);
    expect(groupPurgeErrors(errors)).toEqual(['a, b, c, d, e (+2 more): boom']);
  });
  it('tablo öneki olmayan satır aynen kalır; boş liste boş döner', () => {
    expect(groupPurgeErrors(['something failed'])).toEqual(['something failed']);
    expect(groupPurgeErrors([])).toEqual([]);
  });
});
