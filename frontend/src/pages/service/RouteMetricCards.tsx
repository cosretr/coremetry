// RouteMetricCards — v0.10.2530 (operatör: pod sayfasında "Response, request
// grafikler" servis Overview'unkiler gibi; "host_name kullanabilirsin pod
// bazlı grafiklerde"). Servis Overview'unun iki by-route kartı —
// "Response time · avg (by route)" ve "Throughput" — Overview.tsx'ten AYNEN
// buraya çıkarıldı; servis Overview'u ve yeni görünümün pod Overview'u aynı
// kancayı + bileşeni kullanır. Kapsam: servis, isteğe bağlı pod.
//
// Pod kapsamı sunucuda çözülür: /metric-throughput ?pod= pod'u Go'nun tek
// sırasıyla (runtimesig.PodGroupBy: host.name → k8s.pod.name →
// service.instance.id) seçer ve seri döndüren etiketi `podLabel` olarak
// yazar; Response time sorgusu aynı anahtarla süzülür. Etiket çözülmeden
// Response time sorgusu GİTMEZ (süzgeçsiz sorgu servis geneli olurdu).
// Kapsamsız (servis) çağrıda sorgu anahtarları, istekler ve çizim v0.10.2529
// ile bayt bayt aynı (RouteMetricCards.parity.test.tsx).
import { lazy, Suspense, useMemo } from 'react';
import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { RATE_WINDOW_FLOOR_S } from '@/lib/httpMetrics';
import { isInfraRoute } from '@/lib/infraRoutes';
import { stepForWidth } from '@/lib/chartStep';
import { encodeFilters } from '@/lib/urlState';
import { t as tl, tf, type Lang, uiT } from '@/lib/i18n';
import { RED_CHART_HEIGHT } from '@/lib/chart/redChart';
import type { ChartTimeRegion } from '@/lib/chart/overlays';
import type { MetricQuery } from '@/lib/metricQuery';
import type { FilterExpr, ServiceMetricThroughput } from '@/lib/types';
import { Spinner } from '@/components/Spinner';
import { MetricPanel } from '@/components/MetricPanel';
import { topRoutesByArea, metricUnitToGrafana, ROUTE_TOP_N } from './charts/routeSeries';
import { MetricThroughputNote } from './MetricThroughputNote';
import type { OverviewMetricGhosts } from './overviewCompareGhost';
import { isUnread } from '@/lib/unreadParts';

const CorePanelMultiLazy = lazy(() =>
  import('@/components/chart/corePanelEntry').then(m => ({ default: m.CorePanelMulti })));

/** Kartların kapsamı: servis, isteğe bağlı pod (yeni görünüm pod Overview'u). */
export interface RouteScope { service: string; pod?: string }

/**
 * SAF — v0.10.2721 (H7/H19): Response time sorgusunun ortam + cluster süzgeci.
 * VM'de ortam `deployment.environment` adıyla YOK (etiket ve değer kuruluma
 * göre değişir); sunucunun Throughput için çözdüğü etiket ve değerler aynen
 * kullanılır. Çözülemediyse süzgeç yok, kart "tüm ortamlar" yazar. envScope
 * yoksa (ClickHouse) OTel anahtarları.
 */
export function metricScopeFilters(env: string, cluster: string, sc: ServiceMetricThroughput['envScope']): FilterExpr[] {
  if (!sc) {
    return [
      ...(env ? [{ k: 'deployment.environment', op: '=' as const, v: [env] }] : []),
      ...(cluster ? [{ k: 'cluster', op: '=' as const, v: [cluster] }] : []),
    ];
  }
  if (!sc.applied) return [];
  const byLabel = new Map<string, string[]>();
  for (const tm of sc.terms ?? []) {
    if (!tm.label || !tm.values?.length) continue;
    const prev = byLabel.get(tm.label);
    byLabel.set(tm.label, prev ? prev.filter(x => tm.values!.includes(x)) : [...tm.values]);
  }
  const out = [...byLabel];
  return out.some(([, v]) => v.length === 0) ? [] : out.map(([k, v]) => ({ k, op: 'IN' as const, v })); // kesişim boş → sunucu da süzmez
}

