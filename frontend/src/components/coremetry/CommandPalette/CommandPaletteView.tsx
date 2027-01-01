// coremetry/CommandPalette/CommandPaletteView — v0.10.1658 (etkileşim dilimi
// P2, plan §1.1/§1.4). Dondurulmuş `CommandPaletteProps`'un (v0.10.1617)
// cmdk çizicisi: coremetry/overlay/Dialog (tek Esc yığını, Radix odak tuzağı +
// açana odak dönüşü) içinde shadcn `command` parçaları. cmdk süzmesi KAPALI
// (`shouldFilter={false}`): sıra ve süzme çağıranın (sunucu araması +
// lib/paletteScore) — cmdk yalnız klavye gezinmesi + combobox/listbox ARIA'sı.
// Satır seçimi `item.run()`; `href` yalnız bilgi (gezinmeyi çağıran yapar).
// Inline stil yok; irtifa `z-[var(--z-modal)]` (çekmece panelinin üstü,
// zLayers.test) — perde aynı rungu .cp-dialog kardeş kuralından alır (tokens.css, utilities katmanı).
import { useEffect, useRef, useState, type KeyboardEvent } from 'react';
import { Dialog, DialogContent, DialogTitle } from '../overlay/Dialog';
import {
  Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList, CommandShortcut,
} from '@/components/shadcn/command';
import { useT } from '@/lib/i18n';
import { CM_STRINGS } from '../strings';
import { useSearchAnchor } from './anchor';
import type { CommandPaletteProps } from './CommandPalette';

export const CP_DIALOG_CLASS =
  'cp-dialog z-[var(--z-modal)] top-[12vh] translate-y-0 w-[min(640px,92vw)] max-w-none sm:max-w-none gap-0 overflow-hidden p-0';

/** Arama kutusunun yerinde: ortalama ve kaydırma yok; yer `style`dan gelir. */
export const CP_ANCHORED_CLASS =
  'cp-dialog cp-anchored z-[var(--z-modal)] translate-x-0 translate-y-0 max-w-none sm:max-w-none gap-0 overflow-hidden p-0';

/** cmdk'nin imleci taşıyan tuşları (Ctrl+N/P/J/K dahil). */
const isMoveKey = (e: KeyboardEvent) =>
  ['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(e.key) || (e.ctrlKey && ['n', 'p', 'j', 'k'].includes(e.key));

export function CommandPaletteView({ open, onOpenChange, groups, query, loading, empty }: CommandPaletteProps) {
  const t = useT();
  const anchorStyle = useSearchAnchor(open);
  // Perdesiz (modal olmayan) diyalogda Radix odağı geri vermez: açan öğeyi biz saklarız.
  const opener = useRef<HTMLElement | null>(null);
  const visible = groups.filter(g => g.items.length > 0);
  // Seçim = cmdk değeri, burada denetimli. Kullanıcı satır seçmediyse imleç hep
  // İLK satırda. Ok tuşu ya da fareyle seçtiyse geç gelen sunucu sonuçları
  // seçimi değiştirmez (kimlik konumdan bağımsız); sorgu değişince ya da o satır
  // listeden çıkınca ilk satıra döner. Türetilmiş durum deseni (effect yok).
  const ids = visible.flatMap(g => g.items.map(i => i.id));
  const sig = ids.join('\u0000');
  const [value, setValue] = useState(ids[0] ?? '');
  const [touched, setTouched] = useState(false);
  const [seen, setSeen] = useState({ sig, q: query.value });
  if (sig !== seen.sig || query.value !== seen.q) {
    const keep = touched && query.value === seen.q && ids.includes(value);
    setSeen({ sig, q: query.value });
    if (!keep) { setTouched(false); setValue(ids[0] ?? ''); }
  }
  // Korunan satır, üstüne gelen sonuçlarla görünür alanın dışına itilmesin.
  const list = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (touched) list.current?.querySelector('[cmdk-item][aria-selected="true"]')?.scrollIntoView?.({ block: 'nearest' });
  }, [sig, touched]);
  return (
    <Dialog open={open} onOpenChange={onOpenChange} modal={!anchorStyle}>
      <DialogContent showCloseButton={false} aria-describedby={undefined}
        className={anchorStyle ? CP_ANCHORED_CLASS : CP_DIALOG_CLASS} style={anchorStyle ?? undefined}
        onOpenAutoFocus={() => { opener.current = document.activeElement as HTMLElement | null; }}
        onCloseAutoFocus={e => {
          if (!anchorStyle) return;
          e.preventDefault();
          // Dışarıda başka bir öğeye tıklandıysa odak orada kalır.
          if (document.activeElement === document.body) opener.current?.focus({ preventScroll: true });
        }}>
        <DialogTitle className="sr-only">{CM_STRINGS.commandPaletteTitle}</DialogTitle>
        <Command shouldFilter={false} loop label={CM_STRINGS.commandPaletteTitle} value={value} onValueChange={setValue}
          onKeyDown={e => { if (isMoveKey(e)) setTouched(true); }} onPointerMove={() => setTouched(true)}
          className="rounded-none bg-[var(--bg)] text-[var(--text)]">
          <CommandInput value={query.value} onValueChange={query.onChange}
            placeholder={query.placeholder} aria-label={query.placeholder ?? CM_STRINGS.search}
            aria-busy={loading || undefined} className="h-12 text-sm" />
          <CommandList ref={list} label={CM_STRINGS.suggestions} className="max-h-[min(60vh,520px)]">
            {visible.length === 0 && (
              <CommandEmpty>{empty ?? CM_STRINGS.noResults}</CommandEmpty>
            )}
            {visible.map(g => (
              <CommandGroup key={g.id} heading={g.label}>
                {g.items.map(it => (
                  <CommandItem key={it.id} value={it.id} onSelect={() => it.run?.()}>
                    {it.icon && <it.icon aria-hidden="true" />}
                    <span className="min-w-0 flex-1 truncate" title={it.label}>{it.label}</span>
                    {it.hint && <CommandShortcut className="tracking-normal">{it.hint}</CommandShortcut>}
                  </CommandItem>
                ))}
              </CommandGroup>
            ))}
          </CommandList>
          <div aria-hidden="true" className="flex gap-4 border-t px-3 py-1.5 text-xs text-(--text3) max-sm:hidden">
            <span>↑↓ {t('palette.keys.move')}</span><span>Enter {t('palette.keys.open')}</span><span>Esc {t('palette.keys.close')}</span>
          </div>
        </Command>
      </DialogContent>
    </Dialog>
  );
}
