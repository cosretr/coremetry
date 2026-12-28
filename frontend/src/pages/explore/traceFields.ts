// pages/explore/traceFields.ts — Trace sekmesinin alanları ile süzgeç listesi
// arasındaki eşleme. SAF. Operasyon ve süre metrik satırıyla AYNI çiplerdir
// (model.ts), yalnız sorgu nesnesi yerine düz liste üstünde.
import type { FilterExpr } from '@/lib/types';
import {
  SERVICE_KEYS, blankQuery, durationOf, operationOf, serviceOfFilters, withDuration, withOperation, type DurationRange,
} from './model';

export interface TraceFields {
  service: string;
  operation: string;
  duration: DurationRange;
  errorOnly: boolean;
  /** Alanlarda duran çipler ve geri kalanlar; birlikte bütün liste. */
  pins: FilterExpr[];
  rest: FilterExpr[];
}

const asQuery = (filters: FilterExpr[]) => ({ ...blankQuery('A'), filters });
const isErrorPin = (f: FilterExpr) => (f.k === 'status_code' || f.k === 'status') && f.op === '=' && f.v.length === 1 && f.v[0] === 'error';
const isServicePin = (f: FilterExpr) => SERVICE_KEYS.has(f.k) && f.op === '=' && f.v.length === 1;

export function splitTraceFilters(filters: FilterExpr[]): TraceFields {
  const service = serviceOfFilters(filters);
  const operation = operationOf(asQuery(filters)) ?? '';
  const duration = durationOf(asQuery(filters)) ?? { min: '', max: '' };
  // Alanın gösterdiği çip bir kez alınır: aynı alana ikinci koşul aşağıda görünür kalır.
  const taken = new Set<string>();
  const once = (slot: string) => (taken.has(slot) ? false : (taken.add(slot), true));
  const isPin = (f: FilterExpr): boolean => {
    if (service && isServicePin(f)) return once('service');
    if (operation && (f.k === 'name' || f.k === 'operation') && f.op === '=' && f.v.length === 1 && f.v[0] === operation) return once('operation');
    if (f.k === 'duration_ms' && f.v.length === 1 && f.op === '>=' && f.v[0] === duration.min) return once('min');
    if (f.k === 'duration_ms' && f.v.length === 1 && f.op === '<=' && f.v[0] === duration.max) return once('max');
    return isErrorPin(f) && once('error');
  };
  const pins: FilterExpr[] = [];
  const rest: FilterExpr[] = [];
  for (const f of filters) (isPin(f) ? pins : rest).push(f);
  return { service, operation, duration, errorOnly: pins.some(isErrorPin), pins, rest };
}

/** Servis başka bir ada dönünce operasyon düşer: o ad yeni serviste büyük olasılıkla yok. */
export function withTraceService(filters: FilterExpr[], service: string): FilterExpr[] {
  const was = serviceOfFilters(filters);
  const kept = filters.filter(f => !isServicePin(f));
  const base = service && was && service !== was ? withTraceOperation(kept, '') : kept;
  return service ? [{ k: 'service.name', op: '=', v: [service] }, ...base] : base;
}
export const withTraceOperation = (filters: FilterExpr[], op: string): FilterExpr[] => withOperation(asQuery(filters), op).filters;
export const withTraceDuration = (filters: FilterExpr[], d: DurationRange): FilterExpr[] => withDuration(asQuery(filters), d).filters;
export const withErrorOnly = (filters: FilterExpr[], on: boolean): FilterExpr[] => {
  const kept = filters.filter(f => !isErrorPin(f));
  return on ? [...kept, { k: 'status_code', op: '=', v: ['error'] }] : kept;
};
