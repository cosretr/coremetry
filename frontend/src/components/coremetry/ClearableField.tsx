import { useRef, type ReactNode } from 'react';
import { XIcon } from 'lucide-react';
import { Button } from '@/components/shadcn/button';
import { cn } from '@/lib/cn';
import { tf, useLang } from '@/lib/i18n';

// ClearableField — süzgeç alanının seçili hâli: alan boyanır, değer kalın okunur, tam
// değer ipucunda ("Ekip: Ödeme"), sağdaki × yalnız o süzgeci kaldırır. Seçili değilken
// çocuk olduğu gibi durur. Alan (select / input / düğme) çağıranındır.
// Vurgu rengi KAPTA çözülür (--set-*): ikincil düğme --accent-bg'yi kendi üstünde saydam yapar
// (sadeControls.css), doğrudan okunursa seçili düğme boyanmaz.
const SET = '[--set-bg:var(--accent-bg)] [--set-line:var(--accent-border)] [&_:is(select,input,button[aria-haspopup])]:border-(--set-line)! [&_:is(select,input,button[aria-haspopup])]:bg-(--set-bg)! '
  + '[&_:is(select,input,button[aria-haspopup])]:pr-7! [&_:is(select,input,button[aria-haspopup])]:font-medium '
  + '[&_select~svg]:hidden';
// Telefonda alan panel satırını doldurur; × alanın içinde kalır.
const PHONE = 'max-sm:[&>:first-child]:w-full';

export function ClearableField({ label, value, onClear, children }: {
  label: string;
  /** Okunur değer; boş = süzgeç yok. */
  value: string;
  onClear: () => void;
  children: ReactNode;
}) {
  const lang = useLang();
  const box = useRef<HTMLSpanElement>(null);
  const on = value !== '';
  return (
    <span ref={box} data-clearable="" data-filter-set={on || undefined} title={on ? `${label}: ${value}` : undefined}
      className={cn('relative inline-flex min-w-0', PHONE, on && SET)}>
      {children}
      {on && (
        <Button variant="ghost" size="icon-xs" className="absolute top-1/2 right-1 -translate-y-1/2"
          aria-label={tf('filterField.clear', lang, { f: label })}
          onClick={() => {
            onClear();
            // × kaybolur; odak alana döner.
            box.current?.querySelector<HTMLElement>('select, input, button[aria-haspopup]')?.focus();
          }}>
          <XIcon aria-hidden="true" />
        </Button>
      )}
    </span>
  );
}
