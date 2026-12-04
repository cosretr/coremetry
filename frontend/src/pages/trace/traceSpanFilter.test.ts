// v0.10.2555 — trace içi span süzgecinin saf mantığı (tablo güdümlü).
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import type { SpanRow } from '@/lib/types';
import {
  intersectOnly, slowThresholdNs, spanFilterActive, spanFilterFlagsCodec, spanFilterMatchIds, spanFilterTextCodec,
  spanMatchesQuery, stepMatch, withAncestors,
} from './traceSpanFilter';

const sp = (id: string, parent: string, durMs: number, extra: Partial<SpanRow> = {}): SpanRow => ({
  traceId: 't', spanId: id, parentSpanId: parent, name: `op-${id}`, kind: 'internal', serviceName: 'orders', hostName: '',
  startTime: 1_000_000, endTime: 1_000_000 + durMs * 1e6, durationMs: durMs, statusCode: 'unset', statusMessage: '',
  attributes: {}, resourceAttributes: {}, events: null, scopeName: '', ...extra,
});

// kök → a → (b, c) ; kök → d ; on span (süre 1..10 ms), e hatalı
const SPANS: SpanRow[] = [
  sp('root', '', 10),
  sp('a', 'root', 9, { serviceName: 'payments' }),
  sp('b', 'a', 1, { attributes: { 'db.system': 'postgresql', 'db.statement': 'SELECT 1' } }),
  sp('c', 'a', 2, { attributes: { 'db.system': 'postgresql' } }),
  sp('d', 'root', 3),
  sp('e', 'd', 4, { statusCode: 'error' }),
  sp('f', 'd', 5, { resourceAttributes: { 'k8s.pod.name': 'orders-7d9f-xk2' } }),
  sp('g', 'd', 6),
  sp('h', 'd', 7),
  sp('i', 'd', 8),
];
const ids = (s: Set<string> | undefined) => (s ? [...s].sort() : undefined);

describe('eşleşme', () => {
  it('metin: ad, servis, öznitelik değeri, kategori, pod', () => {
    expect(spanMatchesQuery(SPANS[1], 'payments')).toBe(true);
    expect(spanMatchesQuery(SPANS[2], 'select 1')).toBe(true);
    expect(spanMatchesQuery(SPANS[3], 'db')).toBe(true);
    expect(spanMatchesQuery(SPANS[6], 'xk2')).toBe(true);
    expect(spanMatchesQuery(SPANS[4], 'payments')).toBe(false);
  });

  it.each([
    ['boş süzgeç: undefined', { q: '  ', errors: false, slow: false }, undefined],
    ['metin', { q: 'DB', errors: false, slow: false }, ['b', 'c']],
    ['hatalar', { q: '', errors: true, slow: false }, ['e']],
    ['yavaşlar: en uzun %10 (p90 eşiği 10 ms)', { q: '', errors: false, slow: true }, ['root']],
    ['koşullar VE: metin + hata, kesişim boş', { q: 'db', errors: true, slow: false }, []],
  ] as const)('%s', (_n, f, want) => {
    expect(ids(spanFilterMatchIds(SPANS, f))).toEqual(want);
  });

  it('yavaş eşiği: az span\'de yok, süzgeç hiçbir şeyi elemez', () => {
    expect(slowThresholdNs(SPANS.slice(0, 9))).toBeNull();
    expect(slowThresholdNs(SPANS)).toBe(10e6);
    expect(spanFilterMatchIds(SPANS.slice(0, 3), { q: '', errors: false, slow: true })!.size).toBe(3);
    expect(spanFilterActive({ q: '', errors: false, slow: false })).toBe(false);
    expect(spanFilterMatchIds(null, { q: 'x', errors: false, slow: false })).toBeUndefined();
  });
});

describe('yalnız eşleşenler', () => {
  it('eşleşenler atalarıyla; döngülü ebeveyn takılmaz', () => {
    expect(ids(withAncestors(new Set(['b', 'e']), SPANS))).toEqual(['a', 'b', 'd', 'e', 'root']);
    const loop = [sp('x', 'y', 1), sp('y', 'x', 1)];
    expect(ids(withAncestors(new Set(['x']), loop))).toEqual(['x', 'y']);
    // ebeveyni yüklü olmayan span (yetim) kendi başına kalır
    expect(ids(withAncestors(new Set(['z']), [sp('z', 'yok', 1)]))).toEqual(['z']);
  });
  it('iki küme: kesişim; tek küme: kendisi', () => {
    const a = new Set(['root', 'a', 'b']);
    expect(intersectOnly(a, undefined)).toBe(a);
    expect(intersectOnly(undefined, a)).toBe(a);
    expect(ids(intersectOnly(a, new Set(['root', 'a', 'd'])))).toEqual(['a', 'root']);
    expect(intersectOnly(undefined, undefined)).toBeUndefined();
  });
});

describe('gezinme', () => {
  it.each([
    [['a', 'b', 'c'], null, 1, 'a'],
    [['a', 'b', 'c'], null, -1, 'c'],
    [['a', 'b', 'c'], 'a', 1, 'b'],
    [['a', 'b', 'c'], 'c', 1, 'a'],
    [['a', 'b', 'c'], 'a', -1, 'c'],
    [['a', 'b', 'c'], 'zz', 1, 'a'],
    [[], 'a', 1, null],
  ] as const)('%j / %s / %s → %s', (order, cur, dir, want) => {
    expect(stepMatch(order, cur, dir)).toBe(want);
  });
});

describe('adres', () => {
  it('metin: kırpılır, boş ve aşırı uzun düşer', () => {
    expect(spanFilterTextCodec.decode(null)).toBe('');
    expect(spanFilterTextCodec.decode('  db.system ')).toBe('db.system');
    expect(spanFilterTextCodec.decode('x'.repeat(201))).toBe('');
    expect(spanFilterTextCodec.encode('')).toBe('');
    expect(spanFilterTextCodec.encode('SELECT 1')).toBe('SELECT 1');
  });
  it('bayraklar: sabit sıra, geçersiz değer varsayılana', () => {
    expect(spanFilterFlagsCodec.decode('eso')).toEqual({ errors: true, slow: true, only: true });
    expect(spanFilterFlagsCodec.decode('o')).toEqual({ errors: false, slow: false, only: true });
    for (const bad of [null, '', 'oe', 'x', 'ee']) {
      expect(spanFilterFlagsCodec.decode(bad)).toEqual({ errors: false, slow: false, only: false });
    }
    expect(spanFilterFlagsCodec.encode({ errors: true, slow: false, only: true })).toBe('eo');
    expect(spanFilterFlagsCodec.encode({ errors: false, slow: false, only: false })).toBe('');
  });
});

describe('Trace.tsx kaynak pini', () => {
  const src = readFileSync(resolve(__dirname, '..', 'Trace.tsx'), 'utf8');
  it('tek eşleştirici; yalnız-kümeleri kesişir; durum adreste', () => {
    expect(src).not.toContain('function spanMatchesQuery');
    expect(src).toContain('spanFilterMatchIds(spans, { q: spanFilter, errors: fltFlags.errors, slow: fltFlags.slow })');
    expect(src).toContain('intersectOnly(critView.onlyIds, matchOnlyIds)');
    expect(src).toContain("url.searchParams.set('sf', sf);");
    expect(src).toContain("url.searchParams.set('sfk', sfk);");
    expect(src).toContain('onlyIds={critOnlyIds}');
  });
});
