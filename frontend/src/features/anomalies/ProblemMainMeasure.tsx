// ProblemMainMeasure — Problem detayının TEK ana grafiği (operatör 2027-01-01). Hangi
// ölçü: ./mainChartPlan (SAF). Okumaların hepsi ürünün bugünkü uçları ve sorgu
// anahtarları: servis / uç nokta RED, alarm kuralının serisi, ML olayı, kafka
// paneli, veritabanı ve dış servis trendi, sunucu diski, dış metrik serisi.
// Ölçüsü olmayan plan kendini bildirir (onNone), sıradaki denenir; hiçbiri yoksa
// kart hiç çizilmez. Okunamayan ölçü "yok" sayılmaz: neden + "Tekrar dene".
import { lazy, Suspense, useCallback, useEffect, useMemo, useState, type ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Spinner } from '@/components/Spinner';
import { api } from '@/lib/api';
import type { ChartTimeRegion } from '@/lib/chart/overlays';
import type { CorePanelMultiItem, CorePanelMultiProps } from '@/components/chart/corePanelEntry';
import { CardLinks, CardSection, ChartLegendLine, ProblemCard, ReadFailed } from '@/components/coremetry/problems/ProblemTopCard';
import { useServiceRed, useEndpointRed } from '@/features/entityTrio/data';
import { percent } from '@/lib/format/percent';
import { kafkaPanels } from '@/lib/kafkaMetrics';
import { relabel } from '@/lib/httpMetrics';
import { useHttpPromql } from '@/lib/queries/httpMetrics';
import { panelMaxDataPoints } from '@/lib/chartStep';
import { useRuntimeProfile } from '@/pages/service/runtimeFamily';
import { podRuntimeQuery } from '@/pages/pod/podRuntimeCards';
import { useProblemEvents } from '@/lib/queries/problems';
import { t, tf, useLang, type Lang } from '@/lib/i18n';
import { subjectLabel } from '@/lib/problemSubject';
import type { Problem, ProblemStandard, SpanMetricSeries } from '@/lib/types';
import type { PlainProblem } from '@/lib/problemPlain';
import { panelSeriesColors } from '@/lib/chart/seriesRole';
import { useThemeTick } from '@/lib/useThemeTick';
import { dbTrendBridgeBuckets, dbTrendGrid } from '@/pages/databases/trendGrid';
import { externalTrendSeries } from '@/pages/external/externalSeries';
import { AlertMetricChartSection } from './AlertMetricChartSection';
import { ProblemCpuThrottleSection } from './ProblemCpuThrottleSection';
import { ProblemMeasureSection } from './ProblemMeasureSection';
import { PromotedLogPatternCount } from './PromotedPatternSection';
import { throttleMember } from './cpuThrottleChart';
import { SectLook } from './detailSections';
import { labelKeys, labelValues, pickSeries } from './externalEvidence';
import type { PlainWhat } from './alertDetailBoxes';
import { chartFacts, deployRegion, mainChartPlans, memoryByPlace, okFailed, pctAt, type ChartFacts, type MainChartPlan, type OkFailed } from './mainChartPlan';
import { redSeriesState, type RedScope } from './problemRedScope';
import { useRetryFailed } from './useRetryFailed';

const CorePanelMultiLazy = lazy(() => import('@/components/chart/corePanelEntry').then(m => ({ default: m.CorePanelMulti })));

type Win = { fromNs: number; toNs: number };
interface Shared {
  problem: Problem;
  std?: ProblemStandard | null;
  plain: PlainProblem;
  plainTop: PlainWhat | null;
  red: RedScope | null;
  /** Grafiğin aralığı ve Problem'in kendi aralığı (ns). */
  window: Win;
  problemWin: Win;
  live: boolean;
  lang: Lang;
  regions: ChartTimeRegion[];
  deploy: ChartTimeRegion | null;
  onFacts: (f: ChartFacts | null) => void;
  onRange: (r: Win | null) => void;
  onNone: () => void;
}

