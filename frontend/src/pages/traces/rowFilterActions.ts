// rowFilterActions — filtre çubuğu FAZ 3, "sonuç satırından ekleme" (mockup
// filtre-cubugu.html rowItems). Saf eşleme: bir Traces tablo hücresi →
// "= değer" / "≠ değer" (ve uygunsa "Mevcut süzgece ekle") eylemleri. Eylem
// TASLAĞA yazılır (B modeli): sorgu yalnız Ara ile, öteki çip düzenlemeleri
// gibi. Servis ve operasyon "=" yuvaya gider (çubuktaki Servis / Operasyon),
// hata durumu "Yalnız hata" anahtarına; ≠ ve öznitelik sütunları çip olur.
import type { FilterExpr, TraceRow } from '@/lib/types';
import { filterKey } from '@/lib/filterQuery';
import { mergeRowValue, patchBasic, type TracesBasic, type TracesFilterState } from './filterDraft';

export type RowFilterAction =
  | { kind: 'basic'; op: '='; patch: Partial<TracesBasic> }
  | { kind: 'chip'; op: '=' | '!='; expr: FilterExpr }
  | { kind: 'merge'; op: 'in'; key: string; value: string; values: string[] };

export interface CellFilter {
  /** Menü başlığı: alan adı (öznitelik anahtarı ya da sabit sütunun süzgeç anahtarı). */
  key: string;
  value: string;
  actions: RowFilterAction[];
}

// Süreli / sayılı / zaman sütunları menü almaz (≥ / ≤ mockup'ta; bu dilimde yok).
const NO_FILTER = new Set(['time', 'duration', 'spans']);

/** Hücre → eylemler; değeri olmayan hücre ya da süzülemeyen sütun null. */
export function cellFilter(colId: string, row: TraceRow, s: TracesFilterState): CellFilter | null {
  if (NO_FILTER.has(colId)) return null;
  if (colId === 'service') {
    const v = row.serviceName;
    if (!v) return null;
    return { key: 'service.name', value: v, actions: [
      { kind: 'basic', op: '=', patch: { service: v } },
      { kind: 'chip', op: '!=', expr: { k: 'service.name', op: '!=', v: [v] } },
    ] };
  }
  if (colId === 'operation') {
    const v = row.rootName;
    if (!v) return null;
    return { key: 'name', value: v, actions: [
      { kind: 'basic', op: '=', patch: { op: v, search: '' } },
      { kind: 'chip', op: '!=', expr: { k: 'name', op: '!=', v: [v] } },
    ] };
  }
  if (colId === 'status') {
    // Sağlıklı satırda sinyal yok (hücre boş); hatalıda "Yalnız hata".
    return row.hasError ? { key: 'status', value: 'ERROR', actions: [{ kind: 'basic', op: '=', patch: { hasError: true } }] } : null;
  }
  const v = row.extras?.[colId] ?? '';
  if (!v) return null;
  const actions: RowFilterAction[] = [];
  const cur = s.chips.find(c => !c.disabled && c.expr.k === colId && (c.expr.op === '=' || c.expr.op === 'IN'));
  if (cur && !cur.expr.v.includes(v)) actions.push({ kind: 'merge', op: 'in', key: colId, value: v, values: [...cur.expr.v, v] });
  actions.push({ kind: 'chip', op: '=', expr: { k: colId, op: '=', v: [v] } });
  actions.push({ kind: 'chip', op: '!=', expr: { k: colId, op: '!=', v: [v] } });
  return { key: colId, value: v, actions };
}

/** Eylemi taslağa uygular (saf). "=" aynı alandaki etkin = / IN çipinin yerine geçer. */
export function applyRowAction(s: TracesFilterState, a: RowFilterAction): TracesFilterState {
  if (a.kind === 'basic') return patchBasic(s, a.patch);
  if (a.kind === 'merge') return mergeRowValue(s, a.key, a.value);
  const fk = filterKey(a.expr);
  if (s.chips.some(c => filterKey(c.expr) === fk)) {
    return { ...s, chips: s.chips.map(c => (filterKey(c.expr) === fk ? { ...c, disabled: undefined } : c)) };
  }
  if (a.op === '=') {
    const i = s.chips.findIndex(c => !c.disabled && c.expr.k === a.expr.k && (c.expr.op === '=' || c.expr.op === 'IN'));
    if (i >= 0) return { ...s, chips: s.chips.map((c, j) => (j === i ? { ...c, expr: a.expr } : c)) };
  }
  return { ...s, chips: [...s.chips, { expr: a.expr }] };
}
