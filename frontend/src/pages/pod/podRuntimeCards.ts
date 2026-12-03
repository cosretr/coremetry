// podRuntimeCards.ts — v0.10.2516 — pod runtime kartlarının SAF ortak parçası.
//
// PodRuntimeSection'dan (pod sayfaları) ayrıldı: Trace › Metrics aynı kart
// mantığını (sinyal → başlık / ölçek / birim, sorgu, Metrics bağlantısı)
// kullanır; kopya yazılmaz. Sorgu kuralı ikisinde aynı: pod kimliği metrikte
// host.name (prod VM: host_name = pod adı), podScoped sinyal (HikariCP) servis
// süzgeci taşımaz, filterKey / genLabel profilden aynen.
import type { MetricQueryParams } from '@/lib/api';
import type { RuntimeResolvedSignal, SpanMetricSeries } from '@/lib/types';
import type { MetricsLinkSpec } from '@/lib/metricsLink';
import type { MxFilter } from '@/lib/metricsExplorer/model';
import { promLabel } from '@/lib/metricsExplorer/legacy';
import type { CorePanelMultiItem } from '@/components/chart/corePanelEntry';
import { bytes } from '@/lib/format/bytes';
import { percent } from '@/lib/format/percent';
import { decimal } from '@/lib/format/number';
import type { Lang } from '@/lib/i18n';
import { POD_RESOURCE_KEYS } from '@/lib/podIdentity';

/** v0.10.2529 — `unit` CorePanel (Grafana) birim kimliği: 'bytes' IEC
 *  (MiB / GiB), 'percent' 0..100, 'short' adet. Ham bayt çizilir (MB ölçeği
 *  kalktı); eksen ve ipucu birimi CorePanel'den, başlık değeri lib/format'tan. */
export type PodRuntimeUnit = 'bytes' | 'percent' | 'short';
export interface PodRuntimeCardSpec { signal: string; titleKey: string; scale: number; unit: PodRuntimeUnit }

// Pod düzeyi kartlar: sinyal → (kısa başlık anahtarı, ölçek, birim).
export const POD_CARDS: PodRuntimeCardSpec[] = [
  { signal: 'gc_time', titleKey: 'rt.pod.gc', scale: 100, unit: 'percent' },
  { signal: 'heap_used', titleKey: 'rt.pod.heap', scale: 1, unit: 'bytes' },
  { signal: 'pool_queue', titleKey: 'rt.line.queue', scale: 1, unit: 'short' },
  { signal: 'http_pending', titleKey: 'rt.sig.http-pool-saturation', scale: 1, unit: 'short' },
  { signal: 'working_set', titleKey: 'rt.pod.workingSet', scale: 1, unit: 'bytes' },
  { signal: 'memory_rss', titleKey: 'rt.pod.rss', scale: 1, unit: 'bytes' },
  // Follow-up 2026-11-21 — HikariCP (seri service_name taşımaz → pod süzgeci yeter).
  { signal: 'db_pool_active', titleKey: 'rt.card.dbPool', scale: 1, unit: 'short' },
  { signal: 'db_pool_pending', titleKey: 'rt.line.dbPending', scale: 1, unit: 'short' },
];

/** SAF — pod'un çizilecek kartları (profilde çözülenler). */
export function podRuntimeCards(resolved: RuntimeResolvedSignal[]) {
  const by = new Map(resolved.map(r => [r.signal, r]));
  return POD_CARDS.flatMap(c => {
    const res = by.get(c.signal);
    return res ? [{ ...c, res }] : [];
  });
}

/**
 * SAF — v0.10.2490: kartın sorgusunun Metrics karşılığı (grafiğe tık → /metrics).
 * Eşleme birebir (docs/frontend/chart-open-in-metrics.md): ad katalog yazımı
 * (VM: Prom adı), servis → service_name (podScoped'da yok), resource.host.name →
 * host_name, filterKey → promLabel, agg avg/rate → legacy agg, genLabel → by.
 * Panelin ölçeği (MB, %) yalnız gösterim; Metrics ham değeri çizer.
 */
export function podRuntimeLink(res: RuntimeResolvedSignal, pod: string): MetricsLinkSpec {
  const filters: MxFilter[] = [{ k: 'host_name', op: '=', v: pod }];
  if (res.filterKey) filters.push({ k: promLabel(res.filterKey), op: '=', v: res.filterValue ?? '' });
  return { queries: [{ metric: res.metric, agg: res.agg, ...(res.genLabel ? { by: res.genLabel } : {}), filters }] };
}

/** SAF — v0.10.2516: çözülmüş sinyalin /api/metrics/query parametreleri.
 *  `pods` tek pod (pod sayfası, `=`) ya da birkaç pod (Trace › Metrics, `IN`;
 *  `byPod` ile pod başına seri: groupBy host.name önce, sonra genLabel). */
export function podRuntimeQuery(res: RuntimeResolvedSignal, o: {
  service: string; pods: string[]; from: number; to: number; maxDataPoints: number; byPod?: boolean;
}): MetricQueryParams {
  const one = o.pods.length === 1 && !o.byPod;
  // v0.10.2529 — pod anahtarı ortak tanımdan (lib/podIdentity; Go PodGroupBy sırasının ilki).
  const POD = POD_RESOURCE_KEYS[0];
  const group = [o.byPod ? POD : '', res.genLabel ?? ''].filter(Boolean).join(',');
  return {
    name: res.metric, service: res.podScoped ? undefined : o.service, agg: res.agg,
    filters: JSON.stringify([
      { k: POD, op: one ? '=' : 'IN', v: o.pods },
      ...(res.filterKey ? [{ k: res.filterKey, op: '=', v: [res.filterValue ?? ''] }] : []),
    ]),
    groupBy: group || undefined,
    from: o.from, to: o.to, step: 0, maxDataPoints: o.maxDataPoints,
  };
}

/** SAF — v0.10.2529: kart serileri CorePanelMulti öğeleri olarak (profil
 *  ölçeği × kart ölçeği; seri başına bir öğe, ad = grup anahtarı — nesil /
 *  havuz — yoksa kart başlığı). null nokta boşluk kalır (sıfır uydurulmaz). */
export function podRuntimeItems(data: SpanMetricSeries[], card: { scale: number; res: RuntimeResolvedSignal }, fallbackLabel: string): CorePanelMultiItem[] {
  return data.map(s => {
    const name = s.groupKey.filter(Boolean).join('/') || fallbackLabel;
    return {
      name,
      series: [{
        groupKey: [name],
        points: s.points.map(p => ({ time: p.time, value: p.value == null ? NaN : p.value * card.res.scale * card.scale })),
      }],
    };
  });
}

/** SAF — v0.10.2529: kart başlığının değeri — her serinin SON sonlu değeri
 *  toplanır (nesil başına heap → pod heap'i; tek seride kendisi). Birim
 *  lib/format'tan (bayt IEC, yüzde dile göre). Değer yoksa ''. */
export function podRuntimeHead(items: CorePanelMultiItem[], unit: PodRuntimeUnit, lang: Lang): string {
  let sum = 0;
  let any = false;
  for (const it of items) {
    const pts = it.series[0]?.points ?? [];
    for (let i = pts.length - 1; i >= 0; i--) {
      const v = pts[i].value;
      if (v != null && Number.isFinite(v)) { sum += v; any = true; break; }
    }
  }
  if (!any) return '';
  if (unit === 'bytes') return bytes(sum, lang);
  if (unit === 'percent') return percent(sum, lang, { from: 'pct' });
  return decimal(sum, lang);
}
