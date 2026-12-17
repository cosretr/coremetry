// coremetry/FilterBar/partShared — filtre çubuğu FAZ 3. Çip parçaları ve sabit
// yuvaların ORTAK açılır parçası (PartPopover).
//
// Kapanış sözleşmesi (karar 9, mockup):
//   · Esc → taslak atılır (onClose('cancel')); odak çapaya döner.
//   · dışarı tık, odak dışarı, son öğeden Tab → uygular (onClose('commit'));
//     Tab'da odak çapanın ARDINDAKİ öğeye geçer (Shift+Tab: çapanın kendisi).
// Esc coremetry/overlay → lib/escLayer yığınına ait; burada yalnız "bu kapanış
// Esc'ten mi" bayrağı tutulur (onEscapeKeyDown kapanıştan ÖNCE çağrılır).
import { useRef, type KeyboardEvent, type ReactElement, type ReactNode } from 'react';
import { Popover, PopoverAnchor, PopoverContent, PopoverTrigger } from '@/components/coremetry/overlay';
import { cn } from '@/lib/cn';
import { TABBABLE, focusAfter } from './fbParts';

export interface PartPopoverProps {
  open: boolean;
  /** Tetikten açma isteği. */
  onOpen(): void;
  onClose(how: 'commit' | 'cancel'): void;
  /** Tetik (açar) ya da yalnız çapa (menüden açılan parça). */
  trigger: ReactElement;
  anchorOnly?: boolean;
  ariaLabel: string;
  className?: string;
  children: ReactNode;
}

export function PartPopover({ open, onOpen, onClose, trigger, anchorOnly, ariaLabel, className, children }: PartPopoverProps) {
  const cancelRef = useRef(false);
  const tabOutRef = useRef<'next' | 'prev' | null>(null);
  const anchorRef = useRef<HTMLElement | null>(null);
  const change = (o: boolean) => {
    if (o) { onOpen(); return; }
    const cancel = cancelRef.current;
    cancelRef.current = false;
    onClose(cancel ? 'cancel' : 'commit');
  };
  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    if (e.key !== 'Tab') return;
    const items = [...e.currentTarget.querySelectorAll<HTMLElement>(TABBABLE)];
    if (!items.length) return;
    const active = document.activeElement;
    if ((!e.shiftKey && active === items[items.length - 1]) || (e.shiftKey && active === items[0])) {
      e.preventDefault();
      tabOutRef.current = e.shiftKey ? 'prev' : 'next';
      change(false);
    }
  };
  const Anchor = anchorOnly ? PopoverAnchor : PopoverTrigger;
  return (
    <Popover open={open} onOpenChange={change}>
      <Anchor asChild ref={anchorRef as never}>{trigger}</Anchor>
      <PopoverContent align="start" sideOffset={4} role="dialog" aria-label={ariaLabel}
        className={cn('w-80 max-w-[calc(100vw-16px)] p-0', className)}
        onEscapeKeyDown={() => { cancelRef.current = true; }}
        // Arama / değer kutusu varsa odak ona (başlıktaki işleç düğmesine değil).
        onOpenAutoFocus={e => {
          const input = (e.target as HTMLElement | null)?.querySelector?.('input');
          if (input) { e.preventDefault(); input.focus(); }
        }}
        onCloseAutoFocus={e => {
          const dir = tabOutRef.current;
          tabOutRef.current = null;
          const a = anchorRef.current;
          if (!a) return;
          // Yalnız çapalı parça (menüden açılan): Radix'in geri vereceği tetik yok.
          if (!dir) { if (anchorOnly) { e.preventDefault(); a.focus(); } return; }
          e.preventDefault();
          if (dir === 'prev') a.focus(); else focusAfter(a);
        }}
        onKeyDown={onKeyDown}>
        {children}
      </PopoverContent>
    </Popover>
  );
}
