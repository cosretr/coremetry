// coremetry/FilterBar/fbParts — filtre çubuğu FAZ 3. Ailenin ortak (bileşen
// olmayan) parçaları: işleç / tür adları, alan-değer kaynağı tipi, odak
// yardımcıları. Açılır parça kabı partShared.tsx'te.
import { t as tl, type Lang } from '@/lib/i18n';
import { normalizeArity, type ExpressionParse, type FieldType, type FilterPartOp } from '@/lib/filterChipExpr';

export type { FilterPartChip, FilterPartOp } from '@/lib/filterChipExpr';

const OP_ID: Record<FilterPartOp, string> = {
  '=': 'eq', '!=': 'ne', 'in': 'in', '!in': 'nin', '~': 'ct', '!~': 'nct',
  '>=': 'ge', '<=': 'le', 'exists': 'ex', '!exists': 'nex', '!has': 'nhas',
};
/** Menüdeki açık ad ("eşittir", "şunlardan biri" …). */
export const opName = (op: FilterPartOp, lang: Lang) => tl(`fb.op.${OP_ID[op]}`, lang);
/** Çipteki gösterim: = ≠ ≥ ≤ simgeyle, ötekiler adıyla (mockup). */
export function opShort(op: FilterPartOp, lang: Lang): string {
  if (op === '=') return '=';
  if (op === '!=') return '≠';
  if (op === '>=') return '≥';
  if (op === '<=') return '≤';
  return opName(op, lang);
}
export const typeName = (t: FieldType, lang: Lang) => tl(`fb.type.${t}`, lang);

export interface ValueOption { value: string; count?: number }
export interface FieldOption { key: string; count?: number }

/** Bir sayfanın alan / değer kaynağı — çip parçaları ve "+ Süzgeç" bunu paylaşır. */
export interface FilterFieldSource {
  /** Anahtar önerileri (sunucu keşfi + statik); sıralamayı bileşen yapar. */
  fields: FieldOption[];
  /** Anahtar okuması düştü: liste eksik. */
  fieldsFailed?: boolean;
  /** "Sık kullanılan" grubu. */
  commonKeys?: readonly string[];
  /** Alan seçicisi açılınca / kapanınca (anahtar keşfi yalnız açıkken). */
  onFieldsOpen?(open: boolean): void;
  opsFor(key: string, current?: FilterPartOp): FilterPartOp[][];
  typeOf(key: string): FieldType;
  /** Sunucu araması (gecikmeli, iptal edilebilir) — asla tam katalog. */
  suggest?(key: string, q: string, signal: AbortSignal): Promise<ValueOption[]>;
  seeds?(key: string): readonly string[];
  valueLabel?(key: string, value: string): string | undefined;
  parse?(text: string): ExpressionParse | null;
  /** Değer listesinin alt satırı (ör. "Ara ile gönderilir"). */
  applyHint?: string;
}

/** Bir parçanın taslağı (değer listesi açıkken). */
export interface ValueDraft { op: FilterPartOp; values: string[] }

export const TABBABLE = 'button:not([disabled]), [href], input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])';
const visible = (el: HTMLElement) => !el.closest('[hidden]') && !el.closest('[data-radix-popper-content-wrapper]');

/** Çapanın ardındaki ilk odaklanabilir öğe (açık parçalar sayılmaz). */
export function focusAfter(anchor: HTMLElement): void {
  const all = [...document.querySelectorAll<HTMLElement>(TABBABLE)].filter(visible);
  const i = all.indexOf(anchor);
  (all[i + 1] ?? anchor).focus();
}


/** Menü kapanırken odak başka bir açık parçaya geçtiyse onu geri çalma. */
export function keepFocusInLayer(e: Event): void {
  const ae = document.activeElement as HTMLElement | null;
  if (ae && ae !== document.body && ae.closest('[data-radix-popper-content-wrapper]')) e.preventDefault();
}

/** Başlıkta görünen işleç: ikinci değerle eşit → şunlardan biri (karar 8). */
export const shownOp = (d: ValueDraft): FilterPartOp => (d.values.length > 1 ? normalizeArity(d.op, d.values.length) : d.op);

/** Geri al bildiriminin süresi (mockup: 8 sn). */
export const UNDO_TIMEOUT_MS = 8000;

/** ⌘Enter / Ctrl+Enter — çubuğun "Ara" kısayolu. */
export function isApplyShortcut(e: { key: string; metaKey: boolean; ctrlKey: boolean }): boolean {
  return e.key === 'Enter' && (e.metaKey || e.ctrlKey);
}

/** Klavye tuşu adı (çeviri yok: tuşun üstündeki yazı). */
export const ENTER_KEY = 'Enter';
