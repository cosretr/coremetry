// ProblemCpuThrottleSection — CPU throttle dilim 3 (2026-12-18). Problem'in
// pod_cpu_throttle üyesi varsa TEK grafik: pod başına throttle oranı (%) +
// %50 eşik çizgisi. Kaynak dedektörünki (GET /api/ml/source-series,
// detector=pod_cpu_throttle&id=<olay>; pod'lar olay kanıtından, en çok 6,
// fazlası "+N"). Sade görünüm: kısa başlık, şimdiki değer, çizgiler, eşik;
// açıklama HelpTip'te. Üyeler useProblemEvents'ten (çizelgeyle AYNI anahtar,
// ek istek yok). Yeni yoklama yok: grafik anahtarı olayın lastSeen'ine bağlı,
// sayfa üyeleri tazeleyince grafik de tazelenir. Yükleniyor / okunamadı / veri
// yok kartın İÇİNDE (boş kutu ya da bitmeyen spinner yok). Gövde CpuThrottlePanel
// (Sinyal sayfasıyla ortak).
import { useProblemEvents } from '@/lib/queries/problems';
import type { Problem } from '@/lib/types';
import { isMLAnomalyProblem } from './alertDetailBoxes';
import { throttleMember } from './cpuThrottleChart';
import { CpuThrottlePanel } from './CpuThrottlePanel';

export function ProblemCpuThrottleSection({ problem }: { problem: Pick<Problem, 'id' | 'ruleId' | 'startedAt' | 'resolvedAt' | 'status'> }) {
  const ml = isMLAnomalyProblem(problem.ruleId);
  const evQ = useProblemEvents(problem.id, ml);
  const member = throttleMember(evQ.data?.items);
  if (!member?.eventId) return null;
  return (
    <CpuThrottlePanel eventId={member.eventId} startNs={problem.startedAt} endNs={problem.resolvedAt}
      open={problem.status !== 'resolved'} refreshKey={Math.floor(member.lastSeen / 60e9)}
      variant="section" storageKey="problem-cpu-throttle" />
  );
}
