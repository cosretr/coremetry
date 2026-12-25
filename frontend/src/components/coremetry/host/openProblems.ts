// openProblems — sunucu ve node sayfasının açık problem okuması. "Okunamadı",
// "okunuyor" ve "yok" ayrı hâllerdir: sayfa bunları karıştırmaz.
import { useMemo } from 'react';
import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { LIVE_META } from '@/lib/autoRefresh';
import type { HostProblem } from '@/lib/types';
import { indexProblems, type ProblemIndex } from '@/pages/host/hostAttention';

export interface OpenProblems {
  state: 'loading' | 'failed' | 'ok';
  /** Pod ve servis başına (kural pages/host/hostAttention). */
  index: ProblemIndex<HostProblem>;
  /** Okunan açık problem sayısı. */
  read: number;
  /** Liste kesik: "yok" kesin değil. */
  truncated: boolean;
}

/** Açık problemler: Host'lar listesiyle AYNI ince okuma ve anahtar (GET /api/hosts/problems). */
export function useOpenProblems(enabled = true): OpenProblems {
  const q = useQuery({ queryKey: ['hosts-problems'], queryFn: () => api.hostProblems(), staleTime: 30_000, enabled, meta: LIVE_META });
  return useMemo(() => {
    if (q.data) return { state: 'ok', index: indexProblems(q.data.items), read: q.data.items.length, truncated: q.data.truncated };
    return { state: q.isError ? 'failed' : 'loading', index: indexProblems([]), read: 0, truncated: false };
  }, [q.data, q.isError]);
}
