// filterChipExpr — filtre çubuğu FAZ 3 (Traces). İki süzgeç modeli arasında
// SAF dönüştürücü:
//   · FilterExpr (lib/types.ts) — /traces'in URL'i, kayıtlı görünümler ve
//     sunucu bunu taşır; 13 işleç (LIKE, EXISTS, NOT HAS, > < …).
//   · FilterChip (lib/filterChips.ts) — coremetry/FilterBar ailesinin çip
//     modeli; 10 işleç (~, exists, in …). Aile ona yalnız `!has`'ı ekler
//     (FilterPartOp): trace düzeyi hariç tutma ("hiçbir span'de yok") —
//     span düzeyindeki NOT IN ile AYNI ŞEY DEĞİL, ona eşlenmez.
//
// Kural: kayıpsız çevrilemeyen hiçbir şey sessizce düşmez ya da sessizce
// dönüşmez. exprToChip `{ ok: false, reason }` döndürür; çağıran ifadeyi
// AYNEN uygulamaya devam eder ("ham" çip). chipToExpr toplamdır. Geçerli her
// FilterExpr için chipToExpr(exprToChip(e).chip) ≡ e (test çiviler).
//
// Yazılan `>` / `<` (karar 7): modelde yok. Tamsayı alanında tamsayı değerle
// kayıpsız karşılığı var (`> 499` ≡ `≥ 500`); başka her durumda açık hata.
// URL'den gelen `>` / `<` çevrilmez (ham çip, aynen uygulanır).
import type { FilterExpr, FilterOp as ExprOp } from './types';
import type { FilterChip, FilterOp as ChipOp } from './filterChips';
import { parseInlineFilter } from './filterQuery';

/** Ailenin işleçleri: çip modelinin 10 işleci + trace düzeyi `!has`. */
export type FilterPartOp = ChipOp | '!has';
/** Çip modeli + `!has`. FilterChip bu tipe atanabilir (Logs değişmeden kullanır). */
export type FilterPartChip = Omit<FilterChip, 'op'> & { op: FilterPartOp };

export type ConvertReason = 'NOT_CONVERTIBLE_CMP' | 'BAD_ARITY' | 'UNKNOWN_OP';
export type ExprToChip =
  | { ok: true; chip: FilterPartChip }
  | { ok: false; reason: ConvertReason; expr: FilterExpr };

const SINGLE: Partial<Record<ExprOp, FilterPartOp>> = {
  '=': '=', '!=': '!=', 'LIKE': '~', 'NOT LIKE': '!~', '>=': '>=', '<=': '<=',
};
const LIST: Partial<Record<ExprOp, FilterPartOp>> = { 'IN': 'in', 'NOT IN': '!in', 'NOT HAS': '!has' };
const NOVAL: Partial<Record<ExprOp, FilterPartOp>> = { 'EXISTS': 'exists', 'NOT EXISTS': '!exists' };

const TO_EXPR: Record<FilterPartOp, ExprOp> = {
  '=': '=', '!=': '!=', '~': 'LIKE', '!~': 'NOT LIKE', '>=': '>=', '<=': '<=',
  'in': 'IN', '!in': 'NOT IN', '!has': 'NOT HAS', 'exists': 'EXISTS', '!exists': 'NOT EXISTS',
};

export const isListPartOp = (op: FilterPartOp) => op === 'in' || op === '!in' || op === '!has';
export const isNoValuePartOp = (op: FilterPartOp) => op === 'exists' || op === '!exists';
/** Değer listesiyle (çoklu seçim) düzenlenen işleçler: = ≠ in !in !has. */
export const isMultiValuePartOp = (op: FilterPartOp) => op === '=' || op === '!=' || isListPartOp(op);

