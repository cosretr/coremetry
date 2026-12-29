// pendingCasesView — v0.10.1475 — /ai "Onay bekleyen vakalar" panelinin SAF
// yardımcıları (bileşen dosyası yalnız bileşen — react-refresh kuralı).
import { currentLang, t, tf, type Lang } from '@/lib/i18n';
import type { IncidentCase, PendingCaseCounts } from '@/lib/types';

/** ISO zaman → ns (tsCompact/tsLong ns ister); geçersiz → 0 ("—"). */
export function isoToNs(iso: string): number {
  const t = Date.parse(iso);
  return Number.isFinite(t) && t > 0 ? t * 1e6 : 0;
}

/** Sayaç başlığı: değerlendirme yalnız PROBLEM vakalarını sayar. */
export function pendingCounterText(c: PendingCaseCounts, lang: Lang = currentLang()): string {
  return tf('ui.ai.p.counter', lang, { a: c.confirmedProblem, b: c.draftProblem });
}

/** Değerlendirme eşiği ipucu — eşik yalnız bilgi, hiçbir şeyi kilitlemez. */
export function evalReadinessHint(c: PendingCaseCounts, min: number, lang: Lang = currentLang()): { ready: boolean; text: string } {
  const have = c.confirmedProblem;
  if (have >= min) {
    return { ready: true, text: tf('ui.ai.p.ready', lang, { a: have, b: min }) };
  }
  return { ready: false, text: tf('ui.ai.p.notReady', lang, { a: min, b: min - have }) };
}

/** Sıradaki açılacak satır: onaylanan/atlanan satırın ardından gelen ilk
 *  atlanmamış satır (yoksa null). Toplu inceleme akışı: Onayla → sıradaki. */
export function nextCaseId(rows: Pick<IncidentCase, 'caseId'>[], current: string, skip: ReadonlySet<string>): string | null {
  const i = rows.findIndex(r => r.caseId === current);
  for (let j = i + 1; j < rows.length; j++) {
    if (!skip.has(rows[j].caseId)) return rows[j].caseId;
  }
  return null;
}

const SOURCE_KEY: Record<string, string> = {
  rca_verdict: 'ui.ai.p.src.rca_verdict', hypothesis: 'ui.ai.p.src.hypothesis', ai_summary: 'ui.ai.p.src.ai_summary',
};

/** Öneri kaynağı etiketi (cosrelearn.SuggestedCause sırası). */
export function suggestionSourceLabel(s?: string, lang: Lang = currentLang()): string {
  if (!s) return '—';
  return SOURCE_KEY[s] ? t(SOURCE_KEY[s], lang) : s;
}
