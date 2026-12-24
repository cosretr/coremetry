// v0.10.2691 — /clusters genel görünümü: bütün cluster'larda namespace araması.
// Sunucu entity canlı dizininden okur (Thanos sorgusu yok); staleTime = sunucu TTL'i.
import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { LIVE_META } from '@/lib/autoRefresh';

export function useClusterNamespaceSearch(q: string) {
  return useQuery({
    queryKey: ['cluster-namespace-search', q],
    queryFn: ({ signal }) => api.clusterNamespaceSearch(q, signal),
    placeholderData: keepPreviousData,
    staleTime: 30_000,
    retry: 1,
    enabled: q !== '',
    meta: LIVE_META,
  });
}
