import { useLayoutEffect, useState, type CSSProperties } from 'react';

// Palet, üst çubuktaki arama kutusunun yerinde açılır: aynı genişlik, liste altında.
// Kutu yoksa, simgeye inmişse (dar ekran) ya da üstü örtülüyse (çekmece / diyalog)
// null döner ve palet ortada, perdeyle açılır.
const MIN_WIDTH = 320;
const GAP = 8;

const searchBox = () => document.querySelector('#topbar .tb-search');

function placeOver(box: Element | null): CSSProperties | null {
  const r = box?.getBoundingClientRect();
  if (!r || r.width < MIN_WIDTH) return null;
  return { left: r.left, top: Math.max(GAP / 2, r.top - 2), width: Math.min(r.width, window.innerWidth - r.left - GAP) };
}

export function readAnchor(): CSSProperties | null {
  const box = searchBox();
  const at = placeOver(box);
  if (!box || !at) return null;
  const r = box.getBoundingClientRect();
  const hit = document.elementFromPoint?.(r.left + r.width / 2, r.top + r.height / 2);
  // Kapanış hareketi sürerken yeniden açılırsa kutunun üstünde paletin kendisi durur.
  return hit && (box.contains(hit) || hit.closest('.cp-anchored')) ? at : null;
}

/** Yer açılış anında okunur; pencere boyutu değişince güncellenir, kapanışta son yer kalır. */
export function useSearchAnchor(open: boolean): CSSProperties | null {
  const [anchor, setAnchor] = useState<CSSProperties | null>(() => (open ? readAnchor() : null));
  const [seenOpen, setSeenOpen] = useState(open);
  if (open !== seenOpen) {
    setSeenOpen(open);
    if (open) setAnchor(readAnchor());
  }
  const anchored = anchor !== null;
  useLayoutEffect(() => {
    if (!open || !anchored) return;
    // Panel kutunun üstünü örttüğü için burada yalnız kutunun yeri okunur.
    const place = () => {
      const at = placeOver(searchBox());
      if (at) setAnchor(at);
    };
    window.addEventListener('resize', place);
    return () => window.removeEventListener('resize', place);
  }, [open, anchored]);
  return anchor;
}
