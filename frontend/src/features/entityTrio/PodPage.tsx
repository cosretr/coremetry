// entityTrio/PodPage — pod sayfası (mockup pod sekmeleri). Kimlik: span cluster
// değeri / namespace / pod. Veri: /api/entity-trio/pod (servisler + 5 dk seri),
// pod'un servisleri için /api/services/{name}/pods (durum, p95, kardeşler),
// küme metrikleri (Thanos) TEK pod için; yoksa / okunamazsa uygulamanın kendi
// CPU ve belleği (pages/pod/usePodStory, PodUsage — klasik /pod ile ortak).
// Düzen: docs/frontend/mockups/hostlar-sayfasi.html (operatör onayı 2026-12-25).
import type { TimeRange } from '@/lib/types';
import { lazy, Suspense, useMemo, useState } from 'react';
import { Link, useSearchParams } from 'react-router';
import { useQueries, useQuery } from '@tanstack/react-query';
import { urlSpec, zParam, zInt, useUrlParams } from '@/lib/urlSchema';
import { serviceHref } from '@/lib/serviceHref';
import { entityLogsHref, podTracesHref } from './headLinks';
import { api } from '@/lib/api';
import { t, tf, useLang, uiT } from '@/lib/i18n';
import { Spinner } from '@/components/Spinner';
import { HelpTip } from '@/components/coremetry/HelpTip';
import { Button } from '@/components/shadcn/button';
import { decimal, count } from '@/lib/format/number';
import { absTime, relTime } from '@/lib/format/time';
import { Time } from '@/lib/format/TimeLabel';
import { clampThanosWindow } from '@/lib/thanosWindow';
import { jmxEmptyKey, resolvePodCluster } from '@/pages/service/podResolve';
import { workloadOf } from '@/pages/service/podsMerge';
import type { ColumnDef } from '@/components/coremetry/DataTable';
import type { ServicePodRow } from '@/lib/types';
import { epLabel, parseEpId, parsePodId, scopeIds, type TrioTab } from './model';
import type { TrioNav } from './nav';
import { servicePodId, useClusterRef, useEndpointRows, useOpenProblems, usePodRed, usePodSeen, useServiceMeta, useTrioWindow, type PodSeenResp } from './data';
import { healthFromProblems, type Health } from './health';
import { siblingRatio, type PodRowT, type RedRowT } from './columns';
import { podRowsFromService, podPanel, redPanel, redRowFromEndpoint } from './rows';
import { Card, Facts, Note, StackList, TrioFrame, VerifyEmpty, type PanelView, type StackLine } from './frame';
import { ChangesTab, LogsTab, ProblemsTab, TracesTab, logPanel, rolloutRegions, useAnnotations } from './tabs';
import { bytesText, durText, PodTable, RedTable, RowLink } from './tables';
import { useS } from './i18n';
import { PodEventsTable } from '@/pages/pod/PodEventsSection';
import { PodPath, PodHeadLine, PodLeadCard, PodLine, PodTiles } from '@/pages/pod/PodHeader';
import { AppCellText, PodNetworkPanel, PodUsage } from '@/pages/pod/PodUsage';
import { useNamespacePods, usePodStory, type PodStory } from '@/pages/pod/usePodStory';
import { appCpuCell, appMemCell, jvmLine, problemLineText, type ProblemLineState } from '@/pages/pod/podStory';

import { useEntityEnabled, useEntity, useEntityContainers, useEntityPaths } from '@/lib/queries';
import { clusterHref, entityHref, entityLiveness, namespaceHref, nodeHref } from '@/lib/entityHref';
import { PodIdentityLine } from '@/pages/pod/PodIdentityLine';
import { PodCosreButton, type PodMeta } from '@/pages/pod/PodMetaRow';
import { podVersion } from '@/pages/pod/podMeta';
import { podLimitHint, podReadyText, podReadyTimeText } from '@/pages/clusters/podUsage';
import { joinSiblings } from '@/pages/pod/podPage';
import { PodContainersTable, PodSiblingsTable, PodLabelsTable, PodLifetimesTable } from '@/pages/pod/PodContextTables';
import { PodJmxInline } from '@/pages/service/PodJmxInline';
import { PromQLList } from '@/pages/clusters/PromQLList';
import { PodThrottlePanel } from '@/pages/clusters/PodThrottlePanel';
import { cpuRateWindow, podPromQL } from '@/pages/clusters/podCharts';
import { usePodDetail, usePodThrottle, type PodChartArgs } from '@/pages/clusters/usePodCharts';
import { CollapsedSection } from '@/components/coremetry/CollapsedSection';
import { InfraRoutesToggle } from '@/components/coremetry/InfraRoutesToggle';
import { PodRouteCards } from './PodRouteCards';
import type { RedRoutes } from './frame';
import type { ClusterPodRow } from '@/lib/types';
import { QueryErrorInline } from '@/components/QueryError';
import { isUnread, unreadParts } from '@/lib/unreadParts';

const PodRuntimeSection = lazy(() => import('@/pages/pod/PodRuntimeSection'));
// Klasik Pod.tsx POD_URL_SPEC ile aynı codec.
const POD_URL_SPEC = urlSpec({ at: zParam(zInt({ min: 0 }), 0) });

