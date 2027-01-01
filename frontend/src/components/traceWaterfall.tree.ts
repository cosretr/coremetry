// traceWaterfall.tree.ts — v0.8.537.
//
// Pure tree helpers behind TraceWaterfall's Alt+click subtree toggle.
// They live outside the .tsx on purpose: exporting non-components from a
// component file trips react-refresh/only-export-components, and keeping
// them here lets vitest import them without pulling React in.
import type { SpanRow } from '@/lib/types';

// Every REAL span id at or under rootId, walking the parent→children map.
// Iterative by design: the render DFS recurses, and a deep trace
// (thousands of nested spans) would blow the stack here for nothing.
// An id the map has never seen yields just itself.
export function collectSubtreeIds(children: Map<string, SpanRow[]>, rootId: string): string[] {
  const out: string[] = [];
  const stack = [rootId];
  while (stack.length) {
    const id = stack.pop()!;
    out.push(id);
    for (const k of children.get(id) ?? []) stack.push(k.spanId);
  }
  return out;
}

// clusterMarks — küme adı hangi satırda yazar (operatör, 2027-01-01: her servis
// girişinde tekrar etmesin, dar sütunda "OC…" diye kesilmesin).
//   • tek küme → yalnız ilk kökte; sayfa başlığı zaten yazıyorsa hiç;
//   • birden çok küme → kökte, yetimde ve kümenin DEĞİŞTİĞİ satırda.
// Kümesi bilinmeyen span iz bırakmaz: kıyas, kümesi bilinen en yakın ataya göredir.
// Yetimin ebeveyni trace'te yoktur; "aynı küme" demek tahmin olurdu.
export function clusterMarks<S extends Pick<SpanRow, 'spanId'>>(
  roots: readonly S[],
  children: ReadonlyMap<string, readonly S[]>,
  clusterOf: ReadonlyMap<string, string | undefined>,
  inHeader: boolean,
): Map<string, string> {
  const out = new Map<string, string>();
  const only = singleCluster(clusterOf.values());
  if (only && inHeader) return out;
  const stack = roots.map(s => ({ s, prev: '' })).reverse();
  while (stack.length) {
    const { s, prev } = stack.pop()!;
    const c = clusterOf.get(s.spanId) || '';
    if (c && c !== prev) {
      out.set(s.spanId, c);
      if (only) return out;
    }
    for (const k of children.get(s.spanId) ?? []) stack.push({ s: k, prev: c || prev });
  }
  return out;
}

// singleCluster — bilinen kümelerin hepsi aynıysa adı; yoksa ya da birden çoksa undefined.
export function singleCluster(names: Iterable<string | undefined>): string | undefined {
  let only: string | undefined;
  for (const n of names) {
    if (!n || n === only) continue;
    if (only) return undefined;
    only = n;
  }
  return only;
}

// v0.10.2557 (operatör: "servis ismi sadece ilk span'de yazsa ama renkler
// kalsa, yani Tempo gibi") — SERVİS GİRİŞİ: kök, yetim (ebeveyni trace'te
// yok → parentService undefined) ya da ebeveyninden farklı servisteki span.
// Servis adı yalnız bu satırlarda yazılır; aynı servisin iç span'lerinde
// yalnız işlem adı.
export function isServiceEntry(spanService: string, parentService: string | undefined, hasParent: boolean): boolean {
  if (!hasParent) return true;
  return spanService !== parentService;
}

// "group:<parentSpanId>:<i>:<key>" → "<parentSpanId>"; null for a real
// span id. Synthetic group rows encode their real parent, which is what
// lets Alt+expand clear the group rows inside a subtree without a second
// index. The cut is the FIRST separator after the prefix: the trailing
// key carries a display name that routinely contains ':'. Safe because
// OTel span ids are 16 hex chars and never contain ':'.
export function groupParentOf(id: string): string | null {
  if (!id.startsWith('group:')) return null;
  const rest = id.slice('group:'.length);
  const cut = rest.indexOf(':');
  return cut < 0 ? null : rest.slice(0, cut);
}

// ── v0.10.1565 — kapalı ağaçta hedefe git ──────────────────────────────────
// Operatör: "Spanler kapalı olduğunda seçtiğim servis focuslanmıyor." Servis
// odağı / ?span= derin bağlantısı hedefi yalnız GÖRÜNEN satırlarda arıyordu;
// ataları kapalı span satırda yok → sessizce kaydırma yok.

/** Hedefin ataları, yakından uzağa (döngü korumalı). */
export function ancestorChain(byId: Map<string, SpanRow>, id: string): string[] {
  const out: string[] = [];
  const seen = new Set<string>([id]);
  let p = byId.get(id)?.parentSpanId;
  while (p && byId.has(p) && !seen.has(p)) {
    out.push(p);
    seen.add(p);
    p = byId.get(p)?.parentSpanId;
  }
  return out;
}

/**
 * Hedefe giden yolu açan yeni küme: zincirdeki kapalı span'ler ve ebeveyni
 * zincirde olan kapalı ×N grup satırları açılır. Değişiklik yoksa null.
 */
export function expandForReveal(collapsed: ReadonlySet<string>, chain: readonly string[]): Set<string> | null {
  const anc = new Set(chain);
  let changed = false;
  const next = new Set(collapsed);
  for (const c of collapsed) {
    const gp = groupParentOf(c);
    if (anc.has(c) || (gp !== null && anc.has(gp))) {
      next.delete(c);
      changed = true;
    }
  }
  return changed ? next : null;
}

/**
 * İlk görünen aday satırın indeksi (hedef önce, sonra atalar yakından uzağa);
 * span kimliği ya da ×N grup üyeliği. Yoksa -1. exact = hedefin kendisi.
 */
export function findRevealRow(
  rows: readonly { span: { spanId: string }; memberIds?: string[] }[],
  candidates: readonly string[],
): { idx: number; exact: boolean } {
  for (let k = 0; k < candidates.length; k++) {
    const id = candidates[k];
    const idx = rows.findIndex(r => r.span.spanId === id || r.memberIds?.includes(id));
    if (idx >= 0) return { idx, exact: k === 0 };
  }
  return { idx: -1, exact: false };
}