export function ProblemMainMeasure({ problem, std, plain, plainTop, red, window: win, problemWin, live, onFacts, onRange, onPlan, children }: {
  /** Çizilen ölçü; hiçbiri yoksa null. Kapalı bölüm aynı ölçüyü ikinci kez çizmez. */
  onPlan?: (p: MainChartPlan | null) => void;
  /** Grafiğin altındaki düğmeler (trace'ler, loglar, sayfa); grafik olmasa da çizilir. */
  children?: ReactNode;
} & Omit<Shared, 'lang' | 'regions' | 'deploy' | 'onNone'>) {
  const lang = useLang();
  const plans = useMemo(() => mainChartPlans(problem, plain, red, std), [problem, plain, red, std]);
  const [skip, setSkip] = useState(0);
  const plan = plans[Math.min(skip, plans.length)] as MainChartPlan | undefined;
  const onNone = useCallback(() => setSkip(n => n + 1), []);
  useEffect(() => { onPlan?.(plan ?? null); }, [plan, onPlan]);
  const dep = problem.recentDeploy;
  const deploy = useMemo(() => deployRegion(dep, win, dep?.version || t('probD.tl.deploy', lang)), [dep, win, lang]);
  const regions = useMemo<ChartTimeRegion[]>(() => [
    { fromSec: Math.floor(problemWin.fromNs / 1e9), toSec: Math.ceil(problemWin.toNs / 1e9), color: 'var(--err)' },
    ...(deploy ? [deploy] : []),
  ], [problemWin.fromNs, problemWin.toNs, deploy]);
  const links = children && <CardLinks>{children}</CardLinks>;
  if (!plan) return links ? <ProblemCard>{links}</ProblemCard> : null;
  const shared: Shared = { problem, std, plain, plainTop, red, window: win, problemWin, live, lang, regions, deploy, onFacts, onRange, onNone };
  return (
    <div data-testid="pd-main-chart" data-plan={plan.kind}>
      <ProblemCard><Chart key={skip} plan={plan} s={shared} />{links}</ProblemCard>
    </div>
  );
}

function Chart({ plan, s }: { plan: MainChartPlan; s: Shared }) {
  switch (plan.kind) {
    case 'red': return <RedChart s={s} signal={plan.signal} />;
    case 'rule': return <SectLook value="card"><AlertMetricChartSection problem={s.problem} title={measureTitle(s.plain.family, s.lang)} deploy={s.deploy} onRange={s.onRange} onNone={s.onNone} /></SectLook>;
    case 'ml': return <MlChart s={s} />;
    case 'pattern': return <SectLook value="card"><PromotedLogPatternCount problem={s.problem} /></SectLook>;
    case 'kafka': return <KafkaChart s={s} service={plan.service} panel={plan.panel} />;
    case 'db': return <DbChart s={s} plan={plan} />;
    case 'memory': return <MemoryChart s={s} service={plan.service} places={plan.places} />;
    case 'disk': return <DiskChart s={s} host={plan.host} drive={plan.drive} />;
    case 'extHost': return <ExtHostChart s={s} host={plan.host} signal={plan.signal} />;
    case 'extSeries': return <ExtSeriesChart s={s} />;
  }
}

const measureTitle = (f: PlainProblem['family'], lang: Lang) =>
  t(f === 'slow' ? 'pp.d.ch.rt' : f === 'errors' ? 'pp.d.ch.errRate' : f === 'traffic' ? 'pp.d.ch.rate' : f === 'lag' ? 'pp.d.ch.lag' : 'pp.d.ch.measure', lang);