export default function PodPage({ nav }: { nav: TrioNav }) {
  const s = useS();
  const lang = useLang();
  const w = useTrioWindow();
  const { state } = nav;
  // Adresteki cluster klasik /pod?cluster= değeri (varlık cluster kimliği / adı); span tarafı
  // okumalar (entity_seen_5m, trace süzgeci, metrik etiketi) span cluster değerini ister.
  const idKey = parsePodId(state.id)!;
  const cref = useClusterRef(idKey.cluster);
  const key = useMemo(() => ({ cluster: cref.span, namespace: idKey.namespace, pod: idKey.pod }), [cref.span, idKey.namespace, idKey.pod]);
  const [nowMs] = useState(() => Date.now());
  const [wlOpen, setWlOpen] = useState(false);
  // Genel'in kapalı bölümleri; gövde ve okuması yalnız açılınca.
  const [folds, setFolds] = useState<ReadonlySet<Fold>>(new Set());
  const fold = (id: Fold) => ({
    id: `trio-pod-${id}`, open: folds.has(id),
    onOpenChange: (v: boolean) => setFolds(prev => { const n = new Set(prev); if (v) n.add(id); else n.delete(id); return n; }),
  });
  // Klasik /pod adres parametreleri: ?at= (ms; o an geçerli varlık kaydı), ?service= (gelinen servis),
  // ?deploy= (JMX iş yükü ipucu), ?from= (geri bağlantının sekmesi).
  const [{ at: atParam }] = useUrlParams(POD_URL_SPEC);
  const [rawSp] = useSearchParams();
  const svcParam = rawSp.get('service') ?? '';
  const deployParam = rawSp.get('deploy') ?? '';
  const backTab = rawSp.get('from') === 'pods' || rawSp.get('from') === 'metrics' ? 'pods' : 'infra';

  const seenQ = usePodSeen(key, '', w, !cref.loading);
  const svcScope = scopeIds(state, 'service');
  const epScope = scopeIds(state, 'endpoint')[0];
  const allServices = useMemo(() => [...new Set((seenQ.data?.services ?? []).map(x => x.service))], [seenQ.data]);
  const services = svcScope.length ? allServices.filter(x => svcScope.includes(x)) : allServices;
  const podsQs = useQueries({
    queries: allServices.map(sv => ({
      queryKey: ['trio-svc-pods', sv, Math.floor(w.from / 30e9), Math.floor(w.to / 30e9)],
      queryFn: ({ signal }: { signal?: AbortSignal }) => api.servicePods(sv, '', w.from, w.to, signal),
      staleTime: 30_000, retry: 1,
    })),
  });
  const podsBySvc = new Map<string, ServicePodRow[]>(allServices.map((sv, i) => [sv, podsQs[i]?.data?.pods ?? []]));
  const isMe = (r: ServicePodRow) => r.pod === key.pod && r.namespace === key.namespace && r.cluster === key.cluster;
  const myRow = (sv: string) => podsBySvc.get(sv)?.find(isMe);
  const statusRow = allServices.map(myRow).find(r => r?.statusKnown) ?? allServices.map(myRow).find(Boolean);
  // Satır kimliği (kardeş kıyası, "bu pod" rozeti): satırların kendi kimlik kuralıyla.
  const selfId = statusRow ? servicePodId(statusRow) : state.id;

  // Varlık modeli: span k8s alanları → entity yolu TEK yerden (POST /api/entity/paths, sunucu
  // resolveSpanCluster) → pod:<cid>/<ns>/<pod>. Ad eşlemesi / istemcide cluster eşleştirmesi yok.
  const { enabled: entityOn, loading: entityLoading, failed: clustersFailed, refetch: refetchClusters } = useEntityEnabled();
  const [pathAt] = useState(() => Date.now());
  const hints = useMemo(() => [{ cluster: key.cluster, namespace: key.namespace, pod: key.pod }], [key.cluster, key.namespace, key.pod]);
  const pathsQ = useEntityPaths(hints, pathAt, true, entityOn);
  const entPath = pathsQ.data?.paths?.[0];
  const cid = cref.id || (entPath?.reason === 'ok' ? entPath.clusterId ?? '' : '');
  const entityId = entityOn && cid && key.namespace ? `pod:${cid}/${key.namespace}/${key.pod}` : '';
  // Olay okuması yalnız KAYIT kimliğiyle sorulur: span değeri gönderilirse sunucu "kurulu değil" derdi.
  const evCid = cid || statusRow?.clusterId || '';
  const entQ = useEntity(entityId, atParam || undefined, !!entityId);
  const detail = entQ.data;
  const liveState = detail ? entityLiveness(detail.entity) : null;
  const ctrQ = useEntityContainers(entityId, !!entityId && !!detail && liveState !== 'gone');
  // Thanos pod satırı: kayıtlı cluster → yoksa tüm kaynaklar. TEK pod, tam adıyla
  // sorulur; listenin ilk 500'ü okunmaz (kuyruktaki pod "yok" görünürdü).
  const sourcesQ = useQuery({ queryKey: ['cluster-sources'], queryFn: () => api.clusterSources(), staleTime: 300_000, enabled: !cid && !statusRow?.clusterId });
  const search = statusRow?.clusterId ? [statusRow.clusterId] : cid ? [cid] : (sourcesQ.data?.clusters ?? []);
  const cpQs = useQueries({ queries: search.map(c => ({ queryKey: ['cluster-pod', c, key.pod], queryFn: () => api.clusterPods(c, undefined, undefined, key.pod), staleTime: 60_000, retry: 1 })) });
  const resolved = resolvePodCluster(search, cpQs.map(q => q.data?.pods), key.pod, key.namespace, statusRow?.clusterId ?? cid);
  const row: ClusterPodRow | undefined = resolved.row;
  const thanosPending = cpQs.some(q => q.isPending) || (!cid && !statusRow?.clusterId && sourcesQ.isPending);
  // Kaynak / pod listesi okunamadıysa "pod listede yok" denmez.
  const thanosFailed = !resolved.cluster && (sourcesQ.isError || cpQs.some(q => q.isError));
  const resolvedNs = resolved.namespace || key.namespace;
  const nsPodsQ = useNamespacePods(resolved.cluster, resolvedNs, wlOpen || folds.has('others'));
  const { cFrom, cTo } = useMemo(() => clampThanosWindow(w.from, w.to), [w.from, w.to]);
  const siblingRows = useMemo(() => joinSiblings(detail?.siblings ?? [], nsPodsQ.data?.pods), [detail, nsPodsQ.data]);
  const workload = detail?.parents?.find(x => x.type === 'workload');

  const problems = useOpenProblems(allServices);
  // Okunamayan ya da sorulamayan Problem listesi "yok" sayılmaz.
  const health = ((): Health => {
    const h = healthFromProblems(problems.items, 'pod', state.id, allServices);
    const known = !seenQ.isPending && allServices.length > 0 && !problems.pending && !problems.error;
    return h.state === 'none' && !known ? healthFromProblems(null, 'pod', state.id) : h;
  })();
  const problemState: ProblemLineState = health.state === 'open' || health.state === 'inherited' || health.state === 'none' ? health.state
    : seenQ.isPending || problems.pending ? 'pending' : seenQ.isError || problems.error ? 'failed' : 'noService';
  const meta = useServiceMeta(allServices[0] ?? '');
  const ann = useAnnotations(allServices, w.from, w.to);
  // Şerit kaynağı servis/endpoint ile aynı kural (pickRedSrc): pod etiketli VM serisi, yoksa span özeti.
  const epKey = epScope ? parseEpId(epScope) : null;
  const red = usePodRed({
    key, services, servicesPending: seenQ.isPending, ep: epKey, forced: state.src, seen: seenQ,
    unapplied: epScope ? [`${s('kindl.endpoint')} ${epLabel(epScope)}`] : undefined,
  }, w);
  // v0.10.2530 (operatör: pod grafiklerinde host_name, "Response, request grafikler") — pod VM'den
  // çözülünce (metrik kaynağı + pod etiketi) şeritte servis Overview'unun by-route kartları; endpoint
  // çipiyle ya da span yedeğinde şerit v0.10.2529 ile aynı.
  const routeSvc = services.length === 1 ? services[0] : '';
  const redRoutes: RedRoutes | undefined = red.source === 'vm' && red.src?.value === 'metric' && !epScope && routeSvc
    ? {
      cards: ctx => <PodRouteCards service={routeSvc} pod={key.pod} w={w} rangeParam={nav.keep.range} ctx={ctx} />,
      bar: <InfraRoutesToggle />,
    }
    : undefined;
  const noSpans = !seenQ.isPending && !seenQ.isError && (seenQ.data?.services ?? []).length === 0;
  const lastSpan = (seenQ.data?.services ?? []).reduce((a, x) => Math.max(a, Date.parse(x.lastSeen) || 0), 0);
  const firstSpan = (seenQ.data?.services ?? []).reduce((a, x) => Math.min(a, Date.parse(x.firstSeen) || Infinity), Infinity);
  const node = row?.node || (detail?.node ? detail.node.slice(detail.node.lastIndexOf('/') + 1) : '') || ((seenQ.data?.services ?? []).find(x => x.node)?.node ?? '');
  const phase = row?.phase || (statusRow?.statusKnown ? statusRow.phase : '') || '';
  const restartsN = row?.restarts ?? (statusRow?.statusKnown ? statusRow.restarts : undefined);
  const podMeta: PodMeta = {
    service: svcParam || allServices[0] || row?.service || undefined,
    serviceCount: allServices.length || undefined,
    workload: workload ? { label: `${workload.labels?.kind ?? 'workload'}/${workload.name}`, href: entityHref(workload, { range: w.range, at: atParam || undefined, clusterName: detail?.cluster?.name ?? resolved.cluster }) } : deployParam ? { label: deployParam } : undefined,
    node: node || undefined, validFrom: detail?.entity.validFrom, version: podVersion(detail?.entity.labels) || undefined,
    readySeconds: row?.readySeconds, // v0.10.2625 — hazır olma süresi yeni görünümün meta satırında da
  };
  // Cümle, karolar, grafik kaynağı: klasik /pod ile aynı kural (usePodStory).
  const chart: PodChartArgs = { cluster: resolved.cluster, namespace: resolvedNs, pod: key.pod, fromNs: cFrom, toNs: cTo };
  const wlKind = workload?.labels?.kind;
  const story = usePodStory({
    chart, row, rowPending: !row && thanosPending, rowFailed: !row && (sourcesQ.isError || cpQs.some(q => q.isError)),
    containers: ctrQ.data?.containers, workloadKind: wlKind, ownProblems: health.state === 'open' ? health.problems.length : 0,
    gone: liveState === 'gone', goneAtNs: detail ? Date.parse(detail.entity.lastSeen) * 1e6 : undefined, validFrom: podMeta.validFrom,
    lastSpanNs: lastSpan ? lastSpan * 1e6 : undefined, nodeKnown: !!node, toNs: w.to, nowMs,
    request: {
      rps: red.win.rps, errPct: red.win.errPct, p95Ms: red.win.p95Ms == null ? null : durText(red.win.p95Ms, lang), avgMs: red.win.avgMs == null ? null : durText(red.win.avgMs, lang),
      pending: red.state === 'pending', none: red.state === 'nometric', failed: red.state === 'error',
    },
  });
  const restarts = story.restarts;
  const regions = useMemo(() => [
    ...rolloutRegions(ann.items, s('ev.rollout')),
    ...(restarts ?? []).map(t => ({ fromSec: t, toSec: t + 1, color: 'var(--err)', label: s('ev.restart') })),
  ], [ann.items, restarts, s]);
  const status = phase ? phase
    : lastSpan ? (nowMs - lastSpan < 10 * 60_000 ? s('st.seen') : s('st.quiet', { t: relTime(lastSpan * 1e6, lang, nowMs) })) : null;

  // Servisler tablosu (tek pod bağlamı → kardeş oranı sütunu)
  // Span'i olmayan ama ölçüm gönderen servis de satır alır (istek sütunları "—").
  const appServices = story.services.map(x => x.service).filter(x => !svcScope.length || svcScope.includes(x));
  const svcRows: RedRowT[] = [...new Set([...services, ...appServices])].map(sv => {
    const r = myRow(sv);
    const agg = (seenQ.data?.services ?? []).find(x => x.service === sv);
    const spans = r?.spans ?? agg?.spans ?? 0;
    const errs = r?.errors ?? agg?.errors ?? 0;
    const sibs = podRowsFromService(podsBySvc.get(sv) ?? [], w.windowSec);
    return {
      id: sv, name: sv, rps: spans || services.includes(sv) ? spans / w.windowSec : null, errPct: spans ? (100 * errs) / spans : null,
      avgMs: r?.avgMs ?? agg?.avgMs ?? null, p95Ms: r?.p95Ms || null, trend: null,
      ratio: siblingRatio(sibs, selfId, x => x.all?.avgMs ?? null), // bu satırın ortalaması bütün span'ler; kıyas da öyle
    };
  });
  // Kardeşler: pod'un servis(ler)inin pod listesi, aynı cluster + namespace
  const siblings: PodRowT[] = useMemo(() => {
    const rows = podsQs.flatMap(q => q.data?.pods ?? []).filter(r => r.cluster === key.cluster && r.namespace === key.namespace);
    const uniq = [...new Map(rows.map(r => [servicePodId(r), r])).values()];
    return podRowsFromService(uniq, w.windowSec, selfId);
  }, [podsQs, key.cluster, key.namespace, w.windowSec, selfId]);
  const memRatio = siblingRatio(siblings, selfId, x => x.memBytes);

  const clusterName = detail?.cluster?.name || resolved.cluster || cid || key.cluster;
  const nodeTo = nodeHref(detail?.entity.clusterId, node, w.range);
  // Ad yoksa nedeni: okunuyor, okunamadı ya da kaynakta yok.
  const recordWait = (entityOn && pathsQ.isPending) || (!!entityId && entQ.isPending);
  const recordFailed = clustersFailed || (entityOn && isUnread(pathsQ)) || isUnread(entQ);
  const whyNone = (pending: boolean, failed: boolean) => (pending ? '…' : s(failed ? 'e.error' : 'stack.notReported'));
  const stack: StackLine[] = [
    { kind: 'node', label: s('stack.node'), value: !node ? whyNone(recordWait || seenQ.isPending || (!row && thanosPending), recordFailed || seenQ.isError || (!row && (sourcesQ.isError || cpQs.some(q => q.isError))))
      : nodeTo ? <Link to={nodeTo} className="mono">{node}</Link> : <span className="mono">{node}</span> },
    { kind: 'workload', label: s('stack.workload'), value: !podMeta.workload ? whyNone(recordWait, recordFailed)
      : podMeta.workload.href ? <Link to={podMeta.workload.href} className="mono">{podMeta.workload.label}</Link> : <span className="mono">{podMeta.workload.label}</span> },
    { kind: 'pod', label: s('stack.pod'), value: <span className="mono">{key.pod}</span>, here: true },
    { kind: 'service', label: s('stack.service'), value: services.length === 1 ? <Link to={nav.hopHref('service', services[0])}>{services[0]}</Link> : s('stack.nSvcs', { n: services.length }) },
    { kind: 'endpoint', label: s('stack.endpoint'), value: epScope ? <Link to={nav.hopHref('endpoint', epScope)} className="mono">{epLabel(epScope)}</Link> : s('stack.noEp') },
  ];

  const timedEvents = useMemo(() => {
    const ev: { ns: number; what: string; detail: string }[] = [];
    if (Number.isFinite(firstSpan)) ev.push({ ns: firstSpan * 1e6, what: s('ev.first'), detail: allServices.join(', ') });
    if (lastSpan) ev.push({ ns: lastSpan * 1e6, what: s('ev.last'), detail: allServices.join(', ') });
    for (const a of ann.items) if (a.kind === 'deploy' || a.kind === 'rollout') ev.push({ ns: a.ts, what: s('ev.rollout'), detail: a.title });
    for (const t of restarts ?? []) ev.push({ ns: t * 1e9, what: s('ev.restart'), detail: row?.lastTermReason || '' });
    if (detail?.entity.validFrom) ev.push({ ns: Date.parse(detail.entity.validFrom) * 1e6, what: s('ev.created'), detail: workload ? `${workload.labels?.kind ?? 'workload'}/${workload.name}` : '' });
    return ev.filter(e => Number.isFinite(e.ns)).sort((a, b) => b.ns - a.ns);
  }, [firstSpan, lastSpan, ann.items, allServices, s, restarts, row, detail, workload]);
  const noTime = story.untimedRestarts;
  const derivedEvents: DerivedEvent[] = noTime ? [{
    ns: null, when: s(noTime.why === 'failed' ? 'ev.timeUnread' : noTime.why === 'notSeen' ? 'ev.notSeen' : 'ev.timeUnknown'), onRetry: noTime.why === 'failed' ? () => { void story.refetchDetail(); } : undefined,
    what: s('ev.restarted', { n: count(noTime.n, lang) }), detail: noTime.reason,
  }, ...timedEvents] : timedEvents;

  const wlText = workload ? `${(wlKind ?? 'workload').toLowerCase()} ${workload.name}` : '';
  const others = (detail?.siblings ?? []).length;
  // Küme verisi yokken tek servisin ölçümü zaten yukarıda; aynı sayı iki kez yazılmaz.
  const appCols = story.source === 'cluster' || svcRows.length > 1;
  const svcExtra = {
    columns: [
      ...(appCols ? [
        { id: 'appCpu', label: t('podpage.app.colCpu', lang), width: 180, numeric: true, sortValue: r => appCpuCell(appOf(story, r.id), story.appState, lang).sort },
        { id: 'appMem', label: t('podpage.app.colMem', lang), width: 260, numeric: true, sortValue: r => appMemCell(appOf(story, r.id), story.appState, lang).sort },
      ] satisfies ColumnDef<RedRowT>[] : []),
      { id: 'traces', label: t('podpage.svc.traces', lang), width: 100, keepWidth: true },
    ] as ColumnDef<RedRowT>[],
    cell: (r: RedRowT, id: string) => {
      if (id === 'appCpu') return <AppCellText c={appCpuCell(appOf(story, r.id), story.appState, lang)} />;
      if (id === 'appMem') return <AppCellText c={appMemCell(appOf(story, r.id), story.appState, lang)} />;
      return <RowLink to={podTracesHref({ window: w.range, service: r.id, cluster: key.cluster, env: w.env, pod: key.pod })}>{t('podpage.svc.open', lang)}</RowLink>;
    },
  };
  const jvmSums = story.services.map(x => jvmLine(x, story.memNow, lang)).filter(Boolean);
  const runtimes = new Set(story.services.map(x => x.runtime));
  const jvmTitle = runtimes.has('jvm') ? t('podpage.jvm.title', lang) : runtimes.has('dotnet') ? '.NET' : s('mt.jvm');
  const netSum = row && (row.netInBps || row.netOutBps)
    ? tf('podpage.net.sum', lang, { in: `${bytesText(row.netInBps ?? 0, lang)}/s`, out: `${bytesText(row.netOutBps ?? 0, lang)}/s` }) : t('podpage.net.sumNone', lang);

  // Bölümünü sessizce gizleyen okumalar tek cümlede.
  const recordUnread = isUnread(entQ) || (entityOn && isUnread(pathsQ)) || clustersFailed;
  const eventsUnread = ann.error || seenQ.isError;
  const unread = unreadParts([[s('fail.record'), entQ], [s('fail.record'), { ...pathsQ, isError: entityOn && pathsQ.isError }],
    [s('fail.record'), { isError: clustersFailed, refetch: refetchClusters }], [s('fail.owner'), meta],
    [s('fail.changes'), { isError: ann.error, refetch: ann.refetch }],
    [t('unread.restarts', lang), { isError: story.restartsFailed, refetch: story.refetchDetail }]], lang);

  const genel = () => (
    <>
      <Card title={t(story.usage === 'app' ? 'podpage.app.title' : 'podpage.use.title', lang)} right={story.usage === 'app' ? undefined : t('podpage.use.sub', lang)}>
        <PodUsage story={story} chart={chart} row={row} fromNs={w.from} toNs={w.to} layout="pod" workloadKind={wlKind} onZoom={w.handleZoom} onZoomReset={w.handleZoomReset} />
      </Card>
      <Card title={tf('podpage.svc.title', lang, { n: svcRows.length || 1 })} count={svcRows.length > 1 ? svcRows.length : undefined} right={t('podpage.svc.sub', lang)}>
        <RedTable kind="service" rows={svcRows} storageKey="trio-pod-services" withRatio omit={['trend']} extra={svcExtra}
          ctx={{
            hrefOf: r => nav.hopHref('service', r.id), isOpen: r => state.panel === `svc:${r.id}`,
            onOpen: r => nav.go(nav.href({ panel: `svc:${r.id}` }), true), ariaLabel: s('card.services'),
            state: seenQ.isPending ? { kind: 'loading' } : seenQ.isError ? { kind: 'error' } : { kind: 'empty', message: s('e.podNoSpan') },
          }}
          detail={{
            isOpen: r => state.open === r.id,
            toggle: r => (
              <Button type="button" className="trio-exp" size="icon-xs" variant="ghost"
                aria-label={s(state.open === r.id ? 'exp.hide' : 'exp.show', { name: r.name })} aria-expanded={state.open === r.id}
                onClick={e => { e.stopPropagation(); nav.go(nav.href({ open: state.open === r.id ? '' : r.id, panel: '' }), true); }}>{state.open === r.id ? '▾' : '▸'}</Button>
            ),
            render: r => <ServiceEndpoints nav={nav} service={r.id} />,
          }} />
      </Card>
      <Card title={s('card.containers')}>
        {(detail && liveState !== 'gone') || story.containers.length > 0
          // i18n-exempt: kod (koşullu ifade), kullanıcı metni değil
          ? <PodContainersTable ctr={ctrQ.data} pending={!!detail && liveState !== 'gone' && ctrQ.isPending} containerRecs={detail?.containers} error={ctrQ.isError ? ctrQ.error : undefined} usage={story.containers} />
          // i18n-exempt: kod (koşullu ifade), kullanıcı metni değil
          : recordUnread ? <QueryErrorInline text={s('fail.body')} onRetry={unread?.onRetry} />
          : <VerifyEmpty body={s(entityId ? 'ctr.gone' : 'ctr.noEntity')} />}
      </Card>
      <Card title={s('card.recentEvents')} right={<Link to={nav.href({ tab: 'olay', panel: '' })}>{s('card.allEvents', { n: derivedEvents.length })}</Link>}>
        <EventsTable rows={derivedEvents.slice(0, noTime ? 4 : 3)} failed={eventsUnread} />
      </Card>
      <section className="trio-card">
        <CollapsedSection {...fold('net')} title={t('podpage.net.title', lang)} summary={netSum}>
          <PodNetworkPanel chart={chart} onZoom={w.handleZoom} onZoomReset={w.handleZoomReset} />
        </CollapsedSection>
        <CollapsedSection {...fold('jvm')} title={jvmTitle} summary={[t('podpage.jvm.fold', lang), jvmSums[0]].filter(Boolean).join(' · ')}>
          {jvmSums.map(x => <PodLine key={x}>{x}</PodLine>)}
          <Suspense fallback={<Spinner />}>
            <PodRuntimeSection service={svcParam || services[0] || ''} pod={key.pod} from={w.from} to={w.to}
              range={w.range} rangeParam={nav.keep.range} onZoom={w.handleZoom} onZoomReset={w.handleZoomReset} />
          </Suspense>
        </CollapsedSection>
        {workload && others > 0 && (
          <CollapsedSection {...fold('others')} title={tf('podpage.sibs.title', lang, { n: others })}
            summary={[tf('podpage.sibs.sum', lang, { wl: wlText }), typeof memRatio === 'number' ? tf('podpage.sibs.ratio', lang, { r: decimal(memRatio, lang) }) : ''].filter(Boolean).join(' · ')}>
            {siblingTable()}
          </CollapsedSection>
        )}
        <CollapsedSection {...fold('tech')} title={t('podpage.tech.title', lang)} summary={t('podpage.tech.sum', lang)}>
          {/* Klasik Pod: kimlik zinciri (cluster › node › namespace / workload › pod), ömür, uid, kaynak. */}
          <PodIdentityLine detail={detail} clusterName={resolved.cluster || cid} namespace={key.namespace} pod={key.pod} row={row} at={atParam} pageRange={w.range} pivots={[]} />
          <div className="trio-grid2">
            <Facts items={[
              { k: s('f.status'), v: status },
              { k: s('f.phase'), v: phase || null },
              { k: s('f.readyCtr'), v: (row && podReadyText(row)) || null },
              { k: s('f.restart'), v: restartsN != null ? count(restartsN, lang) : null },
              { k: t('podpage.meta.readyTime', lang), v: podReadyTimeText(row?.readySeconds, lang) || null },
              { k: s('f.node'), v: node || null, mono: true },
              { k: s('f.workload'), v: podMeta.workload ? podMeta.workload.label : null, mono: true },
              { k: s('f.image'), v: podMeta.version ?? null, mono: true },
              { k: s('f.first'), v: Number.isFinite(firstSpan) ? <Time ns={firstSpan * 1e6} /> : null },
              { k: s('f.memSib'), v: memRatio == null ? null : <MemRatio r={memRatio} /> },
              { k: s('f.cpuLimit'), v: row?.cpuPct ? podLimitHint(row.cpuPct, lang) : null },
              { k: s('f.memLimit'), v: row?.memPct ? podLimitHint(row.memPct, lang) : null },
            ]} />
            <div><h3 className="trio-h3">{s('card.labels')}</h3><PodLabelsTable labels={detail?.entity.labels} /></div>
          </div>
          {resolvedNs && <><h3 className="trio-h3">{s('card.promql')}</h3><PodPromql chart={chart} restarted={(row?.restarts ?? 0) > 0} /></>}
        </CollapsedSection>
      </section>
      <div className="trio-foot">{t('podpage.notCollected', lang)}</div>
    </>
  );
  // İki liste ayrı soruya bakar: üstteki aynı servis, alttaki aynı workload. Boş olan nedenini söyler.
  const wlEmpty = s(!workload && !workloadOf(detail?.entity.parentId) ? 'sib.noWorkload' : detail?.siblings ? 'sib.wlNone' : 'sib.unread');
  const siblingTable = () => (
    <PodSiblingsTable empty={wlEmpty} rows={siblingRows} pageRange={w.range} at={atParam} clusterName={detail?.cluster?.name ?? resolved.cluster} truncated={!!nsPodsQ.data?.truncated} />
  );
  // Sayılar her sekmede görünür (eski başlık göstergeleri gibi).
  const aboveTabs = (
    <>
      {noSpans && <div className="trio-banner" role="status"><b>{s('notel.title')}</b>{s('notel.body')}</div>}
      {!noSpans && lastSpan > 0 && nowMs - lastSpan > 15 * 60_000 && (
        <div className="trio-banner" role="status"><b>{s('gone.title')}</b>{s('gone.body', { t: absTime(lastSpan * 1e6) })}</div>
      )}
      {unread && <QueryErrorInline {...unread} />}
      <PodTiles tiles={story.tiles} />
    </>
  );

  const tabBody = (tab: TrioTab) => {
    switch (tab) {
      case 'genel': return genel();
      case 'problem': return <ProblemsTab health={health} kind="pod" />;
      case 'trace': return <TracesTab nav={nav} podPage from={w.from} to={w.to}
        scope={{ cluster: key.cluster, pod: key.pod, service: services.length === 1 ? services[0] : undefined, route: epScope ? parseEpId(epScope)?.path : undefined }} />;
      case 'log': return <LogsTab nav={nav} from={w.from} to={w.to} scope={{ entity: `pod:${cid || key.cluster}/${key.namespace}/${key.pod}`, podPage: true, pod: key.pod }} />;
      case 'metrik': return <PodMetrics nav={nav} podKey={key} service={svcParam || services[0] || ''} w={w} res={resolved} pending={thanosPending} thanosFailed={thanosFailed} story={story} chart={chart}
        regions={regions} deploy={workload?.name ?? deployParam} deployWait={!!entityId && entQ.isPending} cFrom={cFrom} cTo={cTo} />;
      case 'iliski': return (
        <>
          <div className="trio-grid2">
            <Card title={s('card.stack')}><StackList lines={stack} /></Card>
            <Card title={s('card.runtime')}>
              <Facts items={[
                { k: s('f.cluster'), v: key.cluster, mono: true },
                { k: s('f.ns'), v: key.namespace || null, mono: true },
                { k: s('f.workload'), v: podMeta.workload?.label ?? null, mono: true },
                { k: s('f.node'), v: node || null, mono: true },
              ]} />
            </Card>
          </div>
          <Card title={s('card.siblings')} count={podsQs.some(q => q.isPending || q.isError) ? null : siblings.length} right={s(siblings.some(r => r.self) ? 'sib.svcSelf' : 'sib.svc')}>
            <PodTable rows={siblings} storageKey="trio-pod-siblings" nowMs={nowMs}
              ctx={{
                hrefOf: r => nav.hopHref('pod', r.id), isOpen: r => state.panel === `pod:${r.id}`,
                onOpen: r => nav.go(nav.href({ panel: `pod:${r.id}` }), true), ariaLabel: s('card.siblings'), range: nav.keep.range,
                state: seenQ.isPending || podsQs.some(q => q.isPending) ? { kind: 'loading' } : seenQ.isError || podsQs.some(q => q.isError) ? { kind: 'error' } : { kind: 'empty', message: s('e.nodata') },
              }} />
          </Card>
          {detail && (
            <section className="trio-card">
              {/* Klasik "Etiketler ve geçmiş": workload kardeşleri (entity), etiketler, aynı adın ömürleri. */}
              <CollapsedSection id="trio-pod-wl-siblings" title={s('card.wlSiblings')} summary={others > 0 ? s('sib.wlCount', { n: others }) : wlEmpty} open={wlOpen} onOpenChange={setWlOpen}>
                {siblingTable()}
              </CollapsedSection>
              <div className="trio-grid2">
                <div><h3 className="trio-h3">{s('card.labels')}</h3><PodLabelsTable labels={detail.entity.labels} /></div>
                <div><h3 className="trio-h3">{s('card.lifetimes')}</h3><PodLifetimesTable lifetimes={detail.lifetimes} atMatch={detail.atMatch} at={atParam} /></div>
              </div>
            </section>
          )}
        </>
      );
      case 'degisiklik': return <ChangesTab {...ann} />;
      case 'olay': return (
        <>
          <Card title={t('podpage.ev.title', lang)}>
            <PodEventsTable entityId={key.namespace && evCid ? `pod:${evCid}/${key.namespace}/${key.pod}` : ''} from={w.from} to={w.to}
              resolving={!evCid && (entityLoading || (entityOn && pathsQ.isPending))}
              lookupFailed={!evCid && (clustersFailed || (entityOn && pathsQ.isError))}
              onRetryLookup={() => { void (clustersFailed ? refetchClusters() : pathsQ.refetch()); }} />
          </Card>
          <PodEvents events={derivedEvents} seen={seenQ.data} from={w.from} to={w.to} failed={eventsUnread} />
        </>
      );
      default: return null;
    }
  };

  const panel = (p: string): PanelView | null => {
    const i = p.indexOf(':');
    const k = p.slice(0, i), v = p.slice(i + 1);
    if (k === 'log') return logPanel(nav, v, s('col.msg'), key.pod);
    if (k === 'svc') { const r = svcRows.find(x => x.id === v); return r ? redPanel(nav, 'service', r, w.windowSec, s('kind.service')) : null; }
    if (k === 'pod') { const r = siblings.find(x => x.id === v); return r ? podPanel(nav, r, w.windowSec, s('kind.pod')) : null; }
    return null;
  };

  return (
    <TrioFrame nav={nav} range={w.range} xRange={w.xRange} setRange={w.setRange} env={w.env} red={red} regions={regions}
      redEmpty={red.source === 'pod-seen' ? s('e.podNoSpan') : s('e.nometric')}
      head={{
        name: key.pod, health, owner: meta.data?.ownerTeam, clusters: [key.cluster].filter(Boolean), namespaces: [key.namespace].filter(Boolean),
        status: story.word || story.headParts.length ? <PodHeadLine word={story.word} parts={story.headParts} /> : status,
        // Sayılar karolarda (sekmelerin üstünde, paydasıyla).
        kpis: [],
        actions: <PodCosreButton cluster={resolved.cluster || cid} namespace={key.namespace} pod={key.pod} service={podMeta.service} />,
        stack,
        // v0.10.2529 (operatör: "Open in Logs dediğim zaman da Logs sayfasında o pod'a göre filtreli açsın") —
        // Logs / Traces sayfası düğmeleri, pod'a tam eşleşmeyle süzülü, sayfa aralığı + ortam. Log pod alanı
        // ES aday listesinin ilki (lib/logPod POD_FIELDS = Go esPodFields; klasik pod sayfasıyla aynı pil).
        // Geri bağlantısı (servis · Pods / Infrastructure) düz bağlantı; sol üstte, yolun başında (PodPath back).
        tracesHref: podTracesHref({ window: w.range, service: services.length === 1 ? services[0] : undefined, cluster: key.cluster, env: w.env, pod: key.pod }),
        logsHref: entityLogsHref({ window: w.range, service: svcParam || undefined, cluster: key.cluster, env: w.env, pod: key.pod }),
      }}
      path={<PodPath back={svcParam ? { label: `← ${backTab === 'pods' ? 'Pods' : uiT('ui.m.infrastructure')}`, title: `${svcParam} · ${backTab === 'pods' ? 'Pods' : uiT('ui.m.infrastructure')}`, href: serviceHref(svcParam, { range: w.range, tab: backTab }) } : undefined} items={[
        { label: t('podpage.path.cluster', lang), value: clusterName, href: clusterHref(clusterName, w.range) },
        { label: t('podpage.path.node', lang), value: node, href: nodeTo, mono: true },
        { label: t('podpage.path.ns', lang), value: resolvedNs, href: clusterName ? namespaceHref(clusterName, resolvedNs, w.range) : null },
        { label: wlKind ?? t('podpage.path.workload', lang), value: workload?.name ?? deployParam, href: podMeta.workload?.href },
        { label: t('podpage.path.service', lang), value: services.length === 1 ? services[0] : services.length ? s('stack.nSvcs', { n: services.length }) : '', href: services.length === 1 ? nav.hopHref('service', services[0]) : null },
      ]} />}
      lead={<PodLeadCard lead={story.lead} problem={problemState === 'open' ? undefined : problemLineText(problemState, health.problems.length, health.problems[0]?.ruleName ?? '', lang)}
        problemHref={problemState === 'inherited' ? nav.href({ tab: 'problem', panel: '' }) : undefined} />}
      aboveTabs={aboveTabs}
      onZoom={w.handleZoom} onZoomReset={w.handleZoomReset} redRoutes={redRoutes}
      tabBody={tabBody} panel={panel} problemCount={health.state === 'open' ? health.problems.length : 0} />
  );
}

