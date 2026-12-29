// entityTrio/metricsLayout — servis Metrics sekmesinin düzeni (mockup
// docs/frontend/mockups/windows-servis-metrikleri.html). Windows düzeni yalnız BÜTÜN örnekleri
// Windows sunucusu olan serviste; Kubernetes, Linux ve pod'u da olan karma servis klasik düzende.
import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { hostStackMode } from './hostStack';

export type MetricsLayout = 'classic' | 'windows' | 'pending';

export interface LayoutInput {
  /** Entity host'ları; undefined = okunuyor. Okunamayan liste boş gelir. */
  hosts: readonly string[] | undefined;
  /** Örnek adları; undefined = okunuyor, null = okunamadı (karma servis ayırt edilemez). */
  instances: readonly string[] | undefined | null;
  /** Servisin bildirdiği os.type; undefined = okunuyor, '' = bildirmiyor. */
  os: string | undefined;
  /** os.type yoksa ilk sunucunun türü (/api/hosts/stack kind); undefined = okunuyor. */
  hostKind: string | undefined;
}

/** SAF: 'pending' yalnız Windows ihtimali varken; öteki servisler bugünkü gibi beklemeden çizilir. */
export function metricsLayout({ hosts, instances, os, hostKind }: LayoutInput): MetricsLayout {
  if (os && os.toLowerCase() !== 'windows') return 'classic';
  if (!hosts) return os ? 'pending' : 'classic';
  if (hosts.length === 0 || instances === null) return 'classic';
  if (!instances || os === undefined) return 'pending';
  if (hostStackMode(instances, hosts) !== 'host') return 'classic';
  if (os) return 'windows';
  return hostKind === undefined ? 'pending' : hostKind ? 'windows' : 'classic';
}

/** Karar + aralık değişince eski kararı tutma: yeniden okurken sekme gövdesi sökülmez. */
export function useMetricsLayout({ from, to, active, ...i }: Omit<LayoutInput, 'hostKind'> & { from: number; to: number; active: boolean }): MetricsLayout {
  const probe = active && i.os === '' && !!i.hosts?.length && !!i.instances && hostStackMode(i.instances, i.hosts) === 'host';
  const host = i.hosts?.[0] ?? '';
  // Sayfanın IIS / sunucu bölümleriyle aynı anahtar: Windows'ta ek istek değildir.
  const q = useQuery({ queryKey: ['host-stack', host, from, to], queryFn: () => api.hostStack(host, from, to), staleTime: 60_000, enabled: probe });
  const now = metricsLayout({ ...i, hostKind: q.isError ? '' : q.data?.kind });
  const [settled, setSettled] = useState<MetricsLayout>('pending');
  if (now !== 'pending' && now !== settled) setSettled(now);
  return now === 'pending' ? settled : now;
}
