// filterChipExpr — filtre çubuğu FAZ 3. Tablo güdümlü: 13 FilterExpr işlecinin
// her biri, gidiş-dönüş, kayıplı durumların AÇIK hatası, yazılan > / <,
// alan türüne göre işleç grupları, satır içi yazım ve Kopyala biçimi.
import { describe, it, expect, vi } from 'vitest';
import * as filterChips from './filterChips';
import { FILTER_OPS as EXPR_OPS } from './filterQuery';
import type { FilterExpr } from './types';
import {
  chipToExpr, exprToChip, fieldType, formatInline, negateOp, normalizeArity, opsForField,
  parseExpression, typedCmpToChip, type FilterPartChip,
} from './filterChipExpr';

const ok = (e: FilterExpr) => {
  const r = exprToChip(e);
  if (!r.ok) throw new Error(`beklenmedik ret: ${r.reason}`);
  return r.chip;
};

describe('exprToChip — 13 işlecin her biri', () => {
  const cases: Array<[FilterExpr, FilterPartChip | string]> = [
    [{ k: 'http.method', op: '=', v: ['GET'] }, { key: 'http.method', op: '=', value: 'GET' }],
    [{ k: 'http.method', op: '!=', v: ['GET'] }, { key: 'http.method', op: '!=', value: 'GET' }],
    [{ k: 'http.route', op: 'LIKE', v: ['/api'] }, { key: 'http.route', op: '~', value: '/api' }],
    [{ k: 'http.route', op: 'NOT LIKE', v: ['/api'] }, { key: 'http.route', op: '!~', value: '/api' }],
    [{ k: 'http.method', op: 'IN', v: ['GET', 'POST'] }, { key: 'http.method', op: 'in', values: ['GET', 'POST'] }],
    [{ k: 'http.method', op: 'NOT IN', v: ['GET', 'POST'] }, { key: 'http.method', op: '!in', values: ['GET', 'POST'] }],
    [{ k: 'service.name', op: 'NOT HAS', v: ['svc-a'] }, { key: 'service.name', op: '!has', values: ['svc-a'] }],
    [{ k: 'http.status_code', op: '>=', v: ['500'] }, { key: 'http.status_code', op: '>=', value: '500' }],
    [{ k: 'http.status_code', op: '<=', v: ['499'] }, { key: 'http.status_code', op: '<=', value: '499' }],
    [{ k: 'error.type', op: 'EXISTS', v: [] }, { key: 'error.type', op: 'exists' }],
    [{ k: 'error.type', op: 'NOT EXISTS', v: [] }, { key: 'error.type', op: '!exists' }],
    [{ k: 'duration_ms', op: '>', v: ['500'] }, 'NOT_CONVERTIBLE_CMP'],
    [{ k: 'duration_ms', op: '<', v: ['500'] }, 'NOT_CONVERTIBLE_CMP'],
  ];
  it('tablo 13 işlecin hepsini kapsar', () => {
    expect(new Set(cases.map(c => c[0].op))).toEqual(new Set(EXPR_OPS));
  });
  it.each(cases)('%j', (e, want) => {
    const r = exprToChip(e);
    if (typeof want === 'string') {
      expect(r).toEqual({ ok: false, reason: want, expr: e });
    } else {
      expect(r).toEqual({ ok: true, chip: want });
    }
  });
});

describe('kayıplı durumlar açık ret (sessiz düşürme yok)', () => {
  it.each<[FilterExpr, string]>([
    [{ k: 'a', op: '=', v: ['x', 'y'] }, 'BAD_ARITY'],
    [{ k: 'a', op: '=', v: [] }, 'BAD_ARITY'],
    [{ k: 'a', op: 'LIKE', v: [] }, 'BAD_ARITY'],
    [{ k: 'a', op: 'IN', v: [] }, 'BAD_ARITY'],
    [{ k: 'a', op: 'NOT HAS', v: [] }, 'BAD_ARITY'],
    [{ k: 'a', op: 'EXISTS', v: ['x'] }, 'BAD_ARITY'],
    [{ k: 'a', op: 'BETWEEN' as never, v: ['1'] }, 'UNKNOWN_OP'],
  ])('%j → %s', (e, reason) => {
    const r = exprToChip(e);
    expect(r.ok).toBe(false);
    if (!r.ok) { expect(r.reason).toBe(reason); expect(r.expr).toBe(e); }
  });
});

