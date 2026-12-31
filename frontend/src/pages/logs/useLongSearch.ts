// useLongSearch — 2026-12-31 (Loglar, Discover düzeni). Arama yarım saniyeyi
// aşarsa true: ana düğme "İptal" olur. Kısa aramada düğme yanıp sönmez.
import { useEffect, useState } from 'react';

export const LONG_SEARCH_MS = 500;

export function useLongSearch(busy: boolean, ms = LONG_SEARCH_MS): boolean {
  const [long, setLong] = useState(false);
  useEffect(() => {
    if (!busy) return;
    const id = setTimeout(() => setLong(true), ms);
    return () => { clearTimeout(id); setLong(false); };
  }, [busy, ms]);
  return busy && long;
}
