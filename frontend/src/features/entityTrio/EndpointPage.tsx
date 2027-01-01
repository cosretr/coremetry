// entityTrio/EndpointPage — endpoint sayfası. Kimlik "<servis> <niteleyici> <route>"
// (model.ts EndpointKey: METHOD | @rpc | @grpc[:svc]); servis kimliğin parçası
// (karar 7-A: sabit çip). RED kaynağı klasik EndpointDetail + Endpoints listesi
// kuralıyla (data.ts pickRedSrc): RPC girişi span, ?src zorlar, aile 'spans'
// ise span, metrik boşsa span. Klasik bölümler AYNEN gömülü (işlev eşitleme,
// operatör 2026-11-28): HistogramSection, StatusSection, WhereTheTimeGoes,
// Split, Callers, FailingTraces, Exceptions, OperationCard, MetricREDStrip +
// MetricCharts (metrik kipinde), SpanREDStrip + SpanCharts (span kipinde), RouteAlertModal, AIExplainButton.
import { useMemo, useState } from 'react';
import { Link } from 'react-router';
import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { urlSpec, zParam, z, useUrlParams } from '@/lib/urlSchema';
import { snapHeavyWindow } from '@/lib/autoRefresh';
import { errorTone } from '@/lib/format/tone';
import { operatorEventsToRegions } from '@/lib/eventRegions';
import { httpPanelLinks } from '@/lib/httpMetricsLinks';
import { useMetricsExpand } from '@/components/chart/useMetricsExpand';
import { HttpEnvScopeBand } from '@/pages/service/httpMetricsViz';
import { SegmentedControl } from '@/components/coremetry/SegmentedControl';
import { useLang, useT } from '@/lib/i18n';
import { useAuth } from '@/components/AuthProvider';
import { Button } from '@/components/shadcn/button';
import { AIExplainButton } from '@/components/ai/AIExplainButton';
import { IconSparkles } from '@/components/icons';
import { RouteAlertModal } from '@/pages/alerts/RouteAlertModal';
import { useEndpointDetail, useEndpoints, useOperatorEvents } from '@/lib/queries';
import { useHttpPromql, useRedFamily, sectionEnvScope } from '@/lib/queries/httpMetrics';
import { endpointHttpQueries, endpointScope, LAT_QS, type LatQ } from '@/lib/httpMetrics';
import { httpEnvScopeReady } from '@/lib/httpEnvScopeNote';
import { pickFamilySection } from '@/lib/redFamily';
import { endpointAiMethod, type AISubject } from '@/lib/aiSubject';
import { serviceHref } from '@/lib/serviceHref';
import { tracesLink } from '@/pages/endpoints/links';
import { endpointScopeMethod, type EndpointRef } from '@/pages/endpoints/endpointParam';
import {
  HistogramSection, StatusSection, WhereTheTimeGoesSection, SplitSection, CallersSection, FailingTracesSection, ExceptionsSection,
} from '@/pages/endpoints/detailSections';
import { OperationCardSection } from '@/pages/endpoints/OperationCardSection';
import { MetricREDStrip, MetricCharts } from '@/pages/endpoints/MetricModeSections';
import { SpanCharts, SpanREDStrip } from '@/pages/endpoints/SpanModeSections';
import { spanFailKey, spanRowOf, spanRowParams } from '@/pages/endpoints/spanRow';
import { Spinner } from '@/components/Spinner';
import { epLabel, parseEpId, parsePodId, scopedClusters, scopeIds, type TrioTab } from './model';
import type { TrioNav } from './nav';
import { endpointRefOf, useClusterRef, useEndpointSplit, useOpenProblems, useServiceMeta, useServicePods, useTrioWindow, useEndpointRed, useServiceRed } from './data';
import { healthFromProblems } from './health';
import { placementOf, type PlaceRef } from './placement';
import { entityHref, nodeHref } from '@/lib/entityHref';
import type { PodRowT, RedRowT } from './columns';
import { podPanel, podRowsFromSplit, redPanel } from './rows';
import { Card, CappedList, Note, RedMetricPanels, StackList, TrioFrame, type PanelView, type StackLine } from './frame';
import { ChangesTab, LogsTab, ProblemsTab, TracesTab, logPanel, rolloutRegions, useAnnotations } from './tabs';
import { durText, pctText, rateText, PodTable, RedTable } from './tables';
import { useS } from './i18n';
import { entityLogsHref } from './headLinks';
import { QueryErrorInline } from '@/components/QueryError';
import { unreadParts } from '@/lib/unreadParts';

