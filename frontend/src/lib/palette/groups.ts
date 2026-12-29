// lib/palette/groups — v0.10.1658 (etkileşim dilimi P2, plan §1.2, Q1 onaylı).
// ⌘K sonuçlarına grup BAŞLIKLARI: sıralama bugünkü sıra (v0.10.126 varlıklar
// önce) — gruplama yalnız ardışık aynı-türden satırları bir başlık altında
// toplar, satırları yeniden SIRALAMAZ. Aynı grup iki ayrı yerde görünürse
// (ör. operasyon araması "son hata trace'i" satırı, kimlik satırlarından önce) iki ayrı
// başlık olur — sıra her zaman önce gelir.
import type { PaletteResult } from './pages';

export type PaletteGroupId =
  | 'pinned' | 'recent' | 'trace' | 'actions' | 'services' | 'endpoints'
  | 'operations' | 'pages' | 'identity' | 'search'
  // v0.10.2671 — dış host araması (/external/host).
  | 'external'
  // Boş kutuda son aramalar (lib/palette/recentSearches).
  | 'history'
  // wave 3 — gezinme katmanı (lib/palette/navLayer).
  | 'views' | 'pods' | 'shortcuts' | 'ask' | 'range';

/** Bir satırın grubu: açık `group` ezmesi > boş sorguda ★/Recent > kind. */
export function groupOf(r: PaletteResult): PaletteGroupId {
  if (r.group) return r.group;
  switch (r.kind) {
    case 'service': return 'services';
    case 'endpoint': return 'endpoints';
    case 'operation': return 'operations';
    case 'trace': return 'trace';
    case 'action': return 'actions';
    default: return 'pages';
  }
}

export interface PaletteResultGroup {
  /** Benzersiz (aynı grup ikinci kez görünürse `-2` eki). */
  id: string;
  /** Başlık: i18n `palette.group.<group>`. */
  group: PaletteGroupId;
  rows: PaletteResult[];
}

/** Sıralı sonuçları ardışık gruplara böler; sıra korunur. */
export function groupPaletteResults(results: PaletteResult[]): PaletteResultGroup[] {
  const out: PaletteResultGroup[] = [];
  const seen = new Map<PaletteGroupId, number>();
  for (const r of results) {
    const g = groupOf(r);
    const last = out[out.length - 1];
    if (last && last.group === g) { last.rows.push(r); continue; }
    const n = (seen.get(g) ?? 0) + 1;
    seen.set(g, n);
    out.push({ id: n === 1 ? g : `${g}-${n}`, group: g, rows: [r] });
  }
  return out;
}
