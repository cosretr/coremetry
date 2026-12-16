// ColumnsMenu — tablo üstü sağdaki "Kolonlar ▾" (liste şablonu FAZ 3, mockup K4).
// Kolon göster/gizle, bu genişlikte sığmayanı göster, kolonları sıfırla. Durum
// DataTable'ın kendisi (lib/columnsMenu.ts ColumnsMenuSource; sayfa `dt`yi verir).
// Tetik sayfanındır (`children(hiddenCount)`): sayfanın düğme diliyle aynı görünür.
import { useState, type ReactElement } from 'react';
import {
  DropdownMenu, DropdownMenuCheckboxItem, DropdownMenuContent, DropdownMenuItem,
  DropdownMenuLabel, DropdownMenuSeparator, DropdownMenuTrigger,
} from '@/components/coremetry/overlay';
import { columnsMenuModel, type ColumnsMenuSource } from '@/lib/columnsMenu';
import { tf, useLang, useT } from '@/lib/i18n';

export function ColumnsMenu({ source, children }: {
  source: ColumnsMenuSource;
  /** Tetik öğesi; `hiddenCount` = bu genişlikte sığmadığı için gizlenen kolon sayısı. */
  children: (hiddenCount: number) => ReactElement;
}) {
  const tn = useT();
  const lang = useLang();
  const [open, setOpen] = useState(false);
  const m = columnsMenuModel(source);
  return (
    <DropdownMenu open={open} onOpenChange={setOpen}>
      <DropdownMenuTrigger asChild>{children(m.hiddenCount)}</DropdownMenuTrigger>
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
