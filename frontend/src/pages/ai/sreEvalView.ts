// sreEvalView — v0.10.1301 — AI SRE Faz 5: geçmiş problemlerle doğruluk
// ölçümü. SREEvalPanel'in SAF yardımcıları (bileşen dosyası yalnız bileşen
// dışa aktarsın — react-refresh). Ölçüler Go'da (sre.scoreEval) hesaplanır;
// burada yalnız biçim + vaka satırının isabet etiketi (Go ile aynı kural).
import { fixed } from '@/lib/format/number';
import { percent } from '@/lib/format/percent';
import { currentLang, t, tf, type Lang } from '@/lib/i18n';
import type { SREEvalCase, SREEvalCaseState, SREEvalCompare, SREEvalDetOutcome, SREEvalDetOutcomeValue, SREEvalHit, SREEvalRatio, SREEvalRun, SREHypothesisKind } from '@/lib/types';

/** Go hypothesisTable türleri → katalog anahtarı (eval özetleri etiket taşımaz);
 *  Deploy iki dilde aynı. */
export const HYP_KIND_KEY: Record<SREHypothesisKind, string | null> = {
  deploy: null,
  config: 'ui.ai.hyp.config',
  saturation: 'ui.ai.hyp.saturation',
  dependency: 'ui.ai.hyp.dependency',
  external: 'ui.ai.hyp.external',
  db_slow: 'ui.ai.hyp.db_slow',
  traffic_surge: 'ui.ai.hyp.traffic_surge',
  code_regression: 'ui.ai.hyp.code_regression',
};

export function hypKindLabel(k: SREHypothesisKind, lang: Lang = currentLang()): string {
  const key = HYP_KIND_KEY[k];
  return key ? t(key, lang) : k === 'deploy' ? 'Deploy' : k;
}

/** incident_cases kategorileri (cosrelearn.CaseCategories) → katalog anahtarı. */
export const CATEGORY_KEY: Record<string, string | null> = {
  deploy: null,
  config: 'ui.ai.cat.config',
  capacity: 'ui.ai.cat.capacity',
  dependency: 'ui.ai.cat.dependency',
  code_bug: 'ui.ai.cat.code_bug',
  infra: 'ui.ai.cat.infra',
  data: 'ui.ai.cat.data',
  external: 'ui.ai.cat.external',
  noise: 'ui.ai.cat.noise',
  other: 'ui.ai.cat.other',
};

export function categoryLabel(c: string, lang: Lang = currentLang()): string {
  const key = CATEGORY_KEY[c];
  return key ? t(key, lang) : c;
}

const CASE_STATE_KEY: Record<SREEvalCaseState, string> = {
  queued: 'inv.state.queued', running: 'ui.ai.st.replaying', done: 'ui.ai.st.done', partial: 'inv.state.partial',
  error: 'ui.ai.st.incomplete', skipped: 'inv.state.skipped', unmapped: 'ui.ai.st.unmapped',
};

export function caseStateLabel(s: SREEvalCaseState, lang: Lang = currentLang()): string {
  return CASE_STATE_KEY[s] ? t(CASE_STATE_KEY[s], lang) : s;
}

/** Oran (0..1) → TR "%NN" / EN "NN%"; payda yoksa (null) "—". */
export function evalPct(v: number | null | undefined, lang: Lang = currentLang()): string {
  return v == null || !Number.isFinite(v) ? '—' : percent(Math.round(v * 100), lang, { from: 'pct' });
}

/** Kapsam yüzdesi (0..100) → "%NN". */
export function coveragePct(v: number | null | undefined, lang: Lang = currentLang()): string {
  return v == null || !Number.isFinite(v) ? '—' : percent(Math.round(v), lang, { from: 'pct' });
}