type Fold = 'net' | 'jvm' | 'others' | 'tech';
const appOf = (story: PodStory, service: string) => story.services.find(x => x.service === service);

function MemRatio({ r }: { r: number | 'nosib' }) {
  const lang = useLang();
  const s = useS();
  return r === 'nosib' ? <span className="trio-faint">{s('ratio.noSib')}</span> : <span>{decimal(r, lang)}×</span>;
}

/** Açılan servis satırı: servisin endpoint tablosu (servis geneli — pod kırılımı yok). */
function ServiceEndpoints({ nav, service }: { nav: TrioNav; service: string }) {
  const s = useS();
  const w = useTrioWindow();
  const eps = useEndpointRows(service, w);
  const rows = eps.rows.map(redRowFromEndpoint);
  return (
    <>
      <Note>{s('card.epNote')}</Note>
      <RedTable kind="endpoint" rows={rows} storageKey="trio-endpoints" withRatio={false}
        ctx={{
          hrefOf: r => nav.hopHref('endpoint', r.id), isOpen: r => nav.state.panel === `ep:${r.id}`,
          onOpen: r => nav.go(nav.hopHref('endpoint', r.id)), ariaLabel: s('card.eps'),
          state: eps.pending ? { kind: 'loading' } : eps.error ? { kind: 'error', error: eps.error } : { kind: 'empty', message: s('e.nodata') },
        }} />
    </>
  );
}

