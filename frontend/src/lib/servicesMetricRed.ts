// servicesMetricRed.ts — v0.10.2437: Services listesinde örneklenmemiş metrik
// RED'in (GET /api/services-red-metric + -spark) sıralama ve mini-grafiğe
// uygulanması. SAF yardımcılar; sayfa Services.tsx.
//
// SIRALAMA DÜRÜSTLÜĞÜ: liste sunucu sayfalı (50/sayfa, ORDER BY span
// değerleri LIMIT/OFFSET'ten ÖNCE CH'de). Metrik değeri yalnız GÖRÜNEN
// sayfa için okunuyor (≤100 servis sınırı). Filo sırası yokken sayfanın
// ÜYELERİ span sırasından gelir; sayfa İÇİ gösterilen değerle dizilir
// (v0.10.2633) ve alt şerit sayfaların span sırasıyla kesildiğini söyler.
//
// v0.10.2444 — RED sütununda sayfa GET /api/services-metric-rank'ten gelir:
// filo geneli sıra (ranked). v0.10.2631 — tek eksen: gösterilen değer (metrik
// varsa metrik, yoksa span; "örneklenmiş" rozeti aynen); önceki "metrik
// değeri olanlar önde" kuralı kaldırıldı. Sunucu geri düşerse (pencere
// > 24 sa, VM yok, okuma hatası) ranked=false ve yukarıdaki kural geçerli.

import type { Service, ServiceRedMetricRow, ServiceRedSparkRow, SparklineBucket } from './types';

export type ServicesSortScope = 'client' | 'server';

/** Metrik değeriyle sıralanabilen sütunlar (servicesTable SERVICE_COLS id'leri). */
export const METRIC_SORT_COLS = new Set(['spanCount', 'errorRate', 'avg', 'p99']);

/**
 * v0.10.2631 — sayfası /api/services-metric-rank'ten gelen sütunlar: metrik
 * sütunları + 'lastSeen' (CH ORDER BY'ı göremez; sıra sunucuda evren üstünde
 * kurulur). Diğer sütunlar /api/services (CH span sırası).
 */
// 2026-12-18 — + 'problems' (açık Problem önceliği; sıra Go'da, services_problem_sort.go).
export const FLEET_SORT_COLS = new Set([...METRIC_SORT_COLS, 'lastSeen', 'problems']);

/** v0.10.2444 — /api/services-metric-rank sıralama bilgisi. */
export interface ServicesRankInfo { ranked: boolean; metricRanked: number; notes?: string[]; notesMsgs?: (import('./types').StdMsg | null)[] }

/** Alt şeritteki sıralama tabanı notu. */
export type ServicesSortNote = 'fleet' | 'metric' | 'spans' | null;

/**
 * Sıralamanın gerçek tabanı: 'fleet' = sunucu filo geneli metrik sırası;
 * 'metric' = tek sayfa, gösterilen değerle; 'spans' = sayfalar span sırasıyla
 * kesilir, sayfa içi gösterilen değerle.
 * Metrik dışı sütunda ya da (filo sırası yokken) metrik hiç yoksa null.
 */
export function servicesSortNote(sortBy: string, hasMetric: boolean, scope: ServicesSortScope, rank: ServicesRankInfo | null): ServicesSortNote {
  if (!METRIC_SORT_COLS.has(sortBy)) return null;
  if (rank?.ranked) return 'fleet';
  if (!hasMetric) return null;
  return scope === 'client' ? 'metric' : 'spans';
}

/** Tüm sonuç ekranda mı: ilk sayfa ve (kesin toplam ≤ sayfa ya da devamı yok). */
export function servicesSortScope(page: number, total: number | null, hasMore: boolean, pageSize: number): ServicesSortScope {
  if (page !== 0) return 'server';
  if (total != null) return total <= pageSize ? 'client' : 'server';
  return hasMore ? 'server' : 'client';
}

/** Hücrede GÖSTERİLEN değer: metrik varsa metrik, yoksa span. */
export function displayedValue(s: Service, rm: ServiceRedMetricRow | undefined, col: string): number {
  switch (col) {
    case 'spanCount': return rm ? rm.requests : s.spanCount;
    case 'errorRate': return rm?.errorRate ?? s.errorRate;
    case 'avg': return rm?.avgMs ?? s.avgDurationMs;
    case 'p99': return rm?.p99Ms ?? s.p99DurationMs;
    default: return 0;
  }
}