describe('gidiş-dönüş: chipToExpr(exprToChip(e)) ≡ e', () => {
  const valid: FilterExpr[] = [
    { k: 'http.method', op: '=', v: ['GET'] },
    { k: 'http.method', op: '!=', v: [''] },
    { k: 'http.route', op: 'LIKE', v: ['/a b'] },
    { k: 'http.route', op: 'NOT LIKE', v: ['x'] },
    { k: 'http.method', op: 'IN', v: ['GET'] }, // tek değerli IN kayıpsız kalır
    { k: 'http.method', op: 'IN', v: ['GET', 'POST', 'A,B'] }, // virgüllü değer dizi olarak kayıpsız
    { k: 'http.method', op: 'NOT IN', v: ['GET', 'POST'] },
    { k: 'service.name', op: 'NOT HAS', v: ['a', 'b'] },
    { k: 'http.status_code', op: '>=', v: ['500'] },
    { k: 'duration_ms', op: '<=', v: ['12.5'] },
    { k: 'error.type', op: 'EXISTS', v: [] },
    { k: 'error.type', op: 'NOT EXISTS', v: [] },
    { k: 'weird key (x)=', op: '=', v: ['v'] }, // KEY_RE dışı anahtar
    { k: 'db_stmt_hash', op: '=', v: ['12345678901234567890'] },
  ];
  it.each(valid)('%j', e => {
    expect(chipToExpr(ok(e))).toEqual(e);
  });
  it('eski URL biçimi: decode edilmiş filters dizisi bayt bayt geri yazılır', () => {
    const url = JSON.stringify(valid);
    const back = (JSON.parse(url) as FilterExpr[]).map(e => chipToExpr(ok(e)));
    expect(JSON.stringify(back)).toBe(url);
  });
});

describe('chipToExpr toplam (ailenin 11 işleci)', () => {
  it.each<[FilterPartChip, FilterExpr]>([
    [{ key: 'k', op: '=', value: 'v' }, { k: 'k', op: '=', v: ['v'] }],
    [{ key: 'k', op: '!=', value: 'v' }, { k: 'k', op: '!=', v: ['v'] }],
    [{ key: 'k', op: '~', value: 'v' }, { k: 'k', op: 'LIKE', v: ['v'] }],
    [{ key: 'k', op: '!~', value: 'v' }, { k: 'k', op: 'NOT LIKE', v: ['v'] }],
    [{ key: 'k', op: '>=', value: '1' }, { k: 'k', op: '>=', v: ['1'] }],
    [{ key: 'k', op: '<=', value: '1' }, { k: 'k', op: '<=', v: ['1'] }],
    [{ key: 'k', op: 'in', values: ['a', 'b'] }, { k: 'k', op: 'IN', v: ['a', 'b'] }],
    [{ key: 'k', op: '!in', values: ['a'] }, { k: 'k', op: 'NOT IN', v: ['a'] }],
    [{ key: 'k', op: '!has', values: ['a'] }, { k: 'k', op: 'NOT HAS', v: ['a'] }],
    [{ key: 'k', op: 'exists' }, { k: 'k', op: 'EXISTS', v: [] }],
    [{ key: 'k', op: '!exists', value: 'stale' }, { k: 'k', op: 'NOT EXISTS', v: [] }],
  ])('%j', (c, e) => expect(chipToExpr(c)).toEqual(e));
  it('pinned / disabled ifadeye girmez', () => {
    expect(chipToExpr({ key: 'k', op: '=', value: 'v', pinned: true, disabled: true })).toEqual({ k: 'k', op: '=', v: ['v'] });
  });
});

