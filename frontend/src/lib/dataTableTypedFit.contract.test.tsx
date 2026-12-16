// @vitest-environment jsdom
//
// Liste şablonu FAZ 3 — türlü tablo sözleşmesi (gerçek mount; jsdom'da düzen
// yok, ölçüm dt.reportLayout ile elle):
//   • türsüz tablonun sürükleme kaydı bayt bayt bugünkü ({sig, widths})
//   • türlü tabloda 1440'ta sürükleme yalnız byClass.m'ye; 1920'ye geçince l
//     yüklenir, m'ye çapraz yazım yok; mount yazmaz
//   • kimlik gizlenemez; gizlenen kolonun başlığı yok, gövde hücresi CSS'le düşer
//   • resetLayout hepsini temizler; HeadMenu "+N" yalnız sığmayanı sayar
//   • trace ID türü hücrede kopyala düğmesi
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { useDataTable, DataTableColgroup, DataTableHead, DataTableCell, type ColumnDef, type DataTable } from '@/components/ui/DataTable';
import { columnLayoutSig } from './dataTable';
import { getItem, dtWidthKey } from './storage';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

interface Row { id: string; name: string; n: number; tid: string }
const ROWS: Row[] = [{ id: '1', name: 'svc-a', n: 1, tid: 'abcdef0123456789' }];
const TYPED: ColumnDef<Row>[] = [
  { id: 'name', label: 'Service', width: 280, type: 'entity', sortValue: r => r.name },
  { id: 'n', label: 'Spans', width: 130, type: 'number', sortValue: r => r.n },
  { id: 'tid', label: 'Trace', width: 160, type: 'traceId' },
];
const UNTYPED: ColumnDef<Row>[] = [
  { id: 'name', label: 'Service', width: 280, sortValue: r => r.name },
  { id: 'n', label: 'Spans', width: 130, numeric: true, sortValue: r => r.n },
];

let host: HTMLDivElement | null = null;
let root: Root | null = null;
let dt: DataTable<Row> | null = null;
function Probe({ k, cols }: { k: string; cols: ColumnDef<Row>[] }) {
  dt = useDataTable<Row>({ storageKey: k, columns: cols, rows: ROWS });
  return (
    <div className="table-wrap">
      <table {...dt.tableProps}>
        <DataTableColgroup dt={dt} />
        <DataTableHead dt={dt} />
        <tbody>{dt.sortedRows.map(r => (
          <tr key={r.id}>{dt!.visibleColumns.map(c => <DataTableCell key={c.id} dt={dt!} col={c.id} row={r}
            value={c.id === 'name' ? r.name : c.id === 'n' ? String(r.n) : r.tid} />)}</tr>
        ))}</tbody>
      </table>
    </div>
  );
}
const mount = (k: string, cols: ColumnDef<Row>[]) =>
  act(() => { root = createRoot(host!); root.render(<MemoryRouter><Probe k={k} cols={cols} /></MemoryRouter>); });
const stored = (k: string) => getItem<Record<string, unknown> | null>(dtWidthKey(k), null);
const setVw = (px: number) => act(() => {
  Object.defineProperty(window, 'innerWidth', { configurable: true, value: px });
  window.dispatchEvent(new Event('resize'));
});

beforeEach(() => {
  localStorage.clear();
  Object.defineProperty(window, 'innerWidth', { configurable: true, value: 1440 });
  host = document.createElement('div');
  document.body.appendChild(host);
});
afterEach(() => { act(() => root?.unmount()); host?.remove(); host = null; root = null; dt = null; });

describe('türsüz tablo kaydı bugünkü gibi', () => {
  it('sürükleme {sig, widths} yazar; byClass / hidden yok', () => {
    mount('u1', UNTYPED);
    act(() => dt!.resizeBy('n', 8));
    expect(JSON.stringify(stored('u1'))).toBe(JSON.stringify({ sig: columnLayoutSig(UNTYPED), widths: { n: 138 } }));
  });
});