/** SAF — kapsam uygulanamadıysa kartın yazacağı not ("tüm ortamlar"); uygulandıysa null. */
export function scopeWiderNote(env: string, cluster: string, wider: boolean | undefined, lang: Lang): string | null {
  if (!wider) return null;
  return [env ? tl('ov.scope.allEnvs', lang) : null, cluster ? tl('ov.scope.allClusters', lang) : null].filter(Boolean).join(' · ') || null;
}

/** SAF — serinin adı. Cluster kırılımında grubun SON anahtarı cluster'dır: "route · cluster". */
export function routeSeriesName(groupKey: readonly string[] | undefined, split: boolean, lang: Lang): string {
  const keys = groupKey ?? [];
  const route = (split ? keys.slice(0, -1) : keys).filter(k => k).join(' · ') || tl('ov.route.unlabelled', lang);
  return split ? `${route} · ${keys[keys.length - 1] || tl('ov.split.unknown', lang)}` : route;
}

export interface RouteMetricsOpts {
  from: number; to: number; redMdp: number; env: string;
  /** v0.10.2721 — ?cluster= seçimi; yoksa anahtar ve istek aynı. */
  cluster?: string;
  /** RED ailesi (pickFamilySection(fam).family) — kimlik + gRPC kırılımı. */
  familyId: string; famGrpc: boolean;
  /** /metric-throughput ailesi + tesisat seçeneği (Overview famOpt). */
  famOpt: { family?: 'grpc' | 'http_legacy'; infra?: boolean };
  showInfra: boolean;
  /** ?bycluster=1 — iki kart cluster'a da bölünür; kapalıyken anahtar ve istek aynı. */
  byCluster?: boolean;
  enabled: boolean;
  lang: Lang;
}

