// PodUsage — pod'un CPU ve belleği. Önce küme metrikleri (Thanos); nokta yoksa
// ya da okunamadıysa uygulamanın kendi ölçümü, bunu söyleyerek (PodAppUsage).
// PodAppUsage yeri bilinmeyen pod'un host sayfasında da aynıdır.
import '@/styles/podStory.css';
import { useMemo } from 'react';
import { Link } from 'react-router';
import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { t, tf, useLang } from '@/lib/i18n';
import type { ClusterPodRow, ClusterPodSiblingsMemory, HostAppService, TimeRange } from '@/lib/types';
import { DataTable, type ColumnDef } from '@/components/coremetry/DataTable';
import { MultiLineChart } from '@/components/MultiLineChart';
import { Spinner } from '@/components/Spinner';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';
import { ThanosTrendPanel } from '@/pages/clusters/TrendPanel';
import { namedSeriesToSeries } from '@/pages/clusters/trendSeries';
import type { PodChartArgs } from '@/pages/clusters/usePodCharts';
import { hostTrendSeries, seriesList } from '@/pages/host/hostPage';
import type { PodStory } from './usePodStory';
import { appCpuCell, appMemCell, appMemName, appStale, jvmLine, podHostname, workloadOfText, type AppCell, type AppReadState } from './podStory';

export interface Zoom { onZoom?: (fromSec: number, toSec: number) => void; onZoomReset?: () => void }

/** Uygulamanın gönderdiği CPU % ve bellek çizgileri (host.name = pod adı). */
export function PodAppUsage({ pod, fromNs, toNs, services, nowMs, places, onZoom, onZoomReset }: Zoom & {
  pod: string; fromNs: number; toNs: number; services: readonly HostAppService[]; nowMs: number;
  /** Bu adı taşıyan pod sayısı: 1 değilse çizgi hepsinin karışımı olurdu, çizilmez. */
  places: number;
}) {
  const lang = useLang();
  const host = podHostname(pod);
  const q = useQuery({
    queryKey: ['host-detail', host, fromNs, toNs],
    queryFn: () => api.hostDetail(host, fromNs, toNs),
    staleTime: 60_000, enabled: !!host && places === 1,
  });
  const live = services.filter(s => !appStale(s, nowMs));
  const mems = live.filter(s => s.memBytes != null);
  const one = mems.length === 1 ? mems[0] : undefined;
  const memName = tf('podpage.app.memTile', lang, { name: appMemName(one?.runtime, lang) });
  // system.* pod içinde node'un sayısıdır; pod sayfasında yalnız süreç alanları çizilir.
  const { cpu, mem } = useMemo(() => {
    const trend = q.data?.trend ?? [];
    const sys = q.data?.trendSource === 'system';
    return {
      cpu: seriesList(hostTrendSeries(trend, sys ? 'procCpuPct' : 'cpuPct', 'CPU')),
      mem: seriesList(hostTrendSeries(trend, sys ? 'procMemBytes' : 'memBytes', memName)),
    };
  }, [q.data, memName]);
  if (places !== 1) return <div className="cl-trend__empty" role="status">{tf('podpage.app.noChartSameName', lang, { n: places })}</div>;
  if (q.isPending) return <Spinner />;
  if (q.isError) return <div className="cl-trend__empty" role="status">{t('podpage.app.readFailed', lang)}</div>;
  const xRange = { from: fromNs / 1e9, to: toNs / 1e9 };
  const syncKey = `pod-app-${host}`;
  const sum = jvmLine(one, undefined, lang);
  const none = <div className="cl-trend__empty" role="status">{t('podpage.app.noPoints', lang)}</div>;
  return (
    <div data-testid="pod-app-usage">
      <div className="podst-charts">
        <div>
          <div className="cl-trend__title">{memName}{one?.runtime === 'jvm' && <span className="cl-trend__note"> · {t('podpage.app.chartMemSub', lang)}</span>}</div>
          {mem.length > 0 ? <MultiLineChart series={mem} height={180} unit="bytes" zeroBase syncKey={syncKey} xRange={xRange} onZoom={onZoom} onZoomReset={onZoomReset} /> : none}
          {sum && <div className="podst-charts__sum">{sum}</div>}
        </div>
        <div>
          <div className="cl-trend__title">{t('podpage.app.chartCpu', lang)}</div>
          {cpu.length > 0 ? <MultiLineChart series={cpu} height={180} unit="percent" zeroBase syncKey={syncKey} xRange={xRange} onZoom={onZoom} onZoomReset={onZoomReset} /> : none}
        </div>
      </div>
      <div className="podst-line">{t('podpage.app.unknowns', lang)}</div>
    </div>
  );
}