/** ns null: olduğu biliniyor, anı bilinmiyor (`when` nedeni söyler). */
interface DerivedEvent { ns: number | null; when?: string; onRetry?: () => void; what: string; detail: string }
function EventsTable({ rows, failed }: { rows: DerivedEvent[]; failed: boolean }) {
  const s = useS();
  return (
    <table className="dt">
      {/* ≤10 sabit, sıralanmayan satır (+ anı bilinmeyen yeniden başlama) (tablo standardı: statik tablo gerekçesi) */}
      <thead><tr><th scope="col">{s('col.time')}</th><th scope="col">{s('col.event')}</th><th scope="col">{s('col.detail')}</th></tr></thead>
      <tbody>
        {rows.length === 0 ? <tr><td colSpan={3} className="trio-faint">{s(failed ? 'e.error' : 'e.nodata')}</td></tr>
          : rows.map((e, i) => <tr key={i}><td>{e.ns === null ? <span className="trio-faint">{e.when}</span> : <Time ns={e.ns} />}</td><td>{e.what}</td>
            <td>{e.detail}{e.onRetry && <> <Button type="button" variant="ghost" size="xs" onClick={e.onRetry}>{uiT('ui.m.retry')}</Button></>}</td></tr>)}
      </tbody>
    </table>
  );
}

