// thinnedNote — pencere, inceltilmiş (trace'lerinin yalnız bir yüzdesi saklanan)
// günlere uzanıyorsa tek kısa not. Trace sayan ekranlar eksik sayıyı açıklasın,
// silinmiş trace "bulunamadı"dan ibaret kalmasın diye. İnceltme yoksa null.
import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { absTime } from '@/lib/format/time';
import { useT } from '@/lib/i18n';

/** fromNs verilmezse "herhangi bir gün inceltildi mi" sorulur (trace bulunamadı). */
export function thinnedApplies(fullSince: number, fromNs?: number): boolean {
  return fullSince > 0 && (fromNs === undefined || fromNs / 1e6 < fullSince);
}

export function useThinnedNote(kind: 'list' | 'missing', fromNs?: number): string | null {
  const tr = useT();
  const q = useQuery({ queryKey: ['trace-thinning-coverage'], queryFn: () => api.traceThinningCoverage(), staleTime: 5 * 60_000, retry: false });
  const c = q.data;
  if (!c || !thinnedApplies(c.fullSince, fromNs)) return null;
  const day = absTime(c.fullSince * 1e6).slice(0, 10); // "16.12.2026"
  return tr(kind === 'list' ? 'traces.thinned.list' : 'traces.thinned.missing').replace('{day}', day).replace('{pct}', String(c.keepPercent));
}
