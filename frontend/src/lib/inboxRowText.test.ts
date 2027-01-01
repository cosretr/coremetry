import { describe, it, expect } from 'vitest';
import type { InboxItem } from './types';
import { rowSentence, inboxKindLabel, inboxCountSentence, inboxHeading, oldRowsSentence } from './inboxRowText';

const base = {
  source: 's', priority: 'P1' as const, priorityReason: 'r', severity: 'critical', service: 'svc',
  startedAt: 1, lastSeen: 2, status: 'open',
};
const SENT = 'couchbase orders (cb-node-1) veritabanında hata oranı %100.0 (eşik %5), 3 çağıran servis etkilendi';

describe('inboxRowText', () => {
  it('rowSentence: yaşam döngüsü eki kırpılır', () => {
    expect(rowSentence(`${SENT} · auto-resolved: source silent`)).toBe(SENT);
    expect(rowSentence(`${SENT} · resolved: system excluded (db-health)`)).toBe(SENT);
    expect(rowSentence(`${SENT} · merged into svc-slowdown:orders-api`)).toBe(SENT); // v0.10.2163
    expect(rowSentence(undefined)).toBe('');
  });
});

describe('inboxKindLabel (v0.10.2121, Tür kolonu)', () => {
  it.each([
    ['problem', 'Kural'], ['exception', 'Hata'], ['httperror', 'HTTP hatası'],
    ['anomaly', 'Sinyal'], ['incident', 'Incident'], ['yeni', 'Kaynak X'],
  ])('%s → %s', (kind, want) => {
    expect(inboxKindLabel({ kind, source: 'Kaynak X' } as Pick<InboxItem, 'kind' | 'source'>)).toBe(want);
  });
});

describe('inboxCountSentence (v0.10.2122, S2 üst sayım cümlesi)', () => {
  const now = 1_800_000_000e9;
  const DAY = 86_400e9;
  it('sayılar + en eski', () => {
    expect(inboxCountSentence({ P1: 3, P2: 10, P3: 24, exception: 30 }, now - 4 * DAY - 3600e9, now))
      .toBe('37 açık problem: 3 P1, 10 P2, 24 P3. En eskisi 4 gündür açık.');
  });
  it('en eski bilinmiyorsa yalnız sayılar', () => {
    expect(inboxCountSentence({ P1: 1 }, 0, now)).toBe('1 açık problem: 1 P1, 0 P2, 0 P3.');
    expect(inboxCountSentence({ P1: 1 }, undefined, now)).toBe('1 açık problem: 1 P1, 0 P2, 0 P3.');
  });
  it('boş küme ve sayısız yanıt', () => {
    expect(inboxCountSentence({ P1: 0, P2: 0, P3: 0 }, now - DAY, now)).toBe('Açık problem yok.');
    expect(inboxCountSentence(undefined, now - DAY, now)).toBeNull();
  });
  it('binlik ayıraç', () => {
    expect(inboxCountSentence({ P1: 1000, P2: 234, P3: 0 }, 0, now)).toBe('1.234 açık problem: 1.000 P1, 234 P2, 0 P3.');
  });
});

describe('inboxHeading — liste başlığı ekrandaki satırları sayar', () => {
  it.each([
    ['open', 4, 1, '4 açık problem, 1 tanesi acil', '4 open problems, 1 urgent'],
    ['open', 1, 1, '1 açık problem, acil', '1 open problem, urgent'],
    ['open', 3, 3, '3 açık problem, hepsi acil', '3 open problems, all urgent'],
    ['open', 1234, 0, '1.234 açık problem', '1,234 open problems'],
    ['open', 0, 0, 'Açık problem yok', 'No open problems'],
    ['closed', 2, 1, '2 kapanan problem', '2 closed problems'],
    ['ignored', 1, 0, '1 susturulan kayıt', '1 muted item'],
    ['all', 7, 2, '7 problem', '7 problems'],
    ['closed', 0, 0, '', ''],
  ])('%s %d/%d', (view, n, urgent, tr, en) => {
    expect(inboxHeading(view, n, urgent, 'tr')).toBe(tr);
    expect(inboxHeading(view, n, urgent, 'en')).toBe(en);
  });
});

describe('yeni Problem motorunun türü ve gizlenen eski satırlar', () => {
  const pm = { ...base, id: 'problem:pm:a', kind: 'problem', title: 'orders servisinde hata oranı arttı',
    description: 'orders servisinde hata oranı arttı\nKök neden: orders-db', problem: { id: 'pm:a', ruleId: 'pm:error', metric: 'error_rate', value: 8, threshold: 1 } } as unknown as InboxItem;
  it('tür Problem', () => { expect(inboxKindLabel(pm)).toBe('Problem'); });
  it.each([
    [undefined, false, null], [{ engineOldHidden: 3 }, false, null], [{ engineOn: true, engineOldHidden: 0 }, false, null],
    [{ engineOn: true, engineOldHidden: 1234 }, false, 'Eski motorun 1.234 satırı gizli.'],
    [{ engineOn: true, engineOldHidden: -1 }, false, 'Eski motorun satırları gizli.'],
    [{ engineOn: true, engineOldHidden: 0 }, true, 'Eski motorun satırları da listede.'],
  ] as const)('oldRowsSentence(%j, %s)', (d, shown, want) => {
    expect(oldRowsSentence(d, shown)).toBe(want);
  });
});
