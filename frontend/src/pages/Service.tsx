import { Suspense, lazy, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useT, useLang, tf, t, uiTIn } from '@/lib/i18n';
import { multiplier } from '@/lib/format/number'; // v0.10.2487
import { percent } from '@/lib/format/percent';
import { healthDotTitle } from '@/lib/healthDotTitle';
import { DEFAULT_RANGE_PRESET } from '@/lib/useUrlRange';
import { useOperationChanges } from './service/operationChanges';
import { TabStrip as UiTabStrip } from '@/components/ui/TabStrip'; // v0.10.456 (D5) — sayfanın yerel TabStrip sarmalayıcısıyla ad çakışmasın
import { Link, useNavigate, useSearchParams } from 'react-router';
import { navHref } from '@/lib/navHref';
import { encodeRange } from '@/lib/urlState';
import { Topbar } from '@/components/Topbar';
import { DrillButton } from '@/components/DrillButton';
import { IconButton } from '@/components/ui/IconButton';
import { ButtonGroup } from '@/components/ui/ButtonGroup';
import { recordServiceVisit, isServicePinned, toggleServicePin } from '@/lib/recentServices';
import { usePageZoomRange } from '@/lib/chart/usePageZoomRange';
import { useUrlEnv } from '@/lib/useUrlEnv';
import { clusterDSL, dslService, envDSL } from '@/lib/entrySpans';
import { ServiceOverview } from './service/Overview';
import { ServiceLogsTab, ServiceTopologyTab } from './service/ServiceSignalTabs';
import { ServiceInfraTab } from './service/ServiceInfraTab';
import { ServiceGitOpsTab } from './service/ServiceGitOpsTab'; // v0.10.981
import { OperationsTable } from './service/OperationsTable';
import { expandBareVerbRows, routeRowsForBundle } from './service/operationRoutes'; // v0.10.1023
import { isBareHTTPMethod } from '@/lib/opDisplayName';
import { useServiceOperationRoutes } from '@/lib/queries';
import { ServiceClusterBreakdown } from './service/ServiceClusterBreakdown';
import { Spinner, Empty } from '@/components/Spinner';
import { LazyMount } from '@/components/LazyMount';
import { ServiceCatalogPill } from '@/components/ServiceCatalogPill';
import { ServiceAttentionStrip } from '@/components/ServiceAttentionStrip';
import { DBQueriesPanel } from '@/components/DBQueriesPanel';
import { DeployHistoryPanel } from '@/components/DeployHistoryPanel';
import { DetailsPropsStrip } from './service/DetailsPropsStrip';
import { DetailsEndpointsSection, useEndpointsHeadParts } from './service/DetailsEndpointsSection'; // v0.10.715
import { CollapsedSection } from '@/components/coremetry/CollapsedSection'; // v0.10.2132 (S1)
import { DetailsDeploysSummary } from './service/DetailsDeploysSummary';
import { ENDPOINTS_SUMMARY_KEY, parseOpenSections, serializeOpenSections, sectionForHash, type CollapsibleSection } from './service/detailsSummaries';
import { getRaw, setRaw, STORAGE_KEYS } from '@/lib/storage';
import { SectionHead } from '@/components/coremetry/SectionHead'; // v0.10.715
import { ClusterModeToggle } from '@/components/ClusterModeToggle'; // v0.10.717
import { DetailsMetricsSection, useDetailsMetricPanels } from './service/DetailsMetricsSection';
import { panelMaxDataPoints } from '@/lib/chartStep';
import { api } from '@/lib/api';
import { timeRangeToNs } from '@/lib/utils';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { ServiceRuntimeBadge } from '@/components/ServiceRuntimeBadge';
import { keys } from '@/lib/queries/keys';
import type { Service, Problem, OperationSummary, OperationRoutesFor, SLORow, TimeRange } from '@/lib/types';
import { QueryErrorInline, QueryError } from '@/components/QueryError';
import { ServiceNoTracesNote } from './service/ServiceNoTracesNote'; // v0.10.2451
import type { DataTableStateProps } from '@/components/ui/DataTable';
import { PageShell } from '@/components/coremetry/PageShell';
import { HealthDot, healthFromProblems } from '@/components/coremetry/HealthDot'; // v0.10.2488 dilim 4
import { ServiceHealthcheckButton } from '@/components/coremetry/ServiceHealthcheck'; // v0.10.2039
import { ServiceHttpMetricsTab } from './service/ServiceHttpMetricsTab';
import { ServiceMessagingTab } from './service/ServiceMessagingTab'; // v0.10.1536
import { serviceHasNoTraces } from './service/serviceNoTraces';
import { decideLanding, type LandingTab } from './service/serviceLanding';
import { useServiceServers } from '@/lib/queries/services';
import { withPivotCtx, pivotCtxFromSearch, type PivotDim } from '@/lib/pivotContext';
import { BrushCompare } from '@/components/coremetry/BrushCompare'; // dalga 3 — fırça → karşılaştır
import { heatmapFilters } from './service/heatmapFilters';
import { RATE_WINDOW_FLOOR_S } from '@/lib/httpMetrics'; // v0.10.2489 — Overview'la aynı hız penceresi tabanı
import { serverText } from '@/lib/serverText';
import { isUnread, unreadParts } from '@/lib/unreadParts';
import { readErrorMessage } from '@/lib/readError';

// v0.10.2436 — Metrics sekmesinin ilk bölümü (runtime); uPlot / CorePanel
// zinciri yalnız sekme açılınca yüklenir.
const ServiceRuntimeSection = lazy(() => import('./service/ServiceRuntimeSection'));

// "Sunucu" sekmesi — yalnız ajanlı sunucunun kendi servisinde; öteki servislerde chunk inmez.
const ServiceServerTab = lazy(() => import('./service/ServiceServerTab'));

// v0.10.1231 — servis sayfasından traces/logs/endpoints pivotları ekrandaki
// env + cluster'ı taşır (önce yalnız endpoints env'i taşıyordu).
const SERVICE_PIVOT_CARRY: readonly PivotDim[] = ['env', 'cluster'];

// v0.9.257 — SINCE_MAP deleted: it had no remaining reader here, and the
// dormant copy is how the divergence spread (pages/service/Overview.tsx
// inherited a mutated version that emitted Go-unparseable '7d'). The live
// callers use rangeToSince() in lib/utils.ts.

// v0.9.212 — 'traces' retired. The tab was a 25-row "slowest traces" table
// plus an "Open in Traces →" link, while the header's ⋮ Traces drill chip
// already lands on the same service-scoped /traces page (where the column is
// sortable). A stale ?tab=traces link redirects there rather than 404ing to
// the default tab.
// v0.10.2436 — 'details' sekmesinin etiketi "Metrics" (Elastic APM adı); URL
// anahtarı `details` kalır (derin link / CoSRE hedefi / #deploys / dtl-*),
// `?tab=metrics` de aynı sekmeyi açar.
type ServiceTab = 'overview' | 'operations' | 'details' | 'logs' | 'topology' | 'infra' | 'gitops' | 'http' | 'messaging' | 'server';

// CoSRE Faz E — Details › "CoSRE notları" gövdesi tembel (bölüm açılınca).
const ServiceCosreNotes = lazy(() => import('./service/ServiceCosreNotes'));

