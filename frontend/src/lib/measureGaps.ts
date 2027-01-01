// measureGaps.ts — servis alarmının ölçülemediği süreler (GET /api/ml/measure-gaps).
import type { MLMeasureGap } from '@/lib/types';

const MAX_SHOWN = 3;

/** Pencereyle kesişen aralıklar, yeniden eskiye; en çok 3'ü gösterilir, kalanı sayılır. */
export function gapsInWindow(gaps: MLMeasureGap[] | undefined, fromNs: number, toNs: number): { shown: MLMeasureGap[]; more: number } {
  const hit = (gaps ?? []).filter(g => g.from * 1e9 < toNs && g.to * 1e9 > fromNs).sort((a, b) => b.from - a.from);
  return { shown: hit.slice(0, MAX_SHOWN), more: Math.max(0, hit.length - MAX_SHOWN) };
}
