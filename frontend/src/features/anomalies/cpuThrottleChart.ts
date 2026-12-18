// cpuThrottleChart — CPU throttle dilim 3 (2026-12-18). Problem detayındaki
// throttle grafiğinin SAF parçaları: hangi üye olay, sunucu argümanları,
// şimdiki değer, eşik çizgisi. Veri GET /api/ml/source-series
// (detector=pod_cpu_throttle&id=…; sunucu ml_source_series_throttle.go).
import type { ChartThreshold } from '@/lib/chart/overlays';
import type { Problem, ProblemEvent, SpanMetricSeries } from '@/lib/types';

export const CPU_THROTTLE_DETECTOR = 'pod_cpu_throttle';
/** Sunucu eşiği vermezse (eski yanıt) dedektörün kuralı: %50. */
export const CPU_THROTTLE_THRESHOLD_PCT = 50;

/** SAF: Problem'in throttle üyesi — süren önce, sonra en yeni biten; ML olay kimliği şart. */
export function throttleMember(events: ProblemEvent[] | undefined): ProblemEvent | null {
  const xs = (events ?? []).filter(e => e.detector === CPU_THROTTLE_DETECTOR && !!e.eventId);
  const live = xs.filter(e => e.live);
  if (live.length) return live[0];
  return xs.reduce<ProblemEvent | null>((a, e) => (!a || e.lastSeen > a.lastSeen ? e : a), null);
}

/** SAF: sunucu argümanları — TEK kural (Problem detayı ve Sinyal sayfası). `from` pencerenin
 *  başlangıcı (sunucu 30 dk önünü ekler, ThrottleChartWindow); sürüyorsa `to` yok (sunucu "şimdi" alır). */
export function throttleWindowArgs(eventId: string, w: { startNs: number; endNs?: number; open: boolean }) {
  return { detector: CPU_THROTTLE_DETECTOR, id: eventId, from: w.startNs, to: w.open || !w.endNs ? undefined : w.endNs };
}

/** SAF: Problem penceresi → sunucu argümanları (throttleWindowArgs). */
export function throttleSeriesArgs(p: Pick<Problem, 'startedAt' | 'resolvedAt' | 'status'>, eventId: string) {
  return throttleWindowArgs(eventId, { startNs: p.startedAt, endNs: p.resolvedAt, open: p.status !== 'resolved' });
}

/** SAF: şimdiki değer = çizilen pod'ların son noktalarının en büyüğü (%); veri yoksa null. */
export function throttleCurrent(series: SpanMetricSeries[] | undefined): number | null {
  let best: number | null = null;
  for (const s of series ?? []) {
    const pts = (s.points ?? []).filter(p => Number.isFinite(p.value));
    if (!pts.length) continue;
    const v = pts[pts.length - 1].value;
    if (best === null || v > best) best = v;
  }
  return best;
}

/** SAF: eşik çizgisi (kesik, ihlal bandı üstte). Etiketsiz: çizim içi etiket
 *  çizginin ve serilerin üstüne biniyordu (tarayıcıda görüldü); değer eksendeki
 *  tick'te, kural açıklaması ipucunda. */
export function throttleThreshold(valuePct: number | undefined): ChartThreshold[] {
  const v = valuePct && valuePct > 0 ? valuePct : CPU_THROTTLE_THRESHOLD_PCT;
  return [{ value: v, color: 'var(--warn)', side: 'above' }];
}
