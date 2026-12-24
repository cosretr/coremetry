// PodThrottlePanel — container başına CPU kısıtlaması (v0.10.2696, entity denetimi D3). Yeni görünüm ve
// klasik pod sayfası aynı paneli çizer. Oranın tanımı pod_cpu_throttle dedektörüyle aynıdır
// (thanos.CPUThrottleRatioExpr); kesik çizgi dedektörün varsayılan eşiği. Veri yoksa nedeni yazar.
import { MultiLineChart } from '@/components/MultiLineChart';
import { Spinner } from '@/components/Spinner';
import { CPU_THROTTLE_THRESHOLD_PCT } from '@/features/anomalies/cpuThrottleChart';
import { t, useLang } from '@/lib/i18n';
import { podContainerNames, throttleState, type ThrottleState } from './podCharts';
import { namedSeriesToSeries } from './trendSeries';
import { useContainerColors, usePodResources, usePodThrottle, type PodChartArgs } from './usePodCharts';

const EMPTY_TEXT: Record<Exclude<ThrottleState, 'loading' | 'series'>, string> = {
  error: 'podpage.thr.error', noLimit: 'podpage.thr.noLimit', notCollected: 'podpage.thr.notCollected',
  noSamples: 'clusters.trend.empty', unknown: 'podpage.thr.unknown',
};

export function PodThrottlePanel({ onZoom, onZoomReset, ...args }: PodChartArgs & {
  onZoom?: (fromUnixSec: number, toUnixSec: number) => void; onZoomReset?: () => void;
}) {
  const lang = useLang();
  const thrQ = usePodThrottle(args);
  const resQ = usePodResources(args);
  const series = thrQ.data?.series ?? [];
  const colors = useContainerColors(podContainerNames(resQ.data, series));
  const state = throttleState(
    { pending: thrQ.isPending, failed: thrQ.isError, series },
    { pending: resQ.isPending, failed: resQ.isError, data: resQ.data });
  // Namespace bilinmiyorsa sorgu hiç gitmez; kapalı sorgu 'bekliyor' görünür, kart sonsuza dek dönerdi.
  if (!args.namespace) return <div className="cl-trend__empty">{t('podpage.thr.needNs', lang)}</div>;
  if (state === 'loading') return <Spinner />;
  if (state !== 'series') return <div className="cl-trend__empty">{t(EMPTY_TEXT[state], lang)}</div>;
  return (
    <MultiLineChart series={namedSeriesToSeries(series, '')} height={180} unit="percent" zeroBase maxSeries={20}
      syncKey={`thanos-trend-${args.cluster}-${args.namespace}-${args.pod}`}
      xRange={{ from: args.fromNs / 1e9, to: args.toNs / 1e9 }}
      seriesColors={colors} legendStorageKey="pod-throttle" legendDefaultOpen
      thresholds={[{ value: CPU_THROTTLE_THRESHOLD_PCT, severity: 'warn' }]}
      onZoom={onZoom} onZoomReset={onZoomReset} />
  );
}
