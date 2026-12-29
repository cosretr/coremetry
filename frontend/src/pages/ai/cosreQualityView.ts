// cosreQualityView — CoSRE öğrenme Faz 2: /ai "En kötü cevaplar / tool'lar"
// panelinin saf yardımcıları (internal/cosrelearn sinyal türleri).
import { currentLang, t, tf, type Lang } from '@/lib/i18n';
import { percent } from '@/lib/format/percent';
import type { CosrePrefixStats } from '@/lib/types';

/** Sinyal türü → katalog anahtarı (etiket çizim anında dile göre çözülür). */
const REASON_KEY: Record<string, string> = {
  copy: 'ui.ai.sig.copy',
  link_click: 'ui.ai.sig.link_click',
  evidence_click: 'ui.ai.sig.evidence_click',
  problem_note: 'ui.ai.sig.problem_note',
  followup_click: 'ui.ai.sig.followup_click',
  problem_resolved: 'ui.ai.sig.problem_resolved',
  rephrase: 'ui.ai.sig.rephrase',
  regenerate: 'ui.ai.sig.regenerate',
  retry: 'ui.ai.sig.retry',
  edit: 'ui.ai.sig.edit',
  abandon: 'ui.ai.sig.abandon',
  timeout: 'ui.ai.sig.timeout',
  tool_error: 'ui.ai.sig.tool_error',
  empty: 'ui.ai.sig.empty',
  no_evidence: 'ui.ai.sig.no_evidence',
  ungrounded: 'ui.ai.sig.ungrounded',
  error: 'entityD.err',
};

const REASON_GLYPH: Record<string, string> = { thumbs_up: '👍', thumbs_down: '👎' };

const POSITIVE = new Set(['copy', 'link_click', 'evidence_click', 'problem_note', 'followup_click', 'problem_resolved', 'thumbs_up']);

export function reasonLabel(kind: string, lang: Lang = currentLang()): string {
  const key = REASON_KEY[kind];
  return key ? t(key, lang) : REASON_GLYPH[kind] ?? kind;
}

export function reasonIsPositive(kind: string): boolean {
  return POSITIVE.has(kind);
}

/** Puan/oran 0..1 → TR "%42", EN "42%". */
export function pct(v: number, lang: Lang = currentLang()): string {
  if (!Number.isFinite(v)) return '—';
  return percent(Math.round(Math.max(0, Math.min(1, v)) * 100), lang, { from: 'pct' });
}

/** Yalnız sapan değer renklenir (tablo standardı): düşük puan kırmızı, orta sarı. */
export function scoreTone(v: number): 'err' | 'warn' | undefined {
  if (v < 0.25) return 'err';
  if (v < 0.45) return 'warn';
  return undefined;
}

/** v0.10.1637 — "dış bağımlılık bekleme" öneki satırı: payda yoksa açık
 *  boş-durum cümlesi (sunucu henüz kural uygulamadı), varsa eklendi/düzeltildi
 *  sayısı + kural uygulanan açıklamalara oranı. */
export function prefixStatsLine(p: CosrePrefixStats | undefined, lang: Lang = currentLang()): string {
  if (!p || p.applied <= 0) return t('ui.ai.prefix.none', lang);
  return tf('ui.ai.prefix.line', lang, {
    c: p.applied, a: p.added, ap: pct(p.addedRate, lang), f: p.corrected, fp: pct(p.correctedRate, lang),
  });
}
