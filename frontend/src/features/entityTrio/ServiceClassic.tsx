// entityTrio/ServiceClassic — klasik servis sayfasının (pages/Service.tsx +
// pages/service/Overview.tsx) yeni görünümde karşılığı olmayan bölümleri,
// KLASİK BİLEŞENLERLE aynen (işlev eşitleme, operatör 2026-11-28: "fonksiyonlar
// kaybolmasın"). Yalnız kompozisyon burada; bileşenler ve veri yolları klasik.
//   ServiceMetricsBody   → klasik "Metrics" (details) sekmesi gövdesi
//   ServiceAnomalies     → Overview'un "penceredeki anomaliler" tablosu (+ sustur / karar)
//   ServiceSlos          → sayfa altındaki SLO şeridi (aynı /api/slos verisi)
//   useServiceAnomalyBands → Overview grafiklerinin anomali bantları (?bands=1, aynı veri / renk / tık)
//   ServiceNoTraces      → klasik ServiceNoTracesNote, aynı bundle koşuluyla
//   ServiceOpsClassic    → klasik Operations tablosu (OperationsTable) + Service.tsx veri yolu
//   ServiceExceptions    → klasik Exceptions/Errors listesinin veri yolu (api.exceptionGroups, varsayılan sekme /
//                          sıra / taban) servis süzgeciyle; satır → klasik exception detayı (excDetailHref)
//   useServiceBundle     → klasik sayfanın bundle'ı (info / operations / endpoints; golden signals + not)
import { lazy, Suspense, useEffect, useMemo, useState } from 'react';
import { Link, useLocation, useNavigate, useSearchParams } from 'react-router';
import { useQuery } from '@tanstack/react-query';
import { OperationsTable } from '@/pages/service/OperationsTable';
import { expandBareVerbRows, routeRowsForBundle } from '@/pages/service/operationRoutes';
import { isBareHTTPMethod } from '@/lib/opDisplayName';
import { useServiceOperationRoutes } from '@/lib/queries';
import { keys } from '@/lib/queries/keys';
import { DEFAULT_RANGE_PRESET } from '@/lib/useUrlRange';
import type { ExceptionGroup, OperationRoutesFor } from '@/lib/types';
import { EXCEPTION_TAB_DEFAULT } from '@/features/anomalies/tabs';
import { excDetailHref } from '@/features/anomalies/problemLink';
import { PriorityBadge } from '@/components/ui/PriorityBadge';
import { Time } from '@/lib/format/TimeLabel';
import { RowLink } from './tables';
import { api } from '@/lib/api';
import { useLang, useT } from '@/lib/i18n';
import { useAuth } from '@/components/AuthProvider';
import { useUrlEnv } from '@/lib/useUrlEnv';
import { Spinner } from '@/components/Spinner';
import { LazyMount } from '@/components/LazyMount';
import { CollapsedSection } from '@/components/coremetry/CollapsedSection';
import { SectionHead } from '@/components/coremetry/SectionHead';
import { DataTable, type ColumnDef } from '@/components/coremetry/DataTable';
import { ClusterModeToggle } from '@/components/ClusterModeToggle';
import { DBQueriesPanel } from '@/components/DBQueriesPanel';
import { DeployHistoryPanel } from '@/components/DeployHistoryPanel';
import { DetailsPropsStrip } from '@/pages/service/DetailsPropsStrip';
import { DetailsMetricsSection, useDetailsMetricPanels } from '@/pages/service/DetailsMetricsSection';
import { ServiceClusterBreakdown } from '@/pages/service/ServiceClusterBreakdown';
import { DetailsEndpointsSection, useEndpointsHeadParts } from '@/pages/service/DetailsEndpointsSection';
import { DetailsDeploysSummary } from '@/pages/service/DetailsDeploysSummary';
import { ENDPOINTS_SUMMARY, parseOpenSections, serializeOpenSections, sectionForHash, type CollapsibleSection } from '@/pages/service/detailsSummaries';
import { STORAGE_KEYS, getRaw, setRaw } from '@/lib/storage';
import { AnomalyWindowTable } from '@/features/anomalies/AnomalyWindowTable';
import { useAnomalyEvents, useAnomalySilences, useCreateAnomalySilence, usePutAnomalyVerdict } from '@/lib/queries';
import { anomalyRegions, silencedSet, windowAnomalies } from '@/lib/anomalyRegions';
import { readBandsParam, writeBandsParam } from '@/lib/bandsParam';
import type { ChartTimeRegion } from '@/lib/chart/overlays';
import { ServiceNoTracesNote } from '@/pages/service/ServiceNoTracesNote';
import { Button } from '@/components/shadcn/button';
import { isMLAnomaly, mlEventHref } from '@/lib/anomalyHref';
import { anomalyEventSilenceBody } from '@/lib/inboxDrawer';
import { toast } from '@/lib/toast';
import { percent } from '@/lib/format/percent';
import { count, decimal } from '@/lib/format/number';
import type { AnomalyEvent, SLORow, TimeRange } from '@/lib/types';
import { Card } from './frame';
import { useS } from './i18n';
import { failedBundleSections } from './failedSections';

