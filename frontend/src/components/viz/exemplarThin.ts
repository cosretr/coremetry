// exemplarThin — v0.10.2604 (operatör 2026-12-07, Explore 7 günlük span
// grafiği: "çok okunaklı değil, VictoriaMetrics kadar iyi değil; tıklayınca
// correlated signals anlamlı değil"). Her zaman dilimine bir ◆ çiziliyordu:
// 7 g × 5 dk ≈ 2.000 işaret çizgiyi örtüyor, tık rastgele bir dilimin örnek
// trace'ine gidiyordu. Kural: yalnız TEPE dilimin işareti çizilir (değer hem
// görünen değerlerin %90'lık diliminin hem medyanın 1,5 katının üstünde —
// düz seride hiç işaret yok) ve iki işaret arası en az minGapPx; çakışmada
// hata trace'i önce, sonra yüksek değer. İpucu ve tık yalnız çizileni görür.

export interface ThinExemplar { time: number; value: number; traceId: string; kind: 'slow' | 'error' | 'otlp' }

/** SAF: tepe eşiği — max(%90'lık dilim, medyan × 1,5); boşsa +∞ (hiçbir tepe yok). */
export function peakThreshold(values: readonly (number | null)[]): number {
  return Math.max(quantileOf(values, 0.9), quantileOf(values, 0.5) * 1.5);
}

/** SAF: değerlerin q yüzdeliği (sonlu değerler; boşsa +∞ — hiçbir tepe yok). */
export function quantileOf(values: readonly (number | null)[], q: number): number {
  const v = values.filter((x): x is number => x != null && Number.isFinite(x)).sort((a, b) => a - b);
  if (v.length === 0) return Number.POSITIVE_INFINITY;
  return v[Math.min(v.length - 1, Math.floor(q * (v.length - 1)))];
}

/**
 * SAF: çizilecek işaretler. xOf → piksel (görünür pencere dışı NaN); peak →
 * tepe eşiği (peakThreshold). Eşiğin ÜSTÜNDEKİ dilimler aday.
 */
export function thinExemplars<T extends ThinExemplar>(exs: readonly T[], xOf: (t: number) => number, peak: number, minGapPx = 28): T[] {
  const cand = exs
    .map(ex => ({ ex, x: xOf(ex.time / 1e9) }))
    .filter(c => Number.isFinite(c.x) && c.ex.value > peak);
  cand.sort((a, b) => (a.ex.kind === 'error' ? 0 : 1) - (b.ex.kind === 'error' ? 0 : 1) || b.ex.value - a.ex.value);
  const kept: { ex: T; x: number }[] = [];
  for (const c of cand) {
    if (kept.every(k => Math.abs(k.x - c.x) >= minGapPx)) kept.push(c);
  }
  return kept.sort((a, b) => a.x - b.x).map(k => k.ex);
}