describe('yazılan > / < (karar 7)', () => {
  it.each<[string, '>' | '<', string, FilterPartChip | null]>([
    ['http.status_code', '>', '499', { key: 'http.status_code', op: '>=', value: '500' }],
    ['http.status_code', '<', '500', { key: 'http.status_code', op: '<=', value: '499' }],
    ['span.http.status_code', '>', '0', { key: 'span.http.status_code', op: '>=', value: '1' }],
    ['duration_ms', '>', '500', null], // kayan noktalı kolon (duration / 1e6)
    ['http.route', '>', '5', null], // metin alan
    ['http.status_code', '>', '499.5', null], // ondalık değer
  ])('%s %s %s', (k, op, v, want) => {
    const r = typedCmpToChip(k, op, v);
    if (want) expect(r).toEqual({ ok: true, chip: want });
    else expect(r).toEqual({ ok: false, reason: 'NOT_CONVERTIBLE_CMP' });
  });
});

describe('parseExpression — satır içi yazım ("field=value")', () => {
  it.each<[string, ReturnType<typeof parseExpression>]>([
    ['http.status_code=500', { kind: 'ok', chip: { key: 'http.status_code', op: '=', value: '500' } }],
    ['http.route=/x?a=b', { kind: 'ok', chip: { key: 'http.route', op: '=', value: '/x?a=b' } }],
    ['status_code != ok', { kind: 'ok', chip: { key: 'status_code', op: '!=', value: 'ok' } }],
    ['http.method in GET,POST', { kind: 'ok', chip: { key: 'http.method', op: 'in', values: ['GET', 'POST'] } }],
    ['http.method in GET', { kind: 'ok', chip: { key: 'http.method', op: '=', value: 'GET' } }], // karar 8
    ['http.method not in GET,POST', { kind: 'ok', chip: { key: 'http.method', op: '!in', values: ['GET', 'POST'] } }],
    ['service.name not has a,b', { kind: 'ok', chip: { key: 'service.name', op: '!has', values: ['a', 'b'] } }],
    ['error.type exists', { kind: 'ok', chip: { key: 'error.type', op: 'exists' } }],
    ['error.type not exists', { kind: 'ok', chip: { key: 'error.type', op: '!exists' } }],
    ['http.route ~ /orders', { kind: 'ok', chip: { key: 'http.route', op: '~', value: '/orders' } }],
    ['http.route !~ /orders', { kind: 'ok', chip: { key: 'http.route', op: '!~', value: '/orders' } }],
    ['duration_ms>=500', { kind: 'ok', chip: { key: 'duration_ms', op: '>=', value: '500' } }],
    ['duration_ms<=500', { kind: 'ok', chip: { key: 'duration_ms', op: '<=', value: '500' } }],
    ['http.status_code > 499', { kind: 'converted', chip: { key: 'http.status_code', op: '>=', value: '500' }, from: '>' }],
    ['http.status_code<500', { kind: 'converted', chip: { key: 'http.status_code', op: '<=', value: '499' }, from: '<' }],
    ['duration_ms > 500', { kind: 'error', reason: 'NOT_CONVERTIBLE_CMP', op: '>' }],
    ['http.route', null],
    ['', null],
  ])('%s', (text, want) => expect(parseExpression(text)).toEqual(want));
});

