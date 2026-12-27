// lib/metricsExplorer/explain — sorgunun ne yaptığı, okuyana adım adım. SAF.
// Yalnız builder biçimindeki sorgu: başka metin yarım anlatılmaz.
import { t, tf, type Lang } from '@/lib/i18n';
import { durationSec } from '@/lib/format/duration';
import { histogramBase, matcherText, rateWindowSec } from './compile';
import { isPercentileFn, type MxQuery } from './model';

export function explainQuery(q: MxQuery, stepSec: number, lang: Lang): string[] {
  const metric = q.metric.trim();
  if (q.kind !== 'metric' || !metric) return [];
  const window = durationSec(rateWindowSec(stepSec), lang);
  const by = q.by.filter(l => l && l !== 'le' && l !== 'vmrange').join(', ');
  const hist = isPercentileFn(q.fn) || q.fn === 'mean';
  const name = hist ? histogramBase(metric) : metric;
  const filters = q.filters.filter(f => f.k).map(matcherText).join(', ');
  const steps = [filters ? tf('mxExplain.pickSome', lang, { name, filters }) : tf('mxExplain.pickAll', lang, { name })];

  if (isPercentileFn(q.fn)) {
    steps.push(tf('mxExplain.buckets', lang, { window }));
    steps.push(tf(by ? 'mxExplain.quantileBy' : 'mxExplain.quantile', lang, { pct: q.fn.slice(1), by }));
    return steps;
  }
  if (q.fn === 'mean') {
    steps.push(tf('mxExplain.mean', lang, { window }));
    if (by) steps.push(tf('mxExplain.lineBy', lang, { by }));
    return steps;
  }
  if (q.fn === 'increase') steps.push(tf('mxExplain.increase', lang, { window: durationSec(stepSec, lang) }));
  else if (q.fn !== 'raw') steps.push(tf(`mxExplain.${q.fn}`, lang, { window }));
  if (q.agg === 'none') steps.push(t('mxExplain.noAgg', lang));
  else steps.push(tf(by ? 'mxExplain.aggBy' : 'mxExplain.agg', lang, { agg: t(`mxExplain.agg.${q.agg}`, lang), by }));
  return steps;
}
