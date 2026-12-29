// notifyPolicyForm — v0.10.1533 (Problem standardı R5). Bildirim politikası
// ekranının SAF yardımcıları: enforce'a geçiş kapısının metni (D8: 7 günlük
// gölge + "Gerçek problem" işaretleri ve onaylı vakalarda %100 recall), tutma
// kodlarının Türkçe adları ve özet saatlerinin doğrulaması.
import type { NotifyReplayBurnDefault, NotifyReplayOpenHold, NotifyReplayReport } from './types';
import { percent } from './format/percent';
import { currentLang, t, tf, type Lang } from '@/lib/i18n';

/** Tutma kodu → okunur ad (Go chstore NotifyHold*; gate:Gx dahil). */
export function holdLabel(code: string, lang: Lang = currentLang()): string {
  const fixed: Record<string, string> = {
    'p3:digest': t('ui.g.p3Digest', lang), 'p3:off': t('ui.g.p3Off', lang), hidden: t('ui.g.hiddenPermanently', lang), noise: t('ui.g.notAProblemTimed', lang),
    dedupe: t('ui.g.repeatWindow', lang), quiet_hours: t('ui.g.quietHours', lang), 'impact:error': t('ui.g.impactFloorErrors', lang),
    'impact:latency': t('ui.g.impactFloorLatency', lang), 'impact:traffic': t('ui.g.impactFloorTraffic', lang), 'gate:low': t('ui.g.lowConfidence', lang),
  };
  if (fixed[code]) return fixed[code];
  const g = /^gate:(G\d)$/.exec(code);
  if (g) return tf('ui.g.lowConfidence2', lang, { a: g[1] });
  return code;
}

/** D8 kapısı: enforce'a geçiş için replay recall'u temiz mi + uyarı metni. */
export function enforceReadiness(r: NotifyReplayReport | null | undefined, lang: Lang = currentLang()): { ok: boolean; text: string } {
  if (!r) return { ok: false, text: t('ui.g.noReplayResultRunThe', lang) };
  const { checked, held, pass } = r.recall;
  if (checked === 0) {
    return { ok: false, text: t('ui.g.recallCouldNotBeMeasured', lang) };
  }
  if (!pass) {
    return { ok: false, text: tf('ui.g.recallRealEventsWouldHave', lang, { a: Math.round(((checked - held) / checked) * 100), b: held }) };
  }
  return { ok: true, text: tf('ui.g.recall100AllRealEvents', lang, { a: checked }) };
}

/** "HH:MM" listesini ayrıştır + doğrula (en çok 6, tekrar yok, sıralı). */
export function parseDigestTimes(raw: string, lang: Lang = currentLang()): { times: string[]; error?: string } {
  const parts = raw.split(/[,\s]+/).map(s => s.trim()).filter(Boolean);
  const bad = parts.find(p => !/^([01]\d|2[0-3]):[0-5]\d$/.test(p));
  if (bad) return { times: [], error: tf('ui.g.isNotInHHMM', lang, { a: bad }) };
  const uniq = [...new Set(parts)].sort();
  if (uniq.length > 6) return { times: [], error: t('ui.g.atMost6DigestTimes', lang) };
  return { times: uniq };
}

/** Aile başına "önce → sonra" azalma yüzdesi (gönderilen açılış başına). */
export function reductionPct(before: number, after: number): number | null {
  if (before <= 0) return null;
  return Math.round(((before - after) / before) * 100);
}

/** v0.10.2540 — soru kanalı linki (Go chstore.ValidateQuestionChannelURL aynası):
 *  boş geçer; aksi halde http(s) şemalı mutlak URL, ≤ 512 karakter, boşluk ve
 *  <>"`{}|\^ yok. Sunucu yine doğrular; bu yalnız anında ipucu. */
export function questionUrlError(raw: string, lang: Lang = currentLang()): string | undefined {
  const s = raw.trim();
  if (!s) return undefined;
  if (s.length > 512) return t('ui.g.atMost512Characters', lang);
  const ctrl = [...s].some(c => c.charCodeAt(0) < 0x20 || c.charCodeAt(0) === 0x7f);
  if (ctrl || /[\s<>"`{}|\\^]/.test(s)) return t('ui.g.invalidCharacter', lang);
  if (!/^https?:\/\/[^/?#]+/i.test(s)) return t('ui.g.mustBeAFullAddress', lang);
  return undefined;
}

/** Açılış bekletmesi replay özeti: "Açılış bekletmesi: son N günde … N açılış düşerdi · P2 a · P3 b · P1 muaf k · sonra yeniden açılan r · yükselen e · gerçek işaretli g". */
export function openHoldSummary(oh: NotifyReplayOpenHold | null | undefined, days: number, lang: Lang = currentLang()): string {
  if (!oh) return '';
  if (!oh.holdSec) return t('ui.g.theOpeningHoldIs0', lang);
  const prios = Object.entries(oh.byPriority ?? {}).sort((a, b) => a[0].localeCompare(b[0])).map(([p, n]) => `${p} ${n}`);
  const parts = [
    tf('ui.g.openingHoldOverTheLast', lang, { a: days, b: oh.holdSec, c: oh.eligible, d: oh.wouldDrop }),
    ...(prios.length ? [prios.join(' · ')] : []),
    tf('ui.g.p1ExemptClosedDuringThe', lang, { a: oh.p1Exempt }),
    tf('ui.g.reopenedWithin24HAfterwards', lang, { a: oh.reopened }),
    tf('ui.g.escalated', lang, { a: oh.escalated }),
    tf('ui.g.realProblemConfirmedCases', lang, { a: oh.real }),
  ];
  return parts.join(' · ');
}

/** v0.10.2579 — varsayılan SLO burn gölgesinin tek satırlık özeti. Kaynak
 *  her zaman "varsayılan" yazılır (açık SLO'lu servisler sayılmaz). */
export function burnDefaultSummary(b: NotifyReplayBurnDefault | null | undefined, days: number, lang: Lang = currentLang()): string {
  if (!b) return '';
  const target = tf('ui.g.sloDays', lang, { s: b.sloSource, p: percent(b.availabilityTarget, lang, { from: 'ratio' }), d: b.windowDays });
  if (!b.evaluated) return tf('ui.g.burnCriterionCouldNotBe', lang, { t: target, e: b.error ? ` — ${b.error}` : '' });
  const prios = Object.entries(b.fewerByPriority ?? {}).sort((x, y) => x[0].localeCompare(y[0])).map(([p, n]) => `${p} ${n}`);
  const parts = [
    tf('ui.g.burnCriterionShadowBreachEpisodes', lang, { a: target, b: days, c: b.servicesMeasured, d: b.episodes }),
    tf('ui.g.asATriggerNotificationsEpisodes', lang, { a: b.extra }),
    tf('ui.g.asAGateNotifications', lang, { a: b.fewer, b: b.sentMeasured, p: prios.length ? ` (${prios.join(' · ')})` : '' }),
    tf('ui.g.notMeasurable', lang, { a: b.sentUnmeasured }),
    tf('ui.g.servicesWithTheirOwnSLO', lang, { a: b.servicesExplicit }),
    ...(b.truncated ? [t('ui.g.theReadHitItsLimit', lang)] : []),
  ];
  return parts.join(' · ');
}