/** Ortak çerçeve: yükleniyor · okunamadı (Tekrar dene) · ölçü yok · grafik. */
function Panel({ s, title, sub, loading, failed, retry, items, unit, legend, children, ...rest }: {
  s: Shared; title: string; sub?: string; loading: boolean; failed: boolean; retry: () => void;
  items: CorePanelMultiItem[]; unit?: string; legend?: ReactNode; children?: ReactNode;
} & Partial<Pick<CorePanelMultiProps, 'thresholds' | 'bridgeNullRuns' | 'tipExtra'>>) {
  const { lang, window: win } = s;
  const empty = !loading && !failed && items.every(i => i.series.every(x => !(x.points ?? []).some(p => Number.isFinite(p.value))));
  const xRange = useMemo(() => ({ from: win.fromNs / 1e9, to: win.toNs / 1e9 }), [win.fromNs, win.toNs]);
  useThemeTick();
  // İki–dört çizgi: adları grafiğin üstünde açık yazar (kapalı "Seri (2)" değil).
  const named = !legend && items.length > 1 && items.length < 5 && !items.some(i => i.series[1]);
  const colors = named ? panelSeriesColors(items.map(i => i.name), items.map(i => i.role), items.map(i => i.color)) : [];
  const top = legend ?? (named && <ChartLegendLine items={items.map((i, n) => ({ name: i.name, color: colors[n] }))} />);
  return (
    <CardSection title={title} sub={sub}>
      {failed ? <ReadFailed text={t('pp.d.ch.gap', lang)} onRetry={retry} /> : (
        <>
          {!loading && !empty && top}
          <Suspense fallback={<Spinner />}>
            <CorePanelMultiLazy title="" ariaLabel={title} storageKey={`problem-main-${s.plain.family}`} height={200} unit={unit} zeroBase
              hideLegend={!!top || items.length + (items[0]?.series.length ?? 0) <= 2} loading={loading}
              emptyReason={empty ? t('pp.d.ch.empty', lang) : undefined} xRange={xRange} regions={s.regions} items={items} {...rest} />
          </Suspense>
          {children}
        </>
      )}
    </CardSection>
  );
}

/** Başarılı + hatalı, aynı eksende; oran özet satırında ve ipucunda. */
function OkFailedChart({ s, data, loading, failed, retry, title, per, names }: {
  s: Shared; data: OkFailed | null; loading: boolean; failed: boolean; retry: () => void; title: string; per: string; names: [string, string];
}) {
  const { lang, onFacts, plain, problemWin } = s;
  const facts = useMemo(() => (data ? chartFacts(data, problemWin.fromNs, problemWin.toNs) : null), [data, problemWin.fromNs, problemWin.toNs]);
  useEffect(() => { onFacts(facts); }, [facts, onFacts]);
  useEffect(() => () => onFacts(null), [onFacts]);
  const pc = (v: number) => percent(v >= 0.1 ? Math.round(v * 10) / 10 : v, lang, { from: 'pct' });
  const normal = plain.base !== undefined ? tf('pp.d.ch.normal', lang, { n: pc(plain.base) })
    : facts?.beforePct !== undefined ? tf('pp.d.ch.before', lang, { n: pc(facts.beforePct) }) : '';
  const items: CorePanelMultiItem[] = [
    { name: names[0], role: 'success', series: data?.ok ?? [] },
    { name: names[1], role: 'error', series: data?.failed ?? [] },
  ];
  return (
    <Panel s={s} title={title} sub={per} loading={loading} failed={failed} retry={retry} items={items} unit="reqps"
      tipExtra={sec => { const v = data && pctAt(data.pct, sec); return v == null ? null : { label: t('pp.d.ch.errRate', lang), text: pc(v) }; }}
      legend={<ChartLegendLine items={[{ name: names[0], color: 'var(--ok)' }, { name: names[1], color: 'var(--err)' }]}
        summary={facts?.peakPct !== undefined && <>{tf('pp.d.ch.peak', lang, { v: pc(facts.peakPct) })}{normal}</>} />} />
  );
}