function ServiceDetailInner() {
  'use memo'; // React Compiler pilotu (annotation modu, vite.config.ts)
  const tn = useT(); // v0.10.2486 dilim 2 — Topbar başlığı katalogdan
  const tr = useT(); // v0.10.1525 — "All statements" / "Tüm sorgular"
  const lang = useLang(); // 2026-12-19 audit S8 / S9 — başlık ipucu + kabuk metni
  const [searchParams, setSearchParams] = useSearchParams();
  // v0.10.717 (multi-cluster ilkesi) — Topbar Cluster kapsamı ve Details
  // Database bölüm kipi (?dbmode=cluster). Kapsam seçiliyken kip gizlenir
  // (tek cluster'da kırılım anlamsız). replace:true, yabancı parametreler
  // korunur. v0.10.2154 — Performance bölümü, kendi kipiyle birlikte kalktı.
  const scopeCluster = searchParams.get('cluster') ?? '';
  const srcParam = searchParams.get('src');
  const dbByCluster = searchParams.get('dbmode') === 'cluster';
  const setDbByCluster = (on: boolean) => setSearchParams(prev => {
    const next = new URLSearchParams(prev);
    if (on) next.set('dbmode', 'cluster'); else next.delete('dbmode');
    return next;
  }, { replace: true });
  const navigate = useNavigate();
  // Canonical key is `name` (every in-app link uses /service?name=…); also accept
  // `service` so a hand-typed /service?service=X resolves instead of showing
  // "Missing service name" (operator-reported, v0.8.219).
  const svc = searchParams.get('name') ?? searchParams.get('service') ?? '';
  // Runtime fingerprint (e.g. "Java OpenJDK 21") for the service-header badge.
  const runtimeQ = useQuery({ queryKey: ['svc-runtime', svc], queryFn: () => api.serviceRuntime(svc), enabled: !!svc, staleTime: 300_000 });

  const queryClient = useQueryClient();
  // Global time window (UX#2) — URL-persisted + carried across pages.
  // v0.9.429 — zoom-yığını deseni (bu dosyanın v0.9.199 referans
  // implementasyonu) paylaşılan usePageZoomRange hook'una taşındı;
  // davranış sözleşmesi hook başlığında, birebir aynı.
  const { range, setRange, handleZoom, handleZoomReset, zoomDepth, zoomBase } = usePageZoomRange(DEFAULT_RANGE_PRESET);
  // v0.9.1041 (env(a)) — env is now APPLIED, not just forwarded to the
  // Endpoints drill: it narrows the bundle (KPI + operations), the Overview
  // span+metric RED (tiles + charts) and the latency heatmap
  // to one deploy_env, so <Topbar envApplies/> is honest. The Endpoints
  // drill still forwards it too (the v0.9.306/307 "a pivot must ask the
  // same question" lesson; DrillButton builds a fresh URL).
  const [env] = useUrlEnv();
  const [pinned, setPinned] = useState(false);
  // v0.7.89 — record this service in the recently-viewed MRU (powers
  // the Cmd-K pivot rotation) and reflect its pinned state for the
  // header toggle. Fires whenever the viewed service changes.
  useEffect(() => {
    if (!svc) return;
    recordServiceVisit(svc);
    setPinned(isServicePinned(svc));
  }, [svc]);
  const [info, setInfo] = useState<Service | null>(null);
  const [problems, setProblems] = useState<Problem[]>([]);
  const [operations, setOperations] = useState<OperationSummary[]>([]);
  // v0.10.1023 — `operations`'ın hangi servis + pencere + env için çekildiği
  // (bundle ile AYNI anda yazılır). Rota bölmesi (useServiceOperationRoutes)
  // tam bu üçlüyü sorar: sparkline ızgarası ancak bundle'ınkiyle birebir aynı
  // pencereden eşleşir; aralık ya da servis değişirken yeni anahtarın rota
  // satırları eski bundle'ın ham satırlarıyla karışmaz (inceleme R2).
  const [opsWindow, setOpsWindow] = useState<OperationRoutesFor | null>(null);
  const [endpoints, setEndpoints] = useState<import('@/lib/types').EndpointRow[]>([]);
  // group_id rel C — Raw ⇄ Normalized toggle for the Operations table.
  // Default RAW (forward-only: old windows have no op_group yet). When
  // ON, operations are grouped by their normalized shape (GET /users/:id)
  // instead of raw name. The toggle is opt-in; viewer SEES it (read-only
  // data, no gating). State is local — not URL-persisted — so a shared
  // link lands on the familiar raw view.
  const [normalized, setNormalized] = useState(false);
  // v0.6.51 — this service's SLOs, surfaced as a compact health
  // strip so the service detail page unifies RED + problems +
  // operations + deploys + SLO without bouncing to /slos. listSLOs
  // already pre-computes status (sli/budget/burn), so we filter
  // client-side by service — the list is tens of rows, not worth a
  // dedicated endpoint.
  const [slos, setSlos] = useState<SLORow[]>([]);
  const [slosFailed, setSlosFailed] = useState(false);
  const [slosTry, setSlosTry] = useState(0);
  const [loading, setLoading] = useState(true);
  // v0.9.858 (UX denetimi K6) — bundle hatası. Öncesi: catch info'yu null'a
  // çekiyor, null'ın render dalı olmadığı için sayfa SESSİZCE soyuluyordu
  // (operatör "bu servisin telemetrisi yok" sanıyor).
  const [bundleErr, setBundleErr] = useState<string | null>(null);
  // Sunucunun 200 ile bildirdiği okunamayan bölümler: boş dizi "kayıt yok" değildir.
  const [bundleFailed, setBundleFailed] = useState<readonly string[]>([]);
  const [retryNonce, setRetryNonce] = useState(0);
  // v0.8.480 (perf dalga-3 #10) — range/servis değişiminde gövde
  // (TabStrip dahil) unmount edilmez: elde veri varken yalnız
  // solgunlaştırılır, Spinner ilk yüklemeye iner.
  const [refreshing, setRefreshing] = useState(false);
  const hadDataRef = useRef(false);
  // Memoize the absolute window so JSX-level reads (passed as
  // fromNs/toNs props to child fetchers) don't change identity
  // on every render — without this, a relative range like
  // { preset: '30m' } evaluates a fresh now() each paint and
  // the children's useEffect([fromNs, toNs, …]) deps thrash
  // into an infinite refetch.
  const rangeNs = useMemo(() => timeRangeToNs(range), [range]);

  // v0.5.292 — tab in URL so a refresh / shareable link lands
  // on the same sub-view. Default = Operations (the operator's
  // daily entry point).
  // v0.7.97 — Overview is now the DEFAULT landing tab (the at-a-glance
  // health view). Operations / Details are opt-in via ?tab=.
  // "Sunucu" sekmesi (operatör 2026-12-25): yalnız servis bir ajanlı sunucunun
  // KENDİ servisiyse. Eşleme sayfa açılışında tek küçük, önbellekli istektir.
  const serversQ = useServiceServers(svc, range);
  const isServer = (serversQ.data?.hosts.length ?? 0) > 0;
  // Açılış sekmesi servis başına bir kez karara bağlanır (serviceLanding.ts).
  const [landing, setLanding] = useState<{ svc: string; tab: LandingTab } | null>(null);
  if (svc && landing?.svc !== svc) {
    const decided = decideLanding({
      settled: opsWindow?.svc === svc && !loading && !bundleErr,
      noTraces: serviceHasNoTraces({ loading, bundleErr: bundleErr ?? (bundleFailed.length ? 'failed' : null), info, operations, endpoints }),
      serversPending: serversQ.isPending,
      isServer,
    });
    if (decided) setLanding({ svc, tab: decided });
  }
  // Sayfa içinde sunucu servisine geçiş: yeni bundle gelene kadar Overview
  // kurulmaz (önceki servisin verisiyle boşuna span sorgusu atardı), sekme
  // gövdesi yükleniyor gösterir. Sıradan serviste davranış aynı.
  const landingHeld = !searchParams.get('tab') && landing?.svc !== svc && !loading && !bundleErr
    && (isServer || (serversQ.isPending && landing?.tab === 'server'));
  const landingTab: LandingTab = landing && landing.svc === svc ? landing.tab : landingHeld ? 'server' : 'overview';
  const tabParam = searchParams.get('tab');
  const wantedTab: ServiceTab = tabParam === 'operations' ? 'operations'
    : (tabParam === 'details' || tabParam === 'metrics') ? 'details'
    : tabParam === 'logs' ? 'logs'
    : tabParam === 'topology' ? 'topology'
    // v0.10.1206 — Pods sekmesi Infrastructure'a katıldı (cluster satırında
    // inline pod'lar); eski ?tab=pods oraya. v0.10.2436 — ?tab=metrics artık
    // Metrics (details) sekmesi.
    : (tabParam === 'infra' || tabParam === 'pods') ? 'infra'
    : tabParam === 'gitops' ? 'gitops'
    : tabParam === 'http' ? 'http' // v0.10.1244 — HTTP Metrics (VictoriaMetrics)
    : tabParam === 'messaging' ? 'messaging' // v0.10.1536 — Kafka istemci metrikleri (VictoriaMetrics)
    : tabParam === 'server' ? 'server'
    : tabParam ? 'overview' : landingTab;
  // Sunucusu olmayan serviste ?tab=server Overview'a düşer.
  const tab: ServiceTab = wantedTab === 'server' && !isServer && !serversQ.isPending ? 'overview' : wantedTab;
  // v0.9.212 — a bookmarked ?tab=traces would otherwise land silently on
  // Overview, which reads as "my link broke". Send it where the tab used to
  // go instead: the service-scoped /traces page, window carried.
  useEffect(() => {
    if (tabParam !== 'traces' || !svc) return;
    navigate(
      withPivotCtx(`/traces?service=${encodeURIComponent(svc)}&range=${encodeRange(range)}`,
        pivotCtxFromSearch(window.location.search), { carry: SERVICE_PIVOT_CARRY }),
      { replace: true },
    );
  }, [tabParam, svc, range, navigate]);

  // v0.5.307 — scroll to a hash anchor (#deploys, etc.) once
  // the Details tab body actually exists in the DOM. Browser
  // doesn't auto-scroll because the target node is rendered
  // AFTER the initial paint (bundle fetch + tab gate). The
  // ?tab=details&#deploys link from /deploys depends on this.
  // v0.10.2132 (S1) — çapa KAPALI bir bölümü hedefliyorsa (#deploys,
  // #dtl-endpoints …) önce bölüm açılır (bu oturumluk; kalıcı tercihe yazılmaz),
  // iki kare sonra kaydırılır (açılan gövde DOM'a insin). Sayfa içi
  // `<a href="#deploys">` tıkı hashchange ile aynı yoldan geçer.
  const [hashSection, setHashSection] = useState<CollapsibleSection | null>(null);
  useEffect(() => {
    if (loading) return;
    const go = () => {
      const hash = window.location.hash;
      const id = hash.replace(/^#/, '');
      if (!id) return;
      const sec = sectionForHash(hash);
      if (sec) setHashSection(sec);
      requestAnimationFrame(() => requestAnimationFrame(() => {
        document.getElementById(id)?.scrollIntoView({ behavior: 'smooth', block: 'start' });
      }));
    };
    go();
    window.addEventListener('hashchange', go);
    return () => window.removeEventListener('hashchange', go);
  }, [loading, tab]);
  // v0.10.2132 (S1, plan §7/1 ana oturum kararı) — Details'in kapanır
  // bölümleri (v0.10.2154'ten beri dört: Performance kalktı)
  // varsayılan KAPALI; açılan bölüm sonraki ziyarette açık kalır (tek
  // localStorage anahtarı, tarayıcı başına, servisten bağımsız; lib/storage
  // okuma/yazmayı try/catch'le sarar).
  const [openSections, setOpenSections] = useState<Set<CollapsibleSection>>(
    () => parseOpenSections(getRaw(STORAGE_KEYS.svcDetailsOpen)));
  const sectionOpen = (id: CollapsibleSection) => openSections.has(id) || hashSection === id;
  const setSectionOpen = (id: CollapsibleSection) => (v: boolean) => {
    const next = new Set(openSections);
    if (v) next.add(id); else next.delete(id);
    setOpenSections(next);
    setRaw(STORAGE_KEYS.svcDetailsOpen, serializeOpenSections(next));
    if (!v && hashSection === id) setHashSection(null);
  };
  const endpointsHead = useEndpointsHeadParts({ service: svc, range });
  const setTab = (next: ServiceTab) => setSearchParams(prev => {
    const p = new URLSearchParams(prev);
    // Açılışı "Sunucu" olan serviste Overview seçimi adrese yazılır.
    if (next === 'overview' && landingTab === 'overview') p.delete('tab'); else p.set('tab', next);
    // v0.9.533 — kaldırılan bağımsız JMX bölümünün paramları (?jcluster
    // /?jds) sekme değişiminde temizlenir: kimse okumuyor, eski
    // paylaşılan linklerden URL'de atıl kalıyorlardı. jpod KALIR —
    // yeniden amaçlandı (pod satırını otomatik açan derin link).
    p.delete('jcluster');
    p.delete('jds');
    return p;
  }, { replace: true });

  // v0.9.784 — Details'in "Metrikler" bölümü KOŞULLU: servisin metrik
  // kataloğunda eşleşen aile yoksa hiç kurulmaz. Bölüm satırı ve ?op=
  // kapsam beyanı AYNI sinyali okumak zorunda — olmayan bir bölüme
  // satırı ya da kapsam iddiası koymak ölü UI olur. Bölümün kendi
  // sorgusuyla AYNI queryKey + staleTime ⇒ RQ dedupe, ek ağ isteği YOK;
  // yalnız Details sekmesinde etkin.
  const { panels: metricPanels } = useDetailsMetricPanels(svc, tab === 'details');
  const hasMetricPanels = metricPanels.length > 0;

  // v0.10.2436 — Metrics sekmesinde ?op= kapsamının daralttığı bölüm kalmadı
  // (Latency heatmap kalktı; kapsam şeridi de onunla). Eski
  // `?tab=details&op=X` derin linki Operations sekmesine, o operasyona
  // süzülü açılır (OperationsTable ?op= okur). replace: geri tuşu döngüsü yok.
  const opParam = searchParams.get('op') ?? '';
  useEffect(() => {
    if (tab !== 'details' || !opParam) return;
    setSearchParams(prev => {
      const p = new URLSearchParams(prev);
      p.set('tab', 'operations');
      return p;
    }, { replace: true });
  }, [tab, opParam, setSearchParams]);
  // NO svc-change wipe of ?op= (v0.8.423). Every cross-service link in
  // the app builds a fresh /service?name=X href, so a forward
  // navigation sheds the scope naturally; the only path where svc
  // changes with ?op= present is the browser restoring a history entry
  // (back/forward) — where the scope is exactly what that entry
  // encoded. The v0.8.415 wipe effect fired ONLY there, silently
  // rewriting the restored URL (the recurring one-way-read bug class,
  // v0.8.253/256/265/267).

  useEffect(() => {
    if (!svc) return;
    if (hadDataRef.current) {
      setRefreshing(true);
    } else {
      setLoading(true);
    }
    const r = rangeNs;
    // Single bundled fetch — the backend fans out KPI lookup,
    // problems list, operations table, and deploy markers to
    // CH in parallel goroutines and ships one JSON response,
    // cached 60s with SWR. At billion-span scale: 4 network
    // round trips + 4 serial CH cold-cache costs collapse
    // into 1 round trip and 1 parallel CH window. Heatmap /
    // cluster breakdown stay separate; they own their own
    // time-window semantics (lazy mount) the bundle can't
    // bake in without coupling.
    //
    // Bundle's deploys slot is hand-seeded into the React
    // Query cache under the deploys-forService key, so the
    // Overview / RuntimeCharts useServiceDeploys hook
    // resolves instantly (cache HIT) instead of firing its
    // own /api/services/.../deploys round trip below the
    // fold. Same window the bundle is for.
    let cancelled = false;
    const applyBundle = (b: Awaited<ReturnType<typeof api.serviceBundle>>) => {
      if (cancelled) return;
      setBundleErr(null); setBundleFailed(b?.failed ?? []);
      setInfo(b?.service ?? null);
      setProblems(b?.problems ?? []);
      setOperations(b?.operations ?? []);
      setOpsWindow({ svc, from: r.from, to: r.to, env });
      setEndpoints(b?.endpoints ?? []);
      if (b?.deploys) {
        queryClient.setQueryData(
          keys.deploys.forService(svc, r.from ?? 0, r.to ?? 0),
          b.deploys,
        );
      }
    };
    api.serviceBundle(svc, r, { env: env || undefined })
      .then(async (b) => {
        applyBundle(b);
        // v0.5.300 — Operator-reported: at scale (test env) the
        // bundle occasionally returned operations=[] even when
        // the service summary itself shows spans > 0. Backend
        // now has an MV→raw-spans fallback (chstore repo), but
        // a stale Redis cache from BEFORE the backend fix might
        // still serve the empty array. Once. Auto-refresh
        // (?refresh=1 bypasses the cache + recomputes) when we
        // detect that signature: service has traffic AND
        // operations came up empty AND the bundle wasn't already
        // forced. Cached afterward so this is a one-shot rescue.
        if (!cancelled
            && b
            && b.service && b.service.spanCount > 0
            && (!b.operations || b.operations.length === 0)) {
          const refreshed = await api.serviceBundle(svc, r, { refresh: true, env: env || undefined })
            .catch(() => null);
          if (refreshed) applyBundle(refreshed);
        }
      })
      .catch(e => {
        if (cancelled) return;
        // v0.9.858 (UX denetimi K6) — info=null'ın render dalı yoktu:
        // sayfa sessizce SOYULUYOR, operatör servisin telemetrisiz
        // olduğunu sanıyordu. Hata metni saklanıp gösteriliyor.
        setBundleFailed([]); setInfo(null); setProblems([]); setOperations([]); setOpsWindow(null); setEndpoints([]);
        setBundleErr(e instanceof Error ? e.message : String(e)); // ham metin: QueryError düz cümleye çevirir
      })
      .finally(() => {
        if (!cancelled) {
          setLoading(false);
          setRefreshing(false);
          hadDataRef.current = true;
        }
      });
    return () => { cancelled = true; };
  }, [svc, rangeNs, queryClient, retryNonce, env]);

  // v0.10.2721 — yalnız ?src=span'de: varsayılan kaynak metrik ve Overview span
  // serisini orada çizmez; metriği olmayan serviste okuma dönüş anında başlar.
  // Ayrı effect: kaynak değişince paket yeniden istenmez.
  useEffect(() => {
    if (!svc || srcParam !== 'span') return;
    // v0.8.480 — soğuk yüklemede Overview'un RED batch'i gövde mount
    // olana kadar (bundle bitene kadar) başlayamıyordu: toplam süre
    // bundle+batch TOPLAMI oluyordu. Aynı RQ anahtarıyla önden ısıt —
    // Overview mount olduğunda useQuery cache'ten anında dolar; iki
    // istek artık paralel, chart paint max()'ı öder.
    // v0.9.391 — mdp Overview'un useQuery'siyle AYNI formülden (parite
    // şart: farklı key = prefetch boşa gider). select yok — cache HAM
    // zarfı taşır, Overview'un select'i okurken soyar.
    const redMdp = panelMaxDataPoints(3);
    // v0.9.723 — rateWindow Overview'un key/istek formülüne girdi; parite
    // BURADA da şart, yoksa prefetch ölü kalır (review bulgusu: farklı
    // uzunlukta key asla eşleşmez, istek boşa gider + soğuk yükleme eski
    // yavaşlığına döner).
    // v0.9.844 — key'in motor-bayrağı elemanı ÇIKTI ve rateWindow=180
    // SABİTLENDİ (eski motor söküldü, tek mod kaldı). Overview'un
    // useQuery'si AYNI commit'te aynı şekli aldı — bayt paritesi ancak
    // ikisi birlikte değişince korunur.
    void queryClient.prefetchQuery({
      // v0.9.1041 — env joins the key + DSL in lockstep with Overview's
      // seriesQ (parity: a differently-shaped key means the prefetch never
      // hits and cold load regresses).
      queryKey: ['service-overview-red', svc, rangeNs.from, rangeNs.to, redMdp, env, ...(scopeCluster ? [scopeCluster] : [])],
      queryFn: () => api.spanMetricBatch({
        from: rangeNs.from, to: rangeNs.to, maxDataPoints: redMdp,
        rateWindow: RATE_WINDOW_FLOOR_S,
        dsl: dslService(svc) + envDSL(env) + clusterDSL(scopeCluster),
        aggs: [
          { name: 'rate', agg: 'rate' },
          { name: 'error_rate', agg: 'error_rate' },
          { name: 'p99', agg: 'p99', field: 'duration_ms' },
          { name: 'p95', agg: 'p95', field: 'duration_ms' },
          { name: 'p50', agg: 'p50', field: 'duration_ms' },
        ],
      }),
      staleTime: 30_000,
    });
  }, [svc, rangeNs, queryClient, env, scopeCluster, srcParam]);

  // v0.6.51 — SLO strip. Separate from the bundle because SLO
  // status moves slowly (window_days horizon) and is service-
  // independent of the RED range picker, so it doesn't refetch on
  // every range change. Filter the (small) full list to this
  // service's SLOs.
  useEffect(() => {
    if (!svc) return;
    let cancelled = false;
    setSlosFailed(false);
    api.listSLOs()
      .then(rows => { if (!cancelled) setSlos((rows ?? []).filter(s => s.service === svc)); })
      .catch(() => { if (!cancelled) { setSlos([]); setSlosFailed(true); } });
    return () => { cancelled = true; };
  }, [svc, slosTry]);

  // group_id rel C — normalized (op_group) operations are fetched
  // lazily and only when the Raw ⇄ Normalized toggle is ON. The raw
  // table already arrives in the bundle, so we don't double-fetch it
  // here; flipping the toggle re-fetches the op_group shape from the
  // same /operations endpoint with normalized=1. The query key carries
  // the `normalized` flag (and svc + window) so the two views cache as
  // separate entries — no raw/normalized cross-poisoning. uses the
  // memoized rangeNs window so it doesn't tick now() each render.
  const normOpsQ = useQuery({
    // v0.9.1041 — env joins key + call so the normalized table narrows with
    // the raw one (bundle ops already carry env via serviceBundle above).
    queryKey: keys.services.operations(svc, { from: rangeNs.from ?? 0, to: rangeNs.to ?? 0 }, true, false, env),
    queryFn: () => api.serviceOperations(svc, { from: rangeNs.from ?? 0, to: rangeNs.to ?? 0 }, true, false, env),
    enabled: !!svc && normalized,
    staleTime: 60_000,
  });
  // v0.9.67 — v0.9.61'in Elastic-parity tablosu OPERATÖR KARARIYLA geri
  // alındı ("eski hali daha iyiydi"). ?compare=prior bugün yalnız belirgin
  // değişim işaretlerini besler (operationChanges.ts).
  // v0.10.1023 — Operatör bildirimi: "Operation kısmında POST GET neden
  // detail gözükmüyor, sonra trace'e girince çıkıyor." Raw kipte çıplak HTTP
  // fiili satırları (GET / POST …) rotalarına bölünür (spanmetrics_1m;
  // operationRoutes.ts). YALNIZ: Raw kip + Operations sekmesi açık
  // (fetch-on-open) + bundle satırlarında çıplak fiil var + env boş (MV'de
  // deploy_env yok — sunucu da sorgusuz reddeder). Yüklenirken, yanıt
  // kapsamıyor / kesik ya da çağrı düştüyse tablo bugünkü ham satırları
  // gösterir (spinner yok, boşa düşmez). Bundle satırları (`operations`) —
  // Overview, copilot, SpanDetail, ProblemDetail — değişmez.
  // inceleme R1/R2 — sorgu yalnız bu servisin bundle penceresiyle anahtarlanır;
  // satırların kullanılıp kullanılmayacağına TEK yer karar verir
  // (routeRowsForBundle: yer tutucu veri, başka pencere / servis, env, kapsam,
  // kesik yanıt → bölme yok). Tablo satırları ve sekme rozeti yalnız onun
  // çıktısından.
  const opsHaveBareVerb = useMemo(() => operations.some(o => isBareHTTPMethod(o.name)), [operations]);
  const routesFor = opsWindow && opsWindow.svc === svc ? opsWindow : null;
  const routesQ = useServiceOperationRoutes(
    routesFor,
    !normalized && tab === 'operations' && opsHaveBareVerb && !!routesFor && !routesFor.env,
  );
  const routeRows = routeRowsForBundle(routesQ, opsWindow, svc, normalized);
  const rawOps = useMemo(() => expandBareVerbRows(operations, routeRows), [operations, routeRows]);
  const opChanges = useOperationChanges({
    service: svc, from: rangeNs.from ?? 0, to: rangeNs.to ?? 0, env, normalized,
    ready: tab === 'operations' && (normalized ? !!normOpsQ.data?.length && !normOpsQ.isPlaceholderData
      : operations.length > 0 && opsWindow?.svc === svc && opsWindow.from === rangeNs.from && opsWindow.to === rangeNs.to && opsWindow.env === env),
  });
  // The table's data source flips with the toggle: bundle ops when raw,
  // the op_group query when normalized. Everything downstream (row
  // renderer, useDataTable sort, sparkline) is unchanged — only `rows`.
  const retryBundle = () => setRetryNonce(n => n + 1);
  const bundlePart = (k: string) => ({ isError: bundleFailed.includes(k), refetch: retryBundle });
  const unread = unreadParts([[tr('svc.unread.summary'), bundlePart('service')], [tn('nav.inbox'), bundlePart('problems')],
    [tr('svc.unread.operations'), bundlePart('operations')], [tn('nav.endpoints'), bundlePart('endpoints')], [tr('svc.unread.runtime'), runtimeQ], [tr('svc.unread.servers'), serversQ],
    ['SLO', { isError: slosFailed, refetch: () => setSlosTry(n => n + 1) }]], lang);
  const displayedOps = normalized ? (normOpsQ.data ?? []) : rawOps.rows;
  const opsLoading = normalized && normOpsQ.isLoading;
  // v0.10.973 — tablo standardı T12 (tarif P6): Overview'un Operations
  // kartının durumu. Bundle hatası da operations=[] bırakır; boşu hatadan
  // yalnız burası ayırır. Yükleniyor yok (gövde ilk yüklemede bağlanmaz),
  // yeniden deneme yok (üstteki QueryError'ın ↻'si sayfanın tek denemesi).
  const opsUnread = !!bundleErr || bundleFailed.includes('operations');
  const opsState: Omit<DataTableStateProps<OperationSummary>, 'dt'> =
    opsUnread ? { kind: 'error' } : { kind: 'empty', message: tr('ops.empty') };

  // v0.10.2488 (dilim 4, A2) — başlık sağlık noktası tek tanımdan: yalnız
  // bundle'ın zaten getirdiği AÇIK Problem'ler (ek istek yok). Hata oranı
  // eşiği (>5 / >1) noktadan çıktı; o sapma rengidir (errorTone).
  const headHealth = useMemo(() => bundleFailed.includes('problems') ? undefined : healthFromProblems(problems), [problems, bundleFailed]);
  // v0.10.1320 — Problems çipinin sayısı: bundle'ın zaten getirdiği
  // problemlerden (ek istek yok); çözülmemiş olanlar (üstlenilmiş de açıktır).
  const openProblems = useMemo(() => problems.filter(p => p.status !== 'resolved').length, [problems]);
  // 2026-12-19 audit S8 (D4 a) — nokta ipucu: başlıkta RED sayısı yine yok, oran yalnız ipucunda.
  const headDotTitle = info && headHealth ? healthDotTitle(headHealth, lang, { errorRatePct: info.errorRate, openProblems }) : undefined;

  if (!svc) {
    return (
      <>
        <Topbar title={tn('page.service')} range={range} onRangeChange={setRange} envApplies />
        <PageShell><Empty icon="⚠" title={tn('svc.missing')} /></PageShell>
      </>
    );
  }


  return (
    <>
      <Topbar title={`${tn('page.service')} · ${svc}`} range={range} onRangeChange={setRange} envApplies sampling="services" />
      <PageShell>
        {/* Service identity header (design handoff app.jsx .svc-head): big
            status dot + bare service name + runtime badge + health pill. */}
        {/* v0.9.211 — identity row absorbed the catalog pill (was its own
            block below) and dropped the HEALTHY/WARNING/CRITICAL word: the
            status dot already carries that, on the SAME threshold. The KPI
            chips that used to sit in the toolbar are gone too — Overview's
            tiles are the one place a service's RED numbers live, with a
            delta and a single latency definition. Those chips disagreed
            with this dot (chip warned at >0, dot/badge at >1: a 0.5%-error
            service rendered a green dot next to an orange "Errors 0.50%")
            and their P99 included kafka spans while the Overview tile 200px
            below excluded them. */}
        {/* v0.10.1320 (operatör onaylı mockup "Öneri A") — başlık TEK satır:
            kimlik solda, gezinme sağda. Eski ikinci satır (oklu "All services" geri linki +
            yedi eşit buton) kalktı:
              • geri linki başlığın ÜSTÜNDE kırıntı (`.crumbs`, /trace emsali);
                hedef aynı navHref → pencere + env taşınır (v0.9.1320).
              • Pin, h1'in yanında yıldız anahtarı (IconButton ib-star, aria-pressed).
              • drill çipleri üç bitişik grup: bağımlılık+sinyaller · sağlık ·
                Traces (sağda tek). Renk düz --text (`subtle`): gezinme CTA değil.
              • Problems çipi açık problem sayısını (bundle'dan, ek istek yok)
                `.badge b-err` ile taşır; RED sayısı başlığa girmez (v0.9.211).
            Başlık artık `info` beklemiyor: gezinme yükleme/hata anında da
            erişilir; yalnız bundle'a bağlı nokta/rozet/katalog onu bekler. */}
        <div className="svc-head">
          <nav className="crumbs svc-head__crumbs" aria-label={tr('trio.crumbs')} data-tour="svc-crumbs">
            <Link to={navHref('/services', searchParams.toString())}>{tr('nav.services')}</Link>
            <span className="crumbs__sep" aria-hidden="true">›</span>
            <span className="crumbs__cur" aria-current="page" title={svc}>{svc}</span>
          </nav>
          <div className="svc-title">
            {/* v0.10.2488 — tek HealthDot (açık Problem'den; sağlıklı = nötr
                halka, K5). Metin alternatifi bileşende (title + aria-label). */}
            {/* 2026-12-19 audit S8 (D4 a) — nokta Problem'den; ipucu (headDotTitle) Problem'siz yüksek hatayı "kronik" der. */}
            {info && <HealthDot level={headHealth} size={12} title={headDotTitle} />}
            <h1>{svc}</h1>
            {/* v0.7.89 Cmd-K sabitleme — aynı toggleServicePin; v0.10.1320'den
                beri metinli buton değil, Services listesindeki yıldızla aynı dil. */}
            <IconButton variant="ghost" size="sm" className="ib-star" data-tour="svc-pin"
              active={pinned}
              aria-label={tr(pinned ? 'svc.head.unpin' : 'svc.head.pin')}
              tooltip={tr(pinned ? 'svc.head.unpin' : 'svc.head.pin')}
              icon={pinned ? '★' : '☆'}
              onClick={() => setPinned(toggleServicePin(svc))} />
            {info && runtimeQ.data && <ServiceRuntimeBadge rt={runtimeQ.data} iconSize={22} />}
            {info && <ServiceCatalogPill service={svc} />}
          </div>
          {/* Drill chips (v0.5.463) — DrillButton standardises the
              "view in X" cross-page navigation pattern; service +
              range propagate so the destination starts where the
              operator left off. v0.10.1320 — sıra ve gruplama operatör
              onaylı: [Backtrace | Logs | Endpoints] [Problems | Anomalies]
              [Traces]. Bağlantılar (to/params/range/carry) değişmedi. */}
          {/* Gruplar ui/ButtonGroup attached; çocuklar Button değil <Link>
              (DrillButton `subtle` = kenarlı a.sec, düz --text). Bitişik
              birleşim globals'ta `.btn-group.is-attached > a.sec`. */}
          {/* v0.10.1336 — data-tour çapaları (svc-crumbs / svc-pin / svc-nav): rehberli tur adım 3. */}
          <div className="svc-head__nav" data-tour="svc-nav">
            <ButtonGroup attached aria-label={tn('svc.drill.groupDeps')}>
              <DrillButton to="/service/backtrace" params={{ name: svc }} variant="subtle"
                title={tn('svc.drill.backtraceTip')}
                label={`↩ ${tn('page.backtrace')}`} />
              <DrillButton to="/logs" params={{ service: svc }} range={range} carry={SERVICE_PIVOT_CARRY} variant="subtle"
                title={tn('svc.drill.logsTip')}
                label={`≡ ${tn('nav.logs')}`} />
              {/* v0.9.309 (brief N6d) — /endpoints had NO contextual way
                  in: the page was reachable only from the sidebar and the
                  command palette, so an incident investigation never
                  descended to the per-route table. This is the drill an
                  operator wants right after "which service" — "which
                  ROUTE of it". env rides along for the same reason it
                  rides every other pivot since v0.9.307: a link must ask
                  the question the screen it left was asking. */}
              <DrillButton to="/endpoints" params={{ service: svc }} range={range} carry={SERVICE_PIVOT_CARRY} variant="subtle"
                title={tn('svc.drill.endpointsTip')}
                label={`⇄ ${tn('nav.endpoints')}`} />
            </ButtonGroup>
            <ButtonGroup attached aria-label={tn('svc.drill.groupHealth')}>
              {/* v0.10.2486 dilim 2 (audit §1.1 rota–etiket tersliği) — düğme "Problems"
                  diyor, sayacı açık Problem'leri sayıyordu ama /problems'e (Hatalar
                  sayfası) gidiyordu. Hedef artık sayacın saydığı yer: Problemler
                  (/inbox?service=). Hatalar menüden ve dikkat şeridinden açılır. */}
              <DrillButton to="/inbox" params={{ service: svc }} variant="subtle"
                title={tn('svc.drill.problemsTip')}
                label={<>⚠ {tn('nav.inbox')}{openProblems > 0 && <span className="badge b-err">{openProblems}</span>}</>} />
              <DrillButton to="/inbox" params={{ tab: 'signals', service: svc }} variant="subtle"
                title={tn('svc.drill.signalsTip')}
                label={`∿ ${tn('inbox.tab.signals')}`} />
            </ButtonGroup>
            {/* v0.10.2039 — servis sağlık kontrolü: "Sağlık" grubunun sağında AYRI
                düğme (gezinme değil, eylem: çekmecede salt-okunur kontrol turu
                koşar; ?hc=1). İstek yalnız tıklayınca. */}
            <ServiceHealthcheckButton service={svc} env={env} />
            <ButtonGroup attached aria-label={tn('nav.traces')}>
              <DrillButton to="/traces" params={{ service: svc }} range={range} carry={SERVICE_PIVOT_CARRY} variant="subtle"
                title={tn('svc.drill.tracesTip')}
                label={`⋮ ${tn('nav.traces')}`} />
            </ButtonGroup>
          </div>
        </div>
        {/* v0.10.784 — dikkat şeridi: Inbox sıralı, tıklanabilir problem /
            exception satırları; SLO burn-rate dipnot. Eski callout (bundle
            problemleri, SLO kartları, tıklanmaz) kalktı — operatör 2026-09-18. */}
        <ServiceAttentionStrip service={svc} fallbackProblems={problems} />

        {unread && <QueryErrorInline {...unread} />}
        {loading && <Spinner />}
        {!loading && bundleErr && (
          <QueryError error={bundleErr} data onRetry={() => setRetryNonce(n => n + 1)}>
            {uiTIn(lang, 'ui.m.thisServicesDataCouldNotBe')}
          </QueryError>
        )}
        {tab !== 'server' && <ServiceNoTracesNote loading={loading} bundleErr={bundleErr ?? (bundleFailed.length ? 'failed' : null)} info={info} operations={operations} endpoints={endpoints} />}
        {!loading && (
          <div className="soft-wait"
            aria-busy={refreshing}>
            {/* v0.5.293 — Operator-reported: tabs go immediately
                under the KPI / problems header so the
                Operations table is the FIRST body element on
                the page. DeployHistoryPanel moved into Details
                (no longer outranks the per-endpoint table;
                the by-operation RED charts that moved with it
                were removed in v0.10.2154). Tab persists in the URL
                so a saved link / refresh lands on the same
                sub-view. */}
            {/* v0.10.1023 — rozet Raw tablonun gösterdiği satır sayısı
                (bölünmüş çıplak fiil satırları dahil). */}
            <TabStrip
              tab={tab}
              onChange={setTab}
              opCount={rawOps.rows.length}
              server={isServer || tab === 'server'} />
            {/* Dalga 3 — grafikte sürüklenip yakınlaştırılınca: seçili dilim vs
                operatörün penceresi (zoomBase), servis kapsamında BubbleUp. */}
            <BrushCompare range={range} zoomBase={zoomDepth > 0 && tab !== 'server' ? zoomBase : null}
              baseline={heatmapFilters(svc, scopeCluster || undefined, undefined, false, env || undefined)} />

            {tab === 'overview' && (
              <ServiceOverview service={svc} range={range} windowNs={rangeNs} info={info} operations={operations}
                opsState={opsState} endpoints={endpoints} onZoom={handleZoom} onZoomReset={handleZoomReset} env={env} cluster={scopeCluster} />
            )}
            {tab === 'logs' && <ServiceLogsTab service={svc} range={range} windowNs={rangeNs}
              onZoom={handleZoom} onZoomReset={handleZoomReset} />}
            {tab === 'topology' && <ServiceTopologyTab service={svc} range={range} />}
            {tab === 'infra' && <ServiceInfraTab service={svc} range={range}
              onZoom={handleZoom} onZoomReset={handleZoomReset} />}
            {/* v0.10.981 — GitOps: Argo uygulamaları (argocd_app_info) + servisin
                rollout'ları (workload_rollouts). Kendi sabit pencereleri var
                (iş yükü 24 sa, rollout 7 gün); sayfa aralığını okumaz. */}
            {tab === 'gitops' && <ServiceGitOpsTab service={svc} />}
            {tab === 'http' && <ServiceHttpMetricsTab service={svc} range={range} env={env} cluster={scopeCluster} onZoom={handleZoom} onZoomReset={handleZoomReset} />}
            {tab === 'messaging' && <ServiceMessagingTab service={svc} range={range} env={env} cluster={scopeCluster} onZoom={handleZoom} onZoomReset={handleZoomReset} />}
            {tab === 'server' && (
              <Suspense fallback={<Spinner />}>
                <ServiceServerTab servers={landingHeld ? undefined : serversQ.data} range={range} windowNs={rangeNs}
                  onZoom={handleZoom} onZoomReset={handleZoomReset} />
              </Suspense>
            )}
            {/* v0.9.63 — v0.9.62'nin sekme-tepesi RED üçlüsü OPERATÖR
                KARARIYLA geri alındı ("gereksiz olmuş"); Operations sekmesi
                tabloya odaklı kalır. v0.10.2154 — aynı üçlünün Details'teki
                evi (Performance bölümü) de operatör kararıyla kalktı.
                Yeniden ekleme. */}
            {tab === 'operations' && (
              <OperationsTable service={svc} changes={opChanges} rows={displayedOps} range={range}
                preset={range.preset}
                onWiden={() => setRange({ preset: DEFAULT_RANGE_PRESET })}
                normalized={normalized}
                onToggleNormalized={setNormalized}
                splitVerbs={normalized ? 0 : rawOps.split}
                onZoom={handleZoom} onZoomReset={handleZoomReset}
                loading={opsLoading} error={normalized ? (isUnread(normOpsQ) ? readErrorMessage(normOpsQ.error, lang) : undefined) : opsUnread ? readErrorMessage(bundleErr ?? '', lang) : undefined} />
            )}
            {tab === 'details' && (
              <div>
                {/* v0.9.380 (redesign D4) — bölümler tam genişlikte; v0.10.2133
                    (S2) ToC rayı kalktı; dtl-* kimlikleri derin link / CoSRE
                    hedefi olarak kalır. v0.10.2436 (operatör onayı 2026-11-21,
                    Elastic APM adı "Metrics"): sıra Runtime → uygulama
                    metrikleri → Clusters → Database; Latency (heatmap) ve ?op=
                    kapsam şeridi kalktı (operasyon kapsamı Operations
                    sekmesinde). */}
                <div id="dtl-props"><DetailsPropsStrip service={svc} range={range} /></div>
                {/* v0.10.2436 — Runtime Infrastructure sekmesinden taşındı (ilk
                    bölüm; başlık + #runtime-sec çapası bileşenin içinde). */}
                <div className="ov-mb">
                  <Suspense fallback={<Spinner />}>
                    <ServiceRuntimeSection service={svc} range={range}
                      onZoom={handleZoom} onZoomReset={handleZoomReset} />
                  </Suspense>
                </div>
                {/* v0.9.784 — OTLP metrik paneli; set servisin KENDİ kataloğundan
                    (ad hardcode YOK), panel yoksa bölüm de yok. v0.10.2436 —
                    Metrics sekmesinin ana gövdesi: kapanır satır değil, açık. */}
                {hasMetricPanels && (
                  <>
                    <SectionHead id="dtl-metrics" title="Uygulama metrikleri" source="metric_points"
                      badges={<span className="badge b-gray" title={t('ui.t.metricPointsHasNo', lang)}>{t('ui.t.wholeService', lang)}</span>} />
                    <LazyMount minHeight={240}>
                      <DetailsMetricsSection service={svc} rangeNs={rangeNs}
                        onZoom={handleZoom} onZoomReset={handleZoomReset} />
                    </LazyMount>
                  </>
                )}
                {/* v0.10.151 (operatör): Clusters ve Database — çok-cluster'lı
                    prod'da "hangi cluster'da ne oluyor?" ve "hangi sorgu?". */}
                <SectionHead id="dtl-clusters" title={uiTIn(lang, 'ui.m.clusters')} />
                <div className="ov-mb">
                  <LazyMount minHeight={140}>
                    <ServiceClusterBreakdown service={svc} range={range} />
                  </LazyMount>
                </div>
                {/* v0.10.717 — kaynak rozeti: panel ham spans okur
                    (db_statement_summary_5m yalnız /slow-queries + alarm). */}
                <SectionHead id="dtl-db" title={uiTIn(lang, 'ui.m.database')}
                  badges={<>
                    {scopeCluster && <span className="badge b-info mono">cluster: {scopeCluster}</span>}
                    {!scopeCluster && <ClusterModeToggle value={dbByCluster} onChange={setDbByCluster} label={t('ui.t.breakdownDbStatement', lang)} />}
                  </>}
                  actions={<Link to="/databases/slow-queries">{tr('stmt.allStatements')} →</Link>} />
                <div className="ov-mb">
                  <LazyMount minHeight={300}>
                    <DBQueriesPanel service={svc}
                                    from={rangeNs.from}
                                    to={rangeNs.to}
                                    cluster={scopeCluster}
                                    env={env}
                                    byCluster={dbByCluster && !scopeCluster}
                                    range={range}
                                    defaultOpen />
                  </LazyMount>
                </div>
                {/* v0.10.2132 (S1) — aşağıdaki bölümler varsayılan KAPALI satır:
                    gövde (ve okumaları) yalnız açılınca. */}
                <CollapsedSection id="dtl-endpoints" title="Endpoints" summary={t(ENDPOINTS_SUMMARY_KEY, lang)}
                  source={endpointsHead.source} badges={endpointsHead.badges} meta={endpointsHead.meta} actions={endpointsHead.actions}
                  open={sectionOpen('dtl-endpoints')} onOpenChange={setSectionOpen('dtl-endpoints')}>
                  <DetailsEndpointsSection service={svc} range={range} rangeNs={rangeNs} env={env} />
                </CollapsedSection>
                {/* v0.10.2436 — başlık "Rollouts" (yeni Runtime bölümüyle ad
                    çakışmasın); kimlik dtl-runtime derin link için aynı. */}
                <CollapsedSection id="dtl-runtime" title={uiTIn(lang, 'ui.m.rollouts')} summary={<DetailsDeploysSummary service={svc} />}
                  source="spans · service.version × cluster"
                  badges={scopeCluster && <span className="badge b-info mono">cluster: {scopeCluster}</span>}
                  open={sectionOpen('dtl-runtime')} onOpenChange={setSectionOpen('dtl-runtime')}>
                  {/* Recent rollouts — #deploys anchor preserved so the
                      /deploys "history →" link still scrolls here (v0.10.2132:
                      çapa kapalı bölümü önce açar). */}
                  <div id="deploys">
                    <LazyMount minHeight={160}>
                      <DeployHistoryPanel service={svc} cluster={scopeCluster} range={range}
                        onZoomWindow={(tNs) => handleZoom(tNs / 1e9 - 1800, tNs / 1e9 + 1800)} />
                    </LazyMount>
                  </div>
                </CollapsedSection>
                {/* CoSRE Faz E — ekip notları: açık düzeltmeler + kök neden
                    etiketlerinden öğrenilen notlar (görüntüle / düzenle /
                    emekliye ayır / sil). Kapalıyken chunk ve okuma yok. */}
                <CollapsedSection id="dtl-cosre-notes" title={tr('cmem.title')}
                  open={sectionOpen('dtl-cosre-notes')} onOpenChange={setSectionOpen('dtl-cosre-notes')}>
                  <Suspense fallback={<Spinner />}>
                    <ServiceCosreNotes service={svc} />
                  </Suspense>
                </CollapsedSection>
              </div>
            )}

            {/* v0.6.51 — SLO health strip. Unifies SLO status into the
                service detail page (was /slos-only). One chip per SLO:
                target, current SLI, budget bar, burn-rate badge. Click
                jumps to /slos. Hidden when the service has no SLOs.
                v0.9.282 (operatör) — strip sekme şeridinin ÜSTÜNDEYDİ,
                her sekmede ilk gövde öğesini aşağı itiyordu ("gereksiz
                yer kaplıyor"). Artık içeriğin en altında: SLO'lar hâlâ
                her sekmede görünür, ama triage tablosu tepeyi alır. */}
            {slos.length > 0 && (
              <div id="svc-slos" style={{
                border: '1px solid var(--border)', background: 'var(--bg1)',
                borderRadius: 6, padding: 12, marginTop: 14,
              }}>
                <div style={{ display: 'flex', alignItems: 'center', gap: 8, marginBottom: 8 }}>
                  <span style={{ fontWeight: 600, fontSize: 13 }}>
                    {uiTIn(lang, 'ui.m.slos')}{slos.length})
                  </span>
                  <span style={{ flex: 1 }} />
                  <Link to="/slos" style={{ fontSize: 11 }}>{uiTIn(lang, 'ui.m.manageInSlos')}</Link>
                </div>
                <div style={{
                  display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(300px, 1fr))', gap: 8,
                }}>
                  {slos.map(o => (
                    <ServiceSLOChip key={o.id} slo={o} />
                  ))}
                </div>
              </div>
            )}
          </div>
        )}
      </PageShell>
    </>
  );
}