/** Süre (ms) → TR "42 sn" / "3,5 dk" / "1,2 sa", EN "42 s" / "3.5 min" / "1.2 h". */
export function evalDuration(ms: number | null | undefined, lang: Lang = currentLang()): string {
  if (ms == null || !Number.isFinite(ms) || ms < 0) return '—';
  const s = ms / 1000;
  if (s < 90) return tf('ui.ai.u.sec', lang, { x: Math.round(s) });
  const m = s / 60;
  if (m < 90) return tf('ui.ai.u.min', lang, { x: fixed(m, 1, lang) });
  return tf('ui.ai.u.hour', lang, { x: fixed(m / 60, 1, lang) });
}

/** Vaka puanlandı mı (Go scoreEval paydası: biten tekrar + veri + hipotez). */
export function caseScored(c: SREEvalCase): boolean {
  return (c.state === 'done' || c.state === 'partial') && !!c.coverage && c.coverage.data > 0 && (c.top?.length ?? 0) > 0;
}

export type CaseHit = 'top1' | 'top3' | 'miss';

/** Vakanın isabeti (puanlanmayan vaka null). */
export function caseHit(c: SREEvalCase): CaseHit | null {
  if (!caseScored(c)) return null;
  const top = (c.top ?? []).slice(0, 3);
  if (top[0]?.category === c.category) return 'top1';
  return top.some(h => h.category === c.category) ? 'top3' : 'miss';
}

const HIT_KEY: Record<SREEvalHit, string> = {
  top1: 'ui.ai.hit.top1', top3: 'ui.ai.hit.top3', miss: 'ui.ai.hit.miss', unscored: 'ui.ai.hit.unscored',
};

/** İsabet etiketi (vaka satırı + eşli karşılaştırma). */
export function hitLabel(h: SREEvalHit, lang: Lang = currentLang()): string {
  return HIT_KEY[h] ? t(HIT_KEY[h], lang) : h;
}

/** Vaka puanlanmadıysa neden (satırın soluk notu). */
export function caseUnscoredReason(c: SREEvalCase, lang: Lang = currentLang()): string | null {
  if (caseScored(c)) return null;
  if (c.state === 'done' || c.state === 'partial') {
    return (c.top?.length ?? 0) === 0 ? t('ui.ai.e.noHyp', lang) : t('ui.ai.e.noDataWindow', lang);
  }
  return c.reason || caseStateLabel(c.state, lang);
}

/** Kapsam metni: "3/5 okuyucu veri döndü". */
export function coverageText(c: SREEvalCase): string | null {
  const cov = c.coverage;
  if (!cov) return null;
  const total = cov.data + cov.noData + cov.failed;
  if (total === 0) return null;
  return `${cov.data}/${total}`;
}

/** Form varsayılanı: son 90 gün, yyyy-mm-dd (UTC). */
export function defaultEvalWindow(nowMs: number): { from: string; to: string } {
  const d = (ms: number) => new Date(ms).toISOString().slice(0, 10);
  return { from: d(nowMs - 90 * 86_400_000), to: d(nowMs) };
}

/** yyyy-mm-dd → unix ms (UTC gün başı; `to` için gün SONU). null = geçersiz. */
export function dateInputMs(v: string, endOfDay = false): number | null {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(v)) return null;
  const ms = Date.parse(`${v}T00:00:00Z`);
  if (!Number.isFinite(ms)) return null;
  return endOfDay ? ms + 86_400_000 - 1 : ms;
}

/** Form doğrulaması — sunucuyla aynı sınırlar (limit 1–50, from < to, ≤366 gün). */
export function validateEvalForm(from: string, to: string, limit: number, lang: Lang = currentLang()): { from: number; to: number; limit: number } | string {
  const f = dateInputMs(from);
  const end = dateInputMs(to, true);
  if (f == null || end == null) return t('ui.ai.e.err.date', lang);
  if (end <= f) return t('ui.ai.e.err.order', lang);
  if (end - f > 366 * 86_400_000) return t('ui.ai.e.err.window', lang);
  if (!Number.isInteger(limit) || limit < 1 || limit > 50) return t('ui.ai.e.err.limit', lang);
  return { from: f, to: end, limit };
}

// ── v0.10.1450 — dondurulmuş küme + karşılaştırma (program 2a) ─────────────

