// trendGrid — 2026-12-18 — /database detay grafiklerinin zaman ızgarası.
//
// KÖK NEDEN (operatör: "1 dk kovada süre ve hata grafiği parça parça"):
// /api/databases/detail/trend yalnız ÇAĞRI OLAN kovaları döndürür (boş kova
// yok sözleşmesi, chstore/db_detail_trend.go) ve hiçbir katman zamanı
// ızgaraya oturtmuyordu: tek serili panelde framesToAligned ızgara kurmaz
// (lib/chart/dataFrame.ts sameGrid dalı), uPlot da null görmediği için her
// sessizliği komşu iki örnek arasında çapraz çizgiyle birleştiriyordu. Az
// trafikli bir veritabanında Çağrı/s 20 dakikalık sessizlikte bile 0'a
// inmiyor, Hata % ve süre tek örnekli dakikalar arasında testere dişi
// çiziyordu. Ek olarak sağ kenardaki DOLMAKTA olan kova Çağrı/s'te sahte bir
// düşüş üretiyordu (kısmi sayı / tam kova genişliği).
//
// Kural (operatöre söylenen):
//   • Çağrı/s: pencere içindeki çağrısız TAM kova 0'dır (gerçek değer).
//     Dolmakta olan son kova çizilmez (null) — kısmi sayı düşüş değildir.
//   • Hata % ve süre (Avg · P50 · P99): boş kova DEĞERSİZDİR (null, asla 0).
//     Kısa sessizliği (≤ dbTrendBridgeBuckets(bucketSec)) panel köprüler, uzunu
//     boşluk kalır, komşusuz örnek nokta olur (CorePanel bridgeNullRuns).
//
// SAF ve tablo-testli (trendGrid.test.ts). Değersiz kova NaN taşır:
// spanSeriesToFrames NaN'ı null'a çevirir (SpanMetricSeries.value sayı).

import type { DBDetailTrendPoint } from '@/lib/types';

/** Hata % ve süre panelinde köprülenen en uzun sessizlik (kova). */
export const DB_TREND_BRIDGE_BUCKETS = 5;

/** Köprünün zaman tabanı: en az 5 dk (1 dk kovada 5 kova). */
const DB_TREND_BRIDGE_MIN_SEC = 300;

/**
 * dbTrendBridgeBuckets — v0.10.2672 (db_summary_10s): köprü kova sayısı
 * `max(5, ceil(300 / bucketSec))`. 10 sn kovada 5 kova yalnız 50 sn'lik
 * sessizliği köprülerdi; az trafikli veritabanı 1 dk görünümündeki çizgi
 * yerine nokta yığını çizerdi. 1 dk ve 5 dk kovada sonuç DEĞİŞMEZ (5).
 */
export function dbTrendBridgeBuckets(bucketSec: number | undefined): number {
  if (!bucketSec || bucketSec <= 0) return DB_TREND_BRIDGE_BUCKETS;
  return Math.max(DB_TREND_BRIDGE_BUCKETS, Math.ceil(DB_TREND_BRIDGE_MIN_SEC / bucketSec));
}

/** Izgara tavanı: bunun üstünde doldurma yapılmaz, yalnız gelen kovalar çizilir. */
const MAX_GRID = 40_000;

type Pt = { time: number; value: number };
export interface DbTrendGrid {
  calls: Pt[]; errors: Pt[]; avg: Pt[]; p99: Pt[];
}

const num = (v: number | undefined): number =>
  typeof v === 'number' && Number.isFinite(v) ? v : NaN;

/**
 * dbTrendGrid — kovaları pencerenin kova ızgarasına oturtur.
 * fromSec / toSec sorgu penceresi (unix sn); ızgara `floor(from/step)·step`
 * başından `< to` son kovaya (sunucunun `>= bucketStart AND < to` sınırı).
 */
export function dbTrendGrid(
  points: ReadonlyArray<DBDetailTrendPoint> | undefined,
  bucketSec: number | undefined,
  fromSec: number,
  toSec: number,
  /** Sunucunun settledToSec'i: bitişi bunu aşan kova eksiktir. */
  settledSec: number = toSec,
): DbTrendGrid {
  const out: DbTrendGrid = { calls: [], errors: [], avg: [], p99: [] };
  const pts = points ?? [];
  if (pts.length === 0) return out;
  const bySec = new Map<number, DBDetailTrendPoint>();
  for (const p of pts) bySec.set(Math.round(p.t / 1e9), p);

  const step = bucketSec && bucketSec > 0 ? bucketSec : 0;
  const times = new Set<number>(bySec.keys());
  let fill = step > 0 && Number.isFinite(fromSec) && Number.isFinite(toSec) && toSec > fromSec;
  if (fill) {
    const start = Math.floor(fromSec / step) * step;
    if ((toSec - start) / step > MAX_GRID) fill = false;
    else for (let t = start; t < toSec; t += step) times.add(t);
  }
  const sorted = Array.from(times).sort((a, b) => a - b);
  for (const t of sorted) {
    const p = bySec.get(t);
    const time = t * 1e9;
    // Dolmakta olan kova: yalnız ızgara biliniyorsa söylenebilir.
    const partial = fill && t + step > settledSec;
    out.calls.push({ time, value: partial ? NaN : p ? num(p.rps) : (fill ? 0 : NaN) });
    out.errors.push({ time, value: p ? num(p.errorRate) : NaN });
    out.avg.push({ time, value: p ? num(p.avgMs) : NaN });
    out.p99.push({ time, value: p ? num(p.p99Ms) : NaN });
  }
  return out;
}
