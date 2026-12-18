// horizonNotice — /databases'in iki panelinin veri ufku beyanı
// (v0.10.18, F0.9a).
//
// ── DÜZELTİLEN ŞEY BİR EKSİKLİK DEĞİL, YANLIŞ TEŞHİS ─────────────────────
//
// Sayfada iki panel alt alta duruyor ve ufukları farklı: üstteki MV'den
// okuyor (90 gün), alttaki ham metric_points'ten (varsayılan 7 gün).
// Operatör `?range=30d` seçtiğinde üstteki dolu, alttaki boş çıkıyor ve
// boş panel şunu basıyordu:
//
//     "No receiver-detected instances in this window. Point an
//      OpenTelemetry database receiver … at one of your databases"
//
// Yani operatöre KURULUM eksik diyordu. Gerçekte receiver çalışıyor,
// veri 23 gün önce TTL'e düşmüştü. Bu, ilan edilmemiş bir sınırdan daha
// kötü: operatörü var olmayan bir kurulum sorununu kovalamaya gönderiyor.
//
// ── NEDEN SAF ───────────────────────────────────────────────────────────
//
// Kararın tamamı üç sayıdan çıkıyor (pencere, ufuk, satır sayısı) ve
// hangi cümlenin basılacağı bir doğruluk sorusu. Saf tutuluyor ki
// canlı CH olmadan test edilebilsin.

import { t, tf, type Lang } from '@/lib/i18n';
export interface HorizonNotice {
  /** Beyanın tonu: yalnız sınır bildirimi. 2026-12-18 — 'explains-empty' kalktı:
   *  boş receiver paneli artık hiç çizilmez (operatör), açıklanacak boşluk yok. */
  kind: 'declares-limit';
  text: string;
}

/** Gün sayısını okunur süreye çevirir. */
export function fmtHorizon(days: number, lang: Lang = 'tr'): string {
  // 2026-12-18 (Databases tur 2, madde 7) — TR / EN katalog.
  return days >= 2 ? tf('dbHorizon.days', lang, { n: days }) : t('dbHorizon.oneDay', lang);
}

/**
 * receiverHorizonNotice — receiver paneli için beyan.
 *
 * @param windowSec  operatörün seçtiği pencere (saniye)
 * @param horizonDays sunucunun bildirdiği ETKİN saklama (0 = bilinmiyor)
 * @param rowCount   panelde kaç satır var (0 = panel çizilmiyor)
 *
 * null dönerse hiçbir şey ilan edilmez.
 */
export function receiverHorizonNotice(
  windowSec: number,
  horizonDays: number | undefined,
  rowCount: number,
  lang: Lang = 'tr',
): HorizonNotice | null {
  // Ufuk bilinmiyorsa SUS. Uydurma bir sayı ilan etmek, ilan etmemekten
  // kötüdür — düzeltmenin kendisi yeni bir yalan olur.
  if (!horizonDays || horizonDays <= 0) return null;
  if (!Number.isFinite(windowSec) || windowSec <= 0) return null;

  const horizonSec = horizonDays * 86400;
  // Pencere ufkun içindeyse ortada bir asimetri YOK; beyan gürültü olur.
  if (windowSec <= horizonSec) return null;

  // 2026-12-18 (operatör: "Receiver paneli veri yokken açılmasın") — satır
  // yoksa panel çizilmez; çizilmeyen panelin ufku da ilan edilmez. Eski
  // 'explains-empty' dalı (boş paneli "kurulum değil saklama" diye açıklayan)
  // boş panelle birlikte kalktı; "receiver kur" yanlış teşhisi de artık yok.
  if (rowCount <= 0) return null;
  return { kind: 'declares-limit', text: tf('dbHorizon.recvLimit', lang, { h: fmtHorizon(horizonDays, lang) }) };
}

/**
 * spanHorizonNotice — üst panel (spans/MV) için beyan.
 *
 * Denetimde YOKTU; doğrulama sırasında çıktı. env süzgeci açıkken okuma
 * MV'yi bırakıp ham spans'e düşüyor ve ufuk 90'dan spans saklamasına
 * iniyor. Sayfa KAYNAĞIN değiştiğini zaten söylüyor ("ham spans") ama
 * UFKUN kısaldığını söylemiyor.
 */
export function spanHorizonNotice(
  windowSec: number,
  horizonDays: number | undefined,
  lang: Lang = 'tr',
): HorizonNotice | null {
  if (!horizonDays || horizonDays <= 0) return null;
  if (!Number.isFinite(windowSec) || windowSec <= 0) return null;
  if (windowSec <= horizonDays * 86400) return null;
  return { kind: 'declares-limit', text: tf('dbHorizon.span', lang, { h: fmtHorizon(horizonDays, lang) }) };
}
