// openProblems — sunucu ve node sayfasının açık problem okuması. "Okunamadı",
// "okunuyor" ve "yok" ayrı hâllerdir: sayfa bunları karıştırmaz.
import { useMemo } from 'react';
import { useProblems } from '@/lib/queries';
import type { Problem } from '@/lib/types';

const PROBLEMS_READ = 500;

export interface OpenProblems { state: 'loading' | 'failed' | 'ok'; items: Problem[]; /** Liste kesik: "yok" kesin değil. */ truncated: boolean }

/** Açık problemler (paylaşılan sorgu, 30 sn; gizli sekmede durur). */
export function useOpenProblems(enabled = true): OpenProblems {
  const q = useProblems({ status: 'open', limit: PROBLEMS_READ }, { enabled });
  return useMemo(() => {
    if (q.data) return { state: 'ok', items: q.data.items, truncated: q.data.truncated };
    return { state: q.isError ? 'failed' : 'loading', items: [], truncated: false };
  }, [q.data, q.isError]);
}