/** Seçim tek yerde: küme metriği mi, uygulamanın ölçümü mü (Genel, Metrik, klasik sayfa). */
export function PodUsage({ story, chart, row, fromNs, toNs, layout, workloadKind, onZoom, onZoomReset }: Zoom & {
  story: Pick<PodStory, 'usage' | 'chartFailed' | 'services' | 'nowMs' | 'siblings' | 'source' | 'appPlaces'>;
  chart: PodChartArgs; row: ClusterPodRow | undefined;
  /** Sayfanın aralığı (uygulama ölçümü Thanos penceresine kelepçelenmez). */
  fromNs: number; toNs: number;
  layout?: 'stack' | 'pod'; workloadKind?: string;
}) {
  const lang = useLang();
  // Sabit kimlik: her çizimde yeni dizi grafiği baştan kurdurur.
  const siblings = useMemo(() => (layout === 'pod' ? siblingLine(story.siblings, workloadKind, lang) : undefined), [layout, story.siblings, workloadKind, lang]);
  if (story.usage === 'pending') return <Spinner />;
  if (story.usage === 'cluster') {
    return <ThanosTrendPanel cluster={chart.cluster} namespace={chart.namespace} pod={chart.pod} row={row} fromNs={chart.fromNs} toNs={chart.toNs}
      layout={layout} siblings={siblings} onZoom={onZoom} onZoomReset={onZoomReset} />;
  }
  return (
    <>
      {/* Pod biliniyor ama grafiği yok: cümle yalnız pod bulunamayınca bunu söyler. */}
      {story.source === 'cluster' && <div className="cl-trend__note">{t(story.chartFailed ? 'podpage.use.chartFailed' : 'podpage.use.chartEmpty', lang)}</div>}
      <PodAppUsage pod={chart.pod} fromNs={fromNs} toNs={toNs} services={story.services} nowMs={story.nowMs} places={story.appPlaces} onZoom={onZoom} onZoomReset={onZoomReset} />
    </>
  );
}

function siblingLine(s: ClusterPodSiblingsMemory | undefined, kind: string | undefined, lang: 'tr' | 'en') {
  if (!s || s.count < 1 || s.avg.length === 0) return undefined;
  return namedSeriesToSeries([{ name: tf(s.truncated ? 'podpage.chart.siblingsPart' : 'podpage.chart.siblings', lang, { total: s.pods, wl: workloadOfText(kind, lang), n: s.count }), points: s.avg }], '');
}

/** Pod'un ağı: gelen / giden bayt/sn; bölüm açılınca okunur. */
export function PodNetworkPanel({ chart, onZoom, onZoomReset }: Zoom & { chart: PodChartArgs }) {
  const lang = useLang();
  const on = !!chart.cluster && !!chart.namespace;
  const q = useQuery({
    queryKey: ['cluster-pod-network', chart.cluster, chart.namespace, chart.pod, chart.fromNs, chart.toNs],
    queryFn: ({ signal }) => api.clusterPodNetwork(chart.cluster, chart.namespace, chart.pod, chart.fromNs, chart.toNs, signal),
    staleTime: 60_000, retry: 1, enabled: on,
  });
  const say = (k: string) => <div className="cl-trend__empty" role="status">{t(k, lang)}</div>;
  if (!on) return say('podpage.net.noCluster');
  if (q.isPending) return <Spinner />;
  if (q.isError) return say('podpage.net.failed');
  const series = (q.data.series ?? []).filter(s => s.points.length > 0)
    .map(s => ({ ...s, name: t(s.name === 'in' ? 'podpage.net.in' : 'podpage.net.out', lang) }));
  if (series.length === 0) return say('podpage.net.none');
  return (
    <div data-testid="pod-net">
      <div className="cl-trend__title">{t('podpage.net.perSec', lang)}</div>
      <MultiLineChart series={namedSeriesToSeries(series, '')} height={180} unit="bytes" zeroBase syncKey={`thanos-trend-${chart.cluster}-${chart.namespace}-${chart.pod}`}
        xRange={{ from: chart.fromNs / 1e9, to: chart.toNs / 1e9 }} onZoom={onZoom} onZoomReset={onZoomReset} />
    </div>
  );
}

export function AppCellText({ c }: { c: AppCell }) {
  return <span className={c.faint ? 'podst-faint' : undefined} title={c.tip}>{c.text}</span>;
}

/** Yeri bilinmeyen pod'un servisleri: uygulamanın ölçtükleri ve trace'leri. */
export function PodAppServices({ services, state, range, tracesHref }: { services: readonly HostAppService[]; state: AppReadState; range: TimeRange; tracesHref: (service: string) => string }) {
  const lang = useLang();
  const columns: ColumnDef<HostAppService>[] = [
    { id: 'service', label: t('podpage.path.service', lang), flex: true, minWidth: 180, sortValue: r => r.service, naturalDir: 'asc' },
    { id: 'cpu', label: t('podpage.app.colCpu', lang), width: 200, numeric: true, sortValue: r => appCpuCell(r, state, lang).sort },
    { id: 'mem', label: t('podpage.app.colMem', lang), width: 200, numeric: true, sortValue: r => appMemCell(r, state, lang).sort },
    { id: 'traces', label: t('podpage.svc.traces', lang), width: 110, keepWidth: true },
  ];
  return (
    <DataTable<HostAppService> storageKey="pod-app-services" columns={columns} rows={[...services]} getRowKey={r => r.service}
      sort={{ initial: { id: 'cpu', dir: 'desc' } }} ariaLabel={tf('podpage.svc.title', lang, { n: services.length })}
      state={{ kind: 'empty', message: t('podpage.app.noneToo', lang) }}
      renderCell={(r, c) => {
        switch (c.id) {
          case 'service': return <EntityLink to={{ kind: 'service', name: r.service, opts: { range } }}>{r.service}</EntityLink>;
          case 'cpu': return <AppCellText c={appCpuCell(r, state, lang)} />;
          case 'mem': return <AppCellText c={appMemCell(r, state, lang)} />;
          default: return <Link to={tracesHref(r.service)}>{t('podpage.svc.open', lang)}</Link>;
        }
      }} />
  );
}
