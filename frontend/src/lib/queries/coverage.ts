import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/api';
import type { CoverageSummaryQuery, CoverageWorkloadQuery } from '@/lib/types';

// coverage — kapsama haritası dilim 1 (docs/specs/coverage-map-spec.md):
// Clusters → Kapsama sekmesi. staleTime = sunucu serveCached TTL'i (5 dk);
// yalnız sekme açıkken (enabled). Yoklama yok: sayfa global refresh
// saatine bağlı.

const COVERAGE_TTL = 5 * 60_000;

export function useCoverageSummary(p: CoverageSummaryQuery, enabled = true) {
  return useQuery({
    queryKey: ['coverage-summary', p.cluster ?? '', p.namespace ?? '', p.groupBy ?? 'cluster', p.includeSystem ?? ''],
    queryFn: ({ signal }) => api.coverageSummary(p, signal),
    staleTime: COVERAGE_TTL,
    enabled,
  });
}

const workloadsKey = (p: CoverageWorkloadQuery) =>
  ['coverage-workloads', p.cluster ?? '', p.namespace ?? '', p.team ?? '', p.status ?? '', p.q ?? '', p.includeSystem ?? '', p.offset, p.limit];

export function useCoverageWorkloads(p: CoverageWorkloadQuery, enabled = true) {
  return useQuery({
    queryKey: workloadsKey(p),
    queryFn: ({ signal }) => api.coverageWorkloads(p, signal),
    placeholderData: keepPreviousData,
    staleTime: COVERAGE_TTL,
    enabled,
  });
}

/** "Yeniden denetle": sunucu önbelleğini atlar (refresh=1), sonucu aynı
 *  sorgunun önbelleğine yazar. Yalnız tıklamayla; yoklama değil. */
export function useCoverageRecheck(p: CoverageWorkloadQuery) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => api.coverageWorkloads(p, undefined, true),
    onSuccess: d => { qc.setQueryData(workloadsKey(p), d); },
  });
}
