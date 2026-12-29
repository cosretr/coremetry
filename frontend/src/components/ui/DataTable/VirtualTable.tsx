import { useEffect, useRef, type ReactNode } from 'react';
import { useVirtualizer } from '@tanstack/react-virtual';
import { DataTableColgroup, DataTableHead, type DataTable } from './DataTable';
import { DataTableState, type DataTableStateProps } from './DataTableState';
import { ROW_H } from './rowHeight';

// VirtualTable — windowed rendering for a useDataTable table (v0.8.6 Phase 0).
//
// VirtualList windows a flat <div> list; this windows a real <table> so the
// shared sort/resize header (DataTableColgroup + DataTableHead) and
// table-layout:fixed column sizing keep working. It uses the spacer-row
// technique: one <tr> of height=offsetTop, the visible rows, one <tr> of
// height=offsetBottom — so only ~(visible + overscan) rows touch the DOM while
// the scrollbar still spans the full set. At 50k rows this holds 60fps where a
// plain sortedRows.map() (even with content-visibility) stutters.
//
// Rows are assumed UNIFORM height (the Coremetry house row is 36px) — fixed
// estimateSize avoids the measure-every-row layout thrash. The scroll container
// owns the height; the sticky header is styled via the .vt-scroll CSS rule.
//
// renderRow returns the <td> CELLS only; VirtualTable wraps them in the <tr>
// (applying useDataTable's rowProps for keyboard-nav selection + your optional
// rowClassName for severity tints).

export interface VirtualTableProps<T> {
  dt: DataTable<T>;
  // Pixel height of the scroll viewport. A number or any CSS length.
  // 'auto' (v0.10.726, Traces): yükseklik = içerik, kutu dikeyde HİÇ
  // kaydırmaz, sayfa (#content) kaydırır; yatay kaydırma kutuda kalır.
  // (v0.10.721'in 'fill' kipi 726'da kaldırıldı — operatör test ortamında
  // gördü: Dynatrace sayfayı kaydırır, kutuyu değil.)
  height: number | string;
  // v0.10.721/726 — değişince (mount hariç) liste başa döner: kutu
  // kaydırıyorsa scrollTop 0; kutu içerik kadarsa (sayfa kaydırır) kutu
  // görünüme getirilir — "Next"e basan operatör yeni sayfanın BAŞINI görür,
  // 50 satır yukarı kaydırmaz.
  scrollResetKey?: unknown;
  // Fixed row height in px. Match the real row height (default ROW_H — the
  // CSS `--row-h` twin, v0.10.933).
  rowHeight?: number;
  // Extra rows rendered above/below the viewport so fast scrolls don't blank.
  overscan?: number;
  // Leading non-data column widths (expand chevron / checkbox), mirrors
  // DataTableColgroup's `leading`.
  leading?: number[];
  // Leading header cell(s) for those columns.
  leadingHead?: ReactNode;
  // Render the <td> cells for one row.
  renderRow: (row: T, index: number) => ReactNode;
  // Stable per-row key — REQUIRED for correct reconciliation when rows reorder
  // (sort) or prepend (live tail). Defaults to the row index otherwise.
  getRowKey?: (row: T, index: number) => string | number;
  // Optional per-row class (e.g. 'log-error' severity tint) merged with the
  // rowProps className.
  rowClassName?: (row: T, index: number) => string | undefined;
  onRowClick?: (row: T, index: number) => void;
  className?: string;
  // v0.10.939 (tablo standardı T12) — satır YOKKEN tbody'nin tek satırı:
  // DataTableState (empty / no-match / loading / error + message /
  // onClearFilters / onRetry / skeletonRows). `leading` VirtualTable'ın
  // kendi dizisinden geçer (colSpan + iskelet hizası), trailing yok.
  // Verilmezse `{ kind: 'empty' }` — Traces gibi hiçbir şey vermeyen
  // tüketicinin boş hâli standart "Bu aralıkta veri yok" satırı. Satır
  // VARKEN çizilmez (bayat satırlar tazelenirken yerinde kalır). Eski
  // İngilizce 'No rows.' `vt-empty` hücresi + `emptyMessage` SİLİNDİ
  // (uyum katmanı yok; mesaj `state.message`).
  // v0.10.967 (dilim 5, P-1) — `state.detail` (+ `state.detailKey`) da
  // buradan geçer (CTA / Link satırın içinde); `colSpan` (P-2) geçilemez,
  // dt'yi VirtualTable verir.
  state?: Omit<DataTableStateProps<T>, 'dt' | 'leading' | 'trailing'>;
  // v0.10.1511 — DataTableHead's `renderLabel` hook, passed through (Traces
  // header column filters). The pure core's `label: string` stays.
  renderHeadLabel?: (c: DataTable<T>['columns'][number]) => ReactNode;
}