function RedChart({ s, signal }: { s: Shared; signal: 'errors' | 'latency' | 'rate' }) {
  const { red: scope, window: win, lang, onNone } = s;
  // Kapalı bölümdeki istek satırıyla (ProblemRedRow) aynı anahtar: ikinci okuma yok.
  const w = useMemo(() => ({
    from: win.fromNs, to: win.toNs, env: '', windowSec: Math.max(60, Math.round((win.toNs - win.fromNs) / 1e9)),
    range: { preset: 'custom' as const, fromMs: Math.floor(win.fromNs / 1e6), toMs: Math.ceil(win.toNs / 1e6) },
  }), [win.fromNs, win.toNs]);
  const ep = scope?.ep;
  const key = useMemo(() => (ep && scope ? { service: scope.service, method: ep.method, path: ep.path, ...(ep.entry ? { entry: ep.entry } : {}) } : null), [ep, scope]);
  const svcRed = useServiceRed(scope?.service ?? '', '', w, !key);
  const epRed = useEndpointRed(key, '', w);
  const red = key ? epRed : svcRed;
  const split = useMemo(() => (signal === 'errors' ? okFailed(red.rps, red.errPct) : null), [signal, red.rps, red.errPct]);
  const has = (x: SpanMetricSeries[]) => x.some(y => (y.points ?? []).length > 0);
  const state = redSeriesState(red);
  const none = state === 'nometric' || (state === 'ok' && !(signal === 'errors' ? split || has(red.errPct) : signal === 'rate' ? has(red.rps) : has(red.p95) || has(red.p50)));
  useEffect(() => { if (none) onNone(); }, [none, onNone]);
  const retry = useRetryFailed();
  if (none) return null;
  const common = { s, loading: state === 'pending', failed: state === 'error', retry };
  if (signal === 'errors') {
    if (split || state !== 'ok') {
      return <OkFailedChart {...common} data={split} title={t('pp.d.ch.reqs', lang)} per={t('pp.d.ch.perSec', lang)} names={[t('pp.d.ch.ok', lang), t('pp.d.ch.failed', lang)]} />;
    }
    // Kaynak yalnız oranı veriyor: iki seri başka kaynaktan tamamlanmaz.
    return <Panel {...common} title={t('pp.d.ch.errRate', lang)} unit="percent" items={[{ name: t('pp.d.ch.errRate', lang), role: 'error', series: red.errPct }]} />;
  }
  if (signal === 'rate') return <Panel {...common} title={t('pp.d.ch.rate', lang)} sub={t('pp.d.ch.perSec', lang)} unit="reqps" items={[{ name: t('pp.d.ch.rate', lang), role: 'data', series: red.rps }]} />;
  return <Panel {...common} title={t('pp.d.ch.rt', lang)} unit="ms" bridgeNullRuns={red.bridge}
    items={[{ name: t('pp.d.ch.p95', lang), role: 'data', series: red.p95 }, { name: t('pp.d.ch.p50', lang), role: 'muted', series: red.p50 }]} />;
}

function MlChart({ s }: { s: Shared }) {
  const q = useProblemEvents(s.problem.id);
  const throttle = !!throttleMember(q.data?.items)?.eventId;
  return (
    <SectLook value="card">
      {throttle ? <ProblemCpuThrottleSection problem={s.problem} />
        : <ProblemMeasureSection problem={s.problem} window={s.problemWin} live={s.live} stat={s.plainTop?.stat} normalMs={s.plainTop?.normalMs}
          title={measureTitle(s.plain.family, s.lang)} deploy={s.deploy} onRange={s.onRange} onNone={s.onNone} />}
    </SectLook>
  );
}

function KafkaChart({ s, service, panel }: { s: Shared; service: string; panel: 'lag' | 'errors' }) {
  const { lang, window: win, onNone } = s;
  // Üretici hatasında yalnız gönderim hatası; panelin diğer serileri başka konunun.
  const queries = useMemo(() => {
    const qs = kafkaPanels({ service }, lang).find(p => p.id === panel)?.queries ?? [];
    return panel === 'errors' ? qs.slice(0, 1) : qs;
  }, [service, panel, lang]);
  const asks = useMemo(() => queries.map((q, i) => ({ id: `${panel}#${i}`, expr: q.expr, instant: false })), [queries, panel]);
  const r = useHttpPromql(asks, { from: win.fromNs, to: win.toNs }, asks.length > 0);
  const list = queries.flatMap((q, i) => relabel(r.data[`${panel}#${i}`], q.legend));
  const loading = asks.some(a => r.pending(a.id)), failed = asks.some(a => r.error(a.id));
  const none = !loading && !failed && list.every(x => !(x.points ?? []).length);
  useEffect(() => { if (none) onNone(); }, [none, onNone]);
  const retry = useRetryFailed();
  if (none) return null;
  const title = t(panel === 'lag' ? 'pp.d.ch.lag' : 'pp.d.ch.prod', lang);
  return <Panel s={s} title={title} loading={loading} failed={failed} retry={retry} unit="short"
    items={list.map(x => ({ name: x.groupKey.join(' · ') || title, role: panel === 'errors' ? 'error' : 'data', series: [x] }))} />;
}

