// ruleWeek — 7 günlük önizlemenin metni ve çizimi, SAF. Sunucu kuralı değerlendiricinin
// kendi kararıyla yeniden oynatır; burada yalnız söylenir. Okunamayan ya da
// ölçülmeyen süre varsa "hiç çalmazdı" denmez.
import type { ChartTimeRegion } from '@/lib/chart/overlays';
import { durationCoarse } from '@/lib/format/duration';
import { count } from '@/lib/format/number';
import { t, tf, type Lang } from '@/lib/i18n';
import { logsHref } from '@/lib/logsUrl';
import { stmtIdentityTracesHref, tracesPivotHref } from '@/lib/pivotHref';
import { encodeFilters } from '@/lib/urlState';
import type { FilterExpr, RuleWeekEvent, RuleWeekPreview, SpanMetricSeries } from '@/lib/types';
import { logQueryOf, measuredRule, ruleServiceOf, whatOf, whenOf, type Draft } from './ruleForm';
import { traceRuleTracesHref } from './traceRule';

const DAY = 86_400;
const WEEK = 7 * DAY;
const HAS_ANSWER = 'ok';
const CODES = new Set(['no_data', 'learning', 'needs_service', 'too_many_series', 'too_many_groups', 'unread', 'no_source', 'sampling', 'too_expensive']);

/** Hiç ölçülmediyse (to = 0) sorulan süre: 7 gün. */
const spanSec = (p: RuleWeekPreview): number => (p.to > p.from ? Math.round((p.to - p.from) / 1e9) : WEEK);

/** "son 7 günde" · "son 6 saatte". */
export function weekSpan(p: RuleWeekPreview, lang: Lang): string {
  const sec = spanSec(p);
  return sec > DAY ? tf('alertsP.w.in.d', lang, { n: Math.round(sec / DAY) }) : tf('alertsP.w.in.h', lang, { n: Math.max(1, Math.round(sec / 3600)) });
}

const gapPoints = (p: RuleWeekPreview): number => Math.max(0, p.points - p.measured - p.unread);

/** Kartın başlığı. */
export function weekHeadline(p: RuleWeekPreview, when: 'fixed' | 'normal' | 'no_data', lang: Lang): string {
  const span = weekSpan(p, lang);
  if (p.code !== HAS_ANSWER) return tf(`alertsP.w.code.${CODES.has(p.code) ? p.code : 'unread'}`, lang, { span, n: p.groups });
  if (p.opened > 0) return tf('alertsP.w.times', lang, { span, n: count(p.opened, lang) });
  const holes = p.unread > 0 || p.learning > 0 || (when !== 'no_data' && gapPoints(p) > 0);
  return tf(holes ? 'alertsP.w.neverMeasured' : 'alertsP.w.never', lang, { span });
}

/** Başlığın altındaki dürüstlük satırları: kısa pencere, yaklaşık adım, ölçülmeyen süre. */
export function weekNotes(p: RuleWeekPreview, when: 'fixed' | 'normal' | 'no_data', lang: Lang): string[] {
  const out: string[] = [];
  const dur = (n: number) => durationCoarse(n * p.stepSec, lang);
  if (spanSec(p) < WEEK - 3600) out.push(tf('alertsP.w.short', lang, { span: weekSpan(p, lang) }));
  if (p.code !== HAS_ANSWER) return out;
  if (p.openNow) out.push(t('alertsP.w.openNow', lang));
  if (p.approx) out.push(tf('alertsP.w.approx', lang, { d: durationCoarse(p.stepSec, lang) }));
  if (p.unread > 0) out.push(tf('alertsP.w.unread', lang, { d: dur(p.unread) }));
  if (p.learning > 0) out.push(tf('alertsP.w.learning', lang, { d: dur(p.learning) }));
  if (p.few > 0) out.push(tf('alertsP.w.few', lang, { d: dur(p.few) }));
  if (p.quiet > 0) out.push(tf('alertsP.w.quiet', lang, { d: dur(p.quiet) }));
  if (when !== 'no_data' && gapPoints(p) > 0) out.push(tf('alertsP.w.gap', lang, { d: dur(gapPoints(p)) }));
  return out;
}

/** Ölçü çizgileri (boşluk boşluktur) ve normale göre kuralda saat saat değişen sınır. */
export function weekChart(p: RuleWeekPreview, name: string, limitName: string): { series: SpanMetricSeries[]; limit: SpanMetricSeries[] } {
  const series = p.series.filter(s => s.points.some(x => x.v !== null)).map(s => ({
    groupKey: [s.name || name], points: s.points.map(x => ({ time: x.t, value: x.v ?? NaN })),
  }));
  const one = p.series.length === 1 ? p.series[0].points : [];
  const limit = one.some(x => x.limit !== undefined)
    ? [{ groupKey: [limitName], points: one.map(x => ({ time: x.t, value: x.limit ?? NaN })) }] : [];
  return { series, limit };
}

/** Çaldığı aralıklar grafikte gölge; kısa olan da görünsün diye en az bir adım geniş. */
export const weekRegions = (p: RuleWeekPreview): ChartTimeRegion[] =>
  p.events.map(e => ({ fromSec: e.from / 1e9, toSec: Math.max(e.to, e.from + p.stepSec * 1e9) / 1e9, endSec: e.to / 1e9, color: 'var(--err)' }));

/** Olayın trace'leri (log kuralında logları). Metrik kuralının trace'i yoktur → ''. */
export function weekEventHref(d: Draft, e: RuleWeekEvent): string {
  const r = measuredRule(d);
  const pad = Math.max(d.windowSec ?? 300, 300) * 1e9; // pencere olaydan önce başlar
  const window = { fromNs: e.from - pad, toNs: Math.max(e.to, e.from) };
  const tg = r.target;
  const errors = (d.metric ?? '').includes('error');
  const sort = (d.metric ?? '').endsWith('_ms') ? 'duration' as const : undefined;
  const kind: FilterExpr = { k: 'kind', op: 'IN', v: ['server', 'consumer'] };
  switch (whatOf(d)) {
    case 'trace': return traceRuleTracesHref({ target: tg, metric: d.metric ?? '' }, window);
    case 'log': return logsHref({ window, q: logQueryOf(d) });
    case 'sql': return tg?.stmtHash ? stmtIdentityTracesHref({ window, hash: tg.stmtHash, system: tg.dbSystem }) : '';
    case 'endpoint': return tracesPivotHref({
      window, service: tg?.service, hasError: errors, sort, rootOnly: false, filters: encodeFilters([kind, { k: 'http.route', op: '=', v: [tg?.route ?? ''] }]),
    });
    case 'service': return ruleServiceOf(d) ? tracesPivotHref({ window, service: ruleServiceOf(d), hasError: errors, sort, rootOnly: false, filters: encodeFilters([kind]) }) : '';
    default: return '';
  }
}

/** Kural ne zaman kendiliğinden sorulur: eksiksizse; log araması yalnız düğmeyle (her deneme arama yüküdür). */
export const weekNeedsClick = (d: Draft): boolean => whatOf(d) === 'log';
export const weekAskable = (d: Draft): boolean => whatOf(d) !== 'watcher' && !(whatOf(d) === 'service' && whenOf(d) === 'fixed' && !ruleServiceOf(d));
