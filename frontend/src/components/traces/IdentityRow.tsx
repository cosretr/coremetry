// IdentityRow — trace başlığının kimlik satırı (2026-12-30, onaylı mockup legacy-grafik-trace):
// operasyon, fonksiyon ve kanal kodu, bağlı trace'ler TEK satırda. Sığmayan çipler satırı
// büyütmez; "+N" hepsini tam değeriyle listeler. Çip yoksa satır hiç yer kaplamaz.
import { useCallback, useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import { Button } from '@/components/shadcn/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/coremetry/overlay';
import { tf, useLang, useT } from '@/lib/i18n';
import { cn } from '@/lib/cn';

export function IdentityRow({ children }: { /** `full`: pencerede tam değer. */ children: (full: boolean) => ReactNode }) {
  const tr = useT();
  const lang = useLang();
  const ref = useRef<HTMLDivElement>(null);
  const [hidden, setHidden] = useState(0);
  const [open, setOpen] = useState(false);
  // Satır tek satır yüksekliğinde kırpılır; alta düşen çip görünmez ve odak almaz.
  const measure = useCallback(() => {
    const el = ref.current;
    if (!el) return;
    const kids = [...el.children] as HTMLElement[];
    const top = kids[0]?.offsetTop ?? 0;
    let n = 0;
    for (const k of kids) {
      const out = k.offsetTop > top + 4;
      if (out) n++;
      k.style.visibility = out ? 'hidden' : '';
    }
    setHidden(n);
  }, []);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    measure();
    const ro = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(measure);
    ro?.observe(el);
    const mo = new MutationObserver(measure); // çipler ve adları sonradan gelir
    mo.observe(el, { childList: true, subtree: true, characterData: true });
    return () => { ro?.disconnect(); mo.disconnect(); };
  }, [measure]);
  return (
    <div className="trace-hdr__ids">
      <div ref={ref} className="trace-summary__ops" role="list" aria-label={tr('trace.hdr.identity')}>{children(false)}</div>
      {hidden > 0 && (
        <Popover open={open} onOpenChange={setOpen}>
          <PopoverTrigger asChild>
            <Button variant="outline" size="xs" data-testid="trace-ids-more" title={tf('trace.hdr.idsMore', lang, { n: hidden })}
              aria-label={tf('trace.hdr.idsMore', lang, { n: hidden })}>+{hidden}</Button>
          </PopoverTrigger>
          <PopoverContent align="end" className={cn('w-auto max-w-[min(560px,calc(100vw-32px))] max-h-96 overflow-y-auto')}>
            <div role="list" aria-label={tr('trace.hdr.identity')} className="trace-hdr__ids-list">{children(true)}</div>
          </PopoverContent>
        </Popover>
      )}
    </div>
  );
}