// ServiceSLOChip — compact one-SLO health card for the service
// detail page's SLO strip (v0.6.51). Target + current SLI + a
// budget-remaining bar + burn-rate badge. Self-contained so the
// strip stays a simple .map(); links to /slos for full management.
function ServiceSLOChip({ slo }: { slo: SLORow }) {
  'use memo'; // React Compiler pilotu (annotation modu, vite.config.ts)
  const st = slo.status;
  const lang = useLang(); // v0.10.2487 — bütçe tüketimi düz cümle (§1.4)
  // v0.10.801 — olaysız pencere (noData) gri: ne sağlıklı ne ihlal.
  const noData = !!st?.noData;
  const healthy = noData ? false : (st?.healthy ?? true);
  const budget = st ? Math.max(0, Math.min(1, st.budgetRemaining)) : 1;
  // Budget bar tint: neutral > 25% left, amber 0–25%, red exhausted.
  // v0.10.929 (K5) — sağlıklı bütçe nötr (--text3); renk yalnız sapmada.
  const budgetCls = budget > 0.25 ? 'var(--text3)' : budget > 0 ? 'var(--warn)' : 'var(--err)';
  const burn = st?.burnRate ?? 0;
  return (
    <div style={{
      padding: 10, borderRadius: 6,
      background: 'var(--bg2)', border: '1px solid var(--border)',
      // v0.10.929 (K5) — sağlıklı SLO rayı nötr; kırmızı yalnız ihlalde.
      borderLeft: `3px solid ${noData || healthy ? 'var(--border)' : 'var(--err)'}`,
    }}>
      <div style={{ display: 'flex', alignItems: 'center', gap: 6, marginBottom: 6 }}>
        <span style={{ fontSize: 12, fontWeight: 600 }}>{slo.name}</span>
        <span style={{ flex: 1 }} />
        <span className={`badge ${noData || healthy ? 'b-gray' : 'b-err'}`} style={{ fontSize: 10 }} title={serverText(st?.hint, st?.hintMsg, lang)}>
          {st ? <>{t(noData ? 'svc.slo.noData' : healthy ? 'svc.slo.healthy' : 'svc.slo.breached', lang)}</> : t(slo.statusFailed ? 'unread.statusFailed' : 'svc.slo.noStatus', lang)}
        </span>
      </div>
      <div style={{ fontSize: 11, color: 'var(--text2)', marginBottom: 6 }}>
        {slo.sliType === 'latency' ? tf('svc.slo.latency', lang, { ms: slo.thresholdMs }) : t('svc.slo.availability', lang)}
        {` · ${t('svc.slo.target', lang)} `}<b>{percent(slo.target, lang, { from: 'ratio', digits: 2 })}</b>
        {st && !noData && <> · SLI <b style={{ color: healthy ? 'var(--text)' : 'var(--err)' }}>{percent(st.sli, lang, { from: 'ratio', digits: 2 })}</b></>}
      </div>
      {st && !noData && (
        <>
          {/* Budget-remaining bar */}
          <div style={{ height: 6, borderRadius: 3, background: 'var(--bg0)', overflow: 'hidden', marginBottom: 4 }}>
            <div style={{ height: '100%', width: `${budget * 100}%`, background: budgetCls }} />
          </div>
          <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 10, color: 'var(--text3)' }}>
            <span>{tf('svc.slo.budgetLeft', lang, { pct: percent(budget, lang, { from: 'ratio', digits: 0 }) })}</span>
            <span title={tf('slo.burn.title', lang, { x: multiplier(burn, lang, 2) })}
              style={{ color: burn > 1 ? 'var(--err)' : 'var(--text3)' }}>
              {tf('slo.burn', lang, { x: multiplier(burn, lang, 2) })}
            </span>
          </div>
        </>
      )}
    </div>
  );
}

