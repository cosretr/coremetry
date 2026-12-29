import { getItem, setItem } from '../storage';
import type { PaletteResult } from './pages';

// recentSearches — ⌘K'da bir sonuca götüren son sorgular (yalnız bu tarayıcı). Boş
// kutuda ilk grup; seçilince sorgu kutuya geri yazılır, sonuçlar sunucudan taze gelir.
const KEY = 'coremetry.recentSearches';
export const RECENT_SEARCH_CAP = 5;
const MIN_LEN = 2;

export function getRecentSearches(): string[] {
  const v = getItem<unknown>(KEY, []);
  return Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string').slice(0, RECENT_SEARCH_CAP) : [];
}

/** Başa yazar; büyük/küçük harf farkı ayrı kayıt sayılmaz. */
export function recordRecentSearch(query: string): void {
  const q = query.trim();
  if (q.length < MIN_LEN) return;
  const same = q.toLowerCase();
  setItem(KEY, [q, ...getRecentSearches().filter(x => x.toLowerCase() !== same)].slice(0, RECENT_SEARCH_CAP));
}

/** SAF: boş sorguda "Son aramalar" satırları. */
export function recentSearchRows(searches: readonly string[], query: string): PaletteResult[] {
  if (query.trim()) return [];
  return searches.map(s => ({ kind: 'page', group: 'history', label: s, searchText: s }));
}
