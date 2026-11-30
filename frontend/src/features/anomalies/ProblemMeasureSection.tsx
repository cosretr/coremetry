// ProblemMeasureSection — v0.10.2510 (operatör, prod: "Bu problemler grafiksiz
// ve çok karışık"). ML Problem'inin (anomaly-auto:svc:* / anomaly-auto:group:*)
// ölçüm grafiği: öncü üye olayın (çizelgedeki "10:06 …" satırının açtığı olay)
// grafiği, olay sayfasıyla aynı bileşen ve aynı veri yolu (MLEventCourse).
// Üyeler GET /api/problems/{id}/events'ten — çizelgeyle AYNI sorgu anahtarı.
// Hata oranı Problem'inde istek grafiği (ProblemRequestsSection) zaten aynı
// kaydı çizer: o durumda bu bölüm çizilmez (iki grafik yok).
// Durumlar (yükleniyor · okunamadı · ölçüm yok) beyaz kartın İÇİNDE.
import { lazy, Suspense } from 'react';
import { Empty, Spinner } from '@/components/Spinner';
import { useProblemEvents } from '@/lib/queries/problems';
import { t, tf, useLang } from '@/lib/i18n';
import { requestsCapable } from '@/components/coremetry/anomalies/mlRequests';
import type { Problem } from '@/lib/types';
import { Sect } from './detailSections';
import { problemChartLead } from './problemEvents';
import { isMLAnomalyProblem } from './alertDetailBoxes';

// Grafik parçası ayrı yüklenir (MLRecordChart / MLSourceChart zinciri).
const MLEventCourse = lazy(() => import('@/components/coremetry/anomalies/MLEventCourse').then(m => ({ default: m.MLEventCourse })));

export function ProblemMeasureSection({ problem, window: win, live }: {
  problem: Pick<Problem, 'id' | 'ruleId'>;
  window: { fromNs: number; toNs: number };
  live: boolean;
}) {
  const ml = isMLAnomalyProblem(problem.ruleId);
  const q = useProblemEvents(problem.id, ml);
  const lang = useLang();
  if (!ml) return null;
  const items = q.data?.items;
  if (items?.some(it => requestsCapable(it.record))) return null;
  const lead = problemChartLead(items);
  let body;
  if (q.isPending) body = <Spinner />;
  else if (q.isError) body = <Empty compact icon="⚠" title={tf('pd.chart.gap', lang, { r: t('mlx.gap.noSource', lang) })} />;
  else if (!lead?.eventId) body = <Empty compact icon="∅" title={t('pd.chart.none', lang)} />;
  else body = <Suspense fallback={<Spinner />}><MLEventCourse id={lead.eventId} open={live} window={win} /></Suspense>;
  return (
    <div data-testid="pd-measure-chart">
      <Sect title={t('pd.chart.title', lang)}>{body}</Sect>
    </div>
  );
}
