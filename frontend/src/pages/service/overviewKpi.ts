// overviewKpi — servis Genel sekmesinin üç karosunun saf hesabı.
//
// v0.10.2721 (H2/H3) — karo seçili aralığın TAMAMINI gösterir ve değer yokken
// "0" yazmaz. Önceden Throughput ve hata karosu serinin son noktasıydı (öğlenki
// hata akşam "%0,00" okunuyordu) ve değer yoksa 0'a düşülüyordu; yükleniyor,
// okunamadı ve "istek yok" ölçülmüş sıfırla aynı görünüyordu.
//
// v0.9.170 kuralı sürüyor: servis özeti (info) null olsa da sekme boşalmaz.

import type { SpanMetricSeries } from '@/lib/types';

/** Serinin ilk çizgisinin değerleri (sparkline). `points: null` gelebilir (v0.10.842). */
export function vals(s?: SpanMetricSeries[] | null): number[] {
  return s && s[0] ? (s[0].points ?? []).map(p => p.value) : [];
}

const fin = (v: number | null | undefined): v is number => typeof v === 'number' && Number.isFinite(v);

/** Son SONLU nokta; yoksa null. */
export function lastOf(values: readonly (number | null | undefined)[]): number | null {
  for (let i = values.length - 1; i >= 0; i--) { const v = values[i]; if (fin(v)) return v; }
  return null;
}

/** Aralığın toplamı. errors null = hata sayısı bilinmiyor (0 değil). */
export interface KpiTotals { requests: number; errors: number | null }

type Pts = SpanMetricSeries['points'] | null | undefined;

/** Noktalar arası en küçük boşluk (sn); sunucunun adımı bilinmeyen seri için. */
export function stepOf(points: Pts): number | null {
  let min = Infinity;
  for (let i = 1; i < (points?.length ?? 0); i++) {
    const d = (points![i].time - points![i - 1].time) / 1e9;
    if (d > 0 && d < min) min = d;
  }
  return Number.isFinite(min) ? min : null;
}

/**
 * Hız (istek/sn) + hata yüzdesi adımlarından aralık toplamı: istek = Σ hız×adım,
 * hata = Σ istek×yüzde. Yüzdelerin ortalaması DEĞİL: az istekli adım çok
 * istekliyle eşit sayılmaz. Hız serisi yoksa null.
 */
export function totalsFromSteps(rate: Pts, errPct: Pts, stepSec: number | null | undefined): KpiTotals | null {
  const pts = (rate ?? []).filter(p => fin(p.value));
  const step = stepSec || stepOf(rate);
  if (!pts.length || !step) return null;
  const err = new Map((errPct ?? []).filter(p => fin(p.value)).map(p => [p.time, p.value]));
  let requests = 0, errors = 0;
  for (const p of pts) {
    const n = p.value * step;
    requests += n;
    errors += n * (err.get(p.time) ?? 0) / 100;
  }
  return { requests, errors: err.size ? errors : null };
}

/** Hata yüzdesi (0..100); istek yoksa ya da hata bilinmiyorsa null. */
export function errorPct(t: KpiTotals | null | undefined): number | null {
  if (!t || !(t.requests > 0) || t.errors == null) return null;
  return Math.min(100, (t.errors / t.requests) * 100);
}

export type KpiState = 'ok' | 'loading' | 'error' | 'noreq' | 'nodata';

/**
 * Karonun hâli. Sıra önemli: değer varsa o; yoksa bekliyor > istek yok >
 * okunamadı > veri yok. requests = 0 yalnız ÖLÇÜLDÜYSE geçilir. "0" yalnız ölçülmüş değer olarak 'ok' yolundan gelir.
 */
export function kpiState(o: { value: number | null; pending?: boolean; failed?: boolean; requests?: number | null }): KpiState {
  if (o.value != null) return 'ok';
  if (o.pending) return 'loading';
  if (o.requests === 0) return 'noreq';
  return o.failed ? 'error' : 'nodata';
}

/**
 * Hata karosunun metrik toplamı. Önce pencere sorgusu (HTTP/GRPC sekmesiyle
 * aynı); o yoksa ya da adımlar hata görürken 0 diyorsa (durum etiketi bu
 * serviste başka adla) grafik adımları.
 */
export function errorTotals(total: number | null, err5: number | null, steps: KpiTotals | null): KpiTotals | null {
  if (total == null || err5 == null) return steps;
  if (err5 === 0 && (steps?.errors ?? 0) > 0) return steps;
  return { requests: total, errors: err5 };
}

/** Karonun altındaki fark. bad = kötüleşme (renk yalnız burada). */
export interface KpiDelta { value: number; unit: 'pct' | 'pt'; dir: 'up' | 'down' | 'flat'; bad: boolean }

/**
 * v0.10.2721 (H11) — iki değerin farkı. Hata oranında PUAN (%2 → %4 "+2 puan",
 * "%100 arttı" değil), diğerlerinde yüzde. Kıyas tabanı yoksa null: fark
 * uydurulmaz. worse yalnız gerçek dönem kıyasında verilir; eğilim renksizdir.
 */
export function kpiDelta(cur: number | null, prev: number | null, unit: 'pct' | 'pt', worse?: 'up' | 'down'): KpiDelta | null {
  if (cur == null || prev == null || !Number.isFinite(cur) || !Number.isFinite(prev)) return null;
  if (unit === 'pct' ? !(prev > 0) : cur === 0 && prev === 0) return null;
  const d = unit === 'pct' ? ((cur - prev) / prev) * 100 : cur - prev;
  const eps = unit === 'pct' ? 0.5 : 0.05;
  const dir = d > eps ? 'up' : d < -eps ? 'down' : 'flat';
  return { value: Math.abs(d), unit, dir, bad: worse !== undefined && dir === worse };
}

/** Aralığın içindeki eğilim: ilk üçte birin ortalaması → son üçte birin ortalaması. */
export function kpiTrend(values: readonly number[], unit: 'pct' | 'pt'): KpiDelta | null {
  if (values.length < 6) return null;
  const third = Math.floor(values.length / 3);
  const mean = (xs: readonly number[]) => xs.reduce((a, b) => a + b, 0) / xs.length;
  return kpiDelta(mean(values.slice(-third)), mean(values.slice(0, third)), unit);
}
