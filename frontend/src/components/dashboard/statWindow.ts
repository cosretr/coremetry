// statWindow — stat ve gösterge kutusunun sayıları (SAF). Son dilim çoğu zaman
// daha dolmamıştır; onu göstermek ve önceki dönemin ortalamasıyla kıyaslamak
// olmayan bir düşüş yazdırıyordu. Büyük sayı = son TAM dilim; fark = bu dönemin
// ortalaması ile önceki dönemin ortalaması. Nokta zamanı dilimin BAŞIDIR (ns).

export interface StatPoint { time: number; value: number }

export interface StatWindow {
  /** Son tam dilim; pencerede yalnız dolmamış dilim varsa o. */
  value: number | null;
  /** value'nun dilim genişliği (sn): pencerenin son tam dilimiyse dolu, değilse null. */
  fullStepSec: number | null;
  /** Bu dönemin noktaları (küçük grafik). */
  points: StatPoint[];
  avg: number | null;
  prior: number | null;
}

// JS sayısı unix-ns'yi ~256 ns ile yuvarlar; 1 ms pay kıyasları etkilemez.
const SLACK_NS = 1e6;

/**
 * Span serisinin yanıtı en çok bu kadar eski olabilir (sunucu önbelleği, 3 × 30 sn).
 * 12:00:40'ta okunan yanıt 12:01:05'te gelirse 12:00 dilimi bitmiş görünür ama
 * yarımdır; arkasından yeni dilim gelmemiş son dilim bu süre dolmadan tam sayılmaz.
 */
export const SPAN_SETTLE_NS = 90e9;

const mean = (a: StatPoint[]): number | null =>
  a.length === 0 ? null : a.reduce((s, p) => s + p.value, 0) / a.length;

/** Komşu dilimler arası en küçük aralık (ns); tek dilimde 0 (bilinmiyor). */
function bucketStep(sorted: StatPoint[]): number {
  let step = Infinity;
  for (let i = 1; i < sorted.length; i++) {
    const d = sorted[i].time - sorted[i - 1].time;
    if (d > SLACK_NS && d < step) step = d;
  }
  return step === Infinity ? 0 : step;
}

/**
 * from–to görünen pencere (ns); önceki dönem onun hemen öncesindeki eş uzunluk.
 * `settle`: son dilimin yarım gelebileceği süre (SPAN_SETTLE_NS; yalnız tam dilim
 * veren metrik kaynağında 0).
 */
export function statWindow(all: StatPoint[], from: number, to: number, settle = 0, now = Date.now() * 1e6): StatWindow {
  const sorted = [...all].sort((a, b) => a.time - b.time);
  const step = bucketStep(sorted);
  const points = sorted.filter(p => p.time >= from);
  const newest = points[points.length - 1]?.time ?? 0;
  const full = step > 0 ? points.filter(p => p.time + step <= to + SLACK_NS
    && (p.time < newest || p.time + step + settle <= now)) : [];
  const last = full[full.length - 1] ?? points[points.length - 1];
  const isLastFull = full.length > 0 && last.time + 2 * step + settle > to;
  // Önceki dönemin ilk dilimi pencerenin başında kesilmiş olabilir; o da tam değil.
  const before = sorted.filter(p => p.time < from);
  const beforeFull = before.filter(p => p.time >= from - (to - from) - SLACK_NS);
  return {
    value: last ? last.value : null,
    fullStepSec: isLastFull ? Math.round(step / 1e9) : null,
    points,
    avg: mean(full.length > 0 ? full : points),
    prior: mean(beforeFull.length > 0 ? beforeFull : before),
  };
}