/**
 * Sayfanın gösterilen değere göre kararlı yeniden sıralaması; sabitlenmiş
 * servisler (pinned) önde kalır. Metrik olmayan sütunda ya da metrik hiç
 * yoksa sıra AYNEN döner.
 *
 * v0.10.2633 — her sayfa, kapsamı ne olursa olsun, KENDİ İÇİNDE gösterilen
 * değerle dizilir (önce yalnız tek sayfalık sonuçta yapılıyordu):
 *  - filo sıralı sayfa: sıra değeri ile hücre değeri iki ayrı okumadan gelir;
 *    çok yakın iki değer (154 / 155) yer değiştirip sütunu sırasız gösteriyordu.
 *  - geri düşüş (filo sırası yok, sayfalı): sayfanın ÜYELERİ sunucunun span
 *    sırasından, hücreler metrikten; sütun baştan sona sırasız görünüyordu.
 *    Sayfalar arası sıra yine span sırasıdır — alt şerit bunu söyler
 *    (servicesSortNote 'spans').
 */
export function resortByDisplayed<T extends Service>(
  rows: T[], redMetric: Record<string, ServiceRedMetricRow>, sortBy: string, sortDir: string, pinned: Set<string>,
): T[] {
  if (!METRIC_SORT_COLS.has(sortBy) || !rows.some(r => redMetric[r.name])) return rows;
  const sign = sortDir === 'asc' ? 1 : -1;
  const keyed = rows.map((r, i) => ({ r, i, v: displayedValue(r, redMetric[r.name], sortBy) }));
  keyed.sort((a, b) => {
    const pa = pinned.has(a.r.name) ? 0 : 1, pb = pinned.has(b.r.name) ? 0 : 1;
    if (pa !== pb) return pa - pb;
    return a.v !== b.v ? sign * (a.v - b.v) : a.i - b.i;
  });
  return keyed.map(k => k.r);
}

export interface RowSpark {
  count: number[];
  err: (number | null)[];
  avg: number[];
  p99: number[];
  /** Hacim eğrisinin kaynağı. */
  metric: boolean;
}

const errSeries = (bs: SparklineBucket[]) => bs.map(b => b.spans > 0 ? (b.errs / b.spans) * 100 : null);

/**
 * Satır mini-grafikleri: metrik eğrisi varsa o (hata eğrisi yalnız durum
 * etiketi varsa, gecikme yalnız gecikme noktası varsa — yoksa o eğri span'e
 * düşer), yoksa span kovaları.
 */
export function rowSpark(span: SparklineBucket[], ms: ServiceRedSparkRow | undefined): RowSpark {
  const m = ms && ms.buckets.length > 0 ? ms.buckets : null;
  return {
    count: (m ?? span).map(b => b.spans),
    err: errSeries(m && ms?.hasErrors ? m : span),
    avg: (m && ms?.hasLatency ? m : span).map(b => b.avgMs),
    p99: (m && ms?.hasLatency ? m : span).map(b => b.p99Ms),
    metric: !!m,
  };
}

/**
 * v0.10.2605 — SAF: satırın bu sütundaki mini-grafiği örneklenmemiş metrikten
 * mi çiziliyor (rowSpark ile aynı seçim). Operatör (2026-12-07): mini-grafik
 * VictoriaMetrics eğrisini gösterirken tık Explore'da örneklenmiş span
 * ortalamasını açıyordu — başka kaynak, gürültülü grafik. Metrikse tık servisin
 * Overview'una (VM grafikleri) gider.
 */
export function sparkIsMetric(ms: ServiceRedSparkRow | undefined, agg: 'rate' | 'error_rate' | 'avg' | 'p99'): boolean {
  if (!ms || ms.buckets.length === 0) return false;
  if (agg === 'error_rate') return !!ms.hasErrors;
  if (agg === 'avg' || agg === 'p99') return !!ms.hasLatency;
  return true;
}
