// ProblemCpuThrottleSection — CPU throttle dilim 3 (2026-12-18). Problem'in
// pod_cpu_throttle üyesi varsa TEK grafik: pod başına throttle oranı (%) +
// %50 eşik çizgisi. Kaynak dedektörünki (GET /api/ml/source-series,
// detector=pod_cpu_throttle&id=<olay>; pod'lar olay kanıtından, en çok 6,
// fazlası "+N"). Sade görünüm: kısa başlık, şimdiki değer, çizgiler, eşik;
// açıklama HelpTip'te. Üyeler useProblemEvents'ten (çizelgeyle AYNI anahtar,
// ek istek yok). Yeni yoklama yok: grafik anahtarı olayın lastSeen'ine bağlı,
// sayfa üyeleri tazeleyince grafik de tazelenir. Yükleniyor / okunamadı / veri
// yok kartın İÇİNDE (boş kutu ya da bitmeyen spinner yok).
import { lazy, Suspense, useMemo } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Spinner } from '@/components/Spinner';
import { HelpTip } from '@/components/coremetry/HelpTip';
import { api } from '@/lib/api';
import { keys } from '@/lib/queries/keys';
import { useProblemEvents } from '@/lib/queries/problems';
import { percent } from '@/lib/format/percent';
import { t, tf, useLang } from '@/lib/i18n';
import type { Problem } from '@/lib/types';
import { Sect } from './detailSections';
import { isMLAnomalyProblem } from './alertDetailBoxes';
import { throttleCurrent, throttleMember, throttleSeriesArgs, throttleThreshold } from './cpuThrottleChart';

const CorePanelMultiLazy = lazy(() =>
  import('@/components/chart/corePanelEntry').then(m => ({ default: m.CorePanelMulti })));

export function ProblemCpuThrottleSection({ problem }: { problem: Pick<Problem, 'id' | 'ruleId' | 'startedAt' | 'resolvedAt' | 'status'> }) {
  const lang = useLang();
  const ml = isMLAnomalyProblem(problem.ruleId);
  const evQ = useProblemEvents(problem.id, ml);
  const member = throttleMember(evQ.data?.items);
  const eventId = member?.eventId ?? '';
  const { startedAt, resolvedAt, status } = problem;
  const args = useMemo(() => (eventId ? throttleSeriesArgs({ startedAt, resolvedAt, status }, eventId) : null),
    [eventId, startedAt, resolvedAt, status]);
  const seenMin = member ? Math.floor(member.lastSeen / 60e9) : 0;
  const q = useQuery({
    queryKey: [...keys.anomalies.ml, 'cpu-throttle-series', eventId, args?.from ?? 0, args?.to ?? 0, seenMin],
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
  if (!member) return null;
  const now = throttleCurrent(series);
  const more = q.data?.more ?? 0;
  const sub = (
    <>
      {now !== null && <span data-testid="cpu-thr-now" style={{ fontWeight: 600 }}>{percent(now, lang, { from: 'pct' })}</span>}
      {more > 0 && <span data-testid="cpu-thr-more">{` · ${tf('pd.cpuThr.more', lang, { n: more })}`}</span>}
      {' '}<HelpTip text={t('pd.cpuThr.tip', lang)} />
    </>
  );
  const empty = q.isError || (q.isSuccess && series.length === 0);
  return (
    <div data-testid="pd-cpu-throttle-chart">
      <Sect title={t('pd.cpuThr.title', lang)} sub={sub}>
        <Suspense fallback={<Spinner />}>
          <CorePanelMultiLazy
            title=""
            ariaLabel={t('pd.cpuThr.title', lang)}
            storageKey="problem-cpu-throttle"
            height={180}
            unit="percent"
            zeroBase
            loading={q.isPending}
            emptyReason={empty ? t('pd.cpuThr.none', lang) : undefined}
            thresholds={thresholds}
            items={items} />
        </Suspense>
      </Sect>
    </div>
  );
}
