// Grafikten ve tablodan Trace sekmesine geçiş: popülasyon ve aralık aynı kalır.
import { describe, it, expect } from 'vitest';
import type { FilterExpr } from '@/lib/types';
import { blankQuery, type BuilderQuery } from './model';
import { exploreTracesTarget } from './tracesLink';

const eq = (k: string, v: string): FilterExpr => ({ k, op: '=', v: [v] });
const base: BuilderQuery = { ...blankQuery('A'), scope: 'cart', filters: [eq('kind', 'server')] };
const from = { kind: 'chart', label: 'west' } as const;
const go = (q: BuilderQuery, over: Partial<Parameters<typeof exploreTracesTarget>[1]> = {}) =>
  exploreTracesTarget(q, { window: { preset: '1h' }, scope: {}, search: '?q=x&env=uat&cluster=east&range=1h&ab=y', from, ...over });
const parse = (t: ReturnType<typeof go>) => {
  if (!t.ok) throw new Error(t.why);
  const u = new URL(t.href, 'http://x');
  return { path: u.pathname, p: u.searchParams, filters: JSON.parse(u.searchParams.get('filters') ?? '[]') as FilterExpr[], state: t.state };
};

describe('exploreTracesTarget', () => {
  it('servis, süzgeç ve satır süzgeç olur; ortam ve cluster kapsamı adreste kalır', () => {
    const r = parse(go(base, { pairs: [{ k: 'cluster', v: 'west' }], filters: [eq('status_code', 'error')] }));
    expect([r.path, r.p.get('result'), r.p.get('q'), r.p.get('ab'), r.p.get('env'), r.p.get('cluster')]).toEqual(['/explore', 'traces', null, null, 'uat', 'east']);
    expect(r.filters).toHaveLength(4);
    expect(r.filters).toEqual(expect.arrayContaining([eq('service.name', 'cart'), eq('kind', 'server'), eq('status_code', 'error'), eq('cluster', 'west')]));
    expect(r.state).toEqual({ exploreFrom: from });
  });
  it('🔴 seçilen aralık taşınır; aynı koşul iki kez yazılmaz, boş değer "alan yok" olur', () => {
    const r = parse(go(base, { window: { from: 1.7e18, to: 1.7e18 + 6e11 }, pairs: [{ k: 'service.name', v: 'cart' }, { k: 'http.route', v: '' }] }));
    expect(r.p.get('range')).toContain('1700000000000');
    expect(r.filters.filter(f => f.k === 'service.name')).toHaveLength(1);
    expect(parse(go(base, { filters: [eq('service.name', 'cart')] })).filters.filter(f => f.k === 'service.name')).toHaveLength(1);
    expect(r.filters).toContainEqual({ k: 'http.route', op: 'NOT EXISTS', v: [] });
  });
  it('taşınamayan sorgu sebebiyle döner; gruplu süzgeç /traces\'e gider', () => {
    expect(go({ ...base, source: 'metric' }).ok).toBe(false);
    const g = go({ ...base, filterGroup: { join: 'OR', filters: [eq('name', 'a'), eq('name', 'b')] } as BuilderQuery['filterGroup'] });
    expect(g.ok && g.href.startsWith('/traces?')).toBe(true);
  });
});