export function useRouteMetrics(scope: RouteScope, o: RouteMetricsOpts) {
  const { service, pod } = scope;
  const { from, to, redMdp, env, famGrpc, lang } = o;
  const cluster = o.cluster ?? '';
  // v0.9.665 (operatör isteği) — throughput METRİKTEN; v0.9.706 redMdp anahtarda
  // VE istekte; v0.9.718 route kırılımı + 180s rate penceresi; v0.9.844
  // breakdown='route' sabit; v0.10.1429 gRPC ailesinde ?family=grpc, kırılım
  // rpc.method (aile çözülene dek bekler). v0.10.2530 — pod yalnız varsa anahtarda.
  const metricTputQ = useQuery({
    queryKey: ['service-metric-throughput', service, from, to, redMdp, env, o.familyId, o.showInfra, ...(pod ? [pod] : []), ...(cluster ? [{ cluster }] : []), ...(o.byCluster ? ['bycluster'] : [])],
    queryFn: () => api.serviceMetricThroughput(service, from, to, undefined, redMdp,
      { breakdown: famGrpc ? (o.byCluster ? 'rpc_method_cluster' : 'rpc_method') : o.byCluster ? 'route_cluster' : 'route', rateWindow: RATE_WINDOW_FLOOR_S, env: env || undefined, ...o.famOpt, ...(pod ? { pod } : {}), ...(cluster ? { cluster } : {}) }),
    enabled: o.enabled,
    staleTime: 30_000,
  });
  // Route eşdeğeri boyutu: HTTP http.route, gRPC rpc.method (Response time / Throughput panelleri + Explore linkleri).
  const routeDim = famGrpc ? 'rpc.method' : 'http.route';
  // Cluster etiketini sunucu çözer; '' = metrikte yok, iki kart da bölünmez.
  const clusterLabel = o.byCluster ? metricTputQ.data?.clusterLabel || '' : '';
  const split = !!clusterLabel;
  const rtGroupBy = split ? `${routeDim},${clusterLabel}` : routeDim;
  // v0.9.1274 — `metric` DEĞİL `rtMetric`: throughput ucu VM'de `…_seconds_count`
  // çözer; DEĞER okuyan paneller aile adını ister. `||`: alan eski gövdelerde yok.
  const metricName = metricTputQ.data?.rtMetric || metricTputQ.data?.metric || '';
  // Adım: Explore paritesi (stepForWidth), genişlik kardeş RED panelleriyle aynı.
  const rtStep = useMemo(
    () => stepForWidth(Math.max(1, (to - from) / 1e9), redMdp * 2),
    [from, to, redMdp]);
  // v0.10.2530 — pod kapsamında sunucunun çözdüğü pod etiketi.
  const podLabel = pod ? metricTputQ.data?.podLabel || '' : '';
  // env(a), v0.9.1041 — metrik avg ortam süzgeciyle span RED ile aynı ortama daralır.
  const rtFilters = useMemo(
    () => encodeFilters([
      { k: 'service.name', op: '=', v: [service] },
      ...metricScopeFilters(env, cluster, metricTputQ.data?.envScope),
      ...(pod && podLabel ? [{ k: podLabel, op: '=' as const, v: [pod] }] : []),
    ]),
    [service, env, cluster, metricTputQ.data?.envScope, pod, podLabel]);
  const rtAvgQ = useQuery({
    queryKey: ['service-rt-avg-route', service, metricName, from, to, rtStep, env, rtGroupBy, ...(pod ? [pod, podLabel] : []), ...(env || cluster ? [rtFilters] : [])],
    enabled: !!metricName && (!pod || !!podLabel),
    staleTime: 30_000,
    queryFn: ({ signal }) => api.metricQueryFull({
      name: metricName,
      agg: 'avg',
      groupBy: rtGroupBy, // v0.10.1429 — gRPC: rpc.method
      filters: rtFilters,
      from, to,
      step: rtStep,
    }, signal),
  });
  // Sunucu top-N YOK bu yolda: kırpma istemcide, ve SÖYLENİYOR.
  const rtView = useMemo(
    () => {
      // Throughput'u sunucu süzer; bu sorgu süzmez: aynı rotalar burada düşer ("+N daha" da onları saymaz).
      const shown = o.showInfra || famGrpc ? rtAvgQ.data?.series : rtAvgQ.data?.series?.filter(s => !isInfraRoute(s.groupKey?.[0] ?? ''));
      const v = topRoutesByArea(shown, split ? ROUTE_TOP_N * 2 : ROUTE_TOP_N, rtAvgQ.data?.rowsCapped, lang);
      return split ? { ...v, items: v.items.map(i => ({ ...i, name: routeSeriesName(i.series[0]?.groupKey, true, lang) })) } : v;
    },
    [rtAvgQ.data, lang, split, o.showInfra, famGrpc]);
  const rtUnit = metricUnitToGrafana(metricTputQ.data?.metricUnit);
  const scopeNote = [
    scopeWiderNote(env, cluster, metricTputQ.data?.envAmbiguous, lang),
    o.byCluster && metricTputQ.data?.clusterLabel === '' ? tl('ov.split.noLabel', lang) : null,
  ].filter(Boolean).join(' · ') || null;
  const rtNote = [
    scopeNote,
    // v0.9.799 — not SADE: "10 seri · +N daha".
    rtView.note,
    // Tanınmayan birimde eksen ham sayı çizer ve bunu SÖYLER.
    rtUnit ? null : tl('ov.rt.unitUnknown', lang),
  ].filter(Boolean).join(' · ') || null;
  return { scope, metricTputQ, routeDim, metricName, rtStep, rtFilters, rtAvgQ, rtView, rtUnit, rtNote, podLabel, scopeNote, split, rtGroupBy };
}

export type RouteMetrics = ReturnType<typeof useRouteMetrics>;

