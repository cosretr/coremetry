import { apiErrorText } from '@/lib/apiErrorText';
import { readErrorMessage } from '@/lib/readError';
import { RATE_WINDOW_FLOOR_S, statusCodeRateQuery, statusCodeSeries, totalRequestsQuery, scalarOf, HTTP_METRICS_POINTS, windowRange, infraHiddenCountQuery, infraHiddenCount } from '@/lib/httpMetrics';
import { useShowInfraRoutes, withInfraExclude, infraRouteRegexBody } from '@/lib/infraRoutes';
import { InfraRoutesToggle } from '@/components/coremetry/InfraRoutesToggle';
import { ClusterSplitToggle } from '@/components/coremetry/ClusterSplitToggle';
import { useClusterSplit } from '@/lib/clusterSplit';
// v0.10.1360 — metrik karoları pencere değeri (HTTP Metrics sekmesiyle aynı sorgu + kanca).
import { useHttpPromql, useRedFamily, sectionEnvScope } from '@/lib/queries/httpMetrics';
// v0.10.1429 — RED ailesi (HTTP / gRPC): yalnız gRPC sunan serviste karolar, durum kodu, toplam istek ve
// /metric-red + /metric-throughput gRPC ailesinden; ikisi varsa HTTP + "gRPC de var" (toplanmaz).
import { pickFamilySection, familyBadgeSuffix, familyUnknownNote, metricRedFamilyParam } from '@/lib/redFamily';
// v0.10.1377 — metrik kipi env süzgeci VM PromQL'inde (karolar + /metric-red aynı çözücü).
import { httpEnvScopeNote, httpEnvScopeReady } from '@/lib/httpEnvScopeNote';
import { HttpEnvScopeBand } from './httpMetricsViz';
import { overviewWindowItems, overviewWindowKpi, overviewWindowOffsetSec, overviewWindowSec } from './overviewWindowKpi';
import { metricsHref as sharedMetricsHref } from '@/lib/metricsLink';
import { useEffect, useId, useMemo, type ReactNode } from 'react';
import { downsampleBuckets } from '@/lib/sparkline';
import { useNavigate, useSearchParams } from 'react-router';
import { useQuery } from '@tanstack/react-query';
import type { Service, TimeRange, SpanMetricSeries, OperationSummary, AnomalyEvent } from '@/lib/types';
import { timeRangeToNs, rangeToSince } from '@/lib/utils';
import { api } from '@/lib/api';
import { clusterDSL, dslService, entryLatencyDSL, envDSL } from '@/lib/entrySpans';
import { panelMaxDataPoints } from '@/lib/chartStep';
import { useServiceDeploys, useAnomalyEvents, useAnomalySilences, useCreateAnomalySilence, usePutAnomalyVerdict } from '@/lib/queries';
import { windowAnomalies, anomalyRegions, silencedSet } from '@/lib/anomalyRegions';
import { isMLAnomaly, mlEventHref } from '@/lib/anomalyHref';
import { anomalyEventSilenceBody } from '@/lib/inboxDrawer';
import { readBandsParam, writeBandsParam } from '@/lib/bandsParam';
import { toast } from '@/lib/toast';
import { t, t as tl, tf, useLang, uiT } from '@/lib/i18n'; // v0.10.2315 — genel bakış metni arayüz dilinde (ov.*; TR aynı)
import { RED_CHART_HEIGHT } from '@/lib/chart/redChart';
import type { ChartTimeRegion } from '@/lib/chart/overlays';
import { redHasServiceSeries } from '@/lib/metricRedSeries';
import { LinkButton } from '@/components/ui';
import { AnomalyWindowTable } from '@/features/anomalies/AnomalyWindowTable';
// v0.10.162 — çekmece TEMBEL: CopilotExplain/RootCauseRibbon/LogsHistogram'ı en sıcak sayfanın chunk'ına sokmasın (yalnız satır tıkında yüklenir).
const AnomalyDetailDrawerLazy = lazy(() => import('@/features/anomalies/AnomalyDetailDrawer').then(m => ({ default: m.AnomalyDetailDrawer })));
import { useAuth } from '@/components/AuthProvider';
import { PanelTitle } from '@/components/ui/PanelTitle';
// ChartLine — throughput memo'sunun taşıyıcı şekli (eski ChartCard'dan; ChartCard
// ve OverviewChart ölü kod olarak silindi).
interface ChartLine { series: SpanMetricSeries[]; color: string; label: string; values?: (number | null)[] }
import { STORAGE_KEYS } from '@/lib/storage';
import { useCompareParam } from '@/lib/chart/useCompareParam';
import { CompareToggle } from '@/components/charts/CompareToggle';
import { compareOffsetNs, ghostItemsFrom } from '@/lib/chart/compareParam';
import { okErrorPoints } from '@/lib/chart/redBands';
import { compareGhostLabel, liveGrid, overviewMetricGhosts, priorWindowEmpty } from './overviewCompareGhost';
import { scopedChartTitle, scopeTitleTip } from './charts/scopeTitle';
import { secondSeries, useSecondTrend } from '@/lib/secondTrend';
import { dbTrendPanelTitle } from '@/pages/databases/trendBucket';
import { sumSeries } from './charts/throughputTotal';
import { RouteMetricCards, useRouteMetrics } from './RouteMetricCards';
// v0.9.708 — CorePanel LAZY: @grafana/* vendor ağırlığı (~126 KB gzip)
// yalnız panel gerçekten çizilirken iner. Statik import her sayfanın
// vendor chunk'ını 35 KB→1 MB yapıyordu — ölçüldü.
import { lazy, Suspense } from 'react';
import { Spinner } from '@/components/Spinner';
const CorePanelMultiLazy = lazy(() =>
  import('@/components/chart/corePanelEntry').then(m => ({ default: m.CorePanelMulti })));
import {
  metricAvgToMs,
} from './charts/routeSeries';
import { OpsCard, DbCard } from './OverviewTables';
import type { DataTableStateProps } from '@/components/ui/DataTable';
import { TopEndpointsCard } from './TopEndpointsCard';
import { MetricPanel } from '@/components/MetricPanel';
import { ServiceNeighbors } from '@/components/ServiceNeighbors';
import { metricQuery, type MetricQuery } from '@/lib/metricQuery';
import { LastReleaseSentence } from '@/components/coremetry/LastReleaseSentence';
import { errorPct, errorTotals, kpiDelta, kpiState, kpiTrend, lastOf, stepOf, totalsFromSteps, vals, type KpiDelta, type KpiState, type KpiTotals } from './overviewKpi';
import { compact, count, decimal, fixed } from '@/lib/format/number';
import { duration } from '@/lib/format/duration';
import { percent } from '@/lib/format/percent';
import { serverText } from '@/lib/serverText';
import { QueryErrorInline } from '@/components/QueryError';
import { unreadParts } from '@/lib/unreadParts';

// Service Overview (v0.7.92+) — Dynatrace-style at-a-glance APM view, ported
// from the design handoff. The new tab on /service?name=<svc> (becomes the
// default once complete). Reuses the service-bundle data Service.tsx already
// fetched (info); the RED series for the KPI sparklines + charts
// come from one batched span-metric call here.
//
// v0.8.366 — operator-requested trim: the bottom Instances +
// "Recent problems & events" cards are gone (problems already
// surface via the banner/chips, instances live on /hosts), and the
// flat two-column Neighbors block is replaced by the richer
// ServiceNeighbors panel that used to open the Details tab.

// v0.9.257 — the local SINCE_MAP is gone; rangeToSince() in lib/utils.ts
// replaces it. This copy had drifted from the correct ones in Service.tsx /
// ServiceBacktrace.tsx: it mapped '2d'→'2d' and '7d'→'7d', which Go's
// time.ParseDuration rejects, so the neighbours panel silently rendered the
// endpoint's 1h default for a 2d/7d selection. '30d' was missing entirely
// and fell through the same `?? '1h'` hole.
//
// v0.10.1408 — tavan 24h → 30d: ServiceNeighbors artık ham `spans` örneklemi
// değil topology_edges_5m okuyor (Topology sekmesiyle aynı), yani geniş
// pencere ucuz ve panel sayfanın penceresini — Top DB statements tablosuyla
// aynı aralığı — gösterir. Tavan sunucunun serviceNeighborsMaxSince'iyle
// aynı; rangeToSince `capped` raporlar, panel daralttığını SÖYLER.
export const NEIGHBORS_CAP_S = 2_592_000;

/** Üç karonun adı (okunamayan bölüm satırı için). */
export type OverviewTile = 'avgTime' | 'throughput' | 'errorRate';

interface Props {
  windowNs?: { from: number; to: number };
  service: string;
  range: TimeRange;
  info: Service | null;
  operations: OperationSummary[];
  // v0.10.973 — tablo standardı T12 (tarif P6): Operations kartının durum
  // satırı. Service.tsx hesaplar (bundle hatası → hata, yoksa boş); kart
  // operasyonları prop olarak aldığı için ikisini kendisi ayıramaz.
  opsState?: Omit<DataTableStateProps<OperationSummary>, 'dt'>;
  // v0.9.377 (redesign D1) — bundle'ın giriş-span endpoint slotu.
  endpoints?: import('@/lib/types').EndpointRow[];
  // v0.8.534 — drag-zoom on any Overview chart → parent maps to the global
  // ?range=. Passed down to every ChartCard/OverviewChart (mirrors the
  // sibling Performance/ServiceCharts wiring in Service.tsx).
  onZoom?: (fromSec: number, toSec: number) => void;
  // Grafana-parite M1 — çift-tık: Service.tsx zoom geri-yığınını pop eder.
  onZoomReset?: () => void;
  // v0.9.83 — sorgu penceresi (unix sec): x-ekseni pencereye sabitlenir.
  xRange?: { from: number; to: number } | null;
  // env(a), v0.9.1041 — global Topbar picker. Narrows BOTH the span RED
  // (seriesQ/latencyQ DSL) AND the metric-derived Response time
  // (metricQueryFull filters) + Throughput (serviceMetricThroughput) so
  // the five headline tiles + three RED charts win env together — never
  // some env-scoped and some all-env (the ikili-hâl the brief forbids).
  env?: string;
  // v0.10.2721 (H19) — ?cluster= seçimi: karolar ve grafikler ortamla aynı yoldan daralır.
  cluster?: string;
  // Yeni görünüm (entityTrio) servis sayfası: yalnız "golden signals" bölümü
  // (karolar + kontrol satırı + üç grafik + bant tıklamasının çekmecesi) çizilir;
  // penceredeki anomaliler tablosu orada Problemler sekmesindedir (operatör 2026-11-28),
  // çizilir; giriş noktaları / bağlam o sayfanın kendi sekmelerinde.
  // Verilmezse (klasik /service) çıktı değişmez.
  goldenOnly?: boolean;
  // Grafik bantlarına eklenen ek işaretler (yeni görünüm: rollout'lar, sabit an);
  // klasik deploy ▼ + anomali bantlarından SONRA. Verilmezse çıktı değişmez.
  extraRegions?: ChartTimeRegion[];
  // v0.10.2721 — kontrol satırı ile grafikler arasındaki cümle (yeni servis sayfası). Verilmezse çıktı değişmez.
  lead?: ReactNode;
  /** v0.10.2721 — okunamayan karolar; üst sayfa sekmelerin üstündeki satırda adlarını yazar. */
  onUnread?: (tiles: OverviewTile[]) => void;
}

// Full-bleed gradient sparkline pinned to the bottom of a KPI tile. Inline
// SVG (the existing Sparkline pattern), stretched to the tile width via
// preserveAspectRatio="none"; gradient fill 28%→0% of the series colour.
function OvSparkline({ data, color }: { data: number[]; color: string }) {
  const gid = useId();
  if (data.length < 2) return null;
  const W = 120, H = 34, pad = 2;
  const mn = Math.min(...data), mx = Math.max(...data), rng = mx - mn || 1;
  const xs = (i: number) => pad + (i / (data.length - 1)) * (W - pad * 2);
  const ys = (v: number) => H - pad - ((v - mn) / rng) * (H - pad * 2 - 2);
  const line = data.map((v, i) => `${i ? 'L' : 'M'}${xs(i).toFixed(1)},${ys(v).toFixed(1)}`).join(' ');
  const area = `${line} L${xs(data.length - 1).toFixed(1)},${H} L${xs(0).toFixed(1)},${H} Z`;
  return (
    <svg className="ov-spark" viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none" aria-hidden="true">
      <defs>
        <linearGradient id={gid} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0%" stopColor={color} stopOpacity="0.28" />
          <stop offset="100%" stopColor={color} stopOpacity="0" />
        </linearGradient>
      </defs>
      <path d={area} fill={`url(#${gid})`} />
      <path d={line} fill="none" stroke={color} strokeWidth="1.6" vectorEffect="non-scaling-stroke"
        strokeLinejoin="round" strokeLinecap="round" />
    </svg>
  );
}

