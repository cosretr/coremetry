// metricRule — herhangi bir VictoriaMetrics metriğine sabit eşikli kural
// (target.kind = 'vm_metric'), SAF çekirdek: taslak, doğrulama, okunur cümle.
// Sunucu sözleşmesi: internal/chstore/alert_target_vm.go. React yok, istek yok.
import type { AlertRule, MetricInfo, MetricRuleAgg, MetricRulePreview, RuleTarget, SpanMetricSeries } from '@/lib/types';
import { kindOf } from '@/lib/metricsExplorer/model';
import { durationSec } from '@/lib/format/duration';
import { localize } from '@/lib/format/number';
import { t, tf, type Lang } from '@/lib/i18n';
import { emptyDraft } from '@/pages/alerts/constants';

type Draft = Partial<AlertRule>;

export const METRIC_RULE = 'vm_metric';
export const METRIC_RULE_AGGS: MetricRuleAgg[] = ['avg', 'sum', 'max', 'min', 'rate'];
export const METRIC_RULE_OPS = ['=', '!='] as const;
export const MAX_METRIC_FILTERS = 10;
export const MAX_METRIC_GROUPS = 2;
const WINDOW_OPTIONS = [120, 300, 600, 900, 1800, 3600];
const FOR_OPTIONS = [0, 120, 300, 600, 900, 1800, 3600];
const COOLDOWN_OPTIONS = [0, 300, 900, 1800, 3600];

export const isMetricRule = (r: Pick<Draft, 'target'>): boolean => r.target?.kind === METRIC_RULE;

/** Hazır seçenekler + kuralın kendi (listede olmayan) değeri: eski kayıt değişmez. */
const withValue = (opts: number[], v: number | undefined): number[] =>
  v === undefined || opts.includes(v) ? opts : [...opts, v].sort((a, b) => a - b);
export const windowOptions = (v?: number) => withValue(WINDOW_OPTIONS, v);
export const forOptions = (v?: number) => withValue(FOR_OPTIONS, v);
export const cooldownOptions = (v?: number) => withValue(COOLDOWN_OPTIONS, v);

/** Metrik (VictoriaMetrics) seçildi: ad, şiddet, bildirim ve runbook kalır; ayrıntılar varsayılan. */
export function toMetricRuleDraft(d: Draft): Draft {
  return {
    ...d,
    metric: METRIC_RULE, service: '', minSamples: 0, logQuery: '', watcherJson: '',
    threshold: undefined, // birim bilinmiyor: eşiği operatör yazar
    windowSec: 300, forSec: 300, cooldownSec: 900,
    target: {
      kind: METRIC_RULE, metricName: '', aggregation: 'avg', groupBy: [], noData: 'keep',
      metricFilters: d.service ? [{ key: 'service.name', op: '=', value: d.service }] : [],
    },
  };
}

/** Servis kuralına dönüş. */
export function toBuiltInDraft(d: Draft): Draft {
  const { metric, comparator, threshold, windowSec } = emptyDraft;
  return { ...d, target: undefined, metric, comparator, threshold, windowSec, forSec: 0, cooldownSec: 0 };
}

/** Kopya yeni bir kuraldır: kimlik, yerleşiklik ve oluşturma anı taşınmaz. */
export function copyRuleDraft(r: AlertRule, lang: Lang): Draft {
  const { id: _id, builtIn: _builtIn, createdAt: _createdAt, ...rest } = r;
  void _id; void _builtIn; void _createdAt;
  return { ...rest, name: tf('alertsP.m.copyName', lang, { name: r.name }) };
}

/** Birikimli metrik yalnız hız olarak anlamlıdır. */
export function defaultAggFor(m: Pick<MetricInfo, 'name' | 'type'>): MetricRuleAgg {
  const { kind } = kindOf(m.name, m.type);
  return kind === 'counter' || kind === 'histogram' ? 'rate' : 'avg';
}

export type MetricRuleIssue = 'metric' | 'threshold' | 'bucket';

export function metricRuleIssues(d: Draft): MetricRuleIssue[] {
  const name = d.target?.metricName?.trim() ?? '';
  const out: MetricRuleIssue[] = [];
  if (!name) out.push('metric');
  if (typeof d.threshold !== 'number' || !Number.isFinite(d.threshold)) out.push('threshold');
  if (name.endsWith('_bucket') && !d.target?.metricFilters?.some(f => f.op === '=')) out.push('bucket');
  return out;
}

