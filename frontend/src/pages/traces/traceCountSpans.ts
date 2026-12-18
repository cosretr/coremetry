// 2026-12-18 — /traces sonuç satırının span sayısı yardımcıları (SAF; TraceCountLine).
import type { TraceCountResponse } from '@/lib/types';

// pageSpanSum — ekrandaki satırların span toplamı; hiçbir satırda sayı yoksa null.
export function pageSpanSum(rows: ReadonlyArray<{ spanCount?: number | null }>): number | null {
  let sum = 0;
  let seen = false;
  for (const r of rows) {
    const n = r.spanCount;
    if (typeof n === 'number' && Number.isFinite(n)) { sum += n; seen = true; }
  }
  return seen ? sum : null;
}

// realSpanTotal — sunucunun gerçek span toplamı; alan yok / bozuk ise null
// (eski sunucu → "undefined" / NaN yerine span kısmı ekran toplamına düşer).
export function realSpanTotal(res: TraceCountResponse | null): number | null {
  if (!res || res.reason) return null;
  const n = res.spans;
  return typeof n === 'number' && Number.isFinite(n) && n >= 0 ? n : null;
}
