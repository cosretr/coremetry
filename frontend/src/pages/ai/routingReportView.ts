// routingReportView — v0.10.1464: /ai "Şüpheli yönlendirmeler" panelinin saf
// yardımcıları. Neden adları Go'daki ai_routing_report.go reason* sabitleri;
// kademe etiketi ve arşiv bağı CoSRE etkileşimleri paneliyle aynı üretimden.

import { count } from '@/lib/format/number';
import { percent } from '@/lib/format/percent';
import { currentLang, t, tf, type Lang } from '@/lib/i18n';
import type { RoutingReport } from '@/lib/types';
import { exchangeTierLabel, exchangeConversationHref } from './exchangeView';

/** Şüphe nedeni → katalog anahtarı. */
const REASON_KEY: Record<string, string> = {
  error: 'entityD.err',
  empty: 'ui.ai.sig.empty',
  rag_no_evidence: 'ui.ai.rr.rag_no_evidence',
  loop_no_evidence: 'ui.ai.rr.loop_no_evidence',
  router_miss: 'ui.ai.rr.router_miss',
  reask: 'ui.ai.rr.reask',
  no_evidence: 'ui.ai.sig.no_evidence',
  aborted: 'ui.ai.sig.abandon',
};

const REASON_TITLE_KEY: Record<string, string> = {
  rag_no_evidence: 'ui.ai.rt.rag_no_evidence',
  loop_no_evidence: 'ui.ai.rt.loop_no_evidence',
  router_miss: 'ui.ai.rt.router_miss',
  reask: 'ui.ai.rt.reask',
};

export function routingReasonLabel(kind: string, lang: Lang = currentLang()): string {
  return REASON_KEY[kind] ? t(REASON_KEY[kind], lang) : kind;
}

export function routingReasonTitle(kind: string, lang: Lang = currentLang()): string | undefined {
  return REASON_TITLE_KEY[kind] ? t(REASON_TITLE_KEY[kind], lang) : undefined;
}

/** Kademe · rota (CoSRE etkileşimleri paneliyle aynı etiket). */
export function routingTierLabel(r: { tier: string; route?: string }, lang: Lang = currentLang()): string {
  return exchangeTierLabel({ tier: r.tier, route: r.route ?? '' }, lang);
}

/** "arşivi aç" bağı (konuşma kimliği yoksa null). */
export function routingArchiveHref(r: { conversationId?: string }): string | null {
  return exchangeConversationHref({ conversationId: r.conversationId ?? '' });
}

/** Panelin özet satırı: "1 240 turdan 37'si şüpheli (%3)". */
export function routingSummary(rep: Pick<RoutingReport, 'turns' | 'suspicious' | 'truncated'>, lang: Lang = currentLang()): string {
  const pct = rep.turns > 0 ? Math.round((rep.suspicious / rep.turns) * 100) : 0;
  return tf(rep.truncated ? 'ui.ai.r.summaryCut' : 'ui.ai.r.summary', lang, {
    a: count(rep.turns, lang), b: count(rep.suspicious, lang), p: percent(pct, lang, { from: 'pct' }),
  });
}

/** Yalnız sapan değer renklenir: yüksek puan kırmızı, orta sarı. */
export function routingScoreTone(score: number): 'err' | 'warn' | undefined {
  if (score >= 5) return 'err';
  if (score >= 3) return 'warn';
  return undefined;
}
