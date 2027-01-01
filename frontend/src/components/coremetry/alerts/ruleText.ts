// ruleText — alarm kuralının tek cümlesi ve değerlendirme durumu, SAF.
// "card-service hata oranı 5 dakika boyunca %5'i aşarsa servisin ekibine haber ver."
import type { AlertRule, RuleNotify } from '@/lib/types';
import { localize } from '@/lib/format/number';
import { t, tf, type Lang } from '@/lib/i18n';
import { trAccSuffix, trGenSuffix, trPoss, trPossGen } from '@/lib/trSuffix';
import { limitText, logQueryOf, measureLabel, ruleServiceOf, unitOf, whatOf, whenOf, type Draft, type RuleUnit } from './ruleForm';
import { metricRuleService } from './metricRule';
import { traceRuleScope } from './traceRule';

/** "5 dakika" · "2 saat" · "90 saniye": kısaltmasız, tam birimle. */
export function spanWords(sec: number | undefined, lang: Lang, form: 'd' | 'in' = 'd'): string {
  const s = sec ?? 0;
  const [k, n] = s >= 172800 && s % 86400 === 0 ? ['d', s / 86400] : s >= 3600 && s % 3600 === 0 ? ['h', s / 3600] : s % 60 === 0 && s > 0 ? ['m', s / 60] : ['s', s];
  return tf(`alertsP.x.${form}.${k}`, lang, { n });
}

/** İlk harf büyük: seçim kutusundaki ölçü adı. */
export const capital = (s: string, lang: Lang): string => s.charAt(0).toLocaleUpperCase(lang) + s.slice(1);

/** Türkçe hâl eki: "%5'i", "1.000 ms'yi", "5/sn'nin". İngilizcede ek yok. */
function withCase(v: number | undefined, unit: RuleUnit, kind: 'acc' | 'gen', lang: Lang): string {
  const s = limitText(v, unit, lang);
  if (lang !== 'tr' || v === undefined) return s;
  const suffix = unit === 'ms' || unit === '/s' ? (kind === 'acc' ? 'yi' : 'nin') : kind === 'acc' ? trAccSuffix(v) : trGenSuffix(v);
  return `${s}'${suffix}`;
}

export const belowPercent = (factor: number): number => Math.round(100 / factor);

/** Grafikteki çizginin adı: metriğin kendi adı ya da ölçü. */
export const measureName = (d: Draft, lang: Lang): string =>
  (whatOf(d) === 'metric' ? d.target?.metricName?.trim() ?? '' : whatOf(d) === 'log' ? t('alertsP.x.s.logCount', lang) : measureLabel(d.metric ?? '', lang));

/** Sınırın kendisi: "%5", "o saatin normalinin 3 katı". */
export function limitName(d: Draft, lang: Lang): string {
  if (whenOf(d) !== 'normal') return limitText(d.threshold, unitOf(d.metric), lang);
  const f = d.target?.factor ?? 0;
  return d.comparator === '<' ? tf('alertsP.x.l.below', lang, { p: tf('alertsP.t.pct', lang, { v: f > 0 ? (lang === 'tr' ? trPoss(belowPercent(f)) : belowPercent(f)) : '?' }) })
    : tf('alertsP.x.l.above', lang, { f: f > 0 ? localize(String(f), lang) : '?' });
}

/** Koşulun fiili: "%5'i aşarsa", "normalinin 3 katını aşarsa". */
export function limitPhrase(d: Draft, lang: Lang): string {
  const unit = unitOf(d.metric);
  const below = d.comparator === '<' || d.comparator === '<=';
  if (whenOf(d) === 'normal') {
    const f = d.target?.factor ?? 0;
    if (!below) return tf('alertsP.x.c.nAbove', lang, { f: f > 0 ? localize(String(f), lang) : '?' });
    const pct = f > 0 ? belowPercent(f) : 0;
    return tf('alertsP.x.c.nBelow', lang, { p: tf('alertsP.t.pct', lang, { v: lang === 'tr' ? trPossGen(pct) : pct }) });
  }
  const equal = d.comparator === '>=' || d.comparator === '<=';
  return tf(`alertsP.x.c.${below ? (equal ? 'le' : 'lt') : equal ? 'ge' : 'gt'}`, lang, {
    v: equal ? limitText(d.threshold, unit, lang) : withCase(d.threshold, unit, below ? 'gen' : 'acc', lang),
  });
}

const timePhrase = (d: Draft, lang: Lang): string =>
  (d.forSec ? tf('alertsP.x.time.for', lang, { d: spanWords(d.forSec, lang) }) : spanWords(d.windowSec, lang, 'in'));

