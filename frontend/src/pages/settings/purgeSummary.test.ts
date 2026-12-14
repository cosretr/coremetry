import { describe, expect, it } from 'vitest';
import type { PurgeResult, PurgeStatus } from '@/lib/types';
import { groupPurgeErrors, purgeStatusMessage, purgeSummary } from './purgeSummary';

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

// v0.10.2632 — operator-reported: the purge answered "gateway timeout" and the
// result was lost with the request. The Danger zone now shows a status read.
describe('purgeStatusMessage', () => {
  const fmt = (ns: number) => `T${ns}`;
  it('hiç koşmadı ya da durum yok: gösterilecek bir şey yok', () => {
    expect(purgeStatusMessage(null, fmt)).toBeNull();
    expect(purgeStatusMessage({ state: 'idle', done: 0, total: 0 }, fmt)).toBeNull();
  });
  it('koşuyor: ilerleme, başlangıç ve başlatan', () => {
    const st: PurgeStatus = { state: 'running', startedAt: 5, by: 'admin@example.test', done: 3, total: 10 };
    expect(purgeStatusMessage(st, fmt)).toEqual({
      kind: 'ok',
      text: 'Purge running — 3 / 10 tables (started T5 by admin@example.test). It continues if you leave this page.',
    });
  });
  it('koşuyor ama ilk adım henüz gelmedi: ilerleme yazılmaz', () => {
    expect(purgeStatusMessage({ state: 'running', done: 0, total: 0 }, fmt)?.text)
      .toBe('Purge running (started). It continues if you leave this page.');
  });
  it('bitti: son koşunun özeti, hatalıysa hata tonunda', () => {
    const ok: PurgeStatus = { state: 'done', finishedAt: 9, done: 2, total: 2, result: { tablesPurged: ['a', 'b'] } };
    expect(purgeStatusMessage(ok, fmt)).toEqual({ kind: 'ok', text: 'Last purge finished T9 — Purged 2 table(s)' });
    const bad: PurgeStatus = { state: 'done', finishedAt: 9, done: 2, total: 2, result: { tablesPurged: ['a'], errors: ['b: boom'] } };
    expect(purgeStatusMessage(bad, fmt)).toEqual({ kind: 'err', text: 'Last purge finished T9 — Purged 1 table(s) · 1 error(s): b: boom' });
  });
  it('yarıda kaldı: açıkça söylenir', () => {
    const got = purgeStatusMessage({ state: 'interrupted', done: 4, total: 10 }, fmt);
    expect(got?.kind).toBe('err');
    expect(got?.text).toContain('after 4 / 10 tables');
  });
});