describe('alan türü ve işleç grupları (karar 6 / 7)', () => {
  it('tür tablosu', () => {
    expect(fieldType('duration_ms')).toBe('number');
    expect(fieldType('http.status_code')).toBe('number');
    expect(fieldType('kind')).toBe('set');
    expect(fieldType('status_code')).toBe('set');
    expect(fieldType('http.route')).toBe('text');
    expect(fieldType('anything.unknown')).toBe('text');
  });
  it('metin: eşit grubu + içerir/içermez + var/yok; en az/en çok yok', () => {
    expect(opsForField('http.route')).toEqual([['=', '!=', 'in', '!in'], ['~', '!~'], ['exists', '!exists']]);
  });
  it('sayı: içerir yok, en az/en çok var; her span\'de dolu süre alanında var/yok gizli', () => {
    expect(opsForField('http.status_code')).toEqual([['=', '!=', 'in', '!in'], ['>=', '<='], ['exists', '!exists']]);
    expect(opsForField('duration_ms')).toEqual([['=', '!=', 'in', '!in'], ['>=', '<=']]);
  });
  it('küme: yalnız eşit grubu (kind her span\'de dolu → var/yok gizli)', () => {
    expect(opsForField('kind')).toEqual([['=', '!=', 'in', '!in']]);
  });
  it('mevcut işleç her zaman listede (metin alanda ≥, !has, gizli var)', () => {
    expect(opsForField('http.route', '>=').flat()).toContain('>=');
    expect(opsForField('service.name', '!has').at(-1)).toEqual(['!has']);
    expect(opsForField('kind', 'exists').flat()).toContain('exists');
    expect(opsForField('http.route').flat()).not.toContain('!has');
  });
});

describe('normalizeArity (karar 8) ve negateOp', () => {
  it.each<[string, number, string]>([
    ['=', 2, 'in'], ['!=', 3, '!in'], ['in', 1, '='], ['!in', 1, '!='],
    ['=', 1, '='], ['in', 2, 'in'], ['~', 2, '~'], ['!has', 1, '!has'], ['in', 0, 'in'],
  ])('%s × %i → %s', (op, n, want) => expect(normalizeArity(op as never, n)).toBe(want));
  it('ters: = ↔ ≠, ~ ↔ !~, var ↔ yok, in ↔ !in; ≥ ≤ !has ters çevrilmez', () => {
    expect([negateOp('='), negateOp('!='), negateOp('~'), negateOp('!~')]).toEqual(['!=', '=', '!~', '~']);
    expect([negateOp('exists'), negateOp('!exists'), negateOp('in'), negateOp('!in')]).toEqual(['!exists', 'exists', '!in', 'in']);
    expect([negateOp('>='), negateOp('<='), negateOp('!has')]).toEqual([null, null, null]);
  });
});

describe('formatInline — Kopyala biçimi ↔ parseInlineFilter', () => {
  it.each<FilterPartChip>([
    { key: 'http.method', op: '=', value: 'GET' },
    { key: 'http.method', op: '!=', value: 'GET' },
    { key: 'http.route', op: '~', value: '/orders' },
    { key: 'http.route', op: '!~', value: '/orders' },
    { key: 'http.status_code', op: '>=', value: '500' },
    { key: 'http.status_code', op: '<=', value: '499' },
    { key: 'http.method', op: 'in', values: ['GET', 'POST'] },
    { key: 'http.method', op: '!in', values: ['GET', 'POST'] },
    { key: 'service.name', op: '!has', values: ['a', 'b'] },
    { key: 'error.type', op: 'exists' },
    { key: 'error.type', op: '!exists' },
  ])('%j geri okunur', c => {
    const f = formatInline(c);
    expect(f.exact).toBe(true);
    expect(parseExpression(f.text)).toMatchObject({ kind: 'ok' });
  });
  it('geri okunamayanlar exact=false (anahtarda boşluk, IN değerinde virgül)', () => {
    expect(formatInline({ key: 'a b', op: '=', value: 'v' }).exact).toBe(false);
    expect(formatInline({ key: 'k', op: 'in', values: ['A,B', 'C'] }).exact).toBe(false);
  });
  it('formatChip çağrılmaz (KEY_RE dışı anahtarda fırlatırdı)', () => {
    const spy = vi.spyOn(filterChips, 'formatChip');
    expect(() => formatInline({ key: 'weird key (x)', op: '=', value: 'v' })).not.toThrow();
    expect(spy).not.toHaveBeenCalled();
    spy.mockRestore();
  });
});
