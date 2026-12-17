// logFilters.compileTable.test.ts — filtre çubuğu FAZ 4 (Logs). Çipler Logs'ta
// log arka ucuna giden TEK sorgu dizgisine derlenir (compileSearch). Yeni çip
// parçalarına geçişten ÖNCE yazıldı: değişmemiş bir çip kümesinin derlenmiş
// araması bayt-bayt aynı kalmalı. Tablo URL'den gelebilen her hap biçimini
// kapsar (ters, kapalı, sabit, varlık, liste, tek öğeli liste, aralık, ters aralık).
import { describe, it, expect } from 'vitest';
import { compileSearch, type LogFilter } from './logFilters';
import { logFilterToPart, partToLogFilter } from '@/pages/logs/logsChips';

const F = (p: Partial<LogFilter> & { key: string }): LogFilter => ({ value: '', negated: false, disabled: false, ...p });

const TABLE: [name: string, filters: LogFilter[], q: string][] = [
  ['boş', [], ''],
  ['yalnız serbest metin', [], 'level:error'],
  ['eşitlik', [F({ key: 'http.status', value: '500' })], ''],
  ['eşit değil', [F({ key: 'service', value: 'a-b', negated: true })], ''],
  ['tırnak ve ters bölü', [F({ key: 'msg', value: 'a "b" \\c' })], ''],
  ['kapalı hap düşer', [F({ key: 'a', value: '1', disabled: true }), F({ key: 'b', value: '2' })], ''],
  ['sabit hap', [F({ key: 'a', value: '1', pinned: true })], 'x'],
  ['var', [F({ key: 'trace.id', exists: true })], ''],
  ['yok', [F({ key: 'trace.id', exists: true, negated: true })], ''],
  ['liste', [F({ key: 'k', values: ['a', 'b'] })], ''],
  ['hiçbiri', [F({ key: 'k', values: ['a', 'b'], negated: true })], ''],
  ['tek öğeli liste', [F({ key: 'k', value: 'z', values: ['a'] })], ''],
  ['en az', [F({ key: 'n', value: '10', op: 'gte' })], ''],
  ['en çok', [F({ key: 'n', value: '10', op: 'lte' })], ''],
  ['ters aralık (URL)', [F({ key: 'n', value: '10', op: 'gte', negated: true })], ''],
  ['OR serbest metin parantezlenir', [F({ key: 'a', value: '1' })], 'x OR y'],
  ['karışık', [F({ key: 'a', value: '1' }), F({ key: 'b', values: ['x', 'y'], negated: true }), F({ key: 'c', exists: true }), F({ key: 'n', value: '5', op: 'lte' })], 'err'],
];

describe('compileSearch tablo pini (FAZ 4 öncesi)', () => {
  it('derlenmiş arama bayt-bayt', () => {
    expect(TABLE.map(([n, f, q]) => `${n} → ${compileSearch(f, q)}`)).toMatchInlineSnapshot(`
      [
        "boş → ",
        "yalnız serbest metin → level:error",
        "eşitlik → http.status:"500"",
        "eşit değil → NOT service:"a-b"",
        "tırnak ve ters bölü → msg:"a \\"b\\" \\\\c"",
        "kapalı hap düşer → b:"2"",
        "sabit hap → a:"1" AND x",
        "var → _exists_:trace.id",
        "yok → NOT _exists_:trace.id",
        "liste → k:("a" OR "b")",
        "hiçbiri → NOT k:("a" OR "b")",
        "tek öğeli liste → k:"a"",
        "en az → n:>="10"",
        "en çok → n:<="10"",
        "ters aralık (URL) → NOT n:>="10"",
        "OR serbest metin parantezlenir → a:"1" AND (x OR y)",
        "karışık → a:"1" AND NOT b:("x" OR "y") AND _exists_:c AND n:<="5" AND err",
      ]
    `);
  });
  // FAZ 4 — çip satırı her hapı FilterPartChip olarak çizer; dokunulmayan hap geri
  // yazılırken AYNI nesne döner, derleme bayt-bayt aynı kalır.
  it('çip modelinden geri yazım: değişmemiş hap aynı nesne, derleme aynı', () => {
    for (const [n, f, q] of TABLE) {
      const back = f.map(x => partToLogFilter(logFilterToPart(x).chip, x));
      back.forEach((b, i) => expect(b, n).toBe(f[i]));
      expect(compileSearch(back, q), n).toBe(compileSearch(f, q));
    }
  });
  it('ters aralık çip modelinde yok → ham çip (sorguda aynen)', () => {
    const f: LogFilter = { key: 'n', value: '10', op: 'gte', negated: true, disabled: false };
    expect(logFilterToPart(f).raw).toEqual({ opText: 'NOT ≥', valueText: '10' });
  });
});