function DbChart({ s, plan }: { s: Shared; plan: Extract<MainChartPlan, { kind: 'db' }> }) {
  const { window: win, lang } = s;
  const { system, instance, dbName } = plan;
  // Veritabanı sayfasının grafiğiyle aynı uç ve anahtar.
  const q = useQuery({
    queryKey: ['database-detail-trend', system, instance, dbName, win.fromNs, win.toNs],
    queryFn: ({ signal }) => api.dbDetailTrend(system, instance, dbName, win.fromNs, win.toNs, signal),
    staleTime: 30_000, retry: 1,
  });
  const grid = useMemo(() => dbTrendGrid(q.data?.points, q.data?.bucketSec, win.fromNs / 1e9, win.toNs / 1e9, q.data?.settledToSec), [q.data, win.fromNs, win.toNs]);
  const split = useMemo(() => okFailed([{ groupKey: [], points: grid.calls }], [{ groupKey: [], points: grid.errors }]), [grid]);
  const common = { s, loading: q.isPending, failed: q.isError, retry: () => { void q.refetch(); } };
  if (plan.signal === 'errors') return <OkFailedChart {...common} data={split} title={t('pp.d.ch.calls', lang)} per={t('pp.d.ch.callsPerSec', lang)} names={[t('pp.d.ch.okCalls', lang), t('pp.d.ch.failedCalls', lang)]} />;
  return <Panel {...common} title={t('pp.d.ch.rt', lang)} unit="ms" bridgeNullRuns={dbTrendBridgeBuckets(q.data?.bucketSec)}
    items={[{ name: t('pp.d.ch.p99', lang), role: 'data', series: [{ groupKey: [], points: grid.p99 }] }, { name: t('pp.d.ch.avg', lang), role: 'muted', series: [{ groupKey: [], points: grid.avg }] }]} />;
}

/** Hatanın görüldüğü pod'ların belleği; tek pod'da sınır da çizilir. */
function MemoryChart({ s, service, places }: { s: Shared; service: string; places: string[] }) {
  const { window: win, lang, onNone } = s;
  const prof = useRuntimeProfile(service);
  const sig = (name: string) => prof.data?.profile?.signals?.find(x => x.signal === name);
  const used = sig('heap_used') ?? sig('working_set') ?? sig('memory_rss');
  const limit = places.length === 1 && used?.signal === 'heap_used' ? sig('heap_limit') : undefined;
  const ask = (res: typeof used) => ({
    queryKey: ['problem-memory', service, places, res?.metric, res?.filterValue, win.fromNs, win.toNs], enabled: !!res, staleTime: 60_000, retry: 1,
    queryFn: () => api.metricQuery(podRuntimeQuery(res!, { service, pods: places, from: win.fromNs, to: win.toNs, maxDataPoints: panelMaxDataPoints(1), byPod: true })).then(r => r ?? []),
  });
  const u = useQuery(ask(used)), l = useQuery(ask(limit));
  const list = memoryByPlace(u.data, used?.scale ?? 1), cap = memoryByPlace(l.data, limit?.scale ?? 1);
  const none = (prof.isSuccess && !used) || (u.isSuccess && !list.length);
  useEffect(() => { if (none) onNone(); }, [none, onNone]);
  if (none) return null;
  const failed = prof.isError || u.isError;
  return <Panel s={s} title={t('pp.d.ch.mem', lang)} sub={places.length === 1 ? places[0] : undefined} unit="bytes" failed={failed} loading={!failed && u.isPending}
    retry={() => { void (prof.isError ? prof.refetch() : u.refetch()); }}
    items={[...list.map(x => ({ name: x.groupKey[0] || t('pp.d.ch.mem', lang), role: 'data' as const, series: [x] })),
      ...cap.map(x => ({ name: t('pp.d.ch.memLimit', lang), role: 'muted' as const, series: [x] }))]} />;
}

function DiskChart({ s, host, drive }: { s: Shared; host: string; drive: string }) {
  const { window: win, lang, onNone, problem } = s;
  const q = useQuery({ queryKey: ['host-stack', host, win.fromNs, win.toNs], queryFn: () => api.hostStack(host, win.fromNs, win.toNs), staleTime: 60_000, retry: 1 });
  const list = (q.data?.diskUsed ?? []).filter(x => x.groupKey.join(' ') === drive);
  const none = q.isSuccess && !list.length && !q.data?.failed?.length;
  useEffect(() => { if (none) onNone(); }, [none, onNone]);
  const thr = problem.threshold;
  const thresholds = useMemo(() => (thr > 0 && thr <= 100 ? [{ value: thr, severity: 'warn' as const }] : undefined), [thr]);
  if (none) return null;
  return <Panel s={s} title={t('pp.d.ch.disk', lang)} sub={drive} loading={q.isPending} failed={q.isError || (!list.length && !!q.data?.failed?.length)} retry={() => { void q.refetch(); }}
    unit="percent" thresholds={thresholds} items={[{ name: drive, role: 'data', series: list }]} />;
}

