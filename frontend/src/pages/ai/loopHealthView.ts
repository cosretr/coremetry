// loopHealthView — v0.10.2532 (chat-improvement dilim 1): /ai "Döngü
// sağlığı" panelinin SAF yardımcıları (GET /api/ai/loop-health).
import type { LoopHealthCount, LoopHealthReport, LoopHealthVerify, SpanMetricSeries } from '@/lib/types';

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
  for (const cat of ['overflow', 'skill_mode', 'route', 'sel', 'fast_thinking', 'loop_first', 'cue_fallback']) {
    for (const c of r.cats?.[cat] ?? []) out.push({ key: `${cat}=${c.key}`, count: c.count });
  }
  return out;
}

/** Sayaç toplamları: sabit sıra (künye yazım sırası). */
export const SUM_KEYS = ['free', 'struct_rounds', 'text_rounds', 'nocall_rounds', 'length_rounds', 'loads', 'load_rounds', 'load_err', 'widen'] as const;
/** Boy ölçüleri: sabit sıra; bayt olanlar ayrı biçimlenir. */
export const SIZE_KEYS = ['tools', 'schema_bytes', 'would_tools', 'would_bytes', 'peak_tools', 'peak_bytes', 'doc_bytes'] as const;
export const isByteKey = (k: string) => k.endsWith('_bytes');
