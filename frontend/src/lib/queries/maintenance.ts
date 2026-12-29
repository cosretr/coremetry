import { useQuery } from '@tanstack/react-query';
import { api, type MaintenanceRecurrence } from '@/lib/api';

/** Tekrar kuralının sıradaki üç açılışı; ruleKey = kuralın JSON'u, '' ise istek yok. */
export function useMaintenancePreview(ruleKey: string) {
  return useQuery({
    queryKey: ['maintenance', 'preview', ruleKey],
    queryFn: ({ signal }) => api.previewMaintenanceWindow(JSON.parse(ruleKey) as MaintenanceRecurrence, signal),
    enabled: ruleKey !== '',
    staleTime: 60_000,
    retry: false,
    placeholderData: undefined, // başka kuralın açılışları gösterilmez
  });
}
