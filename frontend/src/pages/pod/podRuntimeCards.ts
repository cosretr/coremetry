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
import type { TSSeries } from '@/components/viz/TimeSeriesPanel';

const MB = 1 / (1024 * 1024);

export interface PodRuntimeCardSpec { signal: string; titleKey: string; scale: number; unit: string }

// Pod düzeyi kartlar: sinyal → (başlık anahtarı, ölçek, birim).
export const POD_CARDS: PodRuntimeCardSpec[] = [
  { signal: 'gc_time', titleKey: 'rt.card.gcShare', scale: 100, unit: '%' },
  { signal: 'heap_used', titleKey: 'rt.pod.heap', scale: MB, unit: 'MB' },
  { signal: 'pool_queue', titleKey: 'rt.line.queue', scale: 1, unit: '' },
  { signal: 'http_pending', titleKey: 'rt.sig.http-pool-saturation', scale: 1, unit: '' },
  { signal: 'working_set', titleKey: 'rt.card.workingSet', scale: MB, unit: 'MB' },
  { signal: 'memory_rss', titleKey: 'rt.card.rss', scale: MB, unit: 'MB' },
  // Follow-up 2026-11-21 — HikariCP (seri service_name taşımaz → pod süzgeci yeter).
  { signal: 'db_pool_active', titleKey: 'rt.card.dbPool', scale: 1, unit: '' },
  { signal: 'db_pool_pending', titleKey: 'rt.line.dbPending', scale: 1, unit: '' },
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
  const group = [o.byPod ? 'resource.host.name' : '', res.genLabel ?? ''].filter(Boolean).join(',');
  return {
    name: res.metric, service: res.podScoped ? undefined : o.service, agg: res.agg,
    filters: JSON.stringify([
      { k: 'resource.host.name', op: one ? '=' : 'IN', v: o.pods },
      ...(res.filterKey ? [{ k: res.filterKey, op: '=', v: [res.filterValue ?? ''] }] : []),
    ]),
    groupBy: group || undefined,
    from: o.from, to: o.to, step: 0, maxDataPoints: o.maxDataPoints,
  };
}

/** SAF — kart serileri (profil ölçeği × kart ölçeği). */
export function podRuntimeSeries(data: SpanMetricSeries[], card: { scale: number; unit: string; res: RuntimeResolvedSignal }, fallbackLabel: string): TSSeries[] {
  return data.map(s => ({
    label: s.groupKey.filter(Boolean).join('/') || fallbackLabel,
    unit: card.unit,
    points: s.points.map(p => ({ time: p.time, value: p.value == null ? null : p.value * card.res.scale * card.scale })),
  }));
}
