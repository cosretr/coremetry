// usePodCharts — pod grafiklerinin ek okumaları (v0.10.2696). CPU ve belleğin isteğinden AYRI: biri
// yavaşlasa ya da düşse de ana grafik çizilir. Aynı anahtarı isteyen kartlar tek isteği paylaşır.
import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import type { ClusterPodDetail } from '@/lib/types';
import { seriesColorsFor } from '@/lib/chartFmt';
import { useThemeTick } from '@/lib/useThemeTick';

export interface PodChartArgs { cluster: string; namespace: string; pod: string; fromNs: number; toNs: number }

export function usePodResources(a: PodChartArgs) {
  return useQuery({
    queryKey: ['cluster-pod-resources', a.cluster, a.namespace, a.pod, a.fromNs, a.toNs],
    queryFn: ({ signal }) => api.clusterPodResources(a.cluster, a.namespace, a.pod, a.fromNs, a.toNs, signal),
    staleTime: 60_000, retry: 1, enabled: !!a.cluster && !!a.namespace && !!a.pod,
  });
}

/** CPU toplamı + bellek (pods/detail). Kopyalanır sorgu kartı enabled=false ile okur: istek atmaz, grafiğin
 *  çizdiği cevabı paylaşır. */
export function usePodDetail(a: PodChartArgs, restarts: boolean, enabled: boolean) {
  const key = ['cluster-pod-detail', a.cluster, a.namespace, a.pod, a.fromNs, a.toNs];
  return useQuery({
    queryKey: [...key, restarts],
    // Okunamayan restart işaretleri sunucu önbelleğinde kalır: yeniden denemede atlanır.
    queryFn: ({ client, queryKey }) => api.clusterPodDetail(a.cluster, a.namespace, a.pod, a.fromNs, a.toNs, restarts,
      ...(client.getQueryData<ClusterPodDetail>(queryKey)?.restartsFailed ? [true] : [])),
    staleTime: 60_000, enabled,
    // Yalnız yeniden başlama bayrağı değiştiyse (pod satırı sonradan geldi) çizgi durur.
    placeholderData: (prev, q) => (q && key.every((k, i) => q.queryKey[i] === k) ? prev : undefined),
  });
}

export function usePodThrottle(a: PodChartArgs) {
  return useQuery({
    queryKey: ['cluster-pod-throttle', a.cluster, a.namespace, a.pod, a.fromNs, a.toNs],
    queryFn: ({ signal }) => api.clusterPodThrottle(a.cluster, a.namespace, a.pod, a.fromNs, a.toNs, signal),
    staleTime: 60_000, retry: 1, enabled: !!a.cluster && !!a.namespace && !!a.pod,
  });
}

/** Container → renk; CPU ve kısıtlama grafiğinde aynı container aynı renkte. Toplam çizgisi nötr.
 *  Her çizimde yeniden kurulur (birkaç ad); useThemeTick tema değişince çizimi tetikler. */
export function useContainerColors(names: string[], totalLabel?: string) {
  useThemeTick();
  const m = seriesColorsFor(names);
  if (totalLabel) m.set(totalLabel, 'var(--text2)');
  return m;
}