function ExtHostChart({ s, host, signal }: { s: Shared; host: string; signal: 'latency' | 'errors' }) {
  const { window: win, lang, onNone } = s;
  const q = useQuery({ queryKey: ['external-host', host, win.fromNs, win.toNs, '', undefined], queryFn: ({ signal: ab }) => api.externalHost(host, win.fromNs, win.toNs, {}, ab), staleTime: 30_000, retry: 1 });
  const bucket = q.data?.trendBucketSec ?? q.data?.bucketSec;
  // Dış servis sayfasının serileri (aynı ızgara ve kova kuralı).
  const ser = useMemo(() => externalTrendSeries(q.data?.trend, bucket, win.fromNs / 1e9, win.toNs / 1e9, q.data?.settledToSec), [q.data, bucket, win.fromNs, win.toNs]);
  const split = useMemo(() => okFailed(ser.calls, ser.errors), [ser]);
  const none = q.isSuccess && !q.data?.trend?.length;
  useEffect(() => { if (none) onNone(); }, [none, onNone]);
  if (none) return null;
  const common = { s, loading: q.isPending, failed: q.isError, retry: () => { void q.refetch(); } };
  if (signal === 'errors') return <OkFailedChart {...common} data={split} title={t('pp.d.ch.calls', lang)} per={t('pp.d.ch.callsPerSec', lang)} names={[t('pp.d.ch.okCalls', lang), t('pp.d.ch.failedCalls', lang)]} />;
  const NAMES: Record<string, string> = { P99: q.data?.source === 'topology_edges_5m' ? 'p99.peak5m' : 'pp.d.ch.p99', P95: 'pp.d.ch.p95', Avg: 'pp.d.ch.avg' };
  return <Panel {...common} title={t('pp.d.ch.rt', lang)} unit="ms" bridgeNullRuns={dbTrendBridgeBuckets(bucket)}
    items={ser.latency.filter(x => x.groupKey[0] !== 'P95' || ser.latency.length < 3).reverse().map((x, i) => ({ name: t(NAMES[x.groupKey[0]] ?? 'pp.d.ch.rt', lang), role: i ? 'muted' : 'data', series: [x] }))} />;
}

// Dış metrik kaynağı: Teknik ayrıntı'daki kanıt paneliyle aynı iki okuma.
function ExtSeriesChart({ s }: { s: Shared }) {
  const { problem, window: win, lang, onNone } = s;
  const rc = useQuery({ queryKey: ['problem-rootcause-core', problem.id], queryFn: () => api.problemRootCauseCore(problem.id), staleTime: 30_000 });
  const ext = rc.data?.hypothesis?.deep?.external;
  const keys = labelKeys(ext?.labels), values = labelValues(ext?.labels);
  const q = useQuery({
    queryKey: ['ext-evidence-series', ext?.source, ext?.query, values, win.fromNs, win.toNs], enabled: !!ext, staleTime: 30_000,
    queryFn: ({ signal }) => api.metricQueryFull({
      name: `ext:${ext!.query}`, service: ext!.source, filters: JSON.stringify(keys.map((k, i) => ({ k, op: '=', v: [values[i]] }))),
      agg: 'max', step: 60, from: win.fromNs, to: win.toNs,
    }, signal),
  });
  const one = pickSeries(q.data?.series ?? null, []);
  const none = (rc.isSuccess && !ext) || (q.isSuccess && !one);
  useEffect(() => { if (none) onNone(); }, [none, onNone]);
  if (none) return null;
  const name = subjectLabel(problem.service);
  return <Panel s={s} title={tf('pp.d.ch.ext', lang, { s: name })} loading={rc.isPending || (!!ext && q.isPending)} failed={rc.isError || q.isError}
    retry={() => { void (rc.isError ? rc.refetch() : q.refetch()); }} items={[{ name, role: 'data', series: one ? [one] : [] }]} />;
}