/** FilterExpr → çip; kayıpsız değilse nedeniyle reddeder (asla düşürmez). */
export function exprToChip(e: FilterExpr): ExprToChip {
  const v = Array.isArray(e.v) ? e.v : [];
  const single = SINGLE[e.op];
  if (single) {
    return v.length === 1 ? { ok: true, chip: { key: e.k, op: single, value: v[0] } } : { ok: false, reason: 'BAD_ARITY', expr: e };
  }
  const list = LIST[e.op];
  if (list) {
    return v.length >= 1 ? { ok: true, chip: { key: e.k, op: list, values: [...v] } } : { ok: false, reason: 'BAD_ARITY', expr: e };
  }
  const noval = NOVAL[e.op];
  if (noval) {
    // Değer taşıyan EXISTS geçerli bir ifade değil; değeri atmak kayıp olurdu.
    return v.length === 0 ? { ok: true, chip: { key: e.k, op: noval } } : { ok: false, reason: 'BAD_ARITY', expr: e };
  }
  if (e.op === '>' || e.op === '<') return { ok: false, reason: 'NOT_CONVERTIBLE_CMP', expr: e };
  return { ok: false, reason: 'UNKNOWN_OP', expr: e };
}

/** Çip → FilterExpr (toplam). Sunum bayrakları (pinned / disabled) girmez. */
export function chipToExpr(c: FilterPartChip): FilterExpr {
  const op = TO_EXPR[c.op];
  if (isNoValuePartOp(c.op)) return { k: c.key, op, v: [] };
  if (isListPartOp(c.op)) return { k: c.key, op, v: [...(c.values ?? [])] };
  return { k: c.key, op, v: [c.value ?? ''] };
}

// ── Alan türü (istemci tablosu; sunucu tür vermiyor — açık soru 1) ──────────
export type FieldType = 'text' | 'number' | 'set';
const INT_KEYS = new Set(['http.status_code', 'span.http.status_code', 'http.response.status_code']);
const NUMBER_KEYS = new Set(['duration_ms', ...INT_KEYS]);
const SET_KEYS = new Set(['kind', 'status_code', 'status']);
/** Her span'de dolu alanlar: var / yok hep aynı sonucu verir (karar 6). */
const ALWAYS_PRESENT = new Set([
  'service.name', 'resource.service.name', 'name', 'operation', 'kind', 'status_code', 'status', 'duration_ms', 'trace_id',
]);

export function fieldType(key: string): FieldType {
  if (NUMBER_KEYS.has(key)) return 'number';
  if (SET_KEYS.has(key)) return 'set';
  return 'text';
}
export const isAlwaysPresentField = (key: string) => ALWAYS_PRESENT.has(key);

const EQ_GROUP: FilterPartOp[] = ['=', '!=', 'in', '!in'];
const BY_TYPE: Record<FieldType, FilterPartOp[][]> = {
  text: [EQ_GROUP, ['~', '!~'], ['exists', '!exists']],
  number: [EQ_GROUP, ['>=', '<='], ['exists', '!exists']],
  set: [EQ_GROUP, ['exists', '!exists']],
};

/**
 * Alana uyan işleçler, menü grupları hâlinde. Her span'de dolu alanda var /
 * yok yok (karar 6). Çipin MEVCUT işleci listede hep durur (ör. metin alanda
 * yazılmış ≥ çipi bozulmaz; `!has` yalnız mevcutsa görünür — açık soru 2).
 */
export function opsForField(key: string, current?: FilterPartOp): FilterPartOp[][] {
  const always = isAlwaysPresentField(key);
  const groups = BY_TYPE[fieldType(key)]
    .map(g => g.filter(op => !(always && isNoValuePartOp(op)) || op === current))
    .filter(g => g.length > 0);
  if (current && !groups.some(g => g.includes(current))) groups.push([current]);
  return groups;
}

/** Karar 8: ikinci değerle = → in, ≠ → !in; tek değere inince geri döner. */
export function normalizeArity(op: FilterPartOp, n: number): FilterPartOp {
  if (n > 1) return op === '=' ? 'in' : op === '!=' ? '!in' : op;
  if (n === 1) return op === 'in' ? '=' : op === '!in' ? '!=' : op;
  return op;
}

const NEGATE: Partial<Record<FilterPartOp, FilterPartOp>> = {
  '=': '!=', '!=': '=', '~': '!~', '!~': '~', 'exists': '!exists', '!exists': 'exists', 'in': '!in', '!in': 'in',
};
/** Tersi; aralık (≥ ≤) ve trace düzeyi `!has` ters çevrilmez → null. */
export const negateOp = (op: FilterPartOp): FilterPartOp | null => NEGATE[op] ?? null;

