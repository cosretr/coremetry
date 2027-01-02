// entityTrio/ServicePage — servis sayfası. Şerit + ölçüler VM HTTP histogramı;
// "yalnız endpoint" çipi route süzgeci olur; "yalnız pod" çipinde VM'de pod
// etiketi olmadığından şerit /api/entity-trio/pod (bu servisin span'leri).
// Genel: operasyonlar (mevcut uç), endpoint tablosu, pod tablosu (endpoint
// çipi varsa pod × endpoint: /api/endpoints/split).
import { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react';
import { Link, useSearchParams } from 'react-router';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { useLang, useT } from '@/lib/i18n';
import { AIExplainButton } from '@/components/ai/AIExplainButton';
import { IconSparkles } from '@/components/icons';
import { DataTable, MiddleEllipsis, type ColumnDef } from '@/components/coremetry/DataTable';
import type { ChartTimeRegion } from '@/lib/chart/overlays';
import type { NeighborStat } from '@/lib/types';
import { epId, epLabel, parseEpId, parsePodId, scopedClusters, scopeIds, type TrioTab } from './model';
import type { TrioNav } from './nav';
import {
  podSeenRed, useClusterRef, useEndpointRows, useEndpointSplit, useOpenProblems, usePodSeen, useServiceMeta, useServicePods, useTrioWindow, momentWindow, useEndpointRed, useServiceRed,
  useServiceErrorRate,
} from './data';
import { healthFromProblems, withErrorRate } from './health';
import type { PodRowT, RedRowT } from './columns';
import { podPanel, podRowsFromService, podRowsFromSplit, redPanel, redRowFromEndpoint } from './rows';
import { Card, Facts, Note, RedMetricPanels, StackList, TrioFrame, momentRegions, type PanelView, type StackLine } from './frame';
import { ChangesTab, LogsTab, ProblemsTab, logPanel, rolloutRegions, useAnnotations } from './tabs';
import { durText, pctText, rateText, RedTable } from './tables';
import { ServicePodsCard, hostPageHref } from './ServicePodsCard';
import { useS } from './i18n';
import { endpointScopeMethod } from '@/pages/endpoints/endpointParam';
import { ServiceTopologyTab } from '@/pages/service/ServiceSignalTabs';
import { BacktraceBody } from '@/pages/ServiceBacktrace';
import { ServiceInfraTab } from '@/pages/service/ServiceInfraTab';
import { useServiceHosts } from '@/pages/service/ServiceHostInfra';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';
import { clusterHref } from '@/lib/entityHref';
import { hostStackMode } from './hostStack';
import { PodCount, podStates } from './PodCount';
import { useMetricsLayout } from './metricsLayout';
import { ServiceGitOpsTab } from '@/pages/service/ServiceGitOpsTab';
import { ServiceHttpMetricsTab } from '@/pages/service/ServiceHttpMetricsTab';
import { ServiceMessagingTab, } from '@/pages/service/ServiceMessagingTab';
import { ServiceLogsTab } from '@/pages/service/ServiceSignalTabs';
import { DbCard } from '@/pages/service/OverviewTables';
import { TopEndpointsCard } from '@/pages/service/TopEndpointsCard';
import { ServiceAttentionStrip } from '@/components/ServiceAttentionStrip';
import { ServiceCatalogPill } from '@/components/ServiceCatalogPill';
import { ServiceHealthcheckButton } from '@/components/coremetry/ServiceHealthcheck';
import { BrushCompare } from '@/components/coremetry/BrushCompare';
import { Button } from '@/components/shadcn/button';
import { heatmapFilters } from '@/pages/service/heatmapFilters';
import { isServicePinned, recordServiceVisit, toggleServicePin } from '@/lib/recentServices';
import { tracesPivotHref } from '@/lib/pivotHref';
import { entityLogsHref } from './headLinks';
import { ServiceMetricsBody, ServiceAnomalies, ServiceSlos, ServiceNoTraces, ServiceOpsClassic, ServiceExceptions, useServiceAnomalyBands, useServiceBundle } from './ServiceClassic';
import { encodeFilters } from '@/lib/urlState';
import { LanguageIcon } from '@/components/RuntimeIcons';
import { formatRuntime } from '@/components/ServiceRuntimeBadge';
import { NEIGHBORS_CAP_S, ServiceOverview, type OverviewTile } from '@/pages/service/Overview';
import { ServiceNeighbors } from '@/components/ServiceNeighbors';
import { rangeToSince } from '@/lib/utils';
import { clock } from '@/lib/format/time';
import { errorTone } from '@/lib/format/tone';
import { Spinner } from '@/components/Spinner';
import { useServerTab } from './serverTab';
import { CallerLine, TopIncreaseLine } from './ServiceLines';
import { ChartSyncGroup } from '@/lib/chart/syncGroup';
import { msSyncKey } from '@/lib/chart/syncNamespace';
import { parseCompareParam } from '@/lib/chart/compareParam';
import { failedBundleSections, failedSections } from './failedSections';
import { isUnread } from '@/lib/unreadParts';

// "Sunucu" sekmesi: klasik sayfayla aynı gövde, yalnız açılınca iner.
const ServiceServerTab = lazy(() => import('@/pages/service/ServiceServerTab'));
const ServiceWindowsMetrics = lazy(() => import('./ServiceWindowsMetrics'));
// Üç karonun okumaları (Overview.tsx, useHttpPromql).
const TILE_READS: ReadonlySet<string> = new Set(['service-metric-red', 'service-metric-throughput', 'service-rt-avg-total', 'ov-http-total', 'http-metrics', 'service-overview-red', 'service-overview-entry-red']);
const NO_SERVER_TAB: readonly TrioTab[] = ['sunucu'];

// LanguageIcon'un IconGeneric'e düşmediği diller (components/RuntimeIcons.tsx switch'i).
const KNOWN_LANGS: ReadonlySet<string> = new Set(['java', 'kotlin', 'dotnet', 'csharp', 'go', 'nodejs', 'javascript', 'webjs', 'python', 'ruby', 'php', 'rust']);

export default function ServicePage({ nav: pageNav }: { nav: TrioNav }) {
  const s = useS();
  const tr = useT();
  const lang = useLang();
  const tl = useT();
  const w = useTrioWindow();
  const service = pageNav.state.id;
  const [rawSp] = useSearchParams();
  const bundle = useServiceBundle(service, w.from, w.to, w.env);
  // Klasik ?cluster= kapsamı (Topbar cluster seçimi): BrushCompare, DB, rollout'lar, HTTP sekmesi.
  const scopeCluster = rawSp.get('cluster') ?? '';
  const srv = useServerTab(pageNav, !!rawSp.get('tab'), w.range, bundle);
  const { nav } = srv;
  const { state } = nav;
  const [nowMs] = useState(() => Date.now());
  const epScope = scopeIds(state, 'endpoint')[0];
  const ep = epScope ? parseEpId(epScope) : null;
  const podScope = scopeIds(state, 'pod')[0];
  const podIdKey = podScope ? parsePodId(podScope) : null;
  // Çipteki cluster adres değeri (varlık kimliği / adı) → span cluster değeri (varlık modeli).
  const podRef = useClusterRef(podIdKey?.cluster ?? '');
  const podKey = podIdKey ? { ...podIdKey, cluster: podRef.span } : null;

  // Şerit kaynağı: pod çipi > endpoint çipi > servis (hepsi koşulsuz çağrılır, `enabled` ile).
  const epRed = useEndpointRed(!podKey && ep ? ep : null, state.src, w);
  // Çipsiz sayfada şerit çizilmez; servis RED seti yalnız Metrik sekmesinde görünür.
  const svcRed = useServiceRed(service, state.src, w, !podKey && !ep && state.tab === 'metrik');
  const vm = ep ? epRed : svcRed;
  const seen = usePodSeen(podKey, service, w, !!podKey && !podRef.loading);
  const red = podKey
    ? podSeenRed(seen.data, seen.isPending, seen.isError, ep ? [`${s('kindl.endpoint')} ${epLabel(epScope!)}`] : undefined, w.to)
    : vm;
  // Endpoint listesi (5 rota sorgusu) yalnız çip, Yığın menüsü ya da İlişkiler sekmesi açıkken görünür.
  const [stackOpened, setStackOpened] = useState(false);
  const eps = useEndpointRows(service, w, !!podKey || !!ep || stackOpened || state.tab === 'iliski' || state.panel.startsWith('ep:'));
  const pods = useServicePods(service, w);
  const split = useEndpointSplit(ep ? { service, path: ep.path, method: endpointScopeMethod(ep, ep.entry) || undefined } : null, w);
  const problems = useOpenProblems([service]);
  const healthBase = (problems.pending || problems.error) && !problems.items.length ? healthFromProblems(null, 'service', service) : healthFromProblems(problems.items, 'service', service);
  const meta = useServiceMeta(service);
  const ann = useAnnotations([service], w.from, w.to);
  // Klasik Overview chartRegions: deploy işaretleri önce, anomali bantları (?bands=1) sonra.
  const bands = useServiceAnomalyBands(service, w.from, w.to);
  const regions = useMemo(() => [...rolloutRegions(ann.items, s('ev.rollout')), ...bands.regions], [ann.items, s, bands.regions]);
  // Kapsam çipi yokken sekmelerin üstü = klasik Overview "golden signals" bloğu AYNEN
  // (karolar + kaynak / altyapı / karşılaştırma + üç grafik; kaynak klasik ?src=, varsayılan
  // metrik). Klasik blok kapsamı süzemez: pod / endpoint çipinde prototip şeridi kalır.
  const classicGolden = !podKey && !ep;
  const comparePrev = parseCompareParam(rawSp.get('compare')) === 'prev';
  const errRate = useServiceErrorRate(service, { ...w, cluster: scopeCluster }, healthBase.state === 'none', bundle.data?.service?.errorRate);
  const health = withErrorRate(healthBase, errRate.pct, errRate.fromSpans);
  const windowNs = useMemo(() => ({ from: w.from, to: w.to }), [w.from, w.to]);
  // Klasik blok deploy ▼ + anomali bantlarını kendisi çizer; buradan yalnız rollout'lar + sabit an.
  const goldenExtra = useMemo(() => momentRegions(rolloutRegions(ann.items, s('ev.rollout')), state.t, state.t == null ? '' : s('chip.moment', { t: clock(state.t * 1000) })),
    [ann.items, s, state.t]);
  // Çağıran satırı "şu an"ı okur: saat sayfa açılışından değil, aralık değiştiği andan.
  const live = useMemo(() => w.to / 1e6 >= Date.now() - 120_000, [w.to]);
  const nb = rangeToSince(w.range, NEIGHBORS_CAP_S);
  const [pinned, setPinned] = useState(() => isServicePinned(service));
  // Klasik Service.tsx v0.7.89: ziyaret Cmd-K "son görülen servisler" listesine yazılır.
  useEffect(() => { recordServiceVisit(service); }, [service]);
  // Dil ikonu: klasik başlık rozetiyle aynı veri (api.serviceRuntime; anahtar İlişkiler · Runtime kartıyla ortak,
  // ek istek yok) ve aynı LanguageIcon / formatRuntime. Bilinmeyen dilde tür ikonu kalır.
  const runtimeQ = useQuery({ queryKey: ['trio-runtime', service], queryFn: () => api.serviceRuntime(service), staleTime: 300_000, retry: 1 });
  const rt = runtimeQ.data;
  const rtLabel = rt ? formatRuntime(rt) : '';
  const [unreadTiles, setUnreadTiles] = useState<OverviewTile[]>([]);
  const queryClient = useQueryClient();
  // Okunamayan bölümler (v0.10.2721): tek satırda adları; bölüm kendisi de "veri yok" demez.
  const bundleFailed = failedBundleSections(bundle);
  const failed = failedSections({ problems: problems.error, tiles: unreadTiles, bundle, pods: pods.isError, anomalies: bands.failed,
    changes: ann.error, runtime: isUnread(runtimeQ), servers: srv.failed, owner: isUnread(meta) });
  const retryFailed = () => {
    if (problems.error) problems.refetch();
    if (bundleFailed.length) void bundle.refetch();
    if (pods.isError) void pods.refetch();
    if (bands.failed) void bands.refetch();
    if (ann.error) ann.refetch();
    if (srv.failed) void srv.refetch();
    for (const q of [runtimeQ, meta]) if (isUnread(q)) void q.refetch();
    // Karoların okumaları Overview'da: ekranda olup hata veren metrik okumaları.
    if (unreadTiles.length) void queryClient.refetchQueries({ type: 'active', predicate: q => TILE_READS.has(String(q.queryKey[0])) && (q.state.status === 'error' || q.queryKey[0] === 'service-metric-red') });
  };
  const langIcon = rt && KNOWN_LANGS.has((rt.language || '').toLowerCase())
    ? <span role="img" aria-label={rtLabel} title={rtLabel} style={{ display: 'inline-flex' }}><LanguageIcon lang={rt.language} size={22} /></span>
    : undefined;

  const epRows: RedRowT[] = eps.rows.filter(r => !ep || r.id === epScope).map(redRowFromEndpoint);
  const podRowsAll: PodRowT[] = useMemo(() => ep
    ? podRowsFromSplit(split.data?.values ?? [], pods.data?.pods ?? [], w.windowSec)
    : podRowsFromService(pods.data?.pods ?? [], w.windowSec), [ep, split.data, pods.data, w.windowSec]);
  const podRows = podKey ? podRowsAll.filter(r => r.name === podKey.pod) : podRowsAll;
  const podsPending = ep ? split.isPending : pods.isPending;
  const podsFailed = (ep ? split.isError : pods.isError) && !podRowsAll.length;
  const isPodSrc = red.source === 'pod-seen';

  // Servisin cluster'ları: sayfanın zaten okuduğu pod listesi (entity_seen_5m, pod → cluster); ad eşleştirme yok.
  const clusters = [...new Set((pods.data?.pods ?? []).map(p => p.cluster).filter(Boolean))].sort();
  const clusterLink = (c: string) => <Link to={clusterHref(c, nav.keep.range)} className="mono">{c}</Link>;
  // K8s dışı servis (hostStack.ts): örnekleri entity host'larıysa yığın
  // Cluster / Node / Workload / "N pod" yerine Host / OS / süreç der; k8s
  // pod'u da varsa k8s satırları kalır (pod sayısı yalnız gerçek pod'lar) ve
  // Host satırı eklenir.
  const svcHosts = useServiceHosts(service);
  const instNames = (pods.data?.pods ?? []).map(p => p.pod);
  const stackMode = hostStackMode(instNames, svcHosts.names);
  // Metrik sekmesi: bütün örnekleri Windows sunucusu olan serviste ayrı düzen (metricsLayout.ts).
  const metricsLayout = useMetricsLayout({
    hosts: svcHosts.isPending ? undefined : svcHosts.names,
    instances: pods.data ? instNames : pods.isError ? null : undefined,
    os: runtimeQ.isPending ? undefined : rt?.os ?? '',
    from: w.from, to: w.to, active: state.tab === 'metrik',
  });
  const hostLink = (h: string) => (
    <EntityLink to={{ kind: 'record', rec: { type: 'host', id: `host:${h}`, name: h, clusterId: '(host)' }, opts: { range: w.range } }} className="mono">{h}</EntityLink>
  );
  const hostLine: StackLine = { kind: 'host', label: s('stack.host'), value: svcHosts.names.length === 0 ? s('stack.unknown')
    : <span title={svcHosts.names.join(', ')}>{hostLink(svcHosts.names[0])}{svcHosts.names.length > 1 && <span className="trio-faint"> +{svcHosts.names.length - 1}</span>}</span> };
  const hostStack: StackLine[] = [
    hostLine,
    { kind: 'os', label: s('stack.os'), value: rt?.os || s('stack.unknown') },
    { kind: 'process', label: s('stack.process'), value: rtLabel || s('stack.unknown') },
  ];
  const k8sStack: StackLine[] = [
    { kind: 'cluster', label: s('stack.cluster'), value: clusters.length === 0 ? s('stack.unknown')
      : <span title={clusters.join(', ')}>{clusterLink(clusters[0])}{clusters.length > 1 && <>{' '}<span className="trio-faint">+{clusters.length - 1}</span>
        <span className="trio-faint">{' ('}{clusters.slice(1).map((c, i) => <span key={c}>{i > 0 && ', '}{clusterLink(c)}</span>)}{')'}</span></>}</span> },
    { kind: 'node', label: s('stack.node'), value: s('stack.unknown') },
    { kind: 'workload', label: s('stack.workload'), value: meta.data?.deployment ? <span className="mono">{meta.data.deployment}</span> : s('stack.unknown') },
    { kind: 'pod', label: s('stack.pod'), value: podKey ? <Link to={nav.hopHref('pod', podScope!)} className="mono">{podKey.pod}</Link> : pods.isError && !pods.data ? s('stack.unknown') : <PodCount rows={podStates(pods.data?.pods ?? [])} hosts={svcHosts.names} /> },
  ];
  const stack: StackLine[] = [
    ...(stackMode === 'host' ? hostStack : stackMode === 'mixed' ? [...k8sStack, hostLine] : k8sStack),
    { kind: 'service', label: s('stack.service'), value: service, here: true },
    { kind: 'endpoint', label: s('stack.endpoint'), value: ep ? <Link to={nav.hopHref('endpoint', epScope!)} className="mono">{epLabel(epScope!)}</Link> : eps.error ? s('stack.unknown') : eps.pending ? '…' : s('stack.nEps', { n: eps.rows.length }) },
  ];

  // Klasik Operations tablosu AYNEN (Service.tsx veri yolu); ad / satır tıkı klasik /traces'e (servis + operasyon süzgeci, aralık + ortam).
  const opsTable = (limit?: number) => <ServiceOpsClassic service={service} range={w.range} setRange={w.setRange} from={w.from} to={w.to} env={w.env}
    limit={limit} onZoom={w.handleZoom} onZoomReset={w.handleZoomReset} />;
  const tabBody = (tab: TrioTab) => {
    if (srv.held) return <Spinner />;
    switch (tab) {
      case 'genel': return (
        <>
          {classicGolden && (
            <section className="trio-card trio-golden">
              <ServiceOverview goldenOnly service={service} range={w.range} windowNs={windowNs} info={bundle.isPlaceholderData ? null : bundle.data?.service ?? null /* eski pencerenin sayısı yeni süreye bölünmesin */}
                operations={bundle.data?.operations ?? []} endpoints={bundle.data?.endpoints ?? []} env={w.env} cluster={scopeCluster}
                onZoom={w.handleZoom} onZoomReset={w.handleZoomReset} extraRegions={goldenExtra} onUnread={setUnreadTiles}
                lead={comparePrev && <TopIncreaseLine nav={nav} service={service} from={w.from} to={w.to} env={w.env} cluster={scopeCluster} nowMs={nowMs} />} />
            </section>
          )}
          <section className="trio-card">
            {(podKey || ep) && <Note>{s('card.epNote')}</Note>}
            {opsTable(4)}
            <div className="trio-foot"><Link to={nav.href({ tab: 'operasyon', panel: '' })}>{s('card.allOps', { n: bundleFailed.includes('operations') ? '—' : (bundle.data?.operations ?? []).length })}</Link></div>
          </section>
          {/* Klasik Overview "Giriş noktaları": Top endpoints (P50 / P99 / süre payı) + Top DB statements AYNEN
              (aynı bileşenler, aynı koşul: giriş span'i yoksa tek cümle; satır tıkları klasik hedefler). */}
          {/* Kapsam çipi varken prototipin kapsamlı endpoint tablosu (klasik kart kapsamı süzemez). */}
          {(podKey || ep) && (
          <Card title={s('card.eps')} count={epRows.length}>
            {podKey && <Note>{s('card.epNote')}</Note>}
            <RedTable kind="endpoint" rows={epRows} storageKey="trio-endpoints" withRatio={false}
              ctx={{
                hrefOf: r => nav.hopHref('endpoint', r.id), isOpen: r => state.panel === `ep:${r.id}`,
                onOpen: r => nav.go(nav.href({ panel: `ep:${r.id}` }), true), ariaLabel: s('card.eps'),
                state: eps.pending ? { kind: 'loading' } : eps.error ? { kind: 'error', error: eps.error } : { kind: 'empty', message: s('e.nodata') },
              }} />
          </Card>
          )}
          <div className="dtl-sech">{tl('ov.sech.entry')}{classicGolden && <CallerLine nav={nav} service={service} windowSec={w.windowSec} live={live} env={w.env} cluster={scopeCluster} />}</div>
          <div className="trio-stack">
            {/* v0.10.2721 — endpoint yoksa aynı operasyonlar ikinci kez çizilmez: hemen üstteki tabloda. */}
            <TopEndpointsCard service={service} range={w.range} endpoints={bundle.data?.endpoints ?? []}
              state={bundle.isPending ? { kind: 'loading' } : bundleFailed.includes('endpoints') ? { kind: 'error', message: s('fail.body') } : { kind: 'empty', message: tl(bundle.data?.operations?.length ? 'ov.ep.emptyOps' : 'ov.ep.empty') }}
              hrefOf={r => nav.hopHref('endpoint', epId({ service, method: r.family === 'grpc' ? r.method ?? '' : '' /* HTTP satırı bütün method'ların toplamı */, path: r.path, ...(r.family === 'grpc' ? { family: 'grpc' as const } : {}) }))} />
            <DbCard service={service} range={w.range} from={w.from} to={w.to} />
          </div>
          <ServicePodsCard nav={nav} rows={podRows} hosts={svcHosts} pending={podsPending} error={podsFailed} scoped={!!podKey || !!ep} cluster={podKey ? '' : scopeCluster} unappliedEnv={ep ? '' : w.env} range={w.range} nowMs={nowMs} />
        </>
      );
      case 'problem': return (
        <>
          {/* v0.10.2529 (operatör: "Problems sekmesinde exceptions en yukarıda olsun"); dikkat şeridi v0.10.2721'den beri her sekmenin üstünde. */}
          <ServiceExceptions service={service} env={w.env} />
          <ProblemsTab health={health} kind="service" />
          <ServiceAnomalies service={service} from={w.from} to={w.to} />
          <ServiceSlos service={service} />
        </>
      );
      // Kapsam / an yokken klasik log sekmesi AYNEN (histogram + desenler + arama);
      // pod çipi ya da sabitlenen an varsa kapsamlı liste (an vurgusu, container).
      case 'log': return !podKey && !ep && state.t == null
        ? <Card title={s('card.classicLogs')}><ServiceLogsTab service={service} range={w.range} windowNs={{ from: w.from, to: w.to }} onZoom={w.handleZoom} onZoomReset={w.handleZoomReset} /></Card>
        : <LogsTab nav={nav} from={w.from} to={w.to}
          scope={podKey ? { entity: `pod:${podRef.id || podKey.cluster}/${podKey.namespace}/${podKey.pod}`, pod: podKey.pod } : { service, ...(ep ? { note: s('lg.svcNote') } : {}) }} />;
      case 'metrik': {
        const syncKey = `trio:service:${service}`;
        const redPanels = (marks?: ChartTimeRegion[]) => <RedMetricPanels nav={nav} red={red} regions={marks ? [...regions, ...marks] : regions} withRate onRegionClick={bands.onRegionClick} syncKey={msSyncKey(syncKey) ?? syncKey} xRange={w.xRange} emptyText={s('e.nometric')} onZoom={w.handleZoom} onZoomReset={w.handleZoomReset} />;
        const body = { service, range: w.range, from: w.from, to: w.to, cluster: scopeCluster || podKey?.cluster || '', onZoom: w.handleZoom, onZoomReset: w.handleZoomReset };
        if (metricsLayout === 'pending') return <Spinner />;
        // Tek imleç grubu: RED, runtime, havuz ve uygulama metrikleri (taban ad syncKey; ms ekini çizen koyar).
        return <ChartSyncGroup.Provider value={syncKey}>{metricsLayout === 'windows'
          ? <Suspense fallback={<Spinner />}><ServiceWindowsMetrics hosts={svcHosts.names} site={marks => redPanels(marks)} syncKey={syncKey} {...body} /></Suspense>
          : <>{redPanels()}<ServiceMetricsBody {...body} /></>}</ChartSyncGroup.Provider>;
      }
      case 'iliski': return (
        <>
          {/* Klasik Overview "Bağlam": upstream / downstream bloğu AYNEN (aynı bileşen, aynı pencere tavanı). */}
          <section className="trio-card"><ServiceNeighbors service={service} since={nb.since} capped={nb.capped} range={w.range} defaultOpen /></section>
          <div className="trio-rel">
            <Card title={s('rel.upstream')}><Relations nav={nav} service={service} windowSec={w.windowSec} dir="in" /></Card>
            <Card title={s('rel.downstream')}><Relations nav={nav} service={service} windowSec={w.windowSec} dir="out" /></Card>
            <Card title={s('card.stack')}><StackList lines={stack} /></Card>
            <Card title={s('card.runtime')}><Runtime service={service} /></Card>
          </div>
          <DbCard service={service} range={w.range} from={w.from} to={w.to} />
        </>
      );
      case 'operasyon': return opsTable();
      // Klasik servis sayfasının sekmeleri AYNEN (operatör: "fonksiyonlar kaybolmasın").
      case 'topoloji': return <ServiceTopologyTab service={service} range={w.range} />;
      case 'backtrace': return <BacktraceBody svc={service} range={w.range} embedded />;
      // Değişiklikler ayrı sekme değil (operatör 2026-11-28: "çok tab oldu"): Altyapı'nın altında kart;
      // değişiklik yokken boş tablo yerine sekme altında tek satır (2027-01-01 onaylı yerleşim).
      case 'altyapi': {
        const none = !ann.pending && !ann.error && ann.items.length === 0;
        return (
          <>
            <ServiceInfraTab service={service} range={w.range} onZoom={w.handleZoom} onZoomReset={w.handleZoomReset}
              footNote={none ? <span title={s('ch.emptyBody')}>{s('tab.degisiklik')}: {s('ch.empty')}</span> : undefined} />
            {!none && <Card title={s('tab.degisiklik')} count={ann.pending || ann.error ? null : ann.items.length}><ChangesTab {...ann} /></Card>}
          </>
        );
      }
      case 'gitops': return <ServiceGitOpsTab service={service} />;
      case 'http': return <ServiceHttpMetricsTab service={service} range={w.range} env={w.env} cluster={scopeCluster || podKey?.cluster || ''} onZoom={w.handleZoom} onZoomReset={w.handleZoomReset} />;
      case 'mesaj': return <ServiceMessagingTab service={service} range={w.range} env={w.env} cluster={scopeCluster || podKey?.cluster || ''} onZoom={w.handleZoom} onZoomReset={w.handleZoomReset} />; // 2026-12-19 (M6) — HTTP sekmesiyle aynı kapsam
      case 'sunucu': return (
        <Suspense fallback={<Spinner />}>
          <ServiceServerTab servers={srv.servers} range={w.range} windowNs={windowNs} onZoom={w.handleZoom} onZoomReset={w.handleZoomReset} />
        </Suspense>
      );
      default: return null;
    }
  };

  const panel = (p: string): PanelView | null => {
    const i = p.indexOf(':');
    const k = p.slice(0, i), v = p.slice(i + 1);
    if (k === 'log') return logPanel(nav, v, s('col.msg'), podKey?.pod);
    if (k === 'pod') { const r = podRowsAll.find(x => x.id === v); const h = !!r && svcHosts.names.includes(r.name); return r ? podPanel(nav, r, w.windowSec, s(h ? 'kind.host' : 'kind.pod'), h ? hostPageHref(r.name, w.range) : undefined) : null; }
    if (k === 'ep') { const r = epRows.find(x => x.id === v); return r ? redPanel(nav, 'endpoint', r, w.windowSec, s('kind.endpoint')) : null; }
    return null;
  };

  // Servis sayfasında Trace sekmesi yok: Traces bağlantısı klasik /traces'e, aynı kapsam
  // (endpoint → http.route, pod → k8s.pod.name + cluster) ve pencere (sabit an → ±5 dk).
  const mw = momentWindow(state.t, w.from, w.to);
  // v0.10.2529 — Traces / Logs düğmeleri ?cluster= kapsamını da taşır (eski "⋮ Traces" DrillButton'ı gibi).
  const linkCluster = podKey?.cluster || scopeCluster;
  const tracesHref = tracesPivotHref({
    window: state.t != null ? { fromNs: mw.from, toNs: mw.to } : w.range, service, view: 'list',
    ...(linkCluster ? { cluster: linkCluster } : {}),
    ...(w.env ? { env: w.env } : {}), // v0.10.2530 — Topbar ortam kapsamı (endpoint düğmesiyle aynı)
    ...(ep || podKey ? { filters: encodeFilters([
      ...(podKey ? [{ k: 'k8s.pod.name', op: '=' as const, v: [podKey.pod] }] : []),
      ...(ep ? [{ k: 'http.route', op: '=' as const, v: [ep.path] }] : []),
    ]) } : {}),
  });
  // Klasik Service.tsx v0.9.212: yer imindeki ?tab=traces sessizce Genel'e düşmez, servis
  // kapsamlı /traces'e gider (aynı pencere / ortam). Ham parametre: sekme codec'i onu tanımaz.
  const legacyTraces = rawSp.get('tab') === 'traces';
  // Klasik v0.10.2436: eski ?tab=details&op=X derin bağlantısı Operations sekmesine, o operasyona süzülü açılır.
  // Yalnız DIŞARIDAN gelişte: sayfadayken Metrik'e geçince süzgeç ?opkeep='te bekler (nav.ts), yenileme de Metrik'te kalır.
  const [arrivedOnOp] = useState(() => state.tab === 'metrik' && !!rawSp.get('op'));
  const opMoved = useRef(false);
  const opHref = nav.href({ tab: 'operasyon' });
  useEffect(() => { if (arrivedOnOp && !opMoved.current) { opMoved.current = true; nav.go(opHref, true); } }, [arrivedOnOp, nav, opHref]);
  // v0.10.2529 (operatör: "Cluster kısmında bir cluster yazıyor") — başlık meta satırı: ilk pod'un
  // cluster'ı değil, kapsamdaki TÜM cluster'lar (sayfanın okuduğu pod listesi = varlık modeli);
  // pod çipi / ?cluster= kapsamı tek cluster'a daraltır. Namespace etiketli, aynı kapsamdan.
  const headClusters = scopedClusters(clusters, [podKey?.cluster, scopeCluster]);
  const headNamespaces = podKey ? [podKey.namespace].filter(Boolean)
    : [...new Set((pods.data?.pods ?? []).filter(p => !scopeCluster || p.cluster === scopeCluster).map(p => p.namespace).filter(Boolean))].sort();
  useEffect(() => { if (legacyTraces) nav.go(tracesHref, true); }, [legacyTraces, nav, tracesHref]);
  // Not ve BrushCompare span sekmelerinin; "Sunucu"da çizilmez (klasik Service.tsx).
  const onServer = state.tab === 'sunucu' || srv.held;
  const noTraces = !onServer && <ServiceNoTraces service={service} from={w.from} to={w.to} env={w.env} />;
  const brush = !onServer && <BrushCompare range={w.range} zoomBase={w.zoomDepth > 0 ? w.zoomBase : null} baseline={heatmapFilters(service, scopeCluster || undefined, undefined, false, w.env || undefined)} />;
  return (
    <TrioFrame nav={nav} range={w.range} xRange={w.xRange} setRange={w.setRange} env={w.env} red={red} regions={regions} onRegionClick={bands.onRegionClick}
      redEmpty={isPodSrc ? s('e.podNoSpan') : s('e.nometric')}
      head={{
        name: service, icon: langIcon, health, owner: meta.data?.ownerTeam, ownerInChip: !!meta.data?.ownerTeam, clusters: headClusters, namespaces: headNamespaces,
        // Klasik blok varken başlık sayıları yok: karolar aynı bilgiyi tek sorgudan verir (iki doğru olmasın).
        kpis: classicGolden ? [] : [
          { label: s('m.req'), value: rateText(red.win.rps, lang) },
          { label: s('m.err'), value: pctText(red.win.errPct, lang), tone: errorTone(red.win.errPct) },
          red.win.p95Ms == null && red.win.avgMs != null ? { label: s('m.avg'), value: durText(red.win.avgMs, lang) } : { label: s('m.p95'), value: durText(red.win.p95Ms, lang) },
        ],
        stack, onStackOpen: () => setStackOpened(true),
        // Ekip etiketlerinin eni servise göre değişir: düğme grubunda dururken bazı
        // servislerde bütün düğmeleri alt satıra itiyordu (operatör, 2026-12-29).
        catalog: <ServiceCatalogPill service={service} />,
        actions: (
          <>
            <AIExplainButton subject={{ kind: 'service-health', id: service, fromNs: w.from, toNs: w.to }} emphasis="strong"
              title={tr(w.env ? 'ai.askCosreServiceEnvHint' : 'ai.askCosreServiceHint')} label={<><IconSparkles /> <span>{tr('ai.askCosre')}</span></>} />
            <Button type="button" variant="ghost" size="icon-sm" aria-label={s(pinned ? 'h.unpin' : 'h.pin')} title={s(pinned ? 'h.unpin' : 'h.pin')}
              aria-pressed={pinned} onClick={() => setPinned(toggleServicePin(service))}>{pinned ? '★' : '☆'}</Button>
            <ServiceHealthcheckButton service={service} env={w.env} />
          </>
        ),
        // v0.10.2529 (operatör: "Logs page, Traces page gelsin") — Logs / Traces sayfası düğmeleri; eski
        // "⋮ Traces" DrillButton'ı ve menüdeki "Traces page" / "Logs page" bunların kopyasıydı, kalktı.
        tracesHref,
        logsHref: entityLogsHref({ window: w.range, service, cluster: linkCluster, env: w.env, pod: podKey?.pod }),
        extraLinks: [
          { label: s('ln.backtrace'), href: `/service/backtrace?name=${encodeURIComponent(service)}${nav.keepQs ? `&${nav.keepQs}` : ''}` },
          { label: s('ln.endpoints'), href: `/endpoints?service=${encodeURIComponent(service)}${nav.keepQs ? `&${nav.keepQs}` : ''}` },
          // Klasik başlık (v0.10.2486): Problems → /inbox?service=, Signals → /inbox?tab=signals.
          { label: s('ln.problems'), href: `/inbox?service=${encodeURIComponent(service)}` },
          { label: s('ln.signals'), href: `/inbox?tab=signals&service=${encodeURIComponent(service)}` },
        ],
      }}
      // Klasik düzen: "trace yok" notu sekmelerin üstünde, BrushCompare sekme şeridinin altında; çipsizken
      // golden signals, çipliyken prototip RED şeridi Genel sekmesinin başında (TrioFrame).
      problemStrip={<ServiceAttentionStrip service={service} fallbackProblems={problems.items} sloHref={`${nav.href({ tab: 'problem', panel: '' })}#svc-slos`} unreadShown={failed.includes('problems')} />}
      aboveTabs={<>
        {failed.length > 0 && (
          <div className="trio-pstrip" role="alert" data-testid="service-failed">
            <b>{s('fail.title')}</b><span style={{ flex: 1, minWidth: 0 }}>{failed.map(k => s(`fail.${k}`)).join(', ')}</span>
            <Button type="button" variant="outline" size="sm" onClick={retryFailed}>{s('fail.retry')}</Button>
          </div>
        )}
        {noTraces}
      </>} belowTabs={brush} hideRedStrip={classicGolden}
      onZoom={w.handleZoom} onZoomReset={w.handleZoomReset}
      tabCounts={{ operasyon: (bundle.data?.operations ?? []).length }}
      hiddenTabs={srv.show ? undefined : NO_SERVER_TAB}
      tabBody={tabBody} panel={panel} problemCount={health.state === 'open' ? health.problems.length : 0} />
  );
}

function Runtime({ service }: { service: string }) {
  const s = useS();
  const q = useQuery({ queryKey: ['trio-runtime', service], queryFn: () => api.serviceRuntime(service), staleTime: 300_000, retry: 1 });
  const r = q.data;
  if (isUnread(q)) return <Note>{s('fail.body')}</Note>;
  return <Facts items={[
    { k: s('f.lang'), v: r?.language },
    { k: s('f.runtime'), v: [r?.runtimeName, r?.runtimeVersion].filter(Boolean).join(' ') },
    { k: s('f.sdk'), v: r?.sdkVersion },
  ]} />;
}

interface RelRow extends NeighborStat { dir: 'in' | 'out' }
function Relations({ nav, service, windowSec, dir }: { nav: TrioNav; service: string; windowSec: number; dir?: 'in' | 'out' }) {
  const s = useS();
  const lang = useLang();
  const since = `${Math.max(1, Math.round(windowSec / 60))}m` as const;
  const q = useQuery({ queryKey: ['trio-neighbors', service, since], queryFn: () => api.serviceNeighbors(service, since), staleTime: 60_000, retry: 1 });
  const rows: RelRow[] = [...(q.data?.upstream ?? []).map(x => ({ ...x, dir: 'in' as const })), ...(q.data?.downstream ?? []).map(x => ({ ...x, dir: 'out' as const }))]
    .filter(r => !dir || r.dir === dir);
  const allCols: ColumnDef<RelRow>[] = [
    { id: 'name', label: s('col.entity'), width: 244, minWidth: 150, sortValue: r => r.name, naturalDir: 'asc' },
    { id: 'dir', label: s('col.dir'), width: 90, keepWidth: true, sortValue: r => r.dir },
    { id: 'kind', label: s('col.kind'), width: 68, keepWidth: true, priority: 3, sortValue: r => r.kind },
    { id: 'req', label: s('col.req'), width: 100, numeric: true, sortValue: r => r.calls },
    { id: 'err', label: s('col.errPct'), width: 79, numeric: true, sortValue: r => r.errorRate, tone: r => errorTone(r.errorRate) },
    { id: 'avg', label: s('col.avg'), width: 120, numeric: true, sortValue: r => r.avgMs },
  ];
  const cols = dir ? allCols.filter(c => c.id !== 'dir') : allCols;
  return (
    <DataTable<RelRow> storageKey={dir ? `trio-relations-${dir}` : 'trio-relations'} columns={cols} rows={rows} getRowKey={r => `${r.dir}:${r.id}`}
      sort={{ initial: { id: 'req', dir: 'desc' } }}
      state={q.isPending ? { kind: 'loading' } : q.isError ? { kind: 'error', error: q.error, onRetry: () => { void q.refetch(); } } : { kind: 'empty', message: s('e.nodata') }}
      // i18n-exempt: kod (koşullu ifade), kullanıcı metni değil
      renderCell={(r, c) => c.id === 'name' ? (r.kind === 'service' ? <Link to={nav.hopHref('service', r.name)} className="trio-el" title={r.name}>{r.name}</Link> : <MiddleEllipsis text={r.name} className="mono" />)
        : c.id === 'dir' ? s(r.dir === 'in' ? 'rel.in' : 'rel.out') : c.id === 'kind' ? r.kind
        : c.id === 'req' ? rateText(r.calls / windowSec, lang) : c.id === 'err' ? pctText(r.errorRate, lang) : durText(r.avgMs, lang)} />
  );
}