/** Ne ölçülüyor: "card-service GET /pay hata oranı". */
function subjectPhrase(d: Draft, lang: Lang): string {
  const tg = d.target;
  const measure = measureLabel(d.metric ?? '', lang);
  const none = t('alertsP.x.pick', lang);
  switch (whatOf(d)) {
    case 'watcher': return t('alertsP.x.s.watcher', lang);
    case 'log': return t('alertsP.x.s.log', lang);
    case 'sql': return tf('alertsP.x.s.sql', lang, { m: measure });
    case 'endpoint': return `${tg?.service || none} ${tg?.route || ''} ${measure}`;
    case 'kafka': return `${[tg?.service || none, tg?.topic && `topic ${tg.topic}`, tg?.clientId].filter(Boolean).join(' · ')} ${measure}`;
    case 'metric': {
      const scope = [t(`alertsP.x.agg.${tg?.aggregation ?? 'avg'}`, lang), ...(tg?.metricFilters ?? []).map(f => `${f.key} ${f.op} ${f.value}`)];
      const s = `${tg?.metricName?.trim() || none} (${scope.join(', ')})`;
      return tg?.groupBy?.length ? tf('alertsP.x.s.group', lang, { g: tg.groupBy.join(' + '), s }) : s;
    }
    case 'trace': {
      const scope = traceRuleScope({ ...tg!, operation: '' }, lang);
      return `${[tg?.service || none, tg?.operation].filter(Boolean).join(' ')} ${measure}${scope.length ? ` (${scope.join(', ')})` : ''}`;
    }
    default: {
      const service = ruleServiceOf(d);
      return service ? `${service} ${measure}` : tf('alertsP.x.s.any', lang, { m: measure });
    }
  }
}

/** Veri nereden gelmiyor: "card-service servisinden" (Go condWhat ile aynı özne). */
function noDataSource(d: Draft, lang: Lang): string {
  const tg = d.target;
  const none = t('alertsP.x.pick', lang);
  const s = whatOf(d) === 'endpoint' ? `${tg?.service || none} ${tg?.route ?? ''}`
    : whatOf(d) === 'kafka' ? [tg?.service || none, tg?.topic && `topic ${tg.topic}`].filter(Boolean).join(' · ')
    : whatOf(d) === 'metric' ? tg?.metricName?.trim() || none
    : whatOf(d) === 'trace' ? [tg?.service || none, tg?.operation].filter(Boolean).join(' ')
    : ruleServiceOf(d) || none;
  return tf(`alertsP.x.from.${whatOf(d)}`, lang, { s });
}

/** Kuralın tetiklenme koşulu, alıcısız: listede de yazar. */
export function conditionPhrase(d: Draft, lang: Lang): string {
  if (whenOf(d) === 'no_data') return tf('alertsP.x.when.noData', lang, { s: noDataSource(d, lang), d: spanWords(d.windowSec, lang) });
  return tf('alertsP.x.when.phrase', lang, { s: subjectPhrase(d, lang), t: timePhrase(d, lang), c: limitPhrase(d, lang) });
}

/** Kuralın hedefinden bir sahip ekip bulunur mu; bulunmazsa genel alıcılar. */
export const hasOwnerTeam = (d: Draft): boolean => whatOf(d) === 'service' || !!ruleServiceOf(d)
  || !!metricRuleService(d) || !!d.target?.groupBy?.some(g => /^service[._]name$/.test(g));

export function recipientPhrase(d: Draft, lang: Lang): string {
  const base = t(hasOwnerTeam(d) ? 'alertsP.x.who.owner' : 'alertsP.x.who.default', lang);
  const n: RuleNotify | undefined = d.notify;
  if (!n?.teams.length) return base;
  return tf(`alertsP.x.who.${n.mode === 'only' ? 'only' : 'add'}`, lang, { base, teams: n.teams.join(', '), n: n.teams.length });
}

export const ruleSentence = (d: Draft, lang: Lang): string => tf('alertsP.x.say', lang, { c: conditionPhrase(d, lang), who: recipientPhrase(d, lang) });

/* ── Liste ───────────────────────────────────────────────────────────────── */

const WARN = new Set(['no_data', 'unread', 'late', 'invalid', 'rule_limit', 'time_budget']);
export const CONDITION_CODES = [...WARN, 'learning'];

/** Koşullu kuralın son değerlendirmesi; söylenecek bir şey yoksa boş. Tanınmayan kod "okunamadı"dır. */
export function conditionStatusText(st: { code: string; days?: number } | undefined, lang: Lang): { text: string; warn: boolean } {
  const code = st?.code ?? 'ok';
  if (code === 'ok' || code === 'quiet' || code === 'few_samples') return { text: '', warn: false };
  if (code === 'learning') return { text: tf('alertsP.x.status.learning', lang, { n: st?.days ?? 0 }), warn: false };
  return { text: t(`alertsP.x.status.${WARN.has(code) ? code : 'unread'}`, lang), warn: true };
}

/** Koşullu kuralın ölçtüğü şeyi açan satır: log kuralında arama metni, öteki türlerde boş. */
export const conditionLogQuery = (r: AlertRule): string => (whatOf(r) === 'log' ? logQueryOf(r) : '');
