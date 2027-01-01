// logsChips — filtre çubuğu FAZ 4 (Logs). Logs hapları (LogFilter) ile FilterBar
// ailesinin üç parçalı çipi (FilterPartChip) arasındaki köprü + taslak durumu.
// SAF; logsChips.test.ts.
//
// Logs'ta çipler log arka ucuna giden TEK sorgu dizgisine derlenir
// (compileSearch). Kural: değişmemiş bir hap HİÇ çevrilmez (taslak LogFilter[]
// tutar, yalnız düzenlenen hap çipten geri yazılır) → değişmemiş kümenin
// derlenmiş araması bayt-bayt aynı (logFilters.compileTable.test.ts).
// İşleçler: LogFilter'ın taşıyabildikleri (= ≠ şunlardan biri / hiçbiri, ≥ ≤,
// var / yok). İçerir (~) ve trace düzeyi !has Logs sorgusunda birebir karşılık
// bulmadığı için SUNULMAZ. URL'den gelen ters aralık (`NOT n:>="10"`) çip
// modelinde yok: "ham" çip olarak gösterilir (Kopyala / Kaldır), sorguda aynen.
import { api } from '@/lib/api';
import { chipToLogFilter, logFilterToChip, type LogFilter } from '@/lib/logFilters';
import type { FilterPartChip, FilterPartOp, FieldType } from '@/lib/filterChipExpr';
import type { FilterFieldSource } from '@/components/coremetry/FilterBar';

export const LOGS_OP_GROUPS: readonly FilterPartOp[][] = [['=', '!=', 'in', '!in'], ['>=', '<='], ['exists', '!exists']];

/** Alana sunulan işleçler (her alan için aynı — bugünkü düzenleyici gibi); mevcut işleç hep listede. */
export function logsOpsFor(_key: string, current?: FilterPartOp): FilterPartOp[][] {
  const groups = LOGS_OP_GROUPS.map(g => [...g]);
  if (current && !groups.some(g => g.includes(current))) groups.push([current]);
  return groups;
}

const NUMERIC = new Set(['long', 'integer', 'short', 'byte', 'double', 'float', 'half_float', 'scaled_float', 'unsigned_long', 'number']);
/** /api/logs/fields türü → işleç başlığındaki tür adı. */
export function logsFieldType(types: Record<string, string>, key: string): FieldType {
  return NUMERIC.has((types[key] ?? '').toLowerCase()) ? 'number' : 'text';
}

export interface LogsPart {
  chip: FilterPartChip;
  /** Çip modelinde karşılığı yok (ters aralık): parçalar metin. */
  raw?: { opText: string; valueText: string };
}

export function logFilterToPart(f: LogFilter): LogsPart {
  const chip = logFilterToChip(f) as FilterPartChip;
  if (f.op && f.negated) return { chip, raw: { opText: `NOT ${f.op === 'gte' ? '≥' : '≤'}`, valueText: f.value } };
  return { chip };
}

const sameChip = (a: FilterPartChip, b: FilterPartChip) => JSON.stringify(a) === JSON.stringify(b);

/** Düzenlenen çip → hap. Çip değişmediyse eski hap AYNEN döner (derleme bayt-bayt aynı). */
export function partToLogFilter(next: FilterPartChip, prev?: LogFilter): LogFilter {
  if (prev && sameChip(next, logFilterToPart(prev).chip)) return prev;
  if (next.op === '!has' || next.op === '~' || next.op === '!~') {
    // Logs'ta sunulmaz; gelirse bugünkü eşleme (eşitlik) — düşürülmez.
    return chipToLogFilter({ ...next, op: next.op === '!~' ? '!=' : '=' });
  }
  return chipToLogFilter({ ...next, op: next.op });
}

const sig = (f: LogFilter) => JSON.stringify([f.key, f.value, f.negated, f.disabled, !!f.exists, f.values ?? null, f.op ?? null, !!f.pinned]);

/** Taslak uygulanan kümeyle aynı mı (sıra dahil). */
export function samePills(a: readonly LogFilter[], b: readonly LogFilter[]): boolean {
  return a.length === b.length && a.every((f, i) => sig(f) === sig(b[i]));
}

/** Taslaktaki her hap için "uygulanmadı" işareti: uygulanan kümede birebir karşılığı yok. */
export function pendingPills(draft: readonly LogFilter[], applied: readonly LogFilter[]): boolean[] {
  const have = new Set(applied.map(sig));
  return draft.map(f => !have.has(sig(f)));
}

/** Çip parçalarının ve "+ Filter ▾ → alan süzgeci"nin ortak alan / değer kaynağı.
 *  Değer önerisi bugünkü uç ve parametreler: `_terms_enum`, 20, pencere (since). */
export function logsChipSource(fields: readonly string[], types: Record<string, string>, since: string | undefined, applyHint: string, fieldsFailed = false): FilterFieldSource {
  return {
    fields: fields.map(key => ({ key })),
    fieldsFailed,
    opsFor: logsOpsFor,
    typeOf: key => logsFieldType(types, key),
    suggest: (key, q, signal) => api.logsFieldValues(key, q, 20, since, signal).then(r => (r?.values ?? []).map(value => ({ value }))),
    applyHint,
  };
}
