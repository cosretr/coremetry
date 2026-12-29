// lib/metricsExplorer/snippets.ts — v0.10.1864 (Metrics Explorer Faz 2 dilim
// 2.4; audit §3.1 satır 8 "kod kipinde parçacık menüsü: WITH, default,
// topk_avg, rollup_rate, keep_metric_names"). Saf: metin → metin.
// Hepsi MetricsQL'e özgü; ClickHouse PromQL alt kümesinde menü kapalı.
import { currentLang, t as tr } from '@/lib/i18n';


export type SnippetId = 'with' | 'default' | 'topk_avg' | 'rollup_rate' | 'keep_metric_names';

/** `hint` okunduğu anda arayüz dilinde çözülür. */
const snippet = (id: SnippetId, label: string, hintKey: string): { id: SnippetId; label: string; readonly hint: string } =>
  ({ id, label, get hint() { return tr(hintKey, currentLang()); } });

export const SNIPPETS: { id: SnippetId; label: string; readonly hint: string }[] = [
  snippet('with', 'WITH (…)', 'ui.g.nameTheSharedFilterAnd'),
  snippet('default', '… default 0', 'ui.g.fillEmptyPointsWith0'),
  snippet('topk_avg', 'topk_avg(5, …)', 'ui.g.top5SeriesByAverage'),
  snippet('rollup_rate', 'rollup_rate(…[5m])', 'ui.g.minMaxAvgRateWithin'),
  snippet('keep_metric_names', '… keep_metric_names', 'ui.g.keepTheMetricNameAfter'),
];

/** Parçacığı metne uygular: WITH başa, sarmalayıcılar ifadeyi sarar, ekler sona. */
export function applySnippet(id: SnippetId, text: string): string {
  const t = text.trim();
  const name = tr('ui.g.metricName', currentLang());
  const body = t || name;
  switch (id) {
    case 'with': return `WITH (\n  f = {label="${tr('mlRecord.measure.value', currentLang())}"}\n)\n${t || `sum(rate(${name}{f}[$__rate_interval]))`}`;
    case 'default': return `${body} default 0`;
    case 'topk_avg': return `topk_avg(5, ${body})`;
    case 'rollup_rate': return t ? `rollup_rate(${t}[$__rate_interval])` : `rollup_rate(${name}[$__rate_interval])`;
    case 'keep_metric_names': return `${body} keep_metric_names`;
  }
}
