// @vitest-environment jsdom
//
// defaultHidden.contract.test.tsx — 2026-12-18 (Services: Team / Last seen
// varsayılan gizli). Türlü tabloda `defaultHidden` kolon açılışta gizli;
// operatör açarsa seçim kalıcı (`unhidden`), yeniden mount'ta açık kalır;
// sıfırlama varsayılana döner. Kayıtlı `hidden` seçimi imza değişse de kalır.
import { describe, it, expect, afterEach, beforeEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { useDataTable, type DataTable, type ColumnDef } from './index';

let host: HTMLDivElement | null = null;
let root: Root | null = null;
afterEach(() => {
  act(() => { root?.unmount(); });
  host?.remove();
  root = null; host = null;
});
beforeEach(() => { try { localStorage.clear(); } catch { /* jsdom */ } });

interface Row { name: string; n: number }
const COLS: ColumnDef<Row>[] = [
  { id: 'name', label: 'Service', type: 'entity', width: 200, sortValue: r => r.name },
  { id: 'n', label: 'N', type: 'number', width: 80, sortValue: r => r.n },
  { id: 'team', label: 'Team', type: 'message', width: 120, defaultHidden: true },
  { id: 'seen', label: 'Seen', type: 'time', width: 120, defaultHidden: true, sortValue: r => r.n },
];

function mountHook(): { get: () => DataTable<Row> } {
  let dt: DataTable<Row> | null = null;
  function Probe() {
    dt = useDataTable<Row>({ storageKey: 'dh-test', columns: COLS, rows: [] });
    return null;
  }
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  act(() => { root!.render(<MemoryRouter><Probe /></MemoryRouter>); });
  return { get: () => dt! };
}
function remount() {
  act(() => { root?.unmount(); });
  host?.remove();
  return mountHook();
}

describe('defaultHidden', () => {
  it('açılışta gizli; açınca kalıcı; sıfırlama varsayılana döner', () => {
    let h = mountHook();
    expect([...h.get().userHidden].sort()).toEqual(['seen', 'team']);
    expect(h.get().shownColumns.map(c => c.id)).toEqual(['name', 'n']);
    act(() => { h.get().setColumnHidden('seen', false); });
    expect(h.get().shownColumns.map(c => c.id)).toEqual(['name', 'n', 'seen']);
    h = remount();
    expect(h.get().shownColumns.map(c => c.id)).toEqual(['name', 'n', 'seen']);
    act(() => { h.get().setColumnHidden('seen', true); });
    expect(h.get().shownColumns.map(c => c.id)).toEqual(['name', 'n']);
    act(() => { h.get().setColumnHidden('team', false); });
    act(() => { h.get().resetLayout(); });
    expect([...h.get().userHidden].sort()).toEqual(['seen', 'team']);
  });
  it('kayıtlı gizli seçim imza değişse de korunur', () => {
    localStorage.setItem('dt.dh-test.widths', JSON.stringify({ sig: 'older-columns', widths: { name: 999 }, hidden: ['n'], hv: 1, unhidden: ['team'] }));
    const h = mountHook();
    expect(h.get().shownColumns.map(c => c.id)).toEqual(['name', 'team']);
    expect(h.get().colWidths).toEqual({});
  });
  // İnceleme bulgusu (2026-12-18): `hv` işaretsiz ESKİ kayıtta bayat imzalı
  // gizli liste geri gelmez (her türlü tabloda).
  it('işaretsiz eski kayıt: bayat imzalı gizli liste uygulanmaz', () => {
    localStorage.setItem('dt.dh-test.widths', JSON.stringify({ sig: 'older-columns', widths: {}, hidden: ['n'] }));
    const h = mountHook();
    expect(h.get().shownColumns.map(c => c.id)).toEqual(['name', 'n']);
  });
});
