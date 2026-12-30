import { fmtPct } from '@/lib/utils';
import { useMemo, useRef, useState } from 'react';
import { SegmentedControl } from '@/components/ui';
import { profileValue } from '@/lib/profileMethods';
import { useLang, uiT } from '@/lib/i18n';
import type { FlameNode, ProfileFrameKind, ProfileUnit } from '@/lib/types';
import { flameToHotspots, flameCategoryBreakdown, type MethodHotspot } from '@/lib/flameHotspots';
import { KindBadge, BreakdownBar, kindLabel } from './KindBadge';
import { useDataTable, DataTableColgroup, DataTableHead, DataTableState } from '@/components/ui/DataTable';
import type { DataTableColumn } from '@/lib/dataTable';
import { fmtInt } from '@/lib/format/number';

// Method Hotspots — Dynatrace-style "which functions are
// heaviest, ignoring call site" table. Sits below the flame
// graph on /profile and is the second thing an operator scans
// after the flame. Sortable by Self / Total / Paths, filterable
// by name substring, capped at top 100 so a noisy profile
// doesn't lock the page.

const ROW_CAP = 100;

// Columns for the shared sortable + resizable DataTable primitive
// (v0.8.306 — replaces the hand-rolled SortHeader + sortHotspots
// pair). Self desc is the classic hotspot default; Method /
// Location gain sorting for free (asc-natural, nulls-last on
// missing locations).
const HOTSPOT_COLS: DataTableColumn<MethodHotspot>[] = [
  { id: 'method',   label: 'Method',   sortValue: h => h.name, naturalDir: 'asc', width: 380, minWidth: 160 },
  { id: 'location', label: 'Location', sortValue: h => h.file ? `${h.file}:${h.line ?? 0}` : null, naturalDir: 'asc', width: 220 },
  { id: 'self',     label: 'Self',     sortValue: h => h.self,  numeric: true, width: 130 },
  { id: 'total',    label: 'Total',    sortValue: h => h.total, numeric: true, width: 130 },
  { id: 'paths',    label: 'Paths',    sortValue: h => h.paths, numeric: true, width: 130 },
];

export function MethodHotspots({ root, unit = 'count' }: { root: FlameNode; unit?: ProfileUnit }) {
  const [filter, setFilter] = useState('');
  // Kind filter — operators chasing a lock-contention regression
  // want to see only Lock rows, not the CPU ones. 'all' is the
  // default; clicking a kind chip toggles it on; clicking the
  // active kind clears the filter.
  const [kindFilter, setKindFilter] = useState<ProfileFrameKind | 'all'>('all');
  // v0.10.967 — "Filtreleri temizle" kendini kaldırınca odak filtre kutusuna döner.
  const filterRef = useRef<HTMLInputElement>(null);

  const allHotspots = useMemo(() => flameToHotspots(root), [root]);
  const breakdown = useMemo(() => flameCategoryBreakdown(root), [root]);
  const totalValue = root.value || 1;

  const filtered = useMemo(() => {
    const f = filter.trim().toLowerCase();
    let list = allHotspots;
    if (kindFilter !== 'all') list = list.filter(h => h.kind === kindFilter);
    if (f) list = list.filter(h => h.name.toLowerCase().includes(f));
    return list;
  }, [allHotspots, filter, kindFilter]);

  // Shared sortable + resizable table. Client sort — the whole
  // profile is already in memory. ROW_CAP applies AFTER the sort so
  // the table keeps showing the top 100 by the active column.
  const dt = useDataTable<MethodHotspot>({
    storageKey: 'method-hotspots',
    columns: HOTSPOT_COLS,
    rows: filtered,
    initialSort: { id: 'self', dir: 'desc' },
  });
  const visible = useMemo(() => dt.sortedRows.slice(0, ROW_CAP), [dt.sortedRows]);

  // Bölüm profil hiç hotspot taşımıyorsa kendini gizler (ürün kararı, kalır).
  if (allHotspots.length === 0) return null;
  // v0.10.967 — tablo standardı T12 (ServiceAttrsPanel emsali): buraya
  // gelindiyse süzgeçsiz küme dolu; tablo boşsa onu boşaltan isim ya da tür
  // süzgecidir → "Eşleşme yok" tablonun İÇİNDE, başlık durur. Eskiden gövde
  // sessizce boş kalıyordu. Temizle = iki süzgecin başlangıç değeri.
  const clearFilters = () => { setFilter(''); setKindFilter('all'); };

  return (
    <div style={{
      marginTop: 16,
      background: 'var(--bg1)',
      border: '1px solid var(--border)',
      borderRadius: 8,
      padding: 12,
    }}>
      <BreakdownBar b={breakdown} />
      <div style={{ display: 'flex', alignItems: 'baseline', gap: 12, marginBottom: 6, flexWrap: 'wrap' }}>
        <span style={{ fontSize: 13, fontWeight: 700 }}>{uiT('ui.m.methodHotspots')}</span>
        <span style={{ fontSize: 11, color: 'var(--text3)' }}>
          {uiT('ui.m.shownOf', { a: visible.length, b: allHotspots.length })}
        </span>
      </div>
      {/* 2026-12-27 — süzgeçler kendi satırında, solda. */}
      <div className="controls">
        <input
          ref={filterRef}
          type="text"
          value={filter}
          onChange={e => setFilter(e.target.value)}
          placeholder={uiT('ui.m.filterByName')}
          style={{
            padding: '4px 10px', fontSize: 12,
            background: 'var(--field-bg)', color: 'var(--text)',
            border: '1px solid var(--border)', borderRadius: 4,
            width: 220,
          }}
        />
        <KindFilterChips cur={kindFilter} onChange={setKindFilter} />
      </div>
      <div className="table-wrap">
        <table {...dt.tableProps}>
          <DataTableColgroup dt={dt} />
          <DataTableHead dt={dt} />
          <tbody>
            {visible.length === 0 ? (
              <DataTableState dt={dt} kind="no-match" onClearFilters={clearFilters} returnFocusRef={filterRef} />
            ) : visible.map(h => (
              <HotspotRow key={h.name} h={h} totalValue={totalValue} unit={unit} />
            ))}
          </tbody>
        </table>
      </div>
      <div style={{ marginTop: 8, fontSize: 11, color: 'var(--text3)' }}>
        <b>{uiT('ui.m.self2')}</b> {uiT('ui.m.samplesWhereTheMethodWasThe')}{' '}
        <b>{uiT('ui.m.total3')}</b> {uiT('ui.m.samplesWhereTheMethodAppearedAnywhere')}{' '}
        <b>{uiT('ui.m.paths')}</b> {uiT('ui.m.distinctCallersThatReachedThisMethod')}
      </div>
    </div>
  );
}

