// entityTrio — servis · endpoint · pod sayfalarının YENİ GÖRÜNÜMÜ (tembel parça).
// v0.10.2498: klasik rotalarda (/service, /endpoint, /pod) EntityViewGate çizer;
// kurulum anahtarı system_settings ui.entityView (varsayılan kapalı) + tarayıcı
// tercihi (lib/entityView). Görsel şartname docs/frontend/mockups/entity-trio.html;
// klasik sayfayla işlev eşlemesi docs/frontend/entity-trio-parity.md.
import '@/styles/entityTrio.css';
import { Topbar } from '@/components/Topbar';
import { PageShell } from '@/components/coremetry/PageShell';
import { Empty } from '@/components/Spinner';
import { useT } from '@/lib/i18n';
import { useTrioNav } from './nav';
import PodPage from './PodPage';
import EndpointPage from './EndpointPage';
import ServicePage from './ServicePage';
import { useS } from './i18n';
import type { Kind } from './model';

const PAGE_KEY: Record<Kind, string> = { service: 'page.service', endpoint: 'page.endpoint', pod: 'page.pod' };

export default function EntityTrioPage({ kind }: { kind: Kind }) {
  const nav = useTrioNav(kind);
  const s = useS();
  const tn = useT();
  // key: varlık değişince sayfa durumu (yerel arama metni vb.) sıfırlanır.
  const k = nav ? `${nav.state.kind}:${nav.state.id}` : '';
  if (nav?.state.kind === 'pod') return <PodPage key={k} nav={nav} />;
  if (nav?.state.kind === 'endpoint') return <EndpointPage key={k} nav={nav} />;
  if (nav?.state.kind === 'service') return <ServicePage key={k} nav={nav} />;
  return (
    <>
      <Topbar title={tn(PAGE_KEY[kind])} />
      <PageShell><Empty icon="—" title={s('notFound')}>{s('notFoundBody')}</Empty></PageShell>
    </>
  );
}
