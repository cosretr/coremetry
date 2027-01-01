// ProblemMeasureSection — v0.10.2510 (operatör, prod: "Bu problemler grafiksiz
// ve çok karışık"). ML Problem'inin (anomaly-auto:svc:* / anomaly-auto:group:*)
// ölçüm grafiği: öncü üye olayın (çizelgedeki "10:06 …" satırının açtığı olay)
// grafiği, olay sayfasıyla aynı bileşen ve aynı veri yolu (MLEventCourse).
// Üyeler GET /api/problems/{id}/events'ten — çizelgeyle AYNI sorgu anahtarı.
// Hata oranı Problem'inde istek grafiği (ProblemRequestsSection) zaten aynı
// kaydı çizer: kapalı bölümde o durumda çizilmez (iki grafik yok). Ana grafikte
// (ProblemMainMeasure; onNone) çizilir; ölçüsü yoksa bunu bildirir.
// Durumlar (yükleniyor · okunamadı · ölçüm yok) beyaz kartın İÇİNDE.
import { lazy, Suspense, useEffect } from 'react';
import { Empty, Spinner } from '@/components/Spinner';
import { useProblemEvents } from '@/lib/queries/problems';
import { t, tf, useLang } from '@/lib/i18n';
import { requestsCapable } from '@/components/coremetry/anomalies/mlRequests';
import type { Problem } from '@/lib/types';
import type { ChartTimeRegion } from '@/lib/chart/overlays';
import { ReadFailed } from '@/components/coremetry/problems/ProblemTopCard';
import { Sect } from './detailSections';
import { problemChartLead } from './problemEvents';
import { isMLAnomalyProblem } from './alertDetailBoxes';
import { CPU_THROTTLE_DETECTOR } from './cpuThrottleChart';

// Grafik parçası ayrı yüklenir (MLRecordChart / MLSourceChart zinciri).
const MLEventCourse = lazy(() => import('@/components/coremetry/anomalies/MLEventCourse').then(m => ({ default: m.MLEventCourse })));

export function ProblemMeasureSection({ problem, window: win, live, stat, normalMs, title, deploy, onRange, onNone }: {
  /** Ana grafikte düz başlık, deploy çizgisi; ölçüsü yoksa onNone (sıradaki ölçü denenir). */
  title?: string;
  deploy?: ChartTimeRegion | null;
  onNone?: () => void;
  /** v0.10.2512 — ana grafiğin aralığı (yan istek satırı aynı aralığı çizer); bölüm grafik çizmeyecekse null. */
  onRange?: (r: { fromNs: number; toNs: number } | null) => void;
  problem: Pick<Problem, 'id' | 'ruleId'>;
  window: { fromNs: number; toNs: number };
  live: boolean;
  /** v0.10.2512 — cümlenin istatistiği ve saklı normal değeri (canlı panele düşülünce). */
  stat?: 'p50' | 'p90' | 'p99';
  normalMs?: number;
}) {
  const ml = isMLAnomalyProblem(problem.ruleId);
  const q = useProblemEvents(problem.id, ml);
  const lang = useLang();
  const items = q.data?.items;
  // CPU throttle dilim 3 — öncü olay throttle ise grafiği ProblemCpuThrottleSection çizer (iki kutu yok).
  const skip = (!onNone && (items?.some(it => requestsCapable(it.record)) ?? false)) || problemChartLead(items)?.detector === CPU_THROTTLE_DETECTOR;
  const noChart = !ml || skip || q.isError || (!q.isPending && !problemChartLead(items)?.eventId);
  // Yalnız ML Problem'inde bildirir (alarm kuralı grafiği kendi aralığını bildirir).
  useEffect(() => { if (ml && noChart) onRange?.(null); }, [ml, noChart, onRange]);
  const none = !ml || skip || (!q.isPending && !q.isError && !problemChartLead(items)?.eventId);
  useEffect(() => { if (none) onNone?.(); }, [none, onNone]);
  if (!ml || skip || (none && onNone)) return null;
  const lead = problemChartLead(items);
  let body;
  if (q.isPending) body = <Spinner />;
  else if (q.isError) body = <ReadFailed text={tf('pd.chart.gap', lang, { r: t('mlx.gap.noSource', lang) })} onRetry={() => { void q.refetch(); }} />;
  else if (!lead?.eventId) body = <Empty compact icon="∅" title={t('pd.chart.none', lang)} />;
  else body = <Suspense fallback={<Spinner />}><MLEventCourse id={lead.eventId} open={live} window={win} stat={stat} normalMs={normalMs} deploy={deploy} onRange={onRange} /></Suspense>;
  return (
    <div data-testid="pd-measure-chart">
      <Sect title={title ?? t('pd.chart.title', lang)}>{body}</Sect>
    </div>
  );
}
