// coremetry/TabWithViews — altında birden çok görünüm olan ana sekme (operatör 2027-01-02):
// imleç üstüne gelince görünümler listelenir ve tek tıkla açılır. Sekmenin kendisine tık
// eskisi gibi. Dokunmada liste açılmaz; klavyede Aşağı ok açar. Açık liste hep tektir:
// hangisinin açık olduğunu şerit tutar (useTabMenu).
import { useCallback, useEffect, useRef, useState, type ComponentProps, type KeyboardEvent } from 'react';
import { Check, ChevronDown } from 'lucide-react';
import { Popover, PopoverAnchor, PopoverContent } from '@/components/coremetry/overlay';
import { Button } from '@/components/shadcn/button';
import { TabsTrigger } from '@/components/shadcn/tabs';

const OPEN_MS = 120;
const CLOSE_MS = 200;

export interface TabMenu {
  open: string | null;
  /** Gecikmeli aç (anahtar) ya da kapat (null): imleç geçerken titremez. */
  later(key: string | null): void;
  /** Hemen aç ya da kapat; bekleyen işi iptal eder. */
  now(key: string | null): void;
  /** Bekleyen açma / kapatmayı iptal eder. */
  hold(): void;
}

export function useTabMenu(): TabMenu {
  const [open, setOpen] = useState<string | null>(null);
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const hold = useCallback(() => clearTimeout(timer.current), []);
  const now = useCallback((key: string | null) => { clearTimeout(timer.current); setOpen(key); }, []);
  const later = useCallback((key: string | null) => {
    clearTimeout(timer.current);
    timer.current = setTimeout(() => setOpen(key), key ? OPEN_MS : CLOSE_MS);
  }, []);
  useEffect(() => hold, [hold]);
  return { open, later, now, hold };
}

export function TabWithViews<K extends string>({ menu, views, current, menuLabel, onPick, value, children, ...rest }: {
  menu: TabMenu;
  views: ReadonlyArray<{ value: K; label: string }>;
  /** Ekranda açık olan görünüm (başka sekmedeyse hiçbiri işaretlenmez). */
  current: K;
  menuLabel: string;
  onPick: (view: K) => void;
} & ComponentProps<typeof TabsTrigger>) {
  const open = menu.open === value;
  const tab = useRef<HTMLButtonElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const byKey = useRef(false);
  function items() { return [...(list.current?.querySelectorAll<HTMLElement>('[role="menuitemradio"]') ?? [])]; }
  const onListKey = (e: KeyboardEvent) => {
    const all = items();
    const at = all.indexOf(document.activeElement as HTMLElement);
    const to = e.key === 'ArrowDown' ? (at + 1) % all.length
      : e.key === 'ArrowUp' ? (Math.max(at, 0) - 1 + all.length) % all.length
      : e.key === 'Home' ? 0 : e.key === 'End' ? all.length - 1 : -1;
    if (to >= 0) { e.preventDefault(); all[to]?.focus(); }
    else if (e.key === 'Tab') menu.now(null);
  };
  return (
    <Popover open={open} onOpenChange={o => { if (!o) menu.now(null); }}>
      <PopoverAnchor asChild>
        <TabsTrigger {...rest} ref={tab} value={value} aria-haspopup="menu" aria-expanded={open}
          onPointerEnter={e => { if (e.pointerType === 'mouse') { byKey.current = false; menu.later(value); } }}
          onPointerLeave={e => { if (e.pointerType === 'mouse') menu.later(null); }}
          onPointerDown={() => menu.now(null)}
          onKeyDown={e => {
            if (e.key !== 'ArrowDown') return;
            e.preventDefault();
            byKey.current = true;
            if (open) items()[0]?.focus(); else menu.now(value);
          }}>
          {children}
          <ChevronDown aria-hidden className="size-3" />
        </TabsTrigger>
      </PopoverAnchor>
      <PopoverContent ref={list} role="menu" aria-label={menuLabel} align="start" className="flex w-auto min-w-40 flex-col p-1"
        onPointerEnter={menu.hold}
        onPointerLeave={e => { if (e.pointerType === 'mouse') menu.later(null); }}
        onKeyDown={onListKey}
        // İmleçle açılınca odak yerinde kalır (yazı alanından odak çalınmaz); klavyede listeye girer, kapanınca sekmeye döner.
        onOpenAutoFocus={e => { e.preventDefault(); if (byKey.current) items()[0]?.focus(); }}
        onCloseAutoFocus={e => { e.preventDefault(); if (byKey.current) tab.current?.focus(); byKey.current = false; }}>
        {views.map(v => (
          <Button key={v.value} variant="ghost" size="sm" role="menuitemradio" aria-checked={v.value === current} tabIndex={-1}
            className="w-full justify-between gap-4 has-[>svg]:px-3" onClick={() => { menu.now(null); onPick(v.value); }}>
            {v.label}
            {v.value === current && <Check aria-hidden />}
          </Button>
        ))}
      </PopoverContent>
    </Popover>
  );
}