const ServiceRuntimeSection = lazy(() => import('@/pages/service/ServiceRuntimeSection'));
const ServiceCosreNotes = lazy(() => import('@/pages/service/ServiceCosreNotes'));

/** Klasik Metrics (details) sekmesi: özellik şeridi, runtime, uygulama metrikleri, cluster'lar, DB, endpoint ayrıntısı, rollout'lar, CoSRE notları. */
export function ServiceMetricsBody({ service, range, from, to, cluster, onZoom, onZoomReset }: {
  service: string; range: TimeRange; from: number; to: number; cluster: string;
  onZoom: (a: number, b: number) => void; onZoomReset: () => void;
}) {
  const s = useS();
  const tr = useT();
  const [env] = useUrlEnv();
  const rangeNs = useMemo(() => ({ from, to }), [from, to]);
  const { panels } = useDetailsMetricPanels(service, true);
  // Klasik Service.tsx ile AYNI adres / depo sözleşmesi: ?dbmode=cluster (replace, yabancı parametre
  // korunur); kapanır bölümlerin açık hâli tarayıcıda kalıcı (svcDetailsOpen); #deploys / #dtl-*
  // çapası kapalı bölümü açar ve oraya kaydırır (/deploys "history →" bağlantısı, CoSRE hedefleri).
  const [sp, setSp] = useSearchParams();
  const dbByCluster = sp.get('dbmode') === 'cluster';
  const setDbByCluster = (on: boolean) => setSp(prev => { const n = new URLSearchParams(prev); if (on) n.set('dbmode', 'cluster'); else n.delete('dbmode'); return n; }, { replace: true });
  const [openSections, setOpenSections] = useState<Set<CollapsibleSection>>(() => parseOpenSections(getRaw(STORAGE_KEYS.svcDetailsOpen)));
  const [hashSection, setHashSection] = useState<CollapsibleSection | null>(null);
  useEffect(() => {
    const go = () => {
      const id = window.location.hash.replace(/^#/, '');
      if (!id) return;
      const hs = sectionForHash(window.location.hash);
      if (hs) setHashSection(hs);
      requestAnimationFrame(() => requestAnimationFrame(() => { document.getElementById(id)?.scrollIntoView({ behavior: 'smooth', block: 'start' }); }));
    };
    go();
    window.addEventListener('hashchange', go);
    return () => window.removeEventListener('hashchange', go);
  }, []);
  const sec = (id: CollapsibleSection) => ({
    open: openSections.has(id) || hashSection === id,
    onOpenChange: (v: boolean) => {
      const n = new Set(openSections);
      if (v) n.add(id); else n.delete(id);
      setOpenSections(n);
      setRaw(STORAGE_KEYS.svcDetailsOpen, serializeOpenSections(n));
      if (!v && hashSection === id) setHashSection(null);
    },
  });
  const epHead = useEndpointsHeadParts({ service, range });
  return (
    <>
      <div id="dtl-props"><Card title={s('card.props')}><DetailsPropsStrip service={service} range={range} /></Card></div>
      <Card title={s('card.runtimeSec')}>
        <Suspense fallback={<Spinner />}><ServiceRuntimeSection service={service} range={range} onZoom={onZoom} onZoomReset={onZoomReset} /></Suspense>
      </Card>
      {panels.length > 0 && (
        <div id="dtl-metrics"><Card title={s('card.appMetrics')}>
          <LazyMount minHeight={240}><DetailsMetricsSection service={service} rangeNs={rangeNs} onZoom={onZoom} onZoomReset={onZoomReset} /></LazyMount>
        </Card></div>
      )}
      <div id="dtl-clusters"><Card title={s('card.clusters')}><LazyMount minHeight={140}><ServiceClusterBreakdown service={service} range={range} /></LazyMount></Card></div>
      <section className="trio-card">
        <SectionHead id="dtl-db" title={s('card.dbStmts')}
          badges={cluster ? <span className="badge b-info mono">cluster: {cluster}</span> : <ClusterModeToggle value={dbByCluster} onChange={setDbByCluster} label={s('card.dbStmts')} />}
          actions={<Link to="/databases/slow-queries">{tr('stmt.allStatements')} →</Link>} />
        <LazyMount minHeight={300}>
          <DBQueriesPanel service={service} from={from} to={to} cluster={cluster} env={env} byCluster={dbByCluster && !cluster} range={range} defaultOpen />
        </LazyMount>
      </section>
      <section className="trio-card">
        <CollapsedSection id="dtl-endpoints" title={s('card.epDetails')} summary={ENDPOINTS_SUMMARY}
          source={epHead.source} badges={epHead.badges} meta={epHead.meta} actions={epHead.actions} {...sec('dtl-endpoints')}>
          <DetailsEndpointsSection service={service} range={range} rangeNs={rangeNs} env={env} />
        </CollapsedSection>
        <CollapsedSection id="dtl-runtime" title={s('card.rollouts')} summary={<DetailsDeploysSummary service={service} />} {...sec('dtl-runtime')}>
          <div id="deploys"><LazyMount minHeight={160}>
            <DeployHistoryPanel service={service} cluster={cluster} range={range} onZoomWindow={tNs => onZoom(tNs / 1e9 - 1800, tNs / 1e9 + 1800)} />
          </LazyMount></div>
        </CollapsedSection>
        <CollapsedSection id="dtl-cosre-notes" title={s('card.cosreNotes')} {...sec('dtl-cosre-notes')}>
          <Suspense fallback={<Spinner />}><ServiceCosreNotes service={service} /></Suspense>
        </CollapsedSection>
      </section>
    </>
  );
}

/** Overview "penceredeki anomaliler": aynı kancalar (useAnomalyEvents / sustur / karar) ve aynı tablo. */
export function ServiceAnomalies({ service, from, to }: { service: string; from: number; to: number }) {
  const s = useS();
  const tl = useT();
  const navigate = useNavigate();
  const anomaliesQ = useAnomalyEvents(true, { service, fromNs: from });
  const silencesQ = useAnomalySilences();
  const createSilence = useCreateAnomalySilence();
  const putVerdict = usePutAnomalyVerdict();
  const { user } = useAuth();
  const canEdit = user?.role === 'admin' || user?.role === 'editor';
  const events = useMemo(() => windowAnomalies(anomaliesQ.data?.items, service, from, to), [anomaliesQ.data, service, from, to]);
  const open = (id: string) => navigate(anomalyHref(anomaliesQ.data?.items, id));
  const [sp, setSp] = useSearchParams();
  const bandsOn = readBandsParam(sp);
  const mute = async (e: AnomalyEvent, durationSec: number) => {
    const body = anomalyEventSilenceBody(e, durationSec);
    const results = await Promise.allSettled([
      body ? createSilence.mutateAsync({ ...body, reason: 'operator: değil (servis sayfası)' }) : Promise.reject(new Error('anomaly id missing')),
      putVerdict.mutateAsync({ id: e.id, verdict: 'not_anomaly', kind: e.kind, pattern: e.pattern, service: e.service }),
    ]);
    const bad = results.find(r => r.status === 'rejected') as PromiseRejectedResult | undefined;
    if (bad) toast.error(String(bad.reason));
  };
  const verdict = async (e: AnomalyEvent, v: 'anomaly' | 'not_anomaly') => {
    try { await putVerdict.mutateAsync({ id: e.id, verdict: v, kind: e.kind, pattern: e.pattern, service: e.service }); }
    catch (err) { toast.error(err instanceof Error ? err.message : String(err)); }
  };
  return (
    <Card title={s('card.anomalies')} count={anomaliesQ.isPending || anomaliesQ.isError ? null : events.length}
      // Klasik Overview: bant anahtarı anomali tablosunun başlığında, yalnız anomali varken (?bands=1, replace).
      right={events.length > 0 && (
        <Button type="button" variant="outline" size="sm" aria-pressed={bandsOn} title={tl('ov.anom.tip')} className="bands-toggle"
          onClick={() => setSp(prev => writeBandsParam(prev, !bandsOn, window.location.search), { replace: true })}>
          {s('an.bands')}: {tl(bandsOn ? 'acd.on' : 'acd.off')}
        </Button>
      )}>
      {anomaliesQ.isPending ? <Spinner /> : events.length === 0
        ? <div className="trio-empty" role="status">{s(anomaliesQ.isError ? 'fail.body' : anomaliesQ.data?.truncated ? 'an.capped' : 'an.none')}</div>
        : <AnomalyWindowTable events={events} silences={silencesQ.data} canEdit={canEdit} onOpen={open} onMute={mute} onVerdict={verdict} truncated={!!anomaliesQ.data?.truncated} />}
    </Card>
  );
}

function anomalyHref(items: AnomalyEvent[] | undefined, id: string): string {
  const ev = (items ?? []).find(e => e.id === id);
  return ev && isMLAnomaly(ev) ? mlEventHref(ev.id) : `/anomalies/${encodeURIComponent(id)}`;
}

/** Overview anomali bantları (v0.10.162 / v0.10.170): aynı veri (useAnomalyEvents + susturmalar
 *  → windowAnomalies → anomalyRegions: tür rengi, sessiz → soluk), aynı ?bands=1 anahtarı
 *  (varsayılan kapalı; deploy / rollout işaretleri anahtara bağlı değil), banda tık → olay. */
export function useServiceAnomalyBands(service: string, from: number, to: number) {
  const lang = useLang();
  const navigate = useNavigate();
  const [sp] = useSearchParams();
  const on = readBandsParam(sp);
  const anomaliesQ = useAnomalyEvents(true, { service, fromNs: from });
  const silencesQ = useAnomalySilences();
  const events = useMemo(() => windowAnomalies(anomaliesQ.data?.items, service, from, to), [anomaliesQ.data, service, from, to]);
  const silenced = useMemo(() => silencedSet(silencesQ.data), [silencesQ.data]);
  const regions = useMemo(() => (on ? anomalyRegions(events, silenced, from, to, lang) : []), [on, events, silenced, from, to, lang]);
  const onRegionClick = (rg: ChartTimeRegion) => { if (rg.id) navigate(anomalyHref(anomaliesQ.data?.items, rg.id)); };
  return { regions, onRegionClick, failed: anomaliesQ.isError, refetch: anomaliesQ.refetch };
}

/** Klasik "trace yok" notu (v0.10.2451): klasik sayfanın bundle'ı (/api/services/{svc}/bundle,
 *  aynı pencere + ortam) okunur, koşul klasik serviceHasNoTraces (bileşen aynen). */
export function useServiceBundle(service: string, from: number, to: number, env: string) {
  return useQuery({
    queryKey: ['trio-svc-bundle', service, env, Math.floor(from / 30e9), Math.floor(to / 30e9)],
    queryFn: () => api.serviceBundle(service, { from: Math.round(from), to: Math.round(to) }, { env: env || undefined }),
    staleTime: 60_000, retry: 1,
  });
}

/** Klasik Operations sekmesi AYNEN: Service.tsx'in veri yolu (bundle satırları → çıplak HTTP
 *  fiili rota bölmesi; Normalized → /operations?normalized=1) + OperationsTable. `limit` = Genel kartı. */
export function ServiceOpsClassic({ service, range, setRange, from, to, env, limit, onZoom, onZoomReset }: {
  service: string; range: TimeRange; setRange: (r: TimeRange) => void; from: number; to: number; env: string; limit?: number;
  onZoom: (a: number, b: number) => void; onZoomReset: () => void;
}) {
  const s = useS();
  const [normalized, setNormalized] = useState(false);
  const bundle = useServiceBundle(service, from, to, env);
  const operations = useMemo(() => bundle.data?.operations ?? [], [bundle.data]);
  const win = useMemo<OperationRoutesFor | null>(() => (bundle.data ? { svc: service, from: Math.round(from), to: Math.round(to), env } : null),
    [bundle.data, service, from, to, env]);
  const normOpsQ = useQuery({
    queryKey: keys.services.operations(service, { from, to }, true, false, env),
    queryFn: () => api.serviceOperations(service, { from, to }, true, false, env),
    enabled: !!service && normalized, staleTime: 60_000,
  });
  const bareVerb = useMemo(() => operations.some(o => isBareHTTPMethod(o.name)), [operations]);
  const routesQ = useServiceOperationRoutes(win, !normalized && bareVerb && !!win && !win.env);
  const routeRows = routeRowsForBundle(routesQ, win, service, normalized);
  const rawOps = useMemo(() => expandBareVerbRows(operations, routeRows), [operations, routeRows]);
  return (
    <OperationsTable service={service} rows={normalized ? (normOpsQ.data ?? []) : rawOps.rows} range={range} preset={range.preset}
      onWiden={() => setRange({ preset: DEFAULT_RANGE_PRESET })} normalized={normalized} onToggleNormalized={setNormalized}
      splitVerbs={normalized ? 0 : rawOps.split} onZoom={onZoom} onZoomReset={onZoomReset}
      loading={bundle.isPending || (normalized && normOpsQ.isLoading)} limit={limit}
      error={(normalized ? normOpsQ.isError : failedBundleSections(bundle).includes('operations')) ? s('fail.body') : undefined} />
  );
}

/** Servisin exception grupları — klasik Exceptions/Errors sayfasıyla aynı uç ve aynı varsayılanlar
 *  (sekme EXCEPTION_TAB_DEFAULT, sıra firstSeen azalan, sunucu tabanı floor=default, ortam). Klasik
 *  sayfada ayrı gömülebilir bir tablo bileşeni yok (tablo ProblemsPage'in içinde, Topbar'lı tam sayfa):
 *  burada aynı veri, aynı sütun adları, satır → klasik detay (/problems?exception=). */
export function ServiceExceptions({ service, env }: { service: string; env: string }) {
  const s = useS();
  const lang = useLang();
  const q = useQuery({
    queryKey: ['trio-exc', service, env],
    queryFn: () => api.exceptionGroups({ state: EXCEPTION_TAB_DEFAULT, service, env: env || undefined, sort: 'firstSeen', dir: 'desc', limit: 10, offset: 0, floor: 'default' }),
    staleTime: 30_000, retry: 1, enabled: !!service,
  });
  const rows = q.data?.items ?? [];
  const href = (g: ExceptionGroup) => excDetailHref('/problems', new URLSearchParams({ service }), g.fingerprint);
  const cols: ColumnDef<ExceptionGroup>[] = [
    { id: 'priority', label: s('col.prio'), width: 68, sortValue: g => g.priority ?? '', naturalDir: 'desc' },
    { id: 'state', label: s('col.state'), width: 120, sortValue: g => g.state },
    { id: 'type', label: s('col.exception'), width: 420, truncate: 'middle', sortValue: g => g.type, naturalDir: 'asc' },
    { id: 'occurrences', label: s('col.occurrences'), width: 110, numeric: true, sortValue: g => g.occurrences },
    { id: 'lastSeen', label: s('col.lastSeen'), width: 150, sortValue: g => g.lastSeen },
  ];
  return (
    <Card title={s('card.exceptions')} count={q.isPending ? null : (q.data?.total ?? rows.length)}
      right={<Link to={`/problems?service=${encodeURIComponent(service)}`}>{s('card.allExceptions')}</Link>}>
      <DataTable<ExceptionGroup> storageKey="trio-exceptions" columns={cols} rows={rows} getRowKey={g => g.fingerprint}
        sort={{ initial: { id: 'lastSeen', dir: 'desc' } }}
        state={q.isPending ? { kind: 'loading' } : q.isError ? { kind: 'error', message: String(q.error) } : { kind: 'empty', message: s('exc.empty') }}
        // i18n-exempt: kod (koşullu ifade), kullanıcı metni değil
        renderCell={(g, c) => c.id === 'priority' ? (g.priority ? <PriorityBadge p={g.priority} /> : '—')
          : c.id === 'state' ? <span className="badge b-gray">{g.state}</span>
          // i18n-exempt: kod (koşullu ifade), kullanıcı metni değil
          : c.id === 'type' ? <RowLink to={href(g)} className="trio-el" title={g.message}>{g.type}{g.message ? <span className="trio-faint"> · {g.message}</span> : null}</RowLink>
          : c.id === 'occurrences' ? count(g.occurrences, lang)
          : <Time ns={g.lastSeen} />} />
    </Card>
  );
}

export function ServiceNoTraces({ service, from, to, env }: { service: string; from: number; to: number; env: string }) {
  const q = useServiceBundle(service, from, to, env);
  const b = q.data;
  return <ServiceNoTracesNote loading={q.isPending} bundleErr={failedBundleSections(q).length ? 'failed' : null}
    info={b?.service ?? null} operations={b?.operations ?? []} endpoints={b?.endpoints ?? []} />;
}

/** Servisin SLO'ları — klasik şeridin verisi (/api/slos, servise süzülü); yönetim /slos'ta. */
export function ServiceSlos({ service }: { service: string }) {
  const s = useS();
  const lang = useLang();
  const q = useQuery({ queryKey: ['trio-slos'], queryFn: () => api.listSLOs(), staleTime: 60_000, retry: 1 });
  const rows = (q.data ?? []).filter(x => x.service === service);
  // Dikkat şeridinin SLO bağlantısı (#svc-slos): tablo okununca oraya iner.
  const { hash, key } = useLocation();
  const ready = !q.isPending;
  useEffect(() => { if (ready && hash === '#svc-slos') document.getElementById('svc-slos')?.scrollIntoView({ block: 'start' }); }, [ready, hash, key]);
  const cols: ColumnDef<SLORow>[] = [
    { id: 'name', label: 'SLO', width: 240, sortValue: r => r.name, naturalDir: 'asc' },
    { id: 'target', label: s('col.target'), width: 90, numeric: true, sortValue: r => r.target },
    { id: 'sli', label: 'SLI', width: 90, numeric: true, sortValue: r => r.status?.sli ?? -1 },
    { id: 'budget', label: s('col.budget'), width: 110, numeric: true, sortValue: r => r.status?.budgetRemaining ?? -1 },
    { id: 'burn', label: s('col.burn'), width: 90, numeric: true, sortValue: r => r.status?.burnRate ?? -1 },
    { id: 'st', label: s('col.status'), width: 110, sortValue: r => (r.status?.healthy ? 1 : 0) },
  ];
  if (!q.isPending && !q.isError && rows.length === 0) return null;
  return (
    // i18n-exempt: kod (koşullu ifade), kullanıcı metni değil
    <div id="svc-slos"><Card title={s('card.slos')} count={q.isError ? null : rows.length} right={<Link to="/slos">/slos →</Link>}>
      <DataTable<SLORow> storageKey="trio-slos" columns={cols} rows={rows} getRowKey={r => r.id}
        state={q.isPending ? { kind: 'loading' } : q.isError ? { kind: 'error', message: s('fail.body') } : { kind: 'empty', message: '—' }}
        renderCell={(r, c) => {
          const st = r.status;
          switch (c.id) {
            case 'name': return r.name;
            case 'target': return percent(r.target, lang, { from: 'ratio' });
            case 'sli': return st ? percent(st.sli, lang, { from: 'ratio' }) : '—';
            case 'budget': return st ? percent(Math.max(0, st.budgetRemaining), lang, { from: 'ratio' }) : '—';
            case 'burn': return st ? `${decimal(st.burnRate, lang)}×` : '—';
            default: return st?.noData ? <span className="badge b-gray">{s('slo.noData')}</span>
              : st && !st.healthy ? <span className="badge b-err">{s('slo.breached')}</span> : <span className="badge b-gray">{s('slo.ok')}</span>;
          }
        }} />
    </Card></div>
  );
}