describe('türlü tablo — sınıf bazlı kayıt', () => {
  it('mount yazmaz; 1440 sürükleme yalnız byClass.m; 1920 l yükler, çapraz yazım yok', () => {
    localStorage.setItem(dtWidthKey('t1'), JSON.stringify({ sig: columnLayoutSig(TYPED), widths: { name: 300 } }));
    mount('t1', TYPED);
    expect(dt!.typed).toBe(true);
    expect(dt!.colWidths).toEqual({ name: 300 }); // eski düz kayıt m sınıfında okunur
    expect(stored('t1')).toEqual({ sig: columnLayoutSig(TYPED), widths: { name: 300 } });
    act(() => dt!.resizeBy('name', 8));
    expect(stored('t1')).toEqual({ sig: columnLayoutSig(TYPED), widths: { name: 300 }, byClass: { m: { name: 308 } } });
    setVw(1920);
    expect(dt!.colWidths).toEqual({ name: 300 }); // l: eski widths yedeği
    act(() => dt!.resizeBy('name', 16));
    expect(stored('t1')).toEqual({
      sig: columnLayoutSig(TYPED), widths: { name: 300 }, byClass: { m: { name: 308 }, l: { name: 316 } },
    });
    setVw(1440);
    expect(dt!.colWidths).toEqual({ name: 308 });
  });

  it('kimlik gizlenemez; gizlenen kolonun başlığı yok, gövde hücresi CSS kuralında', () => {
    mount('t2', TYPED);
    act(() => dt!.setColumnHidden('name', true));
    expect(dt!.userHidden.size).toBe(0);
    act(() => dt!.setColumnHidden('n', true));
    expect([...dt!.userHidden]).toEqual(['n']);
    expect((stored('t2') as { hidden?: string[] }).hidden).toEqual(['n']);
    expect([...host!.querySelectorAll('thead th')].map(th => th.textContent?.replace(/[↕▲▼⋯]/g, '').trim()))
      .not.toContain('Spans');
    const css = [...document.head.querySelectorAll('style[data-dt-fit]')].map(s => s.textContent).join('\n');
    expect(css).toMatch(/td:nth-child\(2\):nth-last-child\(2\)/);
    // "+N" yalnız sığmayanı sayar.
    expect(dt!.fitHidden.size).toBe(0);
    expect(host!.querySelector('.dt-hidden-cols')).toBeNull();
  });

  it('resetLayout genişlik, sınıflar, shown ve hidden\'ı temizler', () => {
    mount('t3', TYPED);
    act(() => dt!.resizeBy('name', 8));
    act(() => dt!.setColumnHidden('n', true));
    act(() => dt!.setColumnShown('tid', true));
    act(() => dt!.resetLayout());
    expect(stored('t3')).toEqual({ sig: columnLayoutSig(TYPED), widths: {} });
    expect(dt!.userHidden.size + dt!.forcedShown.size + Object.keys(dt!.colWidths).length).toBe(0);
  });

  it('HeadMenu ⋯: yalnız kullanıcı gizlemesi varken "Reset columns" etkin ve onu temizler', () => {
    mount('t5', TYPED);
    act(() => dt!.setColumnHidden('n', true));
    expect(host!.querySelector('th.dt-menu-host--dirty')).not.toBeNull();
    const trigger = host!.querySelector('.dt-menu button') as HTMLButtonElement;
    act(() => trigger.click());
    const reset = ([...document.querySelectorAll('[role="menuitem"]')] as HTMLElement[])
      .find(i => i.textContent === 'Reset columns')!;
    expect(reset.getAttribute('aria-disabled')).toBeNull();
    act(() => reset.click());
    expect(dt!.userHidden.size).toBe(0);
  });

  it('trace ID türü: değer + kopyala düğmesi; sayı türü sağa (num)', () => {
    mount('t4', TYPED);
    const tds = host!.querySelectorAll('tbody td');
    expect(tds[2].querySelector('.cell-copy .copy-btn')).not.toBeNull();
    expect(tds[2].textContent).toContain('abcdef0123456789');
    expect(tds[1].className).toContain('num');
    expect(host!.querySelectorAll('thead th')[1].className).toContain('num');
  });
});
