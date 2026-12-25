// entityTrio/ServicePodsCard — Genel sekmesinin pod kartı. K8s dışı serviste
// (hostStack.ts, varlık modeli) satır host'tur: başlık "Host'lar", ad host
// sayfasını açar; karışık serviste ikisi de. Host'lu serviste trace yoksa boş
// tablo yerine varlık modelindeki host adları yazılır.
import { Link } from 'react-router';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';
import { useEntityEnabled } from '@/lib/queries';
import { entityHref } from '@/lib/entityHref';
import type { TimeRange } from '@/lib/types';
import type { PodRowT } from './columns';
import { hostStackMode } from './hostStack';
import { useClusterRef, type ClusterRef } from './data';
import { parsePodId } from './model';
import { ScopeNote } from '@/pages/service/ScopeNote';
import { Card } from './frame';
import type { TrioNav } from './nav';
import { PodTable } from './tables';
import { useS } from './i18n';

const hostRec = (h: string) => ({ type: 'host' as const, id: `host:${h}`, name: h, clusterId: '(host)' });
export const hostPageHref = (h: string, range: TimeRange) => entityHref(hostRec(h), { range });

/** SAF — satırlar seçili cluster'a süzülür: span cluster değeri ya da (bir kayıt birden
 *  çok değer taşıyabilir) varlık cluster kimliği tutan satır kalır. */
export function podsInCluster(rows: PodRowT[], cluster: string, ref: Pick<ClusterRef, 'id' | 'span'>): PodRowT[] {
  if (!cluster) return rows;
  return rows.filter(r => r.cluster === cluster || r.cluster === ref.span || (!!ref.id && parsePodId(r.id)?.cluster === ref.id));
}

/** Trace'siz serviste yazılan host adı tavanı; fazlası sayıyla. */
const HOST_NAMES_CAP = 30;

export function ServicePodsCard({ nav, rows: allRows, hosts, pending, error, scoped, cluster, unappliedEnv, range, nowMs }: {
  nav: TrioNav; rows: PodRowT[]; hosts: { names: string[]; isPending: boolean };
  pending: boolean; error: boolean; /** pod / endpoint çipi seçili: host adları listesi çizilmez */ scoped: boolean;
  /** ?cluster= kapsamı: satırlar buna süzülür. */ cluster: string; /** Uygulanamayan ortam süzgeci (entity_seen_5m ortam taşımaz) */ unappliedEnv: string; range: TimeRange; nowMs: number;
}) {
  const s = useS();
  const ref = useClusterRef(cluster);
  const rows = podsInCluster(allRows, cluster, ref);
  // Varlık katmanı kapalıyken uç 404 döner: bu okuma hatası değil, veri yok.
  const layer = useEntityEnabled(error);
  const unread = error && layer.enabled;
  const mode = hostStackMode((rows.length ? rows : allRows).map(r => r.name), hosts.names);
  const hostSet = new Set(hosts.names);
  const title = s(unread ? 'card.pods' : mode === 'host' ? 'card.hosts' : mode === 'mixed' ? 'card.podsHosts' : 'card.pods');
  // i18n-exempt: kod (koşullu ifade), kullanıcı metni değil
  if (!scoped && !pending && !error && allRows.length === 0 && hosts.names.length > 0) return (
    <Card title={title} count={hosts.names.length} right={<><ScopeNote env={unappliedEnv} cluster={cluster} /> <Link to={nav.href({ tab: 'altyapi', panel: '' })}>{s('card.hostInfra')}</Link></>}>
      <div className="trio-links">
        {hosts.names.slice(0, HOST_NAMES_CAP).map(h => <EntityLink key={h} to={{ kind: 'record', rec: hostRec(h), opts: { range } }} className="mono">{h}</EntityLink>)}
        {hosts.names.length > HOST_NAMES_CAP && <span className="trio-faint">+{hosts.names.length - HOST_NAMES_CAP}</span>}
      </div>
    </Card>
  );
  const loading = pending || layer.loading || (!!cluster && ref.loading) || (!scoped && allRows.length === 0 && hosts.isPending);
  return (
    <Card title={title} count={loading || unread ? null : rows.length} right={unappliedEnv && <ScopeNote env={unappliedEnv} />}>
      <PodTable rows={rows} storageKey="trio-pods" nowMs={nowMs} of={unread ? 'k8s' : mode}
        ctx={{
          hrefOf: r => hostSet.has(r.name) ? hostPageHref(r.name, range) : nav.hopHref('pod', r.id),
          isOpen: r => nav.state.panel === `pod:${r.id}`,
          onOpen: r => nav.go(nav.href({ panel: `pod:${r.id}` }), true), ariaLabel: title, range: nav.keep.range,
          state: loading ? { kind: 'loading' } : unread ? { kind: 'error', message: s('e.unread') } : { kind: 'empty', message: s(allRows.length ? 'card.podsEmptyCluster' : 'card.podsEmpty') },
        }} />
    </Card>
  );
}
