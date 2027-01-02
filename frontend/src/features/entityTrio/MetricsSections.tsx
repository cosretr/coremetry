// entityTrio/MetricsSections — Metrics sekmesinin iki düzeninde de (klasik ServiceMetricsBody ve
// Windows ServiceWindowsMetrics) aynı olan bölümler: veritabanı ifadeleri, kapanır bölümler ve
// açık / kapalı durumu.
import { lazy, Suspense, useEffect, useMemo, useState } from 'react';
import { Link, useSearchParams } from 'react-router';
import { t, useLang, useT } from '@/lib/i18n';
import { useUrlEnv } from '@/lib/useUrlEnv';
import { STORAGE_KEYS, getRaw, setRaw } from '@/lib/storage';
import { Spinner } from '@/components/Spinner';
import { LazyMount } from '@/components/LazyMount';
import { CollapsedSection } from '@/components/coremetry/CollapsedSection';
import { ClusterModeToggle } from '@/components/ClusterModeToggle';
import { DBQueriesPanel } from '@/components/DBQueriesPanel';
import { DeployHistoryPanel } from '@/components/DeployHistoryPanel';
import { DetailsEndpointsSection, useEndpointsHeadParts } from '@/pages/service/DetailsEndpointsSection';
import { DetailsDeploysSummary } from '@/pages/service/DetailsDeploysSummary';
import { ENDPOINTS_SUMMARY_KEY, parseOpenSections, serializeOpenSections, sectionForHash, type CollapsibleSection } from '@/pages/service/detailsSummaries';
import type { TimeRange } from '@/lib/types';
import { Card } from './frame';

const ServiceCosreNotes = lazy(() => import('@/pages/service/ServiceCosreNotes'));

type SectionState<T extends string> = (id: T) => { open: boolean; onOpenChange: (v: boolean) => void };

/** Kapanır bölümlerin açık hâli tarayıcıda kalıcı (svcDetailsOpen); #deploys / #dtl-* çapası kapalı
 *  bölümü açar ve oraya kaydırır (/deploys "history →" bağlantısı, CoSRE hedefleri). `ids` modül sabiti. */
export function useDetailSections<T extends string>(ids: readonly T[]): SectionState<T> {
  const [openSections, setOpenSections] = useState<Set<T>>(() => parseOpenSections(getRaw(STORAGE_KEYS.svcDetailsOpen), ids));
  const [hashSection, setHashSection] = useState<T | null>(null);
  useEffect(() => {
    const go = () => {
      const id = window.location.hash.replace(/^#/, '');
      if (!id) return;
      const hs = sectionForHash(window.location.hash, ids);
      if (hs) setHashSection(hs);
      requestAnimationFrame(() => requestAnimationFrame(() => { document.getElementById(id)?.scrollIntoView({ behavior: 'smooth', block: 'start' }); }));
    };
    go();
    window.addEventListener('hashchange', go);
    return () => window.removeEventListener('hashchange', go);
  }, [ids]);
  return id => ({
    open: openSections.has(id) || hashSection === id,
    onOpenChange: v => {
      const n = new Set(openSections);
      if (v) n.add(id); else n.delete(id);
      setOpenSections(n);
      setRaw(STORAGE_KEYS.svcDetailsOpen, serializeOpenSections(n, ids));
      if (!v && hashSection === id) setHashSection(null);
    },
  });
}

/** Veritabanı ifadeleri. ?dbmode=cluster klasik Service.tsx ile aynı (replace, yabancı parametre korunur). */
export function DbStatements({ service, range, from, to, cluster, title, note }: {
  service: string; range: TimeRange; from: number; to: number; cluster: string; title: string; note?: React.ReactNode;
}) {
  const tr = useT();
  const [env] = useUrlEnv();
  const [sp, setSp] = useSearchParams();
  const byCluster = sp.get('dbmode') === 'cluster';
  const setByCluster = (on: boolean) => setSp(prev => { const n = new URLSearchParams(prev); if (on) n.set('dbmode', 'cluster'); else n.delete('dbmode'); return n; }, { replace: true });
  return (
    <Card id="dtl-db" title={title}
        badges={cluster ? <span className="badge b-info mono">cluster: {cluster}</span> : <ClusterModeToggle value={byCluster} onChange={setByCluster} label={title} />}
        right={<Link to="/databases/slow-queries">{tr('stmt.allStatements')} →</Link>}>
      {note}
      <LazyMount minHeight={300} freezeOffscreen>
        <DBQueriesPanel service={service} from={from} to={to} cluster={cluster} env={env} byCluster={byCluster && !cluster} range={range} defaultOpen />
      </LazyMount>
    </Card>
  );
}

/** Endpoint ayrıntısı, rollout'lar (#deploys) ve CoSRE notları: kapalı gelir, gövde açılınca okunur. */
export function ClosedDetailSections({ service, range, from, to, cluster, onZoom, sec, titles, rolloutsFirst }: {
  service: string; range: TimeRange; from: number; to: number; cluster: string;
  onZoom: (a: number, b: number) => void;
  sec: SectionState<CollapsibleSection>;
  titles: { endpoints: string; rollouts: string; notes: string };
  rolloutsFirst?: boolean;
}) {
  const lang = useLang();
  const [env] = useUrlEnv();
  const rangeNs = useMemo(() => ({ from, to }), [from, to]);
  const epHead = useEndpointsHeadParts({ service, range });
  const endpoints = (
    <CollapsedSection key="ep" id="dtl-endpoints" title={titles.endpoints} summary={t(ENDPOINTS_SUMMARY_KEY, lang)}
      source={epHead.source} badges={epHead.badges} meta={epHead.meta} actions={epHead.actions} {...sec('dtl-endpoints')}>
      <DetailsEndpointsSection service={service} range={range} rangeNs={rangeNs} env={env} />
    </CollapsedSection>
  );
  const rollouts = (
    <CollapsedSection key="ro" id="dtl-runtime" title={titles.rollouts} summary={<DetailsDeploysSummary service={service} />} {...sec('dtl-runtime')}>
      <div id="deploys"><LazyMount minHeight={160} freezeOffscreen>
        <DeployHistoryPanel service={service} cluster={cluster} range={range} onZoomWindow={tNs => onZoom(tNs / 1e9 - 1800, tNs / 1e9 + 1800)} />
      </LazyMount></div>
    </CollapsedSection>
  );
  return (
    <>
      {rolloutsFirst ? [rollouts, endpoints] : [endpoints, rollouts]}
      <CollapsedSection id="dtl-cosre-notes" title={titles.notes} {...sec('dtl-cosre-notes')}>
        <Suspense fallback={<Spinner />}><ServiceCosreNotes service={service} /></Suspense>
      </CollapsedSection>
    </>
  );
}
