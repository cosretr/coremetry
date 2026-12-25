// PodUnplacedHost — adı bir pod'a ait host'un sayfası. Yeri biliniyorsa /pod'a
// bağlantı; bilinmiyorsa bunu söyler ve uygulamanın kendi CPU / belleğini çizer
// (pod sayfasıyla aynı PodAppUsage). Host'un bugünkü görünümü altta kapalı durur.
import '@/styles/podStory.css';
import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { t, tf, useLang } from '@/lib/i18n';
import type { HostPlace, TimeRange } from '@/lib/types';
import { tracesPivotHref } from '@/lib/pivotHref';
import { encodeRange } from '@/lib/urlState';
import { SectionHead } from '@/components/coremetry/SectionHead';
import { CollapsedSection } from '@/components/coremetry/CollapsedSection';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';
import { HostServerView, type HostServerViewProps } from '@/components/coremetry/host/HostServerView';
import { PodLeadCard, PodTiles } from './PodHeader';
import { PodAppServices, PodAppUsage } from './PodUsage';
import { useAppReading } from './usePodStory';
import { appLead, appTiles, type AppReadState, type PodLead } from './podStory';

/** Bu ad bir pod mu, hangi cluster'da (GET /api/hosts/place). */
export function useHostPlace(name: string, toNs: number) {
  const to = Math.floor(toNs / 60e9) * 60e9;
  return useQuery({
    queryKey: ['host-place', name, to],
    queryFn: ({ signal }) => api.hostPlace(name, to, signal),
    staleTime: 60_000, retry: 1, enabled: !!name,
  });
}

/** Host sayfasının gövdesi: sunucu → bugünkü görünüm; pod → yukarıdaki iki hâl. */
export function HostOrPodView(p: HostServerViewProps) {
  const lang = useLang();
  const placeQ = useHostPlace(p.name, p.windowNs.to);
  const place = placeQ.data;
  if (place?.pod) {
    const { cluster, clusterId, namespace, name } = place.pod;
    return (
      <>
        <div className="podst-unplaced">
          <PodLeadCard lead={{ bold: t('podpage.unplaced.known', lang), tail: '' }}
            after={<EntityLink to={{ kind: 'pod', ref: { pod: name, cluster: cluster || clusterId, namespace, range: encodeRange(p.range) } }} className="mono">{name}</EntityLink>} />
        </div>
        <HostServerView {...p} podSaid />
      </>
    );
  }
  if (place && (place.matches > 0 || place.reported)) return <UnplacedPod {...p} place={place} />;
  return <HostServerView {...p} />;
}

function UnplacedPod({ place, ...p }: HostServerViewProps & { place: HostPlace }) {
  const lang = useLang();
  const { name, range, windowNs, onZoom, onZoomReset } = p;
  const [open, setOpen] = useState(false);
  const [mountMs] = useState(() => Date.now());
  const nowMs = Math.max(mountMs, windowNs.to / 1e6);
  const appQ = useAppReading(name, windowNs.to);
  const services = appQ.data?.services ?? [];
  const st: AppReadState = { pending: appQ.isPending, failed: appQ.isError, nowMs };
  return (
    <>
      <div className="podst-unplaced" data-testid="host-unplaced-pod">
        <h1 className="mono podst-name">{name}</h1>
        <PodLeadCard lead={unplacedLead(place, { ...st, services: appQ.data?.services }, lang)} />
        <PodTiles tiles={appTiles(services, st, lang)} />
        <section className="podst-card">
          <SectionHead title={t('podpage.app.title', lang)} />
          <PodAppUsage pod={name} fromNs={windowNs.from} toNs={windowNs.to} services={services} nowMs={nowMs} onZoom={onZoom} onZoomReset={onZoomReset} />
        </section>
        {services.length > 0 && (
          <section className="podst-card">
            <SectionHead title={tf('podpage.svc.title', lang, { n: services.length })} />
            <PodAppServices services={services} state={st} tracesHref={s => podHostTraces(s, name, range)} />
          </section>
        )}
      </div>
      <section className="podst-card">
        <CollapsedSection id="host-today" title={t('podpage.unplaced.today', lang)} summary={t('podpage.unplaced.todaySum', lang)} open={open} onOpenChange={setOpen}>
          <HostServerView {...p} podSaid />
        </CollapsedSection>
      </section>
    </>
  );
}

const podHostTraces = (service: string, host: string, range: TimeRange) =>
  tracesPivotHref({ window: range, service, filters: JSON.stringify([{ k: 'host.name', op: '=', v: [host] }]) });

function unplacedLead(place: HostPlace, a: AppReadState & { services: Parameters<typeof appLead>[0]['services'] }, lang: 'tr' | 'en'): PodLead {
  const bold = place.matches > 1 ? tf('podpage.unplaced.many', lang, { n: place.matches }) : t('podpage.unplaced.title', lang);
  if (a.pending) return { bold, tail: `. ${t('podpage.unplaced.reading', lang)}` };
  const app = appLead({ services: a.services, failed: a.failed, source: 'noCluster', nodeKnown: false, nowMs: a.nowMs }, lang);
  const more = a.failed ? t('podpage.app.failedToo', lang) : a.services?.length ? t('podpage.app.missingNode', lang) : t('podpage.app.noneToo', lang);
  return { bold, tail: `. ${app.bold}. ${more}` };
}
