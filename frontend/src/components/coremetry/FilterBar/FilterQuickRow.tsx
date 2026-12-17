// FilterQuickRow — filtre çubuğu FAZ 3 (mockup filtre-cubugu.html `.quick` +
// `.colsend`, fitQuick). Hızlı süzgeç satırı ile sütun düğmesi TEK satırda ve
// satır asla sarmaz: hızlı çipler solda, sığmayanlar sondan "+N ▾" menüsüne
// girer; sağda `end` yuvası (sayfanın "Sütunlar (N) ▾" düğmesi). Dar ekranda
// (≤640 px) `end` gizlenir, çip gizlenmez, satır yatay kayar (CSS:
// .fb-quick, .fb-quick-end).
import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import { Button } from '@/components/shadcn/button';
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/coremetry/overlay';
import { tf, useLang } from '@/lib/i18n';
import { cn } from '@/lib/cn';

export interface QuickItem {
  key: string;
  label: string;
  title?: string;
  className?: string;
  onSelect(): void;
}

export interface FilterQuickRowProps {
  label: string;
  items: QuickItem[];
  end?: ReactNode;
  className?: string;
  'data-tour'?: string;
}

const NARROW = '(max-width: 640px)';
const GAP = 6;
const MORE_W = 52;

/**
 * Kaç çip sığar (saf): hepsi sığarsa hepsi; değilse "+N ▾" düğmesine yer
 * bırakarak baştan sığan en çok çip. Ölçü yoksa (avail ≤ 0, jsdom) hepsi.
 */
export function fitCount(widths: readonly number[], avail: number, moreW = MORE_W, gap = GAP): number {
  if (avail <= 0) return widths.length;
  const total = widths.reduce((a, w) => a + w, 0) + gap * Math.max(0, widths.length - 1);
  if (total <= avail) return widths.length;
  let used = moreW;
  let k = 0;
  for (const w of widths) {
    if (used + gap + w > avail) break;
    used += gap + w;
    k++;
  }
  return k;
}

const isNarrow = () => typeof window !== 'undefined' && typeof window.matchMedia === 'function' && window.matchMedia(NARROW).matches;

export function FilterQuickRow({ label, items, end, className, ...rest }: FilterQuickRowProps) {
  const lang = useLang();
  const listRef = useRef<HTMLDivElement>(null);
  // null = ölçülüyor (hepsi çizilir); sayı = görünen çip sayısı.
  const [visible, setVisible] = useState<number | null>(null);
  const [moreOpen, setMoreOpen] = useState(false);
  const sig = items.map(i => i.key).join('|');

  useLayoutEffect(() => { setVisible(null); }, [sig]);
  useLayoutEffect(() => {
    if (visible !== null) return;
    const el = listRef.current;
    if (!el || isNarrow()) { setVisible(items.length); return; }
    const widths = Array.from(el.querySelectorAll<HTMLElement>('[data-quick-chip]')).map(c => c.offsetWidth);
    setVisible(fitCount(widths, el.clientWidth));
  }, [visible, items.length]);
  useEffect(() => {
    const el = listRef.current;
    if (!el || typeof ResizeObserver === 'undefined') return;
    let w = el.clientWidth;
    const ro = new ResizeObserver(() => {
      if (el.clientWidth !== w) { w = el.clientWidth; setVisible(null); }
    });
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  const shown = visible ?? items.length;
  const hidden = items.slice(shown);
  return (
    <div className={cn('fb-quick', className)} {...rest}>
      <div ref={listRef} className="fb-quick-list">
        <span className="fb-quick-l">{label}</span>
        {items.map((it, i) => (
          <Button key={it.key} size="xs" variant="outline" className={cn('mono', it.className)} title={it.title}
            data-quick-chip="" hidden={i >= shown} onClick={it.onSelect}>
            {it.label}
          </Button>
        ))}
        {hidden.length > 0 && (
          <DropdownMenu open={moreOpen} onOpenChange={setMoreOpen} modal={false}>
            <DropdownMenuTrigger asChild>
              <Button size="xs" variant="outline" className="fb-quick-more" aria-label={tf('fq.more', lang, { n: hidden.length })}
                title={hidden.map(h => h.label).join(', ')}>
                +{hidden.length} ▾
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="start" className="w-72">
              {hidden.map(it => (
                <DropdownMenuItem key={it.key} className="font-mono text-xs" title={it.title} onSelect={it.onSelect}>{it.label}</DropdownMenuItem>
              ))}
            </DropdownMenuContent>
          </DropdownMenu>
        )}
      </div>
      {end && <div className="fb-quick-end">{end}</div>}
    </div>
  );
}
