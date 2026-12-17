// CellFilterMenu — filtre çubuğu FAZ 3, "sonuç satırından ekleme" (mockup
// filtre-cubugu.html rowItems, `.cf`). Hücrenin sağında küçük "+"; menü
// "= değer" / "≠ değer" (ve uygunsa "Mevcut süzgece ekle") sunar. Eylem
// çağıranın taslağına yazar; sorgu Ara ile. Hücrenin satır bağlantısı
// dokunulmaz: menü bağlantının kardeşi, tıklama / tuş olayları satıra
// kabarcıklanmaz (portal içeriği de React ağacında buradan geçer).
import { Fragment, useState, type SyntheticEvent } from 'react';
import { Button } from '@/components/shadcn/button';
import {
  DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuSeparator, DropdownMenuTrigger,
} from '@/components/coremetry/overlay';

export interface CellFilterItem {
  key: string;
  label: string;
  meta?: string;
  onSelect(): void;
  /** Süzgeç olmayan eylem (Değeri kopyala): üstüne ayraç çizilir. */
  separated?: boolean;
}

export interface CellFilterMenuProps {
  header: string;
  ariaLabel: string;
  items: CellFilterItem[];
}

const stop = (e: SyntheticEvent) => e.stopPropagation();

export function CellFilterMenu({ header, ariaLabel, items }: CellFilterMenuProps) {
  const [open, setOpen] = useState(false);
  if (!items.length) return null;
  return (
    <span className="cellf" onClick={stop} onKeyDown={stop} onMouseDown={stop} data-cell-filter="">
      <DropdownMenu open={open} onOpenChange={setOpen} modal={false}>
        <DropdownMenuTrigger asChild>
          <Button size="xs" variant="ghost" className="cellf-btn" aria-label={ariaLabel} title={ariaLabel}>+</Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-64">
          <DropdownMenuLabel className="truncate font-mono text-xs">{header}</DropdownMenuLabel>
          {items.map(it => (
            <Fragment key={it.key}>
              {it.separated && <DropdownMenuSeparator />}
              <DropdownMenuItem onSelect={it.onSelect}>
                <span className={it.separated ? 'truncate' : 'truncate font-mono'}>{it.label}</span>
                {it.meta && <span className="ml-auto truncate text-xs text-muted-foreground">{it.meta}</span>}
              </DropdownMenuItem>
            </Fragment>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>
    </span>
  );
}
