// rowFilterActions — filtre çubuğu FAZ 3, "sonuç satırından ekleme" (mockup
// filtre-cubugu.html rowItems). Saf eşleme: bir Traces tablo hücresi →
// "= değer" / "≠ değer" (ve uygunsa "Mevcut süzgece ekle") eylemleri. Eylem
// TASLAĞA yazılır (B modeli): sorgu yalnız Ara ile, öteki çip düzenlemeleri
// gibi. Servis ve operasyon "=" yuvaya gider (çubuktaki Servis / Operasyon),
// hata durumu "Yalnız hata" anahtarına; ≠ ve öznitelik sütunları çip olur.
// ≠ TRACE düzeyidir (NOT HAS: hiçbir span'de yok), sütun başlığı süzgeci
// (colFilter.ts) gibi: span düzeyi != satırı çoğu zaman listede bırakırdı.
import type { FilterExpr, TraceRow } from '@/lib/types';
import { filterKey } from '@/lib/filterQuery';
import { mergeRowValue, patchBasic, type TracesBasic, type TracesFilterState } from './filterDraft';

export type RowFilterAction =
  | { kind: 'basic'; op: '=' | '>=' | '<='; patch: Partial<TracesBasic> }
  | { kind: 'chip'; op: '='; expr: FilterExpr }
  | { kind: 'exclude'; op: '!has'; key: string; value: string }
  | { kind: 'merge'; op: 'in'; key: string; value: string; values: string[] };

export interface CellFilter {
  /** Menü başlığı: alan adı (öznitelik anahtarı ya da sabit sütunun süzgeç anahtarı). */
  key: string;
  value: string;
  actions: RowFilterAction[];
}

// Zaman ve span sayısı sütunları süzgeç karşılığı olmadığı için menü almaz.
const NO_FILTER = new Set(['time', 'spans']);

/** Hücre → eylemler; değeri olmayan hücre ya da süzülemeyen sütun null. */
export function cellFilter(colId: string, row: TraceRow, s: TracesFilterState): CellFilter | null {
  if (NO_FILTER.has(colId)) return null;
  if (colId === 'service') {
    const v = row.serviceName;
    if (!v) return null;
    return { key: 'service.name', value: v, actions: [
      { kind: 'basic', op: '=', patch: { service: v } },
      { kind: 'exclude', op: '!has', key: 'service.name', value: v },
    ] };
  }
  if (colId === 'operation') {
    const v = row.rootName;
    if (!v) return null;
    return { key: 'name', value: v, actions: [
      { kind: 'basic', op: '=', patch: { op: v, search: '' } },
      { kind: 'exclude', op: '!has', key: 'name', value: v },
    ] };
  }
  if (colId === 'duration') {
    // Süre yuvası tam ms alır: aşağı / yukarı yuvarlanır ki tıklanan satır hep içeride kalsın.
    const lo = Math.floor(row.durationMs), hi = Math.max(1, Math.ceil(row.durationMs));
    if (!Number.isFinite(lo)) return null;
    const { minMs, maxMs } = s.basic;
    const actions: RowFilterAction[] = [];
    // Öteki sınır yeni sınırla çelişirse temizlenir (sonuç hep boş olurdu).
    if (lo >= 1) actions.push({ kind: 'basic', op: '>=', patch: { minMs: String(lo), maxMs: maxMs && Number(maxMs) < lo ? '' : maxMs } });
    actions.push({ kind: 'basic', op: '<=', patch: { maxMs: String(hi), minMs: minMs && Number(minMs) > hi ? '' : minMs } });
    return { key: 'duration', value: `${row.durationMs} ms`, actions };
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
  actions.push({ kind: 'exclude', op: '!has', key: colId, value: v });
  return { key: colId, value: v, actions };
}

/** Eylemi taslağa uygular (saf). "=" aynı alandaki etkin = / IN çipinin yerine geçer. */
export function applyRowAction(s: TracesFilterState, a: RowFilterAction): TracesFilterState {
  if (a.kind === 'basic') return patchBasic(s, a.patch);
  if (a.kind === 'merge') return mergeRowValue(s, a.key, a.value);
  if (a.kind === 'exclude') return excludeRowValue(s, a.key, a.value);
  const fk = filterKey(a.expr);
  if (s.chips.some(c => filterKey(c.expr) === fk)) {
    return { ...s, chips: s.chips.map(c => (filterKey(c.expr) === fk ? { ...c, disabled: undefined } : c)) };
  }
  const i = s.chips.findIndex(c => !c.disabled && c.expr.k === a.expr.k && (c.expr.op === '=' || c.expr.op === 'IN'));
  if (i >= 0) return { ...s, chips: s.chips.map((c, j) => (j === i ? { ...c, expr: a.expr } : c)) };
  return { ...s, chips: [...s.chips, { expr: a.expr }] };
}

const EXCLUDE_OPS = new Set(['NOT HAS', '!=', 'NOT IN']);

/**
 * Değeri trace düzeyinde hariç tutar: aynı alandaki etkin hariç tutma çipleri
 * tek NOT HAS çipinde birleşir (colFilter.ts `exclude` ile aynı kural). Aynı
 * değeri isteyen yuva / `=` çipi kalkar, yoksa sonuç hep boş olurdu.
 */
function excludeRowValue(s: TracesFilterState, key: string, value: string): TracesFilterState {
  const mine = (c: TracesFilterState['chips'][number]) => !c.disabled && c.expr.k === key;
  const isEx = (c: TracesFilterState['chips'][number]) => mine(c) && EXCLUDE_OPS.has(c.expr.op);
  const vals = [...new Set([...s.chips.filter(isEx).flatMap(c => c.expr.v), value])];
  const at = s.chips.findIndex(isEx);
  const chip = { ...(at >= 0 ? s.chips[at] : {}), expr: { k: key, op: 'NOT HAS' as const, v: vals } };
  const chips = s.chips
    .map((c, j) => (j === at ? chip : c))
    .filter(c => c === chip || !(isEx(c) || (mine(c) && c.expr.op === '=' && c.expr.v[0] === value)));
  const basic = { ...s.basic };
  if (key === 'service.name' && basic.service === value) basic.service = '';
  if (key === 'name' && basic.op === value) basic.op = '';
  return { ...s, basic, chips: at >= 0 ? chips : [...chips, chip] };
}
