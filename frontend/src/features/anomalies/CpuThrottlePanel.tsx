// CpuThrottlePanel — CPU throttle grafiği, TEK gövde (2026-12-18). Problem
// detayı (ProblemCpuThrottleSection, variant="section": Sect kartı) ve Sinyal
// sayfası (/anomalies/ml/<id>, MLSourceChart, variant="inline": kaynak
// kartının içi) aynı bileşeni çizer: pod başına throttle oranı (%) + kesik
// eşik çizgisi (çizim içi etiketsiz), şimdiki değer, "+N pod", HelpTip. Veri
// GET /api/ml/source-series?detector=pod_cpu_throttle&id=<olay>&from[&to]
// (argümanlar throttleWindowArgs; sürüyorsa `to` yok). Yeni yoklama yok:
// refreshKey (çağıranın olayının lastSeen dakikası) değişince yeniden okunur.
// Yükleniyor / okunamadı / veri yok kartın İÇİNDE (pd.cpuThr.none).
import { lazy, Suspense, useMemo } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Spinner } from '@/components/Spinner';
import { HelpTip } from '@/components/coremetry/HelpTip';
import { api } from '@/lib/api';
import { keys } from '@/lib/queries/keys';
import { percent } from '@/lib/format/percent';
import { t, tf, useLang } from '@/lib/i18n';
import { Sect } from './detailSections';
import { throttleCurrent, throttleThreshold, throttleWindowArgs } from './cpuThrottleChart';

const CorePanelMultiLazy = lazy(() =>
  import('@/components/chart/corePanelEntry').then(m => ({ default: m.CorePanelMulti })));

export function CpuThrottlePanel({ eventId, startNs, endNs, open, refreshKey, variant, storageKey }: {
  /** pod_cpu_throttle ML olayının kimliği. */
  eventId: string;
  /** Pencere (ns): başlangıç ve (bittiyse) bitiş; open = sürüyor (sunucu "şimdi"ye kadar okur). */
  startNs: number; endNs?: number; open: boolean;
  /** Yeniden okuma anahtarı (ör. olayın lastSeen dakikası); yeni aralık açmaz. */
  refreshKey: number;
  variant: 'section' | 'inline';
  storageKey: string;
}) {
  const lang = useLang();
  const args = useMemo(() => (eventId ? throttleWindowArgs(eventId, { startNs, endNs, open }) : null),
    [eventId, startNs, endNs, open]);
  const q = useQuery({
    queryKey: [...keys.anomalies.ml, 'cpu-throttle-series', eventId, args?.from ?? 0, args?.to ?? 0, refreshKey],
    queryFn: ({ signal }) => api.mlSourceSeries(args!, signal),
    enabled: !!args,
    staleTime: 30_000,
    retry: false,
    placeholderData: undefined,
  });
  const series = useMemo(() => (q.data?.series ?? []).filter(s => (s.points ?? []).length > 0), [q.data]);
  // Pod başına bir item: ad = pod (lejant ve paletin ad-hash yuvası buradan).
  const items = useMemo(() => series.map(s => ({ name: s.groupKey.join(' · ') || 'pod', role: 'data' as const, series: [s] })), [series]);
  const serverThr = q.data?.threshold;
  const thresholds = useMemo(() => throttleThreshold(serverThr), [serverThr]);
  const now = throttleCurrent(series);
  const more = q.data?.more ?? 0;
  const sub = (
    <>
      {now !== null && <span data-testid="cpu-thr-now" style={{ fontWeight: 600 }}>{percent(now, lang, { from: 'pct' })}</span>}
      {more > 0 && <span data-testid="cpu-thr-more">{` · ${tf('pd.cpuThr.more', lang, { n: more })}`}</span>}
      {' '}<HelpTip text={t('pd.cpuThr.tip', lang)} />
    </>
  );
  const empty = !args || q.isError || (q.isSuccess && series.length === 0);
  const panel = (
    <Suspense fallback={<Spinner />}>
      <CorePanelMultiLazy
        title=""
        ariaLabel={t('pd.cpuThr.title', lang)}
        storageKey={storageKey}
        height={180}
        unit="percent"
        zeroBase
        loading={!!args && q.isPending}
        emptyReason={empty ? t('pd.cpuThr.none', lang) : undefined}
        thresholds={thresholds}
        items={items} />
    </Suspense>
  );
  if (variant === 'inline') {
    return (
      <div data-testid="ml-cpu-throttle-chart">
        <p style={{ margin: '0 0 6px', fontSize: 12 }}>
          <span style={{ fontWeight: 600 }}>{t('pd.cpuThr.title', lang)}</span>{' · '}{sub}
        </p>
        {panel}
      </div>
    );
  }
  return (
    <div data-testid="pd-cpu-throttle-chart">
      <Sect title={t('pd.cpuThr.title', lang)} sub={sub}>{panel}</Sect>
    </div>
  );
}
