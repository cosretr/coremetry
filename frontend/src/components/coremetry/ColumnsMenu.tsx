// ColumnsMenu — tablo üstü sağdaki "Kolonlar ▾" (liste şablonu FAZ 3, mockup K4).
// Kolon göster/gizle, bu genişlikte sığmayanı göster, kolonları sıfırla. Durum
// DataTable'ın kendisi (lib/columnsMenu.ts ColumnsMenuSource; sayfa `dt`yi verir).
// Tetik burada: dört çağıran (Servisler, Host'lar, bağımlılık tabloları) aynı düğmeyi yazıyordu.
import { useState } from 'react';
import {
  DropdownMenu, DropdownMenuCheckboxItem, DropdownMenuContent, DropdownMenuItem,
  DropdownMenuLabel, DropdownMenuSeparator, DropdownMenuTrigger,
} from '@/components/coremetry/overlay';
import { Button } from '@/components/shadcn/button';
import { columnsMenuModel, type ColumnsMenuSource } from '@/lib/columnsMenu';
import { tf, useLang, useT } from '@/lib/i18n';

export function ColumnsMenu({ source }: { source: ColumnsMenuSource }) {
  const tn = useT();
  const lang = useLang();
  const [open, setOpen] = useState(false);
  const m = columnsMenuModel(source);
  return (
    <DropdownMenu open={open} onOpenChange={setOpen}>
      <DropdownMenuTrigger asChild>
        {/* +N = bu genişlikte sığmadığı için gizlenen kolon sayısı. */}
        <Button variant="secondary" size="xs" aria-haspopup="menu">
          {m.hiddenCount > 0 ? tf('columnsMenu.triggerHidden', lang, { n: m.hiddenCount }) : tn('columnsMenu.trigger')} ▾
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuLabel>{tn('columnsMenu.title')}</DropdownMenuLabel>
        {m.rows.map(r => (
          <DropdownMenuCheckboxItem key={r.id} checked={r.checked} disabled={r.locked}
            data-col={r.id}
            onSelect={e => e.preventDefault()}
            onCheckedChange={v => source.setColumnHidden(r.id, v !== true)}>
            {r.label}
            {r.locked && <span className="cell-faint ml-2">{tn('columnsMenu.identity')}</span>}
          </DropdownMenuCheckboxItem>
        ))}
        {m.didntFit.length > 0 && (
          <>
            <DropdownMenuSeparator />
            <DropdownMenuLabel>{tn('columnsMenu.didntFit')}</DropdownMenuLabel>
            {m.didntFit.map(c => (
              <DropdownMenuItem key={c.id} onSelect={() => source.setColumnShown(c.id, true)}>
                {tf('dataTable.menu.show', lang, { c: c.label })}
              </DropdownMenuItem>
            ))}
          </>
        )}
        <DropdownMenuSeparator />
        <DropdownMenuItem disabled={!m.resettable} onSelect={() => source.resetLayout()}>
          {tn('dataTable.menu.reset')}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
