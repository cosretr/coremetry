// entityView — v0.10.2498: servis / endpoint / pod sayfalarının "yeni görünüm"
// anahtarının İSTEMCİ yarısı (sunucu yarısı: system_settings ui.entityView →
// oturum gövdesi features.entityTrio; AuthProvider useEntityTrioEnabled).
//
// Üç katman, tek karar (pickEntityView):
//   1. kurulum anahtarı KAPALI            → klasik (bugünkü davranış, ek istek yok);
//   2. tarayıcı tercihi 'classic'          → klasik ("Klasik görünüm" bağlantısı);
//   3. adres yeni görünümde çizilemiyorsa  → klasik (işlev kaybı olmasın: şekil kipi
//      ?sig=1, cluster / namespace taşımayan pod bağlantısı, boşluklu servis adı).
// Tercih ADRESTE DEĞİL: aynı bağlantı iki tercihte de aynı varlığı / sekmeyi /
// aralığı açar (adres durumu ortak; features/entityTrio/url.ts).
//
// Tercih localStorage'da (lib/storage getRaw / setRaw okuma-yazmayı try/catch'le
// sarar); depo kapalıysa (gizli sekme, iframe politikası) seçim bu sekmenin
// belleğinde yaşar, okunamayan tercih 'new' sayılır.
import { createContext, useContext, useSyncExternalStore } from 'react';
import { STORAGE_KEYS, getRaw, removeRaw, setRaw } from './storage';

/** Kurulum anahtarı (oturum gövdesi features.entityTrio). AuthProvider sağlar; sağlayıcısız
 *  ağaçta (izole testler, giriş öncesi) false = klasik sayfalar. */
export const EntityTrioEnabledCtx = createContext(false);
export function useEntityTrioEnabled(): boolean { return useContext(EntityTrioEnabledCtx); }

export type EntityViewKind = 'service' | 'endpoint' | 'pod';
export type EntityViewPref = 'new' | 'classic';

let mem: EntityViewPref | null = null;
const listeners = new Set<() => void>();

export function readEntityViewPref(): EntityViewPref {
  if (mem) return mem;
  return getRaw(STORAGE_KEYS.entityView) === 'classic' ? 'classic' : 'new';
}

export function writeEntityViewPref(p: EntityViewPref): void {
  mem = p;
  if (p === 'classic') setRaw(STORAGE_KEYS.entityView, 'classic');
  else removeRaw(STORAGE_KEYS.entityView);
  for (const l of [...listeners]) l();
}

/** Yalnız testler: bellek içi tercihi sıfırlar. */
export function resetEntityViewPrefForTest(): void { mem = null; }

function subscribe(cb: () => void): () => void {
  listeners.add(cb);
  return () => { listeners.delete(cb); };
}

export function useEntityViewPref(): EntityViewPref {
  return useSyncExternalStore(subscribe, readEntityViewPref, readEntityViewPref);
}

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
export function pickEntityView(enabled: boolean, pref: EntityViewPref, available: boolean): EntityViewPref {
  return enabled && pref === 'new' && available ? 'new' : 'classic';
}
