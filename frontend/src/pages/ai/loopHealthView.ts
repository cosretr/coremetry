// loopHealthView — v0.10.2532 (chat-improvement dilim 1): /ai "Döngü
// sağlığı" panelinin SAF yardımcıları (GET /api/ai/loop-health).
import type { LoopHealthCount, LoopHealthReport, LoopHealthScope, LoopHealthVerify, SpanMetricSeries } from '@/lib/types';

/** Tavan durma nedenleri (cosrelearn loopCapStops aynası). */
export const CAP_STOPS = ['round_cap', 'call_cap', 'token_budget'] as const;

/** Kategoride anahtarın sayısı (yoksa 0). */
export function catCount(r: LoopHealthReport, cat: string, key: string): number {
  return (r.cats?.[cat] ?? []).find(c => c.key === key)?.count ?? 0;
}

/** Kategorideki sayıların toplamı (liste alanlarında tur değil öğe sayısı). */
export function catTotal(r: LoopHealthReport, cat: string): number {
  return (r.cats?.[cat] ?? []).reduce((a, c) => a + c.count, 0);
}

/** Tavana takılan tur. */
export function capTurns(r: LoopHealthReport): number {
  return CAP_STOPS.reduce((a, k) => a + catCount(r, 'stop', k), 0);
}

/** Doğrulayıcı uyuşmazlık payı (uyuşmayan / denetlenen iddia); payda yoksa null. */
export function mismatchShare(v: LoopHealthVerify | null | undefined): number | null {
  if (!v || v.checked <= 0) return null;
  return v.mismatch / v.checked;
}

/** Düzeltilen link payı ((değişen + sökülen) / denetlenen); denetlenen link yoksa null. */
export function linkFixShare(v: LoopHealthVerify | null | undefined): number | null {
  const l = v?.links;
  if (!l || l.checked <= 0) return null;
  return (l.replaced + l.dropped) / l.checked;
}

/** Dayanaksız "yok" iddiası payı (işaretlenen / olumsuz iddia taşıyan tur); iddia yoksa null. */
export function negClaimShare(v: LoopHealthVerify | null | undefined): number | null {
  const n = v?.negClaim;
  if (!n || n.turns <= 0) return null;
  return n.flagged / n.turns;
}

/** v0.10.2553 — şema uyarısı alan çağrı payı (arg_bad / arg_checked); doğrulanan çağrı yoksa null. */
export function argBadShare(r: LoopHealthReport | null | undefined): number | null {
  const checked = r?.sums?.arg_checked ?? 0;
  if (checked <= 0) return null;
  return (r?.sums?.arg_bad ?? 0) / checked;
}

/** v0.10.2553 — şema uyarısının yoğunlaştığı ilk 5 araç (tur sayısı). */
export function argBadTopTools(r: LoopHealthReport | null | undefined): LoopHealthCount[] {
  return (r?.cats?.arg_bad_tools ?? []).slice(0, 5);
}

/** Kapsam dışı çağrı payı (out / eval; gölgede "açık olsaydı reddedilirdi"); payda yoksa null. */
export function scopeShare(sc: LoopHealthScope | null | undefined): number | null {
  if (!sc || sc.eval <= 0) return null;
  return sc.out / sc.eval;
}

/** Günlük kapsam reddi payı (yüzde); kararın koşmadığı gün atlanır. */
export function scopeDailySeries(sc: LoopHealthScope | null | undefined, name: string): SpanMetricSeries[] {
  const days = (sc?.daily ?? []).filter(d => d.eval > 0);
  return [{ groupKey: [name], points: days.map(d => ({ time: Date.parse(`${d.day}T00:00:00Z`) * 1e6, value: (100 * d.out) / d.eval })) }];
}

/** Günlük çizgi: tur, tavan, kesik, boş (zaman = UTC gün başı, ns). */
export function dailySeries(r: LoopHealthReport, names: { turns: string; cap: string; truncated: string; empty: string }): SpanMetricSeries[] {
  const days = r.daily ?? [];
  const ns = (d: string) => Date.parse(`${d}T00:00:00Z`) * 1e6;
  const mk = (name: string, pick: (d: LoopHealthReport['daily'][number]) => number): SpanMetricSeries => ({
    groupKey: [name], points: days.map(d => ({ time: ns(d.day), value: pick(d) })),
  });
  return [mk(names.turns, d => d.turns), mk(names.cap, d => d.cap), mk(names.truncated, d => d.truncated), mk(names.empty, d => d.empty)];
}

/** Bayrak / tek değerli kategoriler: "kategori=anahtar" satırları. */
export function flagRows(r: LoopHealthReport): LoopHealthCount[] {
  const out: LoopHealthCount[] = [];
  for (const cat of ['overflow', 'skill_mode', 'sel', 'fast_thinking', 'loop_first', 'cue_fallback']) {
    for (const c of r.cats?.[cat] ?? []) out.push({ key: `${cat}=${c.key}`, count: c.count });
  }
  return out;
}

/** Sayaç toplamları: sabit sıra (künye yazım sırası). */
export const SUM_KEYS = ['free', 'struct_rounds', 'text_rounds', 'nocall_rounds', 'length_rounds', 'loads', 'load_rounds', 'load_err', 'widen'] as const;
/** Boy ölçüleri: sabit sıra; bayt olanlar ayrı biçimlenir. */
export const SIZE_KEYS = ['tools', 'schema_bytes', 'peak_tools', 'peak_bytes', 'doc_bytes'] as const; // v0.10.2535 — gölge would_* kalktı
export const isByteKey = (k: string) => k.endsWith('_bytes');
