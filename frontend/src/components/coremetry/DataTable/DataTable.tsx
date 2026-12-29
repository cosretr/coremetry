// coremetry/DataTable — v0.10.1617 (shadcn Faz 1 R9, plan §6). Dondurulmuş
// API'nin (types.ts) Faz 1 gövdesi: bugünkü useDataTable + DataTableColgroup
// + DataTableHead + DataTableCell + DataTableState (ui/DataTable), `virtual`
// verilince VirtualTable. Kararı Traces dilimi verir (TanStack mı, bu mu);
// o gün yalnız bu dosya değişir. Prod tüketicisi yok.
import { Fragment, useRef, useState, type ReactNode } from 'react';
import { Ellipsis } from 'lucide-react';
import {
  useDataTable, DataTableHead, DataTableColgroup, DataTableCell, DataTableState, VirtualTable,
  type DataTableStateStaticProps,
} from '@/components/ui/DataTable';
import { Button } from '@/components/shadcn/button';
import { rowActivation } from '@/lib/a11y';
import { computeSortedRows } from '@/lib/dataTable';
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/coremetry/overlay/DropdownMenu';
import type { ColumnDef, DataTableProps } from './types';

const ACTIONS_W = 40;

export function DataTable<T>(props: DataTableProps<T>) {
  const { storageKey, columns, rows, sort, columnModel, selection, getRowHref, rowLinkReplace, onOpen, state, virtual, density, renderCell, renderHeader, rowActions, getRowKey, detail, pinnedRows, openRow, childRows, ariaLabel, contentVisibility } = props;
  const dt = useDataTable<T>({
    storageKey, columns, rows,
    initialSort: sort?.initial,
    sortIds: sort?.ids,
    sortUrlKey: sort?.urlKey,
    persistSort: !sort?.urlOnly,
    sortUrlOmitInitial: !!sort?.urlOnly,
    serverSort: !!sort?.server,
    server: sort?.server,
    onSortChange: sort?.onChange,
    columnModel,
    selection,
    getRowHref: getRowHref ? (r: T) => getRowHref(r) ?? null : undefined,
    rowLinkReplace,
    onOpen: onOpen ? (r: T) => onOpen(r) : undefined,
  });

  // Paylaşılan ⋯ menüsü: tek kök, çapa tıklanan satır düğmesinin konumuna
  // CSS değişkeniyle taşınır (inline style yok — inlineStyleRatchet).
  const anchorRef = useRef<HTMLSpanElement>(null);
  const returnTo = useRef<HTMLElement | null>(null);
  const [active, setActive] = useState<T | null>(null);
  const openActions = (row: T, el: HTMLElement) => {
    const r = el.getBoundingClientRect();
    anchorRef.current?.style.setProperty('--dt-menu-x', `${r.left}px`);
    anchorRef.current?.style.setProperty('--dt-menu-y', `${r.bottom}px`);
    returnTo.current = el;
    setActive(row);
  };
  const trailing = rowActions ? [ACTIONS_W] : undefined;

  const cell = (row: T, col: ColumnDef<T>): ReactNode => {
    if (renderCell) return <DataTableCell key={col.id} dt={dt} col={col.id} row={row}>{renderCell(row, col)}</DataTableCell>;
    const v = col.sortValue?.(row);
    return <DataTableCell key={col.id} dt={dt} col={col.id} row={row} value={v == null ? null : v} />;
  };
  // R15 (ADDITIVE): satır başına ad / id / devre dışı — verilmezse bugünkü
  // işaretleme birebir (aria-label = label, id ve disabled yok).
  const actionsCell = (row: T) => rowActions && (
    <td className="col-actions">
      <Button size="icon-xs" variant="ghost" aria-label={rowActions.triggerLabel?.(row) ?? rowActions.label} aria-haspopup="menu"
        id={rowActions.triggerId?.(row)} disabled={rowActions.isDisabled?.(row) || undefined}
        onClick={(e) => { e.stopPropagation(); openActions(row, e.currentTarget); }}>
        <Ellipsis />
      </Button>
    </td>
  );
  const keyOf = (row: T, i: number) => getRowKey?.(row, i) ?? selection?.getRowId(row) ?? String(i);
  const pinned = pinnedRows ?? [];
  // Satır + (açıksa) ayrıntı satırı. `i` = görsel sıra (sabitlenmiş satırlar
  // sıralananların ardından sayılır). openRow verilmezse bugünkü <tr> birebir.
  const span = dt.shownColumns.length + (rowActions ? 1 : 0);
  // Alt satırlar j/k sırasında değil: `i` negatif ve benzersiz (-1 = "seçili
  // satır yok", o yüzden -2'den başlar).
  let childIdx = -2;
  const childBody = (row: T): ReactNode => {
    if (!childRows?.isGroup(row) || !childRows.isOpen(row)) return null;
    const kids = computeSortedRows(childRows.rows(row), columns, dt.sort, !!sort?.server).slice(0, childRows.limit?.(row));
    const after = childRows.after?.(row);
    return (
      <>
        {kids.map(k => bodyRow(k, childIdx--))}
        {after && <tr data-dt-detail=""><td colSpan={span}>{after}</td></tr>}
      </>
    );
  };
  const bodyRow = (row: T, i: number) => {
    const rp = dt.rowProps(i, row);
    const open = openRow?.isOpen(row) ?? false;
    const group = childRows?.isGroup(row) ?? false;
    const act = group ? { ...rowActivation(() => childRows!.onToggle(row)), 'aria-expanded': childRows!.isOpen(row), 'data-row-action': true as const }
      : openRow?.onActivate ? rowActivation(() => openRow.onActivate!(row)) : undefined;
    return (
      <Fragment key={keyOf(row, i)}>
        <tr {...rp} {...act} className={[open ? 'row-selected' : rp.className, contentVisibility ? 'cv-row' : ''].filter(Boolean).join(' ') || undefined}>
          {dt.shownColumns.map(c => cell(row, c))}
          {actionsCell(row)}
        </tr>
        {/* R5 (G4): ayrıntı satırı — veri satırı DEĞİL (rowProps yok:
            tıklanmaz, seçilmez, sıralanmaz); tek hücre tüm genişlik. */}
        {detail?.isOpen(row) && (
          <tr data-dt-detail="">
            <td colSpan={span} className={detail.cellClassName?.(row)}>{detail.render(row)}</td>
          </tr>
        )}
        {childBody(row)}
      </Fragment>
    );
  };

  return (
    // dt-box: sütun sığdırmanın ölçtüğü kap (DataTableColgroup); tabanlar bile
    // sığmazsa tablo bu kutuda kayar, sayfa kaymaz.
    <div className="dt-box" data-density={density}>
      {virtual ? (
        // Faz 1 sınırı: VirtualTable'ın trailing kolonu yok → `virtual` kipinde
        // rowActions ÇİZİLMEZ (colgroup kayardı). Gövde kararı Traces diliminde.
        <VirtualTable dt={dt} height={virtual.height ?? 480} rowHeight={virtual.rowHeight} overscan={virtual.overscan}
          getRowKey={keyOf} renderHeadLabel={renderHeader}
          renderRow={(row) => <>{dt.shownColumns.map(c => cell(row, c))}</>}
          state={state} />
      ) : (
        <table {...dt.tableProps} aria-label={ariaLabel}>
          <DataTableColgroup dt={dt} trailing={trailing} />
          <DataTableHead dt={dt} renderLabel={renderHeader} trailing={rowActions ? <th className="col-actions" aria-label={rowActions.label} /> : undefined} />
          <tbody>
            {dt.sortedRows.length === 0 && pinned.length === 0
              ? <DataTableState dt={dt} trailing={trailing} {...state} />
              : <>
                  {dt.sortedRows.map((row, i) => bodyRow(row, i))}
                  {/* R15: sabitlenmiş satırlar sıralamanın DIŞINDA, hep sonda. */}
                  {pinned.map((row, j) => bodyRow(row, dt.sortedRows.length + j))}
                </>}
          </tbody>
        </table>
      )}
      {rowActions && !virtual && (
        <DropdownMenu open={active !== null} onOpenChange={(o) => { if (!o) setActive(null); }}>
          <DropdownMenuTrigger asChild>
            <span ref={anchorRef} aria-hidden="true" tabIndex={-1}
              className="pointer-events-none fixed top-(--dt-menu-y) left-(--dt-menu-x) size-0" />
          </DropdownMenuTrigger>
          {/* R15: odak düğmeye YALNIZ kimse taşımadıysa döner — öğenin
              eylemi odağı başka yere koyduysa (ör. açılan form) o kalır. */}
          <DropdownMenuContent align="start" onCloseAutoFocus={(e) => {
            e.preventDefault();
            const a = document.activeElement;
            if (!a || a === document.body || !a.isConnected) returnTo.current?.focus();
          }}>
            {active !== null && rowActions.items(active).map(it => (
              <DropdownMenuItem key={it.id} disabled={it.disabled} variant={it.danger ? 'destructive' : 'default'}
                onSelect={() => it.onSelect()}>
                {it.icon && <it.icon />}{it.label}
              </DropdownMenuItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>
      )}
    </div>
  );
}

/** Faz 2 dilim 1 R5 (G3): gerekçeli STATİK tablonun (shadcn `Table`, T1)
 *  durum satırı — loading / error / empty, `colSpan` çağırandan. Bugünkü
 *  `ui/DataTable` `DataTableState`'in statik kipinin aynısı (aynı metinler,
 *  aynı odak inişi); geçirilen sayfa ui/ içe aktarmadan kullanır. */
export function DataTableStateRow(props: DataTableStateStaticProps) {
  return <DataTableState {...props} />;
}