export function VirtualTable<T>({
  dt, height, rowHeight = ROW_H, overscan = 12,
  leading, leadingHead, renderRow, getRowKey, rowClassName, onRowClick, renderHeadLabel,
  className, state, scrollResetKey,
}: VirtualTableProps<T>) {
  const parentRef = useRef<HTMLDivElement>(null);
  const rows = dt.sortedRows;

  const virtualizer = useVirtualizer({
    count: rows.length,
    getScrollElement: () => parentRef.current,
    estimateSize: () => rowHeight,
    overscan,
    getItemKey: getRowKey ? (i) => getRowKey(rows[i], i) : undefined,
  });

  const items = virtualizer.getVirtualItems();
  const totalSize = virtualizer.getTotalSize();
  const padTop = items.length ? items[0].start : 0;
  const padBottom = items.length ? totalSize - items[items.length - 1].end : 0;
  // (v0.10.249'un GÖRÜNÜR kolon colSpan sayımı v0.10.939'ten beri
  // DataTableState'te: leading + dt.visibleColumns — aynı sayım.)
  // Klavye seçimi (j/k) sanal satıra kaydırır — useTableNav'ın
  // querySelector'ı mount edilmemiş satırı bulamaz.
  const selected = dt.nav.selected;
  useEffect(() => {
    if (selected >= 0 && selected < rows.length) virtualizer.scrollToIndex(selected, { align: 'auto' });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [selected]);
  // contain:strict yalnız sınırlı (sayısal) yükseklikte anlamlı; 'auto'
  // yükseklikte içeriği keser.
  const contain = typeof height === 'number' ? 'strict' : undefined;
  // v0.10.721/726 — sayfa/sıralama değişiminde başa dön (mount'ta değil:
  // ilk açılışta sayfa zaten tepede, kutuya kaydırmak şeridi gizlerdi).
  const resetSeen = useRef(false);
  useEffect(() => {
    const el = parentRef.current;
    if (!el || scrollResetKey === undefined) return;
    if (!resetSeen.current) { resetSeen.current = true; return; }
    if (typeof el.scrollTo === 'function') el.scrollTo({ top: 0 }); else el.scrollTop = 0;
    // Kutu kendisi dikey kaydırmıyorsa (yükseklik = içerik) sayfa kaydırıcısını
    // kutunun başına getir. jsdom scrollIntoView taşımaz → koruma.
    // Kutunun başı zaten görünürse dokunma: açılışta anahtar bir kez daha değişince
    // (Traces) sayfa kendiliğinden aşağı kayıp hacim şeridini gizliyordu.
    // Yalnız sade kabukta; klasik davranış aynen.
    const portTop = el.closest('#content, .page-body')?.getBoundingClientRect().top ?? 0;
    if (document.documentElement.hasAttribute('data-sade-shell') && el.getBoundingClientRect().top > portTop) return;
    if (el.scrollHeight <= el.clientHeight + 1 && typeof el.scrollIntoView === 'function') {
      el.scrollIntoView({ block: 'start' });
    }
  }, [scrollResetKey]);

  return (
    <div
      ref={parentRef}
      className={['vt-scroll', className].filter(Boolean).join(' ')}
      style={{ height, overflow: 'auto', position: 'relative', contain }}>
      {/* v0.10.939 (tablo standardı T10) — sabit düzen sınıftan (`table.dt`). */}
      <table {...dt.tableProps} aria-rowcount={rows.length}>
        <DataTableColgroup dt={dt} leading={leading} />
        <DataTableHead dt={dt} leading={leadingHead} renderLabel={renderHeadLabel} />
        <tbody>
          {rows.length === 0 ? (
            // v0.10.939 (tablo standardı T12) — boş/yükleniyor/hata TABLONUN içinde.
            <DataTableState dt={dt} leading={leading} {...(state ?? { kind: 'empty' })} />
          ) : (
            <>
              {padTop > 0 && <tr aria-hidden style={{ height: padTop }} />}
              {items.map(vi => {
                const row = rows[vi.index];
                const { className: rpClass, ...rpRest } = dt.rowProps(vi.index, row);
                const cls = [rpClass, rowClassName?.(row, vi.index)].filter(Boolean).join(' ') || undefined;
                // v0.10.939 (tablo standardı T7) — getRowHref'li satırın
                // yedek fare işleyicisi rowProps'tan gelir (rpRest.onClick);
                // onRowClick verilmişse o kazanır.
                const linked = !!dt.getRowHref?.(row);
                return (
                  <tr
                    key={vi.key}
                    {...rpRest}
                    // v0.10.933 (tablo standardı T2) — onRowClick de satırı
                    // tıklanabilir yapar (imleç + hover globals.css'ten).
                    // v0.10.939 (T7) — href'li satır da (fare işleyicisi rowProps'ta).
                    data-row-action={onRowClick || linked ? true : undefined}
                    className={cls}
                    aria-rowindex={vi.index + 1}
                    aria-selected={dt.selection ? dt.selection.isSelected(row) : undefined}
                    style={{ height: rowHeight }}
                    onClick={onRowClick ? () => onRowClick(row, vi.index) : rpRest.onClick}>
                    {renderRow(row, vi.index)}
                  </tr>
                );
              })}
              {padBottom > 0 && <tr aria-hidden style={{ height: padBottom }} />}
            </>
          )}
        </tbody>
      </table>
    </div>
  );
}
