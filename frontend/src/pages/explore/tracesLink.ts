// pages/explore/tracesLink.ts — grafikten, küçük grafikten ya da tablo
// satırından Explore'un Trace sekmesine geçiş. SAF.
//
// Hangi sorgunun trace'e taşınabildiğine sourceHref karar verir (metrik, DSL,
// formül taşınamaz; sebebi yazılır). Gruplu VE/VEYA süzgecini Trace sekmesi
// ifade edemez: o bağlantı bugünkü gibi /traces'e gider.
import { encodeFilters, encodeRange, rebuildPreserving } from '@/lib/urlState';
import type { FilterExpr, TimeRange } from '@/lib/types';
import { valueFilter } from './dims';
import { effectiveFilters, hasGroupedFilter, type BuilderQuery, type PivotPair } from './model';
import { exploreSourceHref, type SourceTarget } from './sourceHref';

/** Trace sekmesine nereden gelindi (location.state): üstte "geri dön" yazar. */
export interface CameFrom { kind: 'chart' | 'table'; label: string }

const range = (r: TimeRange | { from: number; to: number }): TimeRange =>
  ('preset' in r ? r : { preset: 'custom', fromMs: Math.floor(r.from / 1e6), toMs: Math.ceil(r.to / 1e6) });

export function exploreTracesTarget(q: BuilderQuery, o: {
  pairs?: PivotPair[];
  filters?: FilterExpr[];
  /** Sayfa aralığı ya da grafikte seçilen aralık (unix ns). */
  window: TimeRange | { from: number; to: number };
  scope: { env?: string; cluster?: string };
  /** Bugünkü adres: ortam ve cluster kapsamı oradan taşınır. */
  search: string;
  from: CameFrom;
}): SourceTarget {
  const { pairs = [], filters = [] } = o;
  const at = range(o.window);
  const fallback = exploreSourceHref({ ...q, filters: [...q.filters, ...filters] }, pairs, at, o.scope);
  if (!fallback.ok || hasGroupedFilter(q)) return fallback;
  // Aynı koşul bir kez: servis hem alanda hem satırda durunca iki çip olur, Servis alanı boş görünürdü.
  const all: FilterExpr[] = [];
  for (const f of [...effectiveFilters(q), ...filters, ...pairs.map(p => valueFilter(p.k, p.v))]) {
    if (!all.some(x => x.k === f.k && x.op === f.op && x.v.join() === f.v.join())) all.push(f);
  }
  const qs = rebuildPreserving(o.search, [
    ['q', ''], ['ab', ''], ['result', 'traces'], ['filters', encodeFilters(all)],
    ['dsl', ''], ['mode', ''], ['limit', ''], ['count', ''], ['groupBy', ''], ['minRepeats', ''],
    ['range', encodeRange(at)],
  ]);
  return { ok: true, href: `/explore?${qs}`, state: { exploreFrom: o.from } };
}
