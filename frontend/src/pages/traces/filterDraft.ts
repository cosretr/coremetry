// filterDraft — filtre çubuğu FAZ 3 (Traces). SAF taslak / uygulanmış modeli.
// Sorgu ve URL UYGULANMIŞ durumdan okunur. 2026-12-18 (operatör) — karar 5
// "B: hepsi Ara ile" geri alındı: tamamlanmış her seçim taslağa yazılır ve
// sayfa onu aynı olayda uygular (Traces.tsx commitDraft); net değişiklik
// yoksa istek gitmez (netEqual). "Ara" (⌘Enter / Ctrl+Enter) bekleyeni
// uygular, yoksa aynı sorguyu yeniden koşar. Zaman aralığı ve görünüm
// seçimi bu modelin dışında (anında).
//
// Çip = DraftChip { expr, disabled?, pinned? }. `expr` URL'den gelen
// FilterExpr'in KENDİSİDİR: dokunulmamış çip özgün ifadeyi bayt bayt korur,
// çevrilemeyen ("ham") çip de aynen uygulanır. Devre dışı çip uygulanmış
// duruma yazılmaz; bayraklar URL'ye girmez (oturumluk — açık soru 5).
import type { FilterExpr } from '@/lib/types';
import { filterKey } from '@/lib/filterQuery';

export interface TracesBasic {
  service: string;
  search: string;
  op: string;
  minMs: string;
  maxMs: string;
  hasError: boolean;
  rootOnly: boolean;
  requireServices: string[];
}

export interface DraftChip {
  expr: FilterExpr;
  disabled?: boolean;
  pinned?: boolean;
}

export interface TracesFilterState {
  basic: TracesBasic;
  chips: DraftChip[];
}

/** Hızlı süzgeçler (bugünkü liste; mockup'taki http.status_code = 500 açık soru 15). */
export const TRACES_QUICK_FILTERS: FilterExpr[] = [
  { k: 'status_code', op: '=', v: ['error'] },
  { k: 'kind', op: '=', v: ['server'] },
  { k: 'http.method', op: '=', v: ['POST'] },
];
/** Değer tohumları (sunucu önerisine ek); düz çubuk ve gruplu kurucu aynı listeyi kullanır. */
export const FILTER_SUGGESTED_VALUES: Record<string, string[]> = {
  'kind': ['internal', 'server', 'client', 'producer', 'consumer'],
  'status_code': ['ok', 'error', 'unset'],
  'http.method': ['GET', 'POST', 'PUT', 'DELETE', 'PATCH'],
  'db.system': ['postgresql', 'mysql', 'redis', 'mongodb', 'elasticsearch'],
};

export const EMPTY_BASIC: TracesBasic = {
  service: '', search: '', op: '', minMs: '', maxMs: '', hasError: false, rootOnly: false, requireServices: [],
};

/** Açılış / yeniden kurulum: taslak = uygulanmış (bekleyen değişiklik yok). */
export function fromApplied(basic: TracesBasic, filters: readonly FilterExpr[]): TracesFilterState {
  return { basic: { ...basic, requireServices: [...basic.requireServices] }, chips: filters.map(expr => ({ expr })) };
}

/** Uygulanacak çipler: devre dışılar düşer, kalanların ifadesi AYNEN. */
export function appliedFilters(s: TracesFilterState): FilterExpr[] {
  return s.chips.filter(c => !c.disabled).map(c => c.expr);
}

function basicEqual(a: TracesBasic, b: TracesBasic): boolean {
  return a.service === b.service && a.search === b.search && a.op === b.op
    && a.minMs === b.minMs && a.maxMs === b.maxMs
    && a.hasError === b.hasError && a.rootOnly === b.rootOnly
    && a.requireServices.join('\u001f') === b.requireServices.join('\u001f');
}

function keyCounts(list: readonly FilterExpr[]): Map<string, number> {
  const m = new Map<string, number>();
  for (const f of list) { const k = filterKey(f); m.set(k, (m.get(k) ?? 0) + 1); }
  return m;
}

/** Taslak uygulanmışla NET olarak aynı mı (çip sırası önemsiz; devre dışı yok sayılır). */
export function netEqual(draft: TracesFilterState, basic: TracesBasic, filters: readonly FilterExpr[]): boolean {
  if (!basicEqual(draft.basic, basic)) return false;
  const a = keyCounts(appliedFilters(draft));
  const b = keyCounts(filters);
  if (a.size !== b.size) return false;
  for (const [k, n] of a) if (b.get(k) !== n) return false;
  return true;
}

export interface PendingMarks {
  service: boolean;
  /** Operasyon yuvası: seçilen op ya da yazılan arama terimi. */
  operation: boolean;
  duration: boolean;
  hasError: boolean;
  rootOnly: boolean;
  /** Taslaktaki çip başına: uygulanmış durumda karşılığı yok (ya da devre dışı bırakıldı). */
  chips: boolean[];
}

