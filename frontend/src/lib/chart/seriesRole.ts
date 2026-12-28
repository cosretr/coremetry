// seriesRole — seri renginin TEK karar noktası (FAZ 2, CorePanel sözleşmesi).
//
// Spec şartı: "Deterministik renk: aynı servis/endpoint her chart'ta aynı
// renkte. Rastgele palet döngüsü yok. Hata kırmızı, başarı yeşil sabit."
//
// Deterministik yarı ZATEN VARDI: chartFmt.seriesColor (FNV-1a → sabit
// palet, v0.8.x'ten beri her chart'ta aynı etiket aynı renk). Burada onu
// YENİDEN YAZMIYORUZ — eksik olan yalnız SEMANTİK rol katmanı.
//
// Rol ETİKETTEN TAHMİN EDİLMEZ, çağıran açıkça söyler. "error" içeren her
// etiketi kırmızıya boyamak tuzak: "error-budget-service" diye bir servis
// pekâlâ olur ve o bir VERİ serisidir, hata serisi değil. Hangi serinin
// hata/başarı olduğunu yalnız sorguyu kuran bilir.
//
// Semantik roller TOKEN döndürür — tema-canlı;
// draw anında resolveVar çözer (canvas CSS var okuyamaz). Palet hex'i
// tema başına (chartFmt.SERIES_PALETTES; seriesColor build anında okur).
//
// v0.10.1616 (shadcn Faz 1 R8, plan §2.2): hata/başarı rolü artık
// `--status-critical-fg` / `--status-ok-fg` — rozet (StatusBadge), hücre
// tonu ve grafik rolü TEK durum token adını paylaşıyor. tokens.css bunları
// `var(--err)` / `var(--ok)` olarak bildiriyor: çözülen değer üç temada
// birebir aynı (corePanelContracts.test.ts zinciri çözüp çiviliyor).

import { seriesColor, seriesColorsFor } from '@/lib/chartFmt';

export type SeriesRole = 'data' | 'error' | 'success' | 'muted';

export function seriesRoleColor(label: string, role: SeriesRole = 'data'): string {
  switch (role) {
    case 'error':   return 'var(--status-critical-fg)';
    case 'success': return 'var(--status-ok-fg)';
    case 'muted':   return 'var(--text3)';
    case 'data':    return seriesColor(label);
  }
}

/** Panelin mantıksal sıradaki renkleri. Rengi verilmemiş veri serileri panel içinde ÇAKIŞMASIZ yuva
 *  alır (iki rota aynı renk olmaz; 8 yuvadan sonrası seriesDash ile ayrılır). Adlar sıralanarak
 *  atanır: aynı seri kümesi, değere göre sıra değişse de aynı renkleri alır. */
export function panelSeriesColors(
  names: readonly string[], roles?: readonly (SeriesRole | undefined)[], colors?: readonly (string | undefined)[],
): string[] {
  const roleOf = (i: number) => roles?.[i] ?? 'data';
  const free = names.filter((_, i) => !colors?.[i] && roleOf(i) === 'data');
  const slots = seriesColorsFor([...new Set(free)].sort());
  return names.map((n, i) => colors?.[i] ?? (roleOf(i) === 'data' ? slots.get(n) : undefined) ?? seriesRoleColor(n, roleOf(i)));
}

// v0.9.799 — seriesLineColor (v0.9.798'in vurgu sarmalayıcısı) SİLİNDİ.
// Tek gerekçesi Overview'ın accent renkli "Toplam" çizgisiydi; çizgi
// büyük grafiklerden kalkınca sarmalayıcı seriesRoleColor'ın önünde
// duran boş bir katman olurdu. Renk yine TEK yerden: seriesRoleColor.