function KpiTile({ lab, val, unit, accent, spark, delta, note, sub, why }: {
  lab: string; val: string; unit?: string; accent: string; spark?: number[];
  delta?: KpiDelta | null;
  // v0.9.240 — hover text stating WHAT the number is measured over. Latency
  // tiles carry the entry-span scope so the definition isn't folklore.
  note?: string;
  // v0.9.798 — İKİNCİL SATIR: karonun büyük sayısıyla AYNI kavramın
  // başka bir kaynaktan/agg'den okunmuş hâli. Bugünkü tek tüketici
  // "P99 (span)" — Response time karosu metrik AVG'ye geçince kuyruk
  // görünürlüğü kaybolmasın diye (metrikten P99 prod'da VERİLEMEZ:
  // bucket_bounds yok, v0.9.774'ün kökü).
  //
  // Ayrı ve küçük bir prop olması bilinçli: bu satır tek commit'le geri
  // alınabilir olmalı — kaldırıldığında karo bugünkü hâline döner.
  sub?: string;
  /** v0.10.2721 — değer yokken nedeni ("istek yok" / "okunamadı"). */
  why?: string;
}) {
  // Renk yalnız gerçek dönem kıyasında ve yalnız kötüleşmede (v0.10.929 K5);
  // aralık içi eğilim renksizdir (v0.10.2721, H11).
  const deltaCls = delta ? `ov-delta ${delta.bad ? (delta.dir === 'down' ? 'down bad' : 'up') : 'flat'}` : '';
  const lang = useLang();
  return (
    <div className="card ov-kpi" title={note}>
      <div className="ov-kpi-accent" style={{ background: accent }} />
      <div className="ov-lab">{lab}</div>
      <div className="ov-val">{val}{unit && <span className="ov-unit">{unit}</span>}</div>
      {delta && (
        <div className={deltaCls}>
          {delta.dir === 'up' ? '▲' : delta.dir === 'down' ? '▼' : '—'} {delta.unit === 'pt'
            ? tf('ov.kpi.pt', lang, { v: fixed(delta.value, 2, lang) }) : percent(delta.value, lang, { from: 'pct', digits: 1 })}
        </div>
      )}
      {(why ?? sub) && (
        <div data-why={why ? '' : undefined} style={{ fontSize: 'var(--fs-xs)', color: 'var(--text3)', marginTop: 2, lineHeight: 1.35 }}>
          {why ?? sub}
        </div>
      )}
      {spark && spark.length > 1 && <OvSparkline data={spark} color={accent} />}
    </div>
  );
}

// ChartCard v0.9.87'de charts/ChartCard.tsx'e taşındı (Runtime paneli de kullanır).

