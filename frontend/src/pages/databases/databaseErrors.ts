// databaseErrors — v0.10.1020 — /database "hangi hata" bölümünün saf çekirdeği
// (Databases × Dynatrace, dilim 2). Sunucu: internal/chstore/db_errors.go.

import type { DBErrorGroup, DBErrorKind } from '@/lib/types';
import { currentLang, t, tf, type Lang } from '@/lib/i18n';

/** İmzanın ekranda okunan hâli; mesajsız hata boş imza taşır. */
export function dbErrorLabel(g: Pick<DBErrorGroup, 'signature' | 'kind'>, lang: Lang = currentLang()): string {
  return g.kind === 'none' || !g.signature ? t('ui.g.errorWithoutAMessage', lang) : g.signature;
}

/** İmzanın kaynağı — kısa etiket. */
export function dbErrorKindLabel(kind: DBErrorKind, lang: Lang = currentLang()): string {
  switch (kind) {
    case 'code': return t('ui.g.errorCode', lang);
    case 'type': return 'exception';
    case 'message': return t('ui.g.message', lang);
    default: return 'bilinmiyor';
  }
}

/** Pay: imzanın, listelenen toplam içindeki yüzdesi (toplam 0 ise null). */
export function dbErrorShare(count: number, total: number): number | null {
  return total > 0 ? (count / total) * 100 : null;
}

/** Çağıran özeti: "pay-api" ya da "pay-api +3". */
export function dbErrorServicesText(g: Pick<DBErrorGroup, 'topService' | 'services'>, lang: Lang = currentLang()): string {
  if (!g.topService) return g.services > 0 ? tf('ui.g.services', lang, { a: g.services }) : '—';
  return g.services > 1 ? `${g.topService} +${g.services - 1}` : g.topService;
}
