// whyNotProblem — v0.10.2482 (Problems › Sinyaller): "neden Problem değil
// (henüz)" satır durumu. Sunucu kodu kapının KENDİ kararından üretir
// (internal/ml/why_not_problem.go WhyNotProblemOf, eski olayda
// internal/evaluator/promotion_shortfall.go LegacyPromotionStatus →
// "legacy_" kodları); burada yalnız TR / EN cümlesi kurulur. Kalan süre
// yalnız sunucu eligibleAt verdiyse (kural onu kesin kıldığında) ve henüz
// geçmediyse söylenir; aksi hâlde süresiz şart.
import { t, tf, type Lang } from './i18n';
import { percent } from './format/percent';
import { duration } from './format/duration';

export interface WhyNotProblem {
  code: string;
  running: boolean;
  eligibleAt?: number; // unix sn
  minutes?: number;
  ratio?: number;
  count?: number;
  signals?: string[];
  /** v0.10.2517 — pod_mem_leak yalnız sinyal: ne olurdu + gerçek sayılar. */
  wouldBe?: 'problem' | 'signal';
  priority?: string;
  usedPct?: number;
  etaH?: number;
  reason?: 'no_limit' | 'far' | 'cap';
}

/** Sunucunun kod kümesi (Go ml.Why* + "legacy_" + evaluator.PromoteUnmet*). */
export const WHY_NOT_CODES = [
  'gate_passed', 'ended', 'batch', 'single', 'single_short', 'single_below_ratio', 'single_below_count', 'single_not_worsening',
  'leak_signal_mode', 'leak_signal', // v0.10.2517
  'throttle_signal_mode', // CPU throttle dilim 2: sinyal kipi, ne olurdu öncelik
  'legacy_promotion_off', 'legacy_not_worsening', 'legacy_below_ratio', 'legacy_below_count', 'legacy_min_count', 'legacy_short',
] as const;

const fmtNum = (n: number, lang: Lang) => n.toLocaleString(lang === 'tr' ? 'tr-TR' : 'en-US', { maximumFractionDigits: 1 });

/** SAF: satırın durum cümlesi ("sürüyor · 4 dk daha sürerse Problem açılır").
 *  Tanınmayan kod / durum yok → ''. */
export function whyNotText(w: WhyNotProblem | undefined, lang: Lang, nowMs = Date.now()): string {
  if (!w || !(WHY_NOT_CODES as readonly string[]).includes(w.code)) return '';
  const vars = { m: w.minutes ?? 0, r: fmtNum(w.ratio ?? 0, lang), n: fmtNum(w.count ?? 0, lang) };
  if (w.code === 'leak_signal_mode' || w.code === 'leak_signal') return `${tf(w.running ? 'signals.why.running' : 'signals.why.ended_prefix', lang)} · ${leakWhyText(w, lang)}`;
  if (w.code === 'throttle_signal_mode') {
    const body = w.priority ? tf('signals.why.throttle_mode_problem', lang, { p: w.priority }) : t('signals.why.throttle_signal_mode', lang);
    return `${tf(w.running ? 'signals.why.running' : 'signals.why.ended_prefix', lang)} · ${body}`;
  }
  let key = `signals.why.${w.code}`;
  let extra: Record<string, string | number> = {};
  if (w.code === 'single_short' || w.code === 'legacy_short') {
    const leftMin = w.eligibleAt ? Math.ceil((w.eligibleAt * 1000 - nowMs) / 60_000) : 0;
    if (w.code === 'single_short' && w.running && leftMin > 0) {
      key = 'signals.why.single_wait';
      extra = { n: leftMin };
    } else if (w.code === 'single_short' && w.running && w.eligibleAt) {
      key = 'signals.why.single'; // süre doldu: karar sıradaki değerlendirmede — vaat yok
    } else if (w.running) {
      key = `${key}_yet`;
    }
  }
  const body = tf(key, lang, { ...vars, ...extra });
  return `${tf(w.running ? 'signals.why.running' : 'signals.why.ended_prefix', lang)} · ${body}`;
}

/** Sunucunun sinyal nedeni (ml pod_mem_leak leakSig*) → kod (Go leakWhyReason). */
const LEAK_REASON: Record<string, WhyNotProblem['reason']> = { 'limit yok': 'no_limit', 'limite uzak': 'far', 'tavan': 'cap' };

/** SAF (v0.10.2525): pod_mem_leak olay kanıtının kodlu alanları → durum
 *  (Go ml.leakWhy ile aynı eşleme). Gerekli alan yoksa null. */
export function leakWhyFromEvidence(ev: Record<string, unknown>): WhyNotProblem | null {
  if (ev.problem === true) return null;
  const reason = typeof ev.signalReason === 'string' ? LEAK_REASON[ev.signalReason] : undefined;
  const num = (x: unknown) => (typeof x === 'number' && Number.isFinite(x) ? x : undefined);
  if (typeof ev.mode !== 'string') return null;
  if (ev.mode !== 'problem' && ev.wouldProblem === true) {
    const usedPct = num(ev.usedPct), etaH = num(ev.etaH);
    if (typeof ev.wouldPriority !== 'string' || !ev.wouldPriority || usedPct == null || etaH == null) return null;
    return { code: 'leak_signal_mode', running: false, wouldBe: 'problem', priority: ev.wouldPriority, usedPct, etaH };
  }
  if (!reason) return null;
  return { code: ev.mode === 'problem' ? 'leak_signal' : 'leak_signal_mode', running: false, reason,
    ...(ev.mode === 'problem' ? {} : { wouldBe: 'signal' as const }) };
}

/** SAF (v0.10.2517): bellek sızıntısı yalnız-sinyal satırı. Sinyal kipinde
 *  Sinyal kipinde ne olurdu (Problem olurdu Pn ya da sinyal kalırdı + neden). */
export function leakWhyText(w: WhyNotProblem, lang: Lang): string {
  const why = t(`signals.why.leak.${w.reason ?? 'far'}`, lang);
  if (w.code === 'leak_signal') return tf('signals.why.leak_signal', lang, { why });
  if (w.wouldBe === 'problem') {
    return tf('signals.why.leak_mode_problem', lang, {
      p: w.priority ?? '', pct: percent(w.usedPct ?? 0, lang, { from: 'pct' }), eta: duration((w.etaH ?? 0) * 3_600_000, lang),
    });
  }
  if (w.wouldBe === 'signal') return tf('signals.why.leak_mode_signal', lang, { why });
  return t('signals.why.leak_signal_mode', lang);
}
