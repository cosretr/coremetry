// podCharts — pod grafiklerinin SAF çekirdeği (v0.10.2696, entity denetimi D3): container kırılımı,
// pod toplam istek / limiti, kısıtlama kartının hâli, kopyalanır PromQL metinleri. Klasik pod sayfası
// ile yeni görünüm aynı fonksiyonlardan okur. React ve ağ yok.
import type { ClusterNamedSeries, ClusterPodDetail, ClusterPodResources, ClusterPodRow, SpanMetricSeries } from '@/lib/types';
import { uiT, headText, currentLang } from '@/lib/i18n';
import { namedSeriesToSeries } from './trendSeries';
import { promQuote } from './promQuote';

/** Adı bilinen container'lar; renk eşlemesi CPU ve kısıtlama grafiğinde aynı kalsın diye tek liste. */
export function podContainerNames(res: ClusterPodResources | undefined, extra: ClusterNamedSeries[] = []): string[] {
  return [...new Set([
    ...(res?.cpu ?? []).map(s => s.name), ...(res?.containers ?? []).map(c => c.container), ...extra.map(s => s.name),
  ])].sort();
}

/** CPU grafiği: tek container'da toplam çizgisi yeter; birden çoksa toplam + container başına çizgi. */
export function withContainerCpu(total: SpanMetricSeries[], res: ClusterPodResources | undefined, totalLabel: string): SpanMetricSeries[] {
  const parts = namedSeriesToSeries(res?.cpu ?? [], '');
  if (total.length === 0 || parts.length < 2) return total;
  return [{ ...total[0], groupKey: [totalLabel] }, ...parts];
}

export interface PodLine { value?: number; /** tanımlı / çalışan container; eksiksizse yazılmaz */ partial?: { have: number; of: number } }
export interface PodLines { cpuLimit: PodLine; cpuRequest: PodLine; memLimit: PodLine; memRequest: PodLine }

/** Pod toplamları: container değerlerinin toplamı. Değer yoksa (okunuyor, okunamadı, kayıt yok) pod
 *  listesinin satırı. Payda = istek / limiti olanlar + sunucunun çalışıyor dediği container'lar:
 *  başlangıçta çalışıp biten init container "eksik" sayılmaz. */
export function podLines(res: ClusterPodResources | undefined, row: ClusterPodRow | undefined): PodLines {
  const cs = res?.containers ?? [];
  const live = new Set([...cs.map(c => c.container), ...(res?.running ?? [])]);
  const line = (key: 'cpuLimitCores' | 'cpuRequestCores' | 'memLimitBytes' | 'memRequestBytes'): PodLine => {
    const vals = cs.map(c => c[key] ?? 0).filter(v => v > 0);
    if (vals.length === 0) return { value: row?.[key] };
    return {
      value: vals.reduce((a, b) => a + b, 0),
      ...(vals.length < live.size ? { partial: { have: vals.length, of: live.size } } : {}),
    };
  };
  return { cpuLimit: line('cpuLimitCores'), cpuRequest: line('cpuRequestCores'), memLimit: line('memLimitBytes'), memRequest: line('memRequestBytes') };
}

export type ThrottleState = 'loading' | 'error' | 'series' | 'noLimit' | 'notCollected' | 'noSamples' | 'unknown';

/** Kısıtlama kartının hâli. CFS sayaçları yalnız CPU limiti olan container'da oluşur: boş cevabın nedeni
 *  limit bilgisinden ayrılır, bilinmiyorsa bilinmediği yazılır. */
export function throttleState(
  thr: { pending: boolean; failed: boolean; series: ClusterNamedSeries[] },
  res: { pending: boolean; failed: boolean; data?: ClusterPodResources },
): ThrottleState {
  if (thr.pending) return 'loading';
  if (thr.failed) return 'error';
  if (thr.series.some(s => s.points.length > 1)) return 'series';
  if (thr.series.length > 0) return 'noSamples';
  if (res.pending) return 'loading';
  const d = res.data;
  if (res.failed || !d || d.limitsFailed) return 'unknown';
  const cs = d.containers ?? [];
  const ran = (d.cpu ?? []).length > 0 || !!d.cpuFailed; // hiç çalışmamış pod'un (Pending) da limit kaydı vardır
  if (cs.some(c => (c.cpuLimitCores ?? 0) > 0)) return ran ? 'notCollected' : 'noSamples';
  if (cs.length > 0) return 'noLimit';
  return ran ? 'unknown' : 'noSamples';
}

/** Kısa aralıkta CPU'nun hız penceresi (thanos.podRateWindowSec tabanı). */
export const CPU_RATE_WINDOW_SEC = 300;

/** Kopyalanır CPU sorgusunun penceresi: çizginin cevabından. Cevap yoksa 24 saate kadar taban kesindir,
 *  uzun aralıkta bilinmez (undefined). */
export function cpuRateWindow(detail: ClusterPodDetail | undefined, fromNs: number, toNs: number): number | undefined {
  if (detail) return detail.rateWindowSec ?? CPU_RATE_WINDOW_SEC;
  return toNs - fromNs <= 24 * 3600e9 ? CPU_RATE_WINDOW_SEC : undefined;
}

/** Kopyalanır sorgular grafiklerin çizdiği sorgulardır; throttle = sunucunun koştuğu metin. Penceresi
 *  bilinmeyen CPU sorgusu yazılmaz. */
export function podPromQL(namespace: string, pod: string, rateWindowSec: number | undefined, throttle?: { label: string; query?: string }): [string, string][] {
  const sel = `namespace="${promQuote(namespace)}",pod="${promQuote(pod)}"`;
  return [
    ...(rateWindowSec ? [[headText('CPU (cores)', currentLang()), `sum(rate(container_cpu_usage_seconds_total{container!="",${sel}}[${rateWindowSec}s]))`] as [string, string]] : []),
    [uiT('ui.m.workingSetMemory'), `sum(container_memory_working_set_bytes{container!="",${sel}})`],
    ...(throttle?.query ? [[throttle.label, throttle.query] as [string, string]] : []),
  ];
}
