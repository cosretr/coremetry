// WindowedRows — uzun tablonun yalnız görünen satırlarını çizen <tbody>
// (operatör 2026-12-27: 2000'den fazla host'ta /hosts yavaş).
//
// `cv-row` ekran dışı satırın boyamasını atlar ama React satırı yine kurar: her
// tazeleme ve sayfaya sonradan gelen her okuma bütün satırları yeniden çiziyordu.
//
// Neden VirtualTable değil: o kendi kutusunu kaydırır; liste sayfasında
// (ListPage) sayfanın kendisi (`#content`) kaydırır. Burada pencere sayfa
// kaydırıcısına göre hesaplanır, tablo ve başlık çağıranın kalır.
//
// Pencere durumu BU bileşendedir: kaydırınca yalnız tbody yeniden çizilir.
import { useLayoutEffect, useEffect, useRef, useState, type ReactNode } from 'react';
import { useVirtualizer } from '@tanstack/react-virtual';

/** Bundan kısa liste olduğu gibi çizilir (kök CLAUDE.md: "Table > 100 rows"). */
export const WINDOW_FROM = 100;
const OVERSCAN = 15;

const space = (height: number) => ({ height });

export interface WindowedRowsProps<T> {
  rows: readonly T[];
  rowKey: (row: T) => string;
  /** Satır yüksekliği tahmini (DataTable ROW_H); gerçeği ilk çizimde ölçülür. */
  rowHeight: number;
  /** Klavye seçimi (dt.nav.selected): çizilmemiş satıra atlayınca görünüme getirir. */
  selected?: number;
  /** `<tr>`nin kendisi. windowed = satır pencerede çizildi (`cv-row` gerekmez). */
  children: (row: T, index: number, windowed: boolean) => ReactNode;
}

export function WindowedRows<T>({ rows, rowKey, rowHeight, selected = -1, children }: WindowedRowsProps<T>) {
  const body = useRef<HTMLTableSectionElement>(null);
  const on = rows.length > WINDOW_FROM;
  // Tablonun sayfa içindeki yeri ve gerçek satır yüksekliği (yoğunlukla değişir) ölçülür.
  const [top, setTop] = useState(0);
  const [rowH, setRowH] = useState(rowHeight);
  const measured = useRef(false);
  const scroller = () => (body.current?.closest('#content') ?? null) as HTMLElement | null;
  const win = useVirtualizer({
    count: on ? rows.length : 0,
    getScrollElement: scroller,
    estimateSize: () => rowH,
    getItemKey: i => rowKey(rows[i]),
    scrollMargin: top,
    overscan: OVERSCAN,
    // Kaydırıcı bağlanınca sayfa olduğu yerde kalsın (süzgeç kalkınca liste uzar).
    initialOffset: () => document.getElementById('content')?.scrollTop ?? 0,
    initialRect: { width: 0, height: 900 },
  });
  useLayoutEffect(() => {
    const box = scroller();
    if (!on || !body.current || !box) return;
    const y = Math.round(body.current.getBoundingClientRect().top - box.getBoundingClientRect().top + box.scrollTop);
    if (Math.abs(y - top) > 1) setTop(y);
    const h = body.current.querySelector('tr[data-row-idx]')?.getBoundingClientRect().height ?? 0;
    // İlkinde tam değer; sonra yalnız yoğunluk değişimi (satırlar arası piksel farkı döngü kurmasın).
    if (h > 0 && Math.abs(h - rowH) > (measured.current ? 2 : 0.5)) setRowH(h);
    measured.current ||= h > 0;
  });
  useLayoutEffect(() => { win.measure(); }, [rowH, win]);
  useEffect(() => {
    if (!on || selected < 0 || body.current?.querySelector(`tr[data-row-idx="${selected}"]`)) return;
    win.scrollToIndex(selected, { align: 'center' });
  }, [on, selected, win]);

  if (!on) return <tbody ref={body}>{rows.map((r, i) => children(r, i, false))}</tbody>;
  const items = win.getVirtualItems();
  const before = items.length ? items[0].start - top : 0;
  const after = items.length ? win.getTotalSize() - (items[items.length - 1].end - top) : rows.length * rowH;
  return (
    <tbody ref={body}>
      {before > 0 && <tr aria-hidden style={space(before)} />}
      {items.map(v => children(rows[v.index], v.index, true))}
      {after > 0 && <tr aria-hidden style={space(after)} />}
    </tbody>
  );
}
