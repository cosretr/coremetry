// xMarks — 2026-12-31: zaman ekseninde ince kesik dikey işaret, etiketi çizim
// alanının ÜSTÜNDE (çubukla çakışmaz). Nötr renk: işaret durum bildirmez.
import type uPlot from 'uplot';
import { chartMonoFont, resolveVar } from './resolveVar';

export interface ChartXMark { sec: number; label: string }

/** Etiket şeridinin yüksekliği (CSS px) — uPlot üst dolgusu. */
export const X_MARK_PAD = 18;

/** SAF: etiketlerin sol kenarı; sağa sığmazsa sola döner, yer yoksa null (çizgi kalır). */
export function placeMarkLabels(marks: { x: number; w: number }[], left: number, right: number, gap = 5): (number | null)[] {
  const taken: [number, number][] = [];
  return marks.map(({ x, w }) => {
    for (const from of [x + gap, x - gap - w]) {
      const to = from + w;
      if (from < left || to > right || taken.some(([a, b]) => from < b + gap && to > a - gap)) continue;
      taken.push([from, to]);
      return from;
    }
    return null;
  });
}

export function drawXMarks(u: uPlot, marks: ChartXMark[]): void {
  const dpr = devicePixelRatio || 1, { left, top, width, height } = u.bbox;
  const vis = marks.map(m => ({ ...m, x: Math.round(u.valToPos(m.sec, 'x', true)) }))
    .filter(m => m.x >= left && m.x <= left + width);
  const ctx = u.ctx;
  ctx.save();
  ctx.strokeStyle = ctx.fillStyle = resolveVar('var(--text3)');
  ctx.lineWidth = dpr;
  ctx.setLineDash([3 * dpr, 3 * dpr]);
  ctx.font = chartMonoFont(10 * dpr);
  ctx.textAlign = 'left';
  ctx.textBaseline = 'middle';
  const at = placeMarkLabels(vis.map(m => ({ x: m.x, w: ctx.measureText(m.label).width })), left, left + width, 5 * dpr);
  vis.forEach((m, i) => {
    ctx.beginPath();
    ctx.moveTo(m.x, top - (X_MARK_PAD - 4) * dpr);
    ctx.lineTo(m.x, top + height);
    ctx.stroke();
    if (at[i] != null) ctx.fillText(m.label, at[i]!, top - (X_MARK_PAD / 2) * dpr);
  });
  ctx.restore();
}
