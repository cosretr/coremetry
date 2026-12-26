// pages/explore/formulaSeries.ts — the formula row's series derivation.
//
// S2/Y1 — formül GRUP BAŞINA hesaplanır. Eskiden her harfin grupları önce
// toplanıyordu: bölünmüş p95'te "A / B", p95 toplamlarının oranıydı. Şimdi A'nın
// bir grubu B'nin AYNI grubuyla eşleşir; karşılığı olmayan grup için değer
// üretilmez, sayısı döner. Bölünmemiş sorgu tek değerdir ve her gruba uygulanır.
// Kovalar ortak zamanlarda eşlenir; eksik ya da sonsuz değer boşluktur.
//
// Pure module (no React, no fetch) — tests in formulaSeries.test.ts.

import { evalExpr, exprRefs } from '@/lib/metricFormula';
import type { SpanMetricSeries } from '@/lib/types';
import { bareKey, seriesGroupLabel, seriesGroupPairs, type BuilderQuery } from './model';

export interface FormulaGroup {
  label: string;   // '' = bölme yok
  points: { time: number; value: number }[];
}
export interface FormulaResult {
  groups: FormulaGroup[];
  unmatched: number;   // her sorguda karşılığı bulunmayan grup sayısı
  reason?: 'noData' | 'splitMismatch' | 'noMatch';
}

interface Side {
  dims: string;                                              // '' = tek değer
  groups: Map<string, { label: string; values: Map<number, number> }>;
}

// Bölme alanının sırası grubu değiştirmez; band'in yüzdeliği de bir boyuttur.
function sideOf(q: BuilderQuery | undefined, data: SpanMetricSeries[]): Side {
  const band = q?.agg === 'band';
  const dims = [...(q?.splitBy ?? []).map(bareKey), ...(band ? ['§band'] : [])].sort();
  const groups: Side['groups'] = new Map();
  for (const s of data) {
    const pairs = q ? seriesGroupPairs(q, s.groupKey).map(p => [bareKey(p.k), p.v]) : [];
    if (band) pairs.push(['§band', s.groupKey[s.groupKey.length - 1] ?? '']);
    const values = new Map<number, number>();
    for (const p of s.points) {
      if (p.value != null && Number.isFinite(p.value)) values.set(p.time, p.value);
    }
    groups.set(JSON.stringify(pairs.sort((a, b) => a[0].localeCompare(b[0]))),
      { label: q ? seriesGroupLabel(q, s.groupKey, '') : '', values });
  }
  return { dims: dims.join('\u0000'), groups };
}

export function formulaGroups(
  expr: string,
  queries: BuilderQuery[],
  byLetter: Record<string, SpanMetricSeries[] | undefined>,
): FormulaResult {
  const refs = exprRefs(expr);
  const sides: Record<string, Side> = {};
  for (const id of refs) {
    const data = byLetter[id];
    if (!data || data.length === 0) return { groups: [], unmatched: 0, reason: 'noData' };
    sides[id] = sideOf(queries.find(q => q.letter === id), data);
  }
  if (refs.length === 0) return { groups: [], unmatched: 0, reason: 'noData' };

  const split = refs.filter(id => sides[id].dims !== '');
  if (new Set(split.map(id => sides[id].dims)).size > 1) {
    return { groups: [], unmatched: 0, reason: 'splitMismatch' };
  }
  const lead = sides[split[0] ?? refs[0]];
  const all = new Set((split.length ? split : [refs[0]]).flatMap(id => [...sides[id].groups.keys()]));
  const valuesOf = (id: string, key: string) => {
    const s = sides[id];
    return s.dims === '' ? [...s.groups.values()][0].values : s.groups.get(key)?.values;
  };

  const groups: FormulaGroup[] = [];
  let matched = 0;
  for (const [key, g] of lead.groups) {
    const cols = refs.map(id => valuesOf(id, key));
    if (cols.some(c => !c)) continue;
    matched++;
    const points: FormulaGroup['points'] = [];
    for (const time of [...cols[0]!.keys()].sort((a, b) => a - b)) {
      const vars: Record<string, number> = {};
      let whole = true;
      refs.forEach((id, i) => {
        const v = cols[i]!.get(time);
        if (v === undefined) whole = false; else vars[id] = v;
      });
      const v = whole ? evalExpr(expr, vars) : null;
      if (v !== null) points.push({ time, value: v });
    }
    if (points.length) groups.push({ label: g.label, points });
  }
  const reason = groups.length ? undefined : matched ? 'noData' : 'noMatch';
  return { groups, unmatched: all.size - matched, ...(reason ? { reason } : {}) };
}
