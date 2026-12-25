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
import { Card } from './frame';
import type { TrioNav } from './nav';
import { PodTable } from './tables';
import { useS } from './i18n';

const hostRec = (h: string) => ({ type: 'host' as const, id: `host:${h}`, name: h, clusterId: '(host)' });
export const hostPageHref = (h: string, range: TimeRange) => entityHref(hostRec(h), { range });

/** Trace'siz serviste yazılan host adı tavanı; fazlası sayıyla. */
const HOST_NAMES_CAP = 30;

export function ServicePodsCard({ nav, rows, hosts, pending, error, scoped, range, nowMs }: {
  nav: TrioNav; rows: PodRowT[]; hosts: { names: string[]; isPending: boolean };
  pending: boolean; error: boolean; /** pod / endpoint çipi seçili: host adları listesi çizilmez */ scoped: boolean; range: TimeRange; nowMs: number;
}) {
  const s = useS();
  // Varlık katmanı kapalıyken uç 404 döner: bu okuma hatası değil, veri yok.
  const layer = useEntityEnabled(error);
  const unread = error && layer.enabled;
  const mode = hostStackMode(rows.map(r => r.name), hosts.names);
  const hostSet = new Set(hosts.names);
  const title = s(unread ? 'card.pods' : mode === 'host' ? 'card.hosts' : mode === 'mixed' ? 'card.podsHosts' : 'card.pods');
  if (!scoped && !pending && !error && rows.length === 0 && hosts.names.length > 0) return (
    <Card title={title} count={hosts.names.length} right={<Link to={nav.href({ tab: 'altyapi', panel: '' })}>{s('card.hostInfra')}</Link>}>
      <div className="trio-links">
        {hosts.names.slice(0, HOST_NAMES_CAP).map(h => <EntityLink key={h} to={{ kind: 'record', rec: hostRec(h), opts: { range } }} className="mono">{h}</EntityLink>)}
        {hosts.names.length > HOST_NAMES_CAP && <span className="trio-faint">+{hosts.names.length - HOST_NAMES_CAP}</span>}
      </div>
    </Card>
  );
  const loading = pending || layer.loading || (!scoped && rows.length === 0 && hosts.isPending);
  return (
    <Card title={title} count={loading || unread ? null : rows.length}>
      <PodTable rows={rows} storageKey="trio-pods" nowMs={nowMs} of={unread ? 'k8s' : mode}
        ctx={{
          hrefOf: r => hostSet.has(r.name) ? hostPageHref(r.name, range) : nav.hopHref('pod', r.id),
          isOpen: r => nav.state.panel === `pod:${r.id}`,
          onOpen: r => nav.go(nav.href({ panel: `pod:${r.id}` }), true), ariaLabel: title, range: nav.keep.range,
          state: loading ? { kind: 'loading' } : unread ? { kind: 'error', message: s('e.unread') } : { kind: 'empty', message: s('card.podsEmpty') },
        }} />
    </Card>
  );
}
