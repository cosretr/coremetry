// spanChartHref — v0.10.2689 (operatör 2026-12-24: "üzerlerine basınca bana
// explorer'da da açmıyorlar"). Endpoint / Database / Dış API detay kartının
// serilerini Explore'da AYNI süzgeçle açan bağlantı. SAF.
//
// Süzgeç kökü trace pivotlarıyla ortaktır (pivotHref dbFilterRoot /
// externalHostRoot): host ve instance kimliği birden çok öznitelikten gelir,
// tek `=` çipi boş grafik açardı. Her ölçü bir sorgu satırıdır (A, B, C).
import { encodeBuilder } from './urlCodec';
import { blankQuery } from './model';
import { windowRangeParam } from '@/lib/urlState';
import type { FilterGroup, TimeRange } from '@/lib/types';

export type SpanChartAgg = 'rate' | 'error_rate' | 'avg' | 'p50' | 'p95' | 'p99';
const LETTERS = ['A', 'B', 'C', 'D'];

export function spanChartHref(p: {
  aggs: readonly SpanChartAgg[];
  root: FilterGroup;
  service?: string;
  range: TimeRange;
  env?: string | null;
  cluster?: string | null;
}): string {
  const nested = !!p.root.groups?.length;
  const q = encodeBuilder({
    queries: p.aggs.slice(0, LETTERS.length).map((agg, i) => ({
      ...blankQuery(LETTERS[i]), agg, scope: p.service ?? '',
      ...(nested ? { filterGroup: p.root } : { filters: p.root.filters }),
    })),
    formula: '', viz: 'line', step: 0,
  });
  const sp = new URLSearchParams({ q });
  const range = windowRangeParam(p.range);
  if (range) sp.set('range', range);
  if (p.env) sp.set('env', p.env);
  if (p.cluster) sp.set('cluster', p.cluster);
  return `/explore?${sp.toString()}`;
}
