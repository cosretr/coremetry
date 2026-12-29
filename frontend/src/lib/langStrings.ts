// langStrings — ad → katalog anahtarı haritasını, okunduğu anda arayüz dilindeki
// metni veren nesneye çevirir (2026-12-29). Modül düzeyindeki etiket haritaları
// (LABEL[x]) böylece çağrı yerleri değişmeden iki dilli olur. Değer render
// sırasında okunur; modül düzeyinde başka bir sabite KOPYALANMAZ.
import { currentLang, t } from './i18n';

/** SAF: ad → katalog anahtarı; okunduğunda arayüz dilindeki metni verir. */
export function langStrings<K extends string>(keys: Record<K, string>): Readonly<Record<K, string>> {
  const out = {} as Record<K, string>;
  for (const k of Object.keys(keys) as K[]) {
    Object.defineProperty(out, k, { enumerable: true, get: () => t(keys[k], currentLang()) });
  }
  return out;
}
