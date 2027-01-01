// heatmapAxis — Traces ısı haritasının satır kırpması ve eksen çizgileri (SAF). 2027-01-01.
import type { LatencyHeatmap } from '@/lib/types';

/** Boş satırları atar: en hızlı dolu satırın bir altı ile en yavaşın bir üstü arası kalır. */
export function trimHeatmapRows(d: LatencyHeatmap): LatencyHeatmap {
  let lo = Infinity, hi = -1;
  for (const col of d.counts) {
    for (let j = 0; j < (col?.length ?? 0); j++) if (col[j] > 0) { lo = Math.min(lo, j); hi = Math.max(hi, j); }
  }
  if (hi < 0) return d;
  const a = Math.max(0, lo - 1), b = Math.min(d.durationBins.length, hi + 2);
  return {
    ...d,
    durationBins: d.durationBins.slice(a, b),
    counts: d.counts.map(c => c?.slice(a, b)),
    exemplars: d.exemplars?.map(c => c?.slice(a, b)),
  };
}

/** Onluk süre çizgileri (1 ms, 10 ms, …): `edge` = altta kalan satır sayısı (0 = taban). Kutu üst sınırları log adımlı. */
export function decadeEdges(bins: readonly number[]): { edge: number; ms: number }[] {
  if (bins.length < 2) return [];
  const edges = [bins[0] * bins[0] / bins[1], ...bins];
  return edges.flatMap((v, edge) => {
    const k = Math.round(Math.log10(v));
    return Math.abs(Math.log10(v) - k) < 0.01 && k >= 0 ? [{ edge, ms: 10 ** k }] : [];
  });
}

const STEPS_MIN = [1, 2, 5, 10, 15, 30, 60, 120, 180, 360, 720, 1440, 2880, 7200, 10080];

/** En çok altı yuvarlak zaman etiketi; `at` = kutu cinsinden konum (kutu başı = tam sayı). Yerel saate hizalı. */
export function heatmapTimeTicks(times: readonly number[], max = 6): { at: number; ns: number }[] {
  if (times.length < 2) return times.map((ns, at) => ({ at, ns }));
  const colNs = times[1] - times[0];
  const from = times[0], to = from + times.length * colNs;
  const off = new Date(from / 1e6).getTimezoneOffset() * 60e9;
  for (const m of [...STEPS_MIN, Math.ceil((to - from) / 60e9)]) {
    const step = m * 60e9;
    const out: { at: number; ns: number }[] = [];
    for (let t = Math.ceil((from - off) / step) * step + off; t < to && out.length <= max; t += step) out.push({ at: (t - from) / colNs, ns: t });
    if (out.length <= max) return out;
  }
  return [];
}
