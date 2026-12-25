// openProblems — sunucu ve node sayfasının açık problem okuması. "Okunamadı",
// "okunuyor" ve "yok" ayrı hâllerdir: sayfa bunları karıştırmaz.
import { useMemo } from 'react';
import { useProblems } from '@/lib/queries';
import type { Problem } from '@/lib/types';
import { indexProblems, type ProblemIndex } from '@/pages/host/hostAttention';

const PROBLEMS_READ = 500;

export interface OpenProblems {
  state: 'loading' | 'failed' | 'ok';
  /** Pod ve servis başına (kural pages/host/hostAttention). */
  index: ProblemIndex<Problem>;
  /** Okunan açık problem sayısı. */
  read: number;
  /** Liste kesik: "yok" kesin değil. */
  truncated: boolean;
}

/** Açık problemler (paylaşılan sorgu, 30 sn; gizli sekmede durur). */
export function useOpenProblems(enabled = true): OpenProblems {
  const q = useProblems({ status: 'open', limit: PROBLEMS_READ }, { enabled });
  return useMemo(() => {
    if (q.data) return { state: 'ok', index: indexProblems(q.data.items), read: q.data.items.length, truncated: q.data.truncated };
    return { state: q.isError ? 'failed' : 'loading', index: indexProblems([]), read: 0, truncated: false };
  }, [q.data, q.isError]);
}