function PodEvents({ events, seen, from, to, failed }: { events: DerivedEvent[]; seen?: PodSeenResp; from: number; to: number; failed: boolean }) {
  const s = useS();
  const span = Math.max(1, to - from);
  const x = (ns: number) => Math.max(0, Math.min(100, ((ns - from) / span) * 100));
  const b = seen?.buckets ?? [];
  const lanes = b.map(k => Date.parse(k.t) * 1e6);
  return (
    <>
      <Card title={s('card.timeline')}>
        <div className="trio-lanes">
          <div className="trio-ln"><span className="trio-ln__l">{s('ev.lane.seen')}</span>
            <div className="trio-ln__t">{lanes.map(ns => <i key={ns} className="trio-ln__on" style={{ left: `${x(ns)}%`, width: `${Math.max(0, Math.min(100 - x(ns), Math.max(0.3, (300e9 / span) * 100)))}%` }} />)}</div></div>
          <div className="trio-ln"><span className="trio-ln__l">{s('ev.lane.events')}</span>
            <div className="trio-ln__t">{events.map((e, i) => e.ns !== null && <i key={i} className="trio-ln__ev" style={{ left: `${x(e.ns)}%` }} title={`${e.what}: ${e.detail} · ${absTime(e.ns)}`} />)}</div></div>
          <div className="trio-ln__x" aria-hidden="true"><Time ns={from} /><span>{s('ev.now')}</span></div>
        </div>
      </Card>
      <Card title={s('card.events')} count={events.length} right={<HelpTip text={s('ev.note')} />}>
        <EventsTable rows={events.slice(0, events[0]?.ns === null ? 11 : 10)} failed={failed} />
      </Card>
    </>
  );
}