// v0.5.292 — TabStrip sits between the persistent header
// (KPIs / problems / deploy markers / RED charts) and the
// per-tab body. Style mirrors the existing Topology tabs
// (no separate component yet; both surfaces use a plain
// button row + active-tab outline).
function TabStrip({ tab, onChange, opCount, server }: {
  tab: ServiceTab;
  onChange: (t: ServiceTab) => void;
  opCount: number;
  /** Servis bir ajanlı sunucunun kendi servisi: "Sunucu" sekmesi (en sonda, şerit kaymaz). */
  server: boolean;
}) {
  'use memo'; // React Compiler pilotu (annotation modu, vite.config.ts)
  // v0.10.2486 dilim 2 — sekme adları katalogdan (tab.*); sıra değişmedi.
  const tn = useT();
  const items: { key: ServiceTab; label: string; hint?: string }[] = [
    { key: 'overview',   label: tn('tab.overview') },
    { key: 'operations', label: tn('tab.operations'), hint: opCount > 0 ? `${opCount}` : undefined },
    { key: 'details',    label: tn('tab.metrics') }, // v0.10.2436 — Elastic APM adı; URL anahtarı `details`
    { key: 'infra',      label: tn('tab.infra') },
    { key: 'gitops',     label: tn('tab.gitops') }, // v0.10.981
    { key: 'http',       label: tn('tab.http') }, // v0.10.1244; v0.10.1566 ad HTTP/GRPC, gRPC eki yok (operatör: "başlıkta +grpc demesine gerek yok")
    { key: 'messaging',  label: tn('tab.messaging') }, // v0.10.1536 — Kafka istemci metrikleri (Grafana panosu paritesi)
    { key: 'topology',   label: tn('tab.topology') },
    { key: 'logs',       label: tn('tab.logs') },
    ...(server ? [{ key: 'server' as const, label: tn('tab.server') }] : []),
  ];
  // The house `.tab-strip` set — same active colour, underline weight and
  // padding as Settings, Anomalies, Endpoints and the eight other strips
  // (v0.9.900, BB7). `svc-tabs` taşıdığı yapışkanlık v0.10.1987'de kalktı
  // (operatör): şerit sayfayla birlikte kayar; sınıf yalnız boşluğu taşır.
  return (
    <UiTabStrip ariaLabel={tn('svc.tabs.aria')} className="svc-tabs" value={tab} onChange={onChange}
      tabs={items.map(it => {
        const label = <>{it.label}{it.hint && <span className="tab-count">{it.hint}</span>}</>;
        // v0.10.1336 — rehberli tur adım 3 çapası; TabStrip atomu düğmeye öznitelik geçirmez.
        return { key: it.key, label: it.key === 'operations' ? <span data-tour="svc-tab-operations">{label}</span> : label };
      })} />
  );
}

export default function ServiceDetailPage() {
  'use memo'; // React Compiler pilotu (annotation modu, vite.config.ts)
  return (
    <Suspense fallback={<Spinner />}>
      <ServiceDetailInner />
    </Suspense>
  );
}