export function metricRuleAutoName(d: Draft): string {
  const name = d.target?.metricName?.trim();
  return name && d.threshold !== undefined ? `${name} ${d.comparator ?? '>'} ${d.threshold}` : '';
}

/** Kaydedilecek kural: ad boşsa otomatik ad, metrik adı kırpılmış; gerisi olduğu gibi. */
export function metricRuleToSave(d: Draft): Draft {
  return {
    ...d,
    name: d.name?.trim() ? d.name : metricRuleAutoName(d),
    target: { ...(d.target as RuleTarget), metricName: d.target?.metricName?.trim() },
  };
}

/** Önizleme isteği: yalnız sonucu değiştiren alanlar (ad yazmak sonucu bayatlatmaz). */
export function metricRulePreviewBody(d: Draft): Draft {
  return {
    metric: METRIC_RULE, service: '', minSamples: 0,
    comparator: d.comparator, threshold: d.threshold,
    windowSec: d.windowSec, forSec: d.forSec ?? 0, cooldownSec: d.cooldownSec ?? 0,
    target: metricRuleToSave(d).target,
  };
}

/** Listenin servis hücresi: service.name = x süzgeci; yoksa boş. */
export function metricRuleService(r: Pick<Draft, 'target'>): string {
  return r.target?.metricFilters?.find(f => f.op === '=' && /^service[._]name$/.test(f.key))?.value ?? '';
}

/** Karşılaştırma işareti → metin anahtarının soneki (alertsP.m.cmp.* / alertsP.m.cond.*). */
export const CMP_KEY: Record<string, string> = { '>': 'gt', '>=': 'ge', '<': 'lt', '<=': 'le' };

const measure = (d: Draft, lang: Lang) =>
  tf(`alertsP.m.of.${d.target?.aggregation ?? 'avg'}`, lang, { w: durationSec(d.windowSec, lang) });

function scopeParts(d: Draft, lang: Lang): string[] {
  const groups = d.target?.groupBy ?? [];
  return [
    d.forSec ? tf('alertsP.m.forPart', lang, { d: durationSec(d.forSec, lang) }) : '',
    groups.length ? tf('alertsP.m.groupPart', lang, { g: groups.join(' + ') }) : '',
    ...(d.target?.metricFilters ?? []).map(f => `${f.key} ${f.op} ${f.value}`),
  ].filter(Boolean);
}

/** "queue_depth: 5 dk ortalaması 100 üstünde · 5 dk sürerse · her host için ayrı · env = prod" */
export function metricRuleSentence(d: Draft, lang: Lang): string {
  const v = d.threshold === undefined ? '?' : localize(String(d.threshold), lang);
  const cond = tf(`alertsP.m.cond.${CMP_KEY[d.comparator ?? '>'] ?? 'gt'}`, lang, { v });
  return [`${d.target?.metricName ?? ''}: ${measure(d, lang)} ${cond}`, ...scopeParts(d, lang)].join(' · ');
}

/** Kapalı "Ayrıntılar" satırının özeti. */
export function metricRuleDetails(d: Draft, lang: Lang): string {
  return [
    measure(d, lang), ...scopeParts(d, lang),
    d.target?.noData === 'resolve' ? t('alertsP.m.noDataResolvePart', lang) : '',
  ].filter(Boolean).join(' · ');
}

const STATUS_CODES = new Set(['no_data', 'too_many_series', 'timeout', 'partial', 'error', 'invalid', 'vm_not_configured', 'rule_limit', 'time_budget']);

/** Değerlendirme durumunun metni; sorun yoksa boş. Tanınmayan kod genel hata sayılır. */
export function metricRuleStatusText(code: string | undefined, lang: Lang): string {
  if (!code || code === 'ok') return '';
  return t(`alertsP.m.status.${STATUS_CODES.has(code) ? code : 'error'}`, lang);
}

export function previewChartSeries(p: MetricRulePreview, metricName: string): SpanMetricSeries[] {
  return p.series.filter(s => (s.points?.length ?? 0) > 1).map(s => ({
    groupKey: s.group.length ? s.group.map(g => g.value || '—') : [metricName],
    points: s.points!.map(([sec, value]) => ({ time: sec * 1e9, value })),
  }));
}
