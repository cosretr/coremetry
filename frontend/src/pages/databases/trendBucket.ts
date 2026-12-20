// trendBucket — v0.10.1095 — /database detay grafiklerinin kova etiketi.
//
// Sunucu kaynağı pencereye göre seçiyor (≤ 1 sa ve canlı → db_summary_10s
// "10 sn", v0.10.2672; ≤ 3 sa → db_summary_1m, aksi db_summary_5m;
// chstore/db_detail_trend.go) ve yük bucketSec'i taşıyor.
// Operatör hangi grenliğe baktığını panel başlığında görür: "Calls / s ·
// 1 dk". Bilinmiyorsa (yükleniyor / eski sunucu) ek YOK — tahmin basılmaz.

import { tf, type Lang } from '@/lib/i18n';
/** Kova genişliği → "1 dk" / "5 dk" (dakikaya bölünmüyorsa "N sn"); bilinmiyor → ''. */
export function dbTrendBucketLabel(bucketSec: number | undefined, lang: Lang = 'tr'): string {
  if (!bucketSec || bucketSec <= 0) return '';
  // 2026-12-18 (Databases tur 2, madde 7) — birim katalogdan (TR dk/sn, EN min/s).
  return bucketSec % 60 === 0
    ? tf('dbTrend.min', lang, { n: bucketSec / 60 })
    : tf('dbTrend.sec', lang, { n: bucketSec });
}

/** Panel başlığı: taban + kova etiketi (varsa). */
export function dbTrendPanelTitle(base: string, bucketSec: number | undefined, lang: Lang = 'tr'): string {
  const b = dbTrendBucketLabel(bucketSec, lang);
  return b ? `${base} · ${b}` : base;
}
