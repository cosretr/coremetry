// filterDraft — filtre çubuğu FAZ 3 (karar 5 "B"): taslak / uygulanmış modeli.
import { describe, it, expect } from 'vitest';
import type { FilterExpr } from '@/lib/types';
import {
  EMPTY_BASIC, appliedFilters, fromApplied, mergeRowValue, netEqual, patchBasic, pendingMarks,
  removeChipAt, restoreChip, upsertChip, withEnabledFilters,
} from './filterDraft';

const GET: FilterExpr = { k: 'http.method', op: '=', v: ['GET'] };
const ERR: FilterExpr = { k: 'status_code', op: '=', v: ['error'] };
const GT: FilterExpr = { k: 'duration_ms', op: '>', v: ['500'] }; // ham (çevrilemeyen) çip
const BASIC = { ...EMPTY_BASIC, service: 'svc-a' };

describe('fromApplied / appliedFilters', () => {
  it('açılışta taslak = uygulanmış; ifadeler AYNI nesne (bayt bayt)', () => {
    const s = fromApplied(BASIC, [GET, GT]);
    expect(netEqual(s, BASIC, [GET, GT])).toBe(true);
    expect(appliedFilters(s)[0]).toBe(GET);
    expect(appliedFilters(s)[1]).toBe(GT); // ham çip düşmez, aynen uygulanır
  });
  it('devre dışı çip uygulanmış duruma yazılmaz', () => {
    const s = fromApplied(BASIC, [GET, ERR]);
    s.chips[0] = { ...s.chips[0], disabled: true };
    expect(appliedFilters(s)).toEqual([ERR]);
  });
});

describe('netEqual — Ara yalnız net değişiklikte istek gönderir', () => {
  it('temel alan değişince eşit değil; geri alınca yine eşit', () => {
    const s = fromApplied(BASIC, [GET]);
    const d = patchBasic(s, { hasError: true });
    expect(netEqual(d, BASIC, [GET])).toBe(false);
    expect(netEqual(patchBasic(d, { hasError: false }), BASIC, [GET])).toBe(true);
  });
  it('çip sırası önemsiz; kaldır + geri al net değişiklik değil (senaryo d: 0 tur)', () => {
    const s = fromApplied(BASIC, [GET, ERR]);
    const { state, removed } = removeChipAt(s, 0);
    expect(netEqual(state, BASIC, [GET, ERR])).toBe(false);
    const back = restoreChip(state, removed!);
    expect(back.chips.map(c => c.expr)).toEqual([GET, ERR]); // aynı konum
    expect(netEqual(back, BASIC, [GET, ERR])).toBe(true);
    expect(netEqual({ ...s, chips: [...s.chips].reverse() }, BASIC, [GET, ERR])).toBe(true);
  });
  it('requireServices karşılaştırılır', () => {
    const b = { ...BASIC, requireServices: ['a'] };
    expect(netEqual(fromApplied(BASIC, []), b, [])).toBe(false);
  });
});

describe('pendingMarks', () => {
  it('değişen yuva ve çip işaretli; değişmeyen değil', () => {
    const s = fromApplied(BASIC, [GET]);
    const d = upsertChip(patchBasic(s, { minMs: '500', op: 'GET /x' }), ERR);
    const m = pendingMarks(d, BASIC, [GET]);
    expect(m).toMatchObject({ service: false, operation: true, duration: true, hasError: false, rootOnly: false });
    expect(m.chips).toEqual([false, true]);
  });
  it('devre dışı bırakılan uygulanmış çip bekleyen', () => {
    const s = fromApplied(BASIC, [GET]);
    s.chips[0] = { ...s.chips[0], disabled: true };
    expect(pendingMarks(s, BASIC, [GET]).chips).toEqual([true]);
  });
});

describe('upsertChip / mergeRowValue / withEnabledFilters', () => {
  it('aynı anahtar + işleç günceller (bayrak kalır), farklıysa ekler', () => {
    const s = fromApplied(BASIC, [GET]);
    s.chips[0] = { ...s.chips[0], pinned: true };
    const u = upsertChip(s, { k: 'http.method', op: '=', v: ['POST'] });
    expect(u.chips).toEqual([{ expr: { k: 'http.method', op: '=', v: ['POST'] }, pinned: true }]);
    expect(upsertChip(s, { k: 'http.method', op: '!=', v: ['POST'] }).chips).toHaveLength(2);
  });
  it('satırdan: = çipine değer eklenir, çip IN olur; aynı değer ikinci kez eklenmez', () => {
    const s = mergeRowValue(fromApplied(BASIC, [GET]), 'http.method', 'POST');
    expect(s.chips[0].expr).toEqual({ k: 'http.method', op: 'IN', v: ['GET', 'POST'] });
    expect(mergeRowValue(s, 'http.method', 'POST')).toBe(s);
    expect(mergeRowValue(fromApplied(BASIC, []), 'kind', 'server').chips[0].expr).toEqual({ k: 'kind', op: '=', v: ['server'] });
  });
  it('sütun süzgeci listeyi yeniden yazar; bayraklar ve devre dışılar korunur', () => {
    const s = fromApplied(BASIC, [GET, ERR]);
    s.chips[0] = { ...s.chips[0], pinned: true };
    s.chips[1] = { ...s.chips[1], disabled: true };
    const n = withEnabledFilters(s, [GET, { k: 'kind', op: '=', v: ['server'] }]);
    expect(n.chips).toEqual([
      { expr: GET, pinned: true },
      { expr: { k: 'kind', op: '=', v: ['server'] } },
      { expr: ERR, disabled: true },
    ]);
  });
});
