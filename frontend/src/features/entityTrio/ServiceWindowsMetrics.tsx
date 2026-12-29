// entityTrio/ServiceWindowsMetrics — bütün örnekleri Windows sunucusu olan servisin Metrics sekmesi
// (onaylı mockup docs/frontend/mockups/windows-servis-metrikleri.html): sunucu seçici → site → IIS →
// runtime → sunucu → veritabanı → kapalı bölümler. Klasik gövdeden farkı yalnız sıra, IIS / sunucu
// bölümleri ve "Cluster'lar" bölümünün olmaması; öteki bölümler aynı bileşenler.
import { lazy, Suspense, useMemo, type ReactNode } from 'react';
import { useQueries, useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { t, useLang } from '@/lib/i18n';
import { useUrlParams } from '@/lib/urlSchema';
import { Spinner } from '@/components/Spinner';
import { LazyMount } from '@/components/LazyMount';
import { CollapsedSection } from '@/components/coremetry/CollapsedSection';
import { SectionHead } from '@/components/coremetry/SectionHead';
import type { ChartFrame } from '@/components/coremetry/host/HostPageParts';
import { SectionNote, ServerFilter, ServiceIISSection, ServiceServersSection } from '@/components/coremetry/host/WindowsServiceSections';
import { DetailsPropsStrip } from '@/pages/service/DetailsPropsStrip';
import { DetailsMetricsSection, useDetailsMetricPanels } from '@/pages/service/DetailsMetricsSection';
import { WINDOWS_SECTIONS } from '@/pages/service/detailsSummaries';
import { SERVER_URL } from '@/pages/service/serverPick';
import { eventMarks, incidentLine } from '@/pages/service/windowsEvents';
import { hostWindowClipped, serviceIIS, shownServers } from '@/pages/service/windowsMetrics';
import type { ChartTimeRegion } from '@/lib/chart/overlays';
import type { TimeRange } from '@/lib/types';
import { WindowsEventsSection } from '@/components/coremetry/host/WindowsEventsSection';
import { Card } from './frame';
import { useS } from './i18n';
import { ClosedDetailSections, DbStatements, useDetailSections } from './MetricsSections';

const ServiceRuntimeSection = lazy(() => import('@/pages/service/ServiceRuntimeSection'));

export default function ServiceWindowsMetrics({ service, hosts, site, range, from, to, cluster, syncKey, onZoom, onZoomReset }: {
  service: string;
  hosts: readonly string[];
  /** RED grafikleri (RedMetricPanels), çağıranın kapsamıyla. */
  site: (marks: ChartTimeRegion[]) => ReactNode;
  range: TimeRange; from: number; to: number; cluster: string;
  /** `site` grafikleriyle ortak imleç. */
  syncKey: string;
  onZoom: (a: number, b: number) => void; onZoomReset: () => void;
}) {
  const s = useS();
  const lang = useLang();
  const tr = (key: string) => t(`svcwin.${key}`, lang);
  const [{ server }, setUrl] = useUrlParams(SERVER_URL);
  const { selected, shown } = useMemo(() => shownServers(hosts, server), [hosts, server]);
  const windowNs = useMemo(() => ({ from, to }), [from, to]);
  const clipped = hostWindowClipped(windowNs);
  const datas = useQueries({
    queries: shown.map(h => ({ queryKey: ['host-stack', h, from, to], queryFn: () => api.hostStack(h, from, to), staleTime: 60_000, retry: 1 })),
    combine: qs => qs.map(q => (q.isError ? null : q.data)),
  });
  const stacks = useMemo(() => shown.map((host, i) => ({ host, data: datas[i] })), [shown, datas]);
  const iis = useMemo(() => serviceIIS(service, stacks, to), [service, stacks, to]);
  const iisPending = stacks.some(x => x.data === undefined) && !iis?.pools.length;
  // Havuz adları bilinmeden sorulmaz: 1000 / 1026 olayı havuzuna onlarla bağlanır.
  const pools = useMemo(() => [...new Set(iis?.pools.map(p => p.pool.name) ?? [])].sort(), [iis]);
  const ev = useQuery({
    queryKey: ['windows-events', service, shown, pools, from, to], enabled: shown.length > 0 && !stacks.some(x => x.data === undefined),
    queryFn: ({ signal }) => api.windowsEvents({ hosts: shown, pools, service, from, to }, signal), staleTime: 60_000, retry: 1,
  });
  const events = ev.data?.events;
  const marks = useMemo(() => eventMarks(events ?? []), [events]);
  const line = useMemo(() => incidentLine(events ?? [], lang), [events, lang]);
  const frame: ChartFrame = useMemo(() => ({ xRange: { from: from / 1e9, to: to / 1e9 }, syncKey, onZoom, onZoomReset, regions: marks }), [from, to, syncKey, onZoom, onZoomReset, marks]);
  const { panels } = useDetailsMetricPanels(service, true);
  const sec = useDetailSections(WINDOWS_SECTIONS);
  // Süreç, runtime ve span verisi sunucuya süzülemiyor: seçim varken bölüm bunu söyler.
  const note = selected ? <SectionNote>{tr('notFiltered')}</SectionNote> : null;
  return (
    <>
      {line && (
        <p data-testid="svcwin-incident" className="mt-0 mb-3 text-[length:var(--fs-lg)]">
          <strong className="text-(--err)">{line}</strong>{' '}<a href="#svc-events">{tr('ev.see')}</a>
        </p>
      )}
      {hosts.length > 1 && <ServerFilter hosts={hosts} value={selected} onChange={h => setUrl({ server: h })} />}
      <section className="trio-card">
        <SectionHead id="svc-site" title={tr(iis?.pools.length || iis?.connections.length ? 'site' : 'requests')} />
        {note}
        {site(marks)}
      </section>
      {(iisPending || iis) && <ServiceIISSection iis={iisPending ? undefined : iis ?? undefined} frame={frame} clipped={clipped} />}
      <WindowsEventsSection service={service} range={range} data={ev.isError ? null : ev.data} />
      <Card title={s('card.runtimeSec')}>
        {note}
        <Suspense fallback={<Spinner />}><ServiceRuntimeSection service={service} range={range} onZoom={onZoom} onZoomReset={onZoomReset} /></Suspense>
      </Card>
      <ServiceServersSection stacks={stacks} frame={frame} range={range} windowNs={windowNs} clipped={clipped} />
      <DbStatements service={service} range={range} from={from} to={to} cluster={cluster} title={tr('db')} note={note} />
      <section className="trio-card">
        {note}
        <CollapsedSection id="dtl-props" title={s('card.props')} summary={tr('propsSum')} {...sec('dtl-props')}>
          <DetailsPropsStrip service={service} range={range} />
        </CollapsedSection>
        {panels.length > 0 && (
          <CollapsedSection id="dtl-metrics" title={s('card.appMetrics')} summary={tr('appSum')} {...sec('dtl-metrics')}>
            <LazyMount minHeight={240}><DetailsMetricsSection service={service} rangeNs={windowNs} onZoom={onZoom} onZoomReset={onZoomReset} /></LazyMount>
          </CollapsedSection>
        )}
        <ClosedDetailSections service={service} range={range} from={from} to={to} cluster={cluster} onZoom={onZoom} sec={sec}
          titles={{ endpoints: tr('endpoints'), rollouts: tr('rollouts'), notes: s('card.cosreNotes') }} />
      </section>
    </>
  );
}
