// pages/explore/others.ts — S2/Y9: ilk N dışında kalan gruplar ("Diğer").
//
// /api/spans/metric az istekli grubu (süre ve oran ölçülerinde) ve ilk N'e
// girmeyeni tek "Diğer" serisinde toplar. Değer sunucuda aynı ölçüyle
// hesaplanır; burada yalnız gösterime çevrilir. SAF.
import type { SpanMetricResult, SpanMetricSeries } from '@/lib/types';
import { t, tf, type Lang } from '@/lib/i18n';

export interface OthersInfo {
  points: SpanMetricSeries['points'];
  groups: number;    // Diğer'e giden grup sayısı
  below: number;     // bunlardan isteği eşiğin altında olan
  minCalls: number;
  reason?: string;   // points boşsa neden
  window?: number;   // Diğer'in bütün aralıktaki değeri (Y2)
}

export function othersOf(r: SpanMetricResult | null | undefined): OthersInfo | undefined {
  if (!r?.exact || !r.othersGroups || r.othersGroups <= 0) return undefined;
  return {
    points: r.others ?? [], groups: r.othersGroups,
    below: r.belowMinCalls ?? 0, minCalls: r.minCalls ?? 0, reason: r.othersReason, window: r.othersWindow,
  };
}

export function othersNotes(o: OthersInfo | undefined, lang: Lang): string[] {
  if (!o) return [];
  const out: string[] = [];
  if (o.below > 0) out.push(tf('exploreP.others.below', lang, { n: o.below, min: o.minCalls }));
  const rest = o.groups - o.below;
  if (rest > 0) out.push(tf('exploreP.others.rest', lang, { n: rest }));
  if (o.points.length === 0) out.push(t('exploreP.others.failed', lang));
  return out;
}
