// v0.10.1643 — where a waterfall bar's duration label goes. Pure: a
// function of track width, bar %, and label length (char-count estimate)
// — no per-row DOM measuring.
// v0.10.2557 (operatör: Tempo daha iyi duruyor) — etiket önce çubuğun
// DIŞINDA (sağ; sığmazsa sol); iki yanda da yer yoksa ve çubuğa sığıyorsa
// içinde. Dış etiket 12px sans (tabular); tahmin genişliği ona göre.

/** .wf-bar horizontal padding (globals.css). border-box → a bar is never painted narrower than 2×this. */
export const WF_BAR_PAD_PX = 5;
/** Glif başına tahmin: dış etiket 12px sans ≈ 0.55em, iç etiket 10px mono ≈ 0.6em; büyüğü, yukarı yuvarlı. */
export const WF_LABEL_CHAR_PX = 6.8;
/** Gap between the bar edge and an outside label. */
export const WF_LABEL_GAP_PX = 4;

export type WfLabelPlacement = 'inside' | 'right' | 'left';

/** The bar's painted width: CSS width% floored by its own padding. */
export function wfBarVisualPx(barAreaPx: number, widthPct: number): number {
  return Math.max((barAreaPx * widthPct) / 100, 2 * WF_BAR_PAD_PX);
}

export function wfLabelPlacement(p: {
  barAreaPx: number; startPct: number; widthPct: number; label: string;
}): WfLabelPlacement {
  const { barAreaPx, startPct, widthPct, label } = p;
  // ResizeObserver hasn't fired yet: keep the legacy % rule for that paint.
  if (barAreaPx <= 0) return widthPct > 6 ? 'inside' : 'right';
  const labelPx = label.length * WF_LABEL_CHAR_PX;
  const barPx = wfBarVisualPx(barAreaPx, widthPct);
  const startPx = (barAreaPx * startPct) / 100;
  const spaceRight = barAreaPx - startPx - barPx;
  const spaceLeft = startPx;
  const need = labelPx + WF_LABEL_GAP_PX;
  if (spaceRight >= need) return 'right';
  if (spaceLeft >= need) return 'left';
  if (barPx >= labelPx + 2 * WF_BAR_PAD_PX) return 'inside';
  return spaceLeft > spaceRight ? 'left' : 'right';
}

/** CSS `left` for an outside-right label: past the painted edge, not the % edge. */
export function wfOutsideRightLeft(startPct: string, widthPct: string): string {
  return `calc(${startPct}% + max(${widthPct}%, ${2 * WF_BAR_PAD_PX}px) + ${WF_LABEL_GAP_PX}px)`;
}

/** v0.10.1724 (operatör: iz sonuna yakın biten span'ın çubuğu sayfanın sağ
 *  kenarına yapışıyordu) — zaman ölçeğinin sağ boşluğu. CSS'te
 *  `--wf-track-inset: var(--sp-6)` (globals.css) .wf-col-bar + .wf-row-bar
 *  margin-right'ı: iz süresinin %100'ü (iz genişliği − boşluk)'a düşer;
 *  cetvel, dikey çizgiler, çubuklar ve etiketler aynı kutuda hizalı kalır. */
export const WF_TRACK_INSET_PX = 12;

/** Çubuk alanının piksel genişliği: kap − ad sütunu − sağ boşluk (≥0; ölçülmemiş kap → 0). */
export function wfBarAreaPx(containerWidth: number, colWidth: number): number {
  if (containerWidth <= 0) return 0;
  return Math.max(0, containerWidth - colWidth - WF_TRACK_INSET_PX);
}