/** Metrik sekmesi: klasik Pod'un altyapı trendi (ThanosTrendPanel, request/limit çizgileri), ağ, JVM/JBoss JMX (PodJmxInline),
 *  runtime (PodRuntimeSection), PromQL listesi — hepsi aynı bileşenler; Thanos çözümü sayfada (resolvePodCluster). */
function PodMetrics({ nav, podKey, service, w, res, pending, thanosFailed, story, chart, regions, deploy, deployWait, cFrom, cTo }: {
  nav: TrioNav; podKey: { cluster: string; namespace: string; pod: string }; service: string;
  w: { from: number; to: number; range: TimeRange; handleZoom: (a: number, b: number) => void; handleZoomReset: () => void };
  res: { cluster: string; namespace: string; row: ClusterPodRow | undefined }; pending: boolean; thanosFailed: boolean;
  story: PodStory; chart: PodChartArgs;
  regions: { fromSec: number; label?: string }[]; deploy: string; deployWait: boolean; cFrom: number; cTo: number;
}) {
  const s = useS();
  const lang = useLang();
  const { state } = nav;
  const ns = res.namespace || podKey.namespace;
  // Klasik Pod (v0.10.2232 S2): iş yükü adreste ya da varlık kaydında yoksa trace kapsamından çözülür.
  const scopeOn = !deploy && !deployWait && !!res.cluster && !!ns;
  const scopeQ = useQuery({
    queryKey: ['pod-trace-scope', res.cluster, ns, podKey.pod, '', w.to],
    queryFn: () => api.podTraceScope(res.cluster, ns, podKey.pod, '', w.to),
    enabled: scopeOn, staleTime: 60_000, retry: 1,
  });
  const jmxDeploy = deploy || (workloadOf(scopeQ.data?.workload)?.name ?? '');
  const deployPending = !deploy && (deployWait || (scopeOn && scopeQ.isPending));
  return (
    <>
      <div className="trio-curbar">
        {state.t != null ? <><span>{s('mt.cursor', { t: absTime(state.t * 1e9) })}</span><Link to={nav.href({ tab: 'log', panel: '' })}>{s('mt.toLog')}</Link></> : <span>{s('mt.pick')}</span>}
        <span className="trio-faint">{regions.some(r => r.label === s('ev.restart')) ? s('mt.marksRestart') : s('mt.marks')}</span>
      </div>
      <Card title={story.usage === 'app' ? t('podpage.app.title', lang) : s('mt.cpuMem')}>
        <PodUsage story={story} chart={chart} row={res.row} fromNs={w.from} toNs={w.to} onZoom={w.handleZoom} onZoomReset={w.handleZoomReset} />
      </Card>
      <div className="trio-grid2">
        <Card title={s('mt.thr')} right={<HelpTip text={t('podpage.thr.tip', lang)} />}>
          {pending ? <Spinner /> : res.cluster
            ? <PodThrottlePanel {...chart} onZoom={w.handleZoom} onZoomReset={w.handleZoomReset} />
            : <VerifyEmpty title={s('mt.thr')} body={s('mt.noThanos')} />}
        </Card>
        <Card title={s('mt.net')}>
          {res.row && (res.row.netInBps || res.row.netOutBps)
            ? <Facts items={[{ k: s('rel.in'), v: bytesText(res.row.netInBps ?? null, lang) + '/s' }, { k: s('rel.out'), v: bytesText(res.row.netOutBps ?? null, lang) + '/s' }]} /> : null}
          {pending ? <Spinner /> : <PodNetworkPanel chart={chart} onZoom={w.handleZoom} onZoomReset={w.handleZoomReset} />}
        </Card>
      </div>
      <Card title={s('card.jmx')}>
        {pending || deployPending ? <Spinner />
          : res.cluster && ns && jmxDeploy
            ? <PodJmxInline cluster={res.cluster} ns={ns} deploy={jmxDeploy} pod={podKey.pod} cFrom={cFrom} cTo={cTo} chartHeight={180} onZoom={w.handleZoom} onZoomReset={w.handleZoomReset} />
            : <VerifyEmpty title={s('card.jmx')} body={s(jmxEmptyKey({ cluster: res.cluster, thanosFailed, scopeFailed: scopeQ.isError }))} />}
      </Card>
      <Card title={s('mt.jvm')}>
        <Suspense fallback={<Spinner />}>
          <PodRuntimeSection service={service} pod={podKey.pod} from={w.from} to={w.to}
            range={w.range} rangeParam={nav.keep.range} onZoom={w.handleZoom} onZoomReset={w.handleZoomReset} />{/* v0.10.2514 — grafiğe tık → Metrics (klasik pod sayfasıyla aynı) */}
        </Suspense>
      </Card>
      {ns && (
        <Card title={s('card.promql')}>
          <PodPromql chart={chart} restarted={(res.row?.restarts ?? 0) > 0} />
        </Card>
      )}
    </>
  );
}

/** Grafiklerin koştuğu PromQL metni; grafiklerin cevabını paylaşır, kendi isteği yok. */
function PodPromql({ chart, restarted }: { chart: PodChartArgs; restarted: boolean }) {
  const s = useS();
  const thrQ = usePodThrottle(chart);
  const cpuQ = usePodDetail(chart, restarted, false);
  return <PromQLList queries={podPromQL(chart.namespace, chart.pod, cpuRateWindow(cpuQ.data, chart.fromNs, chart.toNs), { label: s('mt.thr'), query: thrQ.data?.query })} />;
}
