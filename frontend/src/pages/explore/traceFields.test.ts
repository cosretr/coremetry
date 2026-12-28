// Trace sekmesinin alanları süzgeç listesinin görünümüdür: her çip bir yerde durur.
import { describe, it, expect } from 'vitest';
import type { FilterExpr } from '@/lib/types';
import { splitTraceFilters, withErrorOnly, withTraceDuration, withTraceOperation, withTraceService } from './traceFields';

const f = (k: string, op: FilterExpr['op'], ...v: string[]): FilterExpr => ({ k, op, v });
const ALL = [f('service.name', '=', 'cart'), f('kind', '=', 'server'), f('name', '=', 'GET /a'), f('duration_ms', '>=', '500'), f('status_code', '=', 'error')];

describe('Trace alanları', () => {
  it('alanlar çiplerden okunur, kalanlar aşağıda durur, hiçbiri kaybolmaz', () => {
    const s = splitTraceFilters(ALL);
    expect(s).toMatchObject({ service: 'cart', operation: 'GET /a', duration: { min: '500', max: '' }, errorOnly: true, rest: [ALL[1]] });
    expect([...s.pins, ...s.rest]).toHaveLength(ALL.length);
  });
  it('🔴 alanın yazamadığı koşul görünür kalır', () => {
    const odd = [f('service.name', '!=', 'cart'), f('name', 'LIKE', 'GET%'), f('status_code', '!=', 'error')];
    expect(splitTraceFilters(odd)).toMatchObject({ service: '', operation: '', errorOnly: false, rest: odd });
    const twice = [f('status_code', '=', 'error'), f('status_code', '=', 'error')];
    expect(splitTraceFilters(twice).rest).toHaveLength(1);
  });
  it('servis değişince operasyon düşer, ilk seçimde kalır', () => {
    expect(withTraceService(ALL, 'auth').map(x => x.k)).toEqual(['service.name', 'kind', 'duration_ms', 'status_code']);
    expect(withTraceService(ALL.slice(1), 'auth').map(x => x.k)).toContain('name');
    expect(withTraceService(ALL, '')).toHaveLength(4);
  });
  it('operasyon, süre ve durum tek çiptir; boşaltınca kalkar', () => {
    expect(withTraceOperation(ALL, 'GET /b').filter(x => x.k === 'name')).toEqual([f('name', '=', 'GET /b')]);
    expect(withTraceDuration(ALL, { min: '', max: '' }).some(x => x.k === 'duration_ms')).toBe(false);
    expect(withErrorOnly(withErrorOnly(ALL, true), true).filter(x => x.k === 'status_code')).toHaveLength(1);
    expect(withErrorOnly(ALL, false).some(x => x.k === 'status_code')).toBe(false);
  });
});