export interface RouteMetricCardsProps {
  m: RouteMetrics;
  lang: Lang;
  redMdp: number;
  famGrpc: boolean;
  xRange?: { from: number; to: number } | null;
  regions?: ChartTimeRegion[];
  onRegionClick?: (r: ChartTimeRegion) => void;
  onZoom?: (fromSec: number, toSec: number) => void;
  onZoomReset?: () => void;
  syncKey: string;
  /** Compare to hayaletleri (yalnız servis Overview'u; pod'da yok). */
  ghosts?: Pick<OverviewMetricGhosts, 'rt' | 'tput'>;
  /** MetricPanel kapı tanımlayıcıları. */
  rtQuery: MetricQuery;
  tputQuery: MetricQuery;
  onRtExpand: () => void;
  onTputExpand: () => void;
  /** Lejant tercih anahtarı eki (servis ''; pod kendi anahtarını taşır). */
  storageSuffix?: string;
}

/** İki kart (Response time · avg by route, Throughput by route) — ızgaranın iki hücresi (sarmalayıcı yok). */
export function RouteMetricCards(p: RouteMetricCardsProps) {
  const { m, lang, famGrpc } = p;
  const { metricTputQ, rtAvgQ, rtView, rtUnit, rtNote, metricName, rtGroupBy, rtStep, podLabel, split } = m;
  const { service, pod } = m.scope;
  const sfx = p.storageSuffix ?? '';
  // v0.10.2530 — pod kapsamı ipucu/sorgu metninde (servis metni aynı).
  const podPart = pod ? ` · ${podLabel || '?'} = ${pod}` : '';
  const metricTputEmpty = (metricTputQ.data?.series?.length ?? 0) === 0;
  return (
    <>
      {/* v0.9.1163 (operatör-raporlu: "çift ⋯") — suppressMenu + fonksiyon
          çocuk: kapı eylemleri panelin KENDİ ⋯ menüsüne menuExtra ile iner. */}
      <MetricPanel compact menuOnly suppressMenu title={uiT('ui.m.responseTime2')} metricQuery={p.rtQuery} executedQuery={rtAvgQ.data?.meta?.executed}>
        {(doorway) => (
          /* v0.9.736 (operatör düzeni): yalnız METRİK response time. */
          <Suspense key="rt-metric-v2-main" fallback={<Spinner />}>
            <CorePanelMultiLazy
              // v0.9.774 — başlıkta AGG YAZILI; v0.9.1274 metrik adı başlıkta yazmaz
              // (⋯ → "Sorguyu göster" ve boş-durum ipucunda).
              title={uiT('ui.m.responseTimeAvgBy', { a: famGrpc ? 'method' : 'route' })}
              menuExtra={doorway}
              storageKey={`ov-response-time-metric-v2${sfx}`} height={RED_CHART_HEIGHT} onExpandClick={p.onRtExpand}
              ghostItems={p.ghosts?.rt}
              loading={metricTputQ.isLoading || rtAvgQ.isLoading}
              // Birim SUNUCUDAN gelen OTLP birimine göre; tanınmazsa ham sayı + not.
              unit={rtUnit}
              xRange={p.xRange}
              // v0.9.799 — SAF route kırılımı.
              items={rtView.items}
              note={rtNote}
              // Hata ve boşluk AYRI: biri sorgu patladı, öteki bu süzgeçte veri yok.
              // Metrik adı üst okumadan gelir: o düştüyse "metrik yok" değil "okunamadı".
              error={rtAvgQ.isError || isUnread(metricTputQ)
                ? ((rtAvgQ.error ?? metricTputQ.error) instanceof Error ? (rtAvgQ.error ?? metricTputQ.error)!.message : tl('ov.metricQueryFail', lang))
                : undefined}
              emptyReason={!rtAvgQ.isError && !isUnread(metricTputQ) && !rtAvgQ.isLoading && rtView.items.length === 0
                ? tl(metricName ? 'ov.noData' : 'ov.noSvcMetric', lang)
                : undefined}
              emptyHint={metricName ? `${metricName} · service.name = ${service}${podPart}` : undefined}
              queryText={`avg(${metricName || '?'}) by (${rtGroupBy}), service.name="${service}"${pod ? `, ${podLabel || '?'}="${pod}"` : ''}, step=${rtStep}s`
                + (rtAvgQ.isError ? tf('ov.qErr', lang, { e: String(rtAvgQ.error) }) : '')}
              regions={p.regions} onRegionClick={p.onRegionClick}
              onZoom={p.onZoom} onZoomReset={p.onZoomReset} syncKey={p.syncKey}
            />
          </Suspense>
        )}
      </MetricPanel>
      <MetricPanel compact menuOnly suppressMenu title={uiT('ui.m.throughput')} metricQuery={p.tputQuery}>
        {(doorway) => (<>
          {/* v0.9.736 (operatör düzeni): METRİK throughput (route kırılımı). */}
          <Suspense key="tput-metric-v2-main" fallback={<Spinner />}>
            <CorePanelMultiLazy
              title={tl('login.http.throughput', lang)}
              menuExtra={doorway}
              storageKey={`ov-throughput-metric-v2${sfx}`}
              loading={metricTputQ.isLoading}
              note={m.scopeNote}
              error={isUnread(metricTputQ) ? `${tl('ov.tputErr', lang)} ${metricTputQ.error instanceof Error ? metricTputQ.error.message : ''}`.trim() : undefined}
              emptyReason={metricTputQ.data?.scopeEmpty ? tl('ov.noData', lang) : undefined}
              height={RED_CHART_HEIGHT} xRange={p.xRange} onExpandClick={p.onTputExpand}
              ghostItems={p.ghosts?.tput}
              unit="reqps"
              items={(metricTputQ.data?.series ?? []).map((s0) => ({
                series: [s0],
                // v0.10.369 — BOŞ route anahtarı Response time grafiğiyle aynı adı alır.
                name: s0.groupKey?.length ? routeSeriesName(s0.groupKey, split, lang)
                  : tf('ov.tputSeries', lang, { by: metricTputQ.data?.matchedBy ?? 'job' }),
                role: 'data' as const,
              }))}
              regions={p.regions} onRegionClick={p.onRegionClick}
              onZoom={p.onZoom} onZoomReset={p.onZoomReset}
              syncKey={p.syncKey}
              queryText={`metric=${metricTputQ.data?.metric ?? '?'} · instrument=${metricTputQ.data?.instrument ?? '?'} · ${tl('ov.match', lang)}=${metricTputQ.data?.matchedBy ?? '?'}${podPart} · mdp=${p.redMdp}`}
            />
          </Suspense>
          {/* v0.9.683 — HATA DURUMU: uç 500 dönünce sebep yazılır; eski seri duruyorsa altında, yoksa grafiğin içinde. */}
          {metricTputQ.isError && !isUnread(metricTputQ) && (
            <div style={{
              marginTop: 8, padding: '8px 10px', borderRadius: 6,
              background: 'var(--bg2)', border: '1px solid var(--border)',
              fontSize: 11.5, lineHeight: 1.5, color: 'var(--text2)',
            }}>
              <b>{tl('ov.tputErr', lang)}</b>
              <div style={{ color: 'var(--text3)', marginTop: 4 }}>
                {metricTputQ.error instanceof Error
                  ? metricTputQ.error.message : tl('ov.unknownErr', lang)}
              </div>
            </div>
          )}
          {/* v0.9.665 — TANILAMA: "metrik yok" ile "desen tutmadı" ayrı. */}
          {metricTputQ.data && metricTputEmpty && !metricTputQ.data.scopeEmpty && (
            <details>
              <summary>{tl('ov.whyEmpty', lang)}</summary>
              <MetricThroughputNote d={metricTputQ.data} />
            </details>
          )}
        </>)}
      </MetricPanel>
    </>
  );
}
