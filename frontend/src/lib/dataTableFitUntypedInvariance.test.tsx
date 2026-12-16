// @vitest-environment jsdom
//
// Liste şablonu FAZ 3 — türsüz tabloların genişlik davranışı DEĞİŞMEZ. Hook
// düzeyinde: gerçek COLS setleri × dört kap × sürükleme var/yok × forceShow →
// dt.fit, FAZ 3 öncesi hook'un fitColumnWidths girdisiyle (aşağıda birebir
// kopya) aynı. Kalıcı kayıt da bugünkü biçim ({sig, widths, shown?}).
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { useDataTable, type ColumnDef, type DataTable } from '@/components/ui/DataTable';
import { defaultPriority, fitColumnWidths, fitFloor, pickFlexColumn } from './dataTable';
import { SERVICE_COLS } from './servicesTable';
import { TRACE_POD_COLS } from '@/pages/trace/tracePodCols';
import { getItem, dtWidthKey } from './storage';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const DEFAULT_W = 120;
const HIDDEN_AFFORD_PX = 76;
// FAZ 2'deki Services beyanı (türsüz): align'lar geri, tür alanları yok.
const UNTYPED_SERVICES = SERVICE_COLS.map(({ type: _t, minChars: _m, adornPx: _a, priority: _p, ...c }) =>
  (c.id === 'name' ? c : { ...c, align: 'right' as const }));
const SLOW_QUERIES_LIKE: ColumnDef<unknown>[] = [
  { id: 'query', label: 'Query', flex: true, mono: true },
  { id: 'calls', label: 'Calls', width: 90, numeric: true },
  { id: 'totalMs', label: 'Total', width: 110, numeric: true },
  { id: 'p95', label: 'P95', width: 100, numeric: true, priority: 3 },
];
const USERS_LIKE: ColumnDef<unknown>[] = [
  { id: 'user', label: 'User', width: 220 },
  { id: 'email', label: 'Email', flex: true },
  { id: 'team', label: 'Team', width: 145 },
  { id: 'role', label: 'Role', width: 110 },
  { id: 'actions', label: 'Actions', width: 96, kind: 'actions' },
];
const SETS: [string, ColumnDef<unknown>[]][] = [
  ['tracePod', TRACE_POD_COLS as ColumnDef<unknown>[]],
  ['servicesUntyped', UNTYPED_SERVICES as ColumnDef<unknown>[]],
  ['slowQueriesLike', SLOW_QUERIES_LIKE],
  ['usersLike', USERS_LIKE],
];

// FAZ 3 öncesi hook'un girdisi (DataTable.tsx fit memo'su, birebir).
function legacyFit(visible: ColumnDef<unknown>[], colWidths: Record<string, number>, forced: Set<string>, px: number) {
  const flexId = pickFlexColumn(visible, DEFAULT_W);
  const last = visible[visible.length - 1];
  const wideActions = !!last && last.kind === 'actions' && (last.width ?? 0) >= HIDDEN_AFFORD_PX + 24;
  return fitColumnWidths(
    visible.map((c, i) => ({
      id: c.id,
      px: colWidths[c.id] ?? (c.flex ? null : c.width ?? DEFAULT_W),
      min: Math.min(fitFloor({ ...c, flex: c.flex || c.id === flexId }, DEFAULT_W), colWidths[c.id] ?? Infinity),
      pinned: colWidths[c.id] != null,
      flex: c.id === flexId && !c.flex,
      priority: defaultPriority(c, i === 0, c.id === flexId),
      forceShow: forced.has(c.id),
    })),
    0, px, wideActions ? 0 : HIDDEN_AFFORD_PX,
  );
}

let host: HTMLDivElement | null = null;
let root: Root | null = null;
let dt: DataTable<unknown> | null = null;
function Probe({ k, cols }: { k: string; cols: ColumnDef<unknown>[] }) {
  dt = useDataTable<unknown>({ storageKey: k, columns: cols, rows: [] });
  return null;
}
beforeEach(() => { localStorage.clear(); host = document.createElement('div'); document.body.appendChild(host); });
afterEach(() => { act(() => root?.unmount()); host?.remove(); host = null; root = null; dt = null; });

describe('türsüz tablo — dt.fit eski hesapla aynı', () => {
  for (const [name, cols] of SETS) {
    it(name, () => {
      act(() => { root = createRoot(host!); root.render(<MemoryRouter><Probe k={`inv-${name}`} cols={cols} /></MemoryRouter>); });
      expect(dt!.typed).toBe(false);
      for (const drag of [false, true]) {
        if (drag) act(() => dt!.resizeBy(dt!.visibleColumns[1].id, 40));
        for (const force of [false, true]) {
          if (force) act(() => dt!.setColumnShown(dt!.visibleColumns[dt!.visibleColumns.length - 1].id, true));
          for (const px of [1018, 1178, 1658, 2298, 700, 400]) {
            act(() => dt!.reportLayout(px, 0));
            expect(dt!.fit).toEqual(legacyFit(dt!.visibleColumns, dt!.colWidths, new Set(dt!.forcedShown), px));
          }
        }
      }
      // Kayıt biçimi bugünkü: byClass / hidden anahtarı yok.
      const stored = getItem<Record<string, unknown> | null>(dtWidthKey(`inv-${name}`), null)!;
      expect(Object.keys(stored).sort()).toEqual(['shown', 'sig', 'widths']);
    });
  }
});