export function ServiceOverview({ service, range, windowNs, info, operations, opsState, endpoints = [], onZoom, onZoomReset, env = '', cluster = '', goldenOnly = false, extraRegions, lead, onUnread }: Props) {
  // v0.8.480 — üst sayfa pencereyi çözdüyse AYNISI kullanılır: RED
  // prefetch'in RQ anahtarı ancak böyle tutar (timeRangeToNs göreli
  // aralıkta Date.now()'a bağlı, iki ayrı hesap anahtar kaçırır).
  const lang = useLang();
  const computed = useMemo(() => timeRangeToNs(range), [range]);
  const { from, to } = windowNs ?? computed;
  // Neighbours window — clock-free, but hoisted so the two props read one
  // computation instead of two calls that could drift apart.
  const nb = rangeToSince(range, NEIGHBORS_CAP_S);
  const windowSec = Math.max(1, (to - from) / 1e9);
  // v0.9.83 — grafiklerin x-ekseni sorgu penceresine sabitlenir (madde 2).
  const xRange = useMemo(() => ({ from: from / 1e9, to: to / 1e9 }), [from, to]);
  // Grafana-parite M1 — ServiceCharts.tsx ile AYNI sync key: Service
  // sayfasındaki TÜM grafikler (Overview RED üçlüsü + Details/Performance)
  // tek crosshair'le birlikte gezinir.
  const chartSync = `service:${service}`;

  // One batched span-metric call: rate + error_rate + p99 + p50 over the
  // same WHERE (service.name = svc). Feeds the KPI sparklines + RED charts.
  // v0.9.391 (Faz B) — mdp: 3 kolonlu panel bütçesi; Service.tsx prefetch
  // AYNI formül + AYNI key'i üretir (parite şart — ölçülmüş ref değil,
  // viewport türevi; gerekçe panelMaxDataPoints yorumunda). select: zarfın
  // series'ini soyar — tüketici gövdeleri değişmeden kalır, stepSeconds
  // gerektiğinde d'den okunur.
  const redMdp = panelMaxDataPoints(3);
  // v0.10.316 (chart-layer Dilim 2.3b, Overview) — önceki-dönem hayaleti.
  // ?compare= ServiceCharts/Pod ile AYNI sözleşme ve AYNI tohum anahtarı
  // (Details ↔ Overview sekmeleri aynı URL'yi paylaşır). Açıkken span RED
  // batch'i kaydırılmış pencereyle bir kez daha çekilir; hayalet YALNIZ
  // span türevli "Failure rate · trace" paneline biner — metrik route
  // kırılımı panelleri hayalet almaz (N kesikli çizgi okunmaz; operatör
  // canlı "Toplam" çizgisini bile kaldırmıştı, v0.9.799).
  // v0.10.2490 (Operator-reported: "Compare to çalışmıyor") — metrik kipinde
  // üç grafik de TEK kesikli "önceki pencere" toplam çizgisi alır
  // (overviewCompareGhost.ts; kaydırılmış /metric-red yanıtı, ek istek yok).
  const [compare, setCompare] = useCompareParam({ seedKey: STORAGE_KEYS.svcChartsCompare });
  const compareOff = compareOffsetNs(compare, from, to);
  const ghostEnabled = compareOff > 0;
  // v0.10.337 (operatör: "service overview'da en üstte ... Victoria'ya
  // bağlayabilir miyiz"; VM ana metrik deposu dilim 2) — RED üçlüsü
  // METRİKTEN: ?src=metric (Endpoints ile aynı anahtar, replace:true;
  // Copy link aynı kipi açar). Response time (avg) + Throughput karoları
  // zaten metrikten (v0.9.798); bu kip P50/P95/P99, Failure rate ve
  // Failure rate grafiğini de /metric-red'den okur.
  // v0.10.359 (operatör, prod ekranı: "bu hali ok, default olsun") — VARSAYILAN
  // METRİK: ?src yoksa metrik denenir; metrik çözülemezse (metricExists=false)
  // sayfa kendiliğinden span'a döner ve rozet söyler. ?src=span eski görünüm,
  // ?src=metric zorlar. (VM dilim 4'ün Overview yarısı.)
  const [srcParams, setSrcParams] = useSearchParams();
  const srcParam = srcParams.get('src');
  const explicitSrc: boolean | null = srcParam === 'metric' ? true : srcParam === 'span' ? false : null;
  const wantMetric = explicitSrc ?? true;
  const setMetricMode = (v: boolean) => setSrcParams(prev => {
    const next = new URLSearchParams(prev);
    next.set('src', v ? 'metric' : 'span');
    return next;
  }, { replace: true });
  // v0.10.1429 — önce servisin RED ailesi (GET /red-family, 60 sn önbellek; ortam
  // eşleyicisi aile başına onun içinde). gRPC → /metric-red?family=grpc, karolar
  // rpc_server_duration_*; çözüm gelene dek metrik sorgusu yok (önce HTTP sonra gRPC yanıltır).
  const fam = useRedFamily(service, env, cluster, to, !!service && wantMetric);
  const famSec = pickFamilySection(fam);
  const family = famSec.family;
  const famGrpc = family.kind === 'grpc';
  const redFamParam = metricRedFamilyParam(family); // v0.10.2434 — gRPC | http_legacy | spanmetrics
  // v0.10.2434 (operatör onaylı) — tesisat rotaları (health / scrape / ping) metrik
  // RED toplamlarından ve rota grafiklerinden varsayılan dışlanır; ?infra=1 gösterir.
  const [showInfra] = useShowInfraRoutes();
  const [byCluster] = useClusterSplit();
  const infraEx = useMemo(() => withInfraExclude([], showInfra), [showInfra]);
  const infraOpt = showInfra ? { infra: true } : {};
  const famOpt = { ...(famGrpc ? { family: 'grpc' as const } : family.id === 'http_legacy' ? { family: 'http_legacy' as const } : {}), ...infraOpt }; // v0.10.2434 — throughput: + eski semconv, tesisat süzgeci
  const redFamOpt = { ...(redFamParam ? { family: redFamParam } : {}), ...infraOpt };
  const metricRedQ = useQuery({
    queryKey: ['service-metric-red', service, from, to, redMdp, env, family.id, showInfra, cluster],
    queryFn: () => api.serviceMetricRED(service, from, to, redMdp, { rateWindow: RATE_WINDOW_FLOOR_S, env: env || undefined, cluster: cluster || undefined, ...redFamOpt }),
    enabled: !!service && wantMetric && fam.ready,
    staleTime: 30_000,
  });
  // Otomatik kipte metrik yoksa span: sorgu bitene dek metrik varsayılır
  // (karolar zaten yükleniyor). Zorlanmış metrikte (?src=metric) hep metrik.
  // v0.10.2419 (operatör, yerel ledger-service ekranı: "burası böyle yazmasın")
  // — metrik kurulumda var ama BU servise ait seri yoksa (ör. HTTP metriği
  // olmayan gRPC servisi) otomatik kip de span'a döner; boş grafik + teşhis
  // metni yerine span'den çizilir. ?src=metric yine zorlar.
  const metricMode = explicitSrc ?? (metricRedQ.data
    ? !!metricRedQ.data.metricExists && redHasServiceSeries(metricRedQ.data)
    : !metricRedQ.isError);
  // v0.10.1377 — env seçiliyken pencere karoları / durum kodu / toplam istek
  // sorguları VM ortam eşleyicisiyle süzülür (/metric-red sunucuda AYNI
  // çözücüyle süzer — iki yüzey aynı değerde). Çözüm gelene dek sorgu yok.
  const envScope = sectionEnvScope(famSec, fam, env, cluster);
  const envSel = envScope.envSel;
  const envReady = httpEnvScopeReady(envScope) && fam.ready;
  // v0.10.1253 (operatör) — metrik kipinde "Failure rate" yerine HTTP status
  // KODU başına istek hızı (VictoriaMetrics, HTTP Metrics sekmesiyle aynı
  // metrik). Seri yoksa (HTTP semconv metriği yayınlanmıyor) eski OK/Errors.
  const httpStatusQ = useQuery({
    queryKey: ['ov-http-status', service, from, to, envSel ?? '', family.id, infraEx.length],
    queryFn: () => api.httpMetricsPromql({ query: statusCodeRateQuery(service, Math.max(60, (to - from) / 1e9), envSel, family, infraEx), from, to, maxDataPoints: HTTP_METRICS_POINTS }),
    enabled: metricMode && envReady,
    staleTime: 30_000,
    retry: false,
  });
  const httpStatus = useMemo(() => statusCodeSeries(httpStatusQ.data, family), [httpStatusQ.data, family]);
  const showHttpStatus = metricMode && httpStatus.series.length > 0;
  // v0.10.1259 (operatör: "Failure rate yerine toplam istek sayısı") — metrik
  // kipinde hata oranı hesaplanamıyorsa (durum etiketi yok, "—") karo
  // penceredeki TOPLAM isteği gösterir (VM anlık sorgu, HTTP Metrics'le aynı).
  const totalReqQ = useQuery({
    queryKey: ['ov-http-total', service, from, to, envSel ?? '', family.id, infraEx.length],
    queryFn: () => api.httpMetricsPromql({ query: totalRequestsQuery(service, Math.max(60, (to - from) / 1e9), envSel, family, infraEx), from, to, maxDataPoints: HTTP_METRICS_POINTS, instant: '1' }),
    enabled: metricMode && envReady,
    staleTime: 30_000,
    retry: false,
  });
  // v0.10.2721 — main.tsx bütün sorgularda önceki cevabı ekranda tutar (keepPreviousData).
  // Karolar toplamı pencereye böler: eski pencerenin toplamı yeni süreye bölünmesin
  // diye yer tutucu cevap karolarda "bekliyor" sayılır (grafikler eskisi gibi).
  const totalReq = totalReqQ.isPlaceholderData ? null : scalarOf(totalReqQ.data);
  // v0.10.2434 — kaç tesisat rotası gizlendi (tek anlık sorgu; gösterilirken koşmaz; gRPC'de rota yok).
  const infraHiddenQ = useQuery({
    queryKey: ['ov-infra-hidden', service, from, to, envSel ?? '', family.id],
    queryFn: () => api.httpMetricsPromql({ query: infraHiddenCountQuery(service, Math.max(60, (to - from) / 1e9), infraRouteRegexBody(), envSel, family), from, to, maxDataPoints: HTTP_METRICS_POINTS, instant: '1' }),
    enabled: metricMode && envReady && !showInfra && !famGrpc,
    staleTime: 30_000,
    retry: false,
  });
  const infraHidden = infraHiddenCount(infraHiddenQ.data);
  // v0.10.1360 (operatör: yüzeyler arası tutarlılık) — Response time karosu +
  // "P99 (metrik)" alt satırı PENCERE değeri: HTTP Metrics sekmesi / endpoint
  // karolarıyla AYNI üretici (windowQueries({ app }, W) — anlık increase[W])
  // ve AYNI kanca (useHttpPromql → aynı RQ anahtarı, staleTime 30 sn, yoklama
  // yok — sayfanın kendi kadansı). Grafikler/sparkline'lar /metric-red adım
  // serisinde kalır. Compare açıkken önceki pencerenin avg'ı (offset =
  // sayfanın compare kaydırması; prior'da W) yalnız delta için.
  const ovWinSec = overviewWindowSec(from, to);
  const ovWinOffsetSec = overviewWindowOffsetSec(compareOff);
  const ovWinItems = useMemo(() => overviewWindowItems(service, ovWinSec, ovWinOffsetSec, envSel, family, infraEx), [service, ovWinSec, ovWinOffsetSec, envSel, family, infraEx]);
  const ovWin = overviewWindowKpi(useHttpPromql(ovWinItems, { from, to }, metricMode && !!service && envReady), family, lang);
  const metricAutoFellBack = explicitSrc === null && !!metricRedQ.data && !metricRedQ.data.metricExists;
  const metricRedGhostQ = useQuery({
    queryKey: ['service-metric-red', service, from - compareOff, to - compareOff, redMdp, env, family.id, showInfra, cluster],
    queryFn: () => api.serviceMetricRED(service, from - compareOff, to - compareOff, redMdp, { rateWindow: RATE_WINDOW_FLOOR_S, env: env || undefined, cluster: cluster || undefined, ...redFamOpt }),
    enabled: !!service && metricMode && ghostEnabled && fam.ready,
    staleTime: 30_000,
  });
  const metricErrorsUnknown = metricMode && !!metricRedQ.data?.errorsUnknown;
  const seriesQ = useQuery({
    // v0.9.723 — 180s rate penceresi (Grafana [3m] paritesi).
    // v0.9.844 — motor bayrağı anahtardan ÇIKTI, pencere SABİT: tek mod
    // kaldı. Service.tsx'in prefetch'i AYNI commit'te aynı şekli aldı
    // (ayrı düşerse prefetch ölür — v0.9.723 review bulgusu).
    queryKey: ['service-overview-red', service, from, to, redMdp, env, ...(cluster ? [cluster] : [])],
    queryFn: () => api.spanMetricBatch({
      from, to, maxDataPoints: redMdp,
      rateWindow: RATE_WINDOW_FLOOR_S,
      dsl: dslService(service) + envDSL(env) + clusterDSL(cluster),
      aggs: [
        { name: 'rate', agg: 'rate' },
        { name: 'error_rate', agg: 'error_rate' },
        { name: 'p99', agg: 'p99', field: 'duration_ms' },
        { name: 'p95', agg: 'p95', field: 'duration_ms' },
        { name: 'p50', agg: 'p50', field: 'duration_ms' },
      ],
    }),
    enabled: !!service && !metricMode, // v0.10.2721 — kaynak metrikken çizilmez, okunmaz
    staleTime: 30_000,
  });
  // v0.9.253 — seriesQ is now FALLBACK-ONLY. Every rendered RED number and
  // series reads the entry-scoped query below; this all-span one survives
  // solely to cover a service with no server/consumer spans at all (see
  // usingAllSpans). It keeps the MV fast path (no `kind` filter), so the
  // extra call is the cheap one of the pair. Its `s` / `redStatus` bindings
  // are gone because nothing renders from them any more — reintroducing
  // either is the tell that a panel has drifted back to all-span numbers.

  // v0.9.240 (operatör: "kafka 0.1ms olduğu için medyan hep 1ms çıkıyor") —
  // response-time artık GİRİŞ span'lerinden hesaplanıyor (server + consumer),
  // yani servisin kendi işi; yaptığı DB/HTTP çağrıları değil.
  //
  // v0.9.129 aynı sorunu Kafka'yı çıkararak çözmeye çalışmıştı, ama yetmedi:
  // asıl kütle Kafka değil CLIENT span'leri. Operatörün prod servisinde en
  // yoğun operasyonlar 700K/440K/270K çağrılık SELECT'ler, hepsi 0.2-0.4ms —
  // gerçek istekler bu kalabalığın içinde binde birlik azınlık, medyan da
  // onların değil veritabanı çağrılarının medyanı oluyordu. Kanıt: Kafka
  // çıkarıldığı hâlde P50 hâlâ 0.59ms görünüyordu.
  //
  // consumer BİLEREK dahil — kuyruk mesajı işlemek de servisin kendi işi, ve
  // v0.9.129'un korumaya çalıştığı "kafka-consumer servis sıfır görünmesin"
  // kaygısını doğru şekilde karşılayan yer burası.
  //
  // v0.9.253 (operatör, GENEL İLKE: "giriş spanleri üzerinden hesaplansın
  // aynı dynatrace gibi") — throughput ve error rate de bu sorguya taşındı.
  // v0.9.240'ta bilerek dışarıda bırakılmışlardı çünkü etki büyüktü ve
  // ölçülmeden değiştirilmemeliydi: demo veride rps 1.6 → 0.2 (8× DÜŞER),
  // error rate %2.03 → %9.79 (5× ÇIKAR). İkisi de yanlış değil — servisin
  // KENDİ istekleri sayılınca hata oranı da o istekler üzerinden hesaplanır;
  // eski sayı, on binlerce 0.2ms'lik DB çağrısıyla seyreltilmiş olandı.
  //
  // Ek istek YOK: `kind` filtresi MV fast-path'ini zaten devre dışı bırakıyor
  // (service_summary_5m'de kind boyutu yok), yani bu sorgu hâlihazırda ham
  // span okuyordu. Aynı sorguya iki agg eklemek ek round-trip getirmiyor.
  // v0.9.665 (operatör isteği) — throughput METRİKTEN; Overview'un ikinci kaynağı
  // (Prometheus biçimli sayaç / histogram _count). v0.10.2530 — sorgu, Response time
  // route sorgusu ve iki kart RouteMetricCards'ta (pod Overview'u aynı bileşen).
  const routeM = useRouteMetrics({ service }, {
    from, to, redMdp, env, cluster, familyId: family.id, famGrpc, famOpt, showInfra, byCluster,
    enabled: !wantMetric || fam.ready, lang,
  });
  const { metricTputQ, routeDim, metricName, rtStep, rtFilters, rtAvgQ, rtUnit } = routeM;

  const latencyQ = useQuery({
    queryKey: ['service-overview-entry-red', service, from, to, redMdp, env, ...(cluster ? [cluster] : [])],
    queryFn: () => api.spanMetricBatch({
      from, to, maxDataPoints: redMdp,
      rateWindow: RATE_WINDOW_FLOOR_S,
      dsl: entryLatencyDSL(service) + envDSL(env) + clusterDSL(cluster),
      aggs: [
        { name: 'rate', agg: 'rate' },
        { name: 'error_rate', agg: 'error_rate' },
        { name: 'p99', agg: 'p99', field: 'duration_ms' },
        { name: 'p95', agg: 'p95', field: 'duration_ms' },
        { name: 'p50', agg: 'p50', field: 'duration_ms' },
        // Madde 4 sweep (operatör onayı) — latency paneline avg serisi;
        // default görünürlük avg+P50+P95 açık / P99 gizli (aşağıda
        // defaultLatencyHidden), kullanıcı lejant seçimi kalıcı ve ezer.
        { name: 'avg', agg: 'avg', field: 'duration_ms' },
        // v0.9.491 — v0.9.476'nın apdex agg'ı kaldırıldı (operatör:
        // "Service overview'de apdex'e gerek yok"); backend agg yaşıyor,
        // Explore'dan hâlâ sorgulanabilir.
      ],
    }),
    enabled: !!service && !metricMode, // v0.10.2721 — kaynak metrikken çizilmez, okunmaz
    staleTime: 30_000,
  });
  // v0.10.316 — hayalet çifti: canlı seçim (usingAllSpans) hangi popülasyonu
  // okuyorsa hayalet de onu okur; ikisi de yalnız compare açıkken.
  const seriesGhostQ = useQuery({
    queryKey: ['service-overview-red', service, from - compareOff, to - compareOff, redMdp, env, ...(cluster ? [cluster] : [])],
    queryFn: () => api.spanMetricBatch({
      from: from - compareOff, to: to - compareOff, maxDataPoints: redMdp,
      rateWindow: RATE_WINDOW_FLOOR_S,
      dsl: dslService(service) + envDSL(env) + clusterDSL(cluster),
      aggs: [
        { name: 'rate', agg: 'rate' },
        { name: 'error_rate', agg: 'error_rate' },
      ],
    }),
    enabled: ghostEnabled && !metricMode, staleTime: 30_000,
  });
  const latencyGhostQ = useQuery({
    queryKey: ['service-overview-entry-red', service, from - compareOff, to - compareOff, redMdp, env, ...(cluster ? [cluster] : [])],
    queryFn: () => api.spanMetricBatch({
      from: from - compareOff, to: to - compareOff, maxDataPoints: redMdp,
      rateWindow: RATE_WINDOW_FLOOR_S,
      dsl: entryLatencyDSL(service) + envDSL(env) + clusterDSL(cluster),
      aggs: [
        { name: 'rate', agg: 'rate' },
        { name: 'error_rate', agg: 'error_rate' },
      ],
    }),
    enabled: ghostEnabled && !metricMode, staleTime: 30_000,
  });
  // v0.9.240 — fallback. A pure batch / producer service emits no server and
  // no consumer spans, so the entry query legitimately returns nothing. Going
  // blank there would trade one wrong number for no number, so we fall back to
  // the all-span series (`s`, already fetched for throughput — no extra
  // request) and SAY SO in the panel instead of quietly changing what the
  // chart means.
  const entryHasData = (latencyQ.data?.series?.p50 ?? []).some(
    ser => (ser.points ?? []).some(p => p.value != null));
  const usingAllSpans = !metricMode && !latencyQ.isLoading && !latencyQ.isError && !entryHasData;
  // v0.10.337 — metrik kipinde seri haritası /metric-red'den; anahtarlar
  // spanMetricBatch ile aynı, tüketiciler değişmedi. Bilinmeyen (etiket /
  // birim) seri HİÇ gelmez, sıfır olarak değil.
  const lat: Record<string, SpanMetricSeries[] | null | undefined> | undefined =
    metricMode ? metricRedQ.data?.series : (usingAllSpans ? seriesQ.data : latencyQ.data)?.series;
  const latStatus: 'loading' | 'error' | 'ready' = metricMode
    ? (metricRedQ.isLoading ? 'loading' : metricRedQ.isError ? 'error' : 'ready')
    : (latencyQ.isLoading ? 'loading' : latencyQ.isError ? 'error' : 'ready');
  // What the RED panel is actually measuring — the KPI tiles, the scope badge
  // and (v0.9.483) the chart titles all read this ONE string. v0.9.253: it
  // describes throughput and failure rate too, not just latency; all three
  // read the same series. v0.9.483 — metin charts/scopeTitle.ts'e taşındı:
  // başlık eki ve açıklama tek yerden gelsin (ikisi ayrı yazılınca biri
  // güncellenip diğeri bayatlıyordu).
  const redNote = serverText(metricRedQ.data?.note, metricRedQ.data?.noteMsg, lang);
  const latScopeNote = metricMode
    ? (redNote ?? tl(metricRedQ.isError ? 'ov.src.metricErr' : 'ov.src.metricLoading', lang))
    : scopeTitleTip(usingAllSpans, lang);

  // v0.9.844 — v0.9.484'ün "Response time · operasyon kırılımı" görünümü ve
  // onu taşıyan ?rtops URL parametresi SİLİNDİ (v0.9.736 operatör düzeninin
  // gecikmiş kod karşılığı). URL'den bir seçim kalkarken tek risk eski bir
  // kayıtlı link: ?rtops=1 taşıyan bir URL artık YOK SAYILIR (parametre
  // okunmuyor), sayfa metrik panelini açar — kırık ekran değil, farklı
  // panel.
  const [searchParams, setSearchParams] = useSearchParams();
  // v0.9.742 (operatör tercihi) — metrik paneline tık Metrics sayfasına
  // götürür (tam ekran yerine); mevcut ?range korunur.
  const navigate = useNavigate();
  // v0.10.370 (operatör: "Overview'daki metrik grafiği artan trend
  // gösterirken üstüne basıp açılan Explore grafiği dümdüz") — kapı iki
  // paneli de throughput'un `_count` adıyla ve varsayılan `avg` ile
  // açıyordu: kümülatif sayacın ORTALAMASI (eksen "4.63 days"), hız değil.
  // v0.9.1274 dersinin kapı hâli: ad soruya göre çözülür — Throughput
  // `_count` + rate, Response time `rtMetric` + avg. /metrics?agg= zaten
  // taşınıyor (Metrics.tsx legacy dalı → metricCatalogueHref).
  // v0.10.512 (operatör: "Overview'da response time ms, Explore'da 0.2 gibi
  // saniye") — kapı RED'in BİLDİĞİ birimi de taşır (`unit=s`); Metrics.tsx
  // legacy dalı Explore seed'ine geçirir. VM kataloğu birimsiz olduğundan
  // Explore aksi hâlde ham saniye çiziyordu.
  // v0.10.1887 (operatör: "grafiğe tıkladığımda yeni Metrics sayfasında
  // açılamıyor, grafik yok; eskiden açılıyordu") — kapı metriğin TÜRÜNÜ de
  // taşır (`mtype=histogram`). Response time `rtMetric` histogram ailesinin
  // TABAN adıdır; tür olmadan yeni Metrics onu "gösterge" sanıp VM'de
  // karşılığı olmayan `avg(taban)` soruyordu.
  // v0.10.2346 — URL üretimi lib/metricsLink'e taşındı (HTTP / gRPC /
  // Messaging sekmeleri aynı üreticiyi kullanır; çıktı bayt bayt aynı).
  const metricsHref = (opts: { by?: string; metric: string; agg: 'rate' | 'avg'; unit?: string; mtype?: 'histogram' }) =>
    sharedMetricsHref({ service, rangeParam: searchParams.get('range'), range }, opts);
  const rtExploreHref = () => metricsHref({
    by: routeDim, metric: metricName, agg: 'avg', mtype: 'histogram',
    unit: metricRedQ.data?.latencyUnitKnown && metricRedQ.data.latencyUnit ? metricRedQ.data.latencyUnit : undefined,
  });
  const tputExploreHref = () => metricsHref({ by: routeDim, metric: metricTputQ.data?.metric ?? '', agg: 'rate' });
  // v0.9.844 — kırılım sorgusu (useRootOpLatency + opsStep + buildRootOpLines
  // projeksiyonu) ve SLO hata-bütçesi eşikleri (useSLOs → failureThresholds)
  // de bu panellerle birlikte gitti. Eşik çizgisi % eksenine aitti; kalan
  // Failure rate paneli req/s çiziyor, yani eşiği ORADA çizmek yanlış eksene
  // yatay çizgi koymak olurdu (geri isteniyorsa % eksenli ayrı panel dilimi).

  const deploysQ = useServiceDeploys(service, from, to);
  // The single deploy marker drawn on the charts = the latest deploy inside
  // the window (the design shows one ▼ flag).
  const deploy = useMemo(() => {
    const ds = (deploysQ.data ?? []).filter(d => d.timeUnixNs >= from && d.timeUnixNs <= to);
    if (!ds.length) return null;
    const latest = ds.reduce((a, b) => (b.timeUnixNs > a.timeUnixNs ? b : a));
    return { ns: latest.timeUnixNs, sec: latest.timeUnixNs / 1e9, label: latest.version };
  }, [deploysQ.data, from, to]);

  // v0.9.720 — v2 panellerinin deploy işareti: anlık olay → ince bant
  // (pencerenin %0.4'ü; clampRegion sıfır-genişliği eler, o yüzden
  // genişlik ŞART). drawTimeRegions zoom'la doğru konumlanır.
  const deployRegions = useMemo(() => {
    if (!deploy) return undefined;
    const spanSec = Math.max(1, (to - from) / 1e9);
    return [{
      fromSec: deploy.sec, toSec: deploy.sec + spanSec * 0.004,
      color: 'var(--purple)', label: `▼ ${deploy.label}`,
    }];
  }, [deploy, from, to]);

  // v0.10.162 — ANOMALİ bantları aynı `regions` kanalından (etüt seçenek A,
  // dilim 1: sıfır backend). /api/anomalies/events (bu servis,
  // pencerenin başından beri, en çok 200) + susturmalar; bant [startedAt, lastSeen],
  // tür rengi (lib/anomalyRegions.ts), sessiz → soluk. Deploy bandı önce,
  // anomali bantları sonra (çakışan bantlar bileşik boyanır; lane/hit-test
  // dilim 2). Altındaki tablo (AnomalyWindowTable) çakışmayı satır satır
  // ayırt eder; satır → mevcut AnomalyDetailDrawer (?anomaly=, replace:true).
  const anomaliesQ = useAnomalyEvents(true, { service, fromNs: from }); // v0.10.2721 — sunucuda servise süzülü
  const silencesQ = useAnomalySilences();
  const createSilence = useCreateAnomalySilence();
  const putVerdict = usePutAnomalyVerdict(); // v0.10.181
  const { user } = useAuth();
  const canEditAnomaly = user?.role === 'admin' || user?.role === 'editor';
  // Yeni görünümde (goldenOnly) düşen okumaları sayfanın kendi satırı söyler.
  const deploysUnread = unreadParts([[tl('svc.unread.deploys'), deploysQ]], lang);
  const bandsUnread = unreadParts([[tl('svc.unread.anoms'), anomaliesQ], [tl('svc.unread.silences'), silencesQ], [tl('svc.unread.deploys'), deploysQ],
    [tl('unread.mlEvents'), { isError: !!anomaliesQ.data?.failed?.includes('ml'), refetch: anomaliesQ.refetch }]], lang);
  const bandsNote = goldenOnly ? deploysUnread : bandsUnread;
  const windowEvents = useMemo(() => windowAnomalies(anomaliesQ.data?.items, service, from, to), [anomaliesQ.data, service, from, to]);
  const silenced = useMemo(() => silencedSet(silencesQ.data), [silencesQ.data]);
  // v0.10.170 — bantlar varsayılan KAPALI (?bands=1 açar; operatör "2 de olsun");
  // tablo her zaman, bantlar yalnız açıkken. Deploy ▼ anahtara bağlı değil.
  const bandsOn = readBandsParam(searchParams);
  const toggleBands = () => setSearchParams(prev => writeBandsParam(prev, !bandsOn, window.location.search), { replace: true });
  const chartRegions = useMemo(() => {
    const a = bandsOn ? anomalyRegions(windowEvents, silenced, from, to, lang) : [];
    // v0.10.2721 (H14) — üst sayfa da son sürümü işaretliyorsa tek bant kalır (buradaki).
    const dup = (extraRegions ?? []).findIndex(r => r.label === deployRegions?.[0].label);
    const x = (extraRegions ?? []).filter((_, i) => i !== dup);
    if (!deployRegions && a.length === 0 && x.length === 0) return undefined;
    const base = [...(deployRegions ?? []), ...a];
    return x.length ? [...base, ...x] : base;
  }, [deployRegions, windowEvents, silenced, from, to, bandsOn, lang, extraRegions]);
  const anomalyParam = searchParams.get('anomaly') ?? '';
  const inList = useMemo(() => (anomalyParam ? (anomaliesQ.data?.items ?? []).find(e => e.id === anomalyParam) ?? null : null), [anomalyParam, anomaliesQ.data]);
  // v0.9.465 deseni (streams.tsx rescueQ): ?anomaly= hedefi 24 s/200'lük zarfın
  // dışına düştüyse (paylaşılan link, 60 s sonra kayan liste) tek-olay ucundan çek.
  const rescueQ = useQuery({
    queryKey: ['anomaly-event-rescue', anomalyParam],
    queryFn: () => api.anomalyEvent(anomalyParam),
    enabled: !!anomalyParam && anomaliesQ.data !== undefined && !inList,
    staleTime: 60_000,
  });
  // v0.10.2080 — ML olayı (kind "ml:<dedektör>") eski çekmeceye girmez: kendi
  // tam sayfası (/anomalies/ml/<id>); ?anomaly=<ML kimliği> bağlantısı oraya döner.
  const drawerEvent = inList && isMLAnomaly(inList) ? null : inList ?? (rescueQ.data ?? null);
  useEffect(() => {
    if (inList && isMLAnomaly(inList)) navigate(mlEventHref(inList.id), { replace: true });
  }, [inList, navigate]);
  const openAnomaly = (id: string | null) => {
    const ev = id ? (anomaliesQ.data?.items ?? []).find(e => e.id === id) : undefined;
    if (ev && isMLAnomaly(ev)) { navigate(mlEventHref(ev.id)); return; }
    setSearchParams(prev => {
      const p = new URLSearchParams(prev);
      if (id) p.set('anomaly', id); else p.delete('anomaly');
      return p;
    }, { replace: true });
  };
  const muteAnomaly = async (e: AnomalyEvent, durationSec: number) => {
    // v0.10.1042 — gövde ORTAK kurucudan (lib/inboxDrawer anomalyEventSilenceBody):
    // fingerprint = OLAY KİMLİĞİ, sunucu iyi biçimli kimliği olduğu gibi saklar
    // (anomaly_extra.go silenceFingerprint). Eskiden `kind|pattern|service`
    // gidiyordu; log_template_new / behavior_change'te desen görüntü metni
    // olduğu için yeniden hesaplanan sha1 olayla hiç eşleşmiyordu.
    // v0.10.181 — «Değil» aynı zamanda karardır; v0.10.184 (inceleme #6): iki
    // yazım birlikte beklenir, biri düşerse operatör toast'la görür (sessiz no-op yok).
    const silenceBody = anomalyEventSilenceBody(e, durationSec);
    const results = await Promise.allSettled([
      silenceBody
        ? createSilence.mutateAsync({ ...silenceBody, reason: 'operator: değil (servis sayfası)' })
        : Promise.reject(new Error('anomaly id missing')),
      putVerdict.mutateAsync({ id: e.id, verdict: 'not_anomaly', kind: e.kind, pattern: e.pattern, service: e.service }),
    ]);
    const failed = results.map((r, i) => (r.status === 'rejected' ? tl(i === 0 ? 'ov.toast.partSilence' : 'ov.toast.partVerdict', lang) : null)).filter(Boolean);
    if (failed.length) toast.error(tf('ov.toast.notFail', lang, { what: failed.join(' + '), err: apiErrorText((results.find(r => r.status === 'rejected') as PromiseRejectedResult).reason) }));
  };
  const setVerdict = async (e: AnomalyEvent, verdict: 'anomaly' | 'not_anomaly') => {
    try { await putVerdict.mutateAsync({ id: e.id, verdict, kind: e.kind, pattern: e.pattern, service: e.service }); }
    catch (err) { toast.error(tf('ov.toast.verdictFail', lang, { err: apiErrorText(err) })); }
  };

  // v0.10.180 — banda tık → ?anomaly=<id> çekmecesi (deploy ▼ id taşımaz, no-op).
  const onRegionClick = (rg: ChartTimeRegion) => { if (rg.id) openAnomaly(rg.id); }; // CorePanel ref ile okur; memo gereksiz (inceleme #11)
  // Throughput series (OK vs Errors) derived from the MV-backed rate +
  // error_rate series — no extra query, no raw-spans scan (invariant #3).
  // Errors = rate × err%, OK = the remainder; the two add up to the total rate.
  // (A 4xx-vs-5xx split would need an HTTP-status MV dimension.)
  //
  // v0.9.844 — memo artık TEK liste döndürüyor (OK + Errors). Eskiden iki
  // vardı: `chart` (Toplam + Errors çizgileri) eski motorun ChartCard'ına,
  // `stats` alttaki tabloya gidiyordu. ChartCard dalı sökülünce `chart`
  // tarafının ve onu üreten istemci-toplamının tüketicisi kalmadı; kalan
  // panel iki seriyi rol renkleriyle (success/error) çiziyor. (v0.9.845 —
  // o toplayıcı, sumNullableSeries, öksüz kalınca silindi.)
  // ≤ 10 dk, trace kaynağı: OK / Errors çizgileri 1 saniyelik (lib/secondTrend.ts).
  // Kıyas hayaleti ve cluster süzgecinde sayfanın kendi serisi çizilir.
  const seconds = useSecondTrend(!metricMode && !ghostEnabled && !cluster && latencyQ.data
    ? { kind: 'service', service, env, entry: !usingAllSpans } : null, from, to);
  const sec = useMemo(() => secondSeries(seconds), [seconds]);
  const throughput = useMemo<ChartLine[]>(() => {
    // v0.9.253 — `lat` is the entry-scoped series when the service has entry
    // spans, and the all-span series when it doesn't (usingAllSpans). Reading
    // through it keeps throughput, error rate and latency on ONE population:
    // a chart showing entry-span latency above all-span throughput would be
    // two different services stacked on one card.
    const ratePts = lat?.rate?.[0]?.points ?? [];
    const erPts = lat?.error_rate?.[0]?.points ?? [];
    if (!sec && ratePts.length < 2) {
      // Tek nokta / veri yok — ayrıştıracak bir şey yok, ham hız çizilir.
      return [{ series: lat?.rate ?? [], color: 'var(--accent)', label: t('mxRed.total', lang) }];
    }
    const { ok, err } = sec ? { ok: sec.ok, err: sec.errors } : okErrorPoints(ratePts, erPts);
    const okLine: ChartLine = { series: [{ groupKey: [], points: ok }], color: 'var(--ok)', label: 'OK' };
    const errLine: ChartLine = { series: [{ groupKey: [], points: err }], color: 'var(--err)', label: t('ui.m.errors', lang) };
    return [okLine, errLine];
  }, [lat, sec, lang]);
  // v0.10.316 — Failure rate hayaleti: aynı band matematiği, kaydırılmış pencere.
  const latGhost: Record<string, SpanMetricSeries[] | null | undefined> | undefined = ghostEnabled
    ? (metricMode ? metricRedGhostQ.data?.series : (usingAllSpans ? seriesGhostQ.data : latencyGhostQ.data)?.series)
    : undefined;
  const failureGhost = useMemo(() => {
    const r = latGhost?.rate?.[0]?.points ?? [];
    const e = latGhost?.error_rate?.[0]?.points ?? [];
    if (r.length < 2) return undefined;
    const { ok, err } = okErrorPoints(r, e);
    return ghostItemsFrom([
      { name: 'OK', role: 'success', series: [{ groupKey: [], points: ok }] },
      { name: 'Errors', role: 'error', series: [{ groupKey: [], points: err }] },
    ], compareOff);
  }, [latGhost, compareOff]);

  // v0.10.2530 — metricTputEmpty (MetricThroughputNote koşulu) RouteMetricCards içinde.

  // v0.9.798 — metrik throughput'un toplamı: route serilerinin İSTEMCİ
  // tarafında toplamı. EK SORGU YOK ve gerekmiyor — rate TOPLANABİLİR
  // (istek/sn), route'ların toplamı servis genelidir.
  //
  // v0.9.799 (operatör netleştirmesi) — bu toplam artık YALNIZ KPI
  // KAROSUNU besliyor. v0.9.798 onu büyük panele de bir "Toplam" çizgisi
  // olarak koymuştu; operatörün kastı üstteki karolardı ("kalın çizgili
  // hali kötü, eski hali daha iyiydi"), grafik v0.9.796'daki saf route
  // kırılımına döndü. Karo–panel kaynak birliği KORUNUYOR: karo bu
  // toplamı, panel aynı sorgunun route serilerini çiziyor.
  const metricTputTotal = useMemo<SpanMetricSeries | null>(() => {
    const ser = metricTputQ.isPlaceholderData ? [] : metricTputQ.data?.series ?? [];
    return ser.length > 0 ? sumSeries(ser) : null;
  }, [metricTputQ.data, metricTputQ.isPlaceholderData]);

  // ── Response time · metrik (v0.9.774) — metrik adı (rtMetric), adım, süzgeç,
  // route kırılımlı avg sorgusu ve kırpma v0.10.2530'dan beri
  // RouteMetricCards.useRouteMetrics içinde (gerekçe yorumları orada).

  // ── Grupsuz (servis geneli) ortalama — KPI KAROSU için (v0.9.798) ────
  //
  // AYRI SORGU, ve bu pazarlık konusu DEĞİL: ortalama TOPLANMAZ ve
  // ortalanamaz. Route ortalamalarının ortalaması, 3 istek gören bir
  // route ile 3000 istek gören bir route'u eşit ağırlıklar — v0.9.776'nın
  // sunucuda düzelttiği hatanın (ortalamaların ortalaması) istemci
  // tarafındaki birebir ikizi olurdu. Grupsuz sorgu ise sunucuda
  // gözlem-ağırlıklı hesaplanır (sum(sum_value)/sum(count)), yani DOĞRU
  // servis geneli.
  //
  // v0.9.799 — bu seri GRAFİĞE İTEM OLARAK GİRMİYOR (operatör: büyük
  // panelde kalın "Toplam" çizgisi istenmiyordu, istenen üstteki
  // karoydu). Sorgu yaşıyor çünkü Response time KAROSUNUN değeri,
  // sparkline'ı ve vs-prior deltası ondan besleniyor — karo ile panelin
  // aynı METRİKTEN okuması v0.9.774'ün teşhisinin gereği.
  //
  // v0.9.797 sayesinde bu sayı TEMİZ: dışlama kuralları sunucuda
  // grupsuz sorgulara da uygulanıyor, yani healthcheck route'ları
  // ortalamayı aşağı çekmiyor.
  const rtTotalQ = useQuery({
    queryKey: ['service-rt-avg-total', service, metricName, from, to, rtStep, env, ...(env || cluster ? [rtFilters] : [])],
    enabled: !!metricName,
    staleTime: 30_000,
    queryFn: ({ signal }) => api.metricQueryFull({
      name: metricName,
      agg: 'avg',
      // groupBy YOK — servis geneli, gözlem-ağırlıklı.
      filters: rtFilters,
      from, to,
      step: rtStep,
    }, signal),
  });
  // Grupsuz sorgu tek seri döndürür; boşsa karo span türevli P99'a düşer.
  const rtTotalSeries = rtTotalQ.isPlaceholderData ? undefined : rtTotalQ.data?.series?.[0];

  // v0.10.2530 — rtUnit / rtNote RouteMetricCards.useRouteMetrics içinde.

  // v0.10.2490 — metrik kipinin üç hayaleti (RT avg / toplam hız / 5xx hızı)
  // kaydırılmış /metric-red yanıtından; compare kapalıyken {} (prop geçmez).
  const metricGhosts = useMemo(
    () => (metricMode && ghostEnabled
      ? overviewMetricGhosts(metricRedGhostQ.data?.series, compareOff, rtUnit, compareGhostLabel(compare, lang), {
        // Canlı grafiğin ızgarası (adımlar farklı; ayrı ızgara çizgileri noktalara böler).
        rt: liveGrid(rtAvgQ.data?.series), tput: liveGrid(metricTputQ.data?.series), err5xx: liveGrid(httpStatus.series),
      })
      : {}),
    [metricMode, ghostEnabled, metricRedGhostQ.data, compareOff, rtUnit, compare, lang, rtAvgQ.data, metricTputQ.data, httpStatus.series]);
  const ghostSettled = metricMode ? metricRedGhostQ.isSuccess : (usingAllSpans ? seriesGhostQ.isSuccess : latencyGhostQ.isSuccess);
  const ghostFailed = metricMode ? metricRedGhostQ.isError : (seriesGhostQ.isError || latencyGhostQ.isError);
  const noPriorData = metricMode
    ? priorWindowEmpty(ghostEnabled, ghostSettled, metricGhosts.rt, metricGhosts.tput, showHttpStatus ? metricGhosts.err5xx : failureGhost)
    : priorWindowEmpty(ghostEnabled, ghostSettled, failureGhost);

  // v0.9.170 (operatör-bildirimi: cluster çözülemeyen / metrik-yoğun
  // servislerde "bütün Service Overview boş"). Service-summary bundle (info)
  // null olsa da Overview BLANK dönmez — headline sayılar RED/latency
  // batch'inden türetilir (service.name üzerinden, cluster-BAĞIMSIZ); info
  // yalnız fallback. Böylece service_summary_5m'de satırı olmayan bir servis
  // bile veri varsa dolar, hiç yoksa boş-durum gösterir — asla tümden
  // boşalmaz. (Eski davranış: `if (!info) return null` → komple blank.)
  // v0.9.253 — GİRİŞ span serileri önce, `info` yalnız yedek (service_summary_5m
  // `kind` taşımaz: bütün span'ler). v0.10.2721 — yedek yalnız span kaynağında
  // (metrik adıyla span sayısı yazılmaz) ve cluster seçili değilken (özet onu bilmez).
  const redQ = metricMode ? metricRedQ : usingAllSpans ? seriesQ : latencyQ;
  const kpiLat = redQ.isPlaceholderData ? undefined : lat; // karoların serisi (yer tutucu değil)
  const infoFallback = !metricMode && !cluster && info && info.spanCount > 0 ? info : null;
  const p99Now = lastOf(vals(kpiLat?.p99));
  // 2026-12-19 (audit S4, D1 a) — karo kaynağını yazar: metrik 5xx (gRPC: sunucu hatası) ya da span payı (4xx dahil).
  const errTileLabel = tl(!metricMode ? 'err.name.span' : famGrpc ? 'err.name.metricGrpc' : 'err.name.metric', lang);

  // ── KPI karoları METRİKTEN (v0.9.798, operatör isteği) ───────────────
  //
  // Response time ve Throughput karoları artık altlarındaki METRİK
  // panelleriyle AYNI kaynaktan besleniyor. Sebep v0.9.774'ün kendi
  // teşhisinde yazılı: panel metrikten, karo span'den okuyunca ikisi
  // ayrışıyor ve operatör hangisine bakacağını bilemiyor ("panel boşken
  // karo dolu, en kötü kombinasyon").
  //
  // Response time karosunun agg'ı AVG, P99 DEĞİL — ve bu bir tercih
  // değil bir SINIR: metrikten P99 prod'da verilemez (metric_points
  // satırları bucket_counts taşıyıp bucket_bounds taşımıyor, sınırsız
  // kovadan yüzdelik hesaplanamıyor — v0.9.774'ün kökü). Karo bunu
  // etiketinde SÖYLÜYOR ("Response time · avg") ve kuyruk görünürlüğü
  // ikincil satırda span P99 olarak duruyor.
  //
  // METRİK BAĞI YOKSA karolar eski span davranışına DÜŞER (boş karo
  // YASAK) ve başlıklarına "· span" eki gelir — dürüstlük: sayı hangi
  // kaynaktan geliyorsa o yazar.
  const metricUnitRaw = metricTputQ.data?.metricUnit;
  // Response time · metrik: grupsuz (gözlem-ağırlıklı) avg serisi, ms'e
  // çevrilmiş. Birim tanınmazsa null → span'e düşülür (TAHMİN YOK).
  const rtAvgMsSeries = useMemo(() => {
    const pts = rtTotalSeries?.points ?? [];
    return pts
      .map(p => metricAvgToMs(p.value, metricUnitRaw))
      .filter((v): v is number => v != null);
  }, [rtTotalSeries, metricUnitRaw]);
  const rtAvgMsNow = lastOf(rtAvgMsSeries);
  // Throughput · metrik: route toplamının son değeri (kırılım kapalıysa
  // sunucu zaten tek seri döndürür ve toplamı kendisidir).
  const metricRpsSeries = useMemo(
    () => (metricTputTotal?.points ?? []).map(p => p.value),
    [metricTputTotal]);

  // Kaynak KARARI karo başına ayrı: metrik throughput'u eşleşmiş ama
  // response-time metriği birim taşımıyor olabilir. Tek bir "metrik modu"
  // bayrağı ikisini birbirine kilitlerdi ve biri yüzünden diğeri de
  // span'e düşerdi.
  // v0.10.1360 — metrik kipinde pencere avg'ı (HTTP Metrics ile aynı) önce;
  // yoksa son adım (etiketli). Span kipi DEĞİŞMEDİ (pencere sorgusu kapalı).
  // v0.10.2721 (H2/H3) — üç karo da seçili aralığın TAMAMI; değer yoksa nedeni
  // yazar, "0" yalnız ölçülmüş sıfırdır (overviewKpi.ts). Metrik kipinde pencere
  // sorguları, okunamazsa /metric-red adımlarının toplamı; span kipinde adım
  // toplamı. Yüzdelik toplanamaz: süre karosu o hâlde "son adım" yazar.
  // v0.10.368 / v0.10.1360 — kaynak kararı sonuca bağlı: sonuç gelene dek karo
  // bekler, önce başka sonra başka sayı göstermez.
  const spanStep = (usingAllSpans ? seriesQ.data : latencyQ.data)?.stepSeconds;
  const waits = (q: { isPending: boolean; isPlaceholderData: boolean }) => q.isPending || q.isPlaceholderData;
  // Kapalı sorgu (metrik adı yok) yer tutucuyla sonsuza dek beklemez.
  const loads = (q: { isLoading: boolean; isPlaceholderData: boolean; isFetching: boolean }) => q.isLoading || (q.isPlaceholderData && q.isFetching);
  const spanPending = !metricMode && (waits(latencyQ) || (usingAllSpans && waits(seriesQ)));
  const spanFailed = !metricMode && (latencyQ.isError || (usingAllSpans && seriesQ.isError));
  const latTotals = totalsFromSteps(kpiLat?.rate?.[0]?.points, kpiLat?.error_rate?.[0]?.points, metricMode ? metricRedQ.data?.stepSeconds : spanStep);
  const spanNone = spanFailed ? null : 0; // span sorgusu boş döndü = istek yok
  const redPending = metricMode && waits(metricRedQ);

  const rtWinAvgMs = metricMode ? ovWin.avgMs : null;
  const rtFromWindow = rtWinAvgMs != null;
  // İstek sayısı ölçülmüş sıfırsa eski bir adımın süresi gösterilmez.
  const noRequests = metricMode && totalReq === 0;
  const rtFromMetric = rtFromWindow || (rtAvgMsNow != null && !noRequests);
  const rtP99 = noRequests ? null : p99Now ?? infoFallback?.p99DurationMs ?? null;
  const rtValMs = rtFromWindow ? rtWinAvgMs : rtFromMetric ? rtAvgMsNow : rtP99;
  const rtLastStep = !rtFromWindow && (rtFromMetric || (p99Now != null && !noRequests));
  const rtTilePending = metricMode ? ovWin.avgPending || (!rtFromWindow && (loads(metricTputQ) || loads(rtTotalQ) || redPending || waits(totalReqQ)))
    : loads(metricTputQ) || loads(rtTotalQ) || (!rtFromMetric && spanPending);
  const rtState = kpiState({
    value: rtTilePending ? null : rtValMs, pending: rtTilePending,
    failed: metricMode ? !!ovWin.avgMissingFailed || rtTotalQ.isError || metricRedQ.isError : spanFailed,
    requests: metricMode ? totalReq : latTotals?.requests ?? spanNone,
  });
  const rtLabel = rtFromMetric || rtState !== 'ok'
    ? (rtLastStep && rtState === 'ok' ? tl('ov.rt.labelLast', lang) : metricMode || rtFromMetric ? tl('ov.rt.labelAvg', lang) : tl('ov.rt.labelP99Span', lang))
    : metricMode ? tl('ov.rt.labelP99Last', lang) : rtLastStep ? tl('ov.rt.labelP99SpanLast', lang) : tl('ov.rt.labelP99Span', lang);
  const msText = (v: number | null) => duration(v, lang);
  // "P99 (metrik)" alt satırı: pencere p99; yoksa /metric-red son noktası, "son adım" etiketiyle.
  const rtSub = rtState !== 'ok' || !rtFromMetric ? undefined
    : !metricMode ? (p99Now != null ? `P99 (span) · ${msText(p99Now)}` : undefined)
      : ovWin.p99Ms != null ? tf('ov.rt.subMetric', lang, { v: msText(ovWin.p99Ms) })
        : p99Now != null ? tf('ov.rt.subMetricLast', lang, { v: msText(p99Now) }) : undefined;

  // Throughput: metrik kipinde pencere toplamı ÷ pencere; span kipinde metrik
  // rota toplamı varsa o (altındaki grafikle aynı kaynak, v0.9.798), yoksa span.
  const tputFromMetric = metricMode || (metricTputTotal?.points.length ?? 0) > 0;
  const tputPending = metricMode ? waits(totalReqQ) || (redPending && !(totalReq != null && totalReq > 0))
    : loads(metricTputQ) || (!tputFromMetric && spanPending);
  const tputTotals: KpiTotals | null = metricMode
    ? (totalReq != null ? { requests: totalReq, errors: null } : latTotals)
    : tputFromMetric ? totalsFromSteps(metricTputTotal?.points, null, stepOf(metricTputTotal?.points)) : latTotals;
  const rps = tputPending ? null : tputTotals ? tputTotals.requests / (metricMode ? ovWinSec : windowSec) : infoFallback ? infoFallback.spanCount / windowSec : null;
  const tputState = kpiState({ value: rps, pending: tputPending, failed: metricMode ? totalReqQ.isError || metricRedQ.isError : spanFailed, requests: metricMode ? null : spanNone });
  const tputLabel = tputFromMetric || tputPending ? tl('ui.m.throughput', lang) : tl('ui.m.throughputSpan', lang);
  const tputSpark = tputFromMetric && metricRpsSeries.length ? metricRpsSeries : vals(kpiLat?.rate);

  // Hata: ad metrik derken değer span'den gelmez; durum etiketi yoksa oran yok.
  const errPending = metricMode ? redPending || waits(totalReqQ) || ovWin.err5Pending : spanPending;
  const errTotals = metricMode ? errorTotals(totalReq, ovWin.err5, latTotals) : latTotals;
  const errVal = errPending || metricErrorsUnknown ? null : errorPct(errTotals) ?? (latTotals ? null : infoFallback?.errorRate ?? null);
  const errState = kpiState({
    value: errVal, pending: errPending,
    failed: metricMode ? metricRedQ.isError || totalReqQ.isError || ovWin.err5Failed || metricRedQ.data?.statusState === 'unknown' : spanFailed,
    requests: errTotals ? errTotals.requests : metricMode ? totalReq : spanNone,
  });

  // Okunamayan karolar üst sayfaya: "avgTime,throughput,errorRate" (dizi kimliği değil, metin izlenir).
  const unread = [rtState === 'error' && 'avgTime', tputState === 'error' && 'throughput', errState === 'error' && 'errorRate'].filter(Boolean).join(',');
  useEffect(() => {
    onUnread?.(unread ? unread.split(',') as OverviewTile[] : []);
    return () => onUnread?.([]);
  }, [unread, onUnread]);

  // v0.10.2721 (H11) — Compare açıkken üç karo da önceki pencereye göre, iki
  // taraf AYNI yoldan (pencere ↔ pencere, adım ↔ adım); taban yoksa fark yok.
  // Kapalıyken aralığın başına göre renksiz eğilim.
  const ghostQ = metricMode ? metricRedGhostQ : usingAllSpans ? seriesGhostQ : latencyGhostQ;
  const latPrev = ghostEnabled && !ghostQ.isPlaceholderData ? totalsFromSteps(latGhost?.rate?.[0]?.points, latGhost?.error_rate?.[0]?.points, ghostQ.data?.stepSeconds) : null;
  const prevRequests = metricMode && totalReq != null ? ovWin.prevTotal : tputTotals && tputTotals === latTotals ? latPrev?.requests ?? null : null;
  const prevErrTotals = errTotals === latTotals ? latPrev : errorTotals(ovWin.prevTotal, ovWin.prevErr5, latPrev);
  const rtDelta = ghostEnabled ? kpiDelta(rtWinAvgMs, ovWin.prevAvgMs, 'pct', 'up')
    : kpiTrend(rtFromMetric ? rtAvgMsSeries : vals(kpiLat?.p99), 'pct');
  const tputDelta = ghostEnabled ? kpiDelta(tputTotals?.requests ?? null, prevRequests, 'pct', 'down') : kpiTrend(tputSpark, 'pct');
  const errDelta = ghostEnabled ? kpiDelta(errVal, errorPct(prevErrTotals), 'pt', 'up') : kpiTrend(vals(kpiLat?.error_rate), 'pt');
  const whyText = (st: KpiState) => (st === 'ok' || st === 'loading' ? undefined : tl(`ov.kpi.${st}`, lang));
  const shown = (st: KpiState, text: string) => (st === 'ok' ? text : st === 'loading' ? '…' : '—');
  // İpucu: aralık değeri olduğu + serinin son adımı (karodan kalkan sayı burada).
  const rangeTip = (st: KpiState, last: number | null, text: (v: number) => string) => (st !== 'ok' ? '' : `${tl('ov.kpi.range', lang)} ${last != null ? `${tf('ov.kpi.last', lang, { v: text(last) })} ` : ''}`);
  const rpsText = (v: number) => `${decimal(v, lang)} req/s`;
  // Ölçülmüş küçük oran "%0,00" (hata yok) gibi yazılmaz: "<%0,01".
  const pctText = (v: number) => (v > 0 && v < 0.005 ? `<${percent(0.01, lang, { from: 'pct', digits: 2 })}` : percent(v, lang, { from: 'pct', digits: 2 }));
  const infoTip = (used: boolean) => (used ? `${tl('ov.kpi.allSpans', lang)} ` : '');
  // Karo tooltip'i kaynağı TAM yazar — kapsam rozeti span kapsamını
  // anlatıyor ve metrik karosunda o rozet geçerli DEĞİL.
  // v0.10.1360 — pencere karosu kaynağını, pencereyi ve dört pencere değerini yazar.
  const rtTileNote = rtFromWindow
    ? rangeTip(rtState, rtAvgMsNow, msText) + tf('ov.rt.noteWin', lang, { name: family.names.count.replace(/_count$/, ''), w: windowRange(ovWinSec), svc: service })
      + ` · avg ${msText(ovWin.avgMs)} · P50 ${msText(ovWin.p50Ms)} · P95 ${msText(ovWin.p95Ms)} · P99 ${msText(ovWin.p99Ms)}`
      + (env || cluster ? ` · ${httpEnvScopeNote(envScope, lang)?.text ?? tl('ov.rt.noEnvFilter', lang)}` : '') // v0.10.1377
      + tl('ov.rt.noteTail', lang)
    : rtFromMetric
      ? tf('ov.rt.noteMetric', lang, { name: metricName, svc: service })
        + (rtLastStep ? tf('ov.rt.noteLast', lang, { why: (metricMode && ovWin.avgMissingReason) || tl('ov.rt.noWin', lang) }) : '')
      : (rtLastStep && rtState === 'ok' ? `${tl('ov.rt.noteP99Last', lang)} ` : '') + infoTip(p99Now == null && rtState === 'ok') + latScopeNote;
  const tputTileNote = rangeTip(tputState, lastOf(tputSpark), rpsText) + (tputFromMetric
    ? tf('ov.tput.note', lang, { name: metricTputQ.data?.metric || family.names.count, by: metricTputQ.data?.matchedBy ?? '?' })
    : infoTip(!tputTotals && tputState === 'ok') + latScopeNote);
  const errTileNote = rangeTip(errState, lastOf(vals(kpiLat?.error_rate)), pctText) + infoTip(!errTotals && errState === 'ok') + latScopeNote;
  const [rtNum, rtUnitText] = shown(rtState, msText(rtValMs)).split(' ');

  // "Every metric is a doorway" (Phase C) — canonical descriptors for each KPI
  // + RED chart. The SAME object that the panel carries is what the Explorer
  // re-opens via MetricPanel's ⋮ / body-click / `e`. filters ALWAYS pin the
  // focused service; KPI tiles use viz:'stat', RED charts use viz:'line'. The
  // descriptor only feeds the doorway — it does NOT drive the rendered numbers
  // (those stay the existing info.* / span-metric series, byte-identical).
  const svcFilter = { 'service.name': service };
  const mkThroughput = (viz: MetricQuery['viz']) =>
    metricQuery({ metric: 'calls_total', agg: 'rate', unit: 'rps', filters: svcFilter, viz, range });
  const mkFailureRate = (viz: MetricQuery['viz']) =>
    metricQuery({ metric: 'calls_total', agg: 'error_rate', unit: '%', filters: svcFilter, viz, range });
  const mkLatency = (agg: 'p50' | 'p95' | 'p99', viz: MetricQuery['viz']) =>
    metricQuery({ metric: 'duration_milliseconds_bucket', agg, unit: 'ms', filters: svcFilter, viz, range });
  // v0.9.774 — Response time GRAFİĞİNİN kapı tanımlayıcısı, KAROSUNUNKİ
  // değil. İkisi ayrı zincirden besleniyor (karo: dar rollup tDigest P99;
  // grafik: metrik avg, route kırılımlı) ve tek bir descriptor ikisini
  // birden temsil edemez. ⋮ menüsü panelin GERÇEK sorgusunu yansıtsın:
  // p99 yazıp avg çizmek, doorway'in vaadini ("aynı nesne hem çizer hem
  // açar") boşa çıkarırdı.
  const mkMetricResponseTime = () =>
    metricQuery({
      metric: metricName || 'duration_milliseconds_bucket',
      agg: 'avg', unit: 'ms', filters: svcFilter,
      groupBy: [routeDim], viz: 'line', range,
    });
  // v0.9.798 — KARONUN kapı tanımlayıcısı: grupsuz (servis geneli) avg,
  // stat vitrini. Grafiğinkinden AYRI olmak zorunda (yukarıdaki v0.9.774
  // gerekçesinin aynısı, bir seviye aşağıda): karo tek bir sayı
  // gösteriyor ve o sayı route kırılımından değil grupsuz sorgudan
  // geliyor. groupBy ile açılan bir Explore, karonun sayısını üretemez.
  const mkMetricResponseTimeTotal = () =>
    metricQuery({
      metric: metricName || 'duration_milliseconds_bucket',
      agg: 'avg', unit: 'ms', filters: svcFilter, viz: 'stat', range,
    });
  // v0.9.491 (operatör: "Service overview'de apdex'e gerek yok") — v0.9.476
  // Apdex karosu + grafiği kaldırıldı. Backend apdex agg'ı ve MV state'leri
  // yaşıyor; Explore'dan calls_total/apdex hâlâ sorgulanabilir.

  // Yeni görünümün dar karosunda 64px'e en çok 32 nokta; tepe kaybolmaz (kova en büyüğü). Klasik aynen.
  const calm = (v: number[] | undefined) => (goldenOnly && v && v.length > 32 ? downsampleBuckets(v, 32, 'max').map(x => x ?? 0) : v);
  const controls = (
      <>
        <select value={metricMode ? 'metric' : 'span'}
          onChange={e => setMetricMode(e.target.value === 'metric')}
          style={{ fontSize: 'var(--fs-xs)' }} aria-label={tl('ov.redSrc.aria', lang)}
          // v0.10.1360 — grafik = adım serisi, karo = pencere değeri.
          title={tl(metricMode ? 'ov.redSrc.metricTip' : 'ov.redSrc.spanTip', lang)}>
          <option value="span">{tl('ep.src.span', lang)}</option>
          <option value="metric">{tl('ep.src.metric', lang)}</option>
        </select>
        {metricMode && !famGrpc && <InfraRoutesToggle hidden={infraHidden} />}
        {metricMode && <ClusterSplitToggle />}
        <CompareToggle value={compare} onChange={setCompare} />
      </>
  );
  const notes = (
      <div style={{ display: 'flex', alignItems: 'center', gap: 6, marginBottom: 6, fontSize: 'var(--fs-xs)', color: 'var(--text2)', flexWrap: 'wrap', rowGap: 6 }}>
        {!goldenOnly && controls}
        <span style={{ color: 'var(--text3)' }}>{tl(`ov.cmp.${compare}`, lang)}</span>
        {ghostEnabled && <span style={{ color: 'var(--text3)' }}>{tl(metricMode ? 'ov.ghostNoteAll' : 'ov.ghostNote', lang)}</span>}
        {noPriorData && <span className="badge b-gray">{tl('ov.ghost.noPrior', lang)}</span>}
        {metricMode && metricRedQ.isError && <span className="badge b-err" title={readErrorMessage(metricRedQ.error, lang, false, true)}>{tl('ov.redErr', lang)}</span>}
        {(metricMode || metricAutoFellBack) && metricRedQ.data && !metricRedQ.data.metricExists && <span className="badge b-warn" title={redNote}>{tl('ov.noMetric', lang)}</span>}
        {metricMode && metricRedQ.data?.metricExists && (metricRedQ.data.errorsUnknown || !metricRedQ.data.latencyUnitKnown || metricRedQ.data.envAmbiguous) && (
          <span className="badge b-warn" title={redNote}>{tl('ov.missing', lang)}{[
            // v0.10.1350 — sorgu hatası "etiket yok" diye okunmaz.
            metricRedQ.data.errorsUnknown ? tl(metricRedQ.data.statusState === 'unknown' ? 'ov.miss.statusFail' : 'ov.miss.noStatus', lang) : null,
            !metricRedQ.data.latencyUnitKnown ? tl('ov.miss.unit', lang) : null,
            // v0.10.1377 — VM'de env artık süzülür; eksikse NEDEN (yok / çözülemedi).
            metricRedQ.data.envAmbiguous ? tl(metricRedQ.data.envScope?.failed ? 'ov.miss.envFail' : metricRedQ.data.envScope ? 'ov.miss.envAbsent' : 'ov.miss.env', lang) : null,
          ].filter(Boolean).join(', ')}</span>
        )}
        {ghostEnabled && ghostFailed && <span className="badge b-warn">{tl('ov.prevFail', lang)}</span>}
        {/* v0.10.1429 — aile: yalnız gRPC → rozet; ikisi → HTTP birincil + gRPC notu (toplanmadı); çözüm okunamadı → dürüst not. */}
        {metricMode && famGrpc && (
          <span className="badge b-info" title={tf('ov.grpcTip', lang, { names: family.names.count.replace(/_count$/, '_*'), probe: family.probe, codes: family.serverErr })}>
            gRPC RED — {family.names.count.replace(/_count$/, '')}
          </span>
        )}
        {metricMode && fam.both && (
          <span className="badge b-gray" title={tl('ov.bothTip', lang)}>
            {tl('ov.bothBadge', lang)}
          </span>
        )}
        {metricMode && familyUnknownNote(fam, lang) && <span className="badge b-warn" title={familyUnknownNote(fam, lang) ?? ''}>{tl('ov.famUnknown', lang)}</span>}
        {/* v0.10.1377 — env süzgecinin metrikteki hâli (karolar + grafikler aynı eşleyici). */}
        {metricMode && <HttpEnvScopeBand view={envScope} />}
      </div>
  );
  return (
    <div style={{ marginTop: 4 }}>
      {/* v0.9.378 (redesign D2, mockup af7419e5) — Overview'a Details'ın
          dtl-sech bölüm dili geldi: Altın sinyaller / Giriş noktaları /
          Bağlam. Kapsam tanımı tooltip folklorundan çıkıp TEK görünür
          rozete indi — beş karo ve üç grafik aynı rozete bakar; fallback
          amber'e döner. */}
      <div className="dtl-sech">{tl('ov.sech.golden', lang)}
        <span className={`badge ${metricMode ? 'b-info' : usingAllSpans ? 'b-warn' : 'b-gray'}`}
          style={{ textTransform: 'none', letterSpacing: 0 }} title={latScopeNote}>
          {metricMode
            ? tf('ov.badge.metric', lang, { src: metricRedQ.data?.source ?? '…' }) + familyBadgeSuffix(fam) /* v0.10.1429 — " · gRPC" | " · +gRPC" */
            : tl(usingAllSpans ? 'ov.badge.all' : 'ov.badge.entry', lang) + tl('ov.badge.sampled', lang) /* v0.10.2434 */}
        </span>
        {/* Yeni görünüm: kaynak ve kıyas başlık satırında, notlar ve rozetler hemen altında (karo yüzdelerini onlar açıklar). */}
        {goldenOnly && <span className="ov-ctl">{controls}</span>}
      </div>
      {goldenOnly && notes}
      {/* KPI row — golden signals + full-bleed trend sparklines. Each tile is
          wrapped in the reusable MetricPanel doorway (compact: a hover-revealed
          ⋮ + body-click → Explore); the tile body renders verbatim. */}
      <div className="ov-grid ov-kpis ov-mb">
        {/* v0.9.798 (operatör isteği) — SIRA DEĞİŞTİ: Response time önce,
            Throughput sonra, Failure rate yerinde. Altındaki grafik
            şeridinin sırası da bu (Response time · Throughput · Failure
            rate), yani her karo kendi eğrisinin tam üstünde okunuyor —
            v0.9.631'de Failure rate için kurulan hizanın diğer ikiye
            uygulanmış hâli. */}
        <MetricPanel compact title={rtLabel} metricQuery={rtFromMetric ? mkMetricResponseTimeTotal() : mkLatency('p99', 'stat')}>
          <KpiTile lab={rtLabel}
            // v0.10.1360 — değer/delta/alt satır pencere değerinden (yukarıda
            // rtValMs/rtDelta/rtSub); sparkline adım serisinde kalır.
            val={rtNum} unit={rtUnitText && ` ${rtUnitText}`} accent="var(--orange)"
            spark={rtState !== 'ok' ? undefined : calm(rtFromMetric ? rtAvgMsSeries : vals(kpiLat?.p99))}
            delta={rtState !== 'ok' ? null : rtDelta}
            note={rtTileNote}
            // v0.9.798 — İKİNCİL SATIR (tek commit'le geri alınabilir):
            // büyük sayı metrik AVG olunca kuyruk görünürlüğü kaybolmasın.
            // v0.10.1360 — metrik kipinde pencere p99'u; yoksa "son adım".
            // Yeni görünüm ince şeridi (goldenOnly): P99 alt satırı yok (operatör 2026-11-28); klasikte aynen.
            sub={goldenOnly ? undefined : rtSub} why={whyText(rtState)}
          />
        </MetricPanel>
        <MetricPanel compact menuOnly title={tputLabel} metricQuery={mkThroughput('stat')}>
          <KpiTile lab={tputLabel}
            val={shown(tputState, decimal(rps, lang))} unit={tputState === 'ok' ? ' req/s' : undefined} accent="var(--accent)"
            spark={tputState !== 'ok' ? undefined : calm(tputSpark)}
            delta={tputState !== 'ok' ? null : tputDelta}
            note={tputTileNote} why={whyText(tputState)} />
        </MetricPanel>
        {/* v0.9.631 (operatör: "failure rate yüzdesi grafiğin üzerinde olsun,
            p99 ile yer değişsin") — Failure rate karosu SON sırada; altındaki
            RED grafik şeridinin ÜÇÜNCÜ grafiğiyle (Failure rate) aynı kolona
            düşüyor. v0.9.798'de kaynağı DEĞİŞMEDİ: hata oranı span türevli
            (giriş-span ilkesi) ve metrik tarafında karşılığı yok.
            v0.10.929 (K5) — accent="var(--err)" BİLİNÇLİ KALIYOR: şerit +
            sparkline SERİ KİMLİĞİ (veri), durum rengi değil — Throughput
            karosunun --accent'i, Response time'ın --orange'ı gibi; altındaki
            Failure rate grafiğinin Errors çizgisiyle aynı renk. Oran 0 da
            olsa şerit aynıdır; sağlık/sapma dili delta sınıfında (.ov-delta). */}
        <MetricPanel compact menuOnly title={uiT('ui.m.failureRate')} metricQuery={mkFailureRate('stat')}>
          {metricErrorsUnknown && totalReq !== null
            // v0.10.1264 (operatör 2026-10-17: "Toplam istek yeşil olsun, mavi
            // olunca throughput ile karışıyor") — seri kimliği --ok.
            ? <KpiTile lab={tl('ov.totalReq', lang)} val={compact(totalReq, lang)}
                accent="var(--ok)" spark={calm(metricRpsSeries)} note={tf('ov.totalReqNote', lang, { n: count(totalReq, lang) })} />
            : <KpiTile lab={errTileLabel} val={shown(errState, pctText(errVal ?? 0))} accent="var(--err)" spark={errState !== 'ok' ? undefined : calm(vals(lat?.error_rate))} delta={errState !== 'ok' ? null : errDelta} note={errTileNote} why={whyText(errState)} />}
        </MetricPanel>
        {/* v0.9.483 (operatör: "bence response time mediana da gerek yok") —
            "Response time · median" karosu kaldırıldı; P99 karo olarak kalıyor.
            P50 SERİSİ duruyor: Response time grafiğinde lejant-kontrollü bir
            çizgi (varsayılan açık) — kaldırılan yalnız KPI şeridindeki karo. */}
        {/* v0.9.491 — Apdex karosu kaldırıldı (operatör: "Service overview'de
            apdex'e gerek yok"); .ov-kpis 3 kolona indi. */}
      </div>

      {/* RED charts row — response time / throughput / failure rate, each
          with the deploy markers from the service bundle. Each chart carries
          its viz:'line' descriptor through the compact MetricPanel doorway.
          v0.9.362 — menuOnly: bu grafikler drag-zoom + tooltip-pin + lejant
          isolate sahibi; gövde-tıklaması /explore'a giderse drag'ın kuyruk
          tıklaması sayfayı savurur ve pin/isolate hiç ulaşılamaz olurdu.
          ServiceCharts üç panelinde bu prop'u zaten geçiyor (oradaki yorum
          sebebi yazar); Overview'da unutulmuştu — operatör bunu "grafikler
          bozuk/zıplıyor" diye yaşıyordu. Doorway hover ⋮ ve `e` kısayoluyla
          erişilebilir kalıyor; KPI karoları gövde-tıklamasını koruyor. */}
      {/* v0.10.316 — Compare to: (?compare=, Details/Pod ile aynı). v0.10.2490 —
          metrik kipinde üç grafik de hayalet alır; span kipinde yalnız
          Failure rate · trace. Not bunu söyler; veri yoksa ayrı rozet. */}
      {!goldenOnly && notes}
      {/* v0.10.2721 (D11) — aralıkta sürüm varsa tek cümle; yalnız metrik kaynağında
          (karolarla aynı sorgu). Sürüm listesi ortam / cluster bilmez: süzgeç seçiliyken
          cümle çizilmez (başka ortamın sürümü bu kapsamın sayılarına bağlanmasın). Hata sayısı karoda da adımlara düştüyse yazılmaz. */}
      {deploy && metricMode && !env && !cluster && <LastReleaseSentence service={service} version={deploy.label} atNs={deploy.ns}
        envSel={envSel} family={family} routeExclude={infraEx} enabled={envReady}
        errorsKnown={!metricErrorsUnknown && errTotals != null && errTotals !== latTotals} />}
      {lead}
      <div className="ov-grid ov-charts-3 ov-mb">
        {/* v0.10.2530 — Response time · avg (by route) + Throughput (by route) kartları
            RouteMetricCards'a çıkarıldı (yeni görünümün pod Overview'u da kullanır); çizim aynı. */}
        <RouteMetricCards m={routeM} lang={lang} redMdp={redMdp} famGrpc={famGrpc} xRange={xRange}
          regions={chartRegions} onRegionClick={onRegionClick} onZoom={onZoom} onZoomReset={onZoomReset} syncKey={chartSync}
          ghosts={metricGhosts} rtQuery={mkMetricResponseTime()} tputQuery={mkThroughput('line')}
          onRtExpand={() => navigate(rtExploreHref())} onTputExpand={() => navigate(tputExploreHref())} />
        <MetricPanel compact menuOnly suppressMenu title={uiT('ui.m.failureRate')} metricQuery={mkFailureRate('line')}>
          {(doorway) => (
            /* v0.9.739 (operatör netleştirmesi): GRAFİK 736'daki birleşik
               OK+Errors (req/s) — v0.9.738 grafiği değiştirerek yanlış
               okumuştu; istenen yalnız BAŞLIKTI. "Failure rate · trace"
               adı + span türevli OK/Errors gövdesi.
               v0.9.844 — BİLİNÇLİ KAYIP: % eksenli eski panel (errors %
               + SLO hata-bütçesi eşiği) eski motorla birlikte gitti. Eşik
               çizgisi % eksenine aitti ve bu panel req/s çiziyor; % + SLO
               eşiğini geri isteyen operatör için ayrı bir dilim. */
            <Suspense key="failure-rate-v2" fallback={<Spinner />}>
              <CorePanelMultiLazy
                title={showHttpStatus ? tl('ov.httpStatusTitle', lang) : metricMode ? tl('ov.failTitleMetric', lang) : dbTrendPanelTitle(scopedChartTitle('Failure rate · trace', usingAllSpans, lang), sec ? 1 : undefined, lang)}
                menuExtra={doorway}
                storageKey={showHttpStatus ? 'ov-http-status-v1' : 'ov-throughput-failure-v2'} height={RED_CHART_HEIGHT} unit="reqps" xRange={xRange}
                loading={latStatus === 'loading' || (metricMode && httpStatusQ.isPending)}
                ghostItems={showHttpStatus ? metricGhosts.err5xx : failureGhost}
                items={showHttpStatus
                  ? httpStatus.series.map(sr => ({ name: sr.groupKey[0], role: 'data' as const, color: `var(${httpStatus.tokens.get(sr.groupKey[0]) ?? '--text3'})`, series: [sr] }))
                  : [
                    { name: 'OK', role: 'success', series: throughput[0]?.series ?? [] },
                    { name: 'Errors', role: 'error', series: throughput[1]?.series ?? [] },
                  ]}
                // Okunamadıysa boş grafik "veri yok" gibi durmaz.
                error={!showHttpStatus && !(throughput[0]?.series?.[0]?.points?.length) && (latStatus === 'error' || (metricMode && httpStatusQ.isError)) ? tl('ov.unread', lang) : undefined}
                regions={chartRegions} onRegionClick={onRegionClick}
                onZoom={onZoom} onZoomReset={onZoomReset} syncKey={chartSync}
              />
            </Suspense>
          )}
        </MetricPanel>
        {/* v0.9.491 — v0.9.476 Apdex grafiği kaldırıldı (operatör kararı);
            RED üçlüsü ov-charts-3'ü tam dolduruyor. */}
      </div>

      {/* v0.10.162 — penceredeki anomaliler TABLOSU (etüt: C'nin tablosu A'nın
          bantlarına aşılandı). Şerit DEĞİL (v0.9.1035 operatör kararı: ikinci
          zaman ekseni yok) — bantlar grafik içinde kalır (v0.10.170: yalnız
          ?bands=1 iken; varsayılan kapalı), tablo yalnız anomali varken
          çizilir ve çakışan bantları satır satır ayırır. */}
      {/* Yeni servis sayfası anomali okumasını kendisi söyler; sürüm okuması yalnız burada. */}
      {bandsNote && <QueryErrorInline {...bandsNote} />}
      {windowEvents.length > 0 && !goldenOnly && (
        <div className="anom-win">
          <PanelTitle sub={<>{tf('ov.anom.count', lang, { n: windowEvents.length })}{tl(bandsOn ? 'acd.on' : 'acd.off', lang)} · <LinkButton onClick={toggleBands} aria-pressed={bandsOn} title={tl('ov.anom.tip', lang)} className="bands-toggle">{tl(bandsOn ? 'ov.anom.off' : 'ov.anom.on', lang)}</LinkButton>{tl('ov.anom.row', lang)}</>}>{tl('ov.anom.title', lang)}</PanelTitle>
          <AnomalyWindowTable events={windowEvents} silences={silencesQ.data} canEdit={canEditAnomaly}
            onOpen={openAnomaly} onMute={muteAnomaly} onVerdict={setVerdict} truncated={!!anomaliesQ.data?.truncated} />
        </div>
      )}
      {drawerEvent && <Suspense fallback={null}><AnomalyDetailDrawerLazy event={drawerEvent} onClose={() => openAnomaly(null)} /></Suspense>}

      {/* v0.9.1035 (operatör kararı 2026-08-15: "şerit pilot kalksın") —
          v0.9.397'de buraya yayılan annotation şeridi Overview'dan
          KALDIRILDI. Pilot canlıda görüldü ve cevap hayır: aynı olaylar
          zaten chart-İÇİ deploy ▼ çizgileriyle, kendi x-ekseninde ve
          zoom'la birlikte hareket ederek görünüyor; şerit ikinci bir
          zaman ekseni + ikinci bir okuma yükü getiriyordu.
          Chart-içi işaretler HER YERDE kalır — tek desen artık bu.
          Şerit bileşeni Details sekmesinde YAŞIYOR (pages/Service.tsx),
          o yüzden dosya/uç silinmedi; oranın kaderi ayrı bir operatör
          kararı. */}

      {/* v0.9.139 — dil-runtime grafikleri (JVM/.NET/Go) Overview'dan "Pods"
          sekmesine taşındı (ServicePodsTab, v0.9.158'de yeniden adlandırıldı).
          Operatör talebi. */}

      {/* v0.9.378 (D2) — tablolar Bağlam'ın ÜSTÜNE taşındı (mockup düzeni):
          AI/Neighbors açılınca altındaki tabloların zıplaması sorunu,
          rezerv yükseklik yerine SIRAYLA çözülür — genişleyen paneller
          artık sayfanın sonunda, altlarında itilecek içerik yok. */}
      {!goldenOnly && <>
      <div className="dtl-sech">{tl('ov.sech.entry', lang)}</div>
      {/* Top endpoints (giriş span'leri, v0.9.377 D1) + Top DB statements.
          endpoints boşsa (giriş span'i olmayan servis / eski backend) eski
          Operations kartına düş — görünmez-düşme yerine zarif fallback;
          OpsCard dosyasıyla birlikte yaşamaya devam eder (kolay revert). */}
      <div className="ov-grid ov-cols-2 ov-mb">
        {endpoints.length > 0
          ? <TopEndpointsCard service={service} range={range} endpoints={endpoints} />
          : <OpsCard service={service} range={range} operations={operations} state={opsState} />}
        <DbCard service={service} range={range} from={from} to={to} />
      </div>

      <div className="dtl-sech">{tl('pd.std.ctx', lang)}</div>
      {/* Upstream / downstream neighbours — the richer panel that used
          to open the Details tab, moved here v0.8.366 (operator: the
          Details version "daha güzel gösteriyor"); the flat two-column
          Neighbors block it replaces is gone. Full graph on /topology. */}
      <ServiceNeighbors service={service} since={nb.since} capped={nb.capped} range={range} defaultOpen />
      {/* v0.10.1408 — "CoSRE Analizi" (AIAnalysisPanel) bölümü kalktı
          (operatör: "alttaki servisi CoSRE analiz et kaldırabiliriz"). */}
      </>}

    </div>
  );
}
