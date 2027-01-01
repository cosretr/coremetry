// Tam ekran panelinin grafik yüksekliği, SAF.
// CorePanel tam ekran kabuğu: inset 12 + padding 12, iki yanda, ve 1 px çerçeve.
const FRAME = 2 * (12 + 12) + 2;
export const PANEL_GAP = 6;

/** Pencere − kenar / dolgu / çerçeve − diğer satırlar (başlık, not, lejant) − aralar; panelin kendi boyunun altına inmez. */
export function fullscreenPlotHeight(windowHeight: number, otherHeights: readonly number[], panelHeight: number): number {
  const others = otherHeights.reduce((a, b) => a + b, 0) + otherHeights.length * PANEL_GAP;
  return Math.max(panelHeight, Math.floor(windowHeight - FRAME - others));
}
