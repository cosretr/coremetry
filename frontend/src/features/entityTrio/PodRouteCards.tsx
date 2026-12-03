// entityTrio/PodRouteCards — v0.10.2530 (operatör: pod sayfasında "Response,
// request grafikler" servis Overview'unun VictoriaMetrics kartları gibi;
// "host_name kullanabilirsin pod bazlı grafiklerde"). Servis Overview'unun
// AYNI bileşeni (pages/service/RouteMetricCards) pod kapsamıyla: sunucu pod'u
// Go'nun pod etiketi sırasıyla seçer (host_name → k8s_pod_name →
// service_instance_id). Yalnız pod şeridi VM'den çözüldüğünde takılır; span
// yedeğinde sayfa v0.10.2529 ile aynı.
//
// "Compare to" YOK: servis Overview'unun hayaletleri servis geneli /metric-red
// kaydırılmış yanıtından gelir, pod kapsamı taşımaz — pod grafiğine servis
// çizgisi çizerdi.
import { useNavigate } from 'react-router';
import type { TimeRange } from '@/lib/types';
import type { ChartTimeRegion } from '@/lib/chart/overlays';
import { useLang } from '@/lib/i18n';
import { panelMaxDataPoints } from '@/lib/chartStep';
import { useRedFamily } from '@/lib/queries/httpMetrics';
import { pickFamilySection } from '@/lib/redFamily';
import { useShowInfraRoutes } from '@/lib/infraRoutes';
import { metricQuery } from '@/lib/metricQuery';
import { metricsLinkHref } from '@/lib/metricsLink';
import { POD_METRIC_LABELS, POD_RESOURCE_KEYS } from '@/lib/podIdentity';
import { RouteMetricCards, useRouteMetrics } from '@/pages/service/RouteMetricCards';

/** RedStrip'in kartlara verdiği grafik bağlamı (bant, eşzamanlı imleç, yakınlaştırma). */
export interface RouteCardsCtx {
  regions: ChartTimeRegion[];
  syncKey: string;
  xRange: { from: number; to: number };
  onZoom?: (a: number, b: number) => void;
  onZoomReset?: () => void;
  onRegionClick?: (r: ChartTimeRegion) => void;
}

/** SAF — sunucunun pod anahtarı (resource.host.name …) → VM etiket adı (host_name …). */
export function podPromLabel(key: string): string {
  const i = (POD_RESOURCE_KEYS as readonly string[]).indexOf(key);
  return i >= 0 ? POD_METRIC_LABELS[i] : '';
}

export function PodRouteCards({ service, pod, w, rangeParam, ctx }: {
  service: string; pod: string;
  w: { from: number; to: number; env: string; range: TimeRange };
  rangeParam: string | null;
  ctx: RouteCardsCtx;
}) {
  const lang = useLang();
  const navigate = useNavigate();
  const redMdp = panelMaxDataPoints(3);
  const fam = useRedFamily(service, w.env, '', w.to, !!service);
  const family = pickFamilySection(fam).family;
  const famGrpc = family.kind === 'grpc';
  const [showInfra] = useShowInfraRoutes();
  const famOpt = { ...(famGrpc ? { family: 'grpc' as const } : family.id === 'http_legacy' ? { family: 'http_legacy' as const } : {}), ...(showInfra ? { infra: true } : {}) };
  const m = useRouteMetrics({ service, pod }, {
    from: w.from, to: w.to, redMdp, env: w.env, familyId: family.id, famGrpc, famOpt, showInfra,
    enabled: !!service && !!pod && fam.ready, lang,
  });
  const podFilters: Record<string, string> = { 'service.name': service, ...(m.podLabel ? { [m.podLabel]: pod } : {}) };
  const prom = podPromLabel(m.podLabel);
  const linkCtx = { service, rangeParam, range: w.range };
  const go = (href: string | null) => { if (href) navigate(href); };
  const tputMetric = m.metricTputQ.data?.metric ?? '';
  return (
    <RouteMetricCards m={m} lang={lang} redMdp={redMdp} famGrpc={famGrpc} xRange={ctx.xRange}
      regions={ctx.regions} onRegionClick={ctx.onRegionClick} onZoom={ctx.onZoom} onZoomReset={ctx.onZoomReset} syncKey={ctx.syncKey}
      storageSuffix="-pod"
      rtQuery={metricQuery({ metric: m.metricName || 'duration_milliseconds_bucket', agg: 'avg', unit: 'ms', filters: podFilters, groupBy: [m.routeDim], viz: 'line', range: w.range })}
      tputQuery={metricQuery({ metric: tputMetric || 'calls_total', agg: 'rate', unit: 'rps', filters: podFilters, groupBy: [m.routeDim], viz: 'line', range: w.range })}
      onRtExpand={() => go(prom && m.metricName ? metricsLinkHref(linkCtx, { queries: [{ metric: m.metricName, agg: 'avg', by: m.routeDim, mtype: 'histogram', filters: [{ k: prom, op: '=', v: pod }] }] }) : null)}
      onTputExpand={() => go(prom && tputMetric ? metricsLinkHref(linkCtx, { queries: [{ metric: tputMetric, agg: 'rate', by: m.routeDim, filters: [{ k: prom, op: '=', v: pod }] }] }) : null)} />
  );
}