function KindFilterChips({ cur, onChange }: {
  cur: ProfileFrameKind | 'all';
  onChange: (k: ProfileFrameKind | 'all') => void;
}) {
  const kinds: (ProfileFrameKind | 'all')[] = ['all', 'cpu', 'lock', 'io', 'sleep', 'gc'];
  // v0.10.1342 (K3 dilim B) — türler arasında TEK seçim → SegmentedControl
  // (eskiden seçili tür dolu birincildi: durum ≠ birincil). Seçili türe
  // yeniden tıklamak "All"a döner — eski davranış korunur.
  return (
    <SegmentedControl size="sm" aria-label={uiT('ui.m.frameKind')}
      value={cur}
      onChange={k => onChange(k === cur && k !== 'all' ? 'all' : k)}
      options={kinds.map(k => ({ value: k, label: k === 'all' ? uiT('ui.m.all') : kindLabel(k as ProfileFrameKind) }))} />
  );
}

function HotspotRow({ h, totalValue, unit }: { h: MethodHotspot; totalValue: number; unit: ProfileUnit }) {
  const selfPct = (h.self / totalValue) * 100;
  const totalPct = (h.total / totalValue) * 100;
  return (
    <tr className="cv-row">
      <td className="mono" title={h.name}>
        {h.name}<KindBadge kind={h.kind} />
      </td>
      <td className="mono cell-muted">
        {h.file ? `${h.file}${h.line ? `:${h.line}` : ''}` : '—'}
      </td>
      <td className="num"><Bar pct={selfPct} value={h.self} unit={unit} /></td>
      <td className="num"><Bar pct={totalPct} value={h.total} unit={unit} /></td>
      <td className="num">{fmtInt(h.paths)}</td>
    </tr>
  );
}

function Bar({ pct, value, unit }: { pct: number; value: number; unit: ProfileUnit }) {
  const lang = useLang();
  // Inline horizontal bar — width tracks the percentage so the
  // operator can eye-scan the column. Number on top of the bar
  // so the bar is a visual aid, not a replacement for the
  // numbers.
  const safe = Math.max(0, Math.min(100, pct));
  return (
    <div style={{ position: 'relative', minWidth: 110 }}>
      <div style={{
        position: 'absolute', inset: 0,
        background: 'linear-gradient(to right, var(--accent2) 0%, var(--accent2) ' + safe + '%, transparent ' + safe + '%)',
        opacity: 0.18,
        borderRadius: 2,
      }} />
      <span style={{ position: 'relative', fontSize: 11 }}>
        {profileValue(value, unit, lang)} <span style={{ color: 'var(--text3)' }}>({fmtPct(safe, 1)})</span>
      </span>
    </div>
  );
}
