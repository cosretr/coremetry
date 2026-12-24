// nsPattern — v0.10.2690 (operatör: "search'e chat yazınca … tüm namespace'ler
// gelmiyor, illa bir tane seçmek gerekiyor"). ?namespace= artık joker de taşır:
// "*chat*" = adında "chat" geçen bütün namespace'ler. Kural sunucudaki
// internal/nsglob ile aynı. SAF.
export const isNsPattern = (v: string): boolean => v.includes('*');

/** Kutuya yazılan metin → "içerir" deseni; en az iki harf yoksa ''. */
export function nsPatternOf(text: string): string {
  const s = text.trim().toLowerCase();
  if (s.replaceAll('*', '').length < 2) return '';
  return isNsPattern(s) ? s : `*${s}*`;
}

/** Boş süzgeç her şeyi, jokersiz süzgeç yalnız aynı adı seçer. */
export function nsMatches(filter: string, ns: string): boolean {
  if (!filter || filter === ns) return true;
  if (!isNsPattern(filter)) return false;
  const re = filter.toLowerCase().split('*').map(p => p.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')).join('.*');
  return new RegExp(`^(?:${re})$`).test(ns.toLowerCase());
}

/** Pod adı araması → sunucunun podRe seçicisi; ad olamayacak metin ya da tek harf → ''. */
export function podSearchRe(text: string): string {
  const s = text.trim().toLowerCase();
  return /^[a-z0-9.-]{2,100}$/.test(s) ? `.*${s.replaceAll('.', '\\.')}.*` : '';
}