// Klasik EndpointDetail'in adres parametreleri (yeni görünümde de adreste; paylaşılan bağlantı aynı kapsamı açar).
const EP_SPEC = urlSpec({
  compare: zParam(z.pipe(z.literal('1'), z.transform((): boolean => true)), false as boolean, v => (v ? '1' : '')),
  lat: zParam(z.pipe(z.enum(LAT_QS), z.transform(v => v as LatQ)), 'avg' as LatQ),
  cluster: zParam(z.string().check(z.minLength(1), z.maxLength(253)), ''),
});

export default function EndpointPage({ nav }: { nav: TrioNav }) {
  const s = useS();
  const tr = useT();
  const lang = useLang();
  const w = useTrioWindow();
  const { state } = nav;
  const key = parseEpId(state.id)!;
  const service = key.service;
  const [nowMs] = useState(() => Date.now());
  const [alertOpen, setAlertOpen] = useState(false);
  // Klasik EndpointDetail adres sözleşmesi: ?compare=1, ?lat=p95|p99 (varsayılan avg), ?cluster=.
  const [{ compare, lat: latQ, cluster: scopeCluster }, setEp] = useUrlParams(EP_SPEC);
  const setCompare = (v: boolean) => setEp({ compare: v });
  const setLatQ = (v: LatQ) => setEp({ lat: v });
  const { user } = useAuth();
  const canEditRules = user?.role === 'admin' || user?.role === 'editor';
  const podScope = scopeIds(state, 'pod')[0];
  const podIdKey = podScope ? parsePodId(podScope) : null;
  const podRef = useClusterRef(podIdKey?.cluster ?? '');
  const podKey = podIdKey ? { ...podIdKey, cluster: podRef.span } : null;
  // Klasik bölümlerin kimliği (EndpointDetail refObj): şekil kipi yok (prototip tam route).
  const refObj: EndpointRef = useMemo(() => endpointRefOf({ service, path: key.path, method: key.method, family: key.family }), [service, key.path, key.method, key.family]);
  // Klasik EP-3: adres bir method taşıyorsa BÜTÜN bölümler o method'a daralır (şerit / karolar zaten öyle).
  const scopeMethod = endpointScopeMethod(refObj, key.entry) || undefined;

  const red0 = useEndpointRed(key, state.src, w);
  const red = podKey ? { ...red0, unapplied: [`${s('kindl.pod')} ${podKey.pod}`] } : red0;
  const svcRed = useServiceRed(service, '', w, state.tab === 'genel');
  const split = useEndpointSplit({ service, path: key.path, method: scopeMethod }, w);
  const svcPods = useServicePods(service, w);
  const problems = useOpenProblems([service]);
  // Okunamayan liste "sağlıklı" sayılmaz.
  const health = (problems.pending || problems.error) && !problems.items.length ? healthFromProblems(null, 'endpoint', state.id) : healthFromProblems(problems.items, 'endpoint', state.id);
  const meta = useServiceMeta(service);
  const ann = useAnnotations([service], w.from, w.to);
  // Klasik v0.9.1044: operatör olayları (tek /api/events okuması) grafik-içi bölge; rollout işaretleriyle birlikte.
  const eventsQ = useOperatorEvents({ from: w.from, to: w.to, service, limit: 100 });
  const regions = useMemo(() => [...rolloutRegions(ann.items, s('ev.rollout')), ...(operatorEventsToRegions(eventsQ.data) ?? [])], [ann.items, s, eventsQ.data]);
  // Klasik v0.10.1430: ham-spans yürüyen bölümler (downstream / callers / operasyon kartı) rung'lu pencere alır.
  const heavy = useMemo(() => snapHeavyWindow(w.range, { from: w.from, to: w.to }), [w.range, w.from, w.to]);
  const clustersQ = useQuery({
    queryKey: ['endpoint-service-clusters', service, Math.floor(w.from / 6e10), Math.floor(w.to / 6e10)],
    queryFn: () => api.serviceClusters(service, w.from, w.to), enabled: !!service, staleTime: 60_000,
  });
  const clusterOptions = [...new Set([...(scopeCluster ? [scopeCluster] : []), ...(clustersQ.data?.clusters ?? []).map(c => c.cluster).filter(Boolean)])];
  // Klasik detay okuması (histogram, durum, hatalı trace'ler, exception'lar) — useEndpointDetail aynen.
  const detailQ = useEndpointDetail({ service, path: key.path, from: w.from, to: w.to, ...(w.env ? { env: w.env } : {}), ...(scopeCluster ? { cluster: scopeCluster } : {}), ...(scopeMethod ? { method: scopeMethod } : {}) });
  const detail = detailQ.data;

  // Klasik metrik kipi (MetricREDStrip + MetricCharts): aynı üretici endpointHttpQueries.
  const metricMode = red.src?.value === 'metric';
  const fam = useRedFamily(service, w.env, scopeCluster, w.to, metricMode);
  const famSec = pickFamilySection(fam, key.family);
  const envScope = sectionEnvScope(famSec, fam, w.env, scopeCluster);
  const httpItems = useMemo(() => (metricMode
    ? endpointHttpQueries({ service, route: key.path, method: key.method || undefined, envSel: envScope.envSel, family: famSec.family }, w.windowSec, { latQ, compare })
    : []), [metricMode, service, key.path, key.method, envScope.envSel, famSec.family, w.windowSec, latQ, compare]);
  const httpRes = useHttpPromql(httpItems, { from: w.from, to: w.to }, metricMode && fam.ready && httpEnvScopeReady(envScope));
  // Klasik v0.10.2489: grafiğe tık → Metrics (aynı tanım: httpPanelLinks + useMetricsExpand).
  const epLinks = useMemo(() => httpPanelLinks(endpointScope({ service, route: key.path, method: key.method || undefined, envSel: envScope.envSel, family: famSec.family }), {}, { latQ }),
    [service, key.path, key.method, envScope.envSel, famSec.family, latQ]);
  const expand = useMetricsExpand({ service, rangeParam: nav.keep.range, range: w.range, src: 'vm' });
  const expandOf = (id: string) => expand(epLinks[id]);

  // Klasik span kipi (v0.10.2695): sekiz karo + önceki pencere farkı + avg / p95 / p99 seçicili grafikler.
  // Satır yalnız Metrik sekmesi açıkken okunur; kapsam (?cluster=, method) sekmenin diğer bölümleriyle aynı.
  const spanTab = state.tab === 'metrik' && red.src?.value === 'span';
  const spanQ = useEndpoints(spanRowParams({ refObj, entry: key.entry, from: w.from, to: w.to, env: w.env, cluster: scopeCluster, compare }), spanTab);
  const spanRow = spanRowOf(spanQ.data?.rows, refObj);
  const spanFail = spanFailKey(spanQ.isError, { entry: key.entry, env: w.env, cluster: scopeCluster });
  const spanMetrics = (
    <>
      <Card title={s('mt.redWin')}>
        <SpanREDStrip row={spanRow} pending={spanQ.isPending} fail={spanFail} compare={compare} onToggleCompare={() => setCompare(!compare)} />
      </Card>
      <SpanCharts row={spanRow} pending={spanQ.isPending} fail={spanFail} refObj={refObj} entry={key.entry} range={w.range} env={w.env} cluster={scopeCluster}
        latQ={latQ} onLatQ={setLatQ} regions={regions} onZoom={w.handleZoom} onZoomReset={w.handleZoomReset} />
    </>
  );

  const podRowsAll: PodRowT[] = useMemo(() => podRowsFromSplit(split.data?.values ?? [], svcPods.data?.pods ?? [], w.windowSec), [split.data, svcPods.data, w.windowSec]);
  const podRows = podKey ? podRowsAll.filter(r => r.name === podKey.pod) : podRowsAll;
  const svcRow: RedRowT = { id: service, name: service, rps: svcRed.win.rps, errPct: svcRed.win.errPct, avgMs: svcRed.win.avgMs, p95Ms: svcRed.win.p95Ms, trend: svcRed.p95[0]?.points.map(p => p.value) ?? svcRed.p50[0]?.points.map(p => p.value) ?? null };
  // v0.10.2529 — başlık meta satırı: cluster çiplerinin kaynağı (servisin pencerede görülen cluster'ları);
  // ?cluster= / pod çipi tek cluster'a daraltır. Önceden ilk pod'un cluster'ı tek başına yazılıyordu.
  const headClusters = scopedClusters(clusterOptions.length ? clusterOptions : (svcPods.data?.pods ?? []).map(p => p.cluster), [podKey?.cluster, scopeCluster]);
  const name = epLabel(state.id);

  const aiSubject = useMemo<AISubject | null>(() => {
    if (key.entry) return null;
    const method = endpointAiMethod(key.method.toUpperCase());
    return { kind: 'endpoint', id: service, route: key.path, ...(method ? { method } : {}), fromNs: w.from, toNs: w.to };
  }, [key.entry, key.method, key.path, service, w.from, w.to]);

  // Node ve workload: bu endpoint'i sunan pod'ların servis pod listesindeki kaydından.
  const place = useMemo(() => {
    const pods = svcPods.data?.pods ?? [], one = podScope ? parsePodId(podScope) : null;
    return one ? placementOf(pods, new Set([one.pod]), { clusters: [one.cluster, podRef.id, podRef.span].filter(c => !!c), namespace: one.namespace })
      : placementOf(pods, new Set(podRowsAll.map(r => r.name)));
  }, [svcPods.data, podScope, podRef.id, podRef.span, podRowsAll]);
  const placeValue = (refs: PlaceRef[], href: (r: PlaceRef) => string | null) => {
    if (!refs.length) {
      if (svcPods.isPending || (!podKey && split.isPending)) return '…';
      return s((svcPods.isError && !svcPods.data) || (!podKey && split.isError && !split.data) ? 'stack.podsUnread' : !podKey && !podRowsAll.length ? 'stack.noPods' : 'stack.notReported');
    }
    return <CappedList items={refs.map(r => r.name)} hrefAt={i => href(refs[i])} />;
  };
  const stack: StackLine[] = [
    { kind: 'node', label: s('stack.node'), value: placeValue(place.nodes, r => nodeHref(r.clusterId, r.name, w.range)) },
    { kind: 'workload', label: s('stack.workload'), value: placeValue(place.workloads, r => entityHref({ type: 'workload', id: r.id!, name: r.name, clusterId: r.clusterId! }, { range: w.range })) },
    { kind: 'pod', label: s('stack.pod'), value: podKey ? <Link to={nav.hopHref('pod', podScope!)} className="mono">{podKey.pod}</Link> : split.isError && !split.data ? s('stack.unknown') : <Link to={nav.href({ tab: 'genel', panel: '' })}>{s('stack.nPods', { n: podRowsAll.length })}</Link> },
    { kind: 'service', label: s('stack.service'), value: <Link to={nav.hopHref('service', service)}>{service}</Link> },
    { kind: 'endpoint', label: s('stack.endpoint'), value: <span className="mono">{name}</span>, here: true },
  ];
  // i18n-exempt: kod (koşullu ifade), kullanıcı metni değil
  const detailState = detailQ.isPending ? <Spinner /> : detailQ.isError ? <QueryErrorInline text={s('fail.body')} onRetry={() => { void detailQ.refetch(); }} /> : null;
  const unread = unreadParts([[s('fail.owner'), meta], [s('fail.problems'), { isError: problems.error, refetch: problems.refetch }],
    [s('fail.changes'), { isError: ann.error, refetch: ann.refetch }], [s('fail.clusters'), clustersQ], [s('fail.events'), eventsQ]], lang);

  const tabBody = (tab: TrioTab) => {
    switch (tab) {
      case 'genel': return (
        <>
          <Card title={s('card.svc')}>
            <RedTable kind="service" rows={[svcRow]} storageKey="trio-svc-row" withRatio={false}
              ctx={{
                hrefOf: r => nav.hopHref('service', r.id), isOpen: r => state.panel === `svc:${r.id}`,
                onOpen: r => nav.go(nav.href({ panel: `svc:${r.id}` }), true), ariaLabel: s('card.svc'),
                state: { kind: 'empty', message: s('e.nodata') },
              }} />
          </Card>
          <Card title={s('card.epPods')} count={split.isPending || split.isError ? null : podRows.length}>
            <PodTable rows={podRows} storageKey="trio-pods" nowMs={nowMs}
              ctx={{
                hrefOf: r => nav.hopHref('pod', r.id), isOpen: r => state.panel === `pod:${r.id}`,
                onOpen: r => nav.go(nav.href({ panel: `pod:${r.id}` }), true), ariaLabel: s('card.epPods'), range: nav.keep.range,
                state: split.isPending ? { kind: 'loading' } : split.isError ? { kind: 'error', error: split.error, onRetry: () => { void split.refetch(); } } : { kind: 'empty', message: s('e.nodata') },
              }} />
          </Card>
          {detailState ?? (detail && (
            <div className="trio-grid2">
              <HistogramSection detail={detail} />
              <StatusSection detail={detail} />
            </div>
          ))}
        </>
      );
      case 'zaman': return (
        <>
          <div className="trio-grid2">
            <WhereTheTimeGoesSection refObj={refObj} from={heavy.from} to={heavy.to} env={w.env} cluster={scopeCluster} method={scopeMethod} />
            <SplitSection refObj={refObj} from={w.from} to={w.to} env={w.env} cluster={scopeCluster} method={scopeMethod} />
          </div>
          <OperationCardSection refObj={refObj} entry={key.entry} from={heavy.from} to={heavy.to} env={w.env} cluster={scopeCluster} method={scopeMethod} />
        </>
      );
      case 'problem': return (
        <>
          {/* v0.10.2529 — servis sayfasıyla aynı sıra: exception'lar en üstte. */}
          {detailState ?? (detail && <ExceptionsSection detail={detail} />)}
          <ProblemsTab health={health} kind="endpoint" />
        </>
      );
      case 'trace': return (
        <>
          <TracesTab nav={nav} podPage={false} from={w.from} to={w.to}
            scope={{ service, route: key.entry ? undefined : key.path, method: scopeMethod, operation: key.entry ? key.path : undefined, pod: podKey?.pod, cluster: podKey?.cluster || scopeCluster || undefined }} />
          {detailState ?? (detail && <FailingTracesSection detail={detail} />)}
        </>
      );
      case 'log': return <LogsTab nav={nav} from={w.from} to={w.to}
        scope={podKey ? { entity: `pod:${podRef.id || podKey.cluster}/${podKey.namespace}/${podKey.pod}`, pod: podKey.pod, note: s('lg.svcNote') } : { service, note: s('lg.svcNote') }} />;
      case 'metrik': return red.src?.value === 'span' ? spanMetrics : metricMode ? (
        <>
          <Card title={s('mt.redWin')}>
            <MetricREDStrip res={httpRes} windowSec={w.windowSec} compare={compare} family={famSec.family} onToggleCompare={() => setCompare(!compare)} />
            {/* Klasik v0.10.1377: env / cluster süzgecinin metrikteki hâli (uygulandı / uygulanamadı). */}
            <HttpEnvScopeBand view={envScope} />
          </Card>
          <MetricCharts res={httpRes} windowSec={w.windowSec} latQ={latQ} onLatQ={v => setLatQ(v as LatQ)} family={famSec.family}
            regions={regions} onZoom={w.handleZoom} onZoomReset={w.handleZoomReset} expandOf={expandOf} />
        </>
      ) : <RedMetricPanels nav={nav} red={red} regions={regions} syncKey={`trio:endpoint:${state.id}`} xRange={w.xRange} emptyText={s('e.nometric')} onZoom={w.handleZoom} onZoomReset={w.handleZoomReset} />;
      case 'iliski': return (
        <>
          <Card title={s('card.stack')}><StackList lines={stack} /></Card>
          <CallersSection refObj={refObj} from={heavy.from} to={heavy.to} env={w.env} cluster={scopeCluster} method={scopeMethod} />
        </>
      );
      case 'degisiklik': return <ChangesTab {...ann} />;
      default: return null;
    }
  };

  const panel = (p: string): PanelView | null => {
    const i = p.indexOf(':');
    const k = p.slice(0, i), v = p.slice(i + 1);
    if (k === 'log') return logPanel(nav, v, s('col.msg'), podKey?.pod);
    if (k === 'pod') { const r = podRowsAll.find(x => x.id === v); return r ? podPanel(nav, r, w.windowSec, s('kind.pod')) : null; }
    if (k === 'svc') return redPanel(nav, 'service', svcRow, w.windowSec, s('kind.service'));
    return null;
  };

  return (
    <>
      <TrioFrame nav={nav} range={w.range} xRange={w.xRange} setRange={w.setRange} env={w.env} red={red} regions={regions}
        redEmpty={s('e.nometric')}
        head={{
          name, health, owner: meta.data?.ownerTeam, clusters: headClusters,
          kpis: [
            { label: s('m.req'), value: rateText(red.win.rps, lang) },
            { label: s('m.err'), value: pctText(red.win.errPct, lang), tone: errorTone(red.win.errPct) },
            red.win.p95Ms == null && red.win.avgMs != null ? { label: s('m.avg'), value: durText(red.win.avgMs, lang) } : { label: s('m.p95'), value: durText(red.win.p95Ms, lang) },
          ],
          stack, fixedChip: { kind: 'service', id: service },
          // Klasik v0.10.1200: cluster kapsamı (?cluster=) — servisin pencerede görülen cluster'ları.
          scope: (clusterOptions.length > 1 || scopeCluster) && (
              <SegmentedControl<string> aria-label={s('h.cluster')} size="sm" value={scopeCluster}
                options={[{ value: '', label: tr('ep.allClusters') }, ...clusterOptions.map(c => ({ value: c, label: c }))]}
                onChange={v => setEp({ cluster: v })} />
          ),
          actions: (
            <>
              {aiSubject && (
                <AIExplainButton subject={aiSubject} emphasis="strong" label={<><IconSparkles /> {tr('ai.askCosre')}</>} title={tr('ai.askCosreEndpointHint')} />
              )}
              {canEditRules && !key.entry && (
                <Button type="button" variant="outline" size="sm" onClick={() => setAlertOpen(true)}>{tr('ep.alertBtn')}</Button>
              )}
            </>
          ),
          // v0.10.2529 — Logs / Traces sayfası düğmeleri. Loglarda route alanı yok: Logs servis (+ ortam /
          // cluster, pod çipi varsa pod) kapsamlı; Traces endpoint kimliğiyle süzülü (önceki "Traces page").
          tracesHref: tracesLink({ ...refObj, entry: key.entry }, w.range, w.env, scopeCluster, scopeMethod),
          logsHref: entityLogsHref({ window: w.range, service, cluster: podKey?.cluster || scopeCluster, env: w.env, pod: podKey?.pod }),
          extraLinks: [
            { label: s('ln.service'), href: serviceHref(service, { range: w.range, env: w.env }) },
          ],
        }}
        onZoom={w.handleZoom} onZoomReset={w.handleZoomReset}
      aboveTabs={unread && <QueryErrorInline {...unread} />}
      tabBody={tabBody} panel={panel} problemCount={health.state === 'open' ? health.problems.length : 0} />
      {alertOpen && <RouteAlertModal open onClose={() => setAlertOpen(false)} env={w.env || undefined} target={{ service, route: key.path }} />}
    </>
  );
}