/** Deterministik sonuç (Go evalDetOutcome) → katalog anahtarı. */
const DET_OUTCOME_KEY: Record<SREEvalDetOutcomeValue, string> = {
  confirmed: 'ui.ai.det.confirmed', likely: 'ui.ai.det.likely', ambiguous: 'ui.ai.det.ambiguous',
  inconclusive: 'ui.ai.det.inconclusive', no_data: 'ui.ai.det.no_data', error: 'entityD.err',
};

export function detOutcomeLabel(v: SREEvalDetOutcomeValue, lang: Lang = currentLang()): string {
  return DET_OUTCOME_KEY[v] ? t(DET_OUTCOME_KEY[v], lang) : v;
}

const DET_REASON_KEY: Record<string, string> = {
  low_score: 'ui.ai.detr.low_score', low_coverage: 'ui.ai.detr.low_coverage', no_steps: 'ui.ai.detr.no_steps',
};

/** "olası" / "sonuçsuz (düşük kapsam)"; sonuç yoksa "—". */
export function detOutcomeText(o: SREEvalDetOutcome | undefined, lang: Lang = currentLang()): string {
  if (!o) return '—';
  const v = detOutcomeLabel(o.value, lang);
  if (!o.reason) return v;
  const key = DET_REASON_KEY[o.reason];
  return `${v} (${key ? t(key, lang) : o.reason})`;
}

/** Oran farkı (0..1 ölçeği) → yüzde puanı: "+5 puan" / "−12 puan" / "0"; null "—". */
export function evalDelta(v: number | null | undefined, scale = 100, lang: Lang = currentLang()): string {
  if (v == null || !Number.isFinite(v)) return '—';
  const p = Math.sign(v) * Math.round(Math.abs(v * scale)); // simetrik yuvarlama (−12,5 → −13)
  if (p === 0) return '0';
  return tf('ui.ai.u.pts', lang, { x: `${p > 0 ? '+' : '−'}${Math.abs(p)}` });
}

/** Oran + pay/payda: "%67 (2/3)"; payda 0 → "— (0/0)". */
export function ratioText(r: SREEvalRatio | undefined, lang: Lang = currentLang()): string {
  if (!r) return '—';
  return `${evalPct(r.v, lang)} (${r.n}/${r.d})`;
}

/** Koşunun kipi (2c "döngü" doldurur). */
export function runMode(r: Pick<SREEvalRun, 'loop' | 'contextPack'>, lang: Lang = currentLang()): string {
  if (r.loop) return t('ui.ai.mode.loop', lang);
  return t(r.contextPack ? 'ui.ai.mode.pack' : 'ui.ai.mode.det', lang);
}

/** Manşet (bağımsız) top-1 metni; bayrak bilinmiyorsa null (eski koşu). */
export function independentTop1(r: Pick<SREEvalRun, 'score' | 'suggestionKnown'>, lang: Lang = currentLang()): { pct: string; hint: string } | null {
  if (!r.suggestionKnown) return null;
  const sc = r.score;
  return {
    pct: evalPct(sc.independentTop1Acc, lang),
    hint: tf('ui.ai.e.indepHint', lang, { a: sc.independentTop1Hits ?? 0, b: sc.independentScored ?? 0, c: sc.acceptedSuggestion ?? 0 }),
  };
}

/** Karşılaştırmanın okuma notu. Sunucu notu (sre.EvalCompareNote + ekleri)
 *  sabit Türkçe metindir: TR'de olduğu gibi, EN'de aynı koşullardan katalogla. */
export function compareNote(c: SREEvalCompare | undefined, lang: Lang = currentLang()): string {
  if (!c) return t('ui.ai.c.note', lang);
  if (lang === 'tr') return c.note;
  const parts = [t('ui.ai.c.noteMain', lang)];
  if (!c.independentKnown) parts.push(t('ui.ai.c.noteLegacy', lang));
  if (!!c.base.contextPack !== !!c.cand.contextPack) parts.push(t('ui.ai.c.notePack', lang));
  return parts.join(' ');
}
