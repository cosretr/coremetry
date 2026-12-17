// rowFilterActions — sonuç satırından süzgeç ekleme (filtre çubuğu FAZ 3).
import { describe, it, expect } from 'vitest';
import type { TraceRow } from '@/lib/types';
import { EMPTY_BASIC, fromApplied } from './filterDraft';
import { applyRowAction, cellFilter } from './rowFilterActions';

const ROW = {
  traceId: 't1', rootName: 'GET /orders', serviceName: 'svc-a', hasError: true,
  extras: { 'http.method': 'GET', 'k8s.pod.name': '' },
} as unknown as TraceRow;
const EMPTY = fromApplied(EMPTY_BASIC, []);

describe('cellFilter', () => {
  it('servis: = yuvaya, ≠ service.name çipi', () => {
    const c = cellFilter('service', ROW, EMPTY)!;
    expect(c.value).toBe('svc-a');
    expect(applyRowAction(EMPTY, c.actions[0]).basic.service).toBe('svc-a');
    expect(applyRowAction(EMPTY, c.actions[1]).chips[0].expr).toEqual({ k: 'service.name', op: '!=', v: ['svc-a'] });
  });
  it('operasyon: = Operasyon yuvası (serbest arama temizlenir), ≠ name çipi', () => {
    const c = cellFilter('operation', ROW, fromApplied({ ...EMPTY_BASIC, search: 'x' }, []))!;
    const s = applyRowAction(EMPTY, c.actions[0]);
    expect(s.basic.op).toBe('GET /orders');
    expect(s.basic.search).toBe('');
    expect(c.actions[1]).toMatchObject({ kind: 'chip', op: '!=', expr: { k: 'name' } });
  });
  it('durum: yalnız hatalı satırda, Yalnız hata anahtarı', () => {
    expect(applyRowAction(EMPTY, cellFilter('status', ROW, EMPTY)!.actions[0]).basic.hasError).toBe(true);
    expect(cellFilter('status', { ...ROW, hasError: false }, EMPTY)).toBeNull();
  });
  it('zaman / süre / span sayısı ve boş öznitelik menü almaz', () => {
    for (const id of ['time', 'duration', 'spans', 'k8s.pod.name', 'missing']) expect(cellFilter(id, ROW, EMPTY)).toBeNull();
  });
  it('öznitelik: = ve ≠ çip; taslağa yazar, uygulanmış değişmez', () => {
    const c = cellFilter('http.method', ROW, EMPTY)!;
    expect(c.actions.map(a => a.op)).toEqual(['=', '!=']);
    const s = applyRowAction(EMPTY, c.actions[0]);
    expect(s.chips).toEqual([{ expr: { k: 'http.method', op: '=', v: ['GET'] } }]);
    expect(EMPTY.chips).toEqual([]);
    expect(applyRowAction(s, c.actions[0])).toEqual(s); // aynı çip iki kez eklenmez
  });
  it('aynı alanda etkin = çipi varsa "Mevcut süzgece ekle" (IN) ve = yerine geçer', () => {
    const s0 = fromApplied(EMPTY_BASIC, [{ k: 'http.method', op: '=', v: ['POST'] }]);
    const c = cellFilter('http.method', ROW, s0)!;
    expect(c.actions[0]).toMatchObject({ kind: 'merge', values: ['POST', 'GET'] });
    expect(applyRowAction(s0, c.actions[0]).chips[0].expr).toEqual({ k: 'http.method', op: 'IN', v: ['POST', 'GET'] });
    const only = applyRowAction(s0, c.actions[1]);
    expect(only.chips).toHaveLength(1);
    expect(only.chips[0].expr.v).toEqual(['GET']);
  });
  it('devre dışı aynı çip yeniden etkinleşir', () => {
    const s0 = { ...EMPTY, chips: [{ expr: { k: 'http.method', op: '!=' as const, v: ['GET'] }, disabled: true }] };
    const s = applyRowAction(s0, cellFilter('http.method', ROW, s0)!.actions[1]);
    expect(s.chips).toHaveLength(1);
    expect(s.chips[0].disabled).toBeUndefined();
  });
});
