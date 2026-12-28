// pages/metrics/tileRun — küçük grafiklerin ortak sorgusu: aynı anda en çok 4
// istek, Keşif ve İlişkili metrikler aynı önbellek girdisini kullanır.
import { labelMatch } from '@/components/coremetry/metrics';
import { api } from '@/lib/api';
import { requestQueue } from '@/lib/perf/requestQueue';
import type { TileWindow } from '@/lib/metricsExplorer/tiles';

const runTile = requestQueue(4);

export function tileRunOptions(query: string, w: TileWindow, cluster?: string) {
  return {
    queryKey: ['mx-tile', query, w.from, w.to, w.stepSec, cluster ?? ''] as const,
    queryFn: ({ signal }: { signal: AbortSignal }) =>
      runTile(() => api.metricPromql({ query, from: w.from, to: w.to, step: w.stepSec, cluster }, signal), signal),
    staleTime: 60_000,
    retry: false,
    refetchOnWindowFocus: false,
  };
}

/** Metriğin etiketleri (Kırılım ve ani artış aynı girdiyi okur). */
export function labelsOptions(metric: string, cluster?: string) {
  return {
    queryKey: ['mx-brk-labels', metric, cluster ?? ''] as const,
    queryFn: ({ signal }: { signal: AbortSignal }) => api.metricsDiscoverLabels({ match: labelMatch(metric), limit: 200, cluster }, signal),
    staleTime: 60_000,
    refetchOnWindowFocus: false,
  };
}

/** Metrik başına seri sayısı: ağır metriği tanımak için (Keşif'le aynı girdi). */
export const CARDINALITY_TOPN = 50;
export function cardinalityOptions(match?: string, cluster?: string) {
  return {
    queryKey: ['mx-disc-card', match ?? '', cluster ?? ''] as const,
    queryFn: ({ signal }: { signal: AbortSignal }) => api.metricsDiscoverCardinality({ topN: CARDINALITY_TOPN, match, cluster }, signal),
    staleTime: 10 * 60_000,
  };
}