/** Çipi tek değerli ya da listeli yazıma kurar (değerler op'a göre yerleşir). */
export function chipWith(key: string, op: FilterPartOp, values: string[]): FilterPartChip {
  if (isNoValuePartOp(op)) return { key, op };
  if (isListPartOp(op)) return { key, op, values: [...values] };
  return { key, op, value: values[0] ?? '' };
}
/** Çipin değer listesi (tek değerli işleçte tek öğe, var / yok'ta boş). */
export function chipValues(c: FilterPartChip): string[] {
  if (isNoValuePartOp(c.op)) return [];
  if (isListPartOp(c.op)) return [...(c.values ?? [])];
  return c.value === undefined ? [] : [c.value];
}

// ── Yazılan karşılaştırma ve satır içi ifade ────────────────────────────────

export type TypedCmp =
  | { ok: true; chip: FilterPartChip }
  | { ok: false; reason: 'NOT_CONVERTIBLE_CMP' };

/** Yazılan `>` / `<`: tamsayı alanında tamsayı değer → ≥ v+1 / ≤ v-1; değilse hata. */
export function typedCmpToChip(key: string, op: '>' | '<', value: string): TypedCmp {
  const t = value.trim();
  if (!INT_KEYS.has(key) || !/^-?\d+$/.test(t)) return { ok: false, reason: 'NOT_CONVERTIBLE_CMP' };
  const n = Number(t);
  if (!Number.isSafeInteger(n)) return { ok: false, reason: 'NOT_CONVERTIBLE_CMP' };
  return { ok: true, chip: { key, op: op === '>' ? '>=' : '<=', value: String(op === '>' ? n + 1 : n - 1) } };
}

export type ExpressionParse =
  | { kind: 'ok'; chip: FilterPartChip }
  /** Kayıpsız çevrildi (`>` → `≥`): kutuda "şuna çevrildi" satırı görünür. */
  | { kind: 'converted'; chip: FilterPartChip; from: '>' | '<' }
  | { kind: 'error'; reason: ConvertReason; op: string };

/**
 * Alan kutusuna yazılan ifade (`http.status_code=500`, `k in a,b`, `k > 499`).
 * Ayrıştırıcı bugünkü FilterQueryBox'unki (parseInlineFilter); sonuç
 * dönüştürücüden geçer. İfade değilse null (kutu alan araması olarak kalır).
 */
export function parseExpression(text: string): ExpressionParse | null {
  const e = parseInlineFilter(text);
  if (!e) return null;
  if (e.op === '>' || e.op === '<') {
    const r = typedCmpToChip(e.k, e.op, e.v[0] ?? '');
    return r.ok ? { kind: 'converted', chip: r.chip, from: e.op } : { kind: 'error', reason: r.reason, op: e.op };
  }
  const r = exprToChip(e);
  if (!r.ok) return { kind: 'error', reason: r.reason, op: e.op };
  const op = normalizeArity(r.chip.op, chipValues(r.chip).length);
  return { kind: 'ok', chip: op === r.chip.op ? r.chip : chipWith(r.chip.key, op, chipValues(r.chip)) };
}

const INLINE_OP: Record<FilterPartOp, string> = {
  '=': '=', '!=': '!=', '~': '~', '!~': '!~', '>=': '>=', '<=': '<=',
  'in': ' in ', '!in': ' not in ', '!has': ' not has ', 'exists': ' exists', '!exists': ' not exists',
};

/**
 * Kopyala biçimi: "+ Süzgeç" kutusuna geri yapıştırılabilen satır içi yazım.
 * `exact` = parseInlineFilter bu metinden AYNI ifadeyi geri kuruyor mu
 * (anahtarda boşluk / işleç, IN değerinde virgül → hayır; çağıran bunu söyler).
 * formatChip ÇAĞRILMAZ: KEY_RE dışı anahtarda hata fırlatır.
 */
export function formatInline(c: FilterPartChip): { text: string; exact: boolean } {
  const op = INLINE_OP[c.op];
  const text = isNoValuePartOp(c.op) ? `${c.key}${op}`
    : isListPartOp(c.op) ? `${c.key}${op}${(c.values ?? []).join(',')}`
      : `${c.key}${op}${c.value ?? ''}`;
  const back = parseInlineFilter(text);
  const want = chipToExpr(c);
  const exact = !!back && back.k === want.k && back.op === want.op
    && back.v.length === want.v.length && back.v.every((x, i) => x === want.v[i]);
  return { text, exact };
}
