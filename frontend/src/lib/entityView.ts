// entityView — v0.10.2498: servis / endpoint / pod sayfalarının "yeni görünüm"
// anahtarının İSTEMCİ yarısı (sunucu yarısı: system_settings ui.entityView →
// oturum gövdesi features.entityTrio; AuthProvider useEntityTrioEnabled).
//
// İki katman, tek karar (pickEntityView):
//   1. kurulum anahtarı KAPALI            → klasik (bugünkü davranış, ek istek yok);
//   2. adres yeni görünümde çizilemiyorsa  → klasik (işlev kaybı olmasın: şekil kipi
//      ?sig=1, cluster / namespace taşımayan pod bağlantısı, boşluklu servis adı).
// v0.10.2694 (operatör: "Eski görünümü de kaldırabiliriz") — tarayıcı tercihi ve
// "Klasik görünüm" düğmesi kalktı; depoda kalmış eski 'classic' kaydı okunmaz.
import { createContext, useContext } from 'react';

/** Kurulum anahtarı (oturum gövdesi features.entityTrio). AuthProvider sağlar; sağlayıcısız
 *  ağaçta (izole testler, giriş öncesi) false = klasik sayfalar. */
export const EntityTrioEnabledCtx = createContext(false);
export function useEntityTrioEnabled(): boolean { return useContext(EntityTrioEnabledCtx); }

export type EntityViewKind = 'service' | 'endpoint' | 'pod';

const MAX_ID = 600;
const plain = (s: string) => !!s && s.length <= MAX_ID && !/\s/.test(s);

/** SAF: bu adres yeni görünümde çizilebilir mi (klasik parametrelerden). */
export function entityViewAvailable(kind: EntityViewKind, sp: URLSearchParams): boolean {
  if (kind === 'service') return plain(sp.get('name') ?? sp.get('service') ?? '');
  if (kind === 'endpoint') {
    const path = sp.get('path') ?? '';
    return plain(sp.get('service') ?? '') && !!path && path.length <= MAX_ID && sp.get('sig') !== '1';
  }
  const seg = (s: string) => plain(s) && !s.includes('/');
  return seg(sp.get('cluster') ?? '') && seg(sp.get('namespace') ?? '') && plain(sp.get('pod') ?? '');
}

/** SAF: çizilecek görünüm. */
export function pickEntityView(enabled: boolean, available: boolean): 'new' | 'classic' {
  return enabled && available ? 'new' : 'classic';
}