export function pendingMarks(draft: TracesFilterState, basic: TracesBasic, filters: readonly FilterExpr[]): PendingMarks {
  const d = draft.basic;
  const applied = keyCounts(filters);
  const chips = draft.chips.map(c => {
    const k = filterKey(c.expr);
    const has = (applied.get(k) ?? 0) > 0;
    if (has) applied.set(k, (applied.get(k) ?? 0) - 1);
    return c.disabled ? has : !has;
  });
  return {
    service: d.service !== basic.service,
    operation: d.op !== basic.op || d.search !== basic.search,
    duration: d.minMs !== basic.minMs || d.maxMs !== basic.maxMs,
    hasError: d.hasError !== basic.hasError,
    rootOnly: d.rootOnly !== basic.rootOnly,
    chips,
  };
}

export function patchBasic(s: TracesFilterState, patch: Partial<TracesBasic>): TracesFilterState {
  return { ...s, basic: { ...s.basic, ...patch } };
}

/**
 * Servis yuvasından seçim (operatörün kuyruğu 2026-12-18). Servis A'dan
 * BAŞKA bir B'ye geçince A'nın listesinden SEÇİLEN operasyon (`op`) aynı
 * durum değişikliğinde düşer: B'de o ad büyük olasılıkla yok, liste
 * nedensiz boş dönüyordu. Servis temizlenince (tüm servisler) op KALIR:
 * seçici servissiz filo geneli arar (operationNames(undefined, …)), seçilen
 * ad orada da geçerli bir tam eşleşme süzgecidir. Tüm servisler → B
 * (daraltma) da op'u korur. Yazılan metin (`search`) ve çipler (sorgu
 * kutusundaki `name = …` dahil) hiç düşmez. Servis + op'u birlikte yazan
 * yollar (grup satırı tıkı, URL, kayıtlı görünüm) bunu çağırmaz.
 */
export function pickService(s: TracesFilterState, service: string): { state: TracesFilterState; droppedOp: string } {
  const prev = s.basic.service;
  const drop = !!s.basic.op && !!prev && !!service && service !== prev;
  return {
    state: patchBasic(s, drop ? { service, op: '' } : { service }),
    droppedOp: drop ? s.basic.op : '',
  };
}

export interface RemovedChip { index: number; chip: DraftChip }

/** × — çipi kaldırır; Geri al için konumuyla döner. */
export function removeChipAt(s: TracesFilterState, i: number): { state: TracesFilterState; removed: RemovedChip | null } {
  const chip = s.chips[i];
  if (!chip) return { state: s, removed: null };
  return { state: { ...s, chips: s.chips.filter((_, j) => j !== i) }, removed: { index: i, chip } };
}

/** Geri al — çipi aynı konuma koyar (liste kısaldıysa sona). */
export function restoreChip(s: TracesFilterState, r: RemovedChip): TracesFilterState {
  const chips = [...s.chips];
  chips.splice(Math.min(r.index, chips.length), 0, r.chip);
  return { ...s, chips };
}

export function replaceChip(s: TracesFilterState, i: number, chip: DraftChip): TracesFilterState {
  if (i < 0 || i >= s.chips.length) return s;
  return { ...s, chips: s.chips.map((c, j) => (j === i ? chip : c)) };
}

/** Aynı anahtar + işleç varsa günceller (bayraklar kalır), yoksa ekler — bugünkü upsertFilter. */
export function upsertChip(s: TracesFilterState, expr: FilterExpr): TracesFilterState {
  const i = s.chips.findIndex(c => c.expr.k === expr.k && c.expr.op === expr.op);
  if (i >= 0) return replaceChip(s, i, { ...s.chips[i], expr });
  return { ...s, chips: [...s.chips, { expr }] };
}

/**
 * Satırdan "Mevcut süzgece ekle": aynı alandaki etkin `=` / IN çipine değer
 * eklenir, çip IN olur (karar 8). Yoksa yeni `=` çipi.
 */
export function mergeRowValue(s: TracesFilterState, key: string, value: string): TracesFilterState {
  const i = s.chips.findIndex(c => !c.disabled && c.expr.k === key && (c.expr.op === '=' || c.expr.op === 'IN'));
  if (i < 0) return upsertChip(s, { k: key, op: '=', v: [value] });
  const cur = s.chips[i].expr.v;
  if (cur.includes(value)) return s;
  return replaceChip(s, i, { ...s.chips[i], expr: { k: key, op: 'IN', v: [...cur, value] } });
}

/**
 * Sütun başlığı süzgeci etkin çip listesini yeniden yazar (applyColFilter).
 * Değişmeyen ifadelerin bayrakları korunur; devre dışı çipler sonda kalır.
 */
export function withEnabledFilters(s: TracesFilterState, next: readonly FilterExpr[]): TracesFilterState {
  const pool = s.chips.filter(c => !c.disabled);
  const used = new Set<number>();
  const chips: DraftChip[] = next.map(expr => {
    const k = filterKey(expr);
    const j = pool.findIndex((c, idx) => !used.has(idx) && filterKey(c.expr) === k);
    if (j < 0) return { expr };
    used.add(j);
    return { ...pool[j], expr };
  });
  return { ...s, chips: [...chips, ...s.chips.filter(c => c.disabled)] };
}
