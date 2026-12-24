import { describe, it, expect } from 'vitest';
import { childRowsOf, externalCounts, externalRowKey, externalRows } from './externalRows';
import { EXTERNAL_LIST_URL_SPEC, EXTERNAL_OPEN_MAX, parseOpenGroups, toggleOpenGroup } from './externalParams';
import { readUrlParams } from '@/lib/urlSchema';
import type { ExternalGroup, ExternalHost, ExternalHostsPage } from '@/lib/types';

const H = (host: string, calls: number): ExternalHost => ({
  host, callers: 1, callerNames: ['svc-a'], calls, errors: 0, errorRate: 0, avgMs: 1, p99Ms: 1, topLabels: [],
});
const G = (key: string, targets: number, matched = targets): ExternalGroup => ({
  key, caller: key.startsWith('caller:') ? key.slice(7) : undefined, targets, matched, errTargets: 1, callers: 1, callerNames: ['svc-a'],
  calls: 10, errors: 1, errorRate: 10, avgMs: 5, p50Ms: 4, p95Ms: 8, p99Ms: 9,
});
const PAGE: ExternalHostsPage = {
  hosts: [H('svc-a', 100)], groups: [G('caller:svc-a', 7), G('rest', 3, 2)], targets: 10,
  source: 'outbound_summary_1m', bucketSec: 60, scope: 'external',
};

describe('gruplu liste satırları', () => {
  it('tekil satırlar + gruplar; adsız grup etiketi alır; host adı grup adıyla aynıysa anahtar çakışmaz', () => {
    const rows = externalRows(PAGE, 'Diğer');
    expect(rows.map(r => r.host)).toEqual(['svc-a', 'svc-a', 'Diğer']);
    expect(new Set(rows.map(externalRowKey)).size).toBe(3);
    expect(rows[1]).toMatchObject({ calls: 10, errorRate: 10, p99Ms: 9 });
    expect(externalRows(undefined, 'x')).toEqual([]);
    expect(childRowsOf([H('a', 1)])[0].child).toBe(true);
  });
  it('sayım aramada uyanları sayar; düz sayfada host sayısı', () => {
    expect(externalCounts(PAGE)).toEqual({ targets: 10, groups: 2, inGroups: 9 });
    expect(externalCounts({ ...PAGE, groups: undefined, targets: undefined })).toEqual({ targets: 1, groups: 0, inGroups: 0 });
  });
});

describe('URL: view + open', () => {
  it('varsayılan gruplu; list okunur; bozuk değer gruplu', () => {
    const v = (s: string) => readUrlParams(new URLSearchParams(s), EXTERNAL_LIST_URL_SPEC).view;
    expect([v(''), v('view=list'), v('view=x')]).toEqual(['grouped', 'list', 'grouped']);
  });
  it('aç / kapat; tavanda en eski açılan düşer', () => {
    expect(toggleOpenGroup('', 'rest')).toBe('rest');
    expect(toggleOpenGroup('rest,caller:a', 'rest')).toBe('caller:a');
    let v = '';
    for (let i = 0; i <= EXTERNAL_OPEN_MAX; i++) v = toggleOpenGroup(v, `caller:${i}`);
    expect(parseOpenGroups(v)).toHaveLength(EXTERNAL_OPEN_MAX);
    expect(parseOpenGroups(v)[0]).toBe('caller:1');
  });
});
