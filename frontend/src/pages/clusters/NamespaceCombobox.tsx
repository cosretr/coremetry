import { useEffect, useId, useMemo, useRef, useState, type KeyboardEvent } from 'react';
import { Input } from '@/components/shadcn/input';
import { Button } from '@/components/shadcn/button';
import { FIELD_SURFACE } from '@/components/coremetry/Field/fieldSurface';
import { t, tf, useLang } from '@/lib/i18n';
import { isNsPattern, nsMatches, nsPatternOf } from './nsPattern';

// NamespaceCombobox — namespace typeahead (v0.9.34, design handoff
// "Namespace typeahead"). Native <select> DEĞİL (yüzlerce seçenek):
// focus dropdown'ı açar, "N of M" başlık, büyük-küçük duyarsız
// substring filtre, ~80 render-cap + "+K more — refine search",
// "All namespaces" reset, ✕ seçili olanı temizler. Dışarı tık/blur
// kapatır; kutu sekme satırının sağında, liste sola açılır (right:0).
// v0.10.2690 — ilk satır yazılanı içeren BÜTÜN namespace'leri seçer (joker,
// nsPattern); ok tuşları + Enter çalışır, Esc kapatır.
const RENDER_CAP = 80;

export function NamespaceCombobox({ namespaces, value, onPick, onClear }: {
  namespaces: string[];
  value: string;
  onPick: (ns: string) => void;
  onClear: () => void;
}) {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState('');
  const ref = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    const onDoc = (e: MouseEvent) => {
      if (!ref.current?.contains(e.target as Node)) setOpen(false);
    };
    document.addEventListener('mousedown', onDoc);
    return () => document.removeEventListener('mousedown', onDoc);
  }, [open]);

  const lang = useLang();
  const id = useId();
  const q = query.trim().toLowerCase();
  const filtered = useMemo(
    () => (q ? namespaces.filter(n => (isNsPattern(q) ? nsMatches(q, n) : n.toLowerCase().includes(q))) : namespaces),
    [namespaces, q]);
  const shown = filtered.slice(0, RENDER_CAP);
  const overflow = filtered.length - shown.length;
  // Seçenekler tek dizi: baş satır (arama varken "hepsi", yokken "tümü") + adlar.
  const pattern = filtered.length > 1 ? nsPatternOf(q) : '';
  const head = pattern || !q ? 1 : 0;
  const [active, setActive] = useState(0);
  const at = Math.min(active, head + shown.length - 1);
  const listRef = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (open) listRef.current?.querySelector('.is-active')?.scrollIntoView?.({ block: 'nearest' });
  }, [open, at]);

  const close = () => { setOpen(false); setQuery(''); setActive(0); };
  const pick = (ns: string) => { onPick(ns); close(); };
  const choose = (i: number) => {
    if (i < 0) return;
    if (i < head) { if (pattern) pick(pattern); else { onClear(); close(); } return; }
    if (shown[i - head]) pick(shown[i - head]);
  };
  const onKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault();
      if (!open) { setOpen(true); return; }
      const n = head + shown.length;
      if (n) setActive((at + (e.key === 'ArrowDown' ? 1 : n - 1)) % n);
    } else if (e.key === 'Enter' && open) {
      e.preventDefault();
      // Boş kutuda Enter "tümü"nü seçmez (yanlışlıkla süzgeç silinmesin); okla seçilir.
      if (q || at > 0) choose(at);
    } else if (e.key === 'Escape' && open) { e.stopPropagation(); close(); }
  };

  // Clusters S5 (v0.10.2170, plan §0 D4) — shadcn giydirmesi: ham <input>
  // → shadcn Input, ui/IconButton → shadcn Button, satır içi stil + JS hover
  // → .cl-ns sınıfları. Davranış (odakta açılır, N of M, ~80 render tavanı,
  // All namespaces, ✕) aynı.
  // D4 İSTİSNASI (picker kuralı): liste lazy/sunucu aramalı DEĞİL, eager —
  // gerekçe: seçenekler cluster'ın tam namespace kümesi, Namespaces sorgusuyla
  // zaten çekilmiş (ek fetch yok) ve ≤ birkaç yüz; istemci süzgeci yeter.
  return (
    <div ref={ref} className="cl-ns">
      <Input
        className={`cl-ns__input ${FIELD_SURFACE}`}
        value={open ? query : value}
        onFocus={() => setOpen(true)}
        onChange={e => { setQuery(e.target.value); setActive(0); if (!open) setOpen(true); }}
        onKeyDown={onKeyDown}
        role="combobox" aria-expanded={open} aria-controls={`${id}-list`} aria-autocomplete="list"
        aria-activedescendant={open && at >= 0 ? `${id}-${at}` : undefined}
        aria-label={t('clusters.nsPick.aria', lang)}
        placeholder={value || t('clusters.nsPick.ph', lang)} />
      {/* v0.10.924 — ✕ girdinin yanında akar (eski yerleşim korunur). */}
      {value && !open && (
        <Button variant="ghost" size="icon-xs" onClick={onClear}
          aria-label={t('clusters.nsPick.clear', lang)} title={t('clusters.nsPick.clear', lang)}>✕</Button>
      )}
      {open && (
        <div className="cl-ns__pop">
          <div className="cl-ns__head">
            {tf('clusters.nsPick.count', lang, { n: filtered.length, total: namespaces.length })}
          </div>
          <div className="cl-ns__list" ref={listRef} id={`${id}-list`} role="listbox" aria-label={t('clusters.nsPick.aria', lang)}>
            {head > 0 && (
              <div id={`${id}-0`} role="option" aria-selected={at === 0} onClick={() => choose(0)}
                className={`cl-ns__opt cl-ns__opt--all${at === 0 ? ' is-active' : ''}`}>
                {pattern ? tf('clusters.nsPick.allMatch', lang, { q, n: filtered.length }) : t('clusters.nsPick.all', lang)}
              </div>
            )}
            {shown.map((n, i) => (
              <div key={n} id={`${id}-${i + head}`} role="option" aria-selected={at === i + head} onClick={() => pick(n)}
                className={`mono cl-ns__opt${n === value ? ' is-sel' : ''}${at === i + head ? ' is-active' : ''}`}>
                {n}
              </div>
            ))}
            {overflow > 0 && <div className="cl-ns__note">{tf('clusters.nsPick.more', lang, { n: overflow })}</div>}
            {filtered.length === 0 && <div className="cl-ns__note">{tf('clusters.nsPick.none', lang, { q: query })}</div>}
          </div>
        </div>
      )}
    </div>
  );
}
