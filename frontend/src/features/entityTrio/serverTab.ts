// entityTrio/serverTab — v0.10.2721 (H1): klasik servis sayfasının "Sunucu" sekmesi yeni
// görünümde. Kural klasikle aynı (serviceLanding.ts): sekme yalnız servis bir ajanlı
// sunucunun kendi servisiyse görünür; trace'i olmayan sunucu servisi bu sekmede açılır.
import { useMemo, useState } from 'react';
import { decideLanding, type LandingTab } from '@/pages/service/serviceLanding';
import { serviceHasNoTraces } from '@/pages/service/serviceNoTraces';
import { useServiceServers } from '@/lib/queries/services';
import type { Service, TimeRange } from '@/lib/types';
import type { TrioTab } from './model';
import type { TrioNav } from './nav';
import { failedBundleSections } from './failedSections';
import { isUnread } from '@/lib/unreadParts';

/** SAF: adresteki sekme + açılış kararı → çizilen sekme. Sunucusu olmayan serviste `server` Genel'e düşer. */
export function serverAwareTab(urlTab: TrioTab, hasTabParam: boolean, landing: LandingTab | null, isServer: boolean, pending: boolean): TrioTab {
  if (urlTab === 'sunucu') return isServer || pending ? 'sunucu' : 'genel';
  return !hasTabParam && landing === 'server' && isServer ? 'sunucu' : urlTab;
}

/** SAF: gezinmeye çizilen sekmeyi yazar. Açılış "Sunucu" iken Genel seçimi adrese `tab=overview`
 *  yazar (klasik setTab); çıplak adres yine sunucuya inerdi. */
export function withServerTab(nav: TrioNav, tab: TrioTab, landing: LandingTab | null): TrioNav {
  if (tab === nav.state.tab && landing !== 'server') return nav;
  return {
    ...nav,
    state: { ...nav.state, tab },
    href: patch => {
      const to = nav.href(patch);
      return landing === 'server' && patch.tab === 'genel' ? `${to}&tab=overview` : to;
    },
  };
}

interface BundleRead {
  data?: { service: Service | null; operations?: unknown[] | null; endpoints?: unknown[] | null; failed?: string[] };
  isPending: boolean; isError: boolean; isPlaceholderData: boolean;
}

export function useServerTab(nav: TrioNav, hasTabParam: boolean, range: TimeRange, bundle: BundleRead) {
  const q = useServiceServers(nav.state.id, range);
  const isServer = (q.data?.hosts.length ?? 0) > 0;
  // Eksik paket "trace yok" demek değildir: okunana kadar açılış kararı verilmez.
  const settled = !!bundle.data && !bundle.isPlaceholderData && !failedBundleSections(bundle).length;
  // Sayfa servis başına yeniden kurulur (index.tsx key): karar bir kez verilir, aralıkla kaymaz.
  const [landing, setLanding] = useState<LandingTab | null>(null);
  if (landing == null) {
    const decided = decideLanding({
      settled,
      noTraces: serviceHasNoTraces({ loading: bundle.isPending, bundleErr: settled ? null : 'error',
        info: bundle.data?.service ?? null, operations: bundle.data?.operations ?? [], endpoints: bundle.data?.endpoints ?? [] }),
      serversPending: q.isPending, isServer,
    });
    if (decided) setLanding(decided);
  }
  const tab = serverAwareTab(nav.state.tab, hasTabParam, landing, isServer, q.isPending);
  return {
    nav: useMemo(() => withServerTab(nav, tab, landing), [nav, tab, landing]),
    servers: q.data,
    /** Sunucu listesi okunamadı: sekmenin yokluğu "sunucusu yok" demek değil. */
    failed: isUnread(q), refetch: q.refetch,
    /** Sekme şeridinde "Sunucu" var mı. */
    show: isServer || tab === 'sunucu',
    /** Sunucu servisi, açılış sekmesi henüz belli değil: Genel'in okumaları boşuna başlamasın. */
    held: !hasTabParam && landing == null && isServer && bundle.isPending,
  };
}
