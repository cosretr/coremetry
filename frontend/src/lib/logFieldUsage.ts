// logFieldUsage — Loglar alan listesinin "işe yarayan alanlar üstte" kuralları
// (2026-12-31, Discover düzeni 12. madde). İki kaynak, ikisi de istek atmaz:
//   • sayaç: kişinin sütun ya da süzgeç yaptığı alanlar, yalnız bu tarayıcıda;
//   • yüklü satırlar: tabloda o an değeri olan alanlar. Satırlar dar okunur
//     (yalnız görünen alanlar), bu yüzden kalan alanlara "boş" DENMEZ.
import type { LogRow } from '@/lib/types';
import { getItem, setItem } from '@/lib/storage';

export const FIELD_USE_KEY = 'logs.fieldUse';
const FIELD_USE_MAX = 200;
export const POPULAR_MAX = 10;

type Usage = Record<string, number>;

export function readFieldUse(): Usage {
  const raw = getItem<unknown>(FIELD_USE_KEY, null);
  const out: Usage = {};
  if (!raw || typeof raw !== 'object') return out;
  for (const [k, v] of Object.entries(raw)) if (typeof v === 'number' && v > 0) out[k] = v;
  return out;
}

/** Alan sütun ya da süzgeç yapıldı: sayacı bir artır (en az kullanılan düşer). */
export function noteFieldUse(field: string): void {
  if (!field) return;
  const use = readFieldUse();
  use[field] = (use[field] ?? 0) + 1;
  const kept = Object.entries(use)
    .sort(([a, x], [b, y]) => Number(b === field) - Number(a === field) || y - x)
    .slice(0, FIELD_USE_MAX);
  setItem(FIELD_USE_KEY, Object.fromEntries(kept));
}

/**
 * Popüler alanlar: sayaçta olup bilinen alanlar, çok kullanılan önce. Sayaç
 * gösterilecek bir şey vermiyorsa hazır liste kalır. SAF.
 */
export function popularFields(use: Usage, fallback: readonly string[], shown: (f: string) => boolean): string[] {
  const mine = Object.entries(use)
    .filter(([f]) => shown(f))
    .sort(([a, x], [b, y]) => y - x || a.localeCompare(b))
    .slice(0, POPULAR_MAX)
    .map(([f]) => f);
  return mine.length > 0 ? mine : fallback.filter(shown);
}

type Row = Pick<LogRow, 'attributes' | 'resourceAttributes'>;
const filled = (v: unknown) => v !== undefined && v !== null && String(v).trim() !== '';

/** Yüklü satırlarda değeri olan alan adları, alfabetik. SAF. */
export function seenFields(rows: readonly Row[]): string[] {
  const out = new Set<string>();
  for (const r of rows) {
    for (const bag of [r.attributes, r.resourceAttributes]) {
      for (const k in bag) if (!out.has(k) && filled(bag[k])) out.add(k);
    }
  }
  return [...out].sort((a, b) => a.localeCompare(b));
}

/** Bir alanın yüklü satırlardaki ilk birkaç farklı değeri. SAF. */
export function sampleFieldValues(rows: readonly (Row & Pick<LogRow, 'body'>)[], field: string, max = 3): string[] {
  const out: string[] = [];
  for (const r of rows) {
    const v = r.attributes?.[field] ?? r.resourceAttributes?.[field] ?? (field === 'message' ? r.body : undefined);
    if (!filled(v) || out.includes(String(v))) continue;
    out.push(String(v));
    if (out.length >= max) break;
  }
  return out;
}
